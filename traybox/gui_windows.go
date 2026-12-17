//go:build windows

package main

// 트레이 아이콘 (Shell_NotifyIcon) · 메뉴(하위 메뉴) · 풍선 알림 · Windows 시작할 때 실행(HKCU Run)

import (
	_ "embed"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed tray.ico
var trayIco []byte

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
	pCreateMenu  = u32.NewProc("CreatePopupMenu")
	pAppendMenu  = u32.NewProc("AppendMenuW")
	pTrackMenu   = u32.NewProc("TrackPopupMenu")
	pDestroyMenu = u32.NewProc("DestroyMenu")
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
	pSetMenuInfo = u32.NewProc("SetMenuItemInfoW")
	pMenuCount   = u32.NewProc("GetMenuItemCount")
	pModifyMenu  = u32.NewProc("ModifyMenuW")
	pFindWinEx   = u32.NewProc("FindWindowExW")
	pInvalidate  = u32.NewProc("InvalidateRect")
)

// 메뉴가 열려 있는 동안 상태 글자(예: 오프라인 저장 진행률)를 1초마다 새로
var live struct {
	sync.Mutex
	subs    map[int]uintptr    // 프로그램 번호 → 그 프로그램 하위 메뉴
	labels  map[uintptr]string // 메뉴 번호 → 지금 보이는 글자
	flags   map[uintptr]uintptr
	pending map[uintptr][2]uintptr // 바꿀 것: 메뉴 번호 → (하위 메뉴, 플래그)
	text    map[uintptr]string
}

type menuItemInfo struct {
	CbSize        uint32
	FMask         uint32
	FType         uint32
	FState        uint32
	WID           uint32
	HSubMenu      uintptr
	HbmpChecked   uintptr
	HbmpUnchecked uintptr
	DwItemData    uintptr
	DwTypeData    *uint16
	Cch           uint32
	HbmpItem      uintptr
}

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

var bmpCache = map[string]uintptr{}

