package main

// 음성 명령 작은 창 (화면 아래 가운데): 듣는 중 · 알아듣는 중 · 결과

import "math"

const voiceWdp = 380.0

type voicePanel struct {
	sc    float64
	th    theme
	te    textEng
	s     voiceState
	W, H  int
	panel rectf
}

func (a *voicePanel) dp(v float64) float64 { return v * a.sc }

// 긴 대답(Claude·날씨)은 여러 줄로
func (a *voicePanel) long() bool {
	return (a.s.Phase == "done" || a.s.Phase == "error") && len([]rune(a.s.Msg)) > 34
}

func (a *voicePanel) layout() {
	m := math.Round(a.dp(14))
	pw := math.Round(a.dp(voiceWdp))
	h := a.dp(66)
	if a.long() {
		pw = math.Round(a.dp(520))
		th := a.te.wrap(nil, a.s.Msg, 13.5*a.sc, 400, a.th.text, rectf{0, 0, pw - a.dp(74), 1e5})
		th = math.Min(th, a.dp(220))
		h = a.dp(12) + th + a.dp(8) + a.dp(22)
	}
	a.panel = rectf{m, m, pw, math.Round(h)}
	a.W, a.H = int(pw+2*m), int(a.panel.H+2*m)
}

func (a *voicePanel) build(c *canvas) {
	t, dp, sc, s := a.th, a.dp, a.sc, a.s
	P := a.panel
	c.noClip()
	c.fill(c.full(), t.bg)
	// 왼쪽 동그라미: 듣는 중이면 소리 크기만큼 둘레가 커짐
	cx, cy := P.X+dp(33), P.Y+P.H/2
	col := t.accent
	switch s.Phase {
	case "listen":
		col = rgb(0xe5383b)
		c.circle(cx, cy, dp(14)+dp(8)*math.Min(1, s.Level), col.a(0.22))
	case "error":
		col = t.bad
	case "done":
		col = t.ok
	}
	c.circle(cx, cy, dp(14), col)
	// 마이크 모양 (흰색)
	w := rgb(0xffffff)
	c.rr(rectf{cx - dp(3.5), cy - dp(8), dp(7), dp(11)}, dp(3.5), w)
	c.segs([][4]float64{{cx - dp(6), cy - dp(1), cx - dp(6), cy + dp(1)}, {cx + dp(6), cy - dp(1), cx + dp(6), cy + dp(1)},
		{cx - dp(6), cy + dp(1), cx, cy + dp(6)}, {cx, cy + dp(6), cx + dp(6), cy + dp(1)}, {cx, cy + dp(6), cx, cy + dp(9)}}, 1.4*sc, w)

	x := P.X + dp(60)
	tw := P.W - dp(74)
	line1, line2 := "", ""
	k1, k2 := t.text, t.text2
	switch s.Phase {
	case "listen":
		line1, line2 = "듣고 있어요…", "말이 끝나면 저절로 · "+voiceKeyName()+" 를 다시 누르면 바로"
	case "think":
		line1, line2 = "알아듣는 중…", "잠깐만요"
		if s.Slow {
			line2 = "처음에는 받아 적기 모델을 준비해서 조금 걸려요"
		}
		if s.Claude {
			line1, line2 = "Claude 에게 묻는 중…", "“"+s.Heard+"” · 누르면 취소"
		}
	case "done", "error":
		line1 = s.Msg
		if s.Heard != "" {
			line2 = "“" + s.Heard + "”"
		}
		if s.Phase == "error" {
			k1 = t.bad
		}
	}
	if a.long() {
		c.push(rectf{x, P.Y + dp(10), tw, P.H - dp(40)})
		c.te.wrap(c, s.Msg, 13.5*sc, 400, k1, rectf{x, P.Y + dp(10), tw, 1e5})
		c.pop()
		c.te.text(c, line2, 11.5*sc, 400, k2, rectf{x, P.Y + P.H - dp(28), tw, dp(18)}, 0)
	} else {
		c.te.text(c, line1, 14*sc, 600, k1, rectf{x, P.Y + dp(12), tw, dp(22)}, 0)
		c.te.text(c, line2, 11.5*sc, 400, k2, rectf{x, P.Y + dp(35), tw, dp(18)}, 0)
	}
	if s.Phase == "listen" {
		bar := rectf{x, P.Y + P.H - dp(9), tw, dp(3)}
		c.rr(bar, bar.H/2, t.track)
		c.rr(rectf{bar.X, bar.Y, math.Max(bar.H, bar.W*math.Min(1, s.Level)), bar.H}, bar.H/2, col)
	}
	c.rrStroke(P, dp(flyRadDp), math.Max(1, math.Round(dp(1))), t.border)
}
