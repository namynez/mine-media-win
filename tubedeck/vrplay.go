package main

// 폰의 두 번째 길 (12-24 사용자: 폰에서도 오류 안내가 아니라 재생돼야): 빠른 길(VISIONOS HLS)이 안 될 때
// 안드로이드 VR 기기 이름으로 영상·소리 주소를 받아 yt-dlp 결과와 같은 모양(resolved)으로 만든다.
// 화면은 PC 의 yt-dlp 길과 같은 MSE 재생기(아이폰은 ManagedMediaSource)로 영상·소리를 합쳐 튼다.
// MineMusic 엔진(kpopplayer/ytx.go)이 이미 쓰는 기기 이름과 같음.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	vrVer = "1.65.10"
	vrUA  = "com.google.android.apps.youtube.vr.oculus/1.65.10 (Linux; U; Android 12L; eureka-user Build/SQ3A.220605.009.A1) gzip"
)

var reCodecs = regexp.MustCompile(`codecs="([^"]+)"`)

func vrPlayer(ctx context.Context, id string, auth bool) (map[string]any, error) {
	cl := map[string]any{
		"clientName": "ANDROID_VR", "clientVersion": vrVer, "deviceMake": "Oculus", "deviceModel": "Quest 3",
		"androidSdkVersion": 32, "userAgent": vrUA, "osName": "Android", "osVersion": "12L", "hl": "ko", "gl": "KR",
	}
	vd := ""
	if !auth {
		if vd = visitor(); vd != "" {
			cl["visitorData"] = vd
		}
	}
	body, _ := json.Marshal(map[string]any{
		"videoId":         id,
		"context":         map[string]any{"client": cl},
		"playbackContext": map[string]any{"contentPlaybackContext": map[string]any{"html5Preference": "HTML5_PREF_WANTS"}},
		"contentCheckOk":  true, "racyCheckOk": true,
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", ytOrigin+"/youtubei/v1/player?prettyPrint=false", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", vrUA)
	req.Header.Set("X-Youtube-Client-Name", "28")
	req.Header.Set("X-Youtube-Client-Version", vrVer)
	if auth {
		if !applyAuth(req) {
			return nil, errNotLoggedIn
		}
	} else if vd != "" {
		req.Header.Set("X-Goog-Visitor-Id", vd)
		if visitorCookie != "" {
			req.Header.Set("Cookie", visitorCookie)
		}
	}
	if err := ytPlayerGate(ctx); err != nil {
		return nil, err
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	var j map[string]any
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, err
	}
	return j, nil
}

// 폰: 빠른 길이 안 될 때 이 길로
func vrResolve(id string) (*resolved, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t0 := time.Now()
	// 챕터: 바로 전 빠른 길에서 받아 둔 것이 있으면 그것으로 (같은 요청을 두 번 하지 않음)
	chapters, have := chapGet(id)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if have {
			return
		}
		if j, err := itPost(ctx, "next", map[string]any{"videoId": id}, false); err == nil {
			chapters = parseChapters(j)
			chapPut(id, chapters)
		}
	}()
	first := useLogin() // 로그인 정보 함께 보내기
	j, err := vrPlayer(ctx, id, first)
	st := jstr(j, "playabilityStatus", "status")
	if first && (err != nil || (st != "OK" && st != "LOGIN_REQUIRED")) { // 로그인이 만료됐을 수 있음
		j, err = vrPlayer(ctx, id, false)
		st = jstr(j, "playabilityStatus", "status")
	}
	<-done
	if err != nil {
		return nil, err
	}
	if st != "OK" {
		reason := jstr(j, "playabilityStatus", "reason")
		if st == "LOGIN_REQUIRED" && isBotMsg(reason) {
			ytNoteBot("VR " + id)
		}
		logf("vr %s: status=%s reason=%s", id, st, reason)
		return nil, errors.New(friendlyYTError(st + " " + reason))
	}
	info := vrInfo(id, j)
	info.Chapters = chapters
	if len(info.Formats) == 0 {
		return nil, errors.New("영상 주소를 받지 못했어요")
	}
	r := newResolved(info)
	logf("vr resolve %s ok in %.1fs (%d formats)", id, time.Since(t0).Seconds(), len(info.Formats))
	return r, nil
}

// player 응답 → yt-dlp 와 같은 ytInfo
func vrInfo(id string, j map[string]any) *ytInfo {
	vd := jget(j, "videoDetails")
	info := &ytInfo{ID: id, Title: jstr(vd, "title"), Channel: jstr(vd, "author"), ChannelID: jstr(vd, "channelId"), Thumbnail: bestThumb(jget(vd, "thumbnail"))}
	info.Duration, _ = strconv.ParseFloat(jstr(vd, "lengthSeconds"), 64)
	info.IsLive, _ = jget(vd, "isLive").(bool)
	hdr := map[string]string{"User-Agent": vrUA}
	add := func(o any) {
		u := jstr(o, "url")
		if u == "" { // 서명이 걸린 주소는 풀 수 없어 뺌
			return
		}
		mime := jstr(o, "mimeType")
		ext := "mp4"
		if strings.Contains(mime, "webm") {
			ext = "webm"
		}
		vc, ac := "none", "none"
		codecs := ""
		if m := reCodecs.FindStringSubmatch(mime); m != nil {
			codecs = m[1]
		}
		parts := strings.Split(codecs, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		switch {
		case strings.HasPrefix(mime, "video/") && len(parts) >= 2:
			vc, ac = parts[0], parts[1]
		case strings.HasPrefix(mime, "video/"):
			vc = parts[0]
		case strings.HasPrefix(mime, "audio/"):
			ac = parts[0]
		}
		f := ytFormat{FormatID: fmt.Sprint(jnum(o, "itag")), URL: u, Ext: ext, VCodec: vc, ACodec: ac, Protocol: "https", Headers: hdr,
			Width: jnum(o, "width"), Height: jnum(o, "height"), FPS: jnum(o, "fps"), TBR: jnum(o, "bitrate") / 1000}
		if ac != "none" && vc == "none" {
			f.ABR = jnum(o, "averageBitrate") / 1000
			if f.ABR == 0 {
				f.ABR = f.TBR
			}
		}
		f.Filesize, _ = strconv.ParseFloat(jstr(o, "contentLength"), 64)
		if at := jget(o, "audioTrack"); at != nil { // 여러 언어 소리
			f.Language = strings.SplitN(jstr(at, "id"), ".", 2)[0]
			if d, _ := jget(at, "audioIsDefault").(bool); d {
				f.LangPref = 10
			}
		}
		if q := jstr(o, "qualityLabel"); q != "" {
			f.FormatNote = q
			if strings.Contains(q, "HDR") {
				f.DynamicRange = "HDR"
			}
		}
		info.Formats = append(info.Formats, f)
	}
	for _, o := range jarr(j, "streamingData", "formats") {
		add(o)
	}
	for _, o := range jarr(j, "streamingData", "adaptiveFormats") {
		add(o)
	}
	for _, f := range info.Formats {
		if f.Height > info.Height {
			info.Width, info.Height = f.Width, f.Height
		}
	}
	return info
}

func jnum(o any, path ...any) float64 {
	switch v := jget(o, path...).(type) {
	case float64:
		return v
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	return 0
}
