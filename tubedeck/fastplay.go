package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// ---------------- 빠른 재생 정보 (yt-dlp 없이) ----------------
// visionOS 클라이언트로 플레이어 정보를 받으면 HLS 주소가 바로 나온다(서명 해석·대기 시간 없음).
// 안 되면(연령 제한 등) 기존 yt-dlp 방식으로 넘어간다.

const visionUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"

type fastCap struct {
	Lang string `json:"lang"`
	Name string `json:"name"`
	Auto bool   `json:"auto"`
	URL  string `json:"-"`
}

type fastInfo struct {
	at       time.Time
	manifest string
	title    string
	channel  string
	chID     string
	dur      float64
	live     bool
	caps     []fastCap
	chapters []map[string]any
	thumb    string
	sbSpec   string
	master   string // 받아 둔 마스터 재생목록 (같은 걸 두 번 받지 않게)
	masterAt time.Time
}

// 마스터 재생목록: 10분 안에 받아 둔 게 있으면 그대로 (미리보기·재생 시작을 빠르게)
func fastMasterBody(ctx context.Context, id, manifest string) (string, error) {
	fastMu.Lock()
	if f := fastCache[id]; f != nil && f.manifest == manifest && f.master != "" && time.Since(f.masterAt) < 10*time.Minute {
		b := f.master
		fastMu.Unlock()
		return b, nil
	}
	fastMu.Unlock()
	req, _ := http.NewRequestWithContext(ctx, "GET", manifest, nil)
	req.Header.Set("User-Agent", browserUA)
	resp, err := proxyClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return "", errors.New(resp.Status)
	}
	fastMu.Lock()
	if f := fastCache[id]; f != nil && f.manifest == manifest {
		f.master, f.masterAt = string(b), time.Now()
	}
	fastMu.Unlock()
	return string(b), nil
}

// 마우스를 올렸을 때: 재생 정보와 마스터 재생목록까지 미리 받아 둠
func fastPrep(ctx context.Context, id string) {
	f, err := fastPlayer(asPrep(ctx), id)
	if err != nil || f.live {
		return
	}
	m, err := fastMasterBody(ctx, id, f.manifest)
	if err != nil {
		return
	}
	// 미리보기가 처음 받을 낮은 화질 재생목록과 소리 재생목록도 미리 (유튜브 왕복을 줄임)
	base, _ := url.Parse(f.manifest)
	var urls []string
	lines := strings.Split(strings.ReplaceAll(m, "\r\n", "\n"), "\n")
	bestH, bestU := 0, ""
	reRes := regexp.MustCompile(`RESOLUTION=(\d+)x(\d+)`)
	audio := 0
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF") && strings.Contains(l, `CODECS="avc1`) && i+1 < len(lines):
			if r := reRes.FindStringSubmatch(l); r != nil {
				w, _ := strconv.Atoi(r[1])
				h, _ := strconv.Atoi(r[2])
				h = min(w, h)
				if h <= 360 && h > bestH {
					bestH, bestU = h, strings.TrimSpace(lines[i+1])
				}
			}
		case strings.HasPrefix(l, "#EXT-X-MEDIA") && strings.Contains(l, "TYPE=AUDIO") && audio < 3:
			if j := strings.Index(l, `URI="`); j >= 0 {
				if k := strings.Index(l[j+5:], `"`); k > 0 {
					urls = append(urls, l[j+5:j+5+k])
					audio++
				}
			}
		}
	}
	if bestU != "" {
		urls = append(urls, bestU)
	}
	var wg sync.WaitGroup
	for _, ref := range urls {
		ru, err := base.Parse(ref)
		if err != nil {
			continue
		}
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
			req.Header.Set("User-Agent", browserUA)
			resp, err := proxyClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			if resp.StatusCode == 200 {
				putPlaylist(u, string(b))
			}
		}(ru.String())
	}
	wg.Wait()
}

// 미리 받아 둔 재생목록 (1분만 보관)
var plCache = struct {
	sync.Mutex
	m map[string]plEntry
}{m: map[string]plEntry{}}

type plEntry struct {
	body string
	at   time.Time
}

func putPlaylist(u, body string) {
	plCache.Lock()
	defer plCache.Unlock()
	for k, e := range plCache.m {
		if time.Since(e.at) > time.Minute {
			delete(plCache.m, k)
		}
	}
	plCache.m[u] = plEntry{body, time.Now()}
}

