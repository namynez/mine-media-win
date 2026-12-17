'use strict';
// MineImageViewer — 보기 화면 (확대·이동·넘기기·필름스트립·메뉴·단축키)

const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const h = (html) => { const t = document.createElement('template'); t.innerHTML = html.trim(); return t.content.firstElementChild; };
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
const MODE = location.pathname === '/mini' ? 'mini' : location.pathname === '/saver' ? 'saver' : 'main';

const IC = {
  open: 'M20 6h-8l-2-2H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2zm0 12H4V8h16v10z',
  prev: 'M15.41 7.41 14 6l-6 6 6 6 1.41-1.41L10.83 12z', next: 'M10 6 8.59 7.41 13.17 12l-4.58 4.59L10 18l6-6z',
  zoomIn: 'M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14zm.5-7H9v2H7v1h2v2h1v-2h2V9h-2z',
  zoomOut: 'M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14zM7 9h5v1H7z',
  fit: 'M17 4h3c1.1 0 2 .9 2 2v2h-2V6h-3V4zM4 8V6h3V4H4c-1.1 0-2 .9-2 2v2h2zm16 8v2h-3v2h3c1.1 0 2-.9 2-2v-2h-2zM7 18H4v-2H2v2c0 1.1.9 2 2 2h3v-2zM18 8H6v8h12V8z',
  rotL: 'M7.11 8.53 5.7 7.11C4.8 8.27 4.24 9.61 4.07 11h2.02c.14-.87.49-1.72 1.02-2.47zM6.09 13H4.07c.17 1.39.72 2.73 1.62 3.89l1.41-1.42c-.52-.75-.87-1.59-1.01-2.47zm1.01 5.32c1.16.9 2.51 1.44 3.9 1.61V17.9c-.87-.15-1.71-.49-2.46-1.03L7.1 18.32zM13 4.07V1L8.45 5.55 13 10V6.09c2.84.48 5 2.94 5 5.91s-2.16 5.43-5 5.91v2.02c3.95-.49 7-3.85 7-7.93s-3.05-7.44-7-7.93z',
  rotR: 'M15.55 5.55 11 1v3.07C7.06 4.56 4 7.92 4 12s3.05 7.44 7 7.93v-2.02c-2.84-.48-5-2.94-5-5.91s2.16-5.43 5-5.91V10l4.55-4.45zM19.93 11c-.17-1.39-.72-2.73-1.62-3.89l-1.42 1.42c.54.75.88 1.6 1.02 2.47h2.02zM13 17.9v2.02c1.39-.17 2.74-.71 3.9-1.61l-1.44-1.44c-.75.54-1.59.89-2.46 1.03zm3.89-2.42 1.42 1.41c.9-1.16 1.45-2.5 1.62-3.89h-2.02c-.14.87-.48 1.72-1.02 2.48z',
  edit: 'M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04a.996.996 0 0 0 0-1.41l-2.34-2.34a.996.996 0 0 0-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z',
  play: 'M8 5v14l11-7z', pause: 'M6 19h4V5H6v14zm8-14v14h4V5h-4z',
  info: 'M11 7h2v2h-2zm0 4h2v6h-2zm1-9C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm0 18c-4.41 0-8-3.59-8-8s3.59-8 8-8 8 3.59 8 8-3.59 8-8 8z',
  more: 'M12 8c1.1 0 2-.9 2-2s-.9-2-2-2-2 .9-2 2 .9 2 2 2zm0 2c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0 6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2z',
  save: 'M17 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14c1.1 0 2-.9 2-2V7l-4-4zm-5 16c-1.66 0-3-1.34-3-3s1.34-3 3-3 3 1.34 3 3-1.34 3-3 3zm3-10H5V5h10v4z',
  crop: 'M17 15h2V7c0-1.1-.9-2-2-2H9v2h8v8zM7 17V1H5v4H1v2h4v10c0 1.1.9 2 2 2h10v4h2v-4h4v-2H7z',
  select: 'M3 5v4h2V5h4V3H5c-1.1 0-2 .9-2 2zm2 10H3v4c0 1.1.9 2 2 2h4v-2H5v-4zm14 4h-4v2h4c1.1 0 2-.9 2-2v-4h-2v4zm0-16h-4v2h4v4h2V5c0-1.1-.9-2-2-2z',
  resize: 'M19 12h-2v3h-3v2h5v-5zM7 9h3V7H5v5h2V9zm14-6H3c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h18c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16.01H3V4.99h18v14.02z',
  tune: 'M3 17v2h6v-2H3zM3 5v2h10V5H3zm10 16v-2h8v-2h-8v-2h-2v6h2zM7 9v2H3v2h4v2h2V9H7zm14 4v-2H11v2h10zm-6-4h2V7h4V5h-4V3h-2v6z',
  pen: 'M7 14c-1.66 0-3 1.34-3 3 0 1.31-1.16 2-2 2 .92 1.22 2.49 2 4 2 2.21 0 4-1.79 4-4 0-1.66-1.34-3-3-3zm13.71-9.37-1.34-1.34a.996.996 0 0 0-1.41 0L9 12.25 11.75 15l8.96-8.96a.996.996 0 0 0 0-1.41z',
  line: 'M3.3 19.3 19.3 3.3l1.4 1.4L4.7 20.7z', arrow: 'M9 5v2h6.59L4 18.59 5.41 20 17 8.41V15h2V5z',
  rect: 'M18 4H6c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V6c0-1.1-.9-2-2-2zm0 14H6V6h12v12z',
  ellipse: 'M12 2C6.47 2 2 6.47 2 12s4.47 10 10 10 10-4.47 10-10S17.53 2 12 2zm0 18c-4.41 0-8-3.59-8-8s3.59-8 8-8 8 3.59 8 8-3.59 8-8 8z',
  text: 'M5 4v3h5.5v12h3V7H19V4z',
  mosaic: 'M20 2H4c-1.1 0-2 .9-2 2v16c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zM8 20H4v-4h4v4zm0-6H4v-4h4v4zm0-6H4V4h4v4zm6 12h-4v-4h4v4zm0-6h-4v-4h4v4zm0-6h-4V4h4v4zm6 12h-4v-4h4v4zm0-6h-4v-4h4v4zm0-6h-4V4h4v4z',
  marker: 'M17.75 7 14 3.25l-10 10V17h3.75l10-10zm2.96-2.96a.996.996 0 0 0 0-1.41L18.37.29a.996.996 0 0 0-1.41 0L15 2.25 18.75 6l1.96-1.96zM2 20h20v4H2z',
  undo: 'M12.5 8c-2.65 0-5.05.99-6.9 2.6L2 7v9h9l-3.62-3.62c1.39-1.16 3.16-1.88 5.12-1.88 3.54 0 6.55 2.31 7.6 5.5l2.37-.78C21.08 11.03 17.15 8 12.5 8z',
  redo: 'M18.4 10.6C16.55 8.99 14.15 8 11.5 8c-4.65 0-8.58 3.03-9.96 7.22L3.9 16c1.05-3.19 4.05-5.5 7.6-5.5 1.95 0 3.73.72 5.12 1.88L13 16h9V7l-3.6 3.6z',
  copy: 'M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z',
  paste: 'M19 2h-4.18C14.4.84 13.3 0 12 0S9.6.84 9.18 2H5c-1.1 0-2 .9-2 2v16c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm-7 0c.55 0 1 .45 1 1s-.45 1-1 1-1-.45-1-1 .45-1 1-1zm7 18H5V4h2v3h10V4h2v16z',
  trash: 'M6 19c0 1.1.9 2 2 2h8c1.1 0 2-.9 2-2V7H6v12zM19 4h-3.5l-1-1h-5l-1 1H5v2h14V4z',
  close: 'M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z',
  check: 'M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z',
  full: 'M7 14H5v5h5v-2H7v-3zm-2-4h2V7h3V5H5v5zm12 7h-3v2h5v-5h-2v3zM14 5v2h3v3h2V5h-5z',
  fullExit: 'M5 16h3v3h2v-5H5v2zm3-8H5v2h5V5H8v3zm6 11h2v-3h3v-2h-5v5zm2-11V5h-2v5h5V8h-3z',
  wall: 'M4 4h7V2H4c-1.1 0-2 .9-2 2v7h2V4zm6 9-4 5h12l-3-4-2.03 2.71L10 13zm7-4.5c0-.83-.67-1.5-1.5-1.5S14 7.67 14 8.5s.67 1.5 1.5 1.5S17 9.33 17 8.5zM20 2h-7v2h7v7h2V4c0-1.1-.9-2-2-2zm0 18h-7v2h7c1.1 0 2-.9 2-2v-7h-2v7zM4 13H2v7c0 1.1.9 2 2 2h7v-2H4v-7z',
  mini: 'M19 7h-8v6h8V7zm2-4H3c-1.1 0-2 .9-2 2v14c0 1.1.9 1.98 2 1.98h18c1.1 0 2-.88 2-1.98V5c0-1.1-.9-2-2-2zm0 16.01H3V4.98h18v14.03z',
  batch: 'M22 16V4c0-1.1-.9-2-2-2H8c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2zm-11-4 2.03 2.71L16 11l4 5H8l3-4zM2 6v14c0 1.1.9 2 2 2h14v-2H4V6H2z',
  settings: 'M19.14 12.94c.04-.3.06-.61.06-.94 0-.32-.02-.64-.07-.94l2.03-1.58a.49.49 0 0 0 .12-.61l-1.92-3.32a.488.488 0 0 0-.59-.22l-2.39.96c-.5-.38-1.03-.7-1.62-.94l-.36-2.54a.484.484 0 0 0-.48-.41h-3.84c-.24 0-.43.17-.47.41l-.36 2.54c-.59.24-1.13.57-1.62.94l-2.39-.96c-.22-.08-.47 0-.59.22L2.74 8.87c-.12.21-.08.47.12.61l2.03 1.58c-.05.3-.09.63-.09.94s.02.64.07.94l-2.03 1.58a.49.49 0 0 0-.12.61l1.92 3.32c.12.22.37.29.59.22l2.39-.96c.5.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54c.59-.24 1.13-.56 1.62-.94l2.39.96c.22.08.47 0 .59-.22l1.92-3.32c.12-.22.07-.47-.12-.61l-2.01-1.58zM12 15.6c-1.98 0-3.6-1.62-3.6-3.6s1.62-3.6 3.6-3.6 3.6 1.62 3.6 3.6-1.62 3.6-3.6 3.6z',
  music: 'M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z',
  shuffle: 'M10.59 9.17 5.41 4 4 5.41l5.17 5.17 1.42-1.41zM14.5 4l2.04 2.04L4 18.59 5.41 20 17.96 7.46 20 9.5V4h-5.5zm.33 9.41-1.41 1.41 3.13 3.13L14.5 20H20v-5.5l-2.04 2.04-3.13-3.13z',
  repeat: 'M7 7h10v3l4-4-4-4v3H5v6h2V7zm10 10H7v-3l-4 4 4 4v-3h12v-6h-2v4z',
  skipNext: 'M6 18l8.5-6L6 6v12zM16 6v12h2V6h-2z', skipPrev: 'M6 6h2v12H6zm3.5 6 8.5 6V6z',
  vol: 'M3 9v6h4l5 5V4L7 9H3zm13.5 3A4.5 4.5 0 0 0 14 7.97v8.05c1.48-.73 2.5-2.25 2.5-4.02zM14 3.23v2.06c2.89.86 5 3.54 5 6.71s-2.11 5.85-5 6.71v2.06c4.01-.91 7-4.49 7-8.77s-2.99-7.86-7-8.77z',
  flipH: 'M15 21h2v-2h-2v2zm4-12h2V7h-2v2zM3 5v14c0 1.1.9 2 2 2h4v-2H5V5h4V3H5c-1.1 0-2 .9-2 2zm16-2v2h2c0-1.1-.9-2-2-2zm-8 20h2V1h-2v22zm8-6h2v-2h-2v2zM15 5h2V3h-2v2zm4 8h2v-2h-2v2zm0 8c1.1 0 2-.9 2-2h-2v2z',
  pin: 'M16 9V4h1c.55 0 1-.45 1-1s-.45-1-1-1H7c-.55 0-1 .45-1 1s.45 1 1 1h1v5c0 1.66-1.34 3-3 3v2h5.97v7l1 1 1-1v-7H19v-2c-1.66 0-3-1.34-3-3z',
  openNew: 'M19 19H5V5h7V3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14c1.1 0 2-.9 2-2v-7h-2v7zM14 3v2h3.59l-9.83 9.83 1.41 1.41L19 6.41V10h2V3h-7z',
  image: 'M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z',
  pin2: 'M12 2C8.13 2 5 5.13 5 9c0 5.25 7 13 7 13s7-7.75 7-13c0-3.87-3.13-7-7-7zm0 9.5a2.5 2.5 0 0 1 0-5 2.5 2.5 0 0 1 0 5z',
  print: 'M19 8H5c-1.66 0-3 1.34-3 3v6h4v4h12v-4h4v-6c0-1.66-1.34-3-3-3zm-3 11H8v-5h8v5zm3-7c-.55 0-1-.45-1-1s.45-1 1-1 1 .45 1 1-.45 1-1 1zm-1-9H6v4h12V3z',
  strip: 'M7 19h10V4H7v15zm-5-2h4V6H2v11zM18 6v11h4V6h-4z',
  auto: 'M7.5 5.6 10 7 8.6 4.5 10 2 7.5 3.4 5 2l1.4 2.5L5 7zm12 9.8L17 14l1.4 2.5L17 19l2.5-1.4L22 19l-1.4-2.5L22 14zM22 2l-2.5 1.4L17 2l1.4 2.5L17 7l2.5-1.4L22 7l-1.4-2.5zm-7.63 5.29a.996.996 0 0 0-1.41 0L1.29 18.96a.996.996 0 0 0 0 1.41l2.34 2.34c.39.39 1.02.39 1.41 0L16.7 11.05a.996.996 0 0 0 0-1.41l-2.33-2.35zm-1.03 5.49-2.12-2.12 2.44-2.44 2.12 2.12-2.44 2.44z',
  rename: 'M5 17h14v2H5zm6.6-14.5L4 10.1V14h3.9l7.6-7.6-3.9-3.9zm-.8 9.5H6v-1.2l5.6-5.6 1.2 1.2L7.2 12z',
  sort: 'M3 18h6v-2H3v2zM3 6v2h18V6H3zm0 7h12v-2H3v2z', folder: 'M10 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2h-8l-2-2z',
};
const ic = (n, cls = '') => `<svg class="i ${cls}" viewBox="0 0 24 24"><path d="${IC[n] || ''}"/></svg>`;

