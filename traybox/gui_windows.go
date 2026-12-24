//go:build windows

package main

// 트레이 아이콘 (Shell_NotifyIcon) · 메뉴(하위 메뉴) · 풍선 알림 · Windows 시작할 때 실행(HKCU Run)

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

var (
	u32          = syscall.NewLazyDLL("user32.dll")
	shell32      = syscall.NewLazyDLL("shell32.dll")
	k32          = syscall.NewLazyDLL("kernel32.dll")
	adv          = syscall.NewLazyDLL("advapi32.dll")
	pShellNotify = shell32.NewProc("Shell_NotifyIconW")
	pRegisterCls = u32.NewProc("RegisterClassExW")
	pCreateWnd   = u32.NewProc("CreateWindowExW")
	pDefWndProc  = u32.NewProc("DefWindowProcW")
	pGetMessage  = u32.NewProc("GetMessageW")
	pTranslate   = u32.NewProc("TranslateMessage")
	pDispatch    = u32.NewProc("DispatchMessageW")
	pDestroyWnd  = u32.NewProc("DestroyWindow")
	pPostQuit    = u32.NewProc("PostQuitMessage")
	pPostMessage = u32.NewProc("PostMessageW")
	pLoadImage   = u32.NewProc("LoadImageW")
	pLoadIcon    = u32.NewProc("LoadIconW")
	pSysMetrics  = u32.NewProc("GetSystemMetrics")
	pCursorPos   = u32.NewProc("GetCursorPos")
	pSetFg       = u32.NewProc("SetForegroundWindow")
	pRegWinMsg   = u32.NewProc("RegisterWindowMessageW")
	pGetModule   = k32.NewProc("GetModuleHandleW")
	pRegOpen     = adv.NewProc("RegOpenKeyExW")
	pRegSet      = adv.NewProc("RegSetValueExW")
	pRegDel      = adv.NewProc("RegDeleteValueW")
	pRegClose    = adv.NewProc("RegCloseKey")
	gdi          = syscall.NewLazyDLL("gdi32.dll")
	pCreateDIB   = gdi.NewProc("CreateDIBSection")
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

const (
	wmTray      = 0x8001 + 11
	wmTipUpd    = 0x8001 + 12
	wmNotify    = 0x8001 + 13
	wmClose     = 0x0010
	wmDestroy   = 0x0002
	nimAdd      = 0
	nimModify   = 1
	nimDelete   = 2
	nifMessage  = 1
	nifIcon     = 2
	nifTip      = 4
	nifInfo     = 0x10
	ninBalloonK = 0x405 // NIN_BALLOONUSERCLICK
)

var tray = struct {
	sync.Mutex
	hwnd    uintptr
	icon    uintptr
	tip     string
	tbMsg   uint32
	nTitle  string
	nText   string
	iconBig uintptr
}{tip: "MineMedia"}

var wndProcCB uintptr

func nid(hwnd uintptr) notifyIconData {
	var n notifyIconData
	n.CbSize = uint32(unsafe.Sizeof(n))
	n.HWnd = hwnd
	n.UID = 1
	n.UCallbackMessage = wmTray
	n.HIcon = tray.icon
	copy(n.SzTip[:127], syscall.StringToUTF16(trunc(tray.tip, 120)))
	return n
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	if recWndMsg(uint32(msg)) {
		return 0
	}
	if aiWndMsg(uint32(msg)) {
		return 0
	}
	if voiceWndMsg(hwnd, uint32(msg), wp) {
		return 0
	}
	switch uint32(msg) {
	case wmTray:
		switch uint32(lp) & 0xFFFF {
		case 0x0202, 0x0205: // 왼쪽·오른쪽 클릭: 트레이 창 (다시 누르면 닫힘)
			flyShow()
		case ninBalloonK:
			balloonClicked()
		}
		return 0
	case wmTipUpd:
		tray.Lock()
		n := nid(hwnd)
		tray.Unlock()
		n.UFlags = nifTip
		pShellNotify.Call(nimModify, uintptr(unsafe.Pointer(&n)))
		return 0
	case wmNotify:
		tray.Lock()
		n := nid(hwnd)
		t, x := tray.nTitle, tray.nText
		tray.Unlock()
		n.UFlags = nifInfo
		copy(n.SzInfoTitle[:63], syscall.StringToUTF16(trunc(t, 60)))
		copy(n.SzInfo[:255], syscall.StringToUTF16(trunc(x, 250)))
		n.DwInfoFlags = 0x4 | 0x20 // NIIF_USER | NIIF_LARGE_ICON (트레이 아이콘 그림으로)
		pShellNotify.Call(nimModify, uintptr(unsafe.Pointer(&n)))
		return 0
	case wmClose:
		tray.Lock()
		n := nid(hwnd)
		tray.Unlock()
		pShellNotify.Call(nimDelete, uintptr(unsafe.Pointer(&n)))
		pDestroyWnd.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuit.Call(0)
		return 0
	}
	if tray.tbMsg != 0 && uint32(msg) == tray.tbMsg { // 탐색기가 다시 시작되면 아이콘 다시 넣기
		tray.Lock()
		n := nid(hwnd)
		tray.Unlock()
		n.UFlags = nifMessage | nifIcon | nifTip
		pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

func guiRun() {
	runtime.LockOSThread()
	setDpiAware() // 화면 배율에 맞게 또렷하게 (창을 만들기 전에)
	wndProcCB = syscall.NewCallback(wndProc)
	hInst, _, _ := pGetModule.Call(0)
	cls, _ := syscall.UTF16PtrFromString("MineMediaTrayWnd")
	wc := wndClassEx{LpfnWndProc: wndProcCB, HInstance: hInst, LpszClassName: cls}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	pRegisterCls.Call(uintptr(unsafe.Pointer(&wc)))
	title, _ := syscall.UTF16PtrFromString("MineMedia tray")
	hwnd, _, _ := pCreateWnd.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0x80000000, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		logf("트레이 창을 만들지 못함")
		os.Exit(1)
	}
	ico := filepath.Join(dataDir, "tray.ico")
	os.WriteFile(ico, trayIco, 0644)
	p, _ := syscall.UTF16PtrFromString(ico)
	cx, _, _ := pSysMetrics.Call(49) // SM_CXSMICON
	ic, _, _ := pLoadImage.Call(0, uintptr(unsafe.Pointer(p)), 1, cx, cx, 0x10 /*LR_LOADFROMFILE*/)
	if ic == 0 {
		ic, _, _ = pLoadIcon.Call(0, 32512)
	}
	bx, _, _ := pSysMetrics.Call(11) // SM_CXICON (작업 표시줄용 큰 아이콘)
	icb, _, _ := pLoadImage.Call(0, uintptr(unsafe.Pointer(p)), 1, bx, bx, 0x10)
	if icb == 0 {
		icb = ic
	}
	tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tc, _, _ := pRegWinMsg.Call(uintptr(unsafe.Pointer(tb)))
	tray.Lock()
	tray.hwnd, tray.icon, tray.iconBig, tray.tbMsg = hwnd, ic, icb, uint32(tc)
	n := nid(hwnd)
	tray.Unlock()
	n.UFlags = nifMessage | nifIcon | nifTip
	r, _, e := pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	for i := 0; r == 0 && i < 10; i++ { // 작업 표시줄이 아직 준비 안 됐으면 (PC를 막 켰을 때)
		time.Sleep(2 * time.Second)
		r, _, e = pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	}
	logf("트레이 아이콘: %d %v", r, e)
	voiceHotkeyApply(hwnd)
	var msg winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func hwndNow() uintptr {
	tray.Lock()
	defer tray.Unlock()
	return tray.hwnd
}

func guiTip(s string) {
	tray.Lock()
	tray.tip = s
	h := tray.hwnd
	tray.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmTipUpd, 0, 0)
	}
}

func guiNotify(title, text string) {
	tray.Lock()
	tray.nTitle, tray.nText = title, text
	h := tray.hwnd
	tray.Unlock()
	for i := 0; h == 0 && i < 20; i++ { // 막 켜지는 중이면 아이콘이 생길 때까지 잠깐 기다림
		time.Sleep(200 * time.Millisecond)
		h = hwndNow()
	}
	if h != 0 {
		pPostMessage.Call(h, wmNotify, 0, 0)
	}
}

func guiQuit() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}

// Windows 시작할 때 '--startup'으로 켜기 (HKCU\...\Run "MineMediaTray")
func setRunAtLogin(on bool) {
	key, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Run`)
	var h uintptr
	if r, _, _ := pRegOpen.Call(0x80000001, uintptr(unsafe.Pointer(key)), 0, 0x0002, uintptr(unsafe.Pointer(&h))); r != 0 {
		return
	}
	defer pRegClose.Call(h)
	name, _ := syscall.UTF16PtrFromString(appName)
	if !on {
		pRegDel.Call(h, uintptr(unsafe.Pointer(name)))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	val := syscall.StringToUTF16(`"` + exe + `" --startup`)
	pRegSet.Call(h, uintptr(unsafe.Pointer(name)), 0, 1, uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
}

var pMsgBox = u32.NewProc("MessageBoxW")

// 예/아니요 묻기 (아니요가 기본)
func askYesNo(title, text string) bool {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := pMsgBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x4|0x30|0x100|0x10000|0x40000) // YESNO|ICONWARNING|DEFBUTTON2|SETFOREGROUND|TOPMOST
	return r == 6
}
