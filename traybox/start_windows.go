package main

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

// 창 없이 따로 실행 (트레이가 끝나도 계속)
func startArgs(path string, args ...string) error {
	c := exec.Command(path, args...)
	c.Dir = filepath.Dir(path)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x01000000 | 0x08000000}
	if err := c.Start(); err != nil {
		c = exec.Command(path, args...)
		c.Dir = filepath.Dir(path)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		if err := c.Start(); err != nil {
			return err
		}
	}
	go c.Wait()
	return nil
}
