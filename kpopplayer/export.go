package main

// ---------------- 내보내기: 다른 플레이어에서 듣게 ----------------
// 리스트(또는 고른 곡)를 사람이 읽는 이름("가수 - 제목")의 음악 파일로, 제목·가수·앨범·앨범 아트·가사를 파일 안에 넣어 저장.
// 형식
//   orig (기본, 다시 압축 없음): Opus → .opus (Ogg Opus 로 옮겨 담음) · AAC → .m4a
//        아이폰은 Opus 를 CAF 로 들고 있어 → 아이폰 앱이 .m4a(AAC)로 바꿈 (파일 앱·다른 앱에서 바로 열리게)
//   m4a  (PC, ffmpeg): AAC 원본은 그대로, Opus 원본은 AAC 256k 로
//   mp3  (PC, ffmpeg): 320k (오래된 기기·차량용)
// 저장 위치: PC 음악\MineMusic 내보내기\<리스트> · 안드로이드 Music/MineMusic 내보내기/<리스트> (다른 음악 앱에도 보임)
//            아이폰 파일 앱 › 나의 iPhone › MineMusic › MineMusic 내보내기 › <리스트>
// 이미 같은 이름 파일이 있으면 건너뜀 (리스트가 늘었을 때 다시 내보내면 새 곡만)
//
// POST /api/export {list, keys?, fmt} 또는 {songs, title?, fmt}  →  {id}  (songs: 차트·검색 등 어느 화면의 곡이든 직접)
// GET  /api/export?id=                 →  일감 상태 (native: 아이폰 앱이 바꿀 곡들)
// POST /api/export/cancel {id}

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ---------- 태그 ----------

type expTags struct {
	Title, Artist, Album, Lyrics string
	Cover                        []byte
	CoverMime                    string
}

func imgMime(b []byte) string {
	switch {
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8:
		return "image/jpeg"
	case len(b) > 8 && string(b[1:4]) == "PNG":
		return "image/png"
	}
	return ""
}

func lrcText(l *Lyrics) string {
	if l == nil {
		return ""
	}
	if len(l.Synced) > 0 { // 싱크 가사는 LRC 모양 그대로 (가사를 시간에 맞춰 보여 주는 플레이어가 많음)
		var b strings.Builder
		for _, x := range l.Synced {
			cs := int(x.T*100 + 0.5)
			fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", cs/6000, cs/100%60, cs%100, x.Text)
		}
		return strings.TrimSpace(b.String())
	}
	return strings.TrimSpace(l.Plain)
}

func gatherTags(s Song, dur float64) expTags {
	t := expTags{Title: s.Title, Artist: s.Artist, Album: s.Album}
	for _, u := range []string{s.Image, s.Thumb} {
		if u == "" {
			continue
		}
		if b, err := cacheImage(u); err == nil {
			if m := imgMime(b); m != "" {
				t.Cover, t.CoverMime = b, m
				break
			}
		}
	}
	ch := make(chan *Lyrics, 1)
	go func() {
		l, _ := getLyrics(s, dur)
		ch <- l
	}()
	select {
	case l := <-ch:
		t.Lyrics = lrcText(l)
	case <-time.After(15 * time.Second):
	}
	return t
}

// ---------- Ogg Opus ----------

