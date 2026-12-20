import Foundation
import AVFoundation
import WebKit
import MediaPlayer
import UIKit
import Accelerate
import QuartzCore

// 아이폰 오디오 엔진으로 재생 (MineMusic iOS).
// 화면(웹)은 오디오 요소 2개(A[0]·A[1]) 대신 같은 모양의 대리 객체(MMNative)를 조작하고, 여기서 실제 소리를 냄.
//   곡(파일): 엔진에서 받아(127.0.0.1) 임시 파일 → AVAudioPlayerNode → 곡별 음량 보정(+증폭) → 5밴드 EQ → 리미터
//   방송(HLS): AVPlayer
// 백그라운드에서도 계속 남 (웹 오디오처럼 멈추지 않음).

// JS 대리 객체: 화면보다 먼저 들어감
let nativeAudioJS = """
(function () {
  const post = (o) => { try { webkit.messageHandlers.nm.postMessage(o); } catch (e) { } };
  const voices = [], pend = {}; let seq = 0;
  // 잠금 화면·제어 센터는 앱(아이폰)이 맡음: 화면의 미디어 세션 설정을 앱으로 넘김 (웹뷰 쪽 세션은 쓰지 않음 → 10초 버튼·소리 충돌 없음)
  const H = {}; let meta = null;
  try {
    const ms = navigator.mediaSession;
    ms.setActionHandler = (a, h) => { H[a] = h || null; };
    ms.setPositionState = () => { };
    Object.defineProperty(ms, 'playbackState', { configurable: true, get() { return voices.some(v => v && !v.paused) ? 'playing' : 'paused'; }, set() { } });
    Object.defineProperty(ms, 'metadata', {
      configurable: true, get() { return meta; },
      set(m) {
        meta = m || null;
        let art = '';
        try { const l = m && m.artwork ? Array.from(m.artwork) : []; if (l.length) art = new URL(l[l.length - 1].src, location.href).href; } catch (e) { }
        post({ op: 'meta', title: m ? String(m.title || '') : '', artist: m ? String(m.artist || '') : '', album: m ? String(m.album || '') : '', art: art });
      }
    });
  } catch (e) { }
  class NA extends EventTarget {
    constructor(i) {
      super(); const self = this;
      Object.assign(this, { i, isNative: true, _src: '', paused: true, ended: false, _t: 0, _at: 0, duration: NaN, _vol: 1, muted: false, readyState: 0, networkState: 0, error: null, preload: 'auto', playbackRate: 1, crossOrigin: null, loop: false, _buf: 0 });
      this.buffered = { get length() { return self._buf > 0 ? 1 : 0; }, start() { return 0; }, end() { return self._buf; } };
      this.seekable = { get length() { return isFinite(self.duration) && self.duration > 0 ? 1 : 0; }, start() { return 0; }, end() { return self.duration; } };
    }
    _fire(t) { const e = new Event(t); this.dispatchEvent(e); const h = this['on' + t]; if (typeof h === 'function') { try { h.call(this, e); } catch (x) { } } }
    get src() { return this._src; }
    set src(v) { this._load(v ? new URL(String(v), location.href).href : ''); }
    get currentSrc() { return this._src; }
    setAttribute(k, v) { if (k === 'src') this.src = v; }
    getAttribute(k) { return k === 'src' ? this._src : null; }
    removeAttribute(k) { if (k === 'src') this._load(''); }
    _load(u) {
      Object.assign(this, { _src: u, paused: true, ended: false, _t: 0, _at: 0, duration: NaN, readyState: 0, error: null, _buf: 0, networkState: u ? 2 : 0 });
      post({ op: 'src', i: this.i, url: u });
      this._fire(u ? 'loadstart' : 'emptied');
    }
    load() { if (!this._src) post({ op: 'src', i: this.i, url: '' }); }
    play() {
      if (!this._src) return Promise.reject(new DOMException('no source', 'NotSupportedError'));
      if (this.paused) { this.paused = false; this.ended = false; this._at = performance.now(); post({ op: 'play', i: this.i }); this._fire('play'); }
      return Promise.resolve();
    }
    pause() { if (!this.paused) { this._t = this.currentTime; this.paused = true; post({ op: 'pause', i: this.i }); this._fire('pause'); } }
    get currentTime() {
      if (this.paused || this.readyState < 3) return this._t;
      const t = this._t + (performance.now() - this._at) / 1000;
      return isFinite(this.duration) ? Math.min(t, this.duration) : t;
    }
    set currentTime(v) { v = Math.max(0, +v || 0); this._t = v; this._at = performance.now(); post({ op: 'seek', i: this.i, t: v }); this._fire('seeking'); }
    get volume() { return this._vol; }
    set volume(v) { this._vol = Math.max(0, Math.min(1, +v || 0)); post({ op: 'vol', i: this.i, v: this.muted ? 0 : this._vol }); this._fire('volumechange'); }
    canPlayType() { return 'maybe'; }
    fastSeek(t) { this.currentTime = t; }
  }
  setInterval(() => voices.forEach(v => { if (v && !v.paused && v.readyState >= 3) v._fire('timeupdate'); }), 250);
  const gparts = {};
  window.MMNative = {
    make(i) { const a = new NA(i); voices[i] = a; return a; },
    gain(i, db, smooth) { post({ op: 'gain', i: i, db: +db || 0 }); },
    eq(g) { post({ op: 'eq', g: g.map(Number) }); },
    measure(id) { return new Promise(res => { const k = ++seq; pend[k] = res; post({ op: 'measure', id: String(id), k: k }); setTimeout(() => { if (pend[k]) { delete pend[k]; res(null); } }, 90000); }); },
    _measured(k, L) { const r = pend[k]; if (r) { delete pend[k]; r(L); } },
    // 한 영상 여러 곡: 0.1초마다 크기(dB 정수, 쉼표) — 엔진이 곡 사이를 찾음 (긴 영상이라 20분까지 기다림)
    gapLevels(id, onPart, ft) { return new Promise(res => { const k = ++seq; pend[k] = res; let tm = null; const arm = () => { clearTimeout(tm); tm = setTimeout(() => { if (pend[k]) { delete pend[k]; delete gparts[k]; res(null); } }, 600000); }; gparts[k] = (a, b) => { arm(); if (onPart) onPart(a, b); }; arm(); post({ op: 'gapLevels', id: String(id), k: k, ft: ft ? String(ft) : '' }); }); },
    _gapPart(k, start, s) { const f = gparts[k]; if (f) { try { f(start, s); } catch (e) { } } }, // 푼 만큼 먼저 (5분어치씩)
    levels: null, levelsAt: 0,
    live(o) { post(Object.assign({ op: 'live' }, o)); }, // 잠금 화면 카드
    viz(on) { if (this._vz === !!on) return; this._vz = !!on; post({ op: 'viz', on: !!on }); }, // 정보창 소리 그래프
    _lv(a) { this.levels = a; this.levelsAt = performance.now(); },
    _cmd(a, d) { const h = H[a]; if (typeof h === 'function') { try { h(Object.assign({ action: a }, d || {})); } catch (e) { } return true; } return false; },
    _ev(i, t, d) {
      const a = voices[i]; if (!a) return; d = d || {};
      if ('dur' in d) a.duration = d.dur;
      if (d.live) a.duration = Infinity;
      if ('t' in d) { a._t = d.t; a._at = performance.now(); }
      if ('buf' in d) a._buf = d.buf;
      if (t === 'loadedmetadata') { a.readyState = 1; a._fire('durationchange'); a._fire('loadedmetadata'); a.readyState = 4; a._fire('canplay'); a._fire('canplaythrough'); a._fire('progress'); return; }
      if (t === 'resume') { if (!a.paused) return; a.paused = false; a.ended = false; a._fire('play'); t = 'playing'; } // 잠금 화면에서 앱이 바로 다시 재생
      if (t === 'playing') { a.readyState = 4; a._at = performance.now(); }
      if (t === 'ended') { a.paused = true; a.ended = true; if (isFinite(a.duration)) a._t = a.duration; }
      if (t === 'error') { a.error = { code: d.code || 4, message: d.msg || '' }; a.networkState = 3; a.paused = true; }
      if (t === 'waiting') a.readyState = 2;
      if (t === 'pause') { if (a.paused) return; a.paused = true; }
      a._fire(t);
    },
  };
})();
"""

