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
	"strings"
	"sync"
	"time"
)

// ---------------- 도구 준비 (yt-dlp, deno) ----------------

type Tools struct {
	mu      sync.RWMutex
	Ready   bool
	Status  string
	Err     string
	Version string
}

var tools Tools

func setStatus(s string) {
	tools.mu.Lock()
	tools.Status = s
	tools.mu.Unlock()
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func ytdlpPath() string { return filepath.Join(appDir, "tools", exeName("yt-dlp")) }
func denoPath() string  { return filepath.Join(appDir, "tools", exeName("deno")) }

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Size() > 0
}

func download(url, dest, label string) error {
	tmp := dest + ".download"
	client := &http.Client{Timeout: 15 * time.Minute}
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
				if total > 0 {
					setStatus(fmt.Sprintf("%s 내려받는 중… %d%% (%.1f / %.1f MB)", label, done*100/total, float64(done)/1e6, float64(total)/1e6))
				} else {
					setStatus(fmt.Sprintf("%s 내려받는 중… %.1f MB", label, float64(done)/1e6))
				}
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
	os.Remove(dest)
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
			out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, rc)
			out.Close()
			return err
		}
	}
	return fmt.Errorf("%s not found in zip", name)
}

func ensureTools() {
	os.MkdirAll(filepath.Join(appDir, "tools"), 0755)

	ytURL := "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"
	denoZip := "deno-x86_64-pc-windows-msvc.zip"
	if runtime.GOOS == "linux" {
		ytURL = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux"
		denoZip = "deno-x86_64-unknown-linux-gnu.zip"
	}

	yp := ytdlpPath()
	// 음악 플레이어(KpopChartPlayer)가 이미 받아 둔 도구가 있으면 복사해서 바로 사용
	if !fileExists(yp) {
		other := filepath.Join(filepath.Dir(appDir), "KpopChartPlayer", "tools")
		if fileExists(filepath.Join(other, exeName("yt-dlp"))) {
			setStatus("도구 준비 중…")
			copyFile(filepath.Join(other, exeName("yt-dlp")), yp)
			copyFile(filepath.Join(other, exeName("deno")), denoPath())
			os.Chmod(yp, 0755)
			os.Chmod(denoPath(), 0755)
		}
	}
	if !fileExists(yp) {
		if err := download(ytURL, yp, "yt-dlp"); err != nil {
			tools.mu.Lock()
			tools.Err = "yt-dlp 내려받기 실패: " + err.Error() + " (인터넷 연결을 확인하고 다시 실행해 주세요)"
			tools.mu.Unlock()
			logf("yt-dlp download failed: %v", err)
			return
		}
		os.Chmod(yp, 0755)
		touchStamp()
	} else if stampOlderThan(24 * time.Hour) {
		setStatus("yt-dlp 최신 버전 확인 중…")
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		out, err := ytCmd(ctx, "-U").CombinedOutput()
		cancel()
		logf("yt-dlp -U: %v %s", err, strings.TrimSpace(string(out)))
		touchStamp()
	}

	// deno: yt-dlp가 유튜브 서명 해석에 쓰는 자바스크립트 런타임 (없어도 동작은 시도)
	dp := denoPath()
	if !fileExists(dp) {
		zp := dp + ".zip"
		if err := download("https://github.com/denoland/deno/releases/latest/download/"+denoZip, zp, "deno(보조 엔진)"); err == nil {
			if err := extractFromZip(zp, exeName("deno"), dp); err != nil {
				logf("deno extract failed: %v", err)
			}
			os.Remove(zp)
		} else {
			logf("deno download failed: %v", err)
		}
	}

	ver := ytVersion()
	tools.mu.Lock()
	tools.Ready = true
	tools.Status = "준비 완료"
	tools.Version = ver
	tools.mu.Unlock()
}

func ytVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := ytCmd(ctx, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// 설정 화면의 [업데이트] 버튼
func updateTools() {
	tools.mu.RLock()
	ready := tools.Ready
	tools.mu.RUnlock()
	if !ready {
		return
	}
	setStatus("yt-dlp 업데이트 확인 중…")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	out, err := ytCmd(ctx, "-U").CombinedOutput()
	cancel()
	logf("yt-dlp -U: %v %s", err, strings.TrimSpace(string(out)))
	touchStamp()
	ver := ytVersion()
	tools.mu.Lock()
	tools.Version = ver
	tools.Status = "준비 완료"
	tools.mu.Unlock()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".copy"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	os.Remove(dst)
	return os.Rename(tmp, dst)
}

func stampPath() string { return filepath.Join(appDir, "tools", "last-update-check") }
func touchStamp()       { os.WriteFile(stampPath(), []byte(time.Now().Format(time.RFC3339)), 0644) }
func stampOlderThan(d time.Duration) bool {
	st, err := os.Stat(stampPath())
	return err != nil || time.Since(st.ModTime()) > d
}

func ytCmd(ctx context.Context, args ...string) *exec.Cmd {
	base := []string{"--ignore-config", "--no-warnings", "--encoding", "utf-8"}
	cmd := exec.CommandContext(ctx, ytdlpPath(), append(base, args...)...)
	env := os.Environ()
	// deno가 있는 폴더를 PATH 맨 앞에 두면 yt-dlp가 자동으로 찾아 씀
	env = append(env, "PATH="+filepath.Join(appDir, "tools")+string(os.PathListSeparator)+os.Getenv("PATH"))
	env = append(env, "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	cmd.Env = env
	hideWindow(cmd)
	return cmd
}
