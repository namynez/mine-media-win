//go:build !windows

package main

// PC 창(WebView2)은 윈도우에서만
func wvAvailable() bool { return false }
