import { expect, test } from "@playwright/test"
import { writeFile } from "node:fs/promises"
import { setTimeout as delay } from "node:timers/promises"
import { composer, freshConversation, reloadOpenConversation } from "./session"
import { originalScopeQuoteAnswer, safeScopeQuoteAnswer, scopeQuoteToolCallID, startScheduleAnswerFixture, unsupportedScheduleAnswer, verifiedScheduleAnswer } from "./schedule-answer-fixture"

type Event = { kind: string; text?: string; tool_call_id?: string; agent_id?: string }
type Trace = { turn: { id: string; status: string; final?: string }; events: Event[]; llm_calls: { agent_id: string; duration_ms: number; err?: string }[] }

test("a live scheduling answer survives classifier failures and a response beyond thirty seconds without repeating the manager", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ secondPolicyDelayMS: 31_000, secondPolicyFailures: [503, 429] })
  let scheduleID = ""
  let threadID = ""
  let trace: Trace | undefined
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-fixture", providers: [{ id: "answer-fixture", label: "Offline scheduling admission", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000, first_byte_timeout_seconds: 40, timeout_seconds: 10 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false, schedule_min_interval_seconds: 1 },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const NativeEventSource = window.EventSource
      const observed = [] as unknown[]
      const backoffs = [] as unknown[]
      ;(window as Window & { __answerRetryEvents?: unknown[] }).__answerRetryEvents = observed
      ;(window as Window & { __answerBackoffEvents?: unknown[] }).__answerBackoffEvents = backoffs
      window.EventSource = class extends NativeEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options)
          this.addEventListener("model_retry", (event) => { observed.push(JSON.parse(event.data)) })
          this.addEventListener("model_backoff", (event) => { backoffs.push(JSON.parse(event.data)) })
        }
      }
    })
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    // History cannot supply the correction notice during this phase. The
    // actual named SSE subscription must paint it before scheduling succeeds.
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the assigned task state.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    await expect(transcript).toContainText("The previous answer contained an unverified schedule claim. One correction was requested.")
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(page.getByTestId("schedule-banner")).toHaveCount(0)
    await expect.poll(() => page.evaluate(() => (window as Window & { __answerRetryEvents?: unknown[] }).__answerRetryEvents?.length ?? 0)).toBe(1)
    expect((await (await request.get("/api/schedules")).json()).schedules).toHaveLength(0)
    expect(fixture.state()).toMatchObject({ managerRequests: 2, checks: 1 })
    await page.screenshot({ path: info.outputPath("unverified-answer-withheld.png"), animations: "disabled" })
    fixture.allowArm()
    await expect(transcript).toContainText("Waiting 5s before checking the unpublished answer again.")
    await expect(transcript).not.toContainText("Waiting 5s before retrying the model request.")
    await expect.poll(() => page.evaluate(() => (window as Window & { __answerBackoffEvents?: unknown[] }).__answerBackoffEvents?.length ?? 0)).toBeGreaterThan(0)
    await expect(transcript).not.toContainText(verifiedScheduleAnswer)
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    expect(fixture.state()).toMatchObject({ managerRequests: 3, checks: 2 })
    await page.screenshot({ path: info.outputPath("classification-recovery-wait.png"), animations: "disabled" })
    await expect(transcript).toContainText(verifiedScheduleAnswer, { timeout: 65_000 })
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(page.getByTestId("schedule-banner")).toBeVisible()
    await expect(page.getByTestId("status-badge")).toContainText("Waiting")
    await expect.poll(async () => {
      const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
      if (!turns[0]) return "missing"
      trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
      return trace?.turn.status
    }).toBe("done")
    expect(trace!.turn.final).toBe(verifiedScheduleAnswer)
    const retries = trace!.events.filter((event) => event.kind === "model_retry")
    expect(retries).toHaveLength(1)
    expect(JSON.parse(retries[0].text ?? "{}")).toMatchObject({ reason: "schedule_claim_unverified", attempt: 1, cap: 1 })
    const calls = trace!.events.filter((event) => event.kind === "tool_call" && event.text?.startsWith("schedule_wake("))
    expect(calls).toHaveLength(1)
    const receipt = trace!.events.find((event) => event.kind === "tool_result" && event.tool_call_id === calls[0].tool_call_id)
    const arranged = JSON.parse(receipt?.text ?? "{}") as { ok: boolean; id: string }
    expect(arranged.ok).toBe(true)
    scheduleID = arranged.id
    const saved = await (await request.get(`/api/schedules/${scheduleID}`)).json()
    expect(saved.schedule).toMatchObject({ id: scheduleID, thread_id: threadID, status: "active", every_s: 90 })
    expect(saved.schedule.next_run_at).toBeTruthy()
    const policyCalls = trace!.llm_calls.filter((call) => call.agent_id === "schedule-answer-policy")
    expect(policyCalls).toHaveLength(4)
    expect(policyCalls[1].err).toContain("503")
    expect(policyCalls[2].err).toContain("429")
    expect(policyCalls[3].duration_ms).toBeGreaterThanOrEqual(30_000)
    expect(policyCalls[3].err ?? "").toBe("")
    const candidateBackoffs = trace!.events.filter((event) => event.kind === "model_backoff")
    const candidateWaits = candidateBackoffs.filter((event) => JSON.parse(event.text ?? "{}").code === "classification_unavailable")
    expect(candidateWaits).toHaveLength(2)
    for (const event of candidateWaits) {
      expect(event.agent_id).toBe("schedule-answer-policy")
      expect(JSON.parse(event.text ?? "{}")).toMatchObject({ scope: "schedule_answer", code: "classification_unavailable" })
      expect(JSON.parse(event.text ?? "{}").cooldown_id).toBeUndefined()
    }
    expect(candidateBackoffs).toHaveLength(3)
    expect(JSON.parse(candidateBackoffs[2].text ?? "{}")).toMatchObject({
      scope: "schedule_answer", code: "classification_recovered", wait_ms: 0,
      candidate_id: JSON.parse(candidateWaits[0].text ?? "{}").candidate_id,
    })
    for (const event of trace!.events.filter((event) => ["agent_message", "delta", "done"].includes(event.kind))) expect(event.text ?? "").not.toContain(unsupportedScheduleAnswer)
    await page.unroute(history)
    await reloadOpenConversation(page)
    await expect(transcript).toContainText(verifiedScheduleAnswer)
    const processFold = transcript.getByTestId("turn-process")
    await expect(processFold).toHaveAttribute("aria-expanded", "false")
    await processFold.click()
    await expect(transcript).toContainText("The previous answer contained an unverified schedule claim. One correction was requested.")
    await expect(transcript).not.toContainText("Waiting 5s before checking the unpublished answer again.")
    await expect(transcript).not.toContainText("Waiting 5s before retrying the model request.")
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(page.getByTestId("schedule-banner")).toBeVisible()
    await expect(page.getByTestId("status-badge")).toContainText("Waiting")
    expect(fixture.errors).toEqual([])
    expect(fixture.state()).toMatchObject({ managerRequests: 3, checks: 4 })
    await page.screenshot({ path: info.outputPath("verified-schedule-after-reload.png"), animations: "disabled" })
    await writeFile(info.outputPath("scheduling-admission-evidence.json"), JSON.stringify({ trace, saved, fixture: fixture.state(), errors: fixture.errors }, null, 2), { mode: 0o600 })
  } finally {
    await page.unroute(history)
    try { if (scheduleID) await request.delete(`/api/schedules/${scheduleID}`, { timeout: 5000 }) }
    finally { await fixture.close() }
  }
})

