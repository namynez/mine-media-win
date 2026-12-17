package main

// ---------------- 6자리 숫자로 로그인 넘기기 (PC·폰 → TV·폰) ----------------
// 보내는 쪽(로그인된 PC나 폰): 6자리 숫자를 띄우고 같은 Wi-Fi에서 잠깐 기다림 (5분, 한 번만, 5번 틀리면 끝)
// 받는 쪽(안드로이드 TV·폰): 같은 Wi-Fi에서 보내는 기기를 찾고, 사용자가 숫자를 넣으면 받아서 계정으로 등록
//
// 숫자는 그대로 보내지 않음: SPAKE2(P-256)로 두 기기가 숫자를 아는 경우에만 같은 열쇠를 갖게 하고,
// 그 열쇠로 암호화(AES-GCM)해서 보냄. 같은 Wi-Fi에서 엿보거나 가로채도 숫자를 알아낼 수 없고,
// 가로채서 맞혀 보려면 한 번에 한 숫자씩만 시험할 수 있음 (5번이면 끝).
// 넘기는 것: 저장된 YouTube 계정 전부(최대 4)의 로그인 정보(쿠키)·계정 이름, 방송사 로그인. 비밀번호는 없음.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type xpAcct struct {
	YT   []cookie `json:"yt"`
	Acct *Account `json:"acct,omitempty"`
}

// ---- SPAKE2 (P-256) ----
var xpCurve = elliptic.P256()
var xpM, xpN = xpPoint("tubedeck-xpin-M"), xpPoint("tubedeck-xpin-N")

type xpPt struct{ X, Y *big.Int }

// 이름에서 곡선 위의 점을 만듦 (누구도 이 점의 비밀 값을 모름)
func xpPoint(label string) xpPt {
	p := xpCurve.Params().P
	for i := uint32(0); ; i++ {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], i)
		h := sha256.Sum256(append([]byte(label), b[:]...))
		x := new(big.Int).Mod(new(big.Int).SetBytes(h[:]), p)
		// y² = x³ - 3x + b
		y2 := new(big.Int).Exp(x, big.NewInt(3), p)
		y2.Sub(y2, new(big.Int).Mul(big.NewInt(3), x))
		y2.Add(y2, xpCurve.Params().B)
		y2.Mod(y2, p)
		if y := new(big.Int).ModSqrt(y2, p); y != nil && xpCurve.IsOnCurve(x, y) {
			return xpPt{x, y}
		}
	}
}

func xpW(pin string) *big.Int {
	h := sha256.Sum256([]byte("tubedeck-xpin|" + pin))
	return new(big.Int).Mod(new(big.Int).SetBytes(h[:]), xpCurve.Params().N)
}

func xpRand() *big.Int {
	n := xpCurve.Params().N
	for {
		k, err := rand.Int(rand.Reader, n)
		if err == nil && k.Sign() > 0 {
			return k
		}
	}
}

func xpMul(p xpPt, k *big.Int) xpPt {
	x, y := xpCurve.ScalarMult(p.X, p.Y, k.Bytes())
	return xpPt{x, y}
}
func xpBase(k *big.Int) xpPt { x, y := xpCurve.ScalarBaseMult(k.Bytes()); return xpPt{x, y} }
func xpAdd(a, b xpPt) xpPt   { x, y := xpCurve.Add(a.X, a.Y, b.X, b.Y); return xpPt{x, y} }
func xpNeg(a xpPt) xpPt      { return xpPt{a.X, new(big.Int).Sub(xpCurve.Params().P, a.Y)} }
func xpEnc(a xpPt) []byte    { return elliptic.Marshal(xpCurve, a.X, a.Y) }
func xpDec(b []byte) (xpPt, error) {
	x, y := elliptic.Unmarshal(xpCurve, b)
	if x == nil {
		return xpPt{}, errors.New("bad point")
	}
	return xpPt{x, y}, nil
}

// 두 쪽이 같은 숫자를 넣었을 때만 같은 열쇠
func xpKey(X, Y []byte, K xpPt, w *big.Int) []byte {
	h := sha256.New()
	h.Write([]byte("tubedeck-xpin-key"))
	h.Write(X)
	h.Write(Y)
	h.Write(xpEnc(K))
	h.Write(w.Bytes())
	return h.Sum(nil)
}

