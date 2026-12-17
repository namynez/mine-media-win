package main

import (
	"fmt"
	"sync"
)

// 블루투스 서비스 주소 (폰 앱 BtLink.java와 같아야 함)
const (
	btSvcUUID  = "6d696e65-7263-4b52-8000-00000000b001"
	btRxUUID   = "6d696e65-7263-4b52-8000-00000000b002" // 폰 → PC (쓰기)
	btTxUUID   = "6d696e65-7263-4b52-8000-00000000b003" // PC → 폰 (알림)
	btInfoUUID = "6d696e65-7263-4b52-8000-00000000b004" // PC 이름·버전 (읽기)
)

var bt struct {
	sync.Mutex
	state, err string
	connected  bool
	mux        *btMux
}

func btSetStatus(state, err string) {
	bt.Lock()
	bt.state, bt.err = state, err
	bt.Unlock()
}

func btSetConnected(on bool) {
	bt.Lock()
	bt.connected = on
	bt.Unlock()
}

func btStatus() map[string]any {
	bt.Lock()
	defer bt.Unlock()
	return map[string]any{"state": bt.state, "err": bt.err, "connected": bt.connected}
}

func btStart() {
	m := newBtMux(func([]byte) error { return fmt.Errorf("아직") }, fmt.Sprintf("127.0.0.1:%d", remotePort), btInfoJSON)
	bt.Lock()
	bt.mux = m
	bt.Unlock()
	btPlatformStart(m)
}
