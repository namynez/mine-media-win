package main

import (
	"encoding/json"
	"testing"
)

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

func TestCommentTracks(t *testing.T) {
	js := `{"onResponseReceivedEndpoints":[{"reloadContinuationItemsCommand":{"continuationItems":[
	 {"commentThreadRenderer":{"commentViewModel":{"commentViewModel":{"commentKey":"k1"}}}},
	 {"commentThreadRenderer":{"commentViewModel":{"commentViewModel":{"commentKey":"k2","pinnedText":"고정됨"}}}}]}}],
	 "frameworkUpdates":{"entityBatchUpdate":{"mutations":[
	  {"payload":{"commentEntityPayload":{"key":"k1","properties":{"content":{"content":"노래 좋네요 3:20 여기 최고"}},"author":{"isCreator":false}}}},
	  {"payload":{"commentEntityPayload":{"key":"k2","properties":{"content":{"content":"Tracklist\n0:00 Intro\n2:10 첫 곡\n5:45 둘째 곡\n9:30 셋째 곡"}},"author":{"isCreator":true}}}}]}}}`
	var j map[string]any
	if err := json.Unmarshal([]byte(js), &j); err != nil {
		t.Fatal(err)
	}
	cs := parseYTComments(j)
	if len(cs) != 2 || !cs[0].Pinned {
		t.Fatalf("고정 댓글이 먼저 %+v", cs)
	}
	m := descTimedMarks(cs[0].Text, 0)
	t.Logf("%+v", m)
	if len(m) != 4 || m[2].Title != "둘째 곡" || m[2].T != 345 {
		t.Fatal("댓글 시간표")
	}
}

func TestPartialTimed(t *testing.T) {
	m := descTimedMarks("0:00 첫\n3:30 둘\n2:00:33 이 지금\u20282:03:29 하루 끝\n2:07:00 넷", 0)
	t.Logf("%+v", m)
	if len(m) != 5 || m[2].Title != "이 지금" || m[3].T != 7409 || m[3].Title != "하루 끝" {
		t.Fatal("U+2028 줄 나누기")
	}
	// 분석 경계가 뼈대: 시간표 시각이 20초 안이면 그 경계에 제목, 멀면(조용함 없이 이어짐) 시간표 시각을 경계로
	got := mergeMarks([]float64{205, 430, 650, 900}, []Mark{{T: 0, Title: "a"}, {T: 200, Title: "b"}, {T: 400, Title: "c"}, {T: 655, Title: "d"}})
	t.Logf("%+v", got)
	want := []Mark{{T: 0, Title: "a"}, {T: 205, Title: "b"}, {T: 400, Title: "c"}, {T: 430, Title: ""}, {T: 650, Title: "d"}, {T: 900, Title: ""}}
	if len(got) != len(want) {
		t.Fatal("개수")
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %+v", i, got[i])
		}
	}
	if !betterMarks([]Mark{{T: 0, Title: "a"}, {T: 10, Title: ""}}, []Mark{{T: 0, Title: ""}, {T: 10, Title: ""}, {T: 20, Title: ""}}) {
		t.Fatal("제목이 많은 쪽이 나음")
	}
}
