package main

// 한 영상에 여러 곡이 든 '영상 전체' 곡의 곡 구간 (곡 목록)
//  · 어디서: 설명란 시간표("0:00 제목"), 챕터를 나누지 않은 경우(폰의 유튜브 주소)의 챕터, PC 의 조용한 곳 분석(/api/silence)
//    (+ 분석 때 설명란의 번호 목록 "1. 제목" 이 곡 수와 맞으면 그 제목)
//  · 어디에: PC 는 marks.json (영상 ID → 구간) 에 두고, 리스트를 읽을 때 곡에 채워 넣음(Song.Marks)
//    → 화면·동기화로 넘어간 폰은 리스트에 저장된 Marks 를 그대로 씀 (폰은 분석을 못 하므로)

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Mark struct {
	T     float64 `json:"t"`
	Title string  `json:"title,omitempty"`
	Chk   bool    `json:"c,omitempty"`  // 이 곡을 하나씩 확인함(AI) — 제목이 없으면 화면에 '곡 정보 없음', 확인 전이면 '곡 N'
	AI    bool    `json:"ai,omitempty"` // 제목을 AI 가 찾음 (설명란·댓글 시간표에서 온 것과 구분)
	V     int     `json:"v,omitempty"`  // 첫 곡(t=0)에만: 곡 사이를 찾은 방식(silenceVer). 동기화 때 새 방식이 이김
}

func markVer(m []Mark) int {
	if len(m) == 0 {
		return 0
	}
	return m[0].V
}

var marksMu sync.Mutex
var marksMem map[string][]Mark

func marksPath() string { return filepath.Join(appDir, "marks.json") }

// 곡 구간을 영상 끝까지 다 찾았는지 (시간표가 영상 앞부분만 덮으면 나머지는 조용한 곳 분석으로 채움): 영상 ID → 분석한 길이
func marksDonePath() string { return filepath.Join(appDir, "marks-done.json") }

var marksDone map[string]float64

func marksDoneLocked() map[string]float64 {
	if marksDone == nil {
		marksDone = map[string]float64{}
		if b, err := os.ReadFile(marksDonePath()); err == nil {
			json.Unmarshal(b, &marksDone)
		}
	}
	return marksDone
}

func marksDonePut(id string, dur float64) {
	marksMu.Lock()
	defer marksMu.Unlock()
	d := marksDoneLocked()
	d[id] = dur
	if b, err := json.Marshal(d); err == nil {
		os.WriteFile(marksDonePath(), b, 0644)
	}
}

// 다시 찾기: '다 찾음' 표시를 지움
func marksDoneDel(id string) {
	marksMu.Lock()
	defer marksMu.Unlock()
	d := marksDoneLocked()
	delete(d, id)
	if b, err := json.Marshal(d); err == nil {
		os.WriteFile(marksDonePath(), b, 0644)
	}
}

func lastMarkT(m []Mark) float64 {
	if len(m) == 0 {
		return 0
	}
	return m[len(m)-1].T
}

func hasTitles(m []Mark) bool {
	for _, x := range m {
		if x.Title != "" {
			return true
		}
	}
	return false
}

// 구간 분석을 이미 했는지 (2026-12-19 사용자: "구간 분석은 기본으로, 제목은 확인되면 붙이고 아니면 곡 정보 없음, 계속 업데이트")
// 시간표(설명란·댓글)만 있는 것은 임시 — 분석으로 경계를 다시 잡음. 폰에서는 제목 없는 곡이 든 목록이면 어디선가(PC) 분석한 것으로 봄
func marksComplete(id string, m []Mark, dur float64) bool {
	marksMu.Lock()
	_, done := marksDoneLocked()[id]
	marksMu.Unlock()
	if done {
		return true
	}
	return onAndroid && len(m) >= 2 && hasUntitled(m)
}

func hasUntitled(m []Mark) bool {
	for _, x := range m {
		if x.Title == "" {
			return true
		}
	}
	return false
}

func checkedCount(m []Mark) int {
	n := 0
	for _, x := range m {
		if x.Title != "" || x.Chk {
			n++
		}
	}
	return n
}

func titledCount(m []Mark) int {
	n := 0
	for _, x := range m {
		if x.Title != "" {
			n++
		}
	}
	return n
}

// 어느 쪽이 나은지: 제목이 더 많은 쪽 → 확인한 곡이 더 많은 쪽 → 곡이 더 많은 쪽
func betterMarks(a, b []Mark) bool {
	if va, vb := markVer(a), markVer(b); va != vb && len(a) >= 2 && len(b) >= 2 {
		return va > vb // 새 방식으로 나눈 것 (예전 방식이 한 곡을 둘로 자른 것을 되살리지 않게)
	}
	if ta, tb := titledCount(a), titledCount(b); ta != tb {
		return ta > tb
	}
	if ca, cb := checkedCount(a), checkedCount(b); ca != cb {
		return ca > cb
	}
	return len(a) > len(b)
}

