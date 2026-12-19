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

// 받아 적은 줄들 → "제목 - 가수" (확실하지 않으면 "")
// 가사가 같은 다른 가수 곡(리메이크·커버)이 함께 걸리면: 차트에 있는 쪽 → 유튜브 '음악' 칸 가수 → 영상 제목·설명란에 나오는 가수
// 순으로 하나를 고르고, 그래도 못 고르면 가수 없이 제목만
func identifySong(lines []string, in ytInfo) (string, float64) {
	music := in.Music
	heard := strings.Join(lines, " ")
	if len([]rune(norm(heard))) < 12 { // 연주곡·말소리 조금
		return "", 0
	}
	type cand struct {
		s           Song
		hits        int
		fromMusic   bool
		score, best float64
	}
	cs := map[string]*cand{}
	add := func(s Song, music bool) {
		k := norm(s.Title) + "|" + norm(s.Artist)
		if c, ok := cs[k]; ok {
			c.hits++
			c.fromMusic = c.fromMusic || music
			return
		}
		cs[k] = &cand{s: s, hits: 1, fromMusic: music}
	}
	for _, m := range music {
		add(Song{Title: m.Title, Artist: m.Artist}, true)
	}
	q := 0
	for _, ln := range lines {
		r := []rune(strings.TrimSpace(ln))
		if len([]rune(norm(ln))) < 6 {
			continue
		}
		if len(r) > 30 {
			r = r[:30]
		}
		for _, s := range melonLyricSearch(string(r)) {
			add(s, false)
		}
		if q++; q >= 3 {
			break
		}
	}
	var list []*cand
	for _, c := range cs {
		list = append(list, c)
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].hits > list[b].hits })
	if len(list) > 10 {
		list = list[:10]
	}
	var best *cand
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
		raw := lyricOverlap(heard, text)
		bonus := 0.0
		if inChart(c.s) {
			bonus += 0.1
		}
		if c.fromMusic {
			bonus += 0.1
		}
		bonus += math.Min(0.1, 0.05*float64(c.hits-1))
		c.score, c.best = raw, raw+bonus
		if best == nil || c.best > best.best {
			best = c
		}
	}
	if best == nil || best.score < 0.35 || best.best < 0.55 {
		if best != nil {
			logf("곡 이름 찾기: 애매함 %.2f/%.2f %s - %s (%s)", best.score, best.best, best.s.Title, best.s.Artist, heard)
		}
		return "", 0
	}
	// 가사가 거의 같은(점수 차 0.08 안) 다른 가수 후보
	var same []*cand
	for _, c := range list {
		if c.score > 0 && best.score-c.score < 0.08 && norm(c.s.Artist) != norm(best.s.Artist) {
			same = append(same, c)
		}
	}
	pick := best
	if len(same) > 0 {
		all := append([]*cand{best}, same...)
		ctxText := norm(in.Title + " " + in.Desc)
		tests := []func(c *cand) bool{
			func(c *cand) bool { return inChart(c.s) },
			func(c *cand) bool { return c.fromMusic },
			func(c *cand) bool { a := norm(c.s.Artist); return len([]rune(a)) >= 2 && strings.Contains(ctxText, a) },
		}
		pick = nil
		for _, ok := range tests {
			var hit []*cand
			for _, c := range all {
				if ok(c) {
					hit = append(hit, c)
				}
			}
			if len(hit) == 1 {
				pick = hit[0]
				break
			}
		}
		if pick == nil { // 가수를 못 고름: 제목만 (제목도 다르면 애매함)
			for _, c := range same {
				if norm(c.s.Title) != norm(best.s.Title) {
					logf("곡 이름 찾기: 가사가 같은 다른 곡 %s / %s", best.s.Title, c.s.Title)
					return "", 0
				}
			}
			logf("곡 이름 찾기: 가수 여럿 (%s) → 제목만", best.s.Title)
			return best.s.Title, best.best
		}
	}
	name := pick.s.Title
	if pick.s.Artist != "" {
		name += " - " + pick.s.Artist
	}
	return name, pick.best
}

