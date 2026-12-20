package main

// 음성 명령 → PC 설정·플러그인 (12-20): MineMediaMCP.exe --pc-serve 를 하나 켜 두고 {"tool","args"} 한 줄씩.
//   자주 쓰는 말은 여기서 바로 (PC 소리·음소거·화면 끄기·잠금·다크 모드·밝기·와이파이·블루투스·비행기 모드·가상 화면·전원·되돌리기·PC 상태),
//   그 밖의 PC 일은 Claude 가 pc_* 도구로. 전원 끄기처럼 되돌리기 어려운 일은 "정말 할까요?" → 네/아니요 를 들음.
//   플러그인의 plugin.json "voice" 말은 내 명령처럼 알아들음 (설치 폴더 plugins + %LOCALAPPDATA%\MineMedia\plugins).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var pcSrv struct {
	sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

func pcSrvKill() {
	if pcSrv.cmd != nil && pcSrv.cmd.Process != nil {
		pcSrv.cmd.Process.Kill()
		pcSrv.cmd.Wait()
	}
	pcSrv.cmd, pcSrv.in, pcSrv.out = nil, nil, nil
}

// MineMedia MCP 의 pc_*·plugin_* 도구를 부름 → 결과 글
func pcTool(tool string, args map[string]any) (string, error) {
	exe := aiMCPExe()
	if exe == "" {
		return "", errors.New("PC 설정에는 MineMedia AI 연결 프로그램이 필요해요 (설치 파일에서 'Claude 연결'을 골라 설치)")
	}
	pcSrv.Lock()
	defer pcSrv.Unlock()
	for try := 0; try < 2; try++ {
		if pcSrv.cmd == nil {
			c := exec.Command(exe, "--pc-serve")
			hideCmd(c)
			in, _ := c.StdinPipe()
			out, _ := c.StdoutPipe()
			if err := c.Start(); err != nil {
				return "", fmt.Errorf("PC 설정 도우미를 켜지 못했어요: %v", err)
			}
			pcSrv.cmd, pcSrv.in, pcSrv.out = c, in, bufio.NewReaderSize(out, 1<<20)
		}
		b, _ := json.Marshal(map[string]any{"tool": tool, "args": args})
		if _, err := pcSrv.in.Write(append(b, '\n')); err != nil {
			pcSrvKill()
			continue
		}
		type res struct {
			OK    bool   `json:"ok"`
			Text  string `json:"text"`
			Error string `json:"error"`
		}
		ch := make(chan res, 1)
		rd := pcSrv.out
		go func() {
			l, err := rd.ReadBytes('\n')
			var r res
			if err != nil {
				r.Error = "끊김"
			} else {
				json.Unmarshal(l, &r)
			}
			ch <- r
		}()
		select {
		case r := <-ch:
			if r.Error == "끊김" && try == 0 {
				pcSrvKill()
				continue
			}
			if !r.OK {
				return "", errors.New(r.Error)
			}
			return r.Text, nil
		case <-time.After(90 * time.Second):
			pcSrvKill()
			return "", errors.New("PC 설정이 너무 오래 걸려 그만뒀어요")
		}
	}
	return "", errors.New("PC 설정 도우미를 쓸 수 없어요")
}

// ---------------- 확인 묻기 (네/아니요) ----------------

var voicePending struct {
	sync.Mutex
	what  string
	do    func() (string, string, error)
	until time.Time
}

var askAfterSpeak atomic.Bool // voiceHandleText 가 물음을 읽은 뒤 바로 대답을 들음

// 물음을 걸어 두기만 (글은 부르는 쪽이 만듦)
func voiceAskQ(q string, do func() (string, string, error)) {
	voicePending.Lock()
	voicePending.what, voicePending.do, voicePending.until = q, do, time.Now().Add(25*time.Second)
	voicePending.Unlock()
	askAfterSpeak.Store(true)
}

// q: "PC 를 끌까요" 처럼 물음 끝까지
func voiceAsk(q string, do func() (string, string, error)) (string, string, error) {
	voicePending.Lock()
	voicePending.what, voicePending.do, voicePending.until = q, do, time.Now().Add(25*time.Second)
	voicePending.Unlock()
	askAfterSpeak.Store(true)
	return "정말 " + q + "? (네 / 아니요)", "정말 " + q + "? 네 또는 아니요로 말해 주세요.", nil
}

