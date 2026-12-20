package main

import (
	"os"
	"sort"
	"strings"
	"testing"
)

func TestRealDist(t *testing.T) {
	for _, f := range strings.Split(os.Getenv("LV"), ",") {
		if f == "" {
			t.Skip()
		}
		b, _ := os.ReadFile(f)
		db := make([]float64, len(b))
		for i, v := range b {
			db[i] = float64(int8(v))
		}
		total := float64(len(db)) / 10
		t.Logf("%s", f[strings.LastIndex(f, "/")+1:])
		for _, v := range []struct {
			n string
			p []float64
		}{{"v1", findSongGapsV1(db, 0.1)}, {"v2", findSongGapsV2(db, 0.1)}, {"v3", findSongGaps(db, 0.1)}} {
			var sl []float64
			prev := 0.0
			for _, p := range append(append([]float64{}, v.p...), total) {
				sl = append(sl, p-prev)
				prev = p
			}
			s := append([]float64(nil), sl...)
			sort.Float64s(s)
			short, long := 0, 0
			for _, l := range sl {
				if l < 120 {
					short++
				}
				if l > 420 {
					long++
				}
			}
			t.Logf("  %s %3d곡 · 중앙 %3.0f초 · 2분 미만 %2d곡 · 7분 넘음 %2d곡 · 가장 긴 것 %.0f초", v.n, len(sl), s[len(s)/2], short, long, s[len(s)-1])
		}
	}
}
