package main

// 음악: 지금 곡의 재생 정보(코덱·샘플레이트·채널·파일 크기·저장 위치)와 임시 저장 비우기

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 파일 앞뒤를 조금 읽어 코덱을 알아냄
func sniffAudio(p string) (codec string, sr, ch int) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, 0
	}
	defer f.Close()
	head := make([]byte, 256<<10)
	n, _ := io.ReadFull(f, head)
	b := head[:n]
	if st, err := f.Stat(); err == nil && st.Size() > int64(n) { // moov가 뒤에 있는 MP4
		tail := make([]byte, 1<<20)
		off := st.Size() - int64(len(tail))
		if off < int64(n) {
			off = int64(n)
		}
		if m, _ := f.ReadAt(tail, off); m > 0 {
			b = append(b, tail[:m]...)
		}
	}
	switch {
	case len(b) >= 4 && bytes.Equal(b[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}): // WebM/Matroska
		if bytes.Contains(b, []byte("A_OPUS")) {
			return "Opus", 48000, 2
		}
		if bytes.Contains(b, []byte("A_VORBIS")) {
			return "Vorbis", 0, 0
		}
		return "WebM", 0, 0
	case len(b) >= 8 && string(b[4:8]) == "ftyp": // MP4/M4A
		for _, fc := range []string{"mp4a", "Opus", "fLaC", "alac", "ac-3", "ec-3"} {
			i := bytes.Index(b, []byte(fc))
			for i >= 4 && i+4+28 <= len(b) {
				// stsd 안의 소리 항목인지: 앞 4바이트가 상자 크기(작은 값)
				if sz := binary.BigEndian.Uint32(b[i-4 : i]); sz >= 28 && sz < 4096 {
					e := b[i+4:]
					ch = int(binary.BigEndian.Uint16(e[16:18]))
					sr = int(binary.BigEndian.Uint16(e[24:26]))
					name := map[string]string{"mp4a": "AAC", "Opus": "Opus", "fLaC": "FLAC", "alac": "ALAC", "ac-3": "AC-3", "ec-3": "E-AC-3"}[fc]
					if fc == "Opus" {
						sr = 48000
					}
					return name, sr, ch
				}
				j := bytes.Index(b[i+4:], []byte(fc))
				if j < 0 {
					break
				}
				i += 4 + j
			}
		}
		return "MP4", 0, 0
	case len(b) >= 52 && string(b[:4]) == "caff" && string(b[8:12]) == "desc": // CAF (아이폰용 Opus)
		sr := int(math.Float64frombits(binary.BigEndian.Uint64(b[20:28])))
		ch := int(binary.BigEndian.Uint32(b[44:48]))
		name := map[string]string{"opus": "Opus", "aac ": "AAC", "alac": "ALAC", "lpcm": "PCM"}[string(b[28:32])]
		if name == "" {
			name = "CAF"
		}
		return name, sr, ch
	case len(b) >= 4 && string(b[:4]) == "fLaC":
		return "FLAC", 0, 0
	case len(b) >= 4 && string(b[:4]) == "OggS":
		if bytes.Contains(b[:min(len(b), 4096)], []byte("OpusHead")) {
			return "Opus", 48000, 0
		}
		return "Vorbis", 0, 0
	case len(b) >= 4 && string(b[:4]) == "RIFF":
		return "WAV", 0, 0
	case len(b) >= 3 && (string(b[:3]) == "ID3" || b[0] == 0xFF && b[1]&0xE0 == 0xE0):
		return "MP3", 0, 0
	}
	return strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), ".")), 0, 0
}

