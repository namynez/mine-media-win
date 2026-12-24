//go:build windows

package main

// 음성 명령의 Windows 쪽: 단축키(RegisterHotKey) · 마이크(winmm waveIn) · 작은 창 · 열기(ShellExecute) · 시작 메뉴 목록(Get-StartApps)

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm          = syscall.NewLazyDLL("winmm.dll")
	pWaveInOpen    = winmm.NewProc("waveInOpen")
	pWaveInPrep    = winmm.NewProc("waveInPrepareHeader")
	pWaveInUnprep  = winmm.NewProc("waveInUnprepareHeader")
	pWaveInAdd     = winmm.NewProc("waveInAddBuffer")
	pWaveInStart   = winmm.NewProc("waveInStart")
	pWaveInReset   = winmm.NewProc("waveInReset")
	pWaveInClose   = winmm.NewProc("waveInClose")
	pRegHotKey     = u32.NewProc("RegisterHotKey")
	pUnregHotKey   = u32.NewProc("UnregisterHotKey")
	pShellExecute  = shell32.NewProc("ShellExecuteW")
	pExpandEnvStrs = k32.NewProc("ExpandEnvironmentStringsW")
	pPlaySound     = winmm.NewProc("PlaySoundW")
)

// wav 파일을 끝까지 재생 (부르는 쪽이 기다림 — 대답이 겹치지 않게)
func playWav(path string) {
	p, _ := syscall.UTF16PtrFromString(path)
	pPlaySound.Call(uintptr(unsafe.Pointer(p)), 0, 0x20000|0x2 /*SND_FILENAME|SND_NODEFAULT, 동기*/)
}

const (
	wmHotkey   = 0x0312
	wmVoiceHK  = 0x8001 + 40 // 단축키 다시 걸기 (GUI 스레드에서)
	wmVoiceUI  = 0x8001 + 41 // 작은 창 다시 그리기
	voiceHKID  = 0x4D4D
	modNoRep   = 0x4000
	waveMapper = 0xFFFFFFFF
	whdrDone   = 1
)

// ---------- 단축키 ----------

var voiceHK struct {
	on     bool
	user   string // voice.json 에 정한 단축키 ("" = 기본, 비어 있는 것을 차례로)
	warned string // 이미 알린 것
}

func guiVoiceHotkey() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmVoiceHK, 0, 0)
	}
}

// GUI 스레드에서
func voiceHotkeyApply(hwnd uintptr) {
	want := voiceActive()
	user := voiceHotkeyUser()
	if want == voiceHK.on && (!want || user == voiceHK.user) {
		return
	}
	if voiceHK.on {
		pUnregHotKey.Call(hwnd, voiceHKID)
		voiceHK.on = false
	}
	voiceHK.user = user
	if !want {
		return
	}
	try := voiceKeyFallback
	if user != "" {
		try = []string{user}
	}
	name := ""
	var busy []string
	for _, k := range try {
		mods, vk, n, _ := parseHotkey(k)
		if r, _, e := pRegHotKey.Call(hwnd, voiceHKID, uintptr(mods|modNoRep), uintptr(vk)); r != 0 {
			name = n
			break
		} else {
			logf("음성 명령 단축키 %s 를 걸지 못함: %v", n, e)
			busy = append(busy, n)
		}
	}
	if name == "" {
		if voiceHK.warned != strings.Join(busy, ",") {
			voiceHK.warned = strings.Join(busy, ",")
			go guiNotify("음성 명령 단축키를 쓸 수 없어요", strings.Join(busy, ", ")+" 를 다른 프로그램이 쓰고 있어요. 트레이 창 '이름 정하기…'에서 \"hotkey\" 를 정해 주세요")
		}
		return
	}
	if len(busy) > 0 && voiceHK.warned != name {
		voiceHK.warned = name
		go guiNotify("음성 명령 단축키: "+name, strings.Join(busy, ", ")+" 는 다른 프로그램이 쓰고 있어서 "+name+" 로 정했어요")
	}
	voiceHK.on = true
	voiceKeyNow.Lock()
	voiceKeyNow.name = name
	voiceKeyNow.Unlock()
	logf("음성 명령 단축키 %s", name)
	go voiceStartApps() // 시작 메뉴 목록을 미리 (처음 '○○ 열어'가 빠르게)
}

