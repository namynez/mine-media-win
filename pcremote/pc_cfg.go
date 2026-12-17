package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 원격 조작 설정 (MinePCRemote)
const (
	remotePort      = appPort + 1 // 37882
	remoteAppName   = "MinePCRemote"
	remoteShortName = "PC 리모컨"

	remoteOnPairDefault = "stay"
	remoteOnPairMin     = false

	// 연결 페이지 안내
	remotePairHint = "PC 작업 표시줄 오른쪽의 <b>PC 리모컨</b> 아이콘을 누르면<br>나오는 QR 코드를 찍거나, 6자리 번호를 넣으세요."
)

// 폰에서 막는 기능: 이 PC의 연결 창 전용 (기기 목록·설정·끝내기)
var remoteDeny = []string{"/api/show", "/api/quit", "/api/pc/", "/api/remote/standby"}

func remoteIndex() []byte                { return phoneHTML }
func remoteBlocked(r *http.Request) bool { return false }
func remoteOnCmd(m map[string]any)       {}
func remoteMinimize()                    {}
func rmNoPC()                            {}
func remotePCWin(act string)             {}
func remoteIsMin() bool                  { return false }

// 트레이에서 '열기' / '폰 연결'
func standbyOpen(pair bool) { showWindow() }

func standbyQuit() {
	logf("끝내기")
	inputShutdown()
	trayRelease()
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}

// ---------- 이 PC의 설정 ----------

type pcSet struct {
	PtrScale float64 `json:"ptrScale"` // 폰으로 조작할 때 포인터 크기 (1 = 그대로)
	Notify   bool    `json:"notify"`   // 새 폰이 연결되면 Windows 알림
}

var pcs = struct {
	sync.Mutex
	pcSet
}{pcSet: pcSet{PtrScale: 2, Notify: true}}

func settingsPath() string { return filepath.Join(appDir, "settings.json") }

func loadSettings() {
	b, err := os.ReadFile(settingsPath())
	if err != nil {
		return
	}
	pcs.Lock()
	json.Unmarshal(b, &pcs.pcSet)
	pcs.PtrScale = clampScale(pcs.PtrScale)
	pcs.Unlock()
}

func saveSettingsLocked() {
	b, _ := json.MarshalIndent(pcs.pcSet, "", "  ")
	os.WriteFile(settingsPath(), b, 0644)
}

func pcSettings() pcSet {
	pcs.Lock()
	defer pcs.Unlock()
	return pcs.pcSet
}

func clampScale(s float64) float64 {
	switch {
	case s <= 1:
		return 1
	case s >= 3:
		return 3
	}
	return s
}

func trayTip() string { return "PC 리모컨 — 폰 연결 대기 중" }

// 공용 트레이에서 이 프로그램을 가리키는 이름
const trayKey = "pc"
