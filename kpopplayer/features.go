package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============ 편의 기능: 여러 리스트 · 재생 기록 · 비슷한 곡 · 다른 차트 · 새 앨범 알림 · 뮤직비디오 ============

// ---------------- 순위 변화 ----------------

var (
	reMelonChg = regexp.MustCompile(`class="bullet_icons rank_(up|down|static|new)"`)
	reMelonChN = regexp.MustCompile(`<span class="(?:up|down)">(\d+)</span>`)
	reBugsChg  = regexp.MustCompile(`(?s)<p class="change (up|down|none|new|renew)">.*?(?:<em>([^<]*)</em>)?`)
	reBugsChN  = regexp.MustCompile(`(?s)<p class="change (?:up|down)">.*?<em>(\d+)</em>`)
)

func melonChange(row string) string {
	m := reMelonChg.FindStringSubmatch(row)
	if m == nil {
		return ""
	}
	switch m[1] {
	case "up", "down":
		if n := reMelonChN.FindStringSubmatch(row); n != nil {
			return m[1] + ":" + n[1]
		}
		return m[1]
	case "new":
		return "new"
	}
	return "same"
}

func bugsChange(row string) string {
	m := reBugsChg.FindStringSubmatch(row)
	if m == nil {
		return ""
	}
	switch m[1] {
	case "up", "down":
		if n := reBugsChN.FindStringSubmatch(row); n != nil {
			return m[1] + ":" + n[1]
		}
		return m[1]
	case "new", "renew":
		return "new"
	}
	return "same"
}

// ---------------- 다른 차트 (멜론 일간·주간·월간, 지니, 벅스) ----------------

type ChartSource struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

var chartSources = []ChartSource{
	{"top100", "멜론 실시간", "멜론 실시간 TOP 100"},
	{"melon-day", "멜론 일간", "멜론 일간 TOP 100"},
	{"melon-week", "멜론 주간", "멜론 주간 TOP 100"},
	{"melon-month", "멜론 월간", "멜론 월간 TOP 100"},
	{"genie", "지니", "지니 실시간 TOP 100"},
	{"bugs", "벅스", "벅스 실시간 TOP 100"},
}

var (
	reGenieRow    = regexp.MustCompile(`<tr class="list"[^>]*songid="(\d+)"`)
	reGenieTitle  = regexp.MustCompile(`(?s)class="title ellipsis"[^>]*>(.*?)</a>`)
	reGenieArtist = regexp.MustCompile(`(?s)class="artist ellipsis"[^>]*>(.*?)</a>`)
	reGenieAlbum  = regexp.MustCompile(`(?s)class="albumtitle ellipsis"[^>]*>(.*?)</a>`)
	reGenieImg    = regexp.MustCompile(`<img src="(//image\.genie\.co\.kr/[^"]+)"`)
	reGenieChg    = regexp.MustCompile(`<span class="rank-(up|down|none|new)">(\d*)`)
	reGenieIcon   = regexp.MustCompile(`<span class="icon[^>]*>[^<]*(?:<span[^>]*>[^<]*</span>)?</span>`)
)

func parseGenie(page string, start int) []Song {
	var songs []Song
	idx := reGenieRow.FindAllStringIndex(page, -1)
	for i, loc := range idx {
		end := len(page)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		row := page[loc[0]:end]
		t := reGenieTitle.FindStringSubmatch(row)
		a := reGenieArtist.FindStringSubmatch(row)
		if t == nil || a == nil {
			continue
		}
		s := Song{Rank: start + len(songs) + 1, Title: cleanText(reGenieIcon.ReplaceAllString(t[1], "")), Artist: cleanText(a[1])}
		if al := reGenieAlbum.FindStringSubmatch(row); al != nil {
			s.Album = cleanText(al[1])
		}
		if im := reGenieImg.FindStringSubmatch(row); im != nil {
			u := "https:" + html.UnescapeString(im[1])
			if k := strings.Index(u, "/dims/"); k > 0 {
				u = u[:k]
			}
			s.Thumb = u
			s.Image = strings.Replace(u, "_140x140", "_600x600", 1)
		}
		if c := reGenieChg.FindStringSubmatch(row); c != nil {
			switch c[1] {
			case "up", "down":
				if c[2] != "" {
					s.Change = c[1] + ":" + c[2]
				} else {
					s.Change = c[1]
				}
			case "new":
				s.Change = "new"
			default:
				s.Change = "same"
			}
		}
		if s.Title != "" {
			songs = append(songs, s)
		}
	}
	return songs
}

