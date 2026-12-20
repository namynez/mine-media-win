//go:build windows

package main

// PC 설정의 Windows 쪽: 상주 PowerShell(pc.ps1), 키·창·잠금·전원·화면 배치·작업 표시줄·바탕 화면 아이콘·마우스·키보드·고대비·휴지통·디스크,
// netsh·tzutil·powercfg·rasdial (출력은 콘솔 코드 페이지 → 유니코드로 풀어 한글 이름이 깨지지 않게)

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

var (
	pcU32 = syscall.NewLazyDLL("user32.dll")
	pcK32 = syscall.NewLazyDLL("kernel32.dll")
	pcAdv = syscall.NewLazyDLL("advapi32.dll")
	pcSh  = syscall.NewLazyDLL("shell32.dll")
	pcPwr = syscall.NewLazyDLL("powrprof.dll")
	pcDwm = syscall.NewLazyDLL("dwmapi.dll")

	pSendInput     = pcU32.NewProc("SendInput")
	pEnumWindows   = pcU32.NewProc("EnumWindows")
	pIsVisible     = pcU32.NewProc("IsWindowVisible")
	pGetTextW      = pcU32.NewProc("GetWindowTextW")
	pGetTextLenW   = pcU32.NewProc("GetWindowTextLengthW")
	pGetWinPid     = pcU32.NewProc("GetWindowThreadProcessId")
	pGetWinLong    = pcU32.NewProc("GetWindowLongPtrW")
	pGetOwner      = pcU32.NewProc("GetWindow")
	pShowWindow    = pcU32.NewProc("ShowWindow")
	pIsIconic      = pcU32.NewProc("IsIconic")
	pIsZoomed      = pcU32.NewProc("IsZoomed")
	pSetFg         = pcU32.NewProc("SetForegroundWindow")
	pGetFg         = pcU32.NewProc("GetForegroundWindow")
	pSetWinPos     = pcU32.NewProc("SetWindowPos")
	pGetWinRect    = pcU32.NewProc("GetWindowRect")
	pMonFromWin    = pcU32.NewProc("MonitorFromWindow")
	pGetMonInfo    = pcU32.NewProc("GetMonitorInfoW")
	pEnumMonitors  = pcU32.NewProc("EnumDisplayMonitors")
	pPostMsg       = pcU32.NewProc("PostMessageW")
	pSendMsgTO     = pcU32.NewProc("SendMessageTimeoutW")
	pLockWS        = pcU32.NewProc("LockWorkStation")
	pFindWin       = pcU32.NewProc("FindWindowW")
	pFindWinEx     = pcU32.NewProc("FindWindowExW")
	pSPI           = pcU32.NewProc("SystemParametersInfoW")
	pSwapBtn       = pcU32.NewProc("SwapMouseButton")
	pSetDispCfg    = pcU32.NewProc("SetDisplayConfig")
	pSetThreadDpi  = pcU32.NewProc("SetThreadDpiAwarenessContext")
	pAllowSetFg    = pcU32.NewProc("AllowSetForegroundWindow")
	pOpenProc      = pcK32.NewProc("OpenProcess")
	pCloseHandle   = pcK32.NewProc("CloseHandle")
	pQueryImage    = pcK32.NewProc("QueryFullProcessImageNameW")
	pMB2WC         = pcK32.NewProc("MultiByteToWideChar")
	pGetOEMCP      = pcK32.NewProc("GetOEMCP")
	pGetDisk       = pcK32.NewProc("GetDiskFreeSpaceExW")
	pGetDrives     = pcK32.NewProc("GetLogicalDrives")
	pGetDriveType  = pcK32.NewProc("GetDriveTypeW")
	pRegOpenKey    = pcAdv.NewProc("RegOpenKeyExW")
	pRegCreateKey  = pcAdv.NewProc("RegCreateKeyExW")
	pRegQueryValue = pcAdv.NewProc("RegQueryValueExW")
	pRegSetValue   = pcAdv.NewProc("RegSetValueExW")
	pRegCloseKey   = pcAdv.NewProc("RegCloseKey")
	pAppBarMsg     = pcSh.NewProc("SHAppBarMessage")
	pEmptyRecycle  = pcSh.NewProc("SHEmptyRecycleBinW")
	pQueryRecycle  = pcSh.NewProc("SHQueryRecycleBinW")
	pChangeNotify  = pcSh.NewProc("SHChangeNotify")
	pSuspend       = pcPwr.NewProc("SetSuspendState")
	pDwmGetAttr    = pcDwm.NewProc("DwmGetWindowAttribute")
)