func takePlaylist(u string) (string, bool) {
	plCache.Lock()
	defer plCache.Unlock()
	e, ok := plCache.m[u]
	if !ok || time.Since(e.at) > time.Minute {
		return "", false
	}
	return e.body, true
}

var (
	fastMu    sync.Mutex
	fastCache = map[string]*fastInfo{}
	fastBad   = map[string]time.Time{}
)

// 같은 영상을 동시에 물으면 하나로 묶음 (재생·미리 받기·장면 미리보기가 겹쳐도 유튜브에는 한 번)
var fastPending = map[string]chan struct{}{}

func fastPlayer(ctx context.Context, id string) (*fastInfo, error) {
	for {
		fastMu.Lock()
		ch, busy := fastPending[id]
		if !busy {
			ch = make(chan struct{})
			fastPending[id] = ch
			fastMu.Unlock()
			f, err := fastPlayerRun(ctx, id)
			fastMu.Lock()
			delete(fastPending, id)
			fastMu.Unlock()
			close(ch)
			return f, err
		}
		fastMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		fastMu.Lock()
		f := fastCache[id]
		_, bad := fastBad[id]
		fastMu.Unlock()
		if f != nil {
			return f, nil
		}
		if bad {
			return nil, errors.New("빠른 경로 불가")
		}
		if isPrep(ctx) {
			return nil, errPrepSkip
		}
	}
}

