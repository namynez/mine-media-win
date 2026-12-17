package main

// ---------------- 내 동영상 (PC에 있는 동영상 보기·관리) ----------------
// - 등록한 보관 폴더를 훑어 목록을 만들고, 썸네일·재생 시간·진행 위치를 관리한다.
// - 브라우저가 바로 재생할 수 있는 형식(MP4·WebM·MKV의 H.264/HEVC/VP9/AV1 + AAC/MP3/Opus 등)은 파일을 그대로 보내고,
//   예전 형식(AVI·WMV·FLV·MPG·TS, AC3/DTS 소리 등)은 ffmpeg로 보면서 바로 변환(HLS)한다.
// - 창에 끌어다 놓은 파일은 브라우저가 위치를 알려 주지 않으므로 이름·크기·날짜로 PC에서 찾아 연결한다.

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

var videoExts = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".wmv": true, ".mov": true, ".flv": true, ".webm": true,
	".mpg": true, ".mpeg": true, ".ts": true, ".m2ts": true, ".mts": true, ".3gp": true, ".vob": true, ".asf": true, ".divx": true,
	".ogv": true, ".rm": true, ".rmvb": true, ".f4v": true}

func isVideoFile(p string) bool { return videoExts[strings.ToLower(filepath.Ext(p))] }

type LVTrack struct {
	Idx   int    `json:"i"`
	Codec string `json:"codec"`
	Lang  string `json:"lang,omitempty"`
	Title string `json:"title,omitempty"`
}

type LVItem struct {
	ID       string    `json:"id"` // lv:xxxxxxxxxxxx
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Mtime    int64     `json:"mtime"` // ms
	Lib      bool      `json:"lib"`   // 내 동영상 목록에 있음 (아니면 '최근 연 파일')
	Hidden   bool      `json:"hidden,omitempty"`
	Added    int64     `json:"added"`
	Probed   bool      `json:"probed,omitempty"`
	Dur      float64   `json:"dur,omitempty"`
	W        int       `json:"w,omitempty"`
	H        int       `json:"h,omitempty"`
	VC       string    `json:"vc,omitempty"`
	Audio    []LVTrack `json:"audio,omitempty"`
	Subs     []LVTrack `json:"subs,omitempty"`
	Interl   bool      `json:"interl,omitempty"`
	Pos      float64   `json:"pos,omitempty"`
	Watched  bool      `json:"watched,omitempty"`
	LastPlay int64     `json:"last,omitempty"`
	Missing  bool      `json:"missing,omitempty"`
}

var lv = struct {
	sync.Mutex
	Folders []string           `json:"folders"`
	Items   map[string]*LVItem `json:"items"`
	Dirs    []string           `json:"dirs"` // 최근 찾은 파일이 있던 폴더 (위치 찾기에 먼저 씀)
	dirty   bool
}{Items: map[string]*LVItem{}}

func lvPath() string     { return filepath.Join(appDir, "localvids.json") }
func lvCacheDir() string { return filepath.Join(appDir, "lvcache") }

func lvID(path string) string {
	h := sha1.Sum([]byte(strings.ToLower(filepath.Clean(path))))
	return "lv:" + hex.EncodeToString(h[:6])
}

func loadLocalVids() {
	b, err := os.ReadFile(lvPath())
	if err == nil {
		lv.Lock()
		json.Unmarshal(b, &lv)
		if lv.Items == nil {
			lv.Items = map[string]*LVItem{}
		}
		lv.Unlock()
	}
	os.RemoveAll(filepath.Join(lvCacheDir(), "hls"))
	go func() {
		for {
			time.Sleep(3 * time.Second)
			lv.Lock()
			d := lv.dirty
			lv.dirty = false
			var b []byte
			if d {
				b, _ = json.Marshal(&lv)
			}
			lv.Unlock()
			if d {
				tmp := lvPath() + ".tmp"
				if os.WriteFile(tmp, b, 0644) == nil {
					os.Rename(tmp, lvPath())
				}
			}
		}
	}()
	go lvProbeLoop()
	go lvSessionReaper()
	go func() { time.Sleep(5 * time.Second); lvRescanAll() }()
}

func lvMark() { lv.dirty = true } // lv 잠금 안에서

// ---- ffmpeg / ffprobe ----

var lvTools = struct {
	sync.Mutex
	busy   bool
	status string
	err    string
	enc    string // 변환에 쓸 H.264 인코더
}{}

func ffmpegPath() string  { return filepath.Join(appDir, "tools", exeName("ffmpeg")) }
func ffprobePath() string { return filepath.Join(appDir, "tools", exeName("ffprobe")) }

func ffBin(name string) string {
	p := filepath.Join(appDir, "tools", exeName(name))
	if fileExists(p) {
		return p
	}
	if runtime.GOOS != "windows" { // 개발 환경
		if lp, err := exec.LookPath(name); err == nil {
			return lp
		}
	}
	return ""
}

func ffReady() bool { return ffBin("ffmpeg") != "" && ffBin("ffprobe") != "" }

// 처음 필요할 때 ffmpeg를 받는다 (GitHub의 공식 빌드 배포처)
func ensureFFmpeg() {
	if ffReady() {
		return
	}
	lvTools.Lock()
	if lvTools.busy {
		lvTools.Unlock()
		return
	}
	lvTools.busy, lvTools.err = true, ""
	lvTools.status = "동영상 도구(ffmpeg) 준비 중…"
	lvTools.Unlock()
	defer func() { lvTools.Lock(); lvTools.busy = false; lvTools.Unlock() }()
	os.MkdirAll(filepath.Join(appDir, "tools"), 0755)
	zp := filepath.Join(appDir, "tools", "ffmpeg.zip")
	url := "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip"
	stop := make(chan struct{})
	go func() { // 받는 동안 진행 상황을 내 동영상 화면에 보여 줌
		for {
			select {
			case <-stop:
				return
			case <-time.After(400 * time.Millisecond):
				tools.mu.RLock()
				s := tools.Status
				tools.mu.RUnlock()
				if strings.Contains(s, "ffmpeg") {
					lvTools.Lock()
					lvTools.status = s
					lvTools.Unlock()
				}
			}
		}
	}()
	err := download(url, zp, "동영상 도구(ffmpeg)")
	close(stop)
	if err == nil {
		lvTools.Lock()
		lvTools.status = "동영상 도구 푸는 중…"
		lvTools.Unlock()
		if err = extractFromZip(zp, exeName("ffmpeg"), ffmpegPath()); err == nil {
			err = extractFromZip(zp, exeName("ffprobe"), ffprobePath())
		}
		os.Remove(zp)
	}
	setStatus("")
	lvTools.Lock()
	if err != nil {
		lvTools.err = "동영상 도구(ffmpeg)를 받지 못했습니다: " + err.Error()
		lvTools.status = ""
	} else {
		lvTools.status = ""
	}
	lvTools.Unlock()
	logf("ffmpeg: %v", err)
	if err == nil {
		lvRescanAll()
	}
}

