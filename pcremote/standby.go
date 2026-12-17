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
		trayUse(trayTip())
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
	return []trayItem{
		{ID: 1, Label: "연결 창 열기"},
		traySep(),
		{ID: 3, Label: "시작할 때 실행", Checked: trayAutoOn(), Toggle: true},
		{ID: 4, Label: "연결된 폰 모두 해제"},
		traySep(),
		{ID: 9, Label: "끝내기"},
	}
}

func trayDo(id int) {
	switch id {
	case 1, trayBalloonID:
		trayOpen()
	case 3:
		trayToggleAuto()
	case 4:
		trayForgetAll()
	case 9:
		trayQuit()
	}
}

// 풍선 알림 (공용 트레이가 있으면 그쪽으로)
func trayNotify(title, text string) {
	if trayLinked() && trayHostNotify(title, text) {
		return
	}
	localTrayNotify(title, text)
}
func trayToggleAuto() {
	rm.Lock()
	rm.AutoStart = !rm.AutoStart
	rmSaveLocked()
	rm.Unlock()
	standbyApply()
}

// 연결된 폰 모두 해제 (다시 쓰려면 QR이나 번호로 새로 연결)
func trayForgetAll() {
	rm.Lock()
	n := len(rm.Devices)
	rm.Devices = nil
	rmSaveLocked()
	rm.Unlock()
	logf("연결된 폰 %d대 모두 해제", n)
	trayNotify("연결된 폰을 모두 해제했어요", "다시 쓰려면 연결 창의 QR 코드로 새로 연결하세요.")
}

func trayAutoOn() bool {
	rm.Lock()
	defer rm.Unlock()
	return rm.AutoStart
}
