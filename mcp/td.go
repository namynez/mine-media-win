package main

// TubeDeck(유튜브) 도구: 찾기·살펴보기(정보·자막·댓글·장면)·앱 안 목록·화면에 띄우기·재생 조작

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	reVidID  = regexp.MustCompile(`^[\w-]{11}$`)
	reVidURL = regexp.MustCompile(`(?:v=|youtu\.be/|/shorts/|/live/|/embed/)([\w-]{11})`)
	reListID = regexp.MustCompile(`list=([\w-]+)`)
)

// 영상 ID 또는 주소 → ID (내 동영상 'lv:…' 은 그대로)
func vidID(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "lv:") || reVidID.MatchString(s) {
		return s, nil
	}
	if m := reVidURL.FindStringSubmatch(s); m != nil {
		return m[1], nil
	}
	return "", fmt.Errorf("유튜브 영상 ID(11글자) 또는 주소가 아닙니다: %s", clip(s, 80))
}

func vidItem(m map[string]any) map[string]any {
	return pick(m, "type", "id", "title", "channel", "channelId", "handle", "duration", "views", "published", "live", "upcoming", "members", "count", "subs", "section")
}

func vidItems(arr []map[string]any, limit int) []map[string]any {
	var out []map[string]any
	for _, m := range arr {
		if len(out) >= limit {
			break
		}
		if mstr(m, "id") == "" {
			continue
		}
		out = append(out, vidItem(m))
	}
	return out
}

