package main

// Claude 가 처리한 음성 부탁을 "다음부터 바로" 하도록 남기기 (12-21 사용자: Claude 가 할 필요 없는 일은 앞단이 직접).
// Claude 는 되풀이할 수 있는 일을 끝낸 뒤 대답 맨 끝 줄에 <<남기기>>{JSON}<</남기기>> 를 붙임 → 트레이가 떼어 내고
// "다음부터 바로 할까요?" 를 물어 '네'면 내 명령(필요하면 플러그인도)으로 저장.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const claudeLearnSys = `
되풀이할 수 있는 일(프로그램·폴더·주소 열기, 정해진 키 누르기, pc_* 도구를 같은 값으로 부르기, 플러그인 실행, 음악 찾아 틀기)을 이번에 해냈고 다음에 같은 말이면 판단 없이 똑같이 하면 되는 경우에만, 대답 맨 끝에 한 줄을 더 붙인다 (이 줄은 읽지 않고 프로그램이 떼어 냄):
<<남기기>>{"say":["사용자가 한 말을 다듬은 것", "비슷한 말"],"do":"open|web|keys|type|music|pc|plugin","target":"…","plugin":{…}}<</남기기>>
- say: 1~3개, 바뀌는 자리는 * (예: "* 볼륨 맞춰"). do·target 은 '내 명령' 형식: open=경로·앱, web=주소({}=* 자리), keys=Ctrl+W, type=글자, music=찾을 말, pc={"tool":"pc_…","args":{…}} 를 문자열로(args 의 {} = * 자리), plugin=플러그인 id.
- 도구에 없는 일을 스크립트로 해냈다면 do=plugin, target=새 id, "plugin":{"manifest":{...},"files":{...}} 에 plugin_save 형식 그대로 (비밀번호·토큰·개인 정보는 넣지 않음).
- 질문·검색·요약·날씨처럼 매번 판단이 필요한 일, 확인(confirmed)·관리자 권한이 필요한 일, 실패한 일에는 붙이지 않는다.`

type learnProp struct {
	Say    []string       `json:"say"`
	Do     string         `json:"do"`
	Target string         `json:"target"`
	Plugin map[string]any `json:"plugin,omitempty"`
}

var reLearn = regexp.MustCompile(`(?s)\s*<<남기기>>(.*?)<</남기기>>\s*`)

// 대답에서 남기기 줄을 떼어 냄 (깨진 것은 버림)
func learnSplit(ans string) (string, *learnProp) {
	m := reLearn.FindStringSubmatch(ans)
	if m == nil {
		return ans, nil
	}
	clean := strings.TrimSpace(reLearn.ReplaceAllString(ans, " "))
	var p learnProp
	if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &p) != nil {
		return clean, nil
	}
	return clean, &p
}

// {"tool":"pc_x","args":{}} → 쓸 수 있는 것만 (관리자·확인이 필요한 일은 남기지 않음)
func pcTarget(tg string) (string, map[string]any, error) {
	var t struct {
		Tool string         `json:"tool"`
		Args map[string]any `json:"args"`
	}
	if json.Unmarshal([]byte(tg), &t) != nil || t.Tool == "" {
		return "", nil, errors.New(`PC 설정 대상은 {"tool":"pc_…","args":{…}} 형식이어야 해요`)
	}
	if !strings.HasPrefix(t.Tool, "pc_") || t.Tool == "pc_admin" {
		return "", nil, errors.New("남길 수 없는 도구예요: " + t.Tool)
	}
	if t.Args == nil {
		t.Args = map[string]any{}
	}
	delete(t.Args, "confirmed") // 확인이 필요한 일은 매번 묻게
	return t.Tool, t.Args, nil
}

// 쓸 만한 제안인지 고치고 확인: 사용자가 한 말이 맞게 say 를 채움
func learnCheck(p *learnProp, heard string) (*myCmd, error) {
	if _, ok := myCmdKinds[p.Do]; !ok || p.Do == "claude" {
		return nil, errors.New("남길 수 없는 할 일: " + p.Do)
	}
	c := &myCmd{Do: p.Do, Target: strings.TrimSpace(p.Target)}
	for _, s := range p.Say {
		if s = strings.TrimSpace(voiceNorm(s)); s != "" && len(c.Say) < 3 {
			c.Say = append(c.Say, s)
		}
	}
	h := strings.TrimSpace(voiceNorm(heard))
	if f, _ := findMyCmd(h, []myCmd{*c}); f == nil && h != "" {
		c.Say = append([]string{h}, c.Say...)
	}
	if len(c.Say) == 0 || (c.Target == "" && c.Do != "type") {
		return nil, errors.New("말이나 대상이 비었어요")
	}
	switch c.Do {
	case "pc":
		if _, _, err := pcTarget(c.Target); err != nil {
			return nil, err
		}
	case "keys":
		for _, one := range strings.Split(c.Target, ", ") {
			if _, err := parseKeyCombo(one); err != nil {
				return nil, err
			}
		}
	case "plugin":
		if !rePlugID.MatchString(c.Target) {
			return nil, errors.New("플러그인 id 가 이상해요")
		}
	}
	// 이미 이 말을 쓰는 내 명령이 있으면 겹치지 않게
	cmds := voiceUser().Commands
	for _, s := range c.Say {
		if f, _ := findMyCmd(strings.ReplaceAll(s, "*", "가나다"), cmds); f != nil {
			return nil, fmt.Errorf("'%s' 는 이미 내 명령에 있어요", s)
		}
	}
	return c, nil
}

var rePlugID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,40}$`)

