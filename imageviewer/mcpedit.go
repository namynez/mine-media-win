package main

// Claude 연결(MCP)용: 사진 미리보기(작게 줄인 JPEG)와 서버 쪽 간단한 편집.
// 편집 화면(JS)과 같은 계산으로: 자르기·크기·회전·뒤집기·보정(밝기/대비/채도/색온도/선명하게/흑백/세피아)·모자이크·흐리게·
// 네모·동그라미·선·화살표·글자. 결과는 늘 새 파일(덮어쓰기는 overwrite=true일 때만, MCP가 사용자 확인을 받은 뒤).

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"encoding/json"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

func registerMCPImage(mux *http.ServeMux) {
	// 작게 줄인 JPEG (Claude가 그림으로 봄). 원본 크기는 X-Image-Size 머리글로.
	mux.HandleFunc("/api/mcp/preview", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		mx, _ := strconv.Atoi(r.URL.Query().Get("max"))
		if mx <= 0 {
			mx = 1024
		}
		mx = max(64, min(mx, 2048))
		img, err := decodeAny(p)
		if err != nil {
			writeErr(w, 415, err)
			return
		}
		b := img.Bounds()
		tw, th := fitSize(b.Dx(), b.Dy(), mx, mx)
		small := resizeImage(img, tw, th)
		if hasAlpha(small) {
			small = flatten(small, color.White)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 85}); err != nil {
			writeErr(w, 500, err)
			return
		}
		w.Header().Set("X-Image-Size", fmt.Sprintf("%dx%d", b.Dx(), b.Dy()))
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(buf.Bytes())
	})
	mux.HandleFunc("/api/mcp/edit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var req editReq
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, 400, fmt.Errorf("잘못된 요청: %v", err))
			return
		}
		busy.Add(1)
		defer busy.Add(-1)
		out, err := runEdit(req)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, out)
	})
}

type editReq struct {
	Src       string   `json:"src"`
	Out       string   `json:"out"`     // 비우면 "이름_편집.확장자" (겹치면 번호)
	Format    string   `json:"format"`  // jpg|png|webp|avif|bmp|gif|tiff (비우면 원본 형식, 못 쓰는 형식이면 jpg)
	Quality   int      `json:"quality"` // 1~100
	Exif      string   `json:"exif"`    // keep|nogps|none (기본 keep)
	Unit      string   `json:"unit"`    // px(원본 픽셀, 기본) | pct(지금 그림 크기의 %)
	Overwrite bool     `json:"overwrite"`
	Ops       []editOp `json:"ops"`
}

type editOp struct {
	Op string `json:"op"`
	// 자리·크기
	X, Y, W, H     float64
	X1, Y1, X2, Y2 float64
	Long           float64 // resize: 긴 쪽
	Deg            int     // rotate: 90|180|270 (시계 방향)
	Dir            string  // flip: h|v
	// 보정 (-100~100, 편집 화면과 같음)
	B, C, S, Warm, Sharp float64
	Gray, Sepia          bool
	// 그리기
	Color   string
	Width   float64 // 선 굵기
	Fill    bool
	Block   float64 // mosaic 칸 크기
	Radius  float64 // blur
	Text    string
	Size    float64 // 글자 크기
	Outline *bool   // 글자 테두리 (기본 켬)
}

