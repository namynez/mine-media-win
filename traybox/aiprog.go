package main

// MineMedia AI 받기 진행 보기: %LOCALAPPDATA%\MineMedia\ai 의 setup-state.json(실행 환경) + AI 도우미 /status 의 모델 받기(warmup) 일감
// → 트레이 툴팁·메뉴 한 줄·진행 창(막대). 받기가 시작되면 창을 한 번 띄우고, 끝나면 풍선으로 알림.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type aiProg struct {
	Phase   string   // setup | models | done | error | idle | none
	Title   string   // 큰 글
	Detail  string   // 작은 글
	Percent float64  // 0~100, <0 = 모름
	Short   string   // 툴팁·메뉴용
	Rec     string   // 화면 녹화 중이면 "녹화 중 · 이름 12:34" (늘 보이게)
	RecID   string   // 그 녹화(지켜보기) 번호 — 작은 창의 [멈추기]
	Work    []aiWork // 지금 AI 가 하는 일 (트레이 창에 보임)
}

type aiWork struct {
	Title, Msg string
	Percent    float64 // <0 = 모름
	Queued     bool
	Warn       bool   // 사용자가 손봐야 함 (빨간색)
	Stop       string // 작은 창 [■ 멈추기] 가 하는 일 ("songid" = MineMusic 곡 이름 찾기)
}

// MineMusic 이 AI 로 곡 이름을 찾는 중이면 (12-20 사용자: "뭘 하고 있는지 표시도 없고 중단도 안 된다")
func mmSongIDWork() (aiWork, bool) {
	resp, err := aiClient.Get("http://127.0.0.1:37851/api/songid/status")
	if err != nil {
		return aiWork{}, false
	}
	defer resp.Body.Close()
	var v struct {
		State, Title              string
		Done, Total, Found, Queue int
		Cur                       float64
	}
	if json.NewDecoder(resp.Body).Decode(&v) != nil || v.State != "running" {
		return aiWork{}, false
	}
	msg := clipR(v.Title, 22)
	if v.Total > 0 {
		msg += fmt.Sprintf(" · %d/%d곡", v.Done, v.Total)
	}
	if v.Found > 0 {
		msg += fmt.Sprintf(" · 찾음 %d", v.Found)
	}
	if v.Cur >= 0 && v.Total > 0 {
		msg += " · " + hms(int(v.Cur)) + " 곡"
	}
	if v.Queue > 0 {
		msg += fmt.Sprintf(" · 다음 영상 %d개", v.Queue)
	}
	w := aiWork{Title: "MineMusic 곡 이름 찾기 (가사 듣기)", Msg: msg, Percent: -1, Stop: "songid"}
	if v.Total > 0 {
		w.Percent = float64(v.Done) * 100 / float64(v.Total)
	}
	return w, true
}

func mmSongIDStop() {
	if resp, err := aiClient.Post("http://127.0.0.1:37851/api/songid/stop", "application/json", nil); err == nil {
		resp.Body.Close()
	}
	guiAIUpdate()
}

var aiKindName = map[string]string{
	"lecture": "강의 정리", "lecture_watch": "강의 정리(지켜본 것)", "notes": "강의노트", "recipe": "처리 순서 실행", "survey": "영상 훑어보기",
	"python": "AI 코드 실행", "python_light": "AI 코드 실행", "track": "대상 추적", "transcribe": "받아 적기", "sounds": "소리 찾기", "scenes": "장면 고르기",
	"photos": "사진 살펴보기", "cutout": "배경 지우기", "erase": "지우기", "faces": "얼굴 찾기", "genedit": "사진 고치기", "warmup": "AI 모델 받기",
	"render": "영상 만들기", "frames": "장면 뽑기", "probe": "영상 정보", "live_tail": "생방송 받아 적기", "tts": "음성 만들기", "voice": "목소리 등록",
	"look": "화면 보기", "upscale": "사진 키우기", "restore": "사진 복원", "organize": "사진 정리", "organize_name": "사진 정리", "organize_apply": "사진 정리",
	"organize_undo": "사진 정리 되돌리기",
}

var aiP struct {
	sync.Mutex
	cur       aiProg
	shownOnce bool
	lastPhase string
}

// MineMediaMCP 의 ai-off.json (트레이 '로컬 AI 지우기'·설치 파일에서 '로컬 AI' 를 끄면 생김)
func aiOffTray() bool {
	cd, _ := os.UserCacheDir()
	_, err := os.Stat(filepath.Join(cd, "MineMedia", "ai-off.json"))
	return err == nil
}

// 로컬 AI 지우기: 도우미를 끄고 ai 폴더를 지움 (MineMediaMCP --ai-remove 가 함)
func aiRemove() error {
	exe := aiMCPExe()
	if exe == "" {
		return errors.New("MineMedia AI 연결 도구가 없어요")
	}
	if err := runArgsWait(exe, "--ai-remove"); err != nil {
		return err
	}
	aiP.Lock()
	aiP.cur, aiP.lastPhase = aiNow(), "off"
	aiP.Unlock()
	guiVoiceHotkey() // 음성 명령 단축키도 풀기
	return nil
}

