import Foundation
import UIKit
import AVFoundation
import VisionKit

// ---------- 네트워크 ----------
enum Net {
    static let port = 37882 // MinePCRemote

    static func q(_ s: String) -> String { s.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? s }

    /// 집 안 네트워크 주소만 (안드로이드 앱과 같은 규칙)
    static func isLan(_ h: String) -> Bool {
        if h == "127.0.0.1" || h.hasPrefix("10.") || h.hasPrefix("192.168.") || h.hasPrefix("169.254.") { return true }
        if h.hasPrefix("172."), let n = Int(h.split(separator: ".").dropFirst().first ?? "") { return n >= 16 && n <= 31 }
        return h.hasSuffix(".local")
    }

    /// 이 폰의 Wi-Fi(또는 개인용 핫스팟) IPv4 주소
    static func myIPs() -> [String] {
        var out: [String] = []
        var ifa: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ifa) == 0, let first = ifa else { return out }
        defer { freeifaddrs(ifa) }
        for p in sequence(first: first, next: { $0.pointee.ifa_next }) {
            let i = p.pointee
            guard let sa = i.ifa_addr, sa.pointee.sa_family == UInt8(AF_INET), (Int32(i.ifa_flags) & IFF_UP) != 0 else { continue }
            let name = String(cString: i.ifa_name)
            guard name.hasPrefix("en") || name.hasPrefix("bridge") else { continue } // Wi-Fi·유선·핫스팟 (모바일 데이터 pdp_ip 제외)
            var host = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            if getnameinfo(sa, socklen_t(sa.pointee.sa_len), &host, socklen_t(host.count), nil, 0, NI_NUMERICHOST) == 0 {
                let ip = String(cString: host)
                if isLan(ip) && ip != "127.0.0.1" && !ip.hasPrefix("169.254.") && !out.contains(ip) { out.append(ip) }
            }
        }
        return out
    }

    private static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.waitsForConnectivity = false
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: c)
    }()

    /// PC 리모컨인지 물어봄: http://<host>:37882/near → {app, name, ver, paired, ips} (+ ip)
    static func near(_ host: String, tok: String?, timeout: TimeInterval = 1.5, done: @escaping ([String: Any]?) -> Void) {
        guard let u = URL(string: "http://\(host):\(port)/near" + (tok.map { "?rk=" + q($0) } ?? "")) else { return done(nil) }
        var r = URLRequest(url: u)
        r.timeoutInterval = timeout + 1.2
        session.dataTask(with: r) { d, resp, _ in
            guard (resp as? HTTPURLResponse)?.statusCode == 200, let d,
                  var o = (try? JSONSerialization.jsonObject(with: d)) as? [String: Any],
                  (o["app"] as? String ?? "").contains("PCRemote") else { return done(nil) }
            o["ip"] = host
            done(o)
        }.resume()
    }
}

// ---------- 저장된 PC (안드로이드 앱과 같은 모양: ip·name·tok·last) ----------
struct Pc: Codable { var ip: String; var name: String?; var tok: String?; var last: Double? }

final class PcStore {
    private let d = UserDefaults.standard
    private let lock = NSLock()

    func all() -> [Pc] {
        lock.lock(); defer { lock.unlock() }
        return (d.data(forKey: "pcs").flatMap { try? JSONDecoder().decode([Pc].self, from: $0) }) ?? []
    }

    private func save(_ a: [Pc]) { if let j = try? JSONEncoder().encode(a) { d.set(j, forKey: "pcs") } }

    private func edit(_ f: (inout [Pc]) -> Void) {
        var a = all()
        lock.lock(); f(&a); save(a); lock.unlock()
    }

    /// 첫 화면용: [{ip, name, last, paired}]
    func savedJSON() -> String {
        let a = all().map { p -> [String: Any] in ["ip": p.ip, "name": p.name ?? "", "last": p.last ?? 0, "paired": !(p.tok ?? "").isEmpty] }
        return (try? String(data: JSONSerialization.data(withJSONObject: a), encoding: .utf8)) ?? "[]"
    }

    func tok(_ ip: String) -> String? { all().first { $0.ip == ip }.flatMap { ($0.tok ?? "").isEmpty ? nil : $0.tok } }
    func name(_ ip: String) -> String? { all().first { $0.ip == ip }?.name }

