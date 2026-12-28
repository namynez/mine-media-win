'use strict';
// ============ 편의 기능: 대기열 · 숨기기 · 재생목록 저장 · 알림 · 오프라인 · 미니 창 · 대본 ============

// ---------- 재생 대기열 ----------
const Queue = {
  list: [],
  init(saved) { this.list = (saved || []).filter(x => x && x.id); },
  save() { clearTimeout(this.t); this.t = setTimeout(() => API.send('/api/lib/queue', this.list.map(plainItem)).catch(() => { }), 400); this.changed(); },
  has(id) { return this.list.some(x => x.id === id); },
  add(it, next) {
    if (!it || !it.id || it.type === 'channel' || it.type === 'playlist') return;
    this.list = this.list.filter(x => x.id !== it.id);
    const v = plainItem(it); v.thumb = v.thumb || hq(it.id);
    if (next) this.list.unshift(v); else this.list.push(v);
    this.save();
    toast(next ? '다음에 재생합니다' : `대기열에 추가했습니다 (${this.list.length}개)`, Watch.cur ? {} : { action: '재생', onAction: () => this.playNext() });
  },
  addMany(items) { for (const it of items) if (it.id && !this.has(it.id)) { const v = plainItem(it); v.thumb = v.thumb || hq(it.id); this.list.push(v); } this.save(); },
  remove(id) { this.list = this.list.filter(x => x.id !== id); this.save(); },
  clear() { this.list = []; this.save(); },
  shift() { const it = this.list.shift(); this.save(); return it; },
  playNext() { const it = this.shift(); if (it) openVideo(it); },
  changed() {
    const n = $('#side .queueN'); if (n) n.textContent = this.list.length || '';
    if (Watch.qPanel) Watch.renderQueue();
  },
};

// ---------- 숨기기 필터 ----------
function allowed(it) {
  if (!it) return false;
  const bc = S.blockChannels || [];
  if (bc.length && (it.channelId || it.channel)) {
    for (const c of bc) if ((c.id && c.id === it.channelId) || (c.title && it.channel && c.title === it.channel)) return false;
    if (it.type === 'channel' && bc.some(c => c.id === it.id)) return false;
  }
  const bw = S.blockWords || [];
  if (bw.length && it.title) { const t = it.title.toLowerCase(); for (const w of bw) if (w && t.includes(String(w).toLowerCase())) return false; }
  return true;
}
function blockChannel(it) {
  if (!it.channelId && !it.channel) return;
  const bc = (S.blockChannels || []).filter(c => c.id !== it.channelId);
  bc.push({ id: it.channelId || '', title: it.channel || '' });
  saveSettings({ blockChannels: bc });
  // 화면에 있는 그 채널 카드 바로 숨김
  $$('.card,.row,.cRow,.short').forEach(el => { if (el._item && !allowed(el._item)) el.remove(); });
  toast(`'${it.channel}' 채널을 추천에서 숨겼습니다`, { action: '되돌리기', onAction: () => saveSettings({ blockChannels: (S.blockChannels || []).filter(c => c.id !== it.channelId || c.title !== it.channel) }) });
}

// ---------- 재생목록에 저장 ----------
async function saveToListDialog(it) {
  const m = $('#modal');
  const vid = plainItem(it); vid.thumb = vid.thumb || hq(it.id);
  m.innerHTML = `<div class="mbox"><h2>${ic('playlist')}재생목록에 저장</h2>
    <div class="slSec"><div class="mh2">${THIS_DEV} 재생목록</div><div class="slLocal"></div>
      <div class="slNew"><input placeholder="새 재생목록 이름" maxlength="60"><button class="btn sm pri">${ic('add', 'sm')}만들고 저장</button></div></div>
    ${ACCT.loggedIn ? `<div class="slSec"><div class="mh2">YouTube 재생목록 <span style="font-weight:400;color:var(--dim)">(계정에 저장)</span></div><div class="slYT"><div class="spinner" style="width:22px;height:22px"></div></div></div>` : ''}
    <div class="acts"><button class="btn no">닫기</button></div></div>`;
  m.classList.add('on');
  m.querySelector('.no').onclick = () => m.classList.remove('on');
  const renderLocal = async () => {
    const lists = await API.get('/api/lib/lists').catch(() => []);
    const box = m.querySelector('.slLocal');
    box.innerHTML = lists.length ? '' : '<div class="st">아직 만든 재생목록이 없습니다</div>';
    for (const l of lists) {
      const on = l.items.some(x => x.id === it.id);
      const row = h(`<label class="slRow"><input type="checkbox" ${on ? 'checked' : ''}><span>${esc(l.name)}</span><span class="k">${l.items.length}개</span></label>`);
      row.querySelector('input').onchange = async (e) => {
        await API.send('/api/lib/lists', { Op: e.target.checked ? 'add' : 'remove', ID: l.id, Video: vid });
        toast(e.target.checked ? `'${l.name}'에 저장했습니다` : `'${l.name}'에서 뺐습니다`);
      };
      box.appendChild(row);
    }
  };
  renderLocal();
  const inp = m.querySelector('.slNew input');
  const mk = async () => { const n = inp.value.trim(); if (!n) { inp.focus(); return; } await API.send('/api/lib/lists', { Op: 'create', Name: n, Video: vid }); inp.value = ''; toast(`'${n}' 재생목록을 만들고 저장했습니다`); renderLocal(); };
  m.querySelector('.slNew button').onclick = mk;
  inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') mk(); };
  if (ACCT.loggedIn) {
    const box = m.querySelector('.slYT');
    try {
      const yl = await API.get('/api/ytlists');
      box.innerHTML = '';
      const lists = [{ id: 'WL', title: '나중에 볼 동영상' }].concat((yl || []).filter(x => x.id !== 'WL'));
      for (const l of lists) {
        const row = h(`<div class="slRow"><span>${esc(l.title)}</span><button class="btn sm">${ic('add', 'sm')}담기</button></div>`);
        row.querySelector('button').onclick = async (e) => {
          const b = e.currentTarget; b.disabled = true;
          try { await API.send('/api/act/ytlist', { PlaylistID: l.id, VideoID: it.id }); b.innerHTML = ic('check', 'sm') + '담음'; toast(`YouTube '${l.title}'에 저장했습니다`); }
          catch (err) { b.disabled = false; toast('저장하지 못했습니다: ' + err.message, { err: true }); }
        };
        box.appendChild(row);
      }
    } catch (e) { box.innerHTML = `<div class="st">${esc(e.message)}</div>`; }
  }
}

