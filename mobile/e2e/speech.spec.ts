import { fixtureCapabilities } from "../src/test/capabilities"
import { mockVoicePairing } from "../src/lib/mock-speech"
import { expect, test, type Page } from "@playwright/test"

test.use({ permissions: ["microphone"] })

const input = (page: Page) => page.getByLabel("消息", { exact: true })
const start = (page: Page) => page.getByRole("button", { name: "开始语音输入", exact: true })
const panel = (page: Page) => page.getByRole("group", { name: "语音输入", exact: true })

async function record(page: Page) {
  await start(page).click()
  await expect(panel(page).getByRole("button", { name: "完成并转为文字" })).toBeEnabled()
  await expect(panel(page)).toContainText("1 秒")
  await panel(page).getByRole("button", { name: "完成并转为文字" }).click()
}

test("the idle microphone stays level with the one-line composer", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&speech=local")
  const field = await input(page).boundingBox()
  const mic = await start(page).boundingBox()
  expect(field).not.toBeNull()
  expect(mic).not.toBeNull()
  expect(Math.round(mic!.height)).toBe(Math.round(field!.height))
  expect(Math.round(mic!.y)).toBe(Math.round(field!.y))
})

test("disabled PC speech shows no microphone or read action", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&speech=off")
  await expect(input(page)).toBeVisible()
  await expect(start(page)).toHaveCount(0)
  await expect(page.getByRole("button", { name: "朗读", exact: true })).toHaveCount(0)
})

test("a real browser recording crosses local audio chunks and edits only the original draft", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=0&speech=local&speech_delay=1200")
  await input(page).fill("existing draft")
  await record(page)
  await expect(page.getByRole("status", { name: "", exact: true }).filter({ hasText: "正在识别" })).toBeVisible()
  await input(page).fill("edited while recognizing")
  await expect(input(page)).toHaveValue("edited while recognizing Voice draft")
  await expect(page.getByTestId("transcript")).not.toContainText("Voice draft")
  await page.screenshot({ path: info.outputPath("local-transcription-editable-draft.png") })
  await start(page).click()
  await expect(panel(page)).toBeVisible()
  expect(await page.evaluate(() => (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())).toBe(true)
  await expect(panel(page)).toHaveCount(0)
  await expect(input(page)).toHaveValue("edited while recognizing Voice draft")
})

test("a completed local reply decodes and plays audio, then Stop releases playback", async ({ page }, info) => {
  await page.goto("/?mock=1&tick=0&speech=local")
  await input(page).fill("complete this offline request")
  await page.locator("form button[type=submit]").click()
  const read = page.getByRole("button", { name: "朗读", exact: true }).last()
  await expect(read).toBeVisible()
  await read.click()
  const stop = page.getByRole("button", { name: "停止朗读", exact: true })
  await expect(stop).toHaveAttribute("data-playback-state", "playing")
  await page.screenshot({ path: info.outputPath("local-audio-playing.png") })
  await stop.click()
  await expect(page.getByRole("button", { name: "停止朗读", exact: true })).toHaveCount(0)
  await expect(page.getByRole("alert")).toHaveCount(0)
})

async function pairedGateway(page: Page) {
  let transcriptions = 0
  let synthesis = 0
  const user = { id: mockVoicePairing.ownerID, username: "voice-owner", approval_status: "approved", enabled: true }
  const device = { id: mockVoicePairing.mobileID, expires_at: "2099-01-01T00:00:00Z" }
  const gateway = "/client/models/v1/gateway"
  await page.addInitScript(({ user, device }) => {
    const origin = location.origin
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, token: "agm_" + "a".repeat(64), user, device }))
  }, { user, device })
  await page.route("**/client/api/v1/**", async (route) => {
    const url = new URL(route.request().url()), path = url.pathname
    const models = {
      source_id: "gateway:voice-preset-mobile", source_kind: "gateway", label: "Preset", execution: "phone",
      api_base_url: url.origin + "/v1", catalog_url: url.origin + "/v1/models", api_access_enabled: true,
      defaults: { speech: "preset-speech", transcription: "preset-transcription" },
    }
    const gateway_models = {
      ...models, source_id: "gateway:voice-original-mobile", label: "Gateway",
      api_base_url: url.origin + gateway, catalog_url: url.origin + gateway + "/models",
      defaults: { speech: "speech", transcription: "transcription" },
    }
    const data = path.endsWith("/capabilities") ? fixtureCapabilities() : path.endsWith("/auth/me") ? { user, device }
      : path.endsWith("/bootstrap") ? { user, device, capabilities_url: url.origin + "/client/api/v1/capabilities", models, gateway_models, pairlink: { enabled: false, hub_url: url.origin, redeem_url: url.origin + "/pairlink/v1/pairings/redeem", info_url: url.origin + "/pairlink/v1/info", websocket_url: url.origin.replace(/^http/, "ws") + "/pairlink/v1/ws" }, heartbeat_interval: 30, presence_ttl: 90 } : []
    await route.fulfill({ contentType: "application/json", body: JSON.stringify({ data }) })
  })
  await page.route("**/models", (route) => route.fulfill({ json: { data: [{ id: "chat", model_type: "chat" }] } }))
  await page.route("**/audio/transcriptions", async (route) => {
    transcriptions += 1
    expect(new URL(route.request().url()).pathname).toBe(gateway + "/audio/transcriptions")
    expect(route.request().headers().authorization).toBe("Bearer agm_" + "a".repeat(64))
    const wire = route.request().postDataBuffer()!
    expect(wire.toString()).toContain('name="model"\r\n\r\ntranscription')
    const fileStart = wire.indexOf(Buffer.from('name="file"'))
    const bodyStart = wire.indexOf(Buffer.from("\r\n\r\n"), fileStart) + 4
    const boundary = route.request().headers()["content-type"].split("boundary=")[1]
    const bodyEnd = wire.indexOf(Buffer.from("\r\n--" + boundary), bodyStart)
    const bytes = wire.subarray(bodyStart, bodyEnd)
    const decoded = await page.evaluate(async (base64) => {
      const context = new AudioContext()
      try { const data = Uint8Array.from(atob(base64), (char) => char.charCodeAt(0)); const audio = await context.decodeAudioData(data.buffer); return { channels: audio.numberOfChannels, duration: audio.duration } }
      finally { await context.close() }
    }, bytes.toString("base64"))
    expect(decoded.channels).toBeGreaterThan(0)
    expect(decoded.duration).toBeGreaterThan(0)
    await route.fulfill({ contentType: "application/json", body: JSON.stringify({ text: "Gateway voice draft" }) })
  })
  await page.route("**/audio/speech", async (route) => {
    synthesis += 1
    expect(new URL(route.request().url()).pathname).toBe(gateway + "/audio/speech")
    expect(route.request().headers().authorization).toBe("Bearer agm_" + "a".repeat(64))
    expect(route.request().postDataJSON()).toMatchObject({ model: "speech", response_format: "pcm", stream_format: "sse" })
    const data = Buffer.alloc(24000 * 2 * 4)
    for (let index = 0; index < data.length; index += 2) data.writeInt16LE(Math.round(1200 * Math.sin(index / 2 * Math.PI * 2 * 440 / 24000)), index)
    await route.fulfill({ contentType: "audio/pcm", body: data })
  })
  return { transcriptions: () => transcriptions, synthesis: () => synthesis }
}

