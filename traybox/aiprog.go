package main

// MineMedia AI 받기 진행 보기: %LOCALAPPDATA%\MineMedia\ai 의 setup-state.json(실행 환경) + AI 도우미 /status 의 모델 받기(warmup) 일감
// → 트레이 툴팁·메뉴 한 줄·진행 창(막대). 받기가 시작되면 창을 한 번 띄우고, 끝나면 풍선으로 알림.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type aiProg struct {
	Phase   string  // setup | models | done | error | idle | none
	Title   string  // 큰 글
	Detail  string  // 작은 글
	Percent float64 // 0~100, <0 = 모름
	Short   string  // 툴팁·메뉴용
}

var aiP struct {
	sync.Mutex
	cur       aiProg
	shownOnce bool
	lastPhase string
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
	for {
		p := aiNow()
		aiP.Lock()
		prev := aiP.lastPhase
		aiP.cur, aiP.lastPhase = p, p.Phase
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
		if p.Phase == "setup" || p.Phase == "models" {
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
