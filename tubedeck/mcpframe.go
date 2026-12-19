package main

// Claude 연결(MCP): 영상의 한 장면을 또렷한 그림(JPEG)으로.
// 스토리보드(작은 미리보기)보다 자세히 봐야 할 때 쓴다. ffmpeg가 그 시점만 받아서 한 장 뽑음.
// GET /api/mcp/frame?id=영상ID(또는 lv:내 동영상)&t=초&h=최대 높이(기본 720)

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func registerMCPFrame(mux *http.ServeMux) {
	mux.HandleFunc("/api/mcp/frame", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id := q.Get("id")
		t, _ := strconv.ParseFloat(q.Get("t"), 64)
		if t < 0 {
			t = 0
		}
		maxH, _ := strconv.Atoi(q.Get("h"))
		if maxH <= 0 {
			maxH = 720
		}
		if ffBin("ffmpeg") == "" {
			go ensureFFmpeg()
			writeErr(w, 503, errors.New("동영상 도구(ffmpeg)를 처음 받는 중입니다. 1~2분 뒤에 다시 시도해 주세요"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		var src string
		var hdr map[string]string
		live := false
		switch {
		case strings.HasPrefix(id, "lv:"):
			it := lvGet(id)
			if it == nil {
				writeErr(w, 404, errors.New("내 동영상에서 찾지 못했습니다"))
				return
			}
			src = it.Path
		case validID(id):
			res, err := getResolved(ctx, id, false)
			if err != nil {
				writeErr(w, 502, err)
				return
			}
			if res.info.IsLive { // 생방송: 지금 화면 (t 무시)
				lu := liveVariant(res.info.Formats, maxH)
				if lu == "" {
					writeErr(w, 502, errors.New("생방송 화면 주소를 찾지 못했습니다"))
					return
				}
				src, live = appURL+"hls/m?u="+b64(lu), true
				break
			}
			f := pickFrameFormat(res.info.Formats, maxH)
			if f == nil {
				writeErr(w, 502, errors.New("장면을 뽑을 영상 형식을 찾지 못했습니다"))
				return
			}
			if strings.HasPrefix(f.Protocol, "http") && f.URL != "" && f.FormatID != "" {
				// 재생기와 같은 중계(/v/)를 거침: 스트림이 열리는 시각까지 기다리고, 머리글·구간 요청·403 때 다시 해석을 처리함
				// (유튜브 주소를 ffmpeg가 바로 열면 TV 방식 스트림은 403으로 거부됨)
				src = appURL + "v/" + id + "/" + url.PathEscape(f.FormatID)
			} else {
				src, hdr = f.URL, f.Headers
				if src == "" {
					src = f.ManifestURL
				}
			}
		default:
			http.Error(w, "bad id", 400)
			return
		}
		args := []string{"-hide_banner", "-loglevel", "error"}
		if strings.HasPrefix(src, "http") {
			args = append(args, "-rw_timeout", "60000000")
		}
		if len(hdr) > 0 && !strings.HasPrefix(id, "lv:") {
			var hs strings.Builder
			for k, v := range hdr {
				fmt.Fprintf(&hs, "%s: %s\r\n", k, v)
			}
			args = append(args, "-headers", hs.String())
		}
		if live {
			args = append(args, hlsInArgs()...)
			args = append(args, "-live_start_index", "-1", "-i", src, "-frames:v", "1",
				"-vf", fmt.Sprintf("scale=-2:'min(%d,ih)'", maxH), "-q:v", "3", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
		} else {
			args = append(args, "-ss", strconv.FormatFloat(t, 'f', 2, 64), "-i", src, "-frames:v", "1",
				"-vf", fmt.Sprintf("scale=-2:'min(%d,ih)'", maxH), "-q:v", "3", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
		}
		cmd := exec.CommandContext(ctx, ffBin("ffmpeg"), args...)
		hideWindow(cmd)
		out, err := cmd.Output()
		if err != nil || len(out) < 100 {
			msg := "장면을 뽑지 못했습니다"
			if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
				msg += ": " + strings.TrimSpace(string(ee.Stderr[:min(len(ee.Stderr), 300)]))
			}
			logf("mcp frame %s t=%.1f: %v", id, t, err)
			writeErr(w, 502, errors.New(msg))
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(out)
	})
}

// 소리 없는 영상 스트림(직접 받는 https) 중 maxH 이하에서 가장 높은 화질. 없으면 소리 섞인 것, 그것도 없으면 HLS.
func pickFrameFormat(fs []ytFormat, maxH int) *ytFormat {
	var best *ytFormat
	score := func(f *ytFormat) float64 {
		s := f.Height * 10
		if f.Height > float64(maxH) {
			s = -f.Height // 너무 크면 가장 작은 쪽이 나음
		}
		if f.ACodec != "" && f.ACodec != "none" {
			s -= 1 // 같은 높이면 영상만 있는 쪽
		}
		return s
	}
	for i := range fs {
		f := &fs[i]
		if f.VCodec == "" || f.VCodec == "none" || f.Height <= 0 {
			continue
		}
		if !strings.HasPrefix(f.Protocol, "http") || f.URL == "" {
			continue
		}
		if best == nil || score(f) > score(best) {
			best = f
		}
	}
	if best != nil {
		return best
	}
	for i := range fs {
		if f := &fs[i]; strings.HasPrefix(f.Protocol, "m3u8") && (f.ManifestURL != "" || f.URL != "") {
			return f
		}
	}
	return nil
}

// AI 도우미(받아 적기·소리 찾기·장면 찾기)가 읽을 원본: 유튜브는 재생기 중계 주소, 내 동영상은 파일 경로
// GET /api/mcp/src?id=영상ID|lv:…&kind=audio|video&h=360
func registerMCPSrc(mux *http.ServeMux) {
	mux.HandleFunc("/api/mcp/src", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, kind := q.Get("id"), q.Get("kind")
		maxH, _ := strconv.Atoi(q.Get("h"))
		if maxH <= 0 {
			maxH = 360
		}
		if strings.HasPrefix(id, "lv:") {
			it := lvGet(id)
			if it == nil {
				writeErr(w, 404, errors.New("내 동영상에서 찾지 못했습니다"))
				return
			}
			writeJSON(w, map[string]any{"path": it.Path, "title": it.Name})
			return
		}
		if !validID(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if fp := offlineFilePath(id); fp != "" { // 보관(오프라인 저장)해 둔 파일이 있으면 그걸로 분석 — 빠르고 정확
			t := ""
			offMu.Lock()
			if it := offItems[id]; it != nil {
				t = it.Title
			}
			offMu.Unlock()
			writeJSON(w, map[string]any{"path": fp, "title": t, "offline": true})
			return
		}
		if q.Get("kind") == "file" {
			writeErr(w, 404, errors.New("보관해 둔 파일이 없습니다 (video_download 로 먼저 받으세요)"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		res, err := getResolved(ctx, id, false)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		if res.info.IsLive { // 생방송: TubeDeck 중계를 거친 HLS (ffmpeg 가 맨 앞부터 계속 읽음)
			h := maxH
			if kind == "audio" {
				h = 1 // 가장 작은 화질 (소리는 같음)
			}
			lu := liveVariant(res.info.Formats, h)
			if lu == "" {
				writeErr(w, 502, errors.New("생방송 주소를 찾지 못했습니다"))
				return
			}
			writeJSON(w, map[string]any{"url": appURL + "hls/m?u=" + b64(lu), "title": res.info.Title, "live": true})
			return
		}
		var best *ytFormat
		for i := range res.info.Formats {
			f := &res.info.Formats[i]
			if !strings.HasPrefix(f.Protocol, "http") || f.URL == "" || f.FormatID == "" {
				continue
			}
			if kind == "audio" {
				if f.ACodec == "" || f.ACodec == "none" || (f.VCodec != "" && f.VCodec != "none") {
					continue
				}
				// 원래 언어(더빙 아닌 것) 먼저, 그다음 높은 음질
				if best == nil || (f.LangPref > best.LangPref) || (f.LangPref == best.LangPref && f.ABR > best.ABR) {
					best = f
				}
				continue
			}
			if f.VCodec == "" || f.VCodec == "none" || f.Height <= 0 {
				continue
			}
			// 장면 찾기는 작은 화질이면 충분 (h 이하에서 가장 큰 것, 없으면 가장 작은 것)
			better := best == nil ||
				(f.Height <= float64(maxH) && (best.Height > float64(maxH) || f.Height > best.Height)) ||
				(f.Height > float64(maxH) && best.Height > float64(maxH) && f.Height < best.Height)
			if better {
				best = f
			}
		}
		if best == nil && kind == "audio" { // 소리만 있는 형식이 없으면 소리 섞인 영상
			for i := range res.info.Formats {
				if f := &res.info.Formats[i]; strings.HasPrefix(f.Protocol, "http") && f.URL != "" && f.ACodec != "" && f.ACodec != "none" {
					best = f
					break
				}
			}
		}
		if best == nil {
			writeErr(w, 502, errors.New("읽을 수 있는 형식을 찾지 못했습니다"))
			return
		}
		writeJSON(w, map[string]any{"url": appURL + "v/" + id + "/" + url.PathEscape(best.FormatID), "title": res.info.Title,
			"duration": res.info.Duration, "format": best.FormatID})
	})
}

// 생방송 HLS 화질 하나 (maxH 이하에서 가장 큰 것, 없으면 가장 작은 것)
func liveVariant(fs []ytFormat, maxH int) string {
	var best *ytFormat
	for i := range fs {
		f := &fs[i]
		if !strings.HasPrefix(f.Protocol, "m3u8") || (f.URL == "" && f.ManifestURL == "") {
			continue
		}
		h := f.Height
		better := best == nil ||
			(h <= float64(maxH) && (best.Height > float64(maxH) || h > best.Height)) ||
			(h > float64(maxH) && best.Height > float64(maxH) && h < best.Height)
		if better {
			best = f
		}
	}
	if best == nil {
		return ""
	}
	if best.URL != "" {
		return best.URL
	}
	return best.ManifestURL
}

// 보관이 끝난 mp4 경로 (없으면 "")
func offlineFilePath(id string) string {
	offMu.Lock()
	defer offMu.Unlock()
	offLoad()
	if it := offItems[id]; it != nil && it.Status == "done" && fileExists(offFile(id)) {
		return offFile(id)
	}
	return ""
}

// POST /api/mcp/offline {id, quality}: 분석·편집용으로 보관 목록에 넣음 (제목은 TubeDeck 이 찾음)
// GET  /api/mcp/offline?id=: 그 영상의 보관 상태
func registerMCPOffline(mux *http.ServeMux) {
	mux.HandleFunc("/api/mcp/offline", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b struct {
				ID      string
				Quality int
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || !validID(b.ID) {
				http.Error(w, "bad", 400)
				return
			}
			title, ch, dur := "", "", ""
			ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
			if res, err := getResolved(ctx, b.ID, false); err == nil {
				if res.info.IsLive {
					cancel()
					writeErr(w, 400, errors.New("생방송은 보관할 수 없습니다"))
					return
				}
				title, ch = res.info.Title, res.info.Channel
				if d := int(res.info.Duration); d > 0 {
					dur = fmt.Sprintf("%d:%02d", d/60, d%60)
					if d >= 3600 {
						dur = fmt.Sprintf("%d:%02d:%02d", d/3600, d/60%60, d%60)
					}
				}
			}
			cancel()
			offMu.Lock()
			offLoad()
			if it := offItems[b.ID]; it == nil || it.Status == "error" {
				offItems[b.ID] = &OffItem{ID: b.ID, Title: title, Channel: ch, Duration: dur, Status: "queued", At: time.Now().UnixNano(), Q: offQ(b.Quality)}
				offSaveLocked()
			}
			offMu.Unlock()
			go saveOffThumb(b.ID, "https://i.ytimg.com/vi/"+b.ID+"/hqdefault.jpg")
			select {
			case offWake <- struct{}{}:
			default:
			}
			w.WriteHeader(204)
			return
		}
		id := r.URL.Query().Get("id")
		offMu.Lock()
		offLoad()
		out := map[string]any{"status": "none", "wait": offWaitReason()}
		if it := offItems[id]; it != nil {
			out = map[string]any{"status": it.Status, "progress": it.Progress, "size": it.Size, "height": it.Height, "err": it.Err, "title": it.Title, "wait": offWaitReason()}
			if it.Status == "done" && fileExists(offFile(id)) {
				out["path"] = offFile(id)
			}
		}
		offMu.Unlock()
		writeJSON(w, out)
	})
}
