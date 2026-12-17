//go:build !windows

package main

// 윈도우가 아닌 환경(개발/테스트용)에서는 창 제어 없이 동작

func startMiniWatcher()            {}
func miniShutdown()                {}
func miniOpen()                    { logf("mini open (no-op)") }
func miniRestore()                 {}
func miniHide()                    {}
func miniOpenHidden()              {}
func miniIsDown() bool             { return false }
func miniMetrics(m MiniMetrics)    {}
func miniPos() (int, int)          { return 0, 0 }
func miniMove(x, y int, save bool) {}

func miniAlphaNow() {}
