//go:build !windows

package main

import "os/exec"

func runArgsWait(path string, args ...string) error { return exec.Command(path, args...).Run() }

func startArgs(path string, args ...string) error {
	c := exec.Command(path, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}
