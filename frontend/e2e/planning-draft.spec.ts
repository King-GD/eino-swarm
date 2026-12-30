import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

test("a refused planning message still requires planning after a reload", async ({ page, request }) => {
  await freshConversation(page)
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const path = `/api/composer/drafts/${encodeURIComponent(`thread:${id}`)}`
  const saved = async () => (await (await request.get(path)).json()).draft
  const plan = async (plan_mode: boolean) => {
    expect((await request.patch(base, { data: { plan_mode } })).ok()).toBe(true)
  }
  await plan(true)
  await reloadOpenConversation(page)
  const banner = page.getByTestId("plan-banner")
  await expect(banner).toBeVisible()
  const input = composer(page)
  const text = "Review outstanding changes"
  await input.fill(text)
  const endpoint = new RegExp(`${base}/(turns|deliver|steer)$`)
  const response = () => page.waitForResponse((r) => r.request().method() === "POST" && endpoint.test(r.url()))
  await page.route(endpoint, async (route) => {
    if (route.request().method() === "POST") await plan(false)
    await route.continue()
  })
  const first = response()
  await input.press("Enter")
  expect((await first).status()).toBe(409)
  await expect.poll(saved).toMatchObject({ text, state: "editing" })
  await page.unroute(endpoint)
  await reloadOpenConversation(page)
  await expect(banner).toHaveCount(0)
  await expectEditorText(input, text)
  await expect(input).toBeEnabled()

  const retries: number[] = []
  page.on("response", (r) => {
    if (r.request().method() === "POST" && endpoint.test(r.url())) retries.push(r.status())
  })
  const messages: string[] = []
  page.on("request", (r) => {
    if (r.method() === "POST" && endpoint.test(r.url())) messages.push(r.url())
  })
  await input.press("Enter")
  const status = page.getByTestId("composer-draft-status")
  await expect.poll(async () => (await status.isVisible()) || retries.length > 0).toBe(true)
  expect(retries).toHaveLength(0)
  expect(messages).toHaveLength(0)
  await expect(status).toBeVisible()
  await expect(page.getByTestId("composer-dock").getByRole("button", { name: "Send", exact: true })).toBeDisabled()
  expect(await saved()).toMatchObject({ text, state: "editing", planning_only: true })
  await status.getByRole("button", { name: "Return to planning" }).click()
  await expect(banner).toBeVisible()
  await expect(status).toHaveCount(0)
  await expectEditorText(input, text)
  const admitted = response()
  await input.press("Enter")
  const sent = await admitted
  expect(sent.status()).toBe(202)
  expect(sent.request().postDataJSON()).toMatchObject({ text, planning_only: true })
  expect(messages).toHaveLength(1)
  await expect.poll(saved).toMatchObject({ text: "", state: "editing" })
  expect((await saved()).planning_only).toBeFalsy()
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})
