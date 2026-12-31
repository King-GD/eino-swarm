import Foundation
import UIKit
import ReplayKit
#if canImport(ScreenCaptureKit)
import ScreenCaptureKit
#endif

protocol RealtimeScreen: AnyObject {
    var update: ((Data?) -> Void)? { get set }
    var ended: (() -> Void)? { get set }
    func present(from host: UIViewController)
    func stop()
}

func systemScreenShare() -> RealtimeScreen {
    #if canImport(ScreenCaptureKit)
    if #available(iOS 27, *), SCContentSharingPicker.shared.isAvailable { return PickerScreen() }
    #endif
    return BroadcastScreen()
}

#if canImport(ScreenCaptureKit)
@available(iOS 27, *)
private final class PickerScreen: NSObject, RealtimeScreen, SCContentSharingPickerObserver, SCStreamDelegate, SCStreamOutput {
    private let picker = SCContentSharingPicker.shared
    private let encoder = RealtimeJPEG()
    private let queue = DispatchQueue(label: "zwai.call.screen")
    private var capture: SCStream?
    private var active = false
    var update: ((Data?) -> Void)?
    var ended: (() -> Void)?

    func present(from host: UIViewController) {
        active = true
        picker.add(self)
        var config = SCContentSharingPickerConfiguration()
        config.showsMicrophoneControl = false
        config.showsCameraControl = false
        picker.defaultConfiguration = config
        picker.isActive = true
        picker.present()
    }

    func contentSharingPicker(_ picker: SCContentSharingPicker, didUpdateWith filter: SCContentFilter, for stream: SCStream?) {
        DispatchQueue.main.async { [weak self] in
            guard let self = self, self.active, self.capture == nil else { return }
            let config = SCStreamConfiguration()
            config.capturesAudio = false
            let size = filter.contentRect.size
            if size.width > 0 && size.height > 0 {
                let scale = min(1, 1024.0 / max(size.width, size.height))
                config.width = max(2, Int(size.width * scale))
                config.height = max(2, Int(size.height * scale))
            }
            let capture = SCStream(filter: filter, configuration: config, delegate: self)
            self.capture = capture
            do { try capture.addStreamOutput(self, type: .screen, sampleHandlerQueue: self.queue) }
            catch { self.ended?(); return }
            capture.startCapture { [weak self] error in
                if error != nil { self?.finish() }
            }
        }
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen else { return }
        let attachments = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]]
        let orientation = attachments?.first?[.videoOrientation] as? NSNumber
        if let frame = encoder.encode(sample, orientation: orientation?.int32Value ?? 1) {
            DispatchQueue.main.async { [weak self] in
                guard let self = self, self.active, self.capture === stream else { return }
                self.update?(frame)
            }
        }
    }

    private func finish() { DispatchQueue.main.async { [weak self] in self?.ended?() } }
    func contentSharingPicker(_ picker: SCContentSharingPicker, didCancelFor stream: SCStream?) { finish() }
    func contentSharingPickerStartDidFailWithError(_ error: Error) { finish() }
    func stream(_ stream: SCStream, didStopWithError error: Error) { finish() }

    func stop() {
        active = false
        update = nil
        ended = nil
        picker.remove(self)
        picker.isActive = false
        try? capture?.removeStreamOutput(self, type: .screen)
        capture?.stopCapture(completionHandler: nil)
        capture = nil
    }
}
#endif

/// Present the real ReplayKit button. The user must confirm the broadcast
/// through the system UI. A cancelled chooser never leaves an active pipe.
private final class BroadcastScreen: NSObject, RealtimeScreen, UIAdaptivePresentationControllerDelegate {
    var update: ((Data?) -> Void)?
    var ended: (() -> Void)?
    private var pipe: RealtimePipe?
    private var picker: UIViewController?

    func present(from host: UIViewController) {
        guard let channel = RealtimePipe.shared(), let bundle = Bundle.main.bundleIdentifier else { ended?(); return }
        pipe = channel
        do {
            try channel.listen({ [weak self] data in
                DispatchQueue.main.async { [weak self] in
                    guard let self = self else { return }
                    self.dismiss()
                    self.update?(data.isEmpty ? nil : data)
                }
            }, disconnected: { [weak self] in
                DispatchQueue.main.async { [weak self] in self?.ended?() }
            })
        } catch { ended?(); return }
        let chinese = Locale.preferredLanguages.first?.hasPrefix("zh") == true
        let view = UIViewController()
        view.view.backgroundColor = .systemBackground
        view.navigationItem.title = chinese ? "共享屏幕" : "Share screen"
        view.navigationItem.leftBarButtonItem = UIBarButtonItem(barButtonSystemItem: .cancel, target: self, action: #selector(cancel))
        let button = RPSystemBroadcastPickerView(frame: CGRect(x: 0, y: 0, width: 64, height: 64))
        button.preferredExtension = bundle + ".broadcast"
        button.showsMicrophoneButton = false
        let notice = UILabel()
        notice.text = chinese ? "点按下方按钮，在系统窗口中确认广播。共享时请隐藏敏感信息。" :
            "Tap below and confirm the broadcast. Hide any sensitive content before sharing."
        notice.textAlignment = .center
        notice.numberOfLines = 0
        let stack = UIStackView(arrangedSubviews: [notice, button])
        stack.alignment = .center
        stack.axis = .vertical
        stack.spacing = 24
        view.view.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            stack.centerYAnchor.constraint(equalTo: view.view.safeAreaLayoutGuide.centerYAnchor),
            stack.leadingAnchor.constraint(equalTo: view.view.leadingAnchor, constant: 28),
            stack.trailingAnchor.constraint(equalTo: view.view.trailingAnchor, constant: -28),
            button.widthAnchor.constraint(equalToConstant: 64), button.heightAnchor.constraint(equalToConstant: 64)
        ])
        let nav = UINavigationController(rootViewController: view)
        nav.modalPresentationStyle = .pageSheet
        nav.sheetPresentationController?.detents = [.medium(), .large()]
        nav.presentationController?.delegate = self
        picker = nav
        host.present(nav, animated: true)
    }

    @objc private func cancel() { ended?() }
    func presentationControllerDidDismiss(_ presentationController: UIPresentationController) { cancel() }
    private func dismiss() { picker?.dismiss(animated: true); picker = nil }

    func stop() {
        update = nil
        ended = nil
        dismiss()
        pipe?.stop()
        pipe = nil
    }
}
