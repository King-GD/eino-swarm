import { expect, test as base, type APIRequestContext, type Page } from "@playwright/test"
import { createServer } from "node:http"
import { writeFile } from "node:fs/promises"
import { expectEditorText, expandTurnProcess, readEarlierTranscript } from "./session"

const failure = "The fixture rejected this request."
const originalText = "Inspect the available workspace and report the findings."
const result = "The check is complete."

type ModelRequest = {
  messages: { role: string; content?: string }[]
  stream?: boolean
  tools?: unknown[]
  tool_choice?: string
}
type Loopback = { recover: () => void; pauseAfterRetry: () => void; hold: () => void; calls: ModelRequest[]; faults: string[] }
type StoredTurn = { id: string; status: string; user_text: string }

const test = base.extend<{ loopback: Loopback }>({
  loopback: async ({ request }, use) => {
    let rejecting = true, held = false, requestTool = false
    const calls: ModelRequest[] = [], faults: string[] = []
    const endpoint = createServer((incoming, response) => {
      let body = ""
      incoming.setEncoding("utf8")
      incoming.on("data", (part: string) => { body += part })
      incoming.on("end", () => {
        try {
          const input = JSON.parse(body) as ModelRequest
          if (input.messages[0]?.role === "system" && input.messages[0].content?.startsWith("## Schedule answer claims")) {
            if (input.stream || input.tools?.length || input.tool_choice !== "none" ||
              input.messages.length !== 2 || input.messages[1].role !== "user" ||
              JSON.stringify(JSON.parse(input.messages[1].content ?? "{}").messages) !== JSON.stringify([result])) {
              throw new Error("Unexpected schedule policy request or candidate")
            }
            response.writeHead(200, { "Content-Type": "application/json" })
            response.end(JSON.stringify({ choices: [{ index: 0, message: { role: "assistant", content: '{"claims":[]}' }, finish_reason: "stop" }] }))
            return
          }
          calls.push(input)
          if (held) return
          if (rejecting) {
            response.writeHead(401, { "Content-Type": "application/json" })
            response.end(JSON.stringify({ error: { message: failure, type: "invalid_request_error" } }))
            return
          }
          if (requestTool) {
            requestTool = false
            response.writeHead(200, { "Content-Type": "text/event-stream" })
            const tool = { index: 0, id: "retry-check", type: "function", function: {
              name: "wait_agents", arguments: JSON.stringify({ agent_ids: [] }),
            } }
            response.end(`data: ${JSON.stringify({ id: "retry-fixture", object: "chat.completion.chunk", choices: [{ index: 0, delta: { role: "assistant", tool_calls: [tool] }, finish_reason: null }] })}\n\ndata: ${JSON.stringify({ id: "retry-fixture", object: "chat.completion.chunk", choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }] })}\n\ndata: [DONE]\n\n`)
            return
          }
          response.writeHead(200, { "Content-Type": "text/event-stream" })
          response.end(`data: ${JSON.stringify({ id: "retry-fixture", object: "chat.completion.chunk", choices: [{ index: 0, delta: { role: "assistant", content: result }, finish_reason: null }] })}\n\ndata: ${JSON.stringify({ id: "retry-fixture", object: "chat.completion.chunk", choices: [{ index: 0, delta: {}, finish_reason: "stop" }] })}\n\ndata: [DONE]\n\n`)
        } catch (error) {
          faults.push(String(error))
          response.writeHead(400, { "Content-Type": "application/json" })
          response.end(JSON.stringify({ error: { message: String(error), type: "invalid_request_error" } }))
        }
      })
    })
    await new Promise<void>((resolve) => endpoint.listen(0, "127.0.0.1", resolve))
    try {
      const address = endpoint.address()
      if (!address || typeof address === "string") throw new Error("Retry fixture did not listen")
      const { settings } = await (await request.get("/api/settings")).json()
      expect((await request.put("/api/settings", { data: {
        models: { default: "retry-fixture", providers: [{ id: "retry-fixture", label: "Offline retry regression",
          base_url: `http://127.0.0.1:${address.port}`, model: "offline", api_key: "", context_window: 128000 }] },
        swarm: { ...settings.swarm, auto_title: false, composer_predictions: false },
        memory: { ...settings.memory, auto_review: false },
      } })).ok()).toBe(true)
      await use({
        recover: () => { rejecting = false },
        pauseAfterRetry: () => { rejecting = false; requestTool = true },
        hold: () => { held = true }, calls, faults,
      })
      expect(faults).toEqual([])
    } finally {
      await new Promise<void>((resolve, reject) => {
        endpoint.close((error) => error ? reject(error) : resolve())
        endpoint.closeAllConnections()
      })
    }
  },
})

