//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// 창 없이 + 낮은 우선순위로 (재생 중인 영상이 끊기지 않게, 뒤에서 하는 작업용)
func hideWindowLow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | 0x00004000} // BELOW_NORMAL_PRIORITY_CLASS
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

var jobHandle uintptr // 프로그램이 끝날 때까지 열어 둠 → 닫히면 하위 프로세스(yt-dlp, 플레이어 창)도 함께 종료

// 이 프로그램이 종료되면 yt-dlp 등 하위 프로세스가 남지 않도록 Job Object에 묶음
func setupProcessJob() {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	create := k32.NewProc("CreateJobObjectW")
	setInfo := k32.NewProc("SetInformationJobObject")
	assign := k32.NewProc("AssignProcessToJobObject")
	getCur := k32.NewProc("GetCurrentProcess")

	h, _, err := create.Call(0, 0)
	if h == 0 {
		logf("CreateJobObject failed: %v", err)
		return
	}
	var info jobExtLimit
	info.Basic.LimitFlags = jobLimitKillOnJobClose | jobLimitBreakawayOK
	r, _, err := setInfo.Call(h, jobObjectExtendedLimits, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		logf("SetInformationJobObject failed: %v", err)
		return
	}
	cur, _, _ := getCur.Call()
	r, _, err = assign.Call(h, cur)
	if r == 0 {
		logf("AssignProcessToJobObject failed: %v", err)
		return
	}
	jobHandle = h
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

func openUI(url string) {
	if browserModeOn() && launchBraveWindow(url, mainWindowArgs(1440, 900)...) {
		return
	}
	if launchAppWindow(url, mainWindowArgs(1440, 900)...) {
		return
	}
	// 대체: 기본 브라우저로 열기 (프로그램 종료 시 브라우저가 같이 꺼지지 않도록 Job에서 분리)
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	if err := cmd.Start(); err != nil {
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		cmd.Start()
	}
}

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
		"--disable-features=Translate,msEdgeSidebarV2,msImplicitSignin",
		"--disable-sync", "--no-service-autorun", "--disable-background-mode",
		"--disk-cache-size=104857600", // 창 캐시는 100MB까지만 (넘으면 오래된 것부터 지움)
	}, extra...)
	cmd := exec.Command(b, args...)
	if err := cmd.Start(); err != nil {
		return false
	}
	go cmd.Wait()
	return true
}

// 브라우저 모드: 평소 쓰는 Brave 프로필로 앱 창 (사용자 결정 12-24).
// Brave 가 이미 켜져 있으면 그 Brave 에 창만 하나 더 생김 → TubeDeck 이 끝나도 사용자의 Brave 가 같이 꺼지지 않게 Job 밖으로
func launchBraveWindow(url string, extra ...string) bool {
	b := braveExe()
	if b == "" {
		return false
	}
	args := append([]string{"--app=" + url, "--no-first-run", "--no-default-browser-check"}, extra...)
	cmd := exec.Command(b, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	if err := cmd.Start(); err != nil {
		cmd = exec.Command(b, args...)
		if err := cmd.Start(); err != nil {
			logf("Brave 창을 띄우지 못함: %v", err)
			return false
		}
	}
	go cmd.Wait()
	logf("브라우저 모드: Brave 창 (%s)", b)
	return true
}

// ---- DPAPI: 로그인 쿠키를 이 PC의 이 Windows 사용자만 풀 수 있게 암호화해 저장 ----

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(d []byte) *dataBlob {
	if len(d) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{cbData: uint32(len(d)), pbData: &d[0]}
}

func (b *dataBlob) bytes() []byte {
	d := make([]byte, b.cbData)
	copy(d, unsafe.Slice(b.pbData, b.cbData))
	return d
}

var (
	crypt32       = syscall.NewLazyDLL("crypt32.dll")
	procProtect   = crypt32.NewProc("CryptProtectData")
	procUnprotect = crypt32.NewProc("CryptUnprotectData")
	procLocalFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

func protectData(d []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := procProtect.Call(uintptr(unsafe.Pointer(newBlob(d))), 0, 0, 0, 0, 0x1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), nil
}

func unprotectData(d []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := procUnprotect.Call(uintptr(unsafe.Pointer(newBlob(d))), 0, 0, 0, 0, 0x1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), nil
}

func startDetachedArgs(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob | 0x08000000}
	if err := cmd.Start(); err != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		return cmd.Start()
	}
	go cmd.Wait()
	return nil
}

