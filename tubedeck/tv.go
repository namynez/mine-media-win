package main

// 실시간 TV: 방송사 공식 사이트가 로그인 없이 내보내는 생방송(HLS)과
// 방송사 공식 유튜브 24시간 라이브를 한곳에서 본다.
// 방송사 주소는 같은 주소(127.0.0.1)로 중계 — 화면 쪽에서 출처 제한(CORS) 없이 재생되도록.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type TVChannel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
	Desc  string `json:"desc"`
	Brand string `json:"brand"` // 로고에 크게
	Tag   string `json:"tag"`   // 로고 아래 작게
	Color string `json:"color"` // 로고 배경 (kbs, mbc, sbs, ebs, jtbc, mbn, cha, tvc, ytn, yna, yt)
	YT    bool   `json:"yt,omitempty"`
	Login string `json:"login,omitempty"` // 로그인해야 끝까지 볼 수 있는 방송사 (kbs|mbc|sbs)

	kind string // kbs | ebs | jtbc | mbn | cha | tvc | sbs | yt
	arg  string
	yt   string // yt: 처음 시도할 영상 ID
}

var tvChannels = []TVChannel{
	{ID: "kbs1", Name: "KBS 1TV", Group: "지상파", Desc: "뉴스·시사·교양", Brand: "KBS", Tag: "1TV", Color: "kbs", kind: "kbs", arg: "11"},
	{ID: "kbs2", Name: "KBS 2TV", Group: "지상파", Desc: "드라마·예능", Brand: "KBS", Tag: "2TV", Color: "kbs", kind: "kbs", arg: "12"},
	{ID: "mbc", Name: "MBC", Group: "지상파", Desc: "드라마·예능·뉴스", Brand: "MBC", Color: "mbc", kind: "mbc", arg: "0", Login: "mbc"},
	{ID: "sbs", Name: "SBS", Group: "지상파", Desc: "드라마·예능·뉴스", Brand: "SBS", Color: "sbs", kind: "sbs", arg: "S01", Login: "sbs"},
	{ID: "ebs1", Name: "EBS 1TV", Group: "지상파", Desc: "교육·다큐·어린이", Brand: "EBS", Tag: "1TV", Color: "ebs", kind: "ebs", arg: "tv|ebs1|groundwavefamilypc"},
	{ID: "ebs2", Name: "EBS 2TV", Group: "지상파", Desc: "학습·교양", Brand: "EBS", Tag: "2TV", Color: "ebs", kind: "ebs", arg: "tv2|ebs2|ebs2familypc"},

	{ID: "jtbc", Name: "JTBC", Group: "종합편성", Desc: "드라마·예능·뉴스", Brand: "JTBC", Color: "jtbc", kind: "jtbc"},
	{ID: "mbn", Name: "MBN", Group: "종합편성", Desc: "시사·예능·뉴스", Brand: "MBN", Color: "mbn", kind: "mbn"},
	{ID: "channela", Name: "채널A", Group: "종합편성", Desc: "시사·예능·뉴스", Brand: "채널A", Color: "cha", kind: "cha"},
	{ID: "tvchosun", Name: "TV조선", Group: "종합편성", Desc: "시사·예능·트로트", Brand: "TV조선", Color: "tvc", kind: "tvc", arg: "https://onaircdn.tvchosun.com/origin1/_definst_/tvchosun_s3/playlist.m3u8"},

	{ID: "kbsnews", Name: "KBS 뉴스 24", Group: "뉴스", Desc: "KBS 24시간 뉴스", Brand: "KBS", Tag: "NEWS", Color: "kbs", kind: "kbs", arg: "81"},
	{ID: "mbcnews", Name: "MBC 뉴스", Group: "뉴스", Desc: "MBC 24시간 뉴스 (공식 유튜브)", Brand: "MBC", Tag: "NEWS", Color: "mbc", kind: "yt", arg: "UCF4Wxdo3inmxP-Y59wXDsFw", yt: "q9bM12ucTIY"},
	{ID: "ytn", Name: "YTN", Group: "뉴스", Desc: "24시간 뉴스 (공식 유튜브)", Brand: "YTN", Color: "ytn", kind: "yt", arg: "UChlgI3UHCOnwUGzWzbJ3H5w", yt: "aZyD6EPl6KU"},
	{ID: "yonhap", Name: "연합뉴스TV", Group: "뉴스", Desc: "24시간 뉴스 (공식 유튜브)", Brand: "연합", Tag: "뉴스TV", Color: "yna", kind: "yt", arg: "UCTHCOPwqNfZ0uiKOvFyhGwg", yt: "6QZ_qc75ihU"},
	{ID: "ytn2", Name: "YTN2", Group: "뉴스", Desc: "뉴스·교양 (공식 유튜브)", Brand: "YTN", Tag: "2", Color: "ytn", kind: "yt", arg: "UCLegm2Et4K3qK0wGutO_9dA", yt: "g4z6U1yFGKk"},

	{ID: "mbcdrama", Name: "MBC 드라마넷", Group: "케이블", Desc: "MBC 드라마", Brand: "MBC", Tag: "Drama", Color: "mbc", kind: "mbc", arg: "1", Login: "mbc"},
	{ID: "mbcevery1", Name: "MBC every1", Group: "케이블", Desc: "MBC 예능", Brand: "MBC", Tag: "every1", Color: "mbc", kind: "mbc", arg: "2", Login: "mbc"},
	{ID: "mbcm", Name: "MBC M", Group: "케이블", Desc: "MBC 음악", Brand: "MBC", Tag: "M", Color: "mbc", kind: "mbc", arg: "3", Login: "mbc"},
	{ID: "mbcon", Name: "MBC ON", Group: "케이블", Desc: "MBC 드라마·예능 재방송", Brand: "MBC", Tag: "ON", Color: "mbc", kind: "mbc", arg: "6", Login: "mbc"},
	{ID: "sbsplus", Name: "SBS Plus", Group: "케이블", Desc: "SBS 드라마·예능", Brand: "SBS", Tag: "Plus", Color: "sbs", kind: "sbs", arg: "S03", Login: "sbs"},
	{ID: "sbsfune", Name: "SBS funE", Group: "케이블", Desc: "SBS 연예·예능", Brand: "SBS", Tag: "funE", Color: "sbs", kind: "sbs", arg: "S04", Login: "sbs"},
	{ID: "sbslife", Name: "SBS Life", Group: "케이블", Desc: "SBS 생활·교양", Brand: "SBS", Tag: "Life", Color: "sbs", kind: "sbs", arg: "S11", Login: "sbs"},
	{ID: "kbsstory", Name: "KBS Story", Group: "케이블", Desc: "드라마·교양", Brand: "KBS", Tag: "Story", Color: "kbs", kind: "kbs", arg: "N94"},
	{ID: "kbslife", Name: "KBS Life", Group: "케이블", Desc: "생활·교양", Brand: "KBS", Tag: "Life", Color: "kbs", kind: "kbs", arg: "N93"},
	{ID: "kbskids", Name: "KBS Kids", Group: "케이블", Desc: "어린이", Brand: "KBS", Tag: "Kids", Color: "kbs", kind: "kbs", arg: "N96"},
	{ID: "ebsplus1", Name: "EBS 플러스1", Group: "케이블", Desc: "수능·학습", Brand: "EBS", Tag: "+1", Color: "ebs", kind: "ebs", arg: "plus1|plus1|plus1familypc"},
	{ID: "ebsplus2", Name: "EBS 플러스2", Group: "케이블", Desc: "직업·평생교육", Brand: "EBS", Tag: "+2", Color: "ebs", kind: "ebs", arg: "plus2|plus2|plus2familypc"},
	{ID: "ebse", Name: "EBS English", Group: "케이블", Desc: "영어 교육", Brand: "EBS", Tag: "Eng", Color: "ebs", kind: "ebs", arg: "ebse|ebse|plus3familypc"},
}

