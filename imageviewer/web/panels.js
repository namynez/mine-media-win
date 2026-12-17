'use strict';
// 옆 패널(사진 정보·보정), 저장 창, 여러 장 변환 창, 설정 창

const FORMATS = [['jpg', 'JPG'], ['png', 'PNG'], ['webp', 'WebP'], ['avif', 'AVIF'], ['bmp', 'BMP'], ['gif', 'GIF'], ['tiff', 'TIFF'], ['ico', '아이콘(ICO)']];
const FMT_EXT = { jpg: 'jpg', png: 'png', webp: 'webp', avif: 'avif', bmp: 'bmp', gif: 'gif', tiff: 'tif', ico: 'ico' };
const fmtOf = (ext) => ({ jpg: 'jpg', jpeg: 'jpg', jpe: 'jpg', jfif: 'jpg', png: 'png', webp: 'webp', avif: 'avif', bmp: 'bmp', dib: 'bmp', gif: 'gif', tif: 'tiff', tiff: 'tiff', ico: 'ico' }[ext] || '');
const join = (dir, name) => dir.replace(/[\\/]+$/, '') + (dir.includes('/') && !dir.includes('\\') ? '/' : '\\') + name;

const P = {
  sideOpen: null,
  init() { },
  toggle(kind) { if (this.sideOpen === kind) this.close(); else this.open(kind); },
  async open(kind) {
    if (kind === 'adjust') { if (!(await Ed.begin())) return; }
    if (this.sideOpen === 'adjust' && kind !== 'adjust') Ed.adjustCancel();
    this.sideOpen = kind;
    $('#side').hidden = false;
    $('#bInfo').classList.toggle('on', kind === 'info');
    if (kind === 'info') this.info(); else if (kind === 'adjust') this.adjust();
    setTimeout(() => V.fitted && V.fit(), 30);
  },
  close() {
    if (this.sideOpen === 'adjust') Ed.adjustCancel();
    this.sideOpen = null; $('#side').hidden = true; $('#side').innerHTML = '';
    $('#bInfo').classList.remove('on');
    setTimeout(() => V.fitted && V.fit(), 30);
  },

  // ---------- 사진 정보 ----------
  async info() {
    const s = $('#side'), c = V.cur;
    if (!c) { s.innerHTML = `<h3>${ic('info')}사진 정보<button class="ib x">${ic('close', 'sm')}</button></h3><p class="note">열린 사진이 없습니다.</p>`; s.querySelector('.x').onclick = () => this.close(); return; }
    let d = {};
    if (c.path && !c.doc) { try { d = await API.get('/api/info?path=' + encodeURIComponent(c.path)); } catch { } }
    if (V.cur !== c || this.sideOpen !== 'info') return;
    const ex = d.exif || { rows: [] };
    const mp = c.w && c.h ? ` (${(c.w * c.h / 1e6).toFixed(1)}MP)` : '';
    const rows = [
      ['이름', esc(c.name || '')], c.path && !c.doc ? ['폴더', `<a href="#" class="rv">${esc(dirName(c.path))}</a>`] : null,
      ['크기', c.w ? `${c.w} × ${c.h}${mp}` : '-'], ['파일 크기', c.size ? fmtSize(c.size) : '-'],
      ['형식', esc((c.ext || '').toUpperCase())], d.dpi ? ['해상도', d.dpi + ' DPI'] : null,
      d.mtime ? ['수정한 날짜', fmtDate(d.mtime)] : null,
    ].filter(Boolean);
    s.innerHTML = `<h3>${ic('info')}사진 정보<button class="ib x" title="닫기 (I)">${ic('close', 'sm')}</button></h3>
      <div class="kv">${rows.map(([k, v]) => `<div class="k">${k}</div><div class="v">${v}</div>`).join('')}</div>
      <h4>밝기 분포</h4><canvas class="histo" width="288" height="70" style="width:100%;height:70px;background:var(--surface2);border-radius:8px"></canvas>
      ${ex.rows.length ? `<h4>촬영 정보</h4><div class="kv">${ex.rows.map(r => `<div class="k">${esc(r.label)}</div><div class="v">${esc(r.value)}</div>`).join('')}</div>` : (c.doc ? '' : '<h4>촬영 정보</h4><p class="note">이 파일에는 촬영 정보(EXIF)가 없습니다.</p>')}
      ${ex.lat || ex.lon ? `<div style="margin-top:8px"><button class="btn sm map">${ic('pin2', 'sm')}지도에서 보기</button></div>` : ''}
      ${d.canStrip && ex.rows.length ? `<div class="sep"></div><div class="col">
        ${ex.hasGps ? `<button class="btn sm nogps">${ic('pin2', 'sm')}위치 정보만 지우기</button>` : ''}
        <button class="btn sm none">${ic('trash', 'sm')}사진 정보 모두 지우기</button>
        <p class="note">화질은 그대로 두고 정보만 지웁니다(원본 파일이 바뀝니다). 사진이 눕지 않도록 방향 정보는 남깁니다.</p></div>` : ''}
      ${d.lossless ? '<p class="note" style="margin-top:12px">JPG는 위쪽 회전 단추로 돌리면 화질 손실 없이 바로 저장됩니다.</p>' : ''}`;
    s.querySelector('.x').onclick = () => this.close();
    const rv = s.querySelector('.rv'); if (rv) rv.onclick = (e) => { e.preventDefault(); API.post('/api/file/op', { Op: 'reveal', Path: c.path }); };
    const mp2 = s.querySelector('.map'); if (mp2) mp2.onclick = () => fetch('/api/openurl?u=' + encodeURIComponent(`https://www.google.com/maps?q=${ex.lat},${ex.lon}`));
    const strip = async (mode) => {
      const msg = mode === 'nogps' ? '사진에 적힌 촬영 위치(GPS)를 지웁니다.' : '카메라·날짜·위치 등 사진에 적힌 정보를 모두 지웁니다.';
      if (!(await confirmBox(mode === 'nogps' ? '위치 정보를 지울까요?' : '사진 정보를 모두 지울까요?', msg + '\n원본 파일이 바뀌며 되돌릴 수 없습니다.', '지우기', { danger: true }))) return;
      try { const r = await API.post('/api/strip', { Path: c.path, Mode: mode }); toast(`정보를 지웠습니다 (${fmtSize(Math.max(0, r.removed))} 줄어듦)`); const it = V.curItem(); if (it) { it.size = r.size; c.size = r.size; } updateTitle(); this.info(); }
      catch (e) { toast(e.message, { err: true }); }
    };
    const ng = s.querySelector('.nogps'); if (ng) ng.onclick = () => strip('nogps');
    const nn = s.querySelector('.none'); if (nn) nn.onclick = () => strip('none');
    this.histogram(s.querySelector('.histo'));
  },
  histogram(cv) {
    if (!V.el || !cv) return;
    try {
      const t = document.createElement('canvas'), sc = Math.min(1, 400 / Math.max(V.natW, V.natH));
      t.width = Math.max(1, Math.round(V.natW * sc)); t.height = Math.max(1, Math.round(V.natH * sc));
      const x = t.getContext('2d'); x.drawImage(V.el, 0, 0, t.width, t.height);
      const d = x.getImageData(0, 0, t.width, t.height).data;
      const H = [new Array(256).fill(0), new Array(256).fill(0), new Array(256).fill(0)];
      for (let i = 0; i < d.length; i += 4) { H[0][d[i]]++; H[1][d[i + 1]]++; H[2][d[i + 2]]++; }
      const mx = Math.max(...H.flat().slice(2, -2)) || 1;
      const g = cv.getContext('2d'); g.clearRect(0, 0, cv.width, cv.height); g.globalCompositeOperation = 'lighter';
      ['rgba(255,70,70,.7)', 'rgba(70,220,90,.7)', 'rgba(80,140,255,.8)'].forEach((col, ch) => {
        g.fillStyle = col; g.beginPath(); g.moveTo(0, cv.height);
        for (let v = 0; v < 256; v++) g.lineTo(v * cv.width / 255, cv.height - Math.min(1, H[ch][v] / mx) * (cv.height - 4));
        g.lineTo(cv.width, cv.height); g.fill();
      });
    } catch { }
  },

  // ---------- 보정 ----------
  adjust() {
    Ed.adjustStart();
    const s = $('#side'), a = Ed.adj;
    const sl = (k, l) => `<div class="row"><label>${l}</label><input type="range" min="-100" max="100" value="0" data-k="${k}"><span class="num" data-n="${k}">0</span></div>`;
    s.innerHTML = `<h3>${ic('tune')}보정<button class="ib x" title="닫기">${ic('close', 'sm')}</button></h3>
      <button class="btn sm auto" style="width:100%;justify-content:center">${ic('auto', 'sm')}자동 보정</button>
      ${sl('b', '밝기')}${sl('c', '대비')}${sl('s', '채도')}${sl('w', '색온도 (차갑게↔따뜻하게)')}
      <div class="row"><label>선명하게</label><input type="range" min="0" max="100" value="0" data-k="sharp"><span class="num" data-n="sharp">0</span></div>
      <label class="chk"><input type="checkbox" data-t="gray">흑백</label><label class="chk"><input type="checkbox" data-t="sepia">세피아(옛날 사진)</label>
      <div class="sep"></div>
      <div style="display:flex;gap:8px"><button class="btn sm rs">초기화</button><span style="flex:1"></span><button class="btn sm cancel">취소</button><button class="btn sm pri ok">적용</button></div>
      <p class="note" style="margin-top:12px">미리 보기는 작게 계산해 보여 줍니다. [적용]을 누르면 원래 크기로 적용됩니다.</p>`;
    let t = 0;
    const redraw = () => { cancelAnimationFrame(t); t = requestAnimationFrame(() => Ed.adjustPreview()); };
    const sync = () => { $$('[data-k]', s).forEach(i => { i.value = Ed.adj[i.dataset.k]; s.querySelector(`[data-n="${i.dataset.k}"]`).textContent = Ed.adj[i.dataset.k]; }); $$('[data-t]', s).forEach(i => i.checked = !!Ed.adj[i.dataset.t]); };
    $$('[data-k]', s).forEach(i => i.oninput = () => { Ed.adj[i.dataset.k] = +i.value; s.querySelector(`[data-n="${i.dataset.k}"]`).textContent = i.value; redraw(); });
    $$('[data-k]', s).forEach(i => i.ondblclick = () => { Ed.adj[i.dataset.k] = 0; sync(); redraw(); });
    $$('[data-t]', s).forEach(i => i.onchange = () => { Ed.adj[i.dataset.t] = i.checked; redraw(); });
    s.querySelector('.auto').onclick = () => { Ed.adjustAuto(); sync(); redraw(); };
    s.querySelector('.rs').onclick = () => { Object.assign(Ed.adj, { b: 0, c: 0, s: 0, w: 0, sharp: 0, gray: false, sepia: false, lo: 0, hi: 255 }); sync(); redraw(); };
    s.querySelector('.cancel').onclick = s.querySelector('.x').onclick = () => this.close();
    s.querySelector('.ok').onclick = () => { Ed.adjustApply(); this.sideOpen = null; $('#side').hidden = true; setTimeout(() => V.fitted && V.fit(), 30); };
  },

  // ---------- 저장 ----------
  async saveAs() {
    if (Ed.active) return Ed.save();
    if (!V.el) return;
    const c = V.cur;
    const cv = await canvasFromCurrent();
    return this.saveDialog({ canvas: cv, name: c.name ? stem(c.name) : nowName('그림'), src: c.doc ? '' : c.path, overwrite: '', plain: !c.doc });
  },
  // o: {canvas, name, src(원본 경로), overwrite(덮어쓸 수 있는 경로), ops(손실 없는 회전 기록), dpi, fromEdit, region}
  saveDialog(o) {
    return new Promise(async (resolve) => {
      let drives = {}; try { drives = await API.get('/api/drives'); } catch { }
      const srcExt = o.src ? extOf(o.src) : '';
      let fmt = fmtOf(srcExt) || (V.cur && V.cur.doc ? 'png' : 'jpg');
      if (o.region && !fmtOf(srcExt)) fmt = 'png';
      let dir = o.src ? dirName(o.src) : (V.dir || drives.pictures || '');
      let name = o.name + (o.fromEdit && o.overwrite ? '_편집' : '');
      let q = fmt === 'webp' ? (S.webpQuality || 85) : fmt === 'avif' ? 70 : (S.jpegQuality || 90);
      let dpi = o.dpi || 0; if (!dpi && o.src) { try { dpi = (await API.get('/api/info?path=' + encodeURIComponent(o.src))).dpi || 0; } catch { } }
      let exif = S.keepExif || 'keep';
      const lossless = o.ops && o.ops.length && /^(jpg|jpeg|jpe|jfif)$/.test(srcExt) && o.overwrite;
      const d = openModal(`<div class="dlg"><div class="dh"><h2>${o.region ? '선택한 부분 저장' : o.fromEdit ? '저장' : '다른 이름으로 저장'}</h2></div><div class="db">
        <div class="field"><span>저장 형식</span><div class="seg fmt">${FORMATS.map(([k, l]) => `<button data-f="${k}">${l}</button>`).join('')}</div><div class="note fnote"></div></div>
        <div class="field qf"><span>품질 <b class="qv"></b></span><input type="range" class="q" min="10" max="100"></div>
        <div style="display:flex;gap:12px">
          <div class="field" style="flex:1"><span>해상도(DPI)</span><input type="number" class="dpi" min="0" max="2400" placeholder="그대로" value="${dpi || ''}"></div>
          <div class="field ef" style="flex:1.4"><span>사진 정보(촬영 날짜·카메라·위치)</span><select class="ex"><option value="keep">그대로 남기기</option><option value="nogps">위치만 빼기</option><option value="none">모두 빼기</option></select></div></div>
        <div class="field"><span>파일 이름</span><div class="in"><input type="text" class="nm" value="${esc(name)}"><span class="ext"></span></div></div>
        <div class="field"><span>저장할 폴더</span><div class="in"><input type="text" class="dir" value="${esc(dir)}"><button class="btn sm pick">${ic('folder', 'sm')}바꾸기</button></div></div>
        <div class="note est">크기: ${o.canvas.width} × ${o.canvas.height}</div>
        ${lossless ? '<p class="note" style="color:var(--ok)">회전·뒤집기만 했으므로 [원본에 덮어쓰기]는 화질 손실 없이 저장됩니다.</p>' : ''}
      </div><div class="df"><span class="l"></span><button class="btn cancel">취소</button>${o.overwrite ? '<button class="btn ow">원본에 덮어쓰기</button>' : ''}<button class="btn pri ok">새 파일로 저장</button></div></div>`, { onClose: (v) => resolve(!!v) });
      const qi = d.querySelector('.q'), di = d.querySelector('.dpi'), ei = d.querySelector('.ex'), ni = d.querySelector('.nm'), dri = d.querySelector('.dir');
      ei.value = exif;
      let estT = 0;
      const upd = () => {
        $$('.fmt button', d).forEach(b => b.classList.toggle('on', b.dataset.f === fmt));
        d.querySelector('.qf').style.display = ['jpg', 'webp', 'avif'].includes(fmt) ? '' : 'none';
        qi.value = q; d.querySelector('.qv').textContent = q;
        d.querySelector('.ef').style.visibility = (fmt === 'jpg' || fmt === 'png') && o.src ? 'visible' : 'hidden';
        d.querySelector('.ext').textContent = '.' + FMT_EXT[fmt];
        d.querySelector('.fnote').textContent = { jpg: '사진에 알맞음. 파일이 작음 (투명한 곳은 흰색이 됨)', png: '화질 손실 없음. 캡처·그림·투명 배경에 알맞음', webp: '같은 화질에 JPG보다 작음', avif: '가장 작게 저장 (변환 도구 필요, 조금 오래 걸림)', bmp: '압축하지 않은 옛 형식 (파일이 큼)', gif: '256색 (단순한 그림용)', tiff: '인쇄·보관용, 화질 손실 없음', ico: 'Windows 아이콘 (16~256px 여러 크기를 함께 담음)' }[fmt];
        const ow = d.querySelector('.ow'); if (ow) ow.disabled = fmtOf(srcExt) !== fmt;
        clearTimeout(estT); estT = setTimeout(estimate, 350);
      };
      const estimate = async () => {
        const el = d.querySelector('.est'); const base = `크기: ${o.canvas.width} × ${o.canvas.height}`;
        if (!['jpg', 'webp'].includes(fmt) && !(fmt === 'png' && o.canvas.width * o.canvas.height < 9e6)) { el.textContent = base; return; }
        el.textContent = base + ' · 예상 용량 계산 중…';
        try { const b = await encodeCanvas(o.canvas, fmt, q); el.textContent = base + ' · 예상 용량 약 ' + fmtSize(b.size); } catch { el.textContent = base; }
      };
      $$('.fmt button', d).forEach(b => b.onclick = () => { fmt = b.dataset.f; q = fmt === 'webp' ? (S.webpQuality || 85) : fmt === 'avif' ? 70 : (S.jpegQuality || 90); upd(); });
      qi.oninput = () => { q = +qi.value; d.querySelector('.qv').textContent = q; clearTimeout(estT); estT = setTimeout(estimate, 350); };
      d.querySelector('.pick').onclick = async () => {
        const r = await API.get(`/api/pick?kind=save&ext=${fmt}&initial=${encodeURIComponent(join(dri.value, ni.value + '.' + FMT_EXT[fmt]))}`);
        if (r.ok) { dri.value = dirName(r.path); const f2 = fmtOf(extOf(r.path)); if (f2) fmt = f2; ni.value = stem(r.path); upd(); }
      };
      d.querySelector('.cancel').onclick = () => closeModal(false);
      const doSave = async (target, overwrite) => {
        const btns = $$('.df .btn', d); btns.forEach(b => b.disabled = true);
        d.querySelector('.l').textContent = '저장하는 중…';
        try {
          if (overwrite && lossless && fmt === 'jpg') {
            for (const op of o.ops) await API.post('/api/rotate-lossless', { Path: target, Rot: op.rot || 0, Flip: op.flip || '' });
            closeModal(true); toast('화질 손실 없이 저장했습니다'); Ed.afterSave(target, true); return;
          }
          const blob = await encodeCanvas(o.canvas, fmt, q);
          const params = new URLSearchParams({ path: target, fmt, q, dpi: +di.value || 0, exif: ei.value, src: o.src || '', overwrite: overwrite ? '1' : '0' });
          let r = await fetch('/api/save?' + params, { method: 'POST', body: blob });
          if (r.status === 409) {
            if (!(await confirmBox('같은 이름의 파일이 있습니다', baseName(target) + '\n바꿔서 저장할까요?', '바꾸기', { danger: true }))) { btns.forEach(b => b.disabled = false); d.querySelector('.l').textContent = ''; return; }
            params.set('overwrite', '1'); r = await fetch('/api/save?' + params, { method: 'POST', body: blob });
          }
          const j = await r.json(); if (!r.ok) throw new Error(j.error || '저장하지 못했습니다');
          saveSettings({ keepExif: ei.value, ...(fmt === 'jpg' ? { jpegQuality: q } : fmt === 'webp' ? { webpQuality: q } : {}) });
          if (modalOpen()) closeModal(true);
          toast(`저장했습니다: ${baseName(j.path)} (${fmtSize(j.size)})`, { action: '폴더 열기', onAction: () => API.post('/api/file/op', { Op: 'reveal', Path: j.path }) });
          if (o.fromEdit) Ed.afterSave(j.path, overwrite && j.path === o.overwrite);
          else if (V.dir && dirName(j.path).toLowerCase() === V.dir.toLowerCase() && !V.listId && V.cur) { const p = V.cur.path; if (p && !V.cur.doc) { await V.loadList({ path: p }); V.idx = Math.max(0, V.items.findIndex(x => x.path === p)); Strip.mark(); updateTitle(); } }
          else if (V.cur && V.cur.doc) go({ path: j.path });
        } catch (e) { btns.forEach(b => b.disabled = false); d.querySelector('.l').textContent = ''; toast(e.message, { err: true }); }
      };
      d.querySelector('.ok').onclick = () => {
        const nm = ni.value.trim(); if (!nm || /[\\/:*?"<>|]/.test(nm)) { toast('파일 이름에 \\ / : * ? " < > | 는 쓸 수 없습니다', { err: true }); return; }
        if (!dri.value.trim()) { toast('저장할 폴더를 정하세요', { err: true }); return; }
        doSave(join(dri.value.trim(), nm + '.' + FMT_EXT[fmt]), false);
      };
      const ow = d.querySelector('.ow'); if (ow) ow.onclick = async () => {
        if (!lossless && !(await confirmBox('원본에 덮어쓸까요?', baseName(o.overwrite) + '\n원본이 편집한 그림으로 바뀌며 되돌릴 수 없습니다.', '덮어쓰기', { danger: true }))) return;
        doSave(o.overwrite, true);
      };
      upd();
    });
  },

  // ---------- 여러 장 한꺼번에 ----------
  batch(paths) {
    let files = paths ? [...paths] : (V.sel.size ? selectedItems().map(x => x.path) : V.items.map(x => x.path));
    const checked = new Set(files);
    if (!paths && !V.sel.size) V.items.forEach(x => checked.add(x.path));
    const all = paths ? [...paths] : V.items.map(x => x.path);
    let st = { format: 'jpg', quality: S.jpegQuality || 90, resize: 'none', value: 1920, noEnlarge: true, dpi: '', exif: S.keepExif || 'keep', outMode: 'sub', outDir: '', suffix: '', conflict: 'rename' };
    const d = openModal(`<div class="dlg wide"><div class="dh"><h2>여러 장 한꺼번에 변환</h2></div><div class="db">
      <div class="field"><span>변환할 사진 <b class="cnt"></b> <button class="btn sm ghost sa">모두</button><button class="btn sm ghost sn">하나도 안 고름</button><button class="btn sm ghost add">${ic('open', 'sm')}사진 더하기…</button></span><div class="flist"></div></div>
      <div class="field"><span>저장 형식</span><div class="seg fmt"><button data-f="same">원래 형식</button>${FORMATS.map(([k, l]) => `<button data-f="${k}">${l}</button>`).join('')}</div></div>
      <div class="field qf"><span>품질 <b class="qv"></b></span><input type="range" class="q" min="10" max="100"></div>
      <div class="field"><span>크기</span><div class="in"><div class="seg rz"><button data-r="none">그대로</button><button data-r="long">긴 쪽</button><button data-r="width">너비</button><button data-r="height">높이</button><button data-r="percent">퍼센트</button></div>
        <input type="number" class="rv" min="1" style="max-width:100px"><span class="ru note"></span></div>
        <label class="chk ne"><input type="checkbox" class="noe">작은 사진은 키우지 않기</label></div>
      <div style="display:flex;gap:12px"><div class="field" style="flex:1"><span>해상도(DPI)</span><input type="number" class="dpi" placeholder="그대로"></div>
        <div class="field" style="flex:1.4"><span>사진 정보</span><select class="ex"><option value="keep">그대로 남기기</option><option value="nogps">위치만 빼기</option><option value="none">모두 빼기</option></select></div></div>
      <div class="field"><span>저장할 곳</span><div class="in"><div class="seg om"><button data-o="sub">'변환됨' 폴더에</button><button data-o="same">같은 폴더에</button><button data-o="folder">다른 폴더…</button></div><span class="odir note"></span></div></div>
      <div style="display:flex;gap:12px"><div class="field" style="flex:1"><span>이름 뒤에 붙일 말 (예: _작게)</span><input type="text" class="sf" placeholder="없음"></div>
        <div class="field" style="flex:1.4"><span>같은 이름의 파일이 있으면</span><div class="seg cf"><button data-c="rename">번호 붙이기</button><button data-c="overwrite">덮어쓰기</button><button data-c="skip">건너뛰기</button></div></div></div>
      <div class="run" hidden><div class="prog"><i></i></div><div class="note rs" style="margin-top:6px"></div></div>
    </div><div class="df"><span class="l"></span><button class="btn cancel">닫기</button><button class="btn pri go">${ic('batch', 'sm')}변환 시작</button></div></div>`);
    const fl = d.querySelector('.flist');
    const drawList = () => {
      fl.innerHTML = all.map((p, i) => `<label><input type="checkbox" data-i="${i}"${checked.has(p) ? ' checked' : ''}><span>${esc(baseName(p))}</span><small>${esc(extOf(p).toUpperCase())}</small></label>`).join('');
      $$('input', fl).forEach(c => c.onchange = () => { const p = all[+c.dataset.i]; c.checked ? checked.add(p) : checked.delete(p); cnt(); });
      cnt();
    };
    const cnt = () => d.querySelector('.cnt').textContent = `(${checked.size} / ${all.length}장)`;
    d.querySelector('.sa').onclick = () => { all.forEach(p => checked.add(p)); drawList(); };
    d.querySelector('.sn').onclick = () => { checked.clear(); drawList(); };
    d.querySelector('.add').onclick = async () => { const r = await API.get('/api/pick?initial=' + encodeURIComponent(V.dir || '')); for (const p of r.paths || []) { if (!all.includes(p)) all.push(p); checked.add(p); } drawList(); };
    const upd = () => {
      $$('.fmt button', d).forEach(b => b.classList.toggle('on', b.dataset.f === st.format));
      $$('.rz button', d).forEach(b => b.classList.toggle('on', b.dataset.r === st.resize));
      $$('.om button', d).forEach(b => b.classList.toggle('on', b.dataset.o === st.outMode));
      $$('.cf button', d).forEach(b => b.classList.toggle('on', b.dataset.c === st.conflict));
      d.querySelector('.qf').style.display = ['jpg', 'webp', 'avif', 'same'].includes(st.format) ? '' : 'none';
      d.querySelector('.q').value = st.quality; d.querySelector('.qv').textContent = st.quality;
      const rv = d.querySelector('.rv'); rv.style.display = st.resize === 'none' ? 'none' : ''; rv.value = st.value;
      d.querySelector('.ru').textContent = st.resize === 'percent' ? '%' : st.resize === 'none' ? '' : '픽셀';
      d.querySelector('.ne').style.display = st.resize === 'none' ? 'none' : '';
      d.querySelector('.noe').checked = st.noEnlarge;
      d.querySelector('.odir').textContent = st.outMode === 'folder' ? st.outDir : st.outMode === 'sub' ? '각 사진 폴더 안에 \'변환됨\' 폴더를 만들어 저장' : '';
    };
    $$('.fmt button', d).forEach(b => b.onclick = () => { st.format = b.dataset.f; if (b.dataset.f === 'webp') st.quality = S.webpQuality || 85; upd(); });
    $$('.rz button', d).forEach(b => b.onclick = () => { st.resize = b.dataset.r; if (st.resize === 'percent' && st.value > 400) st.value = 50; if (st.resize !== 'percent' && st.value < 50) st.value = 1920; upd(); });
    $$('.om button', d).forEach(b => b.onclick = async () => {
      if (b.dataset.o === 'folder') { const r = await API.get('/api/pick?kind=folder&title=' + encodeURIComponent('저장할 폴더') + '&initial=' + encodeURIComponent(V.dir || '')); if (!r.ok) return; st.outDir = r.path; }
      st.outMode = b.dataset.o; upd();
    });
    $$('.cf button', d).forEach(b => b.onclick = () => { st.conflict = b.dataset.c; upd(); });
    d.querySelector('.q').oninput = (e) => { st.quality = +e.target.value; d.querySelector('.qv').textContent = st.quality; };
    d.querySelector('.rv').oninput = (e) => st.value = +e.target.value;
    d.querySelector('.noe').onchange = (e) => st.noEnlarge = e.target.checked;
    d.querySelector('.ex').value = st.exif;
    d.querySelector('.cancel').onclick = () => { if (job) fetch('/api/batch?cancel=1&id=' + job); closeModal(); };
    let job = null;
    d.querySelector('.go').onclick = async () => {
      const fs = all.filter(p => checked.has(p));
      if (!fs.length) return toast('변환할 사진을 고르세요', { err: true });
      if (st.format === 'same' && st.resize === 'none' && !d.querySelector('.dpi').value && d.querySelector('.ex').value === 'keep') return toast('바꿀 내용(형식·크기·해상도·정보)을 하나 이상 정하세요', { err: true });
      const req = { files: fs, format: st.format, quality: st.quality, resize: st.resize, value: st.value, noEnlarge: st.noEnlarge, dpi: +d.querySelector('.dpi').value || 0,
        exif: d.querySelector('.ex').value, outMode: st.outMode, outDir: st.outDir, suffix: d.querySelector('.sf').value.trim(), conflict: st.conflict };
      if (st.outMode === 'same' && !req.suffix && (st.format === 'same' || fs.every(p => fmtOf(extOf(p)) === st.format)) && st.conflict === 'overwrite') {
        if (!(await confirmBox('원본을 덮어씁니다', '같은 폴더·같은 이름·같은 형식으로 저장하면 원본이 바뀝니다. 계속할까요?', '계속', { danger: true }))) return;
      }
      try { job = (await API.post('/api/batch', req)).id; } catch (e) { return toast(e.message, { err: true }); }
      d.querySelector('.go').disabled = true; d.querySelector('.run').hidden = false; d.querySelector('.cancel').textContent = '그만두기';
      for (; ;) {
        await sleep(400);
        let j; try { j = await API.get('/api/batch?id=' + job); } catch { break; }
        d.querySelector('.prog i').style.width = (j.done / j.total * 100) + '%';
        d.querySelector('.rs').textContent = j.running ? `${j.done} / ${j.total} · ${j.current || ''}` : `끝: ${j.outputs.length}장 만들었습니다${j.skipped ? `, ${j.skipped}장 건너뜀` : ''}${j.failed.length ? `, ${j.failed.length}장 실패` : ''}`;
        if (!j.running) {
          job = null;
          d.querySelector('.cancel').textContent = '닫기';
          const go = d.querySelector('.go'); go.disabled = false; go.innerHTML = ic('folder', 'sm') + '폴더 열기';
          go.onclick = () => { if (j.outputs[0]) API.post('/api/file/op', { Op: 'reveal', Path: j.outputs[0] }); };
          if (j.failed.length) d.querySelector('.rs').innerHTML += '<br>' + j.failed.slice(0, 6).map(esc).join('<br>');
          if (V.cur && V.cur.path && !V.listId && j.outputs.some(p => dirName(p).toLowerCase() === V.dir.toLowerCase())) { const p = V.cur.path; V.loadList({ path: p }).then(() => { V.idx = Math.max(0, V.items.findIndex(x => x.path === p)); Strip.mark(); updateTitle(); }); }
          break;
        }
      }
    };
    drawList(); upd();
  },

  // ---------- 설정 ----------
  async settings(sec) {
    let sys = {}; try { sys = await API.get('/api/sys'); } catch { }
    const tog = (k, on) => `<div class="tog${on ?? S[k] ? ' on' : ''}" data-tog="${k}"></div>`;
    const sel = (k, opts) => `<select data-sel="${k}">${opts.map(([v, l]) => `<option value="${v}"${String(S[k]) === String(v) ? ' selected' : ''}>${l}</option>`).join('')}</select>`;
    const row = (t, d2, ctl) => `<div class="setrow"><div class="sl"><b>${t}</b>${d2 ? `<span>${d2}</span>` : ''}</div>${ctl}</div>`;
    const d = openModal(`<div class="dlg wide"><div class="dh"><h2>설정</h2><button class="ib x">${ic('close')}</button></div><div class="db">
      <div class="setsec" data-sec="view"><h3>보기</h3>
        ${row('처음 보여 줄 크기', '사진을 열었을 때', sel('fit', [['fit', '큰 사진만 창에 맞춤'], ['fill', '항상 창에 맞춤 (작은 사진도 키움)'], ['actual', '실제 크기(100%)']]))}
        ${row('마우스 휠', 'Ctrl+휠은 언제나 확대·축소', sel('wheel', [['zoom', '확대·축소'], ['nav', '이전·다음 사진']]))}
        ${row('배경색', '', sel('bg', [['dark', '어둡게'], ['black', '검정'], ['gray', '회색'], ['light', '밝게'], ['checker', '체크무늬']]))}
        ${row('아래 사진 줄(필름스트립)', '단축키 T', tog('filmstrip', S.filmstrip !== false))}
        ${row('크게 확대하면 픽셀을 또렷하게', '꺼 두면 300% 이상에서만 또렷하게', tog('smooth', S.smooth === false))}
        ${row('휴지통으로 보낼 때 묻기', '', tog('confirmDelete', S.confirmDelete !== false))}
      </div>
      <div class="setsec" data-sec="save"><h3>저장</h3>
        ${row('JPG 기본 품질', '높을수록 화질이 좋고 파일이 큼', `<input type="number" min="10" max="100" data-num="jpegQuality" value="${S.jpegQuality || 90}" style="width:80px">`)}
        ${row('WebP 기본 품질', '', `<input type="number" min="10" max="100" data-num="webpQuality" value="${S.webpQuality || 85}" style="width:80px">`)}
        ${row('사진 정보 기본값', '다른 형식으로 저장·변환할 때', sel('keepExif', [['keep', '그대로 남기기'], ['nogps', '위치만 빼기'], ['none', '모두 빼기']]))}
      </div>
      <div class="setsec" data-sec="slide"><h3>슬라이드쇼</h3>
        ${row('넘기는 간격', '', sel('slideInterval', [[2, '2초'], [3, '3초'], [5, '5초'], [8, '8초'], [10, '10초'], [15, '15초'], [30, '30초'], [60, '1분']]))}
        ${row('전환 효과', '', sel('slideEffect', [['none', '없음'], ['fade', '서서히'], ['slide', '밀어내기'], ['zoom', '천천히 확대(켄 번스)']]))}
        ${row('무작위 순서', '', tog('slideShuffle'))}${row('끝나면 처음부터', '', tog('slideRepeat'))}
        ${row('배경 음악', S.slideMusic ? esc(S.slideMusic) : '음악 폴더를 고르면 슬라이드쇼 중에 무작위로 틀어 줍니다', `<div style="display:flex;gap:8px;align-items:center">${tog('slideMusicOn')}<button class="btn sm mus">${ic('music', 'sm')}폴더 고르기</button></div>`)}
      </div>
      <div class="setsec" data-sec="windows"><h3>Windows 연계</h3>
        ${row('Windows 기본 사진 앱', sys.installed ? '사진을 두 번 클릭하면 MineImageViewer로 열리게 합니다. 설정 화면에서 MineImageViewer를 고르세요.' : '설치 프로그램으로 설치하면 기본 앱으로 고를 수 있습니다.', `<button class="btn sm da"${sys.installed ? '' : ' disabled'}>기본 앱 설정 열기</button>`)}
        ${row('탐색기 오른쪽 클릭 메뉴', '사진·폴더를 오른쪽 클릭 › MineImageViewer: 열기 · 슬라이드쇼 · 바탕 화면 배경 · 빠른 변환(JPG/PNG/줄이기). 설치 프로그램이 등록합니다. Windows 11은 [추가 옵션 표시] 안에 있습니다.', '')}
        ${row('알림 영역(트레이)에 늘 띄워 두기', '창을 닫아도 작게 대기해서 다음에 더 빨리 열립니다', tog('resident'))}
        ${row('캡처하면 알림', 'Win+Shift+S 등으로 캡처하면 알림이 뜨고, 누르면 바로 열어 자르기·그리기·저장', tog('captureNotify'))}
        ${row('Windows 시작할 때 함께 실행', '트레이에 조용히 대기 (캡처 알림을 쓸 때 켜 두세요)', tog('runAtLogin'))}
        ${row('바탕 화면 배경 맞춤', '', sel('wallStyle', [['fill', '채우기'], ['fit', '맞춤'], ['stretch', '늘이기'], ['center', '가운데'], ['tile', '바둑판식'], ['span', '여러 모니터에 걸치기']]))}
        ${row('배경 슬라이드쇼 간격', '여러 장을 배경으로 정했을 때', sel('wallInterval', [[1, '1분'], [5, '5분'], [10, '10분'], [30, '30분'], [60, '1시간'], [360, '6시간'], [1440, '하루']]))}
      </div>
      <div class="setsec" data-sec="saver"><h3>화면 보호기</h3>
        ${row('사진 화면 보호기 쓰기', '컴퓨터를 쓰지 않으면 고른 폴더의 사진을 천천히 넘겨 보여 줍니다. 마우스를 움직이면 끝납니다.', `<div class="tog${sys.saverOn ? ' on' : ''}" data-saver="1"></div>`)}
        ${row('기다리는 시간', '', `<select class="swait">${[1, 3, 5, 10, 15, 20, 30, 60].map(m => `<option value="${m}"${(sys.saverMinutes || 10) === m ? ' selected' : ''}>${m}분</option>`).join('')}</select>`)}
        ${row('사진 폴더', S.saverFolder ? esc(S.saverFolder) : '사진 폴더 (하위 폴더 포함)', `<button class="btn sm sfold">${ic('folder', 'sm')}바꾸기</button>`)}
        ${row('넘기는 간격', '', sel('saverInterval', [[5, '5초'], [8, '8초'], [12, '12초'], [20, '20초'], [30, '30초']]))}
        ${row('효과', '', sel('saverEffect', [['zoom', '천천히 확대(켄 번스)'], ['fade', '서서히']]))}
        ${row('시계 표시', '', tog('saverClock'))}
        ${row('미리 보기', '', `<div style="display:flex;gap:8px"><button class="btn sm stest">${ic('play', 'sm')}지금 보기</button><button class="btn sm sset">Windows 설정 열기</button></div>`)}
      </div>
      <div class="setsec" data-sec="about"><h3>정보</h3>
        ${row('MineImageViewer ' + esc(sys.version || ''), '광고 없는 사진 뷰어 · © octopusy · ' + esc(sys.exe || ''), `<button class="btn sm tl">${ic('auto', 'sm')}변환 도구 확인</button>`)}
        ${row('단축키', '←/→ 넘기기 · 휠/+/- 확대 · 0 맞춤 · 1 실제 크기 · F11 전체 화면 · R 회전 · E 편집 · I 정보 · T 사진 줄 · F5 슬라이드쇼 · M 미니 창 · Delete 휴지통 · F2 이름 바꾸기 · Ctrl+C 복사 · Ctrl+V 붙여넣기 · Ctrl+S 저장', '')}
      </div></div></div>`);
    d.querySelector('.x').onclick = () => closeModal();
    $$('[data-tog]', d).forEach(t => t.onclick = async () => {
      const k = t.dataset.tog; let v = !t.classList.contains('on'); t.classList.toggle('on', v);
      const real = k === 'smooth' ? !v : v;
      const p = { [k]: real };
      if (k === 'captureNotify' && v) { p.resident = true; const r = d.querySelector('[data-tog="resident"]'); if (r) r.classList.add('on'); }
      if (k === 'resident' && !v) { p.captureNotify = false; const c = d.querySelector('[data-tog="captureNotify"]'); if (c) c.classList.remove('on'); }
      await saveSettings(p);
      if (k === 'filmstrip') { Strip.render(); setTimeout(() => V.fitted && V.fit(), 30); }
      if (k === 'smooth') V.apply();
    });
    $$('[data-sel]', d).forEach(s => s.onchange = () => {
      const k = s.dataset.sel; const v = /^\d+$/.test(s.value) ? +s.value : s.value;
      saveSettings({ [k]: v });
      if (k === 'bg') $('#stage').className = 'bg-' + v;
      if (k === 'fit') V.fit();
    });
    $$('[data-num]', d).forEach(i => i.onchange = () => saveSettings({ [i.dataset.num]: Math.max(10, Math.min(100, +i.value || 90)) }));
    d.querySelector('.mus').onclick = async () => { const r = await API.get('/api/pick?kind=folder&title=' + encodeURIComponent('배경 음악 폴더') + '&initial=' + encodeURIComponent(S.slideMusic || '')); if (r.ok) { await saveSettings({ slideMusic: r.path, slideMusicOn: true }); closeModal(); P.settings('slide'); } };
    d.querySelector('.da').onclick = () => API.post('/api/sys', { Op: 'defaultApps' });
    const saverTog = d.querySelector('[data-saver]');
    saverTog.onclick = async () => {
      const on = !saverTog.classList.contains('on');
      try { await API.post('/api/sys', { Op: 'saver', On: on, Minutes: +d.querySelector('.swait').value }); saverTog.classList.toggle('on', on); toast(on ? '사진 화면 보호기를 켰습니다' : '화면 보호기를 껐습니다'); }
      catch (e) { toast(e.message, { err: true }); }
    };
    d.querySelector('.swait').onchange = async (e) => { if (saverTog.classList.contains('on')) { try { await API.post('/api/sys', { Op: 'saver', On: true, Minutes: +e.target.value }); } catch (er) { toast(er.message, { err: true }); } } };
    d.querySelector('.sfold').onclick = async () => { const r = await API.get('/api/pick?kind=folder&title=' + encodeURIComponent('화면 보호기 사진 폴더') + '&initial=' + encodeURIComponent(S.saverFolder || '')); if (r.ok) { await saveSettings({ saverFolder: r.path }); closeModal(); P.settings('saver'); } };
    d.querySelector('.stest').onclick = () => { closeModal(); fetch('/api/saver/test'); };
    d.querySelector('.sset').onclick = () => API.post('/api/sys', { Op: 'saverSettings' });
    d.querySelector('.tl').onclick = async () => { const s2 = await API.get('/api/tools'); if (s2.ready) toast('변환 도구(ffmpeg)가 준비되어 있습니다'); else { closeModal(); Tools.fetchAndRetry(); } };
    if (sec) setTimeout(() => { const el = d.querySelector(`[data-sec="${sec}"]`); if (el) el.scrollIntoView({ block: 'start' }); }, 30);
  },
};

// 캔버스 → 원하는 형식의 Blob (브라우저가 못 만드는 형식은 PNG로 보내 서버가 바꿈)
function encodeCanvas(cv, fmt, q) {
  return new Promise((res, rej) => {
    let c = cv, type = 'image/png', qq;
    if (fmt === 'jpg') {
      c = document.createElement('canvas'); c.width = cv.width; c.height = cv.height;
      const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, c.width, c.height); x.drawImage(cv, 0, 0);
      type = 'image/jpeg'; qq = q / 100;
    } else if (fmt === 'webp') { type = 'image/webp'; qq = q / 100; }
    c.toBlob(b => b ? res(b) : rej(new Error('그림을 만들지 못했습니다 (너무 큼)')), type, qq);
  });
}
