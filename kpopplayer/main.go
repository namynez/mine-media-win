package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

//go:embed web/icon.png
var iconPNG []byte

//go:embed web/hls.min.js
var hlsJS []byte

//go:embed web/android.js
var androidJS []byte

//go:embed web/mcpagent.js
var mcpAgentJS []byte

//go:embed web/mcp-mm.js
var mcpMMJS []byte

//go:embed web/tvnav.js
var tvnavJS []byte

const appVersion = "2.1.105"

// 시험용: MM_TESTPORT 로 포트를 바꿀 수 있음 (PC·폰 엔진을 한 컴퓨터에서 함께 돌려 볼 때)
var appPort = func() int {
	var p int
	if fmt.Sscan(os.Getenv("MM_TESTPORT"), &p); p > 1024 {
		return p
	}
	return 37851
}()

var startMini bool // --mini: 시작하자마자 미니 플레이어로

var (
	appURL   string
	appDir   string
	lastPing atomic.Int64
	logger   *log.Logger
)

const idleTimeout = 3 * time.Minute

// 메인 화면이 닫히며 /api/bye 를 보낸 시각 (다시 연결되면 0)
var byeAt atomic.Int64

func closingUI() bool {
	t := byeAt.Load()
	return t != 0 && time.Since(time.UnixMilli(t)) < 30*time.Second
}

