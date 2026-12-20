package main

// 자동 복사 (tools/sync_gaps.py) — 원본은 kpopplayer/music.go. 여기서 고치지 말 것.

// 곡 사이 찾기 v4 (PC, 2026-12-20): 소리 크기에 더해 '음악 내용'이 바뀌는지도 봄
// 사용자: "소리만으로 구분하기에는 좀 한계가 있는 것 같다. 음악의 내용이 달라지는 것도 확인해서 나눌 수 있을까?"
//   0.5초마다(창 0.512초, 8kHz) 소리를 주파수로 풀어
//   - 조성(chroma): 65~2000Hz 를 12음(도·도#·…)으로 모은 분포 — 곡마다 키가 다름
//   - 음색(mel): 100~3800Hz 를 24띠로 나눈 세기(log) — 악기·목소리
//   → 앞 20초와 뒤 20초 평균의 차이 = 변화 점수 (silence.go musicNov)
//   + 반복: 뒤 20초가 앞 200초 안 어딘가와 (키를 옮겨도) 아주 비슷하면 같은 곡의 후렴 (발라드 마지막 후렴의 키 올림에 속지 않게)
// 특징은 seg/<id>.ft 로 남김 (0.5초마다 36바이트, 5시간 ≈ 1.3MB) → 방식이 바뀌어도 소리를 다시 풀지 않음

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"
)

const (
	ftSR   = 8000
	ftHop  = 4000 // 0.5초
	ftNF   = 4096
	ftStep = float64(ftHop) / ftSR
	ftDim  = 36 // 12 조성 + 24 음색
)

type musicFeat struct {
	chroma [][12]float64 // 합이 1
	mel    [][24]float64 // log10 세기
}

func featFile(id string) string { return filepath.Join(appDir, "seg", id+".ft") }

// 소리 파일 → 0.1초마다 크기(dB) + 0.5초마다 음악 특징 (ffmpeg 한 번)
func analyzeAudio(ff, src string) ([]float64, *musicFeat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", src, "-map", "0:a:0", "-ac", "1", "-ar", "8000", "-f", "s16le", "-")
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	fa := newFeatAcc()
	var db []float64
	buf := make([]byte, 800*2) // 0.1초
	pcm := make([]float32, 800)
	for {
		n, err := io.ReadFull(out, buf)
		k := n / 2
		if k > 0 {
			var sum float64
			for i := 0; i < k; i++ {
				v := float32(int16(binary.LittleEndian.Uint16(buf[i*2:]))) / 32768
				pcm[i] = v
				sum += float64(v) * float64(v)
			}
			db = append(db, 10*math.Log10(sum/float64(k)+1e-12))
			fa.push(pcm[:k])
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil && len(db) == 0 {
		return nil, nil, err
	}
	return db, fa.f, nil
}

// 0.5초마다 창 하나씩 FFT
type featAcc struct {
	ring   []float32
	have   int // 지금까지 받은 표본 수
	next   int // 다음 창의 시작 표본
	f      *musicFeat
	win    []float64
	pcBin  []int // FFT 칸 → 12음 (-1 = 안 씀)
	melW   [][]float64
	melLo  []int
	fftBuf []complex128
}

func newFeatAcc() *featAcc {
	a := &featAcc{ring: make([]float32, 0, ftNF*4), f: &musicFeat{}, win: make([]float64, ftNF), fftBuf: make([]complex128, ftNF)}
	for i := range a.win {
		a.win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(ftNF-1))
	}
	nb := ftNF/2 + 1
	a.pcBin = make([]int, nb)
	for b := 0; b < nb; b++ {
		f := float64(b) * ftSR / ftNF
		a.pcBin[b] = -1
		if f >= 65 && f <= 2000 {
			a.pcBin[b] = ((int(math.Round(12*math.Log2(f/440))) % 12) + 12) % 12
		}
	}
	hz2mel := func(f float64) float64 { return 2595 * math.Log10(1+f/700) }
	mel2hz := func(m float64) float64 { return 700 * (math.Pow(10, m/2595) - 1) }
	edges := make([]float64, 26)
	for i := range edges {
		edges[i] = mel2hz(hz2mel(100) + (hz2mel(3800)-hz2mel(100))*float64(i)/25)
	}
	for i := 0; i < 24; i++ {
		lo, c, hi := edges[i], edges[i+1], edges[i+2]
		var w []float64
		first := -1
		for b := 0; b < nb; b++ {
			f := float64(b) * ftSR / ftNF
			v := math.Max(0, math.Min((f-lo)/(c-lo), (hi-f)/(hi-c)))
			if v > 0 {
				if first < 0 {
					first = b
				}
				w = append(w, v)
			} else if first >= 0 {
				break
			}
		}
		a.melW = append(a.melW, w)
		a.melLo = append(a.melLo, first)
	}
	return a
}

func (a *featAcc) push(p []float32) {
	a.ring = append(a.ring, p...)
	a.have += len(p)
	base := a.have - len(a.ring) // ring[0] 의 표본 번호
	for a.next+ftNF <= a.have {
		s := a.next - base
		for i := 0; i < ftNF; i++ {
			a.fftBuf[i] = complex(float64(a.ring[s+i])*a.win[i], 0)
		}
		fft(a.fftBuf)
		var ch [12]float64
		var pw [ftNF/2 + 1]float64
		for b := 0; b <= ftNF/2; b++ {
			v := cmplx.Abs(a.fftBuf[b])
			pw[b] = v * v
			if pc := a.pcBin[b]; pc >= 0 {
				ch[pc] += pw[b]
			}
		}
		tot := 1e-9
		for _, v := range ch {
			tot += v
		}
		for i := range ch {
			ch[i] = (ch[i] + 1e-9/12) / tot
		}
		var mel [24]float64
		for i, w := range a.melW {
			sum := 0.0
			for j, x := range w {
				sum += x * pw[a.melLo[i]+j]
			}
			mel[i] = math.Log10(sum + 1e-9)
		}
		a.f.chroma = append(a.f.chroma, ch)
		a.f.mel = append(a.f.mel, mel)
		a.next += ftHop
	}
	if keep := a.have - a.next; keep < len(a.ring) { // 다음 창에 필요한 것만 남김
		a.ring = append(a.ring[:0], a.ring[len(a.ring)-keep:]...)
	}
}

// 제자리 FFT (길이는 2의 거듭제곱)
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for l := 2; l <= n; l <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(l)))
		for i := 0; i < n; i += l {
			wk := complex(1, 0)
			for k := 0; k < l/2; k++ {
				u, v := x[i+k], x[i+k+l/2]*wk
				x[i+k], x[i+k+l/2] = u+v, u-v
				wk *= w
			}
		}
	}
}

