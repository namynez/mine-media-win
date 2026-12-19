package main

// 안드로이드(폰)에서 yt-dlp 없이 유튜브를 쓰는 길 — TubeDeck 안드로이드 앱과 같은 방식
//   검색: 유튜브 내부 API(innertube) — 유튜브 뮤직 '노래'(WEB_REMIX) → 일반 검색(WEB)
//   소리: visionOS 클라이언트의 HLS 재생목록 → 소리 조각을 받아 M4A 파일 하나로 (aacmux.go)
// 로그인은 쓰지 않음 (방문자 ID만)

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ytOrigin   = "https://www.youtube.com"
	ytmOrigin  = "https://music.youtube.com"
	ytWebVer   = "2.20261203.03.00"
	ytMusicVer = "1.20261201.01.00"
	ytxUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	visionUA   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
	// 유튜브 뮤직 검색의 '노래' 거르개
	ytmSongsParams = "EgWKAQIIAWoMEA4QChADEAQQCRAF"
)

var ytxHTTP = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	},
}

var (
	ytxMu      sync.Mutex
	ytxVisitor string
	ytxCookie  string
	ytxVisAt   time.Time
)

var reYtVisitor = regexp.MustCompile(`"VISITOR_DATA":"([^"]+)"`)

// 방문자 ID (없으면 검색·재생 정보가 잘 나오지 않음): 한 번 받아 저장
func ytxVisitorData() (string, string) {
	ytxMu.Lock()
	defer ytxMu.Unlock()
	if ytxVisitor != "" {
		return ytxVisitor, ytxCookie
	}
	p := filepath.Join(appDir, "visitor.txt")
	if b, err := os.ReadFile(p); err == nil {
		parts := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)
		if len(parts) == 2 && parts[0] != "" {
			ytxVisitor, ytxCookie = parts[0], parts[1]
			return ytxVisitor, ytxCookie
		}
	}
	if time.Since(ytxVisAt) < 30*time.Second { // 방금 실패했으면 잠깐 쉼
		return "", ""
	}
	ytxVisAt = time.Now()
	req, _ := http.NewRequest("GET", ytOrigin+"/?hl=ko&gl=KR", nil)
	req.Header.Set("User-Agent", ytxUA)
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
	req.Header.Set("Cookie", "SOCS=CAI; PREF=hl=ko&gl=KR")
	resp, err := ytxHTTP.Do(req)
	if err != nil {
		logf("visitor: %v", err)
		return "", ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if m := reYtVisitor.FindSubmatch(b); m != nil {
		ytxVisitor = strings.ReplaceAll(string(m[1]), "\\u003d", "=")
	}
	var cs []string
	for _, c := range resp.Cookies() {
		if c.Name == "VISITOR_INFO1_LIVE" || c.Name == "VISITOR_PRIVACY_METADATA" || c.Name == "YSC" {
			cs = append(cs, c.Name+"="+c.Value)
		}
	}
	cs = append(cs, "SOCS=CAI", "PREF=hl=ko&gl=KR")
	ytxCookie = strings.Join(cs, "; ")
	if ytxVisitor != "" {
		os.WriteFile(p, []byte(ytxVisitor+"\n"+ytxCookie), 0644)
	}
	return ytxVisitor, ytxCookie
}

// innertube 호출: music=true 면 유튜브 뮤직(WEB_REMIX)
func ytxPost(ctx context.Context, music bool, endpoint string, body map[string]any) (map[string]any, error) {
	vd, ck := ytxVisitorData()
	origin, name, ver, num := ytOrigin, "WEB", ytWebVer, "1"
	if music {
		origin, name, ver, num = ytmOrigin, "WEB_REMIX", ytMusicVer, "67"
	}
	body["context"] = map[string]any{"client": map[string]any{
		"clientName": name, "clientVersion": ver, "hl": "ko", "gl": "KR", "visitorData": vd,
		"timeZone": "Asia/Seoul", "utcOffsetMinutes": 540,
	}}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", origin+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ytxUA)
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	req.Header.Set("X-Youtube-Client-Name", num)
	req.Header.Set("X-Youtube-Client-Version", ver)
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
	if vd != "" {
		req.Header.Set("X-Goog-Visitor-Id", vd)
	}
	if ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := ytxHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("유튜브 응답 오류 HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------- JSON 도우미 ----------

func xget(o any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := o.(map[string]any)
			if !ok {
				return nil
			}
			o = m[k]
		case int:
			a, ok := o.([]any)
			if !ok || k < 0 || k >= len(a) {
				return nil
			}
			o = a[k]
		}
	}
	return o
}

