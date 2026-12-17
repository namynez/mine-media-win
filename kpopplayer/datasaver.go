package main

// 폰에서 모바일 데이터를 쓸 때: 데이터를 아끼는 설정과 사용량 세기
// (Wi-Fi에서는 늘 원래대로 · PC에서는 아무 일도 안 함)

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// 지금 모바일 데이터인지
func cellNow() bool {
	if !onAndroid {
		return false
	}
	phoneNetMu.Lock()
	defer phoneNetMu.Unlock()
	return phoneNet == "cell"
}

// 절약 모드가 꺼져 있으면 제한 없이 (Wi-Fi와 같게)
func cellCfg() (chartPre bool, next string, deferIdle, lowQ bool) {
	phoneNetMu.Lock()
	defer phoneNetMu.Unlock()
	if !phoneCfg.CellSaver {
		return true, "two", false, false
	}
	return phoneCfg.CellChartPre, phoneCfg.CellNext, phoneCfg.CellDefer, phoneCfg.CellLowQ
}

// 모바일 데이터에서 차트 곡을 미리 준비하지 않음 (설정)
func cellSkipChartPre() bool {
	if !cellNow() {
		return false
	}
	pre, _, _, _ := cellCfg()
	return !pre
}

// 모바일 데이터 + 절약 음질
func cellLowQ() bool {
	if !cellNow() {
		return false
	}
	_, _, _, lq := cellCfg()
	return lq
}

// ---- 화면이 보이는지 · 재생 중인지 (화면이 알려 줌). 모르면 쓰는 중으로 봄 ----
var (
	uiVisible atomic.Bool
	uiPlaying atomic.Bool
)

func init() { uiVisible.Store(true) }

// 모바일 데이터 + [안 쓸 때 미루기] + 재생도 안 하고 화면도 꺼져 있으면 차트 새로 받기를 미룸
func chartShouldWait() bool {
	if !cellNow() || uiVisible.Load() || uiPlaying.Load() {
		return false
	}
	_, _, d, _ := cellCfg()
	return d
}

// ---- 모바일 데이터 사용량 (엔진이 받은 양. 화면의 앨범 이미지는 빠짐) ----
type dataUseRec struct {
	Day       string `json:"day"`
	DayBytes  int64  `json:"dayBytes"`
	Month     string `json:"month"`
	MonthByte int64  `json:"monthBytes"`
}

var (
	duMu    sync.Mutex
	du      dataUseRec
	duDirty bool
)

func dataUsePath() string { return filepath.Join(appDir, "datause.json") }

func dataUseAdd(n int64) {
	if n <= 0 || !cellNow() {
		return
	}
	now := time.Now()
	d, m := now.Format("2006-01-02"), now.Format("2006-01")
	duMu.Lock()
	if du.Day != d {
		du.Day, du.DayBytes = d, 0
	}
	if du.Month != m {
		du.Month, du.MonthByte = m, 0
	}
	du.DayBytes += n
	du.MonthByte += n
	duDirty = true
	duMu.Unlock()
}

func dataUse() map[string]any {
	now := time.Now()
	duMu.Lock()
	defer duMu.Unlock()
	day, month := du.DayBytes, du.MonthByte
	if du.Day != now.Format("2006-01-02") {
		day = 0
	}
	if du.Month != now.Format("2006-01") {
		month = 0
	}
	return map[string]any{"day": day, "month": month}
}

// 받은 바이트를 세는 연결
type countRT struct{ base http.RoundTripper }

type countBody struct{ io.ReadCloser }

func (c countBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	dataUseAdd(int64(n))
	return n, err
}

func (c countRT) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(r)
	if resp != nil && resp.Body != nil {
		resp.Body = countBody{resp.Body}
	}
	return resp, err
}

// 곡을 들은 시각 (방금 들은 곡의 파일은 바꾸지 않음)
var streamSeen sync.Map

// 곡마다 절약 음질로 받았는지
var ytxLQ sync.Map

func registerDataSaver(mux *http.ServeMux) {
	if b, err := os.ReadFile(dataUsePath()); err == nil {
		json.Unmarshal(b, &du)
	}
	// 유튜브·차트·가사 등 엔진이 받는 모든 것
	if ytxHTTP.Transport != nil {
		ytxHTTP.Transport = countRT{ytxHTTP.Transport}
	}
	http.DefaultTransport = countRT{http.DefaultTransport}
	go func() {
		for {
			time.Sleep(time.Minute)
			duMu.Lock()
			var b []byte
			if duDirty {
				b, _ = json.Marshal(du)
				duDirty = false
			}
			duMu.Unlock()
			if b != nil {
				os.WriteFile(dataUsePath(), b, 0644)
			}
		}
	}()
	// 화면: 보이는지 · 재생 중인지
	mux.HandleFunc("/api/phone/vis", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Vis, Playing bool }
		json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&b)
		uiVisible.Store(b.Vis)
		uiPlaying.Store(b.Playing)
		w.WriteHeader(204)
	})
}
