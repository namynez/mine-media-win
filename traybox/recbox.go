package main

// 화면 녹화 조절 상자: 녹화할 창 고르기 → [● 녹화 시작] → 시간·경고·[■ 멈추기] → 저장된 파일.
// Claude 가 record_box 로 띄우거나(트레이 /api/recbox), 트레이 창 AI 칸의 [화면 녹화]로 띄움.
// 실제 녹화는 AI 도우미의 지켜보기(record_video). 복사 방지 영상은 까맣게 녹화됨 — 우회하지 않음.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type recWin struct {
	Hwnd      int64  `json:"hwnd"`
	Title     string `json:"title"`
	Process   string `json:"process"`
	URL       string `json:"url"`
	Minimized bool   `json:"minimized"`
}

type recState struct {
	Phase    string // load·pick·starting·rec·finishing·done·error
	Wins     []recWin
	Sel      int
	Speed    float64
	Want     string // Claude 가 정해 준 창 (제목 일부·hwnd)
	ID       string
	Title    string
	Secs     int
	Warn     string
	File     string
	Msg      string
	Started  time.Time
	Picking  bool   // "창 눌러서 고르기" 중
	NoWait   bool   // true 면 재생과 상관없이 바로·끝까지 녹화 (기본: 재생에 맞춰)
	NoCrop   bool   // true 면 창 전체 (기본: 영상 부분만 남김)
	Waiting  bool   // 재생을 기다리는 중
	Paused   bool   // 일시정지라 쉬는 중
	Region   [4]int // 끌어서 고른 녹화 영역 (화면 좌표 x0,y0,x1,y1), 비면 창 전체
	RegionWH [2]int
	Note     string
}

var recB struct {
	sync.Mutex
	s   recState
	gen int
}

var aiLong = &http.Client{Timeout: 20 * time.Second}

func recGet() recState {
	recB.Lock()
	defer recB.Unlock()
	s := recB.s
	s.Wins = append([]recWin(nil), recB.s.Wins...)
	return s
}

func recSet(f func(s *recState)) {
	recB.Lock()
	f(&recB.s)
	recB.Unlock()
	guiRecUpdate()
}

// AI 도우미를 켬 (꺼져 있으면 MineMediaMCP.exe --ai-serve), 최대 40초 기다림
var aiUpMu sync.Mutex // 두 곳에서 같이 켜지 않게 (음성 명령은 듣는 동안 미리 켬)

func aiEnsureUp() error {
	aiUpMu.Lock()
	defer aiUpMu.Unlock()
	if aiHelperUp() {
		return nil
	}
	exe := aiMCPExe()
	if exe == "" {
		return fmt.Errorf("MineMedia AI 가 설치돼 있지 않습니다")
	}
	if err := startArgs(exe, "--ai-serve"); err != nil {
		return err
	}
	for i := 0; i < 80; i++ {
		time.Sleep(500 * time.Millisecond)
		if aiHelperUp() {
			return nil
		}
	}
	return fmt.Errorf("AI 도우미가 켜지지 않았습니다 (트레이 창에서 AI 준비 상태를 확인해 주세요)")
}

