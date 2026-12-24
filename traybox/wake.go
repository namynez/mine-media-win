package main

// 이름 불러 깨우기 (12-20 사용자: "음성 인식으로 이름을 부르면 시작하기로 했잖아?")
//   트레이가 마이크를 계속 열어 두고 0.1초씩 크기를 봄 → 말 덩어리(0.4~6초, 0.5초 조용하면 끝)만 AI 도우미 Whisper 로 받아 적음
//   → 받아 적은 말이 부르는 이름(기본 "마인아")으로 시작하면: 뒤에 명령이 있으면 바로 처리, 이름만이면 띵 하고 명령을 들음
//   음악처럼 6초 넘게 이어지는 소리는 받아 적지 않음. 대답을 읽는 동안·명령을 듣는 동안은 쉼.
//   이름 맞추기는 자모로 (첫소리 ㅇ 은 뺌): "마인아" = "마이나", 한 글자 정도 틀려도 됨.

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"
)

const wakeNameDefault = "마인아"

func wakeOn() bool {
	u := voiceUser()
	return voiceActive() && (u.Wake == nil || *u.Wake)
}

func micShareOn() bool { return voiceUser().MicShare }

func setMicShare(on bool) {
	u := voiceUser()
	u.MicShare = on
	if err := saveVoiceUser(u); err != nil {
		logf("마이크 같이 쓰기 저장 실패: %v", err)
	}
	logf("마이크 같이 쓰기: %v", on)
}

var wakePause struct {
	sync.Mutex
	by string // 지금 마이크를 쓰는 다른 앱 (쉬는 까닭)
}

func wakePausedFor() string {
	wakePause.Lock()
	defer wakePause.Unlock()
	return wakePause.by
}

func wakeName() string {
	if n := strings.TrimSpace(voiceUser().WakeName); n != "" {
		return n
	}
	return wakeNameDefault
}

// ---------- 이름 맞추기 ----------

// 한글을 자모로 (첫소리 ㅇ 은 소리가 없어 뺌), 그 밖의 글자는 소문자로, 빈칸·문장부호는 뺌
func jamo(s string) []rune {
	var out []rune
	for _, c := range s {
		switch {
		case c >= 0xAC00 && c <= 0xD7A3:
			k := c - 0xAC00
			l, v, t := k/588, (k%588)/28, k%28
			if l != 11 {
				out = append(out, 0x1100+l)
			}
			out = append(out, 0x1161+v)
			if t > 0 {
				out = append(out, 0x11A7+t)
			}
		case unicode.IsLetter(c) || unicode.IsDigit(c):
			out = append(out, unicode.ToLower(c))
		}
	}
	return out
}

func editDist(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// 말이 이름으로 시작하면 (맞음, 이름 뒤의 말)
func wakeMatch(text, name string) (bool, string) {
	t := voiceNorm(text)
	nj := jamo(name)
	if len(nj) == 0 {
		return false, ""
	}
	limit := 1
	if len(nj) > 7 {
		limit = 2
	}
	// 앞에 붙는 부름말: "야 마인아", "헤이 마인아"
	for _, p := range []string{"야 ", "헤이 ", "어이 ", "저기 ", "hey "} {
		if strings.HasPrefix(strings.ToLower(t), p) {
			t = strings.TrimSpace(t[len(p):])
			break
		}
	}
	rs := []rune(compact(t))
	best, bestK := limit+1, 0
	for k := 1; k <= len(rs) && k <= len([]rune(name))+3; k++ {
		d := editDist(jamo(string(rs[:k])), nj)
		if d < best || (d == best && abs(k-len([]rune(name))) < abs(bestK-len([]rune(name)))) {
			best, bestK = d, k
		}
	}
	if best > limit || bestK == 0 {
		return false, ""
	}
	rest := cutHead(t, bestK)
	rest = strings.TrimLeft(rest, " ,.!?~")
	if strings.HasPrefix(rest, "님") {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "님"))
	}
	return true, strings.TrimSpace(rest)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// 띄어 쓴 말 t 의 앞에서 (빈칸 빼고) n 글자를 뗌
func cutHead(t string, n int) string {
	r := []rune(t)
	i := 0
	for i < len(r) && n > 0 {
		if !unicode.IsSpace(r[i]) {
			n--
		}
		i++
	}
	return strings.TrimSpace(string(r[i:]))
}

// ---------- 말 덩어리 나누기 ----------

type wakeSeg struct {
	noise    float64
	loud     int
	quiet    int
	inSpeech bool
	buf      [][]byte // 지금 덩어리 (앞 0.3초 포함)
	pre      [][]byte // 말 시작 전 0.3초
	long     bool     // 6초를 넘음 → 조용해질 때까지 버림
}

// 0.1초 조각을 넣음 → 덩어리가 끝났으면 그 소리
func (w *wakeSeg) push(b []byte) []byte {
	var sum float64
	n := len(b) / 2
	for i := 0; i+1 < len(b); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
		sum += v * v
	}
	rms := 0.0
	if n > 0 {
		rms = math.Sqrt(sum / float64(n))
	}
	if w.noise == 0 {
		w.noise = math.Max(60, rms)
	}
	if !w.inSpeech { // 잡음 바닥: 조용할 때 천천히 따라감 (내려갈 땐 빨리)
		if rms < w.noise {
			w.noise = math.Max(60, w.noise*0.7+rms*0.3)
		} else {
			w.noise = w.noise*0.98 + rms*0.02
		}
	}
	thr := math.Max(w.noise*3, 400)
	if !w.inSpeech {
		w.pre = append(w.pre, b)
		if len(w.pre) > 3 {
			w.pre = w.pre[1:]
		}
		if rms > thr {
			w.loud++
		} else {
			w.loud = 0
		}
		if w.loud >= 2 {
			w.inSpeech, w.quiet, w.long = true, 0, false
			w.buf = append([][]byte(nil), w.pre...)
			w.pre = nil
		}
		return nil
	}
	if !w.long {
		w.buf = append(w.buf, b)
	}
	if rms < thr*0.7 {
		w.quiet++
	} else {
		w.quiet = 0
	}
	if len(w.buf) > 60 { // 6초 넘음: 음악·긴 이야기
		w.long, w.buf = true, nil
	}
	if w.quiet >= 5 { // 0.5초 조용
		w.inSpeech, w.loud = false, 0
		seg := w.buf
		w.buf = nil
		if w.long || len(seg)-w.quiet < 4 { // 너무 길었거나 0.4초도 안 됨
			w.long = false
			return nil
		}
		return bytes.Join(seg, nil)
	}
	return nil
}

