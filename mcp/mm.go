package main

// MineMusic(음악) 도구: 찾기·차트·리스트 만들기·가사·틀기·조작·들은 기록. 음악 파일 내보내기는 없음.

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// 도구 결과로 보여 준 곡을 기억 (Claude 가 제목·가수만 돌려줘도 앨범 그림·멜론 번호까지 채우게)
var songCache = struct {
	sync.Mutex
	m map[string]map[string]any
}{m: map[string]map[string]any{}}

func songKey(s map[string]any) string {
	if id := mstr(s, "songId"); id != "" {
		return "id:" + id
	}
	return "t:" + strings.ToLower(strings.TrimSpace(mstr(s, "title"))) + "|" + strings.ToLower(strings.TrimSpace(mstr(s, "artist")))
}

func rememberSongs(arr []map[string]any) {
	songCache.Lock()
	defer songCache.Unlock()
	for _, s := range arr {
		if mstr(s, "title") == "" {
			continue
		}
		songCache.m[songKey(s)] = s
		songCache.m["t:"+strings.ToLower(strings.TrimSpace(mstr(s, "title")))+"|"+strings.ToLower(strings.TrimSpace(mstr(s, "artist")))] = s
	}
}

// Claude 가 준 곡 → 앱이 쓰는 곡 모양
func fullSong(s map[string]any) (map[string]any, error) {
	if mstr(s, "title") == "" && mstr(s, "songId") == "" && mstr(s, "local") == "" {
		return nil, errors.New("곡에는 title(제목)과 artist(가수)가 필요합니다")
	}
	songCache.Lock()
	c := songCache.m[songKey(s)]
	if c == nil {
		c = songCache.m["t:"+strings.ToLower(strings.TrimSpace(mstr(s, "title")))+"|"+strings.ToLower(strings.TrimSpace(mstr(s, "artist")))]
	}
	songCache.Unlock()
	out := map[string]any{}
	for k, v := range c {
		if k != "rank" && k != "chg" {
			out[k] = v
		}
	}
	for k, v := range pick(s, "title", "artist", "album", "songId", "artistId", "albumId", "image", "local") {
		out[k] = v
	}
	if mstr(out, "title") == "" {
		return nil, fmt.Errorf("곡 정보를 찾지 못했습니다: %v", s)
	}
	return out, nil
}

func songItem(s map[string]any) map[string]any {
	return pick(s, "rank", "title", "artist", "album", "songId", "local", "chg")
}

func songItems(arr []map[string]any, limit int) []map[string]any {
	rememberSongs(arr)
	var out []map[string]any
	for _, s := range arr {
		if len(out) >= limit {
			break
		}
		out = append(out, songItem(s))
	}
	return out
}

func mmListSongs(id string) ([]map[string]any, error) {
	var arr []map[string]any
	if err := appMM.getJSON("/api/lists/get"+q("id", id), &arr); err != nil {
		return nil, err
	}
	rememberSongs(arr)
	return arr, nil
}

func mmLists() ([]map[string]any, error) {
	var arr []map[string]any
	err := appMM.getJSON("/api/lists", &arr)
	return arr, err
}

