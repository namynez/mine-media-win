// 퍼가기 막힌 영상의 유튜브 화면(폰: m.youtube.com · PC 창: www.youtube.com) 위 조작 — 안드로이드 앱·PC 창이 넣음 (아이폰은 YouTubeView.swift 의 pageJS 와 같음 — 고치면 같이)
// 앱에 알리는 길: webkit.messageHandlers.yw (안드로이드는 앱이 같은 이름으로 이어 줌)
(function () {
  if (window.__yw) return;
  // 유튜브 화면은 Trusted Types 를 요구해 innerHTML 에 글을 그대로 넣으면 막힘(크롬 계열: PC 창·안드로이드) → 이 조작 전용 정책으로 (12-26: 조작이 안 생겨 재생·상태 알림이 멈추던 것)
  var TT = null;
  try { if (window.trustedTypes && trustedTypes.createPolicy) TT = trustedTypes.createPolicy('tdyw', { createHTML: function (x) { return x; } }); } catch (e) { }
  function H(x) { return TT ? TT.createHTML(x) : x; }
  // 안드로이드 앱 화면(TDYw 가 있음): 무엇이 멈추게 했는지 logcat 에 남김 (태그 TDYw, 12-28 '재생하려다 멈춤' 찾기)
  var DBG = !!window.TDYw, t0 = Date.now();
  function D(m) { if (DBG) try { console.log('[TDYW] ' + ((Date.now() - t0) / 1000).toFixed(1) + 's ' + m); } catch (e) { } }
  if (DBG) {
    var who = function () { try { return String(new Error().stack || '').split('\n').slice(2, 6).map(function (l) { return l.replace(/^\s*at\s*/, '').replace(/https?:\/\/[^\s)]*\/([^\/\s)]+)/g, '$1').slice(0, 70); }).join(' < '); } catch (e) { return ''; } };
    var P = HTMLMediaElement.prototype, op = P.pause, opl = P.play;
    P.pause = function () { D('video.pause() ← ' + who()); return op.apply(this, arguments); };
    P.play = function () { D('video.play() ← ' + who()); return opl.apply(this, arguments); };
    ['play', 'playing', 'pause', 'waiting', 'stalled', 'ended', 'emptied', 'abort', 'suspend'].forEach(function (n) {
      document.addEventListener(n, function (e) { if (e.target && e.target.tagName === 'VIDEO') D('ev ' + n + ' t=' + (+e.target.currentTime).toFixed(1) + ' rs=' + e.target.readyState + ' vis=' + document.visibilityState + ' focus=' + document.hasFocus()); }, true);
    });
    document.addEventListener('error', function (e) { var v = e.target; if (v && v.tagName === 'VIDEO') D('ev error code=' + (v.error && v.error.code) + ' ' + (v.error && v.error.message || '')); }, true);
    document.addEventListener('visibilitychange', function () { D('visibility ' + document.visibilityState); });
    window.addEventListener('blur', function () { D('window blur'); }); window.addEventListener('focus', function () { D('window focus'); });
    setInterval(function () { var e = document.querySelector('.ytp-error, .player-error-message, ytm-player-error-message-renderer, .ytp-error-content'); if (e && e.offsetParent && e.innerText) { var k = e.innerText.slice(0, 120); if (k !== D.err) { D.err = k; D('player error: ' + k.replace(/\n/g, ' / ')); } } }, 1000);
    D('start ' + location.href.slice(0, 80));
  }
  // 유튜브 화면이 스스로 전체 화면을 켜지 못하게 (폰을 돌리면 자동으로 켬) — 전체보기는 TubeDeck 이 앱을 돌려서
  try {
    var noFs = function () { return Promise.resolve(); };
    Element.prototype.requestFullscreen = noFs; Element.prototype.webkitRequestFullscreen = function () { }; Element.prototype.webkitRequestFullScreen = function () { };
    HTMLVideoElement.prototype.webkitEnterFullscreen = function () { }; HTMLVideoElement.prototype.webkitEnterFullScreen = function () { };
    Object.defineProperty(Document.prototype, 'fullscreenEnabled', { get: function () { return false; } });
    Object.defineProperty(Document.prototype, 'webkitFullscreenEnabled', { get: function () { return false; } });
  } catch (e) { }
  var post = function (o) { try { webkit.messageHandlers.yw.postMessage(o); } catch (e) { } };
  var startId = (location.search.match(/[?&]v=([\w-]{11})/) || [])[1] || '';
  // PC 창(데스크톱 www.youtube.com, 마우스): 유튜브 플레이어의 조작을 그대로 씀 — 브라우저와 같은 ⚙ 항목(안정적인 볼륨·음성 품질 개선·오디오 트랙·자막·취침 타이머·속도·화질)·챕터·볼륨 막대·오른쪽 클릭 메뉴·키
  // (12-26 사용자: "일반 브라우저에서는 다양한 항목이 보이는데 여긴 왜 안 보이나" — 폰 터치용으로 만든 우리 조작을 PC 에도 씌워서 대부분 가려졌었음)
  // 빼는 것: 영화관 모드·소형 플레이어(창 안에서 뜻 없음), 자동재생(다음 영상은 TubeDeck 이 고름), 끝 화면 추천(누르면 다른 영상으로 넘어감). ⛶ 는 TubeDeck 전체보기로.
  // 안드로이드 Firefox 엔진 판도 데스크톱 www.youtube.com 화면이지만 터치라 우리 조작(__ywTouch, 확장의 gate.js 가 켬)
  var NATIVE = location.hostname === 'www.youtube.com' && !window.__ywTouch;
  // ---- 영상만 꽉 차게, 유튜브 화면의 조작·안내(소리 켜기 등)는 모두 숨김 ----
  var css = 'html,body{background:#000!important;overflow:hidden!important}'
    + '#player-container-id,.player-container,ytm-player,#player{position:fixed!important;top:0!important;left:0!important;right:0!important;bottom:0!important;width:100vw!important;height:100vh!important;max-height:none!important;min-height:0!important;margin:0!important;padding:0!important;transform:none!important;z-index:2147483646!important;background:#000!important}'
    + '#movie_player,.html5-video-player,.html5-video-container{width:100%!important;height:100%!important}'
    // PC 창은 데스크톱 www.youtube.com (12-26: 모바일 화면은 PC 크롬 엔진에서 0.3초 뒤 스스로 멈춤) — 플레이어만 꽉, 나머지 숨김
    + 'ytd-app #movie_player{position:fixed!important;top:0!important;left:0!important;width:100vw!important;height:100vh!important;z-index:2147483646!important;background:#000!important}'
    + '#masthead-container,ytd-masthead,tp-yt-app-drawer,ytd-mini-guide-renderer,#secondary,#below,ytd-watch-metadata,#comments,tp-yt-iron-overlay-backdrop,ytd-consent-bump-v2-lightbox,.ytp-paid-content-overlay,.ytp-ce-element,.ytp-cards-teaser,.ytp-iv-player-content,.ytp-show-cards-title{display:none!important}'
    + (NATIVE ? '.ytp-size-button,.ytp-miniplayer-button,.ytp-remote-button,.ytp-autonav-toggle-button-container,.ytp-autonav-toggle,.ytp-endscreen-content,.ytp-autonav-endscreen,.ytp-autonav-endscreen-countdown-overlay,.ytp-upnext,.ytp-pause-overlay,.ytp-ce-element,ytd-popup-container ytd-unified-share-panel-renderer{display:none!important}'
      : 'ytd-popup-container,.ytp-title,.ytp-chrome-controls,.ytp-tooltip,.ytp-bezel,.ytp-spinner-message{display:none!important}')
    + '#movie_player video,.html5-main-video{width:100%!important;height:100%!important;left:0!important;top:0!important;object-fit:contain!important}'
    + (NATIVE ? '' : 'ytm-mobile-topbar-renderer,.mobile-topbar-header,ytm-pivot-bar-renderer,ytm-single-column-watch-next-results-renderer,.watch-below-the-player,ytm-engagement-panel-section-list-renderer,ytm-upsell-dialog-renderer,.upsell-dialog-lightbox,ytm-consent-bump-v2-renderer{display:none!important}'
    + '.player-controls-container,.player-controls-content,.player-controls-background,.player-controls-top,.player-controls-middle,.player-controls-bottom,ytm-custom-control,.ytm-autonav-bar,.ytp-chrome-bottom,.ytp-chrome-top,.ytp-gradient-bottom,.ytp-gradient-top,.ytp-large-play-button,.ytp-pause-overlay,.ytp-ce-element,.ytp-endscreen-content,.ytp-cued-thumbnail-overlay,.ytp-autonav-endscreen,.ytp-autonav-endscreen-countdown-overlay,.ytm-autonav-endscreen,ytm-autonav-endscreen-renderer,.ytp-upnext,.ytmClippableProgressBar,.ytProgressBarLineHost,.fullscreen-icon,.ytp-fullscreen-button,[class*="unmute"],[class*="Unmute"],[class*="muted-autoplay"],[class*="MutedAutoplay"]{display:none!important}');
  function addCss() {
    if (document.getElementById('__ywcss')) return;
    var r = document.head || document.documentElement; if (!r) return; // 시작 스크립트 때는 아직 없을 수 있음 → 0.25초마다 다시 (아래 setInterval)
    var st = document.createElement('style'); st.id = '__ywcss'; st.textContent = css;
    r.appendChild(st);
  }
  addCss();
  document.addEventListener('DOMContentLoaded', addCss);

  // ---- 유튜브 플레이어 자체 기능으로 조작 (영상 요소만 건드리면 플레이어가 되돌림: 음소거·멈춤) ----
  function mp() { return document.getElementById('movie_player'); }
  function vid() { return document.querySelector('#movie_player video, video'); }
  function fn(n) { var p = mp(); return p && typeof p[n] === 'function' ? p : null; }
  function state() { var p = fn('getPlayerState'); return p ? p.getPlayerState() : null; } // -1 시작 전 · 0 끝 · 1 재생 · 2 멈춤 · 3 받는 중 · 5 준비
  function paused() { var s = state(); if (s != null) return !(s === 1 || s === 3); var v = vid(); return v ? v.paused : true; }
  function ended() { var s = state(); if (s != null) return s === 0; var v = vid(); return v ? v.ended : false; }
  function cur() { var p = fn('getCurrentTime'); if (p) return p.getCurrentTime() || 0; var v = vid(); return v ? v.currentTime : 0; }
  function dur() { var p = fn('getDuration'), d = p ? p.getDuration() : 0; if (!d) { var v = vid(); d = v && isFinite(v.duration) ? v.duration : 0; } return d || 0; }
  function muted() { var p = fn('isMuted'); if (p) return p.isMuted(); var v = vid(); return v ? v.muted : false; }
  function setMuted(m) {
    var p = fn(m ? 'mute' : 'unMute'); if (p) { if (m) p.mute(); else { p.unMute(); if (p.setVolume) p.setVolume(100); } }
    var v = vid(); if (v) v.muted = m;
  }
  var wantPlayUntil = 0;
  function tryPlay() {
    var p = fn('playVideo'); if (p) p.playVideo();
    var v = vid(); if (v && v.paused) { var r = v.play(); if (r && r.catch) r.catch(function () { }); }
  }
  function doPlay() { wantPlayUntil = Date.now() + 6000; tryPlay(); } // 바로 안 붙으면 6초 동안 다시
  function doPause() { wantPlayUntil = 0; var p = fn('pauseVideo'); if (p) p.pauseVideo(); var v = vid(); if (v && !v.paused) v.pause(); }
  function doSeek(t) { t = Math.max(0, Math.min(dur() ? dur() - 0.3 : t, t)); var p = fn('seekTo'); if (p) p.seekTo(t, true); else { var v = vid(); if (v) v.currentTime = t; } }
  function getRate() { var p = fn('getPlaybackRate'); if (p) return p.getPlaybackRate() || 1; var v = vid(); return v ? v.playbackRate : 1; }
  function setRate(r) { var p = fn('setPlaybackRate'); if (p) p.setPlaybackRate(r); var v = vid(); if (v) v.playbackRate = r; }
  function adNow() { var p = document.querySelector('.html5-video-player'); return !!(p && p.classList.contains('ad-showing')); }

  // ---- 화면 위 조작 (TubeDeck 모드와 같은 모양·동작) ----
  var I = {
    play: '<svg viewBox="0 0 24 24"><path d="M8 5v14l11-7z"/></svg>',
    pause: '<svg viewBox="0 0 24 24"><path d="M6 19h4V5H6v14zm8-14v14h4V5h-4z"/></svg>',
    back: '<svg viewBox="0 0 24 24"><path d="M11.99 5V1l-5 5 5 5V7c3.31 0 6 2.69 6 6s-2.69 6-6 6-6-2.69-6-6h-2c0 4.42 3.58 8 8 8s8-3.58 8-8-3.58-8-8-8z"/><text x="12" y="16" font-size="6.5" text-anchor="middle" fill="white" font-family="-apple-system">10</text></svg>',
    fwd: '<svg viewBox="0 0 24 24"><path d="M12.01 5V1l5 5-5 5V7c-3.31 0-6 2.69-6 6s2.69 6 6 6 6-2.69 6-6h2c0 4.42-3.58 8-8 8s-8-3.58-8-8 3.58-8 8-8z"/><text x="12" y="16" font-size="6.5" text-anchor="middle" fill="white" font-family="-apple-system">10</text></svg>',
    pip: '<svg viewBox="0 0 24 24"><path d="M19 7h-8v6h8V7zm2-4H3c-1.1 0-2 .9-2 2v14c0 1.1.9 1.98 2 1.98h18c1.1 0 2-.88 2-1.98V5c0-1.1-.9-2-2-2zm0 16.01H3V4.98h18v14.03z"/></svg>',
    snd: '<svg viewBox="0 0 24 24"><path d="M3 9v6h4l5 5V4L7 9H3zm13.5 3c0-1.77-1.02-3.29-2.5-4.03v8.05c1.48-.73 2.5-2.25 2.5-4.02zM14 3.23v2.06c2.89.86 5 3.54 5 6.71s-2.11 5.85-5 6.71v2.06c4.01-.91 7-4.49 7-8.77s-2.99-7.86-7-8.77z"/></svg>',
    mute: '<svg viewBox="0 0 24 24"><path d="M16.5 12c0-1.77-1.02-3.29-2.5-4.03v2.21l2.45 2.45c.03-.2.05-.41.05-.63zm2.5 0c0 .94-.2 1.82-.54 2.64l1.51 1.51C20.63 14.91 21 13.5 21 12c0-4.28-2.99-7.86-7-8.77v2.06c2.89.86 5 3.54 5 6.71zM4.27 3 3 4.27 7.73 9H3v6h4l5 5v-6.73l4.25 4.25c-.67.52-1.42.93-2.25 1.18v2.06c1.38-.31 2.63-.95 3.69-1.81L19.73 21 21 19.73l-9-9L4.27 3zM12 4 9.91 6.09 12 8.18V4z"/></svg>',
    gear: '<svg viewBox="0 0 24 24"><path d="M19.14 12.94c.04-.3.06-.61.06-.94 0-.32-.02-.64-.07-.94l2.03-1.58a.49.49 0 0 0 .12-.61l-1.92-3.32a.488.488 0 0 0-.59-.22l-2.39.96c-.5-.38-1.03-.7-1.62-.94l-.36-2.54a.484.484 0 0 0-.48-.41h-3.84c-.24 0-.43.17-.47.41l-.36 2.54c-.59.24-1.13.57-1.62.94l-2.39-.96c-.22-.08-.47 0-.59.22L2.74 8.87c-.12.21-.08.47.12.61l2.03 1.58c-.05.3-.09.63-.09.94s.02.64.07.94l-2.03 1.58a.49.49 0 0 0-.12.61l1.92 3.32c.12.22.37.29.59.22l2.39-.96c.5.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54c.59-.24 1.13-.56 1.62-.94l2.39.96c.22.08.47 0 .59-.22l1.92-3.32c.12-.22.07-.47-.12-.61l-2.01-1.58zM12 15.6c-1.98 0-3.6-1.62-3.6-3.6s1.62-3.6 3.6-3.6 3.6 1.62 3.6 3.6-1.62 3.6-3.6 3.6z"/></svg>',
    x: '<svg viewBox="0 0 24 24"><path d="M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z"/></svg>',
    rot: '<svg viewBox="0 0 24 24"><path d="M16.48 2.52c3.27 1.55 5.61 4.72 5.97 8.48h1.5C23.44 4.84 18.29 0 12 0l-.66.03 3.81 3.81 1.33-1.32zM7.52 21.48C4.25 19.94 1.91 16.76 1.55 13H.05C.56 19.16 5.71 24 12 24l.66-.03-3.81-3.81-1.33 1.32zM10.23 1.75 1.75 10.23c-.59.59-.59 1.54 0 2.12l9.9 9.9c.59.59 1.54.59 2.12 0l8.48-8.48c.59-.59.59-1.54 0-2.12l-9.9-9.9c-.59-.58-1.53-.58-2.12 0z"/></svg>'
  };
  var ucss = '#__ywui{position:fixed;inset:0;z-index:2147483647;font:13px -apple-system,sans-serif;color:#fff;-webkit-user-select:none;user-select:none;-webkit-touch-callout:none;-webkit-tap-highlight-color:transparent;touch-action:none;cursor:pointer}'
    + '#__ywui .k{position:absolute;inset:0;opacity:0;transition:opacity .2s;background:linear-gradient(rgba(0,0,0,.4),rgba(0,0,0,0) 28%,rgba(0,0,0,0) 62%,rgba(0,0,0,.6))}'
    + '#__ywui.on .k{opacity:1}'
    + '#__ywui button{border:0;background:transparent;padding:0;display:flex;align-items:center;justify-content:center;color:#fff}'
    + '#__ywui svg{fill:#fff;width:24px;height:24px;filter:drop-shadow(0 1px 2px rgba(0,0,0,.6));pointer-events:none}'
    + '#__ywui .mid{position:absolute;left:0;right:0;top:50%;transform:translateY(-50%);display:flex;justify-content:center;align-items:center;gap:44px}'
    + '#__ywui .mid button{width:52px;height:52px;border-radius:50%;background:rgba(0,0,0,.35)}#__ywui .mid svg{width:30px;height:30px}'
    + '#__ywui .mid .pp{width:68px;height:68px}#__ywui .mid .pp svg{width:42px;height:42px}'
    + '#__ywui .bot{position:absolute;left:0;right:0;bottom:0;padding:0 8px 8px 4px;display:flex;align-items:center;gap:6px}'
    + '#__ywui .tm{white-space:nowrap;font-variant-numeric:tabular-nums;font-size:12px;text-shadow:0 1px 2px #000;min-width:86px}'
    + '#__ywui .sp{flex:1}#__ywui .bot button{width:40px;height:40px}'
    + '#__ywui .rail{position:absolute;left:14px;right:14px;bottom:50px;height:28px;display:flex;align-items:center}'
    + '#__ywui .rail i{position:relative;display:block;width:100%;height:3px;border-radius:2px;background:rgba(255,255,255,.3);pointer-events:none}'
    + '#__ywui .rail b{position:absolute;left:0;top:0;bottom:0;background:#ff3d3d;border-radius:2px}'
    + '#__ywui .rail u{position:absolute;top:50%;width:13px;height:13px;margin:-6.5px 0 0 -6.5px;border-radius:50%;background:#ff3d3d}'
    + '#__ywui .top{position:absolute;top:max(8px,env(safe-area-inset-top));right:8px;display:flex;gap:6px}#__ywui .top button{width:40px;height:40px;border-radius:50%;background:rgba(0,0,0,.35)}'
    + '#__ywui:not(.full) .top{display:none}'
    + '#__ywui .fb{position:absolute;top:50%;transform:translate(-50%,-50%);padding:10px 16px;border-radius:22px;background:rgba(0,0,0,.55);font-size:15px;font-weight:600;opacity:0;transition:opacity .25s;pointer-events:none;white-space:nowrap}'
    + '#__ywui .fb.on{opacity:1}'
    + '#__ywui .menu{position:absolute;right:8px;bottom:52px;min-width:190px;max-height:calc(100% - 64px);overflow:auto;background:rgba(28,28,30,.96);border-radius:12px;padding:6px 0;display:none;font-size:14px}'
    + '#__ywui .menu.on{display:block}#__ywui .menu div{padding:10px 16px;display:flex;justify-content:space-between;gap:16px}#__ywui .menu div.h{opacity:.6;font-size:12px;padding:8px 16px 4px}#__ywui .menu div.sel{color:#ff6b6b;font-weight:600}';
  var ui = null, hideT = 0, tapT = 0, fbT = 0, lastTap = null, touch = null, drag = null, held = null, userMuted = false;
  function fmt(t) { t = Math.max(0, Math.floor(t || 0)); var h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = t % 60; return (h ? h + ':' + (m < 10 ? '0' : '') : '') + m + ':' + (s < 10 ? '0' : '') + s; }
  function q(sel) { return ui.querySelector(sel); }
  function menuOpen() { return ui && ui.querySelector('.menu.on'); }
  function show(keep) {
    if (!ui) return; ui.classList.add('on'); clearTimeout(hideT);
    if (!keep) hideT = setTimeout(function () { if (!drag && !menuOpen() && !paused()) ui.classList.remove('on'); }, 3000);
  }
  function hide() { if (ui && !paused()) { ui.classList.remove('on'); var m = menuOpen(); if (m) m.classList.remove('on'); } }
  function fb(text, side) { // 가운데·왼쪽·오른쪽에 잠깐 (−10초 · +10초 · 2배속)
    var f = q('.fb'); f.textContent = text; f.style.left = side === 'l' ? '22%' : side === 'r' ? '78%' : '50%';
    f.classList.add('on'); clearTimeout(fbT); fbT = setTimeout(function () { f.classList.remove('on'); }, 700);
  }
  function mkUi() {
    if (NATIVE) return;
    if (ui) { if (!ui.isConnected) document.documentElement.appendChild(ui); return; }
    if (!document.documentElement) return;
    var st = document.createElement('style'); st.textContent = ucss; document.documentElement.appendChild(st);
    ui = document.createElement('div'); ui.id = '__ywui';
    ui.innerHTML = H('<div class="k"><div class="top"><button data-a="x">' + I.x + '</button></div>'
      + '<div class="mid"><button data-a="b10">' + I.back + '</button><button data-a="pp" class="pp">' + I.play + '</button><button data-a="f10">' + I.fwd + '</button></div>'
      + '<div class="rail" data-a="rail"><i><b></b><u></u></i></div>'
      + '<div class="bot"><button data-a="snd" class="snd">' + I.snd + '</button><span class="tm">0:00 / 0:00</span><span class="sp"></span><button data-a="gear">' + I.gear + '</button></div>'
      + '<div class="menu"></div></div><div class="fb"></div>');
    document.documentElement.appendChild(ui);
    show(true);
  }
  var QN = { highres: '4K+', hd2160: '2160p', hd1440: '1440p', hd1080: '1080p', hd720: '720p', large: '480p', medium: '360p', small: '240p', tiny: '144p', auto: '자동' };
  // 오디오 트랙 (여러 언어 더빙 영상): 유튜브 플레이어 기능
  function audTracks() { var p = mp(); try { return (p && p.getAvailableAudioTracks && p.getAvailableAudioTracks()) || []; } catch (e) { return []; } }
  function audName(t) { try { return (t.getLanguageInfo && t.getLanguageInfo().name) || String(t.id || ''); } catch (e) { return ''; } }
  function audCur(A) { var p = mp(), c = null; try { c = p.getAudioTrack(); } catch (e) { } if (!c) return -1; for (var i = 0; i < A.length; i++) if (A[i].id === c.id) return i; return -1; }
  function esc(x) { return String(x).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
  function openMenu(page) {
    var p = mp(), h = '';
    if (page === 'speed') {
      h += '<div class="h">재생 속도</div>';
      [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2].forEach(function (r) { h += '<div data-r="' + r + '" class="' + (getRate() === r ? 'sel' : '') + '">' + (r === 1 ? '보통' : r + 'x') + '</div>'; });
    } else if (page === 'q') {
      var L = []; try { L = p.getAvailableQualityLevels() || []; } catch (e) { }
      var c = ''; try { c = p.getPlaybackQuality(); } catch (e) { }
      h += '<div class="h">화질</div>';
      if (!L.length) h += '<div>이 영상은 화질을 고를 수 없어요</div>';
      L.forEach(function (x) { h += '<div data-q="' + x + '" class="' + (x === c ? 'sel' : '') + '">' + (QN[x] || x) + '</div>'; });
    } else if (page === 'aud') {
      var A = audTracks(), ci = audCur(A);
      h += '<div class="h">오디오 트랙</div>';
      A.forEach(function (t, i) { h += '<div data-au="' + i + '" class="' + (i === ci ? 'sel' : '') + '">' + esc(audName(t)) + '</div>'; });
    } else {
      var c2 = ''; try { c2 = p.getPlaybackQuality(); } catch (e) { }
      h += '<div data-p="speed">재생 속도<span>' + (getRate() !== 1 ? getRate() + 'x' : '보통') + '</span></div>';
      h += '<div data-p="q">화질<span>' + (QN[c2] || c2 || '자동') + '</span></div>';
      h += '<div data-c="1">자막<span>켜기/끄기</span></div>';
      var A2 = audTracks(); if (A2.length > 1) h += '<div data-p="aud">오디오 트랙<span>' + esc(audName(A2[audCur(A2)]) || '') + '</span></div>';
    }
    var m = q('.menu'); m.innerHTML = H(h); m.classList.add('on'); show(true);
  }
  function menuPick(d) {
    var p = mp();
    if (d.dataset.p) return openMenu(d.dataset.p);
    if (d.dataset.r) setRate(+d.dataset.r);
    if (d.dataset.q && p) { try { p.setPlaybackQualityRange(d.dataset.q, d.dataset.q); } catch (x) { } try { p.setPlaybackQuality(d.dataset.q); } catch (x) { } }
    if (d.dataset.au && p) { var A = audTracks(), t = A[+d.dataset.au]; if (t) try { p.setAudioTrack(t); } catch (x) { } }
    if (d.dataset.c && p) { try { if (p.toggleSubtitles) p.toggleSubtitles(); else p.loadModule('captions'); } catch (x) { } }
    if (d.dataset.r || d.dataset.q || d.dataset.c || d.dataset.au) { q('.menu').classList.remove('on'); show(); }
  }
  function act(a) {
    if (a === 'pp') { if (paused()) { if (ended() || endSent) doSeek(0); endSent = false; doPlay(); } else doPause(); } // 끝난 뒤 재생 = 같은 영상 처음부터
    else if (a === 'b10') { doSeek(cur() - 10); fb('−10초', 'l'); }
    else if (a === 'f10') { doSeek(cur() + 10); fb('+10초', 'r'); }
    else if (a === 'snd') { var m = !muted(); setMuted(m); userMuted = m; }
    else if (a === 'gear') { if (menuOpen()) q('.menu').classList.remove('on'); else openMenu(''); }
    else if (a === 'pip') { if (window.__tdPip) window.__tdPip(); }
    else if (a === 'rot') post({ cmd: 'rot' });
    else if (a === 'x') post({ cmd: 'x' });
    paint(); if (a !== 'gear') show();
  }
  function railAt(x) { var r = q('.rail').getBoundingClientRect(); return Math.max(0, Math.min(1, (x - r.left) / r.width)); }

  // 터치는 유튜브 페이지보다 먼저 여기서 모두 받음 (유튜브 플레이어가 화면 전체의 터치를 막아 단추가 안 눌리던 것)
  function mine(e) { return ui && e.target && ui.contains(e.target); }
  function stop(e) { e.stopImmediatePropagation(); if (e.cancelable && e.type !== 'touchstart') e.preventDefault(); }
  window.addEventListener('touchstart', function (e) {
    if (!mine(e)) return; stop(e);
    var t = e.touches[0], el = e.target.closest('[data-a], .menu div');
    var mn = e.target.closest('.menu'); // 메뉴 안: 손가락으로 위아래 밀어 넘김 (12-28 사용자: 항목이 많으면 스크롤이 안 되고 잘림)
    touch = { x: t.clientX, y: t.clientY, at: Date.now(), el: el, moved: false, menu: mn, st: mn ? mn.scrollTop : 0 };
    if (el && el.dataset && el.dataset.a === 'rail' && ui.classList.contains('on')) { drag = railAt(t.clientX); paint(); show(true); return; }
    clearTimeout(touch.hold);
    if (!el || !ui.classList.contains('on')) touch.hold = setTimeout(function () { // 길게 누르면 2배속 (놓으면 원래대로)
      if (!touch || touch.moved || paused()) return;
      held = getRate(); setRate(2); fb('2배속 ▶▶', 'c'); var f = q('.fb'); clearTimeout(fbT); f.classList.add('on');
    }, 450);
  }, { capture: true, passive: false });
  window.addEventListener('touchmove', function (e) {
    if (!mine(e) || !touch) return; stop(e);
    var t = e.touches[0];
    if (Math.abs(t.clientX - touch.x) > 10 || Math.abs(t.clientY - touch.y) > 10) touch.moved = true;
    if (touch.menu) { touch.menu.scrollTop = touch.st - (t.clientY - touch.y); return; }
    if (drag != null) { drag = railAt(t.clientX); paint(); }
  }, { capture: true, passive: false });
  window.addEventListener('touchend', function (e) {
    if (!mine(e)) return; stop(e);
    var T = touch; touch = null; if (T) clearTimeout(T.hold);
    if (drag != null) { doSeek(dur() * drag); drag = null; show(); return; }
    if (held != null) { setRate(held); held = null; q('.fb').classList.remove('on'); return; }
    if (!T || T.moved) return;
    var on = ui.classList.contains('on'), el = T.el;
    if (on && el && el.closest && el.closest('.menu') && !el.dataset.a) { menuPick(el); return; }
    if (on && el && el.dataset && el.dataset.a && el.dataset.a !== 'rail') { act(el.dataset.a); return; }
    if (menuOpen()) { q('.menu').classList.remove('on'); show(); return; }
    // 두 번 누르기: 왼쪽 −10초 · 오른쪽 +10초 (가운데는 재생/멈춤)
    var now = Date.now(), w = innerWidth;
    if (lastTap && now - lastTap.at < 300 && Math.abs(T.x - lastTap.x) < 60) {
      clearTimeout(tapT); lastTap = null;
      if (T.x < w / 3) { doSeek(cur() - 10); fb('−10초', 'l'); }
      else if (T.x > w * 2 / 3) { doSeek(cur() + 10); fb('+10초', 'r'); }
      else { if (paused()) doPlay(); else doPause(); }
      return;
    }
    lastTap = { at: now, x: T.x };
    tapT = setTimeout(function () { lastTap = null; if (ui.classList.contains('on')) hide(); else show(); }, 280); // 한 번 누르기: 조작 보이기/숨기기 (영상은 그대로)
  }, { capture: true, passive: false });
  window.addEventListener('touchcancel', function (e) { if (!mine(e)) return; stop(e); if (touch) clearTimeout(touch.hold); touch = null; drag = null; if (held != null) { setRate(held); held = null; } }, { capture: true });
  // PC 창(마우스): 단추·진행 막대는 터치와 같게, 영상을 한 번 누르면 재생/멈춤 · 두 번이면 전체보기, 움직이면 조작 보이기
  var mDrag = false, mClickT = null, mLast = null;
  window.addEventListener('pointerdown', function (e) {
    if (e.pointerType !== 'mouse' || e.button !== 0 || !mine(e)) return;
    var el = e.target.closest('[data-a]');
    if (el && el.dataset.a === 'rail' && ui.classList.contains('on')) { mDrag = true; drag = railAt(e.clientX); paint(); show(true); try { ui.setPointerCapture(e.pointerId); } catch (x) { } }
  }, { capture: true });
  window.addEventListener('pointermove', function (e) {
    if (e.pointerType !== 'mouse' || !ui) return;
    if (mDrag) { drag = railAt(e.clientX); paint(); return; }
    show();
  }, { capture: true });
  window.addEventListener('pointerup', function (e) {
    if (e.pointerType !== 'mouse' || e.button !== 0) return;
    if (mDrag) { mDrag = false; if (drag != null) doSeek(dur() * drag); drag = null; show(); return; }
    if (!mine(e)) return;
    var el = e.target.closest('[data-a], .menu div'), on = ui.classList.contains('on');
    if (el && el.closest('.menu') && !el.dataset.a) { menuPick(el); return; }
    if (el && el.dataset.a && el.dataset.a !== 'rail') { act(el.dataset.a); return; }
    if (menuOpen()) { q('.menu').classList.remove('on'); show(); return; }
    clearTimeout(mClickT);
    var now = Date.now();
    if (mLast && now - mLast.at < 320 && Math.abs(e.clientX - mLast.x) < 30 && Math.abs(e.clientY - mLast.y) < 30) { mLast = null; post({ cmd: 'fs' }); return; } // 두 번 누르기
    mLast = { at: now, x: e.clientX, y: e.clientY };
    mClickT = setTimeout(function () { mLast = null; if (paused()) { if (ended() || endSent) { doSeek(0); endSent = false; } doPlay(); } else doPause(); paint(); show(); }, 300);
  }, { capture: true });
  window.addEventListener('wheel', function (e) { if (mine(e)) { var mn = e.target.closest && e.target.closest('.menu'); if (mn) mn.scrollTop += e.deltaY; e.preventDefault(); e.stopImmediatePropagation(); } }, { capture: true, passive: false });
  // PC 창: 마우스가 화면 밖으로 나가면 바로 숨김(재생 중·메뉴 없을 때, TubeDeck 모드와 같게), 화면 밖을 누르면(이 화면이 초점을 잃음) 메뉴 닫기 (12-26 사용자)
  document.addEventListener('mouseleave', function () {
    if (!ui || mDrag || drag != null) return;
    if (!paused() && !menuOpen()) { clearTimeout(hideT); ui.classList.remove('on'); }
  });
  window.addEventListener('blur', function () {
    if (!ui) return;
    var m = menuOpen(); if (m) m.classList.remove('on');
    if (!paused()) { clearTimeout(hideT); hideT = setTimeout(function () { if (!drag && !menuOpen() && !paused()) ui.classList.remove('on'); }, 600); }
  });
  // 키보드 (PC): 스페이스·K 재생/멈춤 · ←/→ 10초 · M 소리 · F 전체보기 · Esc 끝내기
  // PC 유튜브 조작: ⛶ 단추·영상 두 번 클릭은 TubeDeck 전체보기로 (유튜브 자체 전체 화면은 이 창에서 막혀 있음)
  if (NATIVE) {
    var natFs = function (e) { e.preventDefault(); e.stopImmediatePropagation(); post({ cmd: 'fs' }); };
    window.addEventListener('click', function (e) { if (e.target.closest && e.target.closest('.ytp-fullscreen-button')) natFs(e); }, { capture: true });
    window.addEventListener('dblclick', function (e) { if (e.target.closest && e.target.closest('#movie_player') && !e.target.closest('.ytp-chrome-bottom,.ytp-chrome-top,.ytp-popup,.ytp-contextmenu')) natFs(e); }, { capture: true });
  }
  window.addEventListener('keydown', function (e) {
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (NATIVE) { // 나머지 키(스페이스·K·J·L·←/→ 5초·↑/↓ 소리·M·C·<·>·숫자)는 유튜브가 그대로
      var tg = e.target && e.target.tagName; if (tg === 'INPUT' || tg === 'TEXTAREA') return;
      if (e.key === 'f' || e.key === 'F') post({ cmd: 'fs' }); else if (e.key === 'Escape') post({ cmd: 'x' }); else return;
      e.preventDefault(); e.stopImmediatePropagation(); return;
    }
    var k = e.key, m = { ' ': 'pp', k: 'pp', K: 'pp', ArrowLeft: 'b10', ArrowRight: 'f10', m: 'snd', M: 'snd' };
    if (k === 'f' || k === 'F') post({ cmd: 'fs' });
    else if (k === 'Escape') post({ cmd: 'x' });
    else if (m[k]) act(m[k]);
    else return;
    e.preventDefault(); e.stopImmediatePropagation();
  }, { capture: true });
  ['click', 'dblclick', 'mousedown', 'mouseup', 'pointerdown', 'pointerup', 'contextmenu'].forEach(function (t) {
    window.addEventListener(t, function (e) { if (mine(e)) stop(e); }, { capture: true });
  });

  function paint() {
    if (!ui) return;
    var d = dur(), f = drag != null ? drag : (d ? cur() / d : 0);
    q('.rail b').style.width = (f * 100) + '%'; q('.rail u').style.left = (f * 100) + '%';
    q('.tm').textContent = fmt(d * f) + ' / ' + fmt(d);
    q('.pp').innerHTML = H(paused() ? I.play : I.pause);
    q('.snd').innerHTML = H(muted() ? I.mute : I.snd);
  }
  var last = '', sized = 0, endSent = false, lastKick = 0, loadingId = '', loadT = 0;
  // 지금 플레이어에 들어 있는 영상 번호 (다른 영상으로 바꾸는 중인지 보려고)
  function curId() { var p = fn('getVideoData'); try { return (p && p.getVideoData().video_id) || ''; } catch (e) { return ''; } }
  setInterval(function () {
    addCss(); mkUi();
    var p = mp(), v = vid();
    if (v && sized < 8) { sized++; window.dispatchEvent(new Event('resize')); } // 플레이어가 새 크기에 맞추게
    // 유튜브가 끝난 뒤 스스로 다음 영상으로 넘어가면: 원래 영상으로 되돌려(처음에서 멈춤) TubeDeck 에 '끝'을 알림
    // → 다음 영상은 TubeDeck 이 목록에서 (12-25: 다시 재생을 누르면 유튜브의 다음 영상이 나오고 주위 내용은 이전 영상이던 것)
    if (loadingId) { // 앱이 다른 영상으로 바꾸는 중 ('load'): 새 영상이 들어올 때까지 이전 영상 상태는 알리지 않음
      if (curId() !== loadingId && Date.now() - loadT < 8000) return;
      loadingId = '';
    }
    var nowId = (location.search.match(/[?&]v=([\w-]{11})/) || [])[1] || startId;
    if (startId && nowId !== startId) {
      wantPlayUntil = 0;
      try { history.replaceState(history.state, '', '/watch?v=' + startId); } catch (e) { }
      var cv = fn('cueVideoById'); if (cv) cv.cueVideoById(startId, 0); else { location.replace(location.origin + '/watch?v=' + startId); return; }
      if (!endSent) { endSent = true; post({ ok: true, e: true, p: true, t: dur(), d: dur() }); }
      return;
    }
    if (ended() && !endSent) { endSent = true; } // 끝: 유튜브의 '다음 영상' 안내는 숨겨져 있음
    if (!paused()) endSent = false;
    if (adNow()) return; // 광고 중에는 알리지 않음
    if (!paused()) wantPlayUntil = 0;
    // 재생이 안 붙었으면(유튜브가 멈춤) 앱에 다시 부탁 → 앱이 보낸 명령으로 소리 켜고 재생 (여기서 바로 하면 아이폰이 '누르지 않은 재생'으로 보고 멈춤)
    if (wantPlayUntil && Date.now() < wantPlayUntil && (paused() || (!userMuted && muted())) && Date.now() - lastKick > 1200) { lastKick = Date.now(); post({ cmd: 'kick' }); }
    paint();
    if (paused() && ui && !ui.classList.contains('on')) show(true);
    var o = { ok: !!(p || v), t: Math.round(cur() * 10) / 10, d: dur(), p: paused(), e: ended(), r: getRate() };
    var k = JSON.stringify(o);
    if (k !== last) { last = k; post(o); }
  }, 250);
  window.__yw = {
    cmd: function (c, a) {
      D('cmd ' + c + (a !== undefined ? ' ' + JSON.stringify(a) : '') + ' paused=' + paused());
      if (c === 'full') { mkUi(); if (ui) ui.classList.toggle('full', !!a); return; }
      // 같은 유튜브 화면에서 다른 영상으로 (페이지를 다시 열지 않음 — 12-28 사용자: "버벅대는 것보다 부드럽게 이어지는 것이 중요")
      if (c === 'load') {
        var nid = a && a[0], ts = (a && +a[1]) || 0;
        if (!/^[\w-]{11}$/.test(nid || '')) return;
        var lv = fn('loadVideoById');
        try { history.replaceState(history.state, '', '/watch?v=' + nid + (ts > 3 ? '&t=' + Math.round(ts) + 's' : '')); } catch (e) { }
        startId = nid; loadingId = nid; loadT = Date.now(); endSent = false; last = ''; wantPlayUntil = 0;
        if (lv) lv.loadVideoById({ videoId: nid, startSeconds: ts > 3 ? ts : 0 });
        else location.replace(location.origin + '/watch?v=' + nid + (ts > 3 ? '&t=' + Math.round(ts) + 's' : ''));
        return;
      }
      if (c === 'pip') { if (window.__tdPip) window.__tdPip(); return; }
      if (c === 'play' && (ended() || endSent)) { doSeek(0); endSent = false; }
      if (c === 'play' || c === 'kick') { if (!userMuted) setMuted(false); if (c === 'play') doPlay(); else tryPlay(); } // 앱이 보낸 명령 = 누른 것 → 소리도 이때 켬
      else if (c === 'pause') doPause();
      else if (c === 'seek') doSeek(a);
      else if (c === 'rate') setRate(a);
      else if (c === 'vol') { setMuted(!!a[1]); userMuted = !!a[1]; }
    }
  };
})();
