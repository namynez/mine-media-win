package main

// 구간 분석 — 한 영상에 여러 곡이 든 경우 곡 경계를 찾아 진행 막대에 표시, 다음·이전 단추가 다음·이전 구간으로
// (2026-12-19 사용자: "튜브덱 영상 메뉴에 구간 분석, 마인뮤직에서 하던 식으로, 그 상태로 마인뮤직에 공유되면 구간 정보도 함께")
//
// PC: MineMusic 엔진이 분석함(소리 받기·조용한 곳·설명란/댓글 시간표·AI 제목) — 결과가 MineMusic 에도 남으므로
//     'MineMusic으로 듣기' 때 그대로 이어짐. MineMusic 이 꺼져 있으면 창 없이 켬(mmEnsure).
// 폰: segs_phone.go (TubeDeck 이 직접)
//
// GET  /api/segments?id=        → {state: idle|working|levels|done|error, marks:[{t,title,c,ai}], msg, bytes, path, upto}
//                                  (처음 물으면 이미 아는 구간을 줌: PC 는 MineMusic 이 켜져 있을 때만)
// POST /api/segments?id=&dur=   → 분석 시작

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type segMark struct {
	T     float64 `json:"t"`
	Title string  `json:"title,omitempty"`
	Chk   bool    `json:"c,omitempty"`
	AI    bool    `json:"ai,omitempty"`
}

type segJob struct {
	mu    sync.Mutex
	state string // working | done | error
	msg   string
	marks []segMark
	dur   float64
	at    time.Time
	bytes int64   // 폰: 받은 소리 크기
	path  string  // 폰: state "levels" 일 때 앱이 잴 소리 파일
	upto  float64 // 폰: 임시 구간이 덮는 곳(초)
}

var segJobs sync.Map // 영상 ID → *segJob

func (j *segJob) view() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	m := j.marks
	if m == nil {
		m = []segMark{}
	}
	out := map[string]any{"state": j.state, "msg": j.msg, "marks": m}
	if j.bytes > 0 {
		out["bytes"] = j.bytes
	}
	if j.path != "" {
		out["path"] = j.path
	}
	if j.upto > 0 {
		out["upto"] = j.upto
	}
	return out
}

func mmGetJSON(path string, timeout time.Duration, v any) error {
	cl := &http.Client{Timeout: timeout}
	resp, err := cl.Get("http://127.0.0.1:" + mmPort + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("MineMusic %d: %s", resp.StatusCode, string(b))
	}
	return json.Unmarshal(b, v)
}

// MineMusic 이 이미 아는 구간
func mmKnownMarks(id string) []segMark {
	if !mmUp() {
		return nil
	}
	var r struct{ Marks []segMark }
	if mmGetJSON("/api/marks?id="+url.QueryEscape(id), 3*time.Second, &r) != nil || len(r.Marks) < 2 {
		return nil
	}
	return r.Marks
}

func segStartPC(id string, dur float64) *segJob {
	j := &segJob{state: "working", msg: "MineMusic 으로 분석 준비 중…", dur: dur, at: time.Now()}
	segJobs.Store(id, j)
	go func() {
		set := func(st, msg string, m []segMark) {
			j.mu.Lock()
			j.state, j.msg = st, msg
			if m != nil {
				j.marks = m
			}
			j.mu.Unlock()
		}
		if err := mmEnsure(); err != nil {
			set("error", err.Error(), nil)
			return
		}
		set("working", "소리를 받아 곡 사이를 찾는 중…", nil)
		var r struct {
			Marks []segMark
			Error string
		}
		// MineMusic 이 소리를 다 받고(긴 영상은 몇 분) 분석할 때까지
		err := mmGetJSON("/api/silence?id="+url.QueryEscape(id)+"&dur="+strconv.Itoa(int(dur)), 45*time.Minute, &r)
		if err != nil {
			set("error", "구간 분석 실패: "+err.Error(), nil)
			logf("구간 분석 %s: %v", id, err)
			return
		}
		if len(r.Marks) < 2 {
			set("done", "곡 사이를 찾지 못했어요 (한 곡)", []segMark{})
			return
		}
		set("done", "", r.Marks)
		logf("구간 분석 %s: %d곡", id, len(r.Marks))
	}()
	return j
}

func registerSegments(mux *http.ServeMux) {
	registerSegPhone(mux)
	mux.HandleFunc("/api/segments", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !validID(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if r.Method == http.MethodPost {
			dur, _ := strconv.ParseFloat(r.URL.Query().Get("dur"), 64)
			if v, ok := segJobs.Load(id); ok && (v.(*segJob).view()["state"] == "working" || v.(*segJob).view()["state"] == "levels") {
				writeJSON(w, v.(*segJob).view())
				return
			}
			var j *segJob
			if onAndroid {
				j = segStartPhone(id, dur)
			} else {
				j = segStartPC(id, dur)
			}
			if j == nil {
				writeErr(w, 501, errors.New("이 기기에서는 구간 분석을 할 수 없어요"))
				return
			}
			writeJSON(w, j.view())
			return
		}
		// GET
		if v, ok := segJobs.Load(id); ok {
			j := v.(*segJob)
			out := j.view()
			if out["state"] == "working" && !onAndroid { // 받는 중이면 얼마나 받았는지
				var p struct {
					State string
					Bytes int64
				}
				if mmGetJSON("/api/audio/progress?id="+url.QueryEscape(id), 2*time.Second, &p) == nil && p.State == "downloading" {
					out["bytes"] = p.Bytes
				}
			}
			if out["state"] == "done" { // 그 뒤로 찾은 제목(MineMusic AI·하루 한 번 다시 보기)
				if m := segKnown(id); len(m) >= 2 {
					out["marks"] = m
				}
			}
			writeJSON(w, out)
			return
		}
		m := segKnown(id)
		if len(m) >= 2 {
			writeJSON(w, map[string]any{"state": "done", "marks": m})
			return
		}
		writeJSON(w, map[string]any{"state": "idle", "marks": []segMark{}})
	})
}

// 이 기기가 아는 구간 (PC: MineMusic, 폰: TubeDeck 저장)
func segKnown(id string) []segMark {
	if onAndroid {
		return segPhoneKnown(id)
	}
	return mmKnownMarks(id)
}
