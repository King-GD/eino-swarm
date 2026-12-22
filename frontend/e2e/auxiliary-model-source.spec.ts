import { expect, test } from "@playwright/test"

test("read aloud follows the conversation across preset and direct Gateway billing", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_AUXILIARY_SOURCE !== "1", "requires the auxiliary-source gateway fixture")
  await page.addInitScript(() => {
    const start = AudioBufferSourceNode.prototype.start
    AudioBufferSourceNode.prototype.start = function (...args) {
      (window as Window & { spokenSamples?: number }).spokenSamples = this.buffer?.length
      return Reflect.apply(start, this, args)
    }
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByTestId("thread-row").filter({ hasText: "Completed reply" }).getByTestId("row-label").click()
  const choice = page.getByLabel("Model", { exact: true })
  const current = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const dismiss = page.getByRole("region", { name: "Notifications" }).getByRole("button", { name: "Dismiss" })
  const threadId = await current.getAttribute("data-id")
  expect(threadId).toBeTruthy()
  const verifyAuxiliary = async (wanted: string, probability: string) => {
    const response = await request.post("/api/threads/" + threadId + "/translation", { data: { text: "Text to translate" } })
    expect(response.ok()).toBe(true)
    expect((await response.json()).text).toBe(wanted)
    const decision = await request.post("/api/threads/" + threadId + "/decision")
    expect(decision.ok()).toBe(true)
    expect((await decision.json()).text).toBe("proceed " + probability)
  }
  const read = async (providerId: string, want: number) => {
    const label = page.getByRole("button", { name: "Read aloud", exact: true })
    const answer = page.getByTestId("assistant-message").filter({ has: label }).last()
    await answer.hover()
    const pending = page.waitForResponse(response => new URL(response.url()).pathname === "/api/audio/speech")
    await answer.getByRole("button", { name: "Read aloud", exact: true }).click()
    const response = await pending
    expect(response.status()).toBe(want)
    const query = new URL(response.url()).searchParams
    expect(query.get("thread_id")).toBe(threadId)
    expect(query.get("provider_id")).toBe(providerId)
  }
  await read("gateway:fixture-preset", 402)
  await expect(page.getByText(/check the account balance or billing permissions/i)).toBeVisible()
  await dismiss.click()
  await verifyAuxiliary("Preset translation", "0.25")

  await choice.click()
  await page.getByRole("option", { name: /direct-chat/ }).click()
  await expect(choice).toContainText("direct-chat")
  await expect.poll(async () => (await (await request.get("/api/threads/" + threadId)).json()).thread.provider_id).toBe("gateway:fixture-native")
  await read("gateway:fixture-native", 200)
  await expect.poll(() => page.evaluate(() => (window as Window & { spokenSamples?: number }).spokenSamples ?? 0)).toBeGreaterThan(0)
  await read("gateway:fixture-native", 429)
  await expect(page.getByText("The voice service limit was reached. Try again later.")).toBeVisible()
  await dismiss.click()
  await verifyAuxiliary("Native translation", "0.75")

  await choice.click()
  await page.getByRole("option", { name: /conversation/i }).click()
  await expect.poll(async () => (await (await request.get("/api/threads/" + threadId)).json()).thread.provider_id).toBe("gateway:fixture-preset")
  await read("gateway:fixture-preset", 402)
  await expect(current).toHaveAttribute("data-id", threadId!)
})

test("a personal conversation follows the signed-in translator until explicitly overridden", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_AUXILIARY_SOURCE !== "1", "requires the auxiliary-source gateway fixture")
  const { settings } = await (await request.get("/api/settings")).json()
  const personal = settings.models.providers.find((row: { model: string }) => row.model === "own-chat")
  const created = await request.post("/api/threads", { data: { title: "Personal", provider_id: personal.id, model: personal.model } })
  expect(created.ok()).toBeTruthy()
  const { thread } = await created.json()
  const translate = async () => {
    const response = await request.post("/api/threads/" + thread.id + "/translation", { data: { text: "input", translation_mode: "bilingual" } })
    expect(response.ok()).toBeTruthy()
    return (await response.json()).text
  }
  const openSettings = async () => {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    await page.getByRole("tab", { name: "Models", exact: true }).click()
  }
  try {
    await openSettings()
    const picker = page.getByLabel("Translation Provider", { exact: true })
    await expect(picker).toContainText("Follow Gateway default · direct-translate")
    expect(await translate()).toBe("Native translation")
    await picker.click()
    await page.getByRole("option", { name: /own-chat/ }).click()
    await expect.poll(async () => (await (await request.get("/api/settings")).json()).settings.models.bindings.translation?.model).toBe("own-chat")
    await openSettings()
    await expect(picker).toContainText("own-chat")
    expect(await translate()).toBe("own-chat")
    await page.getByRole("group", { name: "Translation", exact: true }).getByRole("button", { name: "Use default" }).click()
    await expect.poll(async () => (await (await request.get("/api/settings")).json()).settings.models.bindings.translation).toBeUndefined()
    await openSettings()
    await expect(picker).toContainText("Follow Gateway default · direct-translate")
    expect(await translate()).toBe("Native translation")
    expect((await (await request.get("/api/threads/" + thread.id)).json()).thread.provider_id).toBe(personal.id)
  } finally {
    await request.put("/api/settings", { data: { models: { bindings: settings.models.bindings } } })
    await request.delete("/api/threads/" + thread.id)
  }
})
