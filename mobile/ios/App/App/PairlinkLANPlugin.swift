import Capacitor
import CryptoKit
import Foundation
import Network
import Security

/// A pinned, Wi-Fi-only framed stream. Pairlink owns admission and the RPCs.
@objc(PairlinkLANPlugin)
final class PairlinkLANPlugin: CAPPlugin, CAPBridgedPlugin {
    let identifier = "PairlinkLANPlugin"
    let jsName = "PairlinkLAN"
    let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "supported", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "open", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "send", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "close", returnType: CAPPluginReturnPromise),
    ]

    private static let maxConnections = 32
    private static let maxWrites = 8
    private static let openTimeout = DispatchTimeInterval.milliseconds(800)
    private static let writeTimeout = DispatchTimeInterval.milliseconds(1500)

    private let queue = DispatchQueue(label: "zwai.pairlink.lan")
    private var sessions: [String: Session] = [:]

    private final class Write {
        let call: CAPPluginCall
        let frame: Data

        init(call: CAPPluginCall, frame: Data) {
            self.call = call
            self.frame = frame
        }
    }

    private final class Session {
        let id: String
        let endpoint: LANEndpoint
        let socket: NWConnection
        var opening: CAPPluginCall?
        var writes: [Write] = []

        init(id: String, endpoint: LANEndpoint, socket: NWConnection, opening: CAPPluginCall) {
            self.id = id
            self.endpoint = endpoint
            self.socket = socket
            self.opening = opening
        }
    }

    @objc func supported(_ call: CAPPluginCall) {
        call.resolve(["supported": true])
    }

    @objc func open(_ call: CAPPluginCall) {
        guard let id = call.getString("id"), !id.isEmpty, id.utf8.count <= 128,
              let host = call.getString("host"), let endpoint = LANEndpoint(host),
              let number = call.getInt("port"), let rawPort = UInt16(exactly: number),
              rawPort != 0, let port = NWEndpoint.Port(rawValue: rawPort),
              let pin = call.getString("pin"), pin.utf8.count == 64,
              pin.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }) else {
            call.reject("lan_endpoint_invalid")
            return
        }

        queue.async {
            guard self.sessions[id] == nil, self.sessions.count < Self.maxConnections, endpoint.isOnLink() else {
                call.reject("lan_unavailable")
                return
            }
            self.start(id: id, endpoint: endpoint, port: port, pin: pin, call: call)
        }
    }

    private func start(id: String, endpoint: LANEndpoint, port: NWEndpoint.Port, pin: String, call: CAPPluginCall) {
        let tls = NWProtocolTLS.Options()
        let security = tls.securityProtocolOptions
        sec_protocol_options_set_min_tls_protocol_version(security, .TLSv13)
        sec_protocol_options_set_tls_resumption_enabled(security, false)
        sec_protocol_options_set_verify_block(security, { _, trust, complete in
            let certificates = SecTrustCopyCertificateChain(sec_trust_copy_ref(trust).takeRetainedValue()) as? [SecCertificate]
            guard let leaf = certificates?.first else {
                complete(false)
                return
            }
            let digest = SHA256.hash(data: SecCertificateCopyData(leaf) as Data)
            complete(digest.map { String(format: "%02x", $0) }.joined() == pin)
        }, queue)

        let tcp = NWProtocolTCP.Options()
        tcp.noDelay = true
        let params = NWParameters(tls: tls, tcp: tcp)
        params.requiredInterfaceType = .wifi
        let socket = NWConnection(host: endpoint.host, port: port, using: params)
        let session = Session(id: id, endpoint: endpoint, socket: socket, opening: call)
        sessions[id] = session
        socket.stateUpdateHandler = { [weak self, weak session] state in
            guard let self, let session, self.sessions[id] === session else { return }
            switch state {
            case .ready:
                guard let opening = session.opening else { return }
                guard let path = session.socket.currentPath, session.endpoint.isOnLink(path) else {
                    self.finish(session, error: "lan_not_on_link")
                    return
                }
                session.opening = nil
                opening.resolve()
                self.readHeader(session)
            case .failed, .cancelled:
                self.finish(session, error: "lan_disconnected")
            case .waiting where session.opening == nil:
                self.finish(session, error: "lan_not_on_link")
            default:
                break
            }
        }
        socket.pathUpdateHandler = { [weak self, weak session] path in
            guard let self, let session, self.sessions[id] === session, session.opening == nil else { return }
            if !session.endpoint.isOnLink(path) { self.finish(session, error: "lan_not_on_link") }
        }
        queue.asyncAfter(deadline: .now() + Self.openTimeout) { [weak self, weak session] in
            guard let self, let session, self.sessions[id] === session, session.opening != nil else { return }
            self.finish(session, error: "lan_connect_timeout")
        }
        socket.start(queue: queue)
    }

    @objc func send(_ call: CAPPluginCall) {
        guard let id = call.getString("id"), let data = call.getString("data"),
              let frame = PairlinkLANFrame.encode(data) else {
            call.reject("lan_frame_invalid")
            return
        }
        queue.async {
            guard let session = self.sessions[id], session.opening == nil else {
                call.reject("lan_disconnected")
                return
            }
            guard session.writes.count < Self.maxWrites else {
                call.reject("lan_write_overflow")
                self.finish(session, error: "lan_write_overflow")
                return
            }
            session.writes.append(Write(call: call, frame: frame))
            if session.writes.count == 1 { self.writeNext(session) }
        }
    }

    @objc func close(_ call: CAPPluginCall) {
        queue.async {
            if let id = call.getString("id"), let session = self.sessions[id] {
                self.finish(session, error: "lan_closed", notify: false)
            }
            call.resolve()
        }
    }

    func invalidate() {
        queue.async {
            for session in Array(self.sessions.values) {
                self.finish(session, error: "lan_closed", notify: false)
            }
        }
    }

    private func readHeader(_ session: Session) {
        receive(session, length: PairlinkLANFrame.headerSize) { [weak self, weak session] header, ended in
            guard let self, let session else { return }
            guard !ended, let length = PairlinkLANFrame.payloadSize(header) else {
                self.finish(session, error: "lan_frame_invalid")
                return
            }
            self.receive(session, length: length) { [weak self, weak session] body, ended in
                guard let self, let session else { return }
                let data = body.base64EncodedString()
                // Advance only after the main queue has submitted this event to the bridge.
                DispatchQueue.main.async {
                    self.notifyListeners("frame", data: ["id": session.id, "data": data])
                    self.queue.async {
                        guard self.sessions[session.id] === session else { return }
                        if ended { self.finish(session, error: "lan_disconnected") }
                        else { self.readHeader(session) }
                    }
                }
            }
        }
    }

    private func receive(_ session: Session, length: Int, collected: Data = Data(),
                         then: @escaping (Data, Bool) -> Void) {
        let remaining = length - collected.count
        session.socket.receive(minimumIncompleteLength: 1, maximumLength: remaining) { [weak self, weak session] bytes, _, ended, error in
            guard let self, let session, self.sessions[session.id] === session else { return }
            guard let bytes, !bytes.isEmpty else {
                self.finish(session, error: "lan_disconnected")
                return
            }
            var received = collected
            received.append(bytes)
            if received.count == length {
                then(received, ended || error != nil)
            } else if ended || error != nil {
                self.finish(session, error: "lan_disconnected")
            } else {
                self.receive(session, length: length, collected: received, then: then)
            }
        }
    }

    private func writeNext(_ session: Session) {
        guard let write = session.writes.first else { return }
        queue.asyncAfter(deadline: .now() + Self.writeTimeout) { [weak self, weak session, weak write] in
            guard let self, let session, let write, self.sessions[session.id] === session,
                  session.writes.first === write else { return }
            self.finish(session, error: "lan_write_timeout")
        }
        session.socket.send(content: write.frame, completion: .contentProcessed { [weak self, weak session, weak write] error in
            guard let self, let session, let write, self.sessions[session.id] === session else { return }
            guard error == nil else {
                self.finish(session, error: "lan_disconnected")
                return
            }
            session.writes.removeFirst()
            write.call.resolve()
            self.writeNext(session)
        })
    }

    private func finish(_ session: Session, error: String, notify: Bool = true) {
        guard sessions[session.id] === session else { return }
        sessions.removeValue(forKey: session.id)
        let wasReady = session.opening == nil
        session.opening?.reject(error)
        session.opening = nil
        for write in session.writes { write.call.reject(error) }
        session.writes.removeAll()
        session.socket.stateUpdateHandler = nil
        session.socket.pathUpdateHandler = nil
        session.socket.cancel()
        if notify && wasReady {
            DispatchQueue.main.async { self.notifyListeners("closed", data: ["id": session.id]) }
        }
    }
}

