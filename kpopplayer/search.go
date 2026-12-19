package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// ---------------- 유튜브에서 곡 찾기 ----------------

type Resolved struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	Duration float64 `json:"duration"`
	From     string  `json:"from"` // "music" = 유튜브 뮤직 노래 탭, "search" = 일반 검색
}

var (
	resolveMu    sync.Mutex
	resolveCache = map[string]*Resolved{}
	resolveLocks = map[string]*sync.Mutex{}
	reVideoID    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	reParen      = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
)

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// 원곡 음원이 아닌 영상(무대, 직캠, 커버, 반복 등)을 걸러내는 단어
var badWords = []string{
	"live", "라이브", "cover", "커버", "직캠", "fancam", "fan cam", "reaction", "리액션",
	"1시간", "1hour", "1 hour", "1 hr", "playlist", "플레이리스트", "instrumental", "inst.", "karaoke", "노래방",
	"sped up", "speed up", "slowed", "nightcore", "loop", "반복", "교차편집", "stage mix", "무대", "stage",
	"dance practice", "안무", "choreography", "relay dance", "릴레이", "teaser", "티저", "shorts", "#shorts", "해석",
	"뮤직뱅크", "music bank", "musicbank", "음악중심", "music core", "musiccore", "인기가요", "inkigayo",
	"엠카운트다운", "엠카", "m countdown", "mcountdown", "더쇼", "the show", "쇼챔피언", "show champion",
	"방송", "comeback", "컴백", "performance", "퍼포먼스", "full ver", "special clip", "behind", "비하인드",
	"concert", "콘서트", "festival", "페스티벌", "축제", "직캠", "radio", "라디오", "1theK", "killing voice", "킬링보이스",
}

var badChannels = []string{"kbs", "mbc", "sbs", "mnet", "arirang", "jtbc", "tvn", "the show", "studio choom", "dingo", "it's live", "1thek"}

func titleMatches(vTitle string, song Song) bool {
	core := norm(reParen.ReplaceAllString(song.Title, ""))
	if core == "" {
		core = norm(song.Title)
	}
	v := norm(vTitle)
	if core == "" || v == "" {
		return false
	}
	return strings.Contains(v, core) || (len([]rune(v)) >= 2 && strings.Contains(core, v))
}

func scoreCandidate(pos int, vTitle, channel string, dur float64, song Song, refDur float64) int {
	sc := 10 - pos
	lt := strings.ToLower(vTitle)
	lc := strings.ToLower(channel)
	lsong := strings.ToLower(song.Title + " " + song.Artist + " " + song.Album)
	if strings.HasSuffix(channel, " - Topic") {
		sc += 8
	}
	if titleMatches(vTitle, song) {
		sc += 4
	} else {
		sc -= 6
	}
	firstArtist := strings.Split(song.Artist, ",")[0]
	if a := norm(reParen.ReplaceAllString(firstArtist, "")); a != "" && (strings.Contains(norm(vTitle), a) || strings.Contains(norm(channel), a)) {
		sc += 2
	}
	if strings.Contains(lt, "official audio") || strings.Contains(lt, "audio") || strings.Contains(lt, "음원") {
		sc += 3
	}
	for _, w := range badWords {
		if strings.Contains(lt, strings.ToLower(w)) && !strings.Contains(lsong, strings.ToLower(w)) {
			sc -= 20
			break
		}
	}
	for _, c := range badChannels {
		if strings.Contains(lc, c) {
			sc -= 20
			break
		}
	}
	if dur > 0 && (dur < 80 || dur > 600) {
		sc -= 20
	}
	// 가사 영상은 대개 원곡 음원 그대로, 뮤직비디오는 인트로/연출이 붙는 경우가 많음
	if strings.Contains(lt, "lyric") || strings.Contains(lt, "가사") {
		sc += 2
	}
	if strings.Contains(lt, " mv") || strings.Contains(lt, "m/v") || strings.Contains(lt, "[mv]") || strings.Contains(lt, "music video") || strings.Contains(lt, "official video") {
		sc -= 2
	}
	if strings.Contains(lt, "special video") || strings.Contains(lt, "performance video") || strings.Contains(lt, "visualizer") || strings.Contains(lt, "remake") {
		if !strings.Contains(lsong, "remake") {
			sc -= 5
		}
	}
	// 싱크 가사의 원곡 길이와 같으면 크게 가산 (가사 진행이 정확히 맞음)
	if refDur > 0 && dur > 0 {
		d := dur - refDur
		if d < 0 {
			d = -d
		}
		switch {
		case d <= 2:
			sc += 9
		case d <= 5:
			sc += 3
		case d > 15:
			sc -= 5
		}
	}
	return sc
}

