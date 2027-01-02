//go:build windows

package main

// PC TubeDeck 창 (12-25 사용자: "브레이브를 포기하고 다른 OS 버전과 비슷한 방식으로", 창 전부·Brave 코드 지움)
// Edge --app 창 대신 TubeDeck 이 직접 띄우는 창(WebView2). 폰 앱과 같은 일을 함:
//  · 브라우저 모드 광고 차단: 유튜브 화면(공식 플레이어 iframe 포함 모든 프레임)에 시작 스크립트(web/adblock-base.js + 엔진이 매일 받는 AdGuard 규칙),
//    광고 주소는 요청을 가로채 빈 응답
//  · 퍼가기 막힌 영상: 같은 창 안 영상 칸 자리에 www.youtube.com 화면을 겹침(플레이어만) (조작은 폰과 같은 web/ywpage.js)
//  · 화면 ↔ 창: window.TDPC (yw·full) / chrome.webview.postMessage
// WebView2 가 없으면(아주 오래된 윈도우) 예전처럼 Edge 앱 창.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	wv2 "github.com/wailsapp/go-webview2/pkg/webview2"
	"github.com/wailsapp/go-webview2/webviewloader"
)

const wvClassName = "TubeDeckWnd"

var (
	wvU32  = syscall.NewLazyDLL("user32.dll")
	wvK32  = syscall.NewLazyDLL("kernel32.dll")
	wvOle  = syscall.NewLazyDLL("ole32.dll")
	wvGdi  = syscall.NewLazyDLL("gdi32.dll")
	wvProc = func(n string) *syscall.LazyProc { return wvU32.NewProc(n) }

	wRegisterClassEx  = wvProc("RegisterClassExW")
	wCreateWindowEx   = wvProc("CreateWindowExW")
	wDefWindowProc    = wvProc("DefWindowProcW")
	wDestroyWindow    = wvProc("DestroyWindow")
	wShowWindow       = wvProc("ShowWindow")
	wUpdateWindow     = wvProc("UpdateWindow")
	wGetMessage       = wvProc("GetMessageW")
	wTranslateMessage = wvProc("TranslateMessage")
	wDispatchMessage  = wvProc("DispatchMessageW")
	wPostMessage      = wvProc("PostMessageW")
	wSetWindowPos     = wvProc("SetWindowPos")
	wGetClientRect    = wvProc("GetClientRect")
	wSetWindowText    = wvProc("SetWindowTextW")
	wGetWindowLongPtr = wvProc("GetWindowLongPtrW")
	wSetWindowLongPtr = wvProc("SetWindowLongPtrW")
	wGetWindowPlace   = wvProc("GetWindowPlacement")
	wSetWindowPlace   = wvProc("SetWindowPlacement")
	wMonitorFromWin   = wvProc("MonitorFromWindow")
	wGetMonitorInfo   = wvProc("GetMonitorInfoW")
	wSetForeground    = wvProc("SetForegroundWindow")
	wLoadIcon         = wvProc("LoadIconW")
	wLoadCursor       = wvProc("LoadCursorW")
	wGetDpiForWindow  = wvProc("GetDpiForWindow")
	wGetDpiForSystem  = wvProc("GetDpiForSystem")
	wSetThreadDpi     = wvProc("SetThreadDpiAwarenessContext")
	wSysParamInfo     = wvProc("SystemParametersInfoW")
	wIsWindow         = wvProc("IsWindow")
	wIsIconic         = wvProc("IsIconic")
	wGetModuleHandle  = wvK32.NewProc("GetModuleHandleW")
	wCoInitializeEx   = wvOle.NewProc("CoInitializeEx")
	wCreateSolidBrush = wvGdi.NewProc("CreateSolidBrush")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmDpiChanged    = 0x02E0
	wmCall          = 0x8000 + 77 // WM_APP: 다른 고루틴이 맡긴 일

	wsOverlappedWin = 0x00CF0000
	wsChild         = 0x40000000
	wsClipSiblings  = 0x04000000
	wsClipChildren  = 0x02000000

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040
	swpNoOwnerZ     = 0x0200
)

type wvWndClass struct {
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

type wvMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

type wvRect struct{ L, T, R, B int32 }

type wvPlacement struct {
	Length  uint32
	Flags   uint32
	ShowCmd uint32
	MinPos  struct{ X, Y int32 }
	MaxPos  struct{ X, Y int32 }
	Normal  wvRect
}

type wvWin struct {
	hwnd  uintptr
	kind  string // main · mini · small · aux · ov(겹친 유튜브 화면)
	c     *edge.Chromium
	web   *wv2.ICoreWebView2
	owner *wvWin     // ov: 붙어 있는 창
	ov    *wvOverlay // 이 창에 겹친 유튜브 화면
	// 전체 화면: 영상 요소(fullscreen API) · F11 · 화면의 꽉 채우기(퍼가기 막힌 영상)
	fsElem, fsApp, fsFake, isFs bool
	fsStyle                     uintptr
	fsPlace                     wvPlacement
	keep                        []any // COM 알림 받이 (GC 가 가져가지 않게)
	navURL                      string // 시작 스크립트 등록이 끝나면 열 주소
	scriptsReady                bool
	hTitle                      *wv2.ICoreWebView2DocumentTitleChangedEventHandler
	hNew                        *wv2.ICoreWebView2NewWindowRequestedEventHandler
	hClose                      *wv2.ICoreWebView2WindowCloseRequestedEventHandler
}

var (
	wvVerOnce sync.Once
	wvVer     string

	wvStartOnce sync.Once
	wvStartOK   bool
	wvReady     = make(chan struct{})
	wvMu        sync.Mutex
	wvQ         []func()
	wvBusy      bool
	wvMsgWnd    uintptr
	wvInst      uintptr
	wvCls       *uint16
	wvWins      = map[uintptr]*wvWin{} // 창 스레드에서만
	wvProcCB    = syscall.NewCallback(wvWndProc)
)

// WebView2 를 쓸 수 있는가 (윈도우 10·11 에는 기본으로 깔려 있음). TD_EDGE=1 이면 예전 Edge 창으로
func wvAvailable() bool {
	wvVerOnce.Do(func() {
		if os.Getenv("TD_EDGE") == "1" {
			logf("PC 창: TD_EDGE=1 → Edge 앱 창")
			return
		}
		// 지난번에 창을 만들다 끝나지 못했으면(죽거나 멈춤) 하루 동안은 Edge 창으로 (12-26: 윈도우 10 PC 에서 실행이 안 됨)
		st, fl := filepath.Join(appDir, "webview-starting"), filepath.Join(appDir, "webview-failed")
		if _, err := os.Stat(st); err == nil {
			os.Rename(st, fl)
			logf("PC 창: 지난번 WebView2 창을 만들다 끝나지 못함 → 하루 동안 Edge 앱 창")
		}
		// 방금(10분 안) 창 코드에서 죽었으면 마찬가지 (crash.txt 끝부분)
		if fi, err := os.Stat(filepath.Join(appDir, "crash.txt")); err == nil && time.Since(fi.ModTime()) < 10*time.Minute {
			if b, err := os.ReadFile(filepath.Join(appDir, "crash.txt")); err == nil {
				if len(b) > 64<<10 {
					b = b[len(b)-64<<10:]
				}
				if t := string(b); strings.Contains(t, "wvhost") || strings.Contains(t, "go-webview2") {
					os.WriteFile(fl, []byte("crash"), 0644)
					logf("PC 창: 방금 TubeDeck 창 코드에서 멈춤(crash.txt) → 하루 동안 Edge 앱 창")
				}
			}
		}
		if fi, err := os.Stat(fl); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
			logf("PC 창: WebView2 창을 쓰지 않음 (%s 기록, %s 지우면 다시 씀)", fi.ModTime().Format("01-02 15:04"), fl)
			return
		}
		v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
		if err != nil || v == "" {
			logf("PC 창: WebView2 를 찾지 못함 (%v) → Edge 앱 창", err)
			return
		}
		wvVer = v
		logf("PC 창: WebView2 %s", v)
	})
	return wvVer != ""
}

