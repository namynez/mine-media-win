package main

// 인터넷이 끊겼거나 서버가 대답하지 않을 때: 요청마다 25초씩 기다리지 않게
// 연결 실패·시간 초과가 나면 15초 동안은 바로 실패로 돌려줌 (5초마다 한 번만 실제로 확인해 다시 연결되면 바로 풀림).
// 그래야 화면의 다른 요청(오프라인 보관 영상 재생, 내 목록 등)이 줄 서서 기다리지 않음.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

var errNetDown = errors.New("인터넷에 연결할 수 없습니다 (연결을 확인한 뒤 다시 시도해 주세요)")

type netGuard struct {
	base     http.RoundTripper
	mu       sync.Mutex
	downTil  time.Time
	probeAt  time.Time
	inflight map[*inReq]struct{} // 지금 기다리는 요청들 (끊겼다고 판단되면 한꺼번에 취소)
	probing  bool
}

type inReq struct {
	at     time.Time
	cancel context.CancelFunc
}

var netState = &netGuard{}

func (g *netGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	now := time.Now()
	g.mu.Lock()
	if now.Before(g.downTil) {
		if now.Before(g.probeAt) {
			g.mu.Unlock()
			return nil, errNetDown
		}
		g.probeAt = now.Add(5 * time.Second) // 이 요청으로 다시 확인
	}
	ctx, cancel := context.WithCancel(req.Context())
	ir := &inReq{at: now, cancel: cancel}
	if g.inflight == nil {
		g.inflight = map[*inReq]struct{}{}
		go g.watch()
	}
	g.inflight[ir] = struct{}{}
	g.mu.Unlock()
	t0 := time.Now()
	resp, err := g.base.RoundTrip(req.WithContext(ctx))
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.inflight, ir)
	if err != nil {
		cancel()
		if g.downTil.After(time.Now()) && errors.Is(err, context.Canceled) && req.Context().Err() == nil {
			return nil, errNetDown // 확인해 보니 끊겨 있어서 우리가 취소한 요청
		}
	}
	if err == nil {
		// 응답 본문을 다 읽을 때까지 ctx 를 살려 둠 (본문을 닫으면 정리)
		resp.Body = &cancelBody{resp.Body, cancel}
		if !g.downTil.IsZero() {
			logf("인터넷 연결이 돌아왔습니다")
		}
		g.downTil = time.Time{}
		return resp, nil
	}
	if netFailure(err, time.Since(t0)) {
		if g.downTil.IsZero() || time.Now().After(g.downTil) {
			logf("인터넷 연결 문제: %v → 15초 동안 바로 실패로 처리", err)
		}
		g.downTil = time.Now().Add(15 * time.Second)
		g.probeAt = time.Now().Add(5 * time.Second)
	}
	return nil, err
}

// 연결 자체가 안 되는 오류만 (서버가 답한 4xx·5xx 는 여기로 오지 않음)
func netFailure(err error, took time.Duration) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return took >= 7*time.Second // 부른 쪽이 짧게 끊은 것은 제외, 오래 기다리다 끊긴 것만
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var de *net.DNSError
	var oe *net.OpError
	if errors.As(err, &de) || errors.As(err, &oe) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "proxyconnect") || strings.Contains(s, "connection refused") || strings.Contains(s, "network is unreachable") || strings.Contains(s, "no such host")
}

func newGuardedTransport() http.RoundTripper {
	netState.base = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return netState
}

type cancelBody struct {
	rc interface {
		Read([]byte) (int, error)
		Close() error
	}
	cancel context.CancelFunc
}

func (b *cancelBody) Read(p []byte) (int, error) { return b.rc.Read(p) }
func (b *cancelBody) Close() error               { err := b.rc.Close(); b.cancel(); return err }

// 5초 넘게 기다리는 요청이 있으면 짧게 확인(4초): 유튜브에 닿지 않으면 끊긴 것으로 보고 기다리는 요청을 모두 바로 실패시킴
func (g *netGuard) watch() {
	for {
		time.Sleep(time.Second)
		g.mu.Lock()
		old := false
		for ir := range g.inflight {
			if time.Since(ir.at) > 5*time.Second {
				old = true
				break
			}
		}
		if !old || g.probing || time.Now().Before(g.downTil) {
			g.mu.Unlock()
			continue
		}
		g.probing = true
		g.mu.Unlock()
		ok := netProbe()
		g.mu.Lock()
		g.probing = false
		if !ok {
			logf("인터넷 확인 실패 → 기다리던 요청 %d개를 바로 실패로 처리", len(g.inflight))
			g.downTil = time.Now().Add(15 * time.Second)
			g.probeAt = time.Now().Add(5 * time.Second)
			for ir := range g.inflight {
				ir.cancel()
			}
		}
		g.mu.Unlock()
	}
}

func netProbe() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://www.youtube.com/generate_204", nil)
	resp, err := netState.base.RoundTrip(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// 화면에서 묻는 "지금 인터넷 되나?" (재생이 끊겼을 때 영상이 망가진 건지 인터넷이 끊긴 건지 구분)
func handleNetCheck(w http.ResponseWriter, r *http.Request) {
	ok := netProbe()
	netState.mu.Lock()
	if ok {
		netState.downTil = time.Time{}
	}
	netState.mu.Unlock()
	writeJSON(w, map[string]any{"ok": ok})
}
