package main

// MineMedia 트레이 — 음악·TubeDeck·사진 뷰어·PC 리모컨의 트레이 아이콘을 하나로 모아 줌.
//
//   - 설치 폴더에서 어떤 프로그램이 깔려 있는지 보고(exe가 있는 것만) 메뉴에 넣음
//   - 켜진 프로그램은 각자 알려 주는 메뉴(/api/tray/menu)를 하위 메뉴로, 누르면 그 프로그램에 전달(/api/tray/do)
//   - 꺼진 프로그램은 누르면 실행
//   - '모두 꺼도 트레이에 남기기'(기본 켬): 켜 두면 Windows 시작할 때 같이 켜지고 실행기로 남음.
//     끄면 켜진 프로그램이 하나도 없을 때 저절로 끝남
//   - 각 프로그램은 트레이가 필요할 때 이 프로그램이 없으면 실행하고, 알림(풍선)도 이쪽으로 보냄
//   - 한 번에 하나만 실행 (127.0.0.1:37890)

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	appName    = "MineMediaTray"
	appVersion = "1.7.1"
	hostAddr   = "127.0.0.1:37890"
	trayHeader = "X-MineMedia-Tray"
)

type appDef struct {
	Key  string
	Name string
	Dir  string
	Exe  string
	Port int
}

// 메뉴 순서
var apps = []appDef{
	{"music", "Music", "MineMusicPlayer", "MineMusicPlayer.exe", 37851},
	{"tubedeck", "TubeDeck", "TubeDeck", "MineTubeDeck.exe", 37861},
	{"viewer", "ImageViewer", "MineImageViewer", "MineImageViewer.exe", 37871},
	{"pc", "RemoteCtrl", "PCRemote", "MinePCRemote.exe", 37881},
}

type menuItem struct {
	ID       int    `json:"id"`
	Label    string `json:"label,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Sep      bool   `json:"sep,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Toggle   bool   `json:"toggle,omitempty"` // 켜고 끄는 설정 (트레이 창에서 스위치로)
}

type appMenu struct {
	Tip   string     `json:"tip,omitempty"`
	Items []menuItem `json:"items"`
}

type appState struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Installed bool     `json:"installed"`
	Running   bool     `json:"running"`
	Menu      *appMenu `json:"menu,omitempty"`
	def       appDef
}

var (
	dataDir string
	baseDir string // 설치 폴더 (이 exe가 있는 곳)
	logger  *log.Logger
	started = time.Now()
	client  = &http.Client{Timeout: 900 * time.Millisecond}
)

func logf(f string, a ...any) {
	if logger != nil {
		logger.Printf(f, a...)
	}
}

// ---------- 설정 ----------

var cfg struct {
	sync.Mutex
	Stay   bool  `json:"stay"`              // 모두 꺼도 트레이에 남기기 (Windows 시작할 때 켜기)
	AIMini *bool `json:"ai_mini,omitempty"` // AI 가 일할 때 작은 창(항상 위)으로 보이기 (기본 켬)
	Voice  *bool `json:"voice,omitempty"`   // 음성 명령 단축키 (기본 켬)
	ActBar *bool `json:"act_bar,omitempty"` // Claude 작업 중 표시 (기본 켬)
}

func actBarOn() bool {
	cfg.Lock()
	defer cfg.Unlock()
	return cfg.ActBar == nil || *cfg.ActBar
}

func setActBar(on bool) {
	cfg.Lock()
	cfg.ActBar = &on
	cfg.Unlock()
	saveCfg()
	guiActUpdate()
}

func aiMiniOn() bool {
	cfg.Lock()
	defer cfg.Unlock()
	return cfg.AIMini == nil || *cfg.AIMini
}

func setAIMini(on bool) {
	cfg.Lock()
	cfg.AIMini = &on
	cfg.Unlock()
	saveCfg()
}

func cfgPath() string { return filepath.Join(dataDir, "settings.json") }

func loadCfg() (first bool) {
	cfg.Lock()
	defer cfg.Unlock()
	b, err := os.ReadFile(cfgPath())
	if err != nil {
		cfg.Stay = true // 처음: 기본은 실행기로 남기기
		return true
	}
	json.Unmarshal(b, &cfg)
	return false
}

func saveCfg() {
	cfg.Lock()
	// (1.1.11 까지는 stay 만 저장해서 '작은 창으로 보기'를 꺼도 다시 켜면 켜져 있었음)
	b, _ := json.MarshalIndent(struct {
		Stay   bool  `json:"stay"`
		AIMini *bool `json:"ai_mini,omitempty"`
		Voice  *bool `json:"voice,omitempty"`
		ActBar *bool `json:"act_bar,omitempty"`
	}{cfg.Stay, cfg.AIMini, cfg.Voice, cfg.ActBar}, "", "  ")
	cfg.Unlock()
	os.WriteFile(cfgPath(), b, 0644)
}

func stayOn() bool {
	cfg.Lock()
	defer cfg.Unlock()
	return cfg.Stay
}

func setStay(on bool) {
	cfg.Lock()
	cfg.Stay = on
	cfg.Unlock()
	saveCfg()
	setRunAtLogin(on)
	logf("모두 꺼도 트레이에 남기기: %v", on)
}

