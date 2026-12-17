package main

// TubeDeck·MineMusic 화면 조작 (MCP 전용 통로 /api/mcp/ui/…, 폰 리모컨과 별개)
//  - app_window: 창 열기·앞으로·내리기·전체 화면·미니 플레이어·미니 닫기·프로그램 끝내기
//  - app_ui: 지금 화면의 버튼·메뉴·입력칸 읽기(snapshot)와 누르기·오른쪽 클릭·두 번 누르기·올리기·입력·키·스크롤 (마우스로 하는 거의 모든 것)
//  - td_control·mm_control·td_status·mm_status 등은 화면 안 플레이어 기능을 직접 부름

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type uiErr struct{ msg string }

func (e *uiErr) Error() string { return e.msg }

var errNoWindow = errors.New("창이 열려 있지 않습니다")

// 화면에 동작을 보내고 결과를 받음. open=true 면 창이 없을 때 열고 기다림.
func uiCall(x *app, role, op string, args any, open bool, timeout time.Duration) (map[string]any, error) {
	if !open && (x.up() == "") {
		return nil, fmt.Errorf("%s 이(가) 켜져 있지 않습니다: %w", x.Name, errNoWindow)
	}
	body := map[string]any{"role": role, "op": op, "args": args, "open": open, "timeout": timeout.Seconds()}
	b, _, err := x.do("POST", "/api/mcp/ui/call", body, timeout+40*time.Second)
	if err != nil {
		var he *httpErr
		if errors.As(err, &he) && he.Code == 409 {
			return nil, fmt.Errorf("%s %w", x.Name, errNoWindow)
		}
		if errors.As(err, &he) && he.Code == 404 {
			return nil, fmt.Errorf("%s 이(가) 옛 판입니다 (MineMedia 를 새로 설치하세요)", x.Name)
		}
		return nil, err
	}
	var r struct {
		Result map[string]any `json:"result"`
		Error  *string        `json:"error"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Error != nil && *r.Error != "" {
		return nil, &uiErr{*r.Error}
	}
	if r.Result == nil {
		r.Result = map[string]any{}
	}
	return r.Result, nil
}

func appByName(s string) (*app, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "tubedeck", "td", "유튜브", "튜브덱":
		return appTD, nil
	case "minemusic", "mm", "music", "음악", "마인뮤직":
		return appMM, nil
	}
	return nil, errors.New("app 은 tubedeck 또는 minemusic")
}

// 미니 창만 열려 있으면 그쪽으로 (TubeDeck 미니 창도 플레이어가 있음)
func uiRole(x *app) string {
	if x == appTD && x.up() != "" && !x.uiOpen() {
		if _, err := uiCall(x, "mini", "ping", nil, false, 3*time.Second); err == nil {
			return "mini"
		}
	}
	return "main"
}

func init() {
	pApp := prop{Name: "app", Type: "string", Enum: []string{"tubedeck", "minemusic"}}

	reg(&tool{Name: "app_window", Title: "TubeDeck·MineMusic 창·프로그램",
		Desc: "창 다루기. action: open(창 열기/앞으로) · minimize(작업 표시줄로 내리기, MineMusic 은 미니 플레이어만 남김) · mini(미니 플레이어/항상 위 미니 창으로) · mini_close(미니 닫기) · " +
			"fullscreen(TubeDeck 창 전체 화면 켜기/끄기) · quit(프로그램 끝내기: 재생이 멈춤).",
		Props:    []prop{pApp, {Name: "action", Type: "string", Enum: []string{"open", "minimize", "mini", "mini_close", "fullscreen", "quit"}}},
		Required: []string{"app", "action"},
		run: func(a argMap) ([]any, error) {
			x, err := appByName(a.str("app"))
			if err != nil {
				return nil, err
			}
			act := a.str("action")
			switch act {
			case "quit":
				if x.up() == "" {
					return ok(x.Name + " 은(는) 이미 꺼져 있습니다")
				}
				x.mu.Lock()
				x.usedAt = time.Time{} // 다시 붙잡지 않게
				x.mu.Unlock()
				if _, _, err := x.do("POST", "/api/quit", nil, 10*time.Second); err != nil {
					return nil, err
				}
				for i := 0; i < 20 && x.up() != ""; i++ {
					time.Sleep(250 * time.Millisecond)
				}
				if x.up() != "" {
					return ok(x.Name + " 에 끝내라고 했지만 아직 켜져 있습니다 (오프라인 저장 중이면 계속할지 창에서 물을 수 있음)")
				}
				return ok(x.Name + " 을(를) 끝냈습니다")
			case "mini":
				if x == appTD {
					if _, err := uiCall(x, "main", "player", map[string]any{"action": "mini"}, false, 10*time.Second); err != nil {
						return nil, fmt.Errorf("미니 창은 영상을 보는 중에만 열 수 있습니다: %v", err)
					}
					return ok("TubeDeck 을 항상 위 미니 창으로 옮겼습니다")
				}
			case "open":
				act = "show"
			}
			var r map[string]any
			if err := x.postJSON("/api/mcp/win?act="+act, nil, &r); err != nil {
				return nil, err
			}
			return ok(r)
		}})

	reg(&tool{Name: "app_ui", Title: "TubeDeck·MineMusic 화면 직접 조작",
		Desc: "마우스·키보드로 하는 거의 모든 동작. 먼저 op=snapshot 으로 지금 화면의 버튼·메뉴·입력칸 목록(번호 id·이름·상태)을 읽고, " +
			"click(누르기)·context(오른쪽 클릭 메뉴)·dblclick·hover(마우스 올리기)·input(입력칸에 value, enter=true 면 Enter)·key(key: space·Escape·ArrowRight·f·m…, ctrl/shift/alt)·scroll(dy 또는 to=top|bottom)·back(뒤로) 를 함. " +
			"대상은 id(snapshot 번호) 또는 text(버튼 이름 일부). 막대(재생 위치·볼륨)는 click 에 at=0~1 로 위치. 메뉴가 열리면 다시 snapshot. " +
			"재생 조작은 td_control·mm_control 이 더 확실함. 유튜브 계정에 쓰는 버튼(좋아요·구독·댓글)과 설정의 계정·폰 연결·자동 실행은 누르지 말 것.",
		Props: []prop{pApp, {Name: "op", Type: "string", Enum: []string{"snapshot", "click", "context", "dblclick", "hover", "input", "key", "scroll", "back"}},
			{Name: "window", Type: "string", Enum: []string{"main", "mini"}, Desc: "기본 main (MineMusic 미니 플레이어·TubeDeck 미니 창은 mini)"},
			{Name: "id", Type: "integer", Desc: "snapshot 번호"}, {Name: "text", Type: "string", Desc: "버튼 이름 (id 대신)"},
			{Name: "value", Type: "string", Desc: "input 값"}, {Name: "enter", Type: "boolean"},
			{Name: "at", Type: "number", Desc: "누를 가로 위치 0~1 (막대)"}, {Name: "y", Type: "number", Desc: "세로 위치 0~1"},
			{Name: "key", Type: "string"}, {Name: "ctrl", Type: "boolean"}, {Name: "shift", Type: "boolean"}, {Name: "alt", Type: "boolean"},
			{Name: "dy", Type: "number", Desc: "scroll 픽셀 (+아래)"}, {Name: "to", Type: "string", Enum: []string{"top", "bottom"}},
			{Name: "filter", Type: "string", Desc: "snapshot: 이 글자가 든 것만"}, {Name: "all", Type: "boolean", Desc: "snapshot: 화면 밖(스크롤해야 보이는 것)도"}},
		Required: []string{"app", "op"},
		run: func(a argMap) ([]any, error) {
			x, err := appByName(a.str("app"))
			if err != nil {
				return nil, err
			}
			role := a.str("window")
			if role == "" {
				role = "main"
			}
			args := map[string]any{}
			for _, k := range []string{"text", "value", "key", "to", "filter"} {
				if v := a.str(k); v != "" {
					args[k] = v
				}
			}
			for _, k := range []string{"id", "at", "y", "dy"} {
				if a.has(k) {
					args[k] = a.num(k, 0)
				}
			}
			for _, k := range []string{"enter", "ctrl", "shift", "alt", "all"} {
				if a.bool(k) {
					args[k] = true
				}
			}
			op := a.str("op")
			r, err := uiCall(x, role, op, args, false, 15*time.Second)
			if err != nil {
				return nil, err
			}
			if op != "snapshot" { // 누른 뒤 바뀐 화면을 바로 알 수 있게 짧게
				time.Sleep(450 * time.Millisecond)
				if s, err := uiCall(x, role, "snapshot", map[string]any{"limit": 80}, false, 10*time.Second); err == nil {
					r["after"] = compactSnap(s)
				}
			}
			return ok(r)
		}})

	reg(&tool{Name: "td_deck", Title: "TubeDeck 멀티뷰 조작",
		Desc: "멀티뷰(여러 영상 동시 보기). action: state · play(모두) · pause(모두) · tog(i 칸 재생/멈춤) · snd(i 칸 소리) · big(i 칸 크게) · del(i 칸 빼기) · clear · mix(m: focus|mix|mute 소리 방식) · lay(l: 배치) · crop(on) · mv(i, d: ±1 자리 옮기기) · add(video: 영상 넣기). i 는 0부터.",
		Props: []prop{{Name: "action", Type: "string", Enum: []string{"state", "play", "pause", "tog", "snd", "big", "del", "clear", "mix", "lay", "crop", "mv", "add"}},
			{Name: "i", Type: "integer"}, {Name: "m", Type: "string"}, {Name: "l", Type: "string"}, {Name: "on", Type: "boolean"}, {Name: "d", Type: "integer"}, {Name: "video", Type: "string", Desc: "add: 영상 ID·주소"}, pNightOK},
		Required: []string{"action"},
		run: func(a argMap) ([]any, error) {
			args := map[string]any{"action": a.str("action")}
			for _, k := range []string{"i", "d"} {
				if a.has(k) {
					args[k] = a.int(k, 0)
				}
			}
			for _, k := range []string{"m", "l"} {
				if v := a.str(k); v != "" {
					args[k] = v
				}
			}
			if a.has("on") {
				args["on"] = a.bool("on")
			}
			if v := a.str("video"); v != "" {
				m, err := tdVideoObj(map[string]any{"id": v})
				if err != nil {
					return nil, err
				}
				args["item"] = m
			}
			if act := a.str("action"); act == "play" || act == "add" {
				if err := nightCheck(a, "영상을"); err != nil {
					return nil, err
				}
			}
			r, err := uiCall(appTD, "main", "deck", args, true, 15*time.Second)
			if err != nil {
				return nil, err
			}
			return ok(r)
		}})
}

// snapshot 을 짧게 (누른 뒤 보여 줄 때)
func compactSnap(s map[string]any) map[string]any {
	out := pick(s, "where", "title", "toasts", "media")
	var items []string
	for _, it := range mlist(s, "items") {
		line := fmt.Sprintf("%v:%s", it["id"], mstr(it, "label"))
		if st := mstr(it, "state"); st != "" {
			line += "[" + st + "]"
		}
		items = append(items, line)
	}
	out["items"] = strings.Join(items, " | ")
	return out
}

// 재생 세부 조작 (화면 안 플레이어 기능을 직접)
func playerControl(x *app, a argMap) ([]any, error) {
	act := a.str("action")
	args := map[string]any{"action": act}
	if v, okV := a.m["value"]; okV && v != nil {
		switch t := v.(type) {
		case string:
			if n, okN := parseTime(t); okN && (act == "seek" || act == "seek_by" || act == "volume" || act == "speed" || act == "sleep" || act == "jump" || act == "remove") {
				if strings.HasPrefix(strings.TrimSpace(t), "-") {
					n2, _ := parseTime(strings.TrimPrefix(strings.TrimSpace(t), "-"))
					n = -n2
				}
				args["value"] = n
			} else {
				args["value"] = strings.TrimSuffix(t, "%")
			}
		default:
			args["value"] = v
		}
	}
	if s, okS := a.m["song"].(map[string]any); okS {
		fs, err := fullSong(s)
		if err != nil {
			return nil, err
		}
		args["song"] = fs
	}
	switch act {
	case "play", "toggle", "next", "prev", "jump", "station", "similar":
		if err := nightCheck(a, "소리를"); err != nil {
			return nil, err
		}
	}
	role := "main"
	if x == appTD {
		role = uiRole(x)
	}
	r, err := uiCall(x, role, "player", args, false, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return ok(fmtPlayerState(r))
}

func fmtPlayerState(r map[string]any) map[string]any {
	if t, okT := r["t"].(float64); okT {
		r["position"] = fmtTime(t)
		delete(r, "t")
	}
	if d, okD := r["d"].(float64); okD && d > 0 {
		r["duration"] = fmtTime(d)
	}
	delete(r, "d")
	return r
}
