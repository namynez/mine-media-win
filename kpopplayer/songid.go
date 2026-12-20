package main

// 영상 속 곡 중 제목 없는 곡('곡 N')의 이름을 가사로 찾기 — PC 전용, MineMedia AI 도우미(Whisper) 가 있을 때만
//  1) 곡 가운데쯤 28초를 AI 도우미가 받아 적음 (/job transcribe, 그래픽카드)
//  2) 받아 적은 줄로 멜론 가사 검색 + 유튜브 '음악' 칸 곡(있으면) → 후보
//  3) 후보마다 전체 가사를 받아 받아 적은 글과 얼마나 겹치는지(3글자 조각) → 확실할 때만 "제목 - 가수"
//     (틀린 제목보다 빈칸이 나음: 애매하면 '곡 N' 그대로)
//  · 받아 적기 모델이 이미 있으면 곡 사이 분석이 끝난 뒤 저절로, 없으면 화면의 [AI로 곡 이름 찾기] 로 (처음에 모델 약 3GB)
//  · AI 도우미가 없는 PC·폰은 하지 않음 (aiAvail "none")
//  · 찾은 제목은 marks.json 에 → 리스트·동기화로 폰에도. 해 본 곡은 songid-tried.json 에 남겨 다시 안 함
// GET  /api/songid?id=  → {avail, state, done, total, found}
// POST /api/songid?id=  → 지금 찾기 시작 (모델이 없으면 AI 도우미가 받으면서)

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func mmAIBase() string {
	if u := os.Getenv("MM_AI_URL"); u != "" { // 시험용
		return u
	}
	return "http://127.0.0.1:37891"
}

func mmAIDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "MineMedia", "ai")
}

func mcpExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "..", "MineMediaMCP.exe")
}

// "none": AI 도우미 없음 · "model": 받아 적기 모델을 아직 안 받음 · "ready"
func aiAvail() string {
	if v := os.Getenv("MM_AI_TEST"); v != "" {
		return v
	}
	if onAndroid || runtime.GOOS != "windows" {
		return "none"
	}
	var st struct{ State string }
	if b, err := os.ReadFile(filepath.Join(mmAIDir(), "setup-state.json")); err != nil || json.Unmarshal(b, &st) != nil || st.State != "ready" {
		return "none"
	}
	if !fileExists(mcpExe()) {
		return "none"
	}
	var d struct{ Done []string }
	if b, err := os.ReadFile(filepath.Join(mmAIDir(), "prefetch-done.json")); err == nil {
		json.Unmarshal(b, &d)
	}
	for _, n := range d.Done {
		if n == "whisper" {
			return "ready"
		}
	}
	return "model"
}

var aiHTTP = &http.Client{Timeout: 20 * time.Second}

