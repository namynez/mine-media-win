package main

import (
	"syscall"
	"unsafe"
)

const wmActUI = 0x8001 + 42 // Claude 작업 표시 다시 그리기

var aw struct {
	lw      *lwin
	p       actPanel
	shown   bool
	cx, top int
}

var actProcCB uintptr

func guiActUpdate() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmActUI, 0, 0)
	}
}

func actProc(hwnd, msg, wp, lp uintptr) uintptr {
	if uint32(msg) == 0x84 { // WM_NCHITTEST: 마우스는 아래 창으로
		return ^uintptr(0) // HTTRANSPARENT (-1)
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

// GUI 스레드에서
func actUIUpdate() {
	v := actGet()
	if !v.On {
		if aw.shown {
			pShowWnd.Call(aw.lw.hwnd, 0)
			aw.shown = false
		}
		return
	}
	if aw.lw == nil {
		actProcCB = syscall.NewCallback(actProc)
		tray.Lock()
		ic := tray.iconBig
		tray.Unlock()
		cls := regClass("MineMediaActivity", actProcCB, ic)
		hInst, _, _ := pGetModule.Call(0)
		title, _ := syscall.UTF16PtrFromString("Claude 작업 중")
		// LAYERED|TRANSPARENT(클릭 통과)|TOPMOST|TOOLWINDOW|NOACTIVATE
		h, _, _ := pCreateWnd.Call(0x80000|0x20|0x8|0x80|0x08000000, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
			0x80000000 /*POPUP*/, 0, 0, 10, 10, 0, 0, hInst, 0)
		aw.lw = newLwin()
		aw.lw.hwnd = h
		aw.lw.alpha = 215 // 반투명
	}
	if aw.lw.hwnd == 0 {
		return
	}
	a := &aw.p
	a.v, a.th, a.te = v, sysTheme(), aw.lw.te
	if !aw.shown {
		var pt [2]int32
		pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		hm, _ := monitorAt(pt[0], pt[1])
		a.sc = dpiOf(hm) / 96
	}
	a.layout()
	// 커서가 있는 화면의 위 가운데 (크기가 바뀌어도 가운데)
	var pt [2]int32
	pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if !aw.shown {
		_, mi := monitorAt(pt[0], pt[1])
		w := mi.Work
		aw.cx, aw.top = int(w.L+w.R)/2, int(w.T)+int(6*a.sc)
	}
	aw.lw.x, aw.lw.y = aw.cx-a.W/2, aw.top
	c := aw.lw.canvas(a.W, a.H)
	a.build(c)
	compose(c, a.panel, a.panel.H/2, a.sc, a.th.dark)
	aw.lw.present()
	if !aw.shown {
		pShowWnd.Call(aw.lw.hwnd, 4) // SW_SHOWNOACTIVATE
		aw.shown = true
	}
}
