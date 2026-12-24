package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------- 오프라인 보관 ----------------
// 영상을 이 프로그램 폴더에 받아 두고, 인터넷이 없어도 앱 안에서 재생한다.

type OffItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel,omitempty"`
	Duration string  `json:"duration,omitempty"`
	Status   string  `json:"status"` // queued | downloading | done | error
	Progress float64 `json:"progress"`
	Size     int64   `json:"size,omitempty"`
	Height   int     `json:"height,omitempty"`
	Err      string  `json:"err,omitempty"`
	At       int64   `json:"at"`
	Q        int     `json:"q,omitempty"` // 고른 화질(세로 픽셀, 이하로 받음)
}

// 저장 화질: 360 · 480 · 720 · 1080 (기본: PC 1080, 안드로이드 720)
func offQ(q int) int {
	switch {
	case q <= 0:
		if onAndroid {
			return 720
		}
		return 1080
	case q <= 360:
		return 360
	case q <= 480:
		return 480
	case q <= 720:
		return 720
	}
	return 1080
}

// ---- 안드로이드: 'Wi-Fi에서만 받기' ----
var (
	offNetType atomic.Value // "wifi" | "cell" | "none" | "" (모름)
	offPaused  bool         // 모바일 데이터로 바뀌어서 받기를 멈춤 (다시 대기열로)
	offPauseID string       // 사용자가 [멈춤]을 누른 영상 (받던 중)
)

// 설정 '봇 확인 때 로그인 계정으로 다시' (기본 끔)
func botLoginOn() bool {
	libMu.Lock()
	defer libMu.Unlock()
	v, _ := lib.Settings["botLogin"].(bool)
	return v
}

// '로그인 먼저' 모드 (12-24 사용자: 막혀서 로그인으로 다시 불러오면 24시간 동안 유지 — 막히는 요청을 먼저 보내는 헛걸음·지연을 없앰)
const botFirstFor = 24 * time.Hour

func botFirstUntil() time.Time {
	libMu.Lock()
	defer libMu.Unlock()
	v, _ := lib.Settings["botFirstUntil"].(float64)
	return time.Unix(int64(v), 0)
}

func botFirstOn() bool { return loggedIn() && time.Now().Before(botFirstUntil()) }

func botFirstStart(why string) {
	libMu.Lock()
	lib.Settings["botFirstUntil"] = float64(time.Now().Add(botFirstFor).Unix())
	libMu.Unlock()
	saveLibraryLater()
	logf("로그인 먼저 모드 24시간: %s", why)
}

func botFirstStop() {
	libMu.Lock()
	delete(lib.Settings, "botFirstUntil")
	libMu.Unlock()
	saveLibraryLater()
	logf("로그인 먼저 모드 끝 (사용자)")
}

// 영상 ⚙ 메뉴 '로그인 계정으로 다시 불러오기' (12-23 사용자: 일회성): 그 영상만 2분 안 한 번
var botOnce sync.Map // id → time.Time

func botLoginFor(id string) bool {
	if botLoginOn() || botFirstOn() {
		return true
	}
	if v, ok := botOnce.Load(id); ok && time.Since(v.(time.Time)) < 2*time.Minute {
		return true
	}
	return false
}

func offWifiOnly() bool {
	libMu.Lock()
	defer libMu.Unlock()
	v, ok := lib.Settings["offWifiOnly"].(bool)
	return !ok || v
}

// 지금 받으면 안 되는 이유: "wifi"(Wi-Fi 기다림) | "net"(인터넷 기다림) | ""
func offWaitReason() string {
	if !onAndroid {
		return ""
	}
	t, _ := offNetType.Load().(string)
	if t == "none" {
		return "net"
	}
	if t == "cell" && offWifiOnly() {
		return "wifi"
	}
	return ""
}

var (
	offMu     sync.Mutex
	offItems  = map[string]*OffItem{}
	offLoaded bool
	offWake   = make(chan struct{}, 1)
	offCancel context.CancelFunc
	offCurID  string
)

// 보관 위치: 설정에서 고른 폴더가 있으면 그곳, 없으면 프로그램 폴더 안
var offDirCustom atomic.Value // string