// 변환에 쓸 인코더: 그래픽카드 가속(NVIDIA·인텔·AMD)이 되면 그것, 아니면 CPU
func lvEncoder() string {
	lvTools.Lock()
	e := lvTools.enc
	lvTools.Unlock()
	if e != "" {
		return e
	}
	ff := ffBin("ffmpeg")
	e = "libx264"
	for _, c := range []string{"h264_nvenc", "h264_qsv", "h264_amf"} {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=black:s=320x240:d=0.3",
			"-c:v", c, "-f", "null", "-")
		hideWindow(cmd)
		err := cmd.Run()
		cancel()
		if err == nil {
			e = c
			break
		}
	}
	logf("변환 인코더: %s", e)
	lvTools.Lock()
	lvTools.enc = e
	lvTools.Unlock()
	return e
}

// ---- 정보 읽기 (ffprobe) ----

func lvProbe(it *LVItem) {
	fp := ffBin("ffprobe")
	if fp == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fp, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", it.Path)
	hideWindow(cmd)
	out, err := cmd.Output()
	var v struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Type   string            `json:"codec_type"`
			Codec  string            `json:"codec_name"`
			W      int               `json:"width"`
			H      int               `json:"height"`
			Field  string            `json:"field_order"`
			Tags   map[string]string `json:"tags"`
			Disp   map[string]int    `json:"disposition"`
			Dur    string            `json:"duration"`
			Frames string            `json:"nb_frames"`
		} `json:"streams"`
	}
	lv.Lock()
	defer lv.Unlock()
	it.Probed = true
	lvMark()
	if err != nil || json.Unmarshal(out, &v) != nil {
		return
	}
	it.Dur, _ = strconv.ParseFloat(v.Format.Duration, 64)
	it.Audio, it.Subs = nil, nil
	ai, si := 0, 0
	for _, s := range v.Streams {
		switch s.Type {
		case "video":
			if it.VC == "" && s.Disp["attached_pic"] == 0 {
				it.VC, it.W, it.H = s.Codec, s.W, s.H
				it.Interl = s.Field != "" && s.Field != "progressive" && s.Field != "unknown"
				if it.Dur == 0 {
					it.Dur, _ = strconv.ParseFloat(s.Dur, 64)
				}
			}
		case "audio":
			it.Audio = append(it.Audio, LVTrack{Idx: ai, Codec: s.Codec, Lang: s.Tags["language"], Title: s.Tags["title"]})
			ai++
		case "subtitle":
			it.Subs = append(it.Subs, LVTrack{Idx: si, Codec: s.Codec, Lang: s.Tags["language"], Title: s.Tags["title"]})
			si++
		}
	}
}

var lvProbeKick = make(chan struct{}, 1)

func lvKickProbe() {
	select {
	case lvProbeKick <- struct{}{}:
	default:
	}
}

func lvProbeLoop() {
	for {
		select {
		case <-lvProbeKick:
		case <-time.After(30 * time.Second):
		}
		if !ffReady() {
			continue
		}
		for {
			lv.Lock()
			var todo []*LVItem
			for _, it := range lv.Items {
				if !it.Probed && !it.Missing && !it.Hidden {
					todo = append(todo, it)
					if len(todo) >= 8 {
						break
					}
				}
			}
			lv.Unlock()
			if len(todo) == 0 {
				break
			}
			var wg sync.WaitGroup
			sem := make(chan struct{}, 3)
			for _, it := range todo {
				wg.Add(1)
				sem <- struct{}{}
				go func(it *LVItem) { defer wg.Done(); lvProbe(it); <-sem }(it)
			}
			wg.Wait()
		}
	}
}

// ---- 목록 ----

// 파일을 목록에 넣는다 (이미 있으면 그대로). lib=true면 '내 동영상'에 넣음
func lvAddPath(p string, lib bool) *LVItem {
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return nil
	}
	id := lvID(p)
	lv.Lock()
	defer lv.Unlock()
	it := lv.Items[id]
	if it == nil {
		it = &LVItem{ID: id, Path: p, Name: filepath.Base(p), Added: time.Now().UnixMilli()}
		// 다른 곳으로 옮긴 파일이면(이름·크기가 같고 원래 자리에 없음) 보던 위치·다 봄 표시를 이어받음
		for oid, o := range lv.Items {
			if o.Size == st.Size() && strings.EqualFold(o.Name, it.Name) && oid != id {
				if _, e := os.Stat(o.Path); e == nil {
					continue
				}
				it.Added, it.Pos, it.Watched, it.LastPlay, it.Lib, it.Hidden = o.Added, o.Pos, o.Watched, o.LastPlay, o.Lib, o.Hidden
				delete(lv.Items, oid)
				break
			}
		}
		lv.Items[id] = it
	}
	if it.Size != st.Size() || it.Mtime != st.ModTime().UnixMilli() {
		it.Size, it.Mtime, it.Probed = st.Size(), st.ModTime().UnixMilli(), false
	}
	it.Missing = false
	if lib {
		it.Lib, it.Hidden = true, false
	}
	lvRememberDir(filepath.Dir(p))
	lvMark()
	lvKickProbe()
	return it
}

