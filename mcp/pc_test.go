package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrganize(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	d := t.TempDir()
	for _, f := range []string{"보고서.hwp", "a.pdf", "사진.JPG", "song.mp3", "setup.exe", "크롬.lnk", "desktop.ini", "x.weird"} {
		os.WriteFile(filepath.Join(d, f), []byte("x"), 0644)
	}
	os.MkdirAll(filepath.Join(d, "기존 폴더"), 0755)
	os.MkdirAll(filepath.Join(d, "문서"), 0755)
	os.WriteFile(filepath.Join(d, "문서", "a.pdf"), []byte("old"), 0644) // 이름 겹침
	p, count, err := orgMakePlan(d, "type", true)
	if err != nil || len(p.Moves) != 6 || count["문서"] != 2 || count["기타"] != 1 || count["바로 가기"] != 0 {
		t.Fatalf("%v %v %d", err, count, len(p.Moves))
	}
	orgSave(p)
	n, fails := orgApply(p)
	if n != 6 || len(fails) != 0 {
		t.Fatal(n, fails)
	}
	if _, err := os.Stat(filepath.Join(d, "문서", "a (2).pdf")); err != nil {
		t.Error("겹친 이름은 (2)")
	}
	if _, err := os.Stat(filepath.Join(d, "크롬.lnk")); err != nil {
		t.Error("바로 가기는 그대로")
	}
	q, _ := orgLoad("")
	n, fails = orgUndo(q)
	if n != 6 || len(fails) != 0 {
		t.Fatal("되돌리기", n, fails)
	}
	for _, f := range []string{"보고서.hwp", "a.pdf", "사진.JPG", "setup.exe"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Error("원래 자리:", f)
		}
	}
	if _, err := os.Stat(filepath.Join(d, "사진")); !os.IsNotExist(err) {
		t.Error("빈 분류 폴더는 치움")
	}
	if _, err := os.Stat(filepath.Join(d, "문서", "a.pdf")); err != nil {
		t.Error("원래 있던 파일은 그대로")
	}
}

func TestPlugin(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	old := pluginRepo
	pluginRepo = filepath.Join(t.TempDir(), "없는-저장소") // GitHub 에 가지 않게
	defer func() { pluginRepo = old }()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip()
	}
	bin := t.TempDir()
	os.Symlink(py, filepath.Join(bin, "python"))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	save := toolByName("plugin_save")
	args := map[string]any{"id": "echo", "manifest": map[string]any{"name": "따라 말하기", "description": "받은 말을 돌려줌", "run": "main.py",
		"params": map[string]any{"text": map[string]any{"type": "string"}}, "voice": []any{"* 따라 해"}, "voice_param": "text"},
		"files": map[string]any{"main.py": "import json,os\na=json.load(open(os.environ['MINEMEDIA_ARGS'],encoding='utf-8'))\nprint('따라: '+a['text'])\n"}}
	if _, err := save.run(argMap{args}); err == nil || !strings.Contains(err.Error(), "확인 필요") {
		t.Fatal("확인 없이 저장 안 됨", err)
	}
	args["confirmed"] = true
	if _, err := save.run(argMap{args}); err != nil {
		t.Fatal(err)
	}
	out, err := pluginRun("echo", map[string]any{"text": "안녕"}, false)
	if err != nil || out != "따라: 안녕" {
		t.Fatal(out, err)
	}
	if l := pluginList(); len(l) != 1 || l[0]["name"] != "따라 말하기" {
		t.Fatal(l)
	}
	bad := map[string]any{"id": "bad", "manifest": map[string]any{"name": "x", "run": "m.ps1"}, "files": map[string]any{"m.ps1": "Set-MpPreference -DisableRealtimeMonitoring $true"}, "confirmed": true}
	if _, err := save.run(argMap{bad}); err == nil {
		t.Error("보안 끄는 플러그인은 안 만듦")
	}
	if _, err := toolByName("plugin_remove").run(argMap{map[string]any{"id": "echo", "confirmed": true}}); err != nil || len(pluginList()) != 0 {
		t.Error("빼기", err)
	}
	if _, _, err := pluginLoad("../x"); err == nil {
		t.Error("이상한 id")
	}
}

