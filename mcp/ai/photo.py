# MineMedia AI 도우미 — 사진 복원·정리 (server.py 이름 공간에서 실행됨)
#   upscale: Real-ESRGAN x4plus (있는 그대로 또렷하게 키움, 얼굴·글자를 지어내지 않음)
#   restore·colorize: Qwen-Image-Edit 로 낡은 사진 복원(긁힘·얼룩·흐림)·흑백 사진 색 입히기 — 생성 모델이라 얼굴이 조금 달라질 수 있음
#   organize: 폴더의 중복·흐린 사진, 같은 사람끼리, 날짜·장소별 → 보고서와 묶음 그림 (옮기기·복사는 확인 뒤에만, 지우지 않음)

MODELS.update({"esrgan": "https://github.com/xinntao/Real-ESRGAN/releases/download/v0.1.0/RealESRGAN_x4plus.pth"})
PHOTO_EXT = (".jpg", ".jpeg", ".png", ".webp", ".bmp", ".tif", ".tiff", ".heic", ".heif", ".jfif")


# ---------------- 확대 (Real-ESRGAN) ----------------

def _rrdb_net():
    import torch
    from torch import nn
    F = nn.functional

    class RDB(nn.Module):
        def __init__(self, nf=64, gc=32):
            super().__init__()
            self.conv1 = nn.Conv2d(nf, gc, 3, 1, 1)
            self.conv2 = nn.Conv2d(nf + gc, gc, 3, 1, 1)
            self.conv3 = nn.Conv2d(nf + 2 * gc, gc, 3, 1, 1)
            self.conv4 = nn.Conv2d(nf + 3 * gc, gc, 3, 1, 1)
            self.conv5 = nn.Conv2d(nf + 4 * gc, nf, 3, 1, 1)
            self.lrelu = nn.LeakyReLU(0.2, True)

        def forward(self, x):
            x1 = self.lrelu(self.conv1(x))
            x2 = self.lrelu(self.conv2(torch.cat((x, x1), 1)))
            x3 = self.lrelu(self.conv3(torch.cat((x, x1, x2), 1)))
            x4 = self.lrelu(self.conv4(torch.cat((x, x1, x2, x3), 1)))
            x5 = self.conv5(torch.cat((x, x1, x2, x3, x4), 1))
            return x5 * 0.2 + x

    class RRDB(nn.Module):
        def __init__(self, nf, gc=32):
            super().__init__()
            self.rdb1, self.rdb2, self.rdb3 = RDB(nf, gc), RDB(nf, gc), RDB(nf, gc)

        def forward(self, x):
            return self.rdb3(self.rdb2(self.rdb1(x))) * 0.2 + x

    class RRDBNet(nn.Module):
        def __init__(self, nf=64, nb=23, gc=32):
            super().__init__()
            self.conv_first = nn.Conv2d(3, nf, 3, 1, 1)
            self.body = nn.Sequential(*[RRDB(nf, gc) for _ in range(nb)])
            self.conv_body = nn.Conv2d(nf, nf, 3, 1, 1)
            self.conv_up1 = nn.Conv2d(nf, nf, 3, 1, 1)
            self.conv_up2 = nn.Conv2d(nf, nf, 3, 1, 1)
            self.conv_hr = nn.Conv2d(nf, nf, 3, 1, 1)
            self.conv_last = nn.Conv2d(nf, 3, 3, 1, 1)
            self.lrelu = nn.LeakyReLU(0.2, True)

        def forward(self, x):
            feat = self.conv_first(x)
            feat = feat + self.conv_body(self.body(feat))
            feat = self.lrelu(self.conv_up1(F.interpolate(feat, scale_factor=2, mode="nearest")))
            feat = self.lrelu(self.conv_up2(F.interpolate(feat, scale_factor=2, mode="nearest")))
            return self.conv_last(self.lrelu(self.conv_hr(feat)))
    return RRDBNet


