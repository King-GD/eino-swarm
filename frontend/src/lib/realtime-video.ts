type Frame = HTMLVideoElement | HTMLCanvasElement | HTMLImageElement
export type ScreenCapture = {
  start: () => Promise<void>
  frame: () => Promise<string | undefined>
  stop: () => Promise<void>
  inApp?: boolean
  background?: boolean
}

type Track = { source: HTMLVideoElement; stream: MediaStream }

function size(source?: Frame) {
  if (!source) return
  const width = "videoWidth" in source ? source.videoWidth : source.width
  const height = "videoHeight" in source ? source.videoHeight : source.height
  if (width && height) return { width, height }
}

/** Keep both sources visible without cropping a shared window or overlaying
 * a face on the text. The preview is the exact canvas sent to the gateway. */
export function combineFrames(canvas: HTMLCanvasElement, screen?: Frame, camera?: Frame): string | undefined {
  const display = size(screen), lens = size(camera)
  const main = display ?? lens
  if (!main) return
  const inset = display && lens ? Math.min(main.height * lens.width / lens.height, main.width * 0.32) : 0
  const scale = Math.min(1, 1024 / Math.max(main.width + inset, main.height))
  canvas.width = Math.max(1, Math.round((main.width + inset) * scale))
  canvas.height = Math.max(1, Math.round(main.height * scale))
  const ctx = canvas.getContext("2d", { alpha: false })
  if (!ctx) return
  ctx.fillStyle = "#11151c"
  ctx.fillRect(0, 0, canvas.width, canvas.height)
  const width = Math.round(main.width * scale)
  ctx.drawImage(display ? screen! : camera!, 0, 0, width, canvas.height)
  if (display && lens && camera) {
    const w = canvas.width - width, h = w * lens.height / lens.width
    ctx.drawImage(camera, width, (canvas.height - h) / 2, w, h)
  }
  const result = canvas.toDataURL("image/jpeg", 0.8)
  return result.length <= 1398100 ? result : canvas.toDataURL("image/jpeg", 0.54)
}

function release(track?: Track) {
  if (!track) return
  for (const part of track.stream.getTracks()) {
    part.onended = null
    part.stop()
  }
  track.source.pause()
  track.source.srcObject = null
}

export type VideoState = { camera: boolean; screen: boolean; facing: "user" | "environment" }

export class VideoInputs {
  private camera?: Track
  private screen?: Track
  private nativeScreen = false
  private startingScreen = false
  private busy = false
  private closed = false
  private revision = 0
  private generation = { camera: 0, screen: 0 }
  private facing: VideoState["facing"] = "user"
  readonly canvas = document.createElement("canvas")

  constructor(private readonly changed: (state: VideoState) => void, private readonly native?: ScreenCapture) {}

  private update() {
    this.revision++
    this.canvas.width = this.canvas.height = 1
    if (!this.closed) this.changed({ camera: !!this.camera, screen: !!this.screen || this.nativeScreen, facing: this.facing })
  }

  get sharingInBackground() { return this.nativeScreen && this.native?.background }

  disable(which: "screen" | "camera") {
    this.generation[which]++
    if (which === "screen" && (this.nativeScreen || this.startingScreen)) {
      this.nativeScreen = false
      void this.native?.stop().catch(() => undefined)
    }
    release(this[which])
    this[which] = undefined
    this.update()
  }

  async enable(which: "screen" | "camera", facing: VideoState["facing"] = "user") {
    if (this.closed) return
    this.disable(which)
    const version = this.generation[which]
    const stale = () => this.closed || version !== this.generation[which]
    if (which === "screen" && this.native) {
      this.startingScreen = true
      try { await this.native.start() } catch (error) {
        await this.native.stop().catch(() => undefined)
        throw error
      } finally { this.startingScreen = false }
      if (stale()) return this.native.stop()
      this.nativeScreen = true
      this.update()
      return
    }
    const stream = which === "screen"
      ? await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: { ideal: 2, max: 5 } }, audio: false })
      : await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: facing }, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 8 } }, audio: false })
    const source = document.createElement("video")
    const track = { source, stream }
    if (stale()) return release(track)
    this[which] = track
    source.autoplay = source.muted = source.playsInline = true
    source.srcObject = stream
    const video = stream.getVideoTracks()[0]
    if (!video) {
      this.disable(which)
      throw new Error("no_video")
    }
    video.onended = () => { if (!stale()) this.disable(which) }
    try {
      await source.play()
      if (stale()) return release(track)
      if (which === "camera") this.facing = facing
      this.update()
    } catch (error) {
      if (!stale()) this.disable(which)
      throw error
    }
  }

  async sample() {
    if (this.closed || this.busy || (!this.screen && !this.camera && !this.nativeScreen)) return
    this.busy = true
    const version = this.revision
    try {
      let screen: Frame | undefined = this.screen?.source
      if (this.nativeScreen && this.native) {
        try {
          const data = await this.native.frame()
          if (data) {
            if (data.length > 1400000 || !data.startsWith("data:image/jpeg;base64,")) throw new Error("screen_format")
            const image = new Image()
            image.src = data
            await image.decode()
            screen = image
          }
        } catch (err) {
          if (version === this.revision) this.disable("screen")
          throw err
        }
      }
      if (this.closed || version !== this.revision) return
      return combineFrames(this.canvas, screen, this.camera?.source)
    } finally { this.busy = false }
  }

  close() {
    if (this.closed) return
    this.closed = true
    this.disable("camera")
    this.disable("screen")
  }
}
