import Foundation
import WebKit

/// TubeDeck 로그인과 앱 화면의 유튜브(브라우저 모드 공식 플레이어·퍼가기 막힌 영상의 유튜브 화면) 로그인을 맞춤 (12-25 사용자, 안드로이드 LoginSync.java 와 같은 일).
/// 20초마다 화면의 유튜브 쿠키를 엔진 /api/applogin 에 보내고, 엔진(appLoginSync)이 정함:
///  같은 계정이면 화면에서 바뀐 값을 TubeDeck 으로 · TubeDeck 이 로그인 안 됐는데 화면에서 스스로 로그인했으면 그것을 TubeDeck 로그인으로 · 그 밖은 TubeDeck 것을 화면으로.
/// /api/applogin 은 엔진이 켤 때 만든 열쇠(TubeDeckAppKey)를 아는 이 앱만 받음.
enum LoginSync {
    private static var timer: Timer?
    private static var busy = false
    private static let appliedKey = "tdLoginApplied"
    private static let key: String = {
        guard let p = TubeDeckAppKey() else { return "" }
        defer { free(p) }
        return String(cString: p)
    }()

    static func start() {
        guard timer == nil else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { check() }
        timer = Timer.scheduledTimer(withTimeInterval: 20, repeats: true) { _ in check() }
    }

    private static func isYT(_ d: String) -> Bool {
        let h = d.hasPrefix(".") ? String(d.dropFirst()) : d
        return h == "youtube.com" || h.hasSuffix(".youtube.com")
    }

    private static func check() {
        guard !key.isEmpty, !busy else { return }
        busy = true
        let store = WKWebsiteDataStore.default().httpCookieStore
        store.getAllCookies { all in
            let mine = all.filter { isYT($0.domain) }
            let win: [[String: Any]] = mine.map { c in
                var o: [String: Any] = ["name": c.name, "value": c.value, "domain": c.domain, "path": c.path, "secure": c.isSecure, "httpOnly": c.isHTTPOnly]
                if let e = c.expiresDate { o["expires"] = e.timeIntervalSince1970 }
                return o
            }
            let applied = UserDefaults.standard.string(forKey: appliedKey) ?? ""
            var req = URLRequest(url: Engine.base.appendingPathComponent("api/applogin"), cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 5)
            req.httpMethod = "POST"
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.setValue(key, forHTTPHeaderField: "X-TD-App")
            req.httpBody = try? JSONSerialization.data(withJSONObject: ["applied": applied, "cookies": win])
            URLSession.shared.dataTask(with: req) { data, resp, _ in
                guard let http = resp as? HTTPURLResponse, http.statusCode == 200, let data = data,
                      let o = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                    DispatchQueue.main.async { busy = false }
                    return
                }
                let s = o["sig"] as? String ?? ""
                let apply = o["apply"] as? Bool ?? false
                let list = o["cookies"] as? [[String: Any]] ?? []
                DispatchQueue.main.async {
                    if !apply {
                        UserDefaults.standard.set(s, forKey: appliedKey)
                        busy = false
                        return
                    }
                    put(store, old: mine, list: list) {
                        UserDefaults.standard.set(s, forKey: appliedKey)
                        busy = false
                    }
                }
            }.resume()
        }
    }

    // 화면의 지금 유튜브 로그인을 지우고 TubeDeck 것을 넣음 (로그아웃이면 지우기만)
    private static func put(_ store: WKHTTPCookieStore, old: [HTTPCookie], list: [[String: Any]], done: @escaping () -> Void) {
        let g = DispatchGroup()
        for c in old {
            g.enter()
            store.delete(c) { g.leave() }
        }
        g.notify(queue: .main) {
            let g2 = DispatchGroup()
            for k in list {
                guard let name = k["name"] as? String, let domain = k["domain"] as? String, !name.isEmpty, !domain.isEmpty else { continue }
                var p: [HTTPCookiePropertyKey: Any] = [.name: name, .value: k["value"] as? String ?? "", .domain: domain, .path: k["path"] as? String ?? "/"]
                if let e = k["expires"] as? Double, e > 0 { p[.expires] = Date(timeIntervalSince1970: e) }
                if k["secure"] as? Bool == true { p[.secure] = "TRUE" }
                if k["httpOnly"] as? Bool == true { p[HTTPCookiePropertyKey("HttpOnly")] = "TRUE" }
                if let c = HTTPCookie(properties: p) {
                    g2.enter()
                    store.setCookie(c) { g2.leave() }
                }
            }
            g2.notify(queue: .main, execute: done)
        }
    }
}