func tvByID(id string) *TVChannel {
	for i := range tvChannels {
		if tvChannels[i].ID == id {
			return &tvChannels[i]
		}
	}
	marathon.Lock()
	defer marathon.Unlock()
	for i := range marathon.list {
		if marathon.list[i].ID == id {
			c := marathon.list[i]
			return &c
		}
	}
	// 목록에 없어도 형식이 맞으면 재생은 시도 (멀티뷰에 저장해 둔 칸 등)
	if strings.HasPrefix(id, "kbsnvod") {
		return &TVChannel{ID: id, Name: "KBS 24시간 채널", Group: marathonGroup, Brand: "KBS", Tag: "24H", Color: "kbs", kind: "kbs", arg: strings.TrimPrefix(id, "kbs")}
	}
	if len(id) == 12 && id[0] == 'y' && validID(id[1:]) {
		return &TVChannel{ID: id, Name: "24시간 라이브", Group: marathonGroup, Brand: "LIVE", Color: "yt", kind: "ytv", yt: id[1:]}
	}
	return nil
}

func init() {
	for i := range tvChannels {
		tvChannels[i].YT = tvChannels[i].kind == "yt"
	}
}

var tvHostSuffix = []string{"kbs.co.kr", "ebs.co.kr", "jtbc.co.kr", "mbn.co.kr", "ichannela.com", "tvchosun.com", "sbs.co.kr", "imbc.com"}

