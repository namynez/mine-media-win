package main

import "testing"

func TestParseVoice(t *testing.T) {
	cases := []struct{ in, kind, arg string }{
		{"아이유 노래 틀어 줘.", "music", "아이유"},
		{"아이유 노래를 틀어줘", "music", "아이유"},
		{"아이유의 좋은날 틀어 주세요", "music", "아이유 좋은날"},
		{"뉴진스 하입보이 들려줘", "music", "뉴진스 하입보이"},
		{"BTS 다이너마이트 재생해 줘", "music", "BTS 다이너마이트"},
		{"멜론 차트 틀어 줘", "chart", ""},
		{"요즘 노래 좀 틀어줘", "chart", ""},
		{"드라이브 리스트 틀어 줘", "list", "드라이브"},
		{"내 리스트 틀어줘", "list", ""},
		{"음악 틀어 줘", "play", ""},
		{"노래 좀 틀어줘", "play", ""},
		{"다음 곡", "next", ""},
		{"다음 노래로 넘겨 줘", "next", ""},
		{"이전 곡으로", "prev", ""},
		{"멈춰", "pause", ""},
		{"음악 꺼 줘", "pause", ""},
		{"일시정지", "pause", ""},
		{"다시 틀어 줘", "play", ""},
		{"소리 좀 키워 줘", "volup", ""},
		{"볼륨 줄여", "voldown", ""},
		{"볼륨 30", "volset", ""},
		{"소리 50으로 해 줘", "volset", ""},
		{"메모장 열어 줘", "open", "메모장"},
		{"메모장을 열어줘.", "open", "메모장"},
		{"크롬 켜 줘", "open", "크롬"},
		{"카카오톡 실행해 줘", "open", "카카오톡"},
		{"다운로드 폴더 열어", "open", "다운로드 폴더"},
		{"작업 폴더 좀 열어 줘", "open", "작업 폴더"},
		{"음악 켜 줘", "play", ""},
		{"오늘 날씨 알려 줘", "weather", ""},
		{"내일 부산 날씨 어때?", "weather", "부산"},
		{"서울 강남구 날씨", "weather", "서울 강남구"},
		{"점심 메뉴 추천해 줘", "unknown", "점심 메뉴 추천해 줘"},
	}
	for _, c := range cases {
		g := parseVoice(c.in)
		if g.Kind != c.kind || (c.arg != "" && g.Arg != c.arg) {
			t.Errorf("%q → %s %q (기대 %s %q)", c.in, g.Kind, g.Arg, c.kind, c.arg)
		}
	}
}

func TestMatchStartApp(t *testing.T) {
	l := []startApp{{"카카오톡", "a"}, {"카카오톡 제거", "b"}, {"Google Chrome", "c"}, {"Visual Studio Code", "d"}, {"Spotify", "e"}}
	for in, want := range map[string]string{"카카오톡": "a", "카카오": "a", "visualstudio": "d", "spotify": "e"} {
		g, ok := matchStartApp(in, l)
		if !ok || g.AppID != want {
			t.Errorf("%s → %v %v", in, g, ok)
		}
	}
	if _, ok := matchStartApp("없는앱", l); ok {
		t.Error("없는앱")
	}
}

func TestParseHotkey(t *testing.T) {
	for in, want := range map[string]string{"Ctrl+Alt+M": "Ctrl+Alt+M", "ctrl + shift + f9": "Ctrl+Shift+F9", "Win+Alt+v": "Win+Alt+V", "F10": "F10", "ctrl+alt+space": "Ctrl+Alt+Space"} {
		_, _, n, ok := parseHotkey(in)
		if !ok || n != want {
			t.Errorf("%q → %q %v", in, n, ok)
		}
	}
	for _, in := range []string{"M", "Ctrl+", "Ctrl+Alt+M+N", "Ctrl+Alt+엔터"} {
		if _, _, _, ok := parseHotkey(in); ok {
			t.Errorf("%q 는 안 돼야 함", in)
		}
	}
	if m, v, _, _ := parseHotkey("Ctrl+Alt+M"); m != 3 || v != 'M' {
		t.Error(m, v)
	}
}

func TestJosa(t *testing.T) {
	if josa("서울", "은", "는") != "서울은" || josa("대구", "은", "는") != "대구는" {
		t.Error(josa("서울", "은", "는"), josa("대구", "은", "는"))
	}
}

func voiceCfgDirForTest(t *testing.T) { dataDir = t.TempDir() }

func TestMostlyKorean(t *testing.T) {
	for s, want := range map[string]bool{"서울은 지금 영하 1도예요.": true, "Claude: Failed to authenticate: OAuth session expired": false,
		"BTS 다이너마이트를 틀어요": true, "Claude 가 대답하지 못했어요": true, "123": false} {
		if mostlyKorean(s) != want {
			t.Error(s)
		}
	}
	if claudeAuthErr("Failed to authenticate: OAuth session expired and could not be refreshed") != true || voiceSpokenErr(errClaudeLogin.Error()) != "Claude Code 로그인이 필요해요." {
		t.Error(voiceSpokenErr(errClaudeLogin.Error()))
	}
}
