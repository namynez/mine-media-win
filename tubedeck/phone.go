package main

// ===== 원격 조작 (폰으로 조작) — MineMusicPlayer의 remote.go와 같은 파일 =====
//
//   - 기본은 꺼짐. 설정에서 켜면 집 안 네트워크(사설 IP)에서만 받는 두 번째 포트를 엽니다.
//     (원래 포트는 지금처럼 이 PC 안에서만 접속됨)
//   - PC 화면의 QR 코드를 찍거나 6자리 번호를 넣어 등록한 기기만 쓸 수 있습니다.
//     기기마다 따로 열쇠(쿠키)를 주고, PC에는 그 열쇠의 해시만 저장합니다.
//   - 소리·영상은 PC에서 나오고, 폰 화면은 조작만 합니다.
//     폰 → /api/remote/cmd → PC 화면(SSE)  /  PC 화면 → /api/remote/state → 폰(SSE)

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

type rDevice struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Hash   string   `json:"hash,omitempty"`   // (예전 형식) 열쇠 하나
	Hashes []string `json:"hashes,omitempty"` // 이 기기의 열쇠들: 주소(와이파이·핫스팟)나 사파리/홈 화면 앱마다 따로 생김
	UA     string   `json:"ua,omitempty"`     // 브라우저 정보 해시: 같은 기기를 다시 연결하면 한 줄로 합침
	Custom bool     `json:"custom,omitempty"` // 사용자가 붙인 이름
	Added  int64    `json:"added"`
	Last   int64    `json:"last"`
}

type rmSaved struct {
	On        bool       `json:"on"`
	AllowAcct bool       `json:"allowAcct,omitempty"` // 폰에서 계정 기능(좋아요·구독·채팅 등) 허용 — TubeDeck
	NoStandby bool       `json:"noStandby,omitempty"` // 창을 닫으면 끝냄 (기본: 트레이에서 리모컨 대기)
	AutoStart bool       `json:"autoStart,omitempty"` // Windows 시작할 때 리모컨 대기로 실행
	OnPair    string     `json:"onPair,omitempty"`    // 폰이 연결되면 PC 화면: min(최소화) · home(기본 화면) · stay(그대로) — 기본값은 프로그램마다
	Devices   []*rDevice `json:"devices"`
}

var rm = struct {
	sync.Mutex
	rmSaved
	code   string // 6자리 번호
	qrTok  string // QR 안에 든 일회성 열쇠
	exp    time.Time
	fails  map[string][]time.Time
	srv    *http.Server
	err    string
	lastSv time.Time

	hand   map[string]handTok   // 다른 Mine-Media 리모컨에서 넘어온 폰용 일회용 열쇠
	pc     map[chan []byte]bool // PC 화면(재생하는 쪽)
	ph     map[chan []byte]bool // 폰들
	state  []byte
	queue  []byte
	pend   [][]byte
	pendAt time.Time
}{fails: map[string][]time.Time{}, hand: map[string]handTok{}, pc: map[chan []byte]bool{}, ph: map[chan []byte]bool{}}

type handTok struct {
	exp  time.Time
	name string // 원래 앱에서 붙인 기기 이름
}

type rmCtxKey struct{}

// 처음 보는 기기가 등록되면 (프로그램마다 알림 등에 씀, 없으면 nil)
var rmOnNewDevice func(name string)

// 원격 기기에서 온 요청인지 (원격 포트로 들어온 요청)
func isRemote(r *http.Request) bool { return r.Context().Value(rmCtxKey{}) != nil }

func rmCookie() string { return fmt.Sprintf("mm_remote_%d", remotePort) }
func rmPath() string   { return filepath.Join(appDir, "remote.json") }

func rmLoad() {
	b, err := os.ReadFile(rmPath())
	if err != nil {
		return
	}
	rm.Lock()
	json.Unmarshal(b, &rm.rmSaved)
	// 예전 형식 정리: 열쇠 목록으로 옮기고, 같은 이름으로 여러 줄 등록된 기기는 한 줄로 합침
	merged := []*rDevice{}
	byName := map[string]*rDevice{}
	for _, d := range rm.Devices {
		if d.Hash != "" {
			d.Hashes = append(d.Hashes, d.Hash)
			d.Hash = ""
		}
		key := d.Name
		if d.UA != "" {
			key = "ua:" + d.UA
		}
		if x := byName[key]; x != nil {
			x.Hashes = append(x.Hashes, d.Hashes...)
			if d.Last > x.Last {
				x.Last = d.Last
			}
			if d.Added < x.Added {
				x.Added = d.Added
			}
			continue
		}
		byName[key] = d
		merged = append(merged, d)
	}
	if len(merged) != len(rm.Devices) {
		logf("remote: 같은 기기 %d줄 → %d줄로 합침", len(rm.Devices), len(merged))
		rm.Devices = merged
		rmSaveLocked()
	}
	rm.Unlock()
}

