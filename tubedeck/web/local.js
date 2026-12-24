'use strict';
// ============ 내 동영상 (PC의 동영상 보기·관리) ============

const LV_EXT = /\.(mp4|m4v|mkv|avi|wmv|mov|flv|webm|mpg|mpeg|ts|m2ts|mts|3gp|vob|asf|divx|ogv|rm|rmvb|f4v)$/i;

const LV = {
  data: null, ctx: [], player: null, cur: null, view: null, keyH: null, saveT: null, pollT: null,
  filter: 'all', sort: 'added', q: '',

  isLV(id) { return typeof id === 'string' && id.startsWith('lv:'); },
  short(id) { return String(id).replace(/^lv:/, ''); },
  thumb(id) { return '/lv/thumb/' + this.short(id) + '.jpg'; },
  async load(tools) { this.data = await API.get('/api/local' + (tools ? '?tools=1' : '')); return this.data; },
  item(id) { const s = this.short(id); return (this.data && this.data.items || []).find(x => this.short(x.id) === s); },
  asItem(x) { return { id: x.id, title: x.name.replace(/\.[^.]+$/, ''), channel: '내 동영상', thumb: this.thumb(x.id), type: 'video', duration: x.dur ? fmtTime(x.dur) : '' }; },
  open(id, opt = {}) { if (opt.ctx) this.ctx = opt.ctx.map(x => this.short(x)); go('#/lv/' + this.short(id) + (opt.t !== undefined ? '?t=' + Math.floor(opt.t) : '')); },
  size(b) { return b > 1e9 ? (b / 1e9).toFixed(1) + 'GB' : (b / 1e6).toFixed(0) + 'MB'; },
  folderName(p) { return (p || '').split(/[\\/]/).filter(Boolean).pop() || p; },

  // ---- 목록 화면 (#/local) ----
  async home(v) {
    this.view = null;
    v.innerHTML = '<div class="more"><div class="spinner"></div></div>';
    await this.load(true);
    this.homeEl = v;
    this.renderHome();
    // 탐색기 오른쪽 클릭 '내 동영상에 추가'로 들어온 경우
    const q = new URLSearchParams((location.hash.split('?')[1]) || '');
    if (q.has('added')) {
      const nf = +q.get('added') || 0, nd = +q.get('folders') || 0;
      toast([nf ? `동영상 ${nf}개` : '', nd ? `폴더 ${nd}개(안의 동영상 포함)` : ''].filter(Boolean).join(', ') + '를 내 동영상에 추가했습니다');
      history.replaceState(null, '', '#/local');
    }
  },
  renderHome() {
    const v = this.homeEl; if (!v || !v.isConnected) return;
    const d = this.data, all = d.items || [];
    v.innerHTML = '';
    const head = h(`<div class="lvHead"><h2>${ic('library')}내 동영상</h2>
      <div class="lvBtns"><button class="btn pick">${ic('add', 'sm')}파일 열기</button><button class="btn fold">${ic('folder', 'sm')}폴더 추가</button><button class="btn ghost rs" title="보관 폴더를 다시 읽기">${ic('refresh', 'sm')}<span class="lbl">새로 읽기</span></button></div></div>`);
    head.querySelector('.pick').onclick = async () => { const r = await API.send('/api/local/pick?lib=1', {}); if (r && r.ids && r.ids.length) { toast(r.ids.length + '개를 추가했습니다'); await this.load(); this.renderHome(); } };
    head.querySelector('.fold').onclick = async () => { const r = await API.send('/api/local/folder', { Pick: true }).catch(e => toast(e.message, { err: true })); if (r && !r.cancel) { this.data = r; this.renderHome(); toast('폴더를 추가했습니다'); } };
    head.querySelector('.rs').onclick = async (e) => { e.currentTarget.disabled = true; this.data = await API.get('/api/local/rescan'); this.renderHome(); };
    v.appendChild(head);
    // 도구(ffmpeg) 상태
    const t = d.tools || {};
    if (t.busy || t.err) {
      v.appendChild(h(`<div class="lvTool${t.err ? ' err' : ''}">${t.busy ? '<div class="spinner" style="width:16px;height:16px"></div>' : ic('error', 'sm')}<span>${esc(t.err || t.status || '동영상 도구 준비 중…')}</span><span class="d">${t.busy ? '썸네일·재생 시간과 예전 형식(AVI·WMV 등) 재생에 필요해요. 처음 한 번만 받습니다.' : ''}</span></div>`));
      clearTimeout(this.pollT);
      this.pollT = setTimeout(async () => { if (this.homeEl && this.homeEl.isConnected) { await this.load(); this.renderHome(); } }, 2000);
    } else if (all.some(x => !x.probed)) {
      clearTimeout(this.pollT);
      this.pollT = setTimeout(async () => { if (this.homeEl && this.homeEl.isConnected && !this.busy) { await this.load(); this.renderHome(); } }, 3000);
    }
    if (!all.length) {
      v.appendChild(h(`<div class="lvDrop big">${ic('folder')}<b>동영상 파일이나 폴더를 여기에 끌어다 놓으세요</b><span>목록에 추가되고, 누르면 바로 재생됩니다. [폴더 추가]로 보관 폴더를 등록하면 새 파일도 자동으로 들어옵니다.<br>MP4·MKV는 그대로, AVI·WMV·FLV·MPG 같은 예전 형식은 보면서 변환해 재생합니다.</span></div>`));
      return;
    }
    // 걸러 보기
    const fl = h('<div class="chips lvChips"></div>');
    const cnt = (f) => all.filter(f).length;
    const chips = [['all', '전체', all.filter(x => x.lib).length], ['cont', '이어서 보기', cnt(x => x.pos > 5 && !x.watched)], ['new', '안 본 것', cnt(x => x.lib && !x.watched && !(x.pos > 5))], ['recent', '최근 연 파일', cnt(x => !x.lib)]];
    (d.folders || []).forEach(f => chips.push(['f:' + f, this.folderName(f), cnt(x => x.folder === f)]));
    chips.forEach(([k, n, c]) => {
      if (c === 0 && k !== 'all' && !k.startsWith('f:')) return;
      const b = h(`<button class="chip${this.filter === k ? ' on' : ''}">${esc(n)} <span class="n">${c}</span></button>`);
      b.onclick = () => { this.filter = k; this.renderHome(); };
      if (k.startsWith('f:')) b.oncontextmenu = b.ondblclick = (e) => { e.preventDefault(); this.folderMenu(k.slice(2), e); };
      if (k.startsWith('f:')) b.title = k.slice(2) + ' (오른쪽 클릭: 폴더 메뉴)';
      fl.appendChild(b);
    });
    v.appendChild(fl);
    const bar = h(`<div class="lvBar"><input class="lvQ" placeholder="이름으로 찾기" value="${esc(this.q)}"><select class="lvSort">
      ${[['added', '추가한 순'], ['name', '이름순'], ['date', '파일 날짜순'], ['size', '크기순'], ['dur', '길이순'], ['last', '최근 본 순']].map(([k, n]) => `<option value="${k}"${this.sort === k ? ' selected' : ''}>${n}</option>`).join('')}</select>
      ${this.filter.startsWith('f:') ? `<button class="btn sm ghost fm">${ic('more', 'sm')}폴더 메뉴</button>` : ''}<span class="lvHint">${ic('add', 'sm')}파일·폴더를 이 화면에 끌어다 놓으면 추가됩니다</span></div>`);
    bar.querySelector('.lvQ').oninput = (e) => { this.q = e.target.value; this.renderGrid(); };
    bar.querySelector('.lvSort').onchange = (e) => { this.sort = e.target.value; this.renderGrid(); };
    const fm = bar.querySelector('.fm'); if (fm) fm.onclick = (e) => this.folderMenu(this.filter.slice(2), e);
    v.appendChild(bar);
    this.gridEl = h('<div class="lvGrid"></div>');
    v.appendChild(this.gridEl);
    this.renderGrid();
  },
  list() {
    const all = (this.data && this.data.items) || [];
    const f = this.filter, q = this.q.trim().toLowerCase();
    let l = all.filter(x => f === 'all' ? x.lib : f === 'cont' ? x.pos > 5 && !x.watched : f === 'new' ? x.lib && !x.watched && !(x.pos > 5) : f === 'recent' ? !x.lib : f.startsWith('f:') ? x.folder === f.slice(2) : true);
    if (q) l = l.filter(x => x.name.toLowerCase().includes(q) || x.path.toLowerCase().includes(q));
    const nat = (a, b) => a.localeCompare(b, 'ko', { numeric: true, sensitivity: 'base' });
    const S2 = { added: (a, b) => b.added - a.added, name: (a, b) => nat(a.path, b.path), date: (a, b) => b.mtime - a.mtime, size: (a, b) => b.size - a.size, dur: (a, b) => (b.dur || 0) - (a.dur || 0), last: (a, b) => (b.last || 0) - (a.last || 0) };
    if (f === 'cont' && this.sort === 'added') l.sort(S2.last); else l.sort(S2[this.sort] || S2.added);
    return l;
  },
  renderGrid() {
    const g = this.gridEl; if (!g) return;
    g.innerHTML = '';
    const l = this.list();
    if (!l.length) { g.appendChild(h(`<div class="sideNote" style="padding:30px 4px">${this.q ? '찾는 이름의 동영상이 없습니다' : '이 목록에 동영상이 없습니다'}</div>`)); return; }
    const ctx = l.map(x => x.id);
    l.forEach(x => g.appendChild(this.card(x, ctx)));
  },
  card(x, ctx) {
    const p = x.dur && x.pos ? Math.min(1, x.pos / x.dur) : 0;
    const res = x.h ? (x.h >= 2000 ? '4K' : x.h >= 1000 ? '1080p' : x.h >= 700 ? '720p' : x.h + 'p') : '';
    const el = h(`<div class="lvCard${x.missing ? ' missing' : ''}" title="${esc(x.path)}">
      <div class="thumb"><img loading="lazy" src="${this.thumb(x.id)}" onerror="this.classList.add('noimg')"><div class="ph">${ic('library')}</div>
        ${x.dur ? `<span class="dur">${fmtTime(x.dur)}</span>` : ''}${x.watched ? '<span class="lvW">다 봄</span>' : ''}${!x.direct && x.probed ? '<span class="lvC">변환 재생</span>' : ''}
        ${p > 0.01 ? `<div class="prog"><i style="width:${p * 100}%"></i></div>` : ''}</div>
      <div class="meta"><div class="ttl">${esc(x.name.replace(/\.[^.]+$/, ''))}</div>
        <div class="st">${esc([this.folderName(x.path.replace(/[\\/][^\\/]+$/, '')), res, this.size(x.size), x.missing ? '파일 없음' : ''].filter(Boolean).join(' · '))}</div>
        <button class="ibtn mo" title="더보기">${ic('more')}</button></div></div>`);
    el.onclick = () => this.open(x.id, { ctx });
    const menu = (e) => { e.preventDefault(); e.stopPropagation(); this.itemMenu(x, e); };
    el.querySelector('.mo').onclick = menu; el.oncontextmenu = menu;
    el.draggable = true;
    el.addEventListener('dragstart', (e) => e.dataTransfer.setData('application/x-tubedeck', JSON.stringify(this.asItem(x))));
    return el;
  },
  itemMenu(x, e) {
    const items = [
      { icon: 'play', label: '재생', fn: () => this.open(x.id, { ctx: this.list().map(y => y.id) }) },
      x.pos > 5 ? { icon: 'replay', label: '처음부터 재생', fn: () => this.open(x.id, { t: 0, ctx: this.list().map(y => y.id) }) } : null,
      { td: 1, icon: 'deck', label: '멀티뷰에 추가', fn: () => Deck.add(this.asItem(x)) },
      { icon: 'playlist', label: '재생목록에 저장…', fn: () => saveToListDialog(this.asItem(x)) },
      '-',
      x.watched ? { icon: 'replay', label: '안 본 것으로', fn: () => this.op(x, 'unwatched') } : { icon: 'check', label: '다 본 것으로', fn: () => this.op(x, 'watched') },
      !x.lib ? { icon: 'add', label: '내 동영상 목록에 추가', fn: () => this.op(x, 'lib') } : null,
      { icon: 'folder', label: '탐색기에서 보기', fn: () => this.op(x, 'reveal') },
      '-',
      { icon: 'close', label: '목록에서 빼기', fn: () => this.op(x, 'hide', '목록에서 뺐습니다 (파일은 그대로)') },
      { icon: 'trash', label: '휴지통으로 보내기…', fn: () => confirmBox('휴지통으로 보낼까요?', x.path + '\n\n휴지통에서 되살릴 수 있습니다.', '휴지통으로', () => this.op(x, 'trash', '휴지통으로 보냈습니다')) },
    ].filter(Boolean);
    popMenu(e.clientX, e.clientY, items);
  },
  folderMenu(f, e) {
    popMenu(e.clientX, e.clientY, [
      { head: f },
      { icon: 'refresh', label: '다시 읽기', fn: async () => { this.data = await API.get('/api/local/rescan'); this.renderHome(); } },
      { icon: 'close', label: '이 폴더를 목록에서 빼기 (파일은 그대로)', fn: async () => { this.data = await API.del('/api/local/folder?path=' + encodeURIComponent(f)); this.filter = 'all'; this.renderHome(); toast('폴더를 목록에서 뺐습니다'); } },
    ]);
  },
  async op(x, op, msg) {
    try { await API.send('/api/local/item', { ID: x.id, Op: op }); } catch (e) { toast(e.message, { err: true }); return; }
    if (msg) toast(msg);
    if (op === 'reveal') return;
    await this.load();
    if (this.homeEl && this.homeEl.isConnected) this.renderHome();
    if (this.view && this.view.isConnected) this.renderSide();
  },

  // ---- 재생 화면 (#/lv/<id>) ----
  async show(v, sid, q) {
    if (!this.data || !this.item(sid)) await this.load();
    let x = this.item(sid);
    if (!x) { v.appendChild(emptyBox('info', '목록에 없는 파일입니다', '내 동영상에서 다시 골라 주세요.')); return; }
    if (q.get('q')) this.ctx = q.get('q').split(',');
    if (!this.ctx.includes(this.short(x.id))) {   // 같은 폴더의 동영상을 차례로
      const dir = x.path.replace(/[\\/][^\\/]+$/, '');
      this.ctx = this.data.items.filter(y => y.path.replace(/[\\/][^\\/]+$/, '') === dir).sort((a, b) => a.path.localeCompare(b.path, 'ko', { numeric: true })).map(y => this.short(y.id));
    }
    v.className = 'view full';
    v.innerHTML = `<div class="tvWatch lvWatch"><div class="tvMain"><div class="tvSlot"></div>
      <div class="tvBar"><div class="tvT"><b></b><span></span></div>
        <button class="btn sm prev" title="이전 파일">${ic('prev', 'sm')}이전</button>
        <button class="btn sm next" title="다음 파일">${ic('next', 'sm')}다음</button>
        <button class="btn sm mw" title="PIP 작은 창으로 (다른 프로그램 위에)">${ic('pip', 'sm')}작은 창</button>
        <button class="btn sm dk" title="멀티뷰에 넣기">${ic('deck', 'sm')}멀티뷰</button>
        <button class="btn sm rv" title="탐색기에서 보기">${ic('folder', 'sm')}폴더</button>
        <button class="btn sm ls" title="내 동영상 목록">${ic('library', 'sm')}목록</button></div></div>
      <div class="tvSide"></div></div>`;
    this.view = v;
    if (!this.player) this.player = new Player({ mode: 'main', onTheater: () => { }, onNext: () => this.step(1), onEnded: () => this.ended(), onState: (s) => { if (s === 'pause') this.savePos(); } });
    const p = this.player;
    v.querySelector('.tvSlot').appendChild(p.el);
    v.querySelector('.tvT b').textContent = x.name.replace(/\.[^.]+$/, '');
    v.querySelector('.tvT span').textContent = x.path;
    document.title = x.name + ' - TubeDeck';
    v.querySelector('.prev').onclick = () => this.step(-1);
    v.querySelector('.next').onclick = () => this.step(1);
    v.querySelector('.mw').onclick = () => p.togglePiP();
    v.querySelector('.dk').onclick = () => Deck.add(Object.assign(this.asItem(x), { start: p.v.currentTime }));
    v.querySelector('.rv').onclick = () => this.op(x, 'reveal');
    v.querySelector('.ls').onclick = () => go('#/local');
    this.curItem = x;
    if (this.cur !== x.id || !p.info || p.$('.err').classList.contains('on')) {
      if (this.cur && this.cur !== x.id) this.savePos();
      this.cur = x.id;
      let start = q.get('t') !== null ? +q.get('t') : (!x.watched && x.pos > 5 && (!x.dur || x.pos < x.dur - 15) ? x.pos : 0);
      if (start > 0 && q.get('t') === null) p.toastIn('이어서 재생: ' + fmtTime(start) + '부터', 3000);
      p.load({ id: x.id, title: x.name.replace(/\.[^.]+$/, ''), thumb: this.thumb(x.id) }, { start });
    }
    this.renderSide();   // 지금 재생하는 것(cur)을 정한 뒤에 그려야 표시가 맞음
    p.el.focus({ preventScroll: true });
    clearInterval(this.saveT);
    this.saveT = setInterval(() => this.savePos(), 8000);
    if (!this.keyH) {
      this.keyH = (e) => {
        if (!this.view || !this.view.isConnected || e.target.tagName === 'INPUT') return;
        if (e.key === 'PageUp') { e.preventDefault(); this.step(-1); }
        else if (e.key === 'PageDown') { e.preventDefault(); this.step(1); }
      };
      document.addEventListener('keydown', this.keyH);
    }
  },
  renderSide() {
    const v = this.view; if (!v || !v.isConnected) return;
    const side = v.querySelector('.tvSide'); side.innerHTML = '';
    const items = this.ctx.map(s => this.item(s)).filter(Boolean);
    const head = h(`<div class="tvSG lvSG"><span>재생 순서 · ${items.length}개</span>${items.length > 1 ? '<button class="lvClr" title="지금 재생 중인 것만 남기고 비우기">비우기</button>' : ''}</div>`);
    const clr = head.querySelector('.lvClr');
    if (clr) clr.onclick = () => { this.ctx = this.cur ? [this.short(this.cur)] : []; this.renderSide(); };
    side.appendChild(head);
    items.forEach(y => {
      const p = y.dur && y.pos ? Math.min(1, y.pos / y.dur) : 0;
      const r = h(`<div class="tvRow lvRow${y.id === this.cur ? ' on' : ''}"><div class="lvT"><img loading="lazy" src="${this.thumb(y.id)}" onerror="this.style.visibility='hidden'">${p > 0.01 ? `<i style="width:${p * 100}%"></i>` : ''}</div><div><b>${esc(y.name.replace(/\.[^.]+$/, ''))}</b><span>${esc([y.dur ? fmtTime(y.dur) : '', y.watched ? '다 봄' : ''].filter(Boolean).join(' · '))}</span></div><button class="lvDel" title="재생 순서에서 빼기 (파일은 그대로)">${ic('close', 'sm')}</button></div>`);
      r.onclick = () => this.open(y.id);
      r.querySelector('.lvDel').onclick = (e) => { e.stopPropagation(); this.unqueue(y.id); };
      side.appendChild(r);
    });
    requestAnimationFrame(() => { const on = side.querySelector('.tvRow.on'); if (on) on.scrollIntoView({ block: 'nearest' }); });
  },
  savePos() {
    const p = this.player; if (!p || !this.cur || !p.info || !p.info.local) return;
    const t = p.v.currentTime; if (!(t > 0)) return;
    const d = p.duration();
    API.send('/api/local/item', { ID: this.cur, Op: 'pos', Pos: t, Dur: d }).catch(() => { });
    const x = this.item(this.cur); if (x) { x.pos = t; if (d && t > d * 0.95) { x.watched = true; x.pos = 0; } }
  },
  unqueue(id) {
    // 재생 순서에서만 뺌 (파일·내 동영상 목록은 그대로). 지금 재생 중인 걸 빼면 다음 것으로
    const sid = this.short(id), i = this.ctx.indexOf(sid);
    if (i < 0) return;
    const playing = this.cur && this.short(this.cur) === sid;
    this.ctx.splice(i, 1);
    if (playing && this.ctx.length) { this.savePos(); this.open(this.ctx[Math.min(i, this.ctx.length - 1)]); return; }
    if (playing) this.player && this.player.toastIn('재생 순서가 비었습니다 (지금 영상은 계속 재생)', 2000);
    this.renderSide();
  },
  step(dir) {
    const i = this.ctx.indexOf(this.short(this.cur));
    const n = this.ctx[i + dir];
    if (n === undefined) { this.player && this.player.toastIn(dir > 0 ? '마지막 파일입니다' : '첫 파일입니다', 1500); return; }
    this.savePos(); this.open(n);
  },
  ended() {
    const x = this.item(this.cur);
    if (x) { API.send('/api/local/item', { ID: x.id, Op: 'watched' }).catch(() => { }); x.watched = true; x.pos = 0; }
    const i = this.ctx.indexOf(this.short(this.cur));
    if (i >= 0 && i < this.ctx.length - 1 && S.autoplay !== false) { this.player.toastIn('다음 파일 재생', 1500); setTimeout(() => { if (this.view && this.view.isConnected) this.open(this.ctx[i + 1]); }, 1200); }
  },
  stop() { if (this.player) this.player.stop(); this.cur = null; },
  leave() { if (this.cur) { this.savePos(); this.stop(); } clearInterval(this.saveT); this.view = null; },

  // ---- 끌어다 놓기 ----
  async collect(dt) {
    // 끌어다 놓은 파일·폴더 → [{name,size,mtime,rel,group}] (폴더는 안의 동영상까지)
    const entries = [...dt.items].map(i => i.webkitGetAsEntry && i.webkitGetAsEntry()).filter(Boolean);
    const out = []; let group = 0;
    const fileOf = (en) => new Promise((res) => en.file(res, () => res(null)));
    const readAll = (dir) => new Promise((res) => { const r = dir.createReader(), all = []; const next = () => r.readEntries(es => { if (!es.length) return res(all); all.push(...es); next(); }, () => res(all)); next(); });
    const walk = async (en, rel, g, depth) => {
      if (out.length > 1500 || depth > 12) return;
      if (en.isFile) {
        if (!LV_EXT.test(en.name)) return;
        const f = await fileOf(en); if (!f) return;
        out.push({ name: f.name, size: f.size, mtime: f.lastModified, rel: g ? rel + f.name : '', group: g });
      } else if (en.isDirectory) {
        for (const c of await readAll(en)) await walk(c, rel + en.name + '/', g, depth + 1);
      }
    };
    for (const en of entries) {
      if (en.isDirectory) { group++; const before = out.length; await walk(en, '', group, 0); if (out.length > before + 1) { /* 폴더는 파일 하나만 찾으면 됨 */ const first = out[before]; out.splice(before, out.length - before, first); } }
      else await walk(en, '', 0, 0);
    }
    return out;
  },
  async drop(dt, target) {
    const files = await this.collect(dt);
    if (!files.length) { toast('동영상 파일이 없습니다 (MP4·MKV·AVI·WMV 등)', { err: true }); return; }
    const lib = target.kind === 'lib';
    let r;
    try { r = await API.send('/api/local/locate', { Files: files, Lib: lib }); } catch (e) { toast(e.message, { err: true }); return; }
    const t0 = Date.now();
    let shown = null;
    for (;;) {
      await new Promise(res => setTimeout(res, 600));
      let s; try { s = await API.get('/api/local/locate?job=' + r.job); } catch (e) { toast(e.message, { err: true }); return; }
      if (s.phase === 'done') {
        if (shown) shown.remove();
        if (s.missing && s.missing.length) toast(`${s.missing.length}개 파일의 위치를 찾지 못했습니다: ${s.missing.slice(0, 3).join(', ')}${s.missing.length > 3 ? ' …' : ''} — [파일 열기]로 열어 주세요`, { err: true });
        const ids = s.ids || [];
        await this.load();
        if (!ids.length) return;
        if (lib) { toast(`${s.folders && s.folders.length ? '폴더를 보관 폴더로 등록하고 ' : ''}${ids.length}개를 내 동영상에 추가했습니다`); if (this.homeEl && this.homeEl.isConnected) this.renderHome(); return; }
        if (target.kind === 'deck') {
          ids.slice(0, 9).forEach((id, k) => { const x = this.item(id); if (x) Deck.add(this.asItem(x), true, k === 0 ? target.at : undefined); });
          return;
        }
        if (target.kind === 'queue' && this.view && this.view.isConnected && this.cur) {   // 재생 중이면 재생 순서 끝에 쌓음
          const add = ids.map(id => this.short(id)).filter(id => !this.ctx.includes(id));
          this.ctx.push(...add);
          this.renderSide();
          toast(add.length ? `재생 순서에 ${add.length}개를 더했습니다` : '이미 재생 순서에 있습니다');
          return;
        }
        this.open(ids[0], { ctx: ids });
        return;
      }
      if (!shown && (s.phase === 'drives' || Date.now() - t0 > 2500)) shown = toast('파일 위치를 찾는 중… (드라이브 전체를 살펴봅니다)', { ms: 180000 });
    }
  },
};

