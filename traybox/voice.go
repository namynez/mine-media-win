package main

// 음성 명령 (1단계, 2026-12-20 사용자: "윈도우 시작할 때 실행해서 기다리다가 … 어떤 프로그램 실행해 줘, 어떤 음악 들려줘")
//
//   단축키(기본 Ctrl+Alt+Space) → 마이크로 듣기(말이 끝나면 저절로, 다시 누르면 바로 끝)
//   → AI 도우미 /voice/asr (Whisper, 일감 줄을 거치지 않음) → 글
//   → 정해진 명령이면 PC 가 바로 처리 (Claude 없이):
//        음악: "아이유 노래 틀어 줘", "차트 틀어 줘", "○○ 리스트 틀어 줘", 다음 곡·이전 곡·멈춰·다시 틀어·소리 키워/줄여·볼륨 30
//        프로그램: "메모장 열어 줘", "크롬 켜 줘", "다운로드 폴더 열어" (내 이름표 voice.json → 기본 이름 → 시작 메뉴)
//   → 모르는 말은 아직 알려만 줌 (2단계에서 Claude 에 넘김)
//
// 사용자가 직접 한 말이므로 MCP 의 밤 소리 확인(night_ok)은 하지 않음.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// ---------- 설정 ----------

func voiceOn() bool {
	cfg.Lock()
	defer cfg.Unlock()
	return cfg.Voice == nil || *cfg.Voice
}

// 켜 두었고 로컬 AI 도 있음 (지워 두면 단축키·이름 듣기를 쉼)
func voiceActive() bool { return voiceOn() && aiCur().Phase != "off" }

func setVoice(on bool) {
	cfg.Lock()
	cfg.Voice = &on
	cfg.Unlock()
	saveCfg()
	guiVoiceHotkey()
	logf("음성 명령: %v", on)
}

// 단축키: 기본 Ctrl+Alt+M (1.2.0 의 Ctrl+Alt+Space 는 Claude 데스크톱 앱의 빠른 실행과 겹침 — 12-20 사용자)
// voice.json 의 "hotkey" 로 바꿈: "Ctrl+Alt+M", "Ctrl+Shift+F9", "Win+Alt+V" …
const voiceKeyDefault = "Ctrl+Alt+M"

// 기본 키가 다른 프로그램에 걸려 있으면 차례로 (1.2.1: 사용자 PC 에서 Ctrl+Alt+M 도 이미 쓰임)
var voiceKeyFallback = []string{"Ctrl+Alt+M", "Ctrl+Alt+J", "Ctrl+Alt+K", "Ctrl+Alt+F9", "Ctrl+Shift+F9", "Ctrl+Alt+F12", "Pause"}

// 내 이름표: %LOCALAPPDATA%\MineMediaTray\voice.json  {"hotkey": "Ctrl+Alt+M", "aliases": {"작업 폴더": "D:\\Work"}}
type voiceUserCfg struct {
	Hotkey string `json:"hotkey,omitempty"`
	Voice  string `json:"voice,omitempty"`  // 대답 읽는 목소리 (기본 "8523 학습", AI 도우미 tts 목소리 이름)
	Region string `json:"region,omitempty"` // 날씨 기본 지역 (예: "서울", "수원")
	Speak  *bool  `json:"speak,omitempty"`  // 대답·오류를 목소리로 (기본 켬, 음악 틀기 같은 것은 읽지 않음)
	Claude *bool  `json:"claude,omitempty"` // 모르는 말은 Claude Code 에 (기본 켬)
	// Claude 에게 허락할 일: "basic"(기본: MineMedia 도구·웹 검색·파일 읽기) · "full"(+ 명령 실행·파일 쓰기)
	ClaudeTools string            `json:"claude_tools,omitempty"`
	Commands    []myCmd           `json:"commands,omitempty"`
	Wake        *bool             `json:"wake,omitempty"`      // 이름 불러 깨우기 (기본 켬)
	WakeName    string            `json:"wake_name,omitempty"` // 부르는 이름 (기본 "마인아")
	MicShare    bool              `json:"mic_share,omitempty"` // 다른 앱이 마이크를 쓸 때도 이름 듣기 (기본 끔: 쉼)
	Seeded      bool              `json:"seeded,omitempty"`    // 처음 기본 명령을 넣었음
	Aliases     map[string]string `json:"aliases"`
	Note        string            `json:"설명,omitempty"`
}

// "Ctrl+Alt+M" → (MOD 값, 가상 키, 보기 좋은 이름). 모르면 ok=false
func parseHotkey(s string) (mods, vk uint32, name string, ok bool) {
	var parts []string
	for _, p := range strings.Split(s, "+") {
		p = strings.ToLower(strings.TrimSpace(p))
		switch p {
		case "":
			continue
		case "ctrl", "control", "컨트롤":
			mods |= 0x2
			parts = append(parts, "Ctrl")
		case "alt", "알트":
			mods |= 0x1
			parts = append(parts, "Alt")
		case "shift", "시프트":
			mods |= 0x4
			parts = append(parts, "Shift")
		case "win", "windows", "윈도우":
			mods |= 0x8
			parts = append(parts, "Win")
		default:
			if vk != 0 {
				return 0, 0, "", false
			}
			r := []rune(strings.ToUpper(p))
			switch {
			case len(r) == 1 && (r[0] >= 'A' && r[0] <= 'Z' || r[0] >= '0' && r[0] <= '9'):
				vk = uint32(r[0])
			case p == "space" || p == "스페이스":
				vk = 0x20
			case p == "pause":
				vk = 0x13
			case p == "scrolllock":
				vk = 0x91
			case p == "insert" || p == "ins":
				vk = 0x2D
			case len(r) >= 2 && r[0] == 'F':
				n, err := strconv.Atoi(string(r[1:]))
				if err != nil || n < 1 || n > 24 {
					return 0, 0, "", false
				}
				vk = uint32(0x70 + n - 1)
			default:
				return 0, 0, "", false
			}
			k := string(r)
			if vk == 0x20 {
				k = "Space"
			}
			parts = append(parts, k)
		}
	}
	// 꾸밈키 없는 한 글자는 타자 칠 때 걸리므로 안 됨 (F 키·Pause 등은 됨)
	if vk == 0 || (mods == 0 && (vk < 0x70 || vk > 0x87) && vk != 0x13 && vk != 0x91) {
		return 0, 0, "", false
	}
	return mods, vk, strings.Join(parts, "+"), true
}