test.skip(process.env.ZWAI_E2E_MODEL_API_ERROR !== "1", "requires the opt-in keyless loopback model endpoint")

async function turns(request: APIRequestContext, id: string): Promise<StoredTurn[]> {
  const response = await request.get(`/api/threads/${id}/turns`)
  expect(response.ok()).toBe(true)
  return (await response.json()).turns
}

async function reopenFailure(page: Page, id: string) {
  await page.reload()
  await page.getByTestId("dest-chats").click()
  await page.locator(`[data-testid="thread-row"][data-id="${id}"]`).getByTestId("row-label").click()
}

/** The source failure and its Retry cross the real HTTP/model/store boundary.
 *  Retry continues that same turn from the context it had when the call failed. */
async function openFailure(page: Page, request: APIRequestContext, loopback: Loopback, locale = "en", cancelled = false) {
  await request.put("/api/settings", { data: { ui: { locale } } })
  const created = await request.post("/api/threads", { data: { title: `Retry terminal failure ${locale}` } })
  expect(created.ok()).toBe(true)
  const id = (await created.json()).thread.id as string
  if (cancelled) loopback.hold()
  const started = await request.post(`/api/threads/${id}/steer`, { data: { text: originalText } })
  expect(started.ok()).toBe(true)
  const original = (await started.json()).turn as StoredTurn
  if (cancelled) {
    await expect.poll(() => loopback.calls.length).toBeGreaterThan(0)
    expect((await request.post(`/api/threads/${id}/interrupt`)).ok()).toBe(true)
  }
  await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === original.id)?.status,
    { timeout: 60_000 }).toBe(cancelled ? "cancelled" : "error")
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.locator(`[data-testid="thread-row"][data-id="${id}"]`).getByTestId("row-label").click()
  return { id, original }
}

test.afterEach(async ({ request }) => {
  await request.put("/api/settings", { data: { ui: { locale: "system" } } })
})

test("a failed plan cannot be retried with execution tools after leaving planning", async ({ page, request, loopback }) => {
  const created = await request.post("/api/threads", { data: { title: "Planning retry" } })
  expect(created.ok()).toBe(true)
  const id = (await created.json()).thread.id as string
  const base = `/api/threads/${id}`
  const setMode = async (plan_mode: boolean) => {
    const response = await request.patch(base, { data: { plan_mode } })
    expect(response.ok()).toBe(true)
    expect((await response.json()).thread.plan_mode).toBe(plan_mode)
  }
  await setMode(true)
  const first = await request.post(`${base}/steer`, { data: { text: originalText } })
  expect(first.ok()).toBe(true)
  const turn = (await first.json()).turn as StoredTurn
  const status = async () => (await turns(request, id)).find(row => row.id === turn.id)?.status
  await expect.poll(status, { timeout: 60_000 }).toBe("error")
  const before = loopback.calls.length
  expect(before).toBeGreaterThan(0)
  await setMode(false)
  loopback.recover()
  const refused = await request.post(`${base}/retry`, { data: { turn_id: turn.id } })
  expect(refused.status()).toBe(409)
  expect((await refused.json()).code).toBe("plan_changed")
  expect(await status()).toBe("error")
  expect(loopback.calls).toHaveLength(before)
  await setMode(true)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.locator(`[data-testid="thread-row"][data-id="${id}"]`).getByTestId("row-label").click()
  await expect(page.getByTestId("plan-banner")).toBeVisible()
  await page.getByTestId("transcript-error-retry").click()
  await expect.poll(status, { timeout: 60_000 }).toBe("done")
  expect((await turns(request, id)).map(row => row.id)).toEqual([turn.id])
  expect(loopback.calls.length).toBeGreaterThan(before)
  for (const call of loopback.calls) {
    const names = (call.tools as { function: { name: string } }[]).map(tool => tool.function.name)
    expect(names).toContain("propose_plan")
    for (const name of ["write", "edit", "exec", "open_task_panel", "schedule_task"]) {
      expect(names).not.toContain(name)
    }
  }
  expect(loopback.faults).toEqual([])
})

