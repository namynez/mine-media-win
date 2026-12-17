package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// ffmpeg: PSD·TGA·JPEG XL·AVIF 등 일부 형식을 열고 저장할 때만 씀.
// TubeDeck이 이미 받아 둔 것이 있으면 그것을 같이 쓰고, 없으면 처음 필요할 때 받는다.

var ffTool = struct {
	sync.Mutex
	busy   bool
	status string
	err    string
}{}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func ffmpegBin() string {
	for _, p := range []string{
		filepath.Join(appDir, "tools", exeName("ffmpeg")),
		filepath.Join(filepath.Dir(appDir), "TubeDeck", "tools", exeName("ffmpeg")),
	} {
		if fileExists(p) {
			return p
		}
	}
	if runtime.GOOS != "windows" {
		if lp, err := exec.LookPath("ffmpeg"); err == nil {
			return lp
		}
	}
	return ""
}

func ffStatus() map[string]any {
	ffTool.Lock()
	defer ffTool.Unlock()
	return map[string]any{"ready": ffmpegBin() != "", "busy": ffTool.busy, "status": ffTool.status, "error": ffTool.err}
}

// 없으면 받아 옴 (이미 받는 중이면 끝날 때까지 기다림)
func ensureFFmpeg() string {
	if p := ffmpegBin(); p != "" {
		return p
	}
	ffTool.Lock()
	if ffTool.busy {
		ffTool.Unlock()
		for i := 0; i < 900; i++ {
			time.Sleep(time.Second)
			ffTool.Lock()
			b := ffTool.busy
			ffTool.Unlock()
			if !b {
				break
			}
		}
		return ffmpegBin()
	}
	ffTool.busy, ffTool.err, ffTool.status = true, "", "변환 도구(ffmpeg) 준비 중…"
	ffTool.Unlock()
	busy.Add(1)
	defer busy.Add(-1)
	err := func() error {
		if runtime.GOOS != "windows" {
			return fmt.Errorf("이 환경에서는 받을 수 없습니다")
		}
		os.MkdirAll(filepath.Join(appDir, "tools"), 0755)
		zp := filepath.Join(appDir, "tools", "ffmpeg.zip")
		if err := download("https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip", zp); err != nil {
			return err
		}
		defer os.Remove(zp)
		ffTool.Lock()
		ffTool.status = "변환 도구 푸는 중…"
		ffTool.Unlock()
		return extractFromZip(zp, exeName("ffmpeg"), filepath.Join(appDir, "tools", exeName("ffmpeg")))
	}()
	ffTool.Lock()
	ffTool.busy, ffTool.status = false, ""
	if err != nil {
		ffTool.err = "변환 도구(ffmpeg)를 받지 못했습니다: " + err.Error()
	}
	ffTool.Unlock()
	logf("ffmpeg 받기: %v", err)
	return ffmpegBin()
}

func download(url, dest string) error {
	tmp := dest + ".download"
	client := &http.Client{Timeout: 20 * time.Minute}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", appName)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 256<<10)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			done += int64(n)
			if time.Since(last) > 300*time.Millisecond {
				last = time.Now()
				ffTool.Lock()
				if total > 0 {
					ffTool.status = fmt.Sprintf("변환 도구(ffmpeg) 받는 중… %d%% (%.0f / %.0f MB)", done*100/total, float64(done)/1e6, float64(total)/1e6)
				} else {
					ffTool.status = fmt.Sprintf("변환 도구(ffmpeg) 받는 중… %.0f MB", float64(done)/1e6)
				}
				ffTool.Unlock()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	f.Close()
	return os.Rename(tmp, dest)
}

func extractFromZip(zipPath, name, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if filepath.Base(f.Name) == name {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			out, err := os.OpenFile(dest+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, rc)
			out.Close()
			if err != nil {
				return err
			}
			return os.Rename(dest+".tmp", dest)
		}
	}
	return fmt.Errorf("%s 없음", name)
}

// ffmpeg 한 번 실행 (출력은 파일로)
func runFF(timeout time.Duration, args ...string) error {
	ff := ensureFFmpeg()
	if ff == "" {
		ffTool.Lock()
		e := ffTool.err
		ffTool.Unlock()
		if e == "" {
			e = "변환 도구(ffmpeg)가 없습니다"
		}
		return fmt.Errorf("%s", e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		return fmt.Errorf("%v %s", err, msg)
	}
	return nil
}
