package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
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

// ---------------- 음량 측정 (PC 엔진, ffmpeg) ----------------
// 전에는 화면(브라우저)이 곡 파일을 통째로 받아 소리로 풀어(decodeAudioData) 쟀음 → 긴 음원(1시간 = 1GB 넘음)을
// 바꿔 가며 들으면 메모리 부족으로 브라우저 창이 죽음. 이제 PC 는 엔진이 ffmpeg 로 조금씩 풀며 잼(메모리 거의 안 씀).
// 계산은 화면·아이폰과 같음: 0.4초 RMS(4개마다 하나), -60dB 아래 빼고, 평균-10dB 아래 빼고 평균 → 목표 -14dB, -12~+8dB.
// GET /api/loud?id= → {"db":보정} (재 둔 것이면 바로). ffmpeg 가 없으면 503 → 화면이 짧은 곡만 직접 잼.

var loudSem = make(chan struct{}, 2) // 동시에 둘까지 (곡을 빨리 넘겨도 ffmpeg 가 쌓이지 않게)
var loudMu sync.Map

func measureLoud(ctx context.Context, id string) (float64, error) {
	if v, ok := getGain(id); ok {
		return v, nil
	}
	l, _ := loudMu.LoadOrStore(id, &sync.Mutex{})
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	if v, ok := getGain(id); ok {
		return v, nil
	}
	ff, err := lmEnsureFFmpeg()
	if err != nil {
		return 0, errNoFF
	}
	j := startAudio(id)
	select {
	case <-j.done:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if j.err != nil {
		return 0, j.err
	}
	select {
	case loudSem <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defer func() { <-loudSem }()
	const sr = 48000
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", j.path, "-map", "0:a:0", "-ac", "2", "-ar", strconv.Itoa(sr), "-f", "f32le", "-")
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	block := int(sr * 0.4)
	buf := make([]byte, block*2*4)
	var blocks []float64
	for {
		n, err := io.ReadFull(out, buf)
		if n == len(buf) {
			sum, cnt := 0.0, 0
			for i := 0; i < block; i += 4 {
				for c := 0; c < 2; c++ {
					v := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[(i*2+c)*4:])))
					sum += v * v
				}
				cnt += 2
			}
			blocks = append(blocks, sum/float64(cnt))
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil && ctx.Err() != nil {
		return 0, ctx.Err()
	}
	db := func(x float64) float64 { return 10 * math.Log10(x+1e-12) }
	var g1 []float64
	m1 := 0.0
	for _, b := range blocks {
		if db(b) > -60 {
			g1 = append(g1, b)
			m1 += b
		}
	}
	g := 0.0
	if len(g1) > 0 {
		m1 /= float64(len(g1))
		s, n := 0.0, 0
		for _, b := range g1 {
			if db(b) > db(m1)-10 {
				s += b
				n++
			}
		}
		g = math.Max(-12, math.Min(8, -14-db(s/float64(n))))
		g = math.Round(g*10) / 10
	}
	setGain(id, g)
	return g, nil
}

var errNoFF = errors.New("ffmpeg 없음")

func registerLoud(mux *http.ServeMux) {
	mux.HandleFunc("/api/loud", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if onAndroid { // 폰: ffmpeg 없음
			http.Error(w, "no ffmpeg", 503)
			return
		}
		// 화면이 곡을 넘겨 요청을 끊으면 ffmpeg 도 멈춤. 다만 이미 받는 중인 곡 소리는 그대로 받음
		v, err := measureLoud(r.Context(), id)
		if err == errNoFF {
			http.Error(w, "no ffmpeg", 503)
			return
		}
		if err != nil {
			if r.Context().Err() == nil {
				logf("음량 측정 %s: %v", id, err)
			}
			http.Error(w, err.Error(), 502)
			return
		}
		writeJSON(w, map[string]float64{"db": v})
	})
}