var oggCRC = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for k := 0; k < 8; k++ {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04C11DB7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

type oggWriter struct {
	out      bytes.Buffer
	serial   uint32
	seq      uint32
	segs     []byte
	data     []byte
	gran     int64 // 이 쪽에서 끝난 마지막 묶음의 위치 (-1: 끝난 묶음 없음)
	cont     bool  // 이 쪽이 앞 쪽 묶음의 이어짐으로 시작
	first    bool
	pendCont bool // 다음 쪽이 이어짐으로 시작
}

func (o *oggWriter) flush(eos bool) {
	if len(o.segs) == 0 && !eos {
		return
	}
	var h bytes.Buffer
	h.WriteString("OggS")
	h.WriteByte(0)
	flags := byte(0)
	if o.cont {
		flags |= 1
	}
	if o.first {
		flags |= 2
		o.first = false
	}
	if eos {
		flags |= 4
	}
	h.WriteByte(flags)
	binary.Write(&h, binary.LittleEndian, o.gran)
	binary.Write(&h, binary.LittleEndian, o.serial)
	binary.Write(&h, binary.LittleEndian, o.seq)
	h.Write([]byte{0, 0, 0, 0})
	h.WriteByte(byte(len(o.segs)))
	h.Write(o.segs)
	pg := append(h.Bytes(), o.data...)
	var crc uint32
	for _, c := range pg {
		crc = crc<<8 ^ oggCRC[byte(crc>>24)^c]
	}
	binary.LittleEndian.PutUint32(pg[22:26], crc)
	o.out.Write(pg)
	o.seq++
	o.segs, o.data, o.gran = o.segs[:0], o.data[:0], -1
	o.cont = o.pendCont
}

// 묶음 하나 (gran: 이 묶음이 끝나는 위치). 쪽이 가득 차면 넘김
func (o *oggWriter) packet(p []byte, gran int64) {
	n := len(p)
	for {
		if len(o.segs) == 255 {
			o.pendCont = true
			o.flush(false)
		}
		k := min(n, 255)
		o.segs = append(o.segs, byte(k))
		o.data = append(o.data, p[:k]...)
		p, n = p[k:], n-k
		if k < 255 {
			break
		}
		if n == 0 { // 255 의 배수면 0 으로 끝을 알림
			if len(o.segs) == 255 {
				o.pendCont = true
				o.flush(false)
			}
			o.segs = append(o.segs, 0)
			break
		}
	}
	o.gran = gran
	o.pendCont = false
}

func writeOggOpus(packets [][]byte, ch, preSkip int, t expTags) []byte {
	o := &oggWriter{serial: uint32(time.Now().UnixNano()), first: true, gran: -1}
	head := []byte("OpusHead")
	head = append(head, 1, byte(ch))
	head = binary.LittleEndian.AppendUint16(head, uint16(preSkip))
	head = binary.LittleEndian.AppendUint32(head, 48000)
	head = append(head, 0, 0, 0) // 출력 음량 0, 채널 배치 0 (모노·스테레오)
	o.packet(head, 0)
	o.flush(false)
	var tags bytes.Buffer
	tags.WriteString("OpusTags")
	vendor := "MineMusic"
	binary.Write(&tags, binary.LittleEndian, uint32(len(vendor)))
	tags.WriteString(vendor)
	var cs []string
	add := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			cs = append(cs, k+"="+v)
		}
	}
	add("TITLE", t.Title)
	add("ARTIST", t.Artist)
	add("ALBUM", t.Album)
	add("LYRICS", t.Lyrics)
	if len(t.Cover) > 0 { // FLAC 그림 묶음 (앞표지)
		var pb bytes.Buffer
		be := func(v uint32) { binary.Write(&pb, binary.BigEndian, v) }
		be(3)
		be(uint32(len(t.CoverMime)))
		pb.WriteString(t.CoverMime)
		be(0)
		be(0)
		be(0)
		be(0)
		be(0)
		be(uint32(len(t.Cover)))
		pb.Write(t.Cover)
		cs = append(cs, "METADATA_BLOCK_PICTURE="+base64.StdEncoding.EncodeToString(pb.Bytes()))
	}
	binary.Write(&tags, binary.LittleEndian, uint32(len(cs)))
	for _, c := range cs {
		binary.Write(&tags, binary.LittleEndian, uint32(len(c)))
		tags.WriteString(c)
	}
	o.packet(tags.Bytes(), 0)
	o.flush(false)
	pos := int64(preSkip)
	for _, p := range packets {
		pos += int64(opusPacketFrames(p))
		o.packet(p, pos)
		if len(o.data) >= 4000 {
			o.flush(false)
		}
	}
	o.flush(true)
	return o.out.Bytes()
}

// ---------- M4A 태그 ----------

