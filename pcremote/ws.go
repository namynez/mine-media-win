package main

// 작은 WebSocket 서버 (표준 라이브러리만). 폰 → PC 입력을 지연 없이 보내는 통로.
// 글자(텍스트) 메시지만 쓰고, 조각 나뉜 메시지·ping/pong·close를 처리함.

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

type wsConn struct {
	c   net.Conn
	br  *bufio.Reader
	wmu sync.Mutex
}

var errWSClosed = errors.New("websocket closed")

func wsAccept(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

func headerHas(r *http.Request, name, token string) bool {
	for _, v := range r.Header.Values(name) {
		for _, p := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), token) {
				return true
			}
		}
	}
	return false
}

// 같은 주소의 페이지에서 연 연결만 받음 (다른 사이트가 폰 브라우저를 통해 몰래 붙지 못하게)
func wsSameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true // 브라우저가 아닌 시험 도구
	}
	if strings.EqualFold(o, "http://"+r.Host) {
		return true
	}
	// 이름 주소로 연 화면이 이름을 못 찾을 때 IP 주소로 다시 붙는 경우: 이 프로그램의 이름 주소·IP 주소 화면만 허용
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" || u.Port() != strconv.Itoa(remotePort) {
		return false
	}
	h := strings.ToLower(u.Hostname())
	ok := []string{mdnsHost(), "localhost", "127.0.0.1"}
	ok = append(ok, lanIPs()...)
	for _, x := range ok {
		if x != "" && h == strings.ToLower(strings.TrimSuffix(x, ".")) {
			return true
		}
	}
	return false
}

func wsUpgrade(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if r.Method != http.MethodGet || !headerHas(r, "Connection", "upgrade") || !headerHas(r, "Upgrade", "websocket") {
		http.Error(w, "websocket only", http.StatusBadRequest)
		return nil, errors.New("not a websocket request")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "bad websocket version", http.StatusBadRequest)
		return nil, errors.New("bad version")
	}
	if !wsSameOrigin(r) {
		http.Error(w, "origin", http.StatusForbidden)
		return nil, errors.New("cross origin")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack", http.StatusInternalServerError)
		return nil, errors.New("no hijacker")
	}
	c, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Time{})
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + wsAccept(key) + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		c.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		c.Close()
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	return &wsConn{c: c, br: rw.Reader}, nil
}

// 다음 글자 메시지 (제어 프레임은 여기서 처리)
func (ws *wsConn) Read() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(ws.br, h[:]); err != nil {
			return nil, err
		}
		fin := h[0]&0x80 != 0
		op := h[0] & 0x0F
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7F)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(ws.br, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(ws.br, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if !masked { // 브라우저 → 서버는 반드시 가려서 보냄
			return nil, errors.New("unmasked frame")
		}
		if n > 64<<10 || uint64(len(msg))+n > 256<<10 {
			ws.close(1009)
			return nil, errors.New("message too big")
		}
		var mk [4]byte
		if _, err := io.ReadFull(ws.br, mk[:]); err != nil {
			return nil, err
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(ws.br, p); err != nil {
			return nil, err
		}
		for i := range p {
			p[i] ^= mk[i&3]
		}
		switch op {
		case 0x8: // close
			ws.close(1000)
			return nil, errWSClosed
		case 0x9: // ping → pong
			ws.write(0xA, p)
			continue
		case 0xA: // pong
			continue
		case 0x1, 0x2, 0x0:
			msg = append(msg, p...)
			if fin {
				return msg, nil
			}
		default:
			return nil, errors.New("bad opcode")
		}
	}
}

func (ws *wsConn) write(op byte, p []byte) error {
	ws.wmu.Lock()
	defer ws.wmu.Unlock()
	h := []byte{0x80 | op}
	switch n := len(p); {
	case n < 126:
		h = append(h, byte(n))
	case n < 1<<16:
		h = append(h, 126, byte(n>>8), byte(n))
	default:
		h = append(h, 127)
		h = binary.BigEndian.AppendUint64(h, uint64(n))
	}
	ws.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := ws.c.Write(append(h, p...)); err != nil {
		return err
	}
	return nil
}

func (ws *wsConn) WriteText(p []byte) error { return ws.write(0x1, p) }

func (ws *wsConn) close(code uint16) {
	ws.write(0x8, []byte{byte(code >> 8), byte(code)})
}

func (ws *wsConn) Close() error { return ws.c.Close() }
