package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 브라우저(Edge)가 그대로 그릴 수 있는 형식
var browserExt = map[string]bool{".jpg": true, ".jpeg": true, ".jpe": true, ".jfif": true, ".pjpeg": true, ".pjp": true,
	".png": true, ".apng": true, ".gif": true, ".webp": true, ".avif": true, ".bmp": true, ".dib": true, ".ico": true, ".cur": true, ".svg": true}

// Go로 바로 풀 수 있는 형식(브라우저 형식 제외)
var goExt = map[string]bool{".tif": true, ".tiff": true}

// 카메라 RAW
var rawExt = map[string]bool{".cr2": true, ".cr3": true, ".crw": true, ".nef": true, ".nrw": true, ".arw": true, ".srf": true, ".sr2": true,
	".dng": true, ".orf": true, ".rw2": true, ".raf": true, ".pef": true, ".srw": true, ".x3f": true, ".3fr": true, ".erf": true,
	".kdc": true, ".mrw": true, ".rwl": true, ".iiq": true, ".mef": true, ".mos": true}

// Windows 코덱(WIC)으로 여는 형식
var wicExt = map[string]bool{".heic": true, ".heif": true, ".hif": true, ".jxr": true, ".wdp": true, ".hdp": true}

// ffmpeg로 여는 형식
var ffExt = map[string]bool{".psd": true, ".tga": true, ".qoi": true, ".jxl": true, ".exr": true, ".dds": true, ".pcx": true,
	".jp2": true, ".j2k": true, ".sgi": true, ".ras": true, ".pbm": true, ".pgm": true, ".ppm": true, ".pnm": true, ".hdr": true}

func isImageExt(ext string) bool {
	ext = strings.ToLower(ext)
	return browserExt[ext] || goExt[ext] || rawExt[ext] || wicExt[ext] || ffExt[ext]
}

func isImage(p string) bool { return isImageExt(filepath.Ext(p)) }

type fileItem struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	Ext   string `json:"ext"`
}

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

func statItem(p string) (fileItem, bool) {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return fileItem{}, false
	}
	return fileItem{Name: filepath.Base(p), Path: p, Size: st.Size(), Mtime: st.ModTime().UnixMilli(), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")}, true
}

func listFolder(dir string) []fileItem {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []fileItem
	for _, e := range ents {
		if e.IsDir() || !isImage(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || isHiddenEntry(info) {
			continue
		}
		out = append(out, fileItem{Name: e.Name(), Path: filepath.Join(dir, e.Name()), Size: info.Size(), Mtime: info.ModTime().UnixMilli(),
			Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(e.Name())), ".")})
	}
	return out
}

func sortItems(items []fileItem, by string, desc bool) {
	less := func(a, b fileItem) bool { return naturalLess(a.Name, b.Name) }
	switch by {
	case "date":
		less = func(a, b fileItem) bool {
			if a.Mtime != b.Mtime {
				return a.Mtime < b.Mtime
			}
			return naturalLess(a.Name, b.Name)
		}
	case "size":
		less = func(a, b fileItem) bool {
			if a.Size != b.Size {
				return a.Size < b.Size
			}
			return naturalLess(a.Name, b.Name)
		}
	case "type":
		less = func(a, b fileItem) bool {
			if a.Ext != b.Ext {
				return a.Ext < b.Ext
			}
			return naturalLess(a.Name, b.Name)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if desc {
			return less(items[j], items[i])
		}
		return less(items[i], items[j])
	})
}

// 폴더 안 하위 폴더까지 (슬라이드쇼·화면 보호기용)
func walkImages(root string, limit int) []fileItem {
	var out []fileItem
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "$")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isImage(p) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			out = append(out, fileItem{Name: d.Name(), Path: p, Size: info.Size(), Mtime: info.ModTime().UnixMilli(), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")})
		}
		if limit > 0 && len(out) >= limit {
			return errors.New("enough")
		}
		return nil
	})
	return out
}

