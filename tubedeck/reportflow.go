package main

// 댓글 신고 (YouTube의 새 여러 단계 신고 창 = abuse_report_flow)
// 1) get_panel 로 첫 화면(사유 고르기)과 '상태'를 받음
// 2) 사용자가 사유를 고르면 상태에 reasonKey 등을 넣고 /youtubei/v1/flow 로 보냄 → 다음 화면(자세히 쓰기 등)
// 3) 마지막 화면(접수 완료)이 나올 때까지 반복. 모든 단계는 사용자가 버튼을 눌렀을 때만 보냄.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

type rfSession struct {
	state    map[string]any // flowStateEntity (key, abuseReportFlowState, currentStepId, stepIdStack …)
	key      string
	flowID   string
	targetID string
	reasons  map[string]any // 사유 key → 그 사유의 command
	nav      any            // 아래 버튼이 실행할 command (상태에 없을 때 대신)
	kind     string
	t        time.Time
}

var (
	rfMu   sync.Mutex
	rfSess = map[string]*rfSession{}
)

type rfPage struct {
	Sid      string     `json:"sid"`
	Kind     string     `json:"kind"` // reasons | details | done | signin | url | unknown
	Header   string     `json:"header"`
	Body     string     `json:"body"`
	Reasons  []rfReason `json:"reasons,omitempty"`
	Input    string     `json:"input,omitempty"`
	MaxChars int        `json:"maxChars,omitempty"`
	Button   string     `json:"button,omitempty"`
	Cancel   string     `json:"cancel,omitempty"`
	Steps    []string   `json:"steps,omitempty"`
	Extra    []string   `json:"extra,omitempty"`
	URL      string     `json:"url,omitempty"`
	Selected string     `json:"selected,omitempty"`
}

type rfReason struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

func rfText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if s := ytText(v); s != "" {
		return s
	}
	return jstr(v, "content")
}

func rfNewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// 응답 안의 모든 key 객체를 순서대로 모음
func rfCollect(o any, key string, out *[]map[string]any, d int) {
	if d > 60 {
		return
	}
	switch t := o.(type) {
	case map[string]any:
		for _, k := range sortedKeys(t) {
			v := t[k]
			if k == key {
				if m, ok := v.(map[string]any); ok {
					*out = append(*out, m)
				}
			}
			rfCollect(v, key, out, d+1)
		}
	case []any:
		for _, v := range t {
			rfCollect(v, key, out, d+1)
		}
	}
}

// 응답을 읽어 세션 상태를 갱신하고 보여 줄 화면을 만듦
func rfParse(j map[string]any, s *rfSession) rfPage {
	// 상태(엔티티) 갱신
	var ents []map[string]any
	rfCollect(j, "flowStateEntity", &ents, 0)
	for _, e := range ents {
		k, _ := e["key"].(string)
		if k == "" {
			continue
		}
		if s.key == "" || k == s.key {
			s.state, s.key = e, k
		}
	}
	var roots []map[string]any
	rfCollect(j, "flowRootRenderer", &roots, 0)
	for _, r := range roots {
		if v := jstr(r, "targetId"); v != "" {
			s.targetID = v
		}
		if v := jstr(r, "flowStateEntityKey"); v != "" && s.key == "" {
			s.key = v
		}
	}
	var steps []map[string]any
	rfCollect(j, "flowStepRenderer", &steps, 0)
	if len(steps) == 0 {
		return rfPage{Kind: "unknown"}
	}
	step := steps[len(steps)-1]
	if cur := jstr(s.state, "currentStepId"); cur != "" {
		for _, st := range steps {
			if jstr(st, "stepId") == cur {
				step = st
			}
		}
	}
	p := rfPage{Kind: "unknown"}
	content := jmap(step, "content")
	if bb := jmap(step, "bottomBar", "reportFormBottomBarViewModel"); bb != nil {
		p.Button = rfText(jget(bb, "navButton", "buttonViewModel", "title"))
		p.Cancel = rfText(jget(bb, "cancelButton", "buttonViewModel", "title"))
		if c := jget(bb, "navButton", "buttonViewModel", "onTap"); c != nil {
			s.nav = c
		}
	}
	if v := jmap(content, "reportFormReasonSelectPageViewModel"); v != nil {
		p.Kind = "reasons"
		p.Header, p.Body = rfText(v["pageHeader"]), rfText(v["bodyText"])
		s.reasons = map[string]any{}
		for _, rb := range jarr(v, "radioButtonGroup", "radioButtonGroupViewModel", "radioButtons") {
			it := jmap(rb, "radioButtonItemViewModel")
			k := jstr(it, "key")
			if k == "" {
				continue
			}
			s.reasons[k] = it["command"]
			p.Reasons = append(p.Reasons, rfReason{k, rfText(it["text"])})
		}
		p.Selected = jstr(s.state, "abuseReportFlowState", "reasonKey")
	} else if v := jmap(content, "reportFormDetailsPageViewModel"); v != nil {
		p.Kind = "details"
		p.Header, p.Body = rfText(v["detailsPageHeader"]), rfText(v["bodyText"])
		ib := jmap(v, "inputBox", "inputBoxViewModel")
		p.Input = rfText(ib["placeholderText"])
		p.MaxChars = 500
		if n, ok := ib["maxChars"].(float64); ok && n > 0 {
			p.MaxChars = int(n)
		}
	} else if v := jmap(content, "reportFormConfirmationPageViewModel"); v != nil {
		p.Kind = "done"
		p.Header, p.Body = rfText(v["confirmationHeader"]), rfText(v["confirmationText"])
		for _, ns := range jarr(v, "nextSteps") {
			if t := rfText(jget(ns, "text")); t != "" {
				p.Steps = append(p.Steps, t)
			}
		}
		for _, k := range []string{"lawEnforcementText", "legalReportText"} {
			if t := rfText(v[k]); t != "" {
				p.Extra = append(p.Extra, t)
			}
		}
	} else if v := jmap(content, "reportFormSignInPageViewModel"); v != nil {
		p.Kind = "signin"
		p.Header, p.Body = rfText(v["header"]), rfText(v["text"])
	}
	s.kind = p.Kind
	return p
}

