// 블루투스 이어폰·자동차(AVRCP)·키보드 미디어 키의 재생/멈춤
// 이어폰이 상태를 잘못 알고 '멈춤'만 계속 보내는 경우: 멈춘 상태에서 '멈춤'이 또 오면 다시 누른 것으로 보고 재생
const mediaRc = { last: '', at: 0 };
function mediaBtn(a, p) {
  const v = p.v, paused = v.paused || v.ended;
  const again = mediaRc.last === 'pause' && Date.now() - mediaRc.at < 30 * 60e3;
  mediaRc.last = a; mediaRc.at = Date.now();
  let m;
  if (a === 'play') { if (paused) { p.play(); m = '재생'; } else m = '재생 (이미 재생 중 → 그대로)'; }
  else if (!paused) { p.pause(); m = '멈춤'; }
  else if (again) { mediaRc.last = 'play'; p.play(); m = '멈춤 (이미 멈춤 → 다시 누른 것으로 보고 재생)'; }
  else m = '멈춤 (이미 멈춤)';
  try { fetch('/api/log', { method: 'POST', body: '미디어 버튼: ' + m }); } catch (e) { }
}
'use strict';
// ============ 플레이어 (조작 화면 + 엔진 연결) ============
// mode 'main' : 영상 보기 화면·미니 플레이어용 전체 조작
// mode 'tile' : 멀티뷰 칸용 간단한 조작

const fmtTime = (s) => {
  if (!isFinite(s) || s < 0) s = 0;
  s = Math.floor(s);
  const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = s % 60;
  return (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(x).padStart(2, '0');
};
// 폰 구간 분석: 엔진이 받아 둔 소리를 앱이 앞에서부터 5분어치씩 풀어 0.1초마다 크기를 넘겨 줌(__gapPart) → 15초에 한 번까지
// 엔진에 '지금까지'를 보내 임시 구간, 다 풀면(__gapDone) 마지막으로 보내 구간 확정. 영상을 바꿔도 끝까지 (한 영상은 한 번에 하나)
const segMeasuring = new Set(); let segSeq = 0; const segPartCb = {}, segDoneCb = {}, segMeasK = {};
function segMeasureStop(id) {   // 구간 분석 멈춤: 앱이 재던 것을 끊고 결과는 보내지 않음
  const k = segMeasK[id]; if (!k) return;
  delete segMeasK[id]; delete segPartCb[k]; delete segDoneCb[k]; segMeasuring.delete(id);
  try { if (window.TDAndroid && TDAndroid.gapStop) TDAndroid.gapStop(k); else if (window.TDiOS) webkit.messageHandlers.td.postMessage({ m: 'gapStop', a: [k] }); } catch (e) { }
}
window.__gapPart = (k, start, csv) => { const f = segPartCb[k]; if (f) f(start, csv); };
window.__gapDone = (k, s, err) => { const f = segDoneCb[k]; delete segPartCb[k]; delete segDoneCb[k]; if (f) f(s, err); };
function segMeasure(id, path) {
  if (!path || segMeasuring.has(id)) return;
  const nat = window.TDAndroid && TDAndroid.gapLevels ? 'android' : window.TDiOS ? 'ios' : '';
  if (!nat) return;
  segMeasuring.add(id);
  const lv = []; let lastPost = 0, lastLen = 0, posting = Promise.resolve();
  const post = (b) => posting = posting.then(() => fetch('/api/segments/levels?id=' + id, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) }).catch(() => null));
  const k = ++segSeq; segMeasK[id] = k;
  const end = (tail, err) => {
    delete segMeasK[id];
    clearTimeout(guard);
    if (tail != null && !err) { if (tail) lv.push(...tail.split(',')); post({ step: 0.1, db: lv.join(',') }); }   // 끝까지 푼 것만 확정
    else post({ fail: err || '소리를 풀지 못했어요' });
    posting.then(() => segMeasuring.delete(id));
  };
  let guard = null; const arm = () => { clearTimeout(guard); guard = setTimeout(() => { if (segDoneCb[k]) window.__gapDone(k, null, '10분 넘게 소식이 없어요'); }, 10 * 60e3); };
  arm();   // 정해진 시간 대신 앱이 5분어치를 넘길 때마다 다시 (긴 영상)
  segPartCb[k] = (start, csv) => {
    arm();
    const a = csv ? csv.split(',') : [];
    for (let i = 0; i < a.length; i++) lv[start + i] = a[i];
    if (Date.now() - lastPost > 15000 && lv.length - lastLen >= 1200) { lastPost = Date.now(); lastLen = lv.length; post({ step: 0.1, db: lv.join(','), partial: true }); }
  };
  segDoneCb[k] = end;
  try {
    const ft = path.replace(/\.m4a$/, '.ft');   // 음악 특징도 (곡 사이 찾기 v4, 엔진이 seg/<id>.ft 를 읽음)
    if (nat === 'android') { if (TDAndroid.gapLevels2) TDAndroid.gapLevels2(path, k, ft); else TDAndroid.gapLevels(path, k); }
    else webkit.messageHandlers.td.postMessage({ m: 'gapLevels', a: [path, k, ft] });
  } catch (e) { window.__gapDone(k, null, String(e && e.message || e)); }
}
const SPEEDS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 3];
const SB_NAMES = { sponsor: '협찬', selfpromo: '자기 홍보', interaction: '구독·좋아요 요청', intro: '인트로', outro: '아웃트로', preview: '미리보기', music_offtopic: '음악 아닌 부분', filler: '잡담' };

class Player {
  constructor(opts = {}) {
    this.o = opts;
    this.mode = opts.mode || 'main';
    this.el = document.createElement('div');
    this.el.className = 'pl paused' + (this.mode === 'tile' ? ' tile' : '');
    this.el.tabIndex = -1;
    this.el.innerHTML = `
      <video playsinline preload="auto"></video>
      <div class="poster"></div>
      <div class="aoLabel">${ic('volHigh')}<span>소리만 듣는 중</span><button class="btn sm aoBack">영상 보기</button></div>
      <div class="topShade"></div><div class="shade"></div>
      <div class="ttlBar"></div>
      <div class="center"><div class="spin"></div><div class="flash"></div></div>
      <div class="bigplay"><div>${ic('play')}</div></div>
      <div class="spdHold">2x${ic('fastfwd')}</div>
      ${this.mode === 'main' ? `<div class="mctr"><button class="mc m-prev" title="이전">${ic('prev')}</button><button class="mc m-play big" title="재생/멈춤">${ic('play')}</button><button class="mc m-next" title="다음">${ic('next')}</button></div>` : ''}
      <div class="toastIn"></div>
      ${this.mode === 'main' ? '<div class="recOv"><i></i><b>REC</b><span class="rt"></span><button class="rx" title="녹화 취소">✕</button></div>' : ''}
      <button class="btn white sm skipBtn">${ic('skip')}<span></span></button>
      <div class="statsBox"><button class="stX" title="재생 정보 닫기">${ic('close')}</button><pre class="stT"></pre></div>
      <div class="nextOv"></div>
      ${this.mode === 'main' ? '<div class="endOv"></div>' : ''}
      <div class="err"><div>${ic('error')}</div><div class="em"></div><div class="ea"></div></div>
      <div class="ctrl">
        <div class="prog2"><div class="rail"><div class="buf"></div><div class="hoverbar"></div><div class="segs"></div><div class="recseg"></div><div class="played"></div><div class="gaps"></div></div><div class="knob"></div><div class="ptip"></div></div>
        <div class="crow">
          ${this.mode === 'main' && opts.onPrev ? `<button class="cb small b-prev" title="이전 영상 (Shift+P)">${ic('prev')}</button>` : ''}
          <button class="cb b-play" title="재생 (k)">${ic('play')}</button>
          ${this.mode === 'main' ? `<button class="cb small b-next" title="다음 영상 (Shift+N)">${ic('next')}</button>` : ''}
          ${this.mode === 'main' ? `<button class="cb small b-rec" style="display:none" title="녹화 (Shift+R)"><i class="rdot"></i><i class="rsq"></i><span class="rt"></span></button>` : ''}
          <div class="vol"><button class="cb small b-mute" title="음소거 (m)">${ic('volHigh')}</button><input type="range" min="0" max="1" step="0.02" class="volr"></div>
          <div class="time"><span class="tc">0:00</span><span class="td"></span></div>
          <div class="liveBadge" style="display:none"><i></i>실시간</div>
          <div class="chapName"></div>
          <div class="cflex"></div>
          ${this.mode === 'main' ? `<button class="cb small b-cc" title="자막 (c)">${ic('cc')}</button>` : ''}
          <button class="cb small b-set" title="설정">${ic('settings')}<span class="q" style="display:none"></span></button>
          ${this.mode === 'main' ? `<button class="cb small b-deck" title="멀티뷰에 추가">${ic('deck')}</button>` : ''}
          ${this.mode === 'main' ? `<button class="cb small b-pip" title="PIP 작은 창">${ic('pip')}</button><button class="cb small b-theater" title="극장 모드 (t)">${ic('theater')}</button>` : ''}
          <button class="cb small b-fs" title="전체 화면 (f)">${ic('fullscreen')}</button>
        </div>
      </div>
      <div class="ywHost"><div class="ywMsg"></div></div>
      <div class="bmBar">
        <button class="bmb bm-pp" title="재생/멈춤">${ic('play')}</button>
        <span class="bm-tm"></span>
        <input type="range" class="bm-sk" min="0" max="1000" step="1" value="0">
        <span class="bmT"></span>
        <div class="cflex"></div>
        <button class="bmb bm-aud" title="오디오 트랙 (언어)">${ic('lang')}<span>오디오</span></button>
        <button class="bmb bm-pip" title="작은 창 (PIP)">${ic('pip')}</button>
        <button class="bmb bm-fs" title="전체보기 (가로로)">${ic('fullscreen')}</button>
        <button class="bmb bm-rot" title="가로·세로 바꾸기">${ic('rotate')}</button>
        <button class="bmb bm-x" title="전체보기 끝내기">${ic('close')}</button>
        <button class="bmb mdBtn bm-td" title="앱 전체를 TubeDeck 모드로 (화질·소리만 듣기 등)">${ic('swap')}<span>TubeDeck</span></button>
      </div>`;
    const $ = (s) => this.el.querySelector(s);
    // this.v: 보통은 <video> 그대로, 브라우저 모드(유튜브 공식 플레이어)일 때는 재생 상태를 그 플레이어로 돌리는 겉
    this.vr = $('video'); this.$ = $;
    const pl = this;
    this.v = new Proxy(this.vr, {
      get(t, k) { const fr = pl.vx; if (fr && fr.handles(k)) return fr.get(k); const v = Reflect.get(t, k); return typeof v === 'function' ? v.bind(t) : v; },
      set(t, k, v) { const fr = pl.vx; if (fr && fr.handles(k)) return fr.set(k, v); t[k] = v; return true; },
    });
    this.v.volume = this.mode === 'tile' ? 1 : (S.volume ?? 0.8);
    this.v.playbackRate = 1;
    this.chapters = []; this.sponsor = []; this.skipped = new Set(); this.segs = []; this.segSt = null; this.segOverlay && this.el && this.segOverlay(null);
    this.stalls = [];
    this.bindUI();
  }

  // ---------- 불러오기 ----------
  async load(meta, opt = {}) {
    this.stop();
    this.ab = null; this.forceOnline = false; if (this.recMark) this.recCancel(true);
    { const sb = this.$('.statsBox'); if (sb && sb.classList.contains('on')) this.toggleStats(); } // 새 영상을 열면 재생 정보는 닫음
    this.meta = meta; this.info = null; this.lv = {}; this.forceDash = false; this.audLang = null; this.noTvn = false; this.sb = null; this._sbPre = null; this.chapters = []; this.sponsor = []; this.skipped = new Set(); this.segs = []; this.segSt = null; this._segRe = 0; this.segOverlay && this.el && this.segOverlay(null); clearTimeout(this.segT);
    if (this.netHolding) { this.netHolding = false; clearTimeout(this.netHoldT); this.$('.toastIn').classList.remove('on'); }
    this.loadSeq = (this.loadSeq || 0) + 1; const seq = this.loadSeq;
    // 재생 정보: 시작에 걸린 시간 (정보 받기 · 첫 화면)
    this.tm = { t0: performance.now(), info: 0, first: 0 };
    { const tm = this.tm; const f = () => { if (seq === this.loadSeq && !tm.first) tm.first = performance.now() - tm.t0; }; this.v.addEventListener('loadeddata', f, { once: true }); this.v.addEventListener('playing', f, { once: true }); }
    this.el.classList.add('loading'); this.el.classList.remove('needplay');
    this.hideErr(); this.hideNext(); this.hideEnd();
    const poster = this.$('.poster');
    poster.style.backgroundImage = meta.thumb ? `url("${meta.thumb}")` : '';
    // 시작 전 화면도 고화질 썸네일로 (있으면 바꿔 끼움)
    if (meta.id && typeof bigThumb === 'function') { const u = bigThumb(meta); if (u && u !== meta.thumb) { const im = new Image(); im.onload = () => { if (seq === this.loadSeq && im.naturalWidth > 120) poster.style.backgroundImage = `url("${u}")`; }; im.src = u; } }
    poster.classList.remove('off');
    this.$('.ttlBar').textContent = meta.title || '';
    this.$('.chapName').textContent = '';
    this.renderRail();
    const slowTip = setTimeout(() => { if (seq === this.loadSeq && !this.info) this.toastIn('영상 주소를 확인하는 중…', 4000); }, 1800);
    let info;
    // TubeDeck 모드 조작 줄의 [브라우저 모드] 단추 (브라우저 모드를 쓸 수 있는 곳에서 유튜브 영상일 때, 불러오기가 실패해도 보이게)
    this.el.classList.toggle('tdbOn', this.mode === 'main' && typeof bmCapable === 'function' && bmCapable() && !bmActive() && /^[\w-]{11}$/.test(meta.id || ''));
    try {
      if (this.bmWant(meta)) {
        info = await API.get('/api/bmeta?id=' + meta.id);
        info.title = info.title || meta.title; info.duration = 0; // 길이는 유튜브 플레이어가 알려 줌 (meta.duration 은 '3:45' 같은 글자라 위치 계산이 깨져 챕터가 처음으로 가던 것)
        if (info.embed === false) Player.noEmbed(meta.id, true);
        if (info.embed === false && window.TVNav && TVNav.on) info = await API.get('/api/play?id=' + meta.id); // TV: TubeDeck 방식으로
        else if ((info.embed === false || Player.noEmbed(meta.id)) && this.mode === 'main') info.ywin = true; // 앱/창 속 유튜브 화면으로
      } else
      info = await API.get('/api/play?id=' + meta.id);
    } catch (e) {
      clearTimeout(slowTip);
      if (seq !== this.loadSeq) return;
      if (e.data && e.data.members) { this.showMembers(e.data.members, meta.id); return; }
      this.showErr(e.message, true);
      return;
    }
    clearTimeout(slowTip);
    if (seq !== this.loadSeq) return;
    this.info = info; this.infoAt = Date.now();
    if (this.tm) this.tm.info = performance.now() - this.tm.t0;
    this.meta.title = this.meta.title || info.title;
    this.chapters = (info.chapters || []).map(c => ({ start: +c.start, end: +c.end, title: c.title }));
    if (this.segOK()) this.segPeek();
    this.el.classList.toggle('isLive', !!info.live);
    this.$('.liveBadge').style.display = info.live ? '' : 'none';
    if (this.mode === 'main') this.recUI();
    this.$('.time').style.display = info.live ? 'none' : '';
    if (this.mode === 'main') this.$('.b-cc').style.display = (info.captions || []).length || info.browser ? '' : 'none';
    this.el.classList.toggle('bmode', !!info.browser);
    this._wantAuto = opt.autoplay !== false; // 공식 플레이어: 준비되자마자 재생 (모드를 바꾼 뒤 멈춰 있던 것)
    await this.startEngine(opt.start || 0, opt.quality);
    if (seq !== this.loadSeq) return;
    this.updVol();
    // 실시간 TV: 방송사에 로그인하지 않으면 방송사 사이트처럼 미리보기만
    if (info.preview && info.previewSec) {
      const who = { kbs: 'KBS', mbc: 'MBC', sbs: 'SBS' }[info.login] || '방송사';
      this.toastIn(`미리보기 ${info.previewSec >= 120 ? Math.round(info.previewSec / 60) + '분' : info.previewSec + '초'} · ${who}에 로그인하면 계속 볼 수 있어요`, 5000);
      this.previewT = setTimeout(() => {
        if (seq !== this.loadSeq) return;
        this.stop();
        this.showErr(`미리보기가 끝났어요. ${who}에 로그인하면 끝까지 볼 수 있어요 (실시간 TV의 [${who} 로그인] 버튼)`);
        if (this.o.onPreviewEnd) this.o.onPreviewEnd(info.login);
      }, info.previewSec * 1000);
    }
    this.setupCaptions();
    this.applyGain();
    this.mediaSession();
    if (S.sponsor && !info.live && !info.local && !info.tv && this.mode === 'main') this.loadSponsor(meta.id, seq);
    this.sb = null;
    if (!info.live && !info.local) API.get('/api/storyboard?id=' + meta.id).then(d => {
      if (seq !== this.loadSeq || !d.levels || !d.levels.length) return;
      // 가장 선명한 단계 (보통 마지막)
      this.sb = d.levels.reduce((a, b) => (b.w * b.h > a.w * a.h ? b : a));
    }).catch(() => { });
    else if (String(meta.id).startsWith('lv:')) {
      // 내 동영상: 처음 보는 파일은 뒤에서 만드는 동안 잠시 기다렸다가 다시 확인
      const tryLV = (n) => API.get('/api/local/storyboard?id=' + encodeURIComponent(meta.id)).then(d => {
        if (seq !== this.loadSeq) return;
        if (d.levels && d.levels.length) { this.sb = d.levels[0]; return; }
        if (d.pending && n < 120) setTimeout(() => tryLV(n + 1), n < 10 ? 2000 : 5000);
      }).catch(() => { });
      tryLV(0);
    }
    if (opt.autoplay !== false) this.play(true);
    else { this.el.classList.remove('loading'); this.el.classList.add('needplay'); }
  }

