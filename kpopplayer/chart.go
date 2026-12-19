package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Song struct {
	Rank     int    `json:"rank"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Image    string `json:"image"`
	Thumb    string `json:"thumb,omitempty"` // 원본 크기 썸네일 (큰 이미지 실패 시 대체)
	Album    string `json:"album,omitempty"`
	SongID   string `json:"songId,omitempty"`   // 멜론 곡 번호 (가사 조회용)
	ArtistID string `json:"artistId,omitempty"` // 멜론 아티스트 번호 (아티스트 페이지로)
	AlbumID  string `json:"albumId,omitempty"`  // 멜론 앨범 번호 (앨범 페이지로)
	Change   string `json:"chg,omitempty"`      // 순위 변화: up:3 · down:2 · new · same
	// 내 음악(이 기기의 파일)을 리스트에 담은 곡: 파일 경로만 기억
	Local string  `json:"local,omitempty"`
	Dur   float64 `json:"dur,omitempty"`
	Tx    bool    `json:"tx,omitempty"`
	Art   bool    `json:"art,omitempty"`
	// 유튜브 영상을 그대로 곡으로 (TubeDeck 에서 넘긴 것 · 검색창에 넣은 유튜브 주소): 검색 없이 이 영상.
	// From·To 가 있으면 그 구간(챕터)만 — PC 엔진이 잘라서 줌 (/api/seg). To 0 = 영상 끝까지
	Vid  string  `json:"vid,omitempty"`
	From float64 `json:"from,omitempty"`
	To   float64 `json:"to,omitempty"`
	// 영상 전체 곡 안의 곡 구간 (곡 목록·다음/이전 곡) — marks.go
	Marks []Mark `json:"marks,omitempty"`
}

type Chart struct {
	mu      sync.RWMutex
	Songs   []Song
	Source  string
	Basis   string // 차트 기준 시각 (사이트 표기)
	Fetched time.Time
	Err     string
}

var chart Chart

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	reTag     = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpace   = regexp.MustCompile(`\s+`)
	reAnchor  = regexp.MustCompile(`(?s)<a\b[^>]*>(.*?)</a>`)
	reImgSrc  = regexp.MustCompile(`<img\b[^>]*\bsrc="([^"]+)"`)
	reMelonR1 = regexp.MustCompile(`(?s)class="ellipsis rank01"(.*?)</div>`)
	reMelonR2 = regexp.MustCompile(`(?s)class="ellipsis rank02"(.*?)(?:<span class="checkEllipsis"|</div>)`)
	reMelonY  = regexp.MustCompile(`<span class="year">\s*([0-9.]+)\s*</span>`)
	reMelonH  = regexp.MustCompile(`<span class="hour">\s*([0-9:]+)\s*</span>`)
	reResize  = regexp.MustCompile(`/resize/\d+`)
	reSongNo  = regexp.MustCompile(`data-song-no="(\d+)"`)
	reMelonR3 = regexp.MustCompile(`(?s)class="ellipsis rank03"(.*?)</div>`)
	reBugsAl  = regexp.MustCompile(`(?s)<a[^>]*class="album"[^>]*>(.*?)</a>`)
	reBugsT   = regexp.MustCompile(`(?s)<p class="title"[^>]*>(.*?)</p>`)
	reBugsA   = regexp.MustCompile(`(?s)<p class="artist"[^>]*>(.*?)</p>`)
	reBugsImg = regexp.MustCompile(`/album/images/\d+/`)
)