func startDetached(path string) error {
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	return cmd.Start()
}

// 명령줄에 이 프로필 폴더가 들어 있는 브라우저 프로세스가 있는지 (PowerShell로 확인)
func profileProcessRunning(prof string) bool {
	name := filepath.Base(prof)
	ps := `(Get-CimInstance Win32_Process -Filter "Name='msedge.exe' OR Name='chrome.exe'" | Where-Object { $_.CommandLine -like '*` + name + `*' } | Measure-Object).Count`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != "0" && strings.TrimSpace(string(out)) != ""
}

var (
	u32              = syscall.NewLazyDLL("user32.dll")
	pEnumWindows     = u32.NewProc("EnumWindows")
	pIsVisible       = u32.NewProc("IsWindowVisible")
	pGetClass        = u32.NewProc("GetClassNameW")
	pGetText         = u32.NewProc("GetWindowTextW")
	pGetPid          = u32.NewProc("GetWindowThreadProcessId")
	pShowWindow      = u32.NewProc("ShowWindow")
	pKeybdEvent      = u32.NewProc("keybd_event")
	pSetWindowPos    = u32.NewProc("SetWindowPos")
	pSetForeground   = u32.NewProc("SetForegroundWindow")
	pBringToTop      = u32.NewProc("BringWindowToTop")
	enumLoginTarget  uint32
	enumLoginByTitle bool
	enumLoginFound   uintptr
	enumLoginCB      = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) != "Chrome_WidgetWin_1" {
			return 1
		}
		var pid uint32
		pGetPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		txt := make([]uint16, 256)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 256)
		t := syscall.UTF16ToString(txt)
		if t == "" {
			return 1
		}
		byPid := enumLoginTarget != 0 && pid == enumLoginTarget
		byTitle := enumLoginByTitle && !strings.Contains(t, "Microsoft") && !strings.Contains(t, "Edge") && !strings.Contains(t, "Chrome") && !strings.Contains(t, "TubeDeck") &&
			(strings.Contains(t, "Google") || strings.Contains(t, "로그인") || strings.Contains(t, "Sign in") || strings.Contains(t, "YouTube"))
		if byPid || byTitle {
			enumLoginFound = hwnd
			return 0
		}
		return 1
	})
)

// 로그인 창을 맨 앞으로 (로그인이 끝날 때까지 항상 위에 두어 다른 창 뒤로 숨지 않게)
var (
	pGetForeground  = u32.NewProc("GetForegroundWindow")
	pAttachInput    = u32.NewProc("AttachThreadInput")
	pSetActive      = u32.NewProc("SetActiveWindow")
	pFlash          = u32.NewProc("FlashWindow")
	pGetCurThreadID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
)

func findLoginWindow(pid int, prof string) uintptr {
	enumLoginTarget, enumLoginFound, enumLoginByTitle = uint32(pid), 0, false
	if pid != 0 {
		pEnumWindows.Call(enumLoginCB, 0)
	}
	if enumLoginFound == 0 {
		// Edge가 다른 프로세스로 넘긴 경우: 로그인 프로필을 쓰는 실제 브라우저 프로세스로 다시 찾기
		if p2 := loginBrowserPid(prof); p2 != 0 && p2 != pid {
			enumLoginTarget, enumLoginFound = uint32(p2), 0
			pEnumWindows.Call(enumLoginCB, 0)
		}
	}
	return enumLoginFound
}

func bringLoginWindowFront(pid int, prof string) bool {
	h := findLoginWindow(pid, prof)
	if h == 0 {
		return false
	}
	bringWindowFront(h)
	return true
}

// 다른 프로그램(앱 창)이 앞에 있어도 이 창을 맨 앞으로 가져오고 포커스를 줌
func bringWindowFront(h uintptr) {
	const swRestore, swpNoMove, swpNoSize, swpShow = 9, 0x2, 0x1, 0x40
	hwndTopmost := ^uintptr(0)
	pShowWindow.Call(h, swRestore)
	pSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShow)
	// 다른 프로그램이 앞에 있을 때도 포커스를 넘겨받도록 입력 스레드를 잠깐 연결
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
	pFlash.Call(h, 1)
}

