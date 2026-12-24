package main

// 유튜브 영상 정보(player) 요청을 사람이 보는 것처럼 (12-24 사용자: "TubeDeck 모드에서 중복 요청이나 반복 요청으로 유튜브가 봇 동작으로 오인하게 하지 말자")
//   · 같은 영상은 한 번만 (동시에 오면 하나로 묶고, 받은 것은 기억 — fastPlayer·getResolved)
//   · 요청 사이 1.5초 이상, 1분에 10번까지 (넘으면 기다림)
//   · 미리 받기(카드에 마우스를 올렸을 때·쇼츠 다음 영상)는 최근에 요청했거나 1분에 4번을 넘었거나 봇 확인을 받은 지 20분 안이면 하지 않음
//   · 실패한 영상은 잠시 기억해 같은 요청을 되풀이하지 않음

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	ytGapMin    = 1500 * time.Millisecond
	ytPerMin    = 10
	ytPrepPerMn = 4
	ytBotRest   = 20 * time.Minute
)

var (
	ytGateMu sync.Mutex
	ytLast   time.Time
	ytRecent []time.Time
	ytBotAt  time.Time
)

var errPrepSkip = errors.New("미리 받기 쉼 (유튜브 요청을 줄이는 중)")

type prepKey struct{}

// 미리 받기 요청이라고 표시
func asPrep(ctx context.Context) context.Context { return context.WithValue(ctx, prepKey{}, true) }
func isPrep(ctx context.Context) bool            { v, _ := ctx.Value(prepKey{}).(bool); return v }

// player 요청 바로 전에 부름: 차례가 올 때까지 기다림 (미리 받기는 기다리지 않고 그만둠)
func ytPlayerGate(ctx context.Context) error {
	prep := isPrep(ctx)
	ytGateMu.Lock()
	defer ytGateMu.Unlock()
	for {
		now := time.Now()
		keep := ytRecent[:0]
		for _, t := range ytRecent {
			if now.Sub(t) < time.Minute {
				keep = append(keep, t)
			}
		}
		ytRecent = keep
		if prep && (now.Sub(ytBotAt) < ytBotRest || now.Sub(ytLast) < 8*time.Second || len(ytRecent) >= ytPrepPerMn) {
			return errPrepSkip
		}
		var wait time.Duration
		if d := ytLast.Add(ytGapMin).Sub(now); d > wait {
			wait = d
		}
		if len(ytRecent) >= ytPerMin {
			if d := ytRecent[0].Add(time.Minute).Sub(now); d > wait {
				wait = d
			}
		}
		if wait <= 0 {
			ytLast = now
			ytRecent = append(ytRecent, now)
			return nil
		}
		ytGateMu.Unlock()
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			ytGateMu.Lock()
			return ctx.Err()
		}
		ytGateMu.Lock()
	}
}

// 봇 확인을 받음: 한동안 미리 받기를 쉼
func ytNoteBot(where string) {
	ytGateMu.Lock()
	first := time.Since(ytBotAt) > ytBotRest
	ytBotAt = time.Now()
	ytGateMu.Unlock()
	if first {
		logf("유튜브 봇 확인 (%s) → %v 동안 미리 받기 쉼, 요청 간격 유지", where, ytBotRest)
	}
}

// 최근 봇 확인 (다시 시도 단추가 막힌 기록을 지우지 않게)
func ytBotRecent(d time.Duration) bool {
	ytGateMu.Lock()
	defer ytGateMu.Unlock()
	return time.Since(ytBotAt) < d
}

// 챕터(next 응답) 기억: 빠른 길이 막혀 다른 길로 갈 때 같은 요청을 되풀이하지 않게 (30분)
var (
	chapMu sync.Mutex
	chapC  = map[string]chapEnt{}
)

type chapEnt struct {
	at time.Time
	c  []map[string]any
}

func chapGet(id string) ([]map[string]any, bool) {
	chapMu.Lock()
	defer chapMu.Unlock()
	e, ok := chapC[id]
	if !ok || time.Since(e.at) > 30*time.Minute {
		return nil, false
	}
	return e.c, true
}

func chapPut(id string, c []map[string]any) {
	chapMu.Lock()
	defer chapMu.Unlock()
	if len(chapC) > 300 {
		for k, e := range chapC {
			if time.Since(e.at) > 30*time.Minute {
				delete(chapC, k)
			}
		}
	}
	chapC[id] = chapEnt{time.Now(), c}
}
