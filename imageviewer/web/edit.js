'use strict';
// 편집: 영역 선택·자르기·복사·붙여넣기, 회전·뒤집기, 크기·해상도, 보정, 그리기, 되돌리기, 저장

const COLORS = ['#ff3b30', '#ffcc00', '#34c759', '#0a84ff', '#ffffff', '#000000'];
const RATIOS = [['free', '자유'], ['orig', '원본 비율'], ['1:1', '1:1'], ['4:3', '4:3'], ['3:2', '3:2'], ['16:9', '16:9'], ['9:16', '9:16'], ['3:4', '3:4']];

const Ed = {
  active: false, cv: null, ctx: null, dirty: false, hist: [], fut: [], ops: [], tool: null,
  sel: null, ratio: 'free', drag: null, layer: null, shape: null, dpi: 0, origEl: null, origInfo: null,
  ov: null, octx: null, pasteAsLayer: false, panning: false,

  init() {
    this.ov = $('#ov'); this.octx = this.ov.getContext('2d');
    this.color = S.drawColor || '#ff3b30'; this.width = S.drawWidth || 4;
    window.addEventListener('keyup', (e) => { if (e.key === ' ') this.panning = false; });
  },

  // ---------- 시작·끝 ----------
  async begin() {
    if (this.active) return true;
    if (!V.el || !V.natW) return false;
    if (V.cur && V.cur.ext === 'gif') toast('움직이는 그림은 첫 장면만 편집됩니다');
    const c = document.createElement('canvas');
    c.width = V.natW; c.height = V.natH;
    const x = c.getContext('2d', { willReadFrequently: false });
    x.drawImage(V.el, 0, 0, V.natW, V.natH);
    this.origEl = V.el; this.origInfo = Object.assign({}, V.cur);
    this.cv = c; this.ctx = x; this.active = true; this.dirty = false; this.hist = []; this.fut = []; this.ops = [];
    this.sel = null; this.layer = null; this.shape = null; this.tool = null;
    this.dpi = 0;
    if (V.cur && V.cur.path && !V.cur.doc) API.get('/api/info?path=' + encodeURIComponent(V.cur.path)).then(d => { this.dpi = d.dpi || 0; }).catch(() => { });
    this.show(c, true);
    $('#stage').classList.add('editing');
    $('#bEdit').classList.add('on');
    this.renderBar();
    this.setTool('select');
    return true;
  },
  // 편집 끝내기 (바뀐 것이 있으면 물어봄). true면 계속 진행해도 됨
  async leave() {
    if (!this.active) return true;
    if (this.dirty) {
      const r = await confirmBox('바뀐 내용을 저장할까요?', '저장하지 않으면 편집한 내용이 사라집니다.', '저장…', { alt: '저장 안 함' });
      if (r === true) { const ok = await this.save(); if (!ok) return false; return true; }
      if (r !== 'alt') return false;
    }
    this.exit(true);
    return true;
  },
  exit(restore) {
    if (!this.active) return;
    this.active = false; this.dirty = false; this.hist = []; this.fut = [];
    this.sel = null; this.layer = null; this.shape = null; this.tool = null;
    this.cv = null; this.ctx = null;
    $('#editbar').hidden = true; $('#editbar').innerHTML = '';
    $('#stage').classList.remove('editing');
    V.stage.style.cursor = '';
    $('#bEdit').classList.remove('on');
    $$('.selbar,.txtin').forEach(x => x.remove());
    if (P.sideOpen === 'adjust') P.close();
    this.clearOverlay();
    if (restore && this.origEl) { V.setImage(this.origEl, this.origInfo); }
    this.origEl = null;
    updateTitle();
    setTimeout(() => V.fit(), 20);
  },
  // 표시할 캔버스 바꾸기
  show(c, keepView) {
    const sizeChanged = c.width !== V.natW || c.height !== V.natH;
    V.layer.innerHTML = ''; V.layer.appendChild(c); V.el = c;
    V.natW = c.width; V.natH = c.height;
    if (V.cur) { V.cur.w = c.width; V.cur.h = c.height; }
    if (sizeChanged || !keepView) V.fit(); else V.apply();
    updateTitle();
  },
  setCanvas(c) { this.cv = c; this.ctx = c.getContext('2d'); this.show(c, true); },
  snapshot(lossless) {
    const c = document.createElement('canvas'); c.width = this.cv.width; c.height = this.cv.height;
    c.getContext('2d').drawImage(this.cv, 0, 0);
    this.hist.push({ c, ops: this.ops ? [...this.ops] : null, dirty: this.dirty });
    if (this.hist.length > 12) this.hist.shift();
    this.fut = [];
    if (!lossless) this.ops = null;
    this.dirty = true;
    updateTitle(); this.updateUndo();
  },
  undo() {
    const s = this.hist.pop(); if (!s) return;
    const c = document.createElement('canvas'); c.width = this.cv.width; c.height = this.cv.height; c.getContext('2d').drawImage(this.cv, 0, 0);
    this.fut.push({ c, ops: this.ops ? [...this.ops] : null, dirty: this.dirty });
    this.ops = s.ops; this.dirty = s.dirty;
    this.sel = null; this.setCanvas(s.c); this.drawOverlay(); this.updateUndo();
  },
  redo() {
    const s = this.fut.pop(); if (!s) return;
    const c = document.createElement('canvas'); c.width = this.cv.width; c.height = this.cv.height; c.getContext('2d').drawImage(this.cv, 0, 0);
    this.hist.push({ c, ops: this.ops ? [...this.ops] : null, dirty: this.dirty });
    this.ops = s.ops; this.dirty = true;
    this.sel = null; this.setCanvas(s.c); this.drawOverlay(); this.updateUndo();
  },
  updateUndo() { const u = $('#editbar .undo'), r = $('#editbar .redo'); if (u) u.disabled = !this.hist.length; if (r) r.disabled = !this.fut.length; },

  // ---------- 편집 막대 ----------
  renderBar() {
    const b = $('#editbar');
    const tb = (t, icn, title) => `<button class="ib t" data-t="${t}" title="${title}">${ic(icn)}</button>`;
    b.innerHTML = `<div class="g">${tb('select', 'select', '영역 선택 (V) — 복사·자르기·저장')}<button class="ib crop" title="자르기 (C)">${ic('crop')}</button></div>
      <div class="g"><button class="ib rl" title="왼쪽으로 회전">${ic('rotL')}</button><button class="ib rr" title="오른쪽으로 회전">${ic('rotR')}</button>
        <button class="ib fh" title="좌우 뒤집기">${ic('flipH')}</button><button class="ib fv" title="상하 뒤집기"><svg class="i" viewBox="0 0 24 24" style="transform:rotate(90deg)"><path d="${IC.flipH}"/></svg></button></div>
      <div class="g"><button class="ib rs" title="크기·해상도(DPI) 조정">${ic('resize')}</button><button class="ib adj" title="보정 (밝기·대비·채도·선명하게)">${ic('tune')}</button></div>
      <div class="g">${tb('pen', 'pen', '펜 (P)')}${tb('marker', 'marker', '형광펜')}${tb('line', 'line', '직선')}${tb('arrow', 'arrow', '화살표 (A)')}${tb('rect', 'rect', '네모')}${tb('ellipse', 'ellipse', '동그라미')}${tb('text', 'text', '글자 (T)')}${tb('mosaic', 'mosaic', '모자이크')}</div>
      <div class="g col2">${COLORS.map(c => `<span class="sw" data-c="${c}" style="background:${c}"></span>`).join('')}<input type="color" class="cc" value="${this.color}" title="다른 색">
        <span class="lbl wl"></span><input type="range" class="wr" min="1" max="40" value="${this.width}"></div>
      <div class="g ratio" hidden><span class="lbl">비율</span><select class="rt">${RATIOS.map(([k, l]) => `<option value="${k}"${this.ratio === k ? ' selected' : ''}>${l}</option>`).join('')}</select><span class="lbl ssz"></span></div>
      <div class="g"><button class="ib pst" title="그림 위에 붙여넣기 (Ctrl+Shift+V)">${ic('paste')}</button><button class="ib cp" title="복사 (Ctrl+C)">${ic('copy')}</button></div>
      <div class="g"><button class="ib undo" title="되돌리기 (Ctrl+Z)" disabled>${ic('undo')}</button><button class="ib redo" title="다시 하기 (Ctrl+Y)" disabled>${ic('redo')}</button></div>
      <div class="g end"><button class="btn sm pri sv">${ic('save', 'sm')}저장</button><button class="btn sm ghost dn" title="편집 끝내기 (Esc)">${ic('close', 'sm')}끝내기</button></div>`;
    b.hidden = false;
    $$('.t', b).forEach(x => x.onclick = () => this.setTool(x.dataset.t));
    b.querySelector('.crop').onclick = () => { if (this.sel) this.crop(); else { this.setTool('select'); toast('자를 부분을 끌어서 고른 뒤 [자르기]나 Enter를 누르세요'); } };
    b.querySelector('.rl').onclick = () => this.rotate(-90); b.querySelector('.rr').onclick = () => this.rotate(90);
    b.querySelector('.fh').onclick = () => this.flip('h'); b.querySelector('.fv').onclick = () => this.flip('v');
    b.querySelector('.rs').onclick = () => this.resizeDialog();
    b.querySelector('.adj').onclick = () => P.toggle('adjust');
    $$('.sw', b).forEach(x => x.onclick = () => this.setColor(x.dataset.c));
    b.querySelector('.cc').oninput = (e) => this.setColor(e.target.value);
    b.querySelector('.wr').oninput = (e) => { this.width = +e.target.value; this.updWidth(); };
    b.querySelector('.wr').onchange = () => saveSettings({ drawWidth: this.width });
    b.querySelector('.rt').onchange = (e) => { this.ratio = e.target.value; if (this.sel) { this.applyRatio(this.sel, 'se'); this.drawOverlay(); } };
    b.querySelector('.pst').onclick = () => { this.pasteAsLayer = true; pasteFromClipboardAPI(true).finally(() => { }); };
    b.querySelector('.cp').onclick = () => this.copy();
    b.querySelector('.undo').onclick = () => this.undo(); b.querySelector('.redo').onclick = () => this.redo();
    b.querySelector('.sv').onclick = () => this.save();
    b.querySelector('.dn').onclick = () => this.leave();
    this.setColor(this.color, true); this.updWidth();
    setTimeout(() => V.fitted && V.fit(), 30);
  },
  setColor(c, quiet) {
    this.color = c;
    $$('#editbar .sw').forEach(x => x.classList.toggle('on', x.dataset.c.toLowerCase() === c.toLowerCase()));
    const cc = $('#editbar .cc'); if (cc) cc.value = c;
    if (!quiet) saveSettings({ drawColor: c });
  },
  updWidth() { const l = $('#editbar .wl'); if (l) l.textContent = this.tool === 'text' ? `글자 ${this.fontSize()}px` : this.tool === 'mosaic' ? `칸 ${this.mosaicBlock()}px` : `굵기 ${this.width}`; },
  fontSize() { return Math.round(Math.max(10, this.width * 6) * Math.max(1, Math.min(V.natW, V.natH) / 1200)); },
  mosaicBlock() { return Math.max(4, Math.round(this.width * 2.5 * Math.max(1, Math.min(V.natW, V.natH) / 1500))); },
  setTool(t) {
    this.commitText();
    if (this.layer && t !== 'layer') this.applyLayer();
    this.tool = t;
    $$('#editbar .t').forEach(x => x.classList.toggle('on', x.dataset.t === t));
    const rg = $('#editbar .ratio'); if (rg) rg.hidden = t !== 'select';
    const draw = !['select', 'layer', null].includes(t);
    const cg = $('#editbar .col2'); if (cg) cg.style.opacity = draw ? 1 : .45;
    V.stage.style.cursor = t === 'text' ? 'text' : draw ? 'crosshair' : t === 'select' ? 'crosshair' : '';
    if (t !== 'select') this.sel = null;
    this.updWidth(); this.drawOverlay();
  },

  // ---------- 회전·뒤집기·자르기·크기 ----------
  rotate(deg) {
    this.commitText(); this.snapshot(true);
    if (this.ops) this.ops.push({ rot: (deg + 360) % 360 });
    const s = this.cv, c = document.createElement('canvas');
    const q = Math.abs(deg) % 180 === 90;
    c.width = q ? s.height : s.width; c.height = q ? s.width : s.height;
    const x = c.getContext('2d');
    x.translate(c.width / 2, c.height / 2); x.rotate(deg * Math.PI / 180); x.drawImage(s, -s.width / 2, -s.height / 2);
    this.sel = null; this.setCanvas(c); V.fit();
  },
  flip(dir) {
    this.commitText(); this.snapshot(true);
    if (this.ops) this.ops.push({ flip: dir });
    const s = this.cv, c = document.createElement('canvas'); c.width = s.width; c.height = s.height;
    const x = c.getContext('2d');
    if (dir === 'h') { x.translate(c.width, 0); x.scale(-1, 1); } else { x.translate(0, c.height); x.scale(1, -1); }
    x.drawImage(s, 0, 0); this.setCanvas(c); this.drawOverlay();
  },
  regionCanvas(r) {
    const c = document.createElement('canvas'); c.width = Math.max(1, Math.round(r.w)); c.height = Math.max(1, Math.round(r.h));
    c.getContext('2d').drawImage(this.cv, Math.round(r.x), Math.round(r.y), c.width, c.height, 0, 0, c.width, c.height);
    return c;
  },
  crop() {
    const r = this.sel; if (!r || r.w < 2 || r.h < 2) return;
    this.snapshot();
    this.sel = null; this.setCanvas(this.regionCanvas(r)); V.fit();
    toast(`${Math.round(r.w)} × ${Math.round(r.h)}로 잘랐습니다`);
  },
  async resizeTo(w, h) {
    w = Math.max(1, Math.round(w)); h = Math.max(1, Math.round(h));
    if (w === this.cv.width && h === this.cv.height) return;
    this.snapshot();
    let src = this.cv;
    const c = document.createElement('canvas'); c.width = w; c.height = h;
    try {
      const bm = await createImageBitmap(src, { resizeWidth: w, resizeHeight: h, resizeQuality: 'high' });
      c.getContext('2d').drawImage(bm, 0, 0); bm.close();
    } catch {
      const x = c.getContext('2d'); x.imageSmoothingQuality = 'high'; x.drawImage(src, 0, 0, w, h);
    }
    this.sel = null; this.setCanvas(c); V.fit();
  },
  resizeDialog() {
    const W = this.cv.width, H = this.cv.height;
    const d = openModal(`<div class="dlg"><div class="dh"><h2>크기·해상도 조정</h2></div><div class="db">
      <div class="note">지금 크기: ${W} × ${H} 픽셀</div>
      <div class="field"><span>빠른 선택</span><div class="seg pre"><button data-p="50">50%</button><button data-p="75">75%</button><button data-w="3840">긴 쪽 3840</button><button data-w="1920">긴 쪽 1920</button><button data-w="1280">긴 쪽 1280</button><button data-w="800">긴 쪽 800</button></div></div>
      <div class="field"><span>단위</span><div class="seg unit"><button data-u="px" class="on">픽셀</button><button data-u="pct">퍼센트(%)</button><button data-u="cm">인쇄 크기(cm)</button></div></div>
      <div style="display:flex;gap:10px;align-items:flex-end">
        <div class="field" style="flex:1"><span>너비</span><input type="number" class="w" min="1" step="any" value="${W}"></div>
        <button class="ib lk on" title="비율 유지" style="margin-bottom:12px">${ic('pin', 'sm')}</button>
        <div class="field" style="flex:1"><span>높이</span><input type="number" class="h" min="1" step="any" value="${H}"></div></div>
      <div class="field"><span>해상도(DPI) — 인쇄할 때 1인치에 들어갈 픽셀 수. 화면 크기는 바뀌지 않음</span><div class="in"><input type="number" class="dpi" min="0" max="2400" value="${this.dpi || 96}"><div class="seg dp"><button data-d="72">72</button><button data-d="96">96</button><button data-d="150">150</button><button data-d="300">300</button></div></div></div>
      <div class="note res"></div></div>
      <div class="df"><button class="btn cancel">취소</button><button class="btn pri ok">적용</button></div></div>`);
    let unit = 'px', lock = true;
    const wi = d.querySelector('.w'), hi = d.querySelector('.h'), di = d.querySelector('.dpi');
    const toPx = () => {
      let w = +wi.value, hh = +hi.value; const dpi = +di.value || 96;
      if (unit === 'pct') { w = W * w / 100; hh = H * hh / 100; }
      if (unit === 'cm') { w = w / 2.54 * dpi; hh = hh / 2.54 * dpi; }
      return [Math.round(w), Math.round(hh)];
    };
    const fromPx = (w, hh) => { const dpi = +di.value || 96; if (unit === 'px') return [w, hh]; if (unit === 'pct') return [+(w / W * 100).toFixed(1), +(hh / H * 100).toFixed(1)]; return [+(w / dpi * 2.54).toFixed(2), +(hh / dpi * 2.54).toFixed(2)]; };
    const upd = () => { const [w, hh] = toPx(); const dpi = +di.value || 96; d.querySelector('.res').textContent = `결과: ${w} × ${hh} 픽셀 · 인쇄하면 ${(w / dpi * 2.54).toFixed(1)} × ${(hh / dpi * 2.54).toFixed(1)} cm (${dpi} DPI)`; };
    const setPx = (w, hh) => { const [a, b] = fromPx(w, hh); wi.value = a; hi.value = b; upd(); };
    wi.oninput = () => { if (lock) { const [w] = toPx(); setPxKeep('w', w); } upd(); };
    hi.oninput = () => { if (lock) { const [, hh] = toPx(); setPxKeep('h', hh); } upd(); };
    function setPxKeep(which, v) { if (which === 'w') { const [, b] = fromPx(v, v * H / W); hi.value = b; } else { const [a] = fromPx(v * W / H, v); wi.value = a; } }
    di.oninput = upd;
    $$('.unit button', d).forEach(b => b.onclick = () => { const [w, hh] = toPx(); unit = b.dataset.u; $$('.unit button', d).forEach(x => x.classList.toggle('on', x === b)); setPx(w, hh); });
    $$('.pre button', d).forEach(b => b.onclick = () => { if (b.dataset.p) setPx(W * b.dataset.p / 100, H * b.dataset.p / 100); else { const L = +b.dataset.w, s = L / Math.max(W, H); setPx(W * s, H * s); } });
    $$('.dp button', d).forEach(b => b.onclick = () => { di.value = b.dataset.d; upd(); });
    d.querySelector('.lk').onclick = (e) => { lock = !lock; e.currentTarget.classList.toggle('on', lock); };
    d.querySelector('.cancel').onclick = () => closeModal();
    d.querySelector('.ok').onclick = async () => { const [w, hh] = toPx(); const dpi = +di.value; closeModal(); if (dpi > 0 && dpi !== this.dpi) { this.dpi = dpi; if (w === W && hh === H) { this.dirty = true; this.ops = null; updateTitle(); toast(`해상도를 ${dpi} DPI로 바꿨습니다 (저장할 때 적용)`); } } await this.resizeTo(w, hh); };
    upd();
  },

  // ---------- 보정 ----------
  adj: null,
  adjustStart() {
    if (!this.active) return;
    this.adj = { b: 0, c: 0, s: 0, w: 0, sharp: 0, gray: false, sepia: false, lo: 0, hi: 255 };
    // 미리 보기는 작은 캔버스로 (빠르게)
    const sc = Math.min(1, 1600 / Math.max(this.cv.width, this.cv.height));
    const p = document.createElement('canvas'); p.width = Math.round(this.cv.width * sc); p.height = Math.round(this.cv.height * sc);
    p.getContext('2d').drawImage(this.cv, 0, 0, p.width, p.height);
    this.adjSrc = p.getContext('2d').getImageData(0, 0, p.width, p.height);
    this.adjPrev = p; p.style.width = this.cv.width + 'px'; p.style.height = this.cv.height + 'px';
    V.layer.innerHTML = ''; V.layer.appendChild(p);
  },
  adjustPreview() {
    if (!this.adjPrev) return;
    const id = new ImageData(new Uint8ClampedArray(this.adjSrc.data), this.adjSrc.width, this.adjSrc.height);
    adjustPixels(id, this.adj, this.adjPrev.width / this.cv.width);
    this.adjPrev.getContext('2d').putImageData(id, 0, 0);
  },
  adjustAuto() {
    // 어두운 쪽·밝은 쪽 0.5%를 기준으로 범위를 넓힘
    const d = this.adjSrc.data, hist = new Array(256).fill(0); let n = 0;
    for (let i = 0; i < d.length; i += 16) { hist[(d[i] * 77 + d[i + 1] * 150 + d[i + 2] * 29) >> 8]++; n++; }
    let acc = 0, lo = 0, hi = 255;
    for (let v = 0; v < 256; v++) { acc += hist[v]; if (acc > n * 0.005) { lo = v; break; } }
    acc = 0; for (let v = 255; v >= 0; v--) { acc += hist[v]; if (acc > n * 0.005) { hi = v; break; } }
    if (hi - lo < 40) { lo = 0; hi = 255; }
    this.adj.lo = lo; this.adj.hi = hi; this.adj.s = Math.max(this.adj.s, 8);
  },
  adjustApply() {
    if (!this.adj) return;
    const a = this.adj; this.adj = null;
    const changed = a.b || a.c || a.s || a.w || a.sharp || a.gray || a.sepia || a.lo || a.hi !== 255;
    this.adjPrev = null; this.adjSrc = null;
    if (!changed) { this.show(this.cv, true); return; }
    this.snapshot();
    const id = this.ctx.getImageData(0, 0, this.cv.width, this.cv.height);
    adjustPixels(id, a, 1);
    this.ctx.putImageData(id, 0, 0);
    this.show(this.cv, true);
    toast('보정을 적용했습니다');
  },
  adjustCancel() { if (!this.adj) return; this.adj = null; this.adjPrev = null; this.adjSrc = null; this.show(this.cv, true); },

  // ---------- 복사·붙여넣기 ----------
  async copy() {
    const c = this.sel && this.sel.w > 1 ? this.regionCanvas(this.sel) : this.cv;
    try {
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Promise(res => c.toBlob(res, 'image/png')) })]);
      toast(this.sel ? `선택한 부분(${c.width} × ${c.height})을 복사했습니다` : '그림을 복사했습니다');
    } catch (e) { toast('복사하지 못했습니다: ' + e.message, { err: true }); }
  },
  pasteLayer(blob) {
    if (!this.active) return;
    const img = new Image();
    img.onload = () => {
      const W = this.cv.width, H = this.cv.height;
      let w = img.naturalWidth, hh = img.naturalHeight;
      const s = Math.min(1, W * 0.8 / w, H * 0.8 / hh); w *= s; hh *= s;
      // 선택 영역이 있으면 그 자리에
      const at = this.sel ? { x: this.sel.x, y: this.sel.y } : { x: (W - w) / 2, y: (H - hh) / 2 };
      this.layer = { img, x: at.x, y: at.y, w, h: hh, ar: img.naturalWidth / img.naturalHeight };
      this.setTool('layer');
      toast('끌어서 옮기고 모서리로 크기를 바꾼 뒤 Enter(또는 [붙이기])');
    };
    img.src = URL.createObjectURL(blob);
  },
  applyLayer() {
    const L = this.layer; if (!L) return;
    this.layer = null;
    this.snapshot();
    this.ctx.drawImage(L.img, L.x, L.y, L.w, L.h);
    this.show(this.cv, true); this.drawOverlay();
  },

  // ---------- 마우스 ----------
  pos(e) { const r = V.stage.getBoundingClientRect(); return { sx: e.clientX - r.left, sy: e.clientY - r.top, ...V.toImg(e.clientX - r.left, e.clientY - r.top) }; },
  handleAt(r, sx, sy) {
    const a = V.toScr(r.x, r.y), b = V.toScr(r.x + r.w, r.y + r.h), m = 9;
    const hs = { nw: [a.x, a.y], ne: [b.x, a.y], sw: [a.x, b.y], se: [b.x, b.y], n: [(a.x + b.x) / 2, a.y], s: [(a.x + b.x) / 2, b.y], w: [a.x, (a.y + b.y) / 2], e: [b.x, (a.y + b.y) / 2] };
    for (const [k, [x, y]] of Object.entries(hs)) if (Math.abs(sx - x) < m && Math.abs(sy - y) < m) return k;
    if (sx > a.x && sx < b.x && sy > a.y && sy < b.y) return 'move';
    return null;
  },
  pointerDown(e) {
    if (e.button === 1 || this.panning || e.button === 2) return false; // 가운데 버튼·Space: 화면 이동
    if (e.button !== 0) return false;
    const p = this.pos(e);
    V.stage.setPointerCapture(e.pointerId);
    const t = this.tool;
    if (t === 'layer' && this.layer) {
      const hd = this.handleAt(this.layer, p.sx, p.sy);
      if (!hd) { this.applyLayer(); this.setTool('select'); return true; }
      this.drag = { kind: 'layer', hd, p, o: { ...this.layer } };
      return true;
    }
    if (t === 'select') {
      const hd = this.sel ? this.handleAt(this.sel, p.sx, p.sy) : null;
      if (hd) this.drag = { kind: 'sel', hd, p, o: { ...this.sel } };
      else { this.sel = { x: this.clampX(p.x), y: this.clampY(p.y), w: 0, h: 0 }; this.drag = { kind: 'sel', hd: 'new', p, o: { ...this.sel } }; }
      this.drawOverlay();
      return true;
    }
    if (t === 'text') { this.commitText(); this.startText(p); return true; }
    if (['pen', 'marker', 'line', 'arrow', 'rect', 'ellipse', 'mosaic'].includes(t)) {
      this.shape = { t, pts: [{ x: p.x, y: p.y }], shift: e.shiftKey };
      this.drag = { kind: 'shape' };
      this.drawOverlay();
      return true;
    }
    return false;
  },
  clampX(x) { return Math.max(0, Math.min(this.cv.width, x)); },
  clampY(y) { return Math.max(0, Math.min(this.cv.height, y)); },
  pointerMove(e) {
    if (!this.drag) {
      // 손잡이 위 커서 모양
      if (this.tool === 'select' && this.sel || this.tool === 'layer' && this.layer) {
        const p = this.pos(e), hd = this.handleAt(this.tool === 'layer' ? this.layer : this.sel, p.sx, p.sy);
        V.stage.style.cursor = hd === 'move' ? 'move' : hd ? ({ nw: 'nwse', se: 'nwse', ne: 'nesw', sw: 'nesw', n: 'ns', s: 'ns', e: 'ew', w: 'ew' }[hd] + '-resize') : 'crosshair';
      }
      return false;
    }
    const p = this.pos(e), d = this.drag;
    if (d.kind === 'sel') {
      const r = this.sel, o = d.o, dx = p.x - d.p.x, dy = p.y - d.p.y;
      if (d.hd === 'new') {
        let x0 = d.p.x, y0 = d.p.y, x1 = this.clampX(p.x), y1 = this.clampY(p.y);
        r.x = Math.min(x0, x1); r.y = Math.min(y0, y1); r.w = Math.abs(x1 - x0); r.h = Math.abs(y1 - y0);
        if (e.shiftKey && this.ratio === 'free') { const m = Math.min(r.w, r.h); r.w = r.h = m; if (x1 < x0) r.x = x0 - m; if (y1 < y0) r.y = y0 - m; }
        this.applyRatio(r, (x1 < x0 ? (y1 < y0 ? 'nw' : 'sw') : (y1 < y0 ? 'ne' : 'se')), d.p);
      } else if (d.hd === 'move') {
        r.x = Math.max(0, Math.min(this.cv.width - o.w, o.x + dx)); r.y = Math.max(0, Math.min(this.cv.height - o.h, o.y + dy));
      } else {
        let x0 = o.x, y0 = o.y, x1 = o.x + o.w, y1 = o.y + o.h;
        if (d.hd.includes('w')) x0 = this.clampX(o.x + dx); if (d.hd.includes('e')) x1 = this.clampX(o.x + o.w + dx);
        if (d.hd.includes('n')) y0 = this.clampY(o.y + dy); if (d.hd.includes('s')) y1 = this.clampY(o.y + o.h + dy);
        r.x = Math.min(x0, x1); r.y = Math.min(y0, y1); r.w = Math.abs(x1 - x0); r.h = Math.abs(y1 - y0);
        this.applyRatio(r, d.hd);
      }
      this.drawOverlay();
    } else if (d.kind === 'layer') {
      const L = this.layer, o = d.o, dx = p.x - d.p.x, dy = p.y - d.p.y;
      if (d.hd === 'move') { L.x = o.x + dx; L.y = o.y + dy; }
      else {
        let w = o.w + (d.hd.includes('e') ? dx : d.hd.includes('w') ? -dx : 0);
        if (!d.hd.includes('e') && !d.hd.includes('w')) w = (o.h + (d.hd.includes('s') ? dy : -dy)) * L.ar;
        w = Math.max(8, w); const hh = w / L.ar;
        L.x = d.hd.includes('w') ? o.x + o.w - w : o.x; L.y = d.hd.includes('n') ? o.y + o.h - hh : o.y; L.w = w; L.h = hh;
      }
      this.drawOverlay();
    } else if (d.kind === 'shape') {
      const s = this.shape;
      if (s.t === 'pen' || s.t === 'marker') s.pts.push({ x: p.x, y: p.y }); else s.pts[1] = { x: p.x, y: p.y };
      s.shift = e.shiftKey;
      this.drawOverlay();
    }
    return true;
  },
  pointerUp(e) {
    const d = this.drag; if (!d) return false;
    this.drag = null;
    if (d.kind === 'sel') {
      if (this.sel && (this.sel.w < 3 || this.sel.h < 3)) this.sel = null;
      this.drawOverlay();
    } else if (d.kind === 'shape') {
      const s = this.shape; this.shape = null;
      if (s.pts.length >= 2 || s.t === 'pen') this.commitShape(s);
      this.drawOverlay();
    }
    return true;
  },
  applyRatio(r, hd) {
    let k = null;
    if (this.ratio === 'orig') k = (this.origInfo && this.origInfo.w ? this.origInfo.w / this.origInfo.h : this.cv.width / this.cv.height);
    else if (this.ratio !== 'free') { const [a, b] = this.ratio.split(':').map(Number); k = a / b; }
    if (!k || !r) return;
    if (r.w / k > r.h) r.w = r.h * k; else r.h = r.w / k;
    if (hd && hd.includes('w')) { /* 오른쪽 끝 고정 */ }
    r.w = Math.min(r.w, this.cv.width - r.x); r.h = Math.min(r.h, this.cv.height - r.y);
    if (r.w / k > r.h) r.w = r.h * k; else r.h = r.w / k;
  },

  // ---------- 그리기 ----------
  strokeStyle(x, s, scale) {
    x.strokeStyle = x.fillStyle = this.color;
    x.lineWidth = this.width * scale;
    x.lineCap = 'round'; x.lineJoin = 'round';
    if (s.t === 'marker') { x.globalAlpha = 0.38; x.lineWidth = this.width * 4 * scale; x.lineCap = 'butt'; }
  },
  drawShape(x, s, map, scale) {
    const pts = s.pts.map(map);
    x.save(); this.strokeStyle(x, s, scale);
    let [a, b] = [pts[0], pts[pts.length - 1]];
    if (s.shift && (s.t === 'line' || s.t === 'arrow')) { const dx = b.x - a.x, dy = b.y - a.y, ang = Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) * Math.PI / 4, len = Math.hypot(dx, dy); b = { x: a.x + Math.cos(ang) * len, y: a.y + Math.sin(ang) * len }; }
    if ((s.t === 'rect' || s.t === 'ellipse' || s.t === 'mosaic') && s.shift) { const m = Math.min(Math.abs(b.x - a.x), Math.abs(b.y - a.y)); b = { x: a.x + Math.sign(b.x - a.x) * m, y: a.y + Math.sign(b.y - a.y) * m }; }
    x.beginPath();
    switch (s.t) {
      case 'pen': case 'marker':
        x.moveTo(pts[0].x, pts[0].y);
        if (pts.length === 1) x.lineTo(pts[0].x + 0.1, pts[0].y + 0.1);
        for (let i = 1; i < pts.length - 1; i++) { const mx = (pts[i].x + pts[i + 1].x) / 2, my = (pts[i].y + pts[i + 1].y) / 2; x.quadraticCurveTo(pts[i].x, pts[i].y, mx, my); }
        if (pts.length > 1) x.lineTo(pts[pts.length - 1].x, pts[pts.length - 1].y);
        x.stroke(); break;
      case 'line': x.moveTo(a.x, a.y); x.lineTo(b.x, b.y); x.stroke(); break;
      case 'arrow': {
        const ang = Math.atan2(b.y - a.y, b.x - a.x), hl = Math.max(12 * scale, x.lineWidth * 4), hw = hl * 0.55;
        const bx = b.x - Math.cos(ang) * hl * 0.8, by = b.y - Math.sin(ang) * hl * 0.8;
        x.moveTo(a.x, a.y); x.lineTo(bx, by); x.stroke();
        x.beginPath(); x.moveTo(b.x, b.y);
        x.lineTo(b.x - Math.cos(ang) * hl + Math.sin(ang) * hw, b.y - Math.sin(ang) * hl - Math.cos(ang) * hw);
        x.lineTo(b.x - Math.cos(ang) * hl - Math.sin(ang) * hw, b.y - Math.sin(ang) * hl + Math.cos(ang) * hw);
        x.closePath(); x.fill(); break;
      }
      case 'rect': x.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y)); break;
      case 'ellipse': x.ellipse((a.x + b.x) / 2, (a.y + b.y) / 2, Math.abs(b.x - a.x) / 2, Math.abs(b.y - a.y) / 2, 0, 0, Math.PI * 2); x.stroke(); break;
      case 'mosaic': x.setLineDash([6, 4]); x.lineWidth = 1.5; x.strokeStyle = '#fff'; x.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y)); break;
    }
    x.restore();
    return { a, b };
  },
  commitShape(s) {
    this.snapshot();
    if (s.t === 'mosaic') {
      let [a, b] = [s.pts[0], s.pts[s.pts.length - 1]];
      const x0 = Math.max(0, Math.round(Math.min(a.x, b.x))), y0 = Math.max(0, Math.round(Math.min(a.y, b.y)));
      const x1 = Math.min(this.cv.width, Math.round(Math.max(a.x, b.x))), y1 = Math.min(this.cv.height, Math.round(Math.max(a.y, b.y)));
      if (x1 - x0 > 1 && y1 - y0 > 1) mosaicRect(this.ctx, x0, y0, x1 - x0, y1 - y0, this.mosaicBlock());
    } else this.drawShape(this.ctx, s, p => p, 1);
    this.show(this.cv, true);
  },
  mosaicSel() {
    const r = this.sel; if (!r) return;
    this.snapshot(); mosaicRect(this.ctx, Math.round(r.x), Math.round(r.y), Math.round(r.w), Math.round(r.h), this.mosaicBlock());
    this.show(this.cv, true); this.drawOverlay();
  },
  // 글자: 그 자리에 입력 칸을 띄우고 Enter로 그림에 새김
  startText(p) {
    const fs = this.fontSize();
    const el = h(`<div class="txtin" contenteditable="true" spellcheck="false"></div>`);
    el.style.left = p.sx + 'px'; el.style.top = (p.sy - fs * V.scale * 0.6) + 'px';
    el.style.fontSize = (fs * V.scale) + 'px'; el.style.color = this.color;
    el.style.fontFamily = '"Malgun Gothic","Segoe UI",sans-serif';
    el._at = { x: p.x, y: p.y - fs * 0.6, fs, color: this.color };
    V.stage.appendChild(el);
    setTimeout(() => el.focus(), 0);
    el.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); this.commitText(); } if (e.key === 'Escape') { el.remove(); } };
    el.onpointerdown = (e) => e.stopPropagation();
    this.textEl = el;
  },
  commitText() {
    const el = this.textEl; if (!el) return;
    this.textEl = null;
    const t = el.innerText.replace(/\n$/, ''); const a = el._at; el.remove();
    if (!t.trim()) return;
    this.snapshot();
    const x = this.ctx; x.save();
    x.font = `600 ${a.fs}px "Malgun Gothic","Segoe UI",sans-serif`; x.textBaseline = 'top'; x.fillStyle = a.color;
    // 밝은 글자엔 어두운 테두리, 어두운 글자엔 밝은 테두리 (어디서나 잘 보이게)
    const light = parseInt(a.color.slice(1, 3), 16) * 0.3 + parseInt(a.color.slice(3, 5), 16) * 0.59 + parseInt(a.color.slice(5, 7), 16) * 0.11 > 150;
    x.lineWidth = Math.max(2, a.fs / 9); x.strokeStyle = light ? 'rgba(0,0,0,.55)' : 'rgba(255,255,255,.6)'; x.lineJoin = 'round';
    t.split('\n').forEach((ln, i) => { x.strokeText(ln, a.x, a.y + i * a.fs * 1.25); x.fillText(ln, a.x, a.y + i * a.fs * 1.25); });
    x.restore();
    this.show(this.cv, true);
  },

  // ---------- 화면 위 표시 (선택 영역·그리는 중인 모양·붙인 그림) ----------
  clearOverlay() { const o = this.ov; if (!o) return; this.octx.clearRect(0, 0, o.width, o.height); $$('.selbar').forEach(x => x.remove()); },
  drawOverlay() {
    const o = this.ov; if (!o) return;
    const r = V.stage.getBoundingClientRect(), dpr = devicePixelRatio || 1;
    if (o.width !== Math.round(r.width * dpr) || o.height !== Math.round(r.height * dpr)) { o.width = Math.round(r.width * dpr); o.height = Math.round(r.height * dpr); o.style.width = r.width + 'px'; o.style.height = r.height + 'px'; }
    const x = this.octx; x.setTransform(dpr, 0, 0, dpr, 0, 0); x.clearRect(0, 0, r.width, r.height);
    $$('.selbar').forEach(el => el.remove());
    if (!this.active) return;
    const map = (p) => V.toScr(p.x, p.y);
    if (this.sel) {
      const s = this.sel, a = map(s), b = V.toScr(s.x + s.w, s.y + s.h);
      x.fillStyle = 'rgba(0,0,0,.5)';
      x.beginPath(); x.rect(0, 0, r.width, r.height); x.rect(a.x, a.y, b.x - a.x, b.y - a.y); x.fill('evenodd');
      x.strokeStyle = '#fff'; x.lineWidth = 1; x.setLineDash([5, 4]); x.strokeRect(a.x + .5, a.y + .5, b.x - a.x, b.y - a.y); x.setLineDash([]);
      // 3등분 선
      x.strokeStyle = 'rgba(255,255,255,.25)';
      for (let i = 1; i < 3; i++) { x.beginPath(); x.moveTo(a.x + (b.x - a.x) * i / 3, a.y); x.lineTo(a.x + (b.x - a.x) * i / 3, b.y); x.moveTo(a.x, a.y + (b.y - a.y) * i / 3); x.lineTo(b.x, a.y + (b.y - a.y) * i / 3); x.stroke(); }
      this.handles(x, a, b);
      const label = `${Math.round(s.w)} × ${Math.round(s.h)}`;
      x.font = '12px "Segoe UI"'; const tw = x.measureText(label).width;
      x.fillStyle = 'rgba(0,0,0,.75)'; x.fillRect(a.x, a.y - 22 < 0 ? a.y + 4 : a.y - 22, tw + 12, 18);
      x.fillStyle = '#fff'; x.fillText(label, a.x + 6, (a.y - 22 < 0 ? a.y + 4 : a.y - 22) + 13);
      const sz = $('#editbar .ssz'); if (sz) sz.textContent = label;
      if (!this.drag && s.w > 2) this.selBar(a, b, [['crop', '자르기', () => this.crop()], ['copy', '복사', () => this.copy()], ['save', '이 부분 저장…', () => P.saveDialog({ canvas: this.regionCanvas(this.sel), name: (V.cur && V.cur.name ? stem(V.cur.name) : '그림') + '_부분', src: V.cur && V.cur.path, region: true })], ['mosaic', '모자이크', () => this.mosaicSel()], ['close', '', () => { this.sel = null; this.drawOverlay(); }]]);
    } else { const sz = $('#editbar .ssz'); if (sz) sz.textContent = ''; }
    if (this.shape) this.drawShape(x, this.shape, map, V.scale);
    if (this.layer) {
      const L = this.layer, a = map(L), b = V.toScr(L.x + L.w, L.y + L.h);
      x.drawImage(L.img, a.x, a.y, b.x - a.x, b.y - a.y);
      x.strokeStyle = '#4d9fff'; x.lineWidth = 1.5; x.strokeRect(a.x, a.y, b.x - a.x, b.y - a.y);
      this.handles(x, a, b);
      if (!this.drag) this.selBar(a, b, [['check', '붙이기', () => { this.applyLayer(); this.setTool('select'); }], ['close', '취소', () => { this.layer = null; this.setTool('select'); }]]);
    }
  },
  handles(x, a, b) {
    x.fillStyle = '#fff'; x.strokeStyle = '#4d9fff'; x.lineWidth = 1.5;
    for (const [hx, hy] of [[a.x, a.y], [b.x, a.y], [a.x, b.y], [b.x, b.y], [(a.x + b.x) / 2, a.y], [(a.x + b.x) / 2, b.y], [a.x, (a.y + b.y) / 2], [b.x, (a.y + b.y) / 2]]) {
      x.beginPath(); x.rect(hx - 4.5, hy - 4.5, 9, 9); x.fill(); x.stroke();
    }
  },
  selBar(a, b, acts) {
    const bar = h('<div class="selbar"></div>');
    for (const [icn, label, fn] of acts) {
      const bt = h(`<button class="btn ${label ? '' : 'ghost'}">${ic(icn, 'sm')}${esc(label)}</button>`);
      bt.onclick = (e) => { e.stopPropagation(); fn(); };
      bar.appendChild(bt);
    }
    bar.onpointerdown = (e) => e.stopPropagation();
    V.stage.appendChild(bar);
    const sr = V.stage.getBoundingClientRect(), bw = bar.offsetWidth, bh = bar.offsetHeight;
    let left = Math.min(Math.max(8, (a.x + b.x) / 2 - bw / 2), sr.width - bw - 8);
    let top = b.y + 10; if (top + bh > sr.height - 8) top = Math.max(8, a.y - bh - 28);
    bar.style.left = left + 'px'; bar.style.top = top + 'px';
  },

  // ---------- 저장 ----------
  async save() {
    this.commitText();
    if (this.layer) this.applyLayer();
    if (this.adj) this.adjustApply();
    const c = V.cur || {};
    return P.saveDialog({ canvas: this.cv, name: c.name ? stem(c.name) : nowName('그림'), src: c.doc ? '' : c.path, overwrite: c.doc ? '' : c.path, ops: this.ops, dpi: this.dpi, fromEdit: true });
  },
  // 저장한 뒤
  async afterSave(path, sameFile) {
    this.dirty = false;
    this.exit(false);
    if (sameFile) {
      V.cache.clear();
      const it = V.curItem();
      try { const d = await API.get('/api/folder?path=' + encodeURIComponent(path)); const ni = (d.items || []).find(x => x.path === path); if (it && ni) { it.mtime = ni.mtime; it.size = ni.size; } } catch { }
      await V.show(V.idx);
      const th = $('#strip').children[V.idx]; if (th && it) th.querySelector('img').src = `/thumb?path=${encodeURIComponent(path)}&t=${it.mtime}`;
    } else go({ path });
  },

  // ---------- 키보드 ----------
  key(e) {
    const k = e.key, c = e.ctrlKey || e.metaKey;
    if (this.textEl) return false;
    if (k === ' ' && !c) { this.panning = true; return true; }
    if (c && (k === 'z' || k === 'Z') && !e.shiftKey) { this.undo(); return true; }
    if (c && (k === 'y' || k === 'Y' || ((k === 'z' || k === 'Z') && e.shiftKey))) { this.redo(); return true; }
    if (c && (k === 's' || k === 'S')) { this.save(); return true; }
    if (c && (k === 'c' || k === 'C') && !e.shiftKey) { this.copy(); return true; }
    if (c && (k === 'a' || k === 'A')) { this.setTool('select'); this.sel = { x: 0, y: 0, w: this.cv.width, h: this.cv.height }; this.drawOverlay(); return true; }
    if (c && e.shiftKey && (k === 'v' || k === 'V')) { this.pasteAsLayer = true; return false; } // 붙여넣기 이벤트에서 처리
    if (c) return false;
    if (k === 'Enter') { if (this.layer) { this.applyLayer(); this.setTool('select'); } else if (this.sel) this.crop(); return true; }
    if (k === 'Escape') {
      if (this.layer) { this.layer = null; this.setTool('select'); }
      else if (this.sel) { this.sel = null; this.drawOverlay(); }
      else if (this.adj) { this.adjustCancel(); P.close(); }
      else this.leave();
      return true;
    }
    if (k === 'Delete' && this.sel) { this.snapshot(); this.ctx.clearRect(this.sel.x, this.sel.y, this.sel.w, this.sel.h); this.show(this.cv, true); return true; }
    const tk = { v: 'select', p: 'pen', a: 'arrow', t: 'text', c: null, l: 'line', o: 'ellipse', b: 'rect', m: 'mosaic', h: 'marker' }[k.toLowerCase()];
    if (k.toLowerCase() === 'c') { this.crop(); return true; }
    if (tk) { this.setTool(tk); return true; }
    if (k === 'r') { this.rotate(90); return true; }
    if (k === 'R') { this.rotate(-90); return true; }
    if (k === 'ArrowLeft' || k === 'ArrowRight') return true; // 편집 중에는 넘기지 않음
    return false;
  },
  contextMenu(x, y) {
    popMenu(x, y, [
      { icon: 'copy', label: this.sel ? '선택한 부분 복사' : '그림 복사', k: 'Ctrl+C', fn: () => this.copy() },
      { icon: 'paste', label: '그림 위에 붙여넣기', k: 'Ctrl+Shift+V', fn: () => { this.pasteAsLayer = true; pasteFromClipboardAPI(true); } },
      { icon: 'crop', label: '선택한 부분으로 자르기', k: 'Enter', dis: !this.sel, fn: () => this.crop() },
      { icon: 'save', label: '선택한 부분만 저장…', dis: !this.sel, fn: () => P.saveDialog({ canvas: this.regionCanvas(this.sel), name: stem(V.cur.name || '그림') + '_부분', src: V.cur.path, region: true }) },
      { icon: 'select', label: '모두 선택', k: 'Ctrl+A', fn: () => { this.setTool('select'); this.sel = { x: 0, y: 0, w: this.cv.width, h: this.cv.height }; this.drawOverlay(); } },
      '-',
      { icon: 'undo', label: '되돌리기', k: 'Ctrl+Z', dis: !this.hist.length, fn: () => this.undo() },
      { icon: 'redo', label: '다시 하기', k: 'Ctrl+Y', dis: !this.fut.length, fn: () => this.redo() },
      '-',
      { icon: 'save', label: '저장…', k: 'Ctrl+S', fn: () => this.save() },
      { icon: 'close', label: '편집 끝내기', k: 'Esc', fn: () => this.leave() },
    ]);
  },
};

