package main

// Claude 연결(MCP) 전용 화면 통로 — 폰 리모컨과 별개.
// MineMediaMCP 가 /api/mcp/ui/call 로 동작(op)을 보내면, 열려 있는 화면(JS, mcpagent.js)이 /api/mcp/ui/events 로 받아
// 실행하고 /api/mcp/ui/reply 로 결과를 돌려줌. 화면의 버튼·메뉴·입력칸을 읽고 누르는 것, 재생 세부 조작 등.
// /api/mcp/win: 창 보이기·내리기·미니·전체 화면 (앱 쪽 Windows 함수). 모두 이 PC 안에서만 (폰 리모컨 서버에서는 막힘).

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type mcpPage struct {
	role string
	ch   chan []byte
	at   time.Time
}

var mcpUI = struct {
	sync.Mutex
	pages []*mcpPage
	wait  map[string]chan json.RawMessage
}{wait: map[string]chan json.RawMessage{}}

func mcpUIPage(role string) *mcpPage {
	mcpUI.Lock()
	defer mcpUI.Unlock()
	var best *mcpPage
	for _, p := range mcpUI.pages {
		if p.role == role && (best == nil || p.at.After(best.at)) {
			best = p
		}
	}
	return best
}

func registerMCPUI(mux *http.ServeMux) {
	mux.HandleFunc("/api/mcp/ui/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := sseOpen(w)
		if !ok {
			return
		}
		role := r.URL.Query().Get("role")
		if role == "" {
			role = "main"
		}
		p := &mcpPage{role: role, ch: make(chan []byte, 8), at: time.Now()}
		mcpUI.Lock()
		mcpUI.pages = append(mcpUI.pages, p)
		mcpUI.Unlock()
		defer func() {
			mcpUI.Lock()
			for i, x := range mcpUI.pages {
				if x == p {
					mcpUI.pages = append(mcpUI.pages[:i], mcpUI.pages[i+1:]...)
					break
				}
			}
			mcpUI.Unlock()
		}()
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-p.ch:
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-tk.C:
				fmt.Fprint(w, ": k\n\n")
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("/api/mcp/ui/reply", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			RID string `json:"rid"`
		}
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		json.Unmarshal(raw, &b)
		mcpUI.Lock()
		ch := mcpUI.wait[b.RID]
		delete(mcpUI.wait, b.RID)
		mcpUI.Unlock()
		if ch != nil {
			ch <- raw
		}
		w.WriteHeader(204)
	})
	// MCP → 화면: {role, op, args, open(창이 없으면 열기), timeout(초)}
	mux.HandleFunc("/api/mcp/ui/call", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			Role    string          `json:"role"`
			Op      string          `json:"op"`
			Args    json.RawMessage `json:"args"`
			Open    bool            `json:"open"`
			Timeout float64         `json:"timeout"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&b) != nil || b.Op == "" {
			jsonErr(w, 400, fmt.Sprintf("잘못된 요청"))
			return
		}
		if b.Role == "" {
			b.Role = "main"
		}
		p := mcpUIPage(b.Role)
		if p == nil && b.Open && b.Role == "main" {
			openUIOnce(appURL)
			for i := 0; i < 60 && p == nil; i++ {
				time.Sleep(250 * time.Millisecond)
				p = mcpUIPage(b.Role)
			}
			if p != nil {
				time.Sleep(1200 * time.Millisecond) // 화면이 처음 그려질 시간
			}
		}
		if p == nil {
			jsonErr(w, 409, fmt.Sprintf("%s 창이 열려 있지 않습니다", map[string]string{"main": "메인", "mini": "미니"}[b.Role]))
			return
		}
		rid := make([]byte, 6)
		rand.Read(rid)
		id := hex.EncodeToString(rid)
		ch := make(chan json.RawMessage, 1)
		mcpUI.Lock()
		mcpUI.wait[id] = ch
		mcpUI.Unlock()
		msg, _ := json.Marshal(map[string]any{"rid": id, "op": b.Op, "args": b.Args})
		select {
		case p.ch <- msg:
		case <-time.After(3 * time.Second):
		}
		to := time.Duration(b.Timeout * float64(time.Second))
		if to <= 0 || to > 120*time.Second {
			to = 15 * time.Second
		}
		select {
		case raw := <-ch:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Write(raw)
		case <-time.After(to):
			mcpUI.Lock()
			delete(mcpUI.wait, id)
			mcpUI.Unlock()
			jsonErr(w, 504, fmt.Sprintf("화면이 대답하지 않습니다 (창이 멈췄거나 닫히는 중)"))
		}
	})
	mux.HandleFunc("/api/mcp/win", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		act := r.URL.Query().Get("act")
		msg, err := mcpWin(act)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "msg": msg, "main": mcpUIPage("main") != nil, "mini": mcpUIPage("mini") != nil})
	})
}
