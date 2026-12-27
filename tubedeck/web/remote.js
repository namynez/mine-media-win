'use strict';
// ============ 폰으로 조작 (같은 와이파이의 폰·태블릿 → 이 PC의 TubeDeck) ============
// PC 쪽: 폰에서 온 명령(영상 열기·재생/일시정지·이동·볼륨)을 실행하고, 지금 상태를 폰에 알림
// 폰 쪽: 화면은 그대로 쓰되, 영상을 누르면 PC에서 열고 폰에는 리모컨을 보여 줌 (영상은 폰으로 오지 않음)

const REMOTE = !!window.__REMOTE;
const PLAY_VIEWS = { watch: 1, tv: 1, lv: 1, shorts: 1, deck: 1 };

// ---------------- PC 쪽 ----------------
const RC = {
  n: 0, t: 0, timer: null, busy: false,
  init() {
    if (REMOTE || location.hash.startsWith('#/miniwin')) return;
    this.badge();
    const es = new EventSource('/api/remote/pc');
    es.onmessage = (m) => {
      let d; try { d = JSON.parse(m.data); } catch (e) { return; }
      if (d.type === 'clients') { const was = this.n; this.n = d.n || 0; this.badge(); if (this.n && !was) this.push(true); }
      else if (d.type === 'cmd') this.run(d);
      else if (d.type === 'paired') this.paired(d);
    };
    // 작은 창(미니 창)에서 재생 중이면 그 창의 상태를 받아 폰에 전함
    if (MiniWin.bc) MiniWin.bc.addEventListener('message', (e) => {
      const m = e.data || {};
      if (m.type === 'rcState') { this.mini = m.st; this.miniAt = Date.now(); this.push(); }
      else if (m.type === 'rcGone') { this.mini = null; this.push(true); }
    });
    ['play', 'pause', 'volumechange', 'seeked', 'loadedmetadata', 'ended'].forEach(ev => document.addEventListener(ev, () => this.push(true), true));
    // 재생 화면을 떠나면 극장·전체 화면을 풂 (폰에서 다른 영상을 열 때는 그대로)
    window.addEventListener('hashchange', () => { if (!PLAY_VIEWS[parseHash().parts[0]]) this.view(''); setTimeout(() => this.push(true), 300); });
    document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && (document.body.classList.contains('rcFill') || (!window.TDPC && this.isFs()))) { this.view(''); } }, true); // PC 창은 Esc 를 창이 직접 (여기서 f11 을 또 보내면 다시 켜졌음, 12-26)
    window.addEventListener('resize', () => {
      clearTimeout(this.rsT);
      this.rsT = setTimeout(() => {
        // 사용자가 F11로 직접 전체 화면을 끈 경우
        if (this.fsOn && !matchMedia('(display-mode: fullscreen)').matches && !window.__tdWinFs && innerHeight < screen.height - 40) this.fsOn = false;
        this.push(true);
      }, 600);
    });
    setInterval(() => this.push(), 2000);
  },
  // 폰이 새로 연결됨: 연결 화면을 닫고, 설정에 따라 최소화(재생 중이면 작은 창으로) 또는 기본 화면으로
  paired(d) {
    toast('📱 ' + (d.name || '기기') + ' 연결됨');
    if (d.act === 'stay') return;
    const onSettings = parseHash().parts[0] === 'settings';
    if (d.act === 'home') { if (onSettings) go('#/home'); return; }
    if (onSettings) go('#/home');
    this.minimize();
  },
  // PC 창 내리기: 영상을 보는 중이면 항상 위 작은 창(PiP)으로 이어서 보여 주고 큰 창은 최소화
  minimize() {
    const a = this.active(), p = a && a.p;
    if (p && p.meta && p.meta.id && !p.v.paused && (a.kind === 'watch' || a.kind === 'tv' || a.kind === 'lv')) {
      const it = { id: p.meta.id, title: p.meta.title, thumb: p.meta.thumb, type: 'video' }, t = Math.floor(p.v.currentTime);
      if (a.kind !== 'watch') { p.stop(); go('#/home'); }
      MiniWin.open(it, t);
    }
    setTimeout(() => fetch('/api/remote/minimize', { method: 'POST' }).catch(() => { }), 900);
  },
  // PC 창이 전체 화면(F11)인지
  isFs() { if (window.TDAndroid) return !!this.fsOn; if (window.TDPC) return !!window.__tdWinFs; return matchMedia('(display-mode: fullscreen)').matches || !!this.fsOn; }, // PC 창(WebView2)은 창이 알려 줌
  // 보기 방식: '' 보통 · 'theater' 극장(영상이 창 가득) · 'fs' 전체 화면(창도 화면 가득)
  view(mode) {
    if (window.TDAndroid) { // TV·폰: 앱 창이 이미 화면 가득 → 전체 화면 = 영상이 화면 가득 (극장 모드 없음)
      this.fsOn = !!mode; document.body.classList.toggle('rcFill', !!mode);
      setTimeout(() => window.dispatchEvent(new Event('resize')), 60);
      setTimeout(() => this.push(true), 600);
      return;
    }
    document.body.classList.toggle('rcFill', !!mode);
    const fs = this.isFs();
    if ((mode === 'fs') !== fs) { this.fsOn = mode === 'fs'; fetch('/api/remote/f11', { method: 'POST' }).catch(() => { }); }
    setTimeout(() => window.dispatchEvent(new Event('resize')), 60);
    setTimeout(() => { const a = this.active(); if (a && a.p && a.p.ui) a.p.ui(); }, 300); // 마우스를 안 움직여도 잠시 뒤 포인터 숨김
    setTimeout(() => this.push(true), 1200);
  },
  // 오른쪽 위 리모컨 아이콘: 누르면 설정 › 폰으로 조작, 폰이 연결되면 초록 점
  icon() {
    let b = $('#rcBtn');
    if (!b) {
      b = h('<button class="ibtn" id="rcBtn" title="폰으로 조작 (리모컨 연결 설정)"><svg class="i" viewBox="0 0 24 24"><path d="%P%"/></svg><i class="rcDot"></i></button>'.replace('%P%', 'M15 9H9c-.55 0-1 .45-1 1v12c0 .55.45 1 1 1h6c.55 0 1-.45 1-1V10c0-.55-.45-1-1-1zm-3 6c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2zM7.05 6.05l1.41 1.41C9.37 6.56 10.62 6 12 6s2.63.56 3.54 1.46l1.41-1.41C15.68 4.78 13.93 4 12 4s-3.68.78-4.95 2.05zM12 0C8.96 0 6.21 1.23 4.22 3.22l1.41 1.41C7.26 3.01 9.51 2 12 2s4.74 1.01 6.36 2.64l1.41-1.41C17.79 1.23 15.04 0 12 0z'));
      b.onclick = () => go('#/settings?sec=remote');
      const bell = $('#bellBtn'); bell ? bell.before(b) : $('#topRight').prepend(b);
    }
    return b;
  },
  badge() {
    const b = this.icon(); b.classList.toggle('on', !!this.n);
    b.title = this.n ? '폰으로 조작: ' + this.n + '대 연결됨 (눌러서 연결 설정)' : '폰으로 조작 (리모컨 연결 설정)';
  },
  active() {
    const n = parseHash().parts[0];
    if (n === 'tv' && TV.cur && TV.player) return { p: TV.player, kind: 'tv', next: () => TV.step(1), prev: () => TV.step(-1) };
    if (n === 'lv' && LV.cur && LV.player) return { p: LV.player, kind: 'lv', next: () => LV.step(1), prev: () => LV.step(-1) };
    if (n === 'shorts' && Shorts.player) return { p: Shorts.player, kind: 'shorts', next: () => Shorts.go(1), prev: () => Shorts.go(-1) };
    if (n === 'deck') return { p: null, kind: 'deck' };
    const mini = this.mini && Date.now() - this.miniAt < 4000 && !(Watch.player && Watch.cur && Watch.docked);
    if (mini && !(Watch.player && Watch.cur && n === 'watch')) return { p: null, kind: 'mini' };
    if (Watch.player && Watch.player.meta && Watch.cur && (n === 'watch' || Watch.docked)) {
      return { p: Watch.player, kind: 'watch', next: () => Watch.next(true), prev: () => { const p = Watch.player; if (p.v.currentTime > 5) p.seek(0); else Watch.prev(); } }; // PC의 ⏮ 와 같게: 5초 넘게 봤으면 처음으로, 아니면 이전 영상(본 순서·재생목록)
    }
    return null;
  },
  async push(force) {
    if (!this.n) return;
    const now = Date.now();
    if (!force && now - this.t < 900) return;
    if (this.busy) { clearTimeout(this.timer); this.timer = setTimeout(() => this.push(true), 200); return; }
    this.busy = true; this.t = now;
    try {
      const a = this.active(), p = a && a.p, v = p && p.v, m = Object.assign({}, (p && p.meta) || {});
      if (a && a.kind === 'mini') {
        const x = this.mini, id = String(x.id || '');
        const hs = id.startsWith('tv:') ? '#/tv/' + id.slice(3) : id.startsWith('lv:') ? '#/lv/' + id.slice(3) : '#/watch/' + id;
        await fetch('/api/remote/state', { method: 'POST', body: JSON.stringify({ type: 'state', dcount: Deck.count(), hash: hs, kind: 'mini', id, bm: bmActive(), title: x.title || '', channel: '작은 창에서 재생 중', thumb: x.thumb || '', t: x.t || 0, d: x.d || 0, playing: !!x.playing, vol: x.vol ?? 1, muted: !!x.muted, live: !!x.live, fill: false, docked: false }) });
        this.busy = false; return;
      }
      if (a && a.kind === 'tv' && TV.byId) { const c = TV.byId(TV.cur); if (c) { m.title = m.title || c.name; m.channel = '실시간 TV'; } }
      const id = m.id || '';
      // 멀티뷰: 칸마다 재생·소리 상태
      const deck = a && a.kind === 'deck' ? Deck.tiles.map((t, i) => {
        const tv = t.player && t.player.v;
        return { id: t.item.id, title: t.item.title || '', ch: t.item.channel || '', thumb: t.item.thumb || (t.item.id && !String(t.item.id).includes(':') ? 'https://i.ytimg.com/vi/' + t.item.id + '/mqdefault.jpg' : ''),
          playing: !!(tv && !tv.paused && !tv.ended), muted: !!(tv && tv.muted), big: Deck.spot === i };
      }) : null;
      await fetch('/api/remote/state', { method: 'POST', body: JSON.stringify({
        type: 'state', hash: location.hash, kind: a ? a.kind : null, id, bm: bmActive(), // 이 기기가 지금 브라우저 모드인지 (리모컨이 메뉴를 맞춤)
        title: a && a.kind === 'deck' ? '멀티뷰' : (m.title || ''), channel: m.channel || '',
        thumb: m.thumb || (id && !String(id).includes(':') ? 'https://i.ytimg.com/vi/' + id + '/hqdefault.jpg' : (LV.isLV(id) ? LV.thumb(id) : '')),
        t: v ? v.currentTime : 0, d: p ? (p.duration() || 0) : 0, playing: !!(v && !v.paused && !v.ended),
        vol: v ? v.volume : (S.volume ?? 0.8), muted: !!(v && v.muted), live: !!(p && p.info && p.info.live),
        fill: document.body.classList.contains('rcFill'), fs: this.isFs(), docked: !!Watch.docked,
        lat: p && p.info && p.info.live && p.duration() ? +(p.duration() - v.currentTime).toFixed(1) : 0,
        ledge: !!(p && p.info && p.info.live && p.$('.liveBadge').classList.contains('edge')),
        dind: Deck.showInd !== false,
        deck, daudio: deck ? Deck.audio : '', dplaying: deck ? deck.some(x => x.playing) : false,
        dcount: Deck.count(), dfill: deck ? !!Deck.fill : false, dlayout: deck ? String(Deck.layout) : '', dlid: deck ? Deck.layoutId() : '', dchoices: deck ? ['auto', ...layoutChoices(Deck.tiles.length)] : null,
      }) });
    } catch (e) { }
    this.busy = false;
  },
  // 멀티뷰 조작 (폰에서): 칸 재생/멈춤 · 이 칸 소리 · 크게 보기 · 빼기 · 모두 재생/멈춤 · 소리 방식 · 넣기
  deck(d) {
    const i = +d.i, t = Deck.tiles[i], pl = t && t.player;
    switch (d.a) {
      case 'play': Deck.tiles.forEach(x => x.player && x.player.play()); break;
      case 'pause': Deck.tiles.forEach(x => x.player && x.player.pause()); break;
      case 'crop': Deck.fill = !!d.on; Deck.save(); Deck.render(); break;
      case 'clear': Deck.clear(); toast('📱 멀티뷰를 비웠습니다'); break;
      case 'all': {
        const on = Deck.tiles.some(x => x.player && x.player.v && !x.player.v.paused);
        Deck.tiles.forEach(x => x.player && (on ? x.player.pause() : x.player.play()));
        break;
      }
      case 'tog': if (pl) pl.toggle(); break;
      case 'snd': if (t) Deck.soundBtn(i); break; // 소리 나는 칸이면 끄기(모두 꺼짐), 아니면 이 칸으로
      case 'big': if (t) Deck.toggleSpot(i); break;
      case 'del': if (t) Deck.remove(i); break;
      case 'mix': Deck.setAudio(d.m || (d.on ? 'mix' : 'focus')); break;
      case 'ind': Deck.showInd = !!d.on; Deck.applyInd(); Deck.save(); break;
      case 'lay': Deck.setLayout(String(d.l)); break;
      case 'mv': if (t) Deck.swap(i, i + (+d.d || 0)); break;
      case 'add': if (d.item && d.item.id) Deck.add(d.item, true).then((r) => { if (r === 'added') toast('📱 멀티뷰에 넣었습니다 (' + Deck.count() + '/' + Deck.max + ')'); else if (r === 'dup') toast('📱 이미 멀티뷰에 있는 영상입니다'); else if (r === 'full') toast('📱 멀티뷰가 가득 찼습니다'); }); break;
    }
    setTimeout(() => this.push(true), 300);
  },
  run(d) {
    if (d.c === 'pcmin') { this.minimize(); setTimeout(() => this.push(true), 1500); return; }
    if (d.c === 'pcrestore') {   // 작은 창이 있으면 그 영상을 큰 창에서 이어서
      if (MiniWin.bc && (this.mini || (this.active() || {}).kind === 'mini')) { MiniWin.bc.postMessage({ type: 'rcBack' }); this.mini = null; }
      setTimeout(() => this.push(true), 1500);
      return;
    }
    const a = this.active(), p = a && a.p;
    if (a && a.kind === 'mini' && d.c !== 'open') {   // 작은 창의 플레이어로 전달
      if (MiniWin.bc) MiniWin.bc.postMessage({ type: 'rcCmd', c: d.c, t: d.t, sec: d.sec, v: d.v });
      setTimeout(() => this.push(true), 300);
      return;
    }
    if (d.c === 'open' && this.mini && MiniWin.bc) { MiniWin.bc.postMessage({ type: 'rcClose' }); this.mini = null; }
    switch (d.c) {
      case 'open':
        if (typeof d.hash === 'string' && d.hash.startsWith('#/')) {
          if (Array.isArray(d.lvctx) && d.lvctx.length) LV.ctx = d.lvctx;
          window.focus(); go(d.hash);
        }
        break;
      case 'toggle': if (p) p.toggle(); else if (a && a.kind === 'deck') this.deck({ a: 'all' }); break;
      case 'dk': this.deck(d); break;
      case 'seek': if (p) p.seek(Math.max(0, +d.t || 0)); break;
      case 'live': if (p && p.info && p.info.live) p.liveJump(); break;
      case 'seekBy': if (p) p.seek(Math.max(0, Math.min((p.duration() || 1e9) - 1, p.v.currentTime + (+d.sec || 0)))); break;
      case 'vol': if (p) { p.v.muted = false; p.v.volume = Math.max(0, Math.min(1, +d.v || 0)); p.updVol && p.updVol(); if (p.mode === 'main') { S.volume = p.v.volume; saveSettingsLater({ volume: p.v.volume }); } } break;
      case 'mute': if (p) { p.v.muted = !p.v.muted; p.updVol && p.updVol(); } break;
      case 'next': if (a && a.next) a.next(); break;
      case 'prev': if (a && a.prev) a.prev(); break;
      case 'fill': this.view(d.on ? 'theater' : ''); break;
      case 'fs': this.view(d.on ? 'fs' : ''); break;
      case 'stop':
        this.view('');
        if (a && a.kind === 'watch' && Watch.docked) Watch.close();
        else if (a) go('#/home');
        break;
    }
    setTimeout(() => this.push(true), 200);
  },
};

