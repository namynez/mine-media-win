package main

// MineImageViewer — 광고 없는 사진 뷰어 + 간단 편집
// 구조는 TubeDeck/MineMusicPlayer와 같다: 이 프로그램이 127.0.0.1에 작은 서버를 열고, Edge 앱 창으로 화면(web/)을 띄운다.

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
	"net/url"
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

const (
	appPort    = 37871
	appVersion = "2.1.131"
	appName    = "MineImageViewer"
	trayKey    = "viewer" // 공용 트레이에서 이 프로그램을 가리키는 이름
)

var (
	appURL  string
	appDir  string
	logger  *log.Logger
	logMu   sync.Mutex
	logRing []string
	busy    atomic.Int32 // 일괄 변환 등 진행 중인 작업 수 (그동안은 저절로 끝나지 않음)
)

const idleTimeout = 2 * time.Minute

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

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// 명령줄로 들어온 요청
type command struct {
	Action string   `json:"action"` // open | slideshow | wallpaper | convert | shrink | clip | mini | tray | saver | saverconfig
	Arg    string   `json:"arg,omitempty"`
	Paths  []string `json:"paths,omitempty"`
}

func parseArgs(args []string) command {
	c := command{Action: "open"}
	for _, a := range args {
		la := strings.ToLower(a)
		switch {
		case la == "/s" || la == "-s":
			c.Action = "saver"
		case la == "/p" || strings.HasPrefix(la, "/p:") || la == "-p":
			c.Action = "saverpreview"
		case la == "/c" || strings.HasPrefix(la, "/c:") || la == "-c":
			c.Action = "saverconfig"
		case la == "--slideshow":
			c.Action = "slideshow"
		case strings.HasPrefix(la, "--wallpaper"):
			c.Action, c.Arg = "wallpaper", strings.TrimPrefix(strings.TrimPrefix(a, "--wallpaper"), "=")
		case strings.HasPrefix(la, "--convert="):
			c.Action, c.Arg = "convert", strings.TrimPrefix(la, "--convert=")
		case strings.HasPrefix(la, "--shrink"):
			c.Action, c.Arg = "shrink", strings.TrimPrefix(strings.TrimPrefix(la, "--shrink"), "=")
		case la == "--clip":
			c.Action = "clip"
		case la == "--mini":
			c.Action = "mini"
		case la == "--tray":
			c.Action = "tray"
		case la == "--mcp": // Claude 연결: 창 없이 켜 둠
			c.Action = "mcp"
		case strings.HasPrefix(la, "mineimageviewer:"): // 알림에서 연 주소
			if strings.Contains(la, "clip") {
				c.Action = "clip"
			}
		case strings.HasPrefix(a, "--"):
		default:
			if a != "" {
				c.Paths = append(c.Paths, a)
			}
		}
	}
	return c
}

