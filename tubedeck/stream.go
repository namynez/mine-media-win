package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------- 스트림 해석 (yt-dlp) ----------------
// 재생은 로그인 정보 없이 한다. yt-dlp로 영상(화질별)·소리 주소를 받아
// 이 프로그램이 중계(/v/)하고, 화면에서는 MSE로 영상·소리를 합쳐 재생한다(광고 없음).

type ytFormat struct {
	FormatID     string            `json:"format_id"`
	URL          string            `json:"url"`
	ManifestURL  string            `json:"manifest_url"`
	Ext          string            `json:"ext"`
	Container    string            `json:"container"`
	VCodec       string            `json:"vcodec"`
	ACodec       string            `json:"acodec"`
	Width        float64           `json:"width"`
	Height       float64           `json:"height"`
	FPS          float64           `json:"fps"`
	TBR          float64           `json:"tbr"`
	ABR          float64           `json:"abr"`
	Filesize     float64           `json:"filesize"`
	FilesizeApx  float64           `json:"filesize_approx"`
	Protocol     string            `json:"protocol"`
	Headers      map[string]string `json:"http_headers"`
	DynamicRange string            `json:"dynamic_range"`
	FormatNote   string            `json:"format_note"`
	Language     string            `json:"language"`
	LangPref     float64           `json:"language_preference"`
	AvailableAt  float64           `json:"available_at"`
}