// ---------- 새 영상·라이브 알림 ----------
const Notify = {
  recent: [], fresh: [], unread: 0,
  init() {
    const b = $('#bellBtn');
    b.onclick = (e) => { e.stopPropagation(); if (openMenuEl && openMenuEl.classList.contains('notifyMenu')) { closeMenus(); return; } this.openPanel(); };   // 한 번 더 누르면 닫힘
    setTimeout(() => this.check(), 25000);
    setInterval(() => this.check(), 10 * 60 * 1000);
  },
  async check() {
    if (!S.notify) return;
    if (!ACCT.loggedIn && !LSUBS.length) return;
    try {
      const d = await API.get('/api/notify');
      this.recent = d.recent || []; this.expired = !!d.expired; this.checked = true;
      const fresh = (d.fresh || []).filter(allowed);
      if (fresh.length) {
        this.fresh = fresh.concat(this.fresh).slice(0, 50);
        this.unread += fresh.length; this.badge();
        this.desktop(fresh);
      }
    } catch (e) { }
  },
  badge() { const n = $('#bellBtn .n'); n.textContent = this.unread ? (this.unread > 9 ? '9+' : this.unread) : ''; },
  async desktop(items) {
    if (!('Notification' in window)) return;
    if (Notification.permission === 'default') { try { await Notification.requestPermission(); } catch (e) { } }
    if (Notification.permission !== 'granted') return;
    for (const it of items.slice(0, 4)) {
      const n = new Notification((it.live ? '🔴 라이브 시작: ' : '새 영상: ') + (it.channel || ''), { body: it.title, icon: it.avatar || it.thumb, tag: it.id });
      n.onclick = () => { window.focus(); openVideo(it); n.close(); };
    }
    if (items.length > 4) new Notification('TubeDeck', { body: `구독 채널에 새 영상 ${items.length}개` });
  },
  openPanel() {
    this.unread = 0; this.badge();
    const r = $('#bellBtn').getBoundingClientRect();
    closeMenus();
    const m = h(`<div class="menu notifyMenu"><div class="nmHead"><b>알림</b><div style="flex:1"></div><label class="tog2${S.notify ? ' on' : ''}">알림 받기<div class="sw"></div></label></div><div class="nmList"></div></div>`);
    const list = m.querySelector('.nmList');
    const items = this.fresh.length ? this.fresh.concat(this.recent.filter(x => !this.fresh.some(f => f.id === x.id))) : this.recent;
    if (!ACCT.loggedIn && !LSUBS.length) list.innerHTML = '<div class="st" style="padding:20px">로그인하거나 채널을 구독하면 새 영상과 라이브 시작을 알려 드립니다.</div>';
    else if (this.expired && !items.length) list.innerHTML = '<div class="st" style="padding:20px">유튜브 로그인이 풀려 구독 채널의 새 영상을 가져오지 못했어요.<br>설정에서 다시 로그인해 주세요.</div>';
    else if (!items.length) list.innerHTML = this.checked ? '<div class="st" style="padding:20px">새 알림이 없어요.</div>' : '<div class="st" style="padding:20px">확인 중입니다…</div>';
    if (this.expired && items.length) list.insertAdjacentHTML('afterbegin', '<div class="st" style="padding:10px 14px">유튜브 로그인이 풀렸어요 — 설정에서 다시 로그인하면 구독 채널 알림도 받아요.</div>');
    for (const it of items.filter(allowed).slice(0, 30)) {
      const isNew = this.fresh.some(f => f.id === it.id);
      const row = h(`<div class="nmItem${isNew ? ' new' : ''}"><img class="av" src="${esc(it.avatar || '')}"><div class="mt"><div class="ttl">${esc(it.title)}</div><div class="st">${it.live ? '<span class="livePill">실시간</span> ' : ''}${esc(it.channel || '')} · ${esc(it.published || '')}</div></div><img class="nt" src="${esc(it.thumb || hq(it.id))}"></div>`);
      row.onclick = () => { closeMenus(); openVideo(it); };
      list.appendChild(row);
    }
    m.querySelector('.tog2').onclick = async (e) => {
      e.stopPropagation(); S.notify = !S.notify; e.currentTarget.classList.toggle('on', S.notify); saveSettings({ notify: S.notify });
      if (S.notify && 'Notification' in window && Notification.permission === 'default') Notification.requestPermission();
    };
    // 아직 한 번도 확인 못 했으면 한 번만 확인하고 다시 그림 (12-28: 결과가 비면 닫고 다시 열기를 끝없이 되풀이해 깜박이던 것)
    if (!this.checked && !this._checking && (ACCT.loggedIn || LSUBS.length)) { this._checking = true; this.check().finally(() => { this._checking = false; this.checked = true; if (openMenuEl === m) { closeMenus(); this.openPanel(); } }); }
    document.body.appendChild(m);
    m.style.left = Math.max(8, r.right - 400) + 'px'; m.style.top = (r.bottom + 8) + 'px';
    m._anchor = $('#bellBtn'); // 종 버튼 위에 마우스가 있으면 닫지 않음
    openMenuEl = m; menuOpenedAt = performance.now();
  },
};