// ---------- 마이크 소리 크기 (트레이 창 막대, 12-20 사용자: "마이크 입력이 되고 있는지 볼 수 있게") ----------

var micLv struct {
	sync.Mutex
	v  float64
	at time.Time
}

func micLevelPut(b []byte) {
	var sum float64
	n := len(b) / 2
	for i := 0; i+1 < len(b); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
		sum += v * v
	}
	if n == 0 {
		return
	}
	lv := math.Min(1, math.Max(0, math.Log10(math.Max(math.Sqrt(sum/float64(n)), 1)/60)/1.8))
	micLv.Lock()
	if lv > micLv.v {
		micLv.v = lv
	} else {
		micLv.v = micLv.v*0.6 + lv*0.4 // 내려갈 때는 부드럽게
	}
	micLv.at = time.Now()
	micLv.Unlock()
}

// 지금 크기 0~1 과 들어오는지 (1초 넘게 조각이 안 오면 false)
func micLevel() (float64, bool) {
	micLv.Lock()
	defer micLv.Unlock()
	if time.Since(micLv.at) > time.Second {
		return 0, false
	}
	return micLv.v, true
}

// ---------- 켜고 끄기 ----------

var wakeRun struct {
	sync.Mutex
	stop chan struct{}
	busy bool // 받아 적는 중
	err  string
}

// 설정에 맞춰 듣기를 켜거나 끔 (2초마다)
func wakeManager() {
	lastHold := time.Time{}
	for {
		want := wakeOn()
		by := ""
		if want && !micShareOn() { // 다른 앱(통화·녹음)이 마이크를 쓰면 쉼
			if by = micOtherUser(); by != "" {
				want = false
			}
		}
		wakePause.Lock()
		if wakePause.by != by {
			logf("이름 듣기 %s", map[bool]string{true: "쉼: " + by + " 이(가) 마이크를 씀", false: "다시 들음"}[by != ""])
		}
		wakePause.by = by
		wakePause.Unlock()
		wakeRun.Lock()
		running := wakeRun.stop != nil
		if want && !running {
			st := make(chan struct{})
			wakeRun.stop = st
			go wakeListen(st)
		} else if !want && running {
			close(wakeRun.stop)
			wakeRun.stop = nil
		}
		wakeRun.Unlock()
		if want && wakeOn() && time.Since(lastHold) > time.Minute { // 도우미가 꺼지지 않게·받아 적기 모델을 올려 둠
			lastHold = time.Now()
			go func() {
				if aiEnsureUp() == nil {
					if r, err := aiClient.Get("http://127.0.0.1:37891/voice/hold?warm=1"); err == nil {
						r.Body.Close()
					}
				}
			}()
		}
		time.Sleep(2 * time.Second)
	}
}

func wakeListen(stop chan struct{}) {
	name := wakeName()
	logf("이름 듣기 시작: %s", name)
	var seg wakeSeg
	err := micStream(stop, func(b []byte) {
		micLevelPut(b)
		ph := voiceGet().Phase
		if ph == "listen" || ph == "think" || speaking.Load() || time.Since(time.UnixMilli(speakEnd.Load())) < 700*time.Millisecond {
			seg = wakeSeg{noise: seg.noise} // 명령을 듣거나 대답을 읽는 동안은 쉼
			return
		}
		pcm := seg.push(b)
		if pcm == nil {
			return
		}
		wakeRun.Lock()
		if wakeRun.busy { // 앞 덩어리를 아직 받아 적는 중
			wakeRun.Unlock()
			return
		}
		wakeRun.busy = true
		wakeRun.Unlock()
		go func() {
			defer func() { wakeRun.Lock(); wakeRun.busy = false; wakeRun.Unlock() }()
			text, err := voiceASRq(pcm, true)
			if err != nil || strings.TrimSpace(text) == "" {
				return
			}
			ok, rest := wakeMatch(text, wakeName())
			if !ok {
				return
			}
			logf("이름 들음: %q → %q", text, rest)
			if len([]rune(compact(rest))) >= 2 {
				voiceStartText(rest)
				return
			}
			wakeBeep()
			voiceToggle()
		}()
	})
	if err != nil {
		logf("이름 듣기 멈춤: %v", err)
		wakeRun.Lock()
		if wakeRun.err != err.Error() {
			wakeRun.err = err.Error()
			go guiNotify("이름 불러 깨우기를 쓸 수 없어요", err.Error())
		}
		wakeRun.Unlock()
		select { // 20초 뒤 다시 해 봄 (마이크를 꽂으면 됨)
		case <-stop:
		case <-time.After(20 * time.Second):
		}
		wakeRun.Lock()
		if wakeRun.stop == stop {
			wakeRun.stop = nil
		}
		wakeRun.Unlock()
	}
}

// 트레이 창에 보일 이름 (" · 마인아")
func wakeLabel() string {
	if !wakeOn() {
		return ""
	}
	return " · “" + wakeName() + "”"
}