func aiPost(path string, body any, out any) error {
	b, _ := json.Marshal(body)
	resp, err := aiLong.Post("http://127.0.0.1:37891"+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r map[string]any
	json.NewDecoder(resp.Body).Decode(&r)
	if e, isS := r["error"].(string); isS && e != "" {
		return fmt.Errorf("%s", e)
	}
	if out != nil {
		bb, _ := json.Marshal(r)
		json.Unmarshal(bb, out)
	}
	return nil
}

// 상자를 띄움 (이미 녹화 중이면 그 화면 그대로)
func recOpen(want string) {
	recB.Lock()
	busy := recB.s.Phase == "rec" || recB.s.Phase == "finishing" || recB.s.Phase == "starting"
	if !busy {
		sp := 1.0 // 배속은 새 녹화마다 1배로 (사이트 배속은 영상마다 다름)
		nw, nc := recB.s.NoWait, recB.s.NoCrop
		recB.s = recState{Phase: "load", Speed: sp, Want: want, Sel: -1, NoWait: nw, NoCrop: nc}
	}
	recB.Unlock()
	guiRecShow()
	if !busy {
		go recLoadWins()
	}
}

func recLoadWins() {
	if err := aiEnsureUp(); err != nil {
		recSet(func(s *recState) { s.Phase, s.Msg = "error", err.Error() })
		return
	}
	resp, err := aiLong.Get("http://127.0.0.1:37891/screen/windows")
	if err != nil {
		recSet(func(s *recState) { s.Phase, s.Msg = "error", "창 목록을 못 읽었습니다: "+err.Error() })
		return
	}
	var r struct{ Windows []recWin }
	json.NewDecoder(resp.Body).Decode(&r)
	resp.Body.Close()
	var ws []recWin
	for _, w := range r.Windows {
		lp := strings.ToLower(w.Process)
		if strings.TrimSpace(w.Title) == "" || strings.HasPrefix(lp, "minemediatray") || lp == "textinputhost.exe" {
			continue
		}
		ws = append(ws, w)
	}
	recSet(func(s *recState) {
		if s.Phase != "load" && s.Phase != "pick" {
			return
		}
		old := int64(0)
		if s.Sel >= 0 && s.Sel < len(s.Wins) {
			old = s.Wins[s.Sel].Hwnd
		}
		s.Wins, s.Phase, s.Sel = ws, "pick", -1
		for i, w := range ws {
			if (old != 0 && w.Hwnd == old) || (s.Want != "" && (fmt.Sprint(w.Hwnd) == s.Want ||
				strings.Contains(strings.ToLower(w.Title+" "+w.Process), strings.ToLower(s.Want)))) {
				s.Sel = i
				break
			}
		}
	})
}

func recStart() {
	s := recGet()
	if s.Phase != "pick" || s.Sel < 0 || s.Sel >= len(s.Wins) {
		return
	}
	w := s.Wins[s.Sel]
	if w.Minimized {
		recSet(func(s *recState) {
			s.Msg = "그 창이 최소화돼 있습니다. 창을 열어 두고 다시 눌러 주세요"
		})
		return
	}
	recSet(func(s *recState) { s.Phase, s.Msg, s.Title = "starting", "", w.Title })
	home, _ := os.UserHomeDir()
	nm := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return ' '
		}
		return r
	}, w.Title)
	if r := []rune(nm); len(r) > 40 {
		nm = string(r[:40])
	}
	body := map[string]any{"window": fmt.Sprint(w.Hwnd), "name": strings.TrimSpace(nm), "conditions": []any{}, "record_video": true,
		"record_to": filepath.Join(home, "Videos", "MineMedia 녹화", fmt.Sprintf("%s_%s.mp4", strings.TrimSpace(nm), time.Now().Format("0102_150405"))),
		"out_dir":   filepath.Join(home, "Pictures", "MineMedia 지켜보기"), "speed": s.Speed, "notify": false, "wait_play": !s.NoWait,
		"follow_play": !s.NoWait, "end_after": map[bool]float64{true: 0, false: 120}[s.NoWait], "crop_auto": !s.NoCrop && s.Region == [4]int{}}
	if s.Region != [4]int{} {
		body["region_screen"] = s.Region
	}
	var r struct{ ID string }
	if err := aiPost("/watch/start", body, &r); err != nil || r.ID == "" {
		msg := "녹화를 시작하지 못했습니다"
		if err != nil {
			msg += ": " + err.Error()
		}
		recSet(func(s *recState) { s.Phase, s.Msg = "pick", msg })
		return
	}
	recSet(func(s *recState) { s.Phase, s.ID, s.Started, s.Waiting = "rec", r.ID, time.Now(), !s.NoWait })
	logf("화면 녹화 시작: %s", w.Title)
	go recPoll(r.ID)
}

// 녹화 상태를 1초마다 (시간·경고·마무리·파일)
func recPoll(id string) {
	for {
		time.Sleep(time.Second)
		resp, err := aiClient.Get("http://127.0.0.1:37891/watch/list")
		if err != nil {
			continue
		}
		var r struct{ Watches []map[string]any }
		json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		var w map[string]any
		for _, x := range r.Watches {
			if x["id"] == id {
				w = x
			}
		}
		if w == nil {
			recSet(func(s *recState) { s.Phase, s.Msg = "error", "AI 도우미가 다시 켜져 녹화가 끊겼습니다" })
			return
		}
		st, _ := w["state"].(string)
		file, _ := w["video_file"].(string)
		verr, _ := w["video_error"].(string)
		warn, _ := w["video_warning"].(string)
		secs, _ := w["video_recording"].(float64)
		waiting, _ := w["video_waiting"].(bool)
		paused, _ := w["video_paused"].(bool)
		note, _ := w["video_note"].(string)
		werr, _ := w["error"].(string)
		done := false
		recSet(func(s *recState) {
			if s.ID != id {
				done = true
				return
			}
			switch {
			case file != "":
				s.Phase, s.File, s.Note, done = "done", file, note, true
			case verr != "":
				s.Phase, s.Msg, done = "error", verr, true
			case st == "오류":
				s.Phase, s.Msg, done = "error", werr, true
			case st == "녹화 파일 마무리 중":
				s.Phase = "finishing"
			case st == "멈춤":
				s.Phase = "finishing"
			default:
				if s.Phase != "finishing" {
					s.Phase = "rec"
				}
				s.Secs, s.Warn, s.Waiting, s.Paused = int(secs), warn, waiting, paused
			}
		})
		if done {
			return
		}
	}
}

