//go:build windows

package main

// 트레이 창(flyout)·AI 준비 창의 Windows 부분
//   - 층 창(WS_EX_LAYERED + UpdateLayeredWindow): 둥근 모서리·그림자·나타날 때 미끄러지며 밝아짐
//   - 글자: GDI ClearType (Segoe UI, 한글은 맑은 고딕으로 이어짐)
//   - 화면 배율(DPI)·밝은/어두운 테마·강조색은 Windows 설정을 따름
//   - 트레이 창은 아이콘 바로 위(작업 표시줄 쪽)에 뜨고, 다른 곳을 누르면 닫힘

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	pUpdLayered    = u32.NewProc("UpdateLayeredWindow")
	pCreateCDC     = gdi.NewProc("CreateCompatibleDC")
	pSelectObj     = gdi.NewProc("SelectObject")
	pDeleteObj     = gdi.NewProc("DeleteObject")
	pSetTextColor  = gdi.NewProc("SetTextColor")
	pSetBkMode     = gdi.NewProc("SetBkMode")
	pTextExtent    = gdi.NewProc("GetTextExtentPoint32W")
	pGdiFlush      = gdi.NewProc("GdiFlush")
	pSaveDC        = gdi.NewProc("SaveDC")
	pRestoreDC     = gdi.NewProc("RestoreDC")
	pIntersectClip = gdi.NewProc("IntersectClipRect")
	pCreateFont    = gdi.NewProc("CreateFontW")
	pDrawText      = u32.NewProc("DrawTextW")
	pShowWnd       = u32.NewProc("ShowWindow")
	pSetTimer      = u32.NewProc("SetTimer")
	pKillTimer     = u32.NewProc("KillTimer")
	pSetCapture    = u32.NewProc("SetCapture")
	pRelCapture    = u32.NewProc("ReleaseCapture")
	pTrackMouse    = u32.NewProc("TrackMouseEvent")
	pGetWinRect    = u32.NewProc("GetWindowRect")
	pMonFromPoint  = u32.NewProc("MonitorFromPoint")
	pGetMonInfo    = u32.NewProc("GetMonitorInfoW")
	pLoadCursor    = u32.NewProc("LoadCursorW")
	pIsIconic      = u32.NewProc("IsIconic")
	pSetDpiCtx     = u32.NewProc("SetProcessDpiAwarenessContext")
	pSetDPIAware   = u32.NewProc("SetProcessDPIAware")
	pNotifyRect    = shell32.NewProc("Shell_NotifyIconGetRect")
	shcore         = syscall.NewLazyDLL("shcore.dll")
	pDpiForMon     = shcore.NewProc("GetDpiForMonitor")
	pRegGetValue   = adv.NewProc("RegGetValueW")
)

type rect32 struct{ L, T, R, B int32 }

func setDpiAware() {
	if pSetDpiCtx.Find() == nil {
		if r, _, _ := pSetDpiCtx.Call(^uintptr(3)); r != 0 { // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
			return
		}
	}
	if pSetDPIAware.Find() == nil {
		pSetDPIAware.Call()
	}
}

// ---------- 글자 (GDI) ----------

type gdiText struct {
	hdc   uintptr
	fonts map[int]uintptr
}

var uiFace = "Segoe UI"

func (g *gdiText) font(size float64, weight int) uintptr {
	px := int(math.Round(size))
	k := px*1000 + weight
	if f, ok := g.fonts[k]; ok {
		return f
	}
	face, _ := syscall.UTF16PtrFromString(uiFace)
	f, _, _ := pCreateFont.Call(uintptr(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE_QUALITY*/, 0, uintptr(unsafe.Pointer(face)))
	g.fonts[k] = f
	return f
}

func (g *gdiText) measure(s string, size float64, weight int) float64 {
	if s == "" {
		return 0
	}
	u, _ := syscall.UTF16FromString(s)
	old, _, _ := pSelectObj.Call(g.hdc, g.font(size, weight))
	var sz struct{ CX, CY int32 }
	pTextExtent.Call(g.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	pSelectObj.Call(g.hdc, old)
	return float64(sz.CX)
}

func (g *gdiText) run(c *canvas, s string, size float64, weight int, k col, rc *rect32, flags uintptr) {
	u, _ := syscall.UTF16FromString(s)
	pSaveDC.Call(g.hdc)
	if c != nil {
		cl := c.clip
		pIntersectClip.Call(g.hdc, uintptr(int(math.Floor(cl.X))), uintptr(int(math.Floor(cl.Y))), uintptr(int(math.Ceil(cl.X+cl.W))), uintptr(int(math.Ceil(cl.Y+cl.H))))
	}
	pSelectObj.Call(g.hdc, g.font(size, weight))
	pSetTextColor.Call(g.hdc, uintptr(k.R)|uintptr(k.G)<<8|uintptr(k.B)<<16)
	pSetBkMode.Call(g.hdc, 1) // TRANSPARENT
	pDrawText.Call(g.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(rc)), flags)
	pRestoreDC.Call(g.hdc, ^uintptr(0))
	pGdiFlush.Call()
}

func rcOf(r rectf) rect32 {
	return rect32{int32(math.Round(r.X)), int32(math.Round(r.Y)), int32(math.Round(r.X + r.W)), int32(math.Round(r.Y + r.H))}
}

func (g *gdiText) text(c *canvas, s string, size float64, weight int, k col, r rectf, align int) {
	if s == "" || c == nil {
		return
	}
	rc := rcOf(r)
	g.run(c, s, size, weight, k, &rc, 0x20|0x4|0x8000|0x800|uintptr(align)) // SINGLELINE|VCENTER|END_ELLIPSIS|NOPREFIX
}

func (g *gdiText) wrap(c *canvas, s string, size float64, weight int, k col, r rectf) float64 {
	if s == "" {
		return 0
	}
	const fl = 0x10 | 0x2000 | 0x800 // WORDBREAK|EDITCONTROL|NOPREFIX
	rc := rcOf(rectf{r.X, r.Y, r.W, 0})
	g.run(nil, s, size, weight, k, &rc, fl|0x400) // CALCRECT
	h := float64(rc.B - rc.T)
	if c != nil {
		rc = rcOf(rectf{r.X, r.Y, r.W, h})
		g.run(c, s, size, weight, k, &rc, fl)
	}
	return h
}

// ---------- 층 창 ----------

type lwin struct {
	hwnd, mdc, bmp, old uintptr
	bits                unsafe.Pointer
	w, h, x, y          int
	alpha               byte
	te                  *gdiText
}

func newLwin() *lwin {
	mdc, _, _ := pCreateCDC.Call(0)
	return &lwin{mdc: mdc, alpha: 255, te: &gdiText{hdc: mdc, fonts: map[int]uintptr{}}}
}

func (l *lwin) canvas(w, h int) *canvas {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w != l.w || h != l.h || l.bmp == 0 {
		if l.bmp != 0 {
			pSelectObj.Call(l.mdc, l.old)
			pDeleteObj.Call(l.bmp)
		}
		bi := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
		l.bmp, _, _ = pCreateDIB.Call(l.mdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&l.bits)), 0, 0)
		l.old, _, _ = pSelectObj.Call(l.mdc, l.bmp)
		l.w, l.h = w, h
	}
	c := &canvas{W: w, H: h, Pix: unsafe.Slice((*byte)(l.bits), w*h*4), te: l.te}
	c.noClip()
	return c
}

