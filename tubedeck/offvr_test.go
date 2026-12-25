package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 시험용 fMP4(TD_VR_TEST_DIR 의 v.mp4·a.mp4)가 있을 때만: sidx → 바이트 범위 HLS
func TestMP4IndexPlaylist(t *testing.T) {
	dir := os.Getenv("TD_VR_TEST_DIR")
	if dir == "" {
		t.Skip("TD_VR_TEST_DIR 없음")
	}
	for _, name := range []string{"v.mp4", "a.mp4"} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		initLen, segs, err := mp4Index(f)
		f.Close()
		if err != nil {
			t.Fatal(name, err)
		}
		var sum float64
		for _, s := range segs {
			sum += s.dur
		}
		pl := byteRangePlaylist(name, initLen, segs)
		os.WriteFile(filepath.Join(dir, strings.TrimSuffix(name, ".mp4")+".m3u8"), []byte(pl), 0644)
		t.Logf("%s: init %d, 조각 %d, 길이 %.2f초", name, initLen, len(segs), sum)
		if initLen <= 0 || len(segs) == 0 || sum < 11 || sum > 13 {
			t.Fatalf("%s: 이상한 결과", name)
		}
	}
}

func TestPickVRFormats(t *testing.T) {
	info := &ytInfo{Formats: []ytFormat{
		{FormatID: "137", URL: "u", Ext: "mp4", VCodec: "avc1.640028", ACodec: "none", Height: 1080, Width: 1920, Filesize: 9},
		{FormatID: "136", URL: "u", Ext: "mp4", VCodec: "avc1.4d401f", ACodec: "none", Height: 720, Width: 1280, Filesize: 9},
		{FormatID: "247", URL: "u", Ext: "webm", VCodec: "vp9", ACodec: "none", Height: 720, Width: 1280, Filesize: 9},
		{FormatID: "140", URL: "u", Ext: "mp4", VCodec: "none", ACodec: "mp4a.40.2", ABR: 128, Filesize: 9},
		{FormatID: "139", URL: "u", Ext: "mp4", VCodec: "none", ACodec: "mp4a.40.5", ABR: 48, Filesize: 9},
	}}
	v, a := pickVRFormats(info, 720)
	if v == nil || v.FormatID != "136" || a == nil || a.FormatID != "140" {
		t.Fatalf("고른 것: %+v %+v", v, a)
	}
	v, _ = pickVRFormats(info, 360) // 360 이하가 없으면 가장 낮은 것
	if v.FormatID != "136" {
		t.Fatalf("360: %s", v.FormatID)
	}
}
