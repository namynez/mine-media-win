package main

// 자동 복사 (tools/sync_gaps.py) — 원본은 kpopplayer/silence.go. 여기서 고치지 말 것.

import (
	"math"
	"sort"
)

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
