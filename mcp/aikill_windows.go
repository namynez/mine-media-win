package main

import (
	"os/exec"
	"strings"
	"syscall"
)

// 로컬 AI 폴더의 프로그램(python·ffmpeg 등)을 모두 끔
func aiKillProcs() {
	dir := strings.ReplaceAll(aiDir(), "'", "''")
	ps := "Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith('" + dir + "\\', 'OrdinalIgnoreCase') } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }"
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	c.Run()
}
