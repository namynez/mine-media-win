package main

// PC ↔ 폰(안드로이드 앱), PC ↔ PC 동기화 — TubeDeck의 '로그인 보내기'와 같은 절차
//  · 기다리는 PC: 설정 › [동기화] → QR과 6자리 코드를 보여 줌
//  · 연결하는 쪽(폰 또는 다른 PC): 같은 네트워크에서 기다리는 PC를 찾아(또는 QR을 찍어) 코드로 연결
//  1) PC 설정 › [폰 앱과 동기화] → 한 번 쓰는 주소를 QR로 보여 줌
//     QR 주소: http://<PC>:37852/s/<코드>   (같은 집 네트워크에서만, 10분 동안 아무것도 안 하면 끝)
//  2) 폰 앱 설정 › [PC와 동기화] → 카메라로 QR → 폰 엔진이 PC에 직접 연결
//  3) 폰 화면에서 어느 쪽 내용으로 맞출지 고름: PC → 폰 / 폰 → PC / 합치기  (내 리스트·만든 리스트)
//     + PC '내 음악' 파일을 폰으로 받기 (폰의 음악/MineMusic 폴더, 이미 있는 파일은 건너뜀)
// 유튜브에서 받은 소리(임시 저장·보관)는 옮기지 않음: 기기마다 따로 받음

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// ================= PC 쪽 =================

var syncSrv = struct {
	sync.Mutex
	code    string
	last    time.Time // 마지막 사용 (10분 지나면 끝)
	phone   string    // 처음 연결한 폰의 주소 (다른 기기는 막음)
	phase   string    // wait | connected | working | done
	msg     string
	tempSrv bool
	pin     string // 6자리 코드 (QR 대신 손으로 넣기)
	pinBad  int    // 틀린 횟수 (10번이면 이 코드는 막음)
	peer    string // 연결한 기기 이름
}{}

const syncIdle = 10 * time.Minute

func syncValid(code string) bool {
	return syncSrv.code != "" && len(code) == len(syncSrv.code) && code == syncSrv.code && time.Since(syncSrv.last) < syncIdle
}

