package main

// 폰(안드로이드)의 '내 음악': 폰 저장소의 음악 폴더(음악·다운로드 등)를 읽음.
// 파일 고르기 창이 없으므로 폴더는 화면의 간단한 폴더 목록에서 고름.

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func registerLMAndroid(mux *http.ServeMux) {
	registerPhoneDecode(mux)
	// 뮤직비디오: 유튜브에서 찾아 첫 영상 ID (TubeDeck 앱에 영상 링크로 넘기려고)
	mux.HandleFunc("/api/mvid", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if !onAndroid || q == "" {
			http.Error(w, "bad", 400)
			return
		}
		var cs []candidate
		err := safeRun("뮤직비디오 찾기", func() error { var e error; cs, e = ytxSearch("ytsearch5:"+q, 5); return e })
		if err != nil || len(cs) == 0 {
			writeJSON(w, map[string]any{"id": ""})
			return
		}
		writeJSON(w, map[string]any{"id": cs[0].ID, "title": cs[0].Title})
	})
	// 처음(음악 읽기 권한을 받은 뒤): 기본 음악 폴더를 넣고 읽기. 이후에는 다시 읽기만
	mux.HandleFunc("/api/lm/android/init", func(w http.ResponseWriter, r *http.Request) {
		if !onAndroid || r.Method != http.MethodPost {
			http.Error(w, "forbidden", 403)
			return
		}
		lm.Lock()
		first := len(lm.Folders) == 0
		lm.Unlock()
		if first {
			for _, d := range phoneMusicDirs() {
				lmAddFolder(d)
			}
		}
		lmRescan()
		lmSaveIfDirty()
		out := lmList()
		out["storage"] = phoneStorage()
		writeJSON(w, out)
	})
	// 폴더 고르기: 하위 폴더 목록
	mux.HandleFunc("/api/lm/android/dirs", func(w http.ResponseWriter, r *http.Request) {
		if !onAndroid {
			http.Error(w, "forbidden", 403)
			return
		}
		root := phoneStorage()
		p := filepath.Clean(r.URL.Query().Get("path"))
		if p == "." || p == "" || !strings.HasPrefix(p+"/", root+"/") {
			p = root
		}
		ents, err := os.ReadDir(p)
		dirs := []map[string]any{}
		if err == nil {
			for _, e := range ents {
				n := e.Name()
				if !e.IsDir() || strings.HasPrefix(n, ".") || (p == root && n == "Android") {
					continue
				}
				dirs = append(dirs, map[string]any{"name": n, "path": filepath.Join(p, n)})
			}
		}
		sort.Slice(dirs, func(a, b int) bool { return naturalLess(dirs[a]["name"].(string), dirs[b]["name"].(string)) })
		files := 0
		if ents != nil {
			for _, e := range ents {
				if !e.IsDir() && isMusicFile(e.Name()) {
					files++
				}
			}
		}
		up := ""
		if p != root {
			up = filepath.Dir(p)
		}
		writeJSON(w, map[string]any{"path": p, "root": root, "up": up, "dirs": dirs, "files": files, "error": errStr(err)})
	})
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ---------- 폰: 화면(WebView)이 못 여는 음악 파일(ALAC 무손실 등)은 안드로이드 자체 디코더로 풀어서 WAV로 ----------
// 엔진은 안드로이드 기능을 직접 못 쓰므로, 앱(EngineService)이 일감을 받아 가서(/api/phone/decjob) 풀고 알려 줌(/api/phone/decdone)

type decJob struct {
	Path string `json:"path"`
	Out  string `json:"out"`
	done chan string // 오류 문구 ("" = 성공)
}

var (
	decMu    sync.Mutex
	decWait  = map[string]*decJob{}
	decQueue = make(chan *decJob, 16)
)

// 이 파일을 화면이 바로 못 여는지 (m4a 안의 코덱으로 판단)
func phoneNeedsDecode(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".m4a", ".m4b", ".mp4", ".caf":
	default:
		return false
	}
	return readAudioTags(p).NeedTx
}

func phoneDecoded(p string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	h := sha1.Sum([]byte(p + "|" + strconv.FormatInt(st.Size(), 10) + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 10)))
	dir := filepath.Join(appDir, "decoded")
	os.MkdirAll(dir, 0755)
	out := filepath.Join(dir, hex.EncodeToString(h[:10])+".wav")
	if fileExists(out) {
		now := time.Now()
		os.Chtimes(out, now, now)
		return out, nil
	}
	decMu.Lock()
	j := decWait[out]
	if j == nil {
		j = &decJob{Path: p, Out: out, done: make(chan string, 1)}
		decWait[out] = j
		select {
		case decQueue <- j:
		default:
			delete(decWait, out)
			decMu.Unlock()
			return "", errors.New("변환 대기열이 가득 참")
		}
		logf("내 음악: %s → 폰 디코더로 풀기", filepath.Base(p))
	}
	decMu.Unlock()
	select {
	case e := <-j.done:
		j.done <- e // 같은 파일을 기다리는 다른 요청에도
		if e != "" {
			return "", errors.New(e)
		}
		pruneDecoded(dir)
		return out, nil
	case <-time.After(3 * time.Minute):
		return "", errors.New("변환이 너무 오래 걸림")
	}
}

// 풀어 둔 WAV는 최근 것 15개만 남김 (곡당 수십 MB)
func pruneDecoded(dir string) {
	ents, _ := os.ReadDir(dir)
	type fi struct {
		p string
		t time.Time
	}
	var fs []fi
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".wav") {
			if info, err := e.Info(); err == nil {
				fs = append(fs, fi{filepath.Join(dir, e.Name()), info.ModTime()})
			}
		} else if strings.HasSuffix(e.Name(), ".part") {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 10*time.Minute {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	sort.Slice(fs, func(a, b int) bool { return fs[a].t.After(fs[b].t) })
	for i := 15; i < len(fs); i++ {
		os.Remove(fs[i].p)
	}
}

func registerPhoneDecode(mux *http.ServeMux) {
	if !onAndroid {
		return
	}
	// 앱이 일감을 기다림 (최대 25초)
	mux.HandleFunc("/api/phone/decjob", func(w http.ResponseWriter, r *http.Request) {
		select {
		case j := <-decQueue:
			writeJSON(w, j)
		case <-time.After(25 * time.Second):
			w.WriteHeader(204)
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/api/phone/decdone", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Out, Err string }
		json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&b)
		decMu.Lock()
		j := decWait[b.Out]
		delete(decWait, b.Out)
		decMu.Unlock()
		if j != nil {
			if b.Err != "" {
				logf("폰 디코더 실패 %s: %s", filepath.Base(j.Path), b.Err)
			} else if st, err := os.Stat(b.Out); err == nil {
				logf("폰 디코더로 풀었음 %s (%.1f MB)", filepath.Base(j.Path), float64(st.Size())/1e6)
			}
			j.done <- b.Err
		}
		w.WriteHeader(204)
	})
}
