package main

// 플러그인 (12-20 사용자: "mine-media 프로그램을 고치지 않고도 필요하면 플러그인 형태로 만들어서 확장할 수 있게")
//   %LOCALAPPDATA%\MineMedia\plugins\<id>\plugin.json + 실행 파일(.ps1·.py·.js·.bat·.exe)
//   plugin.json: {"name":"보일 이름","description":"…","run":"main.ps1","params":{"text":{"type":"string","desc":"…"}},
//                 "voice":["* 번역해 줘"],"voice_param":"text","confirm":"확인받을 일 (있으면)","admin":false,"timeout":60}
//   실행: 인자는 MINEMEDIA_ARGS(JSON 파일 경로)와 표준 입력 JSON 으로, 결과는 표준 출력 글. admin 이면 사용자 확인 + Windows 권한 창(사용자가).
//   만들기·고치기·빼기는 사용자 확인 뒤 (빼면 _removed 로 옮겨 둠, 지우지 않음). 음성 명령은 voice 말을 저절로 알아들음(트레이).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type pluginManifest struct {
	Name        string                    `json:"name"`
	Description string                    `json:"description"`
	Run         string                    `json:"run"`
	Params      map[string]map[string]any `json:"params,omitempty"`
	Voice       []string                  `json:"voice,omitempty"`
	VoiceParam  string                    `json:"voice_param,omitempty"`
	Confirm     string                    `json:"confirm,omitempty"`
	Admin       bool                      `json:"admin,omitempty"`
	Timeout     int                       `json:"timeout,omitempty"`
}

