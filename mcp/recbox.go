package main

// 화면 녹화 조절 상자 (트레이가 그림): 사용자가 창을 고르고 [● 녹화 시작]·[■ 멈추기]를 직접 누름.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

func init() {
	reg(&tool{Name: "record_box", Title: "화면 녹화 조절 상자 띄우기",
		Desc: "사용자가 녹화하겠다고 하면 이걸 먼저 띄움: 화면 위에 '화면 녹화' 상자(트레이) — 창 목록에서 고르거나 [창을 눌러서 고르기], 배속, " +
			"'재생에 맞춰 녹화'(기본 켬: 재생되면 시작, 일시정지 동안 쉼, 2분 넘게 멈추면 저장) · '영상 부분만 남기기'(기본 켬), [● 녹화 시작]·시간·멈춤 경고·[■ 녹화 멈추기]·저장 뒤 [재생]·[폴더 열기]. " +
			"window 를 주면 그 창을 미리 골라 둠. 녹화 파일은 동영상\\MineMedia 녹화 → 끝난 뒤 live_watch(list) 의 video_file 이나 그 폴더에서 분석·하이라이트. " +
			"Claude 가 대신 시작·멈춰야 할 때(예약·길이 지정)는 live_watch(record_video, start_at, stop_after, wait_play).",
		Props: []prop{{Name: "window", Type: "string", Desc: "미리 고를 창 (제목 일부·프로그램 이름·hwnd), 비우면 사용자가 고름"}},
		run: func(a argMap) ([]any, error) {
			b, _ := json.Marshal(map[string]any{"window": a.str("window")})
			req, _ := http.NewRequest("POST", "http://127.0.0.1:37890/api/recbox", bytes.NewReader(b))
			req.Header.Set("X-MineMedia-Tray", "1")
			req.Header.Set("Content-Type", "application/json")
			resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
			if err != nil {
				return nil, errors.New("MineMedia 트레이가 꺼져 있습니다. 시작 메뉴에서 MineMedia 를 켜 주세요")
			}
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				return nil, errors.New("트레이가 이 기능을 모릅니다 (MineMedia 를 새 버전으로 설치해 주세요)")
			}
			return ok("화면 녹화 상자를 띄웠습니다. 사용자가 창을 고르고 [● 녹화 시작]을 누르면 됩니다 (기본: 영상이 재생되기 시작하면 녹화)")
		}})
}
