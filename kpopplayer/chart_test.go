package main

import (
	"os"
	"testing"
)

const melonSample = `
<div class="calendar_prid"><span class="year">2026.12.05</span><span class="hour">15:00</span></div>
<tbody>
<tr class="lst50" data-song-no="111">
  <td><div class="wrap t_center"><span class="rank ">1</span></div></td>
  <td><div class="wrap"><a href="javascript:melon.link.goAlbumDetail('1');" title="앨범" class="image_typeAll">
    <img onerror="WEBPOCIMG.defaultAlbumImg(this);" width="60" height="60" src="https://cdnimg.melon.co.kr/cm2/album/images/111/11/123/11111123_20261101_org.jpg/melon/resize/120/quality/80/optimize" alt="앨범 - 페이지 이동"/></a></div></td>
  <td><div class="wrap"><div class="wrap_song_info">
    <div class="ellipsis rank01"><span>
      <a href="javascript:melon.play.playSong('1',1);" title="Drowning 재생">Drowning</a>
    </span></div><br>
    <div class="ellipsis rank02">
      <a href="javascript:melon.link.goArtistDetail('1');" title="WOODZ - 페이지 이동">WOODZ</a><span class="checkEllipsis" style="display:none"><a href="#">WOODZ</a></span>
    </div>
  </div></div></td>
  <td><div class="wrap"><div class="wrap_song_info"><div class="ellipsis rank03"><a href="#" title="앨범">OO-LI</a></div></div></div></td>
</tr>
<tr class="lst50" data-song-no="222">
  <td><img width="60" height="60" src="https://cdnimg.melon.co.kr/x.jpg/melon/resize/120/quality/80/optimize"/></td>
  <div class="ellipsis rank01"><span><a href="#">APT. &amp; More</a></span></div>
  <div class="ellipsis rank02"><a href="#">ROSÉ</a>, <a href="#">Bruno Mars</a><span class="checkEllipsis" style="display:none">x</span></div>
</tr>
</tbody>`

func TestMelon(t *testing.T) {
	songs, basis := parseMelon(melonSample)
	if len(songs) != 2 {
		t.Fatalf("got %d songs: %+v", len(songs), songs)
	}
	if songs[0].Title != "Drowning" || songs[0].Artist != "WOODZ" || songs[0].Rank != 1 {
		t.Fatalf("bad song0 %+v", songs[0])
	}
	if songs[1].Title != "APT. & More" || songs[1].Artist != "ROSÉ, Bruno Mars" {
		t.Fatalf("bad song1 %+v", songs[1])
	}
	if songs[0].Album != "OO-LI" || songs[0].Thumb == "" {
		t.Fatalf("album/thumb %+v", songs[0])
	}
	if songs[0].SongID != "111" || songs[1].SongID != "222" {
		t.Fatalf("songId %+v", songs)
	}
	if basis != "2026.12.05 15:00" {
		t.Fatalf("basis %q", basis)
	}
	if songs[0].Image == "" || !contains(songs[0].Image, "/resize/500/") {
		t.Fatalf("image %q", songs[0].Image)
	}
	t.Logf("%+v", songs)
}

const bugsSample = `
<tr rowType="track" musicId="1">
 <td><a class="thumbnail"><img src="https://image.bugsm.co.kr/album/images/50/123/12345.jpg?version=1" alt=""/></a></td>
 <th scope="row"><p class="title" title="Golden"><a href="#" title="Golden">Golden</a></p>
 <p class="artist"><a href="#" title="HUNTR/X">HUNTR/X</a></p></th>
</tr>
<tr rowType="track" musicId="2">
 <th><p class="title" title="x"><span class="badge">[19금]</span> <a href="#">어떤 곡</a></p>
 <p class="artist"><a href="#">가수</a></p></th>
</tr>`

func TestBugs(t *testing.T) {
	songs := parseBugs(bugsSample)
	if len(songs) != 2 || songs[0].Title != "Golden" || songs[0].Artist != "HUNTR/X" || songs[1].Title != "어떤 곡" {
		t.Fatalf("bad %+v", songs)
	}
	if !contains(songs[0].Image, "/album/images/500/") {
		t.Fatalf("image %q", songs[0].Image)
	}
}