// ---------------- 상주 PowerShell ----------------

var psHost struct {
	sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

// pc.ps1 + 줄 읽기 고리를 파일로 써서 -File 로 (표준 입력 '-Command -' 는 여러 줄 처리가 불안정)
func psStart() error {
	h := sha1.Sum([]byte(pcScript))
	path := filepath.Join(dataDir(), "pc-host-"+hex.EncodeToString(h[:4])+".ps1")
	if _, err := os.Stat(path); err != nil {
		os.MkdirAll(dataDir(), 0755)
		body := "\ufeff" + pcScript + "\nwhile ($null -ne ($l = [Console]::In.ReadLine())) { if ($l) { PcMain $l } }\n"
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			return err
		}
	}
	c := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", path)
	hideCmd(c)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("PowerShell 을 켜지 못했어요: %v", err)
	}
	psHost.cmd, psHost.in, psHost.out = c, in, bufio.NewReaderSize(out, 1<<20)
	return nil
}

func psKill() {
	if psHost.cmd != nil && psHost.cmd.Process != nil {
		psHost.cmd.Process.Kill()
		psHost.cmd.Wait()
	}
	psHost.cmd, psHost.in, psHost.out = nil, nil, nil
}

// pc.ps1 의 Pc-<fn> 을 부름 → r (JSON 을 풀어 둔 값)
func psCall(fn string, args any, timeout time.Duration) (any, error) {
	psHost.Lock()
	defer psHost.Unlock()
	for try := 0; try < 2; try++ {
		if psHost.cmd == nil {
			if err := psStart(); err != nil {
				return nil, err
			}
		}
		req, _ := json.Marshal(map[string]any{"fn": fn, "a": args})
		line := base64.StdEncoding.EncodeToString(req) + "\n"
		if _, err := io.WriteString(psHost.in, line); err != nil {
			psKill()
			continue
		}
		type res struct {
			v   any
			err error
		}
		ch := make(chan res, 1)
		rd := psHost.out
		go func() {
			for {
				l, err := rd.ReadString('\n')
				if err != nil {
					ch <- res{nil, errors.New("PowerShell 이 끝났어요")}
					return
				}
				l = strings.TrimSpace(l)
				if !strings.HasPrefix(l, "@@PC@@") {
					continue
				}
				b, err := base64.StdEncoding.DecodeString(l[6:])
				if err != nil {
					ch <- res{nil, err}
					return
				}
				var r struct {
					OK    bool   `json:"ok"`
					R     any    `json:"r"`
					Error string `json:"error"`
				}
				json.Unmarshal(b, &r)
				if !r.OK {
					ch <- res{nil, errors.New(r.Error)}
					return
				}
				ch <- res{r.R, nil}
				return
			}
		}()
		select {
		case r := <-ch:
			if r.err != nil && r.err.Error() == "PowerShell 이 끝났어요" && try == 0 {
				psKill()
				continue
			}
			return r.v, r.err
		case <-time.After(timeout):
			psKill() // 멈춘 PowerShell 은 버리고 다음에 새로
			return nil, fmt.Errorf("시간이 너무 걸려 그만뒀어요 (%d초)", int(timeout.Seconds()))
		}
	}
	return nil, errors.New("PowerShell 을 쓸 수 없어요")
}

// ---------------- 키 누르기 ----------------

type kbIn struct {
	Type  uint32
	_     uint32
	Vk    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
	_     [8]byte
}

