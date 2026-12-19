package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------- 장르 차트 / 검색 / 내 리스트 ----------------

type Genre struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

// 멜론 일간 차트의 장르 코드 (chart/day/index.htm?classCd=...)
var genres = []Genre{
	{"DM0000", "국내 종합", "종합"}, {"AB0000", "해외 종합", "종합"},
	{"GN0100", "발라드", "국내"}, {"GN0200", "댄스", "국내"}, {"GN0300", "랩/힙합", "국내"}, {"GN0400", "R&B/Soul", "국내"},
	{"GN0500", "인디", "국내"}, {"GN0600", "록/메탈", "국내"}, {"GN0700", "트로트", "국내"}, {"GN0800", "포크/블루스", "국내"},
	{"GN0900", "POP", "해외"}, {"GN1000", "록/메탈", "해외"}, {"GN1100", "일렉트로니카", "해외"}, {"GN1200", "랩/힙합", "해외"},
	{"GN1300", "R&B/Soul", "해외"}, {"GN1400", "포크/컨트리", "해외"},
	{"GN1500", "OST", "기타"}, {"GN1700", "재즈", "기타"}, {"GN1800", "뉴에이지", "기타"}, {"GN1900", "J-pop", "기타"},
	{"GN2000", "월드뮤직", "기타"}, {"GN2100", "CCM", "기타"}, {"GN2200", "어린이/태교", "기타"}, {"GN2400", "국악", "기타"},
}

type SongList struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Basis   string `json:"basis,omitempty"`
	Kind    string `json:"kind"` // chart | search | my
	Songs   []Song `json:"songs"`
	Fetched string `json:"fetched"`
	Error   string `json:"error,omitempty"`
}

type cachedList struct {
	l  *SongList
	at time.Time
}

var (
	listMu    sync.Mutex
	listCache = map[string]cachedList{}

	reSearchTitle  = regexp.MustCompile(`class="fc_gray" title="([^"]*)"`)
	reSearchSongID = regexp.MustCompile(`name="input_check" value="(\d+)"`)
	reSearchArtist = regexp.MustCompile(`(?s)id="artistName"[^>]*>(.*?)(?:<span class="checkEllipsis|</div>)`)
	reSearchAlbum  = regexp.MustCompile(`(?s)goAlbumDetail\('\d+'\);"[^>]*>(.*?)</a>`)
)

func genreName(code string) string {
	for _, g := range genres {
		if g.Code == code {
			if g.Group == "해외" {
				return "해외 " + g.Name
			}
			return g.Name
		}
	}
	return code
}

// 멜론 곡 검색 결과 (곡명·가수명 모두 검색됨)
func parseMelonSearch(page string) []Song {
	start := strings.Index(page, `id="frm_defaultList"`)
	if start < 0 {
		return nil
	}
	page = page[start:]
	if end := strings.Index(page, "</tbody>"); end > 0 {
		page = page[:end]
	}
	var songs []Song
	for _, row := range strings.Split(page, "<tr")[1:] {
		mt := reSearchTitle.FindStringSubmatch(row)
		if mt == nil {
			continue
		}
		s := Song{Rank: len(songs) + 1, Title: cleanText(mt[1])}
		if m := reSearchSongID.FindStringSubmatch(row); m != nil {
			s.SongID = m[1]
		}
		if m := reSearchArtist.FindStringSubmatch(row); m != nil {
			s.Artist = anchorsText(m[1])
		}
		if m := reSearchAlbum.FindStringSubmatch(row); m != nil {
			s.Album = cleanText(m[1])
		}
		if s.Title != "" && s.Artist != "" {
			songs = append(songs, s)
		}
	}
	return songs
}

func fetchGenre(code string) *SongList {
	l := &SongList{ID: "genre:" + code, Title: "멜론 " + genreName(code) + " 일간 차트", Kind: "chart", Fetched: time.Now().Format("15:04")}
	page, err := testPage("KCP_TEST_GENRE")
	if page == "" && err == nil {
		page, err = fetchPage("https://www.melon.com/chart/day/index.htm?classCd="+url.QueryEscape(code), "https://www.melon.com/chart/day/index.htm")
	}
	if err != nil {
		l.Error = "차트를 불러오지 못했어요: " + err.Error()
		return l
	}
	l.Songs, l.Basis = parseMelon(page)
	if len(l.Songs) == 0 {
		l.Error = "차트에서 곡을 읽지 못했어요"
	}
	logf("장르 차트 %s: %d곡", code, len(l.Songs))
	return l
}

func searchSongs(q string) *SongList {
	l := &SongList{ID: "search:" + q, Title: "‘" + q + "’ 검색 결과", Kind: "search", Fetched: time.Now().Format("15:04")}
	page, err := testPage("KCP_TEST_SEARCH")
	if page == "" && err == nil {
		page, err = fetchPage("https://www.melon.com/search/song/index.htm?q="+url.QueryEscape(q), "https://www.melon.com/")
	}
	if err != nil {
		l.Error = "검색하지 못했어요: " + err.Error()
		return l
	}
	l.Songs = parseSongRows(page[max(0, strings.Index(page, `id="frm_defaultList"`)):])
	if len(l.Songs) == 0 {
		l.Error = "검색 결과가 없어요"
	}
	logf("검색 '%s': %d곡", q, len(l.Songs))
	return l
}