// 사용자가 voice.json 에 정한 단축키 (기본값 그대로거나 못 알아보면 "")
func voiceHotkeyUser() string {
	s := voiceUser().Hotkey
	if s == "" {
		return ""
	}
	_, _, n, ok := parseHotkey(s)
	if !ok {
		logf("voice.json 단축키를 알아보지 못함: %q → 기본", s)
		return ""
	}
	if n == voiceKeyDefault {
		return ""
	}
	return n
}

var voiceKeyNow struct {
	sync.Mutex
	name string
}

// 지금 걸린 단축키 이름 (화면에 보임)
func voiceKeyName() string {
	voiceKeyNow.Lock()
	defer voiceKeyNow.Unlock()
	if voiceKeyNow.name == "" {
		return voiceKeyDefault
	}
	return voiceKeyNow.name
}

// voice.json 을 고치면 (메모장으로 저장) 단축키를 다시 걸음
func voiceCfgWatch() {
	var last time.Time
	for {
		if st, err := os.Stat(voiceCfgPath()); err == nil && !st.ModTime().Equal(last) {
			if !last.IsZero() {
				guiVoiceHotkey()
			}
			last = st.ModTime()
		}
		time.Sleep(3 * time.Second)
	}
}

func voiceCfgPath() string { return filepath.Join(dataDir, "voice.json") }

func voiceUser() voiceUserCfg {
	var c voiceUserCfg
	b, err := os.ReadFile(voiceCfgPath())
	if err != nil {
		c = voiceUserCfg{Aliases: map[string]string{},
			Note: "hotkey: 음성 명령 단축키 (예: Ctrl+Alt+M, Ctrl+Shift+F9). region: 날씨 기본 지역 (예: 서울). voice: 대답 목소리 (기본 8523 학습). speak: false 면 읽지 않음. aliases: \"부르는 이름\": \"열 것\" — 프로그램(exe)·폴더·파일·웹 주소. 예: \"작업 폴더\": \"D:\\\\Work\", \"메일\": \"https://mail.google.com\". 고친 뒤 저장하면 바로 씀."}
		bb, _ := json.MarshalIndent(c, "", "  ")
		os.WriteFile(voiceCfgPath(), bb, 0644)
		return c
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}) // 메모장이 붙이는 BOM
	if err := json.Unmarshal(b, &c); err != nil {
		logf("voice.json 읽기 실패: %v", err)
	}
	if c.Aliases == nil {
		c.Aliases = map[string]string{}
	}
	return c
}

// ---------- 상태 (작은 창에 보임) ----------

type voiceState struct {
	Phase  string  // "" · listen · think · done · error
	Level  float64 // 마이크 크기 0~1
	Heard  string  // 받아 적은 말
	Msg    string  // 결과
	Slow   bool    // 알아듣기가 오래 걸림 (처음 모델 준비)
	Claude bool    // Claude 에게 묻는 중
	At     time.Time
}

var vst struct {
	sync.Mutex
	s      voiceState
	gen    int
	stop   chan struct{} // 듣기 끝 (단축키를 다시 누름)
	cancel bool          // 듣기 취소 (작은 창을 누름)
}

func voiceGet() voiceState {
	vst.Lock()
	defer vst.Unlock()
	return vst.s
}

func voiceSet(f func(s *voiceState)) {
	vst.Lock()
	f(&vst.s)
	vst.s.At = time.Now()
	vst.Unlock()
	guiVoiceUpdate()
}

// 단축키를 누름: 듣는 중이면 끝, 아니면 새로 듣기
func voiceToggle() {
	vst.Lock()
	if vst.s.Phase == "listen" && vst.stop != nil {
		close(vst.stop)
		vst.stop = nil
		vst.Unlock()
		return
	}
	if vst.s.Phase == "think" {
		vst.Unlock()
		return
	}
	vst.gen++
	gen := vst.gen
	stop := make(chan struct{})
	vst.stop, vst.cancel = stop, false
	vst.s = voiceState{Phase: "listen", At: time.Now()}
	vst.Unlock()
	guiVoiceUpdate()
	go voiceRun(gen, stop)
	go aiEnsureUp() // 듣는 동안 도우미를 미리 켬
}

// 작은 창을 누름: 듣는 중이면 취소, 아니면 닫기
func voiceDismiss() {
	claudeCancel()
	vst.Lock()
	if vst.s.Phase == "listen" && vst.stop != nil {
		vst.cancel = true
		close(vst.stop)
		vst.stop = nil
	}
	vst.gen++
	vst.s = voiceState{}
	vst.Unlock()
	guiVoiceUpdate()
}

