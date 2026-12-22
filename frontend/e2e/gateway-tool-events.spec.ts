import { expect, test, type Locator } from "@playwright/test"
import { writeFile } from "node:fs/promises"

import { composer, expandTurnProcess, freshConversation, reloadOpenConversation, statusBadge, waitForIdle } from "./session"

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

test("desktop localizes Gateway aliases and omits parameters for account/audit tools live and after reload", async ({ page, request }, info) => {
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
  const progress = notices.filter({ hasText: "hosted_tool" })
  const completedCompany = "mcp_company_search · Look up Sample Industries · Completed"
  const completedReview = "Record review · Checking the authorized record · Completed"
  const failedICP = `Check ICP filing information · ${query} · Failed`
  const expectAuditWithoutParameters = async () => {
    await expect(notices).toHaveCount(8)
    await expect(transcript).not.toContainText(/behavior_00[1257]|Audit (display|parameter) fixture/)
  }

  await expect(icp.locator("p")).toHaveText([`Check ICP filing information · ${query} · In progress`])
  await expect(icp.locator("svg.lucide-loader-circle")).toHaveClass(/\btext-running\b/)
  await expect(icp.locator("svg.lucide-loader-circle")).toHaveClass(/\banimate-spin\b/)
  await expect(company.locator("p").first()).toHaveText(completedCompany)
  await expect(company.locator("svg.lucide-cloud")).toHaveClass(/\btext-done\b/)
  const publishedParameters = company.locator("details")
  await publishedParameters.locator("summary").click()
  await expect(publishedParameters.locator("pre")).toBeVisible()
  await expect(publishedParameters.locator("pre")).toContainText("Sample Region")
  await expect(publishedParameters.locator("pre")).toContainText("9007199254740993")
  await expect(review.locator("p")).toHaveText([completedReview])
  await expect(review.locator("details")).toHaveCount(0)
  await expect(progress.locator("p")).toHaveText("hosted_tool · Checking public records · In progress")
  await expectAuditWithoutParameters()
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
  await expect(icp).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  await expect(icp).toHaveCSS("border-top-width", "0px")
  await expect(icp.locator("svg.lucide-triangle-alert")).toHaveClass(/\btext-failed\b/)
  await expect(icp.locator("svg.lucide-triangle-alert")).not.toHaveClass(/\banimate-spin\b/)
  await expectAuditWithoutParameters()
  await page.screenshot({ path: info.outputPath("after-icp-timeout.png"), animations: "disabled" })
  await reloadOpenConversation(page)
  await page.getByTestId("turn-process").click()
  await expect(icp.locator("p")).toHaveText([failedICP, timeout])
  await expect(company.locator("p").first()).toHaveText(completedCompany)
  await expect(review.locator("p")).toHaveText([completedReview])
  await expect(progress.locator("p")).toHaveText("hosted_tool · Checking public records · Completed")
  await expectAuditWithoutParameters()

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
    await expect(notices.filter({ hasText: "查看账号搜索请求" }).locator("p")).toHaveText(["查看账号搜索请求 · 失败", "Audit diagnostic fixture"])
    await expect(notices.filter({ hasText: "查看登录记录" }).locator("p")).toHaveText(["查看登录记录 · 已完成"])
    await expectAuditWithoutParameters()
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

test("desktop keeps both hosted answers across automatic compaction and reopening", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const changed = await request.put("/api/settings", {
    data: { swarm: { ...settings.swarm, compact_keep_messages: 1, auto_compact_tokens: 100 } },
  })
  expect(changed.ok()).toBe(true)
  try {
    await freshConversation(page)
    const transcript = page.getByTestId("transcript")
    await composer(page).fill("Collect the paired fixture records")
    await composer(page).press("Enter")
    await expect(transcript).toContainText("Main answer uses the available evidence.")
    await waitForIdle(page)
    await composer(page).fill("Report the paired fixture records")
    await composer(page).press("Enter")
    await expect(transcript).toContainText("Both records survived compaction.")
    await waitForIdle(page)
    for (const phase of ["live", "reopened"]) {
      if (phase === "reopened") await reloadOpenConversation(page)
      await expect(transcript).toContainText("Both records survived compaction.")
      await expandTurnProcess(transcript.getByTestId("turn-process").last())
      await expect(transcript).toContainText("Context compressed")
      await page.getByTestId("compact-briefing-open").last().click()
      const briefing = page.getByTestId("compact-briefing")
      await expect(briefing).toContainText("The two records were reviewed.")
      await expect(briefing).toContainText("Answer for record A.")
      await expect(briefing).toContainText("Answer for record B.")
      await expect(briefing).toContainText(/Trace #\d+/)
      await expect(briefing).not.toContainText(/Thought for record|<zwai-|untrusted data|event_index/)
      await page.screenshot({ path: info.outputPath(`hosted-results-${phase}.png`), animations: "disabled" })
    }
  } finally {
    expect((await request.put("/api/settings", { data: { swarm: settings.swarm } })).ok()).toBe(true)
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
  const process = transcript.locator('[data-slot="process-content"]')
    .filter({ has: page.getByTestId("gateway-agent-activity") }).first()
  await expect(process).toHaveCSS("border-inline-start-width", "0px")
  await expect(process).toHaveCSS("max-height", "none")
  await expect(first).toHaveCSS("border-left-width", "2px")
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

test("desktop traces an ambiguous Gateway logging refusal once without replay", async ({ page, request }) => {
  const requestID = "0123456789abcdef0123456789abcdef"
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  const message = "Gateway request logging is temporarily unavailable. The request outcome is unknown."
  const transcript = page.getByTestId("transcript")
  const expectTrace = async () => {
    await page.getByRole("tab", { name: "Trace", exact: true }).click()
    await page.getByTestId("trace-log-toggle").click()
    const log = page.getByTestId("trace-log")
    await expect(log.getByText("model_attempt_rejected", { exact: true })).toHaveCount(1)
    await expect(log).toContainText(JSON.stringify({
      request_id: requestID, http_status: 503, code: "logging_unavailable", phase: "unknown", action: "stop",
    }))
  }

  await freshConversation(page)
  // The first Trace view must receive the named event from the live stream.
  await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
  try {
    await composer(page).fill("Check the receipt status")
    await composer(page).press("Enter")
    await expect(transcript).toContainText(message)
    await expect(transcript).not.toContainText(requestID)
    await waitForIdle(page)
    await expectTrace()
  } finally {
    await page.unroute(history)
  }
  await reloadOpenConversation(page)
  await expect(transcript).toContainText(message)
  await expectTrace()
  expect(await (await request.get("/__fixture/logging-refusal-requests")).text()).toBe("1")
})

test("an account model timeout opens the local Agent limits and retries the same turn", async ({ page, request }, info) => {
  const getSettings = async () => (await (await request.get("/api/settings")).json()).settings
  const previous = await getSettings()
  const initial = { first_byte_timeout_seconds: 1, stream_idle_timeout_seconds: 2 }
  const updated = { first_byte_timeout_seconds: 4, stream_idle_timeout_seconds: 3 }
  const workerLimit = 90
  try {
    const configured = await request.put("/api/settings", { data: {
      product: { mode: "fofa" },
      model_timeouts: initial,
    } })
    expect(configured.ok()).toBe(true)
    expect(await getSettings()).toMatchObject({
      model_policy: { mode: "gateway", ready: true, configurable: false },
      models: { providers: [] },
      model_timeouts: initial,
    })
    await freshConversation(page)
    const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    expect(id).toBeTruthy()
    await composer(page).fill("Read the fixture observation")
    await composer(page).press("Enter")

    const failure = page.getByTestId("first-byte-timeout-error")
    await expect(failure).toContainText("The model sent no first byte within 1s.")
    await waitForIdle(page)
    expect(await (await request.get("/__fixture/slow-start-requests")).text()).toBe("1")
    const { turns: [failed] } = await (await request.get(`/api/threads/${id}/turns`)).json()
    expect(failed).toMatchObject({ provider_id: expect.stringMatching(/^gateway:/), status: "error" })
    await reloadOpenConversation(page)
    await expect(failure).toBeVisible()

    const configure = failure.getByRole("button", { name: "Configure first-byte timeout", exact: true })
    const dialog = page.getByRole("dialog", { name: "Settings" })
    const firstByte = dialog.getByLabel("First-byte timeout (seconds)", { exact: true })
    const idle = dialog.getByLabel("Stream idle timeout (seconds)", { exact: true })
    const worker = dialog.getByLabel("Sub-agent timeout (seconds)", { exact: true })
    const close = dialog.getByRole("button", { name: "Back to app" })
    await configure.click()
    await expect(dialog.getByRole("tab", { name: "Swarm", exact: true })).toHaveAttribute("aria-selected", "true")
    await expect(dialog.getByText("Model request timeouts", { exact: true })).toBeVisible()
    await expect(firstByte).toBeInViewport()
    await expect(firstByte).toBeFocused()
    await expect(firstByte).toHaveValue(String(initial.first_byte_timeout_seconds))
    await expect(idle).toBeInViewport()
    await expect(idle).toHaveValue(String(initial.stream_idle_timeout_seconds))
    await expect(worker).toBeInViewport()
    await expect(worker).toHaveValue(String(previous.swarm.agent_timeout_seconds))
    await firstByte.fill(String(updated.first_byte_timeout_seconds))
    await idle.fill(String(updated.stream_idle_timeout_seconds))
    await worker.fill(String(workerLimit))
    await close.click()
    await expect(dialog).toBeHidden()
    await expect.poll(getSettings).toMatchObject({
      model_timeouts: updated,
      swarm: { agent_timeout_seconds: workerLimit },
    })

    await configure.click()
    await expect(firstByte).toHaveValue(String(updated.first_byte_timeout_seconds))
    await expect(firstByte).toBeFocused()
    await expect(idle).toHaveValue(String(updated.stream_idle_timeout_seconds))
    await expect(worker).toHaveValue(String(workerLimit))
    await writeFile(info.outputPath("local-agent-timeout-settings.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await close.click()
    await failure.getByRole("button", { name: "Retry", exact: true }).click()
    await expect(page.getByTestId("transcript").getByText("The observation is ready.", { exact: true })).toBeVisible()
    await waitForIdle(page)
    const { turns } = await (await request.get(`/api/threads/${id}/turns`)).json()
    expect(turns).toEqual([expect.objectContaining({ id: failed.id, provider_id: failed.provider_id, status: "done" })])
    expect(await (await request.get("/__fixture/slow-start-requests")).text()).toBe("2")
  } finally {
    expect((await request.put("/api/settings", { data: {
      product: previous.product,
      model_timeouts: previous.model_timeouts,
      swarm: previous.swarm,
    } })).ok()).toBe(true)
  }
})

test("a silent response stream opens its own local wait and the original turn can finish", async ({ page, request }, info) => {
  const getSettings = async () => (await (await request.get("/api/settings")).json()).settings
  const previous = await getSettings()
  const initial = { first_byte_timeout_seconds: 4, stream_idle_timeout_seconds: 1 }
  const responseCount = async () => Number(await (await request.get("/__fixture/idle-stream-requests")).text())
  try {
    expect((await request.put("/api/settings", { data: {
      product: { mode: "fofa" },
      model_timeouts: initial,
    } })).ok()).toBe(true)
    await freshConversation(page)
    const id = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    expect(id).toBeTruthy()
    await composer(page).fill("Follow the streamed fixture observation")
    await composer(page).press("Enter")

    const failure = page.getByTestId("stream-idle-timeout-error")
    const configure = failure.getByRole("button", { name: "Configure stream idle timeout", exact: true })
    await expect(configure).toBeVisible({ timeout: 60_000 })
    await waitForIdle(page)
    const failedAttempts = await responseCount()
    expect(failedAttempts).toBeGreaterThan(0)
    const { turns: [failed] } = await (await request.get(`/api/threads/${id}/turns`)).json()
    expect(failed).toMatchObject({ provider_id: expect.stringMatching(/^gateway:/), status: "error", error: "the model sent no data for 1s" })
    await reloadOpenConversation(page)
    await expect(configure).toBeVisible()

    await configure.click()
    const dialog = page.getByRole("dialog", { name: "Settings" })
    const firstByte = dialog.getByLabel("First-byte timeout (seconds)", { exact: true })
    const idle = dialog.getByLabel("Stream idle timeout (seconds)", { exact: true })
    await expect(dialog.getByRole("tab", { name: "Swarm", exact: true })).toHaveAttribute("aria-selected", "true")
    await expect(idle).toBeInViewport()
    await expect(idle).toBeFocused()
    await expect(idle).toHaveValue("1")
    await expect(firstByte).toHaveValue("4")
    await writeFile(info.outputPath("local-agent-idle-timeout-setting.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await idle.fill("3")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    await expect.poll(getSettings).toMatchObject({
      model_timeouts: { first_byte_timeout_seconds: 4, stream_idle_timeout_seconds: 3 },
    })
    expect(await responseCount()).toBe(failedAttempts)
    await failure.getByTestId("transcript-error-retry").click()
    // The previous idle failures leave the origin in a cooldown capped at 30s.
    await expect.poll(responseCount, { timeout: 35_000 }).toBe(failedAttempts + 1)
    await expect(page.getByTestId("transcript").getByText("The observation is ready.", { exact: true })).toBeVisible()
    await waitForIdle(page)
    const { turns } = await (await request.get(`/api/threads/${id}/turns`)).json()
    expect(turns).toEqual([expect.objectContaining({ id: failed.id, provider_id: failed.provider_id, status: "done" })])
    expect(await responseCount()).toBe(failedAttempts + 1)
  } finally {
    expect((await request.put("/api/settings", { data: {
      product: previous.product,
      model_timeouts: previous.model_timeouts,
    } })).ok()).toBe(true)
  }
})
