package main

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------- 멜론: 통합 검색 · 아티스트 · 앨범 ----------------

type Artist struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image,omitempty"`
	Info    string `json:"info,omitempty"`    // 국적/활동유형, 데뷔 등
	Genres  string `json:"genres,omitempty"`  // 록/메탈, POP …
	TopSong string `json:"topSong,omitempty"` // 대표곡
}

type Album struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type,omitempty"` // 정규, 싱글, OST …
	Artist   string `json:"artist,omitempty"`
	ArtistID string `json:"artistId,omitempty"`
	Image    string `json:"image,omitempty"`
	Date     string `json:"date,omitempty"`
	Genre    string `json:"genre,omitempty"`
	Tracks   string `json:"tracks,omitempty"` // "12곡"
	Songs    []Song `json:"songs,omitempty"`
}

var (
	reArtistIDAny = regexp.MustCompile(`(?:goArtistDetail\('?|artistId=)(\d+)`)
	reAlbumIDAny  = regexp.MustCompile(`(?:goAlbumDetail\('?|albumId=)(\d+)`)
	reFcGrayText  = regexp.MustCompile(`(?s)class="fc_gray"[^>]*>(.*?)</a>`)
	reNoneStrong  = regexp.MustCompile(`(?s)<strong class="none">.*?</strong>`)
	reBracketType = regexp.MustCompile(`\[([^\]]+)\]`)

	reArtistLiName   = regexp.MustCompile(`(?s)<dt>.*?class="ellipsis"[^>]*>(.*?)</a>`)
	reArtistLiGubun  = regexp.MustCompile(`(?s)<dd class="gubun">(.*?)</dd>`)
	reArtistLiGenres = regexp.MustCompile(`(?s)<div class="genre-info"[^>]*>(.*?)</div>`)
	reSongName12     = regexp.MustCompile(`(?s)class="songname12">(.*?)</span>`)

	reAlbumLiTitle  = regexp.MustCompile(`(?s)<dt>.*?<a[^>]*class="ellipsis"[^>]*>(.*?)</a>`)
	reAlbumLiType   = regexp.MustCompile(`(?s)<span class="vdo_name">(.*?)</span>`)
	reAlbumLiArtist = regexp.MustCompile(`(?s)<dd class="atistname">.*?<div class="ellipsis">(.*?)(?:<span class="check|</div>)`)
	reAlbumLiDate   = regexp.MustCompile(`class="cnt_view">([^<]+)<`)
	reAlbumLiTracks = regexp.MustCompile(`class="tot_song">([^<]+)<`)

	reAlbumDName   = regexp.MustCompile(`(?s)<div class="song_name">(.*?)</div>`)
	reAlbumDArtist = regexp.MustCompile(`(?s)<div class="artist">(.*?)</div>`)
	reAlbumDImg    = regexp.MustCompile(`(?s)class="image_typeAll".{0,400}?<img[^>]*src="([^"]+)"`)
	reAlbumDDate   = regexp.MustCompile(`(?s)<dt>발매일</dt>\s*<dd>([^<]*)</dd>`)
	reAlbumDGenre  = regexp.MustCompile(`(?s)<dt>장르</dt>\s*<dd>([^<]*)</dd>`)
	rePlaySongA    = regexp.MustCompile(`(?s)href="javascript:melon\.play\.playSong\([^"]*"[^>]*>(.*?)</a>`)
	reSongInfoDiv  = regexp.MustCompile(`(?s)<div class="wrap_song_info">\s*<div class="ellipsis[^"]*">(.*?)</div>`)
	reRank02       = regexp.MustCompile(`(?s)class="ellipsis rank02"(.*?)(?:<span class="checkEllipsis|</div>)`)
	reTrackNo      = regexp.MustCompile(`<span class="rank ?">(\d+)</span>`)

	reArtistDName = regexp.MustCompile(`(?s)<p class="title_atist">(.*?)</p>`)
	reArtistDImg  = regexp.MustCompile(`(?s)id="artistImgArea".{0,400}?src="([^"]+)"`)
	reArtistDInfo = regexp.MustCompile(`(?s)<dl class="atist_info clfix">(.*?)</dl>`)
	reDtDd        = regexp.MustCompile(`(?s)<dt>(.*?)</dt>\s*<dd[^>]*>(.*?)</dd>`)
)

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func bigImage(u string) string { return reResize.ReplaceAllString(html_unescape(u), "/resize/500") }
func html_unescape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "&amp;", "&"), "&#x27;", "'")
}

