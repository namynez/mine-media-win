'use strict';
// ============ TubeDeck 화면 ============

// ---------- 공통 도우미 ----------
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const h = (html) => { const t = document.createElement('template'); t.innerHTML = html.trim(); return t.content.firstElementChild; };
const sleep = (ms) => new Promise(r => setTimeout(r, ms));

const API = {
  async get(u, opt) {
    // opt.timeout(ms): 그 안에 답이 없으면 포기 (서버가 대답하지 않을 때 화면이 계속 불러오는 중으로 남지 않게)
    let ctl = null, tm = null;
    if (opt && opt.timeout) { ctl = new AbortController(); tm = setTimeout(() => ctl.abort(), opt.timeout); opt = Object.assign({}, opt, { signal: ctl.signal }); delete opt.timeout; }
    let r;
    try { r = await fetch(u, Object.assign({ cache: 'no-store' }, opt)); }
    catch (e) { if (ctl && ctl.signal.aborted) { const x = new Error('응답 시간이 초과됐습니다'); x.timeout = true; throw x; } throw e; }
    finally { clearTimeout(tm); }
    let j = null;
    try { j = await r.json(); } catch (e) { if (r.ok) throw new Error('응답을 읽지 못했습니다'); }
    if (!r.ok) { const e = new Error((j && j.error) || ('오류 ' + r.status)); e.status = r.status; e.data = j; throw e; }
    return j;
  },
  async send(u, body, method = 'POST') {
    const r = await fetch(u, { method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) });
    if (!r.ok && r.status !== 204) { let m = '오류 ' + r.status; try { m = (await r.json()).error || m; } catch (e) { } throw new Error(m); }
    if (r.status === 204) return null;
    try { return await r.json(); } catch (e) { return null; }
  },
  del(u) { return this.send(u, undefined, 'DELETE'); },
};

let S = {};                 // 설정
const META = new Map();     // 영상 id → 카드 정보 (화면 사이 전달용)
// '이 PC' / 안드로이드 앱에서는 '이 기기'
const THIS_DEV = window.TDAndroid ? '이 기기' : '이 PC';
const HIST = new Map();     // 이 PC 시청 기록 (진행률 표시)
let LATER = new Map();      // 이 PC 나중에 볼 동영상
let LSUBS = [];             // 이 PC 구독 채널
let GSUBS = [];             // 계정 구독 채널 (로그인 시)
let ACCT = { loggedIn: false };
let TOOLS = { ready: false };

