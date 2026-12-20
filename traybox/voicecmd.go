package main

// '내 명령' (12-20 사용자: "내 명령 목록을 편집할 수 있게 단순 텍스트 창이 아닌 입력 모드를")
//   voice.json "commands": [{"say": ["탭 닫아"], "do": "keys", "target": "Ctrl+W"}, …]
//   say: 부르는 말 (여러 개). '*' 는 아무 말 ("유튜브에서 * 찾아" → {} 에 들어감)
//   do: open(프로그램·폴더·파일) · web(주소, {} = 말한 것) · keys(키 누르기, 쉼표로 여러 번) · type(글자 입력) · music(음악 찾아 틀기) · claude(Claude 에게 부탁)
// 내 명령이 기본 명령보다 먼저. 처음에는 브라우저용 몇 개를 넣어 둠 (지우거나 고쳐도 됨).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type myCmd struct {
	Say    []string `json:"say"`
	Do     string   `json:"do"`
	Target string   `json:"target"`
	Off    bool     `json:"off,omitempty"` // 잠시 끔
}

var myCmdKinds = map[string]string{"open": "열기", "web": "웹 주소", "keys": "키 누르기", "type": "글자 입력", "music": "음악 틀기", "claude": "Claude 에게 부탁", "plugin": "플러그인 실행", "pc": "PC 설정"}

func voiceSeedCmds() []myCmd {
	return []myCmd{
		{Say: []string{"네이버에서 * 찾아", "* 검색해"}, Do: "web", Target: "https://search.naver.com/search.naver?query={}"},
		{Say: []string{"구글에서 * 찾아", "구글에서 * 검색해"}, Do: "web", Target: "https://www.google.com/search?q={}"},
		{Say: []string{"유튜브에서 * 찾아", "유튜브에서 * 검색해"}, Do: "web", Target: "https://www.youtube.com/results?search_query={}"},
		{Say: []string{"탭 닫아", "탭 닫기"}, Do: "keys", Target: "Ctrl+W"},
		{Say: []string{"새 탭"}, Do: "keys", Target: "Ctrl+T"},
		{Say: []string{"뒤로", "뒤로 가", "이전 페이지"}, Do: "keys", Target: "Alt+Left"},
		{Say: []string{"앞으로", "앞으로 가"}, Do: "keys", Target: "Alt+Right"},
		{Say: []string{"새로 고침", "새로고침"}, Do: "keys", Target: "F5"},
		{Say: []string{"아래로", "내려", "스크롤 내려"}, Do: "keys", Target: "PageDown"},
		{Say: []string{"위로", "올려", "스크롤 올려"}, Do: "keys", Target: "PageUp"},
		{Say: []string{"맨 위로"}, Do: "keys", Target: "Home"},
		{Say: []string{"맨 아래로"}, Do: "keys", Target: "End"},
		{Say: []string{"* 입력해"}, Do: "type", Target: "{}"},
		{Say: []string{"엔터"}, Do: "keys", Target: "Enter"},
	}
}

func saveVoiceUser(c voiceUserCfg) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(voiceCfgPath(), b, 0644)
}

// 처음 한 번: 예전 이름표(aliases)를 '열기' 명령으로 옮기고 기본 명령 몇 개를 넣음
func voiceCmdsInit() {
	u := voiceUser()
	if u.Seeded {
		return
	}
	var cmds []myCmd
	for k, v := range u.Aliases {
		cmds = append(cmds, myCmd{Say: []string{k}, Do: "open", Target: v})
	}
	u.Commands = append(cmds, voiceSeedCmds()...)
	u.Aliases, u.Seeded = nil, true
	if err := saveVoiceUser(u); err != nil {
		logf("내 명령 처음 저장 실패: %v", err)
	}
}

var (
	reMyTail  = regexp.MustCompile(`(을|를)?(좀)?(해줘|해주세요|해줄래|해요|해|줘|주세요|줄래|요|라)?$`)
	reMyTailX = `\s*(?:을|를)?\s*(?:좀)?\s*(?:해\s*줘|해\s*주세요|해\s*줄래|해요|해|줘|주세요|줄래|요|라)?\s*$`
)

// 말이 이 명령에 맞으면 (맞음, * 자리 말)
func myCmdMatch(text string, say string) (bool, string) {
	say = strings.TrimSpace(say)
	if say == "" {
		return false, ""
	}
	t := voiceNorm(text)
	if !strings.Contains(say, "*") {
		cs, ct := compact(say), compact(t)
		if ct == cs || reMyTail.ReplaceAllString(ct, "") == reMyTail.ReplaceAllString(cs, "") {
			return true, ""
		}
		return false, ""
	}
	parts := strings.Split(say, "*")
	var rx []string
	for _, p := range parts {
		var ws []string
		for _, w := range strings.Fields(p) {
			ws = append(ws, regexp.QuoteMeta(w))
		}
		rx = append(rx, strings.Join(ws, `\s*`))
	}
	pat := `^\s*` + strings.Join(rx, `\s*(.+?)\s*`) + reMyTailX
	re, err := regexp.Compile(pat)
	if err != nil {
		return false, ""
	}
	m := re.FindStringSubmatch(t)
	if m == nil || len(m) < 2 {
		return false, ""
	}
	cap := strings.TrimSpace(m[1])
	for _, j := range []string{"을", "를"} {
		if strings.HasSuffix(cap, j) && len([]rune(cap)) > 2 {
			cap = strings.TrimSpace(strings.TrimSuffix(cap, j))
		}
	}
	return cap != "", cap
}