func fastPlayerRun(ctx context.Context, id string) (*fastInfo, error) {
	fastMu.Lock()
	if f := fastCache[id]; f != nil && time.Since(f.at) < 4*time.Hour && !(f.live && time.Since(f.at) > 40*time.Minute) {
		fastMu.Unlock()
		return f, nil
	}
	badFor := 30 * time.Minute
	if onAndroid {
		badFor = time.Minute // 안드로이드는 다른 길(yt-dlp)이 없으므로 금방 다시 시도
	}
	if t, ok := fastBad[id]; ok && time.Since(t) < badFor {
		fastMu.Unlock()
		return nil, errors.New("빠른 경로 불가")
	}
	fastMu.Unlock()

	// auth: 유튜브가 "로그인하여 봇이 아님을 확인"(LOGIN_REQUIRED)으로 막았을 때, 사용자가 로그인한 구글 계정으로 한 번 더 (12-23 사용자 결정)
	playerReq := func(auth bool) (*http.Request, error) {
		vd := ""
		if !auth {
			vd = visitor()
		}
		cl := map[string]any{
			"clientName": "VISIONOS", "clientVersion": "1.02", "deviceMake": "Apple", "deviceModel": "RealityDevice17,1",
			"userAgent": visionUA, "osName": "visionOS", "osVersion": "26.5.23O471", "hl": "ko", "gl": "KR",
		}
		if vd != "" {
			cl["visitorData"] = vd
		}
		body := map[string]any{
			"videoId":         id,
			"context":         map[string]any{"client": cl},
			"playbackContext": map[string]any{"contentPlaybackContext": map[string]any{"html5Preference": "HTML5_PREF_WANTS"}},
			"contentCheckOk":  true, "racyCheckOk": true,
		}
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, "POST", ytOrigin+"/youtubei/v1/player?prettyPrint=false", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", visionUA)
		req.Header.Set("X-Youtube-Client-Name", "101")
		req.Header.Set("X-Youtube-Client-Version", "1.02")
		req.Header.Set("Origin", ytOrigin)
		if auth {
			if !applyAuth(req) {
				return nil, errNotLoggedIn
			}
		} else if vd != "" {
			req.Header.Set("X-Goog-Visitor-Id", vd)
		}
		return req, nil
	}
	// 한 번 요청: (응답, 상태, HLS 주소)
	doReq := func(auth bool) (map[string]any, string, string, error) {
		req, err := playerReq(auth)
		if err != nil {
			return nil, "", "", err
		}
		if err := ytPlayerGate(ctx); err != nil {
			return nil, "", "", err
		}
		resp, err := httpc.Do(req)
		if err != nil {
			return nil, "", "", err
		}
		if auth {
			absorbSetCookies(resp)
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		var j map[string]any
		if err := json.Unmarshal(data, &j); err != nil {
			return nil, "", "", err
		}
		return j, jstr(j, "playabilityStatus", "status"), jstr(j, "streamingData", "hlsManifestUrl"), nil
	}
	blocked := func(j map[string]any, st string) bool { // 봇 확인
		return st == "LOGIN_REQUIRED" && isBotMsg(jstr(j, "playabilityStatus", "reason"))
	}
	// 챕터는 next 응답에 있으므로 함께 요청
	var chapters []map[string]any
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if isPrep(ctx) { // 미리 받기는 영상 정보만 (챕터는 실제로 열 때)
			return
		}
		if c, ok := chapGet(id); ok {
			chapters = c
			return
		}
		if j, err := itPost(ctx, "next", map[string]any{"videoId": id}, false); err == nil {
			chapters = parseChapters(j)
			chapPut(id, chapters)
		}
	}()
	// 로그인 정보 함께 보내기(기본 켬): 일반 브라우저처럼 처음부터 로그인으로. 로그인이 만료됐으면 로그인 없이 한 번 더
	first := useLogin()
	j, st, mu, err := doReq(first)
	if first && (err != nil || (st != "OK" && !blocked(j, st)) || (st == "OK" && mu == "")) {
		logf("fast %s: 로그인으로 status=%s → 로그인 없이 한 번 더", id, st)
		j, st, mu, err = doReq(false)
	}
	wg.Wait()
	if err != nil {
		return nil, err
	}
	if blocked(j, st) {
		ytNoteBot("빠른 경로 " + id)
	}
	if st != "OK" || mu == "" {
		// 채널 회원 전용 영상: 유튜브가 주는 안내(등급·설명·채널 사진)를 그대로 화면에
		if ypc := jget(j, "playabilityStatus", "errorScreen", "playerLegacyDesktopYpcOfferRenderer"); ypc != nil || strings.Contains(jstr(j, "playabilityStatus", "reason"), "채널 회원") {
			me := &membersErr{Title: ytText(jget(ypc, "itemTitle")), Desc: ytText(jget(ypc, "offerDescription")), Thumb: jstr(ypc, "itemThumbnail")}
			if me.Title == "" {
				me.Title = "회원 전용 콘텐츠"
			}
			if me.Desc == "" {
				me.Desc = jstr(j, "playabilityStatus", "reason")
			}
			me.Thumb = fixURL(me.Thumb)
			return nil, me
		}
		fastMu.Lock()
		fastBad[id] = time.Now()
		fastMu.Unlock()
		logf("fast %s: status=%s hls=%v reason=%s", id, st, mu != "", jstr(j, "playabilityStatus", "reason"))
		return nil, errors.New("빠른 경로 불가: " + st + " " + jstr(j, "playabilityStatus", "reason"))
	}
	// 12-24 (esc9c_5dqx0): 유튜브가 목록은 주는데 화질별 주소가 모두 404 인 때가 있음 → 플레이어가 한참 돌기만 함.
	// 넘기기 전에 화질 하나를 확인해 죽어 있으면 바로 다른 길(yt-dlp)로
	if err := hlsAlive(ctx, mu); err != nil {
		fastMu.Lock()
		fastBad[id] = time.Now()
		fastMu.Unlock()
		logf("fast %s: 영상 주소가 죽어 있음 (%v) → 다른 길로", id, err)
		return nil, errors.New("빠른 경로 불가: 유튜브가 영상 조각을 주지 않음 (" + err.Error() + ")")
	}
	vdet := jget(j, "videoDetails")
	f := &fastInfo{at: time.Now(), manifest: mu, title: jstr(vdet, "title"), channel: jstr(vdet, "author"), chID: jstr(vdet, "channelId"), chapters: chapters}
	f.dur, _ = strconv.ParseFloat(jstr(vdet, "lengthSeconds"), 64)
	f.live, _ = jget(vdet, "isLive").(bool)
	f.thumb = bestThumb(jget(vdet, "thumbnail"))
	f.sbSpec = jstr(j, "storyboards", "playerStoryboardSpecRenderer", "spec")
	for _, c := range jarr(j, "captions", "playerCaptionsTracklistRenderer", "captionTracks") {
		bu := jstr(c, "baseUrl")
		if bu == "" {
			continue
		}
		lang := jstr(c, "languageCode")
		auto := jstr(c, "kind") == "asr"
		key := lang
		if auto {
			key = lang + "-orig"
		}
		name := langName(key, auto)
		if name == "" {
			name = ytText(jget(c, "name"))
		}
		f.caps = append(f.caps, fastCap{Lang: key, Name: name, Auto: auto, URL: fixURL(bu)})
	}
	fastMu.Lock()
	fastCache[id] = f
	fastMu.Unlock()
	return f, nil
}

var reChapterMs = regexp.MustCompile(`^\d+$`)

