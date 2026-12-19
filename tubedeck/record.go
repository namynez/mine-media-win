package main

// ---------------- 녹화 (PC) ----------------
// 일반 영상: 표시한 구간만 받아서 그 자리에서 정확히 잘라 mp4 로 (다시 압축 — 그래픽카드 가속이 되면 그것, 가장 좋은 화질 원본에서)
// 생방송: 누른 때부터 멈출 때까지 방송 조각을 다시 압축 없이 그대로 이어 담고, 멈추거나 방송이 끝나면 mp4 로
// 저장: 동영상\MineMedia 녹화 → 내 동영상에 바로 보임. 녹화가 남아 있으면 창을 닫아도 끝나지 않음.
//
// POST /api/rec/clip {id, start, end}   (id: 유튜브 ID, 보관본이 있으면 그 파일, lv:내 동영상도 됨)
// POST /api/rec/live {id, back}          (back: 이미 지나간 몇 초 전부터 — 유튜브가 남겨 둔 만큼)
// POST /api/rec/stop {rid}
// POST /api/rec/reveal {rid}             (폴더에서 보기)
// GET  /api/rec/list

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type recJob struct {
	RID      string  `json:"rid"`
	ID       string  `json:"id"`
	Kind     string  `json:"kind"` // clip | live
	Title    string  `json:"title"`
	State    string  `json:"state"` // prepare | running | finishing | done | error | cancelled
	Start    float64 `json:"start,omitempty"`
	End      float64 `json:"end,omitempty"`
	Progress float64 `json:"progress"`
	Secs     float64 `json:"secs"` // 담은 길이(초)
	Back     float64 `json:"back,omitempty"`
	Size     int64   `json:"size"`
	Path     string  `json:"path,omitempty"`
	LV       string  `json:"lv,omitempty"`
	Err      string  `json:"err,omitempty"`
	Height   int     `json:"height,omitempty"`
	At       int64   `json:"at"`

	stopReq bool
	stdin   io.WriteCloser
	cancel  context.CancelFunc
}

var recs = struct {
	sync.Mutex
	m     map[string]*recJob
	order []string
}{m: map[string]*recJob{}}

const recMaxLive = 12 * time.Hour

// 진행 중인 녹화가 있으면 창을 닫아도 끝내지 않음
func recBusy() bool {
	recs.Lock()
	defer recs.Unlock()
	for _, j := range recs.m {
		if j.State == "prepare" || j.State == "running" || j.State == "finishing" {
			return true
		}
	}
	return false
}