func fetchOtherChart(id string) *SongList {
	l := &SongList{ID: "chart:" + id, Kind: "chart", Fetched: time.Now().Format("15:04")}
	for _, c := range chartSources {
		if c.ID == id {
			l.Title = c.Title
		}
	}
	var err error
	switch id {
	case "melon-day", "melon-week", "melon-month":
		var page string
		page, err = fetchPage("https://www.melon.com/chart/"+strings.TrimPrefix(id, "melon-")+"/index.htm", "https://www.melon.com/chart/index.htm")
		if err == nil {
			l.Songs, l.Basis = parseMelon(page)
		}
	case "genie":
		for pg := 1; pg <= 2 && err == nil; pg++ {
			var page string
			page, err = fetchPage(fmt.Sprintf("https://www.genie.co.kr/chart/top200?ditc=D&rtm=Y&pg=%d", pg), "https://www.genie.co.kr/chart/top200")
			if err == nil {
				l.Songs = append(l.Songs, parseGenie(page, len(l.Songs))...)
			}
		}
	case "bugs":
		var page string
		page, err = fetchPage("https://music.bugs.co.kr/chart/track/realtime/total", "https://music.bugs.co.kr/")
		if err == nil {
			l.Songs = parseBugs(page)
		}
	default:
		l.Error = "알 수 없는 차트"
		return l
	}
	if err != nil {
		l.Error = "차트를 불러오지 못했어요: " + err.Error()
	} else if len(l.Songs) == 0 {
		l.Error = "차트에서 곡을 읽지 못했어요"
	}
	if len(l.Songs) > 100 {
		l.Songs = l.Songs[:100]
	}
	logf("차트 %s: %d곡", id, len(l.Songs))
	return l
}

// ---------------- 여러 리스트 ----------------
// '내 리스트'(id: my)는 예전처럼 mylist.json, 새로 만든 리스트는 mylists.json에 저장

type UserList struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Songs []Song `json:"songs"`
	At    int64  `json:"at"`
}

var extraMu sync.Mutex

func extraListsPath() string { return filepath.Join(appDir, "mylists.json") }

func loadExtraLists() []UserList {
	extraMu.Lock()
	defer extraMu.Unlock()
	return loadExtraListsLocked()
}

func loadExtraListsLocked() []UserList {
	b, err := os.ReadFile(extraListsPath())
	if err != nil {
		return []UserList{}
	}
	var l []UserList
	if json.Unmarshal(b, &l) != nil {
		return []UserList{}
	}
	for i := range l {
		fillMarks(l[i].Songs)
	}
	return l
}

func saveExtraListsLocked(l []UserList) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := extraListsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, extraListsPath())
}

func listSongs(id string) []Song {
	if id == "" || id == "my" {
		return loadMyList()
	}
	for _, l := range loadExtraLists() {
		if l.ID == id {
			for i := range l.Songs {
				l.Songs[i].Rank = i + 1
			}
			return l.Songs
		}
	}
	return []Song{}
}

func listName(id string) string {
	if id == "" || id == "my" {
		return "내 리스트"
	}
	for _, l := range loadExtraLists() {
		if l.ID == id {
			return l.Name
		}
	}
	return "리스트"
}

