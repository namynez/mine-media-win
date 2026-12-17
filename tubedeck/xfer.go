package main

// PC의 TubeDeck 로그인(YouTube 계정·방송사)을 같은 집 Wi-Fi의 안드로이드 앱으로 넘기기.
//  1) PC 설정에서 [안드로이드 앱으로 로그인 보내기] → 한 번만 쓰는 코드와 암호 열쇠를 만들어 QR로 보여 줌
//     QR 주소: http://<PC>:37862/x/<코드>#<열쇠>   (열쇠는 # 뒤라서 PC로도, 네트워크로도 가지 않음)
//  2) 폰 카메라로 QR → 브라우저가 PC의 안내 페이지를 열고 [TubeDeck 앱으로 가져오기] → 앱이 열림
//  3) 앱이 /x/<코드>/data 에서 암호문을 받아 열쇠로 풀고, 앱 안의 엔진(/api/xfer/import)에 넣음
// 코드는 5분 동안 한 번만 쓸 수 있고, 집 안 네트워크(사설 주소)에서만 받을 수 있음.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var xfer = struct {
	sync.Mutex
	code    string
	key     []byte
	exp     time.Time
	used    bool
	usedBy  string
	tempSrv bool // 보내려고 원격 포트를 잠깐 연 경우 (끝나면 닫음)
}{}

type xferPayload struct {
	Accts []xpAcct `json:"accts,omitempty"` // 저장된 계정 전부 (새 앱). 아래 YT·Acct는 예전 앱용 (지금 계정 하나)
	YT    []cookie `json:"yt,omitempty"`
	Acct  *Account `json:"acct,omitempty"`
	TV    []cookie `json:"tv,omitempty"`
}

func registerXfer(mux *http.ServeMux) {
	// PC: 보내기 시작 (이 PC 화면에서만)
	mux.HandleFunc("/api/xfer/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || isRemote(r) || onAndroid {
			http.Error(w, "forbidden", 403)
			return
		}
		authMu.Lock()
		hasYT := loggedIn0()
		authMu.Unlock()
		tvAuth.Lock()
		hasTV := len(tvAuth.jar) > 0
		tvAuth.Unlock()
		if !hasYT && !hasTV {
			writeJSON(w, map[string]any{"error": "보낼 로그인 정보가 없어요. 먼저 이 PC에서 YouTube나 방송사에 로그인해 주세요."})
			return
		}
		rm.Lock()
		running := rm.srv != nil
		rm.Unlock()
		if !running {
			rmStart()
		}
		key := make([]byte, 32)
		rand.Read(key)
		xfer.Lock()
		if !running {
			xfer.tempSrv = true
		}
		xfer.code, xfer.key, xfer.exp, xfer.used, xfer.usedBy = randHex(16), key, time.Now().Add(5*time.Minute), false, ""
		code := xfer.code
		xfer.Unlock()
		go xferExpire(code)
		var urls []string
		for _, ip := range lanIPs() {
			urls = append(urls, fmt.Sprintf("http://%s:%d/x/%s#%s", ip, remotePort, code, hex.EncodeToString(key)))
		}
		writeJSON(w, map[string]any{"urls": urls, "yt": hasYT, "tv": hasTV, "exp": 300})
	})
	mux.HandleFunc("/api/xfer/state", func(w http.ResponseWriter, r *http.Request) {
		xfer.Lock()
		defer xfer.Unlock()
		writeJSON(w, map[string]any{"used": xfer.used, "by": xfer.usedBy, "left": int(time.Until(xfer.exp).Seconds())})
	})
	// 안드로이드 앱 안의 엔진: 받은 로그인 넣기 (앱만 부름. 엔진은 127.0.0.1 에서만 열려 있음)
	mux.HandleFunc("/api/xfer/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !onAndroid {
			http.Error(w, "forbidden", 403)
			return
		}
		var p xferPayload
		if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&p) != nil {
			http.Error(w, "bad", 400)
			return
		}
		out := map[string]any{}
		if len(p.Accts) > 0 { // 계정 여러 개
			res := xpImport(p.Accts, p.TV)
			out["yt"] = len(res.Accounts) > 0
			if len(res.Accounts) > 0 {
				out["name"] = strings.Join(res.Accounts, ", ")
			}
			out["tv"] = res.TV
			out["accounts"] = res.Accounts
			writeJSON(w, out)
			return
		}
		if len(p.YT) > 0 {
			loginTarget = randHex(5)
			saveLoginCookies(p.YT)
			loginMu.Lock()
			ok := loginPhase != "error"
			loginMu.Unlock()
			out["yt"] = ok && loggedIn()
			authMu.Lock()
			if account != nil {
				out["name"] = account.Name
			}
			authMu.Unlock()
		}
		if len(p.TV) > 0 {
			var sites []string
			for _, s := range tvSites {
				if tvTakeCookies(p.TV, s.Key) {
					sites = append(sites, s.Name)
				}
			}
			out["tv"] = sites
		}
		writeJSON(w, out)
	})
}

