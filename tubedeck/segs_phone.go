package main

// 폰 TubeDeck 의 구간 분석 (3단계, 2026-12-20) — 폰에는 MineMusic 엔진·ffmpeg 가 없으므로 TubeDeck 이 직접:
//  1) POST /api/segments?id=&dur= → 엔진이 재생 때 쓰는 HLS 의 소리 조각만 받아 AAC 프레임을 m4a 하나로 씀
//     (seg/<id>.m4a, 조각 하나씩 풀어 바로 써서 메모리는 조금만, 긴 영상도 됨)
//  2) 다 받으면 state "levels" + path → 화면이 앱에 0.1초마다 크기를 재게 함
//     (안드로이드 GapLevels.java MediaCodec · 아이폰 AVAudioFile, MineMusic 폰과 같은 방식)
//  3) POST /api/segments/levels?id= {step, db, partial} → MineMusic 과 같은 findSongGaps → 구간 저장(segments.json), 소리 파일 지움
//     partial: 앞에서부터 푼 만큼 임시 구간 (느린 폰에서도 바로 보이게)
// 제목은 붙이지 않음('곡 N'). 'MineMusic으로 듣기'로 넘기면 MineMusic 이 시간표·음악 칸으로 제목을 채워 감.

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var segPhoneMu sync.Mutex

func segPhonePath() string { return filepath.Join(appDir, "segments.json") }

func segPhoneAll() map[string][]segMark {
	all := map[string][]segMark{}
	if b, err := os.ReadFile(segPhonePath()); err == nil {
		json.Unmarshal(b, &all)
	}
	return all
}

func segPhoneKnown(id string) []segMark {
	segPhoneMu.Lock()
	defer segPhoneMu.Unlock()
	return segPhoneAll()[id]
}

func segPhonePut(id string, m []segMark) {
	segPhoneMu.Lock()
	defer segPhoneMu.Unlock()
	all := segPhoneAll()
	all[id] = m
	if b, err := json.Marshal(all); err == nil {
		os.WriteFile(segPhonePath(), b, 0644)
	}
}

func segAudioDir() string           { return filepath.Join(appDir, "seg") }
func segAudioFile(id string) string { return filepath.Join(segAudioDir(), id+".m4a") }

// 하루 넘게 남은 소리 파일(분석하다 앱이 꺼진 것)은 지움
func segCleanOld() {
	ms, _ := filepath.Glob(filepath.Join(segAudioDir(), "*"))
	for _, m := range ms {
		if fi, err := os.Stat(m); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
			os.Remove(m)
		}
	}
}

