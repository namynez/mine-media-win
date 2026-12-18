# MineMedia AI 도우미 — 사물·인물 추적 (SAM 3: 글로 말한 대상을 찾아 윤곽을 따고 같은 번호로 계속 따라감)
#   결과(시각마다 상자·윤곽)를 저장해 두면 TubeDeck 이 재생 위치에 맞춰 영상 위에 그림,
#   PC 영상 파일은 표시가 그려진 새 영상으로도 저장.
#   모델: 공식 facebook/sam3 (승인 필요) → 받을 수 없으면 같은 파일의 복사본(MIUProject/sam3)을 공식 지문과 대조한 뒤 씀.

SAM3_REPOS = ["facebook/sam3", os.environ.get("MINEMEDIA_SAM3_MIRROR", "MIUProject/sam3")]
SAM3_INFO = {}


def _hf_meta(repo):
    """저장소 파일 목록·지문 (공개 정보, 잠긴 저장소도 목록은 보임)"""
    import urllib.request
    try:
        with urllib.request.urlopen("https://huggingface.co/api/models/%s?blobs=true" % repo, timeout=20) as r:
            d = json.load(r)
        return {s["rfilename"]: (s.get("lfs") or {}).get("sha256") for s in d.get("siblings", [])}
    except Exception as e:
        log("모델 정보 못 읽음", repo, repr(e))
        return None


def sam3_repo():
    """쓸 SAM 3 저장소: 공식을 받을 수 있으면 공식, 아니면 지문이 공식과 같은 복사본"""
    if "repo" in SAM3_INFO:
        return SAM3_INFO["repo"]
    if os.environ.get("MINEMEDIA_SAM3_REPO"):  # 직접 정한 저장소·폴더 (시험·공식 승인 후 다른 판)
        SAM3_INFO.update(repo=os.environ["MINEMEDIA_SAM3_REPO"], verified="직접 지정")
        return SAM3_INFO["repo"]
    from huggingface_hub import hf_hub_download
    try:
        hf_hub_download(SAM3_REPOS[0], "config.json")
        SAM3_INFO.update(repo=SAM3_REPOS[0], verified="공식")
        return SAM3_REPOS[0]
    except Exception as e:
        log("공식 SAM 3 를 받을 수 없음 (승인 전) → 복사본 확인", repr(e)[:160])
    off, mir = _hf_meta(SAM3_REPOS[0]), _hf_meta(SAM3_REPOS[1])
    if not mir:
        raise RuntimeError("SAM 3 복사본(%s) 정보를 읽지 못했습니다 (인터넷 연결 확인)" % SAM3_REPOS[1])
    if off and off.get("model.safetensors") and mir.get("model.safetensors"):
        if off["model.safetensors"] != mir["model.safetensors"]:
            raise RuntimeError("SAM 3 복사본의 모델 파일이 공식과 다릅니다 → 쓰지 않음 (공식 승인을 받아 쓰세요)")
        SAM3_INFO.update(repo=SAM3_REPOS[1], verified="공식과 같은 파일(지문 대조)")
    else:
        SAM3_INFO.update(repo=SAM3_REPOS[1], verified="공식 지문을 못 읽어 대조 못 함")
    log("SAM 3:", SAM3_INFO["repo"], SAM3_INFO["verified"])
    return SAM3_INFO["repo"]


def load_sam3():
    import torch
    from transformers import Sam3VideoModel, Sam3VideoProcessor
    repo = sam3_repo()
    dt = torch.bfloat16 if device() == "cuda" else torch.float32
    m = Sam3VideoModel.from_pretrained(repo, dtype=dt).to(device()).eval()
    p = Sam3VideoProcessor.from_pretrained(repo)
    return m, p, dt


def _iou(a, b):
    x0, y0, x1, y1 = max(a[0], b[0]), max(a[1], b[1]), min(a[2], b[2]), min(a[3], b[3])
    inter = max(0.0, x1 - x0) * max(0.0, y1 - y0)
    u = (a[2] - a[0]) * (a[3] - a[1]) + (b[2] - b[0]) * (b[3] - b[1]) - inter
    return inter / u if u > 0 else 0.0


