package main

// Windows와 이어지는 기능의 공통 부분: 바탕 화면 배경, 화면 보호기, 미니 창, 클립보드 그림

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------- 바탕 화면 배경 ----------

// Windows가 확실히 읽는 JPEG/PNG/BMP로 준비 (방향 정보도 그림에 반영)
func prepareWallpaper(src, dst string) error {
	ext := strings.ToLower(filepath.Ext(src))
	if (ext == ".png" || ext == ".bmp") || ((ext == ".jpg" || ext == ".jpeg") && fileOrientation(src) == 1) {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(strings.TrimSuffix(dst, filepath.Ext(dst))+ext, b, 0644)
	}
	img, err := decodeAny(src)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if hasAlpha(img) {
		img = flatten(img, imageBlack)
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(dst, filepath.Ext(dst))+".jpg", buf.Bytes(), 0644)
}

func setWallpaperFiles(paths []string, style string) error {
	var files []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			for _, it := range listFolder(p) {
				files = append(files, it.Path)
			}
		} else if isImage(p) {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return errors.New("사진이 없습니다")
	}
	if style == "" {
		style = settingStr("wallStyle")
	}
	dir := filepath.Join(appDir, "wallpaper")
	os.MkdirAll(dir, 0755)
	if len(files) == 1 {
		// 이전 배경 파일은 지우고 새 이름으로 (같은 이름이면 Windows가 예전 그림을 계속 보여 줄 때가 있음)
		old, _ := filepath.Glob(filepath.Join(dir, "wall_*"))
		for _, o := range old {
			os.Remove(o)
		}
		base := filepath.Join(dir, fmt.Sprintf("wall_%d.jpg", time.Now().Unix()))
		if err := prepareWallpaper(files[0], base); err != nil {
			return err
		}
		got, _ := filepath.Glob(filepath.Join(dir, "wall_*"))
		if len(got) == 0 {
			return errors.New("배경 파일을 만들지 못했습니다")
		}
		return setWallpaperSingle(got[0], style)
	}
	sd := filepath.Join(dir, "slides")
	os.RemoveAll(sd)
	os.MkdirAll(sd, 0755)
	n := 0
	for i, f := range files {
		if err := prepareWallpaper(f, filepath.Join(sd, fmt.Sprintf("%04d.jpg", i+1))); err == nil {
			n++
		}
	}
	if n == 0 {
		return errors.New("배경으로 쓸 수 있는 사진이 없습니다")
	}
	return setWallpaperSlideshow(sd, style, int(settingNum("wallInterval", 10)), true)
}

// ---------- 화면 보호기 ----------

var saver = struct {
	sync.Mutex
	cmd    *exec.Cmd
	active bool
	since  time.Time
}{}

func saverActive() bool {
	saver.Lock()
	defer saver.Unlock()
	return saver.active
}

func startSaver() {
	saver.Lock()
	if saver.active {
		saver.Unlock()
		return
	}
	saver.active, saver.since = true, time.Now()
	saver.Unlock()
	cmd := launchSaverWindow(appURL + "saver#/saver")
	saver.Lock()
	saver.cmd = cmd
	saver.Unlock()
	logf("화면 보호기 시작")
	// 창이 뜨지 못했거나 사용자가 닫았으면 끝냄
	go func() {
		time.Sleep(15 * time.Second)
		for saverActive() {
			if !roleConnected("saver") {
				time.Sleep(4 * time.Second)
				if !roleConnected("saver") {
					closeSaver()
					return
				}
			}
			time.Sleep(time.Second)
		}
	}()
}

func closeSaver() {
	saver.Lock()
	c := saver.cmd
	was := saver.active
	saver.cmd, saver.active = nil, false
	saver.Unlock()
	if c != nil && c.Process != nil {
		killTree(c.Process.Pid)
	}
	if was {
		logf("화면 보호기 끝")
	}
}

// 화면 보호기용 복사본(.scr)을 이 프로그램과 같게 유지
func saverScrPath() string { return filepath.Join(appDir, "MineImageViewer.scr") }