var pcKeyNames = map[string]uint16{
	"enter": 0x0D, "esc": 0x1B, "tab": 0x09, "space": 0x20, "backspace": 0x08, "delete": 0x2E, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pagedown": 0x22, "up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27, "f4": 0x73,
	"ctrl": 0x11, "alt": 0x12, "shift": 0x10, "win": 0x5B, "volumeup": 0xAF, "volumedown": 0xAE, "volumemute": 0xAD,
}

func pcKeys(spec string) error {
	for _, one := range strings.Split(spec, ", ") {
		var vks []uint16
		for _, p := range strings.Split(one, "+") {
			k := strings.ToLower(strings.TrimSpace(p))
			if v, ok := pcKeyNames[k]; ok {
				vks = append(vks, v)
			} else if len(k) == 1 {
				vks = append(vks, uint16(strings.ToUpper(k)[0]))
			} else if k != "" {
				return fmt.Errorf("모르는 키: %s", p)
			}
		}
		ext := func(v uint16) uint32 {
			switch v {
			case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2E, 0x5B:
				return 1
			}
			return 0
		}
		var in []kbIn
		for _, v := range vks {
			in = append(in, kbIn{Type: 1, Vk: v, Flags: ext(v)})
		}
		for i := len(vks) - 1; i >= 0; i-- {
			in = append(in, kbIn{Type: 1, Vk: vks[i], Flags: 2 | ext(vks[i])})
		}
		if len(in) > 0 {
			n, _, e := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
			if int(n) != len(in) {
				return fmt.Errorf("키를 보내지 못했어요 (%v)", e)
			}
		}
		time.Sleep(80 * time.Millisecond)
	}
	return nil
}

// ---------------- 창 ----------------

type winInfo struct {
	h     uintptr
	Title string `json:"title"`
	App   string `json:"app"`
	Pid   int    `json:"pid"`
	Min   bool   `json:"minimized,omitempty"`
	Max   bool   `json:"maximized,omitempty"`
	Other bool   `json:"other_desktop,omitempty"` // 다른 가상 화면에 있음
}

func procName(pid uint32) string {
	h, _, _ := pOpenProc.Call(0x1000, 0, uintptr(pid)) // QUERY_LIMITED_INFORMATION
	if h == 0 {
		return ""
	}
	defer pCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := pQueryImage.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(syscall.UTF16ToString(buf[:n])), ".exe")
}

var winListCB uintptr
var winListMu sync.Mutex
var winListOut []winInfo

