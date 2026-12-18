package main

// 사진을 고치는 도구가 끝나면 결과를 MineImageViewer 에 바로 띄움 (show=false 면 안 띄움).
// 다른 파일들의 init 이 도구를 다 등록한 뒤에 감싸도록 파일 이름을 zz_ 로 시작.

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

var autoShowTools = []string{"photo_edit", "photo_upscale", "photo_restore", "photo_cutout", "photo_erase", "photo_genedit", "photo_rotate", "ai_job"}

var imgExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".avif": true, ".bmp": true, ".gif": true, ".tif": true, ".tiff": true, ".heic": true}

func init() {
	for _, n := range autoShowTools {
		t := toolByName(n)
		if t == nil {
			continue
		}
		if n != "ai_job" {
			t.Props = append(t.Props, prop{Name: "show", Type: "boolean", Desc: "끝나면 결과를 MineImageViewer 에 띄움 (기본 true)"})
		}
		run := t.run
		name := n
		t.run = func(a argMap) ([]any, error) {
			out, err := run(a)
			if err != nil || (a.has("show") && !a.bool("show")) {
				return out, err
			}
			if name == "ai_job" && a.str("action") != "" && a.str("action") != "status" && a.str("action") != "wait" {
				return out, err
			}
			ps := resultImages(out)
			if len(ps) == 0 {
				return out, err
			}
			if e := appIV.ensure(); e == nil {
				if e = appIV.postJSON("/api/cmd", map[string]any{"action": "open", "paths": ps}, nil); e == nil {
					out = append(out, textC("결과를 MineImageViewer 에 띄웠습니다"))
				}
			}
			return out, err
		}
	}
}

// 결과 글(JSON)에서 새로 만든 사진 경로를 찾음
func resultImages(out []any) []string {
	var ps []string
	seen := map[string]bool{}
	add := func(v any) {
		s, isS := v.(string)
		if !isS || !filepath.IsAbs(s) || !imgExt[strings.ToLower(filepath.Ext(s))] || seen[s] {
			return
		}
		seen[s] = true
		ps = append(ps, s)
	}
	for _, c := range out {
		m, isM := c.(map[string]any)
		if !isM || m["type"] != "text" {
			continue
		}
		txt, _ := m["text"].(string)
		var r map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(txt)), &r) != nil {
			continue
		}
		if res, isR := r["result"].(map[string]any); isR { // ai_job
			if r["state"] != nil && r["state"] != "done" {
				continue
			}
			r = res
		}
		for _, k := range []string{"path", "out", "saved", "upscaled"} {
			add(r[k])
		}
		for _, k := range []string{"paths", "outputs", "files"} {
			if arr, isA := r[k].([]any); isA {
				for _, x := range arr {
					if mm, isMM := x.(map[string]any); isMM {
						add(mm["path"])
					} else {
						add(x)
					}
				}
			}
		}
	}
	if len(ps) > 20 {
		ps = ps[:20]
	}
	return ps
}
