package main

// 폰 앱(안드로이드) 광고 차단 규칙 자동 업데이트 (12-25 사용자: "프로그램을 수정하지 않고도 지속적으로 광고 차단 업데이트")
// 엔진이 하루에 한 번 공개 저장소에서 받아 유튜브 화면용으로 바꿔 두고, 앱은 /api/adblock 으로 받아 씀:
//   · AdGuard 차단 목록 (github.com/AdguardTeam/AdguardFilters)
//   · AdGuard 스크립트 모음 (@adguard/scriptlets 의 scriptlets.corelibs.json, 목록의 스크립트 규칙을 실행하는 코드)
// 아이폰 앱의 변환기(ios-tubedeck/adblock/tdab-convert.js)와 같은 규칙: 유튜브 화면 규칙만, 봇 확인(기기 인증 등) 관련 뺌,
// 그대로 실행하는 JS 규칙(#%# 뒤 코드)·스크립트를 만들어 넣는 규칙은 안 씀. 앱 안 기본 규칙(web/adblock-base.js)은 늘 바탕.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var abLists = []string{
	"https://raw.githubusercontent.com/AdguardTeam/AdguardFilters/master/BaseFilter/sections/specific.txt",
	"https://raw.githubusercontent.com/AdguardTeam/AdguardFilters/master/BaseFilter/sections/general_extensions.txt",
}
var abScriptlets = []string{
	"https://cdn.jsdelivr.net/npm/@adguard/scriptlets@latest/dist/scriptlets.corelibs.json",
	"https://unpkg.com/@adguard/scriptlets@latest/dist/scriptlets.corelibs.json",
}

// 앱 안 기본 주소 차단 (아이폰 AdBlock.rules 와 같음)
var abBaseBlock = []string{
	`^https?://([^/]+\.)?doubleclick\.net[:/]`,
	`^https?://([^/]+\.)?googlesyndication\.com[:/]`,
	`^https?://([^/]+\.)?googleadservices\.com[:/]`,
	`^https?://([^/]+\.)?google\.com/pagead/`,
	`^https?://([^/]+\.)?youtube\.com/pagead/`,
	`^https?://([^/]+\.)?youtube\.com/api/stats/ads`,
	`^https?://([^/]+\.)?youtube\.com/ptracking`,
	`^https?://([^/]+\.)?youtube\.com/get_midroll_`,
	`^https?://([^/]+\.)?youtube\.com/youtubei/v1/player/ad_break`,
}

type abResult struct {
	Script  string         `json:"script"` // 받아 온 규칙 (기본 규칙은 앱이 web/adblock-base.js 로 따로)
	Block   []string       `json:"block"`  // 주소 차단 (정규식)
	At      int64          `json:"at"`
	Version string         `json:"version"`
	Stats   map[string]int `json:"stats"`
}

var (
	abMu  sync.Mutex
	abCur *abResult
)

func abDir() string { d := filepath.Join(appDir, "adblock"); os.MkdirAll(d, 0755); return d }

func abLoad() *abResult {
	abMu.Lock()
	defer abMu.Unlock()
	if abCur != nil {
		return abCur
	}
	var r abResult
	if b, err := os.ReadFile(filepath.Join(abDir(), "result.json")); err == nil && json.Unmarshal(b, &r) == nil {
		abCur = &r
	}
	return abCur
}

// 받기: 바뀐 게 없으면(ETag) 받아 둔 파일
func abFetch(ctx context.Context, urls []string, name string) (string, error) {
	dst := filepath.Join(abDir(), name)
	etagF := dst + ".etag"
	var last error
	for _, u := range urls {
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		if e, err := os.ReadFile(etagF); err == nil && fileExists(dst) {
			req.Header.Set("If-None-Match", strings.TrimSpace(string(e)))
		}
		resp, err := httpc.Do(req)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode == 304 {
			resp.Body.Close()
			b, err := os.ReadFile(dst)
			if err == nil {
				return string(b), nil
			}
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 || err != nil || len(b) == 0 {
			last = err
			if last == nil {
				last = &offErr{resp.Status}
			}
			continue
		}
		os.WriteFile(dst, b, 0644)
		if e := resp.Header.Get("ETag"); e != "" {
			os.WriteFile(etagF, []byte(e), 0644)
		}
		return string(b), nil
	}
	return "", last
}

func abRefresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var lists []string
	for i, u := range abLists {
		if t, err := abFetch(ctx, []string{u}, "list"+string(rune('0'+i))+".txt"); err == nil {
			lists = append(lists, t)
		}
	}
	core, err := abFetch(ctx, abScriptlets, "scriptlets.json")
	if len(lists) == 0 || err != nil {
		logf("광고 차단 규칙 업데이트: 받지 못함 (다음에 다시) %v", err)
		return
	}
	r, err := abConvert(lists, core)
	if err != nil {
		logf("광고 차단 규칙 업데이트: 바꾸기 실패 %v", err)
		return
	}
	r.At = time.Now().Unix()
	b, _ := json.Marshal(r)
	os.WriteFile(filepath.Join(abDir(), "result.json"), b, 0644)
	abMu.Lock()
	abCur = r
	abMu.Unlock()
	logf("광고 차단 규칙 업데이트: 스크립트 %d · 숨김 %d · 주소 %d · 봇 확인 관련 뺌 %d (AdGuard 목록, 스크립트 모음 %s)", r.Stats["scriptlet"], r.Stats["css"], r.Stats["net"], r.Stats["blockedTopic"], r.Version)
}

