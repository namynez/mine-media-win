// 실시간 번역·통역·해설 (MineMedia AI 도우미, 이 PC의 그래픽카드로)
//  - 생방송: 플레이어 소리를 복사(captureStream)해 1초씩 도우미로 보냄 → 받아 적기 → 번역 → 자막(+음성). 말한 뒤 몇 초 늦음
//  - 일반 영상·내 동영상: 도우미가 영상 주소를 보는 곳보다 앞서 읽음 → 시각이 정확히 맞는 자막(+음성)
//  - 해설(narrate): Claude 가 쓴 글을 정한 시각에 읽어 줌 (원래 소리는 그동안 줄임)
// 폰 리모컨·안드로이드·아이폰 화면에서는 쓰지 않음 (PC 창에서만)
const AITrans = {
  p: null, sid: null, opt: null, segs: [], next: 0, mode: '', state: '', err: '',
  cap: null, pollT: null, rafT: null, el: null, playing: null, playQ: [], lastSegShown: null,
  avail: false,
  can() { return this.avail && !window.__REMOTE && !window.TDAndroid && !window.MMNative && !(window.webkit && window.webkit.messageHandlers) && /^(127\.0\.0\.1|localhost)$/.test(location.hostname); },
  on() { return !!this.sid; },
  langName(c) { return { ko: '한국어', en: '영어', ja: '일본어', zh: '중국어', es: '스페인어', fr: '프랑스어', de: '독일어', '': '원문' }[c] ?? c; },
  label(p) {
    if (!this.sid || this.p !== p) return '꺼짐';
    if (this.mode === 'script') return '해설 중';
    return (this.opt.to ? this.langName(this.opt.to) + ' 자막' : '받아 적기') + (this.opt.voice ? ' + 음성' : '');
  },
  menu(p, add, head) {
    head('실시간 번역·통역');
    const cur = this.sid && this.p === p ? this.opt : null;
    const is = (to, voice) => cur && this.mode !== 'script' && cur.to === to && !!cur.voice === voice ? 'on' : '';
    add('끄기', () => { this.stop(); p.closeMenu(); }, !cur ? 'on' : '');
    add('한국어 자막', () => { p.closeMenu(); this.start(p, { to: 'ko', voice: false }); }, is('ko', false));
    add('한국어 자막 + 통역 음성', () => { p.closeMenu(); this.start(p, { to: 'ko', voice: true }); }, is('ko', true));
    add('원래 말 그대로 자막 (받아 적기)', () => { p.closeMenu(); this.start(p, { to: '', voice: false }); }, is('', false));
    add('영어 자막', () => { p.closeMenu(); this.start(p, { to: 'en', voice: false }); }, is('en', false));
    if (cur) add(`원문도 같이 보기<span class="k">${cur.original ? '켜짐' : '꺼짐'}</span>`, () => { cur.original = !cur.original; this.render(true); p.openMenu('aitr'); });
    const d = document.createElement('div'); d.className = 'mi'; d.style.cssText = 'opacity:.6;font-size:12px;cursor:default;white-space:normal';
    d.textContent = this.p && this.err ? '⚠ ' + this.err : '이 PC의 AI(받아 적기·번역·음성)로 만듭니다. 처음엔 모델을 올리느라 10~30초 걸려요.';
    add('', () => { }).replaceWith(d);
  },
  status() {
    const p = this.p;
    const last = this.segs.length ? this.segs[this.segs.length - 1] : null;
    return { on: !!this.sid, mode: this.mode, to: this.opt && this.opt.to, voice: !!(this.opt && this.opt.voice), state: this.state, error: this.err,
      lines: this.segs.length, last: last && { at: last.start, src: last.src, text: last.text }, video: p && p.info && (p.info.title || p.info.id) };
  },
  pid(p) { return (p.info && p.info.id) || (p.meta && p.meta.id) || ''; },
  async start(p, opt) {
    await this.stop(true);
    if (!p || !p.info) throw new Error('재생 중인 영상이 없습니다');
    this.p = p; this._id = this.pid(p); this.opt = Object.assign({ to: 'ko', voice: false, original: false, speed: 1.1 }, opt || {});
    this.segs = []; this.next = 0; this.err = ''; this.state = '켜는 중';
    this.ensureEl(); this.say('AI 통역을 켜는 중… (처음엔 모델을 올리느라 조금 걸려요)', true);
    const live = !!p.info.live;
    const body = { to: this.opt.to, voice: !!this.opt.voice, voice_name: this.opt.voice_name, speed: this.opt.speed, from: this.opt.from, owner: 'td-main' };
    if (opt && opt.segments) { body.mode = 'script'; body.segments = opt.segments; }
    else if (live) body.mode = 'stream';
    else {
      body.mode = 'ahead'; body.start = p.v.currentTime || 0;
      const id = this.pid(p);
      const s = await API.get('/api/mcp/src?kind=audio&id=' + encodeURIComponent(id));
      body.src = s.path || s.url;
    }
    this.mode = body.mode;
    let r;
    try { r = await API.send('/api/ai/live/start', body); }
    catch (e) { this.err = e.message; this.state = '오류'; this.say('AI 통역을 켜지 못했어요: ' + e.message, true); setTimeout(() => this.say(''), 8000); throw e; }
    this.sid = r.id; this.state = '듣는 중';
    if (this.mode === 'stream') this.capStart();
    this.pollT = setInterval(() => this.poll(), 400);
    this.loop();
    return this.status();
  },
  async stop(quiet) {
    const sid = this.sid; this.sid = null;
    clearInterval(this.pollT); this.pollT = null; cancelAnimationFrame(this.rafT);
    this.capStop(); this.stopVoice();
    if (sid) fetch('/api/ai/live/stop?sid=' + sid, { method: 'POST' }).catch(() => { });
    if (this.el) { this.el.remove(); this.el = null; }
    this.segs = []; this.state = '꺼짐';
    if (!quiet && this.p) this.p.toastIn('실시간 번역을 껐어요', 1500);
    return { on: false };
  },
  // ---- 화면 ----
  ensureEl() {
    if (this.el && this.el.parentNode === this.p.el) return;
    if (this.el) this.el.remove();
    const e = document.createElement('div'); e.className = 'aitr';
    e.innerHTML = '<div class="o"></div><div class="t"></div>';
    this.p.el.appendChild(e); this.el = e;
  },
  say(t, info) { if (!this.el) return; this.el.querySelector('.o').textContent = ''; const x = this.el.querySelector('.t'); x.textContent = t; x.classList.toggle('info', !!info); this.el.classList.toggle('on', !!t); },
  curSeg() {
    const v = this.p.v, t = v.currentTime, now = performance.now();
    if (this.mode === 'stream') { // 늦게 오므로 도착한 때부터 몇 초 보여 줌
      for (let i = this.segs.length - 1; i >= 0; i--) {
        const s = this.segs[i];
        if (now - s._at < Math.max(3500, (s.end - s.start) * 1000 + 2500)) return s;
        break;
      }
      return null;
    }
    let best = null;
    for (const s of this.segs) if (s.start - 0.15 <= t && t <= Math.max(s.end, s.start + 1.5) + 0.8) best = s;
    return best;
  },
  render(force) {
    if (!this.el || !this.sid) return;
    const s = this.curSeg();
    if (s === this.lastSegShown && !force) return;
    this.lastSegShown = s;
    if (!s) { this.el.classList.remove('on'); return; }
    this.el.querySelector('.o').textContent = this.opt.original && s.src && s.src !== s.text ? s.src : '';
    const x = this.el.querySelector('.t'); x.textContent = s.text; x.classList.remove('info');
    this.el.classList.add('on');
  },
  loop() {
    const f = () => {
      if (!this.sid) return;
      this.ensureEl(); this.render(); this.voiceTick();
      this.rafT = requestAnimationFrame(f);
    };
    this.rafT = requestAnimationFrame(f);
  },
  async poll() {
    if (!this.sid || this.polling) return;
    if (!this.p || !this.p.info || !document.body.contains(this.p.el)) { this.stop(true); return; }
    this.polling = true;
    try {
      const v = this.p.v;
      const r = await API.get(`/api/ai/live/pull?sid=${this.sid}&since=${this.next}&pos=${(v.currentTime || 0).toFixed(2)}`, { timeout: 8000 });
      this.state = r.state; this.err = r.error || '';
      for (const s of r.segs || []) {
        s._at = performance.now();
        this.segs = this.segs.filter(o => !(o.pending && Math.abs(o.start - s.start) < 0.01)); // 번역이 오면 기다리던 원문 자막을 바꿈
        if (this.mode === 'ahead') this.segs = this.segs.filter(o => !(o.g !== s.g && o.start < s.end && o.end > s.start));
        this.segs.push(s);
        if (this.mode === 'stream' && s.audio && this.opt.voice) this.playQ.push(s);
      }
      if (this.segs.length > 2000) this.segs = this.segs.slice(-1500);
      this.next = r.next ?? this.next;
      const busy = this.state && this.state !== '듣는 중' && this.state !== '끝까지 읽음';
      if (this.el && (!this.segs.length || busy) && !this.curSeg()) this.say(this.err ? '⚠ ' + this.err : busy ? this.state : (this.mode === 'stream' ? '듣는 중… (말이 나오면 몇 초 뒤에 자막이 떠요)' : '앞부분을 읽는 중…'), true);
    } catch (e) {
      if (e.status === 404 || /끝났습니다/.test(e.message)) { this.err = '통역이 끊겼어요'; this.stop(true); this.p && this.p.toastIn('AI 통역이 끊겼어요. 메뉴에서 다시 켜 주세요', 3000); }
    } finally { this.polling = false; }
  },
  // ---- 음성 (원래 소리는 그동안 줄임) ----
  voiceTick() {
    if (!this.opt || !(this.opt.voice || this.mode === 'script')) return;
    const v = this.p.v;
    if (this.mode !== 'stream') { // 정한 시각에
      const t = v.currentTime;
      if (v.paused) { if (this.playing && !this.playing.paused) this.playing.pause(); return; }
      if (this.playing && this.playing.paused && !this.playing.ended && this.playing._seg && t < this.playing._seg.start + (this.playing._seg.adur || 30)) this.playing.play().catch(() => { });
      for (const s of this.segs) {
        if (!s.audio || s._played) continue;
        if (t >= s.start && t < s.start + 0.8) { s._played = true; this.playQ.push(s); }
        else if (t > s.start + 0.8 && t < s.start + 3 && !this.playQ.length && !this.playing) { s._played = true; } // 건너뛴 곳은 읽지 않음
      }
    }
    if (!this.playing && this.playQ.length) {
      const s = this.playQ.shift();
      const a = new Audio('/api/ai' + s.audio); a._seg = s;
      a.playbackRate = this.playQ.length >= 2 ? 1.3 : this.playQ.length === 1 ? 1.15 : 1;
      this.playing = a; this.duck(true);
      const done = () => { if (this.playing === a) { this.playing = null; if (!this.playQ.length) this.duck(false); } };
      a.onended = done; a.onerror = done;
      a.volume = Math.min(1, Math.max(0.3, (v.volume || 0.8) * 1.1));
      a.play().catch(done);
    }
  },
  duck(on) {
    const v = this.p && this.p.v; if (!v) return;
    v._duck = on ? 0.25 : 1;
    if (v._reVol) v._reVol(); else if (this.p.volHook) { this.p.volHook(); v._reVol && v._reVol(); }
  },
  stopVoice() { if (this.playing) { try { this.playing.pause(); } catch (e) { } } this.playing = null; this.playQ = []; this.duck(false); },
  // ---- 생방송 소리 보내기 ----
  capStart() {
    const v = this.p.v;
    const cs = v.captureStream || v.mozCaptureStream;
    if (!cs) { this.err = '이 브라우저는 소리를 복사할 수 없어요'; return; }
    const AC = window.AudioContext || window.webkitAudioContext;
    let ctx;
    try { ctx = new AC({ sampleRate: 16000 }); } catch (e) { ctx = new AC(); }
    const ms = cs.call(v);
    const proc = ctx.createScriptProcessor(4096, 1, 1), mute = ctx.createGain(); mute.gain.value = 0;
    proc.connect(mute); mute.connect(ctx.destination);
    const C = this.cap = { ctx, ms, proc, src: null, tid: '', buf: [], n: 0, sr: ctx.sampleRate, sending: false };
    proc.onaudioprocess = (ev) => {
      if (v.paused) return;
      const x = ev.inputBuffer.getChannelData(0);
      C.buf.push(new Float32Array(x)); C.n += x.length;
      if (C.n >= C.sr * 1.0) this.capSend(v.currentTime);
    };
    const hook = () => { // 영상이 바뀌면 소리 줄도 바뀜
      const tr = ms.getAudioTracks()[0];
      if (!tr || tr.id === C.tid) return;
      if (C.src) try { C.src.disconnect(); } catch (e) { }
      C.src = ctx.createMediaStreamSource(new MediaStream([tr])); C.src.connect(proc); C.tid = tr.id;
    };
    hook(); C.hookT = setInterval(() => { hook(); if (ctx.state === 'suspended') ctx.resume().catch(() => { }); }, 1000);
    ms.onaddtrack = hook;
  },
  capSend(t) {
    const C = this.cap; if (!C || !this.sid) return;
    let n = 0; for (const b of C.buf) n += b.length;
    const all = new Float32Array(n); let o = 0; for (const b of C.buf) { all.set(b, o); o += b.length; }
    C.buf = []; C.n = 0;
    let x = all;
    if (C.sr !== 16000) { // 16kHz 로 (간단한 선형 보간)
      const r = C.sr / 16000, m = Math.floor(all.length / r); x = new Float32Array(m);
      for (let i = 0; i < m; i++) { const p = i * r, k = Math.floor(p), f = p - k; x[i] = all[k] * (1 - f) + (all[k + 1] || 0) * f; }
    }
    const pcm = new Int16Array(x.length);
    for (let i = 0; i < x.length; i++) { const s = Math.max(-1, Math.min(1, x[i])); pcm[i] = s < 0 ? s * 32768 : s * 32767; }
    fetch(`/api/ai/live/push?sid=${this.sid}&t=${t.toFixed(3)}`, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: pcm.buffer }).catch(() => { });
  },
  capStop() {
    const C = this.cap; this.cap = null;
    if (!C) return;
    clearInterval(C.hookT);
    try { C.proc.disconnect(); C.src && C.src.disconnect(); C.ctx.close(); } catch (e) { }
  },
};
window.AITrans = AITrans;
// AI 앱 연결(MCP)을 설치한 PC 에서만 메뉴를 보임
if (/^(127\.0\.0\.1|localhost)$/.test(location.hostname)) fetch('/api/aiavail').then(r => r.json()).then(j => { AITrans.avail = !!j.available; }).catch(() => { });
// 다른 영상으로 넘어가면 끔
setInterval(() => {
  if (!AITrans.sid || !AITrans.p) return;
  const p = AITrans.p;
  if (!p.info || (AITrans._id && AITrans._id !== AITrans.pid(p))) AITrans.stop();
  else AITrans._id = AITrans.pid(p);
}, 1500);