func runEdit(req editReq) (map[string]any, error) {
	if req.Src == "" || !filepath.IsAbs(req.Src) {
		return nil, errors.New("원본 사진 경로(절대 경로)가 필요합니다")
	}
	if _, err := os.Stat(req.Src); err != nil {
		return nil, errors.New("원본 사진을 찾을 수 없습니다")
	}
	if len(req.Ops) == 0 {
		return nil, errors.New("할 편집(ops)이 없습니다")
	}
	img0, err := decodeAny(req.Src)
	if err != nil {
		return nil, err
	}
	img := cloneNRGBA(img0)
	pct := req.Unit == "pct"
	var done []string
	for i, op := range req.Ops {
		b := img.Bounds()
		W, H := float64(b.Dx()), float64(b.Dy())
		sx := func(v float64) float64 {
			if pct {
				return v / 100 * W
			}
			return v
		}
		sy := func(v float64) float64 {
			if pct {
				return v / 100 * H
			}
			return v
		}
		ss := func(v float64) float64 { // 굵기·글자 크기: pct면 그림 높이 기준
			if pct {
				return v / 100 * H
			}
			return v
		}
		rect := func() (image.Rectangle, error) {
			x, y, w, h := sx(op.X), sy(op.Y), sx(op.W), sy(op.H)
			if w < 0 {
				x, w = x+w, -w
			}
			if h < 0 {
				y, h = y+h, -h
			}
			rc := image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+w)), int(math.Round(y+h))).Intersect(img.Bounds())
			if rc.Dx() < 1 || rc.Dy() < 1 {
				return rc, fmt.Errorf("%d번째 편집(%s): 영역이 그림 밖이거나 비어 있습니다 (그림 %dx%d)", i+1, op.Op, b.Dx(), b.Dy())
			}
			return rc, nil
		}
		col := parseColor(op.Color, color.NRGBA{0xff, 0x3b, 0x30, 0xff})
		lw := ss(op.Width)
		if lw <= 0 {
			lw = math.Max(3, math.Round(math.Min(W, H)/250))
		}
		switch strings.ToLower(op.Op) {
		case "crop":
			rc, err := rect()
			if err != nil {
				return nil, err
			}
			img = cloneNRGBA(img.SubImage(rc))
			done = append(done, fmt.Sprintf("자르기 %dx%d", rc.Dx(), rc.Dy()))
		case "resize":
			tw, th := int(math.Round(sx(op.W))), int(math.Round(sy(op.H)))
			if op.Long > 0 {
				l := op.Long
				if pct {
					l = op.Long / 100 * math.Max(W, H)
				}
				if W >= H {
					tw, th = int(math.Round(l)), 0
				} else {
					tw, th = 0, int(math.Round(l))
				}
			}
			switch {
			case tw > 0 && th <= 0:
				th = int(math.Round(H * float64(tw) / W))
			case th > 0 && tw <= 0:
				tw = int(math.Round(W * float64(th) / H))
			}
			if tw < 1 || th < 1 || tw > 30000 || th > 30000 {
				return nil, fmt.Errorf("%d번째 편집(resize): 크기가 올바르지 않습니다", i+1)
			}
			img = cloneNRGBA(resizeImage(img, tw, th))
			done = append(done, fmt.Sprintf("크기 %dx%d", tw, th))
		case "rotate":
			o := map[int]int{90: 6, 180: 3, 270: 8, -90: 8}[op.Deg]
			if o == 0 {
				return nil, fmt.Errorf("%d번째 편집(rotate): 90·180·270도만 됩니다", i+1)
			}
			img = cloneNRGBA(applyOrientation(img, o))
			done = append(done, fmt.Sprintf("%d도 회전", op.Deg))
		case "flip":
			o := 2
			if op.Dir == "v" {
				o = 4
			}
			img = cloneNRGBA(applyOrientation(img, o))
			done = append(done, "뒤집기")
		case "adjust":
			adjustNRGBA(img, op)
			done = append(done, "보정")
		case "gray", "grayscale":
			adjustNRGBA(img, editOp{Gray: true})
			done = append(done, "흑백")
		case "mosaic":
			rc, err := rect()
			if err != nil {
				return nil, err
			}
			blk := int(math.Round(ss(op.Block)))
			if blk <= 0 {
				blk = max(8, int(math.Min(W, H)/60))
			}
			mosaicNRGBA(img, rc, blk)
			done = append(done, "모자이크")
		case "blur":
			rc, err := rect()
			if err != nil {
				return nil, err
			}
			rad := int(math.Round(ss(op.Radius)))
			if rad <= 0 {
				rad = max(6, int(math.Min(W, H)/80))
			}
			blurNRGBA(img, rc, rad)
			done = append(done, "흐리게")
		case "rect", "ellipse":
			rc, err := rect()
			if err != nil && !op.Fill {
				// 테두리는 그림 밖으로 조금 나가도 됨
				rc = image.Rect(int(sx(op.X)), int(sy(op.Y)), int(sx(op.X+op.W)), int(sy(op.Y+op.H)))
			} else if err != nil {
				return nil, err
			}
			fillShape(img, shapePath(op.Op, rc, lw, op.Fill), col)
			done = append(done, map[string]string{"rect": "네모", "ellipse": "동그라미"}[op.Op])
		case "line", "arrow":
			x1, y1, x2, y2 := sx(op.X1), sy(op.Y1), sx(op.X2), sy(op.Y2)
			if x1 == x2 && y1 == y2 {
				return nil, fmt.Errorf("%d번째 편집(%s): 시작과 끝이 같습니다", i+1, op.Op)
			}
			fillShape(img, linePath(x1, y1, x2, y2, lw, op.Op == "arrow"), col)
			done = append(done, map[string]string{"line": "선", "arrow": "화살표"}[op.Op])
		case "text":
			if strings.TrimSpace(op.Text) == "" {
				return nil, fmt.Errorf("%d번째 편집(text): 글자가 없습니다", i+1)
			}
			size := ss(op.Size)
			if size <= 0 {
				size = math.Max(16, math.Round(math.Min(W, H)/18))
			}
			if op.Color == "" {
				col = color.NRGBA{0xff, 0xff, 0xff, 0xff}
			}
			if err := drawText(img, sx(op.X), sy(op.Y), op.Text, size, col, op.Outline == nil || *op.Outline); err != nil {
				return nil, err
			}
			done = append(done, "글자")
		default:
			return nil, fmt.Errorf("%d번째 편집: 모르는 편집 '%s' (crop·resize·rotate·flip·adjust·gray·mosaic·blur·rect·ellipse·line·arrow·text)", i+1, op.Op)
		}
	}

	// 저장 형식·위치
	f := strings.ToLower(strings.TrimPrefix(req.Format, "."))
	if f == "jpeg" {
		f = "jpg"
	}
	if f == "" {
		f = formatOfPath(req.Src)
		if f == "" || f == "ico" {
			f = "jpg"
		}
	}
	if _, ok := saveFormats[f]; !ok {
		return nil, fmt.Errorf("저장 형식 '%s'은(는) 쓸 수 없습니다", f)
	}
	out := req.Out
	if out == "" {
		ext := filepath.Ext(req.Src)
		if formatOfPath(req.Src) != f {
			ext = "." + f
		}
		out = uniquePath(strings.TrimSuffix(req.Src, filepath.Ext(req.Src)) + "_편집" + ext)
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(filepath.Dir(req.Src), out)
	}
	if fileExists(out) && !req.Overwrite {
		return nil, fmt.Errorf("같은 이름의 파일이 이미 있습니다: %s (덮어쓰려면 사용자 확인 후 overwrite)", out)
	}
	exif := req.Exif
	if exif == "" {
		exif = "keep"
	}
	data, err := encodeImage(img, encOpts{Format: f, Quality: req.Quality, Exif: exif, Src: req.Src})
	if err != nil {
		return nil, err
	}
	os.MkdirAll(filepath.Dir(out), 0755)
	if err := writeAtomic(out, data); err != nil {
		return nil, fmt.Errorf("저장하지 못했습니다: %v", err)
	}
	b := img.Bounds()
	logf("MCP 편집 %s → %s (%s)", req.Src, out, strings.Join(done, ", "))
	return map[string]any{"path": out, "w": b.Dx(), "h": b.Dy(), "size": len(data), "done": done}, nil
}

func cloneNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	return n
}

var colorNames = map[string]string{"red": "#ff3b30", "white": "#ffffff", "black": "#000000", "yellow": "#ffd60a", "blue": "#0a84ff",
	"green": "#30d158", "orange": "#ff9f0a", "purple": "#bf5af2", "pink": "#ff375f", "gray": "#8e8e93", "grey": "#8e8e93",
	"빨강": "#ff3b30", "빨간색": "#ff3b30", "흰색": "#ffffff", "하양": "#ffffff", "검정": "#000000", "검은색": "#000000", "노랑": "#ffd60a",
	"노란색": "#ffd60a", "파랑": "#0a84ff", "파란색": "#0a84ff", "초록": "#30d158", "초록색": "#30d158", "주황": "#ff9f0a", "보라": "#bf5af2"}

func parseColor(s string, def color.NRGBA) color.NRGBA {
	s = strings.TrimSpace(strings.ToLower(s))
	if v, ok := colorNames[s]; ok {
		s = v
	}
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 || len(s) == 4 {
		var e []byte
		for _, c := range []byte(s) {
			e = append(e, c, c)
		}
		s = string(e)
	}
	if len(s) != 6 && len(s) != 8 {
		return def
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return def
	}
	if len(s) == 6 {
		return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff}
	}
	return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

