//go:build windows

package main

// 내 음악: Windows 기본 파일·폴더 고르기 창 (플레이어 창에 붙여 맨 앞에), 탐색기에서 보기, CP949 글자

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type dlgOpenFileName struct {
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

type dlgBrowseInfo struct {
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
	dComdlg      = syscall.NewLazyDLL("comdlg32.dll")
	dGetOpenName = dComdlg.NewProc("GetOpenFileNameW")
	dOle32       = syscall.NewLazyDLL("ole32.dll")
	dCoInit      = dOle32.NewProc("CoInitializeEx")
	dCoUninit    = dOle32.NewProc("CoUninitialize")
	dCoFree      = dOle32.NewProc("CoTaskMemFree")
	dShell32     = syscall.NewLazyDLL("shell32.dll")
	dBrowse      = dShell32.NewProc("SHBrowseForFolderW")
	dPathFromIDL = dShell32.NewProc("SHGetPathFromIDListW")
	dSendMessage = user32.NewProc("SendMessageW")
	dGetPid      = user32.NewProc("GetWindowThreadProcessId")
	dGetFg       = user32.NewProc("GetForegroundWindow")
	dAttach      = user32.NewProc("AttachThreadInput")
	dBringTop    = user32.NewProc("BringWindowToTop")
	dCurThread   = kernel32.NewProc("GetCurrentThreadId")
	dMB2WC       = kernel32.NewProc("MultiByteToWideChar")
	dBrowseCB    uintptr
	dBrowseOnce  sync.Once
	dMu          sync.Mutex
)

func dlgMainWindow() uintptr {
	for _, h := range topWindows() {
		if wclass(h) == "Chrome_WidgetWin_1" && isVisible(h) && strings.Contains(wtext(h), mainTitleMarker) && !strings.Contains(wtext(h), miniTitleMarker) {
			return h
		}
	}
	return 0
}

func dlgFront(h uintptr) {
	if isIconic(h) { // 최소화돼 있으면 원래 크기로
		showWindow(h, swRestore)
	}
	fg, _, _ := dGetFg.Call()
	var pid uint32
	ft, _, _ := dGetPid.Call(fg, uintptr(unsafe.Pointer(&pid)))
	me, _, _ := dCurThread.Call()
	if ft != 0 && ft != me {
		dAttach.Call(me, ft, 1)
		dBringTop.Call(h)
		pSetForegroundWindow.Call(h)
		dAttach.Call(me, ft, 0)
	} else {
		dBringTop.Call(h)
		pSetForegroundWindow.Call(h)
	}
}

// STA 스레드에서 대화 상자 실행 + 뜨자마자 맨 앞으로
func onDlgThread(f func(owner uintptr)) {
	dMu.Lock()
	defer dMu.Unlock()
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		dCoInit.Call(0, 0x2)
		defer dCoUninit.Call()
		owner := dlgMainWindow()
		stop := make(chan struct{})
		go func() {
			me := uint32(os.Getpid())
			for i := 0; i < 60; i++ {
				select {
				case <-stop:
					return
				case <-time.After(120 * time.Millisecond):
				}
				for _, h := range topWindows() {
					if wclass(h) != "#32770" || !isVisible(h) {
						continue
					}
					var pid uint32
					dGetPid.Call(h, uintptr(unsafe.Pointer(&pid)))
					if pid == me {
						dlgFront(h)
						return
					}
				}
			}
		}()
		f(owner)
		close(stop)
		close(done)
	}()
	<-done
}

func dlgU16(s string) *uint16 {
	if s == "" {
		return nil
	}
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

const musicPattern = "*.mp3;*.m4a;*.m4b;*.aac;*.flac;*.ogg;*.oga;*.opus;*.wav;*.weba;*.wma;*.ape;*.aiff;*.aif;*.dsf;*.dff;*.ac3;*.mka;*.wv;*.tta;*.mpc;*.amr"

func pickMusicFiles() []string {
	var out []string
	onDlgThread(func(owner uintptr) {
		var filt []uint16
		for _, s := range []string{"음악 파일", musicPattern, "모든 파일", "*.*"} {
			filt = append(filt, syscall.StringToUTF16(s)...)
		}
		filt = append(filt, 0)
		buf := make([]uint16, 65536)
		home, _ := os.UserHomeDir()
		ofn := dlgOpenFileName{hwndOwner: owner, lpstrFilter: &filt[0], nFilterIndex: 1, lpstrFile: &buf[0], nMaxFile: uint32(len(buf)),
			lpstrInitialDir: dlgU16(filepath.Join(home, "Music")), lpstrTitle: dlgU16("내 음악에 추가할 파일"),
			Flags: 0x80000 | 0x200 | 0x1000 | 0x800 | 0x4 | 0x8}
		ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
		r, _, _ := dGetOpenName.Call(uintptr(unsafe.Pointer(&ofn)))
		runtime.KeepAlive(&ofn)
		runtime.KeepAlive(filt)
		if r == 0 {
			return
		}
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

func pickMusicFolder() (string, bool) {
	dBrowseOnce.Do(func() {
		dBrowseCB = syscall.NewCallback(func(hwnd, msg, lp, data uintptr) uintptr {
			if msg == 1 && data != 0 {
				dSendMessage.Call(hwnd, 0x467, 1, data)
			}
			return 0
		})
	})
	var res string
	onDlgThread(func(owner uintptr) {
		name := make([]uint16, 260)
		home, _ := os.UserHomeDir()
		ip := dlgU16(filepath.Join(home, "Music"))
		bi := dlgBrowseInfo{hwndOwner: owner, pszDisplayName: &name[0], lpszTitle: dlgU16("내 음악에 추가할 폴더 (하위 폴더 포함)"), ulFlags: 0x1 | 0x40 | 0x10, lpfn: dBrowseCB, lParam: uintptr(unsafe.Pointer(ip))}
		pidl, _, _ := dBrowse.Call(uintptr(unsafe.Pointer(&bi)))
		runtime.KeepAlive(ip)
		runtime.KeepAlive(&bi)
		if pidl == 0 {
			return
		}
		defer dCoFree.Call(pidl)
		path := make([]uint16, 1024)
		if r, _, _ := dPathFromIDL.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r != 0 {
			res = syscall.UTF16ToString(path)
		}
	})
	return res, res != ""
}

func revealFile(path string) {
	cmd := exec.Command("explorer.exe", "/select,"+path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob, CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
}

// CP949(EUC-KR) → 글자 (옛 MP3 태그)
func decodeCP949(b []byte) (string, bool) {
	if len(b) == 0 {
		return "", true
	}
	n, _, _ := dMB2WC.Call(949, 0x8 /*MB_ERR_INVALID_CHARS*/, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return "", false
	}
	u := make([]uint16, n)
	dMB2WC.Call(949, 0x8, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&u[0])), n)
	return syscall.UTF16ToString(u), true
}