// ---------- 서버 ----------
const API = {
  async get(u) { const r = await fetch(u); const t = await r.text(); let j; try { j = JSON.parse(t); } catch { j = t; } if (!r.ok) throw new Error((j && j.error) || t || r.statusText); return j; },
  async post(u, body) {
    const r = await fetch(u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) });
    const t = await r.text(); let j = null; try { j = t ? JSON.parse(t) : null; } catch { j = t; }
    if (!r.ok) { const e = new Error((j && j.error) || t || r.statusText); e.status = r.status; throw e; }
    return j;
  },
};
let S = {};
async function loadSettings() { try { S = await API.get('/api/settings'); } catch { S = {}; } }
function saveSettings(p) { Object.assign(S, p); return API.post('/api/settings', p).catch(() => { }); }

// ---------- 작은 도구들 ----------
function toast(msg, opt = {}) {
  const t = h(`<div class="toast${opt.err ? ' err' : ''}"><span>${esc(msg)}</span></div>`);
  if (opt.action) { const b = h(`<button>${esc(opt.action)}</button>`); b.onclick = () => { opt.onAction(); t.remove(); }; t.appendChild(b); }
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), opt.ms || (opt.action ? 6000 : 2600));
  return t;
}
const fmtSize = (n) => n >= 1e9 ? (n / 1e9).toFixed(2) + 'GB' : n >= 1e6 ? (n / 1e6).toFixed(1) + 'MB' : n >= 1e3 ? Math.round(n / 1e3) + 'KB' : n + 'B';
const fmtDate = (ms) => { const d = new Date(ms); const p = (x) => String(x).padStart(2, '0'); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`; };
const baseName = (p) => String(p).split(/[\\/]/).pop();
const dirName = (p) => String(p).replace(/[\\/][^\\/]*$/, '');
const extOf = (p) => (String(p).match(/\.([^.\\/]+)$/) || ['', ''])[1].toLowerCase();
const stem = (p) => baseName(p).replace(/\.[^.]+$/, '');
const BROWSER_EXT = new Set(['jpg', 'jpeg', 'jpe', 'jfif', 'pjpeg', 'pjp', 'png', 'apng', 'gif', 'webp', 'avif', 'bmp', 'dib', 'ico', 'cur', 'svg']);
const imgURL = (it) => (BROWSER_EXT.has(it.ext || extOf(it.path)) ? '/file?path=' : '/img?path=') + encodeURIComponent(it.path) + '&t=' + (it.mtime || 0);

let menuEl = null, menuAt = 0;
function closeMenu() { if (menuEl) { menuEl.remove(); menuEl = null; } }
// items: {icon,label,k,fn,dis,on,sub:[…]} | '-' | {head}
// 메뉴를 연 버튼을 다시 누르면 닫기만 함 (다시 열지 않음)
let menuAnchor = null, downBtn = null, menuToggled = null;
function popMenu(x, y, items, parent) {
  if (!parent) {
    closeMenu();
    if (menuToggled && menuToggled === downBtn && performance.now() - menuToggled._t < 800) { menuToggled = null; return h('<div class="menu"></div>'); }
    menuToggled = null; menuAnchor = downBtn;
  }
  const m = h('<div class="menu"></div>');
  for (const it of items) {
    if (!it) continue;
    if (it === '-') { m.appendChild(h('<hr>')); continue; }
    if (it.head) { m.appendChild(h(`<div class="mh">${esc(it.head)}</div>`)); continue; }
    const d = h(`<div class="mi${it.dis ? ' dis' : ''}">${it.on !== undefined ? `<span class="chk">${it.on ? '✓' : ''}</span>` : it.icon ? ic(it.icon) : '<span style="width:20px"></span>'}<span>${esc(it.label)}</span>${it.sub ? '<span class="k">›</span>' : it.k ? `<span class="k">${esc(it.k)}</span>` : ''}</div>`);
    if (it.sub) {
      let subEl = null;
      const open = () => { if (subEl) return; $$('.menu.sub', m).forEach(x => x.remove()); const r = d.getBoundingClientRect(); subEl = popMenu(r.right - 4, r.top - 6, it.sub, m); subEl.classList.add('sub'); m.appendChild(subEl); };
      d.onmouseenter = open; d.onclick = (e) => { e.stopPropagation(); open(); };
      d.onmouseleave = (e) => { if (subEl && !subEl.contains(e.relatedTarget)) { subEl.remove(); subEl = null; } };
    } else d.onclick = (e) => { e.stopPropagation(); closeMenu(); it.fn && it.fn(); };
    m.appendChild(d);
  }
  if (parent) { m.style.left = x + 'px'; m.style.top = y + 'px'; setTimeout(() => fitMenu(m), 0); return m; }
  document.body.appendChild(m);
  m.style.left = x + 'px'; m.style.top = y + 'px'; fitMenu(m);
  menuEl = m; menuAt = performance.now();
  return m;
}
function fitMenu(m) {
  let r = m.getBoundingClientRect();
  if (r.right > innerWidth - 6) m.style.left = Math.max(6, (m.classList.contains('sub') ? r.left - r.width - (r.width - 10) : innerWidth - r.width - 6)) + 'px';
  r = m.getBoundingClientRect();
  if (r.bottom <= innerHeight - 6) return;
  const below = innerHeight - r.top - 6;
  // 아래 공간이 넉넉하면 위로 밀어 올리지 말고 스크롤로 (밀어 올리면 메뉴를 연 버튼을 덮어서 다시 눌러 닫을 수 없음)
  if (!m.classList.contains('sub') && below >= 220) { m.style.maxHeight = below + 'px'; m.style.overflowY = 'auto'; return; }
  m.style.maxHeight = (innerHeight - 12) + 'px'; m.style.overflowY = 'auto';
  m.style.top = Math.max(6, innerHeight - Math.min(r.height, innerHeight - 12) - 6) + 'px';
}
document.addEventListener('pointerdown', (e) => {
  downBtn = e.target.closest ? e.target.closest('button') : null;
  if (menuEl && !e.target.closest('.menu') && performance.now() - menuAt > 50) {
    if (downBtn && downBtn === menuAnchor) { menuToggled = downBtn; downBtn._t = performance.now(); }
    closeMenu();
  }
}, true);

// 대화 상자
let modalStack = [];
// 대화 상자는 겹쳐 열 수 있음 (저장 창 위에 확인 창 등)
function openModal(html, opt = {}) {
  const box = $('#modal');
  const wrap = h('<div class="mwrap"></div>');
  const d = h(html);
  wrap.appendChild(d); box.appendChild(wrap); box.classList.add('on');
  modalStack.push({ wrap, opt });
  wrap.onpointerdown = (e) => { if (e.target === wrap && opt.dismiss !== false) closeModal(); };
  const f = d.querySelector('[autofocus]'); if (f) setTimeout(() => { f.focus(); f.select && f.select(); }, 30);
  return d;
}
function closeModal(v) {
  const t = modalStack.pop(); if (!t) return;
  t.wrap.remove();
  if (!modalStack.length) $('#modal').classList.remove('on');
  if (t.opt.onClose) t.opt.onClose(v);
}
const modalOpen = () => modalStack.length > 0;
function confirmBox(title, msg, ok = '확인', opt = {}) {
  return new Promise(res => {
    const d = openModal(`<div class="dlg"><div class="dh"><h2>${esc(title)}</h2></div><div class="db"><p class="note" style="font-size:14px;color:var(--text);white-space:pre-line">${esc(msg)}</p></div>
      <div class="df">${opt.alt ? `<button class="btn ghost alt">${esc(opt.alt)}</button>` : ''}<button class="btn cancel">취소</button><button class="btn ${opt.danger ? 'danger' : 'pri'} ok" autofocus>${esc(ok)}</button></div></div>`, { onClose: (v) => res(v || false) });
    d.querySelector('.ok').onclick = () => closeModal(true);
    d.querySelector('.cancel').onclick = () => closeModal(false);
    if (opt.alt) d.querySelector('.alt').onclick = () => closeModal('alt');
  });
}
function promptBox(title, label, value, ok = '확인') {
  return new Promise(res => {
    const d = openModal(`<div class="dlg"><div class="dh"><h2>${esc(title)}</h2></div><div class="db"><div class="field"><span>${esc(label)}</span><input type="text" value="${esc(value)}" autofocus></div></div>
      <div class="df"><button class="btn cancel">취소</button><button class="btn pri ok">${esc(ok)}</button></div></div>`, { onClose: (v) => res(v ?? null) });
    const inp = d.querySelector('input');
    // 확장자 앞까지만 선택
    setTimeout(() => { const i = value.lastIndexOf('.'); inp.setSelectionRange(0, i > 0 ? i : value.length); }, 40);
    inp.onkeydown = (e) => { if (e.key === 'Enter') closeModal(inp.value); };
    d.querySelector('.ok').onclick = () => closeModal(inp.value);
    d.querySelector('.cancel').onclick = () => closeModal(null);
  });
}

// ---------- 보기 상태 ----------
const V = {
  items: [], idx: -1, dir: '', listId: '', cur: null, el: null, seq: 0,
  scale: 1, tx: 0, ty: 0, fitted: true, natW: 0, natH: 0,
  sel: new Set(), cache: new Map(),

  stage: null, layer: null,
  init() {
    this.stage = $('#stage'); this.layer = $('#layer');
    new ResizeObserver(() => { if (this.fitted) this.fit(); else this.clamp(); Ed.drawOverlay(); }).observe(this.stage);
  },
  // 폴더 목록 불러오기
  async loadList(q) {
    const p = new URLSearchParams(q);
    const d = await API.get('/api/folder?' + p.toString());
    this.items = d.items || []; this.dir = d.dir || ''; this.listId = q.list || '';
    this.sel.clear();
    Strip.render();
    return d.index || 0;
  },
  async open(q) {
    try {
      const i = await this.loadList(q);
      if (!this.items.length) { showEmpty(q.path ? '이 폴더에는 열 수 있는 사진이 없습니다' : ''); return; }
      await this.show(i);
      if (q.ss === '1') SS.start(this.items, q.path && this.items[i] && this.items[i].path === q.path ? i : 0);
    } catch (e) { showError(e.message); }
  },
  async show(i, opt = {}) {
    if (!this.items.length) return;
    i = (i + this.items.length) % this.items.length;
    if (Ed.active && !(await Ed.leave())) return;
    const it = this.items[i];
    this.idx = i;
    const seq = ++this.seq;
    hideEmpty(); $('#err').hidden = true;
    const lt = setTimeout(() => { if (seq === this.seq) $('#loading').hidden = false; }, 150);
    Strip.mark();
    try {
      const img = await this.loadImg(it);
      if (seq !== this.seq) return;
      this.setImage(img, { path: it.path, name: it.name, size: it.size, mtime: it.mtime, ext: it.ext || extOf(it.path) }, opt);
      this.prefetch(i);
      history.replaceState(null, '', '#/view?' + new URLSearchParams(this.listId ? { list: this.listId, path: it.path } : { path: it.path }).toString());
    } catch (e) {
      if (seq !== this.seq) return;
      this.clearImage();
      this.cur = { path: it.path, name: it.name, size: it.size, ext: it.ext, broken: true };
      updateTitle();
      showError(e.message, it);
    } finally { clearTimeout(lt); if (seq === this.seq) $('#loading').hidden = true; }
  },
  loadImg(it) {
    const key = it.path + '|' + it.mtime;
    let p = this.cache.get(key);
    if (!p) {
      p = new Promise((res, rej) => {
        const img = new Image();
        img.decoding = 'async';
        img.onload = () => res(img);
        img.onerror = async () => {
          let msg = '이 파일을 열 수 없습니다';
          try { const r = await fetch(img.src); if (!r.ok) msg = (await r.text()).trim() || msg; } catch { }
          this.cache.delete(key);
          rej(new Error(msg));
        };
        img.src = imgURL(it);
      });
      this.cache.set(key, p);
      if (this.cache.size > 8) this.cache.delete(this.cache.keys().next().value);
    }
    return p;
  },
  prefetch(i) {
    for (const d of [1, -1, 2]) { const it = this.items[(i + d + this.items.length) % this.items.length]; if (it && this.items.length > 1) this.loadImg(it).catch(() => { }); }
  },
  setImage(el, info, opt = {}) {
    this.layer.innerHTML = '';
    el.draggable = false;
    this.layer.appendChild(el);
    this.el = el;
    this.natW = el.naturalWidth || el.width; this.natH = el.naturalHeight || el.height;
    this.cur = Object.assign(info, { w: this.natW, h: this.natH });
    this.layer.classList.toggle('alpha', /png|gif|webp|svg|ico|avif/.test(info.ext || ''));
    if (!opt.keepView) this.fit(); else this.apply();
    updateTitle();
    $('#stage').classList.toggle('single', this.items.length < 2);
    if (P.sideOpen === 'info') P.info();
  },
  clearImage() { this.layer.innerHTML = ''; this.el = null; this.natW = this.natH = 0; },
  // 화면 맞춤
  fit(mode) {
    if (!this.natW) return;
    const r = this.stage.getBoundingClientRect();
    const pad = document.body.classList.contains('full') || MODE !== 'main' ? 0 : 16;
    let s = Math.min((r.width - pad) / this.natW, (r.height - pad) / this.natH);
    mode = mode || S.fit || 'fit';
    if (mode === 'fit') s = Math.min(1, s);
    if (mode === 'actual') s = 1;
    this.scale = Math.max(0.01, s); this.fitted = true;
    this.tx = (r.width - this.natW * this.scale) / 2; this.ty = (r.height - this.natH * this.scale) / 2;
    this.apply();
  },
  apply() {
    this.layer.style.transform = `translate(${Math.round(this.tx)}px,${Math.round(this.ty)}px) scale(${this.scale})`;
    this.layer.classList.toggle('pixel', this.scale >= (S.smooth === false ? 1.01 : 3));
    const z = $('#zoomVal'); if (z) z.textContent = Math.round(this.scale * 100) + '%';
    const big = this.natW * this.scale > this.stage.clientWidth + 1 || this.natH * this.scale > this.stage.clientHeight + 1;
    this.stage.classList.toggle('grab', big && !Ed.tool);
    Ed.drawOverlay();
  },
  clamp() {
    const r = this.stage.getBoundingClientRect(), w = this.natW * this.scale, hh = this.natH * this.scale;
    this.tx = w <= r.width ? (r.width - w) / 2 : Math.min(0, Math.max(r.width - w, this.tx));
    this.ty = hh <= r.height ? (r.height - hh) / 2 : Math.min(0, Math.max(r.height - hh, this.ty));
    this.apply();
  },
  zoomAt(ns, cx, cy) {
    if (!this.natW) return;
    ns = Math.max(0.02, Math.min(40, ns));
    if (cx === undefined) { const r = this.stage.getBoundingClientRect(); cx = r.width / 2; cy = r.height / 2; }
    const ix = (cx - this.tx) / this.scale, iy = (cy - this.ty) / this.scale;
    this.scale = ns; this.tx = cx - ix * ns; this.ty = cy - iy * ns; this.fitted = false;
    this.clamp();
  },
  zoomStep(dir, cx, cy) {
    const steps = [0.02, 0.05, 0.1, 0.15, 0.2, 0.25, 0.33, 0.5, 0.67, 0.75, 1, 1.25, 1.5, 2, 3, 4, 5, 6, 8, 10, 12, 16, 20, 30, 40];
    let ns = this.scale;
    if (dir > 0) ns = steps.find(s => s > this.scale * 1.01) || 40; else ns = [...steps].reverse().find(s => s < this.scale * 0.99) || 0.02;
    this.zoomAt(ns, cx, cy);
  },
  // 화면 좌표 → 그림 좌표
  toImg(cx, cy) { return { x: (cx - this.tx) / this.scale, y: (cy - this.ty) / this.scale }; },
  toScr(x, y) { return { x: x * this.scale + this.tx, y: y * this.scale + this.ty }; },
  next(d = 1) { if (this.items.length > 1) this.show(this.idx + d); },
  curItem() { return this.items[this.idx]; },
};

function updateTitle() {
  const c = V.cur;
  const fn = $('#fname'), fm = $('#fmeta');
  const cb = $('#bClose'); if (cb) cb.disabled = !c;
  if (!c) { fn.textContent = 'MineImageViewer'; fm.textContent = ''; document.title = 'MineImageViewer'; return; }
  const name = c.name || '이름 없음';
  fn.textContent = name; fn.classList.toggle('dirty', !!(Ed.active && Ed.dirty));
  const parts = [];
  if (V.items.length && !c.doc) parts.push(`${V.idx + 1} / ${V.items.length}`);
  if (c.w) parts.push(`${c.w} × ${c.h}`);
  if (c.size) parts.push(fmtSize(c.size));
  if (c.doc) parts.push('저장 안 됨');
  fm.textContent = parts.join('  ·  ');
  document.title = (MODE === 'mini' ? 'MineImageViewer 미니 - ' : '') + name + (MODE === 'mini' ? '' : ' - MineImageViewer');
  $('#bPrev').disabled = $('#bNext').disabled = V.items.length < 2;
}

function showError(msg, it) {
  const e = $('#err');
  const needTool = /ffmpeg|변환 도구/.test(msg);
  e.innerHTML = `<b>${esc(it ? it.name : '열 수 없습니다')}</b><div>${esc(msg)}</div><div style="display:flex;gap:8px;margin-top:6px">
    ${needTool ? `<button class="btn pri tool">${ic('auto', 'sm')}변환 도구 받기</button>` : ''}
    ${it ? `<button class="btn reveal">${ic('folder', 'sm')}탐색기에서 보기</button><button class="btn other">${ic('openNew', 'sm')}다른 프로그램으로 열기</button>` : ''}</div>`;
  e.hidden = false;
  if (it) { e.querySelector('.reveal').onclick = () => API.post('/api/file/op', { Op: 'reveal', Path: it.path }); e.querySelector('.other').onclick = () => API.post('/api/file/op', { Op: 'openwith', Path: it.path }); }
  if (needTool) e.querySelector('.tool').onclick = () => Tools.fetchAndRetry();
}

const Tools = {
  async fetchAndRetry() {
    await API.post('/api/tools');
    const t = toast('변환 도구(ffmpeg) 준비 중…', { ms: 600000 });
    for (; ;) {
      await sleep(800);
      const s = await API.get('/api/tools');
      t.querySelector('span').textContent = s.status || '준비 중…';
      if (!s.busy) { t.remove(); if (s.error) toast(s.error, { err: true }); else { V.cache.clear(); V.show(V.idx); } return; }
    }
  },
};

// ---------- 시작 화면 ----------
async function showEmpty(note) {
  V.clearImage(); V.cur = null; V.items = []; Strip.render(); updateTitle();
  const e = $('#empty');
  const rec = (S.recent || []).slice(0, 8);
  let sys = {}; try { sys = await API.get('/api/sys'); } catch { }
  e.innerHTML = `<img class="logo" src="/icon.png" alt=""><h1>${note ? esc(note) : 'MineImageViewer'}</h1>
    <p>사진 파일이나 폴더를 이 창에 끌어다 놓거나, 아래에서 여세요.<br>캡처한 그림은 Ctrl+V로 바로 열 수 있습니다.</p>
    <div class="acts"><button class="btn pri o">${ic('open', 'sm')}사진 열기</button><button class="btn f">${ic('folder', 'sm')}폴더 열기</button><button class="btn p">${ic('paste', 'sm')}붙여넣기 (Ctrl+V)</button></div>
    ${S.askDefault && sys.installed ? `<div class="banner">${ic('image')}<div class="tx"><b>Windows 기본 사진 앱으로 쓸까요?</b>사진을 두 번 클릭하면 MineImageViewer로 열리게 합니다.</div><button class="btn sm pri da">설정 열기</button><button class="ib dn" title="다시 묻지 않기">${ic('close', 'sm')}</button></div>` : ''}
    ${rec.length ? `<div class="recent"><div class="h">최근 연 폴더</div>${rec.map(r => `<button data-p="${esc(r)}">${ic('folder', 'sm')}<span>${esc(baseName(r) || r)}</span><small>${esc(r)}</small></button>`).join('')}</div>` : ''}`;
  if (sys.version) { const cr = document.createElement('div'); cr.className = 'cr'; cr.textContent = 'MineImageViewer ' + sys.version + ' · © octopusy'; e.appendChild(cr); }
  e.hidden = false;
  e.querySelector('.o').onclick = openFiles;
  e.querySelector('.f').onclick = openFolderPick;
  e.querySelector('.p').onclick = () => openClip();
  $$('.recent button', e).forEach(b => b.onclick = () => go({ path: b.dataset.p }));
  const da = e.querySelector('.da'); if (da) da.onclick = () => API.post('/api/sys', { Op: 'defaultApps' });
  const dn = e.querySelector('.dn'); if (dn) dn.onclick = () => { saveSettings({ askDefault: false }); dn.closest('.banner').remove(); };
}
function hideEmpty() { $('#empty').hidden = true; }

// 보고 있는 사진 닫기 → 시작 화면
async function closeImage() {
  if (SS.active) SS.stop();
  if (Ed.active && !(await Ed.leave())) return;
  if (P.sideOpen) P.close();
  V.seq++; V.items = []; V.idx = -1; V.dir = ''; V.listId = ''; V.sel.clear();
  $('#err').hidden = true; $('#loading').hidden = true;
  history.replaceState(null, '', '#/');
  showEmpty();
}

function go(q) { location.hash = '#/view?' + new URLSearchParams(q).toString(); }
async function openFiles() {
  const d = await API.get('/api/pick?initial=' + encodeURIComponent(V.dir || ''));
  const ps = d.paths || [];
  if (ps.length === 1) go({ path: ps[0] });
  else if (ps.length > 1) { const r = await API.post('/api/cmd', { action: 'open', paths: ps }); }
}
async function openFolderPick() {
  const d = await API.get('/api/pick?kind=folder&title=' + encodeURIComponent('사진 폴더 고르기') + '&initial=' + encodeURIComponent(V.dir || ''));
  if (d.ok) go({ path: d.path });
}

// ---------- 필름스트립 ----------
const Strip = {
  el: null, lastSel: -1,
  render() {
    const s = this.el = $('#strip');
    s.classList.toggle('off', S.filmstrip === false || V.items.length < 2 || MODE !== 'main');
    s.innerHTML = '';
    if (V.items.length < 2) return;
    const frag = document.createDocumentFragment();
    V.items.forEach((it, i) => {
      const d = document.createElement('div');
      d.className = 'th'; d.dataset.i = i; d.title = it.name;
      d.innerHTML = `<img loading="lazy" src="/thumb?path=${encodeURIComponent(it.path)}&t=${it.mtime}" alt="" onerror="this.style.visibility='hidden'"><span class="ex">${esc(it.ext)}</span>`;
      frag.appendChild(d);
    });
    s.appendChild(frag);
    this.mark();
  },
  mark() {
    if (!this.el) return;
    $$('.th.cur', this.el).forEach(x => x.classList.remove('cur'));
    const c = this.el.children[V.idx];
    if (c) { c.classList.add('cur'); c.scrollIntoView({ block: 'nearest', inline: 'center', behavior: 'smooth' }); }
    $$('.th', this.el).forEach((x, i) => x.classList.toggle('sel', V.sel.has(i)));
  },
  init() {
    const s = $('#strip');
    s.addEventListener('click', (e) => {
      const t = e.target.closest('.th'); if (!t) return;
      const i = +t.dataset.i;
      if (e.ctrlKey) { V.sel.has(i) ? V.sel.delete(i) : V.sel.add(i); this.lastSel = i; this.mark(); return; }
      if (e.shiftKey && this.lastSel >= 0) { const [a, b] = [Math.min(this.lastSel, i), Math.max(this.lastSel, i)]; for (let k = a; k <= b; k++) V.sel.add(k); this.mark(); return; }
      V.sel.clear(); this.lastSel = i; V.show(i);
    });
    s.addEventListener('contextmenu', (e) => {
      const t = e.target.closest('.th'); if (!t) return;
      e.preventDefault();
      const i = +t.dataset.i;
      if (!V.sel.has(i)) { V.sel.clear(); V.sel.add(i); this.mark(); }
      popMenu(e.clientX, e.clientY, selectionMenu());
    });
    s.addEventListener('wheel', (e) => { if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) { s.scrollLeft += e.deltaY; e.preventDefault(); } }, { passive: false });
  },
};
function selectedItems() { return [...V.sel].sort((a, b) => a - b).map(i => V.items[i]).filter(Boolean); }
function selectionMenu() {
  const its = selectedItems();
  const n = its.length;
  return [
    { head: `${n}장 선택됨 (Ctrl·Shift+클릭으로 고르기)` },
    { icon: 'play', label: '고른 사진으로 슬라이드쇼', fn: () => SS.start(its, 0) },
    { icon: 'batch', label: '고른 사진 한꺼번에 변환…', fn: () => P.batch(its.map(x => x.path)) },
    { icon: 'wall', label: n > 1 ? '바탕 화면 배경 슬라이드쇼로' : '바탕 화면 배경으로', fn: () => setWallpaper(its.map(x => x.path)) },
    '-',
    { icon: 'trash', label: `휴지통으로 (${n}장)`, fn: () => trashMany(its) },
    { label: '선택 해제', fn: () => { V.sel.clear(); Strip.mark(); } },
  ];
}
async function trashMany(its) {
  if (!(await confirmBox('휴지통으로 보낼까요?', `${its.length}장을 휴지통으로 보냅니다. 휴지통에서 되살릴 수 있습니다.`, '휴지통으로', { danger: true }))) return;
  for (const it of its) { try { await API.post('/api/file/op', { Op: 'trash', Path: it.path }); } catch (e) { toast(e.message, { err: true }); } }
  const curPath = V.cur && V.cur.path;
  const gone = new Set(its.map(x => x.path));
  V.items = V.items.filter(x => !gone.has(x.path)); V.sel.clear();
  if (!V.items.length) { showEmpty('폴더에 사진이 남지 않았습니다'); return; }
  Strip.render();
  const ni = Math.min(V.idx, V.items.length - 1);
  if (gone.has(curPath)) V.show(ni); else { V.idx = V.items.findIndex(x => x.path === curPath); Strip.mark(); updateTitle(); }
  toast(`${its.length}장을 휴지통으로 보냈습니다`);
}

// ---------- 파일 동작 ----------
async function trashCurrent() {
  const it = V.curItem(); if (!it || (V.cur && V.cur.doc)) return;
  if (S.confirmDelete !== false && !(await confirmBox('휴지통으로 보낼까요?', it.name + '\n휴지통에서 되살릴 수 있습니다.', '휴지통으로', { danger: true }))) return;
  try {
    await API.post('/api/file/op', { Op: 'trash', Path: it.path });
    V.items.splice(V.idx, 1); V.sel.clear();
    toast('휴지통으로 보냈습니다');
    if (!V.items.length) { showEmpty('폴더에 사진이 남지 않았습니다'); return; }
    Strip.render();
    V.show(Math.min(V.idx, V.items.length - 1));
  } catch (e) { toast(e.message, { err: true }); }
}
async function renameCurrent() {
  const it = V.curItem(); if (!it || (V.cur && V.cur.doc)) return;
  const n = await promptBox('이름 바꾸기', '새 파일 이름', it.name, '바꾸기');
  if (!n || n === it.name) return;
  try {
    const r = await API.post('/api/file/op', { Op: 'rename', Path: it.path, Name: n });
    it.path = r.path; it.name = baseName(r.path); V.cur.path = r.path; V.cur.name = it.name;
    updateTitle(); Strip.render(); toast('이름을 바꿨습니다');
  } catch (e) { toast(e.message, { err: true }); }
}
async function setWallpaper(paths, style) {
  if (!paths.length) return;
  const t = toast(paths.length > 1 ? '배경 슬라이드쇼 준비 중…' : '배경 화면 바꾸는 중…', { ms: 60000 });
  try { await API.post('/api/wallpaper', { Paths: paths, Style: style || S.wallStyle || 'fill' }); t.remove(); toast(paths.length > 1 ? `사진 ${paths.length}장으로 바탕 화면 슬라이드쇼를 설정했습니다 (${S.wallInterval || 10}분마다)` : '바탕 화면 배경으로 설정했습니다'); }
  catch (e) { t.remove(); toast(e.message, { err: true }); }
}
function wallMenu(paths) {
  const st = [['fill', '채우기 (화면 가득, 넘치는 곳 잘림)'], ['fit', '맞춤 (전체가 보이게)'], ['stretch', '늘이기'], ['center', '가운데'], ['tile', '바둑판식'], ['span', '여러 모니터에 걸치기']];
  return st.map(([k, l]) => ({ on: (S.wallStyle || 'fill') === k, label: l, fn: () => setWallpaper(paths(), k) }));
}
async function copyImage() {
  if (Ed.active) return Ed.copy();
  if (!V.el) return;
  try {
    const c = await canvasFromCurrent();
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Promise(res => c.toBlob(res, 'image/png')) })]);
    toast('그림을 복사했습니다');
  } catch (e) { toast('복사하지 못했습니다: ' + e.message, { err: true }); }
}
function copyPath() { if (V.cur && V.cur.path) navigator.clipboard.writeText(V.cur.path).then(() => toast('경로를 복사했습니다')); }
// 지금 보이는 그림 → 원본 크기 캔버스
async function canvasFromCurrent() {
  if (Ed.active && Ed.cv) return Ed.cv;
  const c = document.createElement('canvas');
  c.width = V.natW; c.height = V.natH;
  c.getContext('2d').drawImage(V.el, 0, 0, V.natW, V.natH);
  return c;
}

// 오른쪽으로 회전(보기 화면): JPEG는 화질 손실 없이 바로 저장, 그 밖에는 편집으로
async function quickRotate(deg) {
  if (!V.el) return;
  if (Ed.active) return Ed.rotate(deg);
  const c = V.cur;
  if (!c.doc && /^(jpg|jpeg|jpe|jfif)$/.test(c.ext)) {
    try {
      await API.post('/api/rotate-lossless', { Path: c.path, Rot: (deg + 360) % 360 });
      const it = V.curItem(); const st = await API.get('/api/folder?path=' + encodeURIComponent(c.path));
      const ni = (st.items || []).find(x => x.path === c.path); if (ni) { it.mtime = ni.mtime; it.size = ni.size; }
      V.cache.clear();
      await V.show(V.idx);
      const th = $('#strip').children[V.idx]; if (th) th.querySelector('img').src = `/thumb?path=${encodeURIComponent(c.path)}&t=${it.mtime}`;
      toast('회전해서 저장했습니다 (화질 그대로)', { action: '되돌리기', onAction: () => quickRotate(-deg) });
    } catch (e) { toast(e.message, { err: true }); }
    return;
  }
  await Ed.begin(); Ed.rotate(deg);
}

// ---------- 메뉴 ----------
// 창이 좁아 위 막대에 다 안 들어가면 덜 쓰는 버튼부터 접어서 '더보기'로 옮김
const FOLD = [
  ['#bShow'], ['#bFull', 'full', '전체 화면', 'F11', () => toggleFull()], ['#bInfo', 'info', '사진 정보', 'I', () => P.toggle('info')],
  ['#bClose'], ['#bRotL', 'rotL', '왼쪽으로 회전', 'Shift+R', () => quickRotate(-90)], ['#bRotR', 'rotR', '오른쪽으로 회전', 'R', () => quickRotate(90)],
  ['#bFit', 'fit', '창에 맞춤', '0', () => V.fit()], ['#bPrev', 'prev', '이전 사진', '←', () => V.next(-1)], ['#bNext', 'next', '다음 사진', '→', () => V.next(1)],
  ['#bZoomOut', 'zoomOut', '축소', '-', () => V.zoomStep(-1)], ['#bZoomIn', 'zoomIn', '확대', '+', () => V.zoomStep(1)],
  ['#bEdit', 'edit', '편집', 'E', () => Ed.active ? Ed.leave() : Ed.begin()], ['#zoomBox'],
];
function fitTop() {
  const top = $('#top'), tl = top && top.querySelector('.tl');
  if (!top || !top.clientWidth) return;
  FOLD.forEach(f => { const e = $(f[0]); e && e.classList.remove('fold'); });
  top.classList.remove('two');
  const tc = $('#zoomBox'), tr = top.querySelector('.tr');
  const over = () => top.scrollWidth > top.clientWidth + 1 || tl.scrollWidth > tl.clientWidth + 1 ||
    (top.classList.contains('two') && !tc.classList.contains('fold') && tr.offsetTop > tc.offsetTop + 4); // 세 줄로 넘어가지 않게
  if (!over()) return;
  top.classList.add('two'); // 한 줄에 다 안 들어가면 먼저 두 줄로 (버튼이 사라지지 않게)
  for (const f of FOLD) { if (!over()) break; const e = $(f[0]); e && e.classList.add('fold'); } // 두 줄로도 모자라면 그때 더보기로
}
function foldedItems() {
  const zb = $('#zoomBox').classList.contains('fold');
  const out = FOLD.filter(f => { const e = f[1] && $(f[0]); return e && (e.classList.contains('fold') || (zb && e.closest('#zoomBox'))); })
    .map(f => ({ icon: f[1], label: f[2], k: f[3], fn: f[4], dis: f[0] !== '#bEdit' && f[0] !== '#bFull' && !V.cur }));
  return out.length ? [...out, '-'] : [];
}
function moreMenu(x, y) {
  const c = V.cur, has = !!V.el, file = c && !c.doc && c.path;
  popMenu(x, y, [
    ...foldedItems(),
    { icon: 'open', label: '사진 열기…', k: 'Ctrl+O', fn: openFiles },
    { icon: 'folder', label: '폴더 열기…', fn: openFolderPick },
    { icon: 'paste', label: '붙여넣은 그림으로 새로 열기', k: 'Ctrl+V', fn: openClip },
    { icon: 'close', label: '사진 닫기 (시작 화면으로)', dis: !V.cur, fn: closeImage },
    '-',
    { icon: 'save', label: '다른 이름으로 저장…', k: 'Ctrl+Shift+S', dis: !has, fn: () => P.saveAs() },
    { icon: 'copy', label: '그림 복사', k: 'Ctrl+C', dis: !has, fn: copyImage },
    { icon: 'copy', label: '파일 경로 복사', k: 'Ctrl+Shift+C', dis: !file, fn: copyPath },
    '-',
    { icon: 'batch', label: '여러 장 한꺼번에 변환…', dis: !V.items.length, fn: () => P.batch() },
    { icon: 'wall', label: '바탕 화면 배경으로', dis: !file, sub: wallMenu(() => [c.path]) },
    { icon: 'wall', label: '이 폴더 사진으로 배경 슬라이드쇼', dis: V.items.length < 2, fn: () => setWallpaper(V.items.map(x => x.path)) },
    { icon: 'mini', label: '작은 창(미니)으로 보기', k: 'M', dis: !file, fn: openMini },
    { icon: 'play', label: '슬라이드쇼', k: 'F5', dis: !V.items.length, fn: () => SS.start(V.items, V.idx) },
    '-',
    { icon: 'rename', label: '이름 바꾸기…', k: 'F2', dis: !file, fn: renameCurrent },
    { icon: 'trash', label: '휴지통으로', k: 'Delete', dis: !file, fn: trashCurrent },
    { icon: 'folder', label: '탐색기에서 보기', dis: !file, fn: () => API.post('/api/file/op', { Op: 'reveal', Path: c.path }) },
    { icon: 'openNew', label: '다른 프로그램으로 열기…', dis: !file, fn: () => API.post('/api/file/op', { Op: 'openwith', Path: c.path }) },
    { icon: 'print', label: '인쇄…', k: 'Ctrl+P', dis: !has, fn: printImage },
    '-',
    { icon: 'sort', label: '정렬', sub: sortMenu() },
    { on: S.filmstrip !== false, label: '아래 사진 줄 보이기', k: 'T', fn: toggleStrip },
    { icon: 'settings', label: '설정…', fn: () => P.settings() },
  ]);
}
function sortMenu() {
  const by = [['name', '이름'], ['date', '수정한 날짜'], ['size', '크기'], ['type', '형식']];
  return [...by.map(([k, l]) => ({ on: (S.sort || 'name') === k, label: l + ' 순', fn: () => setSort(k, S.sortDesc) })), '-',
  { on: !S.sortDesc, label: '오름차순', fn: () => setSort(S.sort || 'name', false) }, { on: !!S.sortDesc, label: '내림차순', fn: () => setSort(S.sort || 'name', true) }];
}
async function setSort(by, desc) {
  await saveSettings({ sort: by, sortDesc: !!desc });
  if (!V.cur || V.listId) return;
  const p = V.cur.path; await V.loadList({ path: p }); V.idx = Math.max(0, V.items.findIndex(x => x.path === p)); Strip.mark(); updateTitle();
}
function toggleStrip() { saveSettings({ filmstrip: S.filmstrip === false }); Strip.render(); setTimeout(() => V.fitted && V.fit(), 30); }
function contextMenu(x, y) {
  const c = V.cur, file = c && !c.doc && c.path;
  if (Ed.active) return Ed.contextMenu(x, y);
  popMenu(x, y, [
    { icon: 'copy', label: '그림 복사', k: 'Ctrl+C', dis: !V.el, fn: copyImage },
    { icon: 'save', label: '다른 이름으로 저장…', k: 'Ctrl+Shift+S', dis: !V.el, fn: () => P.saveAs() },
    { icon: 'edit', label: '편집 (자르기·크기·보정·그리기)', k: 'E', dis: !V.el, fn: () => Ed.begin() },
    { icon: 'rotR', label: '오른쪽으로 회전', k: 'R', dis: !V.el, fn: () => quickRotate(90) },
    { icon: 'rotL', label: '왼쪽으로 회전', k: 'Shift+R', dis: !V.el, fn: () => quickRotate(-90) },
    '-',
    { icon: 'wall', label: '바탕 화면 배경으로', dis: !file, sub: wallMenu(() => [c.path]) },
    { icon: 'play', label: '여기서부터 슬라이드쇼', dis: !V.items.length, fn: () => SS.start(V.items, V.idx) },
    { icon: 'mini', label: '작은 창(미니)으로', dis: !file, fn: openMini },
    '-',
    { icon: 'info', label: '사진 정보', k: 'I', dis: !c, fn: () => P.toggle('info') },
    { icon: 'rename', label: '이름 바꾸기…', k: 'F2', dis: !file, fn: renameCurrent },
    { icon: 'folder', label: '탐색기에서 보기', dis: !file, fn: () => API.post('/api/file/op', { Op: 'reveal', Path: c.path }) },
    { icon: 'copy', label: '파일 경로 복사', dis: !file, fn: copyPath },
    { icon: 'trash', label: '휴지통으로', k: 'Delete', dis: !file, fn: trashCurrent },
    '-',
    { icon: 'close', label: '사진 닫기', fn: closeImage },
  ]);
}
function openMini() {
  const c = V.cur; if (!c || !c.path) return;
  const q = new URLSearchParams(V.listId ? { list: V.listId, path: c.path } : { path: c.path });
  fetch('/api/mini?hash=' + encodeURIComponent('#/mini?' + q.toString()));
}
function printImage() {
  if (!V.el) return;
  canvasFromCurrent().then(c => {
    const w = window.open('', '_blank', 'width=900,height=700');
    if (!w) return toast('인쇄 창을 열 수 없습니다', { err: true });
    w.document.write(`<title>${esc(V.cur.name || '인쇄')}</title><style>@page{margin:10mm}html,body{margin:0;height:100%}img{max-width:100%;max-height:100vh;display:block;margin:auto;object-fit:contain}</style><img src="${c.toDataURL('image/jpeg', 0.95)}">`);
    w.document.close();
    w.onload = () => { w.focus(); w.print(); setTimeout(() => w.close(), 500); };
  });
}

// ---------- 전체 화면 ----------
function toggleFull() {
  if (document.fullscreenElement) document.exitFullscreen(); else document.documentElement.requestFullscreen().catch(() => { });
}
document.addEventListener('fullscreenchange', () => {
  const on = !!document.fullscreenElement && !SS.active;
  document.body.classList.toggle('full', on);
  $('#bFull').innerHTML = ic(on ? 'fullExit' : 'full');
  setTimeout(() => V.fitted && V.fit(), 60);
});
let uiT = 0;
document.addEventListener('mousemove', (e) => {
  if (!document.body.classList.contains('full')) return;
  const near = e.clientY < 60 || e.clientY > innerHeight - 100;
  document.body.classList.toggle('showui', near);
});

// ---------- 붙여넣기·끌어다 놓기 ----------
async function openBlob(blob, name, opt = {}) {
  if (Ed.active && !(await Ed.leave())) return;
  const url = URL.createObjectURL(blob);
  const img = new Image();
  img.onload = () => {
    hideEmpty(); $('#err').hidden = true;
    V.setImage(img, { doc: true, name, size: blob.size, ext: (blob.type.split('/')[1] || 'png').replace('jpeg', 'jpg'), blob, srcPath: opt.srcPath || '' });
    if (opt.edit) Ed.begin();
  };
  img.onerror = () => toast('그림을 열 수 없습니다', { err: true });
  img.src = url;
}
const nowName = (pre) => { const d = new Date(), p = (x) => String(x).padStart(2, '0'); return `${pre}_${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}_${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`; };
document.addEventListener('paste', (e) => {
  if (e.target.closest && e.target.closest('input,textarea,[contenteditable]')) return;
  const items = [...(e.clipboardData ? e.clipboardData.items : [])];
  const im = items.find(i => i.kind === 'file' && i.type.startsWith('image/'));
  if (!im) { toast('클립보드에 그림이 없습니다'); return; }
  e.preventDefault();
  const blob = im.getAsFile();
  if (Ed.active && (e.shiftKey || Ed.pasteAsLayer)) { Ed.pasteLayer(blob); Ed.pasteAsLayer = false; return; }
  openBlob(blob, nowName('붙여넣기'));
});
async function pasteFromClipboardAPI(asLayer) {
  try {
    const its = await navigator.clipboard.read();
    for (const it of its) {
      const t = it.types.find(x => x.startsWith('image/'));
      if (t) { const b = await it.getType(t); if (asLayer === true && Ed.active) Ed.pasteLayer(b); else openBlob(b, nowName('붙여넣기')); return; }
    }
    toast('클립보드에 그림이 없습니다');
  } catch { toast('Ctrl+V를 눌러 붙여넣으세요'); }
}
async function openClip() {
  try {
    const r = await fetch('/api/clip.png');
    if (!r.ok) throw new Error(await r.text());
    const b = await r.blob();
    openBlob(b, nowName('캡처'), { edit: false });
  } catch (e) { if (!V.el) showEmpty(); toast(e.message || '클립보드에 그림이 없습니다', { err: true }); }
}

let dragN = 0;
window.addEventListener('dragenter', (e) => { if ([...e.dataTransfer.types].includes('Files')) { dragN++; $('#dropHint').hidden = false; } });
window.addEventListener('dragleave', () => { if (--dragN <= 0) { dragN = 0; $('#dropHint').hidden = true; } });
window.addEventListener('dragover', (e) => e.preventDefault());
window.addEventListener('drop', async (e) => {
  e.preventDefault(); dragN = 0; $('#dropHint').hidden = true;
  const files = [];
  const entries = [...e.dataTransfer.items].map(i => i.webkitGetAsEntry && i.webkitGetAsEntry()).filter(Boolean);
  for (const en of entries) {
    if (en.isFile) files.push(await new Promise(r => en.file(r, () => r(null))));
    else if (en.isDirectory) { // 폴더: 안의 첫 사진으로 폴더 위치를 찾음
      const kids = await new Promise(r => en.createReader().readEntries(r, () => r([])));
      const f = kids.find(k => k.isFile && /\.(jpe?g|png|gif|webp|avif|bmp|tiff?|heic|heif|psd|dng|cr2|nef|arw)$/i.test(k.name));
      if (f) files.push(Object.assign(await new Promise(r => f.file(r, () => r(null))), { _folder: true }));
    }
  }
  const fs = files.filter(Boolean);
  if (!fs.length) return;
  const t = toast('파일 위치를 찾는 중…', { ms: 20000 });
  let found = [];
  try { found = (await API.post('/api/locate', { files: fs.map(f => ({ name: f.name, size: f.size, mtime: f.lastModified })) })).paths || []; } catch { }
  t.remove();
  const ok = found.filter(Boolean);
  if (ok.length === fs.length && ok.length) {
    if (fs[0]._folder) go({ path: dirName(ok[0]) });
    else if (ok.length === 1) go({ path: ok[0] });
    else API.post('/api/cmd', { action: 'open', paths: ok });
    return;
  }
  // 위치를 못 찾으면 그림만 열기 (저장은 다른 이름으로)
  const f = fs.find(x => x.type.startsWith('image/')) || fs[0];
  openBlob(f, stem(f.name));
  toast('파일 위치를 찾지 못해 그림만 열었습니다. 같은 폴더 사진을 넘겨 보려면 [사진 열기]를 쓰세요');
});

// ---------- 마우스 ----------
function initPointer() {
  const st = V.stage;
  let drag = null;
  st.addEventListener('pointerdown', (e) => {
    st.focus();
    // 화면 위 단추(시작 화면·오류 안내·선택 막대 등)는 끌기로 가로채지 않음
    if (e.target.closest('.nav,.selbar,.txtin,button,a,input,select,#empty,#err')) return;
    if (Ed.active && Ed.pointerDown(e)) return;
    if (e.button !== 0 && e.button !== 1) return;
    drag = { x: e.clientX, y: e.clientY, tx: V.tx, ty: V.ty, moved: false };
    st.setPointerCapture(e.pointerId);
    st.classList.add('grabbing');
  });
  st.addEventListener('pointermove', (e) => {
    if (Ed.active && Ed.pointerMove(e)) return;
    if (!drag) return;
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (Math.abs(dx) + Math.abs(dy) > 3) drag.moved = true;
    V.tx = drag.tx + dx; V.ty = drag.ty + dy; V.fitted = false; V.clamp();
  });
  const up = (e) => {
    if (Ed.active && Ed.pointerUp(e)) return;
    if (!drag) return;
    st.classList.remove('grabbing');
    // 맞춤 상태에서 옆으로 크게 끌면 넘기기
    const dx = e.clientX - drag.x;
    if (V.fitted !== false || true) {
      const big = V.natW * V.scale > st.clientWidth + 2;
      if (!big && Math.abs(dx) > 80 && !Ed.active) { V.tx = drag.tx; V.ty = drag.ty; V.fit(); V.next(dx < 0 ? 1 : -1); }
    }
    drag = null;
  };
  st.addEventListener('pointerup', up);
  st.addEventListener('pointercancel', up);
  st.addEventListener('wheel', (e) => {
    e.preventDefault();
    const r = st.getBoundingClientRect();
    if (e.ctrlKey || S.wheel !== 'nav' || Ed.active) {
      const f = Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0022));
      V.zoomAt(V.scale * f, e.clientX - r.left, e.clientY - r.top);
    } else {
      const now = Date.now(); if (now - (V._wt || 0) < 180) return; V._wt = now;
      V.next(e.deltaY > 0 ? 1 : -1);
    }
  }, { passive: false });
  st.addEventListener('dblclick', (e) => {
    if (Ed.active && Ed.tool !== 'hand') return;
    const r = st.getBoundingClientRect();
    if (V.fitted && Math.abs(V.scale - 1) > 0.01) V.zoomAt(1, e.clientX - r.left, e.clientY - r.top); else V.fit();
  });
  st.addEventListener('contextmenu', (e) => { e.preventDefault(); contextMenu(e.clientX, e.clientY); });
  $('#navL').onclick = () => V.next(-1); $('#navR').onclick = () => V.next(1);
}

// ---------- 키보드 ----------
function onKey(e) {
  if (modalOpen()) { if (e.key === 'Escape') closeModal(); return; }
  const tag = (e.target.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || e.target.isContentEditable) return;
  if (SS.active) return SS.key(e);
  if (menuEl && e.key === 'Escape') { closeMenu(); return; }
  if (Ed.active && Ed.key(e)) { e.preventDefault(); return; }
  const k = e.key, c = e.ctrlKey || e.metaKey, s = e.shiftKey;
  const r = V.stage.getBoundingClientRect();
  let done = true;
  if (c && (k === 'o' || k === 'O')) openFiles();
  else if (c && s && (k === 's' || k === 'S')) P.saveAs();
  else if (c && (k === 's' || k === 'S')) P.saveAs();
  else if (c && s && (k === 'c' || k === 'C')) copyPath();
  else if (c && (k === 'c' || k === 'C')) copyImage();
  else if (c && (k === 'p' || k === 'P')) printImage();
  else if (c && (k === '0')) V.fit();
  else if (c && (k === '1')) V.zoomAt(1);
  else if (c && (k === '=' || k === '+')) V.zoomStep(1);
  else if (c && k === '-') V.zoomStep(-1);
  else if (c) done = false;
  else if (k === 'ArrowRight' || k === 'PageDown' || k === ' ') { if (k.startsWith('Arrow') && V.natW * V.scale > r.width + 2 && !V.fitted) { V.tx -= 80; V.clamp(); } else V.next(1); }
  else if (k === 'ArrowLeft' || k === 'PageUp' || k === 'Backspace') { if (k.startsWith('Arrow') && V.natW * V.scale > r.width + 2 && !V.fitted) { V.tx += 80; V.clamp(); } else V.next(-1); }
  else if (k === 'ArrowUp') { V.ty += 80; V.clamp(); }
  else if (k === 'ArrowDown') { V.ty -= 80; V.clamp(); }
  else if (k === 'Home') V.show(0);
  else if (k === 'End') V.show(V.items.length - 1);
  else if (k === '+' || k === '=') V.zoomStep(1);
  else if (k === '-') V.zoomStep(-1);
  else if (k === '0') V.fit();
  else if (k === '1') V.zoomAt(1);
  else if (k === 'F11' || k === 'f' || k === 'F' || k === 'Enter') toggleFull();
  else if (k === 'Escape') { if (document.fullscreenElement) document.exitFullscreen(); else if (P.sideOpen) P.close(); }
  else if (k === 'Delete') trashCurrent();
  else if (k === 'F2') renameCurrent();
  else if (k === 'F5' || k === 's' || k === 'S') SS.start(V.items, V.idx);
  else if (k === 'r') quickRotate(90);
  else if (k === 'R' || k === 'l' || k === 'L') quickRotate(-90);
  else if (k === 'e' || k === 'E') Ed.begin();
  else if (k === 'i' || k === 'I') P.toggle('info');
  else if (k === 't' || k === 'T') toggleStrip();
  else if (k === 'm' || k === 'M') openMini();
  else done = false;
  if (done) e.preventDefault();
}

// ---------- 화면 주소 ----------
async function route() {
  const raw = location.hash.slice(1) || '/';
  const [path, qs] = raw.split('?');
  const q = Object.fromEntries(new URLSearchParams(qs || ''));
  if (MODE === 'mini') return Mini.route(q);
  if (path === '/view') {
    if (V.cur && !V.cur.doc && q.path && V.cur.path === q.path && (q.list || '') === V.listId && q.ss !== '1') return;
    await V.open(q);
  } else if (path === '/clip') { await openClip(); history.replaceState(null, '', '#/'); }
  else if (path === '/settings') { P.settings(q.sec); history.replaceState(null, '', V.cur && V.cur.path ? '#/view?' + new URLSearchParams({ path: V.cur.path }) : '#/'); }
  else if (!V.el) { showEmpty(); if (q.ss === '1') toast('슬라이드쇼할 사진 폴더를 먼저 여세요'); }
}

// ---------- 서버 알림 ----------
function listenEvents() {
  const es = new EventSource('/api/events?role=' + (MODE === 'main' ? 'main' : MODE));
  es.onmessage = (m) => {
    let d; try { d = JSON.parse(m.data); } catch { return; }
    if (d.type === 'nav') { if (location.hash === d.hash) route(); else location.hash = d.hash; window.focus(); }
  };
}

// ---------- 미니 창 ----------
const Mini = {
  timer: 0, playing: false,
  init() {
    document.body.classList.add('mini');
    const b = h(`<div class="mbar"><button class="ib p" title="이전">${ic('prev')}</button><button class="ib pl" title="슬라이드쇼">${ic('play')}</button><button class="ib n" title="다음">${ic('next')}</button>
      <button class="ib pin on" title="항상 위">${ic('pin')}</button><button class="ib main" title="큰 창으로">${ic('openNew')}</button><button class="ib x" title="닫기">${ic('close')}</button></div>`);
    document.body.appendChild(b);
    b.querySelector('.p').onclick = () => V.next(-1); b.querySelector('.n').onclick = () => V.next(1);
    b.querySelector('.pl').onclick = () => this.toggle();
    b.querySelector('.pin').onclick = (e) => { const on = !e.currentTarget.classList.contains('on'); e.currentTarget.classList.toggle('on', on); fetch('/api/mini/top?on=' + (on ? 1 : 0)); };
    b.querySelector('.main').onclick = () => { const c = V.cur; fetch('/api/main?hash=' + encodeURIComponent('#/view?' + new URLSearchParams(V.listId ? { list: V.listId, path: c.path } : { path: c.path }))); window.close(); };
    b.querySelector('.x').onclick = () => window.close();
  },
  async route(q) { if (q.path || q.list) { await V.open(q); } },
  toggle() {
    this.playing = !this.playing;
    $('.mbar .pl').innerHTML = ic(this.playing ? 'pause' : 'play');
    clearInterval(this.timer);
    if (this.playing) this.timer = setInterval(() => V.next(1), (S.slideInterval || 5) * 1000);
  },
};

// ---------- 시작 ----------
async function boot() {
  await loadSettings();
  if (MODE === 'saver') { Saver.run(); return; }
  V.init(); Strip.init(); initPointer(); Ed.init(); P.init();
  $('#stage').className = 'bg-' + (S.bg || 'dark');
  const bind = (id, icn, fn) => { const b = $(id); b.innerHTML = ic(icn); b.onclick = fn; };
  bind('#bOpen', 'open', openFiles); bind('#bPrev', 'prev', () => V.next(-1)); bind('#bNext', 'next', () => V.next(1));
  bind('#bZoomOut', 'zoomOut', () => V.zoomStep(-1)); bind('#bZoomIn', 'zoomIn', () => V.zoomStep(1)); bind('#bFit', 'fit', () => V.fit());
  $('#zoomVal').onclick = () => { if (V.fitted && Math.abs(V.scale - 1) > 0.01) V.zoomAt(1); else V.fit(); };
  bind('#bRotL', 'rotL', () => quickRotate(-90)); bind('#bRotR', 'rotR', () => quickRotate(90));
  bind('#bEdit', 'edit', () => Ed.active ? Ed.leave() : Ed.begin());
  bind('#bShow', 'play', () => SS.start(V.items, V.idx)); bind('#bInfo', 'info', () => P.toggle('info'));
  bind('#bFull', 'full', toggleFull);
  bind('#bClose', 'close', closeImage);
  bind('#bMore', 'more', (e) => { const r = e.currentTarget.getBoundingClientRect(); moreMenu(r.right - 250, r.bottom + 6); });
  new ResizeObserver(() => requestAnimationFrame(fitTop)).observe($('#top')); fitTop();
  $('#navL').innerHTML = ic('prev'); $('#navR').innerHTML = ic('next');
  document.addEventListener('keydown', onKey);
  window.addEventListener('hashchange', route);
  window.addEventListener('beforeunload', (e) => { if (Ed.active && Ed.dirty) { e.preventDefault(); e.returnValue = ''; } });
  if (MODE === 'mini') Mini.init();
  listenEvents();
  route();
}
document.addEventListener('DOMContentLoaded', boot);