var (
	reYes = regexp.MustCompile(`^(네|넵|예|응|어|그래|좋아|해|해줘|해 줘|해주세요|해 주세요|진행|진행해|확인|오케이|ok|okay|yes|맞아|그렇게 해|끄세요|꺼|꺼줘|꺼 줘)[.!~ ]*$`)
	reNo  = regexp.MustCompile(`^(아니|아니요|아뇨|아니야|취소|하지 마|하지마|됐어|그만|no|싫어|안 해|안해)`)
)

// 기다리던 확인의 대답이면 처리 (handled=false 면 보통 명령으로, 물음은 버림)
func voiceAnswer(text string) (bool, string, string, error) {
	voicePending.Lock()
	do, what, live := voicePending.do, voicePending.what, time.Now().Before(voicePending.until)
	voicePending.do = nil
	voicePending.Unlock()
	if do == nil || !live {
		return false, "", "", nil
	}
	t := strings.ToLower(voiceNorm(text))
	switch {
	case reYes.MatchString(t):
		m, s, err := do()
		return true, m, s, err
	case reNo.MatchString(t):
		return true, "취소했어요: " + what, "취소했어요.", nil
	}
	return false, "", "", nil
}

// ---------------- 말 → PC 명령 ----------------

var (
	reNum      = regexp.MustCompile(`(\d{1,3})`)
	reDeskN    = regexp.MustCompile(`(\d)번\s*(째\s*)?(가상\s*)?(화면|데스크톱|바탕화면)`)
	reMinLater = regexp.MustCompile(`(\d{1,3})\s*분\s*(뒤|후|있다)`)
)