// ---- 일 순서 ----
type songIDView struct {
	Avail string `json:"avail"`
	State string `json:"state"` // idle | queued | running
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Found int    `json:"found"`
	Msg   string `json:"msg,omitempty"`
}

var sid = struct {
	sync.Mutex
	queue   []string
	running string
	prog    songIDView
	tried   map[string][]float64
}{}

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

func sidWasTried(id string, t float64) bool {
	for _, x := range sidTriedLocked()[id] {
		if math.Abs(x-t) < 0.5 {
			return true
		}
	}
	return false
}

// 아직 안 해 본 제목 없는 곡들
func sidTodo(id string) []int {
	m, ok := marksGet(id)
	if !ok || len(m) < 2 {
		return nil
	}
	sid.Lock()
	defer sid.Unlock()
	var out []int
	for i, x := range m {
		if x.Title == "" && !sidWasTried(id, x.T) {
			out = append(out, i)
		}
	}
	return out
}

// 분석이 끝난 뒤: 모델이 있으면 저절로
func songIDKick(id string) {
	if aiAvail() != "ready" {
		return
	}
	songIDStart(id)
}

func songIDStart(id string) bool {
	if len(sidTodo(id)) == 0 {
		return false
	}
	sid.Lock()
	defer sid.Unlock()
	if sid.running == id {
		return true
	}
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
		sid.prog = songIDView{State: "running"}
		sid.Unlock()
		if err := sidRun(id); err != nil {
			logf("곡 이름 찾기 %s: %v", id, err)
			sid.Lock()
			sid.prog.Msg = err.Error()
			sid.Unlock()
		}
	}
}

func sidRun(id string) error {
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
	case <-time.After(15 * time.Minute):
		return errors.New("소리를 받는 데 너무 오래 걸려요")
	}
	if j.err != nil {
		return j.err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	in, _ := ytVideoInfoX(ctx, id)
	cancel()
	dur := 0.0
	if b, err := os.ReadFile(silenceFile(id)); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil {
			dur = r.Dur
		}
	}
	sid.Lock()
	sid.prog.Total = len(todo)
	sid.Unlock()
	logf("곡 이름 찾기 %s: %d곡", id, len(todo))
	for n, i := range todo {
		m, _ := marksGet(id)
		if i >= len(m) || m[i].Title != "" {
			continue
		}
		t0 := m[i].T
		end := dur
		if i+1 < len(m) {
			end = m[i+1].T
		}
		if end <= t0 {
			end = t0 + 180
		}
		name := ""
		if end-t0 >= 40 { // 너무 짧은 건(인트로 등) 건너뜀
			a := t0 + math.Max(10, (end-t0)*0.4)
			b := math.Min(a+28, end-3)
			c2, cancel2 := context.WithTimeout(context.Background(), 10*time.Minute)
			lines, err := aiTranscribe(c2, j.path, a, b)
			cancel2()
			if err != nil {
				return err // AI 도우미 문제: 남은 곡은 다음에 (해 본 곡으로 치지 않음)
			}
			name, _ = identifySong(lines, in)
		}
		sid.Lock()
		tr := sidTriedLocked()
		tr[id] = append(tr[id], t0)
		if bb, err := json.Marshal(sid.tried); err == nil {
			os.WriteFile(sidTriedPath(), bb, 0644)
		}
		sid.prog.Done = n + 1
		if name != "" {
			sid.prog.Found++
		}
		sid.Unlock()
		if name != "" {
			if cur, ok := marksGet(id); ok && i < len(cur) && math.Abs(cur[i].T-t0) < 0.5 && cur[i].Title == "" {
				cur = append([]Mark{}, cur...)
				cur[i].Title = name
				marksPut(id, cur)
				logf("곡 이름 찾기 %s: %s → %s", id, fmtClock(t0), name)
			}
		}
	}
	return nil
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
			if !songIDStart(id) {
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
		writeJSON(w, v)
	})
}