func TestScore(t *testing.T) {
	s := Song{Title: "Drowning", Artist: "WOODZ"}
	topic := scoreCandidate(2, "Drowning", "WOODZ - Topic", 210, s, 0)
	mv := scoreCandidate(0, "WOODZ(조승연) 'Drowning' MV", "WOODZ", 230, s, 0)
	live := scoreCandidate(0, "WOODZ - Drowning (Live) 직캠", "fan", 240, s, 0)
	hour := scoreCandidate(1, "Drowning 1시간 반복", "x", 3600, s, 0)
	if !(topic > mv && mv > live && mv > hour) {
		t.Fatalf("scores topic=%d mv=%d live=%d hour=%d", topic, mv, live, hour)
	}
}

func contains(a, b string) bool {
	return len(a) >= len(b) && (func() bool {
		for i := 0; i+len(b) <= len(a); i++ {
			if a[i:i+len(b)] == b {
				return true
			}
		}
		return false
	})()
}

func TestLRC(t *testing.T) {
	l := parseLRC("[00:12.50] 첫 줄\n[ar:x]\n[00:05.00][01:00.00] 후렴\n")
	if len(l) != 3 || l[0].T != 5 || l[0].Text != "후렴" || l[1].T != 12.5 || l[2].T != 60 {
		t.Fatalf("%+v", l)
	}
}

func TestScoreBroadcast(t *testing.T) {
	s := Song{Title: "체포하겠어", Artist: "아일릿(ILLIT)"}
	show := scoreCandidate(0, "체포하겠어 - 아일릿(ILLIT) [뮤직뱅크/Music Bank] | KBS 261204 방송", "KBS Kpop", 200, s, 0)
	mv := scoreCandidate(3, "ILLIT (아일릿) '체포하겠어' Official MV", "HYBE LABELS", 210, s, 0)
	s2 := Song{Title: "연애의 조건 (Love Options)", Artist: "베스티"}
	core := scoreCandidate(0, "BESTie (베스티) - Love Options (연애의 조건) | Show! MusicCore | MBC261128방송", "MBCkpop", 200, s2, 0)
	topic := scoreCandidate(4, "연애의 조건 (Love Options)", "BESTie - Topic", 194, s2, 0)
	if !(mv > show && topic > core) {
		t.Fatalf("show=%d mv=%d core=%d topic=%d", show, mv, core, topic)
	}
}

func TestScoreRefDur(t *testing.T) {
	s := Song{Title: "LOVE ATTACK", Artist: "RESCENE (리센느)"}
	mv := scoreCandidate(0, "RESCENE (리센느) 'LOVE ATTACK' Official MV", "RESCENE", 215, s, 181)
	lyr := scoreCandidate(2, "RESCENE (리센느) - LOVE ATTACK [가사/Lyrics]", "웅키", 182, s, 181)
	if lyr <= mv {
		t.Fatalf("lyr=%d mv=%d", lyr, mv)
	}
}

func TestMelonSearch(t *testing.T) {
	b, err := os.ReadFile("testdata/melon_search.html")
	if err != nil {
		t.Fatal(err)
	}
	s := parseMelonSearch(string(b))
	if len(s) != 2 {
		t.Fatalf("got %d: %+v", len(s), s)
	}
	if s[0].Title != "체포하겠어" || s[0].Artist != "아일릿(ILLIT)" || s[0].SongID != "603709840" || s[0].Album != "BREAK EVEN" {
		t.Fatalf("row0 %+v", s[0])
	}
	if s[1].Title != "Dear my crazy soulmate" || s[1].Artist != "아이유" || s[1].Album != "이 별로부터" || s[1].Rank != 2 {
		t.Fatalf("row1 %+v", s[1])
	}
}