func segStartPhone(id string, dur float64) *segJob {
	segCleanOld()
	j := &segJob{state: "working", msg: "소리를 받을 준비 중…", dur: dur, at: time.Now()}
	segJobs.Store(id, j)
	if fileExists(segAudioFile(id)) { // 받아 두고 재다 만 것
		j.state, j.msg, j.path = "levels", "", segAudioFile(id)
		return j
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	j.cancel = cancel
	go func() {
		defer cancel()
		p, err := segPhoneDownload(ctx, id, j)
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.stopped {
			os.Remove(p)
			return
		}
		if err != nil {
			j.state, j.msg = "error", "소리를 받지 못했어요: "+err.Error()
			logf("구간 분석 %s: %v", id, err)
			return
		}
		j.state, j.msg, j.path = "levels", "", p
		logf("구간 분석 %s: 소리 %dMB 받음", id, j.bytes>>20)
	}()
	return j
}

// 마스터 재생목록 → 소리 재생목록 후보 (MineMusic ytxAudioCandidates 와 같은 순서: AAC-LC 128k 먼저, 소리가 따로 없으면 가장 작은 묶음)
func segAudioCands(master string, base *url.URL) []string {
	lines := strings.Split(strings.ReplaceAll(master, "\r\n", "\n"), "\n")
	groupCodec := map[string]string{}
	low, lowBW := "", int(^uint(0)>>1)
	for i, l := range lines {
		if strings.HasPrefix(l, "#EXT-X-STREAM-INF") && i+1 < len(lines) {
			a := hlsAttrs(l)
			if g := a["AUDIO"]; g != "" && groupCodec[g] == "" {
				for _, c := range strings.Split(a["CODECS"], ",") {
					if strings.HasPrefix(c, "mp4a") {
						groupCodec[g] = c
					}
				}
			}
			if bw, _ := strconv.Atoi(a["BANDWIDTH"]); a["AUDIO"] == "" && strings.Contains(a["CODECS"], "mp4a") && bw < lowBW {
				lowBW, low = bw, strings.TrimSpace(lines[i+1])
			}
		}
	}
	type cand struct {
		uri   string
		score int
	}
	var cs []cand
	for _, l := range lines {
		if !strings.HasPrefix(l, "#EXT-X-MEDIA") || !strings.Contains(l, "TYPE=AUDIO") {
			continue
		}
		a := hlsAttrs(l)
		u, err := base.Parse(a["URI"])
		if err != nil || a["URI"] == "" {
			continue
		}
		sc := 0
		switch c := groupCodec[a["GROUP-ID"]]; {
		case c == "mp4a.40.2":
			sc += 30
		case strings.HasPrefix(c, "mp4a"):
			sc += 15
		case c == "":
			sc += 5
		}
		if a["GROUP-ID"] == "234" || strings.Contains(a["URI"], "/itag/234/") {
			sc += 20
		}
		if strings.Contains(strings.ToLower(l), "original") || strings.Contains(l, `.4"`) {
			sc += 4
		} else if strings.Contains(l, "DEFAULT=YES") {
			sc += 2
		}
		cs = append(cs, cand{u.String(), sc})
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	var out []string
	seen := map[string]bool{}
	for _, c := range cs {
		if !seen[c.uri] {
			seen[c.uri] = true
			out = append(out, c.uri)
		}
	}
	if low != "" {
		if u, err := base.Parse(low); err == nil {
			out = append(out, u.String())
		}
	}
	return out
}

func segPhoneDownload(ctx context.Context, id string, j *segJob) (string, error) {
	ictx, icancel := context.WithTimeout(ctx, 30*time.Second)
	f, err := fastPlayer(ictx, id)
	if err != nil {
		icancel()
		return "", errors.New(friendlyYTError(err.Error()))
	}
	if f.live {
		icancel()
		return "", errors.New("실시간 방송은 분석할 수 없어요")
	}
	master, err := fastMasterBody(ictx, id, f.manifest)
	icancel()
	if err != nil {
		return "", err
	}
	base, _ := url.Parse(f.manifest)
	cands := segAudioCands(master, base)
	if len(cands) == 0 {
		return "", errors.New("소리 재생목록이 없어요")
	}
	os.MkdirAll(segAudioDir(), 0755)
	var last error
	for ci, cu := range cands {
		if ci >= 3 || ctx.Err() != nil {
			break
		}
		segs, _, err := offHlsMedia(ctx, cu, "a")
		if err != nil {
			last = err
			continue
		}
		j.mu.Lock()
		j.msg, j.bytes = "소리를 받는 중…", 0
		j.mu.Unlock()
		if err := segFetchM4A(ctx, segs, segAudioFile(id), j); err != nil {
			last = err
			continue
		}
		return segAudioFile(id), nil
	}
	if last == nil {
		last = errors.New("소리를 받지 못했어요")
	}
	return "", last
}

func segGetBytes(ctx context.Context, s hlsSeg) ([]byte, error) {
	var last error
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * 2 * time.Second):
			}
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", s.url, nil)
		req.Header.Set("User-Agent", browserUA)
		if s.rng != "" {
			req.Header.Set("Range", s.rng)
		}
		resp, err := proxyClient.Do(req)
		if err != nil {
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			last = fmt.Errorf("소리 조각을 받지 못했어요 (%s)", resp.Status)
			continue
		}
		if err != nil {
			last = err
			continue
		}
		return b, nil
	}
	return nil, last
}

