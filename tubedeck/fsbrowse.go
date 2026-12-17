package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 앱 안에서 폴더를 고르기 위한 목록 (폴더 이름만 보여 줌)
func registerFSHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimSpace(r.URL.Query().Get("path"))
		if p == "" {
			home, _ := os.UserHomeDir()
			var places []map[string]string
			known := userPlaces() // Windows: 실제 위치 (OneDrive로 옮긴 바탕 화면·문서도)
			if len(known) == 0 {
				for _, pl := range [][2]string{{"바탕 화면", "Desktop"}, {"다운로드", "Downloads"}, {"동영상", "Videos"}, {"문서", "Documents"}, {"사진", "Pictures"}} {
					known = append(known, [2]string{pl[0], filepath.Join(home, pl[1])})
				}
			}
			for _, pl := range known {
				if st, err := os.Stat(pl[1]); err == nil && st.IsDir() {
					places = append(places, map[string]string{"name": pl[0], "path": pl[1]})
				}
			}
			writeJSON(w, map[string]any{"drives": listDrives(), "places": places})
			return
		}
		if !filepath.IsAbs(p) {
			writeErr(w, 400, errors.New("폴더 경로가 올바르지 않습니다"))
			return
		}
		p = filepath.Clean(p)
		// 끊긴 네트워크 폴더 등은 한참 멈출 수 있어 8초까지만 기다림
		type rd struct {
			ents []os.DirEntry
			err  error
		}
		ch := make(chan rd, 1)
		go func() { e, err := os.ReadDir(p); ch <- rd{e, err} }()
		var ents []os.DirEntry
		select {
		case x := <-ch:
			if x.err != nil && len(x.ents) == 0 {
				writeErr(w, 400, errors.New("이 폴더를 열 수 없습니다"))
				return
			}
			ents = x.ents
		case <-time.After(8 * time.Second):
			writeErr(w, 504, errors.New("이 폴더가 응답하지 않습니다 (끊긴 네트워크 드라이브일 수 있어요)"))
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
		fc := make(chan uint64, 1)
		go func() { fc <- diskFree(p) }()
		var free uint64
		select {
		case free = <-fc:
		case <-time.After(1500 * time.Millisecond):
		}
		writeJSON(w, map[string]any{"path": p, "parent": parent, "dirs": dirs, "free": free})
	})
	mux.HandleFunc("/api/fs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ Path, Name string }
		json.NewDecoder(r.Body).Decode(&b)
		name := safeName(b.Name)
		if !filepath.IsAbs(b.Path) || name == "" || name == "." || name == ".." {
			writeErr(w, 400, errors.New("폴더 이름이 올바르지 않습니다"))
			return
		}
		d := filepath.Join(filepath.Clean(b.Path), name)
		if err := os.Mkdir(d, 0755); err != nil && !os.IsExist(err) {
			writeErr(w, 400, errors.New("폴더를 만들 수 없습니다"))
			return
		}
		writeJSON(w, map[string]any{"path": d})
	})
}
