package main

// 메뉴 왼쪽에 붙는 프로그램 아이콘 그림
//   켜짐: 원래 색 아이콘 + 오른쪽 아래 초록 점
//   꺼짐: 흐린 회색 아이콘

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

//go:embed icons/*.png
var iconFS embed.FS

var iconSrc = map[string]image.Image{}
var iconOnce sync.Once

func loadIcons() {
	for _, a := range apps {
		b, err := iconFS.ReadFile("icons/" + a.Key + ".png")
		if err != nil {
			continue
		}
		if im, err := png.Decode(bytes.NewReader(b)); err == nil {
			iconSrc[a.Key] = im
		}
	}
}

// 넓이 평균으로 줄이기 (작은 크기에서도 또렷하게)
func shrink(src image.Image, n int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		y0, y1 := y*sh/n, (y+1)*sh/n
		for x := 0; x < n; x++ {
			x0, x1 := x*sw/n, (x+1)*sw/n
			var r, g, bl, a, cnt float64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := color.NRGBAModel.Convert(src.At(b.Min.X+xx, b.Min.Y+yy)).(color.NRGBA)
					al := float64(c.A)
					r += float64(c.R) * al
					g += float64(c.G) * al
					bl += float64(c.B) * al
					a += al
					cnt++
				}
			}
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(bl / a), uint8(a / cnt)})
			}
		}
	}
	return dst
}

// 메뉴 아이콘 (n×n). on이면 초록 점, 아니면 흐린 회색
func menuIcon(key string, on bool, n int) *image.NRGBA {
	iconOnce.Do(loadIcons)
	src, ok := iconSrc[key]
	if !ok {
		return nil
	}
	im := shrink(src, n)
	if !on {
		for i := 0; i < len(im.Pix); i += 4 {
			r, g, b := float64(im.Pix[i]), float64(im.Pix[i+1]), float64(im.Pix[i+2])
			l := 0.3*r + 0.59*g + 0.11*b
			l = 150 + (l-128)*0.35 // 대비를 줄인 회색
			v := uint8(math.Max(0, math.Min(255, l)))
			im.Pix[i], im.Pix[i+1], im.Pix[i+2] = v, v, v
			im.Pix[i+3] = uint8(float64(im.Pix[i+3]) * 0.55)
		}
		return im
	}
	// 초록 점: 오른쪽 아래, 흰 테두리
	rad := math.Max(2.2, float64(n)*0.19)
	cx, cy := float64(n)-rad-0.3, float64(n)-rad-0.3
	ring := rad + math.Max(1, float64(n)/16)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if d > ring+0.5 {
				continue
			}
			var c color.NRGBA
			if d <= rad-0.5 {
				c = color.NRGBA{0x22, 0xc5, 0x5e, 255}
			} else if d <= rad+0.5 { // 경계 부드럽게
				t := rad + 0.5 - d
				c = mix(color.NRGBA{255, 255, 255, 255}, color.NRGBA{0x22, 0xc5, 0x5e, 255}, t)
			} else {
				t := math.Min(1, ring+0.5-d)
				c = color.NRGBA{255, 255, 255, uint8(255 * t)}
			}
			im.SetNRGBA(x, y, over(c, im.NRGBAAt(x, y)))
		}
	}
	return im
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

// c를 d 위에 겹치기
func over(c, d color.NRGBA) color.NRGBA {
	ca, da := float64(c.A)/255, float64(d.A)/255
	oa := ca + da*(1-ca)
	if oa == 0 {
		return color.NRGBA{}
	}
	f := func(x, y uint8) uint8 { return uint8((float64(x)*ca + float64(y)*da*(1-ca)) / oa) }
	return color.NRGBA{f(c.R, d.R), f(c.G, d.G), f(c.B, d.B), uint8(oa * 255)}
}
