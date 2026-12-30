package main

import "testing"

func TestAppLoginSync(t *testing.T) {
	appDir = t.TempDir()
	libMu.Lock()
	if lib.Settings == nil {
		lib.Settings = map[string]any{}
	}
	lib.Settings["loginSend"] = true
	libMu.Unlock()
	acct := func(sid, ts string) []appCookie {
		return []appCookie{{Name: "SID", Value: sid, Domain: ".youtube.com", Path: "/"}, {Name: "SAPISID", Value: "sap" + sid, Domain: ".youtube.com", Path: "/"},
			{Name: "LOGIN_INFO", Value: "li" + sid, Domain: ".youtube.com", Path: "/"}, {Name: "__Secure-1PSIDTS", Value: ts, Domain: ".youtube.com", Path: "/"},
			{Name: "NID", Value: "x", Domain: ".google.com", Path: "/"}}
	}
	setJar := func(l []appCookie) {
		authMu.Lock()
		jar = map[string]*cookie{}
		for _, c := range l {
			jar[c.Name+"|"+c.Domain] = &cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path}
		}
		authMu.Unlock()
	}
	jv := func(n string) string { authMu.Lock(); defer authMu.Unlock(); return cookieVal(n) }

	// 1) TubeDeck A 로그인, 창 비었음 → 창에 넣기
	setJar(acct("A", "t1"))
	sig, apply, list := appLoginSync("t", nil, "")
	if !apply || sig == "" || len(list) != 4 {
		t.Fatalf("1: %v %v %d", sig, apply, len(list))
	}
	sA := sig
	// 2) 같은 계정, 창에서 값이 바뀜 → TubeDeck 에 반영, 넣지 않음
	sig, apply, _ = appLoginSync("t", acct("A", "t2"), sA)
	if apply || sig != sA || jv("__Secure-1PSIDTS") != "t2" {
		t.Fatalf("2: %v %v %q", sig, apply, jv("__Secure-1PSIDTS"))
	}
	// 2b) TubeDeck 이 새로 받음(로그인 새로 받기) → 창의 옛 값으로 덮지 않고 창으로 보냄
	setJar(acct("A", "t3"))
	sig, apply, list = appLoginSync("t", acct("A", "t2"), sA)
	if !apply || sig != sA || jv("__Secure-1PSIDTS") != "t3" || len(list) != 4 {
		t.Fatalf("2b: %v %v %q", sig, apply, jv("__Secure-1PSIDTS"))
	}
	// 2c) 창에 들어간 뒤에는 그대로
	if _, apply, _ = appLoginSync("t", acct("A", "t3"), sA); apply || jv("__Secure-1PSIDTS") != "t3" {
		t.Fatalf("2c: %v", apply)
	}
	// 3) TubeDeck 에서 B 로 바꿈 → 창에 B
	setJar(acct("B", "t1"))
	sig, apply, _ = appLoginSync("t", acct("A", "t2"), sA)
	if !apply || sig == sA {
		t.Fatalf("3: %v %v", sig, apply)
	}
	sB := sig
	// 4) TubeDeck 로그아웃 → 창 지우기 (창은 우리가 넣은 B 그대로)
	setJar(nil)
	sig, apply, list = appLoginSync("t", acct("B", "t1"), sB)
	if !apply || sig != "" || len(list) != 0 {
		t.Fatalf("4: %v %v %d", sig, apply, len(list))
	}
	// 5) TubeDeck 로그인 안 됨 + 창에서 스스로 C 로 로그인 → 받아들임
	sig, apply, _ = appLoginSync("t", acct("C", "t9"), "")
	if apply || sig == "" || jv("SID") != "C" || jv("NID") != "" {
		t.Fatalf("5: %v %v sid=%q", sig, apply, jv("SID"))
	}
	// 6) 끄면: 우리가 넣은 것만 지움, 창이 스스로 한 로그인은 그대로
	libMu.Lock()
	lib.Settings["loginSend"] = false
	libMu.Unlock()
	if _, apply, _ = appLoginSync("t", acct("C", "t9"), sig); !apply {
		t.Fatal("6a")
	}
	if _, apply, _ = appLoginSync("t", acct("D", "t9"), sig); apply {
		t.Fatal("6b")
	}
}