func logf(format string, a ...any) {
	if logger != nil {
		logger.Printf(format, a...)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func stateJSON() map[string]any {
	tools.mu.RLock()
	t := map[string]any{"ready": tools.Ready, "status": tools.Status, "error": tools.Err}
	tools.mu.RUnlock()
	chart.mu.RLock()
	c := map[string]any{
		"source": chart.Source, "basis": chart.Basis, "songs": chart.Songs, "error": chart.Err,
		"fetched": chart.Fetched.Format("15:04"),
	}
	chart.mu.RUnlock()
	return map[string]any{"tools": t, "chart": c}
}

func main() {
	base, err := os.UserCacheDir() // Windows: %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	appDir = filepath.Join(base, "KpopChartPlayer")
	if d := os.Getenv("MM_DATA"); onAndroid && d != "" {
		appDir = d
	}
	os.MkdirAll(appDir, 0755)
	addr := fmt.Sprintf("127.0.0.1:%d", appPort)
	url := "http://" + addr + "/"
	appURL = url
	// 탐색기 오른쪽 클릭: --play "파일·폴더…"(바로 재생) / --add "파일·폴더…"(내 음악에 추가)
	var lmPaths []string
	lmPlay := true
	for i, a := range os.Args[1:] {
		if a == "--mini" || a == "-mini" || a == "/mini" {
			startMini = true
		}
		if a == "--play" || a == "--add" {
			lmPlay = a == "--play"
			for _, p := range os.Args[i+2:] {
				if !strings.HasPrefix(p, "--") {
					lmPaths = append(lmPaths, p)
				}
			}
		}
	}
	startStandby = (hasArg("--standby") || remoteWake) && !onAndroid
	startMCP := mcpStartArg() && !startStandby && !onAndroid
	ln, err := net.Listen("tcp", addr)
	if err != nil && onAndroid { // 안드로이드: 예전 엔진이 아직 포트를 잡고 있으면 끄고 잠깐 기다림
		postQuick(url + "api/quit")
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
		}
		if err != nil {
			fmt.Println("listen:", err)
			os.Exit(1)
		}
	}
	if err != nil {
		// 이미 실행 중: 같은 버전이면 창만 다시 띄우고, 다른(이전) 버전이면 끄고 새 버전으로 바꿔 실행
		v := runningVersion(url)
		if (startStandby || startMCP) && v != "" {
			return // 이미 켜져 있음 (Windows 시작 때 자동 실행 / Claude 연결)
		}
		for i := 0; i < 30 && v == "" && len(lmPaths) > 0; i++ { // 여러 파일을 한꺼번에 열 때 막 켜지는 중일 수 있음
			time.Sleep(200 * time.Millisecond)
			v = runningVersion(url)
		}
		if v == appVersion {
			if len(lmPaths) > 0 {
				b, _ := json.Marshal(map[string]any{"paths": lmPaths, "play": lmPlay})
				c := &http.Client{Timeout: 5 * time.Second}
				if resp, err := c.Post(url+"api/lm/cmd", "application/json", bytes.NewReader(b)); err == nil {
					resp.Body.Close()
				}
				return
			}
			if startMini {
				postQuick(url + "api/mini/open")
			} else if !postShow(url) {
				openUI(url)
			}
			return
		}
		postQuick(url + "api/quit")
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
		}
		if err != nil {
			openUI(url)
			return
		}
		time.Sleep(1500 * time.Millisecond) // 이전 버전의 창(Edge)이 닫힐 시간
	}
	if f, err := os.OpenFile(filepath.Join(appDir, "log.txt"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644); err == nil {
		logger = log.New(f, "", log.LstdFlags)
	}

	setupProcessJob()
	loadResolveCache()
	loadSettings()
	go pruneAudioCache()
	setStatus("시작하는 중…")
	if runtime.GOOS == "ios" {
		go fixOldCAFs() // 예전 모양으로 옮겨 담은 Opus CAF를 아이폰에서 재생되는 모양으로
	}
	if onAndroid {
		androidReady() // 폰: yt-dlp 대신 유튜브 내부 API (ytx.go)
	} else {
		go ensureTools()
	}
	go syncOffline() // 내 리스트 곡 오프라인 보관 확인 (도구 준비 후 시작)
	go chartLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if !isRemote(r) {
			uiOpened() // PC 창이 화면을 불러감
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if !isRemote(r) {
			lastPing.Store(time.Now().Unix())
		}
		writeJSON(w, stateJSON())
	})
	mux.HandleFunc("/api/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		refreshChart()
		writeJSON(w, stateJSON())
	})
	// 곡 정보(a=가수, t=제목, sid=멜론 곡번호)로 유튜브 영상 찾기 — 차트·장르·검색·내 리스트 어디서든 같은 방식
	mux.HandleFunc("/api/resolve", func(w http.ResponseWriter, r *http.Request) {
		song, err := songFromQuery(r)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		res, err := resolveSong(song)
		if err != nil {
			w.WriteHeader(502)
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		startAudio(res.ID) // 브라우저가 요청하기 전에 오디오 내려받기 시작
		out := map[string]any{"id": res.ID, "title": res.Title, "channel": res.Channel, "duration": res.Duration, "from": res.From}
		if g, ok := getGain(res.ID); ok {
			out["gain"] = g // 전에 측정한 음량 보정값
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/prefetch", func(w http.ResponseWriter, r *http.Request) {
		song, err := songFromQuery(r)
		tools.mu.RLock()
		ready := tools.Ready
		tools.mu.RUnlock()
		if err == nil && ready {
			go prefetchSong(song)
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/lyrics", func(w http.ResponseWriter, r *http.Request) {
		song, err := songFromQuery(r)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		dur, _ := strconv.ParseFloat(r.URL.Query().Get("dur"), 64)
		l, err := getLyrics(song, dur)
		if err != nil {
			w.WriteHeader(404)
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, l)
	})
	registerListHandlers(mux)
	registerOfflineHandlers(mux)
	registerMelonHandlers(mux)
	registerGainHandlers(mux)
	mux.HandleFunc("/stream", handleStream)
	registerMiniHandlers(mux)
	registerStorageHandlers(mux)
	registerAudioInfo(mux)
	registerFeatureHandlers(mux)
	registerRadioHandlers(mux)
	registerLocalMusic(mux)
	registerLMAndroid(mux)
	registerSync(mux)
	registerPhone(mux)
	registerRingtone(mux)
	registerExport(mux)
	registerYTVideo(mux)
	registerSilence(mux)
	registerLoud(mux)
	registerSongID(mux)
	registerAudioProgress(mux)
	appMux = mux
	registerRemote(mux)
	registerStandby(mux)
	registerTrayLink(mux)
	registerMCPHold(mux)
	registerMCPUI(mux)
	registerWinMenu(mux)
	if len(lmPaths) > 0 {
		lmQueue(lmPaths, lmPlay)
	}
	for path, b := range map[string][]byte{"/mcpagent.js": mcpAgentJS, "/mcp-mm.js": mcpMMJS} {
		b := b
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
		})
	}
	mux.HandleFunc("/tvnav.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(tvnavJS)
	})
	mux.HandleFunc("/android.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(androidJS)
	})
	mux.HandleFunc("/hls.min.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(hlsJS)
	})
	icon := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(iconPNG)
	}
	mux.HandleFunc("/icon.png", icon)
	mux.HandleFunc("/favicon.ico", icon)
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(appVersion))
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		byeAt.Store(0)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/bye", func(w http.ResponseWriter, r *http.Request) {
		// 창이 닫히거나 새로고침될 때: 15초 안에 다시 연결되지 않으면 종료
		lastPing.Store(time.Now().Add(-idleTimeout + 15*time.Second).Unix())
		byeAt.Store(time.Now().UnixMilli())
		w.WriteHeader(204)
	})
	// 두 번째로 실행했을 때: 새 창을 또 만들지 않고 열려 있는 창을 앞으로 (창이 없으면 새로 엶)
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		go func() {
			if time.Since(time.Unix(lastPing.Load(), 0)) < 25*time.Second && showMainWindow() {
				return
			}
			openUIOnce(appURL)
		}()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		w.WriteHeader(204)
		byeAt.Store(time.Now().UnixMilli())
		go func() { trayRelease(); miniShutdown(); time.Sleep(300 * time.Millisecond); logf("quit"); os.Exit(0) }()
	})

	// 시작 직후에는 창이 뜰 시간을 넉넉히 줌
	lastPing.Store(time.Now().Add(time.Minute).Unix())
	go func() {
		for {
			time.Sleep(5 * time.Second)
			if time.Since(time.Unix(lastPing.Load(), 0)) > idleTimeout && !standbyOn() && !mcpHeld() && !onAndroid { // 폰: 앱(서비스)이 끝낼 때까지 계속 // 리모컨 대기 중이면 트레이에 남음
				logf("창이 닫혀 종료합니다")
				miniShutdown()
				time.Sleep(150 * time.Millisecond)
				os.Exit(0)
			}
		}
	}()

	logf("listening on %s, data dir %s", url, appDir)
	if startStandby {
		if !standbyOn() {
			logf("--standby: 폰으로 조작(리모컨 대기)이 꺼져 있어 끝냅니다")
			setAutoStart(false)
			return
		}
		lastPing.Store(time.Now().Add(-time.Hour).Unix()) // 창 없이 대기 (폰에서 곡을 고르면 창을 엶)
		logf("리모컨 대기 모드로 시작")
	} else if startMCP {
		lastPing.Store(time.Now().Add(-time.Hour).Unix()) // 창 없이 (곡을 틀라는 명령이 오면 창을 엶)
		mcpHoldAt.Store(time.Now().Unix())
		logf("Claude 연결(MCP)로 창 없이 시작")
	} else if !onAndroid {
		go openUIOnce(url)
	}
	startMiniWatcher()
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
