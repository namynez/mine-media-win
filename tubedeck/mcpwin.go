package main

import (
	"fmt"
	"time"
)

// MCP: TubeDeck 창 다루기
func mcpWin(act string) (string, error) {
	switch act {
	case "show", "restore": // 창을 앞으로 (없으면 열기)
		if mcpUIPage("mini") != nil && mcpUIPage("main") == nil {
			closeMiniWindow()
		}
		if !bringMainWindowFront() {
			openUIOnce(appURL)
			return "창을 열었습니다", nil
		}
		return "창을 앞으로 가져왔습니다", nil
	case "minimize": // 작업 표시줄로 내리기
		minimizeMainWindow()
		return "창을 내렸습니다", nil
	case "fullscreen": // 창 전체 화면 켜기/끄기 (F11)
		toggleMainFullscreen()
		return "전체 화면을 바꿨습니다", nil
	case "mini_close":
		closeMiniWindow()
		time.Sleep(300 * time.Millisecond)
		return "미니 창을 닫았습니다", nil
	}
	return "", fmt.Errorf("모르는 창 동작: %s (show·minimize·fullscreen·mini_close)", act)
}
