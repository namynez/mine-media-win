'use strict';
// ---------------- 녹화 (PC) ----------------
// 일반 영상: 구간 녹화 (시작·끝 표시 → 그 구간만 정확히 잘라 mp4)
// 생방송: 누른 때부터 멈출 때까지
// 저장: 동영상 › MineMedia 녹화, 내 동영상에 바로 보임. 진행은 화면 아래 녹화 줄(어느 화면에서나)과 재생기의 빨간 표시
const Rec = {
  list: [], _t: null, _seen: new Set(), _first: true,
  can() { return !window.TDAndroid && !window.TDiOS && !window.__REMOTE && !window.MMNative && !(window.webkit && window.webkit.messageHandlers); },
  active() { return this.list.filter(r => r.state === 'prepare' || r.state === 'running' || r.state === 'finishing'); },
  liveOf(id) { return this.list.find(r => r.kind === 'live' && r.id === id && (r.state === 'prepare' || r.state === 'running')); },
  async clip(id, title, start, end) {
    const r = await API.send('/api/rec/clip', { id, title, start, end });
    toast(`구간 녹화를 시작했어요 (${fmtTime(start)} ~ ${fmtTime(end)}) · 화면 아래에서 진행을 볼 수 있어요`);
    this.kick(); return r;
  },
  async live(id, title, back) {
    const r = await API.send('/api/rec/live', { id, title, back: back || 0 });
    toast(back ? `녹화를 시작했어요 (되돌아갈 수 있는 만큼, 최대 ${Math.round(back / 60)}분 전부터)` : '녹화를 시작했어요 · 멈출 때까지 담아요');
    this.kick(); return r;
  },
  stop(rid) { return API.send('/api/rec/stop', { rid }).then(() => this.kick()).catch(e => toast('멈추지 못했어요: ' + e.message, { err: true })); },
  reveal(rid) { fetch('/api/rec/reveal', { method: 'POST', body: JSON.stringify({ rid }) }); },
  kick() { clearTimeout(this._t); this.poll(); },
  async poll() {
    clearTimeout(this._t);
    if (!this.can()) return;
    try {
      const d = await API.get('/api/rec/list');
      this.list = d.recs || [];
    } catch (e) { }
    for (const r of this.list) { // 끝난 것 알림 (처음 읽을 때 이미 끝나 있던 것은 조용히)
      if ((r.state === 'done' || r.state === 'error') && !this._seen.has(r.rid)) {
        this._seen.add(r.rid);
        if (this._first) continue;
        if (r.state === 'done') toast('녹화를 저장했어요: ' + (r.title || '') + ' (동영상 › MineMedia 녹화)', { ms: 7000, action: '재생', onAction: () => r.lv ? LV.open(r.lv) : this.reveal(r.rid) });
        else toast('녹화하지 못했어요: ' + (r.err || ''), { err: true, ms: 7000 });
      }
    }
    this._first = false;
    this.render();
    this._t = setTimeout(() => this.poll(), this.active().length ? 1000 : 15000);
  },
  label(r) {
    if (r.state === 'prepare') return '준비 중…';
    if (r.state === 'finishing') return '저장 중…';
    if (r.kind === 'live') return fmtTime(r.secs || 0) + (r.back ? ` (${Math.round(r.back)}초 전부터)` : '');
    return Math.round((r.progress || 0) * 100) + '%';
  },
  render() {
    const act = this.active();
    let bar = document.getElementById('recbar');
    if (!act.length) { if (bar) bar.remove(); }
    else {
      if (!bar) { bar = h('<div id="recbar"></div>'); document.body.appendChild(bar); }
      bar.innerHTML = act.map(r => `<div class="rb" data-rid="${esc(r.rid)}"><i></i><b>${r.kind === 'live' ? '녹화 중' : '구간 녹화'}</b><span class="t">${esc(this.label(r))}</span><span class="n">${esc(r.title || '')}</span>` +
        (r.state === 'finishing' ? '' : `<button class="btn sm">${r.kind === 'live' ? '■ 멈추기' : '취소'}</button>`) + '</div>').join('');
      for (const el of bar.querySelectorAll('.rb')) {
        const b = el.querySelector('button');
        if (b) b.onclick = () => this.stop(el.dataset.rid);
      }
    }
    for (const b of document.querySelectorAll('.recBadge')) { // 재생기의 빨간 표시 (그 생방송을 녹화 중일 때)
      const r = b.dataset.id && this.liveOf(b.dataset.id);
      b.style.display = r ? '' : 'none';
      if (r) { b.querySelector('span').textContent = '녹화 ' + this.label(r); b.onclick = (e) => { e.stopPropagation(); this.stop(r.rid); }; }
    }
  },
};
if (Rec.can()) setTimeout(() => Rec.poll(), 1500);