// 창 스레드에 일 맡기기 (스레드가 없으면 만들고)
func wvCall(f func()) bool {
	wvStartOnce.Do(func() {
		go wvThread()
		<-wvReady
	})
	if !wvStartOK {
		return false
	}
	wvMu.Lock()
	wvQ = append(wvQ, f)
	wvMu.Unlock()
	wPostMessage.Call(wvMsgWnd, wmCall, 0, 0)
	return true
}

func wvDrain() {
	if wvBusy { // 창을 만드는 동안(그 안에서 메시지를 돌림) 들어온 일은 끝난 뒤 이어서
		return
	}
	wvBusy = true
	defer func() { wvBusy = false }()
	for {
		wvMu.Lock()
		if len(wvQ) == 0 {
			wvMu.Unlock()
			return
		}
		f := wvQ[0]
		wvQ = wvQ[1:]
		wvMu.Unlock()
		func() {
			defer func() {
				if r := recover(); r != nil {
					logf("PC 창 오류: %v", r)
				}
			}()
			f()
		}()
	}
}

func wvThread() {
	runtime.LockOSThread()
	wCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	if wSetThreadDpi.Find() == nil {
		wSetThreadDpi.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4): 흐리지 않게
	}
	wvInst, _, _ = wGetModuleHandle.Call(0)
	wvCls, _ = syscall.UTF16PtrFromString(wvClassName)
	icon, _, _ := wLoadIcon.Call(wvInst, 1) // app.rc 의 1번 아이콘
	cur, _, _ := wLoadCursor.Call(0, 32512) // IDC_ARROW
	bg, _, _ := wCreateSolidBrush.Call(0x0f0f0f)
	wc := wvWndClass{WndProc: wvProcCB, Instance: wvInst, Icon: icon, IconSm: icon, Cursor: cur, Background: bg, ClassName: wvCls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := wRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		logf("PC 창: 창 종류 등록 실패 %v", err)
		close(wvReady)
		return
	}
	empty, _ := syscall.UTF16PtrFromString("")
	wvMsgWnd, _, _ = wCreateWindowEx.Call(0, uintptr(unsafe.Pointer(wvCls)), uintptr(unsafe.Pointer(empty)), 0, 0, 0, 0, 0, ^uintptr(2) /* HWND_MESSAGE */, 0, wvInst, 0)
	if wvMsgWnd == 0 {
		logf("PC 창: 메시지 창을 만들지 못함")
		close(wvReady)
		return
	}
	wvStartOK = true
	close(wvReady)
	var m wvMsg
	for {
		r, _, _ := wGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		wTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		wDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func wvWndProc(h, msg, wp, lp uintptr) (ret uintptr) {
	defer func() { // 창 쪽 오류로 엔진까지 끝나지 않게
		if r := recover(); r != nil {
			logf("PC 창 오류(%x): %v", msg, r)
			ret = 0
		}
	}()
	if msg == wmCall && h == wvMsgWnd {
		wvDrain()
		return 0
	}
	w := wvWins[h]
	if w != nil {
		switch msg {
		case wmSize:
			if w.kind != "ov" && w.ready() {
				w.c.Resize()
			}
		case wmMove:
			if w.ready() {
				w.c.NotifyParentWindowPositionChanged()
			}
			if ov := w.ovWin(); ov != nil && ov.ready() {
				ov.c.NotifyParentWindowPositionChanged()
			}
		case wmSetFocus:
			if w.ready() {
				w.c.Focus()
			}
		case 0x0006: // WM_ACTIVATE: 다른 프로그램으로 넘어가면 공식 플레이어 ⚙ 메뉴 닫기 (플레이어 안에서는 창이 넘어간 것을 모름)
			if wp&0xFFFF == 0 && w.kind != "ov" && w.ready() {
				w.c.Eval("window.__tdAppBlur&&__tdAppBlur()")
			}
		case wmGetMinMaxInfo:
			if w.kind != "ov" {
				mm := (*[10]int32)(unsafe.Pointer(lp)) // ptReserved, ptMaxSize, ptMaxPosition, ptMinTrackSize, ptMaxTrackSize
				s := wvScale(h)
				mm[6], mm[7] = int32(320*s), int32(200*s)
			}
		case wmDpiChanged:
			r := (*wvRect)(unsafe.Pointer(lp))
			wSetWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoZOrder|swpNoActivate)
			w.dpiChanged()
			return 0
		case wmClose:
			if w.kind == "main" {
				wvSavePlace(h)
			}
			wDestroyWindow.Call(h)
			return 0
		case wmDestroy:
			w.destroy()
			delete(wvWins, h)
		}
	}
	r, _, _ := wDefWindowProc.Call(h, msg, wp, lp)
	return r
}

func wvRecover(what string) {
	if r := recover(); r != nil {
		logf("PC 창 오류(%s): %v", what, r)
	}
}

func wvScale(h uintptr) float64 {
	if wGetDpiForWindow.Find() == nil {
		if d, _, _ := wGetDpiForWindow.Call(h); d >= 96 {
			return float64(d) / 96
		}
	}
	return 1
}

// WebView2 가 다 붙었는가 (만드는 중에도 창 메시지가 옴)
func (w *wvWin) ready() bool { return w != nil && w.c != nil && w.c.GetController() != nil && w.web != nil }

func (w *wvWin) dpiChanged() {
	for _, x := range []*wvWin{w, w.ovWin()} {
		if !x.ready() {
			continue
		}
		if c3 := x.c.GetController().GetICoreWebView2Controller3(); c3 != nil {
			c3.PutRasterizationScale(wvScale(w.hwnd))
		}
	}
	if w.ready() {
		w.c.Resize()
	}
}

