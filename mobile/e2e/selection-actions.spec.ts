import { expect, test } from "@playwright/test"
import { fixtureCapabilities } from "../src/test/capabilities"

for (const mode of ["local", "account"] as const) test(`${mode} selected passages use the Chinese and English voices configured on the phone`, async ({ page }, info) => {
  const user = { id: "voice-owner", username: "voice-owner", approval_status: "approved", enabled: true }
  const device = { id: "voice-mobile", expires_at: "2099-01-01T00:00:00Z" }
  const token = "agm_" + "a".repeat(64)
  const voiceCatalog = "/client/models/v1/preset/models"
  const capabilities = fixtureCapabilities()
  capabilities.sources.preset!.capabilities.speech!.audio_parameters_version = 1
  await page.addInitScript(({ user, device, token, mode }) => {
    const origin = location.origin
    if (mode === "account") {
      localStorage.removeItem("zwai.phone.mode")
      // Only a PC bound to this device can open the account-mode inbox.
      const write = Storage.prototype.setItem
      Storage.prototype.setItem = function (key, value) {
        if (key === "zwai.remote.links") value = JSON.stringify(JSON.parse(value).map((link: { fingerprint: string }) =>
          link.fingerprint === "walkthrough" ? { ...link, gatewayOrigin: origin, gatewayOwnerID: user.id, gatewayMobileID: device.id, gatewayHostID: "selected-pc" } : link))
        write.call(this, key, value)
      }
    }
    localStorage.setItem("zwai.phone.locale", "zh")
    localStorage.setItem("zwai.phone.gateway.origin", origin)
    localStorage.setItem("zwai.phone.gateway.session", JSON.stringify({ origin, token, user, device }))
  }, { user, device, token, mode })
  await page.route(/\/client\/(api\/v1\/|models\/v1\/preset\/models$)/, async route => {
    const { origin, pathname } = new URL(route.request().url())
    const data = pathname.endsWith("/capabilities") ? capabilities
      : pathname.endsWith("/auth/me") ? { user, device }
        : pathname.endsWith("/bootstrap") ? {
          user, device, capabilities_url: origin + "/client/api/v1/capabilities",
          models: { source_id: "gateway:voice", source_kind: "gateway", label: "Voice", execution: "phone",
            api_base_url: origin + "/v1", catalog_url: origin + "/v1/models", client_catalog_url: origin + voiceCatalog,
            api_access_enabled: true, defaults: { speech: "speech", transcription: "transcription" } },
          pairlink: { enabled: false, hub_url: origin, redeem_url: origin + "/pairlink/v1/pairings/redeem",
            info_url: origin + "/pairlink/v1/info", websocket_url: origin.replace(/^http/, "ws") + "/pairlink/v1/ws" },
          heartbeat_interval: 30, presence_ttl: 90,
        } : pathname === voiceCatalog ? [{ id: "chat", model_type: "chat" }, {
          id: "speech", model_type: "speech", audio: { version: 1, revision: "voices-1", status: "configured", parameters: {
            voice: { values: ["default-speaker", "speaker-zh", "speaker-en"], default: "default-speaker", configurable: true,
              profiles: { "speaker-zh": { name: "Evening", gender: "male" }, "speaker-en": { name: "Morning", gender: "female" } } },
            response_format: { values: ["pcm"], default: "pcm", configurable: false },
            stream_format: { values: ["audio"], default: "audio", configurable: false },
          } },
        }] : {}
    await route.fulfill({ json: { data } })
  })
  await page.route("**/v1/models", route => route.fulfill({ json: { data: [{ id: "chat", model_type: "chat" }] } }))
  const spoken: unknown[] = []
  const pcm = Buffer.alloc(24000 * 2 * 3)
  for (let index = 0; index < pcm.length; index += 2) pcm.writeInt16LE(Math.round(Math.sin(index * Math.PI / 80) * 1200), index)
  await page.route("**/v1/audio/speech", async route => {
    expect(route.request().headers().authorization).toBe("Bearer " + token)
    spoken.push(route.request().postDataJSON())
    await route.fulfill({ contentType: "audio/pcm", body: pcm })
  })

  await page.goto("/?mock=1&tick=0&speech=gateway&speech_format=pcm")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  if (mode === "account") {
    await page.getByRole("button", { name: "用户中心", exact: true }).click()
  } else {
    await page.getByRole("button", { name: "菜单", exact: true }).click()
    await page.getByRole("menuitem", { name: "用户中心", exact: true }).click()
  }
  const center = page.getByRole("dialog", { name: "用户中心", exact: true })
  await expect(center).toBeVisible()
  if (mode === "account") {
    await expect(center.getByLabel("手机直聊联网工具", { exact: true })).toHaveCount(0)
    await expect(center.getByText("transcription", { exact: false })).toHaveCount(0)
  }
  const settings = center.getByTestId("speech-status")
  await expect(settings).toBeVisible()
  await settings.locator("summary").filter({ hasText: "语音朗读" }).click()
  await settings.getByRole("combobox", { name: "中文音色" }).selectOption("value:speaker-zh")
  await settings.getByRole("combobox", { name: "英文音色" }).selectOption("value:speaker-en")
  await expect(settings.getByRole("option", { name: "Evening · 男声 · speaker-zh" }).first()).toBeAttached()
  await expect(settings.getByRole("option", { name: "Morning · 女声 · speaker-en" }).first()).toBeAttached()
  for (const language of ["中文", "英文", "默认"]) {
    await settings.getByRole("button", { name: "试听" + language + "音色" }).tap()
    const stop = settings.getByRole("button", { name: "停止试听" })
    await expect(stop).toHaveAttribute("data-playback-state", "playing")
    await stop.tap()
  }
  expect(spoken.splice(0)).toEqual([
    { model: "speech", input: expect.stringMatching(/\p{Script=Han}/u), voice: "speaker-zh" },
    { model: "speech", input: expect.stringMatching(/[a-z]/i), voice: "speaker-en" },
    { model: "speech", input: expect.stringMatching(/\p{Script=Han}/u) },
  ])
  expect(await settings.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
  await settings.screenshot({ path: info.outputPath("localized-voice-settings.png") })
  await page.reload()

  const passages = ["请保留两台主机。", "Keep both hosts."]
  const prompt = passages.join(" ")
  await page.getByLabel("消息", { exact: true }).fill(prompt)
  await page.locator("form button[type=submit]").click()
  const source = page.getByTestId("transcript").getByText(prompt, { exact: true })
  const toolbar = page.getByRole("toolbar", { name: "选中文字操作" })
  for (const [index, passage] of passages.entries()) {
    await source.evaluate((element, selectedText) => {
      const node = element.firstChild!
      const start = node.textContent!.indexOf(selectedText)
      const range = document.createRange()
      range.setStart(node, start)
      range.setEnd(node, start + selectedText.length)
      window.getSelection()?.removeAllRanges()
      window.getSelection()?.addRange(range)
      document.dispatchEvent(new Event("selectionchange"))
    }, passage)
    await toolbar.getByRole("button", { name: "朗读", exact: true }).tap()
    const stop = toolbar.getByRole("button", { name: "停止朗读" })
    await expect(stop).toHaveAttribute("data-playback-state", "playing")
    await page.screenshot({ path: info.outputPath(`selected-voice-${index + 1}.png`) })
    await stop.tap()
  }
  expect(spoken).toEqual([
    { model: "speech", input: passages[0], voice: "speaker-zh" },
    { model: "speech", input: passages[1], voice: "speaker-en" },
  ])
})

for (const theme of ["light", "dark"] as const) {
  test(`${theme} selected text actions stay readable and inside a narrow phone`, async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme })
    await page.setViewportSize({ width: 320, height: 640 })
    await page.goto("/?mock=1&tick=0&speech=local&speech_delay=800")
    const input = page.getByLabel("消息", { exact: true })
    await input.fill("show result")
    await page.getByRole("button", { name: /^(跟进|发送)$/ }).click()
    const source = page.getByTestId("transcript").getByText("Here is what changed:")
    await expect(source).toBeVisible()
    await source.evaluate((element) => {
      const range = document.createRange()
      range.selectNodeContents(element)
      window.getSelection()?.removeAllRanges()
      window.getSelection()?.addRange(range)
      document.dispatchEvent(new Event("selectionchange"))
    })
    const menu = page.locator("[data-phone-quote-action]")
    const toolbar = menu.getByRole("toolbar", { name: "选中文字操作" })
    await expect(toolbar).toBeVisible()
    await expect(toolbar.getByRole("button", { name: "朗读", exact: true })).toBeVisible()
    await expect(toolbar.getByRole("button", { name: "翻译", exact: true })).toBeVisible()
    expect((await toolbar.boundingBox())!.height).toBeLessThanOrEqual(54)
    const colors = await menu.evaluate((element) => {
      const style = getComputedStyle(element)
      const rgb = (color: string) => color.match(/[\d.]+/g)!.slice(0, 3).map(Number).map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4 })
      const luminance = (color: string) => { const [r, g, b] = rgb(color); return 0.2126 * r + 0.7152 * g + 0.0722 * b }
      const a = luminance(style.color), b = luminance(style.backgroundColor)
      return { background: style.backgroundColor, contrast: (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05) }
    })
    expect(colors.background).not.toBe("rgba(0, 0, 0, 0)")
    expect(colors.contrast).toBeGreaterThanOrEqual(4.5)
    for (const button of await toolbar.getByRole("button").all()) {
      const box = await button.boundingBox()
      expect(box).not.toBeNull()
      expect(box!.width).toBeGreaterThanOrEqual(44)
      expect(box!.height).toBeGreaterThanOrEqual(44)
      expect(box!.x).toBeGreaterThanOrEqual(0)
      expect(box!.x + box!.width).toBeLessThanOrEqual(320)
    }
    await page.screenshot({ path: info.outputPath(`selection-${theme}.png`) })
    await toolbar.getByRole("button", { name: "朗读", exact: true }).click()
    await expect(toolbar.getByRole("button", { name: "停止朗读" })).toHaveAttribute("data-playback-state", "loading")
    await expect(toolbar.getByRole("button", { name: "停止朗读" })).toHaveAttribute("data-playback-state", "playing")
    await toolbar.getByRole("button", { name: "停止朗读" }).click()
    await toolbar.getByRole("button", { name: "翻译", exact: true }).click()
    await expect(menu.getByRole("region", { name: "译文" })).toContainText("离线选区翻译。")
    await expect(page.getByTestId("quote-chip")).toHaveCount(0)
    await expect(input).toHaveValue("")
    const box = await menu.boundingBox()
    expect(box!.y).toBeGreaterThanOrEqual(0)
    expect(box!.y + box!.height).toBeLessThanOrEqual(640)
    await page.screenshot({ path: info.outputPath(`translation-${theme}.png`) })
    await toolbar.getByRole("button", { name: "加入对话" }).click()
    await expect(menu).toHaveCount(0)
    await expect(page.getByTestId("quote-comment-sheet")).toContainText("Here is what changed:")
    await page.getByTestId("selection-note-confirm").click()
    await page.getByTestId("quote-chip").click()
    await expect(page.getByTestId("quote-details")).toContainText("Here is what changed:")
  })
}