// ---------- 오프라인 보관 ----------
const Offline = {
  st: {}, // 영상 ID → queued | downloading | done | error (메뉴 글자용)
  async refresh() {
    try { const d = await API.get('/api/offline'); const st = {}; for (const it of d.items || []) st[it.id] = it.status; this.st = st; } catch (e) { return; }
    this.mark();
  },
  // 이미 그려진 카드에도 "오프라인 저장됨" 표시 (지운 영상은 표시를 뺌)
  mark() {
    document.querySelectorAll('.card, .row, .cRow').forEach(el => {
      const it = el._item; if (!it) return;
      const has = el.querySelector('.offTag'), on = this.st[it.id] === 'done';
      if (has && !on) has.remove();
      else if (!has && on) { const st = el.querySelector('.mt > .st'); if (st) st.insertAdjacentHTML('afterend', offTag(it)); }
    });
  },
  // 메뉴 항목: 오프라인 저장 / 저장 중 / 저장됨
  async pause(id, on) {
    try { await API.send('/api/offline/pause', { ID: id, Pause: on }); this.st[id] = on ? 'paused' : 'queued'; toast(on ? '오프라인 저장을 멈췄어요' : '이어서 받아요'); }
    catch (e) { toast('바꾸지 못했습니다: ' + e.message, { err: true }); }
  },
  item(it, extra) {
    const s = this.st[it.id];
    if (s === 'paused') return { icon: 'download', label: '오프라인 저장 이어 받기', fn: () => this.pause(it.id, false) };
    const label = s === 'done' ? '오프라인 저장됨' : (s === 'queued' || s === 'downloading') ? '오프라인 저장 중…' : '오프라인 저장';
    return { icon: 'download', label, fn: () => (s === 'done' || s === 'queued' || s === 'downloading') ? go('#/offline') : this.add(Object.assign({}, it, extra || {})) };
  },
  // PC: 저장본을 영상 제목 이름의 mp4로 복사해 내보내기 (보관함의 저장본은 그대로)
  exportItem(it) {
    if (window.TDAndroid || window.__REMOTE || this.st[it.id] !== 'done') return null;
    return { icon: 'exportFile', label: '내보내기 (mp4 파일로 복사)', fn: () => this.export([it]) };
  },
  async export(items) {
    const dir = await FolderPicker.open(S.offExportDir || '', '내보낼 폴더 고르기');
    if (!dir) return;
    saveSettings({ offExportDir: dir });
    let last = null, n = 0;
    if (items.length > 1) toast(`${items.length}개를 내보내는 중…`, { ms: 2500 });
    for (const it of items) {
      try { last = await API.send('/api/offline/export', { ID: it.id, Dir: dir }); n++; }
      catch (e) { toast(`'${it.title || it.id}' 내보내기 실패: ${e.message}`, { err: true, ms: 6000 }); }
    }
    if (!last) return;
    const reveal = () => fetch('/api/offline/reveal', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Path: last.path }) });
    toast(n > 1 ? `${n}개를 내보냈어요 (보관함에도 그대로 있어요)` : `내보냈어요: ${last.name}`, { action: '폴더 열기', onAction: reveal, ms: 6000 });
  },
  // 화질별 대략적인 크기 (영상+소리, MB/분)
  MBPM: { 360: 5, 480: 9, 720: 18, 1080: 33 },
  secs(d) { if (!d) return 0; const p = String(d).split(':').map(Number); if (p.some(isNaN)) return 0; return p.reduce((a, x) => a * 60 + x, 0); },
  // 저장할 화질 고르기 (유튜브 프리미엄처럼). 설정에서 "항상 이 화질로"를 정해 두면 묻지 않음
  pickQuality(m) {
    return new Promise((resolve) => {
      const md = $('#modal'), sec = this.secs(m.duration);
      const def = String(S.offQualityLast || (window.TDAndroid ? 720 : 1080));
      const opts = [[360, '낮음', '데이터·공간을 가장 적게'], [480, '중간', ''], [720, '높음', 'HD'], [1080, '풀 HD', '가장 선명']];
      const size = (q) => sec ? '약 ' + (sec / 60 * this.MBPM[q] >= 1000 ? (sec / 60 * this.MBPM[q] / 1000).toFixed(1) + 'GB' : Math.max(1, Math.round(sec / 60 * this.MBPM[q])) + 'MB') : '';
      const cell = window.TDAndroid && S.offWifiOnly !== false && Offline.net === 'cell';
      md.innerHTML = `<div class="mbox offQ"><h2>${ic('download')}오프라인 저장 화질</h2>
        <div class="oqT">${esc(m.title || '')}</div>
        <div class="oqList">${opts.map(([q, l, d]) => `<label class="oqRow"><input type="radio" name="oq" value="${q}"${String(q) === def ? ' checked' : ''}><span class="oqL"><b>${l} (${q}p)</b>${d ? `<span>${d}</span>` : ''}</span><span class="oqS">${size(q)}</span></label>`).join('')}</div>
        <label class="oqRem"><input type="checkbox"> 이 화질을 기억하고 다시 묻지 않기 <span>(설정에서 바꿀 수 있어요)</span></label>
        ${cell ? `<div class="oqNote">${ic('info', 'sm')}지금은 모바일 데이터에 연결되어 있어요. Wi-Fi에 연결되면 받기 시작해요.</div>` : ''}
        <div class="acts"><button class="btn no">취소</button><button class="btn pri yes">${ic('download')}저장</button></div></div>`;
      md.classList.add('on');
      const done = (q) => { md.classList.remove('on'); md.onclick = null; resolve(q); };
      md.querySelector('.no').onclick = () => done(0);
      md.onclick = (e) => { if (e.target === md) done(0); };
      md.querySelector('.yes').onclick = () => {
        const q = +md.querySelector('input[name=oq]:checked').value;
        const p = { offQualityLast: q }; if (md.querySelector('.oqRem input').checked) p.offQuality = String(q);
        saveSettings(p); done(q);
      };
    });
  },
  async add(it) {
    const m = Object.assign({}, META.get(it.id) || {}, it);
    let q = +S.offQuality || 0;
    if (!q) { q = await this.pickQuality(m); if (!q) return; }
    try { await API.send('/api/offline', { ID: m.id, Title: m.title || '', Channel: m.channel || '', Duration: m.duration || '', Thumb: m.thumb || '', Quality: q }); }
    catch (e) { toast('오프라인 저장을 시작하지 못했습니다: ' + e.message, { err: true }); return; }
    this.st[m.id] = 'queued';
    const wait = window.TDAndroid && S.offWifiOnly !== false && Offline.net === 'cell';
    toast(wait ? `${q}p · Wi-Fi에 연결되면 받아요` : `${q}p로 오프라인 저장 시작`, { action: '보관함', onAction: () => go('#/offline'), ms: 4500 });
  },
  // 안드로이드: 지금 연결(Wi-Fi·모바일 데이터)을 엔진에 알림 → 'Wi-Fi에서만 받기'
  net: '',
  reportNet() {
    if (!window.TDAndroid) return;
    let t = '';
    try { if (TDAndroid.netType) t = TDAndroid.netType() || ''; } catch (e) { }
    if (!t) { const c = navigator.connection; const ty = c && c.type; t = !navigator.onLine ? 'none' : ty === 'cellular' ? 'cell' : (ty === 'wifi' || ty === 'ethernet') ? 'wifi' : ''; }
    if (t === this.net && this._sent && Date.now() - this._sent < 30000) return;
    this.net = t; this._sent = Date.now();
    fetch('/api/offline/net', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Type: t }) }).catch(() => { });
  },
};
setTimeout(() => Offline.refresh(), 600);
addEventListener('hashchange', () => setTimeout(() => Offline.mark(), 200));
if (window.TDAndroid) {
  setTimeout(() => Offline.reportNet(), 1000);
  setInterval(() => Offline.reportNet(), 10000);
  addEventListener('online', () => Offline.reportNet()); addEventListener('offline', () => Offline.reportNet());
  if (navigator.connection && navigator.connection.addEventListener) navigator.connection.addEventListener('change', () => Offline.reportNet());
}
setTimeout(() => Offline.refresh(), 1500);

