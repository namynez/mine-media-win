package main

// 사진 정보(EXIF) 읽기·고치기와 JPEG/PNG/WebP 안의 정보 덩어리 다루기.
// 화질을 건드리지 않고(다시 압축하지 않고) 정보만 바꾸거나 지울 수 있게 직접 다룬다.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// ---------- TIFF(EXIF) 구조 ----------

type tiffBlock struct {
	b  []byte
	bo binary.ByteOrder
}

type ifdEntry struct {
	tag, typ uint16
	count    uint32
	at       int // 이 항목(12바이트)의 위치
}

var tiffTypeSize = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4}

func newTiff(b []byte) *tiffBlock {
	if len(b) < 8 {
		return nil
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return nil
	}
	if bo.Uint16(b[2:]) != 42 {
		return nil
	}
	return &tiffBlock{b: b, bo: bo}
}

func (t *tiffBlock) u16(o int) uint16 {
	if o < 0 || o+2 > len(t.b) {
		return 0
	}
	return t.bo.Uint16(t.b[o:])
}
func (t *tiffBlock) u32(o int) uint32 {
	if o < 0 || o+4 > len(t.b) {
		return 0
	}
	return t.bo.Uint32(t.b[o:])
}

func (t *tiffBlock) ifd0() int { return int(t.u32(4)) }

func (t *tiffBlock) entries(off int) ([]ifdEntry, int) {
	if off <= 0 || off+2 > len(t.b) {
		return nil, 0
	}
	n := int(t.u16(off))
	if n > 1000 || off+2+n*12+4 > len(t.b) {
		return nil, 0
	}
	es := make([]ifdEntry, 0, n)
	for i := 0; i < n; i++ {
		at := off + 2 + i*12
		es = append(es, ifdEntry{tag: t.u16(at), typ: t.u16(at + 2), count: t.u32(at + 4), at: at})
	}
	return es, int(t.u32(off + 2 + n*12))
}

func (t *tiffBlock) find(off int, tag uint16) (ifdEntry, bool) {
	es, _ := t.entries(off)
	for _, e := range es {
		if e.tag == tag {
			return e, true
		}
	}
	return ifdEntry{}, false
}

// 값이 들어 있는 위치와 길이
func (t *tiffBlock) valueAt(e ifdEntry) (int, int) {
	sz := tiffTypeSize[e.typ] * int(e.count)
	if sz <= 4 {
		return e.at + 8, sz
	}
	o := int(t.u32(e.at + 8))
	if o < 0 || o+sz > len(t.b) {
		return -1, 0
	}
	return o, sz
}

func (t *tiffBlock) uintVal(e ifdEntry, i int) uint32 {
	o, _ := t.valueAt(e)
	if o < 0 {
		return 0
	}
	switch e.typ {
	case 1, 7, 6:
		if o+i < len(t.b) {
			return uint32(t.b[o+i])
		}
	case 3, 8:
		return uint32(t.u16(o + 2*i))
	case 4, 9, 13:
		return t.u32(o + 4*i)
	}
	return 0
}

func (t *tiffBlock) ratVal(e ifdEntry, i int) float64 {
	o, _ := t.valueAt(e)
	if o < 0 {
		return 0
	}
	switch e.typ {
	case 5:
		n, d := t.u32(o+8*i), t.u32(o+8*i+4)
		if d == 0 {
			return 0
		}
		return float64(n) / float64(d)
	case 10:
		n, d := int32(t.u32(o+8*i)), int32(t.u32(o+8*i+4))
		if d == 0 {
			return 0
		}
		return float64(n) / float64(d)
	case 3, 4, 1, 8, 9:
		return float64(t.uintVal(e, i))
	}
	return 0
}