func defaultOffDir() string { return filepath.Join(appDir, "offline") }
func offlineDir() string {
	if s, _ := offDirCustom.Load().(string); s != "" {
		return s
	}
	return defaultOffDir()
}
func offIndexPath() string { return filepath.Join(offlineDir(), "index.json") }

func offLoad() {
	if offLoaded {
		return
	}
	offLoaded = true
	b, err := os.ReadFile(offIndexPath())
	if err != nil {
		return
	}
	var list []*OffItem
	json.Unmarshal(b, &list)
	for _, it := range list {
		if it.Status == "downloading" {
			it.Status = "queued"
		}
		offItems[it.ID] = it
	}
}

func offSaveLocked() {
	os.MkdirAll(offlineDir(), 0755)
	var list []*OffItem
	for _, it := range offItems {
		list = append(list, it)
	}
	b, _ := json.MarshalIndent(list, "", " ")
	os.WriteFile(offIndexPath(), b, 0644)
}

func offFile(id string) string { return filepath.Join(offlineDir(), id+".mp4") }

// 보관이 끝난 영상 파일 (없으면 "")
func offlineReady(id string) string {
	offMu.Lock()
	defer offMu.Unlock()
	offLoad()
	if it := offItems[id]; it != nil && it.Status == "done" {
		if fileExists(offFile(id)) {
			return "/offline/" + id + ".mp4"
		}
		if offHlsReady(id) { // 안드로이드 보관본 (HLS 조각)
			return offHlsURL(id)
		}
	}
	return ""
}

func offlineInfo(id string) *OffItem {
	offMu.Lock()
	defer offMu.Unlock()
	if it := offItems[id]; it != nil {
		c := *it
		return &c
	}
	return nil
}

var reOffPct = regexp.MustCompile(`([\d.]+)%`)
var reOffHlsPath = regexp.MustCompile(`^(master|v|a)\.m3u8$|^[va]/(init\d+\.mp4|\d{5}\.seg)$`)

func offWorker() {
	for {
		if offWaitReason() != "" { // Wi-Fi·인터넷을 기다림
			select {
			case <-offWake:
			case <-time.After(5 * time.Second):
			}
			continue
		}
		offMu.Lock()
		offLoad()
		var next *OffItem
		for _, it := range offItems {
			if it.Status == "queued" && (next == nil || it.At < next.At) {
				next = it
			}
		}
		if next != nil {
			next.Status = "downloading" // 멈췄다 이어 받으면 진행률은 그대로에서
			offCurID = next.ID
		}
		offMu.Unlock()
		if next == nil {
			<-offWake
			continue
		}
		var err error
		if onAndroid { // yt-dlp 없이 HLS 조각으로
			err = offDownloadHLS(next.ID)
		} else {
			for !toolsReady() {
				time.Sleep(time.Second)
			}
			err = offDownload(next.ID)
		}
		offMu.Lock()
		offCurID = ""
		if it := offItems[next.ID]; it != nil {
			if err != nil && offPauseID == it.ID && errors.Is(err, context.Canceled) { // [멈춤]: 받은 데까지 두고 기다림
				it.Status, it.Err = "paused", ""
			} else if err != nil && offPaused && errors.Is(err, context.Canceled) { // 모바일 데이터로 바뀜·끝내기: 다시 대기열로 (다음에 이어 받기)
				it.Status, it.Err = "queued", ""
			} else if err != nil {
				it.Status, it.Err = "error", err.Error()
			} else {
				it.Status, it.Progress, it.Err = "done", 1, ""
				if st, e := os.Stat(offFile(it.ID)); e == nil {
					it.Size = st.Size()
				} else if offHlsReady(it.ID) {
					it.Size = dirSize(offHlsDir(it.ID))
				}
			}
		}
		offPaused = false
		offPauseID = ""
		offSaveLocked()
		offMu.Unlock()
	}
}