func registerAudioInfo(mux *http.ServeMux) {
	mux.HandleFunc("/api/audioinfo", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		out := map[string]any{}
		var p string
		if strings.HasPrefix(id, "l:") { // 내 음악 파일
			p = id[2:]
			if !isAudioName(p) && !lmDirect[strings.ToLower(filepath.Ext(p))] {
				http.Error(w, "bad", 400)
				return
			}
			out["where"] = "file"
		} else {
			if !reVideoID.MatchString(id) {
				http.Error(w, "bad id", 400)
				return
			}
			p = findAudioFile(id)
			if p == "" {
				writeJSON(w, map[string]any{"where": "none"})
				return
			}
			if isPinnedFile(filepath.Base(p), pinnedIDs()) {
				out["where"] = "keep"
			} else {
				out["where"] = "temp"
			}
			out["lq"] = fileExists(p + ".lq")
		}
		st, err := os.Stat(p)
		if err != nil {
			writeJSON(w, map[string]any{"where": "none"})
			return
		}
		c, sr, ch := sniffAudio(p)
		out["codec"], out["sr"], out["ch"], out["size"] = c, sr, ch, st.Size()
		writeJSON(w, out)
	})

	// 곡 다시 받기: 받아 둔 파일(임시 저장·보관 모두)을 지우고 지금 가장 좋은 음질로 새로 받음
	mux.HandleFunc("/api/audio/refetch", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if r.Method != http.MethodPost || !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		audioMu.Lock()
		if j, ok := audioJobs[id]; ok {
			select {
			case <-j.done:
			default:
				audioMu.Unlock()
				http.Error(w, "이미 받는 중이에요", 409)
				return
			}
		}
		delete(audioJobs, id)
		audioMu.Unlock()
		if r.URL.Query().Get("fmt") == "aac" { // 아이폰이 이 곡의 Opus(CAF)를 열지 못함 → 이 곡만 AAC로
			ytxForceAAC.Store(id, true)
		} else {
			ytxForceAAC.Delete(id)
		}
		ytxFailMu.Lock()
		delete(ytxFail, id)
		ytxFailMu.Unlock()
		removed := 0
		for k := 0; k < 4; k++ { // 보관·임시 폴더에 여러 형식이 있을 수 있음
			p := findAudioFile(id)
			if p == "" {
				break
			}
			var err error
			for t := 0; t < 4; t++ {
				if err = os.Remove(p); err == nil || os.IsNotExist(err) {
					err = nil
					break
				}
				time.Sleep(400 * time.Millisecond)
			}
			if err != nil {
				w.WriteHeader(500)
				writeJSON(w, map[string]any{"error": "파일을 지우지 못했어요: " + err.Error()})
				return
			}
			os.Remove(p + ".lq")
			removed++
		}
		j := startAudio(id)
		select {
		case <-j.done:
		case <-time.After(170 * time.Second):
			writeJSON(w, map[string]any{"pending": true, "removed": removed})
			return
		case <-r.Context().Done():
			return
		}
		if j.err != nil {
			w.WriteHeader(502)
			writeJSON(w, map[string]any{"error": j.err.Error()})
			return
		}
		out := map[string]any{"removed": removed}
		if st, err := os.Stat(j.path); err == nil {
			c, sr, ch := sniffAudio(j.path)
			out["codec"], out["sr"], out["ch"], out["size"] = c, sr, ch, st.Size()
		}
		writeJSON(w, out)
	})

	// 임시 저장 비우기: 내 리스트 보관 곡과 지금 듣는 곡(skip)은 남김
	mux.HandleFunc("/api/cache/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", 405)
			return
		}
		var b struct {
			Skip []string `json:"skip"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&b)
		skip := map[string]bool{}
		for _, s := range b.Skip {
			skip[s] = true
		}
		pruneMu.Lock()
		defer pruneMu.Unlock()
		pinned := pinnedIDs()
		dir := cacheDir()
		ents, _ := os.ReadDir(dir)
		n, size, kept := 0, int64(0), 0
		for _, e := range ents {
			name := e.Name()
			if e.IsDir() || !isAudioName(name) || isPinnedFile(name, pinned) {
				continue
			}
			id := strings.TrimSuffix(name, filepath.Ext(name))
			if skip[id] {
				kept++
				continue
			}
			p := filepath.Join(dir, name)
			fi, err := e.Info()
			if err != nil {
				continue
			}
			var rerr error
			for try := 0; try < 4; try++ { // 방금 멈춘 곡은 Windows에서 잠깐 잠겨 있을 수 있음
				if rerr = os.Remove(p); rerr == nil || os.IsNotExist(rerr) {
					rerr = nil
					break
				}
				time.Sleep(400 * time.Millisecond)
			}
			if rerr == nil {
				os.Remove(p + ".lq")
				n++
				size += fi.Size()
				audioMu.Lock()
				delete(audioJobs, id)
				audioMu.Unlock()
			} else {
				kept++
			}
		}
		logf("임시 저장 비우기: %d곡 %.1fMB 지움, %d곡 남김", n, float64(size)/1e6, kept)
		writeJSON(w, map[string]any{"removed": n, "size": size, "kept": kept})
	})
}
