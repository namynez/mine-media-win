from PIL import Image, ImageDraw, ImageFilter
S = 1024
def lerp(a, b, t): return tuple(int(a[i] + (b[i]-a[i])*t) for i in range(3))
def make():
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    pad = int(S*0.04); box = S - 2*pad
    bg = Image.new("RGBA", (box, box)); px = bg.load()
    c1, c2, c3 = (88, 170, 255), (96, 110, 255), (120, 70, 210)
    for y in range(box):
        for x in range(box):
            t = (x*0.4 + y*0.6) / box
            col = lerp(c1, c2, t/0.5) if t < 0.5 else lerp(c2, c3, (t-0.5)/0.5)
            px[x, y] = col + (255,)
    gloss = Image.new("L", (box, box), 0)
    ImageDraw.Draw(gloss).ellipse([-box*0.3, -box*0.8, box*1.3, box*0.38], fill=40)
    gloss = gloss.filter(ImageFilter.GaussianBlur(box*0.04))
    bg = Image.composite(Image.new("RGBA", (box, box), (255, 255, 255, 255)), bg, gloss)
    m = Image.new("L", (box, box), 0); ImageDraw.Draw(m).rounded_rectangle([0, 0, box-1, box-1], radius=int(box*0.23), fill=255)
    img.paste(bg, (pad, pad), m)
    # 사진 액자 (흰 테두리 둥근 네모) + 산 + 해
    d = ImageDraw.Draw(img)
    fx0, fy0, fx1, fy1 = S*0.2, S*0.24, S*0.8, S*0.76
    sh = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    ImageDraw.Draw(sh).rounded_rectangle([fx0, fy0+S*0.02, fx1, fy1+S*0.02], radius=S*0.07, fill=(20, 10, 60, 110))
    sh = sh.filter(ImageFilter.GaussianBlur(S*0.02)); img.alpha_composite(sh); d = ImageDraw.Draw(img)
    d.rounded_rectangle([fx0, fy0, fx1, fy1], radius=S*0.07, fill=(255, 255, 255, 255))
    ix0, iy0, ix1, iy1 = fx0+S*0.045, fy0+S*0.045, fx1-S*0.045, fy1-S*0.045
    inner = Image.new("RGBA", (S, S), (0, 0, 0, 0)); di = ImageDraw.Draw(inner)
    # 하늘
    for y in range(int(iy0), int(iy1)):
        t = (y-iy0)/(iy1-iy0)
        di.line([(ix0, y), (ix1, y)], fill=lerp((120, 200, 255), (200, 230, 255), t)+(255,))
    di.ellipse([ix0+S*0.07, iy0+S*0.06, ix0+S*0.17, iy0+S*0.16], fill=(255, 205, 70, 255))
    di.polygon([(ix0, iy1), (ix0+S*0.2, iy0+S*0.2), (ix0+S*0.36, iy1)], fill=(70, 120, 230, 255))
    di.polygon([(ix0+S*0.16, iy1), (ix0+S*0.38, iy0+S*0.12), (ix1, iy1)], fill=(90, 70, 200, 255))
    di.polygon([(ix0+S*0.38, iy0+S*0.12), (ix0+S*0.33, iy0+S*0.19), (ix0+S*0.43, iy0+S*0.19)], fill=(255, 255, 255, 255))
    mm = Image.new("L", (S, S), 0); ImageDraw.Draw(mm).rounded_rectangle([ix0, iy0, ix1, iy1], radius=S*0.035, fill=255)
    img.paste(inner, (0, 0), Image.composite(inner.split()[3], Image.new("L", (S, S), 0), mm))
    return img
im = make()
import sys
out = sys.argv[1]
im.resize((256, 256), Image.LANCZOS).save(out + "/web/icon.png")
im.save(out + "/app.ico", sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
