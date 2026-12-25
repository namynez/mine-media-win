import Foundation
import JavaScriptCore
import WebKit

// 광고 차단 규칙 자동 업데이트 (12-25 사용자: "프로그램을 수정하지 않고도 지속적으로 광고 차단 업데이트가 적용되도록")
// 하루에 한 번 공개 저장소에서 받아 유튜브 화면용으로 바꿈:
//   · AdGuard 차단 목록 (github.com/AdguardTeam/AdguardFilters, 관리자들이 매일 고침)
//   · AdGuard 스크립트 모음 (@adguard/scriptlets 의 scriptlets.corelibs.json, 목록의 스크립트 규칙을 실행하는 코드)
// 바꾸기는 앱 안의 작은 변환기(AdBlockConvert.js)가: 유튜브 규칙만, 봇 확인 관련·그대로 실행하는 JS 규칙은 뺌.
// 받지 못하거나 바꾸지 못하면 전에 받은 것, 그것도 없으면 앱 안 규칙(AdBlock.scriptlet·rules)만.
// 새 규칙은 다음에 열리는 유튜브 화면부터 (공식 플레이어는 다음 영상부터).
enum AdBlockUpdate {
    static let sources = [
        "https://raw.githubusercontent.com/AdguardTeam/AdguardFilters/master/BaseFilter/sections/specific.txt",
        "https://raw.githubusercontent.com/AdguardTeam/AdguardFilters/master/BaseFilter/sections/general_extensions.txt",
    ]
    static let scriptletSources = [
        "https://cdn.jsdelivr.net/npm/@adguard/scriptlets@latest/dist/scriptlets.corelibs.json",
        "https://unpkg.com/@adguard/scriptlets@latest/dist/scriptlets.corelibs.json",
    ]
    static let marker = "// tdab-remote\n"
    static let ruleID = "td-adblock-remote"

    private static var dir: URL {
        let d = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("tdab", isDirectory: true)
        try? FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
        return d
    }
    private static var scriptURL: URL { dir.appendingPathComponent("script.js") }

    /// 받아 둔 스크립트 (없으면 nil)
    static var cachedScript: String? {
        guard let s = try? String(contentsOf: scriptURL, encoding: .utf8), !s.isEmpty else { return nil }
        return s
    }

    // 지금 유튜브 화면을 가진 곳들 (새 규칙을 바로 붙이려고)
    private final class Weak { weak var ucc: WKUserContentController?; init(_ u: WKUserContentController) { ucc = u } }
    private static var targets: [Weak] = []

    /// 받아 둔 스크립트·차단 규칙을 붙임 (AdBlock.install 이 부름)
    static func attach(_ ucc: WKUserContentController) {
        targets.removeAll { $0.ucc == nil }
        targets.append(Weak(ucc))
        if let s = cachedScript { ucc.addUserScript(WKUserScript(source: marker + s, injectionTime: .atDocumentStart, forMainFrameOnly: false)) }
        WKContentRuleListStore.default().lookUpContentRuleList(forIdentifier: ruleID) { l, _ in
            if let l { DispatchQueue.main.async { ucc.add(l) } }
        }
    }

    /// 앱이 켜질 때: 마지막으로 받은 지 하루가 지났으면 받아 옴 (실패하면 다음에 다시)
    static func refreshIfNeeded(force: Bool = false) {
        let last = UserDefaults.standard.double(forKey: "tdab.lastOK")
        if !force && Date().timeIntervalSince1970 - last < 20 * 3600 { return }
        DispatchQueue.global(qos: .utility).async { refresh() }
    }

