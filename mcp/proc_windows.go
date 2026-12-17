package main

import (
	"os"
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

// 알려진 폴더 (사진·바탕 화면 등): 사용자가 옮겨 둔 위치까지
func knownFolder(kind string) string {
	ids := map[string]string{
		"pictures": "{33E28130-4E1E-4676-835A-98395C3BC3BB}", "desktop": "{B4BFCC3A-DB2C-424C-B029-7FE99A87C641}",
		"downloads": "{374DE290-123F-4565-9164-39C4925E467B}", "documents": "{FDD39AD0-238F-46AF-ADB4-6C85480369C7}",
		"videos": "{18989B1D-99B5-455B-841C-AB7C74E4DDFC}", "music": "{4BD8D571-6D19-48D3-BE97-422220080E43}",
	}
	if kind == "home" {
		return homeSub("")
	}
	id, ok := ids[kind]
	if !ok {
		return ""
	}
	var g struct {
		D1     uint32
		D2, D3 uint16
		D4     [8]byte
	}
	s, _ := syscall.UTF16PtrFromString(id)
	if r, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CLSIDFromString").Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&g))); r != 0 {
		return ""
	}
	var out *uint16
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath").Call(uintptr(unsafe.Pointer(&g)), 0, 0, uintptr(unsafe.Pointer(&out)))
	if r != 0 || out == nil {
		return ""
	}
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(out)))
	n := 0
	for p := unsafe.Pointer(out); *(*uint16)(unsafe.Add(p, n*2)) != 0 && n < 32767; n++ {
	}
	return syscall.UTF16ToString(unsafe.Slice(out, n))
}

// 콘솔 창 없이 (uv·python·nvidia-smi)
func hideCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// 따로 살아 있는 프로세스로 + 환경 변수 더해서 (AI 도우미)
func startDetachedEnv(exe, dir string, env []string, args ...string) (*exec.Cmd, error) {
	const detached, newGroup, breakaway, noWindow = 0x00000008, 0x00000200, 0x01000000, 0x08000000
	mk := func(flags uint32) *exec.Cmd {
		c := exec.Command(exe, args...)
		c.Dir = dir
		c.Env = append(os.Environ(), env...)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		return c
	}
	c := mk(newGroup | breakaway | noWindow)
	if err := c.Start(); err == nil {
		return c, nil
	}
	c = mk(newGroup | noWindow)
	return c, c.Start()
}
