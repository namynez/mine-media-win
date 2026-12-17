package main

// 저장: 화면에서 편집한 그림(PNG/JPEG/WebP로 받음)을 원하는 형식으로 저장, 해상도(DPI)·사진 정보 붙이기
// 손실 없는 회전(JPEG 방향 정보만 바꿈), 사진 정보 지우기

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

var saveFormats = map[string]string{"jpg": ".jpg", "png": ".png", "webp": ".webp", "avif": ".avif", "bmp": ".bmp", "gif": ".gif", "tiff": ".tif", "ico": ".ico"}

func formatOfPath(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return "jpg"
	case ".png":
		return "png"
	case ".webp":
		return "webp"
	case ".avif":
		return "avif"
	case ".bmp", ".dib":
		return "bmp"
	case ".gif":
		return "gif"
	case ".tif", ".tiff":
		return "tiff"
	case ".ico":
		return "ico"
	}
	return ""
}

type encOpts struct {
	Format  string
	Quality int // 1~100
	DPI     int
	Exif    string // keep | nogps | none
	Src     string // 사진 정보를 가져올 원본
}

// 어떤 그림이든 원하는 형식의 바이트로 (일괄 변환에서 씀)
func encodeImage(img image.Image, o encOpts) ([]byte, error) {
	var buf bytes.Buffer
	b := img.Bounds()
	switch o.Format {
	case "jpg":
		if hasAlpha(img) { // JPEG는 투명이 없으므로 흰 바탕에 얹음
			img = flatten(img, color.White)
		}
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: clampQ(o.Quality, 90)}); err != nil {
			return nil, err
		}
		var src *tiffBlock
		if o.Src != "" && o.Exif != "none" {
			src = fileExif(o.Src)
		}
		return jpegApplyMeta(buf.Bytes(), src, o.DPI, b.Dx(), b.Dy(), o.Exif), nil
	case "png":
		if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&buf, img); err != nil {
			return nil, err
		}
		var src *tiffBlock
		if o.Src != "" && o.Exif != "none" {
			src = fileExif(o.Src)
		}
		return pngApplyMeta(buf.Bytes(), src, o.DPI, b.Dx(), b.Dy(), o.Exif), nil
	case "webp", "avif":
		var pb bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&pb, img); err != nil {
			return nil, err
		}
		return ffEncode(pb.Bytes(), o.Format, clampQ(o.Quality, 85))
	}
	return encodeFromImage(img, o)
}

func clampQ(q, def int) int {
	if q <= 0 || q > 100 {
		return def
	}
	return q
}

func flatten(img image.Image, bg color.Color) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