// 32비트 알파 비트맵 (메뉴 아이콘용, 미리 곱한 알파)
func hbmFrom(im *image.NRGBA) uintptr {
	n := im.Bounds().Dx()
	bi := bitmapInfoHeader{Size: 40, Width: int32(n), Height: -int32(n), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	h, _, _ := pCreateDIB.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if h == 0 || bits == nil {
		return 0
	}
	dst := unsafe.Slice((*byte)(bits), n*n*4)
	for i := 0; i < n*n; i++ {
		r, g, b, a := uint32(im.Pix[i*4]), uint32(im.Pix[i*4+1]), uint32(im.Pix[i*4+2]), uint32(im.Pix[i*4+3])
		dst[i*4] = byte(b * a / 255)
		dst[i*4+1] = byte(g * a / 255)
		dst[i*4+2] = byte(r * a / 255)
		dst[i*4+3] = byte(a)
	}
	return h
}

func appBitmap(key string, on bool) uintptr {
	n, _, _ := pSysMetrics.Call(49) // SM_CXSMICON (화면 배율에 맞는 작은 아이콘 크기)
	if n < 16 {
		n = 16
	}
	k := fmt.Sprintf("%s-%v-%d", key, on, n)
	if h, ok := bmpCache[k]; ok {
		return h
	}
	var h uintptr
	if im := menuIcon(key, on, int(n)); im != nil {
		h = hbmFrom(im)
	}
	bmpCache[k] = h
	return h
}

// 방금 넣은(맨 아래) 메뉴 항목에 그림 붙이기
func setLastBitmap(m, hbm uintptr) {
	if hbm == 0 {
		return
	}
	cnt, _, _ := pMenuCount.Call(m)
	mii := menuItemInfo{FMask: 0x80 /*MIIM_BITMAP*/, HbmpItem: hbm}
	mii.CbSize = uint32(unsafe.Sizeof(mii))
	pSetMenuInfo.Call(m, cnt-1, 1, uintptr(unsafe.Pointer(&mii)))
}

const (
	wmTray      = 0x8001 + 11
	wmTipUpd    = 0x8001 + 12
	wmNotify    = 0x8001 + 13
	wmMenuUpd   = 0x8001 + 14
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
	mfString    = 0x0
	mfGrayed    = 0x1
	mfChecked   = 0x8
	mfPopup     = 0x10
	mfSep       = 0x800
)

var tray = struct {
	sync.Mutex
	hwnd   uintptr
	icon   uintptr
	tip    string
	tbMsg  uint32
	nTitle string
	nText  string
	inMenu bool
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
	if aiWndMsg(uint32(msg)) {
		return 0
	}
	switch uint32(msg) {
	case wmTray:
		switch uint32(lp) & 0xFFFF {
		case 0x0202, 0x0205: // 왼쪽·오른쪽 클릭: 앱 목록 메뉴
			showMenu(hwnd)
		case ninBalloonK:
			balloonClicked()
		}
		return 0
	case wmMenuUpd: // 열린 메뉴의 글자를 바꾸고 다시 그림
		live.Lock()
		for cmd, v := range live.pending {
			p, _ := syscall.UTF16PtrFromString(live.text[cmd])
			pModifyMenu.Call(v[0], cmd, v[1] /*MF_BYCOMMAND=0*/, cmd, uintptr(unsafe.Pointer(p)))
			live.labels[cmd] = live.text[cmd]
		}
		live.pending = map[uintptr][2]uintptr{}
		live.Unlock()
		cls, _ := syscall.UTF16PtrFromString("#32768") // 떠 있는 메뉴 창들
		for h := uintptr(0); ; {
			h, _, _ = pFindWinEx.Call(0, h, uintptr(unsafe.Pointer(cls)), 0)
			if h == 0 {
				break
			}
			pInvalidate.Call(h, 0, 1)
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

func appendItem(m uintptr, flags uintptr, id uintptr, s string) {
	p, _ := syscall.UTF16PtrFromString(s)
	pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(p)))
}

// 앱 목록 메뉴: 켜진 프로그램은 하위 메뉴, 꺼진 프로그램은 누르면 실행
func showMenu(hwnd uintptr) {
	tray.Lock()
	if tray.inMenu {
		tray.Unlock()
		return
	}
	tray.inMenu = true
	tray.Unlock()
	defer func() { tray.Lock(); tray.inMenu = false; tray.Unlock() }()

	states := collect()
	live.Lock()
	live.subs, live.labels, live.flags, live.pending, live.text = map[int]uintptr{}, map[uintptr]string{}, map[uintptr]uintptr{}, map[uintptr][2]uintptr{}, map[uintptr]string{}
	live.Unlock()
	m, _, _ := pCreateMenu.Call()
	subs := []uintptr{}
	has, running := false, 0
	for i, s := range states {
		if !s.Installed {
			continue
		}
		has = true
		base := uintptr(1000 * (i + 1))
		if !s.Running { // 꺼짐: 흐린 아이콘, 누르면 실행
			appendItem(m, mfString, base+idLaunch, s.Name+"\t실행")
			setLastBitmap(m, appBitmap(s.Key, false))
			continue
		}
		running++
		sub, _, _ := pCreateMenu.Call()
		subs = append(subs, sub)
		live.Lock()
		live.subs[i] = sub
		live.Unlock()
		if s.Menu != nil {
			for _, it := range s.Menu.Items {
				if it.Sep {
					pAppendMenu.Call(sub, mfSep, 0, 0)
					continue
				}
				if it.ID <= 0 || it.ID >= idLaunch {
					continue
				}
				f := uintptr(mfString)
				if it.Checked {
					f |= mfChecked
				}
				if it.Disabled {
					f |= mfGrayed
				}
				appendItem(sub, f, base+uintptr(it.ID), it.Label)
				live.Lock()
				live.labels[base+uintptr(it.ID)], live.flags[base+uintptr(it.ID)] = it.Label, f
				live.Unlock()
			}
		}
		appendItem(m, mfPopup, sub, s.Name) // 켜짐: 원래 색 아이콘 + 초록 점
		setLastBitmap(m, appBitmap(s.Key, true))
	}
	if !has {
		appendItem(m, mfGrayed, 0, "설치된 프로그램 없음")
	}
	pAppendMenu.Call(m, mfSep, 0, 0)
	if p := aiCur(); p.Phase != "none" && p.Phase != "" { // AI 받기 진행
		appendItem(m, mfString, idAIProg, "AI 준비 상태: "+p.Short)
	}
	if avail, up, on, wins := aiMenuState(); avail { // 다른 창 실시간 번역 (MineMedia AI)
		sub, _, _ := pCreateMenu.Call()
		if !up {
			appendItem(sub, mfString, idAIStart, "AI 도우미 켜기 (잠시 뒤 다시 열면 창 목록)")
		} else {
			if on {
				appendItem(sub, mfString, idAIOff, "번역 끄기")
				pAppendMenu.Call(sub, mfSep, 0, 0)
			}
			if len(wins) == 0 {
				appendItem(sub, mfGrayed, 0, "번역할 창이 없음")
			}
			for i, w := range wins {
				t := []rune(w.Title)
				if len(t) > 50 {
					t = append(t[:50], '…')
				}
				appendItem(sub, mfString, uintptr(idAIWin0+i), string(t)+"\t"+w.Process)
			}
		}
		appendItem(m, mfPopup, sub, "다른 창 실시간 번역 (한국어 자막)")
		pAppendMenu.Call(m, mfSep, 0, 0)
	}
	f := uintptr(mfString)
	if stayOn() {
		f |= mfChecked
	}
	appendItem(m, f, idStay, "항상 트레이에 두기")
	if running > 0 {
		appendItem(m, mfString, idQuitAll, "모두 끝내기")
	} else {
		appendItem(m, mfString, idQuitMe, "트레이 닫기")
	}

	var pt struct{ X, Y int32 }
	pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetFg.Call(hwnd)
	stop := make(chan struct{})
	go menuLive(hwnd, stop)
	id, _, _ := pTrackMenu.Call(m, 0x100|0x8 /*TPM_RETURNCMD|TPM_RIGHTALIGN*/, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	close(stop)
	live.Lock()
	live.subs = map[int]uintptr{}
	live.Unlock()
	pPostMessage.Call(hwnd, 0, 0, 0) // 메뉴가 바로 닫히게 (MS 권장)
	pDestroyMenu.Call(m)             // 하위 메뉴도 같이 없어짐
	_ = subs
	if id != 0 {
		go menuPick(int(id))
	}
}

func guiRun() {
	runtime.LockOSThread()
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
	tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tc, _, _ := pRegWinMsg.Call(uintptr(unsafe.Pointer(tb)))
	tray.Lock()
	tray.hwnd, tray.icon, tray.tbMsg = hwnd, ic, uint32(tc)
	n := nid(hwnd)
	tray.Unlock()
	n.UFlags = nifMessage | nifIcon | nifTip
	r, _, e := pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	for i := 0; r == 0 && i < 10; i++ { // 작업 표시줄이 아직 준비 안 됐으면 (PC를 막 켰을 때)
		time.Sleep(2 * time.Second)
		r, _, e = pShellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	}
	logf("트레이 아이콘: %d %v", r, e)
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

// 메뉴가 열려 있는 동안 1초마다 각 프로그램에 다시 물어 바뀐 글자만 고침
func menuLive(hwnd uintptr, stop chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		states := collect()
		changed := false
		live.Lock()
		for i, s := range states {
			sub, ok := live.subs[i]
			if !ok || !s.Running || s.Menu == nil {
				continue
			}
			base := uintptr(1000 * (i + 1))
			for _, it := range s.Menu.Items {
				if it.Sep || it.ID <= 0 || it.ID >= idLaunch {
					continue
				}
				cmd := base + uintptr(it.ID)
				old, had := live.labels[cmd]
				if !had || old == it.Label { // 새로 생긴 항목은 다음에 메뉴를 열 때
					continue
				}
				f := uintptr(mfString)
				if it.Checked {
					f |= mfChecked
				}
				if it.Disabled {
					f |= mfGrayed
				}
				live.pending[cmd] = [2]uintptr{sub, f}
				live.text[cmd] = it.Label
				changed = true
			}
		}
		live.Unlock()
		if changed {
			pPostMessage.Call(hwnd, wmMenuUpd, 0, 0)
		}
	}
}
