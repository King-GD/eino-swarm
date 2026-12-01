import Capacitor
import Foundation
import Network

/// The system media loader reads HTTP byte ranges. Only the app page holds
/// the paired connection; the listener forwards requests for its random URL.
@objc(LoopbackMediaPlugin)
final class LoopbackMediaPlugin: CAPPlugin, CAPBridgedPlugin {
    let identifier = "LoopbackMediaPlugin"
    let jsName = "LoopbackMedia"
    let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "open", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "write", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "close", returnType: CAPPluginReturnPromise),
    ]

    private static let host = "127.0.0.1"
    private let queue = DispatchQueue(label: "zwai.media.loopback")
    private var session: Session?

    private final class Session {
        let listener: NWListener
        let token: String
        var opening: CAPPluginCall?
        var clients: [String: Client] = [:]

        init(listener: NWListener, token: String, opening: CAPPluginCall) {
            self.listener = listener
            self.token = token
            self.opening = opening
        }
    }

    private final class Client {
        let id = UUID().uuidString
        let socket: NWConnection
        let timer: DispatchSourceTimer
        var header = Data()
        var announced = false
        var sending = false

        init(_ socket: NWConnection, queue: DispatchQueue) {
            self.socket = socket
            timer = DispatchSource.makeTimerSource(queue: queue)
        }
    }

    @objc func open(_ call: CAPPluginCall) {
        guard let token = call.getString("token"), token.range(of: "^[0-9a-f]{32}$", options: .regularExpression) != nil else {
            call.reject("Invalid media token")
            return
        }
        queue.async {
            self.stopSession()
            do {
                let params = NWParameters.tcp
                params.requiredLocalEndpoint = .hostPort(host: NWEndpoint.Host(Self.host), port: .any)
                let listener = try NWListener(using: params)
                let session = Session(listener: listener, token: token, opening: call)
                self.session = session
                listener.stateUpdateHandler = { [weak self, weak session] state in
                    guard let self, let session, self.session === session else { return }
                    switch state {
                    case .ready:
                        guard let port = session.listener.port else {
                            self.stopSession()
                            return
                        }
                        session.opening?.resolve(["url": "http://\(Self.host):\(port.rawValue)/\(token)"])
                        session.opening = nil
                    case .failed, .cancelled: self.stopSession()
                    default: break
                    }
                }
                listener.newConnectionHandler = { [weak self, weak session] socket in
                    guard let self, let session, self.session === session, session.clients.count < 8 else {
                        socket.cancel()
                        return
                    }
                    self.accept(socket, in: session)
                }
                listener.start(queue: self.queue)
            } catch {
                call.reject("Could not start media listener")
            }
        }
    }

    private func accept(_ socket: NWConnection, in session: Session) {
        let client = Client(socket, queue: queue)
        session.clients[client.id] = client
        client.timer.setEventHandler { [weak self, weak session, weak client] in
            guard let session, let client else { return }
            self?.finish(client, in: session)
        }
        client.timer.schedule(deadline: .now() + 5)
        client.timer.resume()
        socket.stateUpdateHandler = { [weak self, weak session, weak client] state in
            guard let session, let client else { return }
            switch state {
            case .failed, .cancelled: self?.finish(client, in: session)
            default: break
            }
        }
        socket.start(queue: queue)
        receive(client, in: session)
    }

    private func receive(_ client: Client, in session: Session) {
        client.socket.receive(minimumIncompleteLength: 1, maximumLength: 8192) { [weak self, weak session, weak client] bytes, _, ended, error in
            guard let self, let session, let client, session.clients[client.id] === client else { return }
            guard !client.announced, error == nil, let bytes else {
                self.finish(client, in: session)
                return
            }
            client.header.append(bytes)
            if client.header.count <= 8192, let end = client.header.range(of: Data([13, 10, 13, 10])),
               let headers = String(data: client.header[..<end.lowerBound], encoding: .ascii) {
                client.header = Data()
                client.announced = true
                client.timer.schedule(deadline: .now() + 35)
                self.emit("mediaRequest", in: session, client: client, headers: headers)
                if !ended { self.receive(client, in: session) }
            } else if !ended && client.header.count < 8192 {
                self.receive(client, in: session)
            } else {
                self.finish(client, in: session)
            }
        }
    }

    @objc func write(_ call: CAPPluginCall) {
        queue.async {
            guard let session = self.session, session.token == call.getString("token"),
                  let id = call.getString("id"), let client = session.clients[id], client.announced, !client.sending,
                  let encoded = call.getString("data"), encoded.utf8.count <= 64 * 1024,
                  let bytes = Data(base64Encoded: encoded) else {
                call.reject("Media socket is closed or write is invalid")
                return
            }
            let end = call.getBool("end") ?? false
            client.sending = true
            client.timer.schedule(deadline: .now() + 35)
            client.socket.send(content: bytes.isEmpty ? nil : bytes, contentContext: end ? .finalMessage : .defaultMessage,
                               isComplete: true, completion: .contentProcessed { error in
                client.sending = false
                if error != nil || end { self.finish(client, in: session, notify: !end || error != nil) }
                if error == nil { call.resolve() } else { call.reject("Media socket disconnected") }
            })
        }
    }

    @objc func close(_ call: CAPPluginCall) {
        queue.async {
            if self.session?.token == call.getString("token") { self.stopSession() }
            call.resolve()
        }
    }

    func invalidate() {
        queue.async { self.stopSession() }
    }

    private func stopSession() {
        guard let session else { return }
        self.session = nil
        session.opening?.reject("Media listener closed")
        session.opening = nil
        session.listener.cancel()
        for client in Array(session.clients.values) { finish(client, in: session) }
    }

    private func finish(_ client: Client, in session: Session, notify: Bool = true) {
        guard session.clients.removeValue(forKey: client.id) != nil else { return }
        client.timer.cancel()
        client.socket.cancel()
        if client.announced && notify { emit("mediaClosed", in: session, client: client) }
    }

    private func emit(_ event: String, in session: Session, client: Client, headers: String? = nil) {
        var data = ["token": session.token, "id": client.id]
        if let headers { data["headers"] = headers }
        DispatchQueue.main.async { [weak self] in self?.notifyListeners(event, data: data) }
    }
}
