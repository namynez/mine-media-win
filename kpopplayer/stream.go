package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------- 오디오 ----------------
// 곡의 오디오(3~5MB)를 yt-dlp로 통째로 내려받아 PC에 임시 저장한 뒤 재생합니다.
// → 재생 중 끊김(버퍼링)이 없고, 구간 이동이 항상 되며, 다음 곡을 미리 받아 두면 바로 재생됩니다.

const (
	audioFormat    = "141/251/ba[acodec=opus]/ba[ext=m4a]/ba" // 최고 음질 먼저: AAC 256(프리미엄 회원에게만 나옴) → Opus 약 160k → AAC 128k
	audioFormatAAC = "141/140/ba[ext=m4a]/ba"                 // 설정 '음원 형식: AAC' (PC)
	audioCacheMax  = 600 << 20                                // 임시 저장 최대 600MB (넘으면 오래된 것부터 삭제)
)

var (
	audioMu    sync.Mutex
	audioJobs  = map[string]*audioJob{}
	audioSem   = make(chan struct{}, 3) // 동시에 내려받는 곡 수
	audioReady = map[string]string{}    // id → 파일 경로
)

type audioJob struct {
	done chan struct{}
	path string
	err  error
}

func audioDir() string { return cacheDir() }

// 보관 폴더 → 임시 폴더 순서로 찾음
func findAudioFile(id string) string {
	dirs := []string{keepDir()}
	if cd := cacheDir(); !sameDir(cd, dirs[0]) {
		dirs = append(dirs, cd)
	}
	for _, d := range dirs {
		for _, ext := range []string{"webm", "caf", "opus", "m4a", "mp4", "mp3", "ogg"} { // 같은 곡이 둘 다 있으면 Opus 먼저 (동기화로 받은 것)
			p := filepath.Join(d, id+"."+ext)
			if st, err := os.Stat(p); err == nil && st.Size() > 10000 {
				return p
			}
		}
	}
	return ""
}

// 곡 오디오 준비 시작 (이미 받았거나 받는 중이면 그 작업을 돌려줌)
func startAudio(id string) *audioJob {
	audioMu.Lock()
	defer audioMu.Unlock()
	if j, ok := audioJobs[id]; ok {
		select {
		case <-j.done:
			if j.err == nil && fileExists(j.path) {
				return j
			}
			// 실패했거나 파일이 지워졌으면 다시 시도
		default:
			return j
		}
	}
	j := &audioJob{done: make(chan struct{})}
	if p := findAudioFile(id); p != "" {
		j.path = p
		close(j.done)
		audioJobs[id] = j
		return j
	}
	audioJobs[id] = j
	go func() {
		audioSem <- struct{}{}
		defer func() { <-audioSem }()
		j.path, j.err = downloadAudio(id)
		close(j.done)
		go pruneAudioCache()
	}()
	return j
}

