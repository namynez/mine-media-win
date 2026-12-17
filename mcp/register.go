package main

// Claude 데스크톱 앱 설정(claude_desktop_config.json)의 mcpServers 에 MineMedia 를 넣거나 뺌.
// 사용자가 시작 메뉴의 'MineMedia - Claude에 연결'을 눌렀을 때만 (설치 파일이 저절로 하지 않음).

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

func doRegister(on, quiet bool) {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	var done, fails []string
	for _, d := range claudeConfigDirs() {
		p := filepath.Join(d, "claude_desktop_config.json")
		if err := editConfig(p, exe, on); err != nil {
			fails = append(fails, p+": "+err.Error())
		} else {
			done = append(done, p)
		}
	}
	logf("register(%v): 됨 %v, 실패 %v", on, done, fails)
	title := "MineMedia - Claude 연결"
	if quiet {
		return
	}
	switch {
	case len(done) == 0:
		msgBox(title, "Claude 데스크톱 앱 설정을 바꾸지 못했습니다.\n\n"+strings.Join(fails, "\n"), true)
	case on:
		msgBox(title, "Claude 데스크톱 앱에 MineMedia(TubeDeck·MineMusic·사진)를 연결했습니다.\n\nClaude 앱을 완전히 끄고(트레이 아이콘 → 종료) 다시 켜면 쓸 수 있습니다.\n\n설정 파일: "+strings.Join(done, "\n"), false)
	default:
		msgBox(title, "Claude 데스크톱 앱에서 MineMedia 연결을 뺐습니다.\nClaude 앱을 다시 켜면 반영됩니다.", false)
	}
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