test("a failed implementation cannot confer approval through ordinary Retry", async ({ page, request, loopback }) => {
  const created = await request.post("/api/threads", { data: { title: "Implementation retry" } })
  expect(created.ok()).toBe(true)
  const id = (await created.json()).thread.id as string
  const base = `/api/threads/${id}`
  const heading = "Inspect current entries"
  const first = `# ${heading}`
  const next = "# Check recent updates"
  const save = async (plan_markdown: string) => {
    const response = await request.patch(base, { data: { plan_mode: true, plan_markdown } })
    expect(response.ok()).toBe(true)
    expect((await response.json()).thread.plan_markdown).toBe(plan_markdown)
  }
  await save(first)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.locator(`[data-testid="thread-row"][data-id="${id}"]`).getByTestId("row-label").click()
  await expect(page.getByTestId("plan-text").getByRole("heading", { level: 1, name: heading, exact: true })).toBeVisible()
  await page.getByTestId("plan-implement").click()
  const failed = page.getByTestId("transcript").locator("p.stream-text").filter({ hasText: failure })
  await expect(failed).toBeVisible()
  await expect.poll(async () => (await turns(request, id)).map(row => row.status)).toEqual(["error"])
  const [turn] = await turns(request, id)
  const retry = page.getByTestId("transcript-error-retry")
  await expect(retry).toHaveCount(0)
  await reopenFailure(page, id)
  await expect(failed).toBeVisible()
  await expect(retry).toHaveCount(0)
  expect(loopback.calls).toHaveLength(1)
  expect(loopback.calls[0].messages[0].content).toContain(first)
  loopback.recover()
  const refuse = async () => {
    const refused = await request.post(`${base}/retry`, { data: { turn_id: turn.id } })
    expect(refused.status()).toBe(409)
    expect((await refused.json()).code).toBe("no_failed_turn")
    expect((await turns(request, id)).map(row => [row.id, row.status])).toEqual([[turn.id, "error"]])
    expect(loopback.calls).toHaveLength(1)
  }
  await refuse()
  await save(next)
  expect((await request.patch(base, { data: { plan_mode: false } })).ok()).toBe(true)
  await refuse()
  // The refusal must not prevent a new, explicit acceptance.
  await save(next)
  const approved = await request.post(`${base}/plan/implement`)
  expect(approved.ok()).toBe(true)
  const replacement = (await approved.json()).turn as StoredTurn
  expect(replacement.id).not.toBe(turn.id)
  await expect.poll(async () => (await turns(request, id)).find(row => row.id === replacement.id)?.status).toBe("done")
  expect(loopback.calls).toHaveLength(2)
  expect(loopback.calls[1].messages[0].content).toContain(next)
  expect(loopback.calls[1].messages[0].content).not.toContain(first)
})