func init() {
	pLimit := func(def int) prop {
		return prop{Name: "limit", Type: "integer", Desc: fmt.Sprintf("최대 개수 (기본 %d)", def)}
	}
	pVid := prop{Name: "video", Type: "string", Desc: "영상 ID(11글자) 또는 유튜브 주소. 내 동영상은 'lv:…'"}

	reg(&tool{Name: "td_search", Title: "유튜브 검색 (TubeDeck)", ReadOnly: true,
		Desc:     "TubeDeck으로 유튜브를 검색. 영상·채널·재생목록 목록(제목·채널·길이·조회수·올린 때)을 돌려줌.",
		Props:    []prop{{Name: "query", Type: "string", Desc: "검색어"}, {Name: "type", Type: "string", Enum: []string{"video", "channel", "playlist", "short", "movie"}, Desc: "종류 (비우면 모두)"}, {Name: "date", Type: "string", Enum: []string{"hour", "today", "week", "month", "year"}, Desc: "올린 때"}, {Name: "duration", Type: "string", Enum: []string{"short", "medium", "long"}, Desc: "길이: 4분 미만·4~20분·20분 넘음"}, {Name: "sort", Type: "string", Enum: []string{"relevance", "date", "views", "rating"}}, pLimit(15)},
		Required: []string{"query"},
		run: func(a argMap) ([]any, error) {
			qs, err := a.need("query")
			if err != nil {
				return nil, err
			}
			srt := a.str("sort")
			if srt == "relevance" {
				srt = ""
			}
			limit := max(1, min(a.int("limit", 15), 60))
			var r struct {
				Items     []map[string]any
				Cont      string
				Corrected string
			}
			if err := appTD.getJSON("/api/search"+q("q", qs, "type", a.str("type"), "date", a.str("date"), "dur", a.str("duration"), "sort", srt), &r); err != nil {
				return nil, err
			}
			items := r.Items
			for p := 0; len(vidItems(items, limit)) < limit && r.Cont != "" && p < 3; p++ {
				var r2 struct {
					Items []map[string]any
					Cont  string
				}
				if appTD.getJSON("/api/search"+q("token", r.Cont), &r2) != nil {
					break
				}
				items = append(items, r2.Items...)
				r.Cont = r2.Cont
			}
			out := map[string]any{"items": vidItems(items, limit)}
			if r.Corrected != "" {
				out["corrected"] = r.Corrected
			}
			return ok(out)
		}})

	reg(&tool{Name: "td_video", Title: "영상 정보 (TubeDeck)", ReadOnly: true,
		Desc:  "유튜브 영상 하나의 정보: 제목·채널·구독자·조회수·좋아요·올린 날·설명·댓글 수. related=true 면 관련 영상도.",
		Props: []prop{pVid, {Name: "related", Type: "boolean", Desc: "관련 영상 10개도"}}, Required: []string{"video"},
		run: func(a argMap) ([]any, error) {
			id, err := vidID(a.str("video"))
			if err != nil {
				return nil, err
			}
			var w map[string]any
			if err := appTD.getJSON("/api/watch"+q("id", id), &w); err != nil {
				return nil, err
			}
			out := pick(w, "id", "title", "channel", "channelId", "subs", "views", "date", "dateRel", "likes", "live", "members", "commentsCount", "chatReplay")
			out["desc"] = clip(mstr(w, "desc"), 4000)
			if a.bool("related") {
				out["related"] = vidItems(mlist(w, "related"), 10)
			}
			return ok(out)
		}})

	reg(&tool{Name: "td_transcript", Title: "영상 자막 읽기 (TubeDeck)", ReadOnly: true,
		Desc: "영상의 자막(사람이 단 자막 또는 자동 자막)을 시간과 함께 글로 돌려줌. 영상 요약·내용 찾기에 씀. 챕터도 함께. " +
			"길면 잘리므로 start/end(초 또는 '12:34')로 나눠 읽을 것. 자막이 없는 영상은 안 됨.",
		Props: []prop{pVid, {Name: "lang", Type: "string", Desc: "자막 언어 코드 (예: ko, en, ja). 비우면 한국어 → 원래 언어 순"},
			{Name: "start", Type: "string", Desc: "여기부터 (초 또는 m:ss)"}, {Name: "end", Type: "string", Desc: "여기까지"},
			{Name: "group", Type: "integer", Desc: "몇 초씩 한 줄로 묶을지 (기본 30, 0이면 자막 한 줄씩)"}, {Name: "max_chars", Type: "integer", Desc: "최대 글자 수 (기본 30000)"}},
		Required: []string{"video"},
		run:      tdTranscript})

	reg(&tool{Name: "td_comments", Title: "영상 댓글 읽기 (TubeDeck)", ReadOnly: true,
		Desc:     "영상 댓글을 읽어 옴 (작성자·내용·좋아요·답글 수·고정/채널 주인 표시). 댓글 요약에 씀. 답글 내용은 안 가져옴.",
		Props:    []prop{pVid, {Name: "sort", Type: "string", Enum: []string{"top", "new"}, Desc: "인기순(기본)·최신순"}, {Name: "max", Type: "integer", Desc: "최대 댓글 수 (기본 60, 최대 300)"}},
		Required: []string{"video"},
		run:      tdComments})

	reg(&tool{Name: "td_channel", Title: "채널 살펴보기 (TubeDeck)", ReadOnly: true,
		Desc:     "유튜브 채널 정보와 영상 목록. channel 은 UC… ID, @핸들, 또는 채널 주소.",
		Props:    []prop{{Name: "channel", Type: "string"}, {Name: "tab", Type: "string", Enum: []string{"videos", "shorts", "streams", "playlists", "search"}, Desc: "기본 videos(최신 영상)"}, {Name: "query", Type: "string", Desc: "tab=search 일 때 채널 안 검색어"}, pLimit(20)},
		Required: []string{"channel"},
		run: func(a argMap) ([]any, error) {
			ch, err := a.need("channel")
			if err != nil {
				return nil, err
			}
			if m := regexp.MustCompile(`youtube\.com/((?:channel/)?(UC[\w-]{22})|(@[^/?#]+))`).FindStringSubmatch(ch); m != nil {
				ch = m[2] + m[3]
			}
			var r map[string]any
			if err := appTD.getJSON("/api/channel"+q("id", ch, "tab", a.str("tab"), "q", a.str("query")), &r); err != nil {
				return nil, err
			}
			out := map[string]any{"items": vidItems(mlist(r, "items"), max(1, min(a.int("limit", 20), 100)))}
			if c, okc := r["channel"].(map[string]any); okc {
				info := pick(c, "id", "title", "handle", "subs", "videos", "verified")
				if d := mstr(c, "desc"); d != "" {
					info["desc"] = clip(d, 1500)
				}
				out["channel"] = info
			}
			return ok(out)
		}})

	reg(&tool{Name: "td_playlist", Title: "재생목록 살펴보기 (TubeDeck)", ReadOnly: true,
		Desc:  "유튜브 재생목록(PL…, 믹스 RD…)의 제목과 영상 목록.",
		Props: []prop{{Name: "playlist", Type: "string", Desc: "재생목록 ID 또는 주소"}, pLimit(50)}, Required: []string{"playlist"},
		run: func(a argMap) ([]any, error) {
			id, err := a.need("playlist")
			if err != nil {
				return nil, err
			}
			if m := reListID.FindStringSubmatch(id); m != nil {
				id = m[1]
			}
			limit := max(1, min(a.int("limit", 50), 300))
			var r map[string]any
			if err := appTD.getJSON("/api/playlist"+q("id", id), &r); err != nil {
				return nil, err
			}
			items := mlist(r, "items")
			cont := mstr(r, "cont")
			for p := 0; len(items) < limit && cont != "" && p < 10; p++ {
				var r2 map[string]any
				if appTD.getJSON("/api/playlist"+q("token", cont), &r2) != nil {
					break
				}
				items = append(items, mlist(r2, "items")...)
				cont = mstr(r2, "cont")
			}
			out := pick(r, "title", "owner", "stats", "mix")
			out["id"] = id
			out["items"] = vidItems(items, limit)
			return ok(out)
		}})

	reg(&tool{Name: "td_library", Title: "TubeDeck 내 보관함 보기", ReadOnly: true,
		Desc:  "TubeDeck 앱 안에 저장된 것: history(본 기록) · later(나중에 볼 영상) · lists(내 재생목록과 담긴 영상) · subs(앱 안 구독 채널).",
		Props: []prop{{Name: "kind", Type: "string", Enum: []string{"history", "later", "lists", "subs"}}, pLimit(50)}, Required: []string{"kind"},
		run: func(a argMap) ([]any, error) {
			kind := a.str("kind")
			limit := max(1, min(a.int("limit", 50), 500))
			switch kind {
			case "history", "later":
				var r []map[string]any
				if err := appTD.getJSON("/api/lib/"+kind, &r); err != nil {
					return nil, err
				}
				var out []map[string]any
				for _, m := range r {
					if len(out) >= limit {
						break
					}
					x := pick(m, "id", "title", "channel", "duration", "type")
					if at, okf := m["at"].(float64); okf && at > 0 {
						x["at"] = time.Unix(int64(at), 0).Format("2006-01-02 15:04")
					}
					out = append(out, x)
				}
				return ok(map[string]any{"total": len(r), "items": out})
			case "lists":
				var r []map[string]any
				if err := appTD.getJSON("/api/lib/lists", &r); err != nil {
					return nil, err
				}
				out := []map[string]any{}
				for _, l := range r {
					var its []map[string]any
					for _, m := range mlist(l, "items") {
						if len(its) < limit {
							its = append(its, pick(m, "id", "title", "channel", "duration"))
						}
					}
					out = append(out, map[string]any{"list_id": mstr(l, "id"), "name": mstr(l, "name"), "count": len(mlist(l, "items")), "items": its})
				}
				return ok(map[string]any{"lists": out})
			case "subs":
				var r []map[string]any
				if err := appTD.getJSON("/api/lib/subs", &r); err != nil {
					return nil, err
				}
				out := []map[string]any{}
				for _, m := range r {
					out = append(out, pick(m, "id", "title", "handle"))
				}
				return ok(map[string]any{"total": len(out), "channels": out})
			}
			return nil, errors.New("kind 는 history·later·lists·subs 중 하나")
		}})

	reg(&tool{Name: "td_list_edit", Title: "TubeDeck 내 재생목록 고치기",
		Desc: "TubeDeck 앱 안의 내 재생목록(유튜브 계정과 별개)을 만들고 고침. op: create(name, videos 선택) · add(list_id, videos) · remove(list_id, videos) · rename(list_id, name) · order(list_id, videos=새 순서) · delete(list_id, 확인 필요). " +
			"list_id='later' 는 '나중에 볼 영상' (add·remove). videos 는 영상 ID 목록 또는 {id,title,channel,duration} 목록.",
		Props: []prop{{Name: "op", Type: "string", Enum: []string{"create", "add", "remove", "rename", "order", "delete"}}, {Name: "list_id", Type: "string"}, {Name: "name", Type: "string"},
			{Name: "videos", Type: "array", Items: map[string]any{}, Desc: "영상 ID 문자열 또는 {id,title,channel,duration}"}, pConfirmed},
		Required: []string{"op"},
		run:      tdListEdit})

	reg(&tool{Name: "td_open", Title: "TubeDeck 화면에 띄우기",
		Desc: "TubeDeck 창에 영상·채널·재생목록·검색 결과를 띄움 (영상은 바로 재생됨, 창이 없으면 열림). " +
			"target: 영상 ID/주소, 채널 @핸들/UC…, 재생목록 ID, 검색어, 또는 '#/…' 화면 주소.",
		Props: []prop{{Name: "target", Type: "string"}, {Name: "kind", Type: "string", Enum: []string{"video", "channel", "playlist", "search", "home", "later", "history"}, Desc: "비우면 target 모양으로 짐작"},
			{Name: "start", Type: "string", Desc: "영상 시작 위치 (초 또는 m:ss)"}, {Name: "playlist", Type: "string", Desc: "영상을 이 재생목록 안에서 재생"}, pNightOK},
		run: tdOpen})

	reg(&tool{Name: "td_control", Title: "TubeDeck 재생 조작",
		Desc: "TubeDeck에서 지금 재생 중인 영상 조작. action: play·pause·toggle·seek(value=초 또는 m:ss)·seek_by(value=±초)·volume(value=0~100)·mute·next·prev·fullscreen(value=true/false)·theater(value=true/false)·stop(재생 화면 닫기).",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"play", "pause", "toggle", "seek", "seek_by", "volume", "mute", "next", "prev", "fullscreen", "theater", "stop"}},
			{Name: "value", Type: "string", Desc: "seek/seek_by/volume/fullscreen/theater 값"}, pNightOK},
		Required: []string{"action"},
		run:      func(a argMap) ([]any, error) { return remoteControl(appTD, a) }})

	reg(&tool{Name: "td_status", Title: "TubeDeck 지금 재생 상태", ReadOnly: true,
		Desc: "TubeDeck에서 지금 보는 영상·위치·재생 여부·볼륨. 창이 닫혀 있으면 재생 중 아님.",
		run: func(a argMap) ([]any, error) {
			return playState(appTD, "id", "title", "channel", "kind", "hash", "live", "fill", "fs", "dcount")
		}})

	reg(&tool{Name: "td_scenes", Title: "영상 장면 미리보기 (TubeDeck)", ReadOnly: true,
		Desc: "영상의 장면들을 한 장의 그림(시간 표시가 붙은 바둑판)으로 보여 줌. 유튜브 스토리보드라 작고 흐리지만 영상 흐름을 빨리 파악하기 좋음. " +
			"자세히 볼 장면은 td_frame 으로. start/end 로 구간을, times 로 정확한 시점을 고를 수 있음.",
		Props: []prop{pVid, {Name: "count", Type: "integer", Desc: "장면 수 (기본 16, 최대 36)"}, {Name: "start", Type: "string"}, {Name: "end", Type: "string"},
			{Name: "times", Type: "array", Desc: "이 시점들만 (초 또는 m:ss)"}},
		Required: []string{"video"},
		run:      tdScenes})

	reg(&tool{Name: "td_frame", Title: "영상 한 장면 크게 (TubeDeck)", ReadOnly: true,
		Desc:     "영상의 한 시점을 또렷한 그림으로 (기본 720p). 화면 속 글자·사람·물건을 자세히 볼 때. 처음 한 번은 동영상 도구(ffmpeg)를 받느라 1~2분 걸릴 수 있음.",
		Props:    []prop{pVid, {Name: "at", Type: "string", Desc: "시점 (초 또는 m:ss)"}, {Name: "height", Type: "integer", Desc: "최대 높이 (기본 720, 최대 1080)"}},
		Required: []string{"video", "at"},
		run: func(a argMap) ([]any, error) {
			id, err := vidID(a.str("video"))
			if err != nil {
				return nil, err
			}
			t := a.num("at", -1)
			if t < 0 {
				return nil, errors.New("at(시점)이 필요합니다")
			}
			h := max(144, min(a.int("height", 720), 1080))
			b, _, err := appTD.do("GET", "/api/mcp/frame"+q("id", id, "t", fmt.Sprintf("%.2f", t), "h", fmt.Sprint(h)), nil, 120*time.Second)
			if err != nil {
				return nil, err
			}
			return []any{imageC(b, "image/jpeg"), textC(fmt.Sprintf("%s · %s", id, fmtTime(t)))}, nil
		}})
}

