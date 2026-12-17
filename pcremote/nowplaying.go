package main

import (
	"path/filepath"
	"strings"
	"sync/atomic"
)

// 지금 재생 중: St = "playing" | "paused" | "none" | ""(모름)
type npInfo struct {
	St, Title, Artist, App string
}

// MineMusic·TubeDeck이 재생 중이면 그것을 (가장 정확), 아니면 Windows 미디어 세션
func nowPlaying() map[string]any {
	var mine map[string]any
	for _, id := range []string{"music", "tubedeck"} {
		p, ok := appPeer(id)
		if !ok {
			continue
		}
		st := appStatus(p)
		if r, _ := st["running"].(bool); !r {
			continue
		}
		if pl, _ := st["playing"].(bool); pl {
			mine = st
			break
		}
		if t, _ := st["title"].(string); t != "" && mine == nil {
			mine = st
		}
	}
	if mine != nil {
		if pl, _ := mine["playing"].(bool); pl {
			return map[string]any{"t": "np", "st": "playing", "title": mine["title"], "artist": mine["sub"], "app": mine["name"]}
		}
	}
	sys := npSystem()
	if sys.St == "playing" || sys.St == "paused" {
		return map[string]any{"t": "np", "st": sys.St, "title": sys.Title, "artist": sys.Artist, "app": npAppName(sys.App)}
	}
	if mine != nil {
		return map[string]any{"t": "np", "st": "paused", "title": mine["title"], "artist": mine["sub"], "app": mine["name"]}
	}
	return map[string]any{"t": "np", "st": sys.St}
}

// 'Spotify.exe' · 'MSEdge' · 'SpotifyAB.SpotifyMusic_zpdnekdrzrea0!Spotify' → 보기 좋은 이름
func npAppName(id string) string {
	if id == "" {
		return ""
	}
	if i := strings.LastIndex(id, "!"); i >= 0 {
		id = id[i+1:]
	}
	id = strings.TrimSuffix(filepath.Base(strings.ReplaceAll(id, `\`, "/")), ".exe")
	switch strings.ToLower(id) {
	case "msedge", "msedgewebview2":
		return "Edge"
	case "chrome":
		return "Chrome"
	case "minemusicplayer":
		return "MineMusic"
	case "minetubedeck":
		return "TubeDeck"
	}
	return id
}

var npBusy atomic.Bool
