package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// ---------------- 음량 평준화: 곡별 보정값(dB) 보관 ----------------
// 측정은 플레이어 화면(브라우저)에서 하고, 결과를 여기 저장해 다음부터 바로 씀

var (
	gainMu  sync.Mutex
	gainMap map[string]float64
)

func gainPath() string { return filepath.Join(appDir, "loudness.json") }

func loadGains() {
	gainMu.Lock()
	defer gainMu.Unlock()
	if gainMap != nil {
		return
	}
	gainMap = map[string]float64{}
	if b, err := os.ReadFile(gainPath()); err == nil {
		json.Unmarshal(b, &gainMap)
	}
}

func getGain(id string) (float64, bool) {
	loadGains()
	gainMu.Lock()
	defer gainMu.Unlock()
	v, ok := gainMap[id]
	return v, ok
}

func setGain(id string, db float64) {
	loadGains()
	gainMu.Lock()
	defer gainMu.Unlock()
	gainMap[id] = db
	if b, err := json.Marshal(gainMap); err == nil {
		tmp := gainPath() + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			os.Rename(tmp, gainPath())
		}
	}
}

func registerGainHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/gain", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if r.Method == http.MethodPost {
			db, err := strconv.ParseFloat(r.URL.Query().Get("db"), 64)
			if err != nil || db < -30 || db > 30 {
				http.Error(w, "bad db", 400)
				return
			}
			setGain(id, db)
			w.WriteHeader(204)
			return
		}
		if v, ok := getGain(id); ok {
			writeJSON(w, map[string]float64{"db": v})
			return
		}
		w.WriteHeader(404)
		writeJSON(w, map[string]string{"error": "unknown"})
	})
}