// 브라우저 모드가 지금 실제로 쓰이는가: 설정이 켜져 있고(서버가 _bm 으로 알려 줌) 이 창이 Brave 임
// 재생 모드 (12-24 사용자: 두 모드를 섞지 않음 · 앱 전체가 한 모드)
//   브라우저 모드: 유튜브 공식 플레이어 (PC 는 Brave 창, 아이폰은 앱의 광고 차단 규칙). TubeDeck 모드에서만 되는 기능은 모두 안 보임 (멀티뷰 포함)
//   TubeDeck 모드: TubeDeck 이 직접 재생 (화질·소리만·녹화·장면·PIP·멀티뷰·오프라인 저장·구간 분석)
// 폰 앱: 아이폰 · 안드로이드(새 앱만, TV 는 아님 — TDAndroid.bmOK)
function phoneBM() { return !!(window.TDiOS || (window.TDAndroid && TDAndroid.bmOK && TDAndroid.bmOK())); }
function bmCapable() { return !!(S._bmCap && (navigator.brave || phoneBM()) && !window.__REMOTE); }
function bmActive() { return !!(S._bm && bmCapable()); }
const TD_ONLY_SIDE = ['deck']; // 오프라인 보관함은 브라우저 모드에서도 (12-25 사용자)
// 메뉴 항목 중 TubeDeck 모드 전용(td: 1)은 브라우저 모드에서 뺌
function bmFilter(items) {
  if (!bmActive()) return items;
  const out = [];
  for (const it of items) { if (!it || it.td) continue; if (it === '-' && (!out.length || out[out.length - 1] === '-')) continue; out.push(it); }
  while (out.length && out[out.length - 1] === '-') out.pop();
  return out;
}
// 아이폰 유튜브 화면(퍼가기 막힌 영상) 위의 단추 → 앱 → 여기
window.__ywCmd = (c) => {
  const p = typeof Watch !== 'undefined' && Watch.player; if (!p) return;
  if (c === 'fs') p.toggleFS();
  else if (c === 'x') { if (typeof IosFS !== 'undefined' && IosFS.el) IosFS.set(null); }
  else if (c === 'rot') { try { webkit.messageHandlers.td.postMessage({ m: 'rotate', a: [] }); } catch (e) { } try { if (window.TDAndroid && TDAndroid.fakeRotate) TDAndroid.fakeRotate(); } catch (e) { } setTimeout(() => dispatchEvent(new Event('resize')), 400); }
};
function bmSync() { document.documentElement.classList.toggle('bm', bmActive()); }
// 앱 전체 재생 모드 바꾸기: 보던 영상은 그 자리에서 새 모드로 다시
async function setPlayMode(browser, quiet) { // quiet: 설정 화면의 스위치 (화면을 다시 그리지 않음)
  if (browser === bmActive()) return;
  if (typeof IosFS !== 'undefined' && IosFS.el) IosFS.set(null); // 전체보기 중이면 먼저 끝냄
  S.browserMode = !!browser; S._bm = !!(S._bmCap && browser);
  if (!quiet) saveSettings({ browserMode: !!browser });
  bmSync(); viewCache.clear(); renderSide();
  if (quiet) return;
  toast(browser ? '브라우저 모드: 유튜브 플레이어로 봐요' : 'TubeDeck 모드: 멀티뷰·화질·소리만 듣기 등을 쓸 수 있어요', { ms: 3500 });
  const p = typeof Watch !== 'undefined' && Watch.player;
  if (/^#\/deck/.test(location.hash) && browser) { go('#/home'); return; }
  if (p && p.meta && location.hash.startsWith('#/watch')) {
    const t = (p.v && p.v.currentTime) || 0, playing = !!(p.v && !p.v.paused);
    await p.load(p.meta, { start: t, autoplay: playing || !!p.yw });
  } else route();
}
function saveSettings(p) { Object.assign(S, p); return API.send('/api/settings', p).catch(() => { }); }
let _setT = null, _setP = {};
function saveSettingsLater(p) { Object.assign(_setP, p); clearTimeout(_setT); _setT = setTimeout(() => { saveSettings(_setP); _setP = {}; }, 800); }

function toast(msg, opt = {}) {
  const t = h(`<div class="toast${opt.err ? ' err' : ''}"><span>${esc(msg)}</span></div>`);
  if (opt.action) { const b = h(`<button>${esc(opt.action)}</button>`); b.onclick = () => { opt.onAction(); t.remove(); }; t.appendChild(b); }
  $('#toasts').appendChild(t);
  setTimeout(() => { t.style.transition = 'opacity .3s'; t.style.opacity = 0; setTimeout(() => t.remove(), 300); }, opt.ms || 3200);
  return t;
}

function vfIcon() { return `<svg class="vf" viewBox="0 0 24 24"><path d="${ICONS.verified}"/></svg>`; }
function remember(it) { if (it && it.id && (it.type === 'video' || it.type === 'short' || !it.type)) { const o = META.get(it.id) || {}; META.set(it.id, Object.assign(o, it)); } return it; }
function hq(id) { return TV.isTV(id) ? '' : LV.isLV(id) ? LV.thumb(id) : `https://i.ytimg.com/vi/${id}/hqdefault.jpg`; }
// 성능 위주: 카드 썸네일은 고화질(1280x720, 유튜브 웹과 같은 것). hqdefault(480x360)는 위아래 검은 띠를 잘라 실제로는 480x270이라 흐림
// 없는 영상(오래된 영상 등)은 유튜브가 120x90 회색 그림을 주므로 그때 hqdefault로
function bigThumb(it) {
  const u = it.thumb || hq(it.id);
  if (!it.id || TV.isTV(it.id) || LV.isLV(it.id) || !/^[\w-]{11}$/.test(it.id)) return u;
  if (!it.thumb || /i\.ytimg\.com\/vi(_webp)?\/[\w-]{11}\/(hqdefault|mqdefault|sddefault|default|hq720)\.(jpg|webp)/.test(u)) return `https://i.ytimg.com/vi/${it.id}/hq720.jpg`;
  return u;
}
function thumbImg(it, extra = '') {
  const fb = hq(it.id) || it.thumb || '';
  return `<img loading="lazy" decoding="async" ${extra} src="${esc(bigThumb(it))}" data-fb="${esc(fb)}" onload="if(this.naturalWidth&&this.naturalWidth<=120&&!this.dataset.f){this.dataset.f=1;this.src=this.dataset.fb}" onerror="if(!this.dataset.f){this.dataset.f=1;this.src=this.dataset.fb}">`;
}
function plainItem(it) { return { id: it.id, title: it.title, thumb: it.thumb, channel: it.channel, channelId: it.channelId, avatar: it.avatar, duration: it.duration, type: it.type, live: it.live, members: it.members }; }

// ---------- 메뉴(드롭다운·우클릭) ----------
let openMenuEl = null, menuOpenedAt = 0, lastDownEl = null;
// 메뉴를 연 버튼을 기억해 두고, 같은 버튼을 한 번 더 누르면 메뉴를 닫음 (일반 프로그램과 같은 조작)
document.addEventListener('pointerdown', (e) => { lastDownEl = e.target; }, true);
function closeMenus() { if (openMenuEl) { openMenuEl.remove(); openMenuEl = null; } }
// 가로로 넘치는 줄(카테고리 칩 등): 마우스 휠로 좌우 이동 + 양쪽 ‹ › 버튼 (넘칠 때만 보임)
function hScroll(row) {
  if (!row || row._hs) return row;
  row._hs = true;
  const L = h('<button class="hsBtn l" title="왼쪽으로"><svg viewBox="0 0 12 28"><path d="M9.5 2.5 2.5 14l7 11.5"/></svg></button>'), R = h('<button class="hsBtn r" title="오른쪽으로"><svg viewBox="0 0 12 28"><path d="M2.5 2.5 9.5 14l-7 11.5"/></svg></button>');
  const upd = () => {
    if (L.parentNode !== row) row.prepend(L); // 내용을 새로 채우면 버튼이 지워지므로 다시 붙임
    if (row.lastElementChild !== R) row.appendChild(R);
    const over = row.scrollWidth > row.clientWidth + 2;
    const cs = getComputedStyle(row); // 줄에 안쪽 여백이 있으면 화살표를 그만큼 바깥(줄 끝)으로
    L.style.left = -parseFloat(cs.paddingLeft || 0) + 'px'; R.style.right = -parseFloat(cs.paddingRight || 0) + 'px';
    L.classList.toggle('on', over && row.scrollLeft > 2);
    R.classList.toggle('on', over && row.scrollLeft < row.scrollWidth - row.clientWidth - 2);
  };
  // 반 화면쯤씩, 항목 경계에 맞춰 이동 (끝까지 한 번에 날아가거나 화살표 밑에 항목이 걸리지 않게)
  const step = (d) => {
    const rr = row.getBoundingClientRect(), pad = (row.classList.contains('hscroll') ? 50 : 50);
    const max = row.scrollWidth - row.clientWidth, cur = row.scrollLeft;
    const lefts = [...row.children].filter(c => !c.classList.contains('hsBtn'))
      .map(c => c.getBoundingClientRect().left - rr.left + cur - pad).filter(x => x > 0);
    if (window.TDAndroid && row.classList.contains('hscroll')) { // 폰: 한 화면씩 (카드 경계 맞춤은 스냅이 함)
      row.scrollTo({ left: Math.max(0, Math.min(max, cur + d * (row.clientWidth - 20))), behavior: 'smooth' }); return;
    }
    const half = Math.max(120, (row.clientWidth - pad * 2) * 0.5);
    let t;
    if (d > 0) t = lefts.find(x => x >= cur + half) ?? lefts.find(x => x > cur + 1) ?? max;
    else { const c = lefts.filter(x => x <= cur - half); t = c.length ? c[c.length - 1] : (lefts.filter(x => x < cur - 1).pop() ?? 0); if (t < half) t = 0; }
    row.scrollTo({ left: Math.max(0, Math.min(max, t)), behavior: 'smooth' });
  };
  L.onclick = (e) => { e.stopPropagation(); step(-1); };
  R.onclick = (e) => { e.stopPropagation(); step(1); };
  // 마우스 휠: 돌린 만큼 목표를 쌓고 부드럽게 따라감 (한 칸씩 순간 이동하지 않게)
  let wTarget = 0, wRaf = 0;
  row.addEventListener('wheel', (e) => {
    if (row.scrollWidth <= row.clientWidth + 2 || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    e.preventDefault();
    const d = (e.deltaMode === 1 ? e.deltaY * 40 : e.deltaMode === 2 ? e.deltaY * row.clientWidth : e.deltaY) * 1.5;
    const max = row.scrollWidth - row.clientWidth;
    if (!wRaf) wTarget = row.scrollLeft;
    wTarget = Math.max(0, Math.min(max, wTarget + d));
    if (wRaf) return;
    const tick = () => {
      const cur = row.scrollLeft, diff = wTarget - cur;
      if (Math.abs(diff) < 1) { row.scrollLeft = wTarget; wRaf = 0; return; }
      row.scrollLeft = cur + Math.sign(diff) * Math.max(1, Math.abs(diff) * 0.2);
      if (row.scrollLeft === cur) { wRaf = 0; return; } // 끝에 닿음
      wRaf = requestAnimationFrame(tick);
    };
    wRaf = requestAnimationFrame(tick);
  }, { passive: false });
  row.addEventListener('scroll', upd, { passive: true });
  new ResizeObserver(upd).observe(row);
  new MutationObserver(upd).observe(row, { childList: true });
  row.classList.add('hsRow');
  row.prepend(L); row.appendChild(R);
  setTimeout(upd, 50);
  return row;
}
// 가로로 늘어선 목록(이어서 보기 등 .hscroll)에도 ‹ › 버튼을 자동으로
(() => {
  let pend = false;
  new MutationObserver(() => {
    if (pend) return; pend = true;
    requestAnimationFrame(() => { pend = false; document.querySelectorAll('.hscroll:not(.hsRow)').forEach(hScroll); });
  }).observe(document.documentElement, { childList: true, subtree: true });
})();

function popMenu(x, y, items) {
  items = bmFilter(items);
  const anchor = lastDownEl && lastDownEl.closest && lastDownEl.closest('button, .mo, .more, .ib, [data-menu]');
  if (openMenuEl && anchor && openMenuEl._anchor === anchor) { closeMenus(); return; }
  closeMenus();
  const m = h('<div class="menu"></div>');
  for (const it of items) {
    if (it === '-') { m.appendChild(h('<hr>')); continue; }
    if (it.head) { m.appendChild(h(`<div class="mh">${esc(it.head)}</div>`)); continue; }
    const av = it.av ? `<span class="mav">${it.av.avatar ? `<img src="${esc(it.av.avatar)}">` : esc((it.av.name || '?')[0])}</span>` : '';
    const d = h(`<div class="mi${it.on ? ' on' : ''}${it.disabled ? ' dis' : ''}"${it.title ? ` title="${esc(it.title)}"` : ''}>${av}${it.icon ? ic(it.icon) : ''}<span>${esc(it.label)}</span>${it.k ? `<span class="k">${esc(it.k)}</span>` : ''}</div>`);
    d.onclick = (e) => { e.stopPropagation(); if (it.disabled) return; closeMenus(); it.fn && it.fn(); }; // 흐린 항목은 눌러도 그대로
    m.appendChild(d);
  }
  (document.fullscreenElement || document.body).appendChild(m); // 전체 화면이면 그 안에 (밖에 붙이면 안 보임)
  const r = m.getBoundingClientRect();
  m.style.left = Math.max(8, Math.min(x, innerWidth - r.width - 8)) + 'px';
  m.style.top = Math.max(8, Math.min(y, innerHeight - r.height - 8)) + 'px';
  openMenuEl = m; m._anchor = anchor; menuOpenedAt = performance.now();
}
// 전체 화면에서도 알림이 보이게: 알림 상자를 전체 화면 요소 안으로 옮겼다가 끝나면 되돌림
// 아이폰: 웹 전체 화면 대신 앱이 가로로 돌리고 상태 표시줄·홈 막대를 숨긴 채 꽉 채움 (일반 재생·멀티뷰 공통)
const IosFS = {
  el: null,
  toggle(el, cb, withX) { this.set(this.el === el ? null : el, cb, withX); },
  set(el, cb, withX) {
    const old = this.el;
    if (old && old !== el) {
      old.classList.remove('fakeFs', 'fsUi');
      if (old._fsTouch) { old.removeEventListener('pointerdown', old._fsTouch, true); old._fsTouch = null; }
      old.querySelectorAll(':scope > .fakeFsX, :scope > .fakeFsR').forEach(x => x.remove());
      if (old._fsCb) { const f = old._fsCb; old._fsCb = null; f(false); }
    }
    this.el = el || null;
    document.body.classList.toggle('fakeFsOn', !!el);
    if (el) {
      el.classList.add('fakeFs');
      if (withX && !el.querySelector(':scope > .fakeFsX')) {
        const x = h(`<button class="fakeFsX" title="전체보기 끝내기">${ic('close')}</button>`);
        x.onclick = (e) => { e.stopPropagation(); IosFS.set(null); };
        el.appendChild(x);
      }
      if (!el.querySelector(':scope > .fakeFsR')) { // 가로·세로 바꾸기
        const r = h(`<button class="fakeFsR${withX ? ' withX' : ''}" title="가로·세로 바꾸기">${ic('rotate')}</button>`);
        r.onclick = (e) => { e.stopPropagation(); try { webkit.messageHandlers.td.postMessage({ m: 'rotate', a: [] }); } catch (x) { } try { if (window.TDAndroid && TDAndroid.fakeRotate) TDAndroid.fakeRotate(); } catch (x) { } setTimeout(() => dispatchEvent(new Event('resize')), 400); };
        el.appendChild(r);
      }
      // ✕·⟳ 는 컨트롤이 보일 때만: 일반 재생은 플레이어의 컨트롤(.ui)을 따르고, 멀티뷰는 터치하면 3초
      const show = () => { el.classList.add('fsUi'); clearTimeout(el._fsT); el._fsT = setTimeout(() => el.classList.remove('fsUi'), 3000); };
      if (!el.classList.contains('pl')) { el._fsTouch = show; el.addEventListener('pointerdown', show, true); }
      show();
      el._fsCb = cb || null; if (cb) cb(true);
    }
    try { webkit.messageHandlers.td.postMessage({ m: 'full', a: [!!el] }); } catch (e) { }
    // 안드로이드 폰·태블릿: 가로로 돌리고 상태 표시줄 숨김 (세로 영상은 세로 그대로). TV는 그대로
    try {
      if (window.TDAndroid && TDAndroid.fakeFull && !(window.TVNav && TVNav.on)) {
        const vv = el && el.querySelector && el.querySelector('video');
        TDAndroid.fakeFull(!!el, !!(vv && vv.videoHeight > vv.videoWidth && vv.videoWidth > 0));
      }
    } catch (e) { }
    setTimeout(() => dispatchEvent(new Event('resize')), 350);
  },
};
// 다른 화면으로 가면 전체보기 끝냄
addEventListener('hashchange', () => setTimeout(() => { if (IosFS.el && !IosFS.el.isConnected) IosFS.set(null); }, 200));

document.addEventListener('fullscreenchange', () => {
  const t = $('#toasts'); if (!t) return;
  const fs = document.fullscreenElement;
  if (fs && fs.tagName !== 'VIDEO') fs.appendChild(t); else if (t.parentNode !== document.body) document.body.appendChild(t);
});
// 메뉴를 연 그 클릭이 문서까지 올라와 바로 닫지 않도록
document.addEventListener('click', (e) => { if (openMenuEl && !e.target.closest('.menu') && performance.now() - menuOpenedAt > 60) closeMenus(); });
// 마우스가 메뉴 위에 있으면 뒤 화면이 굴러도(저절로 굴러가는 목록 등) 메뉴를 닫지 않음
const menuMouse = { x: -1, y: -1 };
document.addEventListener('mousemove', (e) => { menuMouse.x = e.clientX; menuMouse.y = e.clientY; }, { passive: true });
const overMenu = () => { if (!openMenuEl) return false; const r = openMenuEl.getBoundingClientRect(); return menuMouse.x >= r.left - 12 && menuMouse.x <= r.right + 12 && menuMouse.y >= r.top - 12 && menuMouse.y <= r.bottom + 12; };
document.addEventListener('scroll', (e) => { if (window.TVNav && TVNav.on) return; if (openMenuEl && e.target instanceof Node && openMenuEl.contains(e.target)) return; if (overMenu()) return; closeMenus(); }, true);
// 메뉴 위에서 휠을 굴리면 메뉴만 (끝까지 가도 뒤 화면이 굴러가 메뉴가 닫히지 않게)
document.addEventListener('wheel', (e) => { const m = e.target instanceof Element && e.target.closest('.menu'); if (!m) return; if (m.scrollHeight <= m.clientHeight + 1 || (e.deltaY < 0 && m.scrollTop <= 0) || (e.deltaY > 0 && m.scrollTop + m.clientHeight >= m.scrollHeight - 1)) e.preventDefault(); }, { passive: false }); // TV: 리모컨으로 움직이다 화면이 조금 굴러도 메뉴는 그대로 // 메뉴 안(알림 목록 등)을 굴리는 건 닫지 않음
// PC: 마우스를 메뉴(와 연 버튼)에서 멀리 옮기면 잠시 뒤 저절로 닫힘 (다른 곳을 클릭하지 않아도 되게)
// 메뉴 둘레에 여유를 두고, 잠깐 벗어났다 돌아오면 그대로
{
  let awayT = null;
  document.addEventListener('mousemove', (e) => {
    if (!openMenuEl || window.TDAndroid) return;
    const near = (el, pad) => { if (!el || !el.isConnected) return false; const r = el.getBoundingClientRect(); return e.clientX > r.left - pad && e.clientX < r.right + pad && e.clientY > r.top - pad && e.clientY < r.bottom + pad; };
    if (near(openMenuEl, 48) || near(openMenuEl._anchor, 24)) { clearTimeout(awayT); awayT = null; return; }
    if (!awayT) { const m = openMenuEl; awayT = setTimeout(() => { awayT = null; if (openMenuEl === m) closeMenus(); }, 450); }
  }, { passive: true });
}

// ---------- 카드 ----------
function videoActions(it) {
  const inLater = LATER.has(it.id);
  return [
    { icon: 'play', label: '재생', fn: () => openVideo(it) },
    { icon: 'queueNext', label: '다음에 재생', fn: () => Queue.add(it, true) },
    { icon: 'queue', label: Queue.has(it.id) ? '대기열에 있음' : '대기열에 추가', fn: () => Queue.add(it) },
    { td: 1, icon: 'deck', label: '멀티뷰에 추가', fn: () => Deck.add(it) },
    '-',
    { icon: 'later', label: inLater ? '나중에 볼 동영상에서 빼기' : '나중에 볼 동영상에 저장', fn: () => toggleLater(it) },
    { icon: 'playlist', label: '재생목록에 저장…', fn: () => saveToListDialog(it) },
    it.live ? null : Offline.item(it),
    Offline.exportItem(it),
    '-',
    it.channelId ? { icon: 'user', label: '채널로 이동', fn: () => go('#/channel/' + it.channelId) } : null,
    (it.channelId || it.channel) ? { icon: 'block', label: '이 채널 추천에서 숨기기', fn: () => blockChannel(it) } : null,
    window.tdShare ? { icon: 'share', label: '공유', fn: () => tdShare(it.title, 'https://youtu.be/' + it.id) } : null,
    { icon: 'link', label: '영상 주소 복사', fn: () => copyText(it.type === 'short' ? 'https://youtube.com/shorts/' + it.id : 'https://youtu.be/' + it.id) },
    { icon: 'open', label: '유튜브에서 열기', fn: () => window.open('https://www.youtube.com/watch?v=' + it.id, '_blank') },
    HIST.has(it.id) ? { icon: 'trash', label: '시청 기록에서 삭제', fn: () => removeHistory(it.id) } : null,
  ].filter(Boolean);
}

function progressOf(it) {
  const hst = HIST.get(it.id);
  if (hst && hst.len > 0 && hst.pos > 5) return Math.min(1, hst.pos / hst.len);
  return it.progress || 0;
}

function thumbHTML(it, opt = {}) {
  const p = progressOf(it);
  const dur = it.live ? `<span class="dur live">${ic('live', 'sm').replace('class="i sm"', 'class="i sm" style="width:12px;height:12px;display:inline;vertical-align:-2px"')} 실시간</span>`
    : it.upcoming ? '<span class="dur up">예정</span>' : it.duration ? `<span class="dur">${esc(it.duration)}</span>` : '';
  const hov = opt.noHov ? '' : `<div class="hov"><button data-a="later" class="${LATER.has(it.id) ? 'done' : ''}">${ic(LATER.has(it.id) ? 'check' : 'later')}<span class="tip">나중에 볼 동영상</span></button><button data-a="deck">${ic('deck')}<span class="tip">멀티뷰에 추가</span></button></div>`;
  return `<div class="thumb">${thumbImg(it)}${it.anim && S.hoverPreview !== false ? `<img class="anim" data-src="${esc(it.anim)}">` : ''}${dur}${p > 0.01 ? `<div class="prog"><i style="width:${p * 100}%"></i></div>` : ''}${hov}</div>`;
}

function statsLine(it) {
  return [it.views, it.published].filter(Boolean).map(esc).join(' • ');
}

function bindCard(el, it) {
  remember(it); el._item = it;
  el.addEventListener('click', (e) => {
    const a = e.target.closest('[data-a]');
    if (a) {
      e.stopPropagation();
      const act = a.dataset.a;
      // 아이폰: 카드를 한 번 누르면 나오는 [바로 보기]·[미리보기]·[멀티뷰]
      const ib = window.TDiOS && a.closest('.iosBar');
      if (ib) {
        if (act === 'later') { // 나중에 볼 동영상 (버튼 줄은 그대로)
          toggleLater(it);
          a.classList.toggle('done', LATER.has(it.id)); a.innerHTML = ic(LATER.has(it.id) ? 'check' : 'later', 'sm');
          return;
        }
        if (act === 'snd') { // 미리보기 소리 (버튼 줄은 그대로)
          Preview.muted = !(Preview.muted !== false);
          a.innerHTML = ic(Preview.muted ? 'volOff' : 'volHigh', 'sm');
          return;
        }
        ib.remove();
        if (act === 'go') { Preview.stop(); openVideo(it); }
        else if (act === 'pv') Promise.resolve(Preview.start(el, it)).catch(() => { }).then(() => { if (!Preview.v || Preview.el !== el) toast('미리보기를 할 수 없어요'); });
        else if (act === 'deck') Deck.add(it);
        return;
      }
      if (act === 'later') { toggleLater(it); a.classList.toggle('done', LATER.has(it.id)); a.innerHTML = ic(LATER.has(it.id) ? 'check' : 'later') + '<span class="tip">나중에 볼 동영상</span>'; }
      else if (act === 'deck') { Deck.add(it); }
      else if (act === 'pv') {
        a.classList.add('ld'); a.innerHTML = '<span class="pvSpin"></span>불러오는 중';
        Promise.resolve(Preview.start(el, it)).catch(() => { }).then(() => {
          if (a.isConnected && (!Preview.v || Preview.el !== el)) { a.innerHTML = '미리보기를 할 수 없어요'; setTimeout(() => a.remove(), 1500); }
        });
      }
      else if (act === 'ch' && it.channelId) go('#/channel/' + it.channelId);
      else if (act === 'more') { const r = a.getBoundingClientRect(); popMenu(r.left - 160, r.bottom + 4, videoActions(it)); }
      return;
    }
    if (window.TDiOS && !bmActive() && el.querySelector('.thumb') && it.type !== 'channel' && it.type !== 'playlist' && it.type !== 'short' && !el.classList.contains('short')) {
      if (Preview.el === el) { Preview.stop(); openVideo(it); return; } // 미리보기 중에 누르면 바로 보기
      const had = el.querySelector('.iosBar');
      document.querySelectorAll('.iosBar').forEach(b => b.remove());
      if (had) return; // 버튼 밖을 다시 누르면 닫기
      const can = Preview.can(el, it);
      const pv = can ? `<button data-a="pv">${ic('tv', 'sm')}<span>미리보기</span></button>` : '';
      const snd = can ? `<button data-a="snd" class="iosSnd" title="미리보기 소리 켜기/끄기">${ic(Preview.muted !== false ? 'volOff' : 'volHigh', 'sm')}</button>` : '';
      el.querySelector('.thumb').appendChild(h(`<div class="iosBar"><div class="iosBtns"><button data-a="go">${ic('play', 'sm')}<span>바로 보기</span></button>${pv}</div>`
        + `<div class="iosSide"><button data-a="later" class="iosLater${LATER.has(it.id) ? ' done' : ''}" title="나중에 볼 동영상">${ic(LATER.has(it.id) ? 'check' : 'later', 'sm')}</button>`
        + `<button data-a="deck" class="iosDeck" title="멀티뷰에 추가">${ic('deck', 'sm')}</button>${snd}</div></div>`));
      return;
    }
    openVideo(it);
  });
  el.addEventListener('contextmenu', (e) => {
    e.preventDefault();
    // 안드로이드: 길게 누르기 = 설정에 따라 미리보기(기본) 또는 메뉴
    if (window.TDAndroid && S.longPress !== 'menu' && Preview.can(el, it)) {
      if (Preview.el === el) Preview.stop(); else Preview.start(el, it);
      return;
    }
    popMenu(e.clientX, e.clientY, videoActions(it));
  });
  // TV 리모컨: 잠깐 머물면 미리보기, 확인 길게 = 메뉴
  if (window.TVNav && TVNav.on) {
    el._tvPreview = () => { if (Preview.can(el, it) && Preview.el !== el) Preview.start(el, it); };
    el._tvLeave = () => { if (Preview.el === el) Preview.stop(); };
    el._tvMenu = () => { const r = el.getBoundingClientRect(); popMenu(r.left + Math.min(r.width / 2, 120), r.top + Math.min(r.height / 2, 160), videoActions(it)); };
  }
  let t = null;
  let t2 = null;
  el.addEventListener('mouseenter', () => {
    if (window.TDiOS) return; // 아이폰: 손가락 터치도 마우스 올리기로 와서 첫 터치에 [미리보기] 버튼이 생겨 버림
    t = setTimeout(() => {
      if (!bmActive()) fetch('/api/prep?id=' + it.id).catch(() => { }); // 브라우저 모드는 유튜브 플레이어가 받음 (요청을 줄임)
      const an = el.querySelector('img.anim');
      if (an && !an.src && S.hoverPreview !== false) { an.onload = () => an.classList.add('ok'); an.src = an.dataset.src; }
    }, 300);
    // 잠깐(0.25초) 머물면 썸네일 가운데에 [미리보기] 버튼 (누르면 소리 없이 미리 재생)
    t2 = setTimeout(() => {
      const th = el.querySelector('.thumb');
      if (!th || th.querySelector('.pvBtn') || !Preview.can(el, it)) return;
      const b = h(`<button class="pvBtn" data-a="pv" title="이 영상을 여기서 미리 보기">${ic('play', 'sm')}미리보기</button>`);
      th.appendChild(b); requestAnimationFrame(() => b.classList.add('on'));
    }, 250);
  });
  el.addEventListener('mouseleave', () => {
    clearTimeout(t); clearTimeout(t2);
    el.querySelectorAll('.pvBtn').forEach(b => b.remove());
    if (Preview.el === el) Preview.stop();
  });
  el.draggable = true;
  el.addEventListener('dragstart', (e) => { e.dataTransfer.setData('application/x-tubedeck', JSON.stringify(plainItem(it))); e.dataTransfer.effectAllowed = 'copy'; });
  return el;
}

// 채널 회원 전용 영상 표시 (유튜브처럼 초록 별 + "회원 전용")
function mbrTag(it) { return it && it.members ? `<div class="mbrTag">${ic('mbrStar')}회원 전용</div>` : ''; }
// 오프라인 저장한 영상 표시
function offTag(it) { return it && typeof Offline !== 'undefined' && Offline.st[it.id] === 'done' ? `<div class="offTag">${ic('download')}오프라인 저장됨</div>` : ''; }

function videoCard(it) {
  const el = h(`<div class="card">
    ${thumbHTML(it)}
    <div class="meta">
      ${it.avatar ? `<img class="av" data-a="ch" loading="lazy" src="${esc(it.avatar)}">` : ''}
      <div class="mt">
        <div class="ttl" title="${esc(it.title)}">${esc(it.title)}</div>
        ${it.channel ? `<div class="ch" data-a="ch">${esc(it.channel)}${it.verified ? vfIcon() : ''}</div>` : ''}
        <div class="st">${statsLine(it)}</div>${mbrTag(it)}${offTag(it)}
        ${(it.badges || []).length ? `<div class="badges">${it.badges.map(b => `<span class="bd">${esc(b)}</span>`).join('')}</div>` : ''}
      </div>
      <button class="ibtn sm" data-a="more" style="width:32px;height:32px;margin-right:-8px">${ic('more')}</button>
    </div></div>`);
  return bindCard(el, it);
}

function videoRow(it) {
  const el = h(`<div class="row">
    ${thumbHTML(it)}
    <div class="mt">
      <div class="ttl">${esc(it.title)}</div>
      <div class="st">${statsLine(it)}</div>${mbrTag(it)}${offTag(it)}
      ${it.channel ? `<div class="ch" data-a="ch">${it.avatar ? `<img class="av" src="${esc(it.avatar)}" loading="lazy">` : ''}${esc(it.channel)}${it.verified ? vfIcon() : ''}</div>` : ''}
      ${it.desc ? `<div class="desc">${esc(it.desc)}</div>` : ''}
      ${(it.badges || []).length || it.live ? `<div class="badges">${it.live ? '<span class="bd live">실시간</span>' : ''}${(it.badges || []).map(b => `<span class="bd">${esc(b)}</span>`).join('')}</div>` : ''}
    </div>
    <button class="ibtn sm" data-a="more" style="flex:none">${ic('more')}</button></div>`);
  return bindCard(el, it);
}

function compactRow(it, opt = {}) {
  const el = h(`<div class="cRow${opt.cur ? ' cur' : ''}">
    ${opt.idx !== undefined ? `<div class="idx">${opt.cur ? ic('play', 'sm') : opt.idx + 1}</div>` : ''}
    ${thumbHTML(it, { noHov: opt.noHov })}
    <div class="mt"><div class="ttl">${esc(it.title)}</div>
    ${it.channel ? `<div class="ch" data-a="ch">${esc(it.channel)}${it.verified ? vfIcon() : ''}</div>` : ''}
    <div class="st">${statsLine(it)}</div>${mbrTag(it)}${offTag(it)}</div></div>`);
  if (opt.onClick) {
    remember(it);
    el.addEventListener('click', (e) => { if (e.target.closest('[data-a]')) return; e.stopPropagation(); opt.onClick(); }, true);
  }
  return bindCard(el, it);
}

function shortCard(it) {
  const el = h(`<div class="short">${thumbHTML(it)}<div class="ttl">${esc(it.title)}</div><div class="st">${esc(it.views || '')}</div></div>`);
  return bindCard(el, Object.assign(it, { type: 'short' }));
}

function channelRow(it) {
  const sub = isSubscribed(it.id);
  const el = h(`<div class="chanRow"><div class="big"><img src="${esc(it.thumb)}" loading="lazy"></div>
    <div class="mt"><div class="nm">${esc(it.title)}${it.verified ? vfIcon() : ''}</div>
    <div class="st">${[it.handle, it.subs, it.count].filter(Boolean).map(esc).join(' • ')}</div>
    ${it.desc ? `<div class="desc">${esc(it.desc)}</div>` : ''}</div>
    <button class="btn ${sub ? '' : 'white'} subBtn">${sub ? ic('check') + '구독 중' : '구독'}</button></div>`);
  el.onclick = (e) => {
    if (e.target.closest('.subBtn')) { e.stopPropagation(); toggleSub({ id: it.id, title: it.title, avatar: it.thumb, handle: it.handle }, e.target.closest('.subBtn')); return; }
    go('#/channel/' + it.id);
  };
  return el;
}

function playlistCard(it, row) {
  const el = h(`<div class="${row ? 'row' : 'card'}">
    <div class="thumb plThumb"><img loading="lazy" src="${esc(it.thumb || '')}"><div class="stack">${ic('playlist')}<span>${esc(it.count || '재생목록')}</span></div></div>
    <div class="${row ? 'mt' : 'meta'}"><div class="mt"><div class="ttl">${esc(it.title)}</div>
    <div class="st">${esc([it.channel, it.desc].filter(Boolean).join(' • '))}</div>
    <div class="st plLink" style="font-weight:600;margin-top:6px">전체 재생목록 보기</div></div></div></div>`);
  // 믹스: 유튜브처럼 누르면 바로 첫 영상부터 재생 (오른쪽에 믹스 목록). [전체 재생목록 보기]는 목록 화면
  const mix = String(it.id || '').startsWith('RD') && it.first;
  el.onclick = (e) => {
    if (mix && !e.target.closest('.plLink')) { openVideo({ id: it.first, type: 'video' }, { list: it.id }); return; }
    go('#/playlist/' + it.id + (it.first ? '?v=' + it.first : ''));
  };
  return el;
}

// 결과 목록을 화면에 넣기: 쇼츠는 가로 줄로 묶음
function renderItems(container, items, mode = 'grid', state = {}) {
  items = (items || []).filter(it => allowed(it));
  const shorts = items.filter(i => i.type === 'short');
  let shelfDone = state.shelfDone;
  let count = 0;
  for (const it of items) {
    if (it.type === 'short') continue;
    let el;
    if (it.type === 'channel') el = mode === 'grid' ? channelCardSmall(it) : channelRow(it);
    else if (it.type === 'playlist') el = playlistCard(it, mode === 'list');
    else el = mode === 'list' ? videoRow(it) : videoCard(it);
    if (it.type === 'channel' && mode === 'grid') el.style.gridColumn = 'auto';
    if (it.type === 'channel' && mode === 'cards') el.style.gridColumn = '1/-1'; // 좁은 화면 검색: 채널은 한 줄 전체
    container.appendChild(el);
    count++;
    if (!shelfDone && shorts.length >= 3 && count === (mode === 'grid' ? 8 : 4)) {
      container.appendChild(shortsShelf(shorts, mode)); shelfDone = true;
    }
  }
  if (!shelfDone && shorts.length >= 1) { container.appendChild(shortsShelf(shorts, mode)); shelfDone = true; }
  state.shelfDone = shelfDone;
}

function channelCardSmall(it) {
  const el = h(`<div class="card" style="text-align:center;padding-top:10px"><img src="${esc(it.thumb)}" style="width:130px;height:130px;border-radius:50%;object-fit:cover;background:var(--surface3)"><div class="ttl" style="margin-top:10px">${esc(it.title)}</div><div class="st">${esc(it.subs || '')}</div></div>`);
  el.onclick = () => go('#/channel/' + it.id);
  return el;
}

function shortsShelf(shorts, mode) {
  const sec = h(`<div class="shelf" style="grid-column:1/-1"><h3>${ic('shorts')}Shorts<button class="btn sm ghost" style="margin-left:auto">Shorts 넘겨 보기 ${ic('chevR', 'sm')}</button></h3><div class="hscroll"></div></div>`);
  sec.querySelector('h3 .btn').onclick = () => go('#/shorts/' + shorts[0].id);
  const hs = sec.querySelector('.hscroll');
  shorts.forEach(s => hs.appendChild(shortCard(s)));
  return sec;
}

function skeletonGrid(n = 12) {
  const g = h('<div class="grid"></div>');
  for (let i = 0; i < n; i++) g.appendChild(h(`<div class="card skc"><div class="thumb"><div class="sk"></div></div><div class="meta"><div class="av sk"></div><div class="mt"><div class="sk skl" style="width:90%"></div><div class="sk skl" style="width:60%"></div></div></div></div>`));
  return g;
}

function emptyBox(icon, title, msg, btn) {
  const el = h(`<div class="empty">${ic(icon)}<h2>${esc(title)}</h2><div>${msg || ''}</div></div>`);
  if (btn) { const b = h(`<button class="btn pri" style="margin-top:18px">${esc(btn.label)}</button>`); b.onclick = btn.fn; el.appendChild(b); }
  return el;
}

// 인터넷·서버 연결 문제는 알아보기 쉬운 말로 (원래 문구는 작게)
function netProblem(e) {
  const m = String((e && e.message) || e || '');
  return !!(e && e.timeout) || !navigator.onLine || /deadline exceeded|Client\.Timeout|i\/o timeout|no such host|connection refused|network is unreachable|connection reset|Failed to fetch|NetworkError|dial tcp|lookup |EOF|TLS handshake|응답 시간이 초과|인터넷에 연결할 수 없/i.test(m);
}
function errorBox(e, retry) {
  if (netProblem(e)) {
    const msg = navigator.onLine ? '유튜브 서버에 연결하지 못했습니다. 인터넷 연결을 확인한 뒤 다시 시도해 주세요.' : '인터넷에 연결되어 있지 않습니다. 연결되면 자동으로 다시 불러옵니다.';
    const box = emptyBox('error', '연결할 수 없습니다', esc(msg) + `<div class="st" style="margin-top:8px;font-size:12px;opacity:.6">${esc((e && e.message) || e || '')}</div>`, retry ? { label: '다시 시도', fn: retry } : null);
    // 인터넷 없이도 볼 수 있는 오프라인 보관함으로 바로
    if (!window.__REMOTE && location.hash.indexOf('#/offline') !== 0) {
      const b = h(`<button class="btn" style="margin:18px 0 0 8px">${ic('offline')}오프라인 보관함</button>`); b.onclick = () => go('#/offline'); box.appendChild(b);
    }
    return box;
  }
  return emptyBox('error', '불러오지 못했습니다', esc(e.message || e), retry ? { label: '다시 시도', fn: retry } : null);
}
// 인터넷이 끊기고 다시 연결될 때
window.addEventListener('offline', () => toast('인터넷 연결이 끊겼습니다', { err: true }));
window.addEventListener('online', () => {
  toast('인터넷에 다시 연결됐습니다');
  if (document.querySelector('#main .empty .btn.pri') && typeof route === 'function') route(); // 연결 문제로 못 불러온 화면이면 다시
});

// 무한 스크롤
function infinite(parent, loader) {
  const sentinel = h('<div class="more"><div class="spinner"></div></div>');
  parent.appendChild(sentinel);
  let busy = false, done = false;
  const io = new IntersectionObserver(async (ents) => {
    if (!ents[0].isIntersecting || busy || done) return;
    busy = true;
    try { const more = await loader(); if (!more) { done = true; sentinel.remove(); io.disconnect(); } }
    catch (e) { sentinel.innerHTML = ''; const b = h('<button class="btn">더 불러오기</button>'); b.onclick = () => { sentinel.innerHTML = '<div class="spinner"></div>'; busy = false; io.observe(sentinel); }; sentinel.appendChild(b); io.unobserve(sentinel); }
    busy = false;
    // 화면이 아직 차지 않았으면 계속
    if (!done && sentinel.isConnected) { const r = sentinel.getBoundingClientRect(); if (r.top < innerHeight + 400) { io.unobserve(sentinel); io.observe(sentinel); } }
  }, { root: $('#main'), rootMargin: '900px' });
  io.observe(sentinel);
  return { stop() { done = true; io.disconnect(); sentinel.remove(); } };
}

function copyText(t) {
  // 안드로이드 앱: 기기 클립보드로 직접 (앱 안 화면에서는 브라우저 복사가 막힐 때가 있음)
  if (window.TDAndroid && TDAndroid.copy) { try { TDAndroid.copy(t); toast('주소를 복사했어요'); return; } catch (e) { } }
  navigator.clipboard.writeText(t).then(() => toast('복사했습니다'), () => toast('복사하지 못했습니다', { err: true }));
}

// ---------- 보관함 동작 ----------
async function toggleLater(it) {
  if (LATER.has(it.id)) {
    LATER.delete(it.id);
    await API.del('/api/lib/later?id=' + it.id).catch(() => { });
    toast('나중에 볼 동영상에서 뺐습니다');
  } else {
    const v = plainItem(it); v.thumb = v.thumb || hq(it.id);
    LATER.set(it.id, v);
    await API.send('/api/lib/later', v).catch(() => { });
    toast('나중에 볼 동영상에 저장했습니다', { action: '보기', onAction: () => go('#/later') });
  }
  updateSideCounts();
}
async function removeHistory(id) {
  HIST.delete(id);
  await API.del('/api/lib/history?id=' + id).catch(() => { });
  toast('시청 기록에서 삭제했습니다');
  if (location.hash.startsWith('#/history')) route(true);
}
function isSubscribed(id) { return LSUBS.some(s => s.id === id) || GSUBS.some(s => s.id === id); }
function setSubBtn(btn, on) { if (!btn) return; btn.classList.toggle('white', !on); btn.innerHTML = on ? ic('check') + '구독 중' : ic('bell') + '구독'; }
// 로그인했으면 YouTube 계정에 구독/취소, 아니면 이 PC에 구독
async function toggleSub(ch, btn, cur, done) {
  if (ACCT.loggedIn) {
    const now = cur !== undefined ? cur : GSUBS.some(s => s.id === ch.id);
    const doIt = async () => {
      try { await API.send('/api/act/sub', { ID: ch.id, On: !now }); }
      catch (e) { toast('구독 변경 실패: ' + e.message, { err: true }); return now; }
      if (!now) { GSUBS = [{ id: ch.id, title: ch.title, avatar: ch.avatar }].concat(GSUBS.filter(s => s.id !== ch.id)); toast(`'${ch.title}' 채널을 구독했습니다`); }
      else { GSUBS = GSUBS.filter(s => s.id !== ch.id); LSUBS = LSUBS.filter(s => s.id !== ch.id); API.del('/api/lib/subs?id=' + ch.id).catch(() => { }); toast(`'${ch.title}' 구독을 취소했습니다`); }
      setSubBtn(btn, !now); renderSideSubs();
      if (btn) btn.dataset.on = !now ? '1' : '0';
      if (done) done(!now);
      return !now;
    };
    if (now) { confirmBox('구독을 취소할까요?', `YouTube 계정에서 '${ch.title}' 채널 구독을 취소합니다.`, '구독 취소', doIt); return now; }
    return doIt();
  }
  const local = LSUBS.some(s => s.id === ch.id);
  if (GSUBS.some(s => s.id === ch.id) && !local) { toast('YouTube 계정에서 구독 중인 채널입니다'); return; }
  if (local) {
    LSUBS = LSUBS.filter(s => s.id !== ch.id);
    await API.del('/api/lib/subs?id=' + ch.id).catch(() => { });
    toast(`'${ch.title}' 구독을 취소했습니다`);
  } else {
    LSUBS.push(ch);
    await API.send('/api/lib/subs', ch).catch(() => { });
    toast(`'${ch.title}' 채널을 구독했습니다 (${THIS_DEV})`, { action: '구독 피드', onAction: () => go('#/subs') });
  }
  setSubBtn(btn, isSubscribed(ch.id));
  renderSideSubs();
}

// ---------- 라우터 ----------
const viewCache = new Map(); // hash → {el, scroll}
let curView = null, curHash = '', navBack = false;
function go(hash) { if (location.hash === hash) route(true); else location.hash = hash; }
window.addEventListener('popstate', () => { navBack = true; });
window.addEventListener('hashchange', () => route());

function parseHash() {
  const raw = location.hash.slice(1) || '/home';
  const [path, qs] = raw.split('?');
  const parts = path.split('/').filter(Boolean).map(decodeURIComponent);
  return { parts, q: new URLSearchParams(qs || ''), raw };
}

// 브라우저 모드에서 TubeDeck 모드 기능 화면을 열었을 때 (주소로 바로 들어온 경우 등)
function tdOnlyPage(v, name) {
  const b = emptyBox('info', name + '은(는) TubeDeck 모드 기능이에요', '지금은 브라우저 모드(유튜브 플레이어)예요. TubeDeck 모드로 바꾸면 쓸 수 있어요.');
  const btn = h(`<button class="btn pri" style="margin-top:14px">TubeDeck 모드로 바꾸기</button>`);
  btn.onclick = () => setPlayMode(false).then(() => route(true));
  b.appendChild(btn); v.appendChild(b);
}
async function route(force) {
  const { parts, q, raw } = parseHash();
  const name = parts[0] || 'home';
  const main = $('#main');
  closeMenus(); hideSuggest();
  // 떠나는 화면 보관 (뒤로 가기 때 그대로 복원)
  if (curView && curHash && curView.dataset.cache === '1') {
    viewCache.set(curHash, { el: curView, scroll: main.scrollTop, at: Date.now() });
    if (viewCache.size > 10) viewCache.delete(viewCache.keys().next().value);
  }
  if (curView) curView.remove();
  const back = navBack; navBack = false;
  curHash = raw;

  if (name === 'miniwin') { v0MiniWin(parts[1], q); return; }
  document.body.classList.toggle('watching', name === 'watch');
  document.body.classList.toggle('deckOn', name === 'deck');
  document.body.classList.remove('sideOpen');
  main.classList.toggle('deckMode', name === 'deck');
  $$('#side .nav').forEach(n => n.classList.toggle('on', n.dataset.go === '#/' + name || (name === 'home' && n.dataset.go === '#/home')));

  // 영상 보기를 떠나면 미니 플레이어로
  if (name !== 'tv' || !parts[1]) TV.leave();
  if (name !== 'lv') LV.leave();
  if (name !== 'watch') Watch.leave(name === 'deck' || name === 'shorts' || (name === 'tv' && !!parts[1]) || name === 'lv');
  if (name !== 'deck') Deck.unmount();
  if (name !== 'shorts') Shorts.leave();
  if (name !== 'search') $('#q').value = '';

  const cached = viewCache.get(raw);
  if (cached && back && !force && name !== 'watch' && name !== 'deck') {
    viewCache.delete(raw);
    curView = cached.el; main.appendChild(curView);
    requestAnimationFrame(() => { main.scrollTop = cached.scroll; });
    return;
  }
  const v = h('<div class="view"></div>');
  curView = v; main.appendChild(v); main.scrollTop = 0;
  v.dataset.cache = '1';
  try {
    switch (name) {
      case 'home': await Views.home(v, q); break;
      case 'search': await Views.search(v, q); break;
      case 'channel': await Views.channel(v, parts[1], q); break;
      case 'playlist': await Views.playlist(v, parts[1], q); break;
      case 'watch': v.className = 'view full'; v.dataset.cache = '0'; await Watch.show(v, parts[1], q); break;
      case 'subs': await Views.subs(v, q); break;
      case 'channels': await Views.channels(v); break;
      case 'later': await Views.later(v, q); break;
      case 'liked': await Views.liked(v); break;
      case 'history': await Views.history(v, q); break;
      case 'playlists': await Views.playlists(v, q); break;
      case 'mylist': v.dataset.cache = '0'; await Views.mylist(v, parts[1]); break;
      case 'queue': v.dataset.cache = '0'; await Views.queue(v); break;
      case 'offline': v.dataset.cache = '0'; await Views.offline(v); break;
      case 'find': v.dataset.cache = '0'; await Views.find(v, q); break;
      case 'local': v.dataset.cache = '0'; await LV.home(v); break;
      case 'lv': v.dataset.cache = '0'; await LV.show(v, parts[1], q); break;
      case 'tv': if (parts[1]) { v.dataset.cache = '0'; await TV.show(v, parts[1]); } else await TV.home(v); break;
      case 'deck': v.dataset.cache = '0'; if (bmActive()) { tdOnlyPage(v, '멀티뷰'); break; } v.className = 'view full'; Deck.mount(v); break;
      case 'shorts': v.dataset.cache = '0'; await Shorts.show(v, parts[1]); break;
      case 'settings': v.dataset.cache = '0'; await Views.settings(v); break;
      default: v.appendChild(emptyBox('info', '페이지를 찾을 수 없습니다', ''));
    }
  } catch (e) {
    console.error(e);
    if (v.isConnected) { v.innerHTML = ''; v.appendChild(errorBox(e, () => route(true))); }
  }
}

function v0MiniWin(id, q) {
  const main = $('#main');
  main.innerHTML = '';
  const v = h('<div class="view"></div>'); main.appendChild(v); curView = v;
  MiniWin.show(v, id, q);
}

function openVideo(it, opt = {}) {
  if (!it) return;
  if (TV.isTV(it.id)) return go('#/tv/' + it.id.slice(3));
  if (LV.isLV(it.id)) return LV.open(it.id, opt);
  if (it.type === 'channel') return go('#/channel/' + it.id);
  if (it.type === 'playlist') return go('#/playlist/' + it.id);
  remember(it);
  if (it.type === 'short' && !opt.t) return go('#/shorts/' + it.id);
  let hs = '#/watch/' + it.id;
  const p = new URLSearchParams();
  if (opt.t) p.set('t', Math.floor(opt.t));
  if (opt.list) p.set('list', opt.list);
  if ([...p].length) hs += '?' + p;
  go(hs);
}

// 홈 화면 구성 설정: 카테고리 줄(기본 보임), 이어서 보기(PC 기본 보임 · 안드로이드 앱 기본 숨김)
function homeShow(k) {
  if (k === 'homeCont' && window.TDAndroid) return S.homeCont === true;
  return S[k] !== false;
}

// ---------- 화면들 ----------
const Views = {
  // 홈
  async home(v, q) {
    const personal = ACCT.loggedIn && S.personalHome;
    v.innerHTML = '';
    const chips = h('<div class="chips"></div>');
    v.appendChild(chips); hScroll(chips);
    if (!homeShow('homeChips')) chips.style.display = 'none'; // 설정: 카테고리 줄 숨김
    const body = h('<div></div>'); v.appendChild(body);
    // 이어서 보기 (설정에서 끌 수 있음)
    const cont = homeShow('homeCont') ? [...HIST.values()].filter(x => x.len > 60 && x.pos > 20 && x.pos < x.len - 30).slice(0, 12) : [];
    let gridHolder = h('<div></div>');
    if (cont.length) {
      const sec = h(`<div class="shelf"><h3>${ic('history')}이어서 보기</h3><div class="hscroll"></div></div>`);
      const hs = sec.querySelector('.hscroll');
      cont.forEach(x => { const c = videoCard(Object.assign({ type: 'video' }, x)); c.style.width = '300px'; c.style.flex = 'none'; hs.appendChild(c); });
      body.appendChild(sec);
    }
    body.appendChild(gridHolder);
    const load = async (token) => {
      gridHolder.innerHTML = ''; gridHolder.appendChild(skeletonGrid());
      // 6초가 지나도 답이 없으면 기다리는 중이라고 알려 줌
      const slowT = setTimeout(() => { if (gridHolder.isConnected) gridHolder.prepend(h(`<div class="homeNote">${ic('info', 'sm')}유튜브 서버의 응답을 기다리는 중이에요… 인터넷 연결이 느리거나 끊겼을 수 있어요.</div>`)); }, 6000);
      let data, fellBack = false;
      const url = (guest) => '/api/home' + (token ? '?token=' + encodeURIComponent(token) + '&' : '?') + (guest ? 'guest=1' : '');
      try {
        if (personal && ACCT.loggedIn) {
          // 로그인한 홈이 10초 안에 안 오거나 실패하면 로그인 없이 (저장된 로그인이 막혔거나 서버가 느릴 때 계속 기다리지 않게)
          try { data = await API.get(url(false), { timeout: 8000 }); }
          catch (e) { if (!netProblem(e) && e.status !== 401 && e.status !== 502) throw e; data = await API.get(url(true), { timeout: 12000 }); fellBack = true; }
        } else data = await API.get(url(!personal), { timeout: 20000 });
      }
      catch (e) { clearTimeout(slowT); gridHolder.innerHTML = ''; gridHolder.appendChild(errorBox(e, () => load(token))); return; }
      clearTimeout(slowT);
      gridHolder.innerHTML = '';
      if (fellBack) gridHolder.appendChild(h(`<div class="homeNote">${ic('info', 'sm')}로그인한 계정으로 홈을 불러오지 못해, 로그인 없이 보여 드려요. <button class="btn sm ghost">다시 시도</button></div>`)).querySelector('button').onclick = () => load(token);
      if (data.chips && data.chips.length && !token) {
        chips.innerHTML = '';
        data.chips.forEach((c, i) => {
          const b = h(`<button class="chip${(c.selected || (i === 0 && !data.chips.some(x => x.selected))) ? ' on' : ''}">${esc(c.title)}</button>`);
          b.onclick = () => { $$('.chip', chips).forEach(x => x.classList.remove('on')); b.classList.add('on'); load(c.token); };
          chips.appendChild(b);
        });
      }
      const grid = h('<div class="grid"></div>'); gridHolder.appendChild(grid);
      if (!(data.items || []).length) { gridHolder.appendChild(emptyBox('home', '표시할 영상이 없습니다', '검색해서 영상을 찾아보세요')); return; }
      const st = {};
      renderItems(grid, data.items, 'grid', st);
      let tok = data.cont;
      if (tok) infinite(gridHolder, async () => {
        const d = await API.get(`/api/more?ep=${data.contEp || 'browse'}&token=` + encodeURIComponent(tok) + (data.auth ? '&auth=1' : ''));
        renderItems(grid, d.items, 'grid', st); tok = d.cont; return !!tok && d.items.length > 0;
      });
    };
    await load();
  },

  // 검색
  async search(v, q) {
    const query = q.get('q') || '';
    $('#q').value = query; $('#searchBox').classList.toggle('has', !!query);
    if (query) API.send('/api/lib/searches', { Q: query }).catch(() => { });
    const F = { type: q.get('type') || '', date: q.get('date') || '', dur: q.get('dur') || '', sort: q.get('sort') || '', feat: q.get('feat') || '' };
    const setF = (k, val) => { const p = new URLSearchParams(q); if (val) p.set(k, val); else p.delete(k); go('#/search?' + p); };
    const types = [['', '전체'], ['video', '동영상'], ['short', 'Shorts'], ['channel', '채널'], ['playlist', '재생목록'], ['live', '실시간']];
    const bar = h('<div class="filters"></div>');
    for (const [k, l] of types) {
      const on = k === 'live' ? F.feat.includes('live') : (F.type === k && !(k === '' && F.feat.includes('live')));
      const b = h(`<button class="chip${on ? ' on' : ''}">${l}</button>`);
      b.onclick = () => {
        const p = new URLSearchParams(q);
        if (k === 'live') { p.delete('type'); p.set('feat', 'live'); }
        else { p.delete('feat'); if (k) p.set('type', k); else p.delete('type'); }
        go('#/search?' + p);
      };
      bar.appendChild(b);
    }
    bar.appendChild(h('<div style="width:1px;height:22px;background:var(--line);margin:0 4px"></div>'));
    const dd = (label, key, opts) => {
      const cur = opts.find(o => o[0] === F[key]);
      const b = h(`<div class="dd"><button class="${F[key] ? 'set' : ''}">${esc(F[key] && cur ? cur[1] : label)}${ic('expandMore', 'sm')}</button></div>`);
      b.firstChild.onclick = (e) => { e.stopPropagation(); const r = b.getBoundingClientRect(); popMenu(r.left, r.bottom + 6, opts.map(o => ({ label: o[1], on: F[key] === o[0], fn: () => setF(key, o[0]) }))); };
      return b;
    };
    bar.appendChild(dd('업로드 날짜', 'date', [['', '전체 기간'], ['hour', '지난 1시간'], ['today', '오늘'], ['week', '이번 주'], ['month', '이번 달'], ['year', '올해']]));
    bar.appendChild(dd('길이', 'dur', [['', '전체'], ['short', '3분 미만'], ['medium', '3~20분'], ['long', '20분 초과']]));
    bar.appendChild(dd('정렬', 'sort', [['', '관련성'], ['date', '최신순'], ['views', '조회수순'], ['rating', '평점순']]));
    const featNow = F.feat.split(',').filter(Boolean);
    const featBtn = h(`<div class="dd"><button class="${featNow.filter(x => x !== 'live').length ? 'set' : ''}">${ic('tune', 'sm')}화질·자막${ic('expandMore', 'sm')}</button></div>`);
    featBtn.firstChild.onclick = (e) => {
      e.stopPropagation(); const r = featBtn.getBoundingClientRect();
      const tg = (f) => { const s = new Set(featNow); s.has(f) ? s.delete(f) : s.add(f); setF('feat', [...s].join(',')); };
      popMenu(r.left, r.bottom + 6, [['4k', '4K'], ['hd', 'HD'], ['hdr', 'HDR'], ['cc', '자막 있음']].map(([f, l]) => ({ label: l, on: featNow.includes(f), icon: featNow.includes(f) ? 'check' : null, fn: () => tg(f) })));
    };
    bar.appendChild(featBtn);
    v.appendChild(bar);
    // 좁은 화면(폰): 유튜브 앱처럼 큰 썸네일 카드 (가로 줄은 썸네일이 작고 글이 옆에 눌려 불편함)
    const cards = matchMedia('(max-width: 700px)').matches;
    const mode = cards ? 'cards' : 'list';
    const list = h(cards ? '<div class="grid srchCards"></div>' : '<div class="list"></div>');
    v.appendChild(list);
    if (!query) { list.appendChild(emptyBox('search', '검색어를 입력하세요', '')); return; }
    list.appendChild(skeletonGrid(6));
    const p = new URLSearchParams({ q: query });
    for (const k of ['type', 'date', 'dur', 'sort', 'feat']) if (F[k]) p.set(k, F[k]);
    const data = await API.get('/api/search?' + p);
    list.innerHTML = '';
    if (data.corrected) list.appendChild(h(`<div class="sub" style="color:var(--sub)">다음 검색어 결과: <b style="color:var(--text)">${esc(data.corrected)}</b></div>`));
    if (!data.items.length) { list.appendChild(emptyBox('search', '검색 결과가 없습니다', '다른 검색어나 필터를 써 보세요')); return; }
    const st = {};
    const isShort = F.type === 'short';
    if (isShort) { const g = h('<div class="hscroll" style="flex-wrap:wrap"></div>'); data.items.forEach(i => g.appendChild(shortCard(i))); list.appendChild(g); }
    else renderItems(list, data.items, mode, st);
    let tok = data.cont;
    if (tok) infinite(v, async () => {
      const d = await API.get('/api/search?token=' + encodeURIComponent(tok));
      if (isShort) { const g = list.querySelector('.hscroll'); d.items.forEach(i => g.appendChild(shortCard(i))); }
      else renderItems(list, d.items, mode, st);
      tok = d.cont; return !!tok && d.items.length > 0;
    });
  },

  // 채널
  async channel(v, id, q) {
    const tab = q.get('tab') || 'videos';
    const cq = q.get('q') || '';
    v.appendChild(skeletonGrid(8));
    const p = new URLSearchParams({ id, tab }); if (cq) p.set('q', cq);
    const data = await API.get('/api/channel?' + p);
    const c = data.channel;
    v.innerHTML = '';
    if (c.banner) v.appendChild(h(`<div class="banner" style="background-image:url('${esc(c.banner)}')"></div>`));
    const sub = isSubscribed(c.id);
    const head = h(`<div class="chHead"><img class="cav" src="${esc(c.avatar || '')}"><div style="min-width:0">
      <h1>${esc(c.title)}${c.verified ? vfIcon() : ''}</h1>
      <div class="st">${[c.handle, c.subs, c.videos].filter(Boolean).map(esc).join(' • ')}</div>
      ${c.desc ? `<div class="desc" title="눌러서 펼치기">${esc(c.desc)}</div>` : ''}
      <div class="acts"><button class="btn ${sub ? '' : 'white'} subBtn">${sub ? ic('check') + '구독 중' : ic('bell') + '구독'}</button>
      <button class="btn deckAll">${ic('deck')}최신 영상 멀티뷰로</button>
      <button class="btn ghost ytBtn">${ic('open')}유튜브</button></div></div></div>`);
    v.appendChild(head);
    const ds = head.querySelector('.desc'); if (ds) ds.onclick = () => { ds.style.webkitLineClamp = 'unset'; ds.style.whiteSpace = 'pre-wrap'; };
    head.querySelector('.subBtn').onclick = (e) => toggleSub({ id: c.id, title: c.title, avatar: c.avatar, handle: c.handle }, e.currentTarget);
    head.querySelector('.ytBtn').onclick = () => window.open('https://www.youtube.com/channel/' + c.id, '_blank');
    const tabs = h('<div class="tabs"></div>');
    const allTabs = (c.tabs && c.tabs.length ? c.tabs : [{ title: '동영상', token: 'videos' }, { title: 'Shorts', token: 'shorts' }, { title: '라이브', token: 'streams' }, { title: '재생목록', token: 'playlists' }]);
    for (const t of allTabs) {
      const b = h(`<button class="tab${t.token === tab ? ' on' : ''}">${esc(t.title)}</button>`);
      b.onclick = () => go(`#/channel/${c.id}?tab=${t.token}`);
      tabs.appendChild(b);
    }
    const ts = h(`<div class="tsearch">${ic('search', 'sm')}<input placeholder="채널에서 검색" value="${tab === 'search' ? esc(cq) : ''}"></div>`);
    ts.querySelector('input').onkeydown = (e) => { if (e.key === 'Enter' && e.target.value.trim()) go(`#/channel/${c.id}?tab=search&q=${encodeURIComponent(e.target.value.trim())}`); };
    tabs.appendChild(ts);
    v.appendChild(tabs);
    head.querySelector('.deckAll').onclick = () => {
      const vids = data.items.filter(i => i.type === 'video' && !i.upcoming).slice(0, 4);
      if (!vids.length) return toast('추가할 영상이 없습니다');
      vids.forEach(i => Deck.add(i, true)); toast(`${vids.length}개 영상을 멀티뷰에 넣었습니다`, { action: '열기', onAction: () => go('#/deck') });
    };
    if (data.chips && data.chips.length) {
      const chips = h('<div class="filters"></div>');
      data.chips.forEach(ch => {
        const b = h(`<button class="chip${ch.selected ? ' on' : ''}">${esc(ch.title)}</button>`);
        b.onclick = async () => {
          $$('.chip', chips).forEach(x => x.classList.remove('on')); b.classList.add('on');
          grid.innerHTML = ''; grid.appendChild(h('<div class="more" style="grid-column:1/-1"><div class="spinner"></div></div>'));
          if (inf) inf.stop();
          const d = await API.get('/api/channel?token=' + encodeURIComponent(ch.token));
          grid.innerHTML = ''; fill(d);
        };
        chips.appendChild(b);
      });
      v.appendChild(chips); hScroll(chips);
    }
    const isShorts = tab === 'shorts';
    const grid = h(isShorts ? '<div class="hscroll" style="flex-wrap:wrap;gap:18px 14px"></div>' : '<div class="grid"></div>');
    v.appendChild(grid);
    let inf = null;
    const fill = (d) => {
      const items = d.items.map(i => { if (!i.channel && i.type === 'video') { i.channel = c.title; i.channelId = c.id; i.avatar = c.avatar; } return i; });
      if (isShorts) items.forEach(i => grid.appendChild(shortCard(i)));
      else items.forEach(i => grid.appendChild(i.type === 'playlist' ? playlistCard(i) : i.type === 'short' ? shortCard(i) : i.type === 'channel' ? channelCardSmall(i) : videoCard(i)));
      let tok = d.cont;
      if (tok) inf = infinite(v, async () => {
        const dd = await API.get('/api/channel?token=' + encodeURIComponent(tok));
        dd.items.forEach(i => { if (!i.channel) { i.channel = c.title; i.channelId = c.id; i.avatar = c.avatar; } grid.appendChild(i.type === 'playlist' ? playlistCard(i) : i.type === 'short' ? shortCard(i) : videoCard(i)); });
        tok = dd.cont; return !!tok && dd.items.length > 0;
      });
    };
    if (!data.items.length) v.appendChild(emptyBox('info', '영상이 없습니다', ''));
    fill(data);
  },

  // 재생목록
  async playlist(v, id, q) {
    v.appendChild(skeletonGrid(6));
    const p = new URLSearchParams({ id }); if (q.get('v')) p.set('v', q.get('v'));
    const d = await API.get('/api/playlist?' + p);
    v.innerHTML = '';
    const page = h('<div class="plPage"></div>');
    const thumb = d.thumb || (d.items[0] && d.items[0].thumb) || (q.get('v') ? hq(q.get('v')) : '');
    const side = h(`<div class="plSide"><div class="thumb">${thumb ? `<img src="${esc(thumb)}">` : ''}</div><h1>${esc(d.title || '재생목록')}</h1>
      <div class="st"><b>${esc(d.owner || '')}</b></div><div class="st">${esc(d.stats || (d.items.length + '개 동영상'))}</div>
      <div class="acts"><button class="btn white playAll">${ic('play')}모두 재생</button><button class="btn deckAll">${ic('deck')}멀티뷰로</button></div>
      ${d.desc ? `<div class="desc">${esc(d.desc)}</div>` : ''}</div>`);
    const list = h('<div class="plList"></div>');
    page.appendChild(side); page.appendChild(list); v.appendChild(page);
    let all = d.items.filter(i => i.type === 'video');
    const add = (items, off) => items.forEach((it, i) => {
      const el = h(`<div class="row"><div class="idx">${off + i + 1}</div>${thumbHTML(it)}<div class="mt"><div class="ttl">${esc(it.title)}</div><div class="st">${esc([it.channel, it.views, it.published].filter(Boolean).join(' • '))}</div></div><button class="ibtn sm" data-a="more">${ic('more')}</button></div>`);
      el.addEventListener('click', (e) => { if (e.target.closest('[data-a]')) return; e.stopPropagation(); openVideo(it, { list: id }); }, true);
      list.appendChild(bindCard(el, it));
    });
    add(all, 0);
    if (!all.length) list.appendChild(emptyBox('info', id.startsWith('RD') ? '믹스 목록을 미리 불러오지 못했어요' : '영상이 없습니다',
      id.startsWith('RD') && q.get('v') ? '[모두 재생]을 누르면 첫 영상부터 재생하면서 믹스가 이어져요.' : ''));
    side.querySelector('.playAll').onclick = () => { if (all[0]) openVideo(all[0], { list: id }); else if (q.get('v')) openVideo({ id: q.get('v'), type: 'video' }, { list: id }); };
    side.querySelector('.deckAll').onclick = () => { const n = Math.min(Deck.max - Deck.count(), all.length, 4); all.slice(0, n).forEach(i => Deck.add(i, true)); toast(`${n}개 영상을 멀티뷰에 넣었습니다`, { action: '열기', onAction: () => go('#/deck') }); };
    let tok = d.cont;
    if (tok) infinite(v, async () => {
      const dd = await API.get('/api/playlist?token=' + encodeURIComponent(tok));
      const items = dd.items.filter(i => i.type === 'video');
      add(items, all.length); all = all.concat(items);
      tok = dd.cont; return !!tok && items.length > 0;
    });
  },

  // 구독
  async subs(v, q) {
    const mode = q.get('src') || (ACCT.loggedIn ? 'yt' : 'local');
    v.appendChild(h(`<div class="vh"><h1>구독</h1><div class="sp"></div><button class="btn manage">${ic('user')}채널 관리</button></div>`));
    v.querySelector('.manage').onclick = () => go('#/channels');
    const tabs = h('<div class="filters"></div>');
    const mk = (k, l) => { const b = h(`<button class="chip${mode === k ? ' on' : ''}">${l}</button>`); b.onclick = () => go('#/subs?src=' + k); tabs.appendChild(b); };
    mk('yt', 'YouTube 계정'); mk('local', `${THIS_DEV} 구독 (${LSUBS.length})`);
    v.appendChild(tabs);
    const box = h('<div></div>'); v.appendChild(box);
    if (mode === 'yt') {
      if (!ACCT.loggedIn) { box.appendChild(emptyBox('subs', '로그인하면 YouTube 구독 영상을 볼 수 있어요', `로그인하지 않아도 채널 페이지의 [구독] 버튼으로 ${THIS_DEV}에 구독해 둘 수 있습니다.`, { label: 'YouTube 로그인', fn: Login.open })); return; }
      box.appendChild(skeletonGrid());
      let d;
      try { d = await API.get('/api/feed?kind=subs'); } catch (e) { box.innerHTML = ''; box.appendChild(errorBox(e, () => route(true))); return; }
      box.innerHTML = '';
      const grid = h('<div class="grid"></div>'); box.appendChild(grid);
      const st = {}; renderItems(grid, d.items, 'grid', st);
      if (!d.items.length) box.appendChild(emptyBox('subs', '구독 영상이 없습니다', ''));
      let tok = d.cont;
      if (tok) infinite(box, async () => { const dd = await API.get('/api/feed?kind=subs&token=' + encodeURIComponent(tok)); renderItems(grid, dd.items, 'grid', st); tok = dd.cont; return !!tok && dd.items.length > 0; });
    } else {
      if (!LSUBS.length) { box.appendChild(emptyBox('subs', `${THIS_DEV}에 구독한 채널이 없습니다`, '채널 페이지나 영상 화면에서 [구독]을 누르면 로그인 없이도 새 영상을 모아 볼 수 있습니다.')); return; }
      box.appendChild(skeletonGrid());
      const d = await API.get('/api/localsubs');
      box.innerHTML = '';
      const grid = h('<div class="grid"></div>'); box.appendChild(grid);
      d.items.forEach(i => grid.appendChild(videoCard(i)));
    }
  },

  async channels(v) {
    v.appendChild(h(`<div class="vh"><h1>구독 채널</h1><span class="sub">${LSUBS.length + GSUBS.length}개</span></div>`));
    const list = h('<div class="list"></div>'); v.appendChild(list);
    const row = (c, src) => {
      const el = h(`<div class="chanRow" style="padding:10px 0"><div class="big" style="width:96px"><img src="${esc(c.avatar || '')}" style="width:64px;height:64px"></div><div class="mt"><div class="nm">${esc(c.title)}</div><div class="st">${src}</div></div>${src === `${THIS_DEV}` ? '<button class="btn subBtn">' + ic('check') + '구독 중</button>' : ''}</div>`);
      el.onclick = (e) => { if (e.target.closest('.subBtn')) { e.stopPropagation(); toggleSub(c, e.target.closest('.subBtn')); el.style.opacity = .4; return; } go('#/channel/' + c.id); };
      return el;
    };
    GSUBS.forEach(c => list.appendChild(row(c, 'YouTube 계정')));
    LSUBS.forEach(c => list.appendChild(row(c, `${THIS_DEV}`)));
    if (!LSUBS.length && !GSUBS.length) list.appendChild(emptyBox('subs', '구독한 채널이 없습니다', ''));
  },

  async later(v, q) {
    const mode = q.get('src') || 'local';
    v.appendChild(h(`<div class="vh"><h1>나중에 볼 동영상</h1><div class="sp"></div><button class="btn deckAll">${ic('deck')}멀티뷰로</button></div>`));
    const tabs = h('<div class="filters"></div>');
    const mk = (k, l) => { const b = h(`<button class="chip${mode === k ? ' on' : ''}">${l}</button>`); b.onclick = () => go('#/later?src=' + k); tabs.appendChild(b); };
    mk('local', `${THIS_DEV} (${LATER.size})`); mk('yt', 'YouTube 계정');
    v.appendChild(tabs);
    let items = [];
    const grid = h('<div class="grid"></div>');
    if (mode === 'local') {
      items = [...LATER.values()].map(x => Object.assign({ type: 'video' }, x));
      if (!items.length) v.appendChild(emptyBox('later', '저장한 영상이 없습니다', '영상 썸네일에 마우스를 올리고 시계 버튼을 누르면 여기에 모입니다.'));
      v.appendChild(grid); items.forEach(i => grid.appendChild(videoCard(i)));
    } else {
      if (!ACCT.loggedIn) { v.appendChild(emptyBox('later', '로그인이 필요합니다', '', { label: 'YouTube 로그인', fn: Login.open })); return; }
      v.appendChild(grid); grid.appendChild(h('<div class="more" style="grid-column:1/-1"><div class="spinner"></div></div>'));
      const d = await API.get('/api/feed?kind=later');
      grid.innerHTML = ''; items = d.items; renderItems(grid, items, 'grid', {});
      if (!items.length) v.appendChild(emptyBox('later', '목록이 비어 있습니다', ''));
    }
    v.querySelector('.deckAll').onclick = () => { const n = Math.min(4, items.length); items.slice(0, n).forEach(i => Deck.add(i, true)); if (n) toast(`${n}개 영상을 멀티뷰에 넣었습니다`, { action: '열기', onAction: () => go('#/deck') }); };
  },

  async liked(v) {
    v.appendChild(h(`<div class="vh"><h1>좋아요 표시한 동영상</h1></div>`));
    if (!ACCT.loggedIn) { v.appendChild(emptyBox('like', '로그인이 필요합니다', 'YouTube 계정에 로그인하면 좋아요 표시한 영상이 보입니다.', { label: 'YouTube 로그인', fn: Login.open })); return; }
    v.appendChild(skeletonGrid());
    const d = await API.get('/api/feed?kind=liked');
    v.lastChild.remove();
    const grid = h('<div class="grid"></div>'); v.appendChild(grid);
    renderItems(grid, d.items, 'grid', {});
    let tok = d.cont;
    if (tok) infinite(v, async () => { const dd = await API.get('/api/playlist?token=' + encodeURIComponent(tok)); renderItems(grid, dd.items, 'grid', {}); tok = dd.cont; return !!tok && dd.items.length > 0; });
  },

  async playlists(v, q) {
    const src = q.get('src') || 'pc';
    v.appendChild(h(`<div class="vh"><h1>내 재생목록</h1><div class="sp"></div>${src === 'pc' ? `<button class="btn pri nl">${ic('add')}새 재생목록</button>` : ''}</div>`));
    const tabs = h('<div class="filters"></div>');
    const mk = (k, l) => { const b = h(`<button class="chip${src === k ? ' on' : ''}">${l}</button>`); b.onclick = () => go('#/playlists?src=' + k); tabs.appendChild(b); };
    mk('pc', `${THIS_DEV}`); mk('yt', 'YouTube 계정');
    v.appendChild(tabs);
    if (src === 'yt') {
      if (!ACCT.loggedIn) { v.appendChild(emptyBox('playlist', '로그인이 필요합니다', `YouTube 계정의 재생목록은 로그인하면 보입니다. ${THIS_DEV} 재생목록은 로그인 없이 쓸 수 있습니다.`, { label: 'YouTube 로그인', fn: Login.open })); return; }
      v.appendChild(skeletonGrid());
      const d = await API.get('/api/feed?kind=playlists');
      v.lastChild.remove();
      const grid = h('<div class="grid"></div>'); v.appendChild(grid);
      d.items.forEach(i => grid.appendChild(i.type === 'playlist' ? playlistCard(i) : videoCard(i)));
      if (!d.items.length) v.appendChild(emptyBox('playlist', '재생목록이 없습니다', ''));
      return;
    }
    v.querySelector('.nl').onclick = () => promptBox('새 재생목록', '재생목록 이름', '', '만들기', async (n) => { await API.send('/api/lib/lists', { Op: 'create', Name: n }); route(true); });
    const lists = await API.get('/api/lib/lists').catch(() => []);
    if (!lists.length) { v.appendChild(emptyBox('playlist', '아직 만든 재생목록이 없습니다', `영상 카드의 ⋮ 메뉴나 영상 화면의 [저장]으로 ${THIS_DEV} 재생목록에 담을 수 있습니다. 로그인하지 않아도 됩니다.`)); return; }
    const grid = h('<div class="grid"></div>'); v.appendChild(grid);
    for (const l of lists) {
      const th = l.items[0] ? (l.items[0].thumb || hq(l.items[0].id)) : '';
      const el = h(`<div class="card"><div class="thumb plThumb">${th ? `<img loading="lazy" src="${esc(th)}">` : ''}<div class="stack">${ic('playlist')}<span>${l.items.length}개</span></div></div>
        <div class="meta"><div class="mt"><div class="ttl">${esc(l.name)}</div><div class="st">${THIS_DEV} 재생목록</div><div class="st" style="font-weight:600;margin-top:6px">전체 재생목록 보기</div></div></div></div>`);
      el.onclick = () => go('#/mylist/' + l.id);
      grid.appendChild(el);
    }
  },

  async mylist(v, id) {
    const lists = await API.get('/api/lib/lists').catch(() => []);
    const l = lists.find(x => x.id === id);
    if (!l) { v.appendChild(emptyBox('playlist', '재생목록을 찾을 수 없습니다', '', { label: '내 재생목록', fn: () => go('#/playlists') })); return; }
    const items = l.items.map(x => Object.assign({ type: 'video' }, x));
    v.appendChild(h(`<div class="vh"><h1>${esc(l.name)}</h1><span class="st" style="margin-left:10px">${items.length}개 · ${THIS_DEV}</span><div class="sp"></div>
      <button class="btn pri pa">${ic('play')}모두 재생</button><button class="btn sf">${ic('shuffle')}섞어서</button><button class="btn dk">${ic('deck')}멀티뷰</button><button class="ibtn more">${ic('more')}</button></div>`));
    const playAll = (arr) => {
      if (!arr.length) return;
      Queue.list = arr.slice(1).map(plainItem).concat(Queue.list.filter(q => !arr.some(a => a.id === q.id))); Queue.save();
      openVideo(arr[0]);
      if (arr.length > 1) toast(`나머지 ${arr.length - 1}개는 대기열에 넣었습니다`);
    };
    v.querySelector('.pa').onclick = () => playAll(items);
    v.querySelector('.sf').onclick = () => playAll(items.slice().sort(() => Math.random() - 0.5));
    v.querySelector('.dk').onclick = () => { const n = Math.min(Deck.max - Deck.count(), items.length); items.slice(0, n).forEach(i => Deck.add(i, true)); toast(n > 0 ? `${n}개 영상을 멀티뷰에 넣었습니다` : '멀티뷰가 가득 찼습니다', { action: '열기', onAction: () => go('#/deck') }); };
    v.querySelector('.more').onclick = (e) => {
      e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect();
      popMenu(r.right - 220, r.bottom + 4, [
        { icon: 'queue', label: '모두 대기열에 추가', fn: () => { Queue.addMany(items); toast(`대기열에 ${items.length}개를 넣었습니다`); } },
        { icon: 'download', label: '모두 오프라인 저장', fn: async () => { for (const it of items) await Offline.add(it); } },
        '-',
        { icon: 'edit', label: '이름 바꾸기', fn: () => promptBox('이름 바꾸기', '재생목록 이름', l.name, '바꾸기', async (n) => { await API.send('/api/lib/lists', { Op: 'rename', ID: l.id, Name: n }); route(true); }) },
        { icon: 'trash', label: '재생목록 삭제', fn: () => confirmBox('재생목록을 삭제할까요?', `'${l.name}' 재생목록을 ${THIS_DEV}에서 지웁니다. 영상 자체에는 영향이 없습니다.`, '삭제', async () => { await API.send('/api/lib/lists', { Op: 'delete', ID: l.id }); go('#/playlists'); }) },
      ]);
    };
    if (!items.length) { v.appendChild(emptyBox('playlist', '비어 있는 재생목록입니다', '영상 카드의 ⋮ 메뉴에서 [재생목록에 저장]을 눌러 담아 보세요.')); return; }
    const list = h('<div class="list"></div>'); v.appendChild(list);
    items.forEach((it, i) => {
      const row = videoRow(it);
      const ctl = h(`<div class="rowCtl"><button class="ibtn sm" data-a="up" title="위로">${ic('expandLess')}</button><button class="ibtn sm" data-a="dn" title="아래로">${ic('expandMore')}</button><button class="ibtn sm" data-a="rm" title="재생목록에서 빼기">${ic('close')}</button></div>`);
      ctl.querySelector('[data-a=rm]').onclick = async () => { await API.send('/api/lib/lists', { Op: 'remove', ID: l.id, Video: { id: it.id } }); row.remove(); items.splice(items.indexOf(it), 1); toast('재생목록에서 뺐습니다'); };
      const move = async (d) => {
        const k = items.indexOf(it), j = k + d; if (j < 0 || j >= items.length) return;
        [items[k], items[j]] = [items[j], items[k]];
        if (d < 0) list.insertBefore(row, row.previousElementSibling); else list.insertBefore(row.nextElementSibling, row);
        await API.send('/api/lib/lists', { Op: 'order', ID: l.id, Order: items.map(x => x.id) });
      };
      ctl.querySelector('[data-a=up]').onclick = () => move(-1);
      ctl.querySelector('[data-a=dn]').onclick = () => move(1);
      row.insertBefore(ctl, row.lastElementChild);
      list.appendChild(row);
    });
  },

  // 다른 프로그램(음악 플레이어)에서 '뮤직비디오 보기': 검색해서 첫 영상을 바로 재생
  async find(v, q) {
    const term = (q.get('q') || '').trim();
    v.appendChild(h(`<div class="empty"><div class="spinner"></div><h2>‘${esc(term)}’ 찾는 중…</h2></div>`));
    if (!term) { go('#/home'); return; }
    let d = null;
    try { d = await API.get('/api/search?type=video&q=' + encodeURIComponent(term)); } catch (e) { }
    const it = ((d && d.items) || []).find(x => x.type === 'video' && !x.live && allowed(x));
    if (it) { remember(it); location.replace('#/watch/' + it.id); }
    else location.replace('#/search?q=' + encodeURIComponent(term));
  },

  async queue(v) {
    v.appendChild(h(`<div class="vh"><h1>재생 대기열</h1><span class="st" style="margin-left:10px">${Queue.list.length}개</span><div class="sp"></div>${Queue.list.length ? `<button class="btn pri pn">${ic('play')}재생</button><button class="btn clr">${ic('trash')}비우기</button>` : ''}</div>`));
    if (!Queue.list.length) { v.appendChild(emptyBox('queue', '대기열이 비어 있습니다', '영상 카드의 ⋮ 메뉴에서 [다음에 재생]이나 [대기열에 추가]를 누르면 지금 영상이 끝난 뒤 차례로 재생합니다.')); return; }
    v.querySelector('.pn').onclick = () => Queue.playNext();
    v.querySelector('.clr').onclick = () => { Queue.clear(); route(true); };
    const list = h('<div class="list"></div>'); v.appendChild(list);
    Queue.list.forEach((x) => {
      const it = Object.assign({ type: 'video' }, x);
      const row = videoRow(it);
      const ctl = h(`<div class="rowCtl"><button class="ibtn sm" data-a="rm" title="대기열에서 빼기">${ic('close')}</button></div>`);
      ctl.querySelector('[data-a=rm]').onclick = () => { Queue.remove(it.id); row.remove(); };
      row.insertBefore(ctl, row.lastElementChild);
      list.appendChild(row);
    });
  },

  async offline(v) {
    v.appendChild(h(`<div class="vh"><h1>오프라인 보관함</h1><span class="st tot" style="margin-left:10px"></span><div class="sp"></div>${window.TDAndroid || window.__REMOTE ? '' : `<button class="btn exAll" title="저장된 영상을 모두 영상 제목 이름의 mp4로 복사">${ic('exportFile')}모두 내보내기</button>`}<button class="btn of">${ic('folder')}폴더 열기</button></div>`));
    let lastItems = [];
    const exAll = v.querySelector('.exAll');
    if (exAll) exAll.onclick = () => { const done = lastItems.filter(x => x.status === 'done'); if (!done.length) { toast('내보낼 저장본이 없습니다'); return; } Offline.export(done); };
    v.appendChild(h(`<div class="note" style="margin:0 0 16px">${ic('info', 'sm')} ${window.TDAndroid ? '저장한 영상은 인터넷이 없어도 TubeDeck 안에서 재생돼요. 앱 전용 저장 공간에 고른 화질로 저장하고, 앱을 켜 둔 동안 받아요. 앱을 지우면 함께 지워져요.' : '저장한 영상은 인터넷이 없어도 TubeDeck 안에서 재생됩니다. 저장 위치는 [위치 바꾸기]나 설정에서 원하는 드라이브·폴더로 바꿀 수 있습니다.'}</div>`));
    v.querySelector('.of').onclick = () => fetch('/api/openfolder?which=offline', { method: 'POST' });
    const loc = h(`<div class="offLoc">${ic('folder', 'sm')}<span class="p"></span><button class="btn sm ch">위치 바꾸기</button></div>`);
    v.insertBefore(loc, v.querySelector('.note'));
    const drawLoc = async () => { try { const d = await OfflineDir.info(); loc.querySelector('.p').textContent = `저장 위치: ${d.dir}` + (d.free ? `  ·  남은 공간 ${OfflineDir.fmtSize(d.free)}` : ''); } catch (e) { } };
    drawLoc();
    loc.querySelector('.ch').onclick = () => OfflineDir.change(() => { drawLoc(); rows.forEach(r => r.remove()); rows.clear(); draw(); });
    const list = h('<div class="list offList"></div>'); v.appendChild(list);
    const rows = new Map();
    const fmtSize = (b) => b > 1e9 ? (b / 1e9).toFixed(2) + 'GB' : b > 0 ? Math.round(b / 1e6) + 'MB' : '';
    const draw = async () => {
      if (!v.isConnected) return false;
      let d; try { d = await API.get('/api/offline'); } catch (e) { return true; }
      const items = (d.items || []).sort((a, b) => b.at - a.at);
      Offline.st = Object.fromEntries(items.map(x => [x.id, x.status]));
      lastItems = items;
      v.querySelector('.tot').textContent = items.length ? `${items.length}개 · ${fmtSize(d.total)}` : '';
      let wb = v.querySelector('.offWait');
      if (d.wait && items.some(x => x.status === 'queued')) {
        if (!wb) { wb = h(`<div class="note offWait" style="margin:0 0 14px"></div>`); list.before(wb); }
        wb.innerHTML = d.wait === 'wifi' ? `${ic('info', 'sm')} Wi-Fi에 연결되면 받기 시작해요. 모바일 데이터로 받으려면 → <button class="btn sm cellGo">모바일 데이터로도 받기</button>` : `${ic('info', 'sm')} 인터넷에 연결되면 받기 시작해요.`;
        const cg = wb.querySelector('.cellGo'); if (cg) cg.onclick = () => confirmBox('모바일 데이터로도 받을까요?', '앞으로 Wi-Fi가 아닐 때도 오프라인 저장을 받아요. 데이터 요금이 나올 수 있어요. 설정 › 편의 기능에서 다시 바꿀 수 있어요.', '모바일 데이터로도 받기', async () => { await saveSettings({ offWifiOnly: false }); Offline.reportNet(); draw(); });
      } else if (wb) wb.remove();
      if (!items.length) { list.innerHTML = ''; list.appendChild(emptyBox('offline', '보관한 영상이 없습니다', '영상 카드의 ⋮ 메뉴나 영상 화면의 ⋮ 메뉴에서 [오프라인 저장]을 누르세요.')); rows.clear(); return false; }
      const emp = list.querySelector('.empty'); if (emp) emp.remove();
      let active = false;
      for (const it of items) {
        let r = rows.get(it.id);
        if (!r) {
          r = h(`<div class="row offRow"><div class="thumb"><img loading="lazy" src="/offline/${it.id}.jpg" onerror="this.src='${hq(it.id)}'"><span class="dur"></span></div>
            <div class="mt"><div class="ttl">${esc(it.title || it.id)}</div><div class="st ch">${esc(it.channel || '')}</div><div class="ost"></div><div class="obar"><i></i></div></div>
            <div class="oActs"><button class="btn sm pz" title="멈춤">${ic('pause')}<span>멈춤</span></button><button class="btn sm rs" title="이어 받기">${ic('play')}<span>이어 받기</span></button>${window.TDAndroid || window.__REMOTE ? '' : `<button class="btn sm exp" title="내보내기: 영상 제목 이름의 mp4로 복사 (보관함에도 그대로 남음)">${ic('exportFile')}<span>내보내기</span></button>`}<button class="ibtn sm del" title="삭제">${ic('trash')}</button></div></div>`);
          r.onclick = (e) => {
            if (e.target.closest('.del')) { e.stopPropagation(); confirmBox('저장한 영상을 삭제할까요?', `'${it.title}' 오프라인 저장 파일을 지웁니다.`, '삭제', async () => { await API.del('/api/offline?id=' + it.id); r.remove(); rows.delete(it.id); draw(); }); return; }
            if (e.target.closest('.retry')) { e.stopPropagation(); Offline.add(it).then(draw); return; }
            if (e.target.closest('.exp')) { e.stopPropagation(); Offline.export([it]); return; }
            if (e.target.closest('.pz')) { e.stopPropagation(); Offline.pause(it.id, true).then(draw); return; }
            if (e.target.closest('.rs')) { e.stopPropagation(); Offline.pause(it.id, false).then(draw); return; }
            if (r.dataset.st === 'done') openVideo({ id: it.id, type: 'video', title: it.title, channel: it.channel, thumb: '/offline/' + it.id + '.jpg' });
          };
          rows.set(it.id, r); list.appendChild(r);
        }
        r.dataset.st = it.status;
        const ex = r.querySelector('.exp'); if (ex) ex.style.display = it.status === 'done' ? '' : 'none';
        r.querySelector('.pz').style.display = it.status === 'queued' || it.status === 'downloading' ? '' : 'none';
        r.querySelector('.rs').style.display = it.status === 'paused' ? '' : 'none';
        r.querySelector('.dur').textContent = it.duration || '';
        const st = r.querySelector('.ost'), bar = r.querySelector('.obar');
        if (it.status === 'done') { st.innerHTML = `<span class="okTag">${ic('check', 'sm')}저장됨</span> ${it.height ? it.height + 'p · ' : ''}${fmtSize(it.size)}`; bar.style.display = 'none'; }
        else if (it.status === 'paused') { const pc = Math.min(100, (it.progress || 0) * 100); st.innerHTML = `<span class="pzTag">${ic('pause', 'sm')}멈춤</span> ${Math.floor(pc)}%` + (it.q ? ` · ${it.q}p` : '') + ''; bar.style.display = ''; bar.firstChild.style.width = pc + '%'; bar.classList.add('paused'); }
        else if (it.status === 'error') { st.innerHTML = `<span class="errTag">실패</span> ${esc(it.err || '')} <button class="btn sm retry">다시 시도</button>`; bar.style.display = 'none'; }
        else { active = true; bar.classList.remove('paused'); const pc = Math.min(100, (it.progress || 0) * 100); st.textContent = it.status === 'queued' ? (d.wait === 'wifi' ? 'Wi-Fi 기다리는 중' : d.wait === 'net' ? '인터넷 기다리는 중' : '대기 중…') + (it.q ? ` · ${it.q}p` : '') : `받는 중 ${Math.floor(pc)}%` + (it.q ? ` · ${it.q}p` : ''); bar.style.display = ''; bar.firstChild.style.width = pc + '%'; }
      }
      for (const [id, r] of rows) if (!items.some(x => x.id === id)) { r.remove(); rows.delete(id); }
      return active;
    };
    const loop = async () => { const again = await draw(); if (v.isConnected) setTimeout(loop, again ? 1200 : 6000); };
    loop();
  },

  async history(v, q) {
    const mode = q.get('src') || 'local';
    v.appendChild(h(`<div class="vh"><h1>시청 기록</h1><div class="sp"></div>${mode === 'local' ? `<button class="btn clr">${ic('trash')}전체 삭제</button>` : ''}</div>`));
    const tabs = h('<div class="filters"></div>');
    const mk = (k, l) => { const b = h(`<button class="chip${mode === k ? ' on' : ''}">${l}</button>`); b.onclick = () => go('#/history?src=' + k); tabs.appendChild(b); };
    mk('local', `${THIS_DEV}`); mk('yt', 'YouTube 계정');
    v.appendChild(tabs);
    if (mode === 'yt') {
      if (!ACCT.loggedIn) { v.appendChild(emptyBox('history', '로그인이 필요합니다', '', { label: 'YouTube 로그인', fn: Login.open })); return; }
      v.appendChild(skeletonGrid());
      const d = await API.get('/api/feed?kind=history');
      v.lastChild.remove();
      const list = h('<div class="list"></div>'); v.appendChild(list);
      let sec = null;
      for (const it of d.items) {
        if (it.section && it.section !== sec) { sec = it.section; list.appendChild(h(`<h3 style="margin:14px 0 0">${esc(sec)}</h3>`)); }
        list.appendChild(it.type === 'short' ? shortCard(it) : videoRow(it));
      }
      let tok = d.cont;
      if (tok) infinite(v, async () => { const dd = await API.get('/api/feed?kind=history&token=' + encodeURIComponent(tok)); dd.items.forEach(it => list.appendChild(videoRow(it))); tok = dd.cont; return !!tok && dd.items.length > 0; });
      return;
    }
    v.querySelector('.clr').onclick = () => confirmBox('시청 기록을 모두 지울까요?', `${THIS_DEV}에 저장된 시청 기록과 이어 보기 위치가 지워집니다. 되돌릴 수 없습니다.`, '모두 삭제', async () => {
      await API.del('/api/lib/history'); HIST.clear(); route(true);
    });
    const items = await API.get('/api/lib/history');
    if (!items || !items.length) { v.appendChild(emptyBox('history', '시청 기록이 없습니다', S.history ? '' : '설정에서 시청 기록 저장이 꺼져 있습니다.')); return; }
    const list = h('<div class="list"></div>'); v.appendChild(list);
    const now = new Date(); const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime() / 1000;
    const bucket = (t) => t >= today ? '오늘' : t >= today - 86400 ? '어제' : t >= today - 6 * 86400 ? '이번 주' : t >= today - 30 * 86400 ? '이번 달' : '이전';
    let sec = null;
    for (const x of items) {
      const b = bucket(x.at);
      if (b !== sec) { sec = b; list.appendChild(h(`<h3 style="margin:14px 0 0">${b}</h3>`)); }
      const it = Object.assign({ type: 'video' }, x);
      const row = videoRow(it);
      list.appendChild(row);
    }
  },

  async settings(v) {
    v.className = 'view set';
    await refreshState();
    let wm = {}; try { wm = await (await fetch('/api/winmenu', { cache: 'no-store' })).json(); } catch (e) { }
    const sel = (key, opts) => `<select data-k="${key}">${opts.map(([val, l]) => `<option value="${val}"${String(S[key]) === String(val) ? ' selected' : ''}>${l}</option>`).join('')}</select>`;
    const sw = (key) => `<div class="tog2${S[key] ? ' on' : ''}" data-sw="${key}"><div class="sw"></div></div>`;
    const bo = ' bmDep' + (bmActive() ? ' bmOff' : ''); // 브라우저 모드에서는 유튜브 플레이어가 정하는 것
    const qOpts = [['auto', '자동 (창 크기에 맞춤)'], ['2160', '2160p (4K)'], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p'], ['480', '480p'], ['360', '360p']];
    const cats = Object.entries(SB_NAMES);
    v.innerHTML = `<div class="vh"><h1>설정</h1></div>
    <div class="setCard"><h2>계정</h2><div class="acctArea"></div>
      ${window.__REMOTE ? '' : `<div class="setRow"><div class="sl"><b>다른 기기로 로그인 보내기 (6자리 숫자)</b><span>${THIS_DEV}에 저장된 YouTube 계정 전부와 방송사(MBC·SBS) 로그인을 같은 Wi-Fi의 TV·폰 TubeDeck 앱으로 넘깁니다. 받는 기기에서 숫자만 넣으면 돼요.</span></div><button class="btn xpSend">${ic('lock', 'sm')}숫자 보기</button></div>`}
      ${window.TDAndroid || window.TDiOS ? `<div class="setRow"><div class="sl"><b>다른 기기에서 로그인 받기</b><span>같은 Wi-Fi의 PC나 폰 TubeDeck에서 [숫자 보기]를 누른 뒤, 여기서 그 6자리 숫자를 넣으면 계정이 넘어와요. (구글 로그인은 앱 안에서 직접 할 수 없어요)</span></div><button class="btn pri xpRecv">${ic('download', 'sm')}받기</button></div>` : ''}
      ${window.__REMOTE || window.TDAndroid ? '' : `<div class="setRow xferRow"><div class="sl"><b>안드로이드 앱으로 로그인 보내기</b><span>${THIS_DEV}에 로그인한 YouTube 계정과 방송사(MBC·SBS) 로그인을 같은 Wi-Fi의 TubeDeck 안드로이드 앱으로 넘깁니다. 폰 카메라로 QR을 찍으면 돼요.</span></div><button class="btn xferBtn">${ic('phone', 'sm')}QR 보기</button></div>`}
    </div>
    <div class="setCard"><h2>재생</h2>
      ${window.__REMOTE || (window.TDAndroid && !phoneBM()) ? '' : phoneBM() ? `<div class="setRow"><div class="sl"><b>브라우저 모드 (유튜브 플레이어)</b><span>켜면 영상을 유튜브 공식 플레이어로 보고, 광고는 앱이 막아요. 봇 확인에 거의 걸리지 않아요. 멀티뷰·소리만 듣기·화질 고르기·구간 분석 같은 TubeDeck 모드 기능은 끄면(TubeDeck 모드) 보여요.</span></div>${sw('browserMode')}</div>` : `<div class="setRow"><div class="sl"><b>브라우저 모드 (Brave)</b><span>${S._brave ? '켜면 TubeDeck 창을 평소 쓰는 Brave 로 열고, 영상은 유튜브 공식 플레이어로 봐요. 광고는 Brave 가 막고 봇 확인에 거의 걸리지 않아요. 멀티뷰·녹화·장면 저장·소리만 듣기·화질 고르기 같은 TubeDeck 모드 기능은 끄면(TubeDeck 모드) 보여요.' + (S.browserMode && !navigator.brave ? ' <b style="color:#ffb648">지금 창은 Brave 가 아니에요 → [창 다시 열기]</b>' : '') : 'Brave 브라우저가 깔려 있으면 쓸 수 있어요 (brave.com). 지금은 TubeDeck 모드로 재생해요.'}</span></div>${S._brave ? sw('browserMode') + (S.browserMode && !navigator.brave ? '<button class="btn sm bmReopen">창 다시 열기</button>' : '') : ''}</div>`}
      <div class="setRow${bo}"><div class="sl"><b>기본 화질</b><span>자동은 창 크기와 화면 배율에 맞춰 고릅니다. 끊기면 자동으로 낮춥니다.</span></div>${sel('quality', qOpts)}</div>
      <div class="setRow${bo}"><div class="sl"><b>코덱 우선순위</b><span>H.264는 가장 가볍고 호환성이 좋습니다. AV1은 같은 화질에서 데이터를 덜 씁니다.</span></div>${sel('codec', [['auto', '자동'], ['avc1', 'H.264 우선 (가벼움)'], ['av01', 'AV1 우선 (고효율)']])}</div>
      <div class="setRow"><div class="sl"><b>다음 영상 자동 재생</b><span>영상이 끝나면 5초 뒤 다음 추천 영상(또는 재생목록 다음 영상)을 재생합니다.</span></div>${sw('autoplay')}</div>
      <div class="setRow"><div class="sl"><b>로그인 정보 함께 보내기</b><span>켜 두면 일반 브라우저처럼, 로그인한 구글 계정 정보를 영상 요청에 처음부터 함께 보내요. 유튜브가 '로그인하여 봇이 아님을 확인'으로 막는 곳에서도 기다림 없이 열려요. 로그인하지 않았으면 그대로예요. 끄면 영상은 로그인 없이만 요청해요.</span></div>${sw('loginSend')}</div>
      ${window.TDiOS ? `<div class="setRow"><div class="sl"><b>아이폰 재생 방식</b><span>웹 재생기(기본): 화질 바꾸기·실시간 따라잡기·재생 정보 · 아이폰 재생기: 불러오기가 자꾸 실패할 때 (다음 영상부터)</span></div>${sel('iosPlayer', [['web', '웹 재생기'], ['native', '아이폰 재생기']])}</div>` : ''}
      <div class="setRow${bo}"><div class="sl"><b>실시간 방송 따라가는 거리</b><span>자동: 방송자가 정한 지연 설정(보통·짧게·아주 짧게)에 맞춰 실제 방송에 가깝게 · 안정 우선: 넉넉하게 뒤에서(끊김 가장 적음) · 최대한 가깝게: 끊김이 늘 수 있음</span></div>${sel('liveMode', [['auto', '자동'], ['stable', '안정 우선'], ['close', '최대한 가깝게']])}</div>
      <div class="setRow${bo}"><div class="sl"><b>실시간 방송 자동 따라잡기</b><span>늦어지면 살짝 빠르게(1.05배, 소리 높낮이는 그대로) 틀어 따라잡고, 30초 넘게 늦으면 최신 장면으로 건너뜁니다. 일부러 되감아 보는 중에는 따라잡지 않습니다.</span></div>${sw('liveCatch')}</div>
      <div class="setRow${bo}"><div class="sl"><b>네트워크에 맞춰 자동 조정</b><span>실시간 방송이 자주 끊기면 조금 뒤로 물러나 덜 끊기게 하고, 네트워크가 다시 좋아지면 점점 가깝게 돌아옵니다.</span></div>${sw('liveAdapt')}</div>
      <div class="setRow${bo}"><div class="sl"><b>늦은 시간 표시</b><span>늦어지면 ● 실시간 자리에 −15초처럼 숫자로 보여 줍니다. 끄면 색으로만(빨강: 실시간 · 회색: 늦음, 누르면 따라잡기). 지연·목표 거리·네트워크 조정 같은 자세한 값은 영상의 ⚙ › 재생 정보에 늘 보입니다.</span></div>${sw('liveLag')}</div>
      <div class="setRow"><div class="sl"><b>이어서 보기</b><span>보다 만 영상을 다시 열면 멈춘 곳부터 재생합니다.</span></div>${sw('resume')}</div>
      ${window.TDAndroid ? `<div class="setRow"><div class="sl"><b>미리보기</b><span>썸네일에서 소리 없이 미리 재생합니다. 아래 진행 막대를 누르거나 밀어서 원하는 곳으로 옮길 수 있습니다. (오른쪽 아래 버튼으로 소리 켜기)</span></div>${sw('hoverPreview')}</div>
      <div class="setRow"><div class="sl"><b>썸네일 길게 누르기</b><span>미리보기: 그 자리에서 미리 재생 · 메뉴: 나중에 볼 동영상·공유 같은 메뉴</span></div>${sel('longPress', [['preview', '미리보기'], ['menu', '메뉴']])}</div>
      <div class="setRow"><div class="sl"><b>다른 화면으로 가도 계속 재생</b><span>영상을 보다가 홈·구독 같은 다른 화면으로 가면, 보던 영상을 화면 구석의 작은 화면으로 이어서 재생합니다. 앱은 그대로 쓸 수 있어요. 작은 화면은 끌어서 옮기고, 두 번 누르면 크게/작게. 끄면 영상을 닫습니다.</span></div>${sw('miniOnLeave')}</div>
      <div class="setRow"><div class="sl"><b>홈 버튼을 누르면 작은 창(PIP)으로</b><span>재생 중에 폰의 홈(가운데 ○) 버튼을 누르면 다른 앱 위에 작은 창으로 띄웁니다. 끄면(기본) 다른 앱처럼 뒤로 가서 소리는 계속 나오고, 알림창·잠금 화면에서 조작할 수 있어요.</span></div>${sw('autoPip')}</div>`
      : `<div class="setRow"><div class="sl"><b>미리보기 버튼</b><span>썸네일에 마우스를 잠시 올려 두면 가운데에 [미리보기] 버튼이 나타납니다. 누르면 소리 없이 미리 재생하고, 썸네일 밖으로 마우스를 옮기면 멈춥니다. 아래 진행 막대를 누르거나 끌어서 원하는 곳으로 옮길 수 있습니다. (오른쪽 아래 버튼으로 소리 켜기)</span></div>${sw('hoverPreview')}</div>
      <div class="setRow"><div class="sl"><b>다른 화면으로 가도 계속 재생</b><span>영상을 보다가 홈·구독 같은 다른 화면으로 가면, 보던 영상을 화면 구석의 작은 플레이어로 이어서 재생합니다. 작은 플레이어는 끌어서 옮기고, 두 번 클릭하면 크게/작게. 끄면 영상을 닫습니다.</span></div>${sw('miniOnLeave')}</div>`}
    </div>
    <div class="setCard"><h2>홈 화면</h2>
      <div class="setRow"><div class="sl"><b>카테고리 줄</b><span>홈 맨 위의 추천·음악·실시간… 줄을 보입니다.</span></div><div class="tog2${homeShow('homeChips') ? ' on' : ''}" data-hs="homeChips"><div class="sw"></div></div></div>
      <div class="setRow"><div class="sl"><b>이어서 보기</b><span>보다 만 영상을 홈 위쪽에 모아 보입니다.</span></div><div class="tog2${homeShow('homeCont') ? ' on' : ''}" data-hs="homeCont"><div class="sw"></div></div></div>
    </div>
    <div class="setCard"><h2>편의 기능</h2>
      <div class="setRow${bo}"><div class="sl"><b>음량 평준화</b><span>영상마다 다른 소리 크기를 비슷하게 맞춥니다. 큰 소리는 줄이고 작은 소리는 조금 키웁니다.</span></div>${sw('normalize')}</div>
      <div class="setRow"><div class="sl"><b>소리만 듣기로 재생</b><span>화면 없이 소리만 받아 데이터와 PC 부담을 줄입니다. (실시간 방송은 가장 낮은 화질로 받고 화면만 끔) 영상 화면의 설정(⚙)에서 바로 켜고 끌 수 있습니다.</span></div>${sw('audioOnly')}</div>
      <div class="setRow"><div class="sl"><b>새 영상·라이브 시작 알림</b><span>구독 채널에 새 영상이 올라오거나 라이브가 시작되면 Windows 알림으로 알려 줍니다. (10분마다 확인)</span></div>${sw('notify')}</div>
      <div class="setRow"><div class="sl"><b>장면 저장 폴더</b><span>영상 화면에서 S 키를 누르면 지금 장면을 사진 › TubeDeck 폴더에 저장합니다.</span></div><button class="btn snapF">${ic('folder')}열기</button></div>
      ${wm.supported ? `<div class="setRow"><div class="sl"><b>Windows 11: 오른쪽 클릭하면 바로 전체 메뉴</b><span>켜면 탐색기에서 오른쪽 클릭하자마자 TubeDeck·MineMusicPlayer 메뉴가 보여요. 끄면 [추가 옵션 표시] 안에 들어가요. 바꾼 뒤 [지금 적용]을 누르거나 다음에 로그인하면 적용돼요.</span></div><div style="display:flex;gap:8px;align-items:center;flex:none"><button class="btn wmGo" style="display:none">지금 적용</button><div class="tog2${wm.on ? ' on' : ''}" data-wm="1"><div class="sw"></div></div></div></div>` : ''}
      <div class="setRow"><div class="sl"><b>오프라인 보관함</b><span>오프라인 저장한 영상은 인터넷 없이 앱 안에서 재생됩니다.</span></div><button class="btn offV">${ic('offline')}보관함</button></div>
      <div class="setRow"><div class="sl"><b>오프라인 저장 화질</b><span>매번 묻기: 저장할 때마다 화질을 고릅니다. 화질을 정해 두면 묻지 않고 그 화질 이하로 받습니다.</span></div>${sel('offQuality', [['ask', '매번 묻기'], ['360', '낮음 (360p)'], ['480', '중간 (480p)'], ['720', '높음 (720p)'], ['1080', '풀 HD (1080p)']])}</div>
      ${window.TDAndroid ? `<div class="setRow"><div class="sl"><b>Wi-Fi에서만 오프라인 저장</b><span>모바일 데이터에 연결되어 있으면 받지 않고 기다렸다가 Wi-Fi에 연결되면 받습니다. 받는 중에 모바일 데이터로 바뀌면 멈춥니다.</span></div>${sw('offWifiOnly')}</div>` : ''}
      <div class="setRow"><div class="sl"><b>오프라인 보관 위치</b><span class="offDirP">확인 중…</span></div><div style="display:flex;gap:8px;flex:none"><button class="btn offDef" style="display:none">기본 위치로</button><button class="btn offCh">${ic('folder')}바꾸기</button></div></div>
    </div>
    <div class="setCard sideCard"><h2>왼쪽 메뉴</h2>
      <div class="setRow"><div class="sl"><b>보일 메뉴</b><span>눌러서 켜고 끕니다. 켜진(색칠된) 항목만 왼쪽 메뉴에 보입니다. 숨겨도 기능과 데이터는 그대로이고, 주소나 다른 화면에서 들어가면 그대로 열립니다.<br>왼쪽 메뉴 항목을 오른쪽 클릭해서 바로 숨길 수도 있습니다. [실시간 TV]를 끄면 멀티뷰 목록의 [TV] 탭도 숨겨집니다.</span>
        <div class="filters sideTog" style="margin:10px 0 0">${SIDE_ITEMS.map(it => `<button class="chip${sideHidden(it[0]) ? '' : ' on'}" data-side="${it[0]}">${ic(it[2], 'sm')}${it[3]}</button>`).join('')}</div></div>
        <button class="btn sideAll" style="flex:none">${ic('refresh', 'sm')}모두 보이기</button></div>
    </div>
    <div class="setCard"><h2>숨기기</h2>
      <div class="setRow"><div class="sl"><b>숨긴 채널</b><span>영상 카드의 ⋮ 메뉴에서 [이 채널 추천에서 숨기기]로 추가합니다.</span><div class="filters blkCh" style="margin:10px 0 0"></div></div></div>
      <div class="setRow"><div class="sl"><b>숨길 단어</b><span>제목에 이 단어가 들어간 영상을 숨깁니다.</span><div class="filters blkW" style="margin:10px 0 0"></div></div><div class="wordAdd"><input placeholder="단어 입력 후 Enter" maxlength="30"></div></div>
    </div>
    <div class="setCard"><h2>멀티뷰</h2>
      <div class="setRow${bo}"><div class="sl"><b>칸별 최대 화질</b><span>여러 영상을 동시에 볼 때 각 칸의 화질 상한입니다. 낮추면 기기와 네트워크(데이터) 부담이 줄어듭니다. 칸마다 ⚙ › 화질에서 따로 바꿀 수도 있어요.</span></div>${sel('deckQuality', [['auto', '자동 (칸 크기에 맞춤)'], ['1080', '1080p'], ['720', '720p'], ['480', '480p'], ['360', '360p']])}</div>
    </div>
    <div class="setCard"><h2>자막</h2>
      <div class="setRow${bo}"><div class="sl"><b>자막 자동으로 켜기</b><span>영상에 아래 언어 자막이 있으면 켜서 재생합니다.</span></div>${sw('captions')}</div>
      <div class="setRow${bo}"><div class="sl"><b>자막 언어</b></div>${sel('captionLang', [['ko', '한국어'], ['en', '영어'], ['ja', '일본어'], ['zh', '중국어']])}</div>
      <div class="setRow${bo}"><div class="sl"><b>소리 언어</b><span>여러 언어로 들을 수 있는 영상(더빙)에서 먼저 고를 언어. 그 언어가 없으면 원래 언어로 나옵니다.</span></div>${sel('audioLang', [['ko', '한국어'], ['orig', '원래 언어'], ['en', '영어'], ['ja', '일본어'], ['zh', '중국어']])}</div>
    </div>
    <div class="setCard"><h2>협찬·광고성 구간 건너뛰기</h2>
      <div class="setRow"><div class="sl"><b>자동으로 건너뛰기</b><span>SponsorBlock 공개 데이터로 영상 속 협찬 구간 등을 건너뜁니다. 진행 막대에 색으로 표시됩니다.</span></div>${sw('sponsor')}</div>
      <div class="setRow"><div class="sl"><b>건너뛸 구간</b><div class="filters sbCats" style="margin:10px 0 0">${cats.map(([k, l]) => `<button class="chip${(S.sponsorCats || []).includes(k) ? ' on' : ''}" data-cat="${k}">${l}</button>`).join('')}</div></div></div>
    </div>
    <div class="setCard"><h2>기록</h2>
      <div class="setRow"><div class="sl"><b>시청 기록 저장</b><span>${THIS_DEV}에만 저장됩니다. 이어 보기와 진행 표시에 쓰입니다.</span></div>${sw('history')}</div>
      <div class="setRow"><div class="sl"><b>시청 기록 지우기</b></div><button class="btn clrH">${ic('trash')}지우기</button></div>
      <div class="setRow"><div class="sl"><b>검색 기록 지우기</b></div><button class="btn clrS">${ic('trash')}지우기</button></div>
    </div>
    <div class="setCard"><h2>정보</h2>
      <div class="setRow"><div class="sl"><b>${esc(tdVerLine())}</b><span>© octopusy · 재생 도구 yt-dlp ${esc(TOOLS.version || '-')} · ${esc(TOOLS.status || '')}</span></div><button class="btn upd">${ic('refresh')}재생 도구 업데이트</button></div>
      <div class="setRow"><div class="sl"><b>단축키</b><span>영상: Space/K 재생·멈춤 · ←/→ 5초 · J/L 10초 · ↑/↓ 볼륨 · M 음소거 · F 전체 화면 · T 극장 모드 · C 자막 · I 작은 창 · Shift+N 다음 · 0~9 위치 이동<br>R 구간 반복 · S 장면 저장<br>멀티뷰: 1~9 그 칸 소리 · Space 모두 재생/멈춤 · A 소리 모드 전환<br>어디서나: / 검색</span></div></div>
    </div>`;
    if (window.TDAndroid && window.TVNav) { // 화면 모양 (TV)
      const info = [...v.querySelectorAll('.setCard')].pop(), tr = TVNav.row('sl');
      if (tr && info) { const card = h('<div class="setCard"><h2>화면</h2></div>'); card.appendChild(tr); info.before(card); }
    }
    const xb = v.querySelector('.xferBtn'); if (xb) xb.onclick = () => Xfer.open();
    const xps = v.querySelector('.xpSend'); if (xps) xps.onclick = () => XPin.send();
    const bmr = v.querySelector('.bmReopen'); if (bmr) bmr.onclick = async () => { try { await API.send('/api/reopen', {}); setTimeout(() => window.close(), 1500); } catch (e) { toast(e.message, { err: true }); } };
    const xpr = v.querySelector('.xpRecv'); if (xpr) xpr.onclick = () => XPin.recv();
    $$('select[data-k]', v).forEach(s => s.onchange = () => saveSettings({ [s.dataset.k]: s.value }));
    $$('[data-hs]', v).forEach(t => t.onclick = () => {
      const k = t.dataset.hs, val = !homeShow(k); t.classList.toggle('on', val); saveSettings({ [k]: val }); viewCache.clear();
    });
    $$('[data-sw]', v).forEach(t => t.onclick = () => {
      const k = t.dataset.sw; const val = !S[k]; t.classList.toggle('on', val); saveSettings({ [k]: val });
      if (k === 'personalHome') viewCache.clear();
      if (k === 'autoPip') try { TDAndroid.setAutoPip(val); } catch (e) { }
      if (k === 'normalize' && Watch.player) Watch.player.applyGain();
      if (k === 'browserMode') { // 창(Brave·Edge)과 재생 방식이 바뀜 → 설정 화면을 새로 그리고, 창이 맞지 않으면 다시 열기를 권함
        // 저장(saveSettings)이 끝나기 전에 설정을 다시 읽으면 예전 값으로 돌아가 두 번 눌러야 했음 → 다시 읽지 않고, 화면도 다시 그리지 않음 (번쩍·맨 위로 가던 것)
        setPlayMode(val, true);
        $$('.setRow.bmDep', v).forEach(r => r.classList.toggle('bmOff', val && bmCapable()));
        if (!window.TDAndroid && val !== !!navigator.brave) confirmBox(val ? 'Brave 창으로 다시 열까요?' : '기본 창(Edge)으로 다시 열까요?', val ? '브라우저 모드는 Brave 창에서 써요. 지금 창을 닫고 Brave 로 다시 열어요.' : '브라우저 모드를 껐어요. 지금 창을 닫고 기본 창으로 다시 열어요.', '다시 열기', async () => { await API.send('/api/reopen', {}); setTimeout(() => window.close(), 1500); });
      }
      if (k === 'notify' && val && 'Notification' in window && Notification.permission === 'default') Notification.requestPermission();
    });
    $$('.sideTog [data-side]', v).forEach(b => b.onclick = () => { const k = b.dataset.side; const hide = !sideHidden(k); setSideHidden(k, hide); b.classList.toggle('on', !hide); });
    v.querySelector('.sideAll').onclick = () => { saveSettings({ sideHide: [], showTV: true }); renderSide(); if (Deck.root) Deck.renderDTabs(); $$('.sideTog [data-side]', v).forEach(b => b.classList.add('on')); $$('#side .nav').forEach(n => n.classList.toggle('on', n.dataset.go === '#/settings')); toast('왼쪽 메뉴를 모두 보이게 했습니다'); };
    if (/[?&]sec=side/.test(location.hash)) setTimeout(() => { const c = v.querySelector('.sideCard'); if (c) { c.scrollIntoView({ block: 'center' }); c.classList.add('flash'); } }, 50);
    const wmT = v.querySelector('[data-wm]');
    if (wmT) {
      wmT.onclick = () => {
        const on = !wmT.classList.contains('on'); wmT.classList.toggle('on', on);
        fetch('/api/winmenu', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ On: on }) });
        v.querySelector('.wmGo').style.display = '';
      };
      v.querySelector('.wmGo').onclick = () => {
        if (!confirm('탐색기를 다시 시작해서 바로 적용할까요?\n열린 탐색기 창과 작업 표시줄이 잠깐 사라졌다가 돌아와요.')) return;
        fetch('/api/winmenu', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Apply: true }) });
        v.querySelector('.wmGo').style.display = 'none';
      };
    }
    v.querySelector('.snapF').onclick = () => fetch('/api/openfolder?which=snap', { method: 'POST' });
    v.querySelector('.offV').onclick = () => go('#/offline');
    const drawOffDir = async () => {
      try {
        const d = await OfflineDir.info();
        v.querySelector('.offDirP').textContent = d.dir + (d.free ? `  ·  남은 공간 ${OfflineDir.fmtSize(d.free)}` : '') + (d.custom ? '' : '  (기본 위치)');
        v.querySelector('.offDef').style.display = d.custom ? '' : 'none';
      } catch (e) { }
    };
    drawOffDir();
    v.querySelector('.offCh').onclick = () => OfflineDir.change(drawOffDir);
    v.querySelector('.offDef').onclick = () => OfflineDir.reset(drawOffDir);
    const drawBlocks = () => {
      const bc = v.querySelector('.blkCh'), bw = v.querySelector('.blkW');
      bc.innerHTML = (S.blockChannels || []).length ? '' : '<span class="st">없음</span>';
      (S.blockChannels || []).forEach((c, i) => { const b = h(`<button class="chip on">${esc(c.title || c.id)} ✕</button>`); b.onclick = () => { const a = (S.blockChannels || []).slice(); a.splice(i, 1); saveSettings({ blockChannels: a }); viewCache.clear(); drawBlocks(); }; bc.appendChild(b); });
      bw.innerHTML = (S.blockWords || []).length ? '' : '<span class="st">없음</span>';
      (S.blockWords || []).forEach((w, i) => { const b = h(`<button class="chip on">${esc(w)} ✕</button>`); b.onclick = () => { const a = (S.blockWords || []).slice(); a.splice(i, 1); saveSettings({ blockWords: a }); viewCache.clear(); drawBlocks(); }; bw.appendChild(b); });
    };
    drawBlocks();
    const wi = v.querySelector('.wordAdd input');
    wi.onkeydown = (e) => { e.stopPropagation(); if (e.key !== 'Enter') return; const w = wi.value.trim(); if (!w) return; const a = (S.blockWords || []).filter(x => x !== w); a.push(w); saveSettings({ blockWords: a }); viewCache.clear(); wi.value = ''; drawBlocks(); };
    $$('.sbCats .chip', v).forEach(b => b.onclick = () => { const s = new Set(S.sponsorCats || []); s.has(b.dataset.cat) ? s.delete(b.dataset.cat) : s.add(b.dataset.cat); b.classList.toggle('on'); saveSettings({ sponsorCats: [...s] }); });
    v.querySelector('.clrH').onclick = () => confirmBox('시청 기록을 지울까요?', `${THIS_DEV}의 시청 기록과 이어 보기 위치가 모두 지워집니다.`, '지우기', async () => { await API.del('/api/lib/history'); HIST.clear(); toast('시청 기록을 지웠습니다'); });
    v.querySelector('.clrS').onclick = async () => { await API.del('/api/lib/searches'); toast('검색 기록을 지웠습니다'); };
    v.querySelector('.upd').onclick = async () => { await API.send('/api/tools/update'); toast('업데이트를 확인합니다. 잠시 걸릴 수 있습니다'); setTimeout(() => route(true), 15000); };
    const aa = v.querySelector('.acctArea');
    Profiles.renderCard(aa);
    if (/[?&]sec=acct/.test(location.hash)) setTimeout(() => { const c = aa.closest('.setCard'); if (c) { c.scrollIntoView({ block: 'start' }); c.classList.add('flash'); } }, 50);
    if (ACCT.loggedIn) {
      aa.insertAdjacentHTML('beforeend', `
      <div class="setRow"><div class="sl"><b>홈에 내 추천 영상 보기</b><span>끄면 로그인 전처럼 일반 추천을 봅니다. (계정마다 따로)</span></div>${sw('personalHome')}</div>
      <div class="note" style="margin:6px 0 14px">${ic('lock', 'sm')} 로그인 정보(쿠키)는 ${window.TDAndroid ? '이 기기의 앱 전용 저장 공간에만 보관해' : '이 PC의 Windows 계정으로 암호화해'} 계정마다 따로 저장하며, 구독·추천·기록·나중에 볼 목록을 불러올 때만 씁니다. 영상 재생에는 쓰지 않습니다.</div>`);
      $$('[data-sw]', aa).forEach(t => t.onclick = () => { const k = t.dataset.sw; const val = !S[k]; t.classList.toggle('on', val); saveSettings({ [k]: val }); viewCache.clear(); });
    }
  },
};

