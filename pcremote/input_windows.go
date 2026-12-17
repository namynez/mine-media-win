//go:build windows

package main

// Windows 입력 넣기 (SendInput) · 전원 · 포인터 크게 보기

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	inU32           = syscall.NewLazyDLL("user32.dll")
	inPowrprof      = syscall.NewLazyDLL("powrprof.dll")
	pSendInput      = inU32.NewProc("SendInput")
	pMapVK          = inU32.NewProc("MapVirtualKeyW")
	pLockWS         = inU32.NewProc("LockWorkStation")
	pPostMsg        = inU32.NewProc("PostMessageW")
	pSetSuspend     = inPowrprof.NewProc("SetSuspendState")
	pGetCursorPos   = inU32.NewProc("GetCursorPos")
	pAsyncKey       = inU32.NewProc("GetAsyncKeyState")
	pLoadCursor     = inU32.NewProc("LoadCursorW")
	pCopyImage      = inU32.NewProc("CopyImage")
	pSetSysCursor   = inU32.NewProc("SetSystemCursor")
	pSysParamInfo   = inU32.NewProc("SystemParametersInfoW")
	pGetSysMetrics  = inU32.NewProc("GetSystemMetrics")
	pGetSysMetricsD = inU32.NewProc("GetSystemMetricsForDpi")
	pGetDpiSystem   = inU32.NewProc("GetDpiForSystem")
)

// INPUT 구조체 (64비트: 형식 4 + 빈칸 4 + 내용 32 = 40바이트)
type winInput struct {
	Type uint32
	_    uint32
	U    [4]uint64
}

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keybdInput struct {
	Vk, Scan uint16
	Flags    uint32
	Time     uint32
	Extra    uintptr
}

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove      = 0x0001
	mouseWheel     = 0x0800
	mouseHWheel    = 0x1000
	keyExtended    = 0x0001
	keyUp          = 0x0002
	keyUnicode     = 0x0004
	keyScancode    = 0x0008
	injectedMarker = 0x4D4D5043 // 'MMPC': 이 프로그램이 넣은 입력 표시
)

func sendInputs(ins []winInput) {
	if len(ins) == 0 {
		return
	}
	pSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

func mouseIn(mi mouseInput) winInput {
	var in winInput
	in.Type = inputMouse
	mi.Extra = injectedMarker
	*(*mouseInput)(unsafe.Pointer(&in.U[0])) = mi
	return in
}

func keyIn(ki keybdInput) winInput {
	var in winInput
	in.Type = inputKeyboard
	ki.Extra = injectedMarker
	*(*keybdInput)(unsafe.Pointer(&in.U[0])) = ki
	return in
}

func inMove(dx, dy int32) {
	sendInputs([]winInput{mouseIn(mouseInput{Dx: dx, Dy: dy, Flags: mouseMove})})
	ptrMoved()
}

// 0 왼쪽 · 1 오른쪽 · 2 가운데 · 3 뒤로(X1) · 4 앞으로(X2)
func inButton(b int, down bool) {
	var f, data uint32
	switch b {
	case 0:
		f = 0x0002
	case 1:
		f = 0x0008
	case 2:
		f = 0x0020
	case 3, 4:
		f, data = 0x0080, uint32(b-2)
	}
	if !down {
		f <<= 1
	}
	sendInputs([]winInput{mouseIn(mouseInput{Flags: f, MouseData: data})})
	ptrMoved()
}

func inWheel(v, h int32) {
	var ins []winInput
	if v != 0 {
		ins = append(ins, mouseIn(mouseInput{Flags: mouseWheel, MouseData: uint32(v)}))
	}
	if h != 0 {
		ins = append(ins, mouseIn(mouseInput{Flags: mouseHWheel, MouseData: uint32(h)}))
	}
	sendInputs(ins)
	ptrMoved()
}

// 방향키·Home·End·Insert·Delete·Win 등은 '확장 키'로 보내야 일부 프로그램이 제대로 알아들음
func isExtendedVK(vk uint16) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E, 0x5B, 0x5C, 0x5D, 0xA3, 0xA5, 0x2C, 0x6F, 0x90:
		return true
	}
	return vk >= 0xA6 && vk <= 0xB7 // 브라우저·미디어 키
}

func inKey(vk uint16, down bool) {
	sc, _, _ := pMapVK.Call(uintptr(vk), 0) // MAPVK_VK_TO_VSC
	var f uint32
	if isExtendedVK(vk) {
		f |= keyExtended
	}
	if !down {
		f |= keyUp
	}
	sendInputs([]winInput{keyIn(keybdInput{Vk: vk, Scan: uint16(sc), Flags: f})})
}

// 글자 그대로 넣기 (한글 등 모든 글자. 한/영 상태와 상관없이 들어감)
func inText(s string) {
	u := syscall.StringToUTF16(s)
	u = u[:len(u)-1]
	ins := make([]winInput, 0, len(u)*2)
	for _, c := range u {
		ins = append(ins, keyIn(keybdInput{Scan: c, Flags: keyUnicode}), keyIn(keybdInput{Scan: c, Flags: keyUnicode | keyUp}))
		if len(ins) >= 200 {
			sendInputs(ins)
			ins = ins[:0]
		}
	}
	sendInputs(ins)
}

func inPower(a string) error {
	hide := func(name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		return cmd.Start()
	}
	switch a {
	case "lock":
		if r, _, err := pLockWS.Call(); r == 0 {
			return err
		}
	case "monitor": // 화면 끄기 (마우스를 움직이면 다시 켜짐)
		go func() {
			time.Sleep(600 * time.Millisecond) // 버튼을 누른 손가락 입력이 끝난 뒤
			pPostMsg.Call(0xFFFF /*HWND_BROADCAST*/, 0x0112 /*WM_SYSCOMMAND*/, 0xF170 /*SC_MONITORPOWER*/, 2)
		}()
	case "sleep":
		go func() {
			time.Sleep(800 * time.Millisecond)
			pSetSuspend.Call(0, 0, 0)
		}()
	case "restart":
		return hide("shutdown", "/r", "/t", "0")
	case "shutdown":
		return hide("shutdown", "/s", "/t", "0")
	}
	return nil
}