// 조각들을 4개씩 나란히 받되 순서대로 풀어 m4a 에 씀 (메모리: 조각 몇 개 + 프레임 크기 목록)
func segFetchM4A(ctx context.Context, segs []hlsSeg, dst string, j *segJob) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type got struct {
		b   []byte
		err error
	}
	chs := make([]chan got, len(segs))
	for i := range chs {
		chs[i] = make(chan got, 1)
	}
	sem := make(chan struct{}, 4)
	go func() {
		for i, s := range segs {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			go func(i int, s hlsSeg) { b, err := segGetBytes(ctx, s); chs[i] <- got{b, err} }(i, s)
		}
	}()
	w, err := newM4AStream(dst + ".part")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			w.abort()
		}
	}()
	t := &aacTrack{}
	kind := ""
	var fi *fmp4Info
	var carry []byte // TS 조각이 혼자로는 안 풀리면 다음 조각과 붙여 다시
	for i := range segs {
		var g got
		select {
		case g = <-chs[i]:
		case <-ctx.Done():
			return ctx.Err()
		}
		<-sem
		if g.err != nil {
			return g.err
		}
		p := g.b
		j.mu.Lock()
		j.bytes += int64(len(p))
		j.msg = fmt.Sprintf("소리를 받는 중… %d%%", (i+1)*100/len(segs))
		j.mu.Unlock()
		if kind == "" {
			if k := sniffKind(p); k != "?" {
				kind = k
			}
		}
		t.samples, t.durs = t.samples[:0], t.durs[:0]
		switch kind {
		case "mp4":
			if amFind(p, "moov") != nil {
				f, err := parseInit(p, t)
				if err != nil {
					return err
				}
				fi = f
			}
			if fi != nil {
				parseFragment(p, fi, t)
			}
		case "adts":
			if len(p) > 0 {
				parseADTS(stripID3(p), t)
			}
		default:
			data := p
			if carry != nil {
				data = append(carry, p...)
			}
			if err := demuxTS(data, t); err != nil {
				if len(data) > 32<<20 {
					return err
				}
				carry = data
				continue
			}
			carry = nil
		}
		if err := w.add(t); err != nil {
			return err
		}
	}
	if err := w.finish(); err != nil {
		return err
	}
	ok = true
	return os.Rename(dst+".part", dst)
}

// ---------- m4a 를 조금씩 쓰기: ftyp · mdat(프레임들) · moov(맨 끝) ----------

type m4aStream struct {
	f        *os.File
	bw       *bufio.Writer
	sizes    []uint32
	durs     []uint32
	n        int64
	asc      []byte
	rate, ts uint32
	ch       uint16
}

var m4aFtyp = amb("ftyp", []byte("M4A "), amU32(0x200), []byte("isomiso2M4A mp42"))

func newM4AStream(p string) (*m4aStream, error) {
	f, err := os.Create(p)
	if err != nil {
		return nil, err
	}
	m := &m4aStream{f: f, bw: bufio.NewWriterSize(f, 1<<20)}
	m.bw.Write(m4aFtyp)
	m.bw.Write([]byte{0, 0, 0, 0, 'm', 'd', 'a', 't'})
	return m, nil
}

func (m *m4aStream) add(t *aacTrack) error {
	if m.asc == nil && t.asc != nil {
		m.asc, m.rate, m.ts, m.ch = append([]byte(nil), t.asc...), t.rate, t.timescale, t.channels
	}
	for i, s := range t.samples {
		if _, err := m.bw.Write(s); err != nil {
			return err
		}
		m.sizes = append(m.sizes, uint32(len(s)))
		d := uint32(1024)
		if i < len(t.durs) {
			d = t.durs[i]
		}
		m.durs = append(m.durs, d)
		m.n += int64(len(s))
	}
	return nil
}

func (m *m4aStream) abort() { m.f.Close(); os.Remove(m.f.Name()) }

func (m *m4aStream) finish() error {
	if len(m.sizes) == 0 || m.asc == nil {
		return errors.New("소리 프레임이 없어요")
	}
	if m.n+8 > math.MaxUint32 {
		return errors.New("소리가 너무 커요")
	}
	if m.ts == 0 {
		m.ts = m.rate
	}
	if m.ch == 0 {
		m.ch = 2
	}
	m.bw.Write(m4aMoov(m, uint32(len(m4aFtyp)+8)))
	if err := m.bw.Flush(); err != nil {
		return err
	}
	var sz [4]byte
	binary.BigEndian.PutUint32(sz[:], uint32(8+m.n))
	if _, err := m.f.WriteAt(sz[:], int64(len(m4aFtyp))); err != nil {
		return err
	}
	return m.f.Close()
}