test("Stop cancels a classification recovery wait without publishing or rerunning the manager", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ unavailable: true })
  let threadID = ""
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-stop-fixture", providers: [{ id: "answer-stop-fixture", label: "Offline classification cancellation", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000, first_byte_timeout_seconds: 40, timeout_seconds: 10 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const NativeEventSource = window.EventSource
      const observed = [] as unknown[]
      ;(window as Window & { __answerBackoffEvents?: unknown[] }).__answerBackoffEvents = observed
      window.EventSource = class extends NativeEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options)
          this.addEventListener("model_backoff", (event) => { observed.push(JSON.parse(event.data)) })
        }
      }
    })
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the current task state.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    await expect(transcript).toContainText("Waiting 5s before checking the unpublished answer again.")
    await expect.poll(() => page.evaluate(() => (window as Window & { __answerBackoffEvents?: unknown[] }).__answerBackoffEvents?.length ?? 0)).toBeGreaterThan(0)
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(transcript).not.toContainText(verifiedScheduleAnswer)
    expect(fixture.state()).toMatchObject({ managerRequests: 1, checks: 1 })
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    const turnID = turns[0].id as string
    await page.getByRole("button", { name: "Stop", exact: true }).click()
    let trace: Trace | undefined
    await expect.poll(async () => {
      trace = await (await request.get(`/api/trace/${turnID}`)).json()
      return trace?.turn.status
    }).toBe("cancelled")
    expect(trace!.turn.id).toBe(turnID)
    expect(trace!.turn.final ?? "").toBe("")
    expect(trace!.events.filter((event) => event.kind === "model_retry")).toHaveLength(0)
    expect(fixture.state()).toMatchObject({ managerRequests: 1, checks: 1 })
    const stopped = fixture.state()
    // Keep the real offline HTTP endpoint alive beyond the pending 5s retry.
    // This negative observation catches a leaked retry timer after Stop.
    await delay(6_000)
    expect(fixture.state()).toEqual(stopped)
    for (const event of trace!.events.filter((event) => ["agent_message", "delta", "done"].includes(event.kind))) {
      expect(event.text ?? "").not.toContain(unsupportedScheduleAnswer)
      expect(event.text ?? "").not.toContain(verifiedScheduleAnswer)
    }
    await page.unroute(history)
    await reloadOpenConversation(page)
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(transcript).not.toContainText(verifiedScheduleAnswer)
    await expect(page.getByRole("button", { name: "Stop", exact: true })).toHaveCount(0)
    expect(fixture.errors).toEqual([])
    await page.screenshot({ path: info.outputPath("classification-recovery-stopped.png"), animations: "disabled" })
    await writeFile(info.outputPath("classification-stop-evidence.json"), JSON.stringify({ trace, stopped, afterObservation: fixture.state(), observationMS: 6_000, errors: fixture.errors }, null, 2), { mode: 0o600 })
  } finally {
    await page.unroute(history)
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("consecutive unsupported corrections stop goal continuation with separate retry and terminal rows", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ uncorrected: true })
  let threadID = ""
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-refusal-fixture", providers: [{ id: "answer-refusal-fixture", label: "Offline correction limit", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const NativeEventSource = window.EventSource
      const observed = [] as { kind: string; text?: string }[]
      ;(window as Window & { __answerLifecycle?: unknown[] }).__answerLifecycle = observed
      window.EventSource = class extends NativeEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options)
          for (const kind of ["model_retry", "error", "goal_capped"]) this.addEventListener(kind, (event) => observed.push(JSON.parse((event as MessageEvent).data)))
        }
      }
    })
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    expect((await request.patch(`/api/threads/${threadID}`, { data: { goal: "Verify the complete objective." } })).ok()).toBe(true)
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the assigned state.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    const receiptText = "The previous answer contained an unverified schedule claim. One correction was requested."
    const failureText = "This turn's schedule claim could not be verified. No final answer was published (schedule_claim_unverified / no_matching_schedule)."
    const limitText = "Stopped auto-continuing: consecutive schedule claims could not be verified. Press Start on the goal to keep going."
    await expect(transcript).toContainText(receiptText)
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await page.screenshot({ path: info.outputPath("correction-receipt-live.png"), animations: "disabled" })
    fixture.allowArm()
    await expect(transcript).toContainText(limitText)
    await expect(transcript.getByText(failureText, { exact: true })).toHaveCount(3)
    await expect(page.getByTestId("goal-banner")).toContainText("Auto-run paused")
    await expect(page.getByTestId("goal-banner")).not.toContainText("Blocked")
    await expect(transcript).not.toContainText("Checking the schedule before reporting it as arranged.")
    await expect(transcript).not.toContainText("Standing objective blocked: progress needs you or an external change.")
    const firstProcessFold = transcript.getByTestId("turn-process").first()
    await expect(firstProcessFold).toHaveAttribute("aria-expanded", "false")
    await firstProcessFold.click()
    const notice = transcript.getByTestId("memory-notice").filter({ hasText: receiptText }).first()
    const error = transcript.getByText(failureText, { exact: true }).first()
    await expect(notice).toBeVisible()
    await expect(error).toBeVisible()
    const errorRow = await error.elementHandle()
    expect(await notice.evaluate((row, terminal) => !row.contains(terminal) &&
      Boolean(row.compareDocumentPosition(terminal) & Node.DOCUMENT_POSITION_FOLLOWING), errorRow)).toBe(true)
    const { thread } = await (await request.get(`/api/threads/${threadID}`)).json()
    expect(thread).toMatchObject({ goal_blocked: false, goal_capped: true, goal_auto_turns: 2 })
    expect(thread.goal_block_reason ?? "").toBe("")
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(3)
    const traces: Trace[] = await Promise.all(turns.map(async (turn: { id: string }) => (await request.get(`/api/trace/${turn.id}`)).json() as Promise<Trace>))
    for (const trace of traces) {
      expect(trace.turn.status).toBe("error")
      expect(trace.turn.final ?? "").toBe("")
      expect(trace.events.filter((event) => event.kind === "model_retry")).toHaveLength(1)
      expect(trace.events.filter((event) => event.kind === "goal_blocked")).toHaveLength(0)
    }
    const lifecycle = await page.evaluate(() => (window as Window & { __answerLifecycle?: { kind: string; text?: string }[] }).__answerLifecycle ?? [])
    expect(lifecycle.filter((event) => event.kind === "error")).toHaveLength(3)
    expect(lifecycle.filter((event) => event.kind === "model_retry")).toHaveLength(3)
    expect(JSON.parse(lifecycle.find((event) => event.kind === "goal_capped")!.text ?? "{}")).toMatchObject({ reason: "schedule_claim_unverified", code: "no_matching_schedule", attempt: 3, cap: 3 })
    expect(fixture.state()).toEqual({ managerRequests: 6, checks: 6 })
    await page.screenshot({ path: info.outputPath("goal-schedule-refusal-limit.png"), animations: "disabled" })
    await page.unroute(history)
    await reloadOpenConversation(page)
    await expect(transcript).toContainText(limitText)
    await expect(transcript.getByText(failureText, { exact: true })).toHaveCount(3)
    await expect(transcript).not.toContainText(unsupportedScheduleAnswer)
    await expect(page.getByTestId("goal-banner")).toContainText("Auto-run paused")
    expect(fixture.state()).toEqual({ managerRequests: 6, checks: 6 })
    expect(fixture.errors).toEqual([])
    await page.screenshot({ path: info.outputPath("goal-schedule-refusal-replay.png"), animations: "disabled" })
    await writeFile(info.outputPath("goal-schedule-refusal-evidence.json"), JSON.stringify({ thread, traces, lifecycle, fixture: fixture.state(), errors: fixture.errors }, null, 2), { mode: 0o600 })
  } finally {
    await page.unroute(history)
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})


