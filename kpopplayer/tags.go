package main

// PC 음원 파일의 정보(제목·가수·앨범·길이·앨범 사진) 읽기
// MP3(ID3v2/ID3v1), M4A/MP4, FLAC, OGG(Vorbis/Opus), WAV

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type audioTags struct {
	Title, Artist, Album string
	Track                int
	Dur                  float64
	Art                  bool
	NeedTx               bool // 브라우저가 못 여는 코덱 (ALAC 등) → 변환해서 재생
}

func readAt(f *os.File, off int64, n int) []byte {
	b := make([]byte, n)
	k, _ := f.ReadAt(b, off)
	return b[:k]
}

func readAudioTags(p string) audioTags {
	var t audioTags
	f, err := os.Open(p)
	if err != nil {
		return t
	}
	defer f.Close()
	st, _ := f.Stat()
	size := st.Size()
	head := readAt(f, 0, 64)
	switch {
	case bytes.HasPrefix(head, []byte("ID3")) || strings.EqualFold(filepath.Ext(p), ".mp3"):
		readMP3(f, size, &t)
	case len(head) > 8 && string(head[4:8]) == "ftyp":
		readMP4(f, size, &t)
	case bytes.HasPrefix(head, []byte("fLaC")):
		readFLAC(f, &t)
	case bytes.HasPrefix(head, []byte("OggS")):
		readOGG(f, size, &t)
	case bytes.HasPrefix(head, []byte("RIFF")) && len(head) > 12 && string(head[8:12]) == "WAVE":
		readWAV(f, &t)
	case bytes.HasPrefix(head, asfHeader):
		readASF(f, &t)
	}
	t.Title, t.Artist, t.Album = cleanTag(t.Title), cleanTag(t.Artist), cleanTag(t.Album)
	return t
}

func cleanTag(s string) string {
	s = strings.TrimRight(s, "\x00 ")
	return strings.TrimSpace(strings.ToValidUTF8(s, ""))
}

// ---------- 글자 풀기 ----------