// 곡 표 (검색 결과, 아티스트 인기곡 등): 제목·가수·앨범·곡번호·아티스트번호·앨범번호
func parseSongRows(page string) []Song {
	start := strings.Index(page, "<tbody")
	if start < 0 {
		return nil
	}
	page = page[start:]
	if end := strings.Index(page, "</tbody>"); end > 0 {
		page = page[:end]
	}
	var songs []Song
	for _, row := range strings.Split(page, "<tr")[1:] {
		t := firstMatch(reFcGrayText, row)
		if t == "" {
			continue
		}
		s := Song{Rank: len(songs) + 1, Title: cleanText(t), SongID: firstMatch(reSearchSongID, row)}
		if m := reSearchArtist.FindStringSubmatch(row); m != nil {
			s.Artist = anchorsText(m[1])
			s.ArtistID = firstMatch(reArtistIDAny, m[1])
		}
		if m := reSearchAlbum.FindStringSubmatch(row); m != nil {
			s.Album = cleanText(m[1])
		}
		s.AlbumID = firstMatch(reAlbumIDAny, row[max(0, strings.Index(row, "artistName")):])
		if s.Title != "" && s.Artist != "" {
			songs = append(songs, s)
		}
	}
	return songs
}

// 아티스트 검색 결과
func parseArtistList(page string) []Artist {
	var out []Artist
	for _, b := range strings.Split(page, `<div class="wrap_atist12">`)[1:] {
		a := Artist{ID: firstMatch(reArtistIDAny, b), Name: cleanText(firstMatch(reArtistLiName, b))}
		if a.ID == "" || a.Name == "" {
			continue
		}
		a.Image = html_unescape(firstMatch(reImgSrc, b))
		a.Info = strings.Trim(strings.ReplaceAll(cleanText(firstMatch(reArtistLiGubun, b)), "undefined", ""), "/ ")
		a.Genres = cleanText(reTag.ReplaceAllString(firstMatch(reArtistLiGenres, b), "")) // <span>록</span>, <span>POP</span>
		a.TopSong = cleanText(firstMatch(reSongName12, b))
		out = append(out, a)
	}
	return out
}

// 앨범 목록 (앨범 검색, 아티스트의 앨범)
func parseAlbumList(page string) []Album {
	var out []Album
	for _, b := range strings.Split(page, `<li class="album11_li">`)[1:] {
		a := Album{ID: firstMatch(reAlbumIDAny, b), Title: cleanText(firstMatch(reAlbumLiTitle, b))}
		if a.ID == "" || a.Title == "" {
			continue
		}
		if t := firstMatch(reBracketType, cleanText(firstMatch(reAlbumLiType, b))); t != "" {
			a.Type = t
		}
		if ar := reAlbumLiArtist.FindStringSubmatch(b); ar != nil {
			a.Artist = anchorsText(ar[1])
			a.ArtistID = firstMatch(reArtistIDAny, ar[1])
		}
		a.Image = html_unescape(firstMatch(reImgSrc, b))
		a.Date = strings.TrimSpace(firstMatch(reAlbumLiDate, b))
		a.Tracks = strings.TrimSpace(firstMatch(reAlbumLiTracks, b))
		out = append(out, a)
	}
	return out
}

