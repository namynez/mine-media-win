package main

// ===== PC: 오프라인 저장 중에 창을 닫았을 때 =====
// "끝낼까요, 계속 받을까요?"를 묻고, [계속 받기]를 고르면 창 없이 트레이에만
// "오프라인 저장 중 45%"로 남아 있다가 다 받으면 알려 주고 끝냄.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var offClose struct {
	sync.Mutex
	asking, keep bool
	ch           chan string // 묻는 창(offclose.html)의 대답
}

// 묻는 창의 대답을 기다릴 통로
func offCloseWait() chan string {
	offClose.Lock()
	defer offClose.Unlock()
	offClose.ch = make(chan string, 1)
	return offClose.ch
}

func registerOffClose(mux *http.ServeMux) {
	go offTipLoop()
	mux.HandleFunc("/api/offline/close", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ Choice string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.Choice != "quit" {
			b.Choice = "keep"
		}
		offClose.Lock()
		ch := offClose.ch
		offClose.Unlock()
		if ch != nil {
			select {
			case ch <- b.Choice:
			default:
			}
		}
		w.WriteHeader(204)
	})
}

// 받는 중이거나 기다리는 오프라인 저장
func offPendingNow() (n int, title string, pct float64) {
	offMu.Lock()
	defer offMu.Unlock()
	offLoad()
	for _, it := range offItems {
		switch it.Status {
		case "downloading":
			n++
			title, pct = it.Title, it.Progress
		case "queued":
			n++
		}
	}
	return
}

var offFinishedAt atomic.Int64 // 방금 다 받은 때 (트레이 메뉴에 잠시 '마쳤어요')

func offDownloadingNow() bool {
	offMu.Lock()
	defer offMu.Unlock()
	for _, it := range offItems {
		if it.Status == "downloading" {
			return true
		}
	}
	return false
}

func offKeepMode() bool {
	offClose.Lock()
	defer offClose.Unlock()
	return offClose.keep
}

// 트레이에 오프라인 저장 메뉴를 보일 때 (묻는 중 또는 계속 받는 중)
func offTrayMode() bool {
	offClose.Lock()
	defer offClose.Unlock()
	return offClose.keep || offClose.asking
}

func offStatusLine() string {
	n, _, pct := offPendingNow()
	if n == 0 {
		return ""
	}
	s := fmt.Sprintf("오프라인 저장 중 %d%%", int(pct*100))
	if !offDownloadingNow() {
		s = "오프라인 저장 대기 중"
	}
	if n > 1 {
		s += fmt.Sprintf(" · %d개 남음", n)
	}
	return s
}

// 창이 닫힌 걸 알았을 때(종료 직전): 계속 실행해야 하면 true
func offCloseHandle() bool {
	n, title, pct := offPendingNow()
	offClose.Lock()
	if n == 0 {
		offClose.Unlock()
		return false
	}
	if offClose.asking {
		offClose.Unlock()
		return true
	}
	if offClose.keep {
		offClose.Unlock()
		return time.Since(time.Unix(lastPing.Load(), 0)) < 6*time.Hour // 최대 6시간
	}
	offClose.asking = true
	offClose.Unlock()
	trayUse(remoteAppName + " — " + offStatusLine()) // 묻는 동안에도 트레이에 보임
	go func() {
		msg := fmt.Sprintf("아직 오프라인 저장이 끝나지 않았어요 (%d개 남음).", n)
		if title != "" {
			msg += fmt.Sprintf("\n받는 중: %s (%d%%)", title, int(pct*100))
		}
		choice := askOfflineClose(msg)
		logf("오프라인 저장 중 창 닫힘 → %s", choice)
		if choice == "quit" {
			offQuitNow()
			return
		}
		offClose.Lock()
		offClose.keep, offClose.asking = true, false
		offClose.Unlock()
		trayUse(remoteAppName + " — " + offStatusLine())
		go offTrayLoop()
	}()
	return true
}