test("expanded thinking text offers add to chat", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=0&history=reasoning-only")
  const transcript = page.getByTestId("transcript")
  await transcript.getByTestId("phone-thought-toggle").click()
  const body = transcript.getByTestId("phone-thought")
  await expect(body).toBeVisible()
  await body.evaluate((element) => {
    const range = document.createRange()
    range.selectNodeContents(element)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  })
  const menu = page.locator("[data-phone-quote-action]")
  await expect(menu.getByRole("button", { name: "加入对话" })).toBeVisible()
  await menu.getByRole("button", { name: "加入对话" }).click()
  await expect(page.getByTestId("quote-comment-sheet")).toContainText("Reading the current shape before touching it.")
  await page.getByTestId("selection-note-confirm").click()
  await page.getByTestId("quote-chip").click()
  await expect(page.getByTestId("quote-details")).toContainText("Reading the current shape before touching it.")
})

test("worker selections can be read, translated and added to the parent draft", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "zh"))
  await page.goto("/?mock=1&tick=150&history=streamed-agents&speech=local&speech_delay=800")
  await page.getByRole("button", { name: /子 Agent.*3/ }).tap()
  await page.getByTestId("agent-roster").getByRole("button", { name: /worker-1/ }).tap()
  const transcript = page.getByTestId("transcript")
  const source = transcript.getByText("Worker evidence", { exact: true })
  await expect(source).toBeInViewport()
  await source.evaluate((element) => {
    const range = document.createRange()
    range.selectNodeContents(element)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  })

  const toolbar = page.getByRole("toolbar", { name: "选中文字操作" })
  await expect(toolbar).toBeInViewport()
  await toolbar.getByRole("button", { name: "朗读", exact: true }).tap()
  await expect(toolbar.getByRole("button", { name: "停止朗读" })).toHaveAttribute("data-playback-state", "playing")
  await toolbar.getByRole("button", { name: "停止朗读" }).tap()
  await toolbar.getByRole("button", { name: "翻译" }).tap()
  await expect(page.getByRole("region", { name: "译文" })).toContainText("离线选区翻译。")
  await expect(source).toBeInViewport()
  await expect(page.getByTestId("quote-chip")).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("worker-selection-translation.png") })

  await toolbar.getByRole("button", { name: "加入对话" }).tap()
  await expect(toolbar).toHaveCount(0)
  await expect(page.getByTestId("quote-comment-sheet")).toContainText("Worker evidence")
  await page.getByTestId("selection-note-confirm").tap()
  await expect(transcript).not.toContainText("Worker evidence")
  await expect(page.getByRole("button", { name: /子 Agent.*3/ })).toBeVisible()
  await expect(page.getByLabel("消息", { exact: true })).toHaveValue("")
  await page.getByTestId("quote-chip").tap()
  await expect(page.getByTestId("quote-details")).toContainText("Worker evidence")
})

