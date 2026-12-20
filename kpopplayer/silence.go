package main

// 한 영상에 여러 곡이 이어진 '영상 전체' 곡(챕터 없음): 곡 사이 조용한 곳을 찾아 다음 곡·이전 곡 버튼으로 건너뜀 (PC 만, ffmpeg)
// GET /api/silence?id=<영상ID> → {"points":[초,...], "dur":초}
//   points = 다음 곡이 시작하는 곳(조용한 구간이 끝나는 곳). 영상 처음·끝은 넣지 않음.
// 소리를 4kHz 한 채널 PCM 으로 풀어 0.1초마다 크기(dB)를 재고, 곡 크기(중앙값)보다 한참 작은 구간을 찾음.
// 결과는 seg/<ID>.sil.json 에 남겨 둠.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type silenceResult struct {
	Points []float64 `json:"points"`
	Dur    float64   `json:"dur"`
	V      int       `json:"v"`
}

const silenceVer = 4 // 2: 보통 쉼 길이·짧은 곡 합치기, 3: 약한 쉼은 잘린 곡일 때만 뺌, 4: 음악 내용 변화도 봄(PC)

// 폰이 크기만 잰 것은 3 (새 앱은 음악 특징도 재서 seg/<id>.ft 로 남김 → 4)
const silenceVerPhone = 3

var silMu sync.Map

func silenceFile(id string) string { return filepath.Join(appDir, "seg", id+".sil.json") }

// 잰 소리 크기(0.1초마다, 정수 dB 한 바이트씩)도 남겨 둠 → 곡 사이 찾는 방식이 바뀌면 소리를 다시 받지 않고 다시 계산
// (3시간 영상 ≈ 108KB)
// [lo, hi] 에서 음악 변화가 가장 큰 곳(합친 점수 minScore 넘음) 근처 3초 안의 가장 조용한 0.5초 → 경계 후보.
// 소리가 곡 크기보다 8dB 넘게 줄어든 곳이 없으면 아님 (곡 안에서 편곡만 바뀌는 곳 거르기)
func musicCut(db []float64, step, med float64, mv *musicNov, lo, hi, minScore float64) (struct{ start, end, len, mean, score float64 }, bool) {
	var zero struct{ start, end, len, mean, score float64 }
	if mv == nil || hi <= lo {
		return zero, false
	}
	bk, bs := -1, 0.0
	for k := max(0, int(lo/mv.step)); k <= min(len(mv.nc)-1, int(hi/mv.step)); k++ {
		if s := mv.nc[k]/0.5 + mv.nm[k]/0.8; s > bs {
			bk, bs = k, s
		}
	}
	if bk < 0 || bs < minScore {
		return zero, false
	}
	t := float64(bk) * mv.step
	w := int(math.Round(0.5 / step))
	qk, qm := -1, 0.0
	for k := max(0, int((t-3)/step)); k+w <= min(len(db), int((t+3)/step)); k++ {
		sum := 0.0
		for j := 0; j < w; j++ {
			sum += db[k+j]
		}
		if m := sum / float64(w); qk < 0 || m < qm {
			qk, qm = k, m
		}
	}
	if qk < 0 || qm > med-8 {
		return zero, false
	}
	st, en := float64(qk)*step, float64(qk+w)*step
	if mv.repeat(en) >= 0.975 { // 같은 곡 되풀이
		return zero, false
	}
	return struct{ start, end, len, mean, score float64 }{st, en, en - st, qm, 0}, true
}

func levelsFile(id string) string { return filepath.Join(appDir, "seg", id+".lv") }

func saveLevels(id string, db []float64) {
	b := make([]byte, len(db))
	for i, v := range db {
		b[i] = byte(int8(math.Max(-127, math.Min(0, math.Round(v)))))
	}
	os.MkdirAll(filepath.Dir(levelsFile(id)), 0755)
	os.WriteFile(levelsFile(id), b, 0644)
}