func (t *tiffBlock) strVal(e ifdEntry) string {
	o, n := t.valueAt(e)
	if o < 0 {
		return ""
	}
	s := string(t.b[o : o+n])
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func (t *tiffBlock) subIFD(tag uint16) int {
	e, ok := t.find(t.ifd0(), tag)
	if !ok {
		return 0
	}
	return int(t.uintVal(e, 0))
}

// ---------- 읽기 ----------

func (t *tiffBlock) orientation() int {
	if e, ok := t.find(t.ifd0(), 0x0112); ok {
		if o := int(t.uintVal(e, 0)); o >= 1 && o <= 8 {
			return o
		}
	}
	return 1
}

type infoRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

type exifSummary struct {
	Rows        []infoRow `json:"rows"`
	Lat         float64   `json:"lat,omitempty"`
	Lon         float64   `json:"lon,omitempty"`
	HasGPS      bool      `json:"hasGps"`
	Orientation int       `json:"orientation"`
	Taken       string    `json:"taken,omitempty"`
}

func (t *tiffBlock) summary() exifSummary {
	s := exifSummary{Orientation: t.orientation()}
	i0, ex, gps := t.ifd0(), t.subIFD(0x8769), t.subIFD(0x8825)
	str := func(off int, tag uint16) string {
		if e, ok := t.find(off, tag); ok {
			return t.strVal(e)
		}
		return ""
	}
	rat := func(off int, tag uint16) (float64, bool) {
		if e, ok := t.find(off, tag); ok {
			return t.ratVal(e, 0), true
		}
		return 0, false
	}
	add := func(k, l, v string) {
		if v != "" {
			s.Rows = append(s.Rows, infoRow{k, l, v})
		}
	}
	taken := str(ex, 0x9003)
	if taken == "" {
		taken = str(i0, 0x0132)
	}
	if len(taken) >= 19 { // 2024:05:01 13:22:10 → 2024-05-01 13:22:10
		taken = strings.Replace(taken[:10], ":", "-", 2) + taken[10:19]
	}
	s.Taken = taken
	add("taken", "찍은 날짜", taken)
	mk, md := str(i0, 0x010F), str(i0, 0x0110)
	if mk != "" && strings.HasPrefix(strings.ToLower(md), strings.ToLower(strings.Fields(mk + " x")[0])) {
		mk = ""
	}
	add("camera", "카메라", strings.TrimSpace(mk+" "+md))
	add("lens", "렌즈", str(ex, 0xA434))
	var exp []string
	if v, ok := rat(ex, 0x829A); ok && v > 0 {
		if v < 1 {
			exp = append(exp, fmt.Sprintf("1/%.0f초", 1/v))
		} else {
			exp = append(exp, fmt.Sprintf("%g초", math.Round(v*10)/10))
		}
	}
	if v, ok := rat(ex, 0x829D); ok && v > 0 {
		exp = append(exp, fmt.Sprintf("f/%.1f", v))
	}
	if e, ok := t.find(ex, 0x8827); ok {
		exp = append(exp, fmt.Sprintf("ISO %d", t.uintVal(e, 0)))
	}
	if v, ok := rat(ex, 0x920A); ok && v > 0 {
		f := fmt.Sprintf("%gmm", math.Round(v*10)/10)
		if e, ok := t.find(ex, 0xA405); ok && t.uintVal(e, 0) > 0 && float64(t.uintVal(e, 0)) != math.Round(v) {
			f += fmt.Sprintf(" (35mm 환산 %dmm)", t.uintVal(e, 0))
		}
		exp = append(exp, f)
	}
	add("exposure", "촬영 설정", strings.Join(exp, " · "))
	if v, ok := rat(ex, 0x9204); ok && v != 0 {
		add("bias", "노출 보정", fmt.Sprintf("%+.1f EV", v))
	}
	if e, ok := t.find(ex, 0x9209); ok {
		if t.uintVal(e, 0)&1 == 1 {
			add("flash", "플래시", "터짐")
		} else {
			add("flash", "플래시", "안 터짐")
		}
	}
	if e, ok := t.find(ex, 0xA403); ok {
		add("wb", "화이트 밸런스", map[uint32]string{0: "자동", 1: "수동"}[t.uintVal(e, 0)])
	}
	add("software", "프로그램", str(i0, 0x0131))
	add("artist", "만든 사람", str(i0, 0x013B))
	add("copyright", "저작권", str(i0, 0x8298))
	add("desc", "설명", str(i0, 0x010E))
	if s.Orientation != 1 {
		add("orient", "방향 정보", map[int]string{2: "좌우 뒤집힘", 3: "180° 회전", 4: "상하 뒤집힘", 5: "뒤집힘+90°", 6: "오른쪽으로 90°", 7: "뒤집힘+270°", 8: "왼쪽으로 90°"}[s.Orientation])
	}
	if gps > 0 {
		lat, lok := t.gpsCoord(gps, 0x0002, 0x0001)
		lon, ook := t.gpsCoord(gps, 0x0004, 0x0003)
		if lok && ook && !(lat == 0 && lon == 0) {
			s.Lat, s.Lon, s.HasGPS = lat, lon, true
			v := fmt.Sprintf("%.5f, %.5f", lat, lon)
			if e, ok := t.find(gps, 0x0006); ok {
				v += fmt.Sprintf(" · 고도 %.0fm", t.ratVal(e, 0))
			}
			add("gps", "위치", v)
		} else {
			s.HasGPS = true // 좌표는 비었어도 위치 정보 항목은 있음
		}
	}
	return s
}

func (t *tiffBlock) gpsCoord(gps int, tag, refTag uint16) (float64, bool) {
	e, ok := t.find(gps, tag)
	if !ok || e.count < 3 {
		return 0, false
	}
	v := t.ratVal(e, 0) + t.ratVal(e, 1)/60 + t.ratVal(e, 2)/3600
	if r, ok := t.find(gps, refTag); ok {
		if ref := t.strVal(r); ref == "S" || ref == "W" {
			v = -v
		}
	}
	return v, true
}

// ---------- 고치기 (제자리에서) ----------

func (t *tiffBlock) setOrientation(o int) bool {
	e, ok := t.find(t.ifd0(), 0x0112)
	if !ok || e.typ != 3 {
		return false
	}
	t.bo.PutUint16(t.b[e.at+8:], uint16(o))
	return true
}

// IFD0에 항목 하나 추가: 기존 값 위치는 그대로 두고 새 IFD0를 끝에 붙인 뒤 시작 위치만 바꿈
func (t *tiffBlock) addTag0(tag, typ uint16, count uint32, val uint32) {
	off := t.ifd0()
	es, next := t.entries(off)
	var nb bytes.Buffer
	nb.Write(t.b)
	for nb.Len()%2 != 0 {
		nb.WriteByte(0)
	}
	newOff := nb.Len()
	w2 := make([]byte, 2)
	w4 := make([]byte, 4)
	t.bo.PutUint16(w2, uint16(len(es)+1))
	nb.Write(w2)
	inserted := false
	put := func(tg, ty uint16, c uint32, raw []byte) {
		t.bo.PutUint16(w2, tg)
		nb.Write(w2)
		t.bo.PutUint16(w2, ty)
		nb.Write(w2)
		t.bo.PutUint32(w4, c)
		nb.Write(w4)
		nb.Write(raw)
	}
	newRaw := make([]byte, 4)
	if typ == 3 {
		t.bo.PutUint16(newRaw, uint16(val))
	} else {
		t.bo.PutUint32(newRaw, val)
	}
	for _, e := range es {
		if !inserted && e.tag > tag {
			put(tag, typ, count, newRaw)
			inserted = true
		}
		nb.Write(t.b[e.at : e.at+12])
	}
	if !inserted {
		put(tag, typ, count, newRaw)
	}
	t.bo.PutUint32(w4, uint32(next))
	nb.Write(w4)
	t.b = nb.Bytes()
	t.bo.PutUint32(t.b[4:], uint32(newOff))
}

func (t *tiffBlock) zero(o, n int) {
	if o < 0 || n <= 0 || o+n > len(t.b) {
		return
	}
	for i := o; i < o+n; i++ {
		t.b[i] = 0
	}
}

// 위치(GPS) 정보 지우기: 항목을 빼고 그 내용도 0으로 덮음
func (t *tiffBlock) removeGPS() bool {
	off := t.ifd0()
	es, _ := t.entries(off)
	idx := -1
	for i, e := range es {
		if e.tag == 0x8825 {
			idx = i
		}
	}
	if idx < 0 {
		return false
	}
	gps := int(t.uintVal(es[idx], 0))
	if ges, _ := t.entries(gps); ges != nil {
		for _, g := range ges {
			if o, n := t.valueAt(g); n > 4 {
				t.zero(o, n)
			}
		}
		t.zero(gps, 2+len(ges)*12+4)
	}
	// IFD0 항목 목록에서 빼기
	n := len(es)
	copy(t.b[off+2+idx*12:], t.b[off+2+(idx+1)*12:off+2+n*12+4])
	t.bo.PutUint16(t.b[off:], uint16(n-1))
	t.zero(off+2+(n-1)*12+4, 12)
	return true
}

// 두 번째 IFD(작은 미리보기 그림) 떼기: 편집한 뒤에는 옛 그림이라 맞지 않음
func (t *tiffBlock) dropThumb() {
	off := t.ifd0()
	es, next := t.entries(off)
	if next <= 0 || es == nil {
		return
	}
	if tes, _ := t.entries(next); tes != nil {
		var to, tl int
		for _, e := range tes {
			if e.tag == 0x0201 {
				to = int(t.uintVal(e, 0))
			}
			if e.tag == 0x0202 {
				tl = int(t.uintVal(e, 0))
			}
		}
		t.zero(to, tl)
	}
	t.bo.PutUint32(t.b[off+2+len(es)*12:], 0)
}

func (t *tiffBlock) setPixelDims(w, h int) {
	ex := t.subIFD(0x8769)
	for tag, v := range map[uint16]int{0xA002: w, 0xA003: h} {
		if e, ok := t.find(ex, tag); ok {
			if e.typ == 3 && v < 65536 {
				t.bo.PutUint16(t.b[e.at+8:], uint16(v))
			} else if e.typ == 4 {
				t.bo.PutUint32(t.b[e.at+8:], uint32(v))
			}
		}
	}
}

// 방향 정보 하나만 든 작은 EXIF
func minimalExif(o int) []byte {
	b := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(o), 0, 0, 0, 0, 0, 0}
	return b
}