func voiceFinish(gen int, phase, msg string) {
	vst.Lock()
	if vst.gen == gen {
		vst.s.Phase, vst.s.Msg, vst.s.At = phase, msg, time.Now()
	}
	vst.Unlock()
	guiVoiceUpdate()
	if phase == "done" || phase == "error" {
		stay := 4*time.Second + time.Duration(len([]rune(msg)))*120*time.Millisecond // 긴 대답은 읽을 시간만큼
		if stay > 40*time.Second {
			stay = 40 * time.Second
		}
		time.AfterFunc(stay, func() {
			vst.Lock()
			if vst.gen == gen && time.Since(vst.s.At) >= stay-100*time.Millisecond {
				vst.s = voiceState{}
			}
			vst.Unlock()
			guiVoiceUpdate()
		})
	}
}

func voiceRun(gen int, stop chan struct{}) {
	finish := func(phase, msg string) { voiceFinish(gen, phase, msg) }
	pcm, err := micListen(stop, func(lv float64) {
		vst.Lock()
		if vst.gen == gen {
			vst.s.Level = lv
		}
		vst.Unlock()
		guiVoiceUpdate()
	})
	vst.Lock()
	cancelled := vst.cancel || vst.gen != gen
	if vst.stop == stop {
		vst.stop = nil
	}
	vst.Unlock()
	if cancelled {
		return
	}
	if err != nil {
		logf("마이크: %v", err)
		finish("error", err.Error())
		return
	}
	if len(pcm) < 16000*2/2 { // 0.5초도 안 됨
		finish("error", "말소리를 듣지 못했어요")
		return
	}
	voiceSet(func(s *voiceState) { s.Phase, s.Level = "think", 0 })
	slow := time.AfterFunc(3*time.Second, func() {
		vst.Lock()
		if vst.gen == gen && vst.s.Phase == "think" {
			vst.s.Slow = true
		}
		vst.Unlock()
		guiVoiceUpdate()
	})
	text, err := voiceASR(pcm)
	slow.Stop()
	if err != nil {
		logf("음성 받아 적기: %v", err)
		finish("error", err.Error())
		return
	}
	voiceHandleText(gen, text)
}

// 이름을 부르며 명령까지 한 번에 말함 ("마인아, 오늘 날씨 알려 줘") → 바로 처리
func voiceStartText(text string) {
	vst.Lock()
	if vst.s.Phase == "listen" || vst.s.Phase == "think" {
		vst.Unlock()
		return
	}
	vst.gen++
	gen := vst.gen
	vst.s = voiceState{Phase: "think", Heard: text, At: time.Now()}
	vst.Unlock()
	guiVoiceUpdate()
	go voiceHandleText(gen, text)
}

func voiceHandleText(gen int, text string) {
	finish := func(phase, msg string) { voiceFinish(gen, phase, msg) }
	text = strings.TrimSpace(text)
	vst.Lock()
	if vst.gen == gen {
		vst.s.Heard = text
	}
	vst.Unlock()
	if text == "" {
		finish("error", "무슨 말인지 알아듣지 못했어요")
		voiceSpeak("무슨 말인지 알아듣지 못했어요.")
		return
	}
	msg, say, err := voiceDo(text)
	logf("음성 명령 %q → %s %v", text, clipR(msg, 200), err)
	vst.Lock()
	live := vst.gen == gen // 그사이 작은 창을 눌러 취소했으면 읽지 않음
	vst.Unlock()
	if err != nil {
		finish("error", err.Error())
		if live {
			voiceSpeak(voiceSpokenErr(err.Error()))
		}
		return
	}
	finish("done", msg)
	if live {
		if askAfterSpeak.Swap(false) { // "정말 끌까요?" → 읽고 나서 바로 대답을 들음
			voiceSpeakThen(say, func() { time.Sleep(200 * time.Millisecond); voiceToggle() })
		} else {
			voiceSpeak(say)
		}
	}
}

// ---------- 받아 적기 (AI 도우미) ----------

var voiceHTTP = &http.Client{Timeout: 120 * time.Second}

func voiceASR(pcm []byte) (string, error) { return voiceASRq(pcm, false) }

// quiet: 이름 듣기 — 받아 적은 말을 AI 도우미 기록에 남기지 않음
func voiceASRq(pcm []byte, quiet bool) (string, error) {
	switch aiCur().Phase {
	case "none":
		return "", errors.New("음성 명령에는 MineMedia AI 가 필요해요 (설치 파일에서 'Claude 연결'을 골라 설치)")
	case "idle", "error", "setup":
		return "", errors.New("MineMedia AI 가 아직 준비되지 않았어요 (트레이 창의 MineMedia AI 에서 받기)")
	}
	if err := aiEnsureUp(); err != nil {
		return "", err
	}
	for try := 0; try < 2; try++ {
		u := "http://127.0.0.1:37891/voice/asr?lang=ko"
		if quiet {
			u += "&quiet=1"
		}
		resp, err := voiceHTTP.Post(u, "application/octet-stream", bytes.NewReader(pcm))
		if err != nil {
			return "", fmt.Errorf("AI 도우미에 연결하지 못했어요: %v", err)
		}
		var r struct{ Text, Error string }
		json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if resp.StatusCode == 404 && try == 0 { // 새 판을 설치했는데 옛 판 도우미가 떠 있음 → 다시 켬
			logf("AI 도우미가 옛 판이라 다시 켬")
			if q, err := aiClient.Post("http://127.0.0.1:37891/quit", "application/json", strings.NewReader("{}")); err == nil {
				q.Body.Close()
			}
			for i := 0; i < 20 && aiHelperUp(); i++ {
				time.Sleep(250 * time.Millisecond)
			}
			if err := aiEnsureUp(); err != nil {
				return "", err
			}
			continue
		}
		if r.Error != "" {
			return "", errors.New(r.Error)
		}
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("받아 적기 실패 (%d)", resp.StatusCode)
		}
		return r.Text, nil
	}
	return "", errors.New("AI 도우미가 음성 명령을 모르는 옛 판이에요 (MineMedia 를 새로 설치해 주세요)")
}

