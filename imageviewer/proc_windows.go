//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	createNoWindow          = 0x08000000
	createBreakawayFromJob  = 0x01000000
	jobLimitKillOnJobClose  = 0x00002000
	jobLimitBreakawayOK     = 0x00000800
	jobObjectExtendedLimits = 9
)

var (
	k32             = syscall.NewLazyDLL("kernel32.dll")
	u32             = syscall.NewLazyDLL("user32.dll")
	adv             = syscall.NewLazyDLL("advapi32.dll")
	pEnumWindows    = u32.NewProc("EnumWindows")
	pIsVisible      = u32.NewProc("IsWindowVisible")
	pGetClass       = u32.NewProc("GetClassNameW")
	pGetText        = u32.NewProc("GetWindowTextW")
	pGetPid         = u32.NewProc("GetWindowThreadProcessId")
	pShowWindow     = u32.NewProc("ShowWindow")
	pSetWindowPos   = u32.NewProc("SetWindowPos")
	pSetForeground  = u32.NewProc("SetForegroundWindow")
	pBringToTop     = u32.NewProc("BringWindowToTop")
	pGetForeground  = u32.NewProc("GetForegroundWindow")
	pAttachInput    = u32.NewProc("AttachThreadInput")
	pSetActive      = u32.NewProc("SetActiveWindow")
	pSysParamInfo   = u32.NewProc("SystemParametersInfoW")
	pPostMessage    = u32.NewProc("PostMessageW")
	pGetCurThreadID = k32.NewProc("GetCurrentThreadId")
	pRegGetValue    = adv.NewProc("RegGetValueW")
	pRegSetKeyValue = adv.NewProc("RegSetKeyValueW")
	pRegDeleteValue = adv.NewProc("RegDeleteKeyValueW")
	pShortPath      = k32.NewProc("GetShortPathNameW")
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

type ioCounters struct {
	ReadOperationCount, WriteOperationCount, OtherOperationCount uint64
	ReadTransferCount, WriteTransferCount, OtherTransferCount    uint64
}
type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}
type jobExtLimit struct {
	Basic                 jobBasicLimit
	IO                    ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// 이 프로그램이 끝나면 하위 프로세스(PowerShell·ffmpeg)도 함께 끝나게
func setupProcessJob() {
	h, _, _ := k32.NewProc("CreateJobObjectW").Call(0, 0)
	if h == 0 {
		return
	}
	var info jobExtLimit
	info.Basic.LimitFlags = jobLimitKillOnJobClose | jobLimitBreakawayOK
	k32.NewProc("SetInformationJobObject").Call(h, jobObjectExtendedLimits, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	cur, _, _ := k32.NewProc("GetCurrentProcess").Call()
	k32.NewProc("AssignProcessToJobObject").Call(h, cur)
}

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
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func browserArgs(profile string) []string {
	return []string{
		"--user-data-dir=" + filepath.Join(appDir, profile),
		"--no-first-run", "--no-default-browser-check",
		"--disable-features=Translate,msEdgeSidebarV2,msImplicitSignin,msEdgeShopping,CalculateNativeWinOcclusion",
		"--disable-sync", "--no-service-autorun", "--disable-background-mode",
		// 다른 창 뒤에서 열리거나 앞으로 못 나와도 화면을 그리도록 (빈 창으로 남는 문제)
		"--disable-backgrounding-occluded-windows",
		"--disk-cache-size=104857600", // 창 캐시는 100MB까지만
		"--autoplay-policy=no-user-gesture-required",
	}
}

func launchAppWindow(url, profile string, extra ...string) *exec.Cmd {
	b := findAppBrowser()
	if b == "" {
		return nil
	}
	args := append([]string{"--app=" + url}, browserArgs(profile)...)
	args = append(args, extra...)
	cmd := exec.Command(b, args...)
	if err := cmd.Start(); err != nil {
		return nil
	}
	go cmd.Wait()
	return cmd
}

func openUI(url string) {
	var extra []string
	// 처음 한 번만 화면에 맞는 크기로 (그다음부터는 Edge가 마지막 창 크기를 기억)
	if !fileExists(filepath.Join(appDir, "window")) {
		extra = mainWindowArgs(1600, 1000)
	}
	if launchAppWindow(url, "window", extra...) != nil {
		return
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	cmd.Start()
}

func mainWindowArgs(maxW, maxH int) []string {
	var wa struct{ L, T, R, B int32 }
	pSysParamInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0)
	dpi := 96
	if p := u32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d >= 96 && d <= 960 {
			dpi = int(d)
		}
	}
	W, H := int(wa.R-wa.L)*96/dpi, int(wa.B-wa.T)*96/dpi
	if W < 320 || H < 320 {
		return []string{fmt.Sprintf("--window-size=%d,%d", maxW, maxH)}
	}
	w, h := min(maxW, W*90/100), min(maxH, H*90/100)
	x, y := int(wa.L)*96/dpi+(W-w)/2, int(wa.T)*96/dpi+(H-h)/2
	return []string{fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--window-position=%d,%d", x, y)}
}

// ---- 창 찾기·앞으로 ----

var (
	findWant  func(title string) bool
	findPid   uint32
	findFound []uintptr
	findCB    = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		c := syscall.UTF16ToString(cls)
		if c != "Chrome_WidgetWin_1" && c != "CabinetWClass" && c != "#32770" {
			return 1
		}
		if findPid != 0 {
			var pid uint32
			pGetPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid != findPid {
				return 1
			}
		}
		txt := make([]uint16, 512)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 512)
		if t := syscall.UTF16ToString(txt); findWant(c + "|" + t) {
			findFound = append(findFound, hwnd)
		}
		return 1
	})
	findMu sync.Mutex
)

