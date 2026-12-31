import Foundation
import Darwin

/// Local IPC for ReplayKit on older systems. The group contains only a
/// Unix-domain socket. The extension never receives a Gateway credential.
final class RealtimePipe {
    private enum Failure: Error { case unavailable }
    private let path: String
    private let queue = DispatchQueue(label: "zwai.broadcast.pipe")
    private var source: DispatchSourceRead?
    private var descriptor: Int32 = -1
    private var ownsPath = false
    private var buffer = Data()
    private var closed = false
    private static let maxFrame = 1 << 20

    static func shared() -> RealtimePipe? {
        guard let url = FileManager.default.containerURL(
            forSecurityApplicationGroupIdentifier: "group.com.lubyruffy.zwai.share"
        ) else { return nil }
        return RealtimePipe(path: url.appendingPathComponent("rt.sock").path)
    }

    init(path: String) { self.path = path }

    private func withAddress(_ body: (UnsafePointer<sockaddr>, socklen_t) -> Int32) throws {
        var address = sockaddr_un()
        let count = MemoryLayout.size(ofValue: address.sun_path)
        let bytes = path.utf8CString
        guard bytes.count <= count else { throw Failure.unavailable }
        address.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        address.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: bytes.map { UInt8(bitPattern: $0) }) }
        let len = socklen_t(address.sun_len)
        let result = withUnsafePointer(to: &address) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { body($0, len) }
        }
        guard result == 0 else { throw Failure.unavailable }
    }

    func listen(_ received: @escaping (Data) -> Void, disconnected: @escaping () -> Void) throws {
        try queue.sync {
            let fd = socket(AF_UNIX, SOCK_STREAM, 0)
            guard fd >= 0 else { throw Failure.unavailable }
            do {
                unlink(path)
                try withAddress { Darwin.bind(fd, $0, $1) }
                ownsPath = true
                guard chmod(path, 0o600) == 0, Darwin.listen(fd, 1) == 0,
                      fcntl(fd, F_SETFL, O_NONBLOCK) == 0 else { throw Failure.unavailable }
                watch(fd) { [weak self] in
                    guard let self = self, !closed, descriptor == fd else { return }
                    let peer = accept(fd, nil, nil)
                    guard peer >= 0 else { return }
                    source?.cancel()
                    unlink(path)
                    ownsPath = false
                    watch(peer) { [weak self] in
                        guard let self = self, !self.closed, self.descriptor == peer else { return }
                        if !self.readFrames(peer, received) {
                            self.finish()
                            disconnected()
                        }
                    }
                }
            } catch {
                Darwin.close(fd)
                if ownsPath { unlink(path); ownsPath = false }
                throw error
            }
        }
    }

    func connect(disconnected: @escaping () -> Void) throws {
        try queue.sync {
            let fd = socket(AF_UNIX, SOCK_STREAM, 0)
            guard fd >= 0 else { throw Failure.unavailable }
            do {
                var enabled: Int32 = 1
                var timeout = timeval(tv_sec: 0, tv_usec: 450000)
                guard setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &enabled, socklen_t(MemoryLayout.size(ofValue: enabled))) == 0,
                      setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &timeout, socklen_t(MemoryLayout.size(ofValue: timeout))) == 0
                else { throw Failure.unavailable }
                try withAddress { Darwin.connect(fd, $0, $1) }
                watch(fd) { [weak self] in
                    guard let self = self, !closed, descriptor == fd else { return }
                    // This is a one-way video pipe. Readability means EOF.
                    finish()
                    disconnected()
                }
            } catch { Darwin.close(fd); throw error }
        }
    }

    private func watch(_ fd: Int32, _ handler: @escaping () -> Void) {
        descriptor = fd
        let events = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
        events.setEventHandler(handler: handler)
        events.setCancelHandler { Darwin.close(fd) }
        source = events
        events.resume()
    }

    private func readFrames(_ fd: Int32, _ received: (Data) -> Void) -> Bool {
        var block = [UInt8](repeating: 0, count: 32768)
        let n = Darwin.recv(fd, &block, block.count, MSG_DONTWAIT)
        if n <= 0 { return n < 0 && (errno == EAGAIN || errno == EINTR) }
        buffer.append(block, count: n)
        while buffer.count >= 4 {
            let count = buffer.prefix(4).reduce(0) { $0 * 256 + Int($1) }
            if count > Self.maxFrame { return false }
            if buffer.count < count + 4 { break }
            received(Data(buffer.dropFirst(4).prefix(count)))
            buffer.removeFirst(count + 4)
        }
        return true
    }

    func sendFrame(_ data: Data) -> Bool {
        guard data.count <= Self.maxFrame else { return false }
        return queue.sync {
            guard !closed && descriptor >= 0 else { return false }
            var length = UInt32(data.count).bigEndian
            var packet = Data(bytes: &length, count: 4)
            packet.append(data)
            return packet.withUnsafeBytes { raw -> Bool in
                guard let start = raw.baseAddress else { return false }
                var offset = 0
                while offset < raw.count {
                    let n = Darwin.send(descriptor, start.advanced(by: offset), raw.count - offset, 0)
                    if n < 0 && errno == EINTR { continue }
                    if n <= 0 { return false }
                    offset += n
                }
                return true
            }
        }
    }

    private func finish() {
        guard !closed else { return }
        closed = true
        if ownsPath { unlink(path) }
        source?.cancel()
        source = nil
        descriptor = -1
        buffer.removeAll()
    }

    func stop() { queue.sync { finish() } }
}