func loadLevels(id string) []float64 {
	b, err := os.ReadFile(levelsFile(id))
	if err != nil || len(b) < 100 {
		return nil
	}
	db := make([]float64, len(b))
	for i, v := range b {
		db[i] = float64(int8(v))
	}
	return db
}

// 예전 방식(silenceVer 가 다름)으로 찾은 곡 사이인지 — 그렇다면 다시 찾음 (PC: 남긴 크기나 받아 둔 소리로)
func silStale(id string) bool {
	b, err := os.ReadFile(silenceFile(id))
	if err != nil {
		return false
	}
	var r silenceResult
	return json.Unmarshal(b, &r) == nil && r.V != silenceVer
}

func silencePoints(id string) (*silenceResult, error) {
	cache := silenceFile(id)
	if b, err := os.ReadFile(cache); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil && r.V == silenceVer {
			return &r, nil
		}
	}
	l, _ := silMu.LoadOrStore(id, &sync.Mutex{})
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	if b, err := os.ReadFile(cache); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil && r.V == silenceVer {
			return &r, nil
		}
	}
	if db, ft := loadLevels(id), loadFeat(id); db != nil && ft != nil { // 남긴 크기·음악 특징으로 다시 계산 (소리를 다시 풀지 않음)
		r := &silenceResult{Points: findSongGapsM(db, 0.1, musicNovOf(ft, db, 0.1)), Dur: float64(len(db)) * 0.1, V: silenceVer}
		if b, err := json.Marshal(r); err == nil {
			os.WriteFile(cache, b, 0644)
		}
		return r, nil
	}
	j := startAudio(id)
	select {
	case <-j.done:
	case <-time.After(10 * time.Minute):
		return nil, errors.New("영상 소리를 받는 데 너무 오래 걸려요")
	}
	if j.err != nil {
		return nil, j.err
	}
	ff, err := lmEnsureFFmpeg()
	if err != nil {
		return nil, err
	}
	db, ft, err := analyzeAudio(ff, j.path) // 크기 + 음악 특징 (v4)
	if err != nil {
		return nil, err
	}
	saveLevels(id, db)
	saveFeat(id, ft)
	r := &silenceResult{Points: findSongGapsM(db, 0.1, musicNovOf(ft, db, 0.1)), Dur: float64(len(db)) * 0.1, V: silenceVer}
	os.MkdirAll(filepath.Dir(cache), 0755)
	if b, err := json.Marshal(r); err == nil {
		os.WriteFile(cache, b, 0644)
	}
	return r, nil
}