func aiDirTray() string {
	cd, _ := os.UserCacheDir()
	return filepath.Join(cd, "MineMedia", "ai")
}

func aiNow() aiProg {
	if aiMCPExe() == "" {
		return aiProg{Phase: "none"}
	}
	var st struct {
		State, Step, Error string
		Progress           float64
		Updated            int64
		Upd                bool `json:"upd"`
	}
	b, err := os.ReadFile(filepath.Join(aiDirTray(), "setup-state.json"))
	if err != nil && aiOffTray() { // 사용자가 로컬 AI 를 지워 둠 (12-24): 트레이에 AI 칸을 안 보임
		return aiProg{Phase: "off"}
	}
	if err != nil {
		return aiProg{Phase: "idle", Title: "AI 실행 환경을 아직 받지 않았어요", Detail: "Claude 를 켜거나 아래 '받기 시작'을 누르면 받아요 (약 5GB + 모델 약 65GB)", Percent: -1, Short: "AI 아직 안 받음"}
	}
	json.Unmarshal(b, &st)
	if st.State == "running" && time.Since(time.Unix(st.Updated, 0)) > 3*time.Minute {
		st.State, st.Error = "error", "받는 중에 멈췄어요 (PC가 꺼졌거나 프로그램이 끝남)"
	}
	switch st.State {
	case "running":
		t := "AI 실행 환경 받는 중 (1/2)"
		if st.Upd {
			t = "새 판에 필요한 AI 라이브러리 받는 중"
		}
		return aiProg{Phase: "setup", Title: t, Detail: st.Step, Percent: st.Progress * 100, Short: fmt.Sprintf("AI 받는 중 %.0f%%", st.Progress*100)}
	case "error":
		return aiProg{Phase: "error", Title: "AI 받기가 멈췄어요", Detail: st.Error + " — '받기 시작'을 누르면 이어서 받아요", Percent: -1, Short: "AI 받기 멈춤"}
	}
	// 실행 환경은 준비됨 → 모델 받기 일감
	if resp, err := aiClient.Get("http://127.0.0.1:37891/status"); err == nil {
		var s struct {
			Jobs []struct {
				Kind, State, Msg string
				Progress         float64
			}
		}
		json.NewDecoder(resp.Body).Decode(&s)
		resp.Body.Close()
		for _, j := range s.Jobs {
			if j.Kind == "warmup" && (j.State == "running" || j.State == "queued") {
				return aiProg{Phase: "models", Title: "AI 모델 받는 중 (2/2)", Detail: j.Msg, Percent: j.Progress * 100, Short: fmt.Sprintf("AI 모델 받는 중 %.0f%%", j.Progress*100)}
			}
		}
	}
	var pd struct {
		Done   []string
		Errors map[string]string
	}
	if b, err := os.ReadFile(filepath.Join(aiDirTray(), "prefetch-done.json")); err == nil {
		json.Unmarshal(b, &pd)
		if len(pd.Errors) > 0 {
			var e []string
			for k, v := range pd.Errors {
				e = append(e, k+": "+clipR(v, 60))
			}
			return aiProg{Phase: "done", Title: "AI 준비 끝 (일부 모델은 쓸 때 다시 받음)", Detail: strings.Join(e, " / "), Percent: 100, Short: "AI 준비 끝"}
		}
		return aiProg{Phase: "done", Title: "AI 준비 끝", Detail: fmt.Sprintf("모델 %d개를 받았어요. 새 판에서 모델이 늘면 Claude 를 켤 때 저절로 더 받아요", len(pd.Done)), Percent: 100, Short: "AI 준비 끝"}
	}
	return aiProg{Phase: "idle", Title: "AI 실행 환경 준비 끝 · 모델은 아직", Detail: "Claude 를 켜면 모델을 받아요 (또는 '받기 시작')", Percent: -1, Short: "AI 모델 아직"}
}