// 앨범 상세: 정보 + 수록곡
func parseAlbumDetail(page, id string) *Album {
	a := &Album{ID: id}
	name := reNoneStrong.ReplaceAllString(firstMatch(reAlbumDName, page), "")
	if t := firstMatch(reBracketType, name); t != "" {
		a.Type = t
		name = reBracketType.ReplaceAllString(name, "")
	}
	a.Title = cleanText(name)
	if ar := firstMatch(reAlbumDArtist, page); ar != "" {
		a.Artist = anchorsText(ar)
		a.ArtistID = firstMatch(reArtistIDAny, ar)
	}
	a.Image = html_unescape(firstMatch(reAlbumDImg, page))
	a.Date = strings.TrimSpace(firstMatch(reAlbumDDate, page))
	a.Genre = cleanText(firstMatch(reAlbumDGenre, page))

	start := strings.Index(page, "<tbody")
	if start >= 0 {
		body := page[start:]
		if end := strings.Index(body, "</tbody>"); end > 0 {
			body = body[:end]
		}
		for _, row := range strings.Split(body, "<tr")[1:] {
			t := cleanText(firstMatch(rePlaySongA, row))
			if t == "" {
				t = cleanText(firstMatch(reSongInfoDiv, row))
			}
			if t == "" {
				continue
			}
			s := Song{Title: t, SongID: firstMatch(reSearchSongID, row), Album: a.Title, AlbumID: id}
			s.Rank = len(a.Songs) + 1
			if n, err := strconv.Atoi(firstMatch(reTrackNo, row)); err == nil {
				s.Rank = n
			}
			if m := reRank02.FindStringSubmatch(row); m != nil {
				s.Artist = anchorsText(m[1])
				s.ArtistID = firstMatch(reArtistIDAny, m[1])
			}
			if s.Artist == "" {
				s.Artist, s.ArtistID = a.Artist, a.ArtistID
			}
			if a.Image != "" {
				s.Thumb, s.Image = a.Image, bigImage(a.Image)
			}
			a.Songs = append(a.Songs, s)
		}
	}
	if a.Tracks == "" && len(a.Songs) > 0 {
		a.Tracks = strconv.Itoa(len(a.Songs)) + "곡"
	}
	return a
}

func parseArtistDetail(page, id string) Artist {
	a := Artist{ID: id}
	a.Name = cleanText(reNoneStrong.ReplaceAllString(firstMatch(reArtistDName, page), ""))
	a.Image = html_unescape(firstMatch(reArtistDImg, page))
	var info []string
	for _, m := range reDtDd.FindAllStringSubmatch(firstMatch(reArtistDInfo, page), -1) {
		k, v := cleanText(m[1]), cleanText(m[2])
		if k != "" && v != "" {
			info = append(info, k+" "+v)
		}
	}
	a.Info = strings.Join(info, " · ")
	return a
}

// ---------------- 가져오기 + 캐시 ----------------

type pageCacheEntry struct {
	body string
	at   time.Time
}

var (
	pageCacheMu sync.Mutex
	pageCache   = map[string]pageCacheEntry{}
)

func melonGet(path string) (string, error) {
	pageCacheMu.Lock()
	if e, ok := pageCache[path]; ok && time.Since(e.at) < 15*time.Minute {
		pageCacheMu.Unlock()
		return e.body, nil
	}
	pageCacheMu.Unlock()
	if f := testPageFor(path); f != "" {
		return f, nil
	}
	b, err := fetchPage("https://www.melon.com"+path, "https://www.melon.com/")
	if err != nil {
		return "", err
	}
	pageCacheMu.Lock()
	if len(pageCache) > 300 {
		pageCache = map[string]pageCacheEntry{}
	}
	pageCache[path] = pageCacheEntry{b, time.Now()}
	pageCacheMu.Unlock()
	return b, nil
}

// 개발용: KCP_TEST_MELON_DIR 안의 파일로 대신 응답 (artist_search.html 등)
func testPageFor(path string) string {
	dir := envGet("KCP_TEST_MELON_DIR")
	if dir == "" {
		return ""
	}
	name := ""
	switch {
	case strings.HasPrefix(path, "/search/artist/"):
		name = "artist_search.html"
	case strings.HasPrefix(path, "/search/album/"):
		name = "album_search.html"
	case strings.HasPrefix(path, "/search/song/"):
		name = "melon_search.html"
	case strings.HasPrefix(path, "/search/lyric/"):
		name = "lyric_search.html"
	case strings.HasPrefix(path, "/artist/songPaging"):
		name = "artist_songs.html"
	case strings.HasPrefix(path, "/artist/albumPaging"):
		name = "artist_albums.html"
	case strings.HasPrefix(path, "/artist/detail"):
		name = "artist_detail.html"
	case strings.HasPrefix(path, "/album/detail"):
		name = "album_detail.html"
	}
	if name == "" {
		return ""
	}
	b, _ := readFileString(dir + "/" + name)
	return b
}

