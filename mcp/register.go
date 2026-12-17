package main

// AI 앱 설정에 MineMedia MCP 를 넣거나 뺌: Claude 데스크톱(claude_desktop_config.json) · ChatGPT 데스크톱(Codex config.toml) · Gemini CLI(settings.json).
// 사용자가 시작 메뉴의 'OO에 연결'을 눌렀을 때만 (설치 파일이 저절로 하지 않음).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const serverKey = "minemedia"

func claudeConfigDirs() []string {
	var dirs []string
	if ad := os.Getenv("APPDATA"); ad != "" {
		dirs = append(dirs, filepath.Join(ad, "Claude"))
	}
	// Microsoft Store 판 Claude: 설정이 앱 꾸러미 폴더 안에 있음
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		ms, _ := filepath.Glob(filepath.Join(la, "Packages", "Claude_*", "LocalCache", "Roaming", "Claude"))
		dirs = append(dirs, ms...)
	}
	if h, err := os.UserHomeDir(); err == nil && os.Getenv("APPDATA") == "" { // 맥·리눅스 (시험용)
		dirs = append(dirs, filepath.Join(h, "Library", "Application Support", "Claude"), filepath.Join(h, ".config", "Claude"))
	}
	var have []string
	for _, d := range dirs {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			have = append(have, d)
		}
	}
	if len(have) == 0 && len(dirs) > 0 {
		have = dirs[:1] // 아직 Claude를 한 번도 안 켰으면 기본 위치에 만듦
	}
	return have
}

// 연결할 AI 앱: claude(Claude 데스크톱) · chatgpt(ChatGPT 데스크톱 = Codex 설정) · gemini(Gemini CLI 설정)
var regTargets = []string{"claude", "chatgpt", "gemini"}

var regNames = map[string]string{"claude": "Claude 데스크톱 앱", "chatgpt": "ChatGPT 데스크톱 앱 (Codex)", "gemini": "Gemini CLI"}

func codexConfig() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return filepath.Join(d, "config.toml")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".codex", "config.toml")
}

func geminiConfig() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".gemini", "settings.json")
}

func myExe() string {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe
}

// 지금 연결돼 있는 앱 (설치 파일이 '예전에 고른 것'을 알아낼 때)
func registeredTargets() []string {
	var out []string
	for _, d := range claudeConfigDirs() {
		if b, err := os.ReadFile(filepath.Join(d, "claude_desktop_config.json")); err == nil && strings.Contains(string(b), `"`+serverKey+`"`) {
			out = append(out, "claude")
			break
		}
	}
	if b, err := os.ReadFile(codexConfig()); err == nil && strings.Contains(string(b), "[mcp_servers."+serverKey+"]") {
		out = append(out, "chatgpt")
	}
	if b, err := os.ReadFile(geminiConfig()); err == nil && strings.Contains(string(b), `"`+serverKey+`"`) {
		out = append(out, "gemini")
	}
	return out
}

