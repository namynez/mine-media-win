package main

// 사진 풀기: 브라우저가 못 여는 형식은 보기 좋은 PNG/JPEG로 바꿔 캐시에 둠, 썸네일 만들기, 사진 정보

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func cacheKey(p string) string {
	st, _ := os.Stat(p)
	var sz, mt int64
	if st != nil {
		sz, mt = st.Size(), st.ModTime().UnixNano()
	}
	h := sha1.Sum([]byte(strings.ToLower(p) + "|" + strconv.FormatInt(sz, 10) + "|" + strconv.FormatInt(mt, 10)))
	return hex.EncodeToString(h[:10])
}

func cacheDir(kind string) string {
	d := filepath.Join(appDir, "cache", kind)
	os.MkdirAll(d, 0755)
	return d
}

// 같은 파일을 동시에 두 번 변환하지 않게
var convLocks = struct {
	sync.Mutex
	m map[string]*sync.Mutex
}{m: map[string]*sync.Mutex{}}

func keyLock(k string) *sync.Mutex {
	convLocks.Lock()
	defer convLocks.Unlock()
	l := convLocks.m[k]
	if l == nil {
		l = &sync.Mutex{}
		convLocks.m[k] = l
	}
	return l
}

// 브라우저가 그릴 수 있는 파일 경로 (원본 그대로이거나 캐시에 만든 변환본)
func viewablePath(p string) (string, error) {
	ext := strings.ToLower(filepath.Ext(p))
	if browserExt[ext] {
		return p, nil
	}
	if !fileExists(p) {
		return "", errors.New("파일을 찾을 수 없습니다")
	}
	key := cacheKey(p)
	for _, e := range []string{".jpg", ".png"} {
		if c := filepath.Join(cacheDir("view"), key+e); fileExists(c) {
			return c, nil
		}
	}
	l := keyLock(key)
	l.Lock()
	defer l.Unlock()
	for _, e := range []string{".jpg", ".png"} {
		if c := filepath.Join(cacheDir("view"), key+e); fileExists(c) {
			return c, nil
		}
	}
	base := filepath.Join(cacheDir("view"), key)
	var err error
	switch {
	case goExt[ext]:
		var img image.Image
		if img, err = decodeGo(p); err == nil {
			return writeViewable(img, base)
		}
	case rawExt[ext]:
		if out, e := rawPreview(p, base+".jpg"); e == nil {
			return out, nil
		} else {
			err = e
		}
		if out, e := wicConvert(p, base+".jpg", 0, true); e == nil {
			return out, nil
		} else if err == nil {
			err = e
		}
	case wicExt[ext]:
		if out, e := wicConvert(p, base+".jpg", 0, false); e == nil {
			return out, nil
		} else {
			err = e
		}
		if ext == ".heic" || ext == ".heif" || ext == ".hif" {
			if e := runFF(90*time.Second, "-i", p, "-frames:v", "1", "-q:v", "2", base+".jpg"); e == nil {
				return base + ".jpg", nil
			}
		}
	case ffExt[ext]:
		out := base + ".png"
		if err = runFF(90*time.Second, "-i", p, "-frames:v", "1", out); err == nil {
			return out, nil
		}
	default:
		err = errors.New("지원하지 않는 형식입니다")
	}
	if err == nil {
		err = errors.New("열 수 없습니다")
	}
	return "", err
}

// 큰 사진은 JPEG(빠르고 작음), 투명이 있거나 작은 그림은 PNG
func writeViewable(img image.Image, base string) (string, error) {
	b := img.Bounds()
	out := base + ".png"
	if !hasAlpha(img) && b.Dx()*b.Dy() > 2_000_000 {
		out = base + ".jpg"
	}
	f, err := os.Create(out + ".tmp")
	if err != nil {
		return "", err
	}
	w := bufio.NewWriter(f)
	if strings.HasSuffix(out, ".jpg") {
		err = jpeg.Encode(w, img, &jpeg.Options{Quality: 93})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(w, img)
	}
	w.Flush()
	f.Close()
	if err != nil {
		os.Remove(out + ".tmp")
		return "", err
	}
	return out, os.Rename(out+".tmp", out)
}

