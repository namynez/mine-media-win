# MineMedia AI 도우미 — 강의노트 재료 (server.py 이름 공간에서 실행됨)
#   강의 영상(파일·유튜브)이나 지켜본 실시간 강의에서: 말(받아 적기) + 판서·슬라이드가 바뀔 때마다 캡처 + 캡처의 글자(Qwen-VL)
#   → 15분 단위 '재료'로 나눠 Claude 에게 줌 → Claude 가 강의노트를 씀 → notes 로 PC 에 md·html·docx 로 저장.

LECT = os.path.join(ROOT, "lectures")
os.makedirs(LECT, exist_ok=True)


def _small(im):
    import numpy as np
    return np.asarray(im.convert("L").resize((96, 54)), dtype=np.float32)


def _frac(a, b, m=None):
    """다른 칸 비율 (m: 볼 곳, 계속 움직이는 곳은 뺌)"""
    import numpy as np
    d = np.abs(a - b) > 22
    if m is None:
        return float(d.mean())
    return float((d & m).sum()) / max(1.0, float(m.sum()))


def _ink(im):
    """글씨·그림이 있는 칸 (바탕색과 크게 다른 곳)"""
    import numpy as np
    g = np.asarray(im.convert("L").resize((192, 108)), dtype=np.float32)
    ink = np.abs(g - np.median(g)) > 35
    # 꽉 찬 덩어리(앞을 지나가는 사람·사진)는 빼고 가는 글씨·선만: 12×12 칸 중 55% 넘게 찬 칸은 덩어리로 봄
    c = ink.reshape(9, 12, 16, 12).mean(axis=(1, 3))
    solid = np.repeat(np.repeat(c > 0.55, 12, axis=0), 12, axis=1)
    return ink & ~solid


def _cells_to(bad, k):
    import numpy as np
    return ~np.repeat(np.repeat(bad, k, axis=0), k, axis=1)


def _dhash(im):
    import numpy as np
    g = np.asarray(im.convert("L").resize((17, 16)), dtype=np.float32)
    return (g[:, 1:] > g[:, :-1]).ravel()


class KeyTracker:
    """판서·슬라이드 캡처: 화면이 멈춰 있을 때만 보고, 조금씩 더 쓰면 더 꽉 찬 상태로 바꿔 두다가
    크게 바뀌면(슬라이드 넘김·칠판 지움) 바로 앞 상태를 한 장으로 남김. 오래 계속 쓰면 3분마다 중간 상태도 남김."""

    DEFAULTS = {"change": 0.035, "big": 0.2, "max_age": 180.0, "motion": 0.02, "still_need": 2, "wait_motion": 60.0, "same": 0.004,
                "removed": 0.25, "gone_abs": 0.0008, "novel": 0.0015, "dup": 0.0008, "act": 0.22, "act_keep": 0.1, "act_all": 0.3, "cell_change": 0.03, "mask": True}

    def __init__(self, change=None, big=None, max_age=None, **kw):
        """기준값은 모두 바꿀 수 있음 (KeyTracker.DEFAULTS 참고, 순서표·lecture_prepare 의 options.tracker 로)"""
        o = dict(self.DEFAULTS)
        o.update({k: v for k, v in kw.items() if k in o and v is not None})
        for k, v in (("change", change), ("big", big), ("max_age", max_age)):
            if v is not None:
                o[k] = v
        self.o = o
        self.change, self.big, self.max_age = float(o["change"]), float(o["big"]), float(o["max_age"])
        self.prev = None
        self.still = 0
        self.last_stable_t = 0.0
        self.pend = None
        self.pend_ink = None
        self.pend_t0 = 0.0
        self.kept_s = None
        self.hashes = []
        self.act = None  # 16×9 칸마다 얼마나 자주 바뀌는지 (강사 얼굴 작은 창처럼 계속 움직이는 곳 찾기)
        self.bad = None
        self.ms, self.mi = None, None  # 볼 곳 (96×54, 192×108)

    def apply(self, o):
        """하는 중에 기준값 바꾸기"""
        self.o.update({k: v for k, v in (o or {}).items() if k in self.o and v is not None})
        self.change, self.big, self.max_age = float(self.o["change"]), float(self.o["big"]), float(self.o["max_age"])

    def _learn(self, s):
        import numpy as np
        if self.prev is None:
            return
        if not self.o["mask"]:
            return
        ch = ((np.abs(s - self.prev) > 22).reshape(9, 6, 16, 6).mean(axis=(1, 3)) > self.o["cell_change"]).astype(np.float32)
        self.act = ch if self.act is None else self.act * 0.94 + ch * 0.06
        bad = self.act > self.o["act"]
        if bad.mean() > self.o["act_all"]:  # 화면 대부분이 움직임 (카메라 촬영 강의): 가리지 않음
            bad[:] = False
        if self.bad is not None:
            bad |= self.bad & (self.act > self.o["act_keep"])  # 한 번 가린 곳은 조용해질 때까지 가림
        if bad.any():
            from scipy.ndimage import binary_dilation
            bad = binary_dilation(bad)
        self.bad = bad
        self.ms, self.mi = (_cells_to(bad, 6), _cells_to(bad, 12)) if bad.any() else (None, None)

    def feed(self, t, im):
        s = _small(im)
        self._learn(s)
        ink = _ink(im)
        if self.mi is not None:
            ink = ink & self.mi
        motion = _frac(s, self.prev, self.ms) if self.prev is not None else 1.0
        self.prev = s
        out = []
        if motion > self.o["motion"]:
            self.still = 0
            if t - self.last_stable_t < self.o["wait_motion"]:  # 움직이는 중 (사람이 지나감 등): 멈출 때까지 기다림
                return out
        else:
            self.still += 1
            if self.still < self.o["still_need"]:
                return out
        self.last_stable_t = t
        if self.pend is None:
            if self.novel(s, ink):
                self.pend, self.pend_t0, self.pend_ink = (t, im, s), t, ink
            return out
        d = _frac(s, self.pend[2], self.ms)
        if d <= self.o["same"]:
            return out
        old = self.pend_ink if self.mi is None else self.pend_ink & self.mi
        gone = float((old & ~ink).sum())
        removed = gone / max(1.0, float(old.sum()))
        if d > self.big * 2.5 or removed > self.o["removed"] or gone / old.size > self.o["gone_abs"]:
            # 장면이 바뀜(슬라이드 넘김·칠판 지움): 있던 글씨가 많이 사라짐 → 앞 상태를 한 장으로
            c = self.commit()
            if c:
                out.append(c)
            if self.novel(s, ink):
                self.pend, self.pend_t0, self.pend_ink = (t, im, s), t, ink
        else:
            # 조금씩 더 씀: 더 꽉 찬 상태로 바꿔 둠
            self.pend, self.pend_ink = (t, im, s), ink
            if t - self.pend_t0 > self.max_age:
                c = self.commit()
                if c:
                    out.append(c)
        return out

    def novel(self, s, ink):
        """남겨 둔 장면들과 다른 내용인지 (글씨 칸 기준)"""
        if self.kept_s is not None and _frac(s, self.kept_s, self.ms) > self.change:
            return True
        m = self.mi
        return all(float(((ink ^ k) if m is None else ((ink ^ k) & m)).sum()) / ink.size > self.o["novel"] for k in self.hashes[-60:])

    def commit(self):
        if not self.pend:
            return None
        t, im, s = self.pend
        ink = self.pend_ink
        self.pend = None
        self.kept_s = s
        if ink is not None and any(float((ink ^ k).sum()) / ink.size < self.o["dup"] for k in self.hashes[-60:]):  # 거의 같은 장면은 한 번만
            return None
        if ink is not None:
            self.hashes.append(ink)
        return (t, im)

    def finish(self):
        c = self.commit()
        return [c] if c else []


