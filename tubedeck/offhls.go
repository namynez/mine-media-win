package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------------- 오프라인 저장 (안드로이드) ----------------
// 안드로이드에는 yt-dlp·ffmpeg가 없으므로, 재생할 때 쓰는 HLS 영상 조각·소리 조각을 그대로 받아 두고
// 앱 안에서 hls.js로 재생한다. 저장 위치: 앱 전용 저장 공간 (다른 앱에서 보이지 않음)
//   <offline>/<id>.hls/master.m3u8, v.m3u8, a.m3u8, v/00000.seg …

const offHlsMaxH = 720 // 화질을 고르지 않았을 때 (폰 저장 공간을 생각해)

func offHlsDir(id string) string  { return filepath.Join(offlineDir(), id+".hls") }
func offHlsReady(id string) bool  { return fileExists(filepath.Join(offHlsDir(id), "master.m3u8")) }
func offHlsURL(id string) string  { return "/offline/" + id + ".hls/master.m3u8" }
func offPartDir(id string) string { return filepath.Join(offlineDir(), id+".part") }

var reAttr = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

func hlsAttrs(line string) map[string]string {
	m := map[string]string{}
	if i := strings.Index(line, ":"); i >= 0 {
		line = line[i+1:]
	}
	for _, kv := range reAttr.FindAllStringSubmatch(line, -1) {
		m[kv[1]] = strings.Trim(kv[2], `"`)
	}
	return m
}

type hlsVariant struct {
	inf   string // #EXT-X-STREAM-INF 줄
	uri   string
	h     int
	bw    int
	codec string
	audio string
}

// 마스터에서 받을 영상(H.264 우선, 720p 이하 중 가장 좋은 것)과 소리(원래 언어) 재생목록을 고름
func pickOffVariant(master string, base *url.URL, maxH int) (v hlsVariant, audioURI string, err error) {
	lines := strings.Split(strings.ReplaceAll(master, "\r\n", "\n"), "\n")
	var vars []hlsVariant
	audioByGroup := map[string][]string{}
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF"):
			a := hlsAttrs(l)
			hv := hlsVariant{inf: l, codec: a["CODECS"], audio: a["AUDIO"]}
			if r := a["RESOLUTION"]; r != "" {
				if x := strings.Split(r, "x"); len(x) == 2 {
					hv.h, _ = strconv.Atoi(x[1])
				}
			}
			hv.bw, _ = strconv.Atoi(a["BANDWIDTH"])
			for i+1 < len(lines) {
				i++
				if n := strings.TrimSpace(lines[i]); n != "" && !strings.HasPrefix(n, "#") {
					if u, e := base.Parse(n); e == nil {
						hv.uri = u.String()
					}
					break
				}
			}
			if hv.uri != "" {
				vars = append(vars, hv)
			}
		case strings.HasPrefix(l, "#EXT-X-MEDIA") && strings.Contains(l, "TYPE=AUDIO"):
			a := hlsAttrs(l)
			if a["URI"] == "" {
				continue
			}
			audioByGroup[a["GROUP-ID"]] = append(audioByGroup[a["GROUP-ID"]], l)
		}
	}
	pick := func(fam string, limit int) (hlsVariant, bool) {
		var best hlsVariant
		ok := false
		for _, x := range vars {
			if fam != "" && !strings.HasPrefix(x.codec, fam) {
				continue
			}
			if limit > 0 && x.h > limit {
				continue
			}
			if !ok || x.h > best.h || (x.h == best.h && (best.audio != "234" && x.audio == "234" || x.bw > best.bw && x.audio == best.audio)) {
				best, ok = x, true
			}
		}
		return best, ok
	}
	found := false
	for _, fam := range []string{"avc1", "vp09", ""} {
		if v, found = pick(fam, maxH); found {
			break
		}
	}
	if !found { // 720p 이하가 없으면 가장 작은 것
		for _, x := range vars {
			if !found || x.h < v.h {
				v, found = x, true
			}
		}
	}
	if !found {
		return v, "", errors.New("받을 수 있는 영상 형식이 없습니다")
	}
	if g := audioByGroup[v.audio]; len(g) > 0 {
		best := ""
		for _, a := range g { // 원래 언어 (자동 더빙이 아닌 것)
			if strings.Contains(a, `.4"`) || strings.Contains(strings.ToLower(a), "original") {
				best = a
				break
			}
		}
		if best == "" {
			for _, a := range g {
				if strings.Contains(a, "DEFAULT=YES") {
					best = a
					break
				}
			}
		}
		if best == "" {
			best = g[0]
		}
		if u, e := base.Parse(hlsAttrs(best)["URI"]); e == nil {
			audioURI = u.String()
		}
	}
	return v, audioURI, nil
}

type hlsSeg struct {
	url   string
	rng   string // Range 머리글 값 (바이트 범위가 있을 때)
	local string
}