func hasAlpha(img image.Image) bool {
	switch m := img.(type) {
	case *image.YCbCr, *image.Gray, *image.CMYK, *image.Gray16:
		return false
	case *image.NRGBA:
		for i := 3; i < len(m.Pix); i += 4 {
			if m.Pix[i] != 255 {
				return true
			}
		}
		return false
	case *image.RGBA:
		for i := 3; i < len(m.Pix); i += 4 {
			if m.Pix[i] != 255 {
				return true
			}
		}
		return false
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 7 {
		for x := b.Min.X; x < b.Max.X; x += 7 {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return true
			}
		}
	}
	return false
}

// Go로 직접 풀기 + 방향 정보 적용
func decodeGo(p string) (image.Image, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return nil, err
	}
	return applyOrientation(img, fileOrientation(p)), nil
}

// 어떤 형식이든 image.Image로 (일괄 변환·썸네일·배경 화면용)
func decodeAny(p string) (image.Image, error) {
	ext := strings.ToLower(filepath.Ext(p))
	switch {
	case ext == ".svg":
		return nil, errors.New("SVG는 일괄 변환에서 지원하지 않습니다")
	case ext == ".avif" || ext == ".ico" || ext == ".cur":
		out := filepath.Join(cacheDir("view"), cacheKey(p)+".png")
		if !fileExists(out) {
			if err := runFF(90*time.Second, "-i", p, "-frames:v", "1", out); err != nil {
				return nil, err
			}
		}
		return decodeGo(out)
	case browserExt[ext] || goExt[ext]:
		img, err := decodeGo(p)
		if err == nil {
			return img, nil
		}
		// 확장자와 실제 형식이 다를 때 등: ffmpeg로 한 번 더
		out := filepath.Join(cacheDir("view"), cacheKey(p)+".png")
		if e := runFF(90*time.Second, "-i", p, "-frames:v", "1", out); e == nil {
			return decodeGo(out)
		}
		return nil, err
	}
	v, err := viewablePath(p)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(v)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(v, ".jpg") { // RAW 미리 보기에 넣어 둔 방향 정보
		img = applyOrientation(img, fileOrientation(v))
	}
	return img, nil
}

// EXIF 방향(1~8)대로 돌리기
func applyOrientation(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	src := toNRGBA(img)
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		si := y * src.Stride
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			copy(dst.Pix[ny*dst.Stride+nx*4:ny*dst.Stride+nx*4+4], src.Pix[si+x*4:si+x*4+4])
		}
	}
	return dst
}

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	return n
}

// 크게 줄일 때: 먼저 정수 배로 평균 내어 줄이고(빠름) 남은 만큼은 고품질(Catmull-Rom)로
func resizeImage(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	if w <= 0 || h <= 0 || (w == b.Dx() && h == b.Dy()) {
		return img
	}
	src := img
	if f := min(b.Dx()/w, b.Dy()/h) / 2; f >= 2 {
		src = boxShrink(img, f)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return dst
}

func boxShrink(img image.Image, f int) image.Image {
	if yc, ok := img.(*image.YCbCr); ok && yc.SubsampleRatio == image.YCbCrSubsampleRatio420 || ok && yc.SubsampleRatio == image.YCbCrSubsampleRatio444 || ok && yc.SubsampleRatio == image.YCbCrSubsampleRatio422 {
		return boxShrinkYCbCr(yc, f)
	}
	src := toNRGBA(img)
	w, h := src.Rect.Dx()/f, src.Rect.Dy()/f
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	n := uint32(f * f)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl, a uint32
			for yy := 0; yy < f; yy++ {
				row := (y*f+yy)*src.Stride + x*f*4
				for xx := 0; xx < f; xx++ {
					p := src.Pix[row+xx*4 : row+xx*4+4]
					r += uint32(p[0])
					g += uint32(p[1])
					bl += uint32(p[2])
					a += uint32(p[3])
				}
			}
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

// JPEG(YCbCr)는 RGB로 바꾸기 전에 평면별로 줄임 → 큰 사진도 빠름
func boxShrinkYCbCr(src *image.YCbCr, f int) image.Image {
	b := src.Bounds()
	w, h := b.Dx()/f, b.Dy()/f
	dst := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
	n := uint32(f * f)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var Y, Cb, Cr uint32
			for yy := 0; yy < f; yy++ {
				for xx := 0; xx < f; xx++ {
					px, py := b.Min.X+x*f+xx, b.Min.Y+y*f+yy
					Y += uint32(src.Y[src.YOffset(px, py)])
					ci := src.COffset(px, py)
					Cb += uint32(src.Cb[ci])
					Cr += uint32(src.Cr[ci])
				}
			}
			dst.Y[y*dst.YStride+x] = uint8(Y / n)
			dst.Cb[y*dst.CStride+x] = uint8(Cb / n)
			dst.Cr[y*dst.CStride+x] = uint8(Cr / n)
		}
	}
	return dst
}