func (w *wvWin) ovWin() *wvWin {
	if w.ov == nil {
		return nil
	}
	return w.ov.win
}

func (w *wvWin) destroy() {
	if w.ov != nil {
		w.ov.destroy()
		w.ov = nil
	}
	if w.c != nil {
		w.web = nil
		if ctl := w.c.GetController(); ctl != nil {
			(*wv2.ICoreWebView2Controller)(unsafe.Pointer(ctl)).Close()
		}
		w.c.ShuttingDown()
		w.c = nil
	}
}

// ---- 창 크기·자리 ----

func wvWorkArea() wvRect {
	var wa wvRect
	wSysParamInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0) // SPI_GETWORKAREA (창 스레드는 DPI 를 알아서 실제 픽셀)
	return wa
}

func wvSysScale() float64 {
	if wGetDpiForSystem.Find() == nil {
		if d, _, _ := wGetDpiForSystem.Call(); d >= 96 {
			return float64(d) / 96
		}
	}
	return 1
}

// kind 별 처음 자리 (픽셀)
func wvStartRect(kind string) (x, y, w, h int32) {
	wa, s := wvWorkArea(), wvSysScale()
	W, H := wa.R-wa.L, wa.B-wa.T
	sz := func(mw, mh int) (int32, int32) {
		a, b := int32(float64(mw)*s), int32(float64(mh)*s)
		return min(a, W*92/100), min(b, H*92/100)
	}
	switch kind {
	case "mini": // 예전 --window-size=520,330 --window-position=1300,640 (화면 밖이면 오른쪽 아래)
		w, h = sz(520, 330)
		x, y = wa.L+int32(1300*s), wa.T+int32(640*s)
		if x+w > wa.R || y+h > wa.B {
			x, y = wa.R-w-16, wa.B-h-16
		}
		return
	case "small":
		w, h = sz(440, 330)
	default:
		w, h = sz(1440, 900)
		if kind == "main" {
			if r, ok := wvLoadPlace(); ok {
				return r.L, r.T, r.R - r.L, r.B - r.T
			}
		}
	}
	x, y = wa.L+(W-w)/2, wa.T+(H-h)/2
	return
}

func wvPlaceFile() string { return filepath.Join(appDir, "window-place.json") }

func wvSavePlace(h uintptr) {
	if r, _, _ := wIsIconic.Call(h); r != 0 {
		return
	}
	w := wvWins[h]
	if w != nil && w.isFs {
		return
	}
	var p wvPlacement
	p.Length = uint32(unsafe.Sizeof(p))
	if r, _, _ := wGetWindowPlace.Call(h, uintptr(unsafe.Pointer(&p))); r == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"r": []int32{p.Normal.L, p.Normal.T, p.Normal.R, p.Normal.B}, "max": p.ShowCmd == 3})
	os.WriteFile(wvPlaceFile(), b, 0644)
}

func wvLoadPlace() (wvRect, bool) {
	var a struct {
		R   []int32 `json:"r"`
		Max bool    `json:"max"`
	}
	b, err := os.ReadFile(wvPlaceFile())
	if err != nil || json.Unmarshal(b, &a) != nil || len(a.R) != 4 {
		return wvRect{}, false
	}
	r := wvRect{a.R[0], a.R[1], a.R[2], a.R[3]}
	wa := wvWorkArea()
	// 지금 화면 안에 충분히 보일 때만 (모니터를 뺐으면 가운데로)
	if r.R-r.L < 320 || r.B-r.T < 200 || r.L > wa.R-80 || r.T > wa.B-80 || r.R < wa.L+80 || r.T < wa.T-20 {
		return wvRect{}, false
	}
	return r, true
}

func wvLoadMax() bool {
	b, err := os.ReadFile(wvPlaceFile())
	return err == nil && strings.Contains(string(b), `"max":true`)
}

// ---- 창 만들기 ----

var wvArgs = []string{
	"--autoplay-policy=no-user-gesture-required",
	"--disk-cache-size=104857600", // 창 캐시는 100MB까지만
	"--disable-features=Translate,msSmartScreenProtection",
}

var wvArgsOnce sync.Once

func wvChromium() *edge.Chromium {
	wvArgsOnce.Do(func() { // 시험할 때만 (TD_WV2DEBUG=포트): 창 안을 밖에서 살펴보기
		if p := os.Getenv("TD_WV2DEBUG"); p != "" {
			wvArgs = append(wvArgs, "--remote-debugging-port="+p)
			logf("PC 창: 시험용 원격 디버깅 %s", p)
		}
	})
	c := edge.NewChromium()
	c.DataPath = filepath.Join(appDir, "webview")
	c.AdditionalBrowserArgs = wvArgs // 모든 창이 같아야 함 (다르면 같은 자료 폴더를 못 씀)
	c.SetErrorCallback(func(err error) { logf("PC 창(WebView2) 오류: %v", err) })
	return c
}

// 창 스레드에서만
func wvCreate(url, kind string) *wvWin {
	x, y, w, h := wvStartRect(kind)
	title := "TubeDeck"
	if kind == "mini" {
		title = "TubeDeck 미니"
	}
	t, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, err := wCreateWindowEx.Call(0, uintptr(unsafe.Pointer(wvCls)), uintptr(unsafe.Pointer(t)), wsOverlappedWin|wsClipChildren,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, wvInst, 0)
	if hwnd == 0 {
		logf("PC 창: 창을 만들지 못함 %v", err)
		return nil
	}
	win := &wvWin{hwnd: hwnd, kind: kind}
	wvWins[hwnd] = win
	show := uintptr(1) // SW_SHOWNORMAL
	if kind == "main" && wvLoadMax() {
		show = 3 // SW_MAXIMIZE
	}
	wShowWindow.Call(hwnd, show)
	wUpdateWindow.Call(hwnd)
	c := wvChromium()
	win.c = c
	c.MessageCallback = func(m string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) { win.onMessage(m) }
	c.WebResourceRequestedCallback = func(r *edge.ICoreWebView2WebResourceRequest, a *edge.ICoreWebView2WebResourceRequestedEventArgs) { wvBlock(c, r, a) }
	c.ContainsFullScreenElementChangedCallback = func(s *edge.ICoreWebView2, _ *edge.ICoreWebView2ContainsFullScreenElementChangedEventArgs) {
		defer wvRecover("전체 화면")
		on, _ := s.GetContainsFullScreenElement()
		win.fsElem = on
		win.applyFs()
	}
	c.AcceleratorKeyCallback = func(vk uint) bool { return win.key(vk) }
	mark := filepath.Join(appDir, "webview-starting")
	os.WriteFile(mark, []byte(time.Now().Format(time.RFC3339)), 0644)
	ok := c.Embed(hwnd)
	os.Remove(mark)
	if !ok {
		logf("PC 창: WebView2 를 붙이지 못함")
		win.c = nil
		wDestroyWindow.Call(hwnd)
		return nil
	}
	c.SetBackgroundColour(15, 15, 15, 255)
	win.setup(false)
	wvLoginSync(win)
	wvCookieWatchOnce.Do(func() { go wvCookieWatch() })
	c.Resize()
	// 시작 스크립트 등록은 비동기 → 끝난 뒤에 열어야 첫 화면에도 window.TDPC·광고 차단이 들어감 (12-26: 첫 화면이 TubeDeck 모드로 열리던 것)
	win.addScripts([]string{wvBridgeJS, wvAdblockJS()}, func() { c.Navigate(url) })
	wSetForeground.Call(hwnd)
	c.Focus()
	logf("PC 창: %s %s", kind, url)
	return win
}

