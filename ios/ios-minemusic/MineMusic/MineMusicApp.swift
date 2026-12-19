import SwiftUI
import AVFoundation

// MineMusic for iOS · © octopusy
// 음악 엔진(PC·안드로이드판과 같은 Go 코드, libminemusic.a)을 앱 안에서 돌리고, 그 화면(127.0.0.1)을 WKWebView 로 보여 줌.
/// 앱 전체보기 (일반 재생·멀티뷰): 가로로 돌리고 상태 표시줄·홈 막대를 숨김
final class FullState: ObservableObject {
    static let shared = FullState()
    @Published var full = false
}

final class AppDelegate: NSObject, UIApplicationDelegate {
    static var mask: UIInterfaceOrientationMask = .allButUpsideDown
    func application(_ application: UIApplication, supportedInterfaceOrientationsFor window: UIWindow?) -> UIInterfaceOrientationMask { AppDelegate.mask }
}

@main
struct MineMusicApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @StateObject private var fs = FullState.shared

    init() {
        // 무음 스위치를 켜도 소리가 나고, 다른 앱으로 가도 소리가 이어지게 (Info.plist 의 UIBackgroundModes: audio)
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .default)
        try? AVAudioSession.sharedInstance().setActive(true)
        Engine.start()
    }

    var body: some Scene {
        WindowGroup {
            WebScreen()
                .onOpenURL { AddInbox.take($0) }   // TubeDeck 앱의 'MineMusic으로 듣기' (minemusic://add?d=...)
                .ignoresSafeArea(edges: fs.full ? .all : [])
                .background(Color.black.ignoresSafeArea())
                .statusBarHidden(fs.full)
                .persistentSystemOverlays(fs.full ? .hidden : .automatic)
                .preferredColorScheme(.dark)
        }
    }
}

/// TubeDeck 앱에서 넘어온 영상 (base64url JSON). 화면(엔진 페이지)이 뜬 뒤 mmAddFromTube 로 넘김
enum AddInbox {
    static var pending: String?
    static let note = Notification.Name("mmAdd")
    static func take(_ u: URL) {
        guard u.scheme == "minemusic", u.host == "add",
              let d = URLComponents(url: u, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "d" })?.value,
              d.range(of: "^[A-Za-z0-9_-]+$", options: .regularExpression) != nil else { return }
        pending = d
        NotificationCenter.default.post(name: note, object: nil)
    }
}

enum Engine {
    static var base: URL { URL(string: "http://127.0.0.1:\(Int(MineMusicPort()))/")! }

    static func start() {
        let fm = FileManager.default
        let dir = fm.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("MineMusic", isDirectory: true)
        let docs = fm.urls(for: .documentDirectory, in: .userDomainMask)[0] // '내 음악': 파일 앱 › 나의 iPhone › MineMusic
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
        dir.path.withCString { d in docs.path.withCString { s in MineMusicStart(UnsafeMutablePointer(mutating: d), UnsafeMutablePointer(mutating: s)) } }
    }

    /// 오래 잠든 뒤 깨어나면 시스템이 엔진의 소켓을 회수해 응답이 없을 수 있음 → 확인하고 다시 열기. 다시 열었으면 healed(true)
    static func heal(_ healed: @escaping (Bool) -> Void = { _ in }) {
        var req = URLRequest(url: base, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 1.5)
        req.httpMethod = "HEAD"
        URLSession.shared.dataTask(with: req) { _, resp, _ in
            if resp is HTTPURLResponse { return DispatchQueue.main.async { healed(false) } }
            DispatchQueue.main.async {
                MineMusicRelisten()
                waitReady { ok in healed(ok) }
            }
        }.resume()
    }

    /// 엔진이 화면을 줄 수 있을 때까지 기다림 (최대 약 20초)
    static func waitReady(tries: Int = 80, _ done: @escaping (Bool) -> Void) {
        var req = URLRequest(url: base, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 1)
        req.httpMethod = "HEAD"
        URLSession.shared.dataTask(with: req) { _, resp, _ in
            if let h = resp as? HTTPURLResponse, h.statusCode < 500 {
                DispatchQueue.main.async { done(true) }
            } else if tries <= 0 {
                DispatchQueue.main.async { done(false) }
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { waitReady(tries: tries - 1, done) }
            }
        }.resume()
    }
}