def frames_16x9(src, fps=1.0, size=(1280, 720), start=0.0, end=None, j=None, hw=True, keyonly=True):
    """(시각, 그림): keyonly 면 키프레임만 풀어서 빠르게 (슬라이드·판서는 이걸로 충분). 그래픽카드(NVDEC)로 풀고, 안 되면 CPU 로"""
    from PIL import Image
    w, h = size
    use_hw = hw and not FAKE and device() == "cuda"
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error"] + (["-skip_frame", "nokey"] if keyonly else [])
    if use_hw:
        cmd += ["-hwaccel", "cuda"]
    if start > 0:
        cmd += ["-ss", "%.2f" % start]
    cmd += ["-i", src]
    if end:
        cmd += ["-t", "%.2f" % max(0.1, end - start)]
    cmd += ["-an", "-vf", "fps=%g,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2" % (fps, w, h, w, h),
            "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    p = job_proc(j, subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, creationflags=NOWIN))
    n, i = w * h * 3, 0
    try:
        while True:
            check_cancel(j)
            b = p.stdout.read(n)
            if len(b) < n:
                break
            yield start + i / fps, Image.frombuffer("RGB", (w, h), b, "raw", "RGB", 0, 1).copy()
            i += 1
    finally:
        try:
            p.kill()
        except Exception:
            pass
        p.stdout.close()
        p.wait()
    if i == 0 and use_hw and not (j and j.get("cancel")):
        log("그래픽카드로 영상 풀기 실패 → CPU 로", src[:80])
        yield from frames_16x9(src, fps, size, start, end, j, hw=False, keyonly=keyonly)


def sample_windows(dur, n=3, sec=60.0):
    """표본: 영상 곳곳(앞·가운데·뒤 …)에서 sec 초씩 n 곳"""
    if not dur or dur <= n * sec * 1.2:
        return [(0.0, dur or None)]
    return [(max(0.0, dur * (i + 0.5) / n - sec / 2), min(dur, dur * (i + 0.5) / n + sec / 2)) for i in range(n)]


def scan_slides(j, src, dur, fps, d, size, p0=0.02, p1=0.32, kt=None, chunks=None, windows=None):
    """영상을 몇 조각으로 나눠 동시에 받아(내려받는 속도가 한 줄로는 느림) 판서·슬라이드 장면 고르기.
    → [{t, path}] (시각 순), 계속 움직여서 가린 칸(강사 얼굴 작은 창 등)"""
    n = 1 if not dur or dur < 240 else min(4, max(2, int(dur // 300)))
    if chunks:
        n = max(1, min(8, int(chunks)))
    bounds = [(dur * i / n, dur * (i + 1) / n) for i in range(n)] if n > 1 and dur else [(0.0, None)]
    if windows:  # 표본: 정한 구간들만
        bounds = list(windows)
    n = len(bounds)
    res, bads, done, errs = [[] for _ in range(n)], [None] * n, [0.0] * n, []

    def run(i):
        st, en = bounds[i]
        tr = KeyTracker(**(kt or {}))

        def keep(t, im):
            pth = os.path.join(d, "raw_%d_%07.1f.jpg" % (i, t))
            im.save(pth, quality=90)
            res[i].append({"t": round(t, 1), "path": pth})
            peek_add(j, t, pth)

        tv = 0
        try:
            for t, im in frames_16x9(src, fps, size, st, en, j):
                tn, tv = tune_of(j, tv)
                if tn and tn.get("tracker"):
                    tr.apply(tn["tracker"])
                for tt, ii in tr.feed(t, im):
                    keep(tt, ii)
                done[i] = t - st
            for tt, ii in tr.finish():
                keep(tt, ii)
        except Cancelled:
            pass
        except Exception as e:
            errs.append(e)
            log("장면 고르기 조각 실패", i, repr(e))
        bads[i] = tr.bad

    ths = [threading.Thread(target=run, args=(i,), daemon=True) for i in range(n)]
    for t in ths:
        t.start()
    while any(t.is_alive() for t in ths):
        time.sleep(1)
        got = sum(len(r) for r in res)
        span = sum((b[1] or dur) - b[0] for b in bounds) if dur else 0
        if span:
            prog(j, p0 + (p1 - p0) * min(1.0, sum(done) / span), "판서·슬라이드 장면 고르는 중 %s / %s (%d장, %d곳 동시에)" % (fmt_t(sum(done)), fmt_t(span), got, n))
        else:
            prog(j, p0, "판서·슬라이드 장면 고르는 중 (%d장)" % got)
    check_cancel(j)
    kfs = sorted([k for r in res for k in r], key=lambda k: k["t"])
    if errs and not kfs:
        raise errs[0]
    bad = None
    for b in bads:
        if b is not None:
            bad = b.copy() if bad is None else (bad | b)
    return kfs, bad


def _ink_hi(im):
    """중복 비교용 글씨 칸 (384×216)"""
    import numpy as np
    g = np.asarray(im.convert("L").resize((384, 216)), dtype=np.float32)
    return np.abs(g - np.median(g)) > 35


def dedup_keyframes(kfs, d, bad=None, gone_max=0.04, add_max=0.04):
    """비슷한 캡처는 하나로. 글씨가 지워지지 않고 더해지기만 했으면(밑줄·펜 표시·한 줄 더) 같은 화면:
    이어진 것은 뒤 것(더 쓴 상태)을 남기고 시각은 처음 것, 앞에서 나왔던 화면이 다시 나오면 빼고 그 시각만 적어 둠.
    계속 움직이는 칸(강사 얼굴 작은 창)은 보지 않음. (실제 강의: 같은 화면 지워진 글씨 ≤3%, 다른 슬라이드 ≥27%)"""
    import numpy as np
    from PIL import Image
    if not kfs:
        return kfs
    ims = [Image.open(k["path"]) for k in kfs]
    S = [_small(im) for im in ims]
    if len(S) >= 6:  # 캡처들 사이에서 거의 매번 바뀐 칸도 가림
        ch = np.array([((np.abs(S[i] - S[i - 1]) > 22).reshape(9, 6, 16, 6).mean(axis=(1, 3)) > 0.03) for i in range(1, len(S))]).mean(axis=0)
        est = (ch > 0.6) & (ch > 2 * max(0.05, float(np.median(ch))))
        if 0 < est.mean() <= 0.25:
            bad = est if bad is None else (bad | est)
    m = _cells_to(bad, 24) if bad is not None and bad.any() else None
    I = []
    for im in ims:
        x = _ink_hi(im)
        I.append(x if m is None else x & m)
    out = []
    for k, a in zip(kfs, I):
        hit = None
        for o in reversed(out[-80:]):
            b = o["_i"]
            gone = float((b & ~a).sum()) / max(1.0, float(b.sum()))
            add = float((a & ~b).sum()) / max(1.0, float(a.sum()))
            if gone <= gone_max and (o is out[-1] or add <= add_max):
                hit = o
                break
        if hit is None:
            k["_i"] = a
            out.append(k)
            continue
        if hit is out[-1]:
            old = hit["path"]
            hit["path"], hit["_i"], hit["t_end"] = k["path"], a, k["t"]
        else:
            hit.setdefault("again", []).append(k["t"])
            old = k["path"]
        try:
            os.remove(old)
        except Exception:
            pass
    # 한 번 더: 펜 표시가 나중에 더해져 같아진 화면(다시 나온 슬라이드)도 합침
    out2 = []
    for k in out:
        a, hit = k["_i"], None
        for o in out2:
            b = o["_i"]
            if float((b & ~a).sum()) / max(1.0, float(b.sum())) <= gone_max and float((a & ~b).sum()) / max(1.0, float(a.sum())) <= add_max:
                hit = o
                break
        if hit is None:
            out2.append(k)
            continue
        hit.setdefault("again", []).extend([k["t"]] + k.get("again", []))
        try:
            os.remove(k["path"])
        except Exception:
            pass
    out = out2
    for i, k in enumerate(out, 1):
        k.pop("_i", None)
        np_ = os.path.join(d, "kf_%03d.jpg" % i)
        if k["path"] != np_:
            os.replace(k["path"], np_)
        k.update({"n": i, "path": np_, "ocr": None})
    return out


OCR_PROMPT = ("This is a frame from a lecture. Transcribe everything written on the board or slide, keeping the structure "
              "(titles, bullet points, numbered steps). Write math in LaTeX between $ signs. Describe any diagram, graph or picture in one short line in [brackets]. "
              "Ignore video-player buttons, logos and subtitles burned in at the very bottom. If there is no board or slide content, output nothing.")


def ocr_lecture(im, prompt=None):
    if FAKE:
        return "시험 판서: $E = mc^2$"
    L = llm()
    with use_lock("llm"):
        return llm_gen(L, prompt or OCR_PROMPT, images=[im], max_new=700)


_WOCR = [None]  # Windows 기본 글자 인식 엔진 (못 쓰면 False)


def win_ocr(im):
    """Windows 에 들어 있는 글자 인식(Windows.Media.Ocr): 그래픽카드 없이 한 장 1초 안. 못 쓰면 None"""
    if FAKE:
        if os.environ.get("MINEMEDIA_FAKE_OCR") == "hash":  # 시험: 그림이 다르면 다른 글
            import numpy as np
            return "글자%d" % int(np.asarray(im.convert("L").resize((8, 4))).mean() // 4)
        return os.environ.get("MINEMEDIA_FAKE_OCR", "시험 슬라이드 글자\n자율신경계 · 교감신경")
    if not IS_WIN or _WOCR[0] is False:
        return None
    try:
        try:  # 이 스레드에서 WinRT (이미 됐으면 그대로)
            from winrt._winrt import init_apartment, MTA
            init_apartment(MTA)
        except Exception:
            pass
        from winrt.windows.media.ocr import OcrEngine
        from winrt.windows.globalization import Language
        from winrt.windows.graphics.imaging import SoftwareBitmap, BitmapPixelFormat, BitmapAlphaMode
        if _WOCR[0] is None:
            eng = None
            for code in ("ko", "ko-KR"):
                try:
                    if OcrEngine.is_language_supported(Language(code)):
                        eng = OcrEngine.try_create_from_language(Language(code))
                        break
                except Exception:
                    pass
            eng = eng or OcrEngine.try_create_from_user_profile_languages()
            if eng is None:
                raise RuntimeError("이 Windows 에 글자 인식 언어가 없음")
            _WOCR[0] = eng
            log("Windows 글자 인식", eng.recognizer_language.language_tag)
        eng = _WOCR[0]
        w, h = im.size
        mx = 2.0
        try:
            mx = min(mx, float(OcrEngine.max_image_dimension) / max(w, h))
        except Exception:
            pass
        if mx > 1.1:  # 작은 글씨는 키워서 읽으면 더 정확
            im = im.resize((int(w * mx), int(h * mx)))
            w, h = im.size
        sb = SoftwareBitmap.create_copy_from_buffer(im.convert("RGBA").tobytes("raw", "BGRA"), BitmapPixelFormat.BGRA8, w, h, BitmapAlphaMode.PREMULTIPLIED)
        r = eng.recognize_async(sb).get()
        return "\n".join(l.text for l in r.lines)
    except Exception as e:
        log("Windows 글자 인식을 못 씀 → AI 모델로 읽음", repr(e), traceback.format_exc()[-600:])
        _WOCR[0] = False
        return None


MATH_RE = re.compile(r"[∑∫√∞∂≤≥≠±∏∆∇∈∀∃]|[A-Za-z0-9)\]]\s*[=<>]\s*[-A-Za-z0-9(\[]|\^\s*[0-9a-z(]|\\frac|\b[a-z]\([a-z]\)|\b\d+\s*/\s*\d+\b")


def needs_llm(txt, im):
    """수식이 있거나(가벼운 글자 인식은 수식을 못 읽음), 손글씨 판서라 거의 못 읽었으면 AI 모델로"""
    if txt is None:
        return "글자 인식 없음"
    if len(MATH_RE.findall(txt)) >= 2:
        return "수식"
    if float(_ink(im).mean()) > 0.03 and len(re.sub(r"\s", "", txt)) < 25:
        return "손글씨"
    return ""


def save_material(key, m):
    d = os.path.join(LECT, key)
    os.makedirs(d, exist_ok=True)
    json.dump(m, open(os.path.join(d, "material.json"), "w", encoding="utf-8"), ensure_ascii=False)


def load_material(key):
    p = os.path.join(LECT, re.sub(r"[^\w-]", "", key or ""), "material.json")
    if not os.path.exists(p):
        raise RuntimeError("그런 강의 재료가 없습니다: %s (lecture_prepare 를 먼저)" % key)
    return json.load(open(p, encoding="utf-8"))


def summary(key, m, part_min=15):
    dur = m.get("duration") or 0
    return {"id": key, "title": m.get("title"), "duration": fmt_t(dur), "keyframes": len(m["keyframes"]), "transcript_from": m.get("transcript_from"),
            "started": m.get("started"),
            "transcript_chars": sum(len(s["text"]) for s in m["segments"]), "parts": max(1, int(math.ceil(dur / (part_min * 60.0)))) if dur else 1,
            "part_minutes": part_min, "ocr": m.get("ocr", True), "quality": m.get("quality"), "sample": m.get("sample")}


def text_garbage(t):
    """글자 인식이 깨진 정도: 한글·영문·숫자·흔한 기호가 아닌 글자 비율"""
    t = re.sub(r"\s", "", t or "")
    if not t:
        return 0.0
    ok = len(re.findall(r"[가-힣A-Za-z0-9.,:;()\[\]{}%+\-*/=<>'\"?!·•~→←↑↓$\\^_|&#@]", t))
    return round(1 - ok / len(t), 3)


def lecture_quality(m, span=None):
    """재료가 쓸 만한지 Claude 가 판단할 수치와 경고 (본 실행 전에 꼭 볼 것)"""
    from PIL import Image
    kfs, segs = m["keyframes"], m.get("segments") or []
    dur = span or m.get("duration") or 1
    q = {"captures": len(kfs), "captures_per_min": round(len(kfs) / max(1.0, dur / 60), 2)}
    warn = []
    # 이웃한 캡처끼리 닮은 정도 (지워진 글씨가 적으면 사실상 같은 화면)
    sim = 0
    inks = []
    for k in kfs:
        try:
            inks.append(_ink_hi(Image.open(k["path"])))
        except Exception:
            inks.append(None)
    for a, b in zip(inks, inks[1:]):
        if a is not None and b is not None:
            gone = float((a & ~b).sum()) / max(1.0, float(a.sum()))
            if gone < 0.08:
                sim += 1
    q["similar_neighbors"] = sim
    texts = [k.get("ocr") or "" for k in kfs if k.get("ocr_by") not in (None, "none")]
    if texts:
        g = [text_garbage(t) for t in texts]
        q["ocr_garbage_avg"] = round(sum(g) / len(g), 3)
        q["ocr_empty"] = sum(1 for t in texts if len(t.strip()) < 5)
        if q["ocr_garbage_avg"] > 0.15:
            warn.append("화면 글자 인식이 많이 깨짐 (%.0f%%) → ocr=ai 나 ocr_prompt, 또는 size=1080 확인" % (q["ocr_garbage_avg"] * 100))
        if q["ocr_empty"] > len(texts) / 2:
            warn.append("글자가 거의 없는 캡처가 절반 넘음 (판서·그림 위주거나 사람 화면만 잡힘)")
    if q["captures_per_min"] > 3:
        warn.append("캡처가 많음 (분당 %.1f장) → 같은 화면이 반복되는지 모아 보기로 확인, tracker.novel·dedup_gone 올리기" % q["captures_per_min"])
    if sim > max(2, len(kfs) // 4):
        warn.append("이웃한 캡처 %d쌍이 거의 같음 → dedup_gone 올리기 또는 tracker.act 낮추기(움직이는 작은 창)" % sim)
    if q["captures_per_min"] < 0.2 and dur > 300:
        warn.append("캡처가 아주 적음 → 슬라이드를 놓쳤는지 확인 (tracker.change·removed 낮추기, 화면 대부분이 움직이면 mask=false)")
    if segs:
        chars = sum(len(x["text"]) for x in segs)
        q["speech_chars_per_min"] = round(chars / max(1.0, dur / 60))
        gaps = [b["start"] - a.get("end", a["start"]) for a, b in zip(segs, segs[1:])]
        q["speech_gaps_over_60s"] = sum(1 for g in gaps if g > 60)
        if q["speech_chars_per_min"] < 80:
            warn.append("말이 아주 적음 (분당 %d자) → 소리 언어(lang)·자막 확인" % q["speech_chars_per_min"])
    else:
        warn.append("말(자막·받아 적기)이 없음")
    q["warnings"] = warn
    return q


def ocr_all(j, kfs, p0=0.55, p1=0.95, engine="auto", prompt=None):
    """캡처 글자: 보통 글자는 Windows 글자 인식(빠름), 수식·손글씨만 AI 모델(느림). engine: auto·fast·ai·none"""
    if engine == "none":
        for k in kfs:
            k["ocr"], k["ocr_by"] = "", "none"
        return kfs
    from PIL import Image
    ok_n, n_llm = 0, 0
    for i, k in enumerate(kfs):
        if k.get("ocr") is not None:
            continue
        prog(j, p0 + (p1 - p0) * i / max(1, len(kfs)), "화면 글자 읽는 중 %d/%d%s" % (i + 1, len(kfs), " (수식은 AI 모델로 %d장)" % n_llm if n_llm else ""))
        try:
            im = Image.open(k["path"]).convert("RGB")
            txt = win_ocr(im) if engine != "ai" else None
            why = "AI 로 정함" if engine == "ai" else ("" if engine == "fast" and txt is not None else needs_llm(txt, im))
            if why:
                check_cancel(j)
                k["ocr"], k["ocr_by"] = ocr_lecture(im, prompt).strip(), "llm"
                k["ocr_why"] = why
                n_llm += 1
            else:
                k["ocr"], k["ocr_by"] = txt.strip(), "windows"
            ok_n += 1
        except Cancelled:
            raise
        except Exception as e:
            k["ocr"] = ""
            k["ocr_error"] = friendly(e)
            log("판서 읽기 실패", repr(e))
            if "메모리" in k["ocr_error"] or ok_n == 0 and i >= 2:
                break
    return kfs


def task_lecture(j, a):
    """강의 영상 → 재료 (src: 화면을 읽을 영상, audio_src: 소리, segments: 이미 있는 자막)"""
    import glob
    src = a["src"]
    op0 = a.get("options") or {}
    smp = op0.get("sample")
    key = "v_" + src_key(src, "lec4") + ("_sample" if smp else "")
    d = os.path.join(LECT, key)
    if os.path.exists(os.path.join(d, "material.json")) and not a.get("redo") and not smp:
        m = load_material(key)
        return summary(key, m)
    os.makedirs(d, exist_ok=True)
    for f in glob.glob(os.path.join(d, "kf_*.jpg")) + glob.glob(os.path.join(d, "raw_*.jpg")):
        try:
            os.remove(f)
        except Exception:
            pass
    t0 = time.time()
    op = a.get("options") or {}  # Claude 가 정하는 세부값 (없으면 기본)
    dur = media_duration(src) or media_duration(a.get("audio_src") or src)
    fps = float(op.get("fps") or (1.0 if dur < 7200 else 0.5))
    size = SIZES.get(str(op.get("size") or ("1080" if a.get("hd", True) else "720")), (1920, 1080)) if "SIZES" in globals() else (1920, 1080)
    prog(j, 0.02, "판서·슬라이드 장면 고르는 중")
    wins = None
    if op.get("sample"):  # 연습: 곳곳에서 짧게
        sv = op["sample"] if isinstance(op["sample"], dict) else {}
        wins = sample_windows(dur, int(sv.get("windows") or 3), float(sv.get("seconds") or 90))
    raw, bad = scan_slides(j, src, dur, fps, d, size, kt=op.get("tracker"), chunks=op.get("chunks"), windows=wins)
    if op.get("dedup", True):
        kfs = dedup_keyframes(raw, d, bad, gone_max=float(op.get("dedup_gone") or 0.04), add_max=float(op.get("dedup_add") or 0.04))
    else:
        kfs = dedup_keyframes(raw, d, bad, gone_max=-1, add_max=-1)
    t_scan = time.time() - t0
    log("강의 장면", len(raw), "→", len(kfs), "장", round(t_scan, 1), "s")
    # 말
    segs = a.get("segments")
    if segs and wins:
        segs = [x for x in segs if any(w[0] <= x["start"] <= (w[1] or 1e12) for w in wins)]
    if not segs and wins:
        prog(j, 0.33, "말 받아 적는 중 (표본 구간만)")
        segs = []
        for w0, w1 in wins:
            try:
                segs += task_transcribe(j, {"src": a.get("audio_src") or src, "lang": a.get("lang"), "start": w0, "end": w1})["segments"]
            except Cancelled:
                raise
            except Exception as e:
                if "소리" not in str(e):
                    raise
    if not segs and not wins:
        prog(j, 0.33, "말 받아 적는 중 (Whisper)")
        try:
            res = task_transcribe(j, {"src": a.get("audio_src") or src, "lang": a.get("lang")})
            segs = res["segments"]
            dur = dur or res.get("duration") or 0
        except Cancelled:
            raise
        except Exception as e:
            if "소리" not in str(e):
                raise
            segs = []  # 소리 없는 영상: 화면만으로
    prog(j, 0.55, "화면 글자 읽는 중")
    t1 = time.time()
    ocr_all(j, kfs, engine=op.get("ocr") or "auto", prompt=op.get("ocr_prompt"))
    m = {"title": a.get("title") or "", "source": a.get("source") or src, "duration": dur, "segments": segs, "keyframes": kfs, "made": time.time(),
         "timing": {"scan_s": round(t_scan), "ocr_s": round(time.time() - t1), "total_s": round(time.time() - t0), "raw_frames": len(raw),
                    "llm_frames": sum(1 for k in kfs if k.get("ocr_by") == "llm")}}
    span = sum((w[1] or dur) - w[0] for w in wins) if wins else dur
    m["quality"] = lecture_quality(m, span)
    if wins:
        m["sample"] = {"windows": [[fmt_t(w[0]), fmt_t(w[1] or dur)] for w in wins], "seconds": round(span)}
    save_material(key, m)
    r = summary(key, m)
    r["timing"] = m["timing"]
    r["quality"] = m["quality"]
    if wins:
        r["sample"] = m["sample"]
        r["full_estimate_seconds"] = round(m["timing"]["total_s"] * dur / max(1.0, span))
        r["note"] = "연습(표본) 결과입니다: 모아 보기·quality·lecture_part 로 자료가 쓸 만한지 판단 → 설정을 고쳐 다시 연습하거나, options 에서 sample 을 빼고 본 실행."
        from PIL import Image
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        r["sheet"] = contact_sheet([(Image.open(k["path"]), "#%d %s" % (k["n"], fmt_t(k["t"]))) for k in kfs[:24]], sp, cols=4, tile=300)
    return r


def task_lecture_watch(j, a):
    """지켜보기(lecture=true)로 모은 실시간 강의 → 재료"""
    w = watch_get({"id": a.get("id", "")})
    key = "w_" + w.id
    kfs = [dict(k) for k in getattr(w, "slides", [])]
    old = {}
    try:
        old = {k["n"]: k for k in load_material(key)["keyframes"]}
    except Exception:
        pass
    for k in kfs:
        if k["n"] in old and old[k["n"]].get("ocr") is not None:
            k["ocr"] = old[k["n"]]["ocr"]
            k["ocr_by"] = old[k["n"]].get("ocr_by")
    ocr_all(j, kfs, 0.1, 0.6)
    vt = getattr(w, "vt", lambda t: t - w.started)
    sp = getattr(w, "speed", 1.0)
    segs = [{"start": round(vt(t), 1), "end": round(vt(t) + 5 * sp, 1), "text": s} for t, s in w.lines]
    acc = "실시간 받아 적기"
    vfile = getattr(w, "video_path", None)
    if vfile and os.path.exists(vfile) and w.stop_ev.is_set() and a.get("accurate", True) is not False:
        try:  # 녹화본은 원래 배속으로 되돌려져 있어 받아 적기가 정확함
            prog(j, 0.62, "녹화본을 처음부터 다시 받아 적는 중 (원래 빠르기)")
            res = task_transcribe(j, {"src": vfile, "lang": a.get("lang") or w.lang})
            off = w.rec_vt0 or 0.0
            segs = [{"start": round(x["start"] + off, 1), "end": round(x["end"] + off, 1), "text": x["text"]} for x in res["segments"]]
            acc = "녹화본을 다시 받아 적음"
        except Exception as e:
            log("녹화본 다시 받아 적기 실패", repr(e))
    elif w.rec_path and os.path.exists(w.rec_path) and a.get("accurate", True) is not False:
        if not w.stop_ev.is_set():
            acc = "실시간 받아 적기 (녹음은 지켜보기를 멈춘 뒤 다시 하면 더 정확히 받아 적음)"
        else:
            try:
                prog(j, 0.62, "녹음을 처음부터 다시 받아 적는 중 (더 정확하게)")
                res = task_transcribe(j, {"src": w.rec_path, "lang": a.get("lang") or w.lang})
                r0 = w.rec_start or w.started
                segs = [{"start": round(vt(r0 + x["start"]), 1), "end": round(vt(r0 + x["end"]), 1), "text": x["text"]} for x in res["segments"]]
                acc = "녹음을 다시 받아 적음"
            except Exception as e:
                log("녹음 다시 받아 적기 실패", repr(e))
    m = {"title": a.get("title") or w.title or w.name, "source": "지켜보기 " + w.name, "duration": vt(time.time()) - vt(w.started), "segments": segs, "keyframes": kfs,
         "made": time.time(), "live": True, "transcript_from": acc, "recording": w.rec_path, "video_file": vfile,
         "started": time.strftime("%Y-%m-%d %H:%M", time.localtime(w.started))}
    save_material(key, m)
    return summary(key, m)


FILLER = re.compile(r"(?<![가-힣])(음+|어+|아+|그+|뭐|이제|그러니까|약간|막)(?![가-힣])[,.]?\s*")


def lecture_part(q):
    key = q.get("id", "")
    m = load_material(key)
    pm = float(q.get("minutes") or 15)
    part = max(1, int(q.get("part") or 1))
    level = q.get("level") or "detail"
    t0, t1 = (part - 1) * pm * 60, part * pm * 60
    parts = summary(key, m, int(pm))["parts"]
    grp = 30 if level == "detail" else 60
    lines, cur, cur_t = [], "", None
    for s in m["segments"]:
        if not (t0 <= s["start"] < t1):
            continue
        txt = s["text"].strip()
        if level != "detail":
            txt = FILLER.sub("", txt)
        if cur_t is None:
            cur_t = s["start"]
        elif s["start"] - cur_t >= grp:
            lines.append("[%s] %s" % (fmt_t(cur_t), cur.strip()))
            cur, cur_t = "", s["start"]
        cur += " " + txt
    if cur.strip():
        lines.append("[%s] %s" % (fmt_t(cur_t), cur.strip()))
    kfs = [k for k in m["keyframes"] if t0 <= k["t"] < t1]
    board = []
    for k in kfs:
        o = (k.get("ocr") or "").strip()
        if level != "detail" and len(o) > 500:
            o = o[:500] + "…"
        board.append("판서·화면 #%d [%s]%s" % (k["n"], fmt_t(k["t"]), (":\n" + o) if o else " (글자 없음 — 그림을 봐야 함)"))
    out = {"id": key, "title": m.get("title"), "part": part, "parts": parts, "range": "%s ~ %s" % (fmt_t(t0), fmt_t(min(t1, m.get("duration") or t1))),
           "level": level, "transcript": "\n".join(lines), "board": "\n\n".join(board), "keyframe_numbers": [k["n"] for k in kfs]}
    if level == "detail" and kfs:
        from PIL import Image
        sheet = os.path.join(CACHE, "lect_%s_%d_%s.jpg" % (key, part, uuid.uuid4().hex[:6]))
        contact_sheet([(Image.open(k["path"]), "#%d %s" % (k["n"], fmt_t(k["t"]))) for k in kfs[:24]], sheet, cols=4, tile=300)
        out["sheet"] = sheet
    return 200, out


def lecture_frame(q):
    m = load_material(q.get("id", ""))
    n = int(q.get("n") or 0)
    for k in m["keyframes"]:
        if k["n"] == n:
            return 200, {"path": k["path"], "t": fmt_t(k["t"]), "ocr": k.get("ocr")}
    raise RuntimeError("그런 번호의 캡처가 없습니다 (1~%d)" % len(m["keyframes"]))


def lecture_list(q):
    out = []
    for k in sorted(os.listdir(LECT)):
        try:
            out.append(summary(k, load_material(k)))
        except Exception:
            pass
    return 200, {"lectures": out}


# ---------------- 노트 저장 (md · html · docx) ----------------
# Claude 가 쓴 마크다운에서:
#   ![설명](kf:12)                    캡처 12번 그대로
#   ![설명](kf:12?crop=10,20,60,80)   캡처의 그 부분만 (왼·위·오른·아래, 백분율)
#   ![설명](kf:12?w=35)               폭(쪽 너비의 %) — '다시 그린 그림 + 원본 작게' 에
#   ```chart {JSON} ```               그래프·차트를 다시 그림 (function·line·bar·hbar·scatter·pie, approx=true 면 '대략')
#   ```svg <svg>…</svg> ```           도식(흐름도·관계도)을 다시 그림 (Claude 가 쓴 SVG)
#   $…$ · $$…$$                       수식 → 웹 페이지는 MathJax, Word 는 진짜 Word 수식(안 되면 수식 그림)

MATH_NS = "http://schemas.openxmlformats.org/officeDocument/2006/math"


def _protect_math(md):
    keep = []

    def sub(m):
        keep.append(m.group(0))
        return "\x00M%d\x00" % (len(keep) - 1)
    md2 = re.sub(r"\$\$.+?\$\$|\$[^$\n]+?\$", sub, md, flags=re.S)
    return md2, keep


def _font_name():
    return "Malgun Gothic" if IS_WIN else "Noto Sans CJK KR"


def _mpl():
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt
    from matplotlib import font_manager
    names = {f.name for f in font_manager.fontManager.ttflist}
    for fam in ("Malgun Gothic", "Noto Sans CJK KR", "Noto Sans CJK JP", "NanumGothic"):
        if fam in names:
            plt.rcParams["font.family"] = fam
            break
    plt.rcParams["axes.unicode_minus"] = False
    return plt


_SAFE_FUNCS = {"sin", "cos", "tan", "arcsin", "arccos", "arctan", "sinh", "cosh", "tanh", "exp", "log", "log10", "log2", "sqrt", "abs", "floor", "ceil",
               "sign", "maximum", "minimum", "where", "heaviside"}


def safe_expr(expr):
    """그래프 식 (x 의 함수)을 안전하게 숫자 함수로: 사칙연산·거듭제곱·정해진 수학 함수만"""
    import ast
    import numpy as np
    e = expr.replace("^", "**").replace("π", "pi")
    e = re.sub(r"^\s*y\s*=\s*", "", e)
    tree = ast.parse(e, mode="eval")
    ok_nodes = (ast.Expression, ast.BinOp, ast.UnaryOp, ast.Call, ast.Name, ast.Load, ast.Constant, ast.Add, ast.Sub, ast.Mult, ast.Div,
                ast.Pow, ast.Mod, ast.USub, ast.UAdd, ast.FloorDiv, ast.Compare, ast.Gt, ast.Lt, ast.GtE, ast.LtE)
    for n in ast.walk(tree):
        if not isinstance(n, ok_nodes):
            raise RuntimeError("그래프 식에 쓸 수 없는 것: %s" % type(n).__name__)
        if isinstance(n, ast.Name) and n.id not in _SAFE_FUNCS | {"x", "pi", "e"}:
            raise RuntimeError("그래프 식에 모르는 이름: %s" % n.id)
        if isinstance(n, ast.Call) and not (isinstance(n.func, ast.Name) and n.func.id in _SAFE_FUNCS):
            raise RuntimeError("그래프 식에 쓸 수 없는 함수")
    code = compile(tree, "<식>", "eval")
    env = {k: getattr(np, k) for k in _SAFE_FUNCS if hasattr(np, k)}
    env.update(pi=np.pi, e=np.e, abs=np.abs, __builtins__={})

    def f(x):
        with np.errstate(all="ignore"):
            y = eval(code, env, {"x": x})
        return np.broadcast_to(np.asarray(y, dtype=float), np.shape(x)).astype(float)
    return f


def draw_chart(spec, path):
    """```chart``` 설명서 → PNG"""
    import numpy as np
    plt = _mpl()
    t = (spec.get("type") or "line").lower()
    fig, ax = plt.subplots(figsize=(float(spec.get("width_in") or 7), float(spec.get("height_in") or 4.2)), dpi=150)
    try:
        if t == "function":
            x0, x1 = (spec.get("x") or [-5, 5])[:2]
            for fn in spec.get("functions") or [{"expr": spec.get("expr", "x")}]:
                a, b = (fn.get("x") or [x0, x1])[:2]
                xs = np.linspace(float(a), float(b), 800)
                ys = safe_expr(str(fn["expr"]))(xs)
                ys[~np.isfinite(ys)] = np.nan
                if spec.get("y"):
                    lo, hi = spec["y"][:2]
                    ys[(ys < lo - (hi - lo)) | (ys > hi + (hi - lo))] = np.nan
                ax.plot(xs, ys, label=fn.get("label") or fn["expr"], linewidth=2, linestyle=fn.get("style") or "-")
            ax.axhline(0, color="#888", linewidth=0.8)
            ax.axvline(0, color="#888", linewidth=0.8)
            if spec.get("y"):
                ax.set_ylim(*spec["y"][:2])
            for p in spec.get("points") or []:
                ax.plot([p["x"]], [p["y"]], "o", color=p.get("color") or "#d33")
                if p.get("label"):
                    ax.annotate(p["label"], (p["x"], p["y"]), textcoords="offset points", xytext=(6, 6))
            if spec.get("equal_aspect"):
                ax.set_aspect("equal", adjustable="datalim")
        elif t == "pie":
            s0 = (spec.get("series") or [{}])[0]
            ax.pie(s0.get("values") or [], labels=spec.get("labels"), autopct="%1.0f%%", startangle=90, counterclock=False)
            ax.axis("equal")
        else:
            labels = spec.get("labels") or []
            series = spec.get("series") or []
            n = max(1, len(series))
            idx = np.arange(len(labels))
            for k, sr in enumerate(series):
                v = [float(z) if z is not None else np.nan for z in sr.get("values") or []]
                name = sr.get("name")
                if t == "bar":
                    w = 0.8 / n
                    ax.bar(idx + (k - (n - 1) / 2) * w, v, w, label=name)
                elif t == "hbar":
                    w = 0.8 / n
                    ax.barh(idx + (k - (n - 1) / 2) * w, v, w, label=name)
                elif t == "scatter":
                    xs = sr.get("x") or list(range(len(v)))
                    ax.scatter(xs, v, label=name)
                else:
                    ax.plot(idx if labels else range(len(v)), v, marker="o", label=name, linewidth=2)
            if labels and t in ("bar", "line"):
                ax.set_xticks(idx)
                ax.set_xticklabels(labels, rotation=30 if max((len(str(l)) for l in labels), default=0) > 6 else 0)
            if labels and t == "hbar":
                ax.set_yticks(idx)
                ax.set_yticklabels(labels)
        if t != "pie":
            ax.set_xlabel(spec.get("xlabel") or "")
            ax.set_ylabel(spec.get("ylabel") or "")
            ax.grid(spec.get("grid", True), alpha=0.3)
        title = spec.get("title") or ""
        if title:
            ax.set_title(title)
        h, l = ax.get_legend_handles_labels()
        if len(h) > 1 or (len(h) == 1 and t == "function" and spec.get("legend", True)):
            ax.legend()
        fig.tight_layout()
        if spec.get("approx"):
            fig.subplots_adjust(top=0.86)
            fig.text(0.99, 0.985, "대략 다시 그림 (원본 화면에서 읽은 값)", ha="right", va="top", fontsize=8, color="#888")
        fig.savefig(path)
    finally:
        plt.close(fig)
    return path


def draw_svg(svg, path):
    import resvg_py
    if "<svg" not in svg:
        raise RuntimeError("svg 가 아닙니다")
    if "xmlns=" not in svg.split(">", 1)[0]:
        svg = svg.replace("<svg", '<svg xmlns="http://www.w3.org/2000/svg"', 1)
    data = resvg_py.svg_to_bytes(svg_string=svg, background="#ffffff", font_family=_font_name(), sans_serif_family=_font_name(), zoom=2.0)
    open(path, "wb").write(bytes(data))
    return path


def crop_pct(im, spec):
    v = [float(x) for x in spec.split(",")]
    if len(v) != 4:
        raise RuntimeError("crop 은 왼,위,오른,아래 (백분율) 네 숫자입니다")
    W, H = im.size
    x0, y0, x1, y1 = [max(0.0, min(100.0, t)) for t in v]
    if x1 <= x0 or y1 <= y0:
        raise RuntimeError("crop 범위가 잘못됐습니다")
    return im.crop((int(W * x0 / 100), int(H * y0 / 100), int(W * x1 / 100), int(H * y1 / 100)))


def prepare_notes(md, m, d):
    """그림 참조·차트·SVG 를 실제 그림 파일로 → (md: 그림/… 참조, html 용 md: SVG 는 그대로 넣음, 쓴 캡처 번호, 문제 목록)"""
    from PIL import Image
    used, problems, svg_inline = [], [], {}
    cnt = {"chart": 0, "svg": 0}

    def block(mm):
        kind, body = mm.group(1).lower(), mm.group(2).strip()
        cnt[kind] += 1
        name = "%s_%02d.png" % ("그래프" if kind == "chart" else "도식", cnt[kind])
        cap = ""
        try:
            if kind == "chart":
                spec = json.loads(body)
                draw_chart(spec, os.path.join(d, "그림", name))
                cap = spec.get("caption") or spec.get("title") or ""
                if spec.get("approx"):
                    cap = (cap + " " if cap else "") + "(대략 다시 그림)"
            else:
                draw_svg(body, os.path.join(d, "그림", name))
                open(os.path.join(d, "그림", name[:-4] + ".svg"), "w", encoding="utf-8").write(body)
                svg_inline["그림/" + name] = body
                tm = re.search(r"<title>(.*?)</title>", body, re.S)
                cap = tm.group(1).strip() if tm else ""
            return "\n![%s](그림/%s)\n" % (cap, name)
        except Exception as e:
            problems.append("%s %d 그리기 실패: %s" % ("그래프" if kind == "chart" else "도식", cnt[kind], friendly(e)))
            log("노트 그림 실패", kind, repr(e), traceback.format_exc())
            return "\n> (그림을 그리지 못했습니다: %s)\n" % friendly(e)[:120]
    md = re.sub(r"```(chart|svg)\s*\n(.*?)```", block, md, flags=re.S | re.I)

    def img(mm):
        alt, ref = mm.group(1), mm.group(2).strip()
        km = re.fullmatch(r"kf:(\d+)(?:\?(.*))?", ref)
        if not km:
            return mm.group(0)
        n, qs = int(km.group(1)), km.group(2) or ""
        opts = dict(x.split("=", 1) for x in qs.split("&") if "=" in x)
        kf = next((k for k in (m or {}).get("keyframes", []) if k["n"] == n), None)
        if not kf or not os.path.exists(kf["path"]):
            problems.append("캡처 #%d 없음" % n)
            return "*(캡처 #%d 없음)*" % n
        name = "판서_%03d" % n
        try:
            if opts.get("crop"):
                im = crop_pct(Image.open(kf["path"]).convert("RGB"), opts["crop"])
                name += "_" + hashlib.sha1(opts["crop"].encode()).hexdigest()[:6]
                im.save(os.path.join(d, "그림", name + ".jpg"), quality=92)
            else:
                shutil.copyfile(kf["path"], os.path.join(d, "그림", name + ".jpg"))
        except Exception as e:
            problems.append("캡처 #%d 자르기 실패: %s" % (n, e))
            return "*(캡처 #%d 자르기 실패)*" % n
        used.append(n)
        w = opts.get("w")
        return "![%s](그림/%s.jpg%s)" % (alt, name, ("#w=%d" % int(float(w))) if w else "")
    md = re.sub(r"!\[([^\]]*)\]\(([^)]+)\)", img, md)
    html_md = md
    for ref, svg in svg_inline.items():  # 웹 페이지에는 SVG 를 그대로 (선명함)
        html_md = re.sub(r"!\[([^\]]*)\]\(%s\)" % re.escape(ref), lambda mm, s=svg: '\n<figure class="svg">%s<figcaption>%s</figcaption></figure>\n' % (s, mm.group(1)), html_md)
    return md, html_md, used, problems


def md_to_html(md, title):
    import markdown
    from html import escape
    md2, keep = _protect_math(md)
    body = markdown.markdown(md2, extensions=["tables", "fenced_code", "sane_lists", "md_in_html"])
    body = re.sub("\x00M(\\d+)\x00", lambda m: escape(keep[int(m.group(1))]), body)
    body = re.sub(r'src="([^"#]+)#w=(\d+)"', r'src="\1" style="width:\2%"', body)
    body = re.sub(r'<p><img alt="([^"]+)" ([^>]*)/?></p>', r'<figure><img alt="\1" \2><figcaption>\1</figcaption></figure>', body)
    return ("<!DOCTYPE html><html lang='ko'><head><meta charset='utf-8'><title>%s</title>"
            "<script>window.MathJax={tex:{inlineMath:[['$','$']]}};</script>"
            "<script src='https://cdn.jsdelivr.net/npm/mathjax@3/es5/tex-chtml.js' async></script>"
            "<style>body{font-family:'Malgun Gothic','Apple SD Gothic Neo',sans-serif;max-width:880px;margin:32px auto;padding:0 20px;line-height:1.7;color:#222}"
            "img{max-width:100%%;border:1px solid #ddd;border-radius:6px;margin:8px 0}figure{margin:12px 0;text-align:center}"
            "figure.svg svg{max-width:100%%;height:auto}figcaption{font-size:13px;color:#666}h1{border-bottom:2px solid #333;padding-bottom:6px}"
            "h2{margin-top:2em;border-bottom:1px solid #ccc}code{background:#f3f3f3;padding:1px 4px;border-radius:3px}"
            "table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:4px 8px}blockquote{color:#555;border-left:4px solid #ddd;margin:0;padding-left:12px}"
            "@media print{body{margin:0}}</style></head><body>%s</body></html>") % (escape(title), body)


# ---- Word 수식 ----

_XSL = [None, False]


def mml2omml_xsl():
    """Office 가 설치돼 있으면 MS 공식 변환표(MML2OMML.XSL) — 가장 정확"""
    if _XSL[1]:
        return _XSL[0]
    _XSL[1] = True
    if IS_WIN:
        import glob
        for base in (os.environ.get("ProgramFiles", r"C:\Program Files"), os.environ.get("ProgramFiles(x86)", r"C:\Program Files (x86)")):
            for p in glob.glob(os.path.join(base, "Microsoft Office", "**", "MML2OMML.XSL"), recursive=True)[:1]:
                try:
                    from lxml import etree
                    _XSL[0] = etree.XSLT(etree.parse(p))
                    log("Word 수식 변환표:", p)
                except Exception as e:
                    log("MML2OMML.XSL 읽기 실패", e)
    return _XSL[0]


def latex_omml(tex, display=False):
    """LaTeX → Word 수식(OMML) 요소. 안 되면 None"""
    from lxml import etree
    import latex2mathml.converter
    mml = latex2mathml.converter.convert(tex.strip(), display="block" if display else "inline")
    mml = re.sub(r"&#x0?206[1-4];|[\u2061-\u2064]", "", mml)  # 보이지 않는 함수 기호 (Word 밖에서 ¿ 로 보임)
    xsl = mml2omml_xsl()
    if xsl is not None:
        res = xsl(etree.fromstring(mml.encode("utf-8")))
        el = res.getroot()
        if el is not None:
            return el
    import mathml2omml
    om = mathml2omml.convert(mml)
    el = etree.fromstring(('<m:oMath xmlns:m="%s">' % MATH_NS + om[len("<m:oMath>"):]).encode("utf-8") if om.startswith("<m:oMath>")
                          else om.encode("utf-8"))
    # 묶음(m:box)은 풀어 둠: Word 는 괜찮지만 다른 프로그램(LibreOffice·한글)에서 ¿ 로 보임
    for box in list(el.iter("{%s}box" % MATH_NS)):
        parent = box.getparent()
        if parent is None:
            continue
        e = box.find("{%s}e" % MATH_NS)
        i = parent.index(box)
        for k, ch in enumerate(list(e) if e is not None else []):
            parent.insert(i + k, ch)
        parent.remove(box)
    return el


def math_png(tex, path, size=15):
    """Word 수식이 안 될 때: 수식 그림 (matplotlib mathtext)"""
    plt = _mpl()
    fig = plt.figure(figsize=(0.01, 0.01))
    fig.text(0, 0, "$%s$" % tex.strip(), fontsize=size)
    fig.savefig(path, dpi=200, bbox_inches="tight", pad_inches=0.05, transparent=False, facecolor="white")
    plt.close(fig)
    return path


def _runs(par, text, d=None):
    """**굵게** 와 $수식$ (Word 수식) 살림"""
    for piece in re.split(r"(\$[^$\n]+?\$)", text):
        if not piece:
            continue
        if piece.startswith("$") and piece.endswith("$") and len(piece) > 2:
            try:
                par._p.append(latex_omml(piece[1:-1]))
                continue
            except Exception as e:
                log("Word 수식 실패", piece[:60], e)
        for i, part in enumerate(re.split(r"\*\*(.+?)\*\*", piece)):
            if part:
                r = par.add_run(part)
                r.bold = (i % 2 == 1)


def md_to_docx(md, path, base_dir):
    from docx import Document
    from docx.shared import Pt, Cm
    from docx.enum.text import WD_ALIGN_PARAGRAPH
    doc = Document()
    st = doc.styles["Normal"]
    st.font.name = "Malgun Gothic"
    st.font.size = Pt(11)
    try:
        st.element.rPr.rFonts.set("{http://schemas.openxmlformats.org/wordprocessingml/2006/main}eastAsia", "Malgun Gothic")
    except Exception:
        pass
    table_rows = []
    page_cm = 16.0

    def flush_table():
        if not table_rows:
            return
        rows = [r for r in table_rows if not re.fullmatch(r"\|?\s*:?-{2,}.*", r.strip())]
        cells = [[c.strip() for c in r.strip().strip("|").split("|")] for r in rows]
        n = max(len(c) for c in cells)
        t = doc.add_table(rows=len(cells), cols=n)
        t.style = "Table Grid"
        for i, row in enumerate(cells):
            for k, c in enumerate(row):
                cell = t.cell(i, k)
                cell.text = ""
                _runs(cell.paragraphs[0], c.replace("**", "") if i else c)
        table_rows.clear()

    lines = md.splitlines()
    in_code = False
    i = 0
    while i < len(lines):
        s = lines[i].rstrip()
        i += 1
        if s.strip().startswith("```"):
            in_code = not in_code
            continue
        if in_code:
            p = doc.add_paragraph(s)
            if p.runs:
                p.runs[0].font.name = "Consolas"
            continue
        if s.strip().startswith("|"):
            table_rows.append(s)
            continue
        flush_table()
        # $$ … $$ (여러 줄일 수 있음)
        if s.strip().startswith("$$"):
            tex = s.strip()[2:]
            while not tex.rstrip().endswith("$$") and i < len(lines):
                tex += "\n" + lines[i]
                i += 1
            tex = tex.rstrip()[:-2] if tex.rstrip().endswith("$$") else tex
            p = doc.add_paragraph()
            p.alignment = WD_ALIGN_PARAGRAPH.CENTER
            try:
                from lxml import etree
                para = etree.SubElement(p._p, "{%s}oMathPara" % MATH_NS)
                para.append(latex_omml(tex, True))
            except Exception as e:
                log("Word 수식(가운데) 실패 → 그림", e)
                try:
                    p._p.remove(para)
                except Exception:
                    pass
                try:
                    png = math_png(tex, os.path.join(base_dir, "그림", "수식_%s.png" % hashlib.sha1(tex.encode()).hexdigest()[:8]))
                    p.add_run().add_picture(png, height=Cm(1.0))
                except Exception as e2:
                    p.add_run(tex)
                    log("수식 그림도 실패", e2)
            continue
        m = re.match(r"^(#{1,4})\s+(.*)", s)
        img = re.match(r"^\s*!\[([^\]]*)\]\(([^)]+)\)\s*$", s)
        if m:
            doc.add_heading(m.group(2).replace("**", ""), level=min(len(m.group(1)) - 1, 3))
        elif img:
            ref = img.group(2)
            w = re.search(r"#w=(\d+)", ref)
            p = os.path.join(base_dir, ref.split("#", 1)[0])
            if os.path.exists(p):
                doc.add_picture(p, width=Cm(page_cm * (int(w.group(1)) / 100.0 if w else 0.95)))
                doc.paragraphs[-1].alignment = WD_ALIGN_PARAGRAPH.CENTER
                if img.group(1):
                    cap = doc.add_paragraph(img.group(1))
                    cap.alignment = WD_ALIGN_PARAGRAPH.CENTER
                    cap.runs[0].italic = True
                    cap.runs[0].font.size = Pt(9)
        elif re.match(r"^\s*[-*]\s+", s):
            lvl = (len(s) - len(s.lstrip())) // 2
            _runs(doc.add_paragraph(style="List Bullet" if lvl == 0 else "List Bullet 2"), re.sub(r"^\s*[-*]\s+", "", s))
        elif re.match(r"^\s*\d+[.)]\s+", s):
            _runs(doc.add_paragraph(style="List Number"), re.sub(r"^\s*\d+[.)]\s+", "", s))
        elif s.startswith(">"):
            p = doc.add_paragraph()
            _runs(p, s.lstrip("> "))
            p.paragraph_format.left_indent = Cm(1)
        elif s.strip() in ("---", "***"):
            doc.add_paragraph("─" * 30)
        elif s.strip().startswith("<"):  # 웹 페이지용 HTML 조각은 건너뜀
            continue
        elif s.strip():
            _runs(doc.add_paragraph(), s)
    flush_table()
    doc.save(path)


def task_notes(j, a):
    title = safe_name(a.get("title") or "강의노트")
    md = a["markdown"]
    base = a.get("out_dir") or os.path.join(ROOT, "notes")
    d = os.path.join(base, title)
    k = 2
    while os.path.exists(d) and not a.get("overwrite"):
        d = os.path.join(base, "%s (%d)" % (title, k))
        k += 1
    os.makedirs(os.path.join(d, "그림"), exist_ok=True)
    m = load_material(a["id"]) if a.get("id") else None
    prog(j, 0.2, "그림 만드는 중")
    md, html_md, used, problems = prepare_notes(md, m, d)
    fmts = a.get("formats") or ["md", "html", "docx"]
    out = {"folder": d, "captures": len(used), "drawn": len([f for f in os.listdir(os.path.join(d, "그림")) if f.startswith(("그래프", "도식")) and f.endswith(".png")])}
    if "md" in fmts:
        p = os.path.join(d, title + ".md")
        open(p, "w", encoding="utf-8").write(md)
        out["md"] = p
    if "html" in fmts:
        p = os.path.join(d, title + ".html")
        open(p, "w", encoding="utf-8").write(md_to_html(html_md, title))
        out["html"] = p
    if "docx" in fmts:
        prog(j, 0.6, "Word 파일 만드는 중")
        p = os.path.join(d, title + ".docx")
        md_to_docx(md, p, d)
        out["docx"] = p
        out["word_math"] = "Office 변환표" if mml2omml_xsl() is not None else "기본 변환"
    if problems:
        out["problems"] = problems
    return out


TASKS.update({"lecture": task_lecture, "lecture_watch": task_lecture_watch, "notes": task_notes})
GET_ROUTES.update({"/lecture/part": lecture_part, "/lecture/frame": lecture_frame, "/lecture/list": lecture_list})
