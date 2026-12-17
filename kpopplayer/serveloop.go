package main

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// 폰(특히 아이폰): 앱이 오래 잠들어 있으면 시스템이 듣는 소켓을 회수해 Serve 가 끝나거나 먹통이 됨.
// → 같은 주소로 다시 열어 계속 (화면의 주소·저장소가 그대로 유지되게 같은 포트).
var (
	srvLnMu sync.Mutex
	srvLn   net.Listener
)

func serveLoop(srv *http.Server, ln net.Listener) {
	addr := ln.Addr().String()
	for {
		srvLnMu.Lock()
		srvLn = ln
		srvLnMu.Unlock()
		err := srv.Serve(ln)
		if err == http.ErrServerClosed || !onAndroid {
			return
		}
		logf("서버 소켓이 닫혀 다시 엶: %v", err)
		for {
			l, e := net.Listen("tcp", addr)
			if e == nil {
				ln = l
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
}

// 앱이 깨어났는데 응답이 없을 때: 지금 소켓을 닫아 serveLoop 가 새로 열게 함
func relistenNow() {
	srvLnMu.Lock()
	l := srvLn
	srvLnMu.Unlock()
	if l != nil {
		l.Close()
	}
}
