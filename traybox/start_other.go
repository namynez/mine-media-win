//go:build !windows

package main

import "os/exec"

func startArgs(path string, args ...string) error {
	c := exec.Command(path, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}
