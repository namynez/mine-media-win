package main

// AI 받기 진행 창 (Win32: 글 두 줄 + 막대 + 버튼 두 개). 트레이 GUI 스레드에서 만들고 고침.

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	wmAIShow     = 0x8001 + 20
	wmAIUpd      = 0x8001 + 21
	idAIBtnClose = 501
	idAIBtnStart = 502
)

var aiw struct {
	hwnd, title, detail, bar, pct, btnStart uintptr
	proc                                    uintptr
	font, fontBig                           uintptr
}

var (
	comctl       = syscall.NewLazyDLL("comctl32.dll")
	pInitCC      = comctl.NewProc("InitCommonControlsEx")
	pSendMsg     = u32.NewProc("SendMessageW")
	pSetText     = u32.NewProc("SetWindowTextW")
	pShowWnd     = u32.NewProc("ShowWindow")
	pCreateFont  = gdi.NewProc("CreateFontW")
	pGetSysColor = u32.NewProc("GetSysColorBrush")
	pEnableWnd   = u32.NewProc("EnableWindow")
)

func guiAIShow() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmAIShow, 0, 0)
	}
}

func guiAIUpdate() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmAIUpd, 0, 0)
	}
}

var u16keep [][]uint16 // 시스템 호출이 끝날 때까지 글자 메모리를 붙잡아 둠 (GC 가 치우지 않게)
var u16i int

func u16(s string) uintptr {
	b, _ := syscall.UTF16FromString(s)
	if len(u16keep) < 64 {
		u16keep = append(u16keep, b)
	} else {
		u16keep[u16i%64] = b
		u16i++
	}
	return uintptr(unsafe.Pointer(&b[0]))
}

func aiWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case 0x0111: // WM_COMMAND
		switch wp & 0xFFFF {
		case idAIBtnClose:
			pShowWnd.Call(hwnd, 0)
		case idAIBtnStart:
			go aiStartPrepare()
		}
		return 0
	case 0x0010: // WM_CLOSE: 숨기기만 (받기는 계속)
		pShowWnd.Call(hwnd, 0)
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

// 트레이 GUI 스레드에서 (wndProc 의 wmAIShow)
func aiCreateWindow() {
	if aiw.hwnd != 0 {
		return
	}
	icc := struct{ Size, ICC uint32 }{8, 0x20 /*ICC_PROGRESS_CLASS*/}
	pInitCC.Call(uintptr(unsafe.Pointer(&icc)))
	aiw.proc = syscall.NewCallback(aiWndProc)
	hInst, _, _ := pGetModule.Call(0)
	bg, _, _ := pGetSysColor.Call(15) // COLOR_BTNFACE
	cls, _ := syscall.UTF16PtrFromString("MineMediaAIProg")
	wc := wndClassEx{LpfnWndProc: aiw.proc, HInstance: hInst, LpszClassName: cls, HbrBackground: bg}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	tray.Lock()
	wc.HIcon, wc.HIconSm = tray.icon, tray.icon
	tray.Unlock()
	pRegisterCls.Call(uintptr(unsafe.Pointer(&wc)))
	dpi := uintptr(96)
	if p := u32.NewProc("GetDpiForSystem"); p.Find() == nil {
		dpi, _, _ = p.Call()
	}
	sc := func(v int) uintptr { return uintptr(v) * dpi / 96 }
	const style = 0x00C00000 | 0x00080000 | 0x00020000 // WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX
	aiw.hwnd, _, _ = pCreateWnd.Call(0, uintptr(unsafe.Pointer(cls)), u16("MineMedia AI 준비"), style, sc(200), sc(160), sc(520), sc(230), 0, 0, hInst, 0)
	if aiw.hwnd == 0 {
		return
	}
	aiw.font, _, _ = pCreateFont.Call(^uintptr(sc(15))+1, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, u16("Malgun Gothic"))
	aiw.fontBig, _, _ = pCreateFont.Call(^uintptr(sc(19))+1, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, u16("Malgun Gothic"))
	child := func(cls, text string, style uintptr, x, y, w, h int, id uintptr, font uintptr) uintptr {
		c, _, _ := pCreateWnd.Call(0, u16(cls), u16(text), 0x40000000|0x10000000|style, sc(x), sc(y), sc(w), sc(h), aiw.hwnd, id, hInst, 0)
		if font != 0 {
			pSendMsg.Call(c, 0x0030 /*WM_SETFONT*/, font, 1)
		}
		return c
	}
	aiw.title = child("STATIC", "", 0, 16, 14, 470, 26, 0, aiw.fontBig)
	aiw.bar = child("msctls_progress32", "", 0, 16, 48, 410, 20, 0, 0)
	aiw.pct = child("STATIC", "", 0x2 /*SS_RIGHT*/, 430, 48, 56, 22, 0, aiw.font)
	aiw.detail = child("STATIC", "", 0, 16, 78, 470, 60, 0, aiw.font)
	aiw.btnStart = child("BUTTON", "받기 시작 / 이어 받기", 0, 16, 146, 180, 30, idAIBtnStart, aiw.font)
	child("BUTTON", "닫기 (받기는 계속)", 0, 306, 146, 180, 30, idAIBtnClose, aiw.font)
	pSendMsg.Call(aiw.bar, 0x0401 /*PBM_SETRANGE*/, 0, 1000<<16)
}

// 트레이 GUI 스레드에서 (wmAIUpd)
func aiRefreshWindow() {
	if aiw.hwnd == 0 {
		return
	}
	p := aiCur()
	pSetText.Call(aiw.title, u16(p.Title))
	pSetText.Call(aiw.detail, u16(p.Detail))
	if p.Percent >= 0 {
		pSendMsg.Call(aiw.bar, 0x0402 /*PBM_SETPOS*/, uintptr(p.Percent*10), 0)
		pSetText.Call(aiw.pct, u16(fmt.Sprintf("%.0f%%", p.Percent)))
	} else {
		pSendMsg.Call(aiw.bar, 0x0402, 0, 0)
		pSetText.Call(aiw.pct, u16(""))
	}
	en := uintptr(0)
	if p.Phase == "idle" || p.Phase == "error" {
		en = 1
	}
	pEnableWnd.Call(aiw.btnStart, en)
}

func aiWndMsg(msg uint32) bool {
	switch msg {
	case wmAIShow:
		aiCreateWindow()
		aiRefreshWindow()
		if aiw.hwnd != 0 {
			pShowWnd.Call(aiw.hwnd, 5 /*SW_SHOW*/)
			pSetFg.Call(aiw.hwnd)
		}
		return true
	case wmAIUpd:
		aiRefreshWindow()
		return true
	}
	return false
}
