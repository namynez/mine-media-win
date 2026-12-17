package main

import (
	"context"
	"net"
	"os"
	"runtime"
	"strings"
	"time"
	_ "time/tzdata" // 안드로이드: 한국 시간 등 시간대 정보를 프로그램 안에 넣어 둠
)

// 안드로이드 앱(TubeDeck for Android) 안에서 도는지: 앱이 이 프로그램을 띄우며 TD_ANDROID=1 을 줌
// 아이폰·아이패드(TubeDeck for iOS)도 폰 앱과 같은 길(yt-dlp 등 PC 도구 없이)로 동작
var onAndroid = runtime.GOOS == "android" || runtime.GOOS == "ios" || os.Getenv("TD_ANDROID") == "1"

func init() {
	if !onAndroid || runtime.GOOS == "ios" { // 에뮬레이터용(x86_64)은 리눅스용으로 빌드해서 GOOS가 linux. iOS는 시스템 DNS를 그대로 씀
		return
	}
	// 안드로이드에는 /etc/resolv.conf 가 없어 Go 기본 이름 풀이가 실패함 → 앱이 알려 준 DNS(없으면 공용 DNS)로
	var servers []string
	for _, s := range strings.Split(os.Getenv("TD_DNS"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			if !strings.Contains(s, ":") || strings.Count(s, ":") > 1 && !strings.HasPrefix(s, "[") {
				s = net.JoinHostPort(strings.Trim(s, "[]"), "53")
			}
			servers = append(servers, s)
		}
	}
	servers = append(servers, "8.8.8.8:53", "1.1.1.1:53")
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			var last error
			for _, s := range servers {
				c, err := d.DialContext(ctx, network, s)
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		},
	}
}
