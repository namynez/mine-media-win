package main

// 폰 앱의 화면(브라우저 모드 유튜브 플레이어·겹친 유튜브 화면)에도 TubeDeck 로그인을 (12-25 사용자: "넣을 수 있는데 왜 안 했어")
// 앱이 엔진을 켤 때 TD_APPKEY(앱이 그때그때 만든 임의 값)를 주고, 이 주소는 그 값을 아는 앱만 받음 (같은 폰의 다른 앱·다른 기기는 못 받음).
// PC 는 창이 엔진과 같은 프로그램이라 이 주소를 쓰지 않음 (wvhost_windows.go 가 appLoginSync 를 바로 부름).
// GET: 넣을 것만 (예전 앱) · POST {applied, cookies}: 양쪽 맞추기 → {sig, apply, cookies}

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type appCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires,omitempty"`
	Secure   bool    `json:"secure"`
	HttpOnly bool    `json:"httpOnly"`
}

// 유튜브 쪽 스크립트가 읽어야 하는 것만 HttpOnly 를 풂 (SAPISID 계열: 유튜브가 요청 서명에 씀)
func jsCookie(name string) bool { return strings.Contains(name, "APISID") || name == "PREF" }

// 지금 넣을 로그인 정보와 그 표시(계정이 바뀌었는지 비교용). 로그인 안 됨·'로그인 정보 함께 보내기' 꺼짐이면 빈 값
func appLoginCookies() (string, []appCookie) {
	if !useLogin() {
		return "", nil
	}
	authMu.Lock()
	defer authMu.Unlock()
	now := float64(time.Now().Unix())
	var list []appCookie
	for _, c := range jar {
		if !ytCookieDomain(c.Domain) {
			continue
		}
		if c.Expires > 0 && c.Expires < now {
			continue
		}
		p := c.Path
		if p == "" {
			p = "/"
		}
		list = append(list, appCookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: p, Expires: c.Expires,
			Secure: c.Secure || strings.HasPrefix(c.Name, "__Secure-") || strings.HasPrefix(c.Name, "__Host-"), HttpOnly: !jsCookie(c.Name)})
	}
	return loginSig(list), list
}

// TubeDeck 이 가진 로그인은 youtube.com 쿠키 (로그인 창에서 읽을 때도 youtube.com 만 남김)
func ytCookieDomain(d string) bool {
	d = strings.TrimPrefix(d, ".")
	return d == "youtube.com" || strings.HasSuffix(d, ".youtube.com")
}

// 어느 계정인지 (구글이 자주 바꾸는 값은 빼고: 같은 계정이면 같음). 로그인이 아니면 ""
func loginSig(list []appCookie) string {
	var idv []string
	for _, c := range list {
		switch c.Name {
		case "SID", "__Secure-3PSID", "SAPISID":
			if c.Value != "" {
				idv = append(idv, c.Name+"="+c.Value)
			}
		}
	}
	if len(idv) == 0 {
		return ""
	}
	sort.Strings(idv)
	sum := sha256.Sum256([]byte(strings.Join(idv, ";")))
	return hex.EncodeToString(sum[:8])
}

