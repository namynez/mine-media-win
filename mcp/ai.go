package main

// MineMedia AI: 이 PC 안에서 도는 작은 AI 모델들 (받아 적기·소리 찾기·장면/사진 찾기·배경 분리·지우기·얼굴·생성 편집).
// 실행 환경(Python + PyTorch + 라이브러리)은 처음 쓸 때 %LOCALAPPDATA%\MineMedia\ai 에 받는다 (관리자 권한·설치 창 없음).
// 받는 일은 따로 뜬 'MineMediaMCP.exe --ai-setup' 이 하므로 Claude 를 꺼도 이어서 받는다.
// 모델 자체는 그 기능을 처음 쓸 때 AI 도우미(Python, 127.0.0.1:37891)가 받는다.

import (
	"bytes"
	"crypto/sha1"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed ai/server.py ai/live.py ai/edit.py ai/screen.py ai/lecture.py ai/photo.py ai/recipe.py ai/track.py ai/requirements.txt
var aiFS embed.FS

// 도우미 코드 파일 (server.py 가 같은 폴더의 live.py·edit.py 를 읽음). 판 = 이 순서로 이어 붙인 sha1 앞 12자 (server.py 의 VERSION 과 같게)
var aiCodeFiles = []string{"server.py", "live.py", "edit.py", "screen.py", "lecture.py", "photo.py", "recipe.py", "track.py"}

func aiCodeVersion() string {
	h := sha1.New()
	for _, f := range aiCodeFiles {
		b, _ := aiFS.ReadFile("ai/" + f)
		h.Write(b)
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

func aiReqHash() string {
	b, _ := aiFS.ReadFile("ai/requirements.txt")
	return fmt.Sprintf("%x", sha1.Sum(b))[:12]
}

const aiPort = 37891

func aiDir() string {
	if d := os.Getenv("MINEMEDIA_AI_DIR"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "ai")
}

func aiPy(gui bool) string {
	if runtime.GOOS == "windows" {
		if gui {
			return filepath.Join(aiDir(), "venv", "Scripts", "pythonw.exe")
		}
		return filepath.Join(aiDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(aiDir(), "venv", "bin", "python")
}

type aiState struct {
	State    string  `json:"state"` // none | running | ready | error
	Step     string  `json:"step"`
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
	Torch    string  `json:"torch,omitempty"` // cu130 | cu128 | cpu
	GPU      string  `json:"gpu,omitempty"`
	PID      int     `json:"pid,omitempty"`
	Updated  int64   `json:"updated"`
	Version  string  `json:"version,omitempty"`
	ReqHash  string  `json:"req,omitempty"` // 설치한 라이브러리 목록 판 (바뀌면 더 받음)
	Upd      bool    `json:"upd,omitempty"` // 이미 있던 환경에 더 받는 중
}

func aiStatePath() string { return filepath.Join(aiDir(), "setup-state.json") }

// 로컬 AI 를 사용자가 지워 둠 (12-24 사용자: AI 만 지우면 다시 저절로 받지 않고, 트레이에도 안 보임).
// 트레이 'AI 지우기'·설치 파일에서 '로컬 AI' 를 끄면 생김. 설치 파일에서 고르거나·트레이 받기·Claude 의 ai_setup 이면 지워짐.
func aiOffPath() string { return filepath.Join(dataDir(), "ai-off.json") }

func aiOff() bool {
	_, err := os.Stat(aiOffPath())
	return err == nil
}

func aiOffClear() { os.Remove(aiOffPath()) }

var errAIOff = errors.New("로컬 AI 를 지워 둔 상태예요. 쓰려면 사용자에게 물어본 뒤 ai_setup 으로 다시 받거나, MineMedia 설치 파일에서 '로컬 AI' 를 골라 주세요")

// --ai-remove: 트레이의 '로컬 AI 지우기' — 도우미를 끄고 ai 폴더를 지운 뒤 표시를 남김
func runAIRemove() error {
	if resp, err := quick.Post(aiBase()+"/quit", "application/json", nil); err == nil {
		resp.Body.Close()
		time.Sleep(1500 * time.Millisecond)
	}
	aiKillProcs()
	os.MkdirAll(dataDir(), 0755)
	os.WriteFile(aiOffPath(), []byte(fmt.Sprintf("{\"at\":%q}\n", time.Now().Format(time.RFC3339))), 0644)
	var err error
	for i := 0; i < 3; i++ { // 막 끈 도우미가 파일을 놓을 때까지
		if err = os.RemoveAll(aiDir()); err == nil {
			break
		}
		time.Sleep(2 * time.Second)
		aiKillProcs()
	}
	logf("로컬 AI 지움: %v", err)
	return err
}

func readAIState() aiState {
	var s aiState
	b, err := os.ReadFile(aiStatePath())
	if err != nil || json.Unmarshal(b, &s) != nil {
		return aiState{State: "none"}
	}
	if s.State == "running" && time.Since(time.Unix(s.Updated, 0)) > 3*time.Minute {
		s.State, s.Error = "error", "받는 중에 멈췄습니다 (PC가 꺼졌거나 프로그램이 끝남). ai_setup 을 다시 부르면 이어서 받습니다"
	}
	return s
}

func writeAIState(s aiState) {
	s.Updated = time.Now().Unix()
	os.MkdirAll(aiDir(), 0755)
	b, _ := json.MarshalIndent(s, "", " ")
	os.WriteFile(aiStatePath()+".tmp", b, 0644)
	os.Rename(aiStatePath()+".tmp", aiStatePath())
}

func aiReady() bool {
	s := readAIState()
	_, err := os.Stat(aiPy(false))
	return s.State == "ready" && err == nil && s.ReqHash == aiReqHash()
}

// 실행 환경은 있는데 새 판이 라이브러리를 더 필요로 함 (예: 음성 합성) → 더 받기
func aiNeedsUpdate() bool {
	s := readAIState()
	_, err := os.Stat(aiPy(false))
	return s.State == "ready" && err == nil && s.ReqHash != aiReqHash()
}

// 실행 환경 받기 시작 (이미 받는 중이면 그대로)
func startAISetup() error {
	s := readAIState()
	if s.State == "running" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	startTray()
	upd := s.State == "ready" && s.Torch != ""
	writeAIState(aiState{State: "running", Step: "시작", Version: appVersion, Torch: s.Torch, GPU: s.GPU, Upd: upd})
	cmd, err := startDetached(exe, filepath.Dir(exe), "--ai-setup")
	if err != nil {
		writeAIState(aiState{State: "error", Error: "받기를 시작하지 못했습니다: " + err.Error()})
		return err
	}
	go cmd.Wait()
	return nil
}

// ---- --ai-setup: 따로 뜬 프로세스에서 차례로 받음 ----

func runAISetup() {
	dir := aiDir()
	os.MkdirAll(dir, 0755)
	lf, _ := os.OpenFile(filepath.Join(dir, "setup-log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	slog := func(f string, a ...any) {
		if lf != nil {
			fmt.Fprintf(lf, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(f, a...))
		}
	}
	prev := readAIState()
	st := aiState{State: "running", PID: os.Getpid(), Version: appVersion, Torch: prev.Torch, GPU: prev.GPU, Upd: prev.Upd}
	var stMu sync.Mutex
	baseStep := ""
	step := func(p float64, s string) {
		stMu.Lock()
		baseStep = s
		st.Step, st.Progress = s, p
		writeAIState(st)
		stMu.Unlock()
		slog("[%.0f%%] %s", p*100, s)
	}
	fail := func(err error) {
		stMu.Lock()
		st.State, st.Error = "error", err.Error()
		writeAIState(st)
		stMu.Unlock()
		slog("실패: %v", err)
	}
	// 받는 동안 10초마다: 받은 양을 덧붙여 기록 (트레이의 진행 창이 보여 줌, 멈춤 판단에도 씀)
	stop := make(chan struct{})
	go func() {
		start := dirBytes(filepath.Join(dir, "uv-cache")) + dirBytes(filepath.Join(dir, "venv")) + dirBytes(filepath.Join(dir, "python"))
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Second):
				now := dirBytes(filepath.Join(dir, "uv-cache")) + dirBytes(filepath.Join(dir, "venv")) + dirBytes(filepath.Join(dir, "python"))
				stMu.Lock()
				if now > start {
					st.Step = fmt.Sprintf("%s · 지금까지 %.1fGB", baseStep, float64(now-start)/(1<<30))
				}
				writeAIState(st)
				stMu.Unlock()
			}
		}
	}()
	defer close(stop)

	env := append(os.Environ(), "UV_PYTHON_INSTALL_DIR="+filepath.Join(dir, "python"), "UV_LINK_MODE=copy", "UV_NO_PROGRESS=1")
	if os.Getenv("UV_CACHE_DIR") == "" {
		env = append(env, "UV_CACHE_DIR="+filepath.Join(dir, "uv-cache"))
	}
	run := func(timeout time.Duration, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Env = env
		cmd.Dir = dir
		hideCmd(cmd)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			return "", err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			s := out.String()
			slog("$ %s %s\n%s", filepath.Base(name), strings.Join(args, " "), tail(s, 2000))
			return s, err
		case <-time.After(timeout):
			cmd.Process.Kill()
			return out.String(), fmt.Errorf("%s 이(가) 너무 오래 걸려 멈췄습니다", filepath.Base(name))
		}
	}

	// 1) 그래픽카드
	step(0.02, "그래픽카드 확인")
	gpu, driver := nvidiaInfo()
	if gpu != "" {
		st.GPU = gpu + " · 드라이버 " + driver
	}
	slog("GPU: %s", st.GPU)

	// 2) uv (Python·패키지 설치 도구, 공식 배포처 GitHub)
	step(0.05, "설치 도구(uv) 받는 중")
	uv, err := ensureUV(dir)
	if err != nil {
		fail(fmt.Errorf("설치 도구(uv)를 받지 못했습니다: %v", err))
		return
	}
	// 3) Python
	step(0.10, "Python 받는 중")
	if _, err := os.Stat(aiPy(false)); err != nil {
		if out, err := run(20*time.Minute, uv, "venv", filepath.Join(dir, "venv"), "--python", "3.13"); err != nil {
			fail(fmt.Errorf("Python 을 준비하지 못했습니다: %v %s", err, tail(out, 300)))
			return
		}
	}
	py := aiPy(false)
	// 4) PyTorch: 그래픽카드 드라이버에 맞는 판 (RTX 50 은 CUDA 12.8 이상)
	variants := []string{"cpu"}
	if gpu != "" {
		variants = []string{"cu128", "cpu"}
		if dv, _ := strconv.Atoi(strings.SplitN(driver, ".", 2)[0]); dv >= 580 {
			variants = []string{"cu130", "cu128", "cpu"}
		}
	}
	if v := os.Getenv("MINEMEDIA_AI_TORCH"); v != "" { // 시험용
		variants = []string{v}
	}
	okTorch := ""
	if prev.Upd && prev.Torch != "" { // 더 받기: 이미 있는 PyTorch 확인만
		check := "import torch;print(torch.__version__)"
		if strings.HasPrefix(prev.Torch, "cu") {
			check = "import torch;assert torch.cuda.is_available();print(torch.__version__)"
		}
		if _, err := run(5*time.Minute, py, "-c", check); err == nil {
			okTorch = prev.Torch
			variants = nil
		}
	}
	for i, v := range variants {
		step(0.15+0.05*float64(i), "PyTorch("+v+") 받는 중 (2~3GB, 오래 걸림)")
		args := []string{"pip", "install", "--python", py, "torch", "torchvision", "torchaudio"}
		if v != "pypi" {
			args = append(args, "--index-url", "https://download.pytorch.org/whl/"+v)
		}
		if out, err := run(90*time.Minute, uv, args...); err != nil {
			slog("torch %s 설치 실패: %v %s", v, err, tail(out, 500))
			continue
		}
		check := "import torch;print(torch.__version__)"
		if v != "cpu" && v != "pypi" {
			check = "import torch;assert torch.cuda.is_available();torch.zeros(1).cuda();print(torch.__version__, torch.cuda.get_device_name(0))"
		}
		if out, err := run(5*time.Minute, py, "-c", check); err != nil {
			slog("torch %s 확인 실패: %s", v, tail(out, 500))
			continue
		}
		okTorch = v
		break
	}
	if okTorch == "" {
		fail(errors.New("PyTorch 를 설치하지 못했습니다 (setup-log.txt 참고)"))
		return
	}
	st.Torch = okTorch
	// 5) 나머지 라이브러리 (시험한 판으로 고정)
	if prev.Upd {
		step(0.55, "새 기능에 필요한 AI 라이브러리 더 받는 중 (음성 합성 등)")
	} else {
		step(0.55, "AI 라이브러리 받는 중")
	}
	req := filepath.Join(dir, "requirements.txt")
	b, _ := aiFS.ReadFile("ai/requirements.txt")
	os.WriteFile(req, b, 0644)
	if out, err := run(60*time.Minute, uv, "pip", "install", "--python", py, "-r", req); err != nil {
		fail(fmt.Errorf("AI 라이브러리를 받지 못했습니다: %v %s", err, tail(out, 400)))
		return
	}
	// 6) 도우미 코드
	step(0.9, "확인 중")
	if err := writeAIServerCode(); err != nil {
		fail(err)
		return
	}
	if out, err := run(5*time.Minute, py, "-c", "import torch, transformers, diffusers, onnxruntime, imageio_ffmpeg; print('ok', torch.__version__, torch.cuda.is_available())"); err != nil {
		fail(fmt.Errorf("설치 확인에 실패했습니다: %s", tail(out, 400)))
		return
	}
	stMu.Lock()
	st.State, st.Step, st.Progress, st.Error, st.ReqHash, st.Upd = "ready", "준비 끝", 1, "", aiReqHash(), false
	writeAIState(st)
	stMu.Unlock()
	slog("준비 끝 (torch %s)", okTorch)
	// 모델 미리 받기 (작은 것부터, 생성 편집은 마지막): 도우미를 켜서 맡기고 끝냄 (도우미가 이어서 받음)
	if err := aiPrefetch(); err != nil {
		slog("모델 미리 받기 시작 실패: %v (다음에 MCP 가 켜질 때 다시)", err)
	} else {
		slog("모델 미리 받기 시작")
	}
}

var prefetchAll = []string{"lama", "scrfd", "ast", "whisper", "clap", "cutout", "siglip", "arcface", "esrgan", "dino", "tts", "llm", "qwenedit"}

// 아직 받지 않은 모델
func prefetchMissing() []string {
	var d struct{ Done []string }
	if b, err := os.ReadFile(filepath.Join(aiDir(), "prefetch-done.json")); err == nil {
		json.Unmarshal(b, &d)
	}
	have := map[string]bool{}
	for _, n := range d.Done {
		have[n] = true
	}
	var out []string
	for _, n := range prefetchAll {
		if !have[n] {
			out = append(out, n)
		}
	}
	return out
}

// 모델 미리 받기를 아직 안 끝냈으면 맡김 (이미 하는 중이면 그대로)
func aiPrefetch() error {
	missing := prefetchMissing()
	if len(missing) == 0 {
		return nil
	}
	if os.Getenv("MINEMEDIA_AI_NOPREFETCH") == "1" {
		return nil
	}
	if err := ensureAIServer(); err != nil {
		return err
	}
	if st, err := aiServerStatus(); err == nil {
		if jobs, okJ := st["jobs"].([]any); okJ {
			for _, x := range jobs {
				if m, okM := x.(map[string]any); okM && m["kind"] == "warmup" && (m["state"] == "running" || m["state"] == "queued") {
					return nil
				}
			}
		}
	}
	startTray()
	b, _ := json.Marshal(map[string]any{"kind": "warmup", "args": map[string]any{"names": missing, "marker": true}})
	resp, err := client.Post(aiBase()+"/job", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// MCP 가 켜질 때: 실행 환경이 없으면 받기 시작, 있으면 남은 모델 미리 받기 (사용자가 자리를 비워도 준비되게)
func aiAutoPrepare() {
	if os.Getenv("MINEMEDIA_AI_NOAUTO") == "1" || aiOff() {
		return
	}
	time.Sleep(20 * time.Second)
	s := readAIState()
	switch {
	case s.State == "none":
		logf("AI 실행 환경 자동 받기 시작")
		startAISetup()
	case aiNeedsUpdate():
		logf("AI 라이브러리 더 받기 시작 (새 판)")
		startAISetup()
	case s.State == "ready":
		if err := aiPrefetch(); err != nil {
			logf("모델 미리 받기: %v", err)
		}
	}
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func nvidiaInfo() (name, driver string) {
	cmd := exec.Command("nvidia-smi", "--query-gpu=name,driver_version,memory.total", "--format=csv,noheader")
	hideCmd(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", ""
	}
	line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	parts := strings.Split(line, ",")
	if len(parts) >= 2 {
		name = strings.TrimSpace(parts[0])
		driver = strings.TrimSpace(parts[1])
		if len(parts) >= 3 {
			name += " " + strings.TrimSpace(parts[2])
		}
	}
	return
}

func ensureUV(dir string) (string, error) {
	if p := os.Getenv("MINEMEDIA_UV"); p != "" { // 시험용
		return p, nil
	}
	exe := filepath.Join(dir, "uv", "uv.exe")
	if runtime.GOOS != "windows" {
		if p, err := exec.LookPath("uv"); err == nil {
			return p, nil
		}
		return "", errors.New("uv 없음")
	}
	if _, err := os.Stat(exe); err == nil {
		return exe, nil
	}
	os.MkdirAll(filepath.Dir(exe), 0755)
	zp := filepath.Join(dir, "uv", "uv.zip")
	if err := httpDownload("https://github.com/astral-sh/uv/releases/latest/download/uv-x86_64-pc-windows-msvc.zip", zp); err != nil {
		return "", err
	}
	defer os.Remove(zp)
	if err := unzipOne(zp, "uv.exe", exe); err != nil {
		return "", err
	}
	return exe, nil
}

func httpDownload(u, dest string) error {
	c := &http.Client{Timeout: 10 * time.Minute}
	resp, err := c.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest + ".part")
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	f.Close()
	return os.Rename(dest+".part", dest)
}

func writeAIServerCode() error {
	for _, f := range aiCodeFiles {
		b, _ := aiFS.ReadFile("ai/" + f)
		p := filepath.Join(aiDir(), "server", f)
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, b, 0644); err != nil {
			return err
		}
	}
	return nil
}

// ---- 도우미 서버 ----

var aiMu sync.Mutex

func aiBase() string { return fmt.Sprintf("http://127.0.0.1:%d", aiPort) }

func aiServerStatus() (map[string]any, error) {
	resp, err := quick.Get(aiBase() + "/status")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var m map[string]any
	err = json.NewDecoder(resp.Body).Decode(&m)
	return m, err
}

// 도우미가 꺼져 있으면 켬. 실행 환경이 없으면 받기를 시작하고 알려 줌.
func ensureAIServer() error {
	aiMu.Lock()
	defer aiMu.Unlock()
	if !aiReady() && aiOff() {
		return errAIOff
	}
	if !aiReady() {
		upd := aiNeedsUpdate()
		s := readAIState()
		if s.State != "running" {
			startAISetup()
		}
		s = readAIState()
		if upd || s.Upd {
			return fmt.Errorf("새 판에 필요한 AI 라이브러리를 더 받는 중입니다 (몇 분): %s %.0f%%. 끝나면 다시 시도하세요 (ai_status 로 확인)", s.Step, s.Progress*100)
		}
		return fmt.Errorf("AI 실행 환경을 이 PC에 받는 중입니다 (처음 한 번, 약 5GB · 10~30분): %s %.0f%%. 끝나면 다시 시도하세요 (ai_status 로 확인)", s.Step, s.Progress*100)
	}
	if err := writeAIServerCode(); err != nil {
		return err
	}
	want := aiCodeVersion()
	if st, err := aiServerStatus(); err == nil {
		if v, _ := st["version"].(string); v == want {
			return nil
		}
		// 옛 판 도우미: 끄고 새로
		if resp, err := quick.Post(aiBase()+"/quit", "application/json", nil); err == nil {
			resp.Body.Close()
		}
		time.Sleep(1500 * time.Millisecond)
	}
	py := aiPy(true)
	if _, err := os.Stat(py); err != nil {
		py = aiPy(false)
	}
	cmd, err := startDetachedEnv(py, aiDir(), []string{"MINEMEDIA_AI_DIR=" + aiDir(), "HF_HOME=" + filepath.Join(aiDir(), "models"), "PYTHONIOENCODING=utf-8"},
		filepath.Join(aiDir(), "server", "server.py"))
	if err != nil {
		return fmt.Errorf("AI 도우미를 켜지 못했습니다: %v", err)
	}
	go cmd.Wait()
	for i := 0; i < 120; i++ {
		time.Sleep(500 * time.Millisecond)
		if _, err := aiServerStatus(); err == nil {
			logf("AI 도우미 켜짐")
			return nil
		}
	}
	return errors.New("AI 도우미가 60초 안에 켜지지 않았습니다 (ai\\ai-log.txt 참고)")
}

type aiJobView struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	State    string         `json:"state"`
	Progress float64        `json:"progress"`
	Msg      string         `json:"msg"`
	Result   map[string]any `json:"result"`
	Error    string         `json:"error"`
	Ver      int            `json:"ver"`
}

func aiGetJob(id string) (*aiJobView, error) {
	resp, err := quick.Get(aiBase() + "/job?id=" + id)
	if err != nil {
		return nil, fmt.Errorf("AI 도우미에 연결하지 못했습니다: %v", err)
	}
	defer resp.Body.Close()
	var j aiJobView
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		json.Unmarshal(b, &e)
		return nil, errors.New(e.Error)
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

// 일감을 맡기고 wait 동안 기다림. 안 끝나면 진행 상황과 번호를 돌려줌 (ai_job 으로 이어서).
func aiRun(kind string, args map[string]any, wait time.Duration) ([]any, error) {
	if err := ensureAIServer(); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(map[string]any{"kind": kind, "args": args})
	resp, err := client.Post(aiBase()+"/job", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var r struct{ ID, Error string }
	json.NewDecoder(resp.Body).Decode(&r)
	resp.Body.Close()
	if r.ID == "" {
		return nil, errors.New(r.Error)
	}
	return aiWait(r.ID, wait)
}

func aiWait(id string, wait time.Duration) ([]any, error) {
	c := curCtx()
	if c != nil && c.long {
		wait = 12 * time.Hour // 작업으로 돌고 있으면 끝날 때까지 (진행은 알림으로)
	}
	if c != nil {
		c.jobID = id
	}
	deadline := time.Now().Add(wait)
	ver, lastMsg := -1, ""
	for {
		j, err := aiWaitChange(id, ver, time.Until(deadline))
		if err != nil {
			return nil, err
		}
		ver = j.Ver
		switch j.State {
		case "done":
			return aiFormat(j)
		case "error":
			return nil, errors.New(j.Error)
		case "cancelled":
			return nil, errors.New("이 일감은 취소됐습니다")
		}
		if c != nil && c.report != nil && j.Msg != lastMsg {
			lastMsg = j.Msg
			c.report(j.Msg, j.Progress*100)
		}
		if time.Now().After(deadline) {
			return ok(fmt.Sprintf("아직 하는 중입니다: %s (%.0f%%). 잠시 뒤 ai_job(id=%q) 로 결과를 받으세요 (그만하려면 ai_cancel(id=%q)). (모델을 처음 쓰면 받느라 몇 분 걸릴 수 있음)", j.Msg, j.Progress*100, id, id))
		}
	}
}

// AI 도우미가 그 일감의 상태가 바뀔 때만 답함 (옛 도우미면 0.7초 뒤 그냥 지금 상태)
func aiWaitChange(id string, ver int, max time.Duration) (*aiJobView, error) {
	sec := int(max.Seconds())
	if sec > 25 {
		sec = 25
	}
	if sec < 1 {
		sec = 1
	}
	var j aiJobView
	c := &http.Client{Timeout: time.Duration(sec+10) * time.Second}
	resp, err := c.Get(fmt.Sprintf("%s/job/wait?id=%s&ver=%d&sec=%d", aiBase(), url.QueryEscape(id), ver, sec))
	if err == nil && resp.StatusCode == 404 {
		var e struct{ Error string }
		json.NewDecoder(resp.Body).Decode(&e)
		resp.Body.Close()
		if e.Error != "not found" { // 일감이 없음
			return nil, errors.New(e.Error)
		}
		resp = nil // 옛 도우미 (기다리기 기능 없음)
	}
	if err != nil || resp == nil {
		time.Sleep(700 * time.Millisecond)
		jj, err2 := aiGetJob(id)
		if err2 != nil {
			return nil, err2
		}
		return jj, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, errors.New(e.Error)
	}
	if err := json.NewDecoder(resp.Body).Decode(&j); err != nil {
		return nil, err
	}
	return &j, nil
}

// 결과 → Claude 가 읽기 좋은 모양 (그림이 있으면 함께)
func aiFormat(j *aiJobView) ([]any, error) {
	r := j.Result
	var out []any
	if sp, _ := r["sheet"].(string); sp != "" {
		if b, err := os.ReadFile(sp); err == nil {
			out = append(out, imageC(b, "image/jpeg"))
			os.Remove(sp)
		}
		delete(r, "sheet")
	}
	if j.Kind == "transcribe" {
		var sb strings.Builder
		cur, curT := "", -1.0
		for _, x := range mlist(r, "segments") {
			t, _ := x["start"].(float64)
			if curT < 0 {
				curT = t
			} else if t-curT >= 30 {
				fmt.Fprintf(&sb, "[%s] %s\n", fmtTime(curT), cur)
				cur, curT = "", t
			}
			if cur != "" {
				cur += " "
			}
			cur += mstr(x, "text")
		}
		if cur != "" {
			fmt.Fprintf(&sb, "[%s] %s\n", fmtTime(curT), cur)
		}
		text := sb.String()
		if len([]rune(text)) > 60000 {
			text = string([]rune(text)[:60000]) + "\n…(너무 길어 잘림: start/end 로 나눠 받으세요)"
		}
		delete(r, "segments")
		return append(out, textC(jsonText(r)), textC(text)), nil
	}
	return append(out, textC(jsonText(r))), nil
}

// 영상(유튜브 ID·주소·lv:…) 또는 파일 경로 → AI 도우미가 읽을 원본
func mediaSrc(a argMap, kind string) (string, string, error) {
	if v := a.str("video"); v != "" {
		id, err := vidID(v)
		if err != nil {
			return "", "", err
		}
		var r struct{ URL, Path, Title string }
		if err := appTD.getJSON("/api/mcp/src"+q("id", id, "kind", kind, "h", "360"), &r); err != nil {
			return "", "", err
		}
		if r.Path != "" {
			return r.Path, r.Title, nil
		}
		return r.URL, r.Title, nil
	}
	if p := a.str("path"); p != "" {
		ap, err := absPath(p)
		if err != nil {
			return "", "", err
		}
		if _, err := os.Stat(ap); err != nil {
			return "", "", fmt.Errorf("파일이 없습니다: %s", ap)
		}
		return ap, filepath.Base(ap), nil
	}
	return "", "", errors.New("video(유튜브 영상 ID·주소·lv:…) 또는 path(PC의 동영상·음악 파일)가 필요합니다")
}

func init() {
	pVideo := prop{Name: "video", Type: "string", Desc: "유튜브 영상 ID·주소 또는 내 동영상 'lv:…'"}
	pMedia := prop{Name: "path", Type: "string", Desc: "PC의 동영상·음악 파일 경로 (video 대신). " + pathHint}
	pQueries := func(d string) prop { return prop{Name: "queries", Type: "array", Desc: d} }
	wait := 50 * time.Second

	reg(&tool{Name: "ai_status", Title: "MineMedia AI 상태", ReadOnly: true,
		Desc: "이 PC의 AI 실행 환경(받았는지·받는 중 진행률)·그래픽카드·올라가 있는 모델·최근 일감. AI 도구가 '받는 중'이라고 하면 이걸로 진행을 봄.",
		run: func(a argMap) ([]any, error) {
			s := readAIState()
			out := map[string]any{"setup": s, "folder": aiDir()}
			if aiOff() {
				out["removed_by_user"] = "사용자가 로컬 AI 를 지워 둠 — 저절로 다시 받지 않음. 쓰려면 사용자에게 물어본 뒤 ai_setup"
			}
			if m := prefetchMissing(); len(m) > 0 {
				out["models_not_yet"] = m
			}
			if gpu, drv := nvidiaInfo(); gpu != "" {
				out["gpu"] = gpu + " · 드라이버 " + drv
			}
			if st, err := aiServerStatus(); err == nil {
				out["helper"] = st
			} else {
				out["helper"] = "꺼져 있음 (AI 도구를 부르면 켜짐)"
			}
			return ok(out)
		}})

	reg(&tool{Name: "ai_setup", Title: "MineMedia AI 실행 환경 받기",
		Desc: "AI 기능에 필요한 실행 환경(Python·PyTorch·라이브러리, 약 5GB)을 이 PC에 받기 시작함 (관리자 권한 필요 없음, 따로 돌아서 Claude 를 꺼도 계속). " +
			"이미 있으면 아무것도 안 함. prefetch 를 주면 준비가 끝난 뒤 그 모델들도 미리 받음 (whisper·ast·clap·siglip·cutout·lama·scrfd·arcface·dino·tts·llm·qwenedit).",
		Props: []prop{{Name: "prefetch", Type: "array", Desc: "미리 받을 모델"}, {Name: "repair", Type: "boolean", Desc: "다시 설치 (문제가 있을 때)"}},
		run: func(a argMap) ([]any, error) {
			if a.bool("repair") {
				os.Remove(aiStatePath())
			}
			aiOffClear() // 사용자가 다시 받기로 함
			if !aiReady() {
				if err := startAISetup(); err != nil {
					return nil, err
				}
				return ok("AI 실행 환경 받기를 시작했습니다 (약 5GB, 인터넷 속도에 따라 10~30분). ai_status 로 진행을 볼 수 있습니다. 끝난 뒤 prefetch 로 모델을 미리 받을 수 있습니다.")
			}
			if names := a.strs("prefetch"); len(names) > 0 {
				return aiRun("warmup", map[string]any{"names": names}, 5*time.Second)
			}
			return ok("AI 실행 환경은 이미 준비돼 있습니다.")
		}})

	reg(&tool{Name: "ai_job", Title: "AI 일감 결과 받기·엿보기·하는 중 설정 바꾸기",
		Desc: "오래 걸리는 AI 일감(id)의 결과를 받음. 하는 중에 끼어들기: peek=true 면 기다리지 않고 지금까지 뽑은 장면(최근 n장 모아 보기)·진행·지금 설정을 바로 보여 줌 → " +
			"캡처가 너무 많거나(같은 화면 반복) 적으면(놓침) tune 으로 설정을 바꾸면 지금부터 처리하는 장면에 바로 적용 " +
			"(예: 강의 {\"tracker\":{\"act\":0.15,\"novel\":0.003}} · 순서표 frames 단계 {\"단계id\":{\"threshold\":0.4}} 또는 {\"단계id\":{\"tracker\":{…}}}). 처음부터 크게 잘못됐으면 ai_cancel 하고 설정을 바꿔 다시.",
		Props: []prop{{Name: "id", Type: "string"}, {Name: "wait", Type: "integer", Desc: "최대 몇 초 기다릴지 (기본 50)"},
			{Name: "peek", Type: "boolean", Desc: "기다리지 않고 지금까지의 장면·진행 보기"}, {Name: "n", Type: "integer", Desc: "peek 로 볼 최근 장면 수 (기본 16)"},
			{Name: "tune", Type: "object", Desc: "하는 중에 바꿀 설정"}}, Required: []string{"id"},
		run: func(a argMap) ([]any, error) {
			id, err := a.need("id")
			if err != nil {
				return nil, err
			}
			if t, okk := a.m["tune"].(map[string]any); okk && len(t) > 0 {
				var r map[string]any
				if err := aiCall("POST", "/job/tune", map[string]any{"id": id, "values": t}, &r); err != nil {
					return nil, err
				}
				if !a.bool("peek") {
					return ok(r)
				}
			}
			if a.bool("peek") {
				var r map[string]any
				if err := aiCall("GET", "/job/peek"+q("id", id, "n", fmt.Sprint(a.int("n", 16))), nil, &r); err != nil {
					return nil, err
				}
				var out []any
				if sp, _ := r["sheet"].(string); sp != "" {
					if b, err := os.ReadFile(sp); err == nil {
						out = append(out, imageC(b, "image/jpeg"))
						os.Remove(sp)
					}
					delete(r, "sheet")
				}
				return append(out, textC(jsonText(r))), nil
			}
			return aiWait(id, time.Duration(max(1, min(a.int("wait", 50), 110)))*time.Second)
		}})

	reg(&tool{Name: "media_transcribe", Title: "말 받아 적기 (Whisper)", ReadOnly: true,
		Desc: "영상·음악 파일의 말소리를 이 PC의 Whisper(large-v3)로 받아 적음. 자막이 없는 유튜브 영상, PC 동영상, 녹음 파일에. " +
			"유튜브에 자막이 있으면 td_transcript 가 더 빠름. 1시간 분량이 그래픽카드로 몇 분. 결과는 저장돼 다음엔 바로.",
		Props: []prop{pVideo, pMedia, {Name: "lang", Type: "string", Desc: "말의 언어 코드 (ko·en·ja…, 비우면 자동)"}, {Name: "start", Type: "string"}, {Name: "end", Type: "string"}},
		run: func(a argMap) ([]any, error) {
			src, title, err := mediaSrc(a, "audio")
			if err != nil {
				return nil, err
			}
			args := map[string]any{"src": src, "lang": a.str("lang"), "title": title}
			if a.has("start") {
				args["start"] = a.num("start", 0)
			}
			if a.has("end") {
				args["end"] = a.num("end", 0)
			}
			return aiRun("transcribe", args, wait)
		}})

	reg(&tool{Name: "media_sounds", Title: "소리 찾기 (AST·CLAP)", ReadOnly: true,
		Desc: "영상·음악 파일에서 어떤 소리가 언제 나는지 찾음 (말 말고 소리: 새·자동차·사이렌·박수·개·빗소리·음악 등). " +
			"항상 전체 요약(overview: 많이 나온 소리)을 줌. labels 는 AudioSet 소리 이름(영어, 예: Bird, Car, Siren, Applause, Dog, Rain)으로 구간 찾기, " +
			"queries 는 영어 문장으로 말로 찾기(예: 'birds chirping in a forest', 'car horn honking'). 찾은 구간은 td_frame 등으로 확인할 것.",
		Props: []prop{pVideo, pMedia, {Name: "labels", Type: "array", Desc: "AudioSet 소리 이름 (영어)"}, pQueries("찾을 소리를 묘사한 영어 문장들"), {Name: "top", Type: "integer", Desc: "소리마다 최대 구간 수 (기본 10)"}},
		run: func(a argMap) ([]any, error) {
			src, title, err := mediaSrc(a, "audio")
			if err != nil {
				return nil, err
			}
			return aiRun("sounds", map[string]any{"src": src, "title": title, "labels": a.strs("labels"), "queries": a.strs("queries"), "top": a.int("top", 10)}, wait)
		}})

	reg(&tool{Name: "media_find", Title: "영상에서 장면 찾기 (SigLIP 2)", ReadOnly: true,
		Desc: "영상을 1초에 한 장씩 훑어 말로 장면을 찾음 (예: '강아지', '바다', '칼을 휘두르는 사람', 'red car'). 한국어·영어 다 됨. " +
			"처음엔 영상 전체를 색인하느라 시간이 걸리고(1시간 영상 몇 분) 다음부터는 바로. 찾은 장면 바둑판 그림을 함께 줌 → 맞는지 보고 td_frame 으로 확인.",
		Props: []prop{pVideo, pMedia, pQueries("찾을 장면 (여러 개 가능)"), {Name: "top", Type: "integer", Desc: "찾을 것마다 후보 수 (기본 8)"}},
		run: func(a argMap) ([]any, error) {
			src, title, err := mediaSrc(a, "video")
			if err != nil {
				return nil, err
			}
			return aiRun("scenes", map[string]any{"src": src, "title": title, "queries": a.strs("queries"), "top": a.int("top", 8)}, wait)
		}})

	reg(&tool{Name: "photo_search", Title: "사진 폴더에서 말로 찾기 (SigLIP 2)", ReadOnly: true,
		Desc:     "폴더의 사진들을 색인해(처음 한 번, 바뀐 것만 다시) 말로 찾음 (예: '바다에서 찍은 사진', '강아지', '생일 케이크'). 한국어·영어. 후보 사진 바둑판 그림을 함께 줌.",
		Props:    []prop{{Name: "folder", Type: "string", Desc: "폴더. " + pathHint}, pQueries("찾을 것"), {Name: "deep", Type: "boolean", Desc: "하위 폴더까지 (기본 true)"}, {Name: "top", Type: "integer", Desc: "기본 12"}},
		Required: []string{"folder"},
		run: func(a argMap) ([]any, error) {
			dir, err := absPath(a.str("folder"))
			if err != nil {
				return nil, err
			}
			deep := true
			if a.has("deep") {
				deep = a.bool("deep")
			}
			return aiRun("photos", map[string]any{"folder": dir, "deep": deep, "queries": a.strs("queries"), "top": a.int("top", 12)}, wait)
		}})

	photoTool := func(name, title, desc, kind string, props []prop, req []string, build func(a argMap, p string) (map[string]any, error)) {
		reg(&tool{Name: name, Title: title, Desc: desc, Props: append([]prop{{Name: "path", Type: "string", Desc: "사진 경로. " + pathHint}}, props...), Required: append([]string{"path"}, req...),
			run: func(a argMap) ([]any, error) {
				p, err := absPath(a.str("path"))
				if err != nil {
					return nil, err
				}
				args, err := build(a, p)
				if err != nil {
					return nil, err
				}
				args["path"] = p
				if o := a.str("out"); o != "" {
					if !filepath.IsAbs(o) {
						o = filepath.Join(filepath.Dir(p), o)
					}
					args["out"] = o
				}
				if a.bool("overwrite") {
					if err := needConfirm(a, "결과로 같은 이름의 파일을 덮어씁니다."); err != nil {
						return nil, err
					}
					args["overwrite"] = true
				}
				return aiRun(kind, args, wait)
			}})
	}
	pOut := prop{Name: "out", Type: "string", Desc: "저장할 이름·경로 (비우면 자동으로 새 이름)"}

	photoTool("photo_cutout", "배경 분리 (BiRefNet)",
		"사진에서 사람·물건만 오려냄 (머리카락 경계까지). mode: transparent(배경 투명 PNG, 기본) · blur(배경 흐리게) · color(배경을 한 색으로) · replace(background 사진으로 바꿈) · mask(가림판만). 새 파일로 저장.",
		"cutout", []prop{{Name: "mode", Type: "string", Enum: []string{"transparent", "blur", "color", "replace", "mask"}}, {Name: "color", Type: "string", Desc: "color 일 때 #rrggbb"},
			{Name: "background", Type: "string", Desc: "replace 일 때 배경 사진 경로"}, {Name: "radius", Type: "number", Desc: "blur 정도"}, pOut},
		nil, func(a argMap, p string) (map[string]any, error) {
			m := map[string]any{"mode": a.str("mode"), "color": a.str("color")}
			if a.has("radius") {
				m["radius"] = a.num("radius", 0)
			}
			if bg := a.str("background"); bg != "" {
				bp, err := absPath(bg)
				if err != nil {
					return nil, err
				}
				m["background"] = bp
			}
			return m, nil
		})

	regionItems := map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"},
		"w": map[string]any{"type": "number"}, "h": map[string]any{"type": "number"}, "shape": map[string]any{"type": "string", "enum": []string{"rect", "ellipse"}}}}
	photoTool("photo_erase", "사진에서 지우기 (LaMa)",
		"사진 속 물건·글자·사람·재생 막대 등을 지우고 그 자리를 주변 그림으로 자연스럽게 채움 (원본 해상도). regions 에 지울 곳을 네모/타원으로 (photo_view 로 보고 위치를 잡을 것). 넓은 곳은 photo_genedit 가 더 자연스러울 수 있음. 새 파일로 저장.",
		"erase", []prop{{Name: "regions", Type: "array", Items: regionItems, Desc: "지울 곳들 {x,y,w,h,shape}"}, {Name: "unit", Type: "string", Enum: []string{"px", "pct"}, Desc: "px(원본 픽셀, 기본) | pct(가로·세로 %)"},
			{Name: "grow", Type: "integer", Desc: "지울 곳을 몇 픽셀 넓힐지 (가장자리 남지 않게, 기본 자동)"}, pOut},
		[]string{"regions"}, func(a argMap, p string) (map[string]any, error) {
			rs := a.objs("regions")
			if len(rs) == 0 {
				return nil, errors.New("regions(지울 곳)가 필요합니다")
			}
			m := map[string]any{"regions": rs, "unit": a.str("unit")}
			if a.has("grow") {
				m["grow"] = a.int("grow", 0)
			}
			return m, nil
		})

	photoTool("photo_faces", "얼굴 찾기·가리기 (SCRFD)",
		"사진 속 얼굴을 찾음 (자리·크기). action=mosaic|blur 면 얼굴을 가린 새 파일을 만듦 (공유 전 처리). skip 에 가리지 않을 얼굴 번호(1부터)를 넣을 수 있음.",
		"faces", []prop{{Name: "action", Type: "string", Enum: []string{"list", "mosaic", "blur"}}, {Name: "skip", Type: "array", Items: map[string]any{"type": "integer"}, Desc: "가리지 않을 얼굴 번호"},
			{Name: "threshold", Type: "number", Desc: "얼굴로 볼 기준 (기본 0.5)"}, pOut},
		nil, func(a argMap, p string) (map[string]any, error) {
			m := map[string]any{"action": a.str("action")}
			if arr, okA := a.m["skip"].([]any); okA {
				m["skip"] = arr
			}
			if a.has("threshold") {
				m["threshold"] = a.num("threshold", 0.5)
			}
			return m, nil
		})

	photoTool("photo_genedit", "말로 사진 고치기 (Qwen-Image-Edit)",
		"말로 사진을 고쳐 새로 그림 (예: 머리카락 정리, 하늘을 노을로, 물건 넣기/빼기, 옷 색 바꾸기, 화풍 바꾸기). 이 PC의 그래픽카드로 그려서 1~3분 걸리고, 처음엔 모델(약 30GB)을 받느라 오래 걸림. "+
			"prompt 는 영어 또는 중국어로 구체적으로 (한국어보다 정확). 가려진 얼굴 같은 건 원래 모습이 아니라 AI가 지어낸 것임을 사용자에게 알릴 것. 실제 인물을 속이는 데 쓰지 않음. 새 파일로 저장.",
		"genedit", []prop{{Name: "prompt", Type: "string", Desc: "고칠 내용 (영어 권장)"}, {Name: "steps", Type: "integer", Desc: "그리는 단계 (기본 30, 많을수록 느리고 고움)"},
			{Name: "seed", Type: "integer"}, {Name: "cfg", Type: "number", Desc: "지시를 얼마나 세게 따를지 (기본 4)"}, pOut},
		[]string{"prompt"}, func(a argMap, p string) (map[string]any, error) {
			pr, err := a.need("prompt")
			if err != nil {
				return nil, err
			}
			m := map[string]any{"prompt": pr}
			for _, k := range []string{"steps", "seed", "cfg"} {
				if a.has(k) {
					m[k] = a.num(k, 0)
				}
			}
			return m, nil
		})
}

// 폴더 크기 (받은 양 보기용)
func dirBytes(d string) int64 {
	var n int64
	filepath.Walk(d, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// 트레이(MineMediaTray.exe)를 켬: AI 받기 진행 창·알림을 보여 줌 (이미 켜져 있으면 새로 뜬 것은 바로 끝남)
func startTray() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	t := filepath.Join(filepath.Dir(exe), "MineMediaTray.exe")
	if _, err := os.Stat(t); err != nil {
		return
	}
	if cmd, err := startDetached(t, filepath.Dir(t)); err == nil {
		go cmd.Wait()
	}
}

// --ai-prepare: 트레이의 '받기 시작 / 이어 받기' — 실행 환경이 없거나 모자라면 받고, 있으면 남은 모델을 받음
func runAIPrepare() {
	aiOffClear()
	if !aiReady() {
		startAISetup()
		return
	}
	if err := ensureAIServer(); err != nil {
		logf("--ai-prepare: %v", err)
		return
	}
	if err := aiPrefetch(); err != nil {
		logf("--ai-prepare 모델: %v", err)
	}
}