// BMP·GIF·TIFF·ICO (Go로 직접 만듦)
func encodeFromImage(img image.Image, o encOpts) ([]byte, error) {
	var buf bytes.Buffer
	switch o.Format {
	case "bmp":
		if err := bmp.Encode(&buf, img); err != nil {
			return nil, err
		}
		b := buf.Bytes()
		if o.DPI > 0 && len(b) > 46 { // BITMAPINFOHEADER의 해상도(픽셀/미터)
			ppm := uint32(float64(o.DPI)/0.0254 + 0.5)
			binary.LittleEndian.PutUint32(b[38:], ppm)
			binary.LittleEndian.PutUint32(b[42:], ppm)
		}
		return b, nil
	case "gif":
		bd := img.Bounds()
		pal := medianCut(img, 255)
		pal = append(pal, color.NRGBA{0, 0, 0, 0}) // 투명용
		pm := image.NewPaletted(image.Rect(0, 0, bd.Dx(), bd.Dy()), pal)
		draw.FloydSteinberg.Draw(pm, pm.Bounds(), img, bd.Min)
		if err := gif.Encode(&buf, pm, &gif.Options{NumColors: len(pal)}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	case "tiff":
		if err := tiff.Encode(&buf, img, &tiff.Options{Compression: tiff.Deflate, Predictor: true}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	case "ico":
		return encodeICO(img)
	}
	return nil, fmt.Errorf("지원하지 않는 저장 형식: %s", o.Format)
}

// 아이콘: 원본보다 크지 않은 표준 크기들을 PNG로 담음
func encodeICO(img image.Image) ([]byte, error) {
	b := img.Bounds()
	side := max(b.Dx(), b.Dy())
	// 정사각형으로 (남는 곳은 투명)
	sq := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(sq, image.Rect((side-b.Dx())/2, (side-b.Dy())/2, (side-b.Dx())/2+b.Dx(), (side-b.Dy())/2+b.Dy()), img, b.Min, draw.Src)
	var sizes []int
	for _, s := range []int{16, 24, 32, 48, 64, 128, 256} {
		if s <= side || len(sizes) == 0 {
			sizes = append(sizes, s)
		}
	}
	var pngs [][]byte
	for _, s := range sizes {
		var pb bytes.Buffer
		png.Encode(&pb, resizeImage(sq, s, s))
		pngs = append(pngs, pb.Bytes())
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		d := byte(s)
		if s >= 256 {
			d = 0
		}
		out.Write([]byte{d, d, 0, 0})
		binary.Write(&out, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(len(pngs[i])), uint32(off)})
		off += len(pngs[i])
	}
	for _, p := range pngs {
		out.Write(p)
	}
	return out.Bytes(), nil
}

// GIF용 색 고르기(메디안 컷): 사진도 256색으로 꽤 자연스럽게
func medianCut(img image.Image, n int) color.Palette {
	b := img.Bounds()
	step := max(1, int(float64(b.Dx()*b.Dy())/200000.0+0.5))
	type px struct{ r, g, b uint8 }
	var pts []px
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i++
			if i%step != 0 {
				continue
			}
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 128 {
				continue
			}
			pts = append(pts, px{c.R, c.G, c.B})
		}
	}
	if len(pts) == 0 {
		return palette.Plan9[:n]
	}
	boxes := [][]px{pts}
	for len(boxes) < n {
		// 가장 넓게 퍼진 상자를 반으로
		bi, bw, ch := -1, -1, 0
		for k, bx := range boxes {
			if len(bx) < 2 {
				continue
			}
			var lo, hi [3]int
			lo = [3]int{255, 255, 255}
			for _, p := range bx {
				v := [3]int{int(p.r), int(p.g), int(p.b)}
				for c := 0; c < 3; c++ {
					lo[c], hi[c] = min(lo[c], v[c]), max(hi[c], v[c])
				}
			}
			for c := 0; c < 3; c++ {
				if hi[c]-lo[c] > bw {
					bi, bw, ch = k, hi[c]-lo[c], c
				}
			}
		}
		if bi < 0 || bw == 0 {
			break
		}
		bx := boxes[bi]
		key := func(p px) uint8 { return [3]uint8{p.r, p.g, p.b}[ch] }
		// 중앙값 기준으로 나눔 (계수 정렬)
		var cnt [256]int
		for _, p := range bx {
			cnt[key(p)]++
		}
		half, acc, cut := len(bx)/2, 0, 0
		for v := 0; v < 256; v++ {
			acc += cnt[v]
			if acc >= half {
				cut = v
				break
			}
		}
		var a, c2 []px
		for _, p := range bx {
			if int(key(p)) <= cut {
				a = append(a, p)
			} else {
				c2 = append(c2, p)
			}
		}
		if len(a) == 0 || len(c2) == 0 {
			break
		}
		boxes[bi] = a
		boxes = append(boxes, c2)
	}
	pal := make(color.Palette, 0, len(boxes))
	for _, bx := range boxes {
		var r, g, bl int
		for _, p := range bx {
			r, g, bl = r+int(p.r), g+int(p.g), bl+int(p.b)
		}
		n := len(bx)
		pal = append(pal, color.NRGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
	}
	return pal
}