func xpMac(key []byte, tag string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(tag))
	return m.Sum(nil)
}

// ---- 보내는 쪽 ----
var xp = struct {
	sync.Mutex
	pin     string
	w       *big.Int
	exp     time.Time
	tries   int
	used    bool
	usedBy  string
	pend    map[string][]byte // X → 열쇠 (받는 쪽이 '받았어요'를 알려 올 때 확인)
	ln      net.Listener      // 안드로이드: 숫자를 띄운 동안만 여는 문
	tempSrv bool              // PC: 원격 포트를 잠깐 연 경우
}{}

const xpTries = 5

func xpDeviceName() string {
	if n := strings.TrimSpace(os.Getenv("TD_DEVNAME")); n != "" {
		return n
	}
	h, _ := os.Hostname()
	if h == "" {
		h = "PC"
	}
	return h
}

// 저장된 계정들의 로그인 정보 모으기 (지금 계정은 메모리의 것을 먼저 저장)
func xpCollect() (accts []xpAcct, tv []cookie) {
	authMu.Lock()
	if activeProfile() != "" && len(jar) > 0 {
		saveCookiesLocked()
	}
	authMu.Unlock()
	profMu.Lock()
	ids := []string{}
	for _, p := range profs.List {
		ids = append(ids, p.ID)
	}
	act := profs.Active
	profMu.Unlock()
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] == act && ids[j] != act }) // 지금 계정 먼저
	for _, id := range ids {
		b, err := os.ReadFile(filepath.Join(profDir(id), "cookies.dat"))
		if err != nil {
			continue
		}
		plain, err := unprotectData(b)
		if err != nil {
			continue
		}
		var list []cookie
		if json.Unmarshal(plain, &list) != nil {
			continue
		}
		j := map[string]*cookie{}
		for i := range list {
			j[list[i].Name+"|"+list[i].Domain] = &list[i]
		}
		if !jarLoggedIn(j) {
			continue
		}
		a := xpAcct{YT: list}
		if ab, err := os.ReadFile(filepath.Join(profDir(id), "account.json")); err == nil {
			var acc Account
			if json.Unmarshal(ab, &acc) == nil && acc.Name != "" {
				a.Acct = &acc
			}
		}
		accts = append(accts, a)
	}
	tvAuth.Lock()
	tv = append(tv, tvAuth.jar...)
	tvAuth.Unlock()
	return
}

func xpRandPin() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	return fmt.Sprintf("%06d", n.Int64())
}

func xpStop() {
	xp.Lock()
	ln, temp := xp.ln, xp.tempSrv
	xp.pin, xp.w, xp.ln, xp.tempSrv, xp.pend = "", nil, nil, false, nil
	xp.Unlock()
	if ln != nil {
		ln.Close()
	}
	if temp {
		rm.Lock()
		on := rm.On
		rm.Unlock()
		if !on {
			rmStop()
		}
	}
}

func xpActiveLocked() bool {
	return xp.pin != "" && !xp.used && time.Now().Before(xp.exp) && xp.tries < xpTries
}

