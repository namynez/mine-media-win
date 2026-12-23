package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---------------- 유튜브 내부 API(innertube) 클라이언트 ----------------
// 목록(검색·홈·채널·추천·구독)은 유튜브 웹이 쓰는 것과 같은 JSON API로 가져온다.
// 영상 스트림 주소는 yt-dlp가 따로 해석한다(stream.go).

const (
	ytOrigin       = "https://www.youtube.com"
	defaultVersion = "2.20261203.03.00"
	browserUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0"
)

var (
	httpc = &http.Client{
		Timeout:   25 * time.Second,
		Transport: newGuardedTransport(), // netguard.go: 인터넷이 안 될 때 빨리 실패
	}
	clientVer   = defaultVersion
	clientVerAt time.Time
	clientVerMu sync.Mutex
)

var reClientVer = regexp.MustCompile(`"INNERTUBE_CLIENT_VERSION":"([0-9.]+)"`)
var reVisitor = regexp.MustCompile(`"VISITOR_DATA":"([^"]+)"`)

var (
	visitorData   string
	visitorCookie string
)

// 로그인하지 않은 방문자 ID: 없으면 유튜브 홈 추천이 비어 있다. 첫 화면에서 받아 저장해 둠.
// 12-23: 예전엔 한 번 받은 것을 영원히 썼음(브라우저를 닫으면 버리는 YSC 까지) → 유튜브가 그 ID 를 의심하면 그 기기에서 모든 영상이
// "LOGIN_REQUIRED 봇이 아님을 확인" 으로 막힘(사용자 아이폰·다른 곳 PC). 이제 브라우저처럼: YSC 는 앱을 켤 때마다 새로, 방문 정보는 하루가 지나면 새로,
// 설정의 '유튜브 연결 새로 하기'(쿠키 지우기와 같음)로 바로 지울 수 있음.
const visitorMaxAge = 24 * time.Hour

var visitorAt time.Time

func visitor() string {
	clientVerMu.Lock()
	defer clientVerMu.Unlock()
	if visitorData != "" && time.Since(visitorAt) < visitorMaxAge {
		return visitorData
	}
	if visitorData == "" {
		if b, err := os.ReadFile(filepath.Join(appDir, "visitor.txt")); err == nil {
			parts := strings.SplitN(strings.TrimSpace(string(b)), "\n", 3)
			var at time.Time
			if len(parts) == 3 {
				at, _ = time.Parse(time.RFC3339, strings.TrimSpace(parts[2]))
			}
			if len(parts) >= 2 && parts[0] != "" && !at.IsZero() && time.Since(at) < visitorMaxAge {
				var keep []string
				for _, c := range strings.Split(parts[1], "; ") {
					if !strings.HasPrefix(c, "YSC=") { // 세션 쿠키: 앱을 켤 때마다 새로
						keep = append(keep, c)
					}
				}
				visitorData, visitorCookie, visitorAt = parts[0], strings.Join(keep, "; "), at
				return visitorData
			}
		}
	}
	visitorData, visitorCookie = "", ""
	req, _ := http.NewRequest("GET", ytOrigin+"/?hl=ko&gl=KR", nil)
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
	req.Header.Set("Cookie", "SOCS=CAI; PREF=hl=ko&gl=KR")
	resp, err := httpc.Do(req)
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if m := reVisitor.FindSubmatch(b); m != nil {
		visitorData = strings.ReplaceAll(string(m[1]), "\\u003d", "=")
	}
	if m := reClientVer.FindSubmatch(b); m != nil {
		clientVer = string(m[1])
		clientVerAt = time.Now()
	}
	var cs []string
	for _, c := range resp.Cookies() {
		if c.Name == "VISITOR_INFO1_LIVE" || c.Name == "VISITOR_PRIVACY_METADATA" || c.Name == "YSC" || c.Name == "__Secure-ROLLOUT_TOKEN" {
			cs = append(cs, c.Name+"="+c.Value)
		}
	}
	cs = append(cs, "SOCS=CAI", "PREF=hl=ko&gl=KR")
	visitorCookie = strings.Join(cs, "; ")
	if visitorData != "" {
		visitorAt = time.Now()
		os.WriteFile(filepath.Join(appDir, "visitor.txt"), []byte(visitorData+"\n"+visitorCookie+"\n"+visitorAt.Format(time.RFC3339)), 0644)
	}
	logf("visitor: %v (%d bytes page)", visitorData != "", len(b))
	return visitorData
}

// 웹 클라이언트 버전은 하루에 한 번 유튜브 첫 화면에서 읽어 둔다 (실패하면 기본값)
func webClientVersion() string {
	clientVerMu.Lock()
	defer clientVerMu.Unlock()
	if time.Since(clientVerAt) < 12*time.Hour {
		return clientVer
	}
	clientVerAt = time.Now()
	req, _ := http.NewRequest("GET", ytOrigin+"/sw.js_data", nil)
	req.Header.Set("User-Agent", browserUA)
	if resp, err := httpc.Do(req); err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if m := reClientVer.FindSubmatch(b); m != nil {
			clientVer = string(m[1])
		} else if m := regexp.MustCompile(`"WEB","(2\.\d{8}\.\d{2}\.\d{2})"`).FindSubmatch(b); m != nil {
			clientVer = string(m[1])
		}
	}
	return clientVer
}

// itPost: /youtubei/v1/<endpoint> 호출. auth=true면 로그인 쿠키를 붙인다(구독·기록 등 개인 목록 전용).
// 유튜브 오류 응답 전문 (진단용)
type itError struct {
	msg  string
	Body string
}