func parseChapters(j map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range jarr(j, "playerOverlays", "playerOverlayRenderer", "decoratedPlayerBarRenderer", "decoratedPlayerBarRenderer", "playerBar", "multiMarkersPlayerBarRenderer", "markersMap") {
		for _, c := range jarr(m, "value", "chapters") {
			cr := jget(c, "chapterRenderer")
			ms, _ := jget(cr, "timeRangeStartMillis").(float64)
			out = append(out, map[string]any{"start": ms / 1000, "title": ytText(jget(cr, "title"))})
		}
		if len(out) > 0 {
			break
		}
	}
	if len(out) == 0 {
		// 설명란 챕터(참여 패널)
		for _, ep := range jarr(j, "engagementPanels") {
			var walk func(any, int)
			walk = func(o any, d int) {
				if d > 30 {
					return
				}
				switch t := o.(type) {
				case []any:
					for _, v := range t {
						walk(v, d+1)
					}
				case map[string]any:
					if mr, ok := t["macroMarkersListItemRenderer"]; ok {
						ts := jstr(mr, "onTap", "watchEndpoint", "startTimeSeconds")
						if s, err := strconv.ParseFloat(ts, 64); err == nil {
							out = append(out, map[string]any{"start": s, "title": ytText(jget(mr, "title"))})
						}
						return
					}
					for _, v := range t {
						walk(v, d+1)
					}
				}
			}
			if strings.Contains(jstr(ep, "engagementPanelSectionListRenderer", "panelIdentifier"), "macro-markers") {
				walk(ep, 0)
			}
			if len(out) > 0 {
				break
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a]["start"].(float64) < out[b]["start"].(float64) })
	for i := range out {
		if i+1 < len(out) {
			out[i]["end"] = out[i+1]["start"]
		}
	}
	return out
}

// 마스터 재생목록에서 코덱 계열별 최고 화질
func hlsFamilies(ctx context.Context, id, manifest string) (map[string]int, string, error) {
	b, err := fastMasterBody(ctx, id, manifest)
	if err != nil {
		return nil, "", err
	}
	fams := map[string]int{}
	reRes := regexp.MustCompile(`RESOLUTION=(\d+)x(\d+)`)
	reCod := regexp.MustCompile(`CODECS="([a-z0-9]+)`)
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "#EXT-X-STREAM-INF") {
			continue
		}
		c := reCod.FindStringSubmatch(l)
		r := reRes.FindStringSubmatch(l)
		if c == nil || r == nil {
			continue
		}
		w, _ := strconv.Atoi(r[1])
		h, _ := strconv.Atoi(r[2])
		if w < h {
			h = w
		}
		if h > fams[c[1]] {
			fams[c[1]] = h
		}
	}
	return fams, b, nil
}

// /api/play 빠른 경로
func fastPlayInfo(ctx context.Context, id string) (map[string]any, error) {
	f, err := fastPlayer(ctx, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "title": f.title, "duration": f.dur, "live": f.live, "channel": f.channel, "channelId": f.chID, "thumb": f.thumb,
		"video": []any{}, "audio": []any{}, "muxed": []any{}, "chapters": f.chapters, "fast": true}
	var caps []map[string]any
	for _, c := range f.caps {
		caps = append(caps, map[string]any{"lang": c.Lang, "name": c.Name, "auto": c.Auto, "url": "/sub?id=" + id + "&l=" + url.QueryEscape(c.Lang) + "&fast=1"})
	}
	out["captions"] = caps
	if f.live {
		out["hls"] = "/hls/m?u=" + b64(f.manifest)
		return out, nil
	}
	fams, body, err := hlsFamilies(ctx, id, f.manifest)
	if err != nil || len(fams) == 0 {
		return nil, errors.New("HLS 목록을 읽지 못함")
	}
	if l, ok := masterLoudness(body); ok {
		out["loudness"] = l
	}
	out["hlsMaster"] = "/hls/master?id=" + id
	out["hlsFams"] = fams
	return out, nil
}

func fastManifest(id string) string {
	fastMu.Lock()
	defer fastMu.Unlock()
	if f := fastCache[id]; f != nil {
		return f.manifest
	}
	return ""
}

func fastCaption(id, lang string) string {
	fastMu.Lock()
	defer fastMu.Unlock()
	if f := fastCache[id]; f != nil {
		for _, c := range f.caps {
			if c.Lang == lang {
				u := c.URL
				if strings.Contains(u, "fmt=") {
					u = regexp.MustCompile(`fmt=[^&]*`).ReplaceAllString(u, "fmt=vtt")
				} else {
					u += "&fmt=vtt"
				}
				return u
			}
		}
	}
	return ""
}

