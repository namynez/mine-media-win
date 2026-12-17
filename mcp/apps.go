package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type app struct {
	Key, Name string
	Port      int
	ExeRel    string // 설치 폴더 안 위치
	DataName  string // %LOCALAPPDATA% 안 데이터 폴더 (exe-path.txt)
	mu        sync.Mutex
	usedAt    time.Time
}

var (
	appTD   = &app{Key: "td", Name: "TubeDeck", Port: 37861, ExeRel: `TubeDeck\MineTubeDeck.exe`, DataName: "TubeDeck"}
	appMM   = &app{Key: "mm", Name: "MineMusic", Port: 37851, ExeRel: `MineMusicPlayer\MineMusicPlayer.exe`, DataName: "KpopChartPlayer"}
	appIV   = &app{Key: "iv", Name: "MineImageViewer", Port: 37871, ExeRel: `MineImageViewer\MineImageViewer.exe`, DataName: "MineImageViewer"}
	allApps = []*app{appTD, appMM, appIV}
)

func init() {
	// 시험용: MINEMEDIA_PORT_TD=… 로 포트 바꾸기
	for _, a := range allApps {
		if p, err := strconv.Atoi(os.Getenv("MINEMEDIA_PORT_" + strings.ToUpper(a.Key))); err == nil && p > 1024 {
			a.Port = p
		}
	}
}

func (a *app) base() string { return fmt.Sprintf("http://127.0.0.1:%d", a.Port) }

func dataDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "MineMedia")
}

func exeDir() string {
	if e, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(e); err == nil {
			e = r
		}
		return filepath.Dir(e)
	}
	return "."
}