// ---- 자막 ----

type vttCue struct {
	t    float64
	text string
}

var reTag = regexp.MustCompile(`<[^>]*>`)

func parseVTT(s string) []vttCue {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n")
	var out []vttCue
	for _, blk := range strings.Split(s, "\n\n") {
		lines := strings.Split(strings.TrimSpace(blk), "\n")
		for i, ln := range lines {
			if !strings.Contains(ln, "-->") {
				continue
			}
			st, _ := parseTime(strings.TrimSpace(strings.Fields(strings.Split(ln, "-->")[0])[0]))
			var txt []string
			for _, t := range lines[i+1:] {
				t = strings.TrimSpace(reTag.ReplaceAllString(t, ""))
				t = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&nbsp;", " ", "&#39;", "'", "&quot;", `"`).Replace(t)
				if t != "" {
					txt = append(txt, t)
				}
			}
			if len(txt) > 0 {
				out = append(out, vttCue{st, strings.Join(txt, " ")})
			}
			break
		}
	}
	// 자동 자막의 앞 줄 반복 지우기
	var clean []vttCue
	for _, c := range out {
		if n := len(clean); n > 0 && clean[n-1].text == c.text {
			continue
		}
		clean = append(clean, c)
	}
	return clean
}

func tdTranscript(a argMap) ([]any, error) {
	id, err := vidID(a.str("video"))
	if err != nil {
		return nil, err
	}
	var p struct {
		Title    string
		Captions []struct {
			Lang, Name, URL string
			Auto            bool
		}
		Chapters []struct {
			Start float64
			Title string
		}
	}
	if b, _, err := appTD.do("GET", "/api/play"+q("id", id), nil, 110*time.Second); err != nil {
		return nil, err
	} else if err := jsonUnmarshal(b, &p); err != nil {
		return nil, err
	}
	if len(p.Captions) == 0 {
		return nil, errors.New("이 영상에는 자막(자동 자막 포함)이 없습니다. td_scenes·td_frame 으로 장면을 보거나 영상 설명(td_video)을 참고하세요")
	}
	var avail []string
	for _, c := range p.Captions {
		avail = append(avail, c.Lang+map[bool]string{true: "(자동)", false: ""}[c.Auto])
	}
	want := strings.ToLower(a.str("lang"))
	score := func(i int) int {
		c := p.Captions[i]
		l := strings.ToLower(c.Lang)
		if want != "" {
			switch {
			case l == want && !c.Auto:
				return 100
			case l == want || l == want+"-orig":
				return 90
			case strings.HasPrefix(l, want) && !c.Auto:
				return 80
			case strings.HasPrefix(l, want):
				return 70
			}
		}
		switch {
		case strings.HasPrefix(l, "ko") && !c.Auto:
			return 60
		case l == "ko-orig":
			return 55
		case !c.Auto:
			return 40
		case strings.HasSuffix(l, "-orig"):
			return 35
		case l == "ko":
			return 30
		}
		return 0
	}
	best := 0
	for i := range p.Captions {
		if score(i) > score(best) {
			best = i
		}
	}
	cap := p.Captions[best]
	if want != "" && score(best) < 70 {
		return nil, fmt.Errorf("'%s' 자막이 없습니다. 있는 자막: %s", want, strings.Join(avail, ", "))
	}
	b, _, err := appTD.do("GET", cap.URL, nil, 60*time.Second)
	if err != nil {
		return nil, err
	}
	cues := parseVTT(string(b))
	st, en := a.num("start", 0), a.num("end", 1e9)
	group := a.int("group", 30)
	maxc := max(2000, min(a.int("max_chars", 30000), 120000))
	var sb strings.Builder
	cur, curT, last := "", -1.0, 0.0
	flush := func() {
		if cur != "" {
			fmt.Fprintf(&sb, "[%s] %s\n", fmtTime(curT), cur)
		}
		cur, curT = "", -1
	}
	truncAt := -1.0
	for _, c := range cues {
		if c.t < st || c.t > en {
			continue
		}
		if sb.Len()+len(cur) > maxc*3 { // 한글 3바이트 기준 대충
			truncAt = c.t
			break
		}
		if curT < 0 {
			curT = c.t
		} else if group <= 0 || c.t-curT >= float64(group) {
			flush()
			curT = c.t
		}
		if cur != "" {
			cur += " "
		}
		cur += c.text
		last = c.t
	}
	flush()
	text := sb.String()
	if r := []rune(text); len(r) > maxc {
		text = string(r[:maxc])
		truncAt = last
	}
	head := map[string]any{"title": p.Title, "lang": cap.Lang, "langName": cap.Name, "auto": cap.Auto, "available": avail}
	if len(p.Chapters) > 0 {
		var ch []string
		for _, c := range p.Chapters {
			ch = append(ch, fmtTime(c.Start)+" "+c.Title)
		}
		head["chapters"] = ch
	}
	if truncAt >= 0 {
		head["truncated"] = fmt.Sprintf("너무 길어 %s 근처에서 잘렸습니다. start='%s' 로 이어서 읽으세요", fmtTime(truncAt), fmtTime(truncAt))
	}
	if strings.TrimSpace(text) == "" {
		text = "(이 구간에 자막이 없습니다)"
	}
	return []any{textC(jsonText(head)), textC(text)}, nil
}