// 원격 포트(같은 Wi-Fi)로 오는 요청: /xp/hello, /xp/get, /xp/ok
func xpRemote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if !privateAddr(clientIP(r)) {
		http.Error(w, "forbidden", 403)
		return
	}
	switch r.URL.Path {
	case "/xp/hello":
		xp.Lock()
		on := xpActiveLocked()
		xp.Unlock()
		kind := "pc"
		if onAndroid {
			kind = "android"
		}
		json.NewEncoder(w).Encode(map[string]any{"app": "tubedeck", "name": xpDeviceName(), "kind": kind, "waiting": on})
	case "/xp/get":
		var in struct {
			X    string `json:"x"`
			Name string `json:"name"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
			http.Error(w, "bad", 400)
			return
		}
		Xb, err := base64.StdEncoding.DecodeString(in.X)
		if err != nil {
			http.Error(w, "bad", 400)
			return
		}
		X, err := xpDec(Xb)
		if err != nil {
			http.Error(w, "bad", 400)
			return
		}
		xp.Lock()
		if !xpActiveLocked() {
			xp.Unlock()
			http.Error(w, `{"error":"숫자가 만료됐어요. 보내는 기기에서 다시 띄워 주세요."}`, 410)
			return
		}
		xp.tries++ // 받으려는 시도는 한 번에 숫자 하나만 시험할 수 있음
		wv := xp.w
		left := xpTries - xp.tries
		xp.Unlock()
		y := xpRand()
		Y := xpAdd(xpBase(y), xpMul(xpN, wv))
		K := xpMul(xpAdd(X, xpNeg(xpMul(xpM, wv))), y)
		Yb := xpEnc(Y)
		key := xpKey(Xb, Yb, K, wv)
		accts, tv := xpCollect()
		plain, _ := json.Marshal(map[string]any{"v": 2, "accts": accts, "tv": tv})
		blk, _ := aes.NewCipher(key)
		gcm, _ := cipher.NewGCM(blk)
		nonce := make([]byte, gcm.NonceSize())
		rand.Read(nonce)
		sealed := gcm.Seal(nonce, nonce, plain, []byte("tubedeck-xpin"))
		xp.Lock()
		if xp.pend == nil {
			xp.pend = map[string][]byte{}
		}
		xp.pend[in.X] = key
		xp.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"y": base64.StdEncoding.EncodeToString(Yb), "data": base64.StdEncoding.EncodeToString(sealed), "left": left})
	case "/xp/ok":
		var in struct{ X, Mac, Name string }
		if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
			http.Error(w, "bad", 400)
			return
		}
		mac, _ := base64.StdEncoding.DecodeString(in.Mac)
		xp.Lock()
		key := xp.pend[in.X]
		ok := key != nil && hmac.Equal(mac, xpMac(key, "received"))
		if ok {
			xp.used = true
			name := strings.TrimSpace(in.Name)
			if len([]rune(name)) > 40 {
				name = string([]rune(name)[:40])
			}
			if name == "" {
				name = clientIP(r).String()
			}
			xp.usedBy = name
		}
		xp.Unlock()
		if ok {
			logf("로그인 정보를 %s(%s)로 보냄 (6자리 숫자)", in.Name, clientIP(r))
			go func() { time.Sleep(3 * time.Second); xpStop() }()
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": ok})
	default:
		http.NotFound(w, r)
	}
}

// ---- 받는 쪽 ----
func xpLocalIPs() []string {
	ips := lanIPs()
	if len(ips) == 0 { // 안드로이드 11 이상은 네트워크 목록을 못 읽을 수 있음 → 밖으로 나가는 주소로
		if c, err := net.Dial("udp", "8.8.8.8:53"); err == nil {
			if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.To4() != nil && a.IP.IsPrivate() {
				ips = append(ips, a.IP.String())
			}
			c.Close()
		}
	}
	return ips
}

type xpPeer struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// 같은 Wi-Fi(같은 /24)에서 숫자를 띄워 둔 기기 찾기
func xpFind() []xpPeer {
	mine := map[string]bool{}
	var hosts []string
	for _, ip := range xpLocalIPs() {
		mine[ip] = true
		p := net.ParseIP(ip).To4()
		if p == nil {
			continue
		}
		for i := 1; i < 255; i++ {
			h := fmt.Sprintf("%d.%d.%d.%d", p[0], p[1], p[2], i)
			if h != ip {
				hosts = append(hosts, h)
			}
		}
	}
	cl := &http.Client{Timeout: 900 * time.Millisecond, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 700 * time.Millisecond}).DialContext}}
	var mu sync.Mutex
	var out []xpPeer
	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(h string) {
			defer wg.Done()
			defer func() { <-sem }()
			resp, err := cl.Get(fmt.Sprintf("http://%s:%d/xp/hello", h, remotePort))
			if err != nil {
				return
			}
			defer resp.Body.Close()
			var d struct {
				App     string `json:"app"`
				Name    string `json:"name"`
				Kind    string `json:"kind"`
				Waiting bool   `json:"waiting"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&d) == nil && d.App == "tubedeck" && d.Waiting {
				mu.Lock()
				out = append(out, xpPeer{h, d.Name, d.Kind})
				mu.Unlock()
			}
		}(h)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}

type xpResult struct {
	Accounts []string `json:"accounts"`
	Skipped  int      `json:"skipped,omitempty"`
	TV       []string `json:"tv"`
}