function promptBox(title, ph, val, ok, fn) {
  const m = $('#modal');
  m.innerHTML = `<div class="mbox"><h2>${esc(title)}</h2><input class="tinp" maxlength="60" placeholder="${esc(ph)}" value="${esc(val || '')}"><div class="acts"><button class="btn no">취소</button><button class="btn pri yes">${esc(ok)}</button></div></div>`;
  m.classList.add('on');
  const inp = m.querySelector('input'); setTimeout(() => { inp.focus(); inp.select(); }, 30);
  const go2 = async () => { const n = inp.value.trim(); if (!n) { inp.focus(); return; } m.classList.remove('on'); await fn(n); };
  inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') go2(); if (e.key === 'Escape') m.classList.remove('on'); };
  m.querySelector('.no').onclick = () => m.classList.remove('on');
  m.querySelector('.yes').onclick = go2;
}

function confirmBox(title, msg, ok, fn) {
  const m = $('#modal');
  m.innerHTML = `<div class="mbox"><h2>${esc(title)}</h2><p>${esc(msg)}</p><div class="acts"><button class="btn no">취소</button><button class="btn pri yes">${esc(ok)}</button></div></div>`;
  m.classList.add('on');
  m.querySelector('.no').onclick = () => m.classList.remove('on');
  m.querySelector('.yes').onclick = async () => { m.classList.remove('on'); await fn(); };
}