// ID3 글자 인코딩 0(ISO-8859-1)으로 적혀 있어도 한국 MP3는 대부분 CP949(EUC-KR)
func decodeLegacy(b []byte) string {
	b = bytes.TrimRight(b, "\x00")
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	if s, ok := decodeCP949(b); ok {
		return s
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func decodeUTF16(b []byte, be bool) string {
	if len(b) >= 2 {
		if b[0] == 0xFF && b[1] == 0xFE {
			be, b = false, b[2:]
		} else if b[0] == 0xFE && b[1] == 0xFF {
			be, b = true, b[2:]
		}
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		var v uint16
		if be {
			v = uint16(b[i])<<8 | uint16(b[i+1])
		} else {
			v = uint16(b[i+1])<<8 | uint16(b[i])
		}
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func id3Text(b []byte) string {
	if len(b) < 1 {
		return ""
	}
	switch b[0] {
	case 1:
		return decodeUTF16(b[1:], false)
	case 2:
		return decodeUTF16(b[1:], true)
	case 3:
		s := string(bytes.TrimRight(b[1:], "\x00"))
		if i := strings.IndexByte(s, 0); i >= 0 {
			s = s[:i]
		}
		return s
	default:
		x := b[1:]
		if i := bytes.IndexByte(x, 0); i >= 0 {
			x = x[:i]
		}
		return decodeLegacy(x)
	}
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

// ---------- MP3 ----------

// ID3v2 프레임들을 돌며 fn 호출. 끝(오디오 시작 위치)을 돌려줌
func id3Frames(f *os.File, fn func(id string, data []byte)) int64 {
	h := readAt(f, 0, 10)
	if len(h) < 10 || string(h[:3]) != "ID3" {
		return 0
	}
	ver := h[3]
	size := syncsafe(h[6:10])
	end := int64(10 + size)
	if h[5]&0x10 != 0 {
		end += 10
	}
	if size > 64<<20 {
		return end
	}
	body := readAt(f, 10, size)
	p := 0
	if h[5]&0x40 != 0 && len(body) > 4 { // 확장 헤더
		if ver == 4 {
			p = syncsafe(body[:4])
		} else {
			p = int(binary.BigEndian.Uint32(body[:4])) + 4
		}
	}
	for p+10 <= len(body) {
		if ver == 2 {
			if p+6 > len(body) || body[p] == 0 {
				break
			}
			id := string(body[p : p+3])
			n := int(body[p+3])<<16 | int(body[p+4])<<8 | int(body[p+5])
			if p+6+n > len(body) {
				break
			}
			fn(map[string]string{"TT2": "TIT2", "TP1": "TPE1", "TAL": "TALB", "TRK": "TRCK", "PIC": "APIC"}[id], body[p+6:p+6+n])
			p += 6 + n
			continue
		}
		if body[p] == 0 {
			break
		}
		id := string(body[p : p+4])
		var n int
		if ver == 4 {
			n = syncsafe(body[p+4 : p+8])
		} else {
			n = int(binary.BigEndian.Uint32(body[p+4 : p+8]))
		}
		if n <= 0 || p+10+n > len(body) {
			break
		}
		fn(id, body[p+10:p+10+n])
		p += 10 + n
	}
	return end
}

func readMP3(f *os.File, size int64, t *audioTags) {
	start := id3Frames(f, func(id string, d []byte) {
		switch id {
		case "TIT2":
			t.Title = id3Text(d)
		case "TPE1":
			t.Artist = id3Text(d)
		case "TPE2":
			if t.Artist == "" {
				t.Artist = id3Text(d)
			}
		case "TALB":
			t.Album = id3Text(d)
		case "TRCK":
			t.Track, _ = strconv.Atoi(strings.Split(id3Text(d), "/")[0])
		case "APIC":
			t.Art = true
		}
	})
	// ID3v1 (파일 끝 128바이트)
	end := size
	if v1 := readAt(f, size-128, 128); len(v1) == 128 && string(v1[:3]) == "TAG" {
		end -= 128
		if t.Title == "" {
			t.Title = decodeLegacy(v1[3:33])
		}
		if t.Artist == "" {
			t.Artist = decodeLegacy(v1[33:63])
		}
		if t.Album == "" {
			t.Album = decodeLegacy(v1[63:93])
		}
	}
	t.Dur = mp3Duration(f, start, end)
}

var mp3Rates = [2][3][16]int{ // [MPEG1, MPEG2/2.5][layer1,2,3][index] kbps
	{{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448}, {0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384}, {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}},
	{{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}, {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}, {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}},
}

func mp3Duration(f *os.File, start, end int64) float64 {
	buf := readAt(f, start, 64<<10)
	for i := 0; i+4 < len(buf); i++ {
		if buf[i] != 0xFF || buf[i+1]&0xE0 != 0xE0 {
			continue
		}
		vb := (buf[i+1] >> 3) & 3 // 3=MPEG1 2=MPEG2 0=MPEG2.5
		lb := (buf[i+1] >> 1) & 3 // 3=Layer1 2=Layer2 1=Layer3
		bi := buf[i+2] >> 4
		si := (buf[i+2] >> 2) & 3
		if vb == 1 || lb == 0 || bi == 0 || bi == 15 || si == 3 {
			continue
		}
		rates := map[byte][3]int{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
		sr := rates[vb][si]
		v := 0
		if vb != 3 {
			v = 1
		}
		layer := 3 - int(lb) // 0=L1 1=L2 2=L3
		kbps := mp3Rates[v][layer][bi]
		spf := 1152
		if layer == 0 {
			spf = 384
		} else if layer == 2 && v == 1 {
			spf = 576
		}
		mono := buf[i+3]>>6 == 3
		// Xing/Info (VBR) 헤더
		xo := 36
		if vb == 3 && mono {
			xo = 21
		} else if vb != 3 && !mono {
			xo = 21
		} else if vb != 3 && mono {
			xo = 13
		}
		if i+xo+12 < len(buf) {
			tag := string(buf[i+xo : i+xo+4])
			if tag == "Xing" || tag == "Info" {
				flags := binary.BigEndian.Uint32(buf[i+xo+4:])
				if flags&1 != 0 {
					frames := binary.BigEndian.Uint32(buf[i+xo+8:])
					return float64(frames) * float64(spf) / float64(sr)
				}
			}
		}
		if i+36+18 < len(buf) && string(buf[i+36:i+40]) == "VBRI" {
			frames := binary.BigEndian.Uint32(buf[i+36+14:])
			return float64(frames) * float64(spf) / float64(sr)
		}
		if kbps > 0 {
			return float64(end-start-int64(i)) * 8 / float64(kbps*1000)
		}
		return 0
	}
	return 0
}

// ---------- MP4 / M4A ----------

type mp4Box struct {
	typ        string
	start, end int64 // 내용 시작·끝
}

func mp4Children(f *os.File, start, end int64) []mp4Box {
	var out []mp4Box
	p := start
	for p+8 <= end && len(out) < 500 {
		h := readAt(f, p, 16)
		if len(h) < 8 {
			break
		}
		n := int64(binary.BigEndian.Uint32(h))
		typ := string(h[4:8])
		hl := int64(8)
		if n == 1 && len(h) >= 16 {
			n = int64(binary.BigEndian.Uint64(h[8:]))
			hl = 16
		} else if n == 0 {
			n = end - p
		}
		if n < hl || p+n > end {
			break
		}
		out = append(out, mp4Box{typ, p + hl, p + n})
		p += n
	}
	return out
}

func mp4Find(f *os.File, start, end int64, path ...string) (mp4Box, bool) {
	for i, name := range path {
		found := false
		for _, b := range mp4Children(f, start, end) {
			if b.typ == name {
				start, end = b.start, b.end
				if name == "meta" { // meta는 버전·플래그 4바이트 뒤에 자식
					start += 4
				}
				found = true
				if i == len(path)-1 {
					return mp4Box{name, start, end}, true
				}
				break
			}
		}
		if !found {
			return mp4Box{}, false
		}
	}
	return mp4Box{}, false
}

func readMP4(f *os.File, size int64, t *audioTags) {
	moov, ok := mp4Find(f, 0, size, "moov")
	if !ok {
		return
	}
	if mv, ok := mp4Find(f, moov.start, moov.end, "mvhd"); ok {
		h := readAt(f, mv.start, 32)
		if len(h) >= 32 {
			if h[0] == 1 {
				ts := binary.BigEndian.Uint32(h[20:])
				d := binary.BigEndian.Uint64(readAt(f, mv.start+24, 8))
				if ts > 0 {
					t.Dur = float64(d) / float64(ts)
				}
			} else {
				ts, d := binary.BigEndian.Uint32(h[12:]), binary.BigEndian.Uint32(h[16:])
				if ts > 0 {
					t.Dur = float64(d) / float64(ts)
				}
			}
		}
	}
	// 코덱: ALAC는 브라우저가 못 엶
	// (예전에는 moov 안에서 글자를 찾아 판단해 AAC 파일도 잘못 걸렸음 → 소리 트랙의 코덱 이름을 정확히 읽음)
	if mb := readAt(f, moov.start, int(min(moov.end-moov.start, 4<<20))); mp4AudioCodec(mb) == "alac" || mp4AudioCodec(mb) == "ac-3" || mp4AudioCodec(mb) == "ec-3" {
		t.NeedTx = true
	}
	ilst, ok := mp4Find(f, moov.start, moov.end, "udta", "meta", "ilst")
	if !ok {
		return
	}
	for _, it := range mp4Children(f, ilst.start, ilst.end) {
		for _, d := range mp4Children(f, it.start, it.end) {
			if d.typ != "data" || d.end-d.start < 8 {
				continue
			}
			if it.typ == "covr" {
				t.Art = true
				continue
			}
			v := readAt(f, d.start+8, int(min(d.end-d.start-8, 4096)))
			switch it.typ {
			case "\xa9nam":
				t.Title = string(v)
			case "\xa9ART":
				t.Artist = string(v)
			case "aART":
				if t.Artist == "" {
					t.Artist = string(v)
				}
			case "\xa9alb":
				t.Album = string(v)
			case "trkn":
				if len(v) >= 4 {
					t.Track = int(binary.BigEndian.Uint16(v[2:]))
				}
			}
		}
	}
}

// ---------- FLAC ----------

func vorbisComments(b []byte, t *audioTags) {
	if len(b) < 8 {
		return
	}
	vl := int(binary.LittleEndian.Uint32(b))
	p := 4 + vl
	if p+4 > len(b) {
		return
	}
	n := int(binary.LittleEndian.Uint32(b[p:]))
	p += 4
	for i := 0; i < n && p+4 <= len(b); i++ {
		l := int(binary.LittleEndian.Uint32(b[p:]))
		p += 4
		if l < 0 || p+l > len(b) {
			return
		}
		kv := string(b[p : p+l])
		p += l
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(k) {
		case "TITLE":
			t.Title = v
		case "ARTIST":
			if t.Artist == "" {
				t.Artist = v
			}
		case "ALBUMARTIST":
			if t.Artist == "" {
				t.Artist = v
			}
		case "ALBUM":
			t.Album = v
		case "TRACKNUMBER":
			t.Track, _ = strconv.Atoi(strings.Split(v, "/")[0])
		case "METADATA_BLOCK_PICTURE":
			t.Art = true
		}
	}
}

func flacBlocks(f *os.File, fn func(typ byte, off int64, n int) bool) {
	p := int64(4)
	for i := 0; i < 64; i++ {
		h := readAt(f, p, 4)
		if len(h) < 4 {
			return
		}
		typ, n := h[0]&0x7f, int(h[1])<<16|int(h[2])<<8|int(h[3])
		if !fn(typ, p+4, n) || h[0]&0x80 != 0 {
			return
		}
		p += 4 + int64(n)
	}
}

func readFLAC(f *os.File, t *audioTags) {
	flacBlocks(f, func(typ byte, off int64, n int) bool {
		switch typ {
		case 0:
			b := readAt(f, off, 18)
			if len(b) == 18 {
				sr := int(b[10])<<12 | int(b[11])<<4 | int(b[12])>>4
				total := int64(b[13]&0x0f)<<32 | int64(binary.BigEndian.Uint32(b[14:]))
				if sr > 0 {
					t.Dur = float64(total) / float64(sr)
				}
			}
		case 4:
			vorbisComments(readAt(f, off, min(n, 1<<20)), t)
		case 6:
			t.Art = true
		}
		return true
	})
}

// ---------- OGG (Vorbis·Opus) ----------

func readOGG(f *os.File, size int64, t *audioTags) {
	head := readAt(f, 0, 256<<10)
	rate := 0
	if i := bytes.Index(head, []byte("\x01vorbis")); i >= 0 && i+16 < len(head) {
		rate = int(binary.LittleEndian.Uint32(head[i+12:]))
	}
	if bytes.Contains(head, []byte("OpusHead")) {
		rate = 48000
	}
	if i := bytes.Index(head, []byte("\x03vorbis")); i >= 0 {
		vorbisComments(head[i+7:], t)
	} else if i := bytes.Index(head, []byte("OpusTags")); i >= 0 {
		vorbisComments(head[i+8:], t)
	}
	tail := readAt(f, max(0, size-65536), 65536)
	if i := bytes.LastIndex(tail, []byte("OggS")); i >= 0 && i+14 <= len(tail) && rate > 0 {
		g := int64(binary.LittleEndian.Uint64(tail[i+6:]))
		if g > 0 {
			t.Dur = float64(g) / float64(rate)
		}
	}
}

// ---------- WAV ----------

func readWAV(f *os.File, t *audioTags) {
	p := int64(12)
	byteRate := 0
	for i := 0; i < 64; i++ {
		h := readAt(f, p, 8)
		if len(h) < 8 {
			return
		}
		id, n := string(h[:4]), int64(binary.LittleEndian.Uint32(h[4:]))
		switch id {
		case "fmt ":
			b := readAt(f, p+8, 16)
			if len(b) >= 12 {
				byteRate = int(binary.LittleEndian.Uint32(b[8:]))
			}
		case "data":
			if byteRate > 0 {
				t.Dur = float64(n) / float64(byteRate)
			}
		case "LIST":
			b := readAt(f, p+8, int(min(n, 65536)))
			if bytes.HasPrefix(b, []byte("INFO")) {
				q := 4
				for q+8 <= len(b) {
					k, l := string(b[q:q+4]), int(binary.LittleEndian.Uint32(b[q+4:]))
					if q+8+l > len(b) {
						break
					}
					v := decodeLegacy(b[q+8 : q+8+l])
					switch k {
					case "INAM":
						t.Title = v
					case "IART":
						t.Artist = v
					case "IPRD":
						t.Album = v
					}
					q += 8 + l + l%2
				}
			}
		}
		p += 8 + n + n%2
	}
}

// ---------- WMA (ASF) ----------

var (
	asfHeader   = []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
	asfFileProp = []byte{0xA1, 0xDC, 0xAB, 0x8C, 0x47, 0xA9, 0xCF, 0x11, 0x8E, 0xE4, 0x00, 0xC0, 0x0C, 0x20, 0x53, 0x65}
	asfContent  = []byte{0x33, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
	asfExtCont  = []byte{0x40, 0xA4, 0xD0, 0xD2, 0x07, 0xE3, 0xD2, 0x11, 0x97, 0xF0, 0x00, 0xA0, 0xC9, 0x5E, 0xA8, 0x50}
)

func readASF(f *os.File, t *audioTags) {
	h := readAt(f, 0, 30)
	if len(h) < 30 {
		return
	}
	hsize := int(binary.LittleEndian.Uint64(h[16:]))
	if hsize > 16<<20 {
		hsize = 16 << 20
	}
	b := readAt(f, 0, hsize)
	p := 30
	u16s := func(x []byte) string { return decodeUTF16(x, false) }
	for p+24 <= len(b) {
		guid := b[p : p+16]
		n := int(binary.LittleEndian.Uint64(b[p+16:]))
		if n < 24 || p+n > len(b) {
			break
		}
		d := b[p+24 : p+n]
		switch {
		case bytes.Equal(guid, asfFileProp) && len(d) >= 64:
			play := binary.LittleEndian.Uint64(d[40:])
			pre := binary.LittleEndian.Uint64(d[56:])
			t.Dur = float64(play)/1e7 - float64(pre)/1000
		case bytes.Equal(guid, asfContent) && len(d) >= 10:
			tl, al := int(binary.LittleEndian.Uint16(d)), int(binary.LittleEndian.Uint16(d[2:]))
			if 10+tl+al <= len(d) {
				t.Title = u16s(d[10 : 10+tl])
				t.Artist = u16s(d[10+tl : 10+tl+al])
			}
		case bytes.Equal(guid, asfExtCont) && len(d) >= 2:
			cnt := int(binary.LittleEndian.Uint16(d))
			q := 2
			for i := 0; i < cnt && q+2 <= len(d); i++ {
				nl := int(binary.LittleEndian.Uint16(d[q:]))
				q += 2
				if q+nl+4 > len(d) {
					break
				}
				name := u16s(d[q : q+nl])
				q += nl
				vt, vl := binary.LittleEndian.Uint16(d[q:]), int(binary.LittleEndian.Uint16(d[q+2:]))
				q += 4
				if q+vl > len(d) {
					break
				}
				v := d[q : q+vl]
				q += vl
				switch name {
				case "WM/AlbumTitle":
					if vt == 0 {
						t.Album = u16s(v)
					}
				case "WM/AlbumArtist":
					if vt == 0 && t.Artist == "" {
						t.Artist = u16s(v)
					}
				case "WM/TrackNumber":
					if vt == 3 && len(v) >= 4 {
						t.Track = int(binary.LittleEndian.Uint32(v))
					} else if vt == 0 {
						t.Track, _ = strconv.Atoi(u16s(v))
					}
				}
			}
		}
		p += n
	}
}

// ---------- 앨범 사진 꺼내기 ----------

func readCoverArt(p string) ([]byte, string) {
	f, err := os.Open(p)
	if err != nil {
		return nil, ""
	}
	defer f.Close()
	st, _ := f.Stat()
	head := readAt(f, 0, 16)
	var img []byte
	var mime string
	switch {
	case bytes.HasPrefix(head, []byte("ID3")):
		id3Frames(f, func(id string, d []byte) {
			if id != "APIC" || img != nil || len(d) < 4 {
				return
			}
			enc := d[0]
			q := 1
			if e := bytes.IndexByte(d[q:], 0); e >= 0 {
				mime = string(d[q : q+e])
				q += e + 1
			}
			q++ // 그림 종류
			// 설명 (인코딩에 따라 끝 표시가 1 또는 2바이트)
			if enc == 1 || enc == 2 {
				for q+1 < len(d) && !(d[q] == 0 && d[q+1] == 0) {
					q += 2
				}
				q += 2
			} else {
				if e := bytes.IndexByte(d[q:], 0); e >= 0 {
					q += e + 1
				}
			}
			if q < len(d) {
				img = d[q:]
			}
		})
	case len(head) > 8 && string(head[4:8]) == "ftyp":
		if c, ok := mp4Find(f, 0, st.Size(), "moov", "udta", "meta", "ilst", "covr"); ok {
			for _, d := range mp4Children(f, c.start, c.end) {
				if d.typ == "data" && d.end-d.start > 8 {
					img = readAt(f, d.start+8, int(d.end-d.start-8))
					break
				}
			}
		}
	case bytes.HasPrefix(head, []byte("fLaC")):
		flacBlocks(f, func(typ byte, off int64, n int) bool {
			if typ != 6 {
				return true
			}
			b := readAt(f, off, n)
			q := 4
			if q+4 > len(b) {
				return false
			}
			ml := int(binary.BigEndian.Uint32(b[q:]))
			q += 4
			if q+ml > len(b) {
				return false
			}
			mime = string(b[q : q+ml])
			q += ml
			if q+4 > len(b) {
				return false
			}
			dl := int(binary.BigEndian.Uint32(b[q:]))
			q += 4 + dl + 16
			if q+4 > len(b) {
				return false
			}
			n2 := int(binary.BigEndian.Uint32(b[q:]))
			q += 4
			if q+n2 <= len(b) {
				img = b[q : q+n2]
			}
			return false
		})
	}
	if len(img) > 0 {
		if mime == "" || !strings.Contains(mime, "/") {
			mime = "image/jpeg"
			if bytes.HasPrefix(img, []byte("\x89PNG")) {
				mime = "image/png"
			}
		}
		return img, mime
	}
	// 같은 폴더의 앨범 사진 파일
	dir := filepath.Dir(p)
	for _, n := range []string{"cover.jpg", "folder.jpg", "front.jpg", "album.jpg", "cover.png", "folder.png", "Cover.jpg", "Folder.jpg"} {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && len(b) > 0 {
			if strings.HasSuffix(strings.ToLower(n), ".png") {
				return b, "image/png"
			}
			return b, "image/jpeg"
		}
	}
	return nil, ""
}

var _ = io.EOF
var _ = math.Round

// moov 내용에서 소리 트랙의 코덱 이름 (mp4a · alac · ac-3 …), 모르면 ""
func mp4AudioCodec(moov []byte) string {
	for _, x := range amBoxes(moov) {
		if x.typ != "trak" {
			continue
		}
		hdlr := amFind(x.body, "mdia", "hdlr")
		if len(hdlr) < 12 || string(hdlr[8:12]) != "soun" {
			continue
		}
		stsd := amFind(x.body, "mdia", "minf", "stbl", "stsd")
		if len(stsd) < 16 {
			continue
		}
		return string(stsd[12:16]) // 버전·플래그(4) + 개수(4) + 첫 항목 크기(4) 다음이 이름
	}
	return ""
}