func fitSize(w, h, maxW, maxH int) (int, int) {
	if w <= maxW && h <= maxH {
		return w, h
	}
	s := min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	return max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
}

// ---------- RAW: 안에 든 큰 JPEG 미리 보기 꺼내기 ----------

func rawPreview(p, out string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	best, bestLen := -1, 0
	for i := 0; i+4 < len(b); {
		j := bytes.Index(b[i:], []byte{0xFF, 0xD8, 0xFF})
		if j < 0 {
			break
		}
		s := i + j
		if e := jpegSpan(b, s); e > s && e-s > bestLen {
			best, bestLen = s, e-s
			i = e
		} else {
			i = s + 3
		}
	}
	if best < 0 || bestLen < 50_000 {
		return "", errors.New("RAW 안에 미리 보기 그림이 없습니다")
	}
	jp := b[best : best+bestLen]
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jp))
	if err != nil || cfg.Width < 640 {
		return "", errors.New("RAW 미리 보기 그림이 너무 작습니다")
	}
	// RAW 쪽 방향 정보를 미리 보기 JPEG에 옮겨 적음 (다시 압축하지 않음)
	o := 1
	if t := newTiff(b); t != nil {
		o = t.orientation()
	} else if t := scanTiff(b[:min(len(b), 1<<20)]); t != nil {
		o = t.orientation()
	}
	if o != 1 || jpegExif(jp) != nil {
		if x, err := jpegSetOrientation(jp, o); err == nil {
			jp = x
		}
	}
	if err := os.WriteFile(out+".tmp", jp, 0644); err != nil {
		return "", err
	}
	return out, os.Rename(out+".tmp", out)
}

// s에서 시작하는 JPEG의 끝(바로 다음 위치). 일반 JPEG(기본·프로그레시브)만 인정
func jpegSpan(b []byte, s int) int {
	p := s + 2
	sofOK := false
	for p+4 <= len(b) {
		if b[p] != 0xFF {
			return -1
		}
		m := b[p+1]
		if m == 0xFF {
			p++
			continue
		}
		if m >= 0xD0 && m <= 0xD7 || m == 0x01 {
			p += 2
			continue
		}
		l := int(binary.BigEndian.Uint16(b[p+2:]))
		if l < 2 {
			return -1
		}
		switch m {
		case 0xC0, 0xC1, 0xC2:
			sofOK = true
		case 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF: // 무손실 등: 브라우저가 못 엶 (RAW 원본 데이터)
			return -1
		}
		if m == 0xDA {
			if !sofOK {
				return -1
			}
			// 압축 데이터: FF 뒤에 00이나 RSTn이 아닌 마커가 나올 때까지
			q := p + 2 + l
			for q+1 < len(b) {
				if b[q] == 0xFF {
					n := b[q+1]
					if n == 0x00 || (n >= 0xD0 && n <= 0xD7) || n == 0xFF {
						q += 2
						if n == 0xFF {
							q--
						}
						continue
					}
					if n == 0xD9 {
						return q + 2
					}
					// 다음 스캔(프로그레시브) 등
					p = q
					break
				}
				q++
			}
			if q+1 >= len(b) {
				return -1
			}
			continue
		}
		p += 2 + l
	}
	return -1
}

// ---------- Windows 코덱(WIC)으로 풀기: HEIC·RAW 등 ----------
// PowerShell 한 개를 계속 띄워 두고 요청을 한 줄씩 보냄 (매번 띄우면 1~2초씩 걸림)

var wic = struct {
	sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}{}