func pcWindows() []winInfo {
	winListMu.Lock()
	defer winListMu.Unlock()
	if winListCB == 0 {
		winListCB = syscall.NewCallback(func(h, _ uintptr) uintptr {
			if v, _, _ := pIsVisible.Call(h); v == 0 {
				return 1
			}
			if o, _, _ := pGetOwner.Call(h, 4); o != 0 { // GW_OWNER: 딸린 창은 뺌
				return 1
			}
			ex, _, _ := pGetWinLong.Call(h, ^uintptr(19)) // GWL_EXSTYLE (-20)
			if ex&0x80 != 0 {                             // TOOLWINDOW
				return 1
			}
			n, _, _ := pGetTextLenW.Call(h)
			if n == 0 {
				return 1
			}
			buf := make([]uint16, n+1)
			pGetTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
			var pid uint32
			pGetWinPid.Call(h, uintptr(unsafe.Pointer(&pid)))
			var cloaked uint32
			pDwmGetAttr.Call(h, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
			title := syscall.UTF16ToString(buf)
			if title == "Program Manager" || title == "Windows 입력 환경" || title == "Windows Input Experience" {
				return 1
			}
			mi, _, _ := pIsIconic.Call(h)
			mx, _, _ := pIsZoomed.Call(h)
			winListOut = append(winListOut, winInfo{h: h, Title: title, App: procName(pid), Pid: int(pid), Min: mi != 0, Max: mx != 0, Other: cloaked != 0})
			return 1
		})
	}
	winListOut = nil
	pEnumWindows.Call(winListCB, 0)
	return winListOut
}

// 제목·앱 이름으로 (지금 화면에 있는 것 먼저)
func pcFindWindow(q string) (winInfo, error) {
	q = strings.ToLower(strings.ReplaceAll(q, " ", ""))
	ws := pcWindows()
	if q == "" || q == "지금" || q == "이" || q == "현재" {
		fg, _, _ := pGetFg.Call()
		for _, w := range ws {
			if w.h == fg {
				return w, nil
			}
		}
		return winInfo{}, errors.New("앞에 있는 창이 없어요")
	}
	for _, pass := range []int{0, 1} {
		for _, w := range ws {
			if pass == 0 && w.Other {
				continue
			}
			t, a := strings.ToLower(strings.ReplaceAll(w.Title, " ", "")), strings.ToLower(w.App)
			if strings.Contains(t, q) || strings.Contains(a, q) {
				return w, nil
			}
		}
	}
	return winInfo{}, fmt.Errorf("'%s' 창을 찾지 못했어요", q)
}

type rect32 struct{ L, T, R, B int32 }
type monInfoW struct {
	Size      uint32
	Mon, Work rect32
	Flags     uint32
}

func dpiAware() func() {
	runtime.LockOSThread()
	old, _, _ := pSetThreadDpi.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	return func() {
		if old != 0 {
			pSetThreadDpi.Call(old)
		}
		runtime.UnlockOSThread()
	}
}

func monitors() []monInfoW {
	var out []monInfoW
	cb := syscall.NewCallback(func(hm, _, _, _ uintptr) uintptr {
		mi := monInfoW{Size: uint32(unsafe.Sizeof(monInfoW{}))}
		pGetMonInfo.Call(hm, uintptr(unsafe.Pointer(&mi)))
		out = append(out, mi)
		return 1
	})
	pEnumMonitors.Call(0, 0, cb, 0)
	return out
}

func fgActivate(h uintptr) {
	pAllowSetFg.Call(^uintptr(0))
	pcKeys("alt") // Windows 가 앞으로 가져오기를 막지 않게 (Alt 를 한 번 누름)
	if mi, _, _ := pIsIconic.Call(h); mi != 0 {
		pShowWindow.Call(h, 9)
	}
	pSetFg.Call(h)
}

func pcWindowAct(w winInfo, act string) error {
	h := w.h
	switch act {
	case "focus":
		fgActivate(h)
	case "minimize":
		pShowWindow.Call(h, 6)
	case "maximize":
		pShowWindow.Call(h, 3)
		pSetFg.Call(h)
	case "restore":
		pShowWindow.Call(h, 9)
	case "left", "right", "top", "bottom", "next_monitor":
		done := dpiAware()
		defer done()
		hm, _, _ := pMonFromWin.Call(h, 2)
		mi := monInfoW{Size: uint32(unsafe.Sizeof(monInfoW{}))}
		pGetMonInfo.Call(hm, uintptr(unsafe.Pointer(&mi)))
		wa := mi.Work
		if act == "next_monitor" {
			ms := monitors()
			if len(ms) < 2 {
				return errors.New("모니터가 하나뿐이에요")
			}
			idx := 0
			for i, m := range ms {
				if m.Mon == mi.Mon {
					idx = i
				}
			}
			nw := ms[(idx+1)%len(ms)].Work
			wasMax := w.Max
			pShowWindow.Call(h, 9)
			var r rect32
			pGetWinRect.Call(h, uintptr(unsafe.Pointer(&r)))
			fx := float64(r.L-wa.L) / float64(wa.R-wa.L)
			fy := float64(r.T-wa.T) / float64(wa.B-wa.T)
			ww := min(r.R-r.L, nw.R-nw.L)
			hh := min(r.B-r.T, nw.B-nw.T)
			x := nw.L + int32(fx*float64(nw.R-nw.L))
			y := nw.T + int32(fy*float64(nw.B-nw.T))
			x, y = min(x, nw.R-ww), min(y, nw.B-hh)
			pSetWinPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), 0x4|0x10)
			if wasMax {
				pShowWindow.Call(h, 3)
			}
			return nil
		}
		pShowWindow.Call(h, 9)
		x, y, ww, hh := wa.L, wa.T, wa.R-wa.L, wa.B-wa.T
		switch act {
		case "left":
			ww /= 2
		case "right":
			ww /= 2
			x += ww
		case "top":
			hh /= 2
		case "bottom":
			hh /= 2
			y += hh
		}
		pSetWinPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), 0x4|0x40)
		pSetFg.Call(h)
	case "close":
		pPostMsg.Call(h, 0x10, 0, 0) // WM_CLOSE: 저장할지 묻는 것은 그 앱이
	case "kill":
		p, err := os.FindProcess(w.Pid)
		if err != nil {
			return err
		}
		return p.Kill()
	default:
		return fmt.Errorf("모르는 action: %s", act)
	}
	return nil
}