// PC 명령이면 실행 결과, 아니면 ok=false
func voicePC(text string) (ok bool, msg, say string, err error) {
	t := voiceNorm(text)
	c := compact(t)
	pc := hasAny(c, "pc", "피시", "컴퓨터", "전체", "시스템", "윈도우")
	on := hasAny(c, "켜", "켜줘", "켜기", "켜요", "활성")
	off := hasAny(c, "꺼", "끄기", "끄자", "꺼줘", "꺼요", "비활성")
	call := func(tool string, args map[string]any, done string) (bool, string, string, error) {
		out, err := pcTool(tool, args)
		if err != nil {
			return true, "", "", err
		}
		if done == "" {
			done = clipR(out, 80)
		}
		return true, done, "", nil
	}
	num := -1
	if m := reNum.FindStringSubmatch(c); m != nil {
		num, _ = strconv.Atoi(m[1])
	}
	switch {
	// 소리 (MineMusic 이 아닌 PC 전체: "PC 소리 30", "컴퓨터 소리 키워", "음소거")
	case pc && hasAny(c, "소리", "볼륨", "음량"):
		switch {
		case num >= 0:
			return call("pc_sound", map[string]any{"action": "set", "value": min(100, num)}, fmt.Sprintf("PC 소리 %d", min(100, num)))
		case hasAny(c, "키워", "올려", "크게", "높여"):
			return call("pc_sound", map[string]any{"action": "up"}, "PC 소리를 키웠어요")
		case hasAny(c, "줄여", "내려", "작게", "낮춰"):
			return call("pc_sound", map[string]any{"action": "down"}, "PC 소리를 줄였어요")
		case off:
			return call("pc_sound", map[string]any{"action": "mute"}, "PC 소리를 껐어요")
		case on:
			return call("pc_sound", map[string]any{"action": "unmute"}, "PC 소리를 켰어요")
		}
	case strings.Contains(c, "음소거"):
		if hasAny(c, "해제", "풀어", "꺼") {
			return call("pc_sound", map[string]any{"action": "unmute"}, "음소거를 풀었어요")
		}
		return call("pc_sound", map[string]any{"action": "mute"}, "음소거했어요")
	// 화면
	case hasAny(c, "화면꺼", "모니터꺼", "화면끄", "모니터끄"):
		return call("pc_display", map[string]any{"action": "off"}, "화면을 껐어요")
	case hasAny(c, "잠가", "잠궈", "잠금", "잠그"):
		return call("pc_display", map[string]any{"action": "lock"}, "잠갔어요")
	case hasAny(c, "다크모드", "어두운모드", "다크테마"):
		if off {
			return call("pc_display", map[string]any{"action": "light"}, "밝은 모드로 바꿨어요")
		}
		return call("pc_display", map[string]any{"action": "dark"}, "다크 모드로 바꿨어요")
	case hasAny(c, "라이트모드", "밝은모드", "라이트테마"):
		return call("pc_display", map[string]any{"action": "light"}, "밝은 모드로 바꿨어요")
	case strings.Contains(c, "밝기") && num >= 0:
		return call("pc_display", map[string]any{"action": "brightness", "value": min(100, num)}, fmt.Sprintf("밝기 %d", min(100, num)))
	// 무선
	case hasAny(c, "비행기모드"):
		if off {
			return call("pc_network", map[string]any{"action": "airplane_off"}, "비행기 모드를 껐어요")
		}
		return call("pc_network", map[string]any{"action": "airplane_on"}, "비행기 모드를 켰어요")
	case hasAny(c, "와이파이", "wifi", "wi-fi") && (on || off) && !hasAny(c, "연결", "잡아"):
		if off {
			return call("pc_network", map[string]any{"action": "wifi_off"}, "와이파이를 껐어요")
		}
		return call("pc_network", map[string]any{"action": "wifi_on"}, "와이파이를 켰어요")
	case strings.Contains(c, "블루투스") && (on || off) && !hasAny(c, "연결", "끊어"):
		if off {
			return call("pc_bluetooth", map[string]any{"action": "off"}, "블루투스를 껐어요")
		}
		return call("pc_bluetooth", map[string]any{"action": "on"}, "블루투스를 켰어요")
	// 가상 화면
	case reDeskN.MatchString(t):
		n, _ := strconv.Atoi(reDeskN.FindStringSubmatch(t)[1])
		return call("pc_window", map[string]any{"action": "desktop_goto", "n": n}, fmt.Sprintf("%d번 화면으로", n))
	case hasAny(c, "다음화면", "오른쪽화면", "다음데스크톱", "다음가상"):
		return call("pc_window", map[string]any{"action": "desktop_next"}, "다음 화면으로")
	case hasAny(c, "이전화면", "왼쪽화면", "이전데스크톱", "이전가상", "앞화면"):
		return call("pc_window", map[string]any{"action": "desktop_prev"}, "이전 화면으로")
	case hasAny(c, "새화면", "가상화면만들", "새데스크톱", "화면추가"):
		return call("pc_window", map[string]any{"action": "desktop_new"}, "새 화면을 만들었어요")
	case hasAny(c, "화면모두", "작업보기", "화면다보여", "창모두보여"):
		return call("pc_window", map[string]any{"action": "task_view"}, "작업 보기")
	case hasAny(c, "바탕화면보여", "바탕화면으로"):
		return call("pc_window", map[string]any{"action": "show_desktop"}, "바탕 화면")
	// 전원 (확인)
	case hasAny(c, "끄기취소", "종료취소", "꺼지는거취소", "예약취소"):
		return call("pc_power", map[string]any{"action": "cancel"}, "끄기 예약을 취소했어요")
	case reMinLater.MatchString(c) && hasAny(c, "꺼", "종료", "끄"):
		n, _ := strconv.Atoi(reMinLater.FindStringSubmatch(c)[1])
		m, s, e := voiceAsk(fmt.Sprintf("%d분 뒤에 PC 를 끌까요", n), func() (string, string, error) {
			_, _, _, err := call("pc_power", map[string]any{"action": "shutdown_in", "value": n, "confirmed": true}, "")
			return fmt.Sprintf("%d분 뒤에 꺼져요", n), fmt.Sprintf("%d분 뒤에 꺼져요.", n), err
		})
		return true, m, s, e
	case hasAny(c, "pc꺼", "피시꺼", "컴퓨터꺼", "전원꺼", "시스템종료", "pc종료", "컴퓨터종료", "pc끄", "컴퓨터끄"):
		return voicePower("shutdown", "PC 를 끌까요", "5초 뒤에 꺼져요")
	case hasAny(c, "다시시작", "재부팅", "재시작", "리부팅"):
		return voicePower("restart", "PC 를 다시 시작할까요", "5초 뒤에 다시 시작해요")
	case hasAny(c, "로그아웃"):
		return voicePower("logoff", "로그아웃할까요", "로그아웃해요")
	case hasAny(c, "절전", "잠자기모드", "슬립"):
		return voicePower("sleep", "절전 모드로 들어갈까요", "절전에 들어가요")
	// 되돌리기·상태
	case hasAny(c, "아까대로", "원래대로", "되돌려", "방금거취소"):
		out, err := pcTool("pc_undo", map[string]any{"action": "undo"})
		if err != nil {
			return true, "", "", err
		}
		return true, "되돌렸어요: " + clipR(out, 60), "되돌렸어요.", nil
	case hasAny(c, "pc상태", "컴퓨터상태", "피시상태", "시스템상태"):
		out, err := pcTool("pc_info", map[string]any{})
		if err != nil {
			return true, "", "", err
		}
		s := pcInfoSay(out)
		return true, s, s, nil
	}
	return false, "", "", nil
}