  async startEngine(start, quality) {
    const info = this.info, v = this.vr;
    if (this._td) this._td(); // 앞 영상 정리가 남아 있으면 먼저
    if (this.eng) { this.eng.destroy(); this.eng = null; }
    this.cur = null; this.curAud = null;
    const box = this.el.getBoundingClientRect();
    const tile = this.mode === 'tile';
    const pref = quality || (tile ? 'auto' : S.quality);
    this.prefQ = pref;
    try {
      // 브라우저 모드: 유튜브 공식 플레이어 (광고는 창·앱이 막음)
      if (info.browser && info.ywin) { this.startYwin(start); return this.updQualityBadge(); }
      if (info.browser) {
        this.bmText('브라우저 모드 · 유튜브 플레이어');
        const fr = new YtFrame.Frame(this, info.id, start, (why, code) => this.bmFail(why, code));
        fr.vol = this.vr.volume; fr.mute = this.vr.muted;
        this.eng = fr; this.cur = { label: '유튜브 플레이어', compat: true };
        try { await fr.start(); }
        catch (e) { if (this.eng === fr) { fr.destroy(); this.eng = null; } this.bmFail(e.message || '유튜브 플레이어 오류', e.yt); return; }
        if (this.mode === 'main') this.audPoll();
        setTimeout(() => { if (this.eng === fr && fr.isLive() && !this.info.live) { this.info.live = true; this.el.classList.add('isLive'); this.$('.liveBadge').style.display = ''; this.$('.time').style.display = 'none'; } }, 1500);
        return this.updQualityBadge();
      }
      // 오프라인 보관본이 있으면 그것으로 (인터넷 없이도 재생)
      if (info.offline && !this.forceOnline && /\.m3u8$/.test(info.offline)) {
        // 안드로이드 오프라인 저장본 (HLS 조각)
        const e = new Engine.HlsEng(v, info.offline, (m) => this.engFail(m), { start, fixed: true });
        this.eng = e; this.cur = { label: '저장본' + (info.offlineH ? ' ' + info.offlineH + 'p' : ''), h: info.offlineH || 0, compat: true, offline: true };
        await e.start();
        return this.updQualityBadge();
      } else if (info.offline && !this.forceOnline) {
        const e = new Engine.Progressive(v, info.offline, start);
        this.eng = e; this.cur = { label: (info.local ? '원본' : '저장본') + (info.offlineH ? ' ' + info.offlineH + 'p' : ''), h: info.offlineH || 0, compat: true, offline: true };
        if (info.local) {
          // 내 동영상: 브라우저가 못 여는 코덱이면 변환 재생으로
          const seq = this.loadSeq;
          v.addEventListener('error', () => {
            if (seq !== this.loadSeq || this.eng !== e || !v.error) return;
            const t = v.currentTime || start;
            this.toastIn('이 파일은 변환해서 재생합니다…', 3000);
            API.get('/api/play?conv=1&id=' + encodeURIComponent(info.id)).then(ni => { if (seq !== this.loadSeq) return; this.info = ni; return this.startEngine(t).then(() => { this.setupCaptions(); this.play(); }); })
              .catch(err => this.showErr(err.message));
          }, { once: true });
        }
        await e.start();
        return this.updQualityBadge();
      }
      // 내 동영상: 예전 형식은 보면서 바로 변환 (HLS)
      if (info.localHls) {
        const e = new Engine.HlsEng(v, info.localHls, (m) => this.engFail(m), { start, fixed: true });
        this.eng = e; await e.start();
        this.cur = { label: '변환 재생', compat: true, offline: true };
        return this.updQualityBadge();
      }
      // 소리만 듣기
      const liveAO = !!(S.audioOnly && this.mode === 'main' && info.live && info.hls); // 실시간: 소리만 따로 된 재생목록이 없어 가장 낮은 화질(소리 포함)로 받고 화면은 끔
      this.el.classList.toggle('audioOnly', !!(S.audioOnly && this.mode === 'main' && info.hlsMaster && !info.live) || liveAO);
      if (S.audioOnly && this.mode === 'main' && info.hlsMaster && !info.live && !this.forceDash) {
        const e = new Engine.HlsEng(v, info.hlsMaster + '&fam=audio', (m) => { S.audioOnly = false; this.el.classList.remove('audioOnly'); this.engFail(m); }, { start, fixed: true });
        this.eng = e; this.fam = 'audio';
        await e.start();
        this.cur = { label: '소리만', audio: true };
        return this.updQualityBadge();
      }
      if (liveAO) {
        const e = new Engine.HlsEng(v, info.hls, (m) => { S.audioOnly = false; this.el.classList.remove('audioOnly'); this.engFail(m); }, { live: true, lowest: true });
        this.eng = e; await e.start();
        this.cur = { label: '소리만', audio: true };
        return this.updQualityBadge();
      }
      if (info.live && info.hls) {
        const e = new Engine.HlsEng(v, info.hls, (m) => this.engFail(m), { live: true, tvn: this.tvnWant(), cap: tile && !this.o.noCap ? S.deckQuality : null, onLevel: () => this.updQualityBadge(), onStall: () => this.stallTip() });
        this.eng = e; await e.start();
        if (pref !== 'auto') this.pickHlsLevel(pref);
        return this.updQualityBadge();
      }
      // 1순위: HLS — 기다림 없이 바로 시작, 화질 자동 조절
      if (info.hlsMaster && S.codec !== 'av01' && !this.forceDash) {
        const fams = info.hlsFams || {};
        // 성능 위주: 자동이면 그래픽카드가 푸는 VP9(유튜브 웹과 같음, 4K까지)를 먼저. 'H.264 우선'이면 H.264(더 높은 화질을 고를 때만 VP9)
        await Promise.race([Engine.hwReady, new Promise(r => setTimeout(r, 300))]);
        const wantH = pref === 'auto' ? 99999 : +pref;
        const vp9 = fams.vp09 && Engine.supported('video/mp4; codecs="vp09.00.50.08"');
        let fam = fams.avc1 ? 'avc1' : 'vp09';
        if (vp9 && S.codec !== 'avc1' && Engine.hwOk('vp09', Math.min(fams.vp09, 1080))) fam = 'vp09';
        if (vp9 && S.codec === 'avc1' && fams.avc1 && wantH !== 99999 && wantH > fams.avc1 * 1.05) fam = 'vp09';
        if (tile && fams.avc1) fam = 'avc1';
        if (fams.vp09 && S.codec !== 'avc1' && window.TVNV && TVNV.can({ tvn: this.tvnWant() })) fam = 'vp09'; // 안드로이드 재생기: VP9 먼저 (못 풀면 재생기가 H.264로)
        const e = new Engine.HlsEng(v, info.hlsMaster + '&fam=' + fam, (m) => this.engFail(m), { start, tile, tvn: this.tvnWant(), lang: this.wantLang() || '', cap: tile && !this.o.noCap ? S.deckQuality : null, onLevel: () => this.updQualityBadge(), onStall: () => this.stallTip() });
        this.eng = e; this.fam = fam;
        await e.start();
        if (pref !== 'auto') this.pickHlsLevel(pref);
        this.applyHlsLang();
        this.silenceWatch();
        return this.updQualityBadge();
      }
      if (info.fast) {
        // 빠른 정보에는 DASH 형식이 없으므로 yt-dlp로 전체 정보를 받음
        const full = await API.get('/api/play?full=1&id=' + info.id);
        full.chapters = (full.chapters && full.chapters.length) ? full.chapters : info.chapters;
        this.info = Object.assign({}, full, { captions: info.captions && info.captions.length ? info.captions : full.captions });
        return this.startEngine(start, quality);
      }
      const list = Engine.usable(info, S.codec);
      this.vlist = list;
      const cap = tile && !this.o.noCap ? S.deckQuality : null;
      const fmt = Engine.pick(list, pref, box.height || 540, cap);
      const aud = this.pickAud(info);
      if (!fmt || !aud) throw new Error('지원하는 화질 없음');
      this.curAud = aud;
      const e = new Engine.Dash(v, { id: info.id, video: fmt, audio: aud, duration: info.duration, ahead: tile ? 25 : 120, onFail: (m) => this.engFail(m) });
      this.eng = e; this.cur = fmt;
      if (info.waitMs > 0) this.toastIn('영상 준비 중…', info.waitMs);
      await e.start(start);
    } catch (err) {
      console.warn('engine', err);
      if (this.eng) this.eng.destroy();
      this.eng = null;
      if (info.hlsMaster && !this.forceDash && !(info.live)) { this.forceDash = true; return this.startEngine(start, quality); }
      const mux = (info.muxed || []).sort((a, b) => b.h - a.h)[0];
      if (!mux) { this.showErr(err.message || '재생할 수 없습니다'); return; }
      const e = new Engine.Progressive(v, `/v/${info.id}/${mux.id}`, start);
      this.eng = e; this.cur = { label: mux.label + ' (호환)', h: mux.h, compat: true };
      await e.start();
    }
    this.updQualityBadge();
  }

  isHls() { return this.eng && this.eng.isHls; }
  // ---- 브라우저 모드 (유튜브 공식 플레이어) ----
  get fr() { return (typeof YtFrame !== 'undefined' && this.eng instanceof YtFrame.Frame) ? this.eng : null; }
  // <video> 대신 재생 상태를 맡는 것: 공식 플레이어(Frame) 또는 아이폰 유튜브 화면(Yw)
  get vx() { const e = this.eng; return e && (this.fr === e || e.yw) ? e : null; }
  // 이 영상을 공식 플레이어로 열지: 브라우저 모드이고 유튜브 영상이면 늘 (모드를 섞지 않음, 12-24 사용자)
  bmWant(meta) {
    if (typeof Offline !== 'undefined' && Offline.st && meta && Offline.st[meta.id] === 'done') return false; // 오프라인 저장한 영상은 저장본으로 (인터넷 없이도)
    // TV: 퍼가기 막힌 영상은 이 영상만 TubeDeck 방식으로 (리모컨으로 겹친 유튜브 화면을 다룰 수 없음, 12-28 TV 브라우저 모드)
    if (window.TVNav && TVNav.on && meta && (Player.noEmbed(meta.id) || this._tvDirect === meta.id)) return false;
    return !!(typeof bmActive === 'function' && bmActive() && typeof YtFrame !== 'undefined' && meta && /^[\w-]{11}$/.test(meta.id || ''));
  }
  // 퍼가기가 막힌 영상 기억 (채널 설정이라 잘 안 바뀜)
  static noEmbed(id, set) {
    let m = {};
    // 12-26: 예전 판(PC 2.1.162~170)이 유튜브의 127.0.0.1 거절을 '퍼가기 막힘'으로 잘못 기억 → 새 이름으로 한 번 비움
    try { if (localStorage.getItem('td.noEmbed')) localStorage.removeItem('td.noEmbed'); } catch (e) { }
    try { m = JSON.parse(localStorage.getItem('td.noEmbed2') || '{}'); } catch (e) { }
    if (!set) return !!m[id];
    m[id] = Date.now();
    const ks = Object.keys(m); if (ks.length > 500) ks.sort((a, b) => m[a] - m[b]).slice(0, ks.length - 500).forEach(k => delete m[k]);
    try { localStorage.setItem('td.noEmbed2', JSON.stringify(m)); } catch (e) { }
    return true;
  }
  // 앱 전체를 TubeDeck 모드로 (보던 영상은 그 자리에서 다시) → then() (메뉴에서 고른 기능)
  async toDirect(then) {
    await setPlayMode(false);
    if (then && this.info && !this.info.browser) try { await then(); } catch (e) { }
  }
  async toBrowser() { await setPlayMode(true); }
  // ---- 오디오 트랙 (여러 언어 더빙 영상, 브라우저 모드 공식 플레이어) ----
  // 유튜브 퍼가기 플레이어의 ⚙ 에는 오디오 트랙이 없음 → 플레이어 안 스크립트(adblock-base.js)에 물어 TubeDeck 줄에 [오디오] (12-26 사용자)
  // 공식 플레이어 밖(TubeDeck 화면)을 누르면 플레이어 안 ⚙ 메뉴 닫기 — iframe 안 클릭은 여기로 안 옴
  static outWatch() {
    if (Player._outW) return; Player._outW = 1;
    const send = (td) => document.querySelectorAll('.pl.ytMode .ytHost iframe').forEach((f) => { try { f.contentWindow.postMessage({ td }, '*'); } catch (e) { } });
    document.addEventListener('pointerdown', () => send('out'), true);
    // 창이 다른 프로그램으로 넘어가면 닫기 — PC 창이 알려 줌 (WM_ACTIVATE), 휴대폰은 페이지 blur
    window.__tdAppBlur = () => send('out');
    window.addEventListener('blur', () => setTimeout(() => { if (!document.hasFocus()) { const a = document.activeElement; if (!(a && a.tagName === 'IFRAME')) send('out'); } }, 0));
    // 마우스가 플레이어 밖(TubeDeck 화면 위·창 밖)으로 나가면 조작 줄 바로 숨기기 — 플레이어 안에서는 나가는 것을 늦게 알거나 모름
    let inside = false;
    document.addEventListener('mouseover', (e) => { const i = e.target && e.target.tagName === 'IFRAME'; if (i) inside = true; else if (inside) { inside = false; send('leave'); } }, true);
    document.documentElement.addEventListener('mouseleave', () => { inside = false; send('leave'); });
  }
  // 유튜브 플레이어의 '동영상 더보기' 를 TubeDeck 이 같은 목록으로 플레이어 위에 (유튜브 것은 작은 플레이어에서 칸 밖에 걸려 고를 수도 넘길 수도 없음, 12-28 사용자)
  showMore(list) {
    if (!list || !list.length) return this.showMoreSide();
    let box = this.$('.ytMore');
    if (!box) { box = document.createElement('div'); box.className = 'ytMore'; this.el.appendChild(box); }
    const esc = (s) => String(s || '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
    box.innerHTML = `<div class="ymh"><b>동영상 더보기</b><span class="sp"></span><button class="ymB ymL" title="앞으로">${ic('chevL', 'sm')}</button><button class="ymB ymR" title="뒤로">${ic('chevR', 'sm')}</button><button class="ymB ymX" title="닫기 (Esc)">${ic('close', 'sm')}</button></div>
      <div class="yml">${list.map(v => `<div class="ymc" data-id="${esc(v.id)}"><div class="ymt"><img loading="lazy" src="${esc(v.thumb || ('https://i.ytimg.com/vi/' + v.id + '/mqdefault.jpg'))}" alt="">${v.dur ? `<span class="ymd">${esc(v.dur)}</span>` : ''}</div><div class="ymn">${esc(v.title)}</div>${v.ch ? `<div class="ymch">${esc(v.ch)}</div>` : ''}</div>`).join('')}</div>`;
    const row = box.querySelector('.yml');
    const close = () => { box.classList.remove('on'); document.removeEventListener('keydown', key, true); };
    const key = (e) => { if (e.key === 'Escape') { e.stopPropagation(); e.preventDefault(); close(); } };
    box.onclick = (e) => {
      e.stopPropagation();
      const c = e.target.closest('.ymc'); if (c) { close(); if (this.fsOn || this.el.classList.contains('fakeFs')) this.toggleFS(); go('#/watch/' + c.dataset.id); return; }
      if (e.target.closest('.ymX') || e.target === box) { close(); return; }
      if (e.target.closest('.ymL')) row.scrollBy({ left: -row.clientWidth * 0.8, behavior: 'smooth' });
      if (e.target.closest('.ymR')) row.scrollBy({ left: row.clientWidth * 0.8, behavior: 'smooth' });
    };
    row.onwheel = (e) => { if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) { e.preventDefault(); row.scrollBy({ left: e.deltaY * 2 }); } };
    ['pointerdown', 'dblclick', 'mousemove'].forEach((n) => box.addEventListener(n, (e) => e.stopPropagation()));
    document.addEventListener('keydown', key, true);
    box.classList.add('on'); row.scrollLeft = 0;
  }
  showMoreSide() {
    if (this.fsOn || this.el.classList.contains('fakeFs')) this.toggleFS();
    setTimeout(() => {
      const s = document.querySelector('.wSide .upNext') || document.querySelector('.wSide');
      if (!s) { toast('추천 영상은 영상 아래·옆 목록에 있어요'); return; }
      s.scrollIntoView({ behavior: 'smooth', block: 'start' });
      const box = document.querySelector('.wSide'); if (box) { box.classList.remove('flash'); void box.offsetWidth; box.classList.add('flash'); setTimeout(() => box.classList.remove('flash'), 1600); }
    }, this.fsOn ? 400 : 0);
  }
  audAsk(op, i) {
    const f = this.$('.ytHost iframe') || this.$('iframe'); if (!f || !f.contentWindow) return;
    try { f.contentWindow.postMessage({ td: 'aud', op, i }, '*'); } catch (e) { }
  }
  audWatch() {
    if (this._audL) return;
    this._audL = (e) => {
      const d = e.data; if (!d || !(d.tdAud || d.tdFs || d.tdMore || d.tdOpen)) return;
      const f = this.$('.ytHost iframe') || this.$('iframe'); if (!f || e.source !== f.contentWindow) return;
      if (d.tdFs) { this.toggleFS(); return; } // 플레이어 안 ⛶·두 번 클릭 (PC): 영상 칸 전체 화면으로
      // 플레이어 안 추천 영상(끝 화면·'동영상 더보기' 목록)을 누름 → TubeDeck 에서 열기 (12-28: 브라우저로 열리거나 아무 일 없던 것)
      if (d.tdOpen && /^[\w-]{11}$/.test(d.tdOpen)) { if (this.meta && d.tdOpen === this.meta.id) return; /* 제목·로고 = 지금 영상 */ if (this.fsOn || this.el.classList.contains('fakeFs')) this.toggleFS(); go('#/watch/' + d.tdOpen); return; }
      // '동영상 더보기' = 유튜브 전체 화면용 목록이라 작은 플레이어에서는 화면 밖에 걸려 고를 수도 넘길 수도 없었음 → TubeDeck 의 '다음 동영상' 목록으로
      if (d.tdMore) { this.showMore(Array.isArray(d.tdMore) ? d.tdMore : null); return; }
      if (!d.tdAud) return;
      this.aud = d.tdAud; this.el.classList.toggle('audOn', (d.tdAud.list || []).length > 1);
    };
    window.addEventListener('message', this._audL);
  }
  audPoll() { // 트랙 목록은 재생이 시작된 뒤에 생김
    this.audWatch(); Player.outWatch(); this.aud = null; this.el.classList.remove('audOn');
    if (window.TVNav && TVNav.on) [500, 2000, 5000].forEach((t) => setTimeout(() => { const f = this.$('.ytHost iframe'); if (f && f.contentWindow) try { f.contentWindow.postMessage({ td: 'tv' }, '*'); } catch (e) { } }, t)); // TV: 유튜브 그림 겹침 숨김
    if (window.TDPC) [800, 2500, 6000].forEach((t) => setTimeout(() => { const f = this.$('.ytHost iframe'); if (f && f.contentWindow) try { f.contentWindow.postMessage({ td: 'fsown' }, '*'); } catch (e) { } }, t));
    const seq = this.loadSeq;
    [1500, 4000, 9000].forEach((t) => setTimeout(() => { if (seq === this.loadSeq && this.fr && !(this.aud && this.aud.list.length)) this.audAsk('list'); }, t));
  }
  audMenu(e) {
    const A = this.aud; if (!A || !A.list || A.list.length < 2) return;
    const r = (e && e.currentTarget || this.$('.bm-aud')).getBoundingClientRect();
    popMenu(r.left, r.top - 8 - Math.min(A.list.length, 12) * 36, [{ head: '오디오 트랙' }].concat(A.list.map((n, i) => ({ label: n, on: i === A.cur, fn: () => this.audAsk('set', i) }))));
  }
  // 공식 플레이어로 못 틀 때: 퍼가기가 막힌 영상은 유튜브 화면(창)으로. 그 밖은 오류를 보여 주고 [TubeDeck 모드로 보기] (저절로 바꾸지 않음)
  bmFail(why, code) {
    if (!this.meta) return;
    console.warn('ytframe', why, code);
    const blocked = code === 101 || code === 150;
    if (blocked) Player.noEmbed(this.meta.id, true);
    const fr = this.fr; if (fr) { fr.destroy(); this.eng = null; }
    if (blocked && window.TVNav && TVNav.on) { // TV: 이 영상만 TubeDeck 방식으로 다시
      API.send('/api/log', 'TV 브라우저 모드 → TubeDeck 방식: ' + this.meta.id + ' ' + why).catch(() => { });
      this._tvDirect = this.meta.id; this.load(this.meta, { start: 0 }); return;
    }
    if (blocked && this.mode === 'main') {
      API.send('/api/log', '브라우저 모드 → 유튜브 화면: ' + this.meta.id + ' ' + why).catch(() => { });
      this.startYwin(0); return;
    }
    API.send('/api/log', '브라우저 모드 재생 실패: ' + this.meta.id + ' ' + why).catch(() => { });
    this.showErr(blocked ? '브라우저 모드에서는 멀티뷰로 볼 수 없는 영상이에요. 큰 화면에서는 볼 수 있어요.' : why, false, true);
  }
  // ---- 퍼가기가 막힌 영상: 앱(폰 앱·PC 창)이 이 칸 자리에 유튜브 화면(m.youtube.com)을 끼워 넣고 재생 상태를 알려 줌 (YtFrame.Yw) ----
  startYwin(start) {
    this.el.classList.add('ywMode', 'bmode');
    this.cur = { label: '유튜브 화면', compat: true };
    this.yw = { open: false, seq: this.loadSeq, start: start || 0, last: '', ios: true };
    const y = this.yw;
    { // 재생 상태를 받는 엔진 (이어 보기·다음 영상·TubeDeck 줄)
      const e = new YtFrame.Yw(this, this.meta.id, start || 0);
      this.eng = e; y.eng = e;
    }
    this.bmText('유튜브 화면');
    this.ywMsg('유튜브 화면을 여는 중…');
    const send = () => {
      if (this.yw !== y) return;
      const h = this.$('.ywHost'), r = h.getBoundingClientRect();
      const vis = h.isConnected && r.width > 40 && r.height > 30 && !this.menuOpen && !(typeof openMenuEl !== 'undefined' && openMenuEl && openMenuEl.isConnected) && !this.el.querySelector('.nextOv.on, .endOv.on') && document.visibilityState !== 'hidden' && !document.querySelector('.modal.on, .confirmBox, .ovl.on');
      // 위쪽 고정 막대(검색 줄) 아래만 보이게 (스크롤하면 그 밑으로 들어감)
      const top = this.el.classList.contains('fakeFs') ? 0 : Math.max(0, ...[...document.querySelectorAll('#top, header.top, .topbar')].map(t => t.getBoundingClientRect().bottom).filter(n => n > 0 && n < innerHeight / 2)); // 전체보기는 자르지 않음 (반쯤 가려지던 것)
      const k = [Math.round(r.left), Math.round(r.top), Math.round(r.width), Math.round(r.height), devicePixelRatio, vis, Math.round(top)].join();
      if (k === y.last) return; y.last = k;
      YtFrame.ywPost('pos', [r.left, r.top, r.width, r.height, vis, top, innerHeight, innerWidth]);
    };
    y.send = send;
    { const loop = () => { if (this.yw !== y) return; send(); y.raf = requestAnimationFrame(loop); }; y.raf = requestAnimationFrame(loop); }
    this.ywOpen();
  }
  ywOpen() {
    const y = this.yw; if (!y || !this.meta) return;
    YtFrame.ywPost('open', [this.meta.id, Math.floor(y.start || 0)]); y.open = true; y.last = ''; y.send && y.send(); // 화면을 만든 뒤에 자리를 알려야 함 (먼저 보내면 버려짐)
  }
  stopYwin() {
    const y = this.yw; if (!y) return;
    this.yw = null; this.cur = null; if (y.raf) cancelAnimationFrame(y.raf);
    if (y.eng && this.eng === y.eng) { y.eng.destroy(); this.eng = null; }
    this.el.classList.remove('ywMode');
    YtFrame.ywPost('close', []);
  }
  // 단축키로 브라우저 모드에서 안 되는 기능을 불렀을 때: 바꾸지 않고 알려 줌
  bmOnly(what) { this.toastIn(what + '은(는) TubeDeck 모드에서 돼요 · 아래 [TubeDeck 모드] 로 바꿀 수 있어요', 3000); }
  ywMsg(h) { const m = this.$('.ywMsg'); if (m) m.innerHTML = h; }
  bmText(t) { const b = this.$('.bmT'); if (b) b.textContent = t; }
  // ---- 여러 언어 소리(원래 언어·더빙) ----
  // 고르는 순서: 이 영상에서 메뉴로 고른 언어 → 설정 '소리 언어'(기본 한국어) → 원래 언어
  static langOf(l) { return String(l || '').toLowerCase().split(/[-_.]/)[0]; }
  wantLang() { if (this.audLang) return this.audLang; const p = S.audioLang || 'ko'; return p === 'orig' ? null : p; }
  static langName(l, orig) {
    let n = l;
    try { n = new Intl.DisplayNames(['ko'], { type: 'language' }).of(Player.langOf(l)) || l; } catch (e) { }
    return n + (orig ? ' (원래 언어)' : '');
  }
  // DASH: 언어마다 하나 (서버가 원래 언어 → 기본 → 높은 음질 순으로 줌, 음량 압축판(drc)은 빼고)
  dashLangs() {
    const seen = new Set(), out = [];
    for (const a of (this.info && this.info.audio) || []) {
      if (/drc/.test(a.id)) continue;
      const l = Player.langOf(a.lang);
      if (seen.has(l)) continue;
      seen.add(l); out.push({ lang: l, a, name: Player.langName(a.lang || '?', a.orig) });
    }
    return out;
  }
  pickAud(info) {
    const all = (info.audio || []).filter(a => !/drc/.test(a.id));
    const L = all.length ? all : (info.audio || []);
    const w = this.wantLang();
    return (w && L.find(a => Player.langOf(a.lang) === w)) || L[0];
  }
  // HLS: 원하는 언어 트랙으로 (트랙 목록이 늦게 오면 그때)
  applyHlsLang() {
    const h = this.eng && this.eng.hls; if (!h) return;
    const go = () => {
      const w = this.wantLang(), T = h.audioTracks || [];
      if (!w || T.length < 2) return;
      const i = T.findIndex(t => Player.langOf(t.lang) === w);
      if (i >= 0 && i !== h.audioTrack) { this._aswT = performance.now(); h.audioTrack = i; }
    };
    go();
    if (window.Hls && this._aswHooked !== h) { this._aswHooked = h; h.on(Hls.Events.AUDIO_TRACKS_UPDATED, () => { if (this.eng && this.eng.hls === h) go(); }); }
  }
  // 유튜브 원래 언어·더빙 소리 목록
  audioTracks() {
    if (this.isHls() && this.eng.tvn) { // 안드로이드 재생기: 재생목록에서 읽은 언어 목록
      const A = this.eng.nAudio || [];
      const cur = this.eng.nLang && A.some(a => a.lang === this.eng.nLang) ? this.eng.nLang : ((A.find(a => a.orig) || A[0] || {}).lang);
      return A.map(a => ({ id: a.lang, lang: a.lang, name: Player.langName(a.lang, a.orig), on: a.lang === cur }));
    }
    if (!this.isHls() || !this.eng.hls) return [];
    const h = this.eng.hls;
    return (h.audioTracks || []).map((t, i) => {
      let n = t.name || t.lang || ('트랙 ' + (i + 1));
      n = n.replace(/\s*-\s*original$/i, ' (원래 언어)').replace(/\s*-\s*dubbed-auto$/i, ' (자동 더빙)').replace(/\s*-\s*dubbed$/i, ' (더빙)').replace(/^Default$/, '기본');
      return { id: i, name: n, on: h.audioTrack === i };
    });
  }
  pickHlsLevel(q) {
    const L = this.eng.levels; let best = -1;
    L.forEach((l, i) => { if (l.h <= +q && (best < 0 || l.h > L[best].h || (l.h === L[best].h && (l.fps || 0) > (L[best].fps || 0)))) best = i; });
    if (best < 0) best = L.reduce((a, l, i) => (a < 0 || l.h < L[a].h ? i : a), -1);
    this.eng.setLevel(best);
  }
  // 지금 화질 이름
  qLabel() {
    if (this.cur && (this.cur.audio || this.cur.offline)) return this.cur.label;
    if (this.isHls()) { const c = this.eng.current(); return c ? c.h + 'p' + (c.fps > 30 ? Math.round(c.fps) : '') : ''; }
    return this.cur ? this.cur.label : '';
  }
  qHeight() {
    if (this.cur && this.cur.audio) return 0;
    if (this.isHls() && this.fam !== 'audio') { const c = this.eng.current(); return c ? c.h : 0; }
    return this.cur && this.cur.h ? Engine.shortSide(this.cur) : 0;
  }
  // 고를 수 있는 화질 목록 (높이 기준)
  qualityOptions() {
    if (this.cur && (this.cur.audio || this.cur.offline)) return [];
    if (this.isHls()) {
      const hs = new Set(this.eng.levels.map(l => l.h));
      const f = (this.info && this.info.hlsFams) || {};
      if (!this.info.live && f.vp09 && Engine.supported('video/mp4; codecs="vp09.00.50.08"')) for (const x of [1440, 2160, 4320]) if (x <= f.vp09) hs.add(x);
      return [...hs].sort((a, b) => b - a).map(h => ({ h, label: h + 'p', tag: h >= 2160 ? '4K' : h >= 1440 ? 'QHD' : h >= 720 ? 'HD' : '' }));
    }
    return (this.vlist || []).map(f => ({ h: Engine.shortSide(f), label: f.label, tag: (Engine.shortSide(f) >= 2160 ? '4K' : Engine.shortSide(f) >= 1440 ? 'QHD' : Engine.shortSide(f) >= 720 ? 'HD' : '') + ' · ' + f.codec, id: f.id }));
  }