// ---------------- 전원·잠금·화면 ----------------

func pcLock() error {
	if r, _, e := pLockWS.Call(); r == 0 {
		return e
	}
	return nil
}

func pcMonitorOff() {
	pPostMsg.Call(0xFFFF, 0x0112, 0xF170, 2) // HWND_BROADCAST, WM_SYSCOMMAND, SC_MONITORPOWER, 끄기
}

func pcSuspend(hibernate bool) error {
	h := uintptr(0)
	if hibernate {
		h = 1
	}
	if r, _, e := pSuspend.Call(h, 0, 0); r == 0 {
		return e
	}
	return nil
}

func pcRun(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	hideCmd(c)
	out, err := c.CombinedOutput()
	return oemString(out), err
}

// 콘솔 프로그램 출력(콘솔 코드 페이지) → 유니코드
func oemString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if json.Valid(b) || isUTF8(b) {
		return string(b)
	}
	cp, _, _ := pGetOEMCP.Call()
	n, _, _ := pMB2WC.Call(cp, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return string(b)
	}
	w := make([]uint16, n)
	pMB2WC.Call(cp, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&w[0])), n)
	return syscall.UTF16ToString(w)
}

func isUTF8(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return strings.ToValidUTF8(string(b), "\uFFFD") == string(b) && !strings.ContainsRune(string(b), '\uFFFD')
		}
	}
	return true
}

func pcTopology(mode string) error {
	f := map[string]uintptr{"internal": 1, "clone": 2, "extend": 4, "external": 8}[mode]
	if f == 0 {
		return errors.New("mode: extend·clone·internal·external")
	}
	if r, _, _ := pSetDispCfg.Call(0, 0, 0, 0, 0x80|f); r != 0 {
		return fmt.Errorf("화면 배치를 바꾸지 못했어요 (%d)", r)
	}
	return nil
}

// ---------------- 레지스트리 (내 계정 HKCU) ----------------

const hkcu = 0x80000001

func regDword(path, name string) (uint32, bool) {
	var h uintptr
	p, _ := syscall.UTF16PtrFromString(path)
	if r, _, _ := pRegOpenKey.Call(hkcu, uintptr(unsafe.Pointer(p)), 0, 0x20019, uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0, false
	}
	defer pRegCloseKey.Call(h)
	n, _ := syscall.UTF16PtrFromString(name)
	var v, sz uint32 = 0, 4
	if r, _, _ := pRegQueryValue.Call(h, uintptr(unsafe.Pointer(n)), 0, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&sz))); r != 0 {
		return 0, false
	}
	return v, true
}

func regSetDword(path, name string, v uint32) error {
	var h uintptr
	p, _ := syscall.UTF16PtrFromString(path)
	if r, _, _ := pRegCreateKey.Call(hkcu, uintptr(unsafe.Pointer(p)), 0, 0, 0, 0xF003F, 0, uintptr(unsafe.Pointer(&h)), 0); r != 0 {
		return fmt.Errorf("설정을 열지 못했어요 (%d)", r)
	}
	defer pRegCloseKey.Call(h)
	n, _ := syscall.UTF16PtrFromString(name)
	if r, _, _ := pRegSetValue.Call(h, uintptr(unsafe.Pointer(n)), 0, 4, uintptr(unsafe.Pointer(&v)), 4); r != 0 {
		return fmt.Errorf("설정을 바꾸지 못했어요 (%d)", r)
	}
	return nil
}

