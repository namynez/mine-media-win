# MineMedia AI 도우미 — 이 PC 안에서만 도는 작은 AI 모델 서버 (127.0.0.1)
# MineMediaMCP 가 필요할 때 켜고, 일감(job)을 하나씩 처리한다. 그래픽카드 메모리(16GB)를 아끼려고 큰 모델은 한 번에 하나만 올리고,
# 5분 동안 안 쓰면 내리고, 30분 동안 일이 없으면 스스로 끝난다.
#
#   소리: transcribe(Whisper 받아 적기) · sounds(AST 소리 분류 + CLAP 말로 소리 찾기)
#   그림: scenes(영상 1초 한 장 색인·찾기, SigLIP 2) · photos(사진 폴더 색인·찾기) · cutout(배경 분리, BiRefNet/RMBG)
#         erase(LaMa 지우기) · faces(SCRFD 얼굴 찾기·모자이크) · genedit(Qwen-Image-Edit 말로 고치기)
# 결과는 늘 새 파일로 저장한다 (원본은 건드리지 않음).

import os, sys, json, time, uuid, hashlib, threading, traceback, subprocess, re, zipfile, shutil, urllib.request
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler

HERE = os.path.dirname(os.path.abspath(__file__))
PARTS = ["live.py", "edit.py", "screen.py", "lecture.py", "photo.py", "recipe.py", "track.py"]  # 같은 폴더의 덧붙는 코드 (이 파일의 이름 공간에서 실행)
VERSION = hashlib.sha1(b"".join(open(os.path.join(HERE, f), "rb").read() for f in ["server.py"] + PARTS if os.path.exists(os.path.join(HERE, f)))).hexdigest()[:12]  # 코드가 바뀌면 MCP 가 새로 켬
ROOT = os.environ.get("MINEMEDIA_AI_DIR") or os.path.join(os.environ.get("LOCALAPPDATA", os.path.expanduser("~/.cache")), "MineMedia", "ai")
CACHE = os.path.join(ROOT, "cache")
os.makedirs(CACHE, exist_ok=True)
os.environ.setdefault("HF_HOME", os.path.join(ROOT, "models"))
os.environ.setdefault("HF_HUB_DISABLE_TELEMETRY", "1")
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
# transformers 5.2x 는 기본으로 허브의 가속 커널(liger 등, Triton 필요)을 받아 끼움 → Windows 에는 Triton 이 없어 모델을 못 올림. 끔.
os.environ.setdefault("USE_HUB_KERNELS", "NO")
PORT = int(os.environ.get("MINEMEDIA_AI_PORT", "37891"))
FAKE = os.environ.get("MINEMEDIA_AI_FAKE") == "1"  # 시험용: 모델 없이 흐름만
IS_WIN = os.name == "nt"
NOWIN = 0x08000000 if IS_WIN else 0

LOG = open(os.path.join(ROOT, "ai-log.txt"), "a", encoding="utf-8", buffering=1)


def log(*a):
    LOG.write(time.strftime("%Y-%m-%d %H:%M:%S ") + " ".join(str(x) for x in a) + "\n")


# 쓰는 모델 (용량은 대략). 개인·비상업 용도 → 성능 우선.
MODELS = {
    "whisper": "openai/whisper-large-v3",
    "ast": "MIT/ast-finetuned-audioset-10-10-0.4593",
    "clap": "laion/larger_clap_general",
    "siglip": "google/siglip2-so400m-patch16-512",
    "birefnet": "ZhengPeng7/BiRefNet_HR",
    "rmbg": "briaai/RMBG-2.0",  # 허락받아야 받을 수 있는 모델: HF_TOKEN 이 있을 때만, 없으면 BiRefNet
    "lama": "https://github.com/Sanster/models/releases/download/add_big_lama/big-lama.pt",
    "scrfd": "https://github.com/deepinsight/insightface/releases/download/v0.7/buffalo_l.zip",
    "qwenedit": "Qwen/Qwen-Image-Edit-2509",
    "qwenedit_gguf": "QuantStack/Qwen-Image-Edit-2509-GGUF",
}

# ---------------- 일감(job) ----------------

JOBS = {}
JLOCK = threading.Lock()
QUEUES = {"gpu": [], "light": []}  # 그래픽카드 일감 / 가벼운 일감(파일 저장 등)은 따로 줄 서서 서로 기다리지 않음
QUEUE = QUEUES["gpu"]
QCOND = threading.Condition()
JCOND = threading.Condition()  # 일감 상태가 바뀌면 깨움 (/job/wait 가 기다림)
LAST_ACTIVE = [time.time()]
LIGHT_KINDS = {"notes", "probe", "frames", "organize_apply", "organize_undo", "organize_name", "python_light"}
EXPERIENCE = os.path.join(ROOT, "experience.jsonl")  # 무엇을 어떤 설정으로 돌렸고 결과가 어땠는지 (다음에 설정 고를 때 참고)


def record_experience(j):
    """끝난 일감을 짧게 기록 (주소·긴 자료는 뺌)"""
    if j["kind"] in ("probe", "frames", "notes"):
        return
    try:
        drop = {"src", "audio_src", "segments", "path", "render_to"}
        args = {k: v for k, v in (j.get("args") or {}).items() if k not in drop}
        if isinstance(args.get("args"), dict):
            args["args"] = {k: v for k, v in args["args"].items() if k not in drop | {"source"}}
        if "code" in args:
            args["code"] = args["code"][:300]
        r = j.get("result") if isinstance(j.get("result"), dict) else {}
        keep = {}
        for k in ("timing", "keyframes", "count", "total_seconds", "duration", "speed_fps", "frames", "parts", "steps"):
            if k in r:
                keep[k] = r[k] if k != "steps" else [{"id": x.get("id"), "op": x.get("op"), "result": x.get("result"), "seconds": x.get("seconds")} for x in r[k]]
        e = {"id": j["id"], "at": time.strftime("%Y-%m-%d %H:%M"), "kind": j["kind"], "state": j["state"], "seconds": round(time.time() - j.get("started", time.time()), 1),
             "title": (j.get("args") or {}).get("title") or "", "args": args, "result": keep}
        if j.get("error"):
            e["error"] = j["error"][:300]
        with open(EXPERIENCE, "a", encoding="utf-8") as f:
            f.write(json.dumps(e, ensure_ascii=False, default=str) + "\n")
    except Exception as ex:
        log("경험 기록 실패", repr(ex))


def experience_list(q):
    n = int(q.get("n") or 20)
    kind = q.get("kind") or ""
    rows = []
    if os.path.exists(EXPERIENCE):
        for line in open(EXPERIENCE, encoding="utf-8").read().splitlines()[-2000:]:
            try:
                e = json.loads(line)
            except Exception:
                continue
            if kind and e.get("kind") != kind and e.get("type") != "note":
                continue
            rows.append(e)
    notes = {}
    for e in rows:
        if e.get("type") == "note":
            notes.setdefault(e["ref"], []).append(e)
    out = []
    for e in rows:
        if e.get("type") == "note":
            continue
        if e["id"] in notes:
            e["notes"] = [x["text"] for x in notes[e["id"]]]
        out.append(e)
    free = [x for x in rows if x.get("type") == "note" and not x.get("ref")]
    return 200, {"runs": out[-n:], "notes": free[-n:]}


def experience_note(q, b):
    e = {"type": "note", "ref": b.get("id") or "", "topic": b.get("topic") or "", "text": (b.get("text") or "").strip(), "at": time.strftime("%Y-%m-%d %H:%M")}
    if not e["text"]:
        return 400, {"error": "text 가 필요합니다"}
    with open(EXPERIENCE, "a", encoding="utf-8") as f:
        f.write(json.dumps(e, ensure_ascii=False) + "\n")
    return 200, {"saved": e}


class Cancelled(Exception):
    pass


def new_job(kind, args):
    j = {"id": uuid.uuid4().hex[:10], "kind": kind, "args": args, "state": "queued", "progress": 0.0, "msg": "기다리는 중",
         "result": None, "error": None, "created": time.time(), "queue": "light" if kind in LIGHT_KINDS else "gpu", "ver": 0}
    with JLOCK:
        JOBS[j["id"]] = j
        # 오래된 일감 기록 정리
        for k in [k for k, v in JOBS.items() if v["state"] in ("done", "error", "cancelled") and time.time() - v["created"] > 3600]:
            del JOBS[k]
    with QCOND:
        QUEUES[j["queue"]].append(j)
        QCOND.notify_all()
    return j


def check_cancel(j):
    if j is not None and j.get("cancel"):
        raise Cancelled()


def touch(j):
    """상태가 바뀜 → 기다리는 쪽(MCP)에 바로 알림"""
    with JCOND:
        j["ver"] = j.get("ver", 0) + 1
        JCOND.notify_all()


def prog(j, p, msg=None):
    check_cancel(j)
    old = (round(j["progress"], 2), j["msg"])
    j["progress"] = max(0.0, min(1.0, p))
    if msg:
        j["msg"] = msg
    LAST_ACTIVE[0] = time.time()
    if (round(j["progress"], 2), j["msg"]) != old:
        touch(j)


def peek_add(j, t, path):
    """하는 중에 Claude 가 엿볼 수 있게 (지금까지 뽑은 장면)"""
    if j is None:
        return
    with JLOCK:
        pk = j.setdefault("peek", [])
        pk.append((round(float(t), 1), path))
        if len(pk) > 600:
            del pk[:len(pk) - 600]