// 모든 리스트의 곡 (오프라인 보관 대상)
func allListSongs() []Song {
	seen := map[string]bool{}
	var out []Song
	add := func(ss []Song) {
		for _, s := range ss {
			if k := songKey(s); !seen[k] {
				seen[k] = true
				out = append(out, s)
			}
		}
	}
	add(loadMyList())
	for _, l := range loadExtraLists() {
		add(l.Songs)
	}
	return out
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func cleanSongs(ss []Song) []Song {
	out := make([]Song, 0, len(ss))
	seen := map[string]bool{}
	for _, s := range ss {
		s.Title, s.Artist = strings.TrimSpace(s.Title), strings.TrimSpace(s.Artist)
		if s.Title == "" || seen[songKey(s)] {
			continue
		}
		seen[songKey(s)] = true
		s.Change = ""
		s.Rank = len(out) + 1
		out = append(out, s)
		if len(out) >= 2000 {
			break
		}
	}
	return out
}

type listMeta struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func listsMeta() []listMeta {
	out := []listMeta{{"my", "내 리스트", len(loadMyList())}}
	for _, l := range loadExtraLists() {
		out = append(out, listMeta{l.ID, l.Name, len(l.Songs)})
	}
	return out
}

func listOp(op, id, name string, songs []Song) (string, error) {
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	if (id == "" || id == "my") && op == "set" {
		return "my", saveMyList(cleanSongs(songs))
	}
	extraMu.Lock()
	defer extraMu.Unlock()
	ls := loadExtraListsLocked()
	find := func() int {
		for i := range ls {
			if ls[i].ID == id {
				return i
			}
		}
		return -1
	}
	switch op {
	case "create":
		if name == "" {
			name = fmt.Sprintf("새 리스트 %d", len(ls)+2)
		}
		l := UserList{ID: newID(), Name: name, Songs: cleanSongs(songs), At: time.Now().Unix()}
		ls = append(ls, l)
		return l.ID, saveExtraListsLocked(ls)
	case "rename":
		i := find()
		if i < 0 || name == "" {
			return "", errors.New("바꿀 수 없어요")
		}
		ls[i].Name = name
	case "delete":
		i := find()
		if i < 0 {
			return "", errors.New("리스트가 없어요")
		}
		ls = append(ls[:i], ls[i+1:]...)
	case "set":
		i := find()
		if i < 0 {
			return "", errors.New("리스트가 없어요")
		}
		ls[i].Songs = cleanSongs(songs)
	default:
		return "", errors.New("알 수 없는 작업")
	}
	return id, saveExtraListsLocked(ls)
}

// ---------------- 재생 기록 ----------------

type playEvent struct {
	K string `json:"k"`
	T int64  `json:"t"`
}

type histData struct {
	Songs  map[string]Song `json:"songs"`
	Events []playEvent     `json:"events"`
}

var (
	histMu     sync.Mutex
	histLoaded bool
	hist       = histData{Songs: map[string]Song{}}
)

func historyPath() string { return filepath.Join(appDir, "history.json") }

func histLoadLocked() {
	if histLoaded {
		return
	}
	histLoaded = true
	if b, err := os.ReadFile(historyPath()); err == nil {
		json.Unmarshal(b, &hist)
	}
	if hist.Songs == nil {
		hist.Songs = map[string]Song{}
	}
}

func histSaveLocked() {
	b, _ := json.Marshal(hist)
	tmp := historyPath() + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, historyPath())
	}
}

func recordPlay(s Song) {
	if strings.TrimSpace(s.Title) == "" {
		return
	}
	s.Rank, s.Change = 0, ""
	histMu.Lock()
	defer histMu.Unlock()
	histLoadLocked()
	k := songKey(s)
	if old, ok := hist.Songs[k]; ok { // 빈 정보는 예전 것으로 채움
		if s.Image == "" {
			s.Image, s.Thumb = old.Image, old.Thumb
		}
		if s.ArtistID == "" {
			s.ArtistID = old.ArtistID
		}
		if s.SongID == "" {
			s.SongID = old.SongID
		}
		if s.AlbumID == "" {
			s.AlbumID, s.Album = old.AlbumID, old.Album
		}
	}
	hist.Songs[k] = s
	hist.Events = append(hist.Events, playEvent{k, time.Now().Unix()})
	if len(hist.Events) > 50000 {
		hist.Events = hist.Events[len(hist.Events)-50000:]
	}
	histSaveLocked()
}

type histItem struct {
	Song
	Count int   `json:"count"`
	Last  int64 `json:"last"`
}

type artistStat struct {
	Artist   string `json:"artist"`
	ArtistID string `json:"artistId,omitempty"`
	Image    string `json:"image,omitempty"`
	Count    int    `json:"count"`
	Songs    int    `json:"songs"`
}

