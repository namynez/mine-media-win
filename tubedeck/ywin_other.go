//go:build !windows

package main

// 따라다니는 유튜브 창은 Windows 에서만 (브라우저 모드가 PC 만)
func ywinOpen(id string, t int) bool { return false }
func ywinPos(r ywinRect)             {}
func ywinClose()                     {}
func ywinFront()                     {}
func ywinState() ywinInfo            { return ywinInfo{} }