func aiUp() bool {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(mmAIBase() + "/status")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// 꺼져 있으면 MineMediaMCP.exe --ai-serve 로 켬 (트레이·TubeDeck 과 같은 길)
func aiEnsureUp() error {
	if aiUp() {
		return nil
	}
	exe := mcpExe()
	if !fileExists(exe) {
		return errors.New("MineMedia AI 가 설치되어 있지 않아요")
	}
	if err := launchDetached(exe, "--ai-serve"); err != nil {
		return err
	}
	for i := 0; i < 90; i++ {
		time.Sleep(time.Second)
		if aiUp() {
			return nil
		}
	}
	return errors.New("AI 도우미가 켜지지 않았어요")
}

// 받아 적기 (AI 도우미 transcribe 일감) → 줄들
func aiTranscribe(ctx context.Context, src string, from, to float64) ([]string, error) {
	b, _ := json.Marshal(map[string]any{"kind": "transcribe", "args": map[string]any{"src": src, "start": from, "end": to}})
	resp, err := aiHTTP.Post(mmAIBase()+"/job", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var r struct{ ID, Error string }
	json.NewDecoder(resp.Body).Decode(&r)
	resp.Body.Close()
	if r.ID == "" {
		return nil, errors.New("AI 일감을 맡기지 못했어요: " + r.Error)
	}
	for {
		select {
		case <-ctx.Done():
			cb, _ := json.Marshal(map[string]any{"id": r.ID}) // 멈춤: AI 도우미 쪽 받아 적기도 끔
			if cr, err := aiHTTP.Post(mmAIBase()+"/job/cancel", "application/json", bytes.NewReader(cb)); err == nil {
				cr.Body.Close()
			}
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
		resp, err := aiHTTP.Get(mmAIBase() + "/job?id=" + url.QueryEscape(r.ID))
		if err != nil {
			return nil, err
		}
		var j struct {
			State, Error string
			Result       struct {
				Segments []struct{ Text string }
			}
		}
		json.NewDecoder(resp.Body).Decode(&j)
		resp.Body.Close()
		switch j.State {
		case "done":
			var out []string
			for _, s := range j.Result.Segments {
				if t := strings.TrimSpace(s.Text); t != "" {
					out = append(out, t)
				}
			}
			return out, nil
		case "error", "cancelled", "":
			return nil, errors.New("받아 적기 실패: " + j.Error)
		}
	}
}

// ---- 멜론 가사 검색 ----
var (
	reLyItem   = regexp.MustCompile(`(?s)<dl class="cntt_lyric">(.*?)</dl>`)
	reLySongNo = regexp.MustCompile(`data-song-no="(\d+)"`)
	reLyTitle  = regexp.MustCompile(`(?s)<span class="odd_span">(.*?)</span>`)
	reLyArtist = regexp.MustCompile(`(?s)class="atist">\s*<a[^>]*>(.*?)</a>`)
	reTags     = regexp.MustCompile(`<[^>]+>`)
)

func melonLyricSearch(q string) []Song {
	page, err := melonGet("/search/lyric/index.htm?" + url.Values{"q": {q}, "section": {""}, "searchGnbYn": {"Y"}, "kkoSpl": {"N"}, "kkoDpType": {""}}.Encode())
	if err != nil {
		return nil
	}
	var out []Song
	for _, m := range reLyItem.FindAllStringSubmatch(page, 6) {
		no, t := reLySongNo.FindStringSubmatch(m[1]), reLyTitle.FindStringSubmatch(m[1])
		if no == nil || t == nil {
			continue
		}
		s := Song{SongID: no[1], Title: strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(t[1], "")))}
		if a := reLyArtist.FindStringSubmatch(m[1]); a != nil {
			s.Artist = strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(a[1], "")))
		}
		out = append(out, s)
	}
	return out
}

// 받아 적은 글의 3글자 조각 중 가사에 있는 비율 (띄어쓰기·문장부호 무시)
func lyricOverlap(heard, lyrics string) float64 {
	g := func(s string) map[string]bool {
		r := []rune(norm(s))
		m := map[string]bool{}
		for i := 0; i+3 <= len(r); i++ {
			m[string(r[i:i+3])] = true
		}
		return m
	}
	h, l := g(heard), g(lyrics)
	if len(h) == 0 {
		return 0
	}
	n := 0
	for k := range h {
		if l[k] {
			n++
		}
	}
	return float64(n) / float64(len(h))
}

func inChart(s Song) bool {
	chart.mu.RLock()
	defer chart.mu.RUnlock()
	t, a := norm(s.Title), norm(s.Artist)
	for _, c := range chart.Songs {
		if norm(c.Title) == t && (a == "" || strings.Contains(norm(c.Artist), a) || strings.Contains(a, norm(c.Artist))) {
			return true
		}
	}
	return false
}

// 제목 꼬리 떼기: (Feat. …)·(Prod. …)·(Album Version (Explicit))·(Remastered)·[From "…"] 같은 것 (2026-12-19 사용자: "노래 제목만")
var reTitleTail = regexp.MustCompile(`(?i)\s*[\(\[](?:[^()\[\]]|\([^()]*\))*?\b(?:feat|ft\.|prod|with |explicit|clean|remaster|album version|radio edit|single version|bonus|from )(?:[^()\[\]]|\([^()]*\))*[\)\]]`)

func cleanTitle(t string) string {
	for i := 0; i < 3; i++ {
		n := reTitleTail.ReplaceAllString(t, "")
		if n == t {
			break
		}
		t = n
	}
	return strings.TrimSpace(t)
}

