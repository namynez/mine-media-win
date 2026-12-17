package main

// 방송사(KBS·MBC·SBS) 로그인: 유튜브 로그인과 같은 방식.
// 1) 별도 프로필의 보통 브라우저 창에서 사용자가 방송사 사이트에 직접 로그인한다(비밀번호는 이 프로그램이 보지 않음).
// 2) 창을 닫으면, 그 프로필을 화면 없이 잠깐 열어 방송사 도메인 쿠키만 읽는다.
// 3) 쿠키는 Windows 사용자 계정으로 암호화(DPAPI)해 이 PC에만 저장하고, 그 방송사 온에어 주소를 받을 때만 쓴다.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type tvSite struct {
	Key, Name, Domain, LoginURL string
}

var tvSites = []tvSite{
	{"mbc", "MBC", "imbc.com", "https://member.imbc.com/Login/Login.aspx"},
	{"sbs", "SBS", "sbs.co.kr", "https://join.sbs.co.kr/login/login.do?returnUrl=https%3A%2F%2Fwww.sbs.co.kr%2Flive%2FS01"},
}

func tvSiteByKey(k string) *tvSite {
	for i := range tvSites {
		if tvSites[i].Key == k {
			return &tvSites[i]
		}
	}
	return nil
}

var tvAuth = struct {
	sync.Mutex
	jar     []cookie
	phase   string // idle | window | reading | done | error
	msg     string
	site    string
	running bool
	pid     int
	mbcOK   bool
	mbcAt   time.Time
}{phase: "idle"}

func tvCookiesPath() string  { return filepath.Join(appDir, "tv-cookies.dat") }
func tvLoginProfile() string { return filepath.Join(appDir, "tv-login") }

func loadTVCookies() {
	b, err := os.ReadFile(tvCookiesPath())
	if err != nil {
		return
	}
	plain, err := unprotectData(b)
	if err != nil {
		return
	}
	var l []cookie
	if json.Unmarshal(plain, &l) == nil {
		tvAuth.Lock()
		tvAuth.jar = l
		tvAuth.Unlock()
	}
}

func saveTVCookiesLocked() {
	b, _ := json.Marshal(tvAuth.jar)
	if enc, err := protectData(b); err == nil {
		os.WriteFile(tvCookiesPath(), enc, 0600)
	}
}

func cookieDomainMatch(host, domain string) bool {
	d := strings.TrimPrefix(strings.ToLower(domain), ".")
	host = strings.ToLower(host)
	return host == d || strings.HasSuffix(host, "."+d)
}

// 요청 주소에 맞는 방송사 쿠키를 붙인다
func tvApplyCookies(req *http.Request) {
	now := float64(time.Now().Unix())
	var parts []string
	tvAuth.Lock()
	for _, c := range tvAuth.jar {
		if c.Expires > 0 && c.Expires < now {
			continue
		}
		if cookieDomainMatch(req.URL.Hostname(), c.Domain) {
			parts = append(parts, c.Name+"="+c.Value)
		}
	}
	tvAuth.Unlock()
	if len(parts) > 0 {
		req.Header.Set("Cookie", strings.Join(parts, "; "))
	}
}

func tvCookie(domain, name string) string {
	tvAuth.Lock()
	defer tvAuth.Unlock()
	for _, c := range tvAuth.jar {
		if c.Name == name && cookieDomainMatch(domain, c.Domain) {
			return c.Value
		}
	}
	return ""
}

var analyticsCookie = []string{"_ga", "_gid", "_gcl", "_fbp", "__utm", "__gads", "__gpi", "__eoi", "NTH_", "_dc", "wcs_", "_ka", "AMP_", "_hj", "PCID", "WMONID"}

// 그 방송사 사이트의 (분석용이 아닌) 쿠키가 있는지
func tvHasSession(domain string) bool {
	tvAuth.Lock()
	defer tvAuth.Unlock()
outer:
	for _, c := range tvAuth.jar {
		if !cookieDomainMatch(domain, c.Domain) && !cookieDomainMatch(strings.TrimPrefix(c.Domain, "."), domain) {
			continue
		}
		for _, p := range analyticsCookie {
			if strings.HasPrefix(c.Name, p) {
				continue outer
			}
		}
		return true
	}
	return false
}

