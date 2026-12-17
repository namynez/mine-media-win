package main

// 폰에서 온 입력 명령 → PC 입력 (마우스·키보드·미디어 키·전원·포인터 크기)
// 실제로 Windows에 넣는 부분은 input_windows.go (다른 OS에서는 기록만 하는 가짜: 시험용)

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// 키 이름 → Windows 가상 키 코드
var keyVK = map[string]uint16{
	"enter": 0x0D, "esc": 0x1B, "tab": 0x09, "backspace": 0x08, "delete": 0x2E, "insert": 0x2D, "space": 0x20,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28, "home": 0x24, "end": 0x23, "pgup": 0x21, "pgdn": 0x22,
	"ctrl": 0xA2, "shift": 0xA0, "alt": 0xA4, "win": 0x5B, "apps": 0x5D,
	"hangul": 0x15, "hanja": 0x19, "capslock": 0x14, "printscreen": 0x2C,
	"plus": 0xBB, "minus": 0xBD, "browserback": 0xA6, "browserforward": 0xA7,
	"volmute": 0xAD, "voldown": 0xAE, "volup": 0xAF, "next": 0xB0, "prev": 0xB1, "stop": 0xB2, "playpause": 0xB3,
}

func init() {
	for i := 0; i < 12; i++ {
		keyVK["f"+itoa(i+1)] = uint16(0x70 + i)
	}
	for c := 'a'; c <= 'z'; c++ {
		keyVK[string(c)] = uint16(0x41 + (c - 'a'))
	}
	for c := '0'; c <= '9'; c++ {
		keyVK[string(c)] = uint16(0x30 + (c - '0'))
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

var mediaVK = map[string]uint16{
	"playpause": 0xB3, "next": 0xB0, "prev": 0xB1, "stop": 0xB2, "volup": 0xAF, "voldown": 0xAE, "mute": 0xAD,
}

var buttonID = map[string]int{"l": 0, "r": 1, "m": 2, "x1": 3, "x2": 4}

type inMsg struct {
	T string   `json:"t"`
	X float64  `json:"x"`
	Y float64  `json:"y"`
	B string   `json:"b"`
	N int      `json:"n"`
	K string   `json:"k"`
	M []string `json:"m"`
	S string   `json:"s"`
	A string   `json:"a"`
	V float64  `json:"v"`
}

// 폰 하나의 연결: 누르고 있는 키·버튼을 기억해 두었다가 연결이 끊기면 모두 뗌
type inSession struct {
	dev        string
	fx, fy     float64 // 1픽셀이 안 되는 이동 나머지
	sx, sy     float64 // 스크롤 나머지
	keys       map[uint16]bool
	btns       map[int]bool
	lastKeyEvt time.Time
}

var sessions = struct {
	sync.Mutex
	all    map[*inSession]bool
	online map[string]int    // 기기 ID → 열린 연결 수
	viaBT  map[string]int    // 그중 블루투스(Mine 리모컨 앱)로 온 연결 수
	seen   map[string]seenAt // 기기 ID → 마지막 요청 (앱 첫 화면 등 터치패드 밖에서도 2초마다 옴)
}{all: map[*inSession]bool{}, online: map[string]int{}, viaBT: map[string]int{}, seen: map[string]seenAt{}}

type seenAt struct {
	t  time.Time
	bt bool
}

// 이 시간 안에 요청이 있었으면 '지금 연결됨' (앱 화면은 보일 때 2초마다 물어봄)
const seenFresh = 8 * time.Second

// 연결된 폰의 요청마다 부름: 터치패드(웹소켓)를 안 열어도 PC 창에 연결됨으로 보이게
func rmSeen(id string, bt bool) {
	if id == "" {
		return
	}
	sessions.Lock()
	sessions.seen[id] = seenAt{time.Now(), bt}
	sessions.Unlock()
}

// 입력은 한 줄로 (여러 폰이 동시에 보내도 섞이지 않게)
var inputMu sync.Mutex

func (s *inSession) releaseAll() {
	inputMu.Lock()
	defer inputMu.Unlock()
	for b := range s.btns {
		inButton(b, false)
	}
	for k := range s.keys {
		inKey(k, false)
	}
	s.btns, s.keys = map[int]bool{}, map[uint16]bool{}
}

func (s *inSession) handle(m inMsg) []byte {
	switch m.T {
	case "p":
		return []byte(`{"t":"p"}`)
	case "m":
		s.fx += clampF(m.X, 3000)
		s.fy += clampF(m.Y, 3000)
		dx, dy := math.Trunc(s.fx), math.Trunc(s.fy)
		s.fx -= dx
		s.fy -= dy
		if dx != 0 || dy != 0 {
			ptrActivity()
			inputMu.Lock()
			inMove(int32(dx), int32(dy))
			inputMu.Unlock()
		}
	case "s":
		// 휠 한 칸 = 120. 조금씩 모아서 보냄 (아주 작은 값은 무시하는 프로그램이 있어서)
		s.sx += clampF(m.X, 2400)
		s.sy += clampF(m.Y, 2400)
		v, h := int32(0), int32(0)
		if math.Abs(s.sy) >= 15 {
			v = int32(s.sy)
			s.sy -= float64(v)
		}
		if math.Abs(s.sx) >= 15 {
			h = int32(s.sx)
			s.sx -= float64(h)
		}
		if v != 0 || h != 0 {
			ptrActivity()
			inputMu.Lock()
			inWheel(v, h)
			inputMu.Unlock()
		}
	case "c":
		b, ok := buttonID[m.B]
		if !ok {
			return nil
		}
		n := m.N
		if n < 1 || n > 3 {
			n = 1
		}
		ptrActivity()
		inputMu.Lock()
		for i := 0; i < n; i++ {
			inButton(b, true)
			inButton(b, false)
		}
		inputMu.Unlock()
	case "d", "u":
		b, ok := buttonID[m.B]
		if !ok {
			return nil
		}
		down := m.T == "d"
		ptrActivity()
		inputMu.Lock()
		if down || s.btns[b] {
			inButton(b, down)
			if down {
				s.btns[b] = true
			} else {
				delete(s.btns, b)
			}
		}
		inputMu.Unlock()
	case "k": // 키 한 번 (함께 누를 키 m: ctrl·alt·shift·win)
		vk, ok := keyVK[m.K]
		if !ok {
			return nil
		}
		inputMu.Lock()
		var mods []uint16
		for _, x := range m.M {
			if mv, ok := keyVK[x]; ok && !s.keys[mv] {
				mods = append(mods, mv)
			}
		}
		for _, mv := range mods {
			inKey(mv, true)
		}
		inKey(vk, true)
		inKey(vk, false)
		for i := len(mods) - 1; i >= 0; i-- {
			inKey(mods[i], false)
		}
		s.lastKeyEvt = time.Now()
		inputMu.Unlock()
	case "kd", "ku": // 누르고 있기 (Alt+Tab 창 전환 등)
		vk, ok := keyVK[m.K]
		if !ok {
			return nil
		}
		down := m.T == "kd"
		inputMu.Lock()
		if down || s.keys[vk] {
			inKey(vk, down)
			if down {
				s.keys[vk] = true
			} else {
				delete(s.keys, vk)
			}
		}
		s.lastKeyEvt = time.Now()
		inputMu.Unlock()
	case "t": // 글자 입력 (한글 포함). 줄바꿈은 Enter
		txt := m.S
		if r := []rune(txt); len(r) > 2000 {
			txt = string(r[:2000])
		}
		inputMu.Lock()
		parts := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n")
		for i, p := range parts {
			if i > 0 {
				inKey(0x0D, true)
				inKey(0x0D, false)
			}
			if p != "" {
				inText(p)
			}
		}
		inputMu.Unlock()
	case "media":
		vk, ok := mediaVK[m.K]
		if !ok {
			return nil
		}
		inputMu.Lock()
		inKey(vk, true)
		inKey(vk, false)
		inputMu.Unlock()
	case "power":
		switch m.A {
		case "lock", "monitor", "sleep", "restart", "shutdown":
			logf("전원: %s (%s)", m.A, s.dev)
			s.releaseAll()
			if err := inPower(m.A); err != nil {
				logf("전원 %s 실패: %v", m.A, err)
				b, _ := json.Marshal(map[string]any{"t": "err", "s": "실행하지 못했어요: " + err.Error()})
				return b
			}
		}
	case "vol": // PC 볼륨: v(0~1)·음소거 바꾸기(a="mute")·지금 값 묻기(아무것도 없이)
		var err error
		if m.A == "mute" {
			if _, mu, e := sysVolumeGet(); e == nil {
				err = sysMuteSet(!mu)
			} else {
				err = e
			}
		} else if m.N == 1 {
			err = sysVolumeSet(math.Max(0, math.Min(1, m.V)))
		}
		v, mu, e := sysVolumeGet()
		if err == nil {
			err = e
		}
		if err != nil {
			b, _ := json.Marshal(map[string]any{"t": "vol", "err": err.Error()})
			return b
		}
		b, _ := json.Marshal(map[string]any{"t": "vol", "v": v, "muted": mu})
		return b
	case "peers": // 같은 PC에서 켜져 있는 다른 Mine-Media 리모컨 (이름 주소를 못 찾을 때도 이 연결로)
		b, _ := json.Marshal(map[string]any{"t": "peers", "list": peerList()})
		return b
	case "ptr": // 포인터 크게 보기 배율
		sc := clampScale(m.V)
		pcs.Lock()
		pcs.PtrScale = sc
		saveSettingsLocked()
		pcs.Unlock()
		if sc <= 1 {
			ptrRestore("설정")
		}
		b, _ := json.Marshal(map[string]any{"t": "ptr", "v": sc})
		return b
	}
	return nil
}

func clampF(v, lim float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return math.Max(-lim, math.Min(lim, v))
}

// 끝낼 때: 눌린 키·버튼을 떼고 포인터를 원래대로
func inputShutdown() {
	sessions.Lock()
	list := make([]*inSession, 0, len(sessions.all))
	for s := range sessions.all {
		list = append(list, s)
	}
	sessions.Unlock()
	for _, s := range list {
		s.releaseAll()
	}
	ptrRestore("끝내기")
}

func deviceExists(id string) bool {
	if id == "" {
		return true
	}
	rm.Lock()
	defer rm.Unlock()
	for _, d := range rm.Devices {
		if d.ID == id {
			return true
		}
	}
	return false
}

func onlineIDs() []string {
	sessions.Lock()
	defer sessions.Unlock()
	out := []string{}
	for id, n := range sessions.online {
		if n > 0 {
			out = append(out, id)
		}
	}
	for id, v := range sessions.seen {
		if time.Since(v.t) < seenFresh && sessions.online[id] <= 0 {
			out = append(out, id)
		}
	}
	return out
}

func onlineBT() []string {
	sessions.Lock()
	defer sessions.Unlock()
	out := []string{}
	for id, n := range sessions.viaBT {
		if n > 0 {
			out = append(out, id)
		}
	}
	for id, v := range sessions.seen {
		if v.bt && time.Since(v.t) < seenFresh && sessions.viaBT[id] <= 0 {
			out = append(out, id)
		}
	}
	return out
}

func registerPC(mux *http.ServeMux) {
	go ptrWatch()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		devID, devName := "", "이 PC"
		if isRemote(r) {
			d := rmDeviceFor(r)
			if d == nil {
				http.Error(w, "pair", http.StatusUnauthorized)
				return
			}
			devID, devName = d.ID, d.Name
		}
		ws, err := wsUpgrade(w, r)
		if err != nil {
			return
		}
		s := &inSession{dev: devName, keys: map[uint16]bool{}, btns: map[int]bool{}}
		sessions.Lock()
		sessions.all[s] = true
		sessions.online[devID]++
		viaBT := clientIP(r).IsLoopback() // 블루투스 중계는 이 PC 안(127.0.0.1)에서 들어옴
		if viaBT {
			sessions.viaBT[devID]++
		}
		sessions.Unlock()
		if viaBT {
			logf("폰 연결: %s (블루투스)", devName)
		} else {
			logf("폰 연결: %s (%s)", devName, clientIP(r))
		}
		done := make(chan struct{})
		defer func() {
			close(done)
			ws.Close()
			s.releaseAll()
			sessions.Lock()
			delete(sessions.all, s)
			sessions.online[devID]--
			if viaBT {
				sessions.viaBT[devID]--
			}
			left := len(sessions.all)
			sessions.Unlock()
			if left == 0 {
				ptrRestore("폰 연결 끊김")
			}
			logf("폰 연결 끊김: %s", devName)
		}()
		host, _ := os.Hostname()
		// ips: 이름 주소를 못 찾을 때 폰이 IP 주소로 바로 다시 붙을 수 있게
		hello, _ := json.Marshal(map[string]any{"t": "hello", "pc": host, "ver": appVersion, "ptr": pcSettings().PtrScale, "dev": devName, "ips": lanIPs(), "port": remotePort})
		ws.WriteText(hello)
		// 등록이 풀리면 바로 끊고, 오래 눌린 키(Alt+Tab 등)는 8초 뒤 저절로 뗌
		go func() {
			tk := time.NewTicker(time.Second)
			defer tk.Stop()
			for {
				select {
				case <-done:
					return
				case <-tk.C:
					if !deviceExists(devID) {
						ws.Close()
						return
					}
					inputMu.Lock()
					if len(s.keys) > 0 && time.Since(s.lastKeyEvt) > 8*time.Second {
						for k := range s.keys {
							inKey(k, false)
						}
						s.keys = map[uint16]bool{}
					}
					inputMu.Unlock()
				}
			}
		}()
		for {
			ws.c.SetReadDeadline(time.Now().Add(45 * time.Second)) // 폰이 15초마다 신호를 보냄
			b, err := ws.Read()
			if err != nil {
				return
			}
			var m inMsg
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			if m.T == "np" { // 지금 재생 중 (폰 미디어 탭의 재생/멈춤 모양·제목) — 몇 초 걸릴 수 있어 입력을 막지 않게 따로
				if npBusy.CompareAndSwap(false, true) {
					go func() {
						defer npBusy.Store(false)
						b, _ := json.Marshal(nowPlaying())
						ws.WriteText(b)
					}()
				}
				continue
			}
			if out := s.handle(m); out != nil {
				ws.WriteText(out)
			}
		}
	})
	// 연결 창: 설정과 지금 연결된 폰
	mux.HandleFunc("/api/pc/state", func(w http.ResponseWriter, r *http.Request) {
		st := pcSettings()
		rm.Lock()
		auto := rm.AutoStart
		rm.Unlock()
		host, _ := os.Hostname()
		writeJSON(w, map[string]any{"version": appVersion, "ptrScale": st.PtrScale, "notify": st.Notify, "autoStart": auto, "online": onlineIDs(), "onlineBT": onlineBT(), "pc": host, "bt": btStatus()})
	})
	mux.HandleFunc("/api/pc/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		var b struct {
			PtrScale  *float64
			Notify    *bool
			AutoStart *bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		pcs.Lock()
		if b.PtrScale != nil {
			pcs.PtrScale = clampScale(*b.PtrScale)
		}
		if b.Notify != nil {
			pcs.Notify = *b.Notify
		}
		saveSettingsLocked()
		pcs.Unlock()
		if b.AutoStart != nil {
			rm.Lock()
			rm.AutoStart = *b.AutoStart
			rmSaveLocked()
			rm.Unlock()
			standbyApply()
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func peerList() []map[string]any { return rmPeers() }