// 받아 적은 두 군데(곡의 35%·70%) → 제목 (확실하지 않으면 "")
//
//	· 후보: 멜론 가사 검색(군데마다 줄 2개) + 유튜브 뮤직 검색(가장 긴 줄) + 유튜브 '음악' 칸
//	· 후보마다 전체 가사와 겹침: 두 군데 모두 글이 있으면 둘 다 0.2 넘어야, 합친 겹침 ≥0.4, (+차트·음악 칸·여러 줄에서 걸림) ≥0.55
//	· 같은 제목(가수만 다른 것)은 한 후보로 봄. 다른 제목의 2등과 0.08 안이면 애매 → ""
//
// 같은 노래의 다른 판(Cover Ver.·Live·MR·Inst 등)을 한 곡으로: 괄호 속을 다 빼고 비교
// (12-20 '모르시나요' 와 '모르시나요 (Cover Ver.)' 가 0.92 로 같아 '1·2등이 비슷함'으로 못 찾던 것)
func songBaseKey(t string) string {
	b := norm(reParen.ReplaceAllString(t, ""))
	if b == "" {
		return norm(t)
	}
	return b
}

// 설명란의 '제목 – 가수' 줄 (번호 없는 목록도) → 후보
var reDashSong = regexp.MustCompile(`^\s*(?:\d{1,3}[.)]\s*)?(.{1,40}?)\s+[-–—]\s+(.{1,30})\s*$`)

func descSongs(desc string) []Song {
	var out []Song
	for _, ln := range strings.Split(desc, "\n") {
		if strings.Contains(ln, "http") || strings.HasPrefix(strings.TrimSpace(ln), "#") {
			continue
		}
		if m := reDashSong.FindStringSubmatch(ln); m != nil {
			out = append(out, Song{Title: strings.TrimSpace(m[1]), Artist: strings.TrimSpace(m[2])})
			if len(out) >= 200 {
				break
			}
		}
	}
	return out
}

// Whisper 가 음악에서 자주 지어내는 말 (방송 자막 끝말 등) — 가사가 아니므로 뺌
var reWhisperJunk = regexp.MustCompile(`자막|구독|시청해 ?주셔서|좋아요|알림 ?설정|광고|홈페이지|플러스친구|MBC|KBS|SBS|뉴스|다음 영상|감사합니다\.?$`)

