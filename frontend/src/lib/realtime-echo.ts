// Playback and microphone share the AudioContext clock. Compare at 4 kHz
// (six PCM samples per bin) so the search is bounded independently of the
// hardware rate. Never send the playback reference or retain it after a call.
const rate = 4000
const packet = rate / 10
const lookback = rate / 2
const silentBlock = new Int16Array(2400)
const silence = btoa(String.fromCharCode(...new Uint8Array(silentBlock.buffer)))

type Reference = { start: number; data: Float32Array }

function downsample(samples: Float32Array | Int16Array) {
  const result = new Float32Array(Math.floor(samples.length / 6))
  const divisor = samples instanceof Int16Array ? 6 * 32768 : 6
  for (let i = 0; i < result.length; i++) {
    let sum = 0
    for (let j = 0; j < 6; j++) sum += samples[i * 6 + j]
    result[i] = sum / divisor
  }
  return result
}

// Normalized cross-correlation tolerates delay, a quieter return and reversed
// polarity. Compare the full 100 ms packet to avoid matching isolated peaks.
function echo(input: Float32Array, power: number, reference: Float32Array) {
  let energy = 0
  for (let i = 0; i < packet; i++) energy += reference[i] ** 2
  for (let lag = 0; lag <= reference.length - packet; lag++) {
    if (lag) energy += reference[lag + packet - 1] ** 2 - reference[lag - 1] ** 2
    if (energy < .0001) continue
    let dot = 0
    for (let i = 0; i < packet; i++) dot += input[i] * reference[lag + i]
    if (dot * dot >= .55 ** 2 * power * energy) return true
  }
  return false
}

// A sudden broadband burst can score as speech for two packets, especially
// when mixed with a quiet speaker return. In loud, uncorrelated noise the
// first difference has about twice the energy of the original signal.
// Check only the confirmation packet so an initial consonant can survive.
function broadbandBurst(block: Int16Array) {
  let energy = 0, change = 0
  for (let i = 1; i < block.length; i++) {
    energy += block[i] ** 2
    change += (block[i] - block[i - 1]) ** 2
  }
  return energy > block.length * 320 ** 2 && change > 1.5 * energy
}

type SpeechDetector = (pcm: Int16Array) => number | undefined
export type SpeechDetectorFactory = (signal: AbortSignal) => SpeechDetector

export class PlaybackInput {
  private reference: Reference[] = []
  private pending?: string
  private confirmed = false

  constructor(private readonly speech?: SpeechDetector) {}

  private prune(before: number) {
    while (this.reference.length && this.reference[0].start + this.reference[0].data.length <= before) {
      this.reference.shift()
    }
  }

  schedule(samples: Float32Array, at: number, now: number) {
    // Playback may continue even if the microphone stops producing packets.
    // Leave one second for worklet messages already queued by a busy UI.
    this.prune(Math.round(now * rate) - packet - lookback - rate)
    this.reference.push({ start: Math.round(at * rate), data: downsample(samples) })
  }

  resetInput() {
    if (this.pending) this.pending = silence
    this.confirmed = false
  }

  clear() {
    this.reference = []
    this.resetInput()
  }

  filter(block: Int16Array, encoded: string, now: number, responding: boolean, emit: (data: string) => void) {
    const end = Math.round(now * rate)
    const start = end - packet - lookback
    this.prune(start)
    let suppress = false
    let audible = 0
    if (responding || this.reference.length) {
      const input = downsample(block)
      // Require at least two 20 ms windows above the floor per packet.
      // A click spanning a packet boundary must not count twice.
      const frame = rate / 50
      let power = 0
      for (let i = 0; i < packet; i += frame) {
        let energy = 0
        for (let j = i; j < i + frame; j++) energy += input[j] ** 2
        if (energy >= frame * .004 ** 2) audible++
        power += energy
      }
      if (power > 0) {
        const reference = new Float32Array(packet + lookback)
        for (const r of this.reference) {
          const from = Math.max(start, r.start), to = Math.min(end, r.start + r.data.length)
          if (from < to) reference.set(r.data.subarray(from - r.start, to - r.start), from - start)
        }
        suppress = echo(input, power, reference)
      }
      if (responding && !power) suppress = true
    }
    // Keep the detector warm while listening. Otherwise persistent room
    // noise reaches remote VAD before the first response even exists.
    const score = this.speech?.(suppress ? silentBlock : block)
    const filter = responding || score !== undefined
    if (score !== undefined) {
      // Be more permissive when listening, including quiet word endings.
      const threshold = responding ? (this.pending || this.confirmed ? .6 : .2)
        : this.confirmed ? .06 : this.pending ? .35 : .1
      suppress ||= score < threshold
      if (responding && this.pending) suppress ||= broadbandBurst(block)
    } else if (responding) {
      suppress ||= audible < 2
    }
    // One isolated packet can trigger server VAD. Hold just that packet,
    // then forward both in order for real speech, retaining the first syllable.
    if (this.pending) {
      const accepted = !suppress && this.pending !== silence
      emit(accepted ? this.pending : silence)
      this.pending = undefined
      this.confirmed = accepted
    }
    if (!filter || suppress) this.confirmed = false
    if (filter && !suppress && !this.confirmed) this.pending = encoded
    else emit(suppress ? silence : encoded)
  }
}