func addRecent(dir string) {
	settings.Lock()
	var r []any
	if old, ok := settings.m["recent"].([]any); ok {
		r = old
	}
	nr := []any{dir}
	for _, x := range r {
		if s, _ := x.(string); s != "" && !strings.EqualFold(s, dir) && len(nr) < 12 {
			nr = append(nr, s)
		}
	}
	settings.m["recent"] = nr
	settings.Unlock()
	saveSettingsNow()
}

func registerFiles(mux *http.ServeMux) {
	// 폴더(또는 여러 장 목록)의 사진 목록
	mux.HandleFunc("/api/folder", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p := q.Get("path")
		var items []fileItem
		dir := ""
		if id := q.Get("list"); id != "" {
			for _, x := range getSessionList(id) {
				if st, err := os.Stat(x); err == nil && st.IsDir() {
					items = append(items, walkImages(x, 5000)...)
				} else if it, ok := statItem(x); ok && isImage(x) {
					items = append(items, it)
				}
			}
			if len(items) > 0 {
				dir = filepath.Dir(items[0].Path)
			}
		} else if p != "" {
			st, err := os.Stat(p)
			if err != nil {
				writeErr(w, 404, errors.New("파일을 찾을 수 없습니다"))
				return
			}
			if st.IsDir() {
				dir = p
				if q.Get("deep") == "1" {
					items = walkImages(p, 5000)
				} else {
					items = listFolder(p)
				}
				p = ""
			} else {
				dir = filepath.Dir(p)
				items = listFolder(dir)
			}
			addRecent(dir)
		}
		by, desc := q.Get("sort"), q.Get("desc") == "1"
		if by == "" {
			by = settingStr("sort")
			desc = settingBool("sortDesc")
		}
		if q.Get("list") == "" || by != "name" {
			sortItems(items, by, desc)
		}
		idx := 0
		for i, it := range items {
			if p != "" && strings.EqualFold(it.Path, p) {
				idx = i
				break
			}
		}
		// 목록에 없는 파일을 직접 열었으면(숨김 등) 맨 앞에 넣음
		if p != "" && (len(items) == 0 || !strings.EqualFold(items[idx].Path, p)) {
			if it, ok := statItem(p); ok {
				items = append([]fileItem{it}, items...)
				idx = 0
			}
		}
		writeJSON(w, map[string]any{"dir": dir, "items": items, "index": idx})
	})
	// 원본 파일 그대로 (음악 파일 포함)
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		if strings.EqualFold(filepath.Ext(p), ".svg") {
			// SVG 안의 스크립트가 돌지 않게
			w.Header().Set("Content-Security-Policy", "script-src 'none'")
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/api/file/op", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Op, Path, Name string }
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Path == "" {
			http.Error(w, "bad", 400)
			return
		}
		switch b.Op {
		case "trash":
			if err := recycleFile(b.Path); err != nil {
				writeErr(w, 500, err)
				return
			}
			dropThumb(b.Path)
		case "reveal":
			revealFile(b.Path)
		case "rename":
			name := strings.TrimSpace(b.Name)
			if name == "" || strings.ContainsAny(name, `\/:*?"<>|`) {
				writeErr(w, 400, errors.New(`파일 이름에 \ / : * ? " < > | 는 쓸 수 없습니다`))
				return
			}
			if filepath.Ext(name) == "" {
				name += filepath.Ext(b.Path)
			}
			np := filepath.Join(filepath.Dir(b.Path), name)
			if !strings.EqualFold(np, b.Path) && fileExists(np) {
				writeErr(w, 409, errors.New("같은 이름의 파일이 이미 있습니다"))
				return
			}
			if err := os.Rename(b.Path, np); err != nil {
				writeErr(w, 500, err)
				return
			}
			dropThumb(b.Path)
			writeJSON(w, map[string]any{"path": np})
			return
		case "openwith":
			openWithDialog(b.Path)
		}
		w.WriteHeader(204)
	})
	// Windows 파일 열기 창
	mux.HandleFunc("/api/pick", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("kind") {
		case "folder":
			p, ok := pickFolder(r.URL.Query().Get("title"), r.URL.Query().Get("initial"))
			writeJSON(w, map[string]any{"path": p, "ok": ok})
		case "save":
			p, ok := pickSaveFile(r.URL.Query().Get("initial"), r.URL.Query().Get("ext"))
			writeJSON(w, map[string]any{"path": p, "ok": ok})
		default:
			writeJSON(w, map[string]any{"paths": pickImageFiles(r.URL.Query().Get("initial"))})
		}
	})
	// 끌어다 놓은 파일의 실제 위치 찾기 (이름·크기로, 최근 폴더와 자주 쓰는 폴더에서)
	mux.HandleFunc("/api/locate", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Files []struct {
				Name  string
				Size  int64
				Mtime int64
			}
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		out := make([]string, len(b.Files))
		want := map[string][]int{}
		for i, f := range b.Files {
			want[strings.ToLower(f.Name)] = append(want[strings.ToLower(f.Name)], i)
		}
		left := len(b.Files)
		deadline := time.Now().Add(4 * time.Second)
		check := func(p string, st os.FileInfo) {
			for _, i := range want[strings.ToLower(st.Name())] {
				if out[i] == "" && st.Size() == b.Files[i].Size {
					out[i] = p
					left--
				}
			}
		}
		var roots []string
		settings.Lock()
		if rec, ok := settings.m["recent"].([]any); ok {
			for _, x := range rec {
				if s, _ := x.(string); s != "" {
					roots = append(roots, s)
				}
			}
		}
		settings.Unlock()
		home, _ := os.UserHomeDir()
		for _, d := range []string{"Desktop", "Downloads", "Pictures", "Documents", "Videos", filepath.Join("OneDrive", "Desktop"), filepath.Join("OneDrive", "Pictures"), filepath.Join("OneDrive", "Documents"), filepath.Join("OneDrive", "바탕 화면"), "바탕 화면", "사진"} {
			roots = append(roots, filepath.Join(home, d))
		}
		seen := map[string]bool{}
		for depth := 0; depth <= 4 && left > 0 && time.Now().Before(deadline); depth++ {
			for _, root := range roots {
				if left == 0 || time.Now().After(deadline) {
					break
				}
				var walk func(dir string, d int)
				walk = func(dir string, d int) {
					if left == 0 || time.Now().After(deadline) {
						return
					}
					ents, err := os.ReadDir(dir)
					if err != nil {
						return
					}
					for _, e := range ents {
						p := filepath.Join(dir, e.Name())
						if e.IsDir() {
							if d < depth && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") && !strings.EqualFold(e.Name(), "AppData") && !strings.EqualFold(e.Name(), "node_modules") {
								walk(p, d+1)
							}
							continue
						}
						if d != depth || seen[p] {
							continue
						}
						if _, ok := want[strings.ToLower(e.Name())]; ok {
							seen[p] = true
							if st, err := e.Info(); err == nil {
								check(p, st)
							}
						}
					}
				}
				walk(root, 0)
			}
		}
		writeJSON(w, map[string]any{"paths": out})
	})
	mux.HandleFunc("/api/exists", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"exists": fileExists(r.URL.Query().Get("path"))})
	})
	mux.HandleFunc("/api/drives", func(w http.ResponseWriter, r *http.Request) {
		home, _ := os.UserHomeDir()
		pics := picturesDir()
		writeJSON(w, map[string]any{"home": home, "pictures": pics})
	})
}

func picturesDir() string {
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.Join(home, "Pictures"), filepath.Join(home, "OneDrive", "Pictures"), filepath.Join(home, "사진")} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return home
}