func identifySong(wins [][]string, in ytInfo) (string, float64) {
	var heardAll []string
	var texts []string
	for wi, w := range wins {
		var keep []string
		for _, ln := range w {
			if !reWhisperJunk.MatchString(ln) {
				keep = append(keep, ln)
			}
		}
		w = keep
		wins[wi] = keep
		t := strings.Join(w, " ")
		texts = append(texts, t)
		heardAll = append(heardAll, w...)
	}
	heard := strings.Join(heardAll, " ")
	if len([]rune(norm(heard))) < 12 { // 연주곡·말소리 조금
		return "", 0
	}
	type cand struct {
		s         Song
		hits      int
		fromMusic bool
		raw, fin  float64
	}
	cs := map[string]*cand{}
	add := func(s Song, music bool) {
		s.Title = cleanTitle(s.Title)
		k := songBaseKey(s.Title) // 제목만 (가수가 달라도, 커버·라이브 판도 같은 곡으로)
		if k == "" {
			return
		}
		if c, ok := cs[k]; ok {
			c.hits++
			c.fromMusic = c.fromMusic || music
			if (c.s.SongID == "" && s.SongID != "") || (strings.ContainsAny(c.s.Title, "([") && !strings.ContainsAny(s.Title, "([")) { // 괄호 없는 원래 제목·멜론 곡을 대표로
				c.s = s
			}
			return
		}
		cs[k] = &cand{s: s, hits: 1, fromMusic: music}
	}
	for _, m := range in.Music {
		add(Song{Title: m.Title, Artist: m.Artist}, true)
	}
	for _, d := range descSongs(in.Desc) { // 설명란 곡 목록 (영상 주인이 적어 둔 것 → 음악 칸처럼 가산)
		add(d, true)
	}
	longest := ""
	for _, w := range wins {
		q := 0
		for _, ln := range w {
			if len([]rune(norm(ln))) < 6 {
				continue
			}
			if len([]rune(ln)) > len([]rune(longest)) {
				longest = ln
			}
			r := []rune(strings.TrimSpace(ln))
			if len(r) > 30 {
				r = r[:30]
			}
			for _, s := range melonLyricSearch(string(r)) {
				add(s, false)
			}
			if q++; q >= 2 {
				break
			}
		}
	}
	if longest != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if ys, err := ytxMusicSearch(ctx, longest, 3); err == nil {
			for _, y := range ys {
				add(Song{Title: y.Title, Artist: strings.TrimSuffix(y.Channel, " - Topic")}, false)
			}
		}
		cancel()
	}
	var list []*cand
	for _, c := range cs {
		list = append(list, c)
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].hits > list[b].hits })
	if len(list) > 12 {
		list = list[:12]
	}
	for _, c := range list {
		l, err := getLyrics(c.s, 0)
		if err != nil || l == nil {
			continue
		}
		text := l.Plain
		if text == "" {
			for _, x := range l.Synced {
				text += x.Text + " "
			}
		}
		// 글이 충분한 군데 중 두 군데까지는 모두, 세 군데 넘으면 절반 넘게 맞아야
		// (전에는 모두 → 간주·잘못 들은 한 군데가 맞는 곡을 버리게 함, 12-20)
		have, pass := 0, 0
		for _, t := range texts {
			if len([]rune(norm(t))) >= 15 {
				have++
				if lyricOverlap(t, text) >= 0.2 {
					pass++
				}
			}
		}
		ok := pass == have || (have >= 3 && pass*2 > have)
		c.raw = lyricOverlap(heard, text)
		if !ok {
			c.raw = math.Min(c.raw, 0.3)
		}
		bonus := 0.0
		if inChart(c.s) {
			bonus += 0.1
		}
		if c.fromMusic {
			bonus += 0.1
		}
		bonus += math.Min(0.1, 0.05*float64(c.hits-1))
		c.fin = c.raw + bonus
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].fin > list[b].fin })
	if len(list) == 0 || list[0].raw < 0.4 || list[0].fin < 0.55 {
		if len(list) > 0 {
			logf("곡 이름 찾기: 애매함 %.2f/%.2f %s (%s)", list[0].raw, list[0].fin, list[0].s.Title, heard)
		} else {
			hr := []rune(heard)
			if len(hr) > 80 {
				hr = hr[:80]
			}
			logf("곡 이름 찾기: 후보 없음 (들은 말: %s)", string(hr))
		}
		return "", 0
	}
	if len(list) > 1 && list[0].fin-list[1].fin < 0.08 {
		logf("곡 이름 찾기: 1·2등이 비슷함 %s %.2f / %s %.2f", list[0].s.Title, list[0].fin, list[1].s.Title, list[1].fin)
		return "", 0
	}
	return list[0].s.Title, list[0].fin
}

// ---- 일 순서 ----
type songIDView struct {
	Avail string  `json:"avail"`
	State string  `json:"state"` // idle | queued | running
	Done  int     `json:"done"`
	Total int     `json:"total"`
	Found int     `json:"found"`
	Cur   float64 `json:"cur"` // 지금 확인 중인 곡의 시작(초), 없으면 -1
	Msg   string  `json:"msg,omitempty"`
	ID    string  `json:"id,omitempty"`    // (/api/songid/status) 지금 하는 영상
	Title string  `json:"title,omitempty"` // 그 영상 제목
	Queue int     `json:"queue,omitempty"` // 뒤에 기다리는 영상 수
	Off   bool    `json:"off,omitempty"`   // 사용자가 멈춤 → 저절로 하지 않음 (단추로 다시)
}

var sid = struct {
	sync.Mutex
	queue   []string
	running string
	prog    songIDView
	tried   map[string][]float64
	cancel  context.CancelFunc
	off     int             // 0 모름(파일 읽기 전) 1 켜짐 2 멈춤
	retry   map[string]bool // "영상ID@시각": 사용자가 고른 곡 다시 찾기 → 다른 세 군데를 들음
	retryN  map[string]int  // 그 곡을 몇 번 다시 찾았나 → 누를 때마다 다른 세 군데
	prio    []sidReq        // 사용자가 고른 곡: 하던 일보다 먼저 (12-20 "개별 곡 다시 찾기를 누르면 그것부터 처리하고 다음 하던 거 계속")
}{}

type sidReq struct {
	id string
	t  float64
}

var errSidYield = errors.New("다른 영상의 다시 찾기 먼저")

