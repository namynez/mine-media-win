//go:build windows

package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// Windows: 5353번은 Windows 자체 이름 서비스(svchost)가 먼저 쥐고 있어서, 전체 주소(0.0.0.0)로
// 같이 붙으면 들어오는 질문을 Windows가 다 가져가고 우리 쪽엔 안 옴.
// 그래서 이 네트워크의 PC 주소(예: 192.168.55.130:5353)에 직접 붙어서 받음 (더 구체적인 쪽이 먼저 받음).
// 예비로 전체 주소에도 붙어 둠. 대답은 주소에 직접 붙은 소켓에서 5353번으로 보냄.
func mdnsOpen(in *net.Interface, ip net.IP) (conns []*net.UDPConn, names []string, out *net.UDPConn, err error) {
	var ip4 [4]byte
	copy(ip4[:], ip.To4())
	lc := net.ListenConfig{Control: func(network, address string, rc syscall.RawConn) error {
		return rc.Control(func(fd uintptr) {
			syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		})
	}}
	if pc, e := lc.ListenPacket(context.Background(), "udp4", (&net.UDPAddr{IP: ip, Port: 5353}).String()); e != nil {
		logf("mdns: %s:5353 직접 받기 실패: %v", ip, e)
	} else {
		c := pc.(*net.UDPConn)
		var jerr error
		if rc, e := c.SyscallConn(); e == nil {
			rc.Control(func(fd uintptr) {
				mreq := &syscall.IPMreq{Multiaddr: [4]byte{224, 0, 0, 251}, Interface: ip4}
				jerr = syscall.SetsockoptIPMreq(syscall.Handle(fd), syscall.IPPROTO_IP, syscall.IP_ADD_MEMBERSHIP, mreq)
			})
		}
		if jerr != nil {
			logf("mdns: %s 그룹 가입 실패: %v", ip, jerr)
			c.Close()
		} else {
			setMcastIf(c, ip)
			conns = append(conns, c)
			names = append(names, "주소")
			out = c
		}
	}
	if c, e := net.ListenMulticastUDP("udp4", in, mdnsGroup); e == nil {
		setMcastIf(c, ip)
		conns = append(conns, c)
		names = append(names, "전체")
		if out == nil {
			out = c
		}
	} else if len(conns) == 0 {
		return nil, nil, nil, e
	}
	return conns, names, out, nil
}

func setMcastIf(c *net.UDPConn, ip net.IP) error {
	rc, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var a [4]byte
	copy(a[:], ip.To4())
	return rc.Control(func(fd uintptr) {
		h := syscall.Handle(fd)
		syscall.SetsockoptInet4Addr(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, a)
		syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
		syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_TTL, 255)
	})
}

// 진단: 이 프로그램에 걸린 Windows 방화벽 규칙과 방화벽 기본 설정을 기록
func mdnsFirewallDiag() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	ps := `[Console]::OutputEncoding=[Text.Encoding]::UTF8
$exe='` + strings.ReplaceAll(exe, "'", "''") + `'
Get-NetFirewallProfile | ForEach-Object { 'profile ' + $_.Name + ' on=' + $_.Enabled + ' in=' + $_.DefaultInboundAction + ' allowIn=' + $_.AllowInboundRules + ' local=' + $_.AllowLocalFirewallRules }
Get-NetConnectionProfile | ForEach-Object { 'net ' + $_.InterfaceAlias + ' = ' + $_.NetworkCategory }
Get-NetFirewallApplicationFilter | Where-Object { $_.Program -ieq $exe } | ForEach-Object {
  $r = $_ | Get-NetFirewallRule
  $p = $r | Get-NetFirewallPortFilter
  $a = $r | Get-NetFirewallAddressFilter
  'rule ' + $r.DisplayName + ' | ' + $r.Direction + ' ' + $r.Action + ' on=' + $r.Enabled + ' prof=' + $r.Profile + ' ' + $p.Protocol + ' port=' + ($p.LocalPort -join ',') + ' remote=' + ($a.RemoteAddress -join ',')
}
Get-CimInstance Win32_Service -ErrorAction SilentlyContinue | Where-Object { $_.PathName -match 'mDNSResponder' } | ForEach-Object { 'mdns-service ' + $_.Name + ' / ' + $_.DisplayName + ' / ' + $_.State + ' / ' + $_.PathName }
foreach ($f in @("$env:SystemRoot\System32\dnssd.dll", "$env:SystemRoot\SysWOW64\dnssd.dll", "$env:ProgramFiles\Bonjour\dnssd.dll", "${env:ProgramFiles(x86)}\Bonjour\dnssd.dll")) { if (Test-Path $f) { 'dnssd ' + $f } }
Get-NetTCPConnection -LocalPort 5354 -State Listen -ErrorAction SilentlyContinue | ForEach-Object { 'bonjour-ipc ' + $_.LocalAddress + ':5354 pid=' + $_.OwningProcess }
Get-NetUDPEndpoint -LocalPort 5353 -ErrorAction SilentlyContinue | ForEach-Object { 'udp5353 ' + $_.LocalAddress + ' pid=' + $_.OwningProcess + ' ' + (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName }`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		logf("mdns 진단: 방화벽 확인 실패: %v", err)
		return
	}
	rules := 0
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "rule ") {
			rules++
		}
		logf("mdns 진단: %s", l)
	}
	if rules == 0 {
		logf("mdns 진단: 이 프로그램(%s)의 방화벽 규칙이 없음", exe)
	}
}