func refreshSaverCopy() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if ours, _ := screenSaverState(); !ours {
		return
	}
	es, e1 := os.Stat(exe)
	ss, e2 := os.Stat(saverScrPath())
	if e1 == nil && (e2 != nil || es.Size() != ss.Size() || es.ModTime().After(ss.ModTime())) {
		copyFile(exe, saverScrPath())
	}
}

func copyFile(a, b string) error {
	in, err := os.Open(a)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(b + ".tmp")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	out.Close()
	return os.Rename(b+".tmp", b)
}

// ---------- 미니 창 ----------

func openMini(hash string) {
	if hash == "" {
		hash = "#/mini"
	}
	if sendEvent("mini", map[string]any{"type": "nav", "hash": hash}) {
		return
	}
	launchMiniWindow(appURL + "mini" + hash)
}

func registerSystem(mux *http.ServeMux) {
	mux.HandleFunc("/api/wallpaper", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths []string
			Style string
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		if b.Style != "" {
			setSetting("wallStyle", b.Style)
		}
		if err := setWallpaperFiles(b.Paths, b.Style); err != nil {
			writeErr(w, 500, err)
			return
		}
		w.WriteHeader(204)
	})
	// 클립보드의 그림 (캡처 알림에서 열 때)
	mux.HandleFunc("/api/clip.png", func(w http.ResponseWriter, r *http.Request) {
		b, err := readClipboardImage()
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	// 슬라이드쇼 배경 음악 목록
	mux.HandleFunc("/api/music", func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("dir")
		var out []fileItem
		audio := map[string]bool{".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".oga": true, ".opus": true, ".flac": true, ".wav": true, ".weba": true}
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || len(out) >= 3000 {
				return nil
			}
			if !d.IsDir() && audio[strings.ToLower(filepath.Ext(p))] {
				out = append(out, fileItem{Name: d.Name(), Path: p})
			}
			return nil
		})
		writeJSON(w, map[string]any{"items": out})
	})
	// 기본 브라우저로 열기 (지도 등)
	mux.HandleFunc("/api/openurl", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("u")
		if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
			openURL(u)
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/mini", func(w http.ResponseWriter, r *http.Request) {
		openMini(r.URL.Query().Get("hash"))
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/mini/top", func(w http.ResponseWriter, r *http.Request) {
		setMiniTopmost(r.URL.Query().Get("on") != "0")
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/main", func(w http.ResponseWriter, r *http.Request) {
		showMain(r.URL.Query().Get("hash"))
		w.WriteHeader(204)
	})
	// 화면 보호기
	mux.HandleFunc("/api/saver/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"Active": saverActive()})
	})
	mux.HandleFunc("/api/saver/exit", func(w http.ResponseWriter, r *http.Request) {
		go closeSaver()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/saver/test", func(w http.ResponseWriter, r *http.Request) {
		go startSaver()
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/saver/photos", func(w http.ResponseWriter, r *http.Request) {
		dir := settingStr("saverFolder")
		if dir == "" {
			dir = picturesDir()
		}
		items := walkImages(dir, 3000)
		var out []fileItem
		for _, it := range items { // 아주 작은 그림(아이콘 등)은 빼기
			if it.Size > 30_000 && !rawExt["."+it.Ext] {
				out = append(out, it)
			}
		}
		writeJSON(w, map[string]any{"dir": dir, "items": out})
	})
	mux.HandleFunc("/api/sys", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				Op      string
				On      bool
				Minutes int
			}
			json.NewDecoder(r.Body).Decode(&b)
			var err error
			switch b.Op {
			case "saver":
				if b.On {
					exe, _ := os.Executable()
					if err = copyFile(exe, saverScrPath()); err == nil {
						err = enableScreenSaver(saverScrPath(), b.Minutes*60)
					}
				} else {
					err = disableScreenSaver()
				}
			case "saverSettings":
				openScreenSaverSettings()
			case "defaultApps":
				openDefaultAppsSettings()
			}
			if err != nil {
				writeErr(w, 500, err)
				return
			}
		}
		ours, timeout := screenSaverState()
		exe, _ := os.Executable()
		writeJSON(w, map[string]any{"saverOn": ours, "saverMinutes": timeout / 60, "exe": exe, "installed": strings.Contains(strings.ToLower(exe), "program files"),
			"tray": trayActive(), "version": appVersion})
	})
}