// 이 프로세스가 띄운 대화 상자 창(#32770)을 찾음
var (
	dlgPid   uint32
	dlgFound uintptr
	dlgCB    = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		var pid uint32
		pGetPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != dlgPid {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) == "#32770" {
			dlgFound = hwnd
			return 0
		}
		return 1
	})
	dlgMu sync.Mutex
)

func findDialogOf(pid int) uintptr {
	dlgMu.Lock()
	defer dlgMu.Unlock()
	dlgPid, dlgFound = uint32(pid), 0
	pEnumWindows.Call(dlgCB, 0)
	return dlgFound
}

var pPostMessage = u32.NewProc("PostMessageW")

// 로그인 창에 "닫기"를 보냄 (사용자가 X를 누른 것과 같음)
func closeLoginWindow(pid int, prof string) bool {
	h := findLoginWindow(pid, prof)
	if h == 0 {
		return false
	}
	pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
	return true
}

func startOutsideJob(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
}

// 로그인 프로필을 쓰는 브라우저 본체 프로세스 ID (자식 프로세스 제외)
func loginBrowserPid(prof string) int {
	name := filepath.Base(prof)
	ps := `Get-CimInstance Win32_Process -Filter "Name='msedge.exe' OR Name='chrome.exe'" | Where-Object { $_.CommandLine -like '*` + name + `*' -and $_.CommandLine -notlike '*--type=*' } | Select-Object -First 1 -ExpandProperty ProcessId`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

func openFolder(dir string) {
	cmd := exec.Command("explorer.exe", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	cmd.Start()
	// 탐색기 창이 TubeDeck 창 뒤에 숨지 않도록 맨 앞으로
	name := filepath.Base(filepath.Clean(dir))
	go func() {
		for i := 0; i < 30; i++ {
			time.Sleep(150 * time.Millisecond)
			if h := findExplorerWindow(name); h != 0 {
				bringWindowFront(h)
				// 맨 앞 고정은 풀어 둠 (다른 창을 누르면 평소처럼 뒤로 가도록)
				time.Sleep(400 * time.Millisecond)
				pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, 0x2|0x1|0x10)
				return
			}
		}
	}()
}

var (
	expName  string
	expFound uintptr
	expCB    = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) != "CabinetWClass" {
			return 1
		}
		txt := make([]uint16, 512)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 512)
		t := syscall.UTF16ToString(txt)
		if strings.EqualFold(t, expName) || strings.HasPrefix(strings.ToLower(t), strings.ToLower(expName)+" ") || strings.EqualFold(filepath.Base(t), expName) {
			expFound = hwnd
			return 0
		}
		return 1
	})
	expMu sync.Mutex
)

func findExplorerWindow(name string) uintptr {
	expMu.Lock()
	defer expMu.Unlock()
	expName, expFound = name, 0
	pEnumWindows.Call(expCB, 0)
	return expFound
}

// 항상 위 미니 창: 같은 프로필로 작은 앱 창을 하나 더 띄움
func openMiniWindow(url string) bool {
	return launchAppWindow(url, "--window-size=520,330", "--window-position=1300,640")
}

var (
	miniWins []uintptr
	miniCB   = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) != "Chrome_WidgetWin_1" {
			return 1
		}
		txt := make([]uint16, 256)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 256)
		if strings.HasPrefix(syscall.UTF16ToString(txt), "TubeDeck 미니") {
			miniWins = append(miniWins, hwnd)
		}
		return 1
	})
	pSysParamInfo = u32.NewProc("SystemParametersInfoW")
	miniMu        sync.Mutex
)

func findMiniWindows() []uintptr {
	miniWins = nil
	pEnumWindows.Call(miniCB, 0)
	return miniWins
}

func closeMiniWindow() {
	miniMu.Lock()
	defer miniMu.Unlock()
	for _, h := range findMiniWindows() {
		pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
	}
}