// 설정 · 제목 · 새 창 · 닫기 요청
func (w *wvWin) setup(ov bool) {
	c := w.c
	if s, err := c.GetSettings(); err == nil && s != nil {
		s.PutIsStatusBarEnabled(false)
		s.PutAreDevToolsEnabled(os.Getenv("TD_DEVTOOLS") == "1")
		if ov {
			s.PutAreDefaultContextMenusEnabled(false)
			s.PutIsZoomControlEnabled(false)
			// 모바일 흉내(m.youtube.com)는 PC 크롬 엔진에서 재생 0.3초 뒤 유튜브가 스스로 멈춤 → 데스크톱 화면 그대로 (12-26)
		}
	}
	if c3 := c.GetController().GetICoreWebView2Controller3(); c3 != nil {
		want := wvScale(w.topHwnd())
		err := c3.PutRasterizationScale(want)
		got, _ := c3.GetRasterizationScale()
		if w.kind != "ov" {
			logf("PC 창: 화면 배율 %.2f (넣음 %.2f, %v)", got, want, err)
		}
	}
	if os.Getenv("TD_AB") != "off" {
		for _, f := range wvBlockFilters {
			c.AddWebResourceRequestedFilter(f, edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)
		}
	}
	web, err := c.GetController().GetCoreWebView2()
	if err != nil || web == nil {
		return
	}
	w.web = (*wv2.ICoreWebView2)(unsafe.Pointer(web))
	if !ov {
		w.hTitle = wv2.NewICoreWebView2DocumentTitleChangedEventHandler(&wvTitleH{w: w})
		w.web.AddDocumentTitleChanged(w.hTitle)
		w.hClose = wv2.NewICoreWebView2WindowCloseRequestedEventHandler(&wvCloseH{w: w})
		w.web.AddWindowCloseRequested(w.hClose)
	}
	w.hNew = wv2.NewICoreWebView2NewWindowRequestedEventHandler(&wvNewH{w: w})
	w.web.AddNewWindowRequested(w.hNew)
}

// 시작 스크립트를 등록하고, 모두 끝나면(늦어도 3초) then
type wvScriptH struct {
	wvCom
	done func()
}

func (h *wvScriptH) AddScriptToExecuteOnDocumentCreatedCompleted(code uintptr, id string) uintptr {
	defer wvRecover("시작 스크립트")
	if int32(code) < 0 {
		logf("PC 창: 시작 스크립트 등록 실패 %08x", uint32(code))
	}
	if d := h.done; d != nil {
		h.done = nil
		d()
	}
	return 0
}

func (w *wvWin) addScripts(list []string, then func()) {
	left := len(list)
	fired := false
	fire := func() {
		if fired || !w.ready() {
			return
		}
		fired = true
		w.scriptsReady = true
		then()
	}
	for _, js := range list {
		h := &wvScriptH{}
		com := wv2.NewICoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler(h)
		w.keep = append(w.keep, h, com)
		h.done = func() {
			left--
			if left <= 0 {
				fire()
			}
		}
		if err := w.web.AddScriptToExecuteOnDocumentCreated(js, com); err != nil {
			logf("PC 창: 시작 스크립트 등록 오류 %v", err)
			h.done()
		}
	}
	go func() { // 답이 안 와도 3초 뒤엔 열기
		time.Sleep(3 * time.Second)
		wvCall(fire)
	}()
}

func (w *wvWin) topHwnd() uintptr {
	if w.owner != nil {
		return w.owner.hwnd
	}
	return w.hwnd
}

type wvCom struct{}

func (wvCom) QueryInterface(_, _ uintptr) uintptr { return 0 }
func (wvCom) AddRef() uintptr                     { return 1 }
func (wvCom) Release() uintptr                    { return 1 }

type wvTitleH struct {
	wvCom
	w *wvWin
}

func (h *wvTitleH) DocumentTitleChanged(s *wv2.ICoreWebView2, _ *wv2.IUnknown) uintptr {
	defer wvRecover("알림")
	if t, err := s.GetDocumentTitle(); err == nil {
		t = strings.TrimSpace(t)
		if t == "" || strings.HasPrefix(t, "127.0.0.1") || strings.HasPrefix(t, "http") {
			t = "TubeDeck"
		}
		p, _ := syscall.UTF16PtrFromString(t)
		wSetWindowText.Call(h.w.hwnd, uintptr(unsafe.Pointer(p)))
	}
	return 0
}

type wvCloseH struct {
	wvCom
	w *wvWin
}

func (h *wvCloseH) WindowCloseRequested(_ *wv2.ICoreWebView2, _ *wv2.IUnknown) uintptr {
	wPostMessage.Call(h.w.hwnd, wmClose, 0, 0)
	return 0
}

type wvNewH struct {
	wvCom
	w *wvWin
}

// 새 창(target=_blank·window.open): TubeDeck 화면이면 TubeDeck 창으로, 다른 곳은 기본 브라우저로
func (h *wvNewH) NewWindowRequested(_ *wv2.ICoreWebView2, a *wv2.ICoreWebView2NewWindowRequestedEventArgs) uintptr {
	defer wvRecover("알림")
	u, _ := a.GetUri()
	a.PutHandled(true)
	if u == "" || u == "about:blank" {
		return 0
	}
	if strings.HasPrefix(u, appURL) && h.w.kind != "ov" {
		go wvCall(func() { wvCreate(u, "aux") })
		return 0
	}
	// 유튜브 영상 주소(유튜브 플레이어의 '동영상 더보기'·끝 화면 추천 등)는 브라우저가 아니라 TubeDeck 에서 (12-28 사용자)
	if id, t := wvYouTubeID(u); id != "" {
		go wvCall(func() { wvOpenInApp(h.w, id, t) })
		return 0
	}
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		go openDefaultBrowser(u)
	}
	return 0
}

