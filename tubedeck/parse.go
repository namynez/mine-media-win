package main

import (
	"regexp"
	"sort"
	"strings"
)

// Item: 화면에 보여 줄 카드 하나 (영상·쇼츠·채널·재생목록)
type Item struct {
	Type          string   `json:"type"` // video | short | channel | playlist
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Thumb         string   `json:"thumb,omitempty"`
	Anim          string   `json:"anim,omitempty"` // 마우스를 올리면 보여 줄 움직이는 미리보기
	Duration      string   `json:"duration,omitempty"`
	Views         string   `json:"views,omitempty"`
	Published     string   `json:"published,omitempty"`
	Channel       string   `json:"channel,omitempty"`
	ChannelID     string   `json:"channelId,omitempty"`
	ChannelAvatar string   `json:"avatar,omitempty"`
	Verified      bool     `json:"verified,omitempty"`
	Badges        []string `json:"badges,omitempty"`
	Members       bool     `json:"members,omitempty"` // 채널 회원 전용 영상
	Live          bool     `json:"live,omitempty"`
	Upcoming      bool     `json:"upcoming,omitempty"`
	Desc          string   `json:"desc,omitempty"`
	Handle        string   `json:"handle,omitempty"`
	Subs          string   `json:"subs,omitempty"`
	Count         string   `json:"count,omitempty"` // 재생목록 영상 수
	FirstVideo    string   `json:"first,omitempty"` // 재생목록 첫 영상
	Progress      float64  `json:"progress,omitempty"`
	Section       string   `json:"section,omitempty"` // 기록 등 날짜 묶음 제목
}

type Chip struct {
	Title    string `json:"title"`
	Token    string `json:"token,omitempty"`
	Selected bool   `json:"selected,omitempty"`
}

type Page struct {
	Items []Item `json:"items"`
	Cont  string `json:"cont,omitempty"`
	Chips []Chip `json:"chips,omitempty"`
}

type walker struct {
	items   []Item
	seen    map[string]bool
	cont    string
	section string
}

var reAdKey = regexp.MustCompile(`^(ad[A-Z]|promoted|searchPyv|movieOffer|brandVideo|statementBanner|compactPromoted|inFeedAd|bannerPromo|mealbar)`)

func newWalker() *walker { return &walker{seen: map[string]bool{}} }

func (w *walker) add(it Item) {
	if it.ID == "" {
		return
	}
	k := it.Type + ":" + it.ID
	if w.seen[k] {
		return
	}
	w.seen[k] = true
	if w.section != "" {
		it.Section = w.section
	}
	w.items = append(w.items, it)
}

func (w *walker) walk(o any, depth int) {
	if depth > 60 {
		return
	}
	switch t := o.(type) {
	case []any:
		for _, v := range t {
			w.walk(v, depth+1)
		}
	case map[string]any:
		for _, k := range sortedKeys(t) {
			v := t[k]
			if reAdKey.MatchString(k) {
				continue
			}
			switch k {
			case "videoRenderer", "gridVideoRenderer", "compactVideoRenderer", "playlistVideoRenderer", "playlistPanelVideoRenderer", "videoCardRenderer":
				w.add(parseVideoRenderer(v))
				continue
			case "lockupViewModel":
				w.add(parseLockup(v))
				continue
			case "shortsLockupViewModel":
				w.add(parseShortsLockup(v))
				continue
			case "reelItemRenderer":
				w.add(parseReelItem(v))
				continue
			case "channelRenderer", "gridChannelRenderer":
				w.add(parseChannelRenderer(v))
				continue
			case "officialCardViewModel":
				w.add(parseOfficialCard(v))
				continue
			case "playlistRenderer", "gridPlaylistRenderer", "compactPlaylistRenderer", "radioRenderer", "compactRadioRenderer":
				w.add(parsePlaylistRenderer(v))
				continue
			case "continuationItemRenderer":
				if tok := contToken(v); tok != "" {
					w.cont = tok
				}
				continue
			case "itemSectionRenderer":
				// 시청 기록의 날짜 묶음(오늘/어제…)
				if h := ytText(jget(v, "header", "itemSectionHeaderRenderer", "title")); h != "" {
					prev := w.section
					w.section = h
					w.walk(jget(v, "contents"), depth+1)
					w.section = prev
					continue
				}
			case "frameworkUpdates", "topbar", "responseContext", "sidebar", "header", "microformat", "playerOverlays", "engagementPanels", "onResponseReceivedEndpoints_ignore":
				continue
			}
			w.walk(v, depth+1)
		}
	}
}