func main() {
	base, err := os.UserCacheDir() // Windows: %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	appDir = filepath.Join(base, appName)
	if d := os.Getenv("MIV_DATA"); d != "" { // 시험용
		appDir = d
	}
	os.MkdirAll(appDir, 0755)
	addr := fmt.Sprintf("127.0.0.1:%d", appPort)
	appURL = "http://" + addr + "/"
	cmd := parseArgs(os.Args[1:])
	if cmd.Action == "saverpreview" { // 화면 보호기 미리 보기 칸: 그리지 않음
		return
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// 이미 실행 중: 같은 버전이면 그쪽에 넘기고, 다른 버전이면 끄고 새 버전으로 교체
		v := runningVersion(appURL)
		for i := 0; i < 30 && v == ""; i++ { // 막 켜지는 중 (탐색기에서 여러 장을 한꺼번에 열 때)
			time.Sleep(200 * time.Millisecond)
			v = runningVersion(appURL)
		}
		if v == appVersion {
			if sendCommand(cmd) {
				if cmd.Action == "saver" {
					waitSaver()
				}
				return
			}
		}
		postQuick(appURL + "api/quit")
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
			if err != nil && i%5 == 4 && runningVersion(appURL) == appVersion {
				sendCommand(cmd)
				if cmd.Action == "saver" {
					waitSaver()
				}
				return
			}
		}
		if err != nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	if exe, err := os.Executable(); err == nil {
		os.WriteFile(filepath.Join(appDir, "exe-path.txt"), []byte(exe), 0644)
	}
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
	loadSettings()

	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	static := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/mini" || r.URL.Path == "/saver" {
			b, _ := webFS.ReadFile("web/index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(appVersion)) })
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		w.WriteHeader(204)
		go func() { time.Sleep(300 * time.Millisecond); logf("quit"); shutdown() }()
	})
	mux.HandleFunc("/api/cmd", func(w http.ResponseWriter, r *http.Request) {
		var c command
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			http.Error(w, "bad", 400)
			return
		}
		queueCommand(c)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/log", func(w http.ResponseWriter, r *http.Request) {
		logMu.Lock()
		s := strings.Join(logRing, "\n")
		logMu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, s)
	})
	registerEvents(mux)
	registerSettings(mux)
	registerFiles(mux)
	registerImages(mux)
	registerSave(mux)
	registerBatch(mux)
	registerSystem(mux)
	registerTrayLink(mux)
	registerMCPHold(mux)
	registerMCPImage(mux)
	if cmd.Action == "mcp" {
		mcpHoldAt.Store(time.Now().Unix())
	}

	go idleWatch()
	logf("%s %s listening on %s, data %s, args %q", appName, appVersion, appURL, appDir, os.Args[1:])
	go func() {
		time.Sleep(50 * time.Millisecond)
		if settingBool("resident") || cmd.Action == "tray" {
			startTray()
		}
		queueCommand(cmd)
	}()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	srv.Serve(ln)
}

func shutdown() {
	stopTray()
	closeSaver()
	os.Exit(0)
}

// 창이 모두 닫히고 할 일이 없으면 저절로 끝남 (트레이에 상주하도록 설정했으면 계속 실행)
func idleWatch() {
	last := time.Now()
	for {
		time.Sleep(5 * time.Second)
		if clientCount() > 0 || busy.Load() > 0 || trayActive() || saverActive() || mcpHeld() {
			last = time.Now()
			continue
		}
		if time.Since(last) > idleTimeout {
			logf("창이 닫혀 종료합니다")
			shutdown()
		}
	}
}

