package main

// 인터넷 라디오: 국내 방송사 실시간 라디오(HLS)를 같은 주소(127.0.0.1)로 중계한다.
// 같은 출처로 받아야 이퀄라이저(WebAudio)가 소리를 처리할 수 있고, http 주소도 문제없이 재생된다.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Station struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
	Freq  string `json:"freq"`
	Desc  string `json:"desc"`
	Music bool   `json:"music"`
	Brand string `json:"brand"` // 로고에 크게 쓸 이름
	Tag   string `json:"tag"`   // 로고 아래 작은 글씨

	kind string // kbs | mbc | sbs | url
	arg  string
}

var stations = []Station{
	{ID: "kbs2fm", Brand: "KBS", Tag: "2FM", Name: "KBS 2FM 쿨FM", Group: "KBS", Freq: "89.1MHz", Desc: "가요·팝 음악 중심", Music: true, kind: "kbs", arg: "25"},
	{ID: "kbs1fm", Brand: "KBS", Tag: "1FM", Name: "KBS 1FM 클래식FM", Group: "KBS", Freq: "93.1MHz", Desc: "클래식·국악", Music: true, kind: "kbs", arg: "24"},
	{ID: "kbs2r", Brand: "KBS", Tag: "2R", Name: "KBS 2라디오 해피FM", Group: "KBS", Freq: "106.1MHz", Desc: "성인가요·생활 정보", Music: true, kind: "kbs", arg: "22"},
	{ID: "mbcfm4u", Brand: "MBC", Tag: "FM4U", Name: "MBC FM4U", Group: "MBC", Freq: "91.9MHz", Desc: "가요·팝 음악 중심", Music: true, kind: "mbc", arg: "mfm"},
	{ID: "mbcallthat", Brand: "MBC", Tag: "올댓", Name: "MBC 올댓뮤직", Group: "MBC", Freq: "디지털", Desc: "진행자 없이 음악만", Music: true, kind: "mbc", arg: "chm"},
	{ID: "sbspower", Brand: "SBS", Tag: "파워", Name: "SBS 파워FM", Group: "SBS", Freq: "107.7MHz", Desc: "가요·팝·예능", Music: true, kind: "sbs", arg: "powerpc/powerfm"},
	{ID: "sbsgorilla", Brand: "SBS", Tag: "고릴라", Name: "SBS 고릴라디오M", Group: "SBS", Freq: "디지털", Desc: "음악 채널", Music: true, kind: "sbs", arg: "sbsdmbpc/sbsdmb"},
	{ID: "cbsmusic", Brand: "CBS", Tag: "음악", Name: "CBS 음악FM", Group: "기타", Freq: "93.9MHz", Desc: "가요·팝·클래식", Music: true, kind: "url", arg: "https://m-aac.cbs.co.kr/mweb_cbs939/_definst_/cbs939.stream/playlist.m3u8"},
	{ID: "gugak", Brand: "국악", Tag: "", Name: "국악방송", Group: "기타", Freq: "99.1MHz", Desc: "국악·퓨전 국악", Music: true, kind: "url", arg: "https://mgugaklive.nowcdn.co.kr/gugakradio/gugakradio.stream/playlist.m3u8"},

	{ID: "kbs1r", Brand: "KBS", Tag: "1R", Name: "KBS 1라디오", Group: "KBS", Freq: "97.3MHz", Desc: "뉴스·시사·교양", kind: "kbs", arg: "21"},
	{ID: "kbs3r", Brand: "KBS", Tag: "3R", Name: "KBS 3라디오", Group: "KBS", Freq: "104.9MHz", Desc: "사랑의소리 방송", kind: "kbs", arg: "23"},
	{ID: "mbcsfm", Brand: "MBC", Tag: "표준", Name: "MBC 표준FM", Group: "MBC", Freq: "95.9MHz", Desc: "시사·예능·음악", kind: "mbc", arg: "sfm"},
	{ID: "sbslove", Brand: "SBS", Tag: "러브", Name: "SBS 러브FM", Group: "SBS", Freq: "103.5MHz", Desc: "시사·생활·음악", kind: "sbs", arg: "lovepc/lovefm"},
	{ID: "ebsfm", Brand: "EBS", Tag: "FM", Name: "EBS FM", Group: "기타", Freq: "104.5MHz", Desc: "교육·어학", kind: "url", arg: "https://ebsonair.ebs.co.kr/fmradiofamilypc/familypc1m/playlist.m3u8"},
	{ID: "cbsstd", Brand: "CBS", Tag: "표준", Name: "CBS 표준FM", Group: "기타", Freq: "98.1MHz", Desc: "시사·교양 (종교 프로그램 일부 포함)", kind: "url", arg: "https://m-aac.cbs.co.kr/mweb_cbs981/_definst_/cbs981.stream/playlist.m3u8"},
	{ID: "tbsfm", Brand: "TBS", Tag: "FM", Name: "TBS FM", Group: "기타", Freq: "95.1MHz", Desc: "서울 교통·시사", kind: "url", arg: "https://cdnfm.tbs.seoul.kr/tbs/_definst_/tbs_fm_web_360.smil/playlist.m3u8"},
	{ID: "ytn", Brand: "YTN", Tag: "라디오", Name: "YTN 라디오", Group: "기타", Freq: "94.5MHz", Desc: "뉴스 전문", kind: "url", arg: "https://radiolive.ytn.co.kr/radio/_definst_/20211118_fmlive/playlist.m3u8"},
	{ID: "tbn", Brand: "TBN", Tag: "교통", Name: "TBN 교통방송", Group: "기타", Freq: "100.5MHz", Desc: "교통 정보·음악 (경인)", kind: "url", arg: "https://www.tbn.it.kr/gyeongin/myStream/playlist.m3u8"},
}

