'use strict';
// ============ TV 모드: 영상 칸 안에서 안드로이드 기본 영상 재생기(ExoPlayer)로 재생 ============
// 영상은 앱 화면(WebView) "뒤"에 있는 안드로이드 재생기가 그리고, 앱 화면은 영상 칸만 투명하게 비워 둠.
// 재생기의 조작 막대·자막·메뉴는 지금처럼 앱 화면이 그 위에 그림.
// <video> 요소는 그대로 두고 그 속성(currentTime·paused·play() 등)만 안드로이드 재생기에 이어 붙임
// → TubeDeck 재생 화면 코드는 바꾸지 않고 그대로 동작.
(function () {
  const A = window.TDAndroid;
  const TVNV = window.TVNV = { can: () => false, mode: () => 'off' };
  if (!A || typeof A.nvLoad !== 'function') return;
  // 안드로이드(TV·폰·태블릿 모두): 유튜브 앱처럼 안드로이드 재생기로. 설정으로 끌 수 있음
  const on = () => true;
  // 안드로이드 재생기 사용: all(영상 보기 화면 전체, 기본) · fs(전체 화면만) · off(안 씀)
  TVNV.mode = () => { if (!on()) return 'off'; try { return localStorage.getItem('tvPlayer') || 'all'; } catch (e) { return 'all'; } };
  TVNV.can = (opt) => on() && TVNV.mode() !== 'off' && !!(opt && opt.tvn) && !opt.quick && !opt.tile && !opt.lowest;

  const st = { t: 0, d: NaN, playing: false, pwr: false, state: 1, w: 0, h: 0, buf: 0, rate: 1, vol: 1, muted: false, ended: false };
  let v = null, hole = null, raf = 0, lastRect = '', chain = [], lastParent = null, metaSent = false, seeking = false, lastT = -1;

  let gainMul = 1; // 음량 평준화 (줄이는 쪽만: 재생기 소리는 1보다 크게 못 함)
  const outVol = () => (st.muted ? 0 : Math.min(1, st.vol * gainMul));
  TVNV.setGain = (db) => { gainMul = Math.min(1, Math.pow(10, (db || 0) / 20)); try { A.nvVolume(outVol()); } catch (e) { } };
  const fire = (n) => { if (v) try { v.dispatchEvent(new Event(n)); } catch (e) { } };
  const ranges = () => ({ length: st.d > 0 || st.buf > 0 ? 1 : 0, start: () => (st.d === Infinity ? (st.ls || 0) : 0), end: () => Math.max(st.t, st.buf) });
  const defs = {
    currentTime: { get: () => st.t, set: (x) => { x = +x; if (!(x >= 0)) return; if (st.d === Infinity && (TVNV.seekLog = (TVNV.seekLog || 0) + 1) <= 10) try { navigator.sendBeacon('/api/log', 'nv seek ' + x.toFixed(1) + ' t=' + st.t.toFixed(1) + ' ls=' + st.ls + ' le=' + st.le + ' ← ' + String(new Error().stack || '').split('\n').slice(2, 6).map((l) => l.trim().replace(/https?:\/\/[^/]+/, '')).join(' | ')); } catch (e) { } st.t = x; seeking = true; fire('seeking'); A.nvSeek(x); } },
    duration: { get: () => (st.d > 0 ? st.d : (st.d === Infinity ? Infinity : NaN)) },
    paused: { get: () => !st.pwr },
    ended: { get: () => st.ended },
    seeking: { get: () => seeking },
    readyState: { get: () => (st.state >= 3 ? 4 : st.state === 2 ? (metaSent ? 2 : 1) : 0) },
    networkState: { get: () => 2 },
    videoWidth: { get: () => st.w },
    videoHeight: { get: () => st.h },
    buffered: { get: ranges },
    // 실시간: 재생기가 알려 준 되감을 수 있는 범위 ls~le (끝 = 실시간, 방송을 연 뒤부터 늘어나는 시간). Infinity를 주면 '−Infinity초'로 보였음
    seekable: { get: () => (st.d === Infinity ? { length: 1, start: () => st.ls || 0, end: () => (st.le > 0 ? st.le : Math.max(st.t, st.buf)) } : { length: st.d > 0 ? 1 : 0, start: () => 0, end: () => st.d }) },
    error: { get: () => null },
    volume: { get: () => st.vol, set: (x) => { st.vol = Math.max(0, Math.min(1, +x)); A.nvVolume(outVol()); fire('volumechange'); } },
    muted: { get: () => st.muted, set: (x) => { st.muted = !!x; A.nvVolume(outVol()); fire('volumechange'); } },
    playbackRate: { get: () => st.rate, set: (x) => { st.rate = +x || 1; A.nvRate(st.rate); fire('ratechange'); } },
    play: { value: () => { st.pwr = true; st.ended = false; A.nvPlay(); fire('play'); return Promise.resolve(); } },
    pause: { value: () => { if (!st.pwr) return; st.pwr = false; A.nvPause(); fire('pause'); } },
    load: { value: () => { } },
    requestPictureInPicture: { value: () => Promise.reject(new Error('TV')) },
  };

  // 영상 칸만 투명하게: 칸 둘레를 바탕색으로 칠하는 판 + 영상 칸 조상들의 바탕을 투명하게
  function css() {
    if (document.getElementById('tvnCss')) return;
    const s = document.createElement('style'); s.id = 'tvnCss';
    s.textContent = `html.tvn,html.tvn body{background:transparent !important}
      #tvnHole{position:fixed;z-index:-1;pointer-events:none;box-shadow:0 0 0 300vmax var(--bg,#0b0b10);border-radius:0}
      html.tvn .pl.tvn{background:transparent !important}
      html.tvn #dock .dbar{background:var(--surface)}
      html.tvn .pl.tvn video{opacity:0 !important}
      .pl .tvnCap{position:absolute;left:50%;bottom:12%;transform:translateX(-50%);max-width:86%;padding:4px 12px;border-radius:6px;background:rgba(8,8,8,.75);color:#fff;font-size:clamp(14px,3.2cqh,30px);line-height:1.4;text-align:center;white-space:pre-line;pointer-events:none;z-index:3}
      .pl.ui .tvnCap{bottom:20%}
      /* 폰 세로: 재생 칸을 화면 위에 고정하고, 굴러가는 영역(#main)을 그 아래에서 시작 → 내용이 영상 밑으로 들어가지 않음
         (영상 자리가 투명해서 밑으로 들어간 내용이 비쳐 보였음. 굴리는 중에도 어긋나지 않게 화면 틀로 막음) */
      @media (orientation: portrait) {
        html.android.tvn:not(.tv) body.watching:not(.fakeFsOn) .wPlayerSlot{position:fixed !important;top:var(--top) !important;left:0 !important;right:0 !important;width:100vw !important;height:56.25vw !important;max-height:none !important;aspect-ratio:auto !important;z-index:25}
        html.android.tvn:not(.tv) body.watching:not(.fakeFsOn) #main{top:calc(var(--top) + 56.25vw) !important}
      }`;
    document.head.appendChild(s);
  }
  function clearChain() { chain.forEach(([el, bg]) => { el.style.background = bg; }); chain = []; }
  function makeChain(pl) {
    clearChain();
    for (let p = pl.parentElement; p && p !== document.body; p = p.parentElement) {
      const bg = getComputedStyle(p).backgroundColor;
      if (bg && bg !== 'transparent' && !/rgba\(.*,\s*0\)$/.test(bg)) { chain.push([p, p.style.background]); p.style.background = 'transparent'; }
    }
  }
  // 영상 칸 위치를 안드로이드 재생기에 알려 줌 (화면이 굴러가거나 전체 화면·작은 창으로 바뀔 때마다)
  function track() {
    raf = requestAnimationFrame(track);
    if (!v) return;
    const pl = v.closest('.pl') || v;
    clipUnder(pl); cutBelow(pl);
    if (pl.parentElement !== lastParent) { lastParent = pl.parentElement; makeChain(pl); }
    const r = pl.getBoundingClientRect();
    const cs = getComputedStyle(pl);
    const vis = !document.hidden && pl.isConnected && cs.display !== 'none' && r.width > 4 && r.height > 4 && r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth && cs.visibility !== 'hidden';
    const k = vis ? [r.left, r.top, r.width, r.height, innerWidth].map(n => Math.round(n * 10) / 10).join(',') : 'hide';
    if (k === lastRect) return;
    lastRect = k;
    if (hole) { hole.style.display = vis ? '' : 'none'; if (vis) Object.assign(hole.style, { left: r.left + 'px', top: r.top + 'px', width: r.width + 'px', height: r.height + 'px', borderRadius: cs.borderRadius }); }
    A.nvRect(JSON.stringify(vis ? { x: r.left, y: r.top, w: r.width, h: r.height, vw: innerWidth, vis: true } : { vis: false }));
    if (vis) setTimeout(() => diag(r), 300);
  }
  // 영상 칸이 화면 위에 붙어 있는 동안(폰의 붙는 재생 칸) 아래 내용이 그 밑으로 굴러 들어가면,
  // 영상 칸이 투명해서 그 내용이 영상 위에 겹쳐 보임 → 영상 칸과 겹치는 만큼 내용 윗부분을 잘라 냄
  let clipped = [];
  function clipUnder(pl) {
    const slot = pl.closest('.wPlayerSlot');
    const par = slot && slot.parentElement;
    const want = [];
    if (slot && par && !document.querySelector('.fakeFs') && getComputedStyle(slot).position === 'sticky') {
      const pb = slot.getBoundingClientRect().bottom;
      for (const el of par.children) {
        if (el === slot) continue;
        const r = el.getBoundingClientRect();
        const cut = pb - r.top;
        if (cut > 0 && r.bottom > 0) { want.push(el); const v2 = 'inset(' + Math.min(cut, r.height) + 'px 0 0 0)'; if (el.style.clipPath !== v2) el.style.clipPath = v2; }
      }
    }
    for (const el of clipped) if (!want.includes(el)) el.style.clipPath = '';
    clipped = want;
  }
  // 영상이 화면 위에 떠 있는 창(다른 화면으로 가면 나오는 작은 재생 창 등)에 있을 때:
  // 재생기 영상은 앱 화면 맨 뒤에 있어서, 그 창 밑에 깔린 목록·글이 투명한 영상 칸으로 비쳐 영상을 가림
  // → 그 창보다 아래에 그려지는 화면 덩어리마다 창 자리만큼 구멍을 뚫음 (화면 덩어리 기준이라 굴려도 어긋나지 않음)
  let cut = new Map();
  function cutBelow(pl) {
    const want = new Map();
    let top = pl; while (top.parentElement && top.parentElement !== document.body) top = top.parentElement;
    const tcs = top.parentElement === document.body ? getComputedStyle(top) : null;
    if (tcs && tcs.position === 'fixed' && !document.querySelector('.fakeFs')) {
      const R = top.getBoundingClientRect(), tz = parseInt(tcs.zIndex, 10) || 0, f = (n) => Math.round(n * 10) / 10;
      for (const el of document.body.children) {
        if (el === top || el === hole || /^(SCRIPT|STYLE|LINK)$/.test(el.tagName)) continue;
        const cs = getComputedStyle(el); if (cs.display === 'none') continue;
        if (cs.position !== 'static' && (parseInt(cs.zIndex, 10) || 0) > tz) continue; // 작은 창 위에 뜨는 것(메뉴·알림 등)은 그대로
        const r = el.getBoundingClientRect();
        const x0 = Math.max(R.left, r.left), y0 = Math.max(R.top, r.top), x1 = Math.min(R.right, r.right), y1 = Math.min(R.bottom, r.bottom);
        if (x1 <= x0 || y1 <= y0) continue;
        want.set(el, `path(evenodd, "M0 0H${f(r.width)}V${f(r.height)}H0Z M${f(x0 - r.left)} ${f(y0 - r.top)}H${f(x1 - r.left)}V${f(y1 - r.top)}H${f(x0 - r.left)}Z")`);
      }
    }
    for (const [el, p] of want) if (cut.get(el) !== p) el.style.clipPath = p;
    for (const el of cut.keys()) if (!want.has(el)) el.style.clipPath = '';
    cut = want;
  }
  // 진단: 영상 칸 가운데에 겹친 요소 중 투명하지 않은 것 (이게 있으면 뒤의 안드로이드 재생기가 가려짐) → 엔진 기록
  let diagN = 0;
  function diag(r) {
    if (diagN > 12 || !v) return; diagN++;
    try {
      const opaque = (el) => { const cs = getComputedStyle(el); const bg = cs.backgroundColor; const m = /rgba?\(([^)]*)\)/.exec(bg); const a = m ? (m[1].split(',')[3] === undefined ? 1 : +m[1].split(',')[3]) : 0; return (a > 0.02 || (cs.backgroundImage && cs.backgroundImage !== 'none')) ? (bg + (cs.backgroundImage !== 'none' ? ' img' : '') + (cs.opacity !== '1' ? ' op' + cs.opacity : '')) : ''; };
      const name = (el) => el.tagName.toLowerCase() + (el.id ? '#' + el.id : '') + (el.className && typeof el.className === 'string' ? '.' + el.className.trim().split(/\s+/).slice(0, 3).join('.') : '');
      const pts = [[r.left + r.width / 2, r.top + r.height / 2], [r.left + r.width * 0.2, r.top + r.height * 0.3]];
      const out = [];
      for (const [x, y] of pts) {
        const cov = document.elementsFromPoint(x, y).map(el => { const o = opaque(el); return o ? name(el) + '=' + o : ''; }).filter(Boolean);
        out.push(Math.round(x) + ',' + Math.round(y) + ': ' + (cov.join(' | ') || '(모두 투명)'));
      }
      const msg = 'nv-web rect=' + [r.left, r.top, r.width, r.height].map(Math.round).join(',') + ' vw=' + innerWidth + ' dpr=' + devicePixelRatio + ' html.tvn=' + document.documentElement.classList.contains('tvn') + ' fs=' + !!document.querySelector('.fakeFs') + ' st=' + JSON.stringify({ state: st.state, w: st.w, h: st.h, playing: st.playing, err: TVNV.lastErr || '' }) + ' || ' + out.join(' || ');
      navigator.sendBeacon('/api/log', msg.slice(0, 1800));
    } catch (e) { try { navigator.sendBeacon('/api/log', 'nv-web diag fail ' + e); } catch (x) { } }
  }

  // ---- 자막: 영상 요소에 붙은 <track>(WebVTT)을 읽어 영상 칸 위에 직접 그림 (안드로이드 재생기 영상에는 웹 자막이 안 그려져서) ----
  let mo = null, capSrc = '', cues = [], capEl = null, capTxt = '';
  const tsec = (x) => { const p = x.trim().split(':').map(Number); return p.length === 3 ? p[0] * 3600 + p[1] * 60 + p[2] : p[0] * 60 + p[1]; };
  function parseVTT(txt) {
    const out = [];
    for (const blk of txt.replace(/\r/g, '').split(/\n\n+/)) {
      const lines = blk.split('\n'); const i = lines.findIndex(l => l.includes('-->')); if (i < 0) continue;
      const m = /([\d:.]+)\s*-->\s*([\d:.]+)/.exec(lines[i]); if (!m) continue;
      const text = lines.slice(i + 1).join('\n').replace(/<[^>]*>/g, '').replace(/&amp;/g, '&').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&nbsp;/g, ' ').trim();
      if (text) out.push({ s: tsec(m[1]), e: tsec(m[2]), text });
    }
    return out;
  }
  function capScan() {
    if (!v) return;
    const tr = [...v.querySelectorAll('track')].pop(), src = tr ? tr.src : '';
    if (src === capSrc) return;
    capSrc = src; cues = []; capDraw(true);
    if (!src) return;
    fetch(src).then(r => r.text()).then(t => { if (capSrc === src) { cues = parseVTT(t); capDraw(true); } }).catch(() => { });
  }
  function capDraw(force) {
    if (!v) return;
    const pl = v.closest('.pl'); if (!pl) return;
    if (!capEl || !pl.contains(capEl)) { capEl = document.createElement('div'); capEl.className = 'tvnCap'; pl.appendChild(capEl); }
    const t = st.t, now = cues.filter(c => c.s <= t && c.e > t).map(c => c.text);
    const txt = [...new Set(now)].join('\n');
    if (!force && txt === capTxt) return;
    capTxt = txt; capEl.textContent = txt; capEl.style.display = txt ? '' : 'none';
  }
  TVNV.attach = (video) => {
    if (v === video) return;
    diagN = 0;
    if (v) TVNV.detach();
    clearTimeout(stopT);
    v = video; css();
    Object.assign(st, { t: 0, d: NaN, playing: false, pwr: false, state: 1, w: 0, h: 0, buf: 0, ended: false });
    st.vol = video.volume; st.muted = video.muted; st.rate = video.playbackRate || 1;
    metaSent = false; seeking = false; lastT = -1; lastRect = ''; lastParent = null;
    for (const k in defs) Object.defineProperty(video, k, Object.assign({ configurable: true }, defs[k]));
    document.documentElement.classList.add('tvn');
    const pl = video.closest('.pl'); if (pl) pl.classList.add('tvn');
    hole = document.createElement('div'); hole.id = 'tvnHole'; document.body.appendChild(hole);
    capSrc = ''; cues = []; mo = new MutationObserver(capScan); mo.observe(video, { childList: true }); capScan();
    cancelAnimationFrame(raf); track();
    fire('volumechange'); // 소리 아이콘을 지금 상태로
  };
  let stopT = null;
  TVNV.detach = () => {
    if (!v) return;
    const video = v; v = null;
    cancelAnimationFrame(raf);
    for (const el of clipped) el.style.clipPath = ''; clipped = [];
    for (const el of cut.keys()) el.style.clipPath = ''; cut = new Map();
    // 다음 영상으로 바로 넘어가면 재생기 화면을 그대로 씀 (깜빡임 없이), 아니면 잠시 뒤 닫음
    clearTimeout(stopT); stopT = setTimeout(() => { if (!v) try { A.nvStop(); } catch (e) { } }, 400);
    try { A.nvRect(JSON.stringify({ vis: false })); } catch (e) { }
    for (const k in defs) delete video[k];
    document.documentElement.classList.remove('tvn');
    const pl = video.closest('.pl'); if (pl) pl.classList.remove('tvn');
    if (hole) hole.remove(); hole = null;
    if (mo) mo.disconnect(); mo = null; if (capEl) capEl.remove(); capEl = null; capSrc = ''; cues = []; capTxt = '';
    clearChain(); lastParent = null;
  };
  TVNV.active = (video) => v && v === video;
  // url: HLS 재생목록, start: 시작 위치(초), live: 실시간
  TVNV.load = (url, start, live, play) => {
    TVNV.seekLog = 0; metaSent = false; st.state = 2; st.ended = false;
    url = new URL(url, location.href).href; // 안드로이드 재생기는 전체 주소가 필요
    A.nvLoad(JSON.stringify({ url, start: start > 0 ? start : 0, live: !!live, play: play !== false, vol: outVol(), rate: st.rate }));
  };

  // 안드로이드 재생기 → 화면: 상태 (0.25초마다, 그리고 바뀔 때)
  // {t, d(초, -1 모름, -2 실시간), playing, pwr, state(1 없음 2 받는 중 3 준비 4 끝), w, h, buf, err}
  // 소리 없음 감지: 마지막으로 읽은 뒤 가장 큰 소리 (0~1, 모르면 -1)
  TVNV.peak = () => { if (TVNV.pk === undefined) return -1; const m = TVNV.pk; TVNV.pk = 0; return m; };
  // 장면 저장: 재생기 화면을 그대로 복사 → JPEG base64 (실패하면 '')
  let snapRes = null;
  TVNV.snap = () => new Promise((res) => { snapRes = res; try { A.nvSnap(); } catch (e) { res(''); } setTimeout(() => { if (snapRes === res) { snapRes = null; res(''); } }, 5000); });
  TVNV.onSnap = (b64) => { const r = snapRes; snapRes = null; if (r) r(b64 || ''); };
  TVNV.onState = (s) => {
    if (!v || !s) return;
    if (s.err) { fire('error'); TVNV.lastErr = s.err; return; }
    const was = { ...st };
    st.t = s.t; st.buf = s.buf || 0; st.state = s.state;
    if (s.pk !== undefined) TVNV.pk = Math.max(TVNV.pk || 0, s.pk); // 소리 크기 (소리 없음 감지)
    st.d = s.d === -2 ? Infinity : s.d > 0 ? s.d : NaN;
    st.ls = s.ls || 0; st.le = s.le || 0;
    if (s.w && s.h && (s.w !== st.w || s.h !== st.h)) { st.w = s.w; st.h = s.h; if (metaSent) fire('resize'); }
    if (!metaSent && (s.state >= 3 || st.d > 0)) { metaSent = true; fire('loadedmetadata'); fire('durationchange'); fire('loadeddata'); fire('canplay'); }
    else if (was.d !== st.d && !(isNaN(was.d) && isNaN(st.d))) fire('durationchange');
    if (st.pwr !== s.pwr) { st.pwr = s.pwr; fire(s.pwr ? 'play' : 'pause'); }
    if (s.state === 2 && was.state !== 2) fire('waiting');
    if (s.playing && (!was.playing || was.state === 2)) fire('playing');
    st.playing = s.playing;
    if (seeking && s.state >= 3) { seeking = false; fire('seeked'); }
    if (Math.abs(st.t - lastT) > 0.05) { lastT = st.t; fire('timeupdate'); if (cues.length) capDraw(); }
    if (s.state === 4 && !st.ended) { st.ended = true; st.pwr = false; fire('pause'); fire('ended'); }
    fire('progress');
  };
})();