func lvRememberDir(d string) { // lv 잠금 안에서
	for i, x := range lv.Dirs {
		if strings.EqualFold(x, d) {
			lv.Dirs = append(lv.Dirs[:i], lv.Dirs[i+1:]...)
			break
		}
	}
	lv.Dirs = append([]string{d}, lv.Dirs...)
	if len(lv.Dirs) > 30 {
		lv.Dirs = lv.Dirs[:30]
	}
}

func lvInFolder(p, folder string) bool {
	rel, err := filepath.Rel(folder, p)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

var skipDirNames = map[string]bool{"windows": true, "program files": true, "program files (x86)": true, "programdata": true, "$recycle.bin": true,
	"system volume information": true, "appdata": true, "node_modules": true, ".git": true, "recovery": true, "$winreagent": true, "msocache": true,
	"$windows.~bt": true, "$windows.~ws": true, "windowsapps": true, "perflogs": true}

// 폴더 안의 동영상 파일 (하위 폴더 포함)
func lvWalk(root string, maxDepth int, fn func(p string, d os.DirEntry) bool) {
	base := strings.Count(filepath.Clean(root), string(os.PathSeparator))
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != root && (skipDirNames[strings.ToLower(d.Name())] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if strings.Count(filepath.Clean(p), string(os.PathSeparator))-base > maxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if !fn(p, d) {
			return filepath.SkipAll
		}
		return nil
	})
}

func lvScanFolder(folder string) {
	found := map[string]bool{}
	lvWalk(folder, 12, func(p string, d os.DirEntry) bool {
		if isVideoFile(p) {
			id := lvID(p)
			found[id] = true
			lv.Lock()
			it := lv.Items[id]
			hidden := it != nil && it.Hidden
			lv.Unlock()
			if !hidden {
				lvAddPath(p, true)
			}
		}
		return true
	})
	// 폴더에서 사라진 파일 정리
	lv.Lock()
	for id, it := range lv.Items {
		if lvInFolder(it.Path, folder) && !found[id] {
			if _, err := os.Stat(it.Path); err != nil {
				delete(lv.Items, id)
				lvMark()
			}
		}
	}
	lv.Unlock()
}

var lvScanMu sync.Mutex

func lvRescanAll() {
	lvScanMu.Lock()
	defer lvScanMu.Unlock()
	lv.Lock()
	folders := append([]string{}, lv.Folders...)
	var loose []*LVItem
	for _, it := range lv.Items {
		loose = append(loose, it)
	}
	lv.Unlock()
	for _, f := range folders {
		lvScanFolder(f)
	}
	for _, it := range loose { // 따로 넣은 파일: 없어졌는지 확인
		_, err := os.Stat(it.Path)
		lv.Lock()
		if it.Missing != (err != nil) {
			it.Missing = err != nil
			lvMark()
		}
		lv.Unlock()
	}
	lvKickProbe()
}

func lvGet(id string) *LVItem {
	lv.Lock()
	defer lv.Unlock()
	if !strings.HasPrefix(id, "lv:") {
		id = "lv:" + id
	}
	if it := lv.Items[id]; it != nil {
		c := *it
		return &c
	}
	return nil
}

// ---- 끌어다 놓은 파일의 위치 찾기 ----

type lvWant struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	Rel   string `json:"rel,omitempty"`   // 폴더째 놓았을 때 그 폴더 안의 위치 (폴더/하위/파일)
	Group int    `json:"group,omitempty"` // 같은 폴더에서 온 파일 묶음 (0=낱개)
}

type lvJob struct {
	ID      string
	Want    []lvWant
	Found   []string // 찾은 경로 (못 찾으면 "")
	Phase   string   // quick | drives | done
	Lib     bool
	created time.Time
}

var lvJobs = struct {
	sync.Mutex
	m map[string]*lvJob
	n int
}{m: map[string]*lvJob{}}

func lvMatch(w lvWant, p string, d os.DirEntry) bool {
	if !strings.EqualFold(d.Name(), w.Name) {
		return false
	}
	info, err := d.Info()
	return err == nil && info.Size() == w.Size
}

func lvSearch(j *lvJob, roots []string, depth int, deadline time.Time) {
	left := func() int {
		lvJobs.Lock()
		defer lvJobs.Unlock()
		n := 0
		for _, f := range j.Found {
			if f == "" {
				n++
			}
		}
		return n
	}
	var wg sync.WaitGroup
	for _, r := range roots {
		if left() == 0 {
			return
		}
		wg.Add(1)
		go func(r string) {
			defer wg.Done()
			lvWalk(r, depth, func(p string, d os.DirEntry) bool {
				if time.Now().After(deadline) {
					return false
				}
				lvJobs.Lock()
				done := true
				for i, w := range j.Want {
					if j.Found[i] == "" {
						done = false
						if lvMatch(w, p, d) {
							j.Found[i] = p
						}
					}
				}
				lvJobs.Unlock()
				return !done
			})
		}(r)
	}
	wg.Wait()
}

func lvRunJob(j *lvJob) {
	home, _ := os.UserHomeDir()
	lv.Lock()
	roots := append(append([]string{}, lv.Dirs...), lv.Folders...)
	lv.Unlock()
	for _, d := range []string{"Downloads", "Desktop", "Videos", "Documents", "OneDrive", "Pictures", "Music"} {
		roots = append(roots, filepath.Join(home, d))
	}
	// 1) 최근 폴더·보관 폴더·사용자 폴더에서 빠르게
	lvSearch(j, roots, 6, time.Now().Add(8*time.Second))
	// 2) 못 찾은 것이 있으면 드라이브 전체
	lvJobs.Lock()
	miss := false
	for _, f := range j.Found {
		miss = miss || f == ""
	}
	if miss {
		j.Phase = "drives"
	}
	lvJobs.Unlock()
	if miss {
		var drives []string
		for _, d := range listDrives() {
			if d.Kind != "net" {
				drives = append(drives, d.Path)
			}
		}
		lvSearch(j, drives, 25, time.Now().Add(3*time.Minute))
	}
	lvJobs.Lock()
	j.Phase = "done"
	lvJobs.Unlock()
}