// 폰·PC 창(WebView2): 켜고 30초 뒤, 그 뒤로 하루마다 (마지막으로 받은 지 20시간이 지났을 때)
func startAdblockUpdater() {
	if !onAndroid && !wvAvailable() {
		return
	}
	go func() {
		time.Sleep(30 * time.Second)
		for {
			if r := abLoad(); r == nil || time.Since(time.Unix(r.At, 0)) > 20*time.Hour {
				abRefresh()
			}
			time.Sleep(6 * time.Hour)
		}
	}()
}

func registerAdblock(mux *http.ServeMux) {
	mux.HandleFunc("/api/adblock", func(w http.ResponseWriter, r *http.Request) {
		out := abResult{Block: append([]string{}, abBaseBlock...)}
		if c := abLoad(); c != nil {
			out.Script, out.At, out.Version, out.Stats = c.Script, c.At, c.Version, c.Stats
			out.Block = append(out.Block, c.Block...)
		}
		writeJSON(w, out)
	})
}

// ---------- 변환 (tdab-convert.js 와 같은 규칙) ----------

var abTargets = []string{"www.youtube.com", "m.youtube.com", "youtube.com", "www.youtube-nocookie.com", "youtube-nocookie.com"}
var abBlockedTopic = regexp.MustCompile(`(?i)attestation|botguard|potoken|po_token|serializedThirdPartyEmbedConfig|clientScreen|userAgent|visitorData|integrity`)
var abUboAlias = map[string]string{"trusted-rpfr": "trusted-replace-fetch-response", "trusted-rpxr": "trusted-replace-xhr-response", "rpnt": "trusted-replace-node-text", "trusted-rpnt": "trusted-replace-node-text", "rmnt": "remove-node-text"}
var abBadSel = regexp.MustCompile(`:(has-text|contains|matches-css|matches-attr|matches-path|matches-property|xpath|upward|remove|style|min-text-length|watch-attr|others|-abp-|if|if-not|nth-ancestor)\b`)

func abDomMatch(d, h string) bool {
	if strings.HasSuffix(d, ".*") {
		b := d[:len(d)-1]
		return strings.HasPrefix(h, b) || strings.Contains(h, "."+b)
	}
	return h == d || strings.HasSuffix(h, "."+d)
}

func abForUs(domains []string) bool {
	for _, h := range abTargets {
		hit, neg := false, false
		for _, d := range domains {
			if strings.HasPrefix(d, "~") {
				if abDomMatch(d[1:], h) {
					neg = true
				}
			} else if abDomMatch(d, h) {
				hit = true
			}
		}
		if hit && !neg {
			return true
		}
	}
	return false
}

