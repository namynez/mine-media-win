'use strict';
// ============ Shorts: 세로 영상을 위아래로 넘겨 보기 ============

const Shorts = {
  list: [], idx: 0, cont: null, loadingMore: false, player: null, root: null, info: null, cmOpen: false,

  async show(v, startId) {
    this.root = v;
    v.className = 'view full';
    v.innerHTML = `<div class="shorts">
      <div class="shStage">
        <div class="shCard">
          <div class="shTopBar">
            <div class="shGrp"><button class="ibtn shPlay" title="재생/멈춤 (Space)">${ic('pause')}</button><button class="ibtn shMute" title="소리 (M)">${ic('volHigh')}</button></div>
            <div style="flex:1"></div>
            <div class="shGrp"><button class="ibtn shCC" title="자막 (C)">${ic('cc')}</button><button class="ibtn shMore" title="더보기">${ic('more')}</button><button class="ibtn shFS" title="전체 화면 (F)">${ic('fullscreen')}</button></div>
          </div>
          <button class="ibtn shPlayC" title="재생/멈춤">${ic('pause')}</button>
          <div class="shInfo"><div class="shCh"><img class="av"><b></b><button class="btn sm white subBtn">구독</button></div><div class="shTtl"></div></div>
        </div>
        <div class="shActs">
          <button class="shA lk" title="좋아요">${ic('like')}<span>좋아요</span></button>
          <button class="shA dk" title="싫어요">${ic('dislike')}<span>싫어요</span></button>
          <button class="shA cm" title="댓글">${ic('subs')}<span>댓글</span></button>
          <button class="shA sh" title="공유">${ic(window.TDAndroid ? 'share' : 'link')}<span>공유</span></button>
          ${window.TDAndroid ? `<button class="shA cp" title="주소 복사">${ic('link')}<span>주소 복사</span></button>` : ''}
          <button class="shA ds" title="설명">${ic('notes')}<span>설명</span></button>
          <button class="shA dkk" title="멀티뷰에 추가">${ic('deck')}<span>멀티뷰</span></button>
        </div>
      </div>
      <div class="shNav"><button class="ibtn up" title="이전 (↑)">${ic('expandLess')}</button><button class="ibtn dn" title="다음 (↓)">${ic('expandMore')}</button></div>
      <div class="shCm"><div class="shCmHead"><b class="shCmT">댓글</b><button class="ibtn x">${ic('close')}</button></div><div class="shCmBody comments"></div></div>
    </div>`;
    const card = v.querySelector('.shCard');
    if (!this.player) {
      this.player = new Player({ mode: 'tile', noCap: true, capsOK: true, onClick: () => this.tapVideo(), onState: () => this.updBtns(), onDbl: () => { } });
      this.player.v.loop = true;
    }
    card.insertBefore(this.player.el, card.firstChild);
    this.player.el.classList.add('shortPl');
    v.querySelector('.shPlay').onclick = () => this.toggle();
    v.querySelector('.shPlayC').onclick = (e) => { e.stopPropagation(); this.toggle(); }; // 안드로이드: 화면 가운데 ▶/❚❚
    v.querySelector('.shMute').onclick = () => { const pv = this.player.v; pv.muted = !pv.muted; this.updBtns(); };
    v.querySelector('.up').onclick = () => this.go(-1);
    v.querySelector('.dn').onclick = () => this.go(1);
    v.querySelector('.shCm .x').onclick = () => this.toggleComments(false);
    v.querySelector('.cm').onclick = () => this.showPanel('cm');
    v.querySelector('.ds').onclick = () => this.showPanel('desc');
    const cp = v.querySelector('.cp'); if (cp) cp.onclick = () => copyText('https://youtube.com/shorts/' + this.cur().id);
    v.querySelector('.sh').onclick = () => { const u = 'https://youtube.com/shorts/' + this.cur().id; if (window.tdShare) tdShare((this.info && this.info.title) || '', u); else copyText(u); };
    v.querySelector('.dkk').onclick = () => Deck.add(Object.assign({ type: 'video' }, this.curMeta()));
    // 화면 표시(위 버튼·오른쪽 버튼·아래 채널·제목): 한 번 누르면 모두 보였다가 2초 동안 조작이 없으면 사라짐
    const stage = v.querySelector('.shStage');
    stage.addEventListener('pointerdown', (e) => { this.lastPtr = e.pointerType; if (this.ovOn() && e.target.closest('.shTopBar,.shActs,.shInfo,.shPlayC,.ctrl')) this.showOv(); }, true);
    // PC: 마우스가 영상 안에 있으면 보이고(움직임 없이 2초 지나면 숨김), 영상 밖으로 나가면 바로 숨김
    const shCard = v.querySelector('.shCard');
    shCard.addEventListener('pointermove', (e) => { if (e.pointerType === 'mouse') this.showOv(); });
    shCard.addEventListener('pointerleave', (e) => { if (e.pointerType === 'mouse') this.leaveOv(); });
    v.querySelector('.shCC').onclick = (e) => { e.stopPropagation(); this.toggleCC(); };
    v.querySelector('.shFS').onclick = (e) => { e.stopPropagation(); this.toggleFS(); };
    v.querySelector('.shMore').onclick = (e) => { e.stopPropagation(); this.openMenu(e.currentTarget); };
    v.querySelector('.lk').onclick = () => this.like('LIKE');
    v.querySelector('.dk').onclick = () => this.like('DISLIKE');
    let wheelT = 0;
    v.querySelector('.shorts').addEventListener('wheel', (e) => {
      if (e.target.closest('.shCm')) return;
      e.preventDefault();
      const now = performance.now(); if (now - wheelT < 650 || Math.abs(e.deltaY) < 20) return;
      wheelT = now; this.go(e.deltaY > 0 ? 1 : -1);
    }, { passive: false });
    // 터치: 위아래로 밀어서 다음·이전 (폰)
    let sw = null;
    stage.addEventListener('pointerdown', (e) => { if (e.pointerType === 'touch' && !e.target.closest('.shCm')) sw = { x: e.clientX, y: e.clientY, t: Date.now() }; }, true);
    stage.addEventListener('pointerup', (e) => {
      if (!sw || e.pointerType !== 'touch') return;
      const dx = e.clientX - sw.x, dy = e.clientY - sw.y, dt = Date.now() - sw.t; sw = null;
      if (Math.abs(dy) > 60 && Math.abs(dy) > Math.abs(dx) * 1.5 && dt < 900) {
        if (this.player) { this.player.skipTap = true; clearTimeout(this.player.holdT); }
        this.go(dy < 0 ? 1 : -1);
      }
    }, true);
    stage.addEventListener('pointercancel', () => { sw = null; }, true);
    // 목록 준비
    const keep = startId && this.list.some(x => x.id === startId);
    if (!keep) {
      this.list = startId ? [{ id: startId, type: 'short' }] : []; this.idx = 0; this.cont = null;
      card.classList.add('loadingCard');
      try {
        const d = await API.get('/api/shorts');
        this.list = this.list.concat((d.items || []).filter(x => x.id !== startId && allowed(x, true)));
        this.cont = d.cont || null;
      } catch (e) { if (!this.list.length) { v.innerHTML = ''; v.appendChild(errorBox(e, () => route(true))); return; } }
      card.classList.remove('loadingCard');
    } else this.idx = this.list.findIndex(x => x.id === startId);
    if (!this.list.length) { v.innerHTML = ''; v.appendChild(emptyBox('shorts', 'Shorts를 불러오지 못했습니다', '')); return; }
    this.play(this.idx);
  },

  cur() { return this.list[this.idx]; },
  curMeta() { const c = this.cur(); return Object.assign({ id: c.id, thumb: hq(c.id) }, META.get(c.id) || {}, this.info && this.info.id === c.id ? { title: this.info.title, channel: this.info.channel, channelId: this.info.channelId, avatar: this.info.avatar } : {}); },

  async play(i) {
    if (i < 0 || i >= this.list.length) return;
    this.idx = i;
    const it = this.list[i];
    history.replaceState(null, '', '#/shorts/' + it.id);
    const card = this.root.querySelector('.shCard');
    card.classList.remove('slide'); void card.offsetWidth; card.classList.add('slide');
    const meta = Object.assign({ thumb: `https://i.ytimg.com/vi/${it.id}/oar2.jpg` }, META.get(it.id) || {}, { id: it.id });
    this.renderInfo({ title: meta.title || '', channel: meta.channel || '', avatar: meta.avatar || '' });
    this.player.load(meta, { autoplay: true });
    this.player.v.loop = true;
    this.showOv(); // 새 쇼츠: 잠깐 보였다가 사라짐
    // 다음 쇼츠 미리 준비
    if (!bmActive()) for (const n of this.list.slice(i + 1, i + 3)) fetch('/api/prep?id=' + n.id).catch(() => { }); // 브라우저 모드는 유튜브 플레이어가 받음
    if (i >= this.list.length - 4) this.more();
    this.info = null;
    try {
      const w = await API.get('/api/watch?id=' + it.id);
      if (this.cur() !== it) return;
      this.info = w; remember({ id: it.id, type: 'video', title: w.title, channel: w.channel, channelId: w.channelId, avatar: w.avatar });
      this.renderInfo(w);
      if (this.cmOpen) { if (this.panel === 'desc') this.renderDesc(); else this.loadComments(); }
    } catch (e) { }
  },

  // 미디어키·블루투스(AVRCP)·Windows 미디어 창: 재생/멈춤, 다음/이전 쇼츠 (PC). 안드로이드는 앱의 미디어 세션이 받음
  mediaSession(w) {
    if (window.TDAndroid) { if (window.tdMediaRefresh) tdMediaRefresh(); return; }
    if (!('mediaSession' in navigator) || !this.player) return;
    const ms = navigator.mediaSession, it = this.cur && this.cur();
    try {
      ms.metadata = new MediaMetadata({ title: (w && w.title) || '', artist: (w && w.channel) || '', album: 'TubeDeck Shorts',
        artwork: it ? [{ src: `https://i.ytimg.com/vi/${it.id}/oar2.jpg`, sizes: '405x720', type: 'image/jpeg' }] : [] });
      const set = (a, f) => { try { ms.setActionHandler(a, f); } catch (e) { } };
      set('play', () => mediaBtn('play', this.player));
      set('pause', () => mediaBtn('pause', this.player));
      set('nexttrack', () => this.go(1));
      set('previoustrack', () => this.go(-1));
      set('seekbackward', () => this.player.seek(Math.max(0, this.player.v.currentTime - 5)));
      set('seekforward', () => this.player.seek(this.player.v.currentTime + 5));
      set('seekto', (d) => this.player.seek(d.seekTime));
    } catch (e) { }
  },
  renderInfo(w) {
    this.mediaSession(w);
    const r = this.root; if (!r) return;
    r.querySelector('.shTtl').textContent = w.title || '';
    r.querySelector('.shCh b').textContent = w.channel || '';
    const av = r.querySelector('.shCh .av'); av.src = w.avatar || ''; av.style.visibility = w.avatar ? '' : 'hidden';
    const sb = r.querySelector('.subBtn');
    sb.style.display = w.channelId ? '' : 'none';
    const sub = w.auth ? w.subscribed : isSubscribed(w.channelId);
    delete sb.dataset.on;
    setSubBtn(sb, sub);
    sb.onclick = (e) => { e.stopPropagation(); const cur = sb.dataset.on ? sb.dataset.on === '1' : sub; toggleSub({ id: w.channelId, title: w.channel, avatar: w.avatar }, sb, w.auth ? cur : undefined); };
    r.querySelector('.shCh b').onclick = r.querySelector('.shCh .av').onclick = () => w.channelId && go('#/channel/' + w.channelId);
    this.likeState = w.likeStatus || 'INDIFFERENT';
    r.querySelector('.lk span').textContent = w.likes || '좋아요';
    r.querySelector('.cm span').textContent = w.commentsCount || '댓글';
    this.updLike();
  },
  updLike() {
    const r = this.root; if (!r) return;
    r.querySelector('.lk').classList.toggle('on', this.likeState === 'LIKE');
    r.querySelector('.dk').classList.toggle('on', this.likeState === 'DISLIKE');
  },
  async like(want) {
    if (!ACCT.loggedIn) { toast('YouTube에 로그인하면 좋아요를 누를 수 있습니다', { action: '로그인', onAction: Login.open }); return; }
    const id = this.cur().id, prev = this.likeState, next = prev === want ? 'INDIFFERENT' : want;
    this.likeState = next; this.updLike();
    try { await API.send('/api/act/like', { ID: id, Action: next === 'LIKE' ? 'like' : next === 'DISLIKE' ? 'dislike' : 'none' }); }
    catch (e) { this.likeState = prev; this.updLike(); toast('반영하지 못했습니다: ' + e.message, { err: true }); }
  },
  // 누르면 재생/멈춤 + 가운데에 ▶ / ❚❚ 를 잠깐 보여 줌 (다른 앱처럼)
  toggle() { const pv = this.player.v; const play = pv.paused; if (play) this.player.play(); else this.player.pause(); if (!window.TDAndroid) this.player.flash(play ? 'play' : 'pause', true); this.updBtns(); },
  updBtns() {
    const r = this.root; if (!r || !r.isConnected) return;
    const pv = this.player.v;
    r.querySelector('.shPlay').innerHTML = ic(pv.paused ? 'play' : 'pause');
    r.querySelector('.shPlayC').innerHTML = ic(pv.paused ? 'play' : 'pause');
    r.querySelector('.shMute').innerHTML = ic(pv.muted ? 'volOff' : 'volHigh');
    const caps = (this.player.info && this.player.info.captions) || [];
    const cc = r.querySelector('.shCC'); if (cc) { cc.classList.toggle('on', !!this.player.capCur); cc.classList.toggle('dis', !caps.length); }
    if (pv.paused) { clearTimeout(this.ovT); r.querySelector('.shorts').classList.add('ovOn'); } else if (this.ovOn()) this.showOv(); // 멈추면 계속 보이고, 재생하면 2초 뒤 숨김
  },
  ovOn() { const sh = this.root && this.root.querySelector('.shorts'); return !!(sh && sh.classList.contains('ovOn')); },
  showOv(ms) {
    const sh = this.root && this.root.querySelector('.shorts'); if (!sh) return;
    sh.classList.add('ovOn'); clearTimeout(this.ovT);
    const hide = () => {
      if (!this.player) return;
      if (this.player.v.paused || this.cmOpen) { this.ovT = setTimeout(hide, 1000); return; } // 멈춤(불러오는 중 포함)·댓글/설명 창이 열려 있으면 계속 보임
      if (document.querySelector('.menu')) { this.ovT = setTimeout(hide, 1000); return; } // 메뉴를 보는 중
      sh.classList.remove('ovOn');
    };
    this.ovT = setTimeout(hide, ms || 2000);
  },
  leaveOv() {
    const sh = this.root && this.root.querySelector('.shorts'); if (!sh) return;
    if (this.cmOpen || document.querySelector('.menu')) return; // 메뉴·댓글 창을 보는 중이면 그대로 (닫힌 뒤 숨김)
    clearTimeout(this.ovT); sh.classList.remove('ovOn');
  },
  hideOv() { const sh = this.root && this.root.querySelector('.shorts'); if (sh && this.player && !this.player.v.paused) { clearTimeout(this.ovT); sh.classList.remove('ovOn'); } },
  // 영상을 눌렀을 때: 터치 → 화면 표시 보이기/숨기기 (재생/멈춤은 위쪽 버튼으로), 마우스 → 재생/멈춤
  tapVideo() {
    if (this.lastPtr === 'mouse') { this.toggle(); this.showOv(); return; }
    if (this.ovOn()) this.hideOv(); else this.showOv();
  },
  // 자막 켜기/끄기 (유튜브 쇼츠의 CC)
  toggleCC() { this.player.toggleCaptions(); this.updBtns(); },
  // 전체 화면: 쇼츠 카드(영상+위 버튼+제목)를 화면 가득
  toggleFS() {
    const card = this.root && this.root.querySelector('.shCard'); if (!card) return;
    if (window.TVNav && TVNav.on) { IosFS.toggle(card); return; } // TV: 앱 화면 안에서 꽉 채움
    if (document.fullscreenElement) document.exitFullscreen().catch(() => { });
    else card.requestFullscreen().catch(() => { });
  },
  // ⋮ 메뉴: 설명 · 자막 · 전체 화면 · 재생 속도 · 주소 복사 · 유튜브에서 열기 · 채널 추천 안 함
  openMenu(btn) {
    const p = this.player, it = this.cur(), w = this.info || {};
    const r = btn.getBoundingClientRect(), x = r.right - 240, y = r.bottom + 6;
    const caps = (p.info && p.info.captions) || [];
    const rate = p.v.playbackRate;
    const rateName = (x) => x === 1 ? '보통' : x + 'x';
    const sub = (items) => setTimeout(() => popMenu(x, y, items), 0);
    popMenu(x, y, [
      { icon: 'notes', label: '설명', fn: () => this.showPanel('desc') },
      { icon: 'cc', label: '자막 · ' + (p.capCur ? p.capCur.name : (caps.length ? '꺼짐' : '없음')), fn: () => {
        if (!caps.length) { p.toastIn('자막이 없는 영상입니다'); return; }
        sub([{ icon: p.capCur ? 'close' : 'check', label: '끄기', fn: () => { p.setupCaptions(null); S.captions = false; saveSettings({ captions: false }); this.updBtns(); } }]
          .concat(caps.map(c => ({ icon: p.capCur && p.capCur.url === c.url ? 'check' : 'cc', label: c.name, fn: () => { p.setupCaptions(c); S.captions = true; saveSettings({ captions: true }); this.updBtns(); } }))));
      } },
      { icon: document.fullscreenElement ? 'fullscreenExit' : 'fullscreen', label: document.fullscreenElement ? '전체 화면 끝내기' : '전체 화면', fn: () => this.toggleFS() },
      { icon: 'speed', label: '재생 속도 · ' + rateName(rate), fn: () => sub([0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2].map(v => ({ icon: v === rate ? 'check' : 'speed', label: rateName(v), fn: () => { p.v.playbackRate = v; } }))) },
      '-',
      { icon: 'link', label: '주소 복사', fn: () => copyText('https://youtube.com/shorts/' + it.id) },
      { icon: 'open', label: '유튜브에서 열기', fn: () => window.open('https://www.youtube.com/shorts/' + it.id, '_blank') },
      (w.channelId || w.channel) ? { icon: 'block', label: '채널 추천 안 함', fn: () => { blockChannel({ channelId: w.channelId, channel: w.channel }); this.go(1); } } : null,
    ].filter(Boolean));
  },
  go(d) {
    const n = this.idx + d;
    if (n < 0) return;
    if (n >= this.list.length) { this.more().then(() => { if (n < this.list.length) this.play(n); }); return; }
    this.play(n);
  },
  async more() {
    if (this.loadingMore || !this.cont) return;
    this.loadingMore = true;
    try {
      const d = await API.get('/api/shorts?token=' + encodeURIComponent(this.cont));
      const have = new Set(this.list.map(x => x.id));
      for (const it of d.items || []) if (!have.has(it.id) && allowed(it, true)) this.list.push(it);
      this.cont = d.cont || null;
    } catch (e) { }
    this.loadingMore = false;
  },
  toggleComments(force) {
    if (force === false) return this.showPanel(null);
    return this.showPanel(force === true || !this.cmOpen || this.panel !== 'cm' ? 'cm' : null);
  },
  // 오른쪽(폰은 아래) 칸: 'cm' 댓글 · 'desc' 설명 · null 닫기. 같은 버튼을 다시 누르면 닫힘
  showPanel(kind) {
    if (kind && this.cmOpen && this.panel === kind) kind = null;
    this.panel = kind; this.cmOpen = !!kind;
    this.root.querySelector('.shorts').classList.toggle('cmOn', this.cmOpen);
    this.showOv(); // 창을 닫으면 2초 뒤 숨김
    this.root.querySelector('.shCmT').textContent = kind === 'desc' ? '설명' : '댓글';
    if (kind === 'cm') this.loadComments();
    else if (kind === 'desc') this.renderDesc();
  },
  renderDesc() {
    const body = this.root.querySelector('.shCmBody'); body.dataset.id = '';
    const w = this.info;
    if (!w) { body.innerHTML = '<div class="st" style="padding:16px">정보를 불러오는 중…</div>'; return; }
    const stat = (v, l) => v ? `<div><b>${esc(String(v).replace(/^조회수\s*/, '').replace(/회$/, ''))}</b><span>${l}</span></div>` : '';
    body.innerHTML = `<div class="shDesc"><div class="shDTtl">${esc(w.title || '')}</div>
      <div class="shDStats">${stat(w.likes, '좋아요')}${stat(w.views, '조회수')}${w.dateRel || w.date ? `<div><b>${esc(w.dateRel || w.date)}</b><span>게시</span></div>` : ''}</div>
      ${w.desc ? `<div class="shDText">${linkify(w.desc)}</div>` : '<div class="st">설명이 없습니다.</div>'}
      ${w.channel ? `<div class="shDCh">${w.avatar ? `<img class="av" src="${esc(w.avatar)}">` : ''}<div><b>${esc(w.channel)}</b><div class="st">${esc(w.subs || '')}</div></div></div>` : ''}</div>`;
    const ch = body.querySelector('.shDCh'); if (ch && w.channelId) ch.onclick = () => go('#/channel/' + w.channelId);
  },
  loadComments() {
    const body = this.root.querySelector('.shCmBody');
    if (!this.info || !this.info.commentsToken) { body.innerHTML = '<div class="st" style="padding:16px">댓글을 볼 수 없습니다.</div>'; return; }
    if (body.dataset.id === this.info.id) return;
    body.dataset.id = this.info.id;
    Comments.load(body, this.info.commentsToken, this.info.commentsCount);
  },
  key(e) {
    const k = e.key;
    if (k === 'ArrowDown' || k === 'PageDown' || k === 'j' || k === 'J') { this.go(1); return true; }
    if (k === 'ArrowUp' || k === 'PageUp' || k === 'k' || k === 'K') { this.go(-1); return true; }
    if (k === ' ') { this.toggle(); return true; }
    if (k === 'm' || k === 'M') { this.player.v.muted = !this.player.v.muted; this.updBtns(); return true; }
    if (k === 'ArrowLeft') { this.player.seek(this.player.v.currentTime - 3); return true; }
    if (k === 'ArrowRight') { this.player.seek(this.player.v.currentTime + 3); return true; }
    if (k === 'c' || k === 'C') { this.toggleComments(); return true; }
    return false;
  },
  leave() {
    if (this.player) { this.player.stop(); this.player.el.remove(); }
    if (!window.TDAndroid && 'mediaSession' in navigator) { // 쇼츠를 떠나면 미디어키 연결을 풂 (영상 화면은 자기 것을 다시 연결)
      const ms = navigator.mediaSession;
      try { ms.metadata = null; } catch (e) { }
      for (const a of ['play', 'pause', 'nexttrack', 'previoustrack', 'seekbackward', 'seekforward', 'seekto']) { try { ms.setActionHandler(a, null); } catch (e) { } }
    }
    this.cmOpen = false;
  },
};