// 찾은 경로들을 목록에 반영하고 결과 ID 목록을 돌려줌
func lvJobResult(j *lvJob) (ids []string, missing []string, folders []string) {
	lvJobs.Lock()
	want, found, lib := j.Want, append([]string{}, j.Found...), j.Lib
	lvJobs.Unlock()
	groupDone := map[int]bool{}
	for i, w := range want {
		if found[i] == "" {
			missing = append(missing, w.Name)
			continue
		}
		if w.Group > 0 && w.Rel != "" {
			if groupDone[w.Group] {
				continue
			}
			groupDone[w.Group] = true
			// 폴더째 놓음: 그 폴더 위치 = 찾은 파일 경로에서 폴더 안 위치를 뺀 곳
			root := found[i]
			for range strings.Split(filepath.ToSlash(w.Rel), "/") {
				root = filepath.Dir(root)
			}
			root = filepath.Join(root, strings.Split(filepath.ToSlash(w.Rel), "/")[0])
			folders = append(folders, root)
			if lib {
				lvAddFolder(root)
			}
			var ps []string
			lvWalk(root, 12, func(p string, d os.DirEntry) bool {
				if isVideoFile(p) {
					ps = append(ps, p)
				}
				return true
			})
			sort.Slice(ps, func(a, b int) bool { return naturalLess(ps[a], ps[b]) })
			for _, p := range ps {
				if it := lvAddPath(p, lib); it != nil {
					ids = append(ids, it.ID)
				}
			}
			continue
		}
		if it := lvAddPath(found[i], lib); it != nil {
			ids = append(ids, it.ID)
		}
	}
	return
}

func lvAddFolder(f string) {
	f = filepath.Clean(f)
	lv.Lock()
	for _, x := range lv.Folders {
		if strings.EqualFold(x, f) {
			lv.Unlock()
			go lvScanFolder(f)
			return
		}
	}
	lv.Folders = append(lv.Folders, f)
	lvMark()
	lv.Unlock()
	lvScanFolder(f)
}

// "1화, 2화, 10화" 순서가 되도록 숫자를 숫자로 비교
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

// ---- 재생 ----

var lvDirectV = map[string]bool{"h264": true, "hevc": true, "vp8": true, "vp9": true, "av1": true}
var lvDirectA = map[string]bool{"aac": true, "mp3": true, "opus": true, "vorbis": true, "flac": true}
var lvDirectExt = map[string]bool{".mp4": true, ".m4v": true, ".mov": true, ".webm": true, ".mkv": true}

func lvDirect(it *LVItem) bool {
	if !lvDirectExt[strings.ToLower(filepath.Ext(it.Path))] {
		return false
	}
	if !it.Probed || it.VC == "" {
		return true // 아직 모름: 그대로 시도 (안 되면 화면에서 변환으로)
	}
	if !lvDirectV[it.VC] || it.Interl {
		return false
	}
	if len(it.Audio) > 0 && !lvDirectA[it.Audio[0].Codec] {
		return false
	}
	return true
}

func lvPlayInfo(ctx context.Context, id string, conv bool, aidx int) (map[string]any, error) {
	it := lvGet(id)
	if it == nil {
		return nil, errors.New("목록에 없는 파일입니다")
	}
	if _, err := os.Stat(it.Path); err != nil {
		return nil, fmt.Errorf("파일을 찾을 수 없습니다: %s", it.Path)
	}
	if !it.Probed && ffReady() {
		lv.Lock()
		p := lv.Items[it.ID]
		lv.Unlock()
		if p != nil {
			lvProbe(p)
			it = lvGet(id)
		}
	}
	title := strings.TrimSuffix(it.Name, filepath.Ext(it.Name))
	out := map[string]any{"id": it.ID, "title": title, "channel": filepath.Base(filepath.Dir(it.Path)), "duration": it.Dur, "local": true,
		"path": it.Path, "video": []any{}, "audio": []any{}, "muxed": []any{}, "pos": it.Pos}
	var auds []map[string]any
	for _, a := range it.Audio {
		n := fmt.Sprintf("트랙 %d", a.Idx+1)
		if a.Title != "" {
			n += " · " + a.Title
		}
		if a.Lang != "" && a.Lang != "und" {
			n += " (" + a.Lang + ")"
		}
		auds = append(auds, map[string]any{"i": a.Idx, "name": n + " · " + strings.ToUpper(a.Codec)})
	}
	out["localAudio"] = auds
	out["aidx"] = aidx
	out["captions"] = lvCaptions(it)
	if !conv && aidx == 0 && lvDirect(it) {
		out["offline"] = "/lv/f/" + strings.TrimPrefix(it.ID, "lv:")
		out["offlineH"] = it.H
		out["localMode"] = "direct"
		return out, nil
	}
	if !ffReady() {
		go ensureFFmpeg()
		return nil, errors.New("이 형식은 변환해서 재생해야 해서 동영상 도구(ffmpeg)를 받고 있어요. 잠시 뒤 다시 시도해 주세요")
	}
	if it.Dur <= 0 {
		return nil, errors.New("재생 시간을 알 수 없는 파일이라 변환 재생을 할 수 없습니다")
	}
	go lvEncoder() // 미리 골라 둠
	out["localHls"] = fmt.Sprintf("/lv/hls/%s/%d/index.m3u8", strings.TrimPrefix(it.ID, "lv:"), aidx)
	out["localMode"] = "conv"
	return out, nil
}

// ---- 변환 재생 (HLS) ----

const lvSeg = 6.0

type lvSess struct {
	key      string
	it       *LVItem
	aidx     int
	dir      string
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	startSeg int
	exited   bool
	last     time.Time
	mu       sync.Mutex
}

var lvSessions = struct {
	sync.Mutex
	m map[string]*lvSess
}{m: map[string]*lvSess{}}

func lvSegCount(dur float64) int {
	n := int(dur / lvSeg)
	if float64(n)*lvSeg < dur-0.05 {
		n++
	}
	if n < 1 {
		n = 1
	}
	return n
}

