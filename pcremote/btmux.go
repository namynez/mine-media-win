package main

// ===== 블루투스(BLE)로 폰 앱(Mine 리모컨)과 연결: 여러 TCP 연결을 BLE 하나로 =====
// 폰 앱이 폰 안에 작은 주소(127.0.0.1:임의 포트)를 열고, 그 주소로 들어오는 연결을 BLE로 보내면
// 여기서 이 PC의 리모컨 주소(127.0.0.1:37882)에 그대로 이어 줌 → 웹 화면·웹소켓·쿠키가 Wi-Fi 때와 똑같이 동작.
//
// 패킷(양쪽 같음): [순번 2바이트][종류 1][연결 번호 2][내용…]
//   종류 1 HELLO(폰→PC: {"mtu":N} / PC→폰: 정보) · 2 OPEN · 3 DATA(deflate로 줄인 바이트) · 4 CLOSE · 5 PING/PONG
// Windows는 폰이 쓴 패킷을 순서가 바뀐 채 알려 줄 수 있어서 순번으로 다시 줄 세움.
// 내용은 연결마다 deflate(raw)로 줄여서 보냄 (화면 HTML·JSON은 4~5배 작아짐).

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

const (
	btHello = 1
	btOpen  = 2
	btData  = 3
	btClose = 4
	btPing  = 5

	btHdr = 5
)

type btStream struct {
	id        uint16
	in        chan []byte // 폰에서 온 (줄인) 바이트
	out       [][]byte    // 폰으로 보낼 패킷 (순번은 보낼 때)
	conn      net.Conn
	closed    bool
	sentClose bool
}

type btMux struct {
	mu      sync.Mutex
	cond    *sync.Cond
	send    func([]byte) error
	target  string
	maxPay  int
	expect  uint16
	pend    map[uint16][]byte
	started bool
	streams map[uint16]*btStream
	order   []uint16 // 보낼 차례 (돌아가며)
	rr      int
	ctrl    [][]byte
	txSeq   uint16
	lastRx  time.Time
	session int
	info    func() []byte
	onState func(connected bool)
}

func newBtMux(send func([]byte) error, target string, info func() []byte) *btMux {
	m := &btMux{send: send, target: target, maxPay: 15, pend: map[uint16][]byte{}, streams: map[uint16]*btStream{}, info: info}
	m.cond = sync.NewCond(&m.mu)
	go m.sender()
	go m.watchdog()
	return m
}

func btPacket(typ byte, sid uint16, pay []byte) []byte {
	p := make([]byte, btHdr+len(pay))
	p[2] = typ
	binary.BigEndian.PutUint16(p[3:], sid)
	copy(p[btHdr:], pay)
	return p
}

// 폰이 쓴 패킷 하나 (BLE 쓰기 이벤트에서)
func (m *btMux) onPacket(p []byte) {
	if len(p) < btHdr {
		return
	}
	p = append([]byte(nil), p...)
	seq := binary.BigEndian.Uint16(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastRx = time.Now()
	if p[2] == btHello {
		m.resetLocked()
		m.started = true
		m.expect = seq + 1
		var h struct{ Mtu int }
		json.Unmarshal(p[btHdr:], &h)
		pay := h.Mtu - 3 - btHdr
		if pay < 15 {
			pay = 15
		}
		if pay > 507 {
			pay = 507
		}
		m.maxPay = pay
		m.session++
		m.ctrl = append(m.ctrl, btPacket(btHello, 0, m.info()))
		m.cond.Broadcast()
		logf("블루투스: 폰 연결 (한 번에 %d바이트)", pay)
		if m.onState != nil {
			go m.onState(true)
		}
		return
	}
	if !m.started {
		return
	}
	if seq != m.expect {
		if d := seq - m.expect; d < 2048 { // 앞으로 올 것: 잠시 맡아 둠
			m.pend[seq] = p
		}
		return
	}
	m.handleLocked(p)
	m.expect++
	for {
		q, ok := m.pend[m.expect]
		if !ok {
			break
		}
		delete(m.pend, m.expect)
		m.handleLocked(q)
		m.expect++
	}
}

func (m *btMux) handleLocked(p []byte) {
	typ, sid, pay := p[2], binary.BigEndian.Uint16(p[3:]), p[btHdr:]
	switch typ {
	case btOpen:
		if old := m.streams[sid]; old != nil {
			m.closeLocked(old, false)
		}
		s := &btStream{id: sid, in: make(chan []byte, 4096)}
		m.streams[sid] = s
		found := false
		for _, x := range m.order {
			found = found || x == sid
		}
		if !found {
			m.order = append(m.order, sid)
		}
		go m.run(s, m.session)
	case btData:
		if s := m.streams[sid]; s != nil && !s.closed {
			select {
			case s.in <- pay:
			default: // 너무 밀림: 끊음
				m.closeLocked(s, true)
			}
		}
	case btClose:
		if s := m.streams[sid]; s != nil {
			s.sentClose = true // 폰이 닫음: 다시 알리지 않음
			m.closeLocked(s, false)
		}
	case btPing:
		m.ctrl = append(m.ctrl, btPacket(btPing, 0, nil))
		m.cond.Broadcast()
	}
}

// 연결 하나: PC 리모컨 주소에 붙고 양쪽으로 이어 줌
func (m *btMux) run(s *btStream, session int) {
	c, err := net.DialTimeout("tcp", m.target, 3*time.Second)
	m.mu.Lock()
	if err != nil || s.closed || session != m.session {
		if c != nil {
			c.Close()
		}
		m.closeLocked(s, true)
		m.mu.Unlock()
		return
	}
	s.conn = c
	m.mu.Unlock()

	// 폰 → PC: 풀어서 씀
	pr, pw := io.Pipe()
	go func() {
		for b := range s.in {
			if _, err := pw.Write(b); err != nil {
				break
			}
		}
		pw.Close()
	}()
	go func() {
		fr := flate.NewReader(pr)
		io.Copy(c, fr)
		pr.CloseWithError(io.EOF)
	}()

	// PC → 폰: 줄여서 잘라 보냄
	var bb bytes.Buffer
	fw, _ := flate.NewWriter(&bb, 5)
	buf := make([]byte, 16384)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			fw.Write(buf[:n])
			fw.Flush()
			if !m.queue(s, bb.Bytes()) {
				break
			}
			bb.Reset()
		}
		if err != nil {
			break
		}
	}
	m.mu.Lock()
	m.closeLocked(s, true)
	m.mu.Unlock()
}

