//go:build ios

package main

// TubeDeck for iOS: 아이폰은 앱 안에서 다른 프로그램을 띄울 수 없어서, 엔진을 라이브러리(c-archive)로 넣고
// 앱(Swift)이 TubeDeckStart 를 불러 이 프로그램의 main 을 그대로 돌림. 화면은 앱의 WKWebView 가 127.0.0.1 로 엶.

import "C"

import (
	"os"
	"sync"
)

var iosStart sync.Once

//export TubeDeckStart
func TubeDeckStart(dataDir *C.char) {
	iosStart.Do(func() {
		os.Setenv("TD_ANDROID", "1")
		os.Setenv("TD_DATA", C.GoString(dataDir))
		go main()
	})
}

//export TubeDeckPort
func TubeDeckPort() C.int { return C.int(appPort) }

//export TubeDeckRelisten
func TubeDeckRelisten() { relistenNow() }