func init() {
	songsProp := prop{Name: "songs", Type: "array", Desc: "곡 목록: {title, artist} (검색·차트·리스트 결과에서 받은 그대로 주면 됨, songId 있으면 함께)",
		Items: map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}, "artist": map[string]any{"type": "string"}, "songId": map[string]any{"type": "string"}}}}

	reg(&tool{Name: "mm_search", Title: "음악 찾기 (MineMusic)", ReadOnly: true,
		Desc:  "MineMusic(멜론 정보)으로 곡·가수·앨범을 찾음.",
		Props: []prop{{Name: "query", Type: "string"}, {Name: "limit", Type: "integer", Desc: "곡 최대 개수 (기본 20)"}}, Required: []string{"query"},
		run: func(a argMap) ([]any, error) {
			qs, err := a.need("query")
			if err != nil {
				return nil, err
			}
			var r map[string]any
			if err := appMM.getJSON("/api/search"+q("q", qs), &r); err != nil {
				return nil, err
			}
			out := map[string]any{"songs": songItems(mlist(r, "songs"), max(1, min(a.int("limit", 20), 100)))}
			var ar, al []map[string]any
			for _, x := range mlist(r, "artists") {
				if len(ar) < 6 {
					ar = append(ar, pick(x, "id", "name", "info", "genres"))
				}
			}
			for _, x := range mlist(r, "albums") {
				if len(al) < 10 {
					al = append(al, pick(x, "id", "title", "artist", "type", "date"))
				}
			}
			out["artists"], out["albums"] = ar, al
			if e := mstr(r, "error"); e != "" {
				out["note"] = e
			}
			return ok(out)
		}})

	reg(&tool{Name: "mm_browse", Title: "차트·가수·앨범 곡 목록 (MineMusic)", ReadOnly: true,
		Desc: "곡 목록 보기. chart: top100(멜론 실시간)·melon-day·melon-week·melon-month·genie·bugs / artist: 가수 id(mm_search 결과)의 인기곡 / album: 앨범 id 의 수록곡.",
		Props: []prop{{Name: "chart", Type: "string", Enum: []string{"top100", "melon-day", "melon-week", "melon-month", "genie", "bugs"}}, {Name: "artist", Type: "string", Desc: "가수 id"},
			{Name: "album", Type: "string", Desc: "앨범 id"}, {Name: "limit", Type: "integer", Desc: "최대 곡 수 (기본 50)"}},
		run: func(a argMap) ([]any, error) {
			limit := max(1, min(a.int("limit", 50), 100))
			var r map[string]any
			var path string
			switch {
			case a.str("artist") != "":
				path = "/api/artist" + q("id", a.str("artist"))
			case a.str("album") != "":
				path = "/api/album" + q("id", a.str("album"))
			default:
				c := a.str("chart")
				if c == "" {
					c = "top100"
				}
				path = "/api/list" + q("src", c)
			}
			if err := appMM.getJSON(path, &r); err != nil {
				return nil, err
			}
			out := map[string]any{"songs": songItems(mlist(r, "songs"), limit)}
			for k, v := range pick(r, "title", "basis", "fetched", "error") {
				out[k] = v
			}
			if x, okm := r["artist"].(map[string]any); okm {
				out["artist"] = pick(x, "id", "name", "info", "genres")
			}
			for k, v := range pick(r, "type", "date", "genre") {
				out[k] = v
			}
			if a.str("album") != "" {
				out["album"] = pick(r, "id", "title", "artist")
			}
			return ok(out)
		}})

	reg(&tool{Name: "mm_lists", Title: "MineMusic 내 리스트 보기", ReadOnly: true,
		Desc:  "MineMusic 의 내 리스트들. id 를 주면 그 리스트의 곡 목록.",
		Props: []prop{{Name: "id", Type: "string", Desc: "리스트 id ('my' = 내 리스트)"}, {Name: "limit", Type: "integer", Desc: "곡 최대 개수 (기본 100)"}},
		run: func(a argMap) ([]any, error) {
			ls, err := mmLists()
			if err != nil {
				return nil, err
			}
			if id := a.str("id"); id != "" {
				arr, err := mmListSongs(id)
				if err != nil {
					return nil, err
				}
				name := id
				for _, l := range ls {
					if mstr(l, "id") == id {
						name = mstr(l, "name")
					}
				}
				return ok(map[string]any{"id": id, "name": name, "count": len(arr), "songs": songItems(arr, max(1, min(a.int("limit", 100), 1000)))})
			}
			return ok(map[string]any{"lists": ls})
		}})

	reg(&tool{Name: "mm_list_edit", Title: "MineMusic 리스트 고치기",
		Desc: "MineMusic 리스트 만들기·고치기 (음악 파일은 안 건드림). op: create(name, songs) · add(id, songs) · remove(id, songs) · set(id, songs=새 전체 순서) · rename(id, name) · delete(id, 확인 필요). " +
			"같은 곡은 한 번만 들어감.",
		Props:    []prop{{Name: "op", Type: "string", Enum: []string{"create", "add", "remove", "set", "rename", "delete"}}, {Name: "id", Type: "string", Desc: "리스트 id ('my' = 내 리스트)"}, {Name: "name", Type: "string"}, songsProp, pConfirmed},
		Required: []string{"op"},
		run:      mmListEdit})

	reg(&tool{Name: "mm_lyrics", Title: "가사 보기 (MineMusic)", ReadOnly: true,
		Desc:  "곡 가사 (싱크 가사면 시간 포함). 가사 풀이·가사로 곡 찾기 확인에 씀.",
		Props: []prop{{Name: "title", Type: "string"}, {Name: "artist", Type: "string"}, {Name: "songId", Type: "string"}}, Required: []string{"title"},
		run: func(a argMap) ([]any, error) {
			s, _ := fullSong(map[string]any{"title": a.str("title"), "artist": a.str("artist"), "songId": a.str("songId")})
			if s == nil {
				s = map[string]any{"title": a.str("title"), "artist": a.str("artist")}
			}
			var r map[string]any
			if err := appMM.getJSON("/api/lyrics"+q("t", mstr(s, "title"), "a", mstr(s, "artist"), "sid", mstr(s, "songId"), "al", mstr(s, "album")), &r); err != nil {
				return nil, err
			}
			var lines []string
			for _, m := range mlist(r, "synced") {
				t, _ := m["t"].(float64)
				lines = append(lines, "["+fmtTime(t)+"] "+mstr(m, "text"))
			}
			if len(lines) == 0 && mstr(r, "plain") != "" {
				lines = []string{mstr(r, "plain")}
			}
			if len(lines) == 0 {
				return nil, errors.New("가사를 찾지 못했습니다")
			}
			head := pick(r, "source", "note")
			head["song"] = mstr(s, "artist") + " - " + mstr(s, "title")
			return []any{textC(jsonText(head)), textC(strings.Join(lines, "\n"))}, nil
		}})

	reg(&tool{Name: "mm_play", Title: "음악 틀기 (MineMusic)",
		Desc: "MineMusic 에서 곡을 틂 (창이 없으면 열림). 사용자가 틀어 달라고 할 때만 쓸 것. " +
			"songs 를 주면 그 곡들로 재생 목록을 바꿔 start 번째부터(mode=replace), 지금 곡 다음에(mode=next) 또는 맨 뒤에(mode=queue) 넣음. list_id 를 주면 그 리스트 전체를 재생하고 창에 그 리스트 화면을 보여 줌 (리스트를 만들어 틀 때는 mm_list_edit 다음 list_id 로 부를 것).",
		Props: []prop{songsProp, {Name: "list_id", Type: "string", Desc: "리스트 전체 재생 ('my' = 내 리스트)"}, {Name: "start", Type: "integer", Desc: "몇 번째 곡부터 (0부터, 기본 0)"},
			{Name: "mode", Type: "string", Enum: []string{"replace", "next", "queue"}}, pNightOK},
		run: mmPlay})

	reg(&tool{Name: "mm_control", Title: "MineMusic 재생 조작",
		Desc: "지금 재생 조작 (화면 안 플레이어를 직접). action: play·pause·toggle·next·prev·seek(value=초 또는 m:ss)·seek_by(±초)·volume(0~100)·mute(true/false)·shuffle(true/false)·repeat(all|one|off)·" +
			"eq(flat·bass·vocal·treble·earphone·speaker·rock·night)·normalize(음량 평준화 true/false)·sleep(분 뒤 멈춤, end=이 곡 끝나면, 0=끔)·jump(재생 목록 번호로)·remove(재생 목록에서 번호 빼기)·clear_queue(넣어 둔 곡 비우기)·" +
			"queue(재생 목록 보기)·similar(지금 곡 또는 song 과 비슷한 곡 라디오)·mv(뮤직비디오를 TubeDeck 으로)·lyrics_big(큰 가사 화면 true/false)·station(라디오 방송 id)·stop_radio·tab(top100·genre·search·my·lm·hist·onair 화면)·state.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"play", "pause", "toggle", "next", "prev", "seek", "seek_by", "volume", "mute", "shuffle", "repeat", "eq", "normalize", "sleep",
			"jump", "remove", "clear_queue", "queue", "similar", "mv", "lyrics_big", "station", "stop_radio", "tab", "state"}},
			{Name: "value", Type: "string"}, {Name: "song", Type: "object", Desc: "similar·mv 에 쓸 곡 {title, artist}"}, pNightOK},
		Required: []string{"action"},
		run:      func(a argMap) ([]any, error) { return playerControl(appMM, a) }})

	reg(&tool{Name: "mm_status", Title: "MineMusic 지금 재생 상태", ReadOnly: true,
		Desc: "지금 곡(제목·가수)·위치·재생 여부·볼륨·반복/섞기·지금 가사 줄, 다음 곡 몇 개.",
		run:  mmStatus})

	reg(&tool{Name: "mm_history", Title: "MineMusic 들은 기록", ReadOnly: true,
		Desc:  "들은 기록 돌아보기: 많이 들은 곡·가수, 들은 횟수.",
		Props: []prop{{Name: "range", Type: "string", Enum: []string{"week", "month", "year", "all"}, Desc: "기본 month"}},
		run: func(a argMap) ([]any, error) {
			rg := a.str("range")
			if rg == "" {
				rg = "month"
			}
			var r map[string]any
			if err := appMM.getJSON("/api/history"+q("range", rg), &r); err != nil {
				return nil, err
			}
			out := pick(r, "plays", "songs")
			out["range"] = rg
			for k, n := range map[string]int{"top": 50, "recent": 30} {
				arr := mlist(r, k)
				rememberSongs(arr)
				var c []map[string]any
				for _, s := range arr {
					if len(c) >= n {
						break
					}
					x := pick(s, "title", "artist", "count")
					if l, okf := s["last"].(float64); okf && l > 0 {
						if l > 1e12 {
							l /= 1000
						}
						x["last"] = time.Unix(int64(l), 0).Format("01-02 15:04")
					}
					c = append(c, x)
				}
				out[k] = c
			}
			var ar []map[string]any
			for _, x := range mlist(r, "artists") {
				if len(ar) < 20 {
					ar = append(ar, pick(x, "artist", "count"))
				}
			}
			out["artists"] = ar
			return ok(out)
		}})
}

