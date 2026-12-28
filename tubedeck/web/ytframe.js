// 브라우저 모드 (12-24, PC 먼저): 유튜브 공식 플레이어(IFrame API)를 <video> 처럼 보이게 감쌈. 조작 막대는 유튜브 것 그대로 (12-24 사용자: 철저히 분리).
// Player 는 this.v 를 Proxy 로 두고, 브라우저 모드일 때만 currentTime·paused·play() 같은 것을 이 플레이어로 돌림.
// 이벤트(timeupdate·play·pause·ended·…)는 진짜 <video> 에 흉내 내 보내서, 기존 단추·진행 막대·이어 보기·협찬 건너뛰기·구간 반복이 그대로 동작.
const YtFrame = (() => {
  let apiP = null;
  const tvOn = () => !!(window.TVNav && TVNav.on);
  function loadApi() {
    if (window.YT && YT.Player) return Promise.resolve();
    if (apiP) return apiP;
    apiP = new Promise((res, rej) => {
      const prev = window.onYouTubeIframeAPIReady;
      window.onYouTubeIframeAPIReady = () => { try { prev && prev(); } catch (e) { } res(); };
      const s = document.createElement('script'); s.src = 'https://www.youtube.com/iframe_api'; s.async = true;
      s.onerror = () => { apiP = null; rej(new Error('유튜브 플레이어를 불러오지 못했어요')); };
      document.head.appendChild(s);
      setTimeout(() => rej(new Error('유튜브 플레이어가 응답하지 않아요')), 15000);
    });
    return apiP;
  }
  // 유튜브 오류 번호 (101·150 은 퍼가기 막힘 → 따라다니는 유튜브 창, 그 밖은 TubeDeck 모드로)
  const ERR = { 2: '잘못된 영상 번호', 5: '재생할 수 없는 형식', 100: '없거나 비공개 영상', 101: '채널이 다른 곳에서 재생을 막아 둔 영상', 150: '채널이 다른 곳에서 재생을 막아 둔 영상', 152: '유튜브 플레이어 설정 오류', 153: '유튜브 플레이어 설정 오류' };
  // 화면이 Proxy 로 물어보는 것
  const PROPS = new Set(['currentTime', 'duration', 'paused', 'ended', 'volume', 'muted', 'playbackRate', 'readyState', 'buffered', 'seekable', 'videoWidth', 'videoHeight', 'play', 'pause', 'loop', 'error', 'networkState', 'seeking']);

  class Frame {
    // pl: Player, id: 유튜브 영상, start: 시작 초, onFail(msg): 공식 플레이어로 못 틀 때
    constructor(pl, id, start, onFail) {
      this.pl = pl; this.vr = pl.vr; this.id = id; this.start0 = Math.max(0, Math.floor(start || 0)); this.onFail = onFail;
      this.state = -1; this.t = this.start0; this.dur = 0; this.vol = 1; this.mute = false; this.rate = 1; this.loop = false; this.ready = false; this.dead = false; this.seekingTo = null;
      this.host = document.createElement('div'); this.host.className = 'ytHost';
      const inner = document.createElement('div'); this.host.appendChild(inner); this.inner = inner;
      this.vr.insertAdjacentElement('afterend', this.host);
      pl.el.classList.add('ytMode');
    }
    get isHls() { return false; }
    get duration() { return this.dur || 0; }
    handles(k) { return !this.dead && PROPS.has(k); }
    emit(type) { if (!this.dead) try { this.vr.dispatchEvent(new Event(type)); } catch (e) { } }
    async start() {
      if (this.pl._wantAuto) this.wantPlay = true;
      await loadApi();
      if (this.dead) return;
      await new Promise((res, rej) => {
        const to = setTimeout(() => rej(new Error('유튜브 플레이어가 준비되지 않아요')), 20000);
        this.p = new YT.Player(this.inner, {
          videoId: this.id, width: '100%', height: '100%',
          // 쇼츠·칸·TV: 유튜브 조작 막대를 끄고 TubeDeck 조작만 (TV 는 리모컨 선택이 유튜브 화면 안으로 들어가지 않게 — 12-28 TV 브라우저 모드)
          playerVars: { autoplay: this.wantPlay ? 1 : 0, controls: this.pl.mode === 'main' && !tvOn() ? 1 : 0, disablekb: this.pl.mode === 'main' && !tvOn() ? 0 : 1,
            fs: window.TDAndroid ? 0 : 1, // 아이폰: 유튜브 전체 화면은 세로로 작게 → 아래 줄 ⛶ (앱이 가로로)
            rel: 0, iv_load_policy: 3, playsinline: 1, modestbranding: 1, cc_load_policy: 0, start: this.start0, origin: location.origin, enablejsapi: 1, hl: 'ko' },
          events: {
            onReady: () => {
              clearTimeout(to); this.ready = true;
              try { this.p.setVolume(Math.round(this.vol * 100)); this.mute ? this.p.mute() : this.p.unMute(); this.p.setPlaybackRate(this.rate); } catch (e) { }
              this.dur = this.p.getDuration() || 0;
              this.emit('loadedmetadata'); this.emit('durationchange'); this.emit('loadeddata'); this.emit('canplay');
              this.tick = setInterval(() => this.poll(), 250);
              if (this.wantPlay) { this.wantPlay = false; try { this.p.playVideo(); } catch (e) { } } // 준비 전에 온 재생 요청
              res();
            },
            onStateChange: (e) => this.onState(e.data),
            onPlaybackRateChange: (e) => { this.rate = e.data; this.emit('ratechange'); },
            onError: (e) => {
              clearTimeout(to);
              const why = ERR[e.data] || ('유튜브 플레이어 오류 ' + e.data);
              if (!this.ready) { rej(Object.assign(new Error(why), { yt: e.data })); return; }
              this.onFail && this.onFail(why, e.data);
            },
          },
        });
      });
      // 조작은 유튜브 플레이어 자신의 조작 막대로 (화질·자막·속도·전체 화면). TubeDeck 단추는 아래 줄에 따로
      const f = this.host.querySelector('iframe'); if (f) { f.setAttribute('allow', 'autoplay; encrypted-media; picture-in-picture; fullscreen'); f.setAttribute('allowfullscreen', ''); if (tvOn()) { f.setAttribute('tabindex', '-1'); f.setAttribute('aria-hidden', 'true'); } }
    }
    onState(s) {
      const prev = this.state; this.state = s;
      // -1 시작 전 · 0 끝 · 1 재생 · 2 멈춤 · 3 받는 중 · 5 준비
      if (s === 1) { if (prev !== 1) { this.emit('play'); this.emit('playing'); } this.seekingTo = null; }
      else if (s === 2) this.emit('pause');
      else if (s === 3) this.emit('waiting');
      else if (s === 0) {
        if (this.loop) { this.p.seekTo(0, true); this.p.playVideo(); return; }
        this.emit('pause'); this.emit('ended');
      }
      if (this.p && this.p.getDuration) { const d = this.p.getDuration() || 0; if (d && d !== this.dur) { this.dur = d; this.emit('durationchange'); } }
    }
    poll() {
      if (!this.p || !this.p.getCurrentTime) return;
      const t = this.p.getCurrentTime() || 0;
      if (this.seekingTo == null || Math.abs(t - this.seekingTo) < 1.5) { if (t !== this.t) { this.t = t; this.emit('timeupdate'); } }
      const f = this.p.getVideoLoadedFraction ? this.p.getVideoLoadedFraction() : 0;
      if (f !== this.frac) { this.frac = f; this.emit('progress'); }
    }
    // ---- <video> 흉내 ----
    get(k) {
      const p = this.ready ? this.p : null;
      switch (k) {
        case 'currentTime': return this.seekingTo != null ? this.seekingTo : this.t;
        case 'duration': return this.isLive() ? Infinity : (this.dur || NaN);
        case 'paused': return this.state !== 1 && this.state !== 3;
        case 'ended': return this.state === 0;
        case 'volume': return this.vol;
        case 'muted': return this.mute;
        case 'playbackRate': return this.rate;
        case 'readyState': return this.ready ? 4 : 0;
        case 'seeking': return this.seekingTo != null;
        case 'loop': return this.loop;
        case 'error': return null;
        case 'networkState': return 1;
        case 'videoWidth': return this.host.clientWidth || 1280;
        case 'videoHeight': return this.host.clientHeight || 720;
        case 'buffered': { const end = (this.frac || 0) * (this.dur || 0); return { length: end > 0 ? 1 : 0, start: () => 0, end: () => end }; }
        case 'seekable': { const d = this.dur || 0; return { length: d > 0 ? 1 : 0, start: () => 0, end: () => d }; }
        case 'play': return () => { if (p) p.playVideo(); else this.wantPlay = true; return Promise.resolve(); };
        case 'pause': return () => { if (p) p.pauseVideo(); this.wantPlay = false; };
      }
    }
    set(k, v) {
      const p = this.ready ? this.p : null;
      switch (k) {
        case 'currentTime': { const t = Math.max(0, +v || 0); this.seekingTo = t; this.t = t; if (p) p.seekTo(t, true); this.emit('seeking'); this.emit('timeupdate'); setTimeout(() => { if (this.seekingTo === t) { this.seekingTo = null; this.emit('seeked'); } }, 1200); return true; }
        case 'volume': this.vol = Math.min(1, Math.max(0, +v)); if (p) p.setVolume(Math.round(this.vol * 100)); this.emit('volumechange'); return true;
        case 'muted': this.mute = !!v; if (p) (this.mute ? p.mute() : p.unMute()); this.emit('volumechange'); return true;
        case 'playbackRate': this.rate = +v || 1; if (p) p.setPlaybackRate(this.rate); this.emit('ratechange'); return true;
        case 'loop': this.loop = !!v; return true;
      }
      return true; // 나머지(src 등)는 무시
    }
    isLive() { try { const d = this.p && this.p.getVideoData && this.p.getVideoData(); return !!(d && d.isLive); } catch (e) { return false; } }
    quality() { try { return this.p.getPlaybackQuality(); } catch (e) { return ''; } }
    captions(on) { try { if (on) { this.p.loadModule('captions'); this.p.setOption('captions', 'track', { languageCode: 'ko' }); } else this.p.unloadModule('captions'); } catch (e) { } }
    bufferedAhead() { return Math.max(0, (this.frac || 0) * (this.dur || 0) - this.t); }
    kbps() { return 0; }
    destroy() {
      if (!this.dead) try { this.vr.volume = this.vol; } catch (e) { } // TubeDeck 모드로 바꿔도 소리 크기는 그대로
      this.dead = true; clearInterval(this.tick);
      try { this.p && this.p.destroy(); } catch (e) { }
      this.host.remove(); this.pl.el.classList.remove('ytMode');
    }
  }

  // 영상 칸을 다른 곳으로 옮길 때 공식 플레이어(iframe)가 처음부터 다시 불리지 않게 (Chromium moveBefore)
  function move(parent, el, before = null) {
    if (parent.moveBefore && el.isConnected && parent.isConnected) { try { parent.moveBefore(el, before); return; } catch (e) { } }
    parent.insertBefore(el, before);
  }

  // ---- 아이폰: 퍼가기가 막힌 영상 → 앱이 이 칸 자리에 끼워 넣은 유튜브 화면(m.youtube.com, 영상만 보이게) ----
  // 앱이 그 화면의 재생 상태를 window.__ywState({ok,t,d,p,e,r}) 로 알려 주면 <video> 처럼 이벤트를 냄 → 이어 보기·다음 영상·구간 반복이 그대로
  function ywPost(cmd, args) {
    const a = [cmd].concat(args || []);
    try { if (window.TDiOS) webkit.messageHandlers.td.postMessage({ m: 'yw', a }); else if (window.TDAndroid && TDAndroid.yw) TDAndroid.yw(JSON.stringify(a)); else if (window.TDPC) TDPC.yw(JSON.stringify(a)); } catch (e) { }
  }
  let ywCur = null;
  window.__ywState = (o) => { if (ywCur) ywCur.update(o || {}); };
  class Yw {
    constructor(pl, id, start) {
      this.pl = pl; this.vr = pl.vr; this.id = id; this.t = start || 0; this.dur = 0; this.paused = true; this.ended0 = false;
      this.vol = pl.vr.volume; this.mute = pl.vr.muted; this.rate = 1; this.ready = false; this.dead = false; this.loop = false; this.yw = true;
      ywCur = this;
    }
    get isHls() { return false; }
    get duration() { return this.dur || 0; }
    handles(k) { return !this.dead && PROPS.has(k); }
    emit(type) { if (!this.dead) try { this.vr.dispatchEvent(new Event(type)); } catch (e) { } }
    update(o) {
      if (this.dead) return;
      if (o.err) { this.pl.ywMsg('유튜브 화면을 열지 못했어요<br><small>' + String(o.err).replace(/</g, '&lt;') + '</small>'); return; }
      if (o.ok && !this.ready) {
        this.ready = true; this.pl.ywMsg('');
        if (this.pl.yw) this.pl.yw.last = ''; // 화면이 준비되면 자리를 한 번 더 알림 (앱이 화면을 만들기 전에 보낸 자리가 버려졌을 수 있음 — 숨은 화면이면 유튜브가 멈춤)
        this.emit('loadedmetadata'); this.emit('loadeddata'); this.emit('canplay');
        if (this.wantSeek != null) { ywPost('seek', [this.wantSeek]); this.wantSeek = null; }
      }
      if (o.d && o.d !== this.dur) { this.dur = o.d; this.emit('durationchange'); }
      if (o.r && o.r !== this.rate) { this.rate = o.r; this.emit('ratechange'); }
      if (typeof o.p === 'boolean' && o.p !== this.paused) { this.paused = o.p; this.emit(o.p ? 'pause' : 'play'); if (!o.p) this.emit('playing'); }
      if (typeof o.t === 'number' && o.t !== this.t) { this.t = o.t; this.emit('timeupdate'); }
      if (o.e && !this.ended0) {
        this.ended0 = true;
        if (this.loop) { this.ended0 = false; ywPost('seek', [0]); ywPost('play'); }
        else this.emit('ended');
      } else if (!o.e) this.ended0 = false;
    }
    get(k) {
      switch (k) {
        case 'currentTime': return this.t;
        case 'duration': return this.dur || NaN;
        case 'paused': return this.paused;
        case 'ended': return this.ended0;
        case 'volume': return this.vol;
        case 'muted': return this.mute;
        case 'playbackRate': return this.rate;
        case 'readyState': return this.ready ? 4 : 0;
        case 'seeking': return false;
        case 'loop': return this.loop;
        case 'error': return null;
        case 'networkState': return 1;
        case 'videoWidth': return 1280;
        case 'videoHeight': return 720;
        case 'buffered': return { length: 0, start: () => 0, end: () => 0 };
        case 'seekable': { const d = this.dur || 0; return { length: d > 0 ? 1 : 0, start: () => 0, end: () => d }; }
        case 'play': return () => { ywPost('play'); return Promise.resolve(); };
        case 'pause': return () => { ywPost('pause'); };
      }
    }
    set(k, v) {
      switch (k) {
        case 'currentTime': { const t = Math.max(0, +v || 0); if (Math.abs(t - this.t) < 0.5) return true; this.t = t; if (this.ready) ywPost('seek', [t]); else this.wantSeek = t; this.emit('timeupdate'); return true; }
        case 'volume': this.vol = Math.min(1, Math.max(0, +v)); ywPost('vol', [this.vol, this.mute]); this.emit('volumechange'); return true;
        case 'muted': this.mute = !!v; ywPost('vol', [this.vol, this.mute]); this.emit('volumechange'); return true;
        case 'playbackRate': this.rate = +v || 1; ywPost('rate', [this.rate]); this.emit('ratechange'); return true;
        case 'loop': this.loop = !!v; return true;
      }
      return true;
    }
    isLive() { return false; }
    quality() { return ''; }
    captions() { }
    bufferedAhead() { return 0; }
    kbps() { return 0; }
    destroy() { this.dead = true; if (ywCur === this) ywCur = null; }
  }

  return { Frame, Yw, ywPost, move, loadApi };
})();
