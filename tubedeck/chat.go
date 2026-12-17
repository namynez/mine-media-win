package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------- 실시간 채팅 (라이브·지난 라이브 다시보기) ----------------

type chatRun struct {
	T string `json:"t,omitempty"` // 글자
	E string `json:"e,omitempty"` // 이모티콘 이미지
	A string `json:"a,omitempty"` // 이모티콘 이름
}

type chatMsg struct {
	ID       string    `json:"id"`
	Author   string    `json:"author"`
	AuthorID string    `json:"authorId,omitempty"`
	Avatar   string    `json:"avatar,omitempty"`
	Runs     []chatRun `json:"runs"`
	Time     int64     `json:"time,omitempty"`   // ms (UTC)
	Offset   int64     `json:"offset,omitempty"` // 다시보기: 영상 시작부터 ms
	Owner    bool      `json:"owner,omitempty"`
	Mod      bool      `json:"mod,omitempty"`
	Member   bool      `json:"member,omitempty"`
	Verified bool      `json:"verified,omitempty"`
	Paid     string    `json:"paid,omitempty"`  // 슈퍼챗 금액
	Color    string    `json:"color,omitempty"` // 슈퍼챗 색
	Kind     string    `json:"kind,omitempty"`  // text | paid | member | sticker
}

func chatRuns(o any) []chatRun {
	var out []chatRun
	for _, r := range jarr(o, "runs") {
		if t := jstr(r, "text"); t != "" {
			out = append(out, chatRun{T: t})
			continue
		}
		if e := jget(r, "emoji"); e != nil {
			url := smallThumb(jget(e, "image"))
			alt := jstr(e, "shortcuts", 0)
			if alt == "" {
				alt = jstr(e, "emojiId")
			}
			if url == "" {
				out = append(out, chatRun{T: alt})
			} else {
				out = append(out, chatRun{E: url, A: alt})
			}
		}
	}
	return out
}

func argbHex(v any) string {
	f, ok := v.(float64)
	if !ok {
		return ""
	}
	n := uint32(int64(f))
	return "#" + strconv.FormatUint(uint64(n&0xffffff|0x1000000), 16)[1:]
}

func parseChatItem(item any, offset int64) *chatMsg {
	for kind, key := range map[string]string{"text": "liveChatTextMessageRenderer", "paid": "liveChatPaidMessageRenderer", "member": "liveChatMembershipItemRenderer", "sticker": "liveChatPaidStickerRenderer"} {
		r := jget(item, key)
		if r == nil {
			continue
		}
		m := &chatMsg{Kind: kind, ID: jstr(r, "id"), Author: ytText(jget(r, "authorName")), AuthorID: jstr(r, "authorExternalChannelId"),
			Avatar: smallThumb(jget(r, "authorPhoto")), Offset: offset}
		if us, err := strconv.ParseInt(jstr(r, "timestampUsec"), 10, 64); err == nil {
			m.Time = us / 1000
		}
		m.Runs = chatRuns(jget(r, "message"))
		if kind == "member" {
			if len(m.Runs) == 0 {
				m.Runs = chatRuns(jget(r, "headerSubtext"))
			}
		}
		if kind == "paid" || kind == "sticker" {
			m.Paid = ytText(jget(r, "purchaseAmountText"))
			m.Color = argbHex(jget(r, "bodyBackgroundColor"))
			if m.Color == "" {
				m.Color = argbHex(jget(r, "backgroundColor"))
			}
		}
		for _, b := range jarr(r, "authorBadges") {
			icon := jstr(b, "liveChatAuthorBadgeRenderer", "icon", "iconType")
			switch icon {
			case "OWNER":
				m.Owner = true
			case "MODERATOR":
				m.Mod = true
			case "VERIFIED":
				m.Verified = true
			}
			if jget(b, "liveChatAuthorBadgeRenderer", "customThumbnail") != nil {
				m.Member = true
			}
		}
		if m.ID == "" {
			return nil
		}
		return m
	}
	return nil
}

