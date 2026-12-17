//go:build windows

package main

// 연결 창: Edge(없으면 Chrome)의 '앱 창'으로 주소창 없이 띄움. 이미 열려 있으면 앞으로

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	awEnumWindows = inU32.NewProc("EnumWindows")
	awGetClass    = inU32.NewProc("GetClassNameW")
	awGetText     = inU32.NewProc("GetWindowTextW")
	awVisible     = inU32.NewProc("IsWindowVisible")
	awShow        = inU32.NewProc("ShowWindow")
	awSetPos      = inU32.NewProc("SetWindowPos")
	awGetFg       = inU32.NewProc("GetForegroundWindow")
	awGetPid      = inU32.NewProc("GetWindowThreadProcessId")
	awAttach      = inU32.NewProc("AttachThreadInput")
	awBringTop    = inU32.NewProc("BringWindowToTop")
	awSetFg       = inU32.NewProc("SetForegroundWindow")
	awCurThread   = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
	awWorkArea    = inU32.NewProc("SystemParametersInfoW")
	awDpiAwareCtx = inU32.NewProc("SetProcessDpiAwarenessContext")
	awFound       uintptr
	awWant        string
	awMu          sync.Mutex
	awCB          uintptr
	awCBOnce      sync.Once
)

func findAppBrowser() string {
	var c []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" {
			c = append(c, filepath.Join(d, "Microsoft", "Edge", "Application", "msedge.exe"))
		}
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" {
			c = append(c, filepath.Join(d, "Google", "Chrome", "Application", "chrome.exe"))
		}
	}
	for _, p := range c {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// 이 PC 화면(작업 표시줄 제외)과 배율에 맞춘 창 크기·위치 (Edge에는 배율 적용 전 단위로)
func windowArgs(maxW, maxH int) []string {
	if awDpiAwareCtx.Find() == nil {
		awDpiAwareCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	}
	var r struct{ L, T, R, B int32 }
	awWorkArea.Call(0x0030 /*SPI_GETWORKAREA*/, 0, uintptr(unsafe.Pointer(&r)), 0)
	dpi := 96
	if pGetDpiSystem.Find() == nil {
		if d, _, _ := pGetDpiSystem.Call(); d >= 96 && d <= 960 {
			dpi = int(d)
		}
	}
	W, H := int(r.R-r.L)*96/dpi, int(r.B-r.T)*96/dpi
	if W < 320 || H < 320 {
		return []string{fmt.Sprintf("--window-size=%d,%d", maxW, maxH)}
	}
	w, h := min(maxW, W*90/100), min(maxH, H*90/100)
	x, y := int(r.L)*96/dpi+(W-w)/2, int(r.T)*96/dpi+(H-h)/2
	logf("화면 %dx%d (배율 %d%%) → 창 %dx%d", W, H, dpi*100/96, w, h)
	return []string{fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--window-position=%d,%d", x, y)}
}

func openUI(url string) {
	if b := findAppBrowser(); b != "" {
		args := append([]string{
			"--app=" + url,
			"--user-data-dir=" + filepath.Join(appDir, "window"),
			"--no-first-run", "--no-default-browser-check",
			// 창을 닫으면 Edge도 완전히 끝나게 (뒤에 남아 있으면 다음에 열 때 그 Edge가 창을 띄우는데,
			// 앞으로 나올 권한이 없어 작업 표시줄에서 깜박이기만 하고 내용도 그려지지 않음)
			"--disable-sync", "--no-service-autorun", "--disable-background-mode",
			// 다른 창 뒤에서 열려도 화면을 그리도록 (빈 창으로 보이다가 클릭해야 그려지는 문제)
			"--disable-features=Translate,CalculateNativeWinOcclusion,msEdgeSidebarV2,msImplicitSignin",
			"--disable-backgrounding-occluded-windows",
			"--disk-cache-size=52428800", // 창 캐시는 50MB까지만
		}, windowArgs(1040, 680)...)
		allowFg()
		cmd := exec.Command(b, args...)
		if cmd.Start() == nil {
			go cmd.Wait()
			go func() { // 창이 뜨면 한 번 앞으로 끌어옴
				for i := 0; i < 25; i++ {
					time.Sleep(300 * time.Millisecond)
					if bringWindowFront(appTitle) {
						return
					}
				}
			}()
			return
		}
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.Start()
}

func winText(h uintptr) string {
	var buf [256]uint16
	n, _, _ := awGetText.Call(h, uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf[:n])
}

func winClass(h uintptr) string {
	var buf [128]uint16
	n, _, _ := awGetClass.Call(h, uintptr(unsafe.Pointer(&buf[0])), 128)
	return syscall.UTF16ToString(buf[:n])
}

// 제목에 title이 든 Edge/Chrome 창을 앞으로 (없으면 false)
func bringWindowFront(title string) bool {
	awCBOnce.Do(func() {
		awCB = syscall.NewCallback(func(h, _ uintptr) uintptr {
			if v, _, _ := awVisible.Call(h); v == 0 {
				return 1
			}
			if winClass(h) == "Chrome_WidgetWin_1" && strings.Contains(winText(h), awWant) {
				awFound = h
				return 0
			}
			return 1
		})
	})
	awMu.Lock()
	awWant, awFound = title, 0
	awEnumWindows.Call(awCB, 0)
	h := awFound
	awMu.Unlock()
	if h == 0 {
		return false
	}
	awShow.Call(h, 9 /*SW_RESTORE*/)
	awSetPos.Call(h, ^uintptr(0) /*TOPMOST*/, 0, 0, 0, 0, 0x2|0x1|0x40)
	fg, _, _ := awGetFg.Call()
	var pid uint32
	ft, _, _ := awGetPid.Call(fg, uintptr(unsafe.Pointer(&pid)))
	me, _, _ := awCurThread.Call()
	if ft != 0 && ft != me {
		awAttach.Call(me, ft, 1)
		awBringTop.Call(h)
		awSetFg.Call(h)
		awAttach.Call(me, ft, 0)
	} else {
		awBringTop.Call(h)
		awSetFg.Call(h)
	}
	time.Sleep(300 * time.Millisecond)
	awSetPos.Call(h, ^uintptr(1) /*NOTOPMOST*/, 0, 0, 0, 0, 0x2|0x1|0x10)
	return true
}