def tune_of(j, ver):
    """하는 중에 바뀐 설정 (Claude 가 ai_job(tune) 으로 넣음) → (바뀌었으면 설정, 새 판)"""
    if j is None or j.get("tune_v", 0) == ver:
        return None, ver
    return dict(j.get("tune") or {}), j.get("tune_v", 0)


def job_peek(q):
    jj = JOBS.get(q.get("id", ""))
    if not jj:
        return 404, {"error": "그런 일감이 없습니다"}
    n = max(1, min(48, int(q.get("n") or 16)))
    pk = [x for x in list(jj.get("peek") or []) if os.path.exists(x[1])]
    out = {"state": jj["state"], "msg": jj["msg"], "progress": round(jj["progress"], 3), "captured": len(pk), "tune": jj.get("tune") or {}}
    if pk:
        from PIL import Image
        last = sorted(pk[-n:], key=lambda x: x[0])
        out["shown"] = [fmt_t(t) for t, _ in last]
        sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
        out["sheet"] = contact_sheet([(Image.open(p), fmt_t(t)) for t, p in last], sp, cols=4, tile=300)
    else:
        out["note"] = "아직 뽑은 장면이 없습니다 (이 일감은 장면을 뽑지 않거나 아직 앞 단계)"
    return 200, out


def job_tune(q, b):
    jj = JOBS.get(b.get("id", ""))
    if not jj:
        return 404, {"error": "그런 일감이 없습니다"}
    if jj["state"] not in ("queued", "running"):
        return 400, {"error": "이미 끝난 일감입니다 (설정을 바꿔 다시 돌리세요)"}
    with JLOCK:
        t = jj.setdefault("tune", {})
        for k, v in (b.get("values") or {}).items():
            if isinstance(v, dict) and isinstance(t.get(k), dict):
                t[k].update(v)
            else:
                t[k] = v
        jj["tune_v"] = jj.get("tune_v", 0) + 1
    log("일감 설정 바꿈", jj["id"], jj["kind"], json.dumps(b.get("values"), ensure_ascii=False)[:200])
    return 200, {"tune": jj["tune"], "note": "지금부터 처리하는 장면에 적용됩니다 (이미 지난 부분은 그대로)"}


def job_wait(q):
    """상태가 ver 보다 새로 바뀌거나 끝날 때까지 기다렸다가 답함 (최대 sec 초)"""
    jj = JOBS.get(q.get("id", ""))
    if not jj:
        return 404, {"error": "그런 일감이 없습니다 (AI 도우미가 다시 켜졌을 수 있음)"}
    ver = int(q.get("ver") or -1)
    end = time.time() + max(1, min(60, int(q.get("sec") or 25)))
    with JCOND:
        while jj.get("ver", 0) <= ver and jj["state"] in ("queued", "running") and time.time() < end:
            JCOND.wait(end - time.time())
    return 200, {k: v for k, v in jj.items() if k not in ("args", "procs", "peek")}


def cancel_jobs(which):
    """which: 일감 id 또는 'all'. 기다리는 일감은 바로 빼고, 하는 중인 일감은 다음 확인 때 멈춤 (돌리던 ffmpeg 도 끔)"""
    out = []
    with QCOND:
        for jj in list(JOBS.values()):
            if which not in ("all", jj["id"]) or jj["state"] not in ("queued", "running"):
                continue
            jj["cancel"] = True
            if jj["state"] == "queued":
                for qq in QUEUES.values():
                    if jj in qq:
                        qq.remove(jj)
                jj["state"], jj["msg"] = "cancelled", "취소됨"
                touch(jj)
            for p in list(jj.get("procs") or []):
                try:
                    p.kill()
                except Exception:
                    pass
            out.append({"id": jj["id"], "kind": jj["kind"], "was": jj["msg"]})
    return out


def job_proc(j, p):
    """일감이 띄운 프로그램 (취소하면 같이 끔)"""
    if j is not None:
        j.setdefault("procs", []).append(p)
    return p


def worker(qname="gpu"):
    q = QUEUES[qname]
    while True:
        with QCOND:
            while not q:
                QCOND.wait(5)
            j = q.pop(0)
        if j.get("cancel"):
            continue
        j["state"], j["msg"], j["started"] = "running", "시작", time.time()
        touch(j)
        LAST_ACTIVE[0] = time.time()
        try:
            fn = TASKS[j["kind"]]
            j["result"] = fn(j, j["args"])
            check_cancel(j)
            j["state"], j["progress"], j["msg"] = "done", 1.0, "끝"
            log("job", j["kind"], "done", round(time.time() - j["started"], 1), "s")
        except Exception as e:
            if j.get("cancel"):
                j["state"], j["msg"] = "cancelled", "취소됨"
                log("job", j["kind"], "취소됨", round(time.time() - j["started"], 1), "s")
            else:
                j["state"], j["error"] = "error", friendly(e)
                log("job", j["kind"], "error", repr(e), traceback.format_exc())
        finally:
            j.pop("procs", None)
            record_experience(j)
            touch(j)
            LAST_ACTIVE[0] = time.time()


def friendly(e):
    s = str(e)
    if "out of memory" in s.lower() or "CUDA out of memory" in s:
        extra = " 실시간 통역·지켜보기가 켜져 있으면 그것도 그래픽카드를 쓰니 끄고 다시 해 보세요." if live_busy() else ""
        return "그래픽카드 메모리가 부족합니다. 다른 프로그램(게임 등)을 닫거나 크기를 줄여 다시 시도하세요." + extra + " (" + s[:200] + ")"
    if "401" in s or "gated" in s.lower():
        return "이 모델은 받으려면 허락(로그인)이 필요합니다: " + s[:300]
    return s[:800]


# ---------------- 장치·모델 관리 ----------------

_torch = None


def torch_():
    global _torch
    if _torch is None:
        import torch
        _torch = torch
    return _torch


def device():
    t = torch_()
    return "cuda" if t.cuda.is_available() else "cpu"


def fdtype():
    t = torch_()
    return t.float16 if device() == "cuda" else t.float32


LOADED = {}  # 이름 → (객체, 마지막 사용 시각, 무거움)
MLOCK = threading.RLock()
_ULOCKS = {}


def use_lock(name):
    """같은 모델을 여러 곳(일감·지켜보기·통역)이 동시에 쓰지 않게"""
    with MLOCK:
        if name not in _ULOCKS:
            _ULOCKS[name] = threading.Lock()
        return _ULOCKS[name]


def pick_dev():
    """실시간 일(지켜보기·통역)용 모델을 올릴 그래픽카드: 비어 있는 메모리가 가장 많은 것 (보통 PC 에 한 장뿐 → 그 장)"""
    if FAKE:
        return "cpu"
    t = torch_()
    if not t.cuda.is_available():
        return "cpu"
    best, bf = 0, -1
    for i in range(t.cuda.device_count()):
        try:
            f = t.cuda.mem_get_info(i)[0]
        except Exception:
            f = 0
        if f > bf:
            best, bf = i, f
    return "cuda:%d" % best


def mdev(m):
    try:
        return next(m.parameters()).device
    except Exception:
        return device()


def get_model(name, loader, heavy=True):
    """모델을 올림. 무거운 모델은 한 번에 하나만 (다른 무거운 모델은 내림)."""
    with MLOCK:
        if name in LOADED:
            obj, _, h = LOADED[name]
            LOADED[name] = (obj, time.time(), h)
            return obj
        if heavy:
            for n in [n for n, v in LOADED.items() if v[2]]:
                unload(n)
        make_room(8.0 if heavy else 3.0, keep=name)
        log("load", name)
        t0 = time.time()
        obj = loader()
        log("loaded", name, round(time.time() - t0, 1), "s")
        LOADED[name] = (obj, time.time(), heavy)
        return obj


def dir_bytes(d):
    n = 0
    for dp, _, fs in os.walk(d):
        for f in fs:
            try:
                n += os.path.getsize(os.path.join(dp, f))
            except OSError:
                pass
    return n


def free_gb(dev=0):
    try:
        t = torch_()
        if t.cuda.is_available():
            return t.cuda.mem_get_info(dev)[0] / 2**30
    except Exception:
        pass
    return 99.0


def make_room(need_gb, keep=None):
    """그래픽카드 한 장(16GB)을 여러 기능이 나눠 씀: 비어 있는 메모리가 모자라면 지금 쓰지 않는 모델부터 내림
    (지금 쓰는 중이거나 15초 안에 쓴 모델 — 실시간 통역·지켜보기 — 은 남김)"""
    if FAKE or free_gb() >= need_gb:
        return
    with MLOCK:
        now = time.time()
        for n, v in sorted(LOADED.items(), key=lambda kv: kv[1][1]):
            if free_gb() >= need_gb:
                break
            if n == keep or use_lock(n).locked() or now - v[1] < 15:
                continue
            log("메모리 모자라 내림:", n)
            unload(n)


def live_busy():
    return any(h() for h in BUSY_HOOKS)


def unload(name):
    with MLOCK:
        if name in LOADED:
            del LOADED[name]
            log("unload", name)
            import gc
            gc.collect()
            if _torch is not None and _torch.cuda.is_available():
                _torch.cuda.empty_cache()


BUSY_HOOKS = []  # 지켜보기·통역이 돌고 있으면 스스로 끝나지 않음


