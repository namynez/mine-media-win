'use strict';
// 슬라이드쇼 (음악 플레이어처럼: 재생/멈춤·이전/다음·간격·무작위·반복·효과·배경 음악), 화면 보호기

const SS = {
  active: false, list: [], order: [], pos: 0, playing: true, timer: 0, el: null, cur: 0, uiT: 0, music: null, tracks: [], tIdx: 0, seq: 0,
  start(items, idx = 0) {
    if (!items || !items.length) { toast('슬라이드쇼할 사진이 없습니다'); return; }
    if (Ed.active) { toast('편집을 끝낸 뒤 슬라이드쇼를 시작하세요'); return; }
    this.list = items.filter(it => it.ext !== 'svg' || true);
    this.active = true; this.playing = true;
    this.makeOrder(Math.max(0, Math.min(idx, this.list.length - 1)));
    this.pos = 0;
    this.build();
    document.documentElement.requestFullscreen().catch(() => { });
    this.go(0, 0);
    if (S.slideMusicOn && S.slideMusic) this.musicStart();
    this.poke();
  },
  makeOrder(first) {
    const n = this.list.length;
    this.order = [...Array(n).keys()];
    if (S.slideShuffle) {
      for (let i = n - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [this.order[i], this.order[j]] = [this.order[j], this.order[i]]; }
      const k = this.order.indexOf(first); [this.order[0], this.order[k]] = [this.order[k], this.order[0]];
    } else this.order = [...this.order.slice(first), ...this.order.slice(0, first)];
  },
  build() {
    const effects = [['none', '효과 없음'], ['fade', '서서히'], ['slide', '밀어내기'], ['zoom', '천천히 확대']];
    const ivs = [2, 3, 5, 8, 10, 15, 30, 60];
    const el = h(`<div id="ss"><div class="sl a"></div><div class="sl b"></div><div class="tbar"></div><div class="cap"></div>
      <div class="bar">
        <button class="ib pv" title="이전 (←)">${ic('skipPrev')}</button><button class="ib pp" title="재생/멈춤 (Space)">${ic('pause')}</button><button class="ib nx" title="다음 (→)">${ic('skipNext')}</button>
        <span class="cnt"></span>
        <select class="iv" title="넘기는 간격">${ivs.map(s => `<option value="${s}"${(S.slideInterval || 5) == s ? ' selected' : ''}>${s < 60 ? s + '초' : '1분'}</option>`).join('')}</select>
        <select class="ef" title="전환 효과">${effects.map(([k, l]) => `<option value="${k}"${(S.slideEffect || 'fade') === k ? ' selected' : ''}>${l}</option>`).join('')}</select>
        <button class="ib sh${S.slideShuffle ? ' on' : ''}" title="무작위 (S)">${ic('shuffle')}</button><button class="ib rp${S.slideRepeat !== false ? ' on' : ''}" title="반복 (R)">${ic('repeat')}</button>
        <button class="ib mu${S.slideMusicOn && S.slideMusic ? ' on' : ''}" title="배경 음악 (M)">${ic('music')}</button><span class="mus"></span>
        <button class="ib mn" title="다음 곡 (N)" hidden>${ic('skipNext')}</button><input type="range" class="vol" min="0" max="1" step="0.05" value="${S.slideVolume ?? 0.6}" title="음량 (↑/↓)" style="width:80px" hidden>
        <button class="ib x" title="끝내기 (Esc)">${ic('close')}</button>
      </div></div>`);
    document.body.appendChild(el); this.el = el;
    this.slides = [el.querySelector('.a'), el.querySelector('.b')]; this.cur = 0;
    el.querySelector('.pv').onclick = () => this.step(-1);
    el.querySelector('.nx').onclick = () => this.step(1);
    el.querySelector('.pp').onclick = () => this.toggle();
    el.querySelector('.iv').onchange = (e) => { saveSettings({ slideInterval: +e.target.value }); this.schedule(); };
    el.querySelector('.ef').onchange = (e) => saveSettings({ slideEffect: e.target.value });
    el.querySelector('.sh').onclick = () => this.toggleShuffle();
    el.querySelector('.rp').onclick = (e) => { const v = S.slideRepeat === false; saveSettings({ slideRepeat: v }); e.currentTarget.classList.toggle('on', v); };
    el.querySelector('.mu').onclick = () => this.toggleMusic();
    el.querySelector('.mn').onclick = () => this.nextTrack();
    el.querySelector('.vol').oninput = (e) => { if (this.music) this.music.volume = +e.target.value; saveSettings({ slideVolume: +e.target.value }); };
    el.querySelector('.x').onclick = () => this.stop();
    el.addEventListener('mousemove', () => this.poke());
    el.addEventListener('click', (e) => { if (!e.target.closest('.bar')) this.step(1); });
    el.addEventListener('contextmenu', (e) => { e.preventDefault(); this.step(-1); });
    el.addEventListener('wheel', (e) => { e.preventDefault(); this.step(e.deltaY > 0 ? 1 : -1); }, { passive: false });
    this.onFs = () => { if (!document.fullscreenElement && this.active) this.stop(); };
    document.addEventListener('fullscreenchange', this.onFs);
  },
  poke() {
    if (!this.el) return;
    this.el.classList.add('ui');
    clearTimeout(this.uiT); this.uiT = setTimeout(() => this.el && this.el.classList.remove('ui'), 2500);
  },
  item() { return this.list[this.order[this.pos]]; },
  async go(pos, dir) {
    const n = this.list.length; if (!n) return;
    if (pos >= n) { if (S.slideRepeat === false) { this.playing = false; this.updPlay(); this.pos = n - 1; return; } if (S.slideShuffle) this.makeOrder(this.order[0]); pos = 0; }
    if (pos < 0) pos = n - 1;
    this.pos = pos;
    const seq = ++this.seq;
    const it = this.item();
    const img = new Image(); img.decoding = 'async'; img.src = imgURL(it);
    try { await img.decode(); } catch { if (seq === this.seq) { this.go(pos + (dir || 1), dir || 1); } return; }
    if (seq !== this.seq || !this.active) return;
    const eff = S.slideEffect || 'fade';
    const next = this.slides[1 - this.cur], prev = this.slides[this.cur];
    next.innerHTML = ''; next.appendChild(img);
    const dur = eff === 'none' ? 0 : eff === 'slide' ? 0.6 : 0.9;
    for (const s of [next, prev]) { s.style.transitionDuration = dur + 's'; s.style.animation = 'none'; }
    if (eff === 'slide') {
      next.style.transition = 'none'; next.style.opacity = 1; next.style.transform = `translateX(${dir < 0 ? '-' : ''}100%)`;
      next.offsetWidth; next.style.transition = '';
      next.style.transitionDuration = dur + 's';
      next.style.transform = 'translateX(0)'; prev.style.transform = `translateX(${dir < 0 ? '' : '-'}100%)`;
    } else { next.style.transform = ''; prev.style.transform = ''; next.style.opacity = ''; prev.style.opacity = ''; }
    if (eff === 'zoom') { const k = 'kb' + (1 + Math.floor(Math.random() * 3)); next.style.animation = `${k} ${(S.slideInterval || 5) + dur + 1}s ease-out forwards`; }
    next.classList.add('on'); prev.classList.remove('on');
    if (eff === 'slide') setTimeout(() => { if (!prev.classList.contains('on')) prev.style.opacity = 0; }, dur * 1000);
    this.cur = 1 - this.cur;
    this.el.querySelector('.cnt').textContent = `${this.pos + 1} / ${this.list.length}`;
    this.el.querySelector('.cap').textContent = it.name;
    // 다음 사진 미리 받기
    const nx = this.list[this.order[(this.pos + 1) % n]]; if (nx) { const p = new Image(); p.src = imgURL(nx); }
    this.schedule();
  },
  schedule() {
    clearTimeout(this.timer);
    const bar = this.el && this.el.querySelector('.tbar');
    if (bar) { bar.style.transition = 'none'; bar.style.width = '0'; }
    if (!this.playing) return;
    const ms = (S.slideInterval || 5) * 1000;
    if (bar) { bar.offsetWidth; bar.style.transition = `width ${ms}ms linear`; bar.style.width = '100%'; }
    this.timer = setTimeout(() => this.go(this.pos + 1, 1), ms);
  },
  step(d) { this.poke(); this.go(this.pos + d, d); },
  toggle() { this.playing = !this.playing; this.updPlay(); this.schedule(); this.poke(); },
  updPlay() { if (!this.el) return; this.el.querySelector('.pp').innerHTML = ic(this.playing ? 'pause' : 'play'); this.el.classList.toggle('paused', !this.playing); },
  toggleShuffle() {
    const v = !S.slideShuffle; saveSettings({ slideShuffle: v });
    const curI = this.order[this.pos]; this.makeOrder(curI); this.pos = 0;
    this.el.querySelector('.sh').classList.toggle('on', v);
    this.el.querySelector('.cnt').textContent = `${this.pos + 1} / ${this.list.length}`;
    toast(v ? '무작위 순서' : '차례대로');
  },
  // ---- 배경 음악 ----
  async musicStart() {
    if (!S.slideMusic) { toast('설정 › 슬라이드쇼에서 음악 폴더를 고르세요'); return; }
    try { this.tracks = (await API.get('/api/music?dir=' + encodeURIComponent(S.slideMusic))).items || []; } catch { this.tracks = []; }
    if (!this.tracks.length) { toast('음악 폴더에 재생할 수 있는 음악이 없습니다'); return; }
    for (let i = this.tracks.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [this.tracks[i], this.tracks[j]] = [this.tracks[j], this.tracks[i]]; }
    this.tIdx = -1;
    if (!this.music) { this.music = new Audio(); this.music.onended = () => this.nextTrack(); this.music.onerror = () => this.nextTrack(); }
    this.music.volume = S.slideVolume ?? 0.6;
    this.nextTrack();
    if (this.el) { this.el.querySelector('.mn').hidden = false; this.el.querySelector('.vol').hidden = false; this.el.querySelector('.mu').classList.add('on'); }
  },
  nextTrack() {
    if (!this.music || !this.tracks.length) return;
    this.tIdx = (this.tIdx + 1) % this.tracks.length;
    const t = this.tracks[this.tIdx];
    this.music.src = '/file?path=' + encodeURIComponent(t.path);
    this.music.play().catch(() => { });
    if (this.el) this.el.querySelector('.mus').textContent = '♪ ' + t.name.replace(/\.[^.]+$/, '');
  },
  musicStop() {
    if (this.music) { this.music.pause(); this.music.src = ''; }
    if (this.el) { this.el.querySelector('.mus').textContent = ''; this.el.querySelector('.mn').hidden = true; this.el.querySelector('.vol').hidden = true; this.el.querySelector('.mu').classList.remove('on'); }
  },
  toggleMusic() {
    const on = !(this.music && !this.music.paused);
    if (on) { saveSettings({ slideMusicOn: true }); this.musicStart(); } else { saveSettings({ slideMusicOn: false }); this.musicStop(); }
  },
  stop() {
    if (!this.active) return;
    this.active = false; clearTimeout(this.timer); clearTimeout(this.uiT);
    document.removeEventListener('fullscreenchange', this.onFs);
    const it = this.item();
    this.musicStop();
    if (this.el) this.el.remove(); this.el = null;
    if (document.fullscreenElement) document.exitFullscreen().catch(() => { });
    // 마지막으로 본 사진에서 이어서 보기
    if (it && MODE === 'main') { const i = V.items.findIndex(x => x.path === it.path); if (i >= 0 && i !== V.idx) V.show(i); }
  },
  key(e) {
    const k = e.key;
    this.poke();
    if (k === 'Escape') this.stop();
    else if (k === ' ' || k === 'k' || k === 'K') this.toggle();
    else if (k === 'ArrowRight' || k === 'PageDown') this.step(1);
    else if (k === 'ArrowLeft' || k === 'PageUp') this.step(-1);
    else if (k === 'ArrowUp' || k === 'ArrowDown') { if (this.music) { const v = Math.max(0, Math.min(1, this.music.volume + (k === 'ArrowUp' ? 0.05 : -0.05))); this.music.volume = v; this.el.querySelector('.vol').value = v; saveSettings({ slideVolume: v }); toast('음량 ' + Math.round(v * 100) + '%', { ms: 800 }); } }
    else if (k === 's' || k === 'S') this.toggleShuffle();
    else if (k === 'r' || k === 'R') this.el.querySelector('.rp').click();
    else if (k === 'm' || k === 'M') this.toggleMusic();
    else if (k === 'n' || k === 'N') this.nextTrack();
    else return;
    e.preventDefault();
  },
};