// ---------- 말 → 명령 ----------

type voiceCmd struct {
	Kind string // next·prev·pause·play·volup·voldown·volset·music·chart·list·open·unknown
	Arg  string
	N    int
}

var (
	reVoicePunct = regexp.MustCompile(`[.,!?~…"'“”‘’·]+`)
	reSpaces     = regexp.MustCompile(`\s+`)
	// 끝에 붙는 부탁 말 (붙여 쓴 글에서): "틀어줘", "들려주세요", "재생해 줄래"
	rePlayTail = regexp.MustCompile(`(을|를)?(좀|한번|한곡)*(틀어|들려|재생해|재생|플레이해|플레이)(줘|줄래|주세요|줘요|줄래요|봐|라|요)?$`)
	reOpenTail = regexp.MustCompile(`(을|를)?(좀)?(열어|실행해|실행시켜|실행|켜|띄워|시작해)(줘|줄래|주세요|줘요|줄래요|봐|라|요)?$`)
	reVolNum   = regexp.MustCompile(`(볼륨|소리|음량)(을|를)?(\d{1,3})`)
)

func voiceNorm(s string) string {
	s = reVoicePunct.ReplaceAllString(s, " ")
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func compact(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

func hasAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// 말에서 앞뒤 군말을 뺀 이름 ("저 아이유의 노래" → "아이유")
func voiceStrip(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"마인아 ", "저기 ", "음 ", "어 ", "그 ", "좀 "} {
		s = strings.TrimPrefix(s, p)
	}
	words := strings.Fields(s)
	var keep []string
	for _, w := range words {
		switch w {
		case "좀", "노래", "노래를", "노래들", "음악", "음악을", "곡", "곡을", "거", "것", "걸", "아무", "한번", "한 번":
			continue
		}
		w = strings.TrimSuffix(w, "의")
		keep = append(keep, w)
	}
	return strings.TrimSpace(strings.Join(keep, " "))
}

func parseVoice(text string) voiceCmd {
	t := voiceNorm(text)
	c := compact(t)
	cc := strings.ReplaceAll(c, "좀", "") // "소리 좀 키워 줘"
	// 1) 재생 조작 (짧은 말)
	switch {
	case hasAny(c, "다음곡", "다음노래", "다음거", "넘겨", "스킵", "건너뛰"):
		return voiceCmd{Kind: "next"}
	case hasAny(c, "이전곡", "이전노래", "앞곡", "앞노래", "전곡으로", "이전거"):
		return voiceCmd{Kind: "prev"}
	}
	if m := reVolNum.FindStringSubmatch(c); m != nil {
		n, _ := strconv.Atoi(m[3])
		return voiceCmd{Kind: "volset", N: min(100, n)}
	}
	switch {
	case hasAny(cc, "소리키워", "소리크게", "볼륨올려", "볼륨키워", "볼륨높여", "소리높여", "크게해", "소리올려"):
		return voiceCmd{Kind: "volup"}
	case hasAny(cc, "소리줄여", "소리작게", "볼륨내려", "볼륨줄여", "볼륨낮춰", "소리낮춰", "작게해", "소리내려"):
		return voiceCmd{Kind: "voldown"}
	}
	if len([]rune(c)) <= 12 && hasAny(c, "멈춰", "멈춤", "정지", "그만", "스톱", "중지", "음악꺼", "노래꺼", "음악끄", "노래끄") {
		return voiceCmd{Kind: "pause"}
	}
	if hasAny(c, "다시틀어", "계속틀어", "다시재생", "계속재생", "이어서틀어", "이어서재생") || c == "재생" || c == "재생해" || c == "재생해줘" || c == "틀어" || c == "틀어줘" {
		return voiceCmd{Kind: "play"}
	}
	// 날씨: "오늘 날씨 알려 줘", "내일 부산 날씨 어때", "주말 날씨"
	if strings.Contains(c, "날씨") {
		day := 0
		switch {
		case strings.Contains(c, "모레"):
			day = 2
		case strings.Contains(c, "내일"):
			day = 1
		}
		place := t
		if i := strings.Index(place, "날씨"); i >= 0 {
			place = place[:i]
		}
		var keep []string
		for _, w := range strings.Fields(place) {
			w = strings.TrimSuffix(strings.TrimSuffix(w, "의"), "은")
			switch w {
			case "오늘", "내일", "모레", "지금", "현재", "좀", "마인아", "저기", "오늘의", "이번":
				continue
			}
			keep = append(keep, w)
		}
		return voiceCmd{Kind: "weather", Arg: strings.Join(keep, " "), N: day}
	}
	// 2) 음악 틀기
	if m := rePlayTail.FindString(c); m != "" {
		q := cutTail(t, len([]rune(m)))
		raw := compact(q)
		q = voiceStrip(q)
		qc := compact(q)
		switch {
		case qc == "" || qc == "음악" || qc == "노래":
			return voiceCmd{Kind: "play"}
		case hasAny(raw, "차트", "인기곡", "인기순위", "탑100", "top100", "탑백", "멜론차트", "요즘노래", "최신곡", "최신노래"):
			return voiceCmd{Kind: "chart"}
		case strings.HasSuffix(qc, "리스트") || strings.HasSuffix(qc, "목록"):
			name := strings.TrimSpace(q)
			for _, s := range []string{"플레이리스트", "리스트", "목록"} {
				name = strings.TrimSpace(strings.TrimSuffix(name, s))
			}
			name = strings.TrimSpace(strings.TrimPrefix(name, "내 "))
			if name == "내" {
				name = ""
			}
			return voiceCmd{Kind: "list", Arg: name}
		}
		return voiceCmd{Kind: "music", Arg: q}
	}
	// 3) 프로그램·폴더 열기
	if m := reOpenTail.FindString(c); m != "" {
		name := voiceStripOpen(cutTail(t, len([]rune(m))))
		if nc := compact(name); nc == "음악" || nc == "노래" {
			return voiceCmd{Kind: "play"}
		}
		if name != "" {
			return voiceCmd{Kind: "open", Arg: name}
		}
	}
	return voiceCmd{Kind: "unknown", Arg: t}
}

// 띄어 쓴 말 t 의 끝에서 (빈칸 빼고) n 글자를 뗌
func cutTail(t string, n int) string {
	r := []rune(t)
	i := len(r)
	for i > 0 && n > 0 {
		i--
		if !unicode.IsSpace(r[i]) {
			n--
		}
	}
	return strings.TrimSpace(string(r[:i]))
}

func voiceStripOpen(s string) string {
	for _, p := range []string{"마인아 ", "저기 ", "음 ", "좀 "} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), " 좀"))
}