// ---------- 항상 위 미니 창 ----------
const MiniWin = {
  bc: ('BroadcastChannel' in window) ? new BroadcastChannel('tubedeck') : null,
  init() {
    if (this.bc) this.bc.onmessage = (e) => {
      const d = e.data || {};
      if (d.type === 'restore' && !document.body.classList.contains('miniwin')) { window.focus(); openVideo({ id: d.id, type: 'video' }, { t: d.t || 1 }); }
    };
  },
  async open(it, t) {
    try {
      await API.send('/api/miniwin', { ID: it.id, T: t || 0 });
      if (Watch.cur === it.id) { const onWatch = location.hash.startsWith('#/watch/'); Watch.close(); if (onWatch) go('#/home'); }
      toast('항상 위 미니 창으로 엽니다');
    } catch (e) { toast(e.message, { err: true }); }
  },
  // 미니 창 쪽 화면
  async show(v, id, q) {
    document.body.classList.add('miniwin');
    v.className = 'view full';
    v.innerHTML = `<div class="mwWrap"><div class="mwSlot"></div><div class="mwBar"><button class="ibtn pin on" title="항상 위">${ic('pin')}</button><div class="mwT"></div><button class="ibtn back" title="원래 창으로">${ic('open')}</button><button class="ibtn x" title="닫기">${ic('close')}</button></div></div>`;
    const p = this.player = new Player({ mode: 'main', onTheater: () => { } });
    v.querySelector('.mwSlot').appendChild(p.el);
    const meta = Object.assign({ id, thumb: hq(id) }, META.get(id) || {});
    document.title = 'TubeDeck 미니';
    p.load(meta, { start: +(q.get('t') || 0) }).then(() => {
      const t = (p.info && p.info.title) || meta.title || '';
      v.querySelector('.mwT').textContent = t;
      document.title = 'TubeDeck 미니 - ' + t;
      setTimeout(() => fetch('/api/miniwin/top?on=1'), 500);
    });
    fetch('/api/miniwin/top?on=1&place=1');
    let pinned = true;
    v.querySelector('.pin').onclick = (e) => { pinned = !pinned; e.currentTarget.classList.toggle('on', pinned); fetch('/api/miniwin/top?on=' + (pinned ? 1 : 0)); };
    const bye = () => { p.stop(); window.close(); setTimeout(() => fetch('/api/miniwin/close'), 300); };
    v.querySelector('.back').onclick = () => { if (this.bc) this.bc.postMessage({ type: 'restore', id, t: Math.floor(p.v.currentTime) }); bye(); };
    v.querySelector('.x').onclick = bye;
    // 폰으로 조작: 메인 창을 거쳐 온 명령을 받고, 상태를 알림
    if (this.bc) {
      const send = () => { try { this.bc.postMessage({ type: 'rcState', st: { id, title: v.querySelector('.mwT').textContent || meta.title || '', thumb: meta.thumb || '', t: p.v.currentTime, d: p.duration() || 0, playing: !p.v.paused && !p.v.ended, vol: p.v.volume, muted: p.v.muted, live: !!(p.info && p.info.live) } }); } catch (e) { } };
      setInterval(send, 1000);
      ['play', 'pause', 'volumechange', 'seeked', 'loadedmetadata'].forEach(ev => p.v.addEventListener(ev, send));
      window.addEventListener('pagehide', () => { try { this.bc.postMessage({ type: 'rcGone' }); } catch (e) { } });
      this.bc.addEventListener('message', (e) => {
        const d = e.data || {};
        if (d.type === 'rcClose') { bye(); return; }
        if (d.type === 'rcBack') { v.querySelector('.back').click(); return; }
        if (d.type !== 'rcCmd') return;
        switch (d.c) {
          case 'toggle': p.toggle(); break;
          case 'seek': p.seek(Math.max(0, +d.t || 0)); break;
          case 'seekBy': p.seek(Math.max(0, p.v.currentTime + (+d.sec || 0))); break;
          case 'vol': p.v.muted = false; p.v.volume = Math.max(0, Math.min(1, +d.v || 0)); p.updVol && p.updVol(); break;
          case 'mute': p.v.muted = !p.v.muted; p.updVol && p.updVol(); break;
          case 'stop': bye(); try { this.bc.postMessage({ type: 'rcGone' }); } catch (e) { } return;
        }
        setTimeout(send, 100);
      });
    }
    document.addEventListener('keydown', (e) => { if (e.target.tagName !== 'INPUT' && p.key(e)) e.preventDefault(); });
  },
};

