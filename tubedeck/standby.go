package main

// ===== 리모컨 대기 (트레이) =====
// 폰으로 조작을 켜 두면, 창을 닫아도 프로그램이 끝나지 않고 작업 표시줄 오른쪽 알림 영역(트레이)에
// 리모컨 아이콘으로 남아 기다림. 폰에서 곡·영상을 고르면 창을 다시 열고 바로 재생.
// '--standby'로 켜면 창 없이 대기 상태로 시작 (Windows 시작할 때 자동 실행용).

import (
	"encoding/json"
	"net/http"
	"os"
	"time"
)

var startStandby bool // --standby 로 시작

func hasArg(a string) bool {
	for _, x := range os.Args[1:] {
		if x == a {
			return true
		}
	}
	return false
}

// 창이 닫혀도 대기할지 (폰으로 조작이 켜져 있고, 대기를 끄지 않았을 때)
func standbyOn() bool {
	rm.Lock()
	defer rm.Unlock()
	return rm.On && (!rm.NoStandby || remoteWake)
}

// 설정에 맞춰 트레이 아이콘·자동 실행을 맞춤
func standbyApply() {
	on := standbyOn()
	rm.Lock()
	auto := rm.AutoStart && on
	rm.Unlock()
	if on {
		trayUse(remoteAppName + " — 폰 리모컨 대기 중")
	} else {
		trayRelease()
	}
	setAutoStart(auto)
}

func registerStandby(mux *http.ServeMux) {
	mux.HandleFunc("/api/remote/standby", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Standby   *bool
			AutoStart *bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		rm.Lock()
		if b.Standby != nil {
			rm.NoStandby = !*b.Standby
		}
		if b.AutoStart != nil {
			rm.AutoStart = *b.AutoStart
		}
		rmSaveLocked()
		rm.Unlock()
		standbyApply()
		w.WriteHeader(204)
	})
	go standbyApply()
}

// 트레이 메뉴에서
func trayOpen() { standbyOpen(false) }
func trayPair() { standbyOpen(true) }
func trayQuit() { trayRelease(); time.Sleep(200 * time.Millisecond); standbyQuit() }

// 트레이 메뉴 (공용 트레이 하위 메뉴, 또는 이 프로그램 아이콘의 메뉴)
func trayItems() []trayItem {
	var items []trayItem
	if offStatusLine() == "" && time.Since(time.Unix(offFinishedAt.Load(), 0)) < 20*time.Second {
		items = append(items, trayItem{ID: 19, Label: "✓ 오프라인 저장을 마쳤어요", Disabled: true}, trayItem{ID: 20, Label: "오프라인 보관함 열기"}, traySep())
	}
	if line := offStatusLine(); line != "" { // 오프라인 저장 중: 진행 상황 (메뉴가 열려 있어도 1초마다 새로)
		items = append(items, trayItem{ID: 19, Label: line, Disabled: true}, trayItem{ID: 20, Label: "오프라인 보관함 열기"})
		if offTrayMode() { // 창을 닫고 계속 받는 중
			items = append(items, trayItem{ID: 21, Label: "저장 멈추고 끝내기"})
		}
		items = append(items, traySep())
		if offTrayMode() && !standbyOn() {
			return append(items, trayItem{ID: 1, Label: "열기"})
		}
	}
	return append(items, []trayItem{
		{ID: 1, Label: "열기"},
		{ID: 2, Label: "폰 연결 QR"},
		traySep(),
		{ID: 3, Label: "시작할 때 리모컨 대기", Checked: trayAutoOn(), Toggle: true},
		traySep(),
		{ID: 9, Label: "끝내기"},
	}...)
}

func trayDo(id int) {
	switch id {
	case 1, trayBalloonID:
		trayOpen()
	case 2:
		trayPair()
	case 3:
		trayToggleAuto()
	case 20:
		openUIOnce(appURL + "#/offline")
	case 21: // 저장 멈추고 끝내기 (그사이 다 받았으면 아무것도 안 함)
		if n, _, _ := offPendingNow(); n > 0 {
			offQuitNow()
		}
	case 9:
		if n, _, _ := offPendingNow(); n > 0 {
			offQuitNow() // 받다 만 파일을 정리하고 끝냄
		}
		trayQuit()
	}
}
func trayToggleAuto() {
	rm.Lock()
	rm.AutoStart = !rm.AutoStart
	rmSaveLocked()
	rm.Unlock()
	standbyApply()
}
func trayAutoOn() bool {
	rm.Lock()
	defer rm.Unlock()
	return rm.AutoStart
}