// ---------- JPEG ----------

type jseg struct {
	marker     byte
	start, end int
}

func jpegSegments(b []byte) ([]jseg, int, error) {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil, 0, fmt.Errorf("JPEG가 아닙니다")
	}
	var segs []jseg
	p := 2
	for p+4 <= len(b) {
		if b[p] != 0xFF {
			return nil, 0, fmt.Errorf("JPEG 구조 오류")
		}
		for p < len(b) && b[p] == 0xFF && p+1 < len(b) && b[p+1] == 0xFF {
			p++
		}
		m := b[p+1]
		if m == 0xDA || m == 0xD9 {
			return segs, p, nil
		}
		if (m >= 0xD0 && m <= 0xD7) || m == 0x01 {
			p += 2
			continue
		}
		l := int(binary.BigEndian.Uint16(b[p+2:]))
		if p+2+l > len(b) {
			return nil, 0, fmt.Errorf("JPEG 구조 오류")
		}
		segs = append(segs, jseg{m, p, p + 2 + l})
		p += 2 + l
	}
	return nil, 0, fmt.Errorf("JPEG 끝을 찾지 못함")
}

func isExifSeg(b []byte, s jseg) bool {
	return s.marker == 0xE1 && s.end-s.start > 10 && string(b[s.start+4:s.start+10]) == "Exif\x00\x00"
}
func isXmpSeg(b []byte, s jseg) bool {
	return s.marker == 0xE1 && bytes.HasPrefix(b[s.start+4:s.end], []byte("http://ns.adobe.com/xap/"))
}

