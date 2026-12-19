package main

// 유튜브 Opus 소리(WebM)를 아이폰이 여는 CAF로 옮겨 담기
// - 아이폰의 기본 오디오(AVAudioFile)는 Opus 소리는 풀지만 WebM 포장은 못 염 → Opus 묶음(패킷)을 그대로 꺼내 CAF에 넣음
// - 다시 압축하지 않음 (음질 그대로, 시간 거의 안 듦)

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// EBML 길이 수(vint): 첫 바이트의 앞쪽 0 개수로 길이. keep=true 면 표시 비트를 남김(요소 ID)
func ebmlVint(b []byte, keep bool) (v uint64, n int, unknown bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	l := 1
	for m := byte(0x80); l <= 8 && b[0]&m == 0; m >>= 1 {
		l++
	}
	if l > 8 || len(b) < l {
		return 0, 0, false
	}
	first := b[0]
	if !keep {
		first &= byte(0xFF >> l)
	}
	v = uint64(first)
	allOnes := first == byte(0xFF>>l)
	for i := 1; i < l; i++ {
		v = v<<8 | uint64(b[i])
		if b[i] != 0xFF {
			allOnes = false
		}
	}
	return v, l, !keep && allOnes
}

// Opus 묶음 하나의 길이(48kHz 기준 샘플 수): 첫 바이트(TOC)로 계산
func opusPacketFrames(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	cfg := int(p[0] >> 3)
	var d int // 1/10 ms 단위
	switch {
	case cfg < 12:
		d = []int{100, 200, 400, 600}[cfg%4]
	case cfg < 16:
		d = []int{100, 200}[cfg%2]
	default:
		d = []int{25, 50, 100, 200}[cfg%4]
	}
	cnt := 1
	switch p[0] & 3 {
	case 1, 2:
		cnt = 2
	case 3:
		if len(p) < 2 {
			return 0
		}
		cnt = int(p[1] & 0x3F)
	}
	return cnt * d * 48 / 10
}

// 한 Block 안의 묶음들 (lacing 포함)
func mkvBlockFrames(b []byte) (track uint64, frames [][]byte, err error) {
	tn, n, _ := ebmlVint(b, false)
	if n == 0 || len(b) < n+3 {
		return 0, nil, errors.New("block 짧음")
	}
	flags := b[n+2]
	d := b[n+3:]
	lacing := (flags >> 1) & 3
	if lacing == 0 {
		return tn, [][]byte{d}, nil
	}
	if len(d) < 1 {
		return 0, nil, errors.New("lacing 짧음")
	}
	cnt := int(d[0]) + 1
	d = d[1:]
	sizes := make([]int, cnt)
	switch lacing {
	case 1: // Xiph
		for i := 0; i < cnt-1; i++ {
			s := 0
			for {
				if len(d) == 0 {
					return 0, nil, errors.New("xiph lacing 짧음")
				}
				c := d[0]
				d = d[1:]
				s += int(c)
				if c != 255 {
					break
				}
			}
			sizes[i] = s
		}
	case 3: // EBML
		v, l, _ := ebmlVint(d, false)
		if l == 0 {
			return 0, nil, errors.New("ebml lacing")
		}
		d = d[l:]
		sizes[0] = int(v)
		for i := 1; i < cnt-1; i++ {
			u, l, _ := ebmlVint(d, false)
			if l == 0 {
				return 0, nil, errors.New("ebml lacing")
			}
			d = d[l:]
			diff := int64(u) - (int64(1)<<(7*l-1) - 1)
			sizes[i] = sizes[i-1] + int(diff)
		}
	case 2: // 같은 크기
		if len(d)%cnt != 0 {
			return 0, nil, errors.New("fixed lacing 크기")
		}
		for i := range sizes {
			sizes[i] = len(d) / cnt
		}
	}
	if lacing != 2 {
		used := 0
		for i := 0; i < cnt-1; i++ {
			used += sizes[i]
		}
		sizes[cnt-1] = len(d) - used
	}
	for _, s := range sizes {
		if s < 0 || s > len(d) {
			return 0, nil, errors.New("lacing 크기 이상")
		}
		frames = append(frames, d[:s])
		d = d[s:]
	}
	return tn, frames, nil
}

