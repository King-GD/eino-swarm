import ReplayKit
import Foundation

/// No credentials or network code in this target. The containing app must
/// already be in a call and waiting for a user-confirmed broadcast.
final class SampleHandler: RPBroadcastSampleHandler {
    private var channel: RealtimePipe?
    private let encoder = RealtimeJPEG()

    override func broadcastStarted(withSetupInfo setupInfo: [String: NSObject]?) {
        guard let pipe = RealtimePipe.shared() else { finish(); return }
        channel = pipe
        do {
            try pipe.connect { [weak self] in
                DispatchQueue.main.async { [weak self] in self?.finish() }
            }
        } catch { finish() }
    }

    override func processSampleBuffer(_ sampleBuffer: CMSampleBuffer, with type: RPSampleBufferType) {
        guard type == .video, let pipe = channel else { return }
        let exif = CMGetAttachment(sampleBuffer, key: RPVideoSampleOrientationKey as CFString, attachmentModeOut: nil) as? NSNumber
        autoreleasepool {
            if let frame = encoder.encode(sampleBuffer, orientation: exif?.int32Value ?? 1), !pipe.sendFrame(frame) {
                finish()
            }
        }
    }

    override func broadcastPaused() { _ = channel?.sendFrame(Data()) }

    override func broadcastFinished() {
        channel?.stop()
        channel = nil
    }

    private func finish() {
        let text = Locale.preferredLanguages.first?.hasPrefix("zh") == true ? "实时通话已停止共享屏幕。" : "Screen sharing ended."
        finishBroadcastWithError(NSError(domain: "zwai.call", code: 1, userInfo: [NSLocalizedDescriptionKey: text]))
    }
}
