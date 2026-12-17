package main

import "syscall"

var pAllowFg = syscall.NewLazyDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// 지금 사용자가 막 클릭해서 이 프로세스가 '앞으로 나올 권한'을 갖고 있을 때,
// 그 권한을 다른 프로세스(이미 떠 있는 프로그램, 새로 뜨는 Edge 창)에도 넘겨 줌.
// 이게 없으면 Windows가 새 창을 앞으로 못 나오게 막고 작업 표시줄에서 깜박이게만 함.
func allowFg() { pAllowFg.Call(^uintptr(0) /*ASFW_ANY*/) }
