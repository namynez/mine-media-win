package main

// ---------------- 유튜브 영상을 그대로 곡으로 ----------------
// ① TubeDeck 의 'MineMusic 으로 듣기' → POST /api/tubedeck/add : 'TubeDeck' 리스트에 넣고(기본) 바로 재생
// ② MineMusic 검색창에 유튜브 주소 → GET /api/yturl?u= : 그 영상의 소리를 곡으로 보여 줌
// 챕터(구간)가 나뉜 영상이면 챕터마다 한 곡, 아니면 영상 전체가 한 곡.
// 챕터 곡은 PC 엔진이 받아 둔 소리에서 그 구간만 잘라(ffmpeg, 다시 압축 없음) /api/seg 로 줌 — 재생기에는 보통 곡과 같음.
// 폰에는 자를 도구가 없어 챕터를 나누지 않고 영상 전체를 한 곡으로.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ytChapter struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title"`
}

func segOK() bool { return !onAndroid } // 챕터 자르기: PC 만 (ffmpeg)

func ytThumb(id string) string { return "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg" }

// 영상 → 곡들 (챕터가 2개 넘으면 챕터마다)
// 챕터가 앞쪽 몇 곡만 나눠 놓고 마지막 챕터가 영상 끝까지 길게 남은 경우 (12-20 사용자: "앞쪽 몇개만 구분해놓은 경우가 많았다.
// 챕터 마지막 이후 구간도 확인하자") — 마지막 챕터가 10분 넘고 다른 챕터 길이 중앙값의 2.5배 넘음
func chaptersPartial(chs []ytChapter, dur float64) bool {
	if len(chs) < 2 || dur <= 0 {
		return false
	}
	c := append([]ytChapter(nil), chs...)
	sort.SliceStable(c, func(a, b int) bool { return c[a].Start < c[b].Start })
	var ls []float64
	for i := 0; i+1 < len(c); i++ {
		ls = append(ls, c[i+1].Start-c[i].Start)
	}
	sort.Float64s(ls)
	last := dur - c[len(c)-1].Start
	return last > 600 && last > 2.5*ls[len(ls)/2]
}

func ytVidSongs(id, title, channel string, chs []ytChapter, dur float64) []Song {
	img := ytThumb(id)
	sort.SliceStable(chs, func(a, b int) bool { return chs[a].Start < chs[b].Start })
	if chaptersPartial(chs, dur) && segOK() {
		// 챕터로 자르지 않고 영상 전체 한 곡 → 곡 구간 분석이 챕터 제목·시각을 그대로 쓰고(trackSources) 그 뒤는 소리·음악으로 나눔
		logf("영상 %s: 챕터 %d개가 앞쪽만 (마지막 챕터 %.0f분) → 영상 전체로 구간 분석", id, len(chs), (dur-chs[len(chs)-1].Start)/60)
	} else if len(chs) >= 2 && segOK() {
		var out []Song
		for i, c := range chs {
			end := c.End
			if i+1 < len(chs) && (end <= c.Start || end > chs[i+1].Start) {
				end = chs[i+1].Start
			}
			if i == len(chs)-1 && (end <= c.Start || (dur > 0 && end >= dur-0.5)) {
				end = 0 // 영상 끝까지
			}
			if end > 0 && end-c.Start < 1 {
				continue
			}
			t := strings.TrimSpace(c.Title)
			if t == "" {
				t = fmt.Sprintf("챕터 %d", i+1)
			}
			d := 0.0
			if end > 0 {
				d = end - c.Start
			} else if dur > 0 {
				d = dur - c.Start
			}
			out = append(out, Song{Title: t, Artist: channel, Album: title, Image: img, Vid: id, From: c.Start, To: end, Dur: d})
		}
		if len(out) >= 2 {
			return out
		}
	}
	if strings.TrimSpace(title) == "" {
		title = "유튜브 " + id
	}
	return []Song{{Title: title, Artist: channel, Image: img, Vid: id, Dur: dur}}
}

