import { expect, test } from "@playwright/test"
import { composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

for (const action of ["send", "remove", "clear"] as const) {
  test(`an edit from a second client survives a stale ${action} click`, async ({ page, request }) => {
    await freshConversation(page)
    const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    const base = `/api/threads/${id}`
    const queue = base + "/followups"
    const input = composer(page)
    await input.fill("Review both summaries.")
    await input.press("Enter")
    await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible()
    const text = "Summarize the selected items"
    const queued = await request.post(queue, { data: { text } })
    expect(queued.status()).toBe(202)
    const { followup } = await queued.json()
    const row = queue + "/" + followup.id
    expect((await request.post(base + "/interrupt")).status()).toBe(202)
    await waitForIdle(page)
    await reloadOpenConversation(page)
    const tray = page.getByTestId("followup-queue")
    await expect(tray).toContainText(text)
    const steer = action === "send"
    if (!steer) {
      await tray.getByRole("button", { name: action === "clear" ? "Clear queue" : "Remove queued message: " + text, exact: true }).click()
      await expect(page.getByRole("dialog")).toBeVisible()
    }
    const replacement = "Prepare a different draft"
    const target = steer ? row + "/steer" : row
    const method = steer ? "POST" : "DELETE"
    // The displayed choice belongs to the original revision. Let another
    // client change it after the click, before the PC admits our request.
    await page.route(`**${target}*`, async route => {
      if (route.request().method() === method) {
        expect((await request.patch(row, { data: { text: replacement } })).status()).toBe(200)
      }
      await route.continue()
    })
    const response = page.waitForResponse(r => r.request().method() === method && new URL(r.url()).pathname === target)
    if (steer) await tray.getByRole("button", { name: "Steer: " + text, exact: true }).click()
    else await page.getByRole("dialog").getByRole("button", { name: action === "clear" ? "Clear queue" : "Remove", exact: true }).click()
    const result = await response
    expect(result.status()).toBe(409)
    expect((await result.json()).code).toBe("draft_followup_changed")
    await expect(tray).toContainText(replacement)
    expect((await (await request.get(base + "/turns")).json()).turns).toHaveLength(1)
    expect((await (await request.get(queue)).json()).followups).toMatchObject([{ id: followup.id, text: replacement }])
  })
}
