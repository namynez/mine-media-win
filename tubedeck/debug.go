package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 문제 확인용: 스트림 주소를 여러 방식으로 요청해 보고 결과를 알려 준다
func handleProbe(w http.ResponseWriter, r *http.Request) {
	id, fid := r.URL.Query().Get("id"), r.URL.Query().Get("f")
	res, err := getResolved(r.Context(), id, false)
	if err != nil {
		writeErr(w, 502, err)
		return
	}
	f := res.byID[fid]
	if f == nil {
		http.NotFound(w, r)
		return
	}
	u, _ := url.Parse(f.URL)
	q := u.Query()
	params := map[string]string{}
	for k := range q {
		v := q.Get(k)
		if len(v) > 40 {
			v = v[:40] + "…"
		}
		params[k] = v
	}
	try := func(name, uu string, hdr map[string]string) string {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", uu, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := proxyClient.Do(req)
		if err != nil {
			return name + ": " + err.Error()
		}
		defer resp.Body.Close()
		n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, 2000))
		return name + ": " + resp.Status + " len=" + resp.Header.Get("Content-Length") + " read=" + itoa(n)
	}
	h := map[string]string{}
	for k, v := range f.Headers {
		h[k] = v
	}
	hr := map[string]string{"Range": "bytes=0-999"}
	for k, v := range f.Headers {
		hr[k] = v
	}
	var out []string
	out = append(out, try("plain+headers", f.URL, h))
	out = append(out, try("rangeHeader+headers", f.URL, hr))
	out = append(out, try("rangeParam+headers", f.URL+"&range=0-999", h))
	out = append(out, try("rangeParam noHeaders", f.URL+"&range=0-999", map[string]string{"User-Agent": browserUA}))
	out = append(out, try("rangeHeader noHeaders", f.URL, map[string]string{"Range": "bytes=0-999", "User-Agent": browserUA}))
	var fl []string
	for _, x := range res.info.Formats {
		fl = append(fl, x.FormatID+" "+x.Protocol+" "+x.Ext+" "+x.VCodec+"/"+x.ACodec+" h="+strconv.Itoa(int(x.Height))+" avail="+strconv.FormatFloat(x.AvailableAt-float64(time.Now().Unix()), 'f', 0, 64))
	}
	writeJSON(w, map[string]any{"formats": fl, "params": params, "headers": f.Headers, "results": out, "protocol": f.Protocol, "note": f.FormatNote})
}

func itoa(n int64) string {
	return strings.TrimSpace(strings.Replace(time.Duration(n).String(), "ns", "", 1))
}

// 같은 폴더에 더 새 버전(TubeDeck_vX.Y.exe)이 있으면 실행해서 교체
func handleUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	dir := filepath.Dir(exe)
	ents, _ := os.ReadDir(dir)
	best, bestV := "", parseVer(appVersion)
	for _, e := range ents {
		m := reExeVer.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if v := parseVer(m[1]); verLess(bestV, v) {
			best, bestV = filepath.Join(dir, e.Name()), v
		}
	}
	if best == "" {
		writeJSON(w, map[string]any{"found": false})
		return
	}
	if err := startDetached(best); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{"found": true, "path": best})
}

var reExeVer = regexp.MustCompile(`(?i)^TubeDeck_v(\d+(?:\.\d+)*)\.exe$`)

func parseVer(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

func verLess(a, b []int) bool {
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x < y
		}
	}
	return false
}