function observeWrites(page: Page, id: string) {
  const writes: string[] = []
  page.on("request", (incoming) => {
    const path = new URL(incoming.url()).pathname
    if (["POST", "PATCH", "DELETE"].includes(incoming.method()) &&
      (path === `/api/threads/${id}` || path === `/api/threads/${id}/turns` ||
        path === `/api/threads/${id}/retry` ||
        path === `/api/threads/${id}/steer` || path === `/api/threads/${id}/deliver` || path === `/api/threads/${id}/interrupt` ||
        path.startsWith(`/api/threads/${id}/followups`) || path.startsWith("/api/schedules"))) {
      writes.push(`${incoming.method()} ${path}`)
    }
  })
  return writes
}

for (const locale of ["en", "zh"] as const) {
  test(`Retry continues the failed turn once after reload (${locale})`, async ({ page, request, loopback }, info) => {
    const { id, original } = await openFailure(page, request, loopback, locale)
    const transcript = page.getByTestId("transcript")
    const terminal = transcript.locator("p.stream-text").filter({ hasText: failure })
    const retry = transcript.getByTestId("transcript-error-retry")
    const editor = transcript.getByTestId("user-message-editor")
    await expect(terminal).toBeVisible()
    await expect(retry).toHaveText(locale === "zh" ? "重试" : "Retry")
    await reopenFailure(page, id)
    await expect(retry).toBeEnabled()
    const sourceTrace = await (await request.get(`/api/trace/${original.id}`)).json()
    const sourceSeq = sourceTrace.events.find((event: { kind: string }) => event.kind === "user_message")?.seq
    expect(sourceSeq).toBeGreaterThan(0)
    const before = await turns(request, id)
    const beforeCalls = loopback.calls.length
    const submissions: Record<string, unknown>[] = []
    const writes = observeWrites(page, id)
    let release!: () => void
    const held = new Promise<void>((resolve) => { release = resolve })
    await page.route(`**/api/threads/${id}/retry`, async (route) => {
      submissions.push(route.request().postDataJSON())
      await held
      await route.continue()
    })
    loopback.recover()
    try {
      await retry.dblclick()
      await expect.poll(() => submissions.length).toBe(1)
      expect(submissions).toEqual([{ turn_id: original.id }])
      await expect(editor).toHaveCount(0)
      expect(writes).toEqual([`POST /api/threads/${id}/retry`])
      expect(await turns(request, id)).toEqual(before)
      expect(loopback.calls).toHaveLength(beforeCalls)
      await writeFile(info.outputPath(`terminal-retry-pending-${locale}.png`), await page.screenshot(), { mode: 0o600 })
      const accepted = page.waitForResponse((response) => response.request().method() === "POST" &&
        new URL(response.url()).pathname === `/api/threads/${id}/retry`)
      release()
      expect((await accepted).ok()).toBe(true)
      await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === original.id)?.status,
        { timeout: 60_000 }).toBe("done")
      const stored = await turns(request, id)
      expect(stored).toHaveLength(1)
      expect(stored[0]).toMatchObject({ id: original.id, user_text: originalText, status: "done" })
      expect(loopback.calls.at(-1)?.messages.filter((message) => message.role === "user")).toEqual([
        expect.objectContaining({ role: "user", content: originalText }),
      ])
      const after = await (await request.get(`/api/trace/${original.id}`)).json()
      expect(after.events.some((event: { kind: string }) => event.kind === "rewound")).toBe(false)
      expect(after.events.some((event: { kind: string }) => event.kind === "error")).toBe(true)
      expect(after.events.find((event: { kind: string }) => event.kind === "user_message")?.seq).toBe(sourceSeq)
      expect(after.events.some((event: { kind: string }) => event.kind === "failure_continued")).toBe(true)
      await expect(transcript.getByTestId("user-message")).toHaveCount(1)
      await expect(transcript.getByTestId("user-message")).toHaveText(originalText)
      // Completed turns fold ordinary notices. Observe the settled UI even
      // when the live continuation arrives before the retry acknowledgement.
      await expect(transcript.getByText(result, { exact: true })).toBeVisible()
      const continuation = transcript.getByText(locale === "zh" ? "从失败处的上下文继续。" : "Continuing from the failed step.")
      await expect(continuation).toHaveCount(0)
      await expandTurnProcess(transcript.getByTestId("turn-process"))
      await expect(continuation).toBeVisible()
      await expect(editor).toHaveCount(0)
      await expect(terminal).toHaveCount(0)
      await expect(retry).toHaveCount(0)
      expect(submissions).toHaveLength(1)
      await reopenFailure(page, id)
      await expect(transcript.getByTestId("user-message")).toHaveText(originalText)
      await expect(retry).toHaveCount(0)
    } finally {
      release()
    }
  })
}

