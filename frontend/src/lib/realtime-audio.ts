import type { PlaybackInput } from "./realtime-echo"

/** PCM16LE, mono, 24 kHz. Preserve fractional sample boundaries across render
 * quanta, including the common iOS 44.1 kHz clock. Send 100 ms per packet. */
export class PCMEncoder {
  private phase = 0
  private sum = 0
  private offset = 0
  private pcm = new DataView(new ArrayBuffer(4800))
  constructor(private readonly rate: number, private readonly emit: (base64: string) => void, private readonly playback?: Playback) {
    if (!Number.isSafeInteger(rate) || rate < 8000 || rate > 384000) throw new Error("sample_rate")
  }
  push(input: Float32Array, muted = false, capturedUntil?: number) {
    for (let i = 0; i < input.length; i++) {
      const sample = input[i]
      let left = 24000
      while (left > 0) {
        const span = Math.min(this.rate - this.phase, left)
        if (!muted) this.sum += sample * span
        this.phase += span
        left -= span
        if (this.phase !== this.rate) continue
        const value = muted ? 0 : Math.max(-32768, Math.min(32767, Math.round(this.sum * 32768 / this.rate)))
        this.pcm.setInt16(this.offset, value, true)
        this.phase = this.sum = 0
        this.offset += 2
        if (this.offset === this.pcm.byteLength) {
          const block = new Uint8Array(this.pcm.buffer)
          const encoded = btoa(String.fromCharCode(...block))
          if (this.playback) {
            // Track the end of this specific packet, even when a worklet
            // message crosses a packet boundary or the UI thread stalls.
            const end = capturedUntil === undefined ? undefined
              : capturedUntil - (input.length - i - 1 + left / 24000) / this.rate
            this.playback.filterInput(new Int16Array(block.buffer), encoded, this.emit, end)
          } else this.emit(encoded)
          this.offset = 0
        }
      }
    }
  }
  silence() {
    this.playback?.resetInput()
    this.sum = 0
    new Uint8Array(this.pcm.buffer).fill(0)
  }
}

export function decodePCM(value: string) {
  if (typeof value !== "string" || !value || value.length > 640000) throw new Error("pcm_size")
  const raw = atob(value)
  if (!raw.length || raw.length % 2) throw new Error("pcm_format")
  const samples = new Float32Array(raw.length / 2)
  for (let i = 0; i < raw.length; i += 2) {
    samples[i / 2] = ((raw.charCodeAt(i) | raw.charCodeAt(i + 1) << 8) << 16 >> 16) / 32768
  }
  return samples
}

export function audioLevel(samples: Float32Array) {
  const power = samples.reduce((sum, v) => sum + v * v, 0) / samples.length
  return Math.min(1, Math.sqrt(power) * 7)
}

export class Playback {
  private until = 0
  private responding?: string

  // A caption can arrive a full model step before PCM. Keep protecting
  // the response through gaps between buffers, without claiming playback.
  beginResponse(id: string) {
    this.responding = id
  }

  finishResponse(id: string) {
    if (this.responding === id) this.responding = undefined
  }

  private active = new Set<AudioBufferSourceNode>()
  private cancelled = new Set<string>()
  private meter?: AnalyserNode
  private samples = new Float32Array(1024)
  constructor(private readonly context: AudioContext, private readonly playing: (active: boolean) => void, private readonly input?: PlaybackInput) {
    if (context.createAnalyser) {
      this.meter = context.createAnalyser()
      this.meter.fftSize = this.samples.length
      this.meter.connect(context.destination)
    }
  }

  resetInput() { this.input?.resetInput() }

  filterInput(block: Int16Array, encoded: string, emit: (data: string) => void, end = this.context.currentTime) {
    if (!this.input) { emit(encoded); return }
    this.input.filter(block, encoded, end, !!this.responding || this.active.size > 0, emit)
  }