func runningVersion(u string) string {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(u + "api/version")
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

func sendCommand(c command) bool {
	allowFg()
	b, _ := json.Marshal(c)
	cl := &http.Client{Timeout: 5 * time.Second}
	resp, err := cl.Post(appURL+"api/cmd", "application/json", bytes.NewReader(b))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 204
}

// 화면 보호기(/s)로 실행된 프로세스는 보호기가 끝날 때까지 살아 있어야 Windows가 끝난 줄 앎
func waitSaver() {
	time.Sleep(3 * time.Second)
	c := &http.Client{Timeout: 3 * time.Second}
	for {
		resp, err := c.Get(appURL + "api/saver/state")
		if err != nil {
			return
		}
		var st struct{ Active bool }
		json.NewDecoder(resp.Body).Decode(&st)
		resp.Body.Close()
		if !st.Active {
			return
		}
		time.Sleep(700 * time.Millisecond)
	}
}

// ---- 명령 모으기: 탐색기에서 여러 장을 골라 열면 파일마다 프로그램이 한 번씩 실행되므로 잠깐 모았다가 한 번에 처리 ----

var cmdQ = struct {
	sync.Mutex
	m map[string]*pendingCmd
}{m: map[string]*pendingCmd{}}

type pendingCmd struct {
	c     command
	timer *time.Timer
}

func queueCommand(c command) {
	if len(c.Paths) == 0 {
		runCommand(c)
		return
	}
	key := c.Action + "|" + c.Arg
	cmdQ.Lock()
	defer cmdQ.Unlock()
	p := cmdQ.m[key]
	if p == nil {
		p = &pendingCmd{c: command{Action: c.Action, Arg: c.Arg}}
		cmdQ.m[key] = p
		p.timer = time.AfterFunc(600*time.Millisecond, func() {
			cmdQ.Lock()
			delete(cmdQ.m, key)
			cc := p.c
			cmdQ.Unlock()
			runCommand(cc)
		})
	} else {
		p.timer.Reset(600 * time.Millisecond)
	}
	for _, x := range c.Paths {
		if ap, err := filepath.Abs(x); err == nil {
			x = ap
		}
		p.c.Paths = append(p.c.Paths, x)
	}
}

func runCommand(c command) {
	logf("명령 %s %s %d개", c.Action, c.Arg, len(c.Paths))
	switch c.Action {
	case "open", "slideshow":
		h := "#/"
		if len(c.Paths) > 0 {
			h = viewHash(c.Paths, c.Action == "slideshow")
		} else if c.Action == "slideshow" {
			h = "#/?ss=1"
		}
		showMain(h)
	case "clip":
		showMain("#/clip")
	case "mini":
		openMini("")
	case "tray":
		startTray()
	case "saver":
		startSaver()
	case "saverconfig":
		showMain("#/settings?sec=saver")
	case "wallpaper":
		go func() {
			busy.Add(1)
			defer busy.Add(-1)
			if err := setWallpaperFiles(c.Paths, c.Arg); err != nil {
				notify("바탕 화면 배경", "설정하지 못했습니다: "+err.Error())
			} else if len(c.Paths) > 1 {
				notify("바탕 화면 배경", fmt.Sprintf("사진 %d장을 바탕 화면 슬라이드쇼로 설정했습니다", len(c.Paths)))
			}
		}()
	case "convert", "shrink":
		go quickConvert(c)
	}
}

// 열 파일(또는 폴더) → 화면 주소
func viewHash(paths []string, slideshow bool) string {
	q := url.Values{}
	if len(paths) == 1 {
		q.Set("path", paths[0])
	} else {
		id := putSessionList(paths)
		q.Set("list", id)
		q.Set("path", paths[0])
	}
	if slideshow {
		q.Set("ss", "1")
	}
	return "#/view?" + q.Encode()
}

// 메인 창이 열려 있으면 그 창에서 열고 앞으로, 없으면 새로 띄움
func showMain(hash string) {
	if sendEvent("main", map[string]any{"type": "nav", "hash": hash}) {
		bringMainWindowFront()
		return
	}
	allowFg()
	openUI(appURL + hash)
	bringMainWindowFront()
	go mainWatchdog(hash)
}

// 창을 띄웠는데 화면이 연결되지 않으면(Edge가 멈춰 빈 창만 남음) 앞으로 끌어와 보고,
// 그래도 안 되면 이 프로그램 전용 Edge를 끝내고 한 번만 다시 띄움
var watchMu sync.Mutex
var watching bool

func mainWatchdog(hash string) {
	watchMu.Lock()
	if watching {
		watchMu.Unlock()
		return
	}
	watching = true
	watchMu.Unlock()
	defer func() { watchMu.Lock(); watching = false; watchMu.Unlock() }()
	wait := func(d time.Duration) bool {
		for t := time.Now(); time.Since(t) < d; time.Sleep(300 * time.Millisecond) {
			if roleConnected("main") {
				return true
			}
		}
		return false
	}
	if wait(10 * time.Second) {
		return
	}
	logf("창이 10초 안에 연결되지 않아 앞으로 가져옴")
	bringMainWindowFront()
	if wait(8 * time.Second) {
		return
	}
	logf("창이 여전히 비어 있어 Edge를 다시 띄움")
	killProfileBrowsers("window")
	time.Sleep(800 * time.Millisecond)
	allowFg()
	openUI(appURL + hash)
	bringMainWindowFront()
	if wait(20 * time.Second) {
		logf("다시 띄운 창 연결됨")
	}
}
