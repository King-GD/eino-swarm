import type { SpeechDetectorFactory } from "./realtime-echo"

// Load the bundled detector only for desktop calls. The microphone and
// connection never wait for it. No audio leaves the client for classification.
export async function loadDetector(signal: AbortSignal) {
  if (signal.aborted || typeof WebAssembly !== "object") return
  const { default: create } = await import("@jitsi/rnnoise-wasm/dist/rnnoise-sync.js")
  if (signal.aborted) return
  const module = create()
  const state = module._rnnoise_create(0)
  const ptr = module._malloc(480 * Float32Array.BYTES_PER_ELEMENT)
  signal.addEventListener("abort", () => {
    module._free(ptr)
    module._rnnoise_destroy(state)
  }, { once: true })
  return (pcm: Int16Array) => {
    if (signal.aborted) return
    // RNNoise takes 10 ms frames at 48 kHz in PCM16 units. Interpolate
    // a scratch copy, leaving the original 24 kHz packet untouched.
    const frame = module.HEAPF32.subarray(ptr / 4, ptr / 4 + 480)
    let score = 0
    for (let start = 0; start < pcm.length; start += 240) {
      for (let j = 0; j < 240; j++) {
        const i = start + j
        frame[2 * j] = pcm[i]
        frame[2 * j + 1] = (pcm[i] + (pcm[i + 1] ?? pcm[i])) / 2
      }
      score += module._rnnoise_process_frame(state, ptr, ptr)
    }
    return score / (pcm.length / 240)
  }
}

export const createSpeechDetector: SpeechDetectorFactory = signal => {
  let detect: Awaited<ReturnType<typeof loadDetector>>
  void loadDetector(signal).then(ready => { detect = ready }, () => { /* Use the acoustic fallback. */ })
  return pcm => detect?.(pcm)
}
