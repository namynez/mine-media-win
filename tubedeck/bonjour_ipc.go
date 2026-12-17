package main

// Bonjour(mDNSResponder)에 이 PC 안에서 직접 이름 등록하기 (dnssd.dll 없이).
// Windows의 Bonjour는 127.0.0.1:5354에서 프로그램의 요청을 받음 (Apple·블리자드 등이 깔아 두는 Bonjour 공통).
// 연결을 열어 둔 동안만 등록이 유지되고, 연결을 닫으면 Bonjour가 지움.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	bjOpConnection = 1 // connection_request
	bjOpRegRecord  = 2 // reg_record_request
	bjFlagUnique   = 0x20
)

// 머리글 28바이트: version, datalen, ipc_flags, op, client_context(8), reg_index — 모두 네트워크 바이트 순서
func bjHeader(op, datalen, regIndex uint32) []byte {
	h := make([]byte, 28)
	binary.BigEndian.PutUint32(h[0:], 1)
	binary.BigEndian.PutUint32(h[4:], datalen)
	binary.BigEndian.PutUint32(h[8:], 0)
	binary.BigEndian.PutUint32(h[12:], op)
	binary.BigEndian.PutUint32(h[16:], 0x4D4D) // 아무 값 (이 프로그램 표시)
	binary.BigEndian.PutUint32(h[20:], regIndex)
	binary.BigEndian.PutUint32(h[24:], regIndex)
	return h
}

func bjReadErr(r io.Reader) error {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return err
	}
	if e := int32(binary.BigEndian.Uint32(b[:])); e != 0 {
		return fmt.Errorf("Bonjour 오류 %d", e)
	}
	return nil
}

// Bonjour 오류 번호 뜻
func bjErrName(e int32) string {
	switch e {
	case -65548:
		return "이름이 다른 기기와 겹침"
	case -65540:
		return "잘못된 요청"
	case -65563:
		return "Bonjour 서비스가 멈춤"
	}
	return fmt.Sprintf("오류 %d", e)
}

// ifIndex 네트워크에서 names → ip (A 레코드).
// 돌려받는 것: 지우기(연결을 닫음), 등록이 풀리면 닫히는 채널
func bonjourIPCRegister(ifIndex int, ip net.IP, names []string) (func(), <-chan struct{}, error) {
	ip4 := ip.To4()
	if ip4 == nil {
		return nil, nil, errors.New("IPv4 아님")
	}
	c, err := net.DialTimeout("tcp", "127.0.0.1:5354", time.Second)
	if err != nil {
		return nil, nil, err
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(bjHeader(bjOpConnection, 0, 0)); err != nil {
		c.Close()
		return nil, nil, err
	}
	if err := bjReadErr(c); err != nil {
		c.Close()
		return nil, nil, fmt.Errorf("연결 요청: %w", err)
	}
	n := 0
	for i, name := range names {
		// 결과(오류 번호)는 Bonjour가 따로 붙여 오는 연결로 알려 줌 → 받을 자리를 잠깐 엶
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := uint16(ln.Addr().(*net.TCPAddr).Port)
		var d []byte
		d = binary.BigEndian.AppendUint16(d, port)
		d = binary.BigEndian.AppendUint32(d, bjFlagUnique)
		d = binary.BigEndian.AppendUint32(d, uint32(ifIndex))
		d = append(d, name+"."...)
		d = append(d, 0)
		d = binary.BigEndian.AppendUint16(d, 1) // A
		d = binary.BigEndian.AppendUint16(d, 1) // IN
		d = binary.BigEndian.AppendUint16(d, 4)
		d = append(d, ip4...)
		d = binary.BigEndian.AppendUint32(d, 3600)
		msg := append(bjHeader(bjOpRegRecord, uint32(len(d)), uint32(i+1)), d...)
		if _, err := c.Write(msg); err != nil {
			ln.Close()
			break
		}
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
		ec, err := ln.Accept()
		ln.Close()
		if err != nil {
			logf("mdns: Bonjour가 %s 등록 결과를 보내지 않음: %v", name, err)
			continue
		}
		ec.SetDeadline(time.Now().Add(3 * time.Second))
		err = bjReadErr(ec)
		ec.Close()
		if err != nil {
			logf("mdns: Bonjour에 %s 등록 실패: %v", name, err)
			continue
		}
		n++
	}
	if n == 0 {
		c.Close()
		return nil, nil, errors.New("등록된 이름 없음")
	}
	c.SetDeadline(time.Time{})
	dead := make(chan struct{})
	// Bonjour가 보내는 등록 결과(이름 확인이 끝난 뒤 성공/겹침 등)를 읽어 기록. 연결이 끊기면 등록도 풀린 것
	go func() {
		defer close(dead)
		okLogged := false
		for {
			var h [28]byte
			if _, err := io.ReadFull(c, h[:]); err != nil {
				return
			}
			n := binary.BigEndian.Uint32(h[4:8])
			if n > 1<<16 {
				return
			}
			body := make([]byte, n)
			if _, err := io.ReadFull(c, body); err != nil {
				return
			}
			if len(body) >= 12 { // flags(4) · interfaceIndex(4) · error(4)
				if e := int32(binary.BigEndian.Uint32(body[8:12])); e != 0 {
					logf("mdns: Bonjour 등록 결과: %s (%s)", bjErrName(e), ip)
					if e == -65548 { // 겹침: 이 등록은 무효 → 끊고 우리가 직접 대답
						c.Close()
						return
					}
				} else if !okLogged {
					okLogged = true
					logf("mdns: Bonjour가 이름 확인을 마치고 대답 시작 (%s)", ip)
				}
			}
		}
	}()
	return func() { c.Close() }, dead, nil
}