// wndProc 에서: 처리했으면 true
func voiceWndMsg(hwnd uintptr, msg uint32, wp uintptr) bool {
	switch msg {
	case wmHotkey:
		if wp == voiceHKID {
			go voiceToggle()
			return true
		}
	case wmVoiceHK:
		voiceHotkeyApply(hwnd)
		return true
	case wmVoiceUI:
		voiceUIUpdate()
		return true
	case wmActUI:
		actUIUpdate()
		return true
	}
	return false
}

// ---------- 마이크 ----------

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

// 말이 시작돼서 끝날 때까지 (또는 stop) 16kHz 모노 16비트 PCM. lv: 소리 크기 0~1 (0.1초마다)
func micListen(stop <-chan struct{}, lv func(float64)) ([]byte, error) {
	const rate, chunk, nbuf = 16000, 1600, 8 // 0.1초씩
	wf := waveFormatEx{FormatTag: 1, Channels: 1, SamplesPerSec: rate, AvgBytesPerSec: rate * 2, BlockAlign: 2, BitsPerSample: 16}
	var h uintptr
	if r, _, _ := pWaveInOpen.Call(uintptr(unsafe.Pointer(&h)), waveMapper, uintptr(unsafe.Pointer(&wf)), 0, 0, 0); r != 0 {
		if r == 2 || r == 6 { // BADDEVICEID·NODRIVER
			return nil, errors.New("마이크를 찾지 못했어요 (연결돼 있는지 확인해 주세요)")
		}
		if r == 4 { // ALLOCATED
			return nil, errors.New("다른 프로그램이 마이크를 쓰고 있어요")
		}
		return nil, fmt.Errorf("마이크를 열지 못했어요 (오류 %d)", r)
	}
	bufs := make([][]byte, nbuf)
	hdrs := make([]waveHdr, nbuf)
	for i := range hdrs {
		bufs[i] = make([]byte, chunk*2)
		hdrs[i] = waveHdr{Data: uintptr(unsafe.Pointer(&bufs[i][0])), BufferLength: chunk * 2}
		pWaveInPrep.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		pWaveInAdd.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}
	defer func() {
		pWaveInReset.Call(h)
		for i := range hdrs {
			pWaveInUnprep.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		pWaveInClose.Call(h)
		runtime.KeepAlive(bufs)
		runtime.KeepAlive(hdrs)
	}()
	pWaveInStart.Call(h)

	var all []byte
	var levels []float64
	noise := math.Inf(1)
	speechAt, silent, loud, maxRms := -1, 0, 0, 0.0
	next := 0
	start := time.Now()
	manual := false
	for {
		select {
		case <-stop:
			manual = true
		default:
		}
		if manual {
			break
		}
		if hdrs[next].Flags&whdrDone == 0 {
			if time.Since(start) > 20*time.Second { // 마이크가 소리를 주지 않음
				return nil, errors.New("마이크에서 소리가 오지 않아요")
			}
			time.Sleep(15 * time.Millisecond)
			continue
		}
		hd := &hdrs[next]
		b := append([]byte(nil), bufs[next][:hd.BytesRecorded]...)
		pWaveInAdd.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(*hd))
		next = (next + 1) % nbuf
		if len(b) < 2 {
			continue
		}
		all = append(all, b...)
		micLevelPut(b)
		var sum float64
		for i := 0; i+1 < len(b); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
			sum += v * v
		}
		rms := math.Sqrt(sum / float64(len(b)/2))
		levels = append(levels, rms)
		maxRms = math.Max(maxRms, rms)
		noise = math.Max(60, math.Min(noise, rms))
		thr := math.Max(noise*3, 350)
		lv(math.Min(1, math.Max(0, math.Log10(math.Max(rms, 1)/150)/1.4)))
		n := len(levels)
		if speechAt < 0 {
			if rms > thr {
				loud++
			} else {
				loud = 0
			}
			if loud >= 2 || rms > thr*2.5 {
				speechAt = n - loud
				if speechAt < 0 {
					speechAt = n - 1
				}
				silent = 0
			} else if n >= 70 { // 7초 동안 말이 없음
				if maxRms < 30 {
					return nil, errors.New("마이크 소리가 들어오지 않아요 (Windows 설정 › 개인 정보 › 마이크에서 데스크톱 앱 허용을 확인해 주세요)")
				}
				return nil, errors.New("말소리를 듣지 못했어요")
			}
		} else {
			if rms < thr*0.7 {
				silent++
			} else {
				silent = 0
			}
			if silent >= 9 && n-speechAt-silent >= 3 { // 0.9초 조용 (0.3초 넘게 말한 뒤)
				break
			}
		}
		if n >= 150 { // 15초
			break
		}
	}
	if speechAt < 0 && !manual {
		return nil, errors.New("말소리를 듣지 못했어요")
	}
	from := 0
	if speechAt > 3 {
		from = (speechAt - 3) * chunk * 2 // 말 앞 0.3초
	}
	if from > len(all) {
		from = 0
	}
	return all[from:], nil
}

