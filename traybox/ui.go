package main

// 트레이 화면 그리기 (운영체제와 상관없는 부분)
//   - 둥근 사각형·원·선은 거리 함수로 직접 그려 가장자리가 부드럽게
//   - 글자만 textEng 이 그림 (Windows: GDI ClearType, 한글은 맑은 고딕으로 이어짐)
//   - 트레이 창(flyout)과 AI 준비 창(aiPanel)의 배치·그리기·누른 곳 찾기
//   - 창 모양: Windows 11 풍 (둥근 모서리, 카드, 그림자, 시스템 강조색·밝은/어두운 테마)

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"strings"
)

//go:embed tray.ico
var trayIco []byte

// ---------- 색·사각형 ----------

type col struct{ R, G, B, A uint8 }

func rgb(v uint32) col { return col{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

func (c col) a(f float64) col { c.A = uint8(math.Round(float64(c.A) * f)); return c }

// c 를 k 쪽으로 t 만큼
func (c col) to(k col, t float64) col {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return col{f(c.R, k.R), f(c.G, k.G), f(c.B, k.B), c.A}
}

func (c col) lum() float64 {
	return (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255
}

type rectf struct{ X, Y, W, H float64 }

func (r rectf) has(x, y float64) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }

func (r rectf) cut(o rectf) rectf {
	x0, y0 := math.Max(r.X, o.X), math.Max(r.Y, o.Y)
	x1, y1 := math.Min(r.X+r.W, o.X+o.W), math.Min(r.Y+r.H, o.Y+o.H)
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return rectf{x0, y0, x1 - x0, y1 - y0}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// ---------- 글자 ----------

type textEng interface {
	measure(s string, size float64, weight int) float64
	// 한 줄, r 안에서 세로 가운데, 넘치면 …  (align 0 왼쪽 1 가운데 2 오른쪽)
	text(c *canvas, s string, size float64, weight int, k col, r rectf, align int)
	// 여러 줄 (r.H 무시). c 가 nil 이면 높이만 셈
	wrap(c *canvas, s string, size float64, weight int, k col, r rectf) float64
}

// ---------- 그림판 ----------

type canvas struct {
	W, H  int
	Pix   []byte // BGRA (불투명 내용, 마지막에 compose 가 투명도를 채움)
	clip  rectf
	stack []rectf
	te    textEng
}

func (c *canvas) full() rectf { return rectf{0, 0, float64(c.W), float64(c.H)} }
func (c *canvas) noClip()     { c.clip = c.full() }
func (c *canvas) push(r rectf) {
	c.stack = append(c.stack, c.clip)
	c.clip = c.clip.cut(r)
}
func (c *canvas) pop() {
	if n := len(c.stack); n > 0 {
		c.clip, c.stack = c.stack[n-1], c.stack[:n-1]
	}
}

func (c *canvas) put(i int, k col, cov float64) {
	a := cov * float64(k.A) / 255
	if a <= 0.002 {
		return
	}
	if a > 1 {
		a = 1
	}
	p := c.Pix[i : i+4 : i+4]
	p[0] = uint8(float64(p[0]) + (float64(k.B)-float64(p[0]))*a + 0.5)
	p[1] = uint8(float64(p[1]) + (float64(k.G)-float64(p[1]))*a + 0.5)
	p[2] = uint8(float64(p[2]) + (float64(k.R)-float64(p[2]))*a + 0.5)
	p[3] = 255
}

func (c *canvas) span(r rectf) (x0, y0, x1, y1 int) {
	r = r.cut(c.clip)
	return int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Ceil(r.X + r.W)), int(math.Ceil(r.Y + r.H))
}

// 덮는 정도(cov)·색(kf) 함수로 칠하기
func (c *canvas) paint(bb rectf, cov func(x, y float64) float64, kf func(x, y float64) col) {
	x0, y0, x1, y1 := c.span(rectf{bb.X - 1, bb.Y - 1, bb.W + 2, bb.H + 2})
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			if v := cov(px, py); v > 0 {
				c.put((y*c.W+x)*4, kf(px, py), v)
			}
		}
	}
}

func solid(k col) func(x, y float64) col { return func(x, y float64) col { return k } }

func sdRR(px, py float64, r rectf, rad float64) float64 {
	rad = math.Min(rad, math.Min(r.W, r.H)/2)
	qx := math.Abs(px-(r.X+r.W/2)) - (r.W/2 - rad)
	qy := math.Abs(py-(r.Y+r.H/2)) - (r.H/2 - rad)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rad
}

func (c *canvas) fill(r rectf, k col) { c.rr(r, 0, k) }

func (c *canvas) rr(r rectf, rad float64, k col) {
	if k.A == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	rad = math.Min(rad, math.Min(r.W, r.H)/2)
	x0, y0, x1, y1 := c.span(rectf{r.X - 1, r.Y - 1, r.W + 2, r.H + 2})
	for y := y0; y < y1; y++ {
		py := float64(y) + 0.5
		band := float64(y) >= r.Y+rad && float64(y+1) <= r.Y+r.H-rad // 모서리 없는 줄
		for x := x0; x < x1; x++ {
			i := (y*c.W + x) * 4
			if band && float64(x) >= r.X && float64(x+1) <= r.X+r.W { // 완전히 안쪽
				if k.A == 255 {
					c.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = k.B, k.G, k.R, 255
				} else {
					c.put(i, k, 1)
				}
				continue
			}
			if v := clamp01(0.5 - sdRR(float64(x)+0.5, py, r, rad)); v > 0 {
				c.put(i, k, v)
			}
		}
	}
}

// 대각선으로 c1 → c2
func (c *canvas) rrGrad(r rectf, rad float64, c1, c2 col) {
	c.paint(r, func(x, y float64) float64 { return clamp01(0.5 - sdRR(x, y, r, rad)) },
		func(x, y float64) col { return c1.to(c2, clamp01((x-r.X+y-r.Y)/(r.W+r.H))) })
}

// 안쪽으로 w 두께 테두리 (가운데는 건너뜀)
func (c *canvas) rrStroke(r rectf, rad, w float64, k col) {
	rad = math.Min(rad, math.Min(r.W, r.H)/2)
	e := math.Max(rad, w) + 1
	x0, y0, x1, y1 := c.span(rectf{r.X - 1, r.Y - 1, r.W + 2, r.H + 2})
	for y := y0; y < y1; y++ {
		py := float64(y) + 0.5
		band := float64(y) >= r.Y+e && float64(y+1) <= r.Y+r.H-e
		for x := x0; x < x1; x++ {
			if band && float64(x) >= r.X+w+1 && float64(x+1) <= r.X+r.W-w-1 {
				x = int(math.Floor(r.X+r.W-w-1)) - 1
				continue
			}
			d := sdRR(float64(x)+0.5, py, r, rad)
			if v := clamp01(0.5-d) - clamp01(0.5-(d+w)); v > 0 {
				c.put((y*c.W+x)*4, k, v)
			}
		}
	}
}

func (c *canvas) circle(cx, cy, rad float64, k col) {
	c.paint(rectf{cx - rad, cy - rad, 2 * rad, 2 * rad}, func(x, y float64) float64 {
		return clamp01(0.5 - (math.Hypot(x-cx, y-cy) - rad))
	}, solid(k))
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/l))
	}
	return math.Hypot(px-ax-t*dx, py-ay-t*dy)
}

// 선분 여러 개를 한 번에 (겹치는 곳이 진해지지 않게)
func (c *canvas) segs(ss [][4]float64, w float64, k col) {
	if len(ss) == 0 {
		return
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range ss {
		x0, x1 = math.Min(x0, math.Min(s[0], s[2])), math.Max(x1, math.Max(s[0], s[2]))
		y0, y1 = math.Min(y0, math.Min(s[1], s[3])), math.Max(y1, math.Max(s[1], s[3]))
	}
	c.paint(rectf{x0 - w, y0 - w, x1 - x0 + 2*w, y1 - y0 + 2*w}, func(x, y float64) float64 {
		d := math.Inf(1)
		for _, s := range ss {
			d = math.Min(d, segDist(x, y, s[0], s[1], s[2], s[3]))
		}
		return clamp01(0.5 - (d - w/2))
	}, solid(k))
}

func poly(pts ...float64) [][4]float64 {
	var ss [][4]float64
	for i := 0; i+3 < len(pts); i += 2 {
		ss = append(ss, [4]float64{pts[i], pts[i+1], pts[i+2], pts[i+3]})
	}
	return ss
}

func (c *canvas) hline(x, y, w float64, k col, th float64) { c.fill(rectf{x, y, w, th}, k) }

// 그림(곧은 알파) 붙이기
func (c *canvas) img(im *image.NRGBA, fx, fy float64) {
	if im == nil {
		return
	}
	ox, oy := int(math.Round(fx)), int(math.Round(fy))
	b := im.Bounds()
	x0, y0, x1, y1 := c.span(rectf{float64(ox), float64(oy), float64(b.Dx()), float64(b.Dy())})
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			j := (y-oy)*im.Stride + (x-ox)*4
			k := col{im.Pix[j], im.Pix[j+1], im.Pix[j+2], im.Pix[j+3]}
			c.put((y*c.W+x)*4, k, 1)
		}
	}
}

// 내용(불투명) → 둥근 창 모양 + 그림자 (미리 곱한 알파, 층 창에 바로 씀)
// 모양·그림자는 크기가 같으면 다시 계산하지 않음
type compData struct{ m, a []uint8 }

var compCache = map[string]*compData{}

