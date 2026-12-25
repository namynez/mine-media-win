'use strict';
// ============ 안드로이드 TV 화면 (MineMusic · TubeDeck 같은 파일) ============
// - 안드로이드 앱이면서 TV 모드일 때만 동작 (폰·태블릿·PC·아이폰은 아무것도 바뀌지 않음)
// - TV 모드: 화면 배율, 리모컨 방향키 이동(흰 테두리), 확인 = 누르기, 확인 길게 = 메뉴
// - 설정 값: localStorage tvMode = auto | phone | tv, tvSize = s | m | l
(function () {
  const AND = window.MMAndroid || window.TDAndroid;
  const TV = window.TVNav = { on: false, row: () => null };
  if (!AND || window.MMiOS || window.TDiOS || window.MMNative) return;
  try { if (typeof AND.isTV !== 'function') return; } catch (e) { return; } // 옛 앱(TV 기능 전) · 아이폰 흉내 다리
  const ls = (k, d) => { try { return localStorage.getItem(k) || d; } catch (e) { return d; } };
  const lsSet = (k, v) => { try { localStorage.setItem(k, v); } catch (e) { } };
  let isTVDev = false; try { isTVDev = !!AND.isTV(); } catch (e) { }
  const mode = ls('tvMode', 'auto');
  TV.dev = isTVDev;
  TV.on = mode === 'tv' || (mode === 'auto' && isTVDev);
  try { if (typeof AND.tvOn === 'function') AND.tvOn(TV.on); } catch (e) { } // TV 화면이면 앱을 나갈 때 완전히 끝냄 (재생도 멈춤)

  const SIZES = { s: 1280, m: 1100, l: 960 };
  TV.row = (lc) => { // 설정 화면에 넣을 줄 (lc: 앱마다 다른 설명 칸 클래스)
    const f = document.createElement('div');
    const opt = (list, cur) => list.map(([k, n]) => `<option value="${k}"${cur === k ? ' selected' : ''}>${n}</option>`).join('');
    f.innerHTML = `<div class="setRow"><div class="${lc}"><b>화면 모양</b><span>자동: TV에서는 TV 화면(리모컨 방향키로 이동), 폰·태블릿에서는 원래 화면. ${isTVDev ? '이 기기는 TV로 알아봤어요.' : '이 기기는 TV가 아닌 것으로 알아봤어요.'}</span></div>
        <select class="tvMode">${opt([['auto', '자동'], ['phone', '휴대폰'], ['tv', 'TV']], mode)}</select></div>
      <div class="setRow"${TV.on ? '' : ' hidden'}><div class="${lc}"><b>TV 화면 크기</b><span>글자·버튼이 작거나 크면 바꿔 보세요.</span></div>
        <select class="tvSize">${opt([['s', '작게'], ['m', '보통'], ['l', '크게']], ls('tvSize', 'm'))}</select></div>
      ${window.TDAndroid && typeof AND.nvLoad === 'function' ? `<div class="setRow"><div class="${lc}"><b>안드로이드 재생기 사용</b><span>유튜브 앱처럼 안드로이드 기본 영상 재생기로 봐요. TV에서는 화질 보정이 들어가 색감·선명도가 좋아요. '전체 화면만'은 일반 화면은 앱 재생기, 전체 화면으로 키울 때만 안드로이드 재생기예요(바뀔 때 1~2초 끊김).</span></div>
        <select class="tvPlayer">${opt([['all', '영상 보기 화면 전체'], ['fs', '전체 화면만'], ['off', '안 씀']], ls('tvPlayer', 'all'))}</select></div>` : ''}
      ${typeof AND.setTvMargin === 'function' ? `<div class="setRow"${TV.on ? '' : ' hidden'}><div class="${lc}"><b>화면 가장자리 맞춤</b><span>TV가 화면 가장자리를 잘라 보여 주면 늘려 보세요. 앱 화면 전체가 안쪽으로 들어오고 둘레는 검게 나와요.</span></div>
        <select class="tvMargin">${opt([['0', '없음'], ['10', '1%'], ['15', '1.5%'], ['20', '2%'], ['25', '2.5% (TV 권장 여백)'], ['30', '3%'], ['40', '4%'], ['50', '5%']], String((() => { try { return AND.tvMargin(); } catch (e) { return 0; } })()))}</select></div>` : ''}`;
    // addEventListener: 앱의 설정 화면이 고르기 상자의 onchange를 덮어쓰는 경우가 있어서
    f.querySelector('.tvMode').addEventListener('change', (e) => { e.stopImmediatePropagation(); lsSet('tvMode', e.target.value); location.reload(); });
    f.querySelector('.tvSize').addEventListener('change', (e) => { e.stopImmediatePropagation(); lsSet('tvSize', e.target.value); location.reload(); });
    const tp = f.querySelector('.tvPlayer'); if (tp) tp.addEventListener('change', (e) => { e.stopImmediatePropagation(); lsSet('tvPlayer', e.target.value); try { const P = typeof Watch !== 'undefined' && Watch.player; if (P && P.tvnSwitch) P.tvnSwitch(); } catch (x) { } });
    const mg = f.querySelector('.tvMargin'); if (mg) mg.addEventListener('change', (e) => { e.stopImmediatePropagation(); try { AND.setTvMargin(+e.target.value); } catch (x) { } });
    const fr = document.createDocumentFragment(); while (f.firstChild) fr.appendChild(f.firstChild); return fr;
  };
  if (!TV.on) return;

  // ---- 화면 배율: 화면 폭을 정해 두면 WebView가 TV 화면에 맞춰 키워 줌 ----
  const W = SIZES[ls('tvSize', 'm')] || 1100;
  const setVP = () => { const m = document.querySelector('meta[name=viewport]'); if (m) m.setAttribute('content', `width=${W}`); };
  setVP(); document.addEventListener('DOMContentLoaded', setVP);
  document.documentElement.classList.add('tv');
  const st = document.createElement('style');
  st.textContent = `
    html.tv .tvf{outline:3px solid #39ff14 !important;outline-offset:-3px !important;box-shadow:0 0 0 2px rgba(0,0,0,.65),0 0 16px 2px rgba(57,255,20,.6) !important;transition:none !important}
    html.tv #ol li{position:relative}
    html.tv #ol li.tvf .ac,html.tv #ol li.tvf .mo,html.tv #ol li:has(.tvf) .ac,html.tv #ol li:has(.tvf) .mo{display:flex !important;opacity:1 !important;position:absolute;top:50%;width:36px;height:36px;margin-top:-18px;border-radius:50%;background:#2a2f3b;color:#fff;z-index:2}
    html.tv #ol li.tvf .ac,html.tv #ol li:has(.tvf) .ac{right:10px}
    html.tv #ol li.tvf .mo,html.tv #ol li:has(.tvf) .mo{right:54px}
    /* TV 색: 물 빠진 듯 흐리고 글자가 탁해 보이는 것 → 바탕은 더 깊은 중립 검정(푸른빛 뺌), 글자는 더 밝고 또렷하게, 반투명 흐림 효과는 끔 */
    html.tv{--bg:#070707;--bg2:#0e0e0e;--surface:#171717;--surface2:#202020;--surface3:#2b2b2b;--line:#2e2e2e;--line2:#3a3a3a;--text:#ffffff;--sub:#d4d6dc;--dim:#a8aab2;--panel:#161616;--panel2:#1e1e1e}
    html.tv .hsRow{--hsbg:#121212} html.tv #tabs.hsRow{--hsbg:#0b0b0b}
    html.tv body{-webkit-font-smoothing:auto;font-weight:500}
    html.tv *{backdrop-filter:none !important;-webkit-backdrop-filter:none !important}
    html.tv #top{background:var(--bg) !important}
    html.tv .fakeFsR{display:none !important}
    html.tv ::-webkit-scrollbar{width:0;height:0}
    html.tv *{scroll-behavior:auto !important}`;
  (document.head || document.documentElement).appendChild(st);

  // ---- 고를 수 있는 것 ----
  const NATIVE = 'a[href],button,input,select,textarea,summary,[tabindex]:not([tabindex="-1"]),[role=button],[onclick],label.sw,label[for]';
  const EXTRA = '.pl,.prog2'; // TubeDeck 영상 화면 (확인 = 재생/멈춤), 진행 막대 (←/→ 위치)
  const WAKE = '.pl,#dock'; // 손을 대야 조작 버튼이 나오는 곳: 숨어 있어도 고를 수 있게 하고, 고르면 보이게
  const TEXT = (el) => el && (el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || (el.tagName === 'INPUT' && !/^(checkbox|radio|button|submit|range|reset|file|color)$/.test(el.type)));
  const vw = () => innerWidth, vh = () => innerHeight;

  function visible(el, r) {
    if (r.width < 4 || r.height < 4) return false;
    const s = getComputedStyle(el);
    if (s.visibility === 'hidden' || s.display === 'none') return false;
    if (s.pointerEvents === 'none' && !el.closest(WAKE)) return false;
    return true;
  }
  // 화면 밖에 있는 것: 굴려서 보이게 할 수 있을 때만 (닫힌 옆 메뉴처럼 밀어 둔 것은 빼기)
  function reachable(el, r) {
    const offX = r.right <= 0 || r.left >= vw(), offY = r.bottom <= 0 || r.top >= vh();
    if (!offX && !offY) return true;
    for (let p = el.parentElement; p && p !== document.documentElement; p = p.parentElement) {
      const s = getComputedStyle(p);
      if (offX && /(auto|scroll)/.test(s.overflowX) && p.scrollWidth > p.clientWidth + 2) { if (!offY) return onScreen(p); }
      else if (offY && !offX && /(auto|scroll)/.test(s.overflowY) && p.scrollHeight > p.clientHeight + 2) return onScreen(p);
      if (s.position === 'fixed') return false; // 고정된 상자 안인데 굴릴 곳 없이 화면 밖 = 숨겨 둔 것
    }
    return !offX && document.scrollingElement.scrollHeight > vh() + 2;
  }
  const onScreen = (p) => { const q = p.getBoundingClientRect(); return q.bottom > 0 && q.top < vh() && q.right > 0 && q.left < vw(); };

  function itemsIn(c, depth) { // 손 모양이 상자 전체에 걸려 있고 안에 같은 모양 항목이 여럿(옆 메뉴 등)
    const groups = new Map(), out = [];
    for (const ch of c.children) {
      if (ch instanceof SVGElement) continue;
      const k = ch.tagName + '|' + (typeof ch.className === 'string' ? ch.className.replace(/\b(on|active|sel|cur|tvf)\b/g, '').trim() : '');
      if (!groups.has(k)) groups.set(k, []); groups.get(k).push(ch);
    }
    for (const g of groups.values()) {
      if (g.length < 2) continue;
      const ok = g.filter(x => { const r = x.getBoundingClientRect(); return r.height >= 16 && r.width >= 40 && getComputedStyle(x).cursor === 'pointer'; });
      if (ok.length >= 2) out.push(...ok);
    }
    if (!out.length && depth < 3) for (const ch of c.children) if (ch.children.length) out.push(...itemsIn(ch, depth + 1));
    return out;
  }
  function candidates(scope) {
    const out = [], seen = new Set();
    const add = (el) => {
      if (seen.has(el) || el.disabled || el.classList.contains('dis') || el.closest('[hidden],[inert],[aria-hidden=true],[data-tvskip]')) return; // data-tvskip: TV에서 갈 필요 없는 곳(가사 등)
      if (el.tagName === 'INPUT' && el.type === 'hidden') return;
      if (el.tagName === 'INPUT' && (el.type === 'checkbox' || el.type === 'radio') && el.closest('label')) el = el.closest('label'); // 스위치는 감싼 label 하나로
      if (seen.has(el)) return; seen.add(el);
      const r = el.getBoundingClientRect(); if (!visible(el, r) || !reachable(el, r)) return;
      out.push({ el, r });
    };
    scope.querySelectorAll(NATIVE + ',' + EXTRA).forEach(add);
    const all = scope.getElementsByTagName('*');
    for (let i = 0; i < all.length; i++) {
      const el = all[i];
      if (seen.has(el) || el instanceof SVGElement) continue;
      if (el.onclick) { add(el); continue; }
      const p = el.parentElement;
      if (getComputedStyle(el).cursor === 'pointer' && !(p && getComputedStyle(p).cursor === 'pointer')) {
        const items = itemsIn(el, 0);
        if (items.length) items.forEach(add); else add(el);
      }
    }
    // 눌림을 한꺼번에 받는 상자(옆 메뉴 전체 등) 안에 손 모양 항목이 여럿이면 상자는 빼기
    const soft = out.filter(c => !c.el.matches(NATIVE + ',' + EXTRA));
    return out.filter(c => {
      if (c.el.matches(NATIVE + ',' + EXTRA)) return true;
      let n = 0; for (const d of soft) if (d !== c && c.el.contains(d.el) && ++n >= 2) return false;
      return true;
    });
  }

  // ---- 지금 움직일 범위: 팝업 메뉴 > 전체 화면 영상 > 대화 상자 > 화면 전체 ----
  let trap = null, trapOpener = null;
  const fsEl = () => document.fullscreenElement || document.querySelector('.fakeFs') || (document.body && document.body.classList.contains('rcFill') && document.querySelector('.view .pl:not(.tile), #dock.on')) || null; // rcFill: 폰 리모컨으로 켠 전체 화면
  function modal() {
    const fs = fsEl(); if (fs) return fs;
    const hit = document.elementFromPoint(vw() / 2, vh() / 2);
    for (let p = hit; p && p !== document.body; p = p.parentElement) {
      const s = getComputedStyle(p);
      if (s.position !== 'fixed') continue;
      const r = p.getBoundingClientRect();
      if (r.width * r.height < vw() * vh() * 0.6) continue;
      const bg = s.backgroundColor, clear = bg === 'transparent' || /rgba\(.*,\s*0\)$/.test(bg);
      if (!clear || (s.backdropFilter && s.backdropFilter !== 'none')) return p; // 뒤를 가리는 대화 상자
    }
    return null;
  }
  const gone = (t) => { if (!t.isConnected) return true; const r = t.getBoundingClientRect(); return !visible(t, r) || r.right <= 0 || r.left >= vw() || r.bottom <= 0 || r.top >= vh() || !candidates(t).length; };
  function scope() {
    // 팝업이 닫힘 → 연 자리로. 닫힌 옆 메뉴처럼 화면 밖으로 밀려나 있거나 고를 것이 하나도 없어도 닫힌 것
    // (원인: 옆 메뉴에서 멀티뷰로 가면 메뉴는 밀려나기만 하고 그대로 붙어 있어서, 범위가 계속 그 메뉴로 남아 아무것도 고를 수 없었음)
    if (trap && gone(trap)) {
      trap = null;
      if (trapOpener && trapOpener.isConnected) { const o = trapOpener; trapOpener = null; mark(o); }
    }
    return trap || modal() || document.body;
  }

  // ---- 테두리 ----
  let cur = null, dwellT = null;
  const wake = (el) => { const pl = el && el.closest && el.closest('.pl'); if (pl) pl.dispatchEvent(new MouseEvent('mousemove', { bubbles: true })); };
  function scroller(el, axis) {
    for (let p = el && el.parentElement; p; p = p.parentElement) {
      const s = getComputedStyle(p);
      if (axis === 'x' ? (/(auto|scroll)/.test(s.overflowX) && p.scrollWidth > p.clientWidth + 2) : (/(auto|scroll)/.test(s.overflowY) && p.scrollHeight > p.clientHeight + 2)) return p;
      if (p === document.body) break;
    }
    return document.scrollingElement;
  }
  function ensureVisible(el) {
    if (trap && trap.contains(el)) { // 팝업 메뉴 안: 메뉴만 굴림 (바깥 화면을 굴리면 메뉴가 닫힘)
      const r = el.getBoundingClientRect(), t = trap.getBoundingClientRect();
      if (trap.scrollHeight > trap.clientHeight + 2) {
        if (r.bottom > t.bottom) trap.scrollTop += r.bottom - t.bottom + 4;
        else if (r.top < t.top) trap.scrollTop -= t.top - r.top + 4;
      }
      return;
    }
    // scrollIntoView 대신 직접 굴림: 화면 전체(TV 배율)를 밀거나 메뉴 밖을 굴려 메뉴가 닫히는 일이 없게
    const sx = scroller(el, 'x');
    if (sx && sx !== document.scrollingElement) {
      const r = el.getBoundingClientRect(), t = sx.getBoundingClientRect();
      if (r.left < t.left) sx.scrollLeft -= t.left - r.left + 8; else if (r.right > t.right) sx.scrollLeft += r.right - t.right + 8;
    }
    const sy = scroller(el, 'y');
    // 고른 것만이 아니라 그 줄(설명 글이 있는 설정 줄·목록 한 줄)까지 보이게: 굴림 상자 높이의 40%를 넘지 않는 가장 큰 감싼 상자
    let ctx = el;
    if (sy && sy !== document.scrollingElement) {
      const lim = sy.clientHeight * 0.4;
      for (let p = el.parentElement; p && p !== sy && sy.contains(p); p = p.parentElement) { if (p.getBoundingClientRect().height <= lim) ctx = p; else break; }
    }
    const r0 = ctx.getBoundingClientRect(), r = { top: r0.top - (ctx === el ? 0 : 24), bottom: r0.bottom };
    if (sy === document.scrollingElement) {
      if (region(el) === document.body) { if (r.top < 0) scrollBy(0, r.top - 8); else if (r.bottom > vh()) scrollBy(0, r.bottom - vh() + 8); }
    } else if (sy) {
      const t = sy.getBoundingClientRect();
      if (r.top < t.top) sy.scrollTop -= t.top - r.top + 8; else if (r.bottom > t.bottom) sy.scrollTop += r.bottom - t.bottom + 8;
    }
    // 고정된 위·아래 막대(제목줄·재생 막대)에 가려지면 조금 더 굴리기
    for (let i = 0; i < 2; i++) {
      const r = el.getBoundingClientRect();
      const x = Math.min(vw() - 2, Math.max(1, r.left + r.width / 2));
      const pts = [r.top + 3, r.bottom - 3, r.top + r.height / 2];
      let moved = false;
      for (const y of pts) {
        if (y < 0 || y >= vh()) continue;
        const hit = document.elementFromPoint(x, y);
        if (!hit || el.contains(hit) || hit.contains(el)) continue;
        let bar = null;
        for (let p = hit; p && p !== document.body; p = p.parentElement) if (/^(fixed|sticky)$/.test(getComputedStyle(p).position) && !p.contains(el)) { bar = p; }
        if (!bar) continue;
        const b = bar.getBoundingClientRect(), sc = scroller(el, 'y');
        const sr = sc === document.scrollingElement ? { top: 0, bottom: vh() } : sc.getBoundingClientRect();
        if (b.top + b.height / 2 > (sr.top + sr.bottom) / 2) sc.scrollBy(0, r.bottom - b.top + 12); // 아래에 붙은 막대
        else sc.scrollBy(0, -(b.bottom - r.top + 12)); // 위에 붙은 막대
        moved = true; break;
      }
      if (!moved) break;
    }
  }
  function mark(el) {
    if (cur && cur !== el) { cur.classList.remove('tvf'); try { cur._tvLeave && cur._tvLeave(); } catch (e) { } }
    clearTimeout(dwellT);
    cur = el; if (!el) return;
    el.classList.add('tvf');
    wake(el);
    ensureVisible(el);
    const a = document.activeElement;
    if (TEXT(el)) { try { el.focus({ preventScroll: true }); } catch (e) { } }
    else if (a && a !== document.body && TEXT(a)) a.blur(); // 글자 칸에서 나오면 키보드 닫기
    if (el._tvPreview) dwellT = setTimeout(() => { if (cur === el) try { el._tvPreview(); } catch (e) { } }, 1200); // 잠깐 머물면 미리보기
  }
  TV.mark = mark;

  function first(list, preferMain) { // 아무것도 안 골랐을 때: 화면 왼쪽 위에서 가까운 것 (본문 먼저)
    let best = null, bd = Infinity;
    for (const c of list) {
      if (c.r.bottom < 0 || c.r.top > vh()) continue;
      let d = Math.max(0, c.r.top) * 2 + Math.max(0, c.r.left);
      if (preferMain && inBar(c.el)) d += 1e5;
      if (d < bd) { bd = d; best = c; }
    }
    return best || list[0] || null;
  }
  const inBar = (el) => { for (let p = el; p && p !== document.body; p = p.parentElement) { const s = getComputedStyle(p); if (s.position === 'fixed') { const r = p.getBoundingClientRect(); return r.width * r.height < vw() * vh() * 0.4; } } return false; };
  const alive = (el, sc) => { if (!el || !el.isConnected || !sc.contains(el)) return false; const r = el.getBoundingClientRect(); return visible(el, r) && reachable(el, r); };

  // 구역: 가장 가까운 고정(fixed) 상자 (제목줄·옆 메뉴·본문·아래 재생 막대 등)
  const region = (el) => { for (let p = el; p && p !== document.body; p = p.parentElement) if (getComputedStyle(p).position === 'fixed') return p; return document.body; };
  const ahead = (q, r, dir) => dir === 'down' ? q.top + q.height / 2 > r.top + r.height / 2 : dir === 'up' ? q.top + q.height / 2 < r.top + r.height / 2 : dir === 'right' ? q.left + q.width / 2 > r.left + r.width / 2 : q.left + q.width / 2 < r.left + r.width / 2;
  const stickyOf = (el) => { for (let p = el, i = 0; p && p !== document.body && i < 6; p = p.parentElement, i++) if (getComputedStyle(p).position === 'sticky') return p; return null; };
  function move(dir, jump) { // jump: 방향키를 누르고 있음 → 굴러가는 목록 밖으로 바로
    const sc = scope();
    let list = candidates(sc);
    if (!alive(cur, sc)) { const f = first(list, true); if (f) mark(f.el); return true; }
    const live = cur, r = live.getBoundingClientRect();
    if (!live.classList.contains('tvf')) { mark(live); return true; } // 테두리가 사라졌으면 먼저 다시 보이기
    const cx = r.left + r.width / 2, cy = r.top + r.height / 2, inWake = live.matches(WAKE);
    // 굴러가는 상자(목록·설정 창) 안에서는 그 안의 것 먼저: 아래 고정 버튼(닫기 등)으로 새지 않게
    const ax0 = (dir === 'left' || dir === 'right') ? 'x' : 'y', box = scroller(live, ax0);
    let boxIn = box && box !== document.scrollingElement && box !== document.body ? box : null;
    if (jump) {
      const br = boxIn && boxIn.getBoundingClientRect();
      if (br && br.width * br.height <= vw() * vh() * 0.7 && list.some(c => !boxIn.contains(c.el) && ahead(c.r, r, dir))) list = list.filter(c => !boxIn.contains(c.el)); // 목록 밖으로
      else { const rg = region(live); list = list.filter(c => region(c.el) !== rg); } // 다른 구역(위 제목줄·옆 메뉴·본문·아래 막대)으로
      boxIn = null;
    }
    const liveSticky = stickyOf(live);
    let best = null, bs = Infinity;
    for (const c of list) {
      const el = c.el;
      const horiz = dir === 'left' || dir === 'right', rowIn = horiz && live.tagName === 'LI'; // 목록 한 줄: ←/→로 줄 안의 버튼(담기·빼기·⋯)으로
      const rowOut = horiz && el.tagName === 'LI' && el.contains(live); // 줄 안 버튼에서 ←/→로 그 줄로 돌아오기
      if (el === live || (el.contains(live) && !rowOut) || (live.contains(el) && !inWake && !rowIn)) continue;
      const q = c.r, qx = q.left + q.width / 2, qy = q.top + q.height / 2;
      let major, orth;
      const inside = (inWake || rowIn) && live.contains(el);
      if (dir === 'right') { if (qx <= cx + 1 || (!inside && q.right <= r.right)) continue; major = Math.max(0, q.left - r.right); orth = Math.max(0, Math.max(q.top, r.top) - Math.min(q.bottom, r.bottom)); }
      else if (dir === 'left') { if (qx >= cx - 1 || (!inside && q.left >= r.left)) continue; major = Math.max(0, r.left - q.right); orth = Math.max(0, Math.max(q.top, r.top) - Math.min(q.bottom, r.bottom)); }
      else if (dir === 'down') { if (qy <= cy + 1 || (!inside && q.bottom <= r.bottom)) continue; major = Math.max(0, q.top - r.bottom); orth = Math.max(0, Math.max(q.left, r.left) - Math.min(q.right, r.right)); }
      else { if (qy >= cy - 1 || (!inside && q.top >= r.top)) continue; major = Math.max(0, r.top - q.bottom); orth = Math.max(0, Math.max(q.left, r.left) - Math.min(q.right, r.right)); }
      const side = (dir === 'left' || dir === 'right') ? Math.abs(qy - cy) : Math.abs(qx - cx);
      // 그 방향으로 완전히 넘어가 있는 것 먼저 (겹쳐 걸친 것은 나중)
      const beyond = inside || rowOut || (dir === 'right' ? q.left >= r.right - 2 : dir === 'left' ? q.right <= r.left + 2 : dir === 'down' ? q.top >= r.bottom - 2 : q.bottom <= r.top + 2);
      let s = major + orth * 3 + side * 0.15 + (beyond ? 0 : 1e5) + (rowOut ? 300 : 0) + (boxIn && !boxIn.contains(el) ? 5e4 : 0);
      if (ax0 === 'y' && s < 5e4 && stickyOf(el) && stickyOf(el) !== liveSticky) s += 2e4; // 창 아래에 붙어 있는 버튼(닫기 등)은 목록을 다 내려간 뒤에
      if (s < bs) { bs = s; best = c; }
    }
    // 굴림 상자(설정·목록) 밖으로 나가기 전에, 그 방향으로 더 굴릴 내용이 있으면 먼저 굴림 (위쪽 설명이 잘린 채 나가지 않게)
    if (best && boxIn && !boxIn.contains(best.el) && !jump && ax0 === 'y') {
      const can = dir === 'up' ? boxIn.scrollTop > 2 : boxIn.scrollTop + boxIn.clientHeight < boxIn.scrollHeight - 2;
      if (can) { boxIn.scrollBy(0, (dir === 'up' ? -1 : 1) * boxIn.clientHeight * 0.4); return true; }
    }
    if (best) { mark(best.el); return true; }
    if (jump) return false;
    // 더 갈 곳이 없으면 그 방향으로 굴리기 (긴 글·아직 안 불러온 목록)
    const ax = (dir === 'left' || dir === 'right') ? 'x' : 'y', s2 = scroller(live, ax), k = (dir === 'down' || dir === 'right') ? 1 : -1;
    if (s2) { if (ax === 'y') s2.scrollBy(0, k * vh() * 0.45); else s2.scrollBy(k * vw() * 0.45, 0); }
  }

  // ---- 누르기: 확인 = 누르기, 길게 = 메뉴. 새로 뜬 팝업 메뉴가 있으면 그 안으로 ----
  const keyOf = (c) => c.el;
  // 새로 생긴 것들을 감싼, 떠 있는 상자(position absolute·fixed) = 팝업
  function popupBox(fresh, opener) {
    let ca = fresh[0].el;
    for (const c of fresh) while (ca && !ca.contains(c.el)) ca = ca.parentElement;
    for (let p = ca; p && p !== document.body; p = p.parentElement) {
      const s = getComputedStyle(p).position;
      if ((s === 'absolute' || s === 'fixed') && !(opener && p.contains(opener))) { const br = p.getBoundingClientRect(); return br.width * br.height < vw() * vh() * 0.7 ? p : null; } // 화면 대부분을 덮는 건 새 화면
      if (opener && p.contains(opener)) break;
    }
    return null;
  }
  function afterAct(opener, before) {
    const hash0 = location.hash, trap0 = trap, opener0 = trapOpener, inTrap = !!(trap && trap.contains(opener));
    setTimeout(() => {
      const list = candidates(document.body);
      const fresh = list.filter(c => !before.has(keyOf(c)));
      const or = opener.isConnected ? opener.getBoundingClientRect() : null;
      if (location.hash === hash0 && fresh.length) { // 화면(주소)이 그대로일 때만: 다른 화면으로 가면서 바뀐 제목줄 등을 팝업으로 잘못 잡지 않게
        if (or && or.width > 0 && or.height > 0) { // 누른 것이 그대로 보임 → 새로 뜬 팝업
          const box = popupBox(fresh, opener);
          if (box) { trap = box; trapOpener = opener; const f = first(fresh); if (f) mark(f.el); return; }
        } else if (inTrap && (!opener.isConnected || gone(trap0))) { // 팝업 안 항목을 눌렀더니 그 팝업이 다음 단계 팝업으로 바뀜 (설정 메뉴 → 자막 고르기 등)
          const box = popupBox(fresh, null);
          if (box) { trap = box; trapOpener = opener0; const f = first(fresh); if (f) mark(f.el); return; }
        }
      }
      const sc = scope();
      if (!alive(cur, sc)) { const f = first(candidates(sc), true); if (f) mark(f.el); } // 화면이 바뀜 → 새 화면의 첫 항목
    }, 300);
  }
  const clickAt = (el) => { // 누른 자리(가운데)를 알려 주며 누르기: 그 자리에 뜨는 메뉴가 엉뚱한 곳에 뜨지 않게
    const r = el.getBoundingClientRect();
    el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 }));
  };
  const snapshot = () => new Set(candidates(document.body).map(keyOf));
  function press(el) {
    const before = snapshot();
    if (el._tvKey) { el._tvKey('ok'); afterAct(el, before); return; }
    if (el.matches('.pl')) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true }));
    else if (el.tagName === 'LABEL') { const i = el.querySelector('input') || (el.htmlFor && document.getElementById(el.htmlFor)); clickAt(i || el); }
    else clickAt(el);
    afterAct(el, before);
  }
  function longPress(el) {
    const before = snapshot();
    const r0 = el.getBoundingClientRect();
    if (el._tvMenu) el._tvMenu();
    else if (el.oncontextmenu) el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: r0.left + Math.min(r0.width / 2, 200), clientY: r0.top + r0.height / 2 }));
    else {
      const m = el.querySelector('[data-a=more],.more,[title*="메뉴"],[aria-label*="메뉴"],[title*="더보기"]');
      if (m) clickAt(m);
      else { const r = el.getBoundingClientRect(); el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 })); }
    }
    afterAct(el, before);
  }

  // 진단: 방향키를 눌렀는데 테두리가 안 보일 때 범위·고른 것·후보 수 (엔진 기록으로, 처음 40번)
  let tvdN = 0;
  const dn = (el) => el ? el.tagName.toLowerCase() + (el.id ? '#' + el.id : '') + (typeof el.className === 'string' && el.className.trim() ? '.' + el.className.trim().split(/\s+/).slice(0, 3).join('.') : '') : '-';
  function tvdiag(tag) {
    if (tvdN++ > 40) return;
    try { const sc = scope(); navigator.sendBeacon('/api/log', 'tv ' + tag + ' scope=' + dn(sc) + ' trap=' + dn(trap) + ' cur=' + dn(cur) + (cur ? (cur.isConnected ? '' : '(떨어짐)') + (cur.classList.contains('tvf') ? '' : '(테두리없음)') : '') + ' fs=' + dn(fsEl()) + ' n=' + candidates(sc).length + (cur ? ' r=' + [...Object.values(cur.getBoundingClientRect().toJSON())].slice(0, 4).map(Math.round).join(',') + ' op=' + getComputedStyle(cur).opacity + '/' + (cur.closest('.ctrl,.bar,.ctl') ? getComputedStyle(cur.closest('.ctrl,.bar,.ctl')).opacity : '-') + ' pl=' + (cur.closest('.pl') ? cur.closest('.pl').className : '-') : '') + ' act=' + dn(document.activeElement) + ' #' + location.hash); } catch (e) { try { navigator.sendBeacon('/api/log', 'tv diag 실패 ' + e); } catch (x) { } }
  }
  TV.diag = tvdiag;
  const KEYS = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right' };
  let longT = null, longDone = false, downEl = null;
  const held = {}; // 누르고 있는 방향키
  window.addEventListener('keyup', (e) => { if (KEYS[e.key]) delete held[e.key]; }, true);
  window.addEventListener('blur', () => { for (const k in held) delete held[k]; });
  window.addEventListener('keydown', (e) => {
    const dir = KEYS[e.key];
    const a = document.activeElement;
    if (dir) {
      if (TEXT(a) && a === cur) { // 글자 칸: ←/→ 커서, 글이 여러 줄이면 ↑/↓도
        if (dir === 'left' || dir === 'right') { if (a.tagName !== 'SELECT') return; }
        else if (a.tagName === 'TEXTAREA' && a.value && ((dir === 'up' && a.selectionStart > 0) || (dir === 'down' && a.selectionEnd < a.value.length))) return;
      }
      if (a && a.tagName === 'INPUT' && a.type === 'range' && a === cur && (dir === 'left' || dir === 'right')) return; // 막대: 값 바꾸기
      if (cur && cur._tvKey && cur.isConnected && (dir === 'left' || dir === 'right')) { e.preventDefault(); e.stopImmediatePropagation(); try { cur._tvKey(dir, e.repeat); } catch (x) { } return; } // 진행 막대: 위치 옮기기
      const fs = fsEl();
      if (fs && cur && fs.contains(cur)) { // 조작 막대가 숨었으면 버튼 고른 것도 풀기 (←/→ 다시 앞뒤 이동)
        const pl = fs.matches('.pl') ? fs : fs.querySelector('.pl');
        if (pl && !pl.classList.contains('ui') && !pl.classList.contains('paused') && cur !== pl) { cur.classList.remove('tvf'); cur = null; }
      }
      if (fs && !trap && !(cur && fs.contains(cur) && cur !== fs && !cur.matches('.pl'))) { // 전체 화면 영상에서 버튼을 안 골랐을 때
        if (dir === 'left' || dir === 'right') return; // 앞뒤로 이동 (원래 동작)
        e.preventDefault(); e.stopImmediatePropagation();
        wake(fs.querySelector('.pl') || fs);
        const list = candidates(fs).filter(c => !c.el.matches(WAKE));
        let best = null; for (const c of list) if (!best || c.r.bottom > best.r.bottom + 4 || (Math.abs(c.r.bottom - best.r.bottom) <= 4 && c.r.left < best.r.left)) best = c; // 아래 조작 막대의 왼쪽부터
        if (best) mark(best.el);
        return;
      }
      e.preventDefault(); e.stopImmediatePropagation();
      if (held[e.key] === 'out') return; // 이미 목록 밖으로 나감: 손을 뗄 때까지 그대로
      if (e.repeat || held[e.key]) { if (move(dir, true)) { held[e.key] = 'out'; return; } }
      held[e.key] = true;
      try { move(dir); } catch (x) { try { navigator.sendBeacon('/api/log', 'tv move 오류 ' + x + ' ' + (x.stack || '').split('\n').slice(1, 4).join(' | ')); } catch (y) { } }
      if (!cur || !cur.isConnected || !cur.classList.contains('tvf')) tvdiag(dir); // 테두리가 안 보이는 경우만 기록
      return;
    }
    if (e.key === 'Enter' || e.key === 'NumpadEnter') {
      if (TEXT(a) && a === cur && a.tagName !== 'SELECT') return; // 글자 칸에서 입력 끝 (원래 동작)
      e.preventDefault(); e.stopImmediatePropagation();
      if (e.repeat) return;
      const sc = scope();
      if (!alive(cur, sc)) {
        const fs = fsEl();
        if (fs) { document.body.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true })); return; }
        const f = first(candidates(sc), true); if (f) mark(f.el); return;
      }
      if (TEXT(cur)) { // 글자 칸·고르기 상자: 키보드·목록 열기
        try { cur.focus(); } catch (x) { }
        if (cur.tagName === 'SELECT') { try { cur.showPicker(); } catch (x) { } }
        else { try { AND.showIme && AND.showIme(); } catch (x) { } }
        return;
      }
      if (!cur.classList.contains('tvf')) { mark(cur); return; } // 테두리가 풀려 안 보이던 것: 먼저 보이게만 (보이지 않는 버튼이 눌리지 않게)
      downEl = cur; longDone = false;
      clearTimeout(longT);
      longT = setTimeout(() => { if (downEl && downEl.isConnected) { longDone = true; longPress(downEl); } }, 600);
    }
  }, true);
  window.addEventListener('keyup', (e) => {
    if (e.key !== 'Enter' && e.key !== 'NumpadEnter') return;
    if (!downEl) return;
    e.preventDefault(); e.stopImmediatePropagation();
    clearTimeout(longT);
    const el = downEl; downEl = null;
    if (!longDone && el.isConnected) press(el);
  }, true);
  // 손가락이나 마우스를 쓰면 테두리 숨기기
  window.addEventListener('pointerdown', (e) => { if (e.isTrusted && cur) { cur.classList.remove('tvf'); } }, true);
})();