// 대답 뒤에 "다음부터 바로 할까요?" 를 붙이고, '네'면 저장
func learnOffer(ans, say string, p *learnProp, heard string) (string, string) {
	c, err := learnCheck(p, heard)
	if err != nil {
		logf("남기기 제안 버림: %v", err)
		return ans, say
	}
	plug := p.Plugin
	q := fmt.Sprintf("'%s' 라고 하면 다음부터 Claude 없이 바로 할까요", c.Say[0])
	voiceAskQ(q, func() (string, string, error) {
		if c.Do == "plugin" && plug != nil {
			args := map[string]any{"id": c.Target, "manifest": plug["manifest"], "files": plug["files"], "confirmed": true}
			if _, err := pcTool("plugin_save", args); err != nil {
				return "", "", fmt.Errorf("플러그인을 저장하지 못했어요: %v", err)
			}
		}
		u := voiceUser()
		u.Commands = append([]myCmd{*c}, u.Commands...)
		if err := saveVoiceUser(u); err != nil {
			return "", "", err
		}
		logf("남김: %v → %s %s", c.Say, c.Do, clipR(c.Target, 80))
		return fmt.Sprintf("남겨 뒀어요: '%s' (내 명령에서 고칠 수 있어요)", strings.Join(c.Say, "', '")), "남겨 뒀어요. 다음부터는 바로 할게요.", nil
	})
	return ans + "\n다음부터 바로 할까요? (네 / 아니요)", strings.TrimSpace(say + " 다음부터는 제가 바로 하도록 남겨 둘까요?")
}

// 말 앞이나 뒤에 Claude 를 부르면 앞단(내 명령·PC 명령)을 건너뜀:
// "클로드, 소리 30 으로 해 줘" · "클로드한테 물어봐 내일 날씨" · "소리 30 으로, 클로드가 해 줘"
var (
	reClaudeHead = regexp.MustCompile(`^(?i)\s*(클로드|클로이드|클로우드|크로드|claude)\s*(야|아|님|한테|에게|에게서|가|이)?\s*(물어\s*봐|시켜|부탁해)?[,.!?\s]*`)
	reClaudeTail = regexp.MustCompile(`(?i)[,.\s]*(클로드|클로이드|클로우드|크로드|claude)\s*(가|한테|에게|이)?\s*(해\s*줘|해\s*주세요|해|시켜|물어\s*봐|부탁해)?[.!?\s]*$`)
)

func claudeForced(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if loc := reClaudeHead.FindStringIndex(t); loc != nil && loc[1] > 0 {
		if rest := strings.TrimSpace(t[loc[1]:]); rest != "" {
			return rest, true
		}
	}
	if loc := reClaudeTail.FindStringIndex(t); loc != nil && loc[0] > 0 {
		if rest := strings.TrimSpace(t[:loc[0]]); rest != "" {
			return rest, true
		}
	}
	return "", false
}