// 바뀐 설정을 열린 앱들에 알림 ("ImmersiveColorSet" 은 다크 모드)
func broadcastSetting(area string) {
	a, _ := syscall.UTF16PtrFromString(area)
	var res uintptr
	pSendMsgTO.Call(0xFFFF, 0x001A, 0, uintptr(unsafe.Pointer(a)), 2, 1000, uintptr(unsafe.Pointer(&res)))
}

func shellRefresh() { pChangeNotify.Call(0x08000000, 0, 0, 0) } // SHCNE_ASSOCCHANGED

// ---------------- 작업 표시줄·바탕 화면 아이콘 ----------------

type appBarData struct {
	Size   uint32
	_      uint32
	Hwnd   uintptr
	CbMsg  uint32
	Edge   uint32
	Rc     rect32
	LParam uintptr
}

func taskbarAutohide(set int) bool {
	cls, _ := syscall.UTF16PtrFromString("Shell_TrayWnd")
	tw, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(cls)), 0)
	d := appBarData{Size: uint32(unsafe.Sizeof(appBarData{})), Hwnd: tw}
	st, _, _ := pAppBarMsg.Call(4, uintptr(unsafe.Pointer(&d))) // ABM_GETSTATE
	if set >= 0 {
		v := st &^ 1
		if set == 1 {
			v |= 1
		}
		d.LParam = v
		pAppBarMsg.Call(10, uintptr(unsafe.Pointer(&d))) // ABM_SETSTATE
		st = v
	}
	return st&1 != 0
}

func desktopDefView() uintptr {
	cls := func(s string) uintptr { p, _ := syscall.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }
	pm, _, _ := pFindWin.Call(cls("Progman"), 0)
	dv, _, _ := pFindWinEx.Call(pm, 0, cls("SHELLDLL_DefView"), 0)
	for w := uintptr(0); dv == 0; {
		w, _, _ = pFindWinEx.Call(0, w, cls("WorkerW"), 0)
		if w == 0 {
			break
		}
		dv, _, _ = pFindWinEx.Call(w, 0, cls("SHELLDLL_DefView"), 0)
	}
	return dv
}

func desktopIcons(set int) (bool, error) {
	dv := desktopDefView()
	if dv == 0 {
		return false, errors.New("바탕 화면을 찾지 못했어요")
	}
	cls, _ := syscall.UTF16PtrFromString("SysListView32")
	lv, _, _ := pFindWinEx.Call(dv, 0, uintptr(unsafe.Pointer(cls)), 0)
	vis, _, _ := pIsVisible.Call(lv)
	on := vis != 0
	if set >= 0 && (set == 1) != on {
		var res uintptr
		pSendMsgTO.Call(dv, 0x0111, 0x7402, 0, 2, 2000, uintptr(unsafe.Pointer(&res))) // '바탕 화면 아이콘 표시' 바꾸기
		time.Sleep(200 * time.Millisecond)
		vis, _, _ = pIsVisible.Call(lv)
		on = vis != 0
	}
	return on, nil
}

// ---------------- 마우스·키보드·고대비 ----------------

func spiGetInt(action uint32) int {
	var v int32
	pSPI.Call(uintptr(action), 0, uintptr(unsafe.Pointer(&v)), 0)
	return int(v)
}

func spiSet(action uint32, ui, pv uintptr) error {
	if r, _, e := pSPI.Call(uintptr(action), ui, pv, 3); r == 0 { // UPDATEINIFILE|SENDCHANGE
		return e
	}
	return nil
}