func stationByID(id string) *Station {
	for i := range stations {
		if stations[i].ID == id {
			return &stations[i]
		}
	}
	return nil
}

// 방송사 도메인만 중계한다 (재생 목록에서 알게 된 CDN 주소는 그때그때 추가)
var radioHostSuffix = []string{"kbs.co.kr", "imbc.com", "sbs.co.kr", "ebs.co.kr", "cbs.co.kr", "tbs.seoul.kr", "ytn.co.kr", "tbn.it.kr", "nowcdn.co.kr", "gugakfm.co.kr"}

var radioState = struct {
	sync.Mutex
	cache map[string]radioURL
	hosts map[string]bool
}{cache: map[string]radioURL{}, hosts: map[string]bool{}}

type radioURL struct {
	u  string
	at time.Time
}

func radioHostOK(h string) bool {
	h = strings.ToLower(h)
	for _, s := range radioHostSuffix {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	radioState.Lock()
	defer radioState.Unlock()
	return radioState.hosts[h]
}

func trustHost(raw string) {
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		radioState.Lock()
		radioState.hosts[strings.ToLower(u.Hostname())] = true
		radioState.Unlock()
	}
}

var radioClient = &http.Client{Timeout: 15 * time.Second}

func radioReferer(host string) string {
	switch {
	case strings.HasSuffix(host, "kbs.co.kr"):
		return "https://onair.kbs.co.kr/"
	case strings.HasSuffix(host, "imbc.com"):
		return "https://mini.imbc.com/"
	case strings.HasSuffix(host, "sbs.co.kr"):
		return "https://www.sbs.co.kr/"
	case strings.HasSuffix(host, "ebs.co.kr"):
		return "https://www.ebs.co.kr/"
	case strings.HasSuffix(host, "cbs.co.kr"):
		return "https://www.cbs.co.kr/"
	case strings.HasSuffix(host, "tbs.seoul.kr"):
		return "https://tbs.seoul.kr/"
	case strings.HasSuffix(host, "ytn.co.kr"):
		return "https://radio.ytn.co.kr/"
	case strings.HasSuffix(host, "tbn.it.kr"):
		return "https://www.tbn.it.kr/"
	}
	return ""
}