func TestAdminDeny(t *testing.T) {
	for _, s := range []string{"Set-MpPreference -DisableRealtimeMonitoring $true", "netsh advfirewall set allprofiles state off", "net user bob pw /add", "Set-ItemProperty HKLM:\\...\\System -Name EnableLUA -Value 0", "format d:"} {
		if !reAdminDeny.MatchString(s) {
			t.Error("막아야 함:", s)
		}
	}
	for _, s := range []string{"Restart-Service Spooler", "Set-DnsClientServerAddress -InterfaceAlias Wi-Fi -ServerAddresses 1.1.1.1", "New-NetFirewallRule -DisplayName x -Direction Inbound -LocalPort 8080 -Protocol TCP -Action Allow", "Get-WindowsUpdate"} {
		if reAdminDeny.MatchString(s) {
			t.Error("막지 않아야 함:", s)
		}
	}
}

func TestPluginBundled(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b := t.TempDir()
	old := bundledPluginsDir
	bundledPluginsDir = func() string { return b }
	defer func() { bundledPluginsDir = old }()
	os.MkdirAll(filepath.Join(b, "hello"), 0755)
	os.WriteFile(filepath.Join(b, "hello", "plugin.json"), []byte(`{"name":"인사","run":"main.bat"}`), 0644)
	os.WriteFile(filepath.Join(b, "hello", "main.bat"), []byte("echo hi"), 0644)
	l := pluginList()
	if len(l) != 1 || l[0]["bundled"] != true {
		t.Fatal(l)
	}
	if _, err := toolByName("plugin_remove").run(argMap{map[string]any{"id": "hello", "confirmed": true}}); err != nil || len(pluginList()) != 0 {
		t.Fatal("설치된 것은 꺼 둠", err)
	}
	if _, err := os.Stat(filepath.Join(b, "hello", "plugin.json")); err != nil {
		t.Error("설치 폴더는 건드리지 않음")
	}
}

// 두 PC: A 가 만들어 올리면 B 가 받음, A 가 빼면 B 에서도 빠짐
func TestPluginGitSync(t *testing.T) {
	if gitExe() == "" {
		t.Skip()
	}
	root := t.TempDir()
	bare := filepath.Join(root, "repo.git")
	seed := filepath.Join(root, "seed")
	run := func(dir string, args ...string) {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	os.MkdirAll(seed, 0755)
	run(root, "init", "-q", "--bare", "-b", "main", bare)
	run(seed, "init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(seed, "plugins"), 0755)
	os.WriteFile(filepath.Join(seed, "plugins", "README.md"), []byte("x"), 0644)
	os.WriteFile(filepath.Join(seed, "other.txt"), []byte("다른 소스"), 0644)
	run(seed, "add", "-A")
	run(seed, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "seed")
	run(seed, "push", "-q", bare, "main")
	run(bare, "config", "uploadpack.allowFilter", "true")
	old := pluginRepo
	pluginRepo = "file://" + bare
	defer func() { pluginRepo = old }()

	pcA, pcB := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", pcA)
	if err := pluginGitSetup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(pluginGitDir(), "other.txt")); err == nil {
		t.Error("plugins/ 만 받아야 함")
	}
	args := map[string]any{"id": "hello", "manifest": map[string]any{"name": "인사", "description": "d", "run": "main.bat"},
		"files": map[string]any{"main.bat": "echo 안녕"}, "confirmed": true}
	out, err := toolByName("plugin_save").run(argMap{args})
	if err != nil || !strings.Contains(fmt.Sprint(out), "올렸어요") {
		t.Fatal(out, err)
	}

	t.Setenv("XDG_CACHE_HOME", pcB)
	if l := pluginList(); len(l) != 0 {
		t.Fatal("B 는 아직 없음", l)
	}
	if err := pluginGitSetup(); err != nil {
		t.Fatal(err)
	}
	if l := pluginList(); len(l) != 1 || l[0]["id"] != "hello" {
		t.Fatal("B 가 받음", l)
	}

	t.Setenv("XDG_CACHE_HOME", pcA)
	if _, err := toolByName("plugin_remove").run(argMap{map[string]any{"id": "hello", "confirmed": true}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", pcB)
	if err := pluginGitPull(false); err != nil {
		t.Fatal(err)
	}
	if l := pluginList(); len(l) != 0 {
		t.Fatal("A 가 빼면 B 에서도 빠짐", l)
	}
}
