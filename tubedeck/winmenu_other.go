//go:build !windows

package main

var fakeClassic = true

func winMenuSupported() bool          { return true } // 시험용
func winMenuClassic() bool            { return fakeClassic }
func winMenuSetClassic(on bool) error { fakeClassic = on; return nil }
func winMenuRestartExplorer()         {}