// ---------- 포인터 크게 보기 ----------
// 폰으로 마우스를 움직이면 PC 화면의 포인터를 크게. 실제 마우스를 쓰거나, 3분 동안 폰 입력이 없거나,
// 폰 연결이 끊기거나, 프로그램을 끝내면 Windows 포인터 설정을 다시 불러와 원래대로.

var ptr = struct {
	sync.Mutex
	big        bool
	scale      float64
	lastRemote time.Time
	lastPos    [2]int32
}{}

// 커질 포인터 모양들 (화살표, 글자 입력, 기다림, 손가락, 크기 조절 등)
var ocrIDs = []uintptr{32512, 32513, 32514, 32515, 32516, 32642, 32643, 32644, 32645, 32646, 32648, 32649, 32650, 32651}

func ptrMarker() string { return filepath.Join(appDir, "pointer-enlarged") }

func cursorPos() [2]int32 {
	var p [2]int32
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return p
}

// 폰에서 입력이 들어옴: 필요하면 포인터를 키움
func ptrActivity() {
	sc := pcSettings().PtrScale
	ptr.Lock()
	ptr.lastRemote = time.Now()
	need := sc > 1 && (!ptr.big || ptr.scale != sc)
	ptr.Unlock()
	if need {
		ptrEnlarge(sc)
	}
}

func ptrMoved() {
	ptr.Lock()
	ptr.lastRemote = time.Now()
	ptr.Unlock()
}

func baseCursorSize() int {
	if pGetDpiSystem.Find() == nil && pGetSysMetricsD.Find() == nil {
		if d, _, _ := pGetDpiSystem.Call(); d >= 96 {
			if v, _, _ := pGetSysMetricsD.Call(13 /*SM_CXCURSOR*/, d); v > 0 {
				return int(v)
			}
		}
	}
	v, _, _ := pGetSysMetrics.Call(13)
	if v == 0 {
		return 32
	}
	return int(v)
}

func ptrEnlarge(sc float64) {
	ptr.Lock()
	defer ptr.Unlock()
	if ptr.big { // 배율이 바뀌면 원래대로 돌린 뒤 다시
		pSysParamInfo.Call(0x0057 /*SPI_SETCURSORS*/, 0, 0, 0)
	}
	size := int(float64(baseCursorSize()) * sc)
	n := 0
	for _, id := range ocrIDs {
		cur, _, _ := pLoadCursor.Call(0, id)
		if cur == 0 {
			continue
		}
		// 지금 쓰는 포인터 모양을 원본 해상도에서 크게 복사 (안 되면 그냥 늘림)
		cp, _, _ := pCopyImage.Call(cur, 2 /*IMAGE_CURSOR*/, uintptr(size), uintptr(size), 0x4000 /*LR_COPYFROMRESOURCE*/)
		if cp == 0 {
			cp, _, _ = pCopyImage.Call(cur, 2, uintptr(size), uintptr(size), 0)
		}
		if cp == 0 {
			continue
		}
		if r, _, _ := pSetSysCursor.Call(cp, id); r != 0 {
			n++
		}
	}
	ptr.big, ptr.scale = n > 0, sc
	ptr.lastPos = cursorPos()
	if n > 0 {
		os.WriteFile(ptrMarker(), []byte("1"), 0644)
		logf("포인터 크게 (%.1f배, %dpx, %d개 모양)", sc, size, n)
	}
}

func ptrRestore(why string) {
	ptr.Lock()
	defer ptr.Unlock()
	if !ptr.big {
		return
	}
	pSysParamInfo.Call(0x0057 /*SPI_SETCURSORS*/, 0, 0, 0) // Windows 포인터 설정을 다시 불러옴 → 쓰던 모양·크기 그대로
	ptr.big = false
	os.Remove(ptrMarker())
	logf("포인터 원래대로 (%s)", why)
}

// 지난번에 크게 한 채로 프로그램이 꺼졌으면 원래대로
func pointerRecover() {
	if _, err := os.Stat(ptrMarker()); err == nil {
		pSysParamInfo.Call(0x0057, 0, 0, 0)
		os.Remove(ptrMarker())
		logf("지난번에 커진 포인터를 원래대로")
	}
}

// 실제 마우스를 움직이거나 누르면, 또는 3분 동안 폰 입력이 없으면 원래대로
func ptrWatch() {
	for {
		time.Sleep(250 * time.Millisecond)
		ptr.Lock()
		big, last, prev := ptr.big, ptr.lastRemote, ptr.lastPos
		ptr.Unlock()
		if !big {
			continue
		}
		pos := cursorPos()
		quiet := time.Since(last) > 500*time.Millisecond
		switch {
		case time.Since(last) > 3*time.Minute:
			ptrRestore("3분 동안 폰 입력 없음")
			continue
		case quiet && pos != prev:
			ptrRestore("PC 마우스를 움직임")
			continue
		case quiet && mouseButtonDown():
			ptrRestore("PC 마우스를 누름")
			continue
		}
		ptr.Lock()
		ptr.lastPos = pos
		ptr.Unlock()
	}
}

func mouseButtonDown() bool {
	for _, vk := range []uintptr{0x01, 0x02, 0x04} {
		if r, _, _ := pAsyncKey.Call(vk); r&0x8000 != 0 {
			return true
		}
	}
	return false
}