func mp4Mk(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 0, n)
	b = binary.BigEndian.AppendUint32(b, uint32(n))
	b = append(b, typ...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

type mp4Span struct {
	typ        string
	start, end int // 상자 전체
	hdr        int // 머리 길이
}

func mp4Boxes(b []byte, from, to int) []mp4Span {
	var out []mp4Span
	for i := from; i+8 <= to; {
		sz := int(binary.BigEndian.Uint32(b[i:]))
		h := 8
		if sz == 1 && i+16 <= to {
			sz64 := binary.BigEndian.Uint64(b[i+8:])
			if sz64 > uint64(to-i) {
				break
			}
			sz, h = int(sz64), 16
		} else if sz == 0 {
			sz = to - i
		}
		if sz < h || i+sz > to {
			break
		}
		out = append(out, mp4Span{string(b[i+4 : i+8]), i, i + sz, h})
		i += sz
	}
	return out
}

// 덩어리 위치표(stco·co64)를 delta 만큼 옮김 (moov 가 커져 뒤의 소리가 밀려날 때)
func mp4ShiftOffsets(b []byte, from, to int, delta int64) {
	for _, x := range mp4Boxes(b, from, to) {
		switch x.typ {
		case "trak", "mdia", "minf", "stbl":
			mp4ShiftOffsets(b, x.start+x.hdr, x.end, delta)
		case "stco":
			d := b[x.start+x.hdr : x.end]
			if len(d) < 8 {
				continue
			}
			n := int(binary.BigEndian.Uint32(d[4:]))
			for k := 0; k < n && 8+4*k+4 <= len(d); k++ {
				o := d[8+4*k:]
				binary.BigEndian.PutUint32(o, uint32(int64(binary.BigEndian.Uint32(o))+delta))
			}
		case "co64":
			d := b[x.start+x.hdr : x.end]
			if len(d) < 8 {
				continue
			}
			n := int(binary.BigEndian.Uint32(d[4:]))
			for k := 0; k < n && 8+8*k+8 <= len(d); k++ {
				o := d[8+8*k:]
				binary.BigEndian.PutUint64(o, uint64(int64(binary.BigEndian.Uint64(o))+delta))
			}
		}
	}
}

// 조각 모양(moof) 파일: 절대 위치를 적은 tfhd 만 옮김 (보통은 moof 기준이라 그대로)
func mp4ShiftMoof(b []byte, from, to int, delta int64) {
	for _, x := range mp4Boxes(b, from, to) {
		switch x.typ {
		case "moof", "traf":
			mp4ShiftMoof(b, x.start+x.hdr, x.end, delta)
		case "tfhd":
			d := b[x.start+x.hdr : x.end]
			if len(d) >= 16 && d[3]&1 != 0 {
				binary.BigEndian.PutUint64(d[8:], uint64(int64(binary.BigEndian.Uint64(d[8:]))+delta))
			}
		}
	}
}

func m4aSetTags(src []byte, t expTags) ([]byte, error) {
	b := append([]byte(nil), src...)
	top := mp4Boxes(b, 0, len(b))
	mi := -1
	for i, x := range top {
		if x.typ == "moov" {
			mi = i
		}
	}
	if mi < 0 {
		return nil, errors.New("m4a 정보(moov)가 없음")
	}
	mv := top[mi]
	// 새 udta (있던 것은 뺌)
	str := func(s string) []byte { return append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, s...) }
	item := func(name string, data []byte) []byte { return mp4Mk(name, mp4Mk("data", data)) }
	var ilst [][]byte
	add := func(name, v string) {
		if v = strings.TrimSpace(v); v != "" {
			ilst = append(ilst, item(name, str(v)))
		}
	}
	add("\xa9nam", t.Title)
	add("\xa9ART", t.Artist)
	add("\xa9alb", t.Album)
	add("\xa9lyr", t.Lyrics)
	add("\xa9too", "MineMusic")
	if len(t.Cover) > 0 {
		kind := byte(13)
		if t.CoverMime == "image/png" {
			kind = 14
		}
		ilst = append(ilst, item("covr", append([]byte{0, 0, 0, kind, 0, 0, 0, 0}, t.Cover...)))
	}
	hdlr := mp4Mk("hdlr", []byte{0, 0, 0, 0, 0, 0, 0, 0}, []byte("mdirappl"), make([]byte, 9))
	meta := mp4Mk("meta", []byte{0, 0, 0, 0}, hdlr, mp4Mk("ilst", ilst...))
	var kids [][]byte
	for _, x := range mp4Boxes(b, mv.start+mv.hdr, mv.end) {
		if x.typ != "udta" {
			kids = append(kids, b[x.start:x.end])
		}
	}
	kids = append(kids, mp4Mk("udta", meta))
	nm := mp4Mk("moov", kids...)
	delta := int64(len(nm) - (mv.end - mv.start))
	// moov 뒤에 소리(mdat·moof)가 있으면 위치표를 옮김
	after := false
	for _, x := range top[mi+1:] {
		if x.typ == "mdat" || x.typ == "moof" {
			after = true
		}
	}
	if after {
		mp4ShiftOffsets(nm, 8, len(nm), delta)
		mp4ShiftMoof(b, mv.end, len(b), delta)
	}
	out := make([]byte, 0, len(b)+int(delta))
	out = append(out, b[:mv.start]...)
	out = append(out, nm...)
	out = append(out, b[mv.end:]...)
	return out, nil
}