func jpegExif(b []byte) *tiffBlock {
	segs, _, err := jpegSegments(b)
	if err != nil {
		return nil
	}
	for _, s := range segs {
		if isExifSeg(b, s) {
			return newTiff(append([]byte(nil), b[s.start+10:s.end]...))
		}
	}
	return nil
}

func makeSeg(marker byte, payload []byte) []byte {
	out := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(out[2:], uint16(len(payload)+2))
	return append(out, payload...)
}

func exifSeg(t []byte) []byte {
	if len(t)+8 > 65533 {
		return nil
	}
	return makeSeg(0xE1, append([]byte("Exif\x00\x00"), t...))
}

func jfifSeg(dpi int) []byte {
	p := []byte{'J', 'F', 'I', 'F', 0, 1, 1, 1, 0, 72, 0, 72, 0, 0}
	if dpi > 0 {
		binary.BigEndian.PutUint16(p[8:], uint16(dpi))
		binary.BigEndian.PutUint16(p[10:], uint16(dpi))
	} else {
		p[7] = 0
		binary.BigEndian.PutUint16(p[8:], 1)
		binary.BigEndian.PutUint16(p[10:], 1)
	}
	return makeSeg(0xE0, p)
}

// 세그먼트를 골라 다시 조립. keep이 false면 뺌, repl이 있으면 바꿔 넣음, afterHead는 APP0 뒤(없으면 SOI 뒤)에 넣을 것
func jpegRebuild(b []byte, segs []jseg, sos int, f func(s jseg) (keep bool, repl []byte), afterHead [][]byte) []byte {
	var out bytes.Buffer
	out.Write(b[:2])
	headDone := false
	flushHead := func() {
		if !headDone {
			for _, x := range afterHead {
				out.Write(x)
			}
			headDone = true
		}
	}
	for i, s := range segs {
		if s.marker != 0xE0 || i > 0 {
			flushHead()
		}
		keep, repl := f(s)
		if repl != nil {
			out.Write(repl)
		} else if keep {
			out.Write(b[s.start:s.end])
		}
		if s.marker == 0xE0 && i == 0 {
			flushHead()
		}
	}
	flushHead()
	out.Write(b[sos:])
	return out.Bytes()
}

