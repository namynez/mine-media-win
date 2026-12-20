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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"
)

type segMark struct {
	T     float64 `json:"t"`
	Title string  `json:"title,omitempty"`
	Chk   bool    `json:"c,omitempty"`
	AI    bool    `json:"ai,omitempty"`
	V     int     `json:"v,omitempty"` // 첫 곡에만: 곡 사이 찾은 방식 (MineMusic silenceVer 와 같은 수)
}

const segGapVerMusic = 4 // 앱이 음악 특징(seg/<id>.ft)도 잰 것 = MineMusic silenceVer 4

const segGapVer = 3 // findSongGaps v3 — kpopplayer silenceVer 와 같이 올림

type segJob struct {
	mu      sync.Mutex
	state   string // working | done | error
	msg     string
	marks   []segMark
	dur     float64
	at      time.Time
	bytes   int64   // 폰: 받은 소리 크기
	path    string  // 폰: state "levels" 일 때 앱이 잴 소리 파일
	upto    float64 // 폰: 임시 구간이 덮는 곳(초)
	cancel  context.CancelFunc
	stopped bool // 사용자가 멈춤 → 늦게 온 결과는 버림
}

// 진행 중인 분석 멈추기 (POST /api/segments?id=&stop=1). PC 는 TubeDeck 이 기다리기를 그만둠
// (MineMusic 이 받던 소리는 MineMusic 이 마저 받아 둠 — 나중에 들을 때 씀), 폰은 받기·재기를 끊고 파일을 지움
func (j *segJob) stop() {
	j.mu.Lock()
	j.stopped = true
	j.state, j.msg, j.path, j.upto, j.bytes = "idle", "멈춤", "", 0, 0
	j.marks = []segMark{}
	c := j.cancel
	j.mu.Unlock()
	if c != nil {
		c()
	}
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
	return mmGetJSONCtx(context.Background(), path, timeout, v)
}

func mmGetJSONCtx(ctx context.Context, path string, timeout time.Duration, v any) error {
	cl := &http.Client{Timeout: timeout}
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+mmPort+path, nil)
	resp, err := cl.Do(req)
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
func mmKnownMarks(id string) []segMark { m, _ := mmKnownMarksOld(id); return m }

// old: MineMusic 이 예전 방식으로 나눈 것 (다시 찾으면 새 방식으로)
func mmKnownMarksOld(id string) ([]segMark, bool) {
	if !mmUp() {
		return nil, false
	}
	var r struct {
		Marks []segMark
		Old   bool
	}
	if mmGetJSON("/api/marks?id="+url.QueryEscape(id), 3*time.Second, &r) != nil || len(r.Marks) < 2 {
		return nil, false
	}
	return r.Marks, r.Old
}

func segStartPC(id string, dur float64, force bool) *segJob {
	j := &segJob{state: "working", msg: "MineMusic 으로 분석 준비 중…", dur: dur, at: time.Now()}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	segJobs.Store(id, j)
	go func() {
		defer cancel()
		set := func(st, msg string, m []segMark) {
			j.mu.Lock()
			defer j.mu.Unlock()
			if j.stopped {
				return
			}
			j.state, j.msg = st, msg
			if m != nil {
				j.marks = m
			}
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
		q := "/api/silence?id=" + url.QueryEscape(id) + "&dur=" + strconv.Itoa(int(dur))
		if force {
			q += "&force=1"
		}
		err := mmGetJSONCtx(ctx, q, 45*time.Minute, &r)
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
	// PC: MineMusic 엔진의 AI 곡 이름 찾기 (구간 분석 뒤 저절로 돎) — GET 상태 / POST {"on":bool} 저절로 찾기 켜고 끄기
	mux.HandleFunc("/api/mm/songid", func(w http.ResponseWriter, r *http.Request) {
		if onAndroid || !mmUp() {
			writeJSON(w, map[string]any{"state": "idle", "none": true})
			return
		}
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
			resp, err := http.Post("http://127.0.0.1:"+mmPort+"/api/songid/auto", "application/json", bytes.NewReader(b))
			if err != nil {
				http.Error(w, err.Error(), 502)
				return
			}
			resp.Body.Close()
		}
		var v map[string]any
		if mmGetJSON("/api/songid/status", 3*time.Second, &v) != nil {
			v = map[string]any{"state": "idle", "none": true}
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("/api/segments", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !validID(id) {
			http.Error(w, "bad id", 400)
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("stop") == "1" {
			if v, ok := segJobs.Load(id); ok {
				v.(*segJob).stop()
				if onAndroid {
					os.Remove(segAudioFile(id))
					os.Remove(segAudioFile(id) + ".part")
				}
				logf("구간 분석 %s: 멈춤", id)
				writeJSON(w, v.(*segJob).view())
				return
			}
			writeJSON(w, map[string]any{"state": "idle", "marks": []segMark{}})
			return
		}
		if r.Method == http.MethodPost {
			dur, _ := strconv.ParseFloat(r.URL.Query().Get("dur"), 64)
			if v, ok := segJobs.Load(id); ok && (v.(*segJob).view()["state"] == "working" || v.(*segJob).view()["state"] == "levels") {
				writeJSON(w, v.(*segJob).view())
				return
			}
			force := r.URL.Query().Get("force") == "1" // 다시 찾기: 아는 구간이 있어도 처음부터
			var j *segJob
			if onAndroid {
				if force { // 처음부터: 받아 둔 소리·특징도 버리고 다시 받음
					os.Remove(segAudioFile(id))
					os.Remove(segAudioFile(id) + ".part")
					os.Remove(featFile(id))
				}
				j = segStartPhone(id, dur)
			} else {
				j = segStartPC(id, dur, force)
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
		m, old := segKnownOld(id)
		if len(m) >= 2 {
			writeJSON(w, map[string]any{"state": "done", "marks": m, "old": old})
			return
		}
		writeJSON(w, map[string]any{"state": "idle", "marks": []segMark{}})
	})
}

func segKnownOld(id string) ([]segMark, bool) {
	if onAndroid {
		m := segPhoneKnown(id)
		return m, len(m) > 0 && m[0].V > 0 && m[0].V < segGapVer // 폰: 예전 방식으로 나눈 것 → 메뉴에 '구간 다시 찾기'
	}
	return mmKnownMarksOld(id)
}

// 이 기기가 아는 구간 (PC: MineMusic, 폰: TubeDeck 저장)
func segKnown(id string) []segMark {
	if onAndroid {
		return segPhoneKnown(id)
	}
	return mmKnownMarks(id)
}
