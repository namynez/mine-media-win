// 유튜브 쪽(페이지와 같은 곳에서 도는 스크립트), 뒤의 ywpage.js·adblock-base.js 보다 먼저.
// ywpage.js(퍼가기 막힌 영상의 유튜브 화면 조작)는 맨 위 화면에서만: 안쪽 프레임(공식 플레이어 iframe 등)에는 빈 __yw 를 두어 건너뛰게.
// 맨 위 화면은 아이폰과 같은 이름(webkit.messageHandlers.yw)으로 앱에 알림 → yt.js 가 받아 앱으로.
(function () {
  if (window !== window.top) { if (!window.__yw) window.__yw = { cmd: function () { } }; return; }
  if (!window.webkit || !window.webkit.messageHandlers || !window.webkit.messageHandlers.yw) {
    window.webkit = { messageHandlers: { yw: { postMessage: function (o) { try { window.dispatchEvent(new CustomEvent('__tdyw', { detail: JSON.stringify(o) })); } catch (e) { } } } } };
  }
})();
