package main

// 한 영상에 여러 곡이 이어진 '영상 전체' 곡(챕터 없음): 곡 사이 조용한 곳을 찾아 다음 곡·이전 곡 버튼으로 건너뜀 (PC 만, ffmpeg)
// GET /api/silence?id=<영상ID> → {"points":[초,...], "dur":초}
//   points = 다음 곡이 시작하는 곳(조용한 구간이 끝나는 곳). 영상 처음·끝은 넣지 않음.
// 소리를 4kHz 한 채널 PCM 으로 풀어 0.1초마다 크기(dB)를 재고, 곡 크기(중앙값)보다 한참 작은 구간을 찾음.
// 결과는 seg/<ID>.sil.json 에 남겨 둠.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type silenceResult struct {
	Points []float64 `json:"points"`
	Dur    float64   `json:"dur"`
	V      int       `json:"v"`
}

const silenceVer = 1

var silMu sync.Map

func silenceFile(id string) string { return filepath.Join(appDir, "seg", id+".sil.json") }

func silencePoints(id string) (*silenceResult, error) {
	cache := silenceFile(id)
	if b, err := os.ReadFile(cache); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil && r.V == silenceVer {
			return &r, nil
		}
	}
	l, _ := silMu.LoadOrStore(id, &sync.Mutex{})
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	if b, err := os.ReadFile(cache); err == nil {
		var r silenceResult
		if json.Unmarshal(b, &r) == nil && r.V == silenceVer {
			return &r, nil
		}
	}
	j := startAudio(id)
	select {
	case <-j.done:
	case <-time.After(10 * time.Minute):
		return nil, errors.New("영상 소리를 받는 데 너무 오래 걸려요")
	}
	if j.err != nil {
		return nil, j.err
	}
	ff, err := lmEnsureFFmpeg()
	if err != nil {
		return nil, err
	}
	db, err := levelsDB(ff, j.path)
	if err != nil {
		return nil, err
	}
	r := &silenceResult{Points: findSongGaps(db, 0.1), Dur: float64(len(db)) * 0.1, V: silenceVer}
	os.MkdirAll(filepath.Dir(cache), 0755)
	if b, err := json.Marshal(r); err == nil {
		os.WriteFile(cache, b, 0644)
	}
	return r, nil
}