  // 보는 중에 인터넷이 끊긴 경우: 오류로 끝내지 않고 그 자리에서 기다렸다가 연결되면 이어서
  async netOk() { try { return !!(await API.get('/api/net', { timeout: 6000 })).ok; } catch (e) { return false; } }
  // failed: 엔진이 이미 포기했으면 연결된 뒤 새로 붙임, 아니면(버퍼만 비어 멈춤) 다시 받기만
  netHold(t, playing, failed) {
    if (this.netHolding) { if (failed) this.netHoldFailed = true; return; }
    this.netHolding = true; this.netHoldFailed = !!failed;
    const seq = this.loadSeq;
    this.el.classList.add('loading');
    this.toastIn('인터넷 연결이 끊겼어요 · 연결되면 이어서 재생해요', 600000);
    const tryNow = async () => {
      if (!this.netHolding || seq !== this.loadSeq) { this.netHolding = false; window.removeEventListener('online', tryNow); return; }
      clearTimeout(this.netHoldT);
      if (!(await this.netOk())) { this.netHoldT = setTimeout(tryNow, 4000); return; }
      this.netHolding = false; window.removeEventListener('online', tryNow);
      this.toastIn('다시 연결됐어요', 1500);
      try {
        if (!this.netHoldFailed && this.eng && this.eng.hls) { this.eng.retries = 0; this.eng.hls.startLoad(); }
        else { await this.startEngine(this.netHoldFailed ? t : this.v.currentTime); if (playing) this.play(); }
      } catch (e) { this.showErr(e.message, true); }
    };
    window.addEventListener('online', tryNow);
    this.netHoldT = setTimeout(tryNow, 4000);
  }
  async engFail(msg) {
    // 인터넷이 끊겼으면 다른 방식으로 바꾸거나 오류를 띄우지 않고 기다림 (보관본·내 동영상은 해당 없음)
    if (this.info && !this.info.local && !(this.cur && this.cur.offline)) {
      const t = this.v.currentTime, playing = !this.v.paused || this.el.classList.contains('loading');
      if (!navigator.onLine || !(await this.netOk())) { this.netHold(t, playing, true); return; }
    }
    if (!this.retried && this.info && this.infoAt && Date.now() - this.infoAt > 3600e3 && !this.info.local) {
      this.retried = true; const playing = !this.v.paused || this.el.classList.contains('loading');
      this.infoAt = 0; this.refreshInfo(playing); return;
    }
    // HLS가 안 되면 DASH로
    if (this.isHls() && this.info && !this.info.live && !this.forceDash) {
      const t = this.v.currentTime, playing = !this.v.paused || this.el.classList.contains('loading');
      console.warn('hls fail → dash', msg);
      this.forceDash = true;
      this.startEngine(t).then(() => { this.setupCaptions(); if (playing) this.play(); });
      return;
    }
    // 한 번은 새 주소로 다시 시도, 그래도 안 되면 오류 표시
    if (!this.retried && this.info) {
      this.retried = true;
      const t = this.v.currentTime, playing = !this.v.paused;
      API.get('/api/play?fresh=1&id=' + this.info.id).then(info => { this.info = info; this.infoAt = Date.now(); return this.startEngine(t); })
        .then(() => { if (playing) this.play(); }).catch(e => this.showErr(e.message));
      return;
    }
    this.showErr(msg);
  }

  async setQuality(q) {
    if (!this.info) return;
    if (this.isHls()) {
      if (q === 'auto') { this.prefQ = 'auto'; this.eng.setLevel(-1); this.toastIn('화질: 자동'); return; }
      const has = this.eng.levels.some(l => l.h === +q);
      if (has) { this.prefQ = q; this.pickHlsLevel(q); this.toastIn('화질: ' + q + 'p'); return; }
      // 다른 코덱 계열(4K 등)이 필요하면 다시 불러옴
    }
    const t = this.v.currentTime, playing = !this.v.paused;
    this.el.classList.add('loading');
    await this.startEngine(t, q);
    this.setupCaptions();
    if (playing) this.play();
    this.toastIn('화질: ' + (q === 'auto' ? '자동' : q + 'p'));
  }

  updQualityBadge() {
    const q = this.$('.b-set .q');
    const h = this.qHeight();
    q.style.display = h >= 720 ? '' : 'none';
    q.textContent = h >= 2160 ? '4K' : h >= 1440 ? 'QHD' : 'HD';
  }

  // ---- 실시간 방송 따라가기 ----
  liveSeg() { // 영상 조각 길이(초): 유튜브는 지연 '아주 짧게' 1초 · '짧게' 2초 · '보통' 5초 정도
    if (this.eng && this.eng.native && this.eng.td > 0) return this.eng.td; // 아이폰 재생기
    try { const h = this.eng && this.eng.hls; const lv = h && h.levels && h.levels[Math.max(0, h.currentLevel)]; const td = lv && lv.details && lv.details.targetduration; if (td > 0) return td; } catch (e) { }
    return 2;
  }
  liveBase(seg) {
    const m = S.liveMode || 'auto';
    if (m === 'stable') return Math.max(15, seg * 4);
    if (m === 'close') return Math.max(3, seg * 1.5);
    return seg <= 1.5 ? Math.max(3, seg * 3) : seg <= 2.5 ? Math.max(5, seg * 2.5) : Math.min(15, seg * 3);
  }
  liveTarget() { const seg = this.liveSeg(); return this.liveBase(seg) + ((this.lv && this.lv.extra) || 0); }
  liveJump() {
    const d = this.duration(); if (!d) return;
    const L = this.lv || (this.lv = {}); L.behind = false;
    if (L.rate) { this.v.playbackRate = 1; L.rate = false; }
    this.seek(Math.max(0, d - this.liveTarget()), false);
    if (this.v.paused) this.play();
  }
  liveCtl(d, t) {
    const v = this.v, L = this.lv || (this.lv = {}), now = performance.now();
    if (!d) return;
    const seg = this.liveSeg(), base = this.liveBase(seg);
    // 네트워크가 좋아지면 한 단계씩 다시 가깝게 (2분 동안 안 끊기고, 앞쪽에 넉넉히 받아 둔 경우)
    if (L.extra > 0 && (S.liveAdapt === false || (now - (L.lastStall || 0) > 120000 && now - (L.lastStep || 0) > 60000 && this.bufAhead() >= Math.min(base, 8) * 0.6))) {
      L.extra = S.liveAdapt === false ? 0 : Math.max(0, L.extra - Math.max(2, seg)); L.lastStep = now;
    }
    const target = base + (L.extra || 0), lat = d - t;
    const edge = lat <= target + 3;
    const b = this.$('.liveBadge');
    b.classList.toggle('edge', edge);
    const lbl = edge || S.liveLag === false ? '실시간' : '−' + Math.round(lat) + '초';
    if (b._l !== lbl) { b._l = lbl; b.innerHTML = '<i></i>' + lbl; b.title = edge ? '실시간' : '실제 방송보다 ' + Math.round(lat) + '초 늦음 · 누르면 따라잡기'; }
    // 되감기 없는 실시간(방송 창 몇 초): 멈췄다가 다시 틀면 창보다 뒤에서(받아 둔 것으로) 재생됨 → 빨리 감기로는 한참 걸리니 바로 지금 방송으로 (유튜브와 같음)
    const sp = this.liveSpan();
    if (sp && !sp.dvr && t < sp.a - 1.5 && !v.paused && !v.seeking && !this.holding && S.liveCatch !== false) {
      if (L.rate) { v.playbackRate = 1; L.rate = false; }
      L.behind = false; this.seek(Math.max(sp.a, sp.b - this.liveTarget()), false); return;
    }
    // 자동 따라잡기
    const userRate = !L.rate && v.playbackRate !== 1;
    if (S.liveCatch === false || L.behind || v.paused || v.seeking || v.readyState < 3 || userRate || this.holding || (L.lastStall && now - L.lastStall < 8000)) {
      if (L.rate && (S.liveCatch === false || L.behind || v.paused)) { v.playbackRate = 1; L.rate = false; }
      return;
    }
    if (lat > target + 30) { L.rate = false; v.playbackRate = 1; this.seek(Math.max(0, d - target), false); return; }
    if (lat > target + 3) { const r = lat > target + 10 ? 1.1 : 1.05; if (v.playbackRate !== r) { v.playbackRate = r; } L.rate = true; }
    else if (L.rate && lat <= target + 0.5) { v.playbackRate = 1; L.rate = false; }
  }
  // 재생 정보: 스크롤 없이 화면(조작 막대 위까지)에 다 들어가게. 넘치면 글자를 조금씩 줄임
  fitStats() {
    const box = this.$('.statsBox'); if (!box.classList.contains('on')) return;
    const H = this.el.clientHeight - box.offsetTop - 58, W = this.el.clientWidth - box.offsetLeft - 12;
    if (H <= 0 || W <= 0) return;
    const t = box.querySelector('.stT'), over = () => box.scrollHeight > H || box.scrollWidth > W;
    const top = this.mode === 'tile' ? 10.5 : 12;
    const fit = (min, cols) => {
      t.style.columnCount = cols; let fs = top; box.style.fontSize = fs + 'px';
      while (fs > min && over()) { fs -= 0.5; box.style.fontSize = fs + 'px'; }
      return !over();
    };
    // 한 줄로 10px 이상에 들어가면 그대로, 아니면 두 칸으로 나눠 더 크게, 그래도 안 되면 더 작게
    if (fit(10, 1)) return;
    if (W > 330 && fit(9, 2)) return;
    fit(7, 1);
  }
  liveStats() {
    if (!this.info || !this.info.live) return [];
    const d = this.duration(), L = this.lv || {}, seg = this.liveSeg(), base = this.liveBase(seg);
    const st = L.behind ? 'rewound' : L.rate ? `catching up ${this.v.playbackRate}x` : S.liveCatch === false ? 'catch-up off' : 'in sync';
    return [
      `Live delay  ${d ? (d - this.v.currentTime).toFixed(1) : '-'} s · target ${(base + (L.extra || 0)).toFixed(0)} s`,
      `Segment     ${seg} s`,
      `Live state  ${st}`,
    ];
  }
  bufAhead() { const v = this.v, b = v.buffered; for (let i = 0; i < b.length; i++) if (b.start(i) <= v.currentTime + 0.3 && b.end(i) > v.currentTime) return b.end(i) - v.currentTime; return 0; }
  // 영상 주소는 몇 시간 지나면 막힘: 오래 열어 둔 영상(멀티뷰 칸 등)은 재생 전에 새 주소로
  stale() {
    return !!(this.info && this.infoAt && !this.info.local && !(this.cur && this.cur.offline) && Date.now() - this.infoAt > 2 * 3600e3);
  }
  async refreshInfo(andPlay) {
    if (this._refreshing || !this.info) return; this._refreshing = true;
    const t = this.v.currentTime; this.el.classList.add('loading');
    try {
      const info = await API.get('/api/play?fresh=1&id=' + encodeURIComponent(this.info.id));
      this.info = info; this.infoAt = Date.now(); this.forceDash = false; this.retried = false;
      await this.startEngine(t);
      if (this.setupCaptions) this.setupCaptions();
      if (andPlay) this.play();
    } catch (e) { this.showErr(e.message); }
    finally { this._refreshing = false; }
  }
  play(auto) {
    if (this.stale()) { this.refreshInfo(true); return; }
    const p = this.v.play();
    if (p) p.then(() => this.el.classList.remove('needplay')).catch((e) => {
      if (e.name === 'NotAllowedError') { this.el.classList.add('needplay'); this.el.classList.remove('loading'); }
    });
  }
  pause() { this.v.pause(); }
  toggle() {
    const fl = !(document.documentElement.classList.contains('android') && this.mode === 'main'); // 폰: 가운데 ▶/❚❚ 버튼과 겹쳐 떨려 보여서 빼고
    if (this.v.paused || this.v.ended) { this.play(); if (fl) this.flash('play'); } else { this.pause(); if (fl) this.flash('pause'); }
  }
  seek(t, user = true) {
    if (!isFinite(t)) return;
    const d = this.duration();
    const L = this.liveSpan();
    if (L) t = Math.max(L.a, Math.min(t, L.b - 0.2)); // 실시간: 되감을 수 있는 범위 안으로 (앞을 넘으면 재생기가 '방송 창 뒤' 오류)
    else if (d) t = Math.max(0, Math.min(t, d - 0.2));
    if (user) this.userSeekAt = performance.now();
    if (user && this.info && this.info.live && d) { const L = this.lv || (this.lv = {}); L.behind = d - t > this.liveTarget() + 10; if (L.rate) { this.v.playbackRate = 1; L.rate = false; } }
    this.v.currentTime = t;
    this.ui();
  }
  duration() {
    if (this.info && this.info.live) { const s = this.v.seekable; return s.length ? s.end(s.length - 1) : 0; }
    return (this.eng && this.eng.duration) || (this.info && this.info.duration) || this.v.duration || 0;
  }
  // 실시간: 되감을 수 있는 범위 a~b (b = 실시간). 범위의 시작은 0이 아니라 방송과 함께 앞으로 감.
  // 1분이 안 되면(유튜브 초저지연은 3초 남짓) 되감기 없는 방송 → 막대는 꽉 채우고 막대로 옮기지 않음 (유튜브와 같음)
  liveSpan() {
    if (!(this.info && this.info.live)) return null;
    const s = this.v.seekable; if (!s.length) return null;
    const a = s.start(0), b = s.end(s.length - 1);
    return { a, b, dvr: b - a >= 60 };
  }
  frac(t) { // 시간 → 막대 위 위치(0~1)
    const L = this.liveSpan();
    if (L) return L.dvr ? Math.max(0, Math.min(1, (t - L.a) / (L.b - L.a))) : 1;
    if (this.info && this.info.live) return 0;
    const d = this.duration(); return d ? Math.max(0, Math.min(1, t / d)) : 0;
  }
  timeAt(f) { // 막대 위 위치 → 시간
    const L = this.liveSpan();
    if (L) return L.dvr ? L.a + f * (L.b - L.a) : L.b;
    return f * this.duration();
  }
  setMuted(m) { this.v.muted = m; this.updVol(); }
  stop() {
    if (this.yw) this.stopYwin();
    if (this.netHolding) { this.netHolding = false; clearTimeout(this.netHoldT); }
    this.loadSeq = (this.loadSeq || 0) + 1;
    clearTimeout(this.previewT); this.previewT = null;
    // 재생 중에 끊으면 이어폰에서 '지지직' → 소리를 먼저 줄이고·멈춘 뒤 잠깐 있다가 정리
    if (this._td) this._td();
    const v = this.v, eng = this.eng; this.eng = null;
    const teardown = () => {
      if (this._td !== teardown) return;
      this._td = null; clearTimeout(tdT);
      if (eng) eng.destroy();
      v.querySelectorAll('track').forEach(t => t.remove());
      v.removeAttribute('src'); try { v.load(); } catch (e) { }
      if (soft) v.muted = wasMuted;
      this.updVol(); // 안드로이드 재생기를 거치면 음소거 아이콘이 그대로 남는 일이 있어 다시 맞춤
    };
    const soft = !v.paused && !v.muted, wasMuted = v.muted;
    let tdT = 0;
    this._td = teardown;
    if (soft) {
      let ramp = false;
      try { if (this.gain && this.actx && this.actx.state === 'running') { this.gain.gain.setTargetAtTime(0, this.actx.currentTime, 0.015); ramp = true; } } catch (e) { }
      const hush = () => { if (this._td === teardown) { v.muted = true; v.pause(); } };
      if (ramp) setTimeout(hush, 60); else hush();
      tdT = setTimeout(teardown, ramp ? 160 : 120);
    } else teardown();
    this.retried = false;
    this.el.classList.add('paused');
  }
  destroy() { this.stop(); clearInterval(this.statsTimer); clearInterval(this._sw); this.el.remove(); }

