import { expect, test, type Locator } from "@playwright/test"

import { composer, freshConversation, reloadOpenConversation, statusBadge, waitForIdle } from "./session"

test.beforeEach(async ({ request }) => {
  test.skip(process.env.ZWAI_E2E_GATEWAY_TOOL_EVENTS !== "1", "requires the negotiated Gateway stream fixture")
  const account = async () => (await (await request.get("/api/meta")).json()).account_models
  if ((await account())?.state === "ready") return
  expect((await request.post("/api/remote/login", { data: {} })).status()).toBe(202)
  let verification = ""
  await expect.poll(async () => {
    const status = await (await request.get("/api/remote/status")).json()
    verification = status.login?.verification_uri ?? ""
    return status.login?.state
  }).toBe("authorization_pending")
  expect(verification).toMatch(/^http:\/\/127\.0\.0\.1:\d+\/admin\/api\/v1\/auth\/sso\/tool-fixture\/start\?/)
  expect((await request.get(verification)).status()).toBe(204)
  await expect.poll(account, { timeout: 15_000 }).toMatchObject({ state: "ready", username: "fixture-reviewer" })
})

test("desktop shows named hosted tool status before the parent response ends", async ({ page, request }, info) => {
  await freshConversation(page)
  await composer(page).fill("Check the fixture record")
  await composer(page).press("Enter")
  const notices = page.getByTestId("transcript").getByTestId("cloud-tool-notice")
  const icp = notices.filter({ hasText: "mcp_icp_query" })
  await expect(icp).toContainText("mcp_icp_query · Started")
  await expect(icp.getByText("company: Sample Industries · region: Sample Region", { exact: true })).toBeVisible()
  await expect(icp).not.toContainText("limit")
  const completed = notices.filter({ hasText: "mcp_company_search · Completed" })
  await expect(completed).toBeVisible()
  await expect(completed.getByText("Look up Sample Industries", { exact: true })).toBeVisible()
  await expect(completed).not.toContainText("9007199254740993")
  const alias = notices.filter({ hasText: "Record review · Completed" })
  await expect(alias.getByText("Checking the authorized record", { exact: true })).toBeVisible()
  await expect(alias).not.toContainText(/mcp_company_info|\{/)
  await page.screenshot({ path: info.outputPath("before-icp-timeout.png"), animations: "disabled" })
  expect((await request.post("/__fixture/release")).status()).toBe(204)
  await waitForIdle(page)
  await expect(notices.filter({ hasText: "mcp_icp_query · Failed" })).toBeVisible()
  await expect(icp.getByText("The tool request timed out after 30 seconds.", { exact: true })).toBeVisible()
  await expect(notices).toHaveCount(3)
  await page.screenshot({ path: info.outputPath("after-icp-timeout.png"), animations: "disabled" })
  await reloadOpenConversation(page)
  await expect(notices.filter({ hasText: "mcp_icp_query · Failed" })).toBeVisible()
  await expect(icp.getByText("The tool request timed out after 30 seconds.", { exact: true })).toBeVisible()
  await expect(completed.getByText("Look up Sample Industries", { exact: true })).toBeVisible()
  await expect(completed).not.toContainText('"organization":"Sample Industries"')
  await expect(icp).toContainText("company: Sample Industries · region: Sample Region")
  await expect(alias).toContainText("Checking the authorized record")
  await expect(notices).toHaveCount(3)
})

test("desktop separates interleaved same-name child thoughts, tools and answers live and after reload", async ({ page, request }, info) => {
  await freshConversation(page)
  await composer(page).fill("Compare the two fixture records in parallel")
  await composer(page).press("Enter")

  const transcript = page.getByTestId("transcript")
  const groups = transcript.getByTestId("gateway-agent-activity")
  await expect(groups).toHaveCount(2)
  const first = groups.nth(0)
  const second = groups.nth(1)
  const thought = (group: Locator) => group.getByTestId("thought-toggle")
  const lookup = (group: Locator, status: string) => group.getByTestId("cloud-tool-notice").filter({ hasText: `Record lookup · ${status}` })
  const answer = (group: Locator, record: string) => group.getByTestId("assistant-message").getByText(`Answer for record ${record}.`, { exact: true })
  const mainAnswerText = "Main answer uses the available evidence."
  const timeoutText = "The tool request timed out after 30 seconds."

  await expect(statusBadge(page)).toContainText("Working")
  await expect(first).toContainText("Record reviewer")
  await expect(second).toContainText("Record reviewer")
  await expect(lookup(first, "Started")).toBeVisible()
  await expect(lookup(second, "Completed")).toBeVisible()
  await expect(answer(second, "B")).toBeVisible()
  await expect(answer(first, "B")).toHaveCount(0)
  await expect(transcript.getByText(mainAnswerText, { exact: true })).toHaveCount(0)

  await thought(first).click()
  await thought(second).click()
  await expect(first.getByTestId("thought-scroll")).toHaveText("Thought for record A.")
  await expect(second.getByTestId("thought-scroll")).toHaveText("Thought for record B.")
  await page.screenshot({ path: info.outputPath("parallel-children-live.png"), animations: "disabled" })

  expect((await request.post("/__fixture/release-children")).status()).toBe(204)
  await waitForIdle(page)
  await expect(lookup(first, "Failed").getByText(timeoutText, { exact: true })).toBeVisible()
  await expect(second.getByText(timeoutText, { exact: true })).toHaveCount(0)
  await expect(answer(first, "A")).toBeVisible()
  const mainAnswer = transcript.getByText(mainAnswerText, { exact: true })
  await expect(mainAnswer).toBeVisible()
  await expect(groups.getByText(mainAnswerText, { exact: true })).toHaveCount(0)
  const parentThought = transcript.locator('[data-testid="thought-toggle"]:not([data-testid="gateway-agent-activity"] *)')
  await parentThought.click()
  await expect(transcript.getByText("Main thought stays on the parent.", { exact: true })).toBeVisible()
  await expect(groups.getByText("Main thought stays on the parent.", { exact: true })).toHaveCount(0)

  await reloadOpenConversation(page)
  await expect(groups).toHaveCount(2)
  await expect(lookup(first, "Failed").getByText(timeoutText, { exact: true })).toBeVisible()
  await expect(lookup(second, "Completed")).toBeVisible()
  await expect(answer(first, "A")).toBeVisible()
  await expect(answer(second, "B")).toBeVisible()
  await expect(mainAnswer).toBeVisible()
  await thought(first).click()
  await thought(second).click()
  await expect(first.getByTestId("thought-scroll")).toHaveText("Thought for record A.")
  await expect(second.getByTestId("thought-scroll")).toHaveText("Thought for record B.")
  await page.screenshot({ path: info.outputPath("parallel-children-reloaded.png"), animations: "disabled" })
})

test("desktop keeps the completed hosted receipt when the parent stream drops", async ({ page, request }) => {
  await freshConversation(page)
  await composer(page).fill("Summarize the interrupted fixture")
  await composer(page).press("Enter")

  const transcript = page.getByTestId("transcript")
  const completed = transcript.getByTestId("cloud-tool-notice").filter({ hasText: "Inventory lookup · Completed" })
  const interrupted = transcript.getByText("the gateway response was interrupted after a hosted tool started", { exact: false }).first()
  await expect(completed).toBeVisible()
  await expect(interrupted).toBeVisible()
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await expect(completed).toBeVisible()
  await expect(interrupted).toBeVisible()
  expect(await (await request.get("/__fixture/interrupted-requests")).text()).toBe("1")
})