func recDir() string {
	for _, p := range userPlaces() {
		if p[0] == "동영상" {
			return filepath.Join(p[1], "MineMedia 녹화")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Videos", "MineMedia 녹화")
}

func recTimeLabel(t float64) string {
	s := int(t + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d시간%02d분%02d초", s/3600, s/60%60, s%60)
	}
	if s >= 60 {
		return fmt.Sprintf("%d분%02d초", s/60, s%60)
	}
	return fmt.Sprintf("%d초", s)
}

// 겹치지 않는 저장 이름
func recOutPath(title, suffix string) string {
	base := safeName(title)
	if base == "" {
		base = "TubeDeck"
	}
	dir := recDir()
	for i := 1; ; i++ {
		n := base + " (" + suffix + ")"
		if i > 1 {
			n += fmt.Sprintf(" %d", i)
		}
		p := filepath.Join(dir, n+".mp4")
		if !fileExists(p) && !fileExists(p+".rec-tmp") {
			return p
		}
	}
}

func recAdd(j *recJob) {
	recs.Lock()
	j.RID = strconv.FormatInt(time.Now().UnixNano(), 36)
	j.At = time.Now().UnixMilli()
	recs.m[j.RID] = j
	recs.order = append(recs.order, j.RID)
	// 끝난 기록은 오래된 것부터 지워 30개 안쪽으로
	for len(recs.order) > 30 {
		k := -1
		for i, id := range recs.order {
			if o := recs.m[id]; o == nil || o.State == "done" || o.State == "error" || o.State == "cancelled" {
				k = i
				break
			}
		}
		if k < 0 {
			break
		}
		delete(recs.m, recs.order[k])
		recs.order = append(recs.order[:k], recs.order[k+1:]...)
	}
	recs.Unlock()
}

func recSet(j *recJob, f func()) {
	recs.Lock()
	f()
	recs.Unlock()
}

func recFail(j *recJob, err error) {
	logf("녹화 실패 %s %s: %v", j.Kind, j.ID, err)
	recSet(j, func() {
		if j.stopReq && j.Kind == "clip" {
			j.State, j.Err = "cancelled", ""
		} else {
			j.State, j.Err = "error", err.Error()
		}
	})
}

// 다 만든 파일을 내 동영상에 넣음
func recFinish(j *recJob, tmp, out string) {
	if err := os.Rename(tmp, out); err != nil {
		recFail(j, err)
		return
	}
	var lvid string
	if it := lvAddPath(out, true); it != nil {
		lvid = it.ID
	}
	st, _ := os.Stat(out)
	recSet(j, func() {
		j.State, j.Path, j.LV, j.Progress = "done", out, lvid, 1
		if st != nil {
			j.Size = st.Size()
		}
	})
	logf("녹화 저장 %s → %s", j.ID, out)
	if !recUIOpen() {
		trayHostNotify(appName, "녹화를 저장했어요: "+filepath.Base(out))
	}
}

// 창이 열려 있나 (최근 신호)
func recUIOpen() bool { return time.Since(time.Unix(lastPing.Load(), 0)) < idleTimeout }

// ---- ffmpeg 진행 읽기 (-progress pipe:1) ----
var reOutTime = regexp.MustCompile(`^out_time_(?:us|ms)=(\d+)`)

func recRun(j *recJob, ctx context.Context, args []string, onTime func(sec float64)) (string, error) {
	cmd := exec.CommandContext(ctx, ffBin("ffmpeg"), args...)
	hideWindow(cmd)
	stdin, _ := cmd.StdinPipe()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var errb strings.Builder
	cmd.Stderr = &limitWriter{b: &errb, n: 4000}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	recSet(j, func() { j.stdin = stdin })
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		if m := reOutTime.FindStringSubmatch(sc.Text()); m != nil && onTime != nil {
			us, _ := strconv.ParseFloat(m[1], 64)
			onTime(us / 1e6) // out_time_ms 도 실제로는 마이크로초
		}
	}
	err = cmd.Wait()
	recSet(j, func() { j.stdin = nil })
	return errb.String(), err
}

type limitWriter struct {
	b *strings.Builder
	n int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.b.Len() < w.n {
		w.b.Write(p[:min(len(p), w.n-w.b.Len())])
	}
	return len(p), nil
}

// ---- 일반 영상: 구간 ----

// 가장 좋은 영상(소리 없는 것 우선, HDR 은 색이 바뀌므로 SDR 우선)과 가장 좋은 소리
func recPickFormats(fs []ytFormat) (v, a *ytFormat) {
	vscore := func(f *ytFormat) float64 {
		s := math.Min(f.Height, 2160)*1000 + f.FPS*5 + f.TBR/1000
		if dr := strings.ToUpper(f.DynamicRange); dr != "" && dr != "SDR" {
			s -= 500000
		}
		if f.ACodec != "" && f.ACodec != "none" {
			s -= 1
		}
		return s
	}
	for i := range fs {
		f := &fs[i]
		if !strings.HasPrefix(f.Protocol, "http") || f.URL == "" || f.FormatID == "" {
			continue
		}
		if f.VCodec != "" && f.VCodec != "none" && f.Height > 0 {
			if v == nil || vscore(f) > vscore(v) {
				v = f
			}
		} else if f.ACodec != "" && f.ACodec != "none" {
			if a == nil || f.LangPref > a.LangPref || (f.LangPref == a.LangPref && f.ABR > a.ABR) {
				a = f
			}
		}
	}
	return
}

func recEncArgs(enc string) []string {
	switch enc {
	case "h264_nvenc":
		return []string{"-c:v", enc, "-preset", "p5", "-tune", "hq", "-rc", "vbr", "-cq", "19", "-b:v", "0", "-profile:v", "high"}
	case "h264_qsv":
		return []string{"-c:v", enc, "-preset", "slow", "-global_quality", "20", "-profile:v", "high"}
	case "h264_amf":
		return []string{"-c:v", enc, "-quality", "quality", "-rc", "cqp", "-qp_i", "18", "-qp_p", "20", "-profile:v", "high"}
	}
	return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "18", "-profile:v", "high"}
}