func doRegister(on, quiet bool, targets ...string) {
	if len(targets) == 0 {
		if on {
			targets = []string{"claude"}
		} else {
			targets = regTargets
		}
	}
	exe := myExe()
	var done, fails, names []string
	for _, t := range targets {
		var err error
		var where string
		switch t {
		case "claude":
			ok := false
			for _, d := range claudeConfigDirs() {
				p := filepath.Join(d, "claude_desktop_config.json")
				if e := editConfig(p, exe, on); e != nil {
					err = fmt.Errorf("%s: %v", p, e)
				} else {
					ok, where = true, p
				}
			}
			if ok {
				err = nil
			}
		case "chatgpt":
			where = codexConfig()
			err = editCodex(where, exe, on)
		case "gemini":
			where = geminiConfig()
			err = editGemini(where, exe, on)
		default:
			err = fmt.Errorf("모르는 앱: %s (claude·chatgpt·gemini)", t)
		}
		if err != nil {
			fails = append(fails, regNames[t]+": "+err.Error())
		} else {
			done = append(done, where)
			names = append(names, regNames[t])
		}
	}
	logf("register(%v %v): 됨 %v, 실패 %v", on, targets, done, fails)
	if quiet {
		return
	}
	title := "MineMedia - AI 앱 연결"
	switch {
	case len(done) == 0:
		msgBox(title, "AI 앱 설정을 바꾸지 못했습니다.\n\n"+strings.Join(fails, "\n"), true)
	case on:
		msg := strings.Join(names, ", ") + " 에 MineMedia(TubeDeck·MineMusic·사진·AI)를 연결했습니다.\n\n그 앱을 완전히 끄고 다시 켜면 쓸 수 있습니다."
		if contains(targets, "chatgpt") {
			msg += "\n\nChatGPT: 데스크톱 앱의 Codex(로컬) 대화에서 쓸 수 있습니다. 웹·휴대폰 ChatGPT 에서는 안 됩니다."
		}
		if contains(targets, "gemini") {
			msg += "\n\nGemini: Gemini CLI 설정에 넣었습니다. 웹·휴대폰 Gemini 앱은 PC 안의 프로그램에 연결할 수 없습니다."
		}
		if len(fails) > 0 {
			msg += "\n\n못 한 것:\n" + strings.Join(fails, "\n")
		}
		msgBox(title, msg+"\n\n설정 파일: "+strings.Join(done, "\n"), false)
	default:
		msgBox(title, strings.Join(names, ", ")+" 에서 MineMedia 연결을 뺐습니다.\n그 앱을 다시 켜면 반영됩니다.", false)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// Codex(ChatGPT 데스크톱) config.toml 의 [mcp_servers.minemedia] 칸만 넣거나 뺌 (다른 내용은 그대로)
func editCodex(p, exe string, on bool) error {
	b, err := os.ReadFile(p)
	if err != nil && !on {
		return nil
	}
	if err == nil {
		bak := p + ".minemedia-bak"
		if _, e := os.Stat(bak); e != nil {
			os.WriteFile(bak, b, 0644)
		}
	}
	var out []string
	skip := false
	head := "[mcp_servers." + serverKey
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			skip = t == head+"]" || strings.HasPrefix(t, head+".")
		}
		if !skip {
			out = append(out, line)
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if on {
		if len(out) > 0 {
			out = append(out, "")
		}
		// 작은따옴표 문자열: 역슬래시를 그대로 둠 (Windows 경로)
		out = append(out, head+"]", "command = '"+exe+"'", "args = []", "startup_timeout_sec = 30", "tool_timeout_sec = 180")
	}
	os.MkdirAll(filepath.Dir(p), 0755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(out, "\n")+"\n"), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Gemini CLI settings.json 의 mcpServers.minemedia
func editGemini(p, exe string, on bool) error {
	cfg := map[string]any{}
	b, err := os.ReadFile(p)
	if err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return fmt.Errorf("설정 파일이 올바른 JSON이 아닙니다 (주석이 있으면 빼 주세요): %v", err)
		}
		bak := p + ".minemedia-bak"
		if _, e := os.Stat(bak); e != nil {
			os.WriteFile(bak, b, 0644)
		}
	} else if !on {
		return nil
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if on {
		servers[serverKey] = map[string]any{"command": exe, "args": []string{}, "timeout": 300000}
	} else {
		delete(servers, serverKey)
	}
	cfg["mcpServers"] = servers
	nb, _ := json.MarshalIndent(cfg, "", "  ")
	os.MkdirAll(filepath.Dir(p), 0755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, nb, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func editConfig(p, exe string, on bool) error {
	cfg := map[string]any{}
	b, err := os.ReadFile(p)
	if err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return fmt.Errorf("설정 파일이 올바른 JSON이 아닙니다 (직접 고친 적이 있으면 확인해 주세요): %v", err)
		}
		bak := p + ".minemedia-bak"
		if _, err := os.Stat(bak); err != nil {
			os.WriteFile(bak, b, 0644)
		}
	} else if !on {
		return nil
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if on {
		servers[serverKey] = map[string]any{"command": exe, "args": []string{}}
	} else {
		delete(servers, serverKey)
	}
	cfg["mcpServers"] = servers
	nb, _ := json.MarshalIndent(cfg, "", "  ")
	os.MkdirAll(filepath.Dir(p), 0755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, nb, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