// ---- 댓글 ----

func tdComments(a argMap) ([]any, error) {
	id, err := vidID(a.str("video"))
	if err != nil {
		return nil, err
	}
	maxN := max(1, min(a.int("max", 60), 300))
	var w map[string]any
	if err := appTD.getJSON("/api/watch"+q("id", id), &w); err != nil {
		return nil, err
	}
	tok := mstr(w, "commentsToken")
	if tok == "" {
		return nil, errors.New("이 영상은 댓글이 꺼져 있거나 댓글을 불러올 수 없습니다")
	}
	type page struct {
		Comments []map[string]any
		Cont     string
		Count    string
		Sorts    []struct{ Title, Token string }
	}
	var pg page
	if err := appTD.getJSON("/api/comments"+q("token", tok), &pg); err != nil {
		return nil, err
	}
	sortName := "인기순"
	if a.str("sort") == "new" && len(pg.Sorts) > 1 && pg.Sorts[1].Token != "" {
		sortName = pg.Sorts[1].Title
		var p2 page
		if err := appTD.getJSON("/api/comments"+q("token", pg.Sorts[1].Token), &p2); err == nil {
			p2.Count = pg.Count
			pg = p2
		}
	}
	all := pg.Comments
	cont := pg.Cont
	for len(all) < maxN && cont != "" {
		var p2 page
		if appTD.getJSON("/api/comments"+q("token", cont), &p2) != nil || len(p2.Comments) == 0 {
			break
		}
		all = append(all, p2.Comments...)
		cont = p2.Cont
	}
	var out []map[string]any
	for _, c := range all {
		if len(out) >= maxN {
			break
		}
		x := pick(c, "author", "time", "likes", "replies", "pinned", "creator", "hearted")
		x["text"] = clip(mstr(c, "text"), 1500)
		out = append(out, x)
	}
	return ok(map[string]any{"title": mstr(w, "title"), "total": pg.Count, "sort": sortName, "comments": out, "more": cont != ""})
}

