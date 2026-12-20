//go:build !windows

package main

import (
	"errors"
	"time"
)

var errWinOnly = errors.New("Windows 에서만 돼요")

type winInfo struct {
	Title string `json:"title"`
	App   string `json:"app"`
	Pid   int    `json:"pid"`
	Max   bool   `json:"maximized,omitempty"`
}

func psCall(fn string, args any, timeout time.Duration) (any, error) { return nil, errWinOnly }
func pcKeysX(s string) error                                         { return errWinOnly }
func pcWindowsX() []winInfo                                          { return nil }
func pcFindWindowX(q string) (winInfo, error)                        { return winInfo{}, errWinOnly }
func pcWindowActX(w winInfo, act string) error                       { return errWinOnly }
func pcLockX() error                                                 { return errWinOnly }
func pcMonitorOffX()                                                 {}
func pcSuspendX(h bool) error                                        { return errWinOnly }
func pcRunX(name string, args ...string) (string, error)             { return "", errWinOnly }
func pcTopologyX(m string) error                                     { return errWinOnly }
func pcScreenSaverX(min int) (int, error)                            { return 0, errWinOnly }
func regDwordX(p, n string) (uint32, bool)                           { return 0, false }
func regSetDwordX(p, n string, v uint32) error                       { return errWinOnly }
func broadcastSettingX(a string)                                     {}
func shellRefreshX()                                                 {}
func taskbarAutohideX(set int) bool                                  { return false }
func desktopIconsX(set int) (bool, error)                            { return false, errWinOnly }
func mouseSpeedX(set int) (int, error)                               { return 0, errWinOnly }
func mouseSwapX(set int) bool                                        { return false }
func keyboardRepeatX(s, d int) (int, int, error)                     { return 0, 0, errWinOnly }
func highContrastX(set int) (bool, error)                            { return false, errWinOnly }
func emptyRecycleX() error                                           { return errWinOnly }
func startVisibleX(name string, args ...string) error                { return errWinOnly }
func wifiConnectX(profile string) (string, error)                    { return "", errWinOnly }
func runElevatedX(ps1 string, timeout time.Duration) error           { return errWinOnly }
func recycleInfo() (int64, int64)                                    { return 0, 0 }
func disks() []map[string]any                                        { return nil }

func oemText(b []byte) string { return string(b) }
