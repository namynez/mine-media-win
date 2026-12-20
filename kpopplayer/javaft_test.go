package main

import (
	"os"
	"testing"
)

// LV=x.lv JFT=java.ft AUDIO1=x.webm: 폰(자바)이 잰 특징 vs PC(Go) 특징 → 곡 사이 결과 비교
func TestJavaFeat(t *testing.T) {
	lv, jf, au := os.Getenv("LV"), os.Getenv("JFT"), os.Getenv("AUDIO1")
	if lv == "" || jf == "" || au == "" {
		t.Skip()
	}
	b, _ := os.ReadFile(lv)
	db := make([]float64, len(b))
	for i, v := range b {
		db[i] = float64(int8(v))
	}
	jft := loadFeatPath(jf)
	_, gft, err := analyzeAudio("ffmpeg", au)
	if err != nil {
		t.Fatal(err)
	}
	pj := findSongGapsM(db, 0.1, musicNovOf(jft, db, 0.1))
	pg := findSongGapsM(db, 0.1, musicNovOf(gft, db, 0.1))
	same := 0
	for _, x := range pj {
		for _, y := range pg {
			if x-y < 3 && y-x < 3 {
				same++
				break
			}
		}
	}
	t.Logf("특징 칸: 자바 %d · Go %d / 곡: 자바 %d · Go %d · 같은 경계 %d", len(jft.chroma), len(gft.chroma), len(pj)+1, len(pg)+1, same)
	var dc, dm float64
	n := min(len(jft.chroma), len(gft.chroma))
	for i := 0; i < n; i++ {
		for j := 0; j < 12; j++ {
			d := jft.chroma[i][j] - gft.chroma[i][j]
			dc += d * d
		}
		for j := 0; j < 24; j++ {
			d := jft.mel[i][j] - gft.mel[i][j]
			dm += d * d
		}
	}
	t.Logf("칸마다 차이(제곱 평균): 조성 %.5f · 음색 %.4f", dc/float64(n*12), dm/float64(n*24))
}