final class NativeAudio: NSObject {
    weak var web: WKWebView?
    let engine = AVAudioEngine()
    let submix = AVAudioMixerNode()
    let eq = AVAudioUnitEQ(numberOfBands: 5)
    let limiter = AVAudioUnitEffect(audioComponentDescription: AudioComponentDescription(
        componentType: kAudioUnitType_Effect, componentSubType: kAudioUnitSubType_PeakLimiter,
        componentManufacturer: kAudioUnitManufacturer_Apple, componentFlags: 0, componentFlagsMask: 0))
    private(set) var voices: [Voice] = []
    let session = URLSession(configuration: .ephemeral)
    var lead = 0                     // 화면이 마지막으로 재생한 목소리 (잠금 화면이 보여 줄 곡)
    var meta: [String: String] = [:]
    var artURL = ""
    var artwork: MPMediaItemArtwork?
    var lastActive = Date()
    var pinger: Timer?

    override init() {
        super.init()
        engine.attach(submix); engine.attach(eq); engine.attach(limiter)
        // 화면의 EQ_BANDS 와 같음: 90 저음 선반 · 250 · 1000 · 3000 (Q 1) · 8000 고음 선반
        let spec: [(AVAudioUnitEQFilterType, Float)] = [(.lowShelf, 90), (.parametric, 250), (.parametric, 1000), (.parametric, 3000), (.highShelf, 8000)]
        for (k, b) in eq.bands.enumerated() {
            b.filterType = spec[k].0; b.frequency = spec[k].1; b.gain = 0; b.bypass = false
            if b.filterType == .parametric { b.bandwidth = 1.39 } // Q 1 ≈ 1.39옥타브
        }
        engine.connect(submix, to: eq, format: nil)
        engine.connect(eq, to: limiter, format: nil)
        engine.connect(limiter, to: engine.mainMixerNode, format: nil)
        for i in 0..<2 { voices.append(Voice(i: i, owner: self)) }
        NotificationCenter.default.addObserver(self, selector: #selector(cfgChange), name: .AVAudioEngineConfigurationChange, object: engine)
        NotificationCenter.default.addObserver(self, selector: #selector(interrupt(_:)), name: AVAudioSession.interruptionNotification, object: nil)
        setupRemote()
        LiveCard.shared.onChange = { [weak self] in self?.updateNowPlaying() }
        pinger = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in self?.tick() }
    }

    // 1초마다: 재생 중(과 멈춘 뒤 잠시)에는 웹 화면을 깨워 둠 (백그라운드에서 다음 곡으로 넘기는 건 화면이 함).
    // 오래 멈춰 있으면 엔진을 쉬게 함 (배터리). 잠금 화면에서 다시 누르면 앱이 깨어나 이어서 재생.
    private func tick() {
        let busy = voices.contains { $0.playing || $0.wantPlay }
        if busy { lastActive = Date() }
        let idle = Date().timeIntervalSince(lastActive)
        if idle < 90 { web?.evaluateJavaScript("0") { _, _ in } }
        if !busy && idle > 120 && engine.isRunning { engine.pause() }
        if busy && Int(Date().timeIntervalSince1970) % 5 == 0 { updateNowPlaying() } // 위치 보정
    }

    // ---- 정보창 소리 그래프: 나가는 소리를 30칸 주파수 크기로 (화면이 켜져 있을 때만, 초당 15번) ----
    private var vizOn = false
    private var lastViz: CFTimeInterval = 0
    private let fft = vDSP.FFT(log2n: 10, radix: .radix2, ofType: DSPSplitComplex.self)
    private let win = vDSP.window(ofType: Float.self, usingSequence: .hanningDenormalized, count: 1024, isHalfWindow: false)

    func setViz(_ on: Bool) {
        if on == vizOn { return }
        vizOn = on
        let mix = engine.mainMixerNode
        if on {
            mix.installTap(onBus: 0, bufferSize: 1024, format: mix.outputFormat(forBus: 0)) { [weak self] buf, _ in self?.analyze(buf) }
        } else {
            mix.removeTap(onBus: 0)
        }
    }

    private func analyze(_ buf: AVAudioPCMBuffer) {
        let now = CACurrentMediaTime()
        if now - lastViz < 0.066 { return }
        lastViz = now
        guard let ch = buf.floatChannelData, let fft, Int(buf.frameLength) >= 1024 else { return }
        let nch = Int(buf.format.channelCount)
        var x = [Float](repeating: 0, count: 1024)
        for c in 0..<nch { x = vDSP.add(x, UnsafeBufferPointer(start: ch[c], count: 1024)) }
        x = vDSP.multiply(x, win)
        var inRe = [Float](repeating: 0, count: 512), inIm = [Float](repeating: 0, count: 512)
        var outRe = [Float](repeating: 0, count: 512), outIm = [Float](repeating: 0, count: 512)
        var mag = [Float](repeating: 0, count: 512)
        inRe.withUnsafeMutableBufferPointer { ir in inIm.withUnsafeMutableBufferPointer { ii in
            outRe.withUnsafeMutableBufferPointer { orr in outIm.withUnsafeMutableBufferPointer { oi in
                var input = DSPSplitComplex(realp: ir.baseAddress!, imagp: ii.baseAddress!)
                var output = DSPSplitComplex(realp: orr.baseAddress!, imagp: oi.baseAddress!)
                x.withUnsafeBufferPointer { xp in
                    xp.baseAddress!.withMemoryRebound(to: DSPComplex.self, capacity: 512) { vDSP_ctoz($0, 2, &input, 1, 512) }
                }
                fft.forward(input: input, output: &output)
                mag.withUnsafeMutableBufferPointer { mp in vDSP_zvabs(&output, 1, mp.baseAddress!, 1, 512) }
            } }
        } }
        let sr = buf.format.sampleRate, hz = sr / 1024, N = 30
        var lv = [Double](repeating: 0, count: N)
        for i in 0..<N {
            let f0 = 50 * pow(14000.0 / 50, Double(i) / Double(N)), f1 = 50 * pow(14000.0 / 50, Double(i + 1) / Double(N))
            let a = max(1, Int(f0 / hz)), b = min(511, max(a + 1, Int((f1 / hz).rounded(.up))))
            var m: Float = 0
            for k in a..<b { m = max(m, mag[k]) }
            let db = 20 * log10(Double(m) / 512 + 1e-9)          // 대략 -90..0
            lv[i] = (max(0, min(1, (db + 62) / 52)) * 100).rounded() / 100
        }
        let js = "window.MMNative && MMNative._lv([" + lv.map { String($0) }.joined(separator: ",") + "])"
        DispatchQueue.main.async {
            guard UIApplication.shared.applicationState == .active else { return }
            self.web?.evaluateJavaScript(js) { _, _ in }
        }
    }

    // ---- 잠금 화면·제어 센터 (이전/다음 곡, 진행 막대) ----
    private func setupRemote() {
        let rc = MPRemoteCommandCenter.shared()
        [rc.skipForwardCommand, rc.skipBackwardCommand, rc.seekForwardCommand, rc.seekBackwardCommand].forEach { $0.isEnabled = false }
        rc.playCommand.addTarget { [weak self] _ in self?.rlog("재생"); self?.remotePlay(); return .success }
        rc.pauseCommand.addTarget { [weak self] _ in self?.rlog("멈춤"); self?.remotePause(); return .success }
        rc.togglePlayPauseCommand.addTarget { [weak self] _ in
            guard let self else { return .success }
            self.rlog("재생/멈춤")
            if self.voices[self.lead].playing || self.voices[self.lead].wantPlay { self.remotePause() } else { self.remotePlay() }
            return .success
        }
        rc.nextTrackCommand.addTarget { [weak self] _ in self?.cmd("nexttrack"); return .success }
        rc.previousTrackCommand.addTarget { [weak self] _ in self?.cmd("previoustrack"); return .success }
        rc.changePlaybackPositionCommand.addTarget { [weak self] e in
            guard let self, let e = e as? MPChangePlaybackPositionCommandEvent else { return .commandFailed }
            self.cmd("seekto", ["seekTime": e.positionTime])
            return .success
        }
        [rc.playCommand, rc.pauseCommand, rc.togglePlayPauseCommand, rc.nextTrackCommand, rc.previousTrackCommand, rc.changePlaybackPositionCommand].forEach { $0.isEnabled = true }
    }

    // 잠금 화면·이어폰 버튼 기록 (흔들어 보내는 기록에 남음)
    private func rlog(_ m: String) {
        let v = voices[lead]
        var r = URLRequest(url: Engine.base.appendingPathComponent("api/phone/log"))
        r.httpMethod = "POST"
        r.httpBody = "앱 미디어 버튼: \(m) (재생 중 \(v.playing), 파일 \(v.file != nil))".data(using: .utf8)
        session.dataTask(with: r).resume()
    }

    private func cmd(_ a: String, _ d: [String: Any] = [:]) {
        lastActive = Date()
        Engine.heal()
        let j = (try? JSONSerialization.data(withJSONObject: d)).flatMap { String(data: $0, encoding: .utf8) } ?? "{}"
        web?.evaluateJavaScript("window.MMNative && MMNative._cmd('\(a)', \(j))") { _, _ in }
    }

    // 재생·멈춤은 앱이 바로 (화면이 잠들어 있어도 됨) → 화면에는 알림
    private func remotePlay() {
        lastActive = Date(); lastPause = .distantPast
        Engine.heal()
        let v = voices[lead]
        guard !v.playing, v.file != nil || v.av != nil else { return cmd("play") }
        ensureRunning()
        emit(lead, "resume", ["t": v.pausedAt])
        v.play()
        updateNowPlaying()
    }

    private var lastPause = Date.distantPast
    private func remotePause() {
        lastActive = Date()
        let on = voices.filter { $0.playing || $0.wantPlay }
        // 블루투스 이어폰이 상태를 잘못 알고 '멈춤'만 보내는 경우: 멈춘 상태에서 '멈춤'이 또 오면 다시 누른 것으로 보고 재생 (화면과 같은 방식)
        if on.isEmpty {
            if Date().timeIntervalSince(lastPause) < 30 * 60 { lastPause = .distantPast; remotePlay() }
            return
        }
        lastPause = Date()
        for v in on { v.pause(); emit(v.i, "pause", ["t": v.pausedAt]) }
        updateNowPlaying()
    }

    func updateNowPlaying() {
        let v = voices[lead]
        var info: [String: Any] = [MPMediaItemPropertyTitle: meta["title"] ?? "", MPMediaItemPropertyArtist: meta["artist"] ?? "", MPMediaItemPropertyAlbumTitle: meta["album"] ?? ""]
        let prog = v.duration.isFinite && v.duration > 0 ? v.position / v.duration : 0
        if let a = LiveCard.shared.artwork(progress: prog) ?? artwork { info[MPMediaItemPropertyArtwork] = a } // 정보를 얹은 앨범 그림
        if v.av != nil { info[MPNowPlayingInfoPropertyIsLiveStream] = true }
        else if v.duration.isFinite && v.duration > 0 { info[MPMediaItemPropertyPlaybackDuration] = v.duration }
        info[MPNowPlayingInfoPropertyElapsedPlaybackTime] = v.position
        info[MPNowPlayingInfoPropertyPlaybackRate] = v.playing ? 1.0 : 0.0
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
    }

    private func setMeta(_ d: [String: Any]) {
        meta = ["title": d["title"] as? String ?? "", "artist": d["artist"] as? String ?? "", "album": d["album"] as? String ?? ""]
        let art = d["art"] as? String ?? ""
        if art != artURL {
            artURL = art; artwork = nil; LiveCard.shared.setBase(nil)
            if let u = URL(string: art), !art.isEmpty {
                session.dataTask(with: u) { [weak self] data, _, _ in
                    guard let self, let data, let img = UIImage(data: data) else { return }
                    DispatchQueue.main.async {
                        guard self.artURL == art else { return }
                        self.artwork = MPMediaItemArtwork(boundsSize: img.size) { _ in img }
                        LiveCard.shared.setBase(img)
                        self.updateNowPlaying()
                    }
                }.resume()
            }
        }
        updateNowPlaying()
    }

    func ensureRunning() {
        if engine.isRunning { return }
        let ses = AVAudioSession.sharedInstance()
        if ses.category != .playback || !ses.categoryOptions.isEmpty { try? ses.setCategory(.playback, mode: .default, options: []) }
        try? ses.setActive(true)
        engine.prepare()
        try? engine.start()
    }

    @objc private func cfgChange() { // 이어폰을 바꾸는 등: 엔진이 멈춤 → 다시 켜고 재생 중이던 곡을 이어서
        DispatchQueue.main.async {
            self.ensureRunning()
            self.voices.forEach { $0.resumeAfterRestart() }
        }
    }

    @objc private func interrupt(_ n: Notification) { // 전화 등: 멈춘 걸 화면에도 알림
        guard let t = n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt, let type = AVAudioSession.InterruptionType(rawValue: t) else { return }
        DispatchQueue.main.async {
            if type == .began {
                for v in self.voices where v.playing { v.pause(); self.emit(v.i, "pause", ["t": v.pausedAt]) }
            } else { self.ensureRunning() }
        }
    }

    func emit(_ i: Int, _ ev: String, _ d: [String: Any] = [:]) {
        let j = (try? JSONSerialization.data(withJSONObject: d)).flatMap { String(data: $0, encoding: .utf8) } ?? "{}"
        DispatchQueue.main.async {
            self.web?.evaluateJavaScript("window.MMNative && MMNative._ev(\(i), '\(ev)', \(j))") { _, _ in }
            if ev == "ended" || ev == "pause" { self.lastActive = Date() }
            if i == self.lead && ["playing", "pause", "ended", "seeked", "loadedmetadata", "error"].contains(ev) { self.updateNowPlaying() }
        }
    }

    func handle(_ d: [String: Any]) {
        guard let op = d["op"] as? String else { return }
        let i = (d["i"] as? Int) ?? 0
        let v = (0..<voices.count).contains(i) ? voices[i] : nil
        switch op {
        case "src": v?.setSource(d["url"] as? String ?? "")
        case "play":
            lead = i; lastActive = Date(); v?.play()
            LiveCard.shared.setWave(v?.envelope ?? []) // 아직 못 쟀으면 비워 두고, 재면 채움
        case "live": LiveCard.shared.update(d)
        case "meta": setMeta(d)
        case "viz": setViz((d["on"] as? Bool) ?? false)
        case "pause": v?.pause()
        case "seek": v?.seek((d["t"] as? Double) ?? 0)
        case "vol": v?.setVolume(Float((d["v"] as? Double) ?? 1))
        case "gain": v?.gain.globalGain = Float(max(-24, min(24, (d["db"] as? Double) ?? 0)))
        case "eq":
            let g = (d["g"] as? [Double]) ?? []
            for (k, b) in eq.bands.enumerated() { b.gain = Float(k < g.count ? g[k] : 0) } // 넘치는 건 뒤의 리미터가 막음
        case "measure":
            measure(id: d["id"] as? String ?? "", k: (d["k"] as? Int) ?? 0)
        case "gapLevels":
            gapLevels(id: d["id"] as? String ?? "", k: (d["k"] as? Int) ?? 0, ft: d["ft"] as? String ?? "")
        default: break
        }
    }

    // ---- 음량 재기: 화면의 measure 와 같은 방식 (0.4초 묶음 RMS, 4칸 건너뛰기, -60dB 게이트 후 평균-10dB 게이트) ----
    private func measure(id: String, k: Int) {
        let reply: (String) -> Void = { s in DispatchQueue.main.async { self.web?.evaluateJavaScript("window.MMNative && MMNative._measured(\(k), \(s))", completionHandler: nil) } }
        // 지금 재생용으로 받는(받은) 곡이면 그 파일로 잼 (두 번 받지 않게)
        if let v = voices.first(where: { $0.url.contains("id=\(id)") }) {
            var tries = 0
            func wait() {
                if let f = v.tmp, v.url.contains("id=\(id)") { return self.measureFile(f, keep: true, reply) }
                tries += 1
                if tries > 240 || !v.url.contains("id=\(id)") { return reply("null") }
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.5, execute: wait)
            }
            return wait()
        }
        guard let u = URL(string: Engine.base.absoluteString + "stream?id=" + (id.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? id)) else { return reply("null") }
        session.downloadTask(with: u) { tmp, resp, _ in
            guard let tmp, (resp as? HTTPURLResponse)?.statusCode == 200 else { return reply("null") }
            let f = FileManager.default.temporaryDirectory.appendingPathComponent("mm-measure-\(k).m4a")
            try? FileManager.default.removeItem(at: f)
            guard (try? FileManager.default.moveItem(at: tmp, to: f)) != nil else { return reply("null") }
            self.measureFile(f, keep: false, reply)
        }.resume()
    }