// 0.1초마다 소리 크기 (dBFS)
func levelsDB(ff, src string) ([]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", src, "-map", "0:a:0", "-ac", "1", "-ar", "4000", "-f", "s16le", "-")
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	const win = 400 // 0.1초
	buf := make([]byte, win*2)
	var db []float64
	for {
		n, err := io.ReadFull(out, buf)
		if n >= 2 {
			var sum float64
			k := n / 2
			for i := 0; i < k; i++ {
				v := float64(int16(binary.LittleEndian.Uint16(buf[i*2:]))) / 32768
				sum += v * v
			}
			rms := math.Sqrt(sum / float64(k))
			db = append(db, 20*math.Log10(rms+1e-6))
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil && len(db) == 0 {
		return nil, err
	}
	return db, nil
}

// 곡 사이 찾기: 곡 크기(중앙값)보다 22dB 넘게 작은(-62~-30dBFS 사이로 맞춤) 구간이 0.6초 넘게 이어지면 후보.
// 너무 가까운 후보(30초 안)는 더 길고 조용한 쪽만 남김. 처음·끝 10초 안은 뺌.
func findSongGaps(db []float64, step float64) []float64 {
	n := len(db)
	if n == 0 {
		return nil
	}
	total := float64(n) * step
	s := append([]float64(nil), db...)
	sort.Float64s(s)
	med := s[n/2]
	th := math.Max(-62, math.Min(-30, med-22))
	type cand struct{ start, end, score float64 }
	var cs []cand
	minRun := int(math.Ceil(0.6 / step))
	for i := 0; i < n; {
		if db[i] >= th {
			i++
			continue
		}
		j := i
		sum := 0.0
		for j < n && db[j] < th {
			sum += db[j]
			j++
		}
		if j-i >= minRun {
			st, en := float64(i)*step, float64(j)*step
			mean := sum / float64(j-i)
			if st > 10 && en < total-10 {
				cs = append(cs, cand{st, en, (en - st) + (th-mean)/10})
			}
		}
		i = j
	}
	sort.Slice(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	var keep []cand
	for _, c := range cs {
		ok := true
		for _, k := range keep {
			if math.Abs(c.end-k.end) < 30 {
				ok = false
				break
			}
		}
		if ok {
			keep = append(keep, c)
		}
	}
	var pts []float64
	for _, k := range keep {
		p := k.end - 0.2 // 다음 곡 첫소리 바로 앞
		if p < k.start {
			p = k.start
		}
		pts = append(pts, math.Round(p*10)/10)
	}
	sort.Float64s(pts)
	return pts
}

// 곡 구간: 이미 알면 그것(설명란·댓글 시간표·챕터·지난 분석), 아니면 조용한 곳 분석(PC: ffmpeg, 폰: 앱이 잰 크기 → /api/silence/levels)
// + 설명란·고정 댓글의 번호 목록이 곡 수와 맞으면 제목
// dur: 화면이 아는 영상 길이 (시간표가 앞부분만 덮는지 보려고, 모르면 0)
func analyzeMarks(id string, dur float64) ([]Mark, float64, error) {
	if m, ok := marksGet(id); ok && marksComplete(id, m, dur) {
		return m, 0, nil
	}
	res, err := silencePoints(id)
	if err != nil {
		return nil, 0, err
	}
	if m, ok := marksGet(id); ok && marksComplete(id, m, res.Dur) { // 기다리는 동안 다른 쪽이 끝냈으면
		return m, res.Dur, nil
	}
	return gapMarks(id, res.Points, res.Dur), res.Dur, nil
}

// 곡 사이 시각들(분석) → 곡 구간: 분석한 경계가 뼈대, 제목은 시간표(챕터·설명란·댓글)·찾아 둔 제목에서 (mergeMarks),
// 남은 빈 곡은 시각 없는 목록이 곡 수와 맞을 때만. 제목 없는 곡은 화면에 '곡 정보 없음' → AI(PC)·다음 다시 보기로 채워 감
func gapMarks(id string, points []float64, dur float64) []Mark {
	defer marksDonePut(id, dur)
	if segOK() {
		defer func() { go songIDKick(id) }() // 제목 없는 곡이 남으면 AI(있으면)로 가사 찾기 (PC)
	}
	m := buildMarks(id, points, dur)
	marksPut(id, m)
	logf("곡 구간 %s: 분석 %d곡 (제목 %d곡, 영상 %.0f초)", id, len(m), titledCount(m), dur)
	return m
}

// 영상 정보에서 찾은 제목 재료 (폰이 조금씩 분석해 자주 물어도 유튜브에는 10분에 한 번)
type trackSrc struct {
	timed  []Mark
	titles []string
	music  []ytMusic
	at     time.Time
}

var trackSrcCache sync.Map

func trackSourcesCached(id string, dur float64) trackSrc {
	if v, ok := trackSrcCache.Load(id); ok && time.Since(v.(trackSrc).at) < 10*time.Minute {
		return v.(trackSrc)
	}
	ts := trackSrc{at: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if in, err := ytVideoInfoX(ctx, id); err == nil {
		ts.timed, ts.titles, _ = trackSources(ctx, in, dur)
		ts.music = in.Music
	}
	trackSrcCache.Store(id, ts)
	return ts
}

// 분석한 경계 + 전에 알던 제목·시간표 → 곡 구간 (저장은 부르는 쪽이)
func buildMarks(id string, points []float64, dur float64) []Mark {
	var titled []Mark
	if m, ok := marksGet(id); ok { // 전에 알던 제목(시간표·AI·동기화로 받은 것)
		titled = append(titled, m...)
	}
	ts := trackSourcesCached(id, dur)
	titled = append(titled, ts.timed...)
	return untimedTitles(mergeMarks(points, titled), ts.titles, ts.music)
}

func marksReply(w http.ResponseWriter, m []Mark, dur float64) {
	pts := []float64{}
	if len(m) < 2 {
		m = []Mark{}
	} else {
		for _, x := range m[1:] {
			pts = append(pts, x.T)
		}
	}
	writeJSON(w, map[string]any{"marks": m, "points": pts, "dur": dur})
}

func registerSilence(mux *http.ServeMux) {
	// GET /api/silence?id= → {marks:[{t,title}], points:[다음 곡 시작], dur}
	//   폰: 아는 것만. 모르면 {need:"levels"} → 앱이 소리를 재서 /api/silence/levels 로
	mux.HandleFunc("/api/silence", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		want, _ := strconv.ParseFloat(r.URL.Query().Get("dur"), 64)
		if !segOK() {
			m, ok := marksGet(id)
			if ok && marksComplete(id, m, want) {
				if hasUntitled(m) && titleRecheckDue(id) { // 폰도 하루 한 번 제목 다시 보기 (설명란·댓글·음악 칸)
					go titleRecheck(id, want)
				}
				marksReply(w, m, 0)
				return
			}
			if len(m) < 2 {
				m = []Mark{}
			}
			writeJSON(w, map[string]any{"marks": m, "points": []float64{}, "need": "levels"})
			return
		}
		m, dur, err := analyzeMarks(id, want)
		if err == nil && hasUntitled(m) && titleRecheckDue(id) { // 빈 곡이 있으면 하루 한 번 제목 다시 보기
			go titleRecheck(id, want)
		}
		if err == nil && hasUntitled(m) {
			go songIDKick(id)
		}
		if err != nil {
			logf("곡 사이 찾기 %s: %v", id, err)
			http.Error(w, err.Error(), 502)
			return
		}
		marksReply(w, m, dur)
	})
	// 이미 아는 곡 구간만 (분석은 하지 않음) — TubeDeck 이 영상을 열 때 물어봄 → {marks, done}
	mux.HandleFunc("/api/marks", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		m, ok := marksGet(id)
		if !ok || len(m) < 2 {
			m = []Mark{}
		}
		writeJSON(w, map[string]any{"marks": m, "done": ok && marksComplete(id, m, 0)})
	})
	// 폰: 분석할 소리 파일 (받기가 끝날 때까지 기다림, 긴 영상이라 15분까지) → {path}
	mux.HandleFunc("/api/silence/src", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if !reVideoID.MatchString(id) {
			http.Error(w, "bad", 400)
			return
		}
		j := startAudio(id)
		select {
		case <-j.done:
		case <-time.After(15 * time.Minute):
			jsonErr(w, 504, "소리를 받는 데 너무 오래 걸려요")
			return
		case <-r.Context().Done():
			return
		}
		if j.err != nil || !fileExists(j.path) {
			jsonErr(w, 502, "소리 파일이 없어요")
			return
		}
		writeJSON(w, map[string]any{"path": j.path})
	})
	// 폰 앱이 잰 0.1초마다 크기(dB, 정수, 쉼표로) → PC 와 같은 방식(findSongGaps)으로 곡 사이 → 곡 구간 저장
	// POST /api/silence/levels?id=  {"step":0.1, "db":"-30,-31,…"}
	mux.HandleFunc("/api/silence/levels", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		var b struct {
			Step    float64 `json:"step"`
			DB      string  `json:"db"`
			Partial bool    `json:"partial"` // 폰 앱이 아직 푸는 중: 지금까지 푼 앞부분만 (임시, 저장 안 함)
		}
		if r.Method != http.MethodPost || !reVideoID.MatchString(id) || json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&b) != nil || b.Step < 0.05 || b.Step > 1 {
			http.Error(w, "bad", 400)
			return
		}
		var db []float64
		for _, f := range strings.Split(b.DB, ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
			if err != nil {
				continue
			}
			db = append(db, v)
		}
		if len(db) < 100 {
			http.Error(w, "too short", 400)
			return
		}
		dur := float64(len(db)) * b.Step
		pts := findSongGaps(db, b.Step)
		if b.Partial { // 끝부분 1분은 조용한 곳이 잘렸을 수 있어 빼고, 임시 목록만 돌려줌
			var keep []float64
			for _, p := range pts {
				if p < dur-60 {
					keep = append(keep, p)
				}
			}
			m := buildMarks(id, keep, 0)
			writeJSON(w, map[string]any{"marks": m, "partial": true, "upto": dur})
			return
		}
		os.MkdirAll(filepath.Dir(silenceFile(id)), 0755)
		if bb, err := json.Marshal(silenceResult{Points: pts, Dur: dur, V: silenceVer}); err == nil {
			os.WriteFile(silenceFile(id), bb, 0644)
		}
		marksReply(w, gapMarks(id, pts, dur), dur)
	})
}
