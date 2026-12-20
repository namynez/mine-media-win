package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------- 오프라인 보관 ----------------
// '내 리스트'의 곡은 음원·가사·앨범 사진을 PC에 계속 보관해 인터넷 없이도 이 플레이어에서 재생합니다.
// (파일로 꺼내 주는 기능은 없고, 플레이어 안에서만 사용)

// 내 리스트 곡들의 유튜브 영상 ID (임시 저장 정리에서 제외)
func pinnedIDs() map[string]bool {
	ids := map[string]bool{}
	for _, s := range allListSongs() {
		if s.Vid != "" { // TubeDeck·유튜브 주소로 담은 영상 곡 (검색 캐시에 없음 → 전에는 보관으로 안 쳐서, 큰 영상 파일이
			ids[s.Vid] = true // 임시 저장 600MB 에 들어가 다른 임시 저장 곡을 모두 밀어냈음)
			continue
		}
		if r := cachedResolve(s); r != nil {
			ids[r.ID] = true
		}
	}
	return ids
}

var (
	offRunning atomic.Bool
	offAgain   atomic.Bool
	offGen     atomic.Int64 // 리스트가 바뀔 때마다 +1 → 돌고 있던 보관은 지금 곡까지만 하고 새 목록으로 다시
	offBusyMu  sync.Mutex
	offBusy    = map[string]bool{} // 지금 준비 중인 곡(키)
)

// 내 리스트 곡을 차례로 준비 (검색 → 음원 → 가사 → 앨범 사진)
func syncOffline() {
	if !offRunning.CompareAndSwap(false, true) {
		offAgain.Store(true)
		offGen.Add(1)
		return
	}
	gen := offGen.Load()
	defer func() {
		offRunning.Store(false)
		if offAgain.Swap(false) {
			go syncOffline()
		}
	}()
	for {
		tools.mu.RLock()
		ready, failed := tools.Ready, tools.Err != ""
		tools.mu.RUnlock()
		if failed {
			return
		}
		if ready {
			break
		}
		time.Sleep(time.Second)
	}
	sem := make(chan struct{}, 2)
	if onAndroid {
		sem = make(chan struct{}, 1) // 폰: 한 곡씩
	}
	var wg sync.WaitGroup
	for _, s := range allListSongs() {
		if offGen.Load() != gen { // 리스트가 바뀜(비우기·빼기·동기화): 남은 곡은 새 목록 기준으로 다시
			break
		}
		if s.Local != "" { // 이미 이 기기에 있는 파일
			continue
		}
		if offlineStatus(s) == "ready" && !lqUpgrade(s) {
			continue
		}
		if !offNetOK() { // 폰: 모바일 데이터면 Wi-Fi에 붙을 때까지 미룸
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(s Song) {
			defer wg.Done()
			defer func() { <-sem }()
			k := songKey(s)
			offBusyMu.Lock()
			offBusy[k] = true
			offBusyMu.Unlock()
			defer func() {
				offBusyMu.Lock()
				delete(offBusy, k)
				offBusyMu.Unlock()
			}()
			res, err := resolveSong(s)
			if err != nil {
				return
			}
			j := startAudio(res.ID)
			<-j.done
			getLyrics(s, res.Duration)
			for _, u := range []string{s.Image, s.Thumb} {
				if u != "" {
					cacheImage(u)
				}
			}
		}(s)
	}
	wg.Wait()
	organizeAudio()
	logf("오프라인 보관 확인 완료")
}

func offlineStatus(s Song) string {
	if s.Local != "" {
		if st, err := os.Stat(s.Local); err == nil && !st.IsDir() {
			return "local"
		}
		return "gone"
	}
	offBusyMu.Lock()
	busy := offBusy[songKey(s)]
	offBusyMu.Unlock()
	// 영상 곡(주소로 찾은 곡·TubeDeck 에서 넘긴 곡·영상 전체 곡)은 검색 기록이 없어 영상 ID 로 바로 확인
	// (전에는 저장돼 있어도 '저장 중' 으로 나오고 보관 작업이 돌 때마다 다시 받으려 함, 12-20 사용자)
	if s.Vid != "" && findAudioFile(s.Vid) != "" {
		return "ready"
	}
	if r := cachedResolve(s); r != nil && findAudioFile(r.ID) != "" {
		return "ready"
	}
	if busy || offRunning.Load() {
		return "busy"
	}
	return "none"
}

// ---------------- 가사 디스크 보관 ----------------

var (
	lyrDiskMu sync.Mutex
	lyrDisk   map[string]*Lyrics
)

func lyricsDiskPath() string { return filepath.Join(appDir, "lyrics-cache.json") }

func lyricsFromDisk(key string) *Lyrics {
	lyrDiskMu.Lock()
	defer lyrDiskMu.Unlock()
	if lyrDisk == nil {
		lyrDisk = map[string]*Lyrics{}
		if b, err := os.ReadFile(lyricsDiskPath()); err == nil {
			json.Unmarshal(b, &lyrDisk)
		}
	}
	return lyrDisk[key]
}

func lyricsToDisk(key string, l *Lyrics) {
	lyricsFromDisk("") // 처음이면 불러오기
	lyrDiskMu.Lock()
	defer lyrDiskMu.Unlock()
	lyrDisk[key] = l
	if len(lyrDisk) > 3000 { // 너무 커지지 않게 (아무거나 일부 정리)
		n := 0
		for k := range lyrDisk {
			if n > 500 {
				break
			}
			delete(lyrDisk, k)
			n++
		}
	}
	if b, err := json.Marshal(lyrDisk); err == nil {
		tmp := lyricsDiskPath() + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			os.Rename(tmp, lyricsDiskPath())
		}
	}
}

