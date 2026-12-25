package main

// 폰 오프라인 저장의 두 번째 길 (12-25 사용자): 빠른 길(HLS)이 막히면 안드로이드 VR 길로 받음.
// VR 길은 영상(avc1 mp4)과 소리(mp4a m4a)를 따로 된 파일로 줌 → 다시 압축하지 않고 두 파일을 그대로 받아 두고,
// 파일 안의 조각 목록(sidx)으로 HLS 목록(바이트 범위)을 만들어 붙임 → 앱의 재생기가 둘을 함께 읽음.
// 결과는 빠른 길과 같은 자리(offHlsDir: master.m3u8 + v.m3u8·a.m3u8 + v.mp4·a.mp4)라 재생·보관함은 그대로.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// mp4 맨 위 상자들에서 init(ftyp+moov) 길이와 sidx 조각 목록
type mp4Seg struct {
	off, size int64
	dur       float64
}

func mp4Index(f *os.File) (initLen int64, segs []mp4Seg, err error) {
	st, err := f.Stat()
	if err != nil {
		return 0, nil, err
	}
	total := st.Size()
	var pos int64
	hdr := make([]byte, 16)
	for pos+8 <= total {
		if _, err := f.ReadAt(hdr[:8], pos); err != nil {
			return 0, nil, err
		}
		size := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		hl := int64(8)
		if size == 1 {
			if _, err := f.ReadAt(hdr[8:16], pos+8); err != nil {
				return 0, nil, err
			}
			size = int64(binary.BigEndian.Uint64(hdr[8:16]))
			hl = 16
		} else if size == 0 {
			size = total - pos
		}
		if size < hl || pos+size > total {
			return 0, nil, errors.New("mp4 상자가 깨졌어요")
		}
		switch typ {
		case "moov":
			initLen = pos + size
		case "sidx":
			if initLen == 0 {
				initLen = pos
			}
			body := make([]byte, size-hl)
			if _, err := f.ReadAt(body, pos+hl); err != nil {
				return 0, nil, err
			}
			s, e := parseSidx(body, pos+size)
			if e != nil {
				return 0, nil, e
			}
			return initLen, s, nil
		case "moof":
			if initLen == 0 {
				initLen = pos
			}
			// sidx 가 없으면 나머지 전부를 한 조각으로 (길이는 부르는 쪽이 채움)
			return initLen, []mp4Seg{{off: pos, size: total - pos}}, nil
		}
		pos += size
	}
	if initLen == 0 {
		return 0, nil, errors.New("mp4 에 moov 가 없어요")
	}
	return initLen, nil, errors.New("mp4 에 조각이 없어요")
}

// sidx 상자 몸통 → 조각 (anchor: sidx 끝 위치)
func parseSidx(b []byte, anchor int64) ([]mp4Seg, error) {
	if len(b) < 12 {
		return nil, errors.New("sidx 가 짧아요")
	}
	ver := b[0]
	p := 4 + 4 // version/flags + reference_ID
	ts := float64(binary.BigEndian.Uint32(b[p:]))
	p += 4
	var first int64
	if ver == 0 {
		if len(b) < p+8 {
			return nil, errors.New("sidx 가 짧아요")
		}
		first = int64(binary.BigEndian.Uint32(b[p+4:]))
		p += 8
	} else {
		if len(b) < p+16 {
			return nil, errors.New("sidx 가 짧아요")
		}
		first = int64(binary.BigEndian.Uint64(b[p+8:]))
		p += 16
	}
	if len(b) < p+4 || ts <= 0 {
		return nil, errors.New("sidx 가 짧아요")
	}
	n := int(binary.BigEndian.Uint16(b[p+2:]))
	p += 4
	off := anchor + first
	segs := make([]mp4Seg, 0, n)
	for i := 0; i < n; i++ {
		if len(b) < p+12 {
			return nil, errors.New("sidx 가 짧아요")
		}
		ref := binary.BigEndian.Uint32(b[p:])
		if ref&0x80000000 != 0 {
			return nil, errors.New("겹친 sidx 는 못 읽어요")
		}
		size := int64(ref & 0x7fffffff)
		dur := float64(binary.BigEndian.Uint32(b[p+4:])) / ts
		segs = append(segs, mp4Seg{off: off, size: size, dur: dur})
		off += size
		p += 12
	}
	return segs, nil
}

