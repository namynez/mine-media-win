package main

// ---------------- PC 로그인 새로 받기 (12-30) ----------------
// 사용자: "로그인이 자주 풀리는지 구독 리스트가 안 보인다. 로그아웃하고 다시 로그인해야 되는 번거로움"
// 까닭: 구글이 Windows Edge/Chrome 로그인을 그 브라우저 프로필에 묶음(DBSC, Device Bound Session Credentials).
//   브라우저가 이 PC 의 기기 열쇠로 10분마다 __Secure-1PSIDRTS 를 새로 받고, 이것이 오래 없으면 유튜브가 '로그인 안 됨'으로 답함.
//   TubeDeck 엔진은 로그인 창(Edge 프로필)의 쿠키를 한 번 복사해 쓰므로 몇 시간 뒤 풀림 → 다시 로그인하면(같은 Edge 프로필이 유튜브를 열며 새로 받음) 살아났음.
// 고침: 엔진의 로그인 요청이 '로그인 안 됨'을 받으면, 그 계정의 로그인 창 프로필을 화면 없이 열어 유튜브를 한 번 열게 하고
//   (브라우저가 자기 열쇠로 스스로 새로 받음 — 다시 로그인할 때와 같은 일) 쿠키를 다시 읽어 한 번 더 요청.
//   열쇠·비밀번호는 건드리지 않음. 같은 PC 의 같은 사용자 프로필에서만. 계정마다 2분에 한 번까지, 요청이 '로그인 안 됨'일 때만(주기적으로 안 함).
//   로그인 창 프로필도 로그인이 풀렸으면(구글에서 로그아웃 등) 그때는 다시 로그인해야 함.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	refreshMu sync.Mutex
	refreshAt = map[string]time.Time{}
	refreshOK = map[string]bool{}
)

func refreshLoginFromBrowser(why string) bool {
	id := activeProfile()
	if id == "" || findAppBrowser() == "" {
		return false
	}
	prof := filepath.Join(profDir(id), "google-login")
	if st, err := os.Stat(prof); err != nil || !st.IsDir() {
		return false
	}
	refreshMu.Lock() // 한 번에 하나: 같이 기다린 요청은 방금 받은 결과를 씀
	defer refreshMu.Unlock()
	if time.Since(refreshAt[id]) < 2*time.Minute {
		return refreshOK[id] && !refreshAt[id].IsZero() && time.Since(refreshAt[id]) < 10*time.Second
	}
	refreshAt[id], refreshOK[id] = time.Now(), false
	loginMu.Lock()
	busy := loginPhase == "window" || loginPhase == "reading"
	loginMu.Unlock()
	if busy || profileOpen(prof) { // 사용자가 로그인 창을 쓰는 중
		return false
	}
	t0 := time.Now()
	cookies, err := readProfileCookiesAt(prof, "https://www.youtube.com/")
	if err != nil {
		logf("유튜브 로그인 새로 받기(%s): 로그인 창 프로필을 못 읽음: %v", why, err)
		return false
	}
	newJar := map[string]*cookie{}
	for _, c := range cookies {
		if strings.HasSuffix(c.Domain, "youtube.com") {
			cc := c
			newJar[c.Name+"|"+c.Domain] = &cc
		}
	}
	if !jarLoggedIn(newJar) {
		logf("유튜브 로그인 새로 받기(%s): 로그인 창 프로필도 로그인이 풀려 있음 → 다시 로그인 필요", why)
		return false
	}
	if activeProfile() != id { // 그 사이 계정이 바뀜
		return false
	}
	authMu.Lock()
	for k, c := range jar {
		if ytCookieDomain(c.Domain) {
			delete(jar, k)
		}
	}
	for k, c := range newJar {
		jar[k] = c
	}
	authBroken = false
	saveCookiesLocked()

	authMu.Unlock()
	refreshOK[id] = true
	logf("유튜브 로그인 새로 받음 (%s, 로그인 창 프로필, %.1f초)", why, time.Since(t0).Seconds())
	return true
}