func historyReport(rng string) map[string]any {
	histMu.Lock()
	defer histMu.Unlock()
	histLoadLocked()
	now := time.Now()
	var since int64
	switch rng {
	case "week":
		since = now.AddDate(0, 0, -7).Unix()
	case "month":
		since = now.AddDate(0, -1, 0).Unix()
	case "year":
		since = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()).Unix()
	}
	cnt := map[string]int{}
	last := map[string]int64{}
	total := 0
	for _, e := range hist.Events {
		if e.T < since {
			continue
		}
		cnt[e.K]++
		total++
		if e.T > last[e.K] {
			last[e.K] = e.T
		}
	}
	items := make([]histItem, 0, len(cnt))
	for k, c := range cnt {
		if s, ok := hist.Songs[k]; ok {
			items = append(items, histItem{s, c, last[k]})
		}
	}
	recent := append([]histItem(nil), items...)
	sort.Slice(recent, func(i, j int) bool { return recent[i].Last > recent[j].Last })
	top := append([]histItem(nil), items...)
	sort.Slice(top, func(i, j int) bool {
		if top[i].Count != top[j].Count {
			return top[i].Count > top[j].Count
		}
		return top[i].Last > top[j].Last
	})
	// 가수별
	am := map[string]*artistStat{}
	best := map[string]int{}
	for _, it := range items {
		a := am[it.Artist]
		if a == nil {
			a = &artistStat{Artist: it.Artist}
			am[it.Artist] = a
		}
		a.Count += it.Count
		a.Songs++
		if it.ArtistID != "" && !strings.Contains(it.Artist, ",") {
			a.ArtistID = it.ArtistID
		}
		if it.Count > best[it.Artist] && it.Image != "" {
			best[it.Artist] = it.Count
			a.Image = it.Image
		}
	}
	artists := make([]*artistStat, 0, len(am))
	for _, a := range am {
		artists = append(artists, a)
	}
	sort.Slice(artists, func(i, j int) bool { return artists[i].Count > artists[j].Count })
	cut := func(n int, l []histItem) []histItem {
		if len(l) > n {
			return l[:n]
		}
		return l
	}
	if len(artists) > 30 {
		artists = artists[:30]
	}
	return map[string]any{"recent": cut(150, recent), "top": cut(100, top), "artists": artists, "plays": total, "songs": len(items)}
}

