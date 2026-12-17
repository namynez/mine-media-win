//go:build windows

package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ---------------- Win32 ----------------

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	gdi32                 = syscall.NewLazyDLL("gdi32.dll")
	pEnumWindows          = user32.NewProc("EnumWindows")
	pGetWindowTextW       = user32.NewProc("GetWindowTextW")
	pGetClassNameW        = user32.NewProc("GetClassNameW")
	pIsWindow             = user32.NewProc("IsWindow")
	pIsIconic             = user32.NewProc("IsIconic")
	pIsWindowVisible      = user32.NewProc("IsWindowVisible")
	pShowWindow           = user32.NewProc("ShowWindow")
	pSetWindowPos         = user32.NewProc("SetWindowPos")
	pGetWindowLongPtrW    = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLongPtrW    = user32.NewProc("SetWindowLongPtrW")
	pSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	pSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	pSetDpiAwarenessCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetWindowRgn         = user32.NewProc("SetWindowRgn")
	pCreateRoundRectRgn   = gdi32.NewProc("CreateRoundRectRgn")
	pCreateRectRgn        = gdi32.NewProc("CreateRectRgn")
	pDeleteObject         = gdi32.NewProc("DeleteObject")
	pGetWindowRgn         = user32.NewProc("GetWindowRgn")
	pGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	pPostMessageW         = user32.NewProc("PostMessageW")
	pGetCursorPos         = user32.NewProc("GetCursorPos")
	pSetLayeredAttrs      = user32.NewProc("SetLayeredWindowAttributes")
)

const (
	swHide           = 0
	swShowNoActivate = 4
	swMinimize       = 6
	swRestore        = 9
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	wsExToolWindow   = 0x00000080
	wsCaption        = 0x00C00000
	wsThickFrame     = 0x00040000
	wsSysMenu        = 0x00080000
	wsMinimizeBox    = 0x00020000
	wsMaximizeBox    = 0x00010000
	frameStyles      = wsCaption | wsThickFrame | wsSysMenu | wsMinimizeBox | wsMaximizeBox
	swpFrameChanged  = 0x0020
	wsExAppWindow    = 0x00040000
	spiGetWorkArea   = 0x0030
	miniTitleMarker  = "KCP-MINI"
	mainTitleMarker  = "차트플레이어"
)

var hwndTopmost = ^uintptr(0) // HWND_TOPMOST (-1)

func idx(n int) uintptr { return uintptr(n) } // 음수 인덱스(GWL_EXSTYLE 등) 전달용

type rect struct{ L, T, R, B int32 }

var (
	enumMu  sync.Mutex
	enumOut []uintptr
	enumCB  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		enumOut = append(enumOut, hwnd)
		return 1
	})
)

func topWindows() []uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumOut = enumOut[:0]
	pEnumWindows.Call(enumCB, 0)
	return append([]uintptr(nil), enumOut...)
}

func wtext(hwnd uintptr) string {
	var buf [512]uint16
	n, _, _ := pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 512)
	return syscall.UTF16ToString(buf[:n])
}

func wclass(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := pGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 128)
	return syscall.UTF16ToString(buf[:n])
}

func isWindow(h uintptr) bool  { r, _, _ := pIsWindow.Call(h); return h != 0 && r != 0 }
func isIconic(h uintptr) bool  { r, _, _ := pIsIconic.Call(h); return r != 0 }
func isVisible(h uintptr) bool { r, _, _ := pIsWindowVisible.Call(h); return r != 0 }
func showWindow(h uintptr, cmd int) {
	pShowWindow.Call(h, uintptr(cmd))
}

func workArea() rect {
	var r rect
	pSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	return r
}

