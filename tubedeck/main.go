package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var webFS embed.FS

// 버전 (안드로이드 앱의 엔진은 빌드할 때 앱 버전으로 바꿔 넣음: -ldflags "-X main.appVersion=...")
var appVersion = "2.1.167"

const (
	appPort = 37861
	appName = "TubeDeck"
)

var (
	appURL   string
	appDir   string
	lastPing atomic.Int64
	logger   *log.Logger
	logMu    sync.Mutex
	logRing  []string
)

const idleTimeout = 3 * time.Minute

func logf(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	logMu.Lock()
	logRing = append(logRing, time.Now().Format("15:04:05 ")+s)
	if len(logRing) > 400 {
		logRing = logRing[len(logRing)-400:]
	}
	logMu.Unlock()
	if logger != nil {
		logger.Print(s)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
}

func main() {
	base, err := os.UserCacheDir() // Windows: %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	appDir = filepath.Join(base, appName)
	if d := os.Getenv("TD_DATA"); d != "" { // 안드로이드 앱: 앱 전용 폴더
		appDir = d
	}
	os.MkdirAll(appDir, 0755)
	// 지난 버전이 남긴 진단 파일 정리 (댓글 메뉴 모양 확인용이었음)
	os.Remove(filepath.Join(appDir, "diag-comments.json"))
	os.Remove(filepath.Join(appDir, "diag-report.json"))
	for _, f := range []string{"diag-flow.txt", "diag-flow2.txt", "diag-flow3.txt", "diag-report-flow.json"} {
		os.Remove(filepath.Join(appDir, f))
	}
	addr := fmt.Sprintf("127.0.0.1:%d", appPort)
	url := "http://" + addr + "/"
	appURL = url

	// 다른 프로그램(음악 플레이어)이 "--open=#/..."으로 특정 화면을 열어 달라고 할 수 있음
	openHash := ""
	// 탐색기의 'TubeDeck으로 열기': --play "파일 또는 폴더"
	var playPaths []string
	addMode := false // --add: 재생하지 않고 내 동영상 목록에만 추가
	for i, a := range os.Args[1:] {
		if a == "--add" {
			addMode = true
			for _, p := range os.Args[i+2:] {
				if !strings.HasPrefix(p, "--") {
					playPaths = append(playPaths, p)
				}
			}
		}
		if strings.HasPrefix(a, "--open=") && strings.HasPrefix(strings.TrimPrefix(a, "--open="), "#/") {
			openHash = strings.TrimPrefix(a, "--open=")
		}
		if strings.HasPrefix(a, "--play=") {
			playPaths = append(playPaths, strings.TrimPrefix(a, "--play="))
		}
		if a == "--play" {
			for _, p := range os.Args[i+2:] {
				if !strings.HasPrefix(p, "--") {
					playPaths = append(playPaths, p)
				}
			}
		}
	}
	startStandby = hasArg("--standby") || remoteWake
	startMCP := mcpStartArg() && !startStandby
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// 이미 실행 중: 같은 버전이면 창만 다시 띄우고(또는 그 화면을 열고), 다른 버전이면 끄고 새 버전으로 교체
		v := runningVersion(url)
		for i := 0; i < 30 && v == ""; i++ { // 막 켜지는 중이면 잠시 기다림 (탐색기에서 여러 파일을 한꺼번에 열 때)
			time.Sleep(200 * time.Millisecond)
			v = runningVersion(url)
		}
		if (startStandby || startMCP) && v != "" {
			return // 이미 켜져 있음 (Windows 시작 때 자동 실행 / Claude 연결)
		}
		handOff := func() {
			if len(playPaths) > 0 {
				b, _ := json.Marshal(map[string]any{"paths": playPaths, "add": addMode})
				c := &http.Client{Timeout: 5 * time.Second}
				if resp, err := c.Post(url+"api/local/open", "application/json", bytes.NewReader(b)); err == nil {
					resp.Body.Close()
					return
				}
			}
			if openHash != "" && postRemote(url, openHash) {
				return
			}
			if openHash == "" && postShow(url) {
				return
			}
			openUI(url + openHash)
		}
		if v == appVersion {
			handOff()
			return
		}
		postQuick(url + "api/quit")
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
			// 여러 파일을 한꺼번에 열면서 교체하는 중: 다른 새 버전 프로세스가 먼저 자리를 잡았으면 그쪽에 넘김
			if err != nil && i%5 == 4 && runningVersion(url) == appVersion {
				handOff()
				return
			}
		}
		if err != nil {
			handOff()
			return
		}
		time.Sleep(1500 * time.Millisecond)
	}
	// 음악 플레이어가 이 프로그램을 찾을 수 있도록 실행 파일 위치를 남김
	if exe, err := os.Executable(); err == nil {
		os.WriteFile(filepath.Join(appDir, "exe-path.txt"), []byte(exe), 0644)
	}
	// 로그는 이어서 기록(너무 커지면 새로), 예기치 않은 종료(패닉)는 crash.txt에 남김
	lp := filepath.Join(appDir, "log.txt")
	if st, err := os.Stat(lp); err == nil && st.Size() > 2<<20 {
		os.Rename(lp, lp+".old")
	}
	if f, err := os.OpenFile(lp, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		logger = log.New(f, "", log.LstdFlags)
	}
	if cf, err := os.OpenFile(filepath.Join(appDir, "crash.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		debug.SetCrashOutput(cf, debug.CrashOptions{})
	}

	setupProcessJob()
	loadProfiles()
	loadLibrary()
	loadCookies()
	setStatus("시작하는 중…")
	if !onAndroid { // 안드로이드에서는 yt-dlp 같은 PC용 도구를 쓰지 않음 (유튜브에 직접 묻는 빠른 경로만)
		go ensureTools()
	} else {
		tools.mu.Lock()
		tools.Ready, tools.Status = true, ""
		tools.mu.Unlock()
	}

	sub, _ := fs.Sub(webFS, "web")
	static := http.FileServer(http.FS(sub))
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			if !isRemote(r) {
				uiOpened() // PC 창이 화면을 불러감
			}
			b, _ := webFS.ReadFile("web/index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".js") || strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "max-age=86400")
		}
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if !isRemote(r) {
			lastPing.Store(time.Now().Unix())
		}
		tools.mu.RLock()
		t := map[string]any{"ready": tools.Ready, "status": tools.Status, "error": tools.Err, "version": tools.Version}
		tools.mu.RUnlock()
		writeJSON(w, map[string]any{"tools": t, "version": appVersion, "account": accountState()})
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(appVersion)) })
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/bye", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Add(-idleTimeout + 35*time.Second).Unix()) // 다른 창(미니 창 등)이 살아 있으면 20초마다 신호가 와서 이어짐
		logf("창 닫힘 신호(bye)")
		go offWatchClose(time.Now())
		w.WriteHeader(204)
	})
	// 두 번째로 실행했을 때: 새 창을 또 만들지 않고 열려 있는 창을 앞으로 (창이 없으면 새로 엶)
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		go func() {
			if time.Since(time.Unix(lastPing.Load(), 0)) < 25*time.Second && bringMainWindowFront() {
				return
			}
			openUIOnce(appURL + offOpenHash()) // 오프라인 저장 중이면 보관함(진행 상황)으로 엶
		}()
		w.WriteHeader(http.StatusNoContent)
	})
	// PIP 작은 창의 [탭으로 돌아가기]: 메인 창을 앞으로 (최소화돼 있으면 되살림)
	mux.HandleFunc("/api/front", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		go bringMainWindowFront()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		w.WriteHeader(204)
		go func() { trayRelease(); time.Sleep(300 * time.Millisecond); logf("quit"); os.Exit(0) }()
	})
	mux.HandleFunc("/api/log", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost { // 화면에서 남기는 짧은 기록 (미디어 버튼 등)
			b, _ := io.ReadAll(io.LimitReader(r.Body, 2000))
			logf("화면: %s", strings.TrimSpace(string(b)))
			w.WriteHeader(204)
			return
		}
		logMu.Lock()
		s := strings.Join(logRing, "\n")
		logMu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, s)
	})
	mux.HandleFunc("/api/crash", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(filepath.Join(appDir, "crash.txt"))
		if len(b) > 20000 {
			b = b[len(b)-20000:]
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("/api/logfile", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(filepath.Join(appDir, "log.txt"))
		if len(b) > 30000 {
			b = b[len(b)-30000:]
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
	})
	// 안드로이드: 앱(자바) 쪽 기록과 엔진 출력 (PC에서 USB로 꺼내 볼 때. 릴리스 앱은 파일을 직접 못 꺼냄)
	mux.HandleFunc("/api/applog", func(w http.ResponseWriter, r *http.Request) {
		if !onAndroid {
			http.Error(w, "android only", 404)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		for _, f := range []string{"app-log.txt", "engine-out.txt"} {
			b, _ := os.ReadFile(filepath.Join(appDir, f))
			if len(b) > 30000 {
				b = b[len(b)-30000:]
			}
			io.WriteString(w, "===== "+f+" =====\n")
			w.Write(b)
			io.WriteString(w, "\n")
		}
	})
	mux.HandleFunc("/api/net", handleNetCheck)
	mux.HandleFunc("/api/tools/update", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		go updateTools()
		w.WriteHeader(204)
	})
	registerBrowseHandlers(mux)
	registerStreamHandlers(mux)
	registerAuthHandlers(mux)
	registerLibraryHandlers(mux)
	registerExtraHandlers(mux)
	registerOfflineHandlers(mux)
	registerBrowserMode(mux)
	registerAdblock(mux)
	registerAppLogin(mux)
	startAdblockUpdater()
	registerOfflineExport(mux)
	registerOffClose(mux)
	registerFSHandlers(mux)
	registerRemoteHandlers(mux)
	registerTVHandlers(mux)
	registerXfer(mux)
	registerXpinHandlers(mux)
	registerLocalHandlers(mux)
	registerLVStoryboard(mux)
	registerProfileHandlers(mux)
	appMux = mux
	registerRemote(mux)
	registerRemoteExtra(mux)
	registerStandby(mux)
	registerMCPHold(mux)
	registerMCPFrame(mux)
	registerRecHandlers(mux)
	registerToMineMusic(mux)
	registerSegments(mux)
	registerMCPSrc(mux)
	registerMCPOffline(mux)
	registerMCPUI(mux)
	registerAIProxy(mux)
	registerTrayLink(mux)
	registerWinMenu(mux)
	if len(playPaths) > 0 {
		if addMode {
			openHash = lvAddPaths(playPaths)
		} else if h := lvOpenHash(playPaths); h != "" {
			openHash = h
		}
	}

	lastPing.Store(time.Now().Add(time.Minute).Unix())
	go func() {
		for {
			time.Sleep(5 * time.Second)
			if !onAndroid && time.Since(time.Unix(lastPing.Load(), 0)) > idleTimeout && !standbyOn() && !mcpHeld() && !recBusy() && !offCloseHandle() { // 오프라인 저장 중이면 계속 받을지 물음 // 안드로이드: 앱이 끝낼 때까지 // 리모컨 대기 중이면 트레이에 남음
				logf("창이 닫혀 종료합니다 (마지막 신호 %s)", time.Unix(lastPing.Load(), 0).Format("15:04:05"))
				saveLibraryNow()
				os.Exit(0)
			}
		}
	}()

	logf("%s %s listening on %s, data dir %s", appName, appVersion, url, appDir)
	if startStandby {
		if !standbyOn() {
			logf("--standby: 폰으로 조작(리모컨 대기)이 꺼져 있어 끝냅니다")
			setAutoStart(false)
			return
		}
		lastPing.Store(time.Now().Add(-time.Hour).Unix()) // 창 없이 대기 (폰에서 영상을 고르면 창을 엶)
		logf("리모컨 대기 모드로 시작")
	} else if startMCP {
		lastPing.Store(time.Now().Add(-time.Hour).Unix()) // 창 없이 (화면에 띄우라는 명령이 오면 창을 엶)
		mcpHoldAt.Store(time.Now().Unix())
		logf("Claude 연결(MCP)로 창 없이 시작")
	} else if !onAndroid {
		if openHash == "" {
			openHash = offOpenHash() // 받다 만 오프라인 저장이 있으면 보관함으로 (이어 받는 중)
		}
		go openUIOnce(url + openHash)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	serveLoop(srv, ln)
}

func runningVersion(url string) string {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(url + "api/version")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "old"
	}
	b := make([]byte, 32)
	n, _ := resp.Body.Read(b)
	return strings.TrimSpace(string(b[:n]))
}

func postQuick(u string) {
	c := &http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Post(u, "text/plain", nil); err == nil {
		resp.Body.Close()
	}
}

// 이미 실행 중인 프로그램에 '창 보여 줘'를 보냄 (받았으면 true)
func postShow(url string) bool {
	allowFg()
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Post(url+"api/show", "application/json", nil)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}