// 다시 찾을 때 들을 곳 (누를 때마다 돌아가며, 처음 35%·70% 와도 다름)
var sidRetrySpots = [][]float64{{0.2, 0.5, 0.82}, {0.12, 0.42, 0.62}, {0.28, 0.56, 0.9}, {0.08, 0.46, 0.76}}

func sidRetryKey(id string, t float64) string {
	return id + "@" + strconv.FormatFloat(math.Round(t*10)/10, 'f', 1, 64)
}

// 곡 하나 다시 찾기 (12-20 사용자: "못 찾는 곡도 있는데 그 곡을 선택하고 다시 찾기를 할 수 있었으면")
// 그 곡의 '확인함' 표시를 지우고 일감에 넣음. 다시 할 때는 처음(35%·70%)과 다른 20%·50%·82% 세 군데를 들음
func songIDRetry(id string, t float64) error {
	m, ok := marksGet(id)
	if !ok {
		return errors.New("이 영상의 곡 구간이 없어요")
	}
	k := markAt(m, t)
	if k < 0 {
		return errors.New("그 곡을 찾지 못했어요")
	}
	if m[k].Title != "" && !m[k].AI {
		return errors.New("설명란·댓글에서 온 제목은 다시 찾지 않아요")
	}
	m = append([]Mark{}, m...)
	m[k].Chk, m[k].Title, m[k].AI = false, "", false
	marksPut(id, m)
	sid.Lock()
	if sid.retry == nil {
		sid.retry = map[string]bool{}
	}
	sid.retry[sidRetryKey(id, m[k].T)] = true
	sid.prio = append(sid.prio, sidReq{id, m[k].T})
	if sidOffLocked() {
		sid.off = 1
		os.Remove(sidOffPath())
	}
	// 하던 영상이 아니면 줄 맨 앞에 (하던 영상은 지금 곡이 끝나는 대로 이 곡부터)
	if sid.running != id {
		q := []string{id}
		for _, x := range sid.queue {
			if x != id {
				q = append(q, x)
			}
		}
		sid.queue = q
	}
	start := sid.running == ""
	sid.Unlock()
	if start {
		go sidWorker()
	}
	return nil
}

// 멈춤(12-20 사용자: "AI 가 계속 음악 분석을 하는 것 같은데 뭘 하는지 표시도 없고 중단도 안 된다"):
// 멈추면 지금 일을 끊고 줄도 비우고, 다시 켤 때까지(곡 목록의 [AI로 곡 이름 찾기]) 저절로 하지 않음. PC 를 다시 켜도 그대로
func sidOffPath() string { return filepath.Join(appDir, "songid-off") }

func sidOffLocked() bool {
	if sid.off == 0 {
		sid.off = 1
		if _, err := os.Stat(sidOffPath()); err == nil {
			sid.off = 2
		}
	}
	return sid.off == 2
}

func songIDStop() {
	sid.Lock()
	sid.off = 2
	os.WriteFile(sidOffPath(), []byte("off"), 0644)
	q := len(sid.queue)
	sid.queue = nil
	sid.prio = nil
	c, run := sid.cancel, sid.running
	sid.Unlock()
	if c != nil {
		c()
	}
	logf("곡 이름 찾기: 사용자가 멈춤 (하던 영상 %s, 기다리던 %d개)", run, q)
}

// 2.1.84~88 의 첫 AI(한 군데·가수까지)가 해 본 곡 기록 → 새 방식으로 다시: 그때 붙인 제목은 지우고 해 본 표시도 지움
// (설명란·댓글에서 온 제목은 그 기록에 없으므로 그대로)
func sidTriedPath() string { return filepath.Join(appDir, "songid-tried.json") }

func sidTriedLocked() map[string][]float64 {
	if sid.tried == nil {
		sid.tried = map[string][]float64{}
		if b, err := os.ReadFile(sidTriedPath()); err == nil {
			json.Unmarshal(b, &sid.tried)
		}
	}
	return sid.tried
}

