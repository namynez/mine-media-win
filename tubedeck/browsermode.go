package main

// 브라우저 모드 (12-24 사용자, PC 먼저): TubeDeck 창을 평소 쓰는 Brave 로 띄우고, 영상 칸은 유튜브 공식 플레이어(Brave 광고 차단).
// 녹화·구간 분석·소리만 듣기처럼 영상을 직접 받아야 하는 기능은 그 영상만 기존 방식으로.
// 설정 browserMode: 없으면 Brave 가 있을 때 켬(사용자 결정). Brave 가 없으면 늘 기존 방식.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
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

// 브라우저 모드를 쓸 수 있는 곳: PC 는 Brave 가 깔려 있을 때, 폰(아이폰·안드로이드)은 앱이 광고를 막음
// (안드로이드 TV 는 화면 쪽에서 TDAndroid.bmOK() 가 거짓이라 숨김)
func bmCapable() bool { return braveExe() != "" || onAndroid }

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
	out["_bmCap"] = bmCapable()
	if _, ok := out["browserMode"]; !ok {
		out["browserMode"] = bmCapable() // 쓸 수 있으면 기본 켬 (PC: Brave 가 있을 때 · 아이폰: 앱이 광고를 막음)
	}
	out["_bm"] = out["_bmCap"] == true && out["browserMode"] == true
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
		// 채널이 '다른 곳에 넣어 재생하기'를 꺼 둔 영상인지 같이 알아 둠 (꺼 두었으면 화면이 따라다니는 유튜브 창으로 엶)
		embC := make(chan int, 1)
		go func() { embC <- embedOK(ctx, id) }()
		if j, err := itPost(ctx, "next", map[string]any{"videoId": id}, useLogin()); err == nil {
			wi := parseWatch(id, j)
			out["title"], out["channel"], out["live"] = wi.Title, wi.Channel, wi.Live
			out["chapters"] = parseChapters(j)
		}
		if e := <-embC; e != 0 {
			out["embed"] = e > 0
		}
		writeJSON(w, out)
	})
	// 따라다니는 유튜브 창 (퍼가기가 막힌 영상): 열기 · 자리 알리기 · 닫기 · 상태
	mux.HandleFunc("/api/ywin/open", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			ID string  `json:"id"`
			T  float64 `json:"t"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&a) != nil || !reVideoID.MatchString(a.ID) {
			http.Error(w, "bad", 400)
			return
		}
		if !ywinOpen(a.ID, int(a.T)) {
			http.Error(w, "유튜브 창을 띄우지 못했어요", 500)
			return
		}
		writeJSON(w, ywinState())
	})
	mux.HandleFunc("/api/ywin/pos", func(w http.ResponseWriter, r *http.Request) {
		var a ywinRect
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&a) != nil {
			http.Error(w, "bad", 400)
			return
		}
		ywinPos(a)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/ywin/close", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		ywinClose()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/ywin/front", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		ywinFront()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/ywin", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, ywinState()) })
}

// 화면이 알려 주는 플레이어 자리 (창 안쪽 CSS 단위, dpr = 화면 배율)
type ywinRect struct {
	X, Y, W, H float64
	DPR        float64 `json:"dpr"`
	Vis        bool    `json:"vis"`
}

type ywinInfo struct {
	Open     bool   `json:"open"`
	ID       string `json:"id,omitempty"`
	Detached bool   `json:"detached,omitempty"`
}

// 퍼가기 허용: 1 허용 · -1 막힘 · 0 모름. 영상마다 기억 (채널 설정이라 잘 안 바뀜)
var (
	embMu    sync.Mutex
	embCache = map[string]int{}
)

func embedOK(ctx context.Context, id string) int {
	embMu.Lock()
	v, ok := embCache[id]
	embMu.Unlock()
	if ok {
		return v
	}
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "GET", ytOrigin+"/oembed?format=json&url="+url.QueryEscape(ytOrigin+"/watch?v="+id), nil)
	req.Header.Set("User-Agent", browserUA)
	resp, err := httpc.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == 200:
		v = 1
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		v = -1
	default:
		return 0
	}
	embMu.Lock()
	embCache[id] = v
	embMu.Unlock()
	return v
}
