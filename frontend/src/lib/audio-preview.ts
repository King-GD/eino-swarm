const audioExtensions = new Map([
  [".mp3", "audio/mpeg"],
  [".wav", "audio/wav"],
  [".m4a", "audio/mp4"],
  [".aac", "audio/aac"],
  [".ogg", "audio/ogg"],
  [".oga", "audio/ogg"],
  [".opus", "audio/ogg"],
  [".flac", "audio/flac"],
])

const audioMimes = new Set([...audioExtensions.values(), "audio/webm"])
const audioAliases = new Map([
  ["audio/mp3", "audio/mpeg"],
  ["audio/x-wav", "audio/wav"],
  ["audio/wave", "audio/wav"],
  ["audio/vnd.wave", "audio/wav"],
  ["audio/x-m4a", "audio/mp4"],
  ["audio/x-aac", "audio/aac"],
  ["audio/opus", "audio/ogg"],
  ["audio/x-flac", "audio/flac"],
])

export function audioPreviewMime(name: string, contentType = ""): string | undefined {
  const mime = contentType.split(";")[0].trim().toLowerCase()
  if (audioMimes.has(mime)) return mime
  const normalized = audioAliases.get(mime)
  if (normalized) return normalized
  const dot = name.lastIndexOf(".")
  if (dot >= 0 && (mime === "" || mime === "application/octet-stream" || mime === "application/ogg")) {
    return audioExtensions.get(name.slice(dot).toLowerCase())
  }
}