func contToken(v any) string {
	if tok := jstr(v, "continuationEndpoint", "continuationCommand", "token"); tok != "" {
		return tok
	}
	if tok := jstr(v, "button", "buttonRenderer", "command", "continuationCommand", "token"); tok != "" {
		return tok
	}
	return ""
}

func parsePage(o any) Page {
	w := newWalker()
	w.walk(o, 0)
	if w.items == nil {
		w.items = []Item{}
	}
	return Page{Items: w.items, Cont: w.cont}
}

// ---------- 개별 렌더러 ----------

func parseVideoRenderer(v any) Item {
	it := Item{Type: "video", ID: jstr(v, "videoId")}
	it.Title = ytText(jget(v, "title"))
	if it.Title == "" {
		it.Title = ytText(jget(v, "headline"))
	}
	it.Thumb = bestThumb(jget(v, "thumbnail"))
	if it.ID != "" && (it.Thumb == "" || strings.Contains(it.Thumb, "/default.jpg")) {
		it.Thumb = "https://i.ytimg.com/vi/" + it.ID + "/hqdefault.jpg"
	}
	it.Duration = ytText(jget(v, "lengthText"))
	if it.Duration == "" {
		for _, ov := range jarr(v, "thumbnailOverlays") {
			if s := ytText(jget(ov, "thumbnailOverlayTimeStatusRenderer", "text")); s != "" {
				it.Duration = s
				if jstr(ov, "thumbnailOverlayTimeStatusRenderer", "style") == "LIVE" {
					it.Live = true
				}
			}
		}
	}
	for _, ov := range jarr(v, "thumbnailOverlays") {
		if p, ok := jget(ov, "thumbnailOverlayResumePlaybackRenderer", "percentDurationWatched").(float64); ok {
			it.Progress = p / 100
		}
	}
	it.Views = ytText(jget(v, "viewCountText"))
	if sv := ytText(jget(v, "shortViewCountText")); sv != "" && len([]rune(it.Views)) > 14 {
		it.Views = sv
	}
	it.Published = ytText(jget(v, "publishedTimeText"))
	owner := jget(v, "ownerText")
	if owner == nil {
		owner = jget(v, "longBylineText")
	}
	if owner == nil {
		owner = jget(v, "shortBylineText")
	}
	it.Channel = ytText(owner)
	it.ChannelID = jstr(owner, "runs", 0, "navigationEndpoint", "browseEndpoint", "browseId")
	it.ChannelAvatar = smallThumb(jget(v, "channelThumbnailSupportedRenderers", "channelThumbnailWithLinkRenderer", "thumbnail"))
	if it.ChannelAvatar == "" {
		it.ChannelAvatar = smallThumb(jget(v, "channelThumbnail"))
	}
	if it.ChannelAvatar == "" {
		it.ChannelAvatar = smallThumb(jget(v, "avatar", "decoratedAvatarViewModel", "avatar", "avatarViewModel", "image"))
	}
	// 재생목록(나중에 볼 동영상 등)의 "조회수 · 시기"
	if info := jarr(v, "videoInfo", "runs"); len(info) > 0 && it.Views == "" {
		var parts []string
		for _, r := range info {
			if s := strings.TrimSpace(jstr(r, "text")); s != "" && s != "•" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			it.Views = parts[0]
		}
		if len(parts) > 1 {
			it.Published = parts[len(parts)-1]
		}
	}
	for _, b := range jarr(v, "badges") {
		lbl := jstr(b, "metadataBadgeRenderer", "label")
		st := jstr(b, "metadataBadgeRenderer", "style")
		if st == "BADGE_STYLE_TYPE_LIVE_NOW" {
			it.Live = true
			continue
		}
		if lbl != "" && (st == "BADGE_STYLE_TYPE_MEDIA" || lbl == "신규" || lbl == "New" || lbl == "CC" || lbl == "자막") {
			it.Badges = append(it.Badges, lbl)
		}
	}
	for _, b := range jarr(v, "ownerBadges") {
		if strings.Contains(jstr(b, "metadataBadgeRenderer", "style"), "VERIFIED") {
			it.Verified = true
		}
	}
	if jget(v, "upcomingEventData") != nil {
		it.Upcoming = true
	}
	if it.Live && it.Duration == "" {
		it.Duration = "LIVE"
	}
	if sn := jarr(v, "detailedMetadataSnippets"); len(sn) > 0 {
		it.Desc = ytText(jget(sn[0], "snippetText"))
	} else if d := ytText(jget(v, "descriptionSnippet")); d != "" {
		it.Desc = d
	}
	it.Anim = bestThumb(jget(v, "richThumbnail", "movingThumbnailRenderer", "movingThumbnailDetails"))
	it.Members = hasMembersBadge(v)
	return it
}

