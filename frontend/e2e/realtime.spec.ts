import { expect, test } from "@playwright/test"
import { callFixture, realtimeCapability, sampleTicket } from "./realtime-media"

test.use({ launchOptions: { args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--disable-audio-output"] } })
test("desktop composer streams microphone and both video sources while receiving audio", async ({ page }) => {
  const origin = "https://calls.test"
  const verify = await callFixture(page, expect, origin, true)
  await page.route("**/api/meta", async route => {
    const data = await (await route.fetch()).json()
    const account = { authorized: true, available: true, configurable: true, capabilities: { realtime: realtimeCapability } }
    await route.fulfill({ json: { ...data, speech: { ...data.speech, input: { ...data.speech?.input, device_id: "expired" } }, model_policy: { ...data.model_policy, account_sources: { "gateway:call": account } } } })
  })
  await page.route("**/api/realtime/models", route => route.fulfill({ json: {
    models: [{ id: "call-choice", model: "video-call", source: "Testing", configurable: true }],
  } }))
  await page.route("**/api/realtime/client_secrets", async route => {
    expect(route.request().postDataJSON()).toEqual({ id: "call-choice" })
    await route.fulfill({ json: { ...sampleTicket(), url: "wss://calls.test/v1/realtime?model=video-call" } })
  })
  await page.goto("/")
  await verify()
})

test("live call uses the dictation microphone, detects silence and changes both devices without redialing", async ({ page }) => {
  await page.addInitScript(() => {
    const media = navigator.mediaDevices
    const get = media.getUserMedia.bind(media)
    const tracks: MediaStreamTrack[] = []
    const ids: string[] = []
    const devices = ["desk", "headset", "busy", "front", "external"].map((deviceId, i) => ({
      deviceId, label: deviceId, kind: i < 3 ? "audioinput" : "videoinput",
    }))
    Object.defineProperty(media, "enumerateDevices", { value: async () => devices })
    media.getUserMedia = async options => {
      const constraints = (options?.audio || options?.video) as MediaTrackConstraints
      const id = (constraints.deviceId as ConstrainDOMStringParameters)?.exact as string
      ids.push(id)
      if (id === "busy") throw new DOMException("busy", "NotReadableError")
      const stream = await get({ audio: !!options?.audio, video: !!options?.video })
      const track = stream.getTracks()[0]
      Object.defineProperty(track, "label", { value: id })
      // Simulate an open, unmuted hardware input delivering digital silence.
      if (id === "desk") {
        const ctx = new AudioContext()
        const output = ctx.createMediaStreamDestination()
        const original = track.stop.bind(track)
        track.stop = () => { original(); void ctx.close(); output.stream.getTracks().forEach(t => t.stop()) }
        const create = AudioContext.prototype.createMediaStreamSource
        AudioContext.prototype.createMediaStreamSource = function(input) {
          return create.call(this, input === stream ? output.stream : input)
        }
      }
      tracks.push(track)
      return stream
    }
    Object.assign(window, { pauseSpeech: () => { tracks[tracks.length - 1].enabled = false }, liveInputs: () => ({ ids, live: tracks.filter(t => t.readyState === "live").map(t => [t.label, t.enabled]) }) })
  })
  const inputs = () => page.evaluate(() => (window as unknown as { liveInputs: () => unknown }).liveInputs())
  await page.route("**/api/meta", async route => {
    const data = await (await route.fetch()).json()
    const account = { authorized: true, available: true, configurable: true, capabilities: { realtime: realtimeCapability } }
    await route.fulfill({ json: { ...data, speech: { ...data.speech, input: { ...data.speech?.input, device_id: "desk", enabled: true, ready: true, max_duration_seconds: 60, label: "Voice" }, limits: { ...data.speech?.limits, input_bytes: 1000000 } },
      model_policy: { ...data.model_policy, account_sources: { "gateway:call": account } } } })
  })
  await page.route("**/api/realtime/models", route => route.fulfill({ json: {
    models: [{ id: "fixed", model: "video-call", source: "Testing", configurable: false }],
  } }))
  let tickets = 0, audible = 0, silent = 0, transcriptions = 0, typed = ""
  await page.route("**/api/audio/transcriptions**", async route => {
    transcriptions++
    await route.abort()
  })
  await page.route("**/api/realtime/client_secrets", async route => {
    tickets++
    expect(route.request().postDataJSON()).toEqual({ id: "fixed" })
    await route.fulfill({ json: { ...sampleTicket(), url: "wss://calls.test/v1/realtime?model=video-call" } })
  })
  let emit!: (event: object) => void
  await page.routeWebSocket("wss://calls.test/v1/realtime?model=video-call", ws => {
    emit = event => ws.send(JSON.stringify(event))
    const session = sampleTicket().session
    ws.onMessage(raw => {
      const message = JSON.parse(raw.toString())
      if (message.type === "session.update") {
        expect(message.session.audio.input).not.toHaveProperty("transcription")
        emit({ type: "session.updated", session })
      }
      if (message.type === "input_audio_buffer.append") {
        if (Buffer.from(message.audio, "base64").some(v => v)) audible++
        else { silent++; return }
        if (audible === 1) ws.send(JSON.stringify({ type: "input_audio_buffer.speech_started", item_id: "first" }))
        if (audible === 4) {
          ws.send(JSON.stringify({ type: "input_audio_buffer.speech_stopped", item_id: "first" }))
          ws.send(JSON.stringify({ type: "response.created", response: { id: "reply" } }))
          ws.send(JSON.stringify({ type: "response.output_audio_transcript.delta", response_id: "reply", delta: "Loud and clear." }))
        }
      } else if (message.type === "conversation.item.create" && message.item.content[0].type === "input_text") {
        typed = message.item.content[0].text
      }
    })
    ws.send(JSON.stringify({ type: "session.created", session }))
  })
  await page.goto("/")
  const button = (name: string) => page.getByRole("button", { name, exact: true })
  const mic = page.getByLabel("Microphone", { exact: true })
  const lens = page.getByLabel("Camera input", { exact: true })
  await button("Live call").click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  const surface = page.getByTestId("composer-stage").getByRole("region", { name: "Live call" })
  await expect(surface).toBeVisible()
  await expect(surface.locator(".rt-orb")).toBeVisible()
  await expect(mic).toHaveValue("desk")
  const byVoice = page.getByRole("switch", { name: "Interrupt by speaking" })
  await expect(byVoice).toBeChecked()
  await byVoice.click()
  await expect(byVoice).not.toBeChecked()
  await lens.selectOption("front")
  expect(await inputs()).toEqual({ ids: [], live: [] })
  await button("Start call").click()
  await expect(page.getByText("No microphone signal")).toBeVisible()
  await expect(byVoice).not.toBeChecked()
  await byVoice.click()
  await expect(byVoice).toBeChecked()
  expect(silent).toBeGreaterThan(0)
  expect(audible).toBe(0)
  await mic.selectOption("busy")
  await expect(page.getByText(/Couldn’t switch/)).toBeVisible()
  await expect(mic).toHaveValue("desk")
  await button("Mute").click()
  await expect(page.getByText("No microphone signal")).toHaveCount(0, { timeout: 1500 })
  await mic.selectOption("headset")
  await expect.poll(inputs).toEqual({ ids: ["desk", "busy", "headset"], live: [["headset", false]] })
  expect(transcriptions).toBe(0)
  await button("Show text").click()
  await button("Unmute").click()
  await expect.poll(() => audible).toBeGreaterThan(0)
  await expect(surface.locator('[data-speaker="model"]')).toContainText("Loud and clear.")
  // A voice-only model can emit any number of VAD events without input text.
  await expect(surface.locator('[data-speaker="user"]')).toHaveCount(0)
  expect(transcriptions).toBe(0)
  emit({ type: "response.done", response: { id: "reply", status: "completed", output: [
    { type: "message", role: "assistant", content: [{ type: "output_audio", transcript: "Loud and clear. Hello!" }] },
  ] } })
  await expect(surface.locator('[data-speaker="model"]')).toHaveText(/Loud and clear\. Hello!$/)
  // Standard asynchronous input captions may arrive after the assistant.
  emit({ type: "conversation.item.input_audio_transcription.delta", item_id: "first", content_index: 0, delta: "Can you" })
  await expect(surface.locator('[data-speaker="user"]')).toContainText("Can you")
  emit({ type: "conversation.item.input_audio_transcription.completed", item_id: "first", content_index: 0, transcript: "Can you hear me?" })
  await expect(surface.locator(".rt-row")).toHaveText([/Can you hear me\?$/, /Loud and clear\. Hello!$/])
  emit({ type: "conversation.item.done", item: { id: "first", type: "message", role: "user",
    content: [{ type: "input_audio", transcript: "Can you hear me now?" }] } })
  emit({ type: "response.output_text.delta", response_id: "more", delta: "Yes" })
  emit({ type: "response.output_text.done", response_id: "more", text: "Yes!" })
  await expect(surface.locator(".rt-row p")).toHaveText(["Can you hear me now?", "Loud and clear. Hello!", "Yes!"])
  // A long, digitally silent pause after successful capture is not a missing input.
  const before = silent
  await page.evaluate(() => (window as unknown as { pauseSpeech: () => void }).pauseSpeech())
  await expect.poll(() => silent - before).toBeGreaterThan(60)
  await expect(page.getByText("No microphone signal")).toHaveCount(0, { timeout: 1500 })
  await button("Mute").click()
  await button("Unmute").click()
  await surface.getByRole("textbox").fill("One more")
  // Exercise the same call and draft across live palette and mode changes.
  const themes = await surface.evaluate(root => {
    const html = document.documentElement
    const palette = html.dataset.palette
    const dark = html.classList.contains("dark")
    const sample = document.createElement("p")
    sample.className = "wb-user-message"
    root.append(sample)
    const colors = (el: Element) => {
      const style = getComputedStyle(el)
      return [style.backgroundColor, style.backgroundImage, style.color, style.boxShadow]
    }
    try {
      return ["zwai", "fofa"].flatMap(name => [false, true].map(night => {
        html.dataset.palette = name
        html.classList.toggle("dark", night)
        return {
          orb: getComputedStyle(root.querySelector(".rt-orb")!).backgroundImage,
          bubble: colors(root.querySelector('[data-speaker="user"] p')!),
          chat: colors(sample),
        }
      }))
    } finally {
      sample.remove()
      if (palette === undefined) delete html.dataset.palette
      else html.dataset.palette = palette
      html.classList.toggle("dark", dark)
    }
  })
  expect(new Set(themes.map(theme => theme.orb)).size).toBe(4)
  for (const theme of themes) expect(theme.bubble).toEqual(theme.chat)
  await surface.getByRole("textbox").press("Enter")
  await expect.poll(() => typed).toBe("One more")
  await expect(surface.getByText("One more")).toBeVisible()
  await button("Hide text").click()
  await expect(surface.getByRole("log")).toHaveCount(0)
  await button("Show text").click()
  await expect(surface.getByText("One more")).toBeVisible()
  await button("Microphone and camera").click()
  await expect(lens).toHaveCount(0)
  await button("Microphone and camera").click()
  await button("Camera").click()
  await expect(button("Stop camera")).toBeEnabled()
  await lens.selectOption("external")
  await expect.poll(inputs).toEqual({ ids: ["desk", "busy", "headset", "front", "external"], live: [["headset", true], ["external", true]] })
  await expect(lens).toHaveValue("external")
  await button("End call").click()
  await expect.poll(inputs).toMatchObject({ live: [] })
  await button("Live call").click()
  await expect(mic).toHaveValue("desk")
  await expect(lens).toHaveValue("")
  expect(tickets).toBe(1)
  expect(transcriptions).toBe(0)
})
