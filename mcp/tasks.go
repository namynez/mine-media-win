package main

// 오래 걸리는 AI 일: Claude 가 되묻지(폴링) 않아도 되게 알려 줌
//   - MCP 작업(tasks, 2025-11-25): 앱이 tools/call 에 task 를 붙이면 바로 작업 번호를 돌려주고,
//     진행·끝을 notifications/tasks/status 로 알림 → 앱이 끝났을 때 결과(tasks/result)를 받음
//   - 진행 알림(progress): 앱이 progressToken 을 주면 기다리는 동안 notifications/progress
//   - 로컬 AI 도우미 → MCP: /job/wait (상태가 바뀔 때만 답함)

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 오래 걸릴 수 있는 도구 (작업으로 돌릴 수 있음)
var longTools = map[string]bool{
	"photo_upscale": true, "photo_restore": true, "photo_organize": true, "ai_setup": true, "ai_job": true,
	"media_transcribe": true, "media_sounds": true, "media_find": true, "photo_search": true, "photo_cutout": true,
	"photo_erase": true, "photo_faces": true, "photo_genedit": true, "live_tail": true, "ai_look": true, "tts_voices": true,
	"tts_say": true, "video_info": true, "video_frames": true, "video_edit": true, "lecture_prepare": true, "notes_save": true,
}

// ---------- 지금 도구를 부른 쪽 (고루틴마다) ----------

type callCtx struct {
	long   bool                          // 작업으로 돌고 있음: 끝날 때까지 기다림
	report func(msg string, pct float64) // 진행 알림
	jobID  string                        // 지금 기다리는 AI 일감 (작업 취소 때)
}

var callCtxs sync.Map // 고루틴 번호 → *callCtx

func goid() uint64 {
	var b [64]byte
	n := runtime.Stack(b[:], false)
	f := strings.Fields(string(b[:n]))
	if len(f) > 1 {
		id, _ := strconv.ParseUint(f[1], 10, 64)
		return id
	}
	return 0
}

func curCtx() *callCtx {
	if v, ok := callCtxs.Load(goid()); ok {
		return v.(*callCtx)
	}
	return nil
}

func withCtx(c *callCtx, f func()) {
	id := goid()
	callCtxs.Store(id, c)
	defer callCtxs.Delete(id)
	f()
}

func progressNotifier(token any) func(string, float64) {
	if token == nil {
		return nil
	}
	n := 0
	return func(msg string, pct float64) {
		n++
		p := map[string]any{"progressToken": token, "progress": n, "message": msg}
		if pct >= 0 {
			p["progress"], p["total"] = pct, 100
		}
		send(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": p})
	}
}

// ---------- MCP 작업 ----------

type mcpTask struct {
	ID, Status, Msg string
	Created, Upd    time.Time
	TTL             int64
	Result          map[string]any
	Err             *rpcErr
	done            chan struct{}
	ctx             *callCtx
	tool            string
}

var (
	tasksMu sync.Mutex
	tasks   = map[string]*mcpTask{}
	taskSeq int
)

func (t *mcpTask) view() map[string]any {
	v := map[string]any{"taskId": t.ID, "status": t.Status, "createdAt": t.Created.UTC().Format(time.RFC3339Nano),
		"lastUpdatedAt": t.Upd.UTC().Format(time.RFC3339Nano), "ttl": t.TTL, "pollInterval": 30000}
	if t.Msg != "" {
		v["statusMessage"] = t.Msg
	}
	return v
}

func taskNotify(t *mcpTask) {
	tasksMu.Lock()
	v := t.view()
	tasksMu.Unlock()
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/tasks/status", "params": v})
}

func terminal(s string) bool { return s == "completed" || s == "failed" || s == "cancelled" }

// tools/call + task: 바로 작업 번호를 돌려주고 뒤에서 돌림
func startTask(id json.RawMessage, tl *tool, args argMap, ttl int64, progTok any) {
	tasksMu.Lock()
	taskSeq++
	now := time.Now()
	if ttl <= 0 || ttl > 24*3600*1000 {
		ttl = 6 * 3600 * 1000
	}
	t := &mcpTask{ID: fmt.Sprintf("mm-%d-%d", now.Unix(), taskSeq), Status: "working", Msg: tl.Title + " 시작", Created: now, Upd: now,
		TTL: ttl, done: make(chan struct{}), tool: tl.Name}
	tasks[t.ID] = t
	for k, x := range tasks { // 오래된 작업 정리
		if terminal(x.Status) && time.Since(x.Upd) > time.Duration(x.TTL)*time.Millisecond {
			delete(tasks, k)
		}
	}
	tasksMu.Unlock()
	reply(id, map[string]any{"task": t.view()})

	pn := progressNotifier(progTok)
	last := time.Time{}
	lastMsg := ""
	t.ctx = &callCtx{long: true, report: func(msg string, pct float64) {
		if pct >= 0 {
			msg = fmt.Sprintf("%s (%.0f%%)", msg, pct)
		}
		if pn != nil {
			pn(msg, pct)
		}
		// 상태 알림은 글이 바뀌고 10초가 지났을 때만 (너무 잦지 않게)
		if msg == lastMsg || time.Since(last) < 10*time.Second {
			return
		}
		last, lastMsg = time.Now(), msg
		tasksMu.Lock()
		t.Msg, t.Upd = msg, time.Now()
		tasksMu.Unlock()
		taskNotify(t)
	}}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				tasksMu.Lock()
				t.Status, t.Msg, t.Upd = "failed", fmt.Sprint("내부 오류: ", r), time.Now()
				t.Result = map[string]any{"content": []any{textC(t.Msg)}, "isError": true}
				tasksMu.Unlock()
				close(t.done)
				taskNotify(t)
			}
		}()
		t0 := time.Now()
		var res []any
		var err error
		actEnd := actBegin(tl, args)
		withCtx(t.ctx, func() { res, err = tl.run(args) })
		actEnd()
		tasksMu.Lock()
		if t.Status == "cancelled" {
			tasksMu.Unlock()
			return
		}
		if err != nil {
			t.Status, t.Msg = "failed", err.Error()
			t.Result = map[string]any{"content": []any{textC(err.Error())}, "isError": true}
			logf("%s 작업 실패 (%s): %v", tl.Name, time.Since(t0).Round(time.Second), err)
		} else {
			t.Status, t.Msg = "completed", "끝"
			t.Result = map[string]any{"content": res}
			logf("%s 작업 끝 (%s)", tl.Name, time.Since(t0).Round(time.Second))
		}
		t.Upd = time.Now()
		tasksMu.Unlock()
		close(t.done)
		taskNotify(t)
	}()
}