func mmListEdit(a argMap) ([]any, error) {
	op, id, name := a.str("op"), a.str("id"), a.str("name")
	var songs []map[string]any
	for _, s := range a.objs("songs") {
		fs, err := fullSong(s)
		if err != nil {
			return nil, err
		}
		songs = append(songs, fs)
	}
	ls, err := mmLists()
	if err != nil {
		return nil, err
	}
	curName := ""
	for _, l := range ls {
		if mstr(l, "id") == id || (id == "" && name != "" && mstr(l, "name") == name && op != "create" && op != "rename") {
			id, curName = mstr(l, "id"), mstr(l, "name")
		}
	}
	if op != "create" && curName == "" {
		var names []string
		for _, l := range ls {
			names = append(names, mstr(l, "id")+"="+mstr(l, "name"))
		}
		return nil, fmt.Errorf("리스트를 찾지 못했습니다 (id). 있는 리스트: %s", strings.Join(names, ", "))
	}
	call := func(op, id, name string, s []map[string]any) (map[string]any, error) {
		if s == nil {
			s = []map[string]any{}
		}
		var r map[string]any
		err := appMM.postJSON("/api/lists/op", map[string]any{"op": op, "id": id, "name": name, "songs": s}, &r)
		return r, err
	}
	var r map[string]any
	msg := ""
	switch op {
	case "create":
		if name == "" {
			return nil, errors.New("새 리스트 이름(name)이 필요합니다")
		}
		r, err = call("create", "", name, songs)
		msg = fmt.Sprintf("리스트 '%s'을(를) 만들었습니다 (%d곡)", name, len(songs))
	case "add", "remove", "set":
		cur, err2 := mmListSongs(id)
		if err2 != nil {
			return nil, err2
		}
		var next []map[string]any
		switch op {
		case "add":
			seen := map[string]bool{}
			for _, s := range cur {
				seen[songKey(s)] = true
			}
			next = cur
			n := 0
			for _, s := range songs {
				if !seen[songKey(s)] {
					seen[songKey(s)] = true
					next = append(next, s)
					n++
				}
			}
			msg = fmt.Sprintf("'%s'에 %d곡 넣었습니다 (모두 %d곡)", curName, n, len(next))
		case "remove":
			drop := map[string]bool{}
			for _, s := range songs {
				drop[songKey(s)] = true
				drop["t:"+strings.ToLower(mstr(s, "title"))+"|"+strings.ToLower(mstr(s, "artist"))] = true
			}
			for _, s := range cur {
				if !drop[songKey(s)] && !drop["t:"+strings.ToLower(mstr(s, "title"))+"|"+strings.ToLower(mstr(s, "artist"))] {
					next = append(next, s)
				}
			}
			msg = fmt.Sprintf("'%s'에서 %d곡 뺐습니다 (남은 %d곡)", curName, len(cur)-len(next), len(next))
		case "set":
			if len(songs) == 0 {
				return nil, errors.New("set 에는 새 곡 목록(songs)이 필요합니다. 리스트를 지우려면 op=delete")
			}
			if len(songs) < len(cur)/2 {
				if err := needConfirm(a, fmt.Sprintf("리스트 '%s'를 %d곡 → %d곡으로 바꿉니다 (빠지는 곡이 많음)", curName, len(cur), len(songs))); err != nil {
					return nil, err
				}
			}
			next = songs
			msg = fmt.Sprintf("'%s'을(를) %d곡으로 바꿨습니다", curName, len(next))
		}
		r, err = call("set", id, "", next)
	case "rename":
		if name == "" {
			return nil, errors.New("새 이름(name)이 필요합니다")
		}
		r, err = call("rename", id, name, nil)
		msg = fmt.Sprintf("'%s' → '%s'", curName, name)
	case "delete":
		cur, _ := mmListSongs(id)
		if err := needConfirm(a, fmt.Sprintf("MineMusic 리스트 '%s'(%d곡)을 지웁니다. 음악 파일은 그대로지만 리스트는 되돌릴 수 없습니다.", curName, len(cur))); err != nil {
			return nil, err
		}
		r, err = call("delete", id, "", nil)
		msg = fmt.Sprintf("리스트 '%s'을(를) 지웠습니다", curName)
	default:
		return nil, errors.New("op 는 create·add·remove·set·rename·delete 중 하나")
	}
	if err != nil {
		return nil, err
	}
	out := map[string]any{"result": msg}
	if nid := mstr(r, "id"); nid != "" && op == "create" {
		id = nid
	}
	if op != "delete" {
		out["id"] = id
	}
	// 창이 열려 있으면 고친 리스트 화면을 보여 줌 (닫혀 있으면 보내지 않음: 보내면 창이 열림)
	if appMM.uiOpen() {
		if op == "delete" {
			uiCall(appMM, "main", "reloadLists", nil, false, 10*time.Second)
		} else if _, err := uiCall(appMM, "main", "showList", map[string]any{"id": id}, false, 10*time.Second); err == nil {
			out["shown"] = "MineMusic 창에 이 리스트를 띄웠습니다"
		}
	}
	return ok(out)
}

