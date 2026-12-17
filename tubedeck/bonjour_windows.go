//go:build windows

package main

// Apple Bonjour(아이튠즈 등과 함께 설치되는 mDNSResponder)가 있는 PC에서는 Bonjour가 5353번을 먼저 잡고 있어서
// 폰의 이름 질문이 이 프로그램까지 오지 않음. 그래서 Bonjour에 '이 이름은 이 주소'를 등록해 Bonjour가 대신 대답하게 함.

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

var (
	bjDLL      = bjFindDLL()
	bjConnect  = bjDLL.NewProc("DNSServiceCreateConnection")
	bjRegRec   = bjDLL.NewProc("DNSServiceRegisterRecord")
	bjRemove   = bjDLL.NewProc("DNSServiceRemoveRecord")
	bjProcess  = bjDLL.NewProc("DNSServiceProcessResult")
	bjDealloc  = bjDLL.NewProc("DNSServiceRefDeallocate")
	bjSockFD   = bjDLL.NewProc("DNSServiceRefSockFD")
	bjSelect   = syscall.NewLazyDLL("ws2_32.dll").NewProc("select")
	bjMu       sync.Mutex
	bjConn     uintptr
	bjTried    bool
	bjCB       uintptr
	bjCBOnce   sync.Once
	bjLoggedOK bool
)

// dnssd.dll 위치: Windows 시스템 폴더(보통) 또는 Bonjour 설치 폴더 (64비트용만 쓸 수 있음)
func bjFindDLL() *syscall.LazyDLL {
	for _, p := range []string{
		os.Getenv("SystemRoot") + `\System32\dnssd.dll`,
		os.Getenv("ProgramFiles") + `\Bonjour\dnssd.dll`,
		os.Getenv("ProgramW6432") + `\Bonjour\dnssd.dll`,
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return syscall.NewLazyDLL(p)
		}
	}
	return syscall.NewLazyDLL("dnssd.dll")
}

func bjReply(sdRef, recRef, flags, errCode, ctx uintptr) uintptr {
	if int32(errCode) != 0 {
		logf("mdns: Bonjour 이름 등록 오류 %d", int32(errCode))
	} else if !bjLoggedOK {
		bjLoggedOK = true
		logf("mdns: Bonjour가 이름 주소에 대신 대답함")
	}
	return 0
}

// Bonjour 연결 (없으면 0)
func bjConnection() uintptr {
	bjMu.Lock()
	defer bjMu.Unlock()
	if bjConn != 0 || bjTried {
		return bjConn
	}
	bjTried = true
	if err := bjDLL.Load(); err != nil {
		logf("mdns: Bonjour(dnssd.dll)를 쓸 수 없음: %v", err)
		return 0
	}
	if err := bjConnect.Find(); err != nil {
		logf("mdns: Bonjour(dnssd.dll) 기능 없음: %v", err)
		return 0
	}
	var c uintptr
	if r, _, _ := bjConnect.Call(uintptr(unsafe.Pointer(&c))); int32(r) != 0 || c == 0 {
		logf("mdns: Bonjour가 설치돼 있지만 연결하지 못함 (%d)", int32(r))
		return 0
	}
	bjConn = c
	bjCBOnce.Do(func() { bjCB = syscall.NewCallback(bjReply) })
	logf("mdns: Bonjour 발견 — 이름을 Bonjour에도 등록함")
	return c
}

// Bonjour의 대답(등록 결과)이 와 있으면 처리 (최대 wait 동안 기다림). bjMu를 잡은 채로 부름
func bjDrain(c uintptr, waitMs int) {
	fd, _, _ := bjSockFD.Call(c)
	if int32(fd) < 0 {
		return
	}
	for i := 0; i < 8; i++ {
		var set struct {
			n  uint32
			fd [64]uintptr
		}
		set.n, set.fd[0] = 1, fd
		tv := struct{ sec, usec int32 }{int32(waitMs / 1000), int32(waitMs%1000) * 1000}
		r, _, _ := bjSelect.Call(0, uintptr(unsafe.Pointer(&set)), 0, 0, uintptr(unsafe.Pointer(&tv)))
		if int32(r) <= 0 {
			return
		}
		if e, _, _ := bjProcess.Call(c); int32(e) != 0 {
			logf("mdns: Bonjour 연결 끊김 (%d)", int32(e))
			bjDealloc.Call(c)
			bjConn, bjTried = 0, false
			return
		}
		waitMs = 300
	}
}

// 이 네트워크(ifIndex)의 주소로 이름들을 등록. 돌려받은 함수로 지움
func bonjourRegister(ifIndex int, ip []byte, names []string) func() {
	c := bjConnection()
	if c == 0 || len(ip) != 4 {
		return func() {}
	}
	bjMu.Lock()
	defer bjMu.Unlock()
	var refs []uintptr
	rdata := []byte{ip[0], ip[1], ip[2], ip[3]}
	for _, n := range names {
		full, err := syscall.BytePtrFromString(n + ".")
		if err != nil {
			continue
		}
		var ref uintptr
		r, _, _ := bjRegRec.Call(c, uintptr(unsafe.Pointer(&ref)),
			0x20,             // kDNSServiceFlagsUnique
			uintptr(ifIndex), // 이 네트워크에서만
			uintptr(unsafe.Pointer(full)),
			1, 1, // A, IN
			4, uintptr(unsafe.Pointer(&rdata[0])),
			120, bjCB, 0)
		if int32(r) != 0 {
			logf("mdns: Bonjour에 %s 등록 실패 (%d)", n, int32(r))
			continue
		}
		refs = append(refs, ref)
	}
	bjDrain(c, 3000) // 이름이 겹치는지 확인(약 1초)한 결과를 받아 기록
	return func() {
		bjMu.Lock()
		cur := bjConn
		bjMu.Unlock()
		if cur != c {
			return
		}
		bjMu.Lock()
		for _, ref := range refs {
			bjRemove.Call(c, ref, 0)
		}
		bjDrain(c, 200)
		bjMu.Unlock()
	}
}
