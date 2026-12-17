//go:build !windows

package main

import (
	"fmt"
	"os/exec"
)

func hideWindow(cmd *exec.Cmd) {}
func setupProcessJob()         {}
func openUI(url string)        { fmt.Println("열기:", url) }
func openExternal(u string) error { fmt.Println("브라우저:", u); return nil }

func launchDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
