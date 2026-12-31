import CoreImage
import CoreMedia
import Foundation

/// Used on one serial capture queue. Skip before conversion so a high
/// refresh display does not drive continuous JPEG encoding.
final class RealtimeJPEG {
    private var next: TimeInterval = 0
    private let context = CIContext(options: [.cacheIntermediates: false, .useSoftwareRenderer: true])
    private let rgb = CGColorSpace(name: CGColorSpace.sRGB)!

    func encode(_ sample: CMSampleBuffer, orientation: Int32) -> Data? {
        let now = ProcessInfo.processInfo.systemUptime
        guard now >= next, CMSampleBufferIsValid(sample), let buffer = CMSampleBufferGetImageBuffer(sample) else { return nil }
        next = now + 0.95
        let image = CIImage(cvPixelBuffer: buffer).oriented(forExifOrientation: orientation)
        let factor = min(1.0, 1024 / max(image.extent.width, image.extent.height))
        let resized = image.transformed(by: CGAffineTransform(scaleX: factor, y: factor))
        let quality = CIImageRepresentationOption(rawValue: kCGImageDestinationLossyCompressionQuality as String)
        guard let data = context.jpegRepresentation(of: resized, colorSpace: rgb, options: [quality: 0.76]),
              data.count <= 1048576 else { return nil }
        return data
    }
}
