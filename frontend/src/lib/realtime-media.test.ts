import { describe, expect, it, vi } from "vitest"
import { PCMEncoder, decodePCM, Playback } from "./realtime-audio"
import { RealtimeCall, validateTicket } from "./realtime-call"
import { combineFrames } from "./realtime-video"

describe("duplex audio and images", () => {
  it.each([44100, 48000, 24000, 16000])("keeps the 24 kHz clock across arbitrary %i Hz blocks and silence", rate => {
    const chunks: string[] = []
    const encoder = new PCMEncoder(rate, value => chunks.push(value))
    for (let remaining = rate; remaining > 0; remaining -= 128) encoder.push(new Float32Array(Math.min(128, remaining)).fill(-0.5))
    expect(chunks).toHaveLength(10)
    expect(decodePCM(chunks[0])).toHaveLength(2400)
    expect(decodePCM(chunks[0])[120]).toBeCloseTo(-0.5, 3)
    encoder.push(new Float32Array(rate / 10).fill(1), true)
    expect(decodePCM(chunks[10]).some(v => v !== 0)).toBe(false)
    expect(() => decodePCM("AQ==")).toThrow()
  })
  it("preserves complete camera and screen views and bounds the result", () => {
    const ctx = { fillRect: vi.fn(), drawImage: vi.fn(), save: vi.fn(), restore: vi.fn() }
    const canvas = { getContext: () => ctx, width: 0, height: 0, toDataURL: () => "data:image/jpeg;base64,/9j/" }
    const screen = { width: 2160, height: 3840 }
    const camera = { width: 1280, height: 720 }
    expect(combineFrames(canvas as unknown as HTMLCanvasElement, screen as HTMLCanvasElement, camera as HTMLCanvasElement)).toMatch(/^data:image\/jpeg;/)
    expect(ctx.drawImage.mock.calls.map(args => args[0])).toEqual([screen, camera])
    expect(Math.max(canvas.height, canvas.width)).toBeLessThanOrEqual(1024)
    expect(combineFrames(canvas as unknown as HTMLCanvasElement)).toBeUndefined()
  })
  it("stops all scheduled outputs on interruption and ignores late audio for the cancelled response", () => {
    const sources: { start: ReturnType<typeof vi.fn>; stop: ReturnType<typeof vi.fn> }[] = []
    const audio = {
      currentTime: 1, createBuffer: () => ({ copyToChannel: vi.fn(), duration: 0.1 }),
      createBufferSource: () => { const src = { connect: vi.fn(), disconnect: vi.fn(), start: vi.fn(), stop: vi.fn() }; sources.push(src); return src },
    }
    const playback = new Playback(audio as unknown as AudioContext, () => undefined)
    playback.push("first", "AABAQA==")
    playback.push("first", "AABAQA==")
    expect(sources[1].start.mock.calls[0][0] - sources[0].start.mock.calls[0][0]).toBeCloseTo(0.1)
    playback.interrupt("first")
    expect(sources.every(src => src.stop.mock.calls.length === 1)).toBe(true)
    playback.push("first", "AABAQA==")
    expect(sources).toHaveLength(2)
    playback.push("second", "AABAQA==")
    expect(sources).toHaveLength(3)
  })
  it("rejects long-lived credentials or URLs carrying any credential", () => {
    const ticket = { url: "wss://gateway.example/v1/realtime?model=omni", value: "ek_" + "e".repeat(64), expires_at: Math.floor(Date.now() / 1000) + 45 }
    expect(validateTicket(ticket, "omni")).toEqual(ticket)
    expect(() => validateTicket({ ...ticket, value: "Bearer secret" }, "omni")).toThrow()
    expect(() => validateTicket({ ...ticket, url: ticket.url + "&api_key=secret" }, "omni")).toThrow()
    expect(() => validateTicket({ ...ticket, url: ticket.url.replace("wss:", "ws:") }, "omni")).toThrow()
    expect(() => validateTicket(ticket, "other")).toThrow()
  })
  it("stops a late microphone grant after the user hangs up", async () => {
    let grant!: (stream: MediaStream) => void
    const stop = vi.fn()
    const close = vi.fn(async () => {})
    vi.stubGlobal("AudioContext", class { resume() { return Promise.resolve() } close = close })
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => new Promise<MediaStream>(resolve => { grant = resolve }) } })
    const ticket = vi.fn()
    try {
      const call = new RealtimeCall(() => undefined)
      const starting = call.start("omni", ticket)
      call.stop()
      grant({ getTracks: () => [{ stop }], getAudioTracks: () => [] } as unknown as MediaStream)
      await starting
      expect(stop).toHaveBeenCalled()
      expect(close).toHaveBeenCalled()
      expect(ticket).not.toHaveBeenCalled()
    } finally { vi.unstubAllGlobals() }
  })
})