// 분석한 경계(0 + points)를 뼈대로, 제목 있는 시간표·찾아 둔 제목을 붙임:
// 경계와 20초 안이면 그 경계에 제목, 아니면(조용함 없이 이어진 곳) 시간표 시각을 경계로 더함
func mergeMarks(points []float64, titled []Mark) []Mark {
	const near = 20.0
	base := []Mark{{T: 0}}
	for _, p := range points {
		if p-base[len(base)-1].T >= near {
			base = append(base, Mark{T: p})
		}
	}
	ts := append([]Mark{}, titled...)
	sort.SliceStable(ts, func(a, b int) bool { return ts[a].T < ts[b].T })
	for _, tm := range ts {
		bi, bd := -1, near
		for i, b := range base {
			if d := math.Abs(b.T - tm.T); d <= bd {
				bi, bd = i, d
			}
		}
		if tm.Title == "" { // 확인했지만 못 찾은 곡: 그 표시만 옮김
			if tm.Chk && bi >= 0 {
				base[bi].Chk = true
			}
			continue
		}
		if bi >= 0 {
			if base[bi].Title == "" {
				base[bi].Title, base[bi].AI, base[bi].Chk = tm.Title, tm.AI, tm.Chk || tm.AI
			}
			continue
		}
		base = append(base, Mark{T: tm.T, Title: tm.Title, AI: tm.AI, Chk: tm.Chk})
		sort.SliceStable(base, func(a, b int) bool { return base[a].T < base[b].T })
	}
	return base
}

// 제목 다시 보기 (하루 한 번): 설명란·댓글·음악 칸이 새로 생겼거나 바뀌었으면 빈 곡에 붙임
var marksChecked map[string]int64

func marksCheckedPath() string { return filepath.Join(appDir, "marks-checked.json") }

func titleRecheckDue(id string) bool {
	marksMu.Lock()
	defer marksMu.Unlock()
	if marksChecked == nil {
		marksChecked = map[string]int64{}
		if b, err := os.ReadFile(marksCheckedPath()); err == nil {
			json.Unmarshal(b, &marksChecked)
		}
	}
	if time.Now().Unix()-marksChecked[id] < 24*3600 {
		return false
	}
	marksChecked[id] = time.Now().Unix()
	if b, err := json.Marshal(marksChecked); err == nil {
		os.WriteFile(marksCheckedPath(), b, 0644)
	}
	return true
}

func titleRecheck(id string, dur float64) {
	m, ok := marksGet(id)
	if !ok || !hasUntitled(m) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	in, err := ytVideoInfoX(ctx, id)
	if err != nil {
		return
	}
	timed, titles, _ := trackSources(ctx, in, dur)
	var pts []float64
	for _, x := range m[1:] {
		pts = append(pts, x.T)
	}
	nm := mergeMarks(pts, append(append([]Mark{}, m...), timed...))
	nm = untimedTitles(nm, titles, in.Music)
	if betterMarks(nm, m) {
		marksPut(id, nm)
		logf("곡 제목 다시 보기 %s: 제목 %d → %d곡", id, titledCount(m), titledCount(nm))
	}
}

// 시각 없는 제목 목록(설명란·고정 댓글 번호 목록, 유튜브 '음악' 칸)은 곡 수가 같고 아직 제목이 하나도 없을 때만 차례로
func untimedTitles(m []Mark, titles []string, music []ytMusic) []Mark {
	if len(m) < 2 || titledCount(m) > 0 {
		return m
	}
	out := append([]Mark{}, m...)
	switch {
	case len(titles) == len(m):
		for i := range out {
			out[i].Title = titles[i]
		}
	case len(music) == len(m):
		for i := range out {
			out[i].Title = music[i].Title + " - " + music[i].Artist
		}
	}
	return out
}

func marksLoadLocked() map[string][]Mark {
	if marksMem != nil {
		return marksMem
	}
	marksMem = map[string][]Mark{}
	if b, err := os.ReadFile(marksPath()); err == nil {
		json.Unmarshal(b, &marksMem)
	}
	for id, m := range marksMem { // 2.1.82 에서 줄바꿈 글자(U+2028)를 못 나눠 두 곡이 한 줄로 붙은 것: 다시 찾게 지움
		for _, x := range m {
			if strings.ContainsAny(x.Title, "\u2028\u2029") {
				delete(marksMem, id)
				break
			}
		}
	}
	return marksMem
}

func marksGet(id string) ([]Mark, bool) {
	marksMu.Lock()
	defer marksMu.Unlock()
	m, ok := marksLoadLocked()[id]
	return m, ok
}

