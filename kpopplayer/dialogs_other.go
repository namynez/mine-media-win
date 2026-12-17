//go:build !windows

package main

func pickMusicFiles() []string            { return nil }
func pickMusicFolder() (string, bool)     { return "", false }
func revealFile(path string)              { logf("탐색기: %s", path) }
func decodeCP949(b []byte) (string, bool) { return "", false }
func dlgMainWindow() uintptr              { return 0 }
func dlgFront(h uintptr)                  {}
