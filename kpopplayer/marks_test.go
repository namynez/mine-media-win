package main

import "testing"

func TestDescMarks(t *testing.T) {
	d := "오늘의 플레이리스트 🎧\n\n00:00 아이유 - 밤편지\n03:45 IU - 좋은 날\n[07:58] 3. 너의 의미\n1:02:03 마지막 곡 (Live)\n\n#playlist 구독 좋아요"
	m := descTimedMarks(d, 4000)
	t.Logf("%+v", m)
	if len(m) != 4 || m[2].T != 478 || m[2].Title != "너의 의미" || m[3].T != 3723 {
		t.Fatal("시간표")
	}
	if descTimedMarks("하이라이트 1:20\n좋은 부분 2:30", 0) != nil {
		t.Fatal("두 줄은 안 됨")
	}
	m = descTimedMarks("1:10 첫 곡\n4:00 둘째\n7:30 셋째", 0)
	if m[0].T != 0 || m[0].Title != "" || m[1].Title != "첫 곡" {
		t.Fatalf("앞 인트로 %+v", m)
	}
	ts := descTitles("Tracklist\n1. 봄날\n2) 밤편지\n3 - Love wins all\n\nfollow me 5. x")
	t.Logf("%q", ts)
	if len(ts) != 3 || ts[2] != "Love wins all" {
		t.Fatal("번호 목록")
	}
}
