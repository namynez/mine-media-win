package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 내보내기: 다시 압축 없이 옮겨 담은 파일의 태그·그림을 우리 태그 읽기로 확인 (EXPORT_TEST_DIR 에 시험 파일이 있을 때만)
func TestExportFiles(t *testing.T) {
	d := os.Getenv("EXPORT_TEST_DIR")
	if d == "" {
		t.Skip("EXPORT_TEST_DIR 없음")
	}
	cover, _ := os.ReadFile(filepath.Join(d, "cover.jpg"))
	tg := expTags{Title: "제목 테스트", Artist: "가수", Album: "앨범", Lyrics: "[00:01.00]첫 줄\n[00:03.50]둘째 줄", Cover: cover, CoverMime: imgMime(cover)}
	w, _ := os.ReadFile(filepath.Join(d, "src.webm"))
	pk, ch, pre, err := webmOpusPackets(w)
	if err != nil {
		t.Fatal(err)
	}
	ogg := filepath.Join(d, "out.opus")
	os.WriteFile(ogg, writeOggOpus(pk, ch, pre, tg), 0644)
	caf, _ := writeOpusCAF(pk, ch)
	pk2, ch2, ok := readOpusCAF(caf)
	if !ok || len(pk2) != len(pk) || ch2 != ch {
		t.Fatalf("CAF 다시 읽기 실패 %v %d/%d", ok, len(pk2), len(pk))
	}
	os.WriteFile(filepath.Join(d, "out_caf.opus"), writeOggOpus(pk2, ch2, 312, tg), 0644)
	for _, n := range []string{"src_faststart", "src_frag", "src_moovend"} {
		b, _ := os.ReadFile(filepath.Join(d, n+".m4a"))
		o, err := m4aSetTags(b, tg)
		if err != nil {
			t.Fatal(n, err)
		}
		os.WriteFile(filepath.Join(d, "out_"+n+".m4a"), o, 0644)
	}
	for _, f := range []string{"out.opus", "out_caf.opus", "out_src_faststart.m4a", "out_src_frag.m4a", "out_src_moovend.m4a"} {
		p := filepath.Join(d, f)
		a := readAudioTags(p)
		img, mime := readCoverArt(p)
		t.Logf("%s: %q / %q / %q dur=%.2f art=%v cover=%d %s", f, a.Title, a.Artist, a.Album, a.Dur, a.Art, len(img), mime)
		if a.Title != tg.Title || a.Artist != tg.Artist || len(img) != len(cover) {
			t.Errorf("%s 태그가 다름", f)
		}
	}
}