// 0.1초마다 소리 크기 (dBFS)
func levelsDB(ff, src string) ([]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", src, "-map", "0:a:0", "-ac", "1", "-ar", "4000", "-f", "s16le", "-")
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	const win = 400 // 0.1초
	buf := make([]byte, win*2)
	var db []float64
	for {
		n, err := io.ReadFull(out, buf)
		if n >= 2 {
			var sum float64
			k := n / 2
			for i := 0; i < k; i++ {
				v := float64(int16(binary.LittleEndian.Uint16(buf[i*2:]))) / 32768
				sum += v * v
			}
			rms := math.Sqrt(sum / float64(k))
			db = append(db, 20*math.Log10(rms+1e-6))
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil && len(db) == 0 {
		return nil, err
	}
	return db, nil
}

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
func findSongGaps(db []float64, step float64) []float64 { return findSongGapsM(db, step, nil) }

// 음악 내용 변화 (v4, PC): 0.5초마다 '앞 20초와 뒤 20초가 얼마나 다른가'
//
//	nc = 조성(12음 분포) 차이 0~1, nm = 음색(소리 띠 24개) 차이. 곡 가운데는 보통 nc 0.1·nm 0.3, 곡 사이는 nc 0.5·nm 0.8 쯤
//	(12-20 실제 발라드 모음 두 영상으로 잼)
type musicNov struct {
	nc, nm []float64
	step   float64
	// 반복 보기용 (music.go)
	f   *musicFeat
	cs  [][12]float64
	ms  [][24]float64
	cnt []float64
}

// t 앞뒤 3초 안 가장 큰 변화 (조성, 합친 점수)
func (m *musicNov) at(t float64) (float64, float64) {
	if m == nil || len(m.nc) == 0 {
		return 0, 0
	}
	k := int(t / m.step)
	r := int(math.Round(3 / m.step))
	bc, bs := 0.0, 0.0
	for i := max(0, k-r); i <= min(len(m.nc)-1, k+r); i++ {
		bc = math.Max(bc, m.nc[i])
		bs = math.Max(bs, m.nc[i]/0.5+m.nm[i]/0.8)
	}
	return bc, bs
}

// 곡이 바뀐 게 분명한 곳 (조성이 확 바뀌었거나 조성·음색이 같이 꽤 바뀜) — 뒤가 앞의 되풀이(같은 곡 후렴, 키 올림)면 아님
func (m *musicNov) strong(t float64) bool {
	c, s := m.at(t)
	return m != nil && (c >= 0.4 || s >= 2.0) && m.repeat(t+0.2) < 0.975
}

var gapTrace func(what string, t float64) // 시험용

func findSongGapsM(db []float64, step float64, mv *musicNov) []float64 {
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
			if !weak(c) || mv.strong(c.end) { // 음악이 확 바뀌는 곳이면 약한 쉼이라도 곡 사이 (v4)
				if gapTrace != nil && weak(c) {
					gapTrace("3b 음악으로 지킴", c.end)
				}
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
		case mv != nil && mv.strong(keep[wi-1].end) != mv.strong(keep[wi].end): // 한쪽만 음악이 확 바뀌면 다른 쪽을 뺌
			if mv.strong(keep[wi-1].end) {
				drop = wi
			} else {
				drop = wi - 1
			}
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
			if c, ok := musicCut(db, step, med, mv, float64(lo)*step, float64(hi)*step, 2.0); ok { // v4: 음악이 가장 크게 바뀌는 곳
				if gapTrace != nil {
					gapTrace("5 긴 곡 음악으로 나눔", c.end)
				}
				keep = append(keep, c)
				sort.Slice(keep, func(x, y int) bool { return keep[x].end < keep[y].end })
				added = true
				continue
			}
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
	// 6) v4: 조용한 곳이 없어도(곡을 이어 붙임) 음악이 아주 크게 바뀌고 소리가 조금이라도 줄어드는 곳은 곡 사이
	//    (조성 0.4 넘고 합친 점수 2.0 넘음, 다른 경계에서 45초 넘게, 나눈 두 곡이 다 중앙값의 45% 넘음)
	if mv != nil && len(keep) >= 2 {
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
		gap := math.Max(45, 0.45*sm)
		r := int(math.Round(30 / mv.step))
		type pk struct{ t, s float64 }
		var pks []pk
		for k := range mv.nc {
			sc := mv.nc[k]/0.5 + mv.nm[k]/0.8
			if mv.nc[k] < 0.4 || sc < 2.0 {
				continue
			}
			top := true
			for j := max(0, k-r); j <= min(len(mv.nc)-1, k+r) && top; j++ {
				if j != k && mv.nc[j]/0.5+mv.nm[j]/0.8 > sc {
					top = false
				}
			}
			if top {
				pks = append(pks, pk{float64(k) * mv.step, sc})
			}
		}
		sort.Slice(pks, func(x, y int) bool { return pks[x].s > pks[y].s })
		var add []cand
		for _, p := range pks {
			ok := p.t > gap && p.t < total-gap
			for _, b := range bounds {
				ok = ok && math.Abs(b-p.t) > gap
			}
			for _, c := range add {
				ok = ok && math.Abs(c.end-p.t) > gap
			}
			if !ok {
				continue
			}
			if c, ok := musicCut(db, step, med, mv, p.t-1, p.t+1, 0); ok {
				if gapTrace != nil {
					gapTrace("6 음악만으로 더함", c.end)
				}
				add = append(add, c)
			}
		}
		keep = append(keep, add...)
		sort.Slice(keep, func(x, y int) bool { return keep[x].end < keep[y].end })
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

// 곡 구간: 이미 알면 그것(설명란·댓글 시간표·챕터·지난 분석), 아니면 조용한 곳 분석(PC: ffmpeg, 폰: 앱이 잰 크기 → /api/silence/levels)
// + 설명란·고정 댓글의 번호 목록이 곡 수와 맞으면 제목
// dur: 화면이 아는 영상 길이 (시간표가 앞부분만 덮는지 보려고, 모르면 0)
func analyzeMarks(id string, dur float64) ([]Mark, float64, error) {
	return analyzeMarksForce(id, dur, false)
}

// 처음부터 다시 (12-20 사용자: "중간에 중단된 경우도 있는 것 같아서 처음부터 새로 찾기를 하려는 거야"):
// 남긴 크기·특징을 버리고 소리를 다시 풂. 받아 둔 소리가 영상보다 30초 넘게 짧으면(받다 끊김) 소리도 다시 받음
func gapForgetAnalysis(id string) {
	os.Remove(silenceFile(id))
	os.Remove(levelsFile(id))
	os.Remove(featFile(id))
	marksDoneDel(id)
}

// 받아 둔 소리를 지움 (받는 중이면 false)
func audioForget(id string) bool {
	audioMu.Lock()
	if j, ok := audioJobs[id]; ok {
		select {
		case <-j.done:
		default:
			audioMu.Unlock()
			return false
		}
	}
	delete(audioJobs, id)
	audioMu.Unlock()
	for k := 0; k < 4; k++ {
		p := findAudioFile(id)
		if p == "" {
			break
		}
		for t := 0; t < 4; t++ {
			if err := os.Remove(p); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(400 * time.Millisecond)
		}
	}
	return true
}

func analyzeMarksForce(id string, dur float64, force bool) ([]Mark, float64, error) {
	if force && segOK() {
		gapForgetAnalysis(id)
		res, err := silencePoints(id)
		if err == nil && dur > 60 && res.Dur < dur-30 && audioForget(id) { // 소리가 짧음 = 받다 끊김 → 다시 받아서
			logf("곡 구간 %s: 받아 둔 소리가 %.0f초로 영상(%.0f초)보다 짧아 다시 받음", id, res.Dur, dur)
			gapForgetAnalysis(id)
			res, err = silencePoints(id)
		}
		if err != nil {
			return nil, 0, err
		}
		logf("곡 구간 %s: 처음부터 다시 나눔", id)
		return gapMarksFresh(id, res.Points, res.Dur), res.Dur, nil
	}
	stale := force || (segOK() && silStale(id)) // 예전 방식으로 나눈 곡 → 새 방식으로 다시 (PC)
	if m, ok := marksGet(id); ok && marksComplete(id, m, dur) && !stale {
		return m, 0, nil
	}
	res, err := silencePoints(id)
	if err != nil {
		return nil, 0, err
	}
	if stale {
		logf("곡 구간 %s: 새 방식(v%d)으로 다시 나눔", id, silenceVer)
		return gapMarksFresh(id, res.Points, res.Dur), res.Dur, nil
	}
	if m, ok := marksGet(id); ok && marksComplete(id, m, res.Dur) { // 기다리는 동안 다른 쪽이 끝냈으면
		return m, res.Dur, nil
	}
	return gapMarks(id, res.Points, res.Dur), res.Dur, nil
}

// 곡 사이 시각들(분석) → 곡 구간: 분석한 경계가 뼈대, 제목은 시간표(챕터·설명란·댓글)·찾아 둔 제목에서 (mergeMarks),
// 남은 빈 곡은 시각 없는 목록이 곡 수와 맞을 때만. 제목 없는 곡은 화면에 '곡 정보 없음' → AI(PC)·다음 다시 보기로 채워 감
// 이 영상의 곡 사이를 음악 특징까지 보고 찾았는지 (sil.json 의 버전)
func gapMusicUsed(id string) bool {
	b, err := os.ReadFile(silenceFile(id))
	if err != nil {
		return false
	}
	var r silenceResult
	return json.Unmarshal(b, &r) == nil && r.V >= 4
}

func gapMarks(id string, points []float64, dur float64) []Mark {
	return gapMarksOpt(id, points, dur, false)
}

// 다시 나눔: 예전에 알던 곡 중 새 경계(20초 안)에 붙지 않는 것은 버림 — 예전 방식이 한 곡을 둘로 잘랐던 자리에
// 붙은 제목이 경계를 되살리지 않게. 시간표(챕터·설명란·댓글)는 trackSources 에서 다시 들어옴
func gapMarksFresh(id string, points []float64, dur float64) []Mark {
	return gapMarksOpt(id, points, dur, true)
}

func gapMarksOpt(id string, points []float64, dur float64, fresh bool) []Mark {
	defer marksDonePut(id, dur)
	if segOK() {
		defer func() { go songIDKick(id) }() // 제목 없는 곡이 남으면 AI(있으면)로 가사 찾기 (PC)
	}
	m := buildMarksOpt(id, points, dur, fresh)
	if len(m) > 0 {
		m[0].V = silenceVer
		if !segOK() && !gapMusicUsed(id) {
			m[0].V = silenceVerPhone // 폰이 크기만 잰 것
		}
	}
	marksPut(id, m)
	logf("곡 구간 %s: 분석 %d곡 (제목 %d곡, 영상 %.0f초)", id, len(m), titledCount(m), dur)
	return m
}

// 영상 정보에서 찾은 제목 재료 (폰이 조금씩 분석해 자주 물어도 유튜브에는 10분에 한 번)
type trackSrc struct {
	timed  []Mark
	titles []string
	music  []ytMusic
	at     time.Time
	chap   bool // timed 가 유튜브 챕터 (믿을 만함)
}

var trackSrcCache sync.Map

func trackSourcesCached(id string, dur float64) trackSrc {
	if v, ok := trackSrcCache.Load(id); ok && time.Since(v.(trackSrc).at) < 10*time.Minute {
		return v.(trackSrc)
	}
	ts := trackSrc{at: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if in, err := ytVideoInfoX(ctx, id); err == nil {
		var from string
		ts.timed, ts.titles, from = trackSources(ctx, in, dur)
		ts.chap = from == "챕터"
		ts.music = in.Music
	}
	trackSrcCache.Store(id, ts)
	return ts
}

// 분석한 경계 + 전에 알던 제목·시간표 → 곡 구간 (저장은 부르는 쪽이)
func buildMarks(id string, points []float64, dur float64) []Mark {
	return buildMarksOpt(id, points, dur, false)
}

func buildMarksOpt(id string, points []float64, dur float64, fresh bool) []Mark {
	var titled []Mark
	if m, ok := marksGet(id); ok { // 전에 알던 제목(시간표·AI·동기화로 받은 것)
		for _, x := range m {
			if fresh && x.T > 0 {
				near := false
				for _, p := range points {
					if math.Abs(p-x.T) <= 20 {
						near = true
						break
					}
				}
				if !near {
					continue
				}
			}
			titled = append(titled, x)
		}
	}
	ts := trackSourcesCached(id, dur)
	titled = append(titled, ts.timed...)
	// 챕터가 앞쪽만 나눈 영상: 마지막 챕터 시작까지는 챕터를 그대로 믿고(그 안을 더 자르지 않음),
	// 분석한 경계는 마지막 챕터 시작 뒤 것만 씀 — 마지막 챕터의 곡이 어디서 끝나는지부터 찾음
	// (12-20 사용자: "마지막 챕터부터 하는게 맞나? 아니면 그 이후가 맞나?")
	if ts.chap && len(ts.timed) >= 2 {
		last := 0.0
		for _, m := range ts.timed {
			last = math.Max(last, m.T)
		}
		var keep []float64
		for _, p := range points {
			if p > last+20 {
				keep = append(keep, p)
			}
		}
		points = keep
	}
	return untimedTitles(mergeMarks(points, titled), ts.titles, ts.music)
}

func marksReply(w http.ResponseWriter, m []Mark, dur float64) {
	pts := []float64{}
	if len(m) < 2 {
		m = []Mark{}
	} else {
		for _, x := range m[1:] {
			pts = append(pts, x.T)
		}
	}
	writeJSON(w, map[string]any{"marks": m, "points": pts, "dur": dur})
}

func registerSilence(mux *http.ServeMux) {
	// GET /api/silence?id= → {marks:[{t,title}], points:[다음 곡 시작], dur}
	//   폰: 아는 것만. 모르면 {need:"levels"} → 앱이 소리를 재서 /api/silence/levels 로
	mux.HandleFunc("/api/silence", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		want, _ := strconv.ParseFloat(r.URL.Query().Get("dur"), 64)
		force := r.URL.Query().Get("force") == "1" // 다시 찾기 (TubeDeck 메뉴·곡 목록) — 아는 구간이 있어도 처음부터
		if !segOK() {
			m, ok := marksGet(id)
			if force { // 폰: 앱이 처음부터 다시 잼
				ok = false
				gapForgetAnalysis(id)
			}
			if ok && want > 120 { // 예전 판이 끝까지 못 잰 채 '다 찾음'으로 남긴 것 (잰 길이가 영상보다 1분 넘게 짧음) → 다시 잼
				if bb, err := os.ReadFile(silenceFile(id)); err == nil {
					var sr silenceResult
					if json.Unmarshal(bb, &sr) == nil && sr.Dur > 0 && sr.Dur < want-60 {
						logf("곡 구간 %s: 전에 %.0f초까지만 잼 (영상 %.0f초) → 다시", id, sr.Dur, want)
						ok = false
						gapForgetAnalysis(id)
					}
				}
			}
			if v := markVer(m); ok && v >= 2 && v < silenceVerPhone { // 폰이 v2(곡 사이를 많이 놓침)로 나눈 것 → 앱이 다시 재게
				ok = false
				logf("곡 구간 %s: v%d 로 나눈 것이라 다시 잼", id, v)
			}
			if ok && marksComplete(id, m, want) {
				if hasUntitled(m) && titleRecheckDue(id) { // 폰도 하루 한 번 제목 다시 보기 (설명란·댓글·음악 칸)
					go titleRecheck(id, want)
				}
				marksReply(w, m, 0)
				return
			}
			if len(m) < 2 {
				m = []Mark{}
			}
			writeJSON(w, map[string]any{"marks": m, "points": []float64{}, "need": "levels", "ft": featFile(id)}) // ft: 앱이 음악 특징도 재서 남길 곳 (v4)
			return
		}
		m, dur, err := analyzeMarksForce(id, want, force) // force: 처음부터 (소리를 다시 풀고, 짧으면 다시 받음)
		if err == nil && hasUntitled(m) && titleRecheckDue(id) { // 빈 곡이 있으면 하루 한 번 제목 다시 보기
			go titleRecheck(id, want)
		}
		if err == nil && hasUntitled(m) {
			go songIDKick(id)
		}
		if err != nil {
			logf("곡 사이 찾기 %s: %v", id, err)
			http.Error(w, err.Error(), 502)
			return
		}
		marksReply(w, m, dur)
	})
	// 이미 아는 곡 구간만 (분석은 하지 않음) — TubeDeck 이 영상을 열 때 물어봄 → {marks, done}
	mux.HandleFunc("/api/marks", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		m, ok := marksGet(id)
		if !ok || len(m) < 2 {
			m = []Mark{}
		}
		writeJSON(w, map[string]any{"marks": m, "done": ok && marksComplete(id, m, 0), "old": silStale(id)})
	})
	// 폰: 분석할 소리 파일 (받기가 끝날 때까지 기다림, 긴 영상이라 15분까지) → {path}
	mux.HandleFunc("/api/silence/src", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		j := startAudio(id)
		select {
		case <-j.done:
		case <-time.After(15 * time.Minute):
			jsonErr(w, 504, "소리를 받는 데 너무 오래 걸려요")
			return
		case <-r.Context().Done():
			return
		}
		if j.err != nil || !fileExists(j.path) {
			jsonErr(w, 502, "소리 파일이 없어요")
			return
		}
		writeJSON(w, map[string]any{"path": j.path, "ft": featFile(id)})
	})
	// 폰 앱이 잰 0.1초마다 크기(dB, 정수, 쉼표로) → PC 와 같은 방식(findSongGaps)으로 곡 사이 → 곡 구간 저장
	// POST /api/silence/levels?id=  {"step":0.1, "db":"-30,-31,…"}
	mux.HandleFunc("/api/silence/levels", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		var b struct {
			Step    float64 `json:"step"`
			DB      string  `json:"db"`
			Partial bool    `json:"partial"` // 폰 앱이 아직 푸는 중: 지금까지 푼 앞부분만 (임시, 저장 안 함)
			Want    float64 `json:"want"`    // 영상 길이 — 이보다 1분 넘게 짧으면 끝까지 못 푼 것: 임시로만
		}
		if r.Method != http.MethodPost || !reVideoID.MatchString(id) || json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&b) != nil || b.Step < 0.05 || b.Step > 1 {
			http.Error(w, "bad", 400)
			return
		}
		var db []float64
		for _, f := range strings.Split(b.DB, ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
			if err != nil {
				continue
			}
			db = append(db, v)
		}
		if len(db) < 100 {
			http.Error(w, "too short", 400)
			return
		}
		dur := float64(len(db)) * b.Step
		pts := findSongGaps(db, b.Step)
		if !b.Partial && b.Want > 120 && dur < b.Want-60 { // 끝까지 못 푼 것을 '다 찾음'으로 남기지 않음 (12-20 안드로이드 5시간 영상이 1시간 반에서 멈춤)
			logf("곡 구간 %s: 폰이 %.0f초만 잼 (영상 %.0f초) → 임시로만", id, dur, b.Want)
			b.Partial = true
		}
		if b.Partial { // 끝부분 1분은 조용한 곳이 잘렸을 수 있어 빼고, 임시 목록만 돌려줌
			var keep []float64
			for _, p := range pts {
				if p < dur-60 {
					keep = append(keep, p)
				}
			}
			m := buildMarks(id, keep, 0)
			writeJSON(w, map[string]any{"marks": m, "partial": true, "upto": dur})
			return
		}
		ver := silenceVerPhone
		if ft := loadFeat(id); ft != nil && b.Step == 0.1 { // 앱이 음악 특징도 남겼으면 PC 와 같은 v4
			pts = findSongGapsM(db, b.Step, musicNovOf(ft, db, b.Step))
			ver = silenceVer
		}
		os.MkdirAll(filepath.Dir(silenceFile(id)), 0755)
		saveLevels(id, db)
		if bb, err := json.Marshal(silenceResult{Points: pts, Dur: dur, V: ver}); err == nil {
			os.WriteFile(silenceFile(id), bb, 0644)
		}
		marksReply(w, gapMarks(id, pts, dur), dur)
	})
}