func xstr(o any, path ...any) string {
	switch v := xget(o, path...).(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func xarr(o any, path ...any) []any { a, _ := xget(o, path...).([]any); return a }

func xtext(o any) string {
	m, ok := o.(map[string]any)
	if !ok {
		s, _ := o.(string)
		return s
	}
	if s, ok := m["simpleText"].(string); ok {
		return s
	}
	if s, ok := m["content"].(string); ok {
		return s
	}
	var sb strings.Builder
	for _, r := range xarr(m, "runs") {
		sb.WriteString(xstr(r, "text"))
	}
	return sb.String()
}

// 아무 깊이에서 key 를 가진 객체를 모두 모음 (순서 유지)
func xcollect(o any, key string, depth int, out *[]any) {
	if depth > 40 {
		return
	}
	switch t := o.(type) {
	case map[string]any:
		if v, ok := t[key]; ok {
			*out = append(*out, v)
			return
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys) // 맵 순서는 무작위 → 같은 결과가 나오게
		for _, k := range keys {
			xcollect(t[k], key, depth+1, out)
		}
	case []any:
		for _, v := range t {
			xcollect(v, key, depth+1, out)
		}
	}
}

var reClock = regexp.MustCompile(`^(\d+):(\d{2})(?::(\d{2}))?$`)

func clockSecs(s string) float64 {
	m := reClock.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	if m[3] != "" {
		c, _ := strconv.Atoi(m[3])
		return float64(a*3600 + b*60 + c)
	}
	return float64(a*60 + b)
}

// ---------- 검색 ----------

// target: yt-dlp 와 같은 꼴 ("https://music.youtube.com/search?q=...#songs" 또는 "ytsearch10:검색어")
func ytxSearch(target string, limit int) ([]candidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if strings.HasPrefix(target, ytmOrigin+"/search") {
		u, _ := url.Parse(target)
		return ytxMusicSearch(ctx, u.Query().Get("q"), limit)
	}
	q := target
	if i := strings.Index(target, ":"); i >= 0 && strings.HasPrefix(target, "ytsearch") {
		q = target[i+1:]
	}
	return ytxWebSearch(ctx, q, limit)
}

func ytxMusicSearch(ctx context.Context, q string, limit int) ([]candidate, error) {
	j, err := ytxPost(ctx, true, "search", map[string]any{"query": q, "params": ytmSongsParams})
	if err != nil {
		return nil, err
	}
	var items []any
	xcollect(j, "musicResponsiveListItemRenderer", 0, &items)
	var out []candidate
	for _, it := range items {
		id := xstr(it, "playlistItemData", "videoId")
		if id == "" {
			id = xstr(it, "overlay", "musicItemThumbnailOverlayRenderer", "content", "musicPlayButtonRenderer", "playNavigationEndpoint", "watchEndpoint", "videoId")
		}
		if !reVideoID.MatchString(id) {
			continue
		}
		cols := xarr(it, "flexColumns")
		title := xtext(xget(cols, 0, "musicResponsiveListItemFlexColumnRenderer", "text"))
		var artists []string
		var dur float64
		for ci, c := range cols {
			if ci == 0 {
				continue
			}
			for _, r := range xarr(c, "musicResponsiveListItemFlexColumnRenderer", "text", "runs") {
				t := strings.TrimSpace(xstr(r, "text"))
				if s := clockSecs(t); s > 0 {
					dur = s
					continue
				}
				pt := xstr(r, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType")
				if pt == "MUSIC_PAGE_TYPE_ARTIST" || pt == "MUSIC_PAGE_TYPE_USER_CHANNEL" {
					artists = append(artists, t)
				}
			}
		}
		if dur == 0 {
			for _, c := range xarr(it, "fixedColumns") {
				if s := clockSecs(xtext(xget(c, "musicResponsiveListItemFixedColumnRenderer", "text"))); s > 0 {
					dur = s
				}
			}
		}
		if len(artists) == 0 { // 가수 링크가 없으면 두 번째 칸의 첫 글자
			if t := strings.TrimSpace(xstr(cols, 1, "musicResponsiveListItemFlexColumnRenderer", "text", "runs", 0, "text")); t != "" && t != "노래" && t != "Song" {
				artists = append(artists, t)
			}
		}
		out = append(out, candidate{ID: id, Title: title, Channel: strings.Join(artists, ", "), Dur: dur})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func ytxWebSearch(ctx context.Context, q string, limit int) ([]candidate, error) {
	j, err := ytxPost(ctx, false, "search", map[string]any{"query": q, "params": "EgIQAQ%3D%3D"}) // 영상만
	if err != nil {
		return nil, err
	}
	var out []candidate
	seen := map[string]bool{}
	var vrs []any
	xcollect(j, "videoRenderer", 0, &vrs)
	for _, v := range vrs {
		id := xstr(v, "videoId")
		if !reVideoID.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		ch := xtext(xget(v, "ownerText"))
		if ch == "" {
			ch = xtext(xget(v, "longBylineText"))
		}
		out = append(out, candidate{ID: id, Title: xtext(xget(v, "title")), Channel: ch, Dur: clockSecs(xtext(xget(v, "lengthText")))})
	}
	// 새 꼴(lockupViewModel)
	var lks []any
	xcollect(j, "lockupViewModel", 0, &lks)
	for _, v := range lks {
		id := xstr(v, "contentId")
		if xstr(v, "contentType") != "LOCKUP_CONTENT_TYPE_VIDEO" || !reVideoID.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		meta := xget(v, "metadata", "lockupMetadataViewModel")
		c := candidate{ID: id, Title: xtext(xget(meta, "title"))}
		if rows := xarr(meta, "metadata", "contentMetadataViewModel", "metadataRows"); len(rows) > 0 {
			c.Channel = strings.TrimSpace(xstr(rows[0], "metadataParts", 0, "text", "content"))
		}
		thumb := xget(v, "contentImage", "thumbnailViewModel")
		for _, ov := range xarr(thumb, "overlays") {
			for _, b := range append(xarr(ov, "thumbnailBottomOverlayViewModel", "badges"), xarr(ov, "thumbnailOverlayBadgeViewModel", "thumbnailBadges")...) {
				if s := clockSecs(xstr(b, "thumbnailBadgeViewModel", "text")); s > 0 {
					c.Dur = s
				}
			}
		}
		out = append(out, c)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ---------- 소리 받기 ----------

type ytxSeg struct {
	url string
	rng string
}

var reHlsAttr = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

func hlsAttrMap(line string) map[string]string {
	m := map[string]string{}
	if i := strings.Index(line, ":"); i >= 0 {
		line = line[i+1:]
	}
	for _, kv := range reHlsAttr.FindAllStringSubmatch(line, -1) {
		m[kv[1]] = strings.Trim(kv[2], `"`)
	}
	return m
}

func ytxGet(ctx context.Context, u, rng string) ([]byte, error) {
	return ytxGetUA(ctx, u, rng, visionUA)
}

func ytxGetUA(ctx context.Context, u, rng, ua string) ([]byte, error) {
	var last error
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * 1500 * time.Millisecond):
			}
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		req.Header.Set("User-Agent", ua)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := ytxHTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			last = fmt.Errorf("HTTP %d", resp.StatusCode)
			if resp.StatusCode == 403 || resp.StatusCode == 404 {
				return nil, last
			}
			continue
		}
		if err != nil {
			last = err
			continue
		}
		return b, nil
	}
	return nil, last
}

// visionOS 플레이어 정보 → HLS 마스터 주소
func ytxPlayer(ctx context.Context, id string) (string, error) {
	vd, _ := ytxVisitorData()
	body := map[string]any{
		"videoId": id,
		"context": map[string]any{"client": map[string]any{
			"clientName": "VISIONOS", "clientVersion": "1.02", "deviceMake": "Apple", "deviceModel": "RealityDevice17,1",
			"userAgent": visionUA, "osName": "visionOS", "osVersion": "26.5.23O471", "hl": "ko", "gl": "KR", "visitorData": vd,
		}},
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
	if vd != "" {
		req.Header.Set("X-Goog-Visitor-Id", vd)
	}
	ytxPace()
	resp, err := ytxHTTP.Do(req)
	if err != nil {
		return "", err
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	resp.Body.Close()
	var j map[string]any
	if err := json.Unmarshal(data, &j); err != nil {
		return "", fmt.Errorf("재생 정보 오류 (HTTP %d)", resp.StatusCode)
	}
	st := xstr(j, "playabilityStatus", "status")
	mu := xstr(j, "streamingData", "hlsManifestUrl")
	if st != "OK" || mu == "" {
		reason := xstr(j, "playabilityStatus", "reason")
		if reason == "" {
			reason = st
		}
		return "", errors.New("재생할 수 없는 영상: " + reason)
	}
	return mu, nil
}

// 마스터에서 받을 소리 재생목록 후보 (좋은 순서)
func ytxAudioCandidates(master string, base *url.URL) []string {
	lines := strings.Split(strings.ReplaceAll(master, "\r\n", "\n"), "\n")
	type cand struct {
		uri   string
		score int
	}
	groupCodec := map[string]string{}
	var lowVariant string
	lowBW := int(^uint(0) >> 1)
	for i, l := range lines {
		if strings.HasPrefix(l, "#EXT-X-STREAM-INF") && i+1 < len(lines) {
			a := hlsAttrMap(l)
			if g := a["AUDIO"]; g != "" && groupCodec[g] == "" {
				for _, c := range strings.Split(a["CODECS"], ",") {
					if strings.HasPrefix(c, "mp4a") {
						groupCodec[g] = c
					}
				}
			}
			if bw, _ := strconv.Atoi(a["BANDWIDTH"]); a["AUDIO"] == "" && strings.Contains(a["CODECS"], "mp4a") && bw < lowBW {
				lowBW, lowVariant = bw, strings.TrimSpace(lines[i+1])
			}
		}
	}
	var cs []cand
	for _, l := range lines {
		if !strings.HasPrefix(l, "#EXT-X-MEDIA") || !strings.Contains(l, "TYPE=AUDIO") {
			continue
		}
		a := hlsAttrMap(l)
		u, err := base.Parse(a["URI"])
		if err != nil || a["URI"] == "" {
			continue
		}
		sc := 0
		codec := groupCodec[a["GROUP-ID"]]
		switch {
		case codec == "mp4a.40.2":
			sc += 30 // AAC-LC (보통 128k)
		case strings.HasPrefix(codec, "mp4a"):
			sc += 15
		case codec == "":
			sc += 5
		}
		lowQ := cellLowQ()
		if a["GROUP-ID"] == "234" || strings.Contains(a["URI"], "/itag/234/") || strings.Contains(a["URI"], "itag=234") {
			sc += 20
		}
		if a["GROUP-ID"] == "233" || strings.Contains(a["URI"], "/itag/233/") {
			sc += 5
			if lowQ {
				sc += 30
			}
		}
		ln := strings.ToLower(l)
		if strings.Contains(ln, "original") || strings.Contains(l, `.4"`) {
			sc += 4 // 원래 언어 (자동 더빙이 아닌 것)
		} else if strings.Contains(l, "DEFAULT=YES") {
			sc += 2
		}
		cs = append(cs, cand{u.String(), sc})
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	var out []string
	seen := map[string]bool{}
	for _, c := range cs {
		if !seen[c.uri] {
			seen[c.uri] = true
			out = append(out, c.uri)
		}
	}
	if lowVariant != "" { // 소리가 따로 없으면 가장 작은 영상+소리 묶음에서 소리만
		if u, err := base.Parse(lowVariant); err == nil {
			out = append(out, u.String())
		}
	}
	return out
}

// 미디어 재생목록 → 조각 목록
func ytxMediaSegs(body string, base *url.URL) (segs []ytxSeg, fmp4 bool, err error) {
	var pend string
	var nextOff int64
	rangeOf := func(br string) string {
		p := strings.SplitN(br, "@", 2)
		n, _ := strconv.ParseInt(p[0], 10, 64)
		off := nextOff
		if len(p) == 2 {
			off, _ = strconv.ParseInt(p[1], 10, 64)
		}
		nextOff = off + n
		return fmt.Sprintf("bytes=%d-%d", off, off+n-1)
	}
	ended := false
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		l := strings.TrimSpace(raw)
		switch {
		case l == "":
		case strings.HasPrefix(l, "#EXT-X-KEY") && !strings.Contains(l, "METHOD=NONE"):
			return nil, false, errors.New("암호화된 소리")
		case strings.HasPrefix(l, "#EXT-X-MAP"):
			a := hlsAttrMap(l)
			u, e := base.Parse(a["URI"])
			if e != nil {
				return nil, false, e
			}
			s := ytxSeg{url: u.String()}
			if br := a["BYTERANGE"]; br != "" {
				nextOff = 0
				s.rng = rangeOf(br)
			}
			if len(segs) == 0 {
				segs = append(segs, s)
				fmp4 = true
			}
		case strings.HasPrefix(l, "#EXT-X-BYTERANGE:"):
			pend = rangeOf(strings.TrimPrefix(l, "#EXT-X-BYTERANGE:"))
		case strings.HasPrefix(l, "#EXT-X-ENDLIST"):
			ended = true
		case strings.HasPrefix(l, "#"):
		default:
			u, e := base.Parse(l)
			if e != nil {
				return nil, false, e
			}
			segs = append(segs, ytxSeg{url: u.String(), rng: pend})
			pend = ""
		}
	}
	if !ended {
		return nil, false, errors.New("실시간 방송은 받을 수 없습니다")
	}
	if len(segs) == 0 {
		return nil, false, errors.New("소리 조각 없음")
	}
	return segs, fmp4, nil
}

// 곡 하나의 소리를 받아 dst(.m4a)에 저장
//  1. 안드로이드 VR 클라이언트의 소리 파일(itag 140 AAC) — 파일 하나라 빠르고 안정적
//  2. 안 되면 visionOS 클라이언트의 HLS 소리 조각
//
// 방금 실패한 곡은 30초 동안 다시 묻지 않음 (화면이 되풀이해 물어 유튜브가 막는 것을 피함)
var (
	ytxFailMu sync.Mutex
	ytxFail   = map[string]struct {
		at  time.Time
		err error
	}{}
)

// 유튜브가 '나중에 다시 시도해 주세요'로 막으면(요청이 너무 잦다고 볼 때) 잠시 쉼
var (
	ytxPaceMu      sync.Mutex
	ytxLastPlayer  time.Time
	ytxLimitedTill time.Time
	ytxVisReset    time.Time
)

// 재생 정보 요청 사이에 간격을 둠
func ytxPace() {
	ytxPaceMu.Lock()
	wait := 800*time.Millisecond - time.Since(ytxLastPlayer)
	if wait > 0 {
		ytxLastPlayer = ytxLastPlayer.Add(800 * time.Millisecond)
	} else {
		ytxLastPlayer = time.Now()
	}
	ytxPaceMu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
}

func ytxLimited() bool {
	ytxPaceMu.Lock()
	defer ytxPaceMu.Unlock()
	return time.Now().Before(ytxLimitedTill)
}

func isTryLater(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "나중에 다시") || strings.Contains(strings.ToLower(err.Error()), "try again later"))
}

// 방문자 ID를 새로 받음 (막힌 방문자 ID를 버림) — 10분에 한 번까지
func ytxVisitorRenew() bool {
	ytxPaceMu.Lock()
	if time.Since(ytxVisReset) < 10*time.Minute {
		ytxPaceMu.Unlock()
		return false
	}
	ytxVisReset = time.Now()
	ytxPaceMu.Unlock()
	ytxMu.Lock()
	ytxVisitor, ytxCookie, ytxVisAt = "", "", time.Time{}
	os.Remove(filepath.Join(appDir, "visitor.txt"))
	ytxMu.Unlock()
	logf("유튜브가 막음 → 방문자 ID 새로 받기")
	return true
}

func ytxDownloadAudio(id, dst string) error {
	ytxFailMu.Lock()
	if f, ok := ytxFail[id]; ok && time.Since(f.at) < 30*time.Second {
		ytxFailMu.Unlock()
		return f.err
	}
	ytxFailMu.Unlock()
	try := func() error {
		if time.Now().UnixMilli() < ytxVRDownTill.Load() { // VR 길이 막혀 있음: 바로 HLS (곡마다 헛걸음하지 않게)
			return ytxDownloadHLS(id, dst)
		}
		err := ytxDownloadVR(id, dst)
		if err != nil {
			logf("소리 받기(VR) %s: %v → HLS", id, err)
			if strings.Contains(err.Error(), "HTTP 403") {
				ytxVRDownTill.Store(time.Now().Add(6 * time.Hour).UnixMilli())
			}
			err = ytxDownloadHLS(id, dst)
		}
		return err
	}
	err := try()
	if isTryLater(err) {
		ytxPaceMu.Lock()
		ytxLimitedTill = time.Now().Add(10 * time.Minute) // 리스트 곡 보관(자동 받기)은 10분 쉼
		ytxPaceMu.Unlock()
		if ytxVisitorRenew() {
			err = try()
		}
	}
	ytxFailMu.Lock()
	if err != nil {
		ytxFail[id] = struct {
			at  time.Time
			err error
		}{time.Now(), err}
	} else {
		delete(ytxFail, id)
	}
	ytxFailMu.Unlock()
	return err
}

const (
	vrVer = "1.65.10"
	vrUA  = "com.google.android.apps.youtube.vr.oculus/1.65.10 (Linux; U; Android 12L; eureka-user Build/SQ3A.220605.009.A1) gzip"
)

// 이 곡은 AAC로 받기 (아이폰에서 Opus(CAF)를 열지 못했거나 옮겨 담지 못한 곡)
var ytxForceAAC sync.Map

// VR 길이 403으로 막히면 6시간 동안 쓰지 않음
var ytxVRDownTill atomic.Int64

// 안드로이드 VR 클라이언트: 소리 파일 주소를 바로 줌 (서명 풀기 필요 없음)

// VR 클라이언트 재생 정보 (소리 파일 주소·크기)
func ytxVRPlayer(ctx context.Context, id string) (map[string]any, error) {
	vd, _ := ytxVisitorData()
	body := map[string]any{
		"videoId": id,
		"context": map[string]any{"client": map[string]any{
			"clientName": "ANDROID_VR", "clientVersion": vrVer, "deviceMake": "Oculus", "deviceModel": "Quest 3",
			"androidSdkVersion": 32, "userAgent": vrUA, "osName": "Android", "osVersion": "12L", "hl": "ko", "gl": "KR", "visitorData": vd,
		}},
		"playbackContext": map[string]any{"contentPlaybackContext": map[string]any{"html5Preference": "HTML5_PREF_WANTS"}},
		"contentCheckOk":  true, "racyCheckOk": true,
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", ytOrigin+"/youtubei/v1/player?prettyPrint=false", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", vrUA)
	req.Header.Set("X-Youtube-Client-Name", "28")
	req.Header.Set("X-Youtube-Client-Version", vrVer)
	req.Header.Set("Origin", ytOrigin)
	if vd != "" {
		req.Header.Set("X-Goog-Visitor-Id", vd)
	}
	ytxPace()
	resp, err := ytxHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	resp.Body.Close()
	var j map[string]any
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("재생 정보 오류 (HTTP %d)", resp.StatusCode)
	}
	if st := xstr(j, "playabilityStatus", "status"); st != "OK" {
		return nil, errors.New("재생할 수 없는 영상: " + st + " " + xstr(j, "playabilityStatus", "reason"))
	}
	return j, nil
}

// 영상 길이(초): 웹 재생 정보의 videoDetails.lengthSeconds (재생 주소는 안 써서 재생 가능 여부와 상관없이 옴)
// 폰의 VR 클라이언트가 봇 확인(LOGIN_REQUIRED)으로 막혀 길이를 모르던 것 → 이걸로 (2026-12-19 확인: WEB 은 UNPLAYABLE 이어도 길이를 줌)
func ytxLength(ctx context.Context, id string) float64 {
	j, err := ytxPost(ctx, false, "player", map[string]any{"videoId": id, "contentCheckOk": true, "racyCheckOk": true})
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseFloat(xstr(j, "videoDetails", "lengthSeconds"), 64)
	return v
}

// 폰이 받을 소리 파일 크기 (AAC 약 128k · 절약 음질 약 48k) 와 길이 — 유튜브 주소로 찾을 때 미리 알려 줌
func ytxAudioSize(ctx context.Context, id string) (aac, lq int64, dur float64, err error) {
	j, err := ytxVRPlayer(ctx, id)
	if err != nil {
		return 0, 0, 0, err
	}
	if s, e := strconv.ParseFloat(xstr(j, "videoDetails", "lengthSeconds"), 64); e == nil {
		dur = s
	}
	for _, f := range xarr(j, "streamingData", "adaptiveFormats") {
		n, _ := strconv.ParseInt(xstr(f, "contentLength"), 10, 64)
		if d := xget(f, "audioTrack", "audioIsDefault"); d == false {
			continue
		}
		switch xstr(f, "itag") {
		case "140":
			aac = n
		case "139":
			lq = n
		}
		if dur == 0 {
			if ms, e := strconv.ParseFloat(xstr(f, "approxDurationMs"), 64); e == nil {
				dur = ms / 1000
			}
		}
	}
	return
}

func ytxDownloadVR(id, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	j, err := ytxVRPlayer(ctx, id)
	if err != nil {
		return err
	}
	// 소리 고르기: 원래 언어(기본 소리) · 가장 좋은 음질 먼저
	// 폰은 AAC(140, 약 128k)만 받음: Opus를 받던 이 길(VR 클라이언트)은 유튜브가 2026-08-17부터 막았고,
	// Opus는 PC가 받아 둔 파일을 동기화로 옮겨 씀 (syncyt.go). 아래 Opus 처리는 길이 다시 열릴 때를 위해 남겨 둠
	var best map[string]any
	bestSc := -1
	lq := cellLowQ()
	opusOK := false
	for _, f := range xarr(j, "streamingData", "adaptiveFormats") {
		m, _ := f.(map[string]any)
		mt := xstr(m, "mimeType")
		u := xstr(m, "url")
		isOpus := strings.HasPrefix(mt, "audio/webm") && strings.Contains(mt, "opus")
		if u == "" || !(strings.HasPrefix(mt, "audio/mp4") && strings.Contains(mt, "mp4a") || opusOK && isOpus) {
			continue
		}
		sc := 0
		switch xstr(m, "itag") {
		case "251":
			sc += 45
		case "140":
			sc += 30
		case "139":
			sc += 5
			if lq { // 절약 음질: 약 48kbps (데이터 1/3)
				sc += 40
			}
		default:
			sc += 10
		}
		if d, ok := xget(m, "audioTrack", "audioIsDefault").(bool); ok && d {
			sc += 50
		} else if xget(m, "audioTrack") == nil {
			sc += 50
		}
		if xstr(m, "isDrc") == "true" {
			sc -= 3
		}
		if sc > bestSc {
			best, bestSc = m, sc
		}
	}
	if best == nil {
		return errors.New("소리 파일이 없음")
	}
	webm := strings.HasPrefix(xstr(best, "mimeType"), "audio/webm")
	ytxLQ.Store(id, xstr(best, "itag") == "139") // 절약 음질로 받았는지 (보관할 때 Wi-Fi에서 다시 받기)
	u := xstr(best, "url")
	size, _ := strconv.ParseInt(xstr(best, "contentLength"), 10, 64)
	if size <= 0 || size > 200<<20 {
		return fmt.Errorf("소리 파일 크기를 알 수 없음 (%d)", size)
	}
	// 1MB씩 나눠 동시에 받기 (한 번에 크게 받으면 유튜브가 느리게 줌)
	const chunk = 1 << 20
	n := int((size + chunk - 1) / chunk)
	parts := make([][]byte, n)
	errs := make([]error, n)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			a := int64(i) * chunk
			e := min(a+chunk, size) - 1
			parts[i], errs[i] = ytxGetUA(ctx, u+"&range="+strconv.FormatInt(a, 10)+"-"+strconv.FormatInt(e, 10), "", vrUA)
			if errs[i] == nil && int64(len(parts[i])) != e-a+1 {
				errs[i] = fmt.Errorf("조각 크기 다름 %d/%d", len(parts[i]), e-a+1)
			}
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	whole := make([]byte, 0, size)
	for _, p := range parts {
		whole = append(whole, p...)
	}
	if webm { // Opus: 받은 webm 그대로 (아이폰은 CAF로 옮겨 담음), 예전 m4a가 있으면 지움
		wdst := strings.TrimSuffix(dst, filepath.Ext(dst)) + ".webm"
		if runtime.GOOS == "ios" {
			c, err := webmOpusToCAF(whole)
			if err != nil { // 옮겨 담지 못하면 이 곡은 AAC로 다시
				logf("Opus → CAF 실패 %s: %v · AAC로 다시 받음", id, err)
				ytxForceAAC.Store(id, true)
				return ytxDownloadVR(id, dst)
			}
			whole = c
			wdst = strings.TrimSuffix(dst, filepath.Ext(dst)) + ".caf"
		}
		tmp := wdst + ".part"
		if err := os.WriteFile(tmp, whole, 0644); err != nil {
			return err
		}
		if err := os.Rename(tmp, wdst); err != nil {
			return err
		}
		if dst != wdst {
			os.Remove(dst)
		}
		return nil
	}
	out, err := hlsToM4A([][]byte{whole}, true)
	if err != nil {
		return fmt.Errorf("소리 파일 변환: %v", err)
	}
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, out, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func ytxDownloadHLS(id, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	mu, err := ytxPlayer(ctx, id)
	if err != nil {
		return err
	}
	mb, err := ytxGet(ctx, mu, "")
	if err != nil {
		return fmt.Errorf("재생목록을 받지 못함: %v", err)
	}
	base, _ := url.Parse(mu)
	cands := ytxAudioCandidates(string(mb), base)
	if len(cands) == 0 {
		return errors.New("소리 재생목록이 없습니다")
	}
	var last error
	for ci, cu := range cands {
		if ci >= 3 {
			break
		}
		body, err := ytxGet(ctx, cu, "")
		if err != nil {
			last = err
			continue
		}
		cb, _ := url.Parse(cu)
		segs, fm, err := ytxMediaSegs(string(body), cb)
		if err != nil {
			last = err
			continue
		}
		parts := make([][]byte, len(segs))
		errs := make([]error, len(segs))
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, s := range segs {
			wg.Add(1)
			go func(i int, s ytxSeg) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				parts[i], errs[i] = ytxGet(ctx, s.url, s.rng)
			}(i, s)
		}
		wg.Wait()
		bad := false
		for _, e := range errs {
			if e != nil {
				last, bad = e, true
				break
			}
		}
		if bad {
			continue
		}
		out, err := hlsToM4A(parts, fm)
		if err != nil {
			logf("소리 변환 실패 %s (%s): %v", id, cu[:min(len(cu), 80)], err)
			last = err
			continue
		}
		tmp := dst + ".part"
		if err := os.WriteFile(tmp, out, 0644); err != nil {
			return err
		}
		ytxLQ.Store(id, strings.Contains(cu, "/itag/233/") || strings.Contains(cu, "itag=233"))
		return os.Rename(tmp, dst)
	}
	if last == nil {
		last = errors.New("소리를 받지 못했습니다")
	}
	return last
}