// 모자이크: 칸마다 평균 색으로
function mosaicRect(ctx, x, y, w, h, b) {
  const id = ctx.getImageData(x, y, w, h), d = id.data;
  for (let by = 0; by < h; by += b) for (let bx = 0; bx < w; bx += b) {
    let r = 0, g = 0, bl = 0, a = 0, n = 0;
    const ye = Math.min(h, by + b), xe = Math.min(w, bx + b);
    for (let yy = by; yy < ye; yy++) for (let xx = bx; xx < xe; xx++) { const i = (yy * w + xx) * 4; r += d[i]; g += d[i + 1]; bl += d[i + 2]; a += d[i + 3]; n++; }
    r /= n; g /= n; bl /= n; a /= n;
    for (let yy = by; yy < ye; yy++) for (let xx = bx; xx < xe; xx++) { const i = (yy * w + xx) * 4; d[i] = r; d[i + 1] = g; d[i + 2] = bl; d[i + 3] = a; }
  }
  ctx.putImageData(id, x, y);
}

// 보정: 밝기 b·대비 c·채도 s·색온도 w (-100~100), 흑백, 세피아, 레벨(lo~hi), 선명하게(0~100)
function adjustPixels(id, a, scale) {
  const d = id.data;
  const lut = new Uint8ClampedArray(256);
  const cf = a.c >= 0 ? 1 + a.c / 100 * 1.5 : 1 + a.c / 100;
  const lo = a.lo || 0, hi = a.hi === undefined ? 255 : a.hi;
  for (let v = 0; v < 256; v++) {
    let x = (v - lo) / Math.max(1, hi - lo);
    x = (x - 0.5) * cf + 0.5 + a.b / 100 * 0.45;
    lut[v] = Math.round(x * 255);
  }
  const sat = 1 + a.s / 100, warm = a.w / 100 * 28;
  for (let i = 0; i < d.length; i += 4) {
    let r = lut[d[i]], g = lut[d[i + 1]], b = lut[d[i + 2]];
    if (sat !== 1) { const gr = 0.299 * r + 0.587 * g + 0.114 * b; r = gr + (r - gr) * sat; g = gr + (g - gr) * sat; b = gr + (b - gr) * sat; }
    if (warm) { r += warm; b -= warm; g += warm * 0.15; }
    if (a.gray) { const gr = 0.299 * r + 0.587 * g + 0.114 * b; r = g = b = gr; }
    if (a.sepia) { const r0 = r, g0 = g, b0 = b; r = r0 * .393 + g0 * .769 + b0 * .189; g = r0 * .349 + g0 * .686 + b0 * .168; b = r0 * .272 + g0 * .534 + b0 * .131; }
    d[i] = r; d[i + 1] = g; d[i + 2] = b;
  }
  if (a.sharp > 0) sharpen(id, a.sharp / 100 * 1.6, scale);
}
// 선명하게(언샤프 마스크, 3×3)
function sharpen(id, amt, scale) {
  const w = id.width, h = id.height, d = id.data, src = new Uint8ClampedArray(d);
  amt = amt * Math.max(0.5, Math.min(1, scale * 1.2));
  for (let y = 1; y < h - 1; y++) {
    for (let x = 1; x < w - 1; x++) {
      const i = (y * w + x) * 4;
      for (let c = 0; c < 3; c++) {
        const k = i + c;
        const blur = (src[k - 4] + src[k + 4] + src[k - w * 4] + src[k + w * 4] + src[k - w * 4 - 4] + src[k - w * 4 + 4] + src[k + w * 4 - 4] + src[k + w * 4 + 4] + src[k]) / 9;
        d[k] = src[k] + (src[k] - blur) * amt;
      }
    }
  }
}