private struct LANEndpoint {
    let host: NWEndpoint.Host
    let bytes: Data

    init?(_ host: String) {
        if let v4 = IPv4Address(host) {
            let bytes = Array(v4.rawValue)
            switch (bytes[0], bytes[1]) {
            case (10, _), (172, 16...31), (192, 168), (169, 254):
                self.host = .ipv4(v4)
                self.bytes = v4.rawValue
            default:
                return nil
            }
        } else if let v6 = IPv6Address(host), !host.contains("%"), let first = v6.rawValue.first, first & 0xfe == 0xfc {
            self.host = .ipv6(v6)
            self.bytes = v6.rawValue
        } else {
            return nil
        }
    }

    func isOnLink(_ path: NWPath? = nil) -> Bool {
        let names = path.map { Set($0.availableInterfaces.filter { $0.type == .wifi }.map(\.name)) }
        if let path, !path.usesInterfaceType(.wifi) { return false }
        var ifaddr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ifaddr) == 0, let first = ifaddr else { return false }
        defer { freeifaddrs(ifaddr) }
        var next: UnsafeMutablePointer<ifaddrs>? = first
        while let current = next {
            let entry = current.pointee
            next = entry.ifa_next
            let flags = Int32(bitPattern: entry.ifa_flags)
            guard flags & IFF_UP != 0, flags & IFF_LOOPBACK == 0,
                  names?.contains(String(cString: entry.ifa_name)) != false,
                  let address = entry.ifa_addr, let mask = entry.ifa_netmask,
                  let local = Self.addressBytes(address), let prefix = Self.addressBytes(mask),
                  local.count == bytes.count, prefix.count == bytes.count,
                  prefix.contains(where: { $0 != 0 }),
                  zip(zip(bytes, local), prefix).allSatisfy({ ($0.0.0 ^ $0.0.1) & $0.1 == 0 }) else { continue }
            return true
        }
        return false
    }

    private static func addressBytes(_ raw: UnsafePointer<sockaddr>) -> Data? {
        switch Int32(raw.pointee.sa_family) {
        case AF_INET:
            var address = raw.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { $0.pointee.sin_addr }
            return Data(bytes: &address, count: MemoryLayout<in_addr>.size)
        case AF_INET6:
            var address = raw.withMemoryRebound(to: sockaddr_in6.self, capacity: 1) { $0.pointee.sin6_addr }
            return Data(bytes: &address, count: MemoryLayout<in6_addr>.size)
        default:
            return nil
        }
    }
}