// 미디어 재생목록을 받아 조각 목록과, 로컬 파일 이름으로 바꾼 재생목록을 만듦
func offHlsMedia(ctx context.Context, mu, sub string) ([]hlsSeg, string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", mu, nil)
	req.Header.Set("User-Agent", browserUA)
	resp, err := proxyClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("재생목록을 받지 못했습니다 (%s)", resp.Status)
	}
	base, _ := url.Parse(mu)
	var segs []hlsSeg
	var out strings.Builder
	var pendRange string
	var nextOff int64
	rangeOf := func(br string) string { // "길이@시작" → "bytes=a-b"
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
	for _, raw := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		l := strings.TrimSpace(raw)
		switch {
		case l == "":
		case strings.HasPrefix(l, "#EXT-X-KEY") && !strings.Contains(l, "METHOD=NONE"):
			return nil, "", errors.New("암호화된 영상은 저장할 수 없습니다")
		case strings.HasPrefix(l, "#EXT-X-MAP"):
			a := hlsAttrs(l)
			u, e := base.Parse(a["URI"])
			if e != nil {
				return nil, "", e
			}
			s := hlsSeg{url: u.String(), local: fmt.Sprintf("%s/init%d.mp4", sub, len(segs))}
			if br := a["BYTERANGE"]; br != "" {
				nextOff = 0
				s.rng = rangeOf(br)
			}
			segs = append(segs, s)
			out.WriteString(`#EXT-X-MAP:URI="` + s.local + `"` + "\n")
		case strings.HasPrefix(l, "#EXT-X-BYTERANGE:"):
			pendRange = rangeOf(strings.TrimPrefix(l, "#EXT-X-BYTERANGE:"))
		case strings.HasPrefix(l, "#EXT-X-ENDLIST"):
			ended = true
			out.WriteString(l + "\n")
		case strings.HasPrefix(l, "#"):
			out.WriteString(l + "\n")
		default:
			u, e := base.Parse(l)
			if e != nil {
				return nil, "", e
			}
			s := hlsSeg{url: u.String(), rng: pendRange, local: fmt.Sprintf("%s/%05d.seg", sub, len(segs))}
			pendRange = ""
			segs = append(segs, s)
			out.WriteString(s.local + "\n")
		}
	}
	if !ended {
		return nil, "", errors.New("실시간 방송은 저장할 수 없습니다")
	}
	if len(segs) == 0 {
		return nil, "", errors.New("영상 조각이 없습니다")
	}
	return segs, out.String(), nil
}

func offFetchSeg(ctx context.Context, s hlsSeg, dst string) (int64, error) {
	var last error
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Duration(try) * 2 * time.Second):
			}
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", s.url, nil)
		req.Header.Set("User-Agent", browserUA)
		if s.rng != "" {
			req.Header.Set("Range", s.rng)
		}
		resp, err := proxyClient.Do(req)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			resp.Body.Close()
			last = fmt.Errorf("영상 조각을 받지 못했습니다 (%s)", resp.Status)
			continue
		}
		tmp := dst + ".tmp"
		f, err := os.Create(tmp)
		if err != nil {
			resp.Body.Close()
			return 0, err
		}
		n, err := io.Copy(f, resp.Body)
		resp.Body.Close()
		f.Close()
		if err != nil {
			os.Remove(tmp)
			last = err
			continue
		}
		return n, os.Rename(tmp, dst)
	}
	return 0, last
}

// 폰: HLS 조각을 받아 보관. 빠른 길이 막히면(봇 확인·조각을 주지 않음 등) VR 길로 한 번 더 (offvr.go)
func offDownloadHLS(id string) error {
	ctx, cancel := context.WithCancel(context.Background())
	offMu.Lock()
	offCancel = cancel
	offMu.Unlock()
	defer cancel()
	err := offDownloadFast(ctx, id)
	var oe *offErr
	if err == nil || errors.Is(err, context.Canceled) || ctx.Err() != nil || !errors.As(err, &oe) || offNoRetry(oe.s) {
		return err
	}
	logf("오프라인 저장 %s: 빠른 길 실패 (%s) → VR 길로", id, oe.s)
	if verr := offDownloadVR(ctx, id); verr != nil {
		if errors.Is(verr, context.Canceled) {
			return verr
		}
		logf("오프라인 저장 %s: VR 길도 실패 (%v)", id, verr)
		return err // 처음 오류를 보여 줌
	}
	return nil
}

// 다른 길로도 안 되는 것 (회원 전용·실시간)
func offNoRetry(s string) bool {
	return strings.Contains(s, "회원 전용") || strings.Contains(s, "실시간")
}

