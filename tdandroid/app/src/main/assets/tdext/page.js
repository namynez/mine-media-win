// TubeDeck 앱 화면(http://127.0.0.1:37861)과 앱 사이 — 확장 쪽(페이지와 따로 도는 스크립트), 페이지 스크립트보다 먼저
//  · window.TDAndroid: WebView 판과 같은 이름·같은 함수. 부르면 앱 안 작은 HTTP 다리(GkBridge.java)로 바로(동기) 물어 답을 돌려줌
//    다리 주소·열쇠는 앱이 연 주소의 ?tdb=포트-열쇠 (같은 탭 안에서 주소가 바뀌어도 sessionStorage 에 남겨 둔 것)
//  · 앱 → 화면: 앱과 이어진 통로(connectNative)로 받은 코드를 화면에서 실행 (WebView 의 evaluateJavascript 대신)
//  · 앱 → 확장 바탕(bg.js): 로그인 쿠키 읽기·넣기, 광고 차단 규칙
(function () {
  'use strict';
  if (location.hostname !== '127.0.0.1' || location.port !== '37861' || window !== window.top) return;
  var q = '';
  try { q = new URLSearchParams(location.search).get('tdb') || ''; } catch (e) { }
  try { if (q) sessionStorage.setItem('__tdb', q); else q = sessionStorage.getItem('__tdb') || ''; } catch (e) { }
  var m = /^(\d+)-([0-9a-f]{32,})$/.exec(q);
  if (!m) { console.log('[TDGK] 다리 주소 없음 ' + location.href.slice(0, 60)); return; }
  var url = 'http://127.0.0.1:' + m[1] + '/c?k=' + m[2];
  function req(body) {
    var x = new XMLHttpRequest();
    x.open('POST', url, false);
    x.setRequestHeader('Content-Type', 'text/plain');
    x.send(body);
    if (x.status !== 200) throw new Error('bridge ' + x.status);
    return x.responseText;
  }
  var names;
  try { names = JSON.parse(req('{"n":"__names","a":[]}')).v; } catch (e) { console.log('[TDGK] 다리 이름 받기 실패 ' + e); return; }
  var W = window.wrappedJSObject;
  var o = new W.Object();
  names.forEach(function (n) {
    exportFunction(function () {
      var a = [];
      for (var i = 0; i < arguments.length; i++) { var v = arguments[i]; a.push(v === undefined || (typeof v === 'number' && !isFinite(v)) ? null : (typeof v === 'object' && v !== null ? String(v) : v)); }
      try { return JSON.parse(req(JSON.stringify({ n: n, a: a }))).v; } catch (e) { console.log('[TDGK] TDAndroid.' + n + ' ' + e); return undefined; }
    }, o, { defineAs: n });
  });
  W.TDAndroid = o;
  W.TDGecko = true;

  var port = null, backlog = [];
  function send(msg) { if (port) { try { port.postMessage(msg); return; } catch (e) { port = null; } } backlog.push(msg); if (backlog.length > 100) backlog.shift(); }
  function connect() {
    try { port = browser.runtime.connectNative('td'); } catch (e) { console.log('[TDGK] page port ' + e); port = null; setTimeout(connect, 800); return; }
    port.onDisconnect.addListener(function () { port = null; setTimeout(connect, 800); });
    port.onMessage.addListener(function (msg) {
      if (!msg || !msg.t) return;
      if (msg.t === 'e') { // 앱이 보낸 코드 실행
        var v = null;
        try { var r = W.eval(msg.c); if (msg.id) v = W.JSON.stringify(r === undefined ? null : r); } catch (e) { console.log('[TDGK] eval ' + e + ' ' + String(msg.c).slice(0, 80)); }
        if (msg.id) send({ t: 'r', id: msg.id, v: v });
        return;
      }
      if (msg.t === 'bg') { // 확장 바탕에 부탁 (깨어 있지 않으면 이 메시지가 깨움)
        browser.runtime.sendMessage(msg.m).then(function (v) { send({ t: 'bgr', id: msg.id, v: v === undefined ? null : v }); },
          function (e) { send({ t: 'bgr', id: msg.id, v: { err: String(e) } }); });
      }
    });
    var b = backlog; backlog = []; b.forEach(send);
    send({ t: 'hi', u: location.pathname });
  }
  connect();
  // 광고 차단 규칙: 화면이 열릴 때마다 엔진 것과 맞춤 (바뀐 때만 새로)
  browser.runtime.sendMessage({ t: 'rules' }).then(function (r) { console.log('[TDGK] 광고 차단 ' + JSON.stringify(r)); }, function (e) { console.log('[TDGK] 광고 차단 ' + e); });
})();