func recStop() {
	s := recGet()
	if s.ID == "" || s.Phase != "rec" {
		return
	}
	if s.Waiting { // 재생 기다리기 취소 → 창 고르기로
		go aiPost("/watch/stop", map[string]any{"id": s.ID}, nil)
		recSet(func(s *recState) { s.Phase, s.ID, s.Waiting = "load", "", false })
		go recLoadWins()
		return
	}
	recSet(func(s *recState) { s.Phase = "finishing" })
	go func() {
		if err := aiPost("/watch/stop", map[string]any{"id": s.ID}, nil); err != nil {
			recSet(func(s *recState) { s.Phase, s.Msg = "error", "멈추지 못했습니다: "+err.Error() })
		}
	}()
}

func recAct(act string) {
	switch {
	case act == "start":
		go recStart()
	case act == "stop":
		recStop()
	case act == "waitplay":
		recSet(func(s *recState) { s.NoWait = !s.NoWait })
	case act == "region":
		regionPickStart()
	case act == "regionclear":
		recSet(func(s *recState) { s.Region, s.RegionWH = [4]int{}, [2]int{} })
	case act == "crop":
		recSet(func(s *recState) { s.NoCrop = !s.NoCrop })
	case act == "refresh":
		recSet(func(s *recState) { s.Msg = "" })
		go recLoadWins()
	case act == "again":
		recB.Lock()
		nw, nc := recB.s.NoWait, recB.s.NoCrop
		recB.s = recState{Phase: "load", Speed: 1, Sel: -1, NoWait: nw, NoCrop: nc}
		recB.Unlock()
		guiRecUpdate()
		go recLoadWins()
	case act == "folder":
		if f := recGet().File; f != "" {
			startArgs("explorer.exe", "/select,"+f)
		}
	case act == "play":
		if f := recGet().File; f != "" {
			startArgs("explorer.exe", f)
		}
	case act == "pickclick":
		recSet(func(s *recState) { s.Picking, s.Msg = !s.Picking, "" })
		if recGet().Picking {
			go recPickByClick()
		}
	case strings.HasPrefix(act, "win:"):
		var i int
		fmt.Sscan(act[4:], &i)
		recSet(func(s *recState) {
			if s.Sel != i {
				s.Region, s.RegionWH = [4]int{}, [2]int{} // 다른 창이면 영역은 다시
			}
			s.Sel, s.Msg = i, ""
		})
	case strings.HasPrefix(act, "speed:"):
		var v float64
		fmt.Sscan(act[6:], &v)
		recSet(func(s *recState) { s.Speed = v })
	}
}

// 사용자가 녹화할 창을 직접 누르면 그 창을 고름 (앞 창이 바뀌는 것을 봄, 최대 30초)
func recPickByClick() {
	fg0 := foregroundRoot()
	for i := 0; i < 150; i++ {
		time.Sleep(200 * time.Millisecond)
		if !recGet().Picking {
			return
		}
		h := foregroundRoot()
		if h == 0 || h == fg0 || isOurWindow(h) {
			continue
		}
		recSet(func(s *recState) { s.Want, s.Picking = fmt.Sprint(h), false; s.Sel = -1 })
		recLoadWins()
		if s := recGet(); s.Sel < 0 {
			recSet(func(s *recState) {
				s.Msg = "그 창은 녹화할 수 없는 창입니다. 목록에서 골라 주세요"
			})
		}
		return
	}
	recSet(func(s *recState) { s.Picking = false })
}

// PC 에 있는 파일을 트는 플레이어 (녹화보다 파일을 바로 쓰는 게 나음)
var localPlayers = map[string]bool{"microsoft.media.player.exe": true, "video.ui.exe": true, "wmplayer.exe": true, "vlc.exe": true,
	"potplayermini64.exe": true, "potplayermini.exe": true, "potplayer64.exe": true, "mpc-hc64.exe": true, "mpc-be64.exe": true,
	"kmplayer64x.exe": true, "kmplayer.exe": true, "gom.exe": true, "daumpotplayer.exe": true, "minemusicplayer.exe": true}