func compose(c *canvas, P rectf, rad, sc float64, dark bool) {
	key := fmt.Sprint(c.W, c.H, P, rad, sc, dark)
	cd := compCache[key]
	if cd == nil {
		if len(compCache) > 6 {
			compCache = map[string]*compData{}
		}
		cd = &compData{make([]uint8, c.W*c.H), make([]uint8, c.W*c.H)}
		a1, a2 := 0.10, 0.20
		if dark {
			a1, a2 = 0.28, 0.42
		}
		s1, s2, off := 1.6*sc, 7.5*sc, 3*sc
		for y := 0; y < c.H; y++ {
			py := float64(y) + 0.5
			for x := 0; x < c.W; x++ {
				px := float64(x) + 0.5
				j := y*c.W + x
				d := sdRR(px, py, P, rad)
				m := clamp01(0.5 - d)
				if m >= 1 {
					cd.m[j], cd.a[j] = 255, 255
					continue
				}
				d1, d2 := math.Max(d, 0), math.Max(sdRR(px, py-off, P, rad), 0)
				sh := math.Min(1, a1*math.Exp(-d1*d1/(2*s1*s1))+a2*math.Exp(-d2*d2/(2*s2*s2)))
				cd.m[j] = uint8(m*255 + 0.5)
				cd.a[j] = uint8((m+sh*(1-m))*255 + 0.5)
			}
		}
		compCache[key] = cd
	}
	for j, m := range cd.m {
		i := j * 4
		switch m {
		case 255:
			c.Pix[i+3] = 255
		case 0:
			c.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = 0, 0, 0, cd.a[j]
		default:
			mm := uint32(m)
			c.Pix[i] = uint8((uint32(c.Pix[i])*mm + 127) / 255)
			c.Pix[i+1] = uint8((uint32(c.Pix[i+1])*mm + 127) / 255)
			c.Pix[i+2] = uint8((uint32(c.Pix[i+2])*mm + 127) / 255)
			c.Pix[i+3] = cd.a[j]
		}
	}
}

// ---------- 테마 ----------

type theme struct {
	dark                                    bool
	bg, foot, card, card2, cardLine, line   col
	border, text, text2, text3              col
	hover, press, accent, onAccent, ok, bad col
	track                                   col
}

func makeTheme(dark bool, accent col) theme {
	var t theme
	t.dark = dark
	if dark {
		t.bg, t.foot = rgb(0x202020), rgb(0x1a1a1a)
		t.card, t.card2, t.cardLine, t.line = rgb(0x2b2b2b), rgb(0x262626), rgb(0x1d1d1d), rgb(0x343434)
		t.border = rgb(0x3d3d3d)
		t.text, t.text2, t.text3 = rgb(0xffffff), rgb(0xc5c5c5), rgb(0x8a8a8a)
		t.hover, t.press = rgb(0xffffff).a(0.055), rgb(0xffffff).a(0.03)
		t.ok, t.bad, t.track = rgb(0x6ccb5f), rgb(0xff99a4), rgb(0x3a3a3a)
		if accent.A == 0 {
			accent = rgb(0x4cc2ff)
		}
	} else {
		t.bg, t.foot = rgb(0xf3f3f3), rgb(0xebebeb)
		t.card, t.card2, t.cardLine, t.line = rgb(0xfbfbfb), rgb(0xf6f6f6), rgb(0xe5e5e5), rgb(0xe3e3e3)
		t.border = rgb(0xd0d0d0)
		t.text, t.text2, t.text3 = rgb(0x1b1b1b), rgb(0x5c5c5c), rgb(0x8f8f8f)
		t.hover, t.press = rgb(0x000000).a(0.04), rgb(0x000000).a(0.065)
		t.ok, t.bad, t.track = rgb(0x0f7b0f), rgb(0xc42b1c), rgb(0xdedede)
		if accent.A == 0 {
			accent = rgb(0x005fb8)
		}
	}
	t.accent = accent
	t.onAccent = rgb(0xffffff)
	if accent.lum() > 0.6 {
		t.onAccent = rgb(0x000000)
	}
	return t
}

func onColor(k col) col {
	if k.lum() > 0.6 {
		return rgb(0x000000)
	}
	return rgb(0xffffff)
}

// ---------- 공용 부품 ----------

// Windows 11 켜고 끄기 스위치 (r: 40×20 비율)
func (c *canvas) toggle(t theme, r rectf, on, hov bool, sc float64) {
	rad, cy := r.H/2, r.Y+r.H/2
	if on {
		k := t.accent
		if hov {
			k = k.to(rgb(0xffffff), 0.1)
		}
		c.rr(r, rad, k)
		c.circle(r.X+r.W-rad, cy, r.H*0.3, t.onAccent)
		return
	}
	if hov {
		c.rr(r, rad, t.hover)
	}
	c.rrStroke(r, rad, math.Max(1, sc), t.text2)
	c.circle(r.X+rad, cy, r.H*0.25, t.text2)
}

// 꺾쇠 (0 아래, 1 위, 2 오른쪽)
func (c *canvas) chevron(cx, cy float64, dir int, k col, sc float64) {
	a, b, w := 4.6*sc, 2.4*sc, 1.35*sc
	switch dir {
	case 0:
		c.segs(poly(cx-a, cy-b, cx, cy+b, cx+a, cy-b), w, k)
	case 1:
		c.segs(poly(cx-a, cy+b, cx, cy-b, cx+a, cy+b), w, k)
	default:
		c.segs(poly(cx-b, cy-a, cx+b, cy, cx-b, cy+a), w, k)
	}
}

func (c *canvas) check(cx, cy float64, k col, sc, w float64) {
	c.segs(poly(cx-4.6*sc, cy+0.2*sc, cx-1.5*sc, cy+3.3*sc, cx+4.8*sc, cy-3.4*sc), w, k)
}

// 단추: primary 는 강조색으로 채움
func (c *canvas) button(t theme, r rectf, label string, primary, hov, prs bool, sc float64) {
	rad := 4 * sc
	if primary {
		k := t.accent
		if prs {
			k = k.a(0.85)
		} else if hov {
			k = k.to(t.bg, 0.1)
		}
		c.rr(r, rad, k)
		c.te.text(c, label, 13*sc, 600, t.onAccent, r, 1)
		return
	}
	c.rr(r, rad, t.card)
	if prs {
		c.rr(r, rad, t.press)
	} else if hov {
		c.rr(r, rad, t.hover)
	}
	c.rrStroke(r, rad, math.Max(1, sc), t.cardLine.to(t.text3, 0.25))
	k := t.text
	if prs {
		k = t.text2
	}
	c.te.text(c, label, 13*sc, 400, k, r, 1)
}

// 그림 아이콘 (둥근 사각형 + 글자)
func (c *canvas) badge(r rectf, c1, c2 col, label string, sc float64) {
	c.rrGrad(r, r.W*0.25, c1, c2)
	c.te.text(c, label, 12*sc, 700, rgb(0xffffff), r, 1)
}

// ---------- 로고 (tray.ico 의 PNG) ----------

var logoSrc image.Image
var logoCache = map[int]*image.NRGBA{}

func logoImg(n int) *image.NRGBA {
	if im, ok := logoCache[n]; ok {
		return im
	}
	if logoSrc == nil && len(trayIco) > 6 {
		cnt := int(binary.LittleEndian.Uint16(trayIco[4:]))
		best, bw := -1, 0
		for i := 0; i < cnt && 6+16*i+16 <= len(trayIco); i++ {
			w := int(trayIco[6+16*i])
			if w == 0 {
				w = 256
			}
			if w > bw {
				best, bw = i, w
			}
		}
		if best >= 0 {
			e := trayIco[6+16*best:]
			sz, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
			if int(off+sz) <= len(trayIco) {
				logoSrc, _ = png.Decode(bytes.NewReader(trayIco[off : off+sz]))
			}
		}
	}
	var im *image.NRGBA
	if logoSrc != nil {
		im = shrink(logoSrc, n)
	}
	logoCache[n] = im
	return im
}

var appIconCache = map[string]*image.NRGBA{}

func appIcon(key string, on bool, n int) *image.NRGBA {
	k := fmt.Sprintf("%s-%v-%d", key, on, n)
	if im, ok := appIconCache[k]; ok {
		return im
	}
	im := menuIcon(key, on, n)
	appIconCache[k] = im
	return im
}

// ---------- 트레이 창 ----------

type hit struct {
	r   rectf
	act string
}

func hitAt(hs []hit, x, y float64) string {
	for i := len(hs) - 1; i >= 0; i-- {
		if hs[i].r.has(x, y) {
			return hs[i].act
		}
	}
	return ""
}

type flyModel struct {
	apps     []appState
	stay     bool
	ai       aiProg
	aiHas    bool // MineMediaMCP 가 깔려 있음
	aiUp     bool // AI 도우미 켜짐
	aiMini   bool // 일할 때 작은 창
	actBar   bool // Claude 작업 중 표시
	voice    bool // 음성 명령 단축키
	micShare bool // 다른 앱과 마이크 같이 쓰기
}

type flyout struct {
	sc           float64
	th           theme
	te           textEng
	m            flyModel
	open         string // 펼친 카드: "app:music"
	hover, press string
	scroll       float64
	maxH         float64 // 패널 최대 높이(px)
	hits         []hit
	W, H         int
	panel, view  rectf
	contentH     float64
}

const (
	flyWdp    = 372.0
	flyMdp    = 22.0 // 그림자 자리
	flyHeadDp = 66.0
	flyFootDp = 60.0
	flyRadDp  = 8.0
)

var appInfo = map[string][2]string{
	"music":    {"MineMusicPlayer", "음악 플레이어"},
	"tubedeck": {"TubeDeck", "영상 플레이어"},
	"viewer":   {"MineImageViewer", "사진 뷰어"},
	"pc":       {"PC 리모컨", "폰으로 PC 조작"},
}

func appTitle(s appState) (string, string) {
	if v, ok := appInfo[s.Key]; ok {
		return v[0], v[1]
	}
	return s.Name, ""
}

func (f *flyout) dp(v float64) float64 { return v * f.sc }

func (f *flyout) layout() {
	m := math.Round(f.dp(flyMdp))
	pw := math.Round(f.dp(flyWdp))
	head, foot := math.Round(f.dp(flyHeadDp)), math.Round(f.dp(flyFootDp))
	f.panel = rectf{m, m, pw, 1e5}
	f.view = rectf{m, m + head, pw, 1e5}
	sv := f.scroll
	f.scroll = 0
	f.build(nil)
	vh := f.contentH
	if f.maxH > 0 && head+vh+foot > f.maxH {
		vh = math.Max(f.dp(140), f.maxH-head-foot)
	}
	f.view.H = math.Round(vh)
	f.panel.H = head + f.view.H + foot
	f.scroll = math.Max(0, math.Min(sv, f.contentH-f.view.H))
	f.W, f.H = int(pw+2*m), int(f.panel.H+2*m)
}