// 유튜브 영상 주소면 영상 id 와 시작 초
func wvYouTubeID(u string) (string, int) {
	pu, err := url.Parse(u)
	if err != nil {
		return "", 0
	}
	h := strings.TrimPrefix(strings.ToLower(pu.Hostname()), "www.")
	h = strings.TrimPrefix(h, "m.")
	id := ""
	switch {
	case h == "youtu.be":
		id = strings.Trim(pu.Path, "/")
	case h == "youtube.com" || h == "youtube-nocookie.com" || h == "music.youtube.com":
		if pu.Path == "/watch" {
			id = pu.Query().Get("v")
		} else if p := strings.Split(strings.Trim(pu.Path, "/"), "/"); len(p) == 2 && (p[0] == "shorts" || p[0] == "embed" || p[0] == "live") {
			id = p[1]
		}
	}
	if !reVideoID.MatchString(id) || pu.Query().Has("tdext") { // tdext: 회원 가입 등 일부러 유튜브로 보내는 것
		return "", 0
	}
	t := 0
	if ts := pu.Query().Get("t"); ts != "" {
		ts = strings.TrimSuffix(ts, "s")
		fmt.Sscan(ts, &t)
	}
	return id, t
}

// 이 창(유튜브 화면이면 그 위 TubeDeck 창)에서 그 영상을 엶
func wvOpenInApp(w *wvWin, id string, t int) {
	tw := w
	if w.kind == "ov" && w.owner != nil {
		tw = w.owner
	}
	if !tw.ready() {
		for _, x := range wvWins {
			if x.kind == "main" && x.ready() {
				tw = x
				break
			}
		}
	}
	if tw == nil || !tw.ready() {
		return
	}
	logf("PC 창: 유튜브 링크 → TubeDeck 에서 열기 %s", id)
	tw.c.Eval(fmt.Sprintf("location.hash='#/watch/%s'+(%d>0?'?t=%d':'')", id, t, t))
	bringWindowFront(tw.hwnd)
}

func openDefaultBrowser(u string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	if cmd.Start() != nil {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	}
}

// ---- 화면이 보낸 것 ----

// WebView2 알림 안에서 바로 창을 만들거나(안에서 메시지를 돌림) 하지 않게 창 스레드 줄에 맡김
func (w *wvWin) onMessage(m string) { wvCall(func() { w.onMessageQ(m) }) }

func (w *wvWin) onMessageQ(m string) {
	if !w.ready() {
		return
	}
	if w.kind == "ov" {
		if w.owner != nil && w.owner.ov != nil {
			w.owner.ov.state(m)
		}
		return
	}
	var a struct {
		M string `json:"m"`
		A []any  `json:"a"`
	}
	if json.Unmarshal([]byte(m), &a) != nil {
		return
	}
	switch a.M {
	case "yw":
		if w.ov == nil {
			w.ov = &wvOverlay{owner: w}
		}
		w.ov.handle(a.A)
	case "full":
		on := len(a.A) > 0 && a.A[0] == true
		w.fsFake = on
		w.applyFs()
	}
}

// ---- 키: F11 = 창 전체 화면, Esc = 끝내기 ----

func (w *wvWin) key(vk uint) bool {
	defer wvRecover("키")
	top := w
	if w.owner != nil {
		top = w.owner
	}
	switch vk {
	case 0x7A: // F11
		if top.isFs {
			top.exitAllFs()
		} else {
			top.fsApp = true
			top.applyFs()
		}
		return true
	case 0x1B: // Esc
		if !top.isFs {
			return false
		}
		if top.fsFake || top.fsApp {
			top.exitAllFs()
			return true
		}
		if top.fsElem && top.ready() {
			top.c.Eval("document.fullscreenElement&&document.exitFullscreen().catch(function(){})")
		}
	}
	return false
}

func (w *wvWin) exitAllFs() {
	w.fsApp = false
	if w.ready() {
		if w.fsFake {
			w.c.Eval("try{if(typeof IosFS!=='undefined'&&IosFS.el)IosFS.set(null)}catch(e){}")
		}
		if w.fsElem {
			w.c.Eval("document.fullscreenElement&&document.exitFullscreen().catch(function(){})")
		}
	}
	w.fsFake, w.fsElem = false, false
	w.applyFs()
}

// 창을 테두리 없이 모니터에 꽉 채우기 / 되돌리기
func (w *wvWin) applyFs() {
	want := w.fsElem || w.fsApp || w.fsFake
	if want == w.isFs || w.kind == "ov" {
		return
	}
	logf("PC 창: 전체 화면 %v (영상 요소 %v · F11 %v · 화면 꽉 채우기 %v)", want, w.fsElem, w.fsApp, w.fsFake)
	h := w.hwnd
	if want {
		st, _, _ := wGetWindowLongPtr.Call(h, ^uintptr(15)) // GWL_STYLE (-16)
		w.fsStyle = st
		w.fsPlace.Length = uint32(unsafe.Sizeof(w.fsPlace))
		wGetWindowPlace.Call(h, uintptr(unsafe.Pointer(&w.fsPlace)))
		var mi struct {
			Size          uint32
			Monitor, Work wvRect
			Flags         uint32
		}
		mi.Size = uint32(unsafe.Sizeof(mi))
		mon, _, _ := wMonitorFromWin.Call(h, 2) // MONITOR_DEFAULTTONEAREST
		wGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		wSetWindowLongPtr.Call(h, ^uintptr(15), st&^wsOverlappedWin)
		r := mi.Monitor
		wSetWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoOwnerZ|swpFrameChanged)
	} else {
		wSetWindowLongPtr.Call(h, ^uintptr(15), w.fsStyle)
		wSetWindowPlace.Call(h, uintptr(unsafe.Pointer(&w.fsPlace)))
		wSetWindowPos.Call(h, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoOwnerZ|swpFrameChanged)
	}
	w.isFs = want
	if w.ready() {
		w.c.Resize()
		// 화면(폰 리모컨의 '전체 화면' 표시)이 알 수 있게 — Edge 창의 display-mode: fullscreen 대신
		w.c.Eval("window.__tdWinFs=" + strconv.FormatBool(want) + ";setTimeout(function(){dispatchEvent(new Event('resize'))},50)")
	}
}

// ---- 광고 차단 ----

const wvAppReferer = "https://com.octopusy.tubedeck/" // 안드로이드 앱 ID 와 같음

var wvBlockFilters = []string{"*doubleclick.net*", "*googlesyndication.com*", "*googleadservices.com*", "*google.com/pagead*", "*youtube.com*", "*youtube-nocookie.com*", "*googlevideo.com*"}

var (
	wvBlockMu  sync.Mutex
	wvBlockAt  int64 = -1
	wvBlockRes []*regexp.Regexp
)

