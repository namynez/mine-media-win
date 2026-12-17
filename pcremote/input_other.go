//go:build !windows

package main

// Windows가 아닐 때(시험용): 입력을 실제로 넣지 않고 기록만 함

import (
	"fmt"
	"sync"
)

var fakeIn = struct {
	sync.Mutex
	log []string
	big bool
}{}

func fakeRec(s string) {
	logf("fake: %s", s)
	fakeIn.Lock()
	fakeIn.log = append(fakeIn.log, s)
	if len(fakeIn.log) > 5000 {
		fakeIn.log = fakeIn.log[1000:]
	}
	fakeIn.Unlock()
}

// 시험에서 기록을 꺼내 봄
func fakeTake() []string {
	fakeIn.Lock()
	defer fakeIn.Unlock()
	out := fakeIn.log
	fakeIn.log = nil
	return out
}

func inMove(dx, dy int32)       { fakeRec(fmt.Sprintf("move %d %d", dx, dy)) }
func inButton(b int, down bool) { fakeRec(fmt.Sprintf("btn %d %v", b, down)) }
func inWheel(v, h int32)        { fakeRec(fmt.Sprintf("wheel %d %d", v, h)) }
func inKey(vk uint16, down bool) {
	fakeRec(fmt.Sprintf("key %#x %v", vk, down))
}
func inText(s string) { fakeRec("text " + s) }
func inPower(a string) error {
	fakeRec("power " + a)
	return nil
}

func ptrActivity() {
	if pcSettings().PtrScale > 1 {
		fakeIn.Lock()
		if !fakeIn.big {
			fakeIn.big = true
			fakeIn.log = append(fakeIn.log, "ptr big")
		}
		fakeIn.Unlock()
	}
}
func ptrRestore(why string) {
	fakeIn.Lock()
	if fakeIn.big {
		fakeIn.big = false
		fakeIn.log = append(fakeIn.log, "ptr restore "+why)
	}
	fakeIn.Unlock()
}
func ptrWatch()       {}
func pointerRecover() {}

func openUI(url string)                  { fmt.Println("열기:", url) }
func bringWindowFront(title string) bool { return false }
