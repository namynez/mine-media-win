package main

// ===== MinePCRemote: 폰으로 이 PC(Windows)를 조작 =====
//
//   - 폰이 터치패드·키보드가 되어 마우스·키·미디어 키·볼륨·전원을 조작함 (화면은 폰으로 보내지 않음)
//   - 연결·등록·이름 주소·트레이 대기는 Mine-Media의 다른 리모컨(음악·TubeDeck)과 같은 방식
//   - 37881: 이 PC 안에서만 열리는 연결 창 / 37882: 같은 네트워크의 폰이 들어오는 주소

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	appPort    = 37881
	appVersion = "1.2.4"
	appTitle   = "MinePCRemote" // 연결 창 제목에 들어가는 표시 (이미 열린 창을 찾을 때 씀)
)

var (
	appDir string
	appURL string
	logger *log.Logger
	appMux *http.ServeMux
)

//go:embed web
var webFS embed.FS

var phoneHTML, pcHTML []byte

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

func main() {
	base, err := os.UserCacheDir() // Windows: %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	appDir = filepath.Join(base, "MinePCRemote")
	os.MkdirAll(appDir, 0755)
	addr := fmt.Sprintf("127.0.0.1:%d", appPort)
	appURL = "http://" + addr + "/"
	startStandby = hasArg("--standby") || remoteWake
	// 설치 프로그램에서: Windows 시작할 때 실행 켜기/끄기만 하고 끝냄
	if hasArg("--autostart-on") || hasArg("--autostart-off") {
		rmLoad()
		rm.Lock()
		rm.AutoStart = hasArg("--autostart-on")
		rmSaveLocked()
		rm.Unlock()
		setAutoStart(hasArg("--autostart-on"))
		return
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// 이미 실행 중: 같은 버전이면 연결 창만 앞으로, 다른 버전이면 끄고 이 버전으로 바꿈
		v := runningVersion(appURL)
		for i := 0; i < 15 && v == ""; i++ {
			time.Sleep(200 * time.Millisecond)
			v = runningVersion(appURL)
		}
		if startStandby && v != "" {
			return
		}
		if v == appVersion {
			if !postShow(appURL) {
				openUI(appURL)
			}
			return
		}
		postQuick(appURL + "api/quit")
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
		}
		if err != nil {
			openUI(appURL)
			return
		}
	}
	if f, err := os.OpenFile(filepath.Join(appDir, "log.txt"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644); err == nil {
		logger = log.New(f, "", log.LstdFlags)
	}
	logf("MinePCRemote %s 시작 (%s)", appVersion, addr)
	phoneHTML, _ = webFS.ReadFile("web/phone.html")
	pcHTML, _ = webFS.ReadFile("web/pc.html")
	loadSettings()
	pointerRecover() // 지난번에 포인터를 크게 한 채로 꺼졌으면 원래대로

	mux := http.NewServeMux()
	appMux = mux
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		if !isRemote(r) {
			uiOpened() // PC 창이 화면을 불러감
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(pcHTML)
	})
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/icon.png")
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(b)
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"version": appVersion})
	})
	// 두 번째로 실행했을 때: 연결 창을 앞으로 (없으면 새로 엶)
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		go showWindow()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(150 * time.Millisecond); standbyQuit() }()
	})

	rmOnNewDevice = func(name string) {
		if pcSettings().Notify {
			trayNotify("새 폰이 연결됐어요", name+" 에서 이 PC를 조작할 수 있어요.")
		}
	}
	registerRemote(mux)
	registerAppCtl(mux)
	btStart() // 블루투스로도 폰 앱 연결
	// PC 리모컨은 늘 켜져 있음 (끄려면 프로그램을 끝냄)
	rm.Lock()
	rm.On, rm.NoStandby = true, false
	rmSaveLocked()
	rm.Unlock()
	go rmStart()
	registerStandby(mux)
	registerTrayLink(mux)
	registerPC(mux)

	go func() {
		srv := &http.Server{Handler: localOnly(mux), ReadHeaderTimeout: 10 * time.Second}
		if err := srv.Serve(ln); err != nil {
			logf("serve: %v", err)
		}
	}()
	if !startStandby {
		go openUIOnce(appURL)
	} else {
		logf("Windows 시작 때 트레이에서 대기")
	}
	select {}
}

// 37881은 이 PC 안에서만 (다른 사이트가 몰래 부르지 못하게 Host도 확인)
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if ip == nil || !ip.IsLoopback() {
			http.Error(w, "이 PC에서만 열 수 있어요", 403)
			return
		}
		h := r.Host
		if i := strings.LastIndex(h, ":"); i >= 0 {
			h = h[:i]
		}
		if h != "127.0.0.1" && h != "localhost" {
			http.Error(w, "forbidden", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func runningVersion(url string) string {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(url + "api/version")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var v struct{ Version string }
	json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v)
	return v.Version
}

func postQuick(u string) {
	c := &http.Client{Timeout: 2 * time.Second}
	if resp, err := c.Post(u, "application/json", nil); err == nil {
		resp.Body.Close()
	}
}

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

// 연결 창이 열려 있으면 앞으로, 없으면 새로
func showWindow() {
	if bringWindowFront(appTitle) {
		return
	}
	openUIOnce(appURL)
}