var reViews = regexp.MustCompile(`(조회수|views?|시청\s?중|watching|회$)`)
var reAgo = regexp.MustCompile(`(전$|ago$|스트리밍|Streamed|최초 공개|Premiere|예정|업데이트|Updated|오늘|어제)`)

func parseLockup(v any) Item {
	ct := jstr(v, "contentType")
	id := jstr(v, "contentId")
	meta := jget(v, "metadata", "lockupMetadataViewModel")
	it := Item{ID: id, Title: ytText(jget(meta, "title"))}
	switch ct {
	case "LOCKUP_CONTENT_TYPE_VIDEO":
		it.Type = "video"
	case "LOCKUP_CONTENT_TYPE_PLAYLIST", "LOCKUP_CONTENT_TYPE_PODCAST", "LOCKUP_CONTENT_TYPE_ALBUM":
		it.Type = "playlist"
	case "LOCKUP_CONTENT_TYPE_CHANNEL":
		it.Type = "channel"
	default:
		return Item{}
	}
	img := jget(v, "contentImage")
	thumb := jget(img, "thumbnailViewModel")
	if thumb == nil {
		thumb = jget(img, "collectionThumbnailViewModel", "primaryThumbnail", "thumbnailViewModel")
	}
	it.Thumb = bestThumb(jget(thumb, "image"))
	for _, ov := range jarr(thumb, "overlays") {
		for _, b := range append(jarr(ov, "thumbnailBottomOverlayViewModel", "badges"), jarr(ov, "thumbnailOverlayBadgeViewModel", "thumbnailBadges")...) {
			tb := jget(b, "thumbnailBadgeViewModel")
			txt := jstr(tb, "text")
			style := jstr(tb, "badgeStyle")
			if strings.Contains(style, "LIVE") {
				it.Live = true
				it.Duration = "LIVE"
				continue
			}
			if txt == "" {
				continue
			}
			if it.Type == "playlist" {
				it.Count = txt
			} else if it.Duration == "" {
				it.Duration = txt
			}
		}
		if a := bestThumb(jget(ov, "animatedThumbnailOverlayViewModel", "thumbnail")); a != "" {
			it.Anim = a
		}
		if p, ok := jget(ov, "thumbnailBottomOverlayViewModel", "progressBar", "thumbnailOverlayProgressBarViewModel", "startPercent").(float64); ok {
			it.Progress = p / 100
		}
	}
	av := jget(meta, "image", "decoratedAvatarViewModel")
	if av != nil {
		it.ChannelAvatar = smallThumb(jget(av, "avatar", "avatarViewModel", "image"))
		it.ChannelID = jstr(av, "rendererContext", "commandContext", "onTap", "innertubeCommand", "browseEndpoint", "browseId")
	}
	rows := jarr(meta, "metadata", "contentMetadataViewModel", "metadataRows")
	for ri, row := range rows {
		for _, part := range jarr(row, "metadataParts") {
			txt := strings.TrimSpace(strings.ReplaceAll(jstr(part, "text", "content"), "undefined", ""))
			acc := jstr(part, "accessibilityLabel")
			if txt == "" {
				continue
			}
			if cid := jstr(part, "text", "commandRuns", 0, "onTap", "innertubeCommand", "browseEndpoint", "browseId"); strings.HasPrefix(cid, "UC") && it.ChannelID == "" {
				it.ChannelID = cid
			}
			if jget(part, "icon") != nil && ri == 0 {
				it.Verified = true
			}
			switch {
			case it.Type == "playlist" && (strings.Contains(txt, "재생목록") || strings.Contains(txt, "Playlist") || strings.Contains(txt, "믹스")):
				// 종류 표시는 생략
			case it.Type == "playlist" && strings.Contains(txt, "전체 재생목록 보기"):
			case reViews.MatchString(acc) || reViews.MatchString(txt):
				if strings.HasPrefix(acc, "조회수") {
					it.Views = strings.TrimSuffix(acc, "회") + "회"
				} else {
					it.Views = txt
				}
			case reAgo.MatchString(txt):
				it.Published = txt
			case it.Channel == "" && ri == 0:
				it.Channel = txt
			case it.Type == "playlist" && it.Desc == "" && strings.Contains(txt, " · "):
				it.Desc = txt
			}
		}
	}
	if it.Type == "playlist" {
		it.FirstVideo = jstr(jget(v, "rendererContext", "commandContext", "onTap", "innertubeCommand", "watchEndpoint"), "videoId")
		if strings.HasPrefix(id, "RD") && it.FirstVideo == "" {
			// 믹스: 썸네일 주소에서 첫 영상 ID 추출
			if m := regexp.MustCompile(`/vi/([\w-]{11})/`).FindStringSubmatch(it.Thumb); m != nil {
				it.FirstVideo = m[1]
			}
		}
	}
	if it.Type == "video" && it.Thumb == "" && id != "" {
		it.Thumb = "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"
	}
	it.Members = hasMembersBadge(v)
	return it
}