it("releases camera when native sharing moves to the background without ending the screen or the call", async () => {
  let notify!: Parameters<import("./realtime-call").NativeDuplex["prepare"]>[0]
  const stop = vi.fn()
  const ended = vi.fn()
  const stopScreen = vi.fn(async () => {})
  const lens = { stop }
  const camera = { getTracks: () => [lens], getVideoTracks: () => [lens] }
  const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined)
  const pause = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {})
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: async () => camera } })
  const states = vi.fn()
  const call = new RealtimeCall(states, undefined, {
    prepare: async f => { notify = f }, connect: async () => notify({ type: "live" }),
    image: vi.fn(), toolResult: vi.fn(), interrupt: vi.fn(), mute: vi.fn(), close: ended,
    screen: { background: true, start: async () => {}, stop: stopScreen, frame: vi.fn() },
  })
  try {
    await call.start("omni", async () => ({
      url: "wss://gateway.example/v1/realtime?model=omni", value: "ek_" + "a".repeat(64), expires_at: 42,
    }))
    await call.video.enable("screen")
    await call.video.enable("camera")
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ phase: "live", camera: true, screen: true }))
    notify({ type: "background" })
    expect(stop).toHaveBeenCalledOnce()
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ phase: "live", camera: false, screen: true }))
    expect(stopScreen).not.toHaveBeenCalled()
    expect(ended).not.toHaveBeenCalled()
  } finally {
    call.stop()
    play.mockRestore()
    pause.mockRestore()
    vi.unstubAllGlobals()
  }
})

it("requests the selected microphone exactly and never retries another input without consent", async () => {
  const getUserMedia = vi.fn().mockRejectedValue(new DOMException("removed", "NotFoundError"))
  vi.stubGlobal("AudioContext", class { async resume() {} async close() {} })
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } })
  const issue = vi.fn()
  const states = vi.fn()
  try {
    await new RealtimeCall(states).start("omni", issue, "usb-mic")
    expect(getUserMedia).toHaveBeenCalledExactlyOnceWith({
      video: false, audio: expect.objectContaining({ deviceId: { exact: "usb-mic" }, echoCancellation: true }),
    })
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ error: "microphone" }))
    expect(issue).not.toHaveBeenCalled()
  } finally { vi.unstubAllGlobals() }
})

it("keeps a live camera on failed replacement and releases a late camera after hanging up", async () => {
  const makeStream = () => {
    const track = { stop: vi.fn() }
    return { getVideoTracks: () => [track], getTracks: () => [track] }
  }
  const first = makeStream(), late = makeStream()
  const getUserMedia = vi.fn().mockResolvedValueOnce(first).mockRejectedValueOnce(new Error("busy"))
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } })
  const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined)
  const pause = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {})
  const call = new RealtimeCall(vi.fn())
  try {
    await call.video.enable("camera", "user", "cam-a")
    expect(getUserMedia).toHaveBeenCalledWith({ audio: false, video: expect.objectContaining({ deviceId: { exact: "cam-a" } }) })
    await expect(call.video.enable("camera", "user", "cam-b")).rejects.toThrow()
    expect(first.getTracks()[0].stop).not.toHaveBeenCalled()
    getUserMedia.mockResolvedValueOnce(late)
    const pending = call.video.enable("camera", "user", "cam-b")
    call.stop()
    await pending
    expect(first.getTracks()[0].stop).toHaveBeenCalledOnce()
    expect(late.getTracks()[0].stop).toHaveBeenCalledOnce()
  } finally {
    call.stop()
    play.mockRestore()
    pause.mockRestore()
    vi.unstubAllGlobals()
  }
})
