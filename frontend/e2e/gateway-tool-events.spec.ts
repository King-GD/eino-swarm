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

test("desktop localizes Gateway aliases and hides audit tools live and after reload", async ({ page, request }, info) => {
  await freshConversation(page)
  await composer(page).fill("Check the fixture record")
  await composer(page).press("Enter")
  const transcript = page.getByTestId("transcript")
  const notices = transcript.getByTestId("cloud-tool-notice")
  const icp = notices.filter({ hasText: "Check ICP filing information" })
  const query = "Query ICP filing information for Sample Industries"
  const timeout = "The tool request timed out after 30 seconds."
  const company = notices.filter({ hasText: "mcp_company_search" })
  const review = notices.filter({ hasText: "Record review" })
  const completedCompany = "mcp_company_search · Look up Sample Industries · Completed"
  const completedReview = "Record review · Checking the authorized record · Completed"
  const failedICP = `Check ICP filing information · ${query} · Failed`
  const expectAuditHidden = async () => {
    await expect(notices).toHaveCount(3)
    await expect(transcript).not.toContainText(/behavior_00[1257]|Audit (display|parameter|diagnostic) fixture/)
  }

  await expect(icp.locator("p")).toHaveText([`Check ICP filing information · ${query} · In progress`])
  await expect(company.locator("p").first()).toHaveText(completedCompany)
  const publishedParameters = company.locator("details")
  await publishedParameters.locator("summary").click()
  await expect(publishedParameters.locator("pre")).toBeVisible()
  await expect(publishedParameters.locator("pre")).toContainText("Sample Region")
  await expect(publishedParameters.locator("pre")).toContainText("9007199254740993")
  await expect(review.locator("p")).toHaveText([completedReview])
  await expect(review.locator("details")).toHaveCount(0)
  await expectAuditHidden()
  await page.screenshot({ path: info.outputPath("before-icp-timeout.png"), animations: "disabled" })
  expect((await request.post("/__fixture/release")).status()).toBe(204)
  await waitForIdle(page)
  await page.getByTestId("turn-process").click()
  await expect(icp.locator("p")).toHaveText([failedICP, timeout])
  const linePositions = await icp.locator("p").first().evaluate((element) => {
    const range = document.createRange()
    range.selectNodeContents(element)
    return Array.from(range.getClientRects()).filter((rect) => rect.width > 0).map((rect) => rect.top)
  })
  expect(linePositions.length).toBeGreaterThan(0)
  expect(Math.max(...linePositions) - Math.min(...linePositions)).toBeLessThanOrEqual(1)
  const cardColors = (card: Locator) => card.evaluate((element) => {
    const { backgroundColor, borderTopColor } = getComputedStyle(element)
    return { backgroundColor, borderTopColor }
  })
  expect(await cardColors(icp)).toEqual(await cardColors(review))
  await expect(icp.locator("svg.lucide-cloud")).toHaveClass(/\btext-failed\b/)
  await expectAuditHidden()
  await page.screenshot({ path: info.outputPath("after-icp-timeout.png"), animations: "disabled" })
  await reloadOpenConversation(page)
  await page.getByTestId("turn-process").click()
  await expect(icp.locator("p")).toHaveText([failedICP, timeout])
  await expect(company.locator("p").first()).toHaveText(completedCompany)
  await expect(review.locator("p")).toHaveText([completedReview])
  await expectAuditHidden()

  const settingsResponse = await request.get("/api/settings")
  expect(settingsResponse.ok()).toBe(true)
  const { settings } = await settingsResponse.json() as { settings: { ui: { locale: string } } }
  const cachedLocale = await page.evaluate(() => localStorage.getItem("zwai.locale"))
  try {
    expect((await request.put("/api/settings", { data: { ui: { locale: "zh" } } })).ok()).toBe(true)
    await reloadOpenConversation(page)
    await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
    await page.getByTestId("turn-process").click()
    const localized = notices.filter({ hasText: "核对备案信息" })
    await expect(localized.locator("p")).toHaveText(["核对备案信息 · 查询 Sample Industries 的 ICP 备案 · 失败", timeout])
    await expectAuditHidden()
    await page.screenshot({ path: info.outputPath("icp-timeout-chinese.png"), animations: "disabled" })
  } finally {
    const restored = await request.put("/api/settings", { data: { ui: { locale: settings.ui.locale } } })
    await page.reload()
    await page.evaluate((previous) => {
      if (previous === null) localStorage.removeItem("zwai.locale")
      else localStorage.setItem("zwai.locale", previous)
    }, cachedLocale)
    expect(restored.ok()).toBe(true)
  }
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

  const toggle = transcript.getByTestId("work-fold")
  await toggle.click()
  await expect(groups).toHaveCount(0)
  await toggle.click()
  await expect(groups).toHaveCount(2)
  await thought(first).click()
  await thought(second).click()
  await expect(first.getByTestId("thought-scroll")).toHaveText("Thought for record A.")
  await expect(second.getByTestId("thought-scroll")).toHaveText("Thought for record B.")
  await page.screenshot({ path: info.outputPath("parallel-children-live.png"), animations: "disabled" })

  await toggle.click()
  expect((await request.post("/__fixture/release-children")).status()).toBe(204)
  await waitForIdle(page)
  await expect(groups).toHaveCount(0)
  await expect(transcript.getByText(mainAnswerText, { exact: true })).toBeVisible()
  await page.getByTestId("turn-process").click()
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
  await page.getByTestId("turn-process").click()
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
  await expect(interrupted).toBeVisible()
  await waitForIdle(page)
  const process = transcript.getByTestId("turn-process")
  await expect(process).toHaveAttribute("aria-expanded", "false")
  await process.click()
  await expect(completed).toBeVisible()
  await reloadOpenConversation(page)
  await process.click()
  await expect(completed).toBeVisible()
  await expect(interrupted).toBeVisible()
  expect(await (await request.get("/__fixture/interrupted-requests")).text()).toBe("1")
})
