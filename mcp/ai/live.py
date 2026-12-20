# MineMedia AI 도우미 — 실시간 일 (server.py 이름 공간에서 실행됨: log·get_model·use_lock·pick_dev·ffmpeg·FAKE 등을 그대로 씀)
#
#   지켜보기(watch): 생방송(또는 영상)을 계속 보고 들으면서 조건이 맞으면 화면을 저장하고 Windows 알림
#       얼굴(SCRFD+ArcFace) · 장면/상태(SigLIP 2) · 물건과 개수(Grounding DINO) · 화면 글자(Qwen-VL 읽기)
#       · 예/아니오 질문(Qwen-VL) · 소리(AST 이름 / CLAP 말) · 말(Whisper 받아 적기 + 낱말)
#   통역(live): TubeDeck 창이 보내는 소리(생방송) 또는 영상 주소(미리 앞서 읽기)를 받아 적고 번역해 자막으로,
#       원하면 한국어 음성(XTTS v2)으로 읽어 줌
#   음성 합성(tts): 해설·나레이션 (edit.py 에서도 씀)

import collections, queue, math

MODELS.update({
    "xtts": "coqui/XTTS-v2",
    "dino": "IDEA-Research/grounding-dino-base",
})
LLM_CHOICES = [x for x in [(os.environ.get("MINEMEDIA_LLM"), True)] if x[0]] + [
    ("Qwen/Qwen3-VL-8B-Instruct", True),   # 4비트 (약 6.5GB): 번역·화면 글자 읽기·예/아니오
    ("Qwen/Qwen2.5-VL-7B-Instruct", True),
    ("Qwen/Qwen3-VL-4B-Instruct", False),  # 4비트가 안 되는 그래픽카드면 작은 판을 그대로
]
TTS_DIR = os.path.join(CACHE, "tts")
VOICES = os.path.join(ROOT, "voices")
os.makedirs(TTS_DIR, exist_ok=True)
os.makedirs(VOICES, exist_ok=True)
LANG_NAMES = {"ko": "Korean (한국어)", "en": "English", "ja": "Japanese (日本語)", "zh": "Simplified Chinese (简体中文)", "es": "Spanish",
              "fr": "French", "de": "German", "vi": "Vietnamese", "th": "Thai", "id": "Indonesian", "ru": "Russian", "pt": "Portuguese",
              "it": "Italian", "ar": "Arabic", "hi": "Hindi", "tr": "Turkish", "nl": "Dutch", "pl": "Polish"}
XTTS_LANGS = {"en", "es", "fr", "de", "it", "pt", "pl", "tr", "ru", "nl", "cs", "ar", "zh-cn", "ja", "hu", "ko", "hi"}


def fit_img(im, side=1280):
    w, h = im.size
    s = min(1.0, side / max(w, h))
    return im.convert("RGB") if s >= 1 else im.convert("RGB").resize((max(1, int(w * s)), max(1, int(h * s))))


def script_of(t):
    """글자로 언어 짐작 (받아 적은 말이 이미 번역할 언어면 번역 안 함)"""
    n = len(re.findall(r"\w", t)) or 1
    if len(re.findall(r"[가-힣]", t)) / n > 0.4:
        return "ko"
    if len(re.findall(r"[\u3040-\u30ff]", t)) / n > 0.2:
        return "ja"
    if len(re.findall(r"[\u4e00-\u9fff]", t)) / n > 0.4:
        return "zh"
    if len(re.findall(r"[a-zA-Z]", t)) / n > 0.6:
        return "latin"
    return ""


# ---------------- 받아 적기 (실시간용; 받아 적기 일감도 같은 것을 씀) ----------------

HALLU = ["thank you for watching", "thanks for watching", "please subscribe", "시청해 주셔서 감사합니다", "시청해주셔서 감사합니다",
         "구독과 좋아요", "자막 제공", "자막 by", "amara.org", "ご視聴ありがとうございました", "字幕", "請不吝點贊", "MBC 뉴스 "]


def clean_asr(t):
    t = (t or "").strip()
    if not t or re.fullmatch(r"[\W_]+", t):
        return ""
    low = t.lower()
    if len(t) < 60 and any(h.lower() in low for h in HALLU):
        return ""
    w = t.split()
    if len(w) >= 6 and len(set(w)) <= len(w) * 0.25:
        return ""
    if len(t) >= 20 and len(set(t)) <= 4:
        return ""
    return t


def load_whisper_live():
    import torch
    from transformers import pipeline
    dev = pick_dev()
    return pipeline("automatic-speech-recognition", model=MODELS["whisper"], dtype=torch.float16 if dev.startswith("cuda") else torch.float32, device=dev)


def asr_live(audio16, lang=None):
    import numpy as np
    if len(audio16) < 8000 or float(np.sqrt(np.mean(audio16 ** 2))) < 0.003:
        return ""
    if FAKE:
        return "(시험) %.1f초 동안 말함" % (len(audio16) / 16000)
    asr = get_model("whisper@live", load_whisper_live, heavy=False)
    gk = {"task": "transcribe"}
    if lang:
        gk["language"] = lang
    with use_lock("whisper@live"):
        out = asr({"raw": audio16.astype(np.float32), "sampling_rate": 16000}, generate_kwargs=gk)
    return clean_asr(out.get("text"))


# ---------------- 언어 모델 (번역·글자 읽기·예/아니오) ----------------

def load_llm():
    import torch, gc
    from transformers import AutoProcessor, AutoModelForImageTextToText
    dev = pick_dev()
    cuda = dev.startswith("cuda")
    err = None
    for name, quant in LLM_CHOICES:
        if quant and not cuda:
            continue
        m = None
        try:
            kw = {"dtype": torch.bfloat16 if cuda else torch.float32}
            if quant:
                from transformers import BitsAndBytesConfig
                kw["quantization_config"] = BitsAndBytesConfig(load_in_4bit=True, bnb_4bit_compute_dtype=torch.bfloat16, bnb_4bit_quant_type="nf4",
                                                               bnb_4bit_use_double_quant=True)
                kw["device_map"] = {"": int(dev.split(":")[1])}
                m = AutoModelForImageTextToText.from_pretrained(name, **kw).eval()
            else:
                m = AutoModelForImageTextToText.from_pretrained(name, **kw).to(dev).eval()
            L = {"name": name, "m": m, "p": AutoProcessor.from_pretrained(name), "dev": dev, "quant": quant}
            test = llm_gen(L, "Translate into Korean. Output only the translation:\nGood morning, everyone.", max_new=24)
            if not re.search("[가-힣]", test):
                raise RuntimeError("번역 시험 실패: " + test[:80])
            log("llm", name, "4bit" if quant else "full", dev, "시험:", test[:40])
            for other, _ in LLM_CHOICES:  # 쓰지 않는 예비 모델을 받다 만 것이 있으면 지움 (이 도우미가 받은 캐시)
                d = os.path.join(os.environ.get("HF_HOME", os.path.join(ROOT, "models")), "hub", "models--" + other.replace("/", "--"))
                if other != name and os.path.isdir(d):
                    log("안 쓰는 예비 모델 캐시 지움:", d)
                    shutil.rmtree(d, ignore_errors=True)
            return L
        except Exception as e:
            err = e
            log("llm 실패", name, quant, repr(e)[:300], traceback.format_exc()[-2500:])
            del m
            gc.collect()
            if cuda:
                torch.cuda.empty_cache()
            # 메모리·4비트 문제일 때만 다음 후보로 (다른 문제면 다음 후보를 또 받아 봐야 같은 실패: 큰 모델을 헛받지 않게)
            msg = repr(e).lower()
            if not any(k in msg for k in ("out of memory", "bitsandbytes", "cuda error", "4bit", "quantiz", "번역 시험 실패")):
                break
    raise err or RuntimeError("언어 모델을 올리지 못했습니다")


def llm_gen(L, prompt, images=None, system=None, max_new=256, yesno=False):
    import torch
    m, p = L["m"], L["p"]
    content = [{"type": "image"} for _ in (images or [])] + [{"type": "text", "text": prompt}]
    msgs = ([{"role": "system", "content": [{"type": "text", "text": system}]}] if system else []) + [{"role": "user", "content": content}]
    text = p.apply_chat_template(msgs, tokenize=False, add_generation_prompt=True)
    if images:
        x = p(text=[text], images=[fit_img(im) for im in images], return_tensors="pt")
    else:
        x = p(text=[text], return_tensors="pt")
    x = {k: (v.to(L["dev"]) if hasattr(v, "to") else v) for k, v in x.items()}
    with torch.no_grad():
        if yesno:
            lg = m(**x).logits[0, -1].float()
            tok = p.tokenizer

            def ids(ws):
                out = set()
                for w in ws:
                    e = tok.encode(w, add_special_tokens=False)
                    if e:
                        out.add(e[0])
                return list(out)
            y = torch.logsumexp(lg[ids(["yes", "Yes", " yes", " Yes", "YES"])], 0)
            n = torch.logsumexp(lg[ids(["no", "No", " no", " No", "NO"])], 0)
            return float(torch.sigmoid(y - n))
        g = m.generate(**x, max_new_tokens=max_new, do_sample=False, repetition_penalty=1.05)
    out = p.batch_decode(g[:, x["input_ids"].shape[1]:], skip_special_tokens=True)[0]
    return re.sub(r"(?s)<think>.*?</think>", "", out).strip()


def llm():
    return get_model("llm", load_llm, heavy=False)


def translate(text, to="ko", context=None):
    if FAKE:
        return "[%s] %s" % (to, text)
    L = llm()
    lang = LANG_NAMES.get(to, to)
    system = ("You are a professional simultaneous interpreter for live broadcasts and videos. Translate the latest utterance into natural, "
              "spoken %s. Keep names, numbers, tickers and units exact. The text comes from speech recognition and may have small errors "
              "or be cut mid-sentence: translate the intended meaning, never add or explain anything. Output only the translation." % lang)
    prompt = ""
    if context:
        prompt += "Earlier lines (context only, do not translate):\n" + "\n".join(context[-4:]) + "\n\n"
    prompt += "Latest utterance:\n" + text
    with use_lock("llm"):
        out = llm_gen(L, prompt, system=system, max_new=min(500, 48 + len(text) * 2))
    return out.strip().strip('"“”').strip()


def ocr(im):
    if FAKE:
        return "시험 글자 TEST"
    L = llm()
    with use_lock("llm"):
        return llm_gen(L, "Read all the text visible in this image, line by line, in its original language. Output only the text. If there is no text, output nothing.",
                       images=[im], max_new=400)


def ask_yes(im, question):
    if FAKE:
        return 0.8
    L = llm()
    with use_lock("llm"):
        return llm_gen(L, "Look at the image and answer the question with only yes or no.\nQuestion: " + question, images=[im], yesno=True)


def describe(im, question=None):
    L = llm()
    with use_lock("llm"):
        return llm_gen(L, question or "Describe what is happening in this image in 2-3 sentences.", images=[im], max_new=300)


# ---------------- 음성 합성 (XTTS v2: 한국어 포함 17개 언어, 짧은 녹음으로 목소리 흉내) ----------------

_XP = [False]


def patch_xtts():
    """transformers 5.2x 에서 생성 중 캐시가 'cache' 로 넘어옴 → 예전 이름으로 / 녹음 읽기는 soundfile (torchcodec 없이)"""
    if _XP[0]:
        return
    from TTS.tts.layers.xtts import gpt_inference as gi
    f = gi.GPT2InferenceModel.forward

    def fwd(self, *a, **kw):
        c = kw.pop("cache", None)
        if kw.get("past_key_values") is None and c is not None:
            kw["past_key_values"] = c
        return f(self, *a, **kw)
    gi.GPT2InferenceModel.forward = fwd
    import TTS.tts.models.xtts as xm

    def load_audio(path, sr):
        import soundfile as sf, torch
        import torchaudio.functional as AF
        a, lsr = sf.read(str(path), dtype="float32", always_2d=True)
        t = torch.from_numpy(a.T.copy()).mean(0, keepdim=True)
        if lsr != sr:
            t = AF.resample(t, lsr, sr)
        return t.clamp(-1, 1)
    xm.load_audio = load_audio
    _XP[0] = True


