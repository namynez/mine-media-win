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