test("invalid scope quotes stay in Trace while a normal turn publishes a safe reply", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ invalid: "original" })
  const errors: string[] = []
  page.on("pageerror", (error) => errors.push(error.message))
  page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()) })
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-invalid-fixture", providers: [{ id: "answer-invalid-fixture", label: "Offline invalid classification", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false }, memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    await composer(page).fill("Inspect the assigned task state.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    const assertUninterruptedChat = async () => {
      await expect(transcript.getByTestId("backoff-notice")).toHaveCount(0)
      await expect(transcript).not.toContainText(/checking the unpublished answer|verification response was invalid|private-format-error/)
      await expect(transcript).not.toContainText(originalScopeQuoteAnswer)
      await expect(transcript).not.toContainText("already has a check set")
      await expect(page.getByRole("button", { name: /after deferred answer verification/ })).toHaveCount(0)
    }
    await expect.poll(() => fixture.state().checks).toBeGreaterThan(0)
    await assertUninterruptedChat()
    await expect(transcript.getByText(safeScopeQuoteAnswer, { exact: true })).toBeVisible({ timeout: 35_000 })
    await assertUninterruptedChat()
    await expect(page.getByRole("button", { name: "Stop", exact: true })).toHaveCount(0)
    const { status } = await (await request.get(`/api/threads/${threadID}`)).json()
    expect(status?.awaiting_continue ?? false).toBe(false)
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(1)
    const trace: Trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
    expect(trace.turn).toMatchObject({ status: "done", final: safeScopeQuoteAnswer })
    const waits = trace.events.filter((event) => event.kind === "model_backoff").map((event) => {
      expect(event.agent_id).toBe("schedule-answer-policy")
      expect(event.text).not.toContain("private-format-error")
      return JSON.parse(event.text ?? "{}")
    })
    expect(waits).toHaveLength(4)
    const candidateID = waits[0].candidate_id
    expect(candidateID).toBeTruthy()
    for (let i = 0; i < 3; i++) {
      expect(waits[i]).toMatchObject({
        scope: "schedule_answer", code: "classification_invalid", detail: "scope_quote", attempt: i + 1, candidate_id: candidateID,
      })
    }
    expect(waits[3]).toMatchObject({
      scope: "schedule_answer", code: "classification_deferred", detail: "invalid", attempt: 3, candidate_id: candidateID, wait_ms: 0,
      last_failure: { code: "classification_invalid", detail: "scope_quote" },
    })
    expect(trace.events.filter((event) => ["model_retry", "max_iterations"].includes(event.kind))).toHaveLength(0)
    await writeFile(info.outputPath("invalid-scope-quote-trace.json"), JSON.stringify(trace, null, 2), { mode: 0o600 })
    await writeFile(info.outputPath("invalid-scope-quote-live.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await reloadOpenConversation(page)
    await expect(transcript.getByText(safeScopeQuoteAnswer, { exact: true })).toBeVisible()
    await assertUninterruptedChat()
    await expect(page.getByRole("button", { name: "Stop", exact: true })).toHaveCount(0)
    await page.getByRole("tab", { name: "Trace", exact: true }).click()
    await page.getByTestId("trace-log-toggle").click()
    const log = page.getByTestId("trace-log")
    const checks = log.locator("li").filter({ hasText: "model_backoff" })
    await expect(checks).toHaveCount(4)
    for (let i = 0; i < waits.length; i++) {
      const check = checks.nth(i)
      await check.locator("summary").click()
      expect(JSON.parse(await check.locator("pre").innerText())).toEqual(waits[i])
    }
    await writeFile(info.outputPath("invalid-scope-quote-trace.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    expect(fixture.state().managerRequests).toBe(2)
    expect(fixture.errors).toEqual([])
    expect(errors).toEqual([])
    await writeFile(info.outputPath("invalid-scope-quote-replay.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
  } finally {
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("repeated invalid scope quotes explain why the answer was withheld live and after reload", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ invalid: "both" })
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  const final = "The system couldn’t publish the final answer after its scheduling check failed."
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-format-fixture", providers: [{ id: "answer-format-fixture", label: "Offline answer format", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    // With the history endpoint withheld, the browser must receive the final
    // over the live connection before it can replay the same answer later.
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the task inbox and report what it contains.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    const assertWithheld = async () => {
      await expect(transcript).not.toContainText(originalScopeQuoteAnswer)
      await expect(transcript).not.toContainText(safeScopeQuoteAnswer)
      await expect(transcript).not.toContainText("I don’t have enough verified information")
      await expect(transcript.getByTestId("backoff-notice")).toHaveCount(0)
    }
    await expect.poll(() => fixture.state().checks).toBeGreaterThanOrEqual(1)
    await assertWithheld()
    await expect.poll(() => fixture.state().checks, { timeout: 30_000 }).toBeGreaterThanOrEqual(4)
    await assertWithheld()
    await expect(transcript.getByText(final, { exact: true })).toBeVisible({ timeout: 55_000 })
    await assertWithheld()
    await expect(page.getByRole("button", { name: "Stop", exact: true })).toHaveCount(0)
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(1)
    const trace: Trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
    expect(trace.turn).toMatchObject({ status: "done", final })
    const inbox = trace.events.filter((event) => event.tool_call_id === scopeQuoteToolCallID)
    expect(inbox.filter((event) => event.kind === "tool_call")).toHaveLength(1)
    const results = inbox.filter((event) => event.kind === "tool_result")
    expect(results).toHaveLength(1)
    expect(JSON.parse(results[0].text ?? "{}")).toMatchObject({ ok: true, messages: [] })
    const backoffs = trace.events.filter((event) => event.kind === "model_backoff").map((event) => JSON.parse(event.text ?? "{}"))
    const invalid = backoffs.filter((event) => event.code === "classification_invalid")
    expect(invalid.map((event) => event.attempt)).toEqual([1, 2, 3, 1, 2, 3])
    expect(new Set(invalid.map((event) => event.candidate_id)).size).toBe(2)
    for (const event of invalid) expect(event).toMatchObject({ scope: "schedule_answer", detail: "scope_quote" })
    expect(backoffs.filter((event) => event.code === "classification_deferred")).toHaveLength(2)
    expect(trace.llm_calls.filter((call) => call.agent_id === "schedule-answer-policy" && !call.err)).toHaveLength(6)
    expect(trace.events.filter((event) => ["model_retry", "max_iterations"].includes(event.kind))).toHaveLength(0)
    const publicProse = trace.events.filter((event) => ["agent_message", "delta", "done"].includes(event.kind))
    for (const event of publicProse) {
      expect(event.text ?? "").not.toContain(originalScopeQuoteAnswer)
      expect(event.text ?? "").not.toContain(safeScopeQuoteAnswer)
    }
    await writeFile(info.outputPath("repeated-scope-quote-live.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await page.unroute(history)
    await reloadOpenConversation(page)
    await expect(transcript.getByText(final, { exact: true })).toBeVisible()
    await assertWithheld()
    expect(fixture.state()).toEqual({ managerRequests: 3, checks: 6 })
    expect(fixture.errors).toEqual([])
    await writeFile(info.outputPath("repeated-scope-quote-replay.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await writeFile(info.outputPath("repeated-scope-quote-trace.json"), JSON.stringify(trace, null, 2), { mode: 0o600 })
  } finally {
    await page.unroute(history)
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("a forbidden verification pauses immediately and keeps its reason through reload and Stop", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_ANSWER !== "1", "requires the offline answer admission fixture")
  const fixture = await startScheduleAnswerFixture({ forbidden: true })
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "answer-fixture", providers: [{ id: "answer-fixture", label: "Offline verification", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false, schedule_answer_check: true },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    await composer(page).fill("Inspect the task state.")
    await composer(page).press("Enter")
    const card = page.getByTestId("iteration-limit")
    const notice = page.getByTestId("backoff-notice")
    const assertPaused = async () => {
      await expect(card).toContainText("upstream security policy (HTTP 403)")
      await expect(card).not.toContainText(/rounds|limit|Settings|2000/)
      await expect(card.getByRole("button")).toHaveCount(2)
      await expect(notice).toHaveCount(1)
      await expect(notice).toContainText("Verification was blocked. The answer was not published.")
      await expect(page.getByTestId("transcript")).not.toContainText(unsupportedScheduleAnswer)
      expect(fixture.state()).toEqual({ managerRequests: 1, checks: 1 })
    }
    await assertPaused()
    await notice.getByRole("button", { name: "Retry details" }).click()
    await expect(notice.getByRole("region")).toContainText(/HTTP 403.*not be retried automatically/)
    await writeFile(info.outputPath("blocked-verification.png"), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    await reloadOpenConversation(page)
    await assertPaused()
    const { status } = await (await request.get(`/api/threads/${threadID}`)).json()
    expect(status.awaiting_continue).toBe(true)
    const trace: Trace = await (await request.get(`/api/trace/${status.turn_id}`)).json()
    expect(JSON.stringify(trace)).not.toContain(unsupportedScheduleAnswer)
    expect(JSON.stringify(trace)).not.toMatch(/private-diagnostic|## Schedule answer claims|integration security guard/)
    const checks = trace.llm_calls.filter((call) => call.agent_id === "schedule-answer-policy")
    expect(checks).toHaveLength(1)
    expect(checks[0].err).toContain("HTTP 403 Forbidden")
    const backoffs = trace.events.filter((event) => event.kind === "model_backoff")
    expect(backoffs).toHaveLength(1)
    expect(JSON.parse(backoffs[0].text!)).toMatchObject({ code: "classification_deferred", detail: "security_guard", wait_ms: 0,
      last_failure: { code: "classification_blocked", http_status: 403 } })
    await card.getByRole("button", { name: "Stop after deferred answer verification" }).click()
    await expect(card).toContainText("was stopped")
    await reloadOpenConversation(page)
    await expect(card).toContainText("was stopped")
    await expect(card).toContainText("HTTP 403")
    await expect(card).not.toContainText(/rounds|limit|Settings|2000/)
    await expect(card.getByRole("button")).toHaveCount(0)
    expect(fixture.state()).toEqual({ managerRequests: 1, checks: 1 })
    expect(fixture.errors).toEqual([])
  } finally {
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})
