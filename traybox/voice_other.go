//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func guiVoiceHotkey() {}
func guiVoiceUpdate() {}
func guiActUpdate()   {}

func micListen(stop <-chan struct{}, lv func(float64)) ([]byte, error) {
	return nil, errors.New("마이크는 Windows 에서만")
}

func shellOpen(target string) error { return errors.New("Windows 에서만") }

func listStartApps() []startApp { return nil }

func playWav(path string) {}

func sendKeys(spec string) error { return errors.New("Windows 에서만") }
func typeText(s string) error    { return errors.New("Windows 에서만") }
func hideCmd(c *exec.Cmd)        {}
func openEditorWindow(u string)  { logf("편집 창: %s", u) }
func voiceEditNames()            { voiceCmdsInit(); openEditorWindow(voiceEditURL()) }

func micStream(stop <-chan struct{}, chunk func([]byte)) error { <-stop; return nil }
func wakeBeep()                                                {}

func micOtherUser() string                { return "" }
func secretSave(b []byte) ([]byte, error) { return append([]byte("T:"), b...), nil } // 시험용
func secretLoad(b []byte) ([]byte, error) { return b[2:], nil }