test("Retry continues the failed turn while keeping a separate unsent composer draft", async ({ page, request, loopback }) => {
  const { id, original } = await openFailure(page, request, loopback)
  const draft = "This separate follow-up has not been submitted."
  const composer = page.getByTestId("composer-input")
  await composer.fill(draft)
  const submissions: Record<string, unknown>[] = []
  await page.route(`**/api/threads/${id}/retry`, async (route) => {
    submissions.push(route.request().postDataJSON())
    await route.continue()
  })
  loopback.recover()
  const transcript = page.getByTestId("transcript")
  await transcript.getByTestId("transcript-error-retry").click()
  await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === original.id)?.status).toBe("done")
  expect(submissions).toEqual([{ turn_id: original.id }])
  await expectEditorText(composer, draft)
  await expect(transcript.getByTestId("user-message-editor")).toHaveCount(0)
  expect((await turns(request, id)).map((turn) => turn.id)).toEqual([original.id])
})

test("a refused Retry preserves the original failure and can be clicked again", async ({ page, request, loopback }) => {
  const { id, original } = await openFailure(page, request, loopback)
  const transcript = page.getByTestId("transcript")
  const retry = transcript.getByTestId("transcript-error-retry")
  const before = await turns(request, id)
  const sourceTrace = await (await request.get(`/api/trace/${original.id}`)).json()
  const beforeCalls = loopback.calls.length
  loopback.recover()
  let attempts = 0
  await page.route(`**/api/threads/${id}/retry`, async (route) => {
    expect(route.request().postDataJSON()).toEqual({ turn_id: original.id })
    attempts++
    if (attempts === 1) {
      await route.fulfill({ status: 503, json: { error: "Retry submission is temporarily unavailable." } })
    } else await route.continue()
  })
  await retry.click()
  await expect(page.getByText("Retry submission is temporarily unavailable.", { exact: true })).toBeVisible()
  await expect(retry).toBeEnabled()
  await expect(transcript.locator("p.stream-text").filter({ hasText: failure })).toBeVisible()
  await expect(transcript.getByTestId("user-message-editor")).toHaveCount(0)
  expect(await turns(request, id)).toEqual(before)
  expect((await (await request.get(`/api/trace/${original.id}`)).json()).events).toEqual(sourceTrace.events)
  expect(loopback.calls).toHaveLength(beforeCalls)
  await retry.click()
  await expect.poll(() => attempts).toBe(2)
  await expect(retry).toHaveCount(0)
  await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === original.id)?.status).toBe("done")
  expect((await turns(request, id)).map((turn) => turn.user_text)).toEqual([originalText])
})