func TestLyricLang(t *testing.T) {
	cases := []struct {
		in   string
		out  string
		keep bool
	}{
		{"너를 사랑해 I love you", "너를 사랑해 I love you", true},
		{"我爱你 永远", "", false},               // 중국어 줄 → 빼기
		{"君が好きだよ", "", false},               // 일본어 줄 → 빼기
		{"사랑(愛)이란 건 말야", "사랑이란 건 말야", true}, // 한자 몇 글자만 지움
		{"Oh yeah 1, 2, 3!", "Oh yeah 1, 2, 3!", true},
		{"Café de Paris", "Café de Paris", true},
		{"(눈물이 나) 涙が出る", "", false},
	}
	for _, c := range cases {
		got, ok := cleanLyricLine(c.in)
		if ok != c.keep || got != c.out {
			t.Errorf("%q → %q,%v (want %q,%v)", c.in, got, ok, c.out, c.keep)
		}
	}
	syn := filterSynced([]LyricLine{{0, "첫 줄"}, {1, "第一行"}, {2, ""}, {3, "둘째 줄"}, {4, "第二行"}})
	if len(syn) != 3 || syn[0].Text != "첫 줄" || syn[1].Text != "" || syn[2].Text != "둘째 줄" || syn[2].T != 3 {
		t.Errorf("synced %+v", syn)
	}
	if r := koEnRatio("君が好きだよ 사랑"); r > 0.5 {
		t.Errorf("ratio %v", r)
	}
	if p := filterPlain("가사 한 줄\n中文翻译\n\nEnglish line\n日本語"); p != "가사 한 줄\n\nEnglish line" {
		t.Errorf("plain %q", p)
	}
}

func readTD(t *testing.T, n string) string {
	b, err := os.ReadFile("testdata/" + n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMelonBrowse(t *testing.T) {
	ar := parseArtistList(readTD(t, "artist_search.html"))
	if len(ar) != 2 || ar[1].ID != "100203" || ar[1].Name != "Scorpions" || ar[1].Info != "독일/남성/그룹" || ar[1].Genres != "록/메탈, POP, 월드뮤직" || ar[1].TopSong != "Wind of Change" || ar[1].Image == "" {
		t.Fatalf("artists %+v", ar)
	}
	al := parseAlbumList(readTD(t, "artist_albums.html"))
	if len(al) != 2 || al[0].ID != "13003936" || al[0].Type != "OST" || al[0].Artist != "Various Artists" || al[0].Date != "2026.03.27" || al[0].Tracks != "9곡" ||
		al[1].Title != "Comeblack" || al[1].ArtistID != "100203" || al[1].Artist != "Scorpions" || al[1].Type != "정규" {
		t.Fatalf("albums %+v", al)
	}
	so := parseSongRows(readTD(t, "artist_songs.html"))
	if len(so) != 1 || so[0].Title != "Still Loving You" || so[0].Artist != "Scorpions" || so[0].ArtistID != "100203" || so[0].AlbumID != "2031350" || so[0].Album != "Comeblack" || so[0].SongID != "3602867" {
		t.Fatalf("songs %+v", so)
	}
	ad := parseAlbumDetail(readTD(t, "album_detail.html"), "2031350")
	if ad.Title != "Comeblack" || ad.Artist != "Scorpions" || ad.ArtistID != "100203" || ad.Date != "2011.11.08" || ad.Genre != "록/메탈" || ad.Image == "" || len(ad.Songs) != 2 ||
		ad.Songs[1].Title != "Still Loving You" || ad.Songs[1].Rank != 7 || ad.Songs[1].SongID != "3602867" || ad.Songs[0].AlbumID != "2031350" || ad.Songs[0].Image == "" {
		t.Fatalf("album %+v", ad)
	}
	at := parseArtistDetail(readTD(t, "artist_detail.html"), "100203")
	if at.Name != "Scorpions" || at.Image == "" || at.Info != "데뷔 1972.09.09 | I`m Going Mad · 결성일 1965 · 활동유형 그룹" {
		t.Fatalf("artist %+v", at)
	}
	s := parseSongRows(readTD(t, "melon_search.html"))
	if len(s) != 2 || s[0].Title != "체포하겠어" || s[0].ArtistID != "3743525" || s[0].AlbumID != "15081373" || s[1].Title != "Dear my crazy soulmate" {
		t.Fatalf("search %+v", s)
	}
}