// ---------- 안드로이드 앱으로 로그인 보내기 (PC) ----------
const Xfer = {
  async open() {
    let d; try { d = await API.send('/api/xfer/start', {}); } catch (e) { toast(e.message, { err: true }); return; }
    if (d.error) { toast(d.error, { err: true }); return; }
    const m = $('#modal');
    const what = [d.yt ? 'YouTube 계정' : '', d.tv ? '방송사 로그인' : ''].filter(Boolean).join('·');
    m.innerHTML = `<div class="mbox xferBox"><h2>${ic('phone')}안드로이드 앱으로 로그인 보내기</h2>
      <p>폰의 <b style="color:var(--text)">기본 카메라</b>로 아래 QR을 찍고, 열린 페이지에서 <b style="color:var(--text)">[TubeDeck 앱으로 로그인 가져오기]</b>를 누르세요. (${esc(what)})</p>
      <div class="xq">${d.urls.slice(0, 2).map(u => `<img src="/api/remote/qr.png?u=${encodeURIComponent(u)}" alt="QR">`).join('')}</div>
      <ul><li>폰이 ${THIS_DEV}와 같은 Wi-Fi에 있어야 해요.</li><li>QR은 5분 동안 한 번만 쓸 수 있고, 로그인 정보는 암호화해서 보냅니다.</li>${d.urls.length > 1 ? '<li>QR이 두 개면 하나가 안 될 때 다른 것을 찍어 보세요.</li>' : ''}</ul>
      <div class="xst" style="color:var(--sub);font-size:13px"></div>
      <div class="acts"><button class="btn no">닫기</button></div></div>`;
    m.classList.add('on');
    const st = m.querySelector('.xst');
    clearInterval(Xfer.t);
    Xfer.t = setInterval(async () => {
      if (!m.classList.contains('on') || !m.querySelector('.xferBox')) { clearInterval(Xfer.t); return; }
      let s; try { s = await API.get('/api/xfer/state'); } catch (e) { return; }
      if (s.used) { clearInterval(Xfer.t); st.innerHTML = `${ic('check', 'sm')} 폰(${esc(s.by)})으로 보냈어요. 앱에서 확인해 보세요.`; m.querySelector('.xq').style.opacity = '.25'; }
      else if (s.left <= 0) { clearInterval(Xfer.t); st.textContent = 'QR이 만료됐어요. 닫고 다시 열어 주세요.'; m.querySelector('.xq').style.opacity = '.25'; }
      else st.textContent = `남은 시간 ${Math.floor(s.left / 60)}:${String(s.left % 60).padStart(2, '0')}`;
    }, 1000);
    m.querySelector('.no').onclick = () => { m.classList.remove('on'); clearInterval(Xfer.t); };
  },
};