// ---------- 남기기 (조성 ×255, 음색 (log+10)×20) ----------

func saveFeat(id string, f *musicFeat) {
	if f == nil || len(f.chroma) == 0 {
		return
	}
	b := make([]byte, 0, len(f.chroma)*ftDim)
	q := func(v float64) byte { return byte(math.Max(0, math.Min(255, math.Round(v)))) }
	for i := range f.chroma {
		for _, v := range f.chroma[i] {
			b = append(b, q(v*255))
		}
		for _, v := range f.mel[i] {
			b = append(b, q((v+10)*20))
		}
	}
	os.MkdirAll(filepath.Dir(featFile(id)), 0755)
	os.WriteFile(featFile(id), b, 0644)
}

func loadFeat(id string) *musicFeat { return loadFeatPath(featFile(id)) }

func loadFeatPath(p string) *musicFeat {
	b, err := os.ReadFile(p)
	if err != nil || len(b) < ftDim*100 {
		return nil
	}
	f := &musicFeat{}
	for i := 0; i+ftDim <= len(b); i += ftDim {
		var ch [12]float64
		var mel [24]float64
		for j := 0; j < 12; j++ {
			ch[j] = float64(b[i+j]) / 255
		}
		for j := 0; j < 24; j++ {
			mel[j] = float64(b[i+12+j])/20 - 10
		}
		f.chroma = append(f.chroma, ch)
		f.mel = append(f.mel, mel)
	}
	return f
}

// ---------- 특징 → 변화 점수 ----------