// ---------------- 폰 쪽 ----------------
const R = { st: null, at: 0, sent: '', volAt: 0, volT: null, lost: 0, es: null };

if (REMOTE) {
  document.documentElement.classList.add('remote');
  R.cmd = async (c, d) => {
    try {
      const r = await fetch('/api/remote/cmd', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(Object.assign({ c }, d || {})) });
      if (r.status === 401) { location.reload(); return; }
      if (r.status === 202) toast('PC의 TubeDeck 창을 여는 중이에요…');
      else if (!r.ok) toast('PC에 보내지 못했어요');
    } catch (e) { toast('PC와 연결이 끊겼어요'); }
  };
  R.sv = { v: 0.5, muted: false }; R.sysOK = null;
  // 브라우저 모드는 조작하는 기기(PC·TV·폰)가 지금 실제로 쓰는지에 따라 → TubeDeck 모드 전용 기능(멀티뷰·녹화 등)을 리모컨에서도 숨김
  bmActive = () => !!(R.st && R.st.bm);
  // 볼륨 막대가 바꿀 대상: 'pc' = PC 전체(Windows) 볼륨, 'app' = 영상(TubeDeck) 볼륨 (폰에 기억)
  try { R.vt = localStorage.getItem('rcVolTarget') || 'pc'; } catch (e) { R.vt = 'pc'; }
  R.usePC = () => !window.__HOSTTV && (R.vt === 'pc' || R.panelName === 'deck') && R.sysOK !== false; // 멀티뷰는 PC 볼륨만 · TV에서 띄운 리모컨은 영상 볼륨만
  R.svGet = async () => {
    if (document.hidden) return;
    try { const r = await fetch('/api/remote/sysvol', { cache: 'no-store' }); const j = await r.json(); if (!r.ok) throw new Error(j.error); R.sv = j; R.sysOK = true; }
    catch (e) { R.sysOK = false; }
    if (R.st) R.paint();
  };
  R.svSet = async (b) => {
    try { const r = await fetch('/api/remote/sysvol', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) }); const j = await r.json(); if (!r.ok) throw new Error(j.error); R.sv = j; R.sysOK = true; return true; }
    catch (e) { R.sysOK = false; return false; }
  };
  R.now = () => { const st = R.st; if (!st) return 0; let t = st.t + (st.playing ? (performance.now() - R.at) / 1000 : 0); if (st.d > 0 && !st.live) t = Math.min(t, st.d); return Math.max(0, t); };

  // 폰에서는 영상을 받지 않음: 미리보기·다른 프로그램 연결 끄기
  Preview.start = () => { };
  remoteLoop = () => { };
  Notify.init = () => { };

  // 재생 화면으로 가면 PC에서 열고, 폰에는 리모컨
  const _route = route;
  route = async function (force) {
    const { parts, q, raw } = parseHash();
    const name = parts[0] || 'home';
    if (!PLAY_VIEWS[name] || (name === 'tv' && !parts[1])) { R.panelEl = null; return _route(force); }
    navBack = false;
    closeMenus(); hideSuggest();
    if (curView && curHash && curView.dataset.cache === '1') {
      viewCache.set(curHash, { el: curView, scroll: $('#main').scrollTop, at: Date.now() });
      if (viewCache.size > 10) viewCache.delete(viewCache.keys().next().value);
    }
    if (curView) curView.remove();
    curHash = raw;
    document.body.classList.remove('watching', 'deckOn', 'sideOpen');
    $('#main').classList.remove('deckMode');
    const v = h('<div class="view rcView"></div>'); v.dataset.cache = '0';
    curView = v; $('#main').appendChild(v); $('#main').scrollTop = 0;
    const pcHash = R.st && R.st.hash ? R.st.hash.slice(1) : '';
    // 이 기록(뒤로/앞으로)에서 이미 PC로 보낸 화면이면 다시 보내지 않음
    const seen = history.state && history.state.rc === raw;
    if (!seen && raw !== R.sent && raw !== pcHash) {
      R.sent = raw;
      const d = { hash: '#' + raw };
      if (name === 'lv' && Array.isArray(LV.ctx)) d.lvctx = LV.ctx;
      R.cmd('open', d);
    }
    try { history.replaceState(Object.assign({}, history.state || {}, { rc: raw }), ''); } catch (e) { }
    R.panel(v, name, parts, q);
  };

  R.panel = (v, name, parts, q) => {
    const id = name === 'watch' ? parts[1] : name === 'tv' ? 'tv:' + parts[1] : name === 'lv' ? 'lv:' + parts[1] : parts[1] || '';
    const meta = Object.assign({}, META.get(id) || {});
    v.innerHTML = `<div class="rcp">
      <div class="rcHint">${ic('tv', 'sm')}<span>PC에서 재생 중 · 이 화면은 리모컨이에요</span></div>
      <div class="rcArt"><img alt=""><div class="rcLive" style="display:none">● 실시간</div></div>
      <div class="rcT"><b></b><span></span></div>
      <div class="rcSeek"><span class="tc">0:00</span><input type="range" min="0" max="1000" value="0" class="rcPos"><span class="td">0:00</span></div>
      <div class="rcBtns">
        <button class="rb prev" title="이전">${ic('prev')}</button>
        <button class="rb back" title="10초 뒤로">−10</button>
        <button class="rb play big" title="재생/일시정지">${ic('play')}</button>
        <button class="rb fwd" title="10초 앞으로">+10</button>
        <button class="rb next" title="다음">${ic('next')}</button>
      </div>
      <div class="vSeg"><button data-t="pc">PC 볼륨</button><button data-t="app">영상 볼륨</button></div>
      <div class="rcVol"><button class="rb mute" title="소리 끄기/켜기">${ic('volHigh')}</button><input type="range" min="0" max="100" value="50" class="rcV" title="PC 볼륨 (Windows 소리 크기)"><span class="vl">PC 볼륨</span></div>
      <div class="rcMore"><button class="btn fill">${ic('theater', 'sm')}<span>극장 모드</span></button><button class="btn fs">${ic('fullscreen', 'sm')}<span>전체 화면</span></button><button class="btn stop">${ic('close', 'sm')}멈추고 닫기</button></div>
      <div class="rcRel"></div></div>`;
    const $$v = (s) => v.querySelector(s);
    $$v('.rcT b').textContent = meta.title || (name === 'deck' ? '멀티뷰' : '불러오는 중…');
    $$v('.rcT span').textContent = meta.channel || '';
    const img = $$v('.rcArt img');
    const th = meta.thumb || (name === 'watch' || name === 'shorts' ? 'https://i.ytimg.com/vi/' + id + '/hqdefault.jpg' : name === 'lv' ? LV.thumb(id) : '');
    if (th) img.src = th; else img.style.visibility = 'hidden';
    $$v('.play').onclick = () => { if (!R.st) { R.sent = curHash; R.cmd('open', { hash: '#' + curHash }); return; } R.cmd('toggle'); if (R.st) { R.st.playing = !R.st.playing; R.st.t = R.now(); R.at = performance.now(); R.paint(); } };
    $$v('.prev').onclick = () => R.cmd('prev');
    $$v('.next').onclick = () => R.cmd('next');
    $$v('.back').onclick = () => R.cmd('seekBy', { sec: -10 });
    $$v('.fwd').onclick = () => R.cmd('seekBy', { sec: 10 });
    $$v('.mute').onclick = async () => { if (!R.usePC() || !(await R.svSet({ Toggle: true }))) return R.cmd('mute'); R.volAt = 0; R.paint(); toast(R.sv.muted ? 'PC 소리 끔' : 'PC 소리 켬'); };
    v.querySelectorAll('.vSeg button').forEach(b => b.onclick = () => {
      R.vt = b.dataset.t; try { localStorage.setItem('rcVolTarget', R.vt); } catch (e) { }
      R.volAt = 0; R.paint();
    });
    $$v('.stop').onclick = () => { R.cmd('stop'); R.sent = ''; history.length > 1 ? history.back() : go('#/home'); };
    $$v('.fill').onclick = () => R.cmd('fill', { on: !(R.st && R.st.fill && !R.st.fs) });
    $$v('.fs').onclick = () => R.cmd('fs', { on: !(R.st && R.st.fs) });
    // 실시간 방송: 표시를 누르면 PC에서 바로 따라잡기
    $$v('.rcLive').onclick = () => R.cmd('live');
    $$v('.tc').addEventListener('click', () => { if (R.st && R.st.live && !R.st.ledge) R.cmd('live'); });
    const pos = $$v('.rcPos');
    pos.oninput = () => { R.seeking = performance.now(); const d = R.st && R.st.d; if (d) $$v('.tc').textContent = fmtTime(pos.value / 1000 * d); };
    pos.onchange = () => { const d = R.st && R.st.d; if (d) { const t = pos.value / 1000 * d; R.cmd('seek', { t }); R.st.t = t; R.at = performance.now(); } R.seeking = 0; };
    const vol = $$v('.rcV');
    vol.oninput = () => {
      R.volAt = performance.now(); clearTimeout(R.volT);
      const x = +vol.value;
      R.volT = setTimeout(async () => { if (R.usePC() && await R.svSet({ V: x / 100 })) $$v('.vl').textContent = x + '%'; else { R.cmd('vol', { v: x / 100 }); $$v('.vl').textContent = x + '%'; } }, 120);
    };
    if (name === 'deck') {
      v.querySelector('.rcSeek').style.display = 'none'; v.querySelector('.rcBtns').style.display = 'none'; v.querySelector('.rcArt').style.display = 'none';
      $$v('.rcT span').textContent = '';
      const dk = h(`<div class="rcDeck"><div class="dkTop"><button class="btn dPlay">${ic('play', 'sm')}<span>모두 재생</span></button><button class="btn dPause">${ic('pause', 'sm')}<span>모두 멈춤</span></button>
        <div class="dSeg"><button data-m="focus">${ic('volHigh', 'sm')}한 화면만</button><button data-m="mix">${ic('mix', 'sm')}모두</button><button data-m="off">${ic('volOff', 'sm')}모두 꺼짐</button></div><button class="btn dInd" title="PC 멀티뷰에서 소리 나는 칸의 빨간 🔊 소리 표시">${ic('volHigh', 'sm')}<span>소리 표시</span></button></div>
        <div class="dkTop dkView"><button class="btn dWin">${ic('theater', 'sm')}<span>창 가득</span></button><button class="btn dFs">${ic('fullscreen', 'sm')}<span>전체 화면</span></button><button class="btn dCrop">${ic('spot', 'sm')}<span>꽉 채우기</span></button></div>
        <div class="dLay"><span>화면 배치</span><div class="dLayB"></div></div>
        <div class="dList"></div><button class="btn dClr">${ic('trash', 'sm')}<span>멀티뷰 비우기</span></button><div class="dEmpty">멀티뷰가 비어 있어요. 영상의 ⋮ 메뉴에서 [멀티뷰에 추가]를 누르면 PC 멀티뷰에 들어가요.</div></div>`);
      v.querySelector('.rcT').after(dk);
      v.querySelector('.vSeg').style.display = 'none';
      dk.querySelector('.dClr').onclick = () => confirmBox('멀티뷰를 비울까요?', 'PC 멀티뷰의 모든 칸의 영상을 닫습니다.', '비우기', () => R.cmd('dk', { a: 'clear' }));
      dk.querySelector('.dPlay').onclick = () => R.cmd('dk', { a: 'play' });
      dk.querySelector('.dPause').onclick = () => R.cmd('dk', { a: 'pause' });
      // 창 가득 = 메뉴·멀티뷰 막대를 숨기고 영상들만 / 전체 화면 = 창까지 화면 가득(F11) / 꽉 채우기 = 칸을 빈틈없이(가장자리 조금 잘림)
      dk.querySelector('.dWin').onclick = () => R.cmd('fill', { on: !(R.st && R.st.fill && !R.st.fs) });
      dk.querySelector('.dFs').onclick = () => R.cmd('fs', { on: !(R.st && R.st.fs) });
      dk.querySelector('.dCrop').onclick = () => R.cmd('dk', { a: 'crop', on: !(R.st && R.st.dfill) });
      v.querySelector('.rcMore .fill').style.display = 'none'; v.querySelector('.rcMore .fs').style.display = 'none';
      dk.querySelectorAll('.dSeg button').forEach(b => b.onclick = () => R.cmd('dk', { a: 'mix', m: b.dataset.m }));
      dk.querySelector('.dInd').onclick = () => R.cmd('dk', { a: 'ind', on: !(R.st && R.st.dind !== false) });
      dk.querySelector('.dLayB').onclick = (e) => { const b = e.target.closest('button[data-l]'); if (b) R.cmd('dk', { a: 'lay', l: b.dataset.l }); };
      dk.querySelector('.dList').onclick = (e) => {
        const b = e.target.closest('button[data-a]'); if (!b) return;
        const i = +b.closest('.dRow').dataset.i;
        if (b.dataset.a === 'del') { b.closest('.dRow').style.opacity = '.4'; }
        if (b.dataset.a === 'up' || b.dataset.a === 'down') return R.cmd('dk', { a: 'mv', i, d: b.dataset.a === 'up' ? -1 : 1 });
        R.cmd('dk', { a: b.dataset.a, i });
      };
    }
    if (name === 'tv') { $$v('.prev').title = '이전 채널'; $$v('.next').title = '다음 채널'; }
    R.panelEl = v; R.panelName = name; R.panelId = id;
    R.paint();
    // 관련 영상 (유튜브 영상일 때): 눌러서 PC에서 바로 다음으로
    if (name === 'watch' && id) {
      API.get('/api/watch?id=' + encodeURIComponent(id)).then(w => {
        if (R.panelEl !== v) return;
        if (w.title) { $$v('.rcT b').textContent = w.title; $$v('.rcT span').textContent = w.channel || ''; }
        const box = $$v('.rcRel'); box.innerHTML = '<h3>다음 동영상</h3>';
        (w.related || []).filter(i => i.type === 'video' && allowed(i)).slice(0, 30).forEach(it => box.appendChild(compactRow(it)));
      }).catch(() => { });
    }
  };

  // 멀티뷰 칸 목록 그리기 (바뀐 게 있을 때만)
  R.paintDeck = (v, st) => {
    const dk = v.querySelector('.rcDeck'); if (!dk) return;
    const list = Array.isArray(st.deck) ? st.deck : [];
    v.querySelector('.rcT b').textContent = '멀티뷰 · ' + list.length + '개';
    const th = !!(st.fill && !st.fs), fs = !!st.fs;
    dk.querySelector('.dWin').classList.toggle('on', th); dk.querySelector('.dWin span').textContent = th ? '창 가득 끄기' : '창 가득';
    dk.querySelector('.dFs').classList.toggle('on', fs); dk.querySelector('.dFs span').textContent = fs ? '전체 화면 끄기' : '전체 화면';
    dk.querySelector('.dCrop').classList.toggle('on', !!st.dfill);
    dk.querySelector('.dPlay').classList.toggle('on', list.length > 0 && list.every(x => x.playing));
    dk.querySelector('.dPause').classList.toggle('on', list.length > 0 && !list.some(x => x.playing));
    dk.querySelector('.dInd').classList.toggle('on', st.dind !== false);
    const key = JSON.stringify([list, st.daudio, st.dlayout, st.dlid, st.dchoices]);
    if (dk.dataset.k === key) return; dk.dataset.k = key;
    dk.querySelector('.dEmpty').style.display = list.length ? 'none' : '';
    dk.querySelectorAll('.dkTop, .dClr').forEach(x => x.style.display = list.length ? '' : 'none');
    dk.querySelectorAll('.dSeg button').forEach(b => b.classList.toggle('on', b.dataset.m === (st.daudio || 'focus')));
    const ch = Array.isArray(st.dchoices) ? st.dchoices : [];
    dk.querySelector('.dLay').style.display = list.length ? '' : 'none';
    dk.querySelector('.dLayB').innerHTML = ch.map(id => `<button data-l="${esc(id)}" class="${id === st.dlayout || (id === 'auto' && !ch.includes(st.dlayout)) ? 'on' : ''}" title="${id === 'auto' ? '자동' : esc((LAYOUTS[id] || {}).name || id)}">${id === 'auto' ? '자동' : layoutSvg(id)}</button>`).join('');
    dk.querySelector('.dList').innerHTML = list.map((x, i) => `<div class="dRow${x.big ? ' big' : ''}" data-i="${i}">
      <div class="dTh">${x.thumb ? `<img src="${esc(x.thumb)}" alt="">` : ''}<i>${i + 1}</i>${x.playing ? '' : '<s>일시정지</s>'}</div>
      <div class="dT"><b>${esc(x.title || '영상')}</b><span>${esc(x.ch || '')}</span></div>
      <div class="dMv"><button data-a="up" title="앞 자리로" ${i === 0 ? 'disabled' : ''}>▲</button><button data-a="down" title="뒷자리로" ${i === list.length - 1 ? 'disabled' : ''}>▼</button></div>
      <div class="dB"><button data-a="tog" title="재생/멈춤">${ic(x.playing ? 'pause' : 'play', 'sm')}</button>
        <button data-a="snd" class="${x.muted ? '' : 'on'}" title="${x.muted ? '이 화면 소리' : '소리 끄기'}">${ic(x.muted ? 'volOff' : 'volHigh', 'sm')}</button>
        <button data-a="big" class="${x.big ? 'on' : ''}" title="크게 보기">${ic('fullscreen', 'sm')}</button>
        <button data-a="del" title="멀티뷰에서 빼기">${ic('close', 'sm')}</button></div></div>`).join('');
  };
  // 멀티뷰 개수 표시(왼쪽 메뉴·위쪽 [멀티뷰] 버튼)는 폰이 아니라 PC의 멀티뷰를 따름
  R.dcount = null;
  Deck.count = () => R.dcount != null ? R.dcount : Deck.tiles.length;
  R.syncCount = (st) => {
    if (st && typeof st.dcount === 'number' && st.dcount !== R.dcount) { R.dcount = st.dcount; updateSideCounts(); }
  };
  // 폰에서 [멀티뷰에 추가]: PC의 멀티뷰에 넣음
  Deck.add = (item) => {
    if (!item || !item.id) return;
    if (item.type === 'channel' || item.type === 'playlist') { toast('영상만 멀티뷰에 넣을 수 있습니다'); return; }
    R.cmd('dk', { a: 'add', item: plainItem(item) });
    toast('PC 멀티뷰에 넣었어요', { action: '멀티뷰 보기', onAction: () => go('#/deck') });
  };

  // 화면 아래 '지금 PC에서' 막대 (다른 화면을 보고 있을 때)
  R.bar = h(`<div id="rcBar"><img alt=""><div class="t"><b></b><span></span></div><button class="rb play">${ic('play')}</button></div>`);
  R.bar.querySelector('.play').onclick = (e) => { e.stopPropagation(); R.cmd('toggle'); if (R.st) { R.st.playing = !R.st.playing; R.at = performance.now(); R.paint(); } };
  R.bar.onclick = () => { if (R.st && R.st.hash) { R.sent = R.st.hash.slice(1); go(R.st.hash); } };

  R.paint = () => {
    const st = R.st, v = R.panelEl;
    const onPanel = !!(v && v.isConnected);
    document.body.appendChild(R.bar);
    R.bar.classList.toggle('on', !!(st && st.kind && !onPanel));
    if (st && st.kind) {
      R.bar.querySelector('b').textContent = st.title || '';
      R.bar.querySelector('span').textContent = (st.playing ? 'PC에서 재생 중' : 'PC에서 일시정지') + (st.channel ? ' · ' + st.channel : '');
      const bi = R.bar.querySelector('img'); if (st.thumb && bi.getAttribute('src') !== st.thumb) bi.src = st.thumb;
      R.bar.querySelector('.play').innerHTML = ic(st.playing ? 'pause' : 'play');
    }
    if (!onPanel || !st) return;
    const $$v = (s) => v.querySelector(s);
    const same = st.hash && st.hash.slice(1) === curHash;
    if (same) {
      if (st.title) $$v('.rcT b').textContent = st.title;
      if (st.channel && R.panelName !== 'deck') $$v('.rcT span').textContent = st.channel;
      const img = $$v('.rcArt img'); if (st.thumb && img.getAttribute('src') !== st.thumb) { img.src = st.thumb; img.style.visibility = ''; }
    }
    const lb = $$v('.rcLive'); lb.style.display = same && st.live ? '' : 'none';
    if (same && st.live) { lb.textContent = st.ledge ? '● 실시간' : '● −' + Math.round(st.lat || 0) + '초'; lb.classList.toggle('behind', !st.ledge); }
    $$v('.play').innerHTML = ic(same && st.playing ? 'pause' : 'play');
    // 볼륨: PC(Windows) 전체 볼륨을 보여 줌 (안 되면 플레이어 볼륨)
    const useSys = R.usePC(), vv = useSys ? R.sv.v : st.vol, mm = useSys ? R.sv.muted : st.muted;
    $$v('.mute').innerHTML = ic(mm || vv === 0 ? 'volOff' : 'volHigh');
    $$v('.vl').textContent = Math.round((mm ? 0 : vv) * 100) + '%';
    v.querySelectorAll('.vSeg button').forEach(b => { b.classList.toggle('on', b.dataset.t === (useSys ? 'pc' : 'app')); b.disabled = b.dataset.t === 'pc' && R.sysOK === false; });
    const th = !!(st.fill && !st.fs), fs = !!st.fs;
    $$v('.fill span').textContent = th ? '극장 모드 끄기' : '극장 모드'; $$v('.fill').classList.toggle('on', th);
    $$v('.fs span').textContent = fs ? '전체 화면 끄기' : '전체 화면'; $$v('.fs').classList.toggle('on', fs);
    $$v('.fill').style.display = $$v('.fs').style.display = st.kind === 'mini' || st.kind === 'deck' ? 'none' : '';
    if (window.__HOSTTV) { $$v('.fill').style.display = 'none'; const vs = $$v('.vSeg'); if (vs) vs.style.display = 'none'; const dw = v.querySelector('.dWin'); if (dw) dw.style.display = 'none'; } // TV: 극장 모드·PC 볼륨 없음
    if (performance.now() - R.volAt > 1500) $$v('.rcV').value = Math.round((mm ? 0 : vv) * 100);
    if (R.panelName === 'deck') R.paintDeck(v, st);
    R.tick();
  };
  R.tick = () => {
    const st = R.st, v = R.panelEl;
    if (!st || !v || !v.isConnected) return;
    const $$v = (s) => v.querySelector(s);
    const same = st.hash && st.hash.slice(1) === curHash;
    const t = same ? R.now() : 0, d = same ? st.d : 0;
    if (st.live && same) { $$v('.tc').textContent = st.ledge ? '● 실시간' : '● ' + Math.round(st.lat || 0) + '초 늦음 · 눌러서 따라잡기'; $$v('.td').textContent = ''; $$v('.rcPos').disabled = true; return; }
    $$v('.rcPos').disabled = !d;
    if (!R.seeking || performance.now() - R.seeking > 4000) {
      $$v('.tc').textContent = fmtTime(t);
      if (d > 0) $$v('.rcPos').value = Math.round(t / d * 1000);
    }
    $$v('.td').textContent = d > 0 ? fmtTime(d) : '';
  };
  R.start = () => {
    const es = R.es = new EventSource('/api/remote/events');
    es.onmessage = (m) => {
      let d; try { d = JSON.parse(m.data); } catch (e) { return; }
      if (d.type === 'state') {
        // PC에서 다른 영상으로 넘어가면(다음 영상·채널) 폰 리모컨도 따라감
        const prev = R.st;
        R.st = d; R.at = performance.now(); R.lost = 0; R.syncCount(d);
        if (!!d.bm !== !!(prev && prev.bm)) { bmSync(); viewCache.clear(); renderSide(); } // 모드가 바뀜: 메뉴·왼쪽 목록 다시
        if (R.panelEl && R.panelEl.isConnected && d.kind && d.hash && prev && prev.hash !== d.hash && prev.hash && prev.hash.slice(1) === curHash) { R.sent = d.hash.slice(1); history.replaceState(null, '', d.hash); route(); return; }
        R.paint();
      } else if (d.type === 'hello' && !d.pc) toast('PC의 TubeDeck 창이 닫혀 있어요(리모컨 대기). 영상을 누르면 PC에서 열려요.');
      else if (d.type === 'pcgone') { const wasBm = !!(R.st && R.st.bm); R.st = null; R.sent = ''; if (wasBm) { bmSync(); viewCache.clear(); renderSide(); } R.paint(); toast('PC의 TubeDeck 창이 닫혔어요(리모컨 대기). 영상을 누르면 다시 열려요.'); }
    };
    es.onerror = () => {
      if (++R.lost >= 2) toast('PC와 연결이 끊겼어요 — 다시 연결하는 중…');
      fetch('/api/remote/queue', { cache: 'no-store' }).then(r => { if (r.status === 401) location.reload(); }).catch(() => { });
    };
    setInterval(R.tick, 500);
    R.svGet(); setInterval(R.svGet, 2500);
    document.addEventListener('visibilitychange', () => { if (!document.hidden && R.es && R.es.readyState === 2) R.start(); });
  };
  document.addEventListener('DOMContentLoaded', () => {
    // 폰: 메뉴 버튼은 왼쪽 메뉴를 펼치기/닫기
    setTimeout(() => { $('#menuBtn').onclick = (e) => { e.stopPropagation(); document.body.classList.toggle('sideOpen'); }; }, 0);
    const b = h('<div class="rcBadge phone" title="이 화면은 리모컨이에요. 영상은 PC에서 재생돼요.">📱 PC 리모컨</div>');
    $('#topRight').prepend(b);
    R.start();
    // 리모컨 바꾸기 버튼 하나: 누르면 다른 리모컨(PC 조작·음악)과 PC 창 내리기·원래대로 목록
    const SW = { list: [], down: false };
    const at = $('#bellBtn');
    const btn = h(`<button class="ibtn rcSw" title="다른 리모컨으로 · PC 창 내리기/원래대로"><svg class="i" viewBox="0 0 24 24"><path d="M7 7h11l-3-3 1.4-1.4L21.8 8l-5.4 5.4L15 12l3-3H7zm10 10H6l3 3-1.4 1.4L2.2 16l5.4-5.4L9 12l-3 3h11z"/></svg></button>`);
    if (at) at.parentNode.insertBefore(btn, at);
    const menu = h('<div class="rcSwMenu"></div>'); document.body.appendChild(menu);
    const NAMES = { pc: '🖱 PC 조작 (마우스·키보드)', music: '♪ 음악', tubedeck: '▶ TubeDeck' };
    const render = () => {
      const others = SW.list.filter(p => !p.me);
      menu.innerHTML = '<div class="h">다른 리모컨</div>' + (others.length ? others.map(p => `<a href="/api/remote/go?to=${p.port}">${NAMES[p.id] || esc(p.name)}</a>`).join('') : '<div class="e">PC에 설치된 다른 리모컨이 없어요</div>')
        + '<div class="h">PC 창</div>' + `<button data-a="${SW.down ? 'restore' : 'min'}">${SW.down ? '⤒ 원래대로 (큰 창)' : '⤓ 내리기 (영상 중이면 작은 창으로)'}</button>`;
      const b2 = menu.querySelector('button');
      b2.onclick = (e) => {
        e.stopPropagation(); const act = b2.dataset.a; menu.classList.remove('on');
        fetch('/api/remote/pcwin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Act: act }) })
          .then(r => r.json()).then(j => { SW.down = !!j.min; toast(act === 'min' ? 'PC 창을 내렸어요' : 'PC 창을 원래대로 열었어요'); }).catch(() => { });
      };
    };
    const refresh = () => Promise.all([
      fetch('/api/remote/peers', { cache: 'no-store' }).then(r => r.ok ? r.json() : []).catch(() => []),
      fetch('/api/remote/pcwin', { cache: 'no-store' }).then(r => r.json()).catch(() => ({})),
    ]).then(([l, w]) => { SW.list = Array.isArray(l) ? l : []; SW.down = !!w.min; if (menu.classList.contains('on')) render(); });
    btn.onclick = (e) => {
      e.stopPropagation();
      if (menu.classList.contains('on')) { menu.classList.remove('on'); return; }
      render(); const r = btn.getBoundingClientRect();
      menu.style.top = (r.bottom + 6) + 'px'; menu.style.right = Math.max(8, innerWidth - r.right) + 'px';
      menu.classList.add('on'); refresh();
    };
    document.addEventListener('click', (e) => { if (!menu.contains(e.target)) menu.classList.remove('on'); });
    refresh(); setInterval(() => { if (document.visibilityState === 'visible') refresh(); }, 10000);
  });
}

