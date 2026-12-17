package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// 앱은 MCP(Claude가 켠 프로세스)와 따로 살아야 함: Claude가 MCP를 끝내도 보던 영상·음악이 꺼지지 않게
func startDetached(exe, dir string, args ...string) (*exec.Cmd, error) {
	const detached, newGroup, breakaway = 0x00000008, 0x00000200, 0x01000000
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detached | newGroup | breakaway}
	if err := cmd.Start(); err == nil {
		return cmd, nil
	}
	// 작업 개체(Job)가 빠져나가기를 허락하지 않으면 그냥 켬
	cmd = exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detached | newGroup}
	return cmd, cmd.Start()
}

func msgBox(title, text string, isErr bool) {
	u := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	flags := uintptr(0x40) // MB_ICONINFORMATION
	if isErr {
		flags = 0x10 // MB_ICONERROR
	}
	u.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags|0x10000) // MB_SETFOREGROUND
}

// 시작 메뉴에서 --register 로 켰을 때 검은 창이 남지 않게
func hideConsole() {
	k := syscall.NewLazyDLL("kernel32.dll")
	if h, _, _ := k.NewProc("GetConsoleWindow").Call(); h != 0 {
		syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow").Call(h, 0)
	}
	k.NewProc("FreeConsole").Call()
}
