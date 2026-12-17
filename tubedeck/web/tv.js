'use strict';
// ============ 실시간 TV ============
// 방송사 공식 생방송 + 방송사 공식 유튜브 24시간 라이브

const TV = {
  list: null, player: null, cur: null, view: null, keyH: null, auth: { sites: {} }, pollT: null,
  SITES: [['mbc', 'MBC'], ['sbs', 'SBS']],
  GROUPS: ['지상파', '종합편성', '뉴스', '케이블', '24시간 정주행'],

  async channels(reload) {
    if (!this.list || reload) this.list = await API.get('/api/tv' + (reload === 'refresh' ? '?refresh=1' : ''));
    return this.list;
  },
  byId(id) { return (this.list || []).find(c => c.id === id); },
  isTV(id) { return typeof id === 'string' && id.startsWith('tv:'); },
  item(c) { const it = { id: 'tv:' + c.id, title: c.name, channel: '실시간 TV', type: 'video', live: true }; META.set(it.id, it); return it; },

  logo(c, cls = '') {
    return `<div class="tvLogo c-${esc(c.color)} ${cls}"><b>${esc(c.brand)}</b>${c.tag ? `<span>${esc(c.tag)}</span>` : ''}</div>`;
  },

  // 채널 목록 화면 (#/tv)
  async home(v) {
    v.innerHTML = '<div class="more"><div class="spinner"></div></div>';
    const [list] = await Promise.all([this.channels(true), this.loadAuth()]);
    v.innerHTML = '';
    const head = h(`<div class="tvHead"><h2>${ic('tv')}실시간 TV</h2><div class="sub">방송사가 인터넷으로 무료 공개하는 생방송과 방송사 공식 유튜브 24시간 라이브예요. 카드를 누르면 바로 보고, 오른쪽 + 로 멀티뷰에 넣을 수 있어요.</div></div>`);
    v.appendChild(head);
    v.appendChild(this.loginBar());
    this.GROUPS.forEach(g => {
      const chs = list.filter(c => c.group === g); if (!chs.length) return;
      const sec = h(`<div class="tvSec"><h3>${esc(g)}</h3><div class="tvGrid"></div></div>`);
      if (g === '24시간 정주행') {
        const hd = sec.querySelector('h3'); hd.classList.add('tvH3');
        hd.insertAdjacentHTML('beforeend', `<span class="note">방송사가 수시로 바꿔 운영해서, 지금 방송 중인 것만 그때그때 모아 보여 줘요</span><button class="btn sm ghost rf">${ic('refresh', 'sm')}새로 찾기</button>`);
        hd.querySelector('.rf').onclick = async (e) => { e.currentTarget.disabled = true; await this.channels('refresh'); route(true); };
      }
      const grid = sec.querySelector('.tvGrid');
      chs.forEach(c => grid.appendChild(this.card(c)));
      v.appendChild(sec);
    });
    v.appendChild(h(`<div class="sideNote" style="padding:6px 4px 30px">스포츠 중계 등 일부 프로그램은 방송사 사정으로 인터넷 방송이 막힐 수 있어요.</div>`));
  },
  card(c) {
    const lock = c.login && !this.auth.sites[c.login] ? `<i class="tvLock">${c.login === 'kbs' ? '로그인 필요' : '미리보기'}</i>` : '';
    const el = h(`<div class="tvCard" title="${esc(c.name)} 보기">${this.logo(c)}<div class="tvMeta"><b>${esc(c.name)}${lock}</b><span>${esc(c.desc)}</span></div><button class="ibtn add" title="멀티뷰에 넣기">${ic('add')}</button></div>`);
    el.onclick = () => go('#/tv/' + c.id);
    el.querySelector('.add').onclick = (e) => { e.stopPropagation(); Deck.add(this.item(c)); };
    el.draggable = true;
    el.addEventListener('dragstart', (e) => e.dataTransfer.setData('application/x-tubedeck', JSON.stringify(this.item(c))));
    return el;
  },

  // 채널 보기 화면 (#/tv/<id>)
  async show(v, id) {
    const list = await this.channels();
    let c = this.byId(id);
    if (!c && /^(y[\w-]{11}|kbsnvod\d+)$/.test(id)) {   // 목록이 바뀌어 없어진 정주행 채널 (멀티뷰·작은 창에서 열 때)
      const m = META.get('tv:' + id) || {};
      c = { id, name: m.title || '24시간 라이브', group: '24시간 정주행', desc: '지난 목록의 채널', brand: id[0] === 'y' ? 'LIVE' : 'KBS', tag: '24H', color: id[0] === 'y' ? 'yt' : 'kbs' };
    }
    if (!c) { v.appendChild(emptyBox('info', '없는 채널입니다', '목록이 바뀌었을 수 있어요. 실시간 TV 목록에서 다시 골라 주세요.')); return; }
    if (Watch.cur) Watch.close();
    v.className = 'view full';
    v.innerHTML = `<div class="tvWatch"><div class="tvMain"><div class="tvSlot"></div>
      <div class="tvBar">${this.logo(c, 'sm')}<div class="tvT"><b></b><span></span></div>
        <button class="btn sm prev" title="이전 채널 (PageUp)">${ic('expandLess', 'sm')}이전</button>
        <button class="btn sm next" title="다음 채널 (PageDown)">${ic('expandMore', 'sm')}다음</button>
        <button class="btn sm mw" title="PIP 작은 창으로 (다른 프로그램 위에)">${ic('pip', 'sm')}작은 창</button>
        <button class="btn sm dk" title="멀티뷰에 넣기">${ic('deck', 'sm')}멀티뷰</button>
        <button class="btn sm ls" title="채널 목록">${ic('tv', 'sm')}전체 채널</button></div><div class="tvAuthLine"></div></div>
      <div class="tvSide"></div></div>`;
    this.view = v;
    if (!this.player) this.player = new Player({ mode: 'main', onTheater: () => { }, onNext: () => this.step(1), onPreviewEnd: () => this.renderAuthLine() });
    const p = this.player;
    v.querySelector('.tvSlot').appendChild(p.el);
    const b = p.$('.b-next'); if (b) b.title = '다음 채널';
    v.querySelector('.tvT b').textContent = c.name;
    v.querySelector('.tvT span').textContent = c.group + ' · ' + c.desc;
    document.title = c.name + ' - TubeDeck';
    v.querySelector('.prev').onclick = () => this.step(-1);
    v.querySelector('.next').onclick = () => this.step(1);
    v.querySelector('.mw').onclick = () => p.togglePiP();
    v.querySelector('.dk').onclick = () => Deck.add(this.item(c));
    v.querySelector('.ls').onclick = () => go('#/tv');
    // 오른쪽: 채널 바꾸기
    const side = v.querySelector('.tvSide');
    this.GROUPS.forEach(g => {
      const chs = list.filter(x => x.group === g); if (!chs.length) return;
      side.appendChild(h(`<div class="tvSG">${esc(g)}</div>`));
      chs.forEach(x => {
        const r = h(`<div class="tvRow${x.id === c.id ? ' on' : ''}">${this.logo(x, 'xs')}<div><b>${esc(x.name)}</b><span>${esc(x.desc)}</span></div></div>`);
        r.onclick = () => go('#/tv/' + x.id);
        side.appendChild(r);
      });
    });
    requestAnimationFrame(() => { const on = side.querySelector('.tvRow.on'); if (on) on.scrollIntoView({ block: 'center' }); });
    this.curCh = c; this.loadAuth().then(() => this.renderAuthLine());
    if (this.cur !== c.id || !p.info || p.$('.err').classList.contains('on')) {
      this.cur = c.id;
      p.load({ id: 'tv:' + c.id, title: c.name, thumb: '' });
    }
    p.el.focus({ preventScroll: true });
    if (!this.keyH) {
      this.keyH = (e) => {
        if (!this.view || !this.view.isConnected || e.target.tagName === 'INPUT') return;
        if (e.key === 'PageUp') { e.preventDefault(); this.step(-1); }
        else if (e.key === 'PageDown') { e.preventDefault(); this.step(1); }
      };
      document.addEventListener('keydown', this.keyH);
    }
  },
  step(d) {
    const l = this.list || []; const i = l.findIndex(x => x.id === this.cur);
    if (i < 0) return;
    go('#/tv/' + l[(i + d + l.length) % l.length].id);
  },
  stop() { if (this.player) this.player.stop(); this.cur = null; },

  // ---- 방송사 로그인 (MBC·SBS 본방송, KBS 드라마·Joy) ----
  async loadAuth() { try { this.auth = await API.get('/api/tv/login'); } catch (e) { } return this.auth; },
  loginBar() {
    const bar = h(`<div class="tvLogin"><b>${ic('lock', 'sm')}방송사 로그인</b><span class="d">로그인하지 않아도 MBC·SBS는 미리보기로 볼 수 있어요. 무료 회원으로 로그인하면 끝까지 볼 수 있어요.</span><div class="chs"></div></div>`);
    this.loginBarEl = bar; this.renderLoginBar();
    return bar;
  },
  renderLoginBar() {
    const bar = this.loginBarEl; if (!bar) return;
    const box = bar.querySelector('.chs'); box.innerHTML = '';
    const a = this.auth || { sites: {} };
    this.SITES.forEach(([k, n]) => {
      const on = !!(a.sites || {})[k], busy = a.site === k && (a.phase === 'window' || a.phase === 'reading');
      const b = h(`<button class="chip tvSiteChip${on ? ' on' : ''}">${on ? ic('check', 'sm') : ''}${n} ${busy ? '로그인 중…' : on ? '로그인됨' : '로그인'}</button>`);
      b.onclick = (e) => on ? popMenu(e.clientX, e.clientY, [{ label: n + ' 다시 로그인', icon: 'refresh', fn: () => this.login(k) }, { label: n + ' 로그아웃', icon: 'logout', fn: () => this.logout(k) }]) : this.login(k);
      box.appendChild(b);
    });
    if (a.phase === 'window' || a.phase === 'reading' || a.phase === 'error') {
      const m = h(`<div class="msg${a.phase === 'error' ? ' err' : ''}">${esc(a.msg || '')}</div>`);
      if (a.phase === 'window') { const d = h(`<button class="btn sm">로그인 완료</button>`); d.onclick = () => fetch('/api/tv/login/done', { method: 'POST' }); m.appendChild(d); }
      box.appendChild(m);
    }
  },
  renderAuthLine() {
    const v = this.view, c = this.curCh; if (!v || !v.isConnected || !c) return;
    const line = v.querySelector('.tvAuthLine'); if (!line) return;
    line.innerHTML = '';
    if (!c.login) return;
    const n = { kbs: 'KBS', mbc: 'MBC', sbs: 'SBS' }[c.login];
    const on = !!(this.auth.sites || {})[c.login];
    const a = this.auth, busy = a.site === c.login && (a.phase === 'window' || a.phase === 'reading');
    line.appendChild(h(`<span>${on ? `${ic('check', 'sm')}${n} 로그인됨` : `${ic('lock', 'sm')}${n}에 로그인하지 않아 ${c.login === 'kbs' ? '볼 수 없어요' : '미리보기만 나와요'}`}</span>`));
    if (busy) line.appendChild(h(`<span class="dim">${esc(a.msg || '')}</span>`));
    if (!on) { const b = h(`<button class="btn sm">${busy ? '로그인 창 보기' : n + ' 로그인'}</button>`); b.onclick = () => this.login(c.login); line.appendChild(b); }
    if (busy && a.phase === 'window') { const d = h(`<button class="btn sm ghost">로그인 완료</button>`); d.onclick = () => fetch('/api/tv/login/done', { method: 'POST' }); line.appendChild(d); }
  },
  async login(site) {
    if (window.__REMOTE) { toast('방송사 로그인·로그아웃은 PC의 TubeDeck에서 해 주세요. 로그인 상태는 폰에도 그대로 보여요.'); return; }
    try { this.auth = await API.send('/api/tv/login?site=' + site, {}); } catch (e) { toast(e.message, { err: true }); return; }
    toast('열린 창에서 로그인한 뒤 그 창을 닫아 주세요');
    this.renderLoginBar(); this.renderAuthLine();
    clearInterval(this.pollT);
    this.pollT = setInterval(async () => {
      await this.loadAuth();
      this.renderLoginBar(); this.renderAuthLine();
      const ph = this.auth.phase;
      if (ph === 'done' || ph === 'error' || ph === 'idle') {
        clearInterval(this.pollT); this.pollT = null;
        if (ph === 'done') {
          toast(this.auth.msg || '로그인했습니다');
          this.list = null;
          if (this.view && this.view.isConnected && this.curCh && this.curCh.login === site) { this.cur = null; route(true); }
          else if (location.hash === '#/tv') route(true);
        } else if (ph === 'error') toast(this.auth.msg, { err: true });
      }
    }, 1500);
  },
  async logout(site) {
    if (window.__REMOTE) { toast('방송사 로그인·로그아웃은 PC의 TubeDeck에서 해 주세요. 로그인 상태는 폰에도 그대로 보여요.'); return; }
    try { this.auth = await API.send('/api/tv/logout?site=' + site, {}); } catch (e) { }
    toast('로그아웃했습니다'); this.list = null; route(true);
  },
  leave() { if (this.cur) this.stop(); this.view = null; },

  // 멀티뷰 오른쪽 목록 'TV' 탭
  drawerItems() {
    return this.channels().then(l => l.map(c => Object.assign(this.item(c), { _tv: c })));
  },
};