func (l *lwin) blend() uint32 { return uint32(l.alpha)<<16 | 1<<24 } // AC_SRC_OVER, 상수 알파, AC_SRC_ALPHA

func (l *lwin) present() {
	pt := [2]int32{int32(l.x), int32(l.y)}
	sz := [2]int32{int32(l.w), int32(l.h)}
	src := [2]int32{}
	bl := l.blend()
	pUpdLayered.Call(l.hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), l.mdc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
}

func (l *lwin) move() {
	pt := [2]int32{int32(l.x), int32(l.y)}
	bl := l.blend()
	pUpdLayered.Call(l.hwnd, 0, uintptr(unsafe.Pointer(&pt)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&bl)), 2)
}

// ---------- 테마·화면 ----------

func regRead(sub, name string, flags uintptr, buf []byte) int {
	s, _ := syscall.UTF16PtrFromString(sub)
	n, _ := syscall.UTF16PtrFromString(name)
	size := uint32(len(buf))
	r, _, _ := pRegGetValue.Call(0x80000001, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(n)), flags, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return -1
	}
	return int(size)
}

// 어두운 테마인지, 강조색 (작업 표시줄·트레이 쪽 설정을 따름)
func sysTheme() theme {
	dark := true
	b := make([]byte, 4)
	if regRead(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "SystemUsesLightTheme", 0x10, b) == 4 {
		dark = b[0] == 0
	}
	switch os.Getenv("MINEMEDIA_UI_THEME") {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	var acc col
	pal := make([]byte, 64)
	if regRead(`Software\Microsoft\Windows\CurrentVersion\Explorer\Accent`, "AccentPalette", 0x08, pal) >= 32 {
		i := 4 // 밝은 테마: 진한 강조색
		if dark {
			i = 1 // 어두운 테마: 밝은 강조색
		}
		acc = col{pal[i*4], pal[i*4+1], pal[i*4+2], 255}
	}
	return makeTheme(dark, acc)
}

type monInfo struct {
	Size      uint32
	Mon, Work rect32
	Flags     uint32
}

func monitorAt(x, y int32) (uintptr, monInfo) {
	h, _, _ := pMonFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, 2)
	mi := monInfo{Size: 40}
	pGetMonInfo.Call(h, uintptr(unsafe.Pointer(&mi)))
	return h, mi
}

func dpiOf(hmon uintptr) float64 {
	if pDpiForMon.Find() == nil {
		var dx, dy uint32
		if r, _, _ := pDpiForMon.Call(hmon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
			return float64(dx)
		}
	}
	return 96
}

// 트레이 아이콘이 있는 곳 (못 찾으면 마우스 위치)
func trayAnchor(hwnd uintptr) rect32 {
	id := struct {
		CbSize uint32
		HWnd   uintptr
		UID    uint32
		Guid   [16]byte
	}{HWnd: hwnd, UID: 1}
	id.CbSize = uint32(unsafe.Sizeof(id))
	var r rect32
	if pNotifyRect.Find() == nil {
		if hr, _, _ := pNotifyRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&r))); hr == 0 && r.R > r.L {
			return r
		}
	}
	var pt struct{ X, Y int32 }
	pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return rect32{pt.X, pt.Y, pt.X + 1, pt.Y + 1}
}

type placement struct {
	edge   int // 0 아래 1 위 2 왼쪽 3 오른쪽 (작업 표시줄)
	work   rect32
	ax, ay int32
	gap    int32
}

func placeFor(anchor rect32) (placement, float64) {
	ax, ay := (anchor.L+anchor.R)/2, (anchor.T+anchor.B)/2
	hm, mi := monitorAt(ax, ay)
	p := placement{work: mi.Work, ax: ax, ay: ay}
	switch {
	case mi.Work.B < mi.Mon.B:
		p.edge = 0
	case mi.Work.T > mi.Mon.T:
		p.edge = 1
	case mi.Work.L > mi.Mon.L:
		p.edge = 2
	case mi.Work.R < mi.Mon.R:
		p.edge = 3
	default: // 작업 표시줄 자동 숨김: 아이콘이 가까운 쪽
		p.edge = 0
		if ay < (mi.Mon.T+mi.Mon.B)/2 {
			p.edge = 1
		}
	}
	dpi := dpiOf(hm)
	p.gap = int32(math.Round(12 * dpi / 96))
	return p, dpi / 96
}