func recClip(j *recJob) {
	ctx, cancel := context.WithCancel(context.Background())
	recSet(j, func() { j.cancel = cancel })
	defer cancel()
	if !ffReady() {
		go ensureFFmpeg()
		for i := 0; i < 120 && !ffReady(); i++ {
			time.Sleep(time.Second)
		}
		if !ffReady() {
			recFail(j, errors.New("동영상 도구(ffmpeg)를 받지 못했습니다"))
			return
		}
	}
	var vsrc, asrc string
	height := 0
	switch {
	case strings.HasPrefix(j.ID, "lv:"):
		it := lvGet(j.ID)
		if it == nil {
			recFail(j, errors.New("내 동영상에서 찾지 못했습니다"))
			return
		}
		vsrc = it.Path
		if j.Title == "" {
			recSet(j, func() { j.Title = strings.TrimSuffix(it.Name, filepath.Ext(it.Name)) })
		}
	case offlineFilePath(j.ID) != "": // 보관해 둔 파일이 있으면 그걸로 (빠르고 받을 것 없음)
		vsrc = offlineFilePath(j.ID)
	default:
		rctx, rc := context.WithTimeout(ctx, 90*time.Second)
		res, err := getResolved(rctx, j.ID, false)
		rc()
		if err != nil {
			recFail(j, err)
			return
		}
		if res.info.IsLive {
			recFail(j, errors.New("생방송은 구간 녹화 대신 [녹화]로 담아 주세요"))
			return
		}
		if j.Title == "" {
			recSet(j, func() { j.Title = res.info.Title })
		}
		v, a := recPickFormats(res.info.Formats)
		if v == nil {
			recFail(j, errors.New("녹화할 영상 형식을 찾지 못했습니다"))
			return
		}
		height = int(v.Height)
		vsrc = appURL + "v/" + j.ID + "/" + url.PathEscape(v.FormatID) // 재생기와 같은 중계 (머리글·구간 요청·403 때 다시 해석)
		if a != nil && (v.ACodec == "" || v.ACodec == "none") {
			asrc = appURL + "v/" + j.ID + "/" + url.PathEscape(a.FormatID)
		}
	}
	dur := j.End - j.Start
	out := recOutPath(j.Title, "구간 "+recTimeLabel(j.Start)+"-"+recTimeLabel(j.End))
	os.MkdirAll(filepath.Dir(out), 0755)
	tmp := out + ".rec-tmp"
	recSet(j, func() { j.State, j.Secs, j.Height = "running", dur, height })
	ss := strconv.FormatFloat(j.Start, 'f', 3, 64)
	build := func(enc string) []string {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-y"}
		in := func(src string) {
			if strings.HasPrefix(src, "http") {
				args = append(args, "-rw_timeout", "60000000")
			}
			args = append(args, "-ss", ss, "-i", src) // 입력 앞에서 찾아가도 다시 압축하므로 그 자리부터 정확히
		}
		in(vsrc)
		if asrc != "" {
			in(asrc)
		}
		args = append(args, "-t", strconv.FormatFloat(dur, 'f', 3, 64), "-map", "0:v:0")
		if asrc != "" {
			args = append(args, "-map", "1:a:0")
		} else {
			args = append(args, "-map", "0:a:0?")
		}
		args = append(args, recEncArgs(enc)...)
		args = append(args, "-pix_fmt", "yuv420p", "-tag:v", "avc1", "-c:a", "aac", "-b:a", "192k",
			"-movflags", "+faststart", "-f", "mp4", tmp)
		return args
	}
	onTime := func(t float64) {
		recSet(j, func() {
			if dur > 0 {
				j.Progress = math.Min(0.99, t/dur)
			}
		})
	}
	enc := lvEncoder()
	logf("구간 녹화 %s %.2f~%.2f (%s, %dp)", j.ID, j.Start, j.End, enc, height)
	msg, err := recRun(j, ctx, build(enc), onTime)
	if err != nil && enc != "libx264" && ctx.Err() == nil {
		logf("구간 녹화 %s: %s 실패, CPU 로 다시 (%s)", j.ID, enc, strings.TrimSpace(msg))
		msg, err = recRun(j, ctx, build("libx264"), onTime)
	}
	if err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			recSet(j, func() { j.State = "cancelled" })
			return
		}
		recFail(j, fmt.Errorf("녹화하지 못했습니다: %s", strings.TrimSpace(firstLine(msg))))
		return
	}
	recFinish(j, tmp, out)
}

// 오류 글 중 쓸모 있는 줄 (긴 주소는 줄임)
var reLongURL = regexp.MustCompile(`https?://\S{60,}`)

func firstLine(s string) string {
	s = reLongURL.ReplaceAllStringFunc(strings.TrimSpace(s), func(u string) string { return u[:40] + "…" })
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- { // 마지막 줄이 보통 원인
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 300 {
				l = l[:300]
			}
			return l
		}
	}
	return ""
}

