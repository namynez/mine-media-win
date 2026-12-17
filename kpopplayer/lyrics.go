package main

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LyricLine struct {
	T    float64 `json:"t"`
	Text string  `json:"text"`
}

type Lyrics struct {
	Synced []LyricLine `json:"synced,omitempty"` // 재생 시간에 맞춘 가사
	Plain  string      `json:"plain,omitempty"`  // 시간 정보 없는 전체 가사
	Source string      `json:"source"`
	Note   string      `json:"note,omitempty"`
}

type lrcItem struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  *string `json:"plainLyrics"`
	SyncedLyrics *string `json:"syncedLyrics"`
}

type lyricsEntry struct {
	l   *Lyrics
	at  time.Time
	err error
}

var (
	lyricsMu    sync.Mutex
	lyricsCache = map[string]lyricsEntry{}
	reLrcTime   = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
	reBr        = regexp.MustCompile(`(?i)<br\s*/?>`)
	reComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reMelonLyr  = regexp.MustCompile(`(?s)<div class="lyric[^"]*"[^>]*id="d_video_summary"[^>]*>(.*?)</div>`)
)

const lrclibUA = "KpopChartPlayer v1.1 (personal desktop player)"

func lrclibSearch(params url.Values) ([]lrcItem, error) {
	req, _ := http.NewRequest("GET", "https://lrclib.net/api/search?"+params.Encode(), nil)
	req.Header.Set("User-Agent", lrclibUA)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("lrclib HTTP %d", resp.StatusCode)
	}
	var items []lrcItem
	err = json.NewDecoder(resp.Body).Decode(&items)
	return items, err
}