// 편집 화면 adjustPixels 와 같은 계산
func adjustNRGBA(img *image.NRGBA, a editOp) {
	var lut [256]float64
	cf := 1 + a.C/100
	if a.C >= 0 {
		cf = 1 + a.C/100*1.5
	}
	for v := 0; v < 256; v++ {
		x := float64(v) / 255
		x = (x-0.5)*cf + 0.5 + a.B/100*0.45
		lut[v] = math.Round(x * 255)
	}
	sat, warm := 1+a.S/100, a.Warm/100*28
	cl := func(v float64) uint8 { return uint8(math.Max(0, math.Min(255, math.Round(v)))) }
	p := img.Pix
	for i := 0; i+3 < len(p); i += 4 {
		r, g, b := lut[p[i]], lut[p[i+1]], lut[p[i+2]]
		r, g, b = math.Max(0, math.Min(255, r)), math.Max(0, math.Min(255, g)), math.Max(0, math.Min(255, b))
		if sat != 1 {
			gr := 0.299*r + 0.587*g + 0.114*b
			r, g, b = gr+(r-gr)*sat, gr+(g-gr)*sat, gr+(b-gr)*sat
		}
		if warm != 0 {
			r += warm
			b -= warm
			g += warm * 0.15
		}
		if a.Gray {
			gr := 0.299*r + 0.587*g + 0.114*b
			r, g, b = gr, gr, gr
		}
		if a.Sepia {
			r0, g0, b0 := r, g, b
			r = r0*.393 + g0*.769 + b0*.189
			g = r0*.349 + g0*.686 + b0*.168
			b = r0*.272 + g0*.534 + b0*.131
		}
		p[i], p[i+1], p[i+2] = cl(r), cl(g), cl(b)
	}
	if a.Sharp > 0 {
		sharpenNRGBA(img, a.Sharp/100*1.6)
	}
}

func sharpenNRGBA(img *image.NRGBA, amt float64) {
	w, h, st := img.Rect.Dx(), img.Rect.Dy(), img.Stride
	src := append([]uint8(nil), img.Pix...)
	d := img.Pix
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*st + x*4
			for c := 0; c < 3; c++ {
				k := i + c
				blur := (float64(src[k-4]) + float64(src[k+4]) + float64(src[k-st]) + float64(src[k+st]) + float64(src[k-st-4]) +
					float64(src[k-st+4]) + float64(src[k+st-4]) + float64(src[k+st+4]) + float64(src[k])) / 9
				v := float64(src[k]) + (float64(src[k])-blur)*amt
				d[k] = uint8(math.Max(0, math.Min(255, math.Round(v))))
			}
		}
	}
}

func mosaicNRGBA(img *image.NRGBA, rc image.Rectangle, b int) {
	for by := rc.Min.Y; by < rc.Max.Y; by += b {
		for bx := rc.Min.X; bx < rc.Max.X; bx += b {
			ye, xe := min(rc.Max.Y, by+b), min(rc.Max.X, bx+b)
			var s [4]int
			n := 0
			for y := by; y < ye; y++ {
				for x := bx; x < xe; x++ {
					i := img.PixOffset(x, y)
					for c := 0; c < 4; c++ {
						s[c] += int(img.Pix[i+c])
					}
					n++
				}
			}
			for y := by; y < ye; y++ {
				for x := bx; x < xe; x++ {
					i := img.PixOffset(x, y)
					for c := 0; c < 4; c++ {
						img.Pix[i+c] = uint8(s[c] / n)
					}
				}
			}
		}
	}
}

