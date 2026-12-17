package main

import "fmt"

// MCP: MineMusic 창 다루기
func mcpWin(act string) (string, error) {
	switch act {
	case "show", "restore": // 큰 창을 앞으로 (미니 플레이어에서 돌아옴, 없으면 열기)
		if !showMainWindow() {
			openUIOnce(appURL)
			return "창을 열었습니다", nil
		}
		return "창을 앞으로 가져왔습니다", nil
	case "mini": // 미니 플레이어로 (큰 창은 내림)
		miniOpen()
		return "미니 플레이어로 바꿨습니다", nil
	case "minimize", "mini_only": // 미니 플레이어만 남기고 큰 창은 작업 표시줄에서도 숨김
		miniOpenHidden()
		return "미니 플레이어만 남겼습니다", nil
	case "mini_close":
		miniHide()
		return "미니 플레이어를 숨겼습니다", nil
	}
	return "", fmt.Errorf("모르는 창 동작: %s (show·mini·minimize·mini_close)", act)
}
