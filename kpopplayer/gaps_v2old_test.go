package main

import (
	"math"
	"sort"
)

func findSongGapsV2(db []float64, step float64) []float64 {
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
	maxMean := dm + louder // 보통 곡 사이보다 이만큼 넘게 시끄러우면 곡 안의 쉼
	// 3) 30초 안 겹침
	var keep []cand
	for _, c := range cs {
		if c.len+1e-9 < minLen || c.mean > maxMean {
			continue
		}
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