func findWindows(want func(classAndTitle string) bool) []uintptr {
	return findWindowsOf(0, want)
}

func findWindowsOf(pid uint32, want func(classAndTitle string) bool) []uintptr {
	findMu.Lock()
	defer findMu.Unlock()
	findWant, findPid, findFound = want, pid, nil
	pEnumWindows.Call(findCB, 0)
	findPid = 0
	return findFound
}

func isMainTitle(ct string) bool {
	if !strings.HasPrefix(ct, "Chrome_WidgetWin_1|") {
		return false
	}
	t := strings.TrimPrefix(ct, "Chrome_WidgetWin_1|")
	return t == appName || strings.HasSuffix(t, " - "+appName)
}

func bringWindowFront(h uintptr) {
	const swRestore, swpNoMove, swpNoSize, swpShow = 9, 0x2, 0x1, 0x40
	if r, _, _ := u32.NewProc("IsIconic").Call(h); r != 0 {
		pShowWindow.Call(h, swRestore)
	}
	pSetWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, swpNoMove|swpNoSize|swpShow)
	fg, _, _ := pGetForeground.Call()
	var fgPid uint32
	fgThread, _, _ := pGetPid.Call(fg, uintptr(unsafe.Pointer(&fgPid)))
	me, _, _ := pGetCurThreadID.Call()
	if fgThread != 0 && fgThread != me {
		pAttachInput.Call(me, fgThread, 1)
		pBringToTop.Call(h)
		pSetForeground.Call(h)
		pSetActive.Call(h)
		pAttachInput.Call(me, fgThread, 0)
	} else {
		pBringToTop.Call(h)
		pSetForeground.Call(h)
	}
	time.Sleep(300 * time.Millisecond)
	pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, swpNoMove|swpNoSize|0x10) // 맨 앞 고정은 풀기
}

