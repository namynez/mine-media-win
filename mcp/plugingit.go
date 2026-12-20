package main

// 플러그인 GitHub 동기화 (12-20 사용자: "만들어지는 플러그인은 깃허브에 올려 두고 다른 PC 에 설치할 때 함께 설치")
//   이 PC 의 Git(사용자의 GitHub 로그인)으로 저장소 namynez/mine-media-win 의 plugins/ 만 받아 둔 사본:
//   %LOCALAPPDATA%\MineMedia\plugins-git (sparse, 얕게). 플러그인 찾는 순서: 이 PC 것 → GitHub 사본 → 설치 폴더.
//   plugin_save 하면 올림(share), MCP 가 켜질 때마다 받음(pull, 로그인 창을 띄우지 않게). 처음 연결(plugin_sync setup)은 사용자가 시킬 때만(로그인 창).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var pluginRepo = "https://github.com/namynez/mine-media-win" // 시험에서는 로컬 저장소로 바꿈

var pluginGitMu sync.Mutex

func pluginGitDir() string { return filepath.Join(dataDir(), "plugins-git") }

func pluginSyncedDir() string { return filepath.Join(pluginGitDir(), "plugins") }

func gitExe() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	for _, p := range []string{`C:\Program Files\Git\cmd\git.exe`, filepath.Join(os.Getenv("LOCALAPPDATA"), `Programs\Git\cmd\git.exe`)} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// interactive: 처음 연결처럼 사용자가 시켰을 때만 GitHub 로그인 창을 띄울 수 있음
var errGitLogin = errors.New("GitHub 로그인이 필요해요 (plugin_sync setup 을 하면 로그인 창이 떠요)")

func gitRun(interactive bool, timeout time.Duration, args ...string) (string, error) {
	g := gitExe()
	if g == "" {
		return "", errors.New("이 PC 에 Git 이 없어요 (설치: winget install Git.Git, 그 뒤 GitHub 로그인)")
	}
	c := exec.Command(g, args...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if !interactive {
		c.Env = append(c.Env, "GCM_INTERACTIVE=never")
	}
	hideCmd(c)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = c.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		if c.Process != nil {
			c.Process.Kill()
		}
		return "", fmt.Errorf("git 이 %d초 안에 끝나지 않았어요", int(timeout.Seconds()))
	}
	s := strings.TrimSpace(oemText(out))
	if err != nil {
		low := strings.ToLower(s)
		if strings.Contains(low, "authentication") || strings.Contains(low, "could not read username") || strings.Contains(low, "403") || strings.Contains(low, "not found") {
			return s, errGitLogin
		}
		return s, fmt.Errorf("git: %s", clip(s, 300))
	}
	return s, nil
}

func pluginGitReady() bool {
	_, err := os.Stat(filepath.Join(pluginGitDir(), ".git"))
	return err == nil
}

// 처음 연결: plugins/ 만 얕게 받음
func pluginGitSetup() error {
	pluginGitMu.Lock()
	defer pluginGitMu.Unlock()
	if pluginGitReady() {
		return nil
	}
	d := pluginGitDir()
	os.RemoveAll(d)
	if out, err := gitRun(true, 5*time.Minute, "clone", "--depth", "1", "--filter=blob:none", "--no-checkout", pluginRepo, d); err != nil {
		os.RemoveAll(d)
		if errors.Is(err, errGitLogin) && runtime.GOOS == "windows" {
			// MineMedia 가 띄운 git 은 창을 못 보여 줄 때가 있어 보이는 창에서 로그인
			g := gitExe()
			ps := "$host.UI.RawUI.WindowTitle='MineMedia - GitHub 로그인'; Write-Host 'GitHub 로그인 창(또는 브라우저)이 뜨면 로그인해 주세요...'; & '" + strings.ReplaceAll(g, "'", "''") + "' ls-remote '" + pluginRepo + "' HEAD; if ($LASTEXITCODE -ne 0) { Write-Host ''; Write-Host '저장된 GitHub 로그인이 이 저장소에 맞지 않아 지우고 다시 로그인해요...'; \"protocol=https`nhost=github.com`n\" | & '" + strings.ReplaceAll(g, "'", "''") + "' credential reject; & '" + strings.ReplaceAll(g, "'", "''") + "' ls-remote '" + pluginRepo + "' HEAD }; if ($LASTEXITCODE -eq 0) { Write-Host ''; Write-Host '로그인 됐어요. 이 창을 닫고 Claude 에게 다시 연결해 달라고 하세요.' } else { Write-Host ''; Write-Host '로그인하지 못했어요.' }; Read-Host '닫으려면 Enter'"
			if e := startVisibleX("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", ps); e == nil {
				return errors.New("GitHub 로그인 창을 따로 띄웠어요. 로그인한 뒤 다시 setup 해 주세요 (git: " + clip(out, 200) + ")")
			}
		}
		if out != "" {
			return fmt.Errorf("%v (git: %s)", err, clip(out, 200))
		}
		return err
	}
	if _, err := gitRun(false, time.Minute, "-C", d, "sparse-checkout", "set", "--no-cone", "/plugins/"); err != nil {
		return err
	}
	_, err := gitRun(true, 3*time.Minute, "-C", d, "checkout", "main")
	return err
}