// ---------- 6자리 숫자로 로그인 넘기기 (xpin.go) ----------
const XPin = {
  // 보내는 쪽: 숫자를 크게 보여 주고 받을 때까지 기다림
  async send() {
    let d; try { d = await API.send('/api/xp/start', {}); } catch (e) { toast(e.message, { err: true }); return; }
    if (d.error) { toast(d.error, { err: true }); return; }
    const m = $('#modal');
    const what = [d.accounts.length ? `YouTube 계정 ${d.accounts.length}개 (${d.accounts.map(esc).join(', ')})` : '', d.tv ? '방송사 로그인' : ''].filter(Boolean).join(' · ');
    m.innerHTML = `<div class="mbox xpBox"><h2>${ic('lock')}다른 기기로 로그인 보내기</h2>
      <p>받을 TV·폰의 TubeDeck에서 <b style="color:var(--text)">설정 › 계정 › 다른 기기에서 로그인 받기</b>를 누르고, <b style="color:var(--text)">${esc(d.name)}</b>을(를) 고른 뒤 이 숫자를 넣으세요.</p>
      <div class="xpPin">${d.pin.slice(0, 3)}<span></span>${d.pin.slice(3)}</div>
      <p class="xpWhat">${what}</p>
      <ul><li>받는 기기가 같은 Wi-Fi에 있어야 해요.</li><li>숫자는 5분 동안 한 번만 쓸 수 있고, 5번 틀리면 막혀요. 숫자 자체는 오가지 않고, 맞는 숫자를 넣은 기기만 풀 수 있게 암호화해서 보내요.</li></ul>
      <div class="xst" style="color:var(--sub);font-size:13px"></div>
      <div class="acts"><button class="btn no">닫기</button></div></div>`;
    m.classList.add('on');
    const st = m.querySelector('.xst'), pinEl = m.querySelector('.xpPin');
    clearInterval(XPin.t);
    const stop = () => { clearInterval(XPin.t); m.classList.remove('on'); API.send('/api/xp/stop', {}).catch(() => { }); };
    XPin.t = setInterval(async () => {
      if (!m.classList.contains('on') || !m.querySelector('.xpBox')) { clearInterval(XPin.t); API.send('/api/xp/stop', {}).catch(() => { }); return; }
      let s; try { s = await API.get('/api/xp/state'); } catch (e) { return; }
      if (s.used) { clearInterval(XPin.t); pinEl.style.opacity = '.25'; st.innerHTML = `${ic('check', 'sm')} ${esc(s.by)}(으)로 보냈어요.`; }
      else if (!s.on || s.left <= 0 || s.tries >= 5) { clearInterval(XPin.t); pinEl.style.opacity = '.25'; st.textContent = s.tries >= 5 ? '숫자가 여러 번 틀려서 막혔어요. 닫고 다시 띄워 주세요.' : '숫자가 만료됐어요. 닫고 다시 띄워 주세요.'; }
      else st.textContent = `남은 시간 ${Math.floor(s.left / 60)}:${String(s.left % 60).padStart(2, '0')}` + (s.tries ? ` · 틀린 시도 ${s.tries}번` : '');
    }, 1000);
    m.querySelector('.no').onclick = stop;
  },
  // 받는 쪽: 보내는 기기 찾기 → 고르기 → 숫자 넣기
  async recv() {
    const m = $('#modal');
    m.innerHTML = `<div class="mbox xpBox"><h2>${ic('download')}다른 기기에서 로그인 받기</h2>
      <p>PC나 폰의 TubeDeck에서 <b style="color:var(--text)">설정 › 계정 › 다른 기기로 로그인 보내기 › 숫자 보기</b>를 먼저 누르세요.</p>
      <div class="xpPeers"><div class="st">같은 Wi-Fi에서 찾는 중…</div></div>
      <div class="xpIn" style="display:none"><input class="xpNum" inputmode="numeric" maxlength="6" placeholder="숫자 6자리" autocomplete="off"></div>
      <div class="xst" style="color:var(--sub);font-size:13px;min-height:18px"></div>
      <div class="acts"><button class="btn no">닫기</button><button class="btn again">${ic('refresh', 'sm')}다시 찾기</button><button class="btn pri go" style="display:none">받기</button></div></div>`;
    m.classList.add('on');
    const peersEl = m.querySelector('.xpPeers'), inBox = m.querySelector('.xpIn'), num = m.querySelector('.xpNum'), st = m.querySelector('.xst'), go2 = m.querySelector('.go');
    let ip = '';
    const show = (e, on) => { e.style.display = on ? '' : 'none'; }; // .btn은 숨김 속성(hidden)이 안 먹어서 직접 숨김
    m.querySelector('.no').onclick = () => m.classList.remove('on');
    const pick = (b, p) => {
      ip = p.ip; $$('.xpPeer', peersEl).forEach(x => x.classList.toggle('on', x === b));
      show(inBox, true); show(go2, true); st.textContent = '';
      setTimeout(() => { num.focus(); if (window.TVNav && TVNav.mark) TVNav.mark(num); }, 50);
    };
    const find = async () => {
      peersEl.innerHTML = '<div class="st">같은 Wi-Fi에서 찾는 중…</div>'; show(inBox, false); show(go2, false); ip = '';
      let d; try { d = await API.get('/api/xp/find', { timeout: 30000 }); } catch (e) { peersEl.innerHTML = `<div class="st">${esc(e.message)}</div>`; return; }
      if (!m.classList.contains('on')) return;
      if (!d.peers.length) { peersEl.innerHTML = '<div class="st">숫자를 띄워 둔 기기를 찾지 못했어요. 보내는 기기에서 [숫자 보기]를 누른 뒤 [다시 찾기]를 누르세요.</div>'; return; }
      peersEl.innerHTML = '';
      d.peers.forEach(p => {
        const b = h(`<button class="btn xpPeer">${ic(p.kind === 'android' ? 'phone' : 'tv', 'sm')}${esc(p.name)} <span class="st">${esc(p.ip)}</span></button>`);
        b.onclick = () => pick(b, p); peersEl.appendChild(b);
      });
      if (d.peers.length === 1) pick(peersEl.firstChild, d.peers[0]);
    };
    m.querySelector('.again').onclick = find;
    num.oninput = () => { num.value = num.value.replace(/\D/g, '').slice(0, 6); };
    const recv = async () => {
      if (!ip) { st.textContent = '먼저 보내는 기기를 골라 주세요'; return; }
      if (num.value.length !== 6) { st.textContent = '숫자 6자리를 넣어 주세요'; return; }
      go2.disabled = true; st.textContent = '받는 중…';
      let r; try { r = await API.send('/api/xp/recv', { IP: ip, Pin: num.value }); } catch (e) { r = { error: e.message }; }
      go2.disabled = false;
      if (r.error) { st.textContent = r.error; num.value = ''; return; }
      const parts = [];
      if (r.accounts && r.accounts.length) parts.push(`YouTube 계정 ${r.accounts.length}개 (${r.accounts.join(', ')})`);
      if (r.tv && r.tv.length) parts.push('방송사 ' + r.tv.join('·'));
      st.innerHTML = parts.length ? `${ic('check', 'sm')} 받았어요: ${esc(parts.join(' · '))}` + (r.skipped ? ` · 계정이 4개라 ${r.skipped}개는 빼고 받았어요` : '') : '받은 로그인 정보가 없어요';
      show(go2, false); show(inBox, false);
      try { await refreshState(); } catch (e) { }
      viewCache && viewCache.clear && viewCache.clear();
      if (parseHash().parts[0] === 'settings') setTimeout(() => route(true), 1500);
    };
    go2.onclick = recv;
    num.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter' && num.value.length === 6) recv(); };
    find();
  },
};