// ---------- 화면 보호기 ----------
const Saver = {
  async run() {
    document.title = 'MineImageViewer 화면 보호기';
    $('#app').style.display = 'none';
    const el = h(`<div id="ss" style="cursor:none"><div class="sl a"></div><div class="sl b"></div><div class="clock" hidden><b></b><span></span></div></div>`);
    document.body.appendChild(el);
    new EventSource('/api/events?role=saver');
    let items = [];
    try { items = (await API.get('/api/saver/photos')).items || []; } catch { }
    // 끝내기: 마우스를 조금이라도 크게 움직이거나 키·버튼을 누르면
    let first = null;
    const quit = () => { fetch('/api/saver/exit').finally(() => window.close()); };
    setTimeout(() => {
      window.addEventListener('mousemove', (e) => { if (!first) { first = { x: e.screenX, y: e.screenY }; return; } if (Math.abs(e.screenX - first.x) + Math.abs(e.screenY - first.y) > 12) quit(); });
      for (const t of ['keydown', 'mousedown', 'wheel', 'touchstart']) window.addEventListener(t, quit, { passive: true });
    }, 1200);
    if (S.saverClock !== false) {
      const c = el.querySelector('.clock'); c.hidden = false;
      const tick = () => { const d = new Date(); c.querySelector('b').textContent = d.toLocaleTimeString('ko-KR', { hour: '2-digit', minute: '2-digit', hour12: false }); c.querySelector('span').textContent = d.toLocaleDateString('ko-KR', { month: 'long', day: 'numeric', weekday: 'long' }); };
      tick(); setInterval(tick, 10000);
    }
    if (!items.length) { el.insertAdjacentHTML('beforeend', '<div style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;color:#666">사진 폴더에 사진이 없습니다</div>'); return; }
    for (let i = items.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [items[i], items[j]] = [items[j], items[i]]; }
    const slides = [el.querySelector('.a'), el.querySelector('.b')]; let cur = 0, pos = 0;
    const iv = (S.saverInterval || 8) * 1000;
    const show = async () => {
      const it = items[pos++ % items.length];
      const img = new Image(); img.src = imgURL(it);
      try { await img.decode(); } catch { setTimeout(show, 200); return; }
      const next = slides[1 - cur], prev = slides[cur];
      next.innerHTML = ''; next.appendChild(img); next.style.transitionDuration = '1.6s'; prev.style.transitionDuration = '1.6s';
      next.style.animation = (S.saverEffect || 'zoom') === 'zoom' ? `kb${1 + Math.floor(Math.random() * 3)} ${iv / 1000 + 3}s ease-out forwards` : 'none';
      next.classList.add('on'); prev.classList.remove('on'); cur = 1 - cur;
      setTimeout(show, iv);
    };
    show();
  },
};
