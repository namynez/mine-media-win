package main

// ===== 이름 주소 (mDNS): http://mine-<PC이름>.local:포트 =====
// 공유기가 PC 주소(IP)를 바꿔도(DHCP) 폰에서 같은 주소로 들어올 수 있게, 같은 네트워크 안에서
// '이 이름은 이 PC'라고 대답함 (아이폰·맥·최근 안드로이드는 .local 이름을 이 방식으로 찾음).
// 같은 이름 주소로 계속 들어오니 폰에 저장된 기기 열쇠·홈 화면 아이콘도 그대로 쓸 수 있음.

import (
	"encoding/binary"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var mdns = struct {
	sync.Mutex
	name    string // 실제로 주고받는 이름 (영문 꼴. 한글이면 xn--… 꼴): 주소·QR 코드에 씀
	show    string // 화면에 보여 줄 이름 (한글 그대로)
	ok      bool
	started map[string]bool // 대답하고 있는 주소
}{started: map[string]bool{}}

// PC 이름으로 이름 주소를 만듦. 한글 등도 그대로 씀
// 예: DESKTOP-7K2ABCD → mine-desktop-7k2abcd.local / 김무찬 → mine-김무찬.local (주고받을 때는 xn--mine--….local)
func mdnsName() (show, ascii string) {
	h, _ := os.Hostname()
	return mdnsNameFor(h)
}

func mdnsNameFor(h string) (show, ascii string) {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(h) {
		if r < 0x80 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') || r >= 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	label := strings.Trim(b.String(), "-")
	if label == "" {
		label = "pc"
	}
	// 한 마디는 영문 꼴로 63글자까지: 넘으면 뒤에서부터 줄임
	rs := []rune("mine-" + label)
	for len(rs) > 6 {
		if a := idnaLabel(string(rs)); len(a) <= 63 {
			break
		}
		rs = rs[:len(rs)-1]
	}
	l := strings.TrimRight(string(rs), "-")
	return l + ".local", idnaLabel(l) + ".local"
}

// 영문·숫자·하이픈만 있으면 그대로, 아니면 xn--(퓨니코드). 브라우저가 한글 주소를 바꾸는 방식과 같음
func idnaLabel(l string) string {
	for _, r := range l {
		if r >= 0x80 {
			return "xn--" + punycode(l)
		}
	}
	return l
}

// RFC 3492 퓨니코드
func punycode(s string) string {
	const base, tmin, tmax, skew, damp = 36, 1, 26, 38, 700
	rs := []rune(s)
	var out []byte
	for _, r := range rs {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	digit := func(d int) byte {
		if d < 26 {
			return byte('a' + d)
		}
		return byte('0' + d - 26)
	}
	adapt := func(delta, num int, first bool) int {
		if first {
			delta /= damp
		} else {
			delta /= 2
		}
		delta += delta / num
		k := 0
		for delta > ((base-tmin)*tmax)/2 {
			delta /= base - tmin
			k += base
		}
		return k + (base-tmin+1)*delta/(delta+skew)
	}
	n, delta, bias := rune(128), 0, 72
	for h < len(rs) {
		m := rune(0x7fffffff)
		for _, r := range rs {
			if r >= n && r < m {
				m = r
			}
		}
		delta += int(m-n) * (h + 1)
		n = m
		for _, r := range rs {
			if r < n {
				delta++
			}
			if r == n {
				q := delta
				for k := base; ; k += base {
					t := k - bias
					if t < tmin {
						t = tmin
					} else if t > tmax {
						t = tmax
					}
					if q < t {
						break
					}
					out = append(out, digit(t+(q-t)%(base-t)))
					q = (q - t) / (base - t)
				}
				out = append(out, digit(q))
				bias = adapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out)
}

// 대답하고 있으면 이름(영문 꼴: 주소·QR용), 아니면 ""
func mdnsHost() string {
	mdns.Lock()
	defer mdns.Unlock()
	if !mdns.ok {
		return ""
	}
	return mdns.name
}

// 화면에 보여 줄 이름 (한글 그대로)
func mdnsHostShow() string {
	mdns.Lock()
	defer mdns.Unlock()
	if !mdns.ok {
		return ""
	}
	return mdns.show
}

func startMDNS() {
	show, ascii := mdnsName()
	mdns.Lock()
	mdns.name, mdns.show = ascii, show
	mdns.Unlock()
	go mdnsFirewallDiag()
	go func() {
		said := false
		for i := 0; ; i++ {
			// 같은 PC의 Mine-Media 프로그램(음악·TubeDeck·PC 리모컨)은 이름이 같아서 하나만 대답하면 됨.
			// 여럿이 같은 자리(5353번)에서 받으려 하면 Windows가 질문을 엉뚱한 쪽에만 주기도 해서 한 프로그램만 맡음
			if mdnsLead() {
				if i%3 == 0 { // 45초마다 (핫스팟을 나중에 켜는 경우 등)
					mdnsScan()
				}
				said = false
			} else {
				if !said {
					logf("mdns: 다른 Mine-Media 프로그램이 이름 주소에 대답하는 중 (이 프로그램은 쉼, 그 프로그램이 꺼지면 이어받음)")
					said = true
				}
				mdns.Lock()
				mdns.ok = true // 이름은 같으므로 주소는 그대로 보여 줌
				mdns.Unlock()
			}
			time.Sleep(15 * time.Second)
		}
	}()
}

// 이름 대답을 맡은 프로그램 표시 (이 PC 안에서만 여는 자리를 잡아 둠)
var mdnsLeadLn net.Listener

func mdnsLead() bool {
	if mdnsLeadLn != nil {
		return true
	}
	ln, err := net.Listen("tcp", "127.0.0.1:37800")
	if err != nil {
		return false
	}
	mdnsLeadLn = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	logf("mdns: 이 프로그램이 이름 주소에 대답을 맡음")
	return true
}

func mdnsScan() {
	ifs, _ := net.Interfaces()
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 || in.Flags&net.FlagMulticast == 0 {
			continue
		}
		if mdnsVirtual(in.Name) {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			ip := ipn.IP.To4()
			mdns.Lock()
			done := mdns.started[ip.String()]
			if !done {
				mdns.started[ip.String()] = true
			}
			mdns.Unlock()
			if done {
				continue
			}
			ifc := in
			go mdnsServe(&ifc, ip, &net.IPNet{IP: ip.Mask(ipn.Mask), Mask: ipn.Mask})
		}
	}
}

// 가상 네트워크(WSL·Hyper-V·VPN·Hamachi 등)에는 이름 주소를 알리지 않음.
// 폰이 닿을 수 없는 주소(예: WSL의 172.23.x.x)가 이름의 주소로 섞여 들어가면,
// 폰이 그 주소를 골랐을 때 접속이 안 되고(가끔 되고 가끔 안 됨), Bonjour가 '이름 겹침'으로 등록을 풀기도 함
func mdnsVirtual(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"vethernet", "virtualbox", "vmware", "hyper-v", "wsl", "docker", "vpn", "tailscale", "zerotier", "hamachi", "bluetooth", "npcap", "loopback"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

func mdnsServe(in *net.Interface, ip net.IP, subnet *net.IPNet) {
	defer func() { mdns.Lock(); delete(mdns.started, ip.String()); mdns.Unlock() }()
	// 받는 소켓들(운영체제마다 다름)과, 대답을 보낼 소켓(반드시 5353번 포트에서 보내야 함:
	// 아이폰 등은 다른 포트에서 온 mDNS 대답을 무시)
	conns, names, out, err := mdnsOpen(in, ip)
	if err != nil {
		logf("mdns: %s(%s) 대기 실패: %v", in.Name, ip, err)
		return
	}
	done := make(chan struct{})
	defer func() {
		close(done)
		for _, c := range conns {
			c.Close()
		}
		if out != nil {
			out.Close()
		}
	}()
	mdns.Lock()
	mdns.ok = true
	name, show := mdns.name, mdns.show
	mdns.Unlock()
	// 한글 이름이면 두 꼴(한글·xn--) 모두에 대답 (폰·브라우저마다 묻는 꼴이 다를 수 있음)
	myNames := []string{name}
	if show != name {
		myNames = append(myNames, show)
		logf("mdns: %s (%s) → %s (%s, 받기: %s)", show, name, ip, in.Name, strings.Join(names, "+"))
	} else {
		logf("mdns: %s → %s (%s, 받기: %s)", name, ip, in.Name, strings.Join(names, "+"))
	}
	// Apple Bonjour가 깔린 PC: Bonjour가 질문을 먼저 가져가므로 Bonjour에도 등록해 대신 대답하게 함
	// Apple·블리자드 등의 Bonjour가 깔린 PC: Bonjour가 질문을 먼저 가져가므로 Bonjour에도 등록해 대신 대답하게 함
	// (등록이 풀리면 다시 등록. 이 프로그램도 계속 대답함)
	bjStop := make(chan struct{})
	defer close(bjStop)
	go func() {
		for try := 0; ; try++ {
			stop, dead, err := bonjourIPCRegister(in.Index, ip, myNames)
			if err != nil {
				if try == 0 && !strings.Contains(err.Error(), "refused") {
					logf("mdns: Bonjour 직접 등록 안 됨 (%s): %v", in.Name, err)
				}
				if try == 0 { // dnssd.dll이 있는 Bonjour (Apple 정식 설치)
					s2 := bonjourRegister(in.Index, ip.To4(), myNames)
					<-bjStop
					s2()
				}
				return
			}
			logf("mdns: Bonjour에 이름 등록함 (%s, %s)", in.Name, ip)
			select {
			case <-bjStop:
				stop()
				return
			case <-dead:
				logf("mdns: Bonjour 등록이 풀림 (%s) — 30초 뒤 다시 등록", in.Name)
			}
			select {
			case <-bjStop:
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
	go mdnsSelfTest(in, ip, name)
	go mdnsAnnounce(out, myNames, ip)

	type pkt struct {
		b   []byte
		src *net.UDPAddr
		via int
	}
	ch := make(chan pkt, 64)
	for i, c := range conns {
		go func(i int, c *net.UDPConn) {
			buf := make([]byte, 9000)
			for {
				n, src, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				select {
				case ch <- pkt{append([]byte(nil), buf[:n]...), src, i}:
				case <-done:
					return
				}
			}
		}(i, c)
	}

	answered := false
	legacyLogged := false
	devAsks := 0
	// 진단: 이 네트워크에서 mDNS가 들어오는지, 우리 이름을 묻는 질문이 오는지 기록
	started := time.Now()
	total, foreign, asks := 0, 0, 0
	perVia := make([]int, len(conns))
	summarized := false
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		var p pkt
		select {
		case p = <-ch:
		case <-tick.C:
			if !summarized && time.Since(started) > 90*time.Second {
				summarized = true
				var vs []string
				for i, n := range perVia {
					vs = append(vs, names[i]+" "+strconv.Itoa(n))
				}
				logf("mdns: %s 첫 1분 30초 동안 받은 mDNS %d개 (다른 기기 %d개, 우리 이름 질문 %d개 / %s)", in.Name, total, foreign, asks, strings.Join(vs, ", "))
			}
			if !ifaceHasIP(in.Name, ip) { // 주소가 바뀌었으면 이 대답은 그만
				return
			}
			continue
		}
		src := p.src
		if !subnet.Contains(src.IP) {
			continue // 이 네트워크에서 온 질문에만 이 네트워크 주소로 대답
		}
		total++
		perVia[p.via]++
		if !src.IP.Equal(ip) {
			foreign++
			if foreign == 1 {
				logf("mdns: %s 다른 기기의 mDNS 받기 확인 (%s, %s)", in.Name, src, names[p.via])
			}
		}
		if qs := mdnsQuestions(p.b); qs != "" && strings.Contains(strings.ToLower(qs), "mine-") {
			// 이 PC 자신의 질문은 처음 5개만, 다른 기기(폰)의 질문은 넉넉히 기록 (이름 주소가 안 될 때 원인 찾기용)
			if src.IP.Equal(ip) {
				if asks < 5 {
					asks++
					logf("mdns: %s 에서 질문: %s", src, qs)
				}
			} else if devAsks < 60 {
				devAsks++
				logf("mdns: 다른 기기 %s 의 질문 (%s): %s", src, in.Name, qs)
			}
		}
		if src.Port != 5353 { // 일반 DNS처럼 물어본 경우(안드로이드 등): 일반 DNS 답 모양으로 그 주소에 바로
			if resp, asked := mdnsLegacyReply(p.b, myNames, ip); resp != nil {
				out.WriteToUDP(resp, src)
				if !legacyLogged || (!src.IP.Equal(ip) && devAsks < 60) {
					legacyLogged = true
					logf("mdns: %s 의 일반 DNS식 질문(안드로이드 등)에 대답함 (%s → %s)", src, asked, ip)
				}
			}
			continue
		}
		_, asked, unicast := mdnsQuery(p.b, myNames...)
		if asked == "" {
			continue
		}
		resp := mdnsAnswer(asked, ip) // 물어본 꼴 그대로 대답
		if unicast {
			out.WriteToUDP(resp, src)
		}
		if _, err := out.WriteToUDP(resp, mdnsGroup); err != nil {
			logf("mdns: 대답 보내기 실패: %v", err)
		} else if !answered {
			answered = true
			logf("mdns: %s 질문에 대답함 (%s → %s)", asked, src.IP, ip)
		}
	}
}

// 묻지 않아도 '이 이름은 이 주소'라고 알림 (켤 때 3번, 그 뒤 1분마다).
// 폰은 들은 대답을 기억해 두므로, PC 쪽 받기가 막혀 있어도 이름을 찾을 수 있게 됨
func mdnsAnnounce(out *net.UDPConn, names []string, ip net.IP) {
	for i := 0; ; i++ {
		if !ifaceHasIP("", ip) {
			return
		}
		for _, name := range names {
			if _, err := out.WriteToUDP(mdnsAnswer(name, ip), mdnsGroup); err != nil {
				if i == 0 {
					logf("mdns: 알림 보내기 실패 (%s): %v", ip, err)
				}
				return
			}
		}
		if i < 2 {
			time.Sleep(time.Second)
		} else {
			time.Sleep(30 * time.Second)
		}
	}
}

// 자체 시험: 이 PC에서 우리 이름을 물어보고 대답이 오는지 (받는 소켓이 살아 있는지 확인)
func mdnsSelfTest(in *net.Interface, ip net.IP, name string) {
	time.Sleep(2 * time.Second)
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		logf("mdns: 자체 시험 소켓 실패: %v", err)
		return
	}
	defer c.Close()
	q := []byte{0x12, 0x34, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, l := range strings.Split(name, ".") {
		q = append(q, byte(len(l)))
		q = append(q, l...)
	}
	q = append(q, 0, 0, 1, 0, 1)
	setMcastIf(c, ip)
	c.WriteToUDP(q, mdnsGroup)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 1500)
	n, _, err := c.ReadFromUDP(buf)
	if err != nil || n < 12 {
		logf("mdns: 자체 시험 실패 (%s): 이 PC 안에서도 이름 질문을 못 받음", in.Name)
		return
	}
	logf("mdns: 자체 시험 성공 (%s): 이 PC 안에서는 이름 질문을 받고 대답함", in.Name)
}

// 질문 목록 글자로 (진단용)
func mdnsQuestions(p []byte) string {
	if len(p) < 12 || p[2]&0x80 != 0 {
		return ""
	}
	qd := int(binary.BigEndian.Uint16(p[4:6]))
	off := 12
	var out []string
	for i := 0; i < qd && off < len(p) && i < 6; i++ {
		qn, next, ok := dnsName(p, off)
		if !ok || next+4 > len(p) {
			break
		}
		qt := binary.BigEndian.Uint16(p[next : next+2])
		qc := binary.BigEndian.Uint16(p[next+2 : next+4])
		off = next + 4
		t := map[uint16]string{1: "A", 28: "AAAA", 255: "ANY", 12: "PTR", 33: "SRV", 16: "TXT"}[qt]
		if t == "" {
			t = "type" + strconv.Itoa(int(qt))
		}
		if qc&0x8000 != 0 {
			t += "/QU"
		}
		out = append(out, qn+" "+t)
	}
	return strings.Join(out, ", ")
}

func ifaceHasIP(name string, ip net.IP) bool {
	var addrs []net.Addr
	if name == "" {
		addrs, _ = net.InterfaceAddrs()
	} else {
		in, err := net.InterfaceByName(name)
		if err != nil {
			return false
		}
		addrs, _ = in.Addrs()
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// 질문에 우리 이름의 A(IPv4) 또는 ANY가 있으면 그 이름(물어본 꼴 그대로). unicast = QU 표시(답을 바로 달라는 것)
func mdnsQuery(p []byte, names ...string) (id uint16, asked string, unicast bool) {
	if len(p) < 12 {
		return
	}
	id = binary.BigEndian.Uint16(p[0:2])
	if p[2]&0x80 != 0 { // 답(응답) 패킷
		return
	}
	qd := int(binary.BigEndian.Uint16(p[4:6]))
	off := 12
	for i := 0; i < qd && off < len(p); i++ {
		qn, next, ok := dnsName(p, off)
		if !ok || next+4 > len(p) {
			return
		}
		qt := binary.BigEndian.Uint16(p[next : next+2])
		qc := binary.BigEndian.Uint16(p[next+2 : next+4])
		off = next + 4
		if qt != 1 && qt != 255 {
			continue
		}
		q := strings.TrimSuffix(qn, ".")
		for _, name := range names {
			if strings.EqualFold(q, name) {
				asked = q
				if qc&0x8000 != 0 {
					unicast = true
				}
			}
		}
	}
	return
}

// 5353번이 아닌 포트에서 온 '한 번만 묻는' 질문(RFC 6762 6.7, 안드로이드·리눅스의 일반 DNS 조회)에 줄 답.
// 일반 DNS 답처럼 질문 번호·질문 칸을 그대로 돌려주고, 캐시 갱신 표시 없이 TTL 10초로.
// (질문 칸이 없으면 안드로이드는 답을 버리고 시간이 다 될 때까지 기다림 → 이름 주소 실패)
// AAAA(IPv6)를 물으면 '없음'(답 0개)으로 바로 대답해 기다리지 않게 함
func mdnsLegacyReply(p []byte, names []string, ip net.IP) ([]byte, string) {
	if len(p) < 12 || p[2]&0x80 != 0 || binary.BigEndian.Uint16(p[4:6]) < 1 {
		return nil, ""
	}
	qn, next, ok := dnsName(p, 12)
	if !ok || next+4 > len(p) {
		return nil, ""
	}
	qt := binary.BigEndian.Uint16(p[next : next+2])
	qc := binary.BigEndian.Uint16(p[next+2:next+4]) & 0x7FFF
	q := strings.TrimSuffix(qn, ".")
	match := false
	for _, name := range names {
		if strings.EqualFold(q, name) {
			match = true
		}
	}
	if !match || (qc != 1 && qc != 255) {
		return nil, ""
	}
	an := 0
	switch qt {
	case 1, 255:
		an = 1
	case 28:
	default:
		return nil, ""
	}
	b := []byte{p[0], p[1], 0x84 | p[2]&0x01, 0, 0, 1, 0, byte(an), 0, 0, 0, 0}
	for _, l := range strings.Split(q, ".") {
		b = append(b, byte(len(l)))
		b = append(b, l...)
	}
	b = append(b, 0, byte(qt>>8), byte(qt), 0, 1)
	if an == 1 {
		b = append(b, 0xC0, 12, 0, 1, 0, 1, 0, 0, 0, 10, 0, 4)
		b = append(b, ip.To4()...)
	}
	return b, q
}

// 이름 읽기 (압축 포인터 포함)
func dnsName(p []byte, off int) (string, int, bool) {
	var labels []string
	next := -1
	for hops := 0; hops < 20; hops++ {
		if off >= len(p) {
			return "", 0, false
		}
		l := int(p[off])
		switch {
		case l == 0:
			if next < 0 {
				next = off + 1
			}
			return strings.Join(labels, ".") + ".", next, true
		case l&0xC0 == 0xC0:
			if off+1 >= len(p) {
				return "", 0, false
			}
			if next < 0 {
				next = off + 2
			}
			off = int(binary.BigEndian.Uint16(p[off:off+2]) & 0x3FFF)
		default:
			if off+1+l > len(p) {
				return "", 0, false
			}
			labels = append(labels, string(p[off+1:off+1+l]))
			off += 1 + l
		}
	}
	return "", 0, false
}

func mdnsAnswer(name string, ip net.IP) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0} // 응답·권한 있음, 답 1개
	for _, l := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		b = append(b, byte(len(l)))
		b = append(b, l...)
	}
	b = append(b, 0)
	b = append(b, 0, 1, 0x80, 1)    // A, IN + 캐시 갱신
	b = append(b, 0, 0, 0x0e, 0x10) // 1시간: 폰이 백그라운드에 있다 돌아와도 이름을 기억하도록 (주소가 바뀌면 새 알림이 덮어씀)
	b = append(b, 0, 4)
	return append(b, ip.To4()...)
}