func cleanText(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ") // &nbsp;
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// 앵커들의 텍스트를 ", "로 연결 (여러 아티스트)
func anchorsText(seg string) string {
	var out []string
	seen := map[string]bool{}
	for _, m := range reAnchor.FindAllStringSubmatch(seg, -1) {
		t := cleanText(m[1])
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return cleanText(seg)
	}
	return strings.Join(out, ", ")
}

func fetchPage(url, referer string) (string, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return string(b), err
}

func parseMelon(page string) ([]Song, string) {
	var songs []Song
	// 각 행은 <tr class="lst50" ...> / <tr class="lst100" ...>
	idx := regexp.MustCompile(`<tr[^>]*class="lst(?:50|100)"`).FindAllStringIndex(page, -1)
	for i, loc := range idx {
		end := len(page)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		row := page[loc[0]:end]
		m1 := reMelonR1.FindStringSubmatch(row)
		m2 := reMelonR2.FindStringSubmatch(row)
		if m1 == nil || m2 == nil {
			continue
		}
		s := Song{Rank: len(songs) + 1, Title: anchorsText(m1[1]), Artist: anchorsText(m2[1])}
		s.ArtistID = firstMatch(reArtistIDAny, m2[1])
		s.AlbumID = firstMatch(reAlbumIDAny, row)
		if im := reImgSrc.FindStringSubmatch(row); im != nil {
			s.Thumb = html.UnescapeString(im[1])
			s.Image = reResize.ReplaceAllString(s.Thumb, "/resize/500")
		}
		if m3 := reMelonR3.FindStringSubmatch(row); m3 != nil {
			s.Album = anchorsText(m3[1])
		}
		if sn := reSongNo.FindStringSubmatch(row); sn != nil {
			s.SongID = sn[1]
		}
		s.Change = melonChange(row)
		if s.Title != "" {
			songs = append(songs, s)
		}
	}
	basis := ""
	if y := reMelonY.FindStringSubmatch(page); y != nil {
		basis = y[1]
		if h := reMelonH.FindStringSubmatch(page); h != nil {
			basis += " " + h[1]
		}
	}
	return songs, basis
}

func parseBugs(page string) []Song {
	var songs []Song
	idx := regexp.MustCompile(`<tr[^>]*rowType="track"`).FindAllStringIndex(page, -1)
	for i, loc := range idx {
		end := len(page)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		row := page[loc[0]:end]
		mt := reBugsT.FindStringSubmatch(row)
		ma := reBugsA.FindStringSubmatch(row)
		if mt == nil || ma == nil {
			continue
		}
		s := Song{Rank: len(songs) + 1, Title: anchorsText(mt[1]), Artist: anchorsText(ma[1])}
		if im := reImgSrc.FindStringSubmatch(row); im != nil {
			s.Thumb = html.UnescapeString(im[1])
			s.Image = reBugsImg.ReplaceAllString(s.Thumb, "/album/images/500/")
		}
		if al := reBugsAl.FindStringSubmatch(row); al != nil {
			s.Album = cleanText(al[1])
		}
		s.Change = bugsChange(row)
		if s.Title != "" {
			songs = append(songs, s)
		}
	}
	return songs
}

func refreshChart() {
	var songs []Song
	var source, basis string
	var errs []string

	melonPage := func() (string, error) {
		if f := os.Getenv("KCP_TEST_CHART"); f != "" { // 개발용 테스트 훅
			b, err := os.ReadFile(f)
			return string(b), err
		}
		return fetchPage("https://www.melon.com/chart/index.htm", "https://www.melon.com/")
	}
	if page, err := melonPage(); err == nil {
		songs, basis = parseMelon(page)
		source = "멜론 실시간 TOP 100"
		if len(songs) < 10 {
			errs = append(errs, fmt.Sprintf("멜론: 곡 목록을 읽지 못함(%d곡)", len(songs)))
			songs = nil
		}
	} else {
		errs = append(errs, "멜론: "+err.Error())
	}

	if len(songs) == 0 {
		if page, err := fetchPage("https://music.bugs.co.kr/chart/track/realtime/total", "https://music.bugs.co.kr/"); err == nil {
			songs = parseBugs(page)
			source = "벅스 실시간 차트"
			if len(songs) < 10 {
				errs = append(errs, fmt.Sprintf("벅스: 곡 목록을 읽지 못함(%d곡)", len(songs)))
				songs = nil
			}
		} else {
			errs = append(errs, "벅스: "+err.Error())
		}
	}

	chart.mu.Lock()
	defer chart.mu.Unlock()
	if len(songs) > 0 {
		chart.Songs, chart.Source, chart.Basis, chart.Fetched, chart.Err = songs, source, basis, time.Now(), ""
		logf("차트 갱신: %s %d곡 (%s)", source, len(songs), basis)
		go backgroundResolve()
	} else {
		chart.Err = strings.Join(errs, " / ")
		logf("차트 갱신 실패: %s", chart.Err)
	}
}

func chartLoop() {
	for {
		refreshChart()
		chart.mu.RLock()
		ok := len(chart.Songs) > 0
		chart.mu.RUnlock()
		wait := 30 * time.Minute
		if !ok {
			wait = 30 * time.Second
		}
		// 폰 + 모바일 데이터 + 안 쓰는 중이면 쓸 때까지 미룸 (설정)
		end := time.Now().Add(wait)
		for time.Now().Before(end) || chartShouldWait() {
			time.Sleep(5 * time.Second)
		}
	}
}
