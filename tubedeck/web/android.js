// ---------- 안드로이드 앱 (TubeDeck for Android) ----------
// 앱의 WebView가 window.TDAndroid 를 넣어 줌. PC 전용 기능(내 동영상·리모컨·PC 로그인 창)은 숨김. 멀티뷰는 폰에서 6칸까지.
(() => {
  if (!window.TDAndroid) return;
  document.documentElement.classList.add('android');
  window.ANDROID = true;
  const HIDE = ['local'];
  const _sh = sideHidden;
  sideHidden = (k) => HIDE.includes(k) || _sh(k);
  // 멀티뷰: 폰은 6칸까지 (동시에 여러 영상을 풀어 보여 주는 힘과 화면 크기 때문)
  Deck.max = 6;
  if (Deck.tiles.length > 6) Deck.tiles.splice(6);
  // 공유: 안드로이드 기기의 공유 화면(카톡·메시지·링크 복사 등)으로
  window.tdShare = (title, url) => { try { TDAndroid.share(title || '', url); } catch (e) { copyText(url); } };

  // 폰에서는 쓰지 않는 메뉴 항목 (항상 위 미니 창)
  const _pm = popMenu;
  popMenu = (x, y, items, ...rest) => _pm(x, y, (items || []).filter(it => !(it && typeof it === 'object' && ['miniwin'].includes(it.icon))).map(it => (it && typeof it === 'object' && it.k ? Object.assign({}, it, { k: null }) : it)), ...rest); // 키보드 단축키 글자(R·S)는 폰에서 의미 없음

  // YouTube 로그인: 구글은 앱 안의 로그인 창을 막아 두어서, PC의 TubeDeck에서 로그인을 넘겨받음
  Login.open = () => {
    const m = $('#modal');
    m.innerHTML = `<div class="mbox"><h2>${ic('user')}YouTube 계정 로그인</h2>
      <p>구글은 보안 정책으로 앱 안에서 구글 로그인을 할 수 없게 막아 두었어요. 그래서 <b style="color:var(--text)">PC의 TubeDeck에 로그인된 계정을 넘겨받는 방식</b>으로 로그인합니다.</p>
      <ul><li>PC의 TubeDeck에서 <b style="color:var(--text)">설정 › 계정 › 안드로이드 앱으로 로그인 보내기 [QR 보기]</b></li>
      <li>아래 <b style="color:var(--text)">[카메라로 QR 찍기]</b>를 누르고 PC 화면의 QR을 비추면 바로 로그인을 가져와요</li>
      <li>폰과 PC가 같은 Wi-Fi에 있어야 해요. MBC·SBS 로그인도 함께 넘어옵니다.</li></ul>
      <div class="acts"><button class="btn no">닫기</button><button class="btn pri scan">${ic('camera')}카메라로 QR 찍기</button></div></div>`;
    m.classList.add('on');
    m.querySelector('.no').onclick = () => m.classList.remove('on');
    m.querySelector('.scan').onclick = () => {
      if (TDAndroid.scanQr) TDAndroid.scanQr();
      else toast('이 버전의 앱에서는 기본 카메라 앱으로 QR을 찍어 주세요', { ms: 6000 });
    };
  };
  // 넘겨받기 결과 (앱이 부름)
  window.tdXferDone = (r) => {
    if (!r || r.error) { toast('로그인을 가져오지 못했어요' + (r && r.error ? ': ' + r.error : ''), { err: true, ms: 8000 }); return; }
    const parts = [];
    if (r.yt) parts.push('YouTube' + (r.name ? ` (${r.name})` : ''));
    if (r.tv && r.tv.length) parts.push(r.tv.join('·'));
    toast(parts.length ? parts.join(', ') + ' 로그인을 가져왔어요' : '가져온 로그인이 확인되지 않았어요. PC에서 로그인 상태를 확인해 주세요', { ms: 6000 });
    try { TV.list = null; viewCache.clear(); } catch (e) { }
    refreshState().then(() => { try { renderAcct(); } catch (e) { } route(true); });
  };

  // 방송사 로그인: 앱 안의 로그인 화면에서 직접 (비밀번호는 방송사 페이지에만 입력)
  TV.login = (site) => { try { TDAndroid.tvLogin(site); } catch (e) { toast('이 버전의 앱에서는 방송사 로그인을 할 수 없어요'); } };
  const _tvOut = TV.logout.bind(TV);
  TV.logout = async (site) => { try { TDAndroid.tvLogout(site); } catch (e) { } return _tvOut(site); };
  window.tdTvLoginDone = (ok, name) => {
    toast(ok ? `${name} 로그인했어요` : `${name} 로그인이 확인되지 않았어요. 로그인한 뒤 [로그인 완료]를 눌러 주세요`, { err: !ok, ms: 6000 });
    TV.list = null; route(true);
  };

  // 다른 재생 방식(DASH)은 PC의 yt-dlp가 있어야 해서 폰에서는 없음: '소리가 안 나와요'는 안드로이드 재생기 ↔ 웹 재생기 전환 (player.js switchWay)

  // 영상 설정 메뉴: 폰에서 의미 없는 항목(장면 저장 = PC 사진 폴더) 빼기
  if (typeof Player !== 'undefined') {
    const _om = Player.prototype.openMenu;
    Player.prototype.openMenu = function (page) {
      const r = _om.call(this, page);
      const m = this.menuEl;
      if (m) {
        m.querySelectorAll('.mi').forEach(mi => { if (/^\s*장면 저장/.test(mi.textContent)) mi.remove(); });
        m.classList.add('plSheet');
        (document.fullscreenElement || document.body).appendChild(m); // 영상 칸 밖으로 (칸 안에서는 잘림)
      }
      return r;
    };
  }
  // 지금 장면 저장: PC 사진 폴더 대신 폰 갤러리(사진 › TubeDeck)로
  if (typeof Player !== 'undefined') Player.prototype.snapshot = async function () {
    const v = this.v;
    if (!v.videoWidth) { this.toastIn('저장할 장면이 없습니다'); return; }
    try {
      let b64;
      if (this.eng && this.eng.tvn) { // 안드로이드 재생기: 재생기 화면을 그대로 복사
        b64 = await TVNV.snap();
        if (!b64) throw new Error('재생기 화면을 복사하지 못했어요');
      } else {
        const c = document.createElement('canvas'); c.width = v.videoWidth; c.height = v.videoHeight;
        c.getContext('2d').drawImage(v, 0, 0);
        b64 = c.toDataURL('image/jpeg', 0.95).split(',')[1];
      }
      const name = ((this.meta && this.meta.title) || 'TubeDeck').slice(0, 40) + '_' + fmtTime(v.currentTime).replace(/:/g, '-');
      const r = String(TDAndroid.saveImage(b64, name) || '');
      if (!r.startsWith('ok')) throw new Error(r || '저장 실패');
      this.flash('check');
      toast(r === 'ok' ? '장면을 갤러리에 저장했습니다 (사진 › TubeDeck)' : '장면을 저장했습니다');
    } catch (e) { toast('장면을 저장하지 못했습니다: ' + e.message, { err: true }); }
  };
  // 유튜브에서 열기 등 바깥 주소: 앱 안에서 다시 열리지 않게 유튜브 앱·브라우저로
  const _wo = window.open;
  window.open = function (url, ...rest) {
    const u = String(url || '');
    if (/^https?:\/\//.test(u) && !/^https?:\/\/(127\.0\.0\.1|localhost)[:/]/.test(u) && TDAndroid.openUrl) { TDAndroid.openUrl(u); return null; }
    return _wo.call(window, url, ...rest);
  };

  // 작은 창(PIP): 폰의 PIP 창으로. PIP 중에는 영상만 보이게
  // 작은 창 버튼: 바로 다른 앱 위의 작은 창(PIP). 앱 안의 작은 화면은 설정 [다른 화면으로 가도 계속 재생]
  if (typeof Player !== 'undefined') {
    const pipWeb = Player.prototype.togglePiP; // 브라우저 모드(유튜브 플레이어·유튜브 화면)는 그 화면 안에서 작은 창으로 (12-25: 앱 PIP 가 TubeDeck 화면의 영상만 찾아 '볼 수 없습니다' 이던 것)
    Player.prototype.togglePiP = function () { if ((this.fr || this.yw) && window.TDiOS) return pipWeb.call(this); try { TDAndroid.pip(); } catch (e) { this.toastIn('작은 창으로 볼 수 없습니다'); } };
  }
  window.tdPip = (on) => {
    document.documentElement.classList.toggle('pipMode', on);
    document.querySelectorAll('.pl.pipT').forEach(e => e.classList.remove('pipT'));
    if (!on) { setTimeout(() => window.dispatchEvent(new Event('resize')), 300); return; }
    const vids = [...document.querySelectorAll('.pl video')];
    const v = vids.find(x => !x.paused) || (Watch.player && Watch.player.v);
    const pl = v && v.closest('.pl'); if (pl) pl.classList.add('pipT');
    // 작은 창으로 바뀐 직후 영상 층을 새로 그리게 (예전 크기의 화면이 겹쳐 남는 문제)
    if (v) { v.style.visibility = 'hidden'; requestAnimationFrame(() => requestAnimationFrame(() => { v.style.visibility = ''; })); }
  };

  // 설정: 폰에서는 쓸 수 없는 항목 숨기기
  const PC_ONLY_ROWS = ['미리보기 버튼', '장면 저장 폴더', 'Windows 11', '오프라인 보관함', '오프라인 보관 위치', '새 영상·라이브 시작 알림', '단축키'];
  const tidySettings = (v) => {
    v.querySelectorAll('.setRow').forEach(r => { const b = r.querySelector('.sl b'); if (b && PC_ONLY_ROWS.some(t => b.textContent.startsWith(t))) r.remove(); });
    v.querySelectorAll('.setCard').forEach(c => { const t = c.querySelector('h2'); if (t && t.textContent.startsWith('폰으로 조작') && !(window.TVNav && TVNav.on)) c.remove(); }); // TV: 폰으로 조작은 남김
    v.querySelectorAll('.sideTog [data-side]').forEach(b => { if (HIDE.includes(b.dataset.side)) b.remove(); });
    const up = v.querySelector('.btn.upd'); if (up) { const row = up.closest('.setRow'); up.remove(); const sp = row && row.querySelector('.sl span'); if (sp) sp.textContent = '© octopusy · 안드로이드 앱'; }
    const aa = v.querySelector('.acctArea .sl span'); if (aa && !aa._t) { aa._t = 1; aa.textContent = '계정을 4개까지 추가해 두고 바로 바꿀 수 있어요. 시청 기록·설정은 계정마다 따로 저장돼요. 계정은 PC나 폰의 TubeDeck에서 로그인을 넘겨받아 추가해요 (아래 \'다른 기기에서 로그인 받기\').'; }
    v.querySelectorAll('.setRow .sl span').forEach(sp => { if (/PC/.test(sp.textContent)) sp.textContent = sp.textContent.replace('이 PC에만', '이 폰에만').replace('PC 부담', '폰 부담').replace('PC와 ', '폰과 '); });
  };
  let tidyPend = false;
  new MutationObserver(() => {
    if (tidyPend) return;
    const v = document.querySelector('.view.set'); if (!v || !v.querySelector('.setCard')) return;
    tidyPend = true; requestAnimationFrame(() => { tidyPend = false; tidySettings(v); });
  })
    .observe(document.documentElement, { childList: true, subtree: true });
  document.addEventListener('DOMContentLoaded', () => setTimeout(() => {
    // 큰 화면(왼쪽 메뉴 고정)에서는 메뉴를 좁게/넓게, 그 밖에는 서랍처럼 열고 닫기
    $('#menuBtn').onclick = (e) => {
      e.stopPropagation();
      if (innerWidth >= 1200 && !document.body.classList.contains('watching')) document.body.classList.toggle('slim');
      else document.body.classList.toggle('sideOpen');
    };
    $('#side').addEventListener('click', (e) => { if (e.target.closest('.nav')) document.body.classList.remove('sideOpen'); });
  }, 0));
  // 재생 중인지 앱에 알림 (알림창 표시 + 화면이 꺼져도 재생이 끊기지 않게)
  let last = null, tm = null;
  const report = () => {
    clearTimeout(tm);
    tm = setTimeout(() => {
      const on = [...document.querySelectorAll('video,audio')].some(v => !v.paused && !v.ended && v.readyState > 1);
      const t = (document.title || '').replace(/ - TubeDeck$/, '');
      const key = on + '|' + t;
      if (key === last) return; last = key;
      try { if (TDAndroid.setAutoPip) TDAndroid.setAutoPip(!!S.autoPip && !Deck.mounted); } catch (e) { } // 멀티뷰는 작은 창으로 가지 않음
      try { TDAndroid.playing(on, on ? t : ''); } catch (e) { }
    }, 400);
  };
  ['play', 'playing', 'pause', 'ended', 'emptied'].forEach(ev => document.addEventListener(ev, report, true));
  // 미디어 세션 (블루투스 이어폰·자동차·잠금 화면): 지금 플레이어의 제목·채널·위치·길이
  const curPlayer = () => {
    if (typeof Shorts !== 'undefined' && Shorts.player && Shorts.root && Shorts.root.isConnected) return { p: Shorts.player, shorts: true };
    if (Watch.player) return { p: Watch.player, shorts: false };
    return null;
  };
  let mt = null;
  const media = () => {
    clearTimeout(mt);
    mt = setTimeout(() => {
      const c = curPlayer(); if (!c || !TDAndroid.media) return;
      const v = c.p.v; if (!v) return;
      // 쇼츠: 넘긴 직후(정보를 받기 전)에는 목록의 제목·채널로
      const sm = c.shorts && Shorts.cur && Shorts.cur() ? (META.get(Shorts.cur().id) || {}) : {};
      const info = c.shorts ? (Shorts.info && Shorts.cur && Shorts.cur() && Shorts.info.id === Shorts.cur().id ? Shorts.info : sm) : (Watch.info || {});
      const title = info.title || (document.title || '').replace(/ - TubeDeck$/, '');
      const dur = isFinite(v.duration) && !(c.p.o && c.p.o.live) ? v.duration : 0;
      try { TDAndroid.media(!v.paused && !v.ended, title, info.channel || '', v.currentTime || 0, dur, v.playbackRate || 1); } catch (e) { }
    }, 250);
  };
  ['play', 'playing', 'pause', 'ended', 'seeked', 'ratechange', 'durationchange', 'loadedmetadata'].forEach(ev => document.addEventListener(ev, (e) => { if (e.target && e.target.tagName === 'VIDEO') media(); }, true));
  window.tdMediaRefresh = media; // 쇼츠를 넘기면 제목이 바로 바뀌게
  // 영상 크기 → 작은 창(PIP) 비율
  document.addEventListener('loadedmetadata', (e) => {
    const v = e.target; if (!v.closest || !v.closest('.wPlayerSlot,.pl')) return;
    if (v.videoWidth && v.videoHeight) try { TDAndroid.videoSize(v.videoWidth, v.videoHeight); } catch (x) { }
  }, true);
  // 화질이 바뀌어 영상 크기가 달라지면 영상 층을 새로 그리게 (일부분만 확대돼 보이는 문제 대비)
  document.addEventListener('resize', (e) => {
    const v = e.target; if (!v || v.tagName !== 'VIDEO' || !v.closest('.pl')) return;
    try { TDAndroid.videoSize(v.videoWidth, v.videoHeight); } catch (x) { }
    v.style.visibility = 'hidden';
    requestAnimationFrame(() => requestAnimationFrame(() => { v.style.visibility = ''; }));
  }, true);
  // 작은 창 버튼 (▶/❚❚, 다음)
  // ---- 좌우로 밀어서 뒤로·앞으로 (브라우저처럼): 오른쪽으로 밀면 이전 화면, 왼쪽으로 밀면 다음 화면 ----
  {
    const NO = '.deck,.hscroll,.hsRow,.chips,.filters,.chapList,.wPlayerSlot,.cmSheet,.trSheet,.shCm,.menu,.sheet,input,textarea,select,[contenteditable],.pvBar,#dock,.toast';
    const bub = document.createElement('div'); bub.className = 'swNav'; bub.innerHTML = ic('back');
    // 옆으로 스크롤되는 곳(챕터 줄 등) 위에서 민 것은 그 줄을 넘기는 것 → 앞뒤 이동 안 함 (이름을 몰라도)
    const inHScroll = (el) => {
      for (let n = el; n && n !== document.body && n.nodeType === 1; n = n.parentElement) {
        if (n.scrollWidth > n.clientWidth + 2) { const o = getComputedStyle(n).overflowX; if (o === 'auto' || o === 'scroll') return true; }
      }
      return false;
    };
    let st = null;
    const reset = () => { st = null; bub.className = 'swNav'; bub.style.transform = ''; };
    document.addEventListener('touchstart', (e) => {
      // 영상 플레이어 위는 제외 (두 번 눌러 이동 등). 쇼츠는 좌우=뒤로·앞으로, 위아래=다음 쇼츠라 같이 씀
      const inPl = e.target.closest && e.target.closest('.pl') && !e.target.closest('.shorts');
      if (e.touches.length !== 1 || inPl || (e.target.closest && e.target.closest(NO)) || document.body.classList.contains('cmOpen') || inHScroll(e.target)) { st = null; return; }
      const t = e.touches[0]; st = { x: t.clientX, y: t.clientY, mode: null };
    }, { passive: true, capture: true });
    document.addEventListener('touchmove', (e) => {
      if (!st) return;
      const t = e.touches[0], dx = t.clientX - st.x, dy = t.clientY - st.y; st.dx = dx;
      if (!st.mode) {
        if (Math.abs(dx) < 14 && Math.abs(dy) < 14) return;
        st.mode = Math.abs(dx) > Math.abs(dy) * 1.6 ? 'h' : 'v';
        if (st.mode === 'v') { st = null; return; }
        if (!bub.isConnected) document.body.appendChild(bub);
      }
      const back = dx > 0, d = Math.min(Math.abs(dx) - 14, 140);
      // 갈 곳이 없으면(첫 화면에서 뒤로, 마지막 화면에서 앞으로) 화살표가 켜지지 않음
      if (st.nav === undefined) { try { st.nav = TDAndroid.nav ? String(TDAndroid.nav()) : 'bf'; } catch (x) { st.nav = ''; } }
      const can = back ? (st.nav.includes('b') || !!document.querySelector('.cmSheet,.trSheet,#modal.on') || document.body.classList.contains('sideOpen')) : st.nav.includes('f');
      st.go = d >= 90 && can ? (back ? -1 : 1) : 0;
      bub.className = 'swNav show ' + (back ? 'l' : 'r') + (st.go ? ' on' : '');
      bub.style.transform = `translate(${back ? d * 0.6 : -d * 0.6}px,-50%) rotate(${back ? 0 : 180}deg)`;
    }, { passive: true, capture: true });
    const done = () => {
      if (!st) return;
      const g = st.go, st0 = st; reset();
      if (g < 0) { if (!(window.tdBack && tdBack())) history.back(); }
      else if (g > 0) history.forward();
      else if (st0 && st0.mode === 'h' && Math.abs(st0.dx || 0) > 100) toast(st0.dx > 0 ? '처음 화면이에요' : '앞으로 갈 화면이 없어요');
    };
    document.addEventListener('touchend', done, { capture: true });
    document.addEventListener('touchcancel', reset, { capture: true });
  }
  // 미리보기 중인 카드가 화면 밖으로 나가면 멈춤
  document.addEventListener('scroll', () => {
    if (typeof Preview === 'undefined' || !Preview.el) return;
    const r = Preview.el.getBoundingClientRect();
    if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) Preview.stop();
  }, { passive: true, capture: true });

  // 작은 창 버튼·미디어 버튼(블루투스·자동차·잠금 화면·알림창): toggle play pause next prev fwd back seek:초
  window.tdPipAction = (a) => {
    const c = curPlayer(); if (!c) return;
    const p = c.p, v = p.v;
    if (a === 'toggle') p.toggle();
    else if (a === 'play' || a === 'pause') mediaBtn(a, p);
    else if (a === 'next') { if (c.shorts) Shorts.go(1); else if (p.o.onNext) p.o.onNext(); }
    else if (a === 'prev') {
      if (c.shorts) Shorts.go(-1);
      else if (v.currentTime > 5 || !p.o.hasPrev || !p.o.hasPrev()) v.currentTime = 0; // 다른 플레이어처럼: 5초 넘게 봤으면 처음으로
      else p.o.onPrev();
    }
    else if (a === 'fwd') v.currentTime = Math.min((v.duration || 1e9) - 1, v.currentTime + 10);
    else if (a === 'back') v.currentTime = Math.max(0, v.currentTime - 10);
    else if (a.startsWith('seek:')) { const t = parseFloat(a.slice(5)); if (isFinite(t)) v.currentTime = t; }
    media();
  };
  // 영상 화면을 떠나면: 설정 [다른 화면으로 가도 계속 재생]이 켜져 있거나 [앱 안 작은 화면]을 눌렀으면 구석의 작은 화면으로, 아니면 닫음
  const _leave = Watch.leave;
  Watch.leave = function (toDeck) {
    if ((S.miniOnLeave || this.forceMini) && !toDeck) return _leave.call(this, toDeck);
    this.forceMini = false;
    if (this.cur) this.close();
  };

  // ---- 영상 화면: 댓글은 접어 두고(첫 댓글만), 누르면 영상 아래로 올라오는 시트로 ----
  const cmClose = () => { const c = document.querySelector('.comments.cmSheet'); if (!c) return false; c.classList.remove('cmSheet'); c.classList.add('cmFold'); document.body.classList.remove('cmOpen'); return true; };
  // 아래에서 올라오는 창의 자리: 폰 세로면 영상 바로 아래부터, 두 칸 배치면 왼쪽 칸 위에
  const sheetPlace = (c) => {
    const slot = document.querySelector('.wPlayerSlot'), info = document.querySelector('.wInfo'), side = document.querySelector('.wSide');
    let top = slot ? Math.max(0, slot.getBoundingClientRect().bottom) : 0;
    const two = info && side && side.getBoundingClientRect().left >= info.getBoundingClientRect().right - 4; // 두 칸 배치(가로 화면)
    if (two) {
      const r = info.getBoundingClientRect();
      c.style.left = r.left + 'px'; c.style.right = 'auto'; c.style.width = r.width + 'px';
    } else { c.style.left = c.style.right = c.style.width = ''; }
    const tb = document.querySelector('#top'); const minTop = tb ? tb.getBoundingClientRect().bottom : 0;
    if (top > innerHeight * 0.55 || top < minTop) top = two ? minTop : Math.max(minTop, innerHeight * 0.3); // 영상이 화면 밖이거나 너무 아래면
    c.style.setProperty('--cmTop', top + 'px');
  };
  const cmOpen = (c) => {
    sheetPlace(c);
    c.classList.remove('cmFold'); c.classList.add('cmSheet'); c.scrollTop = 0;
    document.body.classList.add('cmOpen');
  };
  const foldComments = (c) => {
    if (c._fold) return; c._fold = true;
    c.classList.add('cmFold');
    c.addEventListener('click', (e) => {
      if (c.classList.contains('cmFold')) { e.preventDefault(); e.stopPropagation(); cmOpen(c); return; }
      if (e.target.closest('.cmX')) { e.stopPropagation(); cmClose(); }
    }, true);
    const addX = () => { const h3 = c.querySelector('h3'); if (h3 && !h3.querySelector('.cmX')) h3.appendChild(h(`<button class="ibtn cmX" title="닫기">${ic('close')}</button>`)); };
    addX(); new MutationObserver(addX).observe(c, { childList: true });
  };
  new MutationObserver(() => { document.querySelectorAll('.watch .comments:not(.cmSheet)').forEach(foldComments); })
    .observe(document.documentElement, { childList: true, subtree: true });
  window.addEventListener('hashchange', () => { cmClose(); });

  // 앱의 [뒤로] 버튼: 열린 메뉴·창부터 닫고, 그다음 이전 화면 (처리했으면 true)
  // 대본: 폰에서는 옆 칸이 영상 목록 아래라 안 보임 → 댓글처럼 아래에서 올라오는 창으로
  if (typeof Transcript !== 'undefined') {
    const _tm = Transcript.mount, _tu = Transcript.unmount;
    Transcript.mount = async function (side, player) {
      cmClose();
      const r = await _tm.call(this, side, player);
      const b = this.box;
      const info = document.querySelector('.wInfo'), sd = document.querySelector('.wSide');
      const two = info && sd && sd.getBoundingClientRect().left >= info.getBoundingClientRect().right - 4; // 두 칸 배치면 오른쪽 칸 맨 위에 그대로
      if (b && b.isConnected && !two) {
        const m = document.querySelector('#main'); if (m) m.scrollTop = 0;
        sheetPlace(b); b.classList.add('trSheet'); document.body.appendChild(b); document.body.classList.add('cmOpen');
      }
      return r;
    };
    Transcript.unmount = function () { document.body.classList.remove('cmOpen'); return _tu.apply(this, arguments); };
  }
  const trClose = () => { const b = document.querySelector('.trBox'); if (!b) return false; Transcript.unmount(); return true; };
  window.addEventListener('hashchange', () => { if (document.querySelector('.trBox.trSheet')) Transcript.unmount(); });

  // ---- 검색: 유튜브 앱처럼 위쪽은 🔍 아이콘만, 누르면 검색 화면 (← · 입력 · 🎤 음성 검색) ----
  {
    const MIC = '<svg class="i" viewBox="0 0 24 24"><path d="M12 14c1.66 0 3-1.34 3-3V5c0-1.66-1.34-3-3-3S9 3.34 9 5v6c0 1.66 1.34 3 3 3zm5.3-3c0 3-2.54 5.1-5.3 5.1S6.7 14 6.7 11H5c0 3.41 2.72 6.23 6 6.72V21h2v-3.28c3.28-.48 6-3.3 6-6.72h-1.7z"/></svg>';
    const q = $('#q'), wrap = $('#searchWrap'), sbox = $('#searchBox');
    const openBtn = h(`<button class="ibtn" id="qOpen" title="검색">${ic('search')}</button>`);
    const exitBtn = h(`<button class="ibtn" id="qExit" title="닫기">${ic('back')}</button>`);
    const mic = h(`<button class="ibtn" id="qMic" title="음성으로 검색">${MIC}</button>`);
    $('#topRight').prepend(openBtn);
    wrap.prepend(exitBtn); wrap.appendChild(mic);
    // 입력 칸 안 오른쪽 버튼: → 대신 🔍 (누르면 바로 검색). ✕ 는 글자가 있을 때 모두 지우기
    const sb = $('#searchBtn'); sb.innerHTML = ic('search'); sb.title = '검색';
    sb.addEventListener('pointerdown', (e) => e.preventDefault()); // 누르는 순간 키보드가 내려가며 칸이 움직이지 않게
    $('#qClear').addEventListener('pointerdown', (e) => e.preventDefault()); // 지운 뒤에도 키보드가 그대로
    q.placeholder = '검색하거나 유튜브 주소 붙여 넣기';
    q.setAttribute('enterkeyhint', 'search');
    const curQ = () => location.hash.startsWith('#/search') ? (new URLSearchParams(location.hash.split('?')[1] || '').get('q') || '') : '';
    window.addEventListener('hashchange', () => closeS());
    const openS = (text) => {
      document.body.classList.add('srchOn');
      q.value = text != null ? text : curQ();
      sbox.classList.toggle('has', !!q.value);
      q.focus(); showSuggest();
    };
    const closeS = () => { if (!document.body.classList.contains('srchOn')) return false; document.body.classList.remove('srchOn'); hideSuggest(); q.blur(); return true; };
    window.tdSearchClose = closeS;
    openBtn.onclick = () => openS(); // 검색 결과 화면에서 누르면 그 검색어가 들어 있음 (✕로 바로 지우기)
    exitBtn.onclick = () => closeS();
    // 음성 검색: 폰의 음성 인식(구글)으로 말한 것을 글자로 받아 바로 검색
    mic.onclick = () => { try { TDAndroid.voice(); } catch (e) { toast('이 폰에서는 음성 검색을 쓸 수 없어요'); } };
    window.tdVoice = (text) => {
      if (text == null) { toast('음성 검색을 쓸 수 없어요. 구글 앱(음성 인식)이 있어야 해요'); return; }
      if (!text) return;
      openS(text); doSearch(text);
    };
    // 검색하면 검색 화면을 닫음 (doSearch 는 주소만 바꾸므로 hashchange 에서 닫힘. 같은 검색어면 바로 닫기)
    const _ds = doSearch;
    doSearch = function (v) { const r = _ds.apply(this, arguments); closeS(); return r; };
  }

  // 멀티뷰: 앱을 나가면(홈 버튼·다른 앱) 모든 칸을 멈추고, 돌아오면 보던 칸만 다시 재생
  document.addEventListener('visibilitychange', () => {
    if (!Deck.mounted) return;
    if (document.hidden) Deck.tiles.forEach(t => { if (t.player) { t.bgPaused = !t.player.v.paused; if (t.bgPaused) t.player.pause(); } });
    else Deck.tiles.forEach(t => { if (t.player && t.bgPaused) t.player.play(); t.bgPaused = false; });
  });
  // 칸을 누르면 그 칸의 위쪽 버튼(닫기·바꾸기·크게 보기 등)을 3초 동안 보여 줌 (폰에는 마우스 올리기가 없어서)
  // 전체 화면이면 [원래 크기] 버튼도 같이 보였다가 같이 사라짐 (칸의 조작 막대와 같은 3초)
  let dmT = null;
  const tileOf = (b) => Deck.tiles.find(t => t.box === b);
  document.addEventListener('touchstart', (e) => {
    const b = e.target.closest && e.target.closest('.deck .tileBox'); if (!b) return;
    // 누르기 전에 조작 막대가 보이고 있었는지 (빈 곳을 다시 누르면 숨기려고)
    const t0 = tileOf(b);
    b._wasUi = b.classList.contains('showHead') && !!(t0 && t0.player && t0.player.el.classList.contains('ui'));
    if (t0 && t0.player) t0.player.ui(); // 칸 어디를 눌러도 위·아래 조작이 함께 보이게
    b.classList.add('showHead'); clearTimeout(b._hdT);
    b._hdT = setTimeout(() => b.classList.remove('showHead'), 3000);
    const dm = b.closest('.deckMain');
    if (dm) { dm.classList.add('dUi'); clearTimeout(dmT); dmT = setTimeout(() => dm.classList.remove('dUi'), 3000); }
  }, { passive: true, capture: true });
  // 조작이 숨어 있을 때 누르면 '보이기만' (그 자리에 있던 버튼·소리 알약·진행 막대가 바로 눌리지 않게)
  document.addEventListener('click', (e) => {
    const b = e.target.closest && e.target.closest('.deck .tileBox'); if (!b || b._wasUi) return;
    if (e.target.closest('.num, .stX')) return; // 번호·재생 정보 닫기는 늘 보이니 바로
    if (e.target.closest('button, .ctrl, .auPill, .thead')) { e.stopPropagation(); e.preventDefault(); }
  }, true);
  // 조작이 보이는 칸의 빈 곳(영상·제목)을 누르면 조작을 숨김 (일반 영상처럼)
  document.addEventListener('click', (e) => {
    const b = e.target.closest && e.target.closest('.deck .tileBox'); if (!b || !b._wasUi) return;
    if (e.target.closest('button, .ctrl, .num, .menu, .pmenu, input, a')) return;
    b._wasUi = false;
    setTimeout(() => {
      const t = tileOf(b); if (t && t.player && t.player.menuOpen) return;
      b.classList.remove('showHead'); clearTimeout(b._hdT);
      if (t && t.player) { clearTimeout(t.player.uiT); t.player.el.classList.remove('ui'); }
      const dm = b.closest('.deckMain'); if (dm) { dm.classList.remove('dUi'); clearTimeout(dmT); }
    }, 0);
  });
  // 폰을 돌리면(세로↔가로) 자동 배치를 다시
  let deckOri = null;
  addEventListener('resize', () => {
    if (!Deck.mounted || Deck.layout !== 'auto') return;
    const o = innerHeight > innerWidth;
    if (o !== deckOri) { deckOri = o; setTimeout(() => Deck.render(), 120); }
  });

  // 위쪽 ← → : 갈 화면이 없으면 흐리게
  const navUpd = () => {
    let n = 'bf'; try { n = TDAndroid.nav ? String(TDAndroid.nav()) : 'bf'; } catch (e) { }
    const b = $('#back'), f = $('#fwd');
    if (b) b.classList.toggle('dis', !n.includes('b'));
    if (f) f.classList.toggle('dis', !n.includes('f'));
  };
  addEventListener('hashchange', () => setTimeout(navUpd, 150));
  setTimeout(navUpd, 500);

  window.tdBack = () => {
    if (window.tdSearchClose && tdSearchClose()) return true;
    if (trClose()) return true;
    if (cmClose()) return true;
    if (typeof Shorts !== 'undefined' && Shorts.cmOpen && Shorts.root && Shorts.root.isConnected) { Shorts.toggleComments(false); return true; }
    const m = document.querySelector('.menu'); if (m) { m.remove(); return true; }
    if (typeof IosFS !== 'undefined' && IosFS.el) { IosFS.set(null); return true; } // TV 전체 화면 끄기
    if (document.body.classList.contains('rcFill') && typeof RC !== 'undefined') { RC.view(''); return true; } // 폰 리모컨으로 켠 전체 화면 끄기
    const md = document.querySelector('#modal.on'); if (md) { md.classList.remove('on'); return true; }
    if (document.body.classList.contains('sideOpen')) { document.body.classList.remove('sideOpen'); return true; }
    if (Deck.mounted && Deck.drawerOpen) { Deck.closeDrawer(); return true; }
    if (document.fullscreenElement) { document.exitFullscreen(); return true; }
    return false;
  };
})();
// TV: 폰으로 조작 카드에서 PC 전용 줄 빼고, 'PC' 글자를 'TV'로
(() => {
  if (!(window.TVNav && TVNav.on) || typeof RCUI === 'undefined') return;
  const _rr = RCUI.render.bind(RCUI);
  RCUI.render = function (d, pair) {
    _rr(d, pair);
    const box = this.card && this.card.querySelector('.rcBody'); if (!box) return;
    box.querySelectorAll('.setRow').forEach(r => { const b = r.querySelector('.sl b'); if (b && /창을 닫아도|Windows 시작|폰이 연결되면/.test(b.textContent)) r.remove(); });
    const w = document.createTreeWalker(this.card, NodeFilter.SHOW_TEXT); let n;
    while ((n = w.nextNode())) if (n.nodeValue.includes('PC')) n.nodeValue = n.nodeValue.replace(/PC/g, 'TV').replace(/\s*처음 켤 때 Windows 방화벽[^.]*\./, '');
  };
})();