var rePluginID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,40}$`)

func pluginsDir() string { return filepath.Join(dataDir(), "plugins") } // 이 PC 에서 만든 것

// 설치 파일에 들어 있는 것 (GitHub 저장소 plugins/, 12-20 사용자: "깃허브에 올려두고 다른 피시에 설치할 때 함께 설치")
var bundledPluginsDir = func() string { return filepath.Join(exeDir(), "plugins") }

func pluginDisabled() map[string]bool {
	m := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(pluginsDir(), "_disabled.json")); err == nil {
		var l []string
		json.Unmarshal(b, &l)
		for _, x := range l {
			m[x] = true
		}
	}
	return m
}

func pluginSetDisabled(id string, off bool) {
	m := pluginDisabled()
	if off {
		m[id] = true
	} else {
		delete(m, id)
	}
	var l []string
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	os.MkdirAll(pluginsDir(), 0755)
	b, _ := json.Marshal(l)
	os.WriteFile(filepath.Join(pluginsDir(), "_disabled.json"), b, 0644)
}

// 이 PC 에서 만든 것이 먼저, 없으면 설치된 것
func pluginDir(id string) (string, bool) {
	for i, d := range []string{pluginsDir(), pluginSyncedDir(), bundledPluginsDir()} { // 이 PC → GitHub 사본 → 설치 폴더
		p := filepath.Join(d, id)
		if _, err := os.Stat(filepath.Join(p, "plugin.json")); err == nil {
			return p, i > 0
		}
	}
	return "", false
}

func pluginLoad(id string) (*pluginManifest, string, error) {
	if !rePluginID.MatchString(id) {
		return nil, "", fmt.Errorf("플러그인 id 는 영어 소문자·숫자·-·_ 로 (예: translate): %q", id)
	}
	dir, _ := pluginDir(id)
	if dir == "" || pluginDisabled()[id] {
		return nil, "", fmt.Errorf("'%s' 플러그인이 없어요 (plugin_list)", id)
	}
	b, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return nil, "", fmt.Errorf("'%s' 플러그인이 없어요 (plugin_list)", id)
	}
	var m pluginManifest
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}), &m); err != nil {
		return nil, "", fmt.Errorf("plugin.json 을 읽지 못했어요: %v", err)
	}
	if m.Run == "" || strings.ContainsAny(m.Run, `/\:`) {
		return nil, "", errors.New(`plugin.json 의 run 은 같은 폴더의 파일 이름이어야 해요 (예: "main.ps1")`)
	}
	return &m, dir, nil
}

func pluginList() []map[string]any {
	seen := map[string]bool{}
	var out []map[string]any
	off := pluginDisabled()
	var es []os.DirEntry
	for _, d := range []string{pluginsDir(), pluginSyncedDir(), bundledPluginsDir()} {
		l, _ := os.ReadDir(d)
		es = append(es, l...)
	}
	for _, e := range es {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") || seen[e.Name()] || off[e.Name()] {
			continue
		}
		seen[e.Name()] = true
		_, bundled := pluginDir(e.Name())
		m, _, err := pluginLoad(e.Name())
		if err != nil {
			out = append(out, map[string]any{"id": e.Name(), "error": err.Error()})
			continue
		}
		out = append(out, map[string]any{"id": e.Name(), "name": m.Name, "description": m.Description, "params": m.Params,
			"voice": m.Voice, "confirm": m.Confirm, "admin": m.Admin, "bundled": bundled})
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]["id"]) < fmt.Sprint(out[j]["id"]) })
	return out
}

// 실행할 명령: 확장자에 따라
func pluginCmd(dir, run string) (string, []string, error) {
	p := filepath.Join(dir, run)
	if _, err := os.Stat(p); err != nil {
		return "", nil, fmt.Errorf("실행 파일이 없어요: %s", run)
	}
	switch strings.ToLower(filepath.Ext(run)) {
	case ".ps1":
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			"[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false); & " + psQuote(p)}, nil
	case ".py":
		return "python", []string{"-X", "utf8", p}, nil
	case ".js", ".mjs":
		return "node", []string{p}, nil
	case ".bat", ".cmd":
		return "cmd.exe", []string{"/d", "/c", p}, nil
	case ".exe":
		return p, nil, nil
	}
	return "", nil, fmt.Errorf("이 종류는 실행할 수 없어요: %s (.ps1·.py·.js·.bat·.cmd·.exe)", run)
}

func pluginRun(id string, args map[string]any, confirmed bool) (string, error) {
	m, dir, err := pluginLoad(id)
	if err != nil {
		return "", err
	}
	if (m.Confirm != "" || m.Admin) && !confirmed {
		what := m.Confirm
		if what == "" {
			what = m.Name + " 실행"
		}
		if m.Admin {
			what += " (관리자 권한: Windows 권한 창의 '예'는 사용자가)"
		}
		return "", errors.New("확인 필요: " + what + "\n사용자에게 이대로 할지 물어보고, 좋다고 하면 confirmed=true 로 다시 부르세요.")
	}
	if args == nil {
		args = map[string]any{}
	}
	work := filepath.Join(dataDir(), "plugin-runs", id+"-"+time.Now().Format("150405.000"))
	os.MkdirAll(work, 0755)
	defer func() { go func() { time.Sleep(10 * time.Minute); os.RemoveAll(work) }() }()
	ab, _ := json.Marshal(args)
	argFile := filepath.Join(work, "args.json")
	os.WriteFile(argFile, ab, 0644)
	to := time.Duration(max(5, min(1800, m.Timeout))) * time.Second
	if m.Timeout == 0 {
		to = 2 * time.Minute
	}
	logf("플러그인 %s 실행 %s", id, clip(string(ab), 200))
	if m.Admin {
		if !strings.EqualFold(filepath.Ext(m.Run), ".ps1") {
			return "", errors.New("관리자 플러그인은 .ps1 만 돼요")
		}
		res := filepath.Join(work, "result.txt")
		wrap := "\ufeff$env:MINEMEDIA_ARGS = " + psQuote(argFile) + "\n$host.UI.RawUI.WindowTitle = " + psQuote("MineMedia 플러그인 (관리자): "+m.Name) + "\n" +
			"$o = try { Get-Content -Raw -Encoding UTF8 $env:MINEMEDIA_ARGS | & " + psQuote(filepath.Join(dir, m.Run)) + " 2>&1 | Out-String -Width 220 } catch { 'ERROR: ' + $_.Exception.Message }\n" +
			"[IO.File]::WriteAllText(" + psQuote(res) + ", [string]$o, (New-Object Text.UTF8Encoding($false)))\nWrite-Host $o\nStart-Sleep -Seconds 3\n"
		wf := filepath.Join(work, "run.ps1")
		os.WriteFile(wf, []byte(wrap), 0644)
		if err := runElevatedX(wf, to); err != nil {
			return "", err
		}
		b, err := os.ReadFile(res)
		if err != nil {
			return "", errors.New("결과를 받지 못했어요")
		}
		return strings.TrimSpace(string(b)), nil
	}
	name, cargs, err := pluginCmd(dir, m.Run)
	if err != nil {
		return "", err
	}
	c := exec.Command(name, cargs...)
	c.Dir = dir
	c.Env = append(os.Environ(), "MINEMEDIA_ARGS="+argFile, "PYTHONIOENCODING=utf-8")
	c.Stdin = bytes.NewReader(ab)
	hideCmd(c)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Start(); err != nil {
		return "", fmt.Errorf("플러그인을 실행하지 못했어요: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err = <-done:
	case <-time.After(to):
		c.Process.Kill()
		return "", fmt.Errorf("%d초 안에 끝나지 않아 멈췄어요", int(to.Seconds()))
	}
	o := strings.TrimSpace(pluginText(out.Bytes()))
	if err != nil {
		e := strings.TrimSpace(pluginText(errb.Bytes()))
		return "", fmt.Errorf("플러그인 오류: %s", clip(strings.TrimSpace(o+"\n"+e), 800))
	}
	return o, nil
}

func pluginText(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	return oemText(b)
}

func pluginInit() {
	reg(&tool{Name: "plugin_list", Title: "플러그인 목록", ReadOnly: true,
		Desc: "사용자가 더한 플러그인(MineMedia 를 고치지 않고 늘린 기능) 목록: id·설명·인자·음성 말·확인/관리자 여부. 정해진 도구로 안 되는 일은 먼저 여기서 찾아볼 것.",
		run: func(a argMap) ([]any, error) {
			return pcOK(map[string]any{"folder": pluginsDir(), "plugins": pluginList()})
		}})

	reg(&tool{Name: "plugin_run", Title: "플러그인 실행",
		Desc:  "플러그인 실행 (id, args: plugin.json 의 params 대로). 확인이 필요한 플러그인은 사용자에게 물은 뒤 confirmed=true. 결과는 플러그인이 낸 글.",
		Props: []prop{{Name: "id", Type: "string"}, {Name: "args", Type: "object"}, pConfirmed}, Required: []string{"id"},
		run: func(a argMap) ([]any, error) {
			args, _ := a.m["args"].(map[string]any)
			o, err := pluginRun(a.str("id"), args, a.bool("confirmed"))
			if err != nil {
				return nil, err
			}
			if o == "" {
				o = "끝났어요 (출력 없음)"
			}
			return pcOK(clip(o, 8000))
		}})

	reg(&tool{Name: "plugin_save", Title: "플러그인 만들기·고치기", Destructive: true,
		Desc: "새 기능을 플러그인으로 (MineMedia 를 다시 빌드하지 않음). id(영어 소문자), manifest(plugin.json 내용: name·description·run·params·voice·voice_param·confirm·admin·timeout), files({파일 이름: 내용}). " +
			"스크립트는 MINEMEDIA_ARGS 의 JSON 파일(또는 표준 입력)로 인자를 받고 결과를 표준 출력에 한국어로 짧게. 되돌리기 어려운 일을 하면 manifest.confirm 을, 관리자 권한이 필요하면 admin:true(.ps1). " +
			"반드시 먼저 사용자에게 무엇을 하는 플러그인인지와 스크립트 요지를 보여 주고 좋다고 하면 confirmed=true. 보안 끄기·계정·비밀번호·다른 사람 감시 같은 플러그인은 만들지 않음. 같은 id 면 고침(옛 판은 _removed 에 남김).",
		Props: []prop{{Name: "id", Type: "string"}, {Name: "manifest", Type: "object"}, {Name: "files", Type: "object"},
			{Name: "share", Type: "boolean", Desc: "GitHub 에 올려 다른 PC 에서도 (기본 true)"}, pConfirmed},
		Required: []string{"id", "manifest", "files"},
		run: func(a argMap) ([]any, error) {
			id := a.str("id")
			if !rePluginID.MatchString(id) {
				return nil, errors.New("id 는 영어 소문자·숫자·-·_ 로 (예: translate)")
			}
			mb, _ := json.MarshalIndent(a.m["manifest"], "", "  ")
			var m pluginManifest
			if err := json.Unmarshal(mb, &m); err != nil || m.Name == "" || m.Run == "" {
				return nil, errors.New("manifest 에 name·run 이 필요해요")
			}
			files, _ := a.m["files"].(map[string]any)
			if _, ok := files[m.Run]; !ok {
				return nil, fmt.Errorf("files 에 run 파일(%s)이 없어요", m.Run)
			}
			for fn, c := range files {
				if fn != filepath.Base(fn) || strings.HasPrefix(fn, ".") || fn == "plugin.json" {
					return nil, fmt.Errorf("파일 이름은 폴더 없이: %s", fn)
				}
				if s, _ := c.(string); m.Admin || strings.HasSuffix(fn, ".ps1") {
					if hit := reAdminDeny.FindString(s); hit != "" {
						return nil, fmt.Errorf("이런 일을 하는 플러그인은 만들지 않아요: %q", hit)
					}
				}
			}
			what := fmt.Sprintf("플러그인 '%s'(%s) 저장: %s, 파일 %d개", m.Name, id, m.Description, len(files))
			if m.Admin {
				what += " (관리자 권한으로 실행됨)"
			}
			if err := needConfirm(a, what); err != nil {
				return nil, err
			}
			dir := filepath.Join(pluginsDir(), id)
			if _, err := os.Stat(dir); err == nil { // 옛 판은 남겨 둠
				os.MkdirAll(filepath.Join(pluginsDir(), "_removed"), 0755)
				os.Rename(dir, filepath.Join(pluginsDir(), "_removed", id+"-"+time.Now().Format("20060102-150405")))
			}
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, err
			}
			os.WriteFile(filepath.Join(dir, "plugin.json"), mb, 0644)
			for fn, c := range files {
				s, _ := c.(string)
				data := []byte(s)
				if strings.HasSuffix(strings.ToLower(fn), ".ps1") { // Windows PowerShell 5.1 이 한글을 읽도록 BOM
					data = append([]byte{0xEF, 0xBB, 0xBF}, data...)
				}
				if err := os.WriteFile(filepath.Join(dir, fn), data, 0644); err != nil {
					return nil, err
				}
			}
			pluginSetDisabled(id, false)
			logf("플러그인 저장: %s", id)
			res := map[string]any{"saved": dir, "try": "plugin_run id=" + id, "voice": m.Voice}
			if !a.has("share") || a.bool("share") {
				if err := pluginGitPush(id, false); err != nil {
					res["github"] = "이 PC 에는 저장했지만 GitHub 에 올리지 못했어요: " + err.Error()
				} else {
					res["github"] = "GitHub 저장소 plugins/" + id + " 에 올렸어요 (다른 PC 는 MineMedia 가 켜질 때 받음)"
				}
			}
			return pcOK(res)
		}})

	reg(&tool{Name: "plugin_remove", Title: "플러그인 빼기", Destructive: true,
		Desc:  "플러그인을 뺌 (이 PC 에서 만든 것은 지우지 않고 plugins\\_removed 로 옮김, 설치 파일에 든 것은 이 PC 에서만 꺼 둠). 사용자 확인 뒤 confirmed=true.",
		Props: []prop{{Name: "id", Type: "string"}, pConfirmed}, Required: []string{"id"},
		run: func(a argMap) ([]any, error) {
			m, dir, err := pluginLoad(a.str("id"))
			if err != nil {
				return nil, err
			}
			if err := needConfirm(a, fmt.Sprintf("플러그인 '%s' 빼기", m.Name)); err != nil {
				return nil, err
			}
			if _, shared := pluginDir(a.str("id")); shared { // GitHub·설치 파일에서 온 것
				if _, err := os.Stat(filepath.Join(pluginSyncedDir(), a.str("id"))); err == nil && pluginGitReady() {
					if err := pluginGitPush(a.str("id"), true); err != nil {
						return nil, fmt.Errorf("GitHub 에서 빼지 못했어요: %v", err)
					}
					return pcOK("GitHub 에서 뺐어요 (다른 PC 도 다음에 받을 때 빠짐, Git 기록에는 남음)")
				}
				pluginSetDisabled(a.str("id"), true)
				return pcOK("설치 파일에 든 플러그인이라 이 PC 에서만 꺼 뒀어요 (다시 만들거나 plugin_save 로 같은 id 를 저장하면 켜짐)")
			}
			os.MkdirAll(filepath.Join(pluginsDir(), "_removed"), 0755)
			if err := os.Rename(dir, filepath.Join(pluginsDir(), "_removed", a.str("id")+"-"+time.Now().Format("20060102-150405"))); err != nil {
				return nil, err
			}
			msg := "뺐어요 (_removed 에 남아 있어요)"
			if _, err := os.Stat(filepath.Join(pluginSyncedDir(), a.str("id"))); err == nil && pluginGitReady() {
				if err := pluginGitPush(a.str("id"), true); err != nil {
					msg += " · GitHub 에서는 빼지 못했어요: " + err.Error()
				} else {
					msg += " · GitHub 에서도 뺐어요 (Git 기록에는 남음)"
				}
			}
			return pcOK(msg)
		}})
}

// --pc-serve: 트레이(음성 명령)가 켜 두고 한 줄에 {"tool":…,"args":…} 를 보내면 한 줄 {"ok","text","error"} 로 대답
func pcServe() {
	rd := bufioReader(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for {
		line, err := rd.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var req struct {
				Tool string         `json:"tool"`
				Args map[string]any `json:"args"`
			}
			res := map[string]any{"ok": false}
			if json.Unmarshal(line, &req) != nil {
				res["error"] = "잘못된 요청"
			} else if t := toolByName(req.Tool); t == nil || !(strings.HasPrefix(req.Tool, "pc_") || strings.HasPrefix(req.Tool, "plugin_")) {
				res["error"] = "모르는 도구: " + req.Tool
			} else if out, err := safeRun(t, argMap{req.Args}); err != nil {
				res["error"] = err.Error()
			} else {
				var sb strings.Builder
				for _, c := range out {
					if m, ok := c.(map[string]any); ok && m["type"] == "text" {
						sb.WriteString(fmt.Sprint(m["text"]))
					}
				}
				res["ok"], res["text"] = true, sb.String()
			}
			enc.Encode(res)
		}
		if err != nil {
			return
		}
	}
}

func bufioReader(f *os.File) *bufio.Reader { return bufio.NewReaderSize(f, 1<<20) }

func safeRun(t *tool, a argMap) (out []any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("도구 오류: %v", r)
		}
	}()
	if a.m == nil {
		a.m = map[string]any{}
	}
	return t.run(a)
}