    // ---- 한 영상 여러 곡: 곡 사이 찾기 재료 (0.1초마다 크기) — 파일은 measure 와 같은 길로 구함, 조금씩 읽음 ----
    /// ft: 음악 특징(MusicFeat)도 재서 남길 파일 (엔진이 알려 줌, 곡 사이 찾기 v4)
    private func gapLevels(id: String, k: Int, ft: String = "") {
        let reply: (String) -> Void = { s in DispatchQueue.main.async { self.web?.evaluateJavaScript("window.MMNative && MMNative._measured(\(k), \(s))", completionHandler: nil) } }
        if let v = voices.first(where: { $0.url.contains("id=\(id)") }) {
            var tries = 0
            func wait() {
                if let f = v.tmp, v.url.contains("id=\(id)") { return self.gapFile(f, keep: true, k: k, ft: ft, reply) }
                tries += 1
                if tries > 1800 || !v.url.contains("id=\(id)") { return reply("null") }
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.5, execute: wait)
            }
            return wait()
        }
        guard let u = URL(string: Engine.base.absoluteString + "stream?id=" + (id.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? id)) else { return reply("null") }
        session.downloadTask(with: u) { tmp, resp, _ in
            guard let tmp, (resp as? HTTPURLResponse)?.statusCode == 200 else { return reply("null") }
            let f = FileManager.default.temporaryDirectory.appendingPathComponent("mm-gap-\(k).m4a")
            try? FileManager.default.removeItem(at: f)
            guard (try? FileManager.default.moveItem(at: tmp, to: f)) != nil else { return reply("null") }
            self.gapFile(f, keep: false, k: k, ft: ft, reply)
        }.resume()
    }

    private func gapFile(_ f: URL, keep: Bool, k: Int, ft: String = "", _ reply: @escaping (String) -> Void) {
        DispatchQueue.global(qos: .utility).async {
            defer { if !keep { try? FileManager.default.removeItem(at: f) } }
            guard let file = try? AVAudioFile(forReading: f) else { return reply("null") }
            let fmt = file.processingFormat, ch = Int(fmt.channelCount)
            let win = AVAudioFrameCount(max(1, fmt.sampleRate / 10))
            guard let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: win * 20) else { return reply("null") }
            var out = ""
            out.reserveCapacity(1 << 16)
            var sum = 0.0, cnt = 0
            var sent = 0, inOut = 0 // 넘긴 칸 수, out 에 든 칸 수 (5분 = 3000칸마다 먼저 넘김)
            let mf: MusicFeat? = ft.isEmpty ? nil : MusicFeat(srcRate: fmt.sampleRate)
            while file.framePosition < file.length {
                do { try file.read(into: buf, frameCount: win * 20) } catch { break }
                let n = Int(buf.frameLength)
                guard n > 0, let data = buf.floatChannelData else { break }
                for i in 0..<n {
                    var s2 = 0.0, mono = 0.0
                    for c in 0..<ch { let x = Double(data[c][i]); s2 += x * x; mono += x }
                    mf?.push(mono / Double(max(1, ch)))
                    sum += s2 / Double(max(1, ch)); cnt += 1
                    if cnt >= Int(win) {
                        if !out.isEmpty { out.append(",") }
                        out.append(String(Int((10 * log10(sum / Double(cnt) + 1e-12)).rounded())))
                        sum = 0; cnt = 0
                        inOut += 1
                        if inOut >= 3000 {
                            let js = "window.MMNative && MMNative._gapPart(\(k), \(sent), '\(out)')"
                            DispatchQueue.main.async { self.web?.evaluateJavaScript(js, completionHandler: nil) }
                            sent += inOut; inOut = 0; out = ""
                        }
                    }
                }
            }
            mf?.save(ft)
            reply(out.isEmpty && sent == 0 ? "null" : "'" + out + "'")
        }
    }

    private func measureFile(_ f: URL, keep: Bool, _ reply: @escaping (String) -> Void) {
            DispatchQueue.global(qos: .utility).async {
                defer { if !keep { try? FileManager.default.removeItem(at: f) } }
                guard let file = try? AVAudioFile(forReading: f) else { return reply("null") }
                let fmt = file.processingFormat, ch = Int(fmt.channelCount)
                let block = AVAudioFrameCount(fmt.sampleRate * 0.4)
                guard let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: block) else { return reply("null") }
                var blocks: [Double] = []
                while file.framePosition < file.length {
                    do { try file.read(into: buf, frameCount: block) } catch { break }
                    let n = Int(buf.frameLength)
                    guard n == Int(block), let data = buf.floatChannelData else { break }
                    var sum = 0.0, cnt = 0
                    var i = 0
                    while i < n { for c in 0..<ch { let x = Double(data[c][i]); sum += x * x }; cnt += ch; i += 4 }
                    blocks.append(sum / Double(max(1, cnt)))
                }
                let db = { (x: Double) in 10 * log10(x + 1e-12) }
                let g1 = blocks.filter { db($0) > -60 }
                if g1.isEmpty { return reply("'silent'") }
                let m1 = g1.reduce(0, +) / Double(g1.count)
                let g2 = g1.filter { db($0) > db(m1) - 10 }
                let L = db(g2.reduce(0, +) / Double(max(1, g2.count)))
                reply(String(format: "%.2f", L))
            }
    }
}

