//go:build ios

package main

// MineMusic for iOS: 엔진을 라이브러리(c-archive)로 앱에 넣고, 앱(Swift)이 MineMusicStart 를 불러 main 을 그대로 돌림.
// 화면은 앱의 WKWebView 가 127.0.0.1 로 엶.

import "C"

import (
	"os"
	"sync"
)

var iosStart sync.Once

// dataDir: 목록·설정 등 앱 데이터, storageDir: '내 음악' 폴더 (파일 앱에 보이는 앱의 문서 폴더)
//
//export MineMusicStart
func MineMusicStart(dataDir, storageDir *C.char) {
	iosStart.Do(func() {
		os.Setenv("MM_ANDROID", "1")
		os.Setenv("MM_DATA", C.GoString(dataDir))
		os.Setenv("MM_STORAGE", C.GoString(storageDir))
		go main()
	})
}

//export MineMusicPort
func MineMusicPort() C.int { return C.int(appPort) }

//export MineMusicRelisten
func MineMusicRelisten() { relistenNow() }
