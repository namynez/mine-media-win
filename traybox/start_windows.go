package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// 창 없이 실행하고 끝날 때까지 기다림 (오류 글은 함께)
func runArgsWait(path string, args ...string) error {
	c := exec.Command(path, args...)
	c.Dir = filepath.Dir(path)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	if out, err := c.CombinedOutput(); err != nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return errors.New(s)
		}
		return err
	}
	return nil
}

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