def load_esrgan():
    import torch
    p = download(MODELS["esrgan"], os.path.join(ROOT, "models", "esrgan", "RealESRGAN_x4plus.pth"))
    net = _rrdb_net()()
    sd = torch.load(p, map_location="cpu", weights_only=True)
    sd = sd.get("params_ema") or sd.get("params") or sd
    net.load_state_dict(sd, strict=True)
    net.eval()
    dev = pick_dev()
    if dev.startswith("cuda"):
        net = net.half()
    return net.to(dev)


def esrgan_x4(im, tile=400, pad=12, j=None):
    """그림 → 4배 (타일로 나눠 그래픽카드 메모리 아낌)"""
    import numpy as np
    from PIL import Image
    if FAKE:
        return im.resize((im.width * 4, im.height * 4), Image.BICUBIC)
    import torch
    net = get_model("esrgan", load_esrgan, heavy=False)
    dev = next(net.parameters()).device
    dt = next(net.parameters()).dtype
    a = np.asarray(im.convert("RGB"), dtype=np.float32) / 255.0
    H, W = a.shape[:2]
    out = np.zeros((H * 4, W * 4, 3), dtype=np.float32)
    ys, xs = list(range(0, H, tile)), list(range(0, W, tile))
    n, k = len(ys) * len(xs), 0
    with use_lock("esrgan"), torch.no_grad():
        for y in ys:
            for x in xs:
                y0, x0, y1, x1 = max(0, y - pad), max(0, x - pad), min(H, y + tile + pad), min(W, x + tile + pad)
                t = torch.from_numpy(a[y0:y1, x0:x1].transpose(2, 0, 1)[None].copy()).to(dev, dt)
                r = net(t).float().clamp(0, 1)[0].cpu().numpy().transpose(1, 2, 0)
                oy, ox = (y - y0) * 4, (x - x0) * 4
                hh, ww = min(tile, H - y) * 4, min(tile, W - x) * 4
                out[y * 4:y * 4 + hh, x * 4:x * 4 + ww] = r[oy:oy + hh, ox:ox + ww]
                k += 1
                if j is not None:
                    prog(j, 0.1 + 0.85 * k / n, "또렷하게 키우는 중 %d/%d" % (k, n))
    return Image.fromarray((out * 255 + 0.5).astype(np.uint8))


def task_upscale(j, a):
    from PIL import Image
    src = a["path"]
    im = open_image(src)
    alpha = im.getchannel("A") if im.mode in ("RGBA", "LA") else None
    W, H = im.size
    scale = int(a.get("scale") or 4)
    if scale not in (2, 3, 4):
        raise RuntimeError("배율은 2·3·4 중 하나입니다")
    if W * H * scale * scale > 80e6:
        raise RuntimeError("결과가 너무 큽니다 (%dx%d → %dx%d). 배율을 낮추거나 잘라서 하세요" % (W, H, W * scale, H * scale))
    if j is not None:
        prog(j, 0.05, "확대 모델 준비 중 (처음엔 약 65MB 받음)")
    up = esrgan_x4(im, j=j)
    if scale != 4:
        up = up.resize((W * scale, H * scale), Image.LANCZOS)
    if alpha is not None:
        up.putalpha(alpha.resize(up.size, Image.LANCZOS))
    dst = a.get("out") or out_path(src, "확대%dx" % scale)
    save_like(up, dst, src)
    return {"path": dst, "size": "%dx%d → %dx%d" % (W, H, up.width, up.height)}


RESTORE_PROMPTS = {
    "restore": "Restore this old, damaged photo: remove scratches, dust, cracks, stains, creases and noise, fix the faded contrast, and sharpen blurry details "
               "and faces naturally. Keep exactly the same people, faces, expressions, pose, clothing, background and composition.",
    "colorize": "Colorize this black-and-white photo with natural, realistic colors appropriate to the scene and era. "
                "Keep exactly the same people, faces, pose, details and composition.",
    "both": "Restore and colorize this old black-and-white photo: remove scratches, dust, cracks, stains and noise, sharpen blurry details and faces naturally, "
            "and add natural, realistic colors. Keep exactly the same people, faces, expressions, pose and composition.",
}


