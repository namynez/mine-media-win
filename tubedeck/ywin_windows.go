package main

// 따라다니는 유튜브 창 (12-24 사용자): 퍼가기가 막힌 영상은 youtube.com 영상 페이지를 Brave 앱 창으로 열고,
// TubeDeck 창의 플레이어 자리에 겹쳐 둠. TubeDeck 창에 딸린 창(owner)이라 최소화·앞으로 오기가 같이 되고,
// TubeDeck 창을 옮기거나 크기를 바꾸면 따라옴. 사용자가 유튜브 창을 직접 끌어 옮기면 떨어져 보통 창이 됨.

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	pIsWindow        = u32.NewProc("IsWindow")
	pIsIconic        = u32.NewProc("IsIconic")
	pClientToScreen  = u32.NewProc("ClientToScreen")
	pGetWindowRect   = u32.NewProc("GetWindowRect")
	pSetWindowLongPt = u32.NewProc("SetWindowLongPtrW")
	pGetAsyncKey     = u32.NewProc("GetAsyncKeyState")
	pSetThreadDpiCtx = u32.NewProc("SetThreadDpiAwarenessContext")
)

type rect32 struct{ L, T, R, B int32 }

var (
	ywMu       sync.Mutex
	ywHwnd     uintptr
	ywID       string
	ywPosR     ywinRect
	ywHave     bool // 자리를 받았는지
	ywDetached bool
	ywShown    bool
	ywLastSet  rect32
	ywLoopOn   bool
)

// 지금 보이는 Chromium 계열 최상위 창들
var (
	ywEnumOut []uintptr
	ywEnumMu  sync.Mutex
	ywEnumCB  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) == "Chrome_WidgetWin_1" {
			ywEnumOut = append(ywEnumOut, hwnd)
		}
		return 1
	})
)

func chromeWindows() map[uintptr]bool {
	ywEnumMu.Lock()
	defer ywEnumMu.Unlock()
	ywEnumOut = nil
	pEnumWindows.Call(ywEnumCB, 0)
	m := map[uintptr]bool{}
	for _, h := range ywEnumOut {
		m[h] = true
	}
	return m
}

func winText(h uintptr) string {
	txt := make([]uint16, 512)
	pGetText.Call(h, uintptr(unsafe.Pointer(&txt[0])), 512)
	return syscall.UTF16ToString(txt)
}

func isWin(h uintptr) bool { r, _, _ := pIsWindow.Call(h); return h != 0 && r != 0 }

func mainHwnd() uintptr {
	mainMu.Lock()
	defer mainMu.Unlock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	return mainWin
}

func ywinOpen(id string, t int) bool {
	ywMu.Lock()
	if isWin(ywHwnd) && ywID == id {
		h := ywHwnd
		ywMu.Unlock()
		pShowWindow.Call(h, 9) // SW_RESTORE
		return true
	}
	old := ywHwnd
	ywHwnd, ywID, ywDetached, ywShown = 0, "", false, false
	ywMu.Unlock()
	if isWin(old) {
		pPostMessage.Call(old, 0x0010, 0, 0)
	}
	before := chromeWindows()
	u := ytOrigin + "/watch?v=" + id
	if t > 3 {
		u += fmt.Sprintf("&t=%ds", t)
	}
	if !launchBraveWindow(u, "--window-size=640,400") {
		return false
	}
	// 새로 생긴 창 찾기 (Brave 가 이미 떠 있으면 그 프로세스가 창을 만듦)
	var h uintptr
	for i := 0; i < 50 && h == 0; i++ {
		time.Sleep(200 * time.Millisecond)
		for w := range chromeWindows() {
			if before[w] {
				continue
			}
			tt := winText(w)
			if tt == "TubeDeck" || strings.HasSuffix(tt, " - TubeDeck") || strings.HasPrefix(tt, "TubeDeck 미니") {
				continue
			}
			h = w
			break
		}
	}
	if h == 0 {
		logf("유튜브 창: 새 창을 찾지 못함 (%s)", id)
		return false
	}
	if m := mainHwnd(); m != 0 {
		pSetWindowLongPt.Call(h, ^uintptr(7), m) // GWLP_HWNDPARENT(-8): TubeDeck 창에 딸린 창
	}
	ywMu.Lock()
	ywHwnd, ywID = h, id
	start := !ywLoopOn
	ywLoopOn = true
	ywMu.Unlock()
	logf("유튜브 창: %s 열림", id)
	if start {
		go ywinLoop()
	}
	return true
}