def xtts_dir():
    from huggingface_hub import snapshot_download
    return snapshot_download(MODELS["xtts"])


def load_tts():
    patch_xtts()
    from TTS.tts.configs.xtts_config import XttsConfig
    from TTS.tts.models.xtts import Xtts
    d = xtts_dir()
    cfg = XttsConfig()
    cfg.load_json(os.path.join(d, "config.json"))
    m = Xtts.init_from_config(cfg)
    m.load_checkpoint(cfg, checkpoint_dir=d, eval=True)
    dev = pick_dev()
    m.to(dev)
    return {"m": m, "dev": dev, "lat": {}}


def voice_model(name):
    """학습시킨 목소리면 그 모델 파일 ({checkpoint, ...}), 아니면 None — VOICES/<이름>.json"""
    p = os.path.join(VOICES, safe_name(name or "") + ".json") if name else ""
    if p and os.path.exists(p):
        try:
            d = json.load(open(p, encoding="utf-8"))
            ck = d.get("checkpoint", "")
            if ck and not os.path.isabs(ck):  # voices 폴더 안 이름 (기본: <이름>.pth)
                ck = os.path.join(VOICES, ck)
            if os.path.exists(ck):
                d["checkpoint"] = ck
                return d
        except Exception as e:
            log("학습 목소리 정보 오류", name, repr(e))
    return None


def load_tts_ft(ckpt, fmt=None):
    """학습시킨 XTTS (GPT 부분을 다시 학습한 체크포인트) — 나머지는 기본 모델 파일
    fmt "gpt16": GPT 부분만 fp16 으로 담은 파일 (mine-data 에서 받은 것) → 기본 XTTS 를 올리고 GPT 만 덮어씀"""
    if fmt == "gpt16":
        import torch
        T = load_tts()
        sd = torch.load(ckpt, map_location="cpu", weights_only=True)
        if isinstance(sd, dict) and "model" in sd and isinstance(sd["model"], dict):
            sd = sd["model"]
        sd = {(k[4:] if k.startswith("gpt.") and k[4:].split(".")[0] in ("conditioning_encoder", "text_embedding", "mel_head") else k): v.float() for k, v in sd.items()}
        with torch.no_grad():
            r = T["m"].gpt.load_state_dict(sd, strict=False)
        log("학습 목소리 GPT 덮어쓰기", os.path.basename(ckpt), "맞음", len(sd) - len(r.unexpected_keys), "빠짐", len(r.missing_keys), "남음", len(r.unexpected_keys))
        if len(r.unexpected_keys) > len(sd) // 2:
            raise RuntimeError("학습 목소리 파일이 이 XTTS 와 맞지 않습니다")
        return T
    patch_xtts()
    from TTS.tts.configs.xtts_config import XttsConfig
    from TTS.tts.models.xtts import Xtts
    d = xtts_dir()
    cfg = XttsConfig()
    cfg.load_json(os.path.join(d, "config.json"))
    m = Xtts.init_from_config(cfg)
    m.load_checkpoint(cfg, checkpoint_path=ckpt, vocab_path=os.path.join(d, "vocab.json"),
                      speaker_file_path=os.path.join(d, "speakers_xtts.pth"), eval=True)
    dev = pick_dev()
    m.to(dev)
    return {"m": m, "dev": dev, "lat": {}}


# ---- 학습시킨 목소리 받기 (GitHub namynez/mine-data, 공개) ----
MINE_DATA = os.environ.get("MINEMEDIA_DATA_URL", "https://raw.githubusercontent.com/namynez/mine-data/main/")
_VCAT = {"at": 0, "list": []}
_VFETCH = threading.Lock()


def voice_catalog():
    """받을 수 있는 목소리 [{id, name, path}] (10분 동안 기억, 못 받으면 빈 목록)"""
    if time.time() - _VCAT["at"] < 600:
        return _VCAT["list"]
    try:
        req = urllib.request.Request(MINE_DATA + "voices.json", headers={"User-Agent": "MineMedia"})
        with urllib.request.urlopen(req, timeout=20) as r:
            _VCAT["list"] = json.load(r).get("voices") or []
    except Exception as e:
        log("목소리 목록 받기 실패", repr(e))
    _VCAT["at"] = time.time()
    return _VCAT["list"]


def voice_catalog_id(name):
    for v in voice_catalog():
        if name in (v.get("name"), v.get("id")):
            return v.get("id")
    return None


def _sha256(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 22), b""):
            h.update(b)
    return h.hexdigest()


def voice_fetch(vid, j=None):
    """학습 목소리를 받아 voices 폴더에: <이름>.pth(조각을 합침, sha256 확인) · <이름>.wav(기준 녹음) · <이름>.json → 이름"""
    with _VFETCH:
        cat = next((v for v in voice_catalog() if vid in (v.get("id"), v.get("name"))), None)
        if not cat:
            raise RuntimeError("받을 수 있는 목소리가 아닙니다: %s" % vid)
        name = safe_name(cat["name"])
        if voice_model(name):
            return name
        base = MINE_DATA + os.path.dirname(cat["path"]) + "/"
        req = urllib.request.Request(MINE_DATA + cat["path"], headers={"User-Agent": "MineMedia"})
        with urllib.request.urlopen(req, timeout=30) as r:
            meta = json.load(r)
        ck = meta["checkpoint"]
        work = os.path.join(VOICES, ".dl_" + safe_name(cat["id"]))
        os.makedirs(work, exist_ok=True)
        parts, total = ck.get("parts") or [{"name": ck["file"], "size": ck["size"], "sha256": ck["sha256"]}], max(1, ck["size"])
        done = 0
        for i, pt in enumerate(parts):
            dst = os.path.join(work, pt["name"])
            if not (os.path.exists(dst) and os.path.getsize(dst) == pt["size"] and _sha256(dst) == pt["sha256"]):
                if os.path.exists(dst):
                    os.remove(dst)
                if j is not None:
                    check_cancel(j)
                    prog(j, 0.02 + 0.9 * done / total, "목소리 '%s' 받는 중 %d/%d (약 %dMB)" % (cat["name"], i + 1, len(parts), total >> 20))
                download(base + pt["name"], dst)
                if _sha256(dst) != pt["sha256"]:
                    os.remove(dst)
                    raise RuntimeError("받은 조각이 깨졌습니다 (%s) — 다시 해 주세요" % pt["name"])
            done += pt["size"]
        out = os.path.join(VOICES, name + ".pth")
        with open(out + ".tmp", "wb") as f:
            for pt in parts:
                with open(os.path.join(work, pt["name"]), "rb") as g:
                    shutil.copyfileobj(g, f, 1 << 22)
        if _sha256(out + ".tmp") != ck["sha256"]:
            os.remove(out + ".tmp")
            raise RuntimeError("합친 목소리 파일이 맞지 않습니다 — 다시 해 주세요")
        os.replace(out + ".tmp", out)
        rf = meta.get("ref") or {}
        if rf.get("file"):
            wav = os.path.join(VOICES, name + ".wav")
            download(base + rf["file"], wav)
        json.dump({"name": cat["name"], "checkpoint": name + ".pth", "format": meta.get("format"), "engine": meta.get("engine"),
                   "about": meta.get("about"), "source": base}, open(os.path.join(VOICES, name + ".json"), "w", encoding="utf-8"), ensure_ascii=False, indent=1)
        shutil.rmtree(work, ignore_errors=True)
        log("학습 목소리 받음", name, ck["size"] >> 20, "MB")
        return name


def builtin_voices(T):
    sm = getattr(T["m"], "speaker_manager", None)
    return list(getattr(sm, "speakers", {}) or {})


DEFAULT_VOICES = ["Ana Florence", "Sofia Hellen", "Claribel Dervla", "Daisy Studious"]


def voice_list():
    mine = sorted(f[:-4] for f in os.listdir(VOICES) if f.endswith(".wav"))
    if FAKE:
        return {"mine": mine, "builtin": DEFAULT_VOICES, "default": DEFAULT_VOICES[0]}
    T = get_model("tts", load_tts, heavy=False)
    b = builtin_voices(T)
    trained = sorted(f[:-5] for f in os.listdir(VOICES) if f.endswith(".json"))
    mine = [x for x in mine if x not in trained]
    fetch = [v.get("name") for v in voice_catalog() if safe_name(v.get("name")) not in trained]
    return {"mine": mine, "trained": trained, "fetchable": fetch, "builtin": b, "default": next((v for v in DEFAULT_VOICES if v in b), b[0] if b else "")}


def voice_latents(T, name):
    import torch
    m, dev = T["m"], T["dev"]
    if name and os.path.exists(os.path.join(VOICES, name + ".wav")):
        p = os.path.join(VOICES, name + ".wav")
        key = (name, os.path.getmtime(p))
        if key not in T["lat"]:
            with torch.no_grad():
                T["lat"][key] = m.get_conditioning_latents(audio_path=[p], gpt_cond_len=30, max_ref_length=60)
        gl, se = T["lat"][key]
        return gl.to(dev), se.to(dev)
    b = builtin_voices(T)
    if name not in b:
        name = next((v for v in DEFAULT_VOICES if v in b), b[0] if b else None)
    if not name:
        raise RuntimeError("쓸 수 있는 목소리가 없습니다")
    s = T["m"].speaker_manager.speakers[name]
    return s["gpt_cond_latent"].to(dev), s["speaker_embedding"].to(dev)


def tts_say(text, voice=None, lang="ko", speed=1.0):
    """글 → 24kHz wav 파일 경로 (같은 글·목소리는 다시 만들지 않음)"""
    import numpy as np
    text = re.sub(r"\s+", " ", (text or "").strip())
    if not text:
        raise RuntimeError("읽을 글이 없습니다")
    lang = {"zh": "zh-cn"}.get(lang, lang or "ko")
    if lang not in XTTS_LANGS:
        raise RuntimeError("이 언어는 음성으로 읽을 수 없습니다: %s" % lang)
    vm = voice_model(voice)
    if not vm and voice and not FAKE and voice_catalog_id(voice):  # 받을 수 있는 학습 목소리인데 아직 없음 → 받음
        voice_fetch(voice_catalog_id(voice))
        vm = voice_model(voice)
    key = hashlib.sha1(("%s|%s|%s|%.2f|%s" % (text, voice, lang, speed, vm and os.path.getmtime(vm["checkpoint"]))).encode("utf-8")).hexdigest()[:20]
    out = os.path.join(TTS_DIR, key + ".wav")
    if os.path.exists(out):
        return out
    import soundfile as sf
    if FAKE:
        n = int(24000 * max(0.6, len(text) * 0.09) / speed)
        wav = (0.1 * np.sin(np.arange(n) * 2 * np.pi * 220 / 24000)).astype(np.float32)
    else:
        import torch
        if vm:  # 학습시킨 목소리: 그 모델로
            T = get_model("tts@" + safe_name(voice), lambda: load_tts_ft(vm["checkpoint"], vm.get("format")), heavy=False)
        else:
            T = get_model("tts", load_tts, heavy=False)
        parts = []
        with use_lock("tts"):
            gl, se = voice_latents(T, voice)
            for chunk in tts_chunks(text, 90 if lang in ("ko", "ja", "zh-cn") else 200):
                with torch.no_grad():
                    r = T["m"].inference(chunk, lang, gl, se, speed=float(speed), enable_text_splitting=False, temperature=0.65)
                parts.append(np.asarray(r["wav"], dtype=np.float32))
                parts.append(np.zeros(int(24000 * 0.12), dtype=np.float32))
        wav = np.concatenate(parts[:-1]) if parts else np.zeros(2400, dtype=np.float32)
    sf.write(out + ".tmp.wav", wav, 24000)
    os.replace(out + ".tmp.wav", out)
    return out


