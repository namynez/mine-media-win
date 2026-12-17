package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------- 저장 위치 ----------------
// 임시 저장(차트·검색 곡을 잠깐 받아 두는 곳)과 내 리스트 보관(오프라인 재생용) 폴더를 따로 정할 수 있다.
// 기본은 둘 다 %LOCALAPPDATA%\KpopChartPlayer\audio.

type driveInfo struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

func defaultAudioDir() string { return filepath.Join(appDir, "audio") }

func cacheDir() string {
	if d := getSettings().CacheDir; d != "" {
		return d
	}
	return defaultAudioDir()
}

func keepDir() string {
	if d := getSettings().KeepDir; d != "" {
		return d
	}
	return defaultAudioDir()
}

func cacheMaxBytes() int64 {
	if mb := getSettings().CacheMaxMB; mb > 0 {
		return int64(mb) << 20
	}
	return audioCacheMax
}

func sameDir(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

var audioExts = map[string]bool{".m4a": true, ".webm": true, ".caf": true, ".opus": true, ".mp4": true, ".mp3": true, ".ogg": true}

func isAudioName(n string) bool { return audioExts[strings.ToLower(filepath.Ext(n))] }

// 같은 드라이브면 이름만 바꾸고, 다른 드라이브면 복사한 뒤 원본을 지움
func moveFile(src, dst string) error {
	if st, err := os.Stat(dst); err == nil {
		if s2, err := os.Stat(src); err == nil && s2.Size() == st.Size() {
			return os.Remove(src) // 이미 옮겨져 있음
		}
	}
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
	return os.Remove(src) // 재생 중이라 못 지우면 다음 정리 때 지움
}

// 내 리스트 곡은 보관 폴더로, 그 밖의 곡은 임시 폴더로 (두 폴더가 같으면 할 일 없음)
var organizeMu sync.Mutex

func organizeAudio() (moved int) {
	organizeMu.Lock()
	defer organizeMu.Unlock()
	cd, kd := cacheDir(), keepDir()
	if sameDir(cd, kd) {
		return 0
	}
	pinned := pinnedIDs()
	move := func(from, to string, want bool) {
		ents, err := os.ReadDir(from)
		if err != nil {
			return
		}
		for _, e := range ents {
			if e.IsDir() || !isAudioName(e.Name()) || isPinnedFile(e.Name(), pinned) != want {
				continue
			}
			os.MkdirAll(to, 0755)
			if moveFile(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())) == nil {
				moved++
				if lq := filepath.Join(from, e.Name()+".lq"); fileExists(lq) { // 절약 음질 표시도 같이
					moveFile(lq, filepath.Join(to, e.Name()+".lq"))
				}
			}
		}
	}
	move(cd, kd, true)  // 임시 폴더에 있는 내 리스트 곡 → 보관 폴더
	move(kd, cd, false) // 내 리스트에서 뺀 곡 → 임시 폴더 (용량이 넘으면 자동 정리)
	return
}

func dirUsage(dir string, pinned map[string]bool, want int) (n int, size int64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() || !isAudioName(e.Name()) {
			continue
		}
		p := isPinnedFile(e.Name(), pinned)
		if want == 1 && !p || want == 0 && p {
			continue
		}
		if fi, err := e.Info(); err == nil {
			n++
			size += fi.Size()
		}
	}
	return
}

func checkWritableDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("폴더 경로가 올바르지 않습니다")
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", errors.New("폴더를 만들 수 없습니다")
	}
	probe := filepath.Join(dir, ".mmp_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0644); err != nil {
		return "", errors.New("이 폴더에는 저장할 수 없습니다 (쓰기 권한 없음)")
	}
	os.Remove(probe)
	return dir, nil
}

// 위치를 바꾸고 해당하는 파일을 새 폴더로 옮김
func setStorageDir(which, dir string) (int, error) {
	if dir == "" {
		dir = defaultAudioDir()
	}
	dir, err := checkWritableDir(dir)
	if err != nil {
		return 0, err
	}
	pruneMu.Lock() // 정리 작업과 겹치지 않게
	defer pruneMu.Unlock()
	pinned := pinnedIDs()
	var old string
	settingsMu.Lock()
	val := dir
	if sameDir(dir, defaultAudioDir()) {
		val = ""
	}
	if which == "cache" {
		old = settings.CacheDir
		settings.CacheDir = val
	} else {
		old = settings.KeepDir
		settings.KeepDir = val
	}
	settingsMu.Unlock()
	if old == "" {
		old = defaultAudioDir()
	}
	saveSettings()
	moved := 0
	if !sameDir(old, dir) {
		ents, _ := os.ReadDir(old)
		for _, e := range ents {
			if e.IsDir() || !isAudioName(e.Name()) {
				continue
			}
			p := isPinnedFile(e.Name(), pinned)
			if which == "cache" && p || which == "keep" && !p {
				continue // 다른 쪽 폴더 몫
			}
			if moveFile(filepath.Join(old, e.Name()), filepath.Join(dir, e.Name())) == nil {
				moved++
			}
		}
		if !sameDir(old, defaultAudioDir()) {
			os.Remove(old) // 비었으면 지워짐
		}
	}
	moved += organizeAudio()
	logf("저장 위치 변경(%s): %s → %s, %d개 옮김", which, old, dir, moved)
	return moved, nil
}

