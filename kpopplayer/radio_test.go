package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestRewritePlaylist(t *testing.T) {
	base, _ := url.Parse("https://cdn.example.kbs.co.kr/live/ch/playlist.m3u8?token=abc")
	in := "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXTINF:10,\nseg_1.aac?x=1\n#EXT-X-STREAM-INF:BANDWIDTH=1\nhttps://other.host.com/a/chunklist.m3u8\n"
	out := string(rewritePlaylist([]byte(in), base))
	for _, want := range []string{
		`URI="/radio/f?u=` + url.QueryEscape("https://cdn.example.kbs.co.kr/live/ch/key.bin") + `"`,
		"/radio/f?u=" + url.QueryEscape("https://cdn.example.kbs.co.kr/live/ch/seg_1.aac?x=1"),
		"/radio/f?u=" + url.QueryEscape("https://other.host.com/a/chunklist.m3u8"),
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if !radioHostOK("other.host.com") || radioHostOK("evil.com") || !radioHostOK("x.imbc.com") {
		t.Fatal("host check")
	}
}
