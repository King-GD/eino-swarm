import { CallFunctions, type ToolTask, type VoiceOffer, type ToolRunner } from "./realtime-functions"
import { PlaybackInput, type SpeechDetectorFactory } from "./realtime-echo"
import { LiveTranscript, messageText, type CallEvent, type Line } from "./realtime-transcript"
import { audioLevel, connectMic, PCMEncoder, Playback } from "./realtime-audio"
import { VideoInputs, type ScreenCapture, type VideoState } from "./realtime-video"

export type CallModel = { id: string; source: string; model: string; configurable: boolean }
export type Ticket = VoiceOffer & { url: string; value: string; expires_at: number; instructions?: string }
export type CallError = "instructions" | "permission" | "microphone" | "connection" | "slow" | "access" | "device" | "ended" | "media"
export type CallState = VideoState & {
  phase: "ready" | "connecting" | "live" | "stopped"
  startedAt?: number
  muted: boolean
  speaking: boolean
  listening: boolean
  level: number
  caption: string
  lines?: Line[]
  outputLevel?: number
  silent?: boolean
  microphoneLabel?: string
  error?: CallError
  task?: ToolTask
  functionsEnabled?: boolean
}

export const initialCall: CallState = {
  phase: "ready", muted: false, speaking: false, listening: false, level: 0, caption: "",
  camera: false, screen: false, facing: "user",
}

export function validateTicket(ticket: Ticket, model: string) {
  const url = new URL(ticket.url)
  if ((url.protocol !== "wss:" && !(url.protocol === "ws:" && ["127.0.0.1", "[::1]", "localhost"].includes(url.hostname))) ||
    url.hash || url.username || url.password ||
    !["/v1/realtime", "/client/desktop/v1/realtime", "/client/models/v1/gateway/realtime"].includes(url.pathname) ||
    [...url.searchParams].length !== 1 || url.searchParams.get("model") !== model ||
    !/^ek_[a-f0-9]{64}$/.test(ticket.value) || !Number.isSafeInteger(ticket.expires_at) || ticket.expires_at <= 0) throw new Error("ticket")
  return ticket
}

export type IssueTicket = (signal: AbortSignal) => Promise<Ticket>

export type NativeEvent =
  | { type: "live"; toolsEnabled?: boolean }
  | { type: "function"; name: string; call_id: string; arguments: string }
  | { type: "screenEnded" | "background" }
  | { type: "ended"; error?: CallError }
  | { type: "state"; speaking?: boolean; listening?: boolean; level?: number; caption?: string }

export type NativeDuplex = {
  screen: ScreenCapture
  prepare: (listen: (event: NativeEvent) => void) => Promise<void>
  connect: (ticket: Ticket, model: string) => Promise<void>
  toolResult: (callId: string, output: string) => Promise<void>
  image: (url: string) => Promise<void>
  interrupt: () => Promise<void>
  mute: (muted: boolean) => Promise<void>
  close: () => void
}

export class RealtimeCall {
  readonly functions?: CallFunctions
  readonly video: VideoInputs
  private readonly controller = new AbortController()
  private state = initialCall
  private context?: AudioContext
  private microphone?: MediaStream
  private encoder?: PCMEncoder
  private playback?: Playback
  private socket?: WebSocket
  private response?: string
  private discarded?: string
  private timeout?: number
  private frameTimer?: number
  private nextMeter = 0
  private readonly transcript = new LiveTranscript(lines => this.update({ lines }))
  private captionId = ""

  showText(visible: boolean) {
    if (visible) {
      this.transcript.enable()
      if (this.state.caption && this.captionId) this.transcript.answer(this.captionId, this.state.caption, true)
    } else this.transcript.disable()
  }

  private replaceSource?: (stream: MediaStream) => void
  private signalCheckStarted = 0
  private receivedSignal = false
  private silenceTimer?: number
  private micGeneration = 0

  constructor(private readonly notify: (state: CallState) => void, screen?: ScreenCapture, private readonly native?: NativeDuplex,
    private readonly createSpeechDetector?: SpeechDetectorFactory, run?: ToolRunner) {
    if (run) this.functions = new CallFunctions(run, event => {
      if (!native) return this.send(event)
      // Native sockets send the result and response.create together.
      if (event.type === "conversation.item.create") {
        void native.toolResult(event.item.call_id, event.item.output).catch(() => this.stop("connection"))
      }
    }, task => this.update({ task }), this.controller.signal)
    this.video = new VideoInputs(change => this.update(change), native?.screen ?? screen)
  }

