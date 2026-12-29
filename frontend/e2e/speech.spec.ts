import { createServer } from "node:http"
import { expect, test } from "@playwright/test"
import { composer, freshConversation, send, waitForIdle, waitForDraftSaved } from "./session"

test.use({ permissions: ["microphone"], launchOptions: { args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream"] } })

function wave(): Buffer {
  const samples = 1600
  const bytes = Buffer.alloc(44 + samples * 2)
  bytes.write("RIFF", 0); bytes.writeUInt32LE(bytes.length - 8, 4); bytes.write("WAVEfmt ", 8)
  bytes.writeUInt32LE(16, 16); bytes.writeUInt16LE(1, 20); bytes.writeUInt16LE(1, 22)
  bytes.writeUInt32LE(16000, 24); bytes.writeUInt32LE(32000, 28); bytes.writeUInt16LE(2, 32); bytes.writeUInt16LE(16, 34)
  bytes.write("data", 36); bytes.writeUInt32LE(samples * 2, 40)
  for (let i = 0; i < samples; i++) bytes.writeInt16LE(Math.round(Math.sin(i * Math.PI / 20) * 1000), 44 + i * 2)
  return bytes
}

test("reopening voice input settings does not request microphone access", async ({ page, request }) => {
  const previous = (await (await request.get("/api/settings")).json()).settings.speech
  await page.addInitScript(() => {
    const observed = { enumerations: 0, requests: 0, stops: 0 }
    Object.defineProperty(window, "micProbe", { value: observed })
    Object.defineProperty(navigator, "mediaDevices", { value: {
      enumerateDevices: async () => {
        observed.enumerations += 1
        return [{ kind: "audioinput", deviceId: observed.requests ? "fixture" : "", label: observed.requests ? "Fixture microphone" : "" }]
      },
      getUserMedia: async () => {
        observed.requests += 1
        return { getTracks: () => [{ stop: () => { observed.stops += 1 } }] }
      },
    } })
  })
  const probe = () => page.evaluate(() => (window as unknown as {
    micProbe: { enumerations: number; requests: number; stops: number }
  }).micProbe)
  await page.goto("/")
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  const settings = page.getByRole("dialog", { name: "Settings", exact: true })
  const models = settings.getByRole("tab", { name: "Models", exact: true })
  const configure = settings.getByRole("button", { name: "Configure Voice input", exact: true })
  const input = page.getByRole("group", { name: "Voice input", exact: true })
  const toggle = input.getByRole("switch", { name: "Voice input", exact: true })
  const microphone = input.getByRole("combobox", { name: "Microphone", exact: true })
  try {
    await models.click()
    expect(await probe()).toEqual({ enumerations: 0, requests: 0, stops: 0 })
    // The panel is closed until the direction is on, so nothing scans devices.
    await expect(microphone).toHaveCount(0)
    await toggle.setChecked(true)
    await expect(microphone).toHaveText("System default")
    await expect.poll(async () => (await probe()).enumerations).toBeGreaterThan(0)
    const first = await probe()
    expect(first.requests).toBe(0)
    // Collapsing releases the panel without turning the direction off.
    await configure.click()
    await expect(microphone).toHaveCount(0)
    await settings.getByRole("tab", { name: "General", exact: true }).click()
    await models.click()
    expect((await probe()).enumerations).toBe(first.enumerations)
    await expect(toggle).toBeChecked()
    await configure.click()
    await expect.poll(async () => (await probe()).enumerations).toBeGreaterThan(first.enumerations)
    expect((await probe()).requests).toBe(0)
    await microphone.click()
    await expect(page.getByRole("option", { name: "Fixture microphone" })).toBeVisible()
    await expect.poll(async () => (await probe()).stops).toBe(1)
    await page.keyboard.press("Escape")
    await microphone.click()
    await expect(page.getByRole("option", { name: "Fixture microphone" })).toBeVisible()
    expect((await probe()).requests).toBe(1)
  } finally {
    await request.put("/api/settings", { data: { speech: previous } })
  }
})

test("inline speech settings hide diagnostics until enabled, then record and play", async ({ page, request }, testInfo) => {
  const previous = (await (await request.get("/api/settings")).json()).settings.speech
  let recordedBytes = 0
  const spoken: string[] = []
  const upstream = createServer((req, res) => {
    void (async () => {
      const chunks: Buffer[] = []
      for await (const chunk of req) chunks.push(Buffer.from(chunk))
      const bytes = Buffer.concat(chunks)
      if (req.url === "/v1/audio/transcriptions") {
        const form = await new Request("http://fixture.invalid/", { method: "POST", headers: { "Content-Type": req.headers["content-type"]! }, body: bytes }).formData()
        const file = form.get("file") as File
        const audio = Buffer.from(await file.arrayBuffer())
        expect(audio.subarray(0, 4).toString()).toBe("RIFF")
        recordedBytes = audio.length
        res.writeHead(200, { "Content-Type": "application/json" }); res.end(JSON.stringify({ text: "fixture transcription" }))
      } else if (req.url === "/v1/audio/speech") {
        spoken.push(JSON.parse(bytes.toString()).input)
        res.writeHead(200, { "Content-Type": "audio/wav" }); res.end(wave())
      } else { res.writeHead(404); res.end() }
    })().catch(() => { res.writeHead(500); res.end() })
  })
  await new Promise<void>(resolve => upstream.listen(0, "127.0.0.1", resolve))
  const address = upstream.address()
  if (!address || typeof address === "string") throw new Error("Speech fixture did not listen")
  try {
    expect((await request.put("/api/settings", { data: { speech: {
      input: { enabled: false, source: "custom", base_url: `http://127.0.0.1:${address.port}/v1`, model: "fixture-asr", recording_format: "wav", device_id: "removed-input" },
      output: { enabled: false, source: "custom", base_url: `http://127.0.0.1:${address.port}/v1`, model: "fixture-tts", format: "wav" },
    } } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const originalStart = MediaRecorder.prototype.start
      MediaRecorder.prototype.start = function (...args) {
        this.addEventListener("dataavailable", event => {
          if (event.data.size) (window as typeof window & { recordingChunk?: boolean }).recordingChunk = true
        })
        return Reflect.apply(originalStart, this, args)
      }
      const originalPlay = AudioBufferSourceNode.prototype.start
      AudioBufferSourceNode.prototype.start = function (...args) {
        if (this.buffer?.length) (window as typeof window & { playedSamples?: number }).playedSamples = this.buffer.length
        return Reflect.apply(originalPlay, this, args)
      }
    })
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const settings = page.getByRole("dialog", { name: "Settings", exact: true })
    await settings.getByRole("tab", { name: "Models", exact: true }).click()
    const input = page.getByRole("group", { name: "Voice input", exact: true })
    const microphone = input.getByRole("combobox", { name: "Microphone", exact: true })
    const record = input.getByRole("button", { name: "Test voice input", exact: true })
    await expect(microphone).toHaveCount(0)
    await expect(record).toHaveCount(0)
    await input.screenshot({ path: testInfo.outputPath("disabled-voice-input.png") })
    await input.getByRole("switch", { name: "Voice input", exact: true }).setChecked(true)
    await expect(microphone).toHaveText("System default")
    await expect(record).toBeEnabled()
    await record.click()
    await expect.poll(() => page.evaluate(() => (window as typeof window & { recordingChunk?: boolean }).recordingChunk)).toBe(true)
    await input.getByRole("button", { name: "Finish and transcribe", exact: true }).click()
    await expect(input.getByLabel("Recognized text")).toHaveValue("fixture transcription")
    expect(recordedBytes).toBeGreaterThan(44)
    expect((await (await request.get("/api/settings")).json()).settings.speech.input.device_id).toBe("removed-input")
    await microphone.click()
    await expect(page.getByRole("option", { name: "Unavailable", exact: true })).toHaveCount(0)
    await page.getByRole("option", { name: "System default", exact: true }).click()
    await expect.poll(async () => (await (await request.get("/api/settings")).json()).settings.speech.input.device_id ?? "").toBe("")
    await settings.getByRole("button", { name: "Configure Voice input", exact: true }).click()
    const output = page.getByRole("group", { name: "Read aloud", exact: true })
    const play = output.getByRole("button", { name: "Test reading", exact: true })
    await expect(play).toHaveCount(0)
    await output.getByRole("switch", { name: "Read aloud", exact: true }).setChecked(true)
    await expect(play).toBeDisabled()
    await output.getByLabel("Text for the reading test").fill("Playback diagnostic")
    await expect(play).toBeEnabled()
    await play.click()
    await expect.poll(() => spoken).toEqual(["Playback diagnostic"])
    await expect.poll(() => page.evaluate(() => (window as typeof window & { playedSamples?: number }).playedSamples ?? 0)).toBeGreaterThan(0)
    await expect(play).toBeVisible()
  } finally {
    await request.put("/api/settings", { data: { speech: previous } })
    upstream.closeAllConnections()
    await new Promise<void>(resolve => upstream.close(() => resolve()))
  }
})

test("selected text plays the saved Chinese or English voice across all of its segments", async ({ page, request }) => {
  const savedSpeech = async () => (await (await request.get("/api/settings")).json()).settings.speech
  const previous = await savedSpeech()
  const upstreamRequests: unknown[] = []
  const appRequests: unknown[] = []
  const upstream = createServer((req, res) => {
    if (req.method !== "POST" || req.url !== "/v1/audio/speech") {
      res.writeHead(404).end()
      return
    }
    void (async () => {
      const chunks: Buffer[] = []
      for await (const chunk of req) chunks.push(Buffer.from(chunk))
      const { input, voice, language } = JSON.parse(Buffer.concat(chunks).toString())
      upstreamRequests.push({ input, voice, ...(language === undefined ? {} : { language }) })
      res.writeHead(200, { "Content-Type": "audio/wav" }).end(wave())
    })().catch(() => { res.destroy() })
  })
  await new Promise<void>(resolve => upstream.listen(0, "127.0.0.1", resolve))
  const address = upstream.address()
  if (!address || typeof address === "string") throw new Error("Speech fixture did not listen")
  try {
    expect((await request.put("/api/settings", { data: { speech: {
      output: { enabled: true, source: "custom", base_url: `http://127.0.0.1:${address.port}/v1`, model: "fixture-tts", format: "wav", voice: "fixture-default" },
      limits: { ...previous.limits, chunk_chars: 8 },
    } } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const start = AudioBufferSourceNode.prototype.start
      AudioBufferSourceNode.prototype.start = function (...args) {
        if (this.buffer?.length) {
          const observed = window as Window & { playedSpeechSegments?: number }
          observed.playedSpeechSegments = (observed.playedSpeechSegments ?? 0) + 1
        }
        return Reflect.apply(start, this, args)
      }
    })
    page.on("request", outgoing => {
      if (outgoing.method() === "POST" && new URL(outgoing.url()).pathname === "/api/audio/speech") {
        appRequests.push(outgoing.postDataJSON())
      }
    })
    await freshConversation(page)
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const settings = page.getByRole("dialog", { name: "Settings", exact: true })
    await settings.getByRole("tab", { name: "Models", exact: true }).click()
    const output = page.getByRole("group", { name: "Read aloud", exact: true })
    await settings.getByRole("button", { name: "Configure Read aloud", exact: true }).click()
    await expect(output.getByLabel("Default voice ID", { exact: true })).toHaveValue("fixture-default")
    await output.getByLabel("Chinese voice ID", { exact: true }).fill("fixture-chinese")
    await output.getByLabel("English voice ID", { exact: true }).fill("fixture-english")
    await expect.poll(async () => (await savedSpeech()).output).toMatchObject({
      voice: "fixture-default", voice_zh: "fixture-chinese", voice_en: "fixture-english",
    })
    await settings.getByRole("button", { name: "Configure Read aloud", exact: true }).click()
    await settings.getByRole("button", { name: "Back to app", exact: true }).click()

    const readSelection = async (text: string, lastSegmentCount: number) => {
      await send(page, text)
      await waitForIdle(page)
      await page.getByTestId("user-message").getByText(text, { exact: true }).selectText()
      const read = page.getByRole("menuitem", { name: "Read aloud", exact: true })
      await read.click()
      await expect.poll(() => page.evaluate(() => (window as Window & { playedSpeechSegments?: number }).playedSpeechSegments ?? 0)).toBe(lastSegmentCount)
      await expect(read).toBeVisible()
    }
    // The first request is English by itself. The entire selection controls its voice.
    await readSelection("OpenAI. 这段话应该用中文朗读。", 3)
    await readSelection("Hello.", 4)
    await readSelection("12345", 5)
    expect(appRequests).toEqual([
      { text: "OpenAI.", language: "zh" }, { text: "这段话应该用中", language: "zh" }, { text: "文朗读。", language: "zh" },
      { text: "Hello.", language: "en" }, { text: "12345" },
    ])
    expect(upstreamRequests).toEqual([
      { input: "OpenAI.", voice: "fixture-chinese" },
      { input: "这段话应该用中", voice: "fixture-chinese" },
      { input: "文朗读。", voice: "fixture-chinese" },
      { input: "Hello.", voice: "fixture-english" },
      { input: "12345", voice: "fixture-default" },
    ])
  } finally {
    upstream.closeAllConnections()
    await new Promise<void>(resolve => upstream.close(() => resolve()))
    await request.put("/api/settings", { data: { speech: previous } })
  }
})

test("read aloud points to the account when billing is declined", async ({ page, request }) => {
  const previous = (await (await request.get("/api/settings")).json()).settings.speech
  const upstream = createServer((req, res) => {
    if (req.method !== "POST" || req.url !== "/v1/audio/speech") {
      res.writeHead(404).end()
      return
    }
    req.resume()
    res.writeHead(402, { "Content-Type": "application/json" }).end(JSON.stringify({
      error: { code: "insufficient_balance", message: "Private billing details" },
    }))
  })
  await new Promise<void>(resolve => upstream.listen(0, "127.0.0.1", resolve))
  const address = upstream.address()
  if (!address || typeof address === "string") throw new Error("Speech fixture did not listen")
  try {
    const baseURL = "http://127.0.0.1:" + address.port + "/v1"
    expect((await request.put("/api/settings", { data: { speech: {
      output: { enabled: true, source: "custom", base_url: baseURL, model: "fixture-tts", format: "mp3" },
    } } })).ok()).toBe(true)
    await freshConversation(page)
    await send(page, "Summarize the current state")
    await waitForIdle(page)
    const readLabel = page.getByRole("button", { name: "Read aloud", exact: true })
    const answer = page.getByTestId("assistant-message").filter({ has: readLabel }).last()
    const read = answer.getByRole("button", { name: "Read aloud", exact: true })
    await answer.hover()
    await read.click()
    await expect(page.getByText("The voice service declined billing for this request. Check the account balance or billing permissions and try again.", { exact: true })).toBeVisible()
    await expect(page.getByText(/check the selected voice model|private billing details/i)).toHaveCount(0)
    await expect(read).toBeEnabled()
  } finally {
    await request.put("/api/settings", { data: { speech: previous } })
    upstream.closeAllConnections()
    await new Promise<void>(resolve => upstream.close(() => resolve()))
  }
})

for (const recordingFormat of ["auto", "wav"] as const) {
test(`speech ${recordingFormat} settings gate real recording, preserve edits and read a completed answer`, async ({ page, request }) => {
  const { speech: previous, ui } = (await (await request.get("/api/settings")).json()).settings
  let receive!: (audio: { data: string; mime: string; size: number }) => void
  const received = new Promise<{ data: string; mime: string; size: number }>((resolve) => { receive = resolve })
  let release!: () => void
  const recognitionGate = new Promise<void>((resolve) => { release = resolve })
  const spoken: string[] = []
  const upstream = createServer((req, res) => {
    void (async () => {
      const chunks: Buffer[] = []
      for await (const chunk of req) chunks.push(Buffer.from(chunk))
      const bytes = Buffer.concat(chunks)
      if (req.url === "/v1/audio/transcriptions") {
        const form = await new Request("http://fixture.invalid/", { method: "POST", headers: { "Content-Type": req.headers["content-type"]! }, body: bytes }).formData()
        const file = form.get("file") as File
        const audio = Buffer.from(await file.arrayBuffer())
        receive({ data: audio.toString("base64"), mime: file.type, size: audio.length })
        await recognitionGate
        res.writeHead(200, { "Content-Type": "application/json" }); res.end(JSON.stringify({ text: "recognized speech" }))
      } else if (req.url === "/v1/audio/speech") {
        spoken.push(JSON.parse(bytes.toString()).input)
        res.writeHead(200, { "Content-Type": "audio/wav" }); res.end(wave())
      } else { res.writeHead(404); res.end() }
    })().catch(() => { res.writeHead(500); res.end() })
  })
  await new Promise<void>((resolve) => upstream.listen(0, "127.0.0.1", resolve))
  const address = upstream.address()
  if (!address || typeof address === "string") throw new Error("Fixture did not listen")
  const baseURL = `http://127.0.0.1:${address.port}/v1`
  try {
    const configured = await request.put("/api/settings", { data: { ui: { ui_font_size: "large" }, speech: {
      input: { enabled: false, source: "custom", base_url: baseURL, model: "fixture-asr", recording_format: recordingFormat, device_id: recordingFormat === "auto" ? "removed-input" : "" },
      output: { enabled: true, source: "custom", base_url: baseURL, model: "fixture-tts", format: "wav" },
      limits: { chunk_chars: 64 },
    } } })
    expect(configured.ok()).toBe(true)
    await freshConversation(page)
    await expect(page.getByLabel("Start voice input")).toHaveCount(0)
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const settings = page.getByRole("dialog", { name: "Settings", exact: true })
    await expect(settings.getByRole("tab", { name: "Speech", exact: true })).toHaveCount(0)
    await settings.getByRole("tab", { name: "Models", exact: true }).click()
    const input = page.getByRole("group", { name: "Voice input", exact: true })
    await input.getByRole("switch", { name: "Voice input", exact: true }).setChecked(true)
    await settings.getByRole("button", { name: "Configure Voice input", exact: true }).click()
    await settings.getByRole("button", { name: "Back to app" }).click()
    await expect(page.getByLabel("Start voice input")).toBeVisible()
    expect((await (await request.get("/api/settings")).json()).settings.speech.input.enabled).toBe(true)
    await composer(page).fill("original draft")
    await page.getByLabel("Start voice input").click()
    await expect(page.getByLabel("Finish and transcribe")).toBeVisible()
    await expect(page.getByTestId("voice-input-control").getByRole("status")).toHaveText("0:01")
    await page.getByLabel("Finish and transcribe").click()
    const captured = await received
    const viewport = page.viewportSize()!
    await page.setViewportSize({ width: 360, height: 820 })
    await expect(page.locator("html")).toHaveAttribute("data-ui-font-size", "large")
    const toolbar = page.locator(".composer-toolbar")
    await expect(toolbar.getByRole("button", { name: "Model", exact: true })).toBeVisible()
    await expect(toolbar.getByTestId("voice-input-control").getByRole("status")).toHaveText("Transcribing…")
    await expect(toolbar.getByLabel("Cancel voice input")).toBeInViewport({ ratio: 1 })
    await expect.poll(() => toolbar.evaluate(bar => {
      const bounds = bar.getBoundingClientRect()
      const controls = Array.from(bar.querySelectorAll<HTMLElement>('.wb-composer-actions :is(button, [role=status])'))
      return controls.filter(control => {
        const rect = control.getBoundingClientRect()
        return rect.left < bounds.left - 1 || rect.right > bounds.right + 1 || control.scrollWidth > control.clientWidth + 1
      }).map(control => control.getAttribute("aria-label") || control.textContent)
    })).toEqual([])
    await page.setViewportSize(viewport)
    expect(captured.size).toBeGreaterThan(100)
    expect(captured.mime).toMatch(/^audio\//)
    const decoded = await page.evaluate(async ({ data }) => {
      const context = new AudioContext()
      try {
        const bytes = Uint8Array.from(atob(data), (char) => char.charCodeAt(0))
        const audio = await context.decodeAudioData(bytes.buffer)
        return { duration: audio.duration, channels: audio.numberOfChannels, sampleRate: audio.sampleRate }
      } finally { await context.close() }
    }, captured)
    expect(decoded.duration).toBeGreaterThan(0.5)
    expect(decoded.channels).toBeGreaterThan(0)
    if (recordingFormat === "wav") {
      expect(captured.mime).toBe("audio/wav")
      expect(Buffer.from(captured.data, "base64").subarray(0, 4).toString()).toBe("RIFF")
      expect(decoded.channels).toBe(1)
    }
    await composer(page).fill("edited during recognition")
    await expect(page.getByLabel("Send", { exact: true })).toBeDisabled()
    release()
    await expect(composer(page)).toHaveValue("edited during recognition recognized speech")
    await waitForDraftSaved(page)
    await send(page, "Summarize the current state")
    await waitForIdle(page)
    const answer = page.getByTestId("assistant-message").filter({ has: page.getByLabel("Read aloud", { exact: true }) }).last()
    await answer.hover()
    await answer.getByLabel("Read aloud", { exact: true }).click()
    await expect.poll(() => spoken.length).toBeGreaterThan(0)
    await expect(answer.getByLabel("Read aloud", { exact: true })).toBeVisible()
    expect(spoken.every((text) => [...text].length <= 64)).toBe(true)
    expect(spoken.join(" ")).not.toContain("```")
    expect(spoken.join(" ")).not.toContain("https://")
  } finally {
    release()
    await request.put("/api/settings", { data: { speech: previous, ui: { ui_font_size: ui.ui_font_size } } })
    upstream.closeAllConnections()
    await new Promise<void>((resolve) => upstream.close(() => resolve()))
  }
})
}

test.describe("inline speech", () => {
  for (const action of ["insert", "switch", "remove", "forward", "backward", "edit"]) test("transcription after " + action, async ({ page, request, baseURL }) => {
    const previous = (await (await request.get("/api/settings")).json()).settings.speech
    try {
      const input = { enabled: true, source: "custom", base_url: baseURL + "/v1", model: "fixture-asr", recording_format: "wav" }
      expect((await request.put("/api/settings", { data: { speech: { input } } })).ok()).toBeTruthy()
      await freshConversation(page)
      const box = composer(page)
      await box.evaluate(el => el.dispatchEvent(new CustomEvent("insert-quote", { detail: "A" })))
      await expect(box.getByTestId("inline-quote-pill")).toBeVisible()
      await page.keyboard.insertText("q")
      await box.press("Control+Home")
      await page.keyboard.insertText("R")
      await box.press("Control+End")
      const range = action === "forward" || action === "backward"
      if (range) {
        await page.keyboard.insertText("乙丙")
        if (action === "forward") {
          await box.press("ArrowLeft")
          await box.press("ArrowLeft")
        }
        for (let i = 0; i < 2; i++) await box.press(action === "forward" ? "Shift+ArrowRight" : "Shift+ArrowLeft")
        await expect.poll(() => page.evaluate(() => String(getSelection()))).toBe("乙丙")
      }
      let release!: () => void
      const wait = new Promise<void>(resolve => { release = resolve })
      await page.route("**/api/audio/transcriptions**", async route => {
        await wait
        await route.fulfill({ json: { text: "X" } })
      })
      await page.getByLabel("Start voice input").click()
      await expect(page.getByLabel("Finish and transcribe")).toBeVisible()
      await page.waitForTimeout(1100)
      const pending = page.waitForRequest("**/api/audio/transcriptions**")
      await page.getByLabel("Finish and transcribe").click()
      await pending
      if (action === "switch") {
        await page.getByRole("button", { name: "New conversation", exact: true }).click()
        await box.fill("other")
      } else if (action === "edit") {
        await box.press("End")
        await page.keyboard.type("!")
      } else if (action === "remove") {
        await box.getByTestId("inline-quote-pill").hover()
        await box.getByRole("button").click()
      }
      release()
      if (range) {
        await expect(box).toHaveText("R“A×qX乙丙")
        await box.press("ControlOrMeta+z")
        await expect(box).toHaveText("R“A×q乙丙")
        await expect.poll(() => page.evaluate(() => String(getSelection()))).toBe("乙丙")
      } else if (action === "insert") {
        await expect(box).toHaveText("R“A×qX")
        await waitForDraftSaved(page)
        await box.press("ControlOrMeta+z")
        await expect(box).toHaveText("R“A×q")
        await page.keyboard.type("X")
        await expect(box).toHaveText("R“A×qX")
      } else {
        await expect(page.getByRole("alert").filter({ hasText: "Transcript not inserted" })).toContainText("X")
        if (action === "switch") await expect(box).toHaveValue("other")
        else await expect(box).toHaveText(action === "edit" ? "R“A×q!" : "Rq")
      }
    } finally {
      await request.put("/api/settings", { data: { speech: previous } })
    }
  })
})
