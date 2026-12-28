package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errNotLoggedIn = errors.New("로그인이 필요합니다")

// 로그인해서 물었는데 유튜브가 '로그인 안 된 사람'으로 답함 = 저장해 둔 유튜브 로그인이 풀림 (12-28: 구독 피드·알림이 말없이 비어 있던 것)
var errLoginExpired = errors.New("유튜브 로그인이 풀렸어요. 설정에서 다시 로그인해 주세요")

func ytLoggedOut(j map[string]any) bool {
	rc, _ := j["responseContext"].(map[string]any)
	m, _ := rc["mainAppWebResponseContext"].(map[string]any)
	lo, _ := m["loggedOut"].(bool)
	return lo
}

func reqCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 25*time.Second)
}

func registerBrowseHandlers(mux *http.ServeMux) {
	// 홈: 로그인하면 내 추천, 아니면 한국 인기/추천 피드. token=칩 또는 다음 페이지
	mux.HandleFunc("/api/home", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := reqCtx(r)
		defer cancel()
		auth := loggedIn() && r.URL.Query().Get("guest") != "1"
		if tok := r.URL.Query().Get("token"); !auth && (tok == "" || strings.HasPrefix(tok, "g:")) {
			handleGuestHome(w, r, strings.TrimPrefix(tok, "g:"))
			return
		}
		var j map[string]any
		var err error
		if tok := r.URL.Query().Get("token"); tok != "" {
			j, err = itPost(ctx, "browse", map[string]any{"continuation": tok}, auth)
		} else {
			j, err = itPost(ctx, "browse", map[string]any{"browseId": "FEwhat_to_watch"}, auth)
		}
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		p := parsePage(j)
		p.Chips = parseChips(j)
		// 로그인했어도 기록이 없어 빈 홈이면 직접 꾸민 홈으로
		if len(p.Items) == 0 && r.URL.Query().Get("token") == "" {
			handleGuestHome(w, r, "")
			return
		}
		writeJSON(w, map[string]any{"items": p.Items, "cont": p.Cont, "chips": p.Chips, "contEp": "browse", "auth": true})
	})

	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := reqCtx(r)
		defer cancel()
		q := r.URL.Query()
		var j map[string]any
		var err error
		if tok := q.Get("token"); tok != "" {
			j, err = itPost(ctx, "search", map[string]any{"continuation": tok}, false)
		} else {
			body := map[string]any{"query": q.Get("q")}
			if sp := searchParams(q); sp != "" {
				body["params"] = sp
			}
			j, err = itPost(ctx, "search", body, false)
		}
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		p := parsePage(j)
		out := map[string]any{"items": p.Items, "cont": p.Cont}
		if c := jget(j, "refinements"); c != nil {
			out["related"] = c
		}
		if sc := jget(j, "contents", "twoColumnSearchResultsRenderer", "primaryContents", "sectionListRenderer", "contents", 0, "itemSectionRenderer", "contents", 0, "showingResultsForRenderer"); sc != nil {
			out["corrected"] = ytText(jget(sc, "correctedQuery"))
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("/api/suggest", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			writeJSON(w, []string{})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		u := "https://suggestqueries-clients6.youtube.com/complete/search?client=firefox&ds=yt&hl=ko&gl=kr&q=" + url.QueryEscape(q)
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		req.Header.Set("User-Agent", browserUA)
		resp, err := httpc.Do(req)
		if err != nil {
			writeJSON(w, []string{})
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var arr []any
		json.Unmarshal(b, &arr)
		var out []string
		if len(arr) > 1 {
			for _, s := range jarr(arr, 1) {
				if t, ok := s.(string); ok {
					out = append(out, t)
				}
			}
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("/api/channel", handleChannel)
	mux.HandleFunc("/api/playlist", handlePlaylist)
	mux.HandleFunc("/api/watch", handleWatchInfo)
	mux.HandleFunc("/api/more", func(w http.ResponseWriter, r *http.Request) {
		// 범용 다음 페이지: ep=browse|next|search
		ctx, cancel := reqCtx(r)
		defer cancel()
		ep := r.URL.Query().Get("ep")
		if ep != "browse" && ep != "next" && ep != "search" {
			ep = "browse"
		}
		auth := r.URL.Query().Get("auth") == "1" && loggedIn()
		j, err := itPost(ctx, ep, map[string]any{"continuation": r.URL.Query().Get("token")}, auth)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		writeJSON(w, parsePage(j))
	})
	mux.HandleFunc("/api/comments", handleComments)
	// 문제 확인용: 유튜브 원본 응답의 구조 요약
	mux.HandleFunc("/api/debug/raw", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := reqCtx(r)
		defer cancel()
		var body map[string]any
		json.Unmarshal([]byte(r.URL.Query().Get("body")), &body)
		j, err := itPost(ctx, r.URL.Query().Get("ep"), body, r.URL.Query().Get("auth") == "1")
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		writeJSON(w, j)
	})

	// 로그인 계정 피드
	mux.HandleFunc("/api/feed", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := reqCtx(r)
		defer cancel()
		kind := r.URL.Query().Get("kind")
		ids := map[string]string{"subs": "FEsubscriptions", "later": "VLWL", "liked": "VLLL", "history": "FEhistory", "playlists": "FEplaylist_aggregation"}
		id, ok := ids[kind]
		if !ok {
			http.Error(w, "bad kind", 400)
			return
		}
		var j map[string]any
		var err error
		if tok := r.URL.Query().Get("token"); tok != "" {
			j, err = itPost(ctx, "browse", map[string]any{"continuation": tok}, true)
		} else {
			j, err = itPost(ctx, "browse", map[string]any{"browseId": id}, true)
		}
		if err == nil && ytLoggedOut(j) {
			logf("구독 피드(%s): 유튜브가 로그인 안 된 것으로 답함 → 로그인이 풀림", kind)
			err = errLoginExpired
		}
		if err != nil {
			code := 502
			if errors.Is(err, errNotLoggedIn) || errors.Is(err, errLoginExpired) {
				code = 401
			}
			writeErr(w, code, err)
			return
		}
		p := parsePage(j)
		p.Chips = parseChips(j)
		writeJSON(w, p)
	})
	mux.HandleFunc("/api/guide", handleGuide)
	mux.HandleFunc("/api/shorts", handleShorts)
	mux.HandleFunc("/api/chat", handleChat)
	mux.HandleFunc("/api/chat/send", handleChatSend)
	// 로그인 계정에 좋아요·구독 (사용자가 버튼을 눌렀을 때만)
	mux.HandleFunc("/api/act/like", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ ID, Action string }
		json.NewDecoder(r.Body).Decode(&b)
		ep := map[string]string{"like": "like/like", "dislike": "like/dislike", "none": "like/removelike"}[b.Action]
		if ep == "" || !validID(b.ID) {
			http.Error(w, "bad", 400)
			return
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		if _, err := itPost(ctx, ep, map[string]any{"target": map[string]any{"videoId": b.ID}}, true); err != nil {
			code := 502
			if errors.Is(err, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, err)
			return
		}
		w.WriteHeader(204)
	})
	// 댓글·답글 쓰기 (로그인 계정으로, 사용자가 [댓글]/[답글]을 눌렀을 때만)
	mux.HandleFunc("/api/act/comment", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			Params, Text string
			Reply        bool
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" || strings.TrimSpace(b.Text) == "" {
			http.Error(w, "bad", 400)
			return
		}
		if len([]rune(b.Text)) > 10000 {
			writeErr(w, 400, errors.New("댓글은 10,000자까지 쓸 수 있습니다"))
			return
		}
		if !loggedIn() {
			writeErr(w, 401, errNotLoggedIn)
			return
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		ep, body := "comment/create_comment", map[string]any{"commentText": b.Text, "createCommentParams": b.Params}
		if b.Reply {
			ep, body = "comment/create_comment_reply", map[string]any{"commentText": b.Text, "createReplyParams": b.Params}
		}
		j, err := itPost(ctx, ep, body, true)
		if err != nil {
			code := 502
			if errors.Is(err, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, err)
			return
		}
		if st := jstr(j, "actionResult", "status"); st != "" && st != "STATUS_SUCCEEDED" {
			msg := ytText(jget(j, "actionResult", "feedback"))
			if msg == "" {
				msg = "YouTube가 댓글을 받지 않았습니다 (" + st + ")"
			}
			writeErr(w, 502, errors.New(msg))
			return
		}
		cs, _, _, _ := parseComments(j)
		var c any
		if len(cs) > 0 {
			c = cs[0]
		}
		writeJSON(w, map[string]any{"comment": c})
	})
	// 댓글 수정·삭제·신고 (로그인 계정으로, 사용자가 메뉴에서 고르고 확인했을 때만)
	cmAct := func(w http.ResponseWriter, r *http.Request, ep string, body map[string]any) (map[string]any, bool) {
		if !loggedIn() {
			writeErr(w, 401, errNotLoggedIn)
			return nil, false
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		j, err := itPost(ctx, ep, body, true)
		if err != nil {
			code := 502
			if errors.Is(err, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, err)
			return nil, false
		}
		if st := jstr(j, "actionResult", "status"); st != "" && st != "STATUS_SUCCEEDED" {
			msg := ytText(jget(j, "actionResult", "feedback"))
			if msg == "" {
				msg = "YouTube가 받지 않았습니다 (" + st + ")"
			}
			writeErr(w, 502, errors.New(msg))
			return nil, false
		}
		return j, true
	}
	mux.HandleFunc("/api/act/comment/edit", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Params, Text string
			Reply        bool
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" || strings.TrimSpace(b.Text) == "" {
			http.Error(w, "bad", 400)
			return
		}
		ep, body := "comment/update_comment", map[string]any{"commentText": b.Text, "updateCommentParams": b.Params}
		if b.Reply {
			ep, body = "comment/update_comment_reply", map[string]any{"replyText": b.Text, "updateReplyParams": b.Params}
		}
		if j, ok := cmAct(w, r, ep, body); ok {
			cs, _, _, _ := parseComments(j)
			var c any
			if len(cs) > 0 {
				c = cs[0]
			}
			writeJSON(w, map[string]any{"comment": c})
		}
	})
	mux.HandleFunc("/api/act/comment/delete", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Action string }
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Action == "" {
			http.Error(w, "bad", 400)
			return
		}
		if _, ok := cmAct(w, r, "comment/perform_comment_action", map[string]any{"actions": []string{b.Action}}); ok {
			w.WriteHeader(204)
		}
	})
	registerReportFlow(mux)
	// 신고(예전 방식): 먼저 유튜브의 신고 사유 목록을 받아 보여 주고, 고른 사유로 보냄
	mux.HandleFunc("/api/act/comment/reportform", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Params string
			Panel  bool
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" {
			http.Error(w, "bad", 400)
			return
		}
		if !loggedIn() {
			writeErr(w, 401, errNotLoggedIn)
			return
		}
		// 신고 사유 받기 (읽기만 함). 새 방식(패널)은 get_panel, 예전 방식은 flag/get_form. 안 되면 다른 쪽도 시도
		ctx, cancel := reqCtx(r)
		defer cancel()
		tries := []struct {
			ep   string
			body map[string]any
		}{{"flag/get_form", map[string]any{"params": b.Params}}}
		if b.Panel {
			tries = append([]struct {
				ep   string
				body map[string]any
			}{{"get_panel", map[string]any{"panelId": "PAabuse_report", "params": b.Params}}}, tries...)
		}
		var j map[string]any
		var lastErr error
		diag := map[string]any{}
		for _, t := range tries {
			jj, err := itPost(ctx, t.ep, t.body, true)
			if err != nil {
				lastErr = err
				diag[t.ep] = map[string]any{"error": err.Error()}
				continue
			}
			diag[t.ep] = jj
			if findKey(jj, "flagAction", 0) != nil || findKey(jj, "optionSelectableItemRenderer", 0) != nil || findKey(jj, "reportFormModalRenderer", 0) != nil {
				j = jj
				break
			}
			if j == nil {
				j = jj
			}
		}
		_ = diag
		if j == nil {
			code := 502
			if errors.Is(lastErr, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, lastErr)
			return
		}
		type opt struct {
			Label  string `json:"label"`
			Action string `json:"action"`
		}
		var opts []opt
		seen := map[string]bool{}
		var walk func(any, int)
		walk = func(x any, d int) {
			if d > 50 {
				return
			}
			switch t := x.(type) {
			case []any:
				for _, v := range t {
					walk(v, d+1)
				}
			case map[string]any:
				for _, k := range sortedKeys(t) {
					v := t[k]
					if k == "optionSelectableItemRenderer" {
						label := ytText(jget(v, "text"))
						if a, ok := findKey(v, "flagAction", 0).(string); ok && a != "" && label != "" && !seen[a] {
							seen[a] = true
							opts = append(opts, opt{label, a})
						}
						continue
					}
					walk(v, d+1)
				}
			}
		}
		walk(j, 0)
		title := ""
		if t := findKey(j, "title", 0); t != nil {
			title = ytText(t)
		}
		writeJSON(w, map[string]any{"title": title, "options": opts})
	})
	mux.HandleFunc("/api/act/comment/report", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Action string }
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Action == "" {
			http.Error(w, "bad", 400)
			return
		}
		if _, ok := cmAct(w, r, "flag/flag", map[string]any{"action": b.Action}); ok {
			w.WriteHeader(204)
		}
	})
	mux.HandleFunc("/api/act/sub", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			ID string
			On bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		if !reUCID.MatchString(b.ID) {
			http.Error(w, "bad", 400)
			return
		}
		ep := "subscription/unsubscribe"
		if b.On {
			ep = "subscription/subscribe"
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		if _, err := itPost(ctx, ep, map[string]any{"channelIds": []string{b.ID}}, true); err != nil {
			code := 502
			if errors.Is(err, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, err)
			return
		}
		w.WriteHeader(204)
	})
	// 구독 채널 새 영상 알림 (전체·맞춤설정·없음): 사용자가 🔔 메뉴에서 골랐을 때만
	mux.HandleFunc("/api/act/notif", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ Params string }
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" || len(b.Params) > 1000 {
			http.Error(w, "bad", 400)
			return
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		// 유튜브 웹처럼 받은 값 그대로 보냄. 유튜브가 브라우저 보안 확인을 요구하면 400으로 거절됨 → 화면에서 유튜브로 안내
		_, err := itPost(ctx, "notification/modify_channel_preference", map[string]any{"params": b.Params}, true)
		if err != nil {
			var ie *itError
			if errors.As(err, &ie) {
				body := ie.Body
				if len(body) > 600 {
					body = body[:600]
				}
				logf("알림 설정 거절: %s", strings.Join(strings.Fields(body), " "))
			}
		}
		if err != nil {
			logf("알림 설정 실패: %v (params %d자)", err, len(b.Params))
			code := 502
			if errors.Is(err, errNotLoggedIn) {
				code = 401
			}
			writeErr(w, code, err)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/localsubs", handleLocalSubsFeed)
}

