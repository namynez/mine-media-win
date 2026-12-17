//go:build windows

package main

// 블루투스(BLE) GATT 서버: 폰 앱(Mine 리모컨)이 블루투스로 찾아 붙음 (Windows 설정에서 짝 맺기 필요 없음)

import (
	"fmt"
	"runtime"
	"time"

	"tinygo.org/x/bluetooth"
)

var btTX, btRX, btInfoC bluetooth.Characteristic

func btPlatformStart(m *btMux) {
	go func() {
		runtime.LockOSThread() // WinRT 초기화한 스레드를 계속 살려 둠
		wait := 30 * time.Second
		for {
			err := btServe(m)
			if err == nil {
				btSetStatus("on", "")
				btWatchClients(m)
				select {} // 계속 광고
			}
			btSetStatus("off", err.Error())
			logf("블루투스: 시작 못 함: %v (%s 뒤 다시)", err, wait)
			time.Sleep(wait)
			if wait < time.Minute {
				wait *= 2
			}
		}
	}()
}

func btServe(m *btMux) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%v", e)
		}
	}()
	a := bluetooth.DefaultAdapter
	a.Enable() // 이미 초기화돼 있으면 오류지만 상관없음
	m.send = func(p []byte) error { _, err := btTX.Write(p); return err }
	return a.AddService(&bluetooth.Service{
		UUID: btUUID(btSvcUUID),
		Characteristics: []bluetooth.CharacteristicConfig{
			{Handle: &btRX, UUID: btUUID(btRxUUID), Flags: bluetooth.CharacteristicWritePermission | bluetooth.CharacteristicWriteWithoutResponsePermission,
				WriteEvent: func(_ bluetooth.Connection, _ int, v []byte) { m.onPacket(v) }},
			{Handle: &btTX, UUID: btUUID(btTxUUID), Flags: bluetooth.CharacteristicNotifyPermission},
			{Handle: &btInfoC, UUID: btUUID(btInfoUUID), Value: btInfoJSON(), Flags: bluetooth.CharacteristicReadPermission},
		},
	})
}

func btUUID(s string) bluetooth.UUID {
	u, err := bluetooth.ParseUUID(s)
	if err != nil {
		panic(err)
	}
	return u
}

// 폰이 붙어 있는 동안에는 광고를 멈춤 (다른 기기가 찾지 못하게, 쓸데없이 알리지 않게). 폰이 떠나면 다시 광고.
// 광고를 멈추면 연결까지 끊기는 블루투스 장치가 있으면, 그 뒤로는 멈추지 않음.
func btWatchClients(m *btMux) {
	go func() {
		defer func() {
			if e := recover(); e != nil {
				logf("블루투스: 연결 확인 오류 %v", e)
			}
		}()
		a := bluetooth.DefaultAdapter
		advOn, noStop := true, false
		var since, stoppedAt time.Time
		for {
			time.Sleep(2 * time.Second)
			n := btTX.Subscribers()
			switch {
			case n > 0 && advOn && !noStop:
				if since.IsZero() {
					since = time.Now()
				}
				if time.Since(since) > 4*time.Second { // 연결이 자리 잡은 뒤
					if err := a.SetAdvertising(false); err == nil {
						advOn, stoppedAt = false, time.Now()
						btSetStatus("on", "")
						btSetConnected(true)
						logf("블루투스: 폰 연결됨 → 광고 멈춤")
					}
				}
			case n == 0:
				since = time.Time{}
				if !advOn {
					if time.Since(stoppedAt) < 10*time.Second {
						noStop = true // 광고를 멈추자 바로 끊김: 이 PC에서는 멈추지 않음
						logf("블루투스: 광고를 멈추면 연결이 끊겨서, 연결 중에도 광고를 계속함")
					}
					if err := a.SetAdvertising(true); err == nil {
						advOn = true
						logf("블루투스: 폰 연결 끊김 → 다시 광고")
					}
				}
				m.dropPhone()
				btSetConnected(false)
			case n > 0:
				btSetConnected(true)
			}
		}
	}()
}
