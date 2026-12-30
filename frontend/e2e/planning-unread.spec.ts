import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, waitForIdle } from "./session"

test("editing unread planning input keeps its scope when the turn stops", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const banner = page.getByTestId("plan-banner")
  expect((await request.patch(base, { data: { plan_mode: true } })).ok()).toBe(true)
  await expect(banner).toBeVisible()
  const opened = await request.post(base + "/turns", { data: { text: "Check pending work", planning_only: true } })
  expect(opened.status()).toBe(202)
  const { turn } = await opened.json()
  // The current generation must already own its inputs. Anything
  // posted sooner can be read by this first request.
  await expect.poll(async () => {
    const { events } = await (await request.get(base + "/log")).json()
    return events.some((ev: { kind: string }) => ev.kind === "generation_started")
  }, { intervals: [5, 10] }).toBe(true)
  const text = "Check the second entry"
  const pending = await request.post(base + "/deliver", {
    data: { mode: "steer", expected_turn_id: turn.id, text, planning_only: true },
  })
  expect(pending.status()).toBe(202)
  const queued = page.getByTestId("queued-steers")
  await expect(queued).toContainText(text)
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  await queued.getByTestId("queued-steer-edit").click()
  await expect(queued).toHaveCount(0)
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
  await banner.getByRole("button", { name: "Leave planning" }).click()
  await expect(banner).toHaveCount(0)
  const input = composer(page)
  await expectEditorText(input, text)
  await expect(input).toBeEnabled()
  const status = page.getByTestId("composer-draft-status")
  const attempts: number[] = []
  page.on("response", r => {
    if (r.request().method() === "POST" && new RegExp(`${base}/(turns|deliver|steer)$`).test(r.url())) attempts.push(r.status())
  })
  await input.press("Enter")
  await expect.poll(async () => (await status.isVisible()) || attempts.length > 0).toBe(true)
  expect(attempts).toEqual([])
  const path = `/api/composer/drafts/${encodeURIComponent(`thread:${id}`)}`
  expect((await (await request.get(path)).json()).draft).toMatchObject({ text, planning_only: true })
  await status.getByRole("button", { name: "Return to planning" }).click()
  await expect(banner).toBeVisible()
  await input.press("Enter")
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect(attempts).toEqual([202])
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})
