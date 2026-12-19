package main

// ---------------- MineMusic 으로 듣기 (PC) ----------------
// 재생기 설정 메뉴 › 'MineMusic 으로 듣기': 지금 영상을 MineMusic 의 'TubeDeck' 리스트에 넣음.
// 챕터(구간)가 나뉜 영상이면 챕터마다 한 곡, 아니면 영상 전체가 한 곡. 기본은 넣고 바로 재생(지금 보던 챕터부터),
// 설정 메뉴에서 '넣기만'으로 바꿀 수 있음. MineMusic 이 꺼져 있으면 켬.
// POST /api/to-minemusic {id, title, channel, dur, at, play, chapters:[{start,end,title}]}

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const mmPort = "37851"

var mmPeer = peerDef{"mm", "MineMusic", 37851, "MineMusicPlayer", "MineMusicPlayer.exe"}

func mmUp() bool {
	cl := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := cl.Get("http://127.0.0.1:" + mmPort + "/api/version")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// 꺼져 있으면 창 없이 켬 (재생할 때는 MineMusic 이 창을 엶)
func mmEnsure() error {
	if mmUp() {
		return nil
	}
	exe := peerExe(mmPeer)
	if exe == "" {
		return errors.New("MineMusic 이 설치되어 있지 않아요 (MineMedia 설치 파일에서 MineMusic 을 골라 설치하세요)")
	}
	logf("MineMusic 켜기: %s --mcp", exe)
	if err := startDetachedArgs(exe, "--mcp"); err != nil {
		return err
	}
	for i := 0; i < 100; i++ {
		time.Sleep(250 * time.Millisecond)
		if mmUp() {
			return nil
		}
	}
	return errors.New("MineMusic 이 25초 안에 켜지지 않았어요")
}

func registerToMineMusic(mux *http.ServeMux) {
	mux.HandleFunc("/api/to-minemusic", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || onAndroid {
			http.Error(w, "POST only (PC)", 405)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var probe struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(b, &probe) != nil || !validID(probe.ID) {
			http.Error(w, "bad", 400)
			return
		}
		if err := mmEnsure(); err != nil {
			writeErr(w, 503, err)
			return
		}
		cl := &http.Client{Timeout: 90 * time.Second}
		resp, err := cl.Post("http://127.0.0.1:"+mmPort+"/api/tubedeck/add", "application/json", bytes.NewReader(b))
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode == 404 {
			writeErr(w, 502, errors.New("MineMusic 이 옛 판이에요 (MineMedia 를 새로 설치하세요)"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		w.Write(out)
	})
}