def tts_chunks(text, limit):
    """문장 단위로 나눠 limit 글자 이하 묶음으로 (XTTS 는 한 번에 짧은 글만 잘 읽음)"""
    sents = [x.strip() for x in re.split(r"(?<=[.!?。！？…])\s+|\n+", text) if x.strip()]
    out, cur = [], ""
    for snt in sents:
        while len(snt) > limit:  # 너무 긴 문장: 쉼표·띄어쓰기에서 자름
            k = max(snt.rfind(",", 0, limit), snt.rfind("，", 0, limit), snt.rfind(" ", 0, limit))
            k = k if k > limit // 3 else limit
            if cur:
                out.append(cur)
                cur = ""
            out.append(snt[:k + 1].strip())
            snt = snt[k + 1:].strip()
        if cur and len(cur) + 1 + len(snt) > limit:
            out.append(cur)
            cur = snt
        else:
            cur = (cur + " " + snt).strip()
    if cur:
        out.append(cur)
    return out or [text[:limit]]


def wav_dur(p):
    import soundfile as sf
    try:
        i = sf.info(p)
        return i.frames / float(i.samplerate)
    except Exception:
        return 0.0


def voice_add(name, path, start=0.0, length=40.0):
    """사용자 녹음 → 목소리 (본인 목소리만). ffmpeg 로 22kHz 모노 wav 로 바꿔 보관"""
    name = re.sub(r'[\\/:*?"<>|]', "", (name or "").strip())[:40]
    if not name:
        raise RuntimeError("목소리 이름이 필요합니다")
    if not os.path.exists(path):
        raise RuntimeError("녹음 파일이 없습니다: " + path)
    dst = os.path.join(VOICES, name + ".wav")
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y"]
    if start:
        cmd += ["-ss", "%.2f" % float(start)]
    cmd += ["-i", path, "-t", "%.1f" % float(length or 40), "-vn", "-ac", "1", "-ar", "22050", "-af", "loudnorm=I=-20:TP=-2", dst]
    p = subprocess.run(cmd, capture_output=True, text=True, creationflags=NOWIN, timeout=300)
    if p.returncode != 0 or not os.path.exists(dst):
        raise RuntimeError("녹음을 읽지 못했습니다: " + p.stderr[-300:])
    d = wav_dur(dst)
    if d < 4:
        os.remove(dst)
        raise RuntimeError("녹음이 너무 짧습니다 (%.1f초). 말소리 6초 이상이 필요합니다" % d)
    return {"name": name, "seconds": round(d, 1), "path": dst}


# ---------------- 물건 찾기 (Grounding DINO: 영어 낱말로 위치·개수) ----------------

def load_dino():
    from transformers import AutoProcessor, AutoModelForZeroShotObjectDetection
    dev = pick_dev()
    p = AutoProcessor.from_pretrained(MODELS["dino"])
    m = AutoModelForZeroShotObjectDetection.from_pretrained(MODELS["dino"]).to(dev).eval()
    return p, m


def detect_objects(im, labels, thresh=0.35):
    """[{label, box:[x1,y1,x2,y2], score}]"""
    import torch
    W, H = im.size
    if FAKE:
        return [{"label": labels[0], "box": [W * .3, H * .3, W * .5, H * .6], "score": 0.9}]
    p, m = get_model("dino", load_dino, heavy=False)
    text = " . ".join(l.lower().strip(" .") for l in labels) + " ."
    x = p(images=im.convert("RGB"), text=text, return_tensors="pt")
    x = {k: (v.to(mdev(m)) if hasattr(v, "to") else v) for k, v in x.items()}
    with use_lock("dino"), torch.no_grad():
        out = m(**x)
    r = p.post_process_grounded_object_detection(out, x["input_ids"], threshold=thresh, text_threshold=0.25, target_sizes=[(H, W)])[0]
    labs = r.get("text_labels", r.get("labels"))
    res = []
    for b, s, lab in zip(r["boxes"].tolist(), r["scores"].tolist(), labs):
        res.append({"label": lab if isinstance(lab, str) else str(lab), "box": [round(v, 1) for v in b], "score": round(float(s), 3)})
    return res


# ---------------- 얼굴 알아보기 (ArcFace: SCRFD 와 같은 묶음) ----------------

ARC_REF = [[38.2946, 51.6963], [73.5318, 51.5014], [56.0252, 71.7366], [41.5493, 92.3655], [70.7299, 92.2041]]


def load_arcface():
    import onnxruntime as ort
    d = os.path.join(ROOT, "models", "scrfd")
    onnx = os.path.join(d, "w600k_r50.onnx")
    if not os.path.exists(onnx):
        z = download(MODELS["scrfd"], os.path.join(d, "buffalo_l.zip"))
        with zipfile.ZipFile(z) as zf:
            for n in zf.namelist():
                if n.endswith("w600k_r50.onnx"):
                    with zf.open(n) as f, open(onnx + ".part", "wb") as o:
                        shutil.copyfileobj(f, o)
                    os.replace(onnx + ".part", onnx)
    return ort.InferenceSession(onnx, providers=["CPUExecutionProvider"])


def sim_transform(src, dst):
    import numpy as np
    src, dst = np.asarray(src, dtype=np.float64), np.asarray(dst, dtype=np.float64)
    ms, md = src.mean(0), dst.mean(0)
    s0, d0 = src - ms, dst - md
    A = d0.T @ s0 / len(src)
    U, S, Vt = np.linalg.svd(A)
    d = np.ones(2)
    if np.linalg.det(A) < 0:
        d[1] = -1
    R = U @ np.diag(d) @ Vt
    scale = (S * d).sum() / ((s0 ** 2).sum() / len(src))
    t = md - scale * R @ ms
    return np.hstack([scale * R, t[:, None]])  # 2×3: 원본 → 112 틀


def face_vec(im, pts):
    import numpy as np
    from PIL import Image
    M = sim_transform(pts, ARC_REF)
    A, t = M[:, :2], M[:, 2]
    Ai = np.linalg.inv(A)
    ti = -Ai @ t
    crop = im.convert("RGB").transform((112, 112), Image.AFFINE, (Ai[0, 0], Ai[0, 1], ti[0], Ai[1, 0], Ai[1, 1], ti[1]), resample=Image.BILINEAR)
    if FAKE:
        v = np.asarray(crop.resize((4, 4))).astype(np.float32).ravel()
        return v / (np.linalg.norm(v) + 1e-6)
    x = ((np.asarray(crop).astype(np.float32) - 127.5) / 127.5).transpose(2, 0, 1)[None]
    sess = get_model("arcface", load_arcface, heavy=False)
    with use_lock("arcface"):
        v = sess.run(None, {sess.get_inputs()[0].name: x})[0][0]
    return v / (np.linalg.norm(v) + 1e-6)


def faces_with_vecs(im, thresh=0.5, min_size=24):
    out = []
    for f in detect_faces(im, thresh, kps=True):
        x1, y1, x2, y2, sc, pts = f
        if x2 - x1 < min_size:
            continue
        out.append({"box": [x1, y1, x2, y2], "score": sc, "vec": face_vec(im, pts)})
    return out


def ref_face_vecs(paths):
    vecs, bad = [], []
    for p in paths:
        try:
            im = open_image(p).convert("RGB")
        except Exception as e:
            bad.append("%s (%s)" % (p, e))
            continue
        fs = faces_with_vecs(im, 0.5, 16)
        if not fs:
            bad.append(p + " (얼굴을 못 찾음)")
            continue
        big = max(fs, key=lambda f: (f["box"][2] - f["box"][0]) * (f["box"][3] - f["box"][1]))
        vecs.append(big["vec"])
    if not vecs:
        raise RuntimeError("기준 사진에서 얼굴을 찾지 못했습니다: " + "; ".join(bad))
    return vecs, bad


# ---------------- 장면·상태 (SigLIP 2), 소리 (AST·CLAP) — 실시간용 ----------------

def load_siglip_live():
    from transformers import AutoModel, AutoProcessor
    import torch
    dev = pick_dev()
    p = AutoProcessor.from_pretrained(MODELS["siglip"])
    m = AutoModel.from_pretrained(MODELS["siglip"], dtype=torch.float16 if dev.startswith("cuda") else torch.float32).to(dev).eval()
    return p, m


def siglip_probs(im, texts):
    """그림이 각 글과 맞을 확률 (SigLIP 시그모이드)"""
    import numpy as np, torch
    if FAKE:
        return np.array([0.5 for _ in texts])
    p, m = get_model("siglip@live", load_siglip_live, heavy=False)
    dev = mdev(m)
    x = p(images=[im.convert("RGB")], return_tensors="pt")
    x = {k: v.to(dev) for k, v in x.items()}
    x["pixel_values"] = x["pixel_values"].to(next(m.parameters()).dtype)
    t = p(text=[s.lower() for s in texts], padding="max_length", max_length=64, truncation=True, return_tensors="pt")
    t = {k: v.to(dev) for k, v in t.items()}
    with use_lock("siglip@live"), torch.no_grad():
        iv = torch.nn.functional.normalize(feat(m.get_image_features(**x)).float(), dim=-1)
        tv = torch.nn.functional.normalize(feat(m.get_text_features(**t)).float(), dim=-1)
        lg = (iv @ tv.T)[0] * m.logit_scale.float().exp() + m.logit_bias.float()
    return torch.sigmoid(lg).cpu().numpy()


def load_ast_live():
    from transformers import ASTFeatureExtractor, ASTForAudioClassification
    dev = pick_dev()
    fe = ASTFeatureExtractor.from_pretrained(MODELS["ast"])
    m = ASTForAudioClassification.from_pretrained(MODELS["ast"]).to(dev).eval()
    return fe, m


def ast_probs(a16):
    import numpy as np, torch
    if FAKE:
        return {"Speech": 0.9, "Music": 0.2, "Siren": 0.6}
    fe, m = get_model("ast@live", load_ast_live, heavy=False)
    x = fe([a16], sampling_rate=16000, return_tensors="pt")["input_values"].to(mdev(m))
    with use_lock("ast@live"), torch.no_grad():
        pr = torch.sigmoid(m(input_values=x).logits.float())[0].cpu().numpy()
    id2 = m.config.id2label
    return {id2[i]: float(pr[i]) for i in range(len(pr))}


def ast_label_names():
    if FAKE:
        return ["Speech", "Music", "Siren", "Bird", "Car"]
    fe, m = get_model("ast@live", load_ast_live, heavy=False)
    return list(m.config.id2label.values())


def load_clap_live():
    from transformers import ClapModel, ClapProcessor
    dev = pick_dev()
    return ClapProcessor.from_pretrained(MODELS["clap"]), ClapModel.from_pretrained(MODELS["clap"]).to(dev).eval()


def clap_audio_vec(a48):
    import numpy as np, torch
    if FAKE:
        v = np.ones(8, dtype=np.float32)
        return v / np.linalg.norm(v)
    proc, m = get_model("clap@live", load_clap_live, heavy=False)
    x = proc(audio=[a48], sampling_rate=48000, return_tensors="pt")
    x = {k: v.to(mdev(m)) for k, v in x.items()}
    with use_lock("clap@live"), torch.no_grad():
        f = feat(m.get_audio_features(**x)).float()
    return torch.nn.functional.normalize(f, dim=-1)[0].cpu().numpy()


def clap_text_vecs(texts):
    import numpy as np, torch
    if FAKE:
        out = np.ones((len(texts), 8), dtype=np.float32)
        return out / np.linalg.norm(out, axis=1, keepdims=True)
    proc, m = get_model("clap@live", load_clap_live, heavy=False)
    x = proc(text=texts, return_tensors="pt", padding=True)
    x = {k: v.to(mdev(m)) for k, v in x.items()}
    with use_lock("clap@live"), torch.no_grad():
        f = feat(m.get_text_features(**x)).float()
    return torch.nn.functional.normalize(f, dim=-1).cpu().numpy()


# ---------------- 말 구간 나누기 (소리 크기로) ----------------

