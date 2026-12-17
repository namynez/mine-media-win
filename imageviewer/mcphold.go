package main

// MineMedia MCP(Claude 연결)가 이 프로그램을 창 없이 쓰는 동안 저절로 끝나지 않게 붙잡아 둠.
// MCP가 1분마다 /api/mcp/hold 를 POST로 보내고, 3분 동안 소식이 없으면 평소처럼(창이 없으면) 끝남.
// --mcp 로 켜면 창을 띄우지 않음 (화면에 띄우라는 명령이 오면 그때 창을 엶).

import (
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

var mcpHoldAt atomic.Int64

func mcpStartArg() bool {
	for _, a := range os.Args[1:] {
		if strings.EqualFold(a, "--mcp") {
			return true
		}
	}
	return false
}

func mcpHeld() bool { return time.Since(time.Unix(mcpHoldAt.Load(), 0)) < 3*time.Minute }

func registerMCPHold(mux *http.ServeMux) {
	mux.HandleFunc("/api/mcp/hold", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mcpHoldAt.Store(time.Now().Unix())
		}
		// 화면(창)이 열려 있는지: 닫혀 있으면 MCP가 화면용 명령(리스트 다시 읽기 등)을 보내지 않음 (보내면 창이 열림)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if uiAlive() {
			w.Write([]byte(`{"ui":true}`))
		} else {
			w.Write([]byte(`{"ui":false}`))
		}
	})
}

func uiAlive() bool { return clientCount() > 0 }