type candidate struct {
	ID, Channel, Title string
	Dur                float64
}

func runSearch(target string, limit int) ([]candidate, error) {
	if onAndroid {
		var out []candidate
		err := safeRun("검색", func() error { var e error; out, e = ytxSearch(target, limit); return e })
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := ytCmd(ctx, "--flat-playlist", "--playlist-end", strconv.Itoa(limit),
		"--print", "%(id)s\t%(channel,uploader,artist|)s\t%(duration|0)s\t%(title)s", target)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var res []candidate
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n") {
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 4 || !reVideoID.MatchString(parts[0]) {
			continue
		}
		dur, _ := strconv.ParseFloat(parts[2], 64)
		res = append(res, candidate{ID: parts[0], Channel: parts[1], Dur: dur, Title: parts[3]})
	}
	if len(res) == 0 && err != nil {
		return nil, fmt.Errorf("%v %s", err, lastLine(stderr.String()))
	}
	return res, nil
}

var musicSearchMisses atomic.Int32

func doResolve(song Song) (*Resolved, error) {
	refDur := referenceDuration(song)
	q := song.Artist + " " + reParen.ReplaceAllString(song.Title, "")
	if strings.TrimSpace(reParen.ReplaceAllString(song.Title, "")) == "" {
		q = song.Artist + " " + song.Title
	}

	// 1) 유튜브 뮤직 '노래' 탭: 공식 음원만 나오므로 가장 정확 (계속 결과가 없으면 건너뜀)
	if musicSearchMisses.Load() >= 3 {
		// 이번 실행에서는 사용 안 함
	} else if cs, err := runSearch("https://music.youtube.com/search?q="+url.QueryEscape(q)+"#songs", 6); err == nil {
		if len(cs) == 0 {
			if musicSearchMisses.Add(1) == 3 {
				logf("유튜브 뮤직 검색 결과가 계속 없어 일반 검색만 사용합니다")
			}
		} else {
			musicSearchMisses.Store(-1000)
		}
		var best *Resolved
		bestScore := -1 << 30
		for i, c := range cs {
			if !titleMatches(c.Title, song) {
				continue
			}
			sc := scoreCandidate(i, c.Title, c.Channel, c.Dur, song, refDur) + 10
			if sc > bestScore {
				bestScore = sc
				best = &Resolved{ID: c.ID, Title: c.Title, Channel: c.Channel, Duration: c.Dur, From: "music"}
			}
		}
		if best != nil && bestScore > 0 {
			return best, nil
		}
	} else {
		logf("music search failed: %v", err)
		musicSearchMisses.Add(1)
	}

	// 2) 일반 유튜브 검색 (무대/직캠 등은 점수로 걸러냄)
	cs, err := runSearch("ytsearch10:"+q, 10)
	if err != nil {
		return nil, fmt.Errorf("검색 실패: %v", err)
	}
	var best *Resolved
	bestScore := -1 << 30
	for i, c := range cs {
		sc := scoreCandidate(i, c.Title, c.Channel, c.Dur, song, refDur)
		if sc > bestScore {
			bestScore = sc
			best = &Resolved{ID: c.ID, Title: c.Title, Channel: c.Channel, Duration: c.Dur, From: "search"}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("검색 결과 없음")
	}
	return best, nil
}

func songKey(s Song) string {
	if s.Local != "" { // 파일 곡은 경로로 구별 (같은 곡의 유튜브 버전과 따로)
		return "L:" + strings.ToLower(s.Local)
	}
	if s.Vid != "" { // 유튜브 영상(챕터) 곡
		return "V:" + s.Vid + "@" + strconv.FormatFloat(s.From, 'f', 1, 64)
	}
	return s.Artist + " - " + s.Title
}

func cachedResolve(song Song) *Resolved {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	return resolveCache[songKey(song)]
}

func resolveSong(song Song) (*Resolved, error) {
	if song.Vid != "" && reVideoID.MatchString(song.Vid) { // 영상을 정해 둔 곡: 검색하지 않음
		d := song.Dur
		if song.To > song.From {
			d = song.To - song.From
		}
		return &Resolved{ID: song.Vid, Title: song.Title, Channel: song.Artist, Duration: d, From: "video"}, nil
	}
	key := songKey(song)
	if r := cachedResolve(song); r != nil {
		return r, nil
	}
	resolveMu.Lock()
	l, ok := resolveLocks[key]
	if !ok {
		l = &sync.Mutex{}
		resolveLocks[key] = l
	}
	resolveMu.Unlock()

	l.Lock() // 같은 곡을 동시에 두 번 검색하지 않음
	defer l.Unlock()
	if r := cachedResolve(song); r != nil {
		return r, nil
	}
	start := time.Now()
	best, err := doResolve(song)
	if err != nil {
		logf("검색 실패 [%s]: %v", key, err)
		return nil, err
	}
	logf("검색 [%s] → %s (%s / %s, %s, %.0fs) %.1fs", key, best.ID, best.Title, best.Channel, best.From, best.Duration, time.Since(start).Seconds())
	resolveMu.Lock()
	resolveCache[key] = best
	resolveMu.Unlock()
	saveResolveCache()
	return best, nil
}

// 검색 결과를 파일에 저장해 다음 실행 때 바로 재생
func resolveCachePath() string { return filepath.Join(appDir, "resolve-cache-v3.json") }

func loadResolveCache() {
	b, err := os.ReadFile(resolveCachePath())
	if err != nil {
		return
	}
	m := map[string]*Resolved{}
	if json.Unmarshal(b, &m) == nil {
		resolveMu.Lock()
		resolveCache = m
		resolveMu.Unlock()
	}
}

var saveMu sync.Mutex

func saveResolveCache() {
	saveMu.Lock()
	defer saveMu.Unlock()
	resolveMu.Lock()
	b, err := json.Marshal(resolveCache)
	resolveMu.Unlock()
	if err == nil {
		tmp := resolveCachePath() + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			os.Rename(tmp, resolveCachePath())
		}
	}
}