def janitor():
    while True:
        time.sleep(30)
        now = time.time()
        with MLOCK:
            for n in [n for n, v in LOADED.items() if now - v[1] > 300 and not use_lock(n).locked()]:
                unload(n)
        busy = any(j["state"] in ("queued", "running") for j in list(JOBS.values())) or any(h() for h in BUSY_HOOKS)
        if not busy and now - LAST_ACTIVE[0] > 1800:
            log("30분 동안 일이 없어 끝냄")
            os._exit(0)


def gpu_info():
    out = {"device": "cpu"}
    try:
        t = torch_()
        out["torch"] = t.__version__
        if t.cuda.is_available():
            p = t.cuda.get_device_properties(0)
            free, total = t.cuda.mem_get_info()
            out.update(device="cuda", gpu=p.name, vram_gb=round(total / 2**30, 1), vram_free_gb=round(free / 2**30, 1), cuda=t.version.cuda)
            if t.cuda.device_count() > 1:
                gl = []
                for i in range(t.cuda.device_count()):
                    f, tt = t.cuda.mem_get_info(i)
                    gl.append("%d: %s %.1f/%.1fGB 비어 있음" % (i, t.cuda.get_device_properties(i).name, f / 2**30, tt / 2**30))
                out["gpus"] = gl
    except Exception as e:
        out["error"] = str(e)[:200]
    return out


def vram_gb():
    try:
        t = torch_()
        if t.cuda.is_available():
            return t.cuda.get_device_properties(0).total_memory / 2**30
    except Exception:
        pass
    return 0


def download(url, dest):
    if os.path.exists(dest):
        return dest
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    tmp = dest + ".part"
    req = urllib.request.Request(url, headers={"User-Agent": "MineMedia"})
    with urllib.request.urlopen(req, timeout=60) as r, open(tmp, "wb") as f:
        shutil.copyfileobj(r, f, 1 << 20)
    os.replace(tmp, dest)
    return dest


# ---------------- 미디어 읽기 (ffmpeg) ----------------

def ffmpeg():
    p = os.environ.get("MINEMEDIA_FFMPEG")
    if p and os.path.exists(p):
        return p
    import imageio_ffmpeg
    return imageio_ffmpeg.get_ffmpeg_exe()


def src_key(src, extra=""):
    s = src
    if os.path.exists(src):
        st = os.stat(src)
        s = "%s|%d|%d" % (os.path.abspath(src), st.st_size, int(st.st_mtime))
    elif "/v/" in src:  # TubeDeck 중계 주소: 영상ID/형식 (주소의 포트·서명은 빼고)
        s = src.split("/v/", 1)[1]
    return hashlib.sha1((s + "|" + extra).encode("utf-8")).hexdigest()[:20]


def media_size(src):
    try:
        p = subprocess.run([ffmpeg(), "-hide_banner", "-i", src], capture_output=True, text=True, timeout=60, creationflags=NOWIN)
        m = re.search(r"Video:.*?(\d{2,5})x(\d{2,5})", p.stderr)
        if m:
            return int(m.group(1)), int(m.group(2))
    except Exception:
        pass
    return 0, 0


def media_duration(src):
    try:
        p = subprocess.run([ffmpeg(), "-hide_banner", "-i", src], capture_output=True, text=True, timeout=60, creationflags=NOWIN)
        m = re.search(r"Duration:\s*(\d+):(\d+):([\d.]+)", p.stderr)
        if m:
            return int(m.group(1)) * 3600 + int(m.group(2)) * 60 + float(m.group(3))
    except Exception:
        pass
    return 0.0


def audio_stream(src, sr, block_sec=60.0, start=0.0, end=None):
    """소리를 sr Hz 모노 float32 로 조금씩 (block_sec 초 단위) 돌려줌"""
    import numpy as np
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error"]
    if start > 0:
        cmd += ["-ss", "%.2f" % start]
    cmd += ["-i", src]
    if end:
        cmd += ["-t", "%.2f" % max(0.1, end - start)]
    cmd += ["-vn", "-ac", "1", "-ar", str(sr), "-f", "f32le", "pipe:1"]
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=NOWIN)
    n = int(sr * block_sec) * 4
    try:
        while True:
            b = p.stdout.read(n)
            if not b:
                break
            yield np.frombuffer(b[: len(b) - len(b) % 4], dtype=np.float32)
    finally:
        p.stdout.close()
        p.wait()
        if p.returncode not in (0, None):
            err = p.stderr.read().decode("utf-8", "ignore")[-300:]
            if err.strip():
                log("ffmpeg audio:", err)


def audio_all(src, sr, start=0.0, end=None):
    import numpy as np
    parts = list(audio_stream(src, sr, 120.0, start, end))
    if not parts:
        raise RuntimeError("소리를 읽지 못했습니다 (소리가 없는 영상이거나 파일을 열 수 없음)")
    return np.concatenate(parts)


