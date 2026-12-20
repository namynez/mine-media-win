package main

// '내 명령' 편집 창: 트레이 HTTP(127.0.0.1:37890)가 화면(voiceedit.html)을 주고, Edge 앱 창으로 띄움.
// 다른 웹페이지가 이 주소로 명령을 바꾸지 못하게: 창을 띄울 때마다 만든 열쇠(X-Voice-Token, 주소 # 뒤에만 있음) + Host 확인.

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

//go:embed voiceedit.html
var voiceEditHTML []byte

var voiceTok = func() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}()

func voiceEditURL() string { return "http://" + hostAddr + "/voice/edit#t=" + voiceTok }

func voiceAPIOK(w http.ResponseWriter, r *http.Request) bool {
	if r.Host != hostAddr || r.Header.Get("X-Voice-Token") != voiceTok {
		http.Error(w, "forbidden", 403)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

type voiceEditState struct {
	Cfg       voiceUserCfg      `json:"cfg"`
	HotkeyNow string            `json:"hotkeyNow"`
	VoiceOn   bool              `json:"voiceOn"`
	ClaudeOK  bool              `json:"claudeOk"`
	TokenSet  bool              `json:"tokenSet"` // 1년 로그인 토큰을 넣어 둠
	Kinds     map[string]string `json:"kinds"`
	Seed      []myCmd           `json:"seed"`
}

func voiceEditRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/voice/edit", func(w http.ResponseWriter, r *http.Request) {
		if r.Host != hostAddr {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(voiceEditHTML)
	})
	mux.HandleFunc("/api/voice/cfg", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) {
			return
		}
		if r.Method == http.MethodPost {
			var c voiceUserCfg
			if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
				writeJSON(w, map[string]string{"error": "잘못된 내용: " + err.Error()})
				return
			}
			if msg := voiceCfgCheck(&c); msg != "" {
				writeJSON(w, map[string]string{"error": msg})
				return
			}
			old := voiceUser()
			c.Note, c.Seeded, c.Aliases = old.Note, true, nil
			if err := saveVoiceUser(c); err != nil {
				writeJSON(w, map[string]string{"error": "저장하지 못했어요: " + err.Error()})
				return
			}
			guiVoiceHotkey()
			time.Sleep(300 * time.Millisecond) // 단축키를 다시 건 뒤의 이름
		}
		writeJSON(w, voiceEditState{Cfg: voiceUser(), HotkeyNow: voiceKeyName(), VoiceOn: voiceOn(), ClaudeOK: claudeExe() != "", TokenSet: claudeToken() != "", Kinds: myCmdKinds, Seed: voiceSeedCmds()})
	})
	mux.HandleFunc("/api/voice/token", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) || r.Method != http.MethodPost {
			return
		}
		var b struct{ Token string }
		json.NewDecoder(r.Body).Decode(&b)
		if err := claudeTokenSet(b.Token); err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		logf("Claude 1년 토큰: %v", b.Token != "")
		writeJSON(w, map[string]bool{"ok": true, "tokenSet": claudeToken() != ""})
	})
	mux.HandleFunc("/api/voice/apps", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) {
			return
		}
		type app struct{ Name, Target string }
		var out []app
		for _, b := range voiceBuiltin {
			out = append(out, app{b.label, b.target})
		}
		for _, a := range voiceStartApps() {
			out = append(out, app{a.Name, `shell:AppsFolder\` + a.AppID})
		}
		writeJSON(w, out)
	})
	// 말로 시험 (글로 넣은 말을 음성 명령처럼)
	mux.HandleFunc("/api/voice/run", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) || r.Method != http.MethodPost {
			return
		}
		var b struct{ Text string }
		json.NewDecoder(r.Body).Decode(&b)
		if mc, _ := findMyCmd(b.Text, voiceUser().Commands); mc != nil && (mc.Do == "keys" || mc.Do == "type") {
			time.Sleep(3 * time.Second) // 그사이 시험할 창을 누름 (안 그러면 이 편집 창에 눌림)
		}
		msg, say, err := voiceDo(b.Text)
		logf("편집 창 말로 시험 %q → %s %v", b.Text, clipR(msg, 80), err)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			voiceSpeak(voiceSpokenErr(err.Error()))
			return
		}
		voiceSpeak(say)
		writeJSON(w, map[string]string{"msg": msg})
	})
	// 편집 창의 ▶: 저장하지 않은 그 줄 그대로 시험 (12-20 사용자: 겹친 스위치가 눌려 꺼지고, 저장 안내가 안 보여 '안 된다')
	mux.HandleFunc("/api/voice/runcmd", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) || r.Method != http.MethodPost {
			return
		}
		var b struct {
			Cmd myCmd  `json:"cmd"`
			Cap string `json:"cap"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		c := voiceUserCfg{Commands: []myCmd{b.Cmd}}
		c.Commands[0].Off = false
		if msg := voiceCfgCheck(&c); msg != "" || len(c.Commands) == 0 {
			if msg == "" {
				msg = "부르는 말과 대상을 넣어 주세요"
			}
			writeJSON(w, map[string]string{"error": strings.TrimPrefix(msg, "명령 1")})
			return
		}
		m := c.Commands[0]
		if m.Do == "keys" || m.Do == "type" {
			time.Sleep(3 * time.Second)
		}
		msg, say, err := runMyCmd(&m, b.Cap)
		logf("편집 창 시험 %q (%s %s) → %s %v", m.Say[0], m.Do, m.Target, clipR(msg, 80), err)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		voiceSpeak(say)
		writeJSON(w, map[string]string{"msg": msg})
	})
	mux.HandleFunc("/api/voice/listen", func(w http.ResponseWriter, r *http.Request) {
		if !voiceAPIOK(w, r) || r.Method != http.MethodPost {
			return
		}
		go voiceToggle()
		writeJSON(w, map[string]bool{"ok": true})
	})
}

// 저장 전 확인: 못 쓰는 키·빈 말 (빈 줄은 빼 줌)
func voiceCfgCheck(c *voiceUserCfg) string {
	if h := strings.TrimSpace(c.Hotkey); h != "" {
		if _, _, n, ok := parseHotkey(h); !ok {
			return "단축키를 알아볼 수 없어요: " + h
		} else {
			c.Hotkey = n
		}
	}
	var keep []myCmd
	for i, m := range c.Commands {
		var says []string
		for _, s := range m.Say {
			if s = strings.TrimSpace(s); s != "" {
				says = append(says, s)
			}
		}
		m.Say, m.Target = says, strings.TrimSpace(m.Target)
		if len(says) == 0 && m.Target == "" {
			continue
		}
		where := "명령 " + itoa(i+1)
		if len(says) == 0 {
			return where + ": 부르는 말이 없어요"
		}
		if _, ok := myCmdKinds[m.Do]; !ok {
			return where + ": 할 일을 골라 주세요"
		}
		if m.Target == "" && m.Do != "type" {
			return where + " (" + says[0] + "): 대상을 넣어 주세요"
		}
		if m.Do == "pc" {
			if _, _, err := pcTarget(m.Target); err != nil {
				return where + " (" + says[0] + "): " + err.Error()
			}
		}
		if m.Do == "keys" {
			for _, one := range strings.Split(m.Target, ", ") {
				if _, err := parseKeyCombo(one); err != nil {
					return where + " (" + says[0] + "): " + err.Error()
				}
			}
		}
		keep = append(keep, m)
	}
	c.Commands = keep
	if c.ClaudeTools != "" && c.ClaudeTools != "basic" && c.ClaudeTools != "full" {
		c.ClaudeTools = ""
	}
	return ""
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
