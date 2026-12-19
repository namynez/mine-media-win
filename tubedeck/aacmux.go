package main

// MineMusic(kpopplayer/aacmux.go) 에서 그대로 가져옴 — 고치면 양쪽 같이.
// 폰 TubeDeck 구간 분석: 유튜브 HLS 소리 조각(MPEG-TS·ADTS·fMP4)에서 AAC 프레임을 꺼냄 (segs_phone.go 가 조각마다 써서 m4a 로).
// 소리는 다시 압축하지 않고 AAC 프레임을 그대로 옮겨 담음.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

type aacTrack struct {
	asc       []byte   // AudioSpecificConfig
	timescale uint32   // 시간 단위 (보통 표본 주파수)
	rate      uint32   // 표본 주파수
	channels  uint16   // 채널 수
	samples   [][]byte // AAC 프레임들
	durs      []uint32 // 프레임마다 길이 (timescale 단위)
}

var adtsRates = []uint32{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

func ascRate(asc []byte) (uint32, uint16) {
	if len(asc) < 2 {
		return 44100, 2
	}
	sfi := (asc[0]&7)<<1 | asc[1]>>7
	ch := uint16(asc[1]>>3) & 0xf
	if ch == 0 {
		ch = 2
	}
	if int(sfi) < len(adtsRates) {
		return adtsRates[sfi], ch
	}
	return 44100, ch
}

// ---------- MPEG-TS → ADTS → AAC 프레임 ----------

func demuxTS(data []byte, t *aacTrack) error {
	const pkt = 188
	audioPID, pmtPID := -1, -1
	var pes []byte
	var payloads [][]byte
	flush := func() {
		if len(pes) > 0 {
			payloads = append(payloads, pes)
			pes = nil
		}
	}
	// 첫 0x47 동기 바이트 찾기
	off := 0
	for off < len(data) && off < pkt && data[off] != 0x47 {
		off++
	}
	for ; off+pkt <= len(data); off += pkt {
		p := data[off : off+pkt]
		if p[0] != 0x47 {
			// 동기가 어긋나면 다음 0x47 로
			n := bytes.IndexByte(data[off+1:], 0x47)
			if n < 0 {
				break
			}
			off += n + 1 - pkt
			continue
		}
		pusi := p[1]&0x40 != 0
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		afc := (p[3] >> 4) & 3
		i := 4
		if afc == 2 || afc == 0 {
			continue // 내용 없음
		}
		if afc == 3 {
			i += 1 + int(p[4])
		}
		if i >= pkt {
			continue
		}
		pl := p[i:]
		switch {
		case pid == 0 && pusi && pmtPID < 0: // PAT
			if len(pl) < 1 || 1+int(pl[0]) > len(pl) {
				continue
			}
			s := pl[1+int(pl[0]):]
			if len(s) >= 12 {
				secLen := int(s[1]&0xf)<<8 | int(s[2])
				end := 3 + secLen - 4
				for j := 8; j+4 <= end && j+4 <= len(s); j += 4 {
					prog := int(s[j])<<8 | int(s[j+1])
					if prog != 0 {
						pmtPID = int(s[j+2]&0x1f)<<8 | int(s[j+3])
						break
					}
				}
			}
		case pid == pmtPID && pusi && audioPID < 0: // PMT
			if len(pl) < 1 || 1+int(pl[0]) > len(pl) {
				continue
			}
			s := pl[1+int(pl[0]):]
			if len(s) < 12 {
				continue
			}
			secLen := int(s[1]&0xf)<<8 | int(s[2])
			end := 3 + secLen - 4
			progInfo := int(s[10]&0xf)<<8 | int(s[11])
			j := 12 + progInfo
			for j+5 <= end && j+5 <= len(s) {
				st := s[j]
				epid := int(s[j+1]&0x1f)<<8 | int(s[j+2])
				esl := int(s[j+3]&0xf)<<8 | int(s[j+4])
				if st == 0x0f && audioPID < 0 { // ADTS AAC
					audioPID = epid
				}
				j += 5 + esl
			}
		case pid == audioPID:
			if pusi {
				flush()
			}
			pes = append(pes, pl...)
		}
	}
	flush()
	if audioPID < 0 {
		return errors.New("TS: AAC 소리를 찾지 못함")
	}
	// PES 머리 떼고 ADTS 이어 붙이기
	var es []byte
	for _, b := range payloads {
		if len(b) < 9 || b[0] != 0 || b[1] != 0 || b[2] != 1 {
			continue
		}
		h := 9 + int(b[8])
		if h <= len(b) {
			es = append(es, b[h:]...)
		}
	}
	return parseADTS(es, t)
}

func parseADTS(es []byte, t *aacTrack) error {
	for i := 0; i+7 <= len(es); {
		if es[i] != 0xff || es[i+1]&0xf6 != 0xf0 {
			i++
			continue
		}
		prot := es[i+1]&1 == 0
		prof := (es[i+2] >> 6) & 3
		sfi := (es[i+2] >> 2) & 0xf
		ch := (es[i+2]&1)<<2 | es[i+3]>>6
		flen := int(es[i+3]&3)<<11 | int(es[i+4])<<3 | int(es[i+5])>>5
		nraw := int(es[i+6]&3) + 1
		hl := 7
		if prot {
			hl = 9
		}
		if flen < hl || i+flen > len(es) || int(sfi) >= len(adtsRates) {
			i++
			continue
		}
		if t.asc == nil {
			aot := prof + 1
			t.asc = []byte{aot<<3 | sfi>>1, (sfi&1)<<7 | ch<<3}
			t.rate = adtsRates[sfi]
			t.timescale = t.rate
			t.channels = uint16(ch)
			if t.channels == 0 {
				t.channels = 2
			}
		}
		if nraw == 1 {
			t.samples = append(t.samples, es[i+hl:i+flen])
			t.durs = append(t.durs, 1024)
		}
		i += flen
	}
	if len(t.samples) == 0 {
		return errors.New("ADTS 프레임 없음")
	}
	return nil
}

// ---------- fMP4 ----------

type amBox struct {
	typ  string
	body []byte
}

func amBoxes(b []byte) []amBox {
	var out []amBox
	for len(b) >= 8 {
		sz := uint64(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		hl := uint64(8)
		if sz == 1 {
			if len(b) < 16 {
				break
			}
			sz = binary.BigEndian.Uint64(b[8:])
			hl = 16
		} else if sz == 0 {
			sz = uint64(len(b))
		}
		if sz < hl || sz > uint64(len(b)) {
			break
		}
		out = append(out, amBox{typ, b[hl:sz]})
		b = b[sz:]
	}
	return out
}

func amFind(b []byte, path ...string) []byte {
	for _, p := range path {
		found := false
		for _, x := range amBoxes(b) {
			if x.typ == p {
				b, found = x.body, true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return b
}

type fmp4Info struct {
	trackID   uint32
	timescale uint32
	defDur    uint32
	defSize   uint32
}

// 초기 조각(moov)에서 소리 트랙과 AAC 설정 읽기
func parseInit(init []byte, t *aacTrack) (*fmp4Info, error) {
	moov := amFind(init, "moov")
	if moov == nil {
		return nil, errors.New("fMP4: moov 없음")
	}
	fi := &fmp4Info{}
	for _, x := range amBoxes(moov) {
		if x.typ != "trak" {
			continue
		}
		hdlr := amFind(x.body, "mdia", "hdlr")
		if len(hdlr) < 12 || string(hdlr[8:12]) != "soun" {
			continue
		}
		tkhd := amFind(x.body, "tkhd")
		if len(tkhd) >= 24 {
			if tkhd[0] == 1 {
				fi.trackID = binary.BigEndian.Uint32(tkhd[20:])
			} else {
				fi.trackID = binary.BigEndian.Uint32(tkhd[12:])
			}
		}
		mdhd := amFind(x.body, "mdia", "mdhd")
		if len(mdhd) >= 24 && (mdhd[0] != 1 || len(mdhd) >= 24) {
			if mdhd[0] == 1 {
				fi.timescale = binary.BigEndian.Uint32(mdhd[20:])
			} else {
				fi.timescale = binary.BigEndian.Uint32(mdhd[12:])
			}
		}
		stsd := amFind(x.body, "mdia", "minf", "stbl", "stsd")
		if len(stsd) < 8 {
			continue
		}
		for _, e := range amBoxes(stsd[8:]) {
			if e.typ != "mp4a" || len(e.body) < 28 {
				continue
			}
			t.channels = binary.BigEndian.Uint16(e.body[16:])
			esds := amFind(e.body[28:], "esds")
			if esds == nil {
				// 일부는 wave 상자 안에
				esds = amFind(e.body[28:], "wave", "esds")
			}
			if asc := esdsASC(esds); asc != nil {
				t.asc = asc
			}
		}
		if t.asc != nil {
			break
		}
	}
	if t.asc == nil {
		return nil, errors.New("fMP4: AAC 소리 트랙 없음")
	}
	rate, ch := ascRate(t.asc)
	t.rate = rate
	if t.channels == 0 {
		t.channels = ch
	}
	if fi.timescale == 0 {
		fi.timescale = rate
	}
	t.timescale = fi.timescale
	if trex := amFind(moov, "mvex"); trex != nil {
		for _, x := range amBoxes(trex) {
			if x.typ == "trex" && len(x.body) >= 24 && binary.BigEndian.Uint32(x.body[4:]) == fi.trackID {
				fi.defDur = binary.BigEndian.Uint32(x.body[12:])
				fi.defSize = binary.BigEndian.Uint32(x.body[16:])
			}
		}
	}
	return fi, nil
}

// esds → DecoderSpecificInfo(태그 5)
func esdsASC(esds []byte) []byte {
	if len(esds) < 4 {
		return nil
	}
	b := esds[4:]
	skip := func(n int) bool {
		if n < 0 || n > len(b) {
			return false
		}
		b = b[n:]
		return true
	}
	readLen := func() int {
		n := 0
		for k := 0; k < 4 && len(b) > 0; k++ {
			c := b[0]
			b = b[1:]
			n = n<<7 | int(c&0x7f)
			if c&0x80 == 0 {
				break
			}
		}
		return n
	}
	for len(b) > 2 {
		tag := b[0]
		b = b[1:]
		n := readLen()
		switch tag {
		case 3: // ES_Descriptor
			if len(b) < 3 {
				return nil
			}
			fl := b[2]
			b = b[3:]
			if fl&0x80 != 0 && !skip(2) {
				return nil
			}
			if fl&0x40 != 0 && (len(b) == 0 || !skip(1+int(b[0]))) {
				return nil
			}
			if fl&0x20 != 0 && !skip(2) {
				return nil
			}
		case 4: // DecoderConfigDescriptor
			if !skip(13) {
				return nil
			}
		case 5:
			if n > len(b) || n == 0 {
				return nil
			}
			return append([]byte(nil), b[:n]...)
		default:
			if !skip(n) {
				return nil
			}
		}
	}
	return nil
}

// 미디어 조각(moof+mdat) 하나에서 소리 표본 꺼내기
func parseFragment(seg []byte, fi *fmp4Info, t *aacTrack) {
	pos := 0
	for _, x := range amBoxes(seg) {
		hdr := 8
		start := pos
		pos += hdr + len(x.body)
		// 크기 64비트 상자는 드묾 (조각에서는 쓰지 않음)
		if x.typ != "moof" {
			continue
		}
		moofStart := start
		for _, tf := range amBoxes(x.body) {
			if tf.typ != "traf" {
				continue
			}
			var tid, defDur, defSize uint32 = 0, fi.defDur, fi.defSize
			baseOff := moofStart
			var trs [][]byte
			for _, y := range amBoxes(tf.body) {
				switch y.typ {
				case "tfhd":
					b := y.body
					if len(b) < 8 {
						continue
					}
					fl := uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
					tid = binary.BigEndian.Uint32(b[4:])
					o := 8
					if fl&1 != 0 {
						if o+8 <= len(b) { // 파일 처음부터 센 위치 (파일 하나를 통째로 받은 경우)
							if bo := int64(binary.BigEndian.Uint64(b[o:])); bo >= 0 && bo < int64(len(seg)) {
								baseOff = int(bo)
							}
						}
						o += 8
					}
					if fl&2 != 0 {
						o += 4
					}
					if fl&8 != 0 && o+4 <= len(b) {
						defDur = binary.BigEndian.Uint32(b[o:])
						o += 4
					}
					if fl&0x10 != 0 && o+4 <= len(b) {
						defSize = binary.BigEndian.Uint32(b[o:])
					}
				case "trun":
					trs = append(trs, y.body)
				}
			}
			if fi.trackID != 0 && tid != fi.trackID {
				continue
			}
			for _, b := range trs {
				if len(b) < 8 {
					continue
				}
				fl := uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
				n := int(binary.BigEndian.Uint32(b[4:]))
				o := 8
				dataOff := 0
				if fl&1 != 0 {
					dataOff = int(int32(binary.BigEndian.Uint32(b[o:])))
					o += 4
				}
				if fl&4 != 0 {
					o += 4
				}
				p := baseOff + dataOff
				for k := 0; k < n; k++ {
					d, s := defDur, defSize
					if fl&0x100 != 0 {
						if o+4 > len(b) {
							return
						}
						d = binary.BigEndian.Uint32(b[o:])
						o += 4
					}
					if fl&0x200 != 0 {
						if o+4 > len(b) {
							return
						}
						s = binary.BigEndian.Uint32(b[o:])
						o += 4
					}
					if fl&0x400 != 0 {
						o += 4
					}
					if fl&0x800 != 0 {
						o += 4
					}
					if s == 0 || p+int(s) > len(seg) || p < 0 {
						return
					}
					if d == 0 {
						d = 1024 * t.timescale / max(t.rate, 1)
					}
					t.samples = append(t.samples, seg[p:p+int(s)])
					t.durs = append(t.durs, d)
					p += int(s)
				}
			}
		}
	}
}

// ---------- M4A 쓰기 ----------

func amb(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 8, n)
	binary.BigEndian.PutUint32(b, uint32(n))
	copy(b[4:], typ)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func amU32(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
func amU16(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }

var unityMatrix = func() []byte {
	var b []byte
	for _, v := range []uint32{0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000} {
		b = append(b, amU32(v)...)
	}
	return b
}()

func amDesc(tag byte, body []byte) []byte {
	// 길이는 4바이트 꼴 (어떤 재생기든 읽음)
	n := len(body)
	return append([]byte{tag, byte(n>>21)&0x7f | 0x80, byte(n>>14)&0x7f | 0x80, byte(n>>7)&0x7f | 0x80, byte(n) & 0x7f}, body...)
}

func writeM4A(t *aacTrack) ([]byte, error) {
	if len(t.samples) == 0 || t.asc == nil {
		return nil, errors.New("소리 없음")
	}
	var total uint64
	var dataLen int
	var maxSz uint32
	for i, s := range t.samples {
		total += uint64(t.durs[i])
		dataLen += len(s)
		if uint32(len(s)) > maxSz {
			maxSz = uint32(len(s))
		}
	}
	secs := float64(total) / float64(t.timescale)
	avg := uint32(0)
	if secs > 0 {
		avg = uint32(float64(dataLen) * 8 / secs)
	}
	dur := uint32(total)

	// stts: 같은 길이끼리 묶기
	var stts []byte
	cnt := 0
	for i := range t.durs {
		if i > 0 && t.durs[i] != t.durs[i-1] {
			stts = append(stts, amU32(uint32(cnt))...)
			stts = append(stts, amU32(t.durs[i-1])...)
			cnt = 0
		}
		cnt++
	}
	stts = append(stts, amU32(uint32(cnt))...)
	stts = append(stts, amU32(t.durs[len(t.durs)-1])...)
	sttsBox := amb("stts", amU32(0), amU32(uint32(len(stts)/8)), stts)

	stsz := make([]byte, 0, 12+4*len(t.samples))
	stsz = append(stsz, amU32(0)...)
	stsz = append(stsz, amU32(0)...)
	stsz = append(stsz, amU32(uint32(len(t.samples)))...)
	for _, s := range t.samples {
		stsz = append(stsz, amU32(uint32(len(s)))...)
	}
	stszBox := amb("stsz", stsz)
	stscBox := amb("stsc", amU32(0), amU32(1), amU32(1), amU32(uint32(len(t.samples))), amU32(1))

	dcd := append([]byte{0x40, 0x15, byte(maxSz >> 16), byte(maxSz >> 8), byte(maxSz)}, amU32(avg)...)
	dcd = append(dcd, amU32(avg)...)
	dcd = append(dcd, amDesc(5, t.asc)...)
	es := append([]byte{0, 0, 0}, amDesc(4, dcd)...)
	es = append(es, amDesc(6, []byte{2})...)
	esds := amb("esds", amU32(0), amDesc(3, es))
	rate := t.rate
	if rate > 65535 {
		rate = 0
	}
	mp4a := amb("mp4a", make([]byte, 6), amU16(1), make([]byte, 8), amU16(t.channels), amU16(16), amU16(0), amU16(0), amU32(rate<<16), esds)
	stsd := amb("stsd", amU32(0), amU32(1), mp4a)

	build := func(chunkOff uint32) []byte {
		stco := amb("stco", amU32(0), amU32(1), amU32(chunkOff))
		stbl := amb("stbl", stsd, sttsBox, stscBox, stszBox, stco)
		dref := amb("dref", amU32(0), amU32(1), amb("url ", amU32(1)))
		minf := amb("minf", amb("smhd", amU32(0), amU32(0)), amb("dinf", dref), stbl)
		hdlr := amb("hdlr", amU32(0), amU32(0), []byte("soun"), make([]byte, 12), []byte("SoundHandler\x00"))
		mdhd := amb("mdhd", amU32(0), amU32(0), amU32(0), amU32(t.timescale), amU32(dur), amU16(0x55c4), amU16(0))
		mdia := amb("mdia", mdhd, hdlr, minf)
		tkhd := amb("tkhd", amU32(7), amU32(0), amU32(0), amU32(1), amU32(0), amU32(dur), make([]byte, 8), amU16(0), amU16(0), amU16(0x0100), amU16(0), unityMatrix, amU32(0), amU32(0))
		trak := amb("trak", tkhd, mdia)
		mvhd := amb("mvhd", amU32(0), amU32(0), amU32(0), amU32(t.timescale), amU32(dur), amU32(0x10000), amU16(0x0100), make([]byte, 10), unityMatrix, make([]byte, 24), amU32(2))
		return amb("moov", mvhd, trak)
	}
	ftyp := amb("ftyp", []byte("M4A "), amU32(0x200), []byte("isomiso2M4A mp42"))
	moov := build(0)
	off := uint32(len(ftyp) + len(moov) + 8)
	moov = build(off)
	out := make([]byte, 0, int(off)+dataLen)
	out = append(out, ftyp...)
	out = append(out, moov...)
	out = append(out, amU32(uint32(8+dataLen))...)
	out = append(out, "mdat"...)
	for _, s := range t.samples {
		out = append(out, s...)
	}
	return out, nil
}

// 조각 내용으로 형식 알아내기
func sniffKind(b []byte) string {
	switch {
	case len(b) >= 3 && string(b[:3]) == "ID3":
		return "adts" // HLS 'packed audio': ID3 머리 + ADTS
	case len(b) >= 2 && b[0] == 0xff && b[1]&0xf6 == 0xf0:
		return "adts"
	case len(b) >= 8 && (string(b[4:8]) == "ftyp" || string(b[4:8]) == "styp" || string(b[4:8]) == "moof" || string(b[4:8]) == "moov" || string(b[4:8]) == "sidx" || string(b[4:8]) == "emsg" || string(b[4:8]) == "free"):
		return "mp4"
	case len(b) >= 1 && b[0] == 0x47:
		return "ts"
	}
	return "?"
}

// ID3 머리(들)를 떼어냄
func stripID3(b []byte) []byte {
	for len(b) >= 10 && string(b[:3]) == "ID3" {
		n := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
		n += 10
		if b[5]&0x10 != 0 {
			n += 10
		}
		if n > len(b) {
			return nil
		}
		b = b[n:]
	}
	return b
}

func headHex(b []byte) string {
	if len(b) > 16 {
		b = b[:16]
	}
	return fmt.Sprintf("% x", b)
}

// 조각들 → M4A. 형식은 내용을 보고 정함 (TS / ADTS(ID3) / fMP4, 초기 조각이 따로 있든 조각마다 있든)
func hlsToM4A(parts [][]byte, isFMP4 bool) ([]byte, error) {
	t := &aacTrack{}
	kind := ""
	for _, p := range parts {
		if k := sniffKind(p); k != "?" {
			kind = k
			break
		}
	}
	if isFMP4 || kind == "mp4" {
		var fi *fmp4Info
		for _, p := range parts {
			if amFind(p, "moov") != nil { // 초기 정보 (따로 오거나, 조각마다 들어 있거나)
				f, err := parseInit(p, t)
				if err != nil {
					return nil, err
				}
				fi = f
			}
			if fi == nil {
				continue
			}
			parseFragment(p, fi, t)
		}
		if fi == nil {
			return nil, errors.New("fMP4: 초기 정보(moov) 없음 · 앞부분 " + headHex(parts[0]))
		}
	} else if kind == "adts" {
		var all []byte
		for _, p := range parts {
			all = append(all, stripID3(p)...)
		}
		if err := parseADTS(all, t); err != nil {
			return nil, err
		}
	} else {
		var all []byte
		for _, p := range parts {
			all = append(all, p...)
		}
		if err := demuxTS(all, t); err != nil {
			if len(parts) > 0 {
				err = fmt.Errorf("%v · 앞부분 %s", err, headHex(parts[0]))
			}
			return nil, err
		}
	}
	return writeM4A(t)
}