func lvPlaylist(dur float64, prefix string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:7\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n")
	n := lvSegCount(dur)
	for i := 0; i < n; i++ {
		d := lvSeg
		if i == n-1 {
			d = dur - float64(i)*lvSeg
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s%d.ts\n", d, prefix, i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

func (s *lvSess) start(seg int) error {
	s.stop()
	os.RemoveAll(s.dir)
	os.MkdirAll(s.dir, 0755)
	ff := ffBin("ffmpeg")
	enc := lvEncoder()
	t := float64(seg) * lvSeg
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	if t > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", t))
	}
	args = append(args, "-i", s.it.Path, "-map", "0:v:0")
	if len(s.it.Audio) > 0 {
		args = append(args, "-map", fmt.Sprintf("0:a:%d", s.aidx))
	}
	vf := "scale=-2:'trunc(min(1080,ih)/2)*2',format=yuv420p"
	if s.it.Interl || strings.Contains(strings.ToLower(filepath.Ext(s.it.Path)), "vob") {
		vf = "yadif=0:-1:1," + vf
	}
	args = append(args, "-sn", "-dn", "-vf", vf, "-c:v", enc)
	switch enc {
	case "h264_nvenc":
		args = append(args, "-preset", "p4", "-rc", "vbr", "-cq", "23", "-b:v", "0", "-forced-idr", "1")
	case "h264_qsv":
		args = append(args, "-global_quality", "23", "-look_ahead", "0")
	case "h264_amf":
		args = append(args, "-quality", "speed", "-rc", "cqp", "-qp_i", "22", "-qp_p", "24")
	default:
		args = append(args, "-preset", "veryfast", "-crf", "21", "-threads", "0")
	}
	args = append(args, "-profile:v", "high", "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%g)", lvSeg),
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "160k",
		"-max_muxing_queue_size", "2048", "-output_ts_offset", fmt.Sprintf("%.3f", t),
		"-f", "hls", "-hls_time", fmt.Sprintf("%g", lvSeg), "-hls_list_size", "0", "-hls_playlist_type", "event",
		"-start_number", strconv.Itoa(seg), "-hls_segment_filename", filepath.Join(s.dir, "seg%d.ts"),
		filepath.Join(s.dir, "ff.m3u8"))
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindow(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	s.cmd, s.cancel, s.startSeg, s.exited = cmd, cancel, seg, false
	go func() {
		err := cmd.Wait()
		s.mu.Lock()
		if s.cmd == cmd {
			s.exited = true
		}
		s.mu.Unlock()
		if err != nil && ctx.Err() == nil {
			logf("변환 %s (%s): %v %s", s.it.Name, enc, err, strings.TrimSpace(stderr.String()))
			if enc != "libx264" { // 그래픽카드 인코더가 안 되면 CPU로
				lvTools.Lock()
				lvTools.enc = "libx264"
				lvTools.Unlock()
			}
		}
	}()
	logf("변환 시작 %s 구간 %d (%s)", s.it.Name, seg, enc)
	return nil
}

func (s *lvSess) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.cmd = nil
}

// ffmpeg가 다 만든 구간 번호들
func (s *lvSess) done() (map[int]bool, int) {
	m := map[int]bool{}
	maxN := -1
	f, err := os.Open(filepath.Join(s.dir, "ff.m3u8"))
	if err != nil {
		return m, maxN
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "seg") && strings.HasSuffix(l, ".ts") {
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(l, "seg"), ".ts")); err == nil {
				m[n] = true
				if n > maxN {
					maxN = n
				}
			}
		}
	}
	return m, maxN
}

func lvServeSeg(w http.ResponseWriter, r *http.Request, it *LVItem, aidx, seg int) {
	key := fmt.Sprintf("%s/%d", it.ID, aidx)
	lvSessions.Lock()
	s := lvSessions.m[key]
	if s == nil {
		s = &lvSess{key: key, it: it, aidx: aidx, dir: filepath.Join(lvCacheDir(), "hls", strings.TrimPrefix(it.ID, "lv:")+"-"+strconv.Itoa(aidx))}
		lvSessions.m[key] = s
	}
	lvSessions.Unlock()
	deadline := time.Now().Add(60 * time.Second)
	restarts := 0
	for time.Now().Before(deadline) {
		if r.Context().Err() != nil {
			return
		}
		s.mu.Lock()
		s.last = time.Now()
		doneSet, maxN := s.done()
		if doneSet[seg] {
			s.mu.Unlock()
			w.Header().Set("Content-Type", "video/mp2t")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(s.dir, fmt.Sprintf("seg%d.ts", seg)))
			return
		}
		running := s.cmd != nil && !s.exited
		ahead := maxN
		if ahead < s.startSeg {
			ahead = s.startSeg - 1
		}
		// 지금 만드는 곳에서 가까우면 기다리고, 멀리 건너뛰었거나 멈췄으면 그 자리부터 새로 변환
		if !running || seg < s.startSeg || seg > ahead+4 {
			if restarts >= 2 {
				s.mu.Unlock()
				http.Error(w, "변환에 실패했습니다", 500)
				return
			}
			restarts++
			if err := s.start(seg); err != nil {
				s.mu.Unlock()
				http.Error(w, err.Error(), 500)
				return
			}
		}
		s.mu.Unlock()
		time.Sleep(150 * time.Millisecond)
	}
	http.Error(w, "변환이 너무 오래 걸립니다", 504)
}

func lvSessionReaper() {
	for {
		time.Sleep(30 * time.Second)
		lvSessions.Lock()
		for k, s := range lvSessions.m {
			s.mu.Lock()
			idle := time.Since(s.last) > 90*time.Second
			if idle {
				s.stop()
				os.RemoveAll(s.dir)
				delete(lvSessions.m, k)
			}
			s.mu.Unlock()
		}
		lvSessions.Unlock()
	}
}

// ---- 자막 ----

var subExts = []string{".smi", ".sami", ".srt", ".vtt", ".ass", ".ssa"}
var textSubCodecs = map[string]bool{"subrip": true, "ass": true, "ssa": true, "mov_text": true, "webvtt": true, "text": true, "sami": true}