// ---------------- 검색 필터 → sp 파라미터(protobuf) ----------------
// sort: relevance|date|views|rating  type: video|channel|playlist|short|movie
// date: hour|today|week|month|year  dur: short(<3분)|medium(3~20분)|long(>20분)  feat: live,4k,hd,cc,hdr (쉼표)
func searchParams(q url.Values) string {
	var filt []byte
	put := func(field int, v int) {
		filt = append(filt, byte(field<<3))
		filt = appendVarint(filt, v)
	}
	switch q.Get("date") {
	case "hour":
		put(1, 1)
	case "today":
		put(1, 2)
	case "week":
		put(1, 3)
	case "month":
		put(1, 4)
	case "year":
		put(1, 5)
	}
	switch q.Get("type") {
	case "video":
		put(2, 1)
	case "channel":
		put(2, 2)
	case "playlist":
		put(2, 3)
	case "movie":
		put(2, 4)
	case "short":
		put(2, 9)
	}
	switch q.Get("dur") {
	case "short":
		put(3, 4)
	case "medium":
		put(3, 5)
	case "long":
		put(3, 2)
	}
	for _, f := range strings.Split(q.Get("feat"), ",") {
		switch f {
		case "hd":
			put(4, 1)
		case "cc":
			put(5, 1)
		case "live":
			put(8, 1)
		case "4k":
			put(14, 1)
		case "hdr":
			filt = append(filt, 0xc8, 0x01, 0x01) // field 25
		}
	}
	var out []byte
	switch q.Get("sort") {
	case "rating":
		out = append(out, 0x08, 1)
	case "date":
		out = append(out, 0x08, 2)
	case "views":
		out = append(out, 0x08, 3)
	}
	if len(filt) > 0 {
		out = append(out, 0x12)
		out = appendVarint(out, len(filt))
		out = append(out, filt...)
	}
	if len(out) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(out)
}