func (a *app) exePath() string {
	var cands []string
	if p := os.Getenv("MINEMEDIA_EXE_" + strings.ToUpper(a.Key)); p != "" {
		cands = append(cands, p)
	}
	rel := filepath.FromSlash(strings.ReplaceAll(a.ExeRel, `\`, "/"))
	cands = append(cands, filepath.Join(exeDir(), rel))
	if base, err := os.UserCacheDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(base, a.DataName, "exe-path.txt")); err == nil {
			cands = append(cands, strings.TrimSpace(string(b)))
		}
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		cands = append(cands, filepath.Join(pf, "MineMedia", rel))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

var quick = &http.Client{Timeout: 1500 * time.Millisecond}

func (a *app) up() string {
	resp, err := quick.Get(a.base() + "/api/version")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if resp.StatusCode != 200 {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

// 쓰기 전에: 켜져 있는지 보고, 꺼져 있으면 창 없이(--mcp) 켬
func (a *app) ensure() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.usedAt = time.Now()
	if a.up() != "" {
		go a.hold()
		return nil
	}
	exe := a.exePath()
	if exe == "" {
		return fmt.Errorf("%s 이(가) 설치되어 있지 않거나 찾지 못했습니다 (MineMedia 설치 파일에서 %s 를 골라 설치하세요)", a.Name, a.Name)
	}
	logf("%s 켜기: %s --mcp", a.Name, exe)
	cmd, err := startDetached(exe, filepath.Dir(exe), "--mcp")
	if err != nil {
		return fmt.Errorf("%s 을(를) 켜지 못했습니다: %v", a.Name, err)
	}
	go cmd.Wait()
	for i := 0; i < 100; i++ {
		time.Sleep(250 * time.Millisecond)
		if a.up() != "" {
			go a.hold()
			return nil
		}
	}
	return fmt.Errorf("%s 이(가) 25초 안에 켜지지 않았습니다", a.Name)
}

func (a *app) hold() {
	if resp, err := quick.Post(a.base()+"/api/mcp/hold", "text/plain", nil); err == nil {
		resp.Body.Close()
	}
}

// 화면(창)이 열려 있는지
func (a *app) uiOpen() bool {
	resp, err := quick.Get(a.base() + "/api/mcp/hold")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var v struct{ UI bool }
	json.NewDecoder(resp.Body).Decode(&v)
	return v.UI
}

// 최근 15분 안에 쓴 앱은 1분마다 "아직 쓰는 중" 신호 (창이 없어도 저절로 꺼지지 않게)
func holdLoop() {
	for {
		time.Sleep(60 * time.Second)
		for _, a := range allApps {
			a.mu.Lock()
			recent := !a.usedAt.IsZero() && time.Since(a.usedAt) < 15*time.Minute
			a.mu.Unlock()
			if recent || (a == appTD && aiBusy()) { // AI 도우미가 유튜브 영상을 읽는 동안은 TubeDeck 중계가 필요
				a.hold()
			}
		}
	}
}

// ---- HTTP ----

var client = &http.Client{Timeout: 120 * time.Second}

type httpErr struct {
	Code int
	Msg  string
}

func (e *httpErr) Error() string { return e.Msg }

func (a *app) do(method, path string, body any, timeout time.Duration) ([]byte, http.Header, error) {
	if err := a.ensure(); err != nil {
		return nil, nil, err
	}
	var rd io.Reader
	ct := ""
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
		ct = "application/json"
	}
	req, _ := http.NewRequest(method, a.base()+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	c := client
	if timeout > 0 {
		c = &http.Client{Timeout: timeout}
	}
	resp, err := c.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "Timeout") || strings.Contains(err.Error(), "deadline") {
			return nil, nil, fmt.Errorf("%s 이(가) 제때 대답하지 않았습니다", a.Name)
		}
		return nil, nil, fmt.Errorf("%s 에 연결하지 못했습니다: %v", a.Name, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(b))
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		if msg == "" {
			msg = resp.Status
		}
		return nil, resp.Header, &httpErr{resp.StatusCode, fmt.Sprintf("%s: %s", a.Name, clip(msg, 400))}
	}
	return b, resp.Header, nil
}

func (a *app) getJSON(path string, out any) error {
	b, _, err := a.do("GET", path, nil, 0)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s 대답을 읽지 못했습니다: %v", a.Name, err)
	}
	return nil
}

func (a *app) postJSON(path string, body, out any) error {
	b, _, err := a.do("POST", path, body, 0)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s 대답을 읽지 못했습니다: %v", a.Name, err)
	}
	return nil
}

func q(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// 리모컨 명령 (화면이 닫혀 있으면 앱이 창을 열고 명령을 이어서 처리)
func (a *app) cmd(m map[string]any) error {
	return a.postJSON("/api/remote/cmd", m, nil)
}

// 지금 재생 상태 (처음 물으면 화면이 상태를 보내기 시작하므로 잠깐 기다렸다 한 번 더)
func (a *app) state() (map[string]any, error) {
	var st map[string]any
	if err := a.getJSON("/api/remote/state", &st); err != nil {
		return nil, err
	}
	time.Sleep(900 * time.Millisecond)
	var st2 map[string]any
	if a.getJSON("/api/remote/state", &st2) == nil && len(st2) > 0 {
		st = st2
	}
	return st, nil
}

// 앱 상태 한눈에
func init() {
	reg(&tool{Name: "mine_status", Title: "MineMedia 앱 상태", ReadOnly: true,
		Desc: "TubeDeck·MineMusic·MineImageViewer 가 설치/실행 중인지, 버전, 창이 열려 있는지. 앱을 켜지는 않음.",
		run: func(a argMap) ([]any, error) {
			var rows []map[string]any
			for _, x := range allApps {
				r := map[string]any{"app": x.Name}
				if v := x.up(); v != "" {
					r["running"] = true
					r["version"] = v
					r["window"] = x.uiOpen()
				} else {
					r["running"] = false
					r["installed"] = x.exePath() != ""
				}
				rows = append(rows, r)
			}
			return ok(map[string]any{"mcp": appVersion, "apps": rows, "time": time.Now().Format("2006-01-02 15:04")})
		}})
}

var errNoUI = errors.New("화면이 열려 있지 않음")

func aiBusy() bool {
	st, err := aiServerStatus()
	if err != nil {
		return false
	}
	jobs, _ := st["jobs"].([]any)
	for _, x := range jobs {
		if m, ok := x.(map[string]any); ok && (m["state"] == "running" || m["state"] == "queued") {
			return true
		}
	}
	return false
}
