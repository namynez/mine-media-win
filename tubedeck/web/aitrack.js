'use strict';
// 사물·인물 추적 표시 (MineMedia AI 도우미가 미리 계산한 상자·윤곽을 재생 위치에 맞춰 영상 위에 그림). Claude 의 video_track(show) 가 켬.
window.AITrack = (function () {
  let data = null, want = null, ids = null, cv = null, host = null, raf = 0;
  const cols = ['#ffc800', '#50c8ff', '#ff5a78', '#78e678', '#c88cff', '#ffa03c'];
  function player() {
    if (document.body.classList.contains('miniwin') && window.MiniWin && MiniWin.player) return MiniWin.player;
    const a = window.RC && RC.active();
    return a && a.p;
  }
  function at(t) { // 앞뒤 두 장 사이를 이어서
    const fr = data.frames;
    if (!fr.length) return [];
    let lo = 0, hi = fr.length - 1;
    if (t <= fr[0].t) return fr[0].o;
    if (t >= fr[hi].t) return t - fr[hi].t < 1 ? fr[hi].o : [];
    while (hi - lo > 1) { const m = (lo + hi) >> 1; if (fr[m].t <= t) lo = m; else hi = m; }
    const a = fr[lo], b = fr[hi], w = (t - a.t) / Math.max(1e-6, b.t - a.t);
    const bo = new Map(b.o.map(o => [o[0], o]));
    const out = [];
    for (const o of a.o) {
      const q = bo.get(o[0]);
      if (q) { const n = o.slice(); for (let k = 3; k < 7; k++) n[k] = o[k] + (q[k] - o[k]) * w; out.push(n); }
      else if (w < 0.5) out.push(o);
    }
    return out;
  }
  function ensureCanvas(p) {
    if (cv && host === p.el && cv.isConnected) return;
    if (cv) cv.remove();
    cv = document.createElement('canvas');
    cv.className = 'trk';
    host = p.el;
    p.v.after(cv);
  }
  function draw() {
    raf = requestAnimationFrame(draw);
    const p = player();
    if (!data || !p || !p.v || !p.info || p.info.id !== want) { if (cv) cv.style.display = 'none'; return; }
    ensureCanvas(p);
    cv.style.display = '';
    const r = p.el.getBoundingClientRect(), dpr = window.devicePixelRatio || 1;
    const W = Math.round(r.width * dpr), H = Math.round(r.height * dpr);
    if (cv.width !== W || cv.height !== H) { cv.width = W; cv.height = H; }
    const g = cv.getContext('2d');
    g.clearRect(0, 0, W, H);
    const vw = p.v.videoWidth || 16, vh = p.v.videoHeight || 9;
    const s = Math.min(W / vw, H / vh), dw = vw * s, dh = vh * s, ox = (W - dw) / 2, oy = (H - dh) / 2; // object-fit: contain
    const fs = Math.max(11, Math.round(13 * dpr));
    g.font = `600 ${fs}px "Segoe UI","Malgun Gothic",sans-serif`;
    for (const o of at(p.v.currentTime)) {
      if (ids && ids.size && !ids.has(o[0])) continue;
      const c = cols[(o[0] - 1) % cols.length];
      const X = v => ox + v * dw, Y = v => oy + v * dh;
      if (o[7] && o[7].length > 2) {
        g.beginPath();
        o[7].forEach(([x, y], i) => i ? g.lineTo(X(x), Y(y)) : g.moveTo(X(x), Y(y)));
        g.closePath(); g.fillStyle = c + '33'; g.fill(); g.lineWidth = 1.5 * dpr; g.strokeStyle = c; g.stroke();
      }
      const x0 = X(o[3]), y0 = Y(o[4]), x1 = X(o[5]), y1 = Y(o[6]);
      g.lineWidth = 2.5 * dpr; g.strokeStyle = c;
      g.beginPath(); if (g.roundRect) g.roundRect(x0, y0, x1 - x0, y1 - y0, 4 * dpr); else g.rect(x0, y0, x1 - x0, y1 - y0); g.stroke();
      const lab = '#' + o[0] + ' ' + (data.prompts[o[1]] || '');
      const tw = g.measureText(lab).width + 10 * dpr, th = fs + 6 * dpr, ty = y0 > th + 2 ? y0 - th - 2 : y0 + 2;
      g.fillStyle = 'rgba(20,20,20,.8)'; g.fillRect(x0, ty, tw, th);
      g.fillStyle = c; g.fillText(lab, x0 + 5 * dpr, ty + fs);
    }
  }
  async function on(x) {
    const r = await fetch('/api/ai/track/data?id=' + encodeURIComponent(x.id));
    const j = await r.json();
    if (!r.ok) throw new Error(j.error || '추적 자료를 못 받았습니다');
    data = j; ids = x.ids && x.ids.length ? new Set(x.ids.map(Number)) : null;
    const p = player();
    want = x.video || (p && p.info && p.info.id) || null;
    if (!raf) draw();
    const showing = !!(p && p.info && p.info.id === want);
    return { on: true, objects: data.objects.length, showing, note: showing ? '재생 화면 위에 표시 중' : 'TubeDeck 에서 그 영상을 열면 표시됩니다' };
  }
  function off() {
    data = null; want = null;
    if (raf) cancelAnimationFrame(raf); raf = 0;
    if (cv) { cv.remove(); cv = null; }
    return { on: false };
  }
  return { on, off, status: () => ({ on: !!data, video: want, objects: data ? data.objects.length : 0 }) };
})();
