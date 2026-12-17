package main

import (
	"sync"
	"time"
)

// 창은 한 번에 하나만 엶: 트레이 더블클릭이나 폰 명령이 몰려도 새 창이 여러 개 뜨지 않게
// (새 창이 뜨고 연결되기까지 몇 초 걸리는 사이에 또 열지 않음)
var uiOpenAt struct {
	sync.Mutex
	t time.Time
}

func openUIOnce(url string) bool {
	uiOpenAt.Lock()
	if time.Since(uiOpenAt.t) < 10*time.Second {
		uiOpenAt.Unlock()
		return false
	}
	uiOpenAt.t = time.Now()
	uiOpenAt.Unlock()
	openUI(url)
	return true
}

// 창이 실제로 떠서 화면을 불러갔음: 다음 '열기'를 바로 받을 수 있게 막아 둔 것을 풂
// (막아 두기만 하면, 창을 닫고 곧바로 다시 열려고 할 때 10초 동안 아무 반응이 없음)
func uiOpened() {
	uiOpenAt.Lock()
	uiOpenAt.t = time.Time{}
	uiOpenAt.Unlock()
}