// ---------- 일감 ----------

type expNative struct { // 아이폰 앱이 m4a 로 바꿀 곡
	Src    string `json:"src"`
	Out    string `json:"out"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	Lyrics string `json:"lyrics"`
	Cover  string `json:"cover,omitempty"` // 그림 파일 경로
}

type expJob struct {
	ID      string      `json:"id"`
	State   string      `json:"state"` // running | done | cancelled
	Title   string      `json:"title"`
	Fmt     string      `json:"fmt"`
	Dir     string      `json:"dir"`
	Total   int         `json:"total"`
	Done    int         `json:"done"`
	Made    int         `json:"made"`
	Skipped int         `json:"skipped"`
	Cur     string      `json:"cur"`
	Errs    []string    `json:"errs,omitempty"`
	Native  []expNative `json:"native,omitempty"`
	Last    string      `json:"last,omitempty"` // 마지막으로 만든 파일 (PC 폴더 열기)
	cancel  bool
}

var exps = struct {
	sync.Mutex
	m map[string]*expJob
}{m: map[string]*expJob{}}

func expBaseDir() string {
	if onAndroid {
		if runtime.GOOS == "ios" {
			return filepath.Join(phoneStorage(), "MineMusic 내보내기") // 파일 앱 › 나의 iPhone › MineMusic
		}
		return filepath.Join(phoneStorage(), "Music", "MineMusic 내보내기") // 다른 음악 앱에도 보임
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Music", "MineMusic 내보내기")
	}
	return filepath.Join(appDir, "export")
}

func expSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	return strings.TrimRight(s, ". ")
}

func expSet(j *expJob, f func()) {
	exps.Lock()
	f()
	exps.Unlock()
}

func expFail(j *expJob, s Song, err error) {
	logf("내보내기 실패 %s - %s: %v", s.Artist, s.Title, err)
	expSet(j, func() { j.Errs = append(j.Errs, s.Artist+" - "+s.Title+": "+err.Error()) })
}

func expRun(j *expJob, songs []Song) {
	defer expSet(j, func() {
		if j.State == "running" {
			j.State = "done"
		}
		j.Cur = ""
	})
	os.MkdirAll(j.Dir, 0755)
	ff := ""
	if j.Fmt == "m4a" || j.Fmt == "mp3" {
		p, err := lmEnsureFFmpeg()
		if err != nil {
			expSet(j, func() {
				j.Errs = append(j.Errs, "변환 도구(ffmpeg)를 받지 못했어요: "+err.Error())
				j.State = "done"
			})
			return
		}
		ff = p
	}
	for _, s := range songs {
		exps.Lock()
		stop := j.cancel
		j.Cur = s.Artist + " - " + s.Title
		exps.Unlock()
		if stop {
			expSet(j, func() { j.State = "cancelled" })
			return
		}
		made, skipped, err := expOne(j, s, ff)
		expSet(j, func() {
			j.Done++
			if made != "" {
				j.Made++
				j.Last = made
			}
			if skipped {
				j.Skipped++
			}
		})
		if err != nil {
			expFail(j, s, err)
		}
	}
}

// 고른 형식의 파일이 이미 있으면 건너뜀 (원본 그대로는 .opus·.m4a 어느 쪽이든)
func expExists(base, fm string) bool {
	exts := []string{"." + fm}
	if fm == "orig" {
		exts = []string{".opus", ".m4a", ".mp3", ".flac", ".ogg", ".wav", ".webm", ".aac"}
	}
	for _, e := range exts {
		if st, err := os.Stat(base + e); err == nil && st.Size() > 0 {
			return true
		}
	}
	return false
}

func expWrite(p string, b []byte) error {
	tmp := p + ".part"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// 곡 하나 → 파일 (만든 경로, 건너뜀, 오류)
func expOne(j *expJob, s Song, ff string) (string, bool, error) {
	name := expSafe(strings.TrimSpace(s.Artist + " - " + s.Title))
	if s.Artist == "" {
		name = expSafe(s.Title)
	}
	if s.Local != "" { // 이 기기의 음악 파일: 그대로 복사
		if name == "" {
			name = expSafe(strings.TrimSuffix(filepath.Base(s.Local), filepath.Ext(s.Local)))
		}
		base := filepath.Join(j.Dir, name)
		if expExists(base, "orig") {
			return "", true, nil
		}
		b, err := os.ReadFile(s.Local)
		if err != nil {
			return "", false, err
		}
		out := base + strings.ToLower(filepath.Ext(s.Local))
		return out, false, expWrite(out, b)
	}
	base := filepath.Join(j.Dir, name)
	if expExists(base, j.Fmt) {
		return "", true, nil
	}
	res, err := resolveSong(s)
	if err != nil {
		return "", false, err
	}
	aj := startAudio(res.ID)
	select {
	case <-aj.done:
	case <-time.After(5 * time.Minute):
		return "", false, errors.New("곡을 받는 데 너무 오래 걸려요")
	}
	if aj.err != nil || !fileExists(aj.path) {
		if aj.err != nil {
			return "", false, aj.err
		}
		return "", false, errors.New("곡 파일이 없어요")
	}
	src := aj.path
	if s.Vid != "" && (s.From > 0 || s.To > 0) && segOK() { // 영상의 챕터 곡: 그 구간만
		p, err := segFile(s.Vid, s.From, s.To)
		if err != nil {
			return "", false, err
		}
		src = p
	}
	ext := strings.ToLower(filepath.Ext(src))
	t := gatherTags(s, res.Duration)
	isOpus := ext == ".webm" || ext == ".opus" || ext == ".caf"
	switch {
	case j.Fmt == "mp3" || (j.Fmt == "m4a" && isOpus): // PC: ffmpeg 로 다시 압축
		out := base + "." + j.Fmt
		tmp := out + ".part." + j.Fmt
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", src}
		cover := ""
		if j.Fmt == "mp3" && len(t.Cover) > 0 { // 앨범 아트는 두 번째 입력으로
			cover = filepath.Join(os.TempDir(), fmt.Sprintf("mm-cover-%d%s", time.Now().UnixNano(), map[bool]string{true: ".png", false: ".jpg"}[t.CoverMime == "image/png"]))
			if os.WriteFile(cover, t.Cover, 0644) == nil {
				defer os.Remove(cover)
				args = append(args, "-i", cover)
			} else {
				cover = ""
			}
		}
		args = append(args, "-map", "0:a:0")
		if cover != "" {
			args = append(args, "-map", "1:v:0", "-c:v", "copy", "-disposition:v", "attached_pic", "-metadata:s:v", "title=Album cover", "-metadata:s:v", "comment=Cover (front)")
		}
		args = append(args, "-map_metadata", "-1")
		if j.Fmt == "mp3" {
			args = append(args, "-c:a", "libmp3lame", "-b:a", "320k", "-id3v2_version", "3")
			for _, kv := range [][2]string{{"title", t.Title}, {"artist", t.Artist}, {"album", t.Album}, {"lyrics", t.Lyrics}} {
				if kv[1] != "" {
					args = append(args, "-metadata", kv[0]+"="+kv[1])
				}
			}
		} else {
			args = append(args, "-vn", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart")
		}
		args = append(args, tmp)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, ff, args...)
		hideWindow(cmd)
		if o, err := cmd.CombinedOutput(); err != nil {
			os.Remove(tmp)
			return "", false, fmt.Errorf("변환 실패: %s", strings.TrimSpace(lastLine(string(o))))
		}
		if j.Fmt == "m4a" { // AAC 로 바꾼 뒤 태그는 직접 (앨범 아트·가사 포함)
			b, err := os.ReadFile(tmp)
			os.Remove(tmp)
			if err != nil {
				return "", false, err
			}
			if tb, err := m4aSetTags(b, t); err == nil {
				b = tb
			}
			return out, false, expWrite(out, b)
		}
		return out, false, os.Rename(tmp, out)
	case ext == ".caf" && runtime.GOOS == "ios": // 아이폰: 앱이 AAC m4a 로
		n := expNative{Src: src, Out: base + ".m4a", Title: t.Title, Artist: t.Artist, Album: t.Album, Lyrics: t.Lyrics}
		if len(t.Cover) > 0 {
			cp := filepath.Join(appDir, "export-cover", fmt.Sprintf("%s.img", res.ID))
			os.MkdirAll(filepath.Dir(cp), 0755)
			if os.WriteFile(cp, t.Cover, 0644) == nil {
				n.Cover = cp
			}
		}
		expSet(j, func() { j.Native = append(j.Native, n) })
		return "", false, nil
	case isOpus: // Opus → .opus (다시 압축 없음)
		b, err := os.ReadFile(src)
		if err != nil {
			return "", false, err
		}
		var pk [][]byte
		var ch, pre int
		if ext == ".caf" {
			var ok bool
			pk, ch, ok = readOpusCAF(b)
			pre = 312
			if !ok {
				return "", false, errors.New("CAF 를 읽지 못했어요")
			}
		} else {
			pk, ch, pre, err = webmOpusPackets(b)
			if err != nil {
				return "", false, err
			}
		}
		out := base + ".opus"
		return out, false, expWrite(out, writeOggOpus(pk, ch, pre, t))
	case ext == ".m4a" || ext == ".mp4": // AAC → .m4a (태그만 넣음)
		b, err := os.ReadFile(src)
		if err != nil {
			return "", false, err
		}
		tb, err := m4aSetTags(b, t)
		if err != nil {
			return "", false, err
		}
		out := base + ".m4a"
		return out, false, expWrite(out, tb)
	default: // 그 밖의 형식은 그대로 복사
		b, err := os.ReadFile(src)
		if err != nil {
			return "", false, err
		}
		out := base + ext
		return out, false, expWrite(out, b)
	}
}

func registerExport(mux *http.ServeMux) {
	mux.HandleFunc("/api/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				List  string
				Keys  []string
				Songs []Song
				Title string
				Fmt   string
			}
			if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&b) != nil {
				jsonErr(w, 400, "잘못된 요청")
				return
			}
			if b.Fmt != "m4a" && b.Fmt != "mp3" {
				b.Fmt = "orig"
			}
			if onAndroid && b.Fmt != "orig" {
				b.Fmt = "orig" // 폰에는 변환 도구가 없음 (아이폰 Opus 곡은 앱이 m4a 로)
			}
			var songs []Song
			title := strings.TrimSpace(b.Title)
			if len(b.Songs) > 0 { // 어느 화면에서든 고른 곡을 직접
				for _, s := range b.Songs {
					if strings.TrimSpace(s.Title) != "" || s.Local != "" {
						songs = append(songs, s)
					}
				}
				if title == "" {
					title = "곡"
				}
			} else {
				l := getList(b.List, false)
				if l == nil {
					jsonErr(w, 404, "리스트를 찾지 못했어요")
					return
				}
				want := map[string]bool{}
				for _, k := range b.Keys {
					want[k] = true
				}
				for _, s := range l.Songs {
					if len(want) == 0 || want[songKey(s)] {
						songs = append(songs, s)
					}
				}
				if title == "" {
					title = l.Title
				}
				if title == "" {
					title = "내 리스트"
				}
			}
			if len(songs) == 0 {
				jsonErr(w, 400, "내보낼 곡이 없어요")
				return
			}
			j := &expJob{ID: fmt.Sprintf("%x", time.Now().UnixNano()), State: "running", Title: title, Fmt: b.Fmt,
				Dir: filepath.Join(expBaseDir(), expSafe(title)), Total: len(songs)}
			exps.Lock()
			exps.m[j.ID] = j
			exps.Unlock()
			logf("내보내기 %s (%d곡, %s) → %s", title, len(songs), b.Fmt, j.Dir)
			go expRun(j, songs)
			writeJSON(w, map[string]any{"id": j.ID, "dir": j.Dir})
			return
		}
		exps.Lock()
		j := exps.m[r.URL.Query().Get("id")]
		var c expJob
		if j != nil {
			c = *j
			c.Errs = append([]string(nil), j.Errs...)
			c.Native = append([]expNative(nil), j.Native...)
		}
		exps.Unlock()
		if j == nil {
			jsonErr(w, 404, "없는 일감")
			return
		}
		writeJSON(w, c)
	})
	mux.HandleFunc("/api/export/cancel", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		exps.Lock()
		if j := exps.m[b.ID]; j != nil {
			j.cancel = true
		}
		exps.Unlock()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/export/formats", func(w http.ResponseWriter, r *http.Request) {
		fm := []string{"orig"}
		if !onAndroid {
			fm = append(fm, "m4a", "mp3")
		}
		writeJSON(w, map[string]any{"formats": fm, "dir": expBaseDir(), "ios": runtime.GOOS == "ios"})
	})
}