// 곡 목록에 앨범 사진 채우기 (같은 앨범 정보가 있으면)
func fillSongImages(songs []Song, albums []Album) {
	img := map[string]string{}
	for _, a := range albums {
		if a.Image != "" {
			img[a.ID] = a.Image
		}
	}
	for i := range songs {
		if songs[i].Image == "" && songs[i].AlbumID != "" {
			if u := img[songs[i].AlbumID]; u != "" {
				songs[i].Thumb, songs[i].Image = u, bigImage(u)
			}
		}
	}
}

var reDigits = regexp.MustCompile(`^\d{1,12}$`)

func registerMelonHandlers(mux *http.ServeMux) {
	// 통합 검색: 아티스트 + 앨범 + 곡
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			writeJSON(w, map[string]any{"error": "검색어를 입력해 주세요"})
			return
		}
		qe := url.QueryEscape(q)
		var wg sync.WaitGroup
		var artists []Artist
		var albums []Album
		var songs []Song
		var errSongs error
		wg.Add(3)
		go func() {
			defer wg.Done()
			if p, err := melonGet("/search/artist/index.htm?q=" + qe); err == nil {
				artists = parseArtistList(p)
			}
		}()
		go func() {
			defer wg.Done()
			if p, err := melonGet("/search/album/index.htm?q=" + qe); err == nil {
				albums = parseAlbumList(p)
			}
		}()
		go func() {
			defer wg.Done()
			var p string
			if p, errSongs = melonGet("/search/song/index.htm?q=" + qe); errSongs == nil {
				songs = parseSongRows(p[max(0, strings.Index(p, `id="frm_defaultList"`)):])
			}
		}()
		wg.Wait()
		artists, albums = addRelated(songs, artists, albums)
		fillSongImages(songs, albums)
		if len(artists) > 12 {
			artists = artists[:12]
		}
		if len(albums) > 24 {
			albums = albums[:24]
		}
		out := map[string]any{"q": q, "artists": artists, "albums": albums, "songs": songs}
		if errSongs != nil && len(artists) == 0 && len(albums) == 0 {
			out["error"] = "검색하지 못했어요: " + errSongs.Error()
		} else if len(artists)+len(albums)+len(songs) == 0 {
			out["error"] = "검색 결과가 없어요"
		}
		logf("통합 검색 '%s': 아티스트 %d, 앨범 %d, 곡 %d", q, len(artists), len(albums), len(songs))
		writeJSON(w, out)
	})

	// 아티스트: 정보 + 인기곡
	mux.HandleFunc("/api/artist", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reDigits.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		var wg sync.WaitGroup
		var a Artist
		var songs []Song
		var albums []Album
		wg.Add(3)
		go func() {
			defer wg.Done()
			if p, err := melonGet("/artist/detail.htm?artistId=" + id); err == nil {
				a = parseArtistDetail(p, id)
			}
		}()
		go func() {
			defer wg.Done()
			if p, err := melonGet("/artist/songPaging.htm?startIndex=1&pageSize=50&listType=A&orderBy=POPULAR_SONG_LIST&artistId=" + id); err == nil {
				songs = parseSongRows(p)
			}
		}()
		go func() { // 곡 사진용
			defer wg.Done()
			if p, err := melonGet("/artist/albumPaging.htm?startIndex=1&pageSize=50&listType=0&orderBy=ISSUE_DATE&artistId=" + id); err == nil {
				albums = parseAlbumList(p)
			}
		}()
		wg.Wait()
		fillSongImages(songs, albums)
		if a.Name == "" && len(songs) > 0 {
			a.Name = songs[0].Artist
		}
		out := map[string]any{"artist": a, "songs": songs}
		if a.Name == "" && len(songs) == 0 {
			out["error"] = "아티스트 정보를 불러오지 못했어요"
		}
		writeJSON(w, out)
	})

	// 아티스트의 앨범: type 0 전체 / 1 정규 / 2 싱글·미니 / 3 OST / 4 참여, order ISSUE_DATE | POPULAR_ALBUM_LIST
	mux.HandleFunc("/api/artist/albums", func(w http.ResponseWriter, r *http.Request) {
		id, typ, order := r.URL.Query().Get("id"), r.URL.Query().Get("type"), r.URL.Query().Get("order")
		if !reDigits.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if !regexp.MustCompile(`^[0-4]$`).MatchString(typ) {
			typ = "0"
		}
		if order != "POPULAR_ALBUM_LIST" && order != "ALBUM_NAME_WEB_LIST" {
			order = "ISSUE_DATE"
		}
		p, err := melonGet("/artist/albumPaging.htm?startIndex=1&pageSize=60&listType=" + typ + "&orderBy=" + order + "&artistId=" + id)
		if err != nil {
			writeJSON(w, map[string]any{"error": "앨범을 불러오지 못했어요", "albums": []Album{}})
			return
		}
		writeJSON(w, map[string]any{"albums": parseAlbumList(p)})
	})

	// 앨범: 정보 + 수록곡
	mux.HandleFunc("/api/album", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reDigits.MatchString(id) {
			http.Error(w, "bad id", 400)
			return
		}
		p, err := melonGet("/album/detail.htm?albumId=" + id)
		if err != nil {
			writeJSON(w, map[string]any{"error": "앨범을 불러오지 못했어요"})
			return
		}
		a := parseAlbumDetail(p, id)
		if a.Title == "" && len(a.Songs) == 0 {
			writeJSON(w, map[string]any{"error": "앨범 정보를 읽지 못했어요"})
			return
		}
		writeJSON(w, a)
	})
}