// ---------- 열기 ----------

func expandEnv(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	src, _ := syscall.UTF16PtrFromString(s)
	buf := make([]uint16, 1024)
	n, _, _ := pExpandEnvStrs.Call(uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) > len(buf) {
		return s
	}
	return syscall.UTF16ToString(buf)
}

func shellOpen(target string) error {
	target = strings.TrimSpace(expandEnv(target))
	file, params := target, ""
	if strings.HasPrefix(strings.ToLower(target), `shell:appsfolder\`) {
		file, params = "explorer.exe", target
	}
	allowFg()
	op, _ := syscall.UTF16PtrFromString("open")
	f, _ := syscall.UTF16PtrFromString(file)
	var pp *uint16
	if params != "" {
		pp, _ = syscall.UTF16PtrFromString(params)
	}
	r, _, _ := pShellExecute.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(pp)), 0, 1 /*SW_SHOWNORMAL*/)
	if r <= 32 {
		switch r {
		case 2, 3:
			return errors.New("찾을 수 없어요")
		case 5:
			return errors.New("권한이 없어요")
		}
		return fmt.Errorf("오류 %d", r)
	}
	return nil
}

// 시작 메뉴의 모든 앱 (스토어 앱 포함): PowerShell Get-StartApps
func listStartApps() []startApp {
	ps := `[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); Get-StartApps | Select-Object Name,AppID | ConvertTo-Json -Compress`
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", ps)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := c.Output()
	if err != nil {
		logf("Get-StartApps: %v", err)
		return nil
	}
	out = []byte(strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")))
	var list []startApp
	if len(out) > 0 && out[0] == '{' {
		var one startApp
		if json.Unmarshal(out, &one) == nil {
			list = []startApp{one}
		}
	} else if err := json.Unmarshal(out, &list); err != nil {
		logf("Get-StartApps 읽기: %v", err)
		return nil
	}
	logf("시작 메뉴 앱 %d개", len(list))
	return list
}

func voiceEditNames() {
	voiceCmdsInit()
	openEditorWindow(voiceEditURL())
}

// ---------- 작은 창 ----------

var vw struct {
	lw    *lwin
	p     voicePanel
	shown bool
}

var voiceProcCB uintptr

func guiVoiceUpdate() {
	if h := hwndNow(); h != 0 {
		pPostMessage.Call(h, wmVoiceUI, 0, 0)
	}
}

func voiceProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case 0x0021: // WM_MOUSEACTIVATE: 초점을 뺏지 않음
		return 3
	case wmLUp:
		go voiceDismiss()
		return 0
	}
	r, _, _ := pDefWndProc.Call(hwnd, msg, wp, lp)
	return r
}

func voiceUIUpdate() {
	s := voiceGet()
	if s.Phase == "" {
		if vw.shown {
			pShowWnd.Call(vw.lw.hwnd, 0)
			vw.shown = false
		}
		return
	}
	if vw.lw == nil {
		voiceProcCB = syscall.NewCallback(voiceProc)
		tray.Lock()
		ic := tray.iconBig
		tray.Unlock()
		cls := regClass("MineMediaVoice", voiceProcCB, ic)
		hInst, _, _ := pGetModule.Call(0)
		title, _ := syscall.UTF16PtrFromString("MineMedia 음성 명령")
		h, _, _ := pCreateWnd.Call(0x80000|0x8|0x80|0x08000000 /*LAYERED|TOPMOST|TOOLWINDOW|NOACTIVATE*/, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
			0x80000000 /*POPUP*/, 0, 0, 10, 10, 0, 0, hInst, 0)
		vw.lw = newLwin()
		vw.lw.hwnd = h
		vw.lw.alpha = 245
	}
	if vw.lw.hwnd == 0 {
		return
	}
	a := &vw.p
	a.s, a.th, a.te = s, sysTheme(), vw.lw.te
	if !vw.shown {
		// 커서가 있는 화면의 아래 가운데 (작업 표시줄 위)
		var pt [2]int32
		pCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		hm, mi := monitorAt(pt[0], pt[1])
		a.sc = dpiOf(hm) / 96
		a.layout()
		w := mi.Work
		vw.lw.x = int(w.L+w.R)/2 - a.W/2
		vw.lw.y = int(w.B) - a.H - int(40*a.sc)
	}
	a.layout()
	c := vw.lw.canvas(a.W, a.H)
	a.build(c)
	compose(c, a.panel, a.dp(flyRadDp), a.sc, a.th.dark)
	vw.lw.present()
	if !vw.shown {
		pShowWnd.Call(vw.lw.hwnd, 4) // SW_SHOWNOACTIVATE
		vw.shown = true
	}
}

// ---------- 키 누르기·글자 입력 (SendInput, 지금 앞에 있는 창으로) ----------

var pSendInput = u32.NewProc("SendInput")

type kbInput struct {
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

func isExtKey(vk uint16) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E, 0x5B, 0x6F, 0x90:
		return true
	}
	return false
}

func sendInputs(in []kbInput) error {
	if len(in) == 0 {
		return nil
	}
	n, _, e := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		return fmt.Errorf("키를 보내지 못했어요 (%v) — 관리자 권한 창에는 못 보낼 수 있어요", e)
	}
	return nil
}

// "Ctrl+W" 또는 "Ctrl+L, Ctrl+C" (쉼표 뒤 빈칸으로 여러 번)
func sendKeys(spec string) error {
	for _, one := range strings.Split(spec, ", ") {
		one = strings.TrimSpace(one)
		if one == "" {
			continue
		}
		vks, err := parseKeyCombo(one)
		if err != nil {
			return err
		}
		var in []kbInput
		for _, vk := range vks {
			f := uint32(0)
			if isExtKey(vk) {
				f |= 1
			}
			in = append(in, kbInput{Type: 1, Vk: vk, Flags: f})
		}
		for i := len(vks) - 1; i >= 0; i-- {
			f := uint32(2) // KEYUP
			if isExtKey(vks[i]) {
				f |= 1
			}
			in = append(in, kbInput{Type: 1, Vk: vks[i], Flags: f})
		}
		if err := sendInputs(in); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
	}
	return nil
}

// 글자 그대로 (한글도: KEYEVENTF_UNICODE)
func typeText(s string) error {
	var in []kbInput
	for _, u := range syscall.StringToUTF16(s) {
		if u == 0 {
			continue
		}
		in = append(in, kbInput{Type: 1, Scan: u, Flags: 4}, kbInput{Type: 1, Scan: u, Flags: 4 | 2})
	}
	return sendInputs(in)
}

func hideCmd(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// 편집 창: Edge 앱 창(주소 칸 없음) → 안 되면 기본 브라우저
func openEditorWindow(u string) {
	allowFg()
	op, _ := syscall.UTF16PtrFromString("open")
	f, _ := syscall.UTF16PtrFromString("msedge.exe")
	pp, _ := syscall.UTF16PtrFromString("--app=" + u + " --window-size=980,860")
	if r, _, _ := pShellExecute.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(pp)), 0, 1); r > 32 {
		return
	}
	shellOpen(u)
}

// 마이크를 계속 열어 두고 0.1초씩 넘김 (stop 까지). 이름 듣기용
func micStream(stop <-chan struct{}, chunk func([]byte)) error {
	const rate, n, nbuf = 16000, 1600, 8
	wf := waveFormatEx{FormatTag: 1, Channels: 1, SamplesPerSec: rate, AvgBytesPerSec: rate * 2, BlockAlign: 2, BitsPerSample: 16}
	var h uintptr
	if r, _, _ := pWaveInOpen.Call(uintptr(unsafe.Pointer(&h)), waveMapper, uintptr(unsafe.Pointer(&wf)), 0, 0, 0); r != 0 {
		if r == 2 || r == 6 {
			return errors.New("마이크를 찾지 못했어요")
		}
		return fmt.Errorf("마이크를 열지 못했어요 (오류 %d)", r)
	}
	bufs := make([][]byte, nbuf)
	hdrs := make([]waveHdr, nbuf)
	for i := range hdrs {
		bufs[i] = make([]byte, n*2)
		hdrs[i] = waveHdr{Data: uintptr(unsafe.Pointer(&bufs[i][0])), BufferLength: n * 2}
		pWaveInPrep.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		pWaveInAdd.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}
	defer func() {
		pWaveInReset.Call(h)
		for i := range hdrs {
			pWaveInUnprep.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		pWaveInClose.Call(h)
		runtime.KeepAlive(bufs)
		runtime.KeepAlive(hdrs)
	}()
	pWaveInStart.Call(h)
	next, idle := 0, time.Now()
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		hd := &hdrs[next]
		if hd.Flags&whdrDone == 0 {
			if time.Since(idle) > 30*time.Second {
				return errors.New("마이크에서 소리가 오지 않아요")
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		b := append([]byte(nil), bufs[next][:hd.BytesRecorded]...)
		pWaveInAdd.Call(h, uintptr(unsafe.Pointer(hd)), unsafe.Sizeof(*hd))
		next = (next + 1) % nbuf
		idle = time.Now()
		if len(b) >= 2 {
			chunk(b)
		}
	}
}

// 이름을 들었음: 짧은 알림 소리 (끝난 뒤 명령을 들음)
func wakeBeep() {
	p, _ := syscall.UTF16PtrFromString("SystemAsterisk")
	pPlaySound.Call(uintptr(unsafe.Pointer(p)), 0, 0x10000|0x2 /*SND_ALIAS|SND_NODEFAULT, 동기*/)
}

// ---------- 다른 앱이 마이크를 쓰는지 (Windows 의 '마이크 사용 중' 기록) ----------
// HKCU\...\CapabilityAccessManager\ConsentStore\microphone\(NonPackaged\)<앱> 의 LastUsedTimeStop 이 0 이면 지금 쓰는 중

var (
	pRegEnumKey = adv.NewProc("RegEnumKeyExW")
	pRegQueryV  = adv.NewProc("RegQueryValueExW")
)

const micStoreKey = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`

func regSubKeys(path string) []string {
	var h uintptr
	p, _ := syscall.UTF16PtrFromString(path)
	if r, _, _ := pRegOpen.Call(0x80000001 /*HKCU*/, uintptr(unsafe.Pointer(p)), 0, 0x20019 /*KEY_READ*/, uintptr(unsafe.Pointer(&h))); r != 0 {
		return nil
	}
	defer pRegClose.Call(h)
	var out []string
	for i := 0; i < 2000; i++ {
		buf := make([]uint16, 512)
		n := uint32(len(buf))
		if r, _, _ := pRegEnumKey.Call(h, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0, 0, 0, 0); r != 0 {
			break
		}
		out = append(out, syscall.UTF16ToString(buf[:n]))
	}
	return out
}

func regQword(path, name string) (uint64, bool) {
	var h uintptr
	p, _ := syscall.UTF16PtrFromString(path)
	if r, _, _ := pRegOpen.Call(0x80000001, uintptr(unsafe.Pointer(p)), 0, 0x20019, uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0, false
	}
	defer pRegClose.Call(h)
	nm, _ := syscall.UTF16PtrFromString(name)
	var v uint64
	sz := uint32(8)
	if r, _, _ := pRegQueryV.Call(h, uintptr(unsafe.Pointer(nm)), 0, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&sz))); r != 0 {
		return 0, false
	}
	return v, true
}

