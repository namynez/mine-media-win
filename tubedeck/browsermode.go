package main

// 브라우저 모드 (12-24 사용자, PC 먼저): TubeDeck 창을 평소 쓰는 Brave 로 띄우고, 영상 칸은 유튜브 공식 플레이어(Brave 광고 차단).
// 녹화·구간 분석·소리만 듣기처럼 영상을 직접 받아야 하는 기능은 그 영상만 기존 방식으로.
// 설정 browserMode: 없으면 Brave 가 있을 때 켬(사용자 결정). Brave 가 없으면 늘 기존 방식.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var reVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func braveExe() string {
	if onAndroid {
		return ""
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" {
			p := filepath.Join(d, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

// 지금 브라우저 모드인가 (설정 + Brave 가 있음)
func browserModeOn() bool {
	if braveExe() == "" {
		return false
	}
	libMu.Lock()
	defer libMu.Unlock()
	v, ok := lib.Settings["browserMode"].(bool)
	return !ok || v
}

// 화면이 쓰는 설정에 알려 줄 값 (저장하지 않음). libMu 를 잡은 채로 부름
func browserModeInfoLocked(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	out["_brave"] = braveExe() != ""
	if _, ok := out["browserMode"]; !ok {
		out["browserMode"] = braveExe() != ""
	}
	out["_bm"] = out["_brave"] == true && out["browserMode"] == true
	return out
}

// 브라우저 모드에서 영상을 열 때: 유튜브에 영상 주소를 묻지 않고(봇 확인에 안 걸림) 제목·챕터만
func registerBrowserMode(mux *http.ServeMux) {
	// 설정에서 브라우저 모드를 바꾼 뒤: 맞는 창(Brave·Edge)으로 새로 엶 (지금 창은 화면이 스스로 닫음)
	mux.HandleFunc("/api/reopen", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		w.WriteHeader(204)
		go func() { time.Sleep(400 * time.Millisecond); openUI(appURL + "#/settings") }()
	})
	mux.HandleFunc("/api/bmeta", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		out := map[string]any{"id": id, "browser": true, "captions": []any{}}
		if j, err := itPost(ctx, "next", map[string]any{"videoId": id}, useLogin()); err == nil {
			wi := parseWatch(id, j)
			out["title"], out["channel"], out["live"] = wi.Title, wi.Channel, wi.Live
			out["chapters"] = parseChapters(j)
		}
		writeJSON(w, out)
	})
}