// 짧은 이름: authMu 를 잡은 채로 로그인 여부
func loggedIn0() bool {
	return (cookieVal("SAPISID") != "" || cookieVal("__Secure-3PAPISID") != "") && cookieVal("LOGIN_INFO") != "" || (cookieVal("SAPISID") != "" && cookieVal("SID") != "")
}

func xferExpire(code string) {
	for {
		time.Sleep(5 * time.Second)
		xfer.Lock()
		if xfer.code != code {
			xfer.Unlock()
			return
		}
		done := xfer.used || time.Now().After(xfer.exp)
		temp := xfer.tempSrv
		if done {
			xfer.code, xfer.key, xfer.tempSrv = "", nil, false
		}
		xfer.Unlock()
		if done {
			if temp {
				rm.Lock()
				on := rm.On
				rm.Unlock()
				if !on {
					time.Sleep(10 * time.Second)
					rmStop()
				}
			}
			return
		}
	}
}

// 원격 포트(37862)의 /x/... : 짝을 맺지 않은 폰도 들어올 수 있는 유일한 곳 (코드가 맞을 때만)
func xferRemote(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/x/")
	code, sub, _ := strings.Cut(rest, "/")
	xfer.Lock()
	ok := xfer.code != "" && len(code) == len(xfer.code) && code == xfer.code && time.Now().Before(xfer.exp) && !xfer.used
	key := xfer.key
	xfer.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if sub == "data" {
		if !ok {
			http.Error(w, "expired", 410)
			return
		}
		xfer.Lock()
		if xfer.code != code || xfer.used {
			xfer.Unlock()
			http.Error(w, "expired", 410)
			return
		}
		xfer.used = true
		xfer.usedBy = clientIP(r).String()
		xfer.Unlock()
		var p xferPayload
		authMu.Lock()
		for _, c := range jar {
			p.YT = append(p.YT, *c)
		}
		if account != nil {
			a := *account
			p.Acct = &a
		}
		authMu.Unlock()
		tvAuth.Lock()
		p.TV = append(p.TV, tvAuth.jar...)
		tvAuth.Unlock()
		p.Accts, _ = xpCollect()
		plain, _ := json.Marshal(p)
		blk, _ := aes.NewCipher(key)
		gcm, _ := cipher.NewGCM(blk)
		nonce := make([]byte, gcm.NonceSize())
		rand.Read(nonce)
		sealed := gcm.Seal(nonce, nonce, plain, []byte("tubedeck-xfer"))
		logf("로그인 정보를 안드로이드 앱(%s)으로 보냄", clientIP(r))
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, base64.StdEncoding.EncodeToString(sealed))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	msg := `<p>이 폰에 <b>TubeDeck 안드로이드 앱</b>이 설치되어 있어야 해요.</p><a class="b" id="go" href="#">TubeDeck 앱으로 로그인 가져오기</a>`
	if !ok {
		msg = `<p>이 QR은 만료됐거나 이미 사용됐어요.<br>PC의 TubeDeck에서 다시 만들어 주세요.</p>`
	}
	fmt.Fprintf(w, `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>TubeDeck 로그인 가져오기</title><style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0b0b10;color:#eee;font-family:system-ui,sans-serif;text-align:center}
.c{padding:28px 22px;max-width:360px}img{width:72px;height:72px;border-radius:18px}h1{font-size:20px;margin:14px 0 8px}p{color:#aab;line-height:1.6;font-size:14.5px}
.b{display:block;margin:22px auto 0;padding:15px 18px;border-radius:14px;background:linear-gradient(135deg,#ff3d6e,#ff8a3d);color:#fff;font-weight:700;text-decoration:none;font-size:16px}
</style></head><body><div class="c"><img src="/icon.png" alt=""><h1>PC의 로그인을 폰 앱으로</h1>%s</div>
<script>
var k=location.hash.slice(1), g=document.getElementById('go');
if(g){var u='intent://xfer?h='+encodeURIComponent(location.host)+'&c=%s&k='+k+'#Intent;scheme=tubedeck;package=com.octopusy.tubedeck;end';
g.href=u; if(/Android/i.test(navigator.userAgent)) setTimeout(function(){location.href=u},300);}
</script></body></html>`, msg, html.EscapeString(code))
}