// ---------------- 진행 막대 미리보기 (스토리보드) ----------------

type sbLevel struct {
	W        int      `json:"w"`
	H        int      `json:"h"`
	Count    int      `json:"count"`
	Cols     int      `json:"cols"`
	Rows     int      `json:"rows"`
	Interval float64  `json:"interval"` // 초
	URLs     []string `json:"urls"`
}

var (
	sbMu2    sync.Mutex
	sbCache2 = map[string][]sbLevel{}
)

var reSBSpec = regexp.MustCompile(`"playerStoryboardSpecRenderer":\{"spec":"([^"]+)"`)

func parseSBSpec(spec string, dur float64) []sbLevel {
	spec = strings.ReplaceAll(spec, `\u0026`, "&")
	parts := strings.Split(spec, "|")
	if len(parts) < 2 {
		return nil
	}
	base := parts[0]
	var out []sbLevel
	for i, p := range parts[1:] {
		f := strings.Split(p, "#")
		if len(f) < 8 {
			continue
		}
		atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
		lv := sbLevel{W: atoi(f[0]), H: atoi(f[1]), Count: atoi(f[2]), Cols: atoi(f[3]), Rows: atoi(f[4])}
		ms, _ := strconv.ParseFloat(f[5], 64)
		lv.Interval = ms / 1000
		if lv.Interval <= 0 && lv.Count > 0 && dur > 0 {
			lv.Interval = dur / float64(lv.Count)
		}
		name, sigh := f[6], f[7]
		per := lv.Cols * lv.Rows
		if per <= 0 || lv.Count <= 0 {
			continue
		}
		pages := (lv.Count + per - 1) / per
		for pg := 0; pg < pages; pg++ {
			n := strings.ReplaceAll(name, "$M", strconv.Itoa(pg))
			u := strings.ReplaceAll(strings.ReplaceAll(base, "$L", strconv.Itoa(i)), "$N", n)
			if sigh != "" {
				u += "&sigh=" + sigh
			}
			lv.URLs = append(lv.URLs, u)
		}
		out = append(out, lv)
	}
	return out
}

func storyboard(ctx context.Context, id string) []sbLevel {
	sbMu2.Lock()
	if v, ok := sbCache2[id]; ok {
		sbMu2.Unlock()
		return v
	}
	sbMu2.Unlock()
	spec, dur := "", 0.0
	fastMu.Lock()
	if f := fastCache[id]; f != nil {
		spec, dur = f.sbSpec, f.dur
	}
	fastMu.Unlock()
	if spec == "" {
		// 영상 페이지의 초기 플레이어 정보에서
		req, _ := http.NewRequestWithContext(ctx, "GET", ytOrigin+"/watch?v="+id+"&hl=ko", nil)
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
		clientVerMu.Lock()
		if visitorCookie != "" {
			req.Header.Set("Cookie", visitorCookie)
		}
		clientVerMu.Unlock()
		if resp, err := httpc.Do(req); err == nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
			resp.Body.Close()
			if m := reSBSpec.FindSubmatch(b); m != nil {
				spec = string(m[1])
			}
			if m := regexp.MustCompile(`"lengthSeconds":"(\d+)"`).FindSubmatch(b); m != nil && dur == 0 {
				dur, _ = strconv.ParseFloat(string(m[1]), 64)
			}
		}
	}
	lv := parseSBSpec(spec, dur)
	sbMu2.Lock()
	sbCache2[id] = lv
	sbMu2.Unlock()
	return lv
}

// 채널 회원 전용 영상 (멤버십 가입이 필요)
type membersErr struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
	Thumb string `json:"thumb,omitempty"`
}

func (e *membersErr) Error() string { return e.Desc }

// HLS 목록에서 첫 화질 목록을 받아 봄 (몇백 ms). 404·403 이면 그 목록은 못 씀
func hlsAlive(ctx context.Context, manifest string) error {
	c, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	get := func(u string) ([]byte, error) {
		req, _ := http.NewRequestWithContext(c, "GET", u, nil)
		req.Header.Set("User-Agent", visionUA)
		resp, err := httpc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	}
	m, err := get(manifest)
	if err != nil {
		return err
	}
	for _, l := range strings.Split(string(m), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "http") {
			if _, err := get(l); err != nil {
				return fmt.Errorf("화질 목록 %v", err)
			}
			return nil
		}
	}
	return nil // 형식이 달라 확인 못 하면 그대로 씀
}
