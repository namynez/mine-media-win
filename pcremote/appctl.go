package main

// ===== Mine 리모컨 앱(안드로이드)용 =====
//   - /near           같은 네트워크에서 앱이 이 PC를 찾을 때 (연결 전에도)
//   - /app            앱의 첫 화면: [PC 리모컨] [MineMusic] [TubeDeck]
//   - /api/app/apps   음악 플레이어·TubeDeck: 설치·켜짐·창 내림·지금 재생
//   - /api/app/do     실행·앞으로·최소화·종료 + 이전·재생/멈춤·다음
// 음악 플레이어·TubeDeck은 이 PC 안의 주소(127.0.0.1:37851 / 37861)로 조작함

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var appLocal = &http.Client{Timeout: 2500 * time.Millisecond}

func appPeer(id string) (peerDef, bool) {
	for _, p := range peerDefs {
		if p.ID == id && (id == "music" || id == "tubedeck") {
			return p, true
		}
	}
	return peerDef{}, false
}

func appName(id string) string {
	if id == "music" {
		return "MineMusic"
	}
	return "TubeDeck"
}

func appGetJSON(port int, path string, v any) error {
	resp, err := appLocal.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v)
}

func appPost(port int, path string, body any) error {
	b, _ := json.Marshal(body)
	resp, err := appLocal.Post(fmt.Sprintf("http://127.0.0.1:%d%s", port, path), "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != 202 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func appStatus(p peerDef) map[string]any {
	lp := p.Port - 1 // 그 프로그램의 이 PC 안 주소
	out := map[string]any{"id": p.ID, "name": appName(p.ID), "installed": peerExe(p) != "", "running": false}
	if !portUp(lp, 200*time.Millisecond) {
		return out
	}
	out["running"], out["installed"] = true, true
	var w struct{ Min bool }
	if appGetJSON(lp, "/api/remote/pcwin", &w) == nil {
		out["min"] = w.Min
	}
	var st map[string]any
	if appGetJSON(lp, "/api/remote/state", &st) == nil && st != nil {
		str := func(k string) string { s, _ := st[k].(string); return s }
		out["title"] = str("title")
		sub := str("artist")
		if sub == "" {
			sub = str("channel")
		}
		out["sub"] = sub
		out["thumb"] = str("thumb")
		out["kind"] = str("kind")
		out["playing"], _ = st["playing"].(bool)
		if res, ok := st["res"].(map[string]any); ok && str("title") == "" { // 음악 플레이어: 지금 곡은 res에
			t, _ := res["title"].(string)
			c, _ := res["channel"].(string)
			id, _ := res["id"].(string)
			out["title"], out["sub"] = t, c
			if loc, _ := res["local"].(bool); !loc && len(id) == 11 && !strings.ContainsAny(id, ":/") {
				out["thumb"] = "https://i.ytimg.com/vi/" + id + "/mqdefault.jpg"
			}
		}
		if k := str("kind"); k == "deck" {
			out["title"] = "멀티뷰"
			out["playing"], _ = st["dplaying"].(bool)
		}
	}
	return out
}

func appStart(p peerDef) error {
	path := peerExe(p)
	if path == "" {
		return fmt.Errorf("%s이(가) 이 PC에 설치돼 있지 않아요", appName(p.ID))
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	logf("앱: %s 실행", appName(p.ID))
	for i := 0; i < 60; i++ { // 최대 15초
		time.Sleep(250 * time.Millisecond)
		if portUp(p.Port-1, 200*time.Millisecond) {
			return nil
		}
	}
	return fmt.Errorf("%s이(가) 켜지지 않았어요", appName(p.ID))
}

func registerAppCtl(mux *http.ServeMux) {
	mux.HandleFunc("/app", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/app.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	mux.HandleFunc("/api/app/apps", func(w http.ResponseWriter, r *http.Request) {
		host, _ := os.Hostname()
		list := []map[string]any{}
		for _, id := range []string{"music", "tubedeck"} {
			if p, ok := appPeer(id); ok {
				list = append(list, appStatus(p))
			}
		}
		writeJSON(w, map[string]any{"pc": host, "apps": list})
	})
	mux.HandleFunc("/api/app/do", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ App, Act string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		p, ok := appPeer(b.App)
		if !ok {
			http.Error(w, "bad app", 400)
			return
		}
		lp := p.Port - 1
		running := portUp(lp, 300*time.Millisecond)
		var err error
		switch b.Act {
		case "launch":
			if running {
				err = appPost(lp, "/api/remote/pcwin", map[string]string{"Act": "restore"})
			} else {
				err = appStart(p)
			}
		case "front", "minimize":
			if !running {
				err = fmt.Errorf("%s이(가) 꺼져 있어요", appName(p.ID))
				break
			}
			act := "restore"
			if b.Act == "minimize" {
				act = "min"
			}
			err = appPost(lp, "/api/remote/pcwin", map[string]string{"Act": act})
		case "quit":
			if running {
				err = appPost(lp, "/api/quit", map[string]string{})
				logf("앱: %s 끝내기", appName(p.ID))
			}
		case "toggle", "prev", "next":
			if !running {
				err = fmt.Errorf("%s이(가) 꺼져 있어요", appName(p.ID))
				break
			}
			err = appPost(lp, "/api/remote/cmd", map[string]string{"c": b.Act})
		default:
			http.Error(w, "bad act", 400)
			return
		}
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "connect") || strings.Contains(msg, "refused") {
				msg = appName(p.ID) + "에 연결하지 못했어요"
			}
			writeJSON(w, map[string]any{"error": msg})
			return
		}
		time.Sleep(250 * time.Millisecond) // 바뀐 뒤의 상태로 대답
		writeJSON(w, appStatus(p))
	})
}