func ywinPos(r ywinRect) {
	ywMu.Lock()
	ywPosR, ywHave = r, true
	ywMu.Unlock()
}

func ywinClose() {
	ywMu.Lock()
	h := ywHwnd
	ywHwnd, ywID, ywHave = 0, "", false
	ywMu.Unlock()
	if isWin(h) {
		pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
	}
}

func ywinFront() {
	ywMu.Lock()
	h := ywHwnd
	ywMu.Unlock()
	if isWin(h) {
		bringWindowFront(h)
		const swpNoMove, swpNoSize = 0x2, 0x1
		pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, swpNoMove|swpNoSize) // HWND_NOTOPMOST: 항상 위는 풀어 둠
	}
}

func ywinState() ywinInfo {
	ywMu.Lock()
	defer ywMu.Unlock()
	if !isWin(ywHwnd) {
		ywHwnd, ywID = 0, ""
		return ywinInfo{}
	}
	return ywinInfo{Open: true, ID: ywID, Detached: ywDetached}
}

// 40ms 마다 TubeDeck 창의 플레이어 자리로 옮김
func ywinLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if pSetThreadDpiCtx.Find() == nil {
		pSetThreadDpiCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2: 화면 배율과 상관없이 실제 화소로
	}
	defer func() { ywMu.Lock(); ywLoopOn = false; ywMu.Unlock() }()
	var main uintptr
	idle := 0
	for {
		time.Sleep(40 * time.Millisecond)
		ywMu.Lock()
		h, r, have, det, shown, last := ywHwnd, ywPosR, ywHave, ywDetached, ywShown, ywLastSet
		ywMu.Unlock()
		if !isWin(h) {
			if idle++; idle > 250 { // 10초 동안 창이 없으면 쉼 (다시 열면 새로 시작)
				return
			}
			continue
		}
		idle = 0
		if det {
			continue
		}
		// 사용자가 유튜브 창 제목줄을 끌어 옮김 → 떨어뜨림 (보통 창)
		var cur rect32
		pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&cur)))
		fg, _, _ := pGetForeground.Call()
		lb, _, _ := pGetAsyncKey.Call(0x01)
		if shown && fg == h && lb&0x8000 != 0 && (abs32(cur.L-last.L) > 4 || abs32(cur.T-last.T) > 4) {
			ywMu.Lock()
			ywDetached = true
			ywMu.Unlock()
			pSetWindowLongPt.Call(h, ^uintptr(7), 0)
			logf("유튜브 창: 사용자가 옮겨 따로 떨어짐")
			continue
		}
		if !isWin(main) {
			main = mainHwnd()
			if main != 0 {
				pSetWindowLongPt.Call(h, ^uintptr(7), main)
			}
		}
		if main == 0 || !have {
			continue
		}
		if ic, _, _ := pIsIconic.Call(main); ic != 0 {
			continue
		}
		if !r.Vis || r.W < 40 || r.H < 30 {
			if shown {
				pShowWindow.Call(h, 0) // SW_HIDE: TubeDeck 이 다른 화면으로 가면 숨김
				ywMu.Lock()
				ywShown = false
				ywMu.Unlock()
			}
			continue
		}
		dpr := r.DPR
		if dpr <= 0 {
			dpr = 1
		}
		var pt struct{ X, Y int32 }
		pClientToScreen.Call(main, uintptr(unsafe.Pointer(&pt)))
		want := rect32{L: pt.X + int32(r.X*dpr+0.5), T: pt.Y + int32(r.Y*dpr+0.5)}
		want.R, want.B = want.L+int32(r.W*dpr+0.5), want.T+int32(r.H*dpr+0.5)
		if shown && want == last && abs32(cur.L-want.L) <= 1 && abs32(cur.T-want.T) <= 1 {
			continue
		}
		const swpNoActivate, swpNoZOrder, swpShow = 0x10, 0x4, 0x40
		pSetWindowPos.Call(h, 0, uintptr(want.L), uintptr(want.T), uintptr(want.R-want.L), uintptr(want.B-want.T), swpNoActivate|swpNoZOrder|swpShow)
		if !shown {
			pShowWindow.Call(h, 4) // SW_SHOWNOACTIVATE
		}
		pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&cur)))
		ywMu.Lock()
		ywShown, ywLastSet = true, cur
		if cur.L == want.L && cur.T == want.T {
			ywLastSet = want
		}
		ywMu.Unlock()
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
