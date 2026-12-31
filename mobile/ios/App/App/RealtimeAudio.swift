import AVFoundation
import Foundation

/// One duplex audio graph. The microphone tap never waits for a response or
/// for the player node. The converter retains its resampling state across taps.
final class RealtimeAudio {
    enum Failure: Error { case device }
    private let engine = AVAudioEngine()
    private let player = AVAudioPlayerNode()
    private let playback = AVAudioFormat(standardFormatWithSampleRate: 24000, channels: 1)!
    private var generation = 0
    private var queued = 0
    private var tapped = false
    private var active = false
    var muted = false
    var speaking: Bool { queued > 0 }
    var send: ((Data, Double) -> Void)?
    var fail: (() -> Void)?

    func start() throws {
        let session = AVAudioSession.sharedInstance()
        #if compiler(>=6.2)
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.defaultToSpeaker, .allowBluetoothHFP])
        #else
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.defaultToSpeaker, .allowBluetooth])
        #endif
        try session.setPreferredIOBufferDuration(0.02)
        try session.setActive(true)
        active = true
        let input = engine.inputNode
        #if !targetEnvironment(simulator)
        try input.setVoiceProcessingEnabled(true)
        #endif
        engine.attach(player)
        engine.connect(player, to: engine.mainMixerNode, format: playback)
        let source = input.outputFormat(forBus: 0)
        guard source.sampleRate > 0, source.channelCount > 0 else { throw Failure.device }
        let encoder = try RealtimeEncoder(source: source)
        input.installTap(onBus: 0, bufferSize: 1024, format: source) { [weak self] buffer, _ in
            do {
                try encoder.append(buffer) { data, level in
                    DispatchQueue.main.async { [weak self] in
                        guard let self = self, self.active else { return }
                        self.send?(self.muted ? Data(count: 4800) : data, self.muted ? 0 : level)
                    }
                }
            } catch {
                DispatchQueue.main.async { [weak self] in self?.fail?() }
            }
        }
        tapped = true
        engine.prepare()
        try engine.start()
        player.play()
    }

    func play(_ data: Data) throws {
        let count = data.count / 2
        guard active, count > 0, count * 2 == data.count, queued + count <= 144000,
              let pcm = AVAudioPCMBuffer(pcmFormat: playback, frameCapacity: AVAudioFrameCount(count)),
              let out = pcm.floatChannelData?[0] else { throw Failure.device }
        pcm.frameLength = AVAudioFrameCount(count)
        data.withUnsafeBytes { raw in
            for index in 0..<count {
                let word = UInt16(raw[index * 2]) | (UInt16(raw[index * 2 + 1]) << 8)
                out[index] = Float(Int16(bitPattern: word)) / 32768
            }
        }
        let turn = generation
        queued += count
        player.scheduleBuffer(pcm, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            DispatchQueue.main.async { [weak self] in
                if self?.generation == turn { self?.queued -= count }
            }
        }
    }

    func interrupt() {
        generation += 1
        queued = 0
        guard active && engine.isRunning else { return }
        player.stop()
        player.play()
    }

    func stop() {
        guard active else { return }
        active = false
        generation += 1
        if tapped { engine.inputNode.removeTap(onBus: 0) }
        player.stop()
        engine.stop()
        send = nil
        fail = nil
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}

private final class RealtimeEncoder {
    private let destination: AVAudioFormat
    private let converter: AVAudioConverter
    private var pending = Data()

    init(source: AVAudioFormat) throws {
        guard let output = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 24000, channels: 1, interleaved: false),
              let converter = AVAudioConverter(from: source, to: output) else { throw RealtimeAudio.Failure.device }
        self.destination = output
        self.converter = converter
    }

    func append(_ source: AVAudioPCMBuffer, emit: (Data, Double) -> Void) throws {
        let length = ceil(Double(source.frameLength) * 24000 / source.format.sampleRate) + 128
        guard let output = AVAudioPCMBuffer(pcmFormat: destination, frameCapacity: AVAudioFrameCount(length)) else {
            throw RealtimeAudio.Failure.device
        }
        var error: NSError?
        var used = false
        let status = converter.convert(to: output, error: &error) { _, flag in
            if used { flag.pointee = .noDataNow; return nil }
            used = true
            flag.pointee = .haveData
            return source
        }
        guard status != .error, let words = output.int16ChannelData?[0] else { throw RealtimeAudio.Failure.device }
        pending.append(Data(bytes: words, count: Int(output.frameLength) * 2))
        while pending.count >= 4800 {
            let data = Data(pending.prefix(4800))
            pending.removeFirst(4800)
            let power = data.withUnsafeBytes { raw -> Double in
                raw.bindMemory(to: Int16.self).reduce(0.0) { $0 + Double($1) * Double($1) }
            }
            emit(data, min(1, sqrt(power / 2400.0) / 6553.6))
        }
    }
}
