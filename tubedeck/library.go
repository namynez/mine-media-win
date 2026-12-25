package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ---------------- 이 PC에 저장하는 보관함 ----------------
// 시청 기록(이어 보기 위치), 나중에 볼 동영상, 구독(로그인 없이), 멀티뷰 구성, 설정

type LibVideo struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Thumb     string  `json:"thumb,omitempty"`
	Channel   string  `json:"channel,omitempty"`
	ChannelID string  `json:"channelId,omitempty"`
	Avatar    string  `json:"avatar,omitempty"`
	Duration  string  `json:"duration,omitempty"`
	Pos       float64 `json:"pos,omitempty"`
	Len       float64 `json:"len,omitempty"`
	At        int64   `json:"at"`
	Type      string  `json:"type,omitempty"`
}

type LocalSub struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Avatar string `json:"avatar,omitempty"`
	Handle string `json:"handle,omitempty"`
	At     int64  `json:"at"`
}

type LocalList struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Items []LibVideo `json:"items"`
	At    int64      `json:"at"`
}

type Library struct {
	History    []LibVideo      `json:"history"`
	Later      []LibVideo      `json:"later"`
	Subs       []LocalSub      `json:"subs"`
	Deck       json.RawMessage `json:"deck,omitempty"`
	Settings   map[string]any  `json:"settings"`
	Searches   []string        `json:"searches"`
	Queue      []LibVideo      `json:"queue"`
	Lists      []LocalList     `json:"lists"`
	Presets    json.RawMessage `json:"presets,omitempty"`
	NotifySeen []string        `json:"notifySeen,omitempty"`
}

var (
	libMu    sync.Mutex
	lib      Library
	libTimer *time.Timer
)

func libPath() string { return filepath.Join(curDir(), "library.json") } // 계정마다 따로 (profiles.go)

func defaultSettings() map[string]any {
	return map[string]any{
		"quality":       "auto", // auto | 2160 | 1440 | 1080 | 720 | 480 | 360
		"deckQuality":   "auto",
		"autoplay":      false, // 다음 영상 자동 재생 (기본 끔 · v2.0.68)
		"loginSend":     true,  // 로그인 정보 함께 보내기 (12-24 사용자: 일반 브라우저처럼, 기본 켬)
		"sponsor":       true,
		"sponsorCats":   []any{"sponsor", "selfpromo", "interaction"},
		"captionLang":   "ko",
		"captions":      false,
		"volume":        0.8,
		"speed":         1.0,
		"resume":        true,
		"personalHome":  true,
		"history":       true,
		"theme":         "dark",
		"hoverPreview":  true,
		"miniOnLeave":   true,      // 영상 보다가 다른 화면으로 가면 구석의 작은 플레이어로 계속 재생 (기본 켬 · v2.0.75)
		"autoPip":       false,     // 안드로이드: 재생 중 홈 버튼 → 다른 앱 위 작은 창 (기본 끔: 다른 앱처럼 뒤로)
		"longPress":     "preview", // 안드로이드: 썸네일 길게 누르기 = preview | menu
		"iosPlayer":     "web",     // 아이폰 앱만: web(hls.js, 기본) | native(아이폰 재생기)
		"liveMode":      "auto",    // 실시간 방송을 따라가는 거리: auto(방송 지연 설정에 맞춤) | stable(넉넉하게) | close(최대한 가깝게)
		"liveCatch":     true,      // 늦어지면 살짝 빠르게(1.05배) 따라잡기 · 30초 넘게 늦으면 건너뛰기
		"liveLag":       false,     // 실시간 표시 자리에 늦은 시간(−15초)도 보이기 (기본 끔: 자세한 값은 ⚙ › 재생 정보)
		"liveAdapt":     true,      // 끊기면 조금 뒤로 물러났다가, 네트워크가 좋아지면 다시 가깝게
		"offQuality":    "ask",     // 오프라인 저장 화질: ask(매번 묻기) | 360 | 480 | 720 | 1080
		"offWifiOnly":   true,      // 안드로이드: Wi-Fi에서만 오프라인 저장
		"codec":         "auto",    // auto | avc1 | av01
		"normalize":     true,
		"audioOnly":     false,
		"notify":        true,
		"showTV":        true,
		"sideHide":      []any{},
		"blockChannels": []any{},
		"blockWords":    []any{},
		"chatOpen":      true,
	}
}