// 분석했지만 곡이 하나뿐이면 [{0}] 로 남겨 다시 분석하지 않게
func marksPut(id string, m []Mark) {
	marksMu.Lock()
	defer marksMu.Unlock()
	all := marksLoadLocked()
	if old := all[id]; len(m) > 0 && m[0].V == 0 && markVer(old) > 0 && len(old) == len(m) { // 제목만 바꾼 것: 방식 표시는 그대로
		m = append([]Mark(nil), m...)
		m[0].V = old[0].V
	}
	all[id] = m
	if b, err := json.Marshal(all); err == nil {
		tmp := marksPath() + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			os.Rename(tmp, marksPath())
		}
	}
}

// 리스트를 읽을 때: 영상 전체 곡에 알고 있는 구간을 채움
func fillMarks(ss []Song) {
	if len(ss) == 0 {
		return
	}
	marksMu.Lock()
	defer marksMu.Unlock()
	all := marksLoadLocked()
	dirty := false
	for i := range ss {
		s := &ss[i]
		if s.Vid == "" || s.From != 0 || s.To != 0 {
			continue
		}
		m, has := all[s.Vid]
		switch {
		case !onAndroid && has && len(m) >= 2:
			s.Marks = m // PC: 분석·AI 를 하는 곳이라 이 기기 기록이 기준 (리스트 속 옛 사본이 지운 제목을 되살리지 않게)
		case len(m) >= 2 && !betterMarks(s.Marks, m):
			s.Marks = m // 폰: 이 기기가 아는 게 같거나 나음
		case len(s.Marks) >= 2 && betterMarks(s.Marks, m): // 리스트(동기화로 받은 것)가 더 나음 (폰, 또는 PC 가 처음 보는 영상): 이 기기에도 남김
			all[s.Vid] = s.Marks
			dirty = true
		}
	}
	if dirty {
		if b, err := json.Marshal(all); err == nil {
			tmp := marksPath() + ".tmp"
			if os.WriteFile(tmp, b, 0644) == nil {
				os.Rename(tmp, marksPath())
			}
		}
	}
}

func marksFromChapters(chs []ytChapter) []Mark {
	if len(chs) < 2 {
		return nil
	}
	var m []Mark
	for _, c := range chs {
		m = append(m, Mark{T: c.Start, Title: strings.TrimSpace(c.Title)})
	}
	return normMarks(m)
}

