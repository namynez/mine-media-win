import Foundation
import UIKit
import MediaPlayer
import CoreImage

// 잠금 화면 앨범 그림에 정보 얹기 (부속 앱 없이).
// 원래 앨범 그림 아래쪽에 반투명 유리 띠를 그려 넣음: 목록·순서, 곡 음량 모양(들은 부분은 진하게), 이전·다음 곡.
// 화면(웹)이 곡이 바뀔 때·상태가 바뀔 때 'live' 로 알려 줌. 아이폰이 작은 크기를 달라고 하면 원래 그림을 줌.
final class LiveCard {
    static let shared = LiveCard()
    var onChange: (() -> Void)?
    private var info: [String: Any] = [:]
    private var wave: [UInt8] = []
    private var base: UIImage?
    private var prevImg: UIImage?, nextImg: UIImage?
    private var imgCache: [String: UIImage] = [:]
    private var ver = 0
    private var cachedKey = ""
    private var cachedArt: MPMediaItemArtwork?
    private var lastRender = Date.distantPast
    private var seq = 0
    private let session = URLSession(configuration: .ephemeral)
    private let ci = CIContext(options: [.useSoftwareRenderer: false])

    func update(_ d: [String: Any]) {
        if d["off"] as? Bool == true { info = [:]; ver += 1; onChange?(); return }
        info = d
        seq += 1
        let my = seq
        let prev = d["prev"] as? [String: Any] ?? [:], next = d["next"] as? [String: Any] ?? [:]
        image(prev["img"] as? String ?? "") { p in
            self.image(next["img"] as? String ?? "") { n in
                guard my == self.seq else { return }
                self.prevImg = p; self.nextImg = n
                self.ver += 1
                self.onChange?()
            }
        }
    }

    func setWave(_ w: [UInt8]) { wave = w; ver += 1; onChange?() }
    func setBase(_ img: UIImage?) { base = img; ver += 1 }

    private func image(_ path: String, _ done: @escaping (UIImage?) -> Void) {
        if path.isEmpty { return done(nil) }
        if let i = imgCache[path] { return done(i) }
        let full = path.hasPrefix("/") ? Engine.base.absoluteString.trimmingCharacters(in: CharacterSet(charactersIn: "/")) + path : path
        guard let u = URL(string: full) else { return done(nil) }
        session.dataTask(with: u) { [weak self] data, _, _ in
            let img = data.flatMap { UIImage(data: $0) }
            DispatchQueue.main.async {
                if let img { if (self?.imgCache.count ?? 0) > 40 { self?.imgCache.removeAll() }; self?.imgCache[path] = img }
                done(img)
            }
        }.resume()
    }

    // 잠금 화면에 넘길 그림. 들은 부분이 한 칸 늘 때만, 그것도 10초에 한 번까지만 다시 그림 (깜빡임 줄이기)
    func artwork(progress p: Double) -> MPMediaItemArtwork? {
        if info["radio"] as? Bool == true { // 라디오: 방송사 카드
            let key = "\(ver)-radio"
            if key == cachedKey, let a = cachedArt { return a }
            let img = radioCard()
            cachedArt = MPMediaItemArtwork(boundsSize: img.size) { _ in img }
            cachedKey = key; lastRender = Date()
            return cachedArt
        }
        if base == nil && info.isEmpty { return nil }
        let bars = info.isEmpty ? -1 : Int(max(0, min(1, p)) * 40)
        let key = "\(ver)-\(bars)"
        if key == cachedKey, let a = cachedArt { return a }
        if cachedKey.hasPrefix("\(ver)-"), Date().timeIntervalSince(lastRender) < 10, let a = cachedArt { return a }
        let base = self.base ?? noteArt() // 앨범 그림이 없는 곡: 색 바탕 + 음표
        let img = info.isEmpty ? base : compose(base, p)
        cachedArt = MPMediaItemArtwork(boundsSize: img.size) { sz in sz.width < 220 ? base : img }
        cachedKey = key; lastRender = Date()
        return cachedArt
    }