func mmPlay(a argMap) ([]any, error) {
	var songs []map[string]any
	for _, s := range a.objs("songs") {
		fs, err := fullSong(s)
		if err != nil {
			return nil, err
		}
		songs = append(songs, fs)
	}
	queue := map[string]any{"id": "mcp", "title": "Claude가 고른 곡", "kind": "now"}
	if lid := a.str("list_id"); lid != "" {
		arr, err := mmListSongs(lid)
		if err != nil {
			return nil, err
		}
		if len(arr) == 0 {
			return nil, errors.New("리스트가 비어 있습니다")
		}
		songs = arr
		name := lid
		if ls, err := mmLists(); err == nil {
			for _, l := range ls {
				if mstr(l, "id") == lid {
					name = mstr(l, "name")
				}
			}
		}
		qid := "list:" + lid
		if lid == "my" {
			qid = "my"
		}
		queue = map[string]any{"id": qid, "title": name, "kind": "my"}
	}
	if len(songs) == 0 {
		return nil, errors.New("틀 곡(songs) 또는 리스트(list_id)가 필요합니다")
	}
	if err := nightCheck(a, "음악을"); err != nil {
		return nil, err
	}
	mode := a.str("mode")
	if mode == "next" || mode == "queue" {
		if appMM.up() == "" || !appMM.uiOpen() {
			mode = "replace" // 재생 중인 것이 없으면 그냥 틂
		} else {
			list := songs
			if mode == "next" { // '다음에'는 앞에 넣은 곡이 바로 다음: 거꾸로 넣어 순서 지킴
				list = make([]map[string]any, len(songs))
				for i := range songs {
					list[i] = songs[len(songs)-1-i]
				}
			}
			if _, err := uiCall(appMM, "main", "enqueue", map[string]any{"songs": list, "next": mode == "next"}, false, 15*time.Second); err != nil {
				return nil, err
			}
			return ok(fmt.Sprintf("%d곡을 %s 넣었습니다", len(songs), map[string]string{"next": "지금 곡 다음에", "queue": "재생 목록 맨 뒤에"}[mode]))
		}
	}
	st := max(0, min(a.int("start", 0), len(songs)-1))
	wasOpen := appMM.up() != "" && appMM.uiOpen()
	if _, err := uiCall(appMM, "main", "load", map[string]any{"songs": songs, "queue": queue, "i": st}, true, 20*time.Second); err != nil {
		return nil, err
	}
	if lid := a.str("list_id"); lid != "" { // 리스트를 틀면 그 리스트 화면도 함께
		uiCall(appMM, "main", "showList", map[string]any{"id": lid}, false, 10*time.Second)
	}
	msg := fmt.Sprintf("MineMusic 에서 '%s - %s'부터 %d곡을 틉니다", mstr(songs[st], "artist"), mstr(songs[st], "title"), len(songs))
	if !wasOpen {
		msg += " (창이 닫혀 있어서 새로 열었습니다. 소리가 나기까지 몇 초 걸릴 수 있음)"
	}
	return ok(msg)
}

func mmStatus(a argMap) ([]any, error) {
	if appMM.up() == "" {
		return ok(map[string]any{"open": false, "note": "MineMusic 이 꺼져 있습니다"})
	}
	r, err := uiCall(appMM, "main", "state", nil, false, 10*time.Second)
	if errors.Is(err, errNoWindow) {
		return ok(map[string]any{"open": false, "note": "MineMusic 창이 닫혀 있어 재생 중인 것이 없습니다"})
	}
	if err != nil {
		return nil, err
	}
	delete(r, "eqPresets")
	if q, err := uiCall(appMM, "main", "queue", map[string]any{"from": r["index"], "n": 6}, false, 10*time.Second); err == nil {
		var nx []map[string]any
		for _, it := range mlist(q, "items") {
			if now, _ := it["now"].(bool); !now {
				nx = append(nx, pick(it, "i", "title", "artist"))
			}
		}
		r["next"] = nx
	}
	r["open"] = true
	return ok(fmtPlayerState(r))
}