type syncMusicItem struct {
	ID     string  `json:"id"`
	Rel    string  `json:"rel"` // 폰에 둘 경로 (폴더이름/하위/파일)
	Size   int64   `json:"size"`
	Mtime  int64   `json:"mtime"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Album  string  `json:"album,omitempty"`
	Dur    float64 `json:"dur,omitempty"`
	path   string
}

var reSyncBad = regexp.MustCompile(`[\\:*?"<>|\x00-\x1f]`)

func cleanRel(p string) string {
	var parts []string
	for _, s := range strings.Split(filepath.ToSlash(p), "/") {
		s = strings.TrimSpace(reSyncBad.ReplaceAllString(s, "_"))
		s = strings.TrimRight(s, ". ")
		if s == "" || s == "." || s == ".." {
			continue
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "/")
}

// PC '내 음악' 목록 (폰으로 보낼 것)
func syncMusicList() []syncMusicItem {
	lm.Lock()
	defer lm.Unlock()
	var out []syncMusicItem
	for _, it := range lm.Items {
		if it.Tx { // 폰에서 재생되지 않는 형식(WMA 등)은 뺌
			continue
		}
		rel := ""
		if rd := syncRecvDir(); lmInFolder(it.Path, rd) {
			if r, err := filepath.Rel(rd, it.Path); err == nil {
				rel = r
			}
		}
		for _, d := range lm.Folders {
			if rel != "" {
				break
			}
			if lmInFolder(it.Path, d) {
				if r, err := filepath.Rel(d, it.Path); err == nil {
					rel = filepath.Base(d) + "/" + r
				}
				break
			}
		}
		if rel == "" {
			rel = "PC 파일/" + filepath.Base(it.Path)
		}
		h := sha1.Sum([]byte(strings.ToLower(it.Path)))
		out = append(out, syncMusicItem{ID: hex.EncodeToString(h[:10]), Rel: cleanRel(rel), Size: it.Size, Mtime: it.Mtime,
			Title: it.Title, Artist: it.Artist, Album: it.Album, Dur: it.Dur, path: it.Path})
	}
	sort.Slice(out, func(a, b int) bool { return naturalLess(out[a].Rel, out[b].Rel) })
	return out
}

type syncListsDoc struct {
	My    []Song     `json:"my"`
	Lists []UserList `json:"lists"`
}

func syncReadLists() syncListsDoc {
	d := syncListsDoc{My: loadMyList(), Lists: loadExtraLists()}
	if d.My == nil {
		d.My = []Song{}
	}
	if d.Lists == nil {
		d.Lists = []UserList{}
	}
	return d
}

// 바꾸기 전에 지금 것을 한 벌 남겨 둠 (잘못 골랐을 때 되돌릴 수 있게)
func syncBackup() {
	ts := time.Now().Format("20060102-150405")
	dir := filepath.Join(appDir, "sync-backup")
	os.MkdirAll(dir, 0755)
	b, _ := json.Marshal(syncReadLists())
	os.WriteFile(filepath.Join(dir, "lists-"+ts+".json"), b, 0644)
	// 오래된 것은 10개만 남김
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 10 {
		sort.Slice(ents, func(a, b int) bool { return ents[a].Name() < ents[b].Name() })
		for _, e := range ents[:len(ents)-10] {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func syncWriteLists(d syncListsDoc) error {
	syncBackup()
	if err := saveMyList(cleanSongs(d.My)); err != nil {
		return err
	}
	extraMu.Lock()
	defer extraMu.Unlock()
	ls := make([]UserList, 0, len(d.Lists))
	for _, l := range d.Lists {
		if strings.TrimSpace(l.Name) == "" {
			continue
		}
		if l.ID == "" || l.ID == "my" {
			l.ID = newID()
		}
		l.Songs = cleanSongs(l.Songs)
		if l.At == 0 {
			l.At = time.Now().UnixMilli()
		}
		ls = append(ls, l)
	}
	err := saveExtraListsLocked(ls)
	go syncOffline() // 새로 담긴 곡 보관
	return err
}

func listsSummary(d syncListsDoc) map[string]any {
	var ls []map[string]any
	for _, l := range d.Lists {
		ls = append(ls, map[string]any{"name": l.Name, "count": len(l.Songs)})
	}
	return map[string]any{"my": len(d.My), "lists": ls}
}

func registerSync(mux *http.ServeMux) {
	// PC: 시작 (이 PC 화면에서만)
	mux.HandleFunc("/api/sync/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || isRemote(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		if onAndroid { // 폰: 동기화 주소(/s/...)만 받는 작은 문을 잠깐 엶
			if err := syncPhoneListen(); err != nil {
				writeJSON(w, map[string]any{"error": "연결을 받을 수 없어요: " + err.Error()})
				return
			}
		}
		rm.Lock()
		running := rm.srv != nil || onAndroid
		rm.Unlock()
		if !running {
			rmStart()
			rm.Lock()
			running = rm.srv != nil
			e := rm.err
			rm.Unlock()
			if !running {
				writeJSON(w, map[string]any{"error": "연결을 받을 수 없어요: " + e})
				return
			}
		}
		syncSrv.Lock()
		if !running || syncSrv.code == "" {
			syncSrv.tempSrv = syncSrv.tempSrv || !running
		}
		rm.Lock()
		syncSrv.tempSrv = (syncSrv.tempSrv || !rm.On) && !onAndroid
		rm.Unlock()
		syncSrv.code, syncSrv.last, syncSrv.phone, syncSrv.phase, syncSrv.msg = randHex(16), time.Now(), "", "wait", ""
		syncSrv.pin, syncSrv.pinBad, syncSrv.peer = randPin(), 0, ""
		code, pin := syncSrv.code, syncSrv.pin
		syncSrv.Unlock()
		go syncExpire(code)
		var nets []map[string]any
		for _, n := range syncLocalNets() {
			u := fmt.Sprintf("http://%s:%d/s/%s", n.IP, remotePort, code)
			nets = append(nets, map[string]any{"label": n.Label, "url": u, "hotspot": n.Hotspot})
		}
		d := syncReadLists()
		writeJSON(w, map[string]any{"nets": nets, "code": code, "pin": pin, "name": devName(), "kind": devKind(), "port": remotePort, "pc": listsSummary(d), "music": len(syncMusicList())})
	})
	mux.HandleFunc("/api/sync/state", func(w http.ResponseWriter, r *http.Request) {
		syncSrv.Lock()
		defer syncSrv.Unlock()
		active := syncSrv.code != "" && time.Since(syncSrv.last) < syncIdle
		writeJSON(w, map[string]any{"active": active, "phase": syncSrv.phase, "msg": syncSrv.msg, "phone": syncSrv.phone, "peer": syncSrv.peer, "left": int((syncIdle - time.Since(syncSrv.last)).Seconds())})
	})
	mux.HandleFunc("/api/sync/stop", func(w http.ResponseWriter, r *http.Request) {
		if isRemote(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		syncSrv.Lock()
		syncSrv.code = ""
		syncSrv.Unlock()
		syncPhoneClose()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/sync/qr.png", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("u")
		syncSrv.Lock()
		ok := syncSrv.code != "" && strings.HasSuffix(u, "/s/"+syncSrv.code)
		syncSrv.Unlock()
		if !ok || isRemote(r) {
			http.NotFound(w, r)
			return
		}
		png, err := qrcode.Encode(u, qrcode.Medium, 360)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(png)
	})
	registerSyncPhone(mux)
}

func syncExpire(code string) {
	for {
		time.Sleep(10 * time.Second)
		syncSrv.Lock()
		if syncSrv.code != code {
			syncSrv.Unlock()
			break
		}
		if time.Since(syncSrv.last) >= syncIdle {
			syncSrv.code = ""
			syncSrv.Unlock()
			break
		}
		syncSrv.Unlock()
	}
	syncSrv.Lock()
	temp := syncSrv.tempSrv
	if syncSrv.code == "" {
		syncSrv.tempSrv = false
	}
	cur := syncSrv.code
	syncSrv.Unlock()
	if cur == "" {
		go func() { time.Sleep(5 * time.Second); syncPhoneClose() }()
	}
	if temp && cur == "" { // 동기화하려고 잠깐 연 포트: '폰으로 조작'을 켜 두지 않았으면 닫음
		rm.Lock()
		on := rm.On
		rm.Unlock()
		if !on {
			time.Sleep(5 * time.Second)
			rmStop()
		}
	}
}

// 원격 포트(37852)의 /s/... : 짝을 맺지 않은 폰도 들어올 수 있는 곳 (코드가 맞을 때만)
func syncRemote(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/s/")
	switch rest {
	case "near": // 같은 네트워크의 기기가 '동기화를 기다리는 PC'를 찾을 때
		host := devName()
		syncSrv.Lock()
		active := syncSrv.code != "" && time.Since(syncSrv.last) < syncIdle && syncSrv.phone == ""
		syncSrv.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"app": "MineMusicPlayer", "name": host, "kind": devKind(), "waiting": active})
		return
	case "pin": // 6자리 코드 → 연결 주소의 코드
		var b struct{ Pin, Name string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		syncSrv.Lock()
		active := syncSrv.code != "" && time.Since(syncSrv.last) < syncIdle
		switch {
		case r.Method != http.MethodPost || !active:
			syncSrv.Unlock()
			http.Error(w, "expired", 410)
		case syncSrv.pinBad >= 10:
			syncSrv.Unlock()
			http.Error(w, "too many", 429)
		case strings.TrimSpace(strings.ReplaceAll(b.Pin, " ", "")) != syncSrv.pin:
			syncSrv.pinBad++
			syncSrv.Unlock()
			time.Sleep(600 * time.Millisecond)
			http.Error(w, "wrong", 403)
		default:
			code := syncSrv.code
			if n := strings.TrimSpace(b.Name); n != "" && len(n) < 80 {
				syncSrv.peer = n
			}
			syncSrv.Unlock()
			writeJSON(w, map[string]any{"code": code})
		}
		return
	}
	code, sub, _ := strings.Cut(rest, "/")
	ip := clientIP(r).String()
	syncSrv.Lock()
	ok := syncValid(code)
	if ok && sub != "" && syncSrv.phone != "" && syncSrv.phone != ip {
		syncSrv.Unlock()
		http.Error(w, "다른 기기가 이미 연결했어요", 409)
		return
	}
	if ok && sub != "" {
		syncSrv.last = time.Now()
		if syncSrv.phone == "" {
			syncSrv.phone = ip
			syncSrv.phase = "connected"
			logf("동기화: 기기(%s) 연결", ip)
		}
	}
	syncSrv.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		time.Sleep(300 * time.Millisecond)
		if sub == "" {
			syncPage(w, false, code)
			return
		}
		http.Error(w, "expired", 410)
		return
	}
	switch {
	case sub == "":
		syncPage(w, true, code)
	case sub == "info":
		host := devName()
		ms := syncMusicList()
		var bytes int64
		for _, m := range ms {
			bytes += m.Size
		}
		writeJSON(w, map[string]any{"app": "MineMusicPlayer", "ver": appVersion, "name": host, "kind": devKind(), "lists": listsSummary(syncReadLists()), "music": len(ms), "musicBytes": bytes})
	case sub == "lists" && r.Method == http.MethodGet:
		writeJSON(w, syncMapLists(syncReadLists(), clientExportSong))
	case sub == "lists" && r.Method == http.MethodPost:
		var d syncListsDoc
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&d); err != nil {
			http.Error(w, "bad", 400)
			return
		}
		if err := syncWriteLists(syncMapLists(d, clientImporter())); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		syncSetPhase("working", "상대 기기의 리스트를 받았어요")
		writeJSON(w, map[string]any{"ok": true})
	case sub == "music":
		writeJSON(w, syncMusicList())
	case sub == "yt": // 리스트 곡의 받아 둔 유튜브 소리 파일 목록 (함께 받기를 고르면)
		writeJSON(w, syncYTList())
	case strings.HasPrefix(sub, "y/"):
		syncServeYT(w, r, strings.TrimPrefix(sub, "y/"))
	case strings.HasPrefix(sub, "f/"):
		id := strings.TrimPrefix(sub, "f/")
		var p string
		for _, m := range syncMusicList() {
			if m.ID == id {
				p = m.path
				break
			}
		}
		f, err := os.Open(p)
		if p == "" || err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", "application/octet-stream")
		syncSetPhase("working", "")
		http.ServeContent(w, r, "", st.ModTime(), f)
	case sub == "done":
		var b struct{ Msg string }
		json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&b)
		syncSetPhase("done", b.Msg)
		go rmNotifyPC()
		w.WriteHeader(204)
	default:
		http.NotFound(w, r)
	}
}

func syncSetPhase(ph, msg string) {
	syncSrv.Lock()
	syncSrv.phase = ph
	if msg != "" {
		syncSrv.msg = msg
	}
	syncSrv.Unlock()
}

// 폰의 기본 카메라로 찍어 브라우저로 들어온 경우: 앱으로 넘겨 줌
func syncPage(w http.ResponseWriter, ok bool, code string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	msg := `<p>이 폰에 <b>MineMusicPlayer 안드로이드 앱</b>이 설치되어 있어야 해요.</p><a class="b" id="go" href="#">MineMusicPlayer 앱에서 동기화</a>`
	if !ok {
		msg = `<p>이 QR은 만료됐어요.<br>PC의 MineMusicPlayer 설정에서 다시 만들어 주세요.</p>`
	}
	fmt.Fprintf(w, `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>MineMusicPlayer 동기화</title><style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0e1014;color:#eee;font-family:system-ui,sans-serif;text-align:center}
.c{padding:28px 22px;max-width:360px}img{width:72px;height:72px;border-radius:18px}h1{font-size:20px;margin:14px 0 8px}p{color:#aab;line-height:1.6;font-size:14.5px}
.b{display:block;margin:22px auto 0;padding:15px 18px;border-radius:14px;background:linear-gradient(135deg,#1db954,#16a0c4);color:#fff;font-weight:700;text-decoration:none;font-size:16px}
</style></head><body><div class="c"><img src="/icon.png" alt=""><h1>PC ↔ 폰 동기화</h1>%s</div>
<script>
var g=document.getElementById('go');
if(g){var u='intent://sync?u='+encodeURIComponent(location.origin+'/s/%s')+'#Intent;scheme=minemusic;package=com.octopusy.minemusic;end';
g.href=u; if(/Android/i.test(navigator.userAgent)) setTimeout(function(){location.href=u},300);}
</script></body></html>`, msg, html.EscapeString(code))
}

// ================= 폰 쪽 (안드로이드 앱 안의 엔진) =================

type syncSession struct {
	base  string // http://PC:37852/s/<코드>/
	info  map[string]any
	music []syncMusicItem
	yt    []syncYTItem // 상대가 받아 둔 리스트 곡 소리 파일
	ytOld bool         // 상대가 옛 버전이라 곡 파일을 못 줌
}

var syncPh = struct {
	sync.Mutex
	s        *syncSession
	running  bool
	cancel   context.CancelFunc
	phase    string // lists | music | done | error
	msg      string
	err      string
	done     int
	total    int
	bytes    int64
	allBytes int64
	cur      string
	result   map[string]any
}{}

var syncHTTP = &http.Client{Timeout: 20 * time.Second}
var syncFileHTTP = &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 20 * time.Second, IdleConnTimeout: 30 * time.Second}}