func loadLibrary() {
	libMu.Lock()
	defer libMu.Unlock()
	lib = Library{}
	if b, err := os.ReadFile(libPath()); err == nil {
		json.Unmarshal(b, &lib)
	}
	if lib.Settings == nil {
		lib.Settings = map[string]any{}
	}
	for k, v := range defaultSettings() {
		if _, ok := lib.Settings[k]; !ok {
			lib.Settings[k] = v
		}
	}
	// 한 번만: 다음 영상 자동 재생의 기본값이 '켬'에서 '끔'으로 바뀜 (v2.0.68) → 예전 기본값 그대로였던 것도 끔
	if v, _ := lib.Settings["defsVer"].(float64); v < 2 {
		lib.Settings["autoplay"] = false
		lib.Settings["defsVer"] = 2.0
		saveLibraryLater()
	}
	// 한 번만: [다른 화면으로 가도 계속 재생]의 기본값이 '켬'으로 바뀜 (v2.0.75) → 예전 기본값(끔) 그대로였던 것도 켬
	if v, _ := lib.Settings["defsVer"].(float64); v < 3 {
		lib.Settings["miniOnLeave"] = true
		lib.Settings["defsVer"] = 3.0
		saveLibraryLater()
	}
	// 한 번만(폰): 멀티뷰를 폰에서도 쓰게 되면서 칸별 최대 화질을 처음엔 480p로 (설정이나 칸의 ⚙에서 바꿀 수 있음)
	if v, _ := lib.Settings["defsVer"].(float64); v < 4 {
		if onAndroid && lib.Settings["deckQuality"] == "auto" {
			lib.Settings["deckQuality"] = "480"
		}
		lib.Settings["defsVer"] = 4.0
		saveLibraryLater()
	}
}

func saveLibraryLater() {
	if libTimer != nil {
		libTimer.Stop()
	}
	libTimer = time.AfterFunc(1500*time.Millisecond, saveLibraryNow)
}

func saveLibraryNow() {
	libMu.Lock()
	b, _ := json.MarshalIndent(lib, "", " ")
	libMu.Unlock()
	tmp := libPath() + ".tmp"
	os.MkdirAll(filepath.Dir(libPath()), 0700)
	if err := os.WriteFile(tmp, b, 0644); err == nil {
		os.Remove(libPath())
		os.Rename(tmp, libPath())
	} else {
		logf("library save failed: %v", err)
	}
}

func librarySubs() []LocalSub {
	libMu.Lock()
	defer libMu.Unlock()
	return append([]LocalSub(nil), lib.Subs...)
}