func appendVarint(b []byte, v int) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// ---------------- 채널 ----------------

type ChannelInfo struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Avatar   string `json:"avatar,omitempty"`
	Banner   string `json:"banner,omitempty"`
	Handle   string `json:"handle,omitempty"`
	Subs     string `json:"subs,omitempty"`
	Videos   string `json:"videos,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Verified bool   `json:"verified,omitempty"`
	Tabs     []Chip `json:"tabs,omitempty"` // title + token(=params)
}

var channelTabParams = map[string]string{
	"videos":    "EgZ2aWRlb3PyBgQKAjoA",
	"shorts":    "EgZzaG9ydHPyBgUKA5oBAA==",
	"streams":   "EgdzdHJlYW1z8gYECgJ6AA==",
	"playlists": "EglwbGF5bGlzdHPyBgQKAkIA",
	"search":    "EgZzZWFyY2jyBgQKAloA",
}

var reUCID = regexp.MustCompile(`^UC[\w-]{22}$`)

func resolveChannelID(ctx context.Context, id string) (string, error) {
	if reUCID.MatchString(id) {
		return id, nil
	}
	u := id
	if strings.HasPrefix(id, "@") {
		u = ytOrigin + "/" + id
	} else if !strings.HasPrefix(id, "http") {
		u = ytOrigin + "/" + strings.TrimPrefix(id, "/")
	}
	j, err := itPost(ctx, "navigation/resolve_url", map[string]any{"url": u}, false)
	if err != nil {
		return "", err
	}
	if b := jstr(j, "endpoint", "browseEndpoint", "browseId"); b != "" {
		return b, nil
	}
	return "", errors.New("채널을 찾지 못했습니다")
}

func handleChannel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	q := r.URL.Query()
	if tok := q.Get("token"); tok != "" {
		j, err := itPost(ctx, "browse", map[string]any{"continuation": tok}, false)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		p := parsePage(j)
		writeJSON(w, map[string]any{"items": p.Items, "cont": p.Cont})
		return
	}
	id, err := resolveChannelID(ctx, q.Get("id"))
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	tab := q.Get("tab")
	if tab == "" {
		tab = "videos"
	}
	body := map[string]any{"browseId": id}
	if p, ok := channelTabParams[tab]; ok {
		body["params"] = p
	}
	if tab == "search" {
		body["query"] = q.Get("q")
	}
	j, err := itPost(ctx, "browse", body, false)
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	info := parseChannelHeader(j)
	if info.ID == "" {
		info.ID = id
	}
	// 선택된 탭 내용만 훑기
	var content any
	for _, t := range jarr(j, "contents", "twoColumnBrowseResultsRenderer", "tabs") {
		tr := jget(t, "tabRenderer")
		if tr == nil {
			tr = jget(t, "expandableTabRenderer")
		}
		if sel, _ := jget(tr, "selected").(bool); sel {
			content = jget(tr, "content")
		}
	}
	if content == nil {
		content = j
	}
	p := parsePage(content)
	for i := range p.Items {
		if p.Items[i].Channel == "" && p.Items[i].Type != "channel" {
			p.Items[i].Channel = info.Title
			p.Items[i].ChannelID = info.ID
			p.Items[i].ChannelAvatar = info.Avatar
		}
	}
	writeJSON(w, map[string]any{"channel": info, "items": p.Items, "cont": p.Cont, "chips": parseChips(content), "tab": tab})
}

func parseChannelHeader(j map[string]any) ChannelInfo {
	var c ChannelInfo
	md := jget(j, "metadata", "channelMetadataRenderer")
	c.ID = jstr(md, "externalId")
	c.Title = jstr(md, "title")
	c.Avatar = smallAvatar(bestThumb(jget(md, "avatar")))
	c.Desc = jstr(md, "description")
	ph := jget(j, "header", "pageHeaderRenderer", "content", "pageHeaderViewModel")
	if ph != nil {
		if t := jstr(ph, "title", "dynamicTextViewModel", "text", "content"); t != "" {
			c.Title = t
		}
		c.Verified = jget(ph, "title", "dynamicTextViewModel", "text", "attachmentRuns") != nil
		if a := bestThumb(jget(ph, "image", "decoratedAvatarViewModel", "avatar", "avatarViewModel", "image")); a != "" {
			c.Avatar = a
		}
		c.Banner = bestThumb(jget(ph, "banner", "imageBannerViewModel", "image"))
		for _, row := range jarr(ph, "metadata", "contentMetadataViewModel", "metadataRows") {
			for _, p := range jarr(row, "metadataParts") {
				t := jstr(p, "text", "content")
				switch {
				case strings.HasPrefix(t, "@"):
					c.Handle = t
				case strings.Contains(t, "구독자") || strings.Contains(strings.ToLower(t), "subscriber"):
					c.Subs = t
				case strings.Contains(t, "동영상") || strings.Contains(strings.ToLower(t), "video"):
					c.Videos = t
				}
			}
		}
		if d := jstr(ph, "description", "descriptionPreviewViewModel", "description", "content"); d != "" && c.Desc == "" {
			c.Desc = d
		}
	}
	if h := jget(j, "header", "c4TabbedHeaderRenderer"); h != nil {
		if c.Title == "" {
			c.Title = jstr(h, "title")
		}
		if c.Avatar == "" {
			c.Avatar = bestThumb(jget(h, "avatar"))
		}
		if c.Banner == "" {
			c.Banner = bestThumb(jget(h, "banner"))
		}
		if c.Subs == "" {
			c.Subs = ytText(jget(h, "subscriberCountText"))
		}
		if c.Handle == "" {
			c.Handle = ytText(jget(h, "channelHandleText"))
		}
	}
	for _, t := range jarr(j, "contents", "twoColumnBrowseResultsRenderer", "tabs") {
		tr := jget(t, "tabRenderer")
		title := jstr(tr, "title")
		u := jstr(tr, "endpoint", "commandMetadata", "webCommandMetadata", "url")
		key := u[strings.LastIndex(u, "/")+1:]
		if _, ok := channelTabParams[key]; ok && key != "search" {
			sel, _ := jget(tr, "selected").(bool)
			c.Tabs = append(c.Tabs, Chip{Title: title, Token: key, Selected: sel})
		}
	}
	return c
}

func smallAvatar(u string) string { return u }

// ---------------- 재생목록 ----------------

func handlePlaylist(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	q := r.URL.Query()
	auth := loggedIn()
	if tok := q.Get("token"); tok != "" {
		j, err := itPost(ctx, "browse", map[string]any{"continuation": tok}, auth)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		writeJSON(w, parsePage(j))
		return
	}
	id := q.Get("id")
	if strings.HasPrefix(id, "RD") { // 믹스는 재생 목록 패널로만 열 수 있다
		body := map[string]any{"playlistId": id}
		if v := q.Get("v"); v != "" {
			body["videoId"] = v
		}
		// '내 믹스'처럼 계정마다 다른 믹스는 로그인해야 목록이 옴 (영상 화면과 같게 로그인으로, 안 되면 로그인 없이)
		j, err := itPost(ctx, "next", body, auth)
		pl := jget(j, "contents", "twoColumnWatchNextResults", "playlist", "playlist")
		if (err != nil || pl == nil) && auth {
			if j2, err2 := itPost(ctx, "next", body, false); err2 == nil {
				if pl2 := jget(j2, "contents", "twoColumnWatchNextResults", "playlist", "playlist"); pl2 != nil {
					j, err, pl = j2, nil, pl2
				}
			}
		}
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		p := parsePage(jget(pl, "contents"))
		writeJSON(w, map[string]any{"title": jstr(pl, "title"), "owner": ytText(jget(pl, "ownerName")), "items": p.Items, "mix": true})
		return
	}
	j, err := itPost(ctx, "browse", map[string]any{"browseId": "VL" + id}, auth)
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	p := parsePage(jget(j, "contents"))
	title, owner, stats, desc, thumb := "", "", "", "", ""
	if ph := jget(j, "header", "pageHeaderRenderer", "content", "pageHeaderViewModel"); ph != nil {
		title = jstr(ph, "title", "dynamicTextViewModel", "text", "content")
		for _, row := range jarr(ph, "metadata", "contentMetadataViewModel", "metadataRows") {
			for _, pt := range jarr(row, "metadataParts") {
				t := jstr(pt, "text", "content")
				if t == "" {
					t = jstr(pt, "avatarStack", "avatarStackViewModel", "text", "content")
				}
				if owner == "" {
					owner = strings.TrimPrefix(t, "작성자: ")
				} else if t != "" {
					if stats != "" {
						stats += " · "
					}
					stats += t
				}
			}
		}
		desc = jstr(ph, "description", "descriptionPreviewViewModel", "description", "content")
		thumb = bestThumb(jget(ph, "heroImage", "contentPreviewImageViewModel", "image"))
	}
	if h := jget(j, "header", "playlistHeaderRenderer"); h != nil {
		title = ytText(jget(h, "title"))
		owner = ytText(jget(h, "ownerText"))
		stats = ytText(jget(h, "numVideosText"))
		desc = ytText(jget(h, "descriptionText"))
	}
	if title == "" {
		title = jstr(j, "metadata", "playlistMetadataRenderer", "title")
	}
	if thumb == "" && len(p.Items) > 0 {
		thumb = p.Items[0].Thumb
	}
	writeJSON(w, map[string]any{"title": title, "owner": owner, "stats": stats, "desc": desc, "thumb": thumb, "items": p.Items, "cont": p.Cont})
}

// ---------------- 영상 정보(제목·채널·설명·추천) ----------------

type WatchInfo struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Views       string     `json:"views"`
	ViewsShort  string     `json:"viewsShort,omitempty"`
	Date        string     `json:"date"`
	DateRel     string     `json:"dateRel,omitempty"`
	Likes       string     `json:"likes,omitempty"`
	Desc        string     `json:"desc"`
	Channel     string     `json:"channel"`
	ChannelID   string     `json:"channelId"`
	Avatar      string     `json:"avatar"`
	Subs        string     `json:"subs"`
	Verified    bool       `json:"verified,omitempty"`
	Related     []Item     `json:"related"`
	RelatedCont string     `json:"relatedCont,omitempty"`
	CommentsTok string     `json:"commentsToken,omitempty"`
	CommentsCnt string     `json:"commentsCount,omitempty"`
	Playlist    any        `json:"playlist,omitempty"`
	Live        bool       `json:"live,omitempty"`
	LikeStatus  string     `json:"likeStatus,omitempty"` // LIKE | DISLIKE | INDIFFERENT (로그인 시)
	Subscribed  bool       `json:"subscribed,omitempty"`
	Auth        bool       `json:"auth,omitempty"`
	ChatToken   string     `json:"chatToken,omitempty"`
	ChatReplay  bool       `json:"chatReplay,omitempty"`
	Members     bool       `json:"members,omitempty"` // 채널 회원 전용 영상
	Join        string     `json:"join,omitempty"`    // 채널 멤버십 "가입" 버튼 글자 (멤버십이 있는 채널만)
	Notif       *NotifInfo `json:"notif,omitempty"`   // 구독 중인 채널의 새 영상 알림 설정 (로그인 시)
}

// 구독 채널 알림: 전체 · 맞춤설정 · 없음
type NotifOpt struct {
	Kind   string `json:"kind"` // all | personal | none
	Label  string `json:"label"`
	Params string `json:"params"`
}
type NotifInfo struct {
	Cur  string     `json:"cur"`
	Opts []NotifOpt `json:"opts"`
}

func notifKind(icon string) string {
	switch {
	case strings.Contains(icon, "ACTIVE"):
		return "all"
	case strings.Contains(icon, "OFF"):
		return "none"
	case strings.Contains(icon, "NOTIFICATION"):
		return "personal"
	}
	return ""
}

// 시청 화면 응답에서 알림 설정 메뉴(유튜브의 🔔 버튼)를 찾음
func parseNotif(v any) *NotifInfo {
	ni := &NotifInfo{}
	seen := map[string]bool{}
	var walk func(x any, d int)
	walk = func(x any, d int) {
		if d > 30 {
			return
		}
		switch t := x.(type) {
		case map[string]any:
			for k, y := range t {
				switch k {
				case "subscriptionNotificationToggleButtonRenderer":
					cur := jget(y, "currentStateId")
					for _, st := range jarr(y, "states") {
						if fmtAny(jget(st, "stateId")) == fmtAny(cur) {
							if kd := notifKind(jstr(st, "state", "buttonRenderer", "icon", "iconType")); kd != "" {
								ni.Cur = kd
							}
						}
					}
				case "menuServiceItemRenderer", "listItemViewModel":
					ep := findKey(y, "modifyChannelNotificationPreferenceEndpoint", 0)
					prm := jstr(ep, "params")
					if prm == "" || seen[prm] {
						break
					}
					icon := jstr(y, "icon", "iconType")
					if icon == "" {
						icon, _ = findKey(y, "imageName", 0).(string)
					}
					kd := notifKind(icon)
					lbl := ytText(jget(y, "text"))
					if lbl == "" {
						lbl = jstr(y, "title", "content")
					}
					if kd == "" {
						switch lbl {
						case "전체", "All":
							kd = "all"
						case "맞춤설정", "Personalized":
							kd = "personal"
						case "없음", "None":
							kd = "none"
						}
					}
					if kd == "" {
						break
					}
					seen[prm] = true
					ni.Opts = append(ni.Opts, NotifOpt{Kind: kd, Label: lbl, Params: prm})
					if sel, _ := jget(y, "isSelected").(bool); sel {
						ni.Cur = kd
					}
				}
				walk(y, d+1)
			}
		case []any:
			for _, y := range t {
				walk(y, d+1)
			}
		}
	}
	walk(v, 0)
	if len(ni.Opts) == 0 {
		return nil
	}
	if ni.Cur == "" {
		ni.Cur = "personal"
	}
	return ni
}

func fmtAny(v any) string { b, _ := json.Marshal(v); return string(b) }

func handleWatchInfo(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	id := r.URL.Query().Get("id")
	body := map[string]any{"videoId": id}
	if l := r.URL.Query().Get("list"); l != "" {
		body["playlistId"] = l
	}
	auth := loggedIn()
	j, err := itPost(ctx, "next", body, auth)
	if err != nil && auth {
		auth = false
		j, err = itPost(ctx, "next", body, false)
	}
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	wi := parseWatch(id, j)
	if auth {
		wi.Auth = true
		if v, ok := findKey(j, "likeStatus", 0).(string); ok {
			wi.LikeStatus = v
		}
		if e := findKey(j, "subscriptionStateEntity", 0); e != nil {
			wi.Subscribed, _ = jget(e, "subscribed").(bool)
		} else if v, ok := findKey(jget(j, "contents"), "subscribed", 0).(bool); ok {
			wi.Subscribed = v
		}
		if wi.Subscribed {
			for _, c := range jarr(j, "contents", "twoColumnWatchNextResults", "results", "results", "contents") {
				if sec := jget(c, "videoSecondaryInfoRenderer"); sec != nil {
					wi.Notif = parseNotif(sec)
				}
			}
			if wi.Notif == nil {
				wi.Notif = parseNotif(jget(j, "frameworkUpdates"))
			}
		}
	}
	writeJSON(w, wi)
}

func parseWatch(id string, j map[string]any) WatchInfo {
	wi := WatchInfo{ID: id}
	for _, c := range jarr(j, "contents", "twoColumnWatchNextResults", "results", "results", "contents") {
		if p := jget(c, "videoPrimaryInfoRenderer"); p != nil {
			wi.Title = ytText(jget(p, "title"))
			wi.Views = ytText(jget(p, "viewCount", "videoViewCountRenderer", "viewCount"))
			wi.ViewsShort = ytText(jget(p, "viewCount", "videoViewCountRenderer", "shortViewCount"))
			wi.Members = hasMembersBadge(jget(p, "badges")) || hasMembersBadge(jget(p, "superTitleLink"))
			if live, _ := jget(p, "viewCount", "videoViewCountRenderer", "isLive").(bool); live {
				wi.Live = true
			}
			wi.Date = ytText(jget(p, "dateText"))
			wi.DateRel = ytText(jget(p, "relativeDateText"))
			if lb := findKey(p, "likeButtonViewModel", 0); lb != nil {
				if t := jstr(findKey(lb, "defaultButtonViewModel", 0), "buttonViewModel", "title"); t != "" {
					wi.Likes = t
				}
			}
		}
		if s := jget(c, "videoSecondaryInfoRenderer"); s != nil {
			o := jget(s, "owner", "videoOwnerRenderer")
			wi.Channel = ytText(jget(o, "title"))
			wi.ChannelID = jstr(o, "navigationEndpoint", "browseEndpoint", "browseId")
			wi.Avatar = bestThumb(jget(o, "thumbnail"))
			wi.Subs = ytText(jget(o, "subscriberCountText"))
			if mb := jget(o, "membershipButton"); mb != nil {
				t := jstr(findKey(mb, "buttonViewModel", 0), "title")
				if t == "" {
					t = ytText(jget(mb, "buttonRenderer", "text"))
				}
				if t == "" {
					t = "가입"
				}
				wi.Join = t
			}
			for _, b := range jarr(o, "badges") {
				if strings.Contains(jstr(b, "metadataBadgeRenderer", "style"), "VERIFIED") {
					wi.Verified = true
				}
			}
			wi.Desc = jstr(s, "attributedDescription", "content")
			if wi.Desc == "" {
				wi.Desc = ytText(jget(s, "description"))
			}
		}
		if is := jget(c, "itemSectionRenderer"); is != nil {
			if jstr(is, "sectionIdentifier") == "comment-item-section" || jstr(is, "targetId") == "comments-section" {
				for _, cc := range jarr(is, "contents") {
					if t := contToken(jget(cc, "continuationItemRenderer")); t != "" {
						wi.CommentsTok = t
					}
				}
			}
		}
	}
	// 댓글 수(참여 패널 머리글)
	for _, ep := range jarr(j, "engagementPanels") {
		if strings.Contains(jstr(ep, "engagementPanelSectionListRenderer", "panelIdentifier"), "comment") {
			wi.CommentsCnt = ytText(jget(ep, "engagementPanelSectionListRenderer", "header", "engagementPanelTitleHeaderRenderer", "contextualInfo"))
		}
	}
	if lc := jget(j, "contents", "twoColumnWatchNextResults", "conversationBar", "liveChatRenderer"); lc != nil {
		for _, c := range jarr(lc, "continuations") {
			for _, k := range []string{"reloadContinuationData", "liveChatReplayContinuationData", "timedContinuationData", "invalidationContinuationData"} {
				if t := jstr(c, k, "continuation"); t != "" && wi.ChatToken == "" {
					wi.ChatToken = t
				}
			}
		}
		wi.ChatReplay, _ = jget(lc, "isReplay").(bool)
	}
	sec := jget(j, "contents", "twoColumnWatchNextResults", "secondaryResults")
	p := parsePage(sec)
	var rel []Item
	for _, it := range p.Items {
		if it.ID != id {
			rel = append(rel, it)
		}
	}
	wi.Related = rel
	wi.RelatedCont = p.Cont
	if pl := jget(j, "contents", "twoColumnWatchNextResults", "playlist", "playlist"); pl != nil {
		pp := parsePage(jget(pl, "contents"))
		cur, _ := jget(pl, "currentIndex").(float64)
		wi.Playlist = map[string]any{"id": jstr(pl, "playlistId"), "title": jstr(pl, "title"), "owner": ytText(jget(pl, "ownerName")), "items": pp.Items, "index": int(cur)}
	}
	return wi
}

// ---------------- 댓글 ----------------

type Comment struct {
	ID       string `json:"id"`
	Author   string `json:"author"`
	Avatar   string `json:"avatar"`
	AuthorID string `json:"authorId,omitempty"`
	Text     string `json:"text"`
	Time     string `json:"time"`
	Likes    string `json:"likes,omitempty"`
	Replies  string `json:"replies,omitempty"`
	ReplyTok string `json:"replyToken,omitempty"`
	ReplyPar string `json:"replyParams,omitempty"` // 로그인했을 때만: 이 댓글에 답글 달기
	Creator  bool   `json:"creator,omitempty"`
	Verified bool   `json:"verified,omitempty"`
	Pinned   bool   `json:"pinned,omitempty"`
	Hearted  bool   `json:"hearted,omitempty"`
	// 로그인했을 때 댓글의 ⋮ 메뉴에 유튜브가 넣어 주는 것: 내 댓글은 수정·삭제, 남의 댓글은 신고
	EditPar   string `json:"editParams,omitempty"`
	EditReply bool   `json:"editReply,omitempty"`
	DelAct    string `json:"delAction,omitempty"`
	ReportPar string `json:"reportParams,omitempty"`
	ReportPnl bool   `json:"reportPanel,omitempty"` // 새 방식: 신고 창(패널)을 따로 받아 옴
}

// 댓글 ⋮ 메뉴에서 수정·삭제·신고 값 찾기 (메뉴 모양이 바뀌어도 되게 키 이름으로 찾음)
func commentMenu(o any) (edit string, editReply bool, del, report string, reportPanel bool) {
	isDel := func(label, icon string) bool {
		return icon == "DELETE" || strings.Contains(label, "삭제") || strings.EqualFold(strings.TrimSpace(label), "delete")
	}
	var walk func(any, int)
	walk = func(x any, d int) {
		if d > 40 {
			return
		}
		switch t := x.(type) {
		case []any:
			for _, v := range t {
				walk(v, d+1)
			}
		case map[string]any:
			for _, k := range sortedKeys(t) {
				v := t[k]
				switch k {
				case "updateCommentParams":
					if s, ok := v.(string); ok && edit == "" {
						edit = s
					}
				case "updateReplyParams":
					if s, ok := v.(string); ok && edit == "" {
						edit, editReply = s, true
					}
				case "getReportFormEndpoint":
					if s := jstr(v, "params"); s != "" && report == "" {
						report = s
					}
				case "showEngagementPanelEndpoint": // 2026: 신고는 'PAabuse_report' 패널로
					if strings.Contains(jstr(v, "identifier", "tag"), "abuse_report") && report == "" {
						if s := jstr(v, "globalConfiguration", "params"); s != "" {
							report, reportPanel = s, true
						}
					}
				case "menuServiceItemRenderer", "menuNavigationItemRenderer", "listItemViewModel":
					label := ytText(jget(v, "text"))
					if label == "" {
						label = jstr(v, "title", "content")
					}
					if del == "" && isDel(label, jstr(v, "icon", "iconType")) {
						if pe, ok := findKey(v, "performCommentActionEndpoint", 0).(map[string]any); ok {
							del = jstr(pe, "action")
						}
					}
				}
				walk(v, d+1)
			}
		}
	}
	walk(o, 0)
	return
}

func handleComments(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	tok := r.URL.Query().Get("token")
	// 로그인했으면 그 계정으로 받아야 댓글·답글 쓰기에 필요한 값이 들어 있음
	auth := loggedIn()
	j, err := itPost(ctx, "next", map[string]any{"continuation": tok}, auth)
	if err != nil && auth {
		auth = false
		j, err = itPost(ctx, "next", map[string]any{"continuation": tok}, false)
	}
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	comments, cont, count, sorts := parseComments(j)
	cp, _ := findKey(j, "createCommentParams", 0).(string)
	if auth { // ⋮ 메뉴를 잘 찾는지 기록에 한 줄
		ne, nd, nr := 0, 0, 0
		for _, c := range comments {
			if c.EditPar != "" {
				ne++
			}
			if c.DelAct != "" {
				nd++
			}
			if c.ReportPar != "" {
				nr++
			}
		}
		logf("댓글 %d개 · ⋮메뉴 수정 %d · 삭제 %d · 신고 %d", len(comments), ne, nd, nr)
	}
	writeJSON(w, map[string]any{"comments": comments, "cont": cont, "count": count, "sorts": sorts, "createParams": cp})
}

func parseComments(j map[string]any) ([]Comment, string, string, []Chip) {
	payloads := map[string]map[string]any{}
	for _, m := range jarr(j, "frameworkUpdates", "entityBatchUpdate", "mutations") {
		if p := jmap(m, "payload", "commentEntityPayload"); p != nil {
			payloads[jstr(p, "key")] = p
		}
	}
	surfaces := map[string]map[string]any{}
	for _, m := range jarr(j, "frameworkUpdates", "entityBatchUpdate", "mutations") {
		if p := jmap(m, "payload", "engagementToolbarSurfaceEntityPayload"); p != nil {
			surfaces[jstr(p, "key")] = p
		}
	}
	csurf := map[string]map[string]any{}
	for _, m := range jarr(j, "frameworkUpdates", "entityBatchUpdate", "mutations") {
		if p := jmap(m, "payload", "commentSurfaceEntityPayload"); p != nil {
			csurf[jstr(p, "key")] = p
		}
	}
	toolbars := map[string]map[string]any{}
	for _, m := range jarr(j, "frameworkUpdates", "entityBatchUpdate", "mutations") {
		if p := jmap(m, "payload", "engagementToolbarStateEntityPayload"); p != nil {
			toolbars[jstr(p, "key")] = p
		}
	}
	var out []Comment
	var cont, count string
	var sorts []Chip
	var walk func(any, int)
	mk := func(cvm any, replyTok string) {
		key := jstr(cvm, "commentKey")
		p := payloads[key]
		if p == nil {
			return
		}
		c := Comment{
			ID:       jstr(p, "properties", "commentId"),
			Author:   jstr(p, "author", "displayName"),
			Avatar:   jstr(p, "author", "avatarThumbnailUrl"),
			AuthorID: jstr(p, "author", "channelId"),
			Text:     jstr(p, "properties", "content", "content"),
			Time:     jstr(p, "properties", "publishedTime"),
			Likes:    jstr(p, "toolbar", "likeCountNotliked"),
			Replies:  jstr(p, "toolbar", "replyCount"),
			ReplyTok: replyTok,
		}
		c.Creator, _ = jget(p, "author", "isCreator").(bool)
		c.Verified, _ = jget(p, "author", "isVerified").(bool)
		c.Pinned = jget(cvm, "pinnedText") != nil
		if tb := toolbars[jstr(cvm, "toolbarStateKey")]; tb != nil {
			c.Hearted = jstr(tb, "heartState") == "TOOLBAR_HEART_STATE_HEARTED"
		}
		if sp := surfaces[jstr(cvm, "toolbarSurfaceKey")]; sp != nil {
			c.ReplyPar, _ = findKey(sp, "createReplyParams", 0).(string)
		}
		if c.ReplyPar == "" {
			c.ReplyPar, _ = findKey(cvm, "createReplyParams", 0).(string)
		}
		if strings.TrimSpace(c.Likes) == "" || c.Likes == "0" {
			c.Likes = ""
		}
		// ⋮ 메뉴는 좋아요·답글 줄(engagementToolbarSurface)의 menuCommand 에 있음 (예전 모양도 같이 찾음)
		c.EditPar, c.EditReply, c.DelAct, c.ReportPar, c.ReportPnl = commentMenu([]any{surfaces[jstr(cvm, "toolbarSurfaceKey")], csurf[jstr(cvm, "commentSurfaceKey")], cvm})
		out = append(out, c)
	}
	walk = func(o any, d int) {
		if d > 50 {
			return
		}
		switch t := o.(type) {
		case []any:
			for _, v := range t {
				walk(v, d+1)
			}
		case map[string]any:
			for _, k := range sortedKeys(t) {
				v := t[k]
				switch k {
				case "frameworkUpdates":
					continue
				case "commentThreadRenderer":
					tok := ""
					if rr := jget(v, "replies", "commentRepliesRenderer"); rr != nil {
						if s, ok := findKey(rr, "token", 0).(string); ok {
							tok = s
						}
					}
					mk(jget(v, "commentViewModel", "commentViewModel"), tok)
					continue
				case "commentViewModel":
					if jget(v, "commentKey") != nil {
						mk(v, "")
						continue
					}
				case "continuationItemRenderer":
					if tok := contToken(v); tok != "" {
						cont = tok
					}
					continue
				case "commentsHeaderRenderer":
					count = ytText(jget(v, "countText"))
					for _, it := range jarr(v, "sortMenu", "sortFilterSubMenuRenderer", "subMenuItems") {
						sel, _ := jget(it, "selected").(bool)
						sorts = append(sorts, Chip{Title: jstr(it, "title"), Token: jstr(it, "serviceEndpoint", "continuationCommand", "token"), Selected: sel})
					}
					continue
				}
				walk(v, d+1)
			}
		}
	}
	walk(j, 0)
	return out, cont, count, sorts
}

// ---------------- 로그인 계정: 구독 채널 목록(가이드) ----------------

func handleGuide(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r)
	defer cancel()
	j, err := itPost(ctx, "guide", map[string]any{}, true)
	if err != nil {
		code := 502
		if errors.Is(err, errNotLoggedIn) {
			code = 401
		}
		writeErr(w, code, err)
		return
	}
	type G struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Avatar string `json:"avatar"`
		New    bool   `json:"new,omitempty"`
		Live   bool   `json:"live,omitempty"`
	}
	var subs []G
	seen := map[string]bool{}
	var walk func(any, bool, int)
	walk = func(o any, inSubs bool, d int) {
		if d > 40 {
			return
		}
		switch t := o.(type) {
		case []any:
			for _, v := range t {
				walk(v, inSubs, d+1)
			}
		case map[string]any:
			for _, k := range sortedKeys(t) {
				v := t[k]
				if k == "guideSubscriptionsSectionRenderer" {
					walk(v, true, d+1)
					continue
				}
				if k == "guideEntryRenderer" && inSubs {
					id := jstr(v, "navigationEndpoint", "browseEndpoint", "browseId")
					if strings.HasPrefix(id, "UC") && !seen[id] {
						seen[id] = true
						g := G{ID: id, Title: ytText(jget(v, "formattedTitle")), Avatar: bestThumb(jget(v, "thumbnail"))}
						if g.Title == "" {
							g.Title = jstr(v, "accessibility", "accessibilityData", "label")
						}
						g.New = jstr(v, "presentationStyle") == "GUIDE_ENTRY_PRESENTATION_STYLE_NEW_CONTENT"
						g.Live = jstr(v, "badges", "liveBroadcasting") == "true"
						if b, ok := jget(v, "badges", "liveBroadcasting").(bool); ok {
							g.Live = b
						}
						subs = append(subs, g)
					}
					continue
				}
				walk(v, inSubs, d+1)
			}
		}
	}
	walk(j, false, 0)
	writeJSON(w, map[string]any{"subs": subs})
}

// ---------------- 이 PC 구독(로그인 없이) 피드 ----------------

type chanCache struct {
	at    time.Time
	items []Item
}

var (
	chanFeedMu    sync.Mutex
	chanFeedCache = map[string]chanCache{}
)

func channelLatest(ctx context.Context, sub LocalSub) []Item {
	chanFeedMu.Lock()
	c, ok := chanFeedCache[sub.ID]
	chanFeedMu.Unlock()
	if ok && time.Since(c.at) < 20*time.Minute {
		return c.items
	}
	j, err := itPost(ctx, "browse", map[string]any{"browseId": sub.ID, "params": channelTabParams["videos"]}, false)
	if err != nil {
		return c.items
	}
	var content any = j
	for _, t := range jarr(j, "contents", "twoColumnBrowseResultsRenderer", "tabs") {
		if sel, _ := jget(t, "tabRenderer", "selected").(bool); sel {
			content = jget(t, "tabRenderer", "content")
		}
	}
	p := parsePage(content)
	var items []Item
	for _, it := range p.Items {
		if it.Type != "video" {
			continue
		}
		it.Channel, it.ChannelID, it.ChannelAvatar = sub.Title, sub.ID, sub.Avatar
		items = append(items, it)
		if len(items) >= 15 {
			break
		}
	}
	chanFeedMu.Lock()
	chanFeedCache[sub.ID] = chanCache{at: time.Now(), items: items}
	chanFeedMu.Unlock()
	return items
}

func handleLocalSubsFeed(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	subs := librarySubs()
	var mu sync.Mutex
	var all []Item
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, s := range subs {
		wg.Add(1)
		go func(s LocalSub) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			items := channelLatest(ctx, s)
			mu.Lock()
			all = append(all, items...)
			mu.Unlock()
		}(s)
	}
	wg.Wait()
	sort.SliceStable(all, func(i, k int) bool { return ageSeconds(all[i].Published) < ageSeconds(all[k].Published) })
	if len(all) > 200 {
		all = all[:200]
	}
	writeJSON(w, map[string]any{"items": all, "count": len(subs)})
}

var reAge = regexp.MustCompile(`(\d+)\s*(초|분|시간|일|주|개월|달|년|second|minute|hour|day|week|month|year)`)

// "3시간 전" → 초. 알 수 없으면 큰 값
func ageSeconds(s string) int {
	m := reAge.FindStringSubmatch(s)
	if m == nil {
		if strings.Contains(s, "실시간") || strings.Contains(s, "LIVE") {
			return 0
		}
		return 1 << 30
	}
	n, _ := strconv.Atoi(m[1])
	unit := map[string]int{"초": 1, "second": 1, "분": 60, "minute": 60, "시간": 3600, "hour": 3600, "일": 86400, "day": 86400,
		"주": 604800, "week": 604800, "개월": 2592000, "달": 2592000, "month": 2592000, "년": 31536000, "year": 31536000}[m[2]]
	return n * unit
}