// aacmux.go writeM4A 의 moov 와 같음 (프레임 내용 없이 크기만으로)
func m4aMoov(m *m4aStream, chunkOff uint32) []byte {
	var total uint64
	var maxSz uint32
	for i, s := range m.sizes {
		total += uint64(m.durs[i])
		if s > maxSz {
			maxSz = s
		}
	}
	secs := float64(total) / float64(m.ts)
	avg := uint32(0)
	if secs > 0 {
		avg = uint32(float64(m.n) * 8 / secs)
	}
	dur := uint32(total)
	var stts []byte
	cnt := 0
	for i := range m.durs {
		if i > 0 && m.durs[i] != m.durs[i-1] {
			stts = append(stts, amU32(uint32(cnt))...)
			stts = append(stts, amU32(m.durs[i-1])...)
			cnt = 0
		}
		cnt++
	}
	stts = append(stts, amU32(uint32(cnt))...)
	stts = append(stts, amU32(m.durs[len(m.durs)-1])...)
	sttsBox := amb("stts", amU32(0), amU32(uint32(len(stts)/8)), stts)
	stsz := make([]byte, 0, 12+4*len(m.sizes))
	stsz = append(stsz, amU32(0)...)
	stsz = append(stsz, amU32(0)...)
	stsz = append(stsz, amU32(uint32(len(m.sizes)))...)
	for _, s := range m.sizes {
		stsz = append(stsz, amU32(s)...)
	}
	stszBox := amb("stsz", stsz)
	stscBox := amb("stsc", amU32(0), amU32(1), amU32(1), amU32(uint32(len(m.sizes))), amU32(1))
	dcd := append([]byte{0x40, 0x15, byte(maxSz >> 16), byte(maxSz >> 8), byte(maxSz)}, amU32(avg)...)
	dcd = append(dcd, amU32(avg)...)
	dcd = append(dcd, amDesc(5, m.asc)...)
	es := append([]byte{0, 0, 0}, amDesc(4, dcd)...)
	es = append(es, amDesc(6, []byte{2})...)
	esds := amb("esds", amU32(0), amDesc(3, es))
	rate := m.rate
	if rate > 65535 {
		rate = 0
	}
	mp4a := amb("mp4a", make([]byte, 6), amU16(1), make([]byte, 8), amU16(m.ch), amU16(16), amU16(0), amU16(0), amU32(rate<<16), esds)
	stsd := amb("stsd", amU32(0), amU32(1), mp4a)
	stco := amb("stco", amU32(0), amU32(1), amU32(chunkOff))
	stbl := amb("stbl", stsd, sttsBox, stscBox, stszBox, stco)
	dref := amb("dref", amU32(0), amU32(1), amb("url ", amU32(1)))
	minf := amb("minf", amb("smhd", amU32(0), amU32(0)), amb("dinf", dref), stbl)
	hdlr := amb("hdlr", amU32(0), amU32(0), []byte("soun"), make([]byte, 12), []byte("SoundHandler\x00"))
	mdhd := amb("mdhd", amU32(0), amU32(0), amU32(0), amU32(m.ts), amU32(dur), amU16(0x55c4), amU16(0))
	mdia := amb("mdia", mdhd, hdlr, minf)
	tkhd := amb("tkhd", amU32(7), amU32(0), amU32(0), amU32(1), amU32(0), amU32(dur), make([]byte, 8), amU16(0), amU16(0), amU16(0x0100), amU16(0), unityMatrix, amU32(0), amU32(0))
	trak := amb("trak", tkhd, mdia)
	mvhd := amb("mvhd", amU32(0), amU32(0), amU32(0), amU32(m.ts), amU32(dur), amU32(0x10000), amU16(0x0100), make([]byte, 10), unityMatrix, make([]byte, 24), amU32(2))
	return amb("moov", mvhd, trak)
}