func (f *flyout) addHit(r rectf, act string, clip bool) {
	if clip {
		r = r.cut(f.view)
	}
	if r.W > 0 && r.H > 0 {
		f.hits = append(f.hits, hit{r, act})
	}
}

func (f *flyout) on(act string) (hov, prs bool) {
	return f.hover == act && (f.press == "" || f.press == act), f.press == act && f.hover == act
}

func (f *flyout) summary() string {
	inst, run := 0, 0
	for _, s := range f.m.apps {
		if s.Installed {
			inst++
			if s.Running {
				run++
			}
		}
	}
	switch {
	case inst == 0:
		return "설치된 앱이 없어요"
	case run == 0:
		return fmt.Sprintf("앱 %d개 · 모두 꺼져 있어요", inst)
	}
	return fmt.Sprintf("앱 %d개 · %d개 실행 중", inst, run)
}

func (f *flyout) build(c *canvas) {
	t, dp := f.th, f.dp
	f.hits = f.hits[:0]
	P := f.panel
	rad := dp(flyRadDp)
	if c != nil {
		c.noClip()
		c.fill(c.full(), t.bg)
		if im := logoImg(int(math.Round(dp(34)))); im != nil {
			c.img(im, P.X+dp(18), P.Y+dp(16))
		}
		c.te.text(c, "MineMedia", 15.5*f.sc, 600, t.text, rectf{P.X + dp(62), P.Y + dp(14), P.W - dp(78), dp(21)}, 0)
		c.te.text(c, f.summary(), 12*f.sc, 400, t.text2, rectf{P.X + dp(62), P.Y + dp(35), P.W - dp(78), dp(17)}, 0)
	}

	V := f.view
	if c != nil {
		c.push(V)
	}
	y := V.Y - f.scroll
	x, w := P.X+dp(12), P.W-dp(24)
	y = f.section(c, "앱", y)
	n := 0
	for i, s := range f.m.apps {
		if !s.Installed {
			continue
		}
		n++
		y = f.appCard(c, i, s, x, y, w) + dp(4)
	}
	if n == 0 {
		if c != nil {
			r := rectf{x, y, w, dp(52)}
			c.rr(r, dp(6), t.card)
			c.te.text(c, "설치된 프로그램이 없어요", 13*f.sc, 400, t.text2, r, 1)
		}
		y += dp(56)
	}
	if f.m.aiHas && f.m.ai.Phase == "off" { // 로컬 AI 를 지워 둠: AI 칸 없이 'Claude 작업 중 표시' 한 줄만
		y += dp(6)
		y = f.section(c, "Claude", y)
		r := rectf{x, y, w, dp(40)}
		if c != nil {
			c.rr(r, dp(6), t.card)
			hov, prs := f.on("actbar")
			if prs {
				c.rr(rectf{x + dp(4), y + dp(3), w - dp(8), dp(34)}, dp(5), t.press)
			}
			sw := rectf{x + dp(14), y + (dp(40)-dp(20))/2, dp(40), dp(20)}
			c.toggle(t, sw, f.m.actBar, hov, f.sc)
			c.te.text(c, "Claude 작업 중 표시 (화면 위)", 12.5*f.sc, 400, t.text, rectf{sw.X + sw.W + dp(10), y, w - dp(80), dp(40)}, 0)
		}
		f.addHit(r, "actbar", true)
		y += dp(44)
	} else if f.m.aiHas {
		y += dp(6)
		y = f.section(c, "AI", y)
		y = f.aiCard(c, x, y, w) + dp(4)
	}
	y += dp(10)
	f.contentH = y + f.scroll - V.Y
	if c != nil {
		c.pop()
		if f.contentH > V.H+1 { // 스크롤 막대
			th := math.Max(dp(28), V.H*V.H/f.contentH)
			ty := V.Y + dp(4) + (V.H-dp(8)-th)*f.scroll/(f.contentH-V.H)
			c.rr(rectf{P.X + P.W - dp(7), ty, dp(3), th}, dp(1.5), t.text3.a(0.7))
		}
	}

	// 바닥
	F := rectf{P.X, V.Y + V.H, P.W, P.Y + P.H - (V.Y + V.H)}
	sw := rectf{F.X + dp(18), F.Y + (F.H-dp(20))/2, dp(40), dp(20)}
	stayR := rectf{F.X + dp(8), F.Y + dp(8), dp(210), F.H - dp(16)}
	running := false
	for _, s := range f.m.apps {
		running = running || s.Running
	}
	ql := "트레이 닫기"
	if running {
		ql = "모두 끝내기"
	}
	tw := f.te.measure(ql, 13*f.sc, 400)
	br := rectf{F.X + F.W - dp(16) - tw - dp(34), F.Y + (F.H-dp(32))/2, tw + dp(34), dp(32)}
	if c != nil {
		c.push(F)
		c.rr(P, rad, t.foot)
		c.pop()
		c.hline(F.X, F.Y, F.W, t.line, math.Max(1, math.Round(dp(1))))
		hov, prs := f.on("stay")
		if prs {
			c.rr(stayR, dp(5), t.press)
		}
		c.toggle(t, sw, f.m.stay, hov, f.sc)
		c.te.text(c, "항상 트레이에 두기", 13*f.sc, 400, t.text, rectf{sw.X + sw.W + dp(12), F.Y, dp(150), F.H}, 0)
		hov, prs = f.on("quit")
		c.button(t, br, ql, false, hov, prs, f.sc)
		c.noClip()
		c.rrStroke(P, rad, math.Max(1, math.Round(dp(1))), t.border)
	}
	f.addHit(stayR, "stay", false)
	f.addHit(br, "quit", false)
}

func (f *flyout) section(c *canvas, label string, y float64) float64 {
	if c != nil {
		c.te.text(c, label, 12*f.sc, 600, f.th.text2, rectf{f.panel.X + dp1(f, 17), y + dp1(f, 6), dp1(f, 200), dp1(f, 20)}, 0)
	}
	return y + f.dp(30)
}

func dp1(f *flyout, v float64) float64 { return v * f.sc }

// 카드 머리 (마우스를 올리면 밝게 · 펼쳐져 있으면 위쪽만 둥글게)
func (f *flyout) cardBase(c *canvas, card, head rectf, act string) {
	t, rad := f.th, f.dp(6)
	c.rr(card, rad, t.card)
	if card.H > head.H+0.5 { // 펼친 부분
		c.push(rectf{card.X, head.Y + head.H, card.W, card.H - head.H})
		c.rr(card, rad, t.card2)
		c.pop()
		c.hline(card.X, head.Y+head.H, card.W, t.line, math.Max(1, math.Round(f.dp(1))))
	}
	hov, prs := f.on(act)
	if hov || prs {
		k := t.hover
		if prs {
			k = t.press
		}
		c.push(head)
		c.rr(card, rad, k)
		c.pop()
	}
	c.rrStroke(card, rad, math.Max(1, math.Round(f.dp(1))), t.cardLine)
}

type subRow struct {
	kind   int // 0 항목, 1 안내 글, 2 줄
	label  string
	sub    string
	act    string
	toggle bool
	on     bool
	danger bool
	accent bool
	h      float64
}

func (f *flyout) subRows(rows []subRow, c *canvas, x, y, w float64) float64 {
	t, dp, sc := f.th, f.dp, f.sc
	y += dp(5)
	for _, r := range rows {
		rr := rectf{x, y, w, r.h}
		switch r.kind {
		case 2:
			if c != nil {
				c.hline(x+dp(58), y+r.h/2, w-dp(74), t.line, math.Max(1, math.Round(dp(1))))
			}
		case 1:
			if c != nil {
				c.te.text(c, r.label, 12*sc, 400, t.text2, rectf{x + dp(58), y, w - dp(74), r.h}, 0)
			}
		default:
			hov, prs := f.on(r.act)
			if c != nil {
				hr := rectf{x + dp(6), y + dp(1), w - dp(12), r.h - dp(2)}
				if prs {
					c.rr(hr, dp(5), t.press)
				} else if hov {
					c.rr(hr, dp(5), t.hover)
				}
				k := t.text
				if r.danger {
					k = t.bad
				} else if r.accent {
					k = t.accent
				}
				right := dp(16)
				if r.toggle || r.on {
					right = dp(70)
				}
				if r.sub != "" {
					c.te.text(c, r.label, 13*sc, 400, k, rectf{x + dp(58), y + dp(5), w - dp(58) - right, dp(19)}, 0)
					c.te.text(c, r.sub, 11.5*sc, 400, t.text3, rectf{x + dp(58), y + dp(24), w - dp(58) - right, dp(16)}, 0)
				} else {
					c.te.text(c, r.label, 13*sc, 400, k, rectf{x + dp(58), y, w - dp(58) - right, r.h}, 0)
				}
				if r.toggle {
					c.toggle(t, rectf{x + w - dp(56), y + (r.h-dp(20))/2, dp(40), dp(20)}, r.on, hov, sc)
				} else if r.on {
					c.check(x+w-dp(30), y+r.h/2, t.accent, sc, 1.6*sc)
				}
			}
			f.addHit(rr, r.act, true)
		}
		y += r.h
	}
	return y + dp(5)
}

func rowsH(rows []subRow, f *flyout) float64 {
	h := f.dp(10)
	for _, r := range rows {
		h += r.h
	}
	return h
}