func xpReceive(ip, pin string) (*xpResult, error) {
	if net.ParseIP(ip) == nil || !net.ParseIP(ip).IsPrivate() {
		return nil, errors.New("주소가 올바르지 않아요")
	}
	if len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
		return nil, errors.New("숫자 6자리를 넣어 주세요")
	}
	wv := xpW(pin)
	x := xpRand()
	X := xpAdd(xpBase(x), xpMul(xpM, wv))
	Xb := xpEnc(X)
	xs := base64.StdEncoding.EncodeToString(Xb)
	me := xpDeviceName()
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: nil}}
	body, _ := json.Marshal(map[string]string{"x": xs, "name": me})
	resp, err := cl.Post(fmt.Sprintf("http://%s:%d/xp/get", ip, remotePort), "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("보내는 기기에 닿지 않아요. 같은 Wi-Fi인지 확인해 주세요")
	}
	defer resp.Body.Close()
	var d struct {
		Y, Data, Error string
		Left           int
	}
	json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&d)
	if resp.StatusCode != 200 {
		if d.Error == "" {
			d.Error = "받지 못했어요 (" + resp.Status + ")"
		}
		return nil, errors.New(d.Error)
	}
	Yb, _ := base64.StdEncoding.DecodeString(d.Y)
	Y, err := xpDec(Yb)
	if err != nil {
		return nil, errors.New("받은 내용이 올바르지 않아요")
	}
	K := xpMul(xpAdd(Y, xpNeg(xpMul(xpN, wv))), x)
	key := xpKey(Xb, Yb, K, wv)
	sealed, _ := base64.StdEncoding.DecodeString(d.Data)
	blk, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(blk)
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("받은 내용이 올바르지 않아요")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("tubedeck-xpin"))
	if err != nil {
		if d.Left <= 0 {
			return nil, errors.New("숫자가 맞지 않아요. 여러 번 틀려서 이 숫자는 막혔어요. 보내는 기기에서 다시 띄워 주세요")
		}
		return nil, fmt.Errorf("숫자가 맞지 않아요 (남은 기회 %d번)", d.Left)
	}
	var p struct {
		Accts []xpAcct `json:"accts"`
		TV    []cookie `json:"tv"`
	}
	if json.Unmarshal(plain, &p) != nil {
		return nil, errors.New("받은 내용을 읽지 못했어요")
	}
	ok, _ := json.Marshal(map[string]string{"x": xs, "mac": base64.StdEncoding.EncodeToString(xpMac(key, "received")), "name": me})
	if r2, err := cl.Post(fmt.Sprintf("http://%s:%d/xp/ok", ip, remotePort), "application/json", bytes.NewReader(ok)); err == nil {
		r2.Body.Close()
	}
	return xpImport(p.Accts, p.TV), nil
}

// 받은 계정들을 이 기기의 계정으로 (같은 계정이 이미 있으면 그 계정에 덮어씀, 최대 4개)
func xpImport(accts []xpAcct, tv []cookie) *xpResult {
	res := &xpResult{}
	first := ""
	for _, a := range accts {
		target := ""
		profMu.Lock()
		if a.Acct != nil {
			for _, p := range profs.List {
				if (a.Acct.Email != "" && p.Email == a.Acct.Email) || (a.Acct.Email == "" && a.Acct.Handle != "" && p.Handle == a.Acct.Handle) {
					target = p.ID
				}
			}
		}
		full := len(profs.List) >= maxProfiles
		profMu.Unlock()
		if target == "" {
			if full {
				res.Skipped++
				continue
			}
			target = randHex(5)
		}
		loginTarget = target
		saveLoginCookies(a.YT)
		loginMu.Lock()
		ok := loginPhase != "error"
		loginMu.Unlock()
		if !ok {
			continue
		}
		if first == "" {
			first = activeProfile()
		}
		authMu.Lock() // 계정 정보를 못 불러왔으면(인터넷이 잠깐 안 될 때) 보낸 기기가 알던 이름·메일로
		if account == nil && a.Acct != nil {
			acc := *a.Acct
			account = &acc
			if b, err := json.Marshal(acc); err == nil {
				os.WriteFile(accountPath(), b, 0600)
			}
		}
		cur := account
		authMu.Unlock()
		syncActiveProfileInfo(cur)
		name := "YouTube 계정"
		authMu.Lock()
		if account != nil && account.Name != "" {
			name = account.Name
		} else if a.Acct != nil && a.Acct.Name != "" {
			name = a.Acct.Name
		}
		authMu.Unlock()
		res.Accounts = append(res.Accounts, name)
	}
	if first != "" && activeProfile() != first {
		switchProfile(first) // 보낸 기기에서 쓰던 계정으로
	}
	if len(tv) > 0 {
		for _, s := range tvSites {
			if tvTakeCookies(tv, s.Key) {
				res.TV = append(res.TV, s.Name)
			}
		}
	}
	logf("다른 기기에서 로그인 받음: 계정 %d개, 방송사 %v", len(res.Accounts), res.TV)
	return res
}