// 바이트 범위 HLS 목록 (한 파일)
func byteRangePlaylist(file string, initLen int64, segs []mp4Seg) string {
	td := 1.0
	for _, s := range segs {
		td = math.Max(td, s.dur)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", int(math.Ceil(td)))
	fmt.Fprintf(&b, "#EXT-X-MAP:URI=\"%s\",BYTERANGE=\"%d@0\"\n", file, initLen)
	for _, s := range segs {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n#EXT-X-BYTERANGE:%d@%d\n%s\n", s.dur, s.size, s.off, file)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

// VR 길에서 저장할 영상·소리 고르기: avc1 mp4 (화질 maxH 이하 중 가장 좋은 것) + mp4a (원래 언어 → 높은 비트레이트)
func pickVRFormats(info *ytInfo, maxH int) (v, a *ytFormat) {
	var vs, as []*ytFormat
	for i := range info.Formats {
		f := &info.Formats[i]
		if f.URL == "" || f.Ext != "mp4" {
			continue
		}
		hasV, hasA := f.VCodec != "" && f.VCodec != "none", f.ACodec != "" && f.ACodec != "none"
		switch {
		case hasV && !hasA && strings.HasPrefix(f.VCodec, "avc1") && sizeOf(f) > 0:
			vs = append(vs, f)
		case hasA && !hasV && strings.HasPrefix(f.ACodec, "mp4a") && sizeOf(f) > 0:
			as = append(as, f)
		}
	}
	h := func(f *ytFormat) int { return int(minF(f.Height, f.Width)) }
	sort.SliceStable(vs, func(i, k int) bool {
		hi, hk := h(vs[i]), h(vs[k])
		if (hi <= maxH) != (hk <= maxH) {
			return hi <= maxH
		}
		if hi != hk {
			if hi <= maxH {
				return hi > hk
			}
			return hi < hk
		}
		return vs[i].FPS > vs[k].FPS
	})
	sort.SliceStable(as, func(i, k int) bool {
		if (as[i].LangPref >= 10) != (as[k].LangPref >= 10) {
			return as[i].LangPref >= 10
		}
		return as[i].ABR > as[k].ABR
	})
	if len(vs) > 0 {
		v = vs[0]
	}
	if len(as) > 0 {
		a = as[0]
	}
	return
}

// 주소에서 파일 받기: 8MB 씩 (한 번에 다 받으면 유튜브가 느리게 줌), 받다 멈추면 이어서
func vrFetchFile(ctx context.Context, f *ytFormat, dst string, onBytes func(int64)) error {
	total := sizeOf(f)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer out.Close()
	st, _ := out.Stat()
	have := st.Size()
	if have > total {
		have = 0
		out.Truncate(0)
	}
	onBytes(have)
	const chunk = 8 << 20
	for have < total {
		end := have + chunk - 1
		if end >= total {
			end = total - 1
		}
		var last error
		ok := false
		for try := 0; try < 4 && !ok; try++ {
			if try > 0 {
				select {
				case <-time.After(time.Duration(try) * 2 * time.Second):
				case <-ctx.Done():
					return context.Canceled
				}
			}
			req, _ := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
			for k, v := range f.Headers {
				req.Header.Set(k, v)
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", have, end))
			resp, err := httpc.Do(req)
			if err != nil {
				if ctx.Err() != nil {
					return context.Canceled
				}
				last = err
				continue
			}
			if resp.StatusCode != 206 && resp.StatusCode != 200 {
				resp.Body.Close()
				last = fmt.Errorf("유튜브가 파일을 주지 않음 (%d)", resp.StatusCode)
				if resp.StatusCode == 403 || resp.StatusCode == 404 {
					return last
				}
				continue
			}
			if resp.StatusCode == 200 && have > 0 { // 범위를 무시함 → 처음부터
				out.Truncate(0)
				have = 0
			}
			if _, err := out.Seek(have, io.SeekStart); err != nil {
				resp.Body.Close()
				return err
			}
			n, err := io.Copy(out, resp.Body)
			resp.Body.Close()
			have += n
			onBytes(have)
			if err != nil {
				if ctx.Err() != nil {
					return context.Canceled
				}
				last = err
				continue
			}
			ok = true
		}
		if !ok {
			return last
		}
	}
	return nil
}

// 빠른 길이 막혔을 때 부름 (offDownloadHLS)
func offDownloadVR(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return context.Canceled
	}
	r, err := vrResolve(id)
	if err != nil {
		return &offErr{friendlyYTError(err.Error())}
	}
	info := r.info
	if info.IsLive {
		return &offErr{"실시간 방송은 저장할 수 없어요"}
	}
	q := offHlsMaxH
	offMu.Lock()
	if it := offItems[id]; it != nil && it.Q > 0 {
		q = offQ(it.Q)
	}
	offMu.Unlock()
	vf, af := pickVRFormats(info, q)
	if vf == nil {
		return &offErr{"저장할 수 있는 영상 형식이 없어요"}
	}
	part := offPartDir(id)
	mark := "vr\n" + vf.FormatID + "\n"
	if af != nil {
		mark += af.FormatID
	}
	if b, err := os.ReadFile(filepath.Join(part, "variant.txt")); err != nil || string(b) != mark {
		os.RemoveAll(part)
	}
	os.MkdirAll(part, 0755)
	os.WriteFile(filepath.Join(part, "variant.txt"), []byte(mark), 0644)
	offMu.Lock()
	if it := offItems[id]; it != nil {
		it.Height = int(minF(vf.Height, vf.Width))
	}
	offMu.Unlock()

	total := sizeOf(vf)
	if af != nil {
		total += sizeOf(af)
	}
	var vHave, aHave int64
	prog := func() {
		offMu.Lock()
		if it := offItems[id]; it != nil && total > 0 {
			it.Progress = float64(vHave+aHave) / float64(total) * 0.99
		}
		offMu.Unlock()
	}
	if err := vrFetchFile(ctx, vf, filepath.Join(part, "v.mp4"), func(n int64) { vHave = n; prog() }); err != nil {
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return &offErr{err.Error()}
	}
	if af != nil {
		if err := vrFetchFile(ctx, af, filepath.Join(part, "a.mp4"), func(n int64) { aHave = n; prog() }); err != nil {
			if errors.Is(err, context.Canceled) {
				return context.Canceled
			}
			return &offErr{err.Error()}
		}
	}
	// 조각 목록 → HLS
	list := func(name string) (string, error) {
		fh, err := os.Open(filepath.Join(part, name))
		if err != nil {
			return "", err
		}
		defer fh.Close()
		initLen, segs, err := mp4Index(fh)
		if err != nil {
			return "", err
		}
		if len(segs) == 1 && segs[0].dur == 0 {
			segs[0].dur = info.Duration
		}
		return byteRangePlaylist(name, initLen, segs), nil
	}
	vpl, err := list("v.mp4")
	if err != nil {
		os.RemoveAll(part)
		return &offErr{"받은 영상 파일을 읽지 못했어요: " + err.Error()}
	}
	codecs := vf.VCodec
	var mb strings.Builder
	mb.WriteString("#EXTM3U\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	if af != nil {
		apl, err := list("a.mp4")
		if err != nil {
			os.RemoveAll(part)
			return &offErr{"받은 소리 파일을 읽지 못했어요: " + err.Error()}
		}
		os.WriteFile(filepath.Join(part, "a.m3u8"), []byte(apl), 0644)
		codecs += "," + af.ACodec
		mb.WriteString(`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="a",NAME="audio",DEFAULT=YES,AUTOSELECT=YES,URI="a.m3u8"` + "\n")
	}
	bw := int(vf.TBR * 1000)
	if af != nil {
		bw += int(af.ABR * 1000)
	}
	if bw <= 0 {
		bw = 2000000
	}
	inf := fmt.Sprintf(`#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,CODECS="%s"`, bw, int(vf.Width), int(vf.Height), codecs)
	if af != nil {
		inf += `,AUDIO="a"`
	}
	mb.WriteString(inf + "\nv.m3u8\n")
	os.WriteFile(filepath.Join(part, "v.m3u8"), []byte(vpl), 0644)
	if err := os.WriteFile(filepath.Join(part, "master.m3u8"), []byte(mb.String()), 0644); err != nil {
		os.RemoveAll(part)
		return &offErr{"저장 공간에 쓰지 못했습니다: " + err.Error()}
	}
	dst := offHlsDir(id)
	os.RemoveAll(dst)
	os.Remove(filepath.Join(part, "variant.txt"))
	if err := os.Rename(part, dst); err != nil {
		os.RemoveAll(part)
		return &offErr{"저장 공간에 쓰지 못했습니다: " + err.Error()}
	}
	logf("오프라인 저장 %s: VR 길로 받음 (%s %dp + %s)", id, vf.VCodec, int(minF(vf.Height, vf.Width)), func() string {
		if af != nil {
			return af.ACodec
		}
		return "소리 없음"
	}())
	return nil
}
