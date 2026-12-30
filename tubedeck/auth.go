package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------- 유튜브 계정 로그인 ----------------
// 1) 별도 프로필의 Edge 창에서 사용자가 구글 로그인 페이지에 직접 로그인한다(비밀번호는 이 프로그램이 보지 않음).
// 2) 창을 닫으면, 같은 프로필을 화면 없이 잠깐 열어 브라우저가 가진 youtube.com 쿠키만 읽는다.
// 3) 쿠키는 Windows 사용자 계정으로 암호화(DPAPI)해 이 PC에만 저장하고, 구독·추천·기록 목록을 불러올 때만 쓴다.

type cookie struct {
	Name    string  `json:"name"`
	Value   string  `json:"value"`
	Domain  string  `json:"domain"`
	Path    string  `json:"path"`
	Expires float64 `json:"expires"`
	Secure  bool    `json:"secure"`
}

type Account struct {
	Name   string `json:"name"`
	Handle string `json:"handle,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Email  string `json:"email,omitempty"`
}

var (
	authMu     sync.Mutex
	jar        = map[string]*cookie{} // key: name|domain
	account    *Account
	authBroken bool
	saveTimer  *time.Timer

	loginMu    sync.Mutex
	loginPhase = "idle" // idle | window | reading | done | error
	loginMsg   string
)

// 지금 계정 폴더의 로그인 정보 (계정마다 따로, profiles.go)
func cookiesPath() string { return filepath.Join(curDir(), "cookies.dat") }
func accountPath() string { return filepath.Join(curDir(), "account.json") }

// 구글 로그인 창 프로필: 로그인하려는 계정 폴더 안 (계정마다 따로라 다른 계정 로그인과 섞이지 않음)
func loginProfile() string {
	if loginTarget != "" {
		return filepath.Join(profDir(loginTarget), "google-login")
	}
	return filepath.Join(curDir(), "google-login")
}

func loadCookies() {
	authMu.Lock()
	jar = map[string]*cookie{}
	account = nil
	authBroken = false
	authMu.Unlock()
	b, err := os.ReadFile(cookiesPath())
	if err != nil {
		return
	}
	plain, err := unprotectData(b)
	if err != nil {
		logf("cookies decrypt failed: %v", err)
		return
	}
	var list []*cookie
	if json.Unmarshal(plain, &list) != nil {
		return
	}
	authMu.Lock()
	for _, c := range list {
		jar[c.Name+"|"+c.Domain] = c
	}
	authMu.Unlock()
	if b, err := os.ReadFile(accountPath()); err == nil {
		var a Account
		if json.Unmarshal(b, &a) == nil && a.Name != "" {
			authMu.Lock()
			account = &a
			authMu.Unlock()
		}
	}
	logf("cookies loaded: %d (logged in: %v)", len(list), loggedIn())
}

func saveCookiesLocked() {
	var list []*cookie
	for _, c := range jar {
		list = append(list, c)
	}
	b, _ := json.Marshal(list)
	enc, err := protectData(b)
	if err != nil {
		logf("cookies encrypt failed: %v", err)
		return
	}
	os.MkdirAll(curDir(), 0700) // 새 계정 폴더가 아직 없을 수 있음 (안드로이드: PC에서 로그인 받기)
	if err := os.WriteFile(cookiesPath(), enc, 0600); err != nil {
		logf("cookies save failed: %v", err)
	}
}

func cookieVal(name string) string {
	now := float64(time.Now().Unix())
	for _, c := range jar {
		if c.Name == name && strings.Contains(c.Domain, "youtube.com") && (c.Expires <= 0 || c.Expires > now) {
			return c.Value
		}
	}
	return ""
}

func loggedIn() bool {
	authMu.Lock()
	defer authMu.Unlock()
	return (cookieVal("SAPISID") != "" || cookieVal("__Secure-3PAPISID") != "") && cookieVal("LOGIN_INFO") != "" || (cookieVal("SAPISID") != "" && cookieVal("SID") != "")
}

func sapisidHash(ts int64, v string) string {
	h := sha1.Sum([]byte(fmt.Sprintf("%d %s %s", ts, v, ytOrigin)))
	return fmt.Sprintf("%d_%s", ts, hex.EncodeToString(h[:]))
}

// 로그인 쿠키와 인증 헤더를 붙인다
func applyAuth(req *http.Request) bool {
	authMu.Lock()
	defer authMu.Unlock()
	now := float64(time.Now().Unix())
	var parts []string
	seen := map[string]bool{}
	for _, c := range jar {
		if !strings.Contains(c.Domain, "youtube.com") || (c.Expires > 0 && c.Expires < now) || seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		parts = append(parts, c.Name+"="+c.Value)
	}
	sap := cookieVal("SAPISID")
	if sap == "" {
		sap = cookieVal("__Secure-3PAPISID")
	}
	if sap == "" || len(parts) == 0 {
		return false
	}
	ts := time.Now().Unix()
	auth := "SAPISIDHASH " + sapisidHash(ts, sap)
	if v := cookieVal("__Secure-1PAPISID"); v != "" {
		auth += " SAPISID1PHASH " + sapisidHash(ts, v)
	}
	if v := cookieVal("__Secure-3PAPISID"); v != "" {
		auth += " SAPISID3PHASH " + sapisidHash(ts, v)
	}
	req.Header.Set("Cookie", strings.Join(parts, "; "))
	req.Header.Set("Authorization", auth)
	req.Header.Set("X-Origin", ytOrigin)
	req.Header.Set("X-Goog-AuthUser", "0")
	req.Header.Set("X-Youtube-Bootstrap-Logged-In", "true")
	return true
}

// 유튜브가 돌려준 새 쿠키(세션 갱신)를 반영
func absorbSetCookies(resp *http.Response) {
	cs := resp.Cookies()
	if len(cs) == 0 {
		return
	}
	authMu.Lock()
	defer authMu.Unlock()
	changed := false
	for _, c := range cs {
		dom := c.Domain
		if dom == "" {
			dom = ".youtube.com"
		}
		if !strings.HasPrefix(dom, ".") {
			dom = "." + dom
		}
		k := c.Name + "|" + dom
		old := jar[k]
		if old == nil {
			if !strings.HasPrefix(c.Name, "__Secure-") && c.Name != "SIDCC" && c.Name != "LOGIN_INFO" {
				continue
			}
			old = &cookie{Name: c.Name, Domain: dom, Path: "/", Secure: true}
			jar[k] = old
		}
		if c.MaxAge < 0 {
			continue
		}
		old.Value = c.Value
		if !c.Expires.IsZero() {
			old.Expires = float64(c.Expires.Unix())
		}
		changed = true
	}
	if changed {
		if saveTimer != nil {
			saveTimer.Stop()
		}
		saveTimer = time.AfterFunc(3*time.Second, func() {
			authMu.Lock()
			saveCookiesLocked()
			authMu.Unlock()
		})
	}
}

func markAuthBroken() {
	authMu.Lock()
	authBroken = true
	authMu.Unlock()
}

func accountState() map[string]any {
	li := loggedIn()
	authMu.Lock()
	st := map[string]any{"loggedIn": li, "broken": authBroken}
	if account != nil && li {
		st["name"], st["handle"], st["avatar"] = account.Name, account.Handle, account.Avatar
	}
	authMu.Unlock()
	loginMu.Lock()
	st["phase"], st["msg"] = loginPhase, loginMsg
	loginMu.Unlock()
	st["profiles"] = profilesState()
	return st
}

func setLogin(phase, msg string) {
	loginMu.Lock()
	loginPhase, loginMsg = phase, msg
	loginMu.Unlock()
	logf("login: %s %s", phase, msg)
}

func registerAuthHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		// {ID}: 그 계정 다시 로그인 / 없으면 새 계정 추가 (최대 4개)
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		loginMu.Lock()
		busy := loginPhase == "window" || loginPhase == "reading"
		loginMu.Unlock()
		if !busy {
			profMu.Lock()
			n, known := len(profs.List), b.ID != "" && profileByIDLocked(b.ID) != nil
			profMu.Unlock()
			switch {
			case known:
				loginTarget = b.ID
			case n >= maxProfiles:
				rmJSON(w, 400, map[string]any{"error": fmt.Sprintf("계정은 %d개까지 추가할 수 있어요. 설정 › 계정에서 쓰지 않는 계정을 지운 뒤 추가해 주세요", maxProfiles)})
				return
			default:
				loginTarget = randHex(5)
			}
			go runLogin()
		}
		writeJSON(w, accountState())
	})
	mux.HandleFunc("/api/login/done", func(w http.ResponseWriter, r *http.Request) {
		// [로그인 완료]: 로그인 창을 정상적으로 닫게 함 → 닫히면 쿠키를 읽음
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		if loginPid == 0 {
			loginPid = loginBrowserPid(loginProfile())
		}
		if !closeLoginWindow(loginPid, loginProfile()) {
			loginMu.Lock()
			running := loginRunning
			loginMu.Unlock()
			if !running {
				go func() {
					setLogin("reading", "로그인 정보를 확인하는 중…")
					finishLogin()
				}()
			}
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/login/front", func(w http.ResponseWriter, r *http.Request) {
		if !bringLoginWindowFront(loginPid, loginProfile()) {
			go runLogin() // 창이 없으면 다시 열기
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/login/reset", func(w http.ResponseWriter, r *http.Request) {
		// 로그인 창 초기화: 창을 닫고 로그인 전용 프로필을 통째로 지운 뒤 새로 열기
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		go func() {
			prof := loginProfile()
			pid := loginPid
			if pid == 0 {
				pid = loginBrowserPid(prof)
			}
			closeLoginWindow(pid, prof)
			for i := 0; i < 20 && profileOpen(prof); i++ {
				time.Sleep(500 * time.Millisecond)
			}
			for i := 0; i < 10; i++ {
				loginMu.Lock()
				running := loginRunning
				loginMu.Unlock()
				if !running {
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			if err := os.RemoveAll(prof); err != nil {
				logf("login reset: %v", err)
			}
			runLogin()
		}()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		// 로그아웃: 그 계정의 로그인 정보를 이 PC에서 지움 (TubeDeck 설정·기록은 남겨 둠 → 다시 로그인하면 이어짐)
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.ID == "" {
			b.ID = activeProfile()
		}
		if b.ID != "" {
			logoutProfile(b.ID)
		}
		setLogin("idle", "")
		writeJSON(w, accountState())
	})
	mux.HandleFunc("/api/account/refresh", func(w http.ResponseWriter, r *http.Request) {
		fetchAccountInfo()
		authMu.Lock()
		a := account
		authMu.Unlock()
		syncActiveProfileInfo(a)
		writeJSON(w, accountState())
	})
}

const loginURL = "https://accounts.google.com/ServiceLogin?service=youtube&uilel=3&passive=true&hl=ko&continue=" +
	"https%3A%2F%2Fwww.youtube.com%2Fsignin%3Faction_handle_signin%3Dtrue%26app%3Ddesktop%26hl%3Dko%26next%3Dhttps%253A%252F%252Fwww.youtube.com%252F"

var (
	loginPid     int
	loginRunning bool
)

// 로그인 창: 원격 조작 기능 없이 띄우는 보통 브라우저 창(별도 프로필). 사용자가 직접 로그인하고,
// 창이 닫힌 뒤에만 그 프로필의 쿠키를 읽는다.
func runLogin() {
	b := findAppBrowser()
	if b == "" {
		setLogin("error", "Edge 또는 Chrome을 찾지 못했습니다")
		return
	}
	prof := loginProfile()
	os.MkdirAll(prof, 0700)
	loginMu.Lock()
	if loginRunning {
		loginMu.Unlock()
		bringLoginWindowFront(loginPid, loginProfile())
		return
	}
	loginRunning = true
	loginMu.Unlock()
	defer func() { loginMu.Lock(); loginRunning = false; loginMu.Unlock() }()

	msg := "열린 창에서 구글 계정으로 로그인하세요. 유튜브 화면이 나오면 [로그인 완료]를 누르거나 그 창을 닫으면 됩니다"
	setLogin("window", msg)
	if loginPid == 0 && profileOpen(prof) {
		loginPid = loginBrowserPid(prof)
	}
	if !profileOpen(prof) {
		// 주소창이 있는 보통 창으로 (앱 모드 창은 구글의 일부 인증 화면·팝업이 제대로 안 뜰 수 있음)
		cmd := exec.Command(b, "--user-data-dir="+prof, "--new-window", "--window-size=960,860", "--window-position=160,60",
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-background-mode", "--no-service-autorun",
			"--disable-features=Translate,msEdgeSidebarV2,msImplicitSignin", loginURL)
		startOutsideJob(cmd)
		if err := cmd.Start(); err != nil {
			setLogin("error", "로그인 창을 열지 못했습니다: "+err.Error())
			return
		}
		loginPid = cmd.Process.Pid
		go cmd.Wait()
		// 창이 실제로 뜰 때까지 기다림 (Edge는 다른 프로세스로 넘기고 바로 끝나기도 함)
		for i := 0; i < 60 && !profileOpen(prof); i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if real := loginBrowserPid(prof); real != 0 {
		loginPid = real
	}
	go func() {
		// 창이 뜰 때까지 찾아서 맨 앞(항상 위)으로. 페이지가 바뀌며 다시 뒤로 가는 경우를 대비해 몇 번 더
		found := 0
		for i := 0; i < 40 && found < 3; i++ {
			time.Sleep(500 * time.Millisecond)
			if bringLoginWindowFront(loginPid, loginProfile()) {
				found++
				time.Sleep(700 * time.Millisecond)
			}
		}
	}()
	// 창이 닫힐 때까지
	for deadline := time.Now().Add(30 * time.Minute); time.Now().Before(deadline) && profileOpen(prof); {
		time.Sleep(time.Second)
	}
	time.Sleep(1500 * time.Millisecond) // 쿠키가 디스크에 저장될 시간
	setLogin("reading", "로그인 정보를 확인하는 중…")
	cookies, err := readProfileCookies(prof)
	if err != nil {
		setLogin("error", "로그인 정보를 읽지 못했습니다: "+err.Error())
		return
	}
	saveLoginCookies(cookies)
}

// 로그인 프로필을 쓰는 브라우저가 떠 있는지 (잠금 파일 + 프로세스 확인)
func profileOpen(prof string) bool {
	if profileInUse(prof) {
		return true
	}
	return profileProcessRunning(prof)
}

func profileInUse(prof string) bool {
	lf := filepath.Join(prof, "lockfile")
	if _, err := os.Stat(lf); err != nil {
		return false
	}
	if err := os.Remove(lf); err != nil {
		return true // 실행 중이면 지울 수 없음 (Windows)
	}
	return false
}

func finishLogin() {
	prof := loginProfile()
	if profileOpen(prof) {
		setLogin("window", "로그인 창이 아직 열려 있습니다. 로그인을 마친 뒤 [로그인 완료]를 누르거나 그 창을 닫아 주세요")
		for deadline := time.Now().Add(30 * time.Minute); time.Now().Before(deadline) && profileOpen(prof); {
			time.Sleep(time.Second)
		}
		time.Sleep(1500 * time.Millisecond)
		setLogin("reading", "로그인 정보를 확인하는 중…")
	}
	cookies, err := readProfileCookies(prof)
	if err != nil {
		setLogin("error", "로그인 정보를 읽지 못했습니다: "+err.Error())
		return
	}
	saveLoginCookies(cookies)
}

func fetchAccountInfo() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	j, err := itPost(ctx, "account/account_menu", map[string]any{}, true)
	if err != nil {
		logf("account_menu: %v", err)
		return
	}
	h := findKey(j, "activeAccountHeaderRenderer", 0)
	if h == nil {
		return
	}
	a := &Account{Name: ytText(jget(h, "accountName")), Handle: ytText(jget(h, "channelHandle")), Avatar: bestThumb(jget(h, "accountPhoto")), Email: ytText(jget(h, "email"))}
	if a.Name == "" {
		return
	}
	authMu.Lock()
	account = a
	authMu.Unlock()
	b, _ := json.Marshal(a)
	os.MkdirAll(curDir(), 0700)
	if err := os.WriteFile(accountPath(), b, 0600); err != nil {
		logf("account save failed: %v", err)
	}
}

// ---------------- 브라우저 프로필에서 쿠키 읽기 (DevTools, 화면 없이) ----------------

func readProfileCookies(prof string) ([]cookie, error) { return readProfileCookiesAt(prof, "") }

// open: 그 주소를 연 뒤 읽음 ("" 이면 빈 화면). 유튜브를 열면 브라우저가 묶인 로그인(10분짜리 쿠키)을 스스로 새로 받음 → 새 값이 생길 때까지(최대 15초) 기다림
func readProfileCookiesAt(prof, open string) ([]cookie, error) {
	b := findAppBrowser()
	if b == "" {
		return nil, errors.New("브라우저 없음")
	}
	portFile := filepath.Join(prof, "DevToolsActivePort")
	os.Remove(portFile)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b, "--headless=new", "--user-data-dir="+prof, "--remote-debugging-port=0",
		"--remote-allow-origins=*", "--no-first-run", "--no-default-browser-check", "--disable-gpu", "--mute-audio", firstNonEmpty(open, "about:blank"))
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	var port, path string
	for i := 0; i < 150; i++ {
		if d, err := os.ReadFile(portFile); err == nil {
			ls := strings.Split(strings.TrimSpace(string(d)), "\n")
			if len(ls) >= 2 {
				port, path = strings.TrimSpace(ls[0]), strings.TrimSpace(ls[1])
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if port == "" {
		return nil, errors.New("브라우저 연결 대기 시간 초과")
	}
	ws, err := wsDial("127.0.0.1:"+port, path)
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	get := func(id int) ([]cookie, error) {
		if err := ws.writeText([]byte(fmt.Sprintf(`{"id":%d,"method":"Storage.getCookies","params":{}}`, id))); err != nil {
			return nil, err
		}
		ws.SetDeadline(time.Now().Add(20 * time.Second))
		for {
			msg, err := ws.readMessage()
			if err != nil {
				return nil, err
			}
			var res struct {
				ID     int `json:"id"`
				Result struct {
					Cookies []cookie `json:"cookies"`
				} `json:"result"`
				Error *struct{ Message string } `json:"error"`
			}
			if json.Unmarshal(msg, &res) != nil || res.ID != id {
				continue
			}
			if res.Error != nil {
				return nil, errors.New(res.Error.Message)
			}
			return res.Result.Cookies, nil
		}
	}
	var list []cookie
	start := time.Now()
	for id := 1; ; id++ {
		if open != "" {
			time.Sleep(700 * time.Millisecond)
		}
		if list, err = get(id); err != nil {
			return nil, err
		}
		if open == "" || time.Since(start) > 15*time.Second {
			break
		}
		// 묶인 로그인이면 __Secure-1PSIDRTS 가 새로 생길 때까지, 묶이지 않은 로그인(그 쿠키 없음)이면 4초면 충분
		now, has, fresh := float64(time.Now().Unix()), false, false
		for _, c := range list {
			if c.Name == "__Secure-1PSIDRTS" && strings.HasSuffix(c.Domain, "youtube.com") {
				has = true
				fresh = fresh || c.Expires > now+120
			}
		}
		if fresh || (!has && time.Since(start) > 4*time.Second) {
			break
		}
	}
	ws.writeText([]byte(`{"id":999,"method":"Browser.close"}`))
	time.Sleep(800 * time.Millisecond)
	return list, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- 최소한의 WebSocket 클라이언트 (DevTools 연결용) ----

type wsConn struct {
	net.Conn
	br *bufio.Reader
}

func wsDial(host, path string) (*wsConn, error) {
	c, err := net.DialTimeout("tcp", host, 5*time.Second)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	rand.Read(key)
	k := base64.StdEncoding.EncodeToString(key)
	req := "GET " + path + " HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + k + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte(req)); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET", URL: &url.URL{Path: path}})
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != 101 {
		c.Close()
		return nil, fmt.Errorf("websocket HTTP %d", resp.StatusCode)
	}
	c.SetDeadline(time.Time{})
	return &wsConn{Conn: c, br: br}, nil
}

func (c *wsConn) writeText(p []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x81)
	n := len(p)
	switch {
	case n < 126:
		hdr = append(hdr, byte(0x80|n))
	case n < 65536:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		hdr = append(hdr, b[:]...)
	}
	mask := make([]byte, 4)
	rand.Read(mask)
	hdr = append(hdr, mask...)
	masked := make([]byte, n)
	for i := range p {
		masked[i] = p[i] ^ mask[i%4]
	}
	_, err := c.Write(append(hdr, masked...))
	return err
}

func (c *wsConn) readMessage() ([]byte, error) {
	var msg []byte
	for {
		h := make([]byte, 2)
		if _, err := io.ReadFull(c.br, h); err != nil {
			return nil, err
		}
		fin := h[0]&0x80 != 0
		op := h[0] & 0x0f
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			b := make([]byte, 2)
			if _, err := io.ReadFull(c.br, b); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b))
		case 127:
			b := make([]byte, 8)
			if _, err := io.ReadFull(c.br, b); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b)
		}
		var mask []byte
		if masked {
			mask = make([]byte, 4)
			if _, err := io.ReadFull(c.br, mask); err != nil {
				return nil, err
			}
		}
		if n > 64<<20 {
			return nil, errors.New("message too large: " + strconv.FormatUint(n, 10))
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(c.br, p); err != nil {
			return nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= mask[i%4]
			}
		}
		if op == 8 {
			return nil, io.EOF
		}
		if op == 9 || op == 10 {
			continue
		}
		msg = append(msg, p...)
		if fin {
			return msg, nil
		}
	}
}

// 로그아웃: 로그인 창 프로필의 쿠키만 지움 (프로필을 통째로 지우면 다음 로그인 때 Edge 첫 실행 과정이 끼어듦)
func clearProfileCookies(prof string) {
	for _, rel := range []string{"Default/Network/Cookies", "Default/Network/Cookies-journal", "Default/Cookies", "Default/Cookies-journal",
		"Default/Login Data", "Default/Login Data-journal", "Default/Web Data", "Default/Web Data-journal"} {
		os.Remove(filepath.Join(prof, filepath.FromSlash(rel)))
	}
}
