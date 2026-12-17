//go:build windows

package main

// Windows 11: 오른쪽 클릭하면 바로 전체 메뉴(Windows 10 방식) — 이 사용자에게만 적용
// HKCU\Software\Classes\CLSID\{86ca1aa0-...}\InprocServer32 (기본값 빈 문자열)이 있으면 전체 메뉴

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

const wmClassicKey = `Software\Classes\CLSID\{86ca1aa0-34aa-4e8b-a509-50c905bae2a2}`

var (
	wmAdv      = syscall.NewLazyDLL("advapi32.dll")
	wmCreate   = wmAdv.NewProc("RegCreateKeyExW")
	wmOpen     = wmAdv.NewProc("RegOpenKeyExW")
	wmSetVal   = wmAdv.NewProc("RegSetValueExW")
	wmGetVal   = wmAdv.NewProc("RegGetValueW")
	wmDelTree  = wmAdv.NewProc("RegDeleteTreeW")
	wmRegClose = wmAdv.NewProc("RegCloseKey")
)

const (
	wmHKCU = 0x80000001
	wmHKLM = 0x80000002
)

func wmU16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// Windows 11(빌드 22000 이상)인지
func winMenuSupported() bool {
	var buf [32]uint16
	size := uint32(len(buf) * 2)
	r, _, _ := wmGetVal.Call(wmHKLM, uintptr(unsafe.Pointer(wmU16(`SOFTWARE\Microsoft\Windows NT\CurrentVersion`))), uintptr(unsafe.Pointer(wmU16("CurrentBuildNumber"))),
		0x2 /*RRF_RT_REG_SZ*/, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return false
	}
	n, _ := strconv.Atoi(syscall.UTF16ToString(buf[:]))
	return n >= 22000
}

func winMenuClassic() bool {
	var h uintptr
	r, _, _ := wmOpen.Call(wmHKCU, uintptr(unsafe.Pointer(wmU16(wmClassicKey+`\InprocServer32`))), 0, 0x20019 /*KEY_READ*/, uintptr(unsafe.Pointer(&h)))
	if r != 0 {
		return false
	}
	wmRegClose.Call(h)
	return true
}

// 켜기·끄기. 설치 프로그램이 다시 설치할 때 바꾸지 않도록 고른 값을 기록해 둠 (HKCU\Software\MineMedia\ClassicMenu)
func winMenuSetClassic(on bool) error {
	if on {
		var h uintptr
		if r, _, e := wmCreate.Call(wmHKCU, uintptr(unsafe.Pointer(wmU16(wmClassicKey+`\InprocServer32`))), 0, 0, 0, 0x20006 /*KEY_WRITE*/, 0, uintptr(unsafe.Pointer(&h)), 0); r != 0 {
			return e
		}
		empty := []uint16{0}
		wmSetVal.Call(h, 0, 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&empty[0])), 2)
		wmRegClose.Call(h)
	} else {
		wmDelTree.Call(wmHKCU, uintptr(unsafe.Pointer(wmU16(wmClassicKey))))
	}
	var h uintptr
	if r, _, _ := wmCreate.Call(wmHKCU, uintptr(unsafe.Pointer(wmU16(`Software\MineMedia`))), 0, 0, 0, 0x20006, 0, uintptr(unsafe.Pointer(&h)), 0); r == 0 {
		v := uint32(0)
		if on {
			v = 1
		}
		wmSetVal.Call(h, uintptr(unsafe.Pointer(wmU16("ClassicMenu"))), 0, 4 /*REG_DWORD*/, uintptr(unsafe.Pointer(&v)), 4)
		wmRegClose.Call(h)
	}
	return nil
}

// 탐색기를 다시 시작해 바로 적용 (열린 탐색기 창과 작업 표시줄이 잠깐 사라졌다가 돌아옴)
func winMenuRestartExplorer() {
	k := exec.Command("taskkill", "/F", "/IM", "explorer.exe")
	k.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	k.Run()
	time.Sleep(800 * time.Millisecond)
	exec.Command(`C:\Windows\explorer.exe`).Start()
}
