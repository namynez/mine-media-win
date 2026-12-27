'use strict';
// ============ 멀티뷰: 여러 영상을 한 화면에서 동시에 ============

// 분할 화면 모양 (cap = 칸 수). 같은 칸 수에도 여러 모양이 있음
const LAYOUTS = {
  1: { cap: 1, cols: '1fr', rows: '1fr', name: '1칸' },
  2: { cap: 2, cols: '1fr 1fr', rows: '1fr', name: '좌우 2칸' },
  '2v': { cap: 2, cols: '1fr', rows: '1fr 1fr', name: '위아래 2칸' },
  3: { cap: 3, cols: '2fr 1fr', rows: '1fr 1fr', areas: ['1/1/3/2', '1/2/2/3', '2/2/3/3'], name: '큰 화면 1 + 2' },
  '3h': { cap: 3, cols: '1fr 1fr 1fr', rows: '1fr', name: '가로 3칸' },
  '3t': { cap: 3, cols: '1fr 1fr', rows: '1fr 1fr', areas: ['1/1/2/3', '2/1/3/2', '2/2/3/3'], name: '위 1 + 아래 2' },
  4: { cap: 4, cols: '1fr 1fr', rows: '1fr 1fr', name: '2×2' },
  '4b': { cap: 4, cols: '3fr 1fr', rows: '1fr 1fr 1fr', areas: ['1/1/4/2', '1/2/2/3', '2/2/3/3', '3/2/4/3'], name: '큰 화면 1 + 3' },
  '4h': { cap: 4, cols: '1fr 1fr 1fr 1fr', rows: '1fr', name: '가로 4칸' },
  6: { cap: 6, cols: '1fr 1fr 1fr', rows: '1fr 1fr', name: '3×2' },
  '6b': { cap: 6, cols: '1fr 1fr 1fr', rows: '1fr 1fr 1fr', areas: ['1/1/3/3', '1/3/2/4', '2/3/3/4', '3/1/4/2', '3/2/4/3', '3/3/4/4'], name: '큰 화면 1 + 5' },
  9: { cap: 9, cols: '1fr 1fr 1fr', rows: '1fr 1fr 1fr', name: '3×3' },
  // 세로로 긴 화면(폰 세로)용
  '3v': { cap: 3, cols: '1fr', rows: '1fr 1fr 1fr', name: '위아래 3칸', tall: true },
  '6v': { cap: 6, cols: '1fr 1fr', rows: '1fr 1fr 1fr', name: '2×3', tall: true },
};
const SIZES = [1, 2, 3, 4, 6, 9];
// 영상 개수에 맞는 모양들: 딱 맞는 칸 수의 모양 + 한 단계 큰 칸 수의 모양
const LAYOUT_ORDER = ['1', '2', '2v', '3', '3v', '3h', '3t', '4', '4b', '4h', '6', '6v', '6b', '9'];
function layoutChoices(n) {
  const ids = LAYOUT_ORDER;
  const sz = SIZES.filter(s => s <= Deck.max);
  const g0 = sz.find(s => s >= Math.max(1, n)) || Deck.max, g1 = sz.find(s => s > g0);
  return ids.filter(id => (LAYOUTS[id].cap === g0 || LAYOUTS[id].cap === g1) && (!LAYOUTS[id].tall || window.ANDROID));
}
// 모양 아이콘 (칸 배치를 그대로 그림)
function layoutSvg(id) {
  const L = LAYOUTS[id]; if (!L) return '';
  const fr = s => s.split(' ').map(x => parseFloat(x));
  const cs = fr(L.cols), rs = fr(L.rows), W = 24, H = 18, g = 1;
  const pos = (arr, tot) => { const sum = arr.reduce((a, b) => a + b, 0), avail = tot - g * (arr.length - 1); const out = [0]; arr.forEach((v, i) => out.push(out[i] + v / sum * avail + g)); return out; };
  const cx = pos(cs, W), ry = pos(rs, H);
  const areas = L.areas || Array.from({ length: L.cap }, (_, i) => { const r = Math.floor(i / cs.length) + 1, c = i % cs.length + 1; return `${r}/${c}/${r + 1}/${c + 1}`; });
  const rects = areas.map(a => { const [r1, c1, r2, c2] = a.split('/').map(Number); return [cx[c1 - 1], ry[r1 - 1], cx[c2 - 1] - g - cx[c1 - 1], ry[r2 - 1] - g - ry[r1 - 1]]; });
  return `<svg class="i" viewBox="0 -3 24 24">${rects.map(r => `<rect x="${r[0].toFixed(2)}" y="${r[1].toFixed(2)}" width="${r[2].toFixed(2)}" height="${r[3].toFixed(2)}" rx="1.4" fill="currentColor"/>`).join('')}</svg>`;
}