func parseShortsLockup(v any) Item {
	id := jstr(v, "onTap", "innertubeCommand", "reelWatchEndpoint", "videoId")
	if id == "" {
		id = strings.TrimPrefix(jstr(v, "entityId"), "shorts-shelf-item-")
	}
	it := Item{Type: "short", ID: id}
	it.Title = jstr(v, "overlayMetadata", "primaryText", "content")
	it.Views = jstr(v, "overlayMetadata", "secondaryText", "content")
	it.Thumb = bestThumb(jget(v, "thumbnail"))
	if it.Thumb == "" {
		it.Thumb = bestThumb(jget(v, "thumbnailViewModel", "thumbnailViewModel", "image"))
	}
	if it.Thumb == "" && id != "" {
		it.Thumb = "https://i.ytimg.com/vi/" + id + "/oar2.jpg"
	}
	if it.Title == "" {
		acc := jstr(v, "accessibilityText")
		if i := strings.LastIndex(acc, ", 조회수"); i > 0 {
			it.Title = acc[:i]
		}
	}
	return it
}

func parseReelItem(v any) Item {
	return Item{Type: "short", ID: jstr(v, "videoId"), Title: ytText(jget(v, "headline")),
		Views: ytText(jget(v, "viewCountText")), Thumb: bestThumb(jget(v, "thumbnail"))}
}

func parseChannelRenderer(v any) Item {
	it := Item{Type: "channel", ID: jstr(v, "channelId")}
	it.Title = ytText(jget(v, "title"))
	it.Thumb = bestThumb(jget(v, "thumbnail"))
	a := ytText(jget(v, "subscriberCountText"))
	b := ytText(jget(v, "videoCountText"))
	// 검색 결과에서는 subscriberCountText 자리에 @핸들이 들어 있다
	if strings.HasPrefix(a, "@") {
		it.Handle, it.Subs = a, b
	} else {
		it.Subs, it.Count = a, b
	}
	it.Desc = ytText(jget(v, "descriptionSnippet"))
	for _, bd := range jarr(v, "ownerBadges") {
		if strings.Contains(jstr(bd, "metadataBadgeRenderer", "style"), "VERIFIED") {
			it.Verified = true
		}
	}
	return it
}

