import { once } from "node:events"
import { createServer } from "node:http"

import { expect, test } from "@playwright/test"

import { freshConversation, reloadOpenConversation } from "./session"

test("an authorized LOCAL account can hide its only personal provider and refresh while it is offline", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_PROVIDER_VISIBILITY !== "1", "requires the real LOCAL account fixture")
  let online = true
  let discoveries = 0
  const upstream = createServer((req, res) => {
    if (req.url !== "/v1/models" || req.headers.authorization !== "Bearer fixture-key") {
      res.writeHead(401).end()
      return
    }
    discoveries++
    if (!online) {
      req.socket.destroy()
      return
    }
    res.writeHead(200, { "Content-Type": "application/json" })
    res.end(JSON.stringify({ data: [{ id: "studio-chat" }, { id: "studio-extra" }] }))
  })
  upstream.listen(0, "127.0.0.1")
  await once(upstream, "listening")

  try {
    const address = upstream.address()
    if (!address || typeof address === "string") throw new Error("fixture has no TCP address")
    const savedProvider = {
      id: "lmstudio", label: "LM Studio", base_url: `http://127.0.0.1:${address.port}/v1`,
      api_key: "fixture-key", model: "studio-chat", catalog: ["studio-chat", "studio-extra"],
      model_context: { "studio-extra": 16384 }, enabled: true,
    }
    expect((await request.put("/api/settings", {
      data: {
        models: { default: savedProvider.id, providers: [savedProvider] },
        ui: { locale: "en", welcome_dismissed: true },
      },
    })).ok()).toBe(true)
    const provider = async () => {
      const { settings } = await (await request.get("/api/settings")).json()
      return settings.models.providers[0]
    }
    const openSettings = async () => {
      await page.getByRole("button", { name: "Settings", exact: true }).click()
      const dialog = page.getByRole("dialog")
      await dialog.getByRole("tab", { name: "Models", exact: true }).click()
      return {
        dialog,
        toggle: dialog.getByRole("switch", { name: "Show LM Studio in the composer" }),
        close: () => dialog.getByRole("button", { name: "Back to app" }).click(),
      }
    }

    await freshConversation(page)
    const threadId = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    expect(threadId).toBeTruthy()
    const thread = async () => (await (await request.get(`/api/threads/${threadId}`)).json()).thread
    const picker = page.getByLabel("Model", { exact: true })
    await picker.click()
    await expect(page.getByRole("option", { name: "partner-chat" })).toBeVisible()
    await page.getByRole("option", { name: "studio-chat" }).click()
    await expect.poll(thread).toMatchObject({ provider_id: savedProvider.id, model: "studio-chat" })

    online = false
    const initial = await openSettings()
    await expect(initial.toggle).toBeEnabled()
    await expect(initial.toggle).toBeChecked()
    await initial.toggle.click()
    await expect(initial.toggle).not.toBeChecked()
    await initial.close()
    await expect(initial.dialog).toBeHidden()
    await expect.poll(provider).toMatchObject({ enabled: false, catalog: savedProvider.catalog, has_api_key: true })

    await picker.click()
    const refresh = page.getByRole("button", { name: "Refresh models", exact: true })
    const refreshed = page.waitForResponse((r) => r.url().endsWith("/api/models/refresh"))
    await refresh.click()
    expect((await refreshed).status()).toBe(204)
    await expect(refresh).toBeEnabled()
    expect(discoveries).toBe(0)
    await expect(page.getByRole("option", { name: "studio-chat" })).toHaveCount(0)
    await expect(page.getByRole("option", { name: "partner-chat" })).toBeVisible()
    await page.keyboard.press("Escape")

    await reloadOpenConversation(page)
    await expect(picker).toContainText("studio-chat")
    await expect.poll(thread).toMatchObject({ provider_id: savedProvider.id, model: "studio-chat" })
    const reloaded = await openSettings()
    await expect(reloaded.toggle).not.toBeChecked()
    online = true
    await reloaded.toggle.click()
    await reloaded.close()
    await expect(reloaded.dialog).toBeHidden()
    await expect.poll(provider).toMatchObject({
      enabled: true, base_url: savedProvider.base_url, model: savedProvider.model,
      catalog: savedProvider.catalog, model_context: savedProvider.model_context, has_api_key: true,
    })
    await picker.click()
    await expect(page.getByRole("option", { name: "studio-extra" })).toBeVisible()
    const onlineRefresh = page.waitForResponse((r) => r.url().endsWith("/api/models/refresh"))
    await refresh.click()
    expect((await onlineRefresh).status()).toBe(204)
    expect(discoveries).toBe(1)
  } finally {
    upstream.close()
    upstream.closeAllConnections()
  }
})