// ---------- 로그인 ----------
// 채널 멤버십 가입 안내: 가입·결제는 유튜브에서만 (TubeDeck은 결제 정보를 다루지 않음)
const Join = {
  open(w, mb) {
    if (!w || !w.channelId) return;
    const m = $('#modal'), android = !!window.TDAndroid;
    m.innerHTML = `<div class="mbox joinBox">
      <div class="jHead">${w.avatar ? `<img class="jAv" src="${esc(w.avatar)}">` : ''}<div class="jT"><div class="jCh">${esc(w.channel || '')}</div><h2>이 채널에 가입</h2><div class="st">멤버십 혜택 이용해 보기</div></div></div>
      ${mb && (mb.desc || mb.title) ? `<div class="jNote">${ic('mbrStar')}<div>${mb.title ? `<b>${esc(mb.title)}</b>` : ''}${esc(mb.desc || '')}</div></div>` : ''}
      <ul><li>회원 전용 영상, 댓글 배지 등 혜택은 채널마다 달라요.</li>
      <li>등급·가격 확인과 가입·결제는 YouTube에서 해요. TubeDeck은 결제 정보를 다루지 않아요.</li>
      <li>${android ? '회원 전용 영상은 유튜브 앱에서 볼 수 있어요.' : '가입한 계정으로 TubeDeck에 로그인하면 회원 전용 영상을 여기서도 볼 수 있어요.'}</li></ul>
      <div class="acts"><button class="btn no">닫기</button><button class="btn pri yes">${ic('open')}YouTube에서 가입하기</button></div></div>`;
    m.classList.add('on');
    const close = () => m.classList.remove('on');
    m.querySelector('.no').onclick = close;
    m.onclick = (e) => { if (e.target === m) close(); };
    m.querySelector('.yes').onclick = () => { close(); window.open('https://www.youtube.com/channel/' + w.channelId + '/join', '_blank'); };
  },
};

