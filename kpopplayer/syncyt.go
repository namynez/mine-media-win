package main

// 동기화: 리스트 곡의 유튜브 소리 파일도 함께 주고받기 (고르면)
// - PC는 Opus(약 160k)로 받을 수 있고, 폰은 지금 AAC(약 128k)로만 받을 수 있음 (유튜브가 폰 쪽 Opus 받는 길을 막음)
//   → PC가 받아 둔 Opus 파일을 폰으로 옮겨 그 기기에서 보관·재생
// - 곡이 같은 유튜브 영상으로 이어지도록 검색 결과(곡 → 영상)도 같이 보냄
// - 아이폰은 Opus를 WebM 그대로 못 틀어서 받은 뒤 CAF로 옮겨 담음 (cafopus.go)

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type syncYTItem struct {
	Key   string    `json:"key"` // 곡 (가수 - 제목)
	R     *Resolved `json:"r"`   // 그 곡의 유튜브 영상
	Ext   string    `json:"ext"` // .webm(Opus) | .m4a(AAC)
	Size  int64     `json:"size"`
	Title string    `json:"title"`
	path  string
}

// 소리 파일 형식의 좋은 정도: Opus 2, AAC 1, 없음 0
func ytFmtRank(ext string) int {
	switch strings.ToLower(ext) {
	case ".webm", ".caf", ".opus":
		return 2
	case "":
		return 0
	}
	return 1
}

// 이 기기의 리스트 곡 중 받아 둔 유튜브 소리 파일 (절약 음질로 받은 것·아이폰용 CAF는 빼고)
func syncYTList() []syncYTItem {
	var out []syncYTItem
	seen := map[string]bool{}
	for _, s := range allListSongs() {
		if s.Local != "" {
			continue
		}
		r := cachedResolve(s)
		if r == nil || seen[r.ID] {
			continue
		}
		p := findAudioFile(r.ID)
		ext := strings.ToLower(filepath.Ext(p))
		if p == "" || fileExists(p+".lq") || (ext != ".webm" && ext != ".m4a") {
			continue
		}
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		seen[r.ID] = true
		t := s.Title
		if s.Artist != "" {
			t = s.Artist + " - " + s.Title
		}
		out = append(out, syncYTItem{Key: songKey(s), R: r, Ext: ext, Size: st.Size(), Title: t, path: p})
	}
	return out
}

// 받는 쪽: 이 기기에 둘 만한 것인지 (지금 가진 것보다 좋은 형식일 때만. PC는 Opus만 받음 — AAC는 PC가 직접 Opus로 받는 게 나음)
func syncYTWant(it syncYTItem) bool {
	if it.R == nil || !reVideoID.MatchString(it.R.ID) {
		return false
	}
	if !onAndroid && ytFmtRank(it.Ext) < 2 {
		return false
	}
	have := findAudioFile(it.R.ID)
	if have != "" && fileExists(have+".lq") { // 절약 음질로 받은 것은 바꿈
		have = ""
	}
	return ytFmtRank(it.Ext) > ytFmtRank(filepath.Ext(have))
}

// 받는 쪽: 파일 받기 → (아이폰은 CAF로) → 보관 폴더에 두고, 같은 곡의 다른 형식 파일은 지움
func syncFetchYT(ctx context.Context, s *syncSession, it syncYTItem) error {
	dir := keepDir()
	os.MkdirAll(dir, 0755)
	tmp := filepath.Join(dir, it.R.ID+it.Ext+".part")
	req, _ := http.NewRequestWithContext(ctx, "GET", s.base+"y/"+it.R.ID, nil)
	resp, err := syncFileHTTP.Do(req)
	if err != nil {
		return syncNetErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	var n64 int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(tmp)
				return werr
			}
			n64 += int64(n)
			syncPh.Lock()
			syncPh.bytes += int64(n)
			syncPh.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			return rerr
		}
	}
	f.Close()
	if n64 != it.Size {
		os.Remove(tmp)
		return errors.New("크기가 맞지 않음")
	}
	ext := it.Ext
	if runtime.GOOS == "ios" && ext == ".webm" { // 아이폰: Opus를 CAF로 옮겨 담음
		b, err := os.ReadFile(tmp)
		os.Remove(tmp)
		if err != nil {
			return err
		}
		c, err := webmOpusToCAF(b)
		if err != nil {
			return fmt.Errorf("CAF로 옮겨 담기: %v", err)
		}
		ext = ".caf"
		tmp = filepath.Join(dir, it.R.ID+ext+".part")
		if err := os.WriteFile(tmp, c, 0644); err != nil {
			return err
		}
	}
	dst := filepath.Join(dir, it.R.ID+ext)
	// 같은 곡의 예전 파일(AAC·절약 음질)은 지움 (보관·임시 폴더 모두)
	for k := 0; k < 4; k++ {
		p := findAudioFile(it.R.ID)
		if p == "" || p == dst {
			break
		}
		os.Remove(p)
		os.Remove(p + ".lq")
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dst + ".lq")
	now := time.Now()
	os.Chtimes(dst, now, now)
	return nil
}

// 받는 쪽: 상대가 받아 둔 리스트 곡 소리 파일 받기. keys가 있으면 그 곡만 (리스트를 상대에 맞추지 않을 때)
func syncRunYT(ctx context.Context, s *syncSession, items []syncYTItem, keys map[string]bool, res map[string]any) {
	var todo []syncYTItem
	var all int64
	for _, it := range items {
		if keys != nil && !keys[it.Key] {
			continue
		}
		if it.R != nil && reVideoID.MatchString(it.R.ID) && it.Key != "" { // 곡 → 영상은 상대와 같게 (받은 파일을 그 곡에 씀)
			resolveMu.Lock()
			if old := resolveCache[it.Key]; old == nil || old.ID != it.R.ID {
				r := *it.R
				resolveCache[it.Key] = &r
			}
			resolveMu.Unlock()
		}
		if syncYTWant(it) {
			todo = append(todo, it)
			all += it.Size
		}
	}
	saveResolveCache()
	syncPh.Lock()
	syncPh.phase, syncPh.total, syncPh.done, syncPh.bytes, syncPh.allBytes = "yt", len(todo), 0, 0, all
	syncPh.Unlock()
	got, errs := 0, 0
	for _, it := range todo {
		if ctx.Err() != nil {
			break
		}
		syncPh.Lock()
		syncPh.cur = it.Title
		syncPh.Unlock()
		if err := syncFetchYT(ctx, s, it); err != nil {
			if ctx.Err() != nil {
				break
			}
			errs++
			logf("동기화 곡 파일 실패 %s (%s): %v", it.R.ID, it.Title, err)
			continue
		}
		got++
		syncPh.Lock()
		syncPh.done++
		syncPh.Unlock()
	}
	res["yt"], res["ytErr"] = got, errs
	logf("동기화: 리스트 곡 파일 %d곡 받음 (실패 %d)", got, errs)
}

// 보내는 쪽: 파일 하나 (리스트 곡의 받아 둔 파일만)
func syncServeYT(w http.ResponseWriter, r *http.Request, id string) {
	var p string
	for _, it := range syncYTList() {
		if it.R.ID == id {
			p = it.path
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
}