// 상자 흐림 세 번 (가우스 흐림과 비슷)
func blurNRGBA(img *image.NRGBA, rc image.Rectangle, r int) {
	w, h := rc.Dx(), rc.Dy()
	buf := make([]float64, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := img.PixOffset(rc.Min.X+x, rc.Min.Y+y)
			for c := 0; c < 4; c++ {
				buf[(y*w+x)*4+c] = float64(img.Pix[i+c])
			}
		}
	}
	tmp := make([]float64, len(buf))
	pass := func(src, dst []float64, horiz bool) {
		n, m := w, h
		if !horiz {
			n, m = h, w
		}
		for j := 0; j < m; j++ {
			for c := 0; c < 4; c++ {
				idx := func(k int) int {
					k = max(0, min(n-1, k))
					if horiz {
						return (j*w+k)*4 + c
					}
					return (k*w+j)*4 + c
				}
				sum := 0.0
				for k := -r; k <= r; k++ {
					sum += src[idx(k)]
				}
				for k := 0; k < n; k++ {
					dst[idx(k)] = sum / float64(2*r+1)
					sum += src[idx(k+r+1)] - src[idx(k-r)]
				}
			}
		}
	}
	for it := 0; it < 3; it++ {
		pass(buf, tmp, true)
		pass(tmp, buf, false)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := img.PixOffset(rc.Min.X+x, rc.Min.Y+y)
			for c := 0; c < 4; c++ {
				img.Pix[i+c] = uint8(math.Max(0, math.Min(255, math.Round(buf[(y*w+x)*4+c]))))
			}
		}
	}
}

// ---- 도형: 다각형(여러 개)으로 만들어 vector 로 부드럽게 칠함. 안쪽 다각형을 반대로 돌리면 구멍. ----

type poly [][2]float64

func fillShape(img *image.NRGBA, ps []poly, col color.NRGBA) {
	b := img.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	for _, p := range ps {
		if len(p) < 3 {
			continue
		}
		z.MoveTo(float32(p[0][0]), float32(p[0][1]))
		for _, q := range p[1:] {
			z.LineTo(float32(q[0]), float32(q[1]))
		}
		z.ClosePath()
	}
	z.Draw(img, b, image.NewUniform(col), image.Point{})
}