// 방송사별 로그인 상태
func tvLoginState(ctx context.Context) map[string]any {
	sites := map[string]bool{}
	sites["sbs"] = tvCookie("sbs.co.kr", "LOGIN_JWT") != ""
	tvAuth.Lock()
	mbcOK, mbcAt := tvAuth.mbcOK, tvAuth.mbcAt
	tvAuth.Unlock()
	if time.Since(mbcAt) > 10*time.Minute {
		mbcOK = false
		if tvHasSession("imbc.com") {
			if txt, err := tvText(ctx, "https://mediaapi.imbc.com/Player/OnAirURLUtil?type=PC"); err == nil {
				var v struct{ MediaInfo struct{ IsLogin string } }
				if json.Unmarshal([]byte(txt), &v) == nil {
					mbcOK = v.MediaInfo.IsLogin == "Y"
				}
			}
		}
		tvAuth.Lock()
		tvAuth.mbcOK, tvAuth.mbcAt = mbcOK, time.Now()
		tvAuth.Unlock()
	}
	sites["mbc"] = mbcOK
	tvAuth.Lock()
	defer tvAuth.Unlock()
	return map[string]any{"phase": tvAuth.phase, "msg": tvAuth.msg, "site": tvAuth.site, "sites": sites}
}

func setTVLogin(phase, msg string) {
	tvAuth.Lock()
	tvAuth.phase, tvAuth.msg = phase, msg
	tvAuth.Unlock()
}

func runTVLogin(s *tvSite) {
	b := findAppBrowser()
	if b == "" {
		setTVLogin("error", "Edge 또는 Chrome을 찾지 못했습니다")
		return
	}
	prof := tvLoginProfile()
	os.MkdirAll(prof, 0700)
	tvAuth.Lock()
	if tvAuth.running {
		pid := tvAuth.pid
		tvAuth.Unlock()
		bringLoginWindowFront(pid, prof)
		return
	}
	tvAuth.running, tvAuth.site = true, s.Key
	tvAuth.Unlock()
	defer func() { tvAuth.Lock(); tvAuth.running = false; tvAuth.Unlock() }()

	setTVLogin("window", "열린 창에서 "+s.Name+" 계정으로 로그인하세요. 로그인되면 자동으로 확인하고 창을 닫습니다")
	live := false // 창이 열려 있는 동안 쿠키를 바로 읽을 수 있는지
	if !profileOpen(prof) {
		os.Remove(filepath.Join(prof, "DevToolsActivePort"))
		// 방송사 사이트는 로그인 쿠키를 '브라우저를 닫으면 지워지는' 방식으로 주기도 해서,
		// 창이 열려 있을 때 그 창(이 프로그램 전용 프로필)에서 바로 읽는다.
		cmd := exec.Command(b, "--user-data-dir="+prof, "--new-window", "--window-size=1000,860", "--window-position=160,60",
			"--remote-debugging-port=0", "--remote-allow-origins=http://127.0.0.1",
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-background-mode", "--no-service-autorun",
			"--autoplay-policy=user-gesture-required", "--disable-features=Translate,msEdgeSidebarV2,msImplicitSignin", s.LoginURL)
		startOutsideJob(cmd)
		if err := cmd.Start(); err != nil {
			setTVLogin("error", "로그인 창을 열지 못했습니다: "+err.Error())
			return
		}
		tvAuth.Lock()
		tvAuth.pid = cmd.Process.Pid
		tvAuth.Unlock()
		go cmd.Wait()
		for i := 0; i < 60 && !profileOpen(prof); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		live = true
	}
	// Edge는 다른 프로세스로 넘기고 바로 끝나는 경우가 많아, 이 프로필을 쓰는 실제 브라우저 프로세스로 찾음
	if real := loginBrowserPid(prof); real != 0 {
		tvAuth.Lock()
		tvAuth.pid = real
		tvAuth.Unlock()
	}
	tvAuth.Lock()
	pid := tvAuth.pid
	tvAuth.Unlock()
	go func() {
		found := 0
		for i := 0; i < 40 && found < 3; i++ {
			time.Sleep(500 * time.Millisecond)
			if bringLoginWindowFront(pid, prof) {
				found++
				time.Sleep(700 * time.Millisecond)
			}
		}
	}()
	done := false
	for deadline, n := time.Now().Add(30*time.Minute), 0; time.Now().Before(deadline) && profileOpen(prof); n++ {
		time.Sleep(time.Second)
		if !live || n%3 != 2 {
			continue
		}
		// 3초마다 열린 창의 쿠키로 로그인됐는지 확인
		if cs, err := liveProfileCookies(prof, false); err == nil && tvTakeCookies(cs, s.Key) {
			done = true
			setTVLogin("done", s.Name+" 로그인을 확인했습니다")
			liveProfileCookies(prof, true) // 창 닫기
			break
		}
	}
	tvAuth.Lock()
	tvAuth.pid = 0
	if tvAuth.phase == "done" && tvAuth.site == s.Key { // [로그인 완료]로 이미 확인됨
		done = true
	}
	tvAuth.Unlock()
	if done {
		logf("tv login %s ok (live)", s.Key)
		return
	}
	// 창을 닫은 뒤: 디스크에 남은 쿠키로 한 번 더 확인
	time.Sleep(1500 * time.Millisecond)
	setTVLogin("reading", "로그인 정보를 확인하는 중…")
	cookies, err := readProfileCookies(prof)
	if err != nil {
		setTVLogin("error", "로그인 정보를 읽지 못했습니다: "+err.Error())
		return
	}
	if tvTakeCookies(cookies, s.Key) {
		setTVLogin("done", s.Name+" 로그인을 확인했습니다")
	} else {
		setTVLogin("error", s.Name+" 로그인이 확인되지 않았습니다. 다시 로그인 창을 열어 로그인한 뒤, 창이 저절로 닫힐 때까지 잠시 기다려 주세요")
	}
}