    func setTok(_ ip: String, _ t: String?) {
        edit { a in
            if let i = a.firstIndex(where: { $0.ip == ip }) { a[i].tok = t } else if t != nil { a.append(Pc(ip: ip, name: nil, tok: t, last: Date().timeIntervalSince1970 * 1000)) }
        }
    }

    /// 같은 이름의 PC를 다른 주소로 이미 연결했으면 그 열쇠 (PC는 열쇠로 폰을 알아봄)
    func tokByName(_ ip: String, _ name: String?) -> String? {
        guard let name, !name.isEmpty else { return nil }
        return all().first { $0.ip != ip && $0.name?.lowercased() == name.lowercased() && !($0.tok ?? "").isEmpty }?.tok
    }

    func touch(_ ip: String, _ name: String?, keepTime: Bool = false) {
        edit { a in
            if let i = a.firstIndex(where: { $0.ip == ip }) {
                if !keepTime { a[i].last = Date().timeIntervalSince1970 * 1000 }
                if let name, !name.isEmpty { a[i].name = name }
            } else if !keepTime {
                a.append(Pc(ip: ip, name: name, tok: nil, last: Date().timeIntervalSince1970 * 1000))
            }
        }
    }

    func forget(_ ip: String) { edit { a in a.removeAll { $0.ip == ip } } }

    // 한 번이라도 본 PC 주소 (목록에서 지워도 남김 · 열쇠 없이 주소만)
    func hints() -> [String] { d.stringArray(forKey: "hints") ?? [] }

    func learn(_ o: [String: Any]) {
        var add: [String] = []
        if let ip = o["ip"] as? String, Net.isLan(ip), ip != "127.0.0.1" { add.append(ip) }
        for x in o["ips"] as? [String] ?? [] where Net.isLan(x) && x != "127.0.0.1" && !add.contains(x) { add.append(x) }
        guard !add.isEmpty else { return }
        lock.lock(); defer { lock.unlock() }
        var h = hints().filter { !add.contains($0) }
        h.insert(contentsOf: add, at: 0)
        d.set(Array(h.prefix(24)), forKey: "hints")
    }
}

// ---------- QR: PC 리모컨 연결 QR (http://<PC>:37882/pair?...) ----------
extension RemoteController: DataScannerViewControllerDelegate {
    func scanQr() {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                guard granted else { return self.toast("카메라를 쓸 수 없어요. 설정 › Mine 리모컨 › 카메라를 켜 주세요") }
                guard DataScannerViewController.isSupported, DataScannerViewController.isAvailable else { return self.toast("이 기기에서는 QR 찍기를 쓸 수 없어요") }
                let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], qualityLevel: .balanced, isHighlightingEnabled: true)
                vc.delegate = self
                guard let t = self.top else { return }
                t.present(vc, animated: true) { try? vc.startScanning() }
            }
        }
    }

    func dataScanner(_ s: DataScannerViewController, didAdd added: [RecognizedItem], allItems: [RecognizedItem]) {
        for it in added {
            if case .barcode(let b) = it, let v = b.payloadStringValue {
                s.stopScanning(); s.dismiss(animated: true)
                onQr(v)
                return
            }
        }
    }

    func onQr(_ raw: String) {
        let full = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let u = URL(string: full), u.scheme == "http", let host = u.host, Net.isLan(host) else { return toast("Mine-Media의 연결 QR이 아니에요.") }
        guard u.port == Net.port else {
            return toast(u.port == 37852 || u.port == 37862 ? "음악·TubeDeck 리모컨의 QR이에요. PC 리모컨(MinePCRemote)의 QR을 찍어 주세요." : "PC 리모컨(MinePCRemote)의 QR을 찍어 주세요.")
        }
        toast("연결하는 중…")
        Net.near(host, tok: nil) { o in
            DispatchQueue.main.async {
                guard o != nil else { return self.toast("QR의 주소(\(host))에 닿지 않아요. 폰과 PC가 같은 Wi-Fi에 있는지 확인해 주세요.") }
                self.pairing = host; self.pairingName = nil
                self.load(full)
            }
        }
    }
}