func offDownloadFast(ctx context.Context, id string) error {
	cancel := func() {}
	ctx, cancel = context.WithCancel(ctx)
	defer cancel()

	ictx, icancel := context.WithTimeout(ctx, 30*time.Second)
	f, err := fastPlayer(ictx, id)
	if err != nil {
		icancel()
		var me *membersErr
		if errors.As(err, &me) {
			return &offErr{"회원 전용 영상은 저장할 수 없어요"}
		}
		return &offErr{friendlyYTError(err.Error())}
	}
	if f.live {
		icancel()
		return &offErr{"실시간 방송은 저장할 수 없어요"}
	}
	master, err := fastMasterBody(ictx, id, f.manifest)
	icancel()
	if err != nil {
		return &offErr{"영상 정보를 받지 못했습니다: " + err.Error()}
	}
	base, _ := url.Parse(f.manifest)
	q := offHlsMaxH
	offMu.Lock()
	if it := offItems[id]; it != nil && it.Q > 0 {
		q = offQ(it.Q)
	}
	offMu.Unlock()
	v, au, err := pickOffVariant(master, base, q)
	if err != nil {
		return &offErr{err.Error()}
	}
	vsegs, vpl, err := offHlsMedia(ctx, v.uri, "v")
	if err != nil {
		return &offErr{err.Error()}
	}
	var asegs []hlsSeg
	apl := ""
	if au != "" {
		if asegs, apl, err = offHlsMedia(ctx, au, "a"); err != nil {
			return &offErr{err.Error()}
		}
	}
	part := offPartDir(id)
	// 멈췄다 이어 받기: 같은 화질·형식이면 받아 둔 조각을 그대로 씀
	mark := v.inf + "\n" + fmt.Sprint(len(vsegs), len(asegs))
	if b, err := os.ReadFile(filepath.Join(part, "variant.txt")); err != nil || string(b) != mark {
		os.RemoveAll(part)
	}
	os.MkdirAll(filepath.Join(part, "v"), 0755)
	os.WriteFile(filepath.Join(part, "variant.txt"), []byte(mark), 0644)
	if au != "" {
		os.MkdirAll(filepath.Join(part, "a"), 0755)
	}
	offMu.Lock()
	if it := offItems[id]; it != nil {
		it.Height = v.h
	}
	offMu.Unlock()

	all := append(append([]hlsSeg{}, vsegs...), asegs...)
	var done, size int64
	jobs := make(chan hlsSeg)
	errc := make(chan error, 1)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range jobs {
				dst := filepath.Join(part, filepath.FromSlash(s.local))
				var n int64
				var err error
				if st, e := os.Stat(dst); e == nil && st.Size() > 0 { // 이미 받은 조각
					n = st.Size()
				} else {
					n, err = offFetchSeg(ctx, s, dst)
				}
				if err != nil {
					select {
					case errc <- err:
					default:
					}
					cancel()
					continue
				}
				atomic.AddInt64(&size, n)
				d := atomic.AddInt64(&done, 1)
				offMu.Lock()
				if it := offItems[id]; it != nil {
					it.Progress = float64(d) / float64(len(all)) * 0.99
				}
				offMu.Unlock()
			}
		}()
	}
feed:
	for _, s := range all {
		select {
		case jobs <- s:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errc: // 받은 조각은 남겨 둠 (다시 시도·이어 받기)
		if ctx.Err() != nil && !errors.Is(err, context.Canceled) {
			return &offErr{err.Error()}
		}
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return &offErr{err.Error()}
	default:
	}
	if ctx.Err() != nil {
		return context.Canceled
	}
	// 로컬 재생목록
	inf := v.inf
	var mb strings.Builder
	mb.WriteString("#EXTM3U\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	if au != "" {
		mb.WriteString(`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="a",NAME="audio",DEFAULT=YES,AUTOSELECT=YES,URI="a.m3u8"` + "\n")
		inf = regexp.MustCompile(`AUDIO="[^"]*"`).ReplaceAllString(inf, `AUDIO="a"`)
	}
	mb.WriteString(inf + "\nv.m3u8\n")
	os.WriteFile(filepath.Join(part, "v.m3u8"), []byte(vpl), 0644)
	if au != "" {
		os.WriteFile(filepath.Join(part, "a.m3u8"), []byte(apl), 0644)
	}
	if err := os.WriteFile(filepath.Join(part, "master.m3u8"), []byte(mb.String()), 0644); err != nil {
		os.RemoveAll(part)
		return &offErr{"저장 공간에 쓰지 못했습니다: " + err.Error()}
	}
	dst := offHlsDir(id)
	os.RemoveAll(dst)
	os.Remove(filepath.Join(part, "variant.txt"))
	if err := os.Rename(part, dst); err != nil {
		os.RemoveAll(part)
		return &offErr{"저장을 마치지 못했습니다: " + err.Error()}
	}
	offMu.Lock()
	if it := offItems[id]; it != nil {
		it.Size = atomic.LoadInt64(&size)
	}
	offMu.Unlock()
	return nil
}

// 보관본 폴더 크기
func dirSize(d string) int64 {
	var n int64
	filepath.Walk(d, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}
