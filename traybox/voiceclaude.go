package main

// 음성 명령 2단계: 정해진 명령에 없는 말은 PC 의 Claude Code 에 넘김
//   claude -p "<말>" --output-format json --mcp-config <MineMedia MCP> --allowedTools … --append-system-prompt …
//   → 대답(result)을 작은 창에 보이고 8523 목소리로 읽음. 5분 안에 다시 물으면 --continue 로 이어서.
// Claude Code 설치·로그인은 사용자가 (한 번). 사용량은 사용자의 Claude 요금제에서.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func claudeOn() bool {
	u := voiceUser()
	return u.Claude == nil || *u.Claude
}

// claude 실행 파일 (PATH → 기본 설치 자리 → npm)
func claudeExe() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "claude.exe"),
		filepath.Join(os.Getenv("APPDATA"), "npm", "claude.cmd"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "claude", "claude.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

const claudeSys = `너는 이 사용자의 Windows PC 음성 비서다. 요청은 마이크로 들은 말을 받아 적은 것(Whisper)이라 글자가 틀렸을 수 있으니 뜻을 짐작해서 처리한다.
MineMedia 도구(mcp__minemedia__*)로 음악(MineMusic)·영상(TubeDeck)·사진·화면 녹화·음성 합성 등을 다룰 수 있다. 사용자가 지금 직접 말로 시킨 일이므로 음악·영상을 틀 때 night_ok=true 를 써도 된다.
PC 설정은 pc_* 도구(소리·화면·전원·와이파이·블루투스·창·가상 화면·Windows 설정·프린터·프로그램·파일 정리·정보, 되돌리기 pc_undo)로, 도구에 없는 일은 plugin_list·plugin_run 으로 한다.
확인(confirmed)이 필요한 일은 사용자의 말이 바로 그 일을 하라는 것이면 confirmed=true, 아니면 하지 말고 "하려면 '네, 해 줘'라고 말해 주세요"처럼 대답에서 묻는다 (다음 말이 이어서 온다).
관리자 권한이 필요한 일(pc_admin)·플러그인 만들기(plugin_save)는 먼저 무엇을 왜 하는지 대답에서 묻고, 사용자가 이어서 좋다고 하면 그때 한다. 관리자 일은 화면에 Windows 권한 창이 뜨니 '예'를 눌러 달라고 말한다.
백신·방화벽·UAC 끄기, 계정·비밀번호, 돈·결제, 메시지 보내기, 디스크 지우기는 하지 말고 말로 알려라.
마지막 대답은 한국어로만 학습한 목소리가 소리 내어 읽는다: 한국어로 1~3문장, 말하듯이. 마크다운·목록·표·이모지·주소(URL)는 쓰지 않는다. 영어 이름·낱말은 한글 발음으로 적는다 (예: 스팀, 비티에스, 클로드).`

var claudeRun struct {
	sync.Mutex
	cancel context.CancelFunc
	last   time.Time
}

// 12-20 사용자 PC: "Failed to authenticate: OAuth session expired and could not be refreshed" 를 그대로 보여 주고 8523 이 영어로 읽었음
var errClaudeLogin = errors.New("Claude Code 로그인이 필요해요 (명령 프롬프트에서 claude 를 실행하고 /login, 또는 '내 명령' 창에 1년 토큰 넣기)")

func claudeAuthErr(s string) bool {
	low := strings.ToLower(s)
	for _, w := range []string{"authenticate", "oauth", "login", "log in", "api key", "unauthorized", "401", "credential"} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// ---- 1년짜리 로그인 토큰 (claude setup-token 이 주는 sk-ant-oat01-…) ----
// 넣어 두면 claude 를 부를 때 CLAUDE_CODE_OAUTH_TOKEN 으로 줌 → 평소 로그인이 만료돼도 1년 동안 됨.
// 파일은 Windows DPAPI 로 이 사용자만 풀 수 있게 (%LOCALAPPDATA%\MineMediaTray\claude-token.bin)

func claudeTokenPath() string { return filepath.Join(dataDir, "claude-token.bin") }

func claudeToken() string {
	b, err := os.ReadFile(claudeTokenPath())
	if err != nil {
		return ""
	}
	t, err := secretLoad(b)
	if err != nil {
		logf("Claude 토큰을 풀지 못함: %v", err)
		return ""
	}
	return strings.TrimSpace(string(t))
}

func claudeTokenSet(tok string) error {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		err := os.Remove(claudeTokenPath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !strings.HasPrefix(tok, "sk-ant-") || strings.ContainsAny(tok, " \t\r\n") || len(tok) < 40 {
		return errors.New("토큰 모양이 아니에요 (claude setup-token 이 보여 주는 sk-ant-oat01-… 전체를 붙여 넣어 주세요)")
	}
	b, err := secretSave([]byte(tok))
	if err != nil {
		return err
	}
	return os.WriteFile(claudeTokenPath(), b, 0600)
}

func claudeCancel() {
	claudeRun.Lock()
	if claudeRun.cancel != nil {
		claudeRun.cancel()
	}
	claudeRun.Unlock()
}

func claudeAsk(prompt string) (string, error) {
	exe := claudeExe()
	if exe == "" {
		return "", errors.New("Claude Code 가 설치돼 있지 않아요 (설치하고 한 번 로그인하면 모르는 말도 처리해요)")
	}
	dir := filepath.Join(dataDir, "claude")
	os.MkdirAll(dir, 0755)
	mcp := filepath.Join(dir, "mcp.json")
	if m := aiMCPExe(); m != "" {
		b, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"minemedia": map[string]any{"command": m, "args": []string{}}}}, "", "  ")
		os.WriteFile(mcp, b, 0644)
	}
	tools := []string{"mcp__minemedia", "WebSearch", "WebFetch", "Read", "Glob", "Grep"}
	if voiceUser().ClaudeTools == "full" {
		tools = append(tools, "Bash", "Write", "Edit")
	}
	args := []string{"-p", prompt, "--output-format", "json", "--append-system-prompt", claudeSys + claudeLearnSys, "--allowedTools", strings.Join(tools, ",")}
	if aiMCPExe() != "" {
		args = append(args, "--mcp-config", mcp)
	}
	claudeRun.Lock()
	if time.Since(claudeRun.last) < 5*time.Minute { // 방금 이어서 묻는 말 ("그럼 내일은?")
		args = append(args, "--continue")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	claudeRun.cancel = cancel
	claudeRun.Unlock()
	defer func() {
		cancel()
		claudeRun.Lock()
		claudeRun.cancel = nil
		claudeRun.Unlock()
	}()
	var cmd *exec.Cmd
	if strings.HasSuffix(strings.ToLower(exe), ".cmd") {
		cmd = exec.CommandContext(ctx, "cmd.exe", append([]string{"/c", exe}, args...)...)
	} else {
		cmd = exec.CommandContext(ctx, exe, args...)
	}
	cmd.Dir = dir
	if tok := claudeToken(); tok != "" {
		cmd.Env = append(os.Environ(), "CLAUDE_CODE_OAUTH_TOKEN="+tok)
	}
	hideCmd(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	t0 := time.Now()
	err := cmd.Run()
	logf("Claude %.1f초: %v · %s", time.Since(t0).Seconds(), err, clipR(strings.TrimSpace(errb.String()), 300))
	if ctx.Err() == context.Canceled {
		return "", errors.New("취소했어요")
	}
	if ctx.Err() == context.DeadlineExceeded {
		return "", errors.New("Claude 가 4분 안에 끝내지 못했어요")
	}
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
		Subtype string `json:"subtype"`
	}
	raw := bytes.TrimSpace(out.Bytes())
	if i := bytes.LastIndexByte(raw, '\n'); i >= 0 && !json.Valid(raw) { // 앞에 다른 줄이 섞였으면 마지막 줄
		raw = raw[i+1:]
	}
	if json.Unmarshal(raw, &r) != nil || (r.Result == "" && !r.IsError) {
		msg := strings.TrimSpace(errb.String() + " " + out.String())
		if claudeAuthErr(msg) {
			return "", errClaudeLogin
		}
		if err != nil {
			return "", errors.New("Claude 실행 실패: " + clipR(msg, 120))
		}
		return "", errors.New("Claude 가 대답하지 않았어요")
	}
	claudeRun.Lock()
	claudeRun.last = time.Now()
	claudeRun.Unlock()
	if r.IsError {
		if claudeAuthErr(r.Result) {
			return "", errClaudeLogin
		}
		logf("Claude 오류: %s", clipR(r.Result, 300))
		return "", errors.New("Claude 가 대답하지 못했어요 (" + clipR(strings.TrimSpace(r.Result), 80) + ")")
	}
	return strings.TrimSpace(r.Result), nil
}