  level() {
    if (!this.active.size || !this.meter) return 0
    this.meter.getFloatTimeDomainData(this.samples)
    return audioLevel(this.samples)
  }

  push(id: string, data: string) {
    if (this.cancelled.has(id)) return
    const samples = decodePCM(data)
    const ctx = this.context
    if (this.until - ctx.currentTime > 6 || this.active.size >= 256) throw new Error("playback_backlog")
    const buffer = ctx.createBuffer(1, samples.length, 24000)
    buffer.copyToChannel(samples, 0)
    const source = ctx.createBufferSource()
    source.buffer = buffer
    source.connect(this.meter ?? ctx.destination)
    const at = Math.max(ctx.currentTime + 0.04, this.until)
    this.until = at + buffer.duration
    source.onended = () => {
      source.disconnect()
      this.active.delete(source)
      if (!this.active.size) this.playing(false)
    }
    this.active.add(source)
    source.start(at)
    this.input?.schedule(samples, at, ctx.currentTime)
    this.playing(true)
  }

  interrupt(id?: string) {
    if (!id || id === this.responding) this.responding = undefined
    if (id) {
      this.cancelled.add(id)
      if (this.cancelled.size > 64) this.cancelled.delete(this.cancelled.values().next().value!)
    }
    this.input?.clear()
    this.until = 0
    for (const node of this.active) {
      node.onended = null
      try { node.stop() } catch { /* already played */ }
      node.disconnect()
    }
    this.active.clear()
    this.playing(false)
  }
}

// No remote code or network request. Batch render quanta off the UI thread.
const processor = [
  "class DuplexInput extends AudioWorkletProcessor {",
  "  constructor() { super(); this.chunk = new Float32Array(1024); this.at = 0 }",
  "  process(inputs) {",
  "    const samples = inputs[0]?.[0]",
  "    if (samples) for (let i = 0; i < samples.length; i++) {",
  "      this.chunk[this.at++] = samples[i]",
  "      if (this.at === this.chunk.length) { this.port.postMessage({ chunk: this.chunk, end: (currentFrame + i + 1) / sampleRate }); this.at = 0 }",
  "    }",
  "    return true",
  "  }",
  "}",
  "registerProcessor('duplex-input', DuplexInput)",
].join("\n")

export async function connectMic(context: AudioContext, stream: MediaStream, onChunk: (data: Float32Array, end?: number) => void, signal: AbortSignal) {
  let source = context.createMediaStreamSource(stream)
  const sink = context.createGain()
  sink.gain.value = 0
  let capture: AudioWorkletNode | ScriptProcessorNode
  async function worklet() {
    const url = URL.createObjectURL(new Blob([processor], { type: "text/javascript" }))
    try {
      await context.audioWorklet.addModule(url)
      const node = new AudioWorkletNode(context, "duplex-input")
      node.port.onmessage = ({ data }) => { if (!signal.aborted) onChunk(data.chunk, data.end) }
      return node
    } finally { URL.revokeObjectURL(url) }
  }
  try {
    capture = await worklet()
  } catch (err) {
    if (signal.aborted || !context.createScriptProcessor) throw err
    // Some embedded WebViews still lack AudioWorklet or disallow blob modules.
    const node = context.createScriptProcessor(2048, 1, 1)
    node.onaudioprocess = event => { if (!signal.aborted) onChunk(event.inputBuffer.getChannelData(0)) }
    capture = node
  }
  const release = () => {
    source.disconnect()
    capture.disconnect()
    sink.disconnect()
    if ("port" in capture) capture.port.close()
    else capture.onaudioprocess = null
  }
  if (signal.aborted) { release(); return }
  signal.addEventListener("abort", release, { once: true })
  source.connect(capture)
  capture.connect(sink)
  sink.connect(context.destination)
  // Keep one processor and one playback clock across microphone changes.
  return (next: MediaStream) => {
    const replacement = context.createMediaStreamSource(next)
    replacement.connect(capture)
    source.disconnect()
    source = replacement
  }
}