func rmSaveLocked() {
	b, _ := json.MarshalIndent(rm.rmSaved, "", "  ")
	os.WriteFile(rmPath(), b, 0600)
	rm.lastSv = time.Now()
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func hashTok(t string) string {
	h := sha256.Sum256([]byte("mm-remote:" + t))
	return hex.EncodeToString(h[:])
}

// ---------- 집 안 네트워크 ----------

func privateAddr(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func clientIP(r *http.Request) net.IP {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	return net.ParseIP(h)
}

// 이 PC의 집 안 네트워크 주소들 (가상 어댑터는 뺌). PC 핫스팟(테더링)이 켜져 있으면 그쪽을 맨 앞에
type lanNet struct {
	IP      string `json:"ip"`
	Label   string `json:"label"`
	Hotspot bool   `json:"hotspot,omitempty"`
}

func lanNets() []lanNet {
	out := []lanNet{}
	ifs, _ := net.Interfaces()
	skip := []string{"vethernet", "virtualbox", "vmware", "hyper-v", "wsl", "loopback", "docker", "vpn", "tailscale", "zerotier", "hamachi", "bluetooth", "npcap"}
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(in.Name)
		bad := false
		for _, s := range skip {
			if strings.Contains(name, s) {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || !ip.IsPrivate() {
				continue
			}
			n := lanNet{IP: ip.String()}
			// Windows 모바일 핫스팟: 192.168.137.1, 어댑터 이름 '로컬 영역 연결* 10' 같은 꼴
			switch {
			case strings.HasPrefix(n.IP, "192.168.137.") || strings.Contains(in.Name, "*"):
				n.Hotspot, n.Label = true, "PC 핫스팟(테더링)"
			case strings.Contains(name, "wi-fi") || strings.Contains(name, "wifi") || strings.Contains(name, "wlan") || strings.Contains(name, "무선"):
				n.Label = "와이파이 (" + in.Name + ")"
			case strings.Contains(name, "ethernet") || strings.Contains(name, "이더넷") || strings.Contains(name, "로컬 영역") || strings.Contains(name, "eth"):
				n.Label = "랜선 (" + in.Name + ")"
			default:
				n.Label = in.Name
			}
			out = append(out, n)
		}
	}
	rank := func(n lanNet) int {
		switch {
		case n.Hotspot:
			return 0
		case strings.HasPrefix(n.IP, "192.168."):
			return 1
		case strings.HasPrefix(n.IP, "10."):
			return 2
		}
		return 3
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	if len(out) == 0 { // 안드로이드 11 이상: 네트워크 목록을 못 읽음 → 밖으로 나가는 주소(와이파이)로
		if c, err := net.Dial("udp", "8.8.8.8:53"); err == nil {
			if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.To4() != nil && a.IP.IsPrivate() {
				out = append(out, lanNet{IP: a.IP.String(), Label: "와이파이"})
			}
			c.Close()
		}
	}
	return out
}

func lanIPs() []string {
	out := []string{}
	for _, n := range lanNets() {
		out = append(out, n.IP)
	}
	return out
}

func rmURL(ip string) string { return fmt.Sprintf("http://%s:%d/", ip, remotePort) }

// ---------- 켜기·끄기 ----------

func rmStart() {
	rm.Lock()
	defer rm.Unlock()
	if rm.srv != nil {
		return
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", remotePort))
	if err != nil {
		rm.err = fmt.Sprintf("포트 %d을(를) 열지 못했어요: %v", remotePort, err)
		logf("remote: %v", err)
		return
	}
	rm.err = ""
	if !onAndroid { // 폰·TV는 이름 주소 없이 IP로
		mdnsOnce.Do(startMDNS) // 이름 주소 (IP가 바뀌어도 같은 주소)
	}
	srv := &http.Server{Handler: rmHandler(appMux), ReadHeaderTimeout: 10 * time.Second}
	rm.srv = srv
	go srv.Serve(ln)
	logf("remote: listening on :%d", remotePort)
}

var mdnsOnce sync.Once

// 이름 주소 (mDNS가 대답 중일 때만)
func rmNameURL() string {
	if h := mdnsHost(); h != "" {
		return fmt.Sprintf("http://%s:%d/", h, remotePort)
	}
	return ""
}

// 화면에 보여 줄 이름 주소 (한글 PC 이름이면 한글 그대로. 주소·QR에는 rmNameURL의 영문 꼴을 씀)
func rmNameShow() string {
	if h := mdnsHostShow(); h != "" {
		return fmt.Sprintf("http://%s:%d/", h, remotePort)
	}
	return ""
}

func rmStop() {
	rm.Lock()
	srv := rm.srv
	rm.srv = nil
	for ch := range rm.ph {
		close(ch)
		delete(rm.ph, ch)
	}
	rm.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		srv.Shutdown(ctx)
		cancel()
	}
	rmNotifyPC()
}

// ---------- 원격 포트의 문지기 ----------

func rmDenied(r *http.Request) bool {
	path := r.URL.Path
	for _, p := range []string{"/api/remote/info", "/api/remote/rename", "/api/remote/on", "/api/remote/acct", "/api/remote/onpair", "/api/remote/pairing", "/api/remote/qr.png", "/api/remote/forget", "/api/remote/pc", "/api/remote/state", "/api/remote/queue-set", "/api/remote/handoff"} {
		if path == p {
			return true
		}
	}
	if strings.HasPrefix(path, "/api/tray/") { // 공용 트레이 전용 (이 PC 안에서만)
		return true
	}
	return pathIn(path, remoteDeny) || remoteBlocked(r)
}

// 목록의 경로와 같거나, '/'로 끝나는 항목이면 그 아래 경로
func pathIn(path string, list []string) bool {
	for _, p := range list {
		if path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) {
			return true
		}
	}
	return false
}

// ---------- 다른 Mine-Media 리모컨 (설치돼 있으면 꺼져 있어도 목록에, 고르면 켬) ----------

type peerDef struct {
	ID, Name string
	Port     int
	Dir, Exe string
}

var peerDefs = []peerDef{
	{"music", "음악", 37852, "MineMusicPlayer", "MineMusicPlayer.exe"},
	{"tubedeck", "TubeDeck", 37862, "TubeDeck", "MineTubeDeck.exe"},
	{"pc", "PC 조작", 37882, "PCRemote", "MinePCRemote.exe"},
}

// 다른 프로그램이 이 프로그램을 리모컨용으로 켤 때 (--remote-wake): 폰으로 조작을 켜고 창 없이 대기
var remoteWake = hasArg("--remote-wake")

func peerByPort(port int) (peerDef, bool) {
	for _, p := range peerDefs {
		if p.Port == port {
			return p, true
		}
	}
	return peerDef{}, false
}

func portUp(port int, d time.Duration) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), d)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// 설치 폴더(이 프로그램 폴더의 한 단계 위)에 있는 그 프로그램 exe (없으면 "")
func peerExe(p peerDef) string {
	base := os.Getenv("MINEMEDIA_DIR") // 시험용
	if base == "" {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		base = filepath.Dir(filepath.Dir(exe))
	}
	path := filepath.Join(base, p.Dir, p.Exe)
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		return path
	}
	return ""
}

