package main

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

// 가짜 메들리: 곡 n개, 곡 사이 쉼, 곡 안 쉼(함정) → 찾은 경계가 진짜 곡 사이와 맞는지
type fakeSong struct {
	len    float64
	pauses [][3]float64 // 곡 안 쉼: 시작(곡 안에서), 길이, 크기 dB
}

func fakeMedley(r *rand.Rand, songs []fakeSong, gap func(i int) (float64, float64)) ([]float64, []float64) {
	var db, truth []float64
	put := func(sec, lv, noise float64) {
		for k := 0; k < int(math.Round(sec*10)); k++ {
			db = append(db, lv+(r.Float64()*2-1)*noise)
		}
	}
	for i, s := range songs {
		if i > 0 {
			g, lv := gap(i)
			put(g, lv, 2)
			truth = append(truth, float64(len(db))*0.1)
		}
		at := 0.0
		for _, p := range s.pauses {
			put(p[0]-at, -16, 5)
			put(p[1], p[2], 2)
			at = p[0] + p[1]
		}
		put(s.len-at, -16, 5)
	}
	return db, truth
}

func gapScore(found, truth []float64) (hit, extra, miss int) {
	used := map[int]bool{}
	for _, f := range found {
		ok := false
		for i, t := range truth {
			if !used[i] && math.Abs(f-t) < 3 {
				used[i], ok = true, true
				break
			}
		}
		if ok {
			hit++
		} else {
			extra++
		}
	}
	return hit, extra, len(truth) - hit
}

func TestGapsV2(t *testing.T) {
	r := rand.New(rand.NewSource(41))
	mk := func(n int, trap func(i int) [][3]float64) []fakeSong {
		var ss []fakeSong
		for i := 0; i < n; i++ {
			ss = append(ss, fakeSong{len: 150 + r.Float64()*130, pauses: trap(i)})
		}
		return ss
	}
	none := func(int) [][3]float64 { return nil }
	traps := func(i int) [][3]float64 { // 3곡마다 곡 가운데 1.0~1.4초 쉼(-48dB), 7곡마다 0.8초 깊은 쉼(-60dB)
		var p [][3]float64
		if i%3 == 1 {
			p = append(p, [3]float64{70, 1.0 + r.Float64()*0.4, -48})
		}
		if i%7 == 3 {
			p = append(p, [3]float64{120, 0.8, -60})
		}
		return p
	}
	regGap := func(int) (float64, float64) { return 1.8 + r.Float64()*0.4, -65 }
	irrGap := func(int) (float64, float64) { return 0.9 + r.Float64()*3, -55 - r.Float64()*15 }
	cases := []struct {
		name  string
		songs []fakeSong
		gap   func(int) (float64, float64)
	}{
		{"고른 쉼·함정 없음 30곡", mk(30, none), regGap},
		{"고른 쉼·곡 안 쉼 30곡", mk(30, traps), regGap},
		{"들쭉날쭉 쉼·곡 안 쉼 30곡", mk(30, traps), irrGap},
		{"발라드: 짧고 흐린 곡 사이 75곡", mk(75, func(i int) [][3]float64 { // 가끔 곡 안 쉼
			if i%5 == 2 {
				return [][3]float64{{100, 0.9 + r.Float64()*0.6, -50}}
			}
			return nil
		}), func(int) (float64, float64) {
			if r.Float64() < 0.3 { // 30% 는 길고 조용한 곡 사이
				return 2.5 + r.Float64()*2, -66
			}
			return 0.7 + r.Float64()*0.8, -42 - r.Float64()*10
		}},
		{"짧은 곡 메들리(60~90초) 40곡", func() []fakeSong {
			var ss []fakeSong
			for i := 0; i < 40; i++ {
				ss = append(ss, fakeSong{len: 60 + r.Float64()*30})
			}
			return ss
		}(), regGap},
	}
	for _, c := range cases {
		db, truth := fakeMedley(r, c.songs, c.gap)
		h1, e1, m1 := gapScore(findSongGapsV1(db, 0.1), truth)
		t.Logf("  v1: 맞음 %d · 잘못 나눔 %d · 놓침 %d", h1, e1, m1)
		h2, e2, m2 := gapScore(findSongGapsV2(db, 0.1), truth)
		t.Logf("  v2: 맞음 %d · 잘못 나눔 %d · 놓침 %d", h2, e2, m2)
		h, e, m := gapScore(findSongGaps(db, 0.1), truth)
		t.Logf("%-28s 진짜 %d · 맞음 %d · 잘못 나눔 %d · 놓침 %d", c.name, len(truth), h, e, m)
		if e+m > e1+m1 || (!strings.HasPrefix(c.name, "들쭉") && !strings.HasPrefix(c.name, "발라드") && e+m > 0) {
			t.Errorf("%s: 잘못 나눔 %d, 놓침 %d (예전 잘못 나눔 %d)", c.name, e, m, e1)
		}
	}
}