func registerXpinHandlers(mux *http.ServeMux) {
	local := func(w http.ResponseWriter, r *http.Request) bool {
		if isRemote(r) {
			http.Error(w, "forbidden", 403)
			return false
		}
		return true
	}
	// 보내기 시작: 6자리 숫자
	mux.HandleFunc("/api/xp/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !local(w, r) {
			return
		}
		accts, tv := xpCollect()
		if len(accts) == 0 && len(tv) == 0 {
			writeJSON(w, map[string]any{"error": "보낼 로그인 정보가 없어요. 먼저 YouTube나 방송사에 로그인해 주세요."})
			return
		}
		xpStop()
		pin := xpRandPin()
		xp.Lock()
		xp.pin, xp.w, xp.exp, xp.tries, xp.used, xp.usedBy, xp.pend = pin, xpW(pin), time.Now().Add(5*time.Minute), 0, false, "", nil
		xp.Unlock()
		rm.Lock()
		rmUp := rm.srv != nil
		rm.Unlock()
		if onAndroid && !rmUp { // 폰: 숫자를 띄운 동안만 이 문을 엶 (로그인 넘기기 말고는 아무것도 하지 않음)
			ln, err := net.Listen("tcp", fmt.Sprintf(":%d", remotePort))
			if err != nil {
				writeJSON(w, map[string]any{"error": "기다릴 문을 열지 못했어요: " + err.Error()})
				return
			}
			h := http.NewServeMux()
			h.HandleFunc("/xp/", xpRemote)
			go (&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
			xp.Lock()
			xp.ln = ln
			xp.Unlock()
		} else if !onAndroid {
			if !rmUp {
				rmStart()
				xp.Lock()
				xp.tempSrv = true
				xp.Unlock()
			}
		}
		go func(pin string) { // 5분 지나면 닫기
			for {
				time.Sleep(3 * time.Second)
				xp.Lock()
				same := xp.pin == pin
				done := !same || !xpActiveLocked()
				xp.Unlock()
				if !same {
					return
				}
				if done {
					time.Sleep(3 * time.Second)
					xpStop()
					return
				}
			}
		}(pin)
		names := []string{}
		for _, a := range accts {
			if a.Acct != nil && a.Acct.Name != "" {
				names = append(names, a.Acct.Name)
			} else {
				names = append(names, "YouTube 계정")
			}
		}
		writeJSON(w, map[string]any{"pin": pin, "exp": 300, "name": xpDeviceName(), "accounts": names, "tv": len(tv) > 0})
	})
	mux.HandleFunc("/api/xp/state", func(w http.ResponseWriter, r *http.Request) {
		xp.Lock()
		defer xp.Unlock()
		writeJSON(w, map[string]any{"used": xp.used, "by": xp.usedBy, "left": int(time.Until(xp.exp).Seconds()), "tries": xp.tries, "on": xp.pin != ""})
	})
	mux.HandleFunc("/api/xp/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && local(w, r) {
			xpStop()
			writeJSON(w, map[string]any{"ok": true})
		}
	})
	// 받는 쪽: 찾기·받기
	mux.HandleFunc("/api/xp/find", func(w http.ResponseWriter, r *http.Request) {
		if !local(w, r) {
			return
		}
		writeJSON(w, map[string]any{"peers": xpFind(), "me": xpLocalIPs()})
	})
	mux.HandleFunc("/api/xp/recv", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !local(w, r) {
			return
		}
		var in struct{ IP, Pin string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		res, err := xpReceive(strings.TrimSpace(in.IP), strings.TrimSpace(in.Pin))
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, res)
	})
}