func parseLRC(s string) []LyricLine {
	var out []LyricLine
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		ms := reLrcTime.FindAllStringSubmatchIndex(line, -1)
		if len(ms) == 0 {
			continue
		}
		text := strings.TrimSpace(line[ms[len(ms)-1][1]:])
		for _, m := range ms {
			min, _ := strconv.Atoi(line[m[2]:m[3]])
			sec, _ := strconv.ParseFloat(line[m[4]:m[5]], 64)
			out = append(out, LyricLine{T: float64(min)*60 + sec, Text: text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

func lrcToPlain(lines []LyricLine) string {
	var b []string
	for _, l := range lines {
		b = append(b, l.Text)
	}
	return strings.Join(b, "\n")
}

// LRCLIB에서 가장 알맞은 기록 찾기. dur = 유튜브 영상 길이(초), 0이면 길이 비교 없이 찾음
var (
	lrcMu    sync.Mutex
	lrcCache = map[string]*lrcItem{}
	lrcMiss  = map[string]time.Time{}
)

func lrclibBest(song Song, dur float64) *lrcItem {
	key := fmt.Sprintf("%s - %s|%d", song.Artist, song.Title, int(math.Round(dur)))
	lrcMu.Lock()
	if it, ok := lrcCache[key]; ok {
		lrcMu.Unlock()
		return it
	}
	if t, ok := lrcMiss[key]; ok && time.Since(t) < 10*time.Minute {
		lrcMu.Unlock()
		return nil
	}
	lrcMu.Unlock()

	coreTitle := strings.TrimSpace(reParen.ReplaceAllString(song.Title, ""))
	if coreTitle == "" {
		coreTitle = song.Title
	}
	firstArtist := strings.TrimSpace(strings.Split(song.Artist, ",")[0])
	artistCore := strings.TrimSpace(reParen.ReplaceAllString(firstArtist, ""))
	queries := []url.Values{
		{"track_name": {coreTitle}, "artist_name": {artistCore}},
		{"q": {coreTitle + " " + artistCore}},
		{"track_name": {coreTitle}},
	}
	seen := map[int64]bool{}
	var best *lrcItem
	bestScore := math.MinInt
	nt := norm(coreTitle)
	// 아티스트 이름 후보: "아일릿(ILLIT)" → 아일릿, illit 둘 다
	var names []string
	for _, a := range strings.Split(song.Artist, ",") {
		a = strings.TrimSpace(a)
		names = append(names, norm(reParen.ReplaceAllString(a, "")))
		for _, m := range regexp.MustCompile(`[\(\[]([^\)\]]+)[\)\]]`).FindAllStringSubmatch(a, -1) {
			names = append(names, norm(m[1]))
		}
	}
	for _, q := range queries {
		items, err := lrclibSearch(q)
		if err != nil {
			logf("lrclib search error: %v", err)
			continue
		}
		for i := range items {
			it := &items[i]
			if seen[it.ID] || it.Instrumental {
				continue
			}
			seen[it.ID] = true
			hasSynced := it.SyncedLyrics != nil && strings.TrimSpace(*it.SyncedLyrics) != ""
			hasPlain := it.PlainLyrics != nil && strings.TrimSpace(*it.PlainLyrics) != ""
			if !hasSynced && !hasPlain {
				continue
			}
			tn := norm(reParen.ReplaceAllString(it.TrackName, ""))
			if tn == "" {
				tn = norm(it.TrackName)
			}
			if nt == "" || tn == "" || !(strings.Contains(tn, nt) || strings.Contains(nt, tn)) {
				continue // 제목이 다르면 제외
			}
			sc := 0
			ia := norm(it.ArtistName)
			artistOK := false
			for _, n := range names {
				if n != "" && (strings.Contains(ia, n) || strings.Contains(n, ia)) {
					artistOK = true
				}
			}
			if artistOK {
				sc += 6
			}
			durOK := false
			if dur > 0 && it.Duration > 0 {
				d := math.Abs(it.Duration - dur)
				switch {
				case d <= 3:
					sc += 10
					durOK = true
				case d <= 8:
					sc += 3
				default:
					sc -= 6
				}
			}
			if !artistOK && !durOK {
				continue // 가수도 길이도 안 맞으면 다른 곡일 가능성이 큼
			}
			if hasSynced {
				sc += 5
			}
			// 한글·영어 가사가 아닌 버전(일본어·중국어 등)은 크게 감점
			body := ""
			if hasSynced {
				body = *it.SyncedLyrics
			} else {
				body = *it.PlainLyrics
			}
			if koEnRatio(reLrcTime.ReplaceAllString(body, "")) < 0.6 {
				sc -= 25
			}
			if tn == nt {
				sc += 2
			}
			if sc > bestScore {
				bestScore, best = sc, it
			}
		}
		if best != nil && bestScore >= 16 {
			break // 충분히 확실하면 추가 검색 생략
		}
	}
	lrcMu.Lock()
	if best != nil {
		lrcCache[key] = best
	} else {
		lrcMiss[key] = time.Now()
	}
	lrcMu.Unlock()
	return best
}

func lyricsFromLRCLIB(song Song, dur float64) *Lyrics {
	best := lrclibBest(song, dur)
	if best == nil {
		return nil
	}
	l := &Lyrics{Source: "LRCLIB"}
	if best.SyncedLyrics != nil && strings.TrimSpace(*best.SyncedLyrics) != "" {
		lines := parseLRC(*best.SyncedLyrics)
		l.Synced = lines
		l.Plain = lrcToPlain(lines)
		if dur > 0 && best.Duration > 0 && math.Abs(best.Duration-dur) > 4 {
			l.Note = fmt.Sprintf("재생 중인 영상이 원곡보다 %+.0f초 길어 싱크가 어긋날 수 있어요 — 싱크 버튼으로 맞추면 기억해 둡니다", dur-best.Duration)
		}
	}
	if l.Plain == "" && best.PlainLyrics != nil {
		l.Plain = strings.TrimSpace(*best.PlainLyrics)
	}
	// 한글·영어만 남김
	l.Synced = filterSynced(l.Synced)
	if !hasText(l.Synced) {
		l.Synced = nil
	}
	l.Plain = filterPlain(l.Plain)
	if len(l.Synced) == 0 && l.Plain == "" {
		logf("가사 [%s - %s] → LRCLIB #%d 은 한국어·영어 가사가 아님", song.Artist, song.Title, best.ID)
		return nil
	}
	logf("가사 [%s - %s] → LRCLIB #%d %s - %s (%.0fs / 영상 %.0fs, synced=%v)", song.Artist, song.Title, best.ID, best.ArtistName, best.TrackName, best.Duration, dur, len(l.Synced) > 0)
	return l
}

// 원곡 길이(싱크 가사 기준) — 유튜브 영상 고를 때 길이가 같은 것을 우선
func referenceDuration(song Song) float64 {
	it := lrclibBest(song, 0)
	if it == nil || it.SyncedLyrics == nil || strings.TrimSpace(*it.SyncedLyrics) == "" {
		return 0
	}
	return it.Duration
}

func lyricsFromMelon(song Song) *Lyrics {
	if song.SongID == "" {
		return nil
	}
	page, err := fetchPage("https://www.melon.com/song/detail.htm?songId="+url.QueryEscape(song.SongID), "https://www.melon.com/chart/index.htm")
	if err != nil {
		logf("melon lyrics error: %v", err)
		return nil
	}
	m := reMelonLyr.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	s := reComment.ReplaceAllString(m[1], "")
	s = reBr.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	var lines []string
	for _, ln := range strings.Split(s, "\n") {
		lines = append(lines, strings.TrimSpace(ln))
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if text == "" {
		return nil
	}
	logf("가사 [%s - %s] → 멜론", song.Artist, song.Title)
	text = filterPlain(text)
	if text == "" {
		return nil
	}
	return &Lyrics{Plain: text, Source: "멜론"}
}

func getLyrics(song Song, dur float64) (*Lyrics, error) {
	key := fmt.Sprintf("%s - %s|%d", song.Artist, song.Title, int(math.Round(dur)))
	lyricsMu.Lock()
	if e, ok := lyricsCache[key]; ok && (e.err == nil || time.Since(e.at) < 10*time.Minute) {
		lyricsMu.Unlock()
		return e.l, e.err
	}
	lyricsMu.Unlock()

	if l := lyricsFromDisk(key); l != nil { // 전에 찾은 가사 (인터넷 없어도 표시)
		lyricsMu.Lock()
		lyricsCache[key] = lyricsEntry{l: l, at: time.Now()}
		lyricsMu.Unlock()
		return l, nil
	}
	if f := os.Getenv("KCP_TEST_LYRICS"); f != "" { // 개발용 테스트 훅
		b, _ := os.ReadFile(f)
		return &Lyrics{Synced: parseLRC(string(b)), Plain: lrcToPlain(parseLRC(string(b))), Source: "TEST"}, nil
	}
	l := lyricsFromLRCLIB(song, dur)
	if l == nil {
		l = lyricsFromMelon(song)
	}
	var err error
	if l == nil {
		err = fmt.Errorf("이 곡은 한국어·영어 가사를 찾지 못했어요")
	} else {
		lyricsToDisk(key, l)
	}
	lyricsMu.Lock()
	lyricsCache[key] = lyricsEntry{l: l, at: time.Now(), err: err}
	lyricsMu.Unlock()
	return l, err
}
