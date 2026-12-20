import Foundation

/// 곡 사이 찾기 v4 재료 (엔진 kpopplayer/music.go featAcc · 안드로이드 MusicFeat.java 와 같은 계산 — 고치면 같이, TubeDeck 사본도):
/// 약 8kHz 로 줄인 소리를 0.5초마다 4096 창으로 FFT →
///   조성 12칸(65~2000Hz 를 12음으로, 합 1) ×255, 음색 24칸(100~3800Hz mel 띠의 log10 세기) (log+10)×20 → 36바이트
/// 엔진이 seg/<id>.ft 로 읽어 '음악 내용 변화'를 계산
final class MusicFeat {
    static let NF = 4096
    private let dec: Int
    private let sr: Double
    private let hop: Int
    private var ring = [Float](repeating: 0, count: 4096 * 2)
    private var have = 0
    private var total = 0, next = 0
    private var acc = 0.0
    private var accN = 0
    private var win = [Double](repeating: 0, count: 4096)
    private var re = [Double](repeating: 0, count: 4096)
    private var im = [Double](repeating: 0, count: 4096)
    private var pcBin = [Int](repeating: -1, count: 4096 / 2 + 1)
    private var melW: [[Double]] = []
    private var melLo: [Int] = []
    private(set) var out = Data()

    init(srcRate: Double) {
        dec = max(1, Int((srcRate / 8000).rounded()))
        sr = srcRate / Double(dec)
        hop = Int((sr / 2).rounded())
        let nf = MusicFeat.NF
        for i in 0..<nf { win[i] = 0.5 - 0.5 * cos(2 * Double.pi * Double(i) / Double(nf - 1)) }
        for b in 0...(nf / 2) {
            let f = Double(b) * sr / Double(nf)
            if f >= 65 && f <= 2000 { pcBin[b] = ((Int((12 * log2(f / 440)).rounded()) % 12) + 12) % 12 }
        }
        func hz2mel(_ f: Double) -> Double { 2595 * log10(1 + f / 700) }
        func mel2hz(_ m: Double) -> Double { 700 * (pow(10, m / 2595) - 1) }
        var edges = [Double](repeating: 0, count: 26)
        for i in 0..<26 { edges[i] = mel2hz(hz2mel(100) + (hz2mel(3800) - hz2mel(100)) * Double(i) / 25) }
        for i in 0..<24 {
            let lo = edges[i], c = edges[i + 1], hi = edges[i + 2]
            var w: [Double] = []
            var first = -1
            for b in 0...(nf / 2) {
                let f = Double(b) * sr / Double(nf)
                let v = max(0, min((f - lo) / (c - lo), (hi - f) / (hi - c)))
                if v > 0 { if first < 0 { first = b }; w.append(v) } else if first >= 0 { break }
            }
            melW.append(w)
            melLo.append(max(0, first))
        }
        out.reserveCapacity(1 << 20)
    }

    /// 한 채널로 섞은 표본 하나 (원래 표본률)
    func push(_ v: Double) {
        acc += v
        accN += 1
        if accN < dec { return }
        let s = Float(acc / Double(accN))
        acc = 0
        accN = 0
        if have == ring.count {
            let drop = max(0, min(have, have - (total - next)))
            for i in 0..<(have - drop) { ring[i] = ring[i + drop] }
            have -= drop
        }
        ring[have] = s
        have += 1
        total += 1
        while next + MusicFeat.NF <= total {
            frame(have - (total - next))
            next += hop
        }
    }

    private func frame(_ st: Int) {
        let nf = MusicFeat.NF
        for i in 0..<nf { re[i] = Double(ring[st + i]) * win[i]; im[i] = 0 }
        fft()
        var ch = [Double](repeating: 0, count: 12)
        var pw = [Double](repeating: 0, count: nf / 2 + 1)
        for b in 0...(nf / 2) {
            pw[b] = re[b] * re[b] + im[b] * im[b]
            if pcBin[b] >= 0 { ch[pcBin[b]] += pw[b] }
        }
        var tot = 1e-9
        for v in ch { tot += v }
        var bytes = [UInt8](repeating: 0, count: 36)
        for i in 0..<12 { bytes[i] = MusicFeat.q((ch[i] + 1e-9 / 12) / tot * 255) }
        for i in 0..<24 {
            var sum = 0.0
            for (j, x) in melW[i].enumerated() { sum += x * pw[melLo[i] + j] }
            bytes[12 + i] = MusicFeat.q((log10(sum + 1e-9) + 10) * 20)
        }
        out.append(contentsOf: bytes)
    }

    private static func q(_ v: Double) -> UInt8 { UInt8(max(0, min(255, v.rounded()))) }

    private func fft() {
        let n = MusicFeat.NF
        var j = 0
        for i in 1..<n {
            var bit = n >> 1
            while j & bit != 0 { j ^= bit; bit >>= 1 }
            j ^= bit
            if i < j { re.swapAt(i, j); im.swapAt(i, j) }
        }
        var len = 2
        while len <= n {
            let ang = -2 * Double.pi / Double(len), wr = cos(ang), wi = sin(ang)
            var i = 0
            while i < n {
                var cr = 1.0, ci = 0.0
                for k in 0..<(len / 2) {
                    let a = i + k, b = i + k + len / 2
                    let vr = re[b] * cr - im[b] * ci, vi = re[b] * ci + im[b] * cr
                    re[b] = re[a] - vr; im[b] = im[a] - vi
                    re[a] += vr; im[a] += vi
                    let t = cr * wr - ci * wi; ci = cr * wi + ci * wr; cr = t
                }
                i += len
            }
            len <<= 1
        }
    }

    /// 다 풀었으면 파일로 (엔진이 읽는 seg/<id>.ft)
    func save(_ path: String?) {
        guard let path = path, !path.isEmpty, out.count >= 36 * 100 else { return }
        let u = URL(fileURLWithPath: path)
        try? FileManager.default.createDirectory(at: u.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? out.write(to: u, options: .atomic)
    }
}