// WebM(Opus) → CAF(Opus). 실패하면 오류 (부르는 쪽이 AAC로 다시 받음)
func webmOpusToCAF(w []byte) ([]byte, error) {
	packets, ch, _, err := webmOpusPackets(w)
	if err != nil {
		return nil, err
	}
	return writeOpusCAF(packets, ch)
}

// WebM(Opus) → Opus 묶음들·채널 수·앞부분 건너뛰기(OpusHead) — 다시 압축 없이 옮겨 담을 때 씀
func webmOpusPackets(w []byte) (packets [][]byte, chOut int, preSkipOut int, err error) {
	if len(w) < 4 || !bytes.Equal(w[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return nil, 0, 0, errors.New("WebM 아님")
	}
	const (
		idSegment, idTracks, idTrackEntry, idAudio = 0x18538067, 0x1654AE6B, 0xAE, 0xE1
		idCluster, idBlockGroup                    = 0x1F43B675, 0xA0
		idTrackNumber, idCodecID, idCodecPrivate   = 0xD7, 0x86, 0x63A2
		idChannels, idSimpleBlock, idBlock         = 0x9F, 0xA3, 0xA1
	)
	type trk struct {
		num   uint64
		codec string
		priv  []byte
		ch    int
	}
	var tracks []*trk
	var cur *trk
	var pending [][]byte // 트랙 정보보다 먼저 나온 묶음 (보통 없음)
	var pendTrack []uint64
	opusTrack := uint64(0)
	readUint := func(d []byte) uint64 {
		var v uint64
		for _, c := range d {
			v = v<<8 | uint64(c)
		}
		return v
	}
	for i := 0; i < len(w); {
		id, n, _ := ebmlVint(w[i:], true)
		if n == 0 {
			break
		}
		sz, m, unk := ebmlVint(w[i+n:], false)
		if m == 0 {
			break
		}
		ds := i + n + m
		switch id {
		case idSegment, idTracks, idAudio, idCluster, idBlockGroup: // 안으로 들어감 (크기 모름도 괜찮음)
			i = ds
			continue
		case idTrackEntry:
			cur = &trk{ch: 2}
			tracks = append(tracks, cur)
			i = ds
			continue
		}
		if unk || ds+int(sz) > len(w) || sz > math.MaxInt32 {
			if id == idSimpleBlock || id == idBlock {
				return nil, 0, 0, errors.New("묶음 크기 이상")
			}
			break // 끝부분이 잘림: 여기까지
		}
		d := w[ds : ds+int(sz)]
		switch id {
		case idTrackNumber:
			if cur != nil {
				cur.num = readUint(d)
			}
		case idCodecID:
			if cur != nil {
				cur.codec = string(d)
			}
		case idCodecPrivate:
			if cur != nil {
				cur.priv = d
			}
		case idChannels:
			if cur != nil {
				cur.ch = int(readUint(d))
			}
		case idSimpleBlock, idBlock:
			tn, fr, err := mkvBlockFrames(d)
			if err != nil {
				return nil, 0, 0, err
			}
			if opusTrack == 0 {
				for _, t := range tracks {
					if t.codec == "A_OPUS" {
						opusTrack = t.num
					}
				}
			}
			if opusTrack == 0 {
				for _, f := range fr {
					pending = append(pending, f)
					pendTrack = append(pendTrack, tn)
				}
			} else if tn == opusTrack {
				packets = append(packets, fr...)
			}
		}
		i = ds + int(sz)
	}
	var ot *trk
	for _, t := range tracks {
		if t.codec == "A_OPUS" {
			ot = t
		}
	}
	if ot == nil {
		return nil, 0, 0, errors.New("Opus 소리가 없음")
	}
	if len(pending) > 0 {
		var pre [][]byte
		for k, f := range pending {
			if pendTrack[k] == ot.num {
				pre = append(pre, f)
			}
		}
		packets = append(pre, packets...)
	}
	if len(packets) == 0 {
		return nil, 0, 0, errors.New("Opus 묶음이 없음")
	}
	ch, preSkip := ot.ch, 312
	if p := ot.priv; len(p) >= 19 && string(p[:8]) == "OpusHead" {
		ch = int(p[9])
		preSkip = int(binary.LittleEndian.Uint16(p[10:12]))
		if p[18] != 0 && ch > 2 { // 여러 채널 묶음(서라운드)은 아이폰 기본 디코더가 따로 정보가 필요해서 안 함
			return nil, 0, 0, fmt.Errorf("Opus %d채널은 지원 안 함", ch)
		}
	}
	if ch < 1 || ch > 2 {
		return nil, 0, 0, fmt.Errorf("Opus %d채널은 지원 안 함", ch)
	}
	return packets, ch, preSkip, nil // CAF 로 옮길 때는 앞부분 건너뛰기를 쓰지 않음 (아이폰에서 되는 것으로 알려진 변환기와 같게. 6.5ms 정도라 들리지 않음)
}

const cafMark = "MineMusic caf 2" // 이 모양으로 만든 CAF (예전 모양은 고쳐 씀)

// Opus 묶음들 → CAF. 아이폰에서 재생되는 것으로 알려진 Opus CAF와 같은 모양:
// desc(opus 48k, 묶음 길이) · chan · info · data · pakt(묶음 크기, 앞부분 건너뛰기 0)
func writeOpusCAF(packets [][]byte, ch int) ([]byte, error) {
	if len(packets) == 0 || ch < 1 || ch > 2 {
		return nil, errors.New("Opus 묶음 없음")
	}
	fpp := opusPacketFrames(packets[0]) // 묶음마다 길이가 같으면 desc에 적고, 다르면 패킷 표에 길이까지 적음
	var total int64
	for _, p := range packets {
		f := opusPacketFrames(p)
		if f == 0 {
			return nil, errors.New("Opus 묶음 이상")
		}
		if f != fpp {
			fpp = 0
		}
		total += int64(f)
	}
	be := binary.BigEndian
	var o bytes.Buffer
	o.WriteString("caff")
	binary.Write(&o, be, uint16(1))
	binary.Write(&o, be, uint16(0))
	chunk := func(t string, body []byte) {
		o.WriteString(t)
		binary.Write(&o, be, int64(len(body)))
		o.Write(body)
	}
	var desc bytes.Buffer
	binary.Write(&desc, be, float64(48000))
	desc.WriteString("opus")
	binary.Write(&desc, be, uint32(0))   // flags
	binary.Write(&desc, be, uint32(0))   // bytes per packet (가변)
	binary.Write(&desc, be, uint32(fpp)) // frames per packet (0 = 가변)
	binary.Write(&desc, be, uint32(ch))
	binary.Write(&desc, be, uint32(0))
	chunk("desc", desc.Bytes())
	var chn bytes.Buffer
	tag := uint32(100<<16 | 1) // 모노
	if ch == 2 {
		tag = 101<<16 | 2 // 스테레오
	}
	binary.Write(&chn, be, tag)
	binary.Write(&chn, be, uint32(0))
	binary.Write(&chn, be, uint32(0))
	chunk("chan", chn.Bytes())
	var info bytes.Buffer
	binary.Write(&info, be, uint32(1))
	info.WriteString("encoder\x00" + cafMark + "\x00")
	chunk("info", info.Bytes())
	dataLen := 4
	for _, p := range packets {
		dataLen += len(p)
	}
	o.WriteString("data")
	binary.Write(&o, be, int64(dataLen))
	binary.Write(&o, be, uint32(0)) // edit count
	for _, p := range packets {
		o.Write(p)
	}
	var pk bytes.Buffer
	binary.Write(&pk, be, int64(len(packets)))
	binary.Write(&pk, be, total) // 실제 소리 길이
	binary.Write(&pk, be, int32(0))
	binary.Write(&pk, be, int32(0))
	vlq := func(v uint64) {
		var tmp [10]byte
		k := len(tmp) - 1
		tmp[k] = byte(v & 0x7F)
		for v >>= 7; v > 0; v >>= 7 {
			k--
			tmp[k] = byte(v&0x7F) | 0x80
		}
		pk.Write(tmp[k:])
	}
	for _, p := range packets {
		vlq(uint64(len(p)))
		if fpp == 0 {
			vlq(uint64(opusPacketFrames(p)))
		}
	}
	chunk("pakt", pk.Bytes())
	return o.Bytes(), nil
}

// 예전 모양으로 만든 Opus CAF → 묶음들 (고쳐 쓰기용). 이미 새 모양이면 ok=false
func readOldOpusCAF(b []byte) (packets [][]byte, ch int, ok bool) {
	if len(b) < 8 || string(b[:4]) != "caff" || bytes.Contains(b[:min(len(b), 256)], []byte(cafMark)) {
		return nil, 0, false
	}
	return readOpusCAF(b)
}

// Opus CAF(예전·새 모양 모두) → 묶음들
func readOpusCAF(b []byte) (packets [][]byte, ch int, ok bool) {
	if len(b) < 8 || string(b[:4]) != "caff" {
		return nil, 0, false
	}
	be := binary.BigEndian
	var sizes []int
	var data []byte
	var fpp uint32
	for i := 8; i+12 <= len(b); {
		t := string(b[i : i+4])
		n := int64(be.Uint64(b[i+4 : i+12]))
		i += 12
		if n < 0 || int64(i)+n > int64(len(b)) {
			return nil, 0, false
		}
		d := b[i : i+int(n)]
		switch t {
		case "desc":
			if len(d) < 32 || string(d[8:12]) != "opus" {
				return nil, 0, false
			}
			fpp, ch = be.Uint32(d[20:24]), int(be.Uint32(d[24:28]))
		case "pakt":
			if len(d) < 24 {
				return nil, 0, false
			}
			np := int(be.Uint64(d[0:8]))
			q := d[24:]
			rd := func() (uint64, bool) {
				var v uint64
				for k := 0; k < len(q) && k < 10; k++ {
					v = v<<7 | uint64(q[k]&0x7F)
					if q[k]&0x80 == 0 {
						q = q[k+1:]
						return v, true
					}
				}
				return 0, false
			}
			for k := 0; k < np; k++ {
				v, good := rd()
				if !good {
					return nil, 0, false
				}
				sizes = append(sizes, int(v))
				if fpp == 0 {
					if _, good = rd(); !good {
						return nil, 0, false
					}
				}
			}
		case "data":
			if len(d) < 4 {
				return nil, 0, false
			}
			data = d[4:]
		}
		i += int(n)
	}
	if ch == 0 || len(sizes) == 0 {
		return nil, 0, false
	}
	for _, sz := range sizes {
		if sz > len(data) {
			return nil, 0, false
		}
		packets = append(packets, data[:sz])
		data = data[sz:]
	}
	return packets, ch, true
}

// 아이폰: 예전 모양으로 옮겨 담은 Opus CAF를 새 모양으로 고쳐 씀 (엔진 시작할 때 한 번)
func fixOldCAFs() {
	dirs := []string{keepDir()}
	if cd := cacheDir(); !sameDir(cd, dirs[0]) {
		dirs = append(dirs, cd)
	}
	n := 0
	for _, d := range dirs {
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".caf") {
				continue
			}
			p := filepath.Join(d, e.Name())
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			pk, ch, ok := readOldOpusCAF(b)
			if !ok {
				continue
			}
			nb, err := writeOpusCAF(pk, ch)
			if err != nil || os.WriteFile(p+".part", nb, 0644) != nil || os.Rename(p+".part", p) != nil {
				logf("CAF 고쳐 쓰기 실패 %s: %v", e.Name(), err)
				continue
			}
			n++
		}
	}
	if n > 0 {
		logf("예전 모양 Opus CAF %d곡을 고쳐 썼어요", n)
	}
}