func envGet(k string) string { return os.Getenv(k) }
func readFileString(p string) (string, error) {
	b, err := os.ReadFile(p)
	return string(b), err
}

// 곡 검색 결과 위쪽 곡들이 실린 앨범과 그 가수를 함께 보여 줌 (노래 제목으로 검색했을 때 유용)
func addRelated(songs []Song, artists []Artist, albums []Album) ([]Artist, []Album) {
	haveAr, haveAl := map[string]bool{}, map[string]bool{}
	for _, a := range artists {
		haveAr[a.ID] = true
	}
	for _, a := range albums {
		haveAl[a.ID] = true
	}
	var arIDs, alIDs []string
	for i, s := range songs {
		if i >= 15 {
			break
		}
		if s.AlbumID != "" && !haveAl[s.AlbumID] && len(alIDs) < 6 {
			haveAl[s.AlbumID] = true
			alIDs = append(alIDs, s.AlbumID)
		}
		if s.ArtistID != "" && !haveAr[s.ArtistID] && len(arIDs) < 4 {
			haveAr[s.ArtistID] = true
			arIDs = append(arIDs, s.ArtistID)
		}
	}
	relAl := make([]*Album, len(alIDs))
	relAr := make([]*Artist, len(arIDs))
	var wg sync.WaitGroup
	for i, id := range alIDs {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if p, err := melonGet("/album/detail.htm?albumId=" + id); err == nil {
				if a := parseAlbumDetail(p, id); a.Title != "" {
					a.Songs = nil
					relAl[i] = a
				}
			}
		}(i, id)
	}
	for i, id := range arIDs {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if p, err := melonGet("/artist/detail.htm?artistId=" + id); err == nil {
				if a := parseArtistDetail(p, id); a.Name != "" {
					relAr[i] = &a
				}
			}
		}(i, id)
	}
	wg.Wait()
	// 앨범: 위쪽 곡들이 실린 앨범을 곡 순서대로 앞에, 나머지 앨범 이름 검색 결과를 뒤에
	byID := map[string]Album{}
	for _, a := range albums {
		byID[a.ID] = a
	}
	for _, a := range relAl {
		if a != nil {
			byID[a.ID] = *a
		}
	}
	var outAl []Album
	used := map[string]bool{}
	for i, s := range songs {
		if i >= 15 {
			break
		}
		if a, ok := byID[s.AlbumID]; ok && !used[a.ID] {
			used[a.ID] = true
			outAl = append(outAl, a)
		}
	}
	for _, a := range albums {
		if !used[a.ID] {
			used[a.ID] = true
			outAl = append(outAl, a)
		}
	}
	// 아티스트: 이름 검색 결과를 앞에(가수를 검색한 경우), 곡의 가수를 뒤에
	outAr := append([]Artist{}, artists...)
	for _, a := range relAr {
		if a != nil {
			outAr = append(outAr, *a)
		}
	}
	return outAr, outAl
}
