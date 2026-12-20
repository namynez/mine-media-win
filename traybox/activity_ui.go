package main

// Claude 작업 중 표시 그리기 (화면 위 가운데, 반투명)

import (
	"fmt"
	"math"
	"time"
)

type actPanel struct {
	sc    float64
	th    theme
	te    textEng
	v     actView
	W, H  int
	panel rectf
}

func (a *actPanel) dp(v float64) float64 { return v * a.sc }

func (a *actPanel) layout() {
	m := math.Round(a.dp(10))
	tw := a.dp(36) + a.te.measure(a.title(), 13*a.sc, 600) + a.dp(100)
	pw := math.Round(math.Max(a.dp(240), math.Min(a.dp(560), tw)))
	a.panel = rectf{m, m, pw, math.Round(a.dp(40))}
	a.W, a.H = int(pw+2*m), int(a.panel.H+2*m)
}

func (a *actPanel) build(c *canvas) {
	t, dp, v := a.th, a.dp, a.v
	P := a.panel
	c.noClip()
	c.fill(c.full(), t.bg)
	cx, cy := P.X+dp(20), P.Y+P.H/2
	col := t.accent
	if v.Done {
		col = t.ok
	} else { // 숨 쉬듯 커졌다 작아짐
		ph := float64(time.Now().UnixMilli()%1400) / 1400
		c.circle(cx, cy, dp(6)+dp(5)*math.Sin(ph*math.Pi), col.a(0.25))
	}
	c.circle(cx, cy, dp(6), col)
	x := P.X + dp(36)
	right := fmt.Sprintf("%d초", v.Secs)
	if v.N > 1 {
		right = fmt.Sprintf("%d개 · %d초", v.N, v.Secs)
	}
	if v.Done {
		right = ""
	}
	lab := a.title()
	c.te.text(c, right, 11.5*a.sc, 400, t.text2, rectf{P.X + P.W - dp(96), P.Y, dp(84), P.H}, 2)
	c.te.text(c, lab, 13*a.sc, 600, t.text, rectf{x, P.Y, P.W - dp(36) - dp(100), P.H}, 0)
	c.rrStroke(P, P.H/2, math.Max(1, math.Round(dp(1))), t.border)
}

func (a *actPanel) title() string {
	s := "Claude 작업 중"
	if a.v.Done {
		s = "Claude 작업 끝"
	}
	if a.v.Label != "" {
		s += " · " + a.v.Label
	}
	return s
}