// command 에서 getFlowCommand 또는 열 주소를 꺼냄
func rfCmd(c any) (gf map[string]any, url string) {
	if c == nil {
		return nil, ""
	}
	if m, ok := findKey(c, "getFlowCommand", 0).(map[string]any); ok {
		return m, ""
	}
	if u := jstr(findKey(c, "urlEndpoint", 0), "url"); u != "" {
		return nil, u
	}
	return nil, ""
}

func registerReportFlow(mux *http.ServeMux) {
	fail := func(w http.ResponseWriter, err error) {
		code := 502
		if errors.Is(err, errNotLoggedIn) {
			code = 401
		}
		writeErr(w, code, err)
	}
	// 첫 화면: 신고 사유 목록
	mux.HandleFunc("/api/act/comment/rflow/start", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Params string }
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Params == "" {
			http.Error(w, "bad", 400)
			return
		}
		if !loggedIn() {
			writeErr(w, 401, errNotLoggedIn)
			return
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		body := map[string]any{"panelId": "PAabuse_report", "params": b.Params}
		j, err := itPost(ctx, "get_panel", body, true)
		if err != nil {
			fail(w, err)
			return
		}
		s := &rfSession{flowID: "abuse_report_flow", targetID: "abuse_report_flow", t: time.Now()}
		p := rfParse(j, s)
		if p.Kind == "unknown" {
			writeErr(w, 502, errors.New("YouTube가 보낸 신고 창을 읽지 못했어요"))
			return
		}
		rfMu.Lock()
		for k, v := range rfSess {
			if time.Since(v.t) > 30*time.Minute {
				delete(rfSess, k)
			}
		}
		p.Sid = rfNewID()
		rfSess[p.Sid] = s
		rfMu.Unlock()
		writeJSON(w, p)
	})
	// 다음 단계: 고른 사유 또는 적은 내용을 넣어 보냄
	mux.HandleFunc("/api/act/comment/rflow/next", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Sid, Reason, Comments string }
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil || b.Sid == "" {
			http.Error(w, "bad", 400)
			return
		}
		rfMu.Lock()
		s := rfSess[b.Sid]
		rfMu.Unlock()
		if s == nil {
			writeErr(w, 410, errors.New("신고 창이 오래되어 닫혔어요. 다시 신고를 눌러 주세요"))
			return
		}
		if !loggedIn() {
			writeErr(w, 401, errNotLoggedIn)
			return
		}
		if s.state == nil {
			s.state = map[string]any{"key": s.key}
		}
		ars := map[string]any{}
		for k, v := range jmap(s.state, "abuseReportFlowState") {
			ars[k] = v
		}
		var cmd any
		switch s.kind {
		case "reasons":
			c, ok := s.reasons[b.Reason]
			if !ok {
				http.Error(w, "사유를 골라 주세요", 400)
				return
			}
			ars["reasonKey"] = b.Reason
			ars["navigationEnabled"] = true
			ars["isReportFormDirty"] = true
			ars["navigationCommand"] = c
			cmd = c
		case "details":
			ars["userComments"] = b.Comments
			ars["navigationEnabled"] = true
			ars["isReportFormDirty"] = true
			s.state["flowFormState"] = map[string]any{"isValid": true}
			cmd = ars["navigationCommand"]
			if g, _ := rfCmd(s.nav); g != nil {
				cmd = s.nav
			}
		default:
			cmd = ars["navigationCommand"]
			if cmd == nil {
				cmd = s.nav
			}
		}
		s.state["abuseReportFlowState"] = ars
		gf, url := rfCmd(cmd)
		if gf == nil {
			if url != "" {
				writeJSON(w, rfPage{Sid: b.Sid, Kind: "url", URL: url})
				return
			}
			writeErr(w, 502, errors.New("다음 단계로 가는 방법을 찾지 못했어요"))
			return
		}
		body := map[string]any{}
		for _, k := range []string{"flowId", "targetId", "continuation"} {
			if v := jstr(gf, k); v != "" {
				body[k] = v
			}
		}
		if body["flowId"] == nil {
			body["flowId"] = s.flowID
		}
		if body["targetId"] == nil {
			body["targetId"] = s.targetID
		}
		key := jstr(gf, "flowStateEntityKey")
		if key == "" {
			key = s.key
		}
		body["flowState"] = s.state
		body["flowStateEntityKey"] = key
		ctx, cancel := reqCtx(r)
		defer cancel()
		j, err := itPost(ctx, "flow", body, true)
		if err != nil {
			fail(w, err)
			return
		}
		prev := s.kind
		p := rfParse(j, s)
		s.t = time.Now()
		if p.Kind == "unknown" {
			s.kind = prev
			writeErr(w, 502, errors.New("YouTube 답을 읽지 못했어요"))
			return
		}
		p.Sid = b.Sid
		if p.Kind == "done" {
			rfMu.Lock()
			delete(rfSess, b.Sid)
			rfMu.Unlock()
		}
		writeJSON(w, p)
	})
}
