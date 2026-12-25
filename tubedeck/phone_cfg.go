package main

import (
	"net/http"
	"os"
	"strings"
	"time"
)

// 원격 조작 설정 (TubeDeck)
const (
	remotePort      = appPort + 1 // 37862
	remoteAppName   = "TubeDeck"
	remoteShortName = "TubeDeck 리모컨"

	remoteOnPairDefault = "home" // 폰이 연결되면: 기본(홈) 화면으로
	remoteOnPairMin     = true

	// 연결 페이지 안내
	remotePairHint = "PC의 " + remoteAppName + " 설정 › <b>폰으로 조작</b> › [폰 연결하기]에 나오는<br>QR 코드를 카메라로 찍거나, 6자리 번호를 넣으세요."
)

var appMux *http.ServeMux

// 폰에서 막는 기능
var remoteDeny = []string{
	"/api/applogin", // 앱 화면에 넣을 로그인 정보: 이 기기의 앱만 (열쇠도 따로)
	"/api/mcp/", // Claude 연결(MCP) 통로는 이 PC 안에서만
	"/api/ai/",  // AI 도우미(통역·해설)도 이 PC 창에서만
	"/api/aiavail",
	// PC 창·프로그램 제어, PC 쪽 대화상자·폴더
	"/api/show", "/api/reopen", "/api/bmeta", "/api/adblock", "/api/ywin", "/api/ywin/open", "/api/ywin/pos", "/api/ywin/close", "/api/ywin/front", "/api/winmenu", "/api/quit", "/api/bye", "/api/ping", "/api/upgrade", "/api/tools/update",
	"/api/remote", "/api/remote/wait", "/api/miniwin", "/api/miniwin/", "/api/openfolder", "/api/notify",
	"/api/fs/", "/api/local/pick", "/api/local/folder", "/api/local/locate", "/api/local/open", "/api/offline/dir", "/api/offline/export", "/api/offline/reveal", "/api/offline/close", "/offclose.html",
	"/api/snapshot", "/api/rec/", "/api/to-minemusic", "/api/log", "/api/crash", "/api/logfile", "/api/debug/",
	// 영상은 PC에서만 재생 (폰으로 영상을 보내지 않음)
	"/api/play", "/api/prep", "/v/", "/hls/", "/sub", "/lv/f/", "/lv/hls/", "/lv/sub/", "/tv/live/", "/tv/f", "/offline/",
	// 로그인은 PC에서만
	"/api/login", "/api/login/", "/api/logout", "/api/tv/login/", "/api/tv/logout", // /api/tv/login 은 상태 보기(GET)만 허용 (아래)
	"/api/remote/f11",
	"/api/profile/", // 계정 전환·지우기는 PC에서만
}

// 계정에 남는 동작 (좋아요·구독·재생목록 저장·채팅): PC에서 허용했을 때만
var remoteAcct = []string{"/api/act/", "/api/chat/send"}

func remoteBlocked(r *http.Request) bool {
	if r.Method == http.MethodPost && r.URL.Path == "/api/settings" {
		return true // 설정은 PC에서만 바꿈
	}
	if r.URL.Path == "/api/tv/login" && r.Method != http.MethodGet {
		return true // 방송사 로그인 상태는 폰에서도 보이게, 로그인 자체는 PC에서만
	}
	if pathIn(r.URL.Path, remoteAcct) {
		rm.Lock()
		ok := rm.AllowAcct
		rm.Unlock()
		return !ok
	}
	return false
}

func remoteIndex() []byte {
	b, _ := webFS.ReadFile("web/index.html")
	return b
}

// 폰에서 '이 영상 PC에서 열기'가 오면 TubeDeck 창을 앞으로
func remoteOnCmd(m map[string]any) {
	if c, _ := m["c"].(string); c == "open" {
		if h, _ := m["hash"].(string); strings.HasPrefix(h, "#/") {
			go func() { time.Sleep(300 * time.Millisecond); bringMainWindowFront() }()
		}
	}
}

func remoteMinimize() { minimizeMainWindow() }

// 폰에서 '전체 화면': 화면(JS)이 지금 상태를 보고 바꿔야 할 때만 부름
func registerRemoteExtra(mux *http.ServeMux) {
	mux.HandleFunc("/api/remote/f11", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		go toggleMainFullscreen()
		w.WriteHeader(204)
	})
}

func rmNoPC() {
	if time.Since(time.Unix(lastPing.Load(), 0)) > 20*time.Second {
		go openUIOnce(appURL)
	}
}

// 트레이(리모컨 대기)에서 '열기' / '폰 연결하기'
func standbyOpen(pair bool) {
	hash := ""
	if pair {
		hash = "#/settings?sec=remote"
	} else {
		hash = offOpenHash() // 트레이 [열기]: 오프라인 저장 중이면 보관함으로
	}
	if time.Since(time.Unix(lastPing.Load(), 0)) < 25*time.Second { // 창이 열려 있음
		if pair { // 열려 있는 창은 보던 화면 그대로 앞으로만 (폰 연결 QR은 그 화면으로)
			rmToPC(map[string]any{"type": "cmd", "c": "open", "hash": hash})
		}
		if bringMainWindowFront() {
			return
		}
	}
	openUIOnce(appURL + hash)
}

// 폰 화면의 [PC 창] 버튼: 내리기(영상을 보는 중이면 항상 위 작은 창으로) / 원래대로
func remotePCWin(act string) {
	rm.Lock()
	page := len(rm.pc) > 0
	rm.Unlock()
	switch act {
	case "min":
		if page {
			rmToPC(map[string]any{"type": "cmd", "c": "pcmin"})
		} else {
			minimizeMainWindow()
		}
	case "restore":
		if page {
			rmToPC(map[string]any{"type": "cmd", "c": "pcrestore"})
		}
		if !bringMainWindowFront() {
			openUIOnce(appURL)
		}
	}
}

func remoteIsMin() bool { return mainIsMinimized() }

func standbyQuit() {
	logf("트레이에서 끝내기")
	saveLibraryNow()
	time.Sleep(150 * time.Millisecond)
	os.Exit(0)
}

// 공용 트레이에서 이 프로그램을 가리키는 이름
const trayKey = "tubedeck"
