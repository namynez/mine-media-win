package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func lyItem(no, title, artist string) string {
	return `<li><dl class="cntt_lyric"><dt><a href="javascript:;" class="btn btn_icon_detail" data-song-no="` + no + `"><span class="odd_span">` + title + `</span></a></dt>
	<dd class="lyric"><a>...</a></dd><dd class="info"><span class="atist">
	<a href="javascript:melon.link.goArtistDetail('1');" class="fc_mgray">` + artist + `</a></span></dd></dl></li>`
}

func TestIdentifySong(t *testing.T) {
	dir := t.TempDir()
	page := `<div class="list_lyric"><ul>` + lyItem("1001", "밤편지", "아이유") + lyItem("1002", "밤편지", "커버가수") + lyItem("1003", "다른 노래", "누군가") + `</ul></div>`
	os.WriteFile(filepath.Join(dir, "lyric_search.html"), []byte(page), 0644)
	os.Setenv("KCP_TEST_MELON_DIR", dir)
	defer os.Unsetenv("KCP_TEST_MELON_DIR")
	ly := "이 밤 그날의 반딧불을 당신의 창 가까이 보낼게요 음 사랑한다는 말이에요 나 우리의 첫 입맞춤을 떠올려 그럼 언제든 눈을 감고 음 가장 먼 곳으로 가요"
	put := func(artist, title, text string) {
		lyricsMu.Lock()
		lyricsCache[artist+" - "+title+"|0"] = lyricsEntry{l: &Lyrics{Plain: text, Source: "TEST"}, at: time.Now()}
		lyricsMu.Unlock()
	}
	put("아이유", "밤편지", ly)
	put("커버가수", "밤편지", ly)
	put("누군가", "다른 노래", "전혀 상관없는 가사 줄이 여기에 있어요 오늘도 비가 내리네")
	heard := [][]string{{"이 밤 그날의 반딧불을 당신의 창 가까이 보낼게요"}, {"음 사랑한다는 말이에요 나 우리의 첫 입맞춤을 떠올려"}}

	// 제목만 (가수가 여럿이어도 같은 제목이면 한 곡)
	if n, _ := identifySong(heard, ytInfo{}); n != "밤편지" {
		t.Fatalf("제목만: %q", n)
	}
	if n, _ := identifySong([][]string{{"랄라라 우우우 예예 오늘 밤 춤을 춰요 모두 같이"}}, ytInfo{}); n != "" {
		t.Fatalf("안 맞으면 빈칸: %q", n)
	}
	if n, _ := identifySong([][]string{{"음악"}}, ytInfo{}); n != "" {
		t.Fatalf("너무 짧으면 빈칸: %q", n)
	}
	// 두 군데 중 한 군데가 전혀 안 맞으면 인정 안 함
	if n, _ := identifySong([][]string{{"이 밤 그날의 반딧불을 당신의 창 가까이 보낼게요"}, {"전혀 다른 노래 가사가 여기서 길게 나와요 오늘도 달린다"}}, ytInfo{}); n != "" {
		t.Fatalf("한 군데만 맞음: %q", n)
	}
	for in, want := range map[string]string{
		"Decision (Album Version (Explicit)) (Feat. Jamie Foxx, Mary J. Blige)": "Decision",
		"Frosty The Snowman (Feat. Alessia Cara)":                                "Frosty The Snowman",
		"O Christmas Tree (Glee Cast Ver.)":                                      "O Christmas Tree (Glee Cast Ver.)",
		"Little Drummer Boy [From \"Frozen\"]":                                   "Little Drummer Boy",
	} {
		if got := cleanTitle(in); got != want {
			t.Fatalf("cleanTitle(%q) = %q", in, got)
		}
	}
}
