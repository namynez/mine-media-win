//go:build !windows

package main

import "sync"

// 시험용: Windows가 아니면 메모리 안에서만 흉내
var fakeVol = struct {
	sync.Mutex
	v float64
	m bool
}{v: 0.5}

func sysVolumeGet() (float64, bool, error) {
	fakeVol.Lock()
	defer fakeVol.Unlock()
	return fakeVol.v, fakeVol.m, nil
}

func sysVolumeSet(v float64) error {
	fakeVol.Lock()
	fakeVol.v = v
	if v > 0 {
		fakeVol.m = false
	}
	fakeVol.Unlock()
	return nil
}

func sysMuteSet(m bool) error {
	fakeVol.Lock()
	fakeVol.m = m
	fakeVol.Unlock()
	return nil
}
