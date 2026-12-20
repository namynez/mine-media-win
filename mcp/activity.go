package main

// Claude 가 도구를 쓰는 동안 트레이가 화면 위쪽에 투명 표시를 띄우게 알림 (트레이 /api/activity).
// 트레이가 꺼져 있으면 조용히 넘어감. --pc-serve(음성 명령) 는 음성 창이 따로 보여 주므로 알리지 않음.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
)

var actSeq atomic.Int64
var actOff bool // 시험·--pc-serve

var actClient = &http.Client{Timeout: 800 * time.Millisecond}

func actPost(op, id, label string) {
	b, _ := json.Marshal(map[string]string{"op": op, "id": id, "label": label})
	req, _ := http.NewRequest("POST", "http://127.0.0.1:37890/api/activity", bytes.NewReader(b))
	req.Header.Set("X-MineMedia-Tray", "1")
	req.Header.Set("Content-Type", "application/json")
	if resp, err := actClient.Do(req); err == nil {
		resp.Body.Close()
	}
}

func actLabel(t *tool, a argMap) string {
	s := t.Title
	if s == "" {
		s = t.Name
	}
	if x := a.str("action"); x != "" {
		s += " · " + x
	}
	return clip(s, 60)
}

// 도구 시작에 부르고, 끝날 때 돌려받은 함수를 부름
func actBegin(t *tool, a argMap) func() {
	if actOff {
		return func() {}
	}
	id := fmt.Sprintf("%d-%d", time.Now().UnixNano()%1e9, actSeq.Add(1))
	go actPost("begin", id, actLabel(t, a))
	return func() { go actPost("end", id, "") }
}