func wvBlockList() []*regexp.Regexp {
	r := abLoad()
	at := int64(0)
	if r != nil {
		at = r.At
	}
	wvBlockMu.Lock()
	defer wvBlockMu.Unlock()
	if at == wvBlockAt && wvBlockRes != nil {
		return wvBlockRes
	}
	pats := append([]string{}, abBaseBlock...)
	if r != nil {
		pats = append(pats, r.Block...)
	}
	var out []*regexp.Regexp
	for _, p := range pats {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	wvBlockRes, wvBlockAt = out, at
	return out
}

func wvBlock(c *edge.Chromium, r *edge.ICoreWebView2WebResourceRequest, a *edge.ICoreWebView2WebResourceRequestedEventArgs) {
	defer wvRecover("광고 차단")
	u, err := r.GetUri()
	if err != nil || !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
		return
	}
	// 공식 플레이어(embed): 유튜브는 '앱 속 화면'의 플레이어에 앱을 알리는 주소(https://앱 ID)를 Referer 로 요구함 —
	// TubeDeck 화면 주소(http://127.0.0.1:37861)를 그대로 보내면 모든 영상이 '이 동영상은 볼 수 없습니다'(12-26 확인).
	// 채널이 퍼가기를 막은 영상은 이래도 막힘 (그런 영상은 겹친 유튜브 화면으로)
	if strings.Contains(u, "youtube.com/embed/") || strings.Contains(u, "youtube-nocookie.com/embed/") {
		if h, err := r.GetHeaders(); err == nil && h != nil {
			h.SetHeader("Referer", wvAppReferer)
			wvRel(unsafe.Pointer(h))
		}
	}
	for _, m := range wvBlockList() {
		if m.MatchString(u) {
			if env := c.Environment(); env != nil {
				if resp, err := env.CreateWebResourceResponse(nil, 204, "No Content", ""); err == nil {
					a.PutResponse(resp)
					resp.Release()
				}
			}
			return
		}
	}
}

// 유튜브 화면(모든 프레임)에 넣는 시작 스크립트: 앱 안 기본 + 엔진이 받아 바꿔 둔 규칙
func wvAdblockJS() string {
	mode := os.Getenv("TD_AB") // 시험용: off(아무것도) · base(앱 안 기본만)
	if mode == "off" {
		return "0"
	}
	base, _ := webFS.ReadFile("web/adblock-base.js")
	s := string(base)
	if r := abLoad(); r != nil && r.Script != "" && mode != "base" {
		s += "\n;(function(){if(!/(^|\\.)youtube(-nocookie)?\\.com$/.test(location.hostname))return;\n" + r.Script + "\n})();"
	}
	return s
}

// TubeDeck 화면(이 창의 맨 위 문서)에만: 창과 주고받는 길
const wvBridgeJS = `(function(){try{if(window.top!==window)return;var h=location.hostname;if(h!=='127.0.0.1'&&h!=='localhost')return;
var post=function(m,a){try{window.chrome.webview.postMessage(JSON.stringify({m:m,a:a||[]}))}catch(e){}};
window.TDPC={v:1,yw:function(j){try{post('yw',JSON.parse(j))}catch(e){}},full:function(on){post('full',[!!on])}};}catch(e){}})();`

// ---- 퍼가기 막힌 영상: 영상 칸 자리에 겹친 유튜브 화면 (안드로이드 YwOverlay.java 와 같은 일) ----

type wvOverlay struct {
	owner   *wvWin
	win     *wvWin
	id      string
	ready   bool
	pending []string
	shown   bool
	alive   bool // 유튜브 화면(ywpage.js)이 떠 있어 영상만 바꿀 수 있음 (12-28 사용자: 부드럽게, 안드로이드 1.5.62 와 같게)
}

func num(a []any, i int) float64 {
	if i < len(a) {
		if f, ok := a[i].(float64); ok {
			return f
		}
	}
	return 0
}

func (o *wvOverlay) handle(a []any) {
	if len(a) == 0 {
		return
	}
	cmd, _ := a[0].(string)
	switch cmd {
	case "open":
		id, _ := a[1].(string)
		o.open(id, int(num(a, 2)))
	case "close":
		o.close()
	case "pos":
		o.place(a)
	case "play", "pause":
		o.run(cmd, "")
	case "seek", "rate":
		o.run(cmd, strconv.FormatFloat(num(a, 1), 'f', -1, 64))
	case "vol":
		m := len(a) > 2 && a[2] == true
		o.run("vol", fmt.Sprintf("[%s,%v]", strconv.FormatFloat(num(a, 1), 'f', -1, 64), m))
	case "full":
		o.run("full", strconv.FormatBool(len(a) > 1 && a[1] == true))
	}
}

func (o *wvOverlay) open(id string, t int) {
	if !reVideoID.MatchString(id) {
		return
	}
	if o.win == nil && !o.make() {
		return
	}
	if !o.win.ready() {
		return
	}
	if id == o.id {
		return
	}
	o.id, o.ready, o.pending = id, false, nil
	u := "https://www.youtube.com/watch?v=" + id
	if t > 3 {
		u += "&t=" + strconv.Itoa(t) + "s"
	}
	if o.alive && o.win.scriptsReady { // 떠 있는 유튜브 화면에서 영상만 바꿈 (페이지를 새로 열지 않음). 조작 스크립트가 없으면 주소로
		logf("유튜브 화면: %s 영상만 바꿈", id)
		o.win.c.Eval("if(window.__yw){__yw.cmd('load',['" + id + "'," + strconv.Itoa(t) + "])}else{location.href='" + u + "'}")
		return
	}
	o.alive = false
	o.win.navURL = u
	if o.win.scriptsReady {
		o.win.c.Navigate(u)
	}
}

