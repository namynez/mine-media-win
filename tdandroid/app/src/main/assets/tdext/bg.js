// TubeDeck 내장 확장 바탕 (Firefox 엔진 앱 화면)
//  · 광고 주소 막기: 엔진(adblock.go)이 매일 공개 목록에서 바꿔 둔 규칙(/api/adblock 의 block) — WebView 판의 AdBlock.intercept 와 같음
//  · 받아 온 광고 차단 스크립트(/api/adblock 의 script): 유튜브 화면 모든 프레임에 페이지 쪽으로 (userScripts, 앱이 권한을 줌)
//  · 로그인 쿠키 읽기·넣기 (LoginSync.java 가 page.js 를 거쳐 부탁)
'use strict';
const ENGINE = 'http://127.0.0.1:37861/';
const YT = ['https://www.youtube.com/*', 'https://m.youtube.com/*', 'https://www.youtube-nocookie.com/*'];
let block = [];
const log = (m) => console.log('[TDGK] bg ' + m);

function setBlock(list) { block = (list || []).map((s) => { try { return new RegExp(s); } catch (e) { return null; } }).filter(Boolean); }
browser.storage.local.get(['block']).then((o) => { if (!block.length && o && o.block) setBlock(o.block); }).catch(() => { });

browser.webRequest.onBeforeRequest.addListener((d) => {
  const u = d.url;
  if (!block.length || u.startsWith(ENGINE) || !/^https?:/.test(u)) return {};
  for (const r of block) if (r.test(u)) return { cancel: true };
  return {};
}, { urls: ['<all_urls>'] }, ['blocking']);

async function rules(force) {
  const r = await fetch(ENGINE + 'api/adblock', { cache: 'no-store' });
  const o = await r.json();
  const at = o.at || 0;
  setBlock(o.block);
  const old = await browser.storage.local.get(['at']);
  await browser.storage.local.set({ block: o.block || [], at });
  let us = 'API 없음';
  if (browser.userScripts) {
    try {
      const had = await browser.userScripts.getScripts({ ids: ['tdrules'] });
      if (force || !had.length || old.at !== at) {
        if (had.length) await browser.userScripts.unregister({ ids: ['tdrules'] });
        const code = String(o.script || '');
        if (code.trim()) await browser.userScripts.register([{ id: 'tdrules', matches: YT, js: [{ code }], runAt: 'document_start', allFrames: true, world: 'MAIN' }]);
        us = '새로 넣음';
      } else us = '그대로';
    } catch (e) { us = '오류 ' + e; }
  }
  return { block: block.length, at, script: String(o.script || '').length, userScripts: us };
}

const host = (d) => (d.startsWith('.') ? d.slice(1) : d);

async function ckGet() {
  const all = await browser.cookies.getAll({ domain: 'youtube.com' });
  return all.map((c) => ({
    name: c.name, value: c.value,
    domain: c.hostOnly ? c.domain : (c.domain.startsWith('.') ? c.domain : '.' + c.domain),
    path: c.path || '/', secure: !!c.secure, httpOnly: !!c.httpOnly, expires: c.expirationDate || 0,
  }));
}

async function ckSet(clear, set) {
  let n = 0, bad = 0;
  for (const k of clear) {
    try { await browser.cookies.remove({ url: 'https://' + host(k.domain) + (k.path || '/'), name: k.name }); } catch (e) { }
  }
  const now = Date.now() / 1000;
  for (const k of set) {
    if (!k || !k.name || !k.domain) continue;
    const d = { url: 'https://' + host(k.domain) + (k.path || '/'), name: k.name, value: String(k.value || ''), path: k.path || '/', secure: !!k.secure || k.name.startsWith('__'), httpOnly: !!k.httpOnly };
    if (k.domain.startsWith('.') && !k.name.startsWith('__Host-')) d.domain = k.domain;
    d.sameSite = d.secure ? 'no_restriction' : 'lax'; // 공식 플레이어는 다른 곳 안(iframe)이라 SameSite=None
    if (k.expires > now) d.expirationDate = k.expires;
    try { await browser.cookies.set(d); n++; } catch (e) { bad++; log('쿠키 ' + k.name + ' ' + e); }
  }
  return { set: n, bad };
}

browser.runtime.onMessage.addListener((m) => {
  if (!m || !m.t) return undefined;
  if (m.t === 'rules') return rules(!!m.force).catch((e) => ({ err: String(e) }));
  if (m.t === 'ck-get') return ckGet().catch((e) => ({ err: String(e) }));
  if (m.t === 'ck-set') return ckSet(m.clear || [], m.set || []).catch((e) => ({ err: String(e) }));
  return undefined;
});
log('시작 (userScripts ' + (browser.userScripts ? '있음' : '없음') + ')');