// ---------- 프로그램 상태 ----------

func exePath(a appDef) string { return filepath.Join(baseDir, a.Dir, a.Exe) }

func isInstalled(a appDef) bool {
	st, err := os.Stat(exePath(a))
	return err == nil && !st.IsDir()
}

// 켜져 있으면 그 프로그램의 트레이 메뉴. 예전 판(메뉴 API 없음)이면 '열기'만
func queryApp(a appDef) (*appMenu, bool) {
	base := fmt.Sprintf("http://127.0.0.1:%d", a.Port)
	resp, err := client.Get(base + "/api/tray/menu")
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		var m appMenu
		if json.NewDecoder(resp.Body).Decode(&m) == nil {
			return &m, true
		}
	}
	return &appMenu{Items: []menuItem{{ID: 1, Label: "열기"}}}, true
}

var stateMu sync.Mutex
var lastStates []appState

// 모든 프로그램 상태 (동시에 물어봄)
func collect() []appState {
	out := make([]appState, len(apps))
	var wg sync.WaitGroup
	for i, a := range apps {
		out[i] = appState{Key: a.Key, Name: a.Name, def: a, Installed: isInstalled(a)}
		wg.Add(1)
		go func(i int, a appDef) {
			defer wg.Done()
			m, ok := queryApp(a)
			out[i].Running, out[i].Menu = ok, m
			if ok {
				out[i].Installed = true // 설치 폴더 밖에서 따로 실행한 것도 보여 줌
			}
		}(i, a)
	}
	wg.Wait()
	stateMu.Lock()
	lastStates = out
	stateMu.Unlock()
	return out
}

