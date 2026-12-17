package main

import (
	"context"
	"net/http"
	"time"
)

// ---------------- Shorts 피드 ----------------
// 쇼츠 하나를 씨앗으로 유튜브의 쇼츠 연속 재생 목록(reel_watch_sequence)을 받아 온다.

func findReel(o any) map[string]any {
	var found map[string]any
	var walk func(any, int)
	walk = func(o any, d int) {
		if found != nil || d > 40 {
			return
		}
		switch t := o.(type) {
		case []any:
			for _, v := range t {
				walk(v, d+1)
			}
		case map[string]any:
			if r, ok := t["reelWatchEndpoint"].(map[string]any); ok && jstr(r, "sequenceParams") != "" {
				found = r
				return
			}
			for _, k := range sortedKeys(t) {
				walk(t[k], d+1)
			}
		}
	}
	walk(o, 0)
	return found
}

func reelEntries(j map[string]any) ([]Item, string) {
	var items []Item
	seen := map[string]bool{}
	for _, e := range jarr(j, "entries") {
		id := jstr(e, "command", "reelWatchEndpoint", "videoId")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		items = append(items, Item{Type: "short", ID: id, Thumb: "https://i.ytimg.com/vi/" + id + "/oar2.jpg"})
	}
	return items, jstr(j, "continuationEndpoint", "continuationCommand", "token")
}

func handleShorts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	auth := loggedIn()
	if tok := r.URL.Query().Get("token"); tok != "" {
		j, err := itPost(ctx, "reel/reel_watch_sequence", map[string]any{"sequenceParams": tok}, auth)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		items, cont := reelEntries(j)
		writeJSON(w, map[string]any{"items": items, "cont": cont})
		return
	}
	// 씨앗: 로그인했으면 내 홈의 쇼츠, 아니면 쇼츠 검색 결과
	var seed map[string]any
	var first []Item
	if auth {
		if j, err := itPost(ctx, "browse", map[string]any{"browseId": "FEwhat_to_watch"}, true); err == nil {
			seed = findReel(j)
			for _, it := range parsePage(j).Items {
				if it.Type == "short" {
					first = append(first, it)
				}
			}
		}
	}
	q := r.URL.Query().Get("q")
	if q == "" {
		q = "쇼츠"
	}
	if seed == nil || q != "쇼츠" {
		j, err := itPost(ctx, "search", map[string]any{"query": q, "params": "EgIQCQ=="}, false)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		seed = findReel(j)
		first = nil
		for _, it := range parsePage(j).Items {
			if it.Type == "short" {
				first = append(first, it)
			}
		}
	}
	if seed == nil {
		writeJSON(w, map[string]any{"items": first})
		return
	}
	j, err := itPost(ctx, "reel/reel_watch_sequence", map[string]any{"sequenceParams": jstr(seed, "sequenceParams")}, auth)
	if err != nil {
		writeJSON(w, map[string]any{"items": first})
		return
	}
	items, cont := reelEntries(j)
	// 씨앗 영상을 맨 앞에
	sid := jstr(seed, "videoId")
	out := []Item{}
	if sid != "" {
		out = append(out, Item{Type: "short", ID: sid, Thumb: "https://i.ytimg.com/vi/" + sid + "/oar2.jpg"})
	}
	out = appendUnique(out, items)
	writeJSON(w, map[string]any{"items": out, "cont": cont})
}
