//go:build windows

package main

// 알림 영역(트레이) 아이콘: 상주 모드, 캡처 알림, 빠른 변환 결과 알림

import (
	"runtime"
	"strings"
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
	shell32        = syscall.NewLazyDLL("shell32.dll")
	pShellNotify   = shell32.NewProc("Shell_NotifyIconW")
	pRegisterClass = u32.NewProc("RegisterClassExW")
	pCreateWindow  = u32.NewProc("CreateWindowExW")
	pDefWindowProc = u32.NewProc("DefWindowProcW")
	pGetMessage    = u32.NewProc("GetMessageW")
	pTranslateMsg  = u32.NewProc("TranslateMessage")
	pDispatchMsg   = u32.NewProc("DispatchMessageW")
	pDestroyWindow = u32.NewProc("DestroyWindow")
	pPostQuit      = u32.NewProc("PostQuitMessage")
	pLoadImage     = u32.NewProc("LoadImageW")
	pLoadIcon      = u32.NewProc("LoadIconW")
	pCreateMenu    = u32.NewProc("CreatePopupMenu")
	pAppendMenu    = u32.NewProc("AppendMenuW")
	pTrackMenu     = u32.NewProc("TrackPopupMenu")
	pDestroyMenu   = u32.NewProc("DestroyMenu")
	pGetCursorPos  = u32.NewProc("GetCursorPos")
	pRegWinMsg     = u32.NewProc("RegisterWindowMessageW")
	pGetModule     = k32.NewProc("GetModuleHandleW")
)

const (
	wmTray       = 0x8001
	wmClose      = 0x0010
	wmDestroy    = 0x0002
	nimAdd       = 0
	nimModify    = 1
	nimDelete    = 2
	nifMessage   = 1
	nifIcon      = 2
	nifTip       = 4
	nifInfo      = 0x10
	ninBalloonCk = 0x405
)

var tray = struct {
	sync.Mutex
	hwnd      uintptr
	running   bool
	resident  bool // 상주 모드 (아니면 알림 한 번 보여 주고 사라짐)
	action    func()
	icon      uintptr
	taskbarCr uint32
	tempUntil time.Time
}{}

var (
	wndProcCB   uintptr
	wndProcOnce sync.Once
)

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case wmTray:
		switch uint32(lp) & 0xFFFF {
		case 0x0202, 0x0203: // 왼쪽 클릭·두 번 클릭
			go showMain("#/")
		case 0x0205: // 오른쪽 클릭
			trayMenu(hwnd)
		case ninBalloonCk:
			tray.Lock()
			a := tray.action
			tray.action = nil
			tray.Unlock()
			if a != nil {
				go a()
			}
		}
		return 0
	case wmClose:
		nid := trayNID(hwnd)
		pShellNotify.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuit.Call(0)
		return 0
	}
	if tray.taskbarCr != 0 && uint32(msg) == tray.taskbarCr { // 탐색기가 다시 시작되면 아이콘 다시 넣기
		nid := trayNID(hwnd)
		nid.UFlags = nifMessage | nifIcon | nifTip
		pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

func trayNID(hwnd uintptr) notifyIconData {
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UCallbackMessage = wmTray
	nid.HIcon = tray.icon
	copy(nid.SzTip[:], syscall.StringToUTF16(appName+" — 사진 보기"))
	return nid
}

func trayActive() bool {
	tray.Lock()
	defer tray.Unlock()
	return (tray.running || trayLinked()) && tray.resident || time.Now().Before(tray.tempUntil)
}

// 상주 모드로 트레이 아이콘 띄우기 (공용 트레이가 있으면 그쪽 메뉴에 들어감)
func startTray() {
	tray.Lock()
	tray.resident = true
	tray.Unlock()
	trayUse(appName + " — 사진 보기")
	go clipWatch()
}

func stopTray() {
	tray.Lock()
	tray.resident = false
	tray.Unlock()
	trayRelease()
}

// 이 프로그램 자신의 아이콘 (공용 트레이가 없을 때)
func localTrayShow(tip string) {
	tray.Lock()
	running := tray.running
	tray.Unlock()
	if !running {
		runTray()
	}
}

func localTrayHide() {
	tray.Lock()
	h := tray.hwnd
	tray.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}

func runTray() {
	ready := make(chan bool)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		wndProcOnce.Do(func() { wndProcCB = syscall.NewCallback(wndProc) })
		hInst, _, _ := pGetModule.Call(0)
		cls, _ := syscall.UTF16PtrFromString("MineImageViewerTray")
		wc := wndClassEx{LpfnWndProc: wndProcCB, HInstance: hInst, LpszClassName: cls}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
		title, _ := syscall.UTF16PtrFromString(appName + " tray")
		hwnd, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0x80000000 /*WS_POPUP*/, 0, 0, 0, 0, 0, 0, hInst, 0)
		if hwnd == 0 {
			ready <- false
			return
		}
		ic, _, _ := pLoadImage.Call(hInst, 1, 1 /*IMAGE_ICON*/, 0, 0, 0x8000|0x40 /*LR_SHARED|LR_DEFAULTSIZE*/)
		if ic == 0 {
			ic, _, _ = pLoadIcon.Call(0, 32512)
		}
		tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		tc, _, _ := pRegWinMsg.Call(uintptr(unsafe.Pointer(tb)))
		tray.Lock()
		tray.hwnd, tray.icon, tray.running, tray.taskbarCr = hwnd, ic, true, uint32(tc)
		tray.Unlock()
		nid := trayNID(hwnd)
		nid.UFlags = nifMessage | nifIcon | nifTip
		r, _, e := pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
		logf("트레이 아이콘 추가: %d %v (크기 %d)", r, e, nid.CbSize)
		ready <- true
		var m winMsg
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			pTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
		}
		tray.Lock()
		tray.hwnd, tray.running = 0, false
		tray.Unlock()
	}()
	<-ready
}