// ---------- 명령 처리 ----------

// 화면에 보일 말, 목소리로 읽을 말 (""이면 읽지 않음: 음악을 틀거나 창을 여는 것은 그 자체가 대답)
func voiceDo(text string) (string, string, error) {
	if handled, m, s, err := voiceAnswer(text); handled { // "정말 끌까요?" 의 대답
		return m, s, err
	}
	if rest, ok := claudeForced(text); ok { // "클로드, ○○ 해 줘": 앞단을 건너뛰고 Claude 에게 (12-21 사용자)
		if !claudeOn() || claudeExe() == "" {
			return "", "", errors.New("Claude 를 쓸 수 없어요 (내 명령 창에서 Claude 켜기·설치 확인)")
		}
		voiceSet(func(s *voiceState) { s.Claude = true })
		ans, err := claudeAsk(rest)
		if err != nil {
			return "", "", err
		}
		ans, _ = learnSplit(ans) // 일부러 Claude 에게 시킨 일은 남기기를 묻지 않음
		return ans, ans, nil
	}
	if mc, cap := findMyCmd(text, voiceUser().Commands); mc != nil { // 내 명령이 먼저
		return runMyCmd(mc, cap)
	}
	for _, p := range pluginVoiceCmds() { // 플러그인이 정한 말
		for _, s := range p.Say {
			if ok, cap := myCmdMatch(text, s); ok {
				return runPlugin(p.ID, p.Param, cap, p.Confirm)
			}
		}
	}
	if ok, m, s, err := voicePC(text); ok { // PC 설정
		return m, s, err
	}
	c := parseVoice(text)
	quiet := func(m string, err error) (string, string, error) { return m, "", err }
	switch c.Kind {
	case "next", "prev", "pause", "play":
		names := map[string]string{"next": "다음 곡으로 넘겼어요", "prev": "이전 곡으로 갔어요", "pause": "멈췄어요", "play": "다시 틀어요"}
		if c.Kind == "play" && !mmUp() {
			return quiet(voicePlayChart())
		}
		if _, err := mmPlayer(c.Kind, nil); err != nil {
			if c.Kind == "play" { // 창이 닫혀 틀던 곡이 없음 → 차트
				return quiet(voicePlayChart())
			}
			return "", "", err
		}
		return names[c.Kind], "", nil
	case "volup", "voldown", "volset":
		v := c.N
		if c.Kind != "volset" {
			st, err := mmPlayer("state", nil)
			if err != nil {
				return "", "", err
			}
			cur, _ := st["volume"].(float64)
			d := 10.0
			if c.Kind == "voldown" {
				d = -10
			}
			v = int(max(0, min(100, cur+d)))
		}
		if _, err := mmPlayer("volume", v); err != nil {
			return "", "", err
		}
		return fmt.Sprintf("소리 %d", v), "", nil
	case "chart":
		return quiet(voicePlayChart())
	case "list":
		return quiet(voicePlayList(c.Arg))
	case "music":
		return quiet(voicePlaySearch(c.Arg))
	case "open":
		m, err := voiceOpen(c.Arg)
		if err != nil && claudeOn() && claudeExe() != "" { // 못 찾은 것은 Claude 에게 ("붉은사막 실행해 줘")
			return voiceClaude(text)
		}
		return m, "", err
	case "weather":
		return voiceWeather(c.Arg, c.N)
	}
	if claudeOn() {
		return voiceClaude(text)
	}
	return "", "", fmt.Errorf("아직 모르는 명령이에요: \"%s\"", clipR(c.Arg, 40))
}

func voiceClaude(text string) (string, string, error) {
	voiceSet(func(s *voiceState) { s.Claude = true })
	ans, err := claudeAsk(text)
	if err != nil {
		return "", "", err
	}
	ans, prop := learnSplit(ans)
	if prop != nil {
		m, s := learnOffer(ans, ans, prop, text)
		return m, s, nil
	}
	return ans, ans, nil
}

// 오류 글을 읽기 좋게 (괄호 속 안내는 빼고)
func voiceSpokenErr(s string) string {
	if i := strings.Index(s, " ("); i > 0 {
		s = s[:i]
	}
	if !mostlyKorean(s) {
		return ""
	}
	if strings.HasPrefix(s, "아직 모르는 명령") {
		return "아직 모르는 명령이에요."
	}
	return strings.TrimSuffix(s, ".") + "."
}