// 보낼 데이터를 패킷으로 잘라 줄 세움 (너무 쌓이면 기다림). 연결이 닫혔으면 false
func (m *btMux) queue(s *btStream, data []byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(data) > 0 {
		for len(s.out) > 64 && !s.closed {
			m.cond.Broadcast() // 보내는 쪽을 깨우고 기다림
			m.cond.Wait()
		}
		if s.closed {
			return false
		}
		n := m.maxPay
		if n > len(data) {
			n = len(data)
		}
		s.out = append(s.out, btPacket(btData, s.id, data[:n]))
		data = data[n:]
	}
	m.cond.Broadcast()
	return true
}

func (m *btMux) closeLocked(s *btStream, notify bool) {
	if s.closed {
		return
	}
	s.closed = true
	close(s.in)
	if s.conn != nil {
		s.conn.Close()
	}
	if notify && !s.sentClose {
		s.sentClose = true
		s.out = append(s.out, btPacket(btClose, s.id, nil)) // 남은 데이터 뒤에
	}
	if len(s.out) == 0 {
		m.dropLocked(s.id)
	}
	m.cond.Broadcast()
}

func (m *btMux) dropLocked(id uint16) {
	if s := m.streams[id]; s != nil && s.closed && len(s.out) == 0 {
		delete(m.streams, id)
		for i, x := range m.order {
			if x == id {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
	}
}

// 새 폰 연결(또는 오래 조용함): 모든 연결 정리
func (m *btMux) resetLocked() {
	for _, s := range m.streams {
		s.sentClose = true
		m.closeLocked(s, false)
		s.out = nil
	}
	m.streams = map[uint16]*btStream{}
	m.order = nil
	m.ctrl = nil
	m.pend = map[uint16][]byte{}
	m.cond.Broadcast()
}

// 한 줄로 보냄: 제어 패킷 먼저, 그다음 연결들을 돌아가며 한 패킷씩 (큰 화면 받는 중에도 입력이 밀리지 않게)
func (m *btMux) sender() {
	for {
		m.mu.Lock()
		var p []byte
		for p == nil {
			if len(m.ctrl) > 0 {
				p, m.ctrl = m.ctrl[0], m.ctrl[1:]
				break
			}
			for i := 0; i < len(m.order) && p == nil; i++ {
				m.rr = (m.rr + 1) % len(m.order)
				id := m.order[m.rr]
				s := m.streams[id]
				if s != nil && len(s.out) > 0 {
					p, s.out = s.out[0], s.out[1:]
					if len(s.out) == 0 {
						s.out = nil
						if s.closed {
							m.dropLocked(id)
						}
					}
					m.cond.Broadcast()
				}
			}
			if p == nil {
				m.cond.Wait()
			}
		}
		binary.BigEndian.PutUint16(p, m.txSeq)
		m.txSeq++
		m.mu.Unlock()
		if err := m.send(p); err != nil {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// 폰이 15초마다 PING을 보냄: 1분 넘게 아무것도 없으면 폰이 떠난 것으로 보고 정리
func (m *btMux) watchdog() {
	for {
		time.Sleep(10 * time.Second)
		m.mu.Lock()
		if m.started && time.Since(m.lastRx) > 60*time.Second {
			logf("블루투스: 폰 응답 없음 → 연결 정리")
			m.resetLocked()
			m.started = false
			if m.onState != nil {
				go m.onState(false)
			}
		}
		m.mu.Unlock()
	}
}

func btInfoJSON() []byte {
	host, _ := os.Hostname()
	b, _ := json.Marshal(map[string]any{"app": remoteAppName, "name": host, "ver": appVersion})
	return b
}

// 폰이 떠남 (구독이 사라짐): 연결 정리
func (m *btMux) dropPhone() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		m.resetLocked()
		m.started = false
	}
}
