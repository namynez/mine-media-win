# MineMedia AI 도우미 — 영상 훑어보기(survey)와 처리 순서표(recipe) (server.py 이름 공간에서 실행됨)
#   정해 둔 작업(강의노트 등)으로 안 맞는 영상은 Claude 가 먼저 훑어보고(survey) 기본 동작을 골라 순서표를 짜서 보냄
#   → 이 PC 가 한 번에 처리 → 짧은 요약만 돌려주고 자세한 건 recipe_result 로 나눠 읽음.
#   기본 동작: frames(장면 뽑기: interval·scene·slides·times) · ocr · track_text(영역 글자 추적) · transcribe · sounds · find · faces · ask · sheet

RUNS = os.path.join(ROOT, "runs")
os.makedirs(RUNS, exist_ok=True)


def tsec(v, default=None):
    """초 또는 'm:ss'·'h:mm:ss' → 초"""
    if v is None or v == "":
        return default
    if isinstance(v, (int, float)):
        return float(v)
    s = str(v).strip()
    if ":" in s:
        x = 0.0
        for p in s.split(":"):
            x = x * 60 + float(p or 0)
        return x
    return float(s)


def step_range(st, dur):
    r = st.get("range") or [None, None]
    s = max(0.0, tsec(r[0], 0.0) or 0.0)
    e = tsec(r[1] if len(r) > 1 else None, dur) or dur
    if dur:
        e = min(e, dur)
    if e and e <= s:
        raise RuntimeError("range 가 잘못됐습니다: %s" % r)
    return s, e


def crop_frac(im, reg):
    """reg = [x0, y0, x1, y1] (0~1, 화면에 대한 비율)"""
    if not reg:
        return im
    w, h = im.size
    x0, y0, x1, y1 = [float(v) for v in reg]
    return im.crop((int(x0 * w), int(y0 * h), max(int(x0 * w) + 1, int(x1 * w)), max(int(y0 * h) + 1, int(y1 * h))))


SIZES = {"360": (640, 360), "480": (854, 480), "720": (1280, 720), "1080": (1920, 1080)}


