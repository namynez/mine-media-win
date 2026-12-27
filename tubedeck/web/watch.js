'use strict';
// ============ 영상 보기 화면 + 미니 플레이어 ============

function linkify(text) {
  let s = esc(text);
  s = s.replace(/(https?:\/\/[^\s<]+)/g, (u) => `<a href="${u}" target="_blank" rel="noopener">${u.length > 70 ? u.slice(0, 67) + '…' : u}</a>`);
  s = s.replace(/(^|[\s(])((?:\d{1,2}:)?\d{1,2}:\d{2})(?=[\s),.]|$)/gm, (m, pre, t) => {
    const sec = t.split(':').reduce((a, b) => a * 60 + (+b), 0);
    return `${pre}<span class="ts" data-t="${sec}">${t}</span>`;
  });
  s = s.replace(/(^|\s)(#[^\s#<]+)/g, (m, pre, tag) => `${pre}<a href="#/search?q=${encodeURIComponent(tag)}">${tag}</a>`);
  return s;
}

const Watch = {
  player: null, cur: null, info: null, docked: false, list: null, related: [], lastSave: 0, slot: null,
  back: [], // 이번에 본 앞 영상들 (⏮ 이전 영상): 재생목록이 아니어도 바로 앞에 보던 영상으로
  pushBack(id) {
    if (!id || this.goingBack) return;
    const m = Object.assign({ id, type: 'video' }, META.get(id) || {});
    this.back = this.back.filter(x => x.id !== id); this.back.push(m);
    if (this.back.length > 50) this.back.shift();
  },

  init() {
    this.player = new Player({
      mode: 'main', tvn: true, // TV 모드: 영상 칸 안에서 안드로이드 기본 영상 재생기로 (tvnative.js)
      onEnded: () => this.ended(),
      onNext: () => this.next(true),
      onPrev: () => this.prev(),
      hasPrev: () => { const l = this.list; return !!(l && l.index > 0 && l.items[l.index - 1]) || this.back.some(x => x.id !== this.cur); },
      onTime: (t, d) => this.time(t, d),
      onState: (s) => { if (s === 'pause') this.saveHist(true); this.updDock(); },
      onTheater: () => this.toggleTheater(),
      onChapter: (c) => this.markChapter(c),
      onChapters: () => { const c = $('.chapters'); if (c) c.scrollIntoView({ behavior: 'smooth', block: 'center' }); },
      onClickMini: (e, touch) => this.dockClick(e, touch),
      isDocked: () => this.docked,
      onPipBack: () => { if (this.docked) this.expand(); }, // PIP의 [탭으로 돌아가기]: 다른 화면에 있었으면 영상 화면으로
      onMembers: (m, id) => { this.mbr = { id, m }; this.joinAuto(); },
    });
    const d = $('#dock');
    d.innerHTML = `<div class="dslot"></div><div class="dbar"><div class="dt"><b></b><span></span></div>
      <button class="ibtn dp" title="재생/멈춤">${ic('pause')}</button><button class="ibtn dn" title="다음">${ic('next')}</button>
      <button class="ibtn de" title="영상 화면으로 돌아가기">${ic('open')}</button><button class="ibtn dc" title="닫기">${ic('close')}</button></div>`;
    d.querySelector('.dt').onclick = () => { if (!this.dockDragged) this.expand(); };
    d.querySelector('.de').onclick = () => this.expand();
    d.querySelector('.dp').onclick = () => this.player.toggle();
    d.querySelector('.dn').onclick = () => this.next(true);
    d.querySelector('.dc').onclick = () => this.close();
    this.dockDrag(d);
    addEventListener('resize', () => { if (this.docked) this.dockPlace(); });
  },

  // ---- 구석의 작은 화면: 한 번 누르기 = 재생/멈춤(PC) · 조작 버튼 보이기(폰), 두 번 = 크게/작게, 끌어서 옮기기 ----
  dockClick(e, touch) {
    if (!this.docked) return false;
    if (this.dockDragged) { this.dockDragged = false; return true; }
    if (this._dockTapT) { clearTimeout(this._dockTapT); this._dockTapT = null; this.dockSize(!$('#dock').classList.contains('big')); return true; }
    this._dockTapT = setTimeout(() => {
      this._dockTapT = null;
      const p = this.player;
      if (touch) { if (p.el.classList.contains('ui') && !p.v.paused) { p.el.classList.remove('ui'); clearTimeout(p.uiT); } else p.ui(); }
      else p.toggle();
    }, 260);
    return true;
  },
  dockSave() { try { const d = $('#dock'); localStorage.setItem('tdDock', JSON.stringify({ x: d.style.left ? parseFloat(d.style.left) : null, y: d.style.top ? parseFloat(d.style.top) : null, big: d.classList.contains('big') })); } catch (e) { } },
  dockLoad() { try { return JSON.parse(localStorage.getItem('tdDock') || '{}') || {}; } catch (e) { return {}; } },
  // 화면 밖으로 나가지 않게 (창 크기가 바뀌어도)
  dockPlace(x, y) {
    const d = $('#dock'); if (!d.classList.contains('on')) return;
    const r = d.getBoundingClientRect();
    if (x == null) { if (!d.style.left) return; x = r.left; y = r.top; }
    const m = 6;
    x = Math.max(m, Math.min(innerWidth - r.width - m, x));
    y = Math.max(m, Math.min(innerHeight - r.height - m, y));
    d.style.left = x + 'px'; d.style.top = y + 'px'; d.style.right = 'auto'; d.style.bottom = 'auto';
  },
  // 크게(화면 절반쯤) ↔ 작게. 가까운 모서리를 기준으로 커지고 작아짐
  dockSize(big, noSave) {
    const d = $('#dock'), r0 = d.getBoundingClientRect();
    const right = r0.left + r0.width / 2 > innerWidth / 2, bottom = r0.top + r0.height / 2 > innerHeight / 2;
    d.classList.toggle('big', !!big);
    const r1 = d.getBoundingClientRect();
    this.dockPlace(right ? r0.right - r1.width : r0.left, bottom ? r0.bottom - r1.height : r0.top);
    if (!noSave) this.dockSave();
  },
  dockDrag(d) {
    let st = null;
    d.addEventListener('pointerdown', (e) => {
      if (!this.docked || e.button > 0 || e.target.closest('button,.ctrl,.mc,.menu,.endOv.on,input')) return;
      const r = d.getBoundingClientRect();
      st = { x: e.clientX, y: e.clientY, l: r.left, t: r.top, id: e.pointerId, moved: false };
    });
    d.addEventListener('pointermove', (e) => {
      if (!st || e.pointerId !== st.id) return;
      const dx = e.clientX - st.x, dy = e.clientY - st.y;
      if (!st.moved) {
        if (Math.hypot(dx, dy) < 8) return;
        st.moved = true; d.classList.add('dragging');
        try { d.setPointerCapture(e.pointerId); } catch (x) { }
        clearTimeout(this.player.holdT); // 길게 눌러 2배속은 끌 때는 안 함
      }
      this.dockPlace(st.l + dx, st.t + dy);
    });
    const end = (e) => {
      if (!st || e.pointerId !== st.id) return;
      if (st.moved) { this.dockDragged = true; setTimeout(() => { this.dockDragged = false; }, 400); d.classList.remove('dragging'); this.dockSave(); }
      st = null;
    };
    d.addEventListener('pointerup', end); d.addEventListener('pointercancel', end);
  },

  async show(v, id, q) {
    const p = this.player;
    if (this.cur !== id) { Chat.stop(); Transcript.unmount(); this.pushBack(this.cur); }
    this.goingBack = false;
    const list = q.get('list');
    const t = q.get('t') ? +q.get('t') : null;
    const theater = !!S.theater;
    if (v.contains(p.el)) YtFrame.move(document.body, p.el); // 화면을 새로 그려도 영상 칸(공식 플레이어)은 살려 둠
    v.innerHTML = `<div class="watch${theater ? ' theater' : ''}"><div class="wPlayerSlot"></div><div class="wInfo"></div><div class="wSide"></div></div>`;
    const slot = this.slot = v.querySelector('.wPlayerSlot');
    this.undock();
    YtFrame.move(slot, p.el); // 공식 플레이어(브라우저 모드)가 처음부터 다시 불리지 않게
    if (p.tdBar) slot.appendChild(p.tdBar); // TubeDeck 모드의 [브라우저 모드] 줄 (영상 칸 밖 아래)
    p.el.focus({ preventScroll: true });
    const same = this.cur === id && p.info && !p.$('.err').classList.contains('on');
    if (this.cur !== id) { this.mbr = null; this.joinShown = null; }
    this.cur = id;
    if (list !== (this.list && this.list.id)) this.list = list ? { id: list, items: [], index: -1 } : null;
    const meta = Object.assign({ id, thumb: hq(id) }, META.get(id) || {});
    document.title = (meta.title ? meta.title + ' - ' : '') + 'TubeDeck';
    if (!same) {
      let start = t || 0;
      const hs = HIST.get(id);
      if (!t && S.resume && hs && hs.pos > 15 && hs.len && hs.pos < hs.len - 25) {
        start = hs.pos;
        setTimeout(() => toast(`${fmtTime(hs.pos)}부터 이어서 재생합니다`, { action: '처음부터', onAction: () => this.player.seek(0) }), 600);
      }
      this.lastSave = 0;
      p.load(meta, { start }).then(() => this.renderChapters());
    } else if (t !== null) p.seek(t);
    // 정보·추천
    const info = v.querySelector('.wInfo'), side = v.querySelector('.wSide');
    info.innerHTML = `<div class="sk" style="height:28px;width:70%;margin:16px 0 14px"></div><div class="sk" style="height:42px;width:45%"></div><div class="sk" style="height:90px;margin-top:16px"></div>`;
    side.innerHTML = Array.from({ length: 8 }, () => `<div class="cRow"><div class="thumb sk" style="width:168px"></div><div class="mt"><div class="sk skl"></div><div class="sk skl" style="width:60%"></div></div></div>`).join('');
    let w;
    try { w = await API.get('/api/watch?id=' + id + (list ? '&list=' + encodeURIComponent(list) : '')); }
    catch (e) {
      info.innerHTML = ''; side.innerHTML = '';
      if (netProblem(e)) {
        // 인터넷이 없을 때: 큰 오류 대신 짧은 안내 (오프라인 보관한 영상은 위에서 그대로 재생됨)
        const n = h(`<div class="netNote">${meta.title ? `<h1>${esc(meta.title)}</h1>` : ''}<div>${ic('info', 'sm')}<span>인터넷에 연결되지 않아 영상 정보와 다음 영상 목록을 불러오지 못했어요. 오프라인 보관한 영상은 그대로 볼 수 있어요.</span><button class="btn sm ghost">다시 시도</button></div></div>`);
        n.querySelector('button').onclick = () => route(true);
        info.appendChild(n);
      } else info.appendChild(errorBox(e, () => route(true)));
      return;
    }
    if (this.cur !== id || !v.isConnected) return;
    this.info = w;
    const m2 = { title: w.title, channel: w.channel, channelId: w.channelId, avatar: w.avatar, thumb: meta.thumb || hq(id) };
    remember(Object.assign({ id, type: 'video' }, m2));
    Object.assign(p.meta || {}, m2);
    p.$('.ttlBar').textContent = w.title;
    document.title = w.title + ' - TubeDeck';
    this.updDock();
    this.renderInfo(info, w);
    this.renderSide(side, w);
    this.joinAuto();
    this.saveHist(true);
  },

  // 회원 전용 영상: 제목 아래 "회원 전용" + 가입 버튼, 처음 열 때 가입 안내 창 (유튜브처럼)
  joinAuto() {
    const w = this.info, mb = this.mbr;
    if (!w || !mb || mb.id !== w.id || this.cur !== w.id) return;
    const h1 = document.querySelector('.wInfo h1');
    if (h1 && !document.querySelector('.wMbr')) h1.insertAdjacentHTML('afterend', `<div class="mbrTag wMbr">${ic('mbrStar')}회원 전용</div>`);
    const sb = document.querySelector('.wBar .subArea');
    if (sb && !document.querySelector('.wBar .joinBtn') && w.channelId) {
      sb.insertAdjacentHTML('beforebegin', `<button class="btn joinBtn">가입</button>`);
      document.querySelector('.wBar .joinBtn').onclick = () => Join.open(w, mb.m);
    }
    if (this.joinShown === w.id || this.docked || !location.hash.startsWith('#/watch')) return;
    this.joinShown = w.id;
    Join.open(w, mb.m);
  },

  // 지금 보는 영상을 지금 위치부터 멀티뷰에 넣기
  addToDeck() {
    const it = this.deckIt, p = this.player; if (!it || !p) return;
    // 결과가 나온 뒤에 알림 (브라우저 모드는 볼 수 있는 영상인지 확인한 뒤) — 전체 화면에서는 아래쪽 알림이 안 보여서 영상 위에도
    Deck.add(Object.assign({}, it, { start: Math.floor((p.v && p.v.currentTime) || 0) })).then((r) => {
      const m = { added: `멀티뷰에 추가했어요 (${Deck.count()}/${Deck.max})`, dup: '이미 멀티뷰에 있어요', full: `멀티뷰는 ${Deck.max}개까지예요`, blocked: '브라우저 모드에서는 멀티뷰로 볼 수 없는 영상이에요' }[r];
      if (m && p.toastIn) p.toastIn(m, 2200);
    });
  },
  renderInfo(box, w) {
    let sub = w.auth ? w.subscribed : isSubscribed(w.channelId);
    let like = w.likeStatus || 'INDIFFERENT';
    box.innerHTML = `<h1>${esc(w.title)}</h1>${w.members ? `<div class="mbrTag wMbr">${ic('mbrStar')}회원 전용</div>` : ''}
      <div class="wBar">
        <div class="owner"><img src="${esc(w.avatar)}"><div><b>${esc(w.channel)}${w.verified ? vfIcon() : ''}</b><div class="st">${esc(w.subs || '')}</div></div></div>
        ${w.join ? `<button class="btn joinBtn">${esc(w.join)}</button>` : ''}
        <span class="subArea"></span>
        <div class="sp"></div>
        <div class="pillGroup">
          <div class="likeGrp"><button class="lk${like === 'LIKE' ? ' on' : ''}" title="좋아요">${ic('like', 'sm')}<span>${esc(w.likes || '좋아요')}</span></button><button class="dk2${like === 'DISLIKE' ? ' on' : ''}" title="싫어요">${ic('dislike', 'sm')}</button></div>
          <button class="btn lt">${ic(LATER.has(w.id) ? 'check' : 'later')}나중에</button>
          <button class="btn dk">${ic('deck')}멀티뷰</button>
          <button class="btn sh">${ic(window.TDAndroid ? 'share' : 'link')}공유</button>
          <button class="btn sv" title="재생목록에 저장">${ic('playlist')}재생목록</button>
          ${w.live ? '' : `<button class="btn ofs${Offline.st[w.id] === 'done' ? ' done' : ''}" title="인터넷 없이 보도록 저장">${ic(Offline.st[w.id] === 'done' ? 'check' : 'download')}<span>${Offline.st[w.id] === 'done' ? '저장됨' : (Offline.st[w.id] === 'queued' || Offline.st[w.id] === 'downloading') ? '저장 중' : Offline.st[w.id] === 'paused' ? '저장 멈춤' : '오프라인'}</span></button>`}
          <button class="ibtn more" style="background:var(--surface2)">${ic('more')}</button>
        </div>
      </div>
      <div class="descBox"><div class="dm">${esc([w.views, w.dateRel || w.date].filter(Boolean).join('  '))}${w.live ? ' <span class="livePill">' + ic('live', 'sm') + '실시간</span>' : ''}</div>
      <div class="dt">${linkify(w.desc || '')}</div><div class="tog">더보기</div></div>
      <div class="chapters" style="display:none"></div>
      <div class="comments"></div>`;
    box.querySelector('.owner').onclick = () => go('#/channel/' + w.channelId);
    const jb = box.querySelector('.joinBtn'); if (jb) jb.onclick = () => Join.open(w, this.mbr && this.mbr.id === w.id ? this.mbr.m : null);
    // 구독 버튼 · 구독 중(로그인)이면 유튜브처럼 🔔 버튼: 전체 · 맞춤설정 · 없음 · 구독 취소
    const ch = { id: w.channelId, title: w.channel, avatar: w.avatar };
    const NI = { all: 'bellAll', personal: 'bell', none: 'bellOff' };
    const subArea = box.querySelector('.subArea');
    const renderSub = () => {
      const n = w.notif;
      if (ACCT.loggedIn && w.auth && sub && n && n.opts && n.opts.length) {
        subArea.innerHTML = `<button class="btn bellBtn" title="알림 설정">${ic(NI[n.cur] || 'bell')}<span class="bt">구독중</span>${ic('expandMore')}</button>`;
        subArea.querySelector('.bellBtn').onclick = (e) => {
          e.stopPropagation();
          const r = e.currentTarget.getBoundingClientRect();
          popMenu(r.left, r.bottom + 6, n.opts.map(o => ({ icon: NI[o.kind] || 'bell', label: o.label || { all: '전체', personal: '맞춤설정', none: '없음' }[o.kind], on: o.kind === n.cur, fn: () => setNotif(o) }))
            .concat([{ icon: 'personRemove', label: '구독 취소', fn: () => toggleSub(ch, null, true, (on) => { sub = on; if (!on) w.notif = null; renderSub(); }) }]));
        };
      } else {
        subArea.innerHTML = `<button class="btn ${sub ? '' : 'white'} subBtn">${sub ? ic('check') + '구독 중' : ic('bell') + '구독'}</button>`;
        subArea.querySelector('.subBtn').onclick = (e) => {
          const b = e.currentTarget, cur = b.dataset.on ? b.dataset.on === '1' : sub;
          toggleSub(ch, b, w.auth ? cur : undefined, async (on) => {
            sub = on;
            if (on && ACCT.loggedIn && w.auth) {
              // 구독하면 알림 설정(🔔)을 다시 받아 옴
              try { const nw = await API.get('/api/watch?id=' + w.id); if (nw.notif) { w.notif = nw.notif; renderSub(); } } catch (err) { }
            }
          });
        };
      }
    };
    // 알림 설정: 바로 바꿔 보여 주고, 유튜브가 받아 주지 않으면 오류 없이 원래 상태로 (브레이브의 유튜브처럼)
    const setNotif = async (o) => {
      const prev = w.notif.cur;
      if (prev === o.kind) return;
      w.notif.cur = o.kind; renderSub();
      try {
        await API.send('/api/act/notif', { Params: o.params });
        toast({ all: '이 채널의 새 영상 알림을 모두 받아요', personal: '맞춤설정 알림을 받아요', none: '이 채널 알림을 받지 않아요' }[o.kind] || '알림 설정을 바꿨어요');
      } catch (e) {
        if (!subArea.isConnected) return;
        w.notif.cur = prev; renderSub(); // 조용히 되돌림
      }
    };
    renderSub();
    // 좋아요/싫어요 (로그인 계정에 반영)
    const lk = box.querySelector('.lk'), dk = box.querySelector('.dk2');
    const setLike = async (want) => {
      if (!ACCT.loggedIn) { toast('YouTube에 로그인하면 좋아요를 누를 수 있습니다', { action: '로그인', onAction: Login.open }); return; }
      const prev = like; const next = like === want ? 'INDIFFERENT' : want;
      like = next; lk.classList.toggle('on', like === 'LIKE'); dk.classList.toggle('on', like === 'DISLIKE');
      try { await API.send('/api/act/like', { ID: w.id, Action: next === 'LIKE' ? 'like' : next === 'DISLIKE' ? 'dislike' : 'none' }); if (next === 'LIKE') toast('좋아요 표시한 동영상에 추가했습니다'); }
      catch (e) { like = prev; lk.classList.toggle('on', like === 'LIKE'); dk.classList.toggle('on', like === 'DISLIKE'); toast('반영하지 못했습니다: ' + e.message, { err: true }); }
    };
    lk.onclick = () => setLike('LIKE'); dk.onclick = () => setLike('DISLIKE');
    const it = Object.assign({ id: w.id, type: 'video' }, META.get(w.id));
    box.querySelector('.lt').onclick = (e) => { toggleLater(it); e.currentTarget.innerHTML = ic(LATER.has(w.id) ? 'check' : 'later') + '나중에'; };
    this.deckIt = Object.assign({}, it, { title: w.title, channel: w.channel });
    box.querySelector('.dk').onclick = () => this.addToDeck();
    box.querySelector('.sh').onclick = (e) => {
      e.stopPropagation();
      if (window.tdShare) { tdShare(w.title, 'https://youtu.be/' + w.id); return; } // 안드로이드: 기기의 공유 화면
      const r = e.currentTarget.getBoundingClientRect(), tnow = Math.floor(this.player.v.currentTime);
      popMenu(r.left, r.bottom + 6, [
        { icon: 'link', label: '영상 주소 복사', fn: () => copyText('https://youtu.be/' + w.id) },
        { icon: 'history', label: `현재 시간(${fmtTime(tnow)})부터 주소 복사`, fn: () => copyText(`https://youtu.be/${w.id}?t=${tnow}`) },
      ]);
    };
    box.querySelector('.sv').onclick = () => saveToListDialog(it);
    const ofs = box.querySelector('.ofs');
    if (ofs) {
      ofs.onclick = async () => { await Offline.item(it, { title: w.title, channel: w.channel, duration: it.duration || (this.player.duration() ? fmtTime(this.player.duration()) : '') }).fn(); updOfs(); };
      // 받는 중이면 버튼에 진행률
      const updOfs = async () => {
        if (!ofs.isConnected) return;
        const s0 = Offline.st[w.id];
        if (s0 !== 'queued' && s0 !== 'downloading') return;
        try {
          const d = await API.get('/api/offline'); const x = (d.items || []).find(y => y.id === w.id);
          if (!x || !ofs.isConnected) return;
          Offline.st[w.id] = x.status;
          ofs.classList.toggle('done', x.status === 'done');
          ofs.innerHTML = x.status === 'done' ? ic('check') + '<span>저장됨</span>' : x.status === 'error' ? ic('download') + '<span>저장 실패</span>' : x.status === 'paused' ? ic('download') + '<span>저장 멈춤</span>' : ic('download') + `<span>${x.status === 'queued' ? (d.wait === 'wifi' ? 'Wi-Fi 대기' : '저장 대기') : '저장 ' + Math.floor((x.progress || 0) * 100) + '%'}</span>`;
          if (x.status === 'queued' || x.status === 'downloading') setTimeout(updOfs, 1500);
        } catch (e) { }
      };
      updOfs();
    }
    box.querySelector('.more').onclick = (e) => {
      e.stopPropagation();
      const r = e.currentTarget.getBoundingClientRect();
      const p = this.player;
      popMenu(r.right - 260, r.bottom + 6, [
        { icon: 'notes', label: '대본 보기', fn: () => { Transcript.mount($('.wSide'), p); $('#main').scrollTo({ top: 0, behavior: 'smooth' }); } },
        { td: 1, icon: 'headphones', label: S.audioOnly ? '영상 다시 보기' : '소리만 듣기', fn: () => p.toggleAudioOnly() },
        { td: p.fr || (p.eng && p.eng.yw) ? 0 : 1, icon: 'replay', label: p.ab ? '구간 반복 해제' : '구간 반복 (A-B) 시작', k: 'R', fn: () => { if (p.ab) { p.ab = null; p.renderRail(); p.toastIn('구간 반복 해제'); } else p.abStep(); } },
        { td: 1, icon: 'camera', label: '지금 장면 저장', k: 'S', fn: () => p.snapshot() },
        w.live ? null : Offline.item(it, { title: w.title, channel: w.channel, duration: it.duration || (p.duration() ? fmtTime(p.duration()) : '') }),
        { icon: 'playlist', label: '재생목록에 저장…', fn: () => saveToListDialog(it) },
        { icon: 'deck', label: '멀티뷰에 추가', fn: () => this.addToDeck() },
        Offline.exportItem(Object.assign({}, it, { title: w.title })),
        '-',
        // 안드로이드: 공유 버튼은 기기 공유 화면이라, 주소 복사는 여기서 바로
        window.TDAndroid ? { icon: 'link', label: '영상 주소 복사', fn: () => copyText('https://youtu.be/' + w.id) } : null,
        { icon: 'open', label: '유튜브에서 열기', fn: () => window.open(`https://www.youtube.com/watch?v=${w.id}&t=${Math.floor(this.player.v.currentTime)}s`, '_blank') },
        { td: window.TDAndroid ? 0 : 1, icon: 'pip', label: 'PIP 작은 창으로 보기', fn: () => this.player.togglePiP() },
        { td: !this.player.fr ? 1 : 0, icon: 'chart', label: '재생 정보', fn: () => this.player.toggleStats() },
        { icon: 'refresh', label: '다시 불러오기', fn: () => this.player.load(this.player.meta, { start: this.player.v.currentTime }) },
        { icon: 'block', label: '이 채널 추천에서 숨기기', fn: () => blockChannel({ channelId: w.channelId, channel: w.channel }) },
      ].filter(Boolean));
    };
    const db = box.querySelector('.descBox');
    db.onclick = (e) => {
      const ts = e.target.closest('.ts');
      if (ts) { e.stopPropagation(); this.player.seek(+ts.dataset.t); this.player.play(); $('#main').scrollTo({ top: 0, behavior: 'smooth' }); return; }
      if (e.target.closest('a')) return;
      if (e.target.closest('.tog')) { e.stopPropagation(); db.classList.toggle('open'); db.querySelector('.tog').textContent = db.classList.contains('open') ? '간략히' : '더보기'; return; }
      if (!db.classList.contains('open')) { db.classList.add('open'); db.querySelector('.tog').textContent = '간략히'; }
    };
    this.renderChapters();
    // 댓글: 화면에 가까워지면 불러오기
    const cb = box.querySelector('.comments');
    if (w.commentsToken) {
      const io = new IntersectionObserver((ents) => { if (ents[0].isIntersecting) { io.disconnect(); Comments.load(cb, w.commentsToken, w.commentsCount); } }, { root: $('#main'), rootMargin: '300px' });
      io.observe(cb);
    } else cb.innerHTML = '<div class="st" style="margin-top:20px">댓글을 볼 수 없는 영상입니다.</div>';
  },

  renderChapters() {
    const box = $('.chapters'); const p = this.player;
    if (!box || !p.chapters.length || p.meta.id !== this.cur) return;
    box.style.display = '';
    box.innerHTML = `<h3>${ic('sort', 'sm')}챕터 ${p.chapters.length}개</h3><div class="chapList"></div>`;
    const l = box.querySelector('.chapList');
    p.chapters.forEach((c, i) => {
      const el = h(`<div class="chapItem" data-i="${i}"><div class="ct">${fmtTime(c.start)}</div><div class="cn">${esc(c.title)}</div></div>`);
      el.onclick = () => { p.seek(c.start); p.play(); };
      l.appendChild(el);
    });
    this.markChapter(p.chapterAt(p.v.currentTime));
  },
  markChapter(c) {
    const l = $('.chapList'); if (!l) return;
    const i = c ? this.player.chapters.indexOf(c) : -1;
    $$('.chapItem', l).forEach(x => x.classList.toggle('on', +x.dataset.i === i));
    const on = l.querySelector('.chapItem.on'); if (on) l.scrollTo({ left: on.offsetLeft - l.offsetLeft - 20, behavior: 'smooth' });
  },

  renderSide(side, w) {
    side.innerHTML = '';
    Transcript.unmount(); this.qPanel = null;
    if (w.chatToken) Chat.mount(side, w, this.player); else Chat.stop();
    if (w.playlist && w.playlist.items && w.playlist.items.length) {
      const pl = w.playlist;
      this.list = { id: pl.id, items: pl.items.filter(i => i.type === 'video'), index: pl.index };
      const idx = this.list.items.findIndex(i => i.id === w.id);
      if (idx >= 0) this.list.index = idx;
      const panel = h(`<div class="plPanel"><div class="ph"><div style="flex:1;min-width:0"><b>${esc(pl.title)}</b><div class="st">${esc(pl.owner || '')} - ${this.list.index + 1}/${this.list.items.length}</div></div><button class="ibtn x">${ic('close')}</button></div><div class="plList"></div></div>`);
      const l = panel.querySelector('.plList');
      this.list.items.forEach((it, i) => l.appendChild(compactRow(it, { idx: i, cur: it.id === w.id, noHov: true, onClick: () => openVideo(it, { list: pl.id }) })));
      panel.querySelector('.x').onclick = () => { this.list = null; go('#/watch/' + w.id); };
      side.appendChild(panel);
      requestAnimationFrame(() => { const c = l.querySelector('.cur'); if (c) l.scrollTop = c.offsetTop - l.offsetTop - 60; });
    }
    const qp = this.qPanel = h('<div class="qPanel"></div>');
    side.appendChild(qp); this.renderQueue();
    const head = h(`<div class="upNext"><b>다음 동영상</b><div class="tog2${S.autoplay ? ' on' : ''}">자동 재생<div class="sw"></div></div></div>`);
    head.querySelector('.tog2').onclick = (e) => { S.autoplay = !S.autoplay; e.currentTarget.classList.toggle('on', S.autoplay); saveSettings({ autoplay: S.autoplay }); };
    side.appendChild(head);
    const list = h('<div></div>'); side.appendChild(list);
    w.related = w.related.filter(i => allowed(i));
    this.related = w.related.filter(i => i.type === 'video');
    for (const it of w.related) list.appendChild(it.type === 'playlist' ? playlistCard(it, true) : compactRow(it));
    let tok = w.relatedCont;
    if (tok) infinite(side, async () => {
      const d = await API.get('/api/more?ep=next&token=' + encodeURIComponent(tok));
      d.items.filter(i => allowed(i)).forEach(it => { if (it.type === 'video') this.related.push(it); list.appendChild(it.type === 'playlist' ? playlistCard(it, true) : compactRow(it)); });
      tok = d.cont; return !!tok && d.items.length > 0;
    });
  },

  // 대기열 패널 (영상 화면 오른쪽)
  renderQueue() {
    const qp = this.qPanel; if (!qp || !qp.isConnected) { this.qPanel = null; return; }
    const L = Queue.list;
    if (!L.length) { qp.innerHTML = ''; qp.style.display = 'none'; return; }
    qp.style.display = '';
    qp.innerHTML = `<div class="ph"><div style="flex:1;min-width:0"><b>${ic('queue', 'sm')}재생 대기열</b><div class="st">${L.length}개 · 이 영상 다음에 차례로 재생</div></div><button class="btn sm ghost clr">비우기</button></div><div class="plList"></div>`;
    qp.querySelector('.clr').onclick = () => Queue.clear();
    const l = qp.querySelector('.plList');
    L.forEach((x, i) => {
      const it = Object.assign({ type: 'video' }, x);
      const row = compactRow(it, { idx: i, noHov: true, onClick: () => { Queue.remove(it.id); openVideo(it); } });
      const rm = h(`<button class="ibtn sm qrm" title="대기열에서 빼기">${ic('close', 'sm')}</button>`);
      rm.onclick = (e) => { e.stopPropagation(); Queue.remove(it.id); };
      row.appendChild(rm);
      l.appendChild(row);
    });
  },

  toggleTheater() {
    S.theater = !S.theater; saveSettings({ theater: S.theater });
    const w = $('.watch'); if (w) w.classList.toggle('theater', S.theater);
    this.player.toastIn(S.theater ? '극장 모드' : '기본 보기');
  },

  time(t, d) {
    Transcript.sync(t);
    if (!this.cur || !d || (this.player.info && this.player.info.live)) return;
    const now = Date.now();
    if (now - this.lastSave > 10000) { this.lastSave = now; this.saveHist(); }
  },
  saveHist(force) {
    const p = this.player; if (!p.meta || !p.meta.id || !S.history) return;
    if (p.info && p.info.live) return;
    const d = p.duration(); const pos = p.v.currentTime || 0;
    const m = Object.assign({}, META.get(p.meta.id) || {}, p.meta);
    const rec = { id: m.id, title: m.title || '', thumb: m.thumb || hq(m.id), channel: m.channel || '', channelId: m.channelId || '', avatar: m.avatar || '', duration: d ? fmtTime(d) : (m.duration || ''), pos, len: d || 0, at: Math.floor(Date.now() / 1000) };
    if (!rec.title && !force) return;
    HIST.delete(rec.id); HIST.set(rec.id, rec);
    API.send('/api/lib/history', rec).catch(() => { });
  },

  ended() {
    this.saveHist(true);
    const nxt = this.nextItem();
    const endScreen = () => this.player.showEnd(this.related.filter(x => x.id !== this.cur && !x.live), (it) => this.play(it));
    if (!nxt) { endScreen(); return; }
    if (Queue.list.length && Queue.list[0].id === nxt.id) { this.player.showNext(nxt, 3, () => this.play(nxt), endScreen); return; }
    if (this.list && this.list.items.length) { this.play(nxt); return; }
    if (!S.autoplay) { endScreen(); return; } // 자동 재생을 끄면: 다시 보기 + 추천 영상
    this.player.showNext(nxt, 5, () => this.play(nxt), endScreen);
  },
  // ⏮ 이전 영상: 재생목록이면 앞 영상, 아니면 이번에 바로 앞에 보던 영상
  prev() {
    const l = this.list;
    if (l && l.index > 0 && l.items[l.index - 1]) { this.play(l.items[l.index - 1]); return true; }
    while (this.back.length && this.back[this.back.length - 1].id === this.cur) this.back.pop();
    const it = this.back.pop();
    if (!it) { this.player.toastIn('이전 영상이 없습니다'); return false; }
    this.goingBack = true;
    this.play(it);
    return true;
  },
  nextItem() {
    if (Queue.list.length) return Object.assign({ type: 'video' }, Queue.list[0]);
    if (this.list && this.list.items.length) {
      const i = this.list.items.findIndex(x => x.id === this.cur);
      return this.list.items[i + 1] || null;
    }
    return this.related.find(x => x.type === 'video' && !x.live && x.id !== this.cur && !(HIST.get(x.id) && HIST.get(x.id).pos > (HIST.get(x.id).len || 1) * 0.9)) || this.related[0] || null;
  },
  next(now) {
    const n = this.nextItem();
    if (!n) { this.player.toastIn('다음 영상이 없습니다'); return; }
    this.play(n);
  },
  play(it) {
    this.player.hideNext();
    if (Queue.has(it.id)) Queue.remove(it.id);
    if (this.docked) {
      // 미니 플레이어에서는 화면 이동 없이 이어서 재생
      remember(it); this.pushBack(this.cur); this.goingBack = false; this.cur = it.id;
      this.player.load(Object.assign({ thumb: hq(it.id) }, it), {}).then(() => this.updDock());
      API.get('/api/watch?id=' + it.id + (this.list ? '&list=' + this.list.id : '')).then(w => { this.info = w; this.related = w.related.filter(i => i.type === 'video'); this.updDock(); }).catch(() => { });
      this.updDock();
      return;
    }
    openVideo(it, this.list && this.list.items.some(x => x.id === it.id) ? { list: this.list.id } : {});
  },

  // ---- 미니 플레이어 ----
  leave(toDeck) {
    if (!this.cur || this.docked) { if (toDeck && this.docked) this.close(); return; }
    const p = this.player;
    // 설정 [다른 화면으로 가도 작은 화면으로 계속 재생]이 꺼져 있으면(기본) 영상을 닫음
    // PIP 작은 창으로 보는 중이면 설정과 상관없이 계속 재생 (영상 칸이 화면에서 없어지면 PIP도 꺼져서 구석으로 옮겨 둠)
    const inPip = document.pictureInPictureElement === p.v;
    const want = S.miniOnLeave || this.forceMini || inPip; this.forceMini = false;
    if (toDeck || !want || !p.meta || p.$('.err').classList.contains('on')) { this.close(); return; }
    this.saveHist(true);
    Chat.stop();
    YtFrame.move($('#dock .dslot'), p.el);
    $('#dock').classList.add('on');
    this.docked = true;
    // 지난번 크기·자리로
    const ds = this.dockLoad(), dk = $('#dock');
    dk.classList.toggle('big', !!ds.big);
    if (ds.x != null && ds.y != null) this.dockPlace(ds.x, ds.y); else { dk.style.left = dk.style.top = dk.style.right = dk.style.bottom = ''; }
    this.updDock();
  },
  // 앱 안의 작은 화면으로: 보던 영상은 구석에서 계속, 앱은 앞 화면으로 돌아가 계속 쓸 수 있게
  miniNow() {
    if (!this.cur || this.docked) return;
    this.forceMini = true;
    if (history.length > 1) history.back(); else go('#/');
    setTimeout(() => { if (location.hash.startsWith('#/watch')) { this.forceMini = true; go('#/'); } }, 400);
  },
  undock() { if (this.docked) { $('#dock').classList.remove('on'); this.docked = false; } },
  expand() {
    clearTimeout(this._dockTapT); this._dockTapT = null;
    const t = Math.floor(this.player.v.currentTime);
    openVideo({ id: this.cur, type: 'video' }, { t: 0, list: this.list && this.list.id });
  },
  close() {
    this.pushBack(this.cur);
    this.saveHist(true);
    Chat.stop();
    this.player.stop(); this.player.el.remove();
    this.cur = null; this.info = null;
    $('#dock').classList.remove('on'); this.docked = false;
    document.title = 'TubeDeck';
  },
  updDock() {
    if (!this.docked) return;
    const m = Object.assign({}, META.get(this.cur) || {}, this.player.meta || {});
    $('#dock .dt b').textContent = m.title || '';
    $('#dock .dt span').textContent = m.channel || '';
    $('#dock .dp').innerHTML = ic(this.player.v.paused ? 'play' : 'pause');
  },
};

// ============ 댓글 ============
const Comments = {
  async load(box, token, count) {
    const cnt = (n) => '댓글 ' + String(n || '').replace(/^댓글\s*/, '');
    box.innerHTML = `<h3><span class="cc">${esc(cnt(count))}</span><div class="sp" style="flex:1"></div></h3><div class="cl"><div class="more"><div class="spinner"></div></div></div>`;
    const cl = box.querySelector('.cl');
    let d;
    try { d = await API.get('/api/comments?token=' + encodeURIComponent(token)); }
    catch (e) { cl.innerHTML = `<div class="st">댓글을 불러오지 못했습니다: ${esc(e.message)}</div>`; return; }
    // 첫 응답은 머리글(정렬)만 있고 댓글은 다음 토큰에 있는 경우가 많음
    if (!d.comments.length && d.cont) {
      try { const d2 = await API.get('/api/comments?token=' + encodeURIComponent(d.cont)); d2.count = d2.count || d.count; d2.sorts = d2.sorts && d2.sorts.length ? d2.sorts : d.sorts; d = d2; } catch (e) { }
    }
    if (d.count) box.querySelector('h3 .cc').textContent = cnt(d.count);
    this.composer(box, cl, d.createParams);
    if (d.sorts && d.sorts.length) {
      const cur = d.sorts.find(s => s.selected) || d.sorts[0];
      const sb = h(`<button class="btn sm ghost">${ic('sort', 'sm')}${esc(cur.title)}${ic('expandMore', 'sm')}</button>`);
      sb.onclick = (e) => { e.stopPropagation(); const r = sb.getBoundingClientRect(); popMenu(r.left, r.bottom + 4, d.sorts.map(s => ({ label: s.title, on: s === cur, icon: s === cur ? 'check' : null, fn: () => this.load(box, s.token, d.count) }))); };
      box.querySelector('h3').appendChild(sb);
    }
    cl.innerHTML = '';
    this.render(cl, d.comments);
    if (!d.comments.length) cl.innerHTML = '<div class="st">댓글이 없습니다.</div>';
    let tok = d.cont;
    if (tok && d.comments.length) infinite(box, async () => {
      const dd = await API.get('/api/comments?token=' + encodeURIComponent(tok));
      this.render(cl, dd.comments); tok = dd.cont; return !!tok && dd.comments.length > 0;
    });
  },
  // 댓글 입력칸 (로그인 계정으로 올림). 답글이면 opt.reply = { params, mention }
  inputBox(opt) {
    const me = ACCT.loggedIn ? ACCT : {};
    const el = h(`<div class="cmNew${opt.reply ? ' rp' : ''}"><img class="av" src="${esc(me.avatar || '')}" style="${me.avatar ? '' : 'visibility:hidden'}"><div class="cmIn">
      <textarea rows="1" maxlength="10000" placeholder="${opt.reply ? '답글 추가...' : '댓글 추가...'}"></textarea>
      <div class="cmBtns"><button class="btn sm ghost cancel">취소</button><button class="btn sm white send" disabled>${opt.reply ? '답글' : '댓글'}</button></div></div></div>`);
    const ta = el.querySelector('textarea'), send = el.querySelector('.send');
    if (opt.reply && opt.reply.mention) ta.value = opt.reply.mention + ' ';
    const fit = () => { ta.style.height = 'auto'; ta.style.height = Math.min(ta.scrollHeight, 200) + 'px'; send.disabled = !ta.value.trim(); };
    ta.oninput = fit;
    ta.onfocus = () => el.classList.add('on');
    ta.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !send.disabled) send.click(); };
    el.querySelector('.cancel').onclick = () => { if (opt.reply) el.remove(); else { ta.value = ''; fit(); el.classList.remove('on'); ta.blur(); } };
    send.onclick = async () => {
      const text = ta.value.trim(); if (!text) return;
      send.disabled = true; ta.disabled = true; send.textContent = '올리는 중…';
      try {
        const r = await API.send('/api/act/comment', { Params: opt.reply ? opt.reply.params : opt.params, Text: text, Reply: !!opt.reply });
        const c = (r && r.comment) || { author: me.name || '나', avatar: me.avatar || '', text, time: '방금 전' };
        if (!c.text) c.text = text;
        opt.done(c);
        ta.value = ''; fit(); el.classList.remove('on');
        if (opt.reply) el.remove();
        toast(opt.reply ? '답글을 올렸습니다' : '댓글을 올렸습니다');
      } catch (e) {
        toast((opt.reply ? '답글' : '댓글') + '을 올리지 못했습니다: ' + e.message, { err: true });
      }
      ta.disabled = false; send.textContent = opt.reply ? '답글' : '댓글'; send.disabled = !ta.value.trim();
    };
    setTimeout(fit);
    return el;
  },
  composer(box, cl, params) {
    const old = box.querySelector('.cmNew'); if (old) old.remove();
    if (!ACCT.loggedIn) {
      const el = h(`<div class="cmNew off"><div class="cmIn"><div class="cmLogin">${ic('subs', 'sm')}YouTube에 로그인하면 댓글과 답글을 쓸 수 있습니다</div></div></div>`);
      el.onclick = () => Login.open();
      box.querySelector('h3').after(el); return;
    }
    if (!params) return; // 댓글을 막아 둔 영상 등
    const el = this.inputBox({ params, done: (c) => { const t = h('<div></div>'); this.render(t, [c]); cl.prepend(...t.children); const e = cl.querySelector(':scope > .st'); if (e) e.remove(); } });
    box.querySelector('h3').after(el);
  },
  // 댓글 ⋮: 내 댓글은 수정·삭제, 남의 댓글은 신고 (유튜브가 그 댓글에 허락한 것만)
  cmMenu(c, el, btn) {
    const r = btn.getBoundingClientRect();
    const items = [];
    if (c.editParams) items.push({ icon: 'edit', label: '수정', fn: () => this.cmEdit(c, el) });
    if (c.delAction) items.push({ icon: 'trash', label: '삭제', fn: () => confirmBox('댓글 삭제', '이 댓글을 YouTube에서 완전히 삭제할까요? 되돌릴 수 없습니다.', '삭제', async () => {
      try { await API.send('/api/act/comment/delete', { Action: c.delAction }); el.remove(); toast('댓글을 삭제했습니다'); }
      catch (e) { toast('삭제하지 못했습니다: ' + e.message, { err: true }); }
    }) });
    if (c.reportParams) items.push({ icon: 'flag', label: '신고', fn: () => this.cmReport(c) });
    popMenu(Math.max(8, r.right - 200), r.bottom + 4, items);
  },
  cmEdit(c, el) {
    const ct = el.querySelector('.ct'); if (!ct || el.querySelector('.cmEdit')) return;
    const box = h(`<div class="cmNew on cmEdit"><div class="cmIn"><textarea rows="1" maxlength="10000"></textarea>
      <div class="cmBtns"><button class="btn sm ghost cancel">취소</button><button class="btn sm white send">저장</button></div></div></div>`);
    const ta = box.querySelector('textarea'), send = box.querySelector('.send');
    ta.value = c.text || '';
    const fit = () => { ta.style.height = 'auto'; ta.style.height = Math.min(ta.scrollHeight, 240) + 'px'; send.disabled = !ta.value.trim() || ta.value.trim() === (c.text || '').trim(); };
    ta.oninput = fit; ta.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !send.disabled) send.click(); if (e.key === 'Escape') close(); };
    const more = ct.nextElementSibling && ct.nextElementSibling.matches('.btn.ghost') ? ct.nextElementSibling : null;
    const close = () => { box.remove(); ct.style.display = ''; if (more) more.style.display = ''; };
    ct.style.display = 'none'; if (more) more.style.display = 'none';
    ct.after(box);
    box.querySelector('.cancel').onclick = close;
    send.onclick = async () => {
      const text = ta.value.trim(); if (!text) return;
      send.disabled = true; ta.disabled = true; send.textContent = '저장 중…';
      try {
        const r = await API.send('/api/act/comment/edit', { Params: c.editParams, Text: text, Reply: !!c.editReply });
        const nc = r && r.comment;
        c.text = (nc && nc.text) || text;
        if (nc && nc.editParams) { c.editParams = nc.editParams; c.editReply = nc.editReply; }
        if (nc && nc.delAction) c.delAction = nc.delAction;
        ct.innerHTML = linkify(c.text); ct.classList.remove('clamp');
        const tm = el.querySelector('.tm'); if (tm && !/수정됨|edited/.test(tm.textContent)) tm.textContent += ' (수정됨)';
        close(); toast('댓글을 수정했습니다');
      } catch (e) {
        toast('수정하지 못했습니다: ' + e.message, { err: true });
        ta.disabled = false; send.textContent = '저장'; fit();
      }
    };
    setTimeout(() => { fit(); ta.focus(); ta.setSelectionRange(ta.value.length, ta.value.length); });
  },
  async cmReport(c) {
    const m = $('#modal');
    const ytLink = 'https://www.youtube.com/watch?v=' + encodeURIComponent(Watch.cur || '') + '&lc=' + encodeURIComponent(c.id || '');
    // YouTube의 새 신고 방식(여러 단계 창): 단계마다 TubeDeck 창으로 보여 주고, 버튼을 누를 때만 보냄
    if (c.reportPanel) return this.cmReportFlow(c, ytLink);
    m.innerHTML = `<div class="mbox"><h2>${ic('flag')}댓글 신고</h2><div class="more"><div class="spinner" style="width:24px;height:24px"></div></div></div>`;
    m.classList.add('on');
    let d;
    try { d = await API.send('/api/act/comment/reportform', { Params: c.reportParams, Panel: !!c.reportPanel }); }
    catch (e) { d = { error: e.message }; }
    if (!m.classList.contains('on')) return;
    const opts = (d && d.options) || [];
    if (!opts.length) { // 사유 목록을 못 받으면 유튜브에서 그 댓글을 열어 신고
      m.innerHTML = `<div class="mbox"><h2>${ic('flag')}댓글 신고</h2><p>${esc(d && d.error ? '신고 사유를 불러오지 못했습니다: ' + d.error : '신고 사유를 불러오지 못했습니다.')}<br>YouTube에서 이 댓글을 열어 ⋮ › 신고로 할 수 있어요.</p>
        <div class="acts"><button class="btn no">닫기</button><button class="btn pri yt">YouTube에서 열기</button></div></div>`;
      m.querySelector('.no').onclick = () => m.classList.remove('on');
      m.querySelector('.yt').onclick = () => { m.classList.remove('on'); window.open(ytLink, '_blank'); };
      return;
    }
    m.innerHTML = `<div class="mbox rpBox"><h2>${ic('flag')}${esc(d.title || '댓글 신고')}</h2>
      <div class="rpList">${opts.map((o, i) => `<label class="rpOpt"><input type="radio" name="rp" value="${i}"><span>${esc(o.label)}</span></label>`).join('')}</div>
      <div class="acts"><button class="btn no">취소</button><button class="btn pri yes" disabled>신고</button></div></div>`;
    const yes = m.querySelector('.yes');
    m.querySelectorAll('input[name=rp]').forEach(r => r.onchange = () => { yes.disabled = false; });
    m.querySelector('.no').onclick = () => m.classList.remove('on');
    yes.onclick = async () => {
      const sel = m.querySelector('input[name=rp]:checked'); if (!sel) return;
      yes.disabled = true; yes.textContent = '보내는 중…';
      try { await API.send('/api/act/comment/report', { Action: opts[+sel.value].action }); m.classList.remove('on'); toast('신고했습니다. 검토 후 YouTube가 처리합니다'); }
      catch (e) { yes.disabled = false; yes.textContent = '신고'; toast('신고하지 못했습니다: ' + e.message, { err: true }); }
    };
  },
  async cmReportFlow(c, ytLink) {
    const m = $('#modal');
    const wait = (t) => { m.innerHTML = `<div class="mbox"><h2>${ic('flag')}${esc(t || '댓글 신고')}</h2><div class="more"><div class="spinner" style="width:24px;height:24px"></div></div></div>`; m.classList.add('on'); };
    const close = () => m.classList.remove('on');
    const failed = (msg) => {
      m.innerHTML = `<div class="mbox"><h2>${ic('flag')}댓글 신고</h2><p>${esc(msg)}<br>YouTube에서 이 댓글을 열어 ⋮ › 신고로 할 수도 있어요.</p>
        <div class="acts"><button class="btn no">닫기</button><button class="btn pri yt">YouTube에서 열기</button></div></div>`;
      m.classList.add('on');
      m.querySelector('.no').onclick = close;
      m.querySelector('.yt').onclick = () => { close(); window.open(ytLink, '_blank'); };
    };
    const show = (p) => {
      if (!m.classList.contains('on')) return;
      if (p.kind === 'url') { close(); window.open(p.url, '_blank'); return; }
      const head = `<h2>${ic('flag')}${esc(p.header || '댓글 신고')}</h2>${p.body ? `<p class="rpBody">${esc(p.body)}</p>` : ''}`;
      if (p.kind === 'done') {
        m.innerHTML = `<div class="mbox rpBox">${head}${(p.steps || []).length ? `<ul class="rpSteps">${p.steps.map(t => `<li>${esc(t)}</li>`).join('')}</ul>` : ''}
          ${(p.extra || []).map(t => `<p class="rpNote">${esc(t)}</p>`).join('')}
          <div class="acts"><button class="btn pri no">닫기</button></div></div>`;
        m.querySelector('.no').onclick = close;
        toast('신고했습니다. 검토 후 YouTube가 처리합니다');
        return;
      }
      if (p.kind === 'signin') return failed(p.header || 'YouTube 로그인이 필요하다고 합니다.');
      const btn = esc(p.button || '다음'), cancel = esc(p.cancel || '취소');
      if (p.kind === 'reasons') {
        m.innerHTML = `<div class="mbox rpBox">${head}
          <div class="rpList">${p.reasons.map(o => `<label class="rpOpt"><input type="radio" name="rp" value="${esc(o.key)}"${o.key === p.selected ? ' checked' : ''}><span>${esc(o.text)}</span></label>`).join('')}</div>
          <div class="acts"><button class="btn no">${cancel}</button><button class="btn pri yes"${p.selected ? '' : ' disabled'}>${btn}</button></div></div>`;
        const yes = m.querySelector('.yes');
        m.querySelectorAll('input[name=rp]').forEach(r => r.onchange = () => { yes.disabled = false; });
        m.querySelector('.no').onclick = close;
        yes.onclick = () => { const sel = m.querySelector('input[name=rp]:checked'); if (sel) go({ Reason: sel.value }, p.header); };
        return;
      }
      if (p.kind === 'details') {
        const max = p.maxChars || 500;
        m.innerHTML = `<div class="mbox rpBox">${head}
          <textarea class="rpText" rows="5" maxlength="${max}" placeholder="${esc(p.input || '')}"></textarea>
          <div class="rpCount">0 / ${max}</div>
          <div class="acts"><button class="btn no">${cancel}</button><button class="btn pri yes">${btn}</button></div></div>`;
        const ta = m.querySelector('.rpText'), cnt = m.querySelector('.rpCount');
        ta.oninput = () => { cnt.textContent = ta.value.length + ' / ' + max; };
        ta.onkeydown = (e) => e.stopPropagation();
        m.querySelector('.no').onclick = close;
        m.querySelector('.yes').onclick = () => go({ Comments: ta.value.trim() }, p.header);
        setTimeout(() => ta.focus());
        return;
      }
      failed('YouTube가 처음 보는 신고 화면을 보냈어요.');
    };
    let sid = '';
    const go = async (data, title) => {
      wait(title);
      try { const p = await API.send('/api/act/comment/rflow/next', Object.assign({ Sid: sid }, data)); show(p); }
      catch (e) { if (m.classList.contains('on')) failed('신고를 보내지 못했습니다: ' + e.message); }
    };
    wait();
    try { const p = await API.send('/api/act/comment/rflow/start', { Params: c.reportParams }); sid = p.sid; show(p); }
    catch (e) { if (m.classList.contains('on')) failed('신고 창을 불러오지 못했습니다: ' + e.message); }
  },
  render(cl, list, isReply) {
    for (const c of list) {
      const el = h(`<div class="cm"><img src="${esc(c.avatar)}" loading="lazy"><div class="cmb">
        ${c.pinned ? `<div class="pinned">${ic('pin', 'sm')}고정된 댓글</div>` : ''}
        <div class="ca"><span class="${c.creator ? 'own' : ''}">${esc(c.author)}</span>${c.verified ? vfIcon() : ''}<span class="tm">${esc(c.time)}</span>${ACCT.loggedIn && (c.editParams || c.delAction || c.reportParams) ? `<button class="ibtn sm cmMore" title="수정·삭제·신고">${ic('more', 'sm')}</button>` : ''}</div>
        <div class="ct clamp">${linkify(c.text)}</div>
        <div class="cx">${ic('like')}<span>${esc(c.likes || '')}</span>${c.hearted ? `<span class="heart">${ic('heart')}</span>` : ''}${c.replyParams && ACCT.loggedIn ? '<button class="btn sm ghost doRep">답글</button>' : ''}</div>
        <div class="repSlot"></div>
        ${c.replyToken ? `<button class="rep">${ic('expandMore', 'sm')}답글 ${esc(c.replies || '')}개</button>` : ''}<div class="replies"${c.replyToken ? '' : ' style="display:none"'}></div>
      </div></div>`);
      const ct = el.querySelector('.ct');
      requestAnimationFrame(() => { if (ct.scrollHeight > ct.clientHeight + 4) { const m = h('<button class="btn sm ghost" style="padding:0;margin-top:2px;height:24px">자세히 보기</button>'); m.onclick = () => { ct.classList.remove('clamp'); m.remove(); }; ct.after(m); } });
      ct.onclick = (e) => { const ts = e.target.closest('.ts'); if (ts) { Watch.player.seek(+ts.dataset.t); Watch.player.play(); $('#main').scrollTo({ top: 0, behavior: 'smooth' }); } };
      const mb = el.querySelector('.cmMore');
      if (mb) mb.onclick = (e) => { e.stopPropagation(); this.cmMenu(c, el, mb); };
      const db = el.querySelector('.doRep');
      if (db) db.onclick = (e) => {
        e.stopPropagation();
        const slot = el.querySelector('.repSlot'); if (slot.firstChild) { slot.firstChild.querySelector('textarea').focus(); return; }
        // 답글에 답글: 같은 줄기에 @이름 을 붙여서
        const ib = this.inputBox({ reply: { params: c.replyParams, mention: isReply && c.author ? (c.author.startsWith('@') ? c.author : '@' + c.author) : '' }, done: (nc) => {
          const rp = isReply ? cl : el.querySelector('.replies');
          rp.style.display = ''; const t = h('<div></div>'); this.render(t, [nc], true); t.firstChild.classList.add('mine'); rp.appendChild(t.firstChild);
        } });
        slot.appendChild(ib); ib.classList.add('on'); ib.querySelector('textarea').focus();
      };
      const rb = el.querySelector('.rep');
      if (rb) {
        let open = false, loaded = false;
        rb.onclick = async () => {
          const rp = el.querySelector('.replies');
          open = !open; rp.style.display = open ? '' : 'none';
          rb.innerHTML = ic(open ? 'expandLess' : 'expandMore', 'sm') + `답글 ${esc(c.replies || '')}개`;
          if (open && !loaded) {
            const mine = [...rp.querySelectorAll(':scope > .cm.mine')]; // 방금 단 답글은 목록을 받아도 남겨 둠
            loaded = true; rp.innerHTML = '<div class="spinner" style="width:22px;height:22px;margin:10px"></div>';
            let tok = c.replyToken; rp.innerHTML = '';
            const more = async () => {
              const d = await API.get('/api/comments?token=' + encodeURIComponent(tok));
              this.render(rp, d.comments, true); tok = d.cont;
              const have = new Set(d.comments.map(x => x.text));
              mine.splice(0).forEach(m => { if (!have.has(m.querySelector('.ct').textContent)) rp.appendChild(m); });
              if (tok && d.comments.length) { const b = h(`<button class="rep">${ic('expandMore', 'sm')}답글 더보기</button>`); b.onclick = () => { b.remove(); more(); }; rp.appendChild(b); }
            };
            more().catch(e => rp.innerHTML = `<div class="st">${esc(e.message)}</div>`);
          }
        };
      }
      cl.appendChild(el);
    }
  },
};
