package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// HLST=/tmp/hlst go test -run TestSegFetchM4A  (ffmpeg 로 만든 ts/ · fm/ HLS 소리 조각)
func TestSegFetchM4A(t *testing.T) {
	root := os.Getenv("HLST")
	if root == "" {
		t.Skip("HLST not set")
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(root)))
	defer srv.Close()
	os.Setenv("NO_PROXY", "127.0.0.1")
	for _, d := range []string{"ts", "fm"} {
		segs, _, err := offHlsMedia(context.Background(), srv.URL+"/"+d+"/a.m3u8", "a")
		if err != nil {
			t.Fatal(d, err)
		}
		dst := filepath.Join(t.TempDir(), d+".m4a")
		j := &segJob{}
		if err := segFetchM4A(context.Background(), segs, dst, j); err != nil {
			t.Fatal(d, err)
		}
		out := filepath.Join(root, d+".m4a")
		b, _ := os.ReadFile(dst)
		os.WriteFile(out, b, 0644)
		t.Logf("%s: %d조각 → %d바이트 (받음 %d)", d, len(segs), len(b), j.bytes)
	}
}