// 새로 만든(브라우저가 압축한) JPEG에 해상도(DPI)와 원본 사진 정보를 붙임
func jpegApplyMeta(enc []byte, src *tiffBlock, dpi, w, h int, mode string) []byte {
	segs, sos, err := jpegSegments(enc)
	if err != nil {
		return enc
	}
	var add [][]byte
	hasJFIF := false
	for _, s := range segs {
		if s.marker == 0xE0 {
			hasJFIF = true
		}
	}
	if !hasJFIF && dpi > 0 {
		add = append(add, jfifSeg(dpi))
	}
	if src != nil && mode != "none" {
		t := &tiffBlock{b: append([]byte(nil), src.b...), bo: src.bo}
		if !t.setOrientation(1) && t.orientation() != 1 {
			t.addTag0(0x0112, 3, 1, 1)
		}
		t.dropThumb()
		t.setPixelDims(w, h)
		if mode == "nogps" {
			t.removeGPS()
		}
		if x := exifSeg(t.b); x != nil {
			add = append(add, x)
		}
	}
	return jpegRebuild(enc, segs, sos, func(s jseg) (bool, []byte) {
		if s.marker == 0xE0 && dpi > 0 && string(enc[s.start+4:s.start+9]) == "JFIF\x00" {
			return true, jfifSeg(dpi)
		}
		if isExifSeg(enc, s) {
			return false, nil
		}
		return true, nil
	}, add)
}

// 사진 정보 지우기 (다시 압축하지 않음). mode: nogps(위치만) | none(모두)
func jpegStrip(b []byte, mode string) ([]byte, error) {
	segs, sos, err := jpegSegments(b)
	if err != nil {
		return nil, err
	}
	o := 1
	if t := jpegExif(b); t != nil {
		o = t.orientation()
	}
	var add [][]byte
	if mode == "none" && o != 1 {
		add = append(add, exifSeg(minimalExif(o))) // 방향만은 남겨야 사진이 눕지 않음
	}
	return jpegRebuild(b, segs, sos, func(s jseg) (bool, []byte) {
		switch {
		case isExifSeg(b, s):
			if mode == "nogps" {
				t := newTiff(append([]byte(nil), b[s.start+10:s.end]...))
				if t == nil {
					return false, nil
				}
				t.removeGPS()
				return true, exifSeg(t.b)
			}
			return false, nil
		case isXmpSeg(b, s): // XMP에도 위치가 들어 있을 수 있음
			return false, nil
		case mode == "none" && (s.marker == 0xE1 || s.marker == 0xED || s.marker == 0xFE || s.marker == 0xEC):
			return false, nil
		}
		return true, nil
	}, add), nil
}

// 화질 손실 없는 회전: 방향 정보(orientation)만 바꿈
func jpegSetOrientation(b []byte, o int) ([]byte, error) {
	segs, sos, err := jpegSegments(b)
	if err != nil {
		return nil, err
	}
	found := false
	out := jpegRebuild(b, segs, sos, func(s jseg) (bool, []byte) {
		if isExifSeg(b, s) && !found {
			t := newTiff(append([]byte(nil), b[s.start+10:s.end]...))
			if t == nil {
				return false, nil
			}
			found = true
			if !t.setOrientation(o) {
				t.addTag0(0x0112, 3, 1, uint32(o))
			}
			if x := exifSeg(t.b); x != nil {
				return true, x
			}
			return true, exifSeg(minimalExif(o))
		}
		return true, nil
	}, nil)
	if !found {
		out = jpegRebuild(b, segs, sos, func(s jseg) (bool, []byte) { return true, nil }, [][]byte{exifSeg(minimalExif(o))})
	}
	return out, nil
}

