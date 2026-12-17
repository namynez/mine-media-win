package main

import (
	"context"
	"fmt"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // 안드로이드: 시간대 정보를 프로그램 안에 넣어 둠
)

// 안드로이드 앱(MineMusicPlayer for Android) 안에서 도는지: 앱이 이 프로그램을 띄우며 MM_ANDROID=1 을 줌
//   MM_DATA    : 앱 데이터 폴더 (목록·설정·받은 소리)
//   MM_STORAGE : 폰 저장소 (/storage/emulated/0) — 폰의 음악 파일, PC에서 받은 '내 음악'
//   MM_DNS     : 폰의 DNS 서버 (안드로이드에는 /etc/resolv.conf 가 없음)
// 아이폰·아이패드(MineMusic for iOS)도 폰 앱과 같은 길(yt-dlp 등 PC 도구 없이)
var onAndroid = runtime.GOOS == "android" || runtime.GOOS == "ios" || os.Getenv("MM_ANDROID") == "1"

func init() {
	if !onAndroid {
		return
	}
	// 엔진이 멈추는 오류가 나면 그 내용을 crash.txt 에 남김 (앱 기록 꺼내기로 볼 수 있게)
	if d := os.Getenv("MM_DATA"); d != "" {
		os.MkdirAll(d, 0755)
		if f, err := os.OpenFile(filepath.Join(d, "crash.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
			debug.SetCrashOutput(f, debug.CrashOptions{})
		}
	}
	if runtime.GOOS == "ios" { // iOS는 시스템 DNS를 그대로 씀
		return
	}
	var servers []string
	for _, s := range strings.Split(os.Getenv("MM_DNS"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			if !strings.Contains(s, ":") || strings.Count(s, ":") > 1 && !strings.HasPrefix(s, "[") {
				s = net.JoinHostPort(strings.Trim(s, "[]"), "53")
			}
			servers = append(servers, s)
		}
	}
	servers = append(servers, "8.8.8.8:53", "1.1.1.1:53")
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			var last error
			for _, s := range servers {
				c, err := d.DialContext(ctx, network, s)
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		},
	}
}

// 폰 저장소 (없으면 빈 문자열)
func phoneStorage() string {
	if s := os.Getenv("MM_STORAGE"); s != "" {
		return s
	}
	if onAndroid {
		return "/storage/emulated/0"
	}
	return ""
}

// PC에서 받은 '내 음악' 파일을 두는 곳: 음악/MineMusic (다른 음악 앱에서도 보임)
func phoneSyncDir() string {
	if s := phoneStorage(); s != "" {
		return filepath.Join(s, "Music", "MineMusic")
	}
	return filepath.Join(appDir, "pcmusic")
}