test("a paired desktop model uses the matching Mobile Gateway for dictation and playback", async ({ page }, info) => {
  const counts = await pairedGateway(page)
  await page.goto("/?mock=1&tick=0&speech=paired-gateway&speech_format=pcm")
  await expect(start(page)).toBeVisible()
  await record(page)
  await expect(input(page)).toHaveValue("Gateway voice draft")
  expect(counts.transcriptions()).toBe(1)
  await page.locator("form button[type=submit]").click()
  await page.getByRole("button", { name: "朗读", exact: true }).last().click()
  const stop = page.getByRole("button", { name: "停止朗读", exact: true })
  await expect(stop).toHaveAttribute("data-playback-state", "playing")
  expect(counts.synthesis()).toBe(1)
  await page.screenshot({ path: info.outputPath("phone-direct-gateway-speech.png") })
  await stop.click()
})

async function settings(page: Page) {
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByRole("button", { name: "菜单", exact: true }).click()
  await page.getByRole("menuitem", { name: "本机设置" }).click()
  return page.getByRole("dialog", { name: "本机设置" })
}

for (const pc of ["off", "local"]) test(`phone chooses its own Gateway over ${pc} PC input and keeps device preferences`, async ({ page }, info) => {
  const counts = await pairedGateway(page)
  const received: string[] = []
  await page.exposeFunction("observeVoice", (op: string) => { received.push(op) })
  await page.addInitScript(() => window.addEventListener("mock-speech-received", event => {
    void (window as unknown as { observeVoice: (op: string) => Promise<void> }).observeVoice((event as CustomEvent).detail)
  }))
  await page.goto("/?mock=1&tick=0&speech=paired-gateway&observe_voice&fail_transcription&pc_voice=" + pc)
  await expect(start(page)).toHaveAttribute("title", "手机网关")
  await record(page)
  await expect(input(page)).toHaveValue("Gateway voice draft")
  expect(counts.transcriptions()).toBe(1)
  expect(received).toEqual([])
  const dialog = await settings(page)
  const toggle = dialog.getByRole("switch", { name: "语音输入" })
  await expect(toggle).toBeChecked()
  if (pc === "off") {
    await toggle.click()
    await page.reload()
    await expect(input(page)).toBeVisible()
    await expect(start(page)).toHaveCount(0)
    await settings(page)
    await expect(toggle).not.toBeChecked()
    return
  }
  await dialog.getByRole("radio", { name: /使用这台电脑/ }).check()
  await page.screenshot({ path: info.outputPath("input-settings.png") })
  await page.reload()
  await expect(start(page)).toHaveAttribute("title", "Walkthrough PC")
  await record(page)
  const once = panel(page).getByRole("button", { name: "仅本次使用网关" })
  await expect(once).toBeVisible()
  expect(received).toContain("put")
  expect(received.filter(op => op === "audio_transcribe")).toHaveLength(1)
  expect(counts.transcriptions()).toBe(1)
  await page.screenshot({ path: info.outputPath("confirm-once.png") })
  await once.click()
  await expect(input(page)).toHaveValue("Gateway voice draft")
  expect(counts.transcriptions()).toBe(2)
  await expect(start(page)).toHaveAttribute("title", "Walkthrough PC")
})