type ytSub struct {
	Ext  string `json:"ext"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

type ytInfo struct {
	ID         string             `json:"id"`
	Title      string             `json:"title"`
	Duration   float64            `json:"duration"`
	IsLive     bool               `json:"is_live"`
	LiveStatus string             `json:"live_status"`
	Channel    string             `json:"channel"`
	ChannelID  string             `json:"channel_id"`
	Thumbnail  string             `json:"thumbnail"`
	Formats    []ytFormat         `json:"formats"`
	Chapters   []map[string]any   `json:"chapters"`
	Subtitles  map[string][]ytSub `json:"subtitles"`
	AutoCaps   map[string][]ytSub `json:"automatic_captions"`
	ReleaseTS  float64            `json:"release_timestamp"`
	Width      float64            `json:"width"`
	Height     float64            `json:"height"`
	Aspect     float64            `json:"aspect_ratio"`
}

type resolved struct {
	availAt time.Time // 유튜브가 스트림을 열어 주는 시각 (TV 클라이언트는 몇 초 기다려야 함)
	info    *ytInfo
	at      time.Time
	expires time.Time
	byID    map[string]*ytFormat
}

var (
	resMu      sync.Mutex
	resCache   = map[string]*resolved{}
	resPending = map[string]chan struct{}{}
	resErr     = map[string]error{}
	resSem     = make(chan struct{}, 4) // 동시에 yt-dlp 4개까지
)

func toolsReady() bool {
	tools.mu.RLock()
	defer tools.mu.RUnlock()
	return tools.Ready
}

// getResolved: 캐시에 있으면 바로, 없으면 yt-dlp 실행(같은 영상 동시 요청은 하나로 합침)
func getResolved(ctx context.Context, id string, force bool) (*resolved, error) {
	for {
		resMu.Lock()
		if r := resCache[id]; r != nil && !force && time.Now().Before(r.expires) {
			resMu.Unlock()
			return r, nil
		}
		if ch, ok := resPending[id]; ok {
			resMu.Unlock()
			select {
			case <-ch:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			resMu.Lock()
			r, err := resCache[id], resErr[id]
			resMu.Unlock()
			if r != nil && time.Now().Before(r.expires) {
				return r, nil
			}
			if err != nil {
				return nil, err
			}
			force = false
			continue
		}
		ch := make(chan struct{})
		resPending[id] = ch
		resMu.Unlock()

		r, err := runResolve(id)
		resMu.Lock()
		delete(resPending, id)
		if err == nil {
			resCache[id] = r
			delete(resErr, id)
		} else {
			resErr[id] = err
		}
		resMu.Unlock()
		close(ch)
		return r, err
	}
}

var (
	testSrvOnce sync.Once
	testBase    string
)

func runResolve(id string) (*resolved, error) {
	if r, ok := testResolve(id); ok {
		return r, nil
	}
	if onAndroid { // 폰에는 yt-dlp 가 없음: 안드로이드 VR 길
		return vrResolve(id)
	}
	if !toolsReady() {
		// 도구 준비를 최대 3분 기다림
		for i := 0; i < 360 && !toolsReady(); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		if !toolsReady() {
			return nil, errors.New("재생 도구(yt-dlp)를 준비하지 못했습니다")
		}
	}
	resSem <- struct{}{}
	defer func() { <-resSem }()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	t0 := time.Now()
	args := []string{"-J", "--no-playlist", "--skip-download", "--no-check-formats", "https://www.youtube.com/watch?v=" + id}
	var stderr strings.Builder
	var out []byte
	var err error
	usedCookies := false
	if botFirstOn() { // 로그인 먼저 모드: 처음부터 로그인 정보로
		if cf, cerr := writeYtCookies(); cerr == nil {
			cmd := ytCmd(ctx, append([]string{"--cookies", cf}, args...)...)
			cmd.Stderr = &stderr
			out, err = cmd.Output()
			os.Remove(cf)
			usedCookies = true
		}
	}
	if !usedCookies {
		cmd := ytCmd(ctx, args...)
		cmd.Stderr = &stderr
		out, err = cmd.Output()
	}
	if err != nil && !usedCookies && (isMembersMsg(stderr.String()) || (isBotMsg(stderr.String()) && botLoginFor(id))) && loggedIn() {
		// 봇 확인으로 막힘(12-23 사용자 결정): 사용자가 로그인한 구글 계정으로 한 번 더
		// 채널 회원 전용 영상: 로그인한 계정(멤버십 가입)으로 한 번 더. 로그인 정보는 이번 실행 동안만 임시 파일로 넘기고 바로 지움
		wasBot := !isMembersMsg(stderr.String())
		if cf, cerr := writeYtCookies(); cerr == nil {
			logf("resolve %s: 회원 전용·봇 확인 → 로그인 정보로 다시", id)
			cmd := ytCmd(ctx, append([]string{"--cookies", cf}, args...)...)
			stderr.Reset()
			cmd.Stderr = &stderr
			out, err = cmd.Output()
			os.Remove(cf)
			if err == nil && wasBot {
				botFirstStart("yt-dlp 막힘 → 로그인으로 열림")
			}
		}
	}
	if err != nil {
		msg := lastErrLine(stderr.String())
		logf("resolve %s failed: %v %s", id, err, msg)
		return nil, errors.New(friendlyYTError(msg))
	}
	var info ytInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, err
	}
	r := newResolved(&info)
	logf("resolve %s ok in %.1fs (%d formats, live=%v)", id, time.Since(t0).Seconds(), len(info.Formats), info.IsLive)
	return r, nil
}

// yt-dlp·VR 결과 → 캐시용 (화질별 찾기·주소가 열리는 시각·만료)
func newResolved(info *ytInfo) *resolved {
	r := &resolved{info: info, at: time.Now(), byID: map[string]*ytFormat{}}
	exp := time.Now().Add(5 * time.Hour)
	for i := range info.Formats {
		f := &info.Formats[i]
		r.byID[f.FormatID] = f
		if f.AvailableAt > 0 {
			if t := time.Unix(int64(f.AvailableAt), 0).Add(300 * time.Millisecond); t.After(r.availAt) {
				r.availAt = t
			}
		}
		if u, err := url.Parse(f.URL); err == nil {
			if e, err := strconv.ParseInt(u.Query().Get("expire"), 10, 64); err == nil && e > 0 {
				t := time.Unix(e, 0).Add(-10 * time.Minute)
				if t.Before(exp) {
					exp = t
				}
			}
		}
	}
	if info.IsLive {
		exp = time.Now().Add(50 * time.Minute)
	}
	r.expires = exp
	return r
}

func lastErrLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "ERROR") {
			return strings.TrimSpace(lines[i])
		}
	}
	if len(lines) > 0 {
		return strings.TrimSpace(lines[len(lines)-1])
	}
	return ""
}

func friendlyYTError(msg string) string {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(l, "sign in to confirm your age") || strings.Contains(l, "age-restricted") || strings.Contains(l, "inappropriate"):
		return "연령 제한 영상이라 이 프로그램에서는 재생할 수 없습니다"
	case strings.Contains(l, "members-only") || strings.Contains(l, "join this channel"):
		return "채널 멤버십 전용 영상입니다"
	case strings.Contains(l, "private video"):
		return "비공개 영상입니다"
	case strings.Contains(l, "not available in your country") || strings.Contains(l, "geo"):
		return "이 지역에서 볼 수 없는 영상입니다"
	case strings.Contains(l, "premieres in") || strings.Contains(l, "will begin") || strings.Contains(l, "upcoming"):
		return "아직 시작하지 않은 예정 영상입니다"
	case strings.Contains(l, "video unavailable") || strings.Contains(l, "removed"):
		return "볼 수 없는 영상입니다(삭제되었거나 비공개)"
	case strings.Contains(l, "sign in to confirm you") && strings.Contains(l, "bot"), strings.Contains(l, "login_required"):
		if !botLoginOn() {
			return "유튜브가 이 기기에 로그인으로 확인해 달라고 합니다. 영상 ⚙ › '로그인 계정으로 다시 불러오기'(이번만) 또는 설정 › '봇 확인 때 로그인 계정으로 다시'(늘)"
		}
		if !loggedIn() {
			return notLoggedBotMsg()
		}
		return "유튜브가 로그인한 계정으로도 이 기기의 요청을 막았습니다. 잠시 뒤 다시 해 보세요"
	case msg == "":
		return "영상 정보를 가져오지 못했습니다"
	}
	return "영상 정보를 가져오지 못했습니다: " + msg
}

// ---------------- 화면에 줄 재생 정보 ----------------

type outFmt struct {
	ID      string  `json:"id"`
	Mime    string  `json:"mime"`
	Height  int     `json:"h,omitempty"`
	Width   int     `json:"w,omitempty"`
	FPS     int     `json:"fps,omitempty"`
	Bitrate float64 `json:"kbps,omitempty"`
	Size    int64   `json:"size,omitempty"`
	HDR     bool    `json:"hdr,omitempty"`
	Codec   string  `json:"codec,omitempty"`
	Label   string  `json:"label,omitempty"`
	Lang    string  `json:"lang,omitempty"`
	Default bool    `json:"default,omitempty"`
	Orig    bool    `json:"orig,omitempty"` // 원래 언어 (더빙 아님)
}

func codecMime(f *ytFormat, kind string) string {
	ct := "video/mp4"
	if kind == "audio" {
		ct = "audio/mp4"
	}
	codec := f.VCodec
	if kind == "audio" {
		codec = f.ACodec
	}
	return fmt.Sprintf(`%s; codecs="%s"`, ct, codec)
}

func sizeOf(f *ytFormat) int64 {
	if f.Filesize > 0 {
		return int64(f.Filesize)
	}
	if u, err := url.Parse(f.URL); err == nil {
		if n, err := strconv.ParseInt(u.Query().Get("clen"), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func playInfo(id string, r *resolved) map[string]any {
	info := r.info
	var video, audio, muxed []outFmt
	for i := range info.Formats {
		f := &info.Formats[i]
		if f.Protocol != "https" || f.URL == "" {
			continue
		}
		isMP4 := f.Ext == "mp4" || f.Ext == "m4a"
		hasV := f.VCodec != "" && f.VCodec != "none"
		hasA := f.ACodec != "" && f.ACodec != "none"
		switch {
		case hasV && hasA && isMP4:
			muxed = append(muxed, outFmt{ID: f.FormatID, Mime: "video/mp4", Height: int(f.Height), Width: int(f.Width), Label: fmt.Sprintf("%dp", int(f.Height))})
		case hasV && !hasA && isMP4:
			c := strings.SplitN(f.VCodec, ".", 2)[0]
			if c != "avc1" && c != "av01" && c != "vp09" && c != "hev1" {
				continue
			}
			size := sizeOf(f)
			if size == 0 {
				continue
			}
			label := fmt.Sprintf("%dp", int(minF(f.Height, f.Width)))
			if f.FPS > 30 {
				label += strconv.Itoa(int(f.FPS))
			}
			hdr := f.DynamicRange != "" && f.DynamicRange != "SDR"
			if hdr {
				label += " HDR"
			}
			video = append(video, outFmt{ID: f.FormatID, Mime: codecMime(f, "video"), Height: int(f.Height), Width: int(f.Width), FPS: int(f.FPS),
				Bitrate: f.TBR, Size: size, HDR: hdr, Codec: c, Label: label})
		case hasA && !hasV && isMP4 && strings.HasPrefix(f.ACodec, "mp4a"):
			size := sizeOf(f)
			if size == 0 {
				continue
			}
			lang := f.Language
			// 원래 언어와 '기본'을 나눔: 유튜브의 '기본(default)'은 요청한 지역 언어의 더빙(영어 등)일 수 있어서, 둘을 같게 치면 더빙이 먼저 골라졌음
			orig := f.LangPref >= 10 || strings.Contains(strings.ToLower(f.FormatNote), "original")
			def := strings.Contains(f.FormatNote, "default")
			audio = append(audio, outFmt{ID: f.FormatID, Mime: codecMime(f, "audio"), Bitrate: f.ABR, Size: size, Lang: lang, Default: def, Orig: orig,
				Label: strings.TrimSpace(f.FormatNote)})
		}
	}
	// 소리: 원래 언어 → 기본 → 비트레이트 높은 순, drc(음량 압축판)는 뒤로 (화면이 설정 '소리 언어'로 다시 고름)
	sort.SliceStable(audio, func(i, k int) bool {
		a, b := audio[i], audio[k]
		if a.Orig != b.Orig {
			return a.Orig
		}
		if a.Default != b.Default {
			return a.Default
		}
		ad, bd := strings.Contains(a.ID, "drc"), strings.Contains(b.ID, "drc")
		if ad != bd {
			return !ad
		}
		return a.Bitrate > b.Bitrate
	})
	// 영상: 높은 화질 순, 같은 화질이면 avc1 → av01 → vp09 (호환성 순) — 화면에서 지원 여부를 다시 확인
	rank := map[string]int{"avc1": 0, "av01": 1, "vp09": 2, "hev1": 3}
	sort.SliceStable(video, func(i, k int) bool {
		a, b := video[i], video[k]
		ah, bh := minI(a.Height, a.Width), minI(b.Height, b.Width)
		if ah != bh {
			return ah > bh
		}
		if a.FPS != b.FPS {
			return a.FPS > b.FPS
		}
		if a.HDR != b.HDR {
			return !a.HDR
		}
		return rank[a.Codec] < rank[b.Codec]
	})
	out := map[string]any{
		"id": id, "title": info.Title, "duration": info.Duration, "live": info.IsLive, "liveStatus": info.LiveStatus,
		"channel": info.Channel, "channelId": info.ChannelID, "thumb": info.Thumbnail,
		"video": video, "audio": audio, "muxed": muxed, "chapters": chaptersOf(info), "captions": captionsOf(id, info),
		"vertical": info.Height > info.Width && info.Width > 0,
	}
	// 바로 재생할 수 있는 HLS(대기 시간 없음): 코덱 계열별 최고 화질
	if !info.IsLive {
		fams := map[string]int{}
		for i := range info.Formats {
			f := &info.Formats[i]
			if strings.HasPrefix(f.Protocol, "m3u8") && f.ManifestURL != "" && f.VCodec != "" && f.VCodec != "none" {
				fam := strings.SplitN(f.VCodec, ".", 2)[0]
				if h := int(minF(f.Height, f.Width)); h > fams[fam] {
					fams[fam] = h
				}
			}
		}
		if len(fams) > 0 {
			out["hlsMaster"] = "/hls/master?id=" + id
			out["hlsFams"] = fams
		}
	}
	if info.IsLive {
		best := ""
		var bestH float64
		for i := range info.Formats {
			f := &info.Formats[i]
			if strings.HasPrefix(f.Protocol, "m3u8") && f.ManifestURL != "" && f.Height >= bestH {
				best, bestH = f.ManifestURL, f.Height
			}
		}
		if best != "" {
			out["hls"] = "/hls/m?u=" + b64(best)
		}
	}
	return out
}

func minF(a, b float64) float64 {
	if b > 0 && b < a {
		return b
	}
	return a
}
func minI(a, b int) int {
	if b > 0 && b < a {
		return b
	}
	return a
}

func chaptersOf(info *ytInfo) []map[string]any {
	var out []map[string]any
	for _, c := range info.Chapters {
		out = append(out, map[string]any{"start": c["start_time"], "end": c["end_time"], "title": c["title"]})
	}
	return out
}

func captionsOf(id string, info *ytInfo) []map[string]any {
	var out []map[string]any
	add := func(lang string, subs []ytSub, auto bool) {
		for _, s := range subs {
			if s.Ext == "vtt" && s.URL != "" {
				name := langName(lang, auto)
				if name == "" {
					name = s.Name
				}
				a := ""
				if auto {
					a = "1"
				}
				out = append(out, map[string]any{"lang": lang, "name": name, "auto": auto, "url": "/sub?id=" + id + "&l=" + url.QueryEscape(lang) + "&a=" + a})
				return
			}
		}
	}
	langs := make([]string, 0, len(info.Subtitles))
	for l := range info.Subtitles {
		if l != "live_chat" {
			langs = append(langs, l)
		}
	}
	sort.Strings(langs)
	for _, l := range langs {
		add(l, info.Subtitles[l], false)
	}
	// 자동 생성 자막: 원래 언어 + 한국어·영어(자동 번역)
	var autos []string
	for l := range info.AutoCaps {
		if strings.HasSuffix(l, "-orig") || l == "ko" || l == "en" {
			autos = append(autos, l)
		}
	}
	sort.Strings(autos)
	for _, l := range autos {
		add(l, info.AutoCaps[l], true)
	}
	return out
}

func b64(s string) string   { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
func unb64(s string) string { b, _ := base64.RawURLEncoding.DecodeString(s); return string(b) }

// ---------------- HTTP 핸들러 ----------------

var proxyClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	},
}

func registerStreamHandlers(mux *http.ServeMux) {
	// 재생 정보: 화질 목록·소리·챕터·자막
	mux.HandleFunc("/api/play", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if strings.HasPrefix(id, "lv:") { // 내 동영상
			a, _ := strconv.Atoi(r.URL.Query().Get("a"))
			out, err := lvPlayInfo(r.Context(), id, r.URL.Query().Get("conv") == "1", a)
			if err != nil {
				writeErr(w, 502, err)
				return
			}
			writeJSON(w, out)
			return
		}
		if strings.HasPrefix(id, "tv:") { // 실시간 TV 채널
			ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
			defer cancel()
			out, err := tvPlayInfo(ctx, id, r.URL.Query().Get("fresh") == "1")
			if err != nil {
				writeErr(w, 502, err)
				return
			}
			writeJSON(w, out)
			return
		}
		if !validID(id) {
			http.Error(w, "bad id", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
		defer cancel()
		if off := offlineReady(id); off != "" && r.URL.Query().Get("full") != "1" {
			// 보관한 영상: 인터넷이 되면 자막·챕터 정보도 함께
			// 4초만 기다림: 같은 영상을 다른 요청(미리 받기 등)이 붙잡고 있어도 보관본은 바로 재생되게
			fctx, fcancel := context.WithTimeout(ctx, 4*time.Second)
			type fres struct {
				out map[string]any
				err error
			}
			ch := make(chan fres, 1)
			go func() { o, e := fastPlayInfo(fctx, id); ch <- fres{o, e} }()
			var out map[string]any
			var err error
			select {
			case x := <-ch:
				out, err = x.out, x.err
			case <-time.After(4 * time.Second):
				err = errors.New("timeout")
			}
			fcancel()
			oi := offlineInfo(id)
			if err != nil {
				out = map[string]any{"id": id, "video": []any{}, "audio": []any{}, "muxed": []any{}}
				if oi != nil {
					out["title"] = oi.Title
					out["channel"] = oi.Channel
				}
			}
			out["offline"] = off
			if oi != nil && oi.Height > 0 {
				out["offlineH"] = oi.Height
			}
			writeJSON(w, out)
			return
		}
		if r.URL.Query().Get("login") == "1" { // 영상 메뉴 '로그인 계정으로 다시 불러오기': 이번 한 번
			if !loggedIn() {
				writeErr(w, 409, errors.New(notLoggedBotMsg()))
				return
			}
			botOnce.Store(id, time.Now())
			defer botOnce.Delete(id)
			botFirstStart("영상 메뉴 '로그인 계정으로 다시 불러오기'") // 12-24 사용자: 누르면 24시간 유지
			resMu.Lock()
			delete(resCache, id)
			delete(resErr, id)
			resMu.Unlock()
		}
		if r.URL.Query().Get("fresh") == "1" || r.URL.Query().Get("login") == "1" { // [다시 시도]: 막혔던 기록을 지우고 처음부터
			fastMu.Lock()
			delete(fastBad, id)
			fastMu.Unlock()
		}
		// 안드로이드: yt-dlp가 없으므로 '전체 정보(full)' 요청도 빠른 경로로
		if (r.URL.Query().Get("full") != "1" || onAndroid) && os.Getenv("TD_TEST_MEDIA") == "" {
			fctx, fcancel := context.WithTimeout(ctx, 12*time.Second)
			out, err := fastPlayInfo(fctx, id)
			fcancel()
			if err == nil {
				writeJSON(w, out)
				return
			}
			var me *membersErr
			if errors.As(err, &me) {
				// 회원 전용: 안드로이드·로그인 안 함 → 바로 안내. PC에서 로그인했으면 그 계정(멤버십)으로 yt-dlp
				if onAndroid || !loggedIn() {
					logf("fast play %s: 회원 전용 영상", id)
					writeMembers(w, me, "")
					return
				}
				membersSeen.Store(id, me)
				logf("fast play %s: 회원 전용 → 로그인한 계정으로 yt-dlp", id)
			} else {
				logf("fast play %s: %v → yt-dlp", id, err)
			}
			// 폰: yt-dlp 대신 안드로이드 VR 길로 이어서 (getResolved → runResolve → vrResolve, 12-24)
		}
		res, err := getResolved(ctx, id, r.URL.Query().Get("fresh") == "1")
		if err != nil {
			if v, ok := membersSeen.Load(id); ok {
				writeMembers(w, v.(*membersErr), "로그인한 계정으로도 볼 수 없어요. 이 채널 멤버십(해당 등급 이상)에 가입한 계정인지 확인해 주세요.")
				return
			}
			writeErr(w, 502, err)
			return
		}
		out := playInfo(id, res)
		if wait := time.Until(res.availAt); wait > 0 {
			out["waitMs"] = wait.Milliseconds()
		}
		writeJSON(w, out)
	})
	// 미리 해석해 두기 (카드에 마우스를 올렸을 때)
	mux.HandleFunc("/api/prep", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if validID(id) {
			fastMu.Lock()
			f := fastCache[id]
			cached := f != nil && f.master != "" && time.Since(f.masterAt) < 10*time.Minute
			fastMu.Unlock()
			if !cached {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
					defer cancel()
					fastPrep(ctx, id)
				}()
			}
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/v/", handleVideoProxy)
	mux.HandleFunc("/hls/m", handleHLSManifest)
	mux.HandleFunc("/hls/master", handleHLSMaster)
	mux.HandleFunc("/hls/s", handleHLSSegment)
	mux.HandleFunc("/sub", handleSub)
	mux.HandleFunc("/api/sponsor", handleSponsor)
	mux.HandleFunc("/api/storyboard", handleStoryboard)
	mux.HandleFunc("/api/debug/probe", handleProbe)
	mux.HandleFunc("/api/upgrade", handleUpgrade)
}

func validID(id string) bool {
	if len(id) != 11 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// /v/{videoId}/{formatId} — 구간(Range) 요청을 그대로 유튜브 서버에 중계
func handleVideoProxy(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v/"), "/")
	if len(parts) != 2 || !validID(parts[0]) {
		http.NotFound(w, r)
		return
	}
	id, fid := parts[0], parts[1]
	for attempt := 0; attempt < 2; attempt++ {
		res, err := getResolved(r.Context(), id, attempt > 0)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		f := res.byID[fid]
		if f == nil || f.URL == "" {
			http.NotFound(w, r)
			return
		}
		if wait := time.Until(res.availAt); wait > 0 {
			select {
			case <-time.After(wait):
			case <-r.Context().Done():
				return
			}
		}
		req, _ := http.NewRequestWithContext(r.Context(), "GET", f.URL, nil)
		for k, v := range f.Headers {
			req.Header.Set(k, v)
		}
		if rg := r.Header.Get("Range"); rg != "" {
			req.Header.Set("Range", rg)
		}
		resp, err := proxyClient.Do(req)
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			logf("proxy %s/%s: %v", id, fid, err)
			if attempt == 0 {
				continue
			}
			http.Error(w, err.Error(), 502)
			return
		}
		if resp.StatusCode == 403 || resp.StatusCode == 410 || resp.StatusCode == 404 {
			resp.Body.Close()
			logf("proxy %s/%s: HTTP %d → 다시 해석", id, fid, resp.StatusCode)
			if attempt == 0 {
				continue
			}
			http.Error(w, "upstream "+resp.Status, 502)
			return
		}
		h := w.Header()
		for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified"} {
			if v := resp.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(resp.StatusCode)
		buf := make([]byte, 128<<10)
		io.CopyBuffer(w, resp.Body, buf)
		resp.Body.Close()
		return
	}
}

// ---------------- 실시간 방송(HLS) 중계 ----------------

func handleHLSManifest(w http.ResponseWriter, r *http.Request) {
	u := unb64(r.URL.Query().Get("u"))
	if !allowedHost(u) {
		http.Error(w, "bad url", 400)
		return
	}
	var src io.Reader
	if b, ok := takePlaylist(u); ok { // 마우스를 올렸을 때 미리 받아 둔 것
		src = strings.NewReader(b)
	} else {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
		req.Header.Set("User-Agent", browserUA)
		resp, err := proxyClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			http.Error(w, resp.Status, resp.StatusCode)
			return
		}
		src = resp.Body
	}
	base, _ := url.Parse(u)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	bw := bufio.NewWriter(w)
	for sc.Scan() {
		line := sc.Text()
		t := strings.TrimSpace(line)
		switch {
		case t == "":
		case strings.HasPrefix(t, "#"):
			// URI="..." 속성(키·미디어 재생목록)도 바꿔 줌
			if i := strings.Index(t, `URI="`); i >= 0 {
				j := strings.Index(t[i+5:], `"`)
				if j > 0 {
					ref := t[i+5 : i+5+j]
					line = t[:i+5] + rewriteHLS(base, ref) + t[i+5+j:]
				}
			}
		default:
			line = rewriteHLS(base, t)
		}
		bw.WriteString(line + "\n")
	}
	bw.Flush()
}

