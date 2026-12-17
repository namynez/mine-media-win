//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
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
	if launchAppWindow(url, mainWindowArgs(1280, 860)...) {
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

// 기본 브라우저로 주소 열기 (이 프로그램이 꺼져도 브라우저는 그대로)
func openExternal(u string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
	if err := cmd.Start(); err != nil {
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
		return cmd.Start()
	}
	return nil
}

// 다른 프로그램(TubeDeck)을 이 프로그램과 상관없이 실행 (이 프로그램이 꺼져도 계속 실행)
func launchDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob | 0x00000200} // + 새 프로세스 그룹
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
