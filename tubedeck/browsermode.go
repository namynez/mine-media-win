package main

// 브라우저 모드: 영상 칸은 유튜브 공식 플레이어, 광고는 앱(PC: TubeDeck 창 WebView2 · 폰 앱)이 막음.
// 12-25 사용자: PC 도 Brave 를 쓰지 않고 폰과 같은 방식으로 (퍼가기 막힌 영상은 창 안에 겹친 유튜브 화면).
// 설정 browserMode: 없으면 쓸 수 있을 때 켬.

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

var reVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// 브라우저 모드를 쓸 수 있는 곳: PC 는 TubeDeck 창(WebView2)이 광고를 막을 때, 폰(아이폰·안드로이드)은 앱이 광고를 막음
// (안드로이드 TV 는 화면 쪽에서 TDAndroid.bmOK() 가 거짓이라 숨김)
func bmCapable() bool { return onAndroid || wvAvailable() }

// 화면이 쓰는 설정에 알려 줄 값 (저장하지 않음). libMu 를 잡은 채로 부름
func browserModeInfoLocked(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	out["_bmCap"] = bmCapable()
	if _, ok := out["browserMode"]; !ok {
		out["browserMode"] = bmCapable() // 쓸 수 있으면 기본 켬
		out["_bmDef"] = true             // 고른 적 없음 (안드로이드 TV 는 이때 TubeDeck 모드로 — 화면 쪽 app.js)
	}
	out["_bm"] = out["_bmCap"] == true && out["browserMode"] == true
	return out
}

// 브라우저 모드에서 영상을 열 때: 유튜브에 영상 주소를 묻지 않고(봇 확인에 안 걸림) 제목·챕터만
func registerBrowserMode(mux *http.ServeMux) {
	registerEmbedOK(mux)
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
}

// 퍼가기 허용 여부만 (브라우저 모드 멀티뷰에 넣기 전에 확인): embed = true/false, 모르면 없음
func registerEmbedOK(mux *http.ServeMux) {
	mux.HandleFunc("/api/embedok", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		out := map[string]any{"id": id}
		if e := embedOK(ctx, id); e != 0 {
			out["embed"] = e > 0
		}
		writeJSON(w, out)
	})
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
