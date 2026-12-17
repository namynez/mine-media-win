package main

// 공용 트레이(MineMedia 트레이)와 이어 주기 — 네 프로그램 공통 파일
//
// 트레이 아이콘이 필요할 때(trayUse) 설치 폴더의 MineMediaTray.exe가 켜져 있지 않으면 켜고,
// 그 아이콘의 메뉴에 이 프로그램의 메뉴(trayItems)를 내어 줌. 메뉴를 고르면 /api/tray/do 로 trayDo 실행.
// 공용 트레이가 없으면(따로 복사해 쓰는 경우 등) 예전처럼 이 프로그램이 자기 아이콘을 띄움(localTrayShow).

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

type trayItem struct {
	ID       int    `json:"id"`
	Label    string `json:"label,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Sep      bool   `json:"sep,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Toggle   bool   `json:"toggle,omitempty"` // 켜고 끄는 설정 (MineMedia 트레이 창에서 스위치로)
}

func traySep() trayItem { return trayItem{Sep: true} }

const (
	trayHostURL    = "http://127.0.0.1:37890"
	trayHostHeader = "X-MineMedia-Tray"
	trayBalloonID  = 900 // 알림 풍선을 눌렀을 때
)

var tlink struct {
	sync.Mutex
	want, linked, watching bool
	tip                    string
}

var trayHTTP = &http.Client{Timeout: 700 * time.Millisecond}

// 공용 트레이가 이 프로그램 메뉴를 가져가고, 고른 항목을 알려 주는 곳 (이 PC 안에서만)
func registerTrayLink(mux *http.ServeMux) {
	mux.HandleFunc("/api/tray/menu", func(w http.ResponseWriter, r *http.Request) {
		tlink.Lock()
		tip := tlink.tip
		tlink.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"tip": tip, "items": trayItems()})
	})
	mux.HandleFunc("/api/tray/do", func(w http.ResponseWriter, r *http.Request) {
		// 웹 페이지가 몰래 보내지 못하게: POST + 공용 트레이만 붙이는 머리글
		if r.Method != "POST" || r.Header.Get(trayHostHeader) == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ ID int }
		json.NewDecoder(r.Body).Decode(&b)
		w.WriteHeader(204)
		go trayDo(b.ID)
	})
}

// 설치 폴더(이 프로그램 폴더의 한 단계 위)의 MineMediaTray.exe
func trayHostPath() string {
	if p := os.Getenv("MINEMEDIA_TRAY"); p != "" { // 시험용
		return p
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	name := "MineMediaTray.exe"
	if runtime.GOOS != "windows" {
		name = "MineMediaTray"
	}
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), name)
}

func trayHostUp() bool {
	resp, err := trayHTTP.Get(trayHostURL + "/api/ping")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// 공용 트레이가 켜져 있게 함 (없으면 실행). 설치돼 있지 않으면 false
func trayHostEnsure() bool {
	if trayHostUp() {
		return true
	}
	p := trayHostPath()
	if p == "" {
		return false
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return false
	}
	cmd := exec.Command(p)
	cmd.Dir = filepath.Dir(p)
	if err := cmd.Start(); err != nil {
		logf("공용 트레이 실행 실패: %v", err)
		return false
	}
	go cmd.Wait()
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		if trayHostUp() {
			logf("공용 트레이 실행함")
			return true
		}
	}
	return false
}

// 공용 트레이로 풍선 알림
func trayHostNotify(title, text string) bool {
	if !trayHostEnsure() {
		return false
	}
	b, _ := json.Marshal(map[string]string{"app": trayKey, "title": title, "text": text})
	req, _ := http.NewRequest("POST", trayHostURL+"/api/notify", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(trayHostHeader, "1")
	resp, err := trayHTTP.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 300
}

func trayLinked() bool {
	tlink.Lock()
	defer tlink.Unlock()
	return tlink.linked
}

// 트레이 아이콘이 필요함 (공용 트레이가 있으면 그쪽에, 없으면 이 프로그램 아이콘)
func trayUse(tip string) {
	tlink.Lock()
	tlink.want, tlink.tip = true, tip
	start := !tlink.watching
	tlink.watching = true
	tlink.Unlock()
	trayLinkCheck(true)
	if start {
		go trayLinkWatch()
	}
}

// 트레이 아이콘이 이제 필요 없음
func trayRelease() {
	tlink.Lock()
	tlink.want = false
	tlink.Unlock()
	localTrayHide()
}

func trayLinkCheck(first bool) {
	tlink.Lock()
	want, linked, tip := tlink.want, tlink.linked, tlink.tip
	tlink.Unlock()
	if !want {
		return
	}
	ok := trayHostUp() || trayHostEnsure()
	switch {
	case ok && (!linked || first):
		tlink.Lock()
		tlink.linked = true
		tlink.Unlock()
		localTrayHide()
		if !linked {
			logf("공용 트레이에 메뉴를 넣음")
		}
	case !ok && (linked || first):
		tlink.Lock()
		tlink.linked = false
		tlink.Unlock()
		localTrayShow(tip)
		if linked {
			logf("공용 트레이가 없어져 이 프로그램 아이콘을 띄움")
		}
	case !ok:
		localTrayShow(tip) // 툴팁만 바뀌었을 수 있음
	}
}

// 공용 트레이가 꺼지면 다시 켜고, 없으면 자기 아이콘으로 (필요한 동안만)
func trayLinkWatch() {
	for {
		time.Sleep(5 * time.Second)
		tlink.Lock()
		want := tlink.want
		if !want {
			tlink.watching = false
			tlink.Unlock()
			return
		}
		tlink.Unlock()
		trayLinkCheck(false)
	}
}