// ---- 앱 안 재생목록 ----

func tdVideoObj(m map[string]any) (map[string]any, error) {
	id, err := vidID(mstr(m, "id"))
	if err != nil {
		return nil, err
	}
	v := pick(m, "id", "title", "channel", "channelId", "duration", "thumb", "type")
	v["id"] = id
	if mstr(v, "title") == "" && !strings.HasPrefix(id, "lv:") { // 제목을 모르면 정보를 받아서 채움
		var w map[string]any
		if err := appTD.getJSON("/api/watch"+q("id", id), &w); err == nil {
			v["title"], v["channel"], v["channelId"] = mstr(w, "title"), mstr(w, "channel"), mstr(w, "channelId")
		}
	}
	if mstr(v, "thumb") == "" && !strings.HasPrefix(id, "lv:") {
		v["thumb"] = "https://i.ytimg.com/vi/" + id + "/mqdefault.jpg"
	}
	return v, nil
}

func tdListEdit(a argMap) ([]any, error) {
	op, lid, name := a.str("op"), a.str("list_id"), a.str("name")
	vids := a.objs("videos")
	if lid == "later" {
		switch op {
		case "add":
			n := 0
			for _, m := range vids {
				v, err := tdVideoObj(m)
				if err != nil {
					return nil, err
				}
				if err := appTD.postJSON("/api/lib/later", v, nil); err != nil {
					return nil, err
				}
				n++
			}
			return ok(fmt.Sprintf("'나중에 볼 영상'에 %d개 넣었습니다", n))
		case "remove":
			for _, m := range vids {
				id, _ := vidID(mstr(m, "id"))
				if _, _, err := appTD.do("DELETE", "/api/lib/later"+q("id", id), nil, 0); err != nil {
					return nil, err
				}
			}
			return ok(fmt.Sprintf("'나중에 볼 영상'에서 %d개 뺐습니다", len(vids)))
		}
		return nil, errors.New("'나중에 볼 영상'은 add·remove 만 됩니다")
	}
	var lists []map[string]any
	if err := appTD.getJSON("/api/lib/lists", &lists); err != nil {
		return nil, err
	}
	var cur map[string]any
	for _, l := range lists {
		if mstr(l, "id") == lid || (lid == "" && name != "" && mstr(l, "name") == name && op != "create") {
			cur = l
		}
	}
	if op != "create" && cur == nil {
		var names []string
		for _, l := range lists {
			names = append(names, mstr(l, "id")+"="+mstr(l, "name"))
		}
		return nil, fmt.Errorf("재생목록을 찾지 못했습니다 (list_id). 있는 목록: %s", strings.Join(names, ", "))
	}
	if cur != nil {
		lid = mstr(cur, "id")
	}
	post := func(body map[string]any) (map[string]any, error) {
		var r map[string]any
		err := appTD.postJSON("/api/lib/lists", body, &r)
		return r, err
	}
	switch op {
	case "create":
		if name == "" {
			return nil, errors.New("새 재생목록 이름(name)이 필요합니다")
		}
		r, err := post(map[string]any{"Op": "create", "Name": name})
		if err != nil {
			return nil, err
		}
		lid = mstr(r, "id")
		n := 0
		for _, m := range vids {
			v, err := tdVideoObj(m)
			if err != nil {
				return nil, err
			}
			if _, err := post(map[string]any{"Op": "add", "ID": lid, "Video": v}); err == nil {
				n++
			}
		}
		return ok(map[string]any{"list_id": lid, "name": name, "added": n})
	case "add":
		n := 0
		for _, m := range vids {
			v, err := tdVideoObj(m)
			if err != nil {
				return nil, err
			}
			if _, err := post(map[string]any{"Op": "add", "ID": lid, "Video": v}); err != nil {
				return nil, err
			}
			n++
		}
		return ok(fmt.Sprintf("'%s'에 %d개 넣었습니다 (이미 있던 영상은 그대로)", mstr(cur, "name"), n))
	case "remove":
		for _, m := range vids {
			id, _ := vidID(mstr(m, "id"))
			if _, err := post(map[string]any{"Op": "remove", "ID": lid, "Video": map[string]any{"id": id}}); err != nil {
				return nil, err
			}
		}
		return ok(fmt.Sprintf("'%s'에서 %d개 뺐습니다", mstr(cur, "name"), len(vids)))
	case "rename":
		if name == "" {
			return nil, errors.New("새 이름(name)이 필요합니다")
		}
		_, err := post(map[string]any{"Op": "rename", "ID": lid, "Name": name})
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("이름을 '%s'(으)로 바꿨습니다", name))
	case "order":
		var order []string
		for _, m := range vids {
			if id, err := vidID(mstr(m, "id")); err == nil {
				order = append(order, id)
			}
		}
		if _, err := post(map[string]any{"Op": "order", "ID": lid, "Order": order}); err != nil {
			return nil, err
		}
		return ok("순서를 바꿨습니다 (목록에 안 적은 영상은 뒤에 그대로)")
	case "delete":
		if err := needConfirm(a, fmt.Sprintf("TubeDeck 재생목록 '%s'(영상 %d개)을 지웁니다. 되돌릴 수 없습니다.", mstr(cur, "name"), len(mlist(cur, "items")))); err != nil {
			return nil, err
		}
		if _, err := post(map[string]any{"Op": "delete", "ID": lid}); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("재생목록 '%s'을 지웠습니다", mstr(cur, "name")))
	}
	return nil, errors.New("op 는 create·add·remove·rename·order·delete 중 하나")
}

