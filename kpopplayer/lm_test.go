package main

import "testing"

func TestTags(t *testing.T) {
	for _, p := range []string{"/tmp/mus/01 봄날.mp3", "/tmp/mus/아이유 - 좋은 날.mp3", "/tmp/mus/song.m4a", "/tmp/mus/sub/track.flac", "/tmp/mus/sub/op.opus", "/tmp/mus/sub/raw.wav", "/tmp/mus/old.wma"} {
		tg := readAudioTags(p)
		b, mime := readCoverArt(p)
		t.Logf("%s → %+v art=%d %s", p, tg, len(b), mime)
	}
}