// ---------- PNG ----------

type pchunk struct {
	typ        string
	start, end int // 길이 필드부터 CRC 끝까지
	data       []byte
}

var pngSig = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

func pngChunks(b []byte) ([]pchunk, error) {
	if !bytes.HasPrefix(b, pngSig) {
		return nil, fmt.Errorf("PNG가 아닙니다")
	}
	var cs []pchunk
	p := 8
	for p+12 <= len(b) {
		l := int(binary.BigEndian.Uint32(b[p:]))
		if l < 0 || p+12+l > len(b) {
			return nil, fmt.Errorf("PNG 구조 오류")
		}
		cs = append(cs, pchunk{typ: string(b[p+4 : p+8]), start: p, end: p + 12 + l, data: b[p+8 : p+8+l]})
		p += 12 + l
		if cs[len(cs)-1].typ == "IEND" {
			break
		}
	}
	return cs, nil
}

func makeChunk(typ string, data []byte) []byte {
	out := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(out, uint32(len(data)))
	copy(out[4:], typ)
	out = append(out, data...)
	crc := crc32.NewIEEE()
	crc.Write([]byte(typ))
	crc.Write(data)
	return binary.BigEndian.AppendUint32(out, crc.Sum32())
}

func pngExif(b []byte) *tiffBlock {
	cs, err := pngChunks(b)
	if err != nil {
		return nil
	}
	for _, c := range cs {
		if c.typ == "eXIf" {
			return newTiff(append([]byte(nil), c.data...))
		}
	}
	return nil
}

// dpi>0이면 pHYs, src가 있으면 eXIf를 넣음. strip이 "none"이면 글 정보까지 뺌
func pngApplyMeta(b []byte, src *tiffBlock, dpi, w, h int, mode string) []byte {
	cs, err := pngChunks(b)
	if err != nil {
		return b
	}
	var out bytes.Buffer
	out.Write(pngSig)
	for _, c := range cs {
		switch c.typ {
		case "pHYs":
			if dpi > 0 {
				continue
			}
		case "eXIf":
			continue
		case "tEXt", "zTXt", "iTXt", "tIME":
			if mode == "none" {
				continue
			}
		case "IDAT":
			if src != nil && mode != "none" {
				t := &tiffBlock{b: append([]byte(nil), src.b...), bo: src.bo}
				if !t.setOrientation(1) && t.orientation() != 1 {
					t.addTag0(0x0112, 3, 1, 1)
				}
				t.dropThumb()
				t.setPixelDims(w, h)
				if mode == "nogps" {
					t.removeGPS()
				}
				out.Write(makeChunk("eXIf", t.b))
				src = nil
			}
		}
		out.Write(b[c.start:c.end])
		if c.typ == "IHDR" && dpi > 0 {
			ppm := uint32(math.Round(float64(dpi) / 0.0254))
			d := make([]byte, 9)
			binary.BigEndian.PutUint32(d, ppm)
			binary.BigEndian.PutUint32(d[4:], ppm)
			d[8] = 1
			out.Write(makeChunk("pHYs", d))
		}
	}
	return out.Bytes()
}

func pngStrip(b []byte, mode string) ([]byte, error) {
	cs, err := pngChunks(b)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Write(pngSig)
	for _, c := range cs {
		switch c.typ {
		case "eXIf":
			if mode == "nogps" {
				if t := newTiff(append([]byte(nil), c.data...)); t != nil {
					t.removeGPS()
					out.Write(makeChunk("eXIf", t.b))
				}
			}
			continue
		case "tEXt", "zTXt", "iTXt", "tIME":
			if mode == "none" || bytes.Contains(c.data, []byte("XML:com.adobe.xmp")) {
				continue
			}
		}
		out.Write(b[c.start:c.end])
	}
	return out.Bytes(), nil
}

// ---------- WebP ----------

type wchunk struct {
	id         string
	start, end int
	data       []byte
}