// 영상과 같은 이름의 자막 파일 (영상.smi, 영상.ko.srt …)
func lvSideSubs(path string) []string {
	dir := filepath.Dir(path)
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		ext := filepath.Ext(n)
		ok := false
		for _, x := range subExts {
			ok = ok || ext == x
		}
		if !ok || e.IsDir() {
			continue
		}
		stem := strings.TrimSuffix(n, ext)
		if stem == base || strings.HasPrefix(stem, base+".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func lvCaptions(it *LVItem) []map[string]any {
	var out []map[string]any
	short := strings.TrimPrefix(it.ID, "lv:")
	for i, p := range lvSideSubs(it.Path) {
		name := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), ".")) + " 자막 파일"
		lang := "ko"
		stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if j := strings.LastIndex(stem, "."); j >= 0 && len(stem)-j <= 4 {
			lang = strings.ToLower(stem[j+1:])
			name += " (" + lang + ")"
		}
		out = append(out, map[string]any{"lang": lang, "name": name, "url": fmt.Sprintf("/lv/sub/%s?k=f%d", short, i)})
	}
	if ffReady() {
		for _, s := range it.Subs {
			if !textSubCodecs[s.Codec] {
				continue
			}
			name := fmt.Sprintf("내장 자막 %d", s.Idx+1)
			if s.Title != "" {
				name += " · " + s.Title
			}
			lang := s.Lang
			if lang == "" || lang == "und" {
				lang = "ko"
			} else {
				name += " (" + lang + ")"
			}
			out = append(out, map[string]any{"lang": lang, "name": name, "url": fmt.Sprintf("/lv/sub/%s?k=e%d", short, s.Idx)})
		}
	}
	return out
}

// SRT(UTF-8)를 WebVTT로 (ffmpeg가 없을 때)
func srtToVTT(b []byte) []byte {
	s := strings.ReplaceAll(strings.TrimPrefix(string(b), "\xef\xbb\xbf"), "\r\n", "\n")
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "-->") {
			l = strings.ReplaceAll(l, ",", ".")
		}
		out.WriteString(l + "\n")
	}
	return []byte(out.String())
}

func lvSubtitle(it *LVItem, key string) ([]byte, error) {
	cache := filepath.Join(lvCacheDir(), "subs", strings.TrimPrefix(it.ID, "lv:")+"-"+key+".vtt")
	if st, err := os.Stat(cache); err == nil && st.ModTime().UnixMilli() >= it.Mtime {
		return os.ReadFile(cache)
	}
	var src string
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	switch {
	case strings.HasPrefix(key, "f"):
		n, _ := strconv.Atoi(key[1:])
		side := lvSideSubs(it.Path)
		if n < 0 || n >= len(side) {
			return nil, errors.New("자막 없음")
		}
		src = side[n]
		raw, err := os.ReadFile(src)
		if err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(src))
		if utf8.Valid(raw) && (ext == ".vtt" || (ext == ".srt" && !ffReady())) {
			if ext == ".vtt" {
				return raw, nil
			}
			return srtToVTT(raw), nil
		}
		if !ffReady() {
			go ensureFFmpeg()
			return nil, errors.New("자막 변환 도구를 준비하는 중입니다")
		}
		if !utf8.Valid(raw) { // 국내 자막 파일은 대부분 EUC-KR(CP949)
			args = append(args, "-sub_charenc", "CP949")
		}
		args = append(args, "-i", src, "-f", "webvtt", "-")
	case strings.HasPrefix(key, "e"):
		n, _ := strconv.Atoi(key[1:])
		if !ffReady() {
			return nil, errors.New("자막 변환 도구 없음")
		}
		args = append(args, "-i", it.Path, "-map", fmt.Sprintf("0:s:%d", n), "-f", "webvtt", "-")
	default:
		return nil, errors.New("자막 없음")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffBin("ffmpeg"), args...)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) < 7 {
		return nil, fmt.Errorf("자막을 읽지 못했습니다: %v", err)
	}
	os.MkdirAll(filepath.Dir(cache), 0755)
	os.WriteFile(cache, out, 0644)
	return out, nil
}

// ---- 썸네일 ----

var lvThumbSem = make(chan struct{}, 2)

func lvThumb(it *LVItem) (string, error) {
	p := filepath.Join(lvCacheDir(), "thumbs", strings.TrimPrefix(it.ID, "lv:")+".jpg")
	if st, err := os.Stat(p); err == nil && st.Size() > 0 {
		return p, nil
	}
	ff := ffBin("ffmpeg")
	if ff == "" {
		return "", errors.New("도구 없음")
	}
	lvThumbSem <- struct{}{}
	defer func() { <-lvThumbSem }()
	if st, err := os.Stat(p); err == nil && st.Size() > 0 {
		return p, nil
	}
	os.MkdirAll(filepath.Dir(p), 0755)
	at := 5.0
	if it.Dur > 0 {
		at = it.Dur * 0.15
		if at > 300 {
			at = 300
		}
	}
	try := func(at float64) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-ss", fmt.Sprintf("%.2f", at), "-i", it.Path,
			"-frames:v", "1", "-vf", "scale=480:-2", "-q:v", "5", p)
		hideWindow(cmd)
		if err := cmd.Run(); err != nil {
			return err
		}
		if st, err := os.Stat(p); err != nil || st.Size() == 0 {
			return errors.New("썸네일 없음")
		}
		return nil
	}
	if err := try(at); err != nil {
		if err = try(0); err != nil {
			return "", err
		}
	}
	return p, nil
}

// ---- 명령줄·탐색기에서 연 파일 ----

var lvOpen = struct {
	sync.Mutex
	paths    []string
	addPaths []string
	t        *time.Timer
}{}

