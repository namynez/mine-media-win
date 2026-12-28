package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func registerExtraHandlers(mux *http.ServeMux) {
	// ---- 재생 대기열 (통째로 저장) ----
	mux.HandleFunc("/api/lib/queue", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var q []LibVideo
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				http.Error(w, "bad", 400)
				return
			}
			libMu.Lock()
			lib.Queue = q
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
			return
		}
		libMu.Lock()
		defer libMu.Unlock()
		writeJSON(w, lib.Queue)
	})

	// ---- 이 PC 재생목록 ----
	mux.HandleFunc("/api/lib/lists", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			libMu.Lock()
			defer libMu.Unlock()
			if lib.Lists == nil {
				writeJSON(w, []LocalList{})
				return
			}
			writeJSON(w, lib.Lists)
			return
		}
		var b struct {
			Op, ID, Name string
			Video        LibVideo
			Order        []string
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "bad", 400)
			return
		}
		libMu.Lock()
		find := func(id string) int {
			for i := range lib.Lists {
				if lib.Lists[i].ID == id {
					return i
				}
			}
			return -1
		}
		var out any
		switch b.Op {
		case "create":
			id := make([]byte, 6)
			rand.Read(id)
			l := LocalList{ID: hex.EncodeToString(id), Name: strings.TrimSpace(b.Name), At: time.Now().Unix()}
			if l.Name == "" {
				l.Name = "새 재생목록"
			}
			if b.Video.ID != "" {
				l.Items = []LibVideo{b.Video}
			}
			lib.Lists = append([]LocalList{l}, lib.Lists...)
			out = l
		case "rename":
			if i := find(b.ID); i >= 0 && strings.TrimSpace(b.Name) != "" {
				lib.Lists[i].Name = strings.TrimSpace(b.Name)
			}
		case "delete":
			if i := find(b.ID); i >= 0 {
				lib.Lists = append(lib.Lists[:i], lib.Lists[i+1:]...)
			}
		case "add":
			if i := find(b.ID); i >= 0 && b.Video.ID != "" {
				dup := false
				for _, x := range lib.Lists[i].Items {
					if x.ID == b.Video.ID {
						dup = true
					}
				}
				if !dup {
					b.Video.At = time.Now().Unix()
					lib.Lists[i].Items = append(lib.Lists[i].Items, b.Video)
				}
			}
		case "remove":
			if i := find(b.ID); i >= 0 {
				lib.Lists[i].Items = removeVideo(lib.Lists[i].Items, b.Video.ID)
			}
		case "order":
			if i := find(b.ID); i >= 0 {
				m := map[string]LibVideo{}
				for _, x := range lib.Lists[i].Items {
					m[x.ID] = x
				}
				var n []LibVideo
				for _, id := range b.Order {
					if x, ok := m[id]; ok {
						n = append(n, x)
						delete(m, id)
					}
				}
				for _, x := range lib.Lists[i].Items {
					if _, ok := m[x.ID]; ok {
						n = append(n, x)
					}
				}
				lib.Lists[i].Items = n
			}
		}
		libMu.Unlock()
		saveLibraryLater()
		if out == nil {
			out = map[string]any{"ok": true}
		}
		writeJSON(w, out)
	})

	// ---- 멀티뷰 프리셋 ----
	mux.HandleFunc("/api/lib/presets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var raw json.RawMessage
			if json.NewDecoder(r.Body).Decode(&raw) != nil {
				http.Error(w, "bad", 400)
				return
			}
			libMu.Lock()
			lib.Presets = raw
			libMu.Unlock()
			saveLibraryLater()
			w.WriteHeader(204)
			return
		}
		libMu.Lock()
		defer libMu.Unlock()
		if lib.Presets == nil {
			w.Write([]byte("[]"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(lib.Presets)
	})

	// ---- 로그인 계정 재생목록 목록 / 담기 ----
	mux.HandleFunc("/api/ytlists", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := reqCtx(r)
		defer cancel()
		j, err := itPost(ctx, "browse", map[string]any{"browseId": "FEplaylist_aggregation"}, true)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		var out []map[string]string
		for _, it := range parsePage(j).Items {
			if it.Type == "playlist" && it.ID != "LL" && !strings.HasPrefix(it.ID, "RD") {
				out = append(out, map[string]string{"id": it.ID, "title": it.Title, "count": it.Count})
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/act/ytlist", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct{ PlaylistID, VideoID string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.PlaylistID == "" || !validID(b.VideoID) {
			http.Error(w, "bad", 400)
			return
		}
		ctx, cancel := reqCtx(r)
		defer cancel()
		_, err := itPost(ctx, "browse/edit_playlist", map[string]any{"playlistId": b.PlaylistID,
			"actions": []any{map[string]any{"action": "ACTION_ADD_VIDEO", "addedVideoId": b.VideoID}}}, true)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
		w.WriteHeader(204)
	})

	// ---- 장면 저장 (사진 폴더\TubeDeck) ----
	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, 40<<20))
		if err != nil || len(b) < 8 || string(b[1:4]) != "PNG" {
			http.Error(w, "bad image", 400)
			return
		}
		dir := snapDir()
		os.MkdirAll(dir, 0755)
		name := safeName(r.URL.Query().Get("name"))
		if name == "" {
			name = "TubeDeck"
		}
		fn := filepath.Join(dir, fmt.Sprintf("%s_%s.png", name, time.Now().Format("20060102_150405")))
		if err := os.WriteFile(fn, b, 0644); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"path": fn})
	})
	mux.HandleFunc("/api/openfolder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		switch r.URL.Query().Get("which") {
		case "snap":
			os.MkdirAll(snapDir(), 0755)
			openFolder(snapDir())
		case "offline":
			os.MkdirAll(offlineDir(), 0755)
			openFolder(offlineDir())
		}
		w.WriteHeader(204)
	})

	// ---- 항상 위 미니 창 ----
	mux.HandleFunc("/api/miniwin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		var b struct {
			ID string
			T  float64
		}
		json.NewDecoder(r.Body).Decode(&b)
		if !validID(b.ID) && !(strings.HasPrefix(b.ID, "tv:") && tvByID(b.ID[3:]) != nil) && lvGet(b.ID) == nil {
			http.Error(w, "bad", 400)
			return
		}
		u := fmt.Sprintf("%s#/miniwin/%s?t=%d", appURL, b.ID, int(b.T))
		if !openMiniWindow(u) {
			writeErr(w, 500, errors.New("미니 창을 열지 못했습니다"))
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/miniwin/top", func(w http.ResponseWriter, r *http.Request) {
		// 미니 창이 뜬 뒤 '항상 위'로 고정 (on=0이면 해제)
		setMiniTopmost(r.URL.Query().Get("on") != "0", r.URL.Query().Get("place") == "1")
		w.WriteHeader(204)
	})

	mux.HandleFunc("/api/miniwin/close", func(w http.ResponseWriter, r *http.Request) {
		closeMiniWindow()
		w.WriteHeader(204)
	})

	// ---- 새 영상·라이브 알림 ----
	mux.HandleFunc("/api/notify", handleNotify)
}

func snapDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Pictures", "TubeDeck")
}

var reBadName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func safeName(s string) string {
	s = strings.TrimSpace(reBadName.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return strings.TrimSpace(s)
}

// ---------------- 알림 ----------------

func handleNotify(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	var items []Item
	expired := false
	if loggedIn() {
		if j, err := itPost(ctx, "browse", map[string]any{"browseId": "FEsubscriptions"}, true); err == nil && ytLoggedOut(j) {
			expired = true // 저장해 둔 유튜브 로그인이 풀림 → 알림 창에 알림
		} else if err == nil {
			for _, it := range parsePage(j).Items {
				if it.Type == "video" {
					items = append(items, it)
				}
				if len(items) >= 40 {
					break
				}
			}
		}
	}
	for _, s := range librarySubs() {
		for i, it := range channelLatest(ctx, s) {
			if i >= 3 {
				break
			}
			items = append(items, it)
		}
	}
	libMu.Lock()
	seen := map[string]bool{}
	for _, id := range lib.NotifySeen {
		seen[id] = true
	}
	first := len(lib.NotifySeen) == 0
	var fresh []Item
	for _, it := range items {
		key := it.ID
		if it.Live {
			key = "live:" + it.ID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		lib.NotifySeen = append(lib.NotifySeen, key)
		// 오래된 영상은 알리지 않음 (처음 한 번은 모두 '본 것'으로)
		if !first && (it.Live || ageSeconds(it.Published) < 2*86400) {
			fresh = append(fresh, it)
		}
	}
	if len(lib.NotifySeen) > 3000 {
		lib.NotifySeen = lib.NotifySeen[len(lib.NotifySeen)-3000:]
	}
	libMu.Unlock()
	saveLibraryLater()
	if fresh == nil {
		fresh = []Item{}
	}
	// 최근 목록(종 모양 버튼에 보여 줄 것)
	recent := items
	if len(recent) > 30 {
		recent = recent[:30]
	}
	writeJSON(w, map[string]any{"fresh": fresh, "recent": recent, "expired": expired})
}