  // ---------- 자막 ----------
  setupCaptions(force) {
    this.v.querySelectorAll('track').forEach(t => t.remove());
    const caps = (this.info && this.info.captions) || [];
    if (this.mode !== 'main' && !this.o.capsOK) return; // 쇼츠는 작은 플레이어지만 자막 씀
    let c = null;
    if (force !== undefined) c = force;
    else if (this.info && this.info.local && caps.length && !this.localCapOff) c = caps.find(x => x.lang === (S.captionLang || 'ko')) || caps[0];   // 내 동영상: 자막 파일이 있으면 켬
    else if (S.captions) {
      const L = S.captionLang || 'ko';
      c = caps.find(x => !x.auto && x.lang === L) || caps.find(x => !x.auto && x.lang.startsWith(L)) ||
        caps.find(x => x.auto && x.lang === L + '-orig') || caps.find(x => x.auto && x.lang === L) || null;
    }
    this.capCur = c;
    this.$('.b-cc') && this.$('.b-cc').classList.toggle('on', !!c);
    if (!c) return;
    const tr = document.createElement('track');
    tr.kind = 'subtitles'; tr.src = c.url; tr.srclang = c.lang.split('-')[0]; tr.label = c.name; tr.default = true;
    this.v.appendChild(tr);
    this.capOnly(tr);
    tr.addEventListener('load', () => { tr.track.mode = 'showing'; this.capOnly(tr); });
    tr.addEventListener('error', () => this.toastIn('자막을 불러오지 못했습니다'));
    setTimeout(() => { if (tr.track) tr.track.mode = 'showing'; }, 50);
  }
  // 우리가 고른 자막 하나만 보이게: 재생기가 따로 만든 자막 줄(유튜브 자막 묶음·방송 자막)이 함께 'showing'이면 겹쳐 보임
  capOnly(tr) {
    const v = this.v, mine = tr && tr.track;
    for (const t of v.textTracks) if (t !== mine && t.mode === 'showing') t.mode = 'disabled';
    if (!v._capGuard) { v._capGuard = true; v.textTracks.addEventListener('addtrack', (e) => { const cur = v.querySelector('track'); if (e.track && (!cur || e.track !== cur.track)) e.track.mode = 'disabled'; }); }
  }
  toggleCaptions() {
    if (this.fr) { this._frCC = !this._frCC; this.fr.captions(this._frCC); this.toastIn(this._frCC ? '자막 켬 (유튜브 플레이어)' : '자막 끔'); return; }
    const caps = (this.info && this.info.captions) || [];
    if (!caps.length) { this.toastIn('자막이 없는 영상입니다'); return; }
    if (this.capCur) { this.setupCaptions(null); S.captions = false; if (this.info && this.info.local) this.localCapOff = true; this.toastIn('자막 끔'); }
    else {
      S.captions = true; this.setupCaptions();
      if (!this.capCur) this.setupCaptions(caps[0]);
      this.toastIn('자막: ' + (this.capCur ? this.capCur.name : ''));
    }
    saveSettings({ captions: S.captions });
  }

  // ---------- 협찬 건너뛰기 ----------
  async loadSponsor(id, seq) {
    try {
      const segs = await API.get('/api/sponsor?id=' + id);
      if (seq !== this.loadSeq) return;
      const cats = S.sponsorCats || ['sponsor'];
      this.sponsor = segs.filter(s => cats.includes(s.cat)).map(s => ({ start: +s.start, end: +s.end, cat: s.cat }));
      this.renderRail();
    } catch (e) { }
  }
  checkSponsor(t) {
    if (!this.sponsor.length || this.v.paused) return;
    const recentUserSeek = this.userSeekAt && performance.now() - this.userSeekAt < 1200;
    for (let i = 0; i < this.sponsor.length; i++) {
      const s = this.sponsor[i];
      if (t >= s.start && t < s.end - 0.4) {
        if (this.skipped.has(i)) return;
        if (recentUserSeek) { this.skipped.add(i); return; }
        this.skipped.add(i);
        const back = t;
        this.seek(s.end, false);
        const b = this.$('.skipBtn');
        b.querySelector('span').textContent = `${SB_NAMES[s.cat] || '구간'} 건너뜀 · 되돌리기`;
        b.classList.add('on');
        b.onclick = (e) => { e.stopPropagation(); this.seek(back); b.classList.remove('on'); };
        clearTimeout(this.skipT); this.skipT = setTimeout(() => b.classList.remove('on'), 5000);
        return;
      }
    }
  }

