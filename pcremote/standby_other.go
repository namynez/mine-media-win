//go:build !windows

package main

func localTrayShow(tip string)           {}
func localTrayHide()                     {}
func setAutoStart(on bool)               {}
func localTrayNotify(title, text string) {}
