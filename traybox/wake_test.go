package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestWakeMatch(t *testing.T) {
	yes := []struct{ in, rest string }{
		{"마인아", ""}, {"마인아.", ""}, {"마이나!", ""}, {"마인 아", ""}, {"야 마인아", ""},
		{"마인아, 오늘 날씨 알려 줘.", "오늘 날씨 알려 줘"},
		{"마이나 다음 곡", "다음 곡"},
		{"마인아 아이유 노래 틀어 줘", "아이유 노래 틀어 줘"},
		{"마인야 메모장 열어", "메모장 열어"},
	}
	for _, c := range yes {
		ok, rest := wakeMatch(c.in, "마인아")
		if !ok || rest != c.rest {
			t.Errorf("%q → %v %q (기대 %q)", c.in, ok, rest, c.rest)
		}
	}
	for _, in := range []string{"마음이 아파", "오늘 날씨 알려 줘", "만나서 반가워", "시청해 주셔서 감사합니다", "미나리 사 와", "마일리지"} {
		if ok, rest := wakeMatch(in, "마인아"); ok {
			t.Errorf("%q 는 이름이 아님 (%q)", in, rest)
		}
	}
	if ok, rest := wakeMatch("자비스 불 꺼 줘", "자비스"); !ok || rest != "불 꺼 줘" {
		t.Error(ok, rest)
	}
}

func tone(amp float64, ms int) []byte {
	n := 16 * ms
	b := make([]byte, n*2)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(int16(amp*math.Sin(float64(i)*0.3))))
	}
	return b
}

func TestWakeSeg(t *testing.T) {
	var w wakeSeg
	feed := func(amp float64, n int) (segs []int) {
		for i := 0; i < n; i++ {
			if p := w.push(tone(amp, 100)); p != nil {
				segs = append(segs, len(p)/3200)
			}
		}
		return
	}
	feed(50, 20)                          // 조용
	if s := feed(5000, 12); len(s) != 0 { // 1.2초 말
		t.Fatal(s)
	}
	s := feed(50, 8)
	if len(s) != 1 || s[0] < 12 || s[0] > 20 {
		t.Fatalf("말 덩어리 하나: %v", s)
	}
	if s := feed(5000, 2); len(s) != 0 {
		t.Fatal(s)
	}
	if s := feed(50, 8); len(s) != 0 { // 0.2초는 너무 짧음
		t.Fatalf("짧은 소리는 버림: %v", s)
	}
	feed(5000, 90) // 9초 음악
	if s := feed(50, 8); len(s) != 0 {
		t.Fatalf("긴 소리는 버림: %v", s)
	}
	feed(4000, 15)
	if s := feed(50, 8); len(s) != 1 {
		t.Fatalf("음악 뒤 말: %v", s)
	}
}