func (f *flyout) appRows(i int, s appState) []subRow {
	var rows []subRow
	if s.Menu == nil {
		return nil
	}
	for _, it := range s.Menu.Items {
		switch {
		case it.Sep:
			if len(rows) > 0 && rows[len(rows)-1].kind != 2 {
				rows = append(rows, subRow{kind: 2, h: f.dp(9)})
			}
		case it.ID <= 0 || it.ID >= idLaunch:
		case it.Disabled:
			rows = append(rows, subRow{kind: 1, label: it.Label, h: f.dp(30)})
		default:
			act := fmt.Sprintf("item:%d:%d", i, it.ID)
			if it.Toggle {
				act = fmt.Sprintf("tog:%d:%d", i, it.ID)
			}
			rows = append(rows, subRow{label: it.Label, act: act, toggle: it.Toggle, on: it.Checked,
				danger: strings.HasSuffix(it.Label, "끝내기"), h: f.dp(38)})
		}
	}
	for len(rows) > 0 && rows[len(rows)-1].kind == 2 {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func (f *flyout) appCard(c *canvas, i int, s appState, x, y, w float64) float64 {
	t, dp, sc := f.th, f.dp, f.sc
	headH := dp(60)
	rows := f.appRows(i, s)
	more := s.Running && len(rows) > 0
	open := more && f.open == "app:"+s.Key
	h := headH
	if open {
		h += rowsH(rows, f)
	}
	card, head := rectf{x, y, w, h}, rectf{x, y, w, headH}
	body := fmt.Sprintf("launch:%d", i)
	if s.Running {
		body = fmt.Sprintf("open:%d", i)
	}
	chevAct := "exp:app:" + s.Key
	chev := rectf{x + w - dp(46), y + dp(14), dp(34), dp(32)}
	name, desc := appTitle(s)
	if c != nil {
		f.cardBase(c, card, head, body)
		n := int(math.Round(dp(32)))
		c.img(appIcon(s.Key, s.Running, n), x+dp(14), y+(headH-float64(n))/2)
		right := dp(16)
		if more {
			right = dp(52)
		}
		var pill rectf
		if !s.Running {
			tw := f.te.measure("실행", 12.5*sc, 600)
			pill = rectf{x + w - dp(14) - tw - dp(28), y + (headH-dp(28))/2, tw + dp(28), dp(28)}
			right = pill.W + dp(24)
		}
		c.te.text(c, name, 14*sc, 600, t.text, rectf{x + dp(58), y + dp(11), w - dp(58) - right, dp(20)}, 0)
		st := rectf{x + dp(58), y + dp(31), w - dp(58) - right, dp(18)}
		if s.Running {
			line := "실행 중"
			if s.Menu != nil {
				if k := strings.Index(s.Menu.Tip, " — "); k >= 0 {
					line = strings.TrimSpace(s.Menu.Tip[k+len(" — "):])
				}
			}
			c.circle(st.X+dp(3.5), st.Y+st.H/2, dp(3.5), t.ok)
			st.X += dp(12)
			st.W -= dp(12)
			c.te.text(c, line, 12*sc, 400, t.text2, st, 0)
		} else {
			c.te.text(c, "꺼짐 · "+desc, 12*sc, 400, t.text3, st, 0)
			hov, _ := f.on(body)
			k := t.accent.a(0.13)
			if hov {
				k = t.accent.a(0.22)
			}
			c.rr(pill, pill.H/2, k)
			c.te.text(c, "실행", 12.5*sc, 600, t.accent, pill, 1)
		}
		if more {
			hov, prs := f.on(chevAct)
			if prs {
				c.rr(chev, dp(5), t.press)
			} else if hov {
				c.rr(chev, dp(5), t.hover)
			}
			d := 0
			if open {
				d = 1
			}
			c.chevron(chev.X+chev.W/2, chev.Y+chev.H/2, d, t.text2, sc)
		}
	}
	f.addHit(head, body, true)
	if more {
		f.addHit(chev, chevAct, true)
	}
	if open {
		if c != nil {
			c.push(card)
		}
		f.subRows(rows, c, x, y+headH, w)
		if c != nil {
			c.pop()
		}
	}
	return y + h
}

func (f *flyout) aiCard(c *canvas, x, y, w float64) float64 {
	t, dp, sc := f.th, f.dp, f.sc
	p := f.m.ai
	var stopHits []rectf // 작업 줄의 [■ 멈추기] (카드 전체보다 뒤에 넣어야 먼저 잡힘)
	busy := p.Phase == "setup" || p.Phase == "models"
	headH := dp(60)
	if busy {
		headH = dp(70)
	}
	recY := y + headH - dp(6)
	if p.Rec != "" {
		headH += dp(24)
	}
	work := p.Work
	if p.Phase == "models" { // 모델 받기는 위 막대로 이미 보임
		var ww []aiWork
		for _, x := range work {
			if x.Title != aiKindName["warmup"] {
				ww = append(ww, x)
			}
		}
		work = ww
	}
	more := 0
	if len(work) > 4 {
		more, work = len(work)-4, work[:4]
	}
	miniY := y + headH
	headH += dp(36)
	actY := y + headH
	headH += dp(36)
	voiceY := y + headH
	headH += dp(46) // 두 줄: '음성 명령' + 단축키·이름 (12-20 사용자: 한 줄이면 다 안 보임)
	shareY := y + headH
	if f.m.voice {
		headH += dp(46)
	}
	recBY := y + headH
	headH += dp(42)
	delY := y + headH // '로컬 AI 지우기' (받는 중에는 안 보임)
	if !busy {
		headH += dp(30)
	}
	workY := y + headH
	if len(work) > 0 {
		headH += dp(6) + float64(len(work))*dp(44)
		if more > 0 {
			headH += dp(20)
		}
		headH += dp(6)
	}
	card := rectf{x, y, w, headH}
	if c != nil {
		f.cardBase(c, card, card, "aiprog")
		c.badge(rectf{x + dp(14), y + (dp(60)-dp(32))/2, dp(32), dp(32)}, rgb(0x8b5cf6), rgb(0x3b82f6), "AI", sc)
		c.te.text(c, "MineMedia AI", 14*sc, 600, t.text, rectf{x + dp(58), y + dp(11), w - dp(100), dp(20)}, 0)
		st := rectf{x + dp(58), y + dp(31), w - dp(100), dp(18)}
		switch p.Phase {
		case "setup", "models":
			c.te.text(c, p.Short, 12*sc, 400, t.text2, st, 0)
			bar := rectf{x + dp(58), y + dp(54), w - dp(100), dp(4)}
			c.rr(bar, bar.H/2, t.track)
			if p.Percent > 0 {
				fw := math.Max(bar.H, bar.W*math.Min(100, p.Percent)/100)
				c.rr(rectf{bar.X, bar.Y, fw, bar.H}, bar.H/2, t.accent)
			}
		case "done":
			s := "준비됨 · 쓸 때 저절로 켜짐"
			if f.m.aiUp {
				s = "준비됨 · 켜져 있음"
			}
			c.circle(st.X+dp(3.5), st.Y+st.H/2, dp(3.5), t.ok)
			c.te.text(c, s, 12*sc, 400, t.text2, rectf{st.X + dp(12), st.Y, st.W - dp(12), st.H}, 0)
		case "error":
			c.te.text(c, "받기가 멈췄어요 · 눌러서 이어 받기", 12*sc, 400, t.bad, st, 0)
		default:
			s := p.Short
			if s == "" {
				s = "준비 상태 보기"
			}
			c.te.text(c, s+" · 눌러서 받기", 12*sc, 400, t.text2, st, 0)
		}
		c.chevron(x+w-dp(26), y+dp(30), 2, t.text2, sc)
		{
			mr := rectf{x + dp(8), miniY, w - dp(16), dp(34)}
			hov, prs := f.on("aimini")
			if prs {
				c.rr(mr, dp(5), t.press)
			}
			sw := rectf{x + dp(14), miniY + (dp(34)-dp(20))/2, dp(40), dp(20)}
			c.toggle(t, sw, f.m.aiMini, hov, sc)
			c.te.text(c, "일할 때 작은 창으로 보기", 12.5*sc, 400, t.text, rectf{sw.X + sw.W + dp(10), miniY, w - dp(80), dp(34)}, 0)
		}
		{
			mr := rectf{x + dp(8), actY, w - dp(16), dp(34)}
			hov, prs := f.on("actbar")
			if prs {
				c.rr(mr, dp(5), t.press)
			}
			sw := rectf{x + dp(14), actY + (dp(34)-dp(20))/2, dp(40), dp(20)}
			c.toggle(t, sw, f.m.actBar, hov, sc)
			c.te.text(c, "Claude 작업 중 표시 (화면 위)", 12.5*sc, 400, t.text, rectf{sw.X + sw.W + dp(10), actY, w - dp(80), dp(34)}, 0)
		}
		{
			mr := rectf{x + dp(8), voiceY, w - dp(16), dp(44)}
			hov, prs := f.on("voice")
			if prs {
				c.rr(mr, dp(5), t.press)
			}
			sw := rectf{x + dp(14), voiceY + (dp(44)-dp(20))/2, dp(40), dp(20)}
			c.toggle(t, sw, f.m.voice, hov, sc)
			tx := rectf{sw.X + sw.W + dp(10), voiceY + dp(4), w - dp(184), dp(20)}
			c.te.text(c, "음성 명령", 12.5*sc, 400, t.text, tx, 0)
			if f.m.voice { // 마이크 소리 크기 막대 (들어오지 않으면 흐린 빈 막대)
				lv, live := micLevel()
				bar := rectf{tx.X + dp(70), voiceY + dp(11), dp(84), dp(5)}
				c.rr(bar, bar.H/2, t.track)
				if live {
					k := t.ok
					if lv > 0.97 { // 거의 꽉 참: 소리가 너무 큼
						k = t.bad
					}
					c.rr(rectf{bar.X, bar.Y, math.Max(bar.H, bar.W*lv), bar.H}, bar.H/2, k)
				}
			}
			sub := "꺼 둠"
			if f.m.voice {
				sub = voiceKeyName() + wakeLabel()
			}
			c.te.text(c, sub, 11*sc, 400, t.text2, rectf{tx.X, tx.Y + dp(18), tx.W, dp(18)}, 0)
			br := rectf{x + w - dp(110), voiceY + dp(10), dp(96), dp(24)}
			hov2, prs2 := f.on("voicecfg")
			c.button(t, br, "내 명령…", false, hov2, prs2, sc*0.85)
		}
		if f.m.voice {
			mr := rectf{x + dp(8), shareY, w - dp(16), dp(44)}
			hov, prs := f.on("micshare")
			if prs {
				c.rr(mr, dp(5), t.press)
			}
			sw := rectf{x + dp(14), shareY + (dp(44)-dp(20))/2, dp(40), dp(20)}
			c.toggle(t, sw, f.m.micShare, hov, sc)
			tx := rectf{sw.X + sw.W + dp(10), shareY + dp(4), w - dp(80), dp(20)}
			c.te.text(c, "다른 앱과 마이크 같이 쓰기", 12.5*sc, 400, t.text, tx, 0)
			sub := "꺼 둠: 다른 앱이 마이크를 쓰면 이름 듣기를 쉼"
			if f.m.micShare {
				sub = "통화·녹음 중에도 이름을 들음"
			} else if wakePausedFor() != "" {
				sub = "쉬는 중: " + wakePausedFor() + " 이(가) 마이크를 씀"
			}
			c.te.text(c, sub, 11*sc, 400, t.text2, rectf{tx.X, tx.Y + dp(18), tx.W, dp(18)}, 0)
		}
		{
			hov, prs := f.on("recbox")
			br := rectf{x + dp(14), recBY, w - dp(28), dp(34)}
			c.button(t, br, "", false, hov, prs, sc)
			c.circle(br.X+dp(18), br.Y+br.H/2, dp(5.5), rgb(0xe5383b))
			c.te.text(c, "화면 녹화…", 13*sc, 600, t.text, rectf{br.X + dp(32), br.Y, br.W - dp(40), br.H}, 0)
			c.te.text(c, "창을 골라 녹화 · 재생에 맞춰", 11.5*sc, 400, t.text2, rectf{br.X, br.Y, br.W - dp(12), br.H}, 2)
		}
		if len(work) > 0 {
			yy := workY + dp(6)
			c.rr(rectf{x + dp(14), workY, w - dp(28), dp(1)}, 0, t.text3.a(0.35))
			for _, wk := range work {
				col := t.accent
				if wk.Queued {
					col = t.text3
				}
				if wk.Warn {
					col = t.bad
				}
				c.circle(x+dp(20), yy+dp(11), dp(3.5), col)
				tw, px := w-dp(100), x+w-dp(66)
				if wk.Stop != "" {
					tw, px = w-dp(166), x+w-dp(132)
					br := rectf{x + w - dp(80), yy, dp(64), dp(20)}
					hov, prs := f.on("stop:" + wk.Stop)
					c.button(t, br, "■ 멈추기", false, hov, prs, sc*0.8)
					stopHits = append(stopHits, br)
				}
				c.te.text(c, wk.Title, 12.5*sc, 600, t.text, rectf{x + dp(32), yy + dp(2), tw, dp(18)}, 0)
				if wk.Percent >= 0 {
					c.te.text(c, fmt.Sprintf("%.0f%%", wk.Percent), 12*sc, 600, t.text2, rectf{px, yy + dp(2), dp(50), dp(18)}, 2)
				}
				c.te.text(c, wk.Msg, 11.5*sc, 400, t.text2, rectf{x + dp(32), yy + dp(20), w - dp(48), dp(16)}, 0)
				if wk.Percent >= 0 {
					bar := rectf{x + dp(32), yy + dp(38), w - dp(48), dp(3)}
					c.rr(bar, bar.H/2, t.track)
					fw := math.Max(bar.H, bar.W*math.Min(100, wk.Percent)/100)
					c.rr(rectf{bar.X, bar.Y, fw, bar.H}, bar.H/2, col)
				}
				yy += dp(44)
			}
			if more > 0 {
				c.te.text(c, fmt.Sprintf("외 %d개", more), 11.5*sc, 400, t.text2, rectf{x + dp(32), yy, w - dp(48), dp(18)}, 0)
			}
		}
		if !busy {
			dr := rectf{x + dp(14), delY, w - dp(28), dp(26)}
			hov, prs := f.on("aidel")
			if prs {
				c.rr(dr, dp(5), t.press)
			} else if hov {
				c.rr(dr, dp(5), t.hover)
			}
			c.te.text(c, "로컬 AI 지우기 (모델·목소리, 수 GB)", 12*sc, 400, t.bad, rectf{dr.X + dp(6), dr.Y, dr.W - dp(12), dr.H}, 0)
		}
		if p.Rec != "" {
			rr := rectf{x + dp(58), recY, w - dp(100), dp(18)}
			c.circle(rr.X+dp(4), rr.Y+rr.H/2, dp(4.5), t.bad)
			c.te.text(c, p.Rec, 12*sc, 600, t.bad, rectf{rr.X + dp(14), rr.Y, rr.W - dp(14), rr.H}, 0)
		}
	}
	// 나중에 넣은 것이 먼저 잡힘(hitAt) → 카드 전체를 먼저, 안쪽 단추를 뒤에
	f.addHit(card, "aiprog", true)
	f.addHit(rectf{x + dp(14), recBY, w - dp(28), dp(34)}, "recbox", true)
	f.addHit(rectf{x + dp(8), miniY, w - dp(16), dp(34)}, "aimini", true)
	f.addHit(rectf{x + dp(8), actY, w - dp(16), dp(34)}, "actbar", true)
	if !busy {
		f.addHit(rectf{x + dp(14), delY, w - dp(28), dp(26)}, "aidel", true)
	}
	f.addHit(rectf{x + dp(8), voiceY, w - dp(16), dp(44)}, "voice", true)
	f.addHit(rectf{x + w - dp(110), voiceY + dp(10), dp(96), dp(24)}, "voicecfg", true)
	if f.m.voice {
		f.addHit(rectf{x + dp(8), shareY, w - dp(16), dp(44)}, "micshare", true)
	}
	for _, r := range stopHits {
		f.addHit(r, "stop:songid", true)
	}
	return y + headH
}

// ---------- AI 준비 창 ----------

type aiPanel struct {
	sc           float64
	th           theme
	te           textEng
	p            aiProg
	hover, press string
	hits         []hit
	W, H         int
	panel        rectf
	titleH       float64
}

const aiWdp = 460.0

func (a *aiPanel) dp(v float64) float64 { return v * a.sc }

func (a *aiPanel) layout() {
	m := math.Round(a.dp(flyMdp))
	pw := math.Round(a.dp(aiWdp))
	a.panel = rectf{m, m, pw, 1e5}
	a.panel.H = math.Round(a.build(nil))
	a.W, a.H = int(pw+2*m), int(a.panel.H+2*m)
}

func (a *aiPanel) on(act string) (bool, bool) {
	return a.hover == act && (a.press == "" || a.press == act), a.press == act && a.hover == act
}

func (a *aiPanel) build(c *canvas) float64 {
	t, dp, sc := a.th, a.dp, a.sc
	P := a.panel
	rad := dp(flyRadDp)
	a.hits = a.hits[:0]
	p := a.p
	busy := p.Phase == "setup" || p.Phase == "models"
	a.titleH = dp(40)
	cr := rectf{P.X + P.W - dp(46), P.Y, dp(46), a.titleH}
	if c != nil {
		c.noClip()
		c.fill(c.full(), t.bg)
		if im := logoImg(int(math.Round(dp(16)))); im != nil {
			c.img(im, P.X+dp(14), P.Y+(a.titleH-dp(16))/2)
		}
		c.te.text(c, "MineMedia AI 준비", 12*sc, 400, t.text2, rectf{P.X + dp(40), P.Y, dp(240), a.titleH}, 0)
		hov, prs := a.on("close")
		xk := t.text2
		if hov || prs {
			k := rgb(0xc42b1c)
			if prs {
				k = k.a(0.8)
			}
			c.push(cr)
			c.rr(P, rad, k)
			c.pop()
			xk = rgb(0xffffff)
		}
		cx, cy, d := cr.X+cr.W/2, cr.Y+cr.H/2, 4.6*sc
		c.segs([][4]float64{{cx - d, cy - d, cx + d, cy + d}, {cx - d, cy + d, cx + d, cy - d}}, 1.1*sc, xk)
	}
	a.hits = append(a.hits, hit{cr, "close"})

	bx, bw := P.X+dp(24), P.W-dp(48)
	y := P.Y + a.titleH + dp(10)
	// 상태 그림 + 제목
	ic := rectf{bx, y, dp(32), dp(32)}
	tx, tw := bx+dp(48), bw-dp(48)
	th := a.te.wrap(nil, p.Title, 17*sc, 600, t.text, rectf{tx, 0, tw, 0})
	ty := y + math.Max(0, (dp(32)-th)/2)
	if c != nil {
		cx, cy, r := ic.X+ic.W/2, ic.Y+ic.H/2, ic.W/2
		switch p.Phase {
		case "done":
			c.circle(cx, cy, r, t.ok)
			c.check(cx, cy, onColor(t.ok), sc, 2*sc)
		case "error":
			c.circle(cx, cy, r, t.bad)
			k := onColor(t.bad)
			c.segs([][4]float64{{cx, cy - 7*sc, cx, cy + 2*sc}}, 2.2*sc, k)
			c.circle(cx, cy+6.5*sc, 1.4*sc, k)
		default:
			k := t.accent
			if !busy {
				k = t.text3
			}
			c.circle(cx, cy, r, k)
			ok := onColor(k)
			c.segs([][4]float64{{cx, cy - 7*sc, cx, cy + 6*sc}}, 2*sc, ok)
			c.segs(poly(cx-5*sc, cy+1.5*sc, cx, cy+6.5*sc, cx+5*sc, cy+1.5*sc), 2*sc, ok)
		}
		k := t.text
		if p.Phase == "error" {
			k = t.bad
		}
		a.te.wrap(c, p.Title, 17*sc, 600, k, rectf{tx, ty, tw, th})
	}
	y = math.Max(y+dp(32), ty+th) + dp(16)
	if p.Percent >= 0 {
		bar := rectf{bx, y, bw, dp(6)}
		if c != nil {
			c.rr(bar, bar.H/2, t.track)
			if p.Percent > 0 {
				k := t.accent
				if p.Phase == "done" {
					k = t.ok
				}
				c.rr(rectf{bar.X, bar.Y, math.Max(bar.H, bar.W*math.Min(100, p.Percent)/100), bar.H}, bar.H/2, k)
			}
			c.te.text(c, fmt.Sprintf("%.0f%%", p.Percent), 13*sc, 600, t.text, rectf{bx, y + dp(12), dp(80), dp(18)}, 0)
			if busy {
				c.te.text(c, phaseStep(p), 12*sc, 400, t.text3, rectf{bx + dp(80), y + dp(12), bw - dp(80), dp(18)}, 2)
			}
		}
		y += dp(12) + dp(18) + dp(12)
	}
	if strings.TrimSpace(p.Detail) != "" {
		dh := a.te.wrap(c, p.Detail, 12.5*sc, 400, t.text2, rectf{bx, y, bw, 0})
		y += dh + dp(18)
	} else {
		y += dp(6)
	}
	// 바닥: 단추
	fh := dp(64)
	F := rectf{P.X, y, P.W, fh}
	closeL := "닫기"
	startL := ""
	switch p.Phase {
	case "idle":
		startL = "받기 시작"
	case "error":
		startL = "이어 받기"
	}
	bh := dp(32)
	cw := a.te.measure(closeL, 13*sc, 400) + dp(40)
	cbr := rectf{F.X + F.W - dp(20) - math.Max(cw, dp(96)), F.Y + (fh-bh)/2, math.Max(cw, dp(96)), bh}
	var sbr rectf
	if startL != "" {
		sw := math.Max(a.te.measure(startL, 13*sc, 600)+dp(40), dp(110))
		sbr = rectf{cbr.X - dp(8) - sw, cbr.Y, sw, bh}
	}
	if c != nil {
		c.push(F)
		c.rr(P, rad, t.foot)
		c.pop()
		c.hline(F.X, F.Y, F.W, t.line, math.Max(1, math.Round(dp(1))))
		if busy {
			c.te.text(c, "창을 닫아도 받기는 계속돼요", 12*sc, 400, t.text3, rectf{F.X + dp(24), F.Y, dp(220), fh}, 0)
		}
		hov, prs := a.on("hide")
		c.button(t, cbr, closeL, startL == "", hov, prs, sc)
		if startL != "" {
			hov, prs = a.on("start")
			c.button(t, sbr, startL, true, hov, prs, sc)
		}
		c.noClip()
		c.rrStroke(P, rad, math.Max(1, math.Round(dp(1))), t.border)
	}
	a.hits = append(a.hits, hit{cbr, "hide"})
	if startL != "" {
		a.hits = append(a.hits, hit{sbr, "start"})
	}
	return y + fh - P.Y
}

func phaseStep(p aiProg) string {
	if p.Phase == "setup" {
		return "1단계 · 실행 환경"
	}
	return "2단계 · AI 모델"
}

// ---------- 시험 그림용 보기 자료 ----------

func sampleModel() flyModel {
	mk := func(key, name string, run bool, tip string, items ...menuItem) appState {
		s := appState{Key: key, Name: name, Installed: true, Running: run}
		if run {
			s.Menu = &appMenu{Tip: tip, Items: items}
		}
		return s
	}
	td := []menuItem{{ID: 19, Label: "오프라인 저장 중 3/12 · 45%", Disabled: true}, {ID: 20, Label: "오프라인 보관함 열기"}, {Sep: true},
		{ID: 1, Label: "열기"}, {ID: 2, Label: "폰 연결 QR"}, {Sep: true}, {ID: 3, Label: "시작할 때 리모컨 대기", Checked: true, Toggle: true}, {Sep: true}, {ID: 9, Label: "끝내기"}}
	mu := []menuItem{{ID: 1, Label: "열기"}, {ID: 2, Label: "폰 연결 QR"}, {Sep: true}, {ID: 3, Label: "시작할 때 리모컨 대기", Toggle: true}, {Sep: true}, {ID: 9, Label: "끝내기"}}
	return flyModel{
		apps: []appState{
			mk("music", "Music", true, "Music — 재생 중: 악동뮤지션 · 어떻게 이별까지 사랑하겠어, 널 사랑하는 거지", mu...),
			mk("tubedeck", "TubeDeck", true, "TubeDeck — 오프라인 저장 중 45%", td...),
			mk("viewer", "ImageViewer", false, ""),
			mk("pc", "RemoteCtrl", false, ""),
		},
		stay:  true,
		ai:    aiProg{Phase: "models", Title: "AI 모델 받는 중 (2/2)", Detail: "Qwen3-VL-8B-Instruct 받는 중 · 이번에 받은 양 12.4GB", Percent: 37, Short: "AI 모델 받는 중 37%"},
		aiHas: true, aiUp: true,
	}
}

// ---------- AI 작은 창 (MineMusic 미니 플레이어처럼 항상 위, 반투명, 끌어서 옮김) ----------

const miniWdp = 300.0

type miniPanel struct {
	sc           float64
	th           theme
	te           textEng
	p            aiProg
	hover, press string
	hits         []hit
	W, H         int
	panel        rectf
}

func (a *miniPanel) dp(v float64) float64 { return v * a.sc }

func (a *miniPanel) layout() {
	m := math.Round(a.dp(14))
	pw := math.Round(a.dp(miniWdp))
	a.panel = rectf{m, m, pw, 1e5}
	a.panel.H = math.Round(a.build(nil))
	a.W, a.H = int(pw+2*m), int(a.panel.H+2*m)
}

func (a *miniPanel) on(act string) (bool, bool) {
	return a.hover == act && (a.press == "" || a.press == act), a.press == act && a.hover == act
}

func (a *miniPanel) build(c *canvas) float64 {
	t, dp, sc := a.th, a.dp, a.sc
	P := a.panel
	a.hits = a.hits[:0]
	p := a.p
	work := p.Work
	more := 0
	if len(work) > 3 {
		more, work = len(work)-3, work[:3]
	}
	h := dp(34)
	if p.Rec != "" {
		h += dp(26)
	}
	if len(work) == 0 && p.Rec == "" {
		h += dp(26)
	}
	h += float64(len(work)) * dp(42)
	if more > 0 {
		h += dp(18)
	}
	h += dp(8)
	if c == nil {
		return h
	}
	P.H = h
	c.noClip()
	c.fill(c.full(), t.bg)
	c.badge(rectf{P.X + dp(10), P.Y + dp(8), dp(20), dp(20)}, rgb(0x8b5cf6), rgb(0x3b82f6), "AI", sc*0.62)
	c.te.text(c, "MineMedia AI", 12*sc, 600, t.text, rectf{P.X + dp(38), P.Y, dp(160), dp(34)}, 0)
	cr := rectf{P.X + P.W - dp(34), P.Y + dp(4), dp(28), dp(26)}
	hov, prs := a.on("close")
	xk := t.text2
	if hov || prs {
		k := rgb(0xc42b1c)
		if prs {
			k = k.a(0.8)
		}
		c.rr(cr, dp(5), k)
		xk = rgb(0xffffff)
	}
	cx, cy, d := cr.X+cr.W/2, cr.Y+cr.H/2, 4.0*sc
	c.segs([][4]float64{{cx - d, cy - d, cx + d, cy + d}, {cx - d, cy + d, cx + d, cy - d}}, 1.1*sc, xk)
	a.hits = append(a.hits, hit{cr, "close"})
	y := P.Y + dp(34)
	if p.Rec != "" {
		c.circle(P.X+dp(16), y+dp(11), dp(4.5), t.bad)
		c.te.text(c, p.Rec, 12*sc, 600, t.bad, rectf{P.X + dp(28), y + dp(2), P.W - dp(110), dp(18)}, 0)
		if p.RecID != "" {
			br := rectf{P.X + P.W - dp(80), y, dp(68), dp(22)}
			hov, prs := a.on("recstop")
			c.button(t, br, "■ 멈추기", false, hov, prs, sc*0.85)
			a.hits = append(a.hits, hit{br, "recstop"})
		}
		y += dp(26)
	}
	if len(work) == 0 && p.Rec == "" {
		c.te.text(c, "지금 하는 일 없음", 12*sc, 400, t.text2, rectf{P.X + dp(14), y, P.W - dp(28), dp(20)}, 0)
	}
	for _, wk := range work {
		col := t.accent
		if wk.Queued {
			col = t.text3
		}
		if wk.Warn {
			col = t.bad
		}
		c.circle(P.X+dp(16), y+dp(10), dp(3.5), col)
		tw, px := P.W-dp(86), P.X+P.W-dp(62)
		if wk.Stop != "" { // [■ 멈추기]
			tw, px = P.W-dp(150), P.X+P.W-dp(126)
			br := rectf{P.X + P.W - dp(74), y - dp(1), dp(62), dp(20)}
			hov, prs := a.on("stop:" + wk.Stop)
			c.button(t, br, "■ 멈추기", false, hov, prs, sc*0.8)
			a.hits = append(a.hits, hit{br, "stop:" + wk.Stop})
		}
		c.te.text(c, wk.Title, 12*sc, 600, t.text, rectf{P.X + dp(28), y + dp(1), tw, dp(18)}, 0)
		if wk.Percent >= 0 {
			c.te.text(c, fmt.Sprintf("%.0f%%", wk.Percent), 11.5*sc, 600, t.text2, rectf{px, y + dp(1), dp(50), dp(18)}, 2)
		}
		c.te.text(c, wk.Msg, 11*sc, 400, t.text2, rectf{P.X + dp(28), y + dp(18), P.W - dp(40), dp(16)}, 0)
		if wk.Percent >= 0 {
			bar := rectf{P.X + dp(28), y + dp(36), P.W - dp(40), dp(3)}
			c.rr(bar, bar.H/2, t.track)
			fw := math.Max(bar.H, bar.W*math.Min(100, wk.Percent)/100)
			c.rr(rectf{bar.X, bar.Y, fw, bar.H}, bar.H/2, col)
		}
		y += dp(42)
	}
	if more > 0 {
		c.te.text(c, fmt.Sprintf("외 %d개 · 트레이에서 모두 보기", more), 11*sc, 400, t.text2, rectf{P.X + dp(28), y, P.W - dp(40), dp(16)}, 0)
	}
	c.rrStroke(P, dp(flyRadDp), math.Max(1, math.Round(dp(1))), t.border)
	return h
}

// ---------- 화면 녹화 조절 상자 ----------

const recWdp = 380.0

type recPanel struct {
	sc           float64
	th           theme
	te           textEng
	s            recState
	hover, press string
	hits         []hit
	W, H         int
	panel        rectf
	titleH       float64
}

func (a *recPanel) dp(v float64) float64 { return v * a.sc }

func (a *recPanel) layout() {
	m := math.Round(a.dp(14))
	pw := math.Round(a.dp(recWdp))
	a.panel = rectf{m, m, pw, 1e5}
	a.panel.H = math.Round(a.build(nil))
	a.W, a.H = int(pw+2*m), int(a.panel.H+2*m)
}

func (a *recPanel) on(act string) (bool, bool) {
	return a.hover == act && (a.press == "" || a.press == act), a.press == act && a.hover == act
}

func recClock(d int) string {
	if d >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", d/3600, d/60%60, d%60)
	}
	return fmt.Sprintf("%02d:%02d", d/60, d%60)
}

// c == nil 이면 높이만 셈
func (a *recPanel) build(c *canvas) float64 {
	t, dp, sc := a.th, a.dp, a.sc
	P := a.panel
	a.hits = a.hits[:0]
	s := a.s
	red := rgb(0xe5383b)
	a.titleH = dp(44)
	y := P.Y + a.titleH
	draw := c != nil
	if draw {
		c.noClip()
		c.fill(c.full(), t.bg)
		c.circle(P.X+dp(20), P.Y+a.titleH/2, dp(6), red)
		c.te.text(c, "화면 녹화", 14*sc, 600, t.text, rectf{P.X + dp(34), P.Y, dp(200), a.titleH}, 0)
		cr := rectf{P.X + P.W - dp(44), P.Y + dp(6), dp(36), dp(32)}
		hov, prs := a.on("close")
		xk := t.text2
		if hov || prs {
			k := rgb(0xc42b1c)
			if prs {
				k = k.a(0.8)
			}
			c.rr(cr, dp(6), k)
			xk = rgb(0xffffff)
		}
		cx, cy, d := cr.X+cr.W/2, cr.Y+cr.H/2, 4.6*sc
		c.segs([][4]float64{{cx - d, cy - d, cx + d, cy + d}, {cx - d, cy + d, cx + d, cy - d}}, 1.1*sc, xk)
		a.hits = append(a.hits, hit{cr, "close"})
		c.hline(P.X, y, P.W, t.line, math.Max(1, math.Round(dp(1))))
	}
	x0, w0 := P.X+dp(16), P.W-dp(32)
	text := func(s string, size float64, wt int, k col, r rectf, al int) {
		if draw {
			c.te.text(c, s, size*sc, wt, k, r, al)
		}
	}
	btn := func(r rectf, label, act string, primary bool) {
		if draw {
			hov, prs := a.on(act)
			c.button(t, r, label, primary, hov, prs, sc)
		}
		a.hits = append(a.hits, hit{r, act})
	}
	redBtn := func(r rectf, label, act string) {
		if draw {
			hov, prs := a.on(act)
			k := red
			if prs {
				k = k.a(0.8)
			} else if hov {
				k = k.to(rgb(0xffffff), 0.12)
			}
			c.rr(r, dp(6), k)
			c.te.text(c, label, 14*sc, 600, rgb(0xffffff), r, 1)
		}
		a.hits = append(a.hits, hit{r, act})
	}
	y += dp(14)
	switch s.Phase {
	case "load", "":
		text("창 목록을 읽는 중… (AI 도우미를 켜는 중일 수 있어요)", 12.5, 400, t.text2, rectf{x0, y, w0, dp(24)}, 0)
		y += dp(36)
	case "pick":
		text("녹화할 창", 12, 600, t.text2, rectf{x0, y, dp(120), dp(20)}, 0)
		pk := "창을 눌러서 고르기"
		if s.Picking {
			pk = "취소"
		}
		pw := dp(130)
		pr := rectf{x0 + w0 - pw - dp(64), y - dp(3), pw, dp(26)}
		btn(pr, pk, "pickclick", false)
		btn(rectf{x0 + w0 - dp(58), y - dp(3), dp(58), dp(26)}, "새로 고침", "refresh", false)
		y += dp(30)
		if s.Picking {
			if draw {
				c.rr(rectf{x0, y, w0, dp(40)}, dp(6), t.accent.a(0.14))
			}
			text("녹화할 창을 한 번 눌러 주세요 (30초 안에)", 12.5, 600, t.accent, rectf{x0 + dp(12), y, w0 - dp(24), dp(40)}, 0)
			y += dp(48)
		}
		n := len(s.Wins)
		if n > 7 {
			n = 7
		}
		if n == 0 {
			text("보이는 창이 없습니다", 12.5, 400, t.text2, rectf{x0, y, w0, dp(30)}, 0)
			y += dp(34)
		}
		// 고른 창이 7개 밖이면 맨 아래 칸에 그 창을 보여 줌
		idx := make([]int, 0, n)
		for i := 0; i < n; i++ {
			idx = append(idx, i)
		}
		if s.Sel >= n && n > 0 {
			idx[n-1] = s.Sel
		}
		for _, i := range idx {
			w := s.Wins[i]
			r := rectf{x0, y, w0, dp(44)}
			act := fmt.Sprintf("win:%d", i)
			sel := i == s.Sel
			if draw {
				hov, prs := a.on(act)
				switch {
				case sel:
					c.rr(r, dp(6), t.accent.a(0.16))
					c.rrStroke(r, dp(6), math.Max(1, sc), t.accent)
				case prs:
					c.rr(r, dp(6), t.press)
				case hov:
					c.rr(r, dp(6), t.hover)
				}
			}
			k := t.text
			sub := w.Process
			if w.URL != "" {
				sub += " · " + w.URL
			}
			if w.Minimized {
				k, sub = t.text3, "최소화됨 — 창을 열어 두어야 녹화돼요 · "+sub
			}
			text(w.Title, 13, map[bool]int{true: 600, false: 400}[sel], k, rectf{x0 + dp(12), y + dp(4), w0 - dp(44), dp(20)}, 0)
			text(sub, 11, 400, t.text2, rectf{x0 + dp(12), y + dp(23), w0 - dp(44), dp(16)}, 0)
			if sel && draw {
				c.check(x0+w0-dp(18), y+dp(22), t.accent, sc, 1.6*sc)
			}
			a.hits = append(a.hits, hit{r, act})
			y += dp(46)
		}
		y += dp(8)
		text("사이트에서 튼 배속", 12, 600, t.text2, rectf{x0, y, dp(120), dp(26)}, 0)
		cx := x0 + dp(122)
		for _, v := range []float64{1, 1.5, 2, 4} {
			lb := fmt.Sprintf("%g배", v)
			r := rectf{cx, y, dp(50), dp(26)}
			act := fmt.Sprintf("speed:%g", v)
			if draw {
				hov, prs := a.on(act)
				if s.Speed == v {
					c.rr(r, r.H/2, t.accent)
					c.te.text(c, lb, 12*sc, 600, t.onAccent, r, 1)
				} else {
					c.rr(r, r.H/2, t.card)
					if hov || prs {
						c.rr(r, r.H/2, t.hover)
					}
					c.rrStroke(r, r.H/2, math.Max(1, sc), t.border)
					c.te.text(c, lb, 12*sc, 400, t.text, r, 1)
				}
			}
			a.hits = append(a.hits, hit{r, act})
			cx += dp(55)
		}
		y += dp(36)
		{
			r := rectf{x0, y, w0, dp(30)}
			hov, _ := a.on("waitplay")
			if draw {
				c.toggle(t, rectf{x0, y + dp(5), dp(40), dp(20)}, !s.NoWait, hov, sc)
			}
			text("재생에 맞춰 녹화 (멈추면 쉬고, 끝나면 저장)", 12.5, 400, t.text, rectf{x0 + dp(50), y, w0 - dp(50), dp(30)}, 0)
			a.hits = append(a.hits, hit{r, "waitplay"})
			y += dp(34)
		}
		text("녹화할 부분", 12, 600, t.text2, rectf{x0, y, dp(90), dp(30)}, 0)
		if s.Region != [4]int{} {
			text(fmt.Sprintf("%d×%d", s.RegionWH[0], s.RegionWH[1]), 12.5, 600, t.accent, rectf{x0 + dp(92), y, w0 - dp(250), dp(30)}, 0)
			btn(rectf{x0 + w0 - dp(150), y + dp(2), dp(82), dp(26)}, "다시 고르기", "region", false)
			btn(rectf{x0 + w0 - dp(62), y + dp(2), dp(62), dp(26)}, "창 전체", "regionclear", false)
			y += dp(36)
		} else {
			if s.Sel >= 0 {
				btn(rectf{x0 + w0 - dp(110), y + dp(2), dp(110), dp(26)}, "영역 고르기…", "region", false)
			}
			y += dp(34)
			r := rectf{x0, y, w0, dp(30)}
			hov, _ := a.on("crop")
			if draw {
				c.toggle(t, rectf{x0, y + dp(5), dp(40), dp(20)}, !s.NoCrop, hov, sc)
			}
			text("영상 부분만 자동으로 남기기", 12.5, 400, t.text, rectf{x0 + dp(50), y, w0 - dp(50), dp(30)}, 0)
			a.hits = append(a.hits, hit{r, "crop"})
			y += dp(36)
		}
		if s.Sel >= 0 && s.Sel < len(s.Wins) && localPlayers[strings.ToLower(s.Wins[s.Sel].Process)] {
			wh := a.te.wrap(nil, "PC 에 있는 파일을 틀고 있다면 녹화 대신 그 파일을 바로 쓰는 게 화질·속도 모두 좋아요 (Claude 에게 파일 경로를 알려 주세요)", 12*sc, 400, t.text, rectf{x0 + dp(10), 0, w0 - dp(20), 0})
			if draw {
				c.rr(rectf{x0, y, w0, wh + dp(14)}, dp(6), t.accent.a(0.12))
				a.te.wrap(c, "PC 에 있는 파일을 틀고 있다면 녹화 대신 그 파일을 바로 쓰는 게 화질·속도 모두 좋아요 (Claude 에게 파일 경로를 알려 주세요)", 12*sc, 400, t.text, rectf{x0 + dp(10), y + dp(7), w0 - dp(20), 0})
			}
			y += wh + dp(22)
		}
		text("그 프로그램 소리만 · 창을 가리거나 최소화하지 말기 · 마우스는 영상 밖에", 11, 400, t.text3, rectf{x0, y, w0, dp(16)}, 0)
		y += dp(22)
		if s.Msg != "" {
			text(s.Msg, 12, 600, t.bad, rectf{x0, y, w0, dp(18)}, 0)
			y += dp(24)
		}
		br := rectf{x0, y, w0, dp(40)}
		if s.Sel >= 0 {
			redBtn(br, "●  녹화 시작", "start")
		} else if draw {
			c.rr(br, dp(6), t.track)
			c.te.text(c, "녹화할 창을 골라 주세요", 13*sc, 600, t.text3, br, 1)
		}
		y += dp(52)
	case "starting", "rec", "finishing":
		big := "녹화 준비 중…"
		k := t.text
		if s.Phase == "rec" && s.Waiting {
			big, k = "재생을 기다리는 중", t.accent
		} else if s.Phase == "rec" && s.Paused {
			big, k = recClock(s.Secs)+" · 일시정지", t.text2
		} else if s.Phase == "rec" {
			big, k = recClock(s.Secs), red
		} else if s.Phase == "finishing" {
			big = "파일 마무리 중…"
		}
		bs := 26.0
		if s.Phase == "rec" && !s.Waiting && !s.Paused && draw {
			c.circle(x0+dp(10), y+dp(22), dp(8), red)
		}
		if s.Waiting || s.Paused || s.Phase != "rec" {
			bs = 20
		}
		text(big, bs, 600, k, rectf{x0 + map[bool]float64{true: dp(28), false: 0}[s.Phase == "rec" && !s.Waiting && !s.Paused], y, w0 - dp(28), dp(44)}, 0)
		y += dp(46)
		text(s.Title, 12.5, 400, t.text2, rectf{x0, y, w0, dp(18)}, 0)
		y += dp(24)
		if s.Phase == "rec" && s.Waiting {
			text("그 창에서 영상을 재생하면 바로 녹화가 시작돼요", 12, 400, t.text2, rectf{x0, y, w0, dp(18)}, 0)
			y += dp(26)
		} else if s.Phase == "rec" && s.Paused {
			text("재생이 멈춰 녹화도 쉬는 중 — 다시 재생하면 이어 붙여요 (2분 넘으면 저장)", 12, 400, t.text2, rectf{x0, y, w0, dp(18)}, 0)
			y += dp(26)
		}
		if s.Speed != 1 {
			text(fmt.Sprintf("%g배속으로 보는 중 → 저장할 때 원래 빠르기로 되돌림", s.Speed), 11.5, 400, t.text2, rectf{x0, y, w0, dp(16)}, 0)
			y += dp(22)
		}
		if s.Warn != "" && s.Phase == "rec" {
			wh := a.te.wrap(nil, "⚠ "+s.Warn, 12*sc, 600, t.bad, rectf{x0 + dp(10), 0, w0 - dp(20), 0})
			if draw {
				c.rr(rectf{x0, y, w0, wh + dp(16)}, dp(6), t.bad.a(0.14))
				a.te.wrap(c, "⚠ "+s.Warn, 12*sc, 600, t.bad, rectf{x0 + dp(10), y + dp(8), w0 - dp(20), 0})
			}
			y += wh + dp(24)
		}
		if s.Phase == "finishing" {
			text("배속 되돌리기·소리 합치기를 하고 있어요. 길면 몇 분 걸립니다", 12, 400, t.text2, rectf{x0, y, w0, dp(18)}, 0)
			y += dp(30)
		} else {
			br := rectf{x0, y, w0, dp(40)}
			if s.Phase == "rec" && s.Waiting {
				btn(br, "취소", "stop", false)
			} else if s.Phase == "rec" {
				redBtn(br, "■  녹화 멈추기", "stop")
			}
			y += dp(52)
		}
	case "done":
		text("저장했어요", 16, 600, t.ok, rectf{x0, y, w0, dp(26)}, 0)
		if s.Note != "" {
			text(s.Note, 11.5, 400, t.text2, rectf{x0 + dp(100), y, w0 - dp(100), dp(26)}, 2)
		}
		y += dp(30)
		text(filepath.Base(s.File), 12.5, 400, t.text, rectf{x0, y, w0, dp(18)}, 0)
		y += dp(20)
		text(filepath.Dir(s.File), 11, 400, t.text2, rectf{x0, y, w0, dp(16)}, 0)
		y += dp(28)
		bw := (w0 - dp(16)) / 3
		btn(rectf{x0, y, bw, dp(34)}, "재생", "play", true)
		btn(rectf{x0 + bw + dp(8), y, bw, dp(34)}, "폴더 열기", "folder", false)
		btn(rectf{x0 + 2*(bw+dp(8)), y, bw, dp(34)}, "새 녹화", "again", false)
		y += dp(46)
	case "error":
		y += a.te.wrap(c, s.Msg, 12.5*sc, 400, t.bad, rectf{x0, y, w0, dp(120)})
		y += dp(12)
		btn(rectf{x0, y, w0, dp(34)}, "다시 하기", "again", false)
		y += dp(46)
	}
	h := y - P.Y
	if draw {
		P.H = h
		c.rrStroke(P, dp(flyRadDp), math.Max(1, math.Round(dp(1))), t.border)
	}
	return h
}

// 사각형을 그 색으로 덮어씀 (섞지 않음, 미리 곱한 알파) — 영역 고르기 화면에서 고른 곳을 비울 때
func (c *canvas) setRect(r rectf, k col) {
	x0, y0, x1, y1 := c.span(r)
	a := uint16(k.A)
	b, g, rr := uint8(uint16(k.B)*a/255), uint8(uint16(k.G)*a/255), uint8(uint16(k.R)*a/255)
	if x1 <= x0 {
		return
	}
	row := make([]byte, (x1-x0)*4)
	for i := 0; i < len(row); i += 4 {
		row[i], row[i+1], row[i+2], row[i+3] = b, g, rr, k.A
	}
	for y := y0; y < y1; y++ {
		copy(c.Pix[(y*c.W+x0)*4:], row)
	}
}

// 영역 고르기 화면 모양
type regionView struct {
	Sel       rectf
	Has       bool
	Detecting bool
	How       string // 미리 찾은 방법 ("움직임"·"브라우저 영상 요소")
	Hover     string
	Sc        float64
	Accent    col
}

// 영역 고르기 화면: 어둡게 덮고, 고른 네모만 밝게 + 테두리·모서리 손잡이·크기 + 아래 단추. 단추 자리를 돌려줌
func drawRegionPick(c *canvas, v regionView) []hit {
	sc := v.Sc
	sel := v.Sel
	c.setRect(rectf{0, 0, float64(c.W), float64(c.H)}, col{0, 0, 0, 110})
	if v.Has && sel.W > 0 && sel.H > 0 {
		c.setRect(sel, col{0, 0, 0, 1}) // 거의 투명 (알파 0 이면 마우스가 뚫고 지나감)
		t := math.Max(2, math.Round(2*sc))
		c.fill(rectf{sel.X - t, sel.Y - t, sel.W + 2*t, t}, v.Accent)
		c.fill(rectf{sel.X - t, sel.Y + sel.H, sel.W + 2*t, t}, v.Accent)
		c.fill(rectf{sel.X - t, sel.Y, t, sel.H}, v.Accent)
		c.fill(rectf{sel.X + sel.W, sel.Y, t, sel.H}, v.Accent)
		hs := 9 * sc
		for _, p := range [][2]float64{{sel.X, sel.Y}, {sel.X + sel.W, sel.Y}, {sel.X, sel.Y + sel.H}, {sel.X + sel.W, sel.Y + sel.H},
			{sel.X + sel.W/2, sel.Y}, {sel.X + sel.W/2, sel.Y + sel.H}, {sel.X, sel.Y + sel.H/2}, {sel.X + sel.W, sel.Y + sel.H/2}} {
			r := rectf{p[0] - hs/2, p[1] - hs/2, hs, hs}
			c.rr(r, 2*sc, rgb(0xffffff))
			c.rrStroke(r, 2*sc, math.Max(1, sc), v.Accent)
		}
		lb := fmt.Sprintf("%d × %d", int(sel.W), int(sel.H))
		if v.How != "" {
			lb += " · 자동으로 찾음(" + v.How + ")"
		}
		lw := c.te.measure(lb, 12*sc, 600) + 20*sc
		lr := rectf{sel.X, sel.Y - 30*sc, lw, 24 * sc}
		if lr.Y < 64*sc {
			lr.Y = sel.Y + 8*sc
			lr.X = sel.X + 8*sc
		}
		c.rr(lr, 5*sc, col{0, 0, 0, 200})
		c.te.text(c, lb, 12*sc, 600, rgb(0xffffff), lr, 1)
	}
	msg := "끌어서 새로 고르거나, 네모를 옮기고 모서리로 크기를 바꾸세요 · Enter 확인 · Esc 취소"
	if v.Detecting && !v.Has {
		msg = "영상이 나오는 자리를 찾는 중… (직접 끌어서 골라도 돼요)"
	}
	w := c.te.measure(msg, 14*sc, 600) + 40*sc
	mr := rectf{(float64(c.W) - w) / 2, 18 * sc, w, 38 * sc}
	c.rr(mr, 19*sc, col{20, 20, 20, 225})
	c.te.text(c, msg, 14*sc, 600, rgb(0xffffff), mr, 1)
	// 아래 단추
	var hits []hit
	type b struct {
		act, label string
		pri        bool
	}
	bs := []b{{"ok", "이 영역으로 녹화", true}, {"full", "창 전체", false}, {"cancel", "취소", false}}
	tot := 0.0
	ws := make([]float64, len(bs))
	for i, x := range bs {
		ws[i] = c.te.measure(x.label, 13*sc, 600) + 36*sc
		tot += ws[i] + 10*sc
	}
	bx, by := (float64(c.W)-tot+10*sc)/2, float64(c.H)-64*sc
	for i, x := range bs {
		r := rectf{bx, by, ws[i], 40 * sc}
		k := col{30, 30, 30, 235}
		if x.pri {
			k = v.Accent
			if !v.Has {
				k = col{90, 90, 90, 235}
			}
		}
		if v.Hover == x.act {
			k = k.to(rgb(0xffffff), 0.15)
		}
		c.rr(r, 20*sc, k)
		c.te.text(c, x.label, 13*sc, 600, rgb(0xffffff), r, 1)
		hits = append(hits, hit{r, x.act})
		bx += ws[i] + 10*sc
	}
	return hits
}