const wicScript = `[Console]::OutputEncoding=[Text.Encoding]::UTF8
[Console]::InputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName PresentationCore,WindowsBase
$I = [Windows.Media.Imaging]
while ($true) {
  $line = [Console]::In.ReadLine()
  if ($line -eq $null) { break }
  $a = $line.Split([char]9)
  try {
    $fs = [IO.File]::OpenRead($a[0])
    try {
      $dec = [Windows.Media.Imaging.BitmapDecoder]::Create($fs, [Windows.Media.Imaging.BitmapCreateOptions]::IgnoreColorProfile, [Windows.Media.Imaging.BitmapCacheOption]::OnLoad)
      $f = $dec.Frames[0]
      $src = [Windows.Media.Imaging.BitmapSource]$f
      $max = [int]$a[2]
      if ($max -gt 0 -and ($src.PixelWidth -gt $max -or $src.PixelHeight -gt $max)) {
        $s = [Math]::Min($max / $src.PixelWidth, $max / $src.PixelHeight)
        $src = New-Object Windows.Media.Imaging.TransformedBitmap($src, (New-Object Windows.Media.ScaleTransform($s, $s)))
      }
      $o = 1
      if ($a[3] -eq '1') { try { $q = $f.Metadata.GetQuery('System.Photo.Orientation'); if ($q) { $o = [int]$q } } catch {} }
      $tg = New-Object Windows.Media.TransformGroup
      if ($o -eq 2 -or $o -eq 4 -or $o -eq 5 -or $o -eq 7) { $tg.Children.Add((New-Object Windows.Media.ScaleTransform(-1, 1))) }
      $ang = 0
      switch ($o) { 3 {$ang=180} 4 {$ang=180} 5 {$ang=270} 6 {$ang=90} 7 {$ang=90} 8 {$ang=270} }
      if ($ang -ne 0) { $tg.Children.Add((New-Object Windows.Media.RotateTransform($ang))) }
      if ($tg.Children.Count -gt 0) { $src = New-Object Windows.Media.Imaging.TransformedBitmap($src, $tg) }
      if ($a[1].EndsWith('.png')) {
        $src = New-Object Windows.Media.Imaging.FormatConvertedBitmap($src, [Windows.Media.PixelFormats]::Bgra32, $null, 0)
        $enc = New-Object Windows.Media.Imaging.PngBitmapEncoder
      } else {
        $src = New-Object Windows.Media.Imaging.FormatConvertedBitmap($src, [Windows.Media.PixelFormats]::Bgr24, $null, 0)
        $enc = New-Object Windows.Media.Imaging.JpegBitmapEncoder
        $enc.QualityLevel = 93
      }
      $enc.Frames.Add([Windows.Media.Imaging.BitmapFrame]::Create($src))
      $out = [IO.File]::Create($a[1])
      try { $enc.Save($out) } finally { $out.Close() }
      [Console]::Out.WriteLine('OK ' + $src.PixelWidth + ' ' + $src.PixelHeight)
    } finally { $fs.Close() }
  } catch {
    [Console]::Out.WriteLine('ERR ' + ($_.Exception.Message -replace '\s+', ' '))
  }
  [Console]::Out.Flush()
}`

