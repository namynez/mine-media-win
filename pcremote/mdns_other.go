//go:build !windows

package main

import (
	"context"
	"net"
	"syscall"
)

func mdnsOpen(in *net.Interface, ip net.IP) (conns []*net.UDPConn, names []string, out *net.UDPConn, err error) {
	c, err := net.ListenMulticastUDP("udp4", in, mdnsGroup)
	if err != nil {
		return nil, nil, nil, err
	}
	o, err := mcastSender(c, ip)
	if err != nil {
		c.Close()
		return nil, nil, nil, err
	}
	return []*net.UDPConn{c}, []string{"그룹"}, o, nil
}

// 리눅스 등: 받는 소켓은 그룹 주소에 묶여 있어서, 이 주소:5353에 따로 묶은 소켓으로 보냄
func mcastSender(c *net.UDPConn, ip net.IP) (*net.UDPConn, error) {
	var a [4]byte
	copy(a[:], ip.To4())
	lc := net.ListenConfig{Control: func(network, address string, rc syscall.RawConn) error {
		return rc.Control(func(fd uintptr) {
			syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
			syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, 0xf /*SO_REUSEPORT*/, 1)
			syscall.SetsockoptInet4Addr(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, a)
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
		})
	}}
	pc, err := lc.ListenPacket(context.Background(), "udp4", (&net.UDPAddr{IP: ip, Port: 5353}).String())
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

func setMcastIf(c *net.UDPConn, ip net.IP) error {
	rc, err := c.SyscallConn()
	if err != nil {
		return err
	}
	return rc.Control(func(fd uintptr) {
		syscall.SetsockoptInet4Addr(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, [4]byte(ip.To4()))
	})
}

func mdnsFirewallDiag() {}