func ellipsePts(cx, cy, rx, ry float64, ccw bool) poly {
	n := 96
	var p poly
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		if ccw {
			a = -a
		}
		p = append(p, [2]float64{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
	}
	return p
}

func shapePath(kind string, rc image.Rectangle, lw float64, fill bool) []poly {
	x0, y0, x1, y1 := float64(rc.Min.X), float64(rc.Min.Y), float64(rc.Max.X), float64(rc.Max.Y)
	h := lw / 2
	if kind == "ellipse" {
		cx, cy, rx, ry := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
		if fill {
			return []poly{ellipsePts(cx, cy, rx, ry, false)}
		}
		return []poly{ellipsePts(cx, cy, rx+h, ry+h, false), ellipsePts(cx, cy, math.Max(0, rx-h), math.Max(0, ry-h), true)}
	}
	if fill {
		return []poly{{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}}
	}
	outer := poly{{x0 - h, y0 - h}, {x1 + h, y0 - h}, {x1 + h, y1 + h}, {x0 - h, y1 + h}}
	inner := poly{{x0 + h, y0 + h}, {x0 + h, y1 - h}, {x1 - h, y1 - h}, {x1 - h, y0 + h}}
	return []poly{outer, inner}
}

// 굵은 선(양 끝 둥글게) + 화살표 머리 (편집 화면과 같은 비율)
func linePath(x1, y1, x2, y2, lw float64, arrow bool) []poly {
	ang := math.Atan2(y2-y1, x2-x1)
	ex, ey := x2, y2
	var head poly
	if arrow {
		hl := math.Max(12, lw*4)
		hw := hl * 0.55
		ex, ey = x2-math.Cos(ang)*hl*0.8, y2-math.Sin(ang)*hl*0.8
		head = poly{{x2, y2},
			{x2 - math.Cos(ang)*hl + math.Sin(ang)*hw, y2 - math.Sin(ang)*hl - math.Cos(ang)*hw},
			{x2 - math.Cos(ang)*hl - math.Sin(ang)*hw, y2 - math.Sin(ang)*hl + math.Cos(ang)*hw}}
	}
	h := lw / 2
	nx, ny := -math.Sin(ang)*h, math.Cos(ang)*h
	out := []poly{{{x1 + nx, y1 + ny}, {ex + nx, ey + ny}, {ex - nx, ey - ny}, {x1 - nx, y1 - ny}},
		ellipsePts(x1, y1, h, h, false)}
	if arrow {
		out = append(out, head)
	} else {
		out = append(out, ellipsePts(x2, y2, h, h, false))
	}
	return out
}

// ---- 글자 ----

var (
	fontMu   sync.Mutex
	fontMain *sfnt.Font
)

func loadEditFont() (*sfnt.Font, error) {
	fontMu.Lock()
	defer fontMu.Unlock()
	if fontMain != nil {
		return fontMain, nil
	}
	var cands []string
	if runtime.GOOS == "windows" {
		wd := os.Getenv("WINDIR")
		if wd == "" {
			wd = `C:\Windows`
		}
		for _, n := range []string{"malgunbd.ttf", "malgun.ttf", "segoeuib.ttf", "arialbd.ttf"} {
			cands = append(cands, filepath.Join(wd, "Fonts", n))
		}
	} else {
		cands = []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc", "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/nanum/NanumGothicBold.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"}
	}
	for _, p := range cands {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if strings.HasSuffix(strings.ToLower(p), ".ttc") {
			if c, err := opentype.ParseCollection(b); err == nil && c.NumFonts() > 0 {
				idx := 0
				for i := 0; i < c.NumFonts(); i++ { // 한국어 글꼴(KR) 먼저
					if f, err := c.Font(i); err == nil {
						if n, _ := f.Name(nil, sfnt.NameIDFamily); strings.Contains(n, "KR") {
							idx = i
							break
						}
					}
				}
				if f, err := c.Font(idx); err == nil {
					fontMain = f
					return f, nil
				}
			}
			continue
		}
		if f, err := opentype.Parse(b); err == nil {
			fontMain = f
			return f, nil
		}
	}
	return nil, errors.New("글자에 쓸 글꼴(맑은 고딕)을 찾지 못했습니다")
}

func drawText(img *image.NRGBA, x, y float64, text string, size float64, col color.NRGBA, outline bool) error {
	f, err := loadEditFont()
	if err != nil {
		return err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return err
	}
	defer face.Close()
	asc := face.Metrics().Ascent.Round()
	// 밝은 글자엔 어두운 테두리, 어두운 글자엔 밝은 테두리 (편집 화면과 같음)
	light := float64(col.R)*0.3+float64(col.G)*0.59+float64(col.B)*0.11 > 150
	oc := color.NRGBA{255, 255, 255, 153}
	if light {
		oc = color.NRGBA{0, 0, 0, 140}
	}
	ow := math.Max(2, size/9) / 2
	for li, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		by := y + float64(li)*size*1.25 + float64(asc)
		if outline { // 테두리: 여러 방향으로 조금씩 옮겨 찍은 모양을 한 장의 가림판으로 모아 한 번에 칠함 (겹쳐 진해지지 않게)
			mask := image.NewAlpha(img.Bounds())
			steps := 16
			for k := 0; k < steps; k++ {
				a := 2 * math.Pi * float64(k) / float64(steps)
				d := &font.Drawer{Dst: mask, Src: image.Opaque, Face: face,
					Dot: fixed.Point26_6{X: fixed.Int26_6((x + ow*math.Cos(a)) * 64), Y: fixed.Int26_6((by + ow*math.Sin(a)) * 64)}}
				d.DrawString(ln)
			}
			draw.DrawMask(img, img.Bounds(), image.NewUniform(oc), image.Point{}, mask, img.Bounds().Min, draw.Over)
		}
		d := &font.Drawer{Dst: img, Src: image.NewUniform(col), Face: face, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(by * 64)}}
		d.DrawString(ln)
	}
	return nil
}
