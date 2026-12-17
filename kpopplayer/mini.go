package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

//go:embed web/mini.html
var miniHTML []byte

// ---------------- 설정 ----------------

type Settings struct {
	MiniAuto  bool `json:"miniAuto"` // 최소화하면 미니 플레이어 자동 표시
	MiniSet   bool `json:"miniSet"`  // 미니 플레이어 위치를 사용자가 옮겼는지
	MiniX     int  `json:"miniX"`
	MiniY     int  `json:"miniY"`
	MiniAlpha int  `json:"miniAlpha,omitempty"` // 미니 플레이어 불투명도 % (0 = 100). 마우스를 올리면 100

	CacheDir   string `json:"cacheDir,omitempty"`   // 임시 저장 폴더 (비면 기본)
	KeepDir    string `json:"keepDir,omitempty"`    // 내 리스트 보관 폴더 (비면 기본)
	CacheMaxMB int    `json:"cacheMaxMB,omitempty"` // 임시 저장 최대 용량

	AudioFmt string `json:"audioFmt,omitempty"` // PC: 유튜브 곡을 받을 형식 opus(기본) | aac  (폰은 늘 AAC)
}

var (
	settingsMu sync.Mutex
	settings   = Settings{MiniAuto: true}
)

func settingsPath() string { return filepath.Join(appDir, "settings.json") }

func loadSettings() {
	b, err := os.ReadFile(settingsPath())
	if err != nil {
		return
	}
	settingsMu.Lock()
	json.Unmarshal(b, &settings)
	settingsMu.Unlock()
}

func saveSettings() {
	settingsMu.Lock()
	b, _ := json.Marshal(settings)
	settingsMu.Unlock()
	os.WriteFile(settingsPath(), b, 0644)
}

func getSettings() Settings {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return settings
}

// 미니 창이 보고하는 창 테두리 정보 (CSS 픽셀 단위 → 서버에서 실제 픽셀로 변환)
type MiniMetrics struct {
	DPR float64 `json:"dpr"`
	DW  float64 `json:"dw"` // 창 바깥 크기 - 내용 크기 (테두리)
	DH  float64 `json:"dh"` // (제목 표시줄 + 테두리)
	W   float64 `json:"w"`  // 원하는 내용 크기
	H   float64 `json:"h"`
}

func registerMiniHandlers(mux *http.ServeMux) {
	post := func(path string, f func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "POST only", 405)
				return
			}
			f(w, r)
		})
	}
	mux.HandleFunc("/mini", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(miniHTML)
	})
	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var in struct {
				MiniAuto *bool   `json:"miniAuto"`
				AudioFmt *string `json:"audioFmt"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			if in.AudioFmt != nil && (*in.AudioFmt == "opus" || *in.AudioFmt == "aac") {
				settingsMu.Lock()
				settings.AudioFmt = *in.AudioFmt
				settingsMu.Unlock()
				saveSettings()
			}
			if in.MiniAuto != nil {
				settingsMu.Lock()
				settings.MiniAuto = *in.MiniAuto
				settingsMu.Unlock()
				saveSettings()
			}
		}
		writeJSON(w, getSettings())
	})
	// 미니 플레이어 투명도 (100·85·70·55)
	post("/api/mini/alpha", func(w http.ResponseWriter, r *http.Request) {
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		if v < 30 || v > 100 {
			v = 100
		}
		settingsMu.Lock()
		settings.MiniAlpha = v
		settingsMu.Unlock()
		if r.URL.Query().Get("save") != "0" {
			saveSettings()
		}
		miniAlphaNow() // 조절하는 동안은 마우스가 위에 있어도 바로 보이게
		writeJSON(w, map[string]int{"alpha": v})
	})
	post("/api/mini/open", func(w http.ResponseWriter, r *http.Request) { miniOpen(); w.WriteHeader(204) })
	post("/api/mini/restore", func(w http.ResponseWriter, r *http.Request) { miniRestore(); w.WriteHeader(204) })
	post("/api/mini/hide", func(w http.ResponseWriter, r *http.Request) { miniHide(); w.WriteHeader(204) })
	post("/api/mini/metrics", func(w http.ResponseWriter, r *http.Request) {
		var m MiniMetrics
		if json.NewDecoder(r.Body).Decode(&m) == nil && m.DPR > 0 && m.W > 0 && m.H > 0 {
			miniMetrics(m)
		}
		w.WriteHeader(204)
	})
	post("/api/mini/dragstart", func(w http.ResponseWriter, r *http.Request) {
		x, y := miniPos()
		writeJSON(w, map[string]int{"x": x, "y": y})
	})
	post("/api/mini/move", func(w http.ResponseWriter, r *http.Request) {
		x, _ := strconv.Atoi(r.URL.Query().Get("x"))
		y, _ := strconv.Atoi(r.URL.Query().Get("y"))
		miniMove(x, y, r.URL.Query().Get("save") == "1")
		w.WriteHeader(204)
	})
}
