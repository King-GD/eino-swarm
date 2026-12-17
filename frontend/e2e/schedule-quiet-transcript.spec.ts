import { expect, test, type APIRequestContext } from "@playwright/test"
import { mkdir, writeFile } from "node:fs/promises"
import { createServer } from "node:http"
import { freshConversation, openSidePanel, reloadOpenConversation, statusBadge } from "./session"

const thought = "Inspecting the recorded verification."
const result = "The assigned inputs passed verification."
const final = "The check is complete."
const fileContents = "Offline verification receipt"
const readCallID = "verification-read"
const reportCallID = "verification-report"
const repeatedFinding = "All assigned inputs were verified."

type ModelInput = {
  messages: { role: string; content?: string; tool_call_id?: string }[]
  tools?: { function: { name: string } }[]
  stream?: boolean
}
type ScheduleReport = { turn_id: string; text: string }
type BrowserEvents = Window & {
  scheduleQuietReports?: ScheduleReport[]
  scheduleQuietReady?: string[]
}

async function startModel(file: string, repeat = false) {
  let releaseReport = () => {}
  const reportGate = new Promise<void>((resolve) => { releaseReport = resolve })
  let releasePolicy = () => {}
  const policyGate = new Promise<void>((resolve) => { releasePolicy = resolve })
  const errors: string[] = []
  let modelRounds = 0
  let policyHeld = false
  const endpoint = createServer(async (incoming, response) => {
    try {
      const chunks: Buffer[] = []
      for await (const part of incoming) chunks.push(Buffer.from(part))
      if (incoming.method !== "POST" || incoming.url !== "/chat/completions" || incoming.headers.authorization) {
        throw new Error("Only keyless Chat Completions POST requests are permitted")
      }
      const input = JSON.parse(Buffer.concat(chunks).toString()) as ModelInput
      const { messages } = input
      if (messages[0]?.content?.split("\n", 1)[0] === "## Schedule answer claims") {
        if (input.stream || input.tools?.length || messages.length !== 2 || messages[1].role !== "user") {
          throw new Error("Expected tool-free claim classification")
        }
        const candidate = JSON.parse(messages[1].content ?? "") as { messages: string[] }
        if (repeat && (candidate.messages.length !== 1 || candidate.messages[0] !== repeatedFinding)) {
          throw new Error("Unexpected report verification input")
        }
        if (candidate.messages.includes(final)) {
          policyHeld = true
          await policyGate
        }
        if (response.destroyed) return
        response.writeHead(200, { "Content-Type": "application/json" })
        response.end(JSON.stringify({ choices: [{ index: 0, message: { role: "assistant", content: '{"claims":[]}' }, finish_reason: "stop" }] }))
        return
      }
      const latestInput = messages.findLast((message) => message.role === "user")
      if (!input.stream || !latestInput?.content?.startsWith("This turn is a scheduled check.") ||
          !input.tools?.some((tool) => tool.function.name === "report_schedule")) {
        throw new Error("Expected a scheduled manager check")
      }
      const round = ++modelRounds
      const receipt = (id: string) => messages.find((message) => message.role === "tool" && message.tool_call_id === id)?.content ?? ""
      if (round === 2) {
        if (!receipt(readCallID).includes(fileContents)) throw new Error("The actual read result did not reach the manager")
        await reportGate
      } else if (round === 3) {
        const report = JSON.parse(receipt(reportCallID))
        if (!report.ok || !report.report_pending || report.quiet !== !repeat || report.armed_this_turn !== repeat) {
          throw new Error("The original report receipt did not reach the manager")
        }
      } else if (round !== 1) {
        throw new Error("The check requested an unexpected model round")
      }
      if (response.destroyed) return
      response.writeHead(200, { "Content-Type": "text/event-stream" })
      const chunk = (delta: object, finish: string | null = null) => {
        response.write(`data: ${JSON.stringify({ id: `quiet-check-${round}`, object: "chat.completion.chunk",
          choices: [{ index: 0, delta, finish_reason: finish }] })}\n\n`)
      }
      const call = (id: string, name: string, args: object) => {
        chunk({ tool_calls: [{ index: 0, id, type: "function", function: { name, arguments: JSON.stringify(args) } }] })
      }
      if (round === 1) {
        chunk({ role: "assistant", reasoning_content: thought })
        if (!repeat) chunk({ content: result })
        call(readCallID, "read", { file_path: file })
      } else if (round === 2 || repeat) {
        chunk({ role: "assistant" })
        call(round === 2 ? reportCallID : "repeated-report", "report_schedule",
          repeat ? { findings: repeatedFinding, next_in_s: 300 } : { findings: "" })
      } else {
        chunk({ role: "assistant", content: final })
      }
      chunk({}, round === 3 && !repeat ? "stop" : "tool_calls")
      response.end("data: [DONE]\n\n")
    } catch (error) {
      errors.push(String(error))
      if (!response.headersSent) response.writeHead(400, { "Content-Type": "application/json" })
      response.end(JSON.stringify({ error: { message: String(error), type: "invalid_request_error" } }))
    }
  })
  await new Promise<void>((resolve, reject) => {
    endpoint.once("error", reject)
    endpoint.listen(0, "127.0.0.1", () => { endpoint.off("error", reject); resolve() })
  })
  const address = endpoint.address()
  if (!address || typeof address === "string") throw new Error("The scheduled-check model did not listen")
  return {
    url: `http://127.0.0.1:${address.port}`, errors, releaseReport, releasePolicy,
    rounds: () => modelRounds, policyHeld: () => policyHeld,
    close: () => new Promise<void>((resolve, reject) => {
      endpoint.close((error) => error ? reject(error) : resolve())
      endpoint.closeAllConnections()
      releaseReport()
      releasePolicy()
    }),
  }
}