  get stopped() { return this.controller.signal.aborted }

  private update(change: Partial<CallState>) {
    if (this.controller.signal.aborted) return
    this.state = { ...this.state, ...change }
    this.notify(this.state)
  }

  private async acquireMic(deviceId: string) {
    const stream = await navigator.mediaDevices.getUserMedia({
      video: false, audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true,
        ...(deviceId && { deviceId: { exact: deviceId } }) },
    })
    const track = stream.getAudioTracks()[0]
    if (this.controller.signal.aborted || !track || track.readyState === "ended") {
      stream.getTracks().forEach(t => t.stop())
      throw new Error("microphone")
    }
    return stream
  }

  private installMic(stream: MediaStream) {
    const previous = this.microphone
    const track = stream.getAudioTracks()[0]
    track.enabled = !this.state.muted
    this.replaceSource?.(stream)
    this.microphone = stream
    track.onended = () => { if (stream === this.microphone) this.stop("microphone") }
    previous?.getTracks().forEach(t => { t.onended = null; t.stop() })
    this.encoder?.silence()
    this.signalCheckStarted = performance.now()
    this.receivedSignal = false
    this.update({ microphoneLabel: track.label, level: 0, silent: false })
  }

  async switchMicrophone(deviceId: string) {
    if (this.state.phase !== "live" || !this.replaceSource) return false
    const generation = ++this.micGeneration
    const stream = await this.acquireMic(deviceId)
    try {
      if (generation !== this.micGeneration || this.controller.signal.aborted) return false
      this.installMic(stream)
      return true
    } finally {
      if (stream !== this.microphone) stream.getTracks().forEach(track => track.stop())
    }
  }

  async start(model: string, issue: IssueTicket, deviceId = "", desktop = false) {
    const { signal } = this.controller
    if (signal.aborted || this.state.phase !== "ready") return
    this.update({ phase: "connecting" })
    if (this.native) return this.startNative(this.native, model, issue)
    if (!navigator.mediaDevices?.getUserMedia || typeof AudioContext !== "function") return this.stop("device")
    let stage: CallError = "microphone"
    try {
      // Start both inside the user gesture, before fetching a short-lived key.
      const context = this.context = new AudioContext({ latencyHint: "interactive" })
      const resumed = context.resume().then(() => true, () => false)
      const mic = await this.acquireMic(deviceId)
      if (signal.aborted) { mic.getTracks().forEach(t => t.stop()); return }
      this.installMic(mic)
      if (!await resumed) throw new Error("audio_context")
      if (signal.aborted) return
      const input = desktop ? new PlaybackInput(this.createSpeechDetector?.(signal)) : undefined
      this.playback = new Playback(context, speaking => this.update({ speaking }), input)
      const encoder = this.encoder = new PCMEncoder(context.sampleRate, audio => {
        this.send({ type: "input_audio_buffer.append", audio })
      }, desktop ? this.playback : undefined)
      this.replaceSource = await connectMic(context, mic, (data, end) => {
        if (this.state.phase !== "live" || signal.aborted) return
        encoder.push(data, this.state.muted, end)
        if (desktop && !this.receivedSignal && !this.state.muted && data.some(v => Math.abs(v) >= 1 / 32768)) {
          this.receivedSignal = true
          if (this.state.silent) this.update({ silent: false })
        }
        if (performance.now() >= this.nextMeter) {
          this.nextMeter = performance.now() + 100
          this.update({ level: this.state.muted ? 0 : audioLevel(data), outputLevel: this.playback?.level() })
        }
      }, signal)
      if (signal.aborted) return
      if (desktop) {
        this.silenceTimer = window.setInterval(() => {
          // Once this input has delivered sound, a pause is normal even if
          // noise suppression turns the entire pause into digital silence.
          if (!this.receivedSignal && this.state.phase === "live" && !this.state.muted
            && !this.state.silent && performance.now() - this.signalCheckStarted >= 5000) {
            this.update({ silent: true })
          }
        }, 500)
      }
      stage = "connection"
      this.timeout = window.setTimeout(() => this.stop("connection"), 25000)
      const ticket = validateTicket(await issue(signal), model)
      if (signal.aborted) return
      const socket = this.socket = new WebSocket(ticket.url, ["realtime", "openai-insecure-api-key." + ticket.value])
      socket.onmessage = event => {
        if (signal.aborted) return
        try { this.handle(JSON.parse(event.data), model, ticket) } catch { this.stop("connection") }
      }
      socket.onerror = () => this.stop("connection")
      socket.onclose = event => this.stop(event.code === 1008 ? "access" : event.code === 1000 ? "ended" : "connection")
    } catch (err) {
      if (!signal.aborted) this.stop(err instanceof Error && err.name === "NotAllowedError" ? "permission"
        : err instanceof Error && err.message === "instructions" ? "instructions"
        : err instanceof Error && err.message === "access" ? "access" : stage)
    }
  }

  private async startNative(native: NativeDuplex, model: string, issue: IssueTicket) {
    const { signal } = this.controller
    try {
      // In native phones a WebView can be suspended while the user is
      // showing another app. Media and the socket stay together in the OS.
      let ticket: Ticket | undefined
      await native.prepare(event => {
        if (signal.aborted) return
        if (event.type === "ended") return this.stop(event.error ?? "ended")
        if (event.type === "background") return this.video.disable("camera")
        if (event.type === "screenEnded") return this.video.disable("screen")
        if (event.type === "live" && ticket && this.state.phase === "connecting") {
          const offer = event.toolsEnabled && this.functions?.offer({ tools: [], tool_choice: "auto" }, ticket)
          this.update({ functionsEnabled: !!offer && !!offer.tools })
          this.live()
        }
        if (event.type === "function" && this.state.phase === "live" && this.state.functionsEnabled) {
          this.functions?.receive([{ ...event, type: "function_call", status: "completed" }])
        }
        if (event.type !== "state" || this.state.phase !== "live") return
        this.update({
          caption: event.caption?.slice(-1200) ?? this.state.caption,
          speaking: event.speaking ?? this.state.speaking,
          listening: event.listening ?? this.state.listening,
          level: this.state.muted ? 0 : event.level ?? this.state.level,
        })
      })
      if (signal.aborted) return
      this.timeout = window.setTimeout(() => this.stop("connection"), 25000)
      ticket = validateTicket(await issue(signal), model)
      if (!signal.aborted) await native.connect(ticket, model)
    } catch (error) {
      const msg = error instanceof Error ? error.message : ""
      this.stop(msg === "instructions" || msg === "permission" || msg === "access" || msg === "microphone" ? msg : "connection")
    }
  }

  private live() {
    this.signalCheckStarted = performance.now()
    clearTimeout(this.timeout)
    this.update({ phase: "live", startedAt: Date.now() })
    this.frameTimer = window.setInterval(() => void this.sample(), 1000)
  }

  private send(event: object) {
    if (this.controller.signal.aborted || !this.socket || this.socket.readyState !== WebSocket.OPEN) return
    if (this.socket.bufferedAmount > 2 * 1024 * 1024) return this.stop("slow")
    try { this.socket.send(JSON.stringify(event)) } catch { this.stop("connection") }
  }

  private caption(id: string | undefined, text: string | undefined, final = false) {
    if (!id || id === this.discarded || typeof text !== "string" || !text || (final && !text.trim())) return
    const previous = this.captionId === id && !final ? this.state.caption : ""
    this.captionId = id
    this.transcript.answer(id, text, final)
    const caption = (previous + text).slice(-1200)
    if (caption !== this.state.caption) this.update({ caption })
  }

  private handle(event: CallEvent, model: string, ticket: Ticket) {
    switch (event.type) {
      case "session.created": {
        if (this.state.phase !== "connecting" || event.session?.model !== model) return this.stop("access")
        const format = { type: "audio/pcm", rate: 24000 }
        const offer = this.functions?.offer(event.session, ticket)
        this.update({ functionsEnabled: !!offer?.tools })
        this.send({ type: "session.update", session: { type: "realtime", ...offer, instructions: ticket.instructions, output_modalities: ["audio"], audio: { input: { format }, output: { format } } } })
        break
      }
      case "session.updated":
        if (this.state.phase !== "connecting" || event.session?.model !== model) return
        this.live()
        break
      case "conversation.item.input_audio_transcription.delta":
        if (event.item_id && typeof event.delta === "string") this.transcript.input(event.item_id, event.delta)
        break
      case "conversation.item.input_audio_transcription.completed":
        if (event.item_id && typeof event.transcript === "string") this.transcript.input(event.item_id, event.transcript, true)
        break
      case "conversation.item.done": {
        const text = messageText(event.item, "user")
        if (event.item?.id && text) this.transcript.input(event.item.id, text, true)
        break
      }
      case "input_audio_buffer.speech_started":
        if (event.item_id) this.transcript.start(event.item_id)
        this.update({ listening: true })
        this.interrupt()
        break
      case "input_audio_buffer.speech_stopped":
        this.update({ listening: false })
        break
      case "response.created":
        this.response = event.response?.id
        if (this.response) this.playback?.beginResponse(this.response)
        this.update({ caption: "" })
        break
      case "response.output_audio.delta":
        if (event.response_id && event.response_id !== this.discarded && event.delta) {
          this.response = event.response_id
          this.playback?.push(event.response_id, event.delta)
        }
        break
      case "response.output_audio_transcript.delta":
      case "response.output_text.delta":
        this.caption(event.response_id, event.delta)
        break
      case "response.output_audio_transcript.done":
        this.caption(event.response_id, event.transcript, true)
        break
      case "response.output_text.done":
        this.caption(event.response_id, event.text, true)
        break
      case "response.done":
        if (event.response?.status === "completed" && Array.isArray(event.response.output)) {
          if (this.state.phase === "live" && event.response.id && event.response.id !== this.discarded) {
            this.functions?.receive(event.response.output)
          }
          this.caption(event.response.id, event.response.output.map(item => messageText(item, "assistant")).join(""), true)
        }
        if (event.response?.id) this.playback?.finishResponse(event.response.id)
        if (event.response?.status === "cancelled") {
          this.transcript.interrupted(event.response.id)
          if (event.response.id === this.response) this.playback?.interrupt(event.response.id)
        }
        if (event.response?.id === this.response) this.response = undefined
        break
      case "error": this.stop("connection")
    }
  }

  private async sample() {
    if (this.state.phase !== "live" || (!this.native && (!this.socket || this.socket.bufferedAmount > 384000))) return
    try {
      const image = await this.video.sample()
      if (image && image.length <= 1398100 && !this.controller.signal.aborted) {
        if (this.native) { await this.native.image(image); return }
        this.send({ type: "conversation.item.create", item: { type: "message", role: "user",
          content: [{ type: "input_image", image_url: image }] } })
      }
    } catch { this.update({ error: "media" }) }
  }

  async toggleVideo(which: "camera" | "screen", flip = false, deviceId?: string) {
    if (this.state.phase !== "live") return
    this.update({ error: undefined })
    if (this.state[which] && !flip) { this.video.disable(which); return }
    try {
      await this.video.enable(which, flip && this.state.facing === "user" ? "environment" : "user", deviceId)
      await this.sample()
    } catch { this.update({ error: "media" }) }
  }

  sendText(text: string) {
    if (!text.trim() || new TextEncoder().encode(text).length > 2048 || this.state.phase !== "live"
      || this.socket?.readyState !== WebSocket.OPEN) return false
    this.send({ type: "conversation.item.create", item: { type: "message", role: "user",
      content: [{ type: "input_text", text }] } })
    this.send({ type: "response.create" })
    if (this.stopped) return false
    this.transcript.typed(text)
    return true
  }

  async switchCamera(deviceId: string) {
    if (this.state.phase !== "live" || !this.state.camera) return false
    await this.video.enable("camera", "user", deviceId)
    if (this.controller.signal.aborted || !this.state.camera) return false
    this.update({ error: undefined })
    void this.sample()
    return true
  }

  mute() {
    const muted = !this.state.muted
    for (const track of this.microphone?.getAudioTracks() ?? []) track.enabled = !muted
    void this.native?.mute(muted).catch(() => this.stop("microphone"))
    this.encoder?.silence()
    this.signalCheckStarted = performance.now()
    this.update({ muted, level: 0, silent: false })
  }

  interrupt() {
    void this.native?.interrupt().catch(() => this.stop("connection"))
    const id = this.response
    if (id) {
      this.transcript.interrupted(id)
      this.discarded = id
      this.response = undefined
      this.send({ type: "response.cancel", response_id: id })
    }
    this.playback?.interrupt(id)
  }

  stop(error?: CallError) {
    if (this.controller.signal.aborted) return
    this.controller.abort()
    this.transcript.disable(true)
    this.state = { ...initialCall, phase: "stopped", error }
    clearTimeout(this.timeout)
    clearInterval(this.frameTimer)
    clearInterval(this.silenceTimer)
    this.video.close()
    this.native?.close()
    this.playback?.interrupt()
    if (this.socket) {
      this.socket.onmessage = this.socket.onerror = this.socket.onclose = null
      this.socket.close(1000)
    }
    this.microphone?.getTracks().forEach(track => { track.onended = null; track.stop() })
    void this.context?.close().catch(() => undefined)
    this.notify(this.state)
  }
}