func webpChunks(b []byte) ([]wchunk, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil, fmt.Errorf("WebP가 아닙니다")
	}
	var cs []wchunk
	p := 12
	for p+8 <= len(b) {
		l := int(binary.LittleEndian.Uint32(b[p+4:]))
		e := p + 8 + l
		if e > len(b) {
			return nil, fmt.Errorf("WebP 구조 오류")
		}
		cs = append(cs, wchunk{id: string(b[p : p+4]), start: p, end: e + (l & 1), data: b[p+8 : e]})
		p = e + (l & 1)
	}
	return cs, nil
}

func webpExif(b []byte) *tiffBlock {
	cs, err := webpChunks(b)
	if err != nil {
		return nil
	}
	for _, c := range cs {
		if c.id == "EXIF" {
			d := c.data
			if bytes.HasPrefix(d, []byte("Exif\x00\x00")) {
				d = d[6:]
			}
			return newTiff(append([]byte(nil), d...))
		}
	}
	return nil
}

func webpStrip(b []byte, mode string) ([]byte, error) {
	cs, err := webpChunks(b)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	for _, c := range cs {
		switch c.id {
		case "EXIF":
			if mode == "nogps" {
				d := c.data
				pre := []byte{}
				if bytes.HasPrefix(d, []byte("Exif\x00\x00")) {
					pre, d = d[:6], d[6:]
				}
				if t := newTiff(append([]byte(nil), d...)); t != nil {
					t.removeGPS()
					nd := append(append([]byte(nil), pre...), t.b...)
					h := make([]byte, 8)
					copy(h, "EXIF")
					binary.LittleEndian.PutUint32(h[4:], uint32(len(nd)))
					body.Write(h)
					body.Write(nd)
					if len(nd)%2 == 1 {
						body.WriteByte(0)
					}
				}
			}
			continue
		case "XMP ":
			continue
		case "VP8X":
			x := append([]byte(nil), b[c.start:c.end]...)
			x[8] &^= 0x04 // XMP 표시 끄기
			if mode == "none" {
				x[8] &^= 0x08 // EXIF 표시 끄기
			}
			body.Write(x)
			continue
		}
		body.Write(b[c.start:c.end])
	}
	out := make([]byte, 12, 12+body.Len())
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(4+body.Len()))
	copy(out[8:], "WEBP")
	return append(out, body.Bytes()...), nil
}

// ---------- 파일에서 정보 덩어리 찾기 ----------

func readHead(p string, n int64) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, n))
	return b
}

// 형식에 맞게 EXIF를 찾음 (JPEG·PNG·WebP·TIFF·RAW, 그 밖에는 앞부분에서 TIFF 머리글을 찾아봄)
func fileExif(p string) *tiffBlock {
	ext := strings.ToLower(filepath.Ext(p))
	switch {
	case ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif":
		b := readHead(p, 256<<10)
		if t := jpegExif(b); t != nil {
			return t
		}
		// APP1이 아주 큰 경우 전체를 읽어 봄
		if b, err := os.ReadFile(p); err == nil {
			return jpegExif(b)
		}
		return nil
	case ext == ".png":
		b, _ := os.ReadFile(p)
		return pngExif(b)
	case ext == ".webp":
		return webpExif(readHead(p, 4<<20))
	case ext == ".tif" || ext == ".tiff" || (rawExt[ext] && ext != ".cr3" && ext != ".raf" && ext != ".x3f"):
		b := readHead(p, 4<<20)
		if t := newTiff(b); t != nil {
			return t
		}
		return scanTiff(b)
	default:
		return scanTiff(readHead(p, 2<<20))
	}
}

// 앞부분에서 "Exif\0\0" 뒤의 TIFF 머리글을 찾음 (HEIC·CR3·RAF 등)
func scanTiff(b []byte) *tiffBlock {
	for _, pat := range [][]byte{[]byte("Exif\x00\x00II*\x00"), []byte("Exif\x00\x00MM\x00*"), []byte("II*\x00\x08\x00\x00\x00"), []byte("MM\x00*\x00\x00\x00\x08")} {
		if i := bytes.Index(b, pat); i >= 0 {
			if bytes.HasPrefix(pat, []byte("Exif")) {
				i += 6
			}
			if t := newTiff(append([]byte(nil), b[i:]...)); t != nil && t.ifd0() > 0 && t.ifd0() < len(t.b) {
				return t
			}
		}
	}
	return nil
}

func fileOrientation(p string) int {
	if t := fileExif(p); t != nil {
		return t.orientation()
	}
	return 1
}