// 탐색기에서 여러 파일을 고르면 파일마다 따로 요청이 오므로 잠깐 모아서 한 번에 연다
func lvQueueOpen(paths []string, add bool) {
	lvOpen.Lock()
	defer lvOpen.Unlock()
	if add {
		lvOpen.addPaths = append(lvOpen.addPaths, paths...)
	} else {
		lvOpen.paths = append(lvOpen.paths, paths...)
	}
	if lvOpen.t != nil {
		lvOpen.t.Stop()
	}
	lvOpen.t = time.AfterFunc(700*time.Millisecond, func() {
		lvOpen.Lock()
		ps, as := lvOpen.paths, lvOpen.addPaths
		lvOpen.paths, lvOpen.addPaths = nil, nil
		lvOpen.Unlock()
		h := ""
		if len(as) > 0 {
			h = lvAddPaths(as)
		}
		if len(ps) > 0 {
			if x := lvOpenHash(ps); x != "" {
				h = x
			}
		}
		if h != "" {
			remoteMu.Lock()
			remoteHash = h
			close(remoteCh)
			remoteCh = make(chan struct{})
			remoteMu.Unlock()
			go func() {
				time.Sleep(1500 * time.Millisecond)
				remoteMu.Lock()
				pending := remoteHash == h
				remoteMu.Unlock()
				if pending && remoteWaiters.Load() == 0 {
					takeRemote()
					openUI(appURL + h)
					return
				}
				bringMainWindowFront()
			}()
		}
	})
}

// 탐색기 '내 동영상에 추가': 파일은 목록에, 폴더는 보관 폴더로 등록. 내 동영상 화면 주소를 돌려줌
func lvAddPaths(paths []string) string {
	nf, nd := 0, 0
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			lvAddFolder(p)
			nd++
		} else if isVideoFile(p) && lvAddPath(p, true) != nil {
			nf++
		}
	}
	if nf+nd == 0 {
		return ""
	}
	return fmt.Sprintf("#/local?added=%d&folders=%d&t=%d", nf, nd, time.Now().UnixMilli())
}

// 파일·폴더 경로들 → 재생할 화면 주소 (#/lv/<첫 파일>?q=<나머지>)
func lvOpenHash(paths []string) string {
	var files []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			var ps []string
			lvWalk(p, 12, func(q string, d os.DirEntry) bool {
				if isVideoFile(q) {
					ps = append(ps, q)
				}
				return true
			})
			sort.Slice(ps, func(a, b int) bool { return naturalLess(ps[a], ps[b]) })
			files = append(files, ps...)
		} else if isVideoFile(p) {
			files = append(files, p)
		}
	}
	sort.SliceStable(files, func(a, b int) bool { return naturalLess(files[a], files[b]) })
	var ids []string
	for _, f := range files {
		if it := lvAddPath(f, false); it != nil {
			ids = append(ids, strings.TrimPrefix(it.ID, "lv:"))
		}
	}
	if len(ids) == 0 {
		return ""
	}
	h := "#/lv/" + ids[0]
	if len(ids) > 1 {
		q := strings.Join(ids, ",")
		if len(q) > 500 {
			q = q[:strings.LastIndex(q[:500], ",")]
		}
		h += "?q=" + q
	}
	return h
}

// ---- HTTP ----

type lvOut struct {
	LVItem
	Folder string `json:"folder"`
	Direct bool   `json:"direct"`
}

func lvState() map[string]any {
	lv.Lock()
	var items []lvOut
	for _, it := range lv.Items {
		if it.Hidden {
			continue
		}
		folder := ""
		for _, f := range lv.Folders {
			if lvInFolder(it.Path, f) {
				folder = f
				break
			}
		}
		items = append(items, lvOut{*it, folder, lvDirect(it)})
	}
	folders := append([]string{}, lv.Folders...)
	lv.Unlock()
	sort.Slice(items, func(a, b int) bool { return items[a].Added > items[b].Added })
	lvTools.Lock()
	t := map[string]any{"ready": ffReady(), "busy": lvTools.busy, "status": lvTools.status, "err": lvTools.err, "enc": lvTools.enc}
	lvTools.Unlock()
	return map[string]any{"folders": folders, "items": items, "tools": t}
}

