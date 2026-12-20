package main

import (
	"strings"
	"testing"
)

func TestLearn(t *testing.T) {
	voiceCfgDirForTest(t)
	ans := "소리를 30으로 맞췄어요.\n<<남기기>>{\"say\":[\"소리 삼십으로\"],\"do\":\"pc\",\"target\":\"{\\\"tool\\\":\\\"pc_sound\\\",\\\"args\\\":{\\\"action\\\":\\\"set\\\",\\\"value\\\":30,\\\"confirmed\\\":true}}\"}<</남기기>>"
	clean, p := learnSplit(ans)
	if clean != "소리를 30으로 맞췄어요." || p == nil || p.Do != "pc" {
		t.Fatalf("%q %+v", clean, p)
	}
	m, s := learnOffer(clean, clean, p, "볼륨 30으로 해 줘")
	if !strings.Contains(m, "다음부터 바로") || !strings.Contains(s, "남겨 둘까요") {
		t.Fatal(m, s)
	}
	ok, msg, _, err := voiceAnswer("네")
	if !ok || err != nil || !strings.Contains(msg, "남겨 뒀어요") {
		t.Fatal(ok, msg, err)
	}
	cmds := voiceUser().Commands
	c, _ := findMyCmd("볼륨 30으로 해 줘", cmds)
	if c == nil || c.Do != "pc" {
		t.Fatalf("저장 안 됨 %+v", cmds[:1])
	}
	if tool, args, _ := pcTarget(c.Target); tool != "pc_sound" || args["confirmed"] != nil {
		t.Fatal(tool, args)
	}
	// 같은 말은 다시 제안하지 않음
	if _, err := learnCheck(p, "볼륨 30으로 해 줘"); err == nil {
		t.Fatal("겹침")
	}
	// 관리자 도구·깨진 줄은 버림
	if _, err := learnCheck(&learnProp{Say: []string{"고쳐"}, Do: "pc", Target: `{"tool":"pc_admin","args":{}}`}, "고쳐"); err == nil {
		t.Fatal("pc_admin")
	}
	if c, p := learnSplit("그냥 대답 <<남기기>>{깨짐<</남기기>>"); c != "그냥 대답" || p != nil {
		t.Fatal(c, p)
	}
}

func TestClaudeForced(t *testing.T) {
	for in, want := range map[string]string{
		"클로드, 소리 30으로 해 줘":  "소리 30으로 해 줘",
		"클로드야 탭 닫아":         "탭 닫아",
		"클로드한테 물어봐 내일 날씨":   "내일 날씨",
		"Claude 노트북 밝기 낮춰":  "노트북 밝기 낮춰",
		"소리 30으로, 클로드가 해 줘": "소리 30으로",
		"탭 닫아 클로이드":         "탭 닫아",
	} {
		if got, ok := claudeForced(in); !ok || got != want {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"탭 닫아", "클로드", "클라우드에 올려 줘", "아이유 틀어 줘"} {
		if got, ok := claudeForced(in); ok {
			t.Errorf("%q 는 아님 → %q", in, got)
		}
	}
}