var tvState = struct {
	sync.Mutex
	cache map[string]tvURL
	hosts map[string]bool
	ytVid map[string]tvURL // 유튜브 채널 → 지금 라이브 영상 ID
}{cache: map[string]tvURL{}, hosts: map[string]bool{}, ytVid: map[string]tvURL{}}

type tvURL struct {
	u       string
	at      time.Time
	preview int // 미리보기(초): 로그인하지 않아 잠깐만 볼 수 있는 주소
}

// 로그인이 필요한 채널인데 로그인하지 않았을 때
type tvLoginErr struct{ site, msg string }

func (e tvLoginErr) Error() string { return e.msg }

func tvHostOK(h string) bool {
	h = strings.ToLower(h)
	for _, s := range tvHostSuffix {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	tvState.Lock()
	defer tvState.Unlock()
	return tvState.hosts[h]
}

func tvTrust(raw string) {
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		tvState.Lock()
		tvState.hosts[strings.ToLower(u.Hostname())] = true
		tvState.Unlock()
	}
}

var tvClient = &http.Client{Timeout: 20 * time.Second}

func tvReferer(host string) string {
	for _, p := range [][2]string{
		{"kbs.co.kr", "https://onair.kbs.co.kr/"}, {"ebs.co.kr", "https://www.ebs.co.kr/"}, {"jtbc.co.kr", "https://onair.jtbc.co.kr/"},
		{"mbn.co.kr", "https://www.mbn.co.kr/"}, {"ichannela.com", "https://ichannela.com/"}, {"tvchosun.com", "https://broadcast.tvchosun.com/"},
		{"sbs.co.kr", "https://www.sbs.co.kr/"}, {"imbc.com", "https://onair.imbc.com/"},
	} {
		if host == p[0] || strings.HasSuffix(host, "."+p[0]) {
			return p[1]
		}
	}
	return ""
}

func tvGet(ctx context.Context, raw string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	tvApplyCookies(req)
	if ref := tvReferer(req.URL.Hostname()); ref != "" {
		req.Header.Set("Referer", ref)
		req.Header.Set("Origin", strings.TrimSuffix(ref, "/"))
	}
	return tvClient.Do(req)
}

func tvText(ctx context.Context, raw string) (string, error) {
	resp, err := tvGet(ctx, raw)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return string(b), nil
}

var (
	reEBSLive = regexp.MustCompile(`https://liveotu\.ebs\.co\.kr/[^'"\s<>]+\.m3u8[^'"\s<>]*`)
	reChaURL  = regexp.MustCompile(`'vUrl'\s*:\s*'([^']+)'`)
)

