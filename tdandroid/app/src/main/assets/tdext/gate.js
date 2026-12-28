// 유튜브 쪽(페이지와 같은 곳에서 도는 스크립트), 뒤의 ywpage.js·adblock-base.js 보다 먼저.
// ywpage.js(퍼가기 막힌 영상의 유튜브 화면 조작)는 맨 위 화면에서만: 안쪽 프레임(공식 플레이어 iframe 등)에는 빈 __yw 를 두어 건너뛰게.
// 맨 위 화면은 아이폰과 같은 이름(webkit.messageHandlers.yw)으로 앱에 알림 → yt.js 가 받아 앱으로.
(function () {
  var top = window === window.top;
  if (!top) { if (!window.__yw) window.__yw = { cmd: function () { } }; }
  else {
    if (!window.webkit || !window.webkit.messageHandlers || !window.webkit.messageHandlers.yw) {
      window.webkit = { messageHandlers: { yw: { postMessage: function (o) { try { window.dispatchEvent(new CustomEvent('__tdyw', { detail: JSON.stringify(o) })); } catch (e) { } } } } };
    }
    window.__ywTouch = 1; // 데스크톱 www.youtube.com 화면이지만 폰 터치용 조작으로 (ywpage.js)
    // 데스크톱 화면은 viewport 를 안 주어 Firefox 엔진이 980px 로 그려 줄임 → 조작 아이콘이 너무 작았음 (12-28 사용자). 폰 화면 폭 그대로 그리게
    var vp = function () {
      var h = document.head; if (!h) return false;
      var m = document.querySelector('meta[name=viewport]');
      if (!m) { m = document.createElement('meta'); m.name = 'viewport'; h.insertBefore(m, h.firstChild); }
      if (m.content !== 'width=device-width,initial-scale=1') m.content = 'width=device-width,initial-scale=1';
      return true;
    };
    if (!vp()) { var vpT = setInterval(function () { if (vp()) clearInterval(vpT); }, 20); document.addEventListener('DOMContentLoaded', function () { clearInterval(vpT); vp(); }); }
    if (!window.TDYw) window.TDYw = { gk: 1 }; // ywpage.js 의 진단 기록([TDYW]) 켜기 (12-28 Firefox 엔진 시험)
  }
  // 진단 (12-28 Firefox 엔진 시험, 원인을 찾으면 뺌): 공식 플레이어 안 영상이 왜 멈추는지 → logcat GeckoConsole [TDGKV]
  if (!top && /\/embed\//.test(location.pathname)) {
    var t0 = Date.now();
    var D = function (m) { try { console.log('[TDGKV] ' + ((Date.now() - t0) / 1000).toFixed(1) + 's ' + m); } catch (e) { } };
    var who = function () { try { return String(new Error().stack || '').split('\n').slice(2, 6).map(function (l) { return l.replace(/https?:\/\/[^\s)@]*\/([^\/\s)@]+)/g, '$1'); }).join(' < '); } catch (e) { return ''; } };
    var P = HTMLMediaElement.prototype, op = P.pause, opl = P.play;
    P.pause = function () { D('pause() ← ' + who()); return op.apply(this, arguments); };
    P.play = function () { D('play() ← ' + who()); return opl.apply(this, arguments); };
    ['play', 'playing', 'pause', 'waiting', 'stalled', 'ended', 'emptied', 'error'].forEach(function (n) {
      document.addEventListener(n, function (e) { var v = e.target; if (v && v.tagName === 'VIDEO') D('ev ' + n + ' t=' + (+v.currentTime).toFixed(1) + ' rs=' + v.readyState + (v.error ? ' err=' + v.error.code + ' ' + (v.error.message || '') : '') + ' vis=' + document.visibilityState); }, true);
    });
    document.addEventListener('visibilitychange', function () { D('visibility ' + document.visibilityState); });
    setInterval(function () {
      var v = document.querySelector('video'); if (v && !v.paused) D('tick t=' + v.currentTime.toFixed(1));
      var e = document.querySelector('.ytp-error, .ytmErrorScreenHost, [class*="ErrorScreen"], .ytp-error-content');
      if (e && e.offsetParent && e.innerText) D('error ' + e.innerText.replace(/\s+/g, ' ').slice(0, 120));
    }, 3000);
    D('start ' + location.pathname.slice(0, 30));
  }
})();