// 미니 창을 '항상 위'로 (place면 화면 오른쪽 아래에 작게 놓기)
func setMiniTopmost(on, place bool) {
	go func() {
		for i := 0; i < 25; i++ {
			miniMu.Lock()
			ws := findMiniWindows()
			if len(ws) > 0 {
				ins := ^uintptr(1) // HWND_NOTOPMOST
				if on {
					ins = ^uintptr(0) // HWND_TOPMOST
				}
				flags := uintptr(0x2 | 0x1 | 0x40 | 0x10) // NOMOVE|NOSIZE|SHOWWINDOW|NOACTIVATE
				var x, y, w, h int32
				if place {
					var wa struct{ L, T, R, B int32 }
					pSysParamInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0) // SPI_GETWORKAREA
					if sw := wa.R - wa.L; sw > 0 {
						w = sw * 28 / 100
						if w < 420 {
							w = 420
						}
						h = w*9/16 + 8
						x = wa.R - w - 16
						y = wa.B - h - 16
						flags = 0x40 | 0x10
					}
				}
				for _, hw := range ws {
					r, _, err := pSetWindowPos.Call(hw, ins, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
					logf("미니 창 %x 항상 위=%v 배치=%v → %d %v", hw, on, place, r, err)
				}
				miniMu.Unlock()
				return
			}
			miniMu.Unlock()
			time.Sleep(300 * time.Millisecond)
		}
		logf("미니 창을 찾지 못했습니다")
	}()
}

// ---- 오프라인 보관 위치: 폴더 고르기 창 · 남은 공간 ----

