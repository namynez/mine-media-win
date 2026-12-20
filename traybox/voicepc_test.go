package main

import (
	"strings"
	"testing"
)

func TestVoicePCDetect(t *testing.T) {
	voiceCfgDirForTest(t)
	yes := []string{"PC 소리 30", "컴퓨터 소리 키워 줘", "음소거 해 줘", "음소거 해제", "화면 꺼 줘", "PC 잠가 줘", "다크 모드 켜 줘", "라이트 모드", "밝기 50",
		"와이파이 꺼 줘", "블루투스 켜", "비행기 모드 켜", "다음 화면", "왼쪽 화면으로", "2번 화면", "새 화면 만들어", "작업 보기", "아까대로 돌려 줘", "PC 상태 알려 줘"}
	for _, s := range yes {
		if ok, _, _, _ := voicePC(s); !ok {
			t.Errorf("PC 명령이어야 함: %q", s)
		}
	}
	no := []string{"아이유 노래 틀어 줘", "소리 키워", "다음 곡", "메모장 열어 줘", "블루투스 이어폰 연결해 줘", "와이파이 집에 연결해", "오늘 날씨 알려 줘", "점심 뭐 먹지"}
	for _, s := range no {
		if ok, _, _, _ := voicePC(s); ok {
			t.Errorf("PC 명령이 아님: %q", s)
		}
	}
}

func TestVoiceConfirm(t *testing.T) {
	voiceCfgDirForTest(t)
	ok, m, s, err := voicePC("컴퓨터 꺼 줘")
	if !ok || err != nil || !strings.Contains(m, "정말 PC 를 끌까요") || !askAfterSpeak.Load() {
		t.Fatal(ok, m, s, err)
	}
	askAfterSpeak.Store(false)
	if h, m, _, _ := voiceAnswer("아니요"); !h || !strings.Contains(m, "취소") {
		t.Error("아니요 → 취소", h, m)
	}
	voicePC("재부팅 해 줘")
	if h, _, _, _ := voiceAnswer("오늘 날씨 알려 줘"); h {
		t.Error("다른 말은 보통 명령으로")
	}
	ran := false
	voiceAsk("시험할까요", func() (string, string, error) { ran = true; return "했어요", "", nil })
	if h, m, _, _ := voiceAnswer("네."); !h || !ran || m != "했어요" {
		t.Error("네 → 실행", h, m)
	}
	if h, _, _, _ := voiceAnswer("네"); h {
		t.Error("한 번만")
	}
}
