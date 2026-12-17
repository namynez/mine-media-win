package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------- 다른 프로그램이 TubeDeck 화면을 열기 (음악 플레이어 → 뮤직비디오) ----------------

var (
	remoteMu      sync.Mutex
	remoteHash    string
	remoteCh      = make(chan struct{})
	remoteWaiters atomic.Int32
)

func postRemote(base, hash string) bool {
	b, _ := json.Marshal(map[string]string{"hash": hash})
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Post(base+"api/remote", "application/json", bytes.NewReader(b))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 300
}

func takeRemote() string {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	h := remoteHash
	remoteHash = ""
	return h
}

func registerRemoteHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/remote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ Hash string }
		json.NewDecoder(r.Body).Decode(&b)
		if !strings.HasPrefix(b.Hash, "#/") || len(b.Hash) > 600 {
			http.Error(w, "bad", 400)
			return
		}
		remoteMu.Lock()
		remoteHash = b.Hash
		close(remoteCh)
		remoteCh = make(chan struct{})
		remoteMu.Unlock()
		logf("다른 프로그램의 요청으로 열기: %s", b.Hash)
		go func(h string) {
			time.Sleep(1500 * time.Millisecond)
			remoteMu.Lock()
			pending := remoteHash == h
			remoteMu.Unlock()
			if pending && remoteWaiters.Load() == 0 { // 열린 창이 없으면 새 창으로
				takeRemote()
				openUI(appURL + h)
				return
			}
			bringMainWindowFront()
		}(b.Hash)
		w.WriteHeader(204)
	})
	// 창(페이지)이 기다리다가 열 화면을 받아 감
	mux.HandleFunc("/api/remote/wait", func(w http.ResponseWriter, r *http.Request) {
		remoteWaiters.Add(1)
		defer remoteWaiters.Add(-1)
		remoteMu.Lock()
		ch := remoteCh
		remoteMu.Unlock()
		if h := takeRemote(); h != "" {
			writeJSON(w, map[string]string{"hash": h})
			return
		}
		select {
		case <-ch:
			if h := takeRemote(); h != "" {
				writeJSON(w, map[string]string{"hash": h})
				return
			}
		case <-time.After(25 * time.Second):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(204)
	})
}