  // ---------- 화면 조작 ----------
  bindUI() {
    const v = this.v, el = this.el, $ = this.$;
    const vr = $('.volr');
    vr.value = v.volume;
    const ev = (n, f) => v.addEventListener(n, f);
    ev('play', () => { this.hideEnd(); if (this.mode === 'main' && navigator.mediaSession) navigator.mediaSession.playbackState = 'playing'; el.classList.remove('paused', 'needplay'); this.setIcon('.b-play', 'pause'); this.setIcon('.m-play', 'pause'); this.ui(); this.o.onState && this.o.onState('play'); });
    ev('pause', () => { if (this.mode === 'main' && navigator.mediaSession) navigator.mediaSession.playbackState = 'paused'; el.classList.add('paused'); this.setIcon('.b-play', 'play'); this.setIcon('.m-play', 'play'); this.ui(); this.o.onState && this.o.onState('pause'); });
    ev('playing', () => {
      el.classList.remove('loading'); $('.poster').classList.add('off'); clearTimeout(this.netWaitT);
      if (this.netHolding) { this.netHolding = false; clearTimeout(this.netHoldT); this.toastIn('다시 연결됐어요', 1500); }
    });
    ev('loadeddata', () => { $('.poster').classList.add('off'); });
    ev('waiting', () => {
      el.classList.add('loading');
      // 6초 넘게 멈춰 있으면 인터넷이 끊긴 건지 확인해서 알려 줌 (보관본·내 동영상 제외)
      clearTimeout(this.netWaitT);
      this.netWaitT = setTimeout(async () => {
        if (v.readyState >= 3 || v.paused || this.netHolding || !this.info || this.info.local || (this.cur && this.cur.offline)) return;
        if (!(await this.netOk())) this.netHold(v.currentTime, true, false);
      }, 6000);
      if (v.seeking || (this.userSeekAt && performance.now() - this.userSeekAt < 2000)) return;
      const now = performance.now();
      this.stalls = this.stalls.filter(x => now - x < 30000); this.stalls.push(now);
      if (this.stalls.length >= 3 && (this.prefQ === 'auto' || !this.prefQ) && this.cur && !this.cur.compat && !this.isHls()) {
        const lower = (this.vlist || []).filter(f => Engine.shortSide(f) < Engine.shortSide(this.cur)).sort((a, b) => Engine.shortSide(b) - Engine.shortSide(a))[0];
        if (lower) { this.stalls = []; this.setQuality(String(Engine.shortSide(lower))).then(() => { this.prefQ = 'auto'; }); this.toastIn('끊김이 있어 화질을 낮췄습니다'); }
      }
    });
    ev('canplay', () => el.classList.remove('loading'));
    ev('seeked', () => { if (v.readyState >= 3) el.classList.remove('loading'); if (!v.ended && v.currentTime < (v.duration || 1e9) - 1) this.hideEnd(); });
    ev('timeupdate', () => this.tick());
    ev('progress', () => this.tickBuf());
    ev('durationchange', () => this.tick());
    ev('volumechange', () => this.updVol());
    ev('ratechange', () => { if (this.lv && this.lv.rate || (this.lv && this.lv.wasRate)) { this.lv.wasRate = !!this.lv.rate; return; } if (this.mode === 'main' && !this.holding && Date.now() - (this.holdEndAt || 0) > 600) this.toastIn(v.playbackRate + 'x'); });
    ev('ended', () => { this.o.onEnded && this.o.onEnded(); });
    ev('error', () => { if (v.error && this.eng && !(this.eng instanceof Engine.Progressive) && !this.isHls()) this.engFail('재생 오류 (' + (v.error.message || v.error.code) + ')'); });

    // 클릭·더블클릭
    let clickT = null;
    const isCtrl = (e) => e.target.closest('.ctrl,.menu,.skipBtn,.nextOv,.endOv.on,.err,.bigplay,.mctr .mc');
    // 터치(폰·태블릿): 한 번 누르면 조작 막대만 보이기/숨기기, 양쪽을 두 번 누르면 10초 이동 (재생은 ▶ 버튼으로)
    el.addEventListener('pointerdown', (e) => {
      if (e.pointerType !== 'touch') return;
      this.touchAt = Date.now(); this.touchTap = true;
      this.wasUI = el.classList.contains('ui');
      // 누르고 있으면 2배속 (손을 떼면 원래 속도로)
      clearTimeout(this.holdT);
      if (this.mode === 'main' && !isCtrl(e)) {
        this.holdXY = [e.clientX, e.clientY];
        this.holdT = setTimeout(() => {
          if (v.paused || this.holding) return;
          this.holding = true; this.holdRate = v.playbackRate; v.playbackRate = 2;
          el.classList.add('holding'); el.classList.remove('ui');
        }, 480);
      }
    }, true);
    const holdEnd = () => {
      clearTimeout(this.holdT);
      if (!this.holding) return;
      this.holding = false; this.holdEndAt = Date.now(); v.playbackRate = this.holdRate || 1; el.classList.remove('holding');
      this.skipTap = true; // 손을 뗄 때 생기는 누름은 무시
    };
    el.addEventListener('pointermove', (e) => { if (e.pointerType === 'touch' && this.holdXY && !this.holding && Math.hypot(e.clientX - this.holdXY[0], e.clientY - this.holdXY[1]) > 14) clearTimeout(this.holdT); });
    el.addEventListener('pointerup', holdEnd); el.addEventListener('pointercancel', holdEnd);
    el.addEventListener('contextmenu', (e) => { if (Date.now() - (this.touchAt || 0) < 2000) e.preventDefault(); });
    el.addEventListener('click', (e) => {
      if (isCtrl(e)) return;
      if (this.mode === 'tile') { this.ui(); this.o.onClick && this.o.onClick(); return; }
      if (this.o.onClickMini && this.o.onClickMini(e, this.touchTap)) { this.touchTap = false; this.skipTap = false; return; }
      if (this.skipTap) { this.skipTap = false; this.touchTap = false; return; }
      if (this.touchTap) { this.touchTap = false; this.touchTapAt(e); return; }
      clearTimeout(clickT);
      clickT = setTimeout(() => this.toggle(), 200);
    });
    el.addEventListener('dblclick', (e) => {
      if (isCtrl(e)) return;
      if (Date.now() - (this.touchAt || 0) < 1000) return; // 터치는 touchTapAt 에서
      clearTimeout(clickT);
      if (this.o.isDocked && this.o.isDocked()) return; // 구석의 작은 화면: 두 번 클릭 = 크기 바꾸기 (Watch 에서)
      if (this.mode === 'tile' && this.o.onDbl) { this.o.onDbl(); return; }
      this.toggleFS();
    });
    $('.bigplay').addEventListener('click', (e) => { e.stopPropagation(); this.play(); });
    $('.aoBack').addEventListener('click', (e) => { e.stopPropagation(); this.toggleAudioOnly(); });
    el.addEventListener('mousemove', () => { if (Date.now() - (this.touchAt || 0) > 1000) this.ui(); });
    el.addEventListener('mouseleave', () => { if (Date.now() - (this.touchAt || 0) < 1500) return; if (!v.paused && !this.menuOpen) { el.classList.remove('ui'); } });

    $('.b-play').onclick = () => this.toggle();
    // 폰·태블릿: 화면 가운데 ⏮ ▶ ⏭
    const mp = $('.m-play'); if (mp) {
      const keep = (e) => { e.stopPropagation(); this.ui(); };
      mp.onclick = (e) => { keep(e); this.toggle(); };
      // 이전·다음: 누르면 조작 막대를 숨기고 바로 넘어감 (넘어가는 동안 큰 ⏭ 아이콘이 남아 보이지 않게)
      const go = (e, fn) => { e.stopPropagation(); this.el.classList.remove('ui'); clearTimeout(this.uiT); fn(); };
      $('.m-next').onclick = (e) => go(e, () => this.goNext());
      $('.m-prev').onclick = (e) => { if (e.currentTarget.classList.contains('dis') && this.stepMarks().length < 2) { e.stopPropagation(); return; } go(e, () => this.goPrev()); };
    }
    const nb = $('.b-next'); if (nb) nb.onclick = () => this.goNext();
    const pb0 = $('.b-prev'); if (pb0) pb0.onclick = (e) => { if (pb0.classList.contains('dis') && this.stepMarks().length < 2) return; this.goPrev(); };
    $('.b-mute').onclick = () => {
      if (this.o.onMuteClick) { this.o.onMuteClick(); return; }
      if (v.muted || v.volume === 0) { v.muted = false; if (v.volume === 0) v.volume = 0.5; } else v.muted = true;
    };
    vr.oninput = () => { v.volume = +vr.value; v.muted = +vr.value === 0; if (this.mode === 'main') { S.volume = v.volume; saveSettingsLater({ volume: v.volume }); } if (this.o.onVolume) this.o.onVolume(); };
    $('.b-fs').onclick = () => this.toggleFS();
    const pb = $('.b-pip'); if (pb) pb.onclick = () => this.togglePiP();
    const db = $('.b-deck'); if (db) db.onclick = (e) => { e.stopPropagation(); if (typeof Watch !== 'undefined' && Watch.player === this) Watch.addToDeck(); };
    // PIP 작은 창이 닫힐 때: [탭으로 돌아가기]면 영상은 계속 재생 중 → 메인 창을 앞으로 + 영상 화면으로
    // (✕로 닫으면 브라우저가 영상을 멈춤 → 아무것도 안 함)
    if (this.mode === 'main' && !window.TDAndroid) v.addEventListener('leavepictureinpicture', () => {
      setTimeout(() => {
        if (this.v.paused || this.v.ended) return;
        try { fetch('/api/front', { method: 'POST' }); } catch (e) { }
        window.focus();
        if (this.o.onPipBack) this.o.onPipBack();
      }, 150);
    });
    const tb = $('.b-theater'); if (tb) tb.onclick = () => this.o.onTheater && this.o.onTheater();
    const cb = $('.b-cc'); if (cb) cb.onclick = () => this.toggleCaptions();
    // TubeDeck 모드: 영상 칸 밖(아래) 줄에 [브라우저 모드] 단추 (watch.js 가 칸 옆에 붙임)
    if (this.mode === 'main') {
      const tb = this.tdBar = document.createElement('div'); tb.className = 'tdBar';
      tb.innerHTML = `<span class="tdT">TubeDeck 모드</span><div class="cflex"></div><button class="bmb td-pip" title="작은 창 (PIP)">${ic('pip')}</button><button class="bmb td-fs" title="전체보기">${ic('fullscreen')}</button><button class="bmb mdBtn md-bm" title="앱 전체를 브라우저 모드(유튜브 플레이어, 광고 차단)로">${ic('swap')}<span>브라우저</span></button>`;
      tb.querySelector('.md-bm').onclick = (e) => { e.stopPropagation(); setPlayMode(true); };
      tb.querySelector('.td-pip').onclick = (e) => { e.stopPropagation(); this.togglePiP(); };
      tb.querySelector('.td-fs').onclick = (e) => { e.stopPropagation(); this.toggleFS(); };
    }
    $('.b-set').onclick = (e) => { e.stopPropagation(); if (this.menuOpen) this.closeMenu(); else this.openMenu('root'); };   // 한 번 더 누르면 닫힘
    // 브라우저 모드: 유튜브 플레이어와 겹치지 않는 TubeDeck 줄 (누른 것이 재생 칸의 클릭·두 번 클릭으로 넘어가지 않게)
    {
      const bar = $('.bmBar');
      for (const t of ['click', 'dblclick', 'pointerdown', 'mousedown', 'wheel', 'touchstart']) bar.addEventListener(t, (e) => e.stopPropagation(), { passive: t === 'wheel' || t === 'touchstart' });
      const on = (s, fn) => { const b = $(s); if (b) b.onclick = (e) => { e.stopPropagation(); fn(); }; };
      on('.bm-prev', () => this.goPrev());
      on('.bm-next', () => this.goNext());
      on('.bm-menu', () => { if (this.menuOpen) this.closeMenu(); else this.openMenu('root'); });
      on('.bm-td', () => setPlayMode(false));
      on('.bm-fs', () => this.toggleFS());
      on('.bm-aud', (e) => this.audMenu(e));
      on('.bm-pip', () => this.togglePiP());
      on('.bm-x', () => { if (typeof IosFS !== 'undefined' && IosFS.el) IosFS.set(null); });
      on('.bm-rot', () => { try { webkit.messageHandlers.td.postMessage({ m: 'rotate', a: [] }); } catch (x) { } setTimeout(() => dispatchEvent(new Event('resize')), 400); });
      on('.bm-pp', () => { if (this.v.paused) this.v.play(); else this.v.pause(); });
      // 유튜브 화면(아이폰) 재생 상태 → 줄의 재생 단추·시간·진행 막대
      const sk = $('.bm-sk'), tm = $('.bm-tm'), pp = $('.bm-pp');
      let skDrag = false;
      sk.addEventListener('input', () => { skDrag = true; const d = this.v.duration; if (d > 0) tm.textContent = fmtTime(d * sk.value / 1000) + ' / ' + fmtTime(d); });
      sk.addEventListener('change', () => { skDrag = false; const d = this.v.duration; if (d > 0) this.v.currentTime = d * sk.value / 1000; });
      const upd = () => {
        if (!this.yw) return;
        const d = this.v.duration, t = this.v.currentTime || 0;
        if (!skDrag) { sk.value = d > 0 ? Math.round(t / d * 1000) : 0; tm.textContent = fmtTime(t) + (d > 0 ? ' / ' + fmtTime(d) : ''); }
        pp.innerHTML = ic(this.v.paused ? 'play' : 'pause');
      };
      for (const ev of ['timeupdate', 'play', 'pause', 'durationchange', 'loadedmetadata']) this.vr.addEventListener(ev, upd);
    }
    $('.liveBadge').onclick = () => this.liveJump();
    const rb = $('.b-rec'); if (rb) {
      rb.onclick = (e) => { e.stopPropagation(); this.recToggle(); };
      $('.recOv').onclick = (e) => { e.stopPropagation(); if (e.target.closest('.rx')) this.recCancel(); else this.recToggle(); };
      document.addEventListener('recchange', () => this.recUI());
    }
    v.addEventListener('seeking', () => { if (this.lv) this.lv.seekAt = performance.now(); });
    // 실시간 방송: 끊김(버퍼링) 기록 → 자동 조정
    v.addEventListener('waiting', () => {
      if (!this.info || !this.info.live || v.paused || v.seeking || v.currentTime < 3) return;
      const L = this.lv || (this.lv = {}); const now = performance.now();
      if (L.seekAt && now - L.seekAt < 3000) return; // 옮긴 직후 잠깐 기다리는 건 끊김이 아님
      L.lastStall = now; if (L.rate) { v.playbackRate = 1; L.rate = false; }
      L.stalls = (L.stalls || []).filter(x => now - x < 60000); L.stalls.push(now);
      if (S.liveAdapt !== false && L.stalls.length >= 2) {
        const seg = this.liveSeg(), step = Math.max(2, seg), base = this.liveBase(seg);
        const max = Math.max(0, Math.min(30, base + 15) - base);
        if ((L.extra || 0) < max) {
          L.extra = Math.min(max, (L.extra || 0) + step); L.lastStep = now; L.stalls = [];
          if (this.mode === 'main') this.toastIn('네트워크가 느려 조금 뒤에서 재생해요', 2000);
        }
      }
    });
    $('.chapName').onclick = () => this.o.onChapters && this.o.onChapters();
    document.addEventListener('fullscreenchange', () => {
      const fs = document.fullscreenElement === el;
      el.classList.toggle('fs', fs);
      this.setIcon('.b-fs', fs ? 'fullscreenExit' : 'fullscreen');
      if (fs) this.ui(); else el.classList.remove('nocursor');
    });

    // 진행 막대
    const pg = $('.prog2'), rail = $('.rail'), tip = $('.ptip');
    const posOf = (e) => { const r = rail.getBoundingClientRect(); return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)); };
    const showTip = (f) => {
      const L = this.liveSpan(), t = this.timeAt(f);
      tip.innerHTML = this.sbHTML(t) + (L ? (L.dvr ? '-' + fmtTime(L.b - t) : '실시간') : fmtTime(t));
      const r = rail.getBoundingClientRect(), w = tip.offsetWidth || 60;
      // 앱 안 작은 재생 창: 창이 낮아 미리보기가 창 밖으로 잘림 → 창 위로 띄워서 (화면 기준 위치)
      // (재생 칸은 container-type:size 라 그 안에서는 화면 기준으로 못 띄움 → 미리보기를 잠시 body 로 옮김)
      const fx = !!this.el.closest('#dock'); tip.classList.toggle('fx', fx);
      if (fx && tip.parentElement !== document.body) document.body.appendChild(tip);
      if (!fx && tip.parentElement !== pg) pg.appendChild(tip);
      tip.style.display = fx ? 'block' : '';
      if (fx) { tip.style.left = Math.max(w / 2 + 4, Math.min(innerWidth - w / 2 - 4, r.left + f * r.width)) + 'px'; tip.style.top = (r.top - 10) + 'px'; }
      else { tip.style.top = ''; tip.style.left = Math.max(w / 2, Math.min(r.width - w / 2, f * r.width)) + 'px'; }
      $('.hoverbar').style.width = f * 100 + '%';
    };
    const hideTip = () => { if (tip.classList.contains('fx')) tip.style.display = 'none'; };
    pg.addEventListener('mousemove', (e) => showTip(posOf(e)));
    pg.addEventListener('mouseleave', () => { if (!this.dragging) hideTip(); });
    pg.addEventListener('pointerdown', (e) => {
      if (e.button !== 0) return;
      e.stopPropagation();
      pg.setPointerCapture(e.pointerId); pg.classList.add('drag'); this.dragging = true;
      const mv = (ev2) => { const f = posOf(ev2); showTip(f); this.drawPlayed(this.frac(this.timeAt(f))); };
      const up = (ev2) => {
        pg.removeEventListener('pointermove', mv); pg.removeEventListener('pointerup', up); pg.removeEventListener('pointercancel', up);
        pg.classList.remove('drag'); this.dragging = false; hideTip();
        const L = this.liveSpan();
        if (L && !L.dvr) { if (L.b - this.v.currentTime > this.liveTarget() + 3) this.liveJump(); return; } // 되감기 없는 실시간: 늦었을 때만 따라잡기
        this.seek(this.timeAt(posOf(ev2)));
      };
      pg.addEventListener('pointermove', mv); pg.addEventListener('pointerup', up); pg.addEventListener('pointercancel', up);
      mv(e);
    });
    pg.addEventListener('click', e => e.stopPropagation());
    // TV 리모컨: 막대를 고르면 ←/→ 로 위치 옮기기 (누르고 있으면 점점 크게), 손을 떼고 잠시 뒤 또는 확인에 이동
    let tvT = null, tvAt = null, tvN = 0;
    const tvGo = () => { clearTimeout(tvT); tvT = null; if (tvAt == null) return; const t = tvAt; tvAt = null; tvN = 0; pg.classList.remove('drag'); this.dragging = false; hideTip(); this.seek(t); };
    pg._tvKey = (k, rep) => {
      if (k === 'ok') { if (tvAt != null) tvGo(); else if (this.v.paused) this.v.play(); else this.v.pause(); return; }
      const L = this.liveSpan(); if (L && !L.dvr) return;
      const d = this.v.duration; if (!isFinite(d) || d <= 0) return;
      if (tvAt == null) { tvAt = this.v.currentTime; tvN = 0; }
      tvN = rep ? tvN + 1 : 0;
      const step = Math.max(10, d / 200) * (tvN > 20 ? 6 : tvN > 8 ? 3 : 1);
      tvAt = Math.max(0, Math.min(d - 1, tvAt + (k === 'left' ? -step : step)));
      this.dragging = true; pg.classList.add('drag'); showTip(this.frac(tvAt)); this.drawPlayed(this.frac(tvAt));
      this.el.dispatchEvent(new MouseEvent('mousemove', { bubbles: true })); // 조작 막대 숨지 않게
      clearTimeout(tvT); tvT = setTimeout(tvGo, 700);
    };
    pg._tvLeave = () => tvGo();

    // 휠로 볼륨 (멀티뷰 칸은 제외)
    if (this.mode === 'main') el.addEventListener('wheel', (e) => {
      if (!document.fullscreenElement) return;
      e.preventDefault(); v.muted = false;
      v.volume = Math.max(0, Math.min(1, v.volume + (e.deltaY < 0 ? 0.05 : -0.05)));
      S.volume = v.volume; saveSettingsLater({ volume: v.volume });
      this.toastIn('볼륨 ' + Math.round(v.volume * 100) + '%');
    }, { passive: false });

    document.addEventListener('click', (e) => { if (this.menuOpen && !e.target.closest('.menu')) this.closeMenu(); });
    document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && this.menuOpen) { this.closeMenu(); e.stopPropagation(); } }, true);
  }

  setIcon(sel, name) { const b = this.$(sel); if (b) b.innerHTML = ic(name) + (b.querySelector('.q') ? b.querySelector('.q').outerHTML : ''); }
  updVol() {
    const v = this.v;
    const name = v.muted || v.volume === 0 ? 'volOff' : v.volume < 0.5 ? 'volLow' : 'volHigh';
    this.setIcon('.b-mute', name);
    const vr = this.$('.volr'); vr.value = v.muted ? 0 : v.volume;
    vr.style.background = `linear-gradient(90deg,#fff ${vr.value * 100}%,#ffffff44 ${vr.value * 100}%)`;
  }
  touchTapAt(e) {
    const el = this.el, v = this.v, r = el.getBoundingClientRect(), now = Date.now();
    const x = (e.clientX - r.left) / Math.max(1, r.width), side = x < 0.35 ? -1 : x > 0.65 ? 1 : 0;
    const lt = this.lastTap;
    this.lastTap = { t: now, side };
    if (side && lt && now - lt.t < 330 && lt.side === side && v.duration) {
      this.seek(Math.min(Math.max(0, v.currentTime + side * 10), v.duration - 0.5));
      this.toastIn(side < 0 ? '◀◀ 10초' : '10초 ▶▶');
      return;
    }
    if (this.wasUI && !v.paused && !this.menuOpen) { el.classList.remove('ui'); clearTimeout(this.uiT); }
    else this.ui();
  }
  // 이전 영상이 없으면 흐리게 (재생목록의 앞 영상 또는 이번에 보던 앞 영상)
  updPrev() {
    const has = !!(this.o.hasPrev && this.o.hasPrev()) || this.stepMarks().length >= 2;   // 구간·챕터가 있으면 이전 곡으로 (12-20 사용자: "다음곡 이전곡이 있는데도 컨트롤이 비활성화")
    this.el.querySelectorAll('.m-prev,.b-prev').forEach(b => b.classList.toggle('dis', !has));
  }
  ui() {
    this.updPrev();
    this.el.classList.add('ui'); this.el.classList.remove('nocursor');
    clearTimeout(this.uiT);
    const tileA = this.mode === 'tile' && window.TDAndroid; // 폰 멀티뷰 칸: 멈춰 있어도 3초 뒤 숨김 (위쪽 버튼과 같이)
    let kept = 0;
    const hide = () => {
      // TV 리모컨 커서(.tvf)가 재생 칸 안의 버튼(조작 막대·진행 막대 등)에 있는 동안은 숨기지 않음: 숨으면 커서가 안 보인 채 보이지 않는 버튼이 눌렸음
      // 리모컨을 8초 넘게 안 만지면 커서 테두리를 풀고 숨김 (전체 화면에서 막대가 계속 남지 않게. 다음 키를 누르면 같은 버튼에 다시 나타남)
      const tf = this.el.querySelector('.tvf');
      if (tf) { if (kept++ < 6) { this.uiT = setTimeout(hide, 1000); return; } tf.classList.remove('tvf'); }
      if (this.el.querySelector('.bmBar:hover')) { this.uiT = setTimeout(hide, 1000); return; } // TubeDeck 줄 위에 마우스가 있으면 그대로 (누르려는 순간 사라지지 않게)
      if ((!this.v.paused || tileA) && !this.menuOpen && !this.dragging) this.el.classList.remove('ui');
      // 전체 화면(또는 폰 리모컨의 극장·전체 화면)에서는 마우스를 잠시 안 움직이면 포인터를 숨김 (일시정지 중에도)
      const full = document.fullscreenElement === this.el || (this.mode !== 'tile' && document.body.classList.contains('rcFill'));
      // 작은 화면도 재생 중이면 영상 위 포인터를 숨김 (12-26 사용자)
      if ((full || !this.v.paused) && !this.menuOpen && !this.dragging) this.el.classList.add('nocursor');
    };
    this.uiT = setTimeout(hide, tileA ? 3000 : this.mode === 'tile' ? 1800 : 2600);
  }
  flash(name, force) {
    if (this.mode === 'tile' && !force) return;
    const f = this.$('.flash'); f.innerHTML = ic(name); f.classList.remove('go'); void f.offsetWidth; f.classList.add('go');
  }
  toastIn(msg, ms = 1600) {
    const t = this.$('.toastIn'); t.textContent = msg; t.classList.add('on');
    clearTimeout(this.toastT); this.toastT = setTimeout(() => t.classList.remove('on'), ms);
  }
  showErr(msg, retry, tdBtn) {
    this.el.classList.remove('loading');
    const e = this.$('.err'); e.classList.add('on');
    e.querySelector('.em').textContent = msg || '재생할 수 없습니다';
    const a = e.querySelector('.ea'); a.innerHTML = '';
    if (tdBtn && this.mode === 'main') { // 브라우저 모드에서 못 튼 영상: 사용자가 고르면 앱 전체를 TubeDeck 모드로
      const tb = document.createElement('button'); tb.className = 'btn sm'; tb.textContent = 'TubeDeck 모드로 보기';
      tb.onclick = (ev) => { ev.stopPropagation(); setPlayMode(false); };
      a.appendChild(tb);
    }
    if (this.meta) {
      const b = document.createElement('button'); b.className = 'btn sm'; b.innerHTML = ic('refresh') + '다시 시도';
      b.onclick = (ev) => { ev.stopPropagation(); this.load(this.meta, { start: this.v.currentTime || 0 }); };
      a.appendChild(b);
      if (/로그인 정보 함께 보내기/.test(msg || '')) {   // 꺼 두었을 때: 켜고 바로 다시
        const lb = document.createElement('button'); lb.className = 'btn sm'; lb.innerHTML = ic('lock') + '로그인 정보 함께 보내기 켜고 다시';
        lb.onclick = async (ev) => { ev.stopPropagation(); await saveSettings({ loginSend: true }); this.load(this.meta, { start: this.v.currentTime || 0 }); };
        a.appendChild(lb);
      }
    }
  }
  // 채널 회원 전용 영상: 유튜브처럼 안내 + 유튜브에서 가입·보기 (결제는 유튜브에서만)
  showMembers(m, id) {
    this.el.classList.remove('loading');
    if (this.o.onMembers) this.o.onMembers(m, id);
    const e = this.$('.err'); e.classList.add('on', 'members');
    e.querySelector('.em').innerHTML = `<div class="mbr">${m.thumb ? `<img src="${esc(m.thumb)}">` : ''}<div><b>${esc(m.title || '회원 전용 콘텐츠')}</b><span>${esc(m.desc || '')}</span></div></div>`;
    const a = e.querySelector('.ea'); a.innerHTML = '';
    const b = document.createElement('button'); b.className = 'btn sm white';
    b.innerHTML = ic('open') + (window.TDAndroid ? '유튜브 앱에서 보기·가입' : '유튜브에서 보기·가입');
    b.onclick = (ev) => { ev.stopPropagation(); window.open('https://www.youtube.com/watch?v=' + id + '&tdext=1', '_blank'); /* tdext: 앱이 TubeDeck 으로 돌리지 않고 유튜브로 */ };
    a.appendChild(b);
    // 안드로이드: 유튜브 앱에서만 · PC 로그인 안 함: 멤버십 계정으로 로그인하면 여기서도 · PC 로그인했는데 안 됨: 엔진이 알려 준 이유
    const android = !!(window.TDAndroid || m.android);
    if (!android && !m.loggedIn && typeof Login !== 'undefined') {
      const lb = document.createElement('button'); lb.className = 'btn sm';
      lb.innerHTML = ic('user') + '로그인'; lb.onclick = (ev) => { ev.stopPropagation(); Login.open(); };
      a.appendChild(lb);
    }
    const n = document.createElement('div'); n.className = 'mbrNote';
    n.textContent = android ? '회원 전용 영상은 유튜브 앱에서만 볼 수 있어요. 위 버튼을 누르면 유튜브 앱에서 바로 열려요.'
      : m.note ? m.note
      : m.loggedIn ? '멤버십 가입과 결제는 유튜브에서 해 주세요.'
      : '이 채널 멤버십에 가입한 계정으로 TubeDeck에 로그인하면 여기서도 볼 수 있어요. 가입과 결제는 유튜브에서 해 주세요.';
    a.appendChild(n);
  }
  hideErr() { const e = this.$('.err'); e.classList.remove('on', 'members'); }
  // 안드로이드 재생기를 쓸지: 설정(영상 보기 화면 전체 / 전체 화면만 / 안 씀)에 따라
  tvnWant() {
    if (!this.o.tvn || this.noTvn || !window.TVNV || !TVNV.can({ tvn: true })) return false;
    const m = TVNV.mode();
    return m === 'all' || (m === 'fs' && !!this.fsOn);
  }
  // 전체 화면만 쓰는 설정: 전체 화면으로 키우거나 줄일 때 같은 자리에서 재생기를 바꿈
  async tvnSwitch() {
    if (!this.info || !this.o.tvn) return;
    const want = this.tvnWant(), cur = !!(this.eng && this.eng.tvn);
    if (want === cur || !this.isHls()) return;
    const t = this.v.currentTime, playing = !this.v.paused;
    this.el.classList.add('loading');
    try { await this.startEngine(t); this.applyGain(); if (playing) this.play(); } catch (e) { }
  }
  fsCb(fs) { if (this.yw && this.yw.ios) YtFrame.ywPost('full', [!!fs]); this.fsOn = fs; this.el.classList.toggle('fs', fs); this.setIcon('.b-fs', fs ? 'fullscreenExit' : 'fullscreen'); if (fs) this.ui(); if (window.TVNV && TVNV.mode() === 'fs') this.tvnSwitch(); }
  toggleFS() {
    if (window.TDPC) API.send('/api/log', '전체 화면 단추: ' + (document.fullscreenElement ? '끄기' : '켜기') + ' · ' + (this.fr ? '공식 플레이어' : this.yw ? '유튜브 화면' : 'TubeDeck') + (IosFS.el ? ' · 꽉 채우기 중' : '')).catch(() => { });
    // 아이폰: 앱이 가로로 돌려 꽉 채움 (시스템 영상 전체 화면은 TubeDeck 버튼이 안 보여서 쓰지 않음)
    // 아이폰·안드로이드(TV·폰): 앱 화면 안에서 꽉 채움. 안드로이드 재생기는 앱 화면 뒤에 있어서 웹 전체 화면을 쓸 수 없음
    if (window.TDiOS || (window.TDAndroid && (this.fr || this.yw)) || (window.TDPC && this.yw) || (window.TVNav && TVNav.on) || (window.TDAndroid && window.TVNV && TVNV.mode() !== 'off' && this.o.tvn)) return IosFS.toggle(this.el, (fs) => this.fsCb(fs), !!(this.fr || this.yw)); // TV: 앱 화면 안에서 꽉 채움 (안드로이드 웹 전체 화면은 TV 배율과 안 맞음)
    if (document.fullscreenElement) document.exitFullscreen();
    else this.el.requestFullscreen().catch(() => { });
  }
  // TV 전체 화면을 안드로이드 기본 영상 재생기로 넘김 (HLS가 있는 일반·실시간 영상만). 넘겼으면 true
  nativeFS() {
    try {
      const A = window.TDAndroid; if (!A || typeof A.nativePlay !== 'function') return false;
      return false; // (따로 화면을 띄우는 방식은 쓰지 않음: 영상 칸 안 안드로이드 재생기·전체 화면만 설정으로 대신)
      const i = this.info || {};
      if (this.mode === 'tile' || (this.cur && (this.cur.offline || this.cur.audio)) || i.local) return false;
      const abs = (u) => (u && u.startsWith('/') ? location.origin + u : u);
      let url = '', fb = '';
      if (i.live && i.hls) url = abs(i.hls);
      else if (i.hlsMaster) { const f = i.hlsFams || {}, m = abs(i.hlsMaster); url = m + '&fam=' + (f.vp09 ? 'vp09' : 'avc1'); fb = f.vp09 && f.avc1 ? m + '&fam=avc1' : ''; }
      if (!url) return false;
      const pos = this.v.currentTime || 0;
      TVNative.p = this; TVNative.id = (this.meta && this.meta.id) || i.id || '';
      this.v.pause();
      if (A.nativePlay(JSON.stringify({ url, fallback: fb, title: (this.meta && this.meta.title) || i.title || '', pos, live: !!i.live }))) return true;
      TVNative.p = null; return false;
    } catch (e) { return false; }
  }
  async togglePiP() {
    if (this.fr || this.yw) { // 브라우저 모드: 아이폰은 유튜브 화면 안의 스크립트가 작은 창으로 (아이폰이 막으면 영상 위에 [작은 창으로 보기]를 띄움)
      if (!window.TDAndroid) { this.bmOnly('작은 창(PIP)'); return; }
      if (this.yw) { YtFrame.ywPost('pip', []); return; }
      const f = this.fr.host.querySelector('iframe'); if (f && f.contentWindow) f.contentWindow.postMessage({ td: 'pip' }, '*');
      return;
    }
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture();
      else await this.v.requestPictureInPicture();
    } catch (e) { this.toastIn('작은 창으로 볼 수 없습니다'); }
  }

  // ---- 구간 반복: 누를 때마다 A 지정 → B 지정 → 해제 ----
  abStep() {
    const t = this.v.currentTime;
    if (!this.ab) { this.ab = { a: t }; this.toastIn('구간 반복: A ' + fmtTime(t) + ' — 한 번 더 누르면 B', 2200); }
    else if (this.ab.b === undefined) {
      if (t <= this.ab.a + 0.5) { this.ab = null; this.toastIn('구간 반복 해제'); }
      else { this.ab.b = t; this.toastIn(`구간 반복: ${fmtTime(this.ab.a)} ~ ${fmtTime(t)}`, 2200); this.seek(this.ab.a, false); }
    } else { this.ab = null; this.toastIn('구간 반복 해제'); }
    this.renderRail();
  }
  // ---- MineMusic 으로 듣기 (PC): 'TubeDeck' 리스트에 (챕터가 있으면 챕터마다 한 곡), 기본은 바로 재생 ----
  // ---- 구간 분석: 한 영상에 여러 곡이 든 경우 곡 경계 (PC 는 MineMusic 엔진이 분석, 결과는 MineMusic 에도 남음) ----
  //  진행 막대에 경계, 시간 옆에 지금 곡 이름, 다음·이전 단추(미디어 키·Shift+N/P)는 다음·이전 구간으로 (마지막 구간에서 다음은 다음 영상)
  segBase() { return this.mode === 'main' && this.info && !this.info.live && !this.info.tv && /^[A-Za-z0-9_-]{11}$/.test(this.info.id || ''); }
  segDur() { const d = +this.duration() || +this.info.duration || 0; return isFinite(d) ? d : 0; }
  segOK() { const d = this.segDur(); return this.segBase() && !(d > 0 && d <= 360); }   // 길이를 아직 모르면 일단 됨 (엔진이 다시 봄)
  // 메뉴에 늘 보이되, 못 하면 까닭을 (2026-12-20 아이폰에서 메뉴가 안 보인다고 해서)
  segWhy() {
    const d = this.segDur();
    if (!this.segCan()) return '이 앱 버전에서는 안 돼요 (앱 업데이트)';
    if (d > 0 && d <= 360) return '6분 넘는 영상만 (여러 곡 영상)';
    return '';
  }
  // 폰: 엔진이 받은 소리를 앱이 재야 함 (안드로이드 TDAndroid.gapLevels · 아이폰 td 'gapLevels'). PC 는 MineMusic 엔진이 다 함
  segCan() { return !this.mmPhone() || !!((window.TDAndroid && TDAndroid.gapLevels) || window.TDiOS); }
  segLabel(m, i) { return m.title || (m.c ? '곡 정보 없음' : '곡 ' + (i + 1)); }
  segApply(r) {
    if (!r) return;
    this.segSt = r;
    this.segOverlay(r);
    let mk = r.marks;
    const ch = this.chapters || [];
    if (mk && mk.length >= 2 && ch.length >= 2 && !this.chFull()) {   // 챕터가 앞쪽만: 마지막 챕터 시작까지는 챕터 그대로, 그 뒤만 분석 경계
      const last = Math.max(...ch.map(c => +c.start || 0));
      mk = ch.map((c, i) => ({ t: +c.start || 0, title: c.title || '', c: true, ...(i === 0 && mk[0] && mk[0].v ? { v: mk[0].v } : {}) })).sort((a, b) => a.t - b.t)
        .concat(mk.filter(m => +m.t > last + 20));
    }
    if (mk && mk.length >= 2 && JSON.stringify(mk) !== JSON.stringify(this.segs)) { this.segs = mk; this.renderRail(); this.updPrev(); }
  }
  async segPeek() {
    const id = this.info.id;
    try { const r = await API.get('/api/segments?id=' + id, { timeout: 8000 }); if (this.info && this.info.id === id) { this.segApply(r); if (r.state === 'working' || r.state === 'levels') this.segPoll(id); else if (r.state === 'done' && this.segs.some(m => !m.title)) this.segPoll(id, true); } } catch (e) { }   // 다 나눈 영상도 AI 가 찾는 제목을 받아 옴
    if (this.info && this.info.id === id) this.sidPeek();
  }
  async segStop() {
    const id = this.info && this.info.id; if (!id) return;
    clearTimeout(this.segT); segMeasureStop(id);
    try { const r = await API.send('/api/segments?id=' + id + '&stop=1', {}); this.segs = []; this.segApply(r); this.renderRail(); } catch (e) { }
    this.segOverlay(null);
    toast('구간 분석을 멈췄어요');
  }
  async segStart(force) {
    const id = this.info.id, d = Math.round(this.segDur());
    try {
      const r = await API.send('/api/segments?id=' + id + '&dur=' + d + (force ? '&force=1' : ''), {});
      this.segApply(r);
      toast(this.mmPhone() && r.state !== 'levels' ? '구간 분석을 시작했어요 · 소리만 약 ' + Math.max(1, Math.round(d * 16.3 / 1000)) + 'MB 받아요 (Wi-Fi 권장)' : '구간 분석을 시작했어요 · 긴 영상은 소리를 받는 데 몇 분 걸려요', { ms: 4500 });
      this.segPoll(id);
    } catch (e) { toast('구간 분석을 하지 못했어요: ' + e.message, { err: true }); }
  }
  segPoll(id, quiet) {
    clearTimeout(this.segT);
    this.segT = setTimeout(async () => {
      if (!this.info || this.info.id !== id) return;
      let r; try { r = await API.get('/api/segments?id=' + id, { timeout: 8000 }); } catch (e) { return this.segPoll(id, quiet); }
      if (!this.info || this.info.id !== id) return;
      const was = this.segSt && this.segSt.state;
      this.segApply(r);
      if (r.state === 'levels') { segMeasure(id, r.path); return this.segPoll(id); }   // 폰: 앱이 크기를 재는 중 (임시 구간이 앞에서부터)
      if (r.state === 'working') return this.segPoll(id);
      if (r.state === 'error' && (was === 'working' || was === 'levels')) return toast(r.msg || '구간 분석에 실패했어요', { err: true });
      if (r.state === 'done') this.sidPeek();
      if (r.state === 'done' && (was === 'working' || was === 'levels')) toast(this.segs.length >= 2 ? '구간 ' + this.segs.length + '곡을 찾았어요 · 다음/이전 단추가 구간으로 움직여요' : (r.msg || '곡 사이를 찾지 못했어요'));
      // 제목 없는 곡이 있으면 30초마다 다시 (MineMusic AI 가 찾는 대로 재생 창 제목에) — 영상마다 새로 세고, 긴 목록도 끝까지(약 4시간)
      if (this.segs.some(m => !m.title) && (this._segRe = (this._segRe || 0) + 1) < 500) this.segT = setTimeout(() => this.segPoll(id, true), 26000);
    }, quiet ? 4000 : 4000);
  }
  // PC: MineMusic 엔진의 AI 곡 이름 찾기 상태 (구간 분석 뒤 저절로) → 메뉴·영상 위 표시
  async sidPeek() {
    if (this.mmPhone()) return;
    try { this.sidSt = await API.get('/api/mm/songid', { timeout: 5000 }); } catch (e) { this.sidSt = null; }
    this.segOverlay(this.segSt);
    clearTimeout(this.sidT);
    if (this.sidSt && this.sidSt.state === 'running' && this.info && this.sidSt.id === this.info.id) this.sidT = setTimeout(() => this.sidPeek(), 6000);
  }
  // 구간 분석 중에는 영상 왼쪽 위에 작은 상태 표시 (받는 중 MB · 곡 사이 찾는 중 몇 분까지 · 지금까지 몇 곡)
  segOverlay(r) {
    let o = this.el.querySelector('.segov');
    const ai = this.sidSt && this.sidSt.state === 'running' && this.info && this.sidSt.id === this.info.id;   // 이 영상의 곡 이름을 AI 가 찾는 중
    const on = (r && (r.state === 'working' || r.state === 'levels') || ai) && this.mode === 'main' && S.segOv !== false;
    if (!on) { if (o) { o.classList.add('out'); setTimeout(() => o.remove(), 400); } return; }
    if (!o) { o = document.createElement('div'); o.className = 'segov'; this.el.appendChild(o); }
    o.classList.remove('out');
    const n = ((r && r.marks) || []).length;
    if (ai && !(r && (r.state === 'working' || r.state === 'levels'))) {
      const a = this.sidSt;
      o.innerHTML = `<span class="sp"></span><b>AI 곡 이름 찾기</b> ${(a.done || 0)}/${a.total || '?'}곡${a.found ? ' · 찾음 ' + a.found : ''}`;
      return;
    }
    const what = r.state === 'levels' ? '곡 사이 찾는 중' + (r.upto ? ' · ' + fmtTime(r.upto) + '까지' : '')
      : r.bytes ? '소리 받는 중 · ' + Math.round(r.bytes / 1e6) + 'MB' + (/(\d+)%/.test(r.msg || '') ? ' (' + RegExp.$1 + '%)' : '') : (r.msg || '준비 중…');
    o.innerHTML = `<span class="sp"></span><b>구간 분석</b> ${esc(what)}${n >= 2 ? ' · ' + n + '곡' : ''}`;
  }
  segIdx(t) { let k = -1; for (let i = 0; i < this.segs.length; i++) if (+this.segs[i].t <= t + 0.5) k = i; return k; }
  // 챕터가 영상을 다 나눴는지: 마지막 챕터가 10분 넘고 다른 챕터 중앙값의 2.5배 넘으면 '앞쪽만' (MineMusic chaptersPartial 과 같음)
  // (12-20 사용자: "챕터가 나눠진 곡이라도 앞쪽 몇개만 구분해놓은 경우가 많았다. 챕터 마지막 이후 구간도 확인하자")
  chFull() {
    const ch = this.chapters || [];
    if (ch.length < 2) return false;
    const d = this.segDur(); if (!(d > 0)) return true;
    const st = ch.map(c => +c.start || 0).sort((a, b) => a - b);
    const ls = st.slice(1).map((x, i) => x - st[i]).sort((a, b) => a - b);
    const last = d - st[st.length - 1];
    return !(last > 600 && last > 2.5 * ls[Math.floor(ls.length / 2)]);
  }
  // 다음/이전 단추가 옮겨 다닐 곳: 챕터 영상은 메뉴에서 구간 분석을 고르면 챕터(유튜브가 나눈 것)로, 아니면 구간 분석 결과
  chOn(set) {
    const id = this.info && this.info.id; if (!id) return false;
    let a = []; try { a = JSON.parse(localStorage.getItem('td.segCh') || '[]'); } catch (e) { }
    if (set === undefined) return a.includes(id);
    a = a.filter(x => x !== id); if (set) a.push(id);
    try { localStorage.setItem('td.segCh', JSON.stringify(a.slice(-300))); } catch (e) { }
    this.renderRail && this.renderRail();
    return set;
  }
  stepMarks() {
    if (this.chFull() && this.chOn()) return this.chapters.map(c => ({ t: +c.start || 0, title: c.title || '', c: true }));
    return this.segs.length >= 2 ? this.segs : [];
  }
  segStep(dir) {
    const ms = this.stepMarks();
    if (ms.length < 2) return false;
    const t = this.v.currentTime, starts = ms.map(m => +m.t || 0);
    let k = 0; for (let i = 0; i < starts.length; i++) if (starts[i] <= t + 0.5) k = i;
    let to = null;
    if (dir > 0) { if (k + 1 < starts.length) to = k + 1; }
    else if (t - starts[k] > 5) to = k;
    else if (k > 0) to = k - 1;
    if (to == null) return false;
    this.seek(starts[to]); if (this.v.paused) this.play && this.play();
    toast((ms === this.segs ? '곡 ' : '챕터 ') + (to + 1) + ' / ' + starts.length + ' · ' + this.segLabel(ms[to], to));
    return true;
  }
  goNext() { if (!this.segStep(1)) this.o.onNext && this.o.onNext(); }
  goPrev() { if (!this.segStep(-1)) this.o.onPrev && this.o.onPrev(); }
  mmPhone() { return !!((window.TDAndroid && TDAndroid.toMineMusic) || window.TDiOS); }   // 폰: MineMusic 앱으로 넘김
  mmOK() { return (this.mmPhone() || (typeof Rec !== 'undefined' && Rec.can())) && this.info && !this.info.live && !this.info.tv && /^[A-Za-z0-9_-]{11}$/.test(this.info.id || ''); }
  async toMineMusic() {
    const play = S.mmPlay !== false, m = this.meta || {};
    const body = { id: this.info.id, title: m.title || this.info.title || '', channel: m.channel || this.info.channel || '', dur: this.duration() || 0,
      at: this.v.currentTime || 0, play, chapters: (this.chapters || []).map(c => ({ start: +c.start || 0, end: +c.end || 0, title: c.title || '' })),
      marks: this.segs && this.segs.length >= 2 ? this.segs : undefined };   // 구간 분석 결과도 함께
    this.toastIn('MineMusic으로 넘기는 중…', 1500);
    if (this.mmPhone()) {   // 폰: MineMusic 앱을 띄우고 그 앱이 'TubeDeck' 리스트에 담아 재생 (구간도 함께)
      const js = JSON.stringify(body);
      if (window.TDAndroid && TDAndroid.toMineMusic) {
        if (!TDAndroid.toMineMusic(js)) { toast('MineMusic 앱이 없어요. 먼저 MineMusic 을 설치해 주세요', { err: true, ms: 4500 }); return; }
      } else {
        const b64 = btoa(Array.from(new TextEncoder().encode(js), c => String.fromCharCode(c)).join('')).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
        try { webkit.messageHandlers.td.postMessage({ m: 'mm', a: ['minemusic://add?d=' + b64] }); } catch (e) { toast('MineMusic 을 열지 못했어요', { err: true }); return; }
      }
      if (play) this.pause();
      return;
    }
    try {
      const r = await API.send('/api/to-minemusic', body);
      if (play && !r.playErr) this.pause();
      const what = r.chapters ? '챕터 ' + r.added + '곡' : '영상 한 곡';
      toast(r.playErr ? `MineMusic 'TubeDeck' 리스트에 ${what}을 넣었어요 (재생은 못 했어요: ${r.playErr})`
        : play ? `MineMusic에서 들어요 · 'TubeDeck' 리스트에 ${what}` : `MineMusic 'TubeDeck' 리스트에 ${what}을 넣었어요`, { ms: 4500 });
    } catch (e) { toast('MineMusic으로 넘기지 못했어요: ' + e.message, { err: true }); }
  }
  // ---- 녹화 (PC): 일반 영상은 구간(시작·끝 표시, 구간 반복 A-B 와 같은 표시), 생방송은 누른 때부터 ----
  recOK() { return typeof Rec !== 'undefined' && Rec.can() && this.mode === 'main' && this.info && !this.info.tv && !/^tv:/.test(this.info.id || '') && !(this.cur && this.cur.audio); }
  recTitle() { return (this.meta && this.meta.title) || (this.info && this.info.title) || ''; }
  // 카세트처럼: ● 를 누르면 지금부터 녹화, 다시 누르면(■) 끝. 일반 영상은 그사이 재생한 구간을 정확히 잘라 저장, 생방송은 방송을 그대로 담음
  recState() { // 지금 녹화 중이면 {secs, live}
    if (this.recMark) return { secs: Math.max(0, this.v.currentTime - this.recMark.a), live: false };
    const r = this.info && this.info.live && Rec.liveOf(this.info.id);
    return r ? { secs: r.secs || 0, live: true, r } : null;
  }
  recToggle() {
    if (this.fr || this.yw) { this.bmOnly('녹화'); return; }
    if (!this.recOK()) return;
    if (this.info.live) { const c = Rec.liveOf(this.info.id); if (c) Rec.stop(c.rid); else this.recLive(0); return; }
    if (this.recMark) {
      const a = this.recMark.a, b = this.v.currentTime;
      this.recMark = null; this.recUI();
      if (b - a < 0.5) { this.toastIn('녹화가 너무 짧아 저장하지 않았어요 (재생한 구간만 담겨요)', 2600); return; }
      this.recClip(a, b);
      return;
    }
    this.recMark = { a: this.v.currentTime };
    if (this.v.paused) this.play();
    this.recUI();
    this.toastIn('● 녹화 시작 ' + fmtTime(this.recMark.a) + ' — 끝내려면 ■ (Shift+R)', 2600);
  }
  recCancel(quiet) { if (!this.recMark) return; this.recMark = null; this.recUI(); if (!quiet) this.toastIn('녹화를 취소했어요', 1600); }
  recClip(a, b) { Rec.clip(this.info.id, this.recTitle(), a, b).catch(e => toast('녹화를 시작하지 못했어요: ' + e.message, { err: true })); }
  // 단추·REC 표시·진행 막대의 빨간 구간
  recUI() {
    const b = this.$('.b-rec'); if (!b) return;
    const ok = this.recOK(), st = ok ? this.recState() : null;
    b.style.display = ok && (S.recBtn !== false || st) ? '' : 'none';
    b.classList.toggle('recon', !!st);
    b.title = st ? '녹화 멈추기 (Shift+R)' : this.info && this.info.live ? '녹화 — 누른 때부터 멈출 때까지 (Shift+R)' : '녹화 — 지금 위치부터, 다시 누르면 끝 (Shift+R)';
    const tt = st ? fmtTime(st.secs) : '';
    b.querySelector('.rt').textContent = tt;
    this.el.classList.toggle('recording', !!st);
    const ov = this.$('.recOv');
    ov.classList.toggle('on', !!st);
    ov.querySelector('.rt').textContent = tt;
    ov.querySelector('.rx').style.display = this.recMark ? '' : 'none';
    const seg = this.$('.recseg'), d = this.duration();
    if (this.recMark && d) {
      const a = this.recMark.a, c = Math.max(a, this.v.currentTime);
      seg.style.display = 'block'; seg.style.left = (a / d * 100) + '%'; seg.style.width = ((c - a) / d * 100) + '%';
    } else seg.style.display = 'none';
  }
  // ---- 장면 저장 (사진\TubeDeck 폴더) ----
  async snapshot() {
    if (this.fr || this.yw) { this.bmOnly('장면 저장'); return; }
    const v = this.v;
    if (!v.videoWidth) { this.toastIn('저장할 장면이 없습니다'); return; }
    try {
      const c = document.createElement('canvas'); c.width = v.videoWidth; c.height = v.videoHeight;
      c.getContext('2d').drawImage(v, 0, 0);
      const blob = await new Promise(r => c.toBlob(r, 'image/png'));
      const name = ((this.meta && this.meta.title) || 'TubeDeck').slice(0, 40) + '_' + fmtTime(v.currentTime).replace(/:/g, '-');
      const r = await fetch('/api/snapshot?name=' + encodeURIComponent(name), { method: 'POST', body: blob });
      if (!r.ok) throw new Error('저장 실패');
      this.flash('check');
      toast('장면을 저장했습니다 (사진 › TubeDeck)', { action: '폴더 열기', onAction: () => fetch('/api/openfolder?which=snap', { method: 'POST' }) });
    } catch (e) { toast('장면을 저장하지 못했습니다: ' + e.message, { err: true }); }
  }
  // ---- 소리만 듣기 ----
  async toggleAudioOnly() {
    if (this.fr || this.yw) { this.bmOnly('소리만 듣기'); return; }
    S.audioOnly = !S.audioOnly; saveSettings({ audioOnly: S.audioOnly });
    const t = this.v.currentTime, playing = !this.v.paused;
    this.el.classList.add('loading');
    await this.startEngine(t);
    this.applyGain();
    if (playing) this.play();
    this.toastIn(S.audioOnly ? '소리만 듣기 (화면 끔)' : '영상 다시 보기');
  }
  // ---- 음량 평준화: 유튜브가 알려 주는 원래 음량(LUFS)을 -14에 맞춤 ----
  // 소리 싱크(특히 블루투스) 때문에 영상 소리는 Web Audio를 거치지 않고 브라우저가 바로 내보냄
  // → 평준화는 영상 볼륨을 곱해서 줄이는 쪽만 (키우는 건 안 함). 화면의 볼륨 값은 사용자가 정한 값 그대로 보임
  applyGain() {
    if (this.mode !== 'main' || this.fr || this.yw) return; // 공식 플레이어·유튜브 화면은 유튜브가 소리 크기를 맞춤
    const L = this.info && this.info.loudness;
    const db = S.normalize && typeof L === 'number' ? Math.max(-12, Math.min(6, -14 - L)) : 0;
    this.gainDb = db;
    if (this.eng && this.eng.tvn) { TVNV.setGain(db); return; } // 안드로이드 재생기: 재생기 소리 크기로 (줄이는 쪽만)
    this.v._gm = Math.min(1, Math.pow(10, db / 20));
    this.volHook();
    if (this.v._reVol) this.v._reVol();
  }
  // 영상의 volume 속성: 읽으면 사용자 볼륨, 실제 소리는 사용자 볼륨 × 평준화 배율
  volHook() {
    const v = this.vr; // 진짜 <video> (this.v 는 겉(Proxy)이라 원래 속성 함수를 부를 수 없음)
    const own = Object.getOwnPropertyDescriptor(v, 'volume');
    if (own) return; // 이미 걸려 있음 (또는 안드로이드 재생기가 맡는 중)
    const d = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'volume');
    if (!d || !d.get) return;
    if (!(v._gm > 0)) v._gm = 1;
    let user = Math.min(1, d.get.call(v) / v._gm);
    Object.defineProperty(v, 'volume', { configurable: true, enumerable: true,
      get: () => user,
      set: (x) => { x = Math.max(0, Math.min(1, +x || 0)); user = x; d.set.call(v, x * v._gm * (v._duck > 0 ? v._duck : 1)); } });
    // _duck: 통역·해설 음성이 나오는 동안 원래 소리를 줄임 (aitrans.js)
    v._reVol = () => { if (Object.getOwnPropertyDescriptor(v, 'volume')) d.set.call(v, user * v._gm * (v._duck > 0 ? v._duck : 1)); };
  }
  // ---- 소리 없음 감지 ----
  // 몇몇 영상(음악 모음 등)은 빠른 재생 방식(HLS)의 소리가 비어 있음. 화면은 나오는데 6초 넘게 완전히 조용하면
  // 다른 방식(DASH)으로 같은 자리부터 다시 불러오고, 그 영상은 다음에도 처음부터 그 방식으로 틂
  // 소리를 '복사'(captureStream)해서 엿들음 → 스피커로 나가는 소리 길은 건드리지 않음 (싱크 그대로)
  tapPeak() {
    const v = this.v;
    try {
      if (!this.tap) {
        const cs = v.captureStream || v.mozCaptureStream; const AC = window.AudioContext || window.webkitAudioContext;
        if (!cs || !AC) return -1;
        const ctx = new AC(), an = ctx.createAnalyser(), mute = ctx.createGain();
        an.fftSize = 2048; mute.gain.value = 0; an.connect(mute); mute.connect(ctx.destination);
        this.tap = { ctx, an, ms: cs.call(v), src: null, tid: '', buf: new Float32Array(2048) };
      }
      const T = this.tap, tr = T.ms.getAudioTracks()[0];
      if (!tr) return -1;
      if (T.tid !== tr.id) { // 영상이 바뀌면 소리 줄도 바뀜
        if (T.src) try { T.src.disconnect(); } catch (e) { }
        T.src = T.ctx.createMediaStreamSource(new MediaStream([tr])); T.src.connect(T.an); T.tid = tr.id;
      }
      if (T.ctx.state === 'suspended') { T.ctx.resume().catch(() => { }); return -1; }
      T.an.getFloatTimeDomainData(T.buf);
      let peak = 0; for (let i = 0; i < T.buf.length; i++) { const a = Math.abs(T.buf[i]); if (a > peak) peak = a; }
      return peak;
    } catch (e) { return -1; }
  }
  tapRest() { if (this.tap && this.tap.ctx.state === 'running') this.tap.ctx.suspend().catch(() => { }); }
  // 소리 없음 자동 감지는 뺐음 (언어 바꿀 때 등 잘못 걸려서 다른 방식으로 넘어가고 계속 그 방식으로만 열리는 문제가 컸음).
  // 소리가 정말 안 나오면 설정 메뉴 '소리가 안 나와요'로 그 영상만, 그때만 바꿈
  silenceWatch() { clearInterval(this._sw); this._sw = null; this.tapRest(); }
  // 소리 문제로 다른 방식으로 바꾸기 (메뉴)
  switchWay() {
    if (!this.info) return;
    const id = this.info.id;
    if (window.TDAndroid) { // 안드로이드: 다른 방식(DASH)이 없음 → 안드로이드 재생기 ↔ 웹 재생기
      this.noTvn = !(this.eng && this.eng.tvn);
      const t = this.v.currentTime, playing = !this.v.paused;
      this.toastIn(this.noTvn ? '다른 재생기로 다시 불러와요' : '기본 재생기로 다시 불러와요', 2000);
      this.startEngine(t).then(() => { this.setupCaptions(); if (playing) this.play(); });
      return;
    }
    if (this.isHls()) { this.toastIn('다른 방식으로 다시 불러와요', 2000); this.engFail('직접 바꿈'); return; }
    this.forceDash = false;
    const t = this.v.currentTime, playing = !this.v.paused;
    this.toastIn('기본 방식으로 다시 불러와요', 2000);
    this.startEngine(t).then(() => { this.setupCaptions(); if (playing) this.play(); });
  }
  // ---- 키보드 미디어 키·Windows 재생 표시 ----
  mediaSession() {
    if (this.mode !== 'main' || !('mediaSession' in navigator) || !this.meta) return;
    const m = this.meta, ms = navigator.mediaSession;
    try {
      ms.metadata = new MediaMetadata({ title: m.title || (this.info && this.info.title) || '', artist: m.channel || (this.info && this.info.channel) || '', album: 'TubeDeck',
        artwork: [{ src: m.thumb || ('https://i.ytimg.com/vi/' + m.id + '/hqdefault.jpg'), sizes: '480x360', type: 'image/jpeg' }] });
      const set = (a, f) => { try { ms.setActionHandler(a, f); } catch (e) { } };
      set('play', () => mediaBtn('play', this));
      set('pause', () => mediaBtn('pause', this));
      set('nexttrack', () => this.goNext());
      set('previoustrack', () => { if (this.segStep(-1)) return; if (this.v.currentTime > 5 || !this.o.onPrev) this.seek(0); else this.o.onPrev(); });
      set('seekbackward', (d) => this.seek(this.v.currentTime - ((d && d.seekOffset) || 10)));
      set('seekforward', (d) => this.seek(this.v.currentTime + ((d && d.seekOffset) || 10)));
      set('seekto', (d) => this.seek(d.seekTime));
    } catch (e) { }
  }

  // 진행 막대 위 미리보기 장면
  sbHTML(t) {
    const sb = this.sb; if (!sb || !sb.urls || !sb.urls.length) return '';
    const per = sb.cols * sb.rows;
    let idx = Math.floor(t / (sb.interval || 1)); idx = Math.max(0, Math.min(sb.count - 1, idx));
    const page = Math.floor(idx / per), within = idx % per;
    const col = within % sb.cols, row = Math.floor(within / sb.cols);
    // 플레이어 크기에 맞춤 (폰의 작은 플레이어에서 화면 밖으로 나가지 않게): 가로는 플레이어의 1/3, 세로는 절반 이하
    const W = this.el.clientWidth || 640, H = this.el.clientHeight || 360, tile = this.mode === 'tile';
    // 진행 막대 위 남은 높이 안에 (작은 재생 창은 높이가 낮아 미리보기 위쪽이 잘렸음): 막대 위 26px + 시간 글자·여백 약 32px를 뺀 만큼
    const pg = this.$('.prog2'), fx = !!this.el.closest('#dock'), pt = pg && pg.offsetParent ? pg.getBoundingClientRect().top : 0;
    const above = !pt ? H : fx ? pt - 10 - 32 : pt - this.el.getBoundingClientRect().top - 26 - 32; // 작은 재생 창은 창 위 화면까지 씀
    const maxW = fx ? Math.min(200, innerWidth * 0.5) : Math.min(tile ? 120 : 200, W * 0.34);
    const maxH = Math.max(24, Math.min(sb.h > sb.w ? (tile ? 100 : 170) : (tile ? 68 : 113), fx ? 1e9 : H * 0.42, above));
    const sc = Math.min(maxW / sb.w, maxH / sb.h), dw = Math.round(sb.w * sc), dh = Math.round(sb.h * sc);
    const url = sb.urls[Math.min(page, sb.urls.length - 1)];
    // 다음 장 미리 받기
    if (sb.urls[page + 1] && !this._sbPre?.[page + 1]) { (this._sbPre = this._sbPre || {})[page + 1] = 1; new Image().src = sb.urls[page + 1]; }
    return `<div class="sbp" style="width:${dw}px;height:${dh}px;background-image:url('${url}');background-size:${sb.w * sb.cols * sc}px ${sb.h * sb.rows * sc}px;background-position:-${col * sb.w * sc}px -${row * sb.h * sc}px"></div>`;
  }
  chapterAt(t) {
    let c = null;
    if (this.chFull() || !(this.segs && this.segs.length >= 2)) for (const ch of this.chapters) if (t >= ch.start) c = ch;   // 챕터가 앞쪽만이면 구간(챕터 제목 포함)을 씀
    if (!c && this.segs && this.segs.length >= 2){ const k = this.segIdx(t); if (k >= 0) c = { start: +this.segs[k].t, title: (k + 1) + '/' + this.segs.length + ' ' + this.segLabel(this.segs[k], k) }; }
    return c;
  }
  tick() {
    const v = this.v, d = this.duration(), t = v.currentTime;
    if (!v.paused && v.readyState >= 3 && this.el.classList.contains('loading') && !v.seeking) this.el.classList.remove('loading');
    if (!this.dragging) this.drawPlayed(this.frac(t));
    if (this.info && this.info.live) {
      this.liveCtl(d, t);
    } else {
      this.$('.tc').textContent = fmtTime(t);
      this.$('.td').textContent = d ? ' / ' + fmtTime(d) : '';
    }
    const ch = this.chapterAt(t);
    const cn = this.$('.chapName'); const nt = ch ? ch.title : '';
    if (cn.textContent !== nt) { cn.textContent = nt; this.o.onChapter && this.o.onChapter(ch); }
    if (this.mode === 'main') this.checkSponsor(t);
    if (this.ab && this.ab.b !== undefined && t >= this.ab.b) this.seek(this.ab.a, false);
    if (this.mode === 'main' && navigator.mediaSession && d && isFinite(d) && (!this._msT || performance.now() - this._msT > 5000)) {
      this._msT = performance.now();
      try { navigator.mediaSession.setPositionState({ duration: d, position: Math.min(t, d), playbackRate: v.playbackRate || 1 }); } catch (e) { }
    }
    this.o.onTime && this.o.onTime(t, d);
    if (this.recMark) this.recUI();
  }
  tickBuf() {
    const v = this.v, d = this.duration(), b = v.buffered;
    let end = 0;
    for (let i = 0; i < b.length; i++) if (b.start(i) <= v.currentTime + 0.5 && b.end(i) > end) end = b.end(i);
    this.$('.buf').style.width = (this.info && this.info.live ? this.frac(end) : d ? Math.min(1, end / d) : 0) * 100 + '%';
  }
  drawPlayed(f) {
    this.$('.played').style.width = f * 100 + '%';
    this.$('.knob').style.left = f * 100 + '%';
    this.tickBuf();
  }
  renderRail() {
    const d = (this.info && this.info.duration) || 0;
    const gaps = this.$('.gaps'), segs = this.$('.segs');
    gaps.innerHTML = ''; segs.innerHTML = '';
    if (!d) return;
    for (const c of this.chapters.slice(1)) { const g = document.createElement('div'); g.className = 'gap'; g.style.left = (c.start / d * 100) + '%'; gaps.appendChild(g); }
    if (!this.chFull()) for (const m of (this.segs || []).slice(1)) { const g = document.createElement('div'); g.className = 'gap sg'; g.style.left = (+m.t / d * 100) + '%'; gaps.appendChild(g); }   // 구간 분석 경계
    if (this.ab) { const g = document.createElement('div'); g.className = 'seg ab'; const b = this.ab.b !== undefined ? this.ab.b : this.ab.a + d * 0.004; g.style.left = (this.ab.a / d * 100) + '%'; g.style.width = Math.max(0.4, (b - this.ab.a) / d * 100) + '%'; segs.appendChild(g); }
    for (const s of this.sponsor) { const g = document.createElement('div'); g.className = 'seg ' + s.cat; g.style.left = (s.start / d * 100) + '%'; g.style.width = Math.max(0.3, (s.end - s.start) / d * 100) + '%'; g.title = SB_NAMES[s.cat] || s.cat; segs.appendChild(g); }
  }

  // ---------- 설정 메뉴 ----------
  openMenu(page) {
    this.closeMenu();
    const m = document.createElement('div'); m.className = 'menu';
    const v = this.v;
    const add = (html, fn, cls) => { const d = document.createElement('div'); d.className = 'mi' + (cls ? ' ' + cls : ''); d.innerHTML = html; d.onclick = (e) => { e.stopPropagation(); fn(); }; m.appendChild(d); return d; };
    const head = (t) => { const d = document.createElement('div'); d.className = 'mh'; d.innerHTML = ic('chevL', 'sm') + t; d.onclick = (e) => { e.stopPropagation(); this.openMenu('root'); }; m.appendChild(d); };
    const sec = (t, sub) => { const d = document.createElement('div'); d.className = 'msec'; d.innerHTML = `<b>${t}</b>${sub ? `<span>${sub}</span>` : ''}`; d.onclick = (e) => e.stopPropagation(); m.appendChild(d); };
    if (page === 'root' && (this.fr || this.yw)) {
      // 브라우저 모드: 화질·자막·속도는 유튜브 플레이어(또는 유튜브 창) 자신의 ⚙ 메뉴로.
      // 여기는 브라우저 모드에서 실제로 되는 TubeDeck 기능만 (12-24 사용자: 모드마다 따로, 안 되는 것은 안 보이게)
      const fr = this.fr;
      // 멀티뷰는 두 모드 모두 (12-27 사용자) — 브라우저 모드 멀티뷰는 칸마다 유튜브 플레이어
      if (this.mode === 'main' && typeof Watch !== 'undefined' && Watch.player === this && Watch.deckIt && this.meta && Watch.deckIt.id === this.meta.id)
        add(`${ic('deck')}멀티뷰에 추가<span class="k">${Deck.count()}/${Deck.max}</span>`, () => { this.closeMenu(); Watch.addToDeck(); });
      if ((fr || (this.yw && this.yw.ios)) && this.mode === 'main' && this.info && !this.info.live) {
        add(`${ic('loop')}반복 재생<span class="k">${v.loop ? '켜짐' : '꺼짐'}</span>`, () => { v.loop = !v.loop; this.openMenu('root'); });
        if (this.sponsor.length) add(`${ic('skip')}협찬 구간<span class="k">${this.sponsor.length}곳 건너뜀</span>`, () => { });
        const abK = !this.ab ? '꺼짐' : this.ab.b === undefined ? 'A ' + fmtTime(this.ab.a) + ' → B?' : fmtTime(this.ab.a) + ' ~ ' + fmtTime(this.ab.b);
        add(`${ic('loop')}구간 반복<span class="k">${abK} · R</span>`, () => { this.closeMenu(); this.abStep(); });
      }
      if (fr || (this.yw && this.yw.ios)) add(`${ic('chart')}재생 정보`, () => { this.toggleStats(); this.closeMenu(); });
      if (this.mode === 'main' && this.mmOK())
        add(`${ic('headphones')}MineMusic으로 듣기<span class="k">${S.mmPlay === false ? '넣기만' : '바로 재생'}</span>`, () => { this.closeMenu(); this.toMineMusic(); });
      // 브라우저 모드에서 안 되는 기능(화질 고르기·소리만 듣기·녹화·장면 저장·PIP·구간 분석·오프라인 저장)은 여기 보이지 않음 → 아래 줄 [TubeDeck 모드] 로
    } else if (page === 'root') {
      const ql = this.prefQ === 'auto' || !this.prefQ ? '자동 (' + this.qLabel() + ')' : this.qLabel();
      add(`${ic('hd')}화질<span class="k">${ql}</span>`, () => this.openMenu('quality'));
      add(`${ic('speed')}재생 속도<span class="k">${v.playbackRate === 1 ? '보통' : v.playbackRate + 'x'}</span>`, () => this.openMenu('speed'));
      const la = (this.info && this.info.localAudio) || [];
      if (la.length > 1) add(`${ic('lang')}소리 트랙<span class="k">${esc((la.find(a => a.i === (this.info.aidx || 0)) || la[0]).name.split(' · ')[0])}</span>`, () => this.openMenu('laudio'));
      const at = this.audioTracks();
      if (at.length > 1) add(`${ic('lang')}오디오 언어<span class="k">${esc((at.find(a => a.on) || at[0]).name)}</span>`, () => this.openMenu('audio'));
      else if (!this.isHls() && this.curAud && !(this.cur && this.cur.offline)) { // DASH(다른 방식으로 불러온 영상)도 언어 고르기
        const dl = this.dashLangs();
        if (dl.length > 1) add(`${ic('lang')}오디오 언어<span class="k">${esc((dl.find(x => x.a.id === this.curAud.id) || dl.find(x => x.lang === Player.langOf(this.curAud.lang)) || dl[0]).name)}</span>`, () => this.openMenu('daudio'));
      }
      if (this.mode === 'main' && this.info && (this.info.captions || []).length)
        add(`${ic('cc')}자막<span class="k">${this.capCur ? esc(this.capCur.name) : '사용 안 함'}</span>`, () => this.openMenu('cc'));
      if (this.mode === 'main' && typeof Watch !== 'undefined' && Watch.player === this && Watch.deckIt && this.info && Watch.deckIt.id === this.info.id && !this.info.local)
        add(`${ic('deck')}멀티뷰에 추가<span class="k">${Deck.count()}/${Deck.max}</span>`, () => { this.closeMenu(); Watch.addToDeck(); });
      if (this.mode === 'main' && this.info && !this.info.live) {
        add(`${ic('loop')}반복 재생<span class="k">${v.loop ? '켜짐' : '꺼짐'}</span>`, () => { v.loop = !v.loop; this.openMenu('root'); });
        if (this.sponsor.length) add(`${ic('skip')}협찬 구간<span class="k">${this.sponsor.length}곳 건너뜀</span>`, () => { });
      }
      if (this.mode === 'main' && this.info && !this.info.live) {
        const abK = !this.ab ? '꺼짐' : this.ab.b === undefined ? 'A ' + fmtTime(this.ab.a) + ' → B?' : fmtTime(this.ab.a) + ' ~ ' + fmtTime(this.ab.b);
        add(`${ic('replay')}구간 반복 (A-B)<span class="k">${abK}</span>`, () => { this.abStep(); this.closeMenu(); });
      }
      if (this.segBase() && this.segWhy()) { const why = this.segWhy(); add(`${ic('queue')}구간 분석<span class="k">${esc(why)}</span>`, () => { this.closeMenu(); toast('구간 분석: ' + why); }, 'dim'); }
      else if (this.segBase() && this.chFull()) {   // 챕터 영상: 고르면 챕터로 다음/이전
        const on = this.chOn(), cn = this.chapters.length;
        add(`${ic('queue')}구간 분석<span class="k">챕터 ${cn}곡${on ? ' · 켜짐' : ''}</span>`, () => {
          this.closeMenu(); this.chOn(!on);
          toast(on ? '챕터 구간을 껐어요 · 다음/이전 단추가 다음 영상으로' : '챕터 ' + cn + '곡으로 구간을 나눴어요 · 다음/이전 단추가 챕터로 움직여요');
        });
      }
      else if (this.segBase()) {
        const st = this.segSt || {}, n = this.segs.length;
        const busy = st.state === 'working' || st.state === 'levels';
        const k = st.state === 'working' ? (st.bytes ? '받는 중 ' + Math.round(st.bytes / 1e6) + 'MB' : (st.msg || '분석 중…')) : st.state === 'levels' ? '곡 사이 찾는 중' + (st.upto ? ' (' + fmtTime(st.upto) + '까지)' : '') : n >= 2 ? n + '곡 · 제목 ' + this.segs.filter(m => m.title).length + '곡' : st.state === 'error' ? '실패 · 다시' : '여러 곡이 든 영상의 곡 경계 찾기';
        add(`${ic('queue')}구간 분석<span class="k">${k}</span>`, () => { this.closeMenu(); if (st.state !== 'working' && st.state !== 'levels' && !(n >= 2 && st.state === 'done')) this.segStart(); else toast(n >= 2 ? '구간 ' + n + '곡 · 다음/이전 단추로 구간을 옮겨 다녀요' : '구간을 찾는 중이에요'); });
        if (!busy && n >= 2)   // 다시 찾기 (12-20 사용자: "구간분석 다시하기도 있었으면") — 예전 방식이면 그렇다고
          add(`${ic('refresh')}구간 다시 찾기<span class="k">${st.old ? '새 방식으로' : '처음부터 다시'}</span>`, () => { this.closeMenu(); this.segs = []; this.renderRail(); this.updPrev(); this.segStart(true); });
        if (!this.mmPhone() && this.sidSt && !this.sidSt.none) {   // PC: 구간 뒤 MineMusic AI 가 가사로 곡 이름 찾기 (끄면 저절로 안 함)
          const a = this.sidSt, mine = a.state === 'running' && a.id === this.info.id;
          add(`${ic('mix')}AI로 곡 이름 찾기<span class="k">${a.off ? '꺼짐' : mine ? '찾는 중 ' + (a.done || 0) + '/' + (a.total || '?') : a.state === 'running' ? '켜짐 · 다른 영상 하는 중' : '켜짐'}</span>`, async () => {
            this.closeMenu();
            try { this.sidSt = await API.send('/api/mm/songid', { on: !!a.off }); } catch (e) { }
            toast(a.off ? 'AI로 곡 이름을 저절로 찾아요 (MineMusic 설정과 같음)' : 'AI 곡 이름 찾기를 껐어요 · 하던 것도 멈췄어요');
            this.sidPeek();
          });
        }
        if (busy) {   // 진행 중: 영상 위 상태 표시 켜고 끄기 · 멈추기
          add(`${ic('info')}분석 상태 표시<span class="k">${S.segOv === false ? '보지 않기' : '보기'}</span>`, () => { saveSettings({ segOv: S.segOv === false }); this.segOverlay(this.segSt); this.openMenu('root'); });
          add(`${ic('close')}구간 분석 멈추기`, () => { this.closeMenu(); this.segStop(); });
        }
      }
      if (this.mode === 'main' && this.mmOK()) {
        add(`${ic('headphones')}MineMusic으로 듣기<span class="k">${this.chFull() ? '챕터 ' + this.chapters.length + '곡으로' : (this.chapters || []).length >= 2 ? '영상 전체 (챕터 뒤는 구간 분석)' : '영상 전체 한 곡'} · ${S.mmPlay === false ? '넣기만' : '바로 재생'}</span>`, () => { this.closeMenu(); this.toMineMusic(); });
        add(`${ic('headphones')}MineMusic으로 넘긴 뒤<span class="k">${S.mmPlay === false ? '리스트에 넣기만' : '바로 재생'}</span>`, () => { saveSettings({ mmPlay: S.mmPlay === false }); this.openMenu('root'); });
      }
      if (this.mode === 'main' && this.info && this.recOK()) {
        const st = this.recState();
        if (st) add(`${ic('rec')}녹화 멈추기<span class="k">${fmtTime(st.secs)} · Shift+R</span>`, () => { this.closeMenu(); this.recToggle(); });
        else {
          add(`${ic('rec')}녹화<span class="k">${this.info.live ? '지금부터' : '지금 위치부터, 다시 누르면 끝'} · Shift+R</span>`, () => { this.closeMenu(); this.recToggle(); });
          if (this.info.live) add(`${ic('rec')}1분 전부터 녹화<span class="k">되돌아갈 수 있는 만큼</span>`, () => { this.closeMenu(); this.recLive(60); });
          else if (this.ab && this.ab.b !== undefined) add(`${ic('rec')}반복 구간 녹화<span class="k">${fmtTime(this.ab.a)} ~ ${fmtTime(this.ab.b)}</span>`, () => { this.closeMenu(); this.recClip(this.ab.a, this.ab.b); });
        }
        add(`${ic('rec')}녹화 단추 보이기<span class="k">${S.recBtn === false ? '꺼짐' : '켜짐'}</span>`, () => { saveSettings({ recBtn: S.recBtn === false }); document.dispatchEvent(new Event('recchange')); this.openMenu('root'); });
      }
      if (this.mode === 'main' && this.info && (this.info.hlsMaster && !this.info.live || this.info.live && this.info.hls))
        add(`${ic('headphones')}소리만 듣기<span class="k">${S.audioOnly ? '켜짐' : '꺼짐'}</span>`, () => { this.closeMenu(); this.toggleAudioOnly(); });
      if (this.mode === 'main' && this.info && this.info.loudness !== undefined)
        add(`${ic('tune')}음량 평준화<span class="k">${S.normalize ? '켜짐' + (this.gainDb ? ' (' + (this.gainDb > 0 ? '+' : '') + this.gainDb.toFixed(1) + 'dB)' : '') : '꺼짐'}</span>`, () => { S.normalize = !S.normalize; saveSettings({ normalize: S.normalize }); this.applyGain(); this.openMenu('root'); });
      if (this.mode === 'main' && this.info && this.info.offline)
        add(`${ic('refresh')}보관본 대신 온라인으로<span class="k">${this.forceOnline ? '온라인' : '보관본'}</span>`, () => { this.closeMenu(); this.forceOnline = !this.forceOnline; const t = v.currentTime; this.startEngine(t).then(() => this.play()); });
      if (this.mode === 'main' && this.info && !this.info.live && (this.isHls() || this.forceDash) && !(this.cur && (this.cur.audio || this.cur.offline)))
        add(`${ic('volHigh')}소리가 안 나와요<span class="k">${window.TDAndroid ? (this.noTvn ? '기본 재생기로 되돌리기' : '다른 재생기로 재생') : this.isHls() ? '다른 방식으로 재생' : '기본 방식으로 되돌리기'}</span>`, () => { this.closeMenu(); this.switchWay(); });
      if (this.mode === 'main' && !(this.cur && this.cur.audio))
        add(`${ic('camera')}장면 저장<span class="k">S</span>`, () => { this.closeMenu(); this.snapshot(); });
      add(`${ic('chart')}재생 정보`, () => { this.toggleStats(); this.closeMenu(); });
    } else if (page === 'quality') {
      head('화질');
      const auto = this.prefQ === 'auto' || !this.prefQ;
      add('자동' + (auto ? ` <span class="k">${this.qLabel()}</span>` : ''), () => { this.setQuality('auto'); this.closeMenu(); }, auto ? 'on' : '');
      const curH = this.qHeight();
      for (const o of this.qualityOptions()) {
        add(`${o.label}${o.tag ? ` <span class="k">${o.tag}</span>` : ''}`, () => { this.setQuality(String(o.h)); this.closeMenu(); }, !auto && curH === o.h ? 'on' : '');
      }
    } else if (page === 'audio') {
      head('오디오 언어');
      for (const a of this.audioTracks()) add(esc(a.name), () => {
        if (this.eng.tvn) { // 안드로이드 재생기
          this.audLang = a.lang; this._aswT = performance.now();
          if (!a.on) this.eng.nSetLang(a.lang);
          this.toastIn('오디오: ' + a.name); this.closeMenu(); return;
        }
        const t = (this.eng.hls.audioTracks || [])[a.id];
        if (t) this.audLang = Player.langOf(t.lang);
        this._aswT = performance.now(); // 트랙을 바꾸는 동안 잠깐 소리가 비는 것을 '소리 없음'으로 보지 않게
        this.eng.hls.audioTrack = a.id; this.toastIn('오디오: ' + a.name); this.closeMenu();
      }, a.on ? 'on' : '');
    } else if (page === 'daudio') {
      head('오디오 언어');
      const curL = this.curAud ? Player.langOf(this.curAud.lang) : '';
      for (const x of this.dashLangs()) add(esc(x.name), () => {
        this.closeMenu();
        if (x.lang === curL) return;
        this.audLang = x.lang;
        const t = v.currentTime, playing = !v.paused;
        this.toastIn('오디오: ' + x.name, 2000);
        this.startEngine(t).then(() => { this.setupCaptions(); if (playing) this.play(); });
      }, x.lang === curL ? 'on' : '');
    } else if (page === 'laudio') {
      head('소리 트랙');
      for (const a of (this.info.localAudio || [])) add(esc(a.name), () => {
        this.closeMenu();
        const t = v.currentTime, id = this.info.id;
        this.toastIn('소리 트랙을 바꾸는 중…', 2500);
        API.get('/api/play?id=' + encodeURIComponent(id) + '&a=' + a.i).then(ni => { this.info = ni; return this.startEngine(t); }).then(() => { this.setupCaptions(); this.play(); }).catch(e => this.showErr(e.message));
      }, a.i === (this.info.aidx || 0) ? 'on' : '');
    } else if (page === 'speed') {
      head('재생 속도');
      SPEEDS.forEach(s => add(s === 1 ? '보통' : s + 'x', () => { v.playbackRate = s; this.closeMenu(); }, v.playbackRate === s ? 'on' : ''));
    } else if (page === 'cc') {
      head('자막');
      add('사용 안 함', () => { this.setupCaptions(null); S.captions = false; if (this.info && this.info.local) this.localCapOff = true; saveSettings({ captions: false }); this.closeMenu(); }, !this.capCur ? 'on' : '');
      for (const c of this.info.captions) add(esc(c.name), () => {
        S.captions = true; S.captionLang = c.lang.replace('-orig', ''); saveSettings({ captions: true, captionLang: S.captionLang });
        this.setupCaptions(c); this.closeMenu();
      }, this.capCur && this.capCur.url === c.url ? 'on' : '');
    } else if (page === 'aitr' && window.AITrans) {
      AITrans.menu(this, add, head);
    }
    this.el.appendChild(m);
    this.menuEl = m; this.menuOpen = true; this.ui();
    // 영상 칸이 낮으면 메뉴 위쪽이 칸 밖으로 잘리던 것: 칸(과 화면) 안에 들어가게 높이를 줄이고, 넘치면 스크롤 (맨 위부터)
    // 안드로이드 폰·TV 는 android.js 가 화면 아래 시트(plSheet)로 옮기므로 여기서 손대지 않음
    if (!window.TDAndroid) {
      this._menuFit = () => this.fitMenu(m);
      this.fitMenu(m);
      window.addEventListener('resize', this._menuFit);
    }
    // PC: 마우스를 메뉴(와 ⚙ 버튼)에서 멀리 옮기면 잠시 뒤 저절로 닫힘 (⋮ 메뉴와 같게)
    if (!window.TDAndroid) {
      const btn = this.$('.b-set');
      this._menuMove = (e) => {
        if (this.menuEl !== m) return;
        const near = (el, pad) => { if (!el || !el.isConnected) return false; const r = el.getBoundingClientRect(); return e.clientX > r.left - pad && e.clientX < r.right + pad && e.clientY > r.top - pad && e.clientY < r.bottom + pad; };
        if (near(m, 48) || near(btn, 24)) { clearTimeout(this._menuAwayT); this._menuAwayT = null; return; }
        if (!this._menuAwayT) this._menuAwayT = setTimeout(() => { this._menuAwayT = null; if (this.menuEl === m) this.closeMenu(); }, 450);
      };
      document.addEventListener('mousemove', this._menuMove, { passive: true });
    }
  }
  fitMenu(m) {
    if (this.menuEl !== m || !m.isConnected) return;
    m.style.maxHeight = '';
    const pad = 8;
    const pr = this.el.getBoundingClientRect();
    const topLimit = Math.max(0, -pr.top) + pad;           // 칸 위쪽 (칸이 화면 위로 밀려 있으면 화면 위쪽)
    const over = topLimit - m.offsetTop;                   // offsetTop 은 .pl 기준, 애니메이션(transform)과 상관없음
    if (over > 0) m.style.maxHeight = Math.max(80, m.offsetHeight - over) + 'px';
    m.scrollTop = 0;
  }
  closeMenu() {
    if (this._menuFit) { window.removeEventListener('resize', this._menuFit); this._menuFit = null; }
    if (this._menuMove) { document.removeEventListener('mousemove', this._menuMove); this._menuMove = null; }
    clearTimeout(this._menuAwayT); this._menuAwayT = null;
    const was = this.menuOpen;
    if (this.menuEl) this.menuEl.remove(); this.menuEl = null; this.menuOpen = false;
    if (was) this.ui(); // 메뉴를 닫으면 잠시 뒤 조작 막대도 사라지게
  }
  stallTip() { this.toastIn('자꾸 멈춰요. 화질을 낮추면 부드러워질 수 있어요 (설정 › 화질)', 6000); }
  // 재생 정보 줄들 (웹 유튜브의 '전문가용 통계'처럼)
  // 재생 정보: 지금 실제로 쓰고 있는 것만, 영어 이름으로 (고를 수 있는 목록·설정 설명은 빼고)
  statsLines() {
    if (this.fr) {
      const f = this.fr, t = this.v.currentTime || 0;
      return ['재생 방식      유튜브 공식 플레이어 (브라우저 모드)', '화질           ' + (f.quality() || '?') + ' (유튜브가 정함)', '위치           ' + fmtTime(t) + ' / ' + fmtTime(this.duration() || 0), '받아 둔 앞부분 ' + f.bufferedAhead().toFixed(1) + '초', '광고           Brave 광고 차단'];
    }
    const v = this.v, q = v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality() : {};
    const c = this.cur || {}, e = this.eng, i = this.info || {};
    const dpr = window.devicePixelRatio || 1, r = this.el.getBoundingClientRect();
    const sec = (ms) => ms > 0 ? (ms / 1000).toFixed(2) + ' s' : '-';
    let player = '', vfmt = '', vkbps = 0, afmt = '';
    if (e && e.tvn) player = 'ExoPlayer · HLS';
    else if (e && e.native) player = 'AVPlayer · HLS';
    else if (this.isHls()) player = 'hls.js';
    else if (c.offline) player = 'Offline file';
    else if (c.compat) player = 'Progressive';
    else if (e) player = 'DASH (MSE)';
    if (this.isHls() && e) {
      const cl = e.current(), hl = e.hls && e.hls.levels && cl ? e.hls.levels[cl.id] : null;
      if (cl) { vfmt = `${cl.w || '?'}x${cl.h}@${Math.round(cl.fps || 0) || '?'} · ${(hl && (hl.attrs && hl.attrs.CODECS ? hl.attrs.CODECS.split(',').find(x => !/^mp4a|^opus/.test(x)) : hl.videoCodec)) || cl.codec || '?'}`; vkbps = cl.kbps; }
      const at = e.hls && e.hls.audioTracks && e.hls.audioTracks[e.hls.audioTrack];
      const acod = hl && hl.audioCodec;
      afmt = (acod || 'mp4a') + (at && (at.groupId === '234' || at.groupId === '233') ? ' · ' + (at.groupId === '234' ? 128 : 48) + ' kbps' : '');
    } else if (c.mime) {
      vfmt = `${c.w || '?'}x${c.h || '?'}@${c.fps || '?'} · ${(c.mime.match(/codecs="([^"]+)"/) || [])[1] || c.codec || '?'}${c.hdr ? ' · HDR' : ''}`; vkbps = c.kbps || 0;
      const au = this.curAud; if (au) afmt = `${(au.mime.match(/codecs="([^"]+)"/) || [])[1] || '?'} · ${Math.round(au.kbps || 0)} kbps${au.lang ? ' · ' + au.lang : ''}`;
    }
    const drop = q.totalVideoFrames ? ` (${(100 * (q.droppedVideoFrames || 0) / q.totalVideoFrames).toFixed(1)}%)` : '';
    const gdb = this.gainDb || 0;
    const lines = [
      `Video ID    ${i.id || ''}${i.live ? ' · live' : ''}`,
      `Player      ${player || '-'}`,
      `Video       ${vfmt || '-'}${vkbps ? ' · ' + Math.round(vkbps) + ' kbps' : ''}`,
      `Audio       ${afmt || '-'}`,
      `Output      ${v.videoWidth}x${v.videoHeight}`,
      `Viewport    ${Math.round(r.width * dpr)}x${Math.round(r.height * dpr)}`,
      `Volume      ${Math.round((v.muted ? 0 : v.volume) * 100)}%${S.normalize ? ` · norm ${gdb > 0 ? '+' : ''}${gdb.toFixed(1)} dB` : ''}`,
      `Buffer      ${e ? e.bufferedAhead().toFixed(1) : 0} s`,
      `Speed       ${e ? Math.round(e.kbps()) : 0} kbps${e && e.hls ? ' · est ' + Math.round(e.hls.bandwidthEstimate / 1000) + ' kbps' : ''}`,
      `Dropped     ${q.droppedVideoFrames || 0} / ${q.totalVideoFrames || 0}${drop}`,
      `Startup     info ${sec(this.tm && this.tm.info)} · first frame ${sec(this.tm && this.tm.first)}`,
    ];
    return lines.concat(this.liveStats());
  }
  toggleStats() {
    const box = this.$('.statsBox'), b = box.querySelector('.stT');
    const x = box.querySelector('.stX');
    if (!x.onclick) x.onclick = (e) => { e.stopPropagation(); e.preventDefault(); if (box.classList.contains('on')) this.toggleStats(); };
    ['pointerdown', 'touchstart', 'dblclick'].forEach(ev => x.addEventListener(ev, (e) => e.stopPropagation(), { passive: true }));
    if (box.classList.toggle('on')) {
      const upd = () => {
        try { b.textContent = this.statsLines().join('\n'); } catch (e) { b.textContent = 'Stats error: ' + e.message; }
        this.fitStats();
      };
      upd(); this.statsTimer = setInterval(upd, 1000);
    } else clearInterval(this.statsTimer);
  }

  // ---------- 다음 영상 카운트다운 ----------
  showNext(item, secs, go, cancel) {
    const o = this.$('.nextOv');
    o.innerHTML = `<div class="cnt">다음 동영상 <b class="n">${secs}</b>초 후 재생</div>
      <div class="nx"><img src="${esc(item.thumb || '')}"><div><div class="nt">${esc(item.title)}</div><div class="st">${esc(item.channel || '')}</div></div></div>
      <div style="display:flex;gap:10px;margin-top:6px"><button class="btn">취소</button><button class="btn pri">${ic('play')}지금 재생</button></div>`;
    o.classList.add('on');
    let n = secs;
    const [bc, bp] = o.querySelectorAll('button');
    const stop = () => { clearInterval(this.nextT); o.classList.remove('on'); };
    bc.onclick = (e) => { e.stopPropagation(); stop(); cancel && cancel(); };
    bp.onclick = (e) => { e.stopPropagation(); stop(); go(); };
    this.nextT = setInterval(() => { n--; o.querySelector('.n').textContent = n; if (n <= 0) { stop(); go(); } }, 1000);
  }
  hideNext() { clearInterval(this.nextT); this.$('.nextOv').classList.remove('on'); }

  // ---------- 끝난 뒤 화면: 다시 보기 + 추천 영상 (유튜브 앱처럼) ----------
  showEnd(items, onPick) {
    const o = this.$('.endOv'); if (!o) return;
    this.setIcon('.b-play', 'replay'); this.setIcon('.m-play', 'replay');
    items = (items || []).slice(0, 12);
    o.innerHTML = `<button class="btn sm white eRe">${ic('replay', 'sm')}다시 보기</button>
      <div class="eWrap"><div class="eRow hscroll">${items.map((it, i) => `<div class="eCard" data-i="${i}">
        <div class="eTh">${typeof thumbImg === 'function' ? thumbImg(it, 'alt=""') : `<img src="${esc(it.thumb || '')}" loading="lazy" alt="">`}${it.duration ? `<span class="eDur">${esc(it.duration)}</span>` : ''}</div>
        <div class="eT">${esc(it.title || '')}</div><div class="eS">${esc([it.channel, it.views].filter(Boolean).join(' • '))}</div></div>`).join('')}</div></div>`;
    const row = o.querySelector('.eRow');
    o.querySelector('.eRe').onclick = (e) => { e.stopPropagation(); this.hideEnd(); const sb = this.$('.statsBox'); if (sb.classList.contains('on')) this.toggleStats(); this.seek(0); this.play(); };
    row.querySelectorAll('.eCard').forEach(c => c.onclick = (e) => { e.stopPropagation(); const it = items[+c.dataset.i]; if (it && onPick) onPick(it); });
    o.classList.toggle('noItems', !items.length);
    o.classList.add('on');
    if (typeof hScroll === 'function') hScroll(row); // 넘칠 때만 양쪽에 형광 ‹ ›
    row.addEventListener('click', (e) => { if (e.target.closest('.hsBtn')) e.stopPropagation(); });
    this.ui();
  }
  hideEnd() {
    const o = this.$('.endOv'); if (!o || !o.classList.contains('on')) return;
    o.classList.remove('on'); o.innerHTML = '';
    if (this.v.paused) { this.setIcon('.b-play', 'play'); this.setIcon('.m-play', 'play'); }
  }

  // ---------- 키보드 (영상 보기 화면에서) ----------
  key(e) {
    const v = this.v, k = e.key;
    const d = this.duration();
    switch (k) {
      case ' ': case 'k': case 'K': this.toggle(); break;
      case 'ArrowLeft': this.seek(v.currentTime - 5); this.toastIn('-5초', 600); break;
      case 'ArrowRight': this.seek(v.currentTime + 5); this.toastIn('+5초', 600); break;
      case 'j': case 'J': this.seek(v.currentTime - 10); this.toastIn('-10초', 600); break;
      case 'l': case 'L': this.seek(v.currentTime + 10); this.toastIn('+10초', 600); break;
      case 'ArrowUp': v.muted = false; v.volume = Math.min(1, v.volume + 0.05); S.volume = v.volume; saveSettingsLater({ volume: v.volume }); this.toastIn('볼륨 ' + Math.round(v.volume * 100) + '%', 700); break;
      case 'ArrowDown': v.volume = Math.max(0, v.volume - 0.05); S.volume = v.volume; saveSettingsLater({ volume: v.volume }); this.toastIn('볼륨 ' + Math.round(v.volume * 100) + '%', 700); break;
      case 'm': case 'M': v.muted = !v.muted; this.toastIn(v.muted ? '음소거' : '소리 켬', 700); break;
      case 'f': case 'F': this.toggleFS(); break;
      case 'c': case 'C': this.toggleCaptions(); break;
      case 't': case 'T': this.o.onTheater && this.o.onTheater(); break;
      case 'i': case 'I': this.togglePiP(); break;
      case 'r': case 'R': if (e.shiftKey && this.recOK()) this.recToggle(); else if (this.info && !this.info.live) this.abStep(); break;
      case 's': case 'S': this.snapshot(); break;
      case '>': v.playbackRate = SPEEDS[Math.min(SPEEDS.length - 1, SPEEDS.indexOf(v.playbackRate) + 1)] || 1; break;
      case '<': v.playbackRate = SPEEDS[Math.max(0, SPEEDS.indexOf(v.playbackRate) - 1)] || 1; break;
      case 'Home': this.seek(0); break;
      case 'End': this.seek(d - 1); break;
      case ',': if (v.paused) this.seek(v.currentTime - 1 / 30); break;
      case '.': if (v.paused) this.seek(v.currentTime + 1 / 30); break;
      case 'N': if (e.shiftKey) { this.goNext(); break; } return false;
      case 'P': if (e.shiftKey) { this.goPrev(); break; } return false;
      default:
        if (/^[0-9]$/.test(k) && d) { this.seek(d * (+k) / 10); break; }
        return false;
    }
    this.ui();
    return true;
  }
}