    private func color(_ hex: String?, _ def: UInt32) -> UIColor {
        var h = (hex ?? "").trimmingCharacters(in: .whitespaces)
        if h.hasPrefix("#") { h.removeFirst() }
        var v: UInt64 = UInt64(def)
        if h.count == 6 { Scanner(string: h).scanHexInt64(&v) }
        return UIColor(red: CGFloat((v >> 16) & 0xFF) / 255, green: CGFloat((v >> 8) & 0xFF) / 255, blue: CGFloat(v & 0xFF) / 255, alpha: 1)
    }

    private func darker(_ c: UIColor, _ f: CGFloat) -> UIColor {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        c.getRed(&r, green: &g, blue: &b, alpha: &a)
        return UIColor(red: r * f, green: g * f, blue: b * f, alpha: 1)
    }

    private func noteArt() -> UIImage {
        let S: CGFloat = 600, c1 = color(info["c1"] as? String, 0x6F8BFF), c2 = color(info["c2"] as? String, 0xB58CFF)
        let fmt = UIGraphicsImageRendererFormat(); fmt.scale = 1; fmt.opaque = true
        return UIGraphicsImageRenderer(size: CGSize(width: S, height: S), format: fmt).image { ctx in
            if let gr = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: [darker(c1, 0.75).cgColor, darker(c2, 0.45).cgColor] as CFArray, locations: [0, 1]) {
                ctx.cgContext.drawLinearGradient(gr, start: .zero, end: CGPoint(x: S, y: S), options: [])
            }
            let ps = NSMutableParagraphStyle(); ps.alignment = .center
            ("♪" as NSString).draw(in: CGRect(x: 0, y: S / 2 - 130, width: S, height: 260), withAttributes: [.font: UIFont.systemFont(ofSize: 220, weight: .light), .foregroundColor: UIColor(white: 1, alpha: 0.85), .paragraphStyle: ps])
        }
    }

    // 라디오 카드: 방송사 색 바탕 + 전파 무늬 + 방송 이름·주파수 + ON AIR
    private func radioCard() -> UIImage {
        let S: CGFloat = 800, c = color(info["c1"] as? String, 0x3A5BD9)
        let fmt = UIGraphicsImageRendererFormat(); fmt.scale = 1; fmt.opaque = true
        return UIGraphicsImageRenderer(size: CGSize(width: S, height: S), format: fmt).image { ctx in
            let g = ctx.cgContext
            if let gr = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: [c.cgColor, darker(c, 0.32).cgColor] as CFArray, locations: [0, 1]) {
                g.drawLinearGradient(gr, start: CGPoint(x: 0, y: 0), end: CGPoint(x: S * 0.6, y: S), options: [])
            }
            // 전파 무늬
            for k in 1...6 {
                let r = CGFloat(k) * 95
                UIColor(white: 1, alpha: 0.11 - CGFloat(k) * 0.012).setStroke()
                let p = UIBezierPath(arcCenter: CGPoint(x: S * 0.82, y: S * 0.2), radius: r, startAngle: 0, endAngle: .pi * 2, clockwise: true)
                p.lineWidth = 3; p.stroke()
            }
            let shadow = NSShadow(); shadow.shadowColor = UIColor(white: 0, alpha: 0.35); shadow.shadowBlurRadius = 6; shadow.shadowOffset = CGSize(width: 0, height: 2)
            func line(_ s: String, _ y: CGFloat, _ size: CGFloat, _ w: UIFont.Weight, _ a: CGFloat, maxH: CGFloat) {
                let ps = NSMutableParagraphStyle(); ps.alignment = .center; ps.lineBreakMode = .byTruncatingTail
                var fs = size
                var att: [NSAttributedString.Key: Any] = [:]
                repeat { // 넘치면 글자를 줄임
                    att = [.font: UIFont.systemFont(ofSize: fs, weight: w), .foregroundColor: UIColor(white: 1, alpha: a), .paragraphStyle: ps, .shadow: shadow]
                    if (s as NSString).size(withAttributes: att).width <= S - 120 { break }
                    fs -= 4
                } while fs > size * 0.5
                (s as NSString).draw(with: CGRect(x: 60, y: y, width: S - 120, height: maxH), options: [.usesLineFragmentOrigin, .truncatesLastVisibleLine], attributes: att, context: nil)
            }
            // ON AIR
            let pill = CGRect(x: 60, y: 70, width: 210, height: 64)
            UIColor(red: 1, green: 0.25, blue: 0.3, alpha: 0.9).setFill(); UIBezierPath(roundedRect: pill, cornerRadius: 32).fill()
            UIColor.white.setFill(); UIBezierPath(ovalIn: CGRect(x: pill.minX + 24, y: pill.midY - 9, width: 18, height: 18)).fill()
            ("ON AIR" as NSString).draw(at: CGPoint(x: pill.minX + 56, y: pill.minY + 14), withAttributes: [.font: UIFont.systemFont(ofSize: 30, weight: .heavy), .foregroundColor: UIColor.white])
            line(info["name"] as? String ?? "라디오", 300, 104, .heavy, 1, maxH: 140)
            let sub = [info["freq"] as? String ?? "", info["group"] as? String ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
            line(sub, 450, 44, .semibold, 0.85, maxH: 60)
            line(info["desc"] as? String ?? "", 530, 34, .regular, 0.7, maxH: 50)
            line("인터넷 라디오 · MineMusic", S - 110, 28, .medium, 0.55, maxH: 40)
        }
    }

    // 앨범 그림 가장자리의 흰색·검은색 띠(여백)를 잘라 냄
    private func trimmed(_ img: UIImage) -> UIImage {
        guard let cg = img.cgImage else { return img }
        let n = 64
        guard let ctx = CGContext(data: nil, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return img }
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: n, height: n))
        guard let px = ctx.data?.assumingMemoryBound(to: UInt8.self) else { return img }
        func at(_ x: Int, _ y: Int) -> (Int, Int, Int) { let o = (y * n + x) * 4; return (Int(px[o]), Int(px[o + 1]), Int(px[o + 2])) }
        let c0 = at(0, 0)
        func same(_ c: (Int, Int, Int)) -> Bool { abs(c.0 - c0.0) + abs(c.1 - c0.1) + abs(c.2 - c0.2) < 36 }
        func rowSame(_ y: Int) -> Bool { (0..<n).allSatisfy { same(at($0, y)) } }
        func colSame(_ x: Int) -> Bool { (0..<n).allSatisfy { same(at(x, $0)) } }
        var t = 0, b = n - 1, l = 0, r = n - 1
        while t < n / 3 && rowSame(t) { t += 1 }
        while b > n * 2 / 3 && rowSame(b) { b -= 1 }
        while l < n / 3 && colSame(l) { l += 1 }
        while r > n * 2 / 3 && colSame(r) { r -= 1 }
        if t == 0 && l == 0 && b == n - 1 && r == n - 1 { return img }
        let W = CGFloat(cg.width), H = CGFloat(cg.height)
        // CGContext 는 아래가 0 → 위·아래를 뒤집어 계산
        let crop = CGRect(x: CGFloat(l) / CGFloat(n) * W, y: CGFloat(n - 1 - b) / CGFloat(n) * H,
                          width: CGFloat(r - l + 1) / CGFloat(n) * W, height: CGFloat(b - t + 1) / CGFloat(n) * H).integral
        guard crop.width > W / 4, crop.height > H / 4, let c = cg.cropping(to: crop) else { return img }
        return UIImage(cgImage: c)
    }

    private func blur(_ img: UIImage, _ S: CGFloat, _ radius: Double) -> UIImage? {
        guard let cg = img.cgImage, let f = CIFilter(name: "CIGaussianBlur") else { return nil }
        let k = max(S / CGFloat(cg.width), S / CGFloat(cg.height))
        let input = CIImage(cgImage: cg).transformed(by: CGAffineTransform(scaleX: k, y: k))
        let dx = (CGFloat(cg.width) * k - S) / 2, dy = (CGFloat(cg.height) * k - S) / 2
        f.setValue(input.clampedToExtent(), forKey: kCIInputImageKey); f.setValue(radius, forKey: kCIInputRadiusKey)
        guard let out = f.outputImage, let c = ci.createCGImage(out, from: CGRect(x: dx, y: dy, width: S, height: S)) else { return nil }
        return UIImage(cgImage: c)
    }

    // 잠금 화면 그림: 흐리고 어둡게 깐 앨범 색 바탕 + 위에 앨범 그림 + 아래 어두운 유리 띠
    private func compose(_ src0: UIImage, _ p: Double) -> UIImage {
        let S: CGFloat = 800
        let src = trimmed(src0)
        let fmt = UIGraphicsImageRendererFormat(); fmt.scale = 1; fmt.opaque = true
        let r = UIGraphicsImageRenderer(size: CGSize(width: S, height: S), format: fmt)
        let bg = blur(src, S, 48)
        let c1 = color(info["c1"] as? String, 0x9BE7FF), c2 = color(info["c2"] as? String, 0xC3A8FF)
        return r.image { ctx in
            let g = ctx.cgContext
            // 바탕: 앨범 그림을 크게 흐리게 + 어둡게
            UIColor(white: 0.06, alpha: 1).setFill(); UIRectFill(CGRect(x: 0, y: 0, width: S, height: S))
            bg?.draw(in: CGRect(x: 0, y: 0, width: S, height: S))
            UIColor(white: 0, alpha: 0.45).setFill(); UIRectFillUsingBlendMode(CGRect(x: 0, y: 0, width: S, height: S), .normal)
            // 앨범 그림 (가운데 위, 둥근 모서리 + 그림자)
            let A: CGFloat = 430, ar = CGRect(x: (S - A) / 2, y: 44, width: A, height: A)
            g.saveGState()
            g.setShadow(offset: CGSize(width: 0, height: 14), blur: 40, color: UIColor(white: 0, alpha: 0.55).cgColor)
            UIColor.black.setFill(); UIBezierPath(roundedRect: ar, cornerRadius: 30).fill()
            g.restoreGState()
            g.saveGState(); UIBezierPath(roundedRect: ar, cornerRadius: 30).addClip()
            let k = max(A / src.size.width, A / src.size.height)
            src.draw(in: CGRect(x: ar.midX - src.size.width * k / 2, y: ar.midY - src.size.height * k / 2, width: src.size.width * k, height: src.size.height * k))
            g.restoreGState()
            UIColor(white: 1, alpha: 0.18).setStroke(); let ap = UIBezierPath(roundedRect: ar, cornerRadius: 30); ap.lineWidth = 1.5; ap.stroke()

            // 어두운 유리 띠
            let band = CGRect(x: 28, y: ar.maxY + 26, width: S - 56, height: S - ar.maxY - 26 - 28)
            let path = UIBezierPath(roundedRect: band, cornerRadius: 34)
            g.saveGState(); path.addClip()
            UIColor(white: 0, alpha: 0.32).setFill(); UIRectFillUsingBlendMode(band, .normal)
            if let grad = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: [UIColor(white: 1, alpha: 0.10).cgColor, UIColor(white: 1, alpha: 0.02).cgColor] as CFArray, locations: [0, 1]) {
                g.drawLinearGradient(grad, start: CGPoint(x: 0, y: band.minY), end: CGPoint(x: 0, y: band.maxY), options: [])
            }
            g.restoreGState()
            UIColor(white: 1, alpha: 0.22).setStroke(); path.lineWidth = 1.5; path.stroke()

            let shadow = NSShadow(); shadow.shadowColor = UIColor(white: 0, alpha: 0.35); shadow.shadowBlurRadius = 3; shadow.shadowOffset = CGSize(width: 0, height: 1)
            func text(_ s: String, _ rect: CGRect, _ size: CGFloat, _ weight: UIFont.Weight, _ alpha: CGFloat) {
                let ps = NSMutableParagraphStyle(); ps.lineBreakMode = .byTruncatingTail
                (s as NSString).draw(with: rect, options: [.usesLineFragmentOrigin, .truncatesLastVisibleLine],
                    attributes: [.font: UIFont.systemFont(ofSize: size, weight: weight), .foregroundColor: UIColor(white: 1, alpha: alpha), .paragraphStyle: ps, .shadow: shadow], context: nil)
            }
            let x0 = band.minX + 28, x1 = band.maxX - 28
            // 목록 · 순서
            let pos = "\(info["pos"] as? Int ?? 0) / \(info["total"] as? Int ?? 0)"
            let pf = UIFont.systemFont(ofSize: 22, weight: .bold)
            let pw = (pos as NSString).size(withAttributes: [.font: pf]).width + 26
            let chip = CGRect(x: x1 - pw, y: band.minY + 18, width: pw, height: 34)
            UIColor(white: 1, alpha: 0.16).setFill(); UIBezierPath(roundedRect: chip, cornerRadius: 17).fill()
            text(pos, chip.insetBy(dx: 13, dy: 4), 22, .bold, 1)
            text(info["list"] as? String ?? "", CGRect(x: x0, y: band.minY + 21, width: chip.minX - x0 - 14, height: 30), 22, .medium, 0.8)
            // 곡 음량 모양 (들은 부분은 진하게)
            let N = 40, gap: CGFloat = 5, gy = band.minY + 66, gh: CGFloat = 56
            let bw = (x1 - x0 - gap * CGFloat(N - 1)) / CGFloat(N), played = Int(max(0, min(1, p)) * Double(N))
            var r1: CGFloat = 0, g1: CGFloat = 0, b1: CGFloat = 0, a1: CGFloat = 0, r2: CGFloat = 0, g2: CGFloat = 0, b2: CGFloat = 0, a2: CGFloat = 0
            c1.getRed(&r1, green: &g1, blue: &b1, alpha: &a1); c2.getRed(&r2, green: &g2, blue: &b2, alpha: &a2)
            for i in 0..<N {
                let v = CGFloat(wave.isEmpty ? 15 : Int(wave[min(i, wave.count - 1)])) / 100
                let h = max(5, v * gh), rr = CGRect(x: x0 + CGFloat(i) * (bw + gap), y: gy + gh - h, width: bw, height: h)
                let t = CGFloat(i) / CGFloat(N - 1)
                UIColor(red: r1 + (r2 - r1) * t, green: g1 + (g2 - g1) * t, blue: b1 + (b2 - b1) * t, alpha: i < played ? 1 : 0.28).setFill()
                UIBezierPath(roundedRect: rr, cornerRadius: bw / 2).fill()
            }
            UIColor(white: 1, alpha: 0.16).setFill(); UIRectFill(CGRect(x: x0, y: band.minY + 138, width: x1 - x0, height: 1.5))
            // 이전 곡 · 다음 곡
            let prev = info["prev"] as? [String: Any] ?? [:], next = info["next"] as? [String: Any] ?? [:]
            let cw = (x1 - x0 - 24) / 2
            func cell(_ x: CGFloat, _ label: String, _ d: [String: Any], _ img: UIImage?) {
                let y = band.minY + 154, th: CGFloat = 64
                let tr = CGRect(x: x, y: y, width: th, height: th), tp = UIBezierPath(roundedRect: tr, cornerRadius: 14)
                g.saveGState(); tp.addClip()
                if let img { let k = max(th / img.size.width, th / img.size.height); img.draw(in: CGRect(x: x + (th - img.size.width * k) / 2, y: y + (th - img.size.height * k) / 2, width: img.size.width * k, height: img.size.height * k)) }
                else { UIColor(white: 1, alpha: 0.12).setFill(); UIRectFill(tr) }
                g.restoreGState()
                let tx = x + th + 12, tw = cw - th - 12
                text(label, CGRect(x: tx, y: y - 3, width: tw, height: 22), 16, .regular, 0.6)
                text((d["t"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "—", CGRect(x: tx, y: y + 17, width: tw, height: 28), 21, .semibold, 1)
                text(d["a"] as? String ?? "", CGRect(x: tx, y: y + 42, width: tw, height: 24), 17, .regular, 0.7)
            }
            cell(x0, "이전 곡", prev, prevImg)
            cell(x0 + cw + 24, "다음 곡", next, nextImg)
        }
    }
}
