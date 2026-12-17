//go:build windows

package main

// 지금 재생 중 (Windows 미디어 세션: 볼륨 팝업에 뜨는 그 정보) — 폰의 미디어 탭에서 재생/멈춤 모양과 제목을 보여 주려고

import (
	"fmt"
	"runtime"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"github.com/saltosystems/winrt-go/windows/media/control"
)

type npReq struct{ out chan npInfo }

var npCh = make(chan npReq, 4)

func init() { go npWorker() }

// WinRT는 한 스레드(MTA)에서만 부름
func npWorker() {
	runtime.LockOSThread()
	ole.RoInitialize(1) // 이미 돼 있으면 오류를 돌려주지만 상관없음
	var mgr *control.GlobalSystemMediaTransportControlsSessionManager
	var failAt time.Time
	for r := range npCh {
		var info npInfo
		func() {
			defer func() {
				if e := recover(); e != nil {
					logf("미디어 세션: %v", e)
					mgr = nil
				}
			}()
			if mgr == nil && time.Since(failAt) > 30*time.Second {
				m, err := npManager()
				if err != nil {
					logf("미디어 세션: %v", err)
					failAt = time.Now()
				}
				mgr = m
			}
			if mgr != nil {
				info = npQuery(mgr)
			}
		}()
		r.out <- info
	}
}

func npAwait(op *foundation.IAsyncOperation, sig string) error {
	iid := winrt.ParameterizedInstanceGUID(foundation.GUIDAsyncOperationCompletedHandler, sig)
	done := make(chan foundation.AsyncStatus, 1)
	h := foundation.NewAsyncOperationCompletedHandler(ole.NewGUID(iid), func(_ *foundation.AsyncOperationCompletedHandler, _ *foundation.IAsyncOperation, st foundation.AsyncStatus) {
		done <- st
	})
	op.SetCompleted(h)
	select {
	case st := <-done:
		h.Release()
		if st != foundation.AsyncStatusCompleted {
			return fmt.Errorf("상태 %d", st)
		}
		return nil
	case <-time.After(2 * time.Second):
		return fmt.Errorf("시간 초과")
	}
}

func npManager() (*control.GlobalSystemMediaTransportControlsSessionManager, error) {
	op, err := control.GlobalSystemMediaTransportControlsSessionManagerRequestAsync()
	if err != nil {
		return nil, err
	}
	defer op.Release()
	if err := npAwait(op, control.SignatureGlobalSystemMediaTransportControlsSessionManager); err != nil {
		return nil, err
	}
	res, err := op.GetResults()
	if err != nil || res == nil {
		return nil, fmt.Errorf("관리자 없음 %v", err)
	}
	return (*control.GlobalSystemMediaTransportControlsSessionManager)(res), nil
}

func npQuery(mgr *control.GlobalSystemMediaTransportControlsSessionManager) npInfo {
	s, err := mgr.GetCurrentSession()
	if err != nil || s == nil {
		return npInfo{St: "none"}
	}
	defer s.Release()
	info := npInfo{St: "none"}
	if pi, err := s.GetPlaybackInfo(); err == nil && pi != nil {
		if st, err := pi.GetPlaybackStatus(); err == nil {
			switch st {
			case control.GlobalSystemMediaTransportControlsSessionPlaybackStatusPlaying:
				info.St = "playing"
			case control.GlobalSystemMediaTransportControlsSessionPlaybackStatusPaused, control.GlobalSystemMediaTransportControlsSessionPlaybackStatusStopped:
				info.St = "paused"
			}
		}
		pi.Release()
	}
	info.App, _ = s.GetSourceAppUserModelId()
	if op, err := s.TryGetMediaPropertiesAsync(); err == nil && op != nil {
		if npAwait(op, control.SignatureGlobalSystemMediaTransportControlsSessionMediaProperties) == nil {
			if res, err := op.GetResults(); err == nil && res != nil {
				mp := (*control.GlobalSystemMediaTransportControlsSessionMediaProperties)(res)
				info.Title, _ = mp.GetTitle()
				info.Artist, _ = mp.GetArtist()
				mp.Release()
			}
		}
		op.Release()
	}
	return info
}

func npSystem() npInfo {
	r := npReq{out: make(chan npInfo, 1)}
	select {
	case npCh <- r:
	default:
		return npInfo{}
	}
	select {
	case i := <-r.out:
		return i
	case <-time.After(3 * time.Second):
		return npInfo{}
	}
}