const Login = {
  open(id) {
    if (typeof id !== 'string') id = '';
    Login.id = id;
    const others = Profiles.list().filter(p => !p.active);
    const m = $('#modal');
    m.innerHTML = `<div class="mbox"><h2>${ic('user')}YouTube 계정 로그인</h2>
      <p>구글 로그인 창이 따로 열립니다. 그 창에서 직접 로그인하고, 유튜브 화면이 나오면 <b style="color:var(--text)">[로그인 완료]</b>를 누르거나 그 창을 닫으세요.</p>
      <ul><li>비밀번호는 구글 페이지에만 입력되며, TubeDeck은 비밀번호를 보거나 저장하지 않습니다.</li>
      <li>로그인 정보(쿠키)는 ${THIS_DEV}에만 암호화해 보관하고 구독·추천·기록 목록에만 씁니다.</li>
      <li>영상 재생은 계속 로그인 정보 없이 합니다.</li></ul>
      ${!id && others.length ? `<div class="lsaved"><div class="st">저장된 계정으로 바로 바꾸기</div>${others.map(p => `<button class="btn" data-id="${esc(p.id)}"><span class="mav">${p.avatar ? `<img src="${esc(p.avatar)}">` : esc((p.name || '?')[0])}</span>${esc(p.name)}</button>`).join('')}</div>` : ''}
      ${!id && Profiles.list().length >= 4 ? `<div class="loginState" style="color:#ffcf8a">${ic('error')}<div>계정은 4개까지 추가할 수 있어요. 설정 › 계정에서 쓰지 않는 계정을 지운 뒤 추가해 주세요.</div></div>` : ''}
      <div class="lstate"></div>
      <div class="acts"><button class="btn no">닫기</button><button class="btn pri yes">${ic('open')}${id ? '다시 로그인' : others.length || Profiles.list().length ? '새 계정 로그인' : '로그인 창 열기'}</button></div></div>`;
    $$('.lsaved [data-id]', m).forEach(b => b.onclick = () => { const p = others.find(x => x.id === b.dataset.id); if (p && p.out) { Login.open(p.id); return; } m.classList.remove('on'); Profiles.switch(b.dataset.id); });
    m.classList.add('on');
    m.querySelector('.no').onclick = () => { m.classList.remove('on'); clearInterval(Login.t); };
    if (!id && Profiles.list().length >= 4) m.querySelector('.yes').style.display = 'none';
    m.querySelector('.yes').onclick = async () => { try { await API.send('/api/login', Login.id ? { ID: Login.id } : {}); Login.poll(); } catch (e) { toast(e.message); } };
    if (ACCT.phase === 'window' || ACCT.phase === 'reading') Login.poll();
  },
  poll() {
    clearInterval(Login.t);
    const upd = async () => {
      await refreshState();
      const ls = $('#modal .lstate'); if (!ls) return;
      const p = ACCT.phase;
      if (p === 'window' || p === 'reading') {
        ls.innerHTML = `<div class="loginState"><div class="spinner"></div><div style="flex:1">${esc(ACCT.msg)}</div>${p === 'window' ? '<button class="btn sm ghost rd">창이 안 보여요</button><button class="btn sm pri dn">로그인 완료</button>' : ''}</div>
          ${p === 'window' ? '<div style="margin-top:10px;font-size:12px;color:var(--dim)">로그인 창이 하얗게 비어 있거나 이상하면 <a href="#" class="rs">로그인 창 초기화</a></div>' : ''}`;
        const rd = ls.querySelector('.rd'); if (rd) rd.onclick = () => API.send('/api/login/front');
        const dn = ls.querySelector('.dn'); if (dn) dn.onclick = () => { dn.disabled = true; API.send('/api/login/done'); };
        const rs = ls.querySelector('.rs'); if (rs) rs.onclick = (e) => { e.preventDefault(); API.send('/api/login/reset'); toast('로그인 창을 초기화해서 다시 엽니다'); };
        const y = $('#modal .yes'); if (y) y.style.display = 'none';
      } else if (p === 'done') {
        clearInterval(Login.t); $('#modal').classList.remove('on');
        // 새 계정(또는 그 계정의 설정·기록)으로 화면을 다시 불러옴
        try { sessionStorage.setItem('tdSwitched', ACCT.msg || '로그인했습니다'); } catch (e) { }
        location.hash = '#/home'; location.reload();
      } else if (p === 'error') {
        clearInterval(Login.t);
        ls.innerHTML = `<div class="loginState" style="color:#ff9db6">${ic('error')}<div>${esc(ACCT.msg)}</div></div><div style="margin-top:10px;font-size:12px;color:var(--dim)">계속 안 되면 <a href="#" class="rs">로그인 창 초기화</a></div>`;
        const rs2 = ls.querySelector('.rs'); if (rs2) rs2.onclick = async (e) => { e.preventDefault(); await API.send('/api/login/reset'); Login.poll(); };
        const y = $('#modal .yes'); if (y) { y.style.display = ''; y.innerHTML = ic('refresh') + '다시 시도'; }
      }
    };
    upd(); Login.t = setInterval(upd, 1200);
  },
  async logout() { Profiles.switch(''); },
};

// ---------- 여러 계정 (최대 4개, 로그아웃 없이 바로 전환) ----------
const Profiles = {
  list() { return (ACCT.profiles && ACCT.profiles.list) || []; },
  cur() { return this.list().find(p => p.active); },
  av(p) { return `<span class="mav big">${p && p.avatar ? `<img src="${esc(p.avatar)}">` : esc(((p && p.name) || '?')[0])}</span>`; },
  menuItems() {
    const L = this.list(), cur = this.cur(), items = [];
    items.push({ head: cur ? (cur.name || 'YouTube 계정') + (cur.handle ? '  ' + cur.handle : '') : '기본 모드 (로그인 안 함)' });
    if (cur && !ACCT.loggedIn) items.push({ icon: 'error', label: '로그인이 만료됐어요 — 다시 로그인', fn: () => Login.open(cur.id) });
    const others = L.filter(p => !p.active);
    if (others.length || cur) items.push('-');
    for (const p of others) items.push(p.out
      ? { av: p, label: (p.name || 'YouTube 계정') + ' — 로그아웃됨 (눌러서 로그인)', fn: () => Login.open(p.id) }
      : { av: p, label: (p.name || 'YouTube 계정') + '(으)로 바꾸기', fn: () => this.switch(p.id) });
    if (cur) items.push({ icon: 'user', label: '기본 모드로 바꾸기 (로그인 안 함)', fn: () => this.switch('') });
    if (L.length < 4) items.push({ icon: 'add', label: '다른 계정 추가', fn: () => Login.open() });
    items.push('-');
    if (cur && ACCT.loggedIn) items.push({ icon: 'subs', label: '구독', fn: () => go('#/subs') }, { icon: 'playlist', label: '내 재생목록', fn: () => go('#/playlists') });
    items.push({ icon: 'settings', label: '계정 관리·설정', fn: () => go('#/settings?sec=acct') });
    if (cur && ACCT.loggedIn) items.push('-', { icon: 'logout', label: '로그아웃', fn: () => this.logout(cur) });
    return items;
  },
  async switch(id) {
    const p = this.list().find(x => x.id === id);
    toast(id ? (p ? p.name : '계정') + '(으)로 바꾸는 중…' : '기본 모드로 바꾸는 중…');
    try { await API.send('/api/profile/switch', { ID: id }); } catch (e) { toast(e.message); return; }
    // 그 계정의 설정·기록으로 화면을 다시 불러옴
    try { sessionStorage.setItem('tdSwitched', id ? (p ? p.name : '계정') + '(으)로 바꿨어요' : '기본 모드로 바꿨어요 (로그인 안 함)'); } catch (e) { }
    location.hash = '#/home'; location.reload();
  },
  // 로그아웃: 이 PC에 저장된 그 계정의 로그인 정보를 지움 (설정·기록은 남겨 두어 다시 로그인하면 이어짐)
  logout(p) {
    confirmBox(`${p.name || 'YouTube'} 계정에서 로그아웃할까요?`, `${THIS_DEV}에 저장된 이 계정의 로그인 정보가 지워집니다. 이 계정의 TubeDeck 설정·시청 기록·재생목록은 남아 있어서 다시 로그인하면 그대로 이어집니다. (모두 지우려면 설정 › 계정의 휴지통)`, '로그아웃', async () => {
      await API.send('/api/logout', { ID: p.id }); GSUBS = [];
      if (p.active) { try { sessionStorage.setItem('tdSwitched', '로그아웃했습니다 (기본 모드)'); } catch (e) { } location.hash = '#/home'; location.reload(); return; }
      await refreshState(); renderAcct(); route(true); toast('로그아웃했습니다');
    });
  },
  renderCard(aa) {
    const L = this.list(), cur = this.cur();
    const row = (p) => {
      const out = p.out || (p.active && !ACCT.loggedIn);
      const state = out ? ' · 로그아웃됨' : p.active ? ' · 지금 사용 중' : '';
      const btns = out ? `<button class="btn sm pri rl" data-id="${esc(p.id)}">${ic('user', 'sm')}로그인</button>`
        : (p.active ? (window.TDAndroid ? '' : `<button class="btn sm rf" title="계정 이름·사진을 유튜브에서 다시 읽어 옴">${ic('refresh', 'sm')}새로고침</button>`) : `<button class="btn sm white sw2" data-id="${esc(p.id)}">${ic('swap', 'sm')}바꾸기</button>`)
          + `<button class="btn sm lo" data-id="${esc(p.id)}">${ic('logout', 'sm')}로그아웃</button>`;
      return `<div class="acctRow${p.active ? ' on' : ''}${out ? ' out' : ''}">${this.av(p)}<div class="sl" style="flex:1"><b>${esc(p.name || 'YouTube 계정')}</b><span>${esc(p.handle || '')}${state}</span></div>
      ${btns}<button class="btn sm ghost rm" data-id="${esc(p.id)}" title="계정 지우기: 로그인 정보와 이 계정의 설정·기록을 ${THIS_DEV}에서 모두 지움">${ic('trash', 'sm')}</button></div>`;
    };
    aa.innerHTML = `<div class="sl" style="margin-bottom:8px"><span>계정을 ${4}개까지 추가해 두고 로그아웃 없이 바로 바꿀 수 있어요. 설정·시청 기록·이어 보기·나중에 볼 동영상·내 재생목록·검색어·멀티뷰는 계정마다 따로 저장돼요. 로그인하지 않은 '기본 모드'는 기본 설정으로 시작해요. (내 동영상·오프라인 보관함 파일은 함께 씁니다)<br>[로그아웃]은 로그인 정보만 지우고 설정·기록은 남겨 둬요. 휴지통은 그 계정을 ${THIS_DEV}에서 모두 지워요.</span></div>
      <div class="acctList">${L.map(row).join('')}
        <div class="acctRow${cur ? '' : ' on'}"><span class="mav big">${ic('user')}</span><div class="sl" style="flex:1"><b>기본 모드</b><span>로그인 안 함${cur ? '' : ' · 지금 사용 중'}</span></div>${cur ? `<button class="btn sm white sw2" data-id="">${ic('swap', 'sm')}바꾸기</button>` : ''}</div>
      </div>
      ${L.length < 4 ? `<button class="btn pri addAcct" style="margin:10px 0 6px">${ic('add')}계정 추가 (${L.length}/4)</button>` : `<div class="note" style="margin:10px 0">계정은 4개까지 추가할 수 있어요.</div>`}`;
    $$('.sw2', aa).forEach(b => b.onclick = () => this.switch(b.dataset.id));
    $$('.rl', aa).forEach(b => b.onclick = () => Login.open(b.dataset.id));
    $$('.lo', aa).forEach(b => b.onclick = () => this.logout(L.find(x => x.id === b.dataset.id)));
    const rf = aa.querySelector('.rf'); if (rf) rf.onclick = async () => { await API.send('/api/account/refresh'); await refreshState(); renderAcct(); route(true); };
    const ad = aa.querySelector('.addAcct'); if (ad) ad.onclick = () => Login.open();
    $$('.rm', aa).forEach(b => b.onclick = () => {
      const p = L.find(x => x.id === b.dataset.id);
      confirmBox('이 계정을 지울까요?', `'${p ? p.name : ''}' 계정의 로그인 정보와, 이 계정으로 쌓인 TubeDeck 설정·시청 기록·나중에 볼 동영상·내 재생목록이 ${THIS_DEV}에서 지워집니다. 구글 계정 자체에는 영향이 없습니다.`, '지우기', async () => {
        await API.send('/api/profile/remove', { ID: b.dataset.id });
        if (p && p.active) { try { sessionStorage.setItem('tdSwitched', '계정을 지우고 기본 모드로 바꿨어요'); } catch (e) { } location.hash = '#/home'; location.reload(); return; }
        await refreshState(); renderAcct(); route(true); toast('계정을 지웠습니다');
      });
    });
  },
};
// 계정을 바꾼 뒤 다시 불러온 화면에서 한 번 알려 줌
document.addEventListener('DOMContentLoaded', () => setTimeout(() => { try { const m = sessionStorage.getItem('tdSwitched'); if (m) { sessionStorage.removeItem('tdSwitched'); toast(m); } } catch (e) { } }, 1200));

