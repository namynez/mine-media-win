// ---------- 안드로이드 앱 (MineMusicPlayer for Android) ----------
// 앱의 WebView가 window.MMAndroid 를 넣어 줌. 이 파일은 본문 스크립트보다 먼저 읽힘:
//  - 미디어 세션(블루투스·자동차·잠금 화면·알림창)을 앱으로 이어 줌
//  - 본문이 다 읽힌 뒤(DOMContentLoaded): PC 전용 기능 숨기기, 폰 화면 배치, 폰의 '내 음악', PC와 동기화
(() => {
  if (!window.MMAndroid) return;
  const AND = window.MMAndroid;
  window.ANDROID = true;
  document.documentElement.classList.add('android', 'mmPhone');
  // 폰에서는 켜자마자 소리가 나지 않게 (처음 한 번만 기본값을 '멈춘 채로 시작'으로)
  try { if (localStorage.getItem('startMode') === null) localStorage.setItem('startMode', JSON.stringify('paused')); } catch (e) { }

  // ---- 미디어 세션: 본문이 등록하는 버튼 처리기와 곡 정보를 가로채서 앱(안드로이드 미디어 세션)으로 ----
  const H = {};
  let meta = null;
  if (!navigator.mediaSession) { // 혹시 없는 WebView면 흉내
    try { Object.defineProperty(navigator, 'mediaSession', { value: { metadata: null, playbackState: 'none', setActionHandler() { }, setPositionState() { } }, configurable: true }); } catch (e) { }
  }
  if (!window.MediaMetadata) window.MediaMetadata = function (o) { Object.assign(this, o || {}); };
  const ms = navigator.mediaSession;
  if (ms) {
    const osa = ms.setActionHandler ? ms.setActionHandler.bind(ms) : () => { };
    ms.setActionHandler = (a, fn) => { H[a] = fn; try { osa(a, fn); } catch (e) { } };
    const d = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(ms), 'metadata');
    try {
      Object.defineProperty(ms, 'metadata', {
        configurable: true,
        get() { return meta; },
        set(v) { meta = v; try { if (d && d.set) d.set.call(ms, v); } catch (e) { } report(); },
      });
    } catch (e) { }
  }
  const curEl = () => { try { return A[ai]; } catch (e) { return null; } };
  let rt = null, lastKey = '';
  const report = () => {
    clearTimeout(rt);
    rt = setTimeout(() => {
      const el = curEl(); if (!el) return;
      const on = !el.paused && !el.ended && !!el.currentSrc;
      const m = meta || {};
      let art = '';
      const aw = m.artwork && m.artwork[0] && m.artwork[0].src;
      if (aw) { try { const u = new URL(aw, location.href); if (u.origin === location.origin) art = u.pathname + u.search; } catch (e) { } }
      const dur = isFinite(el.duration) && el.duration > 0 ? el.duration : 0;
      const key = [on, m.title, m.artist, art, Math.round(el.currentTime / 5), dur].join('|');
      if (key === lastKey) return; lastKey = key;
      try { AND.media(on, m.title || '', m.artist || '', m.album || '', art, el.currentTime || 0, dur, el.playbackRate || 1); } catch (e) { }
    }, 200);
  };
  // 본문의 소리 요소(new Audio())는 문서 밖에 있어 이벤트가 document 까지 오지 않음 → 요소마다 직접
  const plog = (m) => { try { fetch('/api/phone/log', { method: 'POST', body: String(m) }); } catch (e) { } };
  window.mmLog = plog;
  const hookEl = (el) => {
    if (!el || el.__mm) return; el.__mm = true;
    el.addEventListener('error', () => {
      const e = el.error;
      if (e && e.code === 4 && /\/lm\/f\?/.test(el.currentSrc || el.src || '')) { try { toast('이 음악 파일의 형식(예: ALAC 무손실)은 폰에서 재생할 수 없어요'); } catch (er) { } }
      plog('재생 오류 code=' + (e && e.code) + ' ' + ((e && e.message) || '') + ' src=' + decodeURIComponent(el.currentSrc || el.src || '').slice(0, 300));
    });
    ['play', 'playing', 'pause', 'ended', 'seeked', 'durationchange', 'loadedmetadata', 'emptied', 'ratechange'].forEach(ev => el.addEventListener(ev, report));
  };
  const hookAll = () => { try { A.forEach(hookEl); } catch (e) { } };
  setInterval(() => { hookAll(); report(); }, 5000); // 혹시 놓친 변화도 맞춤 (위치는 같은 값이면 보내지 않음)
  window.mmMediaRefresh = report;

  // 알림창·블루투스·자동차·잠금 화면 버튼 → 본문의 처리기 (toggle play pause next prev fwd back seek:초)
  window.mmCmd = (a) => {
    const el = curEl();
    const call = (k, arg) => { if (H[k]) { try { H[k](arg || {}); } catch (e) { } return true; } return false; };
    if (a === 'toggle') { if (el && !el.paused) call('pause'); else call('play'); }
    else if (a === 'play') call('play');
    else if (a === 'pause') call('pause');
    else if (a === 'next') call('nexttrack');
    else if (a === 'prev') call('previoustrack');
    else if (a === 'fwd') call('seekforward', { seekOffset: 10 });
    else if (a === 'back') call('seekbackward', { seekOffset: 10 });
    else if (a.startsWith('seek:')) { const t = parseFloat(a.slice(5)); if (isFinite(t)) call('seekto', { seekTime: t }); }
    report();
  };

  // ---- 본문이 읽힌 뒤 ----
  document.addEventListener('DOMContentLoaded', () => {
    hookAll();
    // 폰 화면 배치: 폰 리모컨 화면(body.remote)용으로 다듬어 둔 배치를 그대로 씀 (설정·종료 버튼 숨김은 빼고)
    try {
      const out = [];
      const conv = (r) => {
        if (r.selectorText && r.selectorText.includes('body.remote')) {
          const sels = r.selectorText.split(',').map(x => x.trim()).filter(x => x.includes('body.remote') && !/#bSet|#bQuit|\.rcb/.test(x));
          if (sels.length) return sels.map(x => x.replace(/body\.remote/g, 'html.android body')).join(',') + '{' + r.style.cssText + '}';
          return '';
        }
        if (r.media && r.cssRules) {
          const inner = [...r.cssRules].map(conv).filter(Boolean).join('\n');
          return inner ? '@media ' + r.media.mediaText + '{' + inner + '}' : '';
        }
        return '';
      };
      for (const sh of document.styleSheets) { let rs; try { rs = sh.cssRules; } catch (e) { continue; } for (const r of rs) { const c = conv(r); if (c) out.push(c); } }
      const st = document.createElement('style');
      st.textContent = out.join('\n') + `
        html.android:not(.tv) #bRc, html.android #bMini, html.android #bMute, html.android #vol, html.android #verTag, html.android .pcOnly{display:none!important}
        html.android .rcSwMenu{display:none!important}
        /* ===== 화면 크기별 배치 =====
           한 단(목록만): 폰 세로·가로, 접는 폰, 태블릿 세로  → 아래 재생 바: 작게(기본) / ⌃ 로 펼치기
           두 단(지금 재생·가사 | 목록): 태블릿 가로·큰 화면 → PC와 같은 한 줄 재생 바 */


        /* 위쪽: 첫 줄 = 앱 이름 + 알림·설정, 둘째 줄 = 탭(넓게, 옆으로 밀어서) */
        html.android section.list > header{flex-wrap:wrap!important;gap:4px!important;row-gap:6px!important;align-items:center}
        html.android .mmBrand{order:0;flex:1 1 auto;min-width:0;display:flex;align-items:center;gap:8px;font-weight:800;font-size:16px;letter-spacing:-.2px;color:var(--text);white-space:nowrap;overflow:hidden}
        html.android .mmBrand img{width:24px;height:24px;border-radius:6px;flex:none}
        html.android .mmBrand span{color:var(--accent)}
        html.android section.list > header .gear{order:1}
        html.android section.list > header #tabs{order:10!important;flex:1 0 100%!important;min-width:0!important;flex-wrap:nowrap!important;overflow-x:auto!important}
        html.android section.list > header #tabs button{flex:none!important}
        html.android section.list > header .sp{display:none!important}
        html.android section.list > header .gear{flex:none;width:34px!important;height:34px!important;padding:0!important;display:flex;align-items:center;justify-content:center}
        html.android section.list > header .gear svg{width:20px;height:20px}
        html.android #bQuit{display:none!important} /* 끝내기는 알림창의 [끝내기] */
        html.android section.list > header #tabs button:not(.hsBtn){padding-left:10px!important;padding-right:10px!important}
        /* 폰 가로(키가 낮음): 세로 공간이 귀하므로 한 줄로 (가로는 넉넉해서 탭이 거의 다 보임) */
        @media (orientation:landscape) and (max-height:560px){
          html.android section.list > header{flex-wrap:nowrap!important}
          html.android .mmBrand{display:none}
          html.android section.list > header #tabs{order:0!important;flex:1 1 auto!important}
        }
        /* 폰 가로(키가 낮음): 위쪽을 더 납작하게 */
        @media (orientation:landscape) and (max-height:560px){
          html.android section.list > header{padding-top:max(4px, env(safe-area-inset-top))!important;padding-bottom:4px!important}
          html.android .sub{padding:6px 14px 2px!important}
          html.android .sub .chips{margin-bottom:4px!important}
          html.android .vhead{padding:0 0 4px!important}
          html.android .vhead .hm{display:none!important}
          html.android .vhead h1{font-size:14px!important}
        }

        /* 창(설정·동기화 등): 화면이 낮아도 아래 버튼이 늘 보이게 */
        html.android .stm .stBox .stActs{position:sticky;bottom:-18px;background:var(--panel);margin:8px -22px -18px;padding:10px 22px calc(12px);border-top:1px solid #262b36;z-index:2}
        @media (max-height:560px){ html.android .stm .stBox{padding:14px 18px 18px} html.android .stm .stBox .stActs{margin:8px -18px -18px;padding:8px 18px 10px} }
        html.android #ol li .a .lk{pointer-events:none;text-decoration:none}
        html.android .setRow{flex-wrap:wrap;row-gap:8px}
        html.android .setRow .sl2{flex:1 1 200px}
        html.android .setRow .seg{flex:1 1 100%}
        html.android .stm .stBox{width:min(560px,calc(100vw - 20px));max-height:calc(100dvh - 24px)}
        html.android section.list > header #tabs{flex-wrap:nowrap!important;overflow-x:auto!important;scrollbar-width:none}
        html.android section.list > header #tabs::-webkit-scrollbar{display:none}
        html.android section.list > header #tabs button{flex:none!important}
        html.android .mmDirs{display:flex;flex-direction:column;gap:4px;max-height:50vh;overflow:auto;margin:8px 0}
        html.android .mmDirs button{display:flex;align-items:center;gap:10px;text-align:left;padding:11px 12px;border-radius:10px;background:#1b1f27;color:var(--text);font-size:14px}
        html.android .mmDirs button:active{background:#262b36}
        html.android .mmPath{font-size:12.5px;color:var(--sub);word-break:break-all}
        html.android .mmSync .cmp{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin:10px 0}
        html.android .mmSync .cmp > div{background:#1b1f27;border-radius:12px;padding:10px 12px;font-size:13px;line-height:1.7}
        html.android .mmSync .cmp b.h{display:block;font-size:12px;color:var(--sub);font-weight:600}
        html.android .mmSync .opt{display:flex;flex-direction:column;gap:6px;margin:8px 0}
        html.android .mmSync .opt label{display:flex;gap:10px;align-items:flex-start;padding:10px 12px;border-radius:10px;background:#1b1f27;font-size:14px;line-height:1.45}
        html.android .mmSync .opt label small{display:block;color:var(--sub);font-size:12px}
        html.android .mmSync .opt input{margin-top:3px;accent-color:var(--accent);width:18px;height:18px;flex:none}
        html.android .mmSync .prog{height:8px;border-radius:4px;background:#262a33;overflow:hidden;margin:10px 0 6px}
        html.android .mmSync .prog i{display:block;height:100%;background:var(--accent);width:0;transition:width .3s}
        html.android .mmSync .cur{font-size:12.5px;color:var(--sub);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
      `;
      document.head.appendChild(st);
    } catch (e) { }
    const lt = document.querySelector('#tabs button[data-tab=lm]'); if (lt) lt.title = '폰에 저장된 음악 파일';
    // 맨 위 왼쪽에 앱 이름
    try {
      const hd = document.querySelector('section.list > header');
      if (hd && !hd.querySelector('.mmBrand')) { const br = document.createElement('div'); br.className = 'mmBrand'; br.innerHTML = '<img src="/icon.png" alt=""><b>Mine<span>Music</span></b>'; hd.prepend(br); }
    } catch (e) { }
    // 탭 줄: 화면에 다 안 들어가면 ‹ › 표시 (멜론 차트 줄과 같은 방식)
    try { hScroll(document.getElementById('tabs')); } catch (e) { }


    // 진행 막대: 손가락으로 끌어서 이동 (놓을 때 이동)
    try {
      const bar = document.getElementById('bar');
      bar.style.touchAction = 'none';
      bar.addEventListener('touchstart', (e) => {
        if (!canSeek()) return;
        const d = curDuration();
        const ratio = (t) => { const r = bar.getBoundingClientRect(); return Math.min(1, Math.max(0, (t.clientX - r.left) / r.width)); };
        let p = ratio(e.touches[0]);
        bar.classList.add('drag'); window.__mmSeeking = true;
        const show = () => { const pc = p * 100 + '%'; $('pg').style.width = pc; $('kn').style.left = pc; $('tcur').textContent = fmt(p * d); const tip = $('tip'); tip.style.left = pc; tip.textContent = fmt(p * d); };
        const mv = (ev) => { p = ratio(ev.touches[0]); show(); ev.preventDefault(); };
        const up = (ev) => {
          document.removeEventListener('touchmove', mv); document.removeEventListener('touchend', up); document.removeEventListener('touchcancel', up);
          bar.classList.remove('drag'); window.__mmSeeking = false;
          if (ev.type === 'touchend') { ev.preventDefault(); A[ai].currentTime = p * d; try { syncLyrics(true); } catch (er) { } report(); }
        };
        document.addEventListener('touchmove', mv, { passive: false }); document.addEventListener('touchend', up); document.addEventListener('touchcancel', up);
        show(); e.preventDefault();
      }, { passive: false });
    } catch (e) { }
    // 바깥 주소: 유튜브 앱·브라우저로
    const _wo = window.open;
    window.open = function (url, ...rest) {
      const u = String(url || '');
      if (/^https?:\/\//.test(u) && !/^https?:\/\/(127\.0\.0\.1|localhost)[:/]/.test(u)) { try { AND.openUrl(u); } catch (e) { } return null; }
      return _wo.call(window, url, ...rest);
    };
    // 뮤직비디오: 폰에서는 유튜브(앱)에서 찾아 봄
    try {
      // 뮤직비디오: 먼저 유튜브에서 영상을 찾아, TubeDeck 앱이 있으면 TubeDeck에서 바로 재생 (없으면 유튜브 앱·브라우저)
      openMV = async (s) => {
        const qq = (s.artist + ' ' + s.title + ' MV').trim();
        try { if (!A[ai].paused) A[ai].pause(); } catch (e) { }
        toast('뮤직비디오를 찾는 중…');
        let id = '';
        try { id = (await jget('/api/mvid?q=' + encodeURIComponent(qq))).id || ''; } catch (e) { }
        let viaTD = false;
        try { viaTD = !!AND.openTubeDeck(qq, id); } catch (e) { }
        if (!viaTD) { try { AND.openUrl(id ? 'https://www.youtube.com/watch?v=' + id : 'https://www.youtube.com/results?search_query=' + encodeURIComponent(qq)); } catch (e) { } }
        toast(viaTD ? 'TubeDeck에서 뮤직비디오를 열어요 (음악은 일시정지)' : '유튜브에서 뮤직비디오를 열어요 (음악은 일시정지)');
      };
      const mvb = document.getElementById('bNowMV'); if (mvb) mvb.title = '뮤직비디오 보기';
    } catch (e) { }

    // 탭을 바꾸면 고른 탭이 보이게 (탭 줄은 옆으로 밀림)
    try {
      const _st = setTab;
      setTab = function (...a) { const r = _st.apply(this, a); try { const b = document.querySelector('#tabs button.on'); if (b) b.scrollIntoView({ inline: 'nearest', block: 'nearest' }); } catch (e) { } return r; };
    } catch (e) { }
    // 메뉴: 폰에서 의미 없는 항목(탐색기에서 보기 등) 빼고, 'TubeDeck' → '유튜브'
    try {
      const _pm = popMenu;
      popMenu = (at, items, ...rest) => _pm(at, (items || []).filter(it => !(it && typeof it === 'object' && /탐색기|미니 플레이어/.test(it.label || ''))).map(it => (it && typeof it === 'object' && /\(TubeDeck\)/.test(it.label || '') ? Object.assign({}, it) : it)), ...rest);
    } catch (e) { }

    // ---- 모바일 데이터: 화면 상태 알리기 · 다음 곡 미리 받기 정책 · 바뀌면 알림 ----
    const mb = (n) => { n = +n || 0; return n >= 1e9 ? (n / 1e9).toFixed(2) + 'GB' : n >= 1e6 ? (n / 1e6).toFixed(n >= 1e8 ? 0 : 1) + 'MB' : Math.round(n / 1e3) + 'KB'; };
    const DataCfg = { cellNext: 'one', cellNotice: true };
    jget('/api/phone/cfg').then(c => Object.assign(DataCfg, c)).catch(() => { });
    const netNow = () => { try { return AND.netType ? AND.netType() : ''; } catch (e) { return ''; } };
    window.mmNextPolicy = () => netNow() === 'cell' && DataCfg.cellSaver ? (DataCfg.cellNext || 'one') : 'two'; // 절약 모드가 꺼져 있으면 제한 없이
    try {
      const playingNow = () => A.some(a => !a.paused && !a.ended);
      let lastVis = '';
      const sendVis = () => {
        const k = !document.hidden + '|' + playingNow(); if (k === lastVis) return; lastVis = k;
        fetch('/api/phone/vis', { method: 'POST', body: JSON.stringify({ Vis: !document.hidden, Playing: playingNow() }) }).catch(() => { lastVis = ''; });
      };
      document.addEventListener('visibilitychange', sendVis);
      A.forEach(a => ['play', 'pause', 'ended'].forEach(ev => a.addEventListener(ev, () => setTimeout(sendVis, 300))));
      setInterval(sendVis, 60000);
      sendVis();
      // Wi-Fi → 모바일 데이터로 바뀌면 한 번 알림
      let prevNet = netNow();
      setInterval(() => {
        const n = netNow(); if (!n || n === prevNet) return;
        const was = prevNet; prevNet = n;
        if (n === 'cell' && was === 'wifi' && DataCfg.cellSaver && DataCfg.cellNotice !== false)
          toast(`모바일 데이터로 바뀌었어요 · 재생하면 1분에 약 ${DataCfg.cellLowQ ? '0.4' : '1'}MB${DataCfg.cellLowQ ? ' (절약 음질)' : ''}`, 6000);
      }, 4000);
    } catch (e) { }

    // ---- 설정: PC 전용 항목 빼고, 폰 전용 항목 넣기 ----
    try {
      const _so = Settings.open.bind(Settings);
      Settings.open = async function () {
        await _so();
        const m = document.getElementById('stModal');
        const box = m.querySelector('.setBox'); if (!box) return;
        box.querySelectorAll('.setRow').forEach(r => {
          const b = r.querySelector('.sl2 b'); const t = b ? b.textContent : '';
          if (/최소화하면 미니|Windows 11|저장 위치|다른 기기와 동기화|리스트 백업/.test(t) || (/폰으로 조작/.test(t) && !(window.TVNav && TVNav.on))) r.remove(); // TV: 폰으로 조작은 남김
        });
        let cfg = {}; try { cfg = await jget('/api/phone/cfg'); } catch (e) { }
        const sec = box.querySelectorAll('.stSec')[1] || box.querySelector('.stSec');
        const rows = document.createElement('div');
        rows.innerHTML = `<div class="setRow"><div class="sl2"><b>다른 기기와 동기화 (PC·폰)</b><span>내 리스트·만든 리스트를 맞추고 ‘내 음악’ 파일을 주고받아요. 상대 기기에서 [기다리기]를 누른 뒤 여기서 <b>[연결]</b>로 그 기기를 고르고 코드를 넣거나 QR을 찍어요. 이 폰이 기다리려면 <b>[기다리기]</b>.</span></div><div style="display:flex;gap:6px;flex-wrap:wrap"><button class="bt" id="sPhWait">기다리기</button><button class="bt pri" id="sPhSync">연결</button></div></div>
          <div class="setRow"><div class="sl2"><b>임시 저장</b><span id="sTmpUse">차트·검색으로 들은 곡을 잠깐 받아 둔 것. 지우면 듣던 곡은 멈추고, 내 리스트에 보관한 곡은 남겨요.</span></div><button class="bt" id="sTmpClr">비우기</button></div>
          <div class="setRow"><div class="sl2"><b>모바일 데이터 절약</b><span>켜면 아래 설정대로 모바일 데이터를 아껴요. 끄면(기본) 모바일 데이터에서도 Wi-Fi처럼 제한 없이 가장 빠르게 동작해요. Wi-Fi에서는 늘 제한 없이. ${cfg.net === 'cell' ? '<span style="color:var(--warn);font-weight:700">지금 모바일 데이터</span>' : cfg.net === 'wifi' ? '지금 Wi-Fi' : ''}<br>이 앱이 모바일 데이터로 받은 양: 오늘 <span style="color:var(--text);font-weight:700">${mb(cfg.use && cfg.use.day)}</span> · 이번 달 <span style="color:var(--text);font-weight:700">${mb(cfg.use && cfg.use.month)}</span> (앨범 이미지 제외)</span></div><label class="sw"><input type="checkbox" id="sCellSaver"${cfg.cellSaver ? ' checked' : ''}><span></span></label></div>
          <div class="mdSub" style="margin:0 0 4px 6px;padding-left:12px;border-left:2px solid var(--line)"${cfg.cellSaver ? '' : ' hidden'}>
          <div class="setRow"><div class="sl2"><b>절약 음질</b><span>약 48kbps로 받아 데이터를 1/3쯤만 써요 (1분에 약 0.4MB, 보통은 약 1MB). 음질은 조금 낮아져요. 이렇게 받은 리스트 보관 곡은 Wi-Fi에서 원래 음질로 다시 받아요.</span></div><label class="sw"><input type="checkbox" id="sCellLowQ"${cfg.cellLowQ ? ' checked' : ''}><span></span></label></div>
          <div class="setRow"><div class="sl2"><b>다음 곡 미리 받기</b><span>곡이 바뀔 때 끊기지 않게 미리 받아 둬요. 곡을 자주 넘기면 덜 받는 쪽이 아껴요.</span></div>
            <select id="sCellNext">${[['two', '두 곡 미리'], ['one', '절반 들은 뒤 한 곡'], ['off', '끝나기 직전에만']].map(([k, n]) => `<option value="${k}"${(cfg.cellNext || 'one') === k ? ' selected' : ''}>${n}</option>`).join('')}</select></div>
          <div class="setRow"><div class="sl2"><b>리스트 곡 보관도 모바일 데이터로</b><span>리스트에 담은 곡을 인터넷 없이 들을 수 있게 폰에 받아 두는 것을 모바일 데이터에서도 해요. 끄면 Wi-Fi에서만 받아요.${cfg.waitWifi ? ' <span style="color:var(--warn);font-weight:700">· 지금 Wi-Fi를 기다리는 중</span>' : ''}</span></div><label class="sw"><input type="checkbox" id="sOffCell"${cfg.offCell ? ' checked' : ''}><span></span></label></div>
          <div class="setRow"><div class="sl2"><b>차트 곡 미리 준비</b><span>켜면 차트를 받을 때 곡을 미리 찾고 상위 곡은 소리까지 받아 둬서 누르면 바로 나와요. 끄면 누를 때 받아요. Wi-Fi에 붙으면 미리 준비해요.</span></div><label class="sw"><input type="checkbox" id="sCellPre"${cfg.cellChartPre ? ' checked' : ''}><span></span></label></div>
          <div class="setRow"><div class="sl2"><b>안 쓸 때는 차트 새로 받기 미루기</b><span>재생도 안 하고 화면도 꺼져 있으면 30분마다 받는 차트를 앱을 다시 볼 때까지 미뤄요.</span></div><label class="sw"><input type="checkbox" id="sCellDefer"${cfg.cellDefer !== false ? ' checked' : ''}><span></span></label></div>
          <div class="setRow"><div class="sl2"><b>모바일 데이터로 바뀌면 알려 주기</b><span>Wi-Fi가 끊겨 모바일 데이터로 넘어가면 한 번 알려 줘요.</span></div><label class="sw"><input type="checkbox" id="sCellNotice"${cfg.cellNotice !== false ? ' checked' : ''}><span></span></label></div>
          </div>`;
        const ref = sec.firstChild; while (rows.firstChild) sec.insertBefore(rows.firstChild, ref); // 적은 순서대로 맨 위에
        if (window.TVNav && window.MMAndroid) { const tr = TVNav.row('sl2'); if (tr) sec.insertBefore(tr, sec.firstChild); }
        box.querySelector('#sPhSync').onclick = () => PhSync.open();
        const tmpUpd = async () => { try { const d = await jget('/api/storage'); const u = box.querySelector('#sTmpUse'); if (u) u.textContent = d.cacheCount + '곡 · ' + fmtSize(d.cacheSize) + ' 사용 중. 지우면 듣던 곡은 멈추고, 내 리스트에 보관한 곡은 남겨요.'; return d; } catch (e) { return null; } };
        tmpUpd();
        box.querySelector('#sTmpClr').onclick = async () => { const d = await tmpUpd(); if (d && await clearTempCache(d.cacheCount, d.cacheSize)) tmpUpd(); };
        box.querySelector('#sPhWait').onclick = () => SyncUI.open();
        const setC = (k, v, msg) => { DataCfg[k] = v; jpost('/api/phone/cfg', { [k]: v }).catch(() => { }); if (msg) toast(msg); };
        box.querySelector('#sCellSaver').onchange = (e) => {
          setC('cellSaver', e.target.checked, e.target.checked ? '모바일 데이터에서는 아래 설정대로 아껴요' : '모바일 데이터에서도 제한 없이 동작해요');
          box.querySelector('.mdSub').hidden = !e.target.checked; // 세부 설정 값은 그대로 기억
        };
        box.querySelector('#sOffCell').onchange = (e) => setC('offCell', e.target.checked, e.target.checked ? '모바일 데이터에서도 리스트 곡을 받아요' : 'Wi-Fi에서만 리스트 곡을 받아요');
        box.querySelector('#sCellLowQ').onchange = (e) => setC('cellLowQ', e.target.checked, e.target.checked ? '모바일 데이터에서는 절약 음질로 받아요' : '모바일 데이터에서도 보통 음질로 받아요');
        box.querySelector('#sCellNext').onchange = (e) => setC('cellNext', e.target.value);
        box.querySelector('#sCellPre').onchange = (e) => setC('cellChartPre', e.target.checked);
        box.querySelector('#sCellDefer').onchange = (e) => setC('cellDefer', e.target.checked);
        box.querySelector('#sCellNotice').onchange = (e) => setC('cellNotice', e.target.checked);
        const cr = box.querySelector('.cr'); if (cr) { let v = ''; try { v = AND.version(); } catch (e) { } cr.textContent = 'MineMusic ' + (window.MMiOS ? 'iOS ' : 'Android ') + (v || '?') + (APPVER ? ' (엔진 ' + APPVER + ')' : '') + ' · © octopusy'; }
      };
    } catch (e) { }
    // ---- TV: 폰으로 조작 창에서 PC 전용 줄 빼고, 'PC' 글자를 'TV'로 ----
    try {
      if (window.TVNav && TVNav.on && typeof RCUI !== 'undefined') {
        const _rr = RCUI.render.bind(RCUI);
        RCUI.render = function (d, pair) {
          _rr(d, pair);
          const m = document.getElementById('stModal'); if (!m) return;
          m.querySelectorAll('.setRow').forEach(r => { const b = r.querySelector('.sl2 b'); if (b && /창을 닫아도|Windows 시작|폰이 연결되면/.test(b.textContent)) r.remove(); });
          const w = document.createTreeWalker(m, NodeFilter.SHOW_TEXT); let n;
          while ((n = w.nextNode())) if (n.nodeValue.includes('PC')) n.nodeValue = n.nodeValue.replace(/PC/g, 'TV').replace(/\s*처음 켤 때 Windows 방화벽[^.]*\./, '');
        };
      }
    } catch (e) { }

    // ---- 내 음악: 폰의 음악 파일 (권한 → 기본 폴더 읽기) ----
    try {
      let inited = false;
      const initLM = async (quiet) => {
        if (!quiet) setStatus('폰의 음악 파일을 찾는 중…', 'busy');
        try { LM.data = await jpost('/api/lm/android/init', {}); inited = true; } catch (e) { }
        if (!quiet) setStatus('');
        if (tab === 'lm') { LM.renderBar(); LM.show(true); }
      };
      window.mmAudioPerm = (ok) => {
        if (ok) initLM();
        else toast('음악 파일 읽기를 허용해야 폰의 음악을 볼 수 있어요 (설정 › 애플리케이션 › MineMusic › 권한)');
      };
      const hasPerm = () => { try { return !!AND.hasAudio(); } catch (e) { return true; } };
      const _open = LM.open.bind(LM);
      LM.open = async function () {
        await _open();
        if (!hasPerm()) { try { AND.askAudio(); } catch (e) { } return; }
        if (!inited) initLM(!!(this.data.items || []).length);
      };
      const _rb = LM.renderBar.bind(LM);
      LM.renderBar = function () {
        _rb();
        const bar = document.getElementById('lmBar');
        bar.querySelectorAll('button.mk').forEach(b => b.remove());
        const mk = (label, fn) => { const b = document.createElement('button'); b.className = 'mk'; b.textContent = label; b.onclick = fn; bar.appendChild(b); };
        if (!hasPerm()) mk('🔓 음악 파일 읽기 허용', () => { try { AND.askAudio(); } catch (e) { } });
        else { mk('＋ 폴더', () => Dirs.open()); mk('↻ 다시 찾기', () => LM.rescan()); }
        // 폴더 칩을 길게 누르면 폴더 메뉴 (오른쪽 클릭 대신)
        bar.querySelectorAll('button:not(.mk)').forEach(b => { if (b.oncontextmenu) { let t; b.addEventListener('touchstart', (e) => { t = setTimeout(() => b.oncontextmenu({ preventDefault() { }, clientX: e.touches[0].clientX, clientY: e.touches[0].clientY }), 550); }, { passive: true }); b.addEventListener('touchend', () => clearTimeout(t)); b.addEventListener('touchmove', () => clearTimeout(t), { passive: true }); } });
      };
      // 앱을 다시 볼 때 새 파일 반영 (내 음악을 보고 있으면)
      document.addEventListener('visibilitychange', () => { if (!document.hidden && tab === 'lm' && hasPerm()) initLM(true); });
    } catch (e) { }

    // 폴더 고르기 (폰 저장소)
    const Dirs = {
      async open(path) {
        const m = document.getElementById('stModal'); m.classList.add('on');
        let d; try { d = await jget('/api/lm/android/dirs?path=' + encodeURIComponent(path || '')); } catch (e) { toast(e.message); return; }
        const rel = d.path === d.root ? '내장 저장공간' : '내장 저장공간/' + d.path.slice(d.root.length + 1);
        m.innerHTML = `<div class="stBox setBox"><div class="setHead"><h2>폴더 추가</h2><button class="stX">✕</button></div>
          <div class="mmPath">📁 ${ESC(rel)}${d.files ? ` · 음악 파일 ${d.files}개` : ''}</div>
          <div class="mmDirs">${d.up ? '<button data-p="' + ESC(d.up) + '">⬆️ 위 폴더로</button>' : ''}${d.dirs.map(x => `<button data-p="${ESC(x.path)}">📁 ${ESC(x.name)}</button>`).join('') || '<div class="ds">하위 폴더가 없어요</div>'}</div>
          <div class="stActs"><button class="bt no">취소</button><button class="bt pri add">이 폴더 추가</button></div></div>`;
        const close = () => m.classList.remove('on');
        m.querySelector('.stX').onclick = m.querySelector('.no').onclick = close;
        m.querySelectorAll('.mmDirs button[data-p]').forEach(b => b.onclick = () => this.open(b.dataset.p));
        m.querySelector('.add').onclick = async () => {
          close(); setStatus('폴더를 읽는 중…', 'busy');
          let r; try { r = await jpost('/api/lm/add', { Paths: [d.path] }); } catch (e) { setStatus(''); toast(e.message); return; }
          setStatus(''); LM.data = r; LM.renderBar(); LM.show(true);
          toast(r.added ? r.added + '곡을 내 음악에 추가했어요' : '이 폴더에는 음악 파일이 없어요');
        };
      },
    };

    // ---- PC와 동기화 (폰) ----
    const fmtMB = (b) => b >= 1e9 ? (b / 1e9).toFixed(1) + 'GB' : Math.max(0.1, b / 1e6).toFixed(b >= 1e8 ? 0 : 1) + 'MB';
    // 폰: 공용 동기화 화면 (QR 찍기 + 같은 네트워크의 PC를 찾아 6자리 코드)
    const PhSync = window.PhSync = { open: () => SyncClient.open(), connect: (url) => SyncClient.connect({ URL: url }) };
    // 앱이 QR을 찍으면 (또는 기본 카메라 → 브라우저 → 앱으로 열리면)
    window.mmSyncQr = (raw) => {
      const s = String(raw || '').trim();
      if (!/^http:\/\/[^/]+\/s\/[0-9a-f]{32}\/?$/.test(s)) { toast('MineMusicPlayer 동기화 QR이 아니에요. 상대 기기의 설정 › 다른 기기와 동기화 [기다리기]의 QR을 찍어 주세요'); return; }
      PhSync.connect(s);
    };

    // ---- 앱의 [뒤로] 버튼: 열린 메뉴·창부터 닫고 (처리했으면 true) ----
    window.mmBack = () => {
      const pm = document.getElementById('pmenu'); if (pm && pm.classList.contains('on')) { closeMenu(); return true; }
      const sw = document.querySelector('.rcSwMenu.on'); if (sw) { sw.classList.remove('on'); return true; }
      const md = document.getElementById('stModal'); if (md && md.classList.contains('on')) { md.classList.remove('on'); clearInterval(PhSync.t); return true; }
      const lb = document.getElementById('lyrBig'); if (lb && lb.classList.contains('on')) { bigLyrics(false); return true; }
      const qp = document.querySelector('.qpanel.on, .queue.on, #queuePanel.on'); if (qp) { qp.classList.remove('on'); return true; }
      const bb = document.getElementById('bBack'); if (bb && bb.style.display !== 'none' && bb.offsetParent) { bb.click(); return true; }
      if (typeof tab !== 'undefined' && tab !== 'top100') { setTab('top100'); return true; }
      return false;
    };
    report();
  });
})();

// ---------- 폰 화면 공용 (안드로이드 앱 + 폰 리모컨 화면) ----------
// 아래 재생 바: 작게(기본) ↔ ⌃ 로 펼치기, [가사] 버튼, 가사를 크게 볼 때도 재생 바는 그대로
(() => {
  if (!(window.MMAndroid || window.__REMOTE)) return;
  document.documentElement.classList.add('mmPhone');
  document.addEventListener('DOMContentLoaded', () => {
    try {
      const st = document.createElement('style');
      st.textContent = `
        html.mmPhone .seek .bar.drag .kn{opacity:1!important}
        html.mmPhone .seek .bar.drag .tip{display:block!important;opacity:1!important}
        #bExp{display:none;flex:none;width:38px;height:38px;align-items:center;justify-content:center;border-radius:50%;color:var(--sub);background:transparent}
        #bLyr{display:none;flex:none;flex-direction:column;align-items:center;justify-content:center;gap:1px;width:42px;height:42px;border-radius:10px;color:var(--sub);background:transparent;font-size:10px;line-height:1}
        #bLyr svg{width:20px;height:20px;fill:currentColor}
        #bLyr:active{background:#ffffff14;color:var(--text)}
        html.mmPhone.lyrOpen #bLyr{color:var(--accent)}
        html.mmPhone footer{z-index:31}  /* 가사 화면(30) 위에 진행 막대가 보이게 */
        #bExp svg{width:24px;height:24px;fill:currentColor;transition:transform .2s}
        @media (orientation:portrait) and (max-width:999px), (orientation:landscape) and (max-height:560px), (orientation:landscape) and (max-width:839px){
          html.mmPhone #bExp{display:flex}
          html.mmPhone #bLyr{display:flex}
          html.mmPhone body .now{display:none!important}
          html.mmPhone body main{grid-template-columns:minmax(0,1fr)!important;grid-template-rows:minmax(0,1fr)!important;grid-area:m!important}
          html.mmPhone body .app{grid-template-columns:minmax(0,1fr)!important;grid-template-rows:minmax(0,1fr) auto!important;grid-template-areas:"m" "f"!important}
          html.mmPhone body footer{grid-area:f!important}
          html.mmPhone .toast{bottom:calc(76px + env(safe-area-inset-bottom))!important;left:50%!important;right:auto!important;transform:translateX(-50%)!important}

          /* 작게 */
          html.mmPhone:not(.mmFull) footer{display:flex!important;flex-direction:row!important;align-items:center!important;gap:2px!important;position:relative!important;
            padding:9px max(6px, env(safe-area-inset-right)) calc(3px + env(safe-area-inset-bottom)) max(10px, env(safe-area-inset-left))!important;border-right:0!important;border-top:1px solid var(--line)!important;overflow:visible!important;row-gap:0!important}
          html.mmPhone:not(.mmFull) .pl-l{display:flex!important;visibility:visible!important;flex:1 1 auto!important;min-width:0!important;flex-direction:row!important;text-align:left!important;gap:10px!important;align-items:center!important}
          html.mmPhone:not(.mmFull) .pl-l .mini{width:40px!important;height:40px!important;border-radius:6px!important;flex:none}
          html.mmPhone:not(.mmFull) .pl-l > div:last-child{width:auto!important;min-width:0}
          html.mmPhone:not(.mmFull) .pl-l .mt{font-size:14px!important}
          html.mmPhone:not(.mmFull) .pl-c{flex:none!important;display:block!important;position:static!important}
          html.mmPhone:not(.mmFull) #bShuffle, html.mmPhone:not(.mmFull) #bRepeat, html.mmPhone:not(.mmFull) .pl-r{display:none!important}
          html.mmPhone:not(.mmFull) .ctrls{gap:0!important}
          html.mmPhone:not(.mmFull) .ctrls button{width:40px!important;height:40px!important}
          html.mmPhone:not(.mmFull) .ctrls .play{width:42px!important;height:42px!important;margin:0 2px}
          html.mmPhone:not(.mmFull) .ctrls svg{width:24px!important;height:24px!important}
          html.mmPhone:not(.mmFull) .ctrls .play svg{width:24px!important;height:24px!important}
          html.mmPhone:not(.mmFull) .seek{position:absolute!important;left:0;right:0;top:-11px;width:auto!important;max-width:none!important;margin:0!important;padding:0!important;gap:0!important;z-index:3}
          html.mmPhone:not(.mmFull) #tcur, html.mmPhone:not(.mmFull) #tdur{display:none!important}
          html.mmPhone:not(.mmFull) .seek .bar{height:22px!important}
          html.mmPhone:not(.mmFull) .seek .bar .tr, html.mmPhone:not(.mmFull) .seek .bar .bf, html.mmPhone:not(.mmFull) .seek .bar .pg{height:3px!important}
          html.mmPhone:not(.mmFull) .seek .bar.drag .tr, html.mmPhone:not(.mmFull) .seek .bar.drag .bf, html.mmPhone:not(.mmFull) .seek .bar.drag .pg{height:6px!important}

          /* 펼침: 곡 정보 / 조작 / 진행 막대 / 기타 버튼 */
          html.mmPhone.mmFull footer{display:grid!important;position:relative!important;grid-template-columns:minmax(0,1fr)!important;grid-template-areas:"l" "c" "r"!important;row-gap:4px!important;
            padding:8px max(14px, env(safe-area-inset-right)) calc(4px + env(safe-area-inset-bottom)) max(14px, env(safe-area-inset-left))!important;border-right:0!important;border-top:1px solid var(--line)!important}
          html.mmPhone.mmFull .pl-l{display:flex!important;visibility:visible!important;flex-direction:row!important;text-align:left!important;gap:10px!important;padding-right:44px;align-items:center}
          html.mmPhone.mmFull .pl-l .mini{width:44px!important;height:44px!important;border-radius:6px!important;flex:none}
          html.mmPhone.mmFull .pl-l > div:last-child{width:auto!important;min-width:0}
          html.mmPhone.mmFull .pl-c{display:flex!important;flex-direction:column!important;gap:0!important;width:100%!important;align-items:center}
          html.mmPhone.mmFull .ctrls{justify-content:center!important;gap:clamp(8px,4vw,26px)!important}
          html.mmPhone.mmFull .ctrls button{width:46px!important;height:46px!important}
          html.mmPhone.mmFull .ctrls .play{width:56px!important;height:56px!important}
          html.mmPhone.mmFull .seek{width:100%!important;max-width:620px!important;margin:0 auto!important}
          html.mmPhone.mmFull .pl-r{display:flex!important;justify-content:space-between!important;flex-wrap:nowrap!important;gap:2px!important;width:100%;max-width:620px;margin:0 auto}
          html.mmPhone.mmFull #bExp{position:absolute;right:max(6px, env(safe-area-inset-right));top:8px}
          html.mmPhone.mmFull #bLyr{position:absolute;right:calc(max(6px, env(safe-area-inset-right)) + 42px);top:6px}
          html.mmPhone.mmFull .pl-l{padding-right:92px!important}
          html.mmPhone.mmFull #bExp svg{transform:rotate(180deg)}
          html.mmPhone.mmFull .aqF:not(:empty){display:block;margin-top:2px;font-size:11px;color:var(--sub);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;font-variant-numeric:tabular-nums}
        }
        /* 작게 · 폭이 넓을 때(태블릿 세로, 폰 가로): 곡 정보 왼쪽 | 조작 버튼 가운데 | ⌃ 오른쪽 (오른쪽으로 쏠리지 않게) */
        @media (orientation:portrait) and (min-width:600px) and (max-width:999px), (orientation:landscape) and (min-width:600px) and (max-height:560px), (orientation:landscape) and (min-width:600px) and (max-width:839px){
          html.mmPhone:not(.mmFull) footer{display:grid!important;grid-template-columns:minmax(0,1fr) auto minmax(0,1fr)!important;column-gap:12px!important}
          html.mmPhone:not(.mmFull) .pl-l{grid-column:1!important;grid-row:1!important}
          html.mmPhone:not(.mmFull) .pl-c{grid-column:2!important;grid-row:1!important}
          html.mmPhone:not(.mmFull) #bExp{grid-column:3!important;grid-row:1!important;justify-self:end!important}
          html.mmPhone:not(.mmFull) #bLyr{grid-column:3!important;grid-row:1!important;justify-self:end!important;margin-right:44px}
          html.mmPhone:not(.mmFull) #bShuffle, html.mmPhone:not(.mmFull) #bRepeat{display:flex!important}
          html.mmPhone:not(.mmFull) .ctrls{gap:6px!important}
          html.mmPhone:not(.mmFull) .ctrls button{width:44px!important;height:44px!important}
          html.mmPhone:not(.mmFull) .ctrls .play{width:48px!important;height:48px!important;margin:0 4px}
        }
        /* 폰 가로에서 펼침: 왼쪽 재생 패널 | 오른쪽 목록 */
        @media (orientation:landscape) and (max-height:560px){
          html.mmPhone.mmFull body .app{grid-template-columns:minmax(250px,36%) minmax(0,1fr)!important;grid-template-rows:minmax(0,1fr)!important;grid-template-areas:"f m"!important}
          html.mmPhone.mmFull footer{display:flex!important;flex-direction:column!important;justify-content:center!important;gap:6px!important;border-top:0!important;border-right:1px solid var(--line)!important;overflow-y:auto;
            padding:max(8px, env(safe-area-inset-top)) 12px calc(8px + env(safe-area-inset-bottom)) max(12px, env(safe-area-inset-left))!important}
          html.mmPhone.mmFull .pl-l{flex-direction:column!important;text-align:center!important;padding-right:0}
          html.mmPhone.mmFull .pl-l{padding-right:0!important}
          html.mmPhone.mmFull .pl-l .mini{width:min(26vh,110px)!important;height:min(26vh,110px)!important;border-radius:10px!important}
          html.mmPhone.mmFull .pl-l > div:last-child{width:100%!important}
          html.mmPhone.mmFull .pl-r{flex-wrap:wrap!important;justify-content:center!important}
          html.mmPhone.mmFull .ctrls{gap:6px!important}
          html.mmPhone.mmFull .ctrls button{width:40px!important;height:40px!important}
          html.mmPhone.mmFull .ctrls .play{width:50px!important;height:50px!important}
          html.mmPhone.mmFull #bExp{top:6px}
        }

        /* 폰 리모컨(아이폰 사파리 등): 화면 높이가 주소창에 따라 바뀌어도 재생 바가 늘 아래에 보이게 */
        html.mmPhone body.remote .app{position:fixed!important;inset:0!important;height:auto!important}
        html.mmPhone body.remote{overflow:hidden}
      `;
      document.head.appendChild(st);
    } catch (e) { }
    // 작은 재생 바 ↔ 펼친 재생 바
    try {
      if (localStorage.getItem('mmFull') === '1') document.documentElement.classList.add('mmFull');
      const ft = document.querySelector('footer');
      const bx = document.createElement('button'); bx.id = 'bExp'; bx.title = '재생 조작 펼치기/접기';
      bx.innerHTML = '<svg viewBox="0 0 24 24"><path d="M7.4 15.4 12 10.8l4.6 4.6L18 14l-6-6-6 6z"/></svg>';
      bx.onclick = (e) => { e.stopPropagation(); const on = document.documentElement.classList.toggle('mmFull'); try { localStorage.setItem('mmFull', on ? '1' : '0'); } catch (er) { } window.dispatchEvent(new Event('resize')); };
      // 가사 버튼: 한 단 화면(폰·태블릿 세로)에는 가사 칸이 없어서, 아래 재생 바에 바로 보이게
      const bl = document.createElement('button'); bl.id = 'bLyr'; bl.title = '가사 보기';
      bl.innerHTML = '<svg viewBox="0 0 24 24"><path d="M20 2H4c-1.1 0-2 .9-2 2v18l4-4h14c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm0 14H5.17L4 17.17V4h16v12zM6 6h12v2H6zm0 3h12v2H6zm0 3h8v2H6z"/></svg><span>가사</span>';
      bl.onclick = (e) => { e.stopPropagation(); try { bigLyrics(!document.getElementById('lyrBig').classList.contains('on')); } catch (er) { } }; // 한 번 더 누르면 닫기
      ft.appendChild(bl);
      ft.appendChild(bx);
    } catch (e) { }
    // 가사를 크게 볼 때도 재생 바는 그대로 보이고 조작되게 (가사 화면이 재생 바를 덮지 않음)
    try {
      const fitLyr = () => {
        const big = document.getElementById('lyrBig'), ft = document.querySelector('footer');
        if (!big || !ft || !big.classList.contains('on')) return;
        big.style.left = ''; big.style.bottom = '';
        const r = ft.getBoundingClientRect();
        if (r.height && r.top > innerHeight * 0.45) big.style.bottom = Math.max(0, innerHeight - r.top) + 'px';   // 재생 바가 아래에 있을 때
        else if (r.width && r.right < innerWidth * 0.6) big.style.left = r.right + 'px';                        // 폰 가로 펼침: 재생 바가 왼쪽에
      };
      const _bl = bigLyrics;
      bigLyrics = function (on) { const r = _bl.apply(this, arguments); document.documentElement.classList.toggle('lyrOpen', !!on); if (on) { fitLyr(); requestAnimationFrame(fitLyr); } return r; };
      window.addEventListener('resize', () => requestAnimationFrame(fitLyr));
      new ResizeObserver(() => fitLyr()).observe(document.querySelector('footer'));
    } catch (e) { }
    // 아래 '지금 재생' 부분을 누르면 가사를 크게 (폰 세로 화면에는 가사 칸이 없음)
    const pl = document.querySelector('.pl-l');
    if (pl) { pl.title = '눌러서 가사 크게 보기'; pl.onclick = () => { try { bigLyrics(true); } catch (e) { } }; }


  });
})();

// ---------- 안드로이드 폰·태블릿: 곡 줄은 한 번 누르면 고르기, 한 번 더 누르면 재생 ----------
// (TV 모드는 리모컨 확인 키로 재생, 아이폰은 그대로)
(() => {
  if (!window.MMAndroid || window.MMNative || window.MMiOS) return;
  const tvOn = () => !!(window.TVNav && TVNav.on);
  const st = document.createElement('style');
  st.textContent = `
    html.android #ol li{position:relative}
    html.android #ol li.pick{background:var(--panel2);box-shadow:inset 3px 0 0 var(--accent)}
    html.android #ol li.pick .ac,html.android #ol li.pick .mo{display:flex !important;opacity:1 !important;position:absolute;top:50%;width:36px;height:36px;margin-top:-18px;border-radius:50%;background:#2a2f3b;color:#fff;z-index:2}
    html.android #ol li.pick .ac{right:8px}
    html.android #ol li.pick .mo{right:50px}`;
  document.head.appendChild(st);
  let picked = null, pickT = null, hinted = false;
  const unpick = () => { if (picked) picked.classList.remove('pick'); picked = null; clearTimeout(pickT); };
  document.addEventListener('click', (e) => {
    if (tvOn()) return;
    if (typeof menuSwallow !== 'undefined' && menuSwallow && performance.now() - menuSwallow < 700) return; // 메뉴 밖을 눌러 메뉴만 닫은 것 (곡은 고르지 않음)
    const li = e.target.closest && e.target.closest('#ol li');
    if (!li) { if (!e.target.closest || !e.target.closest('#pmenu')) unpick(); return; }
    // 줄 안의 버튼·링크(담기·⋯·가수 이름·고르기 번호)는 그대로
    const sub = e.target.closest('button, .lk, a');
    if (sub && li.contains(sub)) return;
    const r = e.target.closest('.r'); if (r && r.onclick) return;
    if (picked === li) { unpick(); return; } // 두 번째: 원래대로 재생
    e.stopPropagation(); e.preventDefault();
    unpick(); picked = li; li.classList.add('pick');
    pickT = setTimeout(unpick, 8000);
    if (!hinted) { hinted = true; try { toast('한 번 더 누르면 재생해요 · 오른쪽 ⋯ 메뉴, 담기'); } catch (x) { } }
  }, true);
  // 목록을 굴리면 고른 것 풀기 (다른 곡을 누를 때 헷갈리지 않게)
  document.addEventListener('scroll', (e) => { if (picked && e.target instanceof Node && e.target.contains && e.target.contains(picked) && !tvOn()) unpick(); }, true);
})();
