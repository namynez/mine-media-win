package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMyCmdMatch(t *testing.T) {
	cmds := append([]myCmd{{Say: []string{"붉은사막", "붉은 사막 켜"}, Do: "open", Target: "steam://rungameid/1"}, {Say: []string{"게임"}, Do: "open", Target: "x", Off: true}}, voiceSeedCmds()...)
	cases := []struct{ in, target, cap string }{
		{"탭 닫아", "Ctrl+W", ""},
		{"탭 닫아 줘.", "Ctrl+W", ""},
		{"새로고침 해 줘", "F5", ""},
		{"아래로", "PageDown", ""},
		{"유튜브에서 고양이 영상 찾아 줘", "https://www.youtube.com/results?search_query={}", "고양이 영상"},
		{"네이버에서 맛집을 찾아줘", "https://search.naver.com/search.naver?query={}", "맛집"},
		{"강남역 맛집 검색해 줘", "https://search.naver.com/search.naver?query={}", "강남역 맛집"},
		{"안녕하세요 입력해", "{}", "안녕하세요"},
		{"붉은사막", "steam://rungameid/1", ""},
		{"붉은 사막 켜 줘", "steam://rungameid/1", ""},
		{"맨 위로", "Home", ""},
	}
	for _, c := range cases {
		m, cap := findMyCmd(c.in, cmds)
		if m == nil || m.Target != c.target || cap != c.cap {
			t.Errorf("%q → %+v %q (기대 %s %q)", c.in, m, cap, c.target, c.cap)
		}
	}
	for _, in := range []string{"소리 내려", "다음 곡", "아이유 노래 틀어 줘", "게임", "오늘 날씨 알려 줘", "위로 해 줄 노래 틀어 줘"} {
		if m, _ := findMyCmd(in, cmds); m != nil {
			t.Errorf("%q 는 내 명령이 아님: %+v", in, m)
		}
	}
}

func TestKeyCombo(t *testing.T) {
	for in, n := range map[string]int{"Ctrl+W": 2, "Alt+Left": 2, "Ctrl+Shift+T": 3, "F5": 1, "PageDown": 1, "Win+D": 2} {
		v, err := parseKeyCombo(in)
		if err != nil || len(v) != n {
			t.Errorf("%s → %v %v", in, v, err)
		}
	}
	if _, err := parseKeyCombo("Ctrl+엔터키"); err == nil {
		t.Error("모르는 키")
	}
}

func TestVoiceEditAPI(t *testing.T) {
	voiceCfgDirForTest(t)
	voiceCmdsInit()
	mux := http.NewServeMux()
	voiceEditRoutes(mux)
	do := func(method, path, host, tok string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		r.Host = host
		if tok != "" {
			r.Header.Set("X-Voice-Token", tok)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/voice/edit", "evil.example:37890", "", nil); w.Code != 403 {
		t.Error("다른 Host 막기", w.Code)
	}
	if w := do("GET", "/voice/edit", hostAddr, "", nil); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("내 명령")) {
		t.Error("화면", w.Code)
	}
	if w := do("POST", "/api/voice/cfg", hostAddr, "틀림", voiceUserCfg{}); w.Code != 403 {
		t.Error("열쇠 없이 저장 막기", w.Code)
	}
	var st voiceEditState
	json.Unmarshal(do("GET", "/api/voice/cfg", hostAddr, voiceTok, nil).Body.Bytes(), &st)
	if len(st.Cfg.Commands) != len(voiceSeedCmds()) || !st.Cfg.Seeded {
		t.Fatalf("처음 명령: %d", len(st.Cfg.Commands))
	}
	c := st.Cfg
	c.Region = "서울"
	c.Hotkey = "ctrl+alt+j"
	c.Commands = append(c.Commands, myCmd{Say: []string{" 붉은사막 ", ""}, Do: "open", Target: "steam://rungameid/1"}, myCmd{})
	w := do("POST", "/api/voice/cfg", hostAddr, voiceTok, c)
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.Cfg.Region != "서울" || st.Cfg.Hotkey != "Ctrl+Alt+J" || len(st.Cfg.Commands) != len(voiceSeedCmds())+1 || st.Cfg.Commands[len(st.Cfg.Commands)-1].Say[0] != "붉은사막" {
		t.Errorf("저장: %s", w.Body.String())
	}
	bad := st.Cfg
	bad.Commands = append(bad.Commands, myCmd{Say: []string{"x"}, Do: "keys", Target: "Ctrl+엔터키"})
	if w := do("POST", "/api/voice/cfg", hostAddr, voiceTok, bad); !bytes.Contains(w.Body.Bytes(), []byte("error")) {
		t.Error("못 쓰는 키는 저장 안 함", w.Body.String())
	}
}

func TestClaudeToken(t *testing.T) {
	voiceCfgDirForTest(t)
	if claudeTokenSet("abc") == nil {
		t.Error("잘못된 토큰")
	}
	tok := "sk-ant-oat01-" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := claudeTokenSet(tok); err != nil || claudeToken() != tok {
		t.Error(err, claudeToken())
	}
	claudeTokenSet("")
	if claudeToken() != "" {
		t.Error("지우기")
	}
}

func TestRunCmdAPI(t *testing.T) {
	voiceCfgDirForTest(t)
	mux := http.NewServeMux()
	voiceEditRoutes(mux)
	post := func(body any) string {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/voice/runcmd", bytes.NewReader(b))
		r.Host = hostAddr
		r.Header.Set("X-Voice-Token", voiceTok)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Body.String()
	}
	if s := post(map[string]any{"cmd": myCmd{Say: []string{"x"}, Do: "keys", Target: "Ctrl+엔터키"}}); !strings.Contains(s, "모르는 키") {
		t.Error(s)
	}
	if s := post(map[string]any{"cmd": myCmd{Say: []string{"유튜브에서 * 찾아"}, Do: "web", Target: "https://www.youtube.com/results?search_query={}"}, "cap": "고양이", "off": true}); !strings.Contains(s, "error") && !strings.Contains(s, "고양이") {
		t.Error(s)
	}
}
