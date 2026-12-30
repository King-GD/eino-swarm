import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, send, statusBadge } from "./session"

for (const alreadyStopped of [false, true]) {
  test(`Stop responds and catches up when the live stream misses cancellation (${alreadyStopped ? "already idle" : "accepted"})`, async ({ page, request }) => {
    let streams = 0
    await page.route(/\/api\/threads\/[^/]+\/events\?/, async (route) => {
      if (++streams > 1) return route.continue()
      // Keep the first connection from automatically reconnecting during this case.
      await route.fulfill({
        contentType: "text/event-stream",
        body: 'retry: 600000\nevent: ready\ndata: {"seq":0,"status":{"running":false}}\n\n',
      })
    })
    let release = () => {}
    const held = new Promise<void>((resolve) => { release = resolve })
    let stopStatus: number | undefined
    await page.route("**/api/threads/*/interrupt", async (route) => {
      const response = await route.fetch()
      stopStatus = response.status()
      await held
      await route.fulfill({ response })
    })

    await freshConversation(page)
    await expect.poll(() => streams).toBe(1)
    const prompt = "Prepare an offline summary"
    await send(page, prompt)
    const thread = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    expect(thread).toBeTruthy()
    if (alreadyStopped) {
      expect((await request.post(`/api/threads/${thread}/interrupt`)).status()).toBe(202)
      await expect.poll(async () => {
        const { status } = await (await request.get(`/api/threads/${thread}`)).json()
        return status.running
      }).toBe(false)
    }
    try {
      await page.getByRole("button", { name: "Stop", exact: true }).click({ timeout: 3000 })
      await expect(page.getByRole("button", { name: "Stopping…" })).toBeDisabled({ timeout: 3000 })
      await expect(page.getByTestId("lex-hint")).toBeVisible()
      await expect(page.getByTestId("lex-hint")).toHaveText("Stopping…")
      await expect.poll(() => stopStatus).toBe(alreadyStopped ? 409 : 202)
      await expect(statusBadge(page)).toContainText("Working")
      await composer(page).fill("Keep this unsent draft")
    } finally {
      release()
    }
    await expect(statusBadge(page)).toContainText("Idle", { timeout: 8000 })
    expect(streams).toBe(2)
    await expect(page.getByTestId("transcript")).toContainText(prompt)
    await expectEditorText(composer(page), "Keep this unsent draft")
    const { turns } = await (await request.get(`/api/threads/${thread}/turns`)).json()
    expect(turns).toMatchObject([{ status: "cancelled" }])
  })
}