// 유튜브 주소 → 영상 ID
var reYTURL = regexp.MustCompile(`(?i)(?:youtube\.com/(?:watch\?(?:.*&)?v=|shorts/|live/|embed/|v/)|youtu\.be/|music\.youtube\.com/watch\?(?:.*&)?v=)([A-Za-z0-9_-]{11})`)

func ytURLID(u string) string {
	u = strings.TrimSpace(u)
	if m := reYTURL.FindStringSubmatch(u); m != nil {
		return m[1]
	}
	if reVideoID.MatchString(u) && strings.ContainsAny(u, "-_0123456789") && !strings.Contains(u, " ") {
		return "" // 맨 ID 는 노래 제목일 수도 있어 주소만 받음
	}
	return ""
}

// next 응답에서 제목·채널·챕터·설명란·댓글 첫 쪽 토큰
type ytInfo struct {
	Title, Channel, Desc, CommentsTok string
	Chs                               []ytChapter
	Music                             []ytMusic // 설명란 '음악' 칸 (유튜브가 알아낸 곡, 앞에서부터 최대 10곡)
}

type ytMusic struct{ Title, Artist string }

func ytVideoInfo(ctx context.Context, id string) (title, channel string, chs []ytChapter, desc string, err error) {
	in, err := ytVideoInfoX(ctx, id)
	return in.Title, in.Channel, in.Chs, in.Desc, err
}

func ytVideoInfoX(ctx context.Context, id string) (in ytInfo, err error) {
	var title, channel, desc string
	var chs []ytChapter
	defer func() { in.Title, in.Channel, in.Chs, in.Desc = title, channel, chs, desc }()
	j, err := ytxPost(ctx, false, "next", map[string]any{"videoId": id})
	if err != nil {
		return in, err
	}
	// '음악' 칸: structuredDescriptionContentRenderer 의 horizontalCardListRenderer 중 videoAttributeViewModel 카드(제목·가수)
	// (같은 모양의 '챕터' 칸 카드는 macroMarkersListItemRenderer 라 걸리지 않음)
	var hcs []any
	xcollect(j, "horizontalCardListRenderer", 0, &hcs)
	for _, hc := range hcs {
		for _, c := range xarr(hc, "cards") {
			t, a := xstr(c, "videoAttributeViewModel", "title"), xstr(c, "videoAttributeViewModel", "subtitle")
			if t != "" {
				in.Music = append(in.Music, ytMusic{Title: t, Artist: a})
			}
		}
	}
	var secs []any
	xcollect(j, "itemSectionRenderer", 0, &secs)
	for _, is := range secs {
		if xstr(is, "sectionIdentifier") == "comment-item-section" || xstr(is, "targetId") == "comments-section" {
			for _, cc := range xarr(is, "contents") {
				if t := xstr(cc, "continuationItemRenderer", "continuationEndpoint", "continuationCommand", "token"); t != "" {
					in.CommentsTok = t
				}
			}
		}
	}
	var pr, ow, sec []any
	xcollect(j, "videoSecondaryInfoRenderer", 0, &sec)
	if len(sec) > 0 {
		desc = xstr(sec[0], "attributedDescription", "content")
		if desc == "" {
			desc = xtext(xget(sec[0], "description"))
		}
	}
	xcollect(j, "videoPrimaryInfoRenderer", 0, &pr)
	if len(pr) > 0 {
		title = xtext(xget(pr[0], "title"))
	}
	xcollect(j, "videoOwnerRenderer", 0, &ow)
	if len(ow) > 0 {
		channel = xtext(xget(ow[0], "title"))
	}
	for _, m := range xarr(j, "playerOverlays", "playerOverlayRenderer", "decoratedPlayerBarRenderer", "decoratedPlayerBarRenderer", "playerBar", "multiMarkersPlayerBarRenderer", "markersMap") {
		for _, c := range xarr(m, "value", "chapters") {
			ms, _ := xget(c, "chapterRenderer", "timeRangeStartMillis").(float64)
			chs = append(chs, ytChapter{Start: ms / 1000, Title: xtext(xget(c, "chapterRenderer", "title"))})
		}
		if len(chs) > 0 {
			break
		}
	}
	if len(chs) == 0 { // 설명란 챕터
		var its []any
		xcollect(j, "macroMarkersListItemRenderer", 0, &its)
		seen := map[float64]bool{}
		for _, it := range its {
			s, err := strconv.ParseFloat(xstr(it, "onTap", "watchEndpoint", "startTimeSeconds"), 64)
			if err != nil || seen[s] {
				continue
			}
			seen[s] = true
			chs = append(chs, ytChapter{Start: s, Title: xtext(xget(it, "title"))})
		}
	}
	sort.SliceStable(chs, func(a, b int) bool { return chs[a].Start < chs[b].Start })
	for i := range chs {
		if i+1 < len(chs) {
			chs[i].End = chs[i+1].Start
		}
	}
	return
}

