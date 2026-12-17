package main

// MineMedia AI 도우미(127.0.0.1:37891) 중계: TubeDeck 창의 실시간 번역·통역·해설이 /api/ai/… 로 부름.
// 도우미가 꺼져 있으면 같은 설치 폴더의 MineMediaMCP.exe --ai-serve 로 켬 (Claude 를 켜지 않아도 됨).
// 폰 리모컨에서는 막음 (remoteDeny "/api/ai/").

import (
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const aiHelper = "http://127.0.0.1:37891"

var (
	aiStartMu sync.Mutex
	aiQuick   = &http.Client{Timeout: 2 * time.Second}
)

func aiUp() bool {
	resp, err := aiQuick.Get(aiHelper + "/status")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func mcpExe() string {
	exe, _ := os.Executable()
	for _, p := range []string{filepath.Join(filepath.Dir(filepath.Dir(exe)), "MineMediaMCP.exe"), filepath.Join(filepath.Dir(exe), "MineMediaMCP.exe")} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// 도우미를 켬 (최대 90초 기다림)
func ensureAIHelper() error {
	if aiUp() {
		return nil
	}
	aiStartMu.Lock()
	defer aiStartMu.Unlock()
	if aiUp() {
		return nil
	}
	exe := mcpExe()
	if exe == "" {
		return errors.New("MineMediaMCP.exe 를 찾지 못했습니다 (MineMedia 설치에서 'Claude 연결'을 넣어 주세요)")
	}
	if err := startDetachedArgs(exe, "--ai-serve"); err != nil {
		return err
	}
	for i := 0; i < 180; i++ {
		time.Sleep(500 * time.Millisecond)
		if aiUp() {
			return nil
		}
	}
	return errors.New("AI 도우미를 켜지 못했습니다. AI 실행 환경을 아직 받는 중일 수 있습니다 (Claude 에서 ai_status 로 확인)")
}

func registerAIProxy(mux *http.ServeMux) {
	target, _ := url.Parse(aiHelper)
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.FlushInterval = -1
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		writeErr(w, 502, errors.New("AI 도우미에 연결하지 못했습니다: "+err.Error()))
	}
	// 'Claude·AI 앱 연결(MCP)'을 설치했는지: 안 했으면 플레이어 메뉴에 실시간 번역을 보이지 않음
	mux.HandleFunc("/api/aiavail", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"available": mcpExe() != ""})
	})
	mux.HandleFunc("/api/ai/", func(w http.ResponseWriter, r *http.Request) {
		if err := ensureAIHelper(); err != nil {
			writeErr(w, 503, err)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = r.URL.Path[len("/api/ai"):]
		r2.URL.RawPath = ""
		r2.Host = target.Host
		r2.Header.Del("Origin")
		rp.ServeHTTP(w, r2)
	})
}