func offDownload(id string) error {
	os.MkdirAll(offlineDir(), 0755)
	ctx, cancel := context.WithCancel(context.Background())
	offMu.Lock()
	offCancel = cancel
	offMu.Unlock()
	defer cancel()
	// 1080p 이하 H.264 + AAC를 하나의 mp4로 (ffmpeg이 없으면 360p 단일 파일)
	q := 1080
	offMu.Lock()
	if it := offItems[id]; it != nil {
		q = offQ(it.Q)
	}
	offMu.Unlock()
	format := "18/b[ext=mp4]"
	if _, err := exec.LookPath("ffmpeg"); err == nil || fileExists(filepath.Join(appDir, "tools", exeName("ffmpeg"))) {
		format = fmt.Sprintf("bv*[height<=%d][vcodec^=avc1]+ba[ext=m4a]/b[ext=mp4][height<=%d]/18", q, q)
	}
	tmpl := filepath.Join(offlineDir(), id+".%(ext)s")
	dlArgs := []string{"-f", format, "--merge-output-format", "mp4", "--no-playlist", "--continue", "--newline", // 받다 만 .part 파일이 있으면 이어 받음
		"--progress-template", "download:%(progress._percent_str)s|%(info.height)s",
		"-o", tmpl, "https://www.youtube.com/watch?v=" + id}
	if botFirstOn() { // 로그인 먼저 모드: 저장도 처음부터 로그인 정보로 (받는 동안만 임시 파일)
		if cf, cerr := writeYtCookies(); cerr == nil {
			defer os.Remove(cf)
			dlArgs = append([]string{"--cookies", cf}, dlArgs...)
		}
	}
	cmd := ytCmd(ctx, dlArgs...)
	// 멈춤·끝내기: yt-dlp는 안에서 자식 프로세스를 하나 더 띄우므로 자식까지 함께 끝냄
	cmd.Cancel = func() error { killTree(cmd.Process); return nil }
	cmd.WaitDelay = 5 * time.Second
	out, _ := cmd.StdoutPipe()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	// 영상+소리를 따로 받으므로 두 번째 파일부터는 진행률을 절반 위로
	part := 0
	last := -1.0
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		l := sc.Text()
		if strings.Contains(l, "[download] Destination") {
			part++
		}
		if m := reOffPct.FindStringSubmatch(l); m != nil {
			p, _ := strconv.ParseFloat(m[1], 64)
			if p < last && part == 0 {
				part = 1
			}
			last = p
			pr := p / 100
			if part >= 2 {
				pr = 0.85 + pr*0.15
			} else if strings.Contains(format, "+") {
				pr = pr * 0.85
			}
			offMu.Lock()
			if it := offItems[id]; it != nil {
				it.Progress = pr
				if hs := strings.SplitN(l, "|", 2); len(hs) == 2 {
					if h, err := strconv.Atoi(strings.TrimSpace(hs[1])); err == nil && h > it.Height {
						it.Height = h
					}
				}
			}
			offMu.Unlock()
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return context.Canceled
		}
		return &offErr{friendlyYTError(lastErrLine(stderr.String()))}
	}
	if !fileExists(offFile(id)) {
		return &offErr{"파일을 만들지 못했습니다"}
	}
	return nil
}

type offErr struct{ s string }

func (e *offErr) Error() string { return e.s }