// 지금 마이크를 쓰는 다른 앱 이름 ("" = 없음). MineMedia 자신은 뺌
func micOtherUser() string {
	check := func(path, label string) string {
		st, ok1 := regQword(path, "LastUsedTimeStart")
		sp, ok2 := regQword(path, "LastUsedTimeStop")
		if ok1 && ok2 && st != 0 && sp == 0 {
			return label
		}
		return ""
	}
	for _, k := range regSubKeys(micStoreKey + `\NonPackaged`) {
		if strings.Contains(strings.ToLower(k), "minemedia") {
			continue
		}
		name := k[strings.LastIndex(k, "#")+1:]
		name = strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".EXE")
		if r := check(micStoreKey+`\NonPackaged\`+k, name); r != "" {
			return r
		}
	}
	for _, k := range regSubKeys(micStoreKey) {
		if k == "NonPackaged" {
			continue
		}
		name := k
		if i := strings.Index(name, "_"); i > 0 {
			name = name[:i]
		}
		if i := strings.LastIndex(name, "."); i > 0 {
			name = name[i+1:]
		}
		if r := check(micStoreKey+`\`+k, name); r != "" {
			return r
		}
	}
	return ""
}

// ---------- Claude 장기 토큰: Windows DPAPI 로 이 사용자만 풀 수 있게 ----------

var (
	crypt32    = syscall.NewLazyDLL("crypt32.dll")
	pProtect   = crypt32.NewProc("CryptProtectData")
	pUnprotect = crypt32.NewProc("CryptUnprotectData")
	pLocalFree = k32.NewProc("LocalFree")
)

type dataBlob struct {
	n uint32
	p *byte
}

func dpapi(in []byte, protect bool) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("빈 내용")
	}
	src := dataBlob{uint32(len(in)), &in[0]}
	var dst dataBlob
	proc := pUnprotect
	if protect {
		proc = pProtect
	}
	if r, _, e := proc.Call(uintptr(unsafe.Pointer(&src)), 0, 0, 0, 0, 0x1 /*UI_FORBIDDEN*/, uintptr(unsafe.Pointer(&dst))); r == 0 {
		return nil, e
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(dst.p)))
	return append([]byte(nil), unsafe.Slice(dst.p, dst.n)...), nil
}

func secretSave(b []byte) ([]byte, error) { return dpapi(b, true) }
func secretLoad(b []byte) ([]byte, error) { return dpapi(b, false) }
