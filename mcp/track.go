package main

// 사물·인물 추적 (SAM 3): 녹화 영상은 미리 계산해서 TubeDeck 재생 화면 위에 표시(또는 PC 영상은 표시를 그린 새 파일),
// 다른 창(브라우저·플레이어)은 실시간으로 그 창 위에 투명한 표시 창을 겹쳐 그림.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	longTools["video_track"] = true
	reg(&tool{Name: "video_track", Title: "녹화 영상에서 대상 추적·표시",
		Desc: "유튜브·내 동영상·PC 영상에서 글로 말한 대상(사물·사람·동물…)을 찾아 같은 번호로 계속 따라감(SAM 3, 이 PC 그래픽카드). " +
			"결과: 대상 목록(번호·나온 시간) + 대상마다 상자를 그린 모아 보기. show=true 면 TubeDeck 재생 화면 위에 상자·윤곽이 재생 위치에 맞춰 따라다님(ids 로 고른 번호만). " +
			"PC 영상 파일은 render=true 로 표시가 그려진 새 영상(동영상\\MineMedia 추적)도 만듦 (유튜브 영상은 video_download 로 받아 둔 것만). " +
			"prompts 는 영어 짧은 말 ('person in red shirt', 'soccer ball', 'white car'). 특정 인물은 옷·특징으로. 시간: 영상 1분당 대략 10~30초(추정) — start·end 로 줄일 것. 생방송·다른 창은 window_track.",
		Props: []prop{{Name: "video", Type: "string", Desc: "유튜브 영상 ID·주소 (비우면 TubeDeck 에서 지금 보는 것)"}, {Name: "path", Type: "string", Desc: "PC 영상 파일. " + pathHint},
			{Name: "prompts", Type: "array", Desc: "추적할 대상 (영어)", Items: map[string]any{"type": "string"}},
			{Name: "start", Type: "string", Desc: "시작 (초 또는 m:ss)"}, {Name: "end", Type: "string", Desc: "끝"},
			{Name: "fps", Type: "number", Desc: "1초에 몇 장 계산 (기본 6, 빠른 움직임은 10~15)"},
			{Name: "show", Type: "boolean", Desc: "TubeDeck 재생 화면 위에 표시 (그 영상을 TubeDeck 에서 보고 있거나 열 때)"},
			{Name: "ids", Type: "array", Desc: "표시할 대상 번호만 (비우면 모두)", Items: map[string]any{"type": "integer"}},
			{Name: "render", Type: "boolean", Desc: "PC 영상 파일: 표시를 그린 새 영상으로 저장"},
			{Name: "hide", Type: "boolean", Desc: "TubeDeck 의 추적 표시 끄기 (다른 값 없이)"}},
		run: func(a argMap) ([]any, error) {
			if a.bool("hide") {
				r, err := uiCall(appTD, "main", "track", map[string]any{"action": "off"}, false, 20*time.Second)
				if err != nil {
					return nil, err
				}
				return ok(r)
			}
			var ps []string
			if v, okk := a.m["prompts"].([]any); okk {
				for _, x := range v {
					if s, _ := x.(string); strings.TrimSpace(s) != "" {
						ps = append(ps, s)
					}
				}
			}
			if len(ps) == 0 {
				return nil, fmt.Errorf("prompts 가 필요합니다 (영어 짧은 말)")
			}
			vsrc, _, title, source, err := recipeSource(a, 720)
			if err != nil {
				return nil, err
			}
			args := map[string]any{"src": vsrc, "prompts": ps, "start": a.str("start"), "end": a.str("end"), "fps": a.num("fps", 6)}
			if a.bool("render") {
				if !filepath.IsAbs(vsrc) {
					return nil, fmt.Errorf("받아 두지 않은 유튜브 영상은 파일로 만들지 않습니다 (video_download 로 먼저 받거나 show=true 로 TubeDeck 위에 표시)")
				}
				dir := filepath.Join(userDir("동영상"), "MineMedia 추적")
				args["render_to"] = filepath.Join(dir, fmt.Sprintf("%s_추적_%s.mp4", title, time.Now().Format("0102_150405")))
			}
			res, err := aiRun("track", args, 100*time.Second)
			if err != nil || !a.bool("show") {
				return res, err
			}
			key := ""
			for _, c := range res {
				if m, _ := c.(map[string]any); m != nil {
					if t, _ := m["text"].(string); strings.Contains(t, `"id"`) {
						if i := strings.Index(t, `"id":"`); i >= 0 {
							rest := t[i+6:]
							key = rest[:strings.Index(rest, `"`)]
						}
					}
				}
			}
			if key == "" {
				return append(res, textC("(아직 계산 중이라 표시는 끝난 뒤 video_track(show=true) 를 한 번 더 부르면 됨)")), nil
			}
			var ids []any
			if v, okk := a.m["ids"].([]any); okk {
				ids = v
			}
			op := map[string]any{"action": "on", "id": key, "ids": ids}
			if a.str("path") == "" {
				op["video"] = source
			}
			r, err := uiCall(appTD, "main", "track", op, false, 20*time.Second)
			if err != nil {
				return append(res, textC("TubeDeck 표시 실패: "+err.Error())), nil
			}
			return append(res, textC("TubeDeck 표시: "+jsonText(r))), nil
		}})

	reg(&tool{Name: "window_track", Title: "다른 창 실시간 추적 표시",
		Desc: "다른 프로그램 창(크롬·브레이브·치지직·플레이어·TubeDeck 생방송 창 등)의 화면에서 글로 말한 대상을 실시간으로 따라가며 그 창 바로 위에 투명한 표시 창으로 상자·윤곽을 그림 " +
			"(마우스는 아래 창으로 통과, 창을 옮기면 따라감, 0.2~0.5초쯤 늦게 따라옴). action: start(window, prompts, fps) · status · stop(id 또는 all). " +
			"그래픽카드를 계속 쓰므로 다 보면 stop. 한 번에 하나만. 창은 screen_windows 로.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"start", "status", "stop"}},
			{Name: "window", Type: "string", Desc: "창 (제목·프로그램 이름 일부 또는 hwnd)"},
			{Name: "prompts", Type: "array", Desc: "추적할 대상 (영어)", Items: map[string]any{"type": "string"}},
			{Name: "fps", Type: "number", Desc: "1초에 몇 번 계산 (기본 8)"}, {Name: "id", Type: "string"}},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			if err := ensureAIServer(); err != nil {
				return nil, err
			}
			var r map[string]any
			switch a.str("action") {
			case "start":
				var ps []any
				if v, okk := a.m["prompts"].([]any); okk {
					ps = v
				}
				if err := aiCall("POST", "/track/live/start", map[string]any{"window": a.str("window"), "prompts": ps, "fps": a.num("fps", 8)}, &r); err != nil {
					return nil, err
				}
				r["note"] = "추적 모델을 처음 올리면 10~60초 뒤부터 표시가 나타남 (처음 쓰면 약 3.5GB 받음). status 로 대상·속도 확인, 다 보면 stop."
			case "stop":
				id := a.str("id")
				if id == "" {
					id = "all"
				}
				if err := aiCall("POST", "/track/live/stop", map[string]any{"id": id}, &r); err != nil {
					return nil, err
				}
			default:
				if err := aiCall("GET", "/track/live/status", nil, &r); err != nil {
					return nil, err
				}
			}
			return ok(r)
		}})
}

func userDir(kor string) string {
	home, _ := os.UserHomeDir()
	m := map[string]string{"동영상": "Videos", "사진": "Pictures", "문서": "Documents", "음악": "Music", "다운로드": "Downloads", "바탕 화면": "Desktop"}
	return filepath.Join(home, m[kor])
}
