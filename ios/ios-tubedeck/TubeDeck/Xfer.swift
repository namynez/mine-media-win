import Foundation
import UIKit
import AVFoundation
import VisionKit
import CryptoKit

// PC의 TubeDeck 로그인을 QR로 가져오기 (안드로이드 앱과 같은 방식)
// QR: http://<PC>:37862/x/<코드>#<열쇠 64자리> → http://<PC>/x/<코드>/data (AES-GCM, AAD "tubedeck-xfer") → 엔진 /api/xfer/import
extension WebController: DataScannerViewControllerDelegate {
    func toast(_ msg: String, err: Bool = false) {
        let q = (try? String(data: JSONSerialization.data(withJSONObject: [msg]), encoding: .utf8)) ?? "[\"\"]"
        web.evaluateJavaScript("toast(\(q)[0], {ms: 6000\(err ? ", err: true" : "")})", completionHandler: nil)
    }

    func scanXferQr() {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                guard granted else { return self.toast("카메라를 쓸 수 없어요. 설정 › TubeDeck › 카메라를 켜 주세요", err: true) }
                guard DataScannerViewController.isSupported, DataScannerViewController.isAvailable else {
                    return self.toast("이 기기에서는 QR 찍기를 쓸 수 없어요", err: true)
                }
                let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])],
                                                   qualityLevel: .balanced, isHighlightingEnabled: true)
                vc.delegate = self
                guard let t = self.top else { return }
                t.present(vc, animated: true) { try? vc.startScanning() }
                self.toast("PC 화면의 QR을 비춰 주세요 (아래로 밀면 닫혀요)")
            }
        }
    }

    func dataScanner(_ s: DataScannerViewController, didAdd added: [RecognizedItem], allItems: [RecognizedItem]) {
        for it in added {
            if case .barcode(let b) = it, let v = b.payloadStringValue {
                s.stopScanning()
                s.dismiss(animated: true)
                onXferQr(v)
                return
            }
        }
    }

    func onXferQr(_ raw: String) {
        let re = try! NSRegularExpression(pattern: "^https?://([0-9a-zA-Z.:\\[\\]-]+)/x/([0-9a-f]+)#([0-9a-f]{64})$")
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)), m.numberOfRanges == 4,
              let h = Range(m.range(at: 1), in: s), let c = Range(m.range(at: 2), in: s), let k = Range(m.range(at: 3), in: s) else {
            return toast("TubeDeck 로그인 QR이 아니에요. PC의 TubeDeck 설정 › 계정 › [QR 보기]의 QR을 찍어 주세요", err: true)
        }
        web.evaluateJavaScript("document.querySelector('#modal') && document.querySelector('#modal').classList.remove('on')", completionHandler: nil)
        doXfer(host: String(s[h]), code: String(s[c]), keyHex: String(s[k]))
    }

    private func doXfer(host: String, code: String, keyHex: String) {
        toast("PC에서 로그인을 가져오는 중…")
        guard let u = URL(string: "http://\(host)/x/\(code)/data") else { return }
        var req = URLRequest(url: u, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 15)
        req.httpMethod = "GET"
        URLSession.shared.dataTask(with: req) { data, resp, error in
            func done(_ json: String) { DispatchQueue.main.async { self.web.evaluateJavaScript("window.tdXferDone && tdXferDone(\(json))", completionHandler: nil) } }
            func fail(_ m: String) {
                let q = (try? String(data: JSONSerialization.data(withJSONObject: ["error": m]), encoding: .utf8)) ?? "{\"error\":\"?\"}"
                done(q)
            }
            if let error {
                return fail("PC에 연결하지 못했어요. 폰과 PC가 같은 Wi-Fi인지, 처음 묻는 '로컬 네트워크' 허용을 눌렀는지 확인해 주세요. (\(error.localizedDescription))")
            }
            guard let hr = resp as? HTTPURLResponse, hr.statusCode == 200, let data,
                  let b64 = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                  let sealed = Data(base64Encoded: b64) else {
                let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
                return fail(code == 410 ? "QR이 만료됐거나 이미 사용됐어요. PC에서 다시 만들어 주세요." : "PC가 응답하지 않았어요 (\(code))")
            }
            var key = Data()
            var i = keyHex.startIndex
            while i < keyHex.endIndex {
                let j = keyHex.index(i, offsetBy: 2)
                key.append(UInt8(keyHex[i..<j], radix: 16) ?? 0)
                i = j
            }
            guard let box = try? AES.GCM.SealedBox(combined: sealed),
                  let plain = try? AES.GCM.open(box, using: SymmetricKey(data: key), authenticating: Data("tubedeck-xfer".utf8)) else {
                return fail("받은 로그인 정보를 풀지 못했어요. PC에서 QR을 다시 만들어 주세요.")
            }
            var post = URLRequest(url: Engine.base.appendingPathComponent("api/xfer/import"))
            post.httpMethod = "POST"
            post.setValue("application/json", forHTTPHeaderField: "Content-Type")
            post.httpBody = plain
            URLSession.shared.dataTask(with: post) { d, _, e in
                guard e == nil, let d, let s = String(data: d, encoding: .utf8),
                      (try? JSONSerialization.jsonObject(with: d)) != nil else { return fail("로그인 정보를 저장하지 못했어요") }
                done(s)
            }.resume()
        }.resume()
    }
}