test("Retry continues the latest failed turn and leaves the earlier turn in place", async ({ page, request, loopback }, info) => {
  const { id, original } = await openFailure(page, request, loopback)
  // The earlier failure stays above the viewport. Retry continues the latest
  // failed turn and does not follow historical retry_turn_id.
  const legacyText = Array.from({ length: 120 }, (_, line) => `Legacy fixture retry cue, line ${line + 1}.`).join("\n")
  const created = await request.post(`/api/threads/${id}/turns`, { data: { text: legacyText } })
  expect(created.ok()).toBe(true)
  const legacy = (await created.json()).turn as StoredTurn
  await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === legacy.id)?.status,
    { timeout: 60_000 }).toBe("error")
  const before = await turns(request, id)
  const sourceTrace = await (await request.get(`/api/trace/${original.id}`)).json()
  const sourceSeq = sourceTrace.events.find((event: { kind: string }) => event.kind === "user_message")?.seq
  expect(before).toEqual(expect.arrayContaining([
    expect.objectContaining({ id: original.id, user_text: originalText, status: "error" }),
    expect.objectContaining({ id: legacy.id, user_text: legacyText, status: "error" }),
  ]))
  const beforeCalls = loopback.calls.length
  const writes = observeWrites(page, id)
  const submissions: Record<string, unknown>[] = []
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  let releaseAcknowledgement!: () => void
  const acknowledgement = new Promise<void>((resolve) => { releaseAcknowledgement = resolve })
  let pendingMetadata = 0
  await page.route(`**/api/threads/${id}/turns`, async (route) => {
    if (route.request().method() === "GET") {
      pendingMetadata++
      await held
      // Legacy builds persisted this ancestry. Current writes no longer create
      // continuation turns, so simulate that stored relationship on the read.
      const response = await route.fetch()
      expect(response.ok()).toBe(true)
      const body = await response.json() as { turns: StoredTurn[] }
      await route.fulfill({ response, json: { ...body, turns: body.turns.map((turn) =>
        turn.id === legacy.id ? { ...turn, retry_turn_id: original.id } : turn,
      ) } })
      return
    }
    if (route.request().method() === "POST") {
      submissions.push({ rewind: route.request().postDataJSON() })
      await route.fulfill({ status: 500, json: { error: "Retry must not rewind." } })
      return
    }
    await route.continue()
  })
  await page.route(`**/api/threads/${id}/retry`, async (route) => {
    submissions.push(route.request().postDataJSON())
    const response = await route.fetch()
    await acknowledgement
    await route.fulfill({ response })
  })
  try {
    await reopenFailure(page, id)
    const transcript = page.getByTestId("transcript")
    const retry = transcript.getByTestId("transcript-error-retry")
    await expect.poll(() => pendingMetadata).toBeGreaterThan(0)
    await expect(transcript.locator("p.stream-text").filter({ hasText: failure })).toHaveCount(2)
    const originalBubble = transcript.getByTestId("user-message").filter({ hasText: originalText })
    await readEarlierTranscript(page, originalBubble)
    await expect(originalBubble).toBeAttached()
    await transcript.evaluate((el) => { el.scrollTop = el.scrollHeight })
    await expect(originalBubble).not.toBeInViewport()
    await expect(retry).toHaveCount(0)
    await expect(transcript.getByTestId("user-message-editor")).toHaveCount(0)
    expect(writes).toEqual([])
    expect(await turns(request, id)).toEqual(before)
    expect(loopback.calls).toHaveLength(beforeCalls)
    await writeFile(info.outputPath("terminal-retry-ancestry-pending.png"), await page.screenshot(), { mode: 0o600 })
    loopback.recover()
    release()
    await expect(retry).toBeEnabled()
    const accepted = page.waitForResponse((response) => response.request().method() === "POST" &&
      new URL(response.url()).pathname === `/api/threads/${id}/retry`)
    await retry.click()
    await expect.poll(() => submissions.length).toBe(1)
    expect(submissions).toEqual([{ turn_id: legacy.id }])
    expect(writes).toEqual([`POST /api/threads/${id}/retry`])
    await expect(transcript.getByTestId("user-message-editor")).toHaveCount(0)
    await expect.poll(async () => (await turns(request, id)).find((turn) => turn.id === legacy.id)?.status,
      { timeout: 60_000 }).toBe("done")
    const stored = await turns(request, id)
    expect(stored).toHaveLength(2)
    expect(stored.find((turn) => turn.id === original.id)).toMatchObject({ user_text: originalText, status: "error" })
    expect(stored.find((turn) => turn.id === legacy.id)).toMatchObject({ user_text: legacyText, status: "done" })
    expect(loopback.calls.at(-1)?.messages.filter((message) => message.role === "user").map((message) => message.content)).toEqual([
      originalText, legacyText,
    ])
    const originalTrace = await (await request.get(`/api/trace/${original.id}`)).json()
    expect(originalTrace.events.find((event: { kind: string }) => event.kind === "user_message")?.seq).toBe(sourceSeq)
    expect(originalTrace.events.some((event: { kind: string }) => event.kind === "rewound")).toBe(false)
    const continued = await (await request.get(`/api/trace/${legacy.id}`)).json()
    expect(continued.events.some((event: { kind: string }) => event.kind === "failure_continued")).toBe(true)
    expect(continued.events.some((event: { kind: string }) => event.kind === "rewound")).toBe(false)
    const status = page.getByTestId("status-badge")
    await expect(transcript.getByText(result, { exact: true })).toBeVisible()
    await expect(status).toHaveText("Idle")
    releaseAcknowledgement()
    const response = await accepted
    expect(response.ok()).toBe(true)
    expect(await response.finished()).toBeNull()
    await expect(status).toHaveText("Idle")
    await expect(transcript.getByTestId("user-message")).toHaveCount(2)
    await expect(transcript.locator("p.stream-text").filter({ hasText: failure })).toHaveCount(1)
    const continuation = transcript.getByText("Continuing from the failed step.")
    await expect(continuation).toHaveCount(0)
    await expandTurnProcess(transcript.getByTestId("turn-process").last())
    await expect(continuation).toBeVisible()
    await writeFile(info.outputPath("terminal-retry-ancestry-continued.png"), await page.screenshot(), { mode: 0o600 })
  } finally {
    release()
    releaseAcknowledgement()
  }
})