func rewriteHLS(base *url.URL, ref string) string {
	ru, err := base.Parse(ref)
	if err != nil {
		return ref
	}
	abs := ru.String()
	if strings.HasSuffix(ru.Path, ".m3u8") {
		return "/hls/m?u=" + b64(abs)
	}
	return "/hls/s?u=" + b64(abs)
}

func handleHLSSegment(w http.ResponseWriter, r *http.Request) {
	u := unb64(r.URL.Query().Get("u"))
	if !allowedHost(u) {
		http.Error(w, "bad url", 400)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
	req.Header.Set("User-Agent", browserUA)
	if rg := r.Header.Get("Range"); rg != "" {
		req.Header.Set("Range", rg)
	}
	resp, err := proxyClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store") // 영상 조각은 디스크 캐시에 남기지 않음 (캐시가 커지지 않게)
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func allowedHost(u string) bool {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return false
	}
	h := pu.Hostname()
	return strings.HasSuffix(h, ".googlevideo.com") || strings.HasSuffix(h, ".youtube.com") || h == "youtube.com" || strings.HasSuffix(h, ".ytimg.com")
}

// ---------------- 자막 ----------------

func handleSub(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, lang, auto := q.Get("id"), q.Get("l"), q.Get("a") == "1"
	var u string
	if q.Get("fast") == "1" {
		u = fastCaption(id, lang)
	} else {
		res, err := getResolved(r.Context(), id, false)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		src := res.info.Subtitles
		if auto {
			src = res.info.AutoCaps
		}
		for _, s := range src[lang] {
			if s.Ext == "vtt" {
				u = s.URL
			}
		}
	}
	if u == "" {
		http.NotFound(w, r)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
	req.Header.Set("User-Agent", browserUA)
	resp, err := proxyClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 || !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(string(b), "\xef\xbb\xbf")), "WEBVTT") {
		logf("sub %s %s: HTTP %d", id, lang, resp.StatusCode)
		http.Error(w, "자막을 가져오지 못했습니다", 502)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Write(cleanVTT(b))
}

// 자동 자막(단어별 타이밍 태그·앞 줄 반복)을 정리해 한 번씩만 깔끔하게 표시
var reVTTTag = regexp.MustCompile(`<[^>]*>`)

func vttTime(s string) float64 {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	var t float64
	for _, p := range parts {
		v, _ := strconv.ParseFloat(strings.ReplaceAll(p, ",", "."), 64)
		t = t*60 + v
	}
	return t
}

func cleanVTT(b []byte) []byte {
	text := strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n")
	blocks := strings.Split(text, "\n\n")
	var out []string
	out = append(out, "WEBVTT", "")
	type vcue struct{ start, end, text string }
	var cues []vcue
	var prev []string
	for _, blk := range blocks {
		lines := strings.Split(strings.TrimSpace(blk), "\n")
		ti := -1
		for i, l := range lines {
			if strings.Contains(l, "-->") {
				ti = i
				break
			}
		}
		if ti < 0 {
			continue
		}
		tl := lines[ti]
		ab := strings.SplitN(tl, "-->", 2)
		start := strings.TrimSpace(ab[0])
		endF := strings.Fields(ab[1])
		if len(endF) == 0 {
			continue
		}
		end := endF[0]
		if vttTime(end)-vttTime(start) < 0.05 {
			continue
		}
		var cur []string
		for _, l := range lines[ti+1:] {
			l = strings.TrimSpace(reVTTTag.ReplaceAllString(l, ""))
			if l != "" {
				cur = append(cur, l)
			}
		}
		// 앞 자막에 이미 나온 줄은 빼기 (자동 자막의 굴러가는 2줄 표시)
		var fresh []string
		for _, l := range cur {
			dup := false
			for _, p := range prev {
				if p == l {
					dup = true
				}
			}
			if !dup {
				fresh = append(fresh, l)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		prev = cur
		cues = append(cues, vcue{start, end, strings.Join(fresh, "\n")})
	}
	// 시간이 겹치는 자막은 앞 것을 다음 것 시작에서 끝냄 → 한 번에 하나만 (겹치면 재생기가 위로 쌓아 여러 덩어리로 보였음)
	for i, c := range cues {
		if i+1 < len(cues) && vttTime(cues[i+1].start) > vttTime(c.start) && vttTime(cues[i+1].start) < vttTime(c.end) {
			c.end = cues[i+1].start
		}
		out = append(out, c.start+" --> "+c.end, c.text, "")
	}
	return []byte(strings.Join(out, "\n"))
}

// ---------------- 협찬 구간 (SponsorBlock 공개 데이터) ----------------

var (
	sbMu    sync.Mutex
	sbCache = map[string]any{}
)

func handleSponsor(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !validID(id) {
		writeJSON(w, []any{})
		return
	}
	sbMu.Lock()
	if v, ok := sbCache[id]; ok {
		sbMu.Unlock()
		writeJSON(w, v)
		return
	}
	sbMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	cats := `["sponsor","selfpromo","interaction","intro","outro","preview","music_offtopic","filler"]`
	u := "https://sponsor.ajay.app/api/skipSegments?videoID=" + id + "&categories=" + url.QueryEscape(cats)
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", appName)
	resp, err := httpc.Do(req)
	var out []map[string]any
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			var raw []map[string]any
			json.NewDecoder(resp.Body).Decode(&raw)
			for _, s := range raw {
				seg, _ := s["segment"].([]any)
				if len(seg) == 2 {
					out = append(out, map[string]any{"start": seg[0], "end": seg[1], "cat": s["category"]})
				}
			}
		}
		sbMu.Lock()
		sbCache[id] = out
		sbMu.Unlock()
	}
	if out == nil {
		out = []map[string]any{}
	}
	writeJSON(w, out)
}

// 진행 막대 미리보기 이미지(스토리보드)
func handleStoryboard(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !validID(id) {
		http.Error(w, "bad id", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	lv := storyboard(ctx, id)
	if lv == nil {
		lv = []sbLevel{}
	}
	writeJSON(w, map[string]any{"levels": lv})
}

var langNames = map[string]string{"ko": "한국어", "en": "영어", "ja": "일본어", "zh": "중국어", "zh-Hans": "중국어(간체)", "zh-Hant": "중국어(번체)",
	"es": "스페인어", "fr": "프랑스어", "de": "독일어", "vi": "베트남어", "th": "태국어", "id": "인도네시아어", "ru": "러시아어", "pt": "포르투갈어", "it": "이탈리아어", "ar": "아랍어", "hi": "힌디어"}

func langName(lang string, auto bool) string {
	base := strings.TrimSuffix(lang, "-orig")
	n := langNames[base]
	if n == "" {
		n = langNames[strings.SplitN(base, "-", 2)[0]]
	}
	if n == "" {
		return ""
	}
	switch {
	case auto && strings.HasSuffix(lang, "-orig"):
		return n + " (자동 생성)"
	case auto:
		return n + " (자동 번역)"
	}
	return n
}

// 유튜브 HLS 마스터에서 한 코덱 계열(avc1 또는 vp09)만 남긴 재생목록 (계열이 섞이면 화질 전환 때 끊김)
func handleHLSMaster(w http.ResponseWriter, r *http.Request) {
	id, fam := r.URL.Query().Get("id"), r.URL.Query().Get("fam")
	onlyH, _ := strconv.Atoi(r.URL.Query().Get("h")) // 아이폰 재생기 화질 고르기: 이 높이 화질만 (소리 묶음은 그대로)
	lang := r.URL.Query().Get("lang")                // 안드로이드 재생기: 이 언어 소리만 남김 (재생기가 언어를 고르는 창이 없음)
	if fam == "" {
		fam = "avc1"
	}
	var body []byte
	for attempt := 0; attempt < 2; attempt++ {
		mu := ""
		if attempt == 0 {
			mu = fastManifest(id)
		}
		if mu == "" && onAndroid { // 안드로이드: 빠른 경로 정보를 다시 받아서
			if f, err := fastPlayer(r.Context(), id); err == nil {
				mu = f.manifest
			}
		}
		if mu == "" && !onAndroid {
			res, err := getResolved(r.Context(), id, attempt > 0)
			if err != nil {
				writeErr(w, 502, err)
				return
			}
			for i := range res.info.Formats {
				if f := &res.info.Formats[i]; strings.HasPrefix(f.Protocol, "m3u8") && f.ManifestURL != "" {
					mu = f.ManifestURL
					break
				}
			}
		}
		if mu == "" {
			http.NotFound(w, r)
			return
		}
		if attempt == 0 {
			if b, err := fastMasterBody(r.Context(), id, mu); err == nil { // 방금 받아 둔 것 (유튜브에 다시 묻지 않음)
				base, _ := url.Parse(mu)
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				w.Header().Set("Cache-Control", "no-store")
				w.Write(onlyHeight(filterMaster(b, base, fam, lang), onlyH))
				return
			}
		}
		req, _ := http.NewRequestWithContext(r.Context(), "GET", mu, nil)
		req.Header.Set("User-Agent", browserUA)
		resp, err := proxyClient.Do(req)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode == 200 {
			body = b
			base, _ := url.Parse(mu)
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(onlyHeight(filterMaster(string(body), base, fam, lang), onlyH))
			return
		}
	}
	http.Error(w, "manifest unavailable", 502)
}

// 마스터 재생목록에서 높이 h 인 화질만 남김 (없으면 그대로). 소리(#EXT-X-MEDIA) 등 다른 줄은 그대로
func onlyHeight(m []byte, h int) []byte {
	if h <= 0 {
		return m
	}
	lines := strings.Split(string(m), "\n")
	var out []string
	kept := 0
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "#EXT-X-STREAM-INF") {
			keep := false
			if j := strings.Index(l, "RESOLUTION="); j >= 0 {
				var rw, rh int
				fmt.Sscanf(l[j+len("RESOLUTION="):], "%dx%d", &rw, &rh)
				keep = min(rw, rh) == h || (rw == 0 && rh == h)
			}
			if keep {
				kept++
				out = append(out, l)
				if i+1 < len(lines) {
					out = append(out, lines[i+1])
				}
			}
			i++
			continue
		}
		out = append(out, l)
	}
	if kept == 0 {
		return m
	}
	return []byte(strings.Join(out, "\n"))
}

var reHLSSubAttr = regexp.MustCompile(`,(SUBTITLES|CLOSED-CAPTIONS)=("[^"]*"|[A-Z]+)`)

func filterMaster(m string, base *url.URL, fam, lang string) []byte {
	lines := strings.Split(strings.ReplaceAll(m, "\r\n", "\n"), "\n")
	has234 := strings.Contains(m, `AUDIO="234"`)
	var head, audio, variants []string
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF"):
			next := ""
			if i+1 < len(lines) {
				next = strings.TrimSpace(lines[i+1])
				i++
			}
			if !strings.Contains(l, `CODECS="`+fam) {
				continue
			}
			if has234 && !strings.Contains(l, `AUDIO="234"`) {
				continue
			}
			// 유튜브 자막 묶음은 빼고 (자막은 화면이 /sub 로 따로 정리해서 띄움. 재생기가 이것까지 띄우면 겹쳐 보였음)
			l = reHLSSubAttr.ReplaceAllString(l, "")
			variants = append(variants, l, rewriteHLS(base, next))
		case strings.HasPrefix(l, "#EXT-X-MEDIA") && !strings.Contains(l, "TYPE=AUDIO"):
			continue // 자막(SUBTITLES)·방송 자막(CLOSED-CAPTIONS) 묶음
		case strings.HasPrefix(l, "#EXT-X-MEDIA"):
			if has234 && !strings.Contains(l, `GROUP-ID="234"`) {
				continue
			}
			if i := strings.Index(l, `URI="`); i >= 0 {
				j := strings.Index(l[i+5:], `"`)
				if j > 0 {
					l = l[:i+5] + rewriteHLS(base, l[i+5:i+5+j]) + l[i+5+j:]
				}
			}
			audio = append(audio, l)
		case l == "":
		default:
			head = append(head, l)
		}
	}
	// 소리: 원래 언어(original)를 기본으로. 유튜브 자동 더빙(영어 등)이 먼저 나오지 않게
	best := -1
	for i, a := range audio {
		if strings.Contains(a, `.4"`) || strings.Contains(strings.ToLower(a), "original") {
			best = i
			break
		}
	}
	if best < 0 {
		for i, a := range audio {
			if strings.Contains(a, "DEFAULT=YES") {
				best = i
				break
			}
		}
	}
	if best < 0 && len(audio) > 0 {
		best = 0
	}
	var ordered []string
	for i, a := range audio {
		a = strings.Replace(a, "DEFAULT=YES", "DEFAULT=NO", 1)
		a = strings.Replace(a, "AUTOSELECT=YES", "AUTOSELECT=NO", 1)
		if i == best {
			a = strings.Replace(a, "DEFAULT=NO", "DEFAULT=YES", 1)
			a = strings.Replace(a, "AUTOSELECT=NO", "AUTOSELECT=YES", 1)
			ordered = append([]string{a}, ordered...)
		} else {
			ordered = append(ordered, a)
		}
	}
	// 고른 언어만 남김 (그 언어가 없으면 그대로: 원래 언어가 기본)
	if lang = hlsLangOf(`LANGUAGE="` + lang + `"`); lang != "" {
		var keep []string
		for _, a := range ordered {
			if hlsLangOf(a) == lang {
				a = strings.Replace(a, "DEFAULT=NO", "DEFAULT=YES", 1)
				a = strings.Replace(a, "AUTOSELECT=NO", "AUTOSELECT=YES", 1)
				keep = append(keep, a)
			}
		}
		if len(keep) > 0 {
			ordered = keep
		}
	}
	if fam == "audio" && len(ordered) > 0 {
		// 소리만: 원래 언어 소리 재생목록 하나를 단독 변형으로
		u := ""
		if i := strings.Index(ordered[0], `URI="`); i >= 0 {
			if j := strings.Index(ordered[0][i+5:], `"`); j > 0 {
				u = ordered[0][i+5 : i+5+j]
			}
		}
		if u != "" {
			out := append(head, `#EXT-X-STREAM-INF:BANDWIDTH=140000,CODECS="mp4a.40.2"`, u)
			return []byte(strings.Join(out, "\n") + "\n")
		}
	}
	out := append(append(head, ordered...), variants...)
	return []byte(strings.Join(out, "\n") + "\n")
}