// 'TubeDeck' 리스트에 넣기 (같은 곡은 다시 넣지 않음) → 리스트 ID, 넣은 곡의 리스트 안 위치
func addToNamedList(name string, songs []Song) (string, []int, error) {
	extraMu.Lock()
	defer extraMu.Unlock()
	ls := loadExtraListsLocked()
	li := -1
	for i := range ls {
		if ls[i].Name == name {
			li = i
			break
		}
	}
	if li < 0 {
		ls = append(ls, UserList{ID: newID(), Name: name, Songs: []Song{}, At: time.Now().Unix()})
		li = len(ls) - 1
	}
	pos := map[string]int{}
	for i, s := range ls[li].Songs {
		pos[songKey(s)] = i
	}
	var at []int
	for _, s := range songs {
		k := songKey(s)
		if i, ok := pos[k]; ok {
			at = append(at, i)
			continue
		}
		ls[li].Songs = append(ls[li].Songs, s)
		pos[k] = len(ls[li].Songs) - 1
		at = append(at, pos[k])
	}
	ls[li].Songs = cleanSongs(ls[li].Songs)
	return ls[li].ID, at, saveExtraListsLocked(ls)
}

// 내 창에 재생 부탁 (창이 닫혀 있으면 엶) — MCP 와 같은 길
func mmUIPlay(listID, listName string, songs []Song, i int) error {
	body, _ := json.Marshal(map[string]any{"role": "main", "op": "load", "open": true, "timeout": 25,
		"args": map[string]any{"songs": songs, "queue": map[string]any{"id": "list:" + listID, "title": listName, "kind": "my"}, "i": i}})
	cl := &http.Client{Timeout: 60 * time.Second}
	resp, err := cl.Post(appURL+"api/mcp/ui/call", "application/json", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return fmt.Errorf("재생 부탁 실패 %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

// ---- 챕터 구간 자르기 (PC) ----
var segMu sync.Map // 같은 구간을 동시에 두 번 자르지 않음

func segFile(id string, from, to float64) (string, error) {
	j := startAudio(id)
	select {
	case <-j.done:
	case <-time.After(30 * time.Minute): // 큰 영상은 받는 데 몇 분
		return "", errors.New("영상 소리를 받는 데 너무 오래 걸려요")
	}
	if j.err != nil {
		return "", j.err
	}
	src := j.path
	ext := strings.ToLower(filepath.Ext(src))
	fmtName := map[string]string{".webm": "webm", ".m4a": "mp4", ".mp4": "mp4", ".opus": "ogg", ".ogg": "ogg", ".mp3": "mp3"}[ext]
	if fmtName == "" {
		return "", errors.New("자를 수 없는 형식: " + ext)
	}
	out := filepath.Join(appDir, "seg", fmt.Sprintf("%s_%d_%d%s", id, int(from*10), int(to*10), ext))
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}
	l, _ := segMu.LoadOrStore(out, &sync.Mutex{})
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}
	ff, err := lmEnsureFFmpeg()
	if err != nil {
		return "", err
	}
	os.MkdirAll(filepath.Dir(out), 0755)
	tmp := out + ".part"
	// 찾아가기는 입력 뒤에 (복사 모드에서 입력 앞에 두면 WebM 색인 위치까지 앞당겨져 구간이 길어짐). 소리 묶음 단위(약 20ms)로 정확
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", src, "-ss", strconv.FormatFloat(from, 'f', 3, 64)}
	if to > from {
		args = append(args, "-t", strconv.FormatFloat(to-from, 'f', 3, 64))
	}
	args = append(args, "-map", "0:a:0", "-c", "copy", "-map_metadata", "-1")
	if fmtName == "mp4" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-f", fmtName, tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindow(cmd)
	if o, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("구간을 자르지 못했어요: %s", strings.TrimSpace(lastLine(string(o))))
	}
	return out, os.Rename(tmp, out)
}

