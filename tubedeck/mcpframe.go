package main

// Claude 연결(MCP): 영상의 한 장면을 또렷한 그림(JPEG)으로.
// 스토리보드(작은 미리보기)보다 자세히 봐야 할 때 쓴다. ffmpeg가 그 시점만 받아서 한 장 뽑음.
// GET /api/mcp/frame?id=영상ID(또는 lv:내 동영상)&t=초&h=최대 높이(기본 720)

import (
	"context"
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
		args = append(args, "-ss", strconv.FormatFloat(t, 'f', 2, 64), "-i", src, "-frames:v", "1",
			"-vf", fmt.Sprintf("scale=-2:'min(%d,ih)'", maxH), "-q:v", "3", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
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
