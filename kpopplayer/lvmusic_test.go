package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

func loadNV(f string) *musicNov {
	b, err := os.ReadFile(f)
	if err != nil || len(b) < 4 {
		return nil
	}
	m := &musicNov{step: 0.5}
	for i := 0; i+1 < len(b); i += 2 {
		m.nc = append(m.nc, float64(b[i])/255)
		m.nm = append(m.nm, float64(b[i+1])/100)
	}
	return m
}

func hhmmss(t float64) string { s := int(t); return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60) }

// LV=a.lv,b.lv NV=a.nv,b.nv go test -run TestRealMusic -v
func TestRealMusic(t *testing.T) {
	lvs, nvs := strings.Split(os.Getenv("LV"), ","), strings.Split(os.Getenv("NV"), ",")
	if lvs[0] == "" {
		t.Skip()
	}
	for i, f := range lvs {
		b, _ := os.ReadFile(f)
		db := make([]float64, len(b))
		for k, v := range b {
			db[k] = float64(int8(v))
		}
		mv := loadNV(nvs[i])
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
			return fmt.Sprintf("%d곡 · 중앙 %.0f초 · 2분 미만 %d · 7분 넘음 %d · 최소 %.0f 최대 %.0f", len(sl), s[len(s)/2], short, long, s[0], s[len(s)-1])
		}
		t.Logf("%s", f[strings.LastIndex(f, "/")+1:])
		t.Logf("  v3 %s", dist(v3))
		t.Logf("  v4 %s", dist(v4))
		near := func(a []float64, x float64) bool {
			for _, y := range a {
				if y-x < 3 && x-y < 3 {
					return true
				}
			}
			return false
		}
		var add, del []string
		for _, x := range v4 {
			if !near(v3, x) {
				c, s := mv.at(x + 0.2)
				add = append(add, fmt.Sprintf("%s(조성 %.2f·합 %.1f)", hhmmss(x), c, s))
			}
		}
		for _, x := range v3 {
			if !near(v4, x) {
				del = append(del, hhmmss(x))
			}
		}
		t.Logf("  v4 에서 더한 경계 %d: %s", len(add), strings.Join(add, " "))
		t.Logf("  v4 에서 뺀 경계 %d: %s", len(del), strings.Join(del, " "))
	}
}
