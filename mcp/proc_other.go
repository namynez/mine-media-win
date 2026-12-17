//go:build !windows

package main

import (
	"fmt"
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