// ---- 생방송 ----

// 재생목록의 조각 길이들 (뒤에서부터 back 초 앞을 고르기 위해)
func recLiveSegs(ctx context.Context, src string) []float64 {
	req, _ := http.NewRequestWithContext(ctx, "GET", src, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out []float64
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(ln, "#EXTINF:") {
			v := strings.TrimPrefix(ln, "#EXTINF:")
			if i := strings.IndexByte(v, ','); i >= 0 {
				v = v[:i]
			}
			d, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
			out = append(out, d)
		}
	}
	return out
}

// 새 ffmpeg(7.1~)는 HLS 조각 주소에 흔한 확장자가 없으면 보안상 거부함 — TubeDeck 중계(/hls/s?u=…)는 확장자가 없으므로 끔
var hlsPicky struct {
	sync.Once
	ok bool
}

func hlsInArgs() []string {
	hlsPicky.Do(func() {
		cmd := exec.Command(ffBin("ffmpeg"), "-hide_banner", "-h", "demuxer=hls")
		hideWindow(cmd)
		b, _ := cmd.Output()
		hlsPicky.ok = strings.Contains(string(b), "extension_picky")
	})
	if hlsPicky.ok {
		return []string{"-extension_picky", "0"}
	}
	return nil
}

func recLive(j *recJob, back float64) {
	ctx, cancel := context.WithTimeout(context.Background(), recMaxLive)
	recSet(j, func() { j.cancel = cancel })
	defer cancel()
	if !ffReady() {
		go ensureFFmpeg()
		for i := 0; i < 120 && !ffReady(); i++ {
			time.Sleep(time.Second)
		}
		if !ffReady() {
			recFail(j, errors.New("동영상 도구(ffmpeg)를 받지 못했습니다"))
			return
		}
	}
	rctx, rc := context.WithTimeout(ctx, 90*time.Second)
	res, err := getResolved(rctx, j.ID, false)
	rc()
	if err != nil {
		recFail(j, err)
		return
	}
	if !res.info.IsLive {
		recFail(j, errors.New("생방송이 아닙니다 (구간 녹화를 쓰세요)"))
		return
	}
	if j.Title == "" {
		recSet(j, func() { j.Title = res.info.Title })
	}
	lu := liveVariant(res.info.Formats, 100000) // 가장 높은 화질
	if lu == "" {
		recFail(j, errors.New("생방송 주소를 찾지 못했습니다"))
		return
	}
	src := appURL + "hls/m?u=" + b64(lu)
	idx, got := -1, 0.0
	if back > 0 {
		sctx, sc := context.WithTimeout(ctx, 20*time.Second)
		segs := recLiveSegs(sctx, src)
		sc()
		n := 0
		for i := len(segs) - 1; i >= 0 && got < back; i-- {
			got += segs[i]
			n++
		}
		if n > 0 {
			idx = -n
		}
	}
	h := 0
	for _, f := range res.info.Formats {
		if (f.URL == lu || f.ManifestURL == lu) && f.Height > 0 {
			h = int(f.Height)
		}
	}
	out := recOutPath(j.Title, "생방송 "+time.Now().Format("2006-01-02 15-04"))
	os.MkdirAll(filepath.Dir(out), 0755)
	ts := out + ".ts.rec-tmp"
	tmp := out + ".rec-tmp"
	recSet(j, func() { j.State, j.Back, j.Height = "running", got, h })
	logf("생방송 녹화 %s (%dp, %.0f초 전부터)", j.ID, h, got)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-y", "-rw_timeout", "60000000"}
	args = append(args, hlsInArgs()...)
	args = append(args, "-live_start_index", strconv.Itoa(idx), "-i", src,
		"-map", "0:v?", "-map", "0:a?", "-c", "copy", "-f", "mpegts", ts)
	msg, err := recRun(j, ctx, args, func(t float64) { recSet(j, func() { j.Secs = t }) })
	recs.Lock()
	stopped := j.stopReq
	recs.Unlock()
	st, _ := os.Stat(ts)
	if st == nil || st.Size() < 50000 {
		os.Remove(ts)
		if err == nil || stopped {
			err = errors.New("담긴 장면이 없습니다")
		}
		recFail(j, fmt.Errorf("녹화하지 못했습니다: %v %s", err, strings.TrimSpace(firstLine(msg))))
		return
	}
	if err != nil && !stopped {
		logf("생방송 녹화 %s 끊김(담은 데까지 저장): %v %s", j.ID, err, firstLine(msg))
	}
	// mp4 로 옮겨 담기 (다시 압축 없음)
	recSet(j, func() { j.State = "finishing" })
	mctx, mc := context.WithTimeout(context.Background(), 30*time.Minute)
	defer mc()
	cmd := exec.CommandContext(mctx, ffBin("ffmpeg"), "-hide_banner", "-loglevel", "error", "-y", "-i", ts,
		"-map", "0:v?", "-map", "0:a?", "-c", "copy", "-bsf:a", "aac_adtstoasc", "-movflags", "+faststart", "-f", "mp4", tmp)
	hideWindow(cmd)
	if b, e := cmd.CombinedOutput(); e != nil {
		os.Remove(tmp)
		logf("생방송 녹화 mp4 로 옮기기 실패, .ts 로 남김: %v %s", e, firstLine(string(b)))
		tsOut := strings.TrimSuffix(out, ".mp4") + ".ts"
		recFinish(j, ts, tsOut)
		return
	}
	os.Remove(ts)
	recFinish(j, tmp, out)
}