func (e *itError) Error() string { return e.msg }

func itPost(ctx context.Context, endpoint string, body map[string]any, auth bool) (map[string]any, error) {
	return itPostX(ctx, endpoint, body, auth, false)
}

// noEmptyVD: 로그인 요청에 빈 visitorData 칸을 넣지 않음
func itPostX(ctx context.Context, endpoint string, body map[string]any, auth, noEmptyVD bool) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	vd := ""
	if !auth {
		vd = visitor()
	}
	client := map[string]any{
		"visitorData":      vd,
		"clientName":       "WEB",
		"clientVersion":    webClientVersion(),
		"hl":               "ko",
		"gl":               "KR",
		"timeZone":         "Asia/Seoul",
		"utcOffsetMinutes": 540,
	}
	ctxm := map[string]any{"client": client}
	if noEmptyVD {
		if vd == "" {
			delete(client, "visitorData")
		}
	}
	body["context"] = ctxm
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", ytOrigin+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Origin", ytOrigin)
	req.Header.Set("X-Youtube-Client-Name", "1")
	req.Header.Set("X-Youtube-Client-Version", webClientVersion())
	req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
	if auth {
		if !applyAuth(req) {
			return nil, errNotLoggedIn
		}
	} else if vd != "" {
		req.Header.Set("X-Goog-Visitor-Id", vd)
		clientVerMu.Lock()
		if visitorCookie != "" {
			req.Header.Set("Cookie", visitorCookie)
		}
		clientVerMu.Unlock()
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if auth {
		absorbSetCookies(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		msg := ""
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil {
			msg = e.Error.Message
		}
		if auth && (resp.StatusCode == 401 || resp.StatusCode == 403) {
			markAuthBroken()
			return nil, fmt.Errorf("로그인이 만료되었습니다. 다시 로그인해 주세요")
		}
		return nil, &itError{msg: fmt.Sprintf("유튜브 응답 오류 HTTP %d %s", resp.StatusCode, msg), Body: string(data)}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------- JSON 도우미 ----------------

// jget(o, "a", "b", 0, "c") — 경로가 없으면 nil
func jget(o any, path ...any) any {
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
			if !ok {
				return nil
			}
			if k < 0 {
				k = len(a) + k
			}
			if k < 0 || k >= len(a) {
				return nil
			}
			o = a[k]
		}
	}
	return o
}

func jstr(o any, path ...any) string {
	v := jget(o, path...)
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%.0f", t), ".0")
	}
	return ""
}

func jarr(o any, path ...any) []any {
	a, _ := jget(o, path...).([]any)
	return a
}

func jmap(o any, path ...any) map[string]any {
	m, _ := jget(o, path...).(map[string]any)
	return m
}

// 유튜브 텍스트 객체: {simpleText} | {runs:[{text}]} | {content}
func ytText(o any) string {
	m, ok := o.(map[string]any)
	if !ok {
		if s, ok := o.(string); ok {
			return s
		}
		return ""
	}
	if s, ok := m["simpleText"].(string); ok {
		return s
	}
	if s, ok := m["content"].(string); ok {
		return s
	}
	if runs, ok := m["runs"].([]any); ok {
		var sb strings.Builder
		for _, r := range runs {
			sb.WriteString(jstr(r, "text"))
		}
		return sb.String()
	}
	return ""
}

// 썸네일 목록에서 가장 큰 것 (thumbnails[] 또는 sources[])
func bestThumb(o any) string {
	arr := jarr(o, "thumbnails")
	if arr == nil {
		arr = jarr(o, "sources")
	}
	if arr == nil {
		if a, ok := o.([]any); ok {
			arr = a
		}
	}
	// 가장 큰 것: 폭이 같으면 높이가 큰 것 (쇼츠는 405x720 원본과 405x608 잘라 낸 것이 같은 폭으로 옴)
	best, bw, bh := "", -1.0, -1.0
	for _, t := range arr {
		u := jstr(t, "url")
		w, _ := jget(t, "width").(float64)
		h, _ := jget(t, "height").(float64)
		if u != "" && (w > bw || (w == bw && h >= bh)) {
			best, bw, bh = u, w, h
		}
	}
	return fixURL(best)
}

func smallThumb(o any) string {
	arr := jarr(o, "thumbnails")
	if arr == nil {
		arr = jarr(o, "sources")
	}
	if len(arr) == 0 {
		return ""
	}
	return fixURL(jstr(arr[0], "url"))
}

func fixURL(u string) string {
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return u
}

// 아무 깊이에서나 첫 번째 key 값 찾기
func findKey(o any, key string, depth int) any {
	if depth > 30 {
		return nil
	}
	switch t := o.(type) {
	case map[string]any:
		if v, ok := t[key]; ok {
			return v
		}
		for _, v := range t {
			if r := findKey(v, key, depth+1); r != nil {
				return r
			}
		}
	case []any:
		for _, v := range t {
			if r := findKey(v, key, depth+1); r != nil {
				return r
			}
		}
	}
	return nil
}

// 설정 '유튜브 연결 새로 하기': 저장한 방문 정보를 지움 (브라우저의 쿠키 지우기, 로그인 계정은 그대로)
func visitorReset() {
	clientVerMu.Lock()
	visitorData, visitorCookie, visitorAt = "", "", time.Time{}
	os.Remove(filepath.Join(appDir, "visitor.txt"))
	clientVerMu.Unlock()
	logf("visitor: 사용자가 유튜브 연결 새로 하기")
}