// ---------- 대본(스크립트) ----------
const Transcript = {
  async mount(side, player) {
    this.unmount();
    const caps = (player.info && player.info.captions) || [];
    if (!caps.length) { toast('이 영상에는 자막(대본)이 없습니다'); return; }
    this.player = player;
    const L = S.captionLang || 'ko';
    const pick = caps.find(x => !x.auto && x.lang === L) || caps.find(x => x.auto && x.lang === L + '-orig') || caps.find(x => !x.auto) || caps.find(x => x.lang.endsWith('-orig')) || caps[0];
    const box = this.box = h(`<div class="trBox"><div class="chatHead"><b>대본</b><div class="dd trLang"><button>${esc(pick.name)}${ic('expandMore', 'sm')}</button></div><div style="flex:1"></div><button class="ibtn x" title="닫기">${ic('close')}</button></div>
      <div class="trSearch">${ic('search', 'sm')}<input placeholder="대본에서 찾기"></div><div class="trList"><div class="more"><div class="spinner"></div></div></div></div>`);
    side.insertBefore(box, side.firstChild);
    box.querySelector('.x').onclick = () => this.unmount();
    box.querySelector('.trLang button').onclick = (e) => {
      e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect();
      popMenu(r.left, r.bottom + 4, caps.map(c => ({ label: c.name, on: c === this.cap, fn: () => { this.load(c); box.querySelector('.trLang button').innerHTML = esc(c.name) + ic('expandMore', 'sm'); } })));
    };
    const inp = box.querySelector('.trSearch input');
    inp.oninput = () => { const q = inp.value.trim().toLowerCase(); $$('.trCue', box).forEach(el => el.style.display = !q || el.textContent.toLowerCase().includes(q) ? '' : 'none'); };
    inp.onkeydown = (e) => e.stopPropagation();
    this.load(pick);
  },
  async load(cap) {
    this.cap = cap;
    const list = this.box.querySelector('.trList');
    list.innerHTML = '<div class="more"><div class="spinner"></div></div>';
    try {
      const r = await fetch(cap.url); if (!r.ok) throw new Error('자막을 받지 못했습니다');
      const txt = await r.text();
      this.cues = this.parse(txt);
      list.innerHTML = '';
      for (const c of this.cues) {
        const el = h(`<div class="trCue"><span class="tt">${fmtTime(c.s)}</span><span class="tx">${esc(c.t)}</span></div>`);
        el.onclick = () => { this.player.seek(c.s); this.player.play(); };
        c.el = el; list.appendChild(el);
      }
      if (!this.cues.length) list.innerHTML = '<div class="chatEmpty">내용이 없습니다</div>';
    } catch (e) { list.innerHTML = `<div class="chatEmpty">${esc(e.message)}</div>`; }
  },
  parse(vtt) {
    const out = [];
    for (const blk of vtt.replace(/\r/g, '').split('\n\n')) {
      const ls = blk.split('\n'); const ti = ls.findIndex(l => l.includes('-->'));
      if (ti < 0) continue;
      const tm = (x) => x.trim().split(' ')[0].split(':').reduce((a, b) => a * 60 + parseFloat(b.replace(',', '.')), 0);
      const [a, b] = ls[ti].split('-->');
      const t = ls.slice(ti + 1).join(' ').replace(/<[^>]+>/g, '').trim();
      if (t) out.push({ s: tm(a), e: tm(b), t });
    }
    return out;
  },
  sync(t) {
    if (!this.box || !this.cues) return;
    let cur = null;
    for (const c of this.cues) { if (c.s <= t + 0.2) cur = c; else break; }
    if (cur === this.curCue) return;
    if (this.curCue && this.curCue.el) this.curCue.el.classList.remove('on');
    this.curCue = cur;
    if (cur && cur.el) {
      cur.el.classList.add('on');
      const l = this.box.querySelector('.trList');
      if (!l.matches(':hover')) l.scrollTo({ top: cur.el.offsetTop - l.offsetTop - l.clientHeight / 3, behavior: 'smooth' });
    }
  },
  unmount() { if (this.box) this.box.remove(); this.box = null; this.cues = null; this.curCue = null; },
};

// ---------- 오프라인 보관 위치 ----------
const OfflineDir = {
  fmtSize(b) { return b > 1e12 ? (b / 1e12).toFixed(1) + 'TB' : b > 1e9 ? (b / 1e9).toFixed(1) + 'GB' : b > 0 ? Math.round(b / 1e6) + 'MB' : ''; },
  info() { return API.get('/api/offline/dir'); },
  // 폴더 고르기 → (보관본이 있으면) 옮길지 묻기 → 적용
  async change(done) {
    const cur = await this.info().catch(() => ({}));
    const dir = await FolderPicker.open(cur.dir || '', '오프라인 보관 위치 고르기');
    if (!dir) return;
    if (cur.dir && dir.toLowerCase().replace(/[\\/]+$/, '') === cur.dir.toLowerCase().replace(/[\\/]+$/, '')) { toast('지금 쓰고 있는 위치입니다'); return; }
    this.apply(dir, done);
  },
  async reset(done) {
    const cur = await this.info();
    if (!cur.custom) { toast('이미 기본 위치를 쓰고 있습니다'); return; }
    this.apply(cur.default, done);
  },
  async apply(dir, done, free) {
    const cur = await this.info();
    const go2 = async (move) => {
      $('#modal').classList.remove('on');
      toast(move ? '보관한 영상을 옮기는 중입니다…' : '보관 위치를 바꾸는 중입니다…', { ms: 2000 });
      try {
        const res = await API.send('/api/offline/dir', { Action: 'set', Dir: dir, Move: move });
        toast(move && res.moved ? `보관 위치를 바꾸고 영상 ${res.moved}개를 옮겼습니다` : '오프라인 보관 위치를 바꿨습니다');
        done && done();
      } catch (e) { toast('바꾸지 못했습니다: ' + e.message, { err: true, ms: 5000 }); }
    };
    if (!cur.count) { go2(false); return; }
    const m = $('#modal');
    m.innerHTML = `<div class="mbox"><h2>${ic('folder')}보관 위치 바꾸기</h2>
      <p>새 위치: <b style="color:var(--text);word-break:break-all">${esc(dir)}</b>${free ? ` <span class="st">(남은 공간 ${this.fmtSize(free)})</span>` : ''}</p>
      <p>지금 보관한 영상 ${cur.count}개를 어떻게 할까요?</p>
      <ul><li><b>옮기기</b>: 영상 파일을 새 위치로 옮깁니다. 드라이브가 다르면 시간이 걸릴 수 있습니다.</li>
      <li><b>그대로 두기</b>: 예전 영상은 원래 폴더에 남고, 보관함에는 새 폴더의 영상만 보입니다. 원래 위치로 되돌리면 다시 보입니다.</li></ul>
      <div class="acts"><button class="btn no">취소</button><button class="btn keep">그대로 두기</button><button class="btn pri mv">옮기기</button></div></div>`;
    m.classList.add('on');
    m.querySelector('.no').onclick = () => m.classList.remove('on');
    m.querySelector('.keep').onclick = () => go2(false);
    m.querySelector('.mv').onclick = () => go2(true);
  },
};