// ---------- 상단 바·사이드바 ----------
function renderAcct() {
  const a = $('#acct'), L = Profiles.list(), cur = Profiles.cur();
  if (cur) {
    const name = ACCT.loggedIn ? ACCT.name : cur.name, avatar = ACCT.loggedIn ? ACCT.avatar : cur.avatar;
    a.innerHTML = `<button class="avatarBtn${ACCT.loggedIn ? '' : ' warn'}" title="${esc(name || '')} — 눌러서 계정 바꾸기">${avatar ? `<img src="${esc(avatar)}">` : esc((name || '?')[0])}</button>`;
  } else {
    a.innerHTML = `<button class="loginBtn">${ic('user', 'sm')}${L.length ? '계정' : '로그인'}</button>`;
  }
  a.firstChild.onclick = (e) => {
    e.stopPropagation();
    if (!L.length) return Login.open();
    const r = a.getBoundingClientRect();
    popMenu(r.right - 280, r.bottom + 8, Profiles.menuItems());
  };
  if (cur && (ACCT.broken || !ACCT.loggedIn)) toast('YouTube 로그인이 만료된 것 같습니다. 다시 로그인해 주세요', { action: '로그인', onAction: () => Login.open(cur.id), ms: 8000 });
}

// 왼쪽 메뉴 항목 (설정 › 왼쪽 메뉴에서 항목별로 보이기/숨기기, 메뉴를 오른쪽 클릭해도 숨길 수 있음)
const SIDE_ITEMS = [
  ['home', '#/home', 'home', '홈'], ['shorts', '#/shorts', 'shorts', 'Shorts'], ['subs', '#/subs', 'subs', '구독'],
  ['tv', '#/tv', 'tv', '실시간 TV'], ['local', '#/local', 'library', '내 동영상'],
  ['deck', '#/deck', 'deck', '멀티뷰', '<span class="badge deckN"></span>'],
  ['queue', '#/queue', 'queue', '재생 대기열', '<span class="badge queueN" style="background:var(--surface3)"></span>'],
  ['later', '#/later', 'later', '나중에 볼 동영상', '<span class="badge laterN" style="background:var(--surface3)"></span>', 'lib'],
  ['history', '#/history', 'history', '시청 기록', '', 'lib'], ['liked', '#/liked', 'like', '좋아요 표시한 동영상', '', 'lib'],
  ['playlists', '#/playlists', 'playlist', '내 재생목록', '', 'lib'], ['offline', '#/offline', 'offline', '오프라인 보관함', '', 'lib'],
  ['subch', '', 'subs', '구독 채널 목록'],
];
function sideHidden(k) {
  if (bmActive() && TD_ONLY_SIDE.includes(k)) return true; // 브라우저 모드: TubeDeck 모드 기능(멀티뷰)은 메뉴에 안 보임
  if (k === 'tv' && S.showTV === false) return true;
  return (S.sideHide || []).includes(k);
}
function setSideHidden(k, hide) {
  const cur = new Set((S.sideHide || []).filter(x => x !== 'tv'));
  if (k === 'tv') { saveSettings({ showTV: !hide }); if (Deck.root) Deck.renderDTabs(); }
  else { hide ? cur.add(k) : cur.delete(k); saveSettings({ sideHide: [...cur] }); }
  renderSide();
  $$('.sideTog [data-side]').forEach(b => b.classList.toggle('on', !sideHidden(b.dataset.side)));
  const here = '#/' + ((location.hash.slice(2).split(/[?/]/)[0]) || 'home');
  $$('#side .nav').forEach(n => n.classList.toggle('on', n.dataset.go === here));
}
function renderSide() {
  const s = $('#side');
  const nav = (hash, icon, label, extra = '', key = '') => `<div class="nav" data-go="${hash}"${key ? ` data-k="${key}"` : ''}>${ic(icon)}<span class="t">${label}</span>${extra}</div>`;
  const item = (it) => sideHidden(it[0]) ? '' : nav(it[1], it[2], it[3], it[4] || '', it[0]);
  const top = SIDE_ITEMS.filter(it => !it[5] && it[0] !== 'subch').map(item).join('');
  const libItems = SIDE_ITEMS.filter(it => it[5] === 'lib').map(item).join('');
  s.innerHTML = top +
    (libItems ? `<div class="sideSec">보관함</div>` + libItems : '') +
    (sideHidden('subch') ? '' : `<div class="sideSec subHead">구독 채널<button class="mng">관리</button></div><div class="subNav"></div>`) +
    `<div class="sideFoot">TubeDeck · 광고 없이 보는 유튜브<br>영상은 YouTube에서 가져옵니다</div>`;
  s.onclick = (e) => { const n = e.target.closest('.nav'); if (n) go(n.dataset.go); };
  s.oncontextmenu = (e) => {
    const n = e.target.closest('.nav[data-k]'), sh = e.target.closest('.subHead');
    const k = n ? n.dataset.k : sh ? 'subch' : '';
    if (!k) return;
    e.preventDefault();
    const it = SIDE_ITEMS.find(x => x[0] === k);
    popMenu(e.clientX, e.clientY, [
      { icon: 'block', label: `'${it[3]}' 메뉴에서 숨기기`, fn: () => { setSideHidden(k, true); toast(`'${it[3]}'을(를) 숨겼습니다. 설정 › 왼쪽 메뉴에서 다시 켤 수 있습니다`); } },
      { icon: 'settings', label: '왼쪽 메뉴 설정…', fn: () => go('#/settings?sec=side') },
    ]);
  };
  const mng = s.querySelector('.mng'); if (mng) mng.onclick = (e) => { e.stopPropagation(); go('#/channels'); };
  renderSideSubs(); updateSideCounts();
}
function renderSideSubs() {
  const box = $('#side .subNav'); if (!box) return;
  const all = [...GSUBS, ...LSUBS.filter(l => !GSUBS.some(g => g.id === l.id))];
  if (!all.length) { box.innerHTML = `<div class="sideNote">채널 페이지에서 [구독]을 누르거나 YouTube 계정으로 로그인하면 여기에 보입니다.</div>`; return; }
  const show = box.dataset.all === '1' ? all : all.slice(0, 8);
  box.innerHTML = show.map(c => `<div class="nav" data-go="#/channel/${esc(c.id)}"><img src="${esc(c.avatar || '')}" loading="lazy"><span class="t">${esc(c.title)}</span>${c.live ? '<span class="livedot">LIVE</span>' : c.new ? '<span class="dot"></span>' : ''}</div>`).join('');
  if (all.length > 8) {
    const more = h(`<div class="nav">${ic(box.dataset.all === '1' ? 'expandLess' : 'expandMore')}<span class="t">${box.dataset.all === '1' ? '간략히' : `${all.length - 8}개 더보기`}</span></div>`);
    more.onclick = (e) => { e.stopPropagation(); box.dataset.all = box.dataset.all === '1' ? '0' : '1'; renderSideSubs(); };
    box.appendChild(more);
  }
}
function updateSideCounts() {
  const d = $('#side .deckN'); if (d) d.textContent = Deck.count() || '';
  const l = $('#side .laterN'); if (l) l.textContent = LATER.size || '';
  const qn = $('#side .queueN'); if (qn) qn.textContent = Queue.list.length || '';
  const n = $('#deckBtn .n'); if (n) n.textContent = Deck.count() || '';
}
async function loadGuide() {
  if (!ACCT.loggedIn) { GSUBS = []; renderSideSubs(); return; }
  try { const d = await API.get('/api/guide'); GSUBS = d.subs || []; } catch (e) { GSUBS = []; }
  renderSideSubs();
}

// ---------- 검색창 ----------
let sugSel = -1, sugItems = [], sugT = null;
function hideSuggest(clear) { const b = $('#suggest'); b.classList.remove('on'); sugSel = -1; if (clear) { b.innerHTML = ''; sugItems = []; } }
async function showSuggest() {
  const q = $('#q').value.trim();
  const box = $('#suggest');
  let html = '';
  if (!q) {
    const recent = await API.get('/api/lib/searches').catch(() => []);
    sugItems = (recent || []).slice(0, 10);
    if (!sugItems.length) { hideSuggest(true); return; }
    html = `<div class="sh"><span>최근 검색</span><button class="clrAll">모두 지우기</button></div>` + sugItems.map((s, i) => `<div class="sg" data-i="${i}">${ic('history')}<span>${esc(s)}</span><span class="x" data-x="${esc(s)}">삭제</span><span class="fill" data-fill="${i}" title="검색창에 넣기">↖</span></div>`).join('');
  } else {
    const list = await API.get('/api/suggest?q=' + encodeURIComponent(q)).catch(() => []);
    if ($('#q').value.trim() !== q) return;
    sugItems = (list || []).slice(0, 10);
    if (!sugItems.length) { hideSuggest(true); return; }
    html = sugItems.map((s, i) => `<div class="sg" data-i="${i}">${ic('search')}<span>${esc(s)}</span><span class="fill" data-fill="${i}" title="검색창에 넣기">↖</span></div>`).join('');
  }
  box.innerHTML = html; box.classList.add('on'); sugSel = -1;
  const ca = box.querySelector('.clrAll'); if (ca) ca.onmousedown = async (e) => { e.preventDefault(); await API.del('/api/lib/searches').catch(() => { }); hideSuggest(true); };
  $$('.sg', box).forEach(el => el.onmousedown = async (e) => {
    e.preventDefault();
    const x = e.target.closest('[data-x]');
    if (x) { await API.del('/api/lib/searches?q=' + encodeURIComponent(x.dataset.x)); showSuggest(); return; }
    const f = e.target.closest('[data-fill]');
    if (f) { const t = sugItems[+f.dataset.fill]; if (t == null) return; const q = $('#q'); q.value = t + ' '; $('#searchBox').classList.add('has'); q.focus(); showSuggest(); return; }
    const t = sugItems[+el.dataset.i]; if (t != null) doSearch(t);
  });
}
function doSearch(q) {
  q = (q || '').trim(); if (!q) return;
  $('#q').value = q; hideSuggest(); $('#q').blur();
  // 유튜브 주소를 붙여 넣으면 바로 열기
  const m = q.match(/(?:youtu\.be\/|v=|shorts\/|live\/)([\w-]{11})/);
  if (m) return openVideo({ id: m[1], type: 'video' });
  const c = q.match(/youtube\.com\/(@[\w.-]+|channel\/UC[\w-]{22})/);
  if (c) return go('#/channel/' + c[1].replace('channel/', ''));
  const p = q.match(/[?&]list=([\w-]+)/);
  if (p) return go('#/playlist/' + p[1]);
  go('#/search?q=' + encodeURIComponent(q));
}
function bindSearch() {
  const q = $('#q');
  q.addEventListener('input', () => { $('#searchBox').classList.toggle('has', !!q.value); clearTimeout(sugT); sugT = setTimeout(showSuggest, 120); });
  q.addEventListener('focus', () => showSuggest());
  q.addEventListener('blur', () => setTimeout(hideSuggest, 150));
  q.addEventListener('keydown', (e) => {
    const items = $$('#suggest .sg');
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      if (!items.length) return;
      e.preventDefault();
      sugSel = (sugSel + (e.key === 'ArrowDown' ? 1 : -1) + items.length + 1) % (items.length + 1) - (0);
      if (sugSel >= items.length) sugSel = -1;
      items.forEach((x, i) => x.classList.toggle('sel', i === sugSel));
      if (sugSel >= 0) q.value = sugItems[sugSel];
    } else if (e.key === 'Enter') { doSearch(q.value); }
    else if (e.key === 'Escape') { hideSuggest(); q.blur(); }
  });
  $('#qClear').onclick = () => { q.value = ''; $('#searchBox').classList.remove('has'); q.focus(); };
  $('#searchBtn').onclick = () => doSearch(q.value);
}

// ---------- 상태 ----------
async function refreshState() {
  try {
    const st = await API.get('/api/state');
    const was = ACCT.loggedIn;
    ACCT = st.account || { loggedIn: false };
    TOOLS = Object.assign({}, st.tools, { appVersion: st.version });
    // 새 버전으로 바뀌었으면 화면도 새 버전으로 (영상 재생 중이면 물어봄)
    if (!window.BOOT_VER) window.BOOT_VER = st.version;
    else if (st.version && st.version !== window.BOOT_VER && !window._verAsked) {
      const busy = (Watch.cur && Watch.player && !Watch.player.v.paused) || document.body.classList.contains('miniwin') || $('#modal').classList.contains('on');
      if (!busy) { location.reload(); return st; }
      window._verAsked = true;
      toast(`TubeDeck ${st.version}로 업데이트됐습니다`, { action: '화면 새로고침', onAction: () => location.reload(), ms: 600000 });
    }
    if (was !== ACCT.loggedIn) { renderAcct(); loadGuide(); }
    const tb = $('#toolsBar');
    if (!TOOLS.ready || TOOLS.error) {
      tb.classList.add('on');
      tb.innerHTML = TOOLS.error ? `${ic('error', 'sm')}${esc(TOOLS.error)}` : `<div class="spinner"></div>${esc(TOOLS.status || '준비 중…')}`;
    } else tb.classList.remove('on');
    return st;
  } catch (e) { return null; }
}

// ---------- 키보드 ----------
document.addEventListener('keydown', (e) => {
  const tag = (e.target.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || e.ctrlKey || e.altKey || e.metaKey) return;
  if (document.body.classList.contains('miniwin')) return;
  if ($('#modal').classList.contains('on')) { if (e.key === 'Escape') $('#modal').classList.remove('on'); return; }
  if (e.key === '/') { e.preventDefault(); $('#q').focus(); return; }
  if (e.key === 'Escape') { closeMenus(); return; }
  const name = parseHash().parts[0];
  if (name === 'deck') { if (Deck.key(e)) e.preventDefault(); return; }
  if (name === 'shorts') { if (Shorts.key(e)) e.preventDefault(); return; }
  if (Watch.player && (name === 'watch' || Watch.docked)) { if (Watch.player.key(e)) e.preventDefault(); }
});

// ---------- 다른 프로그램이 화면 열기 요청 (음악 플레이어의 뮤직비디오 보기) ----------
async function remoteLoop() {
  for (;;) {
    try {
      const r = await fetch('/api/remote/wait', { cache: 'no-store' });
      if (r.status === 200) {
        const j = await r.json();
        if (j.hash) { window.focus(); if (location.hash === j.hash) route(true); else location.hash = j.hash; }
      } else if (!r.ok) await sleep(3000);
    } catch (e) { await sleep(3000); }
  }
}

// ---------- 시작 ----------
async function boot() {
  $('#back').onclick = () => history.back();
  $('#fwd').onclick = () => history.forward();
  $('#menuBtn').onclick = () => {
    if (document.body.classList.contains('watching')) document.body.classList.toggle('sideOpen');
    else document.body.classList.toggle('slim');
  };
  $('#main').addEventListener('click', () => document.body.classList.remove('sideOpen'));
  $('#logo').onclick = () => go('#/home');
  // 오른쪽 위 설정 버튼 (멀티뷰는 왼쪽 메뉴에 있으므로 그 자리에 설정을)
  const sb = $('#setBtn'); if (sb) { sb.innerHTML = ic('settings'); sb.onclick = () => go('#/settings'); }
  bindSearch();
  const mini = location.hash.startsWith('#/miniwin');
  const [lib] = await Promise.all([API.get('/api/lib').catch(() => ({})), refreshState()]);
  S = Object.assign({}, lib.settings || {});
  bmSync();
  (lib.history || []).forEach(x => HIST.set(x.id, x));
  LATER = new Map((lib.later || []).map(x => [x.id, x]));
  LSUBS = lib.subs || [];
  Queue.init(lib.queue);
  MiniWin.init();
  renderAcct(); renderSide();
  await Deck.init(lib.deck);
  if (ACCT.loggedIn) loadGuide();
  Watch.init();
  if (!mini) { Notify.init(); remoteLoop(); }
  // 브라우저 모드(Brave 창)는 TubeDeck 이 끝나도 창이 남음 → 두 번 연속 닿지 않으면 창을 닫음
  let pingMiss = 0;
  setInterval(() => { fetch('/api/ping').then(() => { pingMiss = 0; }).catch(() => { if (navigator.brave && !window.__REMOTE && ++pingMiss >= 2) window.close(); }); }, 20000);
  const poll = async () => { await refreshState(); setTimeout(poll, TOOLS.ready ? 30000 : 2000); }; setTimeout(poll, 2000);
  window.addEventListener('beforeunload', () => navigator.sendBeacon('/api/bye'));
  window.addEventListener('focus', () => refreshState());
  route();
  setTimeout(() => { $('#boot').classList.add('off'); setTimeout(() => $('#boot').remove(), 400); }, 150);
}
document.addEventListener('DOMContentLoaded', boot);

// 프로그램 버전 (로고 옆 작은 글씨)
fetch('/api/version', { cache: 'no-store' }).then(r => r.ok ? r.text() : '').then(v => { const t = document.getElementById('verTag'); if (t && v) t.textContent = 'v' + v.trim(); }).catch(() => { });

// 재생 라이브러리(hls.js)는 한가할 때 미리 불러 둠 (첫 미리보기·첫 재생이 빨리 뜨게)
window.addEventListener('load', () => setTimeout(() => (window.requestIdleCallback || setTimeout)(() => Engine.preload && Engine.preload()), 2500));

// 설정의 버전 줄: '앱 이름 플랫폼 앱버전 (엔진 엔진버전)' — 아이폰·안드로이드·PC 같은 모양
function tdVerLine() {
  const eng = TOOLS.appVersion || '';
  let plat = 'PC', app = eng;
  if (window.TDAppVer) { plat = 'iOS'; app = TDAppVer; }
  else if (window.TDAndroid) { plat = 'Android'; try { app = (TDAndroid.version && TDAndroid.version()) || '?'; } catch (e) { app = '?'; } }
  return 'TubeDeck ' + plat + ' ' + app + (eng ? ' (엔진 ' + eng + ')' : '');
}