func upsertVideo(list []LibVideo, v LibVideo, max int) []LibVideo {
	out := []LibVideo{v}
	for _, x := range list {
		if x.ID != v.ID {
			out = append(out, x)
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func removeVideo(list []LibVideo, id string) []LibVideo {
	var out []LibVideo
	for _, x := range list {
		if x.ID != id {
			out = append(out, x)
		}
	}
	return out
}

func registerLibraryHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/lib", func(w http.ResponseWriter, r *http.Request) {
		libMu.Lock()
		defer libMu.Unlock()
		cp := lib // 설정에는 브라우저 모드 정보(_bmCap·_bm)를 붙여 보냄 (저장하지 않음)
		cp.Settings = browserModeInfoLocked(lib.Settings)
		writeJSON(w, &cp)
	})
	// 시청 기록 / 이어 보기 위치
	mux.HandleFunc("/api/lib/history", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var v LibVideo
			if json.NewDecoder(r.Body).Decode(&v) != nil || v.ID == "" {
				http.Error(w, "bad", 400)
				return
			}
			libMu.Lock()
			if on, _ := lib.Settings["history"].(bool); on {
				// 기존 항목의 빈 칸은 유지
				for _, x := range lib.History {
					if x.ID == v.ID {
						if v.Title == "" {
							v.Title = x.Title
						}
						if v.Thumb == "" {
							v.Thumb = x.Thumb
						}
						if v.Channel == "" {
							v.Channel, v.ChannelID, v.Avatar = x.Channel, x.ChannelID, x.Avatar
						}
						if v.Duration == "" {
							v.Duration = x.Duration
						}
					}
				}
				v.At = time.Now().Unix()
				lib.History = upsertVideo(lib.History, v, 1000)
			}
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			libMu.Lock()
			if id == "" {
				lib.History = nil
			} else {
				lib.History = removeVideo(lib.History, id)
			}
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		default:
			libMu.Lock()
			defer libMu.Unlock()
			writeJSON(w, lib.History)
		}
	})
	mux.HandleFunc("/api/lib/later", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var v LibVideo
			if json.NewDecoder(r.Body).Decode(&v) != nil || v.ID == "" {
				http.Error(w, "bad", 400)
				return
			}
			v.At = time.Now().Unix()
			libMu.Lock()
			lib.Later = upsertVideo(lib.Later, v, 2000)
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		case http.MethodDelete:
			libMu.Lock()
			if id := r.URL.Query().Get("id"); id == "" {
				lib.Later = nil
			} else {
				lib.Later = removeVideo(lib.Later, id)
			}
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		default:
			libMu.Lock()
			defer libMu.Unlock()
			writeJSON(w, lib.Later)
		}
	})
	mux.HandleFunc("/api/lib/subs", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var s LocalSub
			if json.NewDecoder(r.Body).Decode(&s) != nil || s.ID == "" {
				http.Error(w, "bad", 400)
				return
			}
			s.At = time.Now().Unix()
			libMu.Lock()
			found := false
			for i := range lib.Subs {
				if lib.Subs[i].ID == s.ID {
					found = true
					if s.Avatar != "" {
						lib.Subs[i].Avatar = s.Avatar
					}
					if s.Title != "" {
						lib.Subs[i].Title = s.Title
					}
				}
			}
			if !found {
				lib.Subs = append(lib.Subs, s)
			}
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			libMu.Lock()
			var out []LocalSub
			for _, s := range lib.Subs {
				if s.ID != id {
					out = append(out, s)
				}
			}
			lib.Subs = out
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		default:
			writeJSON(w, librarySubs())
		}
	})
	mux.HandleFunc("/api/lib/deck", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var raw json.RawMessage
			if json.NewDecoder(r.Body).Decode(&raw) != nil {
				http.Error(w, "bad", 400)
				return
			}
			libMu.Lock()
			lib.Deck = raw
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
			return
		}
		libMu.Lock()
		defer libMu.Unlock()
		if lib.Deck == nil {
			w.Write([]byte("null"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(lib.Deck)
	})
	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var m map[string]any
			if json.NewDecoder(r.Body).Decode(&m) != nil {
				http.Error(w, "bad", 400)
				return
			}
			libMu.Lock()
			for k, v := range m {
				lib.Settings[k] = v
			}
			libMu.Unlock()
			saveLibraryLater()
		}
		libMu.Lock()
		out := browserModeInfoLocked(lib.Settings)
		libMu.Unlock()
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/lib/searches", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var body struct{ Q string }
			json.NewDecoder(r.Body).Decode(&body)
			if body.Q != "" {
				libMu.Lock()
				out := []string{body.Q}
				for _, s := range lib.Searches {
					if s != body.Q {
						out = append(out, s)
					}
				}
				if len(out) > 30 {
					out = out[:30]
				}
				lib.Searches = out
				libMu.Unlock()
				saveLibraryLater()
			}
			w.WriteHeader(204)
		case http.MethodDelete:
			q := r.URL.Query().Get("q")
			libMu.Lock()
			if q == "" {
				lib.Searches = nil
			} else {
				var out []string
				for _, s := range lib.Searches {
					if s != q {
						out = append(out, s)
					}
				}
				lib.Searches = out
			}
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
		default:
			libMu.Lock()
			defer libMu.Unlock()
			writeJSON(w, lib.Searches)
		}
	})
}
