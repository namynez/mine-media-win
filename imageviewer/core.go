package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ---- 화면으로 보내는 알림(SSE) ----

type sseClient struct {
	role string
	ch   chan []byte
}

var events = struct {
	sync.Mutex
	list map[*sseClient]bool
}{list: map[*sseClient]bool{}}

func registerEvents(mux *http.ServeMux) {
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no stream", 500)
			return
		}
		c := &sseClient{role: r.URL.Query().Get("role"), ch: make(chan []byte, 16)}
		if c.role == "" {
			c.role = "main"
		}
		events.Lock()
		events.list[c] = true
		events.Unlock()
		defer func() {
			events.Lock()
			delete(events.list, c)
			events.Unlock()
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, ": hi\n\n")
		fl.Flush()
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-c.ch:
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-tk.C:
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
			}
		}
	})
}

// 그 역할(main/mini/saver)의 창에 보냄. 받은 창이 하나라도 있으면 true
func sendEvent(role string, v any) bool {
	b, _ := json.Marshal(v)
	events.Lock()
	defer events.Unlock()
	sent := false
	for c := range events.list {
		if role == "" || c.role == role {
			select {
			case c.ch <- b:
				sent = true
			default:
			}
		}
	}
	return sent
}

func clientCount() int {
	events.Lock()
	defer events.Unlock()
	return len(events.list)
}

func roleConnected(role string) bool {
	events.Lock()
	defer events.Unlock()
	for c := range events.list {
		if c.role == role {
			return true
		}
	}
	return false
}

// ---- 설정 ----

var settings = struct {
	sync.Mutex
	m map[string]any
}{m: map[string]any{}}

func defaultSettings() map[string]any {
	return map[string]any{
		"sort":          "name", // name | date | size | type
		"sortDesc":      false,
		"fit":           "fit",  // fit(큰 사진만 줄여 맞춤) | fill(작은 사진도 키워 맞춤) | actual(100%)
		"wheel":         "zoom", // zoom | nav
		"bg":            "dark", // dark | black | gray | light | checker
		"filmstrip":     true,
		"confirmDelete": true,
		"smooth":        true,
		"slideInterval": 5.0,
		"slideShuffle":  false,
		"slideRepeat":   true,
		"slideEffect":   "fade", // none | fade | slide | zoom
		"slideMusic":    "",     // 배경 음악 폴더
		"slideMusicOn":  false,
		"slideVolume":   0.6,
		"jpegQuality":   90.0,
		"webpQuality":   85.0,
		"keepExif":      "keep", // keep | nogps | none
		"resident":      false,  // 트레이에 상주
		"captureNotify": false,  // 캡처하면 알림
		"runAtLogin":    false,
		"saverFolder":   "",
		"saverInterval": 8.0,
		"saverEffect":   "zoom",
		"saverShuffle":  true,
		"saverClock":    true,
		"wallStyle":     "fill", // fill | fit | stretch | center | tile | span
		"wallInterval":  10.0,   // 분
		"drawColor":     "#ff3b30",
		"drawWidth":     4.0,
		"recent":        []any{},
		"askDefault":    true,
	}
}

func settingsPath() string { return filepath.Join(appDir, "settings.json") }

func loadSettings() {
	settings.Lock()
	defer settings.Unlock()
	if b, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(b, &settings.m)
	}
	if settings.m == nil {
		settings.m = map[string]any{}
	}
	for k, v := range defaultSettings() {
		if _, ok := settings.m[k]; !ok {
			settings.m[k] = v
		}
	}
}

func saveSettingsNow() {
	settings.Lock()
	b, _ := json.MarshalIndent(settings.m, "", " ")
	settings.Unlock()
	tmp := settingsPath() + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, settingsPath())
	}
}

func settingBool(k string) bool {
	settings.Lock()
	defer settings.Unlock()
	b, _ := settings.m[k].(bool)
	return b
}

func settingNum(k string, def float64) float64 {
	settings.Lock()
	defer settings.Unlock()
	if f, ok := settings.m[k].(float64); ok {
		return f
	}
	return def
}

func settingStr(k string) string {
	settings.Lock()
	defer settings.Unlock()
	s, _ := settings.m[k].(string)
	return s
}

func setSetting(k string, v any) {
	settings.Lock()
	settings.m[k] = v
	settings.Unlock()
	saveSettingsNow()
}

func registerSettings(mux *http.ServeMux) {
	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var m map[string]any
			if json.NewDecoder(r.Body).Decode(&m) != nil {
				http.Error(w, "bad", 400)
				return
			}
			settings.Lock()
			old := map[string]any{}
			for k, v := range m {
				old[k] = settings.m[k]
				settings.m[k] = v
			}
			settings.Unlock()
			saveSettingsNow()
			applySettingChanges(m, old)
		}
		settings.Lock()
		defer settings.Unlock()
		writeJSON(w, settings.m)
	})
}

// 설정이 바뀌었을 때 Windows 쪽에 반영할 것들
func applySettingChanges(m, old map[string]any) {
	if v, ok := m["resident"].(bool); ok {
		if v {
			startTray()
		} else if !settingBool("captureNotify") {
			stopTray()
		}
	}
	if v, ok := m["captureNotify"].(bool); ok && v {
		startTray()
	}
	if v, ok := m["runAtLogin"].(bool); ok {
		setRunAtLogin(v)
	}
	if _, ok := m["saverFolder"]; ok {
		refreshSaverCopy()
	}
}

// ---- 여러 파일을 한꺼번에 열 때 쓰는 목록 ----

var sessionLists = struct {
	sync.Mutex
	m map[string][]string
}{m: map[string][]string{}}

func putSessionList(paths []string) string {
	h := sha1.New()
	for _, p := range paths {
		h.Write([]byte(p + "\n"))
	}
	id := hex.EncodeToString(h.Sum(nil))[:12]
	sessionLists.Lock()
	sessionLists.m[id] = append([]string(nil), paths...)
	sessionLists.Unlock()
	return id
}

func getSessionList(id string) []string {
	sessionLists.Lock()
	defer sessionLists.Unlock()
	return sessionLists.m[id]
}