func registerOfflineHandlers(mux *http.ServeMux) {
	libMu.Lock()
	if d, _ := lib.Settings["offlineDir"].(string); d != "" {
		offDirCustom.Store(d)
	}
	libMu.Unlock()
	go offWorker()
	mux.HandleFunc("/api/offline/dir", handleOfflineDir)
	// [멈춤] / [이어 받기]
	mux.HandleFunc("/api/offline/pause", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			ID    string
			Pause bool
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !validID(b.ID) {
			http.Error(w, "bad", 400)
			return
		}
		offMu.Lock()
		offLoad()
		it := offItems[b.ID]
		if it == nil {
			offMu.Unlock()
			http.NotFound(w, r)
			return
		}
		if b.Pause {
			switch {
			case it.ID == offCurID && offCancel != nil:
				offPauseID = it.ID
				offCancel()
			case it.Status == "queued":
				it.Status = "paused"
			}
		} else if it.Status == "paused" || it.Status == "error" {
			it.Status, it.Err = "queued", ""
		}
		offSaveLocked()
		offMu.Unlock()
		select {
		case offWake <- struct{}{}:
		default:
		}
		w.WriteHeader(204)
	})
	// 안드로이드 앱이 알려 주는 지금 연결 (wifi | cell | none)
	mux.HandleFunc("/api/offline/net", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Type string }
		json.NewDecoder(r.Body).Decode(&b)
		offNetType.Store(b.Type)
		if offWaitReason() == "" {
			select {
			case offWake <- struct{}{}:
			default:
			}
		} else {
			offMu.Lock()
			if offCurID != "" && offCancel != nil { // 받는 중에 모바일 데이터로 바뀌면 멈추고 다시 대기열로
				offPaused = true
				offCancel()
			}
			offMu.Unlock()
		}
		writeJSON(w, map[string]any{"wait": offWaitReason()})
	})
	mux.HandleFunc("/api/offline", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var b struct {
				ID, Title, Channel, Duration, Thumb string
				Quality                             int
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || !validID(b.ID) {
				http.Error(w, "bad", 400)
				return
			}
			offMu.Lock()
			offLoad()
			if it := offItems[b.ID]; it == nil || it.Status == "error" {
				offItems[b.ID] = &OffItem{ID: b.ID, Title: b.Title, Channel: b.Channel, Duration: b.Duration, Status: "queued", At: time.Now().UnixNano(), Q: offQ(b.Quality)}
				offSaveLocked()
			}
			offMu.Unlock()
			go saveOffThumb(b.ID, b.Thumb)
			select {
			case offWake <- struct{}{}:
			default:
			}
			w.WriteHeader(204)
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			offMu.Lock()
			if id == offCurID && offCancel != nil {
				offCancel()
			}
			delete(offItems, id)
			offSaveLocked()
			offMu.Unlock()
			go func() {
				time.Sleep(1500 * time.Millisecond)
				matches, _ := filepath.Glob(filepath.Join(offlineDir(), id+".*"))
				for _, m := range matches {
					os.RemoveAll(m) // 안드로이드 보관본은 폴더(<id>.hls)
				}
			}()
			w.WriteHeader(204)
		default:
			offMu.Lock()
			offLoad()
			var list []*OffItem
			for _, it := range offItems {
				c := *it
				list = append(list, &c)
			}
			offMu.Unlock()
			if list == nil {
				list = []*OffItem{}
			}
			var total int64
			for _, it := range list {
				total += it.Size
			}
			writeJSON(w, map[string]any{"items": list, "total": total, "wait": offWaitReason()})
		}
	})
	mux.HandleFunc("/offline/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/offline/")
		name := rel
		if i := strings.Index(rel, ".hls/"); i == 11 { // 안드로이드 보관본: <id>.hls/master.m3u8, v/00001.seg …
			if !validID(rel[:11]) || !reOffHlsPath.MatchString(rel[16:]) {
				http.NotFound(w, r)
				return
			}
			switch {
			case strings.HasSuffix(rel, ".m3u8"):
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			case strings.HasSuffix(rel, ".mp4"):
				w.Header().Set("Content-Type", "video/mp4")
			default:
				w.Header().Set("Content-Type", "application/octet-stream")
			}
		} else {
			name = filepath.Base(r.URL.Path)
			id := strings.TrimSuffix(strings.TrimSuffix(name, ".mp4"), ".jpg")
			if !validID(id) {
				http.NotFound(w, r)
				return
			}
		}
		f, err := os.Open(filepath.Join(offlineDir(), filepath.FromSlash(name)))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		http.ServeContent(w, r, name, st.ModTime(), f)
	})
}

func saveOffThumb(id, u string) {
	if u == "" {
		u = "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"
	}
	resp, err := httpc.Get(u)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	os.MkdirAll(offlineDir(), 0755)
	f, err := os.Create(filepath.Join(offlineDir(), id+".jpg"))
	if err != nil {
		return
	}
	io.Copy(f, resp.Body)
	f.Close()
}

// ---------------- 보관 위치 바꾸기 ----------------

func handleOfflineDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		offMu.Lock()
		offLoad()
		n := len(offItems)
		offMu.Unlock()
		d := offlineDir()
		os.MkdirAll(d, 0755)
		writeJSON(w, map[string]any{"dir": d, "default": defaultOffDir(), "custom": d != defaultOffDir(), "free": diskFree(d), "count": n})
		return
	}
	var b struct {
		Action, Dir string
		Move        bool
	}
	json.NewDecoder(r.Body).Decode(&b)
	switch b.Action {
	case "pick":
		p, ok := pickFolder("오프라인 보관 영상을 둘 폴더를 고르세요", offlineDir())
		if !ok {
			writeJSON(w, map[string]any{"cancel": true})
			return
		}
		writeJSON(w, map[string]any{"dir": p, "free": diskFree(p)})
	case "set":
		moved, err := setOfflineDir(strings.TrimSpace(b.Dir), b.Move)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]any{"dir": offlineDir(), "moved": moved})
	default:
		http.Error(w, "bad", 400)
	}
}

func setOfflineDir(dir string, move bool) (int, error) {
	if dir == "" {
		dir = defaultOffDir()
	}
	if !filepath.IsAbs(dir) {
		return 0, &offErr{"폴더 경로가 올바르지 않습니다"}
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return 0, &offErr{"폴더를 만들 수 없습니다: " + err.Error()}
	}
	probe := filepath.Join(dir, ".tubedeck_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0644); err != nil {
		return 0, &offErr{"이 폴더에는 저장할 수 없습니다 (쓰기 권한 없음)"}
	}
	os.Remove(probe)

	offMu.Lock()
	defer offMu.Unlock()
	offLoad()
	if offCurID != "" {
		return 0, &offErr{"지금 받는 중인 영상이 있습니다. 받기가 끝난 뒤 바꿔 주세요"}
	}
	old := offlineDir()
	if strings.EqualFold(filepath.Clean(old), dir) {
		return 0, nil
	}
	moved := 0
	if move {
		// 옮겨 갈 폴더에 이미 보관본이 있으면 합침
		have := offReadIndex(dir)
		for id, it := range offItems {
			files, _ := filepath.Glob(filepath.Join(old, id+".*"))
			ok := true
			for _, f := range files {
				if err := moveFile(f, filepath.Join(dir, filepath.Base(f))); err != nil {
					logf("보관본 옮기기 실패 %s: %v", f, err)
					ok = false
				}
			}
			if ok {
				moved++
			}
			have[id] = it
		}
		offItems = have
		offDirCustom.Store(dir)
		offSaveLocked()
		os.Remove(filepath.Join(old, "index.json"))
		os.Remove(old) // 비었으면 지워짐
	} else {
		// 옮기지 않으면 새 폴더에 있는 보관본으로 바꿔 보여 줌 (예전 폴더로 돌아오면 다시 보임)
		offDirCustom.Store(dir)
		offItems = offReadIndex(dir)
	}
	libMu.Lock()
	if dir == defaultOffDir() {
		delete(lib.Settings, "offlineDir")
		offDirCustom.Store("")
	} else {
		lib.Settings["offlineDir"] = dir
	}
	libMu.Unlock()
	saveLibraryLater()
	logf("오프라인 보관 위치: %s → %s (옮김 %v, %d개)", old, dir, move, moved)
	select {
	case offWake <- struct{}{}:
	default:
	}
	return moved, nil
}

func offReadIndex(dir string) map[string]*OffItem {
	m := map[string]*OffItem{}
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return m
	}
	var list []*OffItem
	json.Unmarshal(b, &list)
	for _, it := range list {
		if it == nil || !validID(it.ID) {
			continue
		}
		if it.Status == "downloading" {
			it.Status = "queued"
		}
		if it.Status == "done" && !fileExists(filepath.Join(dir, it.ID+".mp4")) {
			continue
		}
		m[it.ID] = it
	}
	return m
}

// 같은 드라이브면 이름만 바꾸고, 다른 드라이브면 복사한 뒤 원본을 지움
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.Create(dst + ".moving")
	if err != nil {
		in.Close()
		return err
	}
	_, err = io.Copy(out, in)
	in.Close()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst + ".moving")
		return err
	}
	os.Remove(dst)
	if err := os.Rename(dst+".moving", dst); err != nil {
		return err
	}
	return os.Remove(src)
}