// 3초마다 보고, 받기가 시작되면 창을 한 번 띄우고, 끝나면 알림
func aiWatch() {
	lastRec, lastWarn := "", ""
	for {
		p := aiNow()
		p.Rec, p.RecID, p.Work = aiLiveNow()
		aiP.Lock()
		prev := aiP.lastPhase
		aiP.cur, aiP.lastPhase = p, p.Phase
		if (prev == "off") != (p.Phase == "off") && prev != "" {
			defer guiVoiceHotkey() // 로컬 AI 를 지우거나 다시 받으면 음성 명령 단축키도 맞춤
		}
		show := (p.Phase == "setup" || p.Phase == "models") && !aiP.shownOnce
		if show {
			aiP.shownOnce = true
		}
		aiP.Unlock()
		if show {
			guiAIShow()
		}
		if (prev == "setup" || prev == "models") && p.Phase == "done" {
			aiNotify("MineMedia AI 준비 끝", "이제 받아 적기·통역·사진 복원 같은 AI 기능을 바로 쓸 수 있어요")
		}
		if (prev == "setup" || prev == "models") && p.Phase == "error" {
			aiNotify("MineMedia AI 받기가 멈췄어요", p.Detail)
		}
		guiAIUpdate()
		warn := ""
		for _, w := range p.Work {
			if w.Warn {
				warn = w.Msg
			}
		}
		if warn != "" && warn != lastWarn {
			aiNotify("MineMedia 녹화 화면이 멈췄어요", warn)
		}
		lastWarn = warn
		if p.Rec != lastRec {
			if lastRec == "" && p.Rec != "" {
				aiNotify("MineMedia 화면 녹화 시작", p.Rec)
			}
			lastRec = p.Rec
		}
		refreshTip() // 바뀐 것이 있을 때만 실제로 고침
		if p.Phase == "setup" || p.Phase == "models" || p.Rec != "" || len(p.Work) > 0 {
			time.Sleep(2 * time.Second)
		} else {
			time.Sleep(6 * time.Second)
		}
	}
}

func aiCur() aiProg {
	aiP.Lock()
	defer aiP.Unlock()
	return aiP.cur
}

// '받기 시작 / 이어 받기'
func aiStartPrepare() {
	if exe := aiMCPExe(); exe != "" {
		if err := startArgs(exe, "--ai-prepare"); err != nil {
			guiNotify("AI 받기를 시작하지 못했어요", err.Error())
			return
		}
		aiP.Lock()
		aiP.shownOnce = false
		aiP.Unlock()
	}
}

func aiNotify(title, text string) {
	pending.Lock()
	pending.app = "ai" // 풍선을 누르면 진행 창
	pending.Unlock()
	guiNotify(title, text)
}

func clipR(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// AI 도우미가 지금 하는 일 (녹화 설명, 일감·지켜보기 목록)
func aiLiveNow() (string, string, []aiWork) {
	resp, err := aiClient.Get("http://127.0.0.1:37891/status")
	if err != nil {
		return "", "", nil
	}
	defer resp.Body.Close()
	var s struct {
		Recording []struct {
			ID      string
			Name    string
			Seconds float64
			Warn    string
			Waiting bool
		}
		Watching []struct {
			Name, State     string
			Events, Seconds int
		}
		Jobs []struct {
			Kind, State, Msg string
			Progress         float64
		}
	}
	json.NewDecoder(resp.Body).Decode(&s)
	var work []aiWork
	sw, sidOn := mmSongIDWork()
	if sidOn {
		work = append(work, sw)
	}
	for _, j := range s.Jobs {
		if j.State != "running" && j.State != "queued" {
			continue
		}
		if sidOn && j.Kind == "transcribe" { // MineMusic 곡 이름 찾기가 맡긴 받아 적기 (위 줄에 함께 보임)
			continue
		}
		t := aiKindName[j.Kind]
		if t == "" {
			t = j.Kind
		}
		w := aiWork{Title: t, Msg: j.Msg, Percent: j.Progress * 100, Queued: j.State == "queued"}
		if w.Queued {
			w.Percent, w.Msg = -1, "차례를 기다리는 중"
		}
		work = append(work, w)
	}
	for _, w := range s.Watching {
		m := w.State
		if w.Events > 0 {
			m += fmt.Sprintf(" · 잡힌 것 %d", w.Events)
		}
		work = append(work, aiWork{Title: "지켜보기 · " + clipR(w.Name, 20), Msg: m + " · " + hms(w.Seconds), Percent: -1})
	}
	if len(s.Recording) == 0 {
		return "", "", work
	}
	r := s.Recording[0]
	out := fmt.Sprintf("녹화 중 · %s %s", clipR(r.Name, 24), hms(int(r.Seconds)))
	if r.Waiting {
		out = fmt.Sprintf("녹화 대기 · %s 재생을 기다리는 중", clipR(r.Name, 20))
	}
	if len(s.Recording) > 1 {
		out += fmt.Sprintf(" 외 %d", len(s.Recording)-1)
	}
	for _, x := range s.Recording {
		if x.Warn != "" { // 화면이 멈춘 녹화는 맨 위에 경고로
			work = append([]aiWork{{Title: "⚠ 녹화 화면 멈춤 · " + clipR(x.Name, 16), Msg: x.Warn, Percent: -1, Warn: true}}, work...)
		}
	}
	return out, r.ID, work
}

// 작은 창의 [멈추기]: 그 녹화를 멈춤 (파일 마무리는 AI 도우미가)
func aiStopRec(id string) {
	b, _ := json.Marshal(map[string]any{"id": id})
	if resp, err := aiClient.Post("http://127.0.0.1:37891/watch/stop", "application/json", bytes.NewReader(b)); err == nil {
		resp.Body.Close()
	}
	guiAIUpdate()
}

func hms(d int) string {
	if d >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", d/3600, d/60%60, d%60)
	}
	return fmt.Sprintf("%d:%02d", d/60, d%60)
}
