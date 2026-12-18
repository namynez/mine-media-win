package main

// 다른 프로그램 화면·소리 (screen_windows, live_watch 의 window) 와 강의노트 (lecture_prepare · lecture_part · lecture_frame · notes_save)

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 유튜브 자막 → [{start,end,text}] (없으면 nil)
func ytCaptionSegs(id, lang string) []map[string]any {
	var p struct {
		Captions []struct {
			Lang, URL string
			Auto      bool
		}
	}
	b, _, err := appTD.do("GET", "/api/play"+q("id", id), nil, 110*time.Second)
	if err != nil || jsonUnmarshal(b, &p) != nil || len(p.Captions) == 0 {
		return nil
	}
	want := strings.ToLower(lang)
	best, bs := -1, -1
	for i, c := range p.Captions {
		l := strings.ToLower(c.Lang)
		s := 0
		switch {
		case want != "" && strings.HasPrefix(l, want) && !c.Auto:
			s = 100
		case want != "" && strings.HasPrefix(l, want):
			s = 90
		case strings.HasSuffix(l, "-orig"): // 원래 말 (자동)
			s = 60
		case !c.Auto:
			s = 50
		}
		if s > bs {
			best, bs = i, s
		}
	}
	if best < 0 || (bs == 0 && p.Captions[best].Auto) {
		return nil // 자동 번역 자막만 있으면 Whisper 가 나음
	}
	vb, _, err := appTD.do("GET", p.Captions[best].URL, nil, 60*time.Second)
	if err != nil {
		return nil
	}
	cues := parseVTT(string(vb))
	var out []map[string]any
	for i, c := range cues {
		end := c.t + 4
		if i+1 < len(cues) {
			end = cues[i+1].t
		}
		out = append(out, map[string]any{"start": c.t, "end": end, "text": c.text})
	}
	return out
}