class Segmenter:
    """소리를 쉬는 곳에서 잘라 말 덩어리로 (1.2~12초). 시각은 호출하는 쪽 기준(영상 시각 등)"""

    def __init__(self, sr=16000, min_len=1.2, max_len=12.0, pause=0.45):
        import numpy as np
        self.np = np
        self.sr, self.min_len, self.max_len, self.pause = sr, min_len, max_len, pause
        self.buf = np.zeros(0, dtype=np.float32)
        self.t0 = None
        self.noise = 0.004

    def reset(self, t0):
        self.buf = self.np.zeros(0, dtype=self.np.float32)
        self.t0 = t0

    def push(self, x, t_end=None):
        np = self.np
        x = np.asarray(x, dtype=np.float32)
        if t_end is None:
            t_end = (self.t0 or 0) + (len(self.buf) + len(x)) / self.sr
        if self.t0 is None:
            self.t0 = t_end - (len(self.buf) + len(x)) / self.sr
        elif abs(self.t0 + (len(self.buf) + len(x)) / self.sr - t_end) > 1.5:  # 건너뛰기·끊김 → 새로
            self.buf = np.zeros(0, dtype=np.float32)
            self.t0 = t_end - len(x) / self.sr
        self.buf = np.concatenate([self.buf, x])
        return self.cut()

    def flush(self):
        np = self.np
        out = []
        if len(self.buf) > self.sr * 0.6:
            out.append((self.t0, self.t0 + len(self.buf) / self.sr, self.buf.copy()))
        self.buf = np.zeros(0, dtype=np.float32)
        return out

    def cut(self):
        np = self.np
        out, sr, fr = [], self.sr, int(self.sr * 0.03)
        while len(self.buf) >= self.min_len * sr:
            nf = len(self.buf) // fr
            rms = np.sqrt((self.buf[: nf * fr].reshape(nf, fr) ** 2).mean(1) + 1e-12)
            self.noise = 0.9 * self.noise + 0.1 * float(np.percentile(rms, 10))
            thr = max(0.006, self.noise * 2.5)
            silent = rms < thr
            # 앞쪽 조용한 부분은 버림
            if silent.all():
                keep = int(0.3 * sr)
                if len(self.buf) > keep:
                    self.t0 += (len(self.buf) - keep) / sr
                    self.buf = self.buf[-keep:]
                break
            first = int(np.argmax(~silent))
            if first > 10:
                drop = (first - 5) * fr
                self.t0 += drop / sr
                self.buf = self.buf[drop:]
                continue
            k = max(1, int(self.pause / 0.03))
            cut, run = None, 0
            for i in range(nf):
                run = run + 1 if silent[i] else 0
                if run >= k and (i - run) * 0.03 >= self.min_len:
                    cut = i - run // 2
                    break
            if cut is None:
                if len(self.buf) < self.max_len * sr:
                    break
                lo, hi = int((self.max_len - 3) / 0.03), int(self.max_len / 0.03)
                cut = lo + int(np.argmin(rms[lo:hi]))
            n = cut * fr
            seg = self.buf[:n]
            t0 = self.t0
            self.buf = self.buf[n:]
            self.t0 += n / sr
            if (~silent[:cut]).mean() > 0.12:
                out.append((t0, t0 + n / sr, seg))
        return out


# ---------------- 영상·소리 받아 오기 (ffmpeg, 생방송이면 맨 앞부터 계속) ----------------