func mouseSpeed(set int) (int, error) {
	if set > 0 {
		if err := spiSet(0x71, 0, uintptr(min(20, max(1, set)))); err != nil {
			return 0, err
		}
	}
	return spiGetInt(0x70), nil
}

func mouseSwap(set int) bool {
	if set >= 0 {
		pSwapBtn.Call(uintptr(set))
		spiSet(0x21, uintptr(set), 0) // 다시 켜도 그대로
	}
	r, _, _ := pcU32.NewProc("GetSystemMetrics").Call(23) // SM_SWAPBUTTON
	return r != 0
}

func keyboardRepeat(speed, delay int) (int, int, error) {
	if speed >= 0 {
		if err := spiSet(0x0B, uintptr(min(31, speed)), 0); err != nil {
			return 0, 0, err
		}
	}
	if delay >= 0 {
		if err := spiSet(0x17, uintptr(min(3, delay)), 0); err != nil {
			return 0, 0, err
		}
	}
	return spiGetInt(0x0A), spiGetInt(0x16), nil
}

type highContrastW struct {
	Size   uint32
	Flags  uint32
	Scheme uintptr
}

func highContrast(set int) (bool, error) {
	hc := highContrastW{Size: uint32(unsafe.Sizeof(highContrastW{}))}
	pSPI.Call(0x42, uintptr(hc.Size), uintptr(unsafe.Pointer(&hc)), 0)
	if set >= 0 {
		if set == 1 {
			hc.Flags |= 1
		} else {
			hc.Flags &^= 1
		}
		hc.Scheme = 0
		if err := spiSet(0x43, uintptr(hc.Size), uintptr(unsafe.Pointer(&hc))); err != nil {
			return false, err
		}
	}
	return hc.Flags&1 != 0, nil
}

func screenSaverTimeout(minutes int) (int, error) {
	if minutes >= 0 {
		if err := spiSet(0x0F, uintptr(minutes*60), 0); err != nil {
			return 0, err
		}
		act := uintptr(0)
		if minutes > 0 {
			act = 1
		}
		spiSet(0x11, act, 0)
	}
	return spiGetInt(0x0E) / 60, nil
}

// ---------------- 휴지통·디스크 ----------------

type shQueryRB struct {
	Size  uint32
	_     uint32
	Bytes int64
	Items int64
}

func recycleInfo() (int64, int64) {
	q := shQueryRB{Size: uint32(unsafe.Sizeof(shQueryRB{}))}
	pQueryRecycle.Call(0, uintptr(unsafe.Pointer(&q)))
	return q.Items, q.Bytes
}

func emptyRecycle() error {
	if r, _, _ := pEmptyRecycle.Call(0, 0, 1|2|4); r != 0 && r != 0x8000FFFF {
		return fmt.Errorf("휴지통을 비우지 못했어요 (%x)", r)
	}
	return nil
}

func disks() []map[string]any {
	var out []map[string]any
	m, _, _ := pGetDrives.Call()
	for i := 0; i < 26; i++ {
		if m&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := syscall.UTF16PtrFromString(root)
		if t, _, _ := pGetDriveType.Call(uintptr(unsafe.Pointer(p))); t != 3 && t != 2 { // 고정·이동식만
			continue
		}
		var free, total, tfree uint64
		if r, _, _ := pGetDisk.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&tfree))); r == 0 || total == 0 {
			continue
		}
		out = append(out, map[string]any{"drive": root[:2], "free_gb": float64(free/(1<<27)) / 8, "total_gb": float64(total/(1<<27)) / 8})
	}
	return out
}

// 새 콘솔 창으로 (winget 설치처럼 사용자가 보고 권한 창에 답하는 일)
func startVisible(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x10 | 0x200} // CREATE_NEW_CONSOLE | NEW_PROCESS_GROUP
	return c.Start()
}

// ---------------- 이름 맞추기 (pc.go·pc_settings.go 가 부름, 다른 OS 는 pc_other.go) ----------------