// ---------------- 설정 › 폰으로 조작 (PC) ----------------
const RCUI = {
  async mount(v) {
    if (REMOTE) return;
    const card = h('<div class="setCard rcCard"><h2>폰으로 조작 (같은 와이파이)</h2><div class="rcBody">불러오는 중…</div></div>');
    const first = v.querySelector('.setCard:nth-of-type(2)');
    if (first) v.insertBefore(card, first); else v.appendChild(card);
    this.card = card;
    try { this.render(await API.get('/api/remote/info')); } catch (e) { card.querySelector('.rcBody').textContent = e.message; }
    if (/[?&]sec=remote/.test(location.hash)) { card.scrollIntoView({ block: 'start' }); card.classList.add('flash'); }
  },
  render(d, pair) {
    clearInterval(this.timer); clearInterval(this.poll);
    const box = this.card && this.card.querySelector('.rcBody'); if (!box || !box.isConnected) return;
    const ago = (t) => { const s = (Date.now() - t) / 1000; return s < 120 ? '방금' : s < 3600 ? Math.round(s / 60) + '분 전' : s < 86400 ? Math.round(s / 3600) + '시간 전' : Math.round(s / 86400) + '일 전'; };
    const warn = [];
    if (d.error) warn.push(esc(d.error));
    if (d.on && d.publicNet && d.publicNet.length) warn.push('이 PC의 네트워크(' + esc(d.publicNet.join(', ')) + ')가 <b>공용 네트워크</b>로 되어 있어 폰에서 접속이 막힐 수 있어요. Windows 설정 › 네트워크 및 인터넷 › 와이파이(또는 이더넷) › 연결된 네트워크 속성에서 <b>개인 네트워크</b>로 바꿔 주세요.');
    if (d.on && !(d.ips || []).length) warn.push('집 안 네트워크 주소를 찾지 못했어요. PC가 공유기(와이파이)에 연결돼 있는지 확인해 주세요.');
    const sw = (on, cls) => `<div class="tog2${on ? ' on' : ''} ${cls}"><div class="sw"></div></div>`;
    box.innerHTML = `
      <div class="setRow"><div class="sl"><b>다른 기기에서 접속 허용</b><span>같은 와이파이(또는 이 PC의 핫스팟)에 연결된 폰·태블릿에서 영상을 검색하고 누르면 이 PC에서 재생돼요. 폰에는 재생·일시정지·이동·볼륨 리모컨이 나와요. 집 안 네트워크에서만 접속되고 인터넷 쪽에서는 들어올 수 없어요.</span></div>${sw(d.on, 'rcOn')}</div>
      ${warn.map(w => `<div class="rcWarn">${w}</div>`).join('')}
      ${d.on ? `<div class="setRow"><div class="sl"><b>창을 닫아도 리모컨 대기</b><span>TubeDeck 창을 닫으면 작업 표시줄 오른쪽 알림 영역(트레이)에 리모컨 아이콘으로 남아 기다려요. 폰에서 영상을 고르면 창이 다시 열리며 재생돼요. 트레이 아이콘을 오른쪽 클릭하면 완전히 끝낼 수 있어요.</span></div>${sw(d.standby, 'rcSb')}</div>
      <div class="setRow"${d.standby ? '' : ' style="opacity:.5;pointer-events:none"'}><div class="sl"><b>Windows 시작할 때 리모컨 대기</b><span>PC를 켜면 창 없이 트레이에서 리모컨 대기 상태로 시작해요.</span></div>${sw(d.autoStart, 'rcAuto')}</div>` : ''}
      ${d.on ? `<div class="setRow"><div class="sl"><b>폰이 연결되면</b><span>새 기기를 연결했을 때 이 PC 화면을 어떻게 할지 고릅니다. 기본 화면으로: 연결 화면을 닫고 홈으로. 최소화: 창을 최소화하고 보던 영상은 작은 창(항상 위)으로 이어서 재생.</span></div>
        <select class="rcAct">${[['home', '기본 화면으로'], ['min', '최소화 (재생 중이면 작은 창)'], ['stay', '그대로 두기']].map(([k, n]) => `<option value="${k}"${(d.onPair || 'home') === k ? ' selected' : ''}>${n}</option>`).join('')}</select></div>` : ''}
      ${d.on && !pair ? (() => {
        // 이미 등록한 폰: 접속 주소 QR (등록 아님, 언제나 같은 주소)
        const nets = d.nets || [], k = Math.min(this.osel || 0, Math.max(0, nets.length - 1)), n = nets[k];
        const useName = !!d.nameUrl && this.amode === 'name';
        const url = useName ? d.nameUrl : n ? 'http://' + n.ip + ':' + d.port + '/' : '';
        return `<div class="setRow" style="display:block"><div class="sl"><b>폰에서 열기 (이미 등록한 폰)</b><span>등록해 둔 폰은 이 QR 코드를 찍거나 아래 주소로 들어가면 바로 리모컨이 열려요. (등록이 아니라 접속 주소예요)</span></div>
          ${d.nameUrl ? `<div class="rcNets"><span class="lbl">주소 방식:</span><button class="btn sm${useName ? ' white' : ''}" data-m="name">이름 주소</button><button class="btn sm${useName ? '' : ' white'}" data-m="ip">IP 주소</button></div>` : ''}
          ${!useName && nets.length > 1 ? `<div class="rcNets"><span class="lbl">폰이 연결된 네트워크:</span>${nets.map((x, i) => `<button class="btn sm${i === k ? ' white' : ''}" data-o="${i}">${x.hotspot ? '📶 ' : ''}${esc(x.label)}</button>`).join('')}</div>` : ''}
          ${url ? `<div class="rcQr"><img src="/api/remote/qr.png?u=${encodeURIComponent(url)}" alt="접속 주소 QR"><div><div class="lbl">접속 주소</div><div class="url">${esc(useName && d.nameShow ? d.nameShow : url)}</div>
            <div class="lbl" style="margin-top:8px;max-width:340px">${useName ? 'PC의 IP가 바뀌어도(공유기 자동 할당) 이 주소는 그대로예요. 홈 화면에 추가해 두면 계속 쓸 수 있어요. 폰과 PC가 같은 네트워크(같은 공유기의 와이파이·랜선, 또는 이 PC의 핫스팟)에 있어야 하고, 공유기 아래에 공유기를 또 달아 네트워크가 나뉘어 있으면 안 될 수 있어요. 접속이 안 되면 [IP 주소]를 이용하세요.' : 'IP 주소는 공유기가 PC 주소를 바꾸면 달라질 수 있어요.'}</div></div></div>` : ''}</div>`;
      })() : ''}
      ${d.on ? `<div class="setRow"><div class="sl"><b>새 기기 등록</b><span>처음 쓰는 폰·태블릿만 한 번 등록하면 돼요. 등록용 QR 코드(10분 동안 유효)를 찍거나 번호를 넣으세요.</span></div><button class="btn ${pair ? '' : 'white '}rcPair">${pair ? '등록 닫기' : '등록용 QR 보기'}</button></div>` : ''}
      ${pair && pair.nameUrl ? `<div class="rcNets"><span class="lbl">주소 방식:</span><button class="btn sm${this.amode === 'name' ? ' white' : ''}" data-m="name">이름 주소</button><button class="btn sm${this.amode !== 'name' ? ' white' : ''}" data-m="ip">IP 주소</button></div>` : ''}
      ${pair && (!pair.nameUrl || this.amode !== 'name') && (pair.nets || []).length > 1 ? `<div class="rcNets"><span class="lbl">폰이 연결된 네트워크:</span>${pair.nets.map((n, i) => `<button class="btn sm${i === (pair.sel || 0) ? ' white' : ''}" data-i="${i}">${n.hotspot ? '📶 ' : ''}${esc(n.label)}</button>`).join('')}</div>` : ''}
      ${pair ? `<div class="rcQr">${pair.qr ? `<img src="${pair.qr}" alt="QR 코드">` : ''}<div>
          ${pair.url ? `<div class="lbl">QR이 안 되면 폰의 사파리·크롬에서 이 주소로 들어가</div><div class="url">${esc(pair.nameShow && pair.url === pair.nameUrl ? pair.nameShow : pair.url)}</div>` : ''}
          <div class="lbl" style="margin-top:10px">${pair.url ? '아래 번호를 넣으세요' : '연결 번호'}</div><div class="code">${esc(pair.code)}</div><div class="lbl rcLeft"></div></div></div>
        <div class="rcHint2">· 연결되면 폰 화면의 공유 버튼 › <b>홈 화면에 추가</b>를 누르면 앱처럼 쓸 수 있어요.<br>· 폰에서 안 열리면: PC와 폰이 같은 네트워크(같은 공유기, 또는 PC 핫스팟)에 연결됐는지 확인하고, 위에서 그 네트워크를 고른 뒤 다시 찍어 주세요. 처음 켤 때 Windows 방화벽 창이 떴다면 [허용]을 눌러 주세요.</div>` : ''}
      <div class="setRow"><div class="sl"><b>폰에서 계정 기능 허용</b><span>폰에서 좋아요·구독·재생목록 저장·채팅 보내기를 할 수 있게 합니다. 끄면 폰에서는 보기·검색·재생만 됩니다. (로그인·설정 변경은 항상 PC에서만)</span></div>${sw(d.allowAcct, 'rcAcct')}</div>
      <div class="setRow" style="display:block"><div class="sl"><b>등록한 기기 ${(d.devices || []).length ? d.devices.length + '대' : ''}</b></div>
        ${(d.devices || []).map(x => `<div class="rcDev"><span>📱 ${esc(x.name)}</span><small>등록 ${new Date(x.added).toLocaleDateString()} · 마지막 사용 ${ago(x.last)}</small><button class="btn sm rn" data-id="${esc(x.id)}" data-name="${esc(x.name)}" title="이름 바꾸기">${ic('edit', 'sm')}이름</button><button class="btn sm rmv" data-id="${esc(x.id)}">빼기</button></div>`).join('') || '<div class="rcNone">아직 등록한 기기가 없어요.</div>'}
      </div>`;
    box.querySelector('.rcOn').onclick = async () => { try { const r = await API.send('/api/remote/on', { On: !d.on }); if (r.on && r.running) return this.pair(); this.render(r); } catch (e) { toast(e.message); } };
    box.querySelector('.rcAcct').onclick = async () => { try { this.render(await API.send('/api/remote/acct', { On: !d.allowAcct }), pair); } catch (e) { toast(e.message); } };
    const pb = box.querySelector('.rcPair'); if (pb) pb.onclick = () => pair ? this.render(d) : this.pair();
    box.querySelectorAll('.rcNets button[data-o]').forEach(b => b.onclick = () => { this.osel = +b.dataset.o; this.render(d); });
    box.querySelectorAll('.rcNets button[data-m]').forEach(b => b.onclick = () => {
      this.amode = b.dataset.m;
      if (pair) { const useName = pair.nameUrl && this.amode === 'name', n = (pair.nets || [])[pair.sel || 0]; pair.url = useName ? pair.nameUrl : n && n.url; pair.qr = useName ? pair.nameQr : n && n.qr; }
      this.render(d, pair);
    });
    const sbt = box.querySelector('.rcSb'); if (sbt) sbt.onclick = async () => { await API.send('/api/remote/standby', { Standby: !d.standby }).catch(() => { }); this.render(await API.get('/api/remote/info'), pair); };
    const aut = box.querySelector('.rcAuto'); if (aut) aut.onclick = async () => { await API.send('/api/remote/standby', { AutoStart: !d.autoStart }).catch(() => { }); toast(!d.autoStart ? 'PC를 켜면 리모컨 대기로 시작해요' : 'Windows 시작할 때 실행하지 않아요'); this.render(await API.get('/api/remote/info'), pair); };
    const sa = box.querySelector('.rcAct'); if (sa) sa.onchange = async () => { try { d = await API.send('/api/remote/onpair', { Act: sa.value }); } catch (e) { } };
    box.querySelectorAll('.rcDev .rmv').forEach(b => b.onclick = async () => this.render(await API.send('/api/remote/forget', { ID: b.dataset.id }), pair));
    box.querySelectorAll('.rcDev .rn').forEach(b => b.onclick = () => promptBox('이 기기 이름', '예: 엄마 아이폰', b.dataset.name, '바꾸기', async (n) => {
      try { this.render(await API.send('/api/remote/rename', { ID: b.dataset.id, Name: n }), pair); } catch (e) { toast(e.message); }
    }));
    box.querySelectorAll('.rcNets button[data-i]').forEach(b => b.onclick = () => { const n = pair.nets[+b.dataset.i]; pair.sel = +b.dataset.i; pair.url = n.url; pair.qr = n.qr; this.render(d, pair); });
    if (pair) {
      pair.end = pair.end || Date.now() + (pair.minutes || 10) * 60000;
      const end = pair.end, n0 = pair.n0 != null ? pair.n0 : (pair.n0 = (d.devices || []).length);
      const tick = async () => {
        const left = end - Date.now(), l = box.querySelector('.rcLeft');
        if (!box.isConnected) { clearInterval(this.timer); return; }
        if (left <= 0) { this.render(await API.get('/api/remote/info')); return; }
        if (l) l.textContent = fmtTime(left / 1000) + ' 동안 유효';
      };
      tick(); this.timer = setInterval(tick, 1000);
      this.poll = setInterval(async () => {
        if (!box.isConnected) { clearInterval(this.poll); return; }
        try { const r = await API.get('/api/remote/info'); if ((r.devices || []).length > n0) { clearInterval(this.poll); if (box.isConnected) this.render(r); } } catch (e) { }
      }, 2000);
    }
  },
  async pair() {
    try {
      const [p, d] = await Promise.all([API.send('/api/remote/pairing', {}), API.get('/api/remote/info')]);
      if (p.nameUrl && this.amode === 'name') { p.url = p.nameUrl; p.qr = p.nameQr; }
      this.render(d, p);
    } catch (e) { toast(e.message); }
  },
};
{
  const _settings = Views.settings;
  Views.settings = async function (v) { await _settings.call(this, v); RCUI.mount(v); };
}
document.addEventListener('DOMContentLoaded', () => RC.init());