func registerLocalHandlers(mux *http.ServeMux) {
	loadLocalVids()
	mux.HandleFunc("/api/local", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tools") == "1" && !ffReady() {
			go ensureFFmpeg()
		}
		writeJSON(w, lvState())
	})
	mux.HandleFunc("/api/local/rescan", func(w http.ResponseWriter, r *http.Request) {
		lvRescanAll()
		writeJSON(w, lvState())
	})
	mux.HandleFunc("/api/local/folder", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost: // {path} 또는 {pick:true}
			var b struct {
				Path string
				Pick bool
			}
			json.NewDecoder(r.Body).Decode(&b)
			if b.Pick {
				home, _ := os.UserHomeDir()
				p, ok := pickFolder("내 동영상에 넣을 폴더를 고르세요", filepath.Join(home, "Videos"))
				if !ok {
					writeJSON(w, map[string]any{"cancel": true})
					return
				}
				b.Path = p
			}
			if st, err := os.Stat(b.Path); err != nil || !st.IsDir() {
				writeErr(w, 400, errors.New("폴더를 찾을 수 없습니다"))
				return
			}
			go ensureFFmpeg()
			lvAddFolder(b.Path)
			writeJSON(w, lvState())
		case http.MethodDelete: // 폴더를 목록에서 뺌 (파일은 그대로)
			p := filepath.Clean(r.URL.Query().Get("path"))
			lv.Lock()
			for i, f := range lv.Folders {
				if strings.EqualFold(f, p) {
					lv.Folders = append(lv.Folders[:i], lv.Folders[i+1:]...)
					break
				}
			}
			for id, it := range lv.Items {
				if lvInFolder(it.Path, p) {
					delete(lv.Items, id)
				}
			}
			lvMark()
			lv.Unlock()
			writeJSON(w, lvState())
		}
	})
	// 파일 열기 창으로 고르기
	mux.HandleFunc("/api/local/pick", func(w http.ResponseWriter, r *http.Request) {
		lib := r.URL.Query().Get("lib") == "1"
		ps := pickFiles("볼 동영상을 고르세요")
		var ids []string
		for _, p := range ps {
			if it := lvAddPath(p, lib); it != nil {
				ids = append(ids, it.ID)
			}
		}
		if len(ids) > 0 {
			go ensureFFmpeg()
		}
		writeJSON(w, map[string]any{"ids": ids})
	})
	// 다른 프로세스(탐색기 '열기')에서 온 파일
	mux.HandleFunc("/api/local/open", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths []string
			Add   bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		if len(b.Paths) > 0 {
			lvQueueOpen(b.Paths, b.Add)
			go ensureFFmpeg()
		}
		w.WriteHeader(204)
	})
	// 끌어다 놓은 파일 위치 찾기
	mux.HandleFunc("/api/local/locate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				Files []lvWant
				Lib   bool
			}
			json.NewDecoder(r.Body).Decode(&b)
			if len(b.Files) == 0 || len(b.Files) > 2000 {
				writeErr(w, 400, errors.New("파일 없음"))
				return
			}
			lvJobs.Lock()
			lvJobs.n++
			j := &lvJob{ID: strconv.Itoa(lvJobs.n), Want: b.Files, Found: make([]string, len(b.Files)), Phase: "quick", Lib: b.Lib, created: time.Now()}
			lvJobs.m[j.ID] = j
			for k, x := range lvJobs.m { // 오래된 작업 정리
				if time.Since(x.created) > 10*time.Minute {
					delete(lvJobs.m, k)
				}
			}
			lvJobs.Unlock()
			go lvRunJob(j)
			go ensureFFmpeg()
			writeJSON(w, map[string]any{"job": j.ID})
			return
		}
		lvJobs.Lock()
		j := lvJobs.m[r.URL.Query().Get("job")]
		lvJobs.Unlock()
		if j == nil {
			writeErr(w, 404, errors.New("작업 없음"))
			return
		}
		lvJobs.Lock()
		phase := j.Phase
		nf := 0
		for _, f := range j.Found {
			if f != "" {
				nf++
			}
		}
		total := len(j.Found)
		lvJobs.Unlock()
		if phase != "done" && nf < total {
			writeJSON(w, map[string]any{"phase": phase, "found": nf, "total": total})
			return
		}
		ids, missing, folders := lvJobResult(j)
		writeJSON(w, map[string]any{"phase": "done", "ids": ids, "missing": missing, "folders": folders})
	})
	// 항목 조작: pos·watched·hide·trash·reveal·remove
	mux.HandleFunc("/api/local/item", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			ID  string
			Op  string
			Pos float64
			Dur float64
		}
		json.NewDecoder(r.Body).Decode(&b)
		if !strings.HasPrefix(b.ID, "lv:") {
			b.ID = "lv:" + b.ID
		}
		lv.Lock()
		it := lv.Items[b.ID]
		if it == nil {
			lv.Unlock()
			writeErr(w, 404, errors.New("목록에 없는 파일입니다"))
			return
		}
		path := it.Path
		switch b.Op {
		case "pos":
			it.Pos, it.LastPlay = b.Pos, time.Now().UnixMilli()
			if it.Dur == 0 && b.Dur > 0 {
				it.Dur = b.Dur
			}
			if d := it.Dur; d > 0 && b.Pos > d*0.95 {
				it.Watched, it.Pos = true, 0
			}
		case "watched":
			it.Watched, it.Pos = true, 0
		case "unwatched":
			it.Watched = false
		case "lib":
			it.Lib, it.Hidden = true, false
		case "hide": // 목록에서 빼기 (보관 폴더를 다시 읽어도 나오지 않게)
			inFolder := false
			for _, f := range lv.Folders {
				inFolder = inFolder || lvInFolder(it.Path, f)
			}
			if inFolder {
				it.Hidden = true
			} else {
				delete(lv.Items, b.ID)
			}
		}
		lvMark()
		lv.Unlock()
		switch b.Op {
		case "reveal":
			revealFile(path)
		case "trash":
			if err := recycleFile(path); err != nil {
				writeErr(w, 500, err)
				return
			}
			lv.Lock()
			delete(lv.Items, b.ID)
			lvMark()
			lv.Unlock()
			// 같은 이름 자막 파일은 남겨 둠
		}
		w.WriteHeader(204)
	})
	// 파일 그대로 보내기 (탐색·건너뛰기 가능)
	mux.HandleFunc("/lv/f/", func(w http.ResponseWriter, r *http.Request) {
		it := lvGet(strings.TrimPrefix(r.URL.Path, "/lv/f/"))
		if it == nil {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(it.Path)
		if err != nil {
			http.Error(w, "파일을 열 수 없습니다", 404)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		ct := map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/mp4", ".webm": "video/webm", ".mkv": "video/webm", ".ogv": "video/ogg"}[strings.ToLower(filepath.Ext(it.Path))]
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeContent(w, r, "", st.ModTime(), f)
	})
	mux.HandleFunc("/lv/thumb/", func(w http.ResponseWriter, r *http.Request) {
		it := lvGet(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/lv/thumb/"), ".jpg"))
		if it == nil {
			http.NotFound(w, r)
			return
		}
		p, err := lvThumb(it)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/lv/sub/", func(w http.ResponseWriter, r *http.Request) {
		it := lvGet(strings.TrimPrefix(r.URL.Path, "/lv/sub/"))
		if it == nil {
			http.NotFound(w, r)
			return
		}
		b, err := lvSubtitle(it, r.URL.Query().Get("k"))
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Write(b)
	})
	// /lv/hls/<id>/<소리 트랙>/index.m3u8 · <n>.ts
	mux.HandleFunc("/lv/hls/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/lv/hls/"), "/")
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		it := lvGet(parts[0])
		aidx, _ := strconv.Atoi(parts[1])
		if it == nil || it.Dur <= 0 || (aidx > 0 && aidx >= len(it.Audio)) {
			http.NotFound(w, r)
			return
		}
		if parts[2] == "index.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, lvPlaylist(it.Dur, ""))
			return
		}
		n, err := strconv.Atoi(strings.TrimSuffix(parts[2], ".ts"))
		if err != nil || n < 0 || n >= lvSegCount(it.Dur) {
			http.NotFound(w, r)
			return
		}
		lvServeSeg(w, r, it, aidx, n)
	})
}