// 폰 ⇄ 메뉴의 목록: 켜져 있거나 설치돼 있는 리모컨 (off: 지금은 꺼져 있어 고르면 켬)
func rmPeers() []map[string]any {
	out := []map[string]any{}
	for _, p := range peerDefs {
		me := p.Port == remotePort
		up := me || portUp(p.Port, 150*time.Millisecond)
		if up || peerExe(p) != "" {
			out = append(out, map[string]any{"id": p.ID, "name": p.Name, "port": p.Port, "me": me, "off": !up})
		}
	}
	return out
}

// 그 리모컨을 켬: 프로그램이 켜져 있으면 '폰으로 조작'만 켜고, 꺼져 있으면 실행(--remote-wake). 켜지면 true
func rmWake(p peerDef) bool {
	if portUp(p.Port, 300*time.Millisecond) {
		return true
	}
	if portUp(p.Port-1, 300*time.Millisecond) {
		c := &http.Client{Timeout: 5 * time.Second}
		if resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/remote/on", p.Port-1), "application/json", strings.NewReader(`{"On":true}`)); err == nil {
			resp.Body.Close()
		}
		logf("remote: %s 리모컨 켜기 요청", p.Name)
	} else {
		path := peerExe(p)
		if path == "" {
			return false
		}
		cmd := exec.Command(path, "--remote-wake")
		cmd.Dir = filepath.Dir(path)
		if err := cmd.Start(); err != nil {
			logf("remote: %s 실행 실패: %v", p.Name, err)
			return false
		}
		go cmd.Wait()
		logf("remote: 폰에서 고른 %s 리모컨을 켜려고 실행", p.Name)
	}
	for i := 0; i < 100; i++ { // 최대 25초
		time.Sleep(250 * time.Millisecond)
		if portUp(p.Port, 200*time.Millisecond) {
			time.Sleep(300 * time.Millisecond) // 넘겨받기 준비
			return true
		}
	}
	return false
}

// 기기 열쇠: 쿠키, 또는 주소의 ?rk= (아이폰 '홈 화면에 추가' 아이콘은 사파리와 쿠키를 따로 써서 주소로도 받음)
func rmToken(r *http.Request) string {
	if c, err := r.Cookie(rmCookie()); err == nil && len(c.Value) >= 20 {
		return c.Value
	}
	if k := r.URL.Query().Get("rk"); len(k) >= 20 {
		return k
	}
	return ""
}

func rmDeviceFor(r *http.Request) *rDevice {
	tok := rmToken(r)
	if tok == "" {
		return nil
	}
	h := hashTok(tok)
	rm.Lock()
	defer rm.Unlock()
	for _, d := range rm.Devices {
		if hasHash(d, h) {
			now := time.Now().UnixMilli()
			if now-d.Last > 60_000 {
				d.Last = now
				if time.Since(rm.lastSv) > 5*time.Minute {
					rmSaveLocked()
				}
			}
			return d
		}
	}
	return nil
}

func hasHash(d *rDevice, h string) bool {
	for _, x := range d.Hashes {
		if x == h {
			return true
		}
	}
	return d.Hash == h
}

var (
	reIOS     = regexp.MustCompile(`OS (\d+)[_.](\d+)`)
	reAndroid = regexp.MustCompile(`Android [\d.]+; ([^;)]+)\)`)
)

func deviceName(ua string) string {
	u := strings.ToLower(ua)
	ios := ""
	if m := reIOS.FindStringSubmatch(ua); m != nil {
		ios = " (iOS " + m[1] + "." + m[2] + ")"
	}
	model := ""
	if m := reAndroid.FindStringSubmatch(ua); m != nil && strings.TrimSpace(m[1]) != "K" {
		model = " (" + strings.TrimSpace(m[1]) + ")"
	}
	switch {
	case strings.Contains(u, "iphone"):
		return "iPhone" + ios
	case strings.Contains(u, "ipad"), strings.Contains(u, "macintosh") && strings.Contains(u, "mobile"):
		return "iPad" + ios
	case strings.Contains(u, "android") && strings.Contains(u, "mobile"):
		return "안드로이드 폰" + model
	case strings.Contains(u, "android"):
		return "안드로이드 태블릿" + model
	case strings.Contains(u, "macintosh"):
		return "Mac"
	case strings.Contains(u, "windows"):
		return "Windows PC"
	}
	return "기기"
}

