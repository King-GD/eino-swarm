import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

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

test("leaving planning while a message is in flight keeps the draft out of execution", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const plan = async (plan_mode: boolean) => {
    expect((await request.patch(base, { data: { plan_mode } })).ok()).toBe(true)
  }
  await plan(true)
  await reloadOpenConversation(page)
  await expect(page.getByTestId("plan-banner")).toBeVisible()
  const input = composer(page)
  const text = "Review the remaining records"
  await input.fill(text)
  const routePattern = new RegExp(`${base}/(turns|deliver|steer)$`)
  await page.route(routePattern, async (route) => {
    if (route.request().method() !== "POST") return route.continue()
    await plan(false)
    await route.continue()
  })
  const sent = page.waitForResponse((r) => r.request().method() === "POST" && routePattern.test(r.url()))
  await input.press("Enter")
  const refused = await sent
  expect(refused.request().postDataJSON()).toMatchObject({ text, planning_only: true })
  expect(refused.status()).toBe(409)
  expect((await refused.json()).code).toBe("plan_changed")
  await expectEditorText(input, text)
  await expect(input).toBeEnabled()
  await expect(page.getByText(/send status is unknown/i)).toHaveCount(0)
  await expect(page.getByText(/Planning ended before this message arrived/).first()).toBeVisible()
  const turns = async () => (await (await request.get(base + "/turns")).json()).turns ?? []
  expect(await turns()).toHaveLength(0)
  await page.unroute(routePattern)
  await plan(true)
  await expect(page.getByTestId("plan-banner")).toBeVisible()
  await input.press("Enter")
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect(await turns()).toHaveLength(1)
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})

test("a planning send keeps the original mode while its attachment uploads", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  expect((await request.patch(base, { data: { plan_mode: true } })).ok()).toBe(true)
  await reloadOpenConversation(page)
  const banner = page.getByTestId("plan-banner")
  await expect(banner).toBeVisible()
  await page.route(`**${base}/files`, async (route) => {
    if (route.request().method() === "POST") {
      expect((await request.patch(base, { data: { plan_mode: false } })).ok()).toBe(true)
      await expect(banner).toHaveCount(0)
    }
    await route.continue()
  })
  const text = "Check the attached records."
  const name = "first-page.txt"
  await composer(page).fill(text)
  await page.getByTestId("file-input").setInputFiles({ name, mimeType: "text/plain", buffer: Buffer.from("original bytes") })
  const sent = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith(base + "/deliver"))
  await composer(page).press("Enter")
  const refused = await sent
  expect(refused.request().postDataJSON()).toMatchObject({ text, planning_only: true, files: [expect.stringContaining(name)] })
  expect(refused.status()).toBe(409)
  expect((await refused.json()).code).toBe("plan_changed")
  await expect(composer(page)).toBeEnabled()
  await expectEditorText(composer(page), text)
  await expect(page.getByTestId("composer-attachments")).toContainText(name)
  await reloadOpenConversation(page)
  await expectEditorText(composer(page), text)
  await expect(composer(page)).toBeEnabled()
  await expect(page.getByTestId("composer-attachments")).toContainText(name)
  expect((await (await request.get(base + "/turns")).json()).turns ?? []).toHaveLength(0)
})