// ---------------- 앨범 사진 보관 (/img?u=...) ----------------

var imgHosts = []string{"cdnimg.melon.co.kr", "image.bugsm.co.kr", "i.ytimg.com", "image.genie.co.kr"}

func imgDir() string { return filepath.Join(appDir, "img") }

func imgPath(u string) string {
	h := sha1.Sum([]byte(u))
	return filepath.Join(imgDir(), hex.EncodeToString(h[:]))
}

func allowedImg(u string) bool {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return false
	}
	for _, h := range imgHosts {
		if pu.Host == h {
			return true
		}
	}
	return false
}

// 사진을 받아 보관하고 내용을 돌려줌
func cacheImage(u string) ([]byte, error) {
	p := imgPath(u)
	if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
		now := time.Now()
		os.Chtimes(p, now, now)
		return b, nil
	}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", browserUA)
	c := &http.Client{Timeout: 15 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, &os.PathError{Op: "get", Path: u, Err: os.ErrNotExist}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil || len(b) == 0 {
		return nil, err
	}
	os.MkdirAll(imgDir(), 0755)
	os.WriteFile(p, b, 0644)
	go pruneImages()
	return b, nil
}

var imgPruneMu sync.Mutex

func pruneImages() {
	imgPruneMu.Lock()
	defer imgPruneMu.Unlock()
	ents, err := os.ReadDir(imgDir())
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
	for _, e := range ents {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			files = append(files, fi{filepath.Join(imgDir(), e.Name()), info.Size(), info.ModTime()})
			total += info.Size()
		}
	}
	if total <= 200<<20 {
		return
	}
	// 내 리스트 곡의 사진은 남김
	keep := map[string]bool{}
	for _, s := range loadMyList() {
		for _, u := range []string{s.Image, s.Thumb} {
			if u != "" {
				keep[imgPath(u)] = true
			}
		}
	}
	sort.Slice(files, func(i, k int) bool { return files[i].t.Before(files[k].t) })
	for _, f := range files {
		if total <= 150<<20 {
			break
		}
		if keep[f.p] {
			continue
		}
		if os.Remove(f.p) == nil {
			total -= f.size
		}
	}
}

