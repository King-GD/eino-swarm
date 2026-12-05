import Capacitor
import Foundation

/// Datagram socket for pairlink LAN punch. The WebView has no raw UDP.
@objc(PairlinkUDPPlugin)
final class PairlinkUDPPlugin: CAPPlugin, CAPBridgedPlugin {
    let identifier = "PairlinkUDPPlugin"
    let jsName = "PairlinkUDP"
    let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "open", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "send", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "close", returnType: CAPPluginReturnPromise),
    ]

    private let queue = DispatchQueue(label: "zwai.pairlink.udp")
    private var socket: Int32 = -1
    private var reader: DispatchSourceRead?

    @objc func open(_ call: CAPPluginCall) {
        queue.async {
            self.closeLocked()
            let fd = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
            guard fd >= 0 else {
                call.reject("udp_unavailable")
                return
            }
            var yes: Int32 = 1
            _ = setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout.size(ofValue: yes)))
            var addr = sockaddr_in()
            addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            addr.sin_family = sa_family_t(AF_INET)
            addr.sin_port = 0
            addr.sin_addr = in_addr(s_addr: 0)
            let bindResult = withUnsafePointer(to: &addr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                }
            }
            guard bindResult == 0 else {
                Darwin.close(fd)
                call.reject("udp_unavailable")
                return
            }
            var bound = sockaddr_in()
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            let nameResult = withUnsafeMutablePointer(to: &bound) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    getsockname(fd, $0, &len)
                }
            }
            guard nameResult == 0 else {
                Darwin.close(fd)
                call.reject("udp_unavailable")
                return
            }
            self.socket = fd
            self.startReader(fd)
            let port = Int(UInt16(bigEndian: bound.sin_port))
            call.resolve(["endpoints": self.localEndpoints(port: port)])
        }
    }

    @objc func send(_ call: CAPPluginCall) {
        guard let to = call.getString("to"),
              let data = call.getString("data"),
              let bytes = Data(base64Encoded: data),
              let endpoint = Self.parse(to) else {
            call.reject("bad_datagram")
            return
        }
        queue.async {
            let fd = self.socket
            guard fd >= 0 else {
                call.reject("udp_closed")
                return
            }
            let sent = bytes.withUnsafeBytes { raw in
                withUnsafePointer(to: endpoint.address) {
                    $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                        sendto(fd, raw.baseAddress, bytes.count, 0, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                    }
                }
            }
            if sent < 0 {
                call.reject("send_failed")
            } else {
                call.resolve()
            }
        }
    }

    @objc func close(_ call: CAPPluginCall) {
        queue.async {
            self.closeLocked()
            call.resolve()
        }
    }

    private func startReader(_ fd: Int32) {
        let source = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
        source.setEventHandler { [weak self] in
            self?.readOnce(fd)
        }
        source.setCancelHandler {
            Darwin.close(fd)
        }
        reader = source
        source.resume()
    }

    private func readOnce(_ fd: Int32) {
        var buffer = [UInt8](repeating: 0, count: 65535)
        var from = sockaddr_in()
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        let n = withUnsafeMutablePointer(to: &from) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                recvfrom(fd, &buffer, buffer.count, 0, $0, &len)
            }
        }
        guard n > 0 else { return }
        let host = String(cString: inet_ntoa(from.sin_addr))
        let port = Int(UInt16(bigEndian: from.sin_port))
        let payload = Data(buffer.prefix(n)).base64EncodedString()
        notifyListeners("datagram", data: [
            "from": "\(host):\(port)",
            "data": payload,
        ])
    }

    private func closeLocked() {
        reader?.cancel()
        reader = nil
        if socket >= 0 {
            // Reader cancel closes the fd.
            socket = -1
        }
    }

    private func localEndpoints(port: Int) -> [String] {
        var out = ["127.0.0.1:\(port)"]
        out.append(contentsOf: Self.ipv4Addresses().map { "\($0):\(port)" })
        return out
    }

    private static func ipv4Addresses() -> [String] {
        var addresses: [String] = []
        var ifaddr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ifaddr) == 0, let first = ifaddr else { return addresses }
        defer { freeifaddrs(ifaddr) }
        var ptr: UnsafeMutablePointer<ifaddrs>? = first
        while let current = ptr {
            defer { ptr = current.pointee.ifa_next }
            guard let addr = current.pointee.ifa_addr, addr.pointee.sa_family == UInt8(AF_INET) else { continue }
            var hostname = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            let result = getnameinfo(addr, socklen_t(addr.pointee.sa_len), &hostname, socklen_t(hostname.count), nil, 0, NI_NUMERICHOST)
            guard result == 0 else { continue }
            let ip = String(cString: hostname)
            if ip.hasPrefix("127.") { continue }
            addresses.append(ip)
        }
        return addresses
    }

    private struct Parsed {
        var address: sockaddr_in
    }

    private static func parse(_ value: String) -> Parsed? {
        let parts = value.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count >= 2, let port = UInt16(parts.last!) else { return nil }
        let host = parts.dropLast().joined(separator: ":").trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = port.bigEndian
        guard inet_pton(AF_INET, host, &addr.sin_addr) == 1 else { return nil }
        return Parsed(address: addr)
    }
}
