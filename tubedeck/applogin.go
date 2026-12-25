package main

// 폰 앱의 화면(브라우저 모드 유튜브 플레이어·겹친 유튜브 화면)에도 TubeDeck 로그인을 (12-25 사용자: "넣을 수 있는데 왜 안 했어")
// 앱이 엔진을 켤 때 TD_APPKEY(앱이 그때그때 만든 임의 값)를 주고, 이 주소는 그 값을 아는 앱만 받음 (같은 폰의 다른 앱·다른 기기는 못 받음).
// PC 는 창이 엔진과 같은 프로그램이라 이 주소를 쓰지 않음 (wvhost_windows.go).

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"os"
	"sort"
	"strings"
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
	var idv []string
	for _, c := range jar {
		d := strings.TrimPrefix(c.Domain, ".")
		if !(d == "youtube.com" || strings.HasSuffix(d, ".youtube.com") || d == "google.com" || strings.HasSuffix(d, ".google.com")) {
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
		switch c.Name {
		case "SID", "__Secure-3PSID", "SAPISID", "LOGIN_INFO":
			idv = append(idv, c.Name+"="+c.Value+"@"+c.Domain)
		}
	}
	if len(idv) == 0 {
		return "", nil
	}
	sort.Strings(idv)
	sum := sha256.Sum256([]byte(strings.Join(idv, ";")))
	return hex.EncodeToString(sum[:8]), list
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
		sig, list := appLoginCookies()
		if list == nil {
			list = []appCookie{}
		}
		writeJSON(w, map[string]any{"sig": sig, "cookies": list})
	})
}