func wicConvert(in, out string, maxSide int, orient bool) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("Windows 코덱이 없는 환경입니다")
	}
	wic.Lock()
	defer wic.Unlock()
	for try := 0; try < 2; try++ {
		if wic.cmd == nil {
			sp := filepath.Join(appDir, "wic.ps1")
			os.WriteFile(sp, append([]byte("\xef\xbb\xbf"), wicScript...), 0644)
			cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass", "-File", sp)
			hideWindow(cmd)
			stdin, _ := cmd.StdinPipe()
			stdout, _ := cmd.StdoutPipe()
			if err := cmd.Start(); err != nil {
				return "", err
			}
			wic.cmd, wic.in, wic.out = cmd, stdin, bufio.NewReader(stdout)
		}
		o := "0"
		if orient {
			o = "1"
		}
		tmp := out + ".wic" + filepath.Ext(out)
		if strings.HasSuffix(out, ".png") {
			tmp = out + ".wic.png"
		}
		if _, err := io.WriteString(wic.in, in+"\t"+tmp+"\t"+strconv.Itoa(maxSide)+"\t"+o+"\n"); err != nil {
			wicReset()
			continue
		}
		type res struct {
			s   string
			err error
		}
		ch := make(chan res, 1)
		go func() {
			for {
				l, err := wic.out.ReadString('\n')
				l = strings.TrimSpace(strings.TrimPrefix(l, "\xef\xbb\xbf"))
				if err != nil || strings.HasPrefix(l, "OK") || strings.HasPrefix(l, "ERR") {
					ch <- res{l, err}
					return
				}
			}
		}()
		select {
		case r := <-ch:
			if r.err != nil {
				wicReset()
				continue
			}
			if strings.HasPrefix(r.s, "OK") {
				os.Remove(out)
				if err := os.Rename(tmp, out); err != nil {
					return "", err
				}
				return out, nil
			}
			os.Remove(tmp)
			msg := strings.TrimPrefix(r.s, "ERR ")
			if strings.Contains(msg, "0x88982F50") || strings.Contains(strings.ToLower(msg), "no imaging component") || strings.Contains(msg, "구성 요소") {
				msg = "Windows에 이 형식의 코덱이 없습니다 (HEIC는 'HEIF 이미지 확장', RAW는 'Raw 이미지 확장'을 Microsoft Store에서 설치)"
			}
			return "", errors.New(msg)
		case <-time.After(90 * time.Second):
			wicReset()
			return "", errors.New("시간이 너무 오래 걸립니다")
		}
	}
	return "", errors.New("Windows 코덱으로 열지 못했습니다")
}

func wicReset() {
	if wic.cmd != nil && wic.cmd.Process != nil {
		wic.cmd.Process.Kill()
	}
	wic.cmd = nil
}

// ---------- 썸네일 ----------

var thumbSem = make(chan struct{}, max(2, runtime.NumCPU()/2))

func thumbPath(p string, size int) string {
	return filepath.Join(cacheDir("thumb"), cacheKey(p)+"_"+strconv.Itoa(size)+".jpg")
}

func dropThumb(p string) {
	for _, s := range []int{160, 320} {
		os.Remove(thumbPath(p, s))
	}
}

func makeThumb(p string, size int) (string, error) {
	out := thumbPath(p, size)
	if fileExists(out) {
		return out, nil
	}
	thumbSem <- struct{}{}
	defer func() { <-thumbSem }()
	if fileExists(out) {
		return out, nil
	}
	ext := strings.ToLower(filepath.Ext(p))
	var img image.Image
	var err error
	if ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif" {
		img = exifThumb(p, size)
	}
	if img == nil && (wicExt[ext] || rawExt[ext]) && runtime.GOOS == "windows" {
		// 작은 크기로 바로 풀기
		if _, e := os.Stat(out); e != nil {
			if v, e := viewablePath(p); e == nil {
				img, err = decodeFile(v)
				if err == nil && strings.HasSuffix(v, ".jpg") {
					img = applyOrientation(img, fileOrientation(v))
				}
			} else {
				err = e
			}
		}
	}
	if img == nil && err == nil {
		img, err = decodeAny(p)
	}
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	w, h := fitSize(b.Dx(), b.Dy(), size, size)
	t := resizeImage(img, w, h)
	var buf bytes.Buffer
	if hasAlpha(t) { // 투명한 곳은 회색 체크무늬 대신 어두운 배경
		bg := image.NewNRGBA(t.Bounds())
		draw.Draw(bg, bg.Bounds(), &image.Uniform{color.NRGBA{40, 40, 44, 255}}, image.Point{}, draw.Src)
		draw.Draw(bg, bg.Bounds(), t, t.Bounds().Min, draw.Over)
		t = bg
	}
	if err := jpeg.Encode(&buf, t, &jpeg.Options{Quality: 82}); err != nil {
		return "", err
	}
	if err := os.WriteFile(out+".tmp", buf.Bytes(), 0644); err != nil {
		return "", err
	}
	return out, os.Rename(out+".tmp", out)
}

func decodeFile(p string) (image.Image, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(bufio.NewReader(f))
	return img, err
}