func handleChat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tok := q.Get("token")
	replay := q.Get("replay") == "1"
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	auth := loggedIn()
	var j map[string]any
	var err error
	if replay {
		off := q.Get("offset")
		if off == "" {
			off = "0"
		}
		j, err = itPost(ctx, "live_chat/get_live_chat_replay", map[string]any{"continuation": tok, "currentPlayerState": map[string]any{"playerOffsetMs": off}}, auth)
	} else {
		j, err = itPost(ctx, "live_chat/get_live_chat", map[string]any{"continuation": tok}, auth)
	}
	if err != nil && auth {
		if replay {
			j, err = itPost(ctx, "live_chat/get_live_chat_replay", map[string]any{"continuation": tok, "currentPlayerState": map[string]any{"playerOffsetMs": q.Get("offset")}}, false)
		} else {
			j, err = itPost(ctx, "live_chat/get_live_chat", map[string]any{"continuation": tok}, false)
		}
	}
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	lc := jget(j, "continuationContents", "liveChatContinuation")
	var msgs []*chatMsg
	add := func(a any, off int64) {
		if it := jget(a, "addChatItemAction", "item"); it != nil {
			if m := parseChatItem(it, off); m != nil {
				msgs = append(msgs, m)
			}
		}
	}
	for _, a := range jarr(lc, "actions") {
		if rp := jget(a, "replayChatItemAction"); rp != nil {
			off, _ := strconv.ParseInt(jstr(rp, "videoOffsetTimeMsec"), 10, 64)
			for _, x := range jarr(rp, "actions") {
				add(x, off)
			}
			continue
		}
		add(a, 0)
	}
	next, timeout := "", 5000.0
	for _, c := range jarr(lc, "continuations") {
		for _, k := range []string{"invalidationContinuationData", "timedContinuationData", "reloadContinuationData", "liveChatReplayContinuationData"} {
			if t := jstr(c, k, "continuation"); t != "" && next == "" {
				next = t
				if ms, ok := jget(c, k, "timeoutMs").(float64); ok {
					timeout = ms
				}
			}
		}
	}
	// 인기 채팅 / 전체 채팅 전환
	var modes []Chip
	for _, it := range jarr(lc, "header", "liveChatHeaderRenderer", "viewSelector", "sortFilterSubMenuRenderer", "subMenuItems") {
		sel, _ := jget(it, "selected").(bool)
		modes = append(modes, Chip{Title: jstr(it, "title"), Token: jstr(it, "continuation", "reloadContinuationData", "continuation"), Selected: sel})
	}
	if msgs == nil {
		msgs = []*chatMsg{}
	}
	out := map[string]any{"messages": msgs, "cont": next, "timeoutMs": timeout, "modes": modes}
	// 채팅 입력 가능 여부 (로그인 계정 기준)
	ap := jget(lc, "actionPanel")
	if p, ok := findKey(ap, "sendLiveChatMessageEndpoint", 0).(map[string]any); ok {
		out["sendParams"] = jstr(p, "params")
	} else if rp := jget(ap, "liveChatRestrictedParticipationRenderer"); rp != nil {
		msg := ytText(jget(rp, "message"))
		if d := ytText(findKey(jget(rp, "onClickCommand"), "responseText", 0)); d != "" {
			msg += " — " + d
		}
		out["restricted"] = msg
	} else if ap != nil {
		if t := ytText(findKey(ap, "message", 0)); t != "" {
			out["restricted"] = t
		}
	}
	writeJSON(w, out)
}

// 채팅 보내기 (로그인 계정으로, 사용자가 입력하고 보낼 때만)
func handleChatSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var b struct{ Params, Text string }
	if json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" || strings.TrimSpace(b.Text) == "" {
		http.Error(w, "bad", 400)
		return
	}
	if len([]rune(b.Text)) > 200 {
		writeErr(w, 400, errors.New("채팅은 200자까지 쓸 수 있습니다"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cid := make([]byte, 12)
	rand.Read(cid)
	j, err := itPost(ctx, "live_chat/send_message", map[string]any{
		"params":          b.Params,
		"clientMessageId": hex.EncodeToString(cid),
		"richMessage":     map[string]any{"textSegments": []any{map[string]any{"text": b.Text}}},
	}, true)
	if err != nil {
		code := 502
		if errors.Is(err, errNotLoggedIn) {
			code = 401
		}
		writeErr(w, code, err)
		return
	}
	// 보낸 채팅(바로 표시용)
	var mine *chatMsg
	for _, a := range jarr(j, "actions") {
		if it := jget(a, "addChatItemAction", "item"); it != nil {
			mine = parseChatItem(it, 0)
		}
	}
	if mine == nil {
		// 거절 사유(속도 제한·차단 등)가 있으면 알려 줌
		if t := ytText(findKey(j, "text", 0)); t != "" && jget(j, "errorMessage") != nil {
			writeErr(w, 400, errors.New(t))
			return
		}
	}
	writeJSON(w, map[string]any{"message": mine})
}