def task_restore(j, a):
    mode = a.get("mode") or "restore"
    if mode not in RESTORE_PROMPTS:
        raise RuntimeError("mode: restore·colorize·both")
    b = dict(a, prompt=RESTORE_PROMPTS[mode] + (" " + a["extra"] if a.get("extra") else ""),
             out=a.get("out") or out_path(a["path"], {"restore": "복원", "colorize": "컬러", "both": "복원컬러"}[mode]))
    r = task_genedit(j, b)
    if a.get("upscale"):
        prog(j, 0.97, "또렷하게 키우는 중")
        r2 = task_upscale(None, {"path": r["path"], "scale": int(a.get("upscale")), "out": out_path(r["path"], "확대")})
        r["upscaled"] = r2["path"]
    r["note"] = "생성 모델로 복원했습니다: 얼굴·글자가 조금 달라질 수 있으니 원본과 비교해 보세요"
    return r


# ---------------- 사진 정리 ----------------

ORG = os.path.join(ROOT, "organize")
os.makedirs(ORG, exist_ok=True)
PEOPLE = os.path.join(ROOT, "people.json")


def _list_photos(folder, deep):
    out = []
    skip = "_MineMedia 정리"
    for dp, dns, fns in os.walk(folder):
        dns[:] = [d for d in dns if d != skip and not d.startswith(".")]
        for f in fns:
            if f.lower().endswith(PHOTO_EXT):
                out.append(os.path.join(dp, f))
        if not deep:
            break
    return sorted(out)


def _blur_score(im):
    """라플라시안 분산 (작을수록 흐림), 긴 변 512 기준"""
    import numpy as np
    g = im.convert("L")
    g.thumbnail((512, 512))
    a = np.asarray(g, dtype=np.float32)
    lap = a[1:-1, :-2] + a[1:-1, 2:] + a[:-2, 1:-1] + a[2:, 1:-1] - 4 * a[1:-1, 1:-1]
    return float(lap.var())


def _dh64(im):
    import numpy as np
    g = np.asarray(im.convert("L").resize((9, 8)), dtype=np.int16)
    bits = (g[:, 1:] > g[:, :-1]).ravel()
    return int("".join("1" if b else "0" for b in bits), 2)


def _exif_info(im):
    out = {}
    try:
        ex = im.getexif()
        dt = ex.get(36867) or ex.get_ifd(0x8769).get(36867) or ex.get(306)
        if dt:
            out["date"] = str(dt)[:10].replace(":", "-")
        gps = ex.get_ifd(0x8825)
        if gps and 2 in gps and 4 in gps:
            def deg(v):
                return float(v[0]) + float(v[1]) / 60 + float(v[2]) / 3600
            lat, lon = deg(gps[2]), deg(gps[4])
            if gps.get(1) == "S":
                lat = -lat
            if gps.get(3) == "W":
                lon = -lon
            out["gps"] = [round(lat, 5), round(lon, 5)]
    except Exception:
        pass
    return out


def load_people():
    try:
        return json.load(open(PEOPLE, encoding="utf-8"))
    except Exception:
        return {}