// GitHub 의 최신 plugins/ 로 (이 사본은 MineMedia 만 쓰므로 맞춰 덮어씀)
func pluginGitPull(interactive bool) error {
	pluginGitMu.Lock()
	defer pluginGitMu.Unlock()
	if !pluginGitReady() {
		return errors.New("아직 GitHub 와 연결하지 않았어요 (plugin_sync setup)")
	}
	d := pluginGitDir()
	if _, err := gitRun(interactive, 3*time.Minute, "-C", d, "fetch", "--depth", "1", "origin", "main"); err != nil {
		return err
	}
	_, err := gitRun(false, time.Minute, "-C", d, "reset", "--hard", "origin/main")
	return err
}

func copyDir(src, dst string) error {
	os.RemoveAll(dst)
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(t, 0755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(t, b, 0644)
	})
}

// 이 PC 의 플러그인을 GitHub 에 올림 (remove=true 면 GitHub 에서 뺌)
func pluginGitPush(id string, remove bool) error {
	if !pluginGitReady() {
		if err := pluginGitSetup(); err != nil {
			return err
		}
	}
	host, _ := os.Hostname()
	for try := 0; try < 2; try++ {
		if err := pluginGitPull(true); err != nil {
			return err
		}
		pluginGitMu.Lock()
		d := pluginGitDir()
		dst := filepath.Join(d, "plugins", id)
		var err error
		msg := ""
		if remove {
			os.RemoveAll(dst)
			msg = "플러그인 빼기: " + id
		} else {
			err = copyDir(filepath.Join(pluginsDir(), id), dst)
			m, _, _ := pluginLoad(id)
			name := id
			if m != nil {
				name = m.Name
			}
			msg = "플러그인 " + id + ": " + name
		}
		if err == nil {
			_, err = gitRun(false, time.Minute, "-C", d, "add", "-A", "plugins")
		}
		if err == nil {
			if st, _ := gitRun(false, time.Minute, "-C", d, "status", "--porcelain"); strings.TrimSpace(st) == "" {
				pluginGitMu.Unlock()
				return nil // 바뀐 것 없음
			}
			_, err = gitRun(false, time.Minute, "-C", d, "-c", "user.name=MineMedia ("+host+")", "-c", "user.email=minemedia@users.noreply.github.com",
				"commit", "-q", "-m", msg+" ("+host+" 에서)")
		}
		if err == nil {
			_, err = gitRun(true, 3*time.Minute, "-C", d, "push", "origin", "HEAD:main")
		}
		pluginGitMu.Unlock()
		if err == nil {
			logf("플러그인 GitHub 에 %s: %s", map[bool]string{true: "뺌", false: "올림"}[remove], id)
			return nil
		}
		if try == 0 && (strings.Contains(err.Error(), "rejected") || strings.Contains(err.Error(), "fetch first") || strings.Contains(err.Error(), "non-fast-forward")) {
			continue // 다른 PC 가 먼저 올림 → 새로 받고 다시
		}
		return err
	}
	return errors.New("GitHub 에 올리지 못했어요")
}

// MCP 가 켜질 때: 연결해 둔 PC 면 조용히 받음 (로그인 창 없이)
func pluginGitAutoPull() {
	if !pluginGitReady() || gitExe() == "" {
		return
	}
	go func() {
		if err := pluginGitPull(false); err != nil {
			logf("플러그인 받기 실패: %v", err)
		}
	}()
}

func pluginSyncInit() {
	pluginGitAutoPull()
	reg(&tool{Name: "plugin_sync", Title: "플러그인 GitHub 동기화",
		Desc: "플러그인을 GitHub 저장소 plugins/ 와 맞춤 (다른 PC 에서도 같은 플러그인). action: status · setup(처음 한 번: 이 PC 의 Git 으로 받아 둠, GitHub 로그인 창이 뜨면 사용자가 로그인) · " +
			"pull(GitHub 최신으로, MineMedia 가 켜질 때마다 저절로도) · push(id: 이 PC 의 플러그인을 올림, 비우면 모두). plugin_save 는 저장하면서 저절로 올림.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"status", "setup", "pull", "push"}}, {Name: "id", Type: "string"}},
		run: func(a argMap) ([]any, error) {
			switch a.str("action") {
			case "setup":
				if err := pluginGitSetup(); err != nil {
					return nil, err
				}
				return pcOK(map[string]any{"ok": true, "synced": pluginSyncedDir(), "plugins": pluginList()})
			case "pull":
				if err := pluginGitPull(true); err != nil {
					return nil, err
				}
				return pcOK(map[string]any{"ok": true, "plugins": pluginList()})
			case "push":
				ids := []string{a.str("id")}
				if ids[0] == "" {
					ids = nil
					es, _ := os.ReadDir(pluginsDir())
					for _, e := range es {
						if e.IsDir() && rePluginID.MatchString(e.Name()) {
							ids = append(ids, e.Name())
						}
					}
				}
				var done []string
				for _, id := range ids {
					if _, err := os.Stat(filepath.Join(pluginsDir(), id, "plugin.json")); err != nil {
						return nil, fmt.Errorf("'%s' 은(는) 이 PC 에서 만든 플러그인이 아니에요", id)
					}
					if err := pluginGitPush(id, false); err != nil {
						return nil, err
					}
					done = append(done, id)
				}
				return pcOK(map[string]any{"pushed": done})
			}
			st := map[string]any{"git": gitExe() != "", "connected": pluginGitReady(), "repo": pluginRepo + " (plugins/)"}
			if pluginGitReady() {
				if out, err := gitRun(false, 30*time.Second, "-C", pluginGitDir(), "log", "-1", "--format=%cr · %s"); err == nil {
					st["latest"] = out
				}
			}
			return pcOK(st)
		}})
}