func rmIssue(w http.ResponseWriter, r *http.Request) string {
	// 이미 등록된 열쇠를 가지고 다시 연결하면 그대로 씀
	if d := rmDeviceFor(r); d != nil {
		tok := rmToken(r)
		rmSetCookie(w, tok)
		rmPairedNotice(d.Name)
		return tok
	}
	tok := randHex(24)
	now := time.Now().UnixMilli()
	ua := hashTok("ua:" + r.UserAgent())
	rm.Lock()
	// 같은 기기(같은 브라우저 정보)가 다른 주소(와이파이·핫스팟)나 홈 화면 앱으로 다시 연결하면 한 줄에 열쇠만 더함
	var d *rDevice
	for _, x := range rm.Devices {
		if x.UA == ua {
			d = x
			break
		}
	}
	name := deviceName(r.UserAgent())
	if d == nil { // 예전 버전에서 등록한 같은 종류의 기기(브라우저 정보 없음)가 있으면 그 줄을 이어 씀
		base := strings.SplitN(name, " (", 2)[0]
		for _, x := range rm.Devices {
			if x.UA == "" && x.Name == base {
				d = x
				d.UA = ua
				if !d.Custom {
					d.Name = name
				}
				break
			}
		}
	}
	isNew := d == nil
	if d == nil {
		d = &rDevice{ID: randHex(6), Name: name, UA: ua, Added: now}
		rm.Devices = append(rm.Devices, d)
	}
	d.Hashes = append(d.Hashes, hashTok(tok))
	if len(d.Hashes) > 16 {
		d.Hashes = d.Hashes[len(d.Hashes)-16:]
	}
	d.Last = now
	rmSaveLocked()
	rm.Unlock()
	rmSetCookie(w, tok)
	logf("remote: 기기 등록 %s (%s)", d.Name, clientIP(r))
	if isNew && rmOnNewDevice != nil {
		go rmOnNewDevice(d.Name)
	}
	rmPairedNotice(d.Name)
	return tok
}

func rmPairedNotice(name string) {
	rmNotifyPC()
	// PC 화면에 알림: 연결 화면을 닫고 (설정에 따라) 최소화하거나 기본 화면으로
	b, _ := json.Marshal(map[string]any{"type": "paired", "name": name, "act": rmOnPair()})
	rm.Lock()
	sendAll(rm.pc, b)
	rm.Unlock()
}

func rmOnPair() string {
	rm.Lock()
	defer rm.Unlock()
	return rmOnPairLocked()
}

func rmOnPairLocked() string {
	switch rm.OnPair {
	case "home", "stay":
		return rm.OnPair
	case "min":
		if remoteOnPairMin {
			return "min"
		}
	}
	if onAndroid {
		return "stay" // TV·폰: 화면 그대로
	}
	return remoteOnPairDefault
}

func rmSetCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{Name: rmCookie(), Value: tok, Path: "/", MaxAge: 400 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func rmHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !privateAddr(ip) {
			http.Error(w, "집 안 네트워크에서만 접속할 수 있어요", 403)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/xp/") { // 6자리 숫자로 로그인 넘기기 (xpin.go)
			xpRemote(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/x/") { // 안드로이드 앱으로 로그인 넘기기 (xfer.go)
			xferRemote(w, r)
			return
		}
		switch r.URL.Path {
		case "/pair":
			rmPairHandler(w, r)
			return
		case "/icon.png", "/favicon.ico", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png", "/manifest.webmanifest":
			if r.URL.Path == "/manifest.webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json")
				start := "/"
				if rmDeviceFor(r) != nil {
					if t := rmToken(r); rkScript(t) != "" {
						start = "/?rk=" + t
					}
				}
				w.Header().Set("Cache-Control", "no-store")
				fmt.Fprintf(w, `{"name":"%s 리모컨","short_name":"%s","start_url":"%s","scope":"/","display":"standalone","background_color":"#0e1014","theme_color":"#0e1014","icons":[{"src":"/icon.png","sizes":"256x256","type":"image/png"}]}`, remoteAppName, remoteShortName, start)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/icon.png"
			next.ServeHTTP(w, r2)
			return
		}
		if rmDeviceFor(r) == nil {
			if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path != "/" && r.URL.Path != "/index.html" {
				rmJSON(w, 401, map[string]any{"error": "연결이 끊겼어요. PC의 QR 코드로 다시 연결해 주세요.", "pair": true})
				return
			}
			rmPairPage(w, "")
			return
		}
		if _, err := r.Cookie(rmCookie()); err != nil {
			rmSetCookie(w, rmToken(r)) // 주소로 들어온 열쇠를 쿠키로도
		}
		if rmDenied(r) {
			rmJSON(w, 403, map[string]any{"error": "폰에서는 쓸 수 없는 기능이에요"})
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), rmCtxKey{}, true))
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(rmInject(remoteIndex(), rmToken(r)))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// 화면에 '원격' 표시와 폰용 설정을 끼워 넣음
func rmInject(page []byte, tok string) []byte {
	// 아이폰 노치·홈 막대 영역까지 쓰고, 버튼은 안전 영역 안쪽에 (env(safe-area-inset-*))
	page = bytes.Replace(page, []byte(`initial-scale=1">`), []byte(`initial-scale=1, viewport-fit=cover">`), 1)
	tvFix := "" // TV·폰에서 띄운 리모컨: 폰 화면의 'PC'를 'TV'로
	if onAndroid {
		tvFix = `window.__HOSTTV=1;(function(){var s=document.createElement('style');s.textContent='.rcSw,.rcSwMenu{display:none!important}';(document.head||document.documentElement).appendChild(s)})();(function(){var R=/PC/g,t=function(n){if(n.nodeValue.indexOf('PC')>=0)n.nodeValue=n.nodeValue.replace(R,'TV')},f=function(r){var w=document.createTreeWalker(r,NodeFilter.SHOW_TEXT),n;while(n=w.nextNode())t(n)},go=function(){f(document.body);new MutationObserver(function(ms){ms.forEach(function(m){if(m.type==='characterData')t(m.target);m.addedNodes.forEach(function(x){if(x.nodeType===3)t(x);else if(x.nodeType===1)f(x)})})}).observe(document.body,{childList:true,subtree:true,characterData:true})};document.readyState==='loading'?document.addEventListener('DOMContentLoaded',go):go()})();`
	}
	head := []byte(fmt.Sprintf(`<meta name="apple-mobile-web-app-capable" content="yes"><meta name="mobile-web-app-capable" content="yes"><meta name="apple-mobile-web-app-title" content="%s"><meta name="apple-mobile-web-app-status-bar-style" content="black"><link rel="apple-touch-icon" href="/icon.png"><link rel="manifest" href="/manifest.webmanifest"><script>window.__REMOTE=1;%s%s%s</script>`, remoteShortName, rkScript(tok), rmGuardScript(tok), tvFix))
	i := bytes.Index(page, []byte("<script"))
	if j := bytes.Index(page, []byte("</head>")); j >= 0 && (i < 0 || j < i) {
		i = j
	}
	if i < 0 {
		return append(head, page...)
	}
	out := make([]byte, 0, len(page)+len(head))
	out = append(out, page[:i]...)
	out = append(out, head...)
	return append(out, page[i:]...)
}