// 첫 곡은 0초부터, 같은 시각·거꾸로 가는 시각은 뺌
func normMarks(m []Mark) []Mark {
	sort.SliceStable(m, func(a, b int) bool { return m[a].T < m[b].T })
	var out []Mark
	for _, x := range m {
		if len(out) > 0 && x.T-out[len(out)-1].T < 1 {
			continue
		}
		out = append(out, x)
	}
	if len(out) == 0 {
		return nil
	}
	if out[0].T > 5 {
		out = append([]Mark{{T: 0}}, out...)
	} else {
		out[0].T = 0
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

var (
	reTS       = regexp.MustCompile(`(?:^|[\s\[(])((?:\d{1,2}:)?\d{1,2}:\d{2})(?:$|[\s\])])`)
	reNumTrack = regexp.MustCompile(`^\s*(?:[Tt]rack\s*)?(\d{1,2})\s*[.)\]:\-]\s*(.+)$`)
	reEmptyBr  = regexp.MustCompile(`[\[(]\s*[\])]`)
	reTSClean  = regexp.MustCompile(`^[\s\-–—|:.·•)\]]+|[\s\-–—|:.·•(\[]+$`)
)

// 줄 나누기: \n·\r 말고 유니코드 줄·문단 나눔(U+2028·U+2029)도 (댓글에 섞여 들어옴)
func descLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029' })
}

func tsSecs(s string) float64 {
	p := strings.Split(s, ":")
	t := 0.0
	for _, x := range p {
		n, _ := strconv.Atoi(x)
		t = t*60 + float64(n)
	}
	return t
}

// 설명란 시간표: 한 줄에 시각 하나 + 제목 ("0:00 제목", "제목 - 3:45", "01. [12:30] 제목")
func descTimedMarks(desc string, dur float64) []Mark {
	var m []Mark
	for _, ln := range descLines(desc) {
		ln = strings.TrimSpace(ln)
		ts := reTS.FindAllStringSubmatchIndex(ln, -1)
		if len(ts) != 1 {
			continue
		}
		a, b := ts[0][2], ts[0][3]
		t := tsSecs(ln[a:b])
		if dur > 0 && t >= dur {
			continue
		}
		title := strings.TrimSpace(reEmptyBr.ReplaceAllString(ln[:a]+" "+ln[b:], " "))
		if mm := reNumTrack.FindStringSubmatch(title); mm != nil {
			title = mm[2]
		}
		title = strings.TrimSpace(reTSClean.ReplaceAllString(title, ""))
		if title == "" || len([]rune(title)) > 120 {
			continue
		}
		m = append(m, Mark{T: t, Title: title})
	}
	if len(m) < 3 { // 두 줄 정도는 '하이라이트' 같은 것일 수 있어 3곡 넘을 때만
		return nil
	}
	return normMarks(m)
}

// 설명란 번호 목록 (시각 없음): "1. 제목", "01) 제목", "Track 3 - 제목" 이 1부터 차례로
func descTitles(desc string) []string {
	var out []string
	for _, ln := range descLines(desc) {
		mm := reNumTrack.FindStringSubmatch(strings.TrimSpace(ln))
		if mm == nil || reTS.MatchString(ln) {
			continue
		}
		n, _ := strconv.Atoi(mm[1])
		if n == 1 && len(out) > 0 && len(out) < 2 {
			out = out[:0] // 앞에 잘못 잡힌 것 버리고 다시
		}
		if n != len(out)+1 {
			continue
		}
		t := strings.TrimSpace(mm[2])
		if t == "" || len([]rune(t)) > 120 {
			continue
		}
		out = append(out, t)
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// '영상 전체' 곡에 곡 구간 붙이기 (나누지 않은 챕터·설명란·댓글 시간표) + 저장 (폰도 저장: 폰에서 찾은 것도 동기화로 PC 에)
func attachMarks(ctx context.Context, s *Song, in ytInfo) {
	if s.Vid == "" || s.From != 0 || s.To != 0 {
		return
	}
	if old, ok := marksGet(s.Vid); ok && len(old) >= 2 {
		s.Marks = old
		return
	}
	m, _, from := trackSources(ctx, in, s.Dur)
	if m == nil {
		return
	}
	s.Marks = m
	marksPut(s.Vid, m)
	logf("곡 구간 %s: %s에서 %d곡", s.Vid, from, len(m))
}

// ---- 댓글의 곡 목록 ----
// 모음 영상은 곡 목록을 설명란이 아니라 고정 댓글(또는 위쪽 댓글)에 올리는 일이 많음.
// 댓글 첫 쪽(인기순 약 20개)에서 고정·올린 사람 댓글을 먼저, 그다음 위에서부터 보고 시간표(3줄 넘게)가 있는 첫 댓글을 씀.
type ytComment struct {
	Text            string
	Pinned, Creator bool
}

func ytComments(ctx context.Context, tok string) []ytComment {
	if tok == "" {
		return nil
	}
	j, err := ytxPost(ctx, false, "next", map[string]any{"continuation": tok})
	if err != nil {
		logf("댓글 읽기: %v", err)
		return nil
	}
	return parseYTComments(j)
}

func parseYTComments(j map[string]any) []ytComment {
	pay := map[string]any{}
	for _, m := range xarr(j, "frameworkUpdates", "entityBatchUpdate", "mutations") {
		if p := xget(m, "payload", "commentEntityPayload"); p != nil {
			pay[xstr(p, "key")] = p
		}
	}
	var vms []any
	xcollect(j, "commentViewModel", 0, &vms)
	var out []ytComment
	for _, vm := range vms {
		if xstr(vm, "commentKey") == "" { // commentThreadRenderer.commentViewModel.commentViewModel
			if in := xget(vm, "commentViewModel"); in != nil {
				vm = in
			}
		}
		p := pay[xstr(vm, "commentKey")]
		if p == nil {
			continue
		}
		c := ytComment{Text: xstr(p, "properties", "content", "content"), Pinned: xget(vm, "pinnedText") != nil}
		c.Creator, _ = xget(p, "author", "isCreator").(bool)
		out = append(out, c)
	}
	sort.SliceStable(out, func(a, b int) bool {
		ra, rb := 0, 0
		if out[a].Pinned || out[a].Creator {
			ra = 1
		}
		if out[b].Pinned || out[b].Creator {
			rb = 1
		}
		return ra > rb
	})
	return out
}

// 곡 시각(시간표)과 제목 목록(시각 없는 번호 목록)을 찾음: 챕터 → 설명란 → 댓글
func trackSources(ctx context.Context, in ytInfo, dur float64) (timed []Mark, titles []string, from string) {
	if m := marksFromChapters(in.Chs); m != nil {
		return m, nil, "챕터"
	}
	if m := descTimedMarks(in.Desc, dur); m != nil {
		return m, nil, "설명란"
	}
	titles = descTitles(in.Desc)
	for _, c := range ytComments(ctx, in.CommentsTok) {
		if m := descTimedMarks(c.Text, dur); m != nil {
			return m, nil, "댓글"
		}
		if titles == nil && (c.Pinned || c.Creator) {
			titles = descTitles(c.Text)
		}
	}
	return nil, titles, ""
}