async function configureScheduledModel(request: APIRequestContext, url: string) {
  const { settings } = await (await request.get("/api/settings")).json()
  expect((await request.put("/api/settings", { data: {
    models: { default: "quiet-transcript", providers: [{ id: "quiet-transcript", label: "Offline schedule transcript",
      base_url: url, model: "fixture-model", api_key: "", api_mode: "chat_completions" }] },
    swarm: { ...settings.swarm, auto_title: false, composer_predictions: false, schedule_min_interval_seconds: 1 },
    memory: { ...settings.memory, auto_review: false },
    ui: { ...settings.ui, transcript_mode: "developer" },
  } })).ok()).toBe(true)
}

test("a watched automatic empty report keeps the check visible during work and after reload", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT !== "1", "requires the gated schedule transcript model")
  await mkdir(info.outputDir, { recursive: true })
  const file = info.outputPath("verification.txt")
  await writeFile(file, fileContents, { mode: 0o600 })
  const model = await startModel(file)
  let scheduleID = ""
  try {
    await configureScheduledModel(request, model.url)
    await page.addInitScript(() => {
      const NativeEventSource = window.EventSource
      const reports: ScheduleReport[] = []
      const ready: string[] = []
      ;(window as BrowserEvents).scheduleQuietReports = reports
      ;(window as BrowserEvents).scheduleQuietReady = ready
      window.EventSource = class extends NativeEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options)
          this.addEventListener("ready", () => { ready.push(new URL(url, location.href).pathname) })
          this.addEventListener("schedule_report", (event) => {
            reports.push(JSON.parse((event as MessageEvent).data))
          })
        }
      }
    })
    await freshConversation(page)
    const row = page.getByTestId("thread-row")
    const threadID = await row.and(page.locator('[aria-current="true"]')).getAttribute("data-id")
    expect(threadID).toBeTruthy()
    const original = row.and(page.locator(`[data-id="${threadID}"]`))
    const other = await request.post("/api/threads", { data: { title: "A separate conversation" } })
    expect(other.status()).toBe(201)
    const otherID = (await other.json()).thread.id as string
    const separate = row.and(page.locator(`[data-id="${otherID}"]`))
    await expect(separate).toBeVisible()
    await expect.poll(() => page.evaluate(() => (window as BrowserEvents).scheduleQuietReady ?? []))
      .toContain(`/api/threads/${threadID}/events`)
    const armed = await request.post("/api/schedules", { data: {
      kind: "thread", thread_id: threadID, title: "Verification check", prompt: "Verify the required inputs.", delay_s: 3,
    } })
    expect(armed.status()).toBe(201)
    scheduleID = (await armed.json()).schedule.id
    const transcript = page.getByTestId("transcript")
    const prose = transcript.getByTestId("assistant-message").filter({ hasText: result })
    const reasoning = transcript.getByTestId("thought-toggle")
    const foldedReasoning = transcript.getByTestId("work-fold").filter({ hasText: "Thought" })
    const showThought = async () => {
      await expect(reasoning.or(foldedReasoning).first()).toBeVisible()
      if (!(await reasoning.isVisible())) await foldedReasoning.click()
      await expect(reasoning).toHaveCount(1)
      if (await reasoning.getAttribute("aria-expanded") === "false") await reasoning.click()
      await expect(transcript.getByTestId("thought-scroll")).toContainText(thought)
    }

    await expect.poll(model.rounds).toBe(2)
    await expect(statusBadge(page)).toContainText("Working")
    await expect(prose).toBeVisible()
    await showThought()
    model.releaseReport()
    // The empty report is published before verification of the final answer.
    // Hold that real policy request so a completed turn cannot mask flicker.
    const reports = () => page.evaluate(() => (window as BrowserEvents).scheduleQuietReports ?? [])
    await expect.poll(async () => (await reports()).map((report) => JSON.parse(report.text)))
      .toMatchObject([{ findings: "", quiet: true }])
    const turnID = (await reports())[0].turn_id
    await expect.poll(model.policyHeld).toBe(true)
    await expect(statusBadge(page)).toContainText("Working")
    await expect(prose).toBeVisible()
    await showThought()
    await expect(transcript.getByText(final, { exact: true })).toHaveCount(0)

    await separate.getByTestId("row-label").click()
    await expect(page.getByTestId("thread-title")).toHaveText("A separate conversation")
    await original.getByTestId("row-label").click()
    await expect(statusBadge(page)).toContainText("Working")
    await expect(prose).toBeVisible()
    await showThought()

    model.releasePolicy()
    await expect(statusBadge(page)).toContainText("Idle")
    const trace = await (await request.get(`/api/trace/${turnID}`)).json()
    expect(trace.turn).toMatchObject({ thread_id: threadID, status: "done", final })
    for (let replay = 0; replay < 2; replay++) {
      await expect(prose).toBeVisible()
      await showThought()
      await expect(transcript.getByText(final, { exact: true })).toHaveCount(1)
      if (!replay) await reloadOpenConversation(page)
    }
    expect(model.errors).toEqual([])
  } finally {
    try { if (scheduleID) await request.delete(`/api/schedules/${scheduleID}`, { timeout: 5000 }) }
    finally { await model.close() }
  }
})