def task_organize(j, a):
    """폴더 살펴보기: 중복·흐림·같은 사람·날짜·장소 → 보고서 (아무 파일도 옮기지 않음)"""
    import numpy as np
    from PIL import Image
    folder = a["folder"]
    files = _list_photos(folder, bool(a.get("deep")))
    if not files:
        raise RuntimeError("사진이 없습니다: " + folder)
    if len(files) > 20000:
        raise RuntimeError("사진이 너무 많습니다 (%d장). 하위 폴더로 나눠 주세요" % len(files))
    key = hashlib.sha1(("%s|%s" % (os.path.abspath(folder), bool(a.get("deep")))).encode("utf-8")).hexdigest()[:12]
    cache_p = os.path.join(ORG, key + "_items.json")
    old = {}
    if os.path.exists(cache_p):
        try:
            old = {x["path"]: x for x in json.load(open(cache_p, encoding="utf-8"))}
        except Exception:
            old = {}
    want_faces = a.get("faces", True) is not False
    items = []
    for i, p in enumerate(files):
        if i % 10 == 0:
            prog(j, 0.02 + 0.8 * i / len(files), "사진 살펴보는 중 %d/%d" % (i + 1, len(files)))
        try:
            st = os.stat(p)
        except OSError:
            continue
        o = old.get(p)
        if o and o.get("mtime") == int(st.st_mtime) and o.get("bytes") == st.st_size and (o.get("faces") is not None or not want_faces):
            items.append(o)
            continue
        try:
            im = open_image(p)
            info = _exif_info(im)
            im = im.convert("RGB")
            it = {"path": p, "bytes": st.st_size, "mtime": int(st.st_mtime), "w": im.width, "h": im.height,
                  "sha": hashlib.sha1(open(p, "rb").read()).hexdigest()[:16], "dh": _dh64(im), "blur": round(_blur_score(im), 1),
                  "date": info.get("date") or time.strftime("%Y-%m-%d", time.localtime(st.st_mtime)), "date_from": "exif" if info.get("date") else "file",
                  "gps": info.get("gps")}
            if want_faces:
                sm = im.copy()
                sm.thumbnail((1600, 1600))
                s = im.width / sm.width
                it["faces"] = [{"box": [round(v * s) for v in f["box"]], "vec": [round(float(x), 4) for x in f["vec"]]} for f in faces_with_vecs(sm, 0.6, 40)]
            items.append(it)
        except Exception as e:
            items.append({"path": p, "error": str(e)[:120]})
    json.dump(items, open(cache_p, "w", encoding="utf-8"))
    good = [x for x in items if "error" not in x]
    prog(j, 0.85, "묶는 중")
    # 중복: 파일이 똑같거나 거의 같은 사진
    groups, used = [], set()
    for i, x in enumerate(good):
        if i in used:
            continue
        g = [i]
        for k in range(i + 1, len(good)):
            if k in used:
                continue
            y = good[k]
            if x["sha"] == y["sha"] or bin(x["dh"] ^ y["dh"]).count("1") <= int(a.get("dup_bits") or 5) and abs(x["w"] / x["h"] - y["w"] / y["h"]) < 0.05:
                g.append(k)
        if len(g) > 1:
            used.update(g)
            mem = sorted((good[k] for k in g), key=lambda z: (-(z["w"] * z["h"]), -z["blur"]))
            groups.append({"keep": mem[0]["path"], "others": [z["path"] for z in mem[1:]], "same_file": len({z["sha"] for z in mem}) == 1})
    # 흐림: 폴더 안에서 상대적으로 + 절대 기준
    med = float(np.median([x["blur"] for x in good])) if good else 0
    blurry = [x["path"] for x in good if x["blur"] < min(float(a.get("blur") or 40), med * 0.25)]
    # 같은 사람: 얼굴 벡터를 차례로 묶음
    people = load_people()
    clusters = []
    for x in good:
        for fi, f in enumerate(x.get("faces") or []):
            v = np.asarray(f["vec"], dtype=np.float32)
            best, bs = None, 0.0
            for c in clusters:
                s = float(v @ c["c"])
                if s > bs:
                    best, bs = c, s
            if best is not None and bs >= 0.45:
                best["m"].append((x["path"], f["box"]))
                best["sum"] += v
                best["c"] = best["sum"] / (np.linalg.norm(best["sum"]) + 1e-6)
            else:
                clusters.append({"m": [(x["path"], f["box"])], "sum": v.copy(), "c": v.copy()})
    clusters = [c for c in clusters if len({p for p, _ in c["m"]}) >= int(a.get("min_photos") or 3)]
    clusters.sort(key=lambda c: -len(c["m"]))
    pc = []
    for i, c in enumerate(clusters[:40]):
        name = None
        for nm, vs in people.items():
            if max(float(np.asarray(v, dtype=np.float32) @ c["c"]) for v in vs) >= 0.5:
                name = nm
                break
        pc.append({"id": i + 1, "name": name, "photos": sorted({p for p, _ in c["m"]}), "centroid": [round(float(z), 4) for z in c["c"]], "sample": c["m"][:6]})
    # 날짜·장소
    months = collections.Counter(x["date"][:7] for x in good)
    places = collections.Counter(tuple(round(v * 20) / 20 for v in x["gps"]) for x in good if x.get("gps"))
    rep = {"folder": folder, "photos": len(files), "errors": len(items) - len(good), "duplicates": groups, "blurry": blurry, "people": pc,
           "months": dict(sorted(months.items())), "places": [{"lat": k[0], "lon": k[1], "photos": n} for k, n in places.most_common(20)], "made": time.time()}
    json.dump(rep, open(os.path.join(ORG, key + ".json"), "w", encoding="utf-8"), ensure_ascii=False)
    # 묶음 그림: 사람마다 얼굴 하나씩 + 중복 몇 쌍
    sheet_items = []
    for c in pc[:16]:
        try:
            p, b = c["sample"][0]
            im = open_image(p).convert("RGB")
            pad = int((b[2] - b[0]) * 0.35)
            sheet_items.append((im.crop((max(0, b[0] - pad), max(0, b[1] - pad), b[2] + pad, b[3] + pad)), "사람 %d (%s, %d장)" % (c["id"], c["name"] or "이름 없음", len(c["photos"]))))
        except Exception:
            pass
    for g in groups[:4]:
        try:
            sheet_items.append((open_image(g["keep"]).convert("RGB"), "중복: 남길 것"))
            sheet_items.append((open_image(g["others"][0]).convert("RGB"), "중복: 같은 사진"))
        except Exception:
            pass
    out = {"id": key, "folder": folder, "photos": len(files), "duplicate_groups": len(groups), "duplicate_extra_files": sum(len(g["others"]) for g in groups),
           "blurry": len(blurry), "people": [{"id": c["id"], "name": c["name"], "photos": len(c["photos"])} for c in pc],
           "months": rep["months"], "places": rep["places"][:8], "errors": rep["errors"]}
    if sheet_items:
        sp = os.path.join(CACHE, "org_%s.jpg" % uuid.uuid4().hex[:6])
        contact_sheet(sheet_items, sp, cols=4, tile=220)
        out["sheet"] = sp
    return out