final class Voice {
    let i: Int
    unowned let owner: NativeAudio
    let player = AVAudioPlayerNode()
    // 형식 바꾸개: 곡마다 표본 빈도가 다름(유튜브 AAC 44.1kHz · Opus 48kHz · 내 파일 여러 가지). 섞개(mixer)는 들어오는 형식이 바뀌어도
    // 돌아가는 중에 다시 이을 수 있어서, 재생기는 여기에만 잇고 뒤(음량 보정 → 섞개)는 늘 같은 형식으로 둠
    let conv = AVAudioMixerNode()
    let gain = AVAudioUnitEQ(numberOfBands: 0) // 곡별 음량 보정 (globalGain, 키우기도 됨)
    var url = ""
    var file: AVAudioFile?
    var tmp: URL?
    var segStart = 0.0          // 지금 예약한 구간의 시작(초)
    var pausedAt = 0.0
    var playing = false
    var wantPlay = false
    var gen = 0                 // 소스·구간이 바뀔 때마다 +1 (지난 완료 알림 무시)
    var volume: Float = 1
    var task: URLSessionDownloadTask?
    // 방송(HLS)
    var av: AVPlayer?
    var avObs: Any?
    var avStatus: NSKeyValueObservation?

    init(i: Int, owner: NativeAudio) {
        self.i = i; self.owner = owner
        owner.engine.attach(player); owner.engine.attach(conv); owner.engine.attach(gain)
        let fixed = AVAudioFormat(standardFormatWithSampleRate: 48000, channels: 2)
        owner.engine.connect(player, to: conv, format: nil)
        owner.engine.connect(conv, to: gain, format: fixed)
        owner.engine.connect(gain, to: owner.submix, fromBus: 0, toBus: AVAudioNodeBus(i), format: fixed)
    }