func sidMigrate(id string) {
	sid.Lock()
	old := sidTriedLocked()[id]
	if len(old) > 0 {
		delete(sid.tried, id)
		if bb, err := json.Marshal(sid.tried); err == nil {
			os.WriteFile(sidTriedPath(), bb, 0644)
		}
	}
	sid.Unlock()
	if len(old) == 0 {
		return
	}
	m, ok := marksGet(id)
	if !ok {
		return
	}
	m = append([]Mark{}, m...)
	n := 0
	for i := range m {
		for _, t := range old {
			if math.Abs(m[i].T-t) < 0.5 && !m[i].AI {
				if m[i].Title != "" {
					n++
				}
				m[i].Title, m[i].Chk = "", false
			}
		}
	}
	marksPut(id, m)
	logf("곡 이름 찾기 %s: 예전 AI 결과 %d곡을 지우고 새로 확인", id, n)
}

// 아직 확인 안 한 곡(제목 없고 확인 표시 없음)의 시작 시각, 차례대로
func sidTodo(id string) []float64 {
	sidMigrate(id)
	m, ok := marksGet(id)
	if !ok || len(m) < 2 {
		return nil
	}
	var out []float64
	for _, x := range m {
		if x.Title == "" && !x.Chk {
			out = append(out, x.T)
		}
	}
	return out
}

func markAt(m []Mark, t float64) int {
	for i, x := range m {
		if math.Abs(x.T-t) < 0.5 {
			return i
		}
	}
	return -1
}

// 분석이 끝난 뒤: 모델이 있으면 저절로
func songIDKick(id string) {
	if aiAvail() != "ready" {
		return
	}
	sid.Lock()
	off := sidOffLocked()
	sid.Unlock()
	if off {
		return
	}
	songIDStart(id)
}

// 단추로 시작: 멈춤도 풂
func songIDStartUser(id string) bool {
	sid.Lock()
	if sidOffLocked() {
		sid.off = 1
		os.Remove(sidOffPath())
	}
	sid.Unlock()
	return songIDStart(id)
}

func songIDStart(id string) bool {
	if len(sidTodo(id)) == 0 {
		return false
	}
	sid.Lock()
	defer sid.Unlock()
	for _, q := range sid.queue {
		if q == id {
			return true
		}
	}
	sid.queue = append(sid.queue, id)
	if sid.running == "" {
		go sidWorker()
	}
	return true
}

func sidWorker() {
	for {
		sid.Lock()
		if len(sid.queue) == 0 {
			sid.running = ""
			sid.Unlock()
			return
		}
		id := sid.queue[0]
		sid.queue = sid.queue[1:]
		sid.running = id
		sid.prog = songIDView{State: "running", Cur: -1}
		ctx, cancel := context.WithCancel(context.Background())
		sid.cancel = cancel
		sid.Unlock()
		err := sidRun(ctx, id)
		cancel()
		sid.Lock()
		sid.cancel = nil
		if err == errSidYield { // 다른 영상의 '다시 찾기' 를 먼저 하고 이 영상은 이어서
			if len(sid.queue) > 0 {
				sid.queue = append([]string{sid.queue[0]}, append([]string{id}, sid.queue[1:]...)...)
			} else {
				sid.queue = []string{id}
			}
			sid.Unlock()
			continue
		}
		sid.Unlock()
		if ctx.Err() != nil {
			continue // 멈춤
		}
		if err != nil {
			logf("곡 이름 찾기 %s: %v", id, err)
			sid.Lock()
			sid.prog.Msg = err.Error()
			sid.Unlock()
		}
	}
}