func downloadAudio(id string) (string, error) {
	os.MkdirAll(audioDir(), 0755)
	start := time.Now()
	if onAndroid { // 폰: HLS 소리 조각 → M4A (yt-dlp 없음)
		p := filepath.Join(audioDir(), id+".m4a")
		if err := safeRun("소리 받기 "+id, func() error { return ytxDownloadAudio(id, p) }); err != nil {
			logf("오디오 받기 실패 %s: %v", id, err)
			return "", fmt.Errorf("오디오 받기 실패: %v", err)
		}
		if fp := findAudioFile(id); fp != "" { // Opus면 .webm(아이폰은 .caf) 으로 받음
			p = fp
		}
		st, _ := os.Stat(p)
		if lq, _ := ytxLQ.LoadAndDelete(id); lq == true { // 절약 음질로 받은 파일 표시 (Wi-Fi에서 보관할 때 다시 받음)
			os.WriteFile(p+".lq", nil, 0644)
		} else {
			os.Remove(p + ".lq")
		}
		logf("오디오 준비 %s (%.1f MB) %.1fs%s", id, float64(st.Size())/1e6, time.Since(start).Seconds(), map[bool]string{true: " · 절약 음질"}[fileExists(p+".lq")])
		return p, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var stdout, stderr bytes.Buffer
	fmtSel := audioFormat
	if getSettings().AudioFmt == "aac" {
		fmtSel = audioFormatAAC
	}
	cmd := ytCmd(ctx, "-f", fmtSel, "--no-playlist", "--no-mtime", "--no-progress", "--retries", "5",
		"-o", filepath.Join(audioDir(), "%(id)s.%(ext)s"), "--print", "after_move:filepath",
		"--", "https://www.youtube.com/watch?v="+id)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	p := strings.TrimSpace(lastLine(stdout.String()))
	if p == "" || !fileExists(p) {
		p = findAudioFile(id)
	}
	if p == "" {
		if err == nil {
			err = fmt.Errorf("파일 없음")
		}
		logf("오디오 받기 실패 %s: %v %s", id, err, lastLine(stderr.String()))
		return "", fmt.Errorf("오디오 받기 실패: %s", lastLine(stderr.String()))
	}
	// 받는 사이 저장 위치가 바뀌었으면 새 위치로
	if d := cacheDir(); !sameDir(filepath.Dir(p), d) && !sameDir(filepath.Dir(p), keepDir()) {
		os.MkdirAll(d, 0755)
		np := filepath.Join(d, filepath.Base(p))
		if moveFile(p, np) == nil {
			p = np
		}
	}
	st, _ := os.Stat(p)
	logf("오디오 준비 %s (%.1f MB) %.1fs", id, float64(st.Size())/1e6, time.Since(start).Seconds())
	return p, nil
}

func handleStream(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !reVideoID.MatchString(id) {
		http.Error(w, "bad id", 400)
		return
	}
	streamSeen.Store(id, time.Now())
	j := startAudio(id)
	select {
	case <-j.done:
	case <-r.Context().Done():
		return
	case <-time.After(30 * time.Minute): // 큰 영상(수백 MB)은 받는 데 몇 분 걸림 — 전에는 150초에 끊겨 다음 곡으로 넘어갔음
		http.Error(w, "timeout", 504)
		return
	}
	if j.err != nil {
		http.Error(w, j.err.Error(), 502)
		return
	}
	f, err := os.Open(j.path)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	now := time.Now()
	os.Chtimes(j.path, now, now) // 최근 사용 표시 (오래된 것부터 정리)
	ct := "audio/mp4"
	switch strings.ToLower(filepath.Ext(j.path)) {
	case ".webm":
		ct = "audio/webm"
	case ".caf":
		ct = "audio/x-caf"
	case ".opus", ".ogg":
		ct = "audio/ogg"
	case ".mp3":
		ct = "audio/mpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", st.ModTime(), f) // Range(구간 이동) 지원
}

// 오래된 임시 오디오 정리
var pruneMu sync.Mutex

func pruneAudioCache() {
	organizeAudio()
	pruneMu.Lock()
	defer pruneMu.Unlock()
	ents, err := os.ReadDir(audioDir())
	if err != nil {
		return
	}
	type fi struct {
		p    string
		size int64
		t    time.Time
	}
	var files []fi
	var total int64
	pinned := pinnedIDs() // 내 리스트 곡은 오프라인 보관 → 정리하지 않음
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		p := filepath.Join(audioDir(), e.Name())
		if isPinnedFile(e.Name(), pinned) {
			continue
		}
		if strings.HasSuffix(e.Name(), ".part") || strings.Contains(e.Name(), ".part-") || strings.HasSuffix(e.Name(), ".ytdl") {
			if time.Since(info.ModTime()) > time.Hour {
				os.Remove(p)
			}
			continue
		}
		files = append(files, fi{p, info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, k int) bool { return files[i].t.Before(files[k].t) })
	for _, f := range files {
		if total <= cacheMaxBytes() {
			break
		}
		if time.Since(f.t) < 10*time.Minute {
			continue // 방금 쓴 파일은 남김
		}
		if os.Remove(f.p) == nil {
			total -= f.size
		}
	}
}

// 곡을 미리 준비 (검색 + 오디오 내려받기)
func prefetchSong(song Song) {
	res, err := resolveSong(song)
	if err != nil {
		return
	}
	startAudio(res.ID)
}

// 받기 진행: 화면이 큰 음원을 받는 동안 연결을 붙잡지 않고 몇 초마다 물어봄
// GET /api/audio/progress?id= → {"state":"ready|downloading|error|none","bytes":받은 만큼(PC, 알면)}
func registerAudioProgress(mux *http.ServeMux) {
	mux.HandleFunc("/api/audio/progress", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		st := "none"
		audioMu.Lock()
		j, ok := audioJobs[id]
		audioMu.Unlock()
		if ok {
			select {
			case <-j.done:
				if j.err == nil && fileExists(j.path) {
					st = "ready"
				} else {
					st = "error"
				}
			default:
				st = "downloading"
			}
		} else if findAudioFile(id) != "" {
			st = "ready"
		}
		var n int64
		if st == "downloading" {
			if es, err := os.ReadDir(audioDir()); err == nil {
				for _, e := range es {
					nm := e.Name()
					if strings.HasPrefix(nm, id+".") && (strings.Contains(nm, ".part") || strings.HasSuffix(nm, ".ytdl")) {
						if fi, err := e.Info(); err == nil {
							n += fi.Size()
						}
					}
				}
			}
		}
		writeJSON(w, map[string]any{"state": st, "bytes": n})
	})
}
