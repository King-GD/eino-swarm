/** Mono signed 16-bit little-endian WAV, with space for the samples. */
export function monoWAV(length: number, sampleRate: number) {
  const data = new ArrayBuffer(44 + length * 2)
  const view = new DataView(data)
  const word = (offset: number, text: string) => [...text].forEach((char, i) => view.setUint8(offset + i, char.charCodeAt(0)))
  word(0, "RIFF"); view.setUint32(4, data.byteLength - 8, true); word(8, "WAVE")
  word(12, "fmt "); view.setUint32(16, 16, true); view.setUint16(20, 1, true); view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true); view.setUint32(28, sampleRate * 2, true); view.setUint16(32, 2, true); view.setUint16(34, 16, true)
  word(36, "data"); view.setUint32(40, length * 2, true)
  return data
}