// 창(앱 화면)의 로그인과 맞추기 (12-25 사용자 "응": 양쪽을 맞춤)
//
//	 win: 창에 지금 있는 youtube.com 쿠키, applied: 창에 마지막으로 넣었거나 받아들인 계정 표시
//	 돌려줌: 이제 창이 가질 표시 · 창에 엔진 것을 넣어야 하는지 · 넣을 것
//	· 같은 계정: 창에서 바뀐 값(구글이 돌린 것)을 TubeDeck 에 반영
//	· TubeDeck 이 로그인 안 됨 + 창에서 스스로 로그인함: 창 로그인을 TubeDeck 로그인으로
//	· 그 밖(TubeDeck 에서 로그인·로그아웃·계정 바꿈): TubeDeck 것을 창으로
//	· '로그인 정보 함께 보내기' 꺼짐: 창은 따로 (예전에 넣어 준 것만 지움)
func appLoginSync(src string, win []appCookie, applied string) (string, bool, []appCookie) {
	var w []appCookie
	for _, c := range win {
		if ytCookieDomain(c.Domain) && c.Name != "" {
			w = append(w, c)
		}
	}
	wsig := loginSig(w)
	if !loginSendOn() {
		if wsig != "" && wsig == applied {
			return "", true, nil
		}
		return "", false, nil
	}
	esig, elist := appLoginCookies()
	switch {
	case wsig != "" && wsig == esig:
		// 같은 계정: 지난번 맞춘 뒤 창에서 바뀐 값만 TubeDeck 으로, TubeDeck 에서 바뀐 값(새로 받은 로그인 등)은 창으로 (12-30)
		//   예전: 창 값을 늘 TubeDeck 으로만 → TubeDeck 이 새로 받은 로그인을 창의 옛 값이 15초마다 덮어씀
		syncMu.Lock()
		snap := syncSnap[src]
		syncMu.Unlock()
		mergeWinChanged(w, snap)
		esig, elist = appLoginCookies()
		wv := map[string]string{}
		for _, c := range w {
			wv[c.Name+"|"+c.Domain] = c.Value
		}
		push := false
		for _, c := range elist {
			if v, ok := wv[c.Name+"|"+c.Domain]; !ok || v != c.Value {
				push = true
				break
			}
		}
		syncMu.Lock()
		if push && syncPushAt[src].After(time.Now().Add(-2*time.Minute)) && syncPushSig[src] == listSig(elist) {
			push = false // 방금 같은 것을 보냈는데 창에 안 들어간 것: 계속 보내지 않음
		}
		ns := map[string]string{}
		if push {
			for _, c := range elist {
				ns[c.Name+"|"+c.Domain] = c.Value
			}
			syncPushAt[src], syncPushSig[src] = time.Now(), listSig(elist)
		} else {
			ns = wv
		}
		syncSnap[src] = ns
		syncMu.Unlock()
		if push {
			return esig, true, elist
		}
		return esig, false, nil
	case wsig != "" && wsig != applied && esig == "":
		mergeWinCookies(w, true)
		logf("창에서 로그인한 유튜브 계정을 TubeDeck 로그인으로 받아들임")
		go fetchAccountInfo()
		return wsig, false, nil
	case wsig == esig:
		return esig, false, nil
	}
	ns := map[string]string{}
	for _, c := range elist {
		ns[c.Name+"|"+c.Domain] = c.Value
	}
	syncMu.Lock()
	syncSnap[src] = ns
	syncMu.Unlock()
	return esig, true, elist
}

var (
	syncMu      sync.Mutex
	syncSnap    = map[string]map[string]string{} // 창 종류(pc·app) → 지난번 양쪽이 같았던 값
	syncPushAt  = map[string]time.Time{}
	syncPushSig = map[string]string{}
)

func listSig(l []appCookie) string {
	var p []string
	for _, c := range l {
		p = append(p, c.Name+"|"+c.Domain+"="+c.Value)
	}
	sort.Strings(p)
	sum := sha256.Sum256([]byte(strings.Join(p, ";")))
	return hex.EncodeToString(sum[:8])
}

// 지난번 맞춘 값(snap)과 다른 창 값만 TubeDeck 으로. snap 이 없으면(앱을 막 켬) 창 값은 받지 않고 TubeDeck 것을 창으로
func mergeWinChanged(w []appCookie, snap map[string]string) {
	if snap == nil {
		return
	}
	var ch []appCookie
	for _, c := range w {
		if v, ok := snap[c.Name+"|"+c.Domain]; !ok || v != c.Value {
			ch = append(ch, c)
		}
	}
	if len(ch) > 0 {
		mergeWinCookies(ch, false)
	}
}

// 창의 값으로 TubeDeck 로그인을 고침. fresh: 통째로 바꿈 (창에서 새로 로그인)
func mergeWinCookies(w []appCookie, fresh bool) {
	authMu.Lock()
	defer authMu.Unlock()
	changed := fresh
	if fresh {
		for k, c := range jar {
			if ytCookieDomain(c.Domain) {
				delete(jar, k)
			}
		}
		authBroken = false
	}
	for _, c := range w {
		k := c.Name + "|" + c.Domain
		old := jar[k]
		if old != nil && old.Value == c.Value {
			continue
		}
		nc := &cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: c.Expires, Secure: c.Secure}
		if nc.Path == "" {
			nc.Path = "/"
		}
		if old != nil && nc.Expires <= 0 { // 안드로이드는 만료일을 못 읽음 → 원래 것
			nc.Expires = old.Expires
		}
		jar[k] = nc
		changed = true
	}
	if changed {
		saveCookiesLocked()
	}
}

func registerAppLogin(mux *http.ServeMux) {
	key := os.Getenv("TD_APPKEY")
	mux.HandleFunc("/api/applogin", func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-TD-App")
		if len(key) < 16 || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost { // 앱이 창 쿠키를 보냄 → 맞추기
			var a struct {
				Applied string      `json:"applied"`
				Cookies []appCookie `json:"cookies"`
			}
			if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&a) != nil {
				http.Error(w, "bad", 400)
				return
			}
			sig, apply, list := appLoginSync("app", a.Cookies, a.Applied)
			if list == nil {
				list = []appCookie{}
			}
			writeJSON(w, map[string]any{"sig": sig, "apply": apply, "cookies": list})
			return
		}
		sig, list := appLoginCookies()
		if list == nil {
			list = []appCookie{}
		}
		writeJSON(w, map[string]any{"sig": sig, "cookies": list})
	})
}
