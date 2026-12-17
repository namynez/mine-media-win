from PIL import Image, ImageDraw, ImageFilter
S = 1024
def lerp(a, b, t): t=max(0,min(1,t)); return tuple(int(a[i] + (b[i]-a[i])*t) for i in range(len(a)))
def make():
    img = Image.new("RGBA", (S, S), (0,0,0,0))
    pad = int(S*0.04); box = S-2*pad
    bg = Image.new("RGBA", (box, box)); px = bg.load()
    c1, c2, c3 = (255, 70, 120), (255, 128, 64), (120, 24, 90)
    for y in range(box):
        for x in range(box):
            t = (x*0.5 + y*0.5)/box
            col = lerp(c1, c2, t/0.5) if t < 0.5 else lerp(c2, c3, (t-0.5)/0.5*0.9)
            px[x, y] = col + (255,)
    gloss = Image.new("L", (box, box), 0)
    ImageDraw.Draw(gloss).ellipse([-box*0.3, -box*0.8, box*1.3, box*0.38], fill=40)
    gloss = gloss.filter(ImageFilter.GaussianBlur(box*0.04))
    bg = Image.composite(Image.new("RGBA", (box, box), (255,255,255,255)), bg, gloss)
    m = Image.new("L", (box, box), 0); ImageDraw.Draw(m).rounded_rectangle([0,0,box-1,box-1], radius=int(box*0.23), fill=255)
    img.paste(bg, (pad, pad), m)
    # 뒤쪽 카드 두 장 (덱)
    W, H = S*0.56, S*0.40
    def card(dx, dy, fill):
        layer = Image.new("RGBA", (S,S), (0,0,0,0))
        x0, y0 = S*0.5 - W/2 + dx, S*0.53 - H/2 + dy
        ImageDraw.Draw(layer).rounded_rectangle([x0, y0, x0+W, y0+H], radius=S*0.07, fill=fill)
        return layer
    img = Image.alpha_composite(img, card(S*0.10, -S*0.14, (255,255,255,80)))
    img = Image.alpha_composite(img, card(S*0.05, -S*0.07, (255,255,255,140)))
    # 앞 카드 그림자
    sh = card(S*0.0, S*0.025, (60, 0, 30, 120)).filter(ImageFilter.GaussianBlur(S*0.025))
    img = Image.alpha_composite(img, sh)
    img = Image.alpha_composite(img, card(0, 0, (28, 20, 44, 255)))
    # 재생 삼각형 (그라데이션)
    th = S*0.20; tw = th*0.9
    cx, cy = S*0.5 + S*0.012, S*0.53
    tri = [(cx - tw*0.45, cy - th/2), (cx - tw*0.45, cy + th/2), (cx + tw*0.55, cy)]
    tm = Image.new("L", (S,S), 0); ImageDraw.Draw(tm).polygon(tri, fill=255)
    tm = tm.filter(ImageFilter.GaussianBlur(2))
    grad = Image.new("RGBA", (S,S)); gp = grad.load()
    for y in range(S):
        col = lerp((255, 255, 255), (255, 214, 190), (y - (cy-th/2))/th)
        for x in range(int(cx-tw*0.5), int(cx+tw*0.6)):
            gp[x, y] = col + (255,)
    img.paste(grad, (0,0), tm)
    return img
big = make()
big.save("icon_1024.png")
sizes = [256, 128, 64, 48, 32, 24, 16]
big.resize((256,256), Image.LANCZOS).save("icon_256.png")
big.resize((64,64), Image.LANCZOS).save("favicon_64.png")
big.save("app.ico", sizes=[(s,s) for s in sizes])
prev = Image.new("RGBA", (420, 140), (20,20,26,255))
for i, s in enumerate([128, 64, 32]):
    prev.paste(big.resize((s,s), Image.LANCZOS), (10 + i*150, (140-s)//2), big.resize((s,s), Image.LANCZOS))
prev.save("preview.png")
