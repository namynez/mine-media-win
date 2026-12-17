//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func hideWindow(cmd *exec.Cmd)    {}
func hideWindowLow(cmd *exec.Cmd) {}
func setupProcessJob()            {}
func openUI(url string)           { fmt.Println("열기:", url) }

func launchAppWindow(url string, extra ...string) bool { return false }
func findAppBrowser() string {
	for _, p := range []string{"/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}
func protectData(d []byte) ([]byte, error)   { return d, nil }
func unprotectData(d []byte) ([]byte, error) { return d, nil }

func startDetached(path string) error { return exec.Command(path).Start() }
func startDetachedArgs(path string, args ...string) error {
	c := exec.Command(path, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func profileProcessRunning(prof string) bool { return false }

func bringLoginWindowFront(pid int, prof string) bool { return false }

func closeLoginWindow(pid int, prof string) bool { return false }
func startOutsideJob(cmd *exec.Cmd)              {}

func loginBrowserPid(prof string) int { return 0 }

func openFolder(dir string)          {}
func openMiniWindow(url string) bool { return false }
func setMiniTopmost(on, place bool)  {}
func closeMiniWindow()               {}

func pickFolder(title, initial string) (string, bool) { return "", false }
func diskFree(dir string) uint64                      { return 0 }

type driveInfo struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

func listDrives() []driveInfo           { return []driveInfo{{Path: "/", Name: "/", Kind: "disk"}} }
func userPlaces() [][2]string           { return nil }
func isHiddenEntry(fi os.FileInfo) bool { return false }

func bringMainWindowFront() bool { return false }
func minimizeMainWindow()        {}
func mainIsMinimized() bool      { return false }
func toggleMainFullscreen()      {}

func pickFiles(title string) []string { return nil }
func recycleFile(path string) error   { return os.Remove(path) }
func revealFile(path string)          {}

func mainWindowExists() bool            { return false }
func askOfflineClose(msg string) string { return "keep" }

func killTree(p *os.Process) {
	if p != nil {
		p.Kill()
	}
}