// ---------- 앱 안 폴더 고르기 (프로그램 뒤에 숨지 않도록 TubeDeck 화면 안에서) ----------
const FolderPicker = {
  // 탐색기처럼: 오른쪽 폴더는 한 번 누르면 고르기, 두 번 누르면(또는 Enter) 들어가기 · 왼쪽 즐겨찾기·드라이브는 한 번에 이동
  // (폰은 두 번 누르기가 불편해서 한 번 누르면 들어감)
  open(initial, title) {
    return new Promise(async (resolve) => {
      const m = $('#modal');
      const touch = !!window.TDAndroid;
      m.innerHTML = `<div class="mbox fpBox"><button class="fpX" title="닫기 (Esc)">${ic('close')}</button><h2>${ic('folder')}${esc(title || '폴더 고르기')}</h2>
        <div class="fpMain"><div class="fpSide"><div class="more"><div class="spinner" style="width:22px;height:22px"></div></div></div><div class="fpRight"><div class="fpBar"><button class="ibtn sm fpUp" title="상위 폴더 (Backspace)">${ic('back', 'sm')}</button><div class="fpCrumb"></div></div><div class="fpList" tabindex="0"></div>
        <div class="fpHint">${touch ? '폴더를 누르면 안으로 들어가요' : '한 번 클릭: 고르기 · 두 번 클릭(Enter): 열기 · Backspace: 위로'}</div></div></div>
        <div class="fpPath"><input spellcheck="false" placeholder="폴더 경로를 직접 입력해도 됩니다 (Enter로 이동)"><span class="fpFree"></span></div>
        <div class="acts"><button class="btn mk">${ic('add', 'sm')}새 폴더</button><div style="flex:1"></div><button class="btn no">취소</button><button class="btn pri ok">이 폴더 선택</button></div></div>`;
      m.classList.add('on');
      const side = m.querySelector('.fpSide'), list = m.querySelector('.fpList'), crumb = m.querySelector('.fpCrumb'), inp = m.querySelector('.fpPath input'), freeEl = m.querySelector('.fpFree');
      const okBtn = m.querySelector('.ok'), upBtn = m.querySelector('.fpUp');
      let cur = '', parent = '', sel = null, gen = 0, done = false;
      const sep = (p) => (p || '').includes('\\') ? '\\' : '/';
      const join = (a, n) => a + (a.endsWith(sep(a)) ? '' : sep(a)) + n;
      const finish = (v) => { if (done) return; done = true; document.removeEventListener('keydown', onKey, true); m.classList.remove('on'); resolve(v); };
      const pick = () => sel ? join(cur, sel.dataset.n) : (inp.value.trim() || cur);
      const setSel = (el) => {
        list.querySelectorAll('.fpItem.sel').forEach(x => x.classList.remove('sel'));
        sel = el || null;
        if (sel) { sel.classList.add('sel'); sel.scrollIntoView({ block: 'nearest' }); }
        inp.value = pick();
        okBtn.textContent = sel ? `‘${sel.dataset.n}’ 선택` : '이 폴더 선택';
      };
      const load = async (p) => {
        if (!p) return;
        const my = ++gen;
        list.innerHTML = '<div class="more"><div class="spinner" style="width:24px;height:24px"></div></div>';
        try {
          const d = await API.get('/api/fs/list?path=' + encodeURIComponent(p));
          if (my !== gen || done) return;
          if (!d.path) throw new Error('폴더를 열 수 없습니다');
          cur = d.path; parent = d.parent || '';
          upBtn.disabled = !parent;
          freeEl.textContent = d.free ? '남은 공간 ' + OfflineDir.fmtSize(d.free) : '';
          // 경로 조각
          const s = sep(cur), parts = cur.split(s).filter(Boolean);
          crumb.innerHTML = '';
          let acc = cur.startsWith('\\\\') ? '\\\\' : (s === '/' ? '/' : '');
          parts.forEach((pt, i) => {
            acc = i === 0 && s === '\\' && !acc ? pt + '\\' : acc + (acc.endsWith(s) ? '' : s) + pt;
            const target = acc;
            const b = h(`<button>${esc(pt)}</button>`); b.onclick = () => load(target);
            if (i) crumb.appendChild(h(`<span class="sp">›</span>`));
            crumb.appendChild(b);
          });
          list.innerHTML = '';
          if (!d.dirs.length) list.appendChild(h('<div class="st" style="padding:14px">하위 폴더가 없습니다. 이 폴더를 그대로 선택하거나 [새 폴더]로 만들 수 있습니다.</div>'));
          for (const n of d.dirs) {
            const it = h(`<div class="fpItem">${ic('folder', 'sm')}<span>${esc(n)}</span></div>`);
            it.dataset.n = n;
            if (touch) it.onclick = () => load(join(cur, n));
            else {
              it.onclick = () => setSel(it);
              it.ondblclick = () => load(join(cur, n));
            }
            list.appendChild(it);
          }
          setSel(null);
          $$('.fpSide .fpItem', m).forEach(x => x.classList.toggle('on', (cur.toLowerCase().startsWith(x.dataset.p.toLowerCase()) && x.dataset.p.length > 3) || cur.toLowerCase() === x.dataset.p.toLowerCase()));
          if (!touch) list.focus({ preventScroll: true });
        } catch (e) { if (my === gen) list.innerHTML = `<div class="st" style="padding:14px">${esc(e.message)}</div>`; }
      };
      // 키보드: ↑↓ 고르기 · Enter 들어가기 · Backspace 위로 · Esc 닫기
      const onKey = (e) => {
        if (done || !m.classList.contains('on')) return;
        const typing = e.target && (e.target.tagName === 'INPUT');
        if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); if (typing && e.target !== inp) return; finish(null); return; }
        if (typing) return;
        const items = [...list.querySelectorAll('.fpItem[data-n]')];
        const k = sel ? items.indexOf(sel) : -1;
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); e.stopPropagation(); if (!items.length) return; setSel(items[Math.max(0, Math.min(items.length - 1, k + (e.key === 'ArrowDown' ? 1 : -1)))]); }
        else if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); if (sel) load(join(cur, sel.dataset.n)); else finish(pick() || null); }
        else if (e.key === 'Backspace') { e.preventDefault(); e.stopPropagation(); if (parent) load(parent); }
        else if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) { // 글자를 누르면 그 글자로 시작하는 폴더로
          const ch = e.key.toLowerCase(), from = k + 1;
          const hit = items.slice(from).concat(items.slice(0, from)).find(x => x.dataset.n.toLowerCase().startsWith(ch));
          if (hit) { e.preventDefault(); e.stopPropagation(); setSel(hit); }
        }
      };
      document.addEventListener('keydown', onKey, true);
      list.addEventListener('mousedown', (e) => { if (!e.target.closest('.fpItem')) setSel(null); }); // 빈 곳을 누르면 고르기 취소 (지금 폴더)
      upBtn.onclick = () => { if (parent) load(parent); };
      m.querySelector('.fpX').onclick = () => finish(null);
      m.onmousedown = (e) => { if (e.target === m) m._down = true; };
      inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') { e.preventDefault(); load(inp.value.trim()); } if (e.key === 'Escape') finish(null); };
      m.querySelector('.no').onclick = () => finish(null);
      okBtn.onclick = () => finish(pick() || null);
      m.querySelector('.mk').onclick = () => {
        if (!cur) return;
        const row = h(`<div class="fpItem new">${ic('folder', 'sm')}<input placeholder="새 폴더 이름" maxlength="60"></div>`);
        list.insertBefore(row, list.firstChild);
        const ni = row.querySelector('input'); ni.focus();
        let made = false;
        const mk = async () => {
          if (made) return; made = true;
          const n = ni.value.trim(); if (!n) { row.remove(); return; }
          try { const d = await API.send('/api/fs/mkdir', { Path: cur, Name: n }); load(d.path); }
          catch (e) { toast(e.message, { err: true }); row.remove(); }
        };
        ni.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') mk(); if (e.key === 'Escape') { made = true; row.remove(); } };
        ni.onblur = () => { if (ni.value.trim()) mk(); else row.remove(); };
      };
      // 왼쪽: 즐겨찾기·드라이브 (드라이브는 응답이 늦은 것이 있어도 먼저 보여 줌)
      let first = initial || '';
      try {
        const r = await API.get('/api/fs/list');
        if (done) return;
        side.innerHTML = '<div class="fpH">즐겨찾기</div>';
        (r.places || []).forEach(pl => { const it = h(`<div class="fpItem" data-p="${esc(pl.path)}">${ic('folder', 'sm')}<span>${esc(pl.name)}</span></div>`); it.onclick = () => load(pl.path); side.appendChild(it); });
        side.appendChild(h('<div class="fpH">드라이브</div>'));
        (r.drives || []).forEach(dv => {
          const used = dv.total ? Math.round((1 - dv.free / dv.total) * 100) : 0;
          const it = h(`<div class="fpItem drv" data-p="${esc(dv.path)}">${ic('drive', 'sm')}<div><span>${esc(dv.name)}</span>${dv.total ? `<div class="dbar"><i style="width:${used}%"></i></div><div class="dfree">${OfflineDir.fmtSize(dv.free)} 남음</div>` : ''}</div></div>`);
          it.onclick = () => load(dv.path); side.appendChild(it);
        });
        // 처음 열 폴더: 전에 고른 곳 → 동영상 → 다운로드 → 첫 드라이브
        if (!first) {
          const pl = r.places || [];
          first = ((pl.find(x => x.name === '동영상') || pl.find(x => x.name === '다운로드') || pl[0] || {}).path) || ((r.drives || [])[0] || {}).path || '';
        }
      } catch (e) { side.innerHTML = ''; }
      if (first) load(first); else list.innerHTML = '<div class="st" style="padding:14px">아래에 폴더 경로를 입력해 주세요.</div>';
    });
  },
};

