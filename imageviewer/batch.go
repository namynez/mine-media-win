package main

// 여러 장 한꺼번에: 형식 바꾸기·크기 줄이기·해상도·사진 정보 처리

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type batchReq struct {
	Files     []string `json:"files"`
	Format    string   `json:"format"`    // jpg|png|webp|avif|bmp|gif|tiff|ico|same
	Quality   int      `json:"quality"`   // 1~100
	Resize    string   `json:"resize"`    // none|long|width|height|percent
	Value     int      `json:"value"`     // 크기 값
	NoEnlarge bool     `json:"noEnlarge"` // 작은 사진은 키우지 않음
	DPI       int      `json:"dpi"`
	Exif      string   `json:"exif"`    // keep|nogps|none
	OutMode   string   `json:"outMode"` // same|sub|folder
	OutDir    string   `json:"outDir"`
	Suffix    string   `json:"suffix"`   // 이름 뒤에 붙일 말
	Conflict  string   `json:"conflict"` // rename|overwrite|skip
}

type batchJob struct {
	ID      string   `json:"id"`
	Total   int      `json:"total"`
	Done    int32    `json:"done"`
	Failed  []string `json:"failed"`
	Skipped int32    `json:"skipped"`
	Outputs []string `json:"outputs"`
	Running bool     `json:"running"`
	Current string   `json:"current"`
	cancel  atomic.Bool
	mu      sync.Mutex
}

var batches = struct {
	sync.Mutex
	m map[string]*batchJob
	n int
}{m: map[string]*batchJob{}}

func targetSize(w, h int, r batchReq) (int, int) {
	nw, nh := w, h
	switch r.Resize {
	case "long":
		if w >= h {
			nw, nh = r.Value, h*r.Value/w
		} else {
			nw, nh = w*r.Value/h, r.Value
		}
	case "width":
		nw, nh = r.Value, h*r.Value/w
	case "height":
		nw, nh = w*r.Value/h, r.Value
	case "percent":
		nw, nh = w*r.Value/100, h*r.Value/100
	}
	if nw < 1 || nh < 1 {
		return w, h
	}
	if r.NoEnlarge && (nw > w || nh > h) {
		return w, h
	}
	return nw, nh
}

func outPathFor(src string, r batchReq, format string) string {
	dir := filepath.Dir(src)
	switch r.OutMode {
	case "sub":
		dir = filepath.Join(dir, "변환됨")
	case "folder":
		if r.OutDir != "" {
			dir = r.OutDir
		}
	}
	name := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)) + r.Suffix
	return filepath.Join(dir, name+saveFormats[format])
}

func runBatch(j *batchJob, r batchReq) {
	busy.Add(1)
	defer busy.Add(-1)
	defer func() { j.mu.Lock(); j.Running = false; j.Current = ""; j.mu.Unlock() }()
	workers := max(1, min(4, runtime.NumCPU()/2))
	ch := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for src := range ch {
				if j.cancel.Load() {
					continue
				}
				j.mu.Lock()
				j.Current = filepath.Base(src)
				j.mu.Unlock()
				out, err := batchOne(src, r)
				j.mu.Lock()
				switch {
				case err == errSkip:
					atomic.AddInt32(&j.Skipped, 1)
				case err != nil:
					j.Failed = append(j.Failed, filepath.Base(src)+": "+err.Error())
					logf("일괄 변환 실패 %s: %v", src, err)
				default:
					j.Outputs = append(j.Outputs, out)
				}
				j.mu.Unlock()
				atomic.AddInt32(&j.Done, 1)
			}
		}()
	}
	for _, f := range r.Files {
		ch <- f
	}
	close(ch)
	wg.Wait()
}

var errSkip = errors.New("skip")