// 차트 곡들을 뒤에서 조용히 미리 검색 (동시에 2개까지)
var bgRunning atomic.Bool

func backgroundResolve() {
	if !bgRunning.CompareAndSwap(false, true) {
		return
	}
	defer bgRunning.Store(false)
	for {
		tools.mu.RLock()
		ready, failed := tools.Ready, tools.Err != ""
		tools.mu.RUnlock()
		if failed {
			return
		}
		if ready {
			break
		}
		time.Sleep(time.Second)
	}
	if cellSkipChartPre() { // 폰 + 모바일 데이터: 누를 때 찾음 (Wi-Fi에 붙으면 다시 시작)
		logf("모바일 데이터: 차트 곡 미리 준비는 Wi-Fi에서")
		return
	}
	chart.mu.RLock()
	songs := append([]Song(nil), chart.Songs...)
	chart.mu.RUnlock()
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, s := range songs {
		if cellSkipChartPre() { // 하는 중에 모바일 데이터로 바뀌면 멈춤
			break
		}
		top := i < 8 // 상위 곡은 오디오까지 미리 받아 둠 → 클릭하면 바로 재생
		if r := cachedResolve(s); r != nil {
			if top {
				startAudio(r.ID)
			}
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(s Song, top bool) {
			defer wg.Done()
			defer func() { <-sem }()
			if top {
				prefetchSong(s)
			} else {
				resolveSong(s)
			}
		}(s, top)
	}
	wg.Wait()
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