func registerOfflineHandlers(mux *http.ServeMux) {
	registerOffState(mux)
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("u")
		if !allowedImg(u) {
			http.Error(w, "bad image", 400)
			return
		}
		b, err := cacheImage(u)
		if err != nil || len(b) == 0 {
			http.Error(w, "no image", 404)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(b))
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(b)
	})
	// 인터넷이 끊겼을 때: 이 곡들 중 오프라인으로 들을 수 있는 것 (화면이 다음에 틀 곡을 고를 때)
	mux.HandleFunc("/api/offline/ready", func(w http.ResponseWriter, r *http.Request) {
		var list []Song
		json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&list)
		out := make([]bool, len(list))
		for i, s := range list {
			st := offlineStatus(s)
			out[i] = st == "ready" || st == "local"
		}
		writeJSON(w, out)
	})
	// 지금 인터넷(유튜브)에 닿는지 짧게 확인
	mux.HandleFunc("/api/net", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://www.youtube.com/generate_204", nil)
		c := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		writeJSON(w, map[string]any{"ok": err == nil})
	})
	mux.HandleFunc("/api/offline", func(w http.ResponseWriter, r *http.Request) {
		out := map[string]string{}
		ready, gone := 0, 0
		list := listSongs(r.URL.Query().Get("id"))
		for _, s := range list {
			st := offlineStatus(s)
			out[songKey(s)] = st
			if st == "ready" || st == "local" {
				ready++
			} else if st == "gone" {
				gone++
			}
		}
		writeJSON(w, map[string]any{"status": out, "ready": ready, "total": len(list) - gone, "gone": gone, "running": offRunning.Load(), "waitWifi": offWaitWifi.Load()})
	})
}

func isPinnedFile(name string, pinned map[string]bool) bool {
	id := strings.TrimSuffix(name, filepath.Ext(name))
	return pinned[id]
}

// 모바일 데이터 절약 음질로 받아 둔 보관 곡: Wi-Fi에서는 원래 음질로 다시 받음 (방금 들은 곡은 나중에)
func lqUpgrade(s Song) bool {
	if !onAndroid || cellNow() {
		return false
	}
	r := cachedResolve(s)
	if r == nil {
		return false
	}
	p := findAudioFile(r.ID)
	if p == "" || !fileExists(p+".lq") {
		return false
	}
	if t, ok := streamSeen.Load(r.ID); ok && time.Since(t.(time.Time)) < 20*time.Minute {
		return false
	}
	audioMu.Lock()
	delete(audioJobs, r.ID)
	audioMu.Unlock()
	os.Remove(p)
	os.Remove(p + ".lq")
	logf("보관 곡을 원래 음질로 다시 받음: %s", r.ID)
	return true
}

// 곡마다 인터넷 없이 들을 수 있는지: keep(리스트에 담겨 보관) · temp(임시 저장, 공간이 차면 지워질 수 있음) · file(내 음악 파일) · ""(인터넷 필요)
func registerOffState(mux *http.ServeMux) {
	mux.HandleFunc("/api/offstate", func(w http.ResponseWriter, r *http.Request) {
		var list []Song
		if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&list) != nil {
			http.Error(w, "bad", 400)
			return
		}
		inList := map[string]bool{}
		for _, s := range allListSongs() {
			inList[songKey(s)] = true
		}
		out := make([]string, len(list))
		for i, s := range list {
			if i >= 3000 {
				break
			}
			if s.Local != "" {
				if fileExists(s.Local) {
					out[i] = "file"
				}
				continue
			}
			// 유튜브 영상 곡(주소로 찾은 곡·TubeDeck 에서 넘긴 곡·영상 전체 곡): 영상 ID 로 바로 (12-20 사용자: 이런 곡은 저장 표시가 안 나옴)
			if s.Vid != "" && findAudioFile(s.Vid) != "" {
				if inList[songKey(s)] {
					out[i] = "keep"
				} else {
					out[i] = "temp"
				}
				continue
			}
			if rr := cachedResolve(s); rr != nil && findAudioFile(rr.ID) != "" {
				if inList[songKey(s)] {
					out[i] = "keep"
				} else {
					out[i] = "temp"
				}
			}
		}
		writeJSON(w, out)
	})
}
