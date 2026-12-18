package main

// 유튜브 영상을 TubeDeck 보관함(오프라인 저장)에 받아 두고 그 파일로 분석·하이라이트 편집.
// 받은 파일은 TubeDeck 보관함에만 있음 (음악 파일 내보내기 아님). 분석 도구는 보관본이 있으면 자동으로 그걸 씀.

import (
	"errors"
	"fmt"
	"time"
)

type offState struct {
	Status, Err, Title, Path string
	Progress                 float64
	Size                     int64
	Height                   int
}

func offStatus(id string) (offState, error) {
	var s offState
	err := appTD.getJSON("/api/mcp/offline"+q("id", id), &s)
	return s, err
}

// 보관해 둔 유튜브 영상 파일 경로 (없으면 "")
func offlinePath(video string) string {
	id, err := vidID(video)
	if err != nil {
		return ""
	}
	if s, err := offStatus(id); err == nil && s.Status == "done" {
		return s.Path
	}
	return ""
}

func init() {
	longTools["video_download"] = true
	reg(&tool{Name: "video_download", Title: "유튜브 영상을 분석용으로 받아 두기 (TubeDeck 보관함)",
		Desc: "유튜브 영상을 TubeDeck 보관함(오프라인 저장)에 mp4 로 받음. 받아 두면 video_survey·video_recipe·lecture_prepare·video_track 등이 자동으로 그 파일을 씀 " +
			"(인터넷 스트림보다 빠르고, 연습을 여러 번 해도 같은 화면·정확한 프레임). video_edit 의 clips 에 video(영상 ID)로 넣어 하이라이트·요약본을 만들 수 있음. " +
			"긴 영상을 여러 번 훑을 일(스포츠 하이라이트·여러 단계 분석)이면 먼저 받는 게 좋음. 생방송은 안 됨. action: save(기본, 받을 때까지 기다림)|status",
		Props: []prop{{Name: "video", Type: "string", Desc: "영상 ID·주소, 'now' = TubeDeck 에서 보는 영상"},
			{Name: "quality", Type: "number", Desc: "세로 화소 이하로 (360·480·720·1080, 기본 1080)"},
			{Name: "action", Type: "string", Enum: []string{"save", "status"}},
			{Name: "wait", Type: "boolean", Desc: "다 받을 때까지 기다림 (기본 true)"}},
		run: func(a argMap) ([]any, error) {
			v := a.str("video")
			var id string
			var err error
			if v == "" || v == "now" {
				id, _, _, err = tdNow()
			} else {
				id, err = vidID(v)
			}
			if err != nil {
				return nil, err
			}
			if a.str("action") == "status" {
				s, err := offStatus(id)
				if err != nil {
					return nil, err
				}
				return []any{textC(offText(id, s))}, nil
			}
			if err := appTD.ensure(); err != nil {
				return nil, err
			}
			if err := appTD.postJSON("/api/mcp/offline", map[string]any{"id": id, "quality": a.int("quality", 1080)}, nil); err != nil {
				return nil, err
			}
			if a.has("wait") && !a.bool("wait") {
				s, _ := offStatus(id)
				return []any{textC(offText(id, s) + "\n다 받았는지는 action=status 로 확인")}, nil
			}
			c := curCtx()
			limit := time.Now().Add(20 * time.Minute)
			if c != nil && c.long {
				limit = time.Now().Add(6 * time.Hour)
			}
			last := -1.0
			for {
				s, err := offStatus(id)
				if err != nil {
					return nil, err
				}
				switch s.Status {
				case "done":
					return []any{textC(offText(id, s))}, nil
				case "error":
					return nil, fmt.Errorf("받지 못했습니다: %s", s.Err)
				case "none":
					return nil, errors.New("보관함에 들어가지 않았습니다")
				}
				if c != nil && c.report != nil && s.Progress != last {
					last = s.Progress
					c.report(fmt.Sprintf("받는 중 %.0f%%", s.Progress*100), s.Progress*100)
				}
				if time.Now().After(limit) {
					return []any{textC(offText(id, s) + "\n아직 받는 중 — 나중에 action=status 로 확인")}, nil
				}
				time.Sleep(2 * time.Second)
			}
		}})
}

func offText(id string, s offState) string {
	switch s.Status {
	case "done":
		return fmt.Sprintf("받아 둠: %s (%dp, %.0fMB)\n%s\n이제 분석 도구는 이 파일을 씀. 편집은 video_edit clips 에 video=%q", s.Title, s.Height, float64(s.Size)/1e6, s.Path, id)
	case "none":
		return "보관함에 없음"
	}
	return fmt.Sprintf("%s: %s %.0f%%", s.Title, s.Status, s.Progress*100)
}
