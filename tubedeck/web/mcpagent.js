'use strict';
// Claude 연결(MCP) 전용 화면 통로 — 폰 리모컨과 별개. (TubeDeck·MineMusic 같은 파일)
// PC 창에서만 켜짐: /api/mcp/ui/events 로 동작을 받아 실행하고 /api/mcp/ui/reply 로 결과를 보냄.
//  - 화면 읽기(snapshot): 지금 보이는 버튼·메뉴·입력칸 목록 (번호·이름·상태)
//  - 마우스·키보드 흉내: click·context(오른쪽 클릭)·dblclick·hover·input·key·scroll (번호 또는 글자로 고름)
//  - 앱 기능 직접: 재생 세부 조작·상태·화면 이동 (MCPOPS 에 앱별로)
(function () {
  const pcWindow = (location.hostname === '127.0.0.1' || location.hostname === 'localhost') && !window.__REMOTE &&
    !window.TDAndroid && !window.MMAndroid && !window.MMNative && !(window.webkit && window.webkit.messageHandlers);
  if (!pcWindow || window.__mcpAgent) return;
  window.__mcpAgent = true;
  const isMini = location.pathname === '/mini' || location.hash.startsWith('#/miniwin');
  const role = isMini ? 'mini' : 'main';

  // ---------- 화면 읽기 ----------
  const els = new Map(); // 번호 → 요소
  let seq = 0;
  const CLICK_TAGS = { BUTTON: 1, A: 1, INPUT: 1, SELECT: 1, TEXTAREA: 1, LABEL: 1, SUMMARY: 1 };
  function visible(el) {
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return null;
    const cs = getComputedStyle(el);
    if (cs.visibility === 'hidden' || cs.display === 'none' || +cs.opacity < 0.05) return null;
    return r;
  }
  function labelOf(el) {
    const t = (s) => (s || '').replace(/\s+/g, ' ').trim();
    let s = t(el.getAttribute('aria-label')) || t(el.getAttribute('title'));
    if (!s && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) s = t(el.placeholder) || t(el.getAttribute('name')) || ('입력칸(' + (el.type || 'text') + ')');
    if (!s && el.tagName === 'SELECT') s = '고르기: ' + t((el.selectedOptions[0] || {}).textContent);
    if (!s) s = t(el.innerText || el.textContent);
    if (!s) { const im = el.querySelector('img[alt]'); if (im) s = t(im.alt); }
    if (!s) s = '(' + String(el.getAttribute('class') || el.tagName).split(/\s+/).filter(c => c && !/^(on|sel|active|ibtn|btn)$/.test(c)).slice(0, 2).join(' ') + ')';
    return s.length > 70 ? s.slice(0, 70) + '…' : s;
  }
  function stateOf(el) {
    const st = [];
    if (el.disabled) st.push('비활성');
    if (el.type === 'checkbox' || el.type === 'radio') st.push(el.checked ? '켜짐' : '꺼짐');
    else if (el.classList && (el.classList.contains('on') || el.classList.contains('active') || el.classList.contains('sel'))) st.push('켜짐/선택됨');
    if (el.getAttribute('aria-pressed') === 'true' || el.getAttribute('aria-selected') === 'true') st.push('선택됨');
    if ((el.tagName === 'INPUT' && !/checkbox|radio|button|submit/.test(el.type)) || el.tagName === 'TEXTAREA') st.push('값=' + String(el.value).slice(0, 40));
    if (el.type === 'range') st.push('범위 ' + el.min + '~' + el.max);
    return st.join(',');
  }
  const own = (el) => CLICK_TAGS[el.tagName] || el.onclick || el.oncontextmenu || el.getAttribute('role') === 'button' || el.getAttribute('onclick') || (el.hasAttribute('tabindex') && el.tabIndex >= 0);
  function clickable(el) {
    if (el instanceof SVGElement && !own(el)) return false; // 아이콘 그림은 버튼 쪽으로
    // 바깥에 이미 누를 수 있는 요소(버튼·링크 등)가 있으면 안쪽 글자·아이콘은 빼서 중복을 줄임
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) if (own(p)) return false;
    if (own(el)) return true;
    if (getComputedStyle(el).cursor === 'pointer') {
      const p = el.parentElement;
      return !(p && getComputedStyle(p).cursor === 'pointer');
    }
    return false;
  }
  function region(el) {
    const z = el.closest('.menu,.mi,#modal,.modal,.pop,.ctx,.dlg,.sheet,.panel,#side,header,nav,.player,.plr,#bar,#ctrl,aside,main');
    if (!z) return '';
    return z.id ? '#' + z.id : (String(z.className || z.tagName).split(/\s+/)[0] || '');
  }
  function snapshot(a) {
    els.clear();
    const f = (a.filter || '').toLowerCase();
    const items = [];
    const vw = innerWidth, vh = innerHeight;
    for (const el of document.body.querySelectorAll('*')) {
      if (items.length >= (a.limit || 300)) break;
      if (!clickable(el)) continue;
      const r = visible(el);
      if (!r) continue;
      const label = labelOf(el);
      if (f && !label.toLowerCase().includes(f) && !region(el).toLowerCase().includes(f)) continue;
      const inView = r.bottom > 0 && r.right > 0 && r.top < vh && r.left < vw;
      if (!inView && !a.all) continue;
      const id = ++seq;
      els.set(id, el);
      const it = { id, label, kind: el.tagName === 'INPUT' ? 'input:' + (el.type || 'text') : el.tagName.toLowerCase() };
      const s = stateOf(el); if (s) it.state = s;
      const g = region(el); if (g) it.area = g;
      if (!inView) it.offscreen = true;
      items.push(it);
    }
    const media = [...document.querySelectorAll('video,audio')].filter(m => m.src || m.currentSrc).map(m => ({ tag: m.tagName.toLowerCase(), t: +m.currentTime.toFixed(1), d: isFinite(m.duration) ? +m.duration.toFixed(1) : null, paused: m.paused, vol: +m.volume.toFixed(2), muted: m.muted, rate: m.playbackRate, loop: m.loop }));
    const toasts = [...document.querySelectorAll('.toast,.toastIn,.tip')].filter(e => visible(e)).map(e => labelOf(e)).slice(0, 3);
    return { window: role, title: document.title, where: location.hash || location.pathname, scroll: { y: Math.round(scrollY), h: document.documentElement.scrollHeight, vh }, media, toasts, items, more: items.length >= (a.limit || 300) };
  }
  function pick(a) {
    if (a.id !== undefined && a.id !== null && a.id !== '') {
      const el = els.get(+a.id);
      if (!el || !el.isConnected) throw new Error('번호 ' + a.id + ' 를 찾지 못했습니다. 화면이 바뀌었을 수 있으니 snapshot 을 다시 하세요');
      return el;
    }
    const want = String(a.text || '').trim().toLowerCase();
    if (!want) throw new Error('id 또는 text 가 필요합니다');
    let best = null, bestScore = 0;
    for (const el of document.body.querySelectorAll('*')) {
      if (!clickable(el) || !visible(el)) continue;
      const l = labelOf(el).toLowerCase();
      const sc = l === want ? 3 : l.startsWith(want) ? 2 : l.includes(want) ? 1 : 0;
      if (sc > bestScore) { best = el; bestScore = sc; if (sc === 3) break; }
    }
    if (!best) throw new Error("'" + a.text + "' 버튼을 찾지 못했습니다 (snapshot 으로 이름을 확인하세요)");
    return best;
  }
  function pointAt(el, a) {
    el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    const r = el.getBoundingClientRect();
    const fx = a.at !== undefined ? Math.max(0, Math.min(1, +a.at)) : 0.5, fy = a.y !== undefined ? Math.max(0, Math.min(1, +a.y)) : 0.5;
    return { x: r.left + r.width * fx, y: r.top + r.height * fy };
  }
  function fire(el, type, p, extra) {
    const o = Object.assign({ bubbles: true, cancelable: true, composed: true, clientX: p.x, clientY: p.y, view: window, button: 0, buttons: 1 }, extra || {});
    const E = type.startsWith('pointer') ? PointerEvent : type.startsWith('key') ? KeyboardEvent : MouseEvent;
    return el.dispatchEvent(new E(type, o));
  }
  function click(a) {
    const el = pick(a);
    if (el.disabled) throw new Error('비활성 버튼입니다: ' + labelOf(el));
    if (el.tagName === 'INPUT' && el.type === 'range') { // 막대: at(0~1) 위치로
      const f = a.at !== undefined ? +a.at : 0.5;
      el.value = String(+el.min + (+el.max - +el.min) * f);
      el.dispatchEvent(new Event('input', { bubbles: true })); el.dispatchEvent(new Event('change', { bubbles: true }));
      return { done: labelOf(el) + ' → ' + el.value };
    }
    const p = pointAt(el, a);
    const target = document.elementFromPoint(p.x, p.y) || el;
    const t = el.contains(target) ? target : el;
    fire(t, 'pointerover', p); fire(t, 'mouseover', p); fire(t, 'pointermove', p); fire(t, 'mousemove', p);
    fire(t, 'pointerdown', p); fire(t, 'mousedown', p);
    if (t.focus) t.focus({ preventScroll: true });
    fire(t, 'pointerup', p, { buttons: 0 }); fire(t, 'mouseup', p, { buttons: 0 });
    fire(t, 'click', p, { buttons: 0 });
    return { done: '누름: ' + labelOf(el) };
  }
  function context(a) { const el = pick(a), p = pointAt(el, a); fire(el, 'contextmenu', p, { button: 2, buttons: 2 }); return { done: '오른쪽 클릭: ' + labelOf(el) }; }
  function dblclick(a) { click(a); const el = pick(a), p = pointAt(el, a); fire(el, 'click', p, { buttons: 0 }); fire(el, 'dblclick', p, { buttons: 0, detail: 2 }); return { done: '두 번 누름: ' + labelOf(el) }; }
  function hover(a) { const el = pick(a), p = pointAt(el, a); for (const t of ['pointerover', 'pointerenter', 'mouseover', 'mouseenter', 'pointermove', 'mousemove']) fire(el, t, p, { buttons: 0 }); return { done: '마우스 올림: ' + labelOf(el) }; }
  function input(a) {
    const el = pick(a);
    el.focus();
    if (el.tagName === 'SELECT') {
      const o = [...el.options].find(o => o.value === String(a.value) || o.textContent.trim() === String(a.value));
      if (!o) throw new Error('고를 수 있는 값: ' + [...el.options].map(o => o.textContent.trim()).join(', '));
      el.value = o.value;
    } else if (el.type === 'checkbox' || el.type === 'radio') {
      const want = a.value === true || a.value === 'true' || a.value === 'on' || a.value === 1;
      if (el.checked !== want) el.click();
      return { done: labelOf(el) + (el.checked ? ' 켬' : ' 끔') };
    } else {
      const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
      Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, String(a.value ?? ''));
    }
    el.dispatchEvent(new Event('input', { bubbles: true })); el.dispatchEvent(new Event('change', { bubbles: true }));
    if (a.enter) key({ key: 'Enter' }, el);
    return { done: labelOf(el) + ' ← ' + String(a.value ?? '').slice(0, 60) };
  }
  const CODES = { ' ': 'Space', Enter: 'Enter', Escape: 'Escape', ArrowLeft: 'ArrowLeft', ArrowRight: 'ArrowRight', ArrowUp: 'ArrowUp', ArrowDown: 'ArrowDown', Tab: 'Tab', Backspace: 'Backspace', Delete: 'Delete', Home: 'Home', End: 'End', PageUp: 'PageUp', PageDown: 'PageDown' };
  function key(a, target) {
    let k = String(a.key || '');
    const alias = { space: ' ', esc: 'Escape', enter: 'Enter', left: 'ArrowLeft', right: 'ArrowRight', up: 'ArrowUp', down: 'ArrowDown', tab: 'Tab', backspace: 'Backspace', del: 'Delete', delete: 'Delete', home: 'Home', end: 'End', pageup: 'PageUp', pagedown: 'PageDown' };
    if (alias[k.toLowerCase()]) k = alias[k.toLowerCase()];
    if (!k) throw new Error('key 가 필요합니다 (예: space, Escape, ArrowRight, f, m)');
    const code = CODES[k] || (k.length === 1 ? (/[a-z]/i.test(k) ? 'Key' + k.toUpperCase() : /[0-9]/.test(k) ? 'Digit' + k : '') : k);
    const t = target || document.activeElement || document.body;
    const o = { key: k, code, bubbles: true, cancelable: true, ctrlKey: !!a.ctrl, shiftKey: !!a.shift, altKey: !!a.alt, metaKey: !!a.meta };
    t.dispatchEvent(new KeyboardEvent('keydown', o)); t.dispatchEvent(new KeyboardEvent('keyup', o));
    return { done: '키: ' + (a.ctrl ? 'Ctrl+' : '') + (a.shift ? 'Shift+' : '') + (a.alt ? 'Alt+' : '') + k };
  }
  function scroll(a) {
    const dy = +a.dy || (a.to === 'top' ? -1e9 : a.to === 'bottom' ? 1e9 : innerHeight * 0.8);
    if (a.id || a.text) {
      let el = pick(a);
      while (el && el !== document.body && !(el.scrollHeight > el.clientHeight + 4 && /auto|scroll/.test(getComputedStyle(el).overflowY))) el = el.parentElement;
      (el && el !== document.body ? el : document.scrollingElement).scrollBy(0, dy);
    } else {
      const m = document.querySelector('#main,main,.view') ; // 화면 본문이 따로 스크롤되는 경우
      const sc = (m && m.scrollHeight > m.clientHeight + 4) ? m : document.scrollingElement;
      sc.scrollBy(0, dy);
    }
    return { done: '스크롤 ' + Math.round(dy) };
  }

  window.MCPOPS = Object.assign(window.MCPOPS || {}, {
    snapshot, click, context, dblclick, hover, input, key, scroll,
    back() { history.back(); return { done: '뒤로' }; },
    ping() { return { ok: true, window: role }; },
  });

  // ---------- 연결 ----------
  let es = null, retry = 1000;
  function connect() {
    es = new EventSource('/api/mcp/ui/events?role=' + role);
    es.onopen = () => { retry = 1000; };
    es.onmessage = async (m) => {
      let d; try { d = JSON.parse(m.data); } catch (e) { return; }
      let result = null, error = null;
      try {
        const fn = window.MCPOPS[d.op];
        if (!fn) throw new Error('모르는 동작: ' + d.op);
        result = await fn(d.args || {});
      } catch (e) { error = String((e && e.message) || e); }
      fetch('/api/mcp/ui/reply', { method: 'POST', body: JSON.stringify({ rid: d.rid, result, error }) }).catch(() => { });
    };
    es.onerror = () => { es.close(); setTimeout(connect, retry); retry = Math.min(retry * 2, 30000); };
  }
  connect();
})();