// 주소에 ?rk=(기기 열쇠)가 없으면 넣어 둠: 아이폰 '홈 화면에 추가' 아이콘은 사파리와 저장 공간이 따로라,
// 아이콘을 처음 열 때 주소의 열쇠로 이 폰을 알아봄
func rkScript(tok string) string {
	ok := len(tok) >= 20
	for _, c := range tok {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			ok = false
		}
	}
	if !ok {
		return ""
	}
	return `(function(){try{var u=new URL(location.href);if(u.searchParams.get('rk')!=='` + tok + `'){u.searchParams.set('rk','` + tok + `');history.replaceState(history.state,'',u.pathname+u.search+u.hash)}}catch(e){}})();`
}

func rmPairHandler(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r).String()
	if k := r.URL.Query().Get("k"); k != "" {
		rm.Lock()
		ok := rm.qrTok != "" && k == rm.qrTok && time.Now().Before(rm.exp)
		name := ""
		if h, found := rm.hand[k]; found {
			delete(rm.hand, k)
			ok, name = time.Now().Before(h.exp), h.name
		}
		rm.Unlock()
		if !ok {
			rmPairPage(w, "QR 코드의 유효 시간이 지났어요. PC에서 [폰 연결하기]를 다시 눌러 새 QR 코드를 찍거나, 화면의 6자리 번호를 넣어 주세요.")
			return
		}
		tok := rmIssue(w, r)
		if name != "" { // 다른 앱에서 붙인 이름을 그대로 (자동 이름일 때만)
			rm.Lock()
			for _, d := range rm.Devices {
				if hasHash(d, hashTok(tok)) && !d.Custom {
					d.Name, d.Custom = name, true
					rmSaveLocked()
				}
			}
			rm.Unlock()
		}
		http.Redirect(w, r, "/?rk="+tok, http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodPost {
		rmPairPage(w, "")
		return
	}
	r.ParseForm()
	code := strings.TrimSpace(r.FormValue("code"))
	rm.Lock()
	now := time.Now()
	var recent []time.Time
	for _, t := range rm.fails[ip] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	rm.fails[ip] = recent
	locked := len(recent) >= 5
	ok := !locked && rm.code != "" && code == rm.code && now.Before(rm.exp)
	if !ok && !locked {
		rm.fails[ip] = append(recent, now)
	}
	rm.Unlock()
	if locked {
		rmPairPage(w, "번호를 여러 번 틀렸어요. 5분 뒤에 다시 해 주세요.")
		return
	}
	if !ok {
		rmPairPage(w, "번호가 맞지 않거나 시간이 지났어요. PC 화면의 번호를 확인해 주세요.")
		return
	}
	tok := rmIssue(w, r)
	http.Redirect(w, r, "/?rk="+tok, http.StatusSeeOther)
}

func rmPairPage(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	esc := strings.NewReplacer("<", "&lt;", ">", "&gt;", "&", "&amp;").Replace
	fmt.Fprintf(w, `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>%[1]s 연결</title><link rel="apple-touch-icon" href="/icon.png"><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0e1014;color:#e8eaee;font-family:-apple-system,"Apple SD Gothic Neo","Malgun Gothic",sans-serif}
.b{width:min(360px,90vw);text-align:center}img{width:72px;height:72px;border-radius:18px}h1{font-size:20px;margin:14px 0 6px}
p{color:#9aa1ad;font-size:14px;line-height:1.6;margin:0 0 18px}.m{color:#ff9b8a;background:#2a1a1a;border-radius:10px;padding:10px 12px}
input{width:100%%;box-sizing:border-box;font-size:30px;letter-spacing:10px;text-align:center;padding:12px;border-radius:12px;border:1px solid #333947;background:#171a21;color:#fff}
button{margin-top:14px;width:100%%;padding:14px;font-size:16px;font-weight:700;border:0;border-radius:12px;background:#1ed760;color:#000}</style></head>
<body><form class="b" method="post" action="/pair"><img src="/icon.png" alt=""><h1>%[1]s 리모컨 연결</h1>
<p>%[3]s</p>%[2]s
<input name="code" inputmode="numeric" pattern="[0-9]*" maxlength="6" autocomplete="one-time-code" placeholder="000000" autofocus>
<button>연결</button></form></body></html>`, remoteAppName, func() string {
		if msg == "" {
			return ""
		}
		return `<p class="m">` + esc(msg) + `</p>`
	}(), remotePairHint)
}

// ---------- 중계 ----------

func sseOpen(w http.ResponseWriter) (http.Flusher, bool) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream", 500)
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 2000\n\n")
	fl.Flush()
	return fl, true
}

