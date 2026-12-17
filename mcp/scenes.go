package main

// td_scenes: 유튜브 스토리보드(재생 막대에 마우스를 올리면 보이는 작은 장면들)로 영상 흐름을 한 장의 바둑판 그림으로.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

type sbLevel struct {
	W, H, Count, Cols, Rows int
	Interval                float64
	URLs                    []string
}

var sbHTTP = &http.Client{Timeout: 20 * time.Second}

func fetchImage(u string) (image.Image, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	resp, err := sbHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

func tdScenes(a argMap) ([]any, error) {
	id, err := vidID(a.str("video"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(id, "lv:") {
		return nil, errors.New("내 동영상은 장면 미리보기가 없습니다. td_frame 으로 시점을 골라 보세요")
	}
	var r struct{ Levels []sbLevel }
	if err := appTD.getJSON("/api/storyboard"+q("id", id), &r); err != nil {
		return nil, err
	}
	var lv *sbLevel
	for i := range r.Levels {
		l := &r.Levels[i]
		if l.W > 0 && l.Count > 0 && l.Interval > 0 && len(l.URLs) > 0 && (lv == nil || l.W > lv.W) {
			lv = l
		}
	}
	if lv == nil {
		return nil, errors.New("이 영상은 장면 미리보기(스토리보드)가 없습니다 (실시간 방송 등). td_frame 으로 시점을 골라 보세요")
	}
	dur := float64(lv.Count) * lv.Interval
	var times []float64
	for _, s := range a.strs("times") {
		if t, okp := parseTime(s); okp {
			times = append(times, t)
		}
	}
	if arr, okA := a.m["times"].([]any); okA && len(times) == 0 {
		for _, x := range arr {
			if f, okf := x.(float64); okf {
				times = append(times, f)
			}
		}
	}
	if len(times) == 0 {
		n := max(1, min(a.int("count", 16), 36))
		st, en := max(0, a.num("start", 0)), a.num("end", dur)
		if en <= st || en > dur {
			en = dur
		}
		if st >= en {
			st = 0
		}
		step := (en - st) / float64(n)
		for i := 0; i < n; i++ {
			times = append(times, st+step*(float64(i)+0.5))
		}
	}
	if len(times) > 36 {
		times = times[:36]
	}
	per := lv.Cols * lv.Rows
	sheets := map[int]image.Image{}
	var smu sync.Mutex
	var wg sync.WaitGroup
	need := map[int]bool{}
	for _, t := range times {
		idx := min(lv.Count-1, max(0, int(t/lv.Interval)))
		need[idx/per] = true
	}
	var ferr error
	for pg := range need {
		if pg >= len(lv.URLs) {
			continue
		}
		wg.Add(1)
		go func(pg int) {
			defer wg.Done()
			img, err := fetchImage(lv.URLs[pg])
			smu.Lock()
			defer smu.Unlock()
			if err != nil {
				ferr = err
				return
			}
			sheets[pg] = img
		}(pg)
	}
	wg.Wait()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("장면 미리보기를 받지 못했습니다: %v", ferr)
	}
	// 바둑판: 작은 장면은 2배로 키움 (글자·얼굴이 보이게)
	scale := 1
	if lv.W < 200 {
		scale = 2
	}
	tw, th := lv.W*scale, lv.H*scale
	n := len(times)
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	if n > 9 {
		cols = min(6, max(4, cols))
	}
	if tw >= 300 {
		cols = min(cols, 4)
	}
	rows := (n + cols - 1) / cols
	const gap, lab = 4, 16
	canvas := image.NewRGBA(image.Rect(0, 0, cols*(tw+gap)+gap, rows*(th+lab+gap)+gap))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{24, 26, 32, 255}), image.Point{}, draw.Src)
	var listing []string
	for i, t := range times {
		idx := min(lv.Count-1, max(0, int(t/lv.Interval)))
		sh := sheets[idx/per]
		x0, y0 := gap+(i%cols)*(tw+gap), gap+(i/cols)*(th+lab+gap)
		if sh != nil {
			k := idx % per
			sb := sh.Bounds()
			src := image.Pt(sb.Min.X+(k%lv.Cols)*lv.W, sb.Min.Y+(k/lv.Cols)*lv.H)
			for y := 0; y < th; y++ {
				for x := 0; x < tw; x++ {
					canvas.Set(x0+x, y0+y, sh.At(src.X+x/scale, src.Y+y/scale))
				}
			}
		}
		label := fmt.Sprintf("%d %s", i+1, fmtTime(t))
		drawLabel(canvas, x0+3, y0+th+3, label)
		listing = append(listing, label)
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 85})
	note := fmt.Sprintf("%s · 영상 길이 약 %s · 장면 %d개 (번호 시간, 왼→오, 위→아래). 미리보기라 흐릿함: 자세히는 td_frame(video, at).", id, fmtTime(dur), n)
	return []any{imageC(buf.Bytes(), "image/jpeg"), textC(note + "\n" + strings.Join(listing, " · "))}, nil
}

// ---- 시간 표시용 아주 작은 글꼴 (3×5 점, 2배로 그림) ----

var glyphs = map[rune][5]string{
	'0': {"###", "#.#", "#.#", "#.#", "###"}, '1': {".#.", "##.", ".#.", ".#.", "###"}, '2': {"###", "..#", "###", "#..", "###"},
	'3': {"###", "..#", "###", "..#", "###"}, '4': {"#.#", "#.#", "###", "..#", "..#"}, '5': {"###", "#..", "###", "..#", "###"},
	'6': {"###", "#..", "###", "#.#", "###"}, '7': {"###", "..#", "..#", ".#.", ".#."}, '8': {"###", "#.#", "###", "#.#", "###"},
	'9': {"###", "#.#", "###", "..#", "###"}, ':': {"...", ".#.", "...", ".#.", "..."}, ' ': {"...", "...", "...", "...", "..."},
}

func drawLabel(img *image.RGBA, x, y int, s string) {
	const sc = 2
	white, dim := color.RGBA{235, 238, 245, 255}, color.RGBA{255, 200, 80, 255}
	num := true
	for _, ch := range s {
		g, okg := glyphs[ch]
		if !okg {
			continue
		}
		if ch == ' ' {
			num = false
		}
		c := white
		if num {
			c = dim // 앞의 번호는 노란색
		}
		for r := 0; r < 5; r++ {
			for k := 0; k < 3; k++ {
				if g[r][k] == '#' {
					for dy := 0; dy < sc; dy++ {
						for dx := 0; dx < sc; dx++ {
							img.Set(x+k*sc+dx, y+r*sc+dy, c)
						}
					}
				}
			}
		}
		x += 4 * sc
	}
}