func recStop(rid string) bool {
	recs.Lock()
	j := recs.m[rid]
	if j == nil || (j.State != "running" && j.State != "prepare") {
		recs.Unlock()
		return false
	}
	j.stopReq = true
	stdin, cancel, kind := j.stdin, j.cancel, j.Kind
	recs.Unlock()
	if kind == "live" && stdin != nil {
		io.WriteString(stdin, "q") // ffmpeg 를 곱게 멈춤 (담은 데까지 파일이 온전함)
		go func() {
			time.Sleep(15 * time.Second)
			recs.Lock()
			still := j.State == "running"
			recs.Unlock()
			if still && cancel != nil {
				cancel()
			}
		}()
		return true
	}
	if cancel != nil {
		cancel()
	}
	return true
}

func recList() []*recJob {
	recs.Lock()
	defer recs.Unlock()
	out := make([]*recJob, 0, len(recs.order))
	for i := len(recs.order) - 1; i >= 0; i-- {
		if j := recs.m[recs.order[i]]; j != nil {
			c := *j
			c.stdin, c.cancel = nil, nil
			out = append(out, &c)
		}
	}
	return out
}

func registerRecHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/rec/clip", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || onAndroid {
			http.Error(w, "POST only (PC)", 405)
			return
		}
		var b struct {
			ID         string
			Title      string
			Start, End float64
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !(validID(b.ID) || strings.HasPrefix(b.ID, "lv:")) {
			http.Error(w, "bad", 400)
			return
		}
		if b.Start < 0 {
			b.Start = 0
		}
		if b.End-b.Start < 0.3 {
			writeErr(w, 400, errors.New("구간이 너무 짧습니다"))
			return
		}
		j := &recJob{ID: b.ID, Kind: "clip", Title: b.Title, State: "prepare", Start: b.Start, End: b.End}
		recAdd(j)
		go recClip(j)
		writeJSON(w, j)
	})
	mux.HandleFunc("/api/rec/live", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || onAndroid {
			http.Error(w, "POST only (PC)", 405)
			return
		}
		var b struct {
			ID    string
			Title string
			Back  float64
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !validID(b.ID) {
			http.Error(w, "bad", 400)
			return
		}
		recs.Lock()
		for _, o := range recs.m {
			if o.Kind == "live" && o.ID == b.ID && (o.State == "prepare" || o.State == "running") {
				recs.Unlock()
				writeErr(w, 409, errors.New("이미 이 방송을 녹화하고 있습니다"))
				return
			}
		}
		recs.Unlock()
		j := &recJob{ID: b.ID, Kind: "live", Title: b.Title, State: "prepare"}
		recAdd(j)
		go recLive(j, math.Max(0, math.Min(b.Back, 4*3600)))
		writeJSON(w, j)
	})
	mux.HandleFunc("/api/rec/stop", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ RID string }
		json.NewDecoder(r.Body).Decode(&b)
		if !recStop(b.RID) {
			writeErr(w, 404, errors.New("멈출 녹화가 없습니다"))
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/rec/reveal", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ RID string }
		json.NewDecoder(r.Body).Decode(&b)
		recs.Lock()
		j := recs.m[b.RID]
		p := ""
		if j != nil {
			p = j.Path
		}
		recs.Unlock()
		if p != "" && fileExists(p) {
			revealFile(p)
		} else {
			os.MkdirAll(recDir(), 0755)
			openFolder(recDir())
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/rec/list", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"recs": recList(), "dir": recDir()})
	})
}