// 원래 언어 소리의 절대 음량(LUFS) — 음량 평준화에 씀
func masterLoudness(m string) (float64, bool) {
	var audio []string
	for _, l := range strings.Split(m, "\n") {
		if strings.HasPrefix(l, "#EXT-X-MEDIA") && strings.Contains(l, "TYPE=AUDIO") {
			audio = append(audio, l)
		}
	}
	pick := ""
	for _, a := range audio {
		if strings.Contains(a, `.4"`) || strings.Contains(strings.ToLower(a), "original") {
			pick = a
			break
		}
	}
	if pick == "" && len(audio) > 0 {
		pick = audio[len(audio)-1]
		for _, a := range audio {
			if strings.Contains(a, `GROUP-ID="234"`) {
				pick = a
			}
		}
	}
	if m := regexp.MustCompile(`YT-EXT-ABSOLUTE-LOUDNESS=(-?[\d.]+)`).FindStringSubmatch(pick); m != nil {
		v, err := strconv.ParseFloat(m[1], 64)
		return v, err == nil
	}
	return 0, false
}

// 회원 전용 영상을 알아본 것 (yt-dlp 로도 실패하면 안내에 씀)
var membersSeen sync.Map

func writeMembers(w http.ResponseWriter, me *membersErr, note string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(403)
	m := map[string]any{"title": me.Title, "desc": me.Desc, "thumb": me.Thumb, "loggedIn": loggedIn(), "android": onAndroid}
	if note != "" {
		m["note"] = note
	}
	json.NewEncoder(w).Encode(map[string]any{"error": me.Title + ": " + me.Desc, "members": m})
}