func doItem(a appDef, id int) {
	allowFg()
	b, _ := json.Marshal(map[string]int{"id": id})
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/tray/do", a.Port), bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(trayHeader, "1")
	resp, err := client.Do(req)
	if err != nil {
		logf("%s 메뉴 %d 전달 실패: %v", a.Key, id, err)
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode == 404 && id == 1 { // 예전 판: 다시 실행하면 창이 뜸
		launch(a)
	}
}

func launch(a appDef) {
	allowFg()
	p := exePath(a)
	cmd := exec.Command(p)
	cmd.Dir = filepath.Dir(p)
	if err := cmd.Start(); err != nil {
		logf("%s 실행 실패: %v", a.Key, err)
		guiNotify("실행하지 못했어요", a.Name+": "+err.Error())
		return
	}
	logf("%s 실행", a.Key)
	go cmd.Wait()
}

func quitApp(a appDef) {
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/quit", a.Port), nil)
	req.Header.Set(trayHeader, "1")
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}

func appByKey(k string) (appDef, bool) {
	for _, a := range apps {
		if a.Key == k {
			return a, true
		}
	}
	return appDef{}, false
}

// ---------- 메뉴에서 고른 것 처리 (메뉴 번호: 프로그램 i → 1000*(i+1)+항목, 999 = 실행) ----------

const (
	idStay    = 1
	idQuitAll = 2
	idQuitMe  = 3
	idLaunch  = 999
)

func menuPick(id int) {
	switch {
	case id == idStay:
		setStay(!stayOn())
		refreshTip()
	case id == idQuitAll:
		for _, s := range collect() {
			if s.Running {
				quitApp(s.def)
			}
		}
		time.Sleep(1500 * time.Millisecond)
		refreshTip()
		if !stayOn() {
			quit()
		}
	case id == idQuitMe:
		quit()
	case id == idAIProg:
		guiAIShow()
	case id >= 1000:
		i, item := id/1000-1, id%1000
		if i < 0 || i >= len(apps) {
			return
		}
		if item == idLaunch {
			launch(apps[i])
		} else {
			doItem(apps[i], item)
		}
		go func() { time.Sleep(1200 * time.Millisecond); refreshTip() }()
	}
}

func quit() {
	logf("끝냄")
	guiQuit()
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}

// ---------- 알림 ----------

var pending struct {
	sync.Mutex
	app string
}

// 풍선을 누르면: 알림을 보낸 프로그램에 900번 (그 알림의 동작, 없으면 창 열기)
func balloonClicked() {
	pending.Lock()
	k := pending.app
	pending.app = ""
	pending.Unlock()
	if k == "ai" {
		guiAIShow()
		return
	}
	if a, ok := appByKey(k); ok {
		go doItem(a, 900)
	}
}

// ---------- 툴팁·자동 종료 ----------

var tipMu sync.Mutex
var lastTip string

func refreshTip() {
	ss := collect()
	var lines []string
	for _, s := range ss {
		if !s.Running {
			continue
		}
		// 프로그램이 알려 준 지금 상태 (예: "TubeDeck — 오프라인 저장 중 45%")
		if s.Menu != nil && strings.Contains(s.Menu.Tip, " — ") {
			lines = append(lines, s.Menu.Tip)
		} else {
			lines = append(lines, s.Name)
		}
	}
	if p := aiCur(); p.Phase == "setup" || p.Phase == "models" {
		lines = append(lines, p.Short)
	}
	if p := aiCur(); p.Rec != "" {
		lines = append([]string{"● " + p.Rec}, lines...)
	}
	if p := aiCur(); len(p.Work) > 0 && p.Phase != "models" {
		w := p.Work[0]
		l := "AI: " + w.Title
		if w.Percent >= 0 {
			l += fmt.Sprintf(" %.0f%%", w.Percent)
		}
		if len(p.Work) > 1 {
			l += fmt.Sprintf(" 외 %d", len(p.Work)-1)
		}
		lines = append(lines, l)
	}
	tip := "MineMedia"
	switch {
	case len(lines) == 1:
		tip = lines[0]
	case len(lines) > 1:
		tip = "MineMedia\n" + strings.Join(lines, "\n")
	}

	tipMu.Lock()
	changed := tip != lastTip
	lastTip = tip
	tipMu.Unlock()
	if changed {
		guiTip(tip)
	}
}

func runningCount() int {
	n := 0
	for _, s := range collect() {
		if s.Running {
			n++
		}
	}
	return n
}

func watch() {
	emptySince := time.Time{}
	for {
		time.Sleep(2 * time.Second) // 툴팁의 상태(오프라인 저장 진행률 등)를 자주 바꿈
		refreshTip()
		n := 0
		if p := aiCur(); p.Phase == "setup" || p.Phase == "models" { // AI 받는 동안은 트레이를 남김 (진행 보기)
			n++
		}
		stateMu.Lock()
		for _, s := range lastStates {
			if s.Running {
				n++
			}
		}
		stateMu.Unlock()
		if n > 0 || stayOn() {
			emptySince = time.Time{}
			continue
		}
		if emptySince.IsZero() {
			emptySince = time.Now()
		}
		// 켜진 프로그램이 없고 남기기도 꺼져 있으면 끝냄 (막 켜졌을 때는 프로그램이 뜰 시간을 줌)
		if time.Since(emptySince) > 8*time.Second && time.Since(started) > 15*time.Second {
			logf("켜진 프로그램이 없어 끝냄")
			quit()
		}
	}
}

// ---------- 로컬 API (각 프로그램이 부름) ----------

func serve(ln net.Listener) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(appVersion)) })
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(map[string]any{"apps": collect(), "stay": stayOn(), "version": appVersion})
	})
	// 알림: {"app":"pc","title":"...","text":"..."}
	mux.HandleFunc("/api/notify", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get(trayHeader) == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ App, Title, Text string }
		json.NewDecoder(r.Body).Decode(&b)
		pending.Lock()
		pending.app = b.App
		pending.Unlock()
		guiNotify(b.Title, b.Text)
		w.WriteHeader(204)
	})
	// 메뉴 고르기 (시험·설치 프로그램용): {"id":1001}
	mux.HandleFunc("/api/pick", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get(trayHeader) == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ ID int }
		json.NewDecoder(r.Body).Decode(&b)
		go menuPick(b.ID)
		w.WriteHeader(204)
	})
	// 화면 녹화 조절 상자 띄우기 (Claude 의 record_box): {"window":"제목 일부 또는 hwnd"}
	mux.HandleFunc("/api/recbox", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get(trayHeader) == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ Window string }
		json.NewDecoder(r.Body).Decode(&b)
		recOpen(b.Window)
		w.WriteHeader(204)
	})
	voiceEditRoutes(mux) // '내 명령' 편집 창
	actRoutes(mux)       // Claude 작업 중 표시
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST", 405)
			return
		}
		w.WriteHeader(204)
		go quit()
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	srv.Serve(ln)
}

func main() {
	exe, _ := os.Executable()
	baseDir = filepath.Dir(exe)
	if d := os.Getenv("MINEMEDIA_DIR"); d != "" { // 시험용
		baseDir = d
	}
	cd, _ := os.UserCacheDir() // Windows: %LOCALAPPDATA%
	dataDir = filepath.Join(cd, appName)
	os.MkdirAll(dataDir, 0755)
	if f, err := os.OpenFile(filepath.Join(dataDir, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644); err == nil {
		logger = log.New(f, "", log.LstdFlags)
	}

	if d := os.Getenv("MINEMEDIA_UI_DUMP"); d != "" { // 시험: 화면을 그림 파일로
		uiDump(d)
		return
	}
	ln, err := net.Listen("tcp", hostAddr)
	if err != nil { // 이미 켜져 있음
		return
	}
	first := loadCfg()
	startup := len(os.Args) > 1 && os.Args[1] == "--startup"
	if startup && !stayOn() {
		return
	}
	if first {
		saveCfg()
	}
	setRunAtLogin(stayOn()) // 실행 파일 위치가 바뀌어도 맞춰 둠
	logf("%s %s 시작 (설치 폴더 %s, 남기기 %v)", appName, appVersion, baseDir, stayOn())
	go serve(ln)
	go aiWatch()
	go voiceCfgWatch()
	voiceCmdsInit()
	go wakeManager()
	go func() {
		refreshTip()
		watch()
	}()
	guiRun() // 트레이 아이콘·메뉴 (끝날 때까지)
}