test("changing the highlighted occurrence clears the previous translation without expanding the quote", async ({ page }) => {
  await page.goto("/?mock=1&tick=0")
  const sentence = "A seal swims. Please seal the envelope."
  await page.getByLabel("消息", { exact: true }).fill(sentence)
  await page.locator("form button[type=submit]").click()
  const source = page.getByTestId("transcript").getByText(sentence, { exact: true })
  const toolbar = page.getByRole("toolbar", { name: "选中文字操作" })
  const translation = page.getByRole("region", { name: "译文" })
  const highlight = (offset: number) => source.evaluate((element, offset) => {
    const node = element.firstChild!
    const range = document.createRange()
    range.setStart(node, offset)
    range.setEnd(node, offset + "seal".length)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  }, offset)
  await source.scrollIntoViewIfNeeded()
  await highlight(sentence.indexOf("seal"))
  await toolbar.getByRole("button", { name: "翻译" }).tap()
  await expect(translation).toContainText("离线选区翻译。")
  await highlight(sentence.lastIndexOf("seal"))
  await expect(translation).toHaveCount(0)
  await toolbar.getByRole("button", { name: "翻译" }).tap()
  await expect(translation).toContainText("离线选区翻译。")
  await toolbar.getByRole("button", { name: "加入对话" }).tap()
  await expect(page.getByTestId("quote-comment-sheet")).toContainText("seal")
  await page.getByTestId("selection-note-confirm").tap()
  await page.getByTestId("quote-chip").tap()
  await expect(page.getByTestId("quote-details")).toContainText("seal")
})