func sidRun(ctx0 context.Context, id string) error {
	todo := sidTodo(id)
	if len(todo) == 0 {
		return nil
	}
	if err := aiEnsureUp(); err != nil {
		return err
	}
	j := startAudio(id)
	select {
	case <-j.done:
	case <-ctx0.Done():
		return ctx0.Err()
	case <-time.After(30 * time.Minute):
		return errors.New("소리를 받는 데 너무 오래 걸려요")
	}
	if j.err != nil {
		return j.err
	}
	ctx, cancel := context.WithTimeout(ctx0, 15*time.Second)
	in, _ := ytVideoInfoX(ctx, id)
	cancel()
	sid.Lock()
	sid.prog.ID, sid.prog.Title = id, in.Title
	sid.Unlock()
	dur := 0.0
	if b, err := os.ReadFile(silenceFile(id)); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil {
			dur = r.Dur
		}
	}
	sid.Lock()
	sid.prog.Total, sid.prog.Cur = len(todo), -1
	sid.Unlock()
	logf("곡 이름 찾기 %s: %d곡 차례로", id, len(todo))
	done := map[float64]bool{}
	next := func() (float64, bool, bool) { // (곡 시각, 사용자가 고른 곡, 남음)
		sid.Lock()
		defer sid.Unlock()
		for i, r := range sid.prio { // 사용자가 고른 곡이 먼저
			if r.id == id {
				sid.prio = append(sid.prio[:i:i], sid.prio[i+1:]...)
				return r.t, true, true
			}
		}
		for _, t := range todo {
			if !done[t] {
				return t, false, true
			}
		}
		return 0, false, false
	}
	n := 0
	for {
		if ctx0.Err() != nil {
			return ctx0.Err()
		}
		sid.Lock()
		other := false
		for _, r := range sid.prio {
			other = other || r.id != id
		}
		sid.Unlock()
		if other {
			return errSidYield
		}
		t0, user, okNext := next()
		if !okNext {
			break
		}
		done[t0] = true
		m, _ := marksGet(id)
		i := markAt(m, t0)
		if i < 0 || m[i].Title != "" || m[i].Chk {
			continue
		}
		end := dur
		if i+1 < len(m) {
			end = m[i+1].T
		}
		if end <= t0 {
			end = t0 + 180
		}
		sid.Lock()
		sid.prog.Cur = t0
		if user && !containsF(todo, t0) {
			sid.prog.Total++
		}
		sid.Unlock()
		name, err := sidListenFind(ctx0, j.path, in, t0, end, sidSpotsFor(id, t0, user))
		if err != nil {
			return err // AI 도우미 문제·멈춤: 이 곡부터 다음에 (확인 표시 안 함)
		}
		// 결과 넣기 (그사이 목록이 바뀌었을 수 있어 시각으로 다시 찾음)
		cur, ok := marksGet(id)
		k := markAt(cur, t0)
		if ok && k >= 0 && cur[k].Title == "" {
			cur = append([]Mark{}, cur...)
			cur[k].Chk = true
			if name != "" {
				cur[k].Title, cur[k].AI = name, true
				// 한 곡이 둘로 나뉘었던 것(옆 곡과 같은 제목): 하나로 합침
				switch {
				case k > 0 && norm(cur[k-1].Title) == norm(name):
					cur = append(cur[:k], cur[k+1:]...)
					logf("곡 이름 찾기 %s: %s 는 앞 곡과 같은 곡 → 합침", id, fmtClock(t0))
				case k+1 < len(cur) && norm(cur[k+1].Title) == norm(name):
					cur = append(cur[:k+1], cur[k+2:]...)
				}
				logf("곡 이름 찾기 %s: %s → %s", id, fmtClock(t0), name)
			} else {
				logf("곡 이름 찾기 %s: %s 못 찾음", id, fmtClock(t0))
			}
			marksPut(id, cur)
		}
		n++
		sid.Lock()
		sid.prog.Done = n
		if name != "" {
			sid.prog.Found++
		}
		sid.Unlock()
	}
	sid.Lock()
	sid.prog.Cur = -1
	sid.Unlock()
	return nil
}

func containsF(a []float64, x float64) bool {
	for _, v := range a {
		if math.Abs(v-x) < 0.5 {
			return true
		}
	}
	return false
}

// 들을 곳 묶음들 (차례로 해 보다가 찾으면 그만): 저절로는 35·70% → 다른 세 군데 → 또 다른 세 군데,
// 사용자가 고른 곡은 누를 때마다 다른 묶음부터 두 번
func sidSpotsFor(id string, t0 float64, user bool) [][]float64 {
	sid.Lock()
	defer sid.Unlock()
	key := sidRetryKey(id, t0)
	delete(sid.retry, key)
	if !user {
		return [][]float64{{0.35, 0.7}, sidRetrySpots[0], sidRetrySpots[1]}
	}
	if sid.retryN == nil {
		sid.retryN = map[string]int{}
	}
	r := sid.retryN[key]
	sid.retryN[key] = r + 2
	return [][]float64{sidRetrySpots[r%len(sidRetrySpots)], sidRetrySpots[(r+1)%len(sidRetrySpots)]}
}