func getTask(params json.RawMessage) *mcpTask {
	var p struct {
		TaskID string `json:"taskId"`
	}
	json.Unmarshal(params, &p)
	tasksMu.Lock()
	defer tasksMu.Unlock()
	return tasks[p.TaskID]
}

// tasks/* 요청. 처리했으면 true
func handleTasks(req rpcReq) bool {
	switch req.Method {
	case "tasks/get":
		t := getTask(req.Params)
		if t == nil {
			replyErr(req.ID, -32602, "그런 작업이 없습니다")
			return true
		}
		tasksMu.Lock()
		v := t.view()
		tasksMu.Unlock()
		reply(req.ID, v)
	case "tasks/result":
		t := getTask(req.Params)
		if t == nil {
			replyErr(req.ID, -32602, "그런 작업이 없습니다")
			return true
		}
		<-t.done
		tasksMu.Lock()
		r := map[string]any{}
		for k, v := range t.Result {
			r[k] = v
		}
		r["_meta"] = map[string]any{"io.modelcontextprotocol/related-task": map[string]any{"taskId": t.ID}}
		tasksMu.Unlock()
		reply(req.ID, r)
	case "tasks/list":
		tasksMu.Lock()
		var out []any
		for _, t := range tasks {
			out = append(out, t.view())
		}
		tasksMu.Unlock()
		reply(req.ID, map[string]any{"tasks": out})
	case "tasks/cancel":
		t := getTask(req.Params)
		if t == nil {
			replyErr(req.ID, -32602, "그런 작업이 없습니다")
			return true
		}
		tasksMu.Lock()
		if terminal(t.Status) {
			tasksMu.Unlock()
			replyErr(req.ID, -32602, "이미 끝난 작업입니다")
			return true
		}
		t.Status, t.Msg, t.Upd = "cancelled", "취소됨", time.Now()
		t.Result = map[string]any{"content": []any{textC("취소됐습니다")}, "isError": true}
		job := ""
		if t.ctx != nil {
			job = t.ctx.jobID
		}
		v := t.view()
		tasksMu.Unlock()
		if job != "" { // AI 도우미 일감도 멈춤
			var r map[string]any
			aiCall("POST", "/job/cancel", map[string]any{"id": job}, &r)
		}
		close(t.done)
		reply(req.ID, v)
		taskNotify(t)
	default:
		return false
	}
	return true
}