// 방송사 사이트에서 지금 볼 수 있는 방송 주소를 받는다 (주소에 기한이 있어 잠시 보관)
func tvResolve(ctx context.Context, ch *TVChannel, fresh bool) (string, error) {
	if t := os.Getenv("TD_TEST_TV"); t != "" { // 개발용 테스트 훅
		tvTrust(t)
		if ch.Login != "" && os.Getenv("TD_TEST_TV_PREVIEW") != "" {
			tvState.Lock()
			tvState.cache[ch.ID] = tvURL{t, time.Now(), 8}
			tvState.Unlock()
		}
		return t, nil
	}
	if ch.kind == "tvc" {
		return ch.arg, nil
	}
	tvState.Lock()
	c, ok := tvState.cache[ch.ID]
	tvState.Unlock()
	if ok && c.preview > 0 && fresh && time.Since(c.at) < 10*time.Minute {
		return "", tvLoginErr{ch.Login, "미리보기 시간이 끝났어요. [방송사 로그인]에서 로그인하면 계속 볼 수 있어요"}
	}
	if ok && !fresh && time.Since(c.at) < 20*time.Minute && (c.preview == 0 || time.Since(c.at) < time.Duration(c.preview)*time.Second/2) {
		return c.u, nil
	}
	var u string
	preview := 0
	switch ch.kind {
	case "mbc":
		api := "https://mediaapi.imbc.com/Player/OnAirURLUtil?type=PC"
		if ch.arg != "0" {
			api = "https://mediaapi.imbc.com/Player/OnAirPlusURLUtil?ch=" + ch.arg + "&type=PC"
		}
		txt, err := tvText(ctx, api)
		if err != nil {
			return "", err
		}
		var v struct {
			Msg       string
			MediaInfo struct {
				MediaURL string
				IsLogin  string
			}
		}
		if err := json.Unmarshal([]byte(txt), &v); err != nil {
			return "", err
		}
		if v.MediaInfo.MediaURL == "" {
			return "", fmt.Errorf("MBC에서 방송 주소를 주지 않았어요 (%s)", v.Msg)
		}
		u = strings.Replace(v.MediaInfo.MediaURL, "http://", "https://", 1)
		if v.MediaInfo.IsLogin != "Y" || strings.Contains(u, "preview") {
			preview = 180
		}
	case "kbs":
		if ch.Login == "kbs" && !tvHasSession("kbs.co.kr") {
			return "", tvLoginErr{"kbs", ch.Name + "는 KBS에 로그인해야 볼 수 있어요. [방송사 로그인]에서 KBS로 로그인해 주세요"}
		}
		txt, err := tvText(ctx, "https://cfpwwwapi.kbs.co.kr/api/v1/landing/live/channel_code/"+ch.arg)
		if err != nil {
			return "", err
		}
		var v struct {
			Items []struct {
				MediaType  string `json:"media_type"`
				ServiceURL string `json:"service_url"`
			} `json:"channel_item"`
		}
		if err := json.Unmarshal([]byte(txt), &v); err != nil {
			return "", err
		}
		for _, it := range v.Items {
			mt := strings.ToLower(it.MediaType)
			if it.ServiceURL != "" && (u == "" || mt == "tv") && mt != "preview" && mt != "cc" {
				u = it.ServiceURL
			}
		}
	case "ebs":
		p := strings.Split(ch.arg, "|")
		if txt, err := tvText(ctx, "https://www.ebs.co.kr/onair?channelCodeString="+p[0]); err == nil {
			if m := reEBSLive.FindString(txt); m != "" {
				u = html.UnescapeString(m)
			}
		}
		if u == "" { // 720p 주소를 못 찾으면 공개 주소(400p)
			u = "https://ebsonair.ebs.co.kr/" + p[2] + "/familypc1m/playlist.m3u8"
		}
	case "jtbc":
		txt, err := tvText(ctx, "https://api.jtbc.co.kr/v1/onair")
		if err != nil {
			return "", err
		}
		var v struct {
			Block   bool `json:"block"`
			Preview bool `json:"preview"`
			Sources struct {
				HLS map[string]struct {
					File string `json:"file"`
				} `json:"HLS"`
			} `json:"sources"`
		}
		if err := json.Unmarshal([]byte(txt), &v); err != nil {
			return "", err
		}
		if v.Block {
			return "", errors.New("방송사 사정으로 지금은 인터넷 방송을 하지 않아요")
		}
		for _, s := range v.Sources.HLS {
			if s.File != "" {
				u = s.File
			}
		}
	case "mbn":
		txt, err := tvText(ctx, "https://www.mbn.co.kr/player/mbnStreamAuth_new_live.mbn?vod_url=https://hls-live.mbn.co.kr/mbn-on-air/1000k/playlist.m3u8")
		if err != nil {
			return "", err
		}
		u = strings.TrimSpace(txt)
	case "cha":
		txt, err := tvText(ctx, "https://ichannela.com/com/cmm/onair.do")
		if err != nil {
			return "", err
		}
		if m := reChaURL.FindStringSubmatch(txt); m != nil {
			u = html.UnescapeString(m[1])
		}
	case "sbs":
		txt, err := tvText(ctx, fmt.Sprintf("https://apis.sbs.co.kr/play-api/1.0/onair/channel/%s?v_type=2&platform=pcweb&protocol=hls&ssl=Y&rscuse=&jwt-token=%s&rnd=%d",
			ch.arg, url.QueryEscape(tvCookie("sbs.co.kr", "LOGIN_JWT")), time.Now().Unix()%1000))
		if err != nil {
			return "", err
		}
		var v struct {
			Onair struct {
				Info struct {
					OnairYN string `json:"onair_yn"`
					Text    string `json:"onair_text"`
				} `json:"info"`
				Source struct {
					Duration    int `json:"duration"`
					MediaSource struct {
						URL string `json:"mediaurl"`
					} `json:"mediasource"`
				} `json:"source"`
			} `json:"onair"`
		}
		if err := json.Unmarshal([]byte(txt), &v); err != nil {
			return "", err
		}
		u = v.Onair.Source.MediaSource.URL
		if u == "" && v.Onair.Info.Text != "" {
			return "", errors.New(v.Onair.Info.Text)
		}
		if d := v.Onair.Source.Duration; d > 0 {
			preview = d
		}
	}
	if !strings.HasPrefix(u, "http") {
		return "", errors.New("방송 주소를 받지 못했어요")
	}
	tvTrust(u)
	tvState.Lock()
	tvState.cache[ch.ID] = tvURL{u, time.Now(), preview}
	tvState.Unlock()
	return u, nil
}

