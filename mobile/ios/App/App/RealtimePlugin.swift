import AVFoundation
import Capacitor
import UIKit

@objc(RealtimePlugin)
public final class RealtimePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "RealtimePlugin"
    public let jsName = "Realtime"
    public let pluginMethods: [CAPPluginMethod] = [
        "prepare", "connect", "heartbeat", "mute", "interrupt", "toolResult", "image",
        "startScreen", "frame", "stopScreen", "close"
    ].map { CAPPluginMethod(name: $0, returnType: CAPPluginReturnPromise) }

    private var current: String?
    private var socket: RealtimeSocket?
    private var lastHeartbeat: TimeInterval = 0
    private var timer: Timer?
    private var screen: RealtimeScreen?
    private var picker: CAPPluginCall?
    private var latest: String?
    private var startedPicking: TimeInterval = 0
    private var background = false
    private var now: TimeInterval { ProcessInfo.processInfo.systemUptime }

    public override func load() {
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(didLeave), name: UIApplication.didEnterBackgroundNotification, object: nil)
        center.addObserver(self, selector: #selector(didReturn), name: UIApplication.willEnterForegroundNotification, object: nil)
        center.addObserver(self, selector: #selector(audioInterrupted(_:)), name: AVAudioSession.interruptionNotification, object: nil)
        center.addObserver(self, selector: #selector(audioLost), name: AVAudioSession.mediaServicesWereResetNotification, object: nil)
    }

    private func owns(_ call: CAPPluginCall) -> Bool {
        current != nil && current == call.getString("id")
    }

    @objc func prepare(_ call: CAPPluginCall) {
        DispatchQueue.main.async { [self] in
            guard let id = call.getString("id"), id.utf8.count == 32,
                  id.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil,
                  self.current == nil, !self.background else { call.reject("connection"); return }
            self.current = id
            let granted: (Bool) -> Void = { [weak self] allowed in
                DispatchQueue.main.async {
                    guard let self = self, self.owns(call) else { call.reject("ended"); return }
                    guard allowed, !self.background else {
                        self.end()
                        call.reject("permission")
                        return
                    }
                    self.lastHeartbeat = self.now
                    self.timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in self?.tick() }
                    call.resolve()
                }
            }
            if #available(iOS 17, *) { AVAudioApplication.requestRecordPermission(completionHandler: granted) }
            else { AVAudioSession.sharedInstance().requestRecordPermission(granted) }
        }
    }

    @objc func connect(_ call: CAPPluginCall) {
        DispatchQueue.main.async { [self] in
            guard self.owns(call), self.socket == nil, self.timer != nil, !self.background,
                  let model = call.getString("model"), let url = call.getString("url"), let ticket = call.getString("ticket"),
                  let request = RealtimeWire.request(url, ticket: ticket, model: model) else { call.reject("access"); return }
            let socket = RealtimeSocket(model: model, instructions: call.getString("instructions"), tools: call.getArray("tools") ?? [])
            self.socket = socket
            socket.onEnd = { [weak self] reason in self?.end(reason) }
            socket.onState = { [weak self] state in
                if self?.background == false { self?.emit("state", state) }
            }
            socket.onLive = { [weak self] enabled in self?.emit("live", ["toolsEnabled": enabled]) }
            socket.onFunction = { [weak self] item in self?.emit("function", item) }
            socket.connect(request)
            call.resolve()
        }
    }

    private func active(_ call: CAPPluginCall, _ action: @escaping (RealtimeSocket) -> Void) {
        DispatchQueue.main.async {
            guard self.owns(call), let socket = self.socket, socket.live else { call.reject("ended"); return }
            action(socket)
        }
    }

    @objc func heartbeat(_ call: CAPPluginCall) {
        DispatchQueue.main.async {
            guard self.owns(call) else { call.reject("ended"); return }
            self.lastHeartbeat = self.now
            call.resolve()
        }
    }

    @objc func mute(_ call: CAPPluginCall) {
        active(call) { socket in socket.mute(call.getBool("muted") ?? true); call.resolve() }
    }

    @objc func interrupt(_ call: CAPPluginCall) {
        active(call) { socket in socket.interrupt(); call.resolve() }
    }

    @objc func toolResult(_ call: CAPPluginCall) {
        active(call) { socket in
            guard let key = call.getString("callId"), let output = call.getString("output"),
                  socket.toolResult(key, output: output) else { call.reject("access"); return }
            call.resolve()
        }
    }

    @objc func image(_ call: CAPPluginCall) {
        active(call) { socket in
            if !self.background, let image = call.getString("image") { socket.image(image) }
            call.resolve()
        }
    }

    @objc func startScreen(_ call: CAPPluginCall) {
        active(call) { [self] _ in
            guard self.screen == nil, !self.background, let host = self.bridge?.viewController,
                  host.presentedViewController == nil else { call.reject("media"); return }
            self.picker = call
            self.startedPicking = self.now
            let source = systemScreenShare()
            self.screen = source
            source.update = { [weak self, weak source] data in
                guard let self = self, let source = source, self.screen === source else { return }
                self.latest = data.map { "data:image/jpeg;base64," + $0.base64EncodedString() }
                if let request = self.picker, self.latest != nil {
                    self.picker = nil
                    request.resolve()
                }
            }
            source.ended = { [weak self, weak source] in
                guard let self = self, let source = source, self.screen === source else { return }
                let shared = self.picker == nil
                self.stopSharing()
                if self.background { self.end("ended") }
                else if shared { self.emit("screenEnded") }
            }
            source.present(from: host)
        }
    }

    @objc func frame(_ call: CAPPluginCall) {
        active(call) { _ in
            guard self.screen != nil else { call.reject("media"); return }
            if let image = self.latest, !self.background { call.resolve(["image": image]) }
            else { call.resolve() }
        }
    }

    @objc func stopScreen(_ call: CAPPluginCall) {
        DispatchQueue.main.async {
            if self.owns(call) {
                self.stopSharing()
                if self.background { self.end("ended") }
            }
            call.resolve()
        }
    }

    private func stopSharing() {
        picker?.reject("media")
        picker = nil
        screen?.stop()
        screen = nil
        latest = nil
    }

    @objc func close(_ call: CAPPluginCall) {
        DispatchQueue.main.async {
            if self.owns(call) { self.end() }
            call.resolve()
        }
    }

    private func emit(_ name: String, _ fields: [String: Any] = [:]) {
        guard let id = current else { return }
        var event = fields
        event["id"] = id
        event["type"] = name
        notifyListeners("call", data: event)
    }

    private func tick() {
        if picker != nil && now - startedPicking > 90 { stopSharing() }
        if background {
            guard screen != nil, picker == nil else { end("ended"); return }
            if let frame = latest { socket?.image(frame) }
        } else if picker == nil && now - lastHeartbeat > 15 { end("ended") }
    }

    @objc private func didLeave() {
        background = true
        if screen == nil || picker != nil { end("ended") }
        else { emit("background") }
    }

    @objc private func didReturn() {
        lastHeartbeat = now
        background = false
        if let socket = socket, socket.live { emit("state", ["caption": socket.caption, "listening": socket.listening]) }
    }

    @objc private func audioInterrupted(_ note: Notification) {
        if let type = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt,
           type == AVAudioSession.InterruptionType.began.rawValue { audioLost() }
    }
    @objc private func audioLost() { DispatchQueue.main.async { [weak self] in self?.end("microphone") } }

    private func end(_ reason: String? = nil) {
        if let reason = reason { emit("ended", ["error": reason]) }
        timer?.invalidate()
        timer = nil
        stopSharing()
        socket?.close()
        socket = nil
        current = nil
    }

    func invalidate() {
        NotificationCenter.default.removeObserver(self)
        end()
    }
}