def _contour(mask, W, H, pts=28):
    """마스크 → 윤곽 점들 (0~1), 가장 큰 덩어리 하나"""
    import numpy as np
    try:
        from skimage.measure import find_contours, approximate_polygon
        small = mask[::max(1, mask.shape[0] // 72), ::max(1, mask.shape[1] // 128)].astype(np.float32)
        cs = find_contours(np.pad(small, 1), 0.5)
        if not cs:
            return None
        c = max(cs, key=len) - 1
        c = approximate_polygon(c, tolerance=0.8)
        if len(c) > pts:
            c = c[np.linspace(0, len(c) - 1, pts).astype(int)]
        sh, sw = small.shape
        return [[round(float(x) / sw, 3), round(float(y) / sh, 3)] for y, x in c]
    except Exception:
        return None


def track_key(src, prompts, s, e, fps):
    return src_key(src, "trk|%s|%s|%s|%s" % ("|".join(prompts), s, e, fps))


def task_track(j, a):
    """글로 말한 대상들을 찾아 계속 따라감 → 시각마다 [번호, 몇 번째 말, 점수, 상자, 윤곽]"""
    import numpy as np
    src = a["src"]
    prompts = [p.strip() for p in (a.get("prompts") or []) if p and p.strip()]
    if not prompts:
        raise RuntimeError("무엇을 추적할지 prompts(영어 짧은 말, 예 'red car', 'person in white shirt')가 필요합니다")
    dur = media_duration(src) or 0
    s = max(0.0, tsec(a.get("start"), 0.0) or 0.0)
    e = min(dur or 1e12, tsec(a.get("end"), dur) or dur)
    fps = max(1.0, min(15.0, float(a.get("fps") or 6)))
    key = track_key(src, prompts, s, e, fps)
    cp = os.path.join(CACHE, "track_%s.json" % key)
    if os.path.exists(cp) and not a.get("redo"):  # 이미 계산함 (표시 영상만 새로 그릴 수 있음)
        data = json.load(open(cp, encoding="utf-8"))
        if a.get("render_to"):
            prog(j, 0.5, "표시를 그린 영상 저장 중")
            data["rendered"] = render_tracked(j, src, data, a["render_to"])
        return track_summary(j, key, data, src)
    size = (854, 480)
    chunk = int(a.get("chunk") or 240)  # 한 번에 따라가는 장 수 (메모리), 넘으면 새로 찾고 번호를 이어 붙임
    frames, objects = [], {}
    gid = [0]
    last_boxes = {}  # 전 조각 마지막 장: 전역 번호 → (말 번호, 상자)
    prog(j, 0.02, "추적 모델 준비 중 (처음엔 약 3.5GB 받음)")
    if not FAKE:
        import torch
        m, proc, dt = get_model("sam3", load_sam3, heavy=True)
    sess, n_in, idmap = None, 0, {}
    t0 = time.time()
    for t, im in frames_16x9(src, fps, size, s, e or None, j, keyonly=False):
        if sess is None or n_in >= chunk:
            if not FAKE:
                sess = proc.init_video_session(inference_device=device(), processing_device=device(), video_storage_device="cpu", dtype=dt)
                proc.add_text_prompt(sess, prompts)
            else:
                sess = object()
            n_in, idmap = 0, {}
            carry = dict(last_boxes)
        objs = []
        if FAKE:  # 시험: 가운데에서 천천히 움직이는 상자
            x = 0.3 + 0.2 * np.sin(t / 3)
            raw = [(1, 0, 0.9, [x, 0.3, x + 0.2, 0.7], None)]
        else:
            with use_lock("sam3"):
                inp = proc(images=im, device=device(), return_tensors="pt")
                with torch.no_grad():
                    out = m(inference_session=sess, frame=inp.pixel_values[0].to(dt), reverse=False)
                r = proc.postprocess_outputs(sess, out, original_sizes=inp.original_sizes)
            W, H = size
            p2o = r.get("prompt_to_obj_ids") or {}
            o2p = {}
            for pk, ids in p2o.items():
                pi = prompts.index(pk) if pk in prompts else 0
                for oid in (ids.tolist() if hasattr(ids, "tolist") else ids):
                    o2p[int(oid)] = pi
            raw = []
            ms = r["masks"].cpu().numpy() if len(r["object_ids"]) else []
            for k, oid in enumerate(r["object_ids"].tolist()):
                b = r["boxes"][k].tolist()
                raw.append((int(oid), o2p.get(int(oid), 0), float(r["scores"][k]), [b[0] / W, b[1] / H, b[2] / W, b[3] / H], _contour(ms[k], W, H)))
        for oid, pi, sc, box, poly in raw:
            g = idmap.get(oid)
            if g is None:  # 이 조각에서 처음 본 대상: 전 조각 끝의 같은 말·겹치는 상자면 그 번호를 이어 씀
                best, bi = 0.3, None
                for gg, (pp, bb) in carry.items():
                    if pp == pi and _iou(bb, box) > best:
                        best, bi = _iou(bb, box), gg
                if bi is not None:
                    g = bi
                    carry.pop(bi, None)
                else:
                    gid[0] += 1
                    g = gid[0]
                idmap[oid] = g
            o = objects.setdefault(g, {"id": g, "prompt": prompts[pi], "first": round(t, 2), "last": round(t, 2), "n": 0, "best": 0})
            o["last"], o["n"] = round(t, 2), o["n"] + 1
            area = (box[2] - box[0]) * (box[3] - box[1])
            if sc * area > o["best"]:
                o["best"], o["best_t"] = sc * area, round(t, 2)
            objs.append([g, pi, round(sc, 3)] + [round(v, 4) for v in box] + ([poly] if poly else []))
        frames.append({"t": round(t, 2), "o": objs})
        last_boxes = {o[0]: (o[1], o[3:7]) for o in objs}
        n_in += 1
        if len(frames) % 10 == 0:
            el = time.time() - t0
            done = t - s
            prog(j, 0.05 + 0.9 * min(1.0, done / max(1.0, e - s)), "추적 중 %s / %s · 대상 %d개 · 초당 %.1f장" % (fmt_t(t), fmt_t(e), len(objects), len(frames) / max(0.1, el)))
    if not frames:
        raise RuntimeError("영상 장면을 읽지 못했습니다")
    data = {"key": key, "prompts": prompts, "fps": fps, "start": s, "end": e, "frames": frames,
            "objects": sorted(objects.values(), key=lambda o: o["id"]), "model": SAM3_INFO.get("repo", "fake"), "verified": SAM3_INFO.get("verified", ""),
            "speed": round(len(frames) / max(0.1, time.time() - t0), 2)}
    json.dump(data, open(cp, "w", encoding="utf-8"), ensure_ascii=False)
    if a.get("render_to"):
        prog(j, 0.96, "표시를 그린 영상 저장 중")
        data["rendered"] = render_tracked(j, src, data, a["render_to"])
    return track_summary(j, key, data, src)


def track_summary(j, key, data, src):
    """Claude 용: 대상 목록 + 대상마다 가장 잘 보이는 장면에 상자를 그린 모아 보기"""
    from PIL import ImageDraw
    objs = data["objects"]
    res = {"id": key, "prompts": data["prompts"], "objects": [{"id": o["id"], "prompt": o["prompt"], "from": fmt_t(o["first"]), "to": fmt_t(o["last"]),
                                                               "frames": o["n"]} for o in objs[:40]],
           "count": len(objs), "fps": data["fps"], "speed_fps": data.get("speed"), "model": data.get("model"), "verified": data.get("verified")}
    if data.get("rendered"):
        res["rendered"] = data["rendered"]
    items = []
    for o in sorted(objs, key=lambda o: -o["n"])[:12]:
        t = o.get("best_t", o["first"])
        fr = min(data["frames"], key=lambda f: abs(f["t"] - t))
        try:
            im = grab(src, t, 360)
        except Exception:
            continue
        d = ImageDraw.Draw(im)
        W, H = im.size
        for ob in fr["o"]:
            col = (255, 200, 0) if ob[0] == o["id"] else (120, 180, 255)
            d.rectangle([ob[3] * W, ob[4] * H, ob[5] * W, ob[6] * H], outline=col, width=3 if ob[0] == o["id"] else 1)
            d.text((ob[3] * W + 3, ob[4] * H + 2), "#%d" % ob[0], fill=col, font=ui_font(14))
        items.append((im, "#%d %s %s" % (o["id"], o["prompt"][:14], fmt_t(t))))
    if items:
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        res["sheet"] = contact_sheet(items, sp, cols=3, tile=360)
    res["note"] = "TubeDeck 에 표시하려면 video_track(show=true). 대상 번호(ids)를 골라 그것만 표시할 수 있음. 모아 보기의 노란 상자가 그 번호."
    return res


def track_at(frames, t):
    """t 에 맞는 장 (앞뒤 두 장 사이를 이어서)"""
    import bisect
    ts = [f["t"] for f in frames]
    i = bisect.bisect_left(ts, t)
    if i <= 0:
        return frames[0]["o"]
    if i >= len(frames):
        return frames[-1]["o"]
    a, b = frames[i - 1], frames[i]
    w = (t - a["t"]) / max(1e-6, b["t"] - a["t"])
    bo = {o[0]: o for o in b["o"]}
    out = []
    for o in a["o"]:
        if o[0] in bo:
            q = bo[o[0]]
            out.append(o[:3] + [o[k] + (q[k] - o[k]) * w for k in range(3, 7)] + o[7:])
        elif w < 0.5:
            out.append(o)
    return out


def render_tracked(j, src, data, out_path):
    """PC 영상 파일 → 표시를 그린 새 영상 (원본은 그대로)"""
    from PIL import Image, ImageDraw
    w, h = media_size(src)
    if not w:
        raise RuntimeError("영상 크기를 알 수 없습니다")
    fps = 30.0
    try:
        pr = probe(src)
        fps = float((pr.get("video") or {}).get("fps") or 30.0)
    except Exception:
        pass
    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    s, e = data["start"], data["end"]
    dec = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-ss", "%.2f" % s, "-i", src, "-t", "%.2f" % (e - s), "-an", "-vf", "fps=%g" % fps, "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    enc_base = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "%dx%d" % (w, h), "-r", "%g" % fps, "-i", "pipe:0",
                "-ss", "%.2f" % s, "-t", "%.2f" % (e - s), "-i", src, "-map", "0:v", "-map", "1:a?", "-c:a", "aac", "-shortest"]
    venc = ["-c:v", "h264_nvenc", "-preset", "p5", "-cq", "23"] if device() == "cuda" and not FAKE else ["-c:v", "libx264", "-preset", "veryfast", "-crf", "21"]
    pd = job_proc(j, subprocess.Popen(dec, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, creationflags=NOWIN))
    pe = job_proc(j, subprocess.Popen(enc_base + venc + ["-pix_fmt", "yuv420p", out_path], stdin=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=NOWIN))
    cols = [(255, 200, 0), (80, 200, 255), (255, 90, 120), (120, 230, 120), (200, 140, 255), (255, 160, 60)]
    n, i, total = w * h * 3, 0, max(1, int((e - s) * fps))
    font = ui_font(max(14, h // 40))
    try:
        while True:
            b = pd.stdout.read(n)
            if len(b) < n:
                break
            t = s + i / fps
            im = Image.frombuffer("RGB", (w, h), b, "raw", "RGB", 0, 1).copy()
            ov = Image.new("RGBA", (w, h), (0, 0, 0, 0))
            d = ImageDraw.Draw(ov)
            for o in track_at(data["frames"], t):
                c = cols[(o[0] - 1) % len(cols)]
                if len(o) > 7 and o[7]:
                    d.polygon([(x * w, y * h) for x, y in o[7]], fill=c + (60,), outline=c + (230,))
                d.rectangle([o[3] * w, o[4] * h, o[5] * w, o[6] * h], outline=c + (255,), width=max(2, h // 300))
                d.text((o[3] * w + 4, o[4] * h - font.size - 4 if o[4] * h > font.size + 6 else o[4] * h + 4), "#%d %s" % (o[0], data["prompts"][o[1]]), fill=c + (255,), font=font)
            im = Image.alpha_composite(im.convert("RGBA"), ov).convert("RGB")
            pe.stdin.write(im.tobytes())
            i += 1
            if i % 60 == 0:
                prog(j, 0.96, "표시를 그린 영상 저장 중 %d%%" % (100 * i // total))
    finally:
        try:
            pe.stdin.close()
        except Exception:
            pass
        pd.kill()
        pe.wait()
    if pe.returncode != 0 and "nvenc" in " ".join(venc):
        log("NVENC 실패 → libx264")
    if not os.path.exists(out_path):
        raise RuntimeError("영상 저장 실패")
    return out_path


def track_data(q):
    """TubeDeck 용 추적 자료"""
    key = re.sub(r"[^\w]", "", q.get("id", ""))
    cp = os.path.join(CACHE, "track_%s.json" % key)
    if not os.path.exists(cp):
        return 404, {"error": "추적 자료가 없습니다 (다시 만들어 주세요)"}
    d = json.load(open(cp, encoding="utf-8"))
    return 200, {"prompts": d["prompts"], "frames": d["frames"], "objects": d["objects"], "fps": d["fps"]}


# ---------------- 다른 창(브라우저·플레이어) 실시간 추적: 그 창 위에 투명한 표시 창 ----------------

class TrackOverlay:
    """대상 창 바로 위에 겹치는 투명 창 (마우스는 통과, 대상 창을 옮기면 따라감). tkinter 는 자기 스레드에서만 만들고 지움"""

    KEY = "#010203"

    def __init__(self, hwnd):
        self.hwnd, self.objs, self.prompts, self.stop_ev = hwnd, [], [], threading.Event()
        self.draws = 0
        if IS_WIN:
            threading.Thread(target=self._run, daemon=True).start()

    def update(self, objs, prompts):
        self.objs, self.prompts = objs, prompts
        self.draws += 1

    def close(self):
        self.stop_ev.set()

    def _rect(self):
        from ctypes import wintypes
        u = ctypes.windll.user32
        if not u.IsWindow(self.hwnd) or u.IsIconic(self.hwnd) or not u.IsWindowVisible(self.hwnd):
            return None
        r = wintypes.RECT()
        if ctypes.windll.dwmapi.DwmGetWindowAttribute(wintypes.HWND(self.hwnd), 9, ctypes.byref(r), ctypes.sizeof(r)) != 0:  # 그림자 뺀 창 테두리
            u.GetWindowRect(self.hwnd, ctypes.byref(r))
        return r.left, r.top, r.right - r.left, r.bottom - r.top

    def _run(self):
        import tkinter as tk
        u = ctypes.windll.user32
        try:
            u.SetThreadDpiAwarenessContext(ctypes.c_void_p(-4))  # 화면 배율과 상관없이 실제 화소로
        except Exception:
            pass
        root = tk.Tk()
        root.overrideredirect(True)
        root.configure(bg=self.KEY)
        root.attributes("-transparentcolor", self.KEY)
        cv = tk.Canvas(root, bg=self.KEY, highlightthickness=0)
        cv.pack(fill="both", expand=True)
        root.update_idletasks()
        me = u.GetParent(root.winfo_id()) or root.winfo_id()
        GWL_EXSTYLE = -20
        st = u.GetWindowLongW(me, GWL_EXSTYLE)
        u.SetWindowLongW(me, GWL_EXSTYLE, st | 0x80000 | 0x20 | 0x80 | 0x08000000)  # LAYERED|TRANSPARENT(클릭 통과)|TOOLWINDOW|NOACTIVATE
        try:
            ctypes.windll.user32.SetWindowLongPtrW(me, -8, self.hwnd)  # 대상 창의 딸린 창: 대상 창 바로 위에만 (다른 창에 가려지면 같이 가려짐)
        except Exception:
            pass
        cols = ["#ffc800", "#50c8ff", "#ff5a78", "#78e678", "#c88cff", "#ffa03c"]
        font = ("Malgun Gothic", 11, "bold")
        last = [None, -1]

        def tick():
            if self.stop_ev.is_set():
                root.destroy()
                return
            r = self._rect()
            if r is None:
                root.withdraw()
            else:
                if last[0] != r:
                    root.geometry("%dx%d+%d+%d" % (r[2], r[3], r[0], r[1]))
                    root.deiconify()
                    last[0] = r
                if last[1] != self.draws:
                    last[1] = self.draws
                    cv.delete("all")
                    W, H = r[2], r[3]
                    for o in self.objs:
                        c = cols[(o[0] - 1) % len(cols)]
                        if len(o) > 7 and o[7]:
                            cv.create_polygon([v for x, y in o[7] for v in (x * W, y * H)], outline=c, fill="", width=2)
                        x0, y0, x1, y1 = o[3] * W, o[4] * H, o[5] * W, o[6] * H
                        cv.create_rectangle(x0, y0, x1, y1, outline=c, width=3)
                        lab = "#%d %s" % (o[0], self.prompts[o[1]] if o[1] < len(self.prompts) else "")
                        ty = y0 - 22 if y0 > 24 else y0 + 2
                        cv.create_rectangle(x0, ty, x0 + 9 * len(lab) + 10, ty + 20, fill="#202020", outline=c)
                        cv.create_text(x0 + 5, ty + 10, text=lab, fill=c, anchor="w", font=font)
            root.after(60, tick)

        root.after(60, tick)
        try:
            root.mainloop()
        finally:
            del cv, root  # Tk 는 이 스레드에서 지움


LIVE_TRACKS = {}


class LiveTrack:
    def __init__(self, win, prompts, fps):
        self.id = uuid.uuid4().hex[:8]
        self.win, self.prompts, self.fps = win, prompts, fps
        self.feed = ScreenFeed(win["hwnd"], win["pid"], video=True, audio=False, fps=fps, size=(854, 480))
        self.ov = TrackOverlay(win["hwnd"])
        self.stop_ev = threading.Event()
        self.n, self.started, self.objects, self.err, self.speed = 0, time.time(), {}, "", 0.0
        threading.Thread(target=self._run, daemon=True).start()

    def _inner(self, box):
        ox, oy, iw, ih = getattr(self.feed, "inner", (0, 0, 854, 480))
        W, H = 854.0, 480.0
        f = lambda v, o, sz, S: min(1.0, max(0.0, (v * S - o) / max(1, sz)))
        return [f(box[0], ox, iw, W), f(box[1], oy, ih, H), f(box[2], ox, iw, W), f(box[3], oy, ih, H)]

    def _run(self):
        import numpy as np
        try:
            if not FAKE:
                import torch
                m, proc, dt = get_model("sam3", load_sam3, heavy=True)
            sess, n_in, last = None, 0, -1
            t0 = time.time()
            while not self.stop_ev.is_set():
                if self.feed.ended:
                    self.err = self.feed.err or "창이 닫혔습니다"
                    break
                with self.feed.lock:
                    im, fn = self.feed.frame, self.feed.frame_n
                if im is None or fn == last:
                    time.sleep(0.02)
                    continue
                last = fn
                LAST_ACTIVE[0] = time.time()
                if sess is None or n_in >= 240:
                    if not FAKE:
                        sess = proc.init_video_session(inference_device=device(), processing_device=device(), video_storage_device="cpu", dtype=dt)
                        proc.add_text_prompt(sess, self.prompts)
                    n_in = 0
                objs = []
                if FAKE:
                    x = 0.3 + 0.2 * np.sin(time.time())
                    objs = [[1, 0, 0.9, x, 0.3, x + 0.2, 0.7]]
                else:
                    with use_lock("sam3"):
                        inp = proc(images=im, device=device(), return_tensors="pt")
                        with torch.no_grad():
                            out = m(inference_session=sess, frame=inp.pixel_values[0].to(dt), reverse=False)
                        r = proc.postprocess_outputs(sess, out, original_sizes=inp.original_sizes)
                    o2p = {}
                    for pk, ids in (r.get("prompt_to_obj_ids") or {}).items():
                        for oid in (ids.tolist() if hasattr(ids, "tolist") else ids):
                            o2p[int(oid)] = self.prompts.index(pk) if pk in self.prompts else 0
                    ms = r["masks"].cpu().numpy() if len(r["object_ids"]) else []
                    for k, oid in enumerate(r["object_ids"].tolist()):
                        b = r["boxes"][k].tolist()
                        box = self._inner([b[0] / 854, b[1] / 480, b[2] / 854, b[3] / 480])
                        poly = _contour(ms[k], 854, 480)
                        if poly:
                            poly = [self._inner([x, y, x, y])[:2] for x, y in poly]
                        objs.append([int(oid), o2p.get(int(oid), 0), round(float(r["scores"][k]), 3)] + box + ([poly] if poly else []))
                for o in objs:
                    ob = self.objects.setdefault(o[0], {"id": o[0], "prompt": self.prompts[o[1]], "first": time.time(), "n": 0})
                    ob["n"] += 1
                    ob["last"] = time.time()
                self.ov.update(objs, self.prompts)
                n_in += 1
                self.n += 1
                self.speed = round(self.n / max(0.1, time.time() - t0), 1)
        except Exception as e:
            self.err = friendly(e)
            log("창 추적 실패", repr(e), traceback.format_exc()[-800:])
        finally:
            self.ov.close()
            self.feed.close()

    def stop(self):
        self.stop_ev.set()

    def view(self):
        now = time.time()
        return {"id": self.id, "window": self.win["title"], "prompts": self.prompts, "frames": self.n, "speed_fps": self.speed,
                "running": not self.stop_ev.is_set() and not self.err, "error": self.err, "seconds": round(now - self.started),
                "objects": [{"id": o["id"], "prompt": o["prompt"], "seen_ago": round(now - o["last"], 1), "frames": o["n"]} for o in list(self.objects.values())[:30]]}


def live_track_start(q, b):
    prompts = [p.strip() for p in (b.get("prompts") or []) if p and p.strip()]
    if not prompts:
        return 400, {"error": "prompts(영어 짧은 말)가 필요합니다"}
    win = find_window(b.get("window"))
    if win.get("minimized"):
        return 400, {"error": "'%s' 창이 최소화돼 있습니다. 창을 열어 두세요" % win["title"]}
    for lt in list(LIVE_TRACKS.values()):  # 그래픽카드 한 장: 한 번에 하나
        lt.stop()
    lt = LiveTrack(win, prompts, max(2.0, min(15.0, float(b.get("fps") or 8))))
    LIVE_TRACKS.clear()
    LIVE_TRACKS[lt.id] = lt
    return 200, lt.view()


def live_track_stop(q, b):
    out = []
    for k, lt in list(LIVE_TRACKS.items()):
        if b.get("id") in (None, "", "all", k):
            lt.stop()
            out.append(lt.view())
            LIVE_TRACKS.pop(k, None)
    return 200, {"stopped": out}


def live_track_status(q):
    return 200, {"tracks": [lt.view() for lt in LIVE_TRACKS.values()]}


BUSY_HOOKS.append(lambda: any(not lt.stop_ev.is_set() for lt in LIVE_TRACKS.values()))
POST_ROUTES.update({"/track/live/start": live_track_start, "/track/live/stop": live_track_stop})
GET_ROUTES.update({"/track/live/status": live_track_status})

MODELS.setdefault("sam3", "facebook/sam3")
TASKS.update({"track": task_track})
GET_ROUTES.update({"/track/data": track_data})