test("English phone UI offers Translate for Chinese and English on a narrow screen", async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem("zwai.phone.locale", "en"))
  await page.setViewportSize({ width: 320, height: 640 })
  await page.goto("/?mock=1&tick=0&speech=local")
  const input = page.getByLabel("Message", { exact: true })
  const chinese = "到站后请下车。"
  const phrase = "get off"
  const message = chinese + " Please get off at the next stop."
  // Place a full turn above the selection so both ends of the viewport are scrollable.
  await input.fill("Earlier message")
  await page.locator("form button[type=submit]").click()
  await expect(page.getByTestId("transcript").getByText("Here is what changed:")).toBeVisible()
  await input.fill(message)
  await page.locator("form button[type=submit]").click()
  await expect(page.getByTestId("transcript").getByText("Here is what changed:")).toHaveCount(2)
  const body = page.getByTestId("transcript").getByText(message, { exact: true })
  const menu = page.locator("[data-phone-quote-action]")
  const actions = menu.getByRole("toolbar", { name: "Selected text actions" })
  const result = menu.getByRole("region", { name: "Translation" })
  for (const [text, reply] of [[chinese, "Offline translation."], [phrase, "Offline explanation.\n离线双语释义。"]]) {
    // Keep the selected line visible near the composer, with room for one row.
    await body.evaluate((el, text) => {
      const viewport = el.closest('[data-testid="transcript"]')!
      const node = el.firstChild!
      const start = node.textContent!.indexOf(text)
      const range = document.createRange()
      range.setStart(node, start)
      range.setEnd(node, start + text.length)
      viewport.scrollTop += range.getBoundingClientRect().bottom - viewport.getBoundingClientRect().bottom + 90
      window.getSelection()!.removeAllRanges()
      window.getSelection()!.addRange(range)
      document.dispatchEvent(new Event("selectionchange"))
    }, text)
    await expect(result).toBeHidden()
    const translate = actions.getByRole("button", { name: "Translate" })
    await expect(translate).toBeInViewport({ ratio: 0.999 })
    const selectedLineFits = () => body.evaluate((el, text) => {
      const viewport = el.closest('[data-testid="transcript"]')!.getBoundingClientRect()
      const menu = document.querySelector("[data-phone-quote-action]")!
      const panel = menu.getBoundingClientRect()
      const node = el.firstChild!
      const start = node.textContent!.indexOf(text)
      const range = document.createRange()
      range.setStart(node, start)
      range.setEnd(node, start + text.length)
      const line = range.getBoundingClientRect()
      return line.top >= viewport.top && line.bottom <= Math.min(panel.top, viewport.bottom) &&
        panel.bottom <= menu.parentElement!.getBoundingClientRect().bottom
    }, text)
    await expect.poll(selectedLineFits).toBe(true)
    await page.screenshot({ path: info.outputPath(text === phrase ? "select-english.png" : "select-chinese.png") })
    await translate.tap()
    await expect(result).toHaveText(reply)
    await expect.poll(selectedLineFits).toBe(true)
    await expect(menu).toBeInViewport({ ratio: 0.999 })
    expect(await menu.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await expect(page.getByTestId("quote-chip")).toHaveCount(0)
  }
  await page.screenshot({ path: info.outputPath("translation-en-narrow.png") })
  await actions.getByRole("button", { name: "Add to chat" }).tap()
  await expect(page.getByTestId("quote-comment-sheet")).toContainText(phrase)
  await page.getByTestId("selection-note-confirm").tap()
  await page.getByTestId("quote-chip").tap()
  await expect(page.getByTestId("quote-details")).toContainText(phrase)
})