test("repeating a successful report settles the check and keeps its first deadline after reload", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT !== "1", "requires the gated schedule transcript model")
  await mkdir(info.outputDir, { recursive: true })
  const file = info.outputPath("observation.txt")
  await writeFile(file, fileContents, { mode: 0o600 })
  const model = await startModel(file, true)
  let scheduleID = ""
  try {
    await configureScheduledModel(request, model.url)
    await freshConversation(page)
    const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    const armed = await request.post("/api/schedules", { data: {
      kind: "thread", thread_id: threadID, title: "Inspect inputs", prompt: "Check the current evidence.", every_s: 3600,
    } })
    expect(armed.status()).toBe(201)
    scheduleID = (await armed.json()).schedule.id
    const path = `/api/schedules/${scheduleID}`
    const fired = await request.post(`${path}/run`)
    expect(fired.status()).toBe(202)
    const { turn } = await fired.json()
    await expect.poll(model.rounds).toBe(2)
    await expect(statusBadge(page)).toContainText("Working")
    model.releaseReport()
    await expect.poll(async () => (await (await request.get(path)).json()).runs[0]?.status).toBe("findings")
    const { runs, schedule } = await (await request.get(path)).json()
    expect(runs).toMatchObject([{ turn_id: turn.id, summary: repeatedFinding }])
    const trace = await (await request.get(`/api/trace/${turn.id}`)).json()
    expect(trace.turn).toMatchObject({ status: "done", thread_id: threadID })
    const events = trace.events as { kind: string; tool_call_id?: string; text: string }[]
    const reports = events.filter((event) => event.kind === "schedule_report")
    expect(reports.map((event) => JSON.parse(event.text))).toEqual([{ findings: repeatedFinding, quiet: false }])
    const receipts = events.filter((event) => event.kind === "tool_result" && event.tool_call_id !== readCallID)
    expect(receipts.map((event) => JSON.parse(event.text))).toMatchObject([
      { armed_this_turn: true, next_run_at: schedule.next_run_at }, { armed_this_turn: false, duplicate_of: reportCallID },
    ])
    expect(events.filter((event) => ["max_iterations", "error", "model_retry"].includes(event.kind))).toHaveLength(0)
    expect(events.filter((event) => event.kind === "done")).toHaveLength(1)
    expect(trace.llm_calls.filter((call: { agent_id: string }) => call.agent_id === "schedule-answer-policy")).toHaveLength(1)
    const transcript = page.getByTestId("transcript")
    for (const state of ["live", "reloaded"]) {
      if (state === "reloaded") await reloadOpenConversation(page)
      await expect(statusBadge(page)).toContainText("Waiting")
      // Cold history lazily loads the tool ranges on either side of the
      // schedule event. Open both before comparing their actual receipts.
      if (state === "reloaded") {
        const groups = transcript.getByTestId("work-fold")
        await expect(groups.first()).toBeVisible()
        for (const group of await groups.all()) {
          if (await group.getAttribute("aria-expanded") === "false") await group.click()
        }
      }
      await expect(transcript.getByRole("button", { name: /^report_schedule/ })).toHaveCount(2)
      await expect(transcript).toContainText(repeatedFinding)
      await writeFile(info.outputPath(`report-${state}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    }
    expect(model.rounds()).toBe(3)
    expect(model.errors).toEqual([])
    await writeFile(info.outputPath("report-trace.json"), JSON.stringify(trace, null, 2), { mode: 0o600 })
  } finally {
    try { if (scheduleID) await request.delete(`/api/schedules/${scheduleID}`, { timeout: 5000 }) }
    finally { await model.close() }
  }
})

test("scheduled tool prose stays in Trace after one correction and reload", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT !== "1", "requires the offline scheduled manager")
  await mkdir(info.outputDir, { recursive: true })
  const originals = [1, 2].map((n) => `Inspecting.\n<function=exec>\n<parameter=command>echo withheld-${n}</parameter>\n</function>`)
  const errors: string[] = []
  let requests = 0
  const model = createServer(async (incoming, response) => {
    try {
      const chunks: Buffer[] = []
      for await (const chunk of incoming) chunks.push(Buffer.from(chunk))
      const body = JSON.parse(Buffer.concat(chunks).toString()) as ModelInput & { tool_choice?: string }
      if (incoming.headers.authorization || incoming.url !== "/chat/completions" || !body.stream ||
        !body.tools?.some((tool) => tool.function.name === "exec") || (body.tool_choice && body.tool_choice !== "auto")) {
        throw new Error("Expected only a keyless manager stream with optional tools")
      }
      if (requests >= 2 || body.messages.some((m) => m.content?.includes("withheld-")) ||
        (requests === 1 && !body.messages.at(-1)?.content?.includes("tool_calls"))) {
        throw new Error("Unexpected correction, replay, or missing structured call instruction")
      }
      const content = originals[requests++]
      response.writeHead(200, { "Content-Type": "text/event-stream" })
      response.end(`data: ${JSON.stringify({ choices: [{ index: 0, delta: { role: "assistant", content }, finish_reason: "stop" }] })}\n\ndata: [DONE]\n\n`)
    } catch (error) {
      errors.push(String(error))
      response.writeHead(400)
      response.end()
    }
  })
  await new Promise<void>((resolve, reject) => {
    model.once("error", reject)
    model.listen(0, "127.0.0.1", () => { model.off("error", reject); resolve() })
  })
  let scheduleID = ""
  try {
    const address = model.address()
    if (!address || typeof address === "string") throw new Error("Missing offline fixture address")
    await configureScheduledModel(request, `http://127.0.0.1:${address.port}`)
    await freshConversation(page)
    const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    const armed = await request.post("/api/schedules", { data: {
      kind: "thread", thread_id: threadID, title: "Verify current state", prompt: "Inspect the available evidence.", every_s: 3600,
    } })
    expect(armed.status()).toBe(201)
    scheduleID = (await armed.json()).schedule.id
    const path = `/api/schedules/${scheduleID}`
    const fired = await request.post(`${path}/run`)
    expect(fired.status()).toBe(202)
    const { turn } = await fired.json()
    await expect.poll(async () => (await (await request.get(path)).json()).runs[0]?.status).toBe("error")
    const { runs } = await (await request.get(path)).json()
    expect(runs).toMatchObject([{ turn_id: turn.id, summary: expect.stringContaining("did not run") }])
    expect(errors).toEqual([])
    expect(requests).toBe(2)
    const trace = await (await request.get(`/api/trace/${turn.id}`)).json()
    const events = trace.events as { kind: string; text: string; message_id?: string }[]
    expect(trace.turn.status).toBe("error")
    expect(trace.turn.final || "").toBe("")
    expect(events.filter((event) => ["agent_message", "tool_call", "tool_result", "schedule_report"].includes(event.kind))).toEqual([])
    const rejected = events.filter((event) => event.kind === "scheduled_tool_prose_rejected")
    expect(rejected.map((event) => event.text)).toEqual(originals)
    expect(new Set(rejected.map((event) => event.message_id)).size).toBe(2)
    const log = await (await request.get(`/api/threads/${threadID}/log?view=messages`)).json()
    expect(JSON.stringify(log)).not.toContain("withheld-")
    const transcript = page.getByTestId("transcript")
    for (const phase of ["live", "reloaded"]) {
      if (phase === "reloaded") await reloadOpenConversation(page)
      await expect(transcript).toContainText("that call did not run")
      await expect(transcript).not.toContainText(/<function=|<parameter=|withheld-/)
      const panel = await openSidePanel(page)
      await panel.getByRole("tab", { name: "Trace", exact: true }).click()
      const full = panel.getByTestId("trace-log")
      if (!(await full.isVisible())) await panel.getByTestId("trace-log-toggle").click()
      const calls = panel.getByTestId("trace-model-calls")
      await calls.locator("summary").click()
      await expect(calls.getByRole("listitem")).toHaveCount(2)
      await expect(calls).toContainText("finish_reason=stop")
      await expect(calls).toContainText("tool_call_signal=none")
      await expect(calls).not.toContainText("withheld-")
      const rows = full.getByTestId("rejected-tool-output")
      await expect(rows).toHaveCount(2)
      for (const [index, raw] of originals.entries()) {
        const row = rows.nth(index)
        await expect(row.locator("summary")).toBeVisible()
        await expect(row.locator("pre")).toHaveCount(0)
        await row.locator("summary").click()
        await expect(row.locator("pre")).toHaveCount(1)
        expect(await row.locator("pre").textContent()).toBe(raw)
      }
      await expect(transcript).not.toContainText("withheld-")
      await writeFile(info.outputPath(`tool-prose-${phase}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    }
  } finally {
    try { if (scheduleID && !page.isClosed()) await request.delete(`/api/schedules/${scheduleID}`, { timeout: 5000 }) }
    finally {
      model.closeAllConnections()
      await new Promise<void>((resolve) => model.close(() => resolve()))
    }
  }
})

test("a scheduled preamble stays private and the third consecutive failure pauses only its check", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT !== "1", "requires the offline scheduled manager")
  await mkdir(info.outputDir, { recursive: true })
  const candidate = "I will start the review now."
  const task = "Report the current state of the workspace."
  const errors: string[] = []
  let managers = 0
  let classifications = 0
  const model = createServer(async (incoming, response) => {
    try {
      const chunks: Buffer[] = []
      for await (const chunk of incoming) chunks.push(Buffer.from(chunk))
      const body = JSON.parse(Buffer.concat(chunks).toString()) as ModelInput & { tool_choice?: string }
      if (incoming.headers.authorization || incoming.url !== "/chat/completions") throw new Error("Expected a keyless Chat endpoint")
      if (!body.stream) {
        if (body.tools?.length || body.messages.length !== 2 || !body.messages[0]?.content?.includes('"scheduled_result"')) {
          throw new Error("Expected an isolated result classification")
        }
        const data = JSON.parse(body.messages[1].content ?? "{}")
        if (data.messages.length !== 1 || data.messages[0] !== candidate || !data.scheduled_task.includes(task)) {
          throw new Error("Result verification lost the task or its private answer")
        }
        classifications++
        const content = JSON.stringify({ claims: [], scheduled_result: "preamble_only" })
        response.writeHead(200, { "Content-Type": "application/json" })
        response.end(JSON.stringify({ choices: [{ index: 0, message: { role: "assistant", content }, finish_reason: "stop" }] }))
        return
      }
      if (!body.tools?.some((tool) => tool.function.name === "report_schedule") || (body.tool_choice && body.tool_choice !== "auto") ||
          body.messages.some((message) => message.content?.includes(candidate)) || ++managers > 3) {
        throw new Error("Unexpected replay, forced tool use or duplicate model request")
      }
      response.writeHead(200, { "Content-Type": "text/event-stream" })
      const choices = [{ index: 0, delta: { role: "assistant", content: candidate }, finish_reason: "stop" }]
      response.end(`data: ${JSON.stringify({ choices })}\n\ndata: [DONE]\n\n`)
    } catch (err) {
      errors.push(String(err))
      response.writeHead(400)
      response.end()
    }
  })
  await new Promise<void>((resolve, reject) => {
    model.once("error", reject)
    model.listen(0, "127.0.0.1", () => { model.off("error", reject); resolve() })
  })
  const paths: string[] = []
  try {
    const address = model.address()
    if (!address || typeof address === "string") throw new Error("Missing offline fixture address")
    await configureScheduledModel(request, `http://127.0.0.1:${address.port}`)
    await freshConversation(page)
    const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    for (const title of ["Review the workspace", "Other check"]) {
      const created = await request.post("/api/schedules", { data: {
        kind: "thread", thread_id: threadID, title, prompt: task, every_s: 3600,
      } })
      expect(created.status()).toBe(201)
      paths.push(`/api/schedules/${(await created.json()).schedule.id}`)
    }
    const [path, other] = paths
    for (const count of [1, 2, 3]) {
      const fire = await request.post(`${path}/run`)
      expect(fire.status()).toBe(202)
      const { turn } = await fire.json()
      await expect.poll(async () => (await (await request.get(path)).json()).runs.at(-1)?.status).toBe("error")
      const { schedule, runs } = await (await request.get(path)).json()
      expect(runs).toHaveLength(count)
      expect(runs.at(-1)).toMatchObject({ turn_id: turn.id, preamble_streak: count, summary: expect.stringContaining("scheduled_preamble_only") })
      expect(schedule.status).toBe(count === 3 ? "paused" : "active")
      const trace = await (await request.get(`/api/trace/${turn.id}`)).json()
      expect(trace.turn).toMatchObject({ status: "error", final: "", error: runs.at(-1).summary })
      expect(trace.events).toContainEqual(expect.objectContaining({ kind: "error", err: trace.turn.error }))
      expect(trace.llm_calls).toContainEqual(expect.objectContaining({ agent_id: "manager", finish_reason: "stop", tool_call_signal: "none" }))
      expect(JSON.stringify(trace)).not.toContain(candidate)
      expect(errors).toEqual([])
      expect([managers, classifications]).toEqual([count, count])
    }
    expect((await (await request.get(other)).json()).schedule.status).toBe("active")
    expect((await request.post(`${path}/run`)).ok()).toBe(false)
    const transcript = page.getByTestId("transcript")
    for (const phase of ["live", "reloaded"]) {
      if (phase === "reloaded") await reloadOpenConversation(page)
      await expect(transcript).toContainText("paused after 3 consecutive replies")
      await expect(transcript).not.toContainText(candidate)
      const panel = await openSidePanel(page)
      await panel.getByRole("tab", { name: "Trace", exact: true }).click()
      await expect(panel).toContainText("scheduled_preamble_only")
      const log = panel.getByTestId("trace-log")
      if (!(await log.isVisible())) await panel.getByTestId("trace-log-toggle").click()
      const calls = panel.getByTestId("trace-model-calls")
      await calls.locator("summary").click()
      await expect(calls).toContainText("finish_reason=stop")
      await expect(calls).toContainText("tool_call_signal=none")
      await expect(panel).not.toContainText(candidate)
      await writeFile(info.outputPath(`scheduled-preamble-${phase}.png`), await page.screenshot({ animations: "disabled" }), { mode: 0o600 })
    }
    expect(errors).toEqual([])
  } finally {
    try {
      for (const path of paths) await request.delete(path, { timeout: 5000 })
    } finally {
      model.closeAllConnections()
      await new Promise<void>((resolve) => model.close(() => resolve()))
    }
  }
})