def frame_stream(src, fps=1.0, size=512, start=0.0, end=None):
    """영상에서 fps 장씩 size×size(가운데 맞춰 검은 띠) RGB 로 (시각, PIL 그림)"""
    from PIL import Image
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error"]
    if start > 0:
        cmd += ["-ss", "%.2f" % start]
    cmd += ["-i", src]
    if end:
        cmd += ["-t", "%.2f" % max(0.1, end - start)]
    vf = "fps=%g,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2" % (fps, size, size, size, size)
    cmd += ["-an", "-vf", vf, "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, creationflags=NOWIN)
    n = size * size * 3
    i = 0
    try:
        while True:
            b = p.stdout.read(n)
            if len(b) < n:
                break
            yield start + (i + 0.5) / fps, Image.frombuffer("RGB", (size, size), b, "raw", "RGB", 0, 1)
            i += 1
    finally:
        p.stdout.close()
        p.wait()


def fmt_t(t):
    s = int(t + 0.5)
    return "%d:%02d:%02d" % (s // 3600, s // 60 % 60, s % 60) if s >= 3600 else "%d:%02d" % (s // 60, s % 60)


# ---------------- 소리: 받아 적기 ----------------

def load_whisper():
    from transformers import pipeline
    return pipeline("automatic-speech-recognition", model=MODELS["whisper"], dtype=fdtype(), device=device())


def task_transcribe(j, a):
    src, lang = a["src"], a.get("lang") or None
    start, end = float(a.get("start") or 0), a.get("end")
    end = float(end) if end else None
    key = src_key(src, "tr|%s|%s|%s" % (lang, start, end))
    cp = os.path.join(CACHE, "tr_" + key + ".json")
    if os.path.exists(cp):
        return json.load(open(cp, encoding="utf-8"))
    prog(j, 0.02, "소리 받는 중")
    audio = audio_all(src, 16000, start, end)
    dur = len(audio) / 16000
    if FAKE:
        segs = [{"start": start + t, "end": start + t + 5, "text": "(시험) %d초" % t} for t in range(0, int(dur), 5)]
    else:
        prog(j, 0.15, "받아 적기 모델 준비 중 (처음엔 약 3GB 받음)")
        # 실시간 통역과 같은 Whisper 하나를 같이 씀 (그래픽카드 한 장에 두 벌 올리지 않게)
        asr = get_model("whisper@live", load_whisper_live, heavy=False) if "load_whisper_live" in globals() else get_model("whisper", load_whisper)
        prog(j, 0.25, "받아 적는 중 (%s 분량)" % fmt_t(dur))
        gk = {"task": "transcribe"}
        if lang:
            gk["language"] = lang
        with use_lock("whisper@live"):
            out = asr({"raw": audio, "sampling_rate": 16000}, chunk_length_s=30, batch_size=8 if device() == "cuda" else 1,
                      return_timestamps=True, generate_kwargs=gk)
        segs = []
        for c in out.get("chunks") or []:
            ts = c.get("timestamp") or (0, None)
            s0 = float(ts[0] or 0) + start
            s1 = float(ts[1]) + start if ts[1] is not None else s0 + 5
            txt = (c.get("text") or "").strip()
            if txt:
                segs.append({"start": round(s0, 2), "end": round(s1, 2), "text": txt})
        if not segs and out.get("text"):
            segs = [{"start": start, "end": start + dur, "text": out["text"].strip()}]
    res = {"duration": round(dur, 1), "lang": lang or "auto", "model": MODELS["whisper"], "segments": segs}
    json.dump(res, open(cp, "w", encoding="utf-8"), ensure_ascii=False)
    return res


# ---------------- 소리: 소리 찾기 ----------------

def load_ast():
    from transformers import ASTFeatureExtractor, ASTForAudioClassification
    fe = ASTFeatureExtractor.from_pretrained(MODELS["ast"])
    m = ASTForAudioClassification.from_pretrained(MODELS["ast"]).to(device()).eval()
    if device() == "cuda":
        m = m.half()
    return fe, m


def load_clap():
    from transformers import ClapModel, ClapProcessor
    p = ClapProcessor.from_pretrained(MODELS["clap"])
    m = ClapModel.from_pretrained(MODELS["clap"]).to(device()).eval()
    return p, m


def feat(out):
    """transformers 5: get_*_features 가 출력 묶음을 돌려줌 → 벡터만"""
    if hasattr(out, "pooler_output") and out.pooler_output is not None:
        return out.pooler_output
    if hasattr(out, "last_hidden_state") and not hasattr(out, "shape"):
        return out.last_hidden_state[:, 0]
    return out


def ast_timeline(j, src, win=2.0):
    """2초마다 AudioSet 527가지 소리 중 무엇인지 (위에서 5개)"""
    import numpy as np
    key = src_key(src, "ast2")
    cp = os.path.join(CACHE, "ast_" + key + ".json")
    if os.path.exists(cp):
        return json.load(open(cp, encoding="utf-8"))
    dur = media_duration(src) or 1
    rows = []
    if FAKE:
        labels = ["Speech", "Music", "Bird", "Car", "Wind"]
        for i, blk in enumerate(audio_stream(src, 16000, win)):
            r = np.abs(blk).mean() if len(blk) else 0
            rows.append({"t": round(i * win, 1), "top": [[labels[i % 5], 0.9], ["Speech", 0.3]], "rms": float(r)})
    else:
        import torch
        fe, m = get_model("ast", load_ast, heavy=False)
        id2 = m.config.id2label
        batch, times = [], []

        def flush():
            if not batch:
                return
            x = fe(batch, sampling_rate=16000, return_tensors="pt")["input_values"].to(device())
            if device() == "cuda":
                x = x.half()
            with torch.no_grad():
                pr = torch.sigmoid(m(input_values=x).logits.float()).cpu().numpy()
            for t, p in zip(times, pr):
                idx = p.argsort()[::-1][:5]
                rows.append({"t": round(t, 1), "top": [[id2[int(k)], round(float(p[k]), 3)] for k in idx]})
            batch.clear()
            times.clear()

        t = 0.0
        for blk in audio_stream(src, 16000, win):
            if len(blk) < 1600:
                break
            batch.append(blk)
            times.append(t)
            t += win
            if len(batch) >= 32:
                flush()
                prog(j, 0.1 + 0.4 * min(1, t / dur), "소리 분류 중 %s / %s" % (fmt_t(t), fmt_t(dur)))
        flush()
    json.dump(rows, open(cp, "w", encoding="utf-8"))
    return rows


def clap_embeds(j, src, win=4.0, hop=2.0):
    import numpy as np
    key = src_key(src, "clap4")
    cp = os.path.join(CACHE, "clap_" + key + ".npz")
    if os.path.exists(cp):
        z = np.load(cp)
        return z["t"], z["e"]
    dur = media_duration(src) or 1
    if FAKE:
        ts, es = [], []
        for i, blk in enumerate(audio_stream(src, 48000, hop)):
            ts.append(i * hop)
            v = np.zeros(8, dtype=np.float32)
            v[i % 8] = 1
            es.append(v)
        t, e = np.array(ts, dtype=np.float32), np.array(es, dtype=np.float32)
    else:
        import torch
        proc, m = get_model("clap", load_clap)
        ts, es, buf, batch, bt = [], [], np.zeros(0, dtype=np.float32), [], []
        pos = 0.0
        n, h = int(48000 * win), int(48000 * hop)

        def flush():
            if not batch:
                return
            x = proc(audio=batch, sampling_rate=48000, return_tensors="pt")
            x = {k: v.to(device()) for k, v in x.items()}
            with torch.no_grad():
                f = feat(m.get_audio_features(**x)).float()
            f = torch.nn.functional.normalize(f, dim=-1).cpu().numpy()
            es.extend(list(f))
            ts.extend(bt)
            batch.clear()
            bt.clear()

        for blk in audio_stream(src, 48000, 30.0):
            buf = np.concatenate([buf, blk])
            while len(buf) >= n:
                batch.append(buf[:n].copy())
                bt.append(pos)
                buf = buf[h:]
                pos += hop
                if len(batch) >= 16:
                    flush()
                    prog(j, 0.5 + 0.45 * min(1, pos / dur), "말로 찾을 수 있게 소리 정리 중 %s / %s" % (fmt_t(pos), fmt_t(dur)))
        if len(buf) > 48000:
            batch.append(np.pad(buf, (0, max(0, n - len(buf)))))
            bt.append(pos)
        flush()
        t, e = np.array(ts, dtype=np.float32), np.array(es, dtype=np.float32)
    np.savez(cp, t=t, e=e)
    return t, e


def clap_text(texts):
    import numpy as np
    if FAKE:
        out = []
        for s in texts:
            v = np.zeros(8, dtype=np.float32)
            v[len(s) % 8] = 1
            out.append(v)
        return np.array(out)
    import torch
    proc, m = get_model("clap", load_clap)
    x = proc(text=texts, return_tensors="pt", padding=True)
    x = {k: v.to(device()) for k, v in x.items()}
    with torch.no_grad():
        f = feat(m.get_text_features(**x)).float()
    return torch.nn.functional.normalize(f, dim=-1).cpu().numpy()


def merge_hits(times, scores, keep, step, min_len=0.0):
    """점수가 기준 넘는 시각들을 이어진 구간으로"""
    segs = []
    for t, s in zip(times, scores):
        if not keep(s):
            continue
        if segs and t - segs[-1]["end"] <= step * 1.01:
            segs[-1]["end"] = t + step
            segs[-1]["score"] = max(segs[-1]["score"], float(s))
        else:
            segs.append({"start": float(t), "end": float(t + step), "score": float(s)})
    return [s for s in segs if s["end"] - s["start"] >= min_len]


def task_sounds(j, a):
    import numpy as np
    src = a["src"]
    queries = [q for q in (a.get("queries") or []) if q.strip()]
    labels = [l.lower() for l in (a.get("labels") or []) if l.strip()]
    top = int(a.get("top") or 10)
    res = {"duration": round(media_duration(src), 1)}
    prog(j, 0.05, "소리 분류 준비 중")
    rows = ast_timeline(j, src)
    win = 2.0
    # 무슨 소리가 얼마나 나오는지 (전체 요약)
    tally = {}
    for r in rows:
        for name, p in r["top"]:
            if p >= 0.25:
                tally[name] = tally.get(name, 0) + win
    res["overview"] = [{"label": k, "seconds": round(v)} for k, v in sorted(tally.items(), key=lambda x: -x[1])[:15]]
    # 이름으로 고른 소리 (AudioSet 이름, 영어)
    if labels:
        out = {}
        for lab in labels:
            times = [r["t"] for r in rows]
            sc = [max([p for n, p in r["top"] if lab in n.lower()] or [0]) for r in rows]
            segs = merge_hits(times, sc, lambda s: s >= 0.2, win)
            segs.sort(key=lambda s: -s["score"])
            out[lab] = [{"start": fmt_t(s["start"]), "end": fmt_t(s["end"]), "score": round(s["score"], 2)} for s in segs[:top]]
        res["labels"] = out
    # 말로 찾기 (CLAP, 영어 문장)
    if queries:
        t, e = clap_embeds(j, src)
        if len(t):
            tq = clap_text(queries)
            out = {}
            for q, v in zip(queries, tq):
                sim = e @ v
                mu, sd = float(sim.mean()), float(sim.std() or 1e-6)
                z = (sim - mu) / sd
                thr = max(1.8, float(np.sort(z)[::-1][min(len(z) - 1, max(3, len(z) // 50))]))
                segs = merge_hits(t, z, lambda s: s >= thr, 2.0)
                segs.sort(key=lambda s: -s["score"])
                out[q] = [{"start": fmt_t(s["start"]), "end": fmt_t(s["end"]), "z": round(s["score"], 2)} for s in segs[:top]]
            res["queries"] = out
            res["note"] = "z 는 이 영상 안에서 얼마나 두드러지는지 (클수록 확실, 3 이상이면 거의 확실). 장면으로 확인할 것."
    return res


# ---------------- 그림: 장면·사진 찾기 (SigLIP 2) ----------------

def load_siglip():
    from transformers import AutoModel, AutoProcessor
    err = None
    for name in (MODELS["siglip"], "google/siglip2-so400m-patch16-384", "google/siglip2-large-patch16-512"):
        try:
            p = AutoProcessor.from_pretrained(name)
            m = AutoModel.from_pretrained(name, dtype=fdtype()).to(device()).eval()
            if name != MODELS["siglip"]:
                log("siglip 대신", name)
            return p, m
        except Exception as e:
            err = e
            log("siglip 실패", name, e)
    raise err


def img_embed(images):
    import numpy as np
    if FAKE:
        out = []
        for im in images:
            a = np.asarray(im.convert("RGB").resize((4, 2))).astype(np.float32).ravel()[:16]
            out.append(a / (np.linalg.norm(a) + 1e-6))
        return np.array(out, dtype=np.float32)
    import torch
    p, m = get_model("siglip", load_siglip)
    x = p(images=images, return_tensors="pt")
    x = {k: v.to(device()) for k, v in x.items()}
    if "pixel_values" in x:
        x["pixel_values"] = x["pixel_values"].to(fdtype())
    with torch.no_grad():
        f = feat(m.get_image_features(**x)).float()
    return torch.nn.functional.normalize(f, dim=-1).cpu().numpy()


def text_embed(texts):
    import numpy as np
    if FAKE:
        out = []
        for s in texts:
            v = np.random.RandomState(len(s)).rand(16).astype(np.float32)
            out.append(v / np.linalg.norm(v))
        return np.array(out)
    import torch
    p, m = get_model("siglip", load_siglip)
    x = p(text=[s.lower() for s in texts], padding="max_length", max_length=64, truncation=True, return_tensors="pt")
    x = {k: v.to(device()) for k, v in x.items()}
    with torch.no_grad():
        f = feat(m.get_text_features(**x)).float()
    return torch.nn.functional.normalize(f, dim=-1).cpu().numpy()


def ui_font(size):
    from PIL import ImageFont
    import glob
    for p in [os.path.join(os.environ.get("WINDIR", r"C:\Windows"), "Fonts", "malgun.ttf")] + sorted(glob.glob("/usr/share/fonts/opentype/noto/NotoSansCJK*.ttc")):
        try:
            return ImageFont.truetype(p, size)
        except Exception:
            pass
    return ImageFont.load_default()


def contact_sheet(items, out_path, cols=4, tile=320):
    """[(PIL 그림, 글자)] → 한 장 (번호·글자 붙임)"""
    from PIL import Image, ImageDraw
    if not items:
        return None
    rows = (len(items) + cols - 1) // cols
    th = int(tile * 9 / 16)
    W, H = cols * (tile + 6) + 6, rows * (th + 26 + 6) + 6
    sheet = Image.new("RGB", (W, H), (24, 26, 32))
    d = ImageDraw.Draw(sheet)
    FONT = ui_font(16)
    for i, (im, label) in enumerate(items):
        x, y = 6 + (i % cols) * (tile + 6), 6 + (i // cols) * (th + 32)
        im = im.convert("RGB")
        im.thumbnail((tile, th))
        sheet.paste(im, (x + (tile - im.width) // 2, y + (th - im.height) // 2))
        d.text((x + 4, y + th + 4), "%d  %s" % (i + 1, label), fill=(240, 220, 120), font=FONT)
    sheet.save(out_path, quality=85)
    return out_path


def task_scenes(j, a):
    """영상 1초 한 장 색인(처음 한 번) → 말로 찾기"""
    import numpy as np
    from PIL import Image
    src = a["src"]
    queries = [q for q in (a.get("queries") or []) if q.strip()]
    fps = float(a.get("fps") or 1.0)
    top = int(a.get("top") or 8)
    key = src_key(src, "sc|%g" % fps)
    d = os.path.join(CACHE, "sc_" + key)
    cp = os.path.join(d, "index.npz")
    if not os.path.exists(cp):
        os.makedirs(d, exist_ok=True)
        dur = media_duration(src) or 1
        ts, es, batch, bt = [], [], [], []

        def flush():
            if batch:
                es.extend(list(img_embed(batch)))
                ts.extend(bt)
                batch.clear()
                bt.clear()

        prog(j, 0.02, "장면 모델 준비 중 (처음엔 약 4GB 받음)")
        vw, vh = media_size(src)
        crop = None
        if vw and vh:  # 검은 띠 없이 저장할 부분 (그림 색인에는 띠가 있어도 됨)
            s = 512 / max(vw, vh)
            cw, ch = round(vw * s), round(vh * s)
            crop = ((512 - cw) // 2, (512 - ch) // 2, (512 - cw) // 2 + cw, (512 - ch) // 2 + ch)
        for t, im in frame_stream(src, fps, 512):
            th = im.crop(crop) if crop else im.copy()
            th.thumbnail((320, 320))
            th.save(os.path.join(d, "%07d.jpg" % int(t * 10)), quality=80)
            batch.append(im)
            bt.append(t)
            if len(batch) >= 32:
                flush()
                prog(j, 0.05 + 0.85 * min(1, t / dur), "장면 정리 중 %s / %s" % (fmt_t(t), fmt_t(dur)))
        flush()
        if not ts:
            raise RuntimeError("영상 장면을 읽지 못했습니다")
        np.savez(cp, t=np.array(ts, dtype=np.float32), e=np.array(es, dtype=np.float32))
    z = np.load(cp)
    t, e = z["t"], z["e"]
    res = {"frames": int(len(t)), "fps": fps}
    if not queries:
        return res
    qe = text_embed(queries)
    out, sheet = {}, []
    for q, v in zip(queries, qe):
        sim = e @ v
        mu, sd = float(sim.mean()), float(sim.std() or 1e-6)
        order = sim.argsort()[::-1]
        picks = []
        for i in order:
            if all(abs(t[i] - t[k]) >= 4 for k in picks):
                picks.append(int(i))
            if len(picks) >= top:
                break
        hits = []
        for i in picks:
            zz = (float(sim[i]) - mu) / sd
            hits.append({"at": fmt_t(float(t[i])), "sec": round(float(t[i]), 1), "z": round(zz, 2)})
            fp = os.path.join(d, "%07d.jpg" % int(float(t[i]) * 10))
            if os.path.exists(fp) and len(sheet) < 24:
                sheet.append((Image.open(fp), "%s  %s" % (fmt_t(float(t[i])), q[:18])))
        out[q] = hits
    res["queries"] = out
    sp = os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8])
    res["sheet"] = contact_sheet(sheet, sp)
    res["note"] = "z 는 이 영상 안에서 얼마나 두드러지는지 (클수록 확실). 그림(sheet)과 td_frame 으로 확인할 것."
    return res


IMG_EXT = {".jpg", ".jpeg", ".png", ".webp", ".bmp", ".gif", ".tif", ".tiff", ".heic", ".heif", ".jfif"}


def open_image(p):
    from PIL import Image, ImageOps
    if p.lower().endswith((".heic", ".heif")):
        try:
            import pillow_heif
            pillow_heif.register_heif_opener()
        except Exception:
            pass
    im = Image.open(p)
    im = ImageOps.exif_transpose(im)
    return im


def task_photos(j, a):
    """사진 폴더 색인(바뀐 것만 다시) → 말로 찾기"""
    import numpy as np
    folder, deep = a["folder"], bool(a.get("deep", True))
    queries = [q for q in (a.get("queries") or []) if q.strip()]
    top = int(a.get("top") or 12)
    key = hashlib.sha1(("ph|" + os.path.abspath(folder).lower() + "|%s" % deep).encode()).hexdigest()[:20]
    cp = os.path.join(CACHE, "ph_" + key + ".npz")
    old = {}
    if os.path.exists(cp):
        z = np.load(cp, allow_pickle=True)
        for p, m, e in zip(z["p"], z["m"], z["e"]):
            old[str(p)] = (float(m), e)
    files = []
    if deep:
        for r, _, fs in os.walk(folder):
            for f in fs:
                if os.path.splitext(f)[1].lower() in IMG_EXT:
                    files.append(os.path.join(r, f))
    else:
        files = [os.path.join(folder, f) for f in os.listdir(folder) if os.path.splitext(f)[1].lower() in IMG_EXT]
    files = files[:50000]
    ps, ms, es = [], [], []
    todo = []
    for f in files:
        try:
            m = os.path.getmtime(f)
        except OSError:
            continue
        if f in old and abs(old[f][0] - m) < 1:
            ps.append(f)
            ms.append(m)
            es.append(old[f][1])
        else:
            todo.append((f, m))
    prog(j, 0.03, "사진 %d장 중 새로 볼 것 %d장" % (len(files), len(todo)))
    batch, bp = [], []

    def flush():
        if batch:
            em = img_embed(batch)
            for (f, m), e in zip(bp, em):
                ps.append(f)
                ms.append(m)
                es.append(e)
            batch.clear()
            bp.clear()

    for i, (f, m) in enumerate(todo):
        try:
            im = open_image(f).convert("RGB")
            im.thumbnail((768, 768))
            batch.append(im)
            bp.append((f, m))
        except Exception as e:
            log("photo skip", f, e)
        if len(batch) >= 32:
            flush()
            prog(j, 0.05 + 0.85 * (i + 1) / max(1, len(todo)), "사진 정리 중 %d / %d" % (i + 1, len(todo)))
    flush()
    if todo or len(ps) != len(old):
        np.savez(cp, p=np.array(ps, dtype=object), m=np.array(ms), e=np.array(es, dtype=np.float32) if es else np.zeros((0, 1), np.float32))
    res = {"folder": folder, "photos": len(ps), "new": len(todo)}
    if not queries or not ps:
        return res
    E = np.array(es, dtype=np.float32)
    qe = text_embed(queries)
    out, sheet = {}, []
    for q, v in zip(queries, qe):
        sim = E @ v
        mu, sd = float(sim.mean()), float(sim.std() or 1e-6)
        order = sim.argsort()[::-1][:top]
        out[q] = [{"path": ps[i], "z": round((float(sim[i]) - mu) / sd, 2)} for i in order]
        for i in order[:8]:
            if len(sheet) < 24:
                try:
                    sheet.append((open_image(ps[i]), os.path.basename(ps[i])[:22]))
                except Exception:
                    pass
    res["queries"] = out
    res["sheet"] = contact_sheet(sheet, os.path.join(CACHE, "sheet_%s.jpg" % uuid.uuid4().hex[:8]), cols=4, tile=300)
    res["note"] = "z 가 클수록 확실. 그림(sheet)으로 확인할 것."
    return res


# ---------------- 그림: 배경 분리 ----------------

def load_cutout():
    import torch
    from transformers import AutoModelForImageSegmentation
    name, size = MODELS["birefnet"], 2048
    if os.environ.get("HF_TOKEN"):
        try:
            m = AutoModelForImageSegmentation.from_pretrained(MODELS["rmbg"], trust_remote_code=True)
            name, size = MODELS["rmbg"], 1024
        except Exception as e:
            log("RMBG-2.0 을 못 받아 BiRefNet 으로:", e)
            m = None
    else:
        m = None
    if m is None:
        try:
            m = AutoModelForImageSegmentation.from_pretrained(name, trust_remote_code=True)
        except Exception as e:
            log("BiRefNet_HR 실패 → BiRefNet:", e)
            name, size = "ZhengPeng7/BiRefNet", 1024
            m = AutoModelForImageSegmentation.from_pretrained(name, trust_remote_code=True)
    torch.set_float32_matmul_precision("high")
    m = m.to(device()).eval()
    if device() == "cuda":
        m = m.half()
    return m, size, name


def alpha_mask(im):
    """사진 → 전경 가림판 (0~255, 원본 크기)"""
    from PIL import Image
    if FAKE:
        w, h = im.size
        m = Image.new("L", (w, h), 0)
        from PIL import ImageDraw
        ImageDraw.Draw(m).ellipse([w // 4, h // 6, w * 3 // 4, h * 5 // 6], fill=255)
        return m
    import torch
    from torchvision import transforms
    m, size, _ = get_model("cutout", load_cutout)
    tf = transforms.Compose([transforms.Resize((size, size)), transforms.ToTensor(), transforms.Normalize([0.485, 0.456, 0.406], [0.229, 0.224, 0.225])])
    x = tf(im.convert("RGB")).unsqueeze(0).to(device())
    if device() == "cuda":
        x = x.half()
    with torch.no_grad():
        pred = m(x)[-1].sigmoid().float().cpu()[0].squeeze()
    mask = transforms.ToPILImage()(pred)
    return mask.resize(im.size, Image.BILINEAR)


def out_path(src, suffix, ext=None):
    base, e = os.path.splitext(src)
    ext = ext or e
    p = "%s_%s%s" % (base, suffix, ext)
    i = 2
    while os.path.exists(p):
        p = "%s_%s (%d)%s" % (base, suffix, i, ext)
        i += 1
    return p


def save_like(im, path, src):
    ext = os.path.splitext(path)[1].lower()
    if ext in (".jpg", ".jpeg", ".jfif"):
        im.convert("RGB").save(path, quality=95)
    else:
        im.save(path)


def task_cutout(j, a):
    from PIL import Image, ImageFilter
    src, mode = a["path"], a.get("mode") or "transparent"
    prog(j, 0.1, "배경 분리 모델 준비 중 (처음엔 약 1GB 받음)")
    im = open_image(src).convert("RGB")
    mask = alpha_mask(im)
    prog(j, 0.8, "저장 중")
    if mode == "transparent":
        out = im.copy()
        out.putalpha(mask)
        dst = a.get("out") or out_path(src, "배경없음", ".png")
    elif mode == "mask":
        out, dst = mask, a.get("out") or out_path(src, "가림판", ".png")
    else:
        if mode == "blur":
            r = float(a.get("radius") or max(8, min(im.size) / 60))
            bg = im.filter(ImageFilter.GaussianBlur(r))
        elif mode == "color":
            c = a.get("color") or "#ffffff"
            bg = Image.new("RGB", im.size, c)
        elif mode == "replace":
            b = open_image(a["background"]).convert("RGB")
            s = max(im.width / b.width, im.height / b.height)
            b = b.resize((int(b.width * s + 1), int(b.height * s + 1)), Image.LANCZOS)
            l, t = (b.width - im.width) // 2, (b.height - im.height) // 2
            bg = b.crop((l, t, l + im.width, t + im.height))
        else:
            raise ValueError("mode 는 transparent·blur·color·replace·mask")
        out = Image.composite(im, bg, mask)
        dst = a.get("out") or out_path(src, {"blur": "배경흐림", "color": "배경색", "replace": "배경바꿈"}[mode])
    if os.path.exists(dst) and not a.get("overwrite"):
        raise RuntimeError("같은 이름의 파일이 이미 있습니다: " + dst)
    save_like(out, dst, src)
    m = get_model("cutout", load_cutout)[2] if not FAKE else "fake"
    return {"path": dst, "mode": mode, "model": m, "size": "%dx%d" % im.size}


# ---------------- 그림: 지우기 (LaMa) ----------------

def load_lama():
    import torch
    p = download(MODELS["lama"], os.path.join(ROOT, "models", "lama", "big-lama.pt"))
    m = torch.jit.load(p, map_location=device()).eval()
    return m


def region_mask(size, regions, unit):
    from PIL import Image, ImageDraw
    w, h = size
    m = Image.new("L", size, 0)
    d = ImageDraw.Draw(m)
    for r in regions:
        sx = (w / 100.0) if unit == "pct" else 1.0
        sy = (h / 100.0) if unit == "pct" else 1.0
        x, y = float(r.get("x", 0)) * sx, float(r.get("y", 0)) * sy
        rw, rh = float(r.get("w", 0)) * sx, float(r.get("h", 0)) * sy
        box = [x, y, x + rw, y + rh]
        if r.get("shape") == "ellipse":
            d.ellipse(box, fill=255)
        else:
            d.rectangle(box, fill=255)
    return m


def lama_fill(im, mask):
    """mask(흰 곳)를 주변으로 채움. 지울 곳 둘레만 잘라 원본 해상도로 처리하고 붙임."""
    import numpy as np
    from PIL import Image, ImageFilter
    bbox = mask.getbbox()
    if not bbox:
        raise RuntimeError("지울 영역이 비어 있습니다")
    W, H = im.size
    bw, bh = bbox[2] - bbox[0], bbox[3] - bbox[1]
    mg = int(max(64, max(bw, bh) * 0.8))
    box = (max(0, bbox[0] - mg), max(0, bbox[1] - mg), min(W, bbox[2] + mg), min(H, bbox[3] + mg))
    crop, mcrop = im.crop(box).convert("RGB"), mask.crop(box)
    cw, ch = crop.size
    scale = min(1.0, 1536.0 / max(cw, ch))
    sw, sh = max(8, int(cw * scale)), max(8, int(ch * scale))
    pw, ph = (8 - sw % 8) % 8, (8 - sh % 8) % 8
    ci = np.asarray(crop.resize((sw, sh), Image.LANCZOS)).astype(np.float32) / 255.0
    mi = (np.asarray(mcrop.resize((sw, sh), Image.NEAREST)) > 127).astype(np.float32)
    ci = np.pad(ci, ((0, ph), (0, pw), (0, 0)), mode="reflect")
    mi = np.pad(mi, ((0, ph), (0, pw)), mode="constant")
    if FAKE:
        res = ci.copy()
        res[mi > 0] = ci[mi == 0].mean(axis=0) if (mi == 0).any() else 0.5
    else:
        import torch
        m = get_model("lama", load_lama)
        x = torch.from_numpy(ci).permute(2, 0, 1).unsqueeze(0).to(device())
        mk = torch.from_numpy(mi).unsqueeze(0).unsqueeze(0).to(device())
        with torch.no_grad():
            r = m(x, mk)
        res = r[0].permute(1, 2, 0).float().cpu().numpy()
        if res.max() > 1.5:
            res = res / 255.0
    res = np.clip(res[:sh, :sw] * 255, 0, 255).astype(np.uint8)
    filled = Image.fromarray(res).resize((cw, ch), Image.LANCZOS)
    soft = mcrop.filter(ImageFilter.GaussianBlur(max(1.5, 2 / max(scale, 0.25))))
    out = im.copy().convert("RGB")
    out.paste(Image.composite(filled, crop, soft), box[:2])
    return out


def task_erase(j, a):
    from PIL import ImageFilter
    src = a["path"]
    im = open_image(src)
    mask = region_mask(im.size, a.get("regions") or [], a.get("unit") or "px")
    grow = int(a.get("grow") or max(3, min(im.size) // 300))
    mask = mask.filter(ImageFilter.MaxFilter(grow * 2 + 1))
    prog(j, 0.2, "지우기 모델 준비 중 (처음엔 약 200MB 받음)")
    out = lama_fill(im, mask)
    dst = a.get("out") or out_path(src, "지움")
    if os.path.exists(dst) and not a.get("overwrite"):
        raise RuntimeError("같은 이름의 파일이 이미 있습니다: " + dst)
    save_like(out, dst, src)
    return {"path": dst, "regions": len(a.get("regions") or []), "size": "%dx%d" % im.size}


# ---------------- 그림: 얼굴 (SCRFD) ----------------

def load_scrfd():
    import onnxruntime as ort
    d = os.path.join(ROOT, "models", "scrfd")
    onnx = os.path.join(d, "det_10g.onnx")
    if not os.path.exists(onnx):
        z = download(MODELS["scrfd"], os.path.join(d, "buffalo_l.zip"))
        with zipfile.ZipFile(z) as zf:
            for n in zf.namelist():
                if n.endswith("det_10g.onnx"):
                    with zf.open(n) as f, open(onnx, "wb") as o:
                        shutil.copyfileobj(f, o)
    prov = ["CPUExecutionProvider"]
    return ort.InferenceSession(onnx, providers=prov)


def detect_faces(im, thresh=0.5, kps=False):
    """SCRFD 10G: [(x1,y1,x2,y2,점수)] 원본 좌표. kps=True 면 (x1,y1,x2,y2,점수,[[x,y]×5]) — 눈·코·입꼬리"""
    import numpy as np
    if FAKE:
        w, h = im.size
        if kps:
            return [(w * 0.4, h * 0.2, w * 0.6, h * 0.45, 0.99, [[w * .45, h * .28], [w * .55, h * .28], [w * .5, h * .33], [w * .46, h * .39], [w * .54, h * .39]])]
        return [(w * 0.4, h * 0.2, w * 0.6, h * 0.45, 0.99)]
    sess = get_model("scrfd", load_scrfd, heavy=False)
    W, H = im.size
    S = 640
    s = S / max(W, H)
    nw, nh = int(W * s), int(H * s)
    canvas = np.zeros((S, S, 3), dtype=np.uint8)
    canvas[:nh, :nw] = np.asarray(im.convert("RGB").resize((nw, nh)))
    blob = ((canvas.astype(np.float32) - 127.5) / 128.0).transpose(2, 0, 1)[None]
    with use_lock("scrfd"):
        outs = sess.run(None, {sess.get_inputs()[0].name: blob})
    fmc = 3
    boxes, scores, pts = [], [], []
    for idx, stride in enumerate([8, 16, 32]):
        sc = outs[idx].reshape(-1)
        bb = outs[idx + fmc].reshape(-1, 4) * stride
        fh, fw = S // stride, S // stride
        cy, cx = np.mgrid[:fh, :fw]
        centers = np.stack([cx, cy], -1).reshape(-1, 2).astype(np.float32) * stride
        centers = np.repeat(centers, 2, axis=0)  # 자리마다 기준 상자 2개
        keep = sc >= thresh
        c, b = centers[keep], bb[keep]
        x1, y1, x2, y2 = c[:, 0] - b[:, 0], c[:, 1] - b[:, 1], c[:, 0] + b[:, 2], c[:, 1] + b[:, 3]
        boxes.append(np.stack([x1, y1, x2, y2], -1))
        scores.append(sc[keep])
        if len(outs) >= 9:
            kk = outs[idx + 2 * fmc].reshape(-1, 10)[keep] * stride
            pts.append((np.repeat(c, 5, axis=0).reshape(-1, 10) + kk).reshape(-1, 5, 2))
        else:
            pts.append(np.zeros((int(keep.sum()), 5, 2), dtype=np.float32))
    if not boxes:
        return []
    B, Sc, P = np.concatenate(boxes), np.concatenate(scores), np.concatenate(pts)
    order = Sc.argsort()[::-1]
    keep = []
    while len(order):
        i = order[0]
        keep.append(i)
        if len(order) == 1:
            break
        xx1 = np.maximum(B[i, 0], B[order[1:], 0])
        yy1 = np.maximum(B[i, 1], B[order[1:], 1])
        xx2 = np.minimum(B[i, 2], B[order[1:], 2])
        yy2 = np.minimum(B[i, 3], B[order[1:], 3])
        inter = np.clip(xx2 - xx1, 0, None) * np.clip(yy2 - yy1, 0, None)
        area = (B[:, 2] - B[:, 0]) * (B[:, 3] - B[:, 1])
        iou = inter / (area[i] + area[order[1:]] - inter + 1e-6)
        order = order[1:][iou < 0.4]
    if kps:
        return [(float(B[i, 0] / s), float(B[i, 1] / s), float(B[i, 2] / s), float(B[i, 3] / s), float(Sc[i]), (P[i] / s).tolist()) for i in keep]
    return [(float(B[i, 0] / s), float(B[i, 1] / s), float(B[i, 2] / s), float(B[i, 3] / s), float(Sc[i])) for i in keep]


def task_faces(j, a):
    from PIL import Image, ImageFilter, ImageDraw
    src, action = a["path"], a.get("action") or "list"
    im = open_image(src).convert("RGB")
    faces = detect_faces(im, float(a.get("threshold") or 0.5))
    W, H = im.size
    res = {"faces": [{"x": round(f[0]), "y": round(f[1]), "w": round(f[2] - f[0]), "h": round(f[3] - f[1]), "score": round(f[4], 2)} for f in faces], "size": "%dx%d" % (W, H)}
    skip = set(int(i) for i in (a.get("skip") or []))
    if action in ("mosaic", "blur") and faces:
        out = im.copy()
        for k, (x1, y1, x2, y2, _) in enumerate(faces):
            if k + 1 in skip:
                continue
            pad = 0.15 * (x2 - x1)
            box = (int(max(0, x1 - pad)), int(max(0, y1 - pad)), int(min(W, x2 + pad)), int(min(H, y2 + pad)))
            reg = out.crop(box)
            if action == "mosaic":
                bs = max(6, (box[2] - box[0]) // 8)
                small = reg.resize((max(1, reg.width // bs), max(1, reg.height // bs)), Image.BILINEAR)
                reg = small.resize(reg.size, Image.NEAREST)
            else:
                reg = reg.filter(ImageFilter.GaussianBlur(max(6, (box[2] - box[0]) / 6)))
            m = Image.new("L", reg.size, 0)
            ImageDraw.Draw(m).ellipse([0, 0, reg.width - 1, reg.height - 1], fill=255)
            out.paste(reg, box[:2], m)
        dst = a.get("out") or out_path(src, "얼굴가림")
        if os.path.exists(dst) and not a.get("overwrite"):
            raise RuntimeError("같은 이름의 파일이 이미 있습니다: " + dst)
        save_like(out, dst, src)
        res["path"] = dst
    return res


# ---------------- 그림: 말로 고치기 (Qwen-Image-Edit) ----------------

def qwen_gguf_path():
    """그래픽카드 메모리에 들어가는 가장 큰 GGUF (그리는 부분, 20B 를 줄인 판)"""
    from huggingface_hub import HfApi, hf_hub_download
    info = HfApi().model_info(MODELS["qwenedit_gguf"], files_metadata=True)
    files = [(f.rfilename, f.size or 0) for f in info.siblings if f.rfilename.endswith(".gguf")]
    budget = (vram_gb() - 3.2) * 2**30
    fit = sorted([f for f in files if 0 < f[1] <= budget], key=lambda f: -f[1])
    pick = (fit[0] if fit else sorted(files, key=lambda f: f[1] or 1e18)[0])[0]
    log("qwen edit gguf", pick, "budget GB", round(budget / 2**30, 1))
    return hf_hub_download(MODELS["qwenedit_gguf"], pick)


def qwen_text_embeds(prompt, negative, image):
    """1단계: 글 읽는 부분(Qwen2.5-VL 7B)으로 지시문을 숫자로. 4비트로 줄여 그래픽카드에 (안 되면 CPU), 끝나면 내림."""
    import torch
    from diffusers import QwenImageEditPlusPipeline
    from diffusers.pipelines.qwenimage.pipeline_qwenimage_edit_plus import CONDITION_IMAGE_SIZE, calculate_dimensions
    from transformers import Qwen2_5_VLForConditionalGeneration
    for n in [n for n, v in LOADED.items() if v[2]]:
        unload(n)
    dev = device()
    te = None
    if dev == "cuda":
        try:
            from transformers import BitsAndBytesConfig
            te = Qwen2_5_VLForConditionalGeneration.from_pretrained(MODELS["qwenedit"], subfolder="text_encoder", dtype=torch.bfloat16, device_map={"": 0},
                                                                   quantization_config=BitsAndBytesConfig(load_in_4bit=True, bnb_4bit_compute_dtype=torch.bfloat16, bnb_4bit_quant_type="nf4"))
        except Exception as e:
            log("text encoder 4bit 실패 → CPU:", e)
            dev = "cpu"
    if te is None:
        te = Qwen2_5_VLForConditionalGeneration.from_pretrained(MODELS["qwenedit"], subfolder="text_encoder", dtype=torch.bfloat16)
    pipe = QwenImageEditPlusPipeline.from_pretrained(MODELS["qwenedit"], transformer=None, vae=None, text_encoder=te, dtype=torch.bfloat16)
    w, h = image.size
    cw, ch = calculate_dimensions(CONDITION_IMAGE_SIZE, w / h)
    cond = [pipe.image_processor.resize(image, ch, cw)]
    with torch.no_grad():
        pe, pm = pipe.encode_prompt(prompt=[prompt], image=cond, device=dev)
        ne, nm = pipe.encode_prompt(prompt=[negative], image=cond, device=dev)
    # diffusers 0.43+: 글자가 모두 유효하면 mask 를 None 으로 돌려줌 → 그대로 None 으로 넘김
    out = tuple(x.to("cpu") if x is not None else None for x in (pe, pm, ne, nm))
    del pipe, te
    import gc
    gc.collect()
    if torch.cuda.is_available():
        torch.cuda.empty_cache()
    return out


def load_qwen_draw():
    """2단계: 그리는 부분(GGUF) + VAE 만 그래픽카드에"""
    import torch
    from diffusers import QwenImageEditPlusPipeline, QwenImageTransformer2DModel, GGUFQuantizationConfig
    tr = QwenImageTransformer2DModel.from_single_file(qwen_gguf_path(), quantization_config=GGUFQuantizationConfig(compute_dtype=torch.bfloat16),
                                                      config=MODELS["qwenedit"], subfolder="transformer", dtype=torch.bfloat16)
    pipe = QwenImageEditPlusPipeline.from_pretrained(MODELS["qwenedit"], transformer=tr, text_encoder=None, dtype=torch.bfloat16)
    return pipe.to(device())


def load_qwenedit():  # 미리 받기용: 두 부분 모두 받아 둠
    from huggingface_hub import snapshot_download
    snapshot_download(MODELS["qwenedit"], allow_patterns=["*.json", "*.txt", "text_encoder/*", "vae/*", "tokenizer/*", "processor/*", "scheduler/*"])
    qwen_gguf_path()
    return True


def task_genedit(j, a):
    from PIL import Image
    src, prompt = a["path"], a["prompt"]
    im = open_image(src).convert("RGB")
    W, H = im.size
    if FAKE:
        out = im.resize((max(64, W // 2), max(64, H // 2))).transpose(Image.FLIP_LEFT_RIGHT)
    else:
        import torch
        steps = int(a.get("steps") or 30)
        prog(j, 0.03, "생성 편집 모델 준비 중 (처음엔 약 30GB 받음, 오래 걸림)")
        if live_busy():
            make_room(30.0)  # 쓰지 않는 모델은 다 내림
            if free_gb() < 12:
                raise RuntimeError("실시간 통역·지켜보기가 그래픽카드 메모리를 쓰고 있어 생성 편집을 할 수 없습니다 (약 13GB 필요, 지금 %.1fGB 비어 있음). 끄고 다시 해 주세요" % free_gb())
        with MLOCK:
            unload("qwen_draw")
            prog(j, 0.06, "지시문 읽는 중")
            pe, pm, ne, nm = qwen_text_embeds(prompt, a.get("negative") or " ", im)
        prog(j, 0.15, "그리는 모델 올리는 중")
        pipe = get_model("qwen_draw", load_qwen_draw)
        dev = device()
        g = torch.Generator(device="cpu").manual_seed(int(a.get("seed") or 0) or int(time.time()) % 100000)

        def cb(p, i, t, kw):
            prog(j, 0.2 + 0.78 * (i + 1) / steps, "그리는 중 %d / %d" % (i + 1, steps))
            return kw

        def on(x):
            return x.to(dev) if x is not None else None

        r = pipe(image=[im], prompt_embeds=on(pe), prompt_embeds_mask=on(pm), negative_prompt_embeds=on(ne), negative_prompt_embeds_mask=on(nm),
                 num_inference_steps=steps, true_cfg_scale=float(a.get("cfg") or 4.0), generator=g, callback_on_step_end=cb)
        out = r.images[0]
    if a.get("keep_size", True) and out.size != (W, H):
        out = out.resize((W, H), Image.LANCZOS)
    dst = a.get("out") or out_path(src, "AI편집")
    if os.path.exists(dst) and not a.get("overwrite"):
        raise RuntimeError("같은 이름의 파일이 이미 있습니다: " + dst)
    save_like(out, dst, src)
    return {"path": dst, "prompt": prompt, "size": "%dx%d" % out.size}


def task_warmup(j, a):
    """모델 미리 받기 (names: whisper·ast·clap·siglip·cutout·lama·scrfd·qwenedit). 하나가 실패해도 나머지는 계속."""
    names = a.get("names") or []
    loaders = {"whisper": load_whisper, "ast": load_ast, "clap": load_clap, "siglip": load_siglip, "cutout": load_cutout,
               "lama": load_lama, "scrfd": load_scrfd, "qwenedit": load_qwenedit}
    loaders.update(WARM_EXTRA)
    done, errors = [], {}
    mdir = os.path.join(ROOT, "models")
    base_b = [dir_bytes(mdir)]
    cur = {"n": "", "i": 0}
    stop = threading.Event()
    KO = {"whisper": "받아 적기", "ast": "소리 분류", "clap": "말로 소리 찾기", "siglip": "장면·사진 찾기", "cutout": "배경 분리", "lama": "지우기",
          "scrfd": "얼굴 찾기", "arcface": "얼굴 알아보기", "esrgan": "사진 키우기", "dino": "물건 찾기", "tts": "음성 합성", "llm": "번역·글자 읽기",
          "qwenedit": "생성 편집 (가장 큼)"}

    def sizer():  # 받은 양을 함께 보여 줌 (트레이 진행 창)
        while not stop.wait(5):
            got = (dir_bytes(mdir) - base_b[0]) / 2**30
            if cur["n"]:
                j["msg"] = "받는 중: %s (%d/%d) · 이번에 받은 양 %.1fGB" % (KO.get(cur["n"], cur["n"]), cur["i"] + 1, len(names), max(0.0, got))
    threading.Thread(target=sizer, daemon=True).start()
    for i, n in enumerate(names):
        cur["n"], cur["i"] = n, i
        prog(j, i / max(1, len(names)), "받는 중: %s (%d/%d)" % (KO.get(n, n), i + 1, len(names)))
        if FAKE:
            done.append(n)
            continue
        try:
            if n in WARM_EXTRA:
                WARM_EXTRA[n]()  # 받기만 (올리지 않음)
            else:
                get_model(n, loaders[n], heavy=n not in ("ast", "scrfd"))
                unload(n)
            done.append(n)
        except Exception as e:
            errors[n] = friendly(e)
            log("warmup", n, "실패", repr(e))
    stop.set()
    if a.get("marker"):
        try:
            old = json.load(open(os.path.join(ROOT, "prefetch-done.json"), encoding="utf-8")).get("done") or []
        except Exception:
            old = []
        done = sorted(set(done) | set(old))
        json.dump({"done": done, "errors": errors, "at": time.time()}, open(os.path.join(ROOT, "prefetch-done.json"), "w", encoding="utf-8"), ensure_ascii=False)
    return {"ready": done, "errors": errors}


WARM_EXTRA = {}  # 덧붙는 코드의 모델 받기 (이름 → 받는 함수)
TASKS = {"transcribe": task_transcribe, "sounds": task_sounds, "scenes": task_scenes, "photos": task_photos, "cutout": task_cutout,
         "erase": task_erase, "faces": task_faces, "genedit": task_genedit, "warmup": task_warmup}


# ---------------- HTTP ----------------

GET_ROUTES = {}   # 경로 → fn(q) → (코드, 결과)  ·  덧붙는 코드(live·edit)가 채움
POST_ROUTES = {}  # 경로 → fn(q, body) → (코드, 결과)
RAW_ROUTES = {}   # 경로 → fn(handler, q, raw 본문 bytes) (직접 답함)


class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send_bytes(self, code, data, ctype):
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(data)

    def send(self, code, obj):
        b = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        path, q = self.parse()
        if path in RAW_ROUTES:
            return RAW_ROUTES[path](self, q, b"")
        if path in GET_ROUTES:
            try:
                code, obj = GET_ROUTES[path](q)
            except Exception as e:
                log("GET", path, repr(e), traceback.format_exc())
                code, obj = 500, {"error": friendly(e)}
            return self.send(code, obj)
        if path == "/status":
            with MLOCK:
                loaded = list(LOADED)
            jobs = [{k: v for k, v in jj.items() if k not in ("args", "result", "procs", "peek")} for jj in list(JOBS.values())[-10:]]
            return self.send(200, {"version": VERSION, "fake": FAKE, "gpu": gpu_info() if not FAKE else {"device": "fake"}, "loaded": loaded, "jobs": jobs, "root": ROOT,
                                   "recording": globals()["rec_list"]() if "rec_list" in globals() else [],
                                   "watching": globals()["watch_brief"]() if "watch_brief" in globals() else []})
        if path == "/experience":
            code, obj = experience_list(q)
            return self.send(code, obj)
        if path == "/job/peek":
            code, obj = job_peek(q)
            return self.send(code, obj)
        if path == "/job/wait":
            code, obj = job_wait(q)
            return self.send(code, obj)
        if path == "/job":
            jj = JOBS.get(q.get("id", ""))
            if not jj:
                return self.send(404, {"error": "그런 일감이 없습니다 (AI 도우미가 다시 켜졌을 수 있음)"})
            return self.send(200, {k: v for k, v in jj.items() if k not in ("args", "procs", "peek")})
        self.send(404, {"error": "not found"})

    def parse(self):
        from urllib.parse import unquote_plus
        path, _, qs = self.path.partition("?")
        q = {}
        for x in qs.split("&"):
            if "=" in x:
                k, v = x.split("=", 1)
                q[unquote_plus(k)] = unquote_plus(v)
        return path, q

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(n) if n else b""
        path, q = self.parse()
        if path in RAW_ROUTES:
            return RAW_ROUTES[path](self, q, raw)
        body = json.loads(raw or b"{}") if raw and raw[:1] in (b"{", b"[") else {}
        if path in POST_ROUTES:
            try:
                code, obj = POST_ROUTES[path](q, body)
            except Exception as e:
                log("POST", path, repr(e), traceback.format_exc())
                code, obj = 500, {"error": friendly(e)}
            return self.send(code, obj)
        if self.path == "/job":
            kind = body.get("kind")
            if kind not in TASKS:
                return self.send(400, {"error": "모르는 일: %s" % kind})
            jj = new_job(kind, body.get("args") or {})
            return self.send(200, {"id": jj["id"]})
        if self.path == "/experience/note":
            code, obj = experience_note({}, body)
            return self.send(code, obj)
        if self.path == "/job/tune":
            code, obj = job_tune({}, body)
            return self.send(code, obj)
        if self.path == "/job/cancel":
            return self.send(200, {"cancelled": cancel_jobs(body.get("id") or "all")})
        if self.path == "/quit":
            self.send(200, {"ok": True})
            threading.Thread(target=lambda: (time.sleep(0.3), os._exit(0)), daemon=True).start()
            return
        self.send(404, {"error": "not found"})


for _part in PARTS:  # 덧붙는 코드: 이 파일의 이름 공간에서 (TASKS·ROUTES 에 더함)
    _pp = os.path.join(HERE, _part)
    if os.path.exists(_pp):
        exec(compile(open(_pp, encoding="utf-8").read(), _pp, "exec"), globals())


def main():
    log("MineMedia AI 도우미 시작", VERSION, "fake" if FAKE else "", sys.version.split()[0], "port", PORT)
    threading.Thread(target=worker, args=("gpu",), daemon=True).start()
    threading.Thread(target=worker, args=("light",), daemon=True).start()
    threading.Thread(target=janitor, daemon=True).start()
    srv = ThreadingHTTPServer(("127.0.0.1", PORT), H)
    srv.serve_forever()


if __name__ == "__main__":
    main()