// 이 PC 화면(작업 표시줄 제외)에 맞춘 메인 창 크기·위치. Edge에는 배율 적용 전 단위(DIP)로 넘긴다
func mainWindowArgs(maxW, maxH int) []string {
	setDPIAware()
	r := workArea()
	dpi := 96
	if pGetDpiForSystem.Find() == nil {
		if d, _, _ := pGetDpiForSystem.Call(); d >= 96 && d <= 960 {
			dpi = int(d)
		}
	}
	W, H := int(r.R-r.L)*96/dpi, int(r.B-r.T)*96/dpi
	if W < 320 || H < 320 {
		return []string{fmt.Sprintf("--window-size=%d,%d", maxW, maxH)}
	}
	w, h := min(maxW, W*92/100), min(maxH, H*92/100)
	x, y := int(r.L)*96/dpi+(W-w)/2, int(r.T)*96/dpi+(H-h)/2
	logf("화면 %dx%d (dpi %d) → 창 %dx%d", W, H, dpi, w, h)
	return []string{fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--window-position=%d,%d", x, y)}
}

// 프로그램을 끝내기 전에 미니 창(Edge)도 닫는다 — 남아서 '메인 창과 연결 중…'으로 보이지 않도록
func miniShutdown() {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.closeMini()
}

func (m *miniState) closeMini() {
	if m.mini != 0 && isWindow(m.mini) {
		showWindow(m.target(), swHide)
		pPostMessageW.Call(m.mini, wmClose, 0, 0)
	}
}

func setDPIAware() {
	if pSetDpiAwarenessCtx.Find() == nil {
		pSetDpiAwarenessCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

// ---------------- 미니 플레이어 창 관리 ----------------

var (
	pEnumChildWindows = user32.NewProc("EnumChildWindows")
	pGetWindowRect    = user32.NewProc("GetWindowRect")
	pGetDpiForWindow  = user32.NewProc("GetDpiForWindow")
	pGetRgnBox        = gdi32.NewProc("GetRgnBox")
)

type miniState struct {
	mu          sync.Mutex
	main, mini  uintptr
	mainSeen    time.Time
	everMain    bool
	launched    time.Time
	styled      bool
	visible     bool
	suppressed  bool // 사용자가 미니 창을 닫음 → 메인 창을 다시 열 때까지 숨김
	hiddenMain  bool // 폰으로 내림: 메인 창을 작업 표시줄에서도 숨기고 미니 플레이어만
	forced      bool // '미니 플레이어로' 버튼으로 연 경우 (자동 설정과 무관하게 표시)
	metrics     *MiniMetrics
	x, y        int // 내용(웹 화면) 왼쪽 위의 화면 좌표 (실제 픽셀)
	posInit     bool
	offL, offT  int // 창 왼쪽 위 → 내용 왼쪽 위까지 거리 (제목 표시줄 + 테두리)
	offR, offB  int
	host        uintptr // 이 프로그램이 만든 테두리 없는 틀 창
	adopted     bool    // Edge 미니 창을 틀 안에 넣었는지
	adoptFailed bool
	adoptTries  int
	fixes       int
	mainFirst   time.Time
	startDone   bool
	unminLogged bool
	hostGeom    [4]int
	rgn         rect // 마지막으로 적용한 잘라내기 영역 (창 기준)
	resizes     []time.Time
	rgnFixes    []time.Time
	rgnGaveUp   bool
	lastChk     time.Time
	frameFixes  []time.Time
	alphaWin    uintptr // 투명도를 마지막으로 적용한 창과 값
	alpha       byte
	alphaPrev   time.Time // 이때까지는 마우스가 위에 있어도 설정 값 그대로 (조절하는 중)
	mainShown   bool      // 메인 창이 한 번이라도 보였는지
	hiddenSince time.Time // 메인 창이 (최소화가 아니라) 숨겨진 때 = 닫히는 중
}

// 윈도우가 그리는 제목 표시줄·테두리(작은 X 버튼 줄)를 없앰
func (m *miniState) stripFrame() bool {
	st, _, _ := pGetWindowLongPtrW.Call(m.mini, idx(-16))
	if st&frameStyles == 0 {
		return false
	}
	pSetWindowLongPtrW.Call(m.mini, idx(-16), st&^frameStyles)
	pSetWindowPos.Call(m.mini, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	m.rgn = rect{} // 테두리가 바뀌었으니 잘라낼 영역도 다시 계산
	return true
}

var ms miniState

func startMiniWatcher() {
	setDPIAware()
	go func() {
		for {
			ms.tick()
			ms.alphaTick()
			time.Sleep(200 * time.Millisecond)
		}
	}()
}

func (m *miniState) findWindows() {
	mainOK, miniOK := isWindow(m.main), isWindow(m.mini)
	if mainOK && miniOK {
		return // 한 번 찾은 창은 계속 사용 (제목이 바뀌어도 흔들리지 않게)
	}
	var main, mini uintptr
	for _, h := range topWindows() {
		if wclass(h) != "Chrome_WidgetWin_1" {
			continue
		}
		t := wtext(h)
		if t == "" {
			continue
		}
		if strings.Contains(t, miniTitleMarker) {
			if mini == 0 {
				mini = h
			}
		} else if strings.Contains(t, mainTitleMarker) && main == 0 {
			main = h
		}
	}
	if !mainOK {
		if main != 0 && main != m.main {
			// 새로 열린 메인 창: 지난 창의 '내려 둠' 상태를 물려받지 않음 (빈 창으로 작업 표시줄에 머무는 문제)
			m.hiddenMain, m.forced, m.suppressed = false, false, false
			// Edge가 지난번 닫힐 때의 '최소화' 상태로 새 창을 띄우는 경우가 있어 원래 크기로 보여 줌
			if isIconic(main) {
				showWindow(main, swRestore)
			}
		}
		m.main = main
	}
	if !miniOK && mini != m.mini {
		m.mini = mini
		m.styled, m.visible = false, false
		m.rgn = rect{}
	}
}

// 메인 창이 닫힘: 리모컨 대기 중이면 트레이에 남고(폰에서 고르면 창을 다시 엶), 아니면 프로그램을 끝냄
func (m *miniState) mainGone() {
	m.closeMini()
	if standbyOn() {
		logf("메인 창이 닫혀 트레이에서 리모컨 대기")
		m.everMain, m.mainShown, m.visible = false, false, false
		m.hiddenSince, m.mainFirst = time.Time{}, time.Time{}
		m.main, m.mini, m.styled = 0, 0, false
		m.hiddenMain, m.forced, m.suppressed = false, false, false
		lastPing.Store(time.Now().Add(-time.Hour).Unix())
		return
	}
	logf("메인 창이 닫혀 종료합니다")
	time.Sleep(150 * time.Millisecond)
	os.Exit(0)
}

func (m *miniState) tick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.findWindows()

	if m.main == 0 {
		// 메인 창이 닫히면 프로그램 종료
		if m.everMain && time.Since(m.mainSeen) > 4*time.Second {
			m.mainGone()
		}
		return
	}
	m.everMain = true
	m.mainSeen = time.Now()
	if m.mainFirst.IsZero() {
		m.mainFirst = time.Now()
	}
	// --mini 로 실행: 메인 창이 뜨고 3초 뒤 미니 플레이어로 전환
	if startMini && !m.startDone && time.Since(m.mainFirst) > 3*time.Second {
		m.startDone = true
		m.forced, m.suppressed = true, false
		showWindow(m.main, swMinimize)
	}

	if m.mini != 0 && !m.styled {
		// 처음 나타난 미니 창: 숨기고 작업표시줄에서 제외
		showWindow(m.mini, swHide)
		ex, _, _ := pGetWindowLongPtrW.Call(m.mini, idx(-20))
		ex = (ex | wsExToolWindow) &^ wsExAppWindow
		pSetWindowLongPtrW.Call(m.mini, idx(-20), ex)
		m.styled, m.visible = true, false
		m.adopted, m.adoptFailed, m.adoptTries = false, false, 0
	}

	iconic, shown := isIconic(m.main), isVisible(m.main)
	if m.hiddenMain {
		if shown && !iconic { // 다른 방법으로 다시 열림
			m.hiddenMain = false
		} else {
			iconic = true // 숨겨 둔 것은 최소화로 봄 (닫힌 것이 아님)
		}
	}
	if shown {
		m.mainShown = true
	}
	// 창을 닫는 중(숨겨졌지만 최소화는 아님)이거나 페이지가 닫혔다고 알려 온 경우: 미니 창을 띄우지 않음
	if (!iconic && !shown) || closingUI() {
		m.forced = false
		if m.visible {
			showWindow(m.target(), swHide)
			m.visible = false
		}
		if !iconic && !shown && m.mainShown {
			if m.hiddenSince.IsZero() {
				m.hiddenSince = time.Now()
			} else if time.Since(m.hiddenSince) > 5*time.Second {
				m.mainGone()
			}
		}
		return
	}
	m.hiddenSince = time.Time{}
	minimized := iconic
	if !minimized {
		m.suppressed, m.forced = false, false
		if m.visible {
			showWindow(m.target(), swHide)
			m.visible = false
		}
		return
	}
	if m.suppressed || !(getSettings().MiniAuto || m.forced) {
		return
	}
	if m.mini == 0 {
		if time.Since(m.launched) > 10*time.Second {
			m.launched = time.Now()
			go launchAppWindow(appURL+"mini", "--window-size=420,200")
		}
		return
	}
	if !m.visible && m.styled && m.metrics != nil {
		if !m.adopted && !m.adoptFailed {
			// 틀 창 안에 넣어 Edge 제목 표시줄을 숨김.
			// 창이 막 생겼을 때는 Edge 웹 화면이 아직 준비 전이라 몇 초간 다시 시도 (그동안은 보이지 않게 대기)
			if m.adopt() {
				m.adopted = true
			} else {
				m.adoptTries++
				if m.adoptTries < 40 { // 200ms × 40 = 약 8초
					return
				}
				m.adoptFailed = true
				logf("미니 창을 틀에 넣지 못해 기본 방식으로 표시합니다")
			}
		}
		if m.adopted {
			m.layoutHost()
		} else {
			m.resizes, m.rgnFixes, m.rgnGaveUp = nil, nil, false
			m.place()
		}
		t := m.target()
		showWindow(t, swShowNoActivate)
		pSetWindowPos.Call(t, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		m.visible = true
		m.lastChk = time.Now()
	} else if m.visible && isIconic(m.target()) {
		// 메인 창을 최소화할 때 미니 창까지 같이 최소화되는 경우가 있어 바로 되살림
		t := m.target()
		showWindow(t, swShowNoActivate)
		pSetWindowPos.Call(t, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		if !m.unminLogged {
			m.unminLogged = true
			logf("미니 창이 같이 최소화되어 다시 표시함")
		}
	} else if m.visible && !isVisible(m.target()) {
		m.visible = false
	} else if m.visible && time.Since(m.lastChk) > 400*time.Millisecond {
		m.lastChk = time.Now()
		if m.adopted {
			m.layoutHost()
		} else {
			m.place()
		}
	}
}

// 미니 플레이어 투명하게: 설정 값(%)으로, 마우스를 올리면 불투명. 한 번도 100% 아래로 안 바꿨으면 손대지 않음
func miniAlphaNow() {
	ms.mu.Lock()
	ms.alphaPrev = time.Now().Add(2500 * time.Millisecond)
	ms.mu.Unlock()
	ms.alphaTick()
}

func (m *miniState) alphaTick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.visible {
		return
	}
	w := m.target()
	if w == 0 || !isWindow(w) {
		return
	}
	pct := getSettings().MiniAlpha
	if pct <= 0 || pct > 100 {
		pct = 100
	}
	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r := getRect(w); time.Now().After(m.alphaPrev) && pt.X >= r.L && pt.X < r.R && pt.Y >= r.T && pt.Y < r.B {
		pct = 100
	}
	a := byte(pct * 255 / 100)
	if w == m.alphaWin && a == m.alpha {
		return
	}
	ex, _, _ := pGetWindowLongPtrW.Call(w, idx(-20))
	if ex&0x00080000 == 0 { // WS_EX_LAYERED
		if a == 255 {
			return
		}
		pSetWindowLongPtrW.Call(w, idx(-20), ex|0x00080000)
	}
	pSetLayeredAttrs.Call(w, 0, uintptr(a), 2) // LWA_ALPHA
	m.alphaWin, m.alpha = w, a
}

func getRect(h uintptr) rect {
	var r rect
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r
}

var (
	childMu   sync.Mutex
	childBest uintptr
	childArea int64
	childCB   = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if wclass(h) == "Chrome_RenderWidgetHostHWND" {
			r := getRect(h)
			if a := int64(r.R-r.L) * int64(r.B-r.T); a > childArea {
				childArea, childBest = a, h
			}
		}
		return 1
	})
)

// 창 전체 사각형과, 그 안에서 웹 내용이 그려지는 사각형(화면 좌표)
func measure(top uintptr) (win, content rect, ok bool) {
	childMu.Lock()
	childBest, childArea = 0, 0
	pEnumChildWindows.Call(top, childCB, 0)
	c := childBest
	childMu.Unlock()
	win = getRect(top)
	if c == 0 {
		return win, rect{}, false
	}
	content = getRect(c)
	ok = content.R > content.L && content.B > content.T &&
		content.L >= win.L && content.T >= win.T && content.R <= win.R && content.B <= win.B
	return
}

func (m *miniState) scale() float64 {
	if pGetDpiForWindow.Find() == nil { // 윈도우 10 1607 이상
		if r, _, _ := pGetDpiForWindow.Call(m.mini); r > 0 {
			return float64(r) / 96
		}
	}
	if m.metrics != nil && m.metrics.DPR > 0 {
		return m.metrics.DPR
	}
	return 1
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// 미니 창을 원하는 크기·위치에 두고, 웹 내용 부분만 둥글게 남겨 Edge 제목 표시줄을 숨김.
// 이미 맞으면 아무것도 하지 않음 (계속 건드리면 깜빡임)
func (m *miniState) place() {
	if m.mini == 0 || m.metrics == nil {
		return
	}
	d := m.scale()
	W := int(math.Round(m.metrics.W * d))
	H := int(math.Round(m.metrics.H * d))
	win, cont, ok := measure(m.mini)
	var offL, offT, offR, offB int
	if ok {
		offL, offT = int(cont.L-win.L), int(cont.T-win.T)
		offR, offB = int(win.R-cont.R), int(win.B-cont.B)
	} else {
		// 내용 영역을 못 찾으면 페이지가 알려준 테두리 값으로 추정
		bw := int(math.Round(m.metrics.DW / 2 * d))
		offL, offR, offB = bw, bw, bw
		offT = int(math.Round(m.metrics.DH*d)) - bw
	}
	m.offL, m.offT = offL, offT

	if !m.posInit {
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

	cw, ch := int(cont.R-cont.L), int(cont.B-cont.T)
	needSize := !ok || abs(cw-W) > 1 || abs(ch-H) > 1
	needMove := int(win.L)+offL != m.x || int(win.T)+offT != m.y
	if needSize {
		// 크기 조정은 짧은 시간에 몇 번까지만 (Edge가 최소 크기를 고집하면 그대로 둠)
		now := time.Now()
		var recent []time.Time
		for _, t := range m.resizes {
			if now.Sub(t) < 10*time.Second {
				recent = append(recent, t)
			}
		}
		m.resizes = recent
		if len(recent) >= 3 {
			needSize = false
		} else {
			m.resizes = append(m.resizes, now)
		}
	}
	if needSize || needMove {
		flags := uintptr(swpNoActivate)
		if !needSize {
			flags |= swpNoSize
		}
		pSetWindowPos.Call(m.mini, hwndTopmost, uintptr(m.x-offL), uintptr(m.y-offT), uintptr(W+offL+offR), uintptr(H+offT+offB), flags)
	}

	// 잘라낼 영역: 창 기준으로 내용 시작점부터 W×H
	want := rect{int32(offL), int32(offT), int32(offL + W), int32(offT + H)}
	if want != m.rgn || !m.hasRegion(want) {
		if m.rgn == want {
			// Edge가 되돌림 → 다시 적용 (너무 자주면 포기)
			now := time.Now()
			var recent []time.Time
			for _, t := range m.rgnFixes {
				if now.Sub(t) < 15*time.Second {
					recent = append(recent, t)
				}
			}
			m.rgnFixes = append(recent, now)
			if len(m.rgnFixes) > 6 {
				if !m.rgnGaveUp {
					logf("Edge가 창 모양을 계속 되돌려 잘라내기를 중단합니다")
				}
				m.rgnGaveUp = true
				return
			}
		}
		m.applyRegion(want, d)
		logf("미니 창 모양 적용: 내용 %dx%d, 제목줄/테두리 %d,%d (배율 %.2f, 내용 찾음=%v)", W, H, offL, offT, d, ok)
	}
}

func (m *miniState) hasRegion(want rect) bool {
	tmp, _, _ := pCreateRectRgn.Call(0, 0, 0, 0)
	if tmp == 0 {
		return true
	}
	defer pDeleteObject.Call(tmp)
	t, _, _ := pGetWindowRgn.Call(m.mini, tmp)
	if t == 0 {
		return false // 잘라낸 영역 없음
	}
	var box rect
	pGetRgnBox.Call(tmp, uintptr(unsafe.Pointer(&box)))
	return abs(int(box.L-want.L)) <= 1 && abs(int(box.T-want.T)) <= 1 && abs(int(box.R-want.R)) <= 2 && abs(int(box.B-want.B)) <= 2
}

func (m *miniState) applyRegion(want rect, d float64) {
	r := int(14 * d)
	rgn, _, _ := pCreateRoundRectRgn.Call(uintptr(want.L), uintptr(want.T), uintptr(want.R+1), uintptr(want.B+1), uintptr(r), uintptr(r))
	if rgn == 0 {
		return
	}
	if ok, _, err := pSetWindowRgn.Call(m.mini, rgn, 1); ok == 0 {
		pDeleteObject.Call(rgn)
		logf("SetWindowRgn 실패: %v", err)
		return
	}
	m.rgn = want
}

func miniMetrics(mt MiniMetrics) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.metrics != nil && ms.metrics.W == mt.W && ms.metrics.H == mt.H && math.Abs(ms.metrics.DPR-mt.DPR) < 0.01 {
		return // 크기·배율이 같으면 무시 (테두리 값의 작은 흔들림으로 창을 다시 건드리지 않음)
	}
	ms.metrics = &mt
	ms.hostGeom = [4]int{}
	logf("미니 창 정보: 내용 %.0fx%.0f, 배율 %.2f", mt.W, mt.H, mt.DPR)
}

func miniOpen() {
	ms.mu.Lock()
	ms.forced, ms.suppressed = true, false
	main := ms.main
	ms.mu.Unlock()
	if main != 0 {
		showWindow(main, swMinimize)
	}
}

// 폰으로 PC 창 내리기: 미니 플레이어만 남기고 큰 창은 작업 표시줄에서도 숨김
func miniOpenHidden() {
	ms.mu.Lock()
	ms.forced, ms.suppressed, ms.hiddenMain = true, false, true
	main := ms.main
	ms.mu.Unlock()
	if main != 0 {
		showWindow(main, swMinimize)
		go func() {
			time.Sleep(350 * time.Millisecond)
			ms.mu.Lock()
			still := ms.hiddenMain && ms.main == main
			ms.mu.Unlock()
			if still {
				showWindow(main, swHide)
			}
		}()
	}
}

// 폰 화면의 [PC 창] 버튼 상태: 내려가 있는지 (미니 플레이어·최소화·숨김)
func miniIsDown() bool {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.main == 0 {
		return false
	}
	return ms.hiddenMain || isIconic(ms.main)
}

func miniRestore() {
	ms.mu.Lock()
	ms.hiddenMain = false
	main, t := ms.main, ms.target()
	logf("원래 창으로 (main=%x)", main)
	if ms.visible {
		showWindow(t, swHide)
		ms.visible = false
	}
	ms.mu.Unlock()
	if main != 0 {
		showWindow(main, swRestore)
		pSetForegroundWindow.Call(main)
	}
}

func miniHide() {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.suppressed = true
	if ms.hiddenMain && ms.main != 0 { // 큰 창을 숨겨 둔 채 미니 창을 닫으면 작업 표시줄에 최소화로 다시 둠
		ms.hiddenMain = false
		showWindow(ms.main, 7) // SW_SHOWMINNOACTIVE
	}
	if t := ms.target(); t != 0 {
		showWindow(t, swHide)
	}
	ms.visible = false
}

func miniPos() (int, int) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.x, ms.y
}

func miniMove(x, y int, save bool) {
	ms.mu.Lock()
	ms.x, ms.y = x, y
	if ms.adopted && ms.host != 0 {
		pSetWindowPos.Call(ms.host, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
		ms.hostGeom[0], ms.hostGeom[1] = x, y
	} else if ms.mini != 0 && ms.visible {
		pSetWindowPos.Call(ms.mini, 0, uintptr(x-ms.offL), uintptr(y-ms.offT), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	}
	ms.mu.Unlock()
	if save {
		settingsMu.Lock()
		settings.MiniSet, settings.MiniX, settings.MiniY = true, x, y
		settingsMu.Unlock()
		saveSettings()
	}
}

// Edge/Chrome '앱 창'으로 열기 (주소창 없는 창)
func launchAppWindow(url string, extra ...string) bool {
	b := findAppBrowser()
	if b == "" {
		return false
	}
	args := append([]string{
		"--app=" + url,
		"--user-data-dir=" + filepath.Join(appDir, "window"),
		"--autoplay-policy=no-user-gesture-required",
		"--no-first-run", "--no-default-browser-check",
		"--disable-features=Translate",
		"--disk-cache-size=104857600", // 창 캐시는 100MB까지만
	}, extra...)
	cmd := exec.Command(b, args...)
	if err := cmd.Start(); err != nil {
		return false
	}
	go cmd.Wait()
	return true
}