// ---------- 곡 사이 찾기 (MineMusic kpopplayer/silence.go findSongGaps 와 같음 — 고치면 양쪽 같이) ----------
// 곡 사이 찾기 v2 (2026-12-20, 사용자: "같은 곡인데 나누어져 있다 … 여러 곡이면 구간 사이의 무음구간은 일정하지 않을까? 처음 몇 구간을 보고 공통 간격을 찾고, 불규칙하면 적당히")
//  1. 후보: 곡 크기(중앙값)보다 22dB 넘게 작은(-62~-30dBFS 로 맞춤) 곳이 0.6초 넘게 이어짐. 처음·끝 10초 안은 뺌.
//  2. 이 영상의 '보통 곡 사이': 확실한 후보(길고 조용한 순)를 곡 사이 수쯤(영상 길이/200초, 5~60개) 골라 길이·조용함 중앙값.
//     길이가 고르면(사분위 폭 ≤ 중앙값의 60%) 그 60% 보다 짧거나 8dB 넘게 시끄러운 쉼은 '약한 쉼', 들쭉날쭉하면 12dB 만.
//     3b) v3 (12-20 사용자: "구간을 자르지 못하고 건너뛰는 경우가 더 많아졌다"): 약한 쉼을 바로 버리지 않고,
//     뺐을 때 합친 곡이 보통 곡 길이쯤(1.4배 이하)일 때만 뺌 — 한 곡이 둘로 잘린 것만 합침.
//  5. v3: 유난히 긴 곡은 가운데쯤의 짧지만 아주 조용한 곳에서 나눔.
//     (12-20 실제 'TOP 100' 발라드 두 영상: v1 94·100곡이지만 2분 미만 조각 28·32곡, v2 37·49곡(7분 넘는 곡 17·16), v3 72·72곡쯤)
//  3. 30초 안에 겹치면 더 확실한 쪽만.
//  4. 나뉜 곡 길이의 중앙값보다 한참(35%) 짧은 곡이 생기면 그 양쪽 경계 중 약한 것을 빼서 합침 (곡이 4개 이상일 때)
//  5. 경계는 다음 곡 첫소리 0.2초 앞.
//
// MineMusic(kpopplayer/silence.go)·TubeDeck(tubedeck/segs_phone.go) 둘 다 같은 것 — 고치면 양쪽 같이.
func findSongGaps(db []float64, step float64) []float64 {
	n := len(db)
	if n == 0 {
		return nil
	}
	total := float64(n) * step
	s := append([]float64(nil), db...)
	sort.Float64s(s)
	med := s[n/2]
	th := math.Max(-62, math.Min(-30, med-22))
	type cand struct{ start, end, len, mean, score float64 }
	var cs []cand
	minRun := int(math.Ceil(0.6 / step))
	for i := 0; i < n; {
		if db[i] >= th {
			i++
			continue
		}
		j := i
		sum := 0.0
		for j < n && db[j] < th {
			sum += db[j]
			j++
		}
		if j-i >= minRun {
			st, en := float64(i)*step, float64(j)*step
			mean := sum / float64(j-i)
			if st > 10 && en < total-10 {
				cs = append(cs, cand{st, en, en - st, mean, (en - st) + (th-mean)/10})
			}
		}
		i = j
	}
	if len(cs) == 0 {
		return nil
	}
	sort.Slice(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	// 2) 보통 곡 사이 길이 배우기
	k := int(math.Round(total / 200)) // 곡이 3분 남짓이면 곡 사이 수쯤 (가장 긴 몇 개만 보면 고르게 보여 버림)
	k = max(5, min(60, k))
	k = min(k, len(cs))
	ls := make([]float64, 0, k)
	ds := make([]float64, 0, k)
	for _, c := range cs[:k] {
		ls = append(ls, c.len)
		ds = append(ds, c.mean)
	}
	sort.Float64s(ls)
	sort.Float64s(ds)
	dm := ds[len(ds)/2] // 보통 곡 사이의 조용함(dB)
	lm := ls[len(ls)/2]
	q1, q3 := ls[len(ls)/4], ls[(len(ls)*3)/4]
	minLen, louder := 0.6, 12.0 // 들쭉날쭉: 길이로는 거르지 않고 조용함·짧은 곡 합치기로
	if len(ls) >= 3 && q3-q1 <= 0.6*lm {
		minLen, louder = math.Max(0.6, 0.6*lm), 8.0
	}
	maxMean := dm + louder // 보통 곡 사이보다 이만큼 넘게 시끄러우면 '약한 쉼' (곡 안의 쉼일 수도)
	weak := func(c cand) bool { return c.len+1e-9 < minLen || c.mean > maxMean }
	// 3) 30초 안 겹침 (약한 쉼도 일단 경계로 — v2 는 여기서 버려서 발라드처럼 짧게·흐리게 넘어가는 곡 사이를 놓쳤음)
	var keep []cand
	for _, c := range cs {
		ok := true
		for _, kp := range keep {
			if math.Abs(c.end-kp.end) < 30 {
				ok = false
				break
			}
		}
		if ok {
			keep = append(keep, c)
		}
	}
	sort.Slice(keep, func(a, b int) bool { return keep[a].end < keep[b].end })
	// 3b) 약한 쉼은 그것을 뺐을 때 합친 곡이 보통 곡 길이쯤(중앙값의 1.4배 이하)일 때만 뺌 = 한 곡이 둘로 잘린 것
	//     (약한 쉼이라도 그 양쪽이 제 길이의 곡이면 진짜 곡 사이)
	for iter := 0; iter < 400 && len(keep) >= 3; iter++ {
		bounds := make([]float64, 0, len(keep)+2)
		bounds = append(bounds, 0)
		for _, c := range keep {
			bounds = append(bounds, c.end)
		}
		bounds = append(bounds, total)
		segs := make([]float64, len(bounds)-1)
		for i := range segs {
			segs[i] = bounds[i+1] - bounds[i]
		}
		ss := append([]float64(nil), segs...)
		sort.Float64s(ss)
		sm := ss[len(ss)/2]
		bi, bm := -1, 0.0
		for i, c := range keep { // 경계 i 는 곡 i 와 곡 i+1 사이
			if !weak(c) {
				continue
			}
			if mg := segs[i] + segs[i+1]; mg <= 1.4*sm && (bi < 0 || mg < bm) {
				bi, bm = i, mg
			}
		}
		if bi < 0 {
			break
		}
		keep = append(keep[:bi], keep[bi+1:]...)
	}
	// 4) 유난히 짧은 곡 합치기
	for iter := 0; iter < 200 && len(keep) >= 3; iter++ {
		bounds := make([]float64, 0, len(keep)+2)
		bounds = append(bounds, 0)
		for _, c := range keep {
			bounds = append(bounds, c.end)
		}
		bounds = append(bounds, total)
		segs := make([]float64, len(bounds)-1)
		for i := range segs {
			segs[i] = bounds[i+1] - bounds[i]
		}
		ss := append([]float64(nil), segs...)
		sort.Float64s(ss)
		sm := ss[len(ss)/2]
		wi := -1
		for i, l := range segs {
			if l < 0.35*sm && (wi < 0 || l < segs[wi]) {
				wi = i
			}
		}
		if wi < 0 {
			break
		}
		// 곡 wi 는 경계 keep[wi-1](앞)·keep[wi](뒤) 사이 → 약한 쪽을 뺌
		drop := -1
		switch {
		case wi == 0:
			drop = 0
		case wi == len(segs)-1:
			drop = len(keep) - 1
		case keep[wi-1].score <= keep[wi].score:
			drop = wi - 1
		default:
			drop = wi
		}
		keep = append(keep[:drop], keep[drop+1:]...)
	}
	// 5) 유난히 긴 곡(중앙값의 1.6배 넘음)은 두 곡이 붙었을 수 있음: 0.6초보다 짧아도 가운데쯤에 아주 조용한 곳
	//    (0.5초 평균이 기준보다 5dB 넘게 작음)이 있고 나눈 두 곡이 다 중앙값의 40% 넘으면 거기서 나눔
	//    (12-20 실제 'TOP 100' 발라드 모음: 7~9분짜리 곡 가운데 -46~-68dB 의 짧은 쉼)
	for iter := 0; iter < 60 && len(keep) >= 2; iter++ {
		bounds := []float64{0}
		for _, c := range keep {
			bounds = append(bounds, c.end)
		}
		bounds = append(bounds, total)
		ss := make([]float64, 0, len(bounds)-1)
		for i := 0; i+1 < len(bounds); i++ {
			ss = append(ss, bounds[i+1]-bounds[i])
		}
		sort.Float64s(ss)
		sm := ss[len(ss)/2]
		added := false
		for i := 0; i+1 < len(bounds) && !added; i++ {
			a, e := bounds[i], bounds[i+1]
			if e-a <= 1.6*sm {
				continue
			}
			lo, hi := int((a+0.4*sm)/step), int((e-0.4*sm)/step)
			w := int(math.Round(0.5 / step))
			bk, bm := -1, 0.0
			for k := max(lo, 0); k+w <= min(hi, n); k++ {
				sum := 0.0
				for j := 0; j < w; j++ {
					sum += db[k+j]
				}
				if m := sum / float64(w); bk < 0 || m < bm {
					bk, bm = k, m
				}
			}
			if bk < 0 || bm > th-5 {
				continue
			}
			st, en := bk, bk+w
			for st > 0 && db[st-1] < th {
				st--
			}
			for en < n && db[en] < th {
				en++
			}
			keep = append(keep, cand{float64(st) * step, float64(en) * step, float64(en-st) * step, bm, 0})
			sort.Slice(keep, func(x, y int) bool { return keep[x].end < keep[y].end })
			added = true
		}
		if !added {
			break
		}
	}
	var pts []float64
	for _, kp := range keep {
		p := kp.end - 0.2 // 다음 곡 첫소리 바로 앞
		if p < kp.start {
			p = kp.start
		}
		pts = append(pts, math.Round(p*10)/10)
	}
	sort.Float64s(pts)
	return pts
}

func segMarksOf(pts []float64) []segMark {
	m := []segMark{{T: 0, V: segGapVer}}
	for _, p := range pts {
		m = append(m, segMark{T: p})
	}
	return m
}

// POST /api/segments/levels?id=  {"step":0.1, "db":"-30,-31,…", "partial":bool} — 앱이 잰 크기 → 구간
func registerSegPhone(mux *http.ServeMux) {
	mux.HandleFunc("/api/segments/levels", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		var b struct {
			Step    float64 `json:"step"`
			DB      string  `json:"db"`
			Partial bool    `json:"partial"`
			Fail    string  `json:"fail"` // 앱이 소리를 풀지 못함
		}
		if r.Method != http.MethodPost || !validID(id) || json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		v, _ := segJobs.Load(id)
		j, _ := v.(*segJob)
		if j != nil && j.view()["state"] != "levels" && b.Fail == "" { // 멈췄거나 이미 끝남 → 늦게 온 결과는 버림
			writeJSON(w, j.view())
			return
		}
		if b.Fail != "" {
			os.Remove(segAudioFile(id))
			if j != nil && j.view()["state"] == "levels" {
				j.mu.Lock()
				j.state, j.msg, j.path = "error", "소리를 풀지 못했어요: "+b.Fail, ""
				j.mu.Unlock()
			}
			logf("구간 분석 %s: 앱이 소리를 풀지 못함 %s", id, b.Fail)
			writeJSON(w, map[string]any{"state": "error"})
			return
		}
		if b.Step < 0.05 || b.Step > 1 {
			http.Error(w, "bad step", 400)
			return
		}
		var db []float64
		for _, f := range strings.Split(b.DB, ",") {
			if v, err := strconv.ParseFloat(strings.TrimSpace(f), 64); err == nil {
				db = append(db, v)
			}
		}
		if len(db) < 100 {
			http.Error(w, "too short", 400)
			return
		}
		dur := float64(len(db)) * b.Step
		pts := findSongGaps(db, b.Step)
		if b.Partial { // 끝 1분은 조용한 곳이 잘렸을 수 있어 뺌, 저장 안 함
			var keep []float64
			for _, p := range pts {
				if p < dur-60 {
					keep = append(keep, p)
				}
			}
			m := segMarksOf(keep)
			if j != nil && len(m) >= 2 {
				j.mu.Lock()
				j.marks, j.upto = m, dur
				j.mu.Unlock()
			}
			writeJSON(w, map[string]any{"marks": m, "partial": true, "upto": dur})
			return
		}
		m := segMarksOf(pts)
		os.Remove(segAudioFile(id))
		if len(m) >= 2 {
			segPhonePut(id, m)
		}
		if j != nil {
			j.mu.Lock()
			j.state, j.path, j.upto = "done", "", 0
			if len(m) >= 2 {
				j.marks, j.msg = m, ""
			} else {
				j.marks, j.msg = []segMark{}, "곡 사이를 찾지 못했어요 (한 곡)"
			}
			j.mu.Unlock()
		}
		logf("구간 분석 %s: %d곡 (영상 %.0f초)", id, len(m), dur)
		if len(m) < 2 {
			m = []segMark{}
		}
		writeJSON(w, map[string]any{"marks": m, "dur": dur})
	})
}