// 예전 판이 남긴 '다른 방식으로만 열 영상' 목록 지우기 (이제 기억하지 않음)
try { localStorage.removeItem('td.dashIds'); localStorage.removeItem('td.dashIdsV'); } catch (e) { }

// ---------- TV: 안드로이드 기본 영상 재생기에서 돌아옴 ----------
const TVNative = { p: null, id: '', again: 0, lastId: '' };
window.tdNativeDone = (r) => {
  const p = TVNative.p; TVNative.p = null; if (!p || !r) return;
  if (r.error) { // 그 재생기로 못 틀면 앱 화면 안에서 꽉 채워 이어서
    toast('안드로이드 재생기로 열지 못해서 앱 재생기로 볼게요');
    IosFS.toggle(p.el, (fs) => p.fsCb(fs)); p.v.play().catch(() => { });
    return;
  }
  if (r.ended) { // 영상이 끝남: 앱에서 끝난 것으로 → 다음 영상이 열리면 다시 안드로이드 재생기로
    TVNative.again = Date.now(); TVNative.lastId = TVNative.id;
    try { p.seek(Math.max(0, p.duration() - 0.3)); p.v.play().catch(() => { }); } catch (e) { }
    return;
  }
  if (r.pos >= 0 && !(p.info && p.info.live)) p.seek(r.pos);
  if (r.playing) p.v.play().catch(() => { });
};
document.addEventListener('playing', (e) => {
  if (!TVNative.again || Date.now() - TVNative.again > 90000) return;
  const P = typeof Watch !== 'undefined' && Watch.player; if (!P || e.target !== P.v) return;
  const id = (P.meta && P.meta.id) || (P.info && P.info.id); if (!id || id === TVNative.lastId) return;
  TVNative.again = 0; setTimeout(() => P.toggleFS(), 500);
}, true);