// 한 곡: 묶음마다 받아 적고 (그 묶음만으로, 지금까지 들은 것 모두로) 찾아봄 — 찾으면 그만
// (12-20 사용자: "왜 처음 찾을 때 반복적으로 시도해서 찾기를 안 하는지")
func sidListenFind(ctx context.Context, src string, in ytInfo, t0, end float64, sets [][]float64) (string, error) {
	L := end - t0
	if L < 40 { // 너무 짧은 건(인트로 등) 확인만
		return "", nil
	}
	var all [][]string
	for si, fs := range sets {
		if si > 0 && L < 70 {
			break
		}
		var wins [][]string
		for fi, f := range fs {
			if fi > 0 && L < 70 {
				break
			}
			a := t0 + math.Max(8, L*f-12)
			b := math.Min(a+25, end-2)
			c2, cancel2 := context.WithTimeout(ctx, 10*time.Minute)
			lines, err := aiTranscribe(c2, src, a, b)
			cancel2()
			if err != nil {
				return "", err
			}
			wins = append(wins, lines)
		}
		all = append(all, wins...)
		if name, _ := identifySong(wins, in); name != "" {
			return name, nil
		}
		if si > 0 {
			if name, _ := identifySong(all, in); name != "" {
				return name, nil
			}
		}
	}
	return "", nil
}

func fmtClock(t float64) string {
	s := int(t)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func registerSongID(mux *http.ServeMux) {
	mux.HandleFunc("/api/songid", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		av := aiAvail()
		if r.Method == http.MethodPost {
			if av == "none" {
				jsonErr(w, 409, "이 PC 에는 MineMedia AI 가 없어요")
				return
			}
			if !songIDStartUser(id) {
				jsonErr(w, 409, "찾을 곡이 없어요 (모두 해 봤어요)")
				return
			}
		}
		v := songIDView{Avail: av, State: "idle"}
		sid.Lock()
		switch {
		case sid.running == id:
			v = sid.prog
			v.Avail = av
		default:
			for _, q := range sid.queue {
				if q == id {
					v.State = "queued"
				}
			}
		}
		sid.Unlock()
		if v.State == "idle" && av != "none" {
			v.Total = len(sidTodo(id)) // 아직 해 볼 수 있는 곡 수
		}
		sid.Lock()
		v.Off = sidOffLocked()
		sid.Unlock()
		writeJSON(w, v)
	})
	// 곡 하나 다시 찾기: POST /api/songid/retry?id=&t=
	mux.HandleFunc("/api/songid/retry", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		t, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
		if r.Method != http.MethodPost || !reVideoID.MatchString(id) || err != nil {
			http.Error(w, "bad", 400)
			return
		}
		if aiAvail() == "none" {
			jsonErr(w, 409, "이 PC 에는 MineMedia AI 가 없어요")
			return
		}
		if err := songIDRetry(id, t); err != nil {
			jsonErr(w, 409, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	// 지금 무엇을 하는지 (MineMusic 화면 위·트레이 AI 작은 창) → {state idle|running, id, title, done, total, found, cur, queue, off}
	mux.HandleFunc("/api/songid/status", func(w http.ResponseWriter, r *http.Request) {
		sid.Lock()
		v := songIDView{State: "idle", Cur: -1}
		if sid.running != "" {
			v = sid.prog
			v.State = "running"
		}
		v.Queue = len(sid.queue)
		v.Off = sidOffLocked()
		sid.Unlock()
		writeJSON(w, v)
	})
	// 설정 'AI 로 곡 이름 저절로 찾기' (MineMusic 설정 · TubeDeck 영상 메뉴): POST {"on":bool} — 끄면 멈추기와 같음
	mux.HandleFunc("/api/songid/auto", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ On bool }
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		if b.On {
			sid.Lock()
			sid.off = 1
			os.Remove(sidOffPath())
			sid.Unlock()
			logf("곡 이름 찾기: 저절로 찾기 켬")
		} else {
			songIDStop()
		}
		writeJSON(w, map[string]any{"off": !b.On})
	})
	// 멈추기: 지금 일을 끊고 줄을 비움, 다시 켤 때까지 저절로 하지 않음
	mux.HandleFunc("/api/songid/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", 405)
			return
		}
		songIDStop()
		writeJSON(w, map[string]any{"ok": true})
	})
}
