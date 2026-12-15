import { expect, test } from "@playwright/test"
import { composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

test("a stopped planning request stays queued until planning resumes", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  await composer(page).fill("/plan inspect the outstanding entries")
  await composer(page).press("Enter")
  const banner = page.getByTestId("plan-banner")
  await expect(banner).toBeVisible()
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  // A second client queues a message while this client has a pending question.
  const text = "Review the second set of records"
  const posted = await request.post(base + "/followups", { data: { text } })
  expect(posted.status()).toBe(202)
  const { followup } = await posted.json()
  const path = base + "/followups/" + followup.id + "/steer"
  const stop = async () => {
    const stopped = await request.post(base + "/interrupt")
    expect(stopped.status()).toBe(202)
    await waitForIdle(page)
  }
  await stop()
  await banner.getByRole("button", { name: "Leave planning" }).click()
  await expect(banner).toHaveCount(0)
  await reloadOpenConversation(page)
  const tray = page.getByTestId("followup-queue")
  await expect(tray).toContainText(text)
  const insert = async () => {
    const response = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith(path))
    await tray.getByRole("button", { name: `Steer: ${text}` }).click()
    return response
  }
  const refused = await insert()
  expect(refused.status()).toBe(409)
  expect((await refused.json()).code).toBe("followup_planning_required")
  await expect(page.getByText(/Return to planning to send it/).first()).toBeVisible()
  await expect(tray).toContainText(text)
  const turns = async () => (await (await request.get(base + "/turns")).json()).turns
  expect(await turns()).toHaveLength(1)
  expect((await request.patch(base, { data: { plan_mode: true } })).ok()).toBe(true)
  await reloadOpenConversation(page)
  await expect(banner).toBeVisible()
  expect((await insert()).status()).toBe(202)
  await expect(tray).toHaveCount(0)
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect(await turns()).toHaveLength(2)
  await stop()
})