func sendAll(set map[chan []byte]bool, b []byte) int {
	n := 0
	for ch := range set {
		select {
		case ch <- b:
			n++
		default:
		}
	}
	return n
}

// PC 화면들에 메시지 (보낸 곳 수)
func rmToPC(m map[string]any) int {
	b, _ := json.Marshal(m)
	rm.Lock()
	defer rm.Unlock()
	return sendAll(rm.pc, b)
}

// PC 화면에 '지금 폰이 몇 대 보고 있는지' 알림 (0이면 상태를 보내지 않아도 됨)
func rmNotifyPC() {
	rm.Lock()
	n := len(rm.ph)
	if time.Since(rmLocalAt) < 15*time.Second { // 이 PC 안의 다른 프로그램(Mine 리모컨 앱 중계)이 상태를 보는 중
		n++
	}
	b, _ := json.Marshal(map[string]any{"type": "clients", "n": n})
	sendAll(rm.pc, b)
	rm.Unlock()
}

// 이 PC 안에서 상태를 읽어 가는 곳(MinePCRemote → Mine 리모컨 앱)이 있으면 PC 화면이 상태를 계속 보내게
var rmLocalAt time.Time

func rmLocalWatch() {
	rm.Lock()
	first := time.Since(rmLocalAt) >= 15*time.Second
	rmLocalAt = time.Now()
	rm.Unlock()
	if first {
		rmNotifyPC()
		go func() {
			for {
				time.Sleep(5 * time.Second)
				rm.Lock()
				idle := time.Since(rmLocalAt) >= 15*time.Second
				rm.Unlock()
				if idle {
					rmNotifyPC()
					return
				}
			}
		}()
	}
}

