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
      '#bottom-sheet-wrapper .ytSpecBottomSheetLayoutContentWrapper{overflow-y:auto!important;overscroll-behavior:contain;-webkit-overflow-scrolling:touch}' +
      '.tdMoreItem .ytListItemViewModelImageContainer{visibility:hidden}';
    (function () {
      var MOREOPT = /^(옵션 더보기|More options|추가 옵션)$/i;
      var SKIP = /소스 코드|퍼가기 코드|디버그|문제 해결|embed code|source code|debug|troubleshoot/i;
      var DEF_KO = ['안정적인 볼륨', '연속 재생', '동영상 URL 복사', '현재 시간에 동영상 URL 복사', '전문 통계'];
      var KEY = 'tdMoreItems', want = '', inMore = 0, busy = 0;
      var title = function (it) { var t = it.querySelector('.ytListItemViewModelTitle'); return t ? (t.textContent || '').trim() : ''; };
      var open = function () { // 지금 보이는 ⚙ 메뉴의 항목들
        var w = document.getElementById('bottom-sheet-wrapper'); if (!w) return null;
        var L = w.querySelectorAll('.ytSpecBottomSheetLayoutHost');
        for (var i = 0; i < L.length; i++) { var r = L[i].getBoundingClientRect(); if (r.height > 20 && r.top < innerHeight && getComputedStyle(L[i]).visibility !== 'hidden') return [].slice.call(L[i].querySelectorAll('yt-list-item-view-model')); }
        return null;
      };
      var tap = function (it) { var b = it.querySelector('button,[role=button],[role=switch],[role=menuitem]') || it.querySelector('.ytListItemViewModelLayoutWrapper') || it; try { b.click(); } catch (x) { } };
      var learned = function (items) {
        try { var a = JSON.parse(localStorage.getItem(KEY) || 'null'); if (Array.isArray(a) && a.length) return a; } catch (x) { }
        return items.some(function (it) { return /[가-힣]/.test(title(it)); }) ? DEF_KO : [];
      };
      var check = function () {
        busy = 0;
        var items = open(); if (!items || !items.length) return;
        var more = null; items.forEach(function (it) { if (MOREOPT.test(title(it)) && !it.classList.contains('tdMoreItem')) more = it; });
        if (more) { // 첫 목록: '옵션 더보기' 앞에 그 속 항목을 바로 누를 수 있게
          if (more.parentNode.querySelector('.tdMoreItem')) return;
          var have = {}; items.forEach(function (it) { have[title(it)] = 1; });
          learned(items).forEach(function (lb) {
            if (have[lb]) return;
            var n = more.cloneNode(true); n.classList.add('tdMoreItem');
            var t = n.querySelector('.ytListItemViewModelTitle'); if (t) t.textContent = lb;
            var go = function (e) { e.preventDefault(); e.stopImmediatePropagation(); if (e.type !== 'click') return; want = lb; inMore = Date.now(); tap(more); setTimeout(function () { want = ''; }, 2500); };
            ['click', 'pointerup', 'mouseup', 'touchend'].forEach(function (k) { n.addEventListener(k, go, true); });
            more.parentNode.insertBefore(n, more);
          });
          more.addEventListener('click', function () { inMore = Date.now(); }, true);
          return;
        }
        if (Date.now() - inMore > 3000) return;
        // '옵션 더보기' 속 목록: 항목 이름을 기억해 두고(다음부터 첫 목록에), 고른 항목이 있으면 눌러 줌
        var names = items.map(title).filter(function (x) { return x && !SKIP.test(x); });
        if (names.length) try { localStorage.setItem(KEY, JSON.stringify(names.slice(0, 12))); } catch (x) { }
        if (want) { var lb = want; want = ''; items.forEach(function (it) { if (title(it) === lb) setTimeout(function () { tap(it); }, 60); }); }
      };
      var mo = new MutationObserver(function () { if (!busy) { busy = 1; setTimeout(check, 50); } });
      var start = function () { if (!document.documentElement) return false; mo.observe(document.documentElement, { childList: true, subtree: true }); return true; };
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