// ---- 띄우기·조작 ----

func tdOpen(a argMap) ([]any, error) {
	t, kind := a.str("target"), a.str("kind")
	if t == "" && kind != "home" && kind != "later" && kind != "history" {
		return nil, errors.New("target 이 필요합니다")
	}
	hash, what := "", ""
	if strings.HasPrefix(t, "#/") {
		hash, what = t, "화면을"
	}
	if hash == "" && kind == "" {
		switch {
		case reVidURL.MatchString(t) || reVidID.MatchString(t) || strings.HasPrefix(t, "lv:"):
			kind = "video"
		case strings.HasPrefix(t, "@") || regexp.MustCompile(`^UC[\w-]{22}$|youtube\.com/(@|channel/)`).MatchString(t):
			kind = "channel"
		case regexp.MustCompile(`^(PL|RD|OL|UU|FL)[\w-]{10,}$`).MatchString(t) || (strings.Contains(t, "list=") && !strings.Contains(t, "v=")):
			kind = "playlist"
		default:
			kind = "search"
		}
	}
	if hash == "" {
		switch kind {
		case "video":
			id, err := vidID(t)
			if err != nil {
				return nil, err
			}
			v := url.Values{}
			if s := a.num("start", 0); s > 0 {
				v.Set("t", fmt.Sprint(int(s)))
			}
			pl := a.str("playlist")
			if pl == "" {
				if m := reListID.FindStringSubmatch(t); m != nil {
					pl = m[1]
				}
			}
			if pl != "" {
				v.Set("list", pl)
			}
			if strings.HasPrefix(id, "lv:") {
				hash = "#/lv/" + id[3:]
			} else {
				hash = "#/watch/" + id
			}
			if len(v) > 0 {
				hash += "?" + v.Encode()
			}
			what = "영상을"
		case "channel":
			ch := t
			if m := regexp.MustCompile(`youtube\.com/((?:channel/)?(UC[\w-]{22})|(@[^/?#]+))`).FindStringSubmatch(t); m != nil {
				ch = m[2] + m[3]
			}
			hash, what = "#/channel/"+url.PathEscape(ch), "채널을"
		case "playlist":
			id := t
			if m := reListID.FindStringSubmatch(t); m != nil {
				id = m[1]
			}
			hash, what = "#/playlist/"+id, "재생목록을"
		case "search":
			hash, what = "#/search?"+url.Values{"q": {t}}.Encode(), "검색 결과를"
		case "home", "later", "history":
			hash, what = "#/"+kind, map[string]string{"home": "홈 화면을", "later": "나중에 볼 영상을", "history": "본 기록을"}[kind]
		default:
			return nil, errors.New("kind 를 알 수 없습니다")
		}
	}
	if strings.HasPrefix(hash, "#/watch/") || strings.HasPrefix(hash, "#/lv/") || strings.HasPrefix(hash, "#/shorts/") {
		if err := nightCheck(a, "영상을"); err != nil {
			return nil, err
		}
	}
	wasOpen := appTD.up() != "" && appTD.uiOpen()
	if err := appTD.cmd(map[string]any{"c": "open", "hash": hash}); err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("TubeDeck 창에 %s 띄웠습니다 (%s)", what, hash)
	if !wasOpen {
		msg += ". 창이 닫혀 있어서 새로 열었습니다 (뜨기까지 몇 초 걸릴 수 있음)"
	}
	return ok(msg)
}

