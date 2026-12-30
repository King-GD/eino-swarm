import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, send, waitForIdle } from "./session"

test("a next step clicked in planning keeps its scope through the shared draft save", async ({ page, request }) => {
  await freshConversation(page)
  await send(page, "Review status")
  await waitForIdle(page)
  const chip = page.getByTestId("next-step-chips").getByRole("button").first()
  await expect(chip).toBeEnabled()
  const text = await chip.textContent()
  const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(id).toBeTruthy()
  const base = `/api/threads/${id}`
  const plan = async (plan_mode: boolean) => {
    expect((await request.patch(base, { data: { plan_mode } })).ok()).toBe(true)
  }
  const banner = page.getByTestId("plan-banner")
  await plan(true)
  await expect(banner).toBeVisible()
  const path = `/api/composer/drafts/${encodeURIComponent(`thread:${id}`)}`
  let delayed = false
  await page.route("**" + path, async (route) => {
    if (!delayed && route.request().method() === "PUT") {
      delayed = true
      await plan(false)
      await expect(banner).toHaveCount(0)
    }
    await route.continue()
  })
  const endpoint = new RegExp(`${base}/(turns|deliver|steer)$`)
  const pending = page.waitForResponse((r) => r.request().method() === "POST" && endpoint.test(r.url()))
  await chip.click()
  const response = await pending
  expect(delayed).toBe(true)
  expect(response.status()).toBe(409)
  expect(response.request().postDataJSON()).toMatchObject({ text, planning_only: true })
  expect((await response.json()).code).toBe("plan_changed")
  const turns = async () => (await (await request.get(base + "/turns")).json()).turns
  expect(await turns()).toHaveLength(1)
  await expectEditorText(composer(page), text!)
  await expect.poll(async () => (await (await request.get(path)).json()).draft)
    .toMatchObject({ text, state: "editing", planning_only: true })
  await expect(chip).toBeDisabled()
  const status = page.getByTestId("composer-draft-status")
  await status.getByRole("button", { name: "Return to planning" }).click()
  await expect(banner).toBeVisible()
  await composer(page).press("Enter")
  await expect(page.getByTestId("composer-dock").getByTestId("ask-card")).toBeVisible({ timeout: 30_000 })
  expect(await turns()).toHaveLength(2)
  expect((await request.post(base + "/interrupt")).status()).toBe(202)
  await waitForIdle(page)
})
