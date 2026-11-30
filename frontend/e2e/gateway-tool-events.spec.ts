import { expect, test } from "@playwright/test"

import { composer, freshConversation, reloadOpenConversation, waitForIdle } from "./session"

test("desktop shows named hosted tool status before the parent response ends", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_GATEWAY_TOOL_EVENTS !== "1", "requires the negotiated Gateway stream fixture")
  await freshConversation(page)
  await composer(page).fill("Check the fixture record")
  await composer(page).press("Enter")
  const notices = page.getByTestId("transcript").getByTestId("cloud-tool-notice")
  await expect(notices.filter({ hasText: "mcp_icp_query · Started" })).toBeVisible()
  const completed = notices.filter({ hasText: "Look up Sample Industries · Completed" })
  await expect(completed).toBeVisible()
  await expect(completed).toContainText("9007199254740993")
  await page.screenshot({ path: info.outputPath("before-icp-timeout.png"), animations: "disabled" })
  expect((await request.post("/__fixture/release")).status()).toBe(204)
  await waitForIdle(page)
  await expect(notices.filter({ hasText: "mcp_icp_query · Failed" })).toBeVisible()
  await expect(notices).toHaveCount(2)
  await page.screenshot({ path: info.outputPath("after-icp-timeout.png"), animations: "disabled" })
  await reloadOpenConversation(page)
  await expect(notices.filter({ hasText: "mcp_icp_query · Failed" })).toBeVisible()
  await expect(completed).toContainText('"organization":"Sample Industries"')
  await expect(notices).toHaveCount(2)
})
