'use strict';
// ============ 재생 엔진 ============
// 유튜브 DASH(mp4) 영상·소리 스트림을 MSE로 합쳐 재생한다.
// - sidx(구간 색인)를 읽어 필요한 구간만 Range 요청 → 빠른 시작·자유로운 탐색
// - 영상/소리가 한 MediaSource에 들어가므로 싱크가 어긋나지 않음
// 실시간 방송은 hls.js, 둘 다 안 되면 360p 단일 파일로 재생

const Engine = (() => {
  const u32 = (b, o) => (b[o] << 24 | b[o + 1] << 16 | b[o + 2] << 8 | b[o + 3]) >>> 0;
  const u64 = (b, o) => u32(b, o) * 4294967296 + u32(b, o + 4);
  const typ = (b, o) => String.fromCharCode(b[o], b[o + 1], b[o + 2], b[o + 3]);

  async function fetchRange(url, start, end, signal) {
    const r = await fetch(url, { headers: { Range: `bytes=${start}-${end}` }, signal, cache: 'no-store' });
    if (!r.ok) {
      let msg = 'HTTP ' + r.status;
      try { const j = await r.json(); if (j.error) msg = j.error; } catch (e) { }
      const err = new Error(msg); err.status = r.status; throw err;
    }
    return new Uint8Array(await r.arrayBuffer());
  }

  class Track {
    constructor(eng, kind, fmt) {
      this.eng = eng; this.kind = kind; this.fmt = fmt;
      this.url = `/v/${eng.id}/${fmt.id}`;
      this.size = fmt.size;
      this.segs = []; this.busy = false; this.ctrl = null; this.sb = null;
      this.bytes = 0; this.ms = 0;
    }
    async loadIndex() {
      let want = Math.min(this.size - 1, 98303);
      let head = await fetchRange(this.url, 0, want, this.eng.abort.signal);
      let o = 0, moovEnd = -1, sidxAt = -1, sidxSize = 0;
      while (o + 8 <= head.length) {
        let size = u32(head, o); const t = typ(head, o + 4); let hdr = 8;
        if (size === 1) { size = u64(head, o + 8); hdr = 16; }
        if (size === 0) size = this.size - o;
        if (t === 'moov') moovEnd = o + size;
        if (t === 'sidx') { sidxAt = o; sidxSize = size; break; }
        if (t === 'moof' || t === 'mdat') break;
        o += size;
      }
      if (moovEnd < 0 || sidxAt < 0) throw new Error('색인 없음');
      if (sidxAt + sidxSize > head.length) {
        const more = await fetchRange(this.url, head.length, sidxAt + sidxSize - 1, this.eng.abort.signal);
        const nb = new Uint8Array(head.length + more.length); nb.set(head); nb.set(more, head.length); head = nb;
      }
      if (moovEnd > head.length) throw new Error('초기화 구간이 너무 큼');
      this.init = head.slice(0, moovEnd);
      // sidx
      let p = sidxAt + 8;
      const ver = head[p]; p += 4;
      p += 4; // reference_ID
      const scale = u32(head, p); p += 4;
      let ept, first;
      if (ver === 0) { ept = u32(head, p); first = u32(head, p + 4); p += 8; }
      else { ept = u64(head, p); first = u64(head, p + 8); p += 16; }
      p += 2;
      const count = head[p] << 8 | head[p + 1]; p += 2;
      let off = sidxAt + sidxSize + first, t = ept;
      for (let i = 0; i < count; i++) {
        const ref = u32(head, p), dur = u32(head, p + 4); p += 12;
        const sz = ref & 0x7fffffff;
        this.segs.push({ t0: t / scale, t1: (t + dur) / scale, o0: off, o1: off + sz - 1, st: 0, tries: 0, at: 0 });
        off += sz; t += dur;
      }
      if (!this.segs.length) throw new Error('구간 없음');
    }
    end() { return this.segs.length ? this.segs[this.segs.length - 1].t1 : 0; }
    covered(s) {
      const b = this.sb.buffered, a = s.t0 + 0.2, z = Math.min(s.t1, this.eng.duration || s.t1) - 0.25;
      for (let i = 0; i < b.length; i++) if (b.start(i) <= a && b.end(i) >= z) return true;
      return false;
    }
    idxAt(t) {
      const s = this.segs;
      let lo = 0, hi = s.length - 1;
      while (lo < hi) { const m = (lo + hi + 1) >> 1; if (s[m].t0 <= t) lo = m; else hi = m - 1; }
      return lo;
    }
    appendAsync(data) {
      return new Promise((res, rej) => {
        const sb = this.sb;
        const done = () => { sb.removeEventListener('updateend', done); sb.removeEventListener('error', fail); res(); };
        const fail = () => { sb.removeEventListener('updateend', done); sb.removeEventListener('error', fail); rej(new Error('append 오류')); };
        sb.addEventListener('updateend', done); sb.addEventListener('error', fail);
        try { sb.appendBuffer(data); } catch (e) { sb.removeEventListener('updateend', done); sb.removeEventListener('error', fail); rej(e); }
      });
    }
    removeAsync(a, b) {
      return new Promise((res) => {
        const sb = this.sb;
        if (b <= a) return res();
        const done = () => { sb.removeEventListener('updateend', done); res(); };
        sb.addEventListener('updateend', done);
        try { sb.remove(a, b); } catch (e) { sb.removeEventListener('updateend', done); res(); }
      });
    }
    async fill() {
      const eng = this.eng, v = eng.video;
      if (this.busy || eng.dead || !this.sb || this.sb.updating) return;
      const t = v.currentTime, ahead = this.kind === 'audio' ? eng.ahead * 1.6 : eng.ahead;
      const i0 = this.idxAt(t), now = performance.now();
      let start = -1;
      for (let i = i0; i < this.segs.length && this.segs[i].t0 < t + ahead; i++) {
        const s = this.segs[i];
        if (s.st === 2 && !this.covered(s) && now - s.at > 1500 && s.tries < 3) { s.st = 0; }
        if (s.st === 0) { start = i; break; }
      }
      if (start < 0) { eng.maybeEnd(); return; }
      // 이어진 구간을 묶어 한 번에 (최대 4MB / 6개)
      let end = start;
      while (end + 1 < this.segs.length && end - start < 5 && this.segs[end + 1].st === 0 &&
        this.segs[end + 1].t0 < t + ahead && this.segs[end + 1].o1 - this.segs[start].o0 < 4e6) end++;
      this.busy = true;
      const segs = this.segs.slice(start, end + 1);
      segs.forEach(s => s.st = 1);
      const ctrl = new AbortController(); this.ctrl = ctrl;
      const gen = eng.gen;
      try {
        const t0 = performance.now();
        const data = await fetchRange(this.url, segs[0].o0, segs[segs.length - 1].o1, ctrl.signal);
        this.ms += performance.now() - t0; this.bytes += data.length;
        eng.netBytes += data.length; eng.netMs += performance.now() - t0;
        if (eng.dead) return;
        await this.evict();
        try { await this.appendAsync(data); }
        catch (e) {
          if (e.name === 'QuotaExceededError') {
            await this.evict(true);
            await this.appendAsync(data);
          } else throw e;
        }
        const at = performance.now();
        segs.forEach(s => { s.st = 2; s.at = at; s.tries++; });
        eng.errors = 0;
      } catch (e) {
        segs.forEach(s => { if (s.st === 1) s.st = 0; });
        if (e.name !== 'AbortError' && !eng.dead && gen === eng.gen) {
          eng.errors++;
          console.warn('segment', this.kind, e);
          if (eng.errors > 6) eng.fail(e.message || '영상 조각을 받지 못했습니다');
          else await new Promise(r => setTimeout(r, 400 * eng.errors));
        }
      } finally {
        this.busy = false; if (this.ctrl === ctrl) this.ctrl = null;
        eng.pump();
      }
    }
    async evict(hard) {
      const v = this.eng.video, b = this.sb.buffered, t = v.currentTime;
      if (!b.length) return;
      const keepBehind = hard ? 4 : 25;
      if (b.start(0) < t - keepBehind - 5) {
        const z = t - keepBehind;
        await this.removeAsync(0, z);
        this.segs.forEach(s => { if (s.t1 <= z && s.st === 2) s.st = 0; });
      }
      if (hard) {
        const far = t + this.eng.ahead * 0.6;
        await this.removeAsync(far, Infinity);
        this.segs.forEach(s => { if (s.t0 >= far && s.st === 2) s.st = 0; });
      }
    }
    abortFetch() { if (this.ctrl) { this.ctrl.abort(); this.ctrl = null; } }
  }

  class Dash {
    constructor(video, opts) {
      this.video = video; this.id = opts.id; this.duration = opts.duration || 0;
      this.ahead = opts.ahead || 45; this.onFail = opts.onFail || (() => { });
      this.abort = new AbortController(); this.dead = false; this.gen = 0; this.errors = 0;
      this.netBytes = 0; this.netMs = 0;
      this.vt = new Track(this, 'video', opts.video);
      this.at = opts.audio ? new Track(this, 'audio', opts.audio) : null;
      this.tracks = [this.vt, this.at].filter(Boolean);
      this._onSeek = () => { this.gen++; this.tracks.forEach(t => { t.abortFetch(); t.segs.forEach(s => s.tries = 0); }); this.pump(); };
      this._tick = setInterval(() => this.pump(), 500);
    }
    async start(t) {
      await Promise.all(this.tracks.map(tr => tr.loadIndex()));
      if (this.dead) return;
      // 아이폰(iOS 17.1+)은 MediaSource 대신 ManagedMediaSource 만 있음. PC·안드로이드는 그대로 MediaSource
      const managed = !window.MediaSource && !!window.ManagedMediaSource;
      if (managed) this.video.disableRemotePlayback = true; // ManagedMediaSource 는 AirPlay 대체 소스가 없으면 이걸 꺼야 열림
      const ms = this.ms = new (window.MediaSource || window.ManagedMediaSource)();
      this.url = URL.createObjectURL(ms);
      this.video.src = this.url;
      await new Promise((res, rej) => {
        ms.addEventListener('sourceopen', res, { once: true });
        setTimeout(() => rej(new Error('MediaSource 열기 실패')), 8000);
      });
      if (this.dead) return;
      const dur = Math.max(...this.tracks.map(tr => tr.end()));
      this.duration = dur || this.duration;
      try { ms.duration = this.duration; } catch (e) { }
      // SourceBuffer는 데이터를 넣기 전에 모두 만들어야 함
      for (const tr of this.tracks) { tr.sb = ms.addSourceBuffer(tr.fmt.mime); tr.sb.mode = 'segments'; }
      await Promise.all(this.tracks.map(tr => tr.appendAsync(tr.init)));
      if (t > 0) this.video.currentTime = Math.min(t, this.duration - 1);
      this.video.addEventListener('seeking', this._onSeek);
      this.pump();
    }
    pump() {
      if (this.dead || !this.ms || this.ms.readyState === 'closed') return;
      for (const tr of this.tracks) if (tr.sb) tr.fill();
    }
    maybeEnd() {
      if (this.ms.readyState !== 'open') return;
      const t = this.video.currentTime;
      if (this.tracks.some(tr => !tr.sb || tr.sb.updating || tr.busy || tr.segs.some(s => s.t1 > t + 0.5 && s.st !== 2))) return;
      try { this.ms.endOfStream(); } catch (e) { }
    }
    bufferedAhead() {
      const v = this.video, b = v.buffered, t = v.currentTime;
      for (let i = 0; i < b.length; i++) if (b.start(i) <= t + 0.3 && b.end(i) >= t) return b.end(i) - t;
      return 0;
    }
    kbps() { return this.netMs > 0 ? this.netBytes * 8 / this.netMs : 0; }
    fail(msg) { if (this.dead) return; this.onFail(msg); }
    destroy() {
      this.dead = true; this.abort.abort(); clearInterval(this._tick);
      this.tracks.forEach(t => t.abortFetch());
      this.video.removeEventListener('seeking', this._onSeek);
      try { if (this.ms && this.ms.readyState === 'open') this.ms.endOfStream(); } catch (e) { }
      if (this.url) URL.revokeObjectURL(this.url);
    }
  }

  // ---- 화질 고르기 ----
  const support = {};
  function supported(mime) {
    const MSC = window.MediaSource || window.ManagedMediaSource; // 아이폰은 ManagedMediaSource
    if (!(mime in support)) support[mime] = !!(MSC && MSC.isTypeSupported(mime));
    return support[mime];
  }
  // ---- 그래픽카드로 바로 풀 수 있는지 (MediaCapabilities, 처음에 한 번 물어 둠) ----
  // 성능 위주: 같은 화질이면 VP9(유튜브 웹과 같음) → AV1 → H.264. 하드웨어로 못 푸는 코덱·화질은 피함
  const HW = {}; // 'vp09-2160' → true/false
  const HWQ = { vp09: 'video/webm; codecs="vp09.00.51.08"', av01: 'video/mp4; codecs="av01.0.12M.08"', avc1: 'video/mp4; codecs="avc1.640028"' };
  const HWS = { 1080: [1920, 1080, 6e6], 1440: [2560, 1440, 12e6], 2160: [3840, 2160, 25e6], 4320: [7680, 4320, 60e6] };
  const hwReady = (async () => {
    const mc = navigator.mediaCapabilities; if (!mc || !mc.decodingInfo) return;
    const jobs = [];
    for (const c in HWQ) for (const h in HWS) {
      if (c === 'avc1' && +h > 1080) continue;
      const [w, hh, br] = HWS[h];
      jobs.push(mc.decodingInfo({ type: 'media-source', video: { contentType: HWQ[c], width: w, height: hh, bitrate: br, framerate: 60 } })
        .then(r => { HW[c + '-' + h] = !!(r.supported && r.smooth && r.powerEfficient); }).catch(() => { }));
    }
    await Promise.all(jobs);
  })();
  // 모르면: VP9·H.264는 된다고 보고, AV1·8K는 안 된다고 봄
  function hwOk(codec, h) {
    const k = h > 2160 ? 4320 : h > 1440 ? 2160 : h > 1080 ? 1440 : 1080;
    const v = HW[codec + '-' + k];
    if (v !== undefined) return v;
    return codec === 'av01' ? false : k <= 2160;
  }
  function codecRank(codecPref) {
    if (codecPref === 'avc1') return ['avc1', 'vp09', 'av01'];
    if (codecPref === 'av01') return ['av01', 'vp09', 'avc1'];
    return ['vp09', 'av01', 'avc1'];
  }
  function usable(info, codecPref) {
    let v = (info.video || []).filter(f => supported(f.mime));
    if (codecPref === 'avc1') { const a = v.filter(f => f.codec === 'avc1'); if (a.length) v = v.filter(f => f.codec === 'avc1' || (f.h > Math.max(...a.map(x => x.h)))); }
    // 같은 화질(높이·fps·HDR)은 하나만: 하드웨어로 풀리는 것 중 코덱 우선순위(자동: VP9 → AV1 → H.264)
    const rk = codecRank(codecPref), score = (f) => (hwOk(f.codec, shortSide(f)) ? 0 : 10) + Math.max(0, rk.indexOf(f.codec));
    const seen = new Map();
    for (const f of v) {
      const key = Math.min(f.h, f.w || f.h) + '/' + (f.fps > 30 ? 60 : 30) + '/' + (f.hdr ? 1 : 0);
      if (!seen.has(key) || score(f) < score(seen.get(key))) seen.set(key, f);
    }
    return [...seen.values()].filter(f => !f.hdr || window.matchMedia('(dynamic-range: high)').matches);
  }
  function shortSide(f) { return Math.min(f.h, f.w || f.h); }
  // pref: 'auto' 또는 숫자(높이). auto는 화면 크기에 맞춤(cap: 상한)
  function pick(list, pref, boxH, cap) {
    if (!list.length) return null;
    let L = [...list].sort((a, b) => shortSide(a) - shortSide(b) || (a.fps || 0) - (b.fps || 0));
    if (cap && cap !== 'auto') { const c = L.filter(f => shortSide(f) <= +cap); if (c.length) L = c; }
    if (pref && pref !== 'auto') {
      const le = L.filter(f => shortSide(f) <= +pref);
      return le.length ? le.filter(f => shortSide(f) === shortSide(le[le.length - 1])).pop() : L[0];
    }
    // 자동(성능 위주): 영상 칸 크기와 상관없이 그래픽카드가 부드럽게 푸는 것 중 가장 높은 화질 (같은 높이면 fps 높은 것)
    const ok = L.filter(f => hwOk(f.codec, shortSide(f)));
    const T = ok.length ? ok : L;
    return T.filter(f => shortSide(f) === shortSide(T[T.length - 1])).pop();
  }

  let hlsLoading = null;
  function loadHls() {
    if (window.Hls) return Promise.resolve();
    if (!hlsLoading) hlsLoading = new Promise((res, rej) => {
      const s = document.createElement('script'); s.src = '/hls.min.js';
      s.onload = res; s.onerror = () => { hlsLoading = null; rej(new Error('hls.js 로드 실패')); };
      document.head.appendChild(s);
    });
    return hlsLoading;
  }
  // HLS: 실시간 방송, 그리고 바로 시작할 수 있는 일반 영상(유튜브 HLS)
  class HlsEng {
    constructor(video, url, onFail, opt = {}) { this.video = video; this.url = url; this.onFail = onFail; this.opt = opt; this.isHls = true; }
    async start() {
      if (window.TVNV && TVNV.can(this.opt)) return this.startTVN(); // TV: 안드로이드 기본 영상 재생기 (tvnative.js)
      // 아이폰(MediaSource 없음): hls.js 대신 아이폰 자체 HLS 재생기. 아이패드·PC·안드로이드는 그대로 hls.js
      if (window.TDiOS && !window.MediaSource && this.video.canPlayType('application/vnd.apple.mpegurl') && typeof S !== 'undefined' && S.iosPlayer === 'native') return this.startNative(); // 기본은 웹 재생기(hls.js)
      await loadHls();
      const live = !!this.opt.live;
      const quick = !!this.opt.quick && !live; // 미리보기: 낮은 화질로 바로 시작, 조금만 받아 둠
      // 안드로이드: 재생 중 해상도가 바뀌면 화면이 멈춘 큰 화면 + 왼쪽 위 작은 화면(또는 일부 확대)으로 깨짐
      // → 화질을 하나로 고정하고, 바꿀 때는 처음부터 새로 붙임
      const lock = this.lock = !!window.TDAndroid && !this.opt.tile;
      const topMode = !quick && !lock && !this.opt.tile && !this.opt.lowest && !(this.opt.cap && this.opt.cap !== 'auto'); // 처음부터 가장 높은 화질
      const h = this.hls = new Hls({
        startPosition: this.opt.start > 0 ? this.opt.start : -1, autoStartLoad: !quick && !lock && !topMode,
        // 성능 위주: 영상 칸 크기로 화질을 낮추지 않음 (멀티뷰 칸만 예외), 미리 넉넉히 받아 둠
        capLevelToPlayerSize: !!this.opt.tile && !this.opt.fixed && !lock,
        maxBufferLength: live ? 30 : quick ? 12 : (this.opt.tile ? 25 : 120), maxMaxBufferLength: quick ? 30 : (this.opt.tile ? 60 : 300),
        maxBufferSize: (this.opt.tile || quick) ? 60e6 : (window.TDAndroid || window.TDiOS ? 150e6 : 300e6),
        backBufferLength: 60, liveSyncDurationCount: 3, enableWorker: true, abrEwmaDefaultEstimate: 4000000,
        fragLoadingMaxRetry: 4, manifestLoadingMaxRetry: 2, levelLoadingMaxRetry: 3,
        // 자막은 화면이 직접 정리해서 띄움(/sub): 재생기 자체 자막·영상 속 방송 자막(CEA-608)은 띄우지 않음 (같이 뜨면 겹쳐 보였음)
        subtitleDisplay: false, enableCEA708Captions: false,
      });
      this.retries = 0;
      h.on(Hls.Events.ERROR, (e, d) => {
        if (!d.fatal && d.details === Hls.ErrorDetails.BUFFER_STALLED_ERROR && !quick && !this.opt.tile) this.stalled();
        if (!d.fatal) return;
        if (d.type === Hls.ErrorTypes.NETWORK_ERROR && ++this.retries < 4) { setTimeout(() => this.hls && this.hls.startLoad(), 800 * this.retries); }
        else if (d.type === Hls.ErrorTypes.MEDIA_ERROR && ++this.retries < 4) h.recoverMediaError();
        else {
          try { navigator.sendBeacon('/api/log', 'hls 실패: ' + d.type + ' ' + d.details + ' ' + String(d.reason || (d.error && d.error.message) || '').slice(0, 120)); } catch (x) { }
          this.onFail(live ? '방송을 불러오지 못했습니다' : '영상을 불러오지 못했습니다 (' + d.details + ')');
        }
      });
      h.on(Hls.Events.FRAG_LOADED, (e, d) => { const st = d.frag && d.frag.stats; if (st && st.loading) { this.bytes = (this.bytes || 0) + st.total; this.ms = (this.ms || 0) + (st.loading.end - st.loading.start); } });
      h.on(Hls.Events.LEVEL_SWITCHED, () => this.opt.onLevel && this.opt.onLevel());
      if (lock) this.watchResize();
      h.loadSource(this.url); h.attachMedia(this.video);
      await new Promise((res, rej) => {
        h.once(Hls.Events.MANIFEST_PARSED, res);
        setTimeout(() => rej(new Error('재생목록을 받지 못했습니다')), 20000);
      });
      this.levels = h.levels.map((l, i) => ({ id: i, h: Math.min(l.height, l.width || l.height), w: l.width, fps: l.frameRate, codec: (l.videoCodec || '').split('.')[0], kbps: l.bitrate / 1000 }));
      await Promise.race([hwReady, new Promise(r => setTimeout(r, 300))]);
      if (lock) {
        const want = this.forcedH > 0 ? this.forcedH : quick ? 360 : (this.opt.cap && this.opt.cap !== 'auto' ? +this.opt.cap : this.topH());
        const i = this.levelFor(want);
        this.lvl = i; h.startLevel = i; h.loadLevel = i;
        h.startLoad(this.opt.start > 0 ? this.opt.start : -1);
        return;
      }
      if (this.opt.lowest && this.levels.length) { // 실시간 소리만: 처음부터 가장 작은 화질만
        let lo = 0; this.levels.forEach((l, i) => { if (l.h < this.levels[lo].h) lo = i; });
        h.autoLevelCapping = lo; h.startLevel = lo; h.nextLoadLevel = lo;
      } else if (this.opt.cap && this.opt.cap !== 'auto') {
        let best = -1; this.levels.forEach((l, i) => { if (l.h <= +this.opt.cap) best = i; });
        if (best >= 0) h.autoLevelCapping = best;
      }
      // 성능 위주: 처음부터 가장 높은 화질로, 받는 속도 추정으로 낮추지 않음 (자꾸 멈추면 알려 주기만)
      if (topMode) {
        const top = this.levelFor(this.topH());
        this.autoTop = top; this.isAuto = true;
        h.startLevel = top; h.loadLevel = top;
        h.startLoad(this.opt.start > 0 ? this.opt.start : -1);
      }
      if (quick && !this.opt.lowest) {
        // 첫 조각은 360p 이하로 작게 받아 빨리 띄우고, 그다음은 속도에 맞춰 (최대 cap까지)
        let lo = 0; this.levels.forEach((l, i) => { if (l.h <= 360 && l.h >= this.levels[lo].h) lo = i; });
        h.startLevel = lo; h.nextLoadLevel = lo;
        h.startLoad(this.opt.start > 0 ? this.opt.start : -1);
      }
    }
    // 높이 want 이하에서 가장 좋은 것 (같은 높이면 fps 높은 것), 없으면 가장 낮은 것
    // 자동일 때 고를 높이: 그래픽카드가 부드럽게 푸는 가장 높은 화질
    topH() {
      const ok = this.levels.filter(l => hwOk(l.codec || 'avc1', l.h));
      return Math.max(...(ok.length ? ok : this.levels).map(l => l.h));
    }
    levelFor(want) {
      const L = this.levels; let best = -1;
      L.forEach((l, i) => { if (l.h <= want && (best < 0 || l.h > L[best].h || (l.h === L[best].h && (l.fps || 0) > (L[best].fps || 0)))) best = i; });
      if (best < 0) best = L.reduce((a, l, i) => (a < 0 || l.h < L[a].h ? i : a), -1);
      return Math.max(0, best);
    }
    // 화질을 바꿀 때: 같은 자리에서 새로 붙여서 해상도 전환이 화면에 섞이지 않게
    async reload() {
      const v = this.video, playing = !v.paused, rate = v.playbackRate, muted = v.muted, vol = v.volume;
      this.opt.start = this.opt.live ? -1 : v.currentTime;
      this.opt.quick = false;
      if (this.hls) this.hls.destroy(); this.hls = null;
      v.removeAttribute('src'); try { v.load(); } catch (e) { }
      await this.start();
      v.playbackRate = rate; v.muted = muted; v.volume = vol;
      if (playing) v.play().catch(() => { });
      this.opt.onLevel && this.opt.onLevel();
    }
    // 자꾸 멈추면: 화질은 그대로 두고(성능 위주, 낮추는 건 사용자가) 한 번 알려 줌
    stalled() {
      const now = Date.now(); this.stalls = (this.stalls || []).filter(t => now - t < 30000); this.stalls.push(now);
      if (this.stalls.length < 3 || this.stallTold) return;
      this.stallTold = true;
      this.opt.onStall && this.opt.onStall();
    }
    // 그래도 크기가 바뀌면 영상 층을 한 번 새로 그리게 함
    watchResize() {
      const v = this.video; if (v._tdRz) return; v._tdRz = 1;
      let last = '';
      v.addEventListener('emptied', () => { last = ''; });
      v.addEventListener('resize', () => {
        const k = v.videoWidth + 'x' + v.videoHeight;
        if (last && k !== last && v.videoWidth) { const d = v.style.display; v.style.display = 'none'; void v.offsetWidth; requestAnimationFrame(() => { v.style.display = d; }); }
        last = k;
      });
    }
    setLevel(i) {
      if (this.native) return this.nSetLevel(i);
      if (!this.hls) return;
      if (!this.lock) {
        if (i < 0 && this.autoTop >= 0) { this.isAuto = true; this.hls.loadLevel = this.autoTop; return; } // 자동 = 가장 높은 화질
        this.isAuto = i < 0; this.hls.currentLevel = i; return;
      }
      const want = i >= 0 && this.levels[i] ? this.levels[i].h : 0;
      if (i >= 0 && i === this.lvl) { this.forcedH = want; return; }
      if (i < 0 && !(this.forcedH > 0)) return;
      this.forcedH = want; this.stalls = [];
      return this.reload();
    }
    auto() { if (this.native) return !(this.nLvl >= 0); return !this.hls || (this.lock ? !(this.forcedH > 0) : (this.isAuto !== undefined ? this.isAuto : this.hls.autoLevelEnabled)); }
    current() {
      if (this.native) { // 아이폰 재생기: 지금 화면 높이에 가장 가까운 화질
        if (this.nLvl >= 0) return this.levels[this.nLvl] || null;
        const vh = Math.min(this.video.videoHeight, this.video.videoWidth || this.video.videoHeight); if (!vh || !this.levels.length) return null;
        return this.levels.reduce((a, l) => (!a || Math.abs(l.h - vh) < Math.abs(a.h - vh) ? l : a), null);
      }
      if (!this.hls) return null; const i = this.hls.currentLevel >= 0 ? this.hls.currentLevel : this.hls.loadLevel; return this.levels[i] || null; }
    get duration() { return this.video.duration; }
    destroy() {
      if (this.tvn) { this.tvn = false; this.native = false; if (this._nErr) this.video.removeEventListener('error', this._nErr); TVNV.detach(); return; }
      if (this.hls) this.hls.destroy(); this.hls = null;
      if (this.native) { this.native = false; const v = this.video; if (this._nErr) v.removeEventListener('error', this._nErr); v.removeAttribute('src'); try { v.load(); } catch (e) { } }
    }
    // TV: 안드로이드 기본 영상 재생기로 HLS 주소를 엶 (영상 칸 뒤에 그림, 화질은 재생기가 알아서)
    startTVN() {
      const v = this.video;
      this.native = true; this.tvn = true; this.levels = []; this.nLvl = -1;
      // 소리 언어: 안드로이드 재생기에는 언어 고르는 창이 없어서 서버가 그 언어만 남긴 재생목록을 줌
      if (this.opt.lang && /\/hls\/master\?/.test(this.url)) { this.nLang = this.opt.lang; this.url = this.url.replace(/&lang=[^&]*/, '') + '&lang=' + encodeURIComponent(this.opt.lang); }
      this.nReadLevels();
      TVNV.attach(v);
      TVNV.load(this.url, this.opt.start, !!this.opt.live, false);
      return new Promise((res, rej) => {
        let done = false;
        const fin = (err) => {
          if (done) return; done = true;
          v.removeEventListener('loadedmetadata', ok); v.removeEventListener('error', bad);
          if (err) {
            try { navigator.sendBeacon('/api/log', '안드로이드 재생기 실패: ' + err + ' ' + this.url.slice(0, 120)); } catch (x) { }
            this.tvn = false; this.native = false; TVNV.detach();
            return rej(new Error(err));
          }
          this._nErr = () => { try { navigator.sendBeacon('/api/log', '안드로이드 재생기 오류: ' + (TVNV.lastErr || '?')); } catch (x) { } this.onFail('영상을 불러오지 못했습니다'); };
          v.addEventListener('error', this._nErr);
          res();
        };
        const ok = () => fin(null);
        const bad = () => fin('영상을 불러오지 못했습니다 (' + (TVNV.lastErr || '?') + ')');
        v.addEventListener('loadedmetadata', ok); v.addEventListener('error', bad);
        setTimeout(() => fin(done ? null : '재생목록을 받지 못했습니다'), 20000);
      });
    }
    // 아이폰 자체 재생기로 HLS 주소를 바로 엶 (화질은 아이폰이 알아서)
    startNative() {
      const v = this.video;
      this.native = true; this.levels = []; this.nLvl = -1;
      this.nReadLevels();
      v.disableRemotePlayback = false;
      v.src = this.url;
      return new Promise((res, rej) => {
        let done = false;
        const fin = (err) => {
          if (done) return; done = true;
          v.removeEventListener('loadedmetadata', ok); v.removeEventListener('error', bad);
          if (err) {
            try { navigator.sendBeacon('/api/log', 'iOS 재생기 실패: ' + err + ' ' + this.url.slice(0, 120)); } catch (x) { }
            return rej(new Error(err));
          }
          if (this.opt.start > 0) try { v.currentTime = this.opt.start; } catch (e) { }
          // 재생 중 오류도 알려 줌
          this._nErr = () => { try { navigator.sendBeacon('/api/log', 'iOS 재생기 오류: ' + (v.error ? v.error.code + ' ' + (v.error.message || '') : '?')); } catch (x) { } this.onFail('영상을 불러오지 못했습니다'); };
          v.addEventListener('error', this._nErr);
          res();
        };
        const ok = () => fin(null);
        const bad = () => fin('영상을 불러오지 못했습니다 (' + (v.error ? v.error.code + ' ' + (v.error.message || '') : '?') + ')');
        v.addEventListener('loadedmetadata', ok); v.addEventListener('error', bad);
        setTimeout(() => { if (v.readyState < 1) fin('재생목록을 받지 못했습니다'); }, 20000);
      });
    }
    bufferedAhead() { const v = this.video, b = v.buffered; for (let i = 0; i < b.length; i++) if (b.start(i) <= v.currentTime + .3 && b.end(i) >= v.currentTime) return b.end(i) - v.currentTime; return 0; }
    kbps() { if (this.native) { const c = this.current(); return c ? c.kbps : 0; } return this.ms ? this.bytes * 8 / this.ms : (this.hls ? this.hls.bandwidthEstimate / 1000 : 0); }
    // 아이폰 재생기: 재생목록(마스터)에서 화질 목록·조각 길이를 읽음 (화질 고르기·실시간 표시·재생 정보용)
    async nReadLevels() {
      try {
        const base = new URL(this.url.replace(/&lang=[^&]*/, ''), location.href); // 언어를 거르기 전 목록 (언어 고르기 메뉴용)
        const txt = await (await fetch(base)).text();
        const ls = [], lines = txt.split(/\r?\n/);
        // 소리 언어 목록 (언어마다 하나): {lang, name, orig, def}
        const auds = [], seenL = new Set();
        for (const l of lines) {
          if (!/^#EXT-X-MEDIA:/.test(l) || !/TYPE=AUDIO/.test(l)) continue;
          const g = (k) => { const r = new RegExp('(?:[:,])' + k + '="([^"]*)"').exec(l); return r ? r[1] : ''; };
          const lang = g('LANGUAGE').toLowerCase().split(/[-_.]/)[0]; if (!lang || seenL.has(lang)) continue;
          seenL.add(lang); auds.push({ lang, name: g('NAME'), orig: /original/i.test(g('NAME')) || /\.4$/.test(g('YT-EXT-AUDIO-CONTENT-ID')), def: /DEFAULT=YES/.test(l) });
        }
        this.nAudio = auds;
        for (let i = 0; i < lines.length; i++) {
          const m = /^#EXT-X-STREAM-INF:(.*)$/.exec(lines[i]); if (!m) continue;
          const at = (k) => { const r = new RegExp('(?:^|,)' + k + '=("[^"]*"|[^,]*)').exec(m[1]); return r ? r[1].replace(/"/g, '') : ''; };
          let u = ''; for (let j = i + 1; j < lines.length; j++) { if (lines[j] && !lines[j].startsWith('#')) { u = lines[j].trim(); break; } }
          if (!u) continue;
          const res = at('RESOLUTION').split('x'), w = +res[0] || 0, hh = +res[1] || 0;
          ls.push({ h: Math.min(hh, w || hh), w, fps: +at('FRAME-RATE') || 0, codec: (at('CODECS').split(',')[0] || '').split('.')[0], kbps: (+at('BANDWIDTH') || 0) / 1000, uri: new URL(u, base).href });
        }
        // 같은 높이는 fps 높은 것 하나만
        const by = {}; ls.forEach(l => { if (!by[l.h] || l.fps > by[l.h].fps) by[l.h] = l; });
        this.levels = Object.values(by).sort((a, b) => a.h - b.h).map((l, i) => Object.assign(l, { id: i }));
        if (this.levels.length) { // 조각 길이 (실시간 따라가기 거리 계산)
          const vt = await (await fetch(this.levels[0].uri)).text();
          const td = /#EXT-X-TARGETDURATION:(\d+(?:\.\d+)?)/.exec(vt); if (td) this.td = +td[1];
        }
      } catch (e) { }
    }
    // 안드로이드 재생기: 소리 언어 바꾸기 (그 언어만 남긴 재생목록으로 같은 자리에서 다시)
    nSetLang(lang) {
      if (!this.tvn) return;
      const v = this.video;
      this.nLang = lang;
      this.url = this.url.replace(/&lang=[^&]*/, '') + (lang ? '&lang=' + encodeURIComponent(lang) : '');
      const L = this.levels[this.nLvl];
      const u = L && /\/hls\/master\?/.test(this.url) ? this.url + '&h=' + L.h : this.url;
      TVNV.load(u, this.opt.live ? 0 : v.currentTime, !!this.opt.live, !v.paused);
    }
    nSetLevel(i) {
      const v = this.video, L = this.levels[i];
      if (this.tvn) { // 안드로이드 재생기: 그 화질만 남긴 재생목록으로 같은 자리에서 다시
        this.nLvl = L ? i : -1;
        const u = !L ? this.url : /\/hls\/master\?/.test(this.url) ? this.url + '&h=' + L.h : L.uri;
        TVNV.load(u, this.opt.live ? 0 : v.currentTime, !!this.opt.live, !v.paused);
        setTimeout(() => this.opt.onLevel && this.opt.onLevel(), 800);
        return;
      }
      this.nLvl = L ? i : -1;
      const t = v.currentTime, playing = !v.paused, live = !!this.opt.live;
      // 화질 하나만 남긴 마스터(/hls/master?...&h=) → 따로 묶인 소리도 같이 나옴. 실시간 등 다른 주소는 그 화질 목록 그대로
      v.src = !L ? this.url : /\/hls\/master\?/.test(this.url) ? this.url + '&h=' + L.h : L.uri;
      v.addEventListener('loadedmetadata', () => { if (!live && t > 0) try { v.currentTime = t; } catch (e) { } if (playing) v.play().catch(() => { }); }, { once: true });
    }
  }

  class Progressive {
    constructor(video, url, t) { this.video = video; this.url = url; this.t = t; }
    async start() { this.video.src = this.url; if (this.t) this.video.currentTime = this.t; }
    destroy() { }
    bufferedAhead() { const v = this.video, b = v.buffered; for (let i = 0; i < b.length; i++) if (b.start(i) <= v.currentTime + .3 && b.end(i) >= v.currentTime) return b.end(i) - v.currentTime; return 0; }
    kbps() { return 0; }
  }

  return { Dash, HlsEng, Progressive, usable, pick, supported, shortSide, hwOk, hwReady, preload: () => loadHls().catch(() => { }) };
})();
