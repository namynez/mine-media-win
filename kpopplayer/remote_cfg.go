package main

import (
	"bytes"
	"net/http"
	"os"
	"time"
)

// 원격 조작 설정 (MineMusicPlayer)
var remotePort = appPort + 1 // 37852

const (
	remoteAppName   = "MineMusicPlayer"
	remoteShortName = "뮤직 리모컨"

	remoteOnPairDefault = "min" // 폰이 연결되면: 미니 플레이어로
	remoteOnPairMin     = true

	// 연결 페이지 안내
	remotePairHint = "PC의 " + remoteAppName + " 설정 › <b>폰으로 조작</b> › [폰 연결하기]에 나오는<br>QR 코드를 카메라로 찍거나, 6자리 번호를 넣으세요."
)

var appMux *http.ServeMux

// 폰에서 막는 기능: PC 창·프로그램 제어, 저장 위치·설정 변경, PC 쪽 대화상자, 탐색기 명령 통로
var remoteDeny = []string{
	"/api/mcp/", // Claude 연결(MCP) 통로는 이 PC 안에서만
	"/api/quit", "/api/bye", "/api/ping", "/api/show", "/api/winmenu",
	"/api/mini/", "/api/settings", "/api/storage/", "/api/storage",
	"/api/lm/events", "/api/lm/pending", "/api/lm/cmd", "/api/lm/reveal",
	"/api/lists/import", "/api/fs/", "/api/played",
	"/stream", "/lm/f", "/radio/", // 소리는 PC에서만 나옴 (폰으로 음원을 보내지 않음)
}

func remoteIndex() []byte { return indexHTML }

func remoteBlocked(r *http.Request) bool { return false }

func remoteOnCmd(m map[string]any) {}

// 폰이 연결되면: 미니 플레이어로 전환 (메인 창은 작업 표시줄에서도 숨김)
func remoteMinimize() { miniOpenHidden() }

// 폰 화면의 [PC 창] 버튼: 내리기(미니 플레이어) / 원래대로
func remotePCWin(act string) {
	switch act {
	case "min":
		miniOpenHidden()
	case "restore":
		if !showMainWindow() {
			openUIOnce(appURL)
		}
	}
}

func remoteIsMin() bool { return miniIsDown() }

// 폰에서 명령이 왔는데 PC 화면이 없으면 화면을 다시 엶
func rmNoPC() {
	if time.Since(time.Unix(lastPing.Load(), 0)) > 20*time.Second {
		go openUIOnce(appURL)
	}
}

var _ = bytes.Index

// 트레이(리모컨 대기)에서 '열기' / '폰 연결하기'
func standbyOpen(pair bool) {
	if time.Since(time.Unix(lastPing.Load(), 0)) < 25*time.Second { // 창이 열려 있음
		if pair {
			rmToPC(map[string]any{"type": "openRC"})
		}
		if showMainWindow() {
			return
		}
	}
	u := appURL
	if pair {
		u += "#rc"
	}
	openUIOnce(u)
}

// 열려 있는 창(미니 플레이어로 바뀌어 있거나 최소화돼 있어도)을 앞으로. 창이 없으면 false
func showMainWindow() bool {
	miniRestore()
	h := dlgMainWindow()
	if h == 0 {
		return false
	}
	dlgFront(h)
	return true
}

func standbyQuit() {
	logf("트레이에서 끝내기")
	miniShutdown()
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}

// 공용 트레이에서 이 프로그램을 가리키는 이름
const trayKey = "music"