    private var sr: Double { file?.processingFormat.sampleRate ?? 44100 }
    var duration: Double { guard let f = file else { return .nan }; return Double(f.length) / f.processingFormat.sampleRate }

    var position: Double {
        if let av { return av.currentTime().seconds.isFinite ? av.currentTime().seconds : 0 }
        guard playing, let nt = player.lastRenderTime, let pt = player.playerTime(forNodeTime: nt) else { return pausedAt }
        return min(duration.isNaN ? .greatestFiniteMagnitude : duration, segStart + Double(pt.sampleTime) / pt.sampleRate)
    }

    var retried = false
    var envelope: [UInt8]?

    // 곡을 40칸으로 나눠 칸마다 음량(RMS) → 0~100 (가장 큰 칸이 100)
    static func envelope(_ url: URL) -> [UInt8]? {
        guard let f = try? AVAudioFile(forReading: url) else { return nil }
        let fmt = f.processingFormat, total = f.length, N = 40
        guard total > 0, let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: 16384) else { return nil }
        var sums = [Double](repeating: 0, count: N), cnts = [Int](repeating: 0, count: N)
        var pos: AVAudioFramePosition = 0
        while pos < total {
            do { try f.read(into: buf, frameCount: 16384) } catch { break }
            let n = Int(buf.frameLength)
            guard n > 0, let ch = buf.floatChannelData else { break }
            var i = 0
            while i < n {
                let b = min(N - 1, Int(Double(pos + AVAudioFramePosition(i)) / Double(total) * Double(N)))
                let x = Double(ch[0][i]); sums[b] += x * x; cnts[b] += 1
                i += 8
            }
            pos += AVAudioFramePosition(n)
        }
        let rms = (0..<N).map { cnts[$0] > 0 ? sqrt(sums[$0] / Double(cnts[$0])) : 0 }
        let mx = rms.max() ?? 0
        guard mx > 0 else { return [UInt8](repeating: 8, count: N) }
        return rms.map { UInt8(max(8, min(100, ($0 / mx) * 100))) }
    }
    func setSource(_ u: String, retry: Bool = false) {
        if !retry { retried = false }
        gen += 1
        task?.cancel(); task = nil
        softStop()
        stopAV()
        playing = false; wantPlay = false; segStart = 0; pausedAt = 0
        file = nil
        if let t = tmp { try? FileManager.default.removeItem(at: t); tmp = nil }
        url = u
        guard !u.isEmpty, let url = URL(string: u) else { return }
        if url.path.hasSuffix(".m3u8") { return openAV(url) } // 방송
        let g = gen
        task = owner.session.downloadTask(with: url) { [weak self] loc, resp, err in
            guard let self else { return }
            DispatchQueue.main.async {
                guard g == self.gen else { return }
                if resp == nil && !self.retried {
                    self.retried = true
                    let want = self.wantPlay
                    return Engine.heal { _ in guard g == self.gen else { return }; self.setSource(u, retry: true); if want { self.wantPlay = true } }
                }
                guard let loc, (resp as? HTTPURLResponse).map({ $0.statusCode == 200 || $0.statusCode == 206 }) == true else {
                    return self.owner.emit(self.i, "error", ["code": 2, "msg": err?.localizedDescription ?? "받기 실패"])
                }
                let dst = FileManager.default.temporaryDirectory.appendingPathComponent("mm-voice-\(self.i)-\(g).\(Voice.ext(resp))")
                try? FileManager.default.removeItem(at: dst)
                do {
                    try FileManager.default.moveItem(at: loc, to: dst)
                    let f = try AVAudioFile(forReading: dst)
                    if dst.pathExtension.lowercased() == "caf" && f.length <= 0 { // Opus CAF를 열었는데 길이를 모름 = 재생할 것이 없음 (소리 없이 시간만 감) → AAC로
                        throw NSError(domain: "MineMusic", code: 4)
                    }
                    self.tmp = dst; self.file = f
                    self.envelope = nil
                    DispatchQueue.global(qos: .utility).async { // 곡 전체 음량 모양 (잠금 화면 카드)
                        let env = Voice.envelope(dst)
                        DispatchQueue.main.async {
                            // Opus(CAF)를 풀었는데 처음부터 끝까지 소리가 0이면 아이폰이 이 형식을 제대로 못 푼 것 → 화면이 이 곡만 AAC로 다시 받음
                            if self.url == u, dst.pathExtension.lowercased() == "caf", env == nil || env!.allSatisfy({ $0 == 8 }) {
                                self.owner.emit(self.i, "error", ["code": 4, "msg": "Opus 소리를 풀지 못했어요"])
                                return
                            }
                            guard self.url == u, let env else { return }
                            self.envelope = env
                            if self.owner.lead == self.i { LiveCard.shared.setWave(env) }
                        }
                    }
                    // 파일 형식(표본 빈도·채널)에 맞춰 다시 연결 (뒤의 믹서가 맞춰 줌)
                    let cur = self.player.outputFormat(forBus: 0), nf = f.processingFormat
                    if cur.sampleRate != nf.sampleRate || cur.channelCount != nf.channelCount { // 형식이 같으면 다시 잇지 않음 (잇는 순간 잡음이 날 수 있어)
                        self.fadeTok += 1; self.player.stop()
                        // 재생기 → 형식 바꾸개(섞개)만 새 형식으로 다시 이음. 음량 보정(EQ)은 돌아가는 중에 형식을 바꾸면 앱이 죽어서
                        // (Opus 48kHz ↔ AAC 44.1kHz 곡을 오갈 때 죽던 원인) 늘 같은 형식으로 둠
                        self.owner.engine.disconnectNodeOutput(self.player)
                        self.owner.engine.connect(self.player, to: self.conv, format: nf)
                    }
                    self.owner.emit(self.i, "loadedmetadata", ["dur": self.duration, "buf": self.duration, "t": self.pausedAt])
                    if self.wantPlay { self.startAt(self.pausedAt) }
                } catch {
                    try? FileManager.default.removeItem(at: dst)
                    self.owner.emit(self.i, "error", ["code": 4, "msg": "이 형식은 재생할 수 없어요"])
                }
            }
        }
        task?.resume()
    }

    // 파일 형식 힌트 (주소가 /stream 이라 확장자가 없음)
    static func ext(_ r: URLResponse?) -> String {
        let m = (r?.mimeType ?? "").lowercased()
        let map = ["audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/flac": "flac", "audio/x-flac": "flac", "audio/wav": "wav", "audio/x-wav": "wav",
                   "audio/aac": "aac", "audio/ogg": "ogg", "audio/opus": "ogg", "audio/aiff": "aif", "audio/x-aiff": "aif",
                   "audio/x-caf": "caf"] // caf: 유튜브 Opus를 엔진이 CAF로 옮겨 담은 것
        if let e = map[m] { return e }
        let e = ((r?.url?.path ?? "") as NSString).pathExtension.lowercased()
        return ["mp3", "flac", "wav", "aac", "ogg", "oga", "opus", "aif", "aiff", "m4b", "caf"].contains(e) ? e : "m4a"
    }

    private func schedule(from t: Double) {
        guard let f = file else { return }
        gen += 1
        let g = gen
        fadeTok += 1
        player.stop()
        let start = AVAudioFramePosition(max(0, min(t, duration)) * sr)
        let left = f.length - start
        segStart = Double(start) / sr
        guard left > 0 else { return }
        player.scheduleSegment(f, startingFrame: start, frameCount: AVAudioFrameCount(left), at: nil, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            DispatchQueue.main.async {
                guard let self, g == self.gen, self.playing else { return }
                self.playing = false; self.pausedAt = self.duration
                self.owner.emit(self.i, "ended", ["t": self.duration])
            }
        }
    }

    private func startAt(_ t: Double) {
        owner.ensureRunning()
        schedule(from: t)
        player.volume = volume
        player.play()
        playing = true; wantPlay = false
        owner.emit(i, "playing", ["t": t])
    }

    func play() {
        if let av { owner.ensureRunning(); av.play(); playing = true; owner.emit(i, "playing", ["t": position]); return }
        guard file != nil else { wantPlay = true; return } // 아직 받는 중: 받으면 시작
        if playing { return }
        startAt(pausedAt)
    }

    func pause() {
        wantPlay = false
        if let av { av.pause(); playing = false; return }
        guard playing else { return }
        pausedAt = position
        gen += 1 // 멈출 때의 완료 알림은 무시
        softStop()
        playing = false
    }

    // 재생 중에 바로 끊으면 이어폰에서 '틱/지직' → 70ms 동안 소리를 줄인 뒤 멈춤
    private var fadeTok = 0
    private func softStop() {
        fadeTok += 1
        guard playing, owner.engine.isRunning, player.isPlaying else { player.stop(); player.volume = volume; return }
        let tok = fadeTok, v0 = player.volume
        var k = 0
        func step() {
            guard tok == fadeTok else { return }
            k += 1
            if k >= 6 { player.stop(); player.volume = volume; return }
            player.volume = v0 * Float(6 - k) / 6
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.012, execute: step)
        }
        step()
    }

    func seek(_ t: Double) {
        if let av { av.seek(to: CMTime(seconds: t, preferredTimescale: 600)); owner.emit(i, "seeked", ["t": t]); return }
        pausedAt = t
        guard file != nil else { return }
        if playing { schedule(from: t); player.play() }
        owner.emit(i, "seeked", ["t": t])
    }

    func setVolume(_ v: Float) { volume = v; player.volume = v; av?.volume = v }

    func resumeAfterRestart() {
        guard playing, file != nil else { return }
        let t = position
        schedule(from: t); player.volume = volume; player.play()
    }

    // ---- 방송(HLS): AVPlayer ----
    private func openAV(_ u: URL) {
        let p = AVPlayer(url: u)
        p.volume = volume
        av = p
        avStatus = p.currentItem?.observe(\.status, options: [.new]) { [weak self] item, _ in
            DispatchQueue.main.async {
                guard let self, self.av === p else { return }
                if item.status == .readyToPlay { self.owner.emit(self.i, "loadedmetadata", ["live": true, "t": 0]) }
                if item.status == .failed { self.owner.emit(self.i, "error", ["code": 2, "msg": item.error?.localizedDescription ?? "방송을 열지 못했어요"]) }
            }
        }
        if wantPlay { play() }
    }

    private func stopAV() {
        if let p = av { p.pause(); p.replaceCurrentItem(with: nil) }
        av = nil; avStatus = nil
    }
}
