import SwiftUI
import WebKit
import UIKit

// Mine 리모컨 for iOS · © octopusy (1차: Wi-Fi)
// 첫 화면(home.html, 안드로이드 앱과 같은 것)에서 같은 Wi-Fi의 PC(MinePCRemote :37882)를 찾고,
// 처음엔 PC의 /pair(6자리·QR) → PC가 /?rk=열쇠 로 보내면 열쇠를 저장하고 /app 으로. 다음부터 /app?rk=열쇠 로 바로.
@main
struct MineRemoteApp: App {
    var body: some Scene {
        WindowGroup {
            RemoteScreen()
                .background(Color.black.ignoresSafeArea())
                .preferredColorScheme(.dark)
        }
    }
}

struct RemoteScreen: UIViewRepresentable {
    func makeCoordinator() -> RemoteController { RemoteController() }
    func makeUIView(context: Context) -> WKWebView { context.coordinator.web }
    func updateUIView(_ uiView: WKWebView, context: Context) {}
}

final class RemoteController: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    let web: WKWebView
    let store = PcStore()
    var pairing: String?       // 지금 연결(짝 맺기) 중인 PC 주소
    var pairingName: String?
    var scanGen = 0

    static let homeURL = Bundle.main.url(forResource: "home", withExtension: "html", subdirectory: "Web")!

    // 안드로이드 앱의 MRAndroid 와 같은 모양 (블루투스 함수는 넣지 않음 → 첫 화면이 블루투스 칸을 숨김)
    private static let bridgeJS = """
    (function () {
      if (window.MRAndroid) return;
      window.MRiOS = true;
      const post = (m, a) => { try { webkit.messageHandlers.mr.postMessage({ m: m, a: a || [] }); } catch (e) { } };
      const st = () => (window.__mr = window.__mr || { saved: '[]', me: '', ver: '' });
      window.MRAndroid = {
        saved: () => st().saved,
        scan: () => post('scan'),
        probe: (ip) => post('probe', [String(ip || '')]),
        open: (ip, name) => post('open', [String(ip || ''), String(name || '')]),
        forget: (ip) => { try { st().saved = JSON.stringify(JSON.parse(st().saved).filter(p => p.ip !== ip)); } catch (e) { } post('forget', [String(ip || '')]); },
        qr: () => post('qr'),
        me: () => st().me,
        version: () => st().ver,
        home: () => post('home'),
      };
    })();
    """

    override init() {
        let cfg = WKWebViewConfiguration()
        cfg.allowsInlineMediaPlayback = true
        cfg.mediaTypesRequiringUserActionForPlayback = []
        cfg.websiteDataStore = .default()
        let ucc = WKUserContentController()
        cfg.userContentController = ucc
        web = WKWebView(frame: .zero, configuration: cfg)
        super.init()
        ucc.add(self, name: "mr")
        web.isOpaque = false
        web.backgroundColor = .black
        web.scrollView.backgroundColor = .black
        web.navigationDelegate = self
        web.uiDelegate = self
        if #available(iOS 16.4, *) { web.isInspectable = true }
        goHome(nil, auto: true)
        NotificationCenter.default.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main) { [weak self] _ in
            self?.web.evaluateJavaScript("window.mrResume && mrResume()", completionHandler: nil)
        }
    }

    // ---------- 첫 화면 ----------
    /// 첫 화면에 넘겨줄 값(저장된 PC·이 폰 주소·버전)을 문서보다 먼저 넣어 둠
    private func stateJS() -> String {
        let v = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? ""
        let o: [String: Any] = ["saved": store.savedJSON(), "me": Net.myIPs().first ?? "", "ver": v]
        let j = (try? String(data: JSONSerialization.data(withJSONObject: o), encoding: .utf8)) ?? "{}"
        return "window.__mr = \(j);"
    }

    private func refreshScripts() {
        let ucc = web.configuration.userContentController
        ucc.removeAllUserScripts()
        ucc.addUserScript(WKUserScript(source: stateJS(), injectionTime: .atDocumentStart, forMainFrameOnly: true))
        ucc.addUserScript(WKUserScript(source: Self.bridgeJS, injectionTime: .atDocumentStart, forMainFrameOnly: true))
    }

    func goHome(_ msg: String?, auto: Bool = false) {
        DispatchQueue.main.async {
            self.pairing = nil
            self.refreshScripts()
            var s = Self.homeURL.absoluteString
            if auto { s += "#auto=1" } else if let msg, let e = msg.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) { s += "#msg=" + e }
            self.web.loadFileURL(URL(string: s)!, allowingReadAccessTo: Self.homeURL.deletingLastPathComponent())
        }
    }

    /// 저장 목록이 바뀌면 첫 화면에 알림
    func pushSaved() {
        DispatchQueue.main.async {
            let q = (try? String(data: JSONSerialization.data(withJSONObject: [self.store.savedJSON()]), encoding: .utf8)) ?? "[\"[]\"]"
            self.web.evaluateJavaScript("if (window.__mr) { window.__mr.saved = \(q)[0]; window.mrSaved && mrSaved(); }", completionHandler: nil)
        }
    }

    func js(_ code: String) { DispatchQueue.main.async { self.web.evaluateJavaScript(code, completionHandler: nil) } }

    func toast(_ m: String) {
        let q = (try? String(data: JSONSerialization.data(withJSONObject: [m]), encoding: .utf8)) ?? "[\"\"]"
        js("window.toast ? toast(\(q)[0]) : alert(\(q)[0])")
    }

    // ---------- PC 열기 ----------
    static func base(_ host: String) -> String { "http://\(host):\(Net.port)" }

    func openPc(_ host: String, _ name: String?) {
        scanGen += 1 // 찾기 멈춤
        var tok = store.tok(host)
        if tok == nil, let t = store.tokByName(host, name) { tok = t; store.setTok(host, t) } // 같은 PC를 다른 주소로 연결했던 열쇠
        guard let tok else { return startPair(host, name) }
        store.touch(host, name)
        load("\(Self.base(host))/app?rk=\(Net.q(tok))")
    }

    func startPair(_ host: String, _ name: String?) {
        scanGen += 1
        pairing = host
        pairingName = name
        load("\(Self.base(host))/pair")
    }

    func load(_ s: String) { DispatchQueue.main.async { if let u = URL(string: s) { self.web.load(URLRequest(url: u)) } } }

    /// PC 주소의 열쇠(?rk=)를 챙김. 연결 직후(/?rk=)면 앱 화면(/app)으로 보냄 (그랬으면 true)
    private func capture(_ u: URL) -> Bool {
        guard let host = u.host, Net.isLan(host), u.port == Net.port,
              let rk = URLComponents(url: u, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "rk" })?.value, rk.count >= 20 else { return false }
        store.setTok(host, rk)
        let fresh = host == pairing && (u.path.isEmpty || u.path == "/")
        guard fresh else { return false }
        let name = pairingName
        pairing = nil; pairingName = nil
        store.touch(host, name)
        load("\(Self.base(host))/app?rk=\(Net.q(rk))")
        if name == nil {
            Net.near(host, tok: rk) { o in if let n = o?["name"] as? String { self.store.touch(host, n) } }
        }
        return true
    }

    // ---------- 웹뷰 ----------
    func webView(_ webView: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let u = a.request.url else { return decisionHandler(.allow) }
        if u.isFileURL || u.scheme == "about" { return decisionHandler(.allow) }
        if u.scheme == "http", let h = u.host, Net.isLan(h) {
            if a.targetFrame?.isMainFrame != false, capture(u) { return decisionHandler(.cancel) }
            return decisionHandler(.allow)
        }
        if a.targetFrame?.isMainFrame != false { UIApplication.shared.open(u) } // 유튜브 등 바깥 주소
        decisionHandler(.cancel)
    }

    func webView(_ webView: WKWebView, decidePolicyFor r: WKNavigationResponse, decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        // 열쇠가 더는 맞지 않음 (PC에서 이 폰을 지웠거나) → 다시 연결
        if r.isForMainFrame, let h = r.response as? HTTPURLResponse, h.statusCode == 401, let u = h.url, let host = u.host, Net.isLan(host) {
            store.setTok(host, nil)
            decisionHandler(.cancel)
            startPair(host, store.name(host))
            return
        }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let e = error as NSError
        if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" { return }
        let host = (e.userInfo[NSURLErrorFailingURLErrorKey] as? URL)?.host ?? ""
        goHome("PC(\(host))에 연결하지 못했어요. PC가 켜져 있고 MinePCRemote가 실행 중인지, 같은 Wi-Fi인지 확인해 주세요.")
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = a.request.url { if let h = u.host, Net.isLan(h) { webView.load(a.request) } else { UIApplication.shared.open(u) } }
        return nil
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { goHome(nil) }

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

    // ---------- 첫 화면 → 앱 ----------
    func userContentController(_ ucc: WKUserContentController, didReceive msg: WKScriptMessage) {
        guard let d = msg.body as? [String: Any], let m = d["m"] as? String else { return }
        let a = (d["a"] as? [Any] ?? []).map { "\($0)" }
        switch m {
        case "scan": scan()
        case "probe":
            guard let ip = a.first, Net.isLan(ip) else { return }
            Net.near(ip, tok: store.tok(ip)) { o in
                if let n = o?["name"] as? String { self.store.touch(ip, n, keepTime: true) }
                let j = o.flatMap { try? JSONSerialization.data(withJSONObject: $0) }.flatMap { String(data: $0, encoding: .utf8) } ?? "null"
                let q = (try? String(data: JSONSerialization.data(withJSONObject: [ip]), encoding: .utf8)) ?? "[\"\"]"
                self.js("window.mrProbe && mrProbe(\(q)[0], \(j))")
            }
        case "open":
            guard let ip = a.first else { return }
            let h = ip.trimmingCharacters(in: .whitespaces)
            guard Net.isLan(h) else { return toast("집 안 네트워크의 주소만 쓸 수 있어요 (예: 192.168.0.10)") }
            openPc(h, a.count > 1 && !a[1].isEmpty ? a[1] : nil)
        case "forget":
            if let ip = a.first { store.forget(ip) }
        case "qr": scanQr()
        case "home": goHome(nil)
        default: break
        }
    }

    // ---------- 같은 Wi-Fi에서 PC 찾기 ----------
    func scan() {
        scanGen += 1
        let gen = scanGen
        var sure = Set(store.all().map { $0.ip }.filter(Net.isLan))
        store.hints().forEach { sure.insert($0) }
        var hosts = Array(sure)
        for me in Net.myIPs() {
            let p = me.split(separator: ".")
            guard p.count == 4 else { continue }
            for i in 1...254 { let h = "\(p[0]).\(p[1]).\(p[2]).\(i)"; if h != me && !sure.contains(h) { hosts.append(h) } }
        }
        if Net.myIPs().isEmpty { js("window.mrNoWifi && mrNoWifi()") }
        let q = DispatchQueue(label: "scan", attributes: .concurrent)
        let sem = DispatchSemaphore(value: 40), g = DispatchGroup()
        for h in hosts {
            g.enter()
            q.async {
                sem.wait()
                defer { sem.signal(); g.leave() }
                guard gen == self.scanGen else { return }
                let s = DispatchSemaphore(value: 0)
                var r: [String: Any]?
                Net.near(h, tok: nil, timeout: sure.contains(h) ? 1.5 : 0.6) { r = $0; s.signal() }
                s.wait()
                guard let r, gen == self.scanGen else { return }
                self.store.learn(r)
                if let j = try? JSONSerialization.data(withJSONObject: r), let t = String(data: j, encoding: .utf8) { self.js("window.mrFound && mrFound(\(t))") }
            }
        }
        g.notify(queue: .main) { if gen == self.scanGen { self.js("window.mrScanDone && mrScanDone()") } }
    }
}