func bringMainWindowFront() {
	go func() {
		for i := 0; i < 10; i++ {
			if ws := findWindows(isMainTitle); len(ws) > 0 {
				bringWindowFront(ws[0])
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
}

// ---- 미니 창 ----

func launchMiniWindow(url string) {
	var wa struct{ L, T, R, B int32 }
	pSysParamInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0)
	dpi := 96
	if p := u32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d >= 96 && d <= 960 {
			dpi = int(d)
		}
	}
	w, h := 420, 320
	x := int(wa.R)*96/dpi - w - 24
	y := int(wa.B)*96/dpi - h - 24
	launchAppWindow(url, "window", fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--window-position=%d,%d", x, y))
	setMiniTopmost(true)
}

func setMiniTopmost(on bool) {
	go func() {
		for i := 0; i < 30; i++ {
			ws := findWindows(func(ct string) bool { return strings.HasPrefix(ct, "Chrome_WidgetWin_1|"+appName+" 미니") })
			if len(ws) > 0 {
				ins := ^uintptr(1)
				if on {
					ins = ^uintptr(0)
				}
				for _, h := range ws {
					pSetWindowPos.Call(h, ins, 0, 0, 0, 0, 0x2|0x1|0x10)
				}
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}()
}

// ---- 화면 보호기 창 ----

func launchSaverWindow(url string) *exec.Cmd {
	b := findAppBrowser()
	if b == "" {
		return nil
	}
	args := append([]string{"--app=" + url, "--start-fullscreen", "--kiosk", "--edge-kiosk-type=fullscreen"}, browserArgs("saver")...)
	cmd := exec.Command(b, args...)
	if err := cmd.Start(); err != nil {
		return nil
	}
	go cmd.Wait()
	go func() { // 다른 창보다 위로
		for i := 0; i < 40; i++ {
			ws := findWindows(func(ct string) bool { return strings.HasPrefix(ct, "Chrome_WidgetWin_1|"+appName+" 화면 보호기") })
			if len(ws) > 0 {
				for _, h := range ws {
					bringWindowFront(h)
					pSetWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x2|0x1|0x40)
				}
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}()
	return cmd
}

func killTree(pid int) {
	cmd := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
	hideWindow(cmd)
	cmd.Run()
}

// ---- 레지스트리 (현재 사용자) ----

const hkcu = 0x80000001

func regGet(sub, name string) (string, bool) {
	ps, _ := syscall.UTF16PtrFromString(sub)
	pn, _ := syscall.UTF16PtrFromString(name)
	buf := make([]uint16, 1024)
	n := uint32(len(buf) * 2)
	r, _, _ := pRegGetValue.Call(hkcu, uintptr(unsafe.Pointer(ps)), uintptr(unsafe.Pointer(pn)), 0x2|0x4 /*REG_SZ|EXPAND_SZ*/, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func regSet(sub, name, val string) error {
	ps, _ := syscall.UTF16PtrFromString(sub)
	pn, _ := syscall.UTF16PtrFromString(name)
	v, _ := syscall.UTF16FromString(val)
	r, _, _ := pRegSetKeyValue.Call(hkcu, uintptr(unsafe.Pointer(ps)), uintptr(unsafe.Pointer(pn)), 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	if r != 0 {
		return fmt.Errorf("레지스트리에 쓰지 못했습니다 (%d)", r)
	}
	return nil
}

func regDel(sub, name string) {
	ps, _ := syscall.UTF16PtrFromString(sub)
	pn, _ := syscall.UTF16PtrFromString(name)
	pRegDeleteValue.Call(hkcu, uintptr(unsafe.Pointer(ps)), uintptr(unsafe.Pointer(pn)))
}

func shortPath(p string) string {
	in, _ := syscall.UTF16PtrFromString(p)
	buf := make([]uint16, 1024)
	if n, _, _ := pShortPath.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), 1024); n > 0 && n < 1024 {
		return syscall.UTF16ToString(buf[:n])
	}
	return p
}

// ---- 바탕 화면 배경 ----

var wallStyles = map[string][2]string{"fill": {"10", "0"}, "fit": {"6", "0"}, "stretch": {"2", "0"}, "center": {"0", "0"}, "tile": {"0", "1"}, "span": {"22", "0"}}

func setWallpaperSingle(path, style string) error {
	st, ok := wallStyles[style]
	if !ok {
		st = wallStyles["fill"]
	}
	regSet(`Control Panel\Desktop`, "WallpaperStyle", st[0])
	regSet(`Control Panel\Desktop`, "TileWallpaper", st[1])
	p, _ := syscall.UTF16PtrFromString(path)
	r, _, err := pSysParamInfo.Call(0x0014 /*SPI_SETDESKWALLPAPER*/, 0, uintptr(unsafe.Pointer(p)), 0x1|0x2)
	if r == 0 {
		return fmt.Errorf("배경을 바꾸지 못했습니다: %v", err)
	}
	logf("배경 화면: %s (%s)", path, style)
	return nil
}

const wallSlideCS = `using System; using System.Runtime.InteropServices;
public static class MivWall {
  [ComImport, Guid("B92B56A9-8B55-4E14-9A89-0199BBB6F93B"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IDesktopWallpaper {
    void SetWallpaper([MarshalAs(UnmanagedType.LPWStr)] string monitorID, [MarshalAs(UnmanagedType.LPWStr)] string wallpaper);
    IntPtr GetWallpaper([MarshalAs(UnmanagedType.LPWStr)] string monitorID);
    IntPtr GetMonitorDevicePathAt(uint monitorIndex);
    uint GetMonitorDevicePathCount();
    void GetMonitorRECT([MarshalAs(UnmanagedType.LPWStr)] string monitorID, out long r1, out long r2);
    void SetBackgroundColor(uint color);
    uint GetBackgroundColor();
    void SetPosition(int position);
    int GetPosition();
    void SetSlideshow(IntPtr items);
    IntPtr GetSlideshow();
    void SetSlideshowOptions(int options, uint slideshowTick);
  }
  [ComImport, Guid("C2CF3110-460E-4fc1-B9D0-8A1C0C9CC4BD")] class DesktopWallpaperClass {}
  [DllImport("shell32.dll", CharSet=CharSet.Unicode, PreserveSig=false)]
  static extern void SHCreateItemFromParsingName(string path, IntPtr pbc, ref Guid riid, out IntPtr item);
  [DllImport("shell32.dll", PreserveSig=false)]
  static extern void SHCreateShellItemArrayFromShellItem(IntPtr item, ref Guid riid, out IntPtr arr);
  public static void Slideshow(string folder, uint ms, bool shuffle, int pos) {
    var w = (IDesktopWallpaper)new DesktopWallpaperClass();
    Guid iidItem = new Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe");
    Guid iidArr = new Guid("b63ea76d-1f85-456f-a19c-48159efa858b");
    IntPtr item, arr;
    SHCreateItemFromParsingName(folder, IntPtr.Zero, ref iidItem, out item);
    SHCreateShellItemArrayFromShellItem(item, ref iidArr, out arr);
    w.SetPosition(pos);
    w.SetSlideshow(arr);
    w.SetSlideshowOptions(shuffle ? 1 : 0, ms);
    Marshal.Release(arr); Marshal.Release(item);
  }
}`

func setWallpaperSlideshow(folder, style string, minutes int, shuffle bool) error {
	pos := map[string]int{"center": 0, "tile": 1, "stretch": 2, "fit": 3, "fill": 4, "span": 5}[style]
	if style == "" {
		pos = 4
	}
	if minutes < 1 {
		minutes = 10
	}
	sh := "$false"
	if shuffle {
		sh = "$true"
	}
	ps := "Add-Type -TypeDefinition @'\n" + wallSlideCS + "\n'@\n[MivWall]::Slideshow('" + strings.ReplaceAll(folder, "'", "''") + "', " +
		strconv.Itoa(minutes*60000) + ", " + sh + ", " + strconv.Itoa(pos) + ")"
	sp := filepath.Join(appDir, "wallslide.ps1")
	os.WriteFile(sp, append([]byte("\xef\xbb\xbf"), ps...), 0644)
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass", "-File", sp)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("슬라이드쇼 배경을 설정하지 못했습니다: %v %s", err, strings.TrimSpace(string(out)))
	}
	logf("배경 슬라이드쇼: %s (%d분)", folder, minutes)
	return nil
}

// ---- 화면 보호기 등록 ----

func enableScreenSaver(scr string, timeoutSec int) error {
	if timeoutSec < 60 {
		timeoutSec = 600
	}
	if err := regSet(`Control Panel\Desktop`, "SCRNSAVE.EXE", shortPath(scr)); err != nil {
		return err
	}
	regSet(`Control Panel\Desktop`, "ScreenSaveActive", "1")
	regSet(`Control Panel\Desktop`, "ScreenSaveTimeOut", strconv.Itoa(timeoutSec))
	pSysParamInfo.Call(0x000F /*SPI_SETSCREENSAVETIMEOUT*/, uintptr(timeoutSec), 0, 0x1|0x2)
	pSysParamInfo.Call(0x0011 /*SPI_SETSCREENSAVEACTIVE*/, 1, 0, 0x1|0x2)
	return nil
}

func disableScreenSaver() error {
	if ours, _ := screenSaverState(); ours {
		regDel(`Control Panel\Desktop`, "SCRNSAVE.EXE")
		regSet(`Control Panel\Desktop`, "ScreenSaveActive", "0")
		pSysParamInfo.Call(0x0011, 0, 0, 0x1|0x2)
	}
	return nil
}

func screenSaverState() (bool, int) {
	v, _ := regGet(`Control Panel\Desktop`, "SCRNSAVE.EXE")
	t, _ := regGet(`Control Panel\Desktop`, "ScreenSaveTimeOut")
	n, _ := strconv.Atoi(t)
	l := strings.ToLower(v)
	return strings.Contains(l, "mineimageviewer") || strings.Contains(l, strings.ToLower(shortPath(saverScrPath()))), n
}

func openScreenSaverSettings() {
	cmd := exec.Command("control", "desk.cpl,,@screensaver")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	cmd.Start()
}

func openDefaultAppsSettings() {
	for _, u := range []string{"ms-settings:defaultapps?registeredAppMachine=" + appName, "ms-settings:defaultapps"} {
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
		if cmd.Start() == nil {
			return
		}
	}
}

func openURL(u string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	cmd.Start()
}

func setRunAtLogin(on bool) {
	const key = `Software\Microsoft\Windows\CurrentVersion\Run`
	if on {
		exe, _ := os.Executable()
		regSet(key, appName, `"`+exe+`" --tray`)
	} else {
		regDel(key, appName)
	}
}

// ---- 파일 ----

var pSHFileOp = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

func recycleFile(path string) error {
	type shFileOp struct {
		hwnd    uintptr
		wFunc   uint32
		pFrom   *uint16
		pTo     *uint16
		fFlags  uint16
		aborted int32
		nameMap uintptr
		title   *uint16
	}
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0)
	op := shFileOp{wFunc: 3, pFrom: &from[0], fFlags: 0x4 | 0x10 | 0x40 | 0x400}
	r, _, _ := pSHFileOp.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.aborted != 0 {
		return fmt.Errorf("휴지통으로 보내지 못했습니다 (코드 %d)", r)
	}
	return nil
}

func revealFile(path string) {
	cmd := exec.Command("explorer.exe", "/select,"+path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob, CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
	name := filepath.Base(filepath.Dir(path))
	go func() {
		for i := 0; i < 30; i++ {
			time.Sleep(150 * time.Millisecond)
			ws := findWindows(func(ct string) bool {
				t := strings.TrimPrefix(ct, "CabinetWClass|")
				return strings.HasPrefix(ct, "CabinetWClass|") && (strings.EqualFold(t, name) || strings.HasPrefix(strings.ToLower(t), strings.ToLower(name)+" "))
			})
			if len(ws) > 0 {
				bringWindowFront(ws[0])
				return
			}
		}
	}()
}

func openWithDialog(path string) {
	cmd := exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob, CmdLine: `rundll32.exe shell32.dll,OpenAs_RunDLL ` + path}
	cmd.Start()
}

func isHiddenEntry(fi os.FileInfo) bool {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
	}
	return false
}

// ---- Windows 파일 고르기 창 (Windows 기본 대화 상자, 이 프로그램 창에 붙여 맨 앞에 뜨게) ----

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	Flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	FlagsEx           uint32
}

type browseInfo struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

var (
	comdlg        = syscall.NewLazyDLL("comdlg32.dll")
	pGetOpenName  = comdlg.NewProc("GetOpenFileNameW")
	pGetSaveName  = comdlg.NewProc("GetSaveFileNameW")
	pDlgErr       = comdlg.NewProc("CommDlgExtendedError")
	ole32         = syscall.NewLazyDLL("ole32.dll")
	pCoInit       = ole32.NewProc("CoInitializeEx")
	pCoUninit     = ole32.NewProc("CoUninitialize")
	pCoFree       = ole32.NewProc("CoTaskMemFree")
	pBrowseFolder = syscall.NewLazyDLL("shell32.dll").NewProc("SHBrowseForFolderW")
	pPathFromIDL  = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetPathFromIDListW")
	pSendMessage  = u32.NewProc("SendMessageW")
	browseCB      uintptr
	browseCBOnce  sync.Once
	dialogMu      sync.Mutex
)

// 대화 상자는 한 번에 하나, STA 스레드에서
func onDialogThread(f func(owner uintptr)) {
	dialogMu.Lock()
	defer dialogMu.Unlock()
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pCoInit.Call(0, 0x2) // COINIT_APARTMENTTHREADED
		defer pCoUninit.Call()
		var owner uintptr
		if ws := findWindows(isMainTitle); len(ws) > 0 {
			owner = ws[0]
		}
		// 대화 상자가 다른 창 뒤에 숨지 않게: 뜨자마자 맨 앞으로
		stop := make(chan struct{})
		go func() {
			me := uint32(os.Getpid())
			for i := 0; i < 60; i++ {
				select {
				case <-stop:
					return
				case <-time.After(120 * time.Millisecond):
				}
				if ws := findWindowsOf(me, func(ct string) bool { return strings.HasPrefix(ct, "#32770|") }); len(ws) > 0 {
					var r struct{ L, T, R, B int32 }
					u32.NewProc("GetWindowRect").Call(ws[0], uintptr(unsafe.Pointer(&r)))
					logf("대화 상자 %x 위치 %v", ws[0], r)
					bringWindowFront(ws[0])
					return
				}
			}
			logf("대화 상자를 찾지 못했습니다")
		}()
		f(owner)
		close(stop)
		close(done)
	}()
	<-done
}

func dlgFilter(pairs ...string) *uint16 {
	var u []uint16
	for _, p := range pairs {
		u = append(u, syscall.StringToUTF16(p)...) // 끝에 NUL 포함
	}
	u = append(u, 0)
	return &u[0]
}

func u16(s string) *uint16 {
	if s == "" {
		return nil
	}
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

const imgPattern = "*.jpg;*.jpeg;*.jpe;*.jfif;*.png;*.gif;*.webp;*.avif;*.bmp;*.ico;*.svg;*.tif;*.tiff;*.heic;*.heif;*.hif;*.psd;*.tga;*.jxl;*.qoi;*.dng;*.cr2;*.cr3;*.nef;*.nrw;*.arw;*.orf;*.rw2;*.raf;*.pef;*.srw"

func pickImageFiles(initial string) []string {
	var out []string
	onDialogThread(func(owner uintptr) {
		buf := make([]uint16, 65536)
		ofn := openFileName{hwndOwner: owner, lpstrFilter: dlgFilter("사진", imgPattern, "모든 파일", "*.*"), nFilterIndex: 1,
			lpstrFile: &buf[0], nMaxFile: uint32(len(buf)), lpstrInitialDir: u16(initial), lpstrTitle: u16("사진 열기"),
			Flags: 0x80000 | 0x200 | 0x1000 | 0x800 | 0x4 | 0x8} // EXPLORER|ALLOWMULTISELECT|FILEMUSTEXIST|PATHMUSTEXIST|HIDEREADONLY|NOCHANGEDIR
		ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
		r, _, _ := pGetOpenName.Call(uintptr(unsafe.Pointer(&ofn)))
		runtime.KeepAlive(&ofn)
		if r == 0 {
			if e, _, _ := pDlgErr.Call(); e != 0 {
				logf("파일 열기 창 오류 %x", e)
			}
			return
		}
		// "폴더\0파일1\0파일2\0\0" 또는 "전체 경로\0\0"
		var parts []string
		st := 0
		for i := 0; i < len(buf); i++ {
			if buf[i] == 0 {
				if i == st {
					break
				}
				parts = append(parts, syscall.UTF16ToString(buf[st:i]))
				st = i + 1
			}
		}
		if len(parts) == 1 {
			out = parts
		} else if len(parts) > 1 {
			for _, f := range parts[1:] {
				out = append(out, filepath.Join(parts[0], f))
			}
		}
	})
	return out
}

func pickSaveFile(initial, ext string) (string, bool) {
	names := map[string][2]string{"jpg": {"JPG 사진", "*.jpg;*.jpeg"}, "png": {"PNG 그림", "*.png"}, "webp": {"WebP", "*.webp"}, "avif": {"AVIF", "*.avif"},
		"bmp": {"BMP", "*.bmp"}, "gif": {"GIF", "*.gif"}, "tiff": {"TIFF", "*.tif;*.tiff"}, "ico": {"아이콘", "*.ico"}}
	f, ok := names[ext]
	if !ok {
		f = [2]string{"모든 파일", "*.*"}
	}
	var res string
	onDialogThread(func(owner uintptr) {
		buf := make([]uint16, 4096)
		copy(buf, syscall.StringToUTF16(filepath.Base(initial)))
		de := strings.TrimPrefix(strings.ToLower(filepath.Ext(initial)), ".")
		ofn := openFileName{hwndOwner: owner, lpstrFilter: dlgFilter(f[0], f[1], "모든 파일", "*.*"), nFilterIndex: 1,
			lpstrFile: &buf[0], nMaxFile: uint32(len(buf)), lpstrInitialDir: u16(filepath.Dir(initial)), lpstrTitle: u16("다른 이름으로 저장"),
			lpstrDefExt: u16(de), Flags: 0x80000 | 0x800 | 0x4 | 0x8}
		ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
		r, _, _ := pGetSaveName.Call(uintptr(unsafe.Pointer(&ofn)))
		runtime.KeepAlive(&ofn)
		if r != 0 {
			res = syscall.UTF16ToString(buf)
		}
	})
	return res, res != ""
}

func pickFolder(title, initial string) (string, bool) {
	browseCBOnce.Do(func() {
		browseCB = syscall.NewCallback(func(hwnd, msg, lp, data uintptr) uintptr {
			if msg == 1 && data != 0 { // BFFM_INITIALIZED → 처음 고른 폴더
				pSendMessage.Call(hwnd, 0x467 /*BFFM_SETSELECTIONW*/, 1, data)
			}
			return 0
		})
	})
	var res string
	onDialogThread(func(owner uintptr) {
		name := make([]uint16, 260)
		bi := browseInfo{hwndOwner: owner, pszDisplayName: &name[0], lpszTitle: u16(title), ulFlags: 0x1 | 0x40 | 0x10, lpfn: browseCB}
		ip := u16(initial)
		if ip != nil {
			bi.lParam = uintptr(unsafe.Pointer(ip))
		}
		pidl, _, _ := pBrowseFolder.Call(uintptr(unsafe.Pointer(&bi)))
		runtime.KeepAlive(ip)
		runtime.KeepAlive(&bi)
		runtime.KeepAlive(name)
		if pidl == 0 {
			return
		}
		defer pCoFree.Call(pidl)
		path := make([]uint16, 1024)
		if r, _, _ := pPathFromIDL.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r != 0 {
			res = syscall.UTF16ToString(path)
		}
	})
	return res, res != ""
}

// ---- 클립보드의 그림 읽기 ----

var (
	pOpenClip    = u32.NewProc("OpenClipboard")
	pCloseClip   = u32.NewProc("CloseClipboard")
	pGetClipData = u32.NewProc("GetClipboardData")
	pClipAvail   = u32.NewProc("IsClipboardFormatAvailable")
	pRegClipFmt  = u32.NewProc("RegisterClipboardFormatW")
	pClipSeq     = u32.NewProc("GetClipboardSequenceNumber")
	pGlobalLock  = k32.NewProc("GlobalLock")
	pGlobalUnl   = k32.NewProc("GlobalUnlock")
	pGlobalSize  = k32.NewProc("GlobalSize")
)

func clipFormatPNG() uintptr {
	n, _ := syscall.UTF16PtrFromString("PNG")
	r, _, _ := pRegClipFmt.Call(uintptr(unsafe.Pointer(n)))
	return r
}

func clipHasImage() bool {
	if r, _, _ := pClipAvail.Call(15); r != 0 { // 파일을 복사한 것(CF_HDROP)은 제외
		return false
	}
	for _, f := range []uintptr{clipFormatPNG(), 8, 17, 2} {
		if r, _, _ := pClipAvail.Call(f); r != 0 {
			return true
		}
	}
	return false
}

func clipSeq() uint32 { r, _, _ := pClipSeq.Call(); return uint32(r) }

func readClipboardImage() ([]byte, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ok := false
	for i := 0; i < 20; i++ {
		if r, _, _ := pOpenClip.Call(0); r != 0 {
			ok = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ok {
		return nil, fmt.Errorf("클립보드를 열 수 없습니다")
	}
	defer pCloseClip.Call()
	get := func(f uintptr) []byte {
		if r, _, _ := pClipAvail.Call(f); r == 0 {
			return nil
		}
		h, _, _ := pGetClipData.Call(f)
		if h == 0 {
			return nil
		}
		p, _, _ := pGlobalLock.Call(h)
		if p == 0 {
			return nil
		}
		defer pGlobalUnl.Call(h)
		n, _, _ := pGlobalSize.Call(h)
		return append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(p)), n)...)
	}
	if b := get(clipFormatPNG()); len(b) > 8 && string(b[1:4]) == "PNG" {
		return b, nil
	}
	for _, f := range []uintptr{17, 8} {
		if b := get(f); b != nil {
			return dibToPNG(b)
		}
	}
	return nil, fmt.Errorf("클립보드에 그림이 없습니다")
}

// 이 프로그램 전용 Edge 프로필로 떠 있는 Edge를 모두 끝냄 (멈춰서 빈 창만 띄우는 경우를 풀기 위해)
func killProfileBrowsers(profile string) {
	dir := strings.ReplaceAll(filepath.Join(appDir, profile), "'", "''")
	ps := `Get-CimInstance Win32_Process -Filter "Name='msedge.exe' OR Name='chrome.exe'" | Where-Object { $_.CommandLine -and $_.CommandLine.Contains('` + dir + `') } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	hideWindow(cmd)
	cmd.Run()
}
