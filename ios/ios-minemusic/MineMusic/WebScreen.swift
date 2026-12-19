import SwiftUI
import WebKit
import UIKit
import AVFoundation

struct WebScreen: UIViewRepresentable {
    func makeCoordinator() -> WebController { WebController() }
    func makeUIView(context: Context) -> WKWebView { context.coordinator.web }
    func updateUIView(_ uiView: WKWebView, context: Context) {}
}

/// 웹 화면과 앱 사이. 웹 화면은 안드로이드 앱과 같은 이름(window.TDAndroid)으로 앱 기능을 부름 → 여기서 iOS 방식으로
/// 흔들면 기록 보내기
final class TDWebView: WKWebView {
    var onShake: (() -> Void)?
    override func motionEnded(_ motion: UIEvent.EventSubtype, with event: UIEvent?) {
        if motion == .motionShake { onShake?() } else { super.motionEnded(motion, with: event) }
    }
}

final class WebController: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    let web: TDWebView
    let audio = NativeAudio()
    private var navObs: [NSKeyValueObservation] = []

    // 안드로이드 앱의 TDAndroid 와 같은 모양. 아이폰에서 아직 없는 기능(방송사 로그인·음성 검색·QR)은 넣지 않음 → 화면이 알아서 안내
    private static let bridgeJS = """
    (function () {
      if (window.MMAndroid) return;
      window.MMiOS = true;
      document.documentElement.classList.add('mmios');
      const post = (m, a) => { try { webkit.messageHandlers.td.postMessage({ m: m, a: a || [] }); } catch (e) { } };
      // 안드로이드 앱의 MMAndroid 와 같은 모양
      window.MMAndroid = {
        media: (on, t, ar, al, art) => { try { webkit.messageHandlers.nm.postMessage({ op: 'meta', title: t || '', artist: ar || '', album: al || '', art: art ? location.origin + art : '' }); } catch (e) { } }, // 잠금 화면 곡 정보 → 앱
        scanQr: () => post('scanQr'),
        hasAudio: () => true,    // 아이폰: 앱의 문서 폴더(파일 앱)라 권한이 필요 없음
        askAudio: () => { },
        netType: () => window.__mmNet || 'wifi',
        version: () => '\(Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "")',
        openUrl: (u) => post('open', [String(u || '')]),
        openTubeDeck: () => false,
        copy: (t) => post('copy', [String(t || '')]),
        ringtone: (j) => post('ringtone', [String(j || '')]), // 벨소리 만들기 → m4a → 공유 창(GarageBand)
        exportM4A: (j) => post('exportM4A', [String(j || '')]), // 내보내기: Opus(CAF) 곡 → 태그 넣은 .m4a (파일 앱)
        quit: () => { },
      };
      // 아이폰은 확인 창(confirm·alert)이 떠 있는 동안 웹 오디오를 '중단'으로 바꾸고 다시 켜지 않음
      // → 재생은 되는데 소리만 안 남. 창이 닫히면 바로, 그리고 재생 중인데 멈춰 있으면 1초 안에 다시 켬
      const wake = () => { try { if (typeof actx !== 'undefined' && actx && actx.state !== 'running' && typeof A !== 'undefined' && A.some(a => !a.paused)) actx.resume(); } catch (e) { } };
      ['confirm', 'alert', 'prompt'].forEach(k => { const f = window[k]; window[k] = function () { try { return f.apply(window, arguments); } finally { setTimeout(wake, 0); setTimeout(wake, 400); } }; });
      setInterval(wake, 1000);
      document.addEventListener('visibilitychange', () => { if (!document.hidden) wake(); });
    })();
    """

    override init() {
        let cfg = WKWebViewConfiguration()
        cfg.allowsInlineMediaPlayback = true
        cfg.allowsPictureInPictureMediaPlayback = true
        cfg.allowsAirPlayForMediaPlayback = true
        cfg.mediaTypesRequiringUserActionForPlayback = []
        cfg.websiteDataStore = .default()
        if #available(iOS 16.4, *) { cfg.preferences.isElementFullscreenEnabled = true } // 멀티뷰 전체보기 (요소 전체 화면) // 설정·기록은 앱 안에만 (localStorage)
        let ucc = WKUserContentController()
        ucc.addUserScript(WKUserScript(source: nativeAudioJS, injectionTime: .atDocumentStart, forMainFrameOnly: true)) // 소리는 아이폰 오디오 엔진이 (백그라운드에서도)
        ucc.addUserScript(WKUserScript(source: WebController.bridgeJS, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        cfg.userContentController = ucc
        web = TDWebView(frame: .zero, configuration: cfg)
        super.init()
        // 화면 이동(#/...)은 페이지 로드가 아니라서, 앞뒤 기록이 바뀔 때마다 위쪽 ← → 를 바로 갱신
        navObs = [web.observe(\.canGoBack) { [weak self] _, _ in self?.updateNav() },
                  web.observe(\.canGoForward) { [weak self] _, _ in self?.updateNav() },
                  web.observe(\.url) { [weak self] _, _ in self?.updateNav() }]
        ucc.add(self, name: "td")
        ucc.add(self, name: "nm")
        audio.web = web
        web.isOpaque = false
        web.backgroundColor = .black
        web.scrollView.backgroundColor = .black
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.allowsBackForwardNavigationGestures = false // 웹 화면이 직접 좌우 밀기로 앞뒤 이동 (두 번 가지 않게)
        web.navigationDelegate = self
        NotificationCenter.default.addObserver(self, selector: #selector(appFront), name: UIApplication.willEnterForegroundNotification, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(flushAdd), name: AddInbox.note, object: nil)
        web.uiDelegate = self
        if #available(iOS 16.4, *) { web.isInspectable = true } // 맥 없이도 문제 볼 때를 위해 (사파리 웹 속성)
        web.loadHTMLString(Self.waitHTML("MineMusic 준비 중…"), baseURL: nil)
        Engine.waitReady { [weak self] ok in
            guard let self else { return }
            if ok { self.web.evaluateJavaScript("location.replace(\(Engine.base.absoluteString.debugDescription))", completionHandler: nil) } // '준비 중' 화면을 기록에 남기지 않음
            else { self.web.loadHTMLString(Self.waitHTML("엔진을 시작하지 못했어요. 앱을 완전히 닫았다가 다시 열어 주세요."), baseURL: nil) }
        }
    }

    // 앱으로 돌아왔을 때 엔진이 응답하지 않으면 다시 열고 화면을 새로 불러옴
    @objc private func appFront() {
        Engine.heal { [weak self] healed in if healed { self?.web.reload() } }
    }

    static func waitHTML(_ msg: String) -> String {
        "<html><head><meta name=viewport content='width=device-width'></head><body style='background:#000;color:#aaa;font:16px -apple-system;display:flex;align-items:center;justify-content:center;height:90vh'>\(msg)</body></html>"
    }

    // 앞·뒤로 갈 수 있는지 웹 화면에 알려 줌 (TDAndroid.nav)
    private func updateNav() {
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            let l = self.web.backForwardList
            // 처음의 '준비 중' 화면으로는 돌아가지 않음 (엔진 화면만)
            let b = l.backItem.map { $0.url.host == "127.0.0.1" } ?? false
            let f = l.forwardItem != nil
            let n = (b ? "b" : "") + (f ? "f" : "")
            self.web.evaluateJavaScript("window.__tdNav=\(n.debugDescription);(function(n){var b=document.getElementById('back'),f=document.getElementById('fwd');if(b)b.classList.toggle('dis',n.indexOf('b')<0);if(f)f.classList.toggle('dis',n.indexOf('f')<0);})(window.__tdNav)", completionHandler: nil)
        }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { updateNav(); flushAdd() }

    /// TubeDeck 에서 받은 영상 → 엔진 화면이 준비되면 mmAddFromTube (목록을 다 불러올 때까지 잠깐 기다림)
    @objc func flushAdd() {
        guard let d = AddInbox.pending, web.url?.host == "127.0.0.1" else { return }
        AddInbox.pending = nil
        let js = "(function f(n){if(window.mmAddFromTube&&document.readyState==='complete'){setTimeout(function(){var s=atob('\(d)'.replace(/-/g,'+').replace(/_/g,'/'));mmAddFromTube(new TextDecoder().decode(Uint8Array.from(s,function(c){return c.charCodeAt(0)})));},1200)}else if(n<80)setTimeout(function(){f(n+1)},250)})(0)"
        web.evaluateJavaScript(js, completionHandler: nil)
    }

    // 127.0.0.1(엔진) 밖의 주소는 사파리·유튜브 앱으로
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let u = action.request.url else { return decisionHandler(.allow) }
        let local = u.host == "127.0.0.1" || u.host == "localhost" || u.scheme == "about" || u.scheme == "blob" || u.scheme == "data"
        if !local && action.targetFrame?.isMainFrame != false && (u.scheme == "http" || u.scheme == "https") {
            UIApplication.shared.open(u)
            return decisionHandler(.cancel)
        }
        decisionHandler(.allow)
    }

    // window.open
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = action.request.url { if u.host == "127.0.0.1" { webView.load(action.request) } else { UIApplication.shared.open(u) } }
        return nil
    }

    // 엔진이 멈췄으면(아이폰이 오래 쉬게 한 뒤 등) 다시 띄울 수 없어서 안내
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { webView.reload() }

    // alert·confirm·prompt
    var top: UIViewController? {
        var c = UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow?.rootViewController }.first
        while let p = c?.presentedViewController { c = p }
        return c
    }

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping () -> Void) {
        let a = UIAlertController(title: nil, message: message, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "확인", style: .default) { _ in completionHandler() })
        if let t = top { t.present(a, animated: true) } else { completionHandler() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void) {
        let a = UIAlertController(title: nil, message: message, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "취소", style: .cancel) { _ in completionHandler(false) })
        a.addAction(UIAlertAction(title: "확인", style: .default) { _ in completionHandler(true) })
        if let t = top { t.present(a, animated: true) } else { completionHandler(false) }
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (String?) -> Void) {
        let a = UIAlertController(title: nil, message: prompt, preferredStyle: .alert)
        a.addTextField { $0.text = defaultText }
        a.addAction(UIAlertAction(title: "취소", style: .cancel) { _ in completionHandler(nil) })
        a.addAction(UIAlertAction(title: "확인", style: .default) { _ in completionHandler(a.textFields?.first?.text) })
        if let t = top { t.present(a, animated: true) } else { completionHandler(nil) }
    }

    /// 앱 전체보기: 아이폰·아이패드 모두 가로로 돌림, 상태 표시줄·홈 막대 숨김. 화면의 ⟳ 버튼으로 가로·세로 바꿈
    private var fullLandscape = true
    func setFull(_ on: Bool) {
        FullState.shared.full = on
        fullLandscape = true
        orient(on ? .landscape : .allButUpsideDown, want: on ? .landscapeRight : .portrait)
    }

    func rotateFull() {
        guard FullState.shared.full else { return }
        fullLandscape.toggle()
        orient(fullLandscape ? .landscape : .portrait, want: fullLandscape ? .landscapeRight : .portrait)
    }

    private func orient(_ mask: UIInterfaceOrientationMask, want: UIInterfaceOrientationMask) {
        AppDelegate.mask = mask
        guard let scene = web.window?.windowScene ?? UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first else { return }
        scene.keyWindow?.rootViewController?.setNeedsUpdateOfSupportedInterfaceOrientations()
        scene.requestGeometryUpdate(.iOS(interfaceOrientations: want)) { _ in }
    }

    // 아이폰을 흔들면: 엔진 기록(최근 기록 + 기록 파일)을 파일로 만들어 공유 (문제 확인용)
    private func askShareLog() {
        guard let t = top, !(t is UIActivityViewController), !(t is UIAlertController) else { return }
        let a = UIAlertController(title: "기록 보내기", message: "문제 확인용으로 MineMusic 기록을 파일로 보낼까요?\n(영상 주소·오류 내용이 들어 있어요. 로그인 정보는 없어요)", preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "취소", style: .cancel))
        a.addAction(UIAlertAction(title: "보내기", style: .default) { [weak self] _ in self?.shareLog() })
        t.present(a, animated: true)
    }

    // 재생기 상태 (소리가 안 날 때 원인 찾기): 웹 오디오 상태·두 오디오 요소·음량 보정
    private static let diagJS = """
    (function(){ try {
      const a2 = (typeof A !== 'undefined' ? A : []).map((a, i) => ({ i, paused: a.paused, t: Math.round(a.currentTime), vol: a.volume, muted: a.muted, rs: a.readyState, ns: a.networkState, err: a.error && a.error.code, src: (a.currentSrc || '').slice(-70),
        gain: (typeof gnodes !== 'undefined' && gnodes[i]) ? gnodes[i].gain.value : null }));
      return JSON.stringify({ ai: typeof ai !== 'undefined' ? ai : null, cur: typeof cur !== 'undefined' ? cur : null, songs: typeof songs !== 'undefined' ? songs.length : null,
        actx: (typeof actx !== 'undefined' && actx) ? actx.state : 'none', graphOK: typeof graphOK !== 'undefined' ? graphOK : null, normOn: typeof normOn !== 'undefined' ? normOn : null,
        eqPre: (typeof eqPre !== 'undefined' && eqPre) ? eqPre.gain.value : null, primer: typeof mkPrimer !== 'undefined' ? !!mkPrimer : null, audio: a2 }, null, 1);
    } catch (e) { return 'diag error: ' + e; } })()
    """

    private func shareLog() {
        web.evaluateJavaScript(Self.diagJS) { [weak self] r, _ in self?.shareLog(diag: (r as? String) ?? "(없음)") }
    }

    private func shareLog(diag: String) {
        let g = DispatchGroup()
        var parts = ["", "", ""]
        for (i, path) in ["api/log", "api/logfile", "api/crash"].enumerated() {
            g.enter()
            URLSession.shared.dataTask(with: Engine.base.appendingPathComponent(path)) { d, _, _ in
                parts[i] = d.flatMap { String(data: $0, encoding: .utf8) } ?? "(없음)"
                g.leave()
            }.resume()
        }
        g.notify(queue: .main) { [weak self] in
            guard let self, let t = self.top else { return }
            let v = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "?"
            let head = "MineMusic iOS \(v) · \(UIDevice.current.model) iOS \(UIDevice.current.systemVersion) · \(Date())\n"
            let text = head + "\n== 재생기 상태 ==\n" + diag + "\n\n== 최근 기록 ==\n" + parts[0] + "\n\n== 기록 파일 ==\n" + parts[1] + "\n\n== 멈춤 기록 ==\n" + parts[2]
            let f = FileManager.default.temporaryDirectory.appendingPathComponent("MineMusic-log.txt")
            try? text.write(to: f, atomically: true, encoding: .utf8)
            let vc = UIActivityViewController(activityItems: [f], applicationActivities: nil)
            vc.popoverPresentationController?.sourceView = self.web
            vc.popoverPresentationController?.sourceRect = CGRect(x: self.web.bounds.midX, y: self.web.bounds.midY, width: 1, height: 1)
            t.present(vc, animated: true)
        }
    }

    // window.TDAndroid → 앱
    func userContentController(_ ucc: WKUserContentController, didReceive msg: WKScriptMessage) {
        if msg.name == "nm" { if let d = msg.body as? [String: Any] { audio.handle(d) }; return }
        guard let d = msg.body as? [String: Any], let m = d["m"] as? String else { return }
        let a = d["a"] as? [Any] ?? []
        switch m {
        case "playing":
            UIApplication.shared.isIdleTimerDisabled = (a.first as? Bool) ?? false // 재생 중에는 화면이 꺼지지 않게
        case "rotate":
            rotateFull()
        case "full":
            setFull((a.first as? Bool) ?? false)
        case "scanQr":
            scanXferQr()
        case "copy":
            UIPasteboard.general.string = a.first as? String
        case "open":
            if let s = a.first as? String, let u = URL(string: s) { UIApplication.shared.open(u) }
        case "share":
            let title = a.first as? String ?? "", url = a.count > 1 ? a[1] as? String ?? "" : ""
            var items: [Any] = []
            if let u = URL(string: url) { items.append(u) } else if !title.isEmpty { items.append(title) }
            guard !items.isEmpty, let t = top else { return }
            let vc = UIActivityViewController(activityItems: items, applicationActivities: nil)
            vc.popoverPresentationController?.sourceView = web // 아이패드
            vc.popoverPresentationController?.sourceRect = CGRect(x: web.bounds.midX, y: web.bounds.midY, width: 1, height: 1)
            t.present(vc, animated: true)
        case "ringtone":
            if let str = a.first as? String, let d = str.data(using: .utf8),
               let j = (try? JSONSerialization.jsonObject(with: d)) as? [String: Any] { makeRingtone(j) }
        case "exportM4A":
            if let str = a.first as? String, let d = str.data(using: .utf8),
               let j = (try? JSONSerialization.jsonObject(with: d)) as? [String: Any] { exportM4A(j) }
        case "saveImage":
            if let b = a.first as? String, let data = Data(base64Encoded: b), let img = UIImage(data: data) {
                UIImageWriteToSavedPhotosAlbum(img, nil, nil, nil) // 사진 앱에 저장 (처음 한 번 허락)
            }
        default: break
        }
    }

    // ---- 벨소리 만들기 (사용자 규칙의 예외: 폰 벨소리용 짧은 구간만) ----
    // 아이폰은 앱이 벨소리를 직접 넣을 수 없음 → 구간을 m4a 로 만들어(페이드 포함) 공유 창으로 → GarageBand 에서 '벨소리로 내보내기'
    private func rtDone(_ ok: Bool, _ msg: String) {
        let q = (try? JSONSerialization.data(withJSONObject: [msg])).flatMap { String(data: $0, encoding: .utf8) } ?? "[\"\"]"
        web.evaluateJavaScript("window.__rtDone&&window.__rtDone(\(ok), \(q)[0])", completionHandler: nil)
    }

    private func makeRingtone(_ j: [String: Any]) {
        let path = j["path"] as? String ?? ""
        let start = (j["start"] as? NSNumber)?.doubleValue ?? 0
        let dur = min(30, max(1, (j["dur"] as? NSNumber)?.doubleValue ?? 30)) // 아이폰 벨소리는 30초까지
        let fade = j["fade"] as? Bool ?? true
        var name = (j["name"] as? String ?? "MineMusic 벨소리")
            .replacingOccurrences(of: "[\\\\/:*?\"<>|]+", with: " ", options: .regularExpression)
            .trimmingCharacters(in: .whitespaces)
        if name.isEmpty { name = "MineMusic 벨소리" }
        if name.count > 60 { name = String(name.prefix(60)) }
        let asset = AVURLAsset(url: URL(fileURLWithPath: path))
        guard FileManager.default.fileExists(atPath: path),
              let ex = AVAssetExportSession(asset: asset, presetName: AVAssetExportPresetAppleM4A) else {
            rtDone(false, "벨소리를 만들지 못했어요: 곡 파일을 열 수 없어요"); return
        }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("ringtone", isDirectory: true)
        try? FileManager.default.removeItem(at: dir)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let out = dir.appendingPathComponent(name + ".m4a")
        let ms: (Double) -> CMTime = { CMTime(seconds: $0, preferredTimescale: 1000) }
        ex.outputURL = out
        ex.outputFileType = .m4a
        ex.timeRange = CMTimeRange(start: ms(start), duration: ms(dur))
        if let tr = asset.tracks(withMediaType: .audio).first {
            let fi = fade ? min(1.5, dur / 4) : 0.02, fo = fade ? min(2.5, dur / 3) : 0.03 // 페이드를 꺼도 딸깍 소리만 막음
            let p = AVMutableAudioMixInputParameters(track: tr)
            p.setVolumeRamp(fromStartVolume: 0, toEndVolume: 1, timeRange: CMTimeRange(start: ms(start), duration: ms(fi)))
            p.setVolumeRamp(fromStartVolume: 1, toEndVolume: 0, timeRange: CMTimeRange(start: ms(start + dur - fo), duration: ms(fo)))
            let mix = AVMutableAudioMix()
            mix.inputParameters = [p]
            ex.audioMix = mix
        }
        ex.exportAsynchronously { [weak self] in
            DispatchQueue.main.async {
                guard let self = self else { return }
                guard ex.status == .completed else {
                    self.rtDone(false, "벨소리를 만들지 못했어요: " + (ex.error?.localizedDescription ?? "알 수 없는 오류")); return
                }
                guard let t = self.top else { self.rtDone(false, "공유 창을 열지 못했어요"); return }
                let vc = UIActivityViewController(activityItems: [out], applicationActivities: nil)
                vc.popoverPresentationController?.sourceView = self.web // 아이패드
                vc.popoverPresentationController?.sourceRect = CGRect(x: self.web.bounds.midX, y: self.web.bounds.midY, width: 1, height: 1)
                t.present(vc, animated: true)
                self.rtDone(true, "만들었어요. 공유 창에서 GarageBand 를 고른 뒤, GarageBand 의 내 음악에서 이 곡을 길게 눌러 ‘공유’ › ‘벨소리’로 내보내면 설정 › 사운드 › 벨소리에서 고를 수 있어요")
            }
        }
    }

    // ---- 내보내기: Opus(CAF) 곡 → AAC .m4a (제목·가수·앨범·앨범 아트·가사) → 파일 앱의 MineMusic 내보내기 폴더 ----
    private func expDone(_ ok: Bool, _ msg: String) {
        let q = (try? JSONSerialization.data(withJSONObject: [msg])).flatMap { String(data: $0, encoding: .utf8) } ?? "[\"\"]"
        web.evaluateJavaScript("window.__expDone&&window.__expDone(\(ok), \(q)[0])", completionHandler: nil)
    }

    private func exportM4A(_ j: [String: Any]) {
        let src = j["src"] as? String ?? "", out = j["out"] as? String ?? ""
        let asset = AVURLAsset(url: URL(fileURLWithPath: src))
        guard !out.isEmpty, FileManager.default.fileExists(atPath: src),
              let ex = AVAssetExportSession(asset: asset, presetName: AVAssetExportPresetAppleM4A) else {
            expDone(false, "곡 파일을 열 수 없어요"); return
        }
        let outURL = URL(fileURLWithPath: out)
        let tmp = outURL.deletingLastPathComponent().appendingPathComponent(".part-" + outURL.lastPathComponent)
        try? FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? FileManager.default.removeItem(at: tmp)
        func item(_ id: AVMetadataIdentifier, _ v: NSCopying & NSObjectProtocol, _ type: String? = nil) -> AVMetadataItem {
            let m = AVMutableMetadataItem()
            m.identifier = id
            m.value = v
            m.extendedLanguageTag = "und"
            if let t = type { m.dataType = t }
            return m
        }
        var meta: [AVMetadataItem] = []
        let pairs: [(String, AVMetadataIdentifier)] = [("title", .commonIdentifierTitle), ("artist", .commonIdentifierArtist), ("album", .commonIdentifierAlbumName), ("lyrics", .iTunesMetadataLyrics)]
        for (k, id) in pairs {
            if let v = j[k] as? String, !v.isEmpty { meta.append(item(id, v as NSString)) }
        }
        if let c = j["cover"] as? String, let d = FileManager.default.contents(atPath: c) {
            let png = d.count > 4 && d[1] == 0x50 && d[2] == 0x4E && d[3] == 0x47
            meta.append(item(.commonIdentifierArtwork, d as NSData, png ? (kCMMetadataBaseDataType_PNG as String) : (kCMMetadataBaseDataType_JPEG as String)))
        }
        ex.outputURL = tmp
        ex.outputFileType = .m4a
        ex.metadata = meta
        ex.exportAsynchronously { [weak self] in
            DispatchQueue.main.async {
                guard let self = self else { return }
                guard ex.status == .completed else {
                    try? FileManager.default.removeItem(at: tmp)
                    self.expDone(false, ex.error?.localizedDescription ?? "바꾸지 못했어요"); return
                }
                try? FileManager.default.removeItem(at: outURL)
                do { try FileManager.default.moveItem(at: tmp, to: outURL); self.expDone(true, "") }
                catch { self.expDone(false, error.localizedDescription) }
            }
        }
    }
}
