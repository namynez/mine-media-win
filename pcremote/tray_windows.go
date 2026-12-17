//go:build windows

package main

// 리모컨 대기 트레이 아이콘 (Shell_NotifyIcon) + Windows 시작할 때 대기 모드로 실행 (HKCU Run)

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed web/icon.ico
var trayRemoteIco []byte

type sbNotifyIconData struct {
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

type sbWndClassEx struct {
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

type sbMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

var (
	sbU32          = syscall.NewLazyDLL("user32.dll")
	sbShell32      = syscall.NewLazyDLL("shell32.dll")
	sbK32          = syscall.NewLazyDLL("kernel32.dll")
	sbAdv          = syscall.NewLazyDLL("advapi32.dll")
	sbShellNotify  = sbShell32.NewProc("Shell_NotifyIconW")
	sbRegisterCls  = sbU32.NewProc("RegisterClassExW")
	sbCreateWindow = sbU32.NewProc("CreateWindowExW")
	sbDefWndProc   = sbU32.NewProc("DefWindowProcW")
	sbGetMessage   = sbU32.NewProc("GetMessageW")
	sbTranslate    = sbU32.NewProc("TranslateMessage")
	sbDispatch     = sbU32.NewProc("DispatchMessageW")
	sbDestroyWnd   = sbU32.NewProc("DestroyWindow")
	sbPostQuit     = sbU32.NewProc("PostQuitMessage")
	sbPostMessage  = sbU32.NewProc("PostMessageW")
	sbLoadImage    = sbU32.NewProc("LoadImageW")
	sbLoadIcon     = sbU32.NewProc("LoadIconW")
	sbSysMetrics   = sbU32.NewProc("GetSystemMetrics")
	sbCreateMenu   = sbU32.NewProc("CreatePopupMenu")
	sbAppendMenu   = sbU32.NewProc("AppendMenuW")
	sbTrackMenu    = sbU32.NewProc("TrackPopupMenu")
	sbDestroyMenu  = sbU32.NewProc("DestroyMenu")
	sbCursorPos    = sbU32.NewProc("GetCursorPos")
	sbSetFg        = sbU32.NewProc("SetForegroundWindow")
	sbRegWinMsg    = sbU32.NewProc("RegisterWindowMessageW")
	sbGetModule    = sbK32.NewProc("GetModuleHandleW")
	sbRegOpen      = sbAdv.NewProc("RegOpenKeyExW")
	sbRegSet       = sbAdv.NewProc("RegSetValueExW")
	sbRegDel       = sbAdv.NewProc("RegDeleteValueW")
	sbRegClose     = sbAdv.NewProc("RegCloseKey")
)

const (
	sbWmTray   = 0x8001 + 7
	sbWmClose  = 0x0010
	sbWmDestr  = 0x0002
	sbNimAdd   = 0
	sbNimMod   = 1
	sbNimDel   = 2
	sbNifMsg   = 1
	sbNifIcon  = 2
	sbNifTip   = 4
	sbWmTipUpd = 0x8001 + 8
)

var sbTray = struct {
	sync.Mutex
	hwnd    uintptr
	running bool
	icon    uintptr
	tip     string
	tbMsg   uint32
}{}

var (
	sbProcCB   uintptr
	sbProcOnce sync.Once
)

func sbNID(hwnd uintptr) sbNotifyIconData {
	var nid sbNotifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 7
	nid.UCallbackMessage = sbWmTray
	nid.HIcon = sbTray.icon
	copy(nid.SzTip[:127], syscall.StringToUTF16(sbTray.tip))
	return nid
}

func sbWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case sbWmTray:
		switch uint32(lp) & 0xFFFF {
		case 0x0202: // 왼쪽 클릭: 열기 (두 번 클릭해도 한 번만 열리게, 두 번 클릭 신호는 따로 받지 않음)
			go trayOpen()
		case 0x0205: // 오른쪽 클릭: 메뉴
			sbMenu(hwnd)
		}
		return 0
	case sbWmTipUpd:
		nid := sbNID(hwnd)
		nid.UFlags = sbNifTip
		sbShellNotify.Call(sbNimMod, uintptr(unsafe.Pointer(&nid)))
		return 0
	case sbWmClose:
		nid := sbNID(hwnd)
		sbShellNotify.Call(sbNimDel, uintptr(unsafe.Pointer(&nid)))
		sbDestroyWnd.Call(hwnd)
		return 0
	case sbWmDestr:
		sbPostQuit.Call(0)
		return 0
	}
	if sbTray.tbMsg != 0 && uint32(msg) == sbTray.tbMsg { // 탐색기가 다시 시작되면 아이콘 다시 넣기
		nid := sbNID(hwnd)
		nid.UFlags = sbNifMsg | sbNifIcon | sbNifTip
		sbShellNotify.Call(sbNimAdd, uintptr(unsafe.Pointer(&nid)))
	}
	r, _, _ := sbDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

func sbMenu(hwnd uintptr) {
	m, _, _ := sbCreateMenu.Call()
	for _, it := range trayItems() {
		if it.Sep {
			sbAppendMenu.Call(m, 0x800, 0, 0)
			continue
		}
		flags := uintptr(0)
		if it.Checked {
			flags |= 0x8 // MF_CHECKED
		}
		p, _ := syscall.UTF16PtrFromString(it.Label)
		sbAppendMenu.Call(m, flags, uintptr(it.ID), uintptr(unsafe.Pointer(p)))
	}
	var pt struct{ X, Y int32 }
	sbCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	sbSetFg.Call(hwnd)
	id, _, _ := sbTrackMenu.Call(m, 0x100|0x8 /*TPM_RETURNCMD|TPM_RIGHTALIGN*/, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	sbDestroyMenu.Call(m)
	if id != 0 {
		go trayDo(int(id))
	}
}

func localTrayShow(tip string) {
	sbTray.Lock()
	sbTray.tip = tip
	running, h := sbTray.running, sbTray.hwnd
	sbTray.Unlock()
	if running {
		sbPostMessage.Call(h, sbWmTipUpd, 0, 0)
		return
	}
	ready := make(chan bool)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		sbProcOnce.Do(func() { sbProcCB = syscall.NewCallback(sbWndProc) })
		hInst, _, _ := sbGetModule.Call(0)
		cls, _ := syscall.UTF16PtrFromString(remoteAppName + "RemoteTray")
		wc := sbWndClassEx{LpfnWndProc: sbProcCB, HInstance: hInst, LpszClassName: cls}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		sbRegisterCls.Call(uintptr(unsafe.Pointer(&wc)))
		title, _ := syscall.UTF16PtrFromString(remoteAppName + " remote tray")
		hwnd, _, _ := sbCreateWindow.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0x80000000, 0, 0, 0, 0, 0, 0, hInst, 0)
		if hwnd == 0 {
			ready <- false
			return
		}
		// 리모컨 모양 아이콘 (프로그램 폴더에 풀어 두고 작은 아이콘 크기로 불러옴)
		ico := filepath.Join(appDir, "tray.ico")
		os.WriteFile(ico, trayRemoteIco, 0644)
		p, _ := syscall.UTF16PtrFromString(ico)
		cx, _, _ := sbSysMetrics.Call(49) // SM_CXSMICON
		ic, _, _ := sbLoadImage.Call(0, uintptr(unsafe.Pointer(p)), 1 /*IMAGE_ICON*/, cx, cx, 0x10 /*LR_LOADFROMFILE*/)
		if ic == 0 {
			ic, _, _ = sbLoadIcon.Call(0, 32512)
		}
		tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		tc, _, _ := sbRegWinMsg.Call(uintptr(unsafe.Pointer(tb)))
		sbTray.Lock()
		sbTray.hwnd, sbTray.icon, sbTray.running, sbTray.tbMsg = hwnd, ic, true, uint32(tc)
		nid := sbNID(hwnd)
		sbTray.Unlock()
		nid.UFlags = sbNifMsg | sbNifIcon | sbNifTip
		r, _, e := sbShellNotify.Call(sbNimAdd, uintptr(unsafe.Pointer(&nid)))
		for i := 0; r == 0 && i < 8; i++ { // 작업 표시줄이 아직 준비 안 됐으면(PC를 막 켰을 때 등) 잠시 뒤 다시
			time.Sleep(2 * time.Second)
			r, _, e = sbShellNotify.Call(sbNimAdd, uintptr(unsafe.Pointer(&nid)))
		}
		logf("리모컨 대기 트레이 아이콘: %d %v", r, e)
		ready <- true
		var msg sbMsg
		for {
			r, _, _ := sbGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			sbTranslate.Call(uintptr(unsafe.Pointer(&msg)))
			sbDispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
		sbTray.Lock()
		sbTray.hwnd, sbTray.running = 0, false
		sbTray.Unlock()
	}()
	<-ready
}

func localTrayHide() {
	sbTray.Lock()
	h := sbTray.hwnd
	sbTray.Unlock()
	if h != 0 {
		sbPostMessage.Call(h, sbWmClose, 0, 0)
	}
}

// Windows 시작할 때 '--standby'로 실행 (HKCU\...\Run). 실행 파일 위치가 바뀌어도(새 버전) 켤 때마다 맞춰 둠
func setAutoStart(on bool) {
	key, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Run`)
	var h uintptr
	if r, _, _ := sbRegOpen.Call(0x80000001 /*HKCU*/, uintptr(unsafe.Pointer(key)), 0, 0x0002 /*KEY_SET_VALUE*/, uintptr(unsafe.Pointer(&h))); r != 0 {
		return
	}
	defer sbRegClose.Call(h)
	name, _ := syscall.UTF16PtrFromString(remoteAppName + " Remote")
	if !on {
		sbRegDel.Call(h, uintptr(unsafe.Pointer(name)))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	val := syscall.StringToUTF16(`"` + exe + `" --standby`)
	sbRegSet.Call(h, uintptr(unsafe.Pointer(name)), 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
}

// 트레이 풍선 알림 (새 폰 연결 등)
func localTrayNotify(title, text string) {
	sbTray.Lock()
	h, running := sbTray.hwnd, sbTray.running
	var nid sbNotifyIconData
	if running {
		nid = sbNID(h)
	}
	sbTray.Unlock()
	if !running {
		return
	}
	nid.UFlags = 0x10 // NIF_INFO
	copy(nid.SzInfoTitle[:63], syscall.StringToUTF16(title))
	copy(nid.SzInfo[:255], syscall.StringToUTF16(text))
	nid.DwInfoFlags = 0x1 // NIIF_INFO
	sbShellNotify.Call(sbNimMod, uintptr(unsafe.Pointer(&nid)))
}
