import { expect, test } from "@playwright/test"

import { freshConversation, send } from "./session"

test("a request involving another computer stays in the ordinary desktop conversation", async ({ page }) => {
  // An older server may still advertise the retired proposal surface.
  await page.route("**/api/meta", async (route) => {
    const response = await route.fetch()
    const meta = await response.json()
    await route.fulfill({ response, json: { ...meta, capabilities: { ...meta.capabilities, peer_drafts: true } } })
  })
  await freshConversation(page)

  const text = "Please continue the Atlas project’s latest task from the studio computer."
  const started = page.waitForResponse((response) =>
    response.request().method() === "POST" && /\/api\/threads\/[^/]+\/deliver$/.test(response.url()),
    { timeout: 5000 },
  )
  await send(page, text)
  const response = await started
  expect(response.ok()).toBe(true)
  expect(response.request().postDataJSON()).toMatchObject({ text })
  await expect(page.getByTestId("transcript").getByText(text, { exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Other devices", exact: true })).toHaveCount(0, { timeout: 2000 })
  await expect(page.getByRole("button", { name: "Desktop delegations", exact: true })).toHaveCount(0, { timeout: 2000 })
})