func init() {
	reg(&tool{Name: "screen_windows", Title: "다른 프로그램 창 목록", ReadOnly: true,
		Desc: "이 PC 화면에 열린 프로그램 창들 (제목·프로그램·hwnd·크기·최소화 여부, 브라우저는 주소창의 url 도). live_watch·window_track 의 window 로 고를 창을 찾을 때. 유튜브 url 이면 video 로 바로 쓸 수 있음.",
		run: func(a argMap) ([]any, error) {
			var r map[string]any
			if err := aiCall("GET", "/screen/windows", nil, &r); err != nil {
				return nil, err
			}
			return ok(r)
		}})

	reg(&tool{Name: "lecture_prepare", Title: "강의노트 재료 만들기",
		Desc: "강의 영상(유튜브·내 동영상·PC 파일) 또는 live_watch(lecture=true)로 지켜본 실시간 강의에서 강의노트 재료를 만듦: " +
			"말(유튜브 자막이 있으면 그것, 없으면 Whisper) + 판서·슬라이드가 바뀔 때마다 캡처 + 캡처의 글자(이 PC의 AI 가 읽음, LaTeX 수식 포함). 모두 PC 에서 하므로 토큰이 들지 않음. " +
			"끝나면 id·길이·캡처 수·부분 수와 quality(분당 캡처·닮은 캡처·깨진 글자·말 양, 경고)를 줌 → 경고가 있으면 자료를 확인·설정을 고쳐 다시, 괜찮으면 lecture_part 로 부분마다 읽고 노트를 써서 notes_save. " +
			"순서: options.sample 로 연습 → 판단·조정 → 본 실행. 오래 걸리면 ai_job(peek) 로 엿보기.",
		Props: []prop{{Name: "video", Type: "string", Desc: "유튜브 영상 ID·주소 또는 'lv:…' (비우면 TubeDeck 에서 지금 보는 것)"},
			{Name: "path", Type: "string", Desc: "PC 강의 영상 파일. " + pathHint}, {Name: "watch", Type: "string", Desc: "live_watch 지켜보기 번호 (실시간 강의)"},
			{Name: "lang", Type: "string", Desc: "강의 언어 코드"}, {Name: "title", Type: "string"}, {Name: "redo", Type: "boolean", Desc: "다시 만들기"},
			{Name: "options", Type: "object", Desc: "세부값 (결과가 나쁘면 바꿔서 redo): fps(기본 1) · size(720|1080) · chunks(동시에 받을 조각 수) · ocr(auto|fast|ai|none) · ocr_prompt(AI 로 읽을 때 지시) · " +
				"sample(연습: true 또는 {windows, seconds} — 곳곳 짧은 구간만 해서 quality·모아 보기·본 실행 예상 시간을 줌, 본 실행 전에 먼저 할 것) · dedup(false 면 안 합침) · dedup_gone·dedup_add(같은 화면 기준, 기본 0.04) · tracker={change·big·max_age·motion·still_need·wait_motion·same·removed·gone_abs·novel·dup·act·act_keep·act_all·cell_change·mask} (슬라이드 감지)"}},
		run: func(a argMap) ([]any, error) {
			if w := a.str("watch"); w != "" {
				return aiRun("lecture_watch", map[string]any{"id": w, "title": a.str("title")}, 100*time.Second)
			}
			args := map[string]any{"lang": a.str("lang"), "title": a.str("title"), "redo": a.bool("redo")}
			if o, okk := a.m["options"].(map[string]any); okk {
				args["options"] = o
			}
			if p := a.str("path"); p != "" {
				ap, err := localVideo(p, "")
				if err != nil {
					return nil, err
				}
				args["src"], args["source"] = ap, ap
				if args["title"] == "" {
					args["title"] = strings.TrimSuffix(filepath.Base(ap), filepath.Ext(ap))
				}
				return aiRun("lecture", args, 100*time.Second)
			}
			vsrc, title, vid, live, err := tdSource(a.str("video"), "video", 1080) // 슬라이드 작은 글씨를 읽으려면 1080p
			if err != nil {
				return nil, err
			}
			if live {
				return nil, errors.New("생방송 강의는 live_watch(action=start, lecture=true)로 지켜보다가 끝나면 lecture_prepare(watch=번호)를 쓰세요")
			}
			asrc, _, _, _, err := tdSource(vid, "audio", 360)
			if err != nil {
				return nil, err
			}
			args["src"], args["audio_src"], args["source"] = vsrc, asrc, vid
			if args["title"] == "" {
				args["title"] = title
			}
			if !strings.HasPrefix(vid, "lv:") {
				if segs := ytCaptionSegs(vid, a.str("lang")); len(segs) > 0 {
					args["segments"] = segs
				}
			}
			return aiRun("lecture", args, 100*time.Second)
		}})

	reg(&tool{Name: "lecture_part", Title: "강의노트 재료 한 부분 읽기", ReadOnly: true,
		Desc: "lecture_prepare 로 만든 재료를 15분씩: 시각이 붙은 말 + 판서·화면 캡처의 글자 (+ detail 이면 캡처들을 번호 붙인 한 장으로). " +
			"level: detail(자세히, 캡처 그림 포함) · brief(핵심만, 말의 군말을 빼고 그림 없이 — 토큰 절반 이하). 수식·그림을 정확히 봐야 하면 lecture_frame. " +
			"노트에 캡처를 넣을 땐 notes_save 의 markdown 에 ![설명](kf:번호).",
		Props: []prop{{Name: "id", Type: "string"}, {Name: "part", Type: "integer", Desc: "몇 번째 부분 (1부터)"}, {Name: "level", Type: "string", Enum: []string{"detail", "brief"}},
			{Name: "minutes", Type: "integer", Desc: "한 부분 길이 (기본 15분)"}},
		Required: []string{"id"},
		run: func(a argMap) ([]any, error) {
			var r map[string]any
			if err := aiCall("GET", "/lecture/part"+q("id", a.str("id"), "part", fmt.Sprint(a.int("part", 1)), "level", a.str("level"), "minutes", fmt.Sprint(a.int("minutes", 15))), nil, &r); err != nil {
				return nil, err
			}
			var out []any
			if sp, _ := r["sheet"].(string); sp != "" {
				out = readImg(sp)
				os.Remove(sp)
				delete(r, "sheet")
			}
			tr, _ := r["transcript"].(string)
			bd, _ := r["board"].(string)
			delete(r, "transcript")
			delete(r, "board")
			res := []any{textC(jsonText(r)), textC("■ 말\n" + tr), textC("■ 판서·화면\n" + bd)}
			return append(res, out...), nil
		}})

	reg(&tool{Name: "lecture_frame", Title: "강의 캡처 한 장 크게", ReadOnly: true,
		Desc:  "강의노트 재료의 캡처 하나를 크게 (수식·그림·손글씨를 정확히 볼 때).",
		Props: []prop{{Name: "id", Type: "string"}, {Name: "n", Type: "integer", Desc: "캡처 번호"}}, Required: []string{"id", "n"},
		run: func(a argMap) ([]any, error) {
			var r struct{ Path, T, Ocr string }
			if err := aiCall("GET", "/lecture/frame"+q("id", a.str("id"), "n", fmt.Sprint(a.int("n", 1))), nil, &r); err != nil {
				return nil, err
			}
			return append([]any{textC(fmt.Sprintf("#%d [%s] 읽은 글자:\n%s", a.int("n", 1), r.T, r.Ocr))}, readImg(r.Path)...), nil
		}})

	reg(&tool{Name: "notes_save", Title: "강의노트 저장 (PC)",
		Desc: "Claude 가 쓴 강의노트(마크다운)를 PC 의 문서\\MineMedia 강의노트\\<제목> 에 md·html·docx(Word) 로 저장. 기본 방침: 글·수식·표는 다시 쓰고, 그래프·도식은 다시 그리고 원본 캡처를 작게 곁들임. " +
			"그림: ![설명](kf:번호) 캡처 그대로 · ![설명](kf:번호?crop=왼,위,오른,아래) 캡처의 그 부분만(백분율; lecture_frame 으로 보고 정함) · ?w=35 처럼 폭(쪽 너비 %)도 · " +
			"```chart {JSON}``` 그래프 다시 그림: {type:function, x:[a,b], y:[c,d], functions:[{expr:'x^2', label, style:'--'}], points:[{x,y,label}]} 또는 " +
			"{type:bar|hbar|line|scatter|pie, labels:[…], series:[{name, values:[…]}]}, title·xlabel·ylabel·caption, 화면에서 눈으로 읽은 값이면 approx:true · " +
			"```svg <svg viewBox=…><title>설명</title>…</svg>``` 흐름도·관계도 다시 그림 (글자는 한국어 가능). " +
			"수식 $…$·$$…$$ → 웹 페이지는 MathJax, Word 는 진짜 Word 수식. id 는 캡처를 쓸 때 필요.",
		Props: []prop{{Name: "title", Type: "string"}, {Name: "markdown", Type: "string"}, {Name: "id", Type: "string", Desc: "강의노트 재료 id (캡처 그림 넣을 때)"},
			{Name: "formats", Type: "array", Desc: "md·html·docx 중 (기본 셋 다)"},
			{Name: "kind", Type: "string", Enum: []string{"lecture", "meeting"}, Desc: "meeting 이면 문서\\MineMedia 회의록 에 저장 (회의록: 개요·참석자(아는 경우)·안건별 논의·결정 사항·할 일(담당·기한)·다음 일정)"}},
		Required: []string{"title", "markdown"},
		run: func(a argMap) ([]any, error) {
			args := map[string]any{"title": a.str("title"), "markdown": a.str("markdown"), "id": a.str("id"),
				"out_dir": filepath.Join(knownFolder("documents"), map[bool]string{true: "MineMedia 회의록", false: "MineMedia 강의노트"}[a.str("kind") == "meeting"])}
			if f := a.strs("formats"); len(f) > 0 {
				args["formats"] = f
			}
			return aiRun("notes", args, 100*time.Second)
		}})
}

func okOr(r map[string]any, err error) ([]any, error) {
	if err != nil {
		return nil, err
	}
	return ok(r)
}