// WebP·AVIF: ffmpeg로
func ffEncode(pngData []byte, format string, q int) ([]byte, error) {
	dir := cacheDir("enc")
	in := filepath.Join(dir, fmt.Sprintf("in_%d.png", time.Now().UnixNano()))
	out := strings.TrimSuffix(in, ".png") + "." + format
	if err := os.WriteFile(in, pngData, 0644); err != nil {
		return nil, err
	}
	defer os.Remove(in)
	defer os.Remove(out)
	var args []string
	if format == "webp" {
		args = []string{"-i", in, "-c:v", "libwebp", "-quality", strconv.Itoa(q), "-compression_level", "5", out}
	} else {
		crf := 63 - q*55/100 // 품질 100 → 8, 50 → 36
		args = []string{"-i", in, "-c:v", "libaom-av1", "-still-picture", "1", "-crf", strconv.Itoa(crf), "-cpu-used", "6", "-pix_fmt", "yuv420p", out}
		if hasAlphaPNG(pngData) {
			args = []string{"-i", in, "-filter_complex", "[0:v]format=yuva420p,split[c][a];[a]alphaextract[aa]", "-map", "[c]", "-map", "[aa]",
				"-c:v", "libaom-av1", "-still-picture", "1", "-crf", strconv.Itoa(crf), "-cpu-used", "6", out}
		}
	}
	if err := runFF(3*time.Minute, args...); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

func hasAlphaPNG(b []byte) bool {
	// IHDR의 색 형식: 4(회색+알파) 6(RGBA), 또는 tRNS 조각
	if len(b) > 26 && (b[25] == 4 || b[25] == 6) {
		return true
	}
	return bytes.Contains(b[:min(len(b), 4096)], []byte("tRNS"))
}

// 화면에서 받은 데이터(브라우저가 만든 PNG/JPEG/WebP)를 최종 파일 바이트로
func finishSave(body []byte, o encOpts) ([]byte, int, int, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil && o.Format != "webp" {
		return nil, 0, 0, fmt.Errorf("그림 데이터를 읽지 못했습니다: %v", err)
	}
	w, h := cfg.Width, cfg.Height
	var src *tiffBlock
	if o.Src != "" && o.Exif != "none" && fileExists(o.Src) {
		src = fileExif(o.Src)
	}
	switch o.Format {
	case "jpg":
		if kind != "jpeg" {
			img, _, err := image.Decode(bytes.NewReader(body))
			if err != nil {
				return nil, 0, 0, err
			}
			var b bytes.Buffer
			if hasAlpha(img) {
				img = flatten(img, color.White)
			}
			jpeg.Encode(&b, img, &jpeg.Options{Quality: clampQ(o.Quality, 90)})
			body = b.Bytes()
		}
		return jpegApplyMeta(body, src, o.DPI, w, h, o.Exif), w, h, nil
	case "png":
		if kind != "png" {
			return nil, 0, 0, errors.New("PNG 데이터가 아닙니다")
		}
		return pngApplyMeta(body, src, o.DPI, w, h, o.Exif), w, h, nil
	case "webp":
		if len(body) > 12 && string(body[:4]) == "RIFF" && string(body[8:12]) == "WEBP" {
			return body, w, h, nil
		}
		out, err := ffEncode(body, "webp", clampQ(o.Quality, 85))
		return out, w, h, err
	case "avif":
		out, err := ffEncode(body, "avif", clampQ(o.Quality, 70))
		return out, w, h, err
	}
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, 0, 0, err
	}
	out, err := encodeFromImage(img, o)
	return out, w, h, err
}

// 같은 폴더에 임시로 쓴 뒤 바꿔치기 (도중에 실패해도 원본이 깨지지 않게)
func writeAtomic(path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".miv-tmp")
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	if st, err := os.Stat(path); err == nil {
		os.Chtimes(tmp, time.Now(), time.Now())
		_ = st
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	dropThumb(path)
	return nil
}

// 이름이 겹치면 "이름 (2).jpg"
func uniquePath(p string) string {
	if !fileExists(p) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; i < 10000; i++ {
		q := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !fileExists(q) {
			return q
		}
	}
	return p
}