func abSplitDomains(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// AdGuard: 'a', 'b' · uBO: a, b
func abParseArgs(s string) []string {
	var out []string
	r := []rune(s)
	i, n := 0, len(r)
	for i < n {
		for i < n && (r[i] == ' ' || r[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		q := r[i]
		var v strings.Builder
		if q == '\'' || q == '"' || q == '`' {
			i++
			for i < n && r[i] != q {
				if r[i] == '\\' && i+1 < n && r[i+1] == q {
					v.WriteRune(q)
					i += 2
					continue
				}
				v.WriteRune(r[i])
				i++
			}
			i++
			for i < n && r[i] != ',' {
				i++
			}
			i++
			out = append(out, v.String())
		} else {
			for i < n && r[i] != ',' {
				if r[i] == '\\' && i+1 < n && r[i+1] == ',' {
					v.WriteRune(',')
					i += 2
					continue
				}
				v.WriteRune(r[i])
				i++
			}
			i++
			out = append(out, strings.TrimSpace(v.String()))
		}
	}
	return out
}

func abInner(s, open string) (string, bool) {
	a := strings.Index(s, open)
	b := strings.LastIndex(s, ")")
	if a < 0 || b <= a {
		return "", false
	}
	return s[a+len(open) : b], true
}

var abNetTypes = map[string]bool{"script": true, "xmlhttprequest": true, "xhr": true, "image": true, "media": true, "ping": true, "fetch": true, "other": true}
var abHostRe = regexp.MustCompile(`(?i)^[a-z0-9.\-]+([/^*][\x21-\x7e]*)?$`)
var abMineRe = regexp.MustCompile(`(^|\.)(youtube|youtube-nocookie|googlevideo|doubleclick|googlesyndication|googleadservices)\.(com|net)$`)

func abNetRule(line string) string {
	if strings.HasPrefix(line, "@@") {
		return ""
	}
	pat, opt := line, ""
	if di := strings.LastIndex(line, "$"); di >= 0 {
		pat, opt = line[:di], line[di+1:]
	}
	if !strings.HasPrefix(pat, "||") {
		return ""
	}
	host := pat[2:]
	var dom []string
	if opt != "" {
		for _, o := range strings.Split(opt, ",") {
			o = strings.TrimSpace(o)
			k := strings.TrimPrefix(o, "~")
			switch {
			case strings.HasPrefix(k, "domain="):
				for _, d := range strings.Split(k[7:], "|") {
					if d != "" {
						dom = append(dom, d)
					}
				}
			case abNetTypes[k], k == "third-party", k == "3p", k == "first-party", k == "1p", k == "important":
			default:
				return "" // redirect·removeparam·jsonprune 같은 건 못 바꿈
			}
		}
	}
	hostOnly := regexp.MustCompile(`[/^*]`).Split(host, 2)[0]
	if len(dom) > 0 {
		if !abForUs(dom) {
			return ""
		}
	} else if !abMineRe.MatchString(hostOnly) {
		return ""
	}
	if !abHostRe.MatchString(host) {
		return ""
	}
	var b strings.Builder
	for _, c := range host {
		switch {
		case c == '*':
			b.WriteString(".*")
		case c == '^':
			b.WriteString("[/:?=&]")
		case strings.ContainsRune(`.+?${}()|[]\/`, c):
			b.WriteRune('\\')
			b.WriteRune(c)
		default:
			b.WriteRune(c)
		}
	}
	body := regexp.MustCompile(`(\[/:\?=&\])+$`).ReplaceAllString(b.String(), "")
	return `^https?://([^/]*\.)?` + body
}

type abRule struct {
	D []string `json:"d"`
	N string   `json:"n"`
	A []string `json:"a"`
}
type abCSS struct {
	D []string `json:"d"`
	S string   `json:"s"`
}

func abConvert(texts []string, corelibs string) (*abResult, error) {
	var lib struct {
		Version    string `json:"version"`
		Scriptlets []struct {
			Names     []string `json:"names"`
			Scriptlet string   `json:"scriptlet"`
		} `json:"scriptlets"`
	}
	if err := json.Unmarshal([]byte(corelibs), &lib); err != nil {
		return nil, err
	}
	byName, canon := map[string]string{}, map[string]string{}
	for _, s := range lib.Scriptlets {
		for _, n := range s.Names {
			byName[n], canon[n] = s.Scriptlet, s.Names[0]
		}
	}
	find := func(n string) string {
		if a, ok := abUboAlias[n]; ok {
			n = a
		}
		for _, c := range []string{n, n + ".js", "ubo-" + n, "ubo-" + n + ".js"} {
			if _, ok := byName[c]; ok {
				return canon[c]
			}
		}
		return ""
	}
	st := map[string]int{}
	var R, X []abRule
	var C []abCSS
	cx := map[string]bool{}
	var N []string
	seenN := map[string]bool{}
	for _, text := range texts {
		for _, raw := range strings.Split(text, "\n") {
			line := strings.TrimSpace(raw)
			if line == "" || line[0] == '!' || line[0] == '[' || line[0] == '#' || !strings.Contains(strings.ToLower(line), "youtube") {
				continue
			}
			if abBlockedTopic.MatchString(line) {
				st["blockedTopic"]++
				continue
			}
			sep, exc, open := -1, false, ""
			for _, m := range []struct {
				s, open string
				exc     bool
			}{{"#%#//scriptlet(", "//scriptlet(", false}, {"#@%#//scriptlet(", "//scriptlet(", true}, {"##+js(", "+js(", false}, {"#@#+js(", "+js(", true}} {
				if i := strings.Index(line, m.s); i > 0 {
					sep, exc, open = i, m.exc, m.open
					break
				}
			}
			if sep > 0 {
				doms := abSplitDomains(line[:sep])
				if !abForUs(doms) {
					continue
				}
				body, ok := abInner(line[sep:], open)
				if !ok {
					st["skipped"]++
					continue
				}
				a := abParseArgs(body)
				if len(a) == 0 || a[0] == "" {
					continue
				}
				name := a[0]
				a = a[1:]
				cn := find(name)
				if cn == "" {
					st["unknown"]++
					continue
				}
				if strings.Contains(cn, "create-element") && len(a) > 1 && strings.EqualFold(a[1], "script") {
					st["skipped"]++
					continue
				}
				r := abRule{D: doms, N: cn, A: a}
				if r.A == nil {
					r.A = []string{}
				}
				if exc {
					X = append(X, r)
				} else {
					R = append(R, r)
					st["scriptlet"]++
				}
				continue
			}
			if strings.Contains(line, "#%#") || strings.Contains(line, "#@%#") {
				st["skipped"]++
				continue
			}
			cs := strings.Index(line, "#@#")
			cexc := cs > 0
			if !cexc {
				cs = strings.Index(line, "##")
			}
			if cs > 0 {
				sel := line[cs+2:]
				if cexc {
					sel = line[cs+3:]
				}
				cd := abSplitDomains(line[:cs])
				if len(cd) == 0 || !abForUs(cd) || strings.HasPrefix(sel, "^") || strings.HasPrefix(sel, "+") || abBadSel.MatchString(sel) {
					st["skipped"]++
					continue
				}
				if cexc {
					cx[sel] = true
				} else {
					C = append(C, abCSS{D: cd, S: sel})
					st["css"]++
				}
				continue
			}
			if strings.Contains(line, "#$#") || strings.Contains(line, "#?#") || strings.Contains(line, "$$") {
				st["skipped"]++
				continue
			}
			if n := abNetRule(line); n != "" {
				if _, err := regexp.Compile(n); err == nil && !seenN[n] {
					seenN[n] = true
					N = append(N, n)
					st["net"]++
				}
			} else {
				st["skipped"]++
			}
		}
	}
	// 예외
	var R2 []abRule
	for _, r := range R {
		drop := false
		for _, x := range X {
			if x.N == r.N && (len(x.A) == 0 || strings.Join(x.A, "\x00") == strings.Join(r.A, "\x00")) && abForUs(x.D) {
				drop = true
				break
			}
		}
		if !drop {
			R2 = append(R2, r)
		}
	}
	var C2 []abCSS
	for _, c := range C {
		if !cx[c.S] {
			C2 = append(C2, c)
		}
	}
	used := map[string]bool{}
	for _, r := range R2 {
		used[r.N] = true
	}
	names := make([]string, 0, len(used))
	for k := range used {
		names = append(names, k)
	}
	sort.Strings(names)
	var fns []string
	for _, k := range names {
		kb, _ := json.Marshal(k)
		fns = append(fns, string(kb)+":"+byName[k])
	}
	if R2 == nil {
		R2 = []abRule{}
	}
	if C2 == nil {
		C2 = []abCSS{}
	}
	rb, _ := json.Marshal(R2)
	cb, _ := json.Marshal(C2)
	script := "(function(){\n" +
		`var h=location.hostname; if(!/(^|\.)youtube(-nocookie)?\.com$/.test(h) || window.__tdABr) return; window.__tdABr=1;` + "\n" +
		`function dm(d){ if(d.slice(-2)===".*"){var b=d.slice(0,-1); return h.indexOf(b)===0||h.indexOf("."+b)>=0;} return h===d||h.slice(-d.length-1)==="."+d; }` + "\n" +
		`function ok(ds){ var inc=false; for(var i=0;i<ds.length;i++){ var d=ds[i]; if(d.charAt(0)==="~"){ if(dm(d.slice(1))) return false; } else if(dm(d)) inc=true; } return inc; }` + "\n" +
		"var F={\n" + strings.Join(fns, ",\n") + "\n};\n" +
		"var R=" + string(rb) + ";\n" +
		"var C=" + string(cb) + ";\n" +
		`R.forEach(function(r,i){ if(!ok(r.d)||!F[r.n]) return; try{ F[r.n]({name:r.n,args:r.a,engine:"corelibs",verbose:false,uniqueId:"tdab"+i,domainName:h}, r.a); }catch(e){} });` + "\n" +
		`var css=C.filter(function(c){return ok(c.d);}).map(function(c){return c.s+"{display:none!important}";}).join("\n");` + "\n" +
		`if(css){ var add=function(){ var s=document.createElement("style"); s.textContent=css; (document.head||document.documentElement).appendChild(s); }; if(document.documentElement) add(); else document.addEventListener("DOMContentLoaded",add); }` + "\n" +
		"})();"
	if N == nil {
		N = []string{}
	}
	return &abResult{Script: script, Block: N, Version: lib.Version, Stats: st}, nil
}
