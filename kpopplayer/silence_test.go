package main

import (
	"os"
	"testing"
)

// SILENCE_TEST=파일 일 때만 (ffmpeg 필요)
func TestSongGaps(t *testing.T) {
	f := os.Getenv("SILENCE_TEST")
	if f == "" {
		t.Skip()
	}
	db, err := levelsDB("ffmpeg", f)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("길이 %.1f초, 곳 %v", float64(len(db))*0.1, findSongGaps(db, 0.1))
}