// db: 0.1초마다 크기 (조용한 칸은 평균에서 뺌)
func musicNovOf(f *musicFeat, db []float64, dbStep float64) *musicNov {
	if f == nil || len(f.chroma) < 200 {
		return nil
	}
	n := len(f.chroma)
	// 음색은 영상 전체로 표준화
	var mu, sd [24]float64
	for _, m := range f.mel {
		for j, v := range m {
			mu[j] += v
		}
	}
	for j := range mu {
		mu[j] /= float64(n)
	}
	for _, m := range f.mel {
		for j, v := range m {
			sd[j] += (v - mu[j]) * (v - mu[j])
		}
	}
	for j := range sd {
		sd[j] = math.Sqrt(sd[j]/float64(n)) + 1e-6
	}
	s := append([]float64(nil), db...)
	med := medianOf(s)
	loud := make([]bool, n)
	for k := range loud {
		i := int(float64(k) * ftStep / dbStep)
		e := min(len(db), i+int(ftStep/dbStep))
		sum, c := 0.0, 0
		for ; i < e; i++ {
			sum += db[i]
			c++
		}
		loud[k] = c > 0 && sum/float64(c) > med-20
	}
	// 누적합
	cs := make([][12]float64, n+1)
	ms := make([][24]float64, n+1)
	cnt := make([]float64, n+1)
	for k := 0; k < n; k++ {
		cs[k+1], ms[k+1], cnt[k+1] = cs[k], ms[k], cnt[k]
		if loud[k] {
			for j := 0; j < 12; j++ {
				cs[k+1][j] += f.chroma[k][j]
			}
			for j := 0; j < 24; j++ {
				ms[k+1][j] += (f.mel[k][j] - mu[j]) / sd[j]
			}
			cnt[k+1]++
		}
	}
	mv := &musicNov{nc: make([]float64, n), nm: make([]float64, n), step: ftStep, f: f, cs: cs, ms: ms, cnt: cnt}
	const W = 40 // 20초
	for t := W; t < n-W; t++ {
		a0, a1, b0, b1 := t-W, t-2, t+2, t+W
		ca, cb := cnt[a1]-cnt[a0], cnt[b1]-cnt[b0]
		if ca < 10 || cb < 10 {
			continue
		}
		var dot, na, nb float64
		for j := 0; j < 12; j++ {
			A := (cs[a1][j] - cs[a0][j]) / ca
			B := (cs[b1][j] - cs[b0][j]) / cb
			dot += A * B
			na += A * A
			nb += B * B
		}
		mv.nc[t] = 1 - dot/(math.Sqrt(na*nb)+1e-12)
		var d2 float64
		for j := 0; j < 24; j++ {
			d := (ms[a1][j]-ms[a0][j])/ca - (ms[b1][j]-ms[b0][j])/cb
			d2 += d * d
		}
		mv.nm[t] = math.Sqrt(d2 / 24)
	}
	return mv
}

func medianOf(s []float64) float64 {
	if len(s) == 0 {
		return 0
	}
	c := append([]float64(nil), s...)
	sort.Float64s(c)
	return c[len(c)/2]
}

// 반복: t 뒤 20초의 조성이 t 앞 200초 안 어딘가(키를 옮겨도)와 얼마나 비슷한가 (최댓값, 0~1)
// 같은 곡의 후렴이면 0.98 넘음, 새 곡이면 보통 0.95 아래 (실제 발라드 모음으로 잼)
func (m *musicNov) repeat(t float64) float64 {
	if m == nil || m.cs == nil {
		return 0
	}
	n := len(m.nc)
	k := int(t / m.step)
	w := int(20 / m.step)
	mean := func(a, b int) ([12]float64, bool) {
		var v [12]float64
		if a < 0 || b > n {
			return v, false
		}
		c := m.cnt[b] - m.cnt[a]
		if c <= 5 {
			return v, false
		}
		for j := 0; j < 12; j++ {
			v[j] = (m.cs[b][j] - m.cs[a][j]) / c
		}
		return v, true
	}
	B, ok := mean(k+4, k+4+w)
	if !ok {
		return 0
	}
	nb := 0.0
	for _, x := range B {
		nb += x * x
	}
	best := 0.0
	for s := max(0, k-int(200/m.step)); s+w < k-4; s += 4 {
		A, ok := mean(s, s+w)
		if !ok {
			continue
		}
		na := 0.0
		for _, x := range A {
			na += x * x
		}
		for r := 0; r < 12; r++ {
			dot := 0.0
			for j := 0; j < 12; j++ {
				dot += A[(j-r+12)%12] * B[j]
			}
			best = math.Max(best, dot/(math.Sqrt(na*nb)+1e-12))
		}
	}
	return best
}
