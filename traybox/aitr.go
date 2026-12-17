package main

// MineMedia AI 도우미(127.0.0.1:37891) 확인용 (트레이 창의 AI 카드).
// 다른 창 실시간 번역은 2.1.51 에서 뺌 (사용자: 느리고 다른 언어가 섞임).

import (
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const idAIProg = 89

var aiClient = &http.Client{Timeout: 1500 * time.Millisecond}

func aiMCPExe() string {
	p := filepath.Join(baseDir, "MineMediaMCP.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// AI 도우미가 켜져 있는지
func aiHelperUp() bool {
	resp, err := aiClient.Get("http://127.0.0.1:37891/status")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}