// 받은 쿠키 중 방송사 것만 보관하고, 그 방송사에 로그인됐는지 확인
func tvTakeCookies(cookies []cookie, site string) bool {
	sd := tvSiteByKey(site)
	if sd == nil {
		return false
	}
	of := func(c cookie) bool { return cookieDomainMatch(strings.TrimPrefix(c.Domain, "."), sd.Domain) }
	tvAuth.Lock()
	old := tvAuth.jar
	// 이번에 로그인한 방송사 쿠키만 새것으로 바꾸고, 다른 방송사 로그인은 그대로 둔다
	// (방송사에 따라 로그인 정보가 창을 닫으면 사라지는 방식이라, 새 창에는 다른 방송사 정보가 없을 수 있음)
	var keep []cookie
	for _, c := range old {
		if !of(c) {
			keep = append(keep, c)
		}
	}
	for _, c := range cookies {
		if of(c) {
			keep = append(keep, c)
		}
	}
	tvAuth.jar = keep
	tvAuth.mbcAt = time.Time{}
	tvAuth.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	st := tvLoginState(ctx)
	ok, _ := st["sites"].(map[string]bool)
	tvAuth.Lock()
	if ok[site] {
		saveTVCookiesLocked()
	} else {
		tvAuth.jar = old // 아직 로그인 전: 보관해 둔 것 유지
		tvAuth.mbcAt = time.Time{}
	}
	tvAuth.Unlock()
	if ok[site] {
		tvState.Lock()
		tvState.cache = map[string]tvURL{} // 로그인 전에 받은 (미리보기) 주소는 버림
		tvState.Unlock()
	}
	return ok[site]
}

// 열려 있는 로그인 창(원격 디버깅 켬)에서 쿠키를 읽는다. closeWin이면 창을 닫는다.
func liveProfileCookies(prof string, closeWin bool) ([]cookie, error) {
	d, err := os.ReadFile(filepath.Join(prof, "DevToolsActivePort"))
	if err != nil {
		return nil, err
	}
	ls := strings.Split(strings.TrimSpace(string(d)), "\n")
	if len(ls) < 2 {
		return nil, os.ErrNotExist
	}
	ws, err := wsDial("127.0.0.1:"+strings.TrimSpace(ls[0]), strings.TrimSpace(ls[1]))
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	ws.SetDeadline(time.Now().Add(10 * time.Second))
	method := `{"id":1,"method":"Storage.getCookies","params":{}}`
	if closeWin {
		method = `{"id":1,"method":"Browser.close"}`
	}
	if err := ws.writeText([]byte(method)); err != nil {
		return nil, err
	}
	if closeWin {
		return nil, nil
	}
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
		}
		if json.Unmarshal(msg, &res) == nil && res.ID == 1 {
			return res.Result.Cookies, nil
		}
	}
}

func registerTVLoginHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/tv/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			s := tvSiteByKey(r.URL.Query().Get("site"))
			if s == nil {
				http.Error(w, "bad site", 400)
				return
			}
			tvAuth.Lock()
			busy := tvAuth.running
			pid := tvAuth.pid
			tvAuth.Unlock()
			if busy {
				bringLoginWindowFront(pid, tvLoginProfile())
			} else {
				tvAuth.Lock()
				tvAuth.phase, tvAuth.site = "window", s.Key
				tvAuth.Unlock()
				go runTVLogin(s)
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		writeJSON(w, tvLoginState(ctx))
	})
	// 안드로이드 앱: 앱 안의 로그인 화면(WebView)에서 사용자가 로그인한 뒤 그 사이트 쿠키를 넘겨 줌
	mux.HandleFunc("/api/tv/cookies", func(w http.ResponseWriter, r *http.Request) {
		s := tvSiteByKey(r.URL.Query().Get("site"))
		if r.Method != http.MethodPost || !onAndroid || s == nil {
			http.Error(w, "forbidden", 403)
			return
		}
		var cs []cookie
		if json.NewDecoder(r.Body).Decode(&cs) != nil {
			http.Error(w, "bad", 400)
			return
		}
		ok := tvTakeCookies(cs, s.Key)
		if ok {
			setTVLogin("done", s.Name+" 로그인을 확인했습니다")
		}
		writeJSON(w, map[string]any{"ok": ok, "name": s.Name})
	})
	mux.HandleFunc("/api/tv/login/done", func(w http.ResponseWriter, r *http.Request) {
		// [로그인 완료]: 열린 창에서 바로 확인하고 닫음
		prof := tvLoginProfile()
		tvAuth.Lock()
		pid, site := tvAuth.pid, tvAuth.site
		tvAuth.Unlock()
		if cs, err := liveProfileCookies(prof, false); err == nil && tvTakeCookies(cs, site) {
			if st := tvSiteByKey(site); st != nil {
				setTVLogin("done", st.Name+" 로그인을 확인했습니다")
			}
			liveProfileCookies(prof, true)
			w.WriteHeader(204)
			return
		}
		if pid == 0 {
			pid = loginBrowserPid(prof)
		}
		closeLoginWindow(pid, prof)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/tv/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		s := tvSiteByKey(r.URL.Query().Get("site"))
		if s == nil {
			http.Error(w, "bad site", 400)
			return
		}
		tvAuth.Lock()
		var keep []cookie
		for _, c := range tvAuth.jar {
			if !cookieDomainMatch(strings.TrimPrefix(c.Domain, "."), s.Domain) {
				keep = append(keep, c)
			}
		}
		tvAuth.jar = keep
		tvAuth.mbcAt = time.Time{}
		tvAuth.phase, tvAuth.msg = "idle", ""
		saveTVCookiesLocked()
		tvAuth.Unlock()
		tvState.Lock()
		tvState.cache = map[string]tvURL{}
		tvState.Unlock()
		clearSiteCookies(tvLoginProfile(), s.Domain)
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		writeJSON(w, tvLoginState(ctx))
	})
}

// 로그인 프로필에서 한 방송사 쿠키만 지운다 (다른 방송사 로그인은 그대로)
func clearSiteCookies(prof, domain string) {
	if !dirExists(prof) {
		return
	}
	b := findAppBrowser()
	if b == "" || profileOpen(prof) {
		return
	}
	portFile := filepath.Join(prof, "DevToolsActivePort")
	os.Remove(portFile)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b, "--headless=new", "--user-data-dir="+prof, "--remote-debugging-port=0",
		"--remote-allow-origins=*", "--no-first-run", "--no-default-browser-check", "--disable-gpu", "--mute-audio", "about:blank")
	hideWindow(cmd)
	if cmd.Start() != nil {
		return
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var port, path string
	for i := 0; i < 150 && port == ""; i++ {
		if d, err := os.ReadFile(portFile); err == nil {
			if ls := strings.Split(strings.TrimSpace(string(d)), "\n"); len(ls) >= 2 {
				port, path = strings.TrimSpace(ls[0]), strings.TrimSpace(ls[1])
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if port == "" {
		return
	}
	ws, err := wsDial("127.0.0.1:"+port, path)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetDeadline(time.Now().Add(20 * time.Second))
	call := func(id int, method string, params any) json.RawMessage {
		p, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		if ws.writeText(p) != nil {
			return nil
		}
		for {
			msg, err := ws.readMessage()
			if err != nil {
				return nil
			}
			var res struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if json.Unmarshal(msg, &res) == nil && res.ID == id {
				return res.Result
			}
		}
	}
	var all struct {
		Cookies []map[string]any `json:"cookies"`
	}
	if json.Unmarshal(call(1, "Storage.getCookies", map[string]any{}), &all) != nil {
		return
	}
	var keep []map[string]any
	for _, c := range all.Cookies {
		d, _ := c["domain"].(string)
		if !cookieDomainMatch(strings.TrimPrefix(d, "."), domain) {
			delete(c, "size")
			delete(c, "session")
			keep = append(keep, c)
		}
	}
	call(2, "Storage.clearCookies", map[string]any{})
	if len(keep) > 0 {
		call(3, "Storage.setCookies", map[string]any{"cookies": keep})
	}
	call(4, "Browser.close", map[string]any{})
	time.Sleep(800 * time.Millisecond)
}

func dirExists(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
