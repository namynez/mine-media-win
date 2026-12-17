package main

// PC(Windows) 전체 볼륨 — 폰 리모컨의 볼륨 막대가 실제 스피커 볼륨을 바꾸도록 (Core Audio, IAudioEndpointVolume)

import (
	"errors"
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

type comGUID struct {
	D1     uint32
	D2, D3 uint16
	D4     [8]byte
}

var (
	clsidMMDeviceEnumerator = comGUID{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = comGUID{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioEndpointVolume = comGUID{0x5CDF2C82, 0x841E, 0x4546, [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}

	svOle32          = syscall.NewLazyDLL("ole32.dll")
	svCoInit         = svOle32.NewProc("CoInitializeEx")
	svCoUninit       = svOle32.NewProc("CoUninitialize")
	svCoCreateInstnc = svOle32.NewProc("CoCreateInstance")
)

func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	o := *(**struct{ vtbl *[32]uintptr })(unsafe.Pointer(&obj)) // obj는 COM 객체 주소: 첫 칸이 함수 표
	fn := o.vtbl[idx]
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// 기본 출력 장치의 볼륨 조절기를 열어 fn 실행
func withEndpointVolume(fn func(ev uintptr) error) error {
	done := make(chan error, 1)
	go func() {
		// 이 작업만 쓰는 스레드 (풀지 않고 끝내면 스레드도 함께 정리됨 → 다른 곳의 COM 설정과 섞이지 않음)
		runtime.LockOSThread()
		if hr, _, _ := svCoInit.Call(0, 0); hr == 0 || hr == 1 { // COINIT_MULTITHREADED: S_OK / S_FALSE
			defer svCoUninit.Call()
		}
		var en uintptr
		if hr, _, _ := svCoCreateInstnc.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, 0x17, uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&en))); hr != 0 || en == 0 {
			done <- errors.New("소리 장치를 열지 못했어요")
			return
		}
		defer comCall(en, 2)
		var dev uintptr
		if hr := comCall(en, 4, 0, 0, uintptr(unsafe.Pointer(&dev))); hr != 0 || dev == 0 { // GetDefaultAudioEndpoint(eRender, eConsole)
			done <- errors.New("스피커(출력 장치)가 없어요")
			return
		}
		defer comCall(dev, 2)
		var ev uintptr
		if hr := comCall(dev, 3, uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)), 0x17, 0, uintptr(unsafe.Pointer(&ev))); hr != 0 || ev == 0 { // Activate
			done <- errors.New("볼륨 조절기를 열지 못했어요")
			return
		}
		defer comCall(ev, 2)
		done <- fn(ev)
	}()
	return <-done
}

func sysVolumeGet() (float64, bool, error) {
	var lv float32
	var mute int32
	err := withEndpointVolume(func(ev uintptr) error {
		if hr := comCall(ev, 9, uintptr(unsafe.Pointer(&lv))); hr != 0 { // GetMasterVolumeLevelScalar
			return errors.New("볼륨을 읽지 못했어요")
		}
		comCall(ev, 15, uintptr(unsafe.Pointer(&mute))) // GetMute
		return nil
	})
	return float64(lv), mute != 0, err
}

func sysVolumeSet(v float64) error {
	v = math.Max(0, math.Min(1, v))
	return withEndpointVolume(func(ev uintptr) error {
		if hr := comCall(ev, 7, uintptr(math.Float32bits(float32(v))), 0); hr != 0 { // SetMasterVolumeLevelScalar
			return errors.New("볼륨을 바꾸지 못했어요")
		}
		if v > 0 {
			comCall(ev, 14, 0, 0) // 소리를 키우면 음소거도 풂
		}
		return nil
	})
}

func sysMuteSet(m bool) error {
	b := uintptr(0)
	if m {
		b = 1
	}
	return withEndpointVolume(func(ev uintptr) error {
		if hr := comCall(ev, 14, b, 0); hr != 0 { // SetMute
			return errors.New("음소거를 바꾸지 못했어요")
		}
		return nil
	})
}
