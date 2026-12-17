package main

import "testing"

func TestRankChanges(t *testing.T) {
	cases := map[string]string{
		`<span title="3단계 상승" class="rank_wrap"> <span class="bullet_icons rank_up"><span class="none">단계 상승</span></span> <span class="up">3</span> </span>`:      "up:3",
		`<span title="2단계 하락" class="rank_wrap"> <span class="bullet_icons rank_down"><span class="none">단계 하락</span></span> <span class="down">2</span> </span>`:  "down:2",
		`<span title="순위 동일" class="rank_wrap"> <span class="bullet_icons rank_static"><span class="none">순위 동일</span></span> <span class="none">0</span> </span>`: "same",
		`<span title="순위 진입" class="rank_wrap"> <span class="bullet_icons rank_new"><span class="none">순위 진입</span></span> </span>`:                                "new",
	}
	for in, want := range cases {
		if got := melonChange(in); got != want {
			t.Errorf("melon %q → %q", want, got)
		}
	}
	bugs := map[string]string{
		`<div class="ranking"> <strong>5</strong> <p class="change up"><span class="arrow"></span> <em>5</em> <span>계단 상승</span></p> </div>`:   "up:5",
		`<div class="ranking"> <strong>6</strong> <p class="change down"><span class="arrow"></span> <em>1</em> <span>계단 하락</span></p> </div>`: "down:1",
		`<div class="ranking"> <strong>1</strong> <p class="change none"><em>0</em><span>변동없음</span></p> </div>`:                               "same",
		`<div class="ranking"> <strong>13</strong> <p class="change renew"><em>재진입</em></p> </div>`:                                            "new",
	}
	for in, want := range bugs {
		if got := bugsChange(in); got != want {
			t.Errorf("bugs %q → %q", want, got)
		}
	}
}

func TestParseGenie(t *testing.T) {
	page := `<tr class="list" songid="115591939"> <td class="number">1 <span class="rank"> <span class="rank"><span class="rank-up">2<span class="hide">상승</span></span></span> </span> </td> <td><a href="#" class="cover"><img src="//image.genie.co.kr/Y/IMAGE/IMG_ALBUM/087/778/042/87778042_1781747528347_1_140x140.JPG/dims/resize/Q_80,0" alt="x"></a></td> <td class="info"> <a href="#" class="title ellipsis" title="재생" onclick="x"> 꿈꾸던 어른이 되었나요?</a> <a href="#" class="artist ellipsis" onclick="y">머무르</a> <i class="bar">|</i> <a href="#" class="albumtitle ellipsis" onclick="z">앨범 &amp; 이름</a> </td></tr>
<tr class="list" songid="2"> <td class="number">2 <span class="rank"><span class="rank"><span class="rank-new"><span class="hide">신규</span></span></span></span></td><td class="info"><a class="title ellipsis"><span class="icon icon-19">19<span class="hide">금</span></span> 노래</a><a class="artist ellipsis">가수</a></td></tr>`
	s := parseGenie(page, 0)
	if len(s) != 2 || s[0].Title != "꿈꾸던 어른이 되었나요?" || s[0].Artist != "머무르" || s[0].Album != "앨범 & 이름" || s[0].Change != "up:2" || s[1].Change != "new" || s[1].Rank != 2 {
		t.Fatalf("%+v", s)
	}
	if s[0].Image != "https://image.genie.co.kr/Y/IMAGE/IMG_ALBUM/087/778/042/87778042_1781747528347_1_600x600.JPG" {
		t.Fatal(s[0].Image)
	}
	t.Logf("%q", s[1].Title)
}

func TestGenreCode(t *testing.T) {
	for in, want := range map[string]string{"발라드": "GN0100", "록/메탈": "GN0600", "POP": "GN0900", "발라드, 국내드라마": "GN0100", "국내드라마": "GN1500", "": "DM0000", "R&amp;B/Soul": "GN0400"} {
		if got := genreCodeFor(in); got != want {
			t.Errorf("%q → %s want %s", in, got, want)
		}
	}
}
