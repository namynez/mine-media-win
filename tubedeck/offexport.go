package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ---------------- 오프라인 저장본 내보내기 (PC) ----------------
// 보관한 mp4를 고른 폴더로 복사하고, 파일 이름은 영상 제목으로.

var (
	exportedMu sync.Mutex
	exported   = map[string]bool{} // 이번 실행에서 내보낸 파일 (탐색기로 보여 주기 허용 목록)
)

var winReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true}

// 윈도우 파일 이름으로 쓸 수 있게 (쓸 수 없는 글자는 비슷한 글자로, 너무 길면 자름)
func safeFileName(title, fallback string) string {
	rep := map[rune]rune{'\\': '＼', '/': '／', ':': '：', '*': '＊', '?': '？', '"': '＂', '<': '＜', '>': '＞', '|': '｜'}
	var b strings.Builder
	for _, r := range title {
		if x, ok := rep[r]; ok {
			b.WriteRune(x)
		} else if unicode.IsControl(r) || r == 0x200b || r == 0xfeff {
			continue
		} else if unicode.IsSpace(r) {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	if rs := []rune(s); len(rs) > 120 { // 경로가 너무 길어지지 않게
		s = strings.TrimSpace(string(rs[:120]))
	}
	s = strings.TrimRight(s, ". ")
	if s == "" {
		s = fallback
	}
	if winReserved[strings.ToUpper(s)] {
		s = "_" + s
	}
	return s
}

func uniquePath(dir, base, ext string) string {
	p := filepath.Join(dir, base+ext)
	for i := 2; fileExists(p); i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
	return p
}

func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	now := time.Now()
	os.Chtimes(tmp, now, now)
	return os.Rename(tmp, dst)
}

func registerOfflineExport(mux *http.ServeMux) {
	mux.HandleFunc("/api/offline/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ ID, Dir string }
		if json.NewDecoder(r.Body).Decode(&b) != nil || !validID(b.ID) {
			http.Error(w, "bad", 400)
			return
		}
		dir := filepath.Clean(strings.TrimSpace(b.Dir))
		if b.Dir == "" || !filepath.IsAbs(dir) {
			writeErr(w, 400, errors.New("내보낼 폴더를 골라 주세요"))
			return
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			writeErr(w, 400, errors.New("폴더를 찾을 수 없습니다"))
			return
		}
		oi := offlineInfo(b.ID)
		src := offFile(b.ID)
		if oi == nil || oi.Status != "done" || !fileExists(src) {
			writeErr(w, 404, errors.New("내보낼 수 있는 저장본이 없습니다 (안드로이드 저장본은 내보낼 수 없어요)"))
			return
		}
		dst := uniquePath(dir, safeFileName(oi.Title, b.ID), ".mp4")
		if err := copyFileTo(src, dst); err != nil {
			writeErr(w, 500, fmt.Errorf("내보내지 못했습니다: %v", err))
			return
		}
		exportedMu.Lock()
		exported[strings.ToLower(dst)] = true
		exportedMu.Unlock()
		libMu.Lock()
		lib.Settings["offExportDir"] = dir
		libMu.Unlock()
		saveLibraryLater()
		writeJSON(w, map[string]any{"path": dst, "name": filepath.Base(dst)})
	})
	// 내보낸 파일을 탐색기에서 보여 줌 (방금 내보낸 파일만)
	mux.HandleFunc("/api/offline/reveal", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Path string }
		json.NewDecoder(r.Body).Decode(&b)
		exportedMu.Lock()
		ok := exported[strings.ToLower(filepath.Clean(b.Path))]
		exportedMu.Unlock()
		if !ok || !fileExists(b.Path) {
			http.Error(w, "not found", 404)
			return
		}
		revealFile(b.Path)
		w.WriteHeader(204)
	})
}