func (o *wvOverlay) make() bool {
	p := o.owner
	empty, _ := syscall.UTF16PtrFromString("")
	h, _, _ := wCreateWindowEx.Call(0, uintptr(unsafe.Pointer(wvCls)), uintptr(unsafe.Pointer(empty)), wsChild|wsClipSiblings|wsClipChildren,
		0, 0, 1, 1, p.hwnd, 0, wvInst, 0)
	if h == 0 {
		return false
	}
	w := &wvWin{hwnd: h, kind: "ov", owner: p}
	wvWins[h] = w
	c := wvChromium()
	w.c = c
	c.MessageCallback = func(m string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) { w.onMessage(m) }
	c.WebResourceRequestedCallback = func(r *edge.ICoreWebView2WebResourceRequest, a *edge.ICoreWebView2WebResourceRequestedEventArgs) { wvBlock(c, r, a) }
	c.AcceleratorKeyCallback = func(vk uint) bool { return w.key(vk) }
	if !c.Embed(h) {
		w.c = nil
		wDestroyWindow.Call(h)
		return false
	}
	c.SetBackgroundColour(0, 0, 0, 255)
	w.setup(true)
	page, _ := webFS.ReadFile("web/ywpage.js")
	// 유튜브 화면이 앱에 알리는 길: 아이폰과 같은 이름(webkit.messageHandlers.yw)으로
	shim := `if(!window.webkit||!window.webkit.messageHandlers||!window.webkit.messageHandlers.yw){window.webkit={messageHandlers:{yw:{postMessage:function(o){try{window.chrome.webview.postMessage(JSON.stringify(o))}catch(e){}}}}};}`
	o.win = w
	// WebView2 의 시작 스크립트는 문서 뼈대(documentElement)가 생기기 전에 돌 수 있음 → 생기면 ywpage 실행 (12-26: 조작이 안 붙어 재생이 안 되던 것)
	run := "var run=function(){\n" + string(page) + "\n};if(document.documentElement)run();else new MutationObserver(function(m,o){if(document.documentElement){o.disconnect();run();}}).observe(document,{childList:true});"
	w.addScripts([]string{"(function(){if(window.top!==window||!/(^|\\.)youtube\\.com$/.test(location.hostname))return;" + shim + "\n" + run + "\n})();", wvAdblockJS()}, func() {
		if w.navURL != "" {
			w.c.Navigate(w.navURL)
		}
	})
	return true
}

// 영상을 닫음: 유튜브 화면은 버리지 않고 멈춰서 숨겨 둠 → 다음 영상은 이 화면에서 바로 (12-28 사용자: 메모리를 조금 더 써도 부드럽게)
func (o *wvOverlay) close() {
	o.id, o.ready, o.pending, o.shown = "", false, nil, false
	if o.win == nil {
		return
	}
	if o.win.ready() {
		o.win.c.Eval("try{window.__yw&&__yw.cmd('pause');document.querySelectorAll('video').forEach(function(v){v.pause()})}catch(e){}")
	}
	wShowWindow.Call(o.win.hwnd, 0)
	if !o.alive && o.win.ready() {
		o.win.c.Navigate("about:blank")
	}
}

// 창이 없어질 때: 버림
func (o *wvOverlay) destroy() {
	o.id, o.ready, o.pending, o.shown, o.alive = "", false, nil, false, false
	if o.win == nil {
		return
	}
	w := o.win
	o.win = nil
	wShowWindow.Call(w.hwnd, 0)
	wDestroyWindow.Call(w.hwnd)
}

// 화면의 CSS 자리 → 창 픽셀. 위쪽 고정 막대 밑으로 잘라 냄 (안드로이드와 같은 계산)
func (o *wvOverlay) place(a []any) {
	if !o.win.ready() {
		return
	}
	x, y, w, h := num(a, 1), num(a, 2), num(a, 3), num(a, 4)
	vis := len(a) > 5 && a[5] == true
	top, vh, vw := num(a, 6), num(a, 7), num(a, 8)
	var cr wvRect
	wGetClientRect.Call(o.owner.hwnd, uintptr(unsafe.Pointer(&cr)))
	cw, ch := float64(cr.R-cr.L), float64(cr.B-cr.T)
	if vw <= 0 {
		vw = cw / wvScale(o.owner.hwnd)
	}
	sc := cw / max(1, vw)
	if vh <= 0 {
		vh = ch / sc
	}
	y0, y1 := max(y, top), min(y+h, vh)
	if !vis || y1-y0 < 20 || w < 20 {
		if o.shown {
			wShowWindow.Call(o.win.hwnd, 0)
			o.shown = false
		}
		return
	}
	L, T := int32(x*sc+0.5), int32(y0*sc+0.5)
	W, H := max(1, int32(w*sc+0.5)), max(1, int32((y1-y0)*sc+0.5))
	off, full := int32((y-y0)*sc-0.5), int32(h*sc+0.5)
	wSetWindowPos.Call(o.win.hwnd, 0 /* HWND_TOP */, uintptr(L), uintptr(T), uintptr(W), uintptr(H), swpNoActivate|swpShowWindow)
	o.win.c.ResizeWithBounds(&edge.Rect{Left: 0, Top: off, Right: W, Bottom: off + full})
	if !o.shown {
		o.win.c.Show() // 숨긴 창으로 만들어서 WebView2 가 '안 보임'으로 알고 영상을 멈춰 둠 (12-26: 퍼가기 막힌 영상이 안 나오던 것) — 잠깐 가릴 때는 창만 숨김
	}
	o.shown = true
}

func (o *wvOverlay) run(c, arg string) {
	js := "window.__yw&&__yw.cmd('" + c + "'"
	if arg != "" {
		js += "," + arg
	}
	js += ")"
	if !o.win.ready() || !o.ready {
		o.pending = append(o.pending, js)
		return
	}
	o.win.c.Eval(js)
}

// 유튜브 화면이 알린 상태·명령
func (o *wvOverlay) state(m string) {
	var v map[string]any
	if json.Unmarshal([]byte(m), &v) != nil || !o.win.ready() {
		return
	}
	var main *edge.Chromium
	if o.owner.ready() {
		main = o.owner.c
	}
	if c, _ := v["cmd"].(string); c != "" {
		switch c {
		case "kick":
			o.win.c.Eval("window.__yw&&__yw.cmd('kick')")
		case "fs", "x", "rot":
			if main != nil {
				main.Eval("window.__ywCmd&&window.__ywCmd('" + c + "')")
			}
		}
		return
	}
	if v["ok"] == true && !o.ready {
		o.ready = true
		o.alive = true
		for _, p := range o.pending {
			o.win.c.Eval(p)
		}
		o.pending = nil
	}
	// 유튜브 화면이 보낸 글은 다시 만든 JSON 으로만 넘김 (그대로 넣으면 TubeDeck 화면에서 코드가 될 수 있음)
	b, _ := json.Marshal(v)
	if main != nil {
		main.Eval("window.__ywState&&window.__ywState(" + string(b) + ")")
	}
}

// ---- 엔진이 부르는 것 (아무 고루틴) ----

// TubeDeck 창 열기. 만들지 못하면 false (그러면 Edge 앱 창으로)
func wvOpen(url, kind string) bool {
	if !wvAvailable() {
		return false
	}
	done := make(chan bool, 1)
	if !wvCall(func() { done <- wvCreate(url, kind) != nil }) {
		return false
	}
	select {
	case ok := <-done:
		return ok
	case <-time.After(20 * time.Second): // 20초 안에 못 만들면: 이번엔 Edge 창으로 (다음 실행은 webview-starting 기록으로 Edge)
		logf("PC 창: WebView2 창이 20초 안에 뜨지 않음 → Edge 앱 창")
		return false
	}
}

