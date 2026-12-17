from PIL import Image, ImageDraw, ImageFilter
import math

S = 1024  # 크게 그린 뒤 줄임 (매끈한 가장자리)

def lerp(a, b, t): return tuple(int(a[i] + (b[i]-a[i])*t) for i in range(len(a)))

def squircle_mask(size, r):
    m = Image.new("L", (size, size), 0)
    ImageDraw.Draw(m).rounded_rectangle([0, 0, size-1, size-1], radius=r, fill=255)
    return m

def make(size_pad=0.04):
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    pad = int(S * size_pad)
    box = S - 2*pad
    # 배경: 대각선 그라데이션 (밝은 초록 → 청록 → 짙은 남색)
    bg = Image.new("RGBA", (box, box))
    px = bg.load()
    c1, c2, c3 = (46, 230, 122), (14, 170, 160), (16, 40, 70)
    for y in range(box):
        for x in range(box):
            t = (x*0.55 + y*0.45) / box
            col = lerp(c1, c2, t/0.55) if t < 0.55 else lerp(c2, c3, (t-0.55)/0.45)
            px[x, y] = col + (255,)
    # 위쪽 은은한 광택
    gloss = Image.new("L", (box, box), 0)
    gd = ImageDraw.Draw(gloss)
    gd.ellipse([-box*0.3, -box*0.75, box*1.3, box*0.42], fill=46)
    gloss = gloss.filter(ImageFilter.GaussianBlur(box*0.04))
    white = Image.new("RGBA", (box, box), (255, 255, 255, 255))
    bg = Image.composite(white, bg, gloss)
    mask = squircle_mask(box, int(box*0.23))
    img.paste(bg, (pad, pad), mask)

    d = ImageDraw.Draw(img)
    cx, cy = S/2, S/2
    # 상승하는 차트 막대 3개 (오른쪽)
    bw = S*0.085
    gap = S*0.04
    base = S*0.735
    heights = [0.17, 0.26, 0.36]
    x0 = S*0.545
    for i, h in enumerate(heights):
        x = x0 + i*(bw+gap)
        d.rounded_rectangle([x, base - S*h, x+bw, base], radius=bw*0.32, fill=(255, 255, 255, 235))
    # 재생 버튼 (왼쪽, 그림자 + 흰 삼각형)
    tri_h = S*0.38
    tri_w = tri_h*0.88
    tx, ty = S*0.165, S*0.50 - tri_h/2 + S*0.03
    def tri(dx, dy): return [(tx+dx, ty+dy), (tx+dx, ty+tri_h+dy), (tx+tri_w+dx, ty+tri_h/2+dy)]
    shadow = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    ImageDraw.Draw(shadow).polygon(tri(S*0.012, S*0.02), fill=(0, 30, 40, 110))
    shadow = shadow.filter(ImageFilter.GaussianBlur(S*0.018))
    img = Image.alpha_composite(img, shadow)
    d = ImageDraw.Draw(img)
    # 둥근 삼각형: 꼭짓점에 원을 겹쳐 부드럽게
    r = S*0.035
    pts = tri(0, 0)
    # 안쪽으로 줄인 삼각형 + 꼭짓점 원
    cxp = sum(p[0] for p in pts)/3; cyp = sum(p[1] for p in pts)/3
    inner = []
    for (x, y) in pts:
        vx, vy = cxp-x, cyp-y; L = math.hypot(vx, vy)
        inner.append((x + vx/L*r*2.0, y + vy/L*r*2.0))
    d.polygon(pts, fill=(255, 255, 255, 255))
    # 오른쪽 위 음표 ♪ (머리 + 기둥 + 깃발)
    nx, ny = S*0.665, S*0.335   # 음표 머리 중심
    hr = S*0.052
    head = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    hd = ImageDraw.Draw(head)
    hd.ellipse([nx-hr*1.25, ny-hr*0.9, nx+hr*1.25, ny+hr*0.9], fill=(255, 255, 255, 245))
    head = head.rotate(20, center=(nx, ny), resample=Image.BICUBIC)
    img = Image.alpha_composite(img, head)
    d = ImageDraw.Draw(img)
    sw = S*0.026
    stx = nx + hr*1.05
    d.rounded_rectangle([stx-sw, ny-S*0.20, stx, ny], radius=sw/2, fill=(255, 255, 255, 245))
    d.polygon([(stx-sw, ny-S*0.20), (stx+S*0.085, ny-S*0.135), (stx+S*0.085, ny-S*0.095), (stx-sw, ny-S*0.15)], fill=(255, 255, 255, 245))
    return img

big = make()
big.save("icon_1024.png")
sizes = [256, 128, 64, 48, 32, 24, 16]
imgs = [big.resize((s, s), Image.LANCZOS) for s in sizes]
imgs[0].save("app.ico", sizes=[(s, s) for s in sizes], append_images=imgs[1:])
imgs[0].save("icon_256.png")
big.resize((64, 64), Image.LANCZOS).save("favicon_64.png")
# 미리보기: 여러 크기 나란히 (밝은/어두운 배경)
prev = Image.new("RGBA", (720, 300), (245, 245, 245, 255))
dark = Image.new("RGBA", (720, 150), (32, 32, 32, 255)); prev.paste(dark, (0, 150))
x = 20
for s in [128, 64, 48, 32, 24, 16]:
    im = big.resize((s, s), Image.LANCZOS)
    prev.alpha_composite(im, (x, 75 - s//2)); prev.alpha_composite(im, (x, 225 - s//2)); x += s + 30
prev.save("preview.png")
print("ok")
