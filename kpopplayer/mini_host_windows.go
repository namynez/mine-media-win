//go:build windows

package main

import (
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// 미니 플레이어 '틀' 창
// Edge 창은 자기 안쪽에 제목 표시줄을 직접 그려서, 창 모양을 잘라내도 숨겨지지 않습니다.
// 그래서 테두리 없는 둥근 창(틀)을 이 프로그램이 직접 만들고, Edge 미니 창을 그 안에 넣은 뒤
// 제목 표시줄 부분이 틀 바깥(위쪽)으로 나가도록 배치합니다. 틀 밖은 보이지 않으므로 내용만 보입니다.

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	dwmapi                 = syscall.NewLazyDLL("dwmapi.dll")
	pRegisterClassExW      = user32.NewProc("RegisterClassExW")
	pCreateWindowExW       = user32.NewProc("CreateWindowExW")
	pDefWindowProcW        = user32.NewProc("DefWindowProcW")
	pGetMessageW           = user32.NewProc("GetMessageW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessageW      = user32.NewProc("DispatchMessageW")
	pSetParent             = user32.NewProc("SetParent")
	pGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	pCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsPopup        = 0x80000000
	wsChild        = 0x40000000
	wsClipChildren = 0x02000000
	wsExTopmost    = 0x00000008
	swShowNA       = 8
	wmClose        = 0x0010
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

var hostProc = syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmClose { // Alt+F4 등으로 닫으려 하면 숨기기만
		showWindow(hwnd, swHide)
		return 0
	}
	if msg == 0x0112 && wp&0xFFF0 == 0xF020 { // WM_SYSCOMMAND / SC_MINIMIZE: 미니 창은 최소화하지 않음
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
})

// 틀 창을 만들고 메시지 처리 스레드를 돌림. 실패하면 0
func createHostWindow() uintptr {
	ready := make(chan uintptr)
	go func() {
		runtime.LockOSThread()
		inst, _, _ := pGetModuleHandleW.Call(0)
		cls, _ := syscall.UTF16PtrFromString("KCPMiniHost")
		title, _ := syscall.UTF16PtrFromString("KCP 미니 플레이어")
		brush, _, _ := pCreateSolidBrush.Call(0x001A1411) // RGB(17,20,26)
		wc := wndClassEx{WndProc: hostProc, Instance: inst, ClassName: cls, Background: brush}
		wc.Size = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		h, _, err := pCreateWindowExW.Call(wsExToolWindow|wsExTopmost, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
			wsPopup|wsClipChildren, 0, 0, 10, 10, 0, 0, inst, 0)
		if h == 0 {
			logf("틀 창 만들기 실패: %v", err)
			ready <- 0
			return
		}
		// 윈도우 11: 둥근 모서리
		if pDwmSetWindowAttribute.Find() == nil {
			pref := int32(2) // DWMWCP_ROUND
			pDwmSetWindowAttribute.Call(h, 33, uintptr(unsafe.Pointer(&pref)), 4)
		}
		ready <- h
		var m winMsg
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	select {
	case h := <-ready:
		return h
	case <-time.After(3 * time.Second):
		return 0
	}
}

// Edge 미니 창을 틀 안으로 넣기
func (m *miniState) adopt() bool {
	if m.host == 0 {
		m.host = createHostWindow()
		if m.host == 0 {
			return false
		}
	}
	// 숨겨진 Edge 창은 웹 화면 영역을 만들지 않으므로, 우선 페이지가 알려준 테두리 값으로 추정해 넣고
	// 화면에 보인 뒤 실제 위치를 재서 맞춤 (layoutHost)
	win, cont, ok := measure(m.mini)
	if ok && cont.R-cont.L >= 50 && cont.B-cont.T >= 30 {
		m.offL, m.offT = int(cont.L-win.L), int(cont.T-win.T)
		m.offR, m.offB = int(win.R-cont.R), int(win.B-cont.B)
	} else {
		d := m.scale()
		bw := int(math.Round(m.metrics.DW / 2 * d))
		m.offL, m.offR, m.offB = bw, bw, bw
		m.offT = int(math.Round(m.metrics.DH*d)) - bw
		if m.offT < 0 {
			m.offT = 0
		}
	}
	m.fixes = 0

	st, _, _ := pGetWindowLongPtrW.Call(m.mini, idx(-16))
	pSetWindowLongPtrW.Call(m.mini, idx(-16), (st&^(wsPopup|wsMinimizeBox|wsMaximizeBox))|wsChild)
	if r, _, err := pSetParent.Call(m.mini, m.host); r == 0 {
		logf("미니 창을 틀에 넣기 실패: %v", err)
		pSetWindowLongPtrW.Call(m.mini, idx(-16), st)
		return false
	}
	logf("미니 창을 틀에 넣음 (제목줄/테두리 %d,%d / %d,%d)", m.offL, m.offT, m.offR, m.offB)
	m.hostGeom = [4]int{}
	return true
}

// 틀 크기·위치와, 그 안의 Edge 창 위치 맞추기 (바뀐 게 없으면 아무것도 안 함)
func (m *miniState) layoutHost() {
	if m.metrics == nil {
		return
	}
	d := m.scale()
	W := int(math.Round(m.metrics.W * d))
	H := int(math.Round(m.metrics.H * d))
	m.initPos(W, H, d)
	g := [4]int{m.x, m.y, W, H}
	if g == m.hostGeom {
		m.correctChild(W, H)
		return
	}
	sizeChanged := g[2] != m.hostGeom[2] || g[3] != m.hostGeom[3]
	pSetWindowPos.Call(m.host, hwndTopmost, uintptr(m.x), uintptr(m.y), uintptr(W), uintptr(H), swpNoActivate)
	if sizeChanged {
		// Edge 창은 제목줄·테두리만큼 왼쪽 위로 밀어서 틀 밖으로 숨김
		pSetWindowPos.Call(m.mini, 0, uintptr(-m.offL), uintptr(-m.offT),
			uintptr(W+m.offL+m.offR), uintptr(H+m.offT+m.offB), swpNoZOrder|swpNoActivate)
		showWindow(m.mini, swShowNA)
	}
	m.hostGeom = g
}

func (m *miniState) initPos(W, H int, d float64) {
	if m.posInit {
		return
	}
	s := getSettings()
	wa := workArea()
	margin := int(20 * d)
	if s.MiniSet {
		m.x, m.y = s.MiniX, s.MiniY
	} else {
		m.x, m.y = int(wa.R)-W-margin, int(wa.B)-H-margin
	}
	if m.x < int(wa.L)-W/2 || m.x > int(wa.R)-W/2 || m.y < int(wa.T) || m.y > int(wa.B)-H/2 {
		m.x, m.y = int(wa.R)-W-margin, int(wa.B)-H-margin
	}
	m.posInit = true
}

// 지금 화면에 보여 줄 창 (틀에 넣었으면 틀, 아니면 Edge 창 자체)
func (m *miniState) target() uintptr {
	if m.adopted {
		return m.host
	}
	return m.mini
}

// 틀 안에서 Edge 웹 화면이 틀의 왼쪽 위에 딱 맞는지 재서, 어긋났으면 Edge 창 위치를 보정
func (m *miniState) correctChild(W, H int) {
	if m.fixes >= 8 {
		return
	}
	_, cont, ok := measure(m.mini)
	if !ok || cont.R-cont.L < 50 {
		return
	}
	hr := getRect(m.host)
	dx, dy := int(cont.L-hr.L), int(cont.T-hr.T)
	dw, dh := int(cont.R-cont.L)-W, int(cont.B-cont.T)-H
	if abs(dx) <= 0 && abs(dy) <= 0 && abs(dw) <= 1 && abs(dh) <= 1 {
		return
	}
	m.fixes++
	m.offL += dx
	m.offT += dy
	m.offR -= dw + dx
	m.offB -= dh + dy
	pSetWindowPos.Call(m.mini, 0, uintptr(-m.offL), uintptr(-m.offT),
		uintptr(W+m.offL+m.offR), uintptr(H+m.offT+m.offB), swpNoZOrder|swpNoActivate)
	logf("미니 창 위치 보정: 어긋남 %d,%d 크기차 %d,%d → 제목줄/테두리 %d,%d", dx, dy, dw, dh, m.offL, m.offT)
}