func pcKeysX(s string) error                             { return pcKeys(s) }
func pcWindowsX() []winInfo                              { return pcWindows() }
func pcFindWindowX(q string) (winInfo, error)            { return pcFindWindow(q) }
func pcWindowActX(w winInfo, act string) error           { return pcWindowAct(w, act) }
func pcLockX() error                                     { return pcLock() }
func pcMonitorOffX()                                     { pcMonitorOff() }
func pcSuspendX(h bool) error                            { return pcSuspend(h) }
func pcRunX(name string, args ...string) (string, error) { return pcRun(name, args...) }
func pcTopologyX(m string) error                         { return pcTopology(m) }
func pcScreenSaverX(min int) (int, error)                { return screenSaverTimeout(min) }
func regDwordX(p, n string) (uint32, bool)               { return regDword(p, n) }
func regSetDwordX(p, n string, v uint32) error           { return regSetDword(p, n, v) }
func broadcastSettingX(a string)                         { broadcastSetting(a) }
func shellRefreshX()                                     { shellRefresh() }
func taskbarAutohideX(set int) bool                      { return taskbarAutohide(set) }
func desktopIconsX(set int) (bool, error)                { return desktopIcons(set) }
func mouseSpeedX(set int) (int, error)                   { return mouseSpeed(set) }
func mouseSwapX(set int) bool                            { return mouseSwap(set) }
func keyboardRepeatX(s, d int) (int, int, error)         { return keyboardRepeat(s, d) }
func highContrastX(set int) (bool, error)                { return highContrast(set) }
func emptyRecycleX() error                               { return emptyRecycle() }
func startVisibleX(name string, args ...string) error    { return startVisible(name, args...) }

// netsh 는 name="…" 꼴을 그대로 받아야 해서 명령 줄을 직접 만듦
func wifiConnectX(profile string) (string, error) {
	c := exec.Command("netsh")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000,
		CmdLine: `netsh wlan connect name="` + strings.ReplaceAll(profile, `"`, ``) + `"`}
	out, err := c.CombinedOutput()
	return oemString(out), err
}

// ---------------- 관리자로 실행 (Windows 권한 창은 사용자가) ----------------

type shellExecInfo struct {
	Size     uint32
	Mask     uint32
	Hwnd     uintptr
	Verb     *uint16
	File     *uint16
	Params   *uint16
	Dir      *uint16
	Show     int32
	_        int32
	InstApp  uintptr
	IDList   uintptr
	Class    *uint16
	KeyClass uintptr
	HotKey   uint32
	_        uint32
	Icon     uintptr
	Process  uintptr
}

var (
	pShellExecEx = pcSh.NewProc("ShellExecuteExW")
	pWaitObj     = pcK32.NewProc("WaitForSingleObject")
)

func runElevatedX(ps1 string, timeout time.Duration) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("powershell.exe")
	params, _ := syscall.UTF16PtrFromString(`-NoProfile -ExecutionPolicy Bypass -File "` + ps1 + `"`)
	si := shellExecInfo{Size: uint32(unsafe.Sizeof(shellExecInfo{})), Mask: 0x40 /*NOCLOSEPROCESS*/, Verb: verb, File: file, Params: params, Show: 1}
	pAllowSetFg.Call(^uintptr(0))
	if r, _, e := pShellExecEx.Call(uintptr(unsafe.Pointer(&si))); r == 0 {
		if errno, ok := e.(syscall.Errno); ok && errno == 1223 {
			return errors.New("관리자 권한을 주지 않아 하지 않았어요 (권한 창에서 '아니요')")
		}
		return fmt.Errorf("관리자 창을 열지 못했어요: %v", e)
	}
	if si.Process == 0 {
		return nil
	}
	defer pCloseHandle.Call(si.Process)
	if r, _, _ := pWaitObj.Call(si.Process, uintptr(timeout.Milliseconds())); r == 0x102 { // WAIT_TIMEOUT
		return fmt.Errorf("%d초 안에 끝나지 않았어요 (창에서 계속 하는 중일 수 있어요)", int(timeout.Seconds()))
	}
	return nil
}

func oemText(b []byte) string { return oemString(b) }
