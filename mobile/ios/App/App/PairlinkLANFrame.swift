import Foundation

enum PairlinkLANFrame {
    static let headerSize = 4
    static let maxSize = 65512
    static let maxEncodedSize = ((maxSize + 2) / 3) * 4

    static func encode(_ base64: String) -> Data? {
        guard base64.utf8.count <= maxEncodedSize, let payload = Data(base64Encoded: base64),
              (1...maxSize).contains(payload.count) else { return nil }
        var length = UInt32(payload.count).bigEndian
        var frame = Data(bytes: &length, count: headerSize)
        frame.append(payload)
        return frame
    }

    static func payloadSize(_ header: Data) -> Int? {
        guard header.count == headerSize else { return nil }
        let length = header.reduce(0) { ($0 << 8) | Int($1) }
        return (1...maxSize).contains(length) ? length : nil
    }
}