func voicePower(act, what, done string) (bool, string, string, error) {
	m, s, e := voiceAsk(what, func() (string, string, error) {
		if _, err := pcTool("pc_power", map[string]any{"action": act, "confirmed": true}); err != nil {
			return "", "", err
		}
		return done, done + ".", nil
	})
	return true, m, s, e
}

// pc_info 결과 → 읽기 좋은 한두 문장
func pcInfoSay(js string) string {
	var m map[string]any
	if json.Unmarshal([]byte(js), &m) != nil {
		return "상태를 읽지 못했어요."
	}
	n := func(k string) (float64, bool) { v, ok := m[k].(float64); return v, ok }
	var parts []string
	if v, ok := n("cpu_percent"); ok {
		parts = append(parts, fmt.Sprintf("CPU %d퍼센트", int(v)))
	}
	if u, ok := n("ram_used_gb"); ok {
		if t, ok2 := n("ram_total_gb"); ok2 {
			parts = append(parts, fmt.Sprintf("메모리 %.0f기가 중 %.0f기가", t, u))
		}
	}
	if g, ok := m["gpu"].(map[string]any); ok {
		if p, ok := g["percent"].(float64); ok {
			parts = append(parts, fmt.Sprintf("그래픽카드 %d퍼센트", int(p)))
		}
		if tc, ok := g["temp_c"].(float64); ok {
			parts = append(parts, fmt.Sprintf("%d도", int(tc)))
		}
	}
	if b, ok := n("battery_percent"); ok {
		parts = append(parts, fmt.Sprintf("배터리 %d퍼센트", int(b)))
	}
	if len(parts) == 0 {
		return "상태를 읽지 못했어요."
	}
	return "지금 " + strings.Join(parts, ", ") + "예요."
}

// ---------------- 플러그인의 음성 말 ----------------

type plugVoice struct {
	ID, Param, Confirm string
	Say                []string
	Admin              bool
}

func pluginVoiceCmds() []plugVoice {
	cache, _ := os.UserCacheDir()
	dirs := []string{filepath.Join(cache, "MineMedia", "plugins")}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "plugins"))
	}
	off := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(dirs[0], "_disabled.json")); err == nil {
		var l []string
		json.Unmarshal(b, &l)
		for _, x := range l {
			off[x] = true
		}
	}
	seen := map[string]bool{}
	var out []plugVoice
	for _, d := range dirs {
		es, _ := os.ReadDir(d)
		for _, e := range es {
			id := e.Name()
			if !e.IsDir() || strings.HasPrefix(id, "_") || seen[id] || off[id] {
				continue
			}
			b, err := os.ReadFile(filepath.Join(d, id, "plugin.json"))
			if err != nil {
				continue
			}
			seen[id] = true
			var m struct {
				Voice      []string `json:"voice"`
				VoiceParam string   `json:"voice_param"`
				Confirm    string   `json:"confirm"`
				Admin      bool     `json:"admin"`
				Name       string   `json:"name"`
			}
			if json.Unmarshal(trimBOM(b), &m) == nil && len(m.Voice) > 0 {
				if m.Confirm == "" && m.Admin {
					m.Confirm = m.Name + " 실행"
				}
				out = append(out, plugVoice{ID: id, Param: m.VoiceParam, Confirm: m.Confirm, Say: m.Voice, Admin: m.Admin})
			}
		}
	}
	return out
}

func trimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// 플러그인 실행 (확인이 필요하면 묻고)
func runPlugin(id, param, cap, confirm string) (string, string, error) {
	args := map[string]any{}
	if param != "" && cap != "" {
		args[param] = cap
	}
	run := func(confirmed bool) (string, string, error) {
		out, err := pcTool("plugin_run", map[string]any{"id": id, "args": args, "confirmed": confirmed})
		if err != nil {
			return "", "", err
		}
		out = strings.TrimSpace(out)
		return clipR(out, 400), out, nil
	}
	if confirm != "" {
		return voiceAsk(strings.TrimSpace(confirm)+" 할까요", func() (string, string, error) { return run(true) })
	}
	return run(false)
}