func parseOfficialCard(v any) Item {
	ph := jget(v, "header", "pageHeaderViewModel")
	it := Item{Type: "channel"}
	it.Title = jstr(ph, "title", "dynamicTextViewModel", "text", "content")
	it.Thumb = bestThumb(jget(ph, "image", "contentPreviewImageViewModel", "image"))
	if it.Thumb == "" {
		it.Thumb = bestThumb(jget(ph, "image", "decoratedAvatarViewModel", "avatar", "avatarViewModel", "image"))
	}
	if id, ok := findKey(ph, "channelId", 0).(string); ok {
		it.ID = id
	}
	if it.ID == "" {
		if be, ok := findKey(v, "browseEndpoint", 0).(map[string]any); ok {
			if id := jstr(be, "browseId"); strings.HasPrefix(id, "UC") {
				it.ID = id
			}
		}
	}
	for _, row := range jarr(ph, "metadata", "contentMetadataViewModel", "metadataRows") {
		for _, p := range jarr(row, "metadataParts") {
			t := jstr(p, "text", "content")
			switch {
			case strings.HasPrefix(t, "@"):
				it.Handle = t
			case strings.Contains(t, "구독자") || strings.Contains(strings.ToLower(t), "subscriber"):
				it.Subs = t
			case strings.Contains(t, "동영상") || strings.Contains(t, "video"):
				it.Count = t
			}
		}
	}
	it.Verified = jget(ph, "title", "dynamicTextViewModel", "text", "attachmentRuns") != nil
	return it
}

func parsePlaylistRenderer(v any) Item {
	it := Item{Type: "playlist", ID: jstr(v, "playlistId")}
	it.Title = ytText(jget(v, "title"))
	it.Thumb = bestThumb(jget(v, "thumbnail"))
	if it.Thumb == "" {
		it.Thumb = bestThumb(jget(v, "thumbnails", 0))
	}
	it.Count = ytText(jget(v, "videoCountText"))
	if it.Count == "" {
		it.Count = jstr(v, "videoCount")
	}
	it.Channel = ytText(jget(v, "longBylineText"))
	if it.Channel == "" {
		it.Channel = ytText(jget(v, "shortBylineText"))
	}
	it.FirstVideo = jstr(v, "navigationEndpoint", "watchEndpoint", "videoId")
	return it
}

// 홈·채널의 필터 칩(음악/게임/최신순…)
func parseChips(o any) []Chip {
	var chips []Chip
	var walk func(any, int)
	walk = func(o any, d int) {
		if d > 40 || len(chips) > 0 && d > 0 && false {
			return
		}
		switch t := o.(type) {
		case []any:
			for _, v := range t {
				walk(v, d+1)
			}
		case map[string]any:
			if c, ok := t["chipCloudChipRenderer"]; ok {
				title := ytText(jget(c, "text"))
				tok := jstr(c, "navigationEndpoint", "continuationCommand", "token")
				sel, _ := jget(c, "isSelected").(bool)
				if title != "" {
					chips = append(chips, Chip{Title: title, Token: tok, Selected: sel})
				}
				return
			}
			if c, ok := t["chipViewModel"]; ok { // 새 형식
				title := jstr(c, "text")
				tok := jstr(c, "tapCommand", "innertubeCommand", "continuationCommand", "token")
				sel := jstr(c, "selected") == "true"
				if b, ok := jget(c, "selected").(bool); ok {
					sel = b
				}
				if title != "" {
					chips = append(chips, Chip{Title: title, Token: tok, Selected: sel})
				}
				return
			}
			for k, v := range t {
				if k == "frameworkUpdates" || k == "topbar" {
					continue
				}
				walk(v, d+1)
			}
		}
	}
	walk(o, 0)
	// 중복 제거
	seen := map[string]bool{}
	var out []Chip
	for _, c := range chips {
		if seen[c.Title] {
			continue
		}
		seen[c.Title] = true
		out = append(out, c)
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// 채널 회원 전용 영상인지: 목록·시청 화면의 "회원 전용" 표시(배지)를 찾음
func hasMembersBadge(v any) bool { return walkMembers(v, 0) }

func walkMembers(v any, d int) bool {
	if d > 18 {
		return false
	}
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == "metadataBadgeRenderer" || k == "badgeViewModel" || k == "thumbnailBadgeViewModel" {
				if isMembersBadge(x) {
					return true
				}
			}
			if walkMembers(x, d+1) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if walkMembers(x, d+1) {
				return true
			}
		}
	}
	return false
}

func isMembersBadge(x any) bool {
	for _, k := range []string{"style", "badgeStyle"} {
		if strings.Contains(jstr(x, k), "MEMBERS_ONLY") {
			return true
		}
	}
	for _, k := range []string{"label", "badgeText", "text"} {
		if t := strings.TrimSpace(jstr(x, k)); t == "회원 전용" || strings.EqualFold(t, "Members only") {
			return true
		}
	}
	return false
}