// 창 어디든 파일을 끌어다 놓으면: 내 동영상 화면이면 목록에 추가, 멀티뷰 칸이면 그 칸에서, 그 밖에는 바로 재생
(() => {
  let ov = null, depth = 0;
  const isFiles = (e) => e.dataTransfer && [...e.dataTransfer.types].includes('Files') && !document.body.classList.contains('miniwin');
  const where = (e) => {
    const tile = e.target.closest && e.target.closest('.tileBox');
    if (tile && location.hash.startsWith('#/deck')) return { kind: 'deck', at: +tile.dataset.i };
    if (location.hash.startsWith('#/local')) return { kind: 'lib' };
    if (location.hash.startsWith('#/lv/') && LV.cur) return { kind: 'queue' };
    return { kind: 'play' };
  };
  const show = (t) => {
    if (!ov) { ov = h(`<div class="lvOverlay"><div>${ic('library')}<b></b><span></span></div></div>`); document.body.appendChild(ov); }
    ov.querySelector('b').textContent = t.kind === 'lib' ? '놓으면 내 동영상에 추가' : t.kind === 'deck' ? '놓으면 이 칸에서 재생' : t.kind === 'queue' ? '놓으면 재생 순서 끝에 추가' : '놓으면 바로 재생';
    ov.querySelector('span').textContent = t.kind === 'lib' ? '폴더를 놓으면 보관 폴더로 등록돼요' : 'MP4·MKV·AVI·WMV 등 · 폴더도 됩니다';
    ov.classList.add('on');
  };
  const hide = () => { depth = 0; if (ov) ov.classList.remove('on'); };
  document.addEventListener('dragenter', (e) => { if (!isFiles(e)) return; depth++; show(where(e)); });
  document.addEventListener('dragleave', (e) => { if (!isFiles(e)) return; if (--depth <= 0) hide(); });
  document.addEventListener('dragover', (e) => { if (!isFiles(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; show(where(e)); });
  document.addEventListener('drop', (e) => {
    if (!isFiles(e)) return;
    e.preventDefault(); e.stopPropagation();
    const t = where(e); hide();
    LV.drop(e.dataTransfer, t);
  }, true);
})();