// 자주 듣는 가수 (새 앨범 확인용): 기록 횟수 + 리스트에 담은 곡 수 × 3
func favoriteArtists(n int) []artistStat {
	score := map[string]*artistStat{}
	add := func(s Song, w int) {
		if s.ArtistID == "" || strings.Contains(s.Artist, ",") {
			return
		}
		a := score[s.ArtistID]
		if a == nil {
			a = &artistStat{Artist: s.Artist, ArtistID: s.ArtistID}
			score[s.ArtistID] = a
		}
		a.Count += w
	}
	histMu.Lock()
	histLoadLocked()
	for _, e := range hist.Events {
		if s, ok := hist.Songs[e.K]; ok {
			add(s, 1)
		}
	}
	histMu.Unlock()
	for _, s := range allListSongs() {
		add(s, 3)
	}
	out := make([]artistStat, 0, len(score))
	for _, a := range score {
		if a.Count >= 3 {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// ---------------- 비슷한 곡 (라디오) ----------------

var reSongGenre = regexp.MustCompile(`(?s)<dt>장르</dt>\s*<dd>([^<]*)</dd>`)

func genreCodeFor(name string) string {
	name = strings.TrimSpace(strings.Split(html.UnescapeString(name), ",")[0])
	if name == "" {
		return "DM0000"
	}
	for _, g := range genres { // 국내 장르 먼저
		if g.Group == "국내" && strings.EqualFold(g.Name, name) {
			return g.Code
		}
	}
	for _, g := range genres {
		if strings.EqualFold(g.Name, name) || (g.Name == "POP" && strings.Contains(name, "POP")) {
			return g.Code
		}
	}
	if strings.Contains(name, "OST") || strings.Contains(name, "드라마") || strings.Contains(name, "영화") {
		return "GN1500"
	}
	return "DM0000"
}

func artistTopSongs(id string, n int) []Song {
	var songs []Song
	var albums []Album
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if p, err := melonGet("/artist/songPaging.htm?startIndex=1&pageSize=30&listType=A&orderBy=POPULAR_SONG_LIST&artistId=" + id); err == nil {
			songs = parseSongRows(p)
		}
	}()
	go func() {
		defer wg.Done()
		if p, err := melonGet("/artist/albumPaging.htm?startIndex=1&pageSize=50&listType=0&orderBy=ISSUE_DATE&artistId=" + id); err == nil {
			albums = parseAlbumList(p)
		}
	}()
	wg.Wait()
	fillSongImages(songs, albums)
	if len(songs) > n {
		songs = songs[:n]
	}
	return songs
}

func shuffled(ss []Song) []Song {
	out := append([]Song(nil), ss...)
	for i := len(out) - 1; i > 0; i-- {
		jb, _ := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		j := int(jb.Int64())
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func radioFor(seed Song) *SongList {
	l := &SongList{ID: "radio:" + songKey(seed), Title: "‘" + seed.Title + "’와 비슷한 곡", Kind: "radio", Fetched: time.Now().Format("15:04")}
	// 멜론 곡 번호·가수 번호가 없으면(지니·벅스 차트 곡) 멜론에서 찾아 채움
	if seed.SongID == "" || seed.ArtistID == "" {
		if r := searchSongs(seed.Artist + " " + seed.Title); r != nil {
			for _, s := range r.Songs {
				if norm(s.Title) == norm(seed.Title) || strings.Contains(norm(s.Artist), norm(seed.Artist)) {
					if seed.SongID == "" {
						seed.SongID = s.SongID
					}
					if seed.ArtistID == "" {
						seed.ArtistID = s.ArtistID
					}
					break
				}
			}
		}
	}
	code := "DM0000"
	if seed.SongID != "" {
		if p, err := melonGet("/song/detail.htm?songId=" + seed.SongID); err == nil {
			code = genreCodeFor(firstMatch(reSongGenre, p))
		}
	}
	var mine, others []Song
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if seed.ArtistID != "" {
			mine = artistTopSongs(seed.ArtistID, 15)
		}
	}()
	go func() {
		defer wg.Done()
		others = getList("genre:"+code, false).Songs
		if len(others) < 20 && code != "DM0000" {
			others = append(others, getList("genre:DM0000", false).Songs...)
		}
	}()
	wg.Wait()
	seen := map[string]bool{songKey(seed): true}
	pick := func(ss []Song, n int) []Song {
		var out []Song
		for _, s := range shuffled(ss) {
			if seen[songKey(s)] || len(out) >= n {
				continue
			}
			seen[songKey(s)] = true
			s.Rank, s.Change = 0, ""
			out = append(out, s)
		}
		return out
	}
	a := pick(mine, 10)
	g := pick(others, 40)
	// 장르 곡 3곡마다 같은 가수 곡 1곡
	for len(a) > 0 || len(g) > 0 {
		for k := 0; k < 3 && len(g) > 0; k++ {
			l.Songs = append(l.Songs, g[0])
			g = g[1:]
		}
		if len(a) > 0 {
			l.Songs = append(l.Songs, a[0])
			a = a[1:]
		}
	}
	for i := range l.Songs {
		l.Songs[i].Rank = i + 1
	}
	if len(l.Songs) == 0 {
		l.Error = "비슷한 곡을 찾지 못했어요"
	}
	logf("비슷한 곡 [%s] 장르 %s → %d곡", songKey(seed), code, len(l.Songs))
	return l
}

// ---------------- 새 앨범 알림 ----------------

type newRelState struct {
	Seen    map[string]bool `json:"seen"`
	Recent  []Album         `json:"recent"`
	Unread  []string        `json:"unread"`
	Checked int64           `json:"checked"`
	Init    bool            `json:"init"`
	Artists []string        `json:"artists"`
}

var (
	nrMu    sync.Mutex
	nrState newRelState
	nrLoad  bool
	nrBusy  sync.Mutex
)

func newRelPath() string { return filepath.Join(appDir, "new-releases.json") }

func nrLoadLocked() {
	if nrLoad {
		return
	}
	nrLoad = true
	if b, err := os.ReadFile(newRelPath()); err == nil {
		json.Unmarshal(b, &nrState)
	}
	if nrState.Seen == nil {
		nrState.Seen = map[string]bool{}
	}
}

func nrSaveLocked() {
	b, _ := json.Marshal(nrState)
	os.WriteFile(newRelPath(), b, 0644)
}

func parseDate(s string) time.Time {
	t, err := time.ParseInLocation("2006.01.02", strings.TrimSpace(s), time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// 자주 듣는 가수의 최근 앨범을 확인 (6시간에 한 번)
func checkNewReleases(force bool) []Album {
	if !nrBusy.TryLock() {
		return nil
	}
	defer nrBusy.Unlock()
	nrMu.Lock()
	nrLoadLocked()
	due := force || time.Since(time.Unix(nrState.Checked, 0)) > 6*time.Hour
	nrMu.Unlock()
	if !due {
		return nil
	}
	favs := favoriteArtists(20)
	var all []Album
	var names []string
	for _, a := range favs {
		names = append(names, a.Artist)
		p, err := melonGet("/artist/albumPaging.htm?startIndex=1&pageSize=10&listType=0&orderBy=ISSUE_DATE&artistId=" + a.ArtistID)
		if err != nil {
			continue
		}
		for _, al := range parseAlbumList(p) {
			if al.Artist == "" {
				al.Artist = a.Artist
			}
			if al.ArtistID == "" {
				al.ArtistID = a.ArtistID
			}
			if d := parseDate(al.Date); !d.IsZero() && time.Since(d) < 45*24*time.Hour && time.Until(d) < 2*24*time.Hour {
				all = append(all, al)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	nrMu.Lock()
	defer nrMu.Unlock()
	var fresh []Album
	dup := map[string]bool{}
	var recent []Album
	for _, al := range all {
		if dup[al.ID] {
			continue
		}
		dup[al.ID] = true
		recent = append(recent, al)
		if !nrState.Seen[al.ID] {
			nrState.Seen[al.ID] = true
			if nrState.Init {
				fresh = append(fresh, al)
				nrState.Unread = append(nrState.Unread, al.ID)
			}
		}
	}
	sort.SliceStable(recent, func(i, j int) bool { return parseDate(recent[i].Date).After(parseDate(recent[j].Date)) })
	if len(recent) > 40 {
		recent = recent[:40]
	}
	nrState.Recent, nrState.Checked, nrState.Init, nrState.Artists = recent, time.Now().Unix(), true, names
	nrSaveLocked()
	logf("새 앨범 확인: 가수 %d명, 최근 앨범 %d개, 새로 %d개", len(favs), len(recent), len(fresh))
	return fresh
}

// ---------------- 뮤직비디오: TubeDeck으로 열기 ----------------

const tubeDeckURL = "http://127.0.0.1:37861/"

func openInTubeDeck(q string) error {
	hash := "#/find?q=" + url.QueryEscape(q)
	if v := runningVersion(tubeDeckURL); v != "" && v != "old" {
		body, _ := json.Marshal(map[string]string{"hash": hash})
		c := &http.Client{Timeout: 4 * time.Second}
		resp, err := c.Post(tubeDeckURL+"api/remote", "application/json", bytes.NewReader(body))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 300 {
				return nil
			}
		}
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(appDir), "TubeDeck", "exe-path.txt"))
	exe := strings.TrimSpace(string(b))
	if exe != "" && !fileExists(exe) {
		// 기록된 파일이 지워졌으면 같은 폴더에서 TubeDeck 실행 파일을 찾음 (이름을 바꿔 써도 되도록)
		dir := filepath.Dir(exe)
		exe = ""
		for _, pat := range []string{"MineTubeDeck*.exe", "*TubeDeck*.exe"} {
			if m, _ := filepath.Glob(filepath.Join(dir, pat)); len(m) > 0 {
				sort.Strings(m)
				exe = m[len(m)-1]
				break
			}
		}
	}
	if exe == "" || !fileExists(exe) {
		return errors.New("TubeDeck을 찾지 못했어요. TubeDeck을 한 번 실행한 뒤 다시 눌러 주세요")
	}
	return launchDetached(exe, "--open="+hash)
}

// ---------------- 요청 처리 ----------------

func readSong(r *http.Request) (Song, error) {
	var s Song
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&s); err != nil || strings.TrimSpace(s.Title) == "" {
		return s, errors.New("곡 정보 없음")
	}
	return s, nil
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func registerFeatureHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/charts", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, chartSources) })

	// 여러 리스트
	mux.HandleFunc("/api/lists", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, listsMeta()) })
	mux.HandleFunc("/api/lists/get", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, listSongs(r.URL.Query().Get("id")))
	})
	mux.HandleFunc("/api/lists/op", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			Op    string `json:"op"`
			ID    string `json:"id"`
			Name  string `json:"name"`
			Songs []Song `json:"songs"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b) != nil {
			jsonErr(w, 400, "잘못된 요청")
			return
		}
		id, err := listOp(b.Op, b.ID, b.Name, b.Songs)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		go syncOffline()
		go func() { time.Sleep(2 * time.Second); organizeAudio() }()
		writeJSON(w, map[string]any{"id": id, "lists": listsMeta(), "songs": listSongs(id)})
	})
	// 리스트 백업 (곡 목록만, 음원은 포함하지 않음)
	mux.HandleFunc("/api/lists/export", func(w http.ResponseWriter, r *http.Request) {
		type exp struct {
			Name  string `json:"name"`
			Songs []Song `json:"songs"`
		}
		out := struct {
			App     string `json:"app"`
			Version string `json:"version"`
			Saved   string `json:"saved"`
			Lists   []exp  `json:"lists"`
		}{App: "MineMusicPlayer", Version: appVersion, Saved: time.Now().Format("2006-01-02 15:04")}
		out.Lists = append(out.Lists, exp{"내 리스트", loadMyList()})
		for _, l := range loadExtraLists() {
			out.Lists = append(out.Lists, exp{l.Name, l.Songs})
		}
		b, _ := json.MarshalIndent(out, "", " ")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="MineMusicPlayer_lists_`+time.Now().Format("20060102")+`.json"`)
		w.Write(b)
	})
	mux.HandleFunc("/api/lists/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			Lists []struct {
				Name  string `json:"name"`
				Songs []Song `json:"songs"`
			} `json:"lists"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&b) != nil || len(b.Lists) == 0 {
			jsonErr(w, 400, "백업 파일을 읽지 못했어요")
			return
		}
		added, made := 0, 0
		for _, il := range b.Lists {
			name := strings.TrimSpace(il.Name)
			if name == "" {
				name = "불러온 리스트"
			}
			id := ""
			for _, m := range listsMeta() {
				if m.Name == name {
					id = m.ID
				}
			}
			if id == "" {
				if _, err := listOp("create", "", name, il.Songs); err == nil {
					made++
					added += len(cleanSongs(il.Songs))
				}
				continue
			}
			cur := listSongs(id)
			before := len(cur)
			merged := cleanSongs(append(cur, il.Songs...))
			if _, err := listOp("set", id, "", merged); err == nil {
				added += len(merged) - before
			}
		}
		go syncOffline()
		writeJSON(w, map[string]any{"added": added, "created": made, "lists": listsMeta()})
	})

	// 재생 기록
	mux.HandleFunc("/api/played", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		s, err := readSong(r)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		recordPlay(s)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			histMu.Lock()
			histLoadLocked()
			hist = histData{Songs: map[string]Song{}}
			histSaveLocked()
			histMu.Unlock()
			w.WriteHeader(204)
			return
		}
		writeJSON(w, historyReport(r.URL.Query().Get("range")))
	})

	// 비슷한 곡
	mux.HandleFunc("/api/radio", func(w http.ResponseWriter, r *http.Request) {
		s, err := songFromQuery(r)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		if aid := r.URL.Query().Get("aid"); reDigits.MatchString(aid) {
			s.ArtistID = aid
		}
		writeJSON(w, radioFor(s))
	})

	// 새 앨범
	mux.HandleFunc("/api/newreleases", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost { // 읽음 처리
			nrMu.Lock()
			nrLoadLocked()
			nrState.Unread = nil
			nrSaveLocked()
			nrMu.Unlock()
			w.WriteHeader(204)
			return
		}
		fresh := checkNewReleases(r.URL.Query().Get("force") == "1")
		nrMu.Lock()
		nrLoadLocked()
		out := map[string]any{"fresh": fresh, "recent": nrState.Recent, "unread": nrState.Unread, "artists": nrState.Artists, "checked": nrState.Checked}
		nrMu.Unlock()
		if fresh == nil {
			out["fresh"] = []Album{}
		}
		writeJSON(w, out)
	})

	// 뮤직비디오
	mux.HandleFunc("/api/mv", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			jsonErr(w, 400, "곡 정보 없음")
			return
		}
		if err := openInTubeDeck(q); err != nil {
			// TubeDeck이 없으면 브라우저의 유튜브 검색으로
			logf("뮤직비디오: %v → 유튜브", err)
			if e2 := openExternal("https://www.youtube.com/results?search_query=" + url.QueryEscape(q)); e2 != nil {
				jsonErr(w, 404, err.Error())
				return
			}
			writeJSON(w, map[string]any{"via": "youtube"})
			return
		}
		writeJSON(w, map[string]any{"via": "tubedeck"})
	})

	// 새 앨범 확인: 시작 3분 뒤부터 6시간마다
	go func() {
		time.Sleep(3 * time.Minute)
		for {
			checkNewReleases(false)
			time.Sleep(time.Hour)
		}
	}()
}