func registerYTVideo(mux *http.ServeMux) {
	// 챕터 곡 소리
	mux.HandleFunc("/api/seg", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id := q.Get("id")
		from, _ := strconv.ParseFloat(q.Get("from"), 64)
		to, _ := strconv.ParseFloat(q.Get("to"), 64)
		if !reVideoID.MatchString(id) || from < 0 {
			http.Error(w, "bad", 400)
			return
		}
		if !segOK() || (from == 0 && to == 0) { // 폰·영상 전체: 보통 재생 길로
			http.Redirect(w, r, "/stream?id="+id, http.StatusFound)
			return
		}
		p, err := segFile(id, from, to)
		if err != nil {
			logf("챕터 구간 %s %.1f~%.1f: %v", id, from, to, err)
			http.Error(w, err.Error(), 502)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, p)
	})
	// 검색창의 유튜브 주소 → 곡들
	mux.HandleFunc("/api/yturl", func(w http.ResponseWriter, r *http.Request) {
		id := ytURLID(r.URL.Query().Get("u"))
		if id == "" {
			jsonErr(w, 400, "유튜브 주소가 아니에요")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		in, err := ytVideoInfoX(ctx, id)
		title, ch, chs := in.Title, in.Channel, in.Chs
		if err != nil {
			logf("유튜브 주소 %s: %v", id, err)
		}
		out := map[string]any{"id": id, "title": title, "channel": ch, "chapters": len(chs)}
		c1, cancel1 := context.WithTimeout(r.Context(), 8*time.Second)
		dur := ytxLength(c1, id) // 영상 길이 (곡 구간이 영상 앞부분만 덮는지 알려면 필요)
		cancel1()
		if onAndroid { // 폰: 받게 될 소리 파일 크기를 미리 (영상 전체를 받으므로 긴 영상은 큼)
			c2, cancel2 := context.WithTimeout(r.Context(), 10*time.Second)
			aac, lq, d, err := ytxAudioSize(c2, id)
			cancel2()
			if err != nil && dur > 0 { // VR 이 봇 확인으로 막힘: 길이로 어림 (AAC 약 128k · 절약 약 48k)
				aac, lq, d, err = int64(dur*128000/8*1.02), int64(dur*48000/8*1.02), dur, nil
				out["est"] = true
			}
			if err != nil {
				logf("유튜브 주소 %s 크기: %v", id, err)
			} else {
				if dur == 0 {
					dur = d
				}
				out["size"], out["sizeLQ"], out["dur"], out["lowQ"] = aac, lq, d, cellLowQ()
				if findAudioFile(id) != "" {
					out["have"] = true // 이미 받아 둠
				}
			}
		}
		songs := ytVidSongs(id, title, ch, chs, dur)
		if len(songs) == 1 { // 영상 전체 한 곡 (폰은 챕터도 나누지 않음): 곡 목록을 붙임 (챕터·설명란·댓글)
			attachMarks(ctx, &songs[0], in)
		}
		out["songs"] = songs
		writeJSON(w, out)
	})
	// TubeDeck 에서 넘긴 영상 → 'TubeDeck' 리스트 (+ 바로 재생)
	mux.HandleFunc("/api/tubedeck/add", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID       string      `json:"id"`
			Title    string      `json:"title"`
			Channel  string      `json:"channel"`
			Dur      float64     `json:"dur"`
			At       float64     `json:"at"`
			Play     bool        `json:"play"`
			Chapters []ytChapter `json:"chapters"`
			Marks    []Mark      `json:"marks"` // TubeDeck 에서 구간 분석을 해 둔 것 (폰 TubeDeck 등)
		}
		if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&b) != nil || !reVideoID.MatchString(b.ID) {
			jsonErr(w, 400, "잘못된 요청")
			return
		}
		songs := ytVidSongs(b.ID, b.Title, b.Channel, b.Chapters, b.Dur)
		if len(songs) == 1 && len(b.Marks) >= 2 { // TubeDeck 이 구간을 알려 줌: 이 기기가 아는 것보다 나으면 그걸로
			if old, ok := marksGet(b.ID); !ok || betterMarks(b.Marks, old) {
				marksPut(b.ID, b.Marks)
				if hasUntitled(b.Marks) || checkedCount(b.Marks) > titledCount(b.Marks) { // 분석에서 온 것: 다시 분석하지 않게
					marksDonePut(b.ID, b.Dur)
				}
				logf("곡 구간 %s: TubeDeck 에서 %d곡", b.ID, len(b.Marks))
			}
		}
		if len(songs) == 1 { // 영상 전체: 설명란 시간표(또는 설명란 챕터)로 곡 목록, 없으면 조용한 곳 분석을 미리 해 둠
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			in, _ := ytVideoInfoX(ctx, b.ID)
			attachMarks(ctx, &songs[0], in)
			cancel()
			if segOK() { // 구간이 없거나 시간표가 앞부분만이면 조용한 곳 분석을 미리 (소리 받기 포함)
				go analyzeMarks(b.ID, b.Dur)
			}
		}
		lid, at, err := addToNamedList("TubeDeck", songs)
		if err != nil {
			jsonErr(w, 500, err.Error())
			return
		}
		logf("TubeDeck 에서 %s (%d곡) → TubeDeck 리스트", b.ID, len(songs))
		start := 0 // 지금 보던 곳이 든 챕터부터
		for i, s := range songs {
			if b.At >= s.From {
				start = i
			}
		}
		res := map[string]any{"list": lid, "added": len(songs), "chapters": len(songs) > 1}
		if start < len(at) { // 폰 앱이 직접 틀 때: 리스트의 몇 번째 곡, 그 곡 안의 어디부터
			res["idx"] = at[start]
			res["seek"] = math.Max(0, b.At-songs[start].From)
		}
		go func() { // 리스트 화면이 열려 있으면 새로 읽게 (창이 없으면 그냥 넘어감)
			body := `{"role":"main","op":"reloadLists","open":false,"timeout":5}`
			if resp, err := (&http.Client{Timeout: 15 * time.Second}).Post(appURL+"api/mcp/ui/call", "application/json", strings.NewReader(body)); err == nil {
				resp.Body.Close()
			}
		}()
		if b.Play {
			all := listSongs(lid)
			idx := 0
			if start < len(at) {
				idx = at[start]
			}
			if err := mmUIPlay(lid, "TubeDeck", all, idx); err != nil {
				res["playErr"] = err.Error()
			} else {
				// TubeDeck 창 뒤에 열려 알아채기 어렵던 것: MineMusic 창을 앞으로 (새로 연 창은 그려질 때까지 한 번 더)
				showMainWindow()
				go func() { time.Sleep(1500 * time.Millisecond); showMainWindow() }()
			}
		}
		writeJSON(w, res)
	})
}
