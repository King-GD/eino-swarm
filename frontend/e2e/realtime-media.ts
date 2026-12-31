import type { expect as check, Page } from "@playwright/test"

export const callSession = { type: "realtime", model: "video-call" }
export const sampleTicket = () => ({ value: "ek_" + "c".repeat(64), session: callSession, expires_at: Math.floor(Date.now()/1000) + 45 })
export const realtimeCapability = { supported: true, available: true, configurable: true, endpoints: ["realtime"] }

export async function callFixture(page: Page, expect: typeof check, origin: string) {
  // Microphone and camera use Chromium's synthetic devices. Screen sharing
  // uses a known canvas rather than any pixels from the operator's desktop.
  await page.addInitScript(() => {
    const media = navigator.mediaDevices
    const get = media.getUserMedia.bind(media)
    const tracks: MediaStreamTrack[] = []
    const observe = (stream: MediaStream) => { tracks.push(...stream.getTracks()); return stream }
    media.getUserMedia = async options => observe(await get(options))
    Object.defineProperty(media, "getDisplayMedia", { configurable: true, value: async () => {
      const canvas = document.createElement("canvas")
      canvas.width = 800
      canvas.height = 450
      const ctx = canvas.getContext("2d")!
      const draw = () => { ctx.fillStyle = "#fa3731"; ctx.fillRect(0, 0, 800, 450) }
      draw()
      const stream = canvas.captureStream(2)
      const timer = setInterval(() => {
        if (!stream.active) clearInterval(timer)
        else draw()
      }, 200)
      return observe(stream)
    } })
    Object.assign(window, { callTracks: () => tracks.map(t => t.readyState) })
  })
  let packets = 0, cancelled = false, closed = false, sent = false, image = ""
  await page.routeWebSocket(origin.replace("https:", "wss:") + "/v1/realtime?model=video-call", ws => {
    const send = (data: object) => ws.send(JSON.stringify(data))
    ws.onClose(() => { closed = true })
    ws.onMessage(raw => {
      const event = JSON.parse(raw.toString())
      if (event.type === "session.update") {
        expect(event.session.audio.input.format).toEqual({ type: "audio/pcm", rate: 24000 })
        send({ type: "session.updated", session: callSession })
      } else if (event.type === "input_audio_buffer.append") {
        expect(Buffer.from(event.audio, "base64")).toHaveLength(4800)
        packets++
        if (!sent) {
          sent = true
          send({ type: "response.created", response: { id: "one" } })
          send({ type: "response.output_audio_transcript.delta", response_id: "one", delta: "Welcome" })
          send({ type: "response.output_audio.delta", response_id: "one", delta: Buffer.alloc(144000, 4).toString("base64") })
        }
        if (packets === 6) send({ type: "input_audio_buffer.speech_started" })
      } else if (event.type === "response.cancel") {
        expect(event.response_id).toBe("one")
        cancelled = true
        send({ type: "response.output_audio_transcript.delta", response_id: "one", delta: "STALE" })
        send({ type: "response.done", response: { id: "one", status: "cancelled" } })
      } else if (event.type === "conversation.item.create") {
        expect(event.item.content[0].type).toBe("input_image")
        image = event.item.content[0].image_url
      }
    })
    send({ type: "session.created", session: callSession })
  })
  return async function verify(mobile = false) {
    const button = (name: string) => page.getByRole("button", { name, exact: true })
    await button(mobile ? "实时通话" : "Live call").click()
    if (mobile) {
      const panel = page.locator(".rt-panel")
      await expect(panel).toBeVisible()
      const colors = await panel.evaluate(el => {
        const html = document.documentElement
        const snapshot = () => [getComputedStyle(el).backgroundColor, getComputedStyle(el.querySelector(".rt-orb")!).backgroundImage]
        const before = snapshot()
        html.classList.toggle("dark")
        const after = snapshot()
        html.classList.toggle("dark")
        return { before, after }
      })
      expect(colors.after[0]).not.toBe(colors.before[0])
      expect(colors.after[1]).not.toBe(colors.before[1])
    } else await button("Show text").click()
    await button(mobile ? "开始通话" : "Start call").click()
    await expect(page.getByText("Welcome", { exact: true })).toBeVisible()
    await expect.poll(() => cancelled).toBe(true)
    await expect(page.getByText(/STALE/)).toHaveCount(0)
    await button(mobile ? "打开摄像头" : "Camera").click()
    await expect.poll(() => image.startsWith("data:image/jpeg;base64,")).toBe(true)
    const before = packets
    await button(mobile ? "共享屏幕" : "Share screen").click()
    await expect.poll(() => page.evaluate(() => {
      const canvas = document.querySelector<HTMLCanvasElement>(".rt-preview canvas")!
      if (!canvas?.width || canvas.width < 500) return false
      const ctx = canvas.getContext("2d")!
      const red = ctx.getImageData(16, 16, 1, 1).data
      return red[0] > 200 && red[1] < 100 && canvas.width > 800
    })).toBe(true)
    await expect.poll(() => packets > before).toBe(true)
    expect(image.length).toBeLessThan(1400000)
    await button(mobile ? "静音" : "Mute").click()
    await button(mobile ? "取消静音" : "Unmute").click()
    await button(mobile ? "最小化" : "Minimize").click()
    await button(mobile ? "正在共享屏幕" : "Sharing screen").click()
    await button(mobile ? "挂断" : "End call").click()
    await expect.poll(() => closed).toBe(true)
    await expect.poll(() => page.evaluate(() => (window as Window & { callTracks?: () => string[] }).callTracks?.())).toEqual(["ended", "ended", "ended"])
  }
}
