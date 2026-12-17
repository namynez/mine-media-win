package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// ---------------- 로그인 없이 보는 홈 ----------------
// 유튜브는 시청 기록이 없는 방문자에게 빈 홈("검색하여 시작하기")을 준다.
// 그래서 이 PC 시청 기록의 관련 영상 + 분야별 인기 영상으로 홈을 직접 꾸민다.

type guestChip struct{ title, key, query, sp, channel string }

var guestChips = []guestChip{
	{"추천", "mix", "", "", ""},
	{"음악", "music", "뮤직비디오", "week|views", ""},
	{"실시간", "live", "", "", "UC4R8DWoMoI7CAwX8_LjQHig"},
	{"예능", "ent", "예능 하이라이트", "week|views", ""},
	{"뉴스", "news", "뉴스", "today|", ""},
	{"스포츠", "sports", "", "", "UCEgdi0XIXXZ-qJOFPf4JSKw"},
	{"게임", "game", "게임", "week|views", ""},
	{"영화·드라마", "drama", "드라마 명장면", "week|views", ""},
	{"요리", "cook", "요리 레시피", "month|views", ""},
	{"여행", "travel", "여행 브이로그", "month|views", ""},
	{"IT·과학", "tech", "IT 리뷰", "month|views", ""},
	{"동물", "pet", "강아지 고양이", "month|views", ""},
}

func guestSearch(ctx context.Context, q, spec string) (Page, error) {
	v := url.Values{}
	parts := strings.SplitN(spec+"|", "|", 3)
	if parts[0] != "" {
		v.Set("date", parts[0])
	}
	if parts[1] != "" {
		v.Set("sort", parts[1])
	}
	v.Set("type", "video")
	body := map[string]any{"query": q}
	if sp := searchParams(v); sp != "" {
		body["params"] = sp
	}
	j, err := itPost(ctx, "search", body, false)
	if err != nil {
		return Page{}, err
	}
	return parsePage(j), nil
}

func handleGuestHome(w http.ResponseWriter, r *http.Request, key string) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	var chips []Chip
	for _, c := range guestChips {
		chips = append(chips, Chip{Title: c.title, Token: "g:" + c.key, Selected: c.key == key})
	}
	var gc guestChip
	for _, c := range guestChips {
		if c.key == key {
			gc = c
		}
	}
	out := map[string]any{"chips": chips}
	switch {
	case gc.key == "mix" || gc.key == "":
		items := guestMix(ctx)
		// 분야별 이번 주 인기 영상을 번갈아 섞어 채움 (기록이 적을 때 특히)
		cats := []guestChip{guestChips[1], guestChips[3], guestChips[6], guestChips[4], guestChips[7], guestChips[9]}
		pages := make([]Page, len(cats))
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var lastErr error // 전부 실패하면(인터넷 없음 등) 빈 홈 대신 오류로 알림
		for i, c := range cats {
			wg.Add(1)
			go func(i int, c guestChip) {
				defer wg.Done()
				if p, err := guestSearch(ctx, c.query, c.sp); err == nil {
					pages[i] = p
				} else {
					errMu.Lock()
					lastErr = err
					errMu.Unlock()
				}
			}(i, c)
		}
		wg.Wait()
		var mixed []Item
		for k := 0; k < 12; k++ {
			for _, p := range pages {
				n := 0
				for _, it := range p.Items {
					if it.Type == "video" {
						if n == k {
							mixed = append(mixed, it)
							break
						}
						n++
					}
				}
			}
		}
		all := appendUnique(items, mixed)
		// 쇼츠 한 줄
		if j, err := itPost(ctx, "search", map[string]any{"query": "쇼츠", "params": "EgIQCQ=="}, false); err == nil {
			n := 0
			for _, it := range parsePage(j).Items {
				if it.Type == "short" && n < 14 {
					all = append(all, it)
					n++
				}
			}
		}
		if len(all) == 0 && lastErr != nil {
			writeErr(w, 502, lastErr)
			return
		}
		out["items"] = all
		out["cont"], out["contEp"] = pages[0].Cont, "search"
	case gc.channel != "":
		j, err := itPost(ctx, "browse", map[string]any{"browseId": gc.channel}, false)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		p := parsePage(jget(j, "contents"))
		out["items"], out["cont"], out["contEp"] = p.Items, p.Cont, "browse"
	default:
		p, err := guestSearch(ctx, gc.query, gc.sp)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		out["items"], out["cont"], out["contEp"] = p.Items, p.Cont, "search"
	}
	if out["items"] == nil {
		out["items"] = []Item{}
	}
	writeJSON(w, out)
}

func appendUnique(a, b []Item) []Item {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x.ID] = true
	}
	for _, x := range b {
		if !seen[x.ID] {
			seen[x.ID] = true
			a = append(a, x)
		}
	}
	return a
}

// 최근 본 영상들의 관련 영상을 번갈아 섞는다 (이미 본 영상 제외)
func guestMix(ctx context.Context) []Item {
	libMu.Lock()
	var recent []string
	watched := map[string]bool{}
	for _, h := range lib.History {
		watched[h.ID] = true
		if len(recent) < 6 {
			recent = append(recent, h.ID)
		}
	}
	libMu.Unlock()
	lists := make([][]Item, len(recent))
	var wg sync.WaitGroup
	for i, id := range recent {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			j, err := itPost(ctx, "next", map[string]any{"videoId": id}, false)
			if err != nil {
				return
			}
			wi := parseWatch(id, j)
			lists[i] = wi.Related
		}(i, id)
	}
	wg.Wait()
	var out []Item
	seen := map[string]bool{}
	for k := 0; k < 25; k++ {
		for _, l := range lists {
			if k < len(l) {
				it := l[k]
				if it.Type != "video" || seen[it.ID] || watched[it.ID] {
					continue
				}
				seen[it.ID] = true
				out = append(out, it)
			}
		}
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}
