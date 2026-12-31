import { connectMic, PCMEncoder, Playback } from "./realtime-audio"
import { VideoInputs, type ScreenCapture, type VideoState } from "./realtime-video"

export type CallModel = { id: string; source: string; model: string; configurable: boolean }
export type Ticket = { url: string; value: string; expires_at: number }
export type CallError = "permission" | "microphone" | "connection" | "slow" | "access" | "device" | "ended" | "media"
export type CallState = VideoState & {
  phase: "ready" | "connecting" | "live" | "stopped"
  startedAt?: number
  muted: boolean
  speaking: boolean
  listening: boolean
  level: number
  caption: string
  error?: CallError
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
  | { type: "live" | "screenEnded" | "background" }
  | { type: "ended"; error?: CallError }
  | { type: "state"; speaking?: boolean; listening?: boolean; level?: number; caption?: string }

export type NativeDuplex = {
  screen: ScreenCapture
  prepare: (listen: (event: NativeEvent) => void) => Promise<void>
  connect: (ticket: Ticket, model: string) => Promise<void>
  image: (url: string) => Promise<void>
  interrupt: () => Promise<void>
  mute: (muted: boolean) => Promise<void>
  close: () => void
}

export class RealtimeCall {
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

  constructor(private readonly notify: (state: CallState) => void, screen?: ScreenCapture, private readonly native?: NativeDuplex) {
    this.video = new VideoInputs(change => this.update(change), native?.screen ?? screen)
  }

  private update(change: Partial<CallState>) {
    if (this.controller.signal.aborted) return
    this.state = { ...this.state, ...change }
    this.notify(this.state)
  }

  async start(model: string, issue: IssueTicket) {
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
      const mic = await navigator.mediaDevices.getUserMedia({
        video: false, audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      })
      if (signal.aborted) { mic.getTracks().forEach(t => t.stop()); return }
      this.microphone = mic
      for (const track of mic.getAudioTracks()) track.onended = () => this.stop("microphone")
      if (!await resumed) throw new Error("audio_context")
      if (signal.aborted) return
      this.playback = new Playback(context, speaking => this.update({ speaking }))
      const encoder = this.encoder = new PCMEncoder(context.sampleRate, audio => this.send({ type: "input_audio_buffer.append", audio }))
      await connectMic(context, mic, data => {
        if (this.state.phase !== "live" || signal.aborted) return
        encoder.push(data, this.state.muted)
        if (performance.now() >= this.nextMeter) {
          this.nextMeter = performance.now() + 100
          const energy = data.reduce((n, v) => n + v * v, 0)
          this.update({ level: this.state.muted ? 0 : Math.min(1, Math.sqrt(energy / data.length) * 5) })
        }
      }, signal)
      if (signal.aborted) return
      stage = "connection"
      this.timeout = window.setTimeout(() => this.stop("connection"), 25000)
      const ticket = validateTicket(await issue(signal), model)
      if (signal.aborted) return
      const socket = this.socket = new WebSocket(ticket.url, ["realtime", "openai-insecure-api-key." + ticket.value])
      socket.onmessage = event => {
        if (signal.aborted) return
        try { this.handle(JSON.parse(event.data), model) } catch { this.stop("connection") }
      }
      socket.onerror = () => this.stop("connection")
      socket.onclose = event => this.stop(event.code === 1008 ? "access" : event.code === 1000 ? "ended" : "connection")
    } catch (err) {
      if (!signal.aborted) this.stop(err instanceof Error && err.name === "NotAllowedError" ? "permission"
        : err instanceof Error && err.message === "access" ? "access" : stage)
    }
  }

  private async startNative(native: NativeDuplex, model: string, issue: IssueTicket) {
    const { signal } = this.controller
    try {
      // In native phones a WebView can be suspended while the user is
      // showing another app. Media and the socket stay together in the OS.
      await native.prepare(event => {
        if (signal.aborted) return
        if (event.type === "ended") return this.stop(event.error ?? "ended")
        if (event.type === "background") return this.video.disable("camera")
        if (event.type === "screenEnded") return this.video.disable("screen")
        if (event.type === "live" && this.state.phase === "connecting") this.live()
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
      const ticket = validateTicket(await issue(signal), model)
      if (!signal.aborted) await native.connect(ticket, model)
    } catch (error) {
      const msg = error instanceof Error ? error.message : ""
      this.stop(msg === "permission" || msg === "access" || msg === "microphone" ? msg : "connection")
    }
  }

  private live() {
    clearTimeout(this.timeout)
    this.update({ phase: "live", startedAt: Date.now() })
    this.frameTimer = window.setInterval(() => void this.sample(), 1000)
  }

  private send(event: object) {
    if (this.controller.signal.aborted || !this.socket || this.socket.readyState !== WebSocket.OPEN) return
    if (this.socket.bufferedAmount > 2 * 1024 * 1024) return this.stop("slow")
    try { this.socket.send(JSON.stringify(event)) } catch { this.stop("connection") }
  }

  private handle(event: {type: string; session?: {model?: string}; response_id?: string; response?: {id: string; status: string}; delta?: string}, model: string) {
    switch (event.type) {
      case "session.created": {
        if (this.state.phase !== "connecting" || event.session?.model !== model) return this.stop("access")
        const format = { type: "audio/pcm", rate: 24000 }
        this.send({ type: "session.update", session: { type: "realtime", output_modalities: ["audio"], audio: { input: { format }, output: { format } } } })
        break
      }
      case "session.updated":
        if (this.state.phase !== "connecting" || event.session?.model !== model) return
        this.live()
        break
      case "input_audio_buffer.speech_started":
        this.update({ listening: true })
        this.interrupt()
        break
      case "input_audio_buffer.speech_stopped":
        this.update({ listening: false })
        break
      case "response.created":
        this.response = event.response?.id
        this.update({ caption: "" })
        break
      case "response.output_audio.delta":
        if (event.response_id && event.response_id !== this.discarded && event.delta) {
          this.response = event.response_id
          this.playback?.push(event.response_id, event.delta)
        }
        break
      case "response.output_audio_transcript.delta":
        if (event.response_id && event.response_id !== this.discarded && typeof event.delta === "string") {
          this.update({ caption: (this.state.caption + event.delta).slice(-1200) })
        }
        break
      case "response.done":
        if (event.response?.status === "cancelled") this.playback?.interrupt(event.response.id)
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

  async toggleVideo(which: "camera" | "screen", flip = false) {
    if (this.state.phase !== "live") return
    this.update({ error: undefined })
    if (this.state[which] && !flip) { this.video.disable(which); return }
    try {
      await this.video.enable(which, flip && this.state.facing === "user" ? "environment" : "user")
      await this.sample()
    } catch { this.update({ error: "media" }) }
  }

  mute() {
    const muted = !this.state.muted
    for (const track of this.microphone?.getAudioTracks() ?? []) track.enabled = !muted
    void this.native?.mute(muted).catch(() => this.stop("microphone"))
    this.encoder?.silence()
    this.update({ muted, level: 0 })
  }

  interrupt() {
    void this.native?.interrupt().catch(() => this.stop("connection"))
    const id = this.response
    if (id) {
      this.discarded = id
      this.response = undefined
      this.send({ type: "response.cancel", response_id: id })
    }
    this.playback?.interrupt(id)
  }

  stop(error?: CallError) {
    if (this.controller.signal.aborted) return
    this.controller.abort()
    this.state = { ...initialCall, phase: "stopped", error }
    clearTimeout(this.timeout)
    clearInterval(this.frameTimer)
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