func trayMenu(hwnd uintptr) {
	m, _, _ := pCreateMenu.Call()
	for _, it := range trayItems() {
		if it.Sep {
			pAppendMenu.Call(m, 0x800, 0, 0)
			continue
		}
		flags := uintptr(0)
		if it.Checked {
			flags |= 0x8 // MF_CHECKED
		}
		p, _ := syscall.UTF16PtrFromString(it.Label)
		pAppendMenu.Call(m, flags, uintptr(it.ID), uintptr(unsafe.Pointer(p)))
	}
	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForeground.Call(hwnd)
	id, _, _ := pTrackMenu.Call(m, 0x100|0x8 /*TPM_RETURNCMD|TPM_RIGHTALIGN*/, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	if id != 0 {
		go trayDo(int(id))
	}
}

// 트레이 메뉴 (공용 트레이 하위 메뉴, 또는 이 프로그램 아이콘의 메뉴)
func trayItems() []trayItem {
	return []trayItem{
		{ID: 1, Label: "열기"},
		{ID: 2, Label: "클립보드 그림 열기"},
		{ID: 3, Label: "슬라이드쇼"},
		traySep(),
		{ID: 4, Label: "캡처 알림", Checked: settingBool("captureNotify"), Toggle: true},
		{ID: 5, Label: "시작할 때 실행", Checked: settingBool("runAtLogin"), Toggle: true},
		{ID: 6, Label: "설정"},
		traySep(),
		{ID: 9, Label: "끝내기"},
	}
}

func trayDo(id int) {
	switch id {
	case 1:
		showMain("#/")
	case 2:
		showMain("#/clip")
	case 3:
		showMain("#/?ss=1")
	case 4:
		setSetting("captureNotify", !settingBool("captureNotify"))
		go clipWatch()
	case 5:
		v := !settingBool("runAtLogin")
		setSetting("runAtLogin", v)
		setRunAtLogin(v)
	case 6:
		showMain("#/settings")
	case 9:
		shutdown()
	case trayBalloonID: // 공용 트레이의 알림 풍선을 누름
		tray.Lock()
		a := tray.action
		tray.action = nil
		tray.Unlock()
		if a != nil {
			a()
		} else {
			showMain("#/")
		}
	}
}

// 풍선 알림 (트레이 아이콘이 없으면 잠깐 띄웠다가 치움). 누르면 action 실행
func notifyAction(title, msg string, action func()) {
	// 공용 트레이가 있으면 그 아이콘으로 알림 (누르면 trayDo(900)로 돌아옴)
	tray.Lock()
	tray.action = action
	if !tray.resident {
		tray.tempUntil = time.Now().Add(15 * time.Second)
	}
	tray.Unlock()
	if trayHostNotify(trunc(title, 60), trunc(msg, 250)) {
		logf("알림 %q (공용 트레이)", title)
		return
	}
	tray.Lock()
	running := tray.running
	tray.Unlock()
	if !running {
		runTray()
	}
	tray.Lock()
	tray.action = action
	if !tray.resident {
		tray.tempUntil = time.Now().Add(12 * time.Second)
	}
	h := tray.hwnd
	tray.Unlock()
	if h == 0 {
		return
	}
	nid := trayNID(h)
	nid.UFlags = nifInfo
	copy(nid.SzInfoTitle[:63], syscall.StringToUTF16(trunc(title, 60)))
	copy(nid.SzInfo[:255], syscall.StringToUTF16(trunc(msg, 250)))
	nid.DwInfoFlags = 0x4 | 0x20 // NIIF_USER | NIIF_LARGE_ICON
	r, _, e := pShellNotify.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	logf("알림 %q: %d %v", title, r, e)
	if !trayResident() {
		go func() {
			time.Sleep(12 * time.Second)
			if !trayResident() {
				stopTray()
			}
		}()
	}
}

func notify(title, msg string) { notifyAction(title, msg, nil) }

func trayResident() bool {
	tray.Lock()
	defer tray.Unlock()
	return tray.resident
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ---- 캡처 알림: 클립보드에 새 그림이 생기면 알려 줌 ----

var clipWatching sync.Mutex

func clipWatch() {
	if !clipWatching.TryLock() {
		return
	}
	defer clipWatching.Unlock()
	last := clipSeq()
	lastShown := time.Time{}
	for trayResident() && settingBool("captureNotify") {
		time.Sleep(700 * time.Millisecond)
		s := clipSeq()
		if s == last {
			continue
		}
		last = s
		time.Sleep(150 * time.Millisecond)
		if !clipHasImage() || time.Since(lastShown) < 3*time.Second {
			continue
		}
		// 이 프로그램 안에서 복사한 것은 알리지 않음
		fg, _, _ := pGetForeground.Call()
		txt := make([]uint16, 256)
		pGetText.Call(fg, uintptr(unsafe.Pointer(&txt[0])), 256)
		if strings.Contains(syscall.UTF16ToString(txt), appName) {
			continue
		}
		lastShown = time.Now()
		notifyAction("캡처한 그림", "눌러서 MineImageViewer로 열기 — 자르기·그리기·저장", func() { showMain("#/clip") })
	}
}