var reBadName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func registerStorageHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/storage", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				Which      string `json:"which"`
				Dir        string `json:"dir"`
				CacheMaxMB *int   `json:"cacheMaxMB"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			if b.CacheMaxMB != nil {
				mb := *b.CacheMaxMB
				if mb < 100 {
					mb = 100
				}
				settingsMu.Lock()
				settings.CacheMaxMB = mb
				settingsMu.Unlock()
				saveSettings()
				go pruneAudioCache()
			}
			if b.Which == "cache" || b.Which == "keep" {
				moved, err := setStorageDir(b.Which, strings.TrimSpace(b.Dir))
				if err != nil {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, map[string]any{"moved": moved})
				return
			}
		}
		pinned := pinnedIDs()
		cd, kd := cacheDir(), keepDir()
		cn, cs := dirUsage(cd, pinned, 0)
		kn, ks := dirUsage(kd, pinned, 1)
		mb := getSettings().CacheMaxMB
		if mb <= 0 {
			mb = int(audioCacheMax >> 20)
		}
		writeJSON(w, map[string]any{
			"cacheDir": cd, "keepDir": kd, "default": defaultAudioDir(),
			"cacheCustom": !sameDir(cd, defaultAudioDir()), "keepCustom": !sameDir(kd, defaultAudioDir()),
			"cacheMaxMB": mb, "cacheCount": cn, "cacheSize": cs, "keepCount": kn, "keepSize": ks,
			"cacheFree": diskFree(cd), "keepFree": diskFree(kd), "myCount": len(loadMyList()),
		})
	})

	// 앱 안 폴더 고르기 (폴더 이름만)
	mux.HandleFunc("/api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimSpace(r.URL.Query().Get("path"))
		if p == "" {
			home, _ := os.UserHomeDir()
			var places []map[string]string
			for _, pl := range [][2]string{{"바탕 화면", "Desktop"}, {"다운로드", "Downloads"}, {"음악", "Music"}, {"문서", "Documents"}} {
				d := filepath.Join(home, pl[1])
				if st, err := os.Stat(d); err == nil && st.IsDir() {
					places = append(places, map[string]string{"name": pl[0], "path": d})
				}
			}
			writeJSON(w, map[string]any{"drives": listDrives(), "places": places})
			return
		}
		fail := func(m string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": m})
		}
		if !filepath.IsAbs(p) {
			fail("폴더 경로가 올바르지 않습니다")
			return
		}
		p = filepath.Clean(p)
		ents, err := os.ReadDir(p)
		if err != nil {
			fail("이 폴더를 열 수 없습니다")
			return
		}
		dirs := []string{}
		for _, e := range ents {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "$") {
				continue
			}
			if fi, err := e.Info(); err == nil && isHiddenEntry(fi) {
				continue
			}
			dirs = append(dirs, e.Name())
		}
		sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
		parent := filepath.Dir(p)
		if parent == p {
			parent = ""
		}
		writeJSON(w, map[string]any{"path": p, "parent": parent, "dirs": dirs, "free": diskFree(p)})
	})
	mux.HandleFunc("/api/fs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ Path, Name string }
		json.NewDecoder(r.Body).Decode(&b)
		name := strings.TrimSpace(reBadName.ReplaceAllString(b.Name, " "))
		if !filepath.IsAbs(b.Path) || name == "" || name == "." || name == ".." {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "폴더 이름이 올바르지 않습니다"})
			return
		}
		d := filepath.Join(filepath.Clean(b.Path), name)
		if err := os.Mkdir(d, 0755); err != nil && !os.IsExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "폴더를 만들 수 없습니다"})
			return
		}
		writeJSON(w, map[string]any{"path": d})
	})
	// 시작할 때 한 번 정리 (예전 버전에서 받은 파일 자리 맞추기)
	go func() { time.Sleep(20 * time.Second); organizeAudio() }()
}