def parallel_frames(j, src, s, e, fps, size, make, label, p0, p1, keyonly=False):
    """구간 [s,e] 를 2~4조각으로 나눠 동시에 풀어서 조각마다 make(i) 처리기(feed(t, im)·finish())에 넣음 → 처리기 목록"""
    dur = e - s
    n = 1 if dur < 240 else min(4, max(2, int(dur // 300)))
    bounds = [(s + dur * i / n, s + dur * (i + 1) / n) for i in range(n)]
    hs = [make(i) for i in range(n)]
    done, errs = [0.0] * n, []

    def run(i):
        st, en = bounds[i]
        try:
            for t, im in frames_16x9(src, fps, size, st, en, j, keyonly=keyonly):
                hs[i].feed(t, im)
                done[i] = t - st
            hs[i].finish()
        except Cancelled:
            pass
        except Exception as ex:
            errs.append(ex)
            log("조각 실패", label, i, repr(ex))

    ths = [threading.Thread(target=run, args=(i,), daemon=True) for i in range(n)]
    for t in ths:
        t.start()
    while any(t.is_alive() for t in ths):
        time.sleep(1)
        prog(j, p0 + (p1 - p0) * min(1.0, sum(done) / max(1.0, dur)), "%s %s / %s (%d곳 동시에)" % (label, fmt_t(s + sum(done)), fmt_t(e), n))
    check_cancel(j)
    if errs and all(not getattr(h, "out", None) for h in hs):
        raise errs[0]
    return hs


class _Saver:
    j = None  # 엿보기·하는 중 설정 바꾸기용 일감
    sid = ""  # 단계 id (설정은 tune[단계 id] 또는 tune 바로)

    def __init__(self, d, i, crop=None):
        self.d, self.i, self.crop, self.out = d, i, crop, []
        self.tv = 0

    def tuned(self):
        tn, self.tv = tune_of(self.j, self.tv)
        if tn is None:
            return None
        return tn.get(self.sid) if isinstance(tn.get(self.sid), dict) else tn

    def save(self, t, im):
        im = crop_frac(im, self.crop)
        p = os.path.join(self.d, "raw_%d_%08.1f.jpg" % (self.i, t))
        im.save(p, quality=88)
        self.out.append({"t": round(t, 1), "path": p})
        peek_add(self.j, t, p)


class IntervalH(_Saver):
    def feed(self, t, im):
        self.save(t, im)

    def finish(self):
        pass


class SceneH(_Saver):
    """장면이 바뀔 때마다 (화면의 threshold 넘게 바뀌면), 바뀐 뒤 잠깐 멈춘 화면"""

    def __init__(self, d, i, crop=None, threshold=0.3, min_gap=2.0, ignore=None):
        super().__init__(d, i, crop)
        self.th, self.gap, self.prev, self.last_t, self.wait = threshold, min_gap, None, -1e9, None
        self.mask = None
        if ignore:
            import numpy as np
            m = np.ones((54, 96), bool)
            for r in ignore:
                x0, y0, x1, y1 = [float(v) for v in r]
                m[int(y0 * 54):int(y1 * 54) + 1, int(x0 * 96):int(x1 * 96) + 1] = False
            self.mask = m

    def feed(self, t, im):
        tn = self.tuned()
        if tn:
            self.th = float(tn.get("threshold", self.th))
            self.gap = tsec(tn.get("min_gap"), self.gap)
        s = _small(im)
        if self.prev is None:
            self.save(t, im)
            self.last_t = t
        else:
            d = _frac(s, self.prev, self.mask)
            if d > self.th and t - self.last_t >= self.gap:
                self.wait = t  # 바뀜 → 다음 장에서 (전환 효과가 끝난 뒤) 저장
            elif self.wait is not None:
                self.save(t, im)
                self.last_t, self.wait = t, None
        self.prev = s

    def finish(self):
        pass


class SlidesH(_Saver):
    def __init__(self, d, i, crop=None, kt=None):
        super().__init__(d, i, crop)
        self.tr = KeyTracker(**(kt or {}))

    def feed(self, t, im):
        tn = self.tuned()
        if tn and tn.get("tracker"):
            self.tr.apply(tn["tracker"])
        for tt, ii in self.tr.feed(t, im):
            self.save(tt, ii)

    def finish(self):
        for tt, ii in self.tr.finish():
            self.save(tt, ii)


def op_frames(j, ctx, st, p0, p1):
    src, dur = ctx["src"], ctx["dur"]
    s, e = step_range(st, dur)
    mode = st.get("mode") or "interval"
    size = SIZES.get(str(st.get("size") or "720"), SIZES["720"])
    crop = st.get("region")
    d = os.path.join(ctx["dir"], st["id"])
    os.makedirs(d, exist_ok=True)
    mx = int(st.get("max") or 300)

    def mk(h):
        h.j, h.sid = j, st["id"]
        return h

    if mode == "times":
        from concurrent.futures import ThreadPoolExecutor
        ts = [tsec(x) for x in (st.get("times") or [])][:mx]
        sv = mk(_Saver(d, 0, crop))

        def one(t):
            check_cancel(j)
            return t, grab(src, t, size[1])

        with ThreadPoolExecutor(4) as ex:
            for k, (t, im) in enumerate(ex.map(one, ts)):
                sv.save(t, im)
                prog(j, p0 + (p1 - p0) * (k + 1) / max(1, len(ts)), "장면 뽑는 중 %d/%d" % (k + 1, len(ts)))
        frames, bad = sv.out, None
    else:
        if mode == "interval":
            every = max(0.5, tsec(st.get("every"), 10.0))
            hs = parallel_frames(j, src, s, e, 1.0 / every, size, lambda i: mk(IntervalH(d, i, crop)), "장면 뽑는 중", p0, p1)
        elif mode == "scene":
            fps = float(st.get("fps") or 2.0)
            hs = parallel_frames(j, src, s, e, fps, size, lambda i: mk(SceneH(d, i, crop, float(st.get("threshold") or 0.3), tsec(st.get("min_gap"), 2.0), st.get("ignore"))),
                                 "장면 전환 찾는 중", p0, p1)
        elif mode == "slides":
            hs = parallel_frames(j, src, s, e, float(st.get("fps") or 1.0), size, lambda i: mk(SlidesH(d, i, crop, st.get("tracker"))), "판서·슬라이드 고르는 중", p0, p1, keyonly=True)
        else:
            raise RuntimeError("frames 의 mode 는 interval·scene·slides·times 중 하나: %s" % mode)
        frames = sorted([f for h in hs for f in h.out], key=lambda f: f["t"])
        bad = None
        for h in hs:
            b = getattr(getattr(h, "tr", None), "bad", None)
            if b is not None:
                bad = b if bad is None else (bad | b)
    dd = st.get("dedup")
    if dd is None:
        dd = mode == "slides"
    if dd and frames:
        frames = dedup_keyframes(frames, d, bad, gone_max=float(st.get("dedup_gone") or 0.04), add_max=float(st.get("dedup_add") or 0.04))
    else:
        for i, f in enumerate(frames, 1):
            np_ = os.path.join(d, "f_%04d.jpg" % i)
            os.replace(f["path"], np_)
            f.update({"n": i, "path": np_})
    if len(frames) > mx:  # 너무 많으면 고르게 줄임
        step = len(frames) / mx
        frames = [frames[int(k * step)] for k in range(mx)]
    for i, f in enumerate(frames, 1):
        f["n"] = i
    return {"frames": frames}, "%d장 (%s, %s~%s)" % (len(frames), mode, fmt_t(s), fmt_t(e))


def _need_frames(ctx, st):
    src = st.get("from")
    if not src or src not in ctx["res"] or "frames" not in ctx["res"][src]:
        raise RuntimeError("'%s' 단계의 from 에 frames 단계 id 가 필요합니다" % st["id"])
    return ctx["res"][src]["frames"]


def op_ocr(j, ctx, st, p0, p1):
    from PIL import Image
    fr = _need_frames(ctx, st)
    eng = st.get("engine") or "auto"
    reg = st.get("region")
    prompt = st.get("prompt")
    mx = int(st.get("max") or (40 if eng == "ai" else 400))
    out, n_ai = [], 0
    for k, f in enumerate(fr[:mx]):
        prog(j, p0 + (p1 - p0) * k / max(1, min(len(fr), mx)), "글자 읽는 중 %d/%d" % (k + 1, min(len(fr), mx)))
        im = crop_frac(Image.open(f["path"]).convert("RGB"), reg)
        txt, by = None, ""
        if eng in ("auto", "fast"):
            txt = win_ocr(im)
            by = "windows"
            if txt is None or (eng == "auto" and needs_llm(txt, im)):
                txt = None
        if txt is None and eng != "fast" or eng == "ai":
            check_cancel(j)
            if FAKE:
                txt = "(시험 AI 글자)"
            else:
                L = llm()
                with use_lock("llm"):
                    txt = llm_gen(L, prompt or OCR_PROMPT, images=[im], max_new=int(st.get("max_tokens") or 600))
            by, n_ai = "ai", n_ai + 1
        out.append({"n": f["n"], "t": f["t"], "text": (txt or "").strip(), "by": by})
    return {"texts": out}, "%d장 읽음 (AI 모델 %d장)" % (len(out), n_ai)


def _norm_txt(s):
    return re.sub(r"\s+", " ", s or "").strip()


class TrackH:
    def __init__(self, reg, thr, every):
        self.reg, self.thr, self.prev, self.out, self.cur, self.every = reg, thr, None, [], None, every

    def feed(self, t, im):
        im = crop_frac(im, self.reg)
        s = _small(im)
        if self.prev is not None and _frac(s, self.prev) < self.thr:
            if self.cur:
                self.cur["end"] = round(t, 1)
            return
        self.prev = s
        txt = win_ocr(im.resize((im.width * 2, im.height * 2)) if im.width < 900 else im)
        if txt is None and not FAKE:
            if not getattr(self, "warned", False):
                self.warned = True
            txt = ""
        txt = _norm_txt(txt)
        if self.cur and txt == self.cur["text"]:
            self.cur["end"] = round(t, 1)
            return
        self.cur = {"start": round(t, 1), "end": round(t + self.every, 1), "text": txt}
        if txt:
            self.out.append(self.cur)

    def finish(self):
        pass


def op_track_text(j, ctx, st, p0, p1):
    if not st.get("region"):
        raise RuntimeError("track_text 에는 region([x0,y0,x1,y1], 0~1)이 필요합니다 (예: 점수판·자막 띠)")
    s, e = step_range(st, ctx["dur"])
    every = max(0.5, tsec(st.get("every"), 2.0))
    size = SIZES.get(str(st.get("size") or "1080"), SIZES["1080"])
    hs = parallel_frames(j, ctx["src"], s, e, 1.0 / every, size, lambda i: TrackH(st["region"], float(st.get("threshold") or 0.02), every), "영역 글자 따라가는 중", p0, p1)
    rows = sorted([r for h in hs for r in h.out], key=lambda r: r["start"])
    merged = []
    for r in rows:  # 조각 경계에서 같은 글이 이어지면 합침
        if merged and merged[-1]["text"] == r["text"] and r["start"] - merged[-1]["end"] <= every * 2:
            merged[-1]["end"] = r["end"]
        else:
            merged.append(r)
    return {"timeline": merged}, "글자가 %d번 바뀜" % len(merged)


def op_transcribe(j, ctx, st, p0, p1):
    s, e = step_range(st, ctx["dur"])
    r = task_transcribe(j, {"src": ctx["asrc"], "lang": st.get("lang"), "start": s, "end": e if e < (ctx["dur"] or 1e12) else None})
    segs = r["segments"]
    return {"segments": segs}, "%d줄, %d자" % (len(segs), sum(len(x["text"]) for x in segs))


def op_sounds(j, ctx, st, p0, p1):
    r = task_sounds(j, {"src": ctx["asrc"], "labels": st.get("labels") or [], "queries": st.get("queries") or [], "top": st.get("top") or 10})
    s, e = step_range(st, ctx["dur"])
    if st.get("range"):  # 구간 밖은 뺌
        for k in ("labels", "queries"):
            for v in (r.get(k) or {}).values() if isinstance(r.get(k), dict) else []:
                if isinstance(v, list):
                    v[:] = [x for x in v if s <= float(x.get("t", x.get("start", 0)) or 0) <= e]
    r.pop("sheet", None)
    return {"sounds": r}, "소리 %d가지 요약" % len(r.get("overview") or [])


def op_find(j, ctx, st, p0, p1):
    qs = st.get("queries") or []
    if not qs:
        raise RuntimeError("find 에는 queries(영어 장면 묘사)가 필요합니다")
    r = task_scenes(j, {"src": ctx["src"], "queries": qs, "fps": st.get("fps") or 1.0, "top": st.get("top") or 8})
    sh = r.pop("sheet", None)
    if sh:
        ctx["sheets"].append(sh)
    return {"find": r}, "%d가지 찾음" % len(qs)


def op_faces(j, ctx, st, p0, p1):
    from PIL import Image
    fr = _need_frames(ctx, st)
    out = []
    for k, f in enumerate(fr):
        prog(j, p0 + (p1 - p0) * k / max(1, len(fr)), "얼굴 찾는 중 %d/%d" % (k + 1, len(fr)))
        im = Image.open(f["path"]).convert("RGB")
        fs = detect_faces(im, float(st.get("threshold") or 0.5))
        W, H = im.size
        out.append({"n": f["n"], "t": f["t"], "faces": len(fs), "boxes": [[round(b[0] / W, 3), round(b[1] / H, 3), round(b[2] / W, 3), round(b[3] / H, 3)] for b in fs[:8]]})
    return {"faces": out}, "얼굴 있는 장면 %d/%d" % (sum(1 for x in out if x["faces"]), len(out))


def op_ask(j, ctx, st, p0, p1):
    from PIL import Image
    fr = _need_frames(ctx, st)
    q = st.get("question")
    if not q:
        raise RuntimeError("ask 에는 question(영어)이 필요합니다")
    mx = int(st.get("max") or 40)
    out = []
    for k, f in enumerate(fr[:mx]):
        prog(j, p0 + (p1 - p0) * k / max(1, min(len(fr), mx)), "장면에 묻는 중 %d/%d (AI 모델)" % (k + 1, min(len(fr), mx)))
        im = crop_frac(Image.open(f["path"]).convert("RGB"), st.get("region"))
        if st.get("describe"):
            a = "(시험 설명)" if FAKE else describe(im, q).strip()
            out.append({"n": f["n"], "t": f["t"], "answer": a})
        else:
            out.append({"n": f["n"], "t": f["t"], "yes": round(float(ask_yes(im, q)), 3)})
    return {"answers": out}, "%d장" % len(out)


def op_sheet(j, ctx, st, p0, p1):
    from PIL import Image
    fr = _need_frames(ctx, st)
    pick = st.get("pick")
    if pick:
        idx = set(int(x) for x in pick)
        fr = [f for f in fr if f["n"] in idx]
    fr = fr[:int(st.get("max") or 24)]
    p = os.path.join(ctx["dir"], "sheet_%s.jpg" % st["id"])
    contact_sheet([(Image.open(f["path"]), "#%d %s" % (f["n"], fmt_t(f["t"]))) for f in fr], p, cols=int(st.get("cols") or 4), tile=int(st.get("tile") or 320))
    ctx["sheets"].append(p)
    return {"sheet": p}, "%d장 모아 보기" % len(fr)


def op_track(j, ctx, st, p0, p1):
    s, e = step_range(st, ctx["dur"])
    r = task_track(j, {"src": ctx["src"], "prompts": st.get("prompts") or [], "start": s, "end": e, "fps": st.get("fps") or 6})
    sh = r.pop("sheet", None)
    if sh:
        ctx["sheets"].append(sh)
    return {"track": r}, "대상 %d개" % r.get("count", 0)


# ---------- 자유 계산 (Claude 가 쓴 파이썬을 이 도우미 안에서 그대로 실행, 기록은 scripts.log) ----------

SCRIPT_LOG = os.path.join(ROOT, "scripts.log")


def need(*pkgs):
    """필요한 패키지를 이 도우미의 파이썬에 설치 (이미 있으면 그대로)"""
    import importlib
    uv = os.path.join(ROOT, "uv", "uv.exe" if IS_WIN else "uv")
    cmd = [uv, "pip", "install", "--python", sys.executable] if os.path.exists(uv) else [sys.executable, "-m", "pip", "install"]
    r = subprocess.run(cmd + list(pkgs), capture_output=True, text=True, creationflags=NOWIN, timeout=1800)
    importlib.invalidate_caches()
    if r.returncode != 0:
        raise RuntimeError("설치 실패: " + (r.stderr or r.stdout)[-400:])
    return True


def _jsonable(x):
    try:
        return json.loads(json.dumps(x, ensure_ascii=False, default=str))
    except Exception:
        return str(x)


def run_python(j, code, extra):
    import io
    import contextlib
    from PIL import Image
    with open(SCRIPT_LOG, "a", encoding="utf-8") as f:
        f.write("\n===== %s (일감 %s)\n%s\n" % (time.strftime("%Y-%m-%d %H:%M:%S"), j.get("id") if j else "-", code))
    ns = dict(globals())
    ns.update(extra)
    ns.update(j=j, need=need, result=None)
    buf = io.StringIO()
    t0 = time.time()
    try:
        with contextlib.redirect_stdout(buf), contextlib.redirect_stderr(buf):
            exec(compile(code, "<claude>", "exec"), ns)
        res = ns.get("result")
    except BaseException as e:
        # 실패·취소 때 오류가 코드의 변수(모델·그래픽카드 메모리)를 붙잡고 있지 않게
        ns.clear()
        e.__traceback__ = None
        import gc
        gc.collect()
        try:
            import torch
            torch.cuda.empty_cache()
        except Exception:
            pass
        raise
    ns.clear()
    out = {"output": buf.getvalue()[-8000:], "seconds": round(time.time() - t0, 1)}
    if isinstance(res, Image.Image):  # 그림이면 Claude 에게 그림으로
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        res.convert("RGB").save(sp, quality=88)
        out["sheet"] = sp
    elif isinstance(res, dict) and isinstance(res.get("image"), Image.Image):
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        res.pop("image").convert("RGB").save(sp, quality=88)
        out["sheet"] = sp
        out["result"] = _jsonable(res)
    else:
        out["result"] = _jsonable(res)
    with open(SCRIPT_LOG, "a", encoding="utf-8") as f:
        f.write("----- 끝 %.1f초\n" % out["seconds"])
    return out


def task_python(j, a):
    d = os.path.join(RUNS, "py_" + time.strftime("%m%d_%H%M%S"))
    os.makedirs(d, exist_ok=True)
    return run_python(j, a["code"], {"args": a.get("args") or {}, "RUN_DIR": d})


def op_python(j, ctx, st, p0, p1):
    out = run_python(j, st.get("code") or "", {"ctx": ctx, "res": ctx["res"], "src": ctx["src"], "asrc": ctx["asrc"], "dur": ctx["dur"], "RUN_DIR": ctx["dir"], "step": st})
    if out.get("sheet"):
        ctx["sheets"].append(out.pop("sheet"))
    return {"python": out}, "계산 %.1f초" % out["seconds"]


OPS = {"python": op_python, "track": op_track, "frames": op_frames, "ocr": op_ocr, "track_text": op_track_text, "transcribe": op_transcribe, "sounds": op_sounds,
       "find": op_find, "faces": op_faces, "ask": op_ask, "sheet": op_sheet}


def step_quality(op, data, span):
    """단계 결과가 쓸 만한지 판단할 수치·경고 (다음 단계·본 실행 전에 볼 것)"""
    from PIL import Image
    q, w = {}, []
    mins = max(0.5, span / 60.0)
    try:
        if op == "frames":
            fr = data["frames"]
            q["count"], q["per_min"] = len(fr), round(len(fr) / mins, 2)
            inks = [_ink_hi(Image.open(f["path"])) for f in fr[:200]]
            sim = sum(1 for a, b in zip(inks, inks[1:]) if float((a & ~b).sum()) / max(1.0, float(a.sum())) < 0.08)
            q["similar_neighbors"] = sim
            if sim > max(2, len(fr) // 4):
                w.append("이웃한 장면 %d쌍이 거의 같음 → dedup=true 또는 threshold 올리기" % sim)
            if not fr:
                w.append("장면을 하나도 못 뽑음 → mode·threshold·range 확인")
        elif op == "ocr":
            ts = [x["text"] for x in data["texts"]]
            if ts:
                g = [text_garbage(t) for t in ts]
                q["garbage_avg"], q["empty"] = round(sum(g) / len(g), 3), sum(1 for t in ts if len(t.strip()) < 3)
                if q["garbage_avg"] > 0.15:
                    w.append("글자가 많이 깨짐 → region 을 좁히거나 engine=ai·prompt, size=1080")
        elif op == "track_text":
            tl = data["timeline"]
            q["changes"], q["per_min"] = len(tl), round(len(tl) / mins, 2)
            if tl:
                g = [text_garbage(r["text"]) for r in tl]
                q["garbage_avg"] = round(sum(g) / len(g), 3)
                if q["garbage_avg"] > 0.15:
                    w.append("영역 글자가 많이 깨짐 → region 을 글자만 꼭 맞게, size=1080")
                if q["per_min"] > 20:
                    w.append("너무 자주 바뀜 (분당 %.0f번) → 영역에 움직이는 그림이 섞였는지 확인, threshold 올리기" % q["per_min"])
            else:
                w.append("영역에서 글자를 못 읽음 → region·every 확인")
        elif op == "transcribe":
            c = sum(len(x["text"]) for x in data["segments"])
            q["chars_per_min"] = round(c / mins)
            if q["chars_per_min"] < 80:
                w.append("말이 아주 적음 → lang·구간 확인")
        elif op == "track":
            for r in (data["track"].get("windows") or [data["track"]]):
                objs = r.get("objects") or []
                short = sum(1 for o in objs if o.get("frames", 0) < 3)
                q["objects"] = q.get("objects", 0) + len(objs)
                q["short_lived"] = q.get("short_lived", 0) + short
            if q.get("objects") and q["short_lived"] > q["objects"] / 2:
                w.append("잠깐 나왔다 사라지는 번호가 많음 (같은 대상인데 번호가 바뀌거나 잘못 찾음) → prompts 를 더 구체적으로, fps 올리기")
            if not q.get("objects"):
                w.append("대상을 못 찾음 → prompts(영어)·구간 확인")
    except Exception as e:
        q["error"] = str(e)[:120]
    q["warnings"] = w
    return q


WINDOWED = ("frames", "track_text", "transcribe", "track")


def summarize(op, data, limit=2500):
    """Claude 에게 바로 줄 짧은 요약 (자세한 건 recipe_result)"""
    if op == "frames":
        fr = data["frames"]
        return {"count": len(fr), "times": [fmt_t(f["t"]) for f in fr[:60]]}
    if op == "ocr":
        out, n = [], 0
        for x in data["texts"]:
            s = x["text"].replace("\n", " / ")
            if n + len(s) > limit:
                out.append("… (나머지는 recipe_result)")
                break
            out.append("#%d %s: %s" % (x["n"], fmt_t(x["t"]), s[:300]))
            n += len(s[:300])
        return out
    if op == "track_text":
        tl = data["timeline"]
        return ["%s~%s %s" % (fmt_t(r["start"]), fmt_t(r["end"]), r["text"][:120]) for r in tl[:40]] + (["… %d개 더 (recipe_result)" % (len(tl) - 40)] if len(tl) > 40 else [])
    if op == "transcribe":
        txt = " ".join("[%s] %s" % (fmt_t(x["start"]), x["text"]) for x in data["segments"])
        return txt[:limit] + (" … (recipe_result)" if len(txt) > limit else "")
    if op == "sounds":
        return data["sounds"]
    if op in ("find", "track", "python"):
        return data[op]
    if op == "faces":
        return [{"n": x["n"], "t": fmt_t(x["t"]), "faces": x["faces"]} for x in data["faces"][:60]]
    if op == "ask":
        return [dict(x, t=fmt_t(x["t"])) for x in data["answers"][:60]]
    return {}


def task_recipe(j, a):
    """순서표 실행: steps = [{id, op, ...}] 차례로. 결과는 runs/번호 에 두고 요약만 돌려줌"""
    steps = a.get("steps") or []
    if not steps:
        raise RuntimeError("steps 가 비었습니다")
    src = a["src"]
    prev = None
    if a.get("run"):  # 이어 하기: 앞 실행의 결과를 그대로 쓰고 이 단계들만 (같은 id 는 바꿔 다시)
        run = re.sub(r"[^\w]", "", a["run"])
        pp = os.path.join(RUNS, run, "result.json")
        if not os.path.exists(pp):
            raise RuntimeError("그런 실행 기록이 없습니다: %s" % run)
        prev = json.load(open(pp, encoding="utf-8"))
        src = prev.get("src") or src
    else:
        run = time.strftime("%m%d_%H%M%S_") + uuid.uuid4().hex[:4]
    d = os.path.join(RUNS, run)
    os.makedirs(d, exist_ok=True)
    dur = (prev or {}).get("duration") or media_duration(src) or media_duration(a.get("audio_src") or src) or 0
    ctx = {"src": src, "asrc": (prev or {}).get("asrc") or a.get("audio_src") or src, "dur": dur, "dir": d, "res": dict((prev or {}).get("results") or {}), "sheets": []}
    wins = None
    if a.get("sample"):  # 연습: 영상 곳곳의 짧은 구간에서만 (구간을 정한 단계는 그대로)
        sv = a["sample"] if isinstance(a["sample"], dict) else {}
        wins = [(w0, w1 or dur) for w0, w1 in sample_windows(dur, int(sv.get("windows") or 3), float(sv.get("seconds") or 60))]
    out_steps, timing = [], {}
    n = len(steps)
    for i, st in enumerate(steps):
        st = dict(st)
        st.setdefault("id", "s%d" % (i + 1))
        op = st.get("op")
        if op not in OPS:
            raise RuntimeError("모르는 동작: %s (쓸 수 있는 것: %s)" % (op, ", ".join(OPS)))
        t0 = time.time()
        p0, p1 = 0.02 + 0.96 * i / n, 0.02 + 0.96 * (i + 1) / n
        prog(j, p0, "%d/%d %s (%s)" % (i + 1, n, st["id"], op))
        if wins and op in WINDOWED and not st.get("range") and not (op == "frames" and st.get("mode") == "times"):
            parts = []
            for wi, (w0, w1) in enumerate(wins):  # 연습: 곳곳의 짧은 구간만
                st2 = dict(st, range=[w0, w1], id="%s_w%d" % (st["id"], wi + 1))
                dd, _ = OPS[op](j, ctx, st2, p0 + (p1 - p0) * wi / len(wins), p0 + (p1 - p0) * (wi + 1) / len(wins))
                parts.append(dd)
            if op == "frames":
                fr = [f for dd in parts for f in dd["frames"]]
                for k, f in enumerate(fr, 1):
                    f["n"] = k
                data = {"frames": fr}
            elif op == "track_text":
                data = {"timeline": [r for dd in parts for r in dd["timeline"]]}
            elif op == "transcribe":
                data = {"segments": [x for dd in parts for x in dd["segments"]]}
            else:
                data = {"track": {"windows": [dd["track"] for dd in parts]}}
            note = "연습 %d곳" % len(wins)
        else:
            data, note = OPS[op](j, ctx, st, p0, p1)
        ctx["res"][st["id"]] = data
        timing[st["id"]] = round(time.time() - t0, 1)
        span = sum(w1 - w0 for w0, w1 in wins) if wins else ((lambda r: r[1] - r[0])(step_range(st, dur)) if dur else 60)
        out_steps.append({"id": st["id"], "op": op, "result": note, "seconds": timing[st["id"]], "summary": summarize(op, data), "quality": step_quality(op, data, span)})
    all_steps = [x for x in (prev or {}).get("steps", []) if x.get("id") not in {st.get("id") for st in steps}] + list(steps)
    all_timing = dict((prev or {}).get("timing") or {})
    all_timing.update(timing)
    meta = {"run": run, "title": a.get("title") or (prev or {}).get("title"), "source": a.get("source") or (prev or {}).get("source") or src, "src": src, "asrc": ctx["asrc"],
            "duration": dur, "steps": all_steps, "results": ctx["res"], "timing": all_timing, "sheets": ((prev or {}).get("sheets") or []) + ctx["sheets"], "made": time.time()}
    json.dump(meta, open(os.path.join(d, "result.json"), "w", encoding="utf-8"), ensure_ascii=False)
    r = {"run": run, "duration": fmt_t(dur), "steps": out_steps, "total_seconds": round(sum(timing.values()), 1),
         "earlier_steps": [x.get("id") for x in (prev or {}).get("steps", []) if x.get("id") not in timing]}
    if wins:
        span = sum(w1 - w0 for w0, w1 in wins)
        r["sample"] = {"windows": [[fmt_t(w0), fmt_t(w1)] for w0, w1 in wins], "seconds": round(span)}
        r["full_estimate_seconds"] = round(r["total_seconds"] * dur / max(1.0, span))
        r["note"] = "연습(표본) 결과: 단계마다 quality·모아 보기로 쓸 만한지 판단 → 설정을 고쳐 다시 연습(같은 run, 같은 id) 또는 sample 없이 본 실행."
    if ctx["sheets"]:
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        shutil.copy(ctx["sheets"][0], sp)
        r["sheet"] = sp
        if len(ctx["sheets"]) > 1:
            r["more_sheets"] = "다른 모아 보기는 recipe_result(step=…)"
    return r


def recipe_result(q):
    run = re.sub(r"[^\w]", "", q.get("run", ""))
    p = os.path.join(RUNS, run, "result.json")
    if not os.path.exists(p):
        return 404, {"error": "그런 실행 기록이 없습니다: %s" % run}
    m = json.load(open(p, encoding="utf-8"))
    sid = q.get("step") or ""
    if not sid:
        return 200, {"run": run, "steps": [{"id": s.get("id"), "op": s.get("op")} for s in m["steps"]], "timing": m["timing"]}
    data = m["results"].get(sid)
    if data is None:
        return 404, {"error": "그런 단계가 없습니다: %s" % sid}
    page = max(1, int(q.get("page") or 1))
    out = {"run": run, "step": sid, "page": page}
    if "frames" in data:
        fr = data["frames"]
        per = 24
        chunk = fr[(page - 1) * per: page * per]
        out["frames"] = [{"n": f["n"], "t": fmt_t(f["t"])} for f in chunk]
        out["pages"] = (len(fr) + per - 1) // per
        if chunk:
            from PIL import Image
            sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
            out["sheet"] = contact_sheet([(Image.open(f["path"]), "#%d %s" % (f["n"], fmt_t(f["t"]))) for f in chunk], sp)
        return 200, out
    if "sheet" in data:
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        shutil.copy(data["sheet"], sp)
        out["sheet"] = sp
        return 200, out
    # 글: 8000자씩
    if "texts" in data:
        lines = ["#%d %s (%s)\n%s" % (x["n"], fmt_t(x["t"]), x["by"], x["text"]) for x in data["texts"]]
    elif "timeline" in data:
        lines = ["%s~%s %s" % (fmt_t(r["start"]), fmt_t(r["end"]), r["text"]) for r in data["timeline"]]
    elif "segments" in data:
        lines = ["[%s] %s" % (fmt_t(x["start"]), x["text"]) for x in data["segments"]]
    else:
        lines = [json.dumps(data, ensure_ascii=False)]
    pages, cur, n = [], [], 0
    for l in lines:
        if n + len(l) > 8000 and cur:
            pages.append(cur)
            cur, n = [], 0
        cur.append(l)
        n += len(l)
    if cur:
        pages.append(cur)
    out["pages"] = len(pages)
    out["text"] = "\n".join(pages[page - 1]) if page <= len(pages) else ""
    return 200, out


def recipe_frame(q):
    """실행 기록의 장면 한 장 크게 (영역을 정하려고 볼 때)"""
    run = re.sub(r"[^\w]", "", q.get("run", ""))
    m = json.load(open(os.path.join(RUNS, run, "result.json"), encoding="utf-8"))
    fr = (m["results"].get(q.get("step", "")) or {}).get("frames") or []
    n = int(q.get("n") or 1)
    for f in fr:
        if f["n"] == n:
            return 200, {"path": f["path"], "t": fmt_t(f["t"])}
    return 404, {"error": "그런 장면이 없습니다"}


def recipe_estimate(q, b):
    """실행 전 예상 시간(초). 인터넷 영상은 받는 속도에 묶임"""
    src = b.get("src") or ""
    dur = media_duration(src) or 0
    net = src.startswith("http")
    est, total = [], 0.0
    frames_n = {}
    loaded = set()
    for i, st in enumerate(b.get("steps") or []):
        sid, op = st.get("id") or "s%d" % (i + 1), st.get("op")
        try:
            s, e = step_range(st, dur)
        except Exception:
            s, e = 0, dur
        span = max(0.0, (e or 0) - s)
        sec, n = 0.0, 0
        if op == "frames":
            mode = st.get("mode") or "interval"
            speed = 6.0 if net else (40.0 if mode == "slides" else 15.0)
            sec = span / speed if mode != "times" else len(st.get("times") or []) * (2.0 if net else 0.3)
            n = {"interval": span / max(0.5, tsec(st.get("every"), 10.0)), "scene": span / 8, "slides": span / 40, "times": len(st.get("times") or [])}.get(mode, span / 10)
            n = min(n, int(st.get("max") or 300))
            frames_n[sid] = n
        elif op == "ocr":
            n = frames_n.get(st.get("from"), 30)
            eng = st.get("engine") or "auto"
            sec = n * (12.0 if eng == "ai" else 0.4) + (40 if eng == "ai" and "llm" not in loaded else 0)
            loaded.add("llm") if eng == "ai" else None
        elif op == "track_text":
            sec = span / (6.0 if net else 15.0) + span / max(0.5, tsec(st.get("every"), 2.0)) * 0.05
        elif op == "transcribe":
            sec = span / 20 + 20
        elif op == "sounds":
            sec = dur / 20 + 10
        elif op == "find":
            sec = dur / 10 + 30
        elif op == "faces":
            sec = frames_n.get(st.get("from"), 30) * 0.05 + 5
        elif op == "ask":
            sec = min(frames_n.get(st.get("from"), 30), int(st.get("max") or 40)) * 4 + (40 if "llm" not in loaded else 0)
            loaded.add("llm")
        elif op == "sheet":
            sec = 2
        sec = round(sec)
        total += sec
        est.append({"id": sid, "op": op, "seconds": sec, "frames": round(n) if n else None})
    return 200, {"duration": fmt_t(dur), "estimate": est, "total_seconds": round(total),
                 "note": "대략 (처음 쓰는 모델은 받거나 올리느라 더 걸림). 영상 길이: %s" % fmt_t(dur)}


# ---------- 훑어보기 ----------

def task_survey(j, a):
    """영상이 어떤 종류인지 판단할 재료: 고르게 뽑은 장면들 + 화면 글자 양·얼굴 수 + 장면 전환·움직임 + 소리 종류 + 고정 영역(점수판·자막 띠·로고)·계속 움직이는 영역(작은 창)"""
    import numpy as np
    from PIL import Image
    from concurrent.futures import ThreadPoolExecutor
    src = a["src"]
    asrc = a.get("audio_src") or src
    n = max(6, min(32, int(a.get("samples") or 16)))
    dur = media_duration(src) or media_duration(asrc) or 0
    if not dur:
        raise RuntimeError("영상 길이를 알 수 없습니다")
    vw, vh = media_size(src)
    times = [dur * (i + 0.5) / n for i in range(n)]
    prog(j, 0.05, "고르게 %d장 뽑는 중" % n)

    def one(t):
        check_cancel(j)
        try:
            return grab(src, t, 360)
        except Exception:
            return None

    with ThreadPoolExecutor(4) as ex:
        ims = list(ex.map(one, times))
    pairs = [(t, im) for t, im in zip(times, ims) if im is not None]
    if not pairs:
        raise RuntimeError("장면을 뽑지 못했습니다")
    prog(j, 0.35, "장면 살펴보는 중")
    samples, smalls = [], []
    for t, im in pairs:
        ink = float(_ink(im).mean())
        try:
            nf = len(detect_faces(im, 0.6))
        except Exception:
            nf = -1
        g = np.asarray(im.convert("L"), dtype=np.float32)
        samples.append({"t": fmt_t(t), "text": round(ink * 100, 1), "faces": nf, "bright": int(g.mean())})
        smalls.append(np.asarray(im.convert("L").resize((96, 54)), dtype=np.float32))
    S = np.array(smalls)
    # 고정 영역: 장면이 바뀌어도 대부분 그대로이고 무늬(글자·로고·띠)가 있는 칸 (32×18 칸)
    def cells(x):
        return x.reshape(x.shape[0], 18, 3, 32, 3).mean(axis=(2, 4)) if x.ndim == 3 else x
    D = np.abs(np.diff(S, axis=0))  # 이웃 장면끼리 차이
    still = np.percentile(cells(D), 35, axis=0) < 6  # 장면 쌍의 35% 이상에서 거의 그대로
    tex = cells(np.abs(S - np.median(S, axis=(1, 2), keepdims=True))).mean(axis=0) > 12
    edge = cells(np.abs(np.diff(S, axis=2, prepend=S[:, :, :1]))).mean(axis=0) > 4  # 글자·테두리 같은 결
    fixed = still & (tex | edge)

    def boxes(mask):
        from scipy.ndimage import label, find_objects
        gh, gw = mask.shape
        lb, k = label(mask)
        out = []
        for sl in find_objects(lb):
            y, x = sl
            if (y.stop - y.start) * (x.stop - x.start) < 2:
                continue
            out.append([round(x.start / gw, 2), round(y.start / gh, 2), round(x.stop / gw, 2), round(y.stop / gh, 2)])
        return sorted(out, key=lambda b: -(b[2] - b[0]) * (b[3] - b[1]))[:6]
    res = {"duration": fmt_t(dur), "seconds": round(dur, 1), "size": "%dx%d" % (vw or 0, vh or 0), "samples": samples}
    res["fixed_regions"] = boxes(fixed) if fixed.mean() < 0.6 else []
    # 가운데 60초: 장면 전환 빈도·움직임·계속 움직이는 칸
    prog(j, 0.5, "장면 전환·움직임 보는 중")
    mid = max(0.0, dur / 2 - 30)
    seq = [np.asarray(im.convert("L").resize((96, 54)), dtype=np.float32) for _, im in frame_stream(src, 2.0, 320, mid, min(dur, mid + 60))]
    if len(seq) > 4:
        diffs = [float((np.abs(seq[i] - seq[i - 1]) > 22).mean()) for i in range(1, len(seq))]
        span = len(seq) / 2.0
        res["cuts_per_min"] = round(sum(1 for d in diffs if d > 0.4) * 60 / span, 1)
        res["motion"] = round(float(np.mean(diffs)) * 100, 1)
        ch = np.array([((np.abs(seq[i] - seq[i - 1]) > 22).reshape(9, 6, 16, 6).mean(axis=(1, 3)) > 0.05) for i in range(1, len(seq))]).mean(axis=0)
        busy = (ch > 0.5) & (ch > 3 * max(0.03, float(np.median(ch))))
        res["busy_regions"] = boxes(busy) if 0 < busy.mean() < 0.4 else []
    # 소리: 앞·가운데·뒤 10초씩
    prog(j, 0.7, "소리 종류 보는 중")
    try:
        tally = {}
        if FAKE:
            tally = {"Speech": 0.8, "Music": 0.3}
        else:
            import torch
            fe, m = get_model("ast", load_ast, heavy=False)
            id2 = m.config.id2label
            for c in (0.2, 0.5, 0.8):
                au = audio_all(asrc, 16000, dur * c, min(dur, dur * c + 10))
                x = fe([au[k:k + 32000] for k in range(0, max(1, len(au) - 16000), 32000)], sampling_rate=16000, return_tensors="pt")["input_values"].to(device())
                if device() == "cuda":
                    x = x.half()
                with torch.no_grad():
                    pr = torch.sigmoid(m(input_values=x).logits.float()).cpu().numpy().mean(axis=0)
                for k in pr.argsort()[::-1][:6]:
                    tally[id2[int(k)]] = max(tally.get(id2[int(k)], 0), round(float(pr[k]), 2))
        res["audio"] = sorted([{"label": k, "p": v} for k, v in tally.items()], key=lambda x: -x["p"])[:8]
    except Exception as e:
        res["audio"] = "소리 없음 또는 읽지 못함 (%s)" % str(e)[:80]
    sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
    res["sheet"] = contact_sheet([(im, fmt_t(t)) for t, im in pairs], sp, cols=4, tile=300)
    res["note"] = ("text: 화면 중 글자·선 비율(%) · faces: 얼굴 수 · fixed_regions: 계속 그대로인 글자·로고 영역 [x0,y0,x1,y1](0~1, 점수판·자막 띠·로고 후보) · "
                   "busy_regions: 계속 움직이는 작은 영역(얼굴 작은 창·채팅 창 후보) · cuts_per_min: 분당 장면 전환 · motion: 움직임(%)")
    return res


TASKS.update({"recipe": task_recipe, "survey": task_survey, "python": task_python, "python_light": task_python})
GET_ROUTES.update({"/recipe/result": recipe_result, "/recipe/frame": recipe_frame})
POST_ROUTES.update({"/recipe/estimate": recipe_estimate})
