# MineMedia AI 도우미 — 영상 편집 (server.py·live.py 이름 공간에서 실행됨)
#   probe(영상 정보) · frames(PC 영상의 장면 그림) · render(자르기·이어 붙이기·전환·제목·나레이션·자막·배경음악 → 새 파일)
# 원본은 건드리지 않고 늘 새 파일로. 남의 유튜브 영상은 받지 않음 (PC에 있는 영상만).

_ENC = [None]


# 어디서나 열리게: 4:2:0 8비트 H.264 High (윈도우 미디어 플레이어·휴대폰·TV). 글자·그림을 얹으면 ffmpeg 이 4:4:4 를 골라
# "High 4:4:4" 로 만들어 버리는데, 그건 윈도우 기본 플레이어가 못 엶 → 늘 yuv420p 로 고정.
PLAY_SAFE = ["-pix_fmt", "yuv420p", "-profile:v", "high", "-tag:v", "avc1"]
X264_ENC = ["-c:v", "libx264", "-preset", "veryfast", "-crf", "20"]


def video_encoder():
    """그래픽카드 인코더(NVENC)가 되면 그것, 아니면 x264"""
    if _ENC[0]:
        return _ENC[0]
    enc = ["-c:v", "libx264", "-preset", "veryfast", "-crf", "20"]
    try:
        p = subprocess.run([ffmpeg(), "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=256x144:d=0.2", "-c:v", "h264_nvenc",
                            "-f", "null", "-"], capture_output=True, timeout=60, creationflags=NOWIN)
        if p.returncode == 0:
            enc = ["-c:v", "h264_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "21", "-b:v", "0"]
    except Exception:
        pass
    _ENC[0] = enc
    log("영상 인코더", enc[1])
    return enc


def probe(path):
    p = subprocess.run([ffmpeg(), "-hide_banner", "-i", path], capture_output=True, text=True, timeout=60, creationflags=NOWIN, encoding="utf-8", errors="ignore")
    e = p.stderr
    out = {"path": path, "duration": 0.0, "video": None, "audio": None}
    m = re.search(r"Duration:\s*(\d+):(\d+):([\d.]+)", e)
    if m:
        out["duration"] = round(int(m.group(1)) * 3600 + int(m.group(2)) * 60 + float(m.group(3)), 2)
    m = re.search(r"Video:\s*([^,\s]+).*?(\d{2,5})x(\d{2,5})(?:.*?([\d.]+) fps)?", e)
    if m:
        out["video"] = {"codec": m.group(1), "size": "%sx%s" % (m.group(2), m.group(3)), "fps": float(m.group(4)) if m.group(4) else None}
    m = re.search(r"Audio:\s*([^,\s]+).*?(\d+) Hz", e)
    if m:
        out["audio"] = {"codec": m.group(1), "rate": int(m.group(2))}
    if not out["duration"] and not out["video"] and not out["audio"]:
        raise RuntimeError("영상을 열지 못했습니다: " + e[-200:])
    return out


def grab(path, t, height=720):
    from PIL import Image
    import io
    p = subprocess.run([ffmpeg(), "-hide_banner", "-loglevel", "error", "-ss", "%.3f" % t, "-i", path, "-frames:v", "1",
                        "-vf", "scale=-2:'min(%d,ih)'" % height, "-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "3", "pipe:1"],
                       capture_output=True, timeout=120, creationflags=NOWIN)
    if not p.stdout:
        raise RuntimeError("%s 초 장면을 뽑지 못했습니다: %s" % (t, p.stderr.decode("utf-8", "ignore")[-200:]))
    return Image.open(io.BytesIO(p.stdout)).convert("RGB")


def task_probe(j, a):
    return probe(a["path"])


def task_frames(j, a):
    """PC 영상의 여러 시점 → 한 장 (번호 붙임). times 가 없으면 고르게 every 초마다/또는 count 장"""
    path = a["path"]
    info = probe(path)
    dur = info["duration"] or 0
    times = [float(t) for t in (a.get("times") or [])]
    if not times:
        n = int(a.get("count") or 12)
        every = float(a.get("every") or 0)
        if every > 0:
            times = [t for t in frange(0.5, dur, every)][:60]
        else:
            times = [dur * (i + 0.5) / n for i in range(n)]
    items = []
    for i, t in enumerate(times):
        prog(j, i / max(1, len(times)), "장면 뽑는 중 %d/%d" % (i + 1, len(times)))
        try:
            items.append((grab(path, t, int(a.get("height") or (720 if len(times) == 1 else 360))), fmt_t(t)))
        except Exception as e:
            log("frame", e)
    if not items:
        raise RuntimeError("장면을 하나도 뽑지 못했습니다")
    sheet = os.path.join(CACHE, "frames_%s.jpg" % uuid.uuid4().hex[:8])
    if len(items) == 1:
        items[0][0].save(sheet, quality=88)
    else:
        contact_sheet(items, sheet, cols=4 if len(items) > 6 else 3, tile=360)
    return {"sheet": sheet, "times": [fmt_t(t) for t in times], "duration": fmt_t(dur), "size": (info.get("video") or {}).get("size")}


def frange(a, b, s):
    while a < b:
        yield a
        a += s


# ---- 편집 렌더 ----

def card_image(W, H, title, sub=None, bg=(14, 16, 22)):
    from PIL import Image, ImageDraw
    im = Image.new("RGB", (W, H), bg)
    d = ImageDraw.Draw(im)
    f1, f2 = ui_font(int(H * 0.075)), ui_font(int(H * 0.04))
    lines = wrap_text(d, title or "", f1, int(W * 0.85))
    y = H * 0.42 - len(lines) * H * 0.045
    for ln in lines:
        w = d.textlength(ln, font=f1)
        d.text(((W - w) / 2, y), ln, fill=(245, 245, 245), font=f1)
        y += H * 0.095
    if sub:
        w = d.textlength(sub, font=f2)
        d.text(((W - w) / 2, y + H * 0.02), sub, fill=(190, 190, 200), font=f2)
    return im


def wrap_text(d, text, font, maxw):
    out = []
    for para in (text or "").split("\n"):
        cur = ""
        for ch in para.split(" "):
            t = (cur + " " + ch).strip()
            if d.textlength(t, font=font) <= maxw or not cur:
                cur = t
            else:
                out.append(cur)
                cur = ch
        # 띄어쓰기 없이 긴 줄(한국어 붙여 쓴 글 등)은 글자 단위로
        while d.textlength(cur, font=font) > maxw and len(cur) > 1:
            k = len(cur)
            while k > 1 and d.textlength(cur[:k], font=font) > maxw:
                k -= 1
            out.append(cur[:k])
            cur = cur[k:]
        out.append(cur)
    return [x for x in out if x != ""] or [""]


def sub_image(W, H, text):
    """화면 아래 자막 한 줄 묶음 (투명 PNG)"""
    from PIL import Image, ImageDraw
    fs = max(18, int(H * 0.045))
    font = ui_font(fs)
    im = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    lines = wrap_text(d, text, font, int(W * 0.86))[:3]
    lh = int(fs * 1.35)
    y = H - int(H * 0.07) - lh * len(lines)
    for ln in lines:
        w = d.textlength(ln, font=font)
        x = (W - w) / 2
        d.rounded_rectangle([x - fs * 0.4, y - fs * 0.15, x + w + fs * 0.4, y + lh - fs * 0.05], radius=fs // 4, fill=(0, 0, 0, 150))
        d.text((x, y), ln, fill=(255, 255, 255, 255), font=font, stroke_width=max(1, fs // 16), stroke_fill=(0, 0, 0, 255))
        y += lh
    return im


def srt_time(t):
    ms = int(round(t * 1000))
    return "%02d:%02d:%02d,%03d" % (ms // 3600000, ms // 60000 % 60, ms // 1000 % 60, ms % 1000)


def run_ff(args, j=None, total=None, msg="만드는 중"):
    """ffmpeg 실행 (진행률: -progress)"""
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-progress", "pipe:1", "-nostats"] + args
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=NOWIN, text=True, encoding="utf-8", errors="ignore")
    err = []
    threading.Thread(target=lambda: err.extend(p.stderr.readlines()), daemon=True).start()
    for line in p.stdout:
        if j is not None and total and line.startswith("out_time_ms="):
            try:
                t = int(line.split("=")[1]) / 1e6
                prog(j, max(j["progress"], 0.6 + 0.38 * min(1.0, t / total)), "%s %s / %s" % (msg, fmt_t(t), fmt_t(total)))
            except Exception:
                pass
    p.wait()
    if p.returncode != 0:
        raise RuntimeError("영상 만들기 실패: " + "".join(err)[-600:])


def task_render(j, a):
    """편집안 → 새 영상 파일.
    clips: [{path, start, end, volume(1), mute, say(이 장면에서 읽을 해설), say_at(장면 안 몇 초 뒤, 0.4)}]
    titles: intro {text, sub, seconds} / outro {text, sub, seconds}
    narration: [{at(결과 영상 기준 초), text}] (clips 의 say 와 함께 써도 됨)
    voice, lang(ko), speed(1.0) · subtitles: burn|srt|none · transition: fade|cut, fade(0.4초)
    bgm: {path, volume(0.12)} · duck(나레이션 동안 원래 소리, 0.25) · size(1920x1080) · fps(30) · out"""
    import numpy as np
    W, H = [int(x) for x in str(a.get("size") or "1920x1080").lower().split("x")]
    W, H = W // 2 * 2, H // 2 * 2
    fps = float(a.get("fps") or 30)
    preview = bool(a.get("preview"))
    if preview:
        W, H, fps = 854, 480, min(fps, 30)
    fade = 0.0 if (a.get("transition") or "fade") == "cut" else float(a.get("fade") or 0.4)
    out = a["out"]
    os.makedirs(os.path.dirname(out) or ".", exist_ok=True)
    work = os.path.join(CACHE, "render_" + uuid.uuid4().hex[:8])
    os.makedirs(work, exist_ok=True)
    enc_fast = ["-c:v", "libx264", "-preset", "ultrafast", "-crf", "16"] if not preview else ["-c:v", "libx264", "-preset", "ultrafast", "-crf", "24"]
    vf_norm = "scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,fps=%g,format=yuv420p" % (W, H, W, H, fps)
    parts = []  # (파일, 길이, 해설 목록 [(장면 안 시각, 글)])

    def add_card(spec, name):
        if not spec:
            return
        if isinstance(spec, str):
            spec = {"text": spec}
        sec = float(spec.get("seconds") or 3)
        img = os.path.join(work, name + ".png")
        card_image(W, H, spec.get("text") or "", spec.get("sub")).save(img)
        dst = os.path.join(work, name + ".mp4")
        run_ff(["-loop", "1", "-t", "%.2f" % sec, "-i", img, "-f", "lavfi", "-t", "%.2f" % sec, "-i", "anullsrc=r=48000:cl=stereo",
                "-vf", vf_norm] + enc_fast + ["-c:a", "pcm_s16le", "-shortest", dst])
        says = [(0.5, spec["say"])] if spec.get("say") else []
        parts.append((dst, sec, says))

    clips = a.get("clips") or []
    if not clips:
        raise RuntimeError("clips 가 비었습니다")
    total_in = 0.0
    for c in clips:
        info = probe(c["path"])
        s = float(c.get("start") or 0)
        e = float(c.get("end") or info["duration"])
        if e <= s:
            raise RuntimeError("장면 끝이 시작보다 앞입니다: %s %s~%s" % (c["path"], s, e))
        c["_len"], c["_has_a"] = e - s, bool(info["audio"])
        total_in += e - s
    add_card(a.get("intro"), "intro")
    done = 0.0
    for i, c in enumerate(clips):
        s = float(c.get("start") or 0)
        L = c["_len"]
        prog(j, 0.02 + 0.3 * done / total_in, "장면 %d/%d 다듬는 중" % (i + 1, len(clips)))
        dst = os.path.join(work, "c%03d.mp4" % i)
        vol = 0.0 if c.get("mute") else float(c.get("volume") if c.get("volume") is not None else 1.0)
        spd = float(c.get("speed") or 1.0)
        vf = vf_norm if spd == 1 else "setpts=PTS/%g," % spd + vf_norm
        args = ["-ss", "%.3f" % s, "-t", "%.3f" % L, "-i", c["path"]]
        if c["_has_a"]:
            af = "aresample=48000,aformat=channel_layouts=stereo,volume=%g" % vol
            if spd != 1:
                af = "atempo=%g," % max(0.5, min(2.0, spd)) + af
            args += ["-vf", vf, "-af", af] + enc_fast + ["-c:a", "pcm_s16le", dst]
        else:
            args += ["-f", "lavfi", "-t", "%.3f" % L, "-i", "anullsrc=r=48000:cl=stereo", "-map", "0:v", "-map", "1:a", "-vf", vf] + enc_fast + ["-c:a", "pcm_s16le", "-shortest", dst]
        run_ff(args)
        says = []
        if c.get("say"):
            says.append((float(c.get("say_at") or 0.4), c["say"]))
        parts.append((dst, L / spd, says))
        done += L
    add_card(a.get("outro"), "outro")

    # 결과 영상에서 각 부분이 시작하는 시각 (전환이 겹치는 만큼 당겨짐)
    starts, t = [], 0.0
    for k, (_, L, _) in enumerate(parts):
        starts.append(t)
        t += L - (fade if k < len(parts) - 1 else 0)
    total = t
    # 해설: 부분별 say + 전체 기준 narration
    lines = []
    for k, (_, L, says) in enumerate(parts):
        for off, txt in says:
            lines.append((starts[k] + off, txt))
    for n in a.get("narration") or []:
        lines.append((float(n.get("at") or 0), n.get("text") or ""))
    lines = sorted([(t0, s) for t0, s in lines if s.strip()], key=lambda x: x[0])
    voice, lang, speed = a.get("voice"), a.get("lang") or "ko", float(a.get("speed") or 1.0)
    narr = []  # (시작, 끝, 글, wav)
    for i, (t0, txt) in enumerate(lines):
        prog(j, 0.33 + 0.25 * i / max(1, len(lines)), "해설 음성 만드는 중 %d/%d" % (i + 1, len(lines)))
        if a.get("no_voice"):
            narr.append((t0, t0 + max(2.0, len(txt) * 0.12), txt, None))
            continue
        w = tts_say(txt, voice, lang, speed)
        d = wav_dur(w)
        if narr and t0 < narr[-1][1] + 0.15:  # 앞 해설과 겹치면 뒤로 밈
            t0 = narr[-1][1] + 0.15
        narr.append((t0, t0 + d, txt, w))
    if narr and narr[-1][1] > total:
        log("해설이 영상보다 김: %.1f > %.1f" % (narr[-1][1], total))
    # 자막 파일 (언제나 같이 저장)
    srt_path = None
    if narr and (a.get("subtitles") or "burn") != "none":
        srt_path = os.path.splitext(out)[0] + ".srt"
        with open(srt_path, "w", encoding="utf-8-sig") as f:
            for i, (t0, t1, txt, _) in enumerate(narr):
                f.write("%d\n%s --> %s\n%s\n\n" % (i + 1, srt_time(t0), srt_time(t1), txt))

    # ---- 한 번에 합치기 ----
    prog(j, 0.6, "합치는 중")
    args, fc = [], []
    for p_, L, _ in parts:
        args += ["-i", p_]
    n = len(parts)
    # 영상·소리 잇기
    if n == 1:
        fc.append("[0:v]null[v0];[0:a]anull[a0]")
        vlast, alast = "v0", "a0"
    elif fade > 0:
        vprev, aprev = "0:v", "0:a"
        for k in range(1, n):
            off = starts[k]
            fc.append("[%s][%d:v]xfade=transition=fade:duration=%g:offset=%.3f[vx%d]" % (vprev, k, fade, off, k))
            fc.append("[%s][%d:a]acrossfade=d=%g[ax%d]" % (aprev, k, fade, k))
            vprev, aprev = "vx%d" % k, "ax%d" % k
        vlast, alast = vprev, aprev
    else:
        fc.append("".join("[%d:v][%d:a]" % (k, k) for k in range(n)) + "concat=n=%d:v=1:a=1[vc][ac]" % n)
        vlast, alast = "vc", "ac"
    idx = n
    # 자막 그림 얹기
    if narr and (a.get("subtitles") or "burn") == "burn":
        for i, (t0, t1, txt, _) in enumerate(narr):
            png = os.path.join(work, "s%03d.png" % i)
            sub_image(W, H, txt).save(png)
            args += ["-i", png]
            fc.append("[%s][%d:v]overlay=0:0:enable='between(t,%.3f,%.3f)'[vs%d]" % (vlast, idx, t0, t1, i))
            vlast = "vs%d" % i
            idx += 1
    # 해설 소리 + 원래 소리 줄이기 + 배경음악
    mix = [alast]
    if any(w for *_, w in narr):
        nl = []
        for i, (t0, t1, txt, w) in enumerate(narr):
            if not w:
                continue
            args += ["-i", w]
            ms = int(t0 * 1000)
            fc.append("[%d:a]aresample=48000,aformat=channel_layouts=stereo,adelay=%d|%d[n%d]" % (idx, ms, ms, i))
            nl.append("[n%d]" % i)
            idx += 1
        fc.append("".join(nl) + "amix=inputs=%d:normalize=0:duration=longest,apad=whole_dur=%.3f[narr]" % (len(nl), total))
        fc.append("[narr]asplit=2[narr1][narrsc]")
        duck = float(a.get("duck") if a.get("duck") is not None else 0.25)
        ratio = max(2.0, min(20.0, 1.0 / max(0.05, duck) * 2))
        fc.append("[%s][narrsc]sidechaincompress=threshold=0.015:ratio=%g:attack=30:release=500:makeup=1[aduck]" % (alast, ratio))
        mix = ["aduck", "narr1"]
    bgm = a.get("bgm")
    if bgm and bgm.get("path"):
        args += ["-stream_loop", "-1", "-i", bgm["path"]]
        fc.append("[%d:a]aresample=48000,aformat=channel_layouts=stereo,volume=%g,atrim=0:%.3f,afade=t=out:st=%.3f:d=2[bgm]" % (
            idx, float(bgm.get("volume") or 0.12), total, max(0, total - 2)))
        idx += 1
        mix.append("bgm")
    if len(mix) > 1:
        fc.append("".join("[%s]" % m for m in mix) + "amix=inputs=%d:normalize=0:duration=first,alimiter=limit=0.95[aout]" % len(mix))
    else:
        fc.append("[%s]alimiter=limit=0.95[aout]" % mix[0])
    graph = ";".join(fc)
    if len(graph) < 16000:
        gargs = ["-filter_complex", graph]
    else:
        fgraph = os.path.join(work, "graph.txt")
        open(fgraph, "w", encoding="utf-8").write(graph)
        gargs = ["-filter_complex_script", fgraph]
    enc = video_encoder() if not preview else ["-c:v", "libx264", "-preset", "veryfast", "-crf", "26"]
    tmp_out = out + ".part.mp4"
    run_ff(args + gargs + ["-map", "[%s]" % vlast, "-map", "[aout]", "-t", "%.3f" % total] + enc +
           PLAY_SAFE + ["-c:a", "aac", "-b:a", "192k", "-ac", "2", "-movflags", "+faststart", tmp_out], j, total, "합치는 중")
    os.replace(tmp_out, out)
    shutil.rmtree(work, ignore_errors=True)
    return {"path": out, "duration": fmt_t(total), "size": "%dx%d" % (W, H), "narration_lines": len(narr), "srt": srt_path,
            "encoder": enc[1], "preview": preview}


TASKS.update({"probe": task_probe, "frames": task_frames, "render": task_render})
