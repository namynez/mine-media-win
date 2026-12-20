package main

// Claude 가 MineMedia 도구로 일하는 동안 화면 위쪽에 띄우는 투명 표시 (12-21 사용자 요청).
// MineMediaMCP 가 도구를 시작·끝낼 때 /api/activity 로 알림. 창은 클릭이 통과해 다른 창에 영향 없음.

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"
)

type actItem struct {
	Label string
	At    time.Time
}

var act struct {
	sync.Mutex
	items  map[string]actItem
	label  string    // 지금 보여 줄 일
	since  time.Time // 처음 시작
	endAt  time.Time // 모두 끝난 때 (잠깐 '끝'을 보여 주고 숨김)
	ticker bool
}

const actLinger = 1500 * time.Millisecond

type actView struct {
	On    bool
	Done  bool
	Label string
	N     int
	Secs  int
}

func actGet() actView {
	if !actBarOn() { // 트레이에서 끔
		return actView{}
	}
	act.Lock()
	defer act.Unlock()
	now := time.Now()
	for k, it := range act.items { // 끝 알림을 놓친 것은 10분 뒤 버림
		if now.Sub(it.At) > 10*time.Minute {
			delete(act.items, k)
		}
	}
	if len(act.items) == 0 {
		if act.since.IsZero() || (!act.endAt.IsZero() && now.Sub(act.endAt) > actLinger) {
			return actView{}
		}
		return actView{On: true, Done: true, Label: act.label, Secs: int(act.endAt.Sub(act.since).Seconds())}
	}
	// 가장 최근에 시작한 일
	ks := make([]string, 0, len(act.items))
	for k := range act.items {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return act.items[ks[i]].At.After(act.items[ks[j]].At) })
	return actView{On: true, Label: act.items[ks[0]].Label, N: len(ks), Secs: int(now.Sub(act.since).Seconds())}
}

func actEvent(op, id, label string) {
	act.Lock()
	if act.items == nil {
		act.items = map[string]actItem{}
	}
	now := time.Now()
	switch op {
	case "begin":
		if len(act.items) == 0 && (act.endAt.IsZero() || now.Sub(act.endAt) > actLinger || act.since.IsZero()) {
			act.since = now
		}
		act.items[id] = actItem{label, now}
		act.label, act.endAt = label, time.Time{}
	case "end":
		if it, ok := act.items[id]; ok {
			act.label = it.Label
			delete(act.items, id)
		}
		if len(act.items) == 0 {
			act.endAt = now
		}
	}
	start := !act.ticker
	act.ticker = true
	act.Unlock()
	guiActUpdate()
	if start {
		go func() { // 걸린 시간·숨기기·깜박임을 위해 0.25초마다 다시 그림
			for {
				time.Sleep(250 * time.Millisecond)
				v := actGet()
				guiActUpdate()
				if !v.On {
					act.Lock()
					if len(act.items) == 0 {
						act.ticker = false
						act.since = time.Time{}
						act.Unlock()
						return
					}
					act.Unlock()
				}
			}
		}()
	}
}

func actRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/activity", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get(trayHeader) == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ Op, ID, Label string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.ID != "" && (b.Op == "begin" || b.Op == "end") {
			actEvent(b.Op, b.ID, b.Label)
		}
		w.WriteHeader(204)
	})
}