class Feed:
    def __init__(self, src, live, video=True, audio=True, fps=1.0, size=(1280, 720)):
        self.src, self.live, self.fps, self.size = src, live, fps, size
        self.stop_ev = threading.Event()
        self.lock = threading.Lock()
        self.frame, self.frame_n, self.frame_t = None, 0, 0.0
        self.audio = collections.deque()  # (끝난 시각, 48kHz 덩어리)
        self.audio_n = 0  # 지금까지 받은 덩어리 수
        self.ended, self.err = False, ""
        self.procs = []
        self.threads = []
        if video:
            self.threads.append(threading.Thread(target=self.run, args=("video",), daemon=True))
        if audio:
            self.threads.append(threading.Thread(target=self.run, args=("audio",), daemon=True))
        for t in self.threads:
            t.start()

    def cmd(self, kind):
        c = [ffmpeg(), "-hide_banner", "-loglevel", "error"]
        if self.src.startswith("http"):
            c += ["-rw_timeout", "30000000"]
        if self.live and (".m3u8" in self.src or "/hls/" in self.src):
            c += ["-live_start_index", "-1"]
        else:
            c += ["-re"]
        c += ["-i", self.src]
        if kind == "video":
            w, h = self.size
            c += ["-an", "-vf", "fps=%g,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2" % (self.fps, w, h, w, h),
                  "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
        else:
            c += ["-vn", "-ac", "1", "-ar", "48000", "-f", "f32le", "pipe:1"]
        return c

    def run(self, kind):
        import numpy as np
        from PIL import Image
        fails = 0
        while not self.stop_ev.is_set():
            t0 = time.time()
            p = subprocess.Popen(self.cmd(kind), stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=NOWIN)
            self.procs.append(p)
            got = False
            try:
                if kind == "video":
                    w, h = self.size
                    n = w * h * 3
                    while not self.stop_ev.is_set():
                        b = p.stdout.read(n)
                        if len(b) < n:
                            break
                        got = True
                        im = Image.frombuffer("RGB", (w, h), b, "raw", "RGB", 0, 1).copy()
                        with self.lock:
                            self.frame, self.frame_t = im, time.time()
                            self.frame_n += 1
                else:
                    n = int(48000 * 0.25) * 4
                    while not self.stop_ev.is_set():
                        b = p.stdout.read(n)
                        if len(b) < 4:
                            break
                        got = True
                        a = np.frombuffer(b[: len(b) - len(b) % 4], dtype=np.float32).copy()
                        with self.lock:
                            self.audio.append((time.time(), a))
                            self.audio_n += 1
                            while len(self.audio) > 4 * 300:  # 5분
                                self.audio.popleft()
            finally:
                try:
                    p.kill()
                except Exception:
                    pass
                err = (p.stderr.read() or b"").decode("utf-8", "ignore")[-300:] if p.stderr else ""
            if self.stop_ev.is_set():
                break
            if not self.live and got:
                self.ended = True
                break
            fails = fails + 1 if (time.time() - t0 < 30 or not got) else 0
            if err.strip():
                self.err = err.strip()
                log("feed", kind, err.strip())
            if fails >= 6:
                self.ended = True
                break
            time.sleep(min(30, 2 * fails + 1))

    def latest(self):
        with self.lock:
            return self.frame, self.frame_n, self.frame_t

    def audio_from(self, n0):
        """n0 번째 덩어리부터 지금까지 (다음 번호, 48k 소리)"""
        import numpy as np
        with self.lock:
            total = self.audio_n
            k = total - n0
            if k <= 0:
                return total, np.zeros(0, dtype=np.float32)
            k = min(k, len(self.audio))
            parts = [a for _, a in list(self.audio)[-k:]]
        return total, np.concatenate(parts)

    def last_audio(self, sec):
        import numpy as np
        with self.lock:
            k = int(sec * 4) + 1
            parts = [a for _, a in list(self.audio)[-k:]]
        if not parts:
            return np.zeros(0, dtype=np.float32)
        x = np.concatenate(parts)
        return x[-int(sec * 48000):]

    def close(self):
        self.stop_ev.set()
        for p in self.procs:
            try:
                p.kill()
            except Exception:
                pass


def make_feed(src, live, video=True, audio=True, fps=1.0, size=(1280, 720), ring=0):
    """원본 → Feed (screen.py 가 'screen:…' 원본을 위해 바꿔 끼움). ring: 순간 영상용으로 화면을 몇 초 모아 둘지 (창 화면만)"""
    return Feed(src, live, video=video, audio=audio, fps=fps, size=size)


class SegRecorder:
    """순간 영상: 원본을 다시 인코딩하지 않고 2초 조각으로 계속 받아 두다가(최근 2분) 필요할 때 앞뒤를 이어 mp4 로"""

    def __init__(self, src, live, workdir):
        self.src, self.live, self.dir = src, live, workdir
        os.makedirs(workdir, exist_ok=True)
        self.segs = collections.deque(maxlen=60)  # (파일, 끝난 시각, 길이)
        self.stop_ev = threading.Event()
        self.p = None
        threading.Thread(target=self.run, daemon=True).start()

    def run(self):
        while not self.stop_ev.is_set():
            lst = os.path.join(self.dir, "list.csv")
            try:
                os.remove(lst)
            except OSError:
                pass
            c = [ffmpeg(), "-hide_banner", "-loglevel", "error"]
            if self.src.startswith("http"):
                c += ["-rw_timeout", "30000000"]
            if self.live and (".m3u8" in self.src or "/hls/" in self.src):
                c += ["-live_start_index", "-1"]
            elif not self.live:
                c += ["-re"]
            c += ["-i", self.src, "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy", "-f", "segment", "-segment_time", "2", "-segment_wrap", "70",
                  "-reset_timestamps", "1", "-segment_list", lst, "-segment_list_type", "csv", "-segment_list_flags", "+live",
                  os.path.join(self.dir, "seg%03d.ts")]
            self.p = subprocess.Popen(c, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, creationflags=NOWIN)
            pos = 0
            while self.p.poll() is None and not self.stop_ev.is_set():
                time.sleep(0.5)
                try:
                    with open(lst, encoding="utf-8") as f:
                        f.seek(pos)
                        data = f.read()
                        pos = f.tell()
                except OSError:
                    continue
                for line in data.splitlines():
                    parts = line.strip().split(",")
                    if len(parts) >= 3:
                        try:
                            self.segs.append((os.path.join(self.dir, parts[0]), time.time(), float(parts[2]) - float(parts[1])))
                        except ValueError:
                            pass
            if self.stop_ev.is_set():
                break
            if not self.live:
                break
            time.sleep(3)

    def clip(self, t, before, after, out):
        while time.time() < t + after + 3 and not self.stop_ev.is_set():
            time.sleep(0.5)
        pick = [(f, e, d) for f, e, d in list(self.segs) if e >= t - before and e - d - 1.5 <= t + after]
        if not pick:
            raise RuntimeError("영상 조각이 없습니다")
        tmp = []
        for k, (f, e, d) in enumerate(pick):  # 덮어쓰기 전에 복사
            q = os.path.join(self.dir, "clip_%d_%d.ts" % (int(t), k))
            shutil.copyfile(f, q)
            tmp.append(q)
        try:
            r = subprocess.run([ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", "concat:" + "|".join(tmp), "-c", "copy", "-bsf:a", "aac_adtstoasc",
                                "-movflags", "+faststart", out], capture_output=True, timeout=120, creationflags=NOWIN)
            if r.returncode != 0:
                r = subprocess.run([ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", "concat:" + "|".join(tmp), "-c:v", "copy", "-c:a", "aac",
                                    "-movflags", "+faststart", out], capture_output=True, timeout=120, creationflags=NOWIN)
            if r.returncode != 0:
                raise RuntimeError(r.stderr.decode("utf-8", "ignore")[-200:])
        finally:
            for q in tmp:
                try:
                    os.remove(q)
                except OSError:
                    pass
        return out

    def close(self):
        self.stop_ev.set()
        try:
            self.p and self.p.kill()
        except Exception:
            pass


def ring_clip(feed, t, before, after, out):
    """창 화면: 모아 둔 화면(JPEG)과 소리로 mp4 를 만듦"""
    import soundfile as sf
    while time.time() < t + after + 1:
        time.sleep(0.3)
    with feed.lock:
        frames = [(w, b) for w, b in list(feed.ring) if t - before <= w <= t + after]
        auds = [(w, a) for w, a in list(feed.audio) if t - before <= w <= t + after + 0.25]
    if len(frames) < 2:
        raise RuntimeError("모아 둔 화면이 없습니다")
    d = out + ".parts"
    os.makedirs(d, exist_ok=True)
    try:
        lines = []
        for k, (w, b) in enumerate(frames):
            fp = os.path.join(d, "f%05d.jpg" % k)
            open(fp, "wb").write(b)
            dur = (frames[k + 1][0] - w) if k + 1 < len(frames) else 0.1
            lines.append("file '%s'\nduration %.3f" % (fp.replace("\\", "/").replace("'", "'\\''"), max(0.02, dur)))
        lines.append("file '%s'" % os.path.join(d, "f%05d.jpg" % (len(frames) - 1)).replace("\\", "/"))
        lst = os.path.join(d, "list.txt")
        open(lst, "w", encoding="utf-8").write("\n".join(lines))
        cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", lst]
        if auds:
            import numpy as np
            wav = os.path.join(d, "a.wav")
            sf.write(wav, np.concatenate([a for _, a in auds]), 48000)
            cmd += ["-i", wav, "-c:a", "aac", "-b:a", "128k"]
        cmd += ["-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-r", "15",
                "-movflags", "+faststart", "-shortest", out]
        r = subprocess.run(cmd, capture_output=True, timeout=300, creationflags=NOWIN)
        if r.returncode != 0:
            raise RuntimeError(r.stderr.decode("utf-8", "ignore")[-200:])
    finally:
        shutil.rmtree(d, ignore_errors=True)
    return out


def to16k(a48):
    import numpy as np
    from scipy.signal import resample_poly
    if len(a48) < 3:
        return np.zeros(0, dtype=np.float32)
    return resample_poly(a48, 1, 3).astype(np.float32)


# ---------------- 알림 (Windows 알림 센터) ----------------

def notify(title, body, image=None):
    log("알림:", title, "|", body)
    if not IS_WIN or os.environ.get("MINEMEDIA_NO_TOAST") == "1":
        return
    from xml.sax.saxutils import escape, quoteattr
    img = ""
    launch = ""
    if image and os.path.exists(image):
        uri = "file:///" + image.replace("\\", "/")
        img = '<image placement="hero" src=%s/>' % quoteattr(uri)
        launch = ' launch=%s activationType="protocol"' % quoteattr(uri)
    xml = '<toast%s><visual><binding template="ToastGeneric"><text>%s</text><text>%s</text>%s</binding></visual></toast>' % (
        launch, escape(title[:120]), escape(body[:300]), img)
    ps = ("[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null;"
          "[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null;"
          "$x = New-Object Windows.Data.Xml.Dom.XmlDocument; $x.LoadXml($env:MM_TOAST);"
          "$t = [Windows.UI.Notifications.ToastNotification]::new($x);"
          "[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\\WindowsPowerShell\\v1.0\\powershell.exe').Show($t)")
    try:
        subprocess.Popen(["powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps],
                         env=dict(os.environ, MM_TOAST=xml), creationflags=NOWIN, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    except Exception as e:
        log("알림 실패", e)


# ---------------- 지켜보기 ----------------

WATCHES = {}
VISION = {"face", "scene", "object", "text", "ask"}
AUDIO = {"sound", "speech"}


def safe_name(s):
    return re.sub(r'[\\/:*?"<>|\r\n\t]+', " ", s or "").strip()[:60] or "지켜보기"


def norm_txt(s):
    return re.sub(r"\s+", "", (s or "").lower())


class Watch:
    def __init__(self, a):
        self.id = uuid.uuid4().hex[:8]
        self.src, self.live = a["src"], bool(a.get("live", True))
        self.title = a.get("title") or ""
        self.vid = a.get("vid") or ""
        self.name = safe_name(a.get("name") or self.title or "지켜보기")
        self.interval = max(0.5, float(a.get("interval") or 2))
        self.cooldown = max(5.0, float(a.get("cooldown") or 60))
        self.notify = a.get("notify", True) is not False
        self.lang = a.get("lang") or None
        self.hours = float(a.get("hours") or 12)
        self.out_dir = os.path.join(a.get("out_dir") or os.path.join(ROOT, "watch"), time.strftime("%Y%m%d_%H%M ") + self.name)
        self.conds = []
        for i, c in enumerate(a.get("conditions") or []):
            c = dict(c)
            c["id"] = "c%d" % (i + 1)
            if c.get("type") not in VISION | AUDIO:
                raise RuntimeError("모르는 조건: %s (face·scene·object·text·ask·sound·speech)" % c.get("type"))
            c.setdefault("label", c.get("name") or c.get("text") or c.get("question") or c.get("query") or ",".join(c.get("words") or []) or c["type"])
            self.conds.append(c)
        self.lecture = bool(a.get("lecture"))  # 강의: 판서·슬라이드가 바뀔 때마다 캡처 (강의노트 재료)
        self.clip_sec = max(0.0, min(120.0, float(a.get("clip") or 0)))  # 순간 영상: 조건이 맞은 때 앞뒤 합쳐 몇 초
        self.record = bool(a.get("record"))  # 회의·강의 소리를 통째로 녹음 (나중에 더 정확히 받아 적기)
        # 빠르게 틀어 놓고 보기: speed(배속)·at(시작할 때 영상 위치 초) → 모든 시각을 원래 영상 기준으로
        self.speed = max(0.25, min(16.0, float(a.get("speed") or 1.0)))
        self.at0 = float(a.get("at") or 0.0)
        self.record_video = bool(a.get("record_video"))  # 창 화면·소리를 mp4 로 녹화 (끝나면 배속을 되돌림)
        self.record_to = a.get("record_to") or ""
        self.rec_fps = float(a.get("record_fps") or (60 if self.speed >= 2 else 30))
        self.rec_width = int(a.get("record_width") or 1920)
        self.video_path, self.rec_vt0, self.rec_err = None, None, ""
        self.start_at = float(a.get("start_at") or 0) or None  # 예약 시작 (유닉스 초)
        self.wait_play = bool(a.get("wait_play"))  # 재생이 시작되면 그때 녹화 시작
        self.follow_play = bool(a.get("follow_play"))  # 일시정지하면 녹화도 쉼
        self.end_after = float(a.get("end_after") or 0)  # 재생이 이만큼(초) 멈춰 있으면 끝
        self.crop_auto = bool(a.get("crop_auto"))  # 영상 부분만 남기기 (끝날 때 잘라 냄)
        self.region_screen = a.get("region_screen")  # 사용자가 끌어서 고른 영역 (화면 좌표)
        self.stop_after = float(a.get("stop_after") or 0) * 60 or None  # 몇 분 뒤 저절로 멈춤
        self.recorder = None
        self.rec_path, self.rec_start = None, None
        self.slides = []
        self.transcript = bool(a.get("transcript", any(c["type"] == "speech" for c in self.conds) or not self.conds or self.lecture))
        self.events, self.lines = [], []
        self.best = {c["id"]: 0.0 for c in self.conds}
        self.hits = {c["id"]: 0 for c in self.conds}
        self.last_fire = {c["id"]: 0.0 for c in self.conds}
        self.state, self.err, self.started = "준비 중", "", time.time()
        self.spd = [(self.started, self.at0, self.speed)]  # (벽시계, 그때 영상 위치, 배속) — 배속을 바꿀 때마다 덧붙음
        self.stop_ev = threading.Event()
        self.feed = None
        self.ocr_text, self.ocr_t, self.ocr_n = "", 0.0, -1
        self.vis_n = 0
        threading.Thread(target=self.run, daemon=True).start()

    def vt(self, wall):
        """벽시계 → 원래 영상의 위치(초)"""
        seg = self.spd[0]
        for x in self.spd:
            if x[0] <= wall:
                seg = x
        return seg[1] + (wall - seg[0]) * seg[2]

    def timed(self):
        return len(self.spd) > 1 or self.spd[0][1] != 0 or self.spd[0][2] != 1

    def set_speed(self, speed, at=None):
        now = time.time()
        self.spd.append((now, float(at) if at is not None else self.vt(now), max(0.25, min(16.0, float(speed)))))
        self.speed = self.spd[-1][2]

    # 준비: 필요한 모델 올리고 기준(얼굴·글)을 숫자로
    def prepare(self):
        import numpy as np
        types = {c["type"] for c in self.conds}
        for c in self.conds:
            t = c["type"]
            if t == "face":
                self.state = "기준 얼굴 읽는 중"
                c["_vecs"], bad = ref_face_vecs(c.get("photos") or [])
                if bad:
                    c["warn"] = "못 쓴 사진: " + "; ".join(bad)
                c.setdefault("threshold", 0.42)
            elif t == "scene":
                c.setdefault("threshold", 0.1)
                c.setdefault("min_hits", 2)
            elif t == "object":
                c.setdefault("threshold", 0.35)
                c.setdefault("count", 1)
            elif t == "ask":
                c.setdefault("threshold", 0.7)
                c.setdefault("min_hits", 2)
            elif t == "text":
                c["_words"] = [norm_txt(w) for w in (c.get("words") or [c.get("text") or ""]) if norm_txt(w)]
            elif t == "speech":
                c["_words"] = [norm_txt(w) for w in (c.get("words") or [c.get("text") or ""]) if norm_txt(w)]
            elif t == "sound":
                if c.get("query"):
                    c.setdefault("threshold", 0.3)
                    c.setdefault("min_hits", 2)
                else:
                    want = (c.get("label") or "").strip().lower()
                    names = ast_label_names()
                    exact = [n for n in names if n.lower() == want]
                    part = [n for n in names if want and want in n.lower()]
                    if not exact and not part:
                        raise RuntimeError("AudioSet 에 없는 소리 이름: %s (query 로 영어 문장을 쓰세요)" % c.get("label"))
                    c["_labels"] = exact or part[:5]
                    c.setdefault("threshold", 0.3)
        self.state = "모델 준비 중"
        if "scene" in types:
            siglip_probs(_blank(), ["test"])
        if "object" in types:
            detect_objects(_blank(), ["person"])
        if types & {"text", "ask"} and not FAKE:
            llm()
        qs = [c for c in self.conds if c["type"] == "sound" and c.get("query")]
        if qs:
            vecs = clap_text_vecs([c["query"] for c in qs])
            for c, v in zip(qs, vecs):
                c["_vec"] = v
        if self.transcript:
            asr_live(np.zeros(16000, dtype=np.float32) + 0.01)

    def run(self):
        try:
            if self.start_at:  # 예약: 그 시각까지 기다렸다가 시작
                self.state = "예약됨 · %s 에 시작" % time.strftime("%H:%M", time.localtime(self.start_at))
                if self.stop_ev.wait(max(0.0, self.start_at - time.time())):
                    self.state = "멈춤"
                    return
                self.started = time.time()
                self.spd = [(self.started, self.at0, self.speed)]
            need_v = any(c["type"] in VISION for c in self.conds) or True  # 지금 화면 보기용으로 늘 받음
            need_a = any(c["type"] in AUDIO for c in self.conds) or self.transcript
            need_a = need_a or self.record
            rec = None
            if self.record_video:  # 녹화는 모델을 올리기 전에 바로 시작 (시작한 순간부터 담기게)
                need_a = True
                rec = {"dir": os.path.join(CACHE, "screenrec_" + self.id), "fps": self.rec_fps, "width": self.rec_width, "wait_play": self.wait_play,
                       "follow_play": self.follow_play, "end_after": self.end_after, "crop_auto": self.crop_auto,
                       "region_screen": self.region_screen}
                self.state = "녹화 중 · 준비 중"
                self.feed = make_feed(self.src, self.live, video=need_v, audio=need_a, fps=max(0.5, min(2.0, 1.0 / self.interval * 1.5)),
                                      ring=(self.clip_sec + 10) if self.clip_sec else 0, rec=rec)
            self.prepare()
            if self.feed is None:
                self.feed = make_feed(self.src, self.live, video=need_v, audio=need_a, fps=max(0.5, min(2.0, 1.0 / self.interval * 1.5)),
                                      ring=(self.clip_sec + 10) if self.clip_sec else 0)
            if self.clip_sec and not hasattr(self.feed, "ring"):
                self.recorder = SegRecorder(self.src, self.live, os.path.join(CACHE, "rec_" + self.id))
            if self.record:
                threading.Thread(target=self.record_loop, daemon=True).start()
            self.state = "지켜보는 중"
            ths = [threading.Thread(target=self.vision_loop, daemon=True)]
            if need_a:
                ths.append(threading.Thread(target=self.audio_loop, daemon=True))
            for t in ths:
                t.start()
            last_hold = 0.0
            while not self.stop_ev.wait(2):
                if self.stop_after and time.time() - self.started > self.stop_after:  # 정한 시간만큼 하고 멈춤
                    log("지켜보기 정한 시간 끝", self.id)
                    break
                rc = getattr(self.feed, "rec", None)
                if rc and rc.ended:  # 영상이 끝남 (재생이 오래 멈춤)
                    self.rec_note = "영상이 끝나 저절로 멈춤"
                    break
                if ":37861/" in self.src and time.time() - last_hold > 60:  # TubeDeck 이 중계하므로 꺼지지 않게
                    last_hold = time.time()
                    try:
                        urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:37861/api/mcp/hold", b"", method="POST"), timeout=5).close()
                    except Exception:
                        pass
                if self.feed.ended:
                    self.state = "방송이 끝났거나 끊김" + (" (" + self.feed.err[:120] + ")" if self.feed.err else "")
                    break
                if time.time() - self.started > self.hours * 3600:
                    self.state = "정한 시간(%g시간)이 지나 멈춤" % self.hours
                    break
        except Exception as e:
            self.state, self.err = "오류", friendly(e)
            log("watch 오류", repr(e), traceback.format_exc())
        finally:
            self.stop_ev.set()
            last = self.state
            rec = getattr(self.feed, "rec", None) if self.feed else None
            if rec:
                self.state = "녹화 파일 마무리 중"
            if self.feed:
                self.feed.close()
            if self.recorder:
                self.recorder.close()
            if rec:
                try:
                    if rec.t0_orig:
                        self.rec_vt0 = self.vt(rec.t0_orig)
                    segs = [(rec.rec_time(w0), sp) for w0, _, sp in self.spd]
                    out = self.record_to or os.path.join(self.out_dir, "녹화.mp4")
                    self.video_path = rec_finish(rec, out, segs)
                    if rec.region_lost:
                        self.rec_note = ((getattr(self, "rec_note", None) or "") + " · 창 크기가 바뀌어 고른 영역 대신 창 전체").strip(" ·")
                    elif rec.resized and rec.autocrop:
                        self.rec_note = ((getattr(self, "rec_note", None) or "") + " · 창 크기가 바뀌어 창 전체를 남김").strip(" ·")
                except Exception as e:
                    self.rec_err = friendly(e)
                    log("녹화 마무리 실패", repr(e), traceback.format_exc())
                self.state = last if last not in ("지켜보는 중", "멈춤") else "멈춤"
            if self.state in ("지켜보는 중", "녹화 파일 마무리 중"):
                self.state = "멈춤"

    def stop(self):
        self.stop_ev.set()
        if not getattr(getattr(self, "feed", None), "rec", None):
            self.state = "멈춤"

    # ---- 그림 ----
    def vision_loop(self):
        import numpy as np
        last_n, prev_small = -1, None
        vc = [c for c in self.conds if c["type"] in VISION]
        tracker = KeyTracker() if self.lecture else None
        while not self.stop_ev.wait(self.interval if not tracker else min(self.interval, 1.0)):
            im, n, ft = self.feed.latest()
            if im is None or n == last_n:
                continue
            last_n = n
            self.vis_n += 1
            if tracker:
                for tt, ii in tracker.feed(ft - self.started, im):
                    self.save_slide(tt, ii)
            small = np.asarray(im.resize((64, 36)).convert("L"), dtype=np.float32)
            changed = prev_small is None or float(np.abs(small - prev_small).mean()) > 3.0
            prev_small = small
            for c in vc:
                try:
                    self.eval_vision(c, im, n, changed)
                    c.pop("error", None)
                except Exception as e:
                    c["error"] = friendly(e)
                    log("watch 조건 오류", c["id"], repr(e), traceback.format_exc())

    def eval_vision(self, c, im, n, changed):
        t = c["type"]
        hit, score, boxes, extra = False, 0.0, [], ""
        if t == "face":
            fs = faces_with_vecs(im, 0.5, int(c.get("min_size") or 20))
            for f in fs:
                s = max(float(f["vec"] @ v) for v in c["_vecs"])
                if s > score:
                    score = s
                if s >= c["threshold"]:
                    boxes.append((f["box"], "%s %.2f" % (c.get("name") or "얼굴", s)))
            hit = bool(boxes)
        elif t == "scene":
            score = float(siglip_probs(im, [c["text"]])[0])
            hit = score >= c["threshold"]
        elif t == "object":
            objs = [o for o in detect_objects(im, [c["text"]], c["threshold"])]
            score = max([o["score"] for o in objs] or [0.0])
            boxes = [(o["box"], "%s %.2f" % (o["label"], o["score"])) for o in objs]
            extra = "%d개" % len(objs)
            hit = len(objs) >= int(c["count"])
        elif t == "text":
            if changed or time.time() - self.ocr_t > 20:
                if self.ocr_n != n:
                    self.ocr_text, self.ocr_t, self.ocr_n = ocr(im), time.time(), n
            nt = norm_txt(self.ocr_text)
            found = [w for w in c["_words"] if w in nt]
            score = 1.0 if found else 0.0
            hit = bool(found)
            if hit:
                extra = "화면 글자: " + self.ocr_text.replace("\n", " / ")[:200]
        elif t == "ask":
            if c.get("_last") is not None and (not changed or time.time() - c.get("_t", 0) < max(6, self.interval)):
                return  # 같은 화면이거나 방금 물어봄
            score = ask_yes(im, c["question"])
            c["_last"], c["_t"] = score, time.time()
            hit = score >= c["threshold"]
        self.judge(c, hit, score, im, boxes, extra)

    def record_loop(self):
        """소리를 16kHz FLAC 으로 계속 저장 (1시간 ≈ 50~80MB)"""
        import soundfile as sf
        os.makedirs(self.out_dir, exist_ok=True)
        self.rec_path = os.path.join(self.out_dir, "녹음.flac")
        n0 = self.feed.audio_n if self.feed else 0
        with sf.SoundFile(self.rec_path, "w", samplerate=16000, channels=1, format="FLAC") as f:
            while not self.stop_ev.wait(1.0):
                n0, a48 = self.feed.audio_from(n0)
                if len(a48):
                    if self.rec_start is None:
                        self.rec_start = time.time() - len(a48) / 48000.0
                    f.write(to16k(a48))
            n0, a48 = self.feed.audio_from(n0)
            if len(a48):
                f.write(to16k(a48))

    def save_slide(self, t, im):
        d = os.path.join(self.out_dir, "판서·화면")
        os.makedirs(d, exist_ok=True)
        n = len(self.slides) + 1
        p = os.path.join(d, "%03d_%s.jpg" % (n, time.strftime("%H%M%S", time.localtime(self.started + t))))
        im.save(p, quality=88)
        self.slides.append({"n": n, "t": round(self.vt(self.started + t), 1), "path": p, "ocr": None})

    # ---- 소리 ----
    def audio_loop(self):
        import numpy as np
        seg = Segmenter(16000)
        n0 = 0
        last_ast, last_clap = 0.0, 0.0
        ac = [c for c in self.conds if c["type"] == "sound"]
        sc = [c for c in self.conds if c["type"] == "speech"]
        q = queue.Queue()

        def asr_worker():
            ctx = []
            while not self.stop_ev.is_set():
                try:
                    t0, t1, a, wall = q.get(timeout=1)
                except queue.Empty:
                    continue
                if q.qsize() > 6:  # 너무 밀리면 오래된 것 건너뜀
                    continue
                try:
                    txt = asr_live(a, self.lang)
                except Exception as e:
                    log("watch 받아 적기 오류", repr(e))
                    continue
                if not txt:
                    continue
                self.lines.append((wall, txt))
                if len(self.lines) > 5000:
                    self.lines = self.lines[-4000:]
                nt = norm_txt(txt)
                for c in sc:
                    found = [w for w in c["_words"] if w in nt]
                    self.judge(c, bool(found), 1.0 if found else 0.0, None, [], "말: " + txt, audio_sec=max(8.0, t1 - t0 + 2))
        if self.transcript or sc:
            threading.Thread(target=asr_worker, daemon=True).start()
        while not self.stop_ev.wait(0.5):
            n0, a48 = self.feed.audio_from(n0)
            if len(a48) and (self.transcript or sc):
                a16 = to16k(a48)
                for t0, t1, a in seg.push(a16, time.time()):
                    q.put((t0, t1, a, t0))
            now = time.time()
            try:
                if any(not c.get("query") for c in ac) and now - last_ast >= 2:
                    last_ast = now
                    x = self.feed.last_audio(2.0)
                    if len(x) >= 48000:
                        pr = ast_probs(to16k(x))
                        for c in ac:
                            if c.get("query"):
                                continue
                            s = max(pr.get(l, 0.0) for l in c["_labels"])
                            self.judge(c, s >= c["threshold"], s, None, [], "소리: %s %.2f" % (c["_labels"][0], s), audio_sec=8)
                if any(c.get("query") for c in ac) and now - last_clap >= 2:
                    last_clap = now
                    x = self.feed.last_audio(4.0)
                    if len(x) >= 96000:
                        v = clap_audio_vec(x)
                        for c in ac:
                            if c.get("query"):
                                s = float(v @ c["_vec"])
                                self.judge(c, s >= c["threshold"], s, None, [], "소리: %s %.2f" % (c["query"], s), audio_sec=8)
            except Exception as e:
                log("watch 소리 오류", repr(e), traceback.format_exc())
                time.sleep(2)

    # ---- 판단 → 저장·알림 ----
    def judge(self, c, hit, score, im, boxes, extra, audio_sec=0):
        cid = c["id"]
        self.best[cid] = max(self.best.get(cid, 0.0), float(score))
        c["_score"] = round(float(score), 3)
        if not hit:
            self.hits[cid] = 0
            return
        self.hits[cid] += 1
        if self.hits[cid] < int(c.get("min_hits") or 1):
            return
        now = time.time()
        if now - self.last_fire[cid] < float(c.get("cooldown") or self.cooldown):
            return
        self.last_fire[cid] = now
        self.fire(c, score, im, boxes, extra, audio_sec)

    def fire(self, c, score, im, boxes, extra, audio_sec):
        from PIL import ImageDraw
        os.makedirs(self.out_dir, exist_ok=True)
        if im is None:
            im = self.feed.latest()[0] if self.feed else None
        stamp = time.strftime("%Y%m%d_%H%M%S")
        base = os.path.join(self.out_dir, "%s_%s" % (stamp, safe_name(c["label"])[:30]))
        img_path, wav_path = None, None
        if im is not None:
            im = im.copy()
            d = ImageDraw.Draw(im)
            for box, lab in boxes:
                d.rectangle(box, outline=(255, 40, 40), width=4)
                d.text((box[0] + 4, max(0, box[1] - 22)), lab, fill=(255, 255, 0), font=ui_font(20))
            img_path = base + ".jpg"
            im.save(img_path, quality=92)
        if audio_sec and self.feed:
            try:
                import soundfile as sf
                a = self.feed.last_audio(audio_sec)
                if len(a):
                    wav_path = base + ".wav"
                    sf.write(wav_path, a, 48000)
            except Exception as e:
                log("소리 저장 실패", e)
        at = self.vt(time.time() - (audio_sec / 2.0 if audio_sec else 0))
        ev = {"i": len(self.events), "time": time.strftime("%Y-%m-%d %H:%M:%S"), "at": round(at, 1), "at_text": "%d:%02d:%02d" % (at // 3600, at // 60 % 60, at % 60),
              "cond": c["id"], "type": c["type"], "label": c["label"],
              "score": round(float(score), 3), "image": img_path, "audio": wav_path, "info": extra}
        self.events.append(ev)
        if self.clip_sec and self.feed:
            ev["clip"] = "만드는 중"
            threading.Thread(target=self.make_clip, args=(ev, time.time(), base + ".mp4"), daemon=True).start()
        if self.notify:
            notify("%s: %s" % (self.name, c["label"]), (extra or "조건이 맞았습니다") + " (점수 %.2f)" % score, img_path)

    def make_clip(self, ev, t, out):
        half = self.clip_sec / 2.0
        try:
            if self.recorder:
                ev["clip"] = self.recorder.clip(t, half, half, out)
            elif hasattr(self.feed, "ring"):
                ev["clip"] = ring_clip(self.feed, t, half, half, out)
            else:
                ev["clip"] = None
        except Exception as e:
            ev["clip"] = None
            ev["clip_error"] = friendly(e)
            log("순간 영상 실패", repr(e))

    def view(self):
        return {"id": self.id, "name": self.name, "title": self.title, "vid": self.vid, "state": self.state, "error": self.err,
                "started": time.strftime("%Y-%m-%d %H:%M", time.localtime(self.started)), "events": len(self.events),
                "last_event": self.events[-1] if self.events else None, "folder": self.out_dir, "transcript_lines": len(self.lines),
                "frames_checked": self.vis_n, "lecture_captures": len(self.slides) if self.lecture else None,
                "clip_seconds": self.clip_sec or None, "recording": self.rec_path,
                "speed": self.speed, "video_now": round(self.vt(time.time()), 1) if not self.stop_ev.is_set() else None,
                "video_file": self.video_path, "video_starts_at": self.rec_vt0, "video_error": self.rec_err or None,
                "video_paused": bool(self.feed is not None and getattr(self.feed, "rec", None) and self.feed.rec.paused and not self.stop_ev.is_set()),
                "video_note": getattr(self, "rec_note", None),
                "video_waiting": bool(self.feed is not None and getattr(self.feed, "rec", None) and self.feed.rec.armed and not self.stop_ev.is_set()),
                "video_warning": (self.feed.rec.warn() or None) if self.feed is not None and getattr(self.feed, "rec", None) and not self.stop_ev.is_set() else None,
                "video_recording": round(self.feed.rec.seconds()) if self.feed is not None and getattr(self.feed, "rec", None) and not self.stop_ev.is_set() else None,
                "conditions": [{"id": c["id"], "type": c["type"], "label": c["label"], "threshold": c.get("threshold"), "now": c.get("_score"),
                                "best": round(self.best.get(c["id"], 0.0), 3), "warn": c.get("warn"), "error": c.get("error")} for c in self.conds]}


def _blank():
    from PIL import Image
    return Image.new("RGB", (64, 64), (128, 128, 128))


def watch_start(q, b):
    if b.get("window"):  # 다른 프로그램 창 (screen.py)
        src, w = screen_src(b["window"])
        if w["minimized"]:
            raise RuntimeError("'%s' 창이 최소화돼 있습니다. 창을 열어 두세요 (다른 창에 가려지는 건 괜찮음)" % w["title"])
        b = dict(b, src=src, live=True, title=w["title"])
    if not b.get("src"):
        return 400, {"error": "src 가 필요합니다"}
    for w in WATCHES.values():
        if w.src == b["src"] and not w.stop_ev.is_set() and w.name == safe_name(b.get("name") or b.get("title") or "지켜보기"):
            return 200, {"id": w.id, "note": "이미 같은 지켜보기가 돌고 있습니다"}
    w = Watch(b)
    WATCHES[w.id] = w
    return 200, {"id": w.id, "folder": w.out_dir}


def watch_list(q):
    return 200, {"watches": [w.view() for w in WATCHES.values()]}


def watch_get(q):
    w = WATCHES.get(q.get("id", ""))
    if not w:
        alive = [x for x in WATCHES.values() if not x.stop_ev.is_set()]
        if not q.get("id") and (len(alive) == 1 or len(WATCHES) == 1):
            w = alive[0] if alive else list(WATCHES.values())[0]
        else:
            raise RuntimeError("그런 지켜보기가 없습니다 (AI 도우미가 다시 켜졌으면 다시 시작해야 함)")
    return w


def watch_stop(q, b):
    ids = list(WATCHES) if (b.get("id") or q.get("id")) in ("all", None, "") else [b.get("id") or q.get("id")]
    if len(ids) == 1 and ids[0] not in WATCHES:
        raise RuntimeError("그런 지켜보기가 없습니다")
    out = []
    for i in ids:
        w = WATCHES.get(i)  # 기록(받아 적은 말·캡처)은 6시간 남김 (강의노트 재료로)
        if w and not w.stop_ev.is_set():
            w.stop()
            out.append({"id": i, "name": w.name, "events": len(w.events), "folder": w.out_dir})
    return 200, {"stopped": out}


def watch_events(q):
    w = watch_get(q)
    since = int(q.get("since") or 0)
    return 200, {"id": w.id, "name": w.name, "state": w.state, "events": w.events[since:], "next": len(w.events)}


def watch_transcript(q):
    w = watch_get(q)
    mins = float(q.get("minutes") or 10)
    t0 = time.time() - mins * 60
    lines = [(t, s) for t, s in w.lines if t >= t0]

    def stamp(t):
        if w.timed():  # 빠르게 틀었거나 중간부터: 원래 영상 위치
            v = w.vt(t)
            return "영상 %d:%02d:%02d" % (v // 3600, v // 60 % 60, v % 60)
        return time.strftime("%H:%M:%S", time.localtime(t))
    return 200, {"id": w.id, "name": w.name, "minutes": mins, "lines": ["[%s] %s" % (stamp(t), s) for t, s in lines]}


def watch_speed(q, b):
    w = watch_get({"id": b.get("id") or q.get("id", "")})
    w.set_speed(float(b.get("speed") or 1), b.get("at"))
    return 200, {"id": w.id, "speed": w.speed, "video_now": round(w.vt(time.time()), 1)}


def watch_frame(q):
    w = watch_get(q)
    im = w.feed.latest()[0] if w.feed else None
    if im is None:
        raise RuntimeError("아직 화면을 받지 못했습니다")
    p = os.path.join(CACHE, "watch_now_%s.jpg" % w.id)
    im.save(p, quality=90)
    return 200, {"path": p, "time": time.strftime("%H:%M:%S", time.localtime(w.feed.latest()[2]))}


# ---------------- 통역 (TubeDeck 창의 자막·음성) ----------------

SESS = {}


class Interp:
    """mode: stream(창이 소리를 보냄, 생방송) · ahead(영상 주소를 앞서 읽음, 시각이 정확) · script(주어진 글만 읽음: 해설)"""

    def __init__(self, a):
        self.id = uuid.uuid4().hex[:10]
        self.mode = a.get("mode") or "stream"
        self.src = a.get("src")
        self.from_lang = a.get("from") or None
        self.to = a.get("to") if a.get("to") is not None else "ko"
        self.voice = bool(a.get("voice"))
        self.voice_name = a.get("voice_name") or None
        self.speed = float(a.get("speed") or 1.1)
        self.segs, self.ctx = [], []
        self.seq = 0  # 자막 번호 (늘 커짐: 창은 이 번호부터 받아 감)
        self.pos, self.last_pull, self.latest_t = float(a.get("start") or 0), time.time(), 0.0
        self.state, self.err = "준비 중", ""
        self.q = queue.Queue()
        self.gen = 0
        self.stop_ev = threading.Event()
        self.seg = Segmenter(16000, min_len=1.0, max_len=10.0, pause=0.4)
        self.lock = threading.Lock()
        threading.Thread(target=self.worker, daemon=True).start()
        if self.mode == "ahead":
            threading.Thread(target=self.reader, daemon=True).start()
        if self.mode == "script":
            for s in a.get("segments") or []:
                self.q.put(("script", float(s.get("at") or 0), s.get("text") or "", self.gen))

    def push(self, raw, t):
        import numpy as np
        x = np.frombuffer(raw[: len(raw) - len(raw) % 2], dtype="<i2").astype(np.float32) / 32768.0
        self.latest_t = t
        with self.lock:
            for t0, t1, a in self.seg.push(x, t):
                self.q.put(("audio", t0, (t1, a), self.gen))

    def reader(self):
        """ahead: 지금 보는 곳보다 앞서 읽어 미리 받아 적고 번역 (90초 앞까지)"""
        gen_it, covered, start = None, 0.0, -1.0
        while not self.stop_ev.is_set():
            pos = self.pos
            if gen_it is None or pos < start - 2 or pos > covered + 20:
                with self.lock:
                    self.gen += 1
                    start = covered = max(0.0, pos - 1)
                    self.seg.reset(covered)
                gen_it = audio_stream(self.src, 16000, 5.0, start=covered)
            if covered > pos + 90:
                time.sleep(0.5)
                continue
            try:
                blk = next(gen_it)
            except StopIteration:
                with self.lock:
                    for t0, t1, a in self.seg.flush():
                        self.q.put(("audio", t0, (t1, a), self.gen))
                self.state = "끝까지 읽음"
                while not self.stop_ev.is_set() and start - 2 <= self.pos <= covered + 20:
                    time.sleep(0.5)
                gen_it = None
                continue
            except Exception as e:
                self.err = friendly(e)
                time.sleep(2)
                gen_it = None
                continue
            covered += len(blk) / 16000.0
            with self.lock:
                for t0, t1, a in self.seg.push(blk, covered):
                    self.q.put(("audio", t0, (t1, a), self.gen))

    def worker(self):
        self.state = "듣는 중"
        while not self.stop_ev.is_set():
            try:
                kind, t0, payload, gen = self.q.get(timeout=1)
            except queue.Empty:
                continue
            if gen != self.gen:
                continue
            try:
                if kind == "script":
                    text, src_text, t1 = payload, "", t0 + 2
                else:
                    t1, a = payload
                    if self.mode == "stream" and self.latest_t - t1 > 25 and self.q.qsize() > 2:
                        continue  # 너무 밀림: 건너뜀
                    if "whisper@live" not in LOADED:
                        self.state = "받아 적기 모델을 올리는 중 (처음 한 번, 10~30초)"
                    src_text = asr_live(a, self.from_lang)
                    if not src_text:
                        self.state = "듣는 중"
                        continue
                    if not self.to or script_of(src_text) == self.to:
                        text = src_text
                    else:
                        if "llm" not in LOADED:
                            self.state = "번역 모델을 올리는 중 (처음 한 번, 1~2분) — 그동안은 원문 자막"
                            with self.lock:  # 기다리는 동안 원문이라도 보여 줌
                                self.segs.append({"i": self.seq, "start": round(t0, 2), "end": round(t1, 2),
                                                  "src": src_text, "text": src_text, "g": self.gen, "pending": True})
                                self.seq += 1
                        try:
                            text = translate(src_text, self.to, self.ctx)
                        except Exception as e:
                            self.err = "번역 모델 오류: " + friendly(e)
                            log("번역 실패", repr(e))
                            text = src_text
                    self.state = "듣는 중"
                    self.ctx.append(src_text)
                    self.ctx = self.ctx[-6:]
                seg = {"i": len(self.segs), "start": round(t0, 2), "end": round(t1, 2), "src": src_text, "text": text}
                if self.voice and text and not (self.mode == "stream" and self.latest_t - t1 > 20):
                    if "tts" not in LOADED:
                        self.state = "음성 모델을 올리는 중 (처음 한 번, 20~40초)"
                    try:
                        p = tts_say(text, self.voice_name, self.to or script_of(text) or "ko", self.speed)
                        seg["audio"] = "/tts?f=" + os.path.basename(p)
                        seg["adur"] = round(wav_dur(p), 2)
                        if kind == "script":
                            seg["end"] = round(t0 + seg["adur"], 2)
                    except Exception as e:
                        self.err = "음성: " + friendly(e)
                        log("통역 음성 오류", repr(e), traceback.format_exc())
                    self.state = "듣는 중"
                with self.lock:
                    if gen == self.gen:
                        seg["g"] = gen
                        self.segs = [s for s in self.segs if not (s.get("pending") and abs(s["start"] - seg["start"]) < 0.01)]
                        if self.mode == "ahead":  # 되감아 다시 읽은 구간: 겹치는 옛 자막 지움 (창도 같은 규칙으로 지움)
                            self.segs = [s for s in self.segs if not (s.get("g") != gen and s["start"] < seg["end"] and s["end"] > seg["start"])]
                        seg["i"] = self.seq
                        self.seq += 1
                        self.segs.append(seg)
                        if len(self.segs) > 3000:
                            self.segs = self.segs[-2000:]
                self.err = ""
            except Exception as e:
                self.err = friendly(e)
                log("통역 오류", repr(e), traceback.format_exc())
                time.sleep(1)

    def view(self, since):
        with self.lock:
            segs = [s for s in self.segs if s["i"] >= since]
        return {"id": self.id, "state": self.state, "error": self.err, "segs": segs, "next": self.seq,
                "queue": self.q.qsize()}


def live_start(q, b):
    if b.get("mode") == "ahead" and not b.get("src"):
        return 400, {"error": "ahead 는 src 가 필요합니다"}
    for k, s in list(SESS.items()):  # 창 하나에 하나만
        if b.get("owner") and s.__dict__.get("owner") == b.get("owner"):
            s.stop_ev.set()
            SESS.pop(k, None)
    s = Interp(b)
    s.owner = b.get("owner")
    SESS[s.id] = s
    return 200, {"id": s.id}


def live_sess(q):
    s = SESS.get(q.get("sid", ""))
    if not s:
        raise RuntimeError("통역이 끝났습니다 (다시 켜 주세요)")
    s.last_pull = time.time()
    return s


def live_push(h, q, raw):
    try:
        s = live_sess(q)
        s.push(raw, float(q.get("t") or 0))
        h.send(200, {"ok": True, "queue": s.q.qsize()})
    except Exception as e:
        h.send(404, {"error": str(e)})


def live_pull(q):
    s = live_sess(q)
    if q.get("pos"):
        s.pos = float(q["pos"])
    return 200, s.view(int(q.get("since") or 0))


def live_stop(q, b):
    s = SESS.pop(q.get("sid") or b.get("sid") or "", None)
    if s:
        s.stop_ev.set()
    return 200, {"ok": True}


def live_list(q):
    return 200, {"sessions": [{"id": s.id, "mode": s.mode, "to": s.to, "voice": s.voice, "state": s.state, "segs": len(s.segs), "error": s.err,
                               "idle": round(time.time() - s.last_pull)} for s in SESS.values()]}


def tts_file(h, q, raw):
    f = q.get("f", "")
    p = os.path.join(TTS_DIR, f)
    if not re.fullmatch(r"[0-9a-f]{20}\.wav", f) or not os.path.exists(p):
        return h.send(404, {"error": "없음"})
    h.send_bytes(200, open(p, "rb").read(), "audio/wav")


def sess_janitor():
    while True:
        time.sleep(10)
        for k, s in list(SESS.items()):
            if time.time() - s.last_pull > 45:
                s.stop_ev.set()
                SESS.pop(k, None)
                log("통역 끝 (창이 더 묻지 않음)", k)
        for k, w in list(WATCHES.items()):
            if w.stop_ev.is_set() and time.time() - w.started > 60:
                # 끝난 지켜보기는 기록만 1시간 남김
                if not hasattr(w, "ended_at"):
                    w.ended_at = time.time()
                elif time.time() - w.ended_at > 6 * 3600:
                    WATCHES.pop(k, None)


threading.Thread(target=sess_janitor, daemon=True).start()
BUSY_HOOKS.append(lambda: any(not w.stop_ev.is_set() for w in WATCHES.values()) or bool(SESS))


# ---------------- 일감: 생방송 최근 몇 분 받아 적기 · 음성 만들기 · 목소리 ----------------

def hls_back_index(url, seconds):
    """생방송 재생 목록에서 seconds 만큼 거슬러 가려면 몇 조각 앞에서 시작할지"""
    try:
        txt = urllib.request.urlopen(url, timeout=20).read().decode("utf-8", "ignore")
        if "#EXT-X-STREAM-INF" in txt:  # 여러 화질 목록이면 첫 번째로
            for line in txt.splitlines():
                if line and not line.startswith("#"):
                    from urllib.parse import urljoin
                    txt = urllib.request.urlopen(urljoin(url, line), timeout=20).read().decode("utf-8", "ignore")
                    break
        durs = [float(x) for x in re.findall(r"#EXTINF:([\d.]+)", txt)]
        if not durs:
            return 3, 0.0
        k, acc = 0, 0.0
        for d in reversed(durs):
            k += 1
            acc += d
            if acc >= seconds:
                break
        return k, acc
    except Exception as e:
        log("hls 목록 읽기 실패", e)
        return 3, 0.0


def task_live_tail(j, a):
    import numpy as np
    src, sec = a["src"], float(a.get("seconds") or 180)
    k, avail = hls_back_index(src, sec)
    prog(j, 0.05, "생방송 최근 소리 받는 중 (약 %d초)" % min(sec, avail or sec))
    cmd = [ffmpeg(), "-hide_banner", "-loglevel", "error", "-rw_timeout", "30000000", "-live_start_index", str(-k), "-i", src,
           "-t", "%.1f" % min(sec, avail + 3 if avail else sec), "-vn", "-ac", "1", "-ar", "16000", "-f", "f32le", "pipe:1"]
    p = subprocess.run(cmd, capture_output=True, timeout=sec + 120, creationflags=NOWIN)
    audio = np.frombuffer(p.stdout[: len(p.stdout) - len(p.stdout) % 4], dtype=np.float32)
    if len(audio) < 16000:
        raise RuntimeError("생방송 소리를 받지 못했습니다: " + p.stderr.decode("utf-8", "ignore")[-300:])
    dur = len(audio) / 16000
    seg = Segmenter(16000, min_len=2.0, max_len=20.0, pause=0.5)
    chunks = seg.push(audio, dur) + seg.flush()
    out = []
    for i, (t0, t1, x) in enumerate(chunks):
        prog(j, 0.2 + 0.75 * i / max(1, len(chunks)), "받아 적는 중 %d/%d" % (i + 1, len(chunks)))
        txt = asr_live(x, a.get("lang"))
        if txt:
            out.append({"start": round(t0 - dur, 1), "end": round(t1 - dur, 1), "text": txt})
    return {"seconds": round(dur, 1), "note": "시각은 지금 기준 몇 초 전(-)", "segments": out}


def task_tts(j, a):
    prog(j, 0.1, "음성 만드는 중 (처음엔 모델 약 2GB 받음)")
    p = tts_say(a["text"], a.get("voice"), a.get("lang") or "ko", float(a.get("speed") or 1.0))
    out = a.get("out")
    if out:
        os.makedirs(os.path.dirname(out) or ".", exist_ok=True)
        if out.lower().endswith(".wav"):
            shutil.copyfile(p, out)
        else:
            subprocess.run([ffmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", p, "-b:a", "192k", out], creationflags=NOWIN, timeout=120)
        p = out
    return {"path": p, "seconds": round(wav_dur(p), 2)}


def task_voice(j, a):
    act = a.get("action") or "list"
    if act == "fetch":  # 학습 목소리 받기 (트레이 음성 명령이 기본 목소리를 미리 받음)
        name = voice_fetch(a.get("id") or a.get("name") or "8523", j)
        return {"name": name, "trained": True}
    if act == "add":
        r = voice_add(a.get("name"), a.get("path"), float(a.get("start") or 0), float(a.get("length") or 40))
        prog(j, 0.5, "목소리 시험 중")
        try:
            t = tts_say("안녕하세요. 이 목소리로 읽어 드릴게요.", r["name"], "ko", 1.0)
            r["sample"] = t
        except Exception as e:
            r["warn"] = "시험 읽기 실패: " + friendly(e)
        return r
    if act == "remove":
        p = os.path.join(VOICES, safe_name(a.get("name")) + ".wav")
        pj = p[:-4] + ".json"
        if os.path.exists(pj):  # 학습시킨 목소리: voices 폴더 안의 모델 파일도 지움 (밖에 둔 파일은 그대로)
            vm = voice_model(a.get("name"))
            ck = vm and os.path.abspath(vm["checkpoint"])
            if ck and os.path.dirname(ck) == os.path.abspath(VOICES):
                unload("tts@" + safe_name(a.get("name")))  # 올라가 있으면 내리고 (Windows 는 열린 파일을 못 지움)
                os.remove(ck)
            os.remove(pj)
        if os.path.exists(p):
            os.remove(p)
            return {"removed": a.get("name")}
        raise RuntimeError("그런 목소리가 없습니다")
    return voice_list()


def task_look(j, a):
    """그림 한 장에 대해 묻기·글자 읽기·물건 찾기 (지켜보기 조건 시험용으로도)"""
    im = open_image(a["path"]).convert("RGB")
    what = a.get("what") or "describe"
    if what == "ocr":
        return {"text": ocr(im)}
    if what == "ask":
        return {"question": a["question"], "yes": round(ask_yes(im, a["question"]), 3)}
    if what == "objects":
        return {"objects": detect_objects(im, a.get("labels") or [a.get("text") or "person"], float(a.get("threshold") or 0.35))}
    if what == "scene":
        ts = a.get("texts") or [a.get("text")]
        return {"scores": {t: round(float(s), 4) for t, s in zip(ts, siglip_probs(im, ts))}}
    if what == "faces":
        fs = faces_with_vecs(im, 0.5, 12)
        res = [{"box": [round(v) for v in f["box"]], "score": round(f["score"], 2)} for f in fs]
        if a.get("photos"):
            vecs, bad = ref_face_vecs(a["photos"])
            for r_, f in zip(res, fs):
                r_["match"] = round(max(float(f["vec"] @ v) for v in vecs), 3)
        return {"faces": res}
    return {"text": describe(im, a.get("question"))}


TASKS.update({"live_tail": task_live_tail, "tts": task_tts, "voice": task_voice, "look": task_look})
GET_ROUTES.update({"/watch/list": watch_list, "/watch/events": watch_events, "/watch/transcript": watch_transcript, "/watch/frame": watch_frame,
                   "/live/pull": live_pull, "/live/list": live_list})
POST_ROUTES.update({"/watch/start": watch_start, "/watch/stop": watch_stop, "/watch/speed": watch_speed, "/live/start": live_start, "/live/stop": live_stop})
def voice_asr(h, q, raw):
    """트레이 음성 명령: 마이크로 받은 말(16kHz 모노 16비트 PCM 그대로) → 글. 일감 줄을 거치지 않음 (다른 일이 돌아도 바로)"""
    import numpy as np
    try:
        a = np.frombuffer(raw[: len(raw) // 2 * 2], dtype="<i2").astype(np.float32) / 32768.0
        t0 = time.time()
        text = asr_live(a, q.get("lang") or "ko") if len(a) >= 8000 else ""
        if not q.get("quiet"):  # 이름 듣기(quiet=1): 방 안의 말은 기록에 남기지 않음
            log("음성 명령 받아 적기", round(len(a) / 16000, 1), "초 →", round(time.time() - t0, 2), "초:", text)
        return h.send(200, {"text": text})
    except Exception as e:
        log("음성 명령 받아 적기 실패", repr(e), traceback.format_exc())
        return h.send(500, {"error": friendly(e)})


def voice_say(q, b):
    """트레이 음성 명령의 대답 읽기: {text, voice} → {path} (일감 줄을 거치지 않음, 같은 글은 다시 만들지 않음)"""
    t0 = time.time()
    p = tts_say(b.get("text") or "", b.get("voice") or None, b.get("lang") or "ko", float(b.get("speed") or 1.0))
    log("음성 명령 대답", round(time.time() - t0, 2), "초:", (b.get("text") or "")[:40])
    return 200, {"path": p}


_VWARM = threading.Lock()


def voice_hold(q):
    """트레이가 이름 부르기를 듣는 동안 1분마다: 도우미가 30분 뒤 저절로 끝나지 않게, warm=1 이면 받아 적기 모델을 올려 둠"""
    LAST_ACTIVE[0] = time.time()
    if q.get("warm") and not FAKE and _VWARM.acquire(blocking=False):
        def warm():
            try:
                get_model("whisper@live", load_whisper_live, heavy=False)  # 올라가 있으면 쓴 시각만 새로 (5분 뒤 내리지 않게)
            except Exception as e:
                log("받아 적기 모델 미리 올리기 실패", repr(e))
            finally:
                _VWARM.release()
        threading.Thread(target=warm, daemon=True).start()
    return 200, {"ok": True}


GET_ROUTES.update({"/voice/hold": voice_hold})
POST_ROUTES.update({"/voice/say": voice_say})
RAW_ROUTES.update({"/live/push": live_push, "/tts": tts_file, "/voice/asr": voice_asr})


def _warm_llm():
    from huggingface_hub import snapshot_download
    snapshot_download(LLM_CHOICES[0][0])


def _warm_hf(key):
    def f():
        from huggingface_hub import snapshot_download
        snapshot_download(MODELS[key])
    return f


WARM_EXTRA.update({"llm": _warm_llm, "tts": _warm_hf("xtts"), "dino": _warm_hf("dino"), "arcface": lambda: load_arcface() and None})
