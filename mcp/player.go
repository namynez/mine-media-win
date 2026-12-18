package main

// 다른 브라우저 창에서 보는 영상(다운로드가 안 되는 사이트 포함)을 그 사이트 플레이어 그대로 다룸:
// 찾은 장면으로 옮기기·재생·멈춤·하이라이트 차례로 틀기. 사본을 만들지 않음.

import (
	"errors"
	"fmt"
)

func init() {
	reg(&tool{Name: "window_player", Title: "다른 창의 영상 플레이어 다루기 (장면 이동·하이라이트 이어 틀기)",
		Desc: "브라우저 창(screen_windows)의 영상 플레이어를 UI 자동화로 다룸 — 다운로드가 안 되는 사이트도 그 사이트 플레이어로 정상 배속 재생. " +
			"action: seek(at 위치로) · play · pause · highlights(clips=[{start,end,label}] 를 차례로 옮겨 가며 틀고 끝나면 멈춤) · status · stop(하이라이트 멈춤). " +
			"at·start·end 는 원래 영상 위치 (live_watch events 의 at). 재생 위치 막대 값이 %로만 나오는 사이트는 duration(영상 길이)을 줌. " +
			"그 창을 앞으로 가져오고 마우스를 움직이므로 사용자가 요청했을 때만. 배속은 사이트 메뉴에서 사용자가 1배속으로 (자동으로 못 바꿈). 결과의 method 가 click 이면 위치가 1~2초 어긋날 수 있음.",
		Props: []prop{{Name: "window", Type: "string", Desc: "창 제목·프로그램 이름 일부 또는 hwnd"},
			{Name: "action", Type: "string", Enum: []string{"seek", "play", "pause", "highlights", "status", "stop"}},
			{Name: "at", Type: "string", Desc: "seek: 초 또는 m:ss"},
			{Name: "duration", Type: "string", Desc: "영상 전체 길이 (초 또는 h:mm:ss, 막대가 %일 때 필요)"},
			{Name: "clips", Type: "array", Items: map[string]any{"type": "object"}, Desc: "highlights: [{start, end, label}] (초 또는 m:ss)"}},
		Required: []string{"window", "action"},
		run: func(a argMap) ([]any, error) {
			body := map[string]any{"window": a.str("window"), "action": a.str("action")}
			if a.has("duration") {
				d, okD := secOf(a.m["duration"])
				if !okD {
					return nil, fmt.Errorf("duration 을 읽지 못했습니다")
				}
				body["duration"] = d
			}
			switch a.str("action") {
			case "seek":
				t, okT := secOf(a.m["at"])
				if !okT {
					return nil, errors.New("at(위치)이 필요합니다")
				}
				body["sec"] = t
			case "highlights":
				var cs []map[string]any
				for i, c := range a.objs("clips") {
					s, ok1 := secOf(c["start"])
					e, ok2 := secOf(c["end"])
					if !ok1 || !ok2 || e <= s {
						return nil, fmt.Errorf("장면 %d 의 start·end 를 읽지 못했습니다", i+1)
					}
					cs = append(cs, map[string]any{"start": s, "end": e, "label": c["label"]})
				}
				body["clips"] = cs
			}
			var r map[string]any
			if err := aiCall("POST", "/screen/player", body, &r); err != nil {
				return nil, err
			}
			return ok(r)
		}})
}