func registerRemote(mux *http.ServeMux) {
	rmLoad()
	rm.Lock()
	if remoteWake && !rm.On {
		rm.On = true
		rmSaveLocked()
		logf("remote: 다른 리모컨에서 켜 달라고 해서 폰으로 조작을 켬")
	}
	on := rm.On
	rm.Unlock()
	if on {
		go rmStart()
	}

	info := func() map[string]any {
		ips := lanIPs()
		rm.Lock()
		defer rm.Unlock()
		devs := []map[string]any{}
		for _, d := range rm.Devices {
			devs = append(devs, map[string]any{"id": d.ID, "name": d.Name, "added": d.Added, "last": d.Last})
		}
		out := map[string]any{"nameUrl": rmNameURL(), "nameShow": rmNameShow(), "nets": lanNets(), "standby": !rm.NoStandby, "autoStart": rm.AutoStart, "on": rm.On, "allowAcct": rm.AllowAcct, "onPair": rmOnPairLocked(), "running": rm.srv != nil, "port": remotePort, "ips": ips, "devices": devs, "error": rm.err, "phones": len(rm.ph)}
		if len(ips) > 0 {
			out["url"] = rmURL(ips[0])
		}
		if pub := publicNetworks(); len(pub) > 0 {
			out["publicNet"] = pub
		}
		return out
	}
	mux.HandleFunc("/api/remote/info", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, info()) })
	mux.HandleFunc("/api/remote/on", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ On bool }
		json.NewDecoder(r.Body).Decode(&b)
		rm.Lock()
		rm.On = b.On
		rmSaveLocked()
		rm.Unlock()
		if b.On {
			rmStart()
		} else {
			rmStop()
		}
		standbyApply()
		writeJSON(w, info())
	})
	mux.HandleFunc("/api/remote/acct", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ On bool }
		json.NewDecoder(r.Body).Decode(&b)
		rm.Lock()
		rm.AllowAcct = b.On
		rmSaveLocked()
		rm.Unlock()
		writeJSON(w, info())
	})
	mux.HandleFunc("/api/remote/onpair", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Act string }
		json.NewDecoder(r.Body).Decode(&b)
		rm.Lock()
		rm.OnPair = b.Act
		rmSaveLocked()
		rm.Unlock()
		writeJSON(w, info())
	})
	// PC 창 최소화 (음악: 미니 플레이어로, TubeDeck: 창 최소화)
	mux.HandleFunc("/api/remote/minimize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		go remoteMinimize()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/remote/pairing", func(w http.ResponseWriter, r *http.Request) {
		n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
		rm.Lock()
		rm.code = fmt.Sprintf("%06d", n.Int64())
		rm.qrTok = randHex(16)
		rm.exp = time.Now().Add(10 * time.Minute)
		code, tok := rm.code, rm.qrTok
		rm.Unlock()
		// 네트워크마다 QR 주소 (폰이 붙은 네트워크의 것을 골라 찍음)
		nets := lanNets()
		list := []map[string]any{}
		for _, n := range nets {
			u := rmURL(n.IP) + "pair?k=" + tok
			list = append(list, map[string]any{"ip": n.IP, "label": n.Label, "hotspot": n.Hotspot, "url": rmURL(n.IP), "qr": "/api/remote/qr.png?u=" + url.QueryEscape(u)})
		}
		out := map[string]any{"code": code, "minutes": 10, "nets": list}
		if nu := rmNameURL(); nu != "" {
			u := nu + "pair?k=" + tok
			out["nameUrl"], out["nameQr"] = nu, "/api/remote/qr.png?u="+url.QueryEscape(u)
			out["nameShow"] = rmNameShow()
		}
		if len(list) > 0 {
			out["url"], out["qr"] = list[0]["url"], list[0]["qr"]
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/remote/qr.png", func(w http.ResponseWriter, r *http.Request) {
		png, err := qrcode.Encode(r.URL.Query().Get("u"), qrcode.Medium, 360)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(png)
	})
	// 등록한 기기 이름 바꾸기 (PC에서만)
	mux.HandleFunc("/api/remote/rename", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID, Name string }
		json.NewDecoder(r.Body).Decode(&b)
		n := strings.TrimSpace(b.Name)
		if len([]rune(n)) > 30 {
			n = string([]rune(n)[:30])
		}
		rm.Lock()
		for _, d := range rm.Devices {
			if d.ID == b.ID {
				if n == "" { // 비우면 자동 이름으로
					d.Custom = false
				} else {
					d.Name, d.Custom = n, true
				}
			}
		}
		rmSaveLocked()
		rm.Unlock()
		writeJSON(w, info())
	})
	mux.HandleFunc("/api/remote/forget", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		rm.Lock()
		keep := rm.Devices[:0]
		for _, d := range rm.Devices {
			if b.ID != "*" && d.ID != b.ID {
				keep = append(keep, d)
			}
		}
		rm.Devices = keep
		rmSaveLocked()
		// 등록이 풀린 폰은 연결도 끊음
		for ch := range rm.ph {
			close(ch)
			delete(rm.ph, ch)
		}
		rm.Unlock()
		rmNotifyPC()
		writeJSON(w, info())
	})

	// PC 화면: 폰에서 온 명령을 받음
	mux.HandleFunc("/api/remote/pc", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := sseOpen(w)
		if !ok {
			return
		}
		ch := make(chan []byte, 32)
		rm.Lock()
		rm.pc[ch] = true
		pend := rm.pend
		if time.Since(rm.pendAt) > 20*time.Second {
			pend = nil
		}
		rm.pend = nil
		n := len(rm.ph)
		if time.Since(rmLocalAt) < 15*time.Second { // 앱(MinePCRemote 중계)이 이미 상태를 보는 중: 화면이 늦게 떠도 바로 보내게
			n++
		}
		rm.Unlock()
		defer func() {
			rm.Lock()
			delete(rm.pc, ch)
			gone := len(rm.pc) == 0
			rm.Unlock()
			if gone {
				// PC 화면이 닫힘(리모컨 대기): 잠시 기다려도 다시 안 붙으면 폰에 알림
				go func() {
					time.Sleep(4 * time.Second)
					rm.Lock()
					if len(rm.pc) == 0 {
						rm.state = nil
						sendAll(rm.ph, []byte(`{"type":"pcgone"}`))
					}
					rm.Unlock()
				}()
			}
		}()
		fmt.Fprintf(w, "data: {\"type\":\"clients\",\"n\":%d}\n\n", n)
		for _, b := range pend {
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fl.Flush()
		tk := time.NewTicker(25 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-tk.C:
				fmt.Fprint(w, ": k\n\n")
				fl.Flush()
			}
		}
	})
	// PC 화면 → 폰: 지금 상태
	mux.HandleFunc("/api/remote/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet { // 이 PC 안에서만 (폰 쪽 주소에서는 막혀 있음): 지금 상태
			rmLocalWatch()
			rm.Lock()
			st := rm.state
			rm.Unlock()
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if len(st) == 0 {
				st = []byte("{}")
			}
			w.Write(st)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if len(b) > 0 && json.Valid(b) {
			rm.Lock()
			rm.state = b
			sendAll(rm.ph, b)
			rm.Unlock()
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/remote/queue-set", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if len(b) > 0 && json.Valid(b) {
			rm.Lock()
			rm.queue = b
			rm.Unlock()
		}
		w.WriteHeader(204)
	})
	// 폰: 상태 받기
	mux.HandleFunc("/api/remote/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := sseOpen(w)
		if !ok {
			return
		}
		ch := make(chan []byte, 16)
		rm.Lock()
		rm.ph[ch] = true
		st := rm.state
		npc := len(rm.pc)
		rm.Unlock()
		rmNotifyPC()
		defer func() {
			rm.Lock()
			if rm.ph[ch] {
				delete(rm.ph, ch)
			}
			rm.Unlock()
			rmNotifyPC()
		}()
		fmt.Fprintf(w, "data: {\"type\":\"hello\",\"pc\":%d}\n\n", npc)
		if st != nil {
			fmt.Fprintf(w, "data: %s\n\n", st)
		}
		fl.Flush()
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b, ok := <-ch:
				if !ok {
					return
				}
				// 상태는 쌓이면 마지막 것만
				for len(ch) > 0 {
					if nb, ok2 := <-ch; ok2 {
						b = nb
					} else {
						return
					}
				}
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-tk.C:
				fmt.Fprint(w, ": k\n\n")
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("/api/remote/queue", func(w http.ResponseWriter, r *http.Request) {
		rm.Lock()
		q := rm.queue
		rm.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if q == nil {
			q = []byte("{}")
		}
		w.Write(q)
	})
	// PC(Windows) 전체 볼륨: 폰 리모컨의 볼륨 막대 (프로그램 안 볼륨이 아니라 스피커 볼륨)
	mux.HandleFunc("/api/remote/sysvol", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				V      *float64
				Mute   *bool
				Toggle bool
			}
			json.NewDecoder(r.Body).Decode(&b)
			var err error
			if b.V != nil {
				err = sysVolumeSet(*b.V)
			}
			if b.Mute != nil {
				err = sysMuteSet(*b.Mute)
			}
			if b.Toggle {
				if _, m, e := sysVolumeGet(); e == nil {
					err = sysMuteSet(!m)
				} else {
					err = e
				}
			}
			if err != nil {
				rmJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
		}
		v, m, err := sysVolumeGet()
		if err != nil {
			rmJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"v": v, "muted": m})
	})
	// 이 PC 안의 다른 Mine-Media 프로그램이 '이미 등록한 폰'을 넘길 때 쓰는 일회용 열쇠 (이 PC 안에서만)
	mux.HandleFunc("/api/remote/handoff", func(w http.ResponseWriter, r *http.Request) {
		if ip := clientIP(r); r.Method != http.MethodPost || isRemote(r) || ip == nil || !ip.IsLoopback() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var b struct{ Name string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		k := randHex(16)
		rm.Lock()
		for t, h := range rm.hand {
			if time.Now().After(h.exp) {
				delete(rm.hand, t)
			}
		}
		rm.hand[k] = handTok{exp: time.Now().Add(time.Minute), name: strings.TrimSpace(b.Name)}
		rm.Unlock()
		writeJSON(w, map[string]any{"k": k})
	})
	// 폰: 다른 Mine-Media 리모컨으로 가기 — 그 프로그램에 이 폰을 넘겨서 다시 연결하지 않아도 바로 열림
	mux.HandleFunc("/api/remote/go", func(w http.ResponseWriter, r *http.Request) {
		to := 0
		fmt.Sscanf(r.URL.Query().Get("to"), "%d", &to)
		if to != 37852 && to != 37862 && to != 37882 {
			http.Error(w, "bad target", 400)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		if strings.Contains(host, ":") { // IPv6
			host = "[" + host + "]"
		}
		dest := fmt.Sprintf("http://%s:%d/", host, to)
		if isRemote(r) && !portUp(to, 300*time.Millisecond) {
			// 설치돼 있지만 꺼져 있으면 켜고(리모컨이 꺼져 있으면 리모컨만 켜고) 넘어감
			if p, ok := peerByPort(to); !ok || !rmWake(p) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(503)
				fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><body style="font-family:sans-serif;background:#0e1014;color:#e8eaf0;padding:40px 24px;text-align:center"><p style="font-size:18px">%s 리모컨을 켜지 못했어요</p><p style="color:#9aa3b5">PC에서 그 프로그램을 직접 실행해 보세요.</p><p><a style="color:#8fb0ff" href="javascript:history.back()">돌아가기</a></p>`, p.Name)
				return
			}
		}
		if isRemote(r) {
			name := ""
			if d := rmDeviceFor(r); d != nil && d.Custom {
				name = d.Name
			}
			body, _ := json.Marshal(map[string]string{"Name": name})
			c := &http.Client{Timeout: 3 * time.Second}
			if resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/remote/handoff", to-1), "application/json", bytes.NewReader(body)); err == nil {
				var out struct{ K string }
				json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
				resp.Body.Close()
				if out.K != "" {
					dest += "pair?k=" + out.K
				}
			}
		}
		http.Redirect(w, r, dest, http.StatusSeeOther)
	})
	// 폰 화면의 [PC 창] 버튼: GET은 지금 상태(내려가 있는지), POST {Act: "min"|"restore"}
	mux.HandleFunc("/api/remote/pcwin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct{ Act string }
			json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&b)
			remotePCWin(b.Act)
			time.Sleep(700 * time.Millisecond) // 창이 바뀐 뒤의 상태로 대답
		}
		writeJSON(w, map[string]any{"min": remoteIsMin()})
	})
	// 같은 PC에서 켜져 있는 다른 Mine-Media 리모컨 (폰 화면에서 서로 오가는 버튼용)
	mux.HandleFunc("/api/remote/peers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, rmPeers())
	})
	// 폰 → PC 화면: 명령
	mux.HandleFunc("/api/remote/cmd", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		var probe map[string]any
		if json.Unmarshal(b, &probe) != nil {
			http.Error(w, "bad json", 400)
			return
		}
		probe["type"] = "cmd"
		remoteOnCmd(probe)
		b, _ = json.Marshal(probe)
		rm.Lock()
		n := sendAll(rm.pc, b)
		if n == 0 {
			rm.pend = append(rm.pend, b)
			if len(rm.pend) > 20 {
				rm.pend = rm.pend[len(rm.pend)-20:]
			}
			rm.pendAt = time.Now()
		}
		rm.Unlock()
		if n == 0 {
			rmNoPC()
			rmJSON(w, 202, map[string]any{"queued": true})
			return
		}
		w.WriteHeader(204)
	})
}

func rmJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
