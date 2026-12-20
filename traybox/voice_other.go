//go:build !windows

package main

import "errors"

func guiVoiceHotkey() {}
func guiVoiceUpdate() {}
func voiceEditNames() {}

func micListen(stop <-chan struct{}, lv func(float64)) ([]byte, error) {
	return nil, errors.New("마이크는 Windows 에서만")
}

func shellOpen(target string) error { return errors.New("Windows 에서만") }

func listStartApps() []startApp { return nil }

func playWav(path string) {}
