package main

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"testing"
)

func TestExifAndOrientation(t *testing.T) {
	p := "/tmp/ivimg/photo 1.jpg"
	if !fileExists(p) {
		t.Skip("no test image")
	}
	tb := fileExif(p)
	if tb == nil {
		t.Fatal("no exif")
	}
	s := tb.summary()
	t.Logf("%+v", s)
	if s.Orientation != 6 || !s.HasGPS || s.Lat < 37.5 || s.Lon < 126.9 {
		t.Fatalf("bad summary %+v", s)
	}
	data, _ := os.ReadFile(p)
	// 방향 바꾸기
	out, err := jpegSetOrientation(data, composeOrientation(6, 90, ""))
	if err != nil {
		t.Fatal(err)
	}
	if o := jpegExif(out).orientation(); o != 3 {
		t.Fatalf("orientation after rot 90 = %d, want 3", o)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal("broken jpeg", err)
	}
	// 위치만 지우기
	ng, err := jpegStrip(data, "nogps")
	if err != nil {
		t.Fatal(err)
	}
	s2 := jpegExif(ng).summary()
	if s2.HasGPS || s2.Orientation != 6 || s2.Taken == "" {
		t.Fatalf("nogps: %+v", s2)
	}
	if bytes.Contains(ng, []byte{0, 0, 0, 37, 0, 0, 0, 1}) {
		t.Log("gps bytes may remain")
	}
	// 모두 지우기 → 방향만 남음
	nn, _ := jpegStrip(data, "none")
	s3 := jpegExif(nn).summary()
	if s3.Orientation != 6 || len(s3.Rows) > 1 {
		t.Fatalf("none: %+v", s3)
	}
	if _, err := jpeg.Decode(bytes.NewReader(nn)); err != nil {
		t.Fatal(err)
	}
	// 방향 없는 JPEG에 방향 넣기
	plain, _ := os.ReadFile("/tmp/ivimg/photo 2.jpg")
	o2, _ := jpegSetOrientation(plain, 8)
	if jpegExif(o2).orientation() != 8 {
		t.Fatal("insert orientation failed")
	}
	// 편집본에 원본 정보 붙이기
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 100, 50)), nil)
	m := jpegApplyMeta(buf.Bytes(), tb, 300, 100, 50, "nogps")
	t2 := jpegExif(m)
	if t2 == nil || t2.orientation() != 1 || t2.summary().HasGPS {
		t.Fatal("applyMeta failed")
	}
	if fileDPIBytes(m) != 300 {
		t.Fatalf("dpi %d", fileDPIBytes(m))
	}
	// 손실 없는 회전 계산
	for _, c := range []struct {
		cur, rot int
		flip     string
		want     int
	}{{1, 90, "", 6}, {6, 90, "", 3}, {1, 270, "", 8}, {1, 0, "h", 2}, {1, 0, "v", 4}, {6, 0, "h", 5}, {8, 0, "h", 7}} {
		if g := composeOrientation(c.cur, c.rot, c.flip); g != c.want {
			t.Errorf("compose(%d,%d,%s)=%d want %d", c.cur, c.rot, c.flip, g, c.want)
		}
	}
}

func fileDPIBytes(b []byte) int {
	os.WriteFile("/tmp/dpitest.jpg", b, 0644)
	return fileDPI("/tmp/dpitest.jpg")
}

func TestApplyOrientationDims(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	if b := applyOrientation(img, 6).Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatal(b)
	}
}

func TestDIB(t *testing.T) {
	// 2x2, 24비트, 아래에서 위로
	hdr := make([]byte, 40)
	le := func(o int, v uint32) {
		hdr[o], hdr[o+1], hdr[o+2], hdr[o+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	}
	le(0, 40)
	le(4, 2)
	le(8, 2)
	hdr[12], hdr[14] = 1, 24
	px := []byte{0, 0, 255, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 0} // 줄마다 4바이트 맞춤
	b, err := dibToPNG(append(hdr, px...))
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r, g, bb, _ := img.At(0, 1).RGBA()
	if r>>8 != 255 || g != 0 || bb != 0 {
		t.Fatalf("bottom-left should be red: %d %d %d", r>>8, g>>8, bb>>8)
	}
}