var reSyncURL = regexp.MustCompile(`^http://([0-9a-zA-Z.\-]+|\[[0-9a-fA-F:]+\]):(\d+)/s/([0-9a-f]{32})/?$`)

func syncGet(ctx context.Context, s *syncSession, sub string, v any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", s.base+sub, nil)
	resp, err := syncHTTP.Do(req)
	if err != nil {
		return syncNetErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 410 {
		return errors.New("QR이 만료됐어요. PC에서 다시 만들어 주세요")
	}
	if resp.StatusCode == 409 {
		return errors.New("다른 기기가 이미 이 QR로 연결했어요. PC에서 다시 만들어 주세요")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("PC 응답 오류 (%d)", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(v)
}

func syncPost(ctx context.Context, s *syncSession, sub string, v any) error {
	b, _ := json.Marshal(v)
	req, _ := http.NewRequestWithContext(ctx, "POST", s.base+sub, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := syncHTTP.Do(req)
	if err != nil {
		return syncNetErr(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("PC 응답 오류 (%d)", resp.StatusCode)
	}
	return nil
}

func syncNetErr(err error) error {
	var ne net.Error
	if errors.As(err, &ne) || strings.Contains(err.Error(), "connect") {
		return errors.New("PC에 연결하지 못했어요. 폰과 PC가 같은 Wi-Fi인지 확인해 주세요")
	}
	return err
}

// 받아 둘 폴더: 폰은 음악/MineMusic, PC는 내 음악(Music)\MineMusic
func syncRecvDir() string {
	if onAndroid {
		return phoneSyncDir()
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Music", "MineMusic")
	}
	return filepath.Join(appDir, "synced-music")
}

// 이 기기에 이미 있는 파일인지 (같은 크기). PC는 '내 음악'에 같은 자리(폴더이름/하위/파일)의 파일이 있어도 있는 것으로
func syncHaveFn() func(m syncMusicItem) bool {
	local := map[string]int64{}
	for _, x := range syncMusicList() {
		local[strings.ToLower(x.Rel)] = x.Size
	}
	dir := syncRecvDir()
	return func(m syncMusicItem) bool {
		if sz, ok := local[strings.ToLower(m.Rel)]; ok && sz == m.Size {
			return true
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m.Rel)))
		return err == nil && st.Size() == m.Size
	}
}

// 6자리 코드를 보내 연결 주소를 받음
func syncPinCode(ctx context.Context, ip, pin string) (string, error) {
	port := remotePort
	if h, p, err := net.SplitHostPort(ip); err == nil { // 주소:포트 로 넣은 경우
		ip = h
		fmt.Sscan(p, &port)
	}
	pi := net.ParseIP(ip)
	if pi == nil || !privateAddr(pi) {
		return "", errors.New("집 안 네트워크의 PC가 아니에요")
	}
	b, _ := json.Marshal(map[string]string{"Pin": pin, "Name": devName()})
	base := fmt.Sprintf("http://%s:%d/s/", ip, port)
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"pin", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := syncHTTP.Do(req)
	if err != nil {
		return "", syncNetErr(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 403:
		return "", errors.New("코드가 맞지 않아요. 상대 PC 화면의 6자리 코드를 다시 확인해 주세요")
	case 429:
		return "", errors.New("코드를 너무 많이 틀렸어요. 상대 PC에서 [동기화]를 다시 열어 새 코드를 받아 주세요")
	case 410:
		return "", errors.New("상대 PC가 동기화를 기다리고 있지 않아요. 상대 PC 설정 › [동기화]를 먼저 열어 주세요")
	default:
		return "", fmt.Errorf("상대 PC 응답 오류 (%d)", resp.StatusCode)
	}
	var j struct{ Code string }
	json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&j)
	if len(j.Code) != 32 {
		return "", errors.New("상대 PC에서 연결 주소를 받지 못했어요")
	}
	return base + j.Code, nil
}

// 같은 네트워크에서 동기화를 기다리는 PC 찾기 (주소 끝자리 1~254에 잠깐씩 물어봄)
func syncScan(ctx context.Context) []map[string]any {
	mine := map[string]bool{}
	var bases []string
	add := func(ip net.IP) {
		ip = ip.To4()
		if ip == nil || !ip.IsPrivate() {
			return
		}
		mine[ip.String()] = true
		b := fmt.Sprintf("%d.%d.%d.", ip[0], ip[1], ip[2])
		for _, x := range bases {
			if x == b {
				return
			}
		}
		bases = append(bases, b)
	}
	for _, n := range syncLocalNets() {
		add(net.ParseIP(n.IP))
	}
	cl := &http.Client{Timeout: 900 * time.Millisecond}
	var mu sync.Mutex
	var out []map[string]any
	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for _, b := range bases {
		for i := 1; i < 255; i++ {
			ip := b + fmt.Sprint(i)
			if mine[ip] {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(ip string) {
				defer func() { <-sem; wg.Done() }()
				if ctx.Err() != nil {
					return
				}
				req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://%s:%d/s/near", ip, remotePort), nil)
				resp, err := cl.Do(req)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				var j struct {
					App, Name string
					Waiting   bool
				}
				if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&j) != nil || j.App != "MineMusicPlayer" {
					return
				}
				mu.Lock()
				out = append(out, map[string]any{"ip": ip, "name": j.Name, "waiting": j.Waiting})
				mu.Unlock()
			}(ip)
		}
	}
	wg.Wait()
	sort.Slice(out, func(a, b int) bool {
		wa, wb := out[a]["waiting"].(bool), out[b]["waiting"].(bool)
		if wa != wb {
			return wa
		}
		return fmt.Sprint(out[a]["name"]) < fmt.Sprint(out[b]["name"])
	})
	return out
}

// 이 기기 이름: PC는 컴퓨터 이름, 폰은 제조사·모델 (앱이 MM_DEVNAME 으로 알려 줌)
func devName() string {
	if onAndroid {
		if n := strings.TrimSpace(os.Getenv("MM_DEVNAME")); n != "" {
			return n
		}
		return "안드로이드 폰"
	}
	h, _ := os.Hostname()
	return h
}

func devKind() string {
	if onAndroid {
		return "phone"
	}
	return "pc"
}

// 이 기기의 집 안 네트워크 주소들 (안드로이드는 네트워크 목록을 못 읽는 경우가 있어서, 밖으로 나가는 길의 내 주소로)
func syncLocalNets() []lanNet {
	ns := lanNets()
	if len(ns) == 0 {
		if c, err := net.Dial("udp", "192.168.0.1:9"); err == nil { // 실제로 보내지는 않음
			if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.To4() != nil && a.IP.IsPrivate() {
				ns = append(ns, lanNet{IP: a.IP.To4().String(), Label: "와이파이"})
			}
			c.Close()
		}
	}
	return ns
}

// 폰이 기다리는 쪽일 때: 동기화 주소(/s/...)만 받는 문
var syncPhoneSrv struct {
	sync.Mutex
	srv *http.Server
}

func syncPhoneListen() error {
	syncPhoneSrv.Lock()
	defer syncPhoneSrv.Unlock()
	if syncPhoneSrv.srv != nil {
		return nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", remotePort))
	if err != nil {
		return err
	}
	mx := http.NewServeMux()
	mx.HandleFunc("/s/", syncRemote)
	mx.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) { appMux.ServeHTTP(w, r) })
	srv := &http.Server{Handler: mx, ReadHeaderTimeout: 10 * time.Second}
	syncPhoneSrv.srv = srv
	go srv.Serve(ln)
	logf("동기화: 폰이 연결을 기다림 (포트 %d)", remotePort)
	return nil
}

func syncPhoneClose() {
	if !onAndroid {
		return
	}
	syncSrv.Lock()
	active := syncSrv.code != ""
	syncSrv.Unlock()
	syncPhoneSrv.Lock()
	defer syncPhoneSrv.Unlock()
	if syncPhoneSrv.srv != nil && !active {
		syncPhoneSrv.srv.Close()
		syncPhoneSrv.srv = nil
	}
}

func randPin() string {
	var n uint64
	fmt.Sscanf(randHex(4), "%x", &n)
	return fmt.Sprintf("%06d", n%1000000)
}

func mergeSongs(a, b []Song) []Song {
	out := append([]Song{}, a...)
	seen := map[string]bool{}
	at := map[string]int{}
	for i, s := range a {
		seen[songKey(s)] = true
		at[songKey(s)] = i
	}
	for _, s := range b {
		if i, ok := at[songKey(s)]; ok && betterMarks(s.Marks, out[i].Marks) {
			out[i].Marks = s.Marks // 제목을 더 많이 찾은 쪽(같으면 곡이 많은 쪽)을 살림
		}
		if !seen[songKey(s)] {
			seen[songKey(s)] = true
			out = append(out, s)
		}
	}
	return out
}

func listKey(n string) string { return strings.ToLower(strings.TrimSpace(n)) }

func mergeLists(pc, ph syncListsDoc) syncListsDoc {
	out := syncListsDoc{My: mergeSongs(pc.My, ph.My)}
	idx := map[string]int{}
	for _, l := range pc.Lists {
		idx[listKey(l.Name)] = len(out.Lists)
		out.Lists = append(out.Lists, l)
	}
	for _, l := range ph.Lists {
		if i, ok := idx[listKey(l.Name)]; ok {
			out.Lists[i].Songs = mergeSongs(out.Lists[i].Songs, l.Songs)
			if l.At > out.Lists[i].At {
				out.Lists[i].At = l.At
			}
			continue
		}
		idx[listKey(l.Name)] = len(out.Lists)
		out.Lists = append(out.Lists, l)
	}
	return out
}

func registerSyncPhone(mux *http.ServeMux) {
	// 찍은 QR로 PC에 연결해 양쪽 내용 요약
	mux.HandleFunc("/api/sync/connect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || isRemote(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct{ URL, IP, Pin string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		u := strings.TrimSpace(b.URL)
		if u == "" && b.IP != "" { // 찾은 PC + 6자리 코드
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			c, err := syncPinCode(ctx, strings.TrimSpace(b.IP), b.Pin)
			cancel()
			if err != nil {
				writeJSON(w, map[string]any{"error": err.Error()})
				return
			}
			u = c
		}
		if m := reSyncURL.FindStringSubmatch(u); m == nil {
			writeJSON(w, map[string]any{"error": "MineMusicPlayer 동기화 주소가 아니에요. 상대 PC의 MineMusicPlayer 설정 › [동기화]에 나온 QR이나 6자리 코드를 써 주세요."})
			return
		} else if ip := net.ParseIP(strings.Trim(m[1], "[]")); ip != nil && !privateAddr(ip) {
			writeJSON(w, map[string]any{"error": "집 안 네트워크의 PC가 아니에요"})
			return
		}
		pu, _ := url.Parse(strings.TrimSuffix(u, "/") + "/")
		s := &syncSession{base: pu.String()}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := syncGet(ctx, s, "info", &s.info); err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		if app, _ := s.info["app"].(string); app != "MineMusicPlayer" {
			writeJSON(w, map[string]any{"error": "MineMusicPlayer가 아닌 곳이에요"})
			return
		}
		if err := syncGet(ctx, s, "music", &s.music); err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		if err := syncGet(ctx, s, "yt", &s.yt); err != nil {
			s.ytOld, s.yt = true, nil
		}
		var ytNew int
		var ytNewBytes int64
		for _, it := range s.yt {
			if syncYTWant(it) {
				ytNew++
				ytNewBytes += it.Size
			}
		}
		var newN int
		var newBytes int64
		have := syncHaveFn()
		for _, m := range s.music {
			if !have(m) {
				newN++
				newBytes += m.Size
			}
		}
		syncPh.Lock()
		if syncPh.running {
			syncPh.Unlock()
			writeJSON(w, map[string]any{"error": "이미 동기화하는 중이에요"})
			return
		}
		syncPh.s = s
		syncPh.phase, syncPh.err, syncPh.msg, syncPh.result = "", "", "", nil
		syncPh.Unlock()
		writeJSON(w, map[string]any{"pc": s.info, "phone": listsSummary(syncReadLists()), "self": map[string]any{"name": devName(), "kind": devKind()}, "musicNew": newN, "musicNewBytes": newBytes, "musicAll": len(s.music), "dir": syncRecvDir(),
			"ytAll": len(s.yt), "ytNew": ytNew, "ytNewBytes": ytNewBytes, "ytOld": s.ytOld})
	})
	// 실행: {Mode: pc|phone|merge|"" (리스트는 그대로), Music: true}
	mux.HandleFunc("/api/sync/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || isRemote(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		var b struct {
			Mode  string
			Music bool
			YT    bool // 리스트 곡의 소리 파일도 함께 받기
		}
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		syncPh.Lock()
		s := syncPh.s
		if s == nil || syncPh.running {
			syncPh.Unlock()
			writeJSON(w, map[string]any{"error": "먼저 PC의 QR을 찍어 주세요"})
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		syncPh.running, syncPh.cancel = true, cancel
		syncPh.phase, syncPh.err, syncPh.msg, syncPh.done, syncPh.total, syncPh.bytes, syncPh.allBytes, syncPh.cur = "lists", "", "", 0, 0, 0, 0, ""
		syncPh.Unlock()
		go syncRun(ctx, s, b.Mode, b.Music, b.YT)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/sync/scan", func(w http.ResponseWriter, r *http.Request) {
		if isRemote(r) {
			http.Error(w, "forbidden", 403)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		writeJSON(w, map[string]any{"list": syncScan(ctx)})
	})
	mux.HandleFunc("/api/sync/progress", func(w http.ResponseWriter, r *http.Request) {
		syncPh.Lock()
		defer syncPh.Unlock()
		writeJSON(w, map[string]any{"running": syncPh.running, "phase": syncPh.phase, "msg": syncPh.msg, "error": syncPh.err,
			"done": syncPh.done, "total": syncPh.total, "bytes": syncPh.bytes, "allBytes": syncPh.allBytes, "cur": syncPh.cur, "result": syncPh.result})
	})
	mux.HandleFunc("/api/sync/cancel", func(w http.ResponseWriter, r *http.Request) {
		syncPh.Lock()
		if syncPh.cancel != nil {
			syncPh.cancel()
		}
		syncPh.Unlock()
		w.WriteHeader(204)
	})
}

func syncRun(ctx context.Context, s *syncSession, mode string, music, yt bool) {
	defer func() {
		if r := recover(); r != nil {
			logf("동기화 오류: %v\n%s", r, debug.Stack())
			syncPh.Lock()
			syncPh.running, syncPh.phase, syncPh.err = false, "error", fmt.Sprintf("내부 오류: %v", r)
			syncPh.Unlock()
		}
	}()
	res := map[string]any{}
	need := map[string]bool{} // 리스트에 담긴 PC 파일 곡 (음악 받기를 꺼도 이것은 받음)
	fail := func(err error) {
		syncPh.Lock()
		syncPh.running, syncPh.phase, syncPh.err, syncPh.result = false, "error", err.Error(), res
		if ctx.Err() != nil {
			syncPh.err = "멈췄어요"
		}
		syncPh.Unlock()
		logf("동기화 실패: %v", err)
	}
	// 0) 리스트 곡의 소리 파일 (리스트를 쓰기 전에 받아 두어야 이 기기가 같은 곡을 따로 다시 받지 않음)
	if yt && len(s.yt) > 0 {
		var keys map[string]bool // 리스트를 상대 쪽(또는 합친 것)으로 맞추면 상대 리스트 곡 모두, 아니면 이 기기 리스트에 있는 곡만
		if mode != "pc" && mode != "merge" {
			keys = map[string]bool{}
			for _, x := range allListSongs() {
				keys[songKey(x)] = true
			}
		}
		syncRunYT(ctx, s, s.yt, keys, res)
		if ctx.Err() != nil {
			fail(ctx.Err())
			return
		}
		syncPh.Lock()
		syncPh.phase, syncPh.cur = "lists", ""
		syncPh.Unlock()
	}
	// 1) 리스트
	if mode == "pc" || mode == "phone" || mode == "merge" {
		var pc syncListsDoc
		if err := syncGet(ctx, s, "lists", &pc); err != nil {
			fail(err)
			return
		}
		if mode != "phone" {
			syncMapLists(pc, func(s Song) Song {
				if strings.HasPrefix(s.Local, syncRelPrefix) {
					need[strings.ToLower(strings.TrimPrefix(s.Local, syncRelPrefix))] = true
				}
				return s
			})
		}
		pc = syncMapLists(pc, clientImporter())
		ph := syncReadLists()
		var out syncListsDoc
		switch mode {
		case "pc":
			out = pc
			if err := syncWriteLists(out); err != nil {
				fail(err)
				return
			}
		case "phone":
			out = ph
			if err := syncPost(ctx, s, "lists", syncMapLists(out, clientExportSong)); err != nil {
				fail(err)
				return
			}
		case "merge":
			out = mergeLists(pc, ph)
			if err := syncPost(ctx, s, "lists", syncMapLists(out, clientExportSong)); err != nil {
				fail(err)
				return
			}
			if err := syncWriteLists(out); err != nil {
				fail(err)
				return
			}
		}
		res["lists"] = listsSummary(out)
		res["mode"] = mode
	}
	// 2) PC '내 음악' 파일 → 폰 (끄면 리스트에 담긴 파일만)
	if music || len(need) > 0 {
		var todo []syncMusicItem
		var all int64
		have := syncHaveFn()
		for _, m := range s.music {
			if (music || need[strings.ToLower(m.Rel)]) && !have(m) {
				todo = append(todo, m)
				all += m.Size
			}
		}
		syncPh.Lock()
		syncPh.phase, syncPh.total, syncPh.allBytes = "music", len(todo), all
		syncPh.Unlock()
		dir := syncRecvDir()
		if err := os.MkdirAll(dir, 0755); err != nil {
			fail(fmt.Errorf("음악 폴더에 쓸 수 없어요: %v", err))
			return
		}
		var got []string
		var errs int
		for _, m := range todo {
			if ctx.Err() != nil {
				break
			}
			syncPh.Lock()
			syncPh.cur = m.Title
			if m.Artist != "" {
				syncPh.cur = m.Artist + " - " + m.Title
			}
			syncPh.Unlock()
			dst := filepath.Join(dir, filepath.FromSlash(m.Rel))
			if err := syncFetchFile(ctx, s, m, dst); err != nil {
				if ctx.Err() != nil {
					break
				}
				errs++
				logf("동기화 파일 실패 %s: %v", m.Rel, err)
				continue
			}
			got = append(got, dst)
			syncPh.Lock()
			syncPh.done++
			syncPh.Unlock()
		}
		// 받은 곡을 폰의 '내 음악'에
		covered := false
		lm.Lock()
		for _, d := range lm.Folders {
			if lmInFolder(dir+"/x", d) || sameDir(d, dir) {
				covered = true
			}
		}
		lm.Unlock()
		if !covered {
			lmAddFolder(dir)
		}
		if len(got) > 0 {
			lmResolve(got, true)
			lmSaveIfDirty()
		}
		res["music"] = len(got)
		res["musicErr"] = errs
		if ctx.Err() != nil {
			fail(ctx.Err())
			return
		}
	}
	msg := "동기화를 마쳤어요"
	syncPost(context.Background(), s, "done", map[string]any{"Msg": devName() + "와(과) 동기화를 마쳤어요"})
	syncPh.Lock()
	syncPh.running, syncPh.phase, syncPh.msg, syncPh.result, syncPh.cur = false, "done", msg, res, ""
	syncPh.Unlock()
	logf("동기화 끝: %v", res)
}

func syncFetchFile(ctx context.Context, s *syncSession, m syncMusicItem, dst string) error {
	os.MkdirAll(filepath.Dir(dst), 0755)
	// 받는 중인 파일: 폰의 음악 폴더에는 음악 형식 이름만 만들 수 있어서(안드로이드 규칙) 확장자는 그대로 두고,
	// 숨은 폴더(.partial)에 두어 다른 음악 앱·'내 음악'에 보이지 않게 함
	pd := filepath.Join(syncRecvDir(), ".partial")
	os.MkdirAll(pd, 0755)
	tmp := filepath.Join(pd, m.ID+strings.ToLower(filepath.Ext(dst)))
	var have int64
	if st, err := os.Stat(tmp); err == nil && st.Size() < m.Size {
		have = st.Size() // 이어 받기
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", s.base+"f/"+m.ID, nil)
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := syncFileHTTP.Do(req)
	if err != nil {
		return syncNetErr(err)
	}
	defer resp.Body.Close()
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	switch resp.StatusCode {
	case 206:
		flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	case 200:
		have = 0
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(tmp, flag, 0644)
	if err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			syncPh.Lock()
			syncPh.bytes += int64(n)
			syncPh.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	f.Close()
	if st, err := os.Stat(tmp); err != nil || st.Size() != m.Size {
		return errors.New("크기가 맞지 않음")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	if m.Mtime > 0 {
		t := time.UnixMilli(m.Mtime)
		os.Chtimes(dst, t, t)
	}
	return nil
}

// ── 리스트에 담긴 '내 음악' 파일 곡: 기기마다 경로가 달라서 주고받을 때 바꿔 줌 ──
// PC 경로 ⇄ "mm-rel:폴더이름/하위/파일" ⇄ 폰의 Music/MineMusic/폴더이름/하위/파일
// 바꿀 수 없는 경로(그 기기에만 있는 파일)는 그대로 두어 되돌아와도 잃지 않음
const syncRelPrefix = "mm-rel:"

func syncMapLists(d syncListsDoc, f func(Song) Song) syncListsDoc {
	mp := func(ss []Song) []Song {
		out := make([]Song, len(ss))
		for i, s := range ss {
			if s.Local != "" {
				s = f(s)
			}
			out[i] = s
		}
		return out
	}
	o := syncListsDoc{My: mp(d.My), Lists: make([]UserList, len(d.Lists))}
	for i, l := range d.Lists {
		l.Songs = mp(l.Songs)
		o.Lists[i] = l
	}
	if o.My == nil {
		o.My = []Song{}
	}
	return o
}

// PC 파일 경로 → 폰으로 보낼 상대 경로 (syncMusicList와 같은 규칙)
func pcRelOf(p string) string {
	if rd := syncRecvDir(); lmInFolder(p, rd) {
		if r, err := filepath.Rel(rd, p); err == nil {
			return cleanRel(r)
		}
	}
	lm.Lock()
	defer lm.Unlock()
	for _, d := range lm.Folders {
		if lmInFolder(p, d) {
			if r, err := filepath.Rel(d, p); err == nil {
				return cleanRel(filepath.Base(d) + "/" + r)
			}
		}
	}
	if _, ok := lm.Items[strings.ToLower(p)]; ok {
		return cleanRel("PC 파일/" + filepath.Base(p))
	}
	return ""
}

// PC: 내보낼 때
func pcExportSong(s Song) Song {
	if strings.HasPrefix(s.Local, syncRelPrefix) {
		return s
	}
	if r := pcRelOf(s.Local); r != "" {
		s.Local = syncRelPrefix + r
	}
	return s
}

// PC: 받을 때 (같은 상대 경로의 PC 파일을 찾음)
func pcImporter() func(Song) Song {
	byRel := map[string]string{}
	for _, m := range syncMusicList() {
		byRel[strings.ToLower(m.Rel)] = m.path
	}
	return func(s Song) Song { return pcImportSong(s, byRel) }
}

func pcImportSong(s Song, byRel map[string]string) Song {
	if !strings.HasPrefix(s.Local, syncRelPrefix) {
		return s
	}
	rel := strings.TrimPrefix(s.Local, syncRelPrefix)
	if p, ok := byRel[strings.ToLower(rel)]; ok {
		s.Local, s.Tx = p, false
		return s
	}
	lm.Lock()
	folders := append([]string{}, lm.Folders...)
	lm.Unlock()
	first, rest, _ := strings.Cut(rel, "/")
	for _, d := range folders {
		if rest != "" && strings.EqualFold(filepath.Base(d), first) {
			p := filepath.Join(d, filepath.FromSlash(rest))
			if _, err := os.Stat(p); err == nil {
				s.Local = p
				s.Tx = readAudioTags(p).NeedTx || lmConvert[strings.ToLower(filepath.Ext(p))]
				return s
			}
		}
	}
	return s // PC에 없는 파일: 그대로 (다시 폰으로 가면 원래 자리로)
}

// 연결한 쪽(폰 또는 PC)이 받은 리스트의 곡 경로를 이 기기에 맞게
func clientImporter() func(Song) Song {
	pi := pcImporter()
	dir := syncRecvDir()
	return func(s Song) Song {
		s = pi(s)                                      // 이 기기 '내 음악'에 같은 파일이 있으면 그것
		if strings.HasPrefix(s.Local, syncRelPrefix) { // 없으면 받아 둘 자리 (리스트에 담긴 파일은 함께 받음)
			s.Local = filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(s.Local, syncRelPrefix)))
			s.Tx = !onAndroid && lmConvert[strings.ToLower(filepath.Ext(s.Local))] // 폰은 엔진이 코덱을 보고 알아서
		}
		return s
	}
}

// 연결한 쪽이 보낼 곡
func clientExportSong(s Song) Song {
	dir := syncRecvDir()
	if lmInFolder(s.Local, dir) {
		if r, err := filepath.Rel(dir, s.Local); err == nil {
			s.Local = syncRelPrefix + filepath.ToSlash(r)
			return s
		}
	}
	return pcExportSong(s)
}

// 폰: PC에서 받은 곡
func phoneImportSong(s Song) Song {
	if strings.HasPrefix(s.Local, syncRelPrefix) {
		s.Local = filepath.Join(phoneSyncDir(), filepath.FromSlash(strings.TrimPrefix(s.Local, syncRelPrefix)))
		s.Tx = false // 폰은 엔진이 코덱을 보고 알아서 디코딩
	}
	return s
}

// 폰: PC로 보낼 곡 (PC에서 받은 폴더 안의 파일만 바꿀 수 있음)
func phoneExportSong(s Song) Song {
	dir := phoneSyncDir()
	if lmInFolder(s.Local, dir) {
		if r, err := filepath.Rel(dir, s.Local); err == nil {
			s.Local = syncRelPrefix + filepath.ToSlash(r)
		}
	}
	return s
}
