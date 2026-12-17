//go:build !windows

package main

import (
	"net"
	"os"
	"time"
)

// Windows가 아니면 블루투스 없음. 시험용: MINEREMOTE_BTUDP=127.0.0.1:포트 이면 UDP 패킷을 BLE 패킷처럼 주고받음
func btPlatformStart(m *btMux) {
	addr := os.Getenv("MINEREMOTE_BTUDP")
	if addr == "" {
		btSetStatus("off", "이 PC에서는 블루투스를 쓸 수 없어요")
		return
	}
	la, _ := net.ResolveUDPAddr("udp", addr)
	c, err := net.ListenUDP("udp", la)
	if err != nil {
		btSetStatus("off", err.Error())
		return
	}
	var peer *net.UDPAddr
	m.send = func(p []byte) error {
		if peer == nil {
			return nil
		}
		_, err := c.WriteToUDP(p, peer)
		time.Sleep(btTestPace) // BLE 알림처럼 천천히 (UDP는 받는 쪽이 넘치면 버림)
		return err
	}
	btSetStatus("on", "")
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			peer = from
			m.onPacket(buf[:n])
		}
	}()
}

var btTestPace = func() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("MINEREMOTE_BTPACE")); err == nil {
		return d
	}
	return 200 * time.Microsecond
}()