func tvPreviewSec(id string) int {
	tvState.Lock()
	defer tvState.Unlock()
	return tvState.cache[id].preview
}

// 재생 목록 안의 주소를 모두 중계 주소(/tv/f?u=)로 바꾼다
func tvRewrite(body []byte, base *url.URL) []byte {
	abs := func(ref string) string {
		r, err := base.Parse(strings.TrimSpace(ref))
		if err != nil {
			return ref
		}
		s := r.String()
		tvTrust(s)
		return "/tv/f?u=" + url.QueryEscape(s)
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		t := strings.TrimSpace(line)
		switch {
		case t == "":
		case strings.HasPrefix(t, "#"):
			if i := strings.Index(line, `URI="`); i >= 0 {
				if j := strings.Index(line[i+5:], `"`); j >= 0 {
					line = line[:i+5] + abs(line[i+5:i+5+j]) + line[i+5+j:]
				}
			}
		default:
			line = abs(t)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

func tvRelay(ctx context.Context, w http.ResponseWriter, raw string) (int, error) {
	resp, err := tvGet(ctx, raw)
	if err != nil {
		return 502, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	br := bufio.NewReaderSize(resp.Body, 64*1024)
	head, _ := br.Peek(7)
	ct := resp.Header.Get("Content-Type")
	w.Header().Set("Cache-Control", "no-store")
	if string(head) == "#EXTM3U" || strings.Contains(strings.ToLower(ct), "mpegurl") {
		body, _ := io.ReadAll(io.LimitReader(br, 8<<20))
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Write(tvRewrite(body, resp.Request.URL))
		return 200, nil
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	io.Copy(w, br)
	return 200, nil
}

// ---- 유튜브 24시간 라이브 ----

var reYTCanon = regexp.MustCompile(`<link rel="canonical" href="https://www\.youtube\.com/watch\?v=([A-Za-z0-9_-]{11})"`)

// 채널의 지금 라이브 영상 ID (채널 주소/live 가 가리키는 영상)
func ytChannelLive(ctx context.Context, chID string) (string, error) {
	// 라이브 탭에서 지금 방송 중인 영상 (여럿이면 첫 번째)
	if items, err := channelLives(ctx, chID); err == nil && len(items) > 0 {
		return items[0].ID, nil
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://www.youtube.com/channel/"+url.PathEscape(chID)+"/live", nil)
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
	req.AddCookie(&http.Cookie{Name: "CONSENT", Value: "YES+1"})
	resp, err := tvClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	if m := reYTCanon.FindSubmatch(b); m != nil {
		return string(m[1]), nil
	}
	return "", errors.New("지금 진행 중인 라이브가 없어요")
}

// 유튜브 영상 재생 정보 (/api/play 와 같은 방식)
func ytPlayInfo(ctx context.Context, vid string) (map[string]any, error) {
	fctx, fcancel := context.WithTimeout(ctx, 12*time.Second)
	out, err := fastPlayInfo(fctx, vid)
	fcancel()
	if err == nil {
		return out, nil
	}
	res, err := getResolved(ctx, vid, false)
	if err != nil {
		return nil, err
	}
	return playInfo(vid, res), nil
}

func tvYTPlay(ctx context.Context, ch *TVChannel) (map[string]any, error) {
	try := func(vid string) (map[string]any, error) {
		out, err := ytPlayInfo(ctx, vid)
		if err != nil {
			return nil, err
		}
		if live, _ := out["live"].(bool); !live || out["hls"] == nil {
			return nil, errors.New("라이브가 끝난 영상")
		}
		return out, nil
	}
	tvState.Lock()
	c, ok := tvState.ytVid[ch.ID]
	tvState.Unlock()
	vid := ch.yt
	if ok && time.Since(c.at) < 6*time.Hour {
		vid = c.u
	}
	out, err := try(vid)
	if err != nil { // 라이브가 새 영상으로 바뀌었으면 채널에서 다시 찾기
		logf("tv %s: %s 재생 안 됨 (%v) → 채널 라이브 찾기", ch.ID, vid, err)
		nv, err2 := ytChannelLive(ctx, ch.arg)
		if err2 != nil {
			return nil, fmt.Errorf("%s 라이브를 찾지 못했어요: %v", ch.Name, err2)
		}
		vid = nv
		if out, err = try(vid); err != nil {
			return nil, err
		}
	}
	tvState.Lock()
	tvState.ytVid[ch.ID] = tvURL{u: vid, at: time.Now()}
	tvState.Unlock()
	out["ytId"] = vid
	return out, nil
}

// /api/play?id=tv:xxx
func tvPlayInfo(ctx context.Context, id string, fresh bool) (map[string]any, error) {
	ch := tvByID(strings.TrimPrefix(id, "tv:"))
	if ch == nil {
		return nil, errors.New("없는 채널")
	}
	if ch.kind == "ytv" { // 24시간 정주행: 그 영상 그대로
		out, err := ytPlayInfo(ctx, ch.yt)
		if err != nil {
			return nil, err
		}
		if live, _ := out["live"].(bool); !live || out["hls"] == nil {
			return nil, errors.New("이 24시간 방송은 끝났어요. 실시간 TV 목록에서 다시 골라 주세요")
		}
		out["id"] = id
		out["title"] = ch.Name
		out["channel"] = "실시간 TV"
		out["tv"] = true
		out["ytId"] = ch.yt
		return out, nil
	}
	if ch.kind == "yt" {
		out, err := tvYTPlay(ctx, ch)
		if err != nil {
			return nil, err
		}
		out["id"] = id
		out["title"] = ch.Name
		out["channel"] = "실시간 TV"
		out["tv"] = true
		return out, nil
	}
	if _, err := tvResolve(ctx, ch, fresh); err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "title": ch.Name, "channel": "실시간 TV", "live": true, "tv": true,
		"hls": "/tv/live/" + ch.ID + ".m3u8", "video": []any{}, "audio": []any{}, "muxed": []any{}}
	if sec := tvPreviewSec(ch.ID); sec > 0 {
		out["preview"], out["previewSec"], out["login"] = true, sec, ch.Login
	}
	return out, nil
}

func registerTVHandlers(mux *http.ServeMux) {
	registerTVLoginHandlers(mux)
	loadTVCookies()
	mux.HandleFunc("/api/tv", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		all := append(append([]TVChannel{}, tvChannels...), marathonList(ctx, r.URL.Query().Get("refresh") != "")...)
		writeJSON(w, all)
	})
	mux.HandleFunc("/tv/live/", func(w http.ResponseWriter, r *http.Request) {
		ch := tvByID(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/tv/live/"), ".m3u8"))
		if ch == nil || ch.kind == "yt" || ch.kind == "ytv" {
			http.NotFound(w, r)
			return
		}
		fresh := r.URL.Query().Get("fresh") != ""
		for try := 0; try < 2; try++ {
			u, err := tvResolve(r.Context(), ch, fresh || try > 0)
			if err != nil {
				logf("tv %s: %v", ch.ID, err)
				writeErr(w, 502, err)
				return
			}
			code, err := tvRelay(r.Context(), w, u)
			if err == nil {
				return
			}
			logf("tv %s: %v", ch.ID, err)
			if code == 200 || ch.kind == "tvc" || tvPreviewSec(ch.ID) > 0 {
				break
			}
		}
		writeErr(w, 502, errors.New("방송을 불러오지 못했어요"))
	})
	mux.HandleFunc("/tv/f", func(w http.ResponseWriter, r *http.Request) {
		raw := r.URL.Query().Get("u")
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !tvHostOK(u.Hostname()) {
			http.Error(w, "허용되지 않은 주소", 403)
			return
		}
		if code, err := tvRelay(r.Context(), w, raw); err != nil {
			if code < 400 {
				code = 502
			}
			http.Error(w, err.Error(), code)
		}
	})
}

// ---- 24시간 정주행: 방송사가 바꿔 가며 운영하므로 그때그때 목록을 새로 만든다 ----

const marathonGroup = "24시간 정주행"

// 방송사 공식 유튜브 채널 (지금 하고 있는 24시간 라이브를 모두 가져옴)
var marathonYT = []struct{ Handle, Brand, Color, Owner string }{ // 채널 ID (UC…)
	{"UCn0nlepACCBD6rxj-GUwn5A", "KBS", "kbs", "KBS Drama Classic"},
	{"UCaKod3X1Tn4c7Ci0iUKcvzQ", "SBS", "sbs", "SBS 런닝맨 공식"},
	{"UC41Vyqs1wSY0FTMqDsLsELA", "SBS", "sbs", "SBS 옛날 드라마"},
	{"UCvRIeQeTZDHRcqVZRu0XBug", "SBS", "sbs", "SBS 옛날 예능"},
	{"UCwNVDlUgdBlmVWRPy4Nk0Dw", "tvN", "tvn", "tvN 샾잉"},
	{"UCWYzc_p0GgfCepIWDHGFmEg", "tvN", "tvn", "tvN 디글"},
	{"UCRMA_Nb5VF-YoWApSVeXPVA", "tvN", "tvn", "tvN 디글 클래식"},
	{"UC-9RQCJ0gS_Kgt7J0SVrE8w", "tvN", "tvn", "tvN 사피엔스 스튜디오"},
}

var marathon = struct {
	sync.Mutex
	list []TVChannel
	at   time.Time
	busy bool
	wait chan struct{}
}{}

var (
	reTitleTag   = regexp.MustCompile(`[\[(【〈<][^\])】〉>]*(?i:live|라이브|실시간|생방송|on ?air|스트리밍|24)[^\])】〉>]*[\])】〉>]`)
	reTitleEmoji = regexp.MustCompile(`[\x{1F000}-\x{1FFFF}\x{2600}-\x{27BF}\x{FE0F}\x{200D}\x{2B00}-\x{2BFF}]`)
	reTitleSp    = regexp.MustCompile(`\s+`)
)

var (
	reProg    = regexp.MustCompile(`[〈《<＜「『]([^〉》>＞」』]{2,24})[〉》>＞」』]`)
	reQuote   = regexp.MustCompile(`['‘“"]([^'’”"]{2,20})['’”"]`)
	reGeneric = regexp.MustCompile(`^(?i)(실시간|live|라이브|스트리밍|24시간|on ?air|생방송|\s)+$`)
)

// 유튜브 라이브 제목 → (짧은 프로그램 이름, 정리한 전체 제목)
// "[🔴LIVE] 🏃런닝맨 몰아보기 | 📺스브스 …" → "런닝맨 몰아보기"
// "🔴실시간 | 나가야 산다 탈 지구급 어드벤처 〈대탈출〉 …" → "대탈출"
func shortLiveTitle(t string) string { n, _ := liveNames(t); return n }

func liveNames(t string) (string, string) {
	s := reTitleEmoji.ReplaceAllString(t, "")
	s = reTitleTag.ReplaceAllString(s, " ")
	full := strings.Trim(reTitleSp.ReplaceAllString(s, " "), " |｜·-")
	for _, re := range []*regexp.Regexp{reProg, reQuote} { // 〈프로그램〉 이름이 있으면 그것, 없으면 '따옴표'
		if m := re.FindStringSubmatch(full); m != nil {
			if n := strings.TrimSpace(m[1]); !reGeneric.MatchString(n) {
				return n, full
			}
		}
	}
	name := ""
	for _, part := range regexp.MustCompile(`\s*(?:\||｜| / | - |#)\s*`).Split(full, -1) {
		p := strings.Trim(part, " ·:-")
		if len([]rune(p)) >= 2 && !reGeneric.MatchString(p) {
			name = p
			break
		}
	}
	if name == "" {
		name = full
	}
	if r := []rune(name); len(r) > 28 {
		name = string(r[:27]) + "…"
	}
	if name == "" {
		name = strings.TrimSpace(t)
	}
	return name, full
}

func marathonList(ctx context.Context, refresh bool) []TVChannel {
	marathon.Lock()
	cached, at := marathon.list, marathon.at
	fresh := !refresh && cached != nil && time.Since(at) < 30*time.Minute
	start := !fresh && !marathon.busy
	if start {
		marathon.busy = true
		marathon.wait = make(chan struct{})
	}
	wait := marathon.wait
	marathon.Unlock()
	if fresh {
		return cached
	}
	if start {
		go func() {
			l := buildMarathon(context.Background())
			marathon.Lock()
			if len(l) > 0 || marathon.list == nil {
				marathon.list, marathon.at = l, time.Now()
			}
			marathon.busy = false
			marathon.Unlock()
			close(wait)
		}()
	}
	if cached != nil && !refresh {
		return cached // 지난 목록을 먼저 보여 주고 뒤에서 새로 만듦
	}
	select {
	case <-wait:
		marathon.Lock()
		defer marathon.Unlock()
		return marathon.list
	case <-ctx.Done():
		return cached
	}
}

func buildMarathon(ctx context.Context) []TVChannel {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var mu sync.Mutex
	var kbs []TVChannel
	yt := make([][]TVChannel, len(marathonYT))
	var wg sync.WaitGroup
	// KBS 24시간 채널: nvod1~20 중 지금 운영 중인 것
	for n := 1; n <= 20; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			code := fmt.Sprintf("nvod%d", n)
			txt, err := tvText(ctx, "https://cfpwwwapi.kbs.co.kr/api/v1/landing/live/channel_code/"+code)
			if err != nil {
				return
			}
			var v struct {
				Master struct {
					Title string `json:"title"`
				} `json:"channelMaster"`
				Items []struct {
					ServiceURL string `json:"service_url"`
				} `json:"channel_item"`
			}
			if json.Unmarshal([]byte(txt), &v) != nil || len(v.Items) == 0 || v.Items[0].ServiceURL == "" {
				return
			}
			name := strings.TrimSpace(v.Master.Title)
			if name == "" {
				name = "KBS 24시간 " + fmt.Sprint(n)
			}
			mu.Lock()
			kbs = append(kbs, TVChannel{ID: "kbs" + code, Name: name, Group: marathonGroup, Desc: "KBS 24시간 채널", Brand: "KBS", Tag: "24H", Color: "kbs", kind: "kbs", arg: code})
			mu.Unlock()
		}(n)
	}
	for i, c := range marathonYT {
		wg.Add(1)
		go func(i int, c struct{ Handle, Brand, Color, Owner string }) {
			defer wg.Done()
			items, err := channelLives(ctx, c.Handle)
			if err != nil {
				logf("24시간 %s: %v", c.Handle, err)
				return
			}
			for _, it := range items {
				name, full := liveNames(it.Title)
				desc := c.Owner + " 유튜브"
				if full != name {
					desc = full + " · " + desc
				}
				yt[i] = append(yt[i], TVChannel{ID: "y" + it.ID, Name: name, Group: marathonGroup, Desc: desc, Brand: c.Brand, Tag: "24H", Color: c.Color, kind: "ytv", yt: it.ID})
			}
		}(i, c)
	}
	wg.Wait()
	sortTV(kbs)
	out := kbs
	for _, l := range yt {
		out = append(out, l...)
	}
	for i := range out {
		out[i].YT = strings.HasPrefix(out[i].kind, "yt")
	}
	return out
}

func sortTV(l []TVChannel) {
	num := func(c TVChannel) int {
		var n int
		fmt.Sscanf(strings.TrimPrefix(c.arg, "nvod"), "%d", &n)
		return n
	}
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && num(l[j]) < num(l[j-1]); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

// 채널의 '라이브' 탭에서 지금 방송 중인 영상들
func channelLives(ctx context.Context, handle string) ([]Item, error) {
	id, err := resolveChannelID(ctx, handle)
	if err != nil {
		return nil, err
	}
	j, err := itPost(ctx, "browse", map[string]any{"browseId": id, "params": channelTabParams["streams"]}, false)
	if err != nil {
		return nil, err
	}
	var content any
	for _, t := range jarr(j, "contents", "twoColumnBrowseResultsRenderer", "tabs") {
		tr := jget(t, "tabRenderer")
		if sel, _ := jget(tr, "selected").(bool); sel {
			content = jget(tr, "content")
		}
	}
	if content == nil {
		content = j
	}
	var out []Item
	for _, it := range parsePage(content).Items {
		if it.Live && it.Type == "video" && validID(it.ID) {
			out = append(out, it)
		}
	}
	return out, nil
}