// 폰의 '내 음악'으로 읽는 기본 폴더
func phoneMusicDirs() []string {
	s := phoneStorage()
	if s == "" {
		return nil
	}
	var out []string
	for _, d := range []string{"Music", "Download", "Recordings", "Audiobooks", "Podcasts"} {
		p := filepath.Join(s, d)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

// 안드로이드 엔진 준비: 도구(yt-dlp)가 필요 없음
func androidReady() {
	tools.mu.Lock()
	tools.Ready = true
	tools.Status = ""
	tools.Err = ""
	tools.mu.Unlock()
}

// ---------- 폰의 연결 상태: 내 리스트 곡 보관(자동 받기)은 기본으로 Wi-Fi에서만 ----------

var (
	phoneNetMu sync.Mutex
	phoneNet   string // wifi | cell | none | "" (모름)
	phoneCfg   = struct {
		OffCell bool `json:"offCell"` // 모바일 데이터에서도 보관 곡 받기 (절약 모드일 때만 따짐)
		// 모바일 데이터 절약 모드: 끄면(기본) 모바일 데이터에서도 Wi-Fi처럼 제한 없이. 켜면 아래 설정대로 (Wi-Fi에서는 늘 원래대로)
		CellSaver bool `json:"cellSaver"`
		CellChartPre bool   `json:"cellChartPre"` // 차트 곡 미리 검색·상위 곡 소리 미리 받기 (기본 끔)
		CellNext     string `json:"cellNext"`     // 다음 곡 미리 받기: two(두 곡) | one(절반 들은 뒤 한 곡, 기본) | off
		CellDefer    bool   `json:"cellDefer"`    // 안 쓸 때(재생 안 함 + 화면 꺼짐) 차트 새로 받기 미루기 (기본 켬)
		CellNotice   bool   `json:"cellNotice"`   // 모바일 데이터로 바뀌면 알려 주기 (기본 켬)
		CellLowQ     bool   `json:"cellLowQ"`     // 절약 음질(약 48kbps) (기본 끔)
	}{CellNext: "one", CellDefer: true, CellNotice: true}
	offWaitWifi atomic.Bool
)

func phoneCfgPath() string { return filepath.Join(appDir, "phone.json") }

func loadPhoneCfg() {
	if b, err := os.ReadFile(phoneCfgPath()); err == nil {
		json.Unmarshal(b, &phoneCfg)
	}
}

// 지금 보관 곡을 받아도 되는지 (안드로이드가 아니면 항상)
var engineStart = time.Now()

func offNetOK() bool {
	if !onAndroid {
		return true
	}
	// 켠 직후(1분 30초)와 유튜브가 막았을 때는 자동 받기를 미룸 — 듣는 곡이 먼저
	if time.Since(engineStart) < 90*time.Second || ytxLimited() {
		return false
	}
	phoneNetMu.Lock()
	defer phoneNetMu.Unlock()
	if phoneNet == "cell" && phoneCfg.CellSaver && !phoneCfg.OffCell {
		offWaitWifi.Store(true)
		return false
	}
	if phoneNet == "none" {
		return false
	}
	offWaitWifi.Store(false)
	return true
}

func registerPhone(mux *http.ServeMux) {
	if !onAndroid {
		return
	}
	loadPhoneCfg()
	registerDataSaver(mux)
	go func() { // 켜고 1분 40초 뒤, 그 뒤로 15분마다 남은 리스트 곡 보관
		time.Sleep(100 * time.Second)
		for {
			syncOffline()
			time.Sleep(15 * time.Minute)
		}
	}()
	// 문제 기록 꺼내기: PC에서 USB(adb forward)로 (릴리스 앱은 파일을 직접 못 꺼냄) — 폰 안(127.0.0.1)에서만 열림
	tail := func(w http.ResponseWriter, files ...string) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		for _, f := range files {
			b, _ := os.ReadFile(filepath.Join(appDir, f))
			if len(b) > 40000 {
				b = b[len(b)-40000:]
			}
			io.WriteString(w, "===== "+f+" =====\n")
			w.Write(b)
			io.WriteString(w, "\n")
		}
	}
	mux.HandleFunc("/api/logfile", func(w http.ResponseWriter, r *http.Request) { tail(w, "log.txt") })
	mux.HandleFunc("/api/applog", func(w http.ResponseWriter, r *http.Request) { tail(w, "app-log.txt", "engine-out.txt") })
	// 화면(WebView)에서 생긴 재생 오류를 엔진 기록에 남김
	mux.HandleFunc("/api/phone/log", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 2000))
		logf("화면: %s", strings.TrimSpace(string(b)))
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/crash", func(w http.ResponseWriter, r *http.Request) { tail(w, "crash.txt") })
	// 앱(서비스)이 연결이 바뀔 때마다 알려 줌
	mux.HandleFunc("/api/phone/net", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Type string }
		json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&b)
		phoneNetMu.Lock()
		old := phoneNet
		phoneNet = b.Type
		phoneNetMu.Unlock()
		if old != b.Type && b.Type == "wifi" {
			go syncOffline()       // Wi-Fi에 붙으면 남은 보관 곡 받기
			go backgroundResolve() // 모바일 데이터에서 미뤄 둔 차트 곡 미리 준비
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/phone/cfg", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			phoneNetMu.Lock()
			json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&phoneCfg)
			b, _ := json.Marshal(phoneCfg)
			phoneNetMu.Unlock()
			os.WriteFile(phoneCfgPath(), b, 0644)
			go syncOffline()
		}
		phoneNetMu.Lock()
		defer phoneNetMu.Unlock()
		c := phoneCfg
		writeJSON(w, map[string]any{"offCell": c.OffCell, "cellSaver": c.CellSaver, "net": phoneNet, "waitWifi": offWaitWifi.Load(),
			"cellChartPre": c.CellChartPre, "cellNext": c.CellNext, "cellDefer": c.CellDefer, "cellNotice": c.CellNotice, "cellLowQ": c.CellLowQ,
			"use": dataUse()})
	})
}

// 폰에서 처음 쓰는 길(유튜브 직접 받기·동기화)에서 예상 못 한 오류가 나도 엔진 전체가 멈추지 않게: 오류로 바꾸고 기록
func safeRun(name string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logf("오류(%s): %v\n%s", name, r, debug.Stack())
			err = fmt.Errorf("내부 오류: %v", r)
		}
	}()
	return fn()
}
