import Foundation
import UIKit
import AVFoundation
import VisionKit

// PC·다른 폰과 동기화: 앱 안에서 QR 찍기 → 화면의 mmSyncQr(내용) (안드로이드 앱과 같은 방식)
extension WebController: DataScannerViewControllerDelegate {
    func toast(_ msg: String, err: Bool = false) {
        let q = (try? String(data: JSONSerialization.data(withJSONObject: [msg]), encoding: .utf8)) ?? "[\"\"]"
        web.evaluateJavaScript("toast(\(q)[0])", completionHandler: nil)
    }

    func scanXferQr() {
        AVCaptureDevice.requestAccess(for: .video) { granted in
            DispatchQueue.main.async {
                guard granted else { return self.toast("카메라를 쓸 수 없어요. 설정 › MineMusic › 카메라를 켜 주세요", err: true) }
                guard DataScannerViewController.isSupported, DataScannerViewController.isAvailable else {
                    return self.toast("이 기기에서는 QR 찍기를 쓸 수 없어요", err: true)
                }
                let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], qualityLevel: .balanced, isHighlightingEnabled: true)
                vc.delegate = self
                guard let t = self.top else { return }
                t.present(vc, animated: true) { try? vc.startScanning() }
                self.toast("QR을 비춰 주세요 (아래로 밀면 닫혀요)")
            }
        }
    }

    func dataScanner(_ s: DataScannerViewController, didAdd added: [RecognizedItem], allItems: [RecognizedItem]) {
        for it in added {
            if case .barcode(let b) = it, let v = b.payloadStringValue {
                s.stopScanning()
                s.dismiss(animated: true)
                let q = (try? String(data: JSONSerialization.data(withJSONObject: [v]), encoding: .utf8)) ?? "[\"\"]"
                web.evaluateJavaScript("window.mmSyncQr && mmSyncQr(\(q)[0])", completionHandler: nil)
                return
            }
        }
    }
}
