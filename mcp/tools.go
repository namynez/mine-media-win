package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---- 도구 정의 ----

type tool struct {
	Name        string
	Title       string
	Desc        string
	Props       []prop
	Required    []string
	ReadOnly    bool
	Destructive bool
	run         func(a argMap) ([]any, error)
}

type prop struct {
	Name  string
	Type  string // string|integer|number|boolean|array|object
	Desc  string
	Enum  []string
	Items map[string]any // array 의 항목 모양
	Extra map[string]any
}

var tools []*tool

func reg(t *tool) { tools = append(tools, t) }

func toolByName(n string) *tool {
	for _, t := range tools {
		if t.Name == n {
			return t
		}
	}
	return nil
}

func toolList() []any {
	var out []any
	for _, t := range tools {
		props := map[string]any{}
		for _, p := range t.Props {
			m := map[string]any{"type": p.Type}
			if p.Desc != "" {
				m["description"] = p.Desc
			}
			if len(p.Enum) > 0 {
				m["enum"] = p.Enum
			}
			if p.Items != nil {
				m["items"] = p.Items
			} else if p.Type == "array" {
				m["items"] = map[string]any{"type": "string"}
			}
			for k, v := range p.Extra {
				m[k] = v
			}
			props[p.Name] = m
		}
		schema := map[string]any{"type": "object", "properties": props}
		if len(t.Required) > 0 {
			schema["required"] = t.Required
		}
		ann := map[string]any{"readOnlyHint": t.ReadOnly, "openWorldHint": false}
		if !t.ReadOnly {
			ann["destructiveHint"] = t.Destructive
		}
		if t.Title != "" {
			ann["title"] = t.Title
		}
		d := map[string]any{"name": t.Name, "description": t.Desc, "inputSchema": schema, "annotations": ann}
		if longTools[t.Name] && protoVer >= "2025-11-25" {
			d["execution"] = map[string]any{"taskSupport": "optional"} // 오래 걸리면 작업으로 (끝나면 알림)
		}
		if t.Title != "" {
			d["title"] = t.Title
		}
		out = append(out, d)
	}
	return out
}

// ---- 인자 ----

type argMap struct{ m map[string]any }

func (a argMap) has(k string) bool { _, ok := a.m[k]; return ok && a.m[k] != nil }

func (a argMap) str(k string) string {
	switch v := a.m[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func (a argMap) num(k string, def float64) float64 {
	switch v := a.m[k].(type) {
	case float64:
		return v
	case string:
		if t, ok := parseTime(v); ok {
			return t
		}
	}
	return def
}

func (a argMap) int(k string, def int) int { return int(a.num(k, float64(def))) }

func (a argMap) bool(k string) bool {
	switch v := a.m[k].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1" || v == "yes"
	case float64:
		return v != 0
	}
	return false
}

func (a argMap) strs(k string) []string {
	switch v := a.m[k].(type) {
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		if strings.TrimSpace(v) != "" {
			return []string{strings.TrimSpace(v)}
		}
	}
	return nil
}

func (a argMap) objs(k string) []map[string]any {
	var out []map[string]any
	switch v := a.m[k].(type) {
	case []any:
		for _, x := range v {
			switch y := x.(type) {
			case map[string]any:
				out = append(out, y)
			case string:
				out = append(out, map[string]any{"id": y})
			}
		}
	case map[string]any:
		out = append(out, v)
	}
	return out
}

func (a argMap) need(k string) (string, error) {
	if s := a.str(k); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("'%s' 값이 필요합니다", k)
}

// "1:23", "01:02:03", "83", "83.5" → 초
func parseTime(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var t float64
	for _, p := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return 0, false
		}
		t = t*60 + v
	}
	return t, true
}

func fmtTime(t float64) string {
	s := int(t + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ---- 결과 ----

func textC(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

func imageC(data []byte, mime string) map[string]any {
	return map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(data), "mimeType": mime}
}

func jsonText(v any) string {
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return strings.TrimSpace(buf.String())
}

func ok(v any) ([]any, error) {
	if s, isStr := v.(string); isStr {
		return []any{textC(s)}, nil
	}
	return []any{textC(jsonText(v))}, nil
}

// 확인이 필요한 일: confirmed 없이 부르면 무엇을 할지 알려 주고 멈춤
func needConfirm(a argMap, what string) error {
	if a.bool("confirmed") {
		return nil
	}
	return errors.New("확인 필요: " + what + "\n사용자에게 이대로 할지 물어보고, 사용자가 좋다고 하면 같은 인자에 confirmed=true 를 넣어 다시 부르세요.")
}

// 밤(22시~7시)에 소리를 내는 재생: 사용자 확인 없이 틀지 않음
func nightCheck(a argMap, what string) error {
	h := time.Now().Hour()
	if (h >= 22 || h < 7) && !a.bool("night_ok") {
		return fmt.Errorf("지금은 밤 %d시입니다. 밤에는 예고 없이 소리를 내지 않기로 했습니다. 사용자에게 지금 %s 틀어도 되는지 물어보고, 좋다고 하면 night_ok=true 로 다시 부르세요.", h, what)
	}
	return nil
}

var (
	pConfirmed = prop{Name: "confirmed", Type: "boolean", Desc: "사용자에게 확인을 받았으면 true (처음엔 넣지 말 것)"}
	pNightOK   = prop{Name: "night_ok", Type: "boolean", Desc: "밤(22~7시)에 사용자가 틀어도 된다고 했으면 true"}
)

// 긴 글 자르기 (토큰 아끼기)
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func pick(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil && v != "" && v != false {
			out[k] = v
		}
	}
	return out
}

func mstr(m map[string]any, k string) string {
	if s, ok := m[k].(string); ok {
		return s
	}
	if f, ok := m[k].(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}

func mlist(m map[string]any, k string) []map[string]any {
	var out []map[string]any
	if arr, ok := m[k].([]any); ok {
		for _, x := range arr {
			if y, ok := x.(map[string]any); ok {
				out = append(out, y)
			}
		}
	}
	return out
}
