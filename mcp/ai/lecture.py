# MineMedia AI 도우미 — 강의노트 재료 (server.py 이름 공간에서 실행됨)
#   강의 영상(파일·유튜브)이나 지켜본 실시간 강의에서: 말(받아 적기) + 판서·슬라이드가 바뀔 때마다 캡처 + 캡처의 글자(Qwen-VL)
#   → 15분 단위 '재료'로 나눠 Claude 에게 줌 → Claude 가 강의노트를 씀 → notes 로 PC 에 md·html·docx 로 저장.

LECT = os.path.join(ROOT, "lectures")
os.makedirs(LECT, exist_ok=True)


def _small(im):
    import numpy as np
    return np.asarray(im.convert("L").resize((96, 54)), dtype=np.float32)


def _frac(a, b):
    import numpy as np
    return float((np.abs(a - b) > 22).mean())


def _ink(im):
    """글씨·그림이 있는 칸 (바탕색과 크게 다른 곳)"""
    import numpy as np
    g = np.asarray(im.convert("L").resize((192, 108)), dtype=np.float32)
    ink = np.abs(g - np.median(g)) > 35
    # 꽉 찬 덩어리(앞을 지나가는 사람·사진)는 빼고 가는 글씨·선만: 12×12 칸 중 55% 넘게 찬 칸은 덩어리로 봄
    c = ink.reshape(9, 12, 16, 12).mean(axis=(1, 3))
    solid = np.repeat(np.repeat(c > 0.55, 12, axis=0), 12, axis=1)
    return ink & ~solid


def _dhash(im):
    import numpy as np
    g = np.asarray(im.convert("L").resize((17, 16)), dtype=np.float32)
    return (g[:, 1:] > g[:, :-1]).ravel()


class KeyTracker:
    """판서·슬라이드 캡처: 화면이 멈춰 있을 때만 보고, 조금씩 더 쓰면 더 꽉 찬 상태로 바꿔 두다가
    크게 바뀌면(슬라이드 넘김·칠판 지움) 바로 앞 상태를 한 장으로 남김. 오래 계속 쓰면 3분마다 중간 상태도 남김."""

    def __init__(self, change=0.035, big=0.2, max_age=180.0):
        self.change, self.big, self.max_age = change, big, max_age
        self.prev = None
        self.still = 0
        self.last_stable_t = 0.0
        self.pend = None
        self.pend_ink = None
        self.pend_t0 = 0.0
        self.kept_s = None
        self.hashes = []

    def feed(self, t, im):
        s = _small(im)
        ink = _ink(im)
        motion = _frac(s, self.prev) if self.prev is not None else 1.0
        self.prev = s
        out = []
        if motion > 0.02:
            self.still = 0
            if t - self.last_stable_t < 60:  # 움직이는 중 (사람이 지나감 등): 멈출 때까지 기다림
                return out
        else:
            self.still += 1
            if self.still < 2:
                return out
        self.last_stable_t = t
        if self.pend is None:
            if self.novel(s, ink):
                self.pend, self.pend_t0, self.pend_ink = (t, im, s), t, ink
            return out
        d = _frac(s, self.pend[2])
        if d <= 0.004:
            return out
        old = self.pend_ink
        gone = float((old & ~ink).sum())
        removed = gone / max(1.0, float(old.sum()))
        if d > self.big * 2.5 or removed > 0.25 or gone / old.size > 0.0008:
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
        if self.kept_s is not None and _frac(s, self.kept_s) > self.change:
            return True
        return all(float((ink ^ k).sum()) / ink.size > 0.0015 for k in self.hashes[-60:])

    def commit(self):
        if not self.pend:
            return None
        t, im, s = self.pend
        ink = self.pend_ink
        self.pend = None
        self.kept_s = s
        if ink is not None and any(float((ink ^ k).sum()) / ink.size < 0.0008 for k in self.hashes[-60:]):  # 거의 같은 장면은 한 번만
            return None
        if ink is not None:
            self.hashes.append(ink)
        return (t, im)

    def finish(self):
        c = self.commit()
        return [c] if c else []