test("a human interruption does not offer failure Retry", async ({ page, request, loopback }) => {
  await openFailure(page, request, loopback, "en", true)
  await expect(page.getByTestId("transcript").getByTestId("turn-boundary")).toBeVisible()
  await expect(page.getByTestId("transcript-error-retry")).toHaveCount(0)
})

test("a late Retry reply leaves the new tool-round pause actionable", async ({ page, request, loopback }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const configured = await request.put("/api/settings", { data: { swarm: { ...settings.swarm, manager_max_iterations: 1 } } })
  expect(configured.ok()).toBe(true)
  await page.addInitScript(() => {
    const fetch = window.fetch
    window.fetch = async (...args) => {
      const response = await fetch(...args)
      if (typeof args[0] === "string" && args[0].endsWith("/retry")) {
        const read = response.json.bind(response)
        response.json = async () => {
          const body = await read()
          setTimeout(() => { document.documentElement.dataset.retryReply = "read" }, 0)
          return body
        }
      }
      return response
    }
  })

  let id = ""
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  try {
    const opened = await openFailure(page, request, loopback)
    id = opened.id
    const { original } = opened
    loopback.pauseAfterRetry()
    let accepted = false
    await page.route(`**/api/threads/${id}/retry`, async (route) => {
      const response = await route.fetch()
      expect(response.ok()).toBe(true)
      accepted = true
      await held
      await route.fulfill({ response })
    }, { times: 1 })

    const badge = page.getByTestId("status-badge")
    await page.getByTestId("transcript-error-retry").click()
    await expect.poll(() => accepted).toBe(true)
    await expect(badge).toContainText("Waiting")
    const paused = page.getByTestId("iteration-limit")
    const proceed = paused.getByRole("button", { name: "Continue for more tool rounds" })
    await expect(proceed).toBeEnabled()
    release()
    await expect(page.locator("html")).toHaveAttribute("data-retry-reply", "read")
    await expect(badge).toContainText("Waiting")
    await proceed.click()
    await expect(page.getByTestId("transcript")).toContainText(result)
    await expect(badge).toContainText("Idle")
    expect(await turns(request, id)).toEqual([expect.objectContaining({ id: original.id, status: "done" })])
  } finally {
    release()
    if (id) await request.post(`/api/threads/${id}/interrupt`).catch(() => undefined)
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})
