// TubeDeck 폰 앱(안드로이드)이 유튜브 화면에 넣는 기본 광고 차단 (아이폰은 YouTubeView.swift 의 AdBlock.scriptlet 과 같음 — 고치면 같이)
(function () {
  var h = location.hostname;
  if (!/(^|\.)youtube(-nocookie)?\.com$/.test(h) || window.__tdAB) return;
  window.__tdAB = 1;
  var KEYS = ['adPlacements', 'playerAds', 'adSlots', 'adBreakHeartbeatParams'];
  function strip(o, d) {
    if (!o || typeof o !== 'object' || d > 3) return;
    for (var i = 0; i < KEYS.length; i++) if (KEYS[i] in o) { try { delete o[KEYS[i]]; } catch (e) { } }
    if (Array.isArray(o)) { for (var j = 0; j < o.length && j < 8; j++) strip(o[j], d + 1); return; }
    if (o.playerResponse) strip(o.playerResponse, d + 1);
    if (o.response) strip(o.response, d + 1);
  }
  var jp = JSON.parse;
  JSON.parse = function () { var r = jp.apply(this, arguments); try { strip(r, 0); } catch (e) { } return r; };
  var rj = Response.prototype.json;
  Response.prototype.json = function () { return rj.apply(this, arguments).then(function (r) { try { strip(r, 0); } catch (e) { } return r; }); };
  var ipr;
  try { Object.defineProperty(window, 'ytInitialPlayerResponse', { configurable: true, get: function () { return ipr; }, set: function (v) { try { strip(v, 0); } catch (e) { } ipr = v; } }); } catch (e) { }
  // 작은 창(PIP): TubeDeck 이 부탁하면 (브라우저 모드). 아이폰이 막으면 [작은 창으로 보기] 단추를 잠깐 띄워 한 번 더 누르게
  function pipAsk(v) {
    if (document.getElementById('__tdpip')) return;
    var b = document.createElement('button'); b.id = '__tdpip'; b.textContent = '작은 창(PIP)으로 보기';
    b.style.cssText = 'position:fixed;left:50%;top:50%;transform:translate(-50%,-50%);z-index:2147483647;padding:12px 18px;border:0;border-radius:22px;background:rgba(0,0,0,.75);color:#fff;font:600 15px -apple-system,sans-serif';
    b.onclick = function (ev) { ev.stopPropagation(); try { v.removeAttribute('disablepictureinpicture'); v.webkitSetPresentationMode('picture-in-picture'); } catch (e) { } b.remove(); };
    (document.body || document.documentElement).appendChild(b);
    setTimeout(function () { b.remove(); }, 5000);
  }
  window.__tdPip = function () {
    var v = document.querySelector('video');
    if (!v || !v.webkitSetPresentationMode) return;
    var on = v.webkitPresentationMode === 'picture-in-picture';
    try { v.removeAttribute('disablepictureinpicture'); v.disablePictureInPicture = false; } catch (e) { } // 유튜브가 막아 둔 것
    try { v.webkitSetPresentationMode(on ? 'inline' : 'picture-in-picture'); } catch (e) { try { if (!on && v.requestPictureInPicture) v.requestPictureInPicture(); } catch (x) { } }
    if (!on) setTimeout(function () { if (v.webkitPresentationMode !== 'picture-in-picture') pipAsk(v); }, 700);
  };
  window.addEventListener('message', function (e) {
    var d = e.data; if (!d) return;
    if (d.td === 'pip') window.__tdPip();
    if (d.td === 'out' && window.__tdOut) window.__tdOut();
    if (d.td === 'leave' && window.__tdLeave) window.__tdLeave();
    if (d.td === 'fsown') window.__tdHostFs = 1;
    // 안드로이드 TV 브라우저 모드: TubeDeck TV 조작 막대만 보이게 유튜브가 그리는 제목·로고·'동영상 더보기'·조작 겹침을 숨김 (12-28)
    if (d.td === 'tv' && !window.__tdTv) {
      window.__tdTv = 1;
      var tst = document.createElement('style');
      tst.textContent = '.ytp-chrome-top,.ytp-chrome-bottom,.ytp-gradient-top,.ytp-gradient-bottom,.ytp-watermark,.ytp-pause-overlay,.ytp-ce-element,.ytp-cards-teaser,#player-control-overlay,embedded-player-video-details,.ytmFullscreenRelatedVideosEntryPointViewModelHost,[class*="FullscreenRelatedVideosEntryPoint"],.ytp-large-play-button,.ytp-spinner{display:none!important}';
      (document.head || document.documentElement).appendChild(tst);
    }
    // 오디오 트랙 (여러 언어 더빙): 퍼가기 플레이어 ⚙ 에는 없어서 TubeDeck 줄에서 고름
    if (d.td === 'aud') {
      var p = document.getElementById('movie_player'), A = [], c = null;
      try { A = (p && p.getAvailableAudioTracks && p.getAvailableAudioTracks()) || []; } catch (x) { }
      if (d.op === 'set' && A[d.i]) { try { p.setAudioTrack(A[d.i]); } catch (x) { } }
      try { c = p.getAudioTrack(); } catch (x) { }
      var names = A.map(function (t) { try { return (t.getLanguageInfo && t.getLanguageInfo().name) || String(t.id); } catch (x) { return String(t.id); } });
      var cur = -1; for (var i = 0; i < A.length; i++) if (c && A[i].id === c.id) cur = i;
      try { e.source.postMessage({ tdAud: { list: names, cur: cur } }, '*'); } catch (x) { }
    }
  });
  // 공식 플레이어(퍼가기) 안: 화면 밖을 누르면 ⚙ 메뉴 닫기, 마우스가 나가면 조작 줄 바로 숨기기 (12-26 사용자)
  if (/^\/(embed\/|watch)/.test(location.pathname)) (function () { // 공식 플레이어(퍼가기) + PC 퍼가기 막힌 영상 창(데스크톱 유튜브 화면)
    // 2026 퍼가기 플레이어는 조작 줄이 #player-control-overlay(밖), ⚙ 메뉴는 #bottom-sheet-wrapper 의 아래 시트. 옛 ytp-* 도 같이
    function pl() { return document.querySelector('.html5-video-player'); }
    function vis(e) { return !!(e && e.style.display !== 'none' && e.offsetParent !== null); }
    function sheet() { // 닫힌 뒤에도 요소는 남아 있음 → 보이는 것만
      var w = document.getElementById('bottom-sheet-wrapper'), L = w && w.querySelectorAll('.ytSpecBottomSheetLayoutHost');
      for (var i = 0; L && i < L.length; i++) { var r = L[i].getBoundingClientRect(); if (r.height > 20 && r.bottom > 0 && r.top < innerHeight && getComputedStyle(L[i]).visibility !== 'hidden') return L[i].closest('bottom-sheet-container') || w; }
      return null;
    }
    window.__tdOut = function () {
      var w = sheet();
      if (w) { var c = w.querySelector('.ytWebScrimHiddenButton') || w.querySelector('button.close-button'); if (c) c.click(); return; }
      var p = pl(); if (!p) return;
      var m = p.querySelector('.ytp-settings-menu');
      if (vis(m)) { var b = p.querySelector('.ytp-settings-button'); if (b) b.click(); return; }
      var any = [].some.call(p.querySelectorAll('.ytp-popup'), function (e) { return vis(e) && !e.classList.contains('ytp-unmute'); });
      if (any) try { p.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', keyCode: 27, which: 27, bubbles: true })); } catch (x) { }
    };
    // 시작 스크립트 때는 document.documentElement 가 아직 없을 수 있음 → 나중에 붙임
    var css = 'html.tdOut #player-control-overlay .player-controls-content,html.tdOut .ytp-chrome-bottom,html.tdOut .ytp-chrome-top,html.tdOut .ytp-gradient-bottom,html.tdOut .ytp-gradient-top{opacity:0!important;transition:opacity .15s!important}';
    // ⚙ 메뉴 (12-28 사용자: "두세 개만 보이고 나머지는 더보기로", "가운데에 보이는 것도 안 좋다"):
    // 넓은 플레이어는 오른쪽 아래(진행 막대 위)에, 높이는 플레이어에 맞춰 늘리고 넘치면 스크롤 · '옵션 더보기' 속 항목도 첫 목록에 바로
    css += '@media (min-width:480px){#bottom-sheet-wrapper .ytSpecBottomSheetLayoutHost{left:auto!important;right:12px!important;top:auto!important;bottom:clamp(8px,13vh,84px)!important;margin:0!important;width:min(340px,calc(100vw - 24px))!important;border-radius:12px!important}' +
      '#bottom-sheet-wrapper .ytSpecBottomSheetLayoutContentWrapper{max-height:calc(100vh - clamp(8px,13vh,84px) - 40px)!important}}' +
      '@media (max-width:479px){#bottom-sheet-wrapper .ytSpecBottomSheetLayoutContentWrapper{max-height:calc(100vh - 44px)!important}}' +
      '#bottom-sheet-wrapper .ytSpecBottomSheetLayoutContentWrapper{overflow-y:auto!important;overscroll-behavior:contain;-webkit-overflow-scrolling:touch}';
    css += 'html.tdPre #bottom-sheet-wrapper{opacity:0!important;pointer-events:none!important}';
    (function () {
      // 첫 목록에 넣는 항목은 '옵션 더보기' 속 진짜 항목의 모양(아이콘·스위치)을 기억해 두었다가 그대로 그림 (12-28 사용자: "한 번 더 눌러야 스위치가 보인다")
      // 누르면 안 보이게 '옵션 더보기'로 가서 그 항목을 누르고, 메뉴가 남아 있으면 첫 목록으로 돌아옴 (12-28 사용자: "화질·속도·자막이 없어지고 메뉴가 나와서 불편")
      var MOREOPT = /^(옵션 더보기|More options|추가 옵션)$/i;
      var SKIP = /소스 코드|퍼가기 코드|디버그|문제 해결|embed code|source code|debug|troubleshoot/i;
      var LOOP = /^(연속 재생|Loop)$/i;
      var DEF_KO = ['안정적인 볼륨', '연속 재생', '동영상 URL 복사', '현재 시간에 동영상 URL 복사', '전문 통계'];
      var KEY = 'tdMoreItems2', SVG = 'http://www.w3.org/2000/svg';
      var want = '', back = 0, inMore = 0, busy = 0, tried = 0, R = function () { return document.documentElement; };
      var title = function (it) { var t = it.querySelector('.ytListItemViewModelTitle'); return t ? (t.textContent || '').trim() : ''; };
      var open = function () { // 지금 보이는 ⚙ 메뉴의 항목들
        var w = document.getElementById('bottom-sheet-wrapper'); if (!w) return null;
        var L = w.querySelectorAll('.ytSpecBottomSheetLayoutHost');
        for (var i = 0; i < L.length; i++) { var r = L[i].getBoundingClientRect(); if (r.height > 20 && r.top < innerHeight && getComputedStyle(L[i]).visibility !== 'hidden') return [].slice.call(L[i].querySelectorAll('yt-list-item-view-model')); }
        return null;
      };
      var tap = function (it) { var b = it.querySelector('[role=switch],button,[role=button],[role=menuitem]') || it.querySelector('.ytListItemViewModelLayoutWrapper') || it; try { b.click(); } catch (x) { } };
      // 모양 기억: 요소 나무를 JSON 으로 (innerHTML 은 유튜브 Trusted Types 에 막힘)
      var ser = function (n, d) {
        if (n.nodeType === 3) return n.nodeValue;
        if (n.nodeType !== 1 || d > 14) return null;
        var a = {}; for (var i = 0; i < n.attributes.length; i++) { var at = n.attributes[i]; if (!/^on/i.test(at.name)) a[at.name] = at.value; }
        var c = []; for (var j = 0; j < n.childNodes.length; j++) { var x = ser(n.childNodes[j], d + 1); if (x !== null) c.push(x); }
        return { t: n.tagName.toLowerCase(), s: n.namespaceURI === SVG ? 1 : 0, a: a, c: c };
      };
      var build = function (o) {
        if (typeof o === 'string') return document.createTextNode(o);
        var e = o.s ? document.createElementNS(SVG, o.t) : document.createElement(o.t);
        for (var k in o.a) try { e.setAttribute(k, o.a[k]); } catch (x) { }
        for (var i = 0; i < o.c.length; i++) e.appendChild(build(o.c[i]));
        return e;
      };
      var saved = function () { try { var a = JSON.parse(localStorage.getItem(KEY) || 'null'); if (Array.isArray(a) && a.length) return a; } catch (x) { } return null; };
      var learn = function (items) {
        var out = []; items.forEach(function (it) { var lb = title(it); if (lb && !SKIP.test(lb)) out.push({ l: lb, n: ser(it, 0) }); });
        if (out.length) try { localStorage.setItem(KEY, JSON.stringify(out.slice(0, 12))); } catch (x) { }
      };
      var closeSheet = function () { if (window.__tdOut) return window.__tdOut(); var w = document.getElementById('bottom-sheet-wrapper'), c = w && (w.querySelector('.ytWebScrimHiddenButton') || w.querySelector('button.close-button')); if (c) c.click(); };
      var gear = function () { return document.querySelector('.player-settings-icon,.ytp-settings-button'); };
      var reveal = function () { var r = R(); if (r) r.classList.remove('tdPre'); };
      var guard = 0, safety = function () { clearTimeout(guard); guard = setTimeout(function () { if (back) { back = 0; reveal(); } }, 3000); }; // 안 되면 3초 뒤 그냥 보이게
      var check = function () {
        busy = 0;
        var items = open(); if (!items || !items.length) return;
        var more = null; items.forEach(function (it) { if (MOREOPT.test(title(it)) && !it.classList.contains('tdMoreItem')) more = it; });
        if (more) { // 첫 목록: '옵션 더보기' 앞에 그 속 항목을 바로
          if (back === 2) { back = 0; setTimeout(reveal, 120); }
          if (more.parentNode.querySelector('.tdMoreItem')) return;
          if (!saved() && !tried) { // 처음 한 번: 안 보이게 '옵션 더보기'에 다녀와서 모양을 기억 (아이콘·스위치)
            tried = 1; back = 1; inMore = Date.now(); var r0 = R(); if (r0) r0.classList.add('tdPre');
            safety();
            tap(more); return;
          }
          var have = {}; items.forEach(function (it) { have[title(it)] = 1; });
          var list = saved();
          if (!list) list = items.some(function (it) { return /[가-힣]/.test(title(it)); }) ? DEF_KO.map(function (l) { return { l: l }; }) : [];
          var v = document.querySelector('video');
          list.forEach(function (o) {
            if (have[o.l]) return;
            var n;
            if (o.n) n = build(o.n);
            else { n = more.cloneNode(true); var t = n.querySelector('.ytListItemViewModelTitle'); if (t) t.textContent = o.l; var ic = n.querySelector('.ytListItemViewModelImageContainer'); if (ic) ic.style.visibility = 'hidden'; }
            n.classList.add('tdMoreItem');
            var sw = n.querySelector('[role=switch]');
            if (sw && v && LOOP.test(o.l)) sw.setAttribute('aria-checked', v.loop ? 'true' : 'false');
            if (sw && sw.getAttribute('aria-disabled') === 'true') { more.parentNode.insertBefore(n, more); return; } // 이 플레이어에서 못 쓰는 것: 보이기만
            var go = function (e) {
              e.preventDefault(); e.stopImmediatePropagation(); if (e.type !== 'click') return;
              want = o.l; inMore = Date.now();
              back = 1; var r = R(); if (r) r.classList.add('tdPre'); safety();
              tap(more);
              setTimeout(function () { want = ''; }, 2500);
            };
            ['click', 'pointerup', 'mouseup', 'touchend'].forEach(function (k) { n.addEventListener(k, go, true); });
            more.parentNode.insertBefore(n, more);
          });
          more.addEventListener('click', function () { inMore = Date.now(); }, true);
          return;
        }
        if (Date.now() - inMore > 3000) return;
        // '옵션 더보기' 속 목록: 모양을 기억해 두고(다음부터 첫 목록에), 고른 항목이 있으면 눌러 줌
        learn(items);
        var after = function () { // 안 보이게 다녀온 것이면 첫 목록으로 되돌아감
          if (back !== 1) return;
          if (!open()) { back = 0; reveal(); return; } // 그 항목이 메뉴를 닫았으면(URL 복사·전문 통계) 그대로
          back = 2; closeSheet();
          setTimeout(function () { var g = gear(); if (g) g.click(); else { back = 0; reveal(); } }, 260);
        };
        var lb = want; want = '';
        if (!lb) { setTimeout(after, 60); return; }
        items.forEach(function (it) {
          if (title(it) !== lb) return;
          setTimeout(function () {
            tap(it);
            setTimeout(function () { var now = open(); if (now) learn(now); after(); }, 250); // 바뀐 스위치 모양도 기억
          }, 60);
        });
      };
      var mo = new MutationObserver(function () { if (!busy) { busy = 1; setTimeout(check, 50); } });
      var start = function () { if (!document.documentElement) return false; mo.observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ['aria-checked'] }); return true; };
      if (!start()) document.addEventListener('DOMContentLoaded', start);
    })();
    function addCss() { var r = document.head || document.documentElement; if (!r) return false; var st = document.createElement('style'); st.textContent = css; r.appendChild(st); return true; }
    if (!addCss()) document.addEventListener('DOMContentLoaded', addCss);
    document.addEventListener('mouseout', function (e) { if (!e.relatedTarget) window.__tdLeave(); }, true);
    window.__tdLeave = function () {
      var v = document.querySelector('video'), R = document.documentElement;
      if (!R || !v || v.paused || sheet() || vis(document.querySelector('.ytp-settings-menu')) || document.querySelector('.ytp-contextmenu:not([style*="none"])')) return; // 멈춤·메뉴 열림일 때는 유튜브처럼 그대로
      R.classList.add('tdOut');
    };
    function back() { var R = document.documentElement; if (R && R.classList.contains('tdOut')) R.classList.remove('tdOut'); }
    document.addEventListener('mousemove', back, true);
    document.addEventListener('pointerdown', back, true);
    window.addEventListener('blur', function () { window.__tdOut(); });
    // PC: 플레이어 안 ⛶·두 번 클릭은 TubeDeck 영상 칸 전체 화면으로 (플레이어만 따로 전체 화면이 되면 끄기·크기가 꼬였음)
    var FSB = '.ytp-fullscreen-button,.ytwPlayerBottomControlsFullscreenButtonWrapper';
    function toHost(e) { e.preventDefault(); e.stopImmediatePropagation(); try { parent.postMessage({ tdFs: 1 }, '*'); } catch (x) { } }
    document.addEventListener('click', function (e) { if (window.__tdHostFs && e.target.closest && e.target.closest(FSB)) toHost(e); }, true);
    // 추천 영상(끝 화면·'동영상 더보기' 목록의 링크)을 누르면 TubeDeck 이 열도록 (새 창·이 칸 안 이동 대신), '동영상 더보기' 단추는 TubeDeck 의 목록으로
    var MORE = '.ytmFullscreenRelatedVideosEntryPointViewModelButton,[class*="FullscreenRelatedVideosEntryPoint"]';
    var vidOf = function (a) { var m = String(a && a.href || '').match(/[?&]v=([\w-]{11})|youtu\.be\/([\w-]{11})|\/shorts\/([\w-]{11})/); return m ? (m[1] || m[2] || m[3]) : ''; };
    // '동영상 더보기' 목록 그대로 (TubeDeck 이 플레이어 위에 같은 목록을 그려 줌)
    var recs = function () {
      var out = [], seen = {};
      [].forEach.call(document.querySelectorAll('.ytFullscreenVideoRecommendationsRecommendation, ytm-endscreen-video-renderer'), function (r) {
        var a = r.querySelector('a[href]'), id = vidOf(a); if (!id || seen[id]) return; seen[id] = 1;
        var tx = function (s) { var e = r.querySelector(s); return e ? (e.innerText || e.textContent || '').trim() : ''; };
        var img = r.querySelector('img');
        out.push({ id: id, title: tx('.media-item-headline') || tx('h3') || tx('[class*="headline"]') || tx('[class*="Title"]'), ch: tx('.media-item-byline') || tx('[class*="byline"]'), dur: tx('.ytBadgeShapeText'), thumb: img && img.src || '' });
      });
      return out.length ? out : 1;
    };
    var grab = function (e) {
      var t = e.target; if (!t || !t.closest) return;
      if (t.closest(MORE)) { e.preventDefault(); e.stopImmediatePropagation(); if (e.type === 'click') try { parent.postMessage({ tdMore: recs() }, '*'); } catch (x) { } return; }
      var a = t.closest('a[href]'), id = vidOf(a);
      if (id && !t.closest('.ytp-title, .ytwPlayerTopControlsTitleWrapper, embedded-player-video-details')) { e.preventDefault(); e.stopImmediatePropagation(); if (e.type === 'click') try { parent.postMessage({ tdOpen: id }, '*'); } catch (x) { } }
    };
    ['click', 'pointerup', 'mouseup', 'touchend'].forEach(function (n) { document.addEventListener(n, grab, true); });
    document.addEventListener('dblclick', function (e) { if (window.__tdHostFs && e.target.closest && !e.target.closest('button,[role=button],yt-progress-bar,#bottom-sheet-wrapper')) toHost(e); }, true);
  })();
  // 재생 중 마우스를 2.5초 안 움직이면 영상 위 포인터 숨기기 (공식 플레이어·유튜브 화면, 전체 화면이든 작은 화면이든 — 12-26 사용자)
  if (/^\/(embed|watch)/.test(location.pathname)) (function () {
    var t = 0, css = 0;
    function addCss() { if (css) return; var r = document.head || document.documentElement; if (!r) return; css = 1; var st = document.createElement('style'); st.textContent = 'html.tdNoCur,html.tdNoCur *,html.tdNoCur #__ywui,html.tdNoCur #__ywui *{cursor:none!important}'; r.appendChild(st); }
    function hide() { var v = document.querySelector('video'), R = document.documentElement; if (!R || !v || v.paused || v.ended) return; addCss(); R.classList.add('tdNoCur'); }
    function wake() { var R = document.documentElement; if (R && R.classList.contains('tdNoCur')) R.classList.remove('tdNoCur'); clearTimeout(t); t = setTimeout(hide, 2500); }
    ['mousemove', 'pointerdown', 'wheel', 'keydown'].forEach(function (n) { document.addEventListener(n, wake, true); });
  })();
  // 그래도 광고가 나오면: 소리를 끄고 끝으로 넘기고 [건너뛰기]. 광고가 끝나면 소리를 되돌림
  setInterval(function () {
    var p = document.querySelector('.html5-video-player'); if (!p) return;
    var v = p.querySelector('video');
    if (p.classList.contains('ad-showing')) {
      if (v) { if (!p.__tdMuted && !v.muted) { p.__tdMuted = 1; v.muted = true; } if (isFinite(v.duration) && v.duration > 0) v.currentTime = v.duration; }
      var b = document.querySelector('.ytp-ad-skip-button, .ytp-skip-ad-button, .ytp-ad-skip-button-modern');
      if (b) b.click();
    } else if (p.__tdMuted && v) { p.__tdMuted = 0; v.muted = false; }
  }, 300);
})();
