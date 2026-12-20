package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// AUDIO=a.webm,b.webm go test -run TestMusicReal -v -timeout 30m
func TestMusicReal(t *testing.T) {
	fs := os.Getenv("AUDIO")
	if fs == "" {
		t.Skip()
	}
	known := map[string][][2]string{ // 받아 적기로 확인한 곳
		"rzhC4guqgU8": {{"1:03:02", "같은 곡"}, {"1:01:58", "같은 곡"}},
		"-qzSz2NqFyk": {{"1:33:10", "새 곡"}, {"3:00:21", "새 곡(아마)"}},
	}
	for _, f := range strings.Split(fs, ",") {
		t0 := time.Now()
		db, ft, err := analyzeAudio("ffmpeg", f)
		if err != nil {
			t.Fatal(err)
		}
		id := strings.TrimSuffix(f[strings.LastIndex(f, "/")+1:], ".webm")
		t.Logf("%s: 풀기 %.0f초 · 크기 %d칸 · 특징 %d칸", id, time.Since(t0).Seconds(), len(db), len(ft.chroma))
		mv := musicNovOf(ft, db, 0.1)

		total := float64(len(db)) / 10
		v3, v4 := findSongGaps(db, 0.1), findSongGapsM(db, 0.1, mv)
		dist := func(p []float64) string {
			var sl []float64
			prev := 0.0
			for _, x := range append(append([]float64{}, p...), total) {
				sl = append(sl, x-prev)
				prev = x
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
			return fmt.Sprintf("%d곡 · 중앙 %.0f초 · 2분 미만 %d · 7분 넘음 %d", len(sl), s[len(s)/2], short, long)
		}
		t.Logf("  v3 %s", dist(v3))
		t.Logf("  v4 %s", dist(v4))
		near := func(a []float64, x float64) bool {
			for _, y := range a {
				if y-x < 4 && x-y < 4 {
					return true
				}
			}
			return false
		}
		for _, k := range known[id] {
			var h, m, s int
			fmt.Sscanf(k[0], "%d:%d:%d", &h, &m, &s)
			x := float64(h*3600 + m*60 + s)
			c, sc := mv.at(x)
			t.Logf("  %s (%s): v3 %v · v4 %v · 조성 %.2f 합 %.1f 반복 %.3f", k[0], k[1], near(v3, x), near(v4, x), c, sc, mv.repeat(x))
		}
		var add, del []string
		for _, x := range v4 {
			if !near(v3, x) {
				add = append(add, hhmmss(x))
			}
		}
		for _, x := range v3 {
			if !near(v4, x) {
				del = append(del, hhmmss(x))
			}
		}
		t.Logf("  v4 더함 %v", add)
		t.Logf("  v4 뺌 %v", del)
	}
}
