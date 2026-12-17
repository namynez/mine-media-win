package main

// 내 동영상: 진행 막대에 마우스를 올리면 보이는 구간 미리보기(스토리보드)
// ffmpeg로 일정 간격의 장면을 작은 그림으로 뽑아 10x10 한 장(시트)에 모아 둔다.
// 긴 영상은 키프레임만 풀어서(빠름) 만들고, 처음 열 때 뒤에서 한 번 만들어 캐시에 보관한다.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	lvSBCols  = 10
	lvSBRows  = 10
	lvSBWidth = 160
	lvSBMax   = 300 // 최대 장면 수 (시트 3장)
)

type lvSBInfo struct {
	W, H, Cols, Rows, Count int
	Interval                float64
	Sheets                  int
}

var lvSB = struct {
	sync.Mutex
	busy map[string]bool
	fail map[string]string
}{busy: map[string]bool{}, fail: map[string]string{}}

var lvSBSem = make(chan struct{}, 1)

// 파일이 바뀌면(크기·수정 시각) 새로 만들도록 키에 넣음
func lvSBKey(it *LVItem) string {
	return strings.TrimPrefix(it.ID, "lv:") + "_" + strconv.FormatInt(it.Size, 36) + strconv.FormatInt(it.Mtime, 36)
}

func lvSBDir(it *LVItem) string { return filepath.Join(lvCacheDir(), "sb", lvSBKey(it)) }

func lvSBRead(it *LVItem) *lvSBInfo {
	b, err := os.ReadFile(filepath.Join(lvSBDir(it), "sb.json"))
	if err != nil {
		return nil
	}
	var in lvSBInfo
	if json.Unmarshal(b, &in) != nil || in.Sheets == 0 {
		return nil
	}
	return &in
}

// 뒤에서 만들기 시작 (이미 만드는 중이면 그대로)
func lvSBKick(it *LVItem) {
	key := lvSBKey(it)
	lvSB.Lock()
	if lvSB.busy[key] || lvSB.fail[key] != "" {
		lvSB.Unlock()
		return
	}
	lvSB.busy[key] = true
	lvSB.Unlock()
	go func() {
		err := lvSBMake(it)
		lvSB.Lock()
		delete(lvSB.busy, key)
		if err != nil {
			lvSB.fail[key] = err.Error()
			logf("구간 미리보기 실패 %s: %v", it.Name, err)
		}
		lvSB.Unlock()
	}()
}

func lvSBMake(it *LVItem) error {
	ff := ffBin("ffmpeg")
	if ff == "" {
		return errors.New("도구 없음")
	}
	if it.Dur <= 0 || it.W <= 0 {
		return errors.New("영상 정보 없음")
	}
	lvSBSem <- struct{}{}
	defer func() { <-lvSBSem }()
	if lvSBRead(it) != nil {
		return nil
	}
	dir := lvSBDir(it)
	// 예전 캐시(같은 파일의 이전 버전) 정리
	if olds, _ := filepath.Glob(filepath.Join(lvCacheDir(), "sb", strings.TrimPrefix(it.ID, "lv:")+"_*")); len(olds) > 0 {
		for _, o := range olds {
			if o != dir {
				os.RemoveAll(o)
			}
		}
	}
	tmp := dir + ".tmp"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0755); err != nil {
		return err
	}
	// 간격: 2초부터, 장면이 lvSBMax를 넘지 않게
	iv := 2.0
	if it.Dur/iv > lvSBMax {
		iv = math.Ceil(it.Dur / lvSBMax)
	}
	count := int(math.Floor(it.Dur/iv)) + 1
	if count > lvSBMax {
		count = lvSBMax
	}
	vf := fmt.Sprintf("fps=1/%g:round=down,scale=%d:trunc(ow/dar/2)*2,tile=%dx%d", iv, lvSBWidth, lvSBCols, lvSBRows)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	if it.Dur > 300 {
		args = append(args, "-skip_frame", "nokey") // 긴 영상: 키프레임만 (훨씬 빠름)
	}
	args = append(args, "-threads", "2", "-i", it.Path, "-map", "0:v:0", "-an", "-sn", "-dn",
		"-vf", vf, "-fps_mode", "vfr", "-q:v", "6", "-start_number", "0", filepath.Join(tmp, "%d.jpg"))
	to := 10*time.Minute + time.Duration(it.Dur/20)*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), to)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindowLow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.RemoveAll(tmp)
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		return fmt.Errorf("%v %s", err, msg)
	}
	sheets := 0
	for ; ; sheets++ {
		if _, err := os.Stat(filepath.Join(tmp, strconv.Itoa(sheets)+".jpg")); err != nil {
			break
		}
	}
	if sheets == 0 {
		os.RemoveAll(tmp)
		return errors.New("장면 없음")
	}
	f, err := os.Open(filepath.Join(tmp, "0.jpg"))
	if err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if c := sheets * lvSBCols * lvSBRows; count > c {
		count = c
	}
	in := lvSBInfo{W: cfg.Width / lvSBCols, H: cfg.Height / lvSBRows, Cols: lvSBCols, Rows: lvSBRows, Count: count, Interval: iv, Sheets: sheets}
	b, _ := json.Marshal(in)
	if err := os.WriteFile(filepath.Join(tmp, "sb.json"), b, 0644); err != nil {
		return err
	}
	os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

func registerLVStoryboard(mux *http.ServeMux) {
	// GET /api/local/storyboard?id=lv:… → 준비됐으면 유튜브와 같은 모양 {levels:[…]}, 아니면 {pending:true}
	mux.HandleFunc("/api/local/storyboard", func(w http.ResponseWriter, r *http.Request) {
		it := lvGet(r.URL.Query().Get("id"))
		if it == nil {
			writeErr(w, 404, errors.New("목록에 없는 파일입니다"))
			return
		}
		if in := lvSBRead(it); in != nil {
			id := strings.TrimPrefix(it.ID, "lv:")
			urls := make([]string, in.Sheets)
			for i := range urls {
				urls[i] = fmt.Sprintf("/lv/sb/%s/%s/%d.jpg", id, lvSBKey(it), i)
			}
			writeJSON(w, map[string]any{"levels": []map[string]any{{"w": in.W, "h": in.H, "cols": in.Cols, "rows": in.Rows,
				"count": in.Count, "interval": in.Interval, "urls": urls}}})
			return
		}
		lvSB.Lock()
		fail := lvSB.fail[lvSBKey(it)]
		lvSB.Unlock()
		if fail != "" {
			writeJSON(w, map[string]any{"levels": []any{}, "error": fail})
			return
		}
		if ffBin("ffmpeg") == "" || !it.Probed {
			writeJSON(w, map[string]any{"pending": true})
			return
		}
		lvSBKick(it)
		writeJSON(w, map[string]any{"pending": true})
	})
	// /lv/sb/<id>/<key>/<n>.jpg
	mux.HandleFunc("/lv/sb/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/lv/sb/"), "/")
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		it := lvGet("lv:" + parts[0])
		if it == nil || lvSBKey(it) != parts[1] {
			http.NotFound(w, r)
			return
		}
		n, err := strconv.Atoi(strings.TrimSuffix(parts[2], ".jpg"))
		if err != nil || n < 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=604800, immutable")
		http.ServeFile(w, r, filepath.Join(lvSBDir(it), strconv.Itoa(n)+".jpg"))
	})
}
