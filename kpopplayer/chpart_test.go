package main

import "testing"

func TestChaptersPartial(t *testing.T) {
	ch := func(st ...float64) []ytChapter {
		var c []ytChapter
		for _, s := range st {
			c = append(c, ytChapter{Start: s})
		}
		return c
	}
	cases := []struct {
		c    []ytChapter
		dur  float64
		want bool
	}{
		{ch(0, 200, 410, 640), 17000, true},     // 4곡만 나누고 나머지 4시간
		{ch(0, 200, 410, 640), 860, false},      // 다 나눔
		{ch(0, 240, 480, 720, 960), 1500, false}, // 마지막 9분 (10분 안 넘음)
		{ch(0, 60), 3000, true},
	}
	for i, c := range cases {
		if got := chaptersPartial(c.c, c.dur); got != c.want {
			t.Errorf("%d: %v, want %v", i, got, c.want)
		}
	}
}
