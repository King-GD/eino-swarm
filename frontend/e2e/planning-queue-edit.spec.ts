import { expect, test, type Page, type APIRequestContext } from "@playwright/test"
import { composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

async function queuedWhilePlanning(page: Page, request: APIRequestContext) {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const input = composer(page)
  await input.fill("/plan inspect pending work")
  await input.press("Enter")
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  const text = "Check the next record"
  const posted = await request.post(base + "/followups", { data: { text } })
  expect(posted.status()).toBe(202)
  const { followup } = await posted.json()
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
  await page.getByTestId("plan-banner").getByRole("button", { name: "Leave planning" }).click()
  await expect(page.getByTestId("plan-banner")).toHaveCount(0)
  await reloadOpenConversation(page)
  const edit = page.getByRole("button", { name: `Edit queued message: ${text}` })
  await expect(edit).toBeEnabled()
  const draft = `/api/composer/drafts/${encodeURIComponent(`thread:${id}`)}`
  const queue = base + "/followups"
  return { base, text, edit, draft, queue, row: queue + "/" + followup.id, input }
}

test("pulling a planning request into the composer keeps its restriction after a reload", async ({ page, request }) => {
  const { base, text, edit, draft, input } = await queuedWhilePlanning(page, request)
  await edit.click()
  await expect(input).toHaveValue(text)
  await expect(page.getByTestId("followup-queue")).toHaveCount(0)
  await reloadOpenConversation(page)
  await expect(input).toHaveValue(text)
  await expect(input).toBeEnabled()
  const status = page.getByTestId("composer-draft-status")
  const attempts: number[] = []
  page.on("response", (r) => {
    if (r.request().method() === "POST" && new RegExp(`${base}/(turns|deliver|steer)$`).test(r.url())) attempts.push(r.status())
  })
  await input.press("Enter")
  await expect.poll(async () => (await status.isVisible()) || attempts.length > 0).toBe(true)
  expect(attempts).toEqual([])
  expect((await (await request.get(draft)).json()).draft).toMatchObject({ text, state: "editing", planning_only: true })
  await status.getByRole("button", { name: "Return to planning" }).click()
  await expect(page.getByTestId("plan-banner")).toBeVisible()
  await input.press("Enter")
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect(attempts).toEqual([202])
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})

for (const stage of ["save", "remove"] as const) {
  test(`an edit during queue draft ${stage} keeps the new queue revision`, async ({ page, request }) => {
    const { edit, draft, row, queue, text, input } = await queuedWhilePlanning(page, request)
    const next = "Inspect a different record"
    const method = stage === "save" ? "PUT" : "DELETE"
    const target = stage === "save" ? draft : row
    let edited = false
    await page.route(`**${target}*`, async route => {
      if (!edited && route.request().method() === method) {
        edited = true
        expect((await request.patch(row, { data: { text: next } })).status()).toBe(200)
      }
      await route.continue()
    })
    const pending = page.waitForResponse(r => r.url().includes(target) && r.request().method() === method)
    await edit.click()
    const result = await pending
    expect(edited).toBe(true)
    expect(result.status()).toBe(409)
    expect((await (await request.get(queue)).json()).followups).toMatchObject([{ text: next }])
    await expect(page.getByTestId("followup-queue")).toContainText(next)
    if (stage === "save") {
      await expect(input).toHaveValue("")
    } else {
      await expect(input).toHaveValue(text)
      await expect(input).toBeDisabled()
      await expect(page.getByTestId("composer-draft-status")).toContainText("send status is unknown")
    }
  })
}
