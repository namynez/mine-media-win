package main

import (
	"math"
	"sort"
)

func findSongGapsV1(db []float64, step float64) []float64 {
	n := len(db)
	if n == 0 {
		return nil
	}
	total := float64(n) * step
	s := append([]float64(nil), db...)
	sort.Float64s(s)
	med := s[n/2]
	th := math.Max(-62, math.Min(-30, med-22))
	type cand struct{ start, end, score float64 }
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
				cs = append(cs, cand{st, en, (en - st) + (th-mean)/10})
			}
		}
		i = j
	}
	sort.Slice(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	var keep []cand
	for _, c := range cs {
		ok := true
		for _, k := range keep {
			if math.Abs(c.end-k.end) < 30 {
				ok = false
				break
			}
		}
		if ok {
			keep = append(keep, c)
		}
	}
	var pts []float64
	for _, k := range keep {
		p := k.end - 0.2 // 다음 곡 첫소리 바로 앞
		if p < k.start {
			p = k.start
		}
		pts = append(pts, math.Round(p*10)/10)
	}
	sort.Float64s(pts)
	return pts
}