def frames_16x9(src, fps=1.0, size=(1280, 720), start=0.0, end=None):
    """(시각, 그림): 키프레임만 풀어서 빠르게 (슬라이드·판서는 이걸로 충분)"""
    from PIL import Image
    w, h = size
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-skip_frame", "nokey"]
    if start > 0:
        cmd += ["-ss", "%.2f" % start]
    cmd += ["-i", src]
    if end:
        cmd += ["-t", "%.2f" % max(0.1, end - start)]
    cmd += ["-an", "-vf", "fps=%g,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2" % (fps, w, h, w, h),
            "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, creationflags=NOWIN)
    n, i = w * h * 3, 0
    try:
        while True:
            b = p.stdout.read(n)
            if len(b) < n:
                break
            yield start + i / fps, Image.frombuffer("RGB", (w, h), b, "raw", "RGB", 0, 1).copy()
            i += 1
    finally:
        p.stdout.close()
        p.wait()


OCR_PROMPT = ("This is a frame from a lecture. Transcribe everything written on the board or slide, keeping the structure "
              "(titles, bullet points, numbered steps). Write math in LaTeX between $ signs. Describe any diagram, graph or picture in one short line in [brackets]. "
              "Ignore video-player buttons, logos and subtitles burned in at the very bottom. If there is no board or slide content, output nothing.")


def ocr_lecture(im):
    if FAKE:
        return "시험 판서: $E = mc^2$"
    L = llm()
    with use_lock("llm"):
        return llm_gen(L, OCR_PROMPT, images=[im], max_new=700)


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
    return {"id": key, "title": m.get("title"), "duration": fmt_t(dur), "keyframes": len(m["keyframes"]),
            "transcript_chars": sum(len(s["text"]) for s in m["segments"]), "parts": max(1, int(math.ceil(dur / (part_min * 60.0)))) if dur else 1,
            "part_minutes": part_min, "ocr": m.get("ocr", True)}


def ocr_all(j, kfs, p0=0.55, p1=0.95):
    ok_n = 0
    for i, k in enumerate(kfs):
        if k.get("ocr") is not None:
            continue
        prog(j, p0 + (p1 - p0) * i / max(1, len(kfs)), "판서·화면 글자 읽는 중 %d/%d" % (i + 1, len(kfs)))
        try:
            from PIL import Image
            k["ocr"] = ocr_lecture(Image.open(k["path"]).convert("RGB")).strip()
            ok_n += 1
        except Exception as e:
            k["ocr"] = ""
            k["ocr_error"] = friendly(e)
            log("판서 읽기 실패", repr(e))
            if "메모리" in k["ocr_error"] or ok_n == 0 and i >= 2:
                break
    return kfs


def task_lecture(j, a):
    """강의 영상 → 재료 (src: 화면을 읽을 영상, audio_src: 소리, segments: 이미 있는 자막)"""
    src = a["src"]
    key = "v_" + src_key(src, "lec3")
    d = os.path.join(LECT, key)
    if os.path.exists(os.path.join(d, "material.json")) and not a.get("redo"):
        m = load_material(key)
        return summary(key, m)
    os.makedirs(d, exist_ok=True)
    dur = media_duration(src) or media_duration(a.get("audio_src") or src)
    fps = 1.0 if dur < 7200 else 0.5
    tr = KeyTracker()
    kfs = []

    def keep(t, im):
        n = len(kfs) + 1
        p = os.path.join(d, "kf_%03d.jpg" % n)
        im.save(p, quality=88)
        kfs.append({"n": n, "t": round(t, 1), "path": p, "ocr": None})

    prog(j, 0.02, "판서·슬라이드 장면 고르는 중")
    last = 0.0
    for t, im in frames_16x9(src, fps):
        for tt, ii in tr.feed(t, im):
            keep(tt, ii)
        if t - last > 30:
            last = t
            prog(j, 0.02 + 0.3 * min(1.0, t / max(1, dur)), "판서·슬라이드 장면 고르는 중 %s / %s (%d장)" % (fmt_t(t), fmt_t(dur), len(kfs)))
    for tt, ii in tr.finish():
        keep(tt, ii)
    # 말
    segs = a.get("segments")
    if not segs:
        prog(j, 0.33, "말 받아 적는 중 (Whisper)")
        res = task_transcribe(j, {"src": a.get("audio_src") or src, "lang": a.get("lang")})
        segs = res["segments"]
        dur = dur or res.get("duration") or 0
    prog(j, 0.55, "판서·화면 글자 읽는 중")
    ocr_all(j, kfs)
    m = {"title": a.get("title") or "", "source": a.get("source") or src, "duration": dur, "segments": segs, "keyframes": kfs, "made": time.time()}
    save_material(key, m)
    return summary(key, m)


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
    ocr_all(j, kfs, 0.1, 0.95)
    segs = [{"start": round(t - w.started, 1), "end": round(t - w.started + 5, 1), "text": s} for t, s in w.lines]
    m = {"title": a.get("title") or w.title or w.name, "source": "지켜보기 " + w.name, "duration": time.time() - w.started, "segments": segs, "keyframes": kfs,
         "made": time.time(), "live": True}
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

def _protect_math(md):
    keep = []

    def sub(m):
        keep.append(m.group(0))
        return "\x00M%d\x00" % (len(keep) - 1)
    md2 = re.sub(r"\$\$.+?\$\$|\$[^$\n]+?\$", sub, md, flags=re.S)
    return md2, keep


def md_to_html(md, title):
    import markdown
    from html import escape
    md2, keep = _protect_math(md)
    body = markdown.markdown(md2, extensions=["tables", "fenced_code", "sane_lists"])
    body = re.sub("\x00M(\\d+)\x00", lambda m: escape(keep[int(m.group(1))]), body)
    return ("<!DOCTYPE html><html lang='ko'><head><meta charset='utf-8'><title>%s</title>"
            "<script>window.MathJax={tex:{inlineMath:[['$','$']]}};</script>"
            "<script src='https://cdn.jsdelivr.net/npm/mathjax@3/es5/tex-chtml.js' async></script>"
            "<style>body{font-family:'Malgun Gothic','Apple SD Gothic Neo',sans-serif;max-width:880px;margin:32px auto;padding:0 20px;line-height:1.7;color:#222}"
            "img{max-width:100%%;border:1px solid #ddd;border-radius:6px;margin:8px 0}h1{border-bottom:2px solid #333;padding-bottom:6px}"
            "h2{margin-top:2em;border-bottom:1px solid #ccc}code{background:#f3f3f3;padding:1px 4px;border-radius:3px}"
            "table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:4px 8px}blockquote{color:#555;border-left:4px solid #ddd;margin:0;padding-left:12px}"
            "@media print{body{margin:0}}</style></head><body>%s</body></html>") % (escape(title), body)


def _runs(par, text):
    """**굵게** 만 살림"""
    for i, part in enumerate(re.split(r"\*\*(.+?)\*\*", text)):
        if part:
            r = par.add_run(part)
            r.bold = (i % 2 == 1)


def md_to_docx(md, path, base_dir):
    from docx import Document
    from docx.shared import Pt, Cm
    doc = Document()
    st = doc.styles["Normal"]
    st.font.name = "Malgun Gothic"
    st.font.size = Pt(11)
    try:
        st.element.rPr.rFonts.set("{http://schemas.openxmlformats.org/wordprocessingml/2006/main}eastAsia", "Malgun Gothic")
    except Exception:
        pass
    table_rows = []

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
                t.cell(i, k).text = c.replace("**", "")
        table_rows.clear()

    in_code = False
    for line in md.splitlines():
        s = line.rstrip()
        if s.strip().startswith("```"):
            in_code = not in_code
            continue
        if in_code:
            p = doc.add_paragraph(s)
            p.runs and setattr(p.runs[0].font, "name", "Consolas")
            continue
        if s.strip().startswith("|"):
            table_rows.append(s)
            continue
        flush_table()
        m = re.match(r"^(#{1,4})\s+(.*)", s)
        img = re.match(r"^\s*!\[([^\]]*)\]\(([^)]+)\)\s*$", s)
        if m:
            doc.add_heading(m.group(2).replace("**", ""), level=min(len(m.group(1)) - 1, 3))
        elif img:
            p = os.path.join(base_dir, img.group(2))
            if os.path.exists(p):
                doc.add_picture(p, width=Cm(15))
                if img.group(1):
                    cap = doc.add_paragraph(img.group(1))
                    cap.runs[0].italic = True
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
    m = None
    if a.get("id"):
        m = load_material(a["id"])
    used = []

    def img(mm):
        alt, ref = mm.group(1), mm.group(2)
        km = re.fullmatch(r"kf:(\d+)", ref.strip())
        if km and m:
            n = int(km.group(1))
            for kf in m["keyframes"]:
                if kf["n"] == n and os.path.exists(kf["path"]):
                    name = "판서_%03d.jpg" % n
                    shutil.copyfile(kf["path"], os.path.join(d, "그림", name))
                    used.append(n)
                    return "![%s](그림/%s)" % (alt, name)
            return "*(캡처 #%d 없음)*" % n
        return mm.group(0)
    md = re.sub(r"!\[([^\]]*)\]\(([^)]+)\)", img, md)
    fmts = a.get("formats") or ["md", "html", "docx"]
    out = {"folder": d, "images": len(used)}
    if "md" in fmts:
        p = os.path.join(d, title + ".md")
        open(p, "w", encoding="utf-8").write(md)
        out["md"] = p
    if "html" in fmts:
        p = os.path.join(d, title + ".html")
        open(p, "w", encoding="utf-8").write(md_to_html(md, title))
        out["html"] = p
    if "docx" in fmts:
        p = os.path.join(d, title + ".docx")
        md_to_docx(md, p, d)
        out["docx"] = p
    return out


TASKS.update({"lecture": task_lecture, "lecture_watch": task_lecture_watch, "notes": task_notes})
GET_ROUTES.update({"/lecture/part": lecture_part, "/lecture/frame": lecture_frame, "/lecture/list": lecture_list})
