import Foundation
import WebKit

/// TubeDeck 에 로그인돼 있고 '로그인 정보 함께 보내기'(기본 켬)가 켜져 있으면 앱 화면의 유튜브(브라우저 모드 공식 플레이어·퍼가기 막힌 영상의 유튜브 화면)도
/// 같은 계정으로 (12-25 사용자, 안드로이드 LoginSync.java 와 같은 일). 엔진 /api/applogin 은 엔진이 켤 때 만든 열쇠(TubeDeckAppKey)를 아는 이 앱만 받음.
/// 로그아웃·계정 바꾸기·설정 끄기도 따라감 (20초마다 비교만).
enum LoginSync {
    private static var sig: String?
    private static var timer: Timer?
    private static let setKey = "tdLoginSet"
    private static let key: String = {
        guard let p = TubeDeckAppKey() else { return "" }
        defer { free(p) }
        return String(cString: p)
    }()

    static func start() {
        guard timer == nil else { return }
        check()
        timer = Timer.scheduledTimer(withTimeInterval: 20, repeats: true) { _ in check() }
    }

    private static func check() {
        guard !key.isEmpty else { return }
        var req = URLRequest(url: Engine.base.appendingPathComponent("api/applogin"), cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 5)
        req.setValue(key, forHTTPHeaderField: "X-TD-App")
        URLSession.shared.dataTask(with: req) { data, resp, _ in
            guard let http = resp as? HTTPURLResponse, http.statusCode == 200, let data = data,
                  let o = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return }
            let s = o["sig"] as? String ?? ""
            let list = o["cookies"] as? [[String: Any]] ?? []
            DispatchQueue.main.async { apply(s, list) }
        }.resume()
    }

    private static func apply(_ s: String, _ list: [[String: Any]]) {
        if s == sig { return }
        sig = s
        let store = WKWebsiteDataStore.default().httpCookieStore
        let old = Set(UserDefaults.standard.stringArray(forKey: setKey) ?? [])
        store.getAllCookies { all in
            // 예전에 넣은 것 지우기 (로그아웃·계정 바꾸기·앱이 꺼져 있는 동안 로그아웃했을 수 있음)
            let g = DispatchGroup()
            for c in all where old.contains(c.name + "\t" + c.domain) {
                g.enter()
                store.delete(c) { g.leave() }
            }
            g.notify(queue: .main) {
                var now: [String] = []
                for k in list {
                    guard let name = k["name"] as? String, let domain = k["domain"] as? String, !name.isEmpty, !domain.isEmpty else { continue }
                    var p: [HTTPCookiePropertyKey: Any] = [.name: name, .value: k["value"] as? String ?? "", .domain: domain, .path: k["path"] as? String ?? "/"]
                    if let e = k["expires"] as? Double, e > 0 { p[.expires] = Date(timeIntervalSince1970: e) }
                    if k["secure"] as? Bool == true { p[.secure] = "TRUE" }
                    if k["httpOnly"] as? Bool == true { p[HTTPCookiePropertyKey("HttpOnly")] = "TRUE" }
                    if let c = HTTPCookie(properties: p) {
                        store.setCookie(c)
                        now.append(c.name + "\t" + c.domain)
                    }
                }
                UserDefaults.standard.set(now, forKey: setKey)
            }
        }
    }
}