def organize_report(key):
    p = os.path.join(ORG, re.sub(r"[^0-9a-f]", "", key or "") + ".json")
    if not os.path.exists(p):
        raise RuntimeError("먼저 살펴보기(scan)를 해 주세요")
    return json.load(open(p, encoding="utf-8"))


def task_organize_name(j, a):
    """사람 묶음에 이름 붙이기 → 다음부터 알아봄"""
    rep = organize_report(a["id"])
    people = load_people()
    out = []
    for k, nm in (a.get("names") or {}).items():
        c = next((c for c in rep["people"] if str(c["id"]) == str(k)), None)
        nm = safe_name(nm)
        if not c or not nm:
            continue
        people.setdefault(nm, [])
        people[nm] = (people[nm] + [c["centroid"]])[-10:]
        c["name"] = nm
        out.append({"id": c["id"], "name": nm, "photos": len(c["photos"])})
    json.dump(people, open(PEOPLE, "w", encoding="utf-8"), ensure_ascii=False)
    json.dump(rep, open(os.path.join(ORG, re.sub(r"[^0-9a-f]", "", a["id"]) + ".json"), "w", encoding="utf-8"), ensure_ascii=False)
    return {"named": out}


def task_organize_apply(j, a):
    """보고서대로 하위 폴더 '_MineMedia 정리' 에 옮기거나 복사 (지우지 않음). 같은 이름이 있으면 (2) 를 붙임"""
    rep = organize_report(a["id"])
    base = os.path.join(rep["folder"], "_MineMedia 정리")
    plan = a.get("plan") or {}
    done = collections.Counter()
    moved = []

    def put(src, sub, how):
        if not os.path.exists(src):
            return
        d = os.path.join(base, sub)
        os.makedirs(d, exist_ok=True)
        name = os.path.basename(src)
        dst = os.path.join(d, name)
        b, e = os.path.splitext(name)
        k = 2
        while os.path.exists(dst):
            dst = os.path.join(d, "%s (%d)%s" % (b, k, e))
            k += 1
        if how == "move":
            shutil.move(src, dst)
            moved.append([src, dst])
        else:
            shutil.copy2(src, dst)
        done[sub.split(os.sep)[0] + ":" + how] += 1

    steps = []
    if plan.get("duplicates") in ("move", "copy"):
        steps += [(p, "중복 (남긴 것은 그대로)", plan["duplicates"]) for g in rep["duplicates"] for p in g["others"]]
    if plan.get("blurry") in ("move", "copy"):
        steps += [(p, "흐린 사진", plan["blurry"]) for p in rep["blurry"]]
    if plan.get("people") in ("copy",):
        for c in rep["people"]:
            if c.get("name") or plan.get("unnamed_people"):
                steps += [(p, os.path.join("인물", c.get("name") or "사람 %d" % c["id"]), "copy") for p in c["photos"]]
    if plan.get("months") in ("copy",):
        for x in json.load(open(os.path.join(ORG, re.sub(r"[^0-9a-f]", "", a["id"]) + "_items.json"), encoding="utf-8")):
            if "error" not in x:
                steps.append((x["path"], os.path.join("날짜", x["date"][:7]), "copy"))
    for i, (p, sub, how) in enumerate(steps):
        if i % 20 == 0:
            prog(j, i / max(1, len(steps)), "정리하는 중 %d/%d" % (i + 1, len(steps)))
        try:
            put(p, sub, how)
        except Exception as e:
            done["실패"] += 1
            log("정리 실패", p, e)
    if moved:  # 되돌리기용 기록
        json.dump(moved, open(os.path.join(base, "옮긴 기록 %s.json" % time.strftime("%Y%m%d_%H%M%S")), "w", encoding="utf-8"), ensure_ascii=False, indent=0)
    return {"folder": base, "done": dict(done), "moved": len(moved), "undo": "옮긴 기록 json 이 있으면 organize undo 로 되돌릴 수 있음" if moved else None}


def task_organize_undo(j, a):
    base = os.path.join(organize_report(a["id"])["folder"], "_MineMedia 정리")
    logs = sorted(f for f in os.listdir(base) if f.startswith("옮긴 기록")) if os.path.isdir(base) else []
    if not logs:
        raise RuntimeError("되돌릴 기록이 없습니다")
    lp = os.path.join(base, logs[-1])
    n = 0
    for src, dst in json.load(open(lp, encoding="utf-8")):
        if os.path.exists(dst) and not os.path.exists(src):
            os.makedirs(os.path.dirname(src), exist_ok=True)
            shutil.move(dst, src)
            n += 1
    os.replace(lp, lp.replace("옮긴 기록", "되돌린 기록"))
    return {"restored": n}


TASKS.update({"upscale": task_upscale, "restore": task_restore, "organize": task_organize, "organize_name": task_organize_name,
              "organize_apply": task_organize_apply, "organize_undo": task_organize_undo})
WARM_EXTRA.update({"esrgan": lambda: download(MODELS["esrgan"], os.path.join(ROOT, "models", "esrgan", "RealESRGAN_x4plus.pth")) and None})
