import Foundation

/// The delegate queue and all state transitions run on main. The only
/// credential used by this socket is the one-call ticket.
final class RealtimeSocket: NSObject, URLSessionWebSocketDelegate, @unchecked Sendable {
    private var session: URLSession?
    private var socket: URLSessionWebSocketTask?
    private let model: String
    private var pending = 0
    private var count = 0
    private var started = false
    private var turn = RealtimeWire()
    private let audio = RealtimeAudio()
    private(set) var live = false
    private(set) var caption = ""
    private(set) var listening = false
    private let instructions: String?
    private let tools: [Any]
    var onLive: ((Bool) -> Void)?
    var onFunction: (([String: String]) -> Void)?
    var onState: (([String: Any]) -> Void)?
    var onEnd: ((String) -> Void)?

    init(model: String, instructions: String?, tools: [Any]) {
        self.model = model
        self.instructions = instructions
        self.tools = tools
    }

    func connect(_ request: URLRequest) {
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        config.httpCookieStorage = nil
        config.urlCredentialStorage = nil
        config.urlCache = nil
        let manager = URLSession(configuration: config, delegate: self, delegateQueue: .main)
        let task = manager.webSocketTask(with: request)
        task.maximumMessageSize = 1536 * 1024
        session = manager
        socket = task
        task.resume()
        receive()
    }

    private func receive() {
        socket?.receive { [weak self] result in
            guard let self = self, let task = self.socket else { return }
            switch result {
            case .success(.string(let text)):
                self.handle(text)
                self.receive()
            default:
                self.didEnd(task)
            }
        }
    }

    private func send(_ event: [String: Any]) {
        guard let task = socket, let data = try? JSONSerialization.data(withJSONObject: event, options: .withoutEscapingSlashes),
              let text = String(data: data, encoding: .utf8) else { return }
        let bytes = data.count
        guard pending + bytes <= 2 * 1024 * 1024 else { onEnd?("slow"); return }
        pending += bytes
        task.send(.string(text)) { [weak self] error in
            guard let self = self, self.socket != nil else { return }
            self.pending -= bytes
            if error != nil { self.onEnd?("connection") }
        }
    }

    private func handle(_ text: String) {
        guard let event = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
              let name = event["type"] as? String else { onEnd?("connection"); return }
        if name == "session.created" || name == "session.updated" {
            guard let info = event["session"] as? [String: Any], info["model"] as? String == model else {
                onEnd?("access")
                return
            }
            if !started && name == "session.created" {
                started = true
                let format: [String: Any] = ["format": ["type": "audio/pcm", "rate": 24000]]
                var config: [String: Any] = ["type": "realtime", "output_modalities": ["audio"],
                                             "audio": ["input": format, "output": format]]
                config["instructions"] = instructions
                if !tools.isEmpty && turn.negotiate(info) {
                    config["tools"] = tools
                    config["tool_choice"] = "auto"
                }
                send(["type": "session.update", "session": config])
            } else if started && !live && name == "session.updated" {
                audio.send = { [weak self] data, level in self?.append(data, level: level) }
                audio.fail = { [weak self] in self?.onEnd?("microphone") }
                do { try audio.start() } catch { onEnd?("microphone"); return }
                live = true
                onLive?(turn.enabled)
            } else { onEnd?("connection") }
            return
        }
        if name == "error" { onEnd?("connection"); return }
        guard live else { return }
        let response = event["response"] as? [String: Any]
        let id = event["response_id"] as? String ?? response?["id"] as? String ?? ""
        switch name {
        case "input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped":
            listening = name.hasSuffix("_started")
            if listening { interrupt() }
            onState?(["listening": listening])
        case "response.created":
            turn.created(id)
            caption = ""
            onState?(["caption": caption])
        case "response.output_audio.delta":
            guard turn.accepts(id), let delta = event["delta"] as? String, let data = Data(base64Encoded: delta) else { return }
            do { try audio.play(data) } catch { onEnd?("slow") }
        case "response.output_audio_transcript.delta":
            if turn.accepts(id), let delta = event["delta"] as? String {
                caption = String((caption + delta).suffix(1200))
                onState?(["caption": caption])
            }
        case "response.done":
            let status = response?["status"] as? String
            if status == "cancelled" && turn.accepts(id) { audio.interrupt() }
            if status == "failed" { onEnd?("connection") }
            if let response = response {
                for call in turn.functions(response) { onFunction?(call) }
            }
            turn.done(id)
        default: break
        }
    }

    private func append(_ data: Data, level: Double) {
        guard live else { return }
        send(["type": "input_audio_buffer.append", "audio": data.base64EncodedString()])
        count += 1
        if count % 2 == 0 { onState?(["level": level, "speaking": audio.speaking]) }
    }

    func mute(_ muted: Bool) { audio.muted = muted }

    func interrupt() {
        audio.interrupt()
        onState?(["speaking": false])
        if let id = turn.interrupt() { send(["type": "response.cancel", "response_id": id]) }
    }

    func toolResult(_ key: String, output: String) -> Bool {
        guard live, turn.consume(key, output) else { return false }
        send(["type": "conversation.item.create", "item": ["type": "function_call_output", "call_id": key, "output": output]])
        send(["type": "response.create"])
        return true
    }

    func image(_ url: String) {
        guard live, pending < 384000, url.utf8.count <= 1398100, url.hasPrefix("data:image/jpeg;base64,") else { return }
        let item: [String: Any] = ["type": "message", "role": "user", "content": [["type": "input_image", "image_url": url]]]
        send(["type": "conversation.item.create", "item": item])
    }

    func close() {
        live = false
        socket?.cancel(with: .normalClosure, reason: nil)
        socket = nil
        session?.invalidateAndCancel()
        session = nil
        onEnd = nil
        onState = nil
        onLive = nil
        onFunction = nil
        audio.stop()
    }

    private func didEnd(_ task: URLSessionWebSocketTask) {
        guard task === socket else { return }
        let status = (task.response as? HTTPURLResponse)?.statusCode
        let access = status == 401 || status == 403 || task.closeCode == .policyViolation
        onEnd?(access ? "access" : task.closeCode == .normalClosure ? "ended" : "connection")
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }

    func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask, didOpenWithProtocol protocol: String?) {}

    func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask,
                    didCloseWith closeCode: URLSessionWebSocketTask.CloseCode, reason: Data?) { didEnd(webSocketTask) }
}
