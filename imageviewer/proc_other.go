//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd)               {}
func setupProcessJob()                       {}
func openUI(url string)                      { fmt.Println("열기:", url) }
func bringMainWindowFront()                  {}
func killProfileBrowsers(profile string)     {}
func launchMiniWindow(url string)            { fmt.Println("미니:", url) }
func setMiniTopmost(on bool)                 {}
func launchSaverWindow(url string) *exec.Cmd { fmt.Println("보호기:", url); return nil }
func killTree(pid int)                       { syscall.Kill(pid, syscall.SIGKILL) }
func setWallpaperSingle(path, style string) error {
	fmt.Println("배경:", path, style)
	return nil
}
func setWallpaperSlideshow(folder, style string, minutes int, shuffle bool) error {
	fmt.Println("배경 슬라이드:", folder, style, minutes, shuffle)
	return nil
}
func enableScreenSaver(scr string, timeoutSec int) error { return errors.New("Windows 전용") }
func disableScreenSaver() error                          { return nil }
func screenSaverState() (bool, int)                      { return false, 0 }
func openScreenSaverSettings()                           {}
func openDefaultAppsSettings()                           {}
func setRunAtLogin(on bool)                              {}
func recycleFile(path string) error                      { return os.Remove(path) }
func revealFile(path string)                             { fmt.Println("탐색기:", path) }
func openWithDialog(path string)                         {}
func isHiddenEntry(fi os.FileInfo) bool                  { return len(fi.Name()) > 0 && fi.Name()[0] == '.' }
func pickImageFiles(initial string) []string             { return nil }
func pickSaveFile(initial, ext string) (string, bool)    { return "", false }
func pickFolder(title, initial string) (string, bool)    { return "", false }
func readClipboardImage() ([]byte, error) {
	return nil, errors.New("클립보드에 그림이 없습니다")
}
func startTray()                                    {}
func stopTray()                                     {}
func trayActive() bool                              { return false }
func localTrayShow(tip string)                      {}
func localTrayHide()                                {}
func trayItems() []trayItem                         { return []trayItem{{ID: 1, Label: "열기"}} }
func trayDo(id int)                                 {}
func notify(title, msg string)                      { fmt.Println("알림:", title, msg) }
func notifyAction(title, msg string, action func()) { fmt.Println("알림:", title, msg) }
func openURL(u string)                              { fmt.Println("주소:", u) }
