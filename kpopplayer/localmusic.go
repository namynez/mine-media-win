package main

// 내 음악: PC에 저장된 음원 파일 재생·목록 관리, 탐색기 오른쪽 클릭(바로 재생·내 음악에 추가)

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 브라우저가 그대로 재생하는 형식 / 변환이 필요한 형식
var lmDirect = map[string]bool{".mp3": true, ".m4a": true, ".m4b": true, ".aac": true, ".flac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true, ".weba": true, ".mp4": false}
var lmConvert = map[string]bool{".wma": true, ".ape": true, ".aiff": true, ".aif": true, ".aifc": true, ".dsf": true, ".dff": true, ".ac3": true, ".dts": true, ".mka": true, ".wv": true, ".tta": true, ".alac": true, ".mpc": true, ".amr": true, ".3ga": true, ".mp2": true, ".caf": true}

func isMusicFile(p string) bool {
	e := strings.ToLower(filepath.Ext(p))
	if onAndroid { // 폰에는 변환 도구가 없어 바로 재생되는 형식만
		return lmDirect[e]
	}
	return lmDirect[e] || lmConvert[e]
}

type LMItem struct {
	Path   string  `json:"path"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Album  string  `json:"album,omitempty"`
	Track  int     `json:"track,omitempty"`
	Dur    float64 `json:"dur,omitempty"`
	Size   int64   `json:"size"`
	Mtime  int64   `json:"mtime"`
	Art    bool    `json:"art,omitempty"`
	Tx     bool    `json:"tx,omitempty"` // 변환해서 재생
	Added  int64   `json:"added"`
	Folder string  `json:"folder,omitempty"`
}

var lm = struct {
	sync.Mutex
	Folders []string           `json:"folders"`
	Items   map[string]*LMItem `json:"items"` // 키: 소문자 경로
	Hidden  map[string]bool    // [내 음악에서 빼기]한 파일 (폴더를 다시 읽어도 안 보임, [다시 읽기]를 누르면 다시 보임)
	loaded  bool
	dirty   bool
}{Items: map[string]*LMItem{}, Hidden: map[string]bool{}}

func lmPath() string { return filepath.Join(appDir, "localmusic.json") }

func lmLoad() {
	lm.Lock()
	defer lm.Unlock()
	if lm.loaded {
		return
	}
	lm.loaded = true
	var d struct {
		Folders []string  `json:"folders"`
		Items   []*LMItem `json:"items"`
		Hidden  []string  `json:"hidden"`
	}
	if b, err := os.ReadFile(lmPath()); err == nil && json.Unmarshal(b, &d) == nil {
		lm.Folders = d.Folders
		for _, h := range d.Hidden {
			lm.Hidden[strings.ToLower(h)] = true
		}
		for _, it := range d.Items {
			if onAndroid { // 폰: 코덱을 다시 확인 (예전 판의 잘못된 표시를 바로잡음) — '변환'은 폰 디코더로 풀기
				it.Tx = phoneNeedsDecode(it.Path)
			}
			lm.Items[strings.ToLower(it.Path)] = it
		}
	}
	go func() {
		for {
			time.Sleep(3 * time.Second)
			lmSaveIfDirty()
		}
	}()
}

func lmSaveIfDirty() {
	lm.Lock()
	if !lm.dirty {
		lm.Unlock()
		return
	}
	lm.dirty = false
	d := struct {
		Folders []string  `json:"folders"`
		Items   []*LMItem `json:"items"`
		Hidden  []string  `json:"hidden,omitempty"`
	}{Folders: lm.Folders}
	for _, it := range lm.Items {
		d.Items = append(d.Items, it)
	}
	for h := range lm.Hidden {
		d.Hidden = append(d.Hidden, h)
	}
	sort.Strings(d.Hidden)
	lm.Unlock()
	b, _ := json.Marshal(d)
	tmp := lmPath() + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, lmPath())
	}
}

// 파일 하나의 정보 (태그가 없으면 파일 이름에서 "가수 - 제목")
func lmItemFor(p string, st os.FileInfo) *LMItem {
	t := readAudioTags(p)
	it := &LMItem{Path: p, Title: t.Title, Artist: t.Artist, Album: t.Album, Track: t.Track, Dur: t.Dur, Size: st.Size(), Mtime: st.ModTime().UnixMilli(), Art: t.Art, Added: time.Now().UnixMilli()}
	it.Tx = t.NeedTx || lmConvert[strings.ToLower(filepath.Ext(p))]
	if onAndroid { // 폰: ALAC 등은 폰 디코더로 풀어서 (화면에 '변환하는 중… (처음 한 번만)')
		it.Tx = t.NeedTx
	}
	if it.Title == "" {
		name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		// "01. 가수 - 제목", "가수 - 제목"
		name = strings.TrimLeft(name, "0123456789 .-_")
		if a, b, ok := strings.Cut(name, " - "); ok && it.Artist == "" {
			it.Artist, it.Title = strings.TrimSpace(a), strings.TrimSpace(b)
		} else {
			it.Title = name
			if it.Title == "" {
				it.Title = filepath.Base(p)
			}
		}
	}
	return it
}

// 파일·폴더 경로들 → 음원 파일 목록 (폴더는 하위까지, 이름순)
func lmExpand(paths []string) (files []string, dirs []string) {
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			dirs = append(dirs, p)
			var fs []string
			filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() && q != p && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "$")) {
					return filepath.SkipDir
				}
				if !d.IsDir() && isMusicFile(q) && len(fs) < 20000 {
					fs = append(fs, q)
				}
				return nil
			})
			sort.Slice(fs, func(a, b int) bool { return naturalLess(fs[a], fs[b]) })
			files = append(files, fs...)
		} else if isMusicFile(p) {
			files = append(files, p)
		}
	}
	return
}

// 정보 읽기 (이미 목록에 있고 바뀌지 않았으면 그대로)
func lmResolve(files []string, save bool) []*LMItem {
	out := make([]*LMItem, len(files))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		lm.Lock()
		old := lm.Items[strings.ToLower(f)]
		lm.Unlock()
		if old != nil && old.Size == st.Size() && old.Mtime == st.ModTime().UnixMilli() {
			out[i] = old
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, f string, st os.FileInfo, old *LMItem) {
			defer func() { <-sem; wg.Done() }()
			it := lmItemFor(f, st)
			if old != nil {
				it.Added = old.Added
			}
			out[i] = it
		}(i, f, st, old)
	}
	wg.Wait()
	var res []*LMItem
	lm.Lock()
	for _, it := range out {
		if it == nil {
			continue
		}
		res = append(res, it)
		if save || lm.Items[strings.ToLower(it.Path)] != nil {
			lm.Items[strings.ToLower(it.Path)] = it
			lm.dirty = true
		}
	}
	lm.Unlock()
	return res
}

func lmAddFolder(d string) {
	lm.Lock()
	for _, x := range lm.Folders {
		if strings.EqualFold(x, d) {
			lm.Unlock()
			return
		}
	}
	lm.Folders = append(lm.Folders, d)
	lm.dirty = true
	lm.Unlock()
}

// 뺀 파일 걸러내기
func lmVisible(files []string) []string {
	lm.Lock()
	defer lm.Unlock()
	if len(lm.Hidden) == 0 {
		return files
	}
	out := files[:0:0]
	for _, f := range files {
		if !lm.Hidden[strings.ToLower(f)] {
			out = append(out, f)
		}
	}
	return out
}

func lmInFolder(p, d string) bool {
	return strings.HasPrefix(strings.ToLower(p), strings.ToLower(strings.TrimRight(d, `\/`))+string(filepath.Separator))
}

// 보관 폴더 다시 읽기: 새 파일 추가, 없어진 파일 빼기
// showHidden: [다시 읽기]를 직접 누르면 뺐던 파일도 (아직 있으면) 다시 보이게
func lmRescan(showHidden ...bool) {
	lm.Lock()
	if len(showHidden) > 0 && showHidden[0] && len(lm.Hidden) > 0 {
		lm.Hidden = map[string]bool{}
		lm.dirty = true
	}
	folders := append([]string(nil), lm.Folders...)
	lm.Unlock()
	files, _ := lmExpand(folders)
	files = lmVisible(files)
	lmResolve(files, true)
	have := map[string]bool{}
	for _, f := range files {
		have[strings.ToLower(f)] = true
	}
	lm.Lock()
	for k, it := range lm.Items {
		if !have[k] {
			if _, err := os.Stat(it.Path); err != nil {
				delete(lm.Items, k)
				lm.dirty = true
			}
		}
	}
	lm.Unlock()
}

func lmList() map[string]any {
	lm.Lock()
	defer lm.Unlock()
	items := make([]*LMItem, 0, len(lm.Items))
	for _, it := range lm.Items {
		cp := *it
		for _, d := range lm.Folders {
			if lmInFolder(it.Path, d) {
				cp.Folder = d
				break
			}
		}
		items = append(items, &cp)
	}
	sort.Slice(items, func(a, b int) bool {
		if items[a].Folder != items[b].Folder {
			return naturalLess(items[a].Folder, items[b].Folder)
		}
		return naturalLess(items[a].Path, items[b].Path)
	})
	return map[string]any{"folders": lm.Folders, "items": items}
}

// ---------- 탐색기에서 온 명령: 잠깐 모았다가 한 번에 ----------

var lmCmd = struct {
	sync.Mutex
	play, add []string
	t         *time.Timer
	pending   map[string]any
	sse       map[chan []byte]bool
}{sse: map[chan []byte]bool{}}

func lmQueue(paths []string, play bool) {
	lmLoad()
	lmCmd.Lock()
	defer lmCmd.Unlock()
	if play {
		lmCmd.play = append(lmCmd.play, paths...)
	} else {
		lmCmd.add = append(lmCmd.add, paths...)
	}
	if lmCmd.t != nil {
		lmCmd.t.Stop()
	}
	lmCmd.t = time.AfterFunc(700*time.Millisecond, func() {
		lmCmd.Lock()
		ps, as := lmCmd.play, lmCmd.add
		lmCmd.play, lmCmd.add = nil, nil
		lmCmd.Unlock()
		if len(as) > 0 {
			files, dirs := lmExpand(as)
			for _, d := range dirs {
				lmAddFolder(d)
			}
			lm.Lock()
			for _, f := range files {
				delete(lm.Hidden, strings.ToLower(f))
			}
			lm.Unlock()
			items := lmResolve(files, true)
			lmSaveIfDirty()
			lmDeliver(map[string]any{"type": "lm", "play": false, "items": items, "folders": len(dirs)})
		}
		if len(ps) > 0 {
			files, _ := lmExpand(ps)
			items := lmResolve(files, false)
			if len(items) > 0 {
				lmDeliver(map[string]any{"type": "lm", "play": true, "items": items})
			}
		}
	})
}

// 화면이 열려 있으면 바로 보내고, 없으면 맡아 두었다가 창이 열리면 가져가게
func lmDeliver(v map[string]any) {
	b, _ := json.Marshal(v)
	lmCmd.Lock()
	n := 0
	for ch := range lmCmd.sse {
		select {
		case ch <- b:
			n++
		default:
		}
	}
	if n == 0 {
		if lmCmd.pending != nil && v["play"] == false && lmCmd.pending["play"] == true {
			// 재생 명령이 먼저 와 있으면 그대로 둠
		} else {
			lmCmd.pending = v
		}
	}
	lmCmd.Unlock()
	if n == 0 && time.Since(time.Unix(lastPing.Load(), 0)) > 20*time.Second {
		openUI(appURL)
	}
}

// ---------- 변환 (WMA·APE·ALAC 등) ----------

func lmFFmpeg() string {
	parent := filepath.Dir(appDir)
	for _, p := range []string{
		filepath.Join(appDir, "tools", exeName("ffmpeg")),
		filepath.Join(parent, "TubeDeck", "tools", exeName("ffmpeg")),
		filepath.Join(parent, "MineImageViewer", "tools", exeName("ffmpeg")),
	} {
		if fileExists(p) {
			return p
		}
	}
	if runtime.GOOS != "windows" {
		if lp, err := exec.LookPath("ffmpeg"); err == nil {
			return lp
		}
	}
	return ""
}

var lmTxMu sync.Mutex

func lmEnsureFFmpeg() (string, error) {
	if p := lmFFmpeg(); p != "" {
		return p, nil
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("변환 도구 없음")
	}
	lmTxMu.Lock()
	defer lmTxMu.Unlock()
	if p := lmFFmpeg(); p != "" {
		return p, nil
	}
	os.MkdirAll(filepath.Join(appDir, "tools"), 0755)
	zp := filepath.Join(appDir, "tools", "ffmpeg.zip")
	if err := download("https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip", zp, "변환 도구(ffmpeg)"); err != nil {
		return "", err
	}
	defer os.Remove(zp)
	if err := extractFromZip(zp, exeName("ffmpeg"), filepath.Join(appDir, "tools", exeName("ffmpeg"))); err != nil {
		return "", err
	}
	return lmFFmpeg(), nil
}

var txLocks sync.Map

// 한 번 변환해 캐시에 두고(다음부터 바로) 앞뒤로 넘길 수 있게 파일로 제공
func lmTranscoded(p string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	h := sha1.Sum([]byte(strings.ToLower(p) + "|" + strconv.FormatInt(st.Size(), 10) + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 10)))
	dir := filepath.Join(appDir, "lmcache")
	os.MkdirAll(dir, 0755)
	out := filepath.Join(dir, hex.EncodeToString(h[:10])+".m4a")
	if fileExists(out) {
		return out, nil
	}
	l, _ := txLocks.LoadOrStore(out, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if fileExists(out) {
		return out, nil
	}
	ff, err := lmEnsureFFmpeg()
	if err != nil {
		return "", fmt.Errorf("이 형식은 변환 도구(ffmpeg)가 필요합니다: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tmp := out + ".tmp.m4a"
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", p, "-vn", "-map", "0:a:0", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart", tmp)
	hideWindow(cmd)
	if b, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("변환하지 못했습니다: %v %s", err, strings.TrimSpace(string(b)))
	}
	return out, os.Rename(tmp, out)
}

// ---------- HTTP ----------

func registerLocalMusic(mux *http.ServeMux) {
	lmLoad()
	mux.HandleFunc("/api/lm", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, lmList())
	})
	mux.HandleFunc("/api/lm/rescan", func(w http.ResponseWriter, r *http.Request) {
		lmRescan(r.URL.Query().Get("show") == "1")
		lmSaveIfDirty()
		writeJSON(w, lmList())
	})
	// 추가: {paths, pick:"files"|"folder"}
	mux.HandleFunc("/api/lm/add", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths []string
			Pick  string
		}
		json.NewDecoder(r.Body).Decode(&b)
		switch b.Pick {
		case "files":
			b.Paths = pickMusicFiles()
		case "folder":
			if p, ok := pickMusicFolder(); ok {
				b.Paths = []string{p}
			}
		}
		if len(b.Paths) == 0 {
			writeJSON(w, map[string]any{"cancel": true})
			return
		}
		files, dirs := lmExpand(b.Paths)
		for _, d := range dirs {
			lmAddFolder(d)
		}
		lm.Lock() // 직접 고른 파일·폴더는 예전에 뺐어도 다시 보이게
		for _, f := range files {
			delete(lm.Hidden, strings.ToLower(f))
		}
		lm.Unlock()
		items := lmResolve(files, true)
		lmSaveIfDirty()
		out := lmList()
		out["added"] = len(items)
		out["addedItems"] = items
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/lm/remove", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths  []string
			Folder string
		}
		json.NewDecoder(r.Body).Decode(&b)
		lm.Lock()
		for _, p := range b.Paths {
			delete(lm.Items, strings.ToLower(p))
			lm.Hidden[strings.ToLower(p)] = true // 폴더를 다시 읽어도 다시 나오지 않게
		}
		if b.Folder != "" {
			for i, d := range lm.Folders {
				if strings.EqualFold(d, b.Folder) {
					lm.Folders = append(lm.Folders[:i], lm.Folders[i+1:]...)
					break
				}
			}
			for k, it := range lm.Items {
				if lmInFolder(it.Path, b.Folder) {
					delete(lm.Items, k)
				}
			}
			for h := range lm.Hidden {
				if lmInFolder(h, b.Folder) {
					delete(lm.Hidden, h)
				}
			}
		}
		lm.dirty = true
		lm.Unlock()
		lmSaveIfDirty()
		writeJSON(w, lmList())
	})
	mux.HandleFunc("/api/lm/reveal", func(w http.ResponseWriter, r *http.Request) {
		revealFile(r.URL.Query().Get("path"))
		w.WriteHeader(204)
	})
	// 탐색기 오른쪽 클릭으로 들어온 명령 (다른 프로세스가 보냄)
	mux.HandleFunc("/api/lm/cmd", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths []string
			Play  bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		if len(b.Paths) > 0 {
			lmQueue(b.Paths, b.Play)
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/lm/pending", func(w http.ResponseWriter, r *http.Request) {
		// 막 시작한 경우: 명령을 모으는 중이면 조금 기다림
		for i := 0; i < 20; i++ {
			lmCmd.Lock()
			waiting := lmCmd.t != nil && (len(lmCmd.play) > 0 || len(lmCmd.add) > 0)
			p := lmCmd.pending
			if p != nil {
				lmCmd.pending = nil
			}
			lmCmd.Unlock()
			if p != nil {
				writeJSON(w, p)
				return
			}
			if !waiting {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		writeJSON(w, map[string]any{})
	})
	mux.HandleFunc("/api/lm/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			return
		}
		ch := make(chan []byte, 8)
		lmCmd.Lock()
		lmCmd.sse[ch] = true
		lmCmd.Unlock()
		defer func() { lmCmd.Lock(); delete(lmCmd.sse, ch); lmCmd.Unlock() }()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, ": hi\n\n")
		fl.Flush()
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-tk.C:
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
			}
		}
	})
	// 음원 파일 (필요하면 변환본)
	mux.HandleFunc("/lm/f", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || !isMusicFile(p) {
			if onAndroid {
				logf("내 음악 파일 열기 실패 %s: %v (음악 파일: %v)", p, err, isMusicFile(p))
			}
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("tx") == "1" && !onAndroid {
			out, err := lmTranscoded(p)
			if err != nil {
				http.Error(w, err.Error(), 415)
				return
			}
			p = out
		} else if onAndroid && (r.URL.Query().Get("tx") == "1" || phoneNeedsDecode(p)) { // 폰: 화면이 못 여는 코덱 → 폰 디코더로 푼 WAV
			out, err := phoneDecoded(p)
			if err != nil {
				logf("내 음악 변환 실패 %s: %v", filepath.Base(p), err)
				http.Error(w, err.Error(), 415)
				return
			}
			p = out
			st, _ = os.Stat(p)
		}
		f, err := os.Open(p)
		if err != nil {
			logf("내 음악 파일 열기 실패 %s: %v", p, err)
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		if onAndroid {
			w.Header().Set("Cache-Control", "no-store") // 예전에 못 열던 응답을 화면이 다시 쓰지 않게
		}
		if rg := r.Header.Get("Range"); onAndroid && (rg == "" || strings.HasPrefix(rg, "bytes=0-")) {
			logf("내 음악 재생 %s (%d바이트)", filepath.Base(p), st.Size())
		}
		ct := map[string]string{".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".m4b": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
			".opus": "audio/ogg", ".wav": "audio/wav", ".weba": "audio/webm"}[strings.ToLower(filepath.Ext(p))]
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		fi, _ := f.Stat()
		http.ServeContent(w, r, "", fi.ModTime(), f)
	})
	mux.HandleFunc("/lm/art", func(w http.ResponseWriter, r *http.Request) {
		ap := r.URL.Query().Get("path")
		if !isMusicFile(ap) {
			http.NotFound(w, r)
			return
		}
		b, mime := readCoverArt(ap)
		if b == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(b)
	})
}

var _ = utf8.ValidString

func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if ca >= '0' && ca <= '9' && cb >= '0' && cb <= '9' {
			i, j := 0, 0
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			na, _ := strconv.ParseInt(a[:i], 10, 64)
			nb, _ := strconv.ParseInt(b[:j], 10, 64)
			if na != nb {
				return na < nb
			}
			a, b = a[i:], b[j:]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return ra < rb
		}
		a, b = a[sa:], b[sb:]
	}
	return len(a) < len(b)
}