// 맞는 내 명령 (* 없는 말이 먼저)
func findMyCmd(text string, cmds []myCmd) (*myCmd, string) {
	for _, wild := range []bool{false, true} {
		for i := range cmds {
			if cmds[i].Off {
				continue
			}
			for _, s := range cmds[i].Say {
				if strings.Contains(s, "*") != wild {
					continue
				}
				if ok, cap := myCmdMatch(text, s); ok {
					return &cmds[i], cap
				}
			}
		}
	}
	return nil, ""
}

// 내 명령 실행 → (보일 말, 읽을 말)
func runMyCmd(c *myCmd, cap string) (string, string, error) {
	fill := func(s string, esc bool) string {
		if esc {
			return strings.ReplaceAll(s, "{}", url.QueryEscape(cap))
		}
		return strings.ReplaceAll(s, "{}", cap)
	}
	tg := strings.TrimSpace(c.Target)
	say := ""
	if len(c.Say) > 0 {
		say = c.Say[0]
	}
	switch c.Do {
	case "open":
		if err := shellOpen(fill(tg, false)); err != nil {
			return "", "", fmt.Errorf("'%s' 을(를) 열지 못했어요: %v", say, err)
		}
		return fmt.Sprintf("'%s' 열었어요", strings.ReplaceAll(say, "*", cap)), "", nil
	case "web":
		u := fill(tg, true)
		if !strings.Contains(u, "://") {
			u = "https://" + u
		}
		if err := shellOpen(u); err != nil {
			return "", "", fmt.Errorf("주소를 열지 못했어요: %v", err)
		}
		if cap != "" {
			return "찾아요: " + cap, "", nil
		}
		return "열었어요: " + clipR(u, 50), "", nil
	case "keys":
		if err := sendKeys(tg); err != nil {
			return "", "", err
		}
		return tg + " 눌렀어요", "", nil
	case "type":
		s := fill(tg, false)
		if err := typeText(s); err != nil {
			return "", "", err
		}
		return "입력했어요: " + clipR(s, 40), "", nil
	case "music":
		m, err := voicePlaySearch(fill(tg, false))
		return m, "", err
	case "pc": // 대상 = {"tool":"pc_sound","args":{...}} (Claude 가 처리한 뒤 '남겨 둘까요'로 만들어짐)
		tool, args, err := pcTarget(tg)
		if err != nil {
			return "", "", err
		}
		for k, v := range args {
			if s, ok := v.(string); ok {
				args[k] = fill(s, false)
			}
		}
		out, err := pcTool(tool, args)
		if err != nil {
			return "", "", err
		}
		return "했어요: " + clipR(out, 60), "", nil
	case "plugin": // 대상 = 플러그인 id, * 자리 말은 text 로
		return runPlugin(tg, "text", cap, "")
	case "claude":
		ans, err := claudeAsk(fill(tg, false))
		if err != nil {
			return "", "", err
		}
		ans, _ = learnSplit(ans) // 이미 내 명령이라 남기기는 묻지 않음
		return ans, ans, nil
	}
	return "", "", errors.New("모르는 할 일: " + c.Do)
}

// ---------- 키 이름 ----------

var keyNames = map[string]uint16{
	"enter": 0x0D, "엔터": 0x0D, "esc": 0x1B, "escape": 0x1B, "tab": 0x09, "space": 0x20, "backspace": 0x08, "delete": 0x2E, "del": 0x2E,
	"insert": 0x2D, "home": 0x24, "end": 0x23, "pageup": 0x21, "pagedown": 0x22, "pgup": 0x21, "pgdn": 0x22,
	"up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27, "pause": 0x13, "printscreen": 0x2C, "capslock": 0x14,
	"volumeup": 0xAF, "volumedown": 0xAE, "volumemute": 0xAD, "mute": 0xAD, "medianext": 0xB0, "mediaprev": 0xB1, "mediaplaypause": 0xB3, "playpause": 0xB3,
	"ctrl": 0x11, "control": 0x11, "alt": 0x12, "shift": 0x10, "win": 0x5B, "windows": 0x5B,
	"-": 0xBD, "=": 0xBB, "[": 0xDB, "]": 0xDD, ";": 0xBA, "'": 0xDE, ",": 0xBC, ".": 0xBE, "/": 0xBF, "`": 0xC0, "\\": 0xDC,
}

// "Ctrl+Shift+T" → 가상 키들 (꾸밈키 먼저)
func parseKeyCombo(s string) ([]uint16, error) {
	var out []uint16
	for _, p := range strings.Split(s, "+") {
		k := strings.ToLower(strings.TrimSpace(p))
		if k == "" {
			continue
		}
		if v, ok := keyNames[k]; ok {
			out = append(out, v)
			continue
		}
		r := []rune(strings.ToUpper(k))
		if len(r) == 1 && (r[0] >= 'A' && r[0] <= 'Z' || r[0] >= '0' && r[0] <= '9') {
			out = append(out, uint16(r[0]))
			continue
		}
		if len(r) >= 2 && r[0] == 'F' {
			var n int
			if _, err := fmt.Sscanf(string(r[1:]), "%d", &n); err == nil && n >= 1 && n <= 24 {
				out = append(out, uint16(0x70+n-1))
				continue
			}
		}
		return nil, fmt.Errorf("모르는 키: %s", p)
	}
	if len(out) == 0 {
		return nil, errors.New("누를 키가 없어요")
	}
	return out, nil
}