    // 받기: 바뀐 게 없으면(ETag) 받아 둔 파일을 씀 → 매일 확인해도 거의 받지 않음
    private static func fetch(_ urls: [String], name: String) -> String? {
        for u in urls {
            guard let url = URL(string: u) else { continue }
            var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 30)
            let key = "tdab.etag." + u
            let stable = dir.appendingPathComponent(name)
            if let e = UserDefaults.standard.string(forKey: key), FileManager.default.fileExists(atPath: stable.path) { req.setValue(e, forHTTPHeaderField: "If-None-Match") }
            let sem = DispatchSemaphore(value: 0)
            var text: String?
            URLSession.shared.dataTask(with: req) { d, r, _ in
                defer { sem.signal() }
                guard let h = r as? HTTPURLResponse else { return }
                if h.statusCode == 304 { text = try? String(contentsOf: stable, encoding: .utf8); return } // 바뀐 것 없음 → 받아 둔 것
                guard h.statusCode == 200, let d, let s = String(data: d, encoding: .utf8), !s.isEmpty else { return }
                try? d.write(to: stable)
                if let e = h.value(forHTTPHeaderField: "ETag") { UserDefaults.standard.set(e, forKey: key) }
                text = s
            }.resume()
            sem.wait()
            if let text { return text }
        }
        return nil
    }

    private static func refresh() {
        var lists: [String] = []
        for (i, u) in sources.enumerated() { if let t = fetch([u], name: "list\(i).txt") { lists.append(t) } }
        guard !lists.isEmpty, let corelibs = fetch(scriptletSources, name: "scriptlets.json") else { log("광고 차단 규칙 업데이트: 받지 못함 (다음에 다시)"); return }
        guard let ctx = JSContext() else { return }
        var jsErr: String?
        ctx.exceptionHandler = { _, e in jsErr = e?.toString() }
        ctx.evaluateScript(AdBlockConvert.js)
        let out = ctx.objectForKeyedSubscript("tdabConvert")?.call(withArguments: [lists, corelibs])
        guard jsErr == nil, let script = out?.objectForKeyedSubscript("script")?.toString(), script.count > 100,
              let rules = out?.objectForKeyedSubscript("rules")?.toString() else {
            log("광고 차단 규칙 업데이트: 바꾸기 실패 \(jsErr ?? "")"); return
        }
        let stats = out?.objectForKeyedSubscript("stats")?.toDictionary() ?? [:]
        let ver = out?.objectForKeyedSubscript("version")?.toString() ?? "?"
        try? script.write(to: scriptURL, atomically: true, encoding: .utf8)
        UserDefaults.standard.set(Date().timeIntervalSince1970, forKey: "tdab.lastOK")
        let summary = "스크립트 \(stats["scriptlet"] ?? 0) · 숨김 \(stats["css"] ?? 0) · 주소 \(stats["net"] ?? 0) · 봇 확인 관련 뺌 \(stats["blockedTopic"] ?? 0) (AdGuard 목록, 스크립트 모음 \(ver))"
        let json = rules.isEmpty ? "[]" : rules
        DispatchQueue.main.async {
            WKContentRuleListStore.default().compileContentRuleList(forIdentifier: ruleID, encodedContentRuleList: json) { l, err in
                DispatchQueue.main.async {
                    if let err, json != "[]" { log("광고 차단 주소 규칙을 못 써서 스크립트만 씀: \(err.localizedDescription)") }
                    apply(script: script, rules: l)
                    log("광고 차단 규칙 업데이트: " + summary)
                }
            }
        }
    }

    // 지금 열린 화면들에 새 규칙 (예전 받은 스크립트는 빼고 새것으로)
    private static func apply(script: String, rules: WKContentRuleList?) {
        targets.removeAll { $0.ucc == nil }
        for t in targets {
            guard let u = t.ucc else { continue }
            let keep = u.userScripts.filter { !$0.source.hasPrefix(marker) }
            u.removeAllUserScripts()
            keep.forEach { u.addUserScript($0) }
            u.addUserScript(WKUserScript(source: marker + script, injectionTime: .atDocumentStart, forMainFrameOnly: false))
            if let rules { u.remove(rules); u.add(rules) }
        }
    }

    private static func log(_ s: String) {
        NSLog("TubeDeck %@", s)
        var req = URLRequest(url: Engine.base.appendingPathComponent("api/log"))
        req.httpMethod = "POST"
        req.httpBody = s.data(using: .utf8)
        URLSession.shared.dataTask(with: req).resume()
    }
}