const Deck = {
  tiles: [],          // [{item, player, box, playing}]
  max: 9,             // 넣을 수 있는 영상 수 (폰은 6)
  layout: 'auto', audio: 'focus', focus: 0, spot: -1, fill: false, showInd: true,
  root: null, mounted: false, drawerOpen: false, dtab: 'search', target: -1, dq: '',

  async init(saved) {
    if (saved && typeof saved === 'object') {
      this.layout = saved.layout || 'auto';
      this.audio = saved.audio || 'focus';
      this.showInd = saved.showInd !== false;
      this.fill = !!saved.fill;
      (saved.tiles || []).slice(0, this.max).forEach(it => it && it.id && this.tiles.push({ item: it }));
    }
    updateSideCounts();
  },
  count() { return this.tiles.length; },
  anyPlaying() { return this.tiles.some(t => t.player && t.player.v && !t.player.v.paused && !t.player.v.ended); },
  updPP() {
    clearTimeout(this.ppT);
    this.ppT = setTimeout(() => {
      const b = this.root && this.root.querySelector('.pp'); if (!b) return;
      const on = this.anyPlaying();
      b.innerHTML = ic(on ? 'pause' : 'play'); b.title = on ? '모두 멈춤' : '모두 재생';
    }, 80);
  },
  save() {
    clearTimeout(this.saveT);
    this.saveT = setTimeout(() => API.send('/api/lib/deck', { tiles: this.tiles.map(t => plainItem(t.item)), layout: this.layout, audio: this.audio, fill: this.fill, showInd: this.showInd }).catch(() => { }), 600);
  },

  // 넣기: 결과를 Promise 로 돌려줌 — 'added' · 'dup' · 'full' · 'blocked' · 'bad' (브라우저 모드는 볼 수 있는 영상인지 확인한 뒤라 늦게 끝남)
  add(item, quiet, at) {
    if (!item || !item.id) return Promise.resolve('bad');
    if (item.type === 'channel' || item.type === 'playlist') { if (!quiet) toast('영상만 멀티뷰에 넣을 수 있습니다'); return Promise.resolve('bad'); }
    // 브라우저 모드: 유튜브 플레이어로 재생할 수 없는 영상(채널 설정)은 칸에서 안 됨 → 알리고 넣지 않음 (12-27 사용자)
    if (typeof bmActive === 'function' && bmActive() && /^[\w-]{11}$/.test(item.id) && !item.local && !/^\/lv\//.test(item.thumb || '') && !item._embOk) {
      const no = () => { toast(`'${(item.title || '이 영상').slice(0, 40)}'은(는) 브라우저 모드에서는 멀티뷰로 볼 수 없는 영상이에요. 큰 화면에서는 볼 수 있어요.`, { err: true, action: '열기', onAction: () => go('#/watch/' + item.id) }); return 'blocked'; };
      if (Player.noEmbed(item.id)) return Promise.resolve(no());
      if (this.tiles.some(t => t.item.id === item.id)) return Promise.resolve(this._add(item, quiet, at)); // 이미 있음 (확인 없이 알림)
      // 여러 개를 한꺼번에 넣어도 고른 차례대로 (확인을 하나씩 이어서)
      const go2 = () => this._add(Object.assign({}, item, { _embOk: 1 }), quiet, at);
      const pr = (this._embQ || Promise.resolve()).then(() => API.get('/api/embedok?id=' + encodeURIComponent(item.id), { timeout: 7000 })
        .then((r) => { if (r && r.embed === false) { Player.noEmbed(item.id, true); return no(); } return go2(); }, () => go2())); // 확인 못 하면 넣음 (칸에서 막히면 그 칸에 안내)
      this._embQ = pr.catch(() => { });
      return pr;
    }
    return Promise.resolve(this._add(item, quiet, at));
  },
  // 여러 개 넣기: 실제로 들어간 수만 알림
  addMany(items, max) {
    const list = items.filter(i => i && i.type !== 'channel' && i.type !== 'playlist').slice(0, max === undefined ? items.length : max);
    if (!list.length) { toast('추가할 영상이 없습니다'); return Promise.resolve(0); }
    return Promise.all(list.map(i => this.add(i, true))).then((rs) => {
      const n = rs.filter(r => r === 'added').length, full = rs.includes('full');
      if (n) toast(`${n}개 영상을 멀티뷰에 넣었습니다` + (full ? ' (가득 참)' : ''), { action: '열기', onAction: () => go('#/deck') });
      else if (full) toast(`멀티뷰에는 최대 ${this.max}개까지 넣을 수 있습니다`, { err: true });
      else if (rs.every(r => r === 'dup')) toast('이미 멀티뷰에 있는 영상입니다', { action: '열기', onAction: () => go('#/deck') });
      return n;
    });
  },
  _add(item, quiet, at) {
    if (this.tiles.some(t => t.item.id === item.id)) { if (!quiet) toast('이미 멀티뷰에 있는 영상입니다', { action: '열기', onAction: () => go('#/deck') }); return 'dup'; }
    if (at === undefined && this.tiles.length >= this.max) { if (!quiet) toast(`멀티뷰에는 최대 ${this.max}개까지 넣을 수 있습니다`, { err: true }); return 'full'; }
    const tile = { item: Object.assign({}, plainItem(item), { start: item.start }) };
    if (at !== undefined && at < this.tiles.length) { this.disposeTile(this.tiles[at]); this.tiles[at] = tile; }
    else this.tiles.push(tile);
    this.save(); updateSideCounts();
    const b = $('#side .nav[data-go="#/deck"]'); if (b) { b.classList.remove('bump'); void b.offsetWidth; b.classList.add('bump'); }
    if (this.mounted) this.render();
    else if (!quiet) toast(`멀티뷰에 추가했습니다 (${this.tiles.length}/${this.max})`, { action: '멀티뷰 열기', onAction: () => go('#/deck') });
    return 'added';
  },
  remove(i) {
    const t = this.tiles[i]; if (!t) return;
    this.disposeTile(t);
    this.tiles.splice(i, 1);
    if (this.focus >= this.tiles.length) this.focus = Math.max(0, this.tiles.length - 1);
    if (this.spot === i) this.spot = -1; else if (this.spot > i) this.spot--;
    this.save(); updateSideCounts(); this.render();
  },
  // 모드를 바꾸면 칸을 새 방식으로 다시 엶 (TubeDeck 모드 ↔ 유튜브 플레이어)
  modeChanged() {
    this.tiles.forEach(t => { if (t.player) t.item.start = Math.floor((t.player.v && t.player.v.currentTime) || t.item.start || 0); this.disposeTile(t); t.loaded = false; });
    if (this.mounted) this.render();
  },
  disposeTile(t) { if (t.chat) { t.chat.stop(); t.chat = null; } if (t.player) { t.player.destroy(); t.player = null; } if (t.box) t.box.remove(); t.box = null; },
  clear() { this.tiles.forEach(t => this.disposeTile(t)); this.tiles = []; this.spot = -1; this.focus = 0; this.save(); updateSideCounts(); this.render(); },

  // ---- 화면 붙이기/떼기 ----
  mount(v) {
    if (!this.root) this.build();
    v.appendChild(this.root);
    this.mounted = true;
    document.title = '멀티뷰 - TubeDeck';
    this.render();
    this.tiles.forEach(t => { if (t.player && t.wasPlaying) t.player.play(); });
    if (!this.tiles.length && !this.drawerOpen) this.openDrawer(-1);
    this.updPP();
  },
  unmount() {
    if (!this.mounted) return;
    this.tiles.forEach(t => { if (t.player) { t.wasPlaying = !t.player.v.paused; t.player.pause(); } });
    this.root.remove(); this.mounted = false;
    if (document.fullscreenElement && this.root.contains(document.fullscreenElement)) document.exitFullscreen();
  },

  build() {
    const r = this.root = h(`<div class="deck"><div class="deckMain">
      <div class="deckBar">
        <button class="ibtn dBack" title="뒤로">${ic('back')}</button>
        <h2>${ic('deck')}멀티뷰 <span class="sub cnt" style="color:var(--sub);font-weight:500;font-size:14px"></span></h2><span class="bmNote" title="브라우저 모드: 칸마다 유튜브 플레이어로 재생해요. 일부 영상은 멀티뷰로 볼 수 없어요. 화질·꽉 채우기·채팅은 TubeDeck 모드에서.">브라우저 모드 · 유튜브 플레이어</span>
        <div class="seg2 lay"></div>
        <div class="seg2"><button class="pp" title="모두 재생 / 모두 멈춤">${ic('play')}</button><button class="pa" title="모두 재생">${ic('play')}</button><button class="pz" title="모두 멈춤">${ic('pause')}</button></div>
        <div class="seg2 aud"><span class="segL">소리</span><button data-m="focus" title="한 화면의 소리만 (A) — 칸의 🔊 단추로 어느 칸인지 고르기">${ic('volHigh')}<span style="margin-left:4px">한 화면만</span></button><button data-m="mix" title="모든 화면의 소리를 함께">${ic('mix')}<span style="margin-left:4px">모두</span></button><button data-m="off" title="모든 화면 소리 끄기">${ic('volOff')}<span style="margin-left:4px">모두 꺼짐</span></button><button class="indB" title="소리 나는 칸에 빨간 '🔊 소리' 표시 보이기/숨기기"><span>소리 표시</span></button></div>
        <div class="seg2"><button class="fl" title="화면 꽉 채우기(가장자리 잘림)">${ic('spot')}</button><button class="fs" title="전체 화면">${ic('fullscreen')}</button></div>
        <div class="sp"></div>
        <button class="btn sm ghost pre">${ic('library')}<span>프리셋</span>${ic('expandMore', 'sm')}</button>
        <button class="btn sm ghost clr">${ic('trash')}<span>비우기</span></button>
        <button class="btn sm pri addB">${ic('add')}영상 추가</button>
      </div>
      <div class="deckGrid"></div><button class="dfsX" title="원래 크기로">${ic('fullscreenExit')}원래 크기</button></div>
      <div class="drawer off"><div class="dh"><b>영상 추가</b><button class="ibtn x">${ic('close')}</button></div>
        <div class="target"></div>
        <div class="dtabs"></div>
        <div class="dsearch">${ic('search', 'sm')}<input placeholder="검색어 또는 유튜브 주소"></div>
        <div class="dlist"></div></div></div>`);
    r.querySelector('.lay').onclick = (e) => { const b = e.target.closest('button[data-l]'); if (b) this.setLayout(b.dataset.l); };
    r.querySelector('.pa').onclick = () => this.tiles.forEach(t => t.player && t.player.play());
    r.querySelector('.pz').onclick = () => this.tiles.forEach(t => t.player && t.player.pause());
    // 한 버튼으로: 재생 중인 칸이 있으면 모두 멈춤, 아니면 모두 재생 (폰)
    r.querySelector('.dBack').onclick = () => history.back();
    hScroll(r.querySelector('.deckBar')); // 막대가 화면보다 길면(폰) 양쪽에 초록 ‹ › 표시
    r.querySelector('.pp').onclick = () => { const on = this.anyPlaying(); this.tiles.forEach(t => t.player && (on ? t.player.pause() : t.player.play())); };
    ['play', 'playing', 'pause', 'ended', 'emptied'].forEach(ev => r.addEventListener(ev, () => this.updPP(), true));
    r.querySelector('.dfsX').onclick = () => { if (document.fullscreenElement) document.exitFullscreen(); else if (typeof IosFS !== 'undefined' && IosFS.el) IosFS.set(null); };
    // 전체 화면 기능이 없는 웹뷰(아이폰 등): 화면을 꽉 채우는 것으로 대신
    const fakeFs = (g, on) => {
      g.classList.toggle('fakeFs', on); document.body.classList.toggle('fakeFsOn', on);
      let x = g.querySelector(':scope > .fakeFsX');
      if (on && !x) { x = h(`<button class="fakeFsX" title="전체보기 끝내기">${ic('close')}</button>`); x.onclick = (e) => { e.stopPropagation(); fakeFs(g, false); }; g.appendChild(x); }
      if (!on && x) x.remove();
      setTimeout(() => dispatchEvent(new Event('resize')), 50); // 칸 크기 다시 맞춤
    };
    $$('.aud button[data-m]', r).forEach(b => b.onclick = () => this.setAudio(b.dataset.m));
    r.querySelector('.indB').onclick = () => { this.showInd = !this.showInd; this.applyInd(); this.save(); toast(this.showInd ? '소리 나는 칸에 🔊 소리 표시' : '🔊 소리 표시 숨김'); };
    r.querySelector('.fl').onclick = () => { this.fill = !this.fill; this.save(); this.render(); };
    r.querySelector('.fs').onclick = () => {
      const g = r.querySelector('.deckMain');
      if (document.fullscreenElement) return document.exitFullscreen();
      if (window.TDiOS || (window.TVNav && TVNav.on)) return IosFS.toggle(g); // 아이폰: 앱이 가로로 돌려 꽉 채움 (일반 재생과 같은 방식, 닫기는 멀티뷰의 ✕)
      if (g.classList.contains('fakeFs')) return fakeFs(g, false);
      if (g.requestFullscreen) g.requestFullscreen().catch(() => fakeFs(g, true)); else fakeFs(g, true);
    };
    r.querySelector('.pre').onclick = (e) => { e.stopPropagation(); this.presetMenu(e.currentTarget); };
    r.querySelector('.clr').onclick = () => { if (this.tiles.length) confirmBox('멀티뷰를 비울까요?', '모든 칸의 영상을 닫습니다.', '비우기', () => this.clear()); };
    r.querySelector('.addB').onclick = () => this.drawerOpen ? this.closeDrawer() : this.openDrawer(-1);
    r.querySelector('.drawer .x').onclick = () => this.closeDrawer();
    const inp = r.querySelector('.dsearch input');
    inp.onkeydown = (e) => {
      if (e.key !== 'Enter') return;
      const q = inp.value.trim(); if (!q) return;
      const m = q.match(/(?:youtu\.be\/|v=|shorts\/|live\/)([\w-]{11})/);
      if (m) { this.pick({ id: m[1], type: 'video', thumb: hq(m[1]), title: '' }); inp.value = ''; return; }
      this.dq = q; this.dtab = 'search'; this.loadDrawer();
    };
    // 바깥에서 카드를 끌어다 놓기
    const grid = r.querySelector('.deckGrid');
    grid.addEventListener('dragover', (e) => { if (e.dataTransfer.types.includes('application/x-tubedeck')) e.preventDefault(); });
    grid.addEventListener('drop', (e) => {
      const d = e.dataTransfer.getData('application/x-tubedeck'); if (!d) return;
      e.preventDefault();
      const box = e.target.closest('.tileBox');
      const idx = box ? +box.dataset.i : -1;
      const it = JSON.parse(d);
      if (box && box.dataset.from) return;
      this.add(it, true, idx >= 0 && idx < this.tiles.length ? idx : undefined);
    });
    new ResizeObserver(() => this.applyAudio()).observe(grid);
  },

  // 지금 쓸 모양: 고른 모양이 영상 수보다 작으면 자동
  layoutId() {
    const n = this.tiles.length;
    let auto = String(SIZES.find(s => s >= Math.max(1, n)) || 9);
    // 폰·태블릿: 화면 비율(세로·가로, 폰·태블릿)에 맞춰 영상(16:9)이 가장 크게 보이는 고른 칸 모양을 자동으로
    const g = this.root && this.root.querySelector('.deckGrid');
    if (window.ANDROID && g && g.clientWidth > 0 && g.clientHeight > 0) auto = this.bestFit(Math.max(1, n), g.clientWidth, g.clientHeight) || auto;
    const L = LAYOUTS[this.layout];
    return L && L.cap >= n ? String(this.layout) : auto;
  },
  capacity() { return LAYOUTS[this.layoutId()].cap; },
  bestFit(n, W, H) {
    let best = null, bs = -1;
    for (const id of LAYOUT_ORDER) {
      const L = LAYOUTS[id];
      if (L.areas || L.cap < n || L.cap > Deck.max || L.cap - n > 2) continue;
      const c = L.cols.split(' ').length, r = L.rows.split(' ').length;
      const w = (W - 4 * (c + 1)) / c, h = (H - 4 * (r + 1)) / r;
      const vw = Math.min(w, h * 16 / 9);
      const sc = vw * vw - (L.cap - n) * 1;   // 영상 크기 우선, 같으면 빈 칸 적은 쪽
      if (sc > bs + 1) { bs = sc; best = id; }
    }
    return best;
  },
  setLayout(id) {
    if (id !== 'auto' && !LAYOUTS[id]) return;
    this.layout = String(id); this.spot = -1; this.save(); this.render();
  },
  // 자리 옮기기: a번 칸을 b번 자리로 (두 칸을 맞바꿈)
  swap(a, b) {
    if (a === b || !this.tiles[a] || b < 0 || b >= this.tiles.length) return;
    [this.tiles[a], this.tiles[b]] = [this.tiles[b], this.tiles[a]];
    if (this.focus === a) this.focus = b; else if (this.focus === b) this.focus = a;
    if (this.spot === a) this.spot = b; else if (this.spot === b) this.spot = a;
    this.save(); this.render();
  },
  // 번호를 누르면: 몇 번 자리로 옮길지 고르기
  moveMenu(i, el) {
    const r = el.getBoundingClientRect();
    const items = [{ head: (i + 1) + '번 칸을 옮길 자리' }];
    this.tiles.forEach((t, j) => { if (j !== i) items.push({ label: `${j + 1}번 자리로 · ${(t.item.title || '영상').slice(0, 24)}`, k: '맞바꾸기', fn: () => this.swap(i, j) }); });
    if (items.length === 1) items.push({ label: '옮길 다른 칸이 없어요' });
    popMenu(r.left, r.bottom + 4, items);
  },

  render() {
    if (!this.root) return;
    const r = this.root, grid = r.querySelector('.deckGrid');
    const lid = this.layoutId(), lay = r.querySelector('.lay');
    const choices = ['auto', ...layoutChoices(this.tiles.length)], ck = choices.join(',');
    if (lay.dataset.k !== ck) {
      lay.dataset.k = ck;
      lay.innerHTML = choices.map(id => `<button data-l="${id}" title="${id === 'auto' ? '자동 배치 (영상 수에 맞게)' : LAYOUTS[id].name}">${id === 'auto' ? '자동' : layoutSvg(id)}</button>`).join('');
    }
    $$('.lay button', r).forEach(b => b.classList.toggle('on', b.dataset.l === String(this.layout) || (this.layout !== 'auto' && !LAYOUTS[this.layout] && b.dataset.l === 'auto')));
    $$('.aud button[data-m]', r).forEach(b => b.classList.toggle('on', b.dataset.m === this.audio)); this.applyInd();
    r.querySelector('.fl').classList.toggle('on', this.fill);
    r.querySelector('.cnt').textContent = this.tiles.length ? `${this.tiles.length}개` : '';
    const L = LAYOUTS[lid], cap = L.cap;
    grid.classList.toggle('spot', this.spot >= 0);
    // 크게 보기: 왼쪽 큰 화면 + 오른쪽 작은 화면들
    if (this.spot >= 0 && this.tiles.length > 1) {
      const others = this.tiles.length - 1;
      grid.style.gridTemplateColumns = '3fr 1fr';
      grid.style.gridTemplateRows = `repeat(${others}, 1fr)`;
    } else {
      grid.style.gridTemplateColumns = L.cols; grid.style.gridTemplateRows = L.rows;
    }
    // 칸 만들기 (영상 칸은 재사용해서 끊김 없이)
    const keep = new Set();
    this.tiles.forEach((t, i) => {
      if (!t.box) this.makeTile(t);
      t.box.dataset.i = i;
      t.box.querySelector('.num').textContent = i + 1;
      keep.add(t.box);
      if (this.spot >= 0 && this.tiles.length > 1) {
        if (i === this.spot) t.box.style.gridArea = `1/1/${this.tiles.length}/2`;
        else { const k = i < this.spot ? i : i - 1; t.box.style.gridArea = `${k + 1}/2/${k + 2}/3`; }
      } else t.box.style.gridArea = (L.areas && L.areas[i]) || '';
      t.player.el.classList.toggle('fit-cover', this.fill && !bmActive()); // 유튜브 플레이어는 꽉 채우기 없음
    });
    // 순서 맞추기
    this.tiles.forEach((t, i) => { if (grid.children[i] !== t.box) grid.insertBefore(t.box, grid.children[i] || null); });
    $$('.tileBox', grid).forEach(b => { if (!keep.has(b)) b.remove(); });
    const empties = this.spot >= 0 ? 0 : cap - this.tiles.length;
    for (let k = 0; k < empties; k++) {
      const i = this.tiles.length + k;
      const e = h(`<div class="tileBox" data-i="${i}"><div class="emptyTile">${ic('add')}<div>${this.tiles.length ? '영상 추가' : '오른쪽 목록에서 영상을 고르거나<br>카드를 끌어다 놓으세요'}</div></div></div>`);
      if (L.areas && L.areas[i]) e.style.gridArea = L.areas[i];
      e.onclick = () => this.openDrawer(-1);
      // 빈 칸에 다른 칸을 끌어다 놓으면 맨 뒤로
      e.addEventListener('dragover', (ev) => { if (ev.dataTransfer.types.includes('text/x-tile')) { ev.preventDefault(); e.classList.add('dragover'); } });
      e.addEventListener('dragleave', () => e.classList.remove('dragover'));
      e.addEventListener('drop', (ev) => {
        e.classList.remove('dragover');
        const a = +ev.dataTransfer.getData('text/x-tile'); if (isNaN(a) || !this.tiles[a]) return;
        ev.preventDefault(); ev.stopPropagation();
        const t = this.tiles.splice(a, 1)[0]; this.tiles.push(t);
        this.focus = this.tiles.indexOf(this.tiles[this.focus] || t); this.save(); this.render();
      });
      grid.appendChild(e);
    }
    // 아직 불러오지 않은 칸 시작 (배치가 정해진 뒤 크기에 맞는 화질로)
    requestAnimationFrame(() => {
      this.tiles.forEach(t => { if (!t.loaded) { t.loaded = true; t.player.load(Object.assign({ thumb: hq(t.item.id) }, t.item), { start: t.item.start || 0 }); } });
      this.applyAudio();
    });
    this.refreshDrawerMarks();
  },

  makeTile(t) {
    const box = h(`<div class="tileBox"><div class="thead"><div class="tt" draggable="true" title="끌어서 다른 칸에 놓으면 자리를 바꿔요"><b></b><span></span></div>
      <button class="ibtn ch" title="채팅 보기">${ic('chat')}</button>
      <button class="ibtn au" title="소리">${ic('volHigh')}</button>
      <button class="ibtn sp" title="크게 보기 (더블클릭)">${ic('spot')}</button>
      <button class="ibtn op" title="영상 보기 화면에서 열기">${ic('open')}</button>
      <button class="ibtn rp" title="다른 영상으로 바꾸기">${ic('swap')}</button>
      <button class="ibtn cl" title="닫기">${ic('close')}</button></div>
      <div class="num" title="눌러서 다른 자리로 옮기기 (칸 위쪽 제목을 끌어 다른 칸에 놓아도 돼요)"></div><div class="audInd">${ic('volHigh')}소리</div><button class="auPill"></button></div>`);
    t.box = box;
    const idx = () => this.tiles.indexOf(t);
    const p = t.player = new Player({
      mode: 'tile',
      onClick: () => { },
      onDbl: () => this.toggleSpot(idx()),
      onMuteClick: () => this.soundBtn(idx()),
      onVolume: () => this.updAudioBtns(),
      onEnded: () => { },
    });
    YtFrame.move(box, p.el, box.firstChild);
    if (TV.isTV(t.item.id)) box.querySelector('.ch').style.display = 'none';
    const upd = () => { box.querySelector('.tt b').textContent = t.item.title || ''; box.querySelector('.tt span').textContent = t.item.channel || ''; };
    upd();
    if (!t.item.title) API.get((bmActive() ? '/api/bmeta?id=' : '/api/watch?id=') + t.item.id).then(w => { t.item.title = w.title; t.item.channel = w.channel; t.item.channelId = w.channelId; upd(); this.save(); }).catch(() => { });
    box.querySelector('.au').onclick = (e) => { e.stopPropagation(); this.soundBtn(idx()); };
    box.querySelector('.auPill').onclick = (e) => { e.stopPropagation(); this.soundBtn(idx()); p.ui(); };
    box.querySelector('.ch').onclick = (e) => { e.stopPropagation(); this.toggleChat(t); };
    box.querySelector('.sp').onclick = (e) => { e.stopPropagation(); this.toggleSpot(idx()); };
    box.querySelector('.op').onclick = (e) => {
      e.stopPropagation();
      const tm = p.v.currentTime;
      p.pause();
      openVideo(t.item, { t: tm });
    };
    box.querySelector('.rp').onclick = (e) => { e.stopPropagation(); this.openDrawer(idx()); };
    box.querySelector('.cl').onclick = (e) => { e.stopPropagation(); this.remove(idx()); };
    box.addEventListener('mouseleave', () => box.classList.remove('usr'));
    box.querySelector('.num').onclick = (e) => { e.stopPropagation(); this.moveMenu(idx(), e.currentTarget); };
    // PC: 칸 위쪽(제목 줄)에 마우스를 올려도 아래 조작 막대까지 함께 보이게
    box.addEventListener('mousemove', (e) => {
      if (window.TDAndroid) return;
      box.classList.add('usr');
      if (e.target.closest('.pl')) return;
      const t = this.tiles.find(x => x.box === box); if (t && t.player) t.player.ui();
    });
    // 칸끼리 자리 바꾸기
    const tt = box.querySelector('.tt');
    tt.addEventListener('dragstart', (e) => { e.dataTransfer.setData('text/x-tile', String(idx())); e.dataTransfer.effectAllowed = 'move'; });
    box.addEventListener('dragover', (e) => { if (e.dataTransfer.types.includes('text/x-tile') || e.dataTransfer.types.includes('application/x-tubedeck')) { e.preventDefault(); box.classList.add('dragover'); } });
    box.addEventListener('dragleave', () => box.classList.remove('dragover'));
    box.addEventListener('drop', (e) => {
      box.classList.remove('dragover');
      const from = e.dataTransfer.getData('text/x-tile');
      if (from === '') return;
      e.preventDefault(); e.stopPropagation();
      const a = +from, b = idx();
      if (a === b || isNaN(a)) return;
      this.swap(a, b);
    });
  },

  // ---- 칸별 채팅 ----
  async toggleChat(t) {
    if (t.chat) { t.chat.stop(); t.chat = null; t.box.classList.remove('chatOn'); return; }
    const btn = t.box.querySelector('.ch'); btn.classList.add('busy');
    try { if (!t.w) t.w = await API.get('/api/watch?id=' + t.item.id); }
    catch (e) { btn.classList.remove('busy'); toast('채팅을 불러오지 못했습니다: ' + e.message, { err: true }); return; }
    btn.classList.remove('busy');
    if (!t.w.chatToken) { t.player.toastIn('채팅이 없는 영상입니다', 1500); return; }
    if (!t.box.isConnected) return;
    let ov = t.box.querySelector('.tileChat');
    if (!ov) { ov = h('<div class="tileChat"></div>'); t.box.appendChild(ov); }
    t.chat = makeChat({ compact: true, onClose: () => { t.chat = null; t.box.classList.remove('chatOn'); } });
    t.chat.mount(ov, t.w, t.player);
    t.box.classList.add('chatOn');
  },

  // ---- 프리셋 (자주 쓰는 멀티뷰 구성) ----
  async presets() { const p = await API.get('/api/lib/presets').catch(() => []); return Array.isArray(p) ? p : []; },
  async presetMenu(btn) {
    const list = await this.presets();
    const r = btn.getBoundingClientRect();
    const items = [{ head: '저장한 구성' }];
    if (!list.length) items.push({ label: '아직 저장한 구성이 없습니다' });
    list.forEach(p => items.push({ icon: 'deck', label: `${p.name}`, k: `${p.tiles.length}개`, fn: () => this.loadPreset(p) }));
    items.push('-', { icon: 'add', label: '지금 구성을 프리셋으로 저장', fn: () => this.savePresetDialog(list) });
    if (list.length) items.push({ icon: 'trash', label: '프리셋 정리…', fn: () => this.managePresets() });
    popMenu(r.left, r.bottom + 4, items);
  },
  savePresetDialog(list) {
    if (!this.tiles.length) { toast('멀티뷰에 영상을 먼저 넣어 주세요'); return; }
    const m = $('#modal');
    m.innerHTML = `<div class="mbox"><h2>프리셋으로 저장</h2><p>지금 멀티뷰의 영상 ${this.tiles.length}개와 배치·소리 설정을 저장합니다.</p>
      <input class="tinp" maxlength="40" placeholder="예: 아침 뉴스 4채널"><div class="acts"><button class="btn no">취소</button><button class="btn pri yes">저장</button></div></div>`;
    m.classList.add('on');
    const inp = m.querySelector('input'); setTimeout(() => inp.focus(), 30);
    const ok = async () => {
      const name = inp.value.trim() || `구성 ${list.length + 1}`;
      const p = { name, layout: this.layout, audio: this.audio, fill: this.fill, tiles: this.tiles.map(t => plainItem(t.item)), at: Date.now() };
      const next = [p].concat(list.filter(x => x.name !== name)).slice(0, 30);
      await API.send('/api/lib/presets', next);
      m.classList.remove('on'); toast(`'${name}' 프리셋을 저장했습니다`);
    };
    inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') ok(); if (e.key === 'Escape') m.classList.remove('on'); };
    m.querySelector('.no').onclick = () => m.classList.remove('on');
    m.querySelector('.yes').onclick = ok;
  },
  async managePresets() {
    const m = $('#modal');
    const draw = async () => {
      const list = await this.presets();
      m.innerHTML = `<div class="mbox"><h2>프리셋 정리</h2><div class="slLocal"></div><div class="acts"><button class="btn no">닫기</button></div></div>`;
      const box = m.querySelector('.slLocal');
      if (!list.length) box.innerHTML = '<div class="st">저장한 프리셋이 없습니다</div>';
      list.forEach((p, i) => {
        const row = h(`<div class="slRow"><span>${esc(p.name)}</span><span class="k">${p.tiles.length}개</span><button class="btn sm">${ic('trash', 'sm')}삭제</button></div>`);
        row.querySelector('button').onclick = async () => { list.splice(i, 1); await API.send('/api/lib/presets', list); draw(); };
        box.appendChild(row);
      });
      m.querySelector('.no').onclick = () => m.classList.remove('on');
    };
    m.classList.add('on'); draw();
  },
  loadPreset(p) {
    this.tiles.forEach(t => this.disposeTile(t));
    this.tiles = []; this.spot = -1; this.focus = 0;
    this.layout = p.layout || 'auto'; this.audio = p.audio || 'focus'; this.fill = !!p.fill; // 소리 표시는 프리셋과 상관없이 내가 바꿀 때까지 그대로
    (p.tiles || []).slice(0, 9).forEach(it => it && it.id && this.tiles.push({ item: Object.assign({}, it) }));
    this.save(); updateSideCounts(); this.render();
    toast(`'${p.name}' 구성을 불러왔습니다`);
  },

  setFocus(i) {
    if (i < 0 || i >= this.tiles.length) return;
    this.focus = i;
    if (this.audio !== 'focus') { this.audio = 'focus'; this.save(); }
    this.applyAudio();
    const t = this.tiles[i]; if (t.player) t.player.toastIn('🔊 이 화면 소리', 900);
  },
  // 칸의 소리 단추: 소리 나는 칸이면 끄기(→ 모두 꺼짐), 아니면 이 칸으로 소리 옮기기. '모두' 방식에선 이 칸만 켜고 끄기
  soundBtn(i) {
    const t = this.tiles[i]; if (!t || !t.player) return;
    if (this.audio === 'mix') { t.player.setMuted(!t.player.v.muted); this.updAudioBtns(); return; }
    if (this.audio === 'focus' && this.focus === i) { this.setAudio('off'); t.player.toastIn('🔇 소리 끔', 900); return; }
    this.setFocus(i);
  },
  // 위쪽 막대의 소리 방식. '한 화면만'을 누르면 마지막으로 소리 나던 칸(멈춰 있으면 재생 중인 칸)의 소리를 켬
  setAudio(m) {
    if (m === 'focus') {
      const ok = (j) => this.tiles[j] && this.tiles[j].player && !this.tiles[j].player.v.paused;
      if (!ok(this.focus)) { const j = this.tiles.findIndex((x, k) => ok(k)); if (j >= 0) this.focus = j; }
      if (this.focus >= this.tiles.length) this.focus = 0;
    }
    this.audio = m; this.applyAudio(); this.save();
  },
  toggleSpot(i) { this.spot = this.spot === i ? -1 : i; this.render(); },
  applyAudio() {
    if (!this.root) return;
    $$('.aud button[data-m]', this.root).forEach(b => b.classList.toggle('on', b.dataset.m === this.audio));
    this.applyInd();
    this.tiles.forEach((t, i) => {
      if (!t.player) return;
      if (this.audio === 'focus') t.player.setMuted(i !== this.focus);
      else if (this.audio === 'off') t.player.setMuted(true);
      else if (t.mixInit !== true) { t.mixInit = true; t.player.setMuted(false); }
    });
    if (this.audio !== 'mix') this.tiles.forEach(t => t.mixInit = false);
    this.updAudioBtns();
  },
  applyInd() {
    if (!this.root) return;
    this.root.classList.toggle('noInd', !this.showInd);
    const b = this.root.querySelector('.indB'); if (b) b.classList.toggle('on', this.showInd);
  },
  updAudioBtns() {
    this.tiles.forEach((t, i) => {
      if (!t.box || !t.player) return;
      const on = !t.player.v.muted;
      t.box.classList.toggle('aud', on && this.tiles.length > 1);
      const b = t.box.querySelector('.au'); b.classList.toggle('on', on); b.innerHTML = ic(on ? 'volHigh' : 'volOff');
      b.title = this.audio === 'mix' ? (on ? '이 화면 소리 끄기' : '이 화면 소리 켜기') : (on ? '소리 끄기 (모두 꺼짐)' : '이 화면 소리 듣기');
      // 칸 가운데 알약: 조작이 보일 때 함께 보임
      const pill = t.box.querySelector('.auPill');
      pill.classList.toggle('on', on);
      pill.innerHTML = on ? `${ic('volOff')}<span>소리 끄기</span>` : `${ic('volHigh')}<span>${this.audio === 'mix' ? '소리 켜기' : '이 화면 소리'}</span>`;
    });
  },

  key(e) {
    const k = e.key;
    if (/^[1-9]$/.test(k)) { this.setFocus(+k - 1); return true; }
    if (k === ' ') { const anyPlaying = this.tiles.some(t => t.player && !t.player.v.paused); this.tiles.forEach(t => t.player && (anyPlaying ? t.player.pause() : t.player.play())); return true; }
    if (k === 'a' || k === 'A') { this.setAudio({ focus: 'mix', mix: 'off', off: 'focus' }[this.audio] || 'focus'); toast({ focus: '소리: 한 화면만', mix: '소리: 모든 화면', off: '소리: 모두 꺼짐' }[this.audio]); return true; }
    if (k === 'f' || k === 'F') { this.root.querySelector('.fs').click(); return true; }
    if (k === 'Escape' && this.spot >= 0) { this.spot = -1; this.render(); return true; }
    const ft = this.tiles[this.focus];
    if (ft && ft.player && (k === 'ArrowLeft' || k === 'ArrowRight')) { ft.player.seek(ft.player.v.currentTime + (k === 'ArrowLeft' ? -5 : 5)); return true; }
    return false;
  },

  // ---- 영상 추가 서랍 ----
  openDrawer(target) {
    if (!this.root) this.build();
    if (document.fullscreenElement) document.exitFullscreen().catch(() => { }); // 영상 고르는 창은 전체 화면 밖에 있어서
    this.target = target; this.drawerOpen = true;
    const d = this.root.querySelector('.drawer'); d.classList.remove('off');
    const tg = d.querySelector('.target');
    tg.innerHTML = target >= 0 ? `${ic('swap', 'sm')}${target + 1}번 화면을 바꿀 영상을 고르세요 <button class="btn sm ghost" style="margin-left:auto">취소</button>` : '';
    tg.style.display = target >= 0 ? '' : 'none';
    const cb = tg.querySelector('button'); if (cb) cb.onclick = () => this.openDrawer(-1);
    this.renderDTabs(); this.loadDrawer();
    setTimeout(() => d.querySelector('.dsearch input').focus(), 50);
  },
  closeDrawer() { this.drawerOpen = false; this.target = -1; if (this.root) this.root.querySelector('.drawer').classList.add('off'); },
  renderDTabs() {
    const tabs = this.root.querySelector('.dtabs');
    const T = [['search', '검색'], ['tv', 'TV'], ['home', '추천'], ['subs', '구독'], ['later', '나중에'], ['history', '기록'], ['live', '실시간']].filter(([k]) => k !== 'tv' || S.showTV !== false);
    if (this.dtab === 'tv' && S.showTV === false) this.dtab = 'search';
    tabs.innerHTML = '';
    T.forEach(([k, l]) => { const b = h(`<button class="chip${this.dtab === k ? ' on' : ''}">${l}</button>`); b.onclick = () => { this.dtab = k; this.renderDTabs(); this.loadDrawer(); }; tabs.appendChild(b); });
  },
  async loadDrawer() {
    const list = this.root.querySelector('.dlist');
    const seq = this.dseq = (this.dseq || 0) + 1;
    list.innerHTML = '<div class="more"><div class="spinner"></div></div>';
    let items = [], note = '';
    try {
      switch (this.dtab) {
        case 'search':
          if (!this.dq) { note = '위 검색창에 검색어를 입력하세요. 유튜브 주소를 붙여 넣어도 됩니다.'; items = [...HIST.values()].slice(0, 0); break; }
          items = (await API.get('/api/search?type=video&q=' + encodeURIComponent(this.dq))).items; break;
        case 'tv': items = await TV.drawerItems(); break;
        case 'live': items = (await API.get('/api/search?feat=live&q=' + encodeURIComponent(this.dq || '라이브'))).items; break;
        case 'home': items = (await API.get('/api/home' + (ACCT.loggedIn && S.personalHome ? '' : '?guest=1'))).items; break;
        case 'subs':
          if (ACCT.loggedIn) items = (await API.get('/api/feed?kind=subs')).items;
          else if (LSUBS.length) items = (await API.get('/api/localsubs')).items;
          else note = '구독한 채널이 없습니다.';
          break;
        case 'later': items = [...LATER.values()].map(x => Object.assign({ type: 'video' }, x)); if (!items.length) note = '나중에 볼 동영상이 없습니다.'; break;
        case 'history': items = [...HIST.values()].reverse().map(x => Object.assign({ type: 'video' }, x)); if (!items.length) note = '시청 기록이 없습니다.'; break;
      }
    } catch (e) { note = e.message; }
    if (seq !== this.dseq) return;
    list.innerHTML = note ? `<div class="sideNote" style="padding:20px 8px">${esc(note)}</div>` : '';
    items.filter(i => (i.type === 'video' || !i.type) && allowed(i)).forEach(it => {
      const tv = it._tv; delete it._tv;
      if (!tv) remember(it);
      const el = tv ? h(`<div class="dItem tvD" data-id="${esc(it.id)}">${TV.logo(tv, 'sm')}<div class="mt"><div class="ttl">${esc(tv.name)}</div><div class="ch">${esc(tv.group + ' · ' + tv.desc)}</div></div><button class="add">${ic('add')}</button></div>`)
        : h(`<div class="dItem" data-id="${esc(it.id)}">${thumbHTML(it, { noHov: true })}<div class="mt"><div class="ttl">${esc(it.title)}</div><div class="ch">${esc(it.channel || '')}</div><div class="st" style="font-size:12px">${statsLine(it)}</div></div><button class="add">${ic('add')}</button></div>`);
      el.onclick = () => this.pick(it);
      el.draggable = true;
      el.addEventListener('dragstart', (e) => e.dataTransfer.setData('application/x-tubedeck', JSON.stringify(plainItem(it))));
      list.appendChild(el);
    });
    this.refreshDrawerMarks();
  },
  pick(it) {
    if (this.target >= 0 && this.target < this.tiles.length) { this.add(it, true, this.target); this.openDrawer(-1); return; }
    if (this.tiles.some(t => t.item.id === it.id)) { toast('이미 들어 있는 영상입니다'); return; }
    this.add(it, true);
  },
  refreshDrawerMarks() {
    if (!this.root) return;
    const ids = new Set(this.tiles.map(t => t.item.id));
    $$('.dItem', this.root).forEach(d => { const on = ids.has(d.dataset.id); d.classList.toggle('inDeck', on); d.querySelector('.add').innerHTML = ic(on ? 'check' : 'add'); });
  },
};