func clampI(v, lo, hi int32) int32 {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

// 패널(px 크기 pw×ph)을 놓을 왼쪽 위
func (p placement) pos(pw, ph int32) (int32, int32) {
	w := p.work
	var x, y int32
	switch p.edge {
	case 0, 1:
		x = clampI(p.ax-pw/2, w.L+p.gap, w.R-p.gap-pw)
		if p.edge == 0 {
			y = w.B - p.gap - ph
		} else {
			y = w.T + p.gap
		}
	default:
		y = clampI(p.ay-ph/2, w.T+p.gap, w.B-p.gap-ph)
		if p.edge == 2 {
			x = w.L + p.gap
		} else {
			x = w.R - p.gap - pw
		}
	}
	return x, y
}

func lpXY(lp uintptr) (float64, float64) {
	return float64(int16(lp & 0xFFFF)), float64(int16((lp >> 16) & 0xFFFF))
}

func trackLeave(hwnd uintptr) {
	tme := struct {
		Size, Flags uint32
		Hwnd        uintptr
		Hover       uint32
	}{Flags: 2 /*TME_LEAVE*/, Hwnd: hwnd}
	tme.Size = uint32(unsafe.Sizeof(tme))
	pTrackMouse.Call(uintptr(unsafe.Pointer(&tme)))
}

func regClass(name string, proc uintptr, icon uintptr) *uint16 {
	hInst, _, _ := pGetModule.Call(0)
	cls, _ := syscall.UTF16PtrFromString(name)
	cur, _, _ := pLoadCursor.Call(0, 32512) // IDC_ARROW
	wc := wndClassEx{LpfnWndProc: proc, HInstance: hInst, LpszClassName: cls, HCursor: cur, HIcon: icon, HIconSm: icon}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	pRegisterCls.Call(uintptr(unsafe.Pointer(&wc)))
	return cls
}

// ---------- 트레이 창 ----------

const (
	wmFlyData   = 0x8001 + 30
	wmMouseMove = 0x0200
	wmLDown     = 0x0201
	wmLUp       = 0x0202
	wmWheel     = 0x020A
	wmLeave     = 0x02A3
	wmKeyDown   = 0x0100
	wmTimer     = 0x0113
	wmActivate  = 0x0006
)

var fly struct {
	lw       *lwin
	f        flyout
	shown    bool
	closedAt time.Time
	pl       placement
	animT0   time.Time
	tracking bool
	bx, by   int32 // 패널 왼쪽 위 (애니메이션 전)

	mu   sync.Mutex
	gen  int
	next *flyModel
	last *flyModel
}

var flyProcCB uintptr

func flyCreate() {
	flyProcCB = syscall.NewCallback(flyProc)
	cls := regClass("MineMediaTrayPanel", flyProcCB, 0)
	hInst, _, _ := pGetModule.Call(0)
	title, _ := syscall.UTF16PtrFromString("MineMedia")
	h, _, _ := pCreateWnd.Call(0x80000|0x80|0x8 /*LAYERED|TOOLWINDOW|TOPMOST*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x80000000 /*WS_POPUP*/, 0, 0, 10, 10, 0, 0, hInst, 0)
	fly.lw = newLwin()
	fly.lw.hwnd = h
}

// 지금 아는 상태로 바로 (새 상태는 뒤에서 받아 고침)
func flyCached() flyModel {
	stateMu.Lock()
	ss := append([]appState(nil), lastStates...)
	stateMu.Unlock()
	if len(ss) == 0 {
		for _, a := range apps {
			ss = append(ss, appState{Key: a.Key, Name: a.Name, Installed: isInstalled(a), def: a})
		}
	}
	m := flyModel{apps: ss, stay: stayOn(), ai: aiCur(), aiHas: aiMCPExe() != "", aiMini: aiMiniOn(), actBar: actBarOn(), voice: voiceOn(), micShare: micShareOn()}
	fly.mu.Lock()
	if fly.last != nil {
		m.aiUp = fly.last.aiUp
	}
	fly.mu.Unlock()
	return m
}

func flyRefresh(gen int, hwnd uintptr) {
	for {
		m := flyModel{apps: collect(), stay: stayOn(), ai: aiCur(), aiMini: aiMiniOn(), actBar: actBarOn(), voice: voiceOn(), micShare: micShareOn()}
		if aiMCPExe() != "" {
			m.aiHas = true
			m.aiUp = aiHelperUp()
		}
		fly.mu.Lock()
		if fly.gen != gen {
			fly.mu.Unlock()
			return
		}
		fly.next, fly.last = &m, &m
		fly.mu.Unlock()
		pPostMessage.Call(hwnd, wmFlyData, 0, 0)
		time.Sleep(time.Second)
	}
}

func flyEase() float64 {
	t := time.Since(fly.animT0).Seconds() / 0.17
	if t >= 1 {
		return 1
	}
	return 1 - math.Pow(1-t, 3)
}

func flyRender() {
	f := &fly.f
	f.layout()
	fly.bx, fly.by = fly.pl.pos(int32(f.panel.W), int32(f.panel.H))
	c := fly.lw.canvas(f.W, f.H)
	f.build(c)
	compose(c, f.panel, f.dp(flyRadDp), f.sc, f.th.dark)
	flyPlace()
	fly.lw.present()
}

// 애니메이션: 작업 표시줄 쪽에서 살짝 밀려 나오며 밝아짐
func flyPlace() {
	e := flyEase()
	f := &fly.f
	m := int(math.Round(f.dp(flyMdp)))
	off := int(math.Round((1 - e) * f.dp(14)))
	x, y := int(fly.bx)-m, int(fly.by)-m
	switch fly.pl.edge {
	case 0:
		y += off
	case 1:
		y -= off
	case 2:
		x -= off
	case 3:
		x += off
	}
	fly.lw.x, fly.lw.y = x, y
	fly.lw.alpha = byte(math.Round(255 * e))
}

func flyShow() {
	if fly.shown {
		flyHide()
		return
	}
	if time.Since(fly.closedAt) < 350*time.Millisecond { // 열린 창을 닫으려고 아이콘을 누른 것
		return
	}
	if fly.lw == nil {
		flyCreate()
	}
	if fly.lw.hwnd == 0 {
		return
	}
	f := &fly.f
	f.m = flyCached()
	f.open, f.hover, f.press, f.scroll = "", "", "", 0
	var sc float64
	fly.pl, sc = placeFor(trayAnchor(hwndNow()))
	f.sc = sc
	f.th = sysTheme()
	f.te = fly.lw.te
	f.maxH = float64(fly.pl.work.B-fly.pl.work.T) - 2*float64(fly.pl.gap)
	fly.animT0 = time.Now()
	flyRender()
	pShowWnd.Call(fly.lw.hwnd, 5)
	pSetFg.Call(fly.lw.hwnd)
	fly.shown = true
	pSetTimer.Call(fly.lw.hwnd, 1, 10, 0)
	pSetTimer.Call(fly.lw.hwnd, 2, 100, 0) // 마이크 막대 (열려 있는 동안)
	fly.mu.Lock()
	fly.gen++
	g := fly.gen
	fly.mu.Unlock()
	go flyRefresh(g, fly.lw.hwnd)
}

func flyHide() {
	if !fly.shown {
		return
	}
	pKillTimer.Call(fly.lw.hwnd, 1)
	pKillTimer.Call(fly.lw.hwnd, 2)
	pShowWnd.Call(fly.lw.hwnd, 0)
	fly.shown, fly.closedAt, fly.tracking = false, time.Now(), false
	fly.f.hover, fly.f.press = "", ""
	fly.mu.Lock()
	fly.gen++
	fly.mu.Unlock()
}

func flyAct(act string) {
	f := &fly.f
	parts := strings.Split(act, ":")
	num := func(i int) int {
		if i < len(parts) {
			n, _ := strconv.Atoi(parts[i])
			return n
		}
		return -1
	}
	switch parts[0] {
	case "open":
		flyHide()
		go menuPick(1000*(num(1)+1) + 1)
	case "launch":
		flyHide()
		go menuPick(1000*(num(1)+1) + idLaunch)
	case "item":
		flyHide()
		go menuPick(1000*(num(1)+1) + num(2))
	case "tog": // 켜고 끄기는 창을 닫지 않고 바로 바뀐 모습
		i, id := num(1), num(2)
		if i >= 0 && i < len(f.m.apps) && f.m.apps[i].Menu != nil {
			items := append([]menuItem(nil), f.m.apps[i].Menu.Items...)
			for k := range items {
				if items[k].ID == id {
					items[k].Checked = !items[k].Checked
				}
			}
			mm := *f.m.apps[i].Menu
			mm.Items = items
			f.m.apps[i].Menu = &mm
		}
		go menuPick(1000*(i+1) + id)
		flyRender()
	case "exp":
		k := strings.TrimPrefix(act, "exp:")
		if f.open == k {
			f.open = ""
		} else {
			f.open = k
		}
		flyRender()
	case "stay":
		f.m.stay = !f.m.stay
		v := f.m.stay
		go func() { setStay(v); refreshTip() }()
		flyRender()
	case "quit":
		flyHide()
		running := false
		for _, s := range f.m.apps {
			running = running || s.Running
		}
		if running {
			go menuPick(idQuitAll)
		} else {
			go menuPick(idQuitMe)
		}
	case "recbox":
		flyHide()
		recOpen("")
	case "stop:songid":
		go mmSongIDStop()
	case "aimini":
		f.m.aiMini = !f.m.aiMini
		v := f.m.aiMini
		setAIMini(v)
		miniw.dismissed = false
		miniUpdate()
		flyRender()
	case "actbar":
		f.m.actBar = !f.m.actBar
		v := f.m.actBar
		go setActBar(v)
		flyRender()
	case "aidel": // 로컬 AI 지우기 (12-24 사용자): 물어보고 지움
		flyHide()
		go func() {
			if !askYesNo("로컬 AI 지우기", "MineMedia AI 의 파이썬 환경, 모델(Whisper·XTTS 등), 8523 목소리를 모두 지울까요? (수 GB)\n\n지운 뒤에는 트레이에 AI 칸과 음성 명령이 보이지 않고, 저절로 다시 받지도 않아요.\n다시 쓰려면 MineMedia 설치 파일에서 '로컬 AI' 를 고르거나 Claude 에게 받아 달라고 하세요.\n\n설정·기록·내 명령은 그대로 남아요.") {
				return
			}
			guiNotify("로컬 AI 지우는 중", "크면 1~2분 걸려요")
			if err := aiRemove(); err != nil {
				guiNotify("로컬 AI 를 다 지우지 못했어요", err.Error()+" — PC 를 다시 켠 뒤 다시 해 보세요")
				return
			}
			guiNotify("로컬 AI 를 지웠어요", "다시 쓰려면 MineMedia 설치 파일에서 '로컬 AI' 를 고르세요")
		}()
	case "aiprog":
		flyHide()
		aiShowNow()
	case "voice":
		f.m.voice = !f.m.voice
		v := f.m.voice
		go setVoice(v)
		flyRender()
	case "micshare":
		f.m.micShare = !f.m.micShare
		v := f.m.micShare
		go setMicShare(v)
		flyRender()
	case "voicecfg":
		flyHide()
		go voiceEditNames()
	}
}

func flyProc(hwnd, msg, wp, lp uintptr) uintptr {
	f := &fly.f
	switch uint32(msg) {
	case wmFlyData:
		fly.mu.Lock()
		n := fly.next
		fly.next = nil
		fly.mu.Unlock()
		if n != nil && fly.shown {
			f.m = *n
			flyRender()
		}
		return 0
	case wmTimer:
		if wp == 2 { // 마이크 막대
			if f.m.voice {
				flyRender()
			}
			return 0
		}
		flyPlace()
		fly.lw.move()
		if flyEase() >= 1 {
			pKillTimer.Call(hwnd, 1)
		}
		return 0
	case wmActivate:
		if wp&0xFFFF == 0 && fly.shown { // 다른 곳을 누름
			flyHide()
		}
		// 아래 DefWindowProc 가 키보드 초점을 줌 (Esc·휠)
	case wmKeyDown:
		if wp == 0x1B {
			flyHide()
		}
		return 0
	case wmMouseMove:
		if !fly.tracking {
			trackLeave(hwnd)
			fly.tracking = true
		}
		x, y := lpXY(lp)
		if h := hitAt(f.hits, x, y); h != f.hover {
			f.hover = h
			flyRender()
		}
		return 0
	case wmLeave:
		fly.tracking = false
		if f.hover != "" {
			f.hover = ""
			flyRender()
		}
		return 0
	case wmLDown:
		x, y := lpXY(lp)
		f.press = hitAt(f.hits, x, y)
		f.hover = f.press
		pSetCapture.Call(hwnd)
		flyRender()
		return 0
	case wmLUp:
		pRelCapture.Call()
		x, y := lpXY(lp)
		h, p := hitAt(f.hits, x, y), f.press
		f.press = ""
		if h != "" && h == p {
			flyAct(h)
		}
		if fly.shown {
			flyRender()
		}
		return 0
	case wmWheel:
		d := float64(int16(wp >> 16))
		f.scroll -= d / 120 * f.dp(60)
		flyRender()
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

// ---------- AI 준비 창 ----------

const (
	wmAIShow = 0x8001 + 20
	wmAIUpd  = 0x8001 + 21
)

var aiw struct {
	lw       *lwin
	p        aiPanel
	shown    bool
	tracking bool
}

var aiProcCB uintptr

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

func aiCreate() {
	aiProcCB = syscall.NewCallback(aiProc)
	tray.Lock()
	ic := tray.iconBig
	tray.Unlock()
	cls := regClass("MineMediaAIPanel", aiProcCB, ic)
	hInst, _, _ := pGetModule.Call(0)
	title, _ := syscall.UTF16PtrFromString("MineMedia AI 준비")
	h, _, _ := pCreateWnd.Call(0x80000|0x40000 /*LAYERED|APPWINDOW*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x80000000|0x80000|0x20000 /*POPUP|SYSMENU|MINIMIZEBOX*/, 0, 0, 10, 10, 0, 0, hInst, 0)
	aiw.lw = newLwin()
	aiw.lw.hwnd = h
}

func aiRender(keepPos bool) {
	a := &aiw.p
	a.layout()
	if aiw.shown && !keepPos {
		var r rect32
		pGetWinRect.Call(aiw.lw.hwnd, uintptr(unsafe.Pointer(&r)))
		aiw.lw.x, aiw.lw.y = int(r.L), int(r.T)
	}
	c := aiw.lw.canvas(a.W, a.H)
	a.build(c)
	compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
	aiw.lw.present()
}

// 트레이 GUI 스레드에서
func aiShowNow() {
	if aiw.lw == nil {
		aiCreate()
	}
	if aiw.lw.hwnd == 0 {
		return
	}
	a := &aiw.p
	a.p = aiCur()
	a.th = sysTheme()
	a.te = aiw.lw.te
	if !aiw.shown {
		var pt struct{ X, Y int32 }
		pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		hm, mi := monitorAt(pt.X, pt.Y)
		a.sc = dpiOf(hm) / 96
		a.hover, a.press = "", ""
		a.layout()
		w := mi.Work
		aiw.lw.x = int(w.L + (w.R-w.L-int32(a.W))/2)
		aiw.lw.y = int(w.T + (w.B-w.T-int32(a.H))*2/5)
		aiRender(true)
	} else {
		aiRender(false)
	}
	if r, _, _ := pIsIconic.Call(aiw.lw.hwnd); r != 0 {
		pShowWnd.Call(aiw.lw.hwnd, 9) // SW_RESTORE
	} else {
		pShowWnd.Call(aiw.lw.hwnd, 5)
	}
	pSetFg.Call(aiw.lw.hwnd)
	aiw.shown = true
}

func aiHide() {
	if aiw.lw != nil {
		pShowWnd.Call(aiw.lw.hwnd, 0)
	}
	aiw.shown, aiw.tracking = false, false
}

func aiProc(hwnd, msg, wp, lp uintptr) uintptr {
	a := &aiw.p
	switch uint32(msg) {
	case 0x0084: // WM_NCHITTEST: 제목 줄을 끌어 옮기기
		sx, sy := lpXY(lp)
		var r rect32
		pGetWinRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		x, y := sx-float64(r.L), sy-float64(r.T)
		if !a.panel.has(x, y) {
			return ^uintptr(0) // HTTRANSPARENT (그림자)
		}
		if y < a.panel.Y+a.titleH && hitAt(a.hits, x, y) == "" {
			return 2 // HTCAPTION
		}
		return 1
	case 0x0010: // WM_CLOSE (작업 표시줄에서 닫기): 숨기기만, 받기는 계속
		aiHide()
		return 0
	case 0x02E0: // WM_DPICHANGED
		r := (*rect32)(unsafe.Pointer(lp))
		a.sc = float64(wp&0xFFFF) / 96
		aiw.lw.x, aiw.lw.y = int(r.L), int(r.T)
		aiRender(true)
		return 0
	case wmKeyDown:
		if wp == 0x1B {
			aiHide()
		}
		return 0
	case wmMouseMove:
		if !aiw.tracking {
			trackLeave(hwnd)
			aiw.tracking = true
		}
		x, y := lpXY(lp)
		if h := hitAt(a.hits, x, y); h != a.hover {
			a.hover = h
			aiRender(false)
		}
		return 0
	case wmLeave:
		aiw.tracking = false
		if a.hover != "" {
			a.hover = ""
			aiRender(false)
		}
		return 0
	case wmLDown:
		x, y := lpXY(lp)
		a.press = hitAt(a.hits, x, y)
		a.hover = a.press
		pSetCapture.Call(hwnd)
		aiRender(false)
		return 0
	case wmLUp:
		pRelCapture.Call()
		x, y := lpXY(lp)
		h, p := hitAt(a.hits, x, y), a.press
		a.press = ""
		if h != "" && h == p {
			switch h {
			case "close", "hide":
				aiHide()
				return 0
			case "start":
				go aiStartPrepare()
			}
		}
		aiRender(false)
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

func aiWndMsg(msg uint32) bool {
	switch msg {
	case wmAIShow:
		aiShowNow()
		return true
	case wmAIUpd:
		miniUpdate()
		if aiw.shown && aiw.lw != nil {
			if r, _, _ := pIsIconic.Call(aiw.lw.hwnd); r == 0 {
				aiw.p.p = aiCur()
				aiRender(false)
			}
		}
		return true
	}
	return false
}

// ---------- AI 작은 창 ----------

var miniw struct {
	lw        *lwin
	p         miniPanel
	shown     bool
	dismissed bool // 사용자가 닫음: 이번 일이 다 끝날 때까지 다시 안 띄움
	warned    bool
	placed    bool
	bottom    int // 창 아래쪽 (아래를 기준으로 늘고 줄음 — 위쪽 기준이면 일이 늘 때 작업 표시줄로 내려갔음)
	idleSince time.Time
	tracking  bool
}

// AI 작은 창: 처음 자리는 오른쪽 아래, 작업 표시줄에서 조금 띄움 (2026-12-19 사용자: "작업 표시줄에 걸쳐 나와 옮겨야 함, 조금 위로")
const miniGapDp = 36.0

// 그 화면의 작업 영역(작업 표시줄 뺀 곳) 안으로
func miniClamp(x, y, w, h int, sc float64) (int, int) {
	_, mi := monitorAt(int32(x+w/2), int32(y+h/2))
	wa := mi.Work
	gap := int(12 * sc)
	if y+h > int(wa.B)-gap {
		y = int(wa.B) - gap - h
	}
	if y < int(wa.T)+gap {
		y = int(wa.T) + gap
	}
	if x+w > int(wa.R)-gap {
		x = int(wa.R) - gap - w
	}
	if x < int(wa.L)+gap {
		x = int(wa.L) + gap
	}
	return x, y
}

var miniProcCB uintptr

func miniCreate() {
	miniProcCB = syscall.NewCallback(miniProc)
	tray.Lock()
	ic := tray.iconBig
	tray.Unlock()
	cls := regClass("MineMediaAIMini", miniProcCB, ic)
	hInst, _, _ := pGetModule.Call(0)
	title, _ := syscall.UTF16PtrFromString("MineMedia AI")
	h, _, _ := pCreateWnd.Call(0x80000|0x8|0x80|0x08000000 /*LAYERED|TOPMOST|TOOLWINDOW|NOACTIVATE*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x80000000 /*POPUP*/, 0, 0, 10, 10, 0, 0, hInst, 0)
	miniw.lw = newLwin()
	miniw.lw.hwnd = h
	miniw.lw.alpha = 235
}

func miniRender() {
	a := &miniw.p
	a.layout()
	if miniw.shown {
		var r rect32
		pGetWinRect.Call(miniw.lw.hwnd, uintptr(unsafe.Pointer(&r)))
		// 아래쪽을 기준으로 늘고 줄게 (작업 표시줄 위에 붙어 있도록)
		miniw.bottom = int(r.B)
		miniw.lw.x, miniw.lw.y = miniClamp(int(r.L), miniw.bottom-a.H, a.W, a.H, a.sc)
	}
	c := miniw.lw.canvas(a.W, a.H)
	a.build(c)
	compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
	miniw.lw.present()
}

// GUI 스레드에서 (AI 상태가 바뀔 때마다)
func miniUpdate() {
	p := aiCur()
	active := len(p.Work) > 0 || p.Rec != ""
	warn := false
	for _, w := range p.Work {
		warn = warn || w.Warn
	}
	if !active || (warn && !miniw.warned) { // 녹화 화면이 멈추면 닫아 둔 작은 창도 다시 띄움
		miniw.dismissed = false
	}
	miniw.warned = warn
	if !aiMiniOn() {
		miniHide()
		return
	}
	if active {
		miniw.idleSince = time.Time{}
	} else if miniw.shown {
		if miniw.idleSince.IsZero() {
			miniw.idleSince = time.Now()
		}
		if time.Since(miniw.idleSince) > 8*time.Second {
			miniHide()
			return
		}
	}
	if !active && !miniw.shown || miniw.dismissed {
		return
	}
	if miniw.lw == nil {
		miniCreate()
	}
	if miniw.lw.hwnd == 0 {
		return
	}
	a := &miniw.p
	a.p, a.th, a.te = p, sysTheme(), miniw.lw.te
	if !miniw.shown {
		if !miniw.placed {
			hm, mi := monitorAt(0, 0)
			a.sc = dpiOf(hm) / 96
			a.layout()
			w := mi.Work
			miniw.bottom = int(w.B) - int(miniGapDp*a.sc)
			miniw.lw.x, miniw.lw.y = int(w.R)-a.W-int(12*a.sc), miniw.bottom-a.H
			miniw.placed = true
		} else {
			a.layout()
			miniw.lw.y = miniw.bottom - a.H // 다시 띄울 때도 아래쪽 기준 (그동안 일이 늘어 키가 커졌을 수 있음)
		}
		miniw.lw.x, miniw.lw.y = miniClamp(miniw.lw.x, miniw.lw.y, a.W, a.H, a.sc)
		c := miniw.lw.canvas(a.W, a.H)
		a.build(c)
		compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
		miniw.lw.present()
		pShowWnd.Call(miniw.lw.hwnd, 4) // SW_SHOWNOACTIVATE
		miniw.shown = true
		return
	}
	miniRender()
}

func miniHide() {
	if miniw.lw != nil && miniw.shown {
		var r rect32
		pGetWinRect.Call(miniw.lw.hwnd, uintptr(unsafe.Pointer(&r)))
		miniw.lw.x, miniw.lw.y, miniw.bottom = int(r.L), int(r.T), int(r.B)
		pShowWnd.Call(miniw.lw.hwnd, 0)
	}
	miniw.shown, miniw.tracking = false, false
}

func miniProc(hwnd, msg, wp, lp uintptr) uintptr {
	a := &miniw.p
	switch uint32(msg) {
	case 0x0084: // WM_NCHITTEST: 어디든 끌어 옮기기 (닫기 단추 빼고)
		sx, sy := lpXY(lp)
		var r rect32
		pGetWinRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		x, y := sx-float64(r.L), sy-float64(r.T)
		if !a.panel.has(x, y) {
			return ^uintptr(0)
		}
		if hitAt(a.hits, x, y) == "" {
			return 2
		}
		return 1
	case 0x0021: // WM_MOUSEACTIVATE: 눌러도 다른 창의 초점을 뺏지 않음
		return 3 // MA_NOACTIVATE
	case 0x02E0: // WM_DPICHANGED
		r := (*rect32)(unsafe.Pointer(lp))
		a.sc = float64(wp&0xFFFF) / 96
		miniw.lw.x, miniw.lw.y = int(r.L), int(r.T)
		miniRender()
		return 0
	case 0x00A3: // WM_NCLBUTTONDBLCLK: 두 번 누르면 트레이 창
		flyShow()
		return 0
	case wmMouseMove:
		if !miniw.tracking {
			trackLeave(hwnd)
			miniw.tracking = true
		}
		x, y := lpXY(lp)
		if h := hitAt(a.hits, x, y); h != a.hover {
			a.hover = h
			miniRender()
		}
		return 0
	case wmLeave:
		miniw.tracking = false
		if a.hover != "" {
			a.hover = ""
			miniRender()
		}
		return 0
	case wmLDown:
		x, y := lpXY(lp)
		a.press = hitAt(a.hits, x, y)
		pSetCapture.Call(hwnd)
		miniRender()
		return 0
	case wmLUp:
		pRelCapture.Call()
		x, y := lpXY(lp)
		h, p := hitAt(a.hits, x, y), a.press
		a.press = ""
		if h == "close" && p == "close" {
			miniw.dismissed = true
			miniHide()
			return 0
		}
		if h == "recstop" && p == "recstop" {
			if id := a.p.RecID; id != "" {
				go aiStopRec(id)
			}
		}
		if h == "stop:songid" && p == "stop:songid" {
			go mmSongIDStop()
		}
		miniRender()
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

// ---------- 시험: 화면을 그림 파일로 (MINEMEDIA_UI_DUMP=폴더) ----------

func uiDump(dir string) {
	setDpiAware()
	if v := os.Getenv("MINEMEDIA_UI_FONT"); v != "" {
		uiFace = v
	}
	os.MkdirAll(dir, 0755)
	lw := newLwin()
	save := func(name string, c *canvas, dark bool) {
		im := image.NewNRGBA(image.Rect(0, 0, c.W, c.H))
		for i := 0; i < c.W*c.H; i++ {
			y := i / c.W
			bg := col{0x9d, 0xb4, 0xd3, 255}.to(col{0x5b, 0x7a, 0xa8, 255}, float64(y)/float64(c.H))
			if dark {
				bg = col{0x2a, 0x3d, 0x5c, 255}.to(col{0x10, 0x18, 0x28, 255}, float64(y)/float64(c.H))
			}
			a := float64(c.Pix[i*4+3]) / 255
			im.Pix[i*4] = uint8(math.Min(255, float64(c.Pix[i*4+2])+float64(bg.R)*(1-a)))
			im.Pix[i*4+1] = uint8(math.Min(255, float64(c.Pix[i*4+1])+float64(bg.G)*(1-a)))
			im.Pix[i*4+2] = uint8(math.Min(255, float64(c.Pix[i*4])+float64(bg.B)*(1-a)))
			im.Pix[i*4+3] = 255
		}
		fh, err := os.Create(filepath.Join(dir, name+".png"))
		if err == nil {
			png.Encode(fh, im)
			fh.Close()
		}
	}
	for _, dark := range []bool{true, false} {
		tn := "light"
		if dark {
			tn = "dark"
		}
		th := makeTheme(dark, col{})
		for _, sc := range []float64{1, 1.5} {
			sn := tn + "-" + strconv.Itoa(int(sc*100))
			type v struct {
				name, open, hover string
				maxH              float64
				mod               func(*flyModel)
			}
			vs := []v{
				{"fly", "", "open:0", 0, nil},
				{"fly-td", "app:tubedeck", "tog:1:3", 0, nil},
				{"fly-off", "", "launch:2", 0, func(m *flyModel) {
					for i := range m.apps {
						m.apps[i].Running, m.apps[i].Menu = false, nil
					}
					m.aiUp = false
					m.ai = aiProg{Phase: "done", Short: "AI 준비 끝", Percent: 100}
				}},
				{"fly-scroll", "app:music", "", 520 * sc, nil},
			}
			for _, x := range vs {
				f := flyout{sc: sc, th: th, te: lw.te, m: sampleModel(), open: x.open, hover: x.hover, maxH: x.maxH}
				if x.mod != nil {
					x.mod(&f.m)
				}
				f.layout()
				c := lw.canvas(f.W, f.H)
				f.build(c)
				compose(c, f.panel, f.dp(flyRadDp), sc, dark)
				save(sn+"-"+x.name, c, dark)
			}
			ps := []aiProg{
				{Phase: "models", Title: "AI 모델 받는 중 (2/2)", Detail: "Qwen3-VL-8B-Instruct 받는 중 · 이번에 받은 양 12.4GB (모두 약 65GB, 인터넷 속도에 따라 30분~2시간)", Percent: 37},
				{Phase: "error", Title: "AI 받기가 멈췄어요", Detail: "받는 중에 멈췄어요 (PC가 꺼졌거나 프로그램이 끝남) — '이어 받기'를 누르면 이어서 받아요", Percent: -1},
				{Phase: "done", Title: "AI 준비 끝", Detail: "모델 13개를 받았어요. 새 판에서 모델이 늘면 Claude 를 켤 때 저절로 더 받아요", Percent: 100},
				{Phase: "idle", Title: "AI 실행 환경을 아직 받지 않았어요", Detail: "Claude 를 켜거나 아래 '받기 시작'을 누르면 받아요 (약 5GB + 모델 약 65GB)", Percent: -1},
			}
			for i, p := range ps {
				a := aiPanel{sc: sc, th: th, te: lw.te, p: p}
				if i == 3 {
					a.hover = "start"
				}
				a.layout()
				c := lw.canvas(a.W, a.H)
				a.build(c)
				compose(c, a.panel, a.dp(flyRadDp), sc, dark)
				save(sn+"-ai-"+p.Phase, c, dark)
			}
		}
	}
}

// ---------- 화면 녹화 조절 상자 ----------

const (
	wmRecShow = 0x8001 + 22
	wmRecUpd  = 0x8001 + 23
)

var (
	pGetFgWnd   = u32.NewProc("GetForegroundWindow")
	pGetAncestr = u32.NewProc("GetAncestor")
	pGetWndPID  = u32.NewProc("GetWindowThreadProcessId")
)

var recw struct {
	lw       *lwin
	p        recPanel
	shown    bool
	placed   bool
	tracking bool
}

var recProcCB uintptr

func guiRecShow() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmRecShow, 0, 0)
	}
}

func guiRecUpdate() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmRecUpd, 0, 0)
	}
}

func foregroundRoot() uintptr {
	h, _, _ := pGetFgWnd.Call()
	if h == 0 {
		return 0
	}
	r, _, _ := pGetAncestr.Call(h, 2) // GA_ROOT
	if r != 0 {
		return r
	}
	return h
}

// 트레이 자신의 창(녹화 상자·작은 창·트레이 창)인지
func isOurWindow(h uintptr) bool {
	var pid uint32
	pGetWndPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid == uint32(os.Getpid())
}

func recCreate() {
	recProcCB = syscall.NewCallback(recProc)
	tray.Lock()
	ic := tray.iconBig
	tray.Unlock()
	cls := regClass("MineMediaRecBox", recProcCB, ic)
	hInst, _, _ := pGetModule.Call(0)
	title, _ := syscall.UTF16PtrFromString("MineMedia 화면 녹화")
	h, _, _ := pCreateWnd.Call(0x80000|0x8|0x40000|0x08000000 /*LAYERED|TOPMOST|APPWINDOW|NOACTIVATE*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x80000000|0x80000|0x20000 /*POPUP|SYSMENU|MINIMIZEBOX*/, 0, 0, 10, 10, 0, 0, hInst, 0)
	recw.lw = newLwin()
	recw.lw.hwnd = h
}

func recRender() {
	a := &recw.p
	a.s = recGet()
	a.th = sysTheme()
	a.te = recw.lw.te
	a.layout()
	if recw.shown {
		var r rect32
		pGetWinRect.Call(recw.lw.hwnd, uintptr(unsafe.Pointer(&r)))
		recw.lw.x, recw.lw.y = int(r.L), int(r.T)
	}
	c := recw.lw.canvas(a.W, a.H)
	a.build(c)
	compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
	recw.lw.present()
}

func recShowNow() {
	if recw.lw == nil {
		recCreate()
	}
	if recw.lw.hwnd == 0 {
		return
	}
	a := &recw.p
	if !recw.shown {
		var pt struct{ X, Y int32 }
		pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		hm, mi := monitorAt(pt.X, pt.Y)
		a.sc = dpiOf(hm) / 96
		a.s, a.th, a.te = recGet(), sysTheme(), recw.lw.te
		a.layout()
		if !recw.placed {
			w := mi.Work
			recw.lw.x = int(w.R) - a.W - int(24*a.sc)
			recw.lw.y = int(w.T) + int(80*a.sc)
			recw.placed = true
		}
		c := recw.lw.canvas(a.W, a.H)
		a.build(c)
		compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
		recw.lw.present()
	} else {
		recRender()
	}
	if r, _, _ := pIsIconic.Call(recw.lw.hwnd); r != 0 {
		pShowWnd.Call(recw.lw.hwnd, 9)
	} else {
		pShowWnd.Call(recw.lw.hwnd, 4) // SW_SHOWNOACTIVATE
	}
	recw.shown = true
}

func recHide() {
	if recw.lw != nil && recw.shown {
		var r rect32
		pGetWinRect.Call(recw.lw.hwnd, uintptr(unsafe.Pointer(&r)))
		recw.lw.x, recw.lw.y = int(r.L), int(r.T)
		pShowWnd.Call(recw.lw.hwnd, 0)
	}
	recw.shown, recw.tracking = false, false
	recSet(func(s *recState) { s.Picking = false })
}

func recProc(hwnd, msg, wp, lp uintptr) uintptr {
	a := &recw.p
	switch uint32(msg) {
	case 0x0084: // 제목 줄을 끌어 옮기기
		sx, sy := lpXY(lp)
		var r rect32
		pGetWinRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		x, y := sx-float64(r.L), sy-float64(r.T)
		if !a.panel.has(x, y) {
			return ^uintptr(0)
		}
		if y < a.panel.Y+a.titleH && hitAt(a.hits, x, y) == "" {
			return 2
		}
		return 1
	case 0x0021: // 눌러도 다른 창의 초점을 뺏지 않음 (녹화할 창이 앞에 그대로)
		return 3
	case 0x0010: // WM_CLOSE: 숨기기만 (녹화는 계속)
		recHide()
		return 0
	case 0x02E0:
		r := (*rect32)(unsafe.Pointer(lp))
		a.sc = float64(wp&0xFFFF) / 96
		recw.lw.x, recw.lw.y = int(r.L), int(r.T)
		recRender()
		return 0
	case wmMouseMove:
		if !recw.tracking {
			trackLeave(hwnd)
			recw.tracking = true
		}
		x, y := lpXY(lp)
		if h := hitAt(a.hits, x, y); h != a.hover {
			a.hover = h
			recRender()
		}
		return 0
	case wmLeave:
		recw.tracking = false
		if a.hover != "" {
			a.hover = ""
			recRender()
		}
		return 0
	case wmLDown:
		x, y := lpXY(lp)
		a.press = hitAt(a.hits, x, y)
		pSetCapture.Call(hwnd)
		recRender()
		return 0
	case wmLUp:
		pRelCapture.Call()
		x, y := lpXY(lp)
		h, p := hitAt(a.hits, x, y), a.press
		a.press = ""
		if h != "" && h == p {
			if h == "close" {
				recHide()
				return 0
			}
			recAct(h)
		}
		recRender()
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

func recWndMsg(msg uint32) bool {
	switch msg {
	case wmRecShow:
		recShowNow()
		return true
	case wmRecUpd:
		if recw.shown && recw.lw != nil {
			recRender()
		}
		return true
	}
	return false
}

// ---------- 녹화 영역 고르기 (고른 창 위에 덮어 끌어서 네모) ----------

var (
	dwm        = syscall.NewLazyDLL("dwmapi.dll")
	pDwmGetAtt = dwm.NewProc("DwmGetWindowAttribute")
	pSetFocus  = u32.NewProc("SetFocus")
)

var rgw struct {
	lw        *lwin
	hwnd      uintptr // 고른 창
	tgt       rect32  // 고른 창의 화면 좌표
	has       bool
	mode      string // "" new move 또는 손잡이(n s e w nw ne sw se)
	ax, ay    float64
	sel, sel0 rectf
	sc        float64
	detecting bool
	how       string
	hover     string
	press     string
	hits      []hit
	gen       int
	det       []int // 미리 찾은 자리 (화면 좌표)
	detHow    string
}

const wmRgDet = 0x8001 + 24

var rgProcCB uintptr

func winFrameRect(h uintptr) (rect32, bool) {
	var r rect32
	if ret, _, _ := pDwmGetAtt.Call(h, 9, uintptr(unsafe.Pointer(&r)), 16); ret == 0 && r.R > r.L {
		return r, true
	}
	ok, _, _ := pGetWinRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r, ok != 0
}

// GUI 스레드에서
func regionPickStart() {
	s := recGet()
	if s.Sel < 0 || s.Sel >= len(s.Wins) {
		return
	}
	h := uintptr(s.Wins[s.Sel].Hwnd)
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWnd.Call(h, 9)
	}
	pSetFg.Call(h)
	r, ok := winFrameRect(h)
	if !ok {
		return
	}
	if rgw.lw == nil {
		rgProcCB = syscall.NewCallback(rgProc)
		cls := regClass("MineMediaRegionPick", rgProcCB, 0)
		hInst, _, _ := pGetModule.Call(0)
		title, _ := syscall.UTF16PtrFromString("녹화 영역 고르기")
		hw, _, _ := pCreateWnd.Call(0x80000|0x8|0x80 /*LAYERED|TOPMOST|TOOLWINDOW*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
			0x80000000, 0, 0, 10, 10, 0, 0, hInst, 0)
		rgw.lw = newLwin()
		rgw.lw.hwnd = hw
	}
	rgw.hwnd, rgw.tgt, rgw.mode, rgw.hover, rgw.press = h, r, "", "", ""
	rgw.has, rgw.how = false, ""
	if s.Region != [4]int{} { // 전에 고른 영역이 있으면 그걸로 시작
		rgw.sel = rectf{float64(s.Region[0] - int(r.L)), float64(s.Region[1] - int(r.T)), float64(s.Region[2] - s.Region[0]), float64(s.Region[3] - s.Region[1])}
		rgw.has = true
	}
	hm, _ := monitorAt((r.L+r.R)/2, (r.T+r.B)/2)
	rgw.sc = dpiOf(hm) / 96
	rgw.lw.x, rgw.lw.y = int(r.L), int(r.T)
	rgw.detecting = !rgw.has
	rgw.gen++
	rgRender()
	pShowWnd.Call(rgw.lw.hwnd, 5)
	pSetFg.Call(rgw.lw.hwnd)
	pSetFocus.Call(rgw.lw.hwnd)
	if recw.lw != nil {
		pShowWnd.Call(recw.lw.hwnd, 0) // 상자는 잠깐 숨김 (영역을 가리지 않게)
	}
	if rgw.detecting {
		gen, hw := rgw.gen, h
		go func() { // 영상이 나오는 자리를 미리 찾음 (AI 도우미)
			var out struct {
				Rect []int
				How  string
			}
			if resp, err := aiLong.Get(fmt.Sprintf("http://127.0.0.1:37891/screen/detect_video?hwnd=%d&secs=2", hw)); err == nil {
				json.NewDecoder(resp.Body).Decode(&out)
				resp.Body.Close()
			}
			if len(out.Rect) == 4 {
				rgw.det, rgw.detHow = out.Rect, out.How
			} else {
				rgw.det = nil
			}
			pPostMessage.Call(rgw.lw.hwnd, wmRgDet, uintptr(gen), 0)
		}()
	}
}

func rgRender() {
	w, h := int(rgw.tgt.R-rgw.tgt.L), int(rgw.tgt.B-rgw.tgt.T)
	c := rgw.lw.canvas(w, h)
	rgw.hits = drawRegionPick(c, regionView{Sel: rgw.sel, Has: rgw.has, Detecting: rgw.detecting, How: rgw.how, Hover: rgw.hover, Sc: rgw.sc, Accent: sysTheme().accent})
	rgw.lw.present()
}

func rgEnd(act string) {
	pRelCapture.Call()
	pShowWnd.Call(rgw.lw.hwnd, 0)
	rgw.gen++
	switch act {
	case "ok":
		if rgw.has && rgw.sel.W >= 64 && rgw.sel.H >= 36 {
			x0, y0 := int(rgw.tgt.L)+int(rgw.sel.X), int(rgw.tgt.T)+int(rgw.sel.Y)
			reg := [4]int{x0, y0, x0 + int(rgw.sel.W), y0 + int(rgw.sel.H)}
			recSet(func(s *recState) { s.Region, s.RegionWH = reg, [2]int{int(rgw.sel.W), int(rgw.sel.H)}; s.Msg = "" })
		} else {
			recSet(func(s *recState) { s.Msg = "영역이 너무 작아요. 다시 골라 주세요" })
		}
	case "full":
		recSet(func(s *recState) { s.Region, s.RegionWH = [4]int{}, [2]int{} })
	}
	if recw.lw != nil {
		recw.shown = false
		recShowNow()
	}
}

// 누른 자리가 네모의 어느 손잡이·안쪽인지
func rgGrip(x, y float64) string {
	if !rgw.has {
		return "new"
	}
	s := rgw.sel
	d := 10 * rgw.sc
	l, r := math.Abs(x-s.X) < d, math.Abs(x-(s.X+s.W)) < d
	t, b := math.Abs(y-s.Y) < d, math.Abs(y-(s.Y+s.H)) < d
	inX, inY := x > s.X-d && x < s.X+s.W+d, y > s.Y-d && y < s.Y+s.H+d
	g := ""
	if t && inX {
		g += "n"
	} else if b && inX {
		g += "s"
	}
	if l && inY {
		g += "w"
	} else if r && inY {
		g += "e"
	}
	if g != "" {
		return g
	}
	if s.has(x, y) {
		return "move"
	}
	return "new"
}

var pSetCursor = u32.NewProc("SetCursor")

func rgCursor(g string) {
	id := uintptr(32515) // 십자
	switch g {
	case "move":
		id = 32646 // SIZEALL
	case "n", "s":
		id = 32645
	case "e", "w":
		id = 32644
	case "nw", "se":
		id = 32642
	case "ne", "sw":
		id = 32643
	}
	if g == "btn" {
		id = 32649 // HAND
	}
	cur, _, _ := pLoadCursor.Call(0, id)
	pSetCursor.Call(cur)
}

func rgProc(hwnd, msg, wp, lp uintptr) uintptr {
	W, H := float64(rgw.tgt.R-rgw.tgt.L), float64(rgw.tgt.B-rgw.tgt.T)
	clampX := func(v float64) float64 { return math.Max(0, math.Min(W, v)) }
	clampY := func(v float64) float64 { return math.Max(0, math.Min(H, v)) }
	switch uint32(msg) {
	case wmRgDet:
		if int(wp) == rgw.gen {
			rgw.detecting = false
			if !rgw.has && len(rgw.det) == 4 {
				d := rgw.det
				x0, y0 := clampX(float64(d[0]-int(rgw.tgt.L))), clampY(float64(d[1]-int(rgw.tgt.T)))
				x1, y1 := clampX(float64(d[2]-int(rgw.tgt.L))), clampY(float64(d[3]-int(rgw.tgt.T)))
				if x1-x0 > 64 && y1-y0 > 36 {
					rgw.sel, rgw.has, rgw.how = rectf{x0, y0, x1 - x0, y1 - y0}, true, rgw.detHow
				}
			}
			rgRender()
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		var pt struct{ X, Y int32 }
		pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		x, y := float64(pt.X-rgw.tgt.L), float64(pt.Y-rgw.tgt.T)
		if hitAt(rgw.hits, x, y) != "" {
			rgCursor("btn")
		} else if rgw.mode != "" {
			rgCursor(rgw.mode)
		} else {
			rgCursor(rgGrip(x, y))
		}
		return 1
	case wmKeyDown:
		switch wp {
		case 0x1B:
			rgEnd("cancel")
		case 0x0D:
			rgEnd("ok")
		}
		return 0
	case wmLDown:
		x, y := lpXY(lp)
		if hh := hitAt(rgw.hits, x, y); hh != "" {
			rgw.press = hh
			return 0
		}
		rgw.mode, rgw.ax, rgw.ay, rgw.sel0 = rgGrip(x, y), x, y, rgw.sel
		if rgw.mode == "new" {
			rgw.has, rgw.how = true, ""
			rgw.sel = rectf{x, y, 0, 0}
		}
		pSetCapture.Call(hwnd)
		rgRender()
		return 0
	case wmMouseMove:
		x, y := lpXY(lp)
		if rgw.mode == "" {
			if hh := hitAt(rgw.hits, x, y); hh != rgw.hover {
				rgw.hover = hh
				rgRender()
			}
			return 0
		}
		x, y = clampX(x), clampY(y)
		s0 := rgw.sel0
		switch rgw.mode {
		case "new":
			rgw.sel = rectf{math.Min(rgw.ax, x), math.Min(rgw.ay, y), math.Abs(x - rgw.ax), math.Abs(y - rgw.ay)}
		case "move":
			nx := math.Max(0, math.Min(W-s0.W, s0.X+x-rgw.ax))
			ny := math.Max(0, math.Min(H-s0.H, s0.Y+y-rgw.ay))
			rgw.sel = rectf{nx, ny, s0.W, s0.H}
		default:
			x0, y0, x1, y1 := s0.X, s0.Y, s0.X+s0.W, s0.Y+s0.H
			if strings.Contains(rgw.mode, "w") {
				x0 = math.Min(x, x1-20)
			}
			if strings.Contains(rgw.mode, "e") {
				x1 = math.Max(x, x0+20)
			}
			if strings.Contains(rgw.mode, "n") {
				y0 = math.Min(y, y1-20)
			}
			if strings.Contains(rgw.mode, "s") {
				y1 = math.Max(y, y0+20)
			}
			rgw.sel = rectf{x0, y0, x1 - x0, y1 - y0}
		}
		rgw.how = ""
		rgRender()
		return 0
	case wmLUp:
		x, y := lpXY(lp)
		if rgw.press != "" {
			p := rgw.press
			rgw.press = ""
			if hitAt(rgw.hits, x, y) == p {
				rgEnd(p)
			}
			return 0
		}
		if rgw.mode == "new" && (rgw.sel.W < 10 || rgw.sel.H < 10) {
			rgw.has = false
		}
		rgw.mode = ""
		pRelCapture.Call()
		rgRender()
		return 0
	case 0x0205: // 오른쪽 단추: 취소
		rgEnd("cancel")
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}
