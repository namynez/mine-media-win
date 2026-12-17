//go:build !windows

package main

// Windows가 아닌 곳(시험용): 아이콘 없이 API만
import "fmt"

func guiRun()                      { select {} }
func guiTip(s string)              { logf("tip: %s", s) }
func guiNotify(title, text string) { logf("notify: %s / %s", title, text); fmt.Print("") }
func guiQuit()                     {}
func setRunAtLogin(on bool)        {}

func guiAIShow()   { logf("AI 창: %+v", aiCur()) }
func guiAIUpdate() {}

func uiDump(dir string) {}