// 윈도우 폴더 선택 창을 띄워 고른 경로를 돌려준다 (취소하면 ok=false)
func pickFolder(title, initial string) (string, bool) {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	ps := `[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$o = New-Object System.Windows.Forms.Form
$o.TopMost = $true; $o.ShowInTaskbar = $false; $o.StartPosition = 'CenterScreen'; $o.Size = New-Object System.Drawing.Size(1,1); $o.Opacity = 0
$o.Show(); $o.Activate()
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = ` + q(title) + `
$d.ShowNewFolderButton = $true
$d.SelectedPath = ` + q(initial) + `
$r = $d.ShowDialog($o)
$o.Close()
if ($r -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $d.SelectedPath }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-STA", "-Command", ps)
	hideWindow(cmd)
	var buf strings.Builder
	cmd.Stdout = &buf
	err := cmd.Start()
	if err == nil {
		// 폴더 창이 앱 창 뒤에 숨지 않도록 뜨자마자 맨 앞으로
		go func(pid int) {
			for i := 0; i < 40; i++ {
				time.Sleep(150 * time.Millisecond)
				if h := findDialogOf(pid); h != 0 {
					bringWindowFront(h)
					return
				}
			}
		}(cmd.Process.Pid)
		err = cmd.Wait()
	}
	out := []byte(buf.String())
	if err != nil {
		logf("폴더 고르기 실패: %v", err)
		return "", false
	}
	p := strings.TrimSpace(strings.TrimPrefix(string(out), "\xef\xbb\xbf"))
	return p, p != ""
}

var pDiskFree = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func diskFree(dir string) uint64 {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var free uint64
	if r, _, _ := pDiskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0); r == 0 {
		return 0
	}
	return free
}

// ---- 앱 안 폴더 고르기: 드라이브 목록 · 숨김 폴더 판별 ----
var (
	pLogicalDrives = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")
	pDriveType     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")
	pVolInfo       = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeInformationW")
)

type driveInfo struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// 드라이브마다 따로, 동시에 알아봄. 끊긴 네트워크 드라이브·빈 카드 리더는 이름·남은 공간을 묻는 데
// 몇십 초씩 멈출 수 있어서(여러 개면 몇 분), 1.5초 안에 답이 없으면 기본 이름으로 먼저 보여 줌
func listDrives() []driveInfo {
	mask, _, _ := pLogicalDrives.Call()
	type res struct {
		i int
		d driveInfo
	}
	var out []driveInfo
	ch := make(chan res, 26)
	n := 0
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		p, _ := syscall.UTF16PtrFromString(root)
		t, _, _ := pDriveType.Call(uintptr(unsafe.Pointer(p))) // 디스크를 건드리지 않아 빠름
		kind := map[uintptr]string{2: "usb", 3: "disk", 4: "net"}[t]
		if kind == "" {
			continue
		}
		base := map[string]string{"usb": "이동식 디스크", "disk": "로컬 디스크", "net": "네트워크 드라이브"}[kind]
		d := driveInfo{Path: root, Name: base + " (" + root[:2] + ")", Kind: kind}
		out = append(out, d)
		idx := len(out) - 1
		n++
		go func(d driveInfo, p *uint16) {
			label := make([]uint16, 128)
			pVolInfo.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&label[0])), 128, 0, 0, 0, 0, 0)
			var free, total uint64
			pDiskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), 0)
			if name := syscall.UTF16ToString(label); name != "" {
				d.Name = name + " (" + d.Path[:2] + ")"
			}
			d.Free, d.Total = free, total
			ch <- res{idx, d}
		}(d, p)
	}
	tm := time.After(1500 * time.Millisecond)
	for k := 0; k < n; k++ {
		select {
		case r := <-ch:
			out[r.i] = r.d
		case <-tm:
			return out
		}
	}
	return out
}

// 바탕 화면·문서 같은 폴더의 실제 위치 (OneDrive로 옮겨 둔 경우도)
var pKnownFolder = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath")
var pCoTaskMemFree = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")

func knownFolder(g syscall.GUID) string {
	var p *uint16
	if r, _, _ := pKnownFolder.Call(uintptr(unsafe.Pointer(&g)), 0, 0, uintptr(unsafe.Pointer(&p))); r != 0 || p == nil {
		return ""
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return syscall.UTF16ToString((*[1 << 15]uint16)(unsafe.Pointer(p))[:])
}

func userPlaces() [][2]string {
	g := func(a uint32, b, c uint16, d [8]byte) syscall.GUID {
		return syscall.GUID{Data1: a, Data2: b, Data3: c, Data4: d}
	}
	list := []struct {
		name string
		id   syscall.GUID
	}{
		{"바탕 화면", g(0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41})},
		{"다운로드", g(0x374DE290, 0x123F, 0x4565, [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B})},
		{"동영상", g(0x18989B1D, 0x99B5, 0x455B, [8]byte{0x84, 0x1C, 0xAB, 0x7C, 0x74, 0xE4, 0xDD, 0xFC})},
		{"문서", g(0xFDD39AD0, 0x238F, 0x46AF, [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7})},
		{"사진", g(0x33E28130, 0x4E1E, 0x4676, [8]byte{0x83, 0x5A, 0x98, 0x39, 0x5C, 0x3B, 0xC3, 0xBB})},
	}
	var out [][2]string
	for _, l := range list {
		if p := knownFolder(l.id); p != "" {
			out = append(out, [2]string{l.name, p})
		}
	}
	return out
}

func isHiddenEntry(fi os.FileInfo) bool {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
	}
	return false
}

// TubeDeck 메인 창을 맨 앞으로 (미니 창 제외)
var (
	mainWin uintptr
	mainCB  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		cls := make([]uint16, 64)
		pGetClass.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 64)
		if syscall.UTF16ToString(cls) != "Chrome_WidgetWin_1" {
			return 1
		}
		txt := make([]uint16, 512)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 512)
		t := syscall.UTF16ToString(txt)
		if strings.HasPrefix(t, "TubeDeck 미니") {
			return 1
		}
		if t == "TubeDeck" || strings.HasSuffix(t, " - TubeDeck") {
			mainWin = hwnd
			return 0
		}
		return 1
	})
	mainMu sync.Mutex
)

func bringMainWindowFront() bool {
	mainMu.Lock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	h := mainWin
	mainMu.Unlock()
	if h == 0 {
		return false
	}
	bringWindowFront(h)
	time.Sleep(500 * time.Millisecond)
	pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, 0x2|0x1|0x10) // 맨 앞 고정은 풀기
	return true
}

// 메인 창을 앞으로 가져와 F11 (Edge 앱 창의 전체 화면 켜기/끄기)
func toggleMainFullscreen() {
	mainMu.Lock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	h := mainWin
	mainMu.Unlock()
	if h == 0 {
		return
	}
	bringWindowFront(h)
	time.Sleep(250 * time.Millisecond)
	const vkF11, keyUp = 0x7A, 0x2
	pKeybdEvent.Call(vkF11, 0, 0, 0)
	pKeybdEvent.Call(vkF11, 0, keyUp, 0)
	time.Sleep(300 * time.Millisecond)
	pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, 0x2|0x1|0x10) // 맨 앞 고정은 풀기
}

// 메인 창이 최소화돼 있는지
func mainIsMinimized() bool {
	mainMu.Lock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	h := mainWin
	mainMu.Unlock()
	if h == 0 {
		return false
	}
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("IsIconic").Call(h)
	return r != 0
}

func minimizeMainWindow() {
	mainMu.Lock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	h := mainWin
	mainMu.Unlock()
	if h != 0 {
		pShowWindow.Call(h, 6) // SW_MINIMIZE
	}
}

// 이 PC 화면(작업 표시줄 제외)에 맞춘 메인 창 크기·위치 (Edge에는 배율 적용 전 단위로 넘김)
func mainWindowArgs(maxW, maxH int) []string {
	var wa struct{ L, T, R, B int32 }
	pSysParamInfo.Call(0x0030, 0, uintptr(unsafe.Pointer(&wa)), 0) // SPI_GETWORKAREA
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
	w, h := min(maxW, W*92/100), min(maxH, H*92/100)
	x, y := int(wa.L)*96/dpi+(W-w)/2, int(wa.T)*96/dpi+(H-h)/2
	logf("화면 %dx%d (dpi %d) → 창 %dx%d", W, H, dpi, w, h)
	return []string{fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--window-position=%d,%d", x, y)}
}

// ---- 내 동영상: 파일 고르기 · 휴지통 · 탐색기에서 보기 ----

// 동영상 파일 여러 개 고르기 (Windows 파일 열기 창)
func pickFiles(title string) []string {
	ps := `[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$o = New-Object System.Windows.Forms.Form
$o.TopMost = $true; $o.ShowInTaskbar = $false; $o.StartPosition = 'CenterScreen'; $o.Size = New-Object System.Drawing.Size(1,1); $o.Opacity = 0
$o.Show(); $o.Activate()
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = '` + strings.ReplaceAll(title, "'", "''") + `'
$d.Multiselect = $true
$d.Filter = '동영상|*.mp4;*.mkv;*.avi;*.wmv;*.mov;*.flv;*.webm;*.m4v;*.mpg;*.mpeg;*.ts;*.m2ts;*.mts;*.3gp;*.vob;*.asf;*.divx;*.ogv;*.rm;*.rmvb;*.f4v|모든 파일|*.*'
$r = $d.ShowDialog($o)
$o.Close()
if ($r -eq [System.Windows.Forms.DialogResult]::OK) { $d.FileNames | ForEach-Object { Write-Output $_ } }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-STA", "-Command", ps)
	hideWindow(cmd)
	var buf strings.Builder
	cmd.Stdout = &buf
	if err := cmd.Start(); err != nil {
		return nil
	}
	go func(pid int) {
		for i := 0; i < 40; i++ {
			time.Sleep(150 * time.Millisecond)
			if h := findDialogOf(pid); h != 0 {
				bringWindowFront(h)
				return
			}
		}
	}(cmd.Process.Pid)
	cmd.Wait()
	var out []string
	for _, l := range strings.Split(strings.TrimPrefix(buf.String(), "\xef\xbb\xbf"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var pSHFileOp = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// 휴지통으로 보내기 (되살릴 수 있게)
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
	const foDelete, fofSilent, fofNoConfirmation, fofAllowUndo, fofNoErrorUI = 3, 0x4, 0x10, 0x40, 0x400
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // 이중 NUL 끝
	op := shFileOp{wFunc: foDelete, pFrom: &from[0], fFlags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI}
	r, _, _ := pSHFileOp.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.aborted != 0 {
		return fmt.Errorf("휴지통으로 보내지 못했습니다 (코드 %d)", r)
	}
	return nil
}

// 탐색기에서 그 파일을 선택한 채로 열기
func revealFile(path string) {
	cmd := exec.Command("explorer.exe", "/select,"+path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob, CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
	name := filepath.Base(filepath.Dir(path))
	go func() {
		for i := 0; i < 30; i++ {
			time.Sleep(150 * time.Millisecond)
			if h := findExplorerWindow(name); h != 0 {
				bringWindowFront(h)
				time.Sleep(400 * time.Millisecond)
				pSetWindowPos.Call(h, ^uintptr(1), 0, 0, 0, 0, 0x2|0x1|0x10)
				return
			}
		}
	}()
}

// TubeDeck 메인 창이 열려 있는지
func mainWindowExists() bool {
	mainMu.Lock()
	mainWin = 0
	pEnumWindows.Call(mainCB, 0)
	h := mainWin
	mainMu.Unlock()
	return h != 0
}

// 오프라인 저장 중에 창을 닫았을 때 묻는 창: "keep"(계속 받기) | "quit"(지금 끝내기)
// TubeDeck 화면과 같은 모양의 작은 앱 창(offclose.html)으로 묻고, 못 띄우면 윈도우 기본 질문 창으로
func askOfflineClose(msg string) string {
	const title = "TubeDeck - 오프라인 저장"
	ch := offCloseWait()
	if launchAppWindow(appURL+"offclose.html", mainWindowArgs(440, 330)...) {
		var h uintptr
		for i := 0; i < 100 && h == 0; i++ { // 10초 안에 창이 뜨는지
			time.Sleep(100 * time.Millisecond)
			h = findWindowTitle(title)
		}
		if h != 0 {
			bringWindowFront(h)
			timeout := time.After(3 * time.Minute) // 3분 동안 대답이 없으면 계속 받기
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case c := <-ch:
					closeWindowTitle(title)
					return c
				case <-timeout:
					closeWindowTitle(title)
					return "keep"
				case <-tick.C:
					if findWindowTitle(title) == 0 { // 창을 X로 닫음: 받던 것을 잃지 않게 계속 받기
						select {
						case c := <-ch:
							return c
						default:
						}
						return "keep"
					}
				}
			}
		}
		logf("오프라인 저장 묻는 창이 뜨지 않아 기본 질문 창으로 물음")
	}
	if messageBoxYesNo("TubeDeck - 오프라인 저장 중", text2(msg)) {
		return "keep"
	}
	return "quit"
}

func closeWindowTitle(t string) {
	if h := findWindowTitle(t); h != 0 {
		pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
	}
}

func text2(msg string) string {
	return msg + "\n\n[예]  계속 받기 — 트레이(작업 표시줄 오른쪽)에서 계속 받고, 다 받으면 알려 드려요.\n[아니요]  지금 끝내기 — 받던 영상은 다음에 TubeDeck을 켜면 이어 받아요."
}

// 프로세스와 그 자식까지 끝냄 (yt-dlp.exe는 안에서 자식 프로세스를 띄움)
func killTree(p *os.Process) {
	if p == nil {
		return
	}
	k := exec.Command("taskkill", "/T", "/F", "/PID", fmt.Sprint(p.Pid))
	hideWindow(k)
	if err := k.Run(); err != nil {
		p.Kill()
	}
}

var (
	pMessageBox = u32.NewProc("MessageBoxW")
	titleWant   string
	titleFound  uintptr
	titleMu     sync.Mutex
	titleCB     = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := pIsVisible.Call(hwnd); v == 0 {
			return 1
		}
		txt := make([]uint16, 256)
		pGetText.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 256)
		if syscall.UTF16ToString(txt) == titleWant {
			titleFound = hwnd
			return 0
		}
		return 1
	})
)

// 제목이 꼭 맞는 보이는 창
func findWindowTitle(t string) uintptr {
	titleMu.Lock()
	defer titleMu.Unlock()
	titleWant, titleFound = t, 0
	pEnumWindows.Call(titleCB, 0)
	return titleFound
}

// 윈도우 기본 질문 창 (예=true)
func messageBoxYesNo(title, text string) bool {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(title)
	const mbYesNo, mbIconQuestion, mbTopmost, mbSetForeground, idYes = 0x4, 0x20, 0x40000, 0x10000, 6
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbYesNo|mbIconQuestion|mbTopmost|mbSetForeground)
	return r == idYes
}