// JPEG 안의 작은 미리 보기(160px 안팎)로 빠르게
func exifThumb(p string, size int) image.Image {
	if size > 200 {
		return nil
	}
	t := fileExif(p)
	if t == nil {
		return nil
	}
	es, next := t.entries(t.ifd0())
	if es == nil || next <= 0 {
		return nil
	}
	var off, ln int
	if tes, _ := t.entries(next); tes != nil {
		for _, e := range tes {
			if e.tag == 0x0201 {
				off = int(t.uintVal(e, 0))
			}
			if e.tag == 0x0202 {
				ln = int(t.uintVal(e, 0))
			}
		}
	}
	if off <= 0 || ln <= 0 || off+ln > len(t.b) {
		return nil
	}
	img, err := jpeg.Decode(bytes.NewReader(t.b[off : off+ln]))
	if err != nil || img.Bounds().Dx() < 150 {
		return nil
	}
	// 본 사진과 가로세로 비율이 다르면(검은 띠) 쓰지 않음
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(readHead(p, 256<<10))); err == nil {
		r1 := float64(cfg.Width) / float64(cfg.Height)
		r2 := float64(img.Bounds().Dx()) / float64(img.Bounds().Dy())
		if r1/r2 > 1.04 || r2/r1 > 1.04 {
			return nil
		}
	}
	return applyOrientation(img, t.orientation())
}

// ---------- HTTP ----------

func registerImages(mux *http.ServeMux) {
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		v, err := viewablePath(p)
		if err != nil {
			w.Header().Set("X-Error", urlEsc(err.Error()))
			http.Error(w, err.Error(), 415)
			return
		}
		if strings.EqualFold(filepath.Ext(v), ".svg") {
			w.Header().Set("Content-Security-Policy", "script-src 'none'")
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, v)
	})
	mux.HandleFunc("/thumb", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		size := 160
		if s, _ := strconv.Atoi(r.URL.Query().Get("s")); s > 160 {
			size = 320
		}
		t, err := makeThumb(p, size)
		if err != nil {
			http.Error(w, err.Error(), 415)
			return
		}
		w.Header().Set("Cache-Control", "max-age=600")
		http.ServeFile(w, r, t)
	})
	// 사진 정보
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		st, err := os.Stat(p)
		if err != nil {
			writeErr(w, 404, errors.New("파일을 찾을 수 없습니다"))
			return
		}
		out := map[string]any{"path": p, "name": filepath.Base(p), "size": st.Size(), "mtime": st.ModTime().UnixMilli(),
			"ext": strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")}
		if t := fileExif(p); t != nil {
			out["exif"] = t.summary()
		}
		out["dpi"] = fileDPI(p)
		ext := strings.ToLower(filepath.Ext(p))
		out["canStrip"] = ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif" || ext == ".png" || ext == ".webp"
		out["lossless"] = ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif"
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/tools", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			go ensureFFmpeg()
		}
		writeJSON(w, ffStatus())
	})
}

func urlEsc(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c < 0x80 && c >= 0x20 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// 파일에 적힌 해상도(DPI): JPEG JFIF, PNG pHYs, EXIF XResolution
func fileDPI(p string) int {
	ext := strings.ToLower(filepath.Ext(p))
	b := readHead(p, 256<<10)
	switch {
	case ext == ".jpg" || ext == ".jpeg" || ext == ".jfif" || ext == ".jpe":
		if segs, _, err := jpegSegments(b); err == nil {
			for _, s := range segs {
				if s.marker == 0xE0 && s.end-s.start >= 18 && string(b[s.start+4:s.start+9]) == "JFIF\x00" {
					u, x := b[s.start+11], binary.BigEndian.Uint16(b[s.start+12:])
					if u == 1 && x > 1 {
						return int(x)
					}
					if u == 2 && x > 1 {
						return int(float64(x)*2.54 + 0.5)
					}
				}
			}
		}
	case ext == ".png":
		if cs, err := pngChunks(b); err == nil {
			for _, c := range cs {
				if c.typ == "pHYs" && len(c.data) == 9 && c.data[8] == 1 {
					return int(float64(binary.BigEndian.Uint32(c.data))*0.0254 + 0.5)
				}
			}
		}
	}
	if t := fileExif(p); t != nil {
		if e, ok := t.find(t.ifd0(), 0x011A); ok {
			if v := t.ratVal(e, 0); v > 1 {
				return int(v + 0.5)
			}
		}
	}
	return 0
}