// 글자 중 한글이 40% 넘음 (숫자·문장부호는 안 셈)
func mostlyKorean(s string) bool {
	h, n := 0, 0
	for _, c := range s {
		if c >= 0xAC00 && c <= 0xD7A3 {
			h++
			n++
		} else if unicode.IsLetter(c) {
			n++
		}
	}
	return n > 0 && h*10 > n*4
}

// ---------- 목소리로 읽기 (AI 도우미 /voice/say → wav → 재생) ----------

var (
	speakMu  sync.Mutex
	speaking atomic.Bool
	speakEnd atomic.Int64
)

func voiceSpeak(text string) { voiceSpeakThen(text, nil) }

// 읽고 나서 after (읽지 않게 해 두었으면 바로)
func voiceSpeakThen(text string, after func()) {
	text = strings.TrimSpace(text)
	done := func() {
		if after != nil {
			go after()
		}
	}
	if text == "" {
		done()
		return
	}
	if !mostlyKorean(text) { // 한국어로 학습한 목소리가 영어 오류 글을 읽으면 알 수 없는 말이 됨 → 작은 창에만
		logf("읽지 않음 (한국어가 아님): %s", clipR(text, 80))
		done()
		return
	}
	u := voiceUser()
	if u.Speak != nil && !*u.Speak {
		done()
		return
	}
	voice := u.Voice
	if voice == "" {
		voice = "8523 학습"
	}
	go func() {
		speakMu.Lock() // 하나씩 차례로
		defer speakMu.Unlock()
		defer done()
		speaking.Store(true) // 읽는 동안은 이름 듣기를 쉼 (스피커 소리를 다시 듣지 않게)
		defer func() { speaking.Store(false); speakEnd.Store(time.Now().UnixMilli()) }()
		if err := aiEnsureUp(); err != nil {
			logf("읽기: %v", err)
			return
		}
		b, _ := json.Marshal(map[string]any{"text": text, "voice": voice, "lang": "ko"})
		resp, err := voiceHTTP.Post("http://127.0.0.1:37891/voice/say", "application/json", bytes.NewReader(b))
		if err != nil {
			logf("읽기: %v", err)
			return
		}
		var r struct{ Path, Error string }
		json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if r.Path == "" {
			logf("읽기 실패 (%d): %s", resp.StatusCode, r.Error)
			return
		}
		playWav(r.Path)
	}()
}

// ---------- MineMusic ----------

const mmBase = "http://127.0.0.1:37851"

var mmHTTP = &http.Client{Timeout: 40 * time.Second}