// 창 전체 화면 켜기/끄기 (예전 Edge 창의 F11)
func wvToggleFull(h uintptr) bool {
	ok := make(chan bool, 1)
	if !wvCall(func() {
		w := wvWins[h]
		if w == nil {
			ok <- false
			return
		}
		w.key(0x7A)
		ok <- true
	}) {
		return false
	}
	select {
	case r := <-ok:
		return r
	case <-time.After(3 * time.Second):
		return false
	}
}

func wvIsOurs(cls string) bool { return cls == wvClassName }

// 이 창이 TubeDeck 창(WebView2)인가
func wvIsWnd(h uintptr) bool {
	cls := make([]uint16, 64)
	wvProc("GetClassNameW").Call(h, uintptr(unsafe.Pointer(&cls[0])), 64)
	return syscall.UTF16ToString(cls) == wvClassName
}

func wvAlive(h uintptr) bool { r, _, _ := wIsWindow.Call(h); return r != 0 }

// ---- 로그인 정보 (12-25 사용자: "넣을 수 있는데 왜 안 했어" → "응": 양쪽을 맞춤) ----
// TubeDeck 로그인과 이 창(공식 플레이어·겹친 유튜브 화면)의 유튜브 로그인을 맞춤 (규칙은 applogin.go appLoginSync).
// 15초마다 창 쿠키를 읽어(WebView2 GetCookies, 비동기) 엔진과 비교. 이 PC 안에서만 (엔진 ↔ 같은 프로그램 안의 창).

var (
	wvCookieWatchOnce sync.Once
	wvApplied         string // 창에 마지막으로 넣었거나 받아들인 계정 표시 (창 스레드에서만, 파일에도)
	wvAppliedLoaded   bool
	wvCookieBusy      bool
	wvCookieBusyAt    time.Time
	wvCookiesHandler  = &wvCookiesH{}
	wvCookiesCOM      = wv2.NewICoreWebView2GetCookiesCompletedHandler(wvCookiesHandler)
)

type wvCookiesH struct {
	wvCom
	cb func(*wv2.ICoreWebView2CookieList)
}

func (h *wvCookiesH) GetCookiesCompleted(code uintptr, res *wv2.ICoreWebView2CookieList) uintptr {
	defer wvRecover("로그인 정보 읽기")
	cb := h.cb
	h.cb = nil
	wvCookieBusy = false
	if cb != nil && res != nil && int32(code) >= 0 {
		cb(res)
	}
	return 0
}

// COM 개체 놓기 (이 바인딩에는 Release 가 없는 것들이 있음): vtbl 의 세 번째 = IUnknown::Release
func wvRel(p unsafe.Pointer) {
	if p == nil {
		return
	}
	vt := *(**[3]uintptr)(p)
	syscall.SyscallN(vt[2], uintptr(p))
}

func wvAppliedFile() string { return filepath.Join(appDir, "webview-login.txt") }

func wvSetApplied(s string) {
	if s == wvApplied {
		return
	}
	wvApplied = s
	os.WriteFile(wvAppliedFile(), []byte(s), 0600)
}

// 창 스레드에서만. 창들은 같은 자료 폴더라 쿠키를 함께 씀 → 한 창으로 하면 됨
func wvLoginSync(w *wvWin) {
	defer wvRecover("로그인 정보")
	if (wvCookieBusy && time.Since(wvCookieBusyAt) < time.Minute) || !w.ready() { // 답이 안 오면 1분 뒤 다시
		return
	}
	if !wvAppliedLoaded {
		b, _ := os.ReadFile(wvAppliedFile())
		wvApplied, wvAppliedLoaded = strings.TrimSpace(string(b)), true
	}
	w2 := w.web.GetICoreWebView2_2()
	if w2 == nil {
		return
	}
	cm, err := w2.GetCookieManager()
	wvRel(unsafe.Pointer(w2))
	if err != nil || cm == nil {
		return
	}
	wvCookieBusy, wvCookieBusyAt = true, time.Now()
	wvCookiesHandler.cb = func(res *wv2.ICoreWebView2CookieList) {
		defer wvRel(unsafe.Pointer(cm))
		var have []*wv2.ICoreWebView2Cookie
		var win []appCookie
		n, _ := res.GetCount()
		for i := uint32(0); i < n; i++ {
			c, err := res.GetValueAtIndex(i)
			if err != nil || c == nil {
				continue
			}
			d, _ := c.GetDomain()
			if !ytCookieDomain(d) {
				wvRel(unsafe.Pointer(c))
				continue
			}
			name, _ := c.GetName()
			val, _ := c.GetValue()
			pth, _ := c.GetPath()
			exp, _ := c.GetExpires()
			sec, _ := c.GetIsSecure()
			ho, _ := c.GetIsHttpOnly()
			if sess, _ := c.GetIsSession(); sess {
				exp = 0
			}
			have = append(have, c)
			win = append(win, appCookie{Name: name, Value: val, Domain: d, Path: pth, Expires: exp, Secure: sec, HttpOnly: ho})
		}
		defer func() {
			for _, c := range have {
				wvRel(unsafe.Pointer(c))
			}
		}()
		sig, apply, list := appLoginSync("pc", win, wvApplied)
		if apply {
			for _, c := range have { // 창의 예전 유튜브 로그인 지우고
				cm.DeleteCookie(c)
			}
			k := 0
			for _, x := range list {
				ck, err := cm.CreateCookie(x.Name, x.Value, x.Domain, x.Path)
				if err != nil || ck == nil {
					continue
				}
				ck.PutIsSecure(x.Secure)
				if x.Secure {
					ck.PutSameSite(wv2.COREWEBVIEW2_COOKIE_SAME_SITE_KIND_NONE) // 공식 플레이어는 TubeDeck 화면 안의 다른 곳(iframe)
				}
				ck.PutIsHttpOnly(x.HttpOnly)
				if x.Expires > 0 {
					ck.PutExpires(x.Expires)
				}
				if cm.AddOrUpdateCookie(ck) == nil {
					k++
				}
				wvRel(unsafe.Pointer(ck))
			}
			if sig == "" {
				logf("PC 창: 유튜브 로그인 지움 (TubeDeck 로그아웃 또는 '로그인 정보 함께 보내기' 꺼짐)")
			} else {
				logf("PC 창: TubeDeck 유튜브 로그인 %d개를 창에 넣음", k)
			}
		}
		wvSetApplied(sig)
	}
	if err := cm.GetCookies("https://www.youtube.com/", wvCookiesCOM); err != nil {
		wvCookieBusy = false
		wvCookiesHandler.cb = nil
		wvRel(unsafe.Pointer(cm))
	}
}

// 15초마다 (창이 하나라도 있으면)
func wvCookieWatch() {
	for {
		time.Sleep(15 * time.Second)
		wvCall(func() {
			for _, w := range wvWins {
				if w.kind != "ov" && w.ready() {
					wvLoginSync(w)
					return
				}
			}
		})
	}
}
