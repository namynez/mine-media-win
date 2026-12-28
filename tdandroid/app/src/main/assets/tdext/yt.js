// 유튜브 맨 위 화면(퍼가기 막힌 영상의 유튜브 화면, GkYw.java)과 앱 사이 — 확장 쪽(페이지와 따로 도는 스크립트)
(function () {
  'use strict';
  if (window !== window.top) {
    // 안쪽 프레임: 페이지 쪽 스크립트가 들어갔는지만 한 번 기록 (진단)
    document.addEventListener('DOMContentLoaded', function () {
      try { if (/\/embed\//.test(location.pathname)) console.log('[TDGK] embed ' + (window.wrappedJSObject.__tdAB ? 'ab ok' : 'ab 없음') + ' ' + location.pathname.slice(0, 20)); } catch (e) { }
    });
    return;
  }
  var port = null, q = [];
  function connect() {
    try { port = browser.runtime.connectNative('td'); } catch (e) { console.log('[TDGK] yt port ' + e); port = null; return; }
    port.onDisconnect.addListener(function () { port = null; });
    port.onMessage.addListener(function (m) {
      if (!m || m.t !== 'ywc') return;
      var W = window.wrappedJSObject;
      try {
        if (!W.__yw || !W.__yw.cmd) return;
        if (m.a === undefined || m.a === null) W.__yw.cmd(m.c);
        else W.__yw.cmd(m.c, typeof m.a === 'object' ? cloneInto(m.a, window) : m.a);
      } catch (e) { console.log('[TDGK] yw cmd ' + m.c + ' ' + e); }
    });
    while (q.length) port.postMessage(q.shift());
  }
  connect();
  window.addEventListener('__tdyw', function (e) {
    var msg = { t: 'yw', j: String(e.detail) };
    if (port) { try { port.postMessage(msg); return; } catch (x) { port = null; } }
    q.push(msg); if (q.length > 50) q.shift();
    if (!port) connect();
  }, true);
  document.addEventListener('DOMContentLoaded', function () {
    try { console.log('[TDGK] yt top ' + (window.wrappedJSObject.__tdAB ? 'ab ok' : 'ab 없음') + ' ' + (window.wrappedJSObject.__yw ? 'yw ok' : 'yw 없음')); } catch (e) { }
  });
})();
