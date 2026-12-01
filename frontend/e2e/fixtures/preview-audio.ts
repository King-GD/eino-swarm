// Four seconds of PCM audio, large enough to span multiple phone file chunks.
export function previewAudioBytes() {
  const sampleRate = 8000
  const samples = sampleRate * 4
  const bytes = new Uint8Array(44 + samples * 2)
  const view = new DataView(bytes.buffer)
  const word = (offset: number, value: string) => bytes.set(new TextEncoder().encode(value), offset)
  word(0, "RIFF")
  view.setUint32(4, bytes.length - 8, true)
  word(8, "WAVEfmt ")
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true) // PCM
  view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  word(36, "data")
  view.setUint32(40, samples * 2, true)
  for (let i = 0; i < samples; i++) {
    view.setInt16(44 + i * 2, Math.sin(2 * Math.PI * 440 * i / sampleRate) * 400, true)
  }
  return bytes
}