func notLoggedBotMsg() string {
	if onAndroid {
		return "유튜브가 이 기기에 로그인으로 확인해 달라고 합니다. 설정 › '다른 기기에서 로그인 받기'로 PC 의 구글 계정을 넘겨받으면 그 계정으로 열어요"
	}
	return "유튜브가 이 기기에 로그인으로 확인해 달라고 합니다. 오른쪽 위에서 구글 계정으로 로그인하면 그 계정으로 열어요"
}

// 유튜브의 봇 확인 ("Sign in to confirm you're not a bot" · LOGIN_REQUIRED "로그인하여 봇이 아님을 확인")
func isBotMsg(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "bot") || strings.Contains(s, "봇") || strings.Contains(l, "login_required")
}

func isMembersMsg(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "members-only") || strings.Contains(l, "join this channel") || strings.Contains(l, "channel members") || strings.Contains(s, "채널 회원")
}

// yt-dlp 에 넘길 로그인 정보 (Netscape 쿠키 파일, 이 사용자만 읽기). 부른 쪽이 다 쓰면 지움
func writeYtCookies() (string, error) {
	authMu.Lock()
	var b strings.Builder
	b.WriteString("# Netscape HTTP Cookie File\n")
	for _, c := range jar {
		if !strings.Contains(c.Domain, "youtube.com") {
			continue
		}
		sub := "FALSE"
		if strings.HasPrefix(c.Domain, ".") {
			sub = "TRUE"
		}
		sec := "FALSE"
		if c.Secure || strings.HasPrefix(c.Name, "__Secure-") {
			sec = "TRUE"
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", c.Domain, sub, path, sec, int64(c.Expires), c.Name, c.Value)
	}
	authMu.Unlock()
	f, err := os.CreateTemp(appDir, "ytc-*.txt") // 0600
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(b.String())
	f.Close()
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// #EXT-X-MEDIA 줄의 언어 (ko-KR → ko)
func hlsLangOf(l string) string {
	i := strings.Index(l, `LANGUAGE="`)
	if i < 0 {
		return ""
	}
	v := l[i+10:]
	if j := strings.Index(v, `"`); j >= 0 {
		v = v[:j]
	}
	v = strings.ToLower(v)
	if j := strings.IndexAny(v, "-_."); j >= 0 {
		v = v[:j]
	}
	return v
}