// ---------- 마우스를 올리면 영상 미리보기 (소리 끔, 낮은 화질) ----------
const Preview = {
  gen: 0, el: null,
  can(el, it) {
    return S.hoverPreview !== false && !bmActive() && it && it.id && !it.upcoming && it.type !== 'channel' && it.type !== 'playlist'
      && (el.classList.contains('card') || el.classList.contains('row') || el.classList.contains('short')) && !el.classList.contains('offRow');
  },
  async start(el, it) {
    if (this.el === el || !this.can(el, it)) return;
    this.stop();
    const th = el.querySelector('.thumb'); if (!th) return;
    const gen = ++this.gen; this.el = el; this.th = th;
    // 소리·멀티뷰 버튼은 영상이 나오기 전, 누르자마자 보여 줌 (폰)
    const mb = this.mb = h(`<button class="pvMute" title="소리 켜기/끄기">${ic(this.muted !== false ? 'volOff' : 'volHigh', 'sm')}</button>`);
    mb.onclick = (e) => { e.stopPropagation(); this.muted = !(this.muted !== false); if (this.v) this.v.muted = this.muted; mb.innerHTML = ic(this.muted ? 'volOff' : 'volHigh', 'sm'); };
    th.appendChild(mb);
    if (window.TDAndroid && !(it.type === 'short' || el.classList.contains('short'))) {
      const db = this.db = h(`<button class="pvDeck" title="멀티뷰에 추가">${ic('deck', 'sm')}</button>`);
      ['pointerdown', 'touchstart'].forEach(ev => db.addEventListener(ev, (e) => e.stopPropagation(), { passive: true }));
      db.onclick = (e) => { e.stopPropagation(); e.preventDefault(); Deck.add(Object.assign({}, it, { start: Math.floor((this.v && this.v.currentTime) || 0) })); };
      th.appendChild(db);
    }
    if (window.TDAndroid) th.classList.add('pvWait');
    let info;
    try { info = await API.get('/api/play?id=' + it.id); } catch (e) { if (gen === this.gen) this.stop(); return; }
    const live = !!(info && info.live && info.hls);
    if (gen !== this.gen) return;
    if (!info || (!info.hlsMaster && !live)) { this.stop(); return; }
    const v = this.v = document.createElement('video');
    v.className = 'pv'; v.muted = this.muted !== false; v.playsInline = true;
    const bar = this.bar = h('<div class="pvBar" title="눌러서(끌어서) 원하는 곳으로"><i></i><b class="pvT"></b></div>');
    // 진행 막대: 누르거나 끌어서 원하는 곳으로 (카드를 열지 않게 클릭은 여기서 멈춤)
    const tl = bar.querySelector('.pvT');
    const at = (e) => { const r = bar.getBoundingClientRect(); return Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)); };
    const label = (f) => { if (!v.duration) return; tl.textContent = fmtTime(f * v.duration) + ' / ' + fmtTime(v.duration); tl.style.left = Math.min(92, Math.max(8, f * 100)) + '%'; };
    const seek = (f) => { if (!v.duration || !isFinite(v.duration)) return; v.currentTime = f * v.duration; bar.firstChild.style.width = (f * 100) + '%'; };
    bar.addEventListener('pointerdown', (e) => { e.stopPropagation(); e.preventDefault(); try { bar.setPointerCapture(e.pointerId); } catch (x) { } bar.classList.add('drag'); const f = at(e); label(f); seek(f); });
    bar.addEventListener('pointermove', (e) => { const f = at(e); label(f); if (bar.classList.contains('drag')) seek(f); });
    const end = () => bar.classList.remove('drag');
    bar.addEventListener('pointerup', end); bar.addEventListener('pointercancel', end);
    bar.addEventListener('click', (e) => { e.stopPropagation(); e.preventDefault(); });
    th.insertBefore(v, mb); th.insertBefore(bar, mb);
    let eng;
    if (live) {
      // 실시간: 지금 방송 중인 장면부터
      th.classList.add('pvLive');
      eng = this.eng = new Engine.HlsEng(v, info.hls, () => this.stop(), { live: true, tile: true, cap: '480' });
    } else {
      const fams = info.hlsFams || {};
      const fam = fams.avc1 ? 'avc1' : (Object.keys(fams)[0] || 'avc1');
      const hs = HIST.get(it.id);
      const start = hs && hs.pos > 10 && hs.len && hs.pos < hs.len - 30 ? hs.pos : 0;
      if (typeof Player !== 'undefined' && Player.dashIds && Player.dashIds.has(it.id)) {
        // 빠른 방식(HLS)에서 소리가 비었던 영상: 미리보기도 다른 방식(DASH)으로
        try {
          const full = info.fast || !(info.audio && info.audio.length) ? await API.get('/api/play?full=1&id=' + it.id) : info;
          if (gen !== this.gen) return;
          const fmt = Engine.pick(Engine.usable(full, S.codec), '480', 270, '480'), aud = (full.audio || [])[0];
          if (fmt && aud) {
            eng = this.eng = new Engine.Dash(v, { id: it.id, video: fmt, audio: aud, duration: full.duration, ahead: 15, onFail: () => this.stop() });
            try { await eng.start(start); } catch (e) { if (gen === this.gen) this.stop(); return; }
            return this.ready(gen, v, th, bar, eng);
          }
        } catch (e) { }
      }
      eng = this.eng = new Engine.HlsEng(v, info.hlsMaster + '&fam=' + fam, () => this.stop(), { start, tile: true, cap: '480', quick: true });
    }
    try { await eng.start(); } catch (e) { if (gen === this.gen) this.stop(); return; }
    this.ready(gen, v, th, bar, eng);
  },
  ready(gen, v, th, bar, eng) {
    if (gen !== this.gen) { eng.destroy(); return; }
    v.addEventListener('playing', () => { if (gen === this.gen) th.classList.add('pvOn'); });
    v.addEventListener('timeupdate', () => { if (v.duration && !bar.classList.contains('drag')) bar.firstChild.style.width = (v.currentTime / v.duration * 100) + '%'; });
    v.play().catch(() => { });
  },
  stop() {
    this.gen++;
    if (this.eng) { try { this.eng.destroy(); } catch (e) { } }
    if (this.v) { this.v.pause(); this.v.removeAttribute('src'); this.v.load(); this.v.remove(); }
    if (this.bar) this.bar.remove();
    if (this.mb) this.mb.remove();
    if (this.db) { this.db.remove(); this.db = null; }
    if (this.th) { this.th.classList.remove('pvOn', 'pvLive', 'pvWait'); this.th.querySelectorAll('.pvBtn').forEach(b => b.remove()); }
    this.eng = this.v = this.bar = this.mb = this.th = this.el = null;
  },
};
window.addEventListener('hashchange', () => Preview.stop());
window.addEventListener('blur', () => Preview.stop());