func mmUp() bool {
	resp, err := client.Get(mmBase + "/api/mcp/hold")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// 꺼져 있으면 창 없이 켬 (곡을 틀 때 화면이 열림)
func mmEnsure() error {
	if mmUp() {
		return nil
	}
	a, _ := appByKey("music")
	if !isInstalled(a) {
		return errors.New("MineMusic 이 설치돼 있지 않아요")
	}
	if err := startArgs(exePath(a), "--mcp"); err != nil {
		return fmt.Errorf("MineMusic 을 켜지 못했어요: %v", err)
	}
	for i := 0; i < 100; i++ {
		time.Sleep(250 * time.Millisecond)
		if mmUp() {
			return nil
		}
	}
	return errors.New("MineMusic 이 켜지지 않았어요")
}

func mmGet(path string, out any) error {
	if err := mmEnsure(); err != nil {
		return err
	}
	resp, err := mmHTTP.Get(mmBase + path)
	if err != nil {
		return fmt.Errorf("MineMusic 에 연결하지 못했어요: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("MineMusic: %s", clipR(strings.TrimSpace(string(b)), 120))
	}
	return json.Unmarshal(b, out)
}

// 화면(JS)에 동작 보내기 (/api/mcp/ui/call)
func mmUI(op string, args any, open bool) (map[string]any, error) {
	if err := mmEnsure(); err != nil {
		return nil, err
	}
	allowFg()
	b, _ := json.Marshal(map[string]any{"role": "main", "op": op, "args": args, "open": open, "timeout": 20})
	resp, err := mmHTTP.Post(mmBase+"/api/mcp/ui/call", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("MineMusic 에 연결하지 못했어요: %v", err)
	}
	defer resp.Body.Close()
	var r struct {
		Result map[string]any `json:"result"`
		Error  string         `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode == 409 {
		return nil, errors.New("MineMusic 창이 열려 있지 않아요 (틀고 있는 곡이 없음)")
	}
	if r.Error != "" {
		return nil, errors.New(r.Error)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("MineMusic 이 대답하지 않았어요 (%d)", resp.StatusCode)
	}
	return r.Result, nil
}

func mmPlayer(action string, val any) (map[string]any, error) {
	if !mmUp() {
		return nil, errors.New("MineMusic 이 꺼져 있어요")
	}
	args := map[string]any{"action": action}
	if val != nil {
		args["value"] = val
	}
	return mmUI("player", args, false)
}

func mmLoad(songs []map[string]any, queue map[string]any) error {
	if len(songs) == 0 {
		return errors.New("틀 곡이 없어요")
	}
	if len(songs) > 100 {
		songs = songs[:100]
	}
	_, err := mmUI("load", map[string]any{"songs": songs, "queue": queue, "i": 0}, true)
	return err
}

func jsonSongs(v any) []map[string]any {
	var out []map[string]any
	if arr, ok := v.([]any); ok {
		for _, x := range arr {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func songLabel(s map[string]any) string {
	t, _ := s["title"].(string)
	a, _ := s["artist"].(string)
	if a != "" {
		return a + " - " + t
	}
	return t
}

func voicePlayChart() (string, error) {
	var r map[string]any
	if err := mmGet("/api/list?src=top100", &r); err != nil {
		return "", err
	}
	songs := jsonSongs(r["songs"])
	if err := mmLoad(songs, map[string]any{"id": "voice", "title": "음성 명령: 멜론 TOP 100", "kind": "now"}); err != nil {
		return "", err
	}
	return fmt.Sprintf("멜론 차트를 틀어요 (%d곡)", len(songs)), nil
}

func voicePlayList(name string) (string, error) {
	var ls []map[string]any
	var raw any
	if err := mmGet("/api/lists", &raw); err != nil {
		return "", err
	}
	ls = jsonSongs(raw)
	want := compact(name)
	best, bestScore := map[string]any(nil), 0
	for _, l := range ls {
		n, _ := l["name"].(string)
		nc := compact(n)
		sc := 0
		switch {
		case want == "" && (l["id"] == "my"):
			sc = 3
		case nc == want:
			sc = 3
		case want != "" && (strings.Contains(nc, want) || strings.Contains(want, nc)):
			sc = 2
		}
		if sc > bestScore {
			best, bestScore = l, sc
		}
	}
	if best == nil {
		var names []string
		for _, l := range ls {
			if n, _ := l["name"].(string); n != "" {
				names = append(names, n)
			}
		}
		return "", fmt.Errorf("'%s' 리스트를 찾지 못했어요 (있는 것: %s)", name, clipR(strings.Join(names, ", "), 60))
	}
	id, _ := best["id"].(string)
	lname, _ := best["name"].(string)
	var arr any
	if err := mmGet("/api/lists/get?id="+url.QueryEscape(id), &arr); err != nil {
		return "", err
	}
	songs := jsonSongs(arr)
	if len(songs) == 0 {
		return "", fmt.Errorf("'%s' 리스트가 비어 있어요", lname)
	}
	qid := "list:" + id
	if id == "my" {
		qid = "my"
	}
	if err := mmLoad(songs, map[string]any{"id": qid, "title": lname, "kind": "my"}); err != nil {
		return "", err
	}
	return fmt.Sprintf("'%s' 리스트를 틀어요 (%d곡)", lname, len(songs)), nil
}

func voicePlaySearch(q string) (string, error) {
	var r map[string]any
	if err := mmGet("/api/search?q="+url.QueryEscape(q), &r); err != nil {
		return "", err
	}
	songs := jsonSongs(r["songs"])
	// 가수 이름만 말했으면 그 가수의 인기곡
	if ar := jsonSongs(r["artists"]); len(ar) > 0 {
		n, _ := ar[0]["name"].(string)
		if id, _ := ar[0]["id"].(string); id != "" && compact(n) == compact(q) {
			var ra map[string]any
			if err := mmGet("/api/artist?id="+url.QueryEscape(id), &ra); err == nil {
				if s := jsonSongs(ra["songs"]); len(s) > 0 {
					if err := mmLoad(s, map[string]any{"id": "voice", "title": "음성 명령: " + n, "kind": "now"}); err != nil {
						return "", err
					}
					return fmt.Sprintf("%s 노래를 틀어요 (%d곡)", n, len(s)), nil
				}
			}
		}
	}
	if len(songs) == 0 {
		return "", fmt.Errorf("'%s' 로 찾은 곡이 없어요", q)
	}
	if err := mmLoad(songs, map[string]any{"id": "voice", "title": "음성 명령: " + q, "kind": "now"}); err != nil {
		return "", err
	}
	return "틀어요: " + songLabel(songs[0]), nil
}

// ---------- 프로그램·폴더 열기 ----------

// 기본 이름 (Windows 에 늘 있거나 App Paths 로 찾히는 것)
var voiceBuiltin = []struct {
	names  []string
	target string
	label  string
}{
	{[]string{"메모장", "노트패드"}, "notepad.exe", "메모장"},
	{[]string{"계산기"}, "calc.exe", "계산기"},
	{[]string{"그림판"}, "mspaint.exe", "그림판"},
	{[]string{"탐색기", "파일탐색기", "내pc", "내컴퓨터"}, "explorer.exe", "파일 탐색기"},
	{[]string{"작업관리자"}, "taskmgr.exe", "작업 관리자"},
	{[]string{"설정", "윈도우설정", "windows설정"}, "ms-settings:", "Windows 설정"},
	{[]string{"제어판"}, "control.exe", "제어판"},
	{[]string{"명령프롬프트", "cmd", "커맨드"}, "cmd.exe", "명령 프롬프트"},
	{[]string{"파워셸", "powershell"}, "powershell.exe", "PowerShell"},
	{[]string{"캡처도구", "캡쳐도구", "화면캡처", "화면캡쳐"}, "ms-screenclip:", "화면 캡처"},
	{[]string{"다운로드", "다운로드폴더", "다운로드한파일"}, "shell:Downloads", "다운로드 폴더"},
	{[]string{"문서", "문서폴더", "내문서"}, "shell:Personal", "문서 폴더"},
	{[]string{"사진폴더", "사진", "내사진", "그림폴더"}, "shell:My Pictures", "사진 폴더"},
	{[]string{"동영상폴더", "비디오폴더"}, "shell:My Video", "동영상 폴더"},
	{[]string{"음악폴더"}, "shell:My Music", "음악 폴더"},
	{[]string{"바탕화면", "바탕화면폴더"}, "shell:Desktop", "바탕 화면 폴더"},
	{[]string{"휴지통"}, "shell:RecycleBinFolder", "휴지통"},
	{[]string{"크롬", "구글크롬", "chrome"}, "chrome.exe", "Chrome"},
	{[]string{"엣지", "edge", "마이크로소프트엣지"}, "msedge.exe", "Edge"},
	{[]string{"파이어폭스", "firefox"}, "firefox.exe", "Firefox"},
	{[]string{"워드", "word", "엠에스워드"}, "winword.exe", "Word"},
	{[]string{"엑셀", "excel"}, "excel.exe", "Excel"},
	{[]string{"파워포인트", "피피티", "ppt", "powerpoint"}, "powerpnt.exe", "PowerPoint"},
	{[]string{"아웃룩", "outlook"}, "outlook.exe", "Outlook"},
	{[]string{"한글", "아래아한글", "한컴오피스한글", "hwp"}, "hwp.exe", "한글"},
	{[]string{"유튜브"}, "https://www.youtube.com", "YouTube"},
}

// MineMedia 앱 이름
var voiceOurApps = map[string][]string{
	"music":    {"마인뮤직", "뮤직플레이어", "음악플레이어", "minemusic", "음악앱", "뮤직"},
	"tubedeck": {"튜브덱", "tubedeck", "튜브댁"},
	"viewer":   {"사진뷰어", "이미지뷰어", "마인이미지뷰어", "사진보기"},
	"pc":       {"pc리모컨", "피시리모컨", "리모컨"},
}

type startApp struct {
	Name, AppID string
}

var startApps struct {
	sync.Mutex
	list []startApp
	at   time.Time
}

func voiceStartApps() []startApp {
	startApps.Lock()
	defer startApps.Unlock()
	if startApps.list != nil && time.Since(startApps.at) < 10*time.Minute {
		return startApps.list
	}
	l := listStartApps()
	if l != nil {
		startApps.list, startApps.at = l, time.Now()
	}
	return startApps.list
}

func voiceOpen(name string) (string, error) {
	want := compact(name)
	if want == "" {
		return "", errors.New("무엇을 열지 못 들었어요")
	}
	// 1) 내 이름표
	u := voiceUser()
	keys := make([]string, 0, len(u.Aliases))
	for k := range u.Aliases {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, pass := range []int{0, 1} {
		for _, k := range keys {
			kc := compact(k)
			if kc == "" {
				continue
			}
			if (pass == 0 && kc == want) || (pass == 1 && (strings.Contains(want, kc) || strings.Contains(kc, want))) {
				if err := shellOpen(u.Aliases[k]); err != nil {
					return "", fmt.Errorf("'%s' 을(를) 열지 못했어요: %v", k, err)
				}
				return fmt.Sprintf("'%s' 을(를) 열었어요", k), nil
			}
		}
	}
	// 2) MineMedia 앱
	for key, ns := range voiceOurApps {
		for _, n := range ns {
			if want == n {
				a, _ := appByKey(key)
				if !isInstalled(a) {
					return "", fmt.Errorf("%s 이(가) 설치돼 있지 않아요", appInfo[key][0])
				}
				item := idLaunch
				if _, up := queryApp(a); up {
					item = 1 // 켜져 있으면 창 열기
				}
				go menuPick(1000*(appIndex(key)+1) + item)
				return appInfo[key][0] + " 을(를) 열었어요", nil
			}
		}
	}
	// 3) 기본 이름
	for _, b := range voiceBuiltin {
		for _, n := range b.names {
			if want == n || want == n+"폴더" || want == n+"프로그램" || want == n+"창" {
				if err := shellOpen(b.target); err != nil {
					return "", fmt.Errorf("%s 을(를) 열지 못했어요 (설치돼 있나요?)", b.label)
				}
				return b.label + " 을(를) 열었어요", nil
			}
		}
	}
	// 4) 시작 메뉴
	if sa, ok := matchStartApp(want, voiceStartApps()); ok {
		if err := shellOpen(`shell:AppsFolder\` + sa.AppID); err != nil {
			return "", fmt.Errorf("%s 을(를) 열지 못했어요: %v", sa.Name, err)
		}
		return sa.Name + " 을(를) 열었어요", nil
	}
	return "", fmt.Errorf("'%s' 을(를) 찾지 못했어요 (트레이 창 '음성 명령 이름 정하기'에서 이름을 정해 두면 열 수 있어요)", name)
}

func appIndex(key string) int {
	for i, a := range apps {
		if a.Key == key {
			return i
		}
	}
	return 0
}

// 시작 메뉴 이름과 맞추기: 같음 > 시작이 같음 > 들어 있음 (짧은 이름 우선, 제거·도움말 같은 것은 뺌)
func matchStartApp(want string, list []startApp) (startApp, bool) {
	best, bestScore, bestLen := startApp{}, 0, 0
	for _, a := range list {
		n := compact(a.Name)
		if n == "" || hasAny(n, "uninstall", "제거", "readme", "도움말", "help", "설명서") {
			continue
		}
		sc := 0
		switch {
		case n == want:
			sc = 4
		case strings.HasPrefix(n, want) && len([]rune(want)) >= 2:
			sc = 3
		case strings.Contains(n, want) && len([]rune(want)) >= 2:
			sc = 2
		case strings.Contains(want, n) && len([]rune(n)) >= 3:
			sc = 1
		}
		if sc > bestScore || (sc == bestScore && sc > 0 && len(n) < bestLen) {
			best, bestScore, bestLen = a, sc, len(n)
		}
	}
	return best, bestScore > 0
}