// 트레이 글자를 진행률로 바꾸다가, 다 받으면 알리고 트레이를 정리
func offTrayLoop() {
	done0 := offDoneCount()
	for {
		time.Sleep(2 * time.Second)
		if !offKeepMode() {
			return
		}
		if offStatusLine() != "" {
			continue
		}
		offClose.Lock()
		offClose.keep = false
		offClose.Unlock()
		d := offDoneCount() - done0
		if d < 1 {
			d = 1
		}
		trayHostNotify(remoteAppName, fmt.Sprintf("오프라인 저장을 마쳤어요 (%d개) · 오프라인 보관함에서 인터넷 없이 볼 수 있어요", d))
		if standbyOn() {
			standbyApply()
		} else {
			time.Sleep(1500 * time.Millisecond)
			trayRelease()
		}
		return
	}
}

func offDoneCount() int {
	offMu.Lock()
	defer offMu.Unlock()
	n := 0
	for _, it := range offItems {
		if it.Status == "done" {
			n++
		}
	}
	return n
}

// 저장을 멈추고 끝냄: 받던 영상은 대기열로 돌려 두고, 다음에 켜면 받은 데부터 이어 받음
func offQuitNow() {
	offMu.Lock()
	cur := offCurID
	if cur != "" && offCancel != nil {
		offPaused = true
		offCancel()
	}
	offMu.Unlock()
	if cur != "" {
		for i := 0; i < 30; i++ { // 받기가 멈출 때까지 잠깐
			time.Sleep(100 * time.Millisecond)
			offMu.Lock()
			c := offCurID
			offMu.Unlock()
			if c == "" {
				break
			}
		}
	}
	offMu.Lock()
	for _, it := range offItems {
		if it.Status == "downloading" {
			it.Status = "queued"
		}
	}
	offSaveLocked()
	offMu.Unlock()
	trayRelease()
	logf("오프라인 저장을 멈추고 끝냄")
	saveLibraryNow()
	time.Sleep(150 * time.Millisecond)
	os.Exit(0)
}

// 받다 만 파일 (썸네일은 남김)
func offRemovePartial(id string) {
	matches, _ := filepath.Glob(filepath.Join(offlineDir(), id+".*"))
	for _, m := range matches {
		if strings.HasSuffix(m, ".jpg") {
			continue
		}
		os.RemoveAll(m)
	}
}

// 창 닫힘 신호(bye) 뒤: 새로고침이 아니고 창이 정말 없어졌으면 바로 물음 (3분을 기다리지 않게)
func offWatchClose(byeAt time.Time) {
	if onAndroid {
		return
	}
	if n, _, _ := offPendingNow(); n == 0 {
		return
	}
	gone := 0
	for i := 0; i < 30; i++ {
		time.Sleep(time.Second)
		if time.Unix(lastPing.Load(), 0).After(byeAt.Add(-idleTimeout + 36*time.Second)) { // 다시 신호가 옴 (새로고침·다른 창)
			return
		}
		if mainWindowExists() {
			gone = 0
			continue
		}
		if gone++; gone >= 2 { // 리모컨 대기 중이어도 물음 (창을 닫아도 프로그램은 남지만 받는 중임을 알림)
			offCloseHandle()
			return
		}
	}
}

// 트레이가 떠 있으면(리모컨 대기·계속 받기) 오프라인 저장 진행률을 툴팁에 실시간으로 (창이 열려 있어도)
func offTipLoop() {
	if onAndroid {
		return
	}
	last := ""
	for {
		time.Sleep(time.Second)
		tlink.Lock()
		want := tlink.want
		tlink.Unlock()
		line := offStatusLine()
		switch {
		case line != "" && want:
			if tip := remoteAppName + " — " + line; tip != last {
				last = tip
				trayUse(tip)
			}
		case line == "" && last != "":
			last = ""
			offFinishedAt.Store(time.Now().Unix()) // 메뉴에 잠시 '마쳤어요'로
			if standbyOn() && !offKeepMode() {
				standbyApply() // 원래 글자(폰 리모컨 대기 중)로
			}
		}
	}
}

// 새 창을 열 때: 오프라인 저장 중(또는 받을 영상이 남음)이면 보관함 화면으로
func offOpenHash() string {
	if onAndroid {
		return ""
	}
	if n, _, _ := offPendingNow(); n > 0 {
		return "#/offline"
	}
	return ""
}
