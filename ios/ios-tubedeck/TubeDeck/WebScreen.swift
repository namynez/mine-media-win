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
    private var navObs: [NSKeyValueObservation] = []

    // 안드로이드 앱의 TDAndroid 와 같은 모양. 아이폰에서 아직 없는 기능(방송사 로그인·음성 검색·QR)은 넣지 않음 → 화면이 알아서 안내
    private static let bridgeJS = """
    (function () {
      if (window.TDAndroid) return;
      window.TDiOS = true; window.TDAppVer = '\(Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "")'; // 웹 화면: 아이폰 전용 처리 (자체 재생기, 터치 버튼 줄 등)
      document.documentElement.classList.add('tdios');
      const post = (m, a) => { try { webkit.messageHandlers.td.postMessage({ m: m, a: a || [] }); } catch (e) { } };
      const curVideo = () => {
        const vs = [...document.querySelectorAll('video')];
        return vs.find(v => !v.paused && !v.ended) || vs.find(v => v.videoWidth) || null;
      };
      window.TDAndroid = {
        playing: (on, t) => post('playing', [!!on, String(t || '')]),
        copy: (t) => post('copy', [String(t || '')]),
        netType: () => window.__tdNet || 'wifi',
        nav: () => window.__tdNav || '',
        media: () => { },          // 잠금 화면 정보는 웹의 미디어 세션(navigator.mediaSession)이 함
        share: (t, u) => post('share', [String(t || ''), String(u || '')]),
        tvLogout: () => { },
        videoSize: () => { },
        setAutoPip: () => { },
        pip: () => {               // 아이폰 작은 창(PIP)
          const v = curVideo();
          if (!v || !v.webkitSupportsPresentationMode || !v.webkitSupportsPresentationMode('picture-in-picture')) throw new Error('no pip');
          v.webkitSetPresentationMode(v.webkitPresentationMode === 'picture-in-picture' ? 'inline' : 'picture-in-picture');
        },
        openUrl: (u) => post('open', [String(u || '')]),
        scanQr: () => post('scanQr'),   // PC 로그인 가져오기 QR
        saveImage: (b64, name) => { post('saveImage', [String(b64 || ''), String(name || '')]); return 'ok:photos'; },
        quit: () => { },
      };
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
        ucc.addUserScript(WKUserScript(source: WebController.bridgeJS, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        cfg.userContentController = ucc
        web = TDWebView(frame: .zero, configuration: cfg)
        super.init()
        // 화면 이동(#/...)은 페이지 로드가 아니라서, 앞뒤 기록이 바뀔 때마다 위쪽 ← → 를 바로 갱신
        navObs = [web.observe(\.canGoBack) { [weak self] _, _ in self?.updateNav() },
                  web.observe(\.canGoForward) { [weak self] _, _ in self?.updateNav() },
                  web.observe(\.url) { [weak self] _, _ in self?.updateNav() }]
        ucc.add(self, name: "td")
        web.isOpaque = false
        web.backgroundColor = .black
        web.scrollView.backgroundColor = .black
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.allowsBackForwardNavigationGestures = false // 웹 화면이 직접 좌우 밀기로 앞뒤 이동 (두 번 가지 않게)
        web.navigationDelegate = self
        NotificationCenter.default.addObserver(self, selector: #selector(appFront), name: UIApplication.willEnterForegroundNotification, object: nil)
        web.uiDelegate = self
        if #available(iOS 16.4, *) { web.isInspectable = true } // 맥 없이도 문제 볼 때를 위해 (사파리 웹 속성)
        web.loadHTMLString(Self.waitHTML("TubeDeck 준비 중…"), baseURL: nil)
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

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { updateNav() }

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
        let a = UIAlertController(title: "기록 보내기", message: "문제 확인용으로 TubeDeck 기록을 파일로 보낼까요?\n(영상 주소·오류 내용이 들어 있어요. 로그인 정보는 없어요)", preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "취소", style: .cancel))
        a.addAction(UIAlertAction(title: "보내기", style: .default) { [weak self] _ in self?.shareLog() })
        t.present(a, animated: true)
    }

    private func shareLog() {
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
            let head = "TubeDeck iOS \(v) · \(UIDevice.current.model) iOS \(UIDevice.current.systemVersion) · \(Date())\n"
            let text = head + "\n== 최근 기록 ==\n" + parts[0] + "\n\n== 기록 파일 ==\n" + parts[1] + "\n\n== 멈춤 기록 ==\n" + parts[2]
            let f = FileManager.default.temporaryDirectory.appendingPathComponent("TubeDeck-log.txt")
            try? text.write(to: f, atomically: true, encoding: .utf8)
            let vc = UIActivityViewController(activityItems: [f], applicationActivities: nil)
            vc.popoverPresentationController?.sourceView = self.web
            vc.popoverPresentationController?.sourceRect = CGRect(x: self.web.bounds.midX, y: self.web.bounds.midY, width: 1, height: 1)
            t.present(vc, animated: true)
        }
    }

    // window.TDAndroid → 앱
    func userContentController(_ ucc: WKUserContentController, didReceive msg: WKScriptMessage) {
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
        case "gapStop": // 구간 분석 멈춤
            if let k = (a.first as? NSNumber)?.intValue { gapStopLock.lock(); gapStopSet.insert(k); gapStopLock.unlock() }
        case "gapLevels": // 구간 분석: 엔진이 받아 둔 소리(m4a)의 0.1초마다 크기 → __gapPart / __gapDone
            if let p = a.first as? String, let k = a.count > 1 ? (a[1] as? NSNumber)?.intValue : nil { gapLevels(path: p, k: k, ft: a.count > 2 ? (a[2] as? String ?? "") : "") }
        case "mm": // 'MineMusic으로 듣기': minemusic://add?d=... 로 MineMusic 앱을 띄움 (앱이 없으면 알림)
            if let s = a.first as? String, let u = URL(string: s) {
                UIApplication.shared.open(u, options: [:]) { [weak self] ok in
                    if !ok { self?.web.evaluateJavaScript("window.toast&&toast('MineMusic 앱이 없어요. 먼저 MineMusic 을 설치해 주세요',{err:true,ms:4500})", completionHandler: nil) }
                }
            }
        case "share":
            let title = a.first as? String ?? "", url = a.count > 1 ? a[1] as? String ?? "" : ""
            var items: [Any] = []
            if let u = URL(string: url) { items.append(u) } else if !title.isEmpty { items.append(title) }
            guard !items.isEmpty, let t = top else { return }
            let vc = UIActivityViewController(activityItems: items, applicationActivities: nil)
            vc.popoverPresentationController?.sourceView = web // 아이패드
            vc.popoverPresentationController?.sourceRect = CGRect(x: web.bounds.midX, y: web.bounds.midY, width: 1, height: 1)
            t.present(vc, animated: true)
        case "saveImage":
            if let b = a.first as? String, let data = Data(base64Encoded: b), let img = UIImage(data: data) {
                UIImageWriteToSavedPhotosAlbum(img, nil, nil, nil) // 사진 앱에 저장 (처음 한 번 허락)
            }
        default: break
        }
    }
}

let gapStopLock = NSLock()
var gapStopSet = Set<Int>()   // 구간 분석 멈춤 (gapStop)

// 구간 분석 재료 (MineMusic 아이폰 NativeAudio.swift gapFile 과 같은 방식 — 고치면 양쪽 같이)
extension WebController {
    func gapLevels(path: String, k: Int, ft: String = "") {
        let send: (String) -> Void = { [weak self] js in DispatchQueue.main.async { self?.web.evaluateJavaScript(js, completionHandler: nil) } }
        DispatchQueue.global(qos: .utility).async {
            guard let file = try? AVAudioFile(forReading: URL(fileURLWithPath: path)) else {
                return send("window.__gapDone&&window.__gapDone(\(k),null,'열지 못함')")
            }
            let fmt = file.processingFormat, ch = Int(fmt.channelCount)
            let win = AVAudioFrameCount(max(1, fmt.sampleRate / 10))
            guard let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: win * 20) else {
                return send("window.__gapDone&&window.__gapDone(\(k),null,'메모리')")
            }
            var out = ""
            out.reserveCapacity(1 << 16)
            var sum = 0.0, cnt = 0
            var sent = 0, inOut = 0 // 넘긴 칸 수, out 에 든 칸 수 (5분 = 3000칸마다 먼저 넘김)
            let mf: MusicFeat? = ft.isEmpty ? nil : MusicFeat(srcRate: fmt.sampleRate) // 음악 특징 (v4)
            while file.framePosition < file.length {
                gapStopLock.lock(); let stop = gapStopSet.contains(k); gapStopLock.unlock()
                if stop { return send("window.__gapDone&&window.__gapDone(\(k),null,'멈춤')") }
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
                            send("window.__gapPart&&window.__gapPart(\(k),\(sent),'\(out)')")
                            sent += inOut; inOut = 0; out = ""
                        }
                    }
                }
            }
            mf?.save(ft)
            send(out.isEmpty && sent == 0 ? "window.__gapDone&&window.__gapDone(\(k),null,'소리 없음')" : "window.__gapDone&&window.__gapDone(\(k),'\(out)','')")
        }
    }
}
