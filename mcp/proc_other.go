//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func startDetached(exe, dir string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cmd.Start()
}

func msgBox(title, text string, isErr bool) { fmt.Println(title + "\n" + text) }

func hideConsole() {}

func knownFolder(kind string) string {
	m := map[string][]string{"pictures": {"Pictures", "사진"}, "desktop": {"Desktop", "바탕화면"}, "downloads": {"Downloads", "다운로드"},
		"documents": {"Documents", "문서"}, "videos": {"Videos", "비디오"}, "music": {"Music", "음악"}, "home": {""}}
	if n, ok := m[kind]; ok {
		return homeSub(n...)
	}
	return ""
}

func hideCmd(cmd *exec.Cmd) {}

func startDetachedEnv(exe, dir string, env []string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cmd.Start()
}
