'use strict';
// ============ 실시간 채팅 / 채팅 다시보기 ============

// 영상 화면 하나에 채팅 하나. 멀티뷰 칸마다 따로 만들 수 있게 공통 동작을 원형으로 둔다.
function makeChat(opt = {}) { return Object.assign(Object.create(ChatProto), { gen: 0, opt }); }
const ChatProto = {
  mount(side, w, player) {
    this.stop();
    const gen = ++this.gen;
    this.w = w; this.player = player; this.replay = !!w.chatReplay;
    this.seen = new Set(); this.queue = []; this.sendParams = null; this.inputChecked = false; this.token = w.chatToken; this.baseToken = w.chatToken;
    const compact = !!this.opt.compact;
    const open = compact || S.chatOpen !== false;
    const box = this.box = h(`<div class="chatBox${open ? '' : ' closed'}${compact ? ' compact' : ''}">
      <div class="chatHead"><b>${this.replay ? '채팅 다시보기' : '실시간 채팅'}</b><div class="dd chatMode"></div><div style="flex:1"></div>
        ${compact ? `<button class="ibtn cx" title="채팅 닫기">${ic('close')}</button>` : `<button class="ibtn tg" title="채팅 접기/펴기">${ic(open ? 'expandLess' : 'expandMore')}</button>`}</div>
      <div class="chatList"></div>
      <button class="chatNew">${ic('expandMore', 'sm')}새 채팅</button>
      <div class="chatFoot"><span class="cfMsg">${this.replay ? '지난 라이브의 채팅입니다' : ACCT.loggedIn ? '채팅 입력 준비 중…' : '로그인하면 채팅을 쓸 수 있습니다'}</span> · <a href="#" class="yt">유튜브에서 열기</a></div>
      <div class="chatInput" style="display:none">${ACCT.avatar ? `<img src="${esc(ACCT.avatar)}">` : ''}<input maxlength="200" placeholder="채팅 입력… (Enter로 보내기)"><span class="cnt"></span><button class="ibtn send" title="보내기">${ic('fwd')}</button></div>
    </div>`);
    side.insertBefore(box, side.firstChild);
    this.list = box.querySelector('.chatList');
    if (compact) { box.querySelector('.cx').onclick = (e) => { e.stopPropagation(); this.stop(); this.opt.onClose && this.opt.onClose(); }; box.addEventListener('click', e => e.stopPropagation()); box.addEventListener('dblclick', e => e.stopPropagation()); }
    else box.querySelector('.tg').onclick = () => {
      const c = box.classList.toggle('closed'); S.chatOpen = !c; saveSettings({ chatOpen: !c });
      box.querySelector('.tg').innerHTML = ic(c ? 'expandMore' : 'expandLess');
      if (!c) this.scrollEnd(true);
    };
    box.querySelector('.yt').onclick = (e) => { e.preventDefault(); window.open('https://www.youtube.com/live_chat?v=' + w.id, '_blank'); };
    if (!ACCT.loggedIn && !this.replay) {
      const m = box.querySelector('.cfMsg'); m.innerHTML = '<a href="#" class="li">로그인</a>하면 채팅을 쓸 수 있습니다';
      m.querySelector('.li').onclick = (e) => { e.preventDefault(); Login.open(); };
    }
    const inp = box.querySelector('.chatInput input'), cnt = box.querySelector('.chatInput .cnt');
    inp.addEventListener('input', () => { cnt.textContent = inp.value.length > 150 ? (200 - inp.value.length) : ''; });
    inp.addEventListener('keydown', (e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); this.send(); } });
    box.querySelector('.chatInput .send').onclick = () => this.send();
    const nb = box.querySelector('.chatNew');
    nb.onclick = () => this.scrollEnd(true);
    this.list.addEventListener('scroll', () => { if (this.atBottom()) nb.classList.remove('on'); });
    if (this.replay) this.replayLoop(gen); else this.liveLoop(gen);
  },

  stop() { this.gen++; clearTimeout(this.t); clearInterval(this.tick); if (this.box) this.box.remove(); this.box = null; },

  atBottom() { const l = this.list; return l.scrollHeight - l.scrollTop - l.clientHeight < 60; },
  scrollEnd(force) {
    if (!this.list) return;
    if (force || this.stick) { this.list.scrollTop = this.list.scrollHeight; this.box.querySelector('.chatNew').classList.remove('on'); }
  },

  render(m) {
    const runs = (m.runs || []).map(r => r.e ? `<img class="emo" src="${esc(r.e)}" alt="${esc(r.a || '')}" title="${esc(r.a || '')}">` : esc(r.t)).join('');
    const cls = m.owner ? 'own' : m.mod ? 'mod' : m.member ? 'mem' : '';
    if (m.kind === 'paid' || m.kind === 'sticker') {
      return h(`<div class="cmsg paid" style="--pc:${esc(m.color || '#1e88e5')}"><div class="ph"><img src="${esc(m.avatar || '')}"><div><b>${esc(m.author)}</b><div class="amt">${esc(m.paid || '')}</div></div></div>${runs ? `<div class="pt">${runs}</div>` : ''}</div>`);
    }
    if (m.kind === 'member') {
      return h(`<div class="cmsg member"><img src="${esc(m.avatar || '')}"><div><b class="mem">${esc(m.author)}</b> <span>${runs || '새 멤버'}</span></div></div>`);
    }
    return h(`<div class="cmsg"><img src="${esc(m.avatar || '')}" loading="lazy"><div><span class="au ${cls}">${esc(m.author)}${m.verified ? ' ✓' : ''}</span>${runs}</div></div>`);
  },

  append(msgs) {
    if (!this.list) return;
    this.stick = this.atBottom();
    const frag = document.createDocumentFragment();
    let n = 0;
    for (const m of msgs) {
      if (this.seen.has(m.id)) continue;
      this.seen.add(m.id); frag.appendChild(this.render(m)); n++;
    }
    if (!n) return;
    this.list.appendChild(frag);
    while (this.list.children.length > 300) this.list.firstChild.remove();
    if (this.stick) this.scrollEnd(true);
    else this.box.querySelector('.chatNew').classList.add('on');
  },

  setModes(modes, gen) {
    const dd = this.box && this.box.querySelector('.chatMode');
    if (!dd || !modes || !modes.length || dd.dataset.done) return;
    dd.dataset.done = '1';
    const cur = modes.find(m => m.selected) || modes[0];
    dd.innerHTML = `<button>${esc(cur.title)}${ic('expandMore', 'sm')}</button>`;
    dd.firstChild.onclick = (e) => {
      e.stopPropagation(); const r = dd.getBoundingClientRect();
      popMenu(r.left, r.bottom + 4, modes.map(m => ({ label: m.title, on: m === cur, fn: () => {
        if (!m.token) return;
        this.list.innerHTML = ''; this.seen.clear(); this.queue = [];
        dd.dataset.done = ''; this.token = m.token; this.baseToken = m.token;
        const g = ++this.gen; clearTimeout(this.t); clearInterval(this.tick);
        if (this.replay) this.replayLoop(g); else this.liveLoop(g);
      } })));
    };
  },

  // 실시간: 받은 다음 토큰으로 계속 이어 받기
  async liveLoop(gen) {
    if (gen !== this.gen || !this.token) return;
    let wait = 3000;
    try {
      const d = await API.get('/api/chat?token=' + encodeURIComponent(this.token));
      if (gen !== this.gen) return;
      this.setModes(d.modes, gen);
      this.setInput(d);
      this.append(d.messages || []);
      if (d.cont) this.token = d.cont;
      wait = Math.min(Math.max(d.timeoutMs || 3000, 1000), 6000);
      if (!this.list.children.length && !(d.messages || []).length) this.empty('채팅을 기다리는 중…');
    } catch (e) {
      wait = 8000;
      if (!this.list.children.length) this.empty('채팅을 불러오지 못했습니다: ' + e.message);
    }
    this.t = setTimeout(() => this.liveLoop(gen), wait);
  },
  // 입력창: 로그인 계정이 쓸 수 있는 방송일 때만
  setInput(d) {
    if (!this.box || this.replay || !ACCT.loggedIn || this.opt.compact) return;
    const ci = this.box.querySelector('.chatInput'), m = this.box.querySelector('.cfMsg');
    if (d.sendParams) { this.sendParams = d.sendParams; ci.style.display = ''; m.textContent = ACCT.name ? ACCT.name + ' 계정으로 채팅합니다' : '로그인 계정으로 채팅합니다'; }
    else if (d.restricted) { ci.style.display = 'none'; m.textContent = d.restricted; }
    else if (!this.sendParams && !this.inputChecked) { ci.style.display = 'none'; m.textContent = '이 방송은 채팅을 쓸 수 없습니다'; }
    this.inputChecked = true;
  },
  async send() {
    const inp = this.box && this.box.querySelector('.chatInput input');
    if (!inp) return;
    const text = inp.value.trim();
    if (!text || !this.sendParams || this.sending) return;
    this.sending = true; inp.disabled = true;
    try {
      const r = await API.send('/api/chat/send', { Params: this.sendParams, Text: text });
      inp.value = ''; this.box.querySelector('.chatInput .cnt').textContent = '';
      if (r && r.message) { this.append([r.message]); this.scrollEnd(true); }
    } catch (e) { toast('채팅을 보내지 못했습니다: ' + e.message, { err: true }); }
    this.sending = false; inp.disabled = false; inp.focus();
  },
  empty(msg) { if (this.list && !this.list.querySelector('.cmsg')) this.list.innerHTML = `<div class="chatEmpty">${esc(msg)}</div>`; },

  // 다시보기: 영상 시간에 맞춰 보여 줌
  replayLoop(gen) {
    let lastT = -1, fetching = false;
    const fetchAt = async (fromBase) => {
      if (fetching) return; fetching = true;
      const off = Math.floor((this.player.v.currentTime || 0) * 1000);
      try {
        const d = await API.get('/api/chat?replay=1&offset=' + off + '&token=' + encodeURIComponent(fromBase ? this.baseToken : this.token));
        if (gen !== this.gen) return;
        this.setModes(d.modes, gen);
        const have = new Set(this.queue.map(m => m.id));
        for (const m of d.messages || []) if (!this.seen.has(m.id) && !have.has(m.id)) this.queue.push(m);
        this.queue.sort((a, b) => a.offset - b.offset);
        this.token = d.cont || '';
      } catch (e) { }
      fetching = false;
    };
    fetchAt(true);
    this.tick = setInterval(() => {
      if (gen !== this.gen) return clearInterval(this.tick);
      const t = (this.player.v.currentTime || 0) * 1000;
      if (lastT >= 0 && (t < lastT - 2000 || t > lastT + 15000)) {
        // 크게 이동함: 처음부터 다시
        this.list.innerHTML = ''; this.seen.clear(); this.queue = [];
        fetchAt(true);
      }
      lastT = t;
      const due = [];
      while (this.queue.length && this.queue[0].offset <= t) due.push(this.queue.shift());
      if (due.length) { const ch = this.list.querySelector('.chatEmpty'); if (ch) ch.remove(); this.append(due.slice(-80)); }
      const lastOff = this.queue.length ? this.queue[this.queue.length - 1].offset : 0;
      if (this.token && (this.queue.length < 20 || lastOff < t + 8000)) fetchAt(false);
    }, 300);
  },
};
const Chat = makeChat();