func registerSave(mux *http.ServeMux) {
	// POST /api/save?path=…&fmt=jpg&q=90&dpi=300&exif=keep&src=원본&overwrite=1&dry=1  본문: 그림 데이터
	mux.HandleFunc("/api/save", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		q := r.URL.Query()
		o := encOpts{Format: q.Get("fmt"), Exif: q.Get("exif"), Src: q.Get("src")}
		o.Quality, _ = strconv.Atoi(q.Get("q"))
		o.DPI, _ = strconv.Atoi(q.Get("dpi"))
		if _, ok := saveFormats[o.Format]; !ok {
			writeErr(w, 400, errors.New("저장 형식을 고르세요"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<30))
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		data, iw, ih, err := finishSave(body, o)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		if q.Get("dry") == "1" { // 용량 미리 보기
			writeJSON(w, map[string]any{"size": len(data), "w": iw, "h": ih})
			return
		}
		path := q.Get("path")
		if path == "" || !filepath.IsAbs(path) {
			writeErr(w, 400, errors.New("저장할 위치가 없습니다"))
			return
		}
		if fileExists(path) && q.Get("overwrite") != "1" {
			writeErr(w, 409, errors.New("같은 이름의 파일이 이미 있습니다"))
			return
		}
		os.MkdirAll(filepath.Dir(path), 0755)
		if err := writeAtomic(path, data); err != nil {
			writeErr(w, 500, fmt.Errorf("저장하지 못했습니다: %v", err))
			return
		}
		logf("저장 %s (%s, %d바이트)", path, o.Format, len(data))
		writeJSON(w, map[string]any{"path": path, "size": len(data), "w": iw, "h": ih})
	})
	// 손실 없는 회전: JPEG의 방향 정보만 바꿈. rot: 회전 각도(90/180/270), flip: h|v
	mux.HandleFunc("/api/rotate-lossless", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Path string
			Rot  int
			Flip string
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		data, err := os.ReadFile(b.Path)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		cur := 1
		if t := jpegExif(data); t != nil {
			cur = t.orientation()
		}
		no := composeOrientation(cur, b.Rot, b.Flip)
		out, err := jpegSetOrientation(data, no)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		if err := writeAtomic(b.Path, out); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"orientation": no})
	})
	// 사진 정보 지우기 (다시 압축하지 않음). mode: nogps | none
	mux.HandleFunc("/api/strip", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Path, Mode string }
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		data, err := os.ReadFile(b.Path)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		var out []byte
		switch formatOfPath(b.Path) {
		case "jpg":
			out, err = jpegStrip(data, b.Mode)
		case "png":
			out, err = pngStrip(data, b.Mode)
		case "webp":
			out, err = webpStrip(data, b.Mode)
		default:
			err = errors.New("이 형식은 정보만 따로 지울 수 없습니다. JPG/PNG로 다른 이름으로 저장할 때 '사진 정보 빼기'를 고르세요")
		}
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		if err := writeAtomic(b.Path, out); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"size": len(out), "removed": len(data) - len(out)})
	})
	// 서버에서 원본을 바로 원하는 형식으로 (편집 없이 형식만 바꿀 때 — 브라우저가 못 그리는 형식도)
	mux.HandleFunc("/api/convert", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Src, Path, Fmt, Exif string
			Q, DPI               int
			Overwrite            bool
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		img, err := decodeAny(b.Src)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		data, err := encodeImage(img, encOpts{Format: b.Fmt, Quality: b.Q, DPI: b.DPI, Exif: b.Exif, Src: b.Src})
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		if fileExists(b.Path) && !b.Overwrite {
			writeErr(w, 409, errors.New("같은 이름의 파일이 이미 있습니다"))
			return
		}
		if err := writeAtomic(b.Path, data); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"path": b.Path, "size": len(data)})
	})
	// 파일을 그대로 PNG로 (편집 화면에서 브라우저가 못 그리는 형식일 때 쓰지 않음: /img 사용)
	_ = bufio.NewReader
}

// 방향 정보 합치기: 지금 방향 cur에서 시계 방향 rot도 돌리고 flip
func composeOrientation(cur, rot int, flip string) int {
	// 방향 → (회전 각도, 좌우 뒤집힘) 으로 풀어서 계산
	type st struct {
		a int
		f bool
	}
	dec := map[int]st{1: {0, false}, 2: {0, true}, 3: {180, false}, 4: {180, true}, 5: {270, true}, 6: {90, false}, 7: {90, true}, 8: {270, false}}
	enc := map[st]int{}
	for k, v := range dec {
		enc[v] = k
	}
	s := dec[cur]
	if s == (st{}) && cur != 1 {
		s = st{0, false}
	}
	// 화면 기준: 먼저 뒤집고(현재 보이는 그림을), 그다음 회전
	switch flip {
	case "h":
		s.f = !s.f
		s.a = (360 - s.a) % 360
	case "v":
		s.f = !s.f
		s.a = (180 - s.a + 360) % 360
	}
	s.a = (s.a + rot%360 + 360) % 360
	if v, ok := enc[s]; ok {
		return v
	}
	return 1
}