func batchOne(src string, r batchReq) (string, error) {
	format := r.Format
	if format == "" || format == "same" {
		format = formatOfPath(src)
		if format == "" || format == "avif" { // RAW·HEIC 등은 JPG로
			format = "jpg"
		}
	}
	out := outPathFor(src, r, format)
	if fileExists(out) {
		switch r.Conflict {
		case "skip":
			return "", errSkip
		case "overwrite":
		default:
			out = uniquePath(out)
		}
	}
	img, err := decodeAny(src)
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	if nw, nh := targetSize(b.Dx(), b.Dy(), r); nw != b.Dx() || nh != b.Dy() {
		img = resizeImage(img, nw, nh)
	}
	q := r.Quality
	if q == 0 {
		q = int(settingNum("jpegQuality", 90))
	}
	data, err := encodeImage(img, encOpts{Format: format, Quality: q, DPI: r.DPI, Exif: r.Exif, Src: src})
	if err != nil {
		return "", err
	}
	os.MkdirAll(filepath.Dir(out), 0755)
	if err := writeAtomic(out, data); err != nil {
		return "", err
	}
	return out, nil
}

func startBatch(r batchReq) *batchJob {
	batches.Lock()
	batches.n++
	j := &batchJob{ID: fmt.Sprint(batches.n), Total: len(r.Files), Running: true, Failed: []string{}, Outputs: []string{}}
	batches.m[j.ID] = j
	batches.Unlock()
	go runBatch(j, r)
	return j
}

func registerBatch(mux *http.ServeMux) {
	mux.HandleFunc("/api/batch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b batchReq
			if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Files) == 0 {
				writeErr(w, 400, errors.New("변환할 사진을 고르세요"))
				return
			}
			if b.Format != "same" {
				if _, ok := saveFormats[b.Format]; !ok {
					writeErr(w, 400, errors.New("저장 형식을 고르세요"))
					return
				}
			}
			j := startBatch(b)
			writeJSON(w, map[string]any{"id": j.ID})
			return
		}
		batches.Lock()
		j := batches.m[r.URL.Query().Get("id")]
		batches.Unlock()
		if j == nil {
			writeErr(w, 404, errors.New("작업이 없습니다"))
			return
		}
		if r.URL.Query().Get("cancel") == "1" {
			j.cancel.Store(true)
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		writeJSON(w, map[string]any{"id": j.ID, "total": j.Total, "done": atomic.LoadInt32(&j.Done), "failed": j.Failed,
			"skipped": atomic.LoadInt32(&j.Skipped), "outputs": j.Outputs, "running": j.Running, "current": j.Current})
	})
}

// 탐색기 오른쪽 클릭 '빠른 변환': 창 없이 바로 처리하고 알림으로 알려 줌
func quickConvert(c command) {
	var files []string
	for _, p := range c.Paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			for _, it := range listFolder(p) {
				files = append(files, it.Path)
			}
		} else if isImage(p) {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return
	}
	r := batchReq{Files: files, Exif: settingStr("keepExif"), Conflict: "rename", OutMode: "same"}
	label := ""
	switch c.Action {
	case "convert":
		r.Format = c.Arg
		if _, ok := saveFormats[r.Format]; !ok {
			r.Format = "jpg"
		}
		r.Quality = int(settingNum("jpegQuality", 90))
		if r.Format == "webp" {
			r.Quality = int(settingNum("webpQuality", 85))
		}
		label = strings.ToUpper(r.Format) + "로 저장"
	case "shrink":
		v := 1920
		fmt.Sscan(c.Arg, &v)
		if v < 64 {
			v = 1920
		}
		r.Format, r.Resize, r.Value, r.NoEnlarge = "same", "long", v, true
		r.Suffix = fmt.Sprintf("_%d", v)
		r.Quality = int(settingNum("jpegQuality", 90))
		label = fmt.Sprintf("긴 쪽 %dpx로 줄이기", v)
	}
	j := startBatch(r)
	for {
		time.Sleep(300 * time.Millisecond)
		j.mu.Lock()
		run := j.Running
		j.mu.Unlock()
		if !run {
			break
		}
	}
	j.mu.Lock()
	ok, fail := len(j.Outputs), len(j.Failed)
	var first string
	if ok > 0 {
		first = j.Outputs[0]
	}
	j.mu.Unlock()
	msg := fmt.Sprintf("%d장 완료", ok)
	if fail > 0 {
		msg += fmt.Sprintf(", %d장 실패", fail)
	}
	if ok == 1 {
		msg = filepath.Base(first) + " 만들었습니다"
	}
	notifyAction(label, msg, func() {
		if first != "" {
			revealFile(first)
		}
	})
}
