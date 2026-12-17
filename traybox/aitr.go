package main

// 트레이 창 '다른 창 실시간 번역': MineMedia AI 도우미(127.0.0.1:37891)가 켜져 있으면 창 목록을 받아 고르게 함.
// 고르면 그 창 위에 한국어 자막 창이 뜸 (음성·원문·글자 크기·끄기는 자막 창 오른쪽 클릭).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	idAIProg  = 89
	idAIOff   = 90
	idAIStart = 91
	idAIWin0  = 100 // 100..129 = 창
)

type aiWin struct {
	Hwnd    int64  `json:"hwnd"`
	Title   string `json:"title"`
	Process string `json:"process"`
}

var aiMenu struct {
	sync.Mutex
	wins []aiWin
}

var aiClient = &http.Client{Timeout: 1500 * time.Millisecond}

func aiMCPExe() string {
	p := filepath.Join(baseDir, "MineMediaMCP.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// 메뉴를 열 때: (켜져 있으면) 번역 중인지, 창 목록
func aiMenuState() (available, up, on bool, wins []aiWin) {
	if aiMCPExe() == "" {
		return
	}
	available = true
	resp, err := aiClient.Get("http://127.0.0.1:37891/screen/status")
	if err != nil {
		return
	}
	var st struct{ On bool }
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	up, on = true, st.On
	if r2, err := aiClient.Get("http://127.0.0.1:37891/screen/windows"); err == nil {
		var w struct{ Windows []aiWin }
		json.NewDecoder(r2.Body).Decode(&w)
		r2.Body.Close()
		wins = w.Windows
		if len(wins) > 30 {
			wins = wins[:30]
		}
	}
	aiMenu.Lock()
	aiMenu.wins = wins
	aiMenu.Unlock()
	return
}

func aiPick(id int) {
	switch {
	case id == idAIOff:
		if resp, err := aiClient.Post("http://127.0.0.1:37891/screen/stop", "application/json", bytes.NewReader([]byte("{}"))); err == nil {
			resp.Body.Close()
		}
	case id == idAIStart:
		if err := aiStartHelper(); err != nil {
			guiNotify("AI 도우미를 켜지 못했어요", err.Error())
		}
	case id >= idAIWin0 && id < idAIWin0+30:
		aiMenu.Lock()
		i := id - idAIWin0
		var w aiWin
		if i < len(aiMenu.wins) {
			w = aiMenu.wins[i]
		}
		aiMenu.Unlock()
		aiStartWin(w)
	}
}

// AI 도우미 켜기 (트레이 창이 열려 있으면 켜지는 대로 창 목록이 보임)
func aiStartHelper() error {
	exe := aiMCPExe()
	if exe == "" {
		return fmt.Errorf("MineMedia MCP 가 설치되어 있지 않아요")
	}
	return startArgs(exe, "--ai-serve")
}

// 그 창 위에 한국어 자막
func aiStartWin(w aiWin) {
	if w.Hwnd == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"window": w.Hwnd, "to": "ko"})
	c := &http.Client{Timeout: 60 * time.Second}
	resp, err := c.Post("http://127.0.0.1:37891/screen/start", "application/json", bytes.NewReader(b))
	if err != nil {
		guiNotify("실시간 번역을 켜지 못했어요", err.Error())
		return
	}
	var r struct{ Error string }
	json.NewDecoder(resp.Body).Decode(&r)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		guiNotify("실시간 번역을 켜지 못했어요", r.Error)
	}
}