func getList(src string, refresh bool) *SongList {
	switch {
	case src == "" || src == "top100":
		chart.mu.RLock()
		defer chart.mu.RUnlock()
		return &SongList{ID: "top100", Title: chart.Source, Basis: chart.Basis, Kind: "chart", Songs: chart.Songs,
			Fetched: chart.Fetched.Format("15:04"), Error: chart.Err}
	case src == "my":
		return &SongList{ID: "my", Title: "내 리스트", Kind: "my", Songs: loadMyList(), Fetched: time.Now().Format("15:04")}
	case strings.HasPrefix(src, "list:"):
		id := strings.TrimPrefix(src, "list:")
		return &SongList{ID: src, Title: listName(id), Kind: "my", Songs: listSongs(id), Fetched: time.Now().Format("15:04")}
	}
	ttl := 30 * time.Minute
	if strings.HasPrefix(src, "search:") {
		ttl = 10 * time.Minute
	}
	listMu.Lock()
	c, ok := listCache[src]
	listMu.Unlock()
	if ok && !refresh && time.Since(c.at) < ttl && c.l.Error == "" {
		return c.l
	}
	var l *SongList
	switch {
	case strings.HasPrefix(src, "chart:"):
		l = fetchOtherChart(strings.TrimPrefix(src, "chart:"))
	case strings.HasPrefix(src, "genre:"):
		l = fetchGenre(strings.TrimPrefix(src, "genre:"))
	case strings.HasPrefix(src, "search:"):
		q := strings.TrimSpace(strings.TrimPrefix(src, "search:"))
		if q == "" {
			return &SongList{ID: src, Kind: "search", Error: "검색어를 입력해 주세요"}
		}
		l = searchSongs(q)
	default:
		return &SongList{ID: src, Error: "알 수 없는 목록"}
	}
	listMu.Lock()
	listCache[src] = cachedList{l, time.Now()}
	listMu.Unlock()
	return l
}

// ---------------- 내 리스트 (PC에 저장) ----------------

var myMu sync.Mutex

func myListPath() string { return filepath.Join(appDir, "mylist.json") }

func loadMyList() []Song {
	myMu.Lock()
	defer myMu.Unlock()
	b, err := os.ReadFile(myListPath())
	if err != nil {
		return []Song{}
	}
	var s []Song
	if json.Unmarshal(b, &s) != nil {
		return []Song{}
	}
	for i := range s {
		s[i].Rank = i + 1
	}
	fillMarks(s)
	return s
}

func saveMyList(s []Song) error {
	myMu.Lock()
	defer myMu.Unlock()
	if len(s) > 2000 {
		s = s[:2000]
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := myListPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, myListPath())
}

// 요청 주소의 a(가수)·t(제목)·sid(멜론 곡번호)·al(앨범)로 곡 정보 만들기
func songFromQuery(r *http.Request) (Song, error) {
	q := r.URL.Query()
	s := Song{Artist: strings.TrimSpace(q.Get("a")), Title: strings.TrimSpace(q.Get("t")),
		SongID: q.Get("sid"), Album: q.Get("al"), Vid: q.Get("vid")}
	s.From, _ = strconv.ParseFloat(q.Get("from"), 64)
	s.To, _ = strconv.ParseFloat(q.Get("to"), 64)
	if s.Title == "" {
		return s, fmt.Errorf("곡 정보 없음")
	}
	if s.SongID != "" && !regexp.MustCompile(`^\d{1,12}$`).MatchString(s.SongID) {
		s.SongID = ""
	}
	return s, nil
}

func registerListHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/genres", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, genres) })
	mux.HandleFunc("/api/list", func(w http.ResponseWriter, r *http.Request) {
		src := r.URL.Query().Get("src")
		refresh := r.URL.Query().Get("refresh") == "1"
		if src == "top100" && refresh {
			refreshChart()
		}
		writeJSON(w, getList(src, refresh))
	})
	mux.HandleFunc("/api/mylist", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var s []Song
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&s); err != nil {
				http.Error(w, "bad list", 400)
				return
			}
			for i := range s { // 저장 전 정리
				s[i].Title = strings.TrimSpace(s[i].Title)
				s[i].Rank = i + 1
			}
			if err := saveMyList(s); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			go syncOffline() // 새로 담은 곡을 오프라인 보관
		}
		writeJSON(w, loadMyList())
	})
}

// 개발용 테스트 훅: 환경 변수에 파일 경로가 있으면 그 파일을 대신 읽음
func testPage(env string) (string, error) {
	f := os.Getenv(env)
	if f == "" {
		return "", nil
	}
	b, err := os.ReadFile(f)
	return string(b), err
}