func radioGet(raw string) (*http.Response, error) {
	req, err := http.NewRequest("GET", raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	if ref := radioReferer(req.URL.Hostname()); ref != "" {
		req.Header.Set("Referer", ref)
		req.Header.Set("Origin", strings.TrimSuffix(ref, "/"))
	}
	return radioClient.Do(req)
}

func radioText(raw string) (string, error) {
	resp, err := radioGet(raw)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return string(b), nil
}

// 방송사 API로 지금 들을 수 있는 스트림 주소를 얻는다 (주소에 기한이 있는 방송사는 잠시 보관)
func resolveStation(st *Station, fresh bool) (string, error) {
	if t := envGet("KCP_TEST_RADIO"); t != "" { // 개발용 테스트 훅
		trustHost(t)
		return t, nil
	}
	if st.kind == "url" {
		return st.arg, nil
	}
	ttl := map[string]time.Duration{"kbs": 3 * time.Hour, "mbc": 30 * time.Minute, "sbs": time.Hour}[st.kind]
	radioState.Lock()
	c, ok := radioState.cache[st.ID]
	radioState.Unlock()
	if ok && !fresh && time.Since(c.at) < ttl {
		return c.u, nil
	}
	var u string
	switch st.kind {
	case "kbs":
		txt, err := radioText("https://cfpwwwapi.kbs.co.kr/api/v1/landing/live/channel_code/" + st.arg)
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
			if it.ServiceURL != "" && (u == "" || it.MediaType == "radio") {
				u = it.ServiceURL
			}
		}
	case "mbc":
		txt, err := radioText("https://sminiplay.imbc.com/aacplay.ashx?agent=webapp&channel=" + st.arg)
		if err != nil {
			return "", err
		}
		u = strings.TrimSpace(txt)
	case "sbs":
		txt, err := radioText("https://apis.sbs.co.kr/play-api/1.0/livestream/" + st.arg + "?protocol=hls&ssl=Y")
		if err != nil {
			return "", err
		}
		u = strings.Trim(strings.TrimSpace(txt), `"`)
	}
	if !strings.HasPrefix(u, "http") {
		return "", errors.New("방송 주소를 받지 못했어요")
	}
	trustHost(u)
	radioState.Lock()
	radioState.cache[st.ID] = radioURL{u, time.Now()}
	radioState.Unlock()
	return u, nil
}

// 재생 목록 안의 주소를 모두 중계 주소(/radio/f?u=)로 바꾼다
func rewritePlaylist(body []byte, base *url.URL) []byte {
	abs := func(ref string) string {
		r, err := base.Parse(strings.TrimSpace(ref))
		if err != nil {
			return ref
		}
		s := r.String()
		trustHost(s)
		return "/radio/f?u=" + url.QueryEscape(s)
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		t := strings.TrimSpace(line)
		switch {
		case t == "":
		case strings.HasPrefix(t, "#"):
			if i := strings.Index(line, `URI="`); i >= 0 {
				j := strings.Index(line[i+5:], `"`)
				if j >= 0 {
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

// 받아서 그대로 넘기되, 재생 목록이면 주소를 바꿔서 넘긴다
func radioRelay(w http.ResponseWriter, raw string) (int, error) {
	resp, err := radioGet(raw)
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
		body, _ := io.ReadAll(io.LimitReader(br, 4<<20))
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Write(rewritePlaylist(body, resp.Request.URL))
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

func registerRadioHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/onair", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, stations) })
	// /radio/live/{id}.m3u8 → 방송 주소를 구해 중계
	mux.HandleFunc("/radio/live/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/radio/live/"), ".m3u8")
		st := stationByID(id)
		if st == nil {
			http.NotFound(w, r)
			return
		}
		fresh := r.URL.Query().Get("fresh") != ""
		for try := 0; try < 2; try++ {
			u, err := resolveStation(st, fresh || try > 0)
			if err != nil {
				logf("radio %s: %v", id, err)
				http.Error(w, err.Error(), 502)
				return
			}
			code, err := radioRelay(w, u)
			if err == nil {
				return
			}
			logf("radio %s: %v", id, err)
			if st.kind == "url" && code == 502 && strings.HasPrefix(u, "https://") { // https가 안 되면 http로
				if _, err2 := radioRelay(w, "http://"+strings.TrimPrefix(u, "https://")); err2 == nil {
					return
				}
			}
			if st.kind == "url" || code == 200 {
				http.Error(w, err.Error(), 502)
				return
			}
		}
		http.Error(w, "방송을 불러오지 못했어요", 502)
	})
	mux.HandleFunc("/radio/f", func(w http.ResponseWriter, r *http.Request) {
		raw := r.URL.Query().Get("u")
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !radioHostOK(u.Hostname()) {
			http.Error(w, "허용되지 않은 주소", 403)
			return
		}
		if code, err := radioRelay(w, raw); err != nil {
			if code == 200 || code < 400 {
				code = 502
			}
			http.Error(w, err.Error(), code)
		}
	})
}