// TubeDeck·MineMusic 공통 조작 (리모컨 명령)
func remoteControl(x *app, a argMap) ([]any, error) {
	act, val := a.str("action"), a.str("value")
	if x.up() == "" || !x.uiOpen() {
		if act == "play" || act == "toggle" {
			return nil, fmt.Errorf("%s 창이 열려 있지 않아 재생할 것이 없습니다. 먼저 띄우거나 틀어 주세요", x.Name)
		}
		return nil, fmt.Errorf("%s 이(가) 지금 재생 중이 아닙니다 (창이 닫혀 있음)", x.Name)
	}
	vol := func() (float64, error) {
		v, okp := parseTime(strings.TrimSuffix(val, "%"))
		if !okp {
			return 0, errors.New("volume 값(0~100)이 필요합니다")
		}
		return max(0, min(v, 100)), nil
	}
	onoff := val != "false" && val != "0" && val != "off"
	var m map[string]any
	switch act {
	case "play", "pause":
		st, err := x.state()
		if err != nil {
			return nil, err
		}
		playing, _ := st["playing"].(bool)
		if playing == (act == "play") {
			return ok(map[string]string{"play": "이미 재생 중입니다", "pause": "이미 멈춰 있습니다"}[act])
		}
		if act == "play" {
			if err := nightCheck(a, "다시"); err != nil {
				return nil, err
			}
		}
		m = map[string]any{"c": "toggle"}
	case "toggle":
		m = map[string]any{"c": "toggle"}
	case "seek":
		t, okp := parseTime(val)
		if !okp {
			return nil, errors.New("seek 값(초 또는 m:ss)이 필요합니다")
		}
		m = map[string]any{"c": "seek", "t": t}
	case "seek_by":
		t, okp := parseTime(strings.TrimPrefix(val, "+"))
		if strings.HasPrefix(val, "-") {
			t, okp = parseTime(val[1:])
			t = -t
		}
		if !okp {
			return nil, errors.New("seek_by 값(±초)이 필요합니다")
		}
		m = map[string]any{"c": "seekBy", "sec": t}
	case "volume":
		v, err := vol()
		if err != nil {
			return nil, err
		}
		if x == appTD {
			m = map[string]any{"c": "vol", "v": v / 100}
		} else {
			m = map[string]any{"c": "vol", "v": v}
		}
	case "mute", "next", "prev", "shuffle":
		m = map[string]any{"c": act}
	case "fullscreen":
		m = map[string]any{"c": "fs", "on": onoff}
	case "theater":
		m = map[string]any{"c": "fill", "on": onoff}
	case "stop":
		if x == appTD {
			m = map[string]any{"c": "stop"}
		} else {
			st, _ := x.state()
			if p, _ := st["playing"].(bool); !p {
				return ok("이미 멈춰 있습니다")
			}
			m = map[string]any{"c": "toggle"}
		}
	case "repeat":
		mode := map[string]string{"all": "all", "one": "one", "off": "off", "전체": "all", "한곡": "one", "끔": "off"}[val]
		if mode == "" {
			return nil, errors.New("repeat 값: all·one·off")
		}
		m = map[string]any{"c": "repeat", "m": mode}
	case "sleep":
		mins, okp := parseTime(val)
		if !okp {
			return nil, errors.New("sleep 값(분, 0이면 끔)이 필요합니다")
		}
		m = map[string]any{"c": "sleep", "min": int(mins)}
	default:
		return nil, fmt.Errorf("모르는 action: %s", act)
	}
	if err := x.cmd(m); err != nil {
		return nil, err
	}
	time.Sleep(400 * time.Millisecond)
	if x == appMM {
		return mmStatus(a)
	}
	return playState(x, "id", "channel", "live", "fill", "fs")
}

func playState(x *app, extra ...string) ([]any, error) {
	if x.up() == "" || !x.uiOpen() {
		return ok(map[string]any{"open": false, "note": x.Name + " 창이 닫혀 있어 재생 중인 것이 없습니다"})
	}
	st, err := x.state()
	if err != nil {
		return nil, err
	}
	keys := append([]string{"title", "artist", "playing", "muted", "shuffle", "repeat", "status"}, extra...)
	out := pick(st, keys...)
	out["open"] = true
	if t, okf := st["t"].(float64); okf {
		out["position"] = fmtTime(t)
	}
	if d, okf := st["d"].(float64); okf && d > 0 {
		out["duration"] = fmtTime(d)
	}
	if v, okf := st["vol"].(float64); okf {
		if x == appTD {
			v *= 100
		}
		out["volume"] = int(v + 0.5)
	}
	if s, okm := st["song"].(map[string]any); okm { // MineMusic
		for k, v := range pick(s, "title", "artist", "album") {
			out[k] = v
		}
	}
	if l := mstr(st, "lyric"); l != "" {
		out["lyric"] = l
	}
	return ok(out)
}
