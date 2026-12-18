package main

// 실시간 일과 편집 도구 (AI 도우미의 live.py·edit.py 를 부름)
//   live_watch(생방송 지켜보기·알림) · live_tail(생방송 최근 몇 분 받아 적기)
//   td_narrate(보는 영상에 해설 얹기) · ai_look(그림 한 장: 글자 읽기·예/아니오·물건·얼굴 대조) · tts_voices · tts_say
//   video_info · video_frames · video_edit(PC 영상 편집: 자르기·전환·제목·나레이션·자막·배경음악)

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func aiCall(method, path string, body any, out any) error {
	if err := ensureAIServer(); err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, aiBase()+path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("AI 도우미에 연결하지 못했습니다: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		json.Unmarshal(b, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return errors.New(e.Error)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// TubeDeck 에서 지금 보는 영상
func tdNow() (id, title string, live bool, err error) {
	if appTD.up() == "" {
		return "", "", false, errors.New("TubeDeck 이 꺼져 있어 지금 보는 영상이 없습니다. video 를 주세요")
	}
	r, err := uiCall(appTD, uiRole(appTD), "state", nil, false, 10*time.Second)
	if err != nil {
		return "", "", false, fmt.Errorf("지금 보는 영상을 알지 못했습니다: %v", err)
	}
	id, _ = r["id"].(string)
	title, _ = r["title"].(string)
	live, _ = r["live"].(bool)
	if id == "" {
		return "", "", false, errors.New("TubeDeck 에서 재생 중인 영상이 없습니다. video 를 주세요")
	}
	return
}

// 영상 → AI 도우미가 읽을 주소 (생방송이면 TubeDeck 중계 HLS)
func tdSource(video, kind string, h int) (src, title, vid string, live bool, err error) {
	if video == "" || video == "now" {
		if vid, title, _, err = tdNow(); err != nil {
			return
		}
	} else if vid, err = vidID(video); err != nil {
		return
	}
	var r struct {
		URL, Path, Title string
		Live             bool
	}
	if err = appTD.getJSON("/api/mcp/src"+q("id", vid, "kind", kind, "h", fmt.Sprint(h)), &r); err != nil {
		return
	}
	src, live = r.URL, r.Live
	if r.Path != "" {
		src = r.Path
	}
	if r.Title != "" {
		title = r.Title
	}
	return
}

// PC 영상 경로 (path, 내 동영상 lv:…, 또는 TubeDeck 보관함에 받아 둔 유튜브 영상).
func localVideo(path, video string) (string, error) {
	if path != "" {
		ap, err := absPath(path)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(ap); err != nil {
			return "", fmt.Errorf("파일이 없습니다: %s", ap)
		}
		return ap, nil
	}
	if strings.HasPrefix(video, "lv:") {
		var r struct{ Path string }
		if err := appTD.getJSON("/api/mcp/src"+q("id", video), &r); err != nil {
			return "", err
		}
		if r.Path == "" {
			return "", errors.New("내 동영상 파일을 찾지 못했습니다")
		}
		return r.Path, nil
	}
	if video != "" {
		if p := offlinePath(video); p != "" { // TubeDeck 보관함에 받아 둔 영상
			return p, nil
		}
		return "", errors.New("이 유튜브 영상은 아직 받아 두지 않았습니다. video_download 로 먼저 받으면 편집할 수 있습니다 (해설만 얹어 보려면 td_narrate)")
	}
	return "", errors.New("path(PC 영상 파일) 또는 video('lv:…' 내 동영상)가 필요합니다")
}

func readImg(p string) []any {
	if b, err := os.ReadFile(p); err == nil {
		return []any{imageC(b, "image/jpeg")}
	}
	return nil
}

var reBadName = regexp.MustCompile(`[\\/:*?"<>|\r\n\t]+`)

func freeName(dir, base, ext string) string {
	base = strings.TrimSpace(reBadName.ReplaceAllString(base, " "))
	if base == "" {
		base = "MineMedia"
	}
	if r := []rune(base); len(r) > 60 {
		base = string(r[:60])
	}
	p := filepath.Join(dir, base+ext)
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(p); err != nil {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
	return p
}

func secOf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		if t, ok := parseTime(x); ok {
			return t, true
		}
	}
	return 0, false
}

func init() {
	condDesc := "조건 목록. 각 조건 {type, label(알림에 보일 한국어 이름), …}: " +
		"face{name, photos:[기준 사진 경로들], threshold(0.42)} 얼굴 대조 · " +
		"scene{text:영어 묘사, threshold(0.1)} 장면·상태(SigLIP, 예 'heavy rain', 'a crowded stadium', 'fire and smoke') · " +
		"object{text:영어 물건 이름, count(1), threshold(0.35)} 물건이 count 개 이상(Grounding DINO) · " +
		"text{words:[낱말]} 화면 글자(자막·이름표·속보 띠)에 낱말이 나오면 · " +
		"ask{question:영어 예/아니오 질문, threshold(0.7)} 화면을 보고 예/아니오 (예 'Is it raining?', 'Is the person on stage speaking?') · " +
		"sound{label:AudioSet 이름(Siren·Applause·Gunshot, gunfire·Dog·Rain 등)} 또는 sound{query:영어 문장, threshold(0.3)} 소리 · " +
		"speech{words:[낱말]} 말(받아 적은 글)에 낱말이 나오면. 공통: min_hits(연속 몇 번 맞아야), cooldown(초)."

	reg(&tool{Name: "live_watch", Title: "생방송 지켜보기 (조건이 맞으면 화면 저장·알림)",
		Desc: "이 PC의 작은 AI 모델이 생방송(또는 영상)을 계속 보고 들으면서 조건이 맞으면 그 화면(소리 조건이면 소리도)을 사진\\MineMedia 지켜보기 에 저장하고 Windows 알림을 띄움. " +
			"Claude 를 꺼도 계속 돎. action: start(video 를 비우면 TubeDeck 에서 지금 보는 영상) · list · events(잡힌 것과 그 화면) · frame(지금 화면) · transcript(받아 적은 말, minutes) · stop. " +
			"조건 없이 시작하면 말만 계속 받아 적음(나중에 '지난 30분 요약' 용). 얼굴 조건은 사용자가 준 사진의 공인·동의한 사람만 (거리 생중계의 일반인 추적 금지). " +
			"잡힌 화면은 events 로 직접 보고 맞는지 확인해서 사용자에게 알려 줄 것. 점수가 기준 근처면 threshold 를 조정해 다시 시작.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"start", "list", "events", "frame", "transcript", "speed", "stop"}},
			{Name: "speed", Type: "number", Desc: "창에서 영상을 몇 배속으로 틀고 있는지 (start 때, 또는 action=speed 로 중간에 바꿈). 모든 시각을 원래 영상 기준으로 바꾸고, 녹화본은 원래 빠르기로 되돌림. 말 받아 적기는 2배속까지 권장"},
			{Name: "at", Type: "string", Desc: "지켜보기를 시작할 때(또는 speed 를 바꿀 때) 영상의 위치 (초 또는 m:ss, 기본 0)"},
			{Name: "record_video", Type: "boolean", Desc: "window 의 화면·소리를 mp4 로 녹화 (사용자가 원할 때만; 동영상\\MineMedia 녹화). 멈추면 배속을 되돌린 파일이 생기고 그 파일로 분석·하이라이트·추적. 녹화 중엔 트레이에 늘 표시. 복사 방지 영상은 까맣게 나오고 우회하지 않음, 불법 스트리밍 사이트는 녹화하지 않음"},
			{Name: "start_at", Type: "string", Desc: "예약 시작: 'HH:MM'(오늘, 지났으면 내일) 또는 '+분'(예 '+10'). 비우면 바로"},
			{Name: "wait_play", Type: "boolean", Desc: "record_video 와 함께: 그 창에서 영상이 재생되기 시작하면(소리가 나거나 화면이 계속 바뀌면) 그때부터 녹화. 이미 재생 중이면 바로"},
			{Name: "follow_play", Type: "boolean", Desc: "record_video 와 함께: 재생이 멈추면(소리·움직임이 4초 넘게 없음) 녹화도 쉬고 다시 재생하면 이어 붙임"},
			{Name: "end_idle", Type: "number", Desc: "record_video 와 함께: 재생이 이만큼(분) 멈춰 있으면 영상이 끝난 것으로 보고 저절로 멈춤·저장"},
			{Name: "crop_auto", Type: "boolean", Desc: "record_video 와 함께: 창에서 늘 바뀌던 네모(영상 부분)만 남기고 잘라 냄 (끝날 때)"},
			{Name: "stop_after", Type: "number", Desc: "몇 분 뒤 저절로 멈춤 (녹화 길이 정하기)"},
			{Name: "record_fps", Type: "number", Desc: "녹화 초당 장면 (기본 30, 2배속 이상 60)"}, {Name: "record_width", Type: "number", Desc: "녹화 가로 최대 (기본 1920)"},
			{Name: "video", Type: "string", Desc: "유튜브 영상 ID·주소 (비우면 지금 TubeDeck 에서 보는 것)"},
			{Name: "window", Type: "string", Desc: "TubeDeck 대신 다른 프로그램 창 (제목·프로그램 이름 일부 또는 hwnd, screen_windows). 그 창 화면과 그 프로그램 소리만 봄"},
			{Name: "lecture", Type: "boolean", Desc: "강의: 판서·슬라이드가 바뀔 때마다 캡처하고 말을 받아 적음 → 끝나면 lecture_prepare(watch=번호)로 강의노트"},
			{Name: "meeting", Type: "boolean", Desc: "회의(줌·팀즈 등 창): 화면 공유 자료 캡처 + 받아 적기 + 소리 녹음 → 멈춘 뒤 lecture_prepare(watch=번호)가 녹음을 다시 정확히 받아 적음 → 회의록. 참석자에게 알리고 쓸 것"},
			{Name: "record", Type: "boolean", Desc: "소리를 통째로 녹음 (지켜보기 폴더의 녹음.flac)"},
			{Name: "clip", Type: "number", Desc: "순간 영상: 조건이 맞으면 그 앞뒤 합쳐 몇 초를 mp4 로 저장 (예 30 → 앞 15초·뒤 15초, 최대 120)"},
			{Name: "id", Type: "string", Desc: "지켜보기 번호 (events·frame·transcript·stop; 하나만 돌면 비워도 됨, stop 은 'all' 가능)"},
			{Name: "name", Type: "string", Desc: "이름 (알림·폴더에 씀)"},
			{Name: "conditions", Type: "array", Desc: condDesc, Items: map[string]any{"type": "object"}},
			{Name: "interval", Type: "number", Desc: "화면 보는 간격 초 (기본 2)"}, {Name: "cooldown", Type: "number", Desc: "같은 조건 다시 알리기까지 초 (기본 60)"},
			{Name: "notify", Type: "boolean", Desc: "Windows 알림 (기본 켬)"}, {Name: "hours", Type: "number", Desc: "최대 몇 시간 (기본 12)"},
			{Name: "transcript", Type: "boolean", Desc: "말을 계속 받아 적을지 (말 조건이나 조건이 없으면 기본 켬)"},
			{Name: "lang", Type: "string", Desc: "말의 언어 코드 (비우면 자동)"},
			{Name: "since", Type: "integer", Desc: "events: 몇 번째부터 (기본 0)"}, {Name: "images", Type: "integer", Desc: "events: 함께 볼 화면 수 (기본 3, 최대 8)"},
			{Name: "minutes", Type: "number", Desc: "transcript: 최근 몇 분 (기본 10)"}},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			switch a.str("action") {
			case "start":
				var src, title, vid string
				var live bool
				var err error
				if a.str("window") == "" {
					if src, title, vid, live, err = tdSource(a.str("video"), "video", 720); err != nil {
						return nil, err
					}
				} else {
					live, title = true, a.str("window")
				}
				conds := a.objs("conditions")
				for _, c := range conds {
					if ps, ok := c["photos"].([]any); ok {
						var abs []string
						for _, p := range ps {
							s, _ := p.(string)
							ap, err := absPath(s)
							if err != nil {
								return nil, err
							}
							abs = append(abs, ap)
						}
						c["photos"] = abs
					}
				}
				name := a.str("name")
				if a.bool("meeting") && name == "" {
					name = "회의"
				}
				body := map[string]any{"src": src, "live": live, "title": title, "vid": vid, "name": name, "conditions": conds, "window": a.str("window"),
					"lecture": a.bool("lecture") || a.bool("meeting"), "record": a.bool("record") || a.bool("meeting"), "clip": a.num("clip", 0),
					"out_dir": filepath.Join(knownFolder("pictures"), "MineMedia 지켜보기")}
				for _, k := range []string{"interval", "cooldown", "hours"} {
					if a.has(k) {
						body[k] = a.num(k, 0)
					}
				}
				if a.has("notify") {
					body["notify"] = a.bool("notify")
				}
				if a.has("transcript") {
					body["transcript"] = a.bool("transcript")
				}
				if l := a.str("lang"); l != "" {
					body["lang"] = l
				}
				if a.has("speed") {
					body["speed"] = a.num("speed", 1)
				}
				if sa := strings.TrimSpace(a.str("start_at")); sa != "" {
					t, err := parseStartAt(sa, time.Now())
					if err != nil {
						return nil, err
					}
					body["start_at"] = float64(t.Unix())
				}
				if a.has("stop_after") {
					body["stop_after"] = a.num("stop_after", 0)
				}
				if a.has("at") {
					t, okT := secOf(a.m["at"])
					if !okT {
						return nil, fmt.Errorf("at 을 읽지 못했습니다: %v", a.m["at"])
					}
					body["at"] = t
				}
				if a.bool("record_video") {
					if a.str("window") == "" {
						return nil, errors.New("녹화는 다른 프로그램 창(window)을 지켜볼 때만 됩니다 (유튜브는 video_download)")
					}
					nm := name
					if nm == "" {
						nm = title
					}
					nm = strings.Map(func(r rune) rune {
						if strings.ContainsRune(`\/:*?"<>|`, r) {
							return ' '
						}
						return r
					}, nm)
					if len([]rune(nm)) > 40 {
						nm = string([]rune(nm)[:40])
					}
					body["record_video"] = true
					body["wait_play"] = a.bool("wait_play")
					body["follow_play"] = a.bool("follow_play")
					body["crop_auto"] = a.bool("crop_auto")
					if a.has("end_idle") {
						body["end_after"] = a.num("end_idle", 0) * 60
					}
					body["record_to"] = filepath.Join(userDir("동영상"), "MineMedia 녹화", fmt.Sprintf("%s_%s.mp4", strings.TrimSpace(nm), time.Now().Format("0102_150405")))
					if a.has("record_fps") {
						body["record_fps"] = a.num("record_fps", 30)
					}
					if a.has("record_width") {
						body["record_width"] = a.num("record_width", 1920)
					}
				}
				var r map[string]any
				if err := aiCall("POST", "/watch/start", body, &r); err != nil {
					return nil, err
				}
				r["video"] = title
				if !live {
					r["note"] = "생방송이 아닌 영상: 실제 재생 속도로 처음부터 지켜봅니다 (빨리 찾으려면 media_find·media_sounds 가 낫습니다)"
				} else {
					r["note"] = "모델을 올리는 데 10~60초 걸립니다. 잠시 뒤 list 로 상태·점수를 보세요"
				}
				return ok(r)
			case "list":
				var r map[string]any
				if err := aiCall("GET", "/watch/list", nil, &r); err != nil {
					return nil, err
				}
				return ok(r)
			case "events":
				var r struct {
					ID, Name, State string
					Events          []map[string]any
					Next            int
				}
				if err := aiCall("GET", "/watch/events"+q("id", a.str("id"), "since", fmt.Sprint(a.int("since", 0))), nil, &r); err != nil {
					return nil, err
				}
				n := max(0, min(a.int("images", 3), 8))
				var out []any
				for i := len(r.Events) - 1; i >= 0 && n > 0; i-- {
					if p, _ := r.Events[i]["image"].(string); p != "" {
						if img := readImg(p); img != nil {
							out = append(out, textC(fmt.Sprintf("#%v %v %v (%v)", r.Events[i]["i"], r.Events[i]["time"], r.Events[i]["label"], r.Events[i]["score"])))
							out = append(out, img...)
							n--
						}
					}
				}
				return append([]any{textC(jsonText(r))}, out...), nil
			case "frame":
				var r struct{ Path, Time string }
				if err := aiCall("GET", "/watch/frame"+q("id", a.str("id")), nil, &r); err != nil {
					return nil, err
				}
				out := readImg(r.Path)
				os.Remove(r.Path)
				return append([]any{textC("지켜보는 영상의 " + r.Time + " 화면")}, out...), nil
			case "transcript":
				var r map[string]any
				if err := aiCall("GET", "/watch/transcript"+q("id", a.str("id"), "minutes", fmt.Sprint(a.num("minutes", 10))), nil, &r); err != nil {
					return nil, err
				}
				return ok(r)
			case "speed":
				body := map[string]any{"id": a.str("id"), "speed": a.num("speed", 1)}
				if a.has("at") {
					t, okT := secOf(a.m["at"])
					if !okT {
						return nil, fmt.Errorf("at 을 읽지 못했습니다: %v", a.m["at"])
					}
					body["at"] = t
				}
				var r map[string]any
				if err := aiCall("POST", "/watch/speed", body, &r); err != nil {
					return nil, err
				}
				return ok(r)
			case "stop":
				var r map[string]any
				id := a.str("id")
				if id == "" {
					id = "all"
				}
				if err := aiCall("POST", "/watch/stop", map[string]any{"id": id}, &r); err != nil {
					return nil, err
				}
				// 녹화하던 지켜보기는 파일 마무리(합치기·배속 되돌리기)를 기다림
				c := curCtx()
				limit := time.Now().Add(15 * time.Minute)
				if c != nil && c.long {
					limit = time.Now().Add(3 * time.Hour)
				}
				var vids []map[string]any
				for {
					var wl struct {
						Watches []map[string]any
					}
					if aiCall("GET", "/watch/list", nil, &wl) != nil {
						break
					}
					busy := false
					vids = nil
					for _, w := range wl.Watches {
						if id != "all" && w["id"] != id {
							continue
						}
						if w["state"] == "녹화 파일 마무리 중" {
							busy = true
						}
						if w["video_file"] != nil || w["video_error"] != nil {
							vids = append(vids, map[string]any{"id": w["id"], "name": w["name"], "video_file": w["video_file"], "video_starts_at": w["video_starts_at"], "video_error": w["video_error"]})
						}
					}
					if !busy || time.Now().After(limit) {
						break
					}
					if c != nil && c.report != nil {
						c.report("녹화 파일 마무리 중 (배속 되돌리기·합치기)", -1)
					}
					time.Sleep(2 * time.Second)
				}
				if len(vids) > 0 {
					r["recordings"] = vids
					r["note"] = "녹화 파일은 PC 영상처럼 video_survey·video_recipe(path)·video_edit·video_track 으로. video_starts_at = 녹화가 시작된 원래 영상 위치(초)"
				}
				return ok(r)
			}
			return nil, errors.New("action: start·list·events·frame·transcript·speed·stop")
		}})

	reg(&tool{Name: "live_tail", Title: "생방송 최근 몇 분 받아 적기", ReadOnly: true,
		Desc: "생방송의 최근 몇 분(유튜브가 되감기로 남겨 둔 만큼, 보통 수 분) 말소리를 이 PC의 Whisper 로 받아 적음. 자막이 없는 생방송 내용 파악·요약용. " +
			"그보다 길게 필요하면 live_watch 로 받아 적기를 켜 두고 transcript 로 읽음. video 를 비우면 TubeDeck 에서 지금 보는 것.",
		Props: []prop{{Name: "video", Type: "string"}, {Name: "minutes", Type: "number", Desc: "최근 몇 분 (기본 3, 최대 15)"}, {Name: "lang", Type: "string"}},
		run: func(a argMap) ([]any, error) {
			src, title, vid, live, err := tdSource(a.str("video"), "audio", 360)
			if err != nil {
				return nil, err
			}
			if !live {
				return nil, errors.New("생방송이 아닙니다. 일반 영상은 td_transcript 나 media_transcribe 를 쓰세요")
			}
			// 같은 방송을 지켜보며 받아 적는 중이면 그 기록 (더 길게)
			var wl struct {
				Watches []struct {
					ID, Vid, State  string
					TranscriptLines int `json:"transcript_lines"`
				}
			}
			if aiCall("GET", "/watch/list", nil, &wl) == nil {
				for _, w := range wl.Watches {
					if w.Vid == vid && w.TranscriptLines > 0 && w.State == "지켜보는 중" {
						var r map[string]any
						if err := aiCall("GET", "/watch/transcript"+q("id", w.ID, "minutes", fmt.Sprint(a.num("minutes", 3))), nil, &r); err == nil {
							r["note"] = "live_watch 가 받아 적어 둔 기록"
							return ok(r)
						}
					}
				}
			}
			sec := max(20, min(a.num("minutes", 3)*60, 900))
			return aiRun("live_tail", map[string]any{"src": src, "seconds": sec, "lang": a.str("lang"), "title": title}, 110*time.Second)
		}})

	reg(&tool{Name: "td_narrate", Title: "보는 영상에 해설 얹기 (TubeDeck)",
		Desc: "TubeDeck 에서 지금 보는 영상(유튜브·내 동영상)에 Claude 가 쓴 해설을 정한 시각마다 음성(+자막)으로 얹어 재생. 파일은 만들지 않음(유튜브 영상은 내려받지 않음). " +
			"해설 대본은 먼저 td_transcript·td_scenes·media_transcribe 등으로 영상을 파악한 뒤 쓰고, 사용자에게 보여 줘도 좋음. 해설이 나오는 동안 원래 소리는 줄어듦. action off 로 끔.",
		Props: []prop{{Name: "segments", Type: "array", Desc: "[{at: 초 또는 'm:ss', text: 해설}] (시각 순)", Items: map[string]any{"type": "object"}},
			{Name: "voice_name", Type: "string"}, {Name: "speed", Type: "number", Desc: "음성 빠르기 (기본 1.0)"},
			{Name: "from", Type: "string", Desc: "여기서부터 재생 (초 또는 m:ss, 비우면 지금 위치)"}, {Name: "action", Type: "string", Enum: []string{"on", "off"}}, pNightOK},
		run: func(a argMap) ([]any, error) {
			if a.str("action") == "off" {
				r, err := uiCall(appTD, "main", "narrate", map[string]any{"action": "off"}, false, 20*time.Second)
				if err != nil {
					return nil, err
				}
				return ok(r)
			}
			if err := nightCheck(a, "해설을 넣어 영상을"); err != nil {
				return nil, err
			}
			var segs []map[string]any
			for _, s := range a.objs("segments") {
				t, okT := secOf(s["at"])
				txt, _ := s["text"].(string)
				if !okT || strings.TrimSpace(txt) == "" {
					return nil, fmt.Errorf("segments 의 각 항목은 at(초 또는 m:ss)과 text 가 필요합니다: %v", s)
				}
				segs = append(segs, map[string]any{"at": t, "text": txt})
			}
			if len(segs) == 0 {
				return nil, errors.New("segments 가 비었습니다")
			}
			if err := ensureAIServer(); err != nil {
				return nil, err
			}
			args := map[string]any{"segments": segs, "voice_name": a.str("voice_name"), "speed": a.num("speed", 1.0)}
			if f := a.str("from"); f != "" {
				if t, okT := parseTime(f); okT {
					args["from"] = t
				}
			}
			r, err := uiCall(appTD, "main", "narrate", args, false, 90*time.Second)
			if err != nil {
				return nil, err
			}
			r["note"] = fmt.Sprintf("해설 %d개를 얹었습니다. 음성은 앞에서부터 차례로 만들어집니다 (처음엔 모델을 올리느라 10~30초)", len(segs))
			return ok(r)
		}})

	reg(&tool{Name: "ai_look", Title: "그림 한 장 살펴보기 (이 PC의 AI)", ReadOnly: true,
		Desc: "사진·캡처 한 장을 이 PC의 작은 모델로: ocr(글자 읽기) · ask(영어 예/아니오 질문의 '예' 확률) · objects(영어 물건 이름 → 위치·개수) · " +
			"scene(영어 묘사들과 맞는 정도) · faces(얼굴 찾기, photos 를 주면 그 사람과 닮은 정도) · describe. " +
			"Claude 가 직접 보는 것과 별개로, live_watch 조건의 기준값(threshold)을 정할 때 시험용으로 씀.",
		Props: []prop{{Name: "path", Type: "string", Desc: "사진 경로. " + pathHint}, {Name: "what", Type: "string", Enum: []string{"ocr", "ask", "objects", "scene", "faces", "describe"}},
			{Name: "question", Type: "string"}, {Name: "labels", Type: "array", Desc: "objects: 영어 물건 이름들"}, {Name: "texts", Type: "array", Desc: "scene: 영어 묘사들"},
			{Name: "photos", Type: "array", Desc: "faces: 기준 사진 경로들"}, {Name: "threshold", Type: "number"}},
		Required: []string{"path", "what"},
		run: func(a argMap) ([]any, error) {
			p, err := absPath(a.str("path"))
			if err != nil {
				return nil, err
			}
			args := map[string]any{"path": p, "what": a.str("what"), "question": a.str("question"), "labels": a.strs("labels"), "texts": a.strs("texts")}
			if a.has("threshold") {
				args["threshold"] = a.num("threshold", 0.35)
			}
			var ph []string
			for _, s := range a.strs("photos") {
				ap, err := absPath(s)
				if err != nil {
					return nil, err
				}
				ph = append(ph, ap)
			}
			if len(ph) > 0 {
				args["photos"] = ph
			}
			return aiRun("look", args, 90*time.Second)
		}})

	reg(&tool{Name: "tts_voices", Title: "음성 합성 목소리",
		Desc: "통역·해설·나레이션에 쓸 목소리. action: list(기본 목소리·내 목소리·학습시킨 목소리 trained — trained 이름으로 읽으면 그 목소리로 다시 학습한 모델이 읽음, 더 비슷함) · add(녹음 파일로 목소리 만들기: name, path, start, length — 사용자 본인 목소리나 허락받은 목소리만, 다른 사람 흉내 금지) · remove.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"list", "add", "remove"}}, {Name: "name", Type: "string"}, {Name: "path", Type: "string", Desc: "녹음 파일 (6초 이상 말소리). " + pathHint},
			{Name: "start", Type: "number", Desc: "녹음에서 쓸 시작 초"}, {Name: "length", Type: "number", Desc: "쓸 길이 초 (기본 40)"}},
		run: func(a argMap) ([]any, error) {
			args := map[string]any{"action": a.str("action"), "name": a.str("name")}
			if a.str("action") == "add" {
				p, err := absPath(a.str("path"))
				if err != nil {
					return nil, err
				}
				args["path"], args["start"], args["length"] = p, a.num("start", 0), a.num("length", 40)
			}
			return aiRun("voice", args, 100*time.Second)
		}})

	reg(&tool{Name: "tts_say", Title: "글 → 음성 파일",
		Desc: "글을 이 PC의 음성 합성(XTTS v2, 한국어 포함 17개 언어)으로 읽어 음성 파일(wav·mp3)로 저장 (기본: 음악\\MineMedia 음성). 나레이션 미리 듣기·안내 음성 등.",
		Props: []prop{{Name: "text", Type: "string"}, {Name: "voice", Type: "string", Desc: "목소리 (tts_voices)"}, {Name: "lang", Type: "string", Desc: "언어 코드 (기본 ko)"},
			{Name: "speed", Type: "number"}, {Name: "out", Type: "string", Desc: "저장할 경로 (.wav 또는 .mp3)"}},
		Required: []string{"text"},
		run: func(a argMap) ([]any, error) {
			out := a.str("out")
			if out == "" {
				out = freeName(filepath.Join(knownFolder("music"), "MineMedia 음성"), clip(a.str("text"), 20), ".wav")
			} else {
				p, err := absPath(out)
				if err != nil {
					return nil, err
				}
				out = p
			}
			return aiRun("tts", map[string]any{"text": a.str("text"), "voice": a.str("voice"), "lang": a.str("lang"), "speed": a.num("speed", 1.0), "out": out}, 100*time.Second)
		}})

	pPath := prop{Name: "path", Type: "string", Desc: "PC 영상 파일. " + pathHint}
	pLV := prop{Name: "video", Type: "string", Desc: "TubeDeck 내 동영상 'lv:…' (path 대신)"}
	reg(&tool{Name: "video_info", Title: "PC 영상 정보", ReadOnly: true,
		Desc:  "PC 영상 파일의 길이·크기·초당 장면 수·소리 유무.",
		Props: []prop{pPath, pLV},
		run: func(a argMap) ([]any, error) {
			p, err := localVideo(a.str("path"), a.str("video"))
			if err != nil {
				return nil, err
			}
			return aiRun("probe", map[string]any{"path": p}, 60*time.Second)
		}})
	reg(&tool{Name: "video_frames", Title: "PC 영상 장면 보기", ReadOnly: true,
		Desc: "PC 영상 파일의 여러 시점을 번호 붙인 한 장으로 (times 를 주면 그 시점들, 아니면 고르게 count 장 또는 every 초마다). 하나만 주면 큰 그림 한 장. 편집 구간 잡기용.",
		Props: []prop{pPath, pLV, {Name: "times", Type: "array", Desc: "시점들 (초 또는 m:ss)"}, {Name: "count", Type: "integer", Desc: "고르게 몇 장 (기본 12)"},
			{Name: "every", Type: "number", Desc: "몇 초마다 (최대 60장)"}, {Name: "height", Type: "integer"}},
		run: func(a argMap) ([]any, error) {
			p, err := localVideo(a.str("path"), a.str("video"))
			if err != nil {
				return nil, err
			}
			var ts []float64
			if arr, isArr := a.m["times"].([]any); isArr {
				for _, v := range arr {
					if t, okT := secOf(v); okT {
						ts = append(ts, t)
					}
				}
			}
			args := map[string]any{"path": p, "times": ts, "count": a.int("count", 12), "every": a.num("every", 0)}
			if a.has("height") {
				args["height"] = a.int("height", 360)
			}
			return aiRun("frames", args, 100*time.Second)
		}})

	reg(&tool{Name: "video_edit", Title: "PC 영상 편집 (자르기·이어 붙이기·제목·나레이션·자막·배경음악)",
		Desc: "PC 영상(내가 찍은·녹화한 것)을 편집안대로 새 파일로 만듦 (원본은 그대로, 기본 동영상\\MineMedia 편집). " +
			"순서: video_info·video_frames·media_transcribe·media_find 로 내용 파악 → 편집안과 해설 대본을 사용자에게 보여 주고 고침 → preview=true 로 빠른 시사본 → 최종. " +
			"clips: [{path 또는 video('lv:…' 또는 받아 둔 유튜브 영상 ID), start, end(초 또는 m:ss), volume(1), mute, speed, say(이 장면에서 읽을 해설), say_at(장면 안 몇 초 뒤)}] · " +
			"intro/outro: {text, sub, seconds, say} · narration: [{at(결과 영상 기준), text}] · voice·lang·speed(해설 음성) · subtitles: burn(기본)|srt|none · " +
			"transition: fade(기본)|cut · bgm: {path(사용자 음악), volume(0.12)} · duck(해설 동안 원래 소리, 0.25) · size(1920x1080) · fps(30). " +
			"유튜브 영상은 video_download 로 받아 둔 것만 video=영상ID 로 (하이라이트·요약본). 끝나면 show=true 면 TubeDeck 으로 틂.",
		Props: []prop{{Name: "clips", Type: "array", Items: map[string]any{"type": "object"}}, {Name: "intro", Type: "object"}, {Name: "outro", Type: "object"},
			{Name: "narration", Type: "array", Items: map[string]any{"type": "object"}}, {Name: "voice", Type: "string"}, {Name: "lang", Type: "string"}, {Name: "speed", Type: "number"},
			{Name: "subtitles", Type: "string", Enum: []string{"burn", "srt", "none"}}, {Name: "transition", Type: "string", Enum: []string{"fade", "cut"}}, {Name: "fade", Type: "number"},
			{Name: "bgm", Type: "object"}, {Name: "duck", Type: "number"}, {Name: "size", Type: "string"}, {Name: "fps", Type: "number"},
			{Name: "name", Type: "string", Desc: "결과 파일 이름"}, {Name: "out", Type: "string", Desc: "결과 경로 (.mp4)"}, {Name: "preview", Type: "boolean", Desc: "작고 빠른 시사본"},
			{Name: "show", Type: "boolean", Desc: "끝나면 TubeDeck 으로 틀기"}, pNightOK},
		Required: []string{"clips"},
		run: func(a argMap) ([]any, error) {
			clips := a.objs("clips")
			if len(clips) == 0 {
				return nil, errors.New("clips 가 비었습니다")
			}
			first := ""
			for i, c := range clips {
				ps, _ := c["path"].(string)
				vs, _ := c["video"].(string)
				p, err := localVideo(ps, vs)
				if err != nil {
					return nil, fmt.Errorf("장면 %d: %v", i+1, err)
				}
				c["path"] = p
				delete(c, "video")
				for _, k := range []string{"start", "end", "say_at"} {
					if v, has := c[k]; has {
						t, okT := secOf(v)
						if !okT {
							return nil, fmt.Errorf("장면 %d 의 %s 를 읽지 못했습니다: %v", i+1, k, v)
						}
						c[k] = t
					}
				}
				if first == "" {
					first = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
				}
			}
			var narr []map[string]any
			for _, n := range a.objs("narration") {
				t, okT := secOf(n["at"])
				if !okT {
					return nil, fmt.Errorf("narration 의 at 을 읽지 못했습니다: %v", n["at"])
				}
				n["at"] = t
				narr = append(narr, n)
			}
			out := a.str("out")
			if out == "" {
				name := a.str("name")
				if name == "" {
					name = first + "_편집"
				}
				if a.bool("preview") {
					name += "_시사본"
				}
				out = freeName(filepath.Join(knownFolder("videos"), "MineMedia 편집"), name, ".mp4")
			} else {
				p, err := absPath(out)
				if err != nil {
					return nil, err
				}
				if _, err := os.Stat(p); err == nil {
					return nil, fmt.Errorf("같은 이름의 파일이 이미 있습니다: %s (다른 이름을 주세요)", p)
				}
				out = p
			}
			args := map[string]any{"clips": clips, "narration": narr, "out": out}
			for _, k := range []string{"voice", "lang", "subtitles", "transition", "size"} {
				if v := a.str(k); v != "" {
					args[k] = v
				}
			}
			for _, k := range []string{"speed", "fade", "duck", "fps"} {
				if a.has(k) {
					args[k] = a.num(k, 0)
				}
			}
			for _, k := range []string{"intro", "outro", "bgm"} {
				if v, has := a.m[k]; has && v != nil {
					if m, isMap := v.(map[string]any); isMap && k == "bgm" {
						if bp, _ := m["path"].(string); bp != "" {
							ap, err := absPath(bp)
							if err != nil {
								return nil, err
							}
							m["path"] = ap
						}
					}
					args[k] = v
				}
			}
			args["preview"] = a.bool("preview")
			res, err := aiRun("render", args, 100*time.Second)
			if err != nil || !a.bool("show") {
				return res, err
			}
			if _, e := os.Stat(out); e != nil {
				return append(res, textC("아직 만드는 중이라 끝난 뒤 td_open 등으로 틀어 주세요")), nil
			}
			if e := nightCheck(a, "만든 영상을"); e != nil {
				return append(res, textC("밤이라 틀지 않았습니다: 사용자에게 물어보고 틀어 달라고 하면 TubeDeck 으로 여세요")), nil
			}
			if _, _, e := appTD.do("POST", "/api/local/open", map[string]any{"Paths": []string{out}}, 15*time.Second); e == nil {
				mcpBringFront(appTD)
				return append(res, textC("TubeDeck 으로 틀었습니다")), nil
			}
			return res, nil
		}})
}

// 'HH:MM' (오늘, 지났으면 내일) 또는 '+분'
func parseStartAt(s string, now time.Time) (time.Time, error) {
	if strings.HasPrefix(s, "+") {
		m, err := strconv.ParseFloat(strings.TrimSpace(s[1:]), 64)
		if err != nil || m < 0 {
			return now, fmt.Errorf("start_at 을 읽지 못했습니다: %s ('+10' 처럼)", s)
		}
		return now.Add(time.Duration(m * float64(time.Minute))), nil
	}
	t, err := time.ParseInLocation("15:04", s, time.Local)
	if err != nil {
		return now, fmt.Errorf("start_at 을 읽지 못했습니다: %s ('21:30' 처럼)", s)
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
	if at.Before(now) {
		at = at.Add(24 * time.Hour)
	}
	return at, nil
}
