import { expect, test, type Page } from "@playwright/test"
import { execFileSync } from "node:child_process"
import { writeFile } from "node:fs/promises"
import { join } from "node:path"
import { composer, expandTurnProcess, freshConversation, readEarlierTranscript, reloadOpenConversation } from "./session"
import { startWorkerCompletionFixture, prematureWorkerAnswer, collectedWorkerAnswer, workerCompletionResult, workerProgressAnswer } from "./worker-completion-fixture"

type CompletionEvent = {
  thread_id: string; turn_id: string; seq: number; kind: string; agent_id: string; text: string
  tool_call_id?: string; err?: string
}

async function expectStoppedCollection(page: Page) {
  const transcript = page.getByTestId("transcript")
  await expect(page.getByTestId("status-badge")).toContainText("Idle")
  await expect(transcript).toContainText("Stopped before collecting delegated results.")
  await expect(transcript).not.toContainText(prematureWorkerAnswer)
  await expect(transcript).not.toContainText(collectedWorkerAnswer)
  await expect(transcript.getByRole("button", { name: "Stop waiting for delegated results", exact: true })).toHaveCount(0)
  await expect(transcript.getByRole("button", { name: "Continue to collect delegated results", exact: true })).toHaveCount(0)
  await expect(transcript.getByRole("button", { name: /^(Retry|Retry request)$/ })).toHaveCount(0)
  await expect(transcript.getByTestId("output-budget-retry")).toHaveCount(0)
}

test("worker event wait keeps the turn visible and collects its first result", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the offline worker completion fixture")
  const fixture = await startWorkerCompletionFixture({ eventWait: true })
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false }, memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    await composer(page).fill("Delegate and collect the inspection.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    await expect(page.getByTestId("status-badge")).toContainText("Working")
    await expect.poll(() => fixture.state().workerRequests).toBe(1)
    await expect.poll(() => fixture.state().managerRequests).toBe(2)
    await expect.poll(async () => {
      const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
      const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
      return trace.events.some((event: CompletionEvent) => event.kind === "tool_call" && event.tool_call_id === "collect-original-worker")
    }).toBe(true)
    await expect(transcript).not.toContainText(collectedWorkerAnswer)
    expect(fixture.state()).toMatchObject({ managerRequests: 2, workerRequests: 1, cancelled: false })
    fixture.allowResult()
    await expect(transcript).toContainText(collectedWorkerAnswer)
    await expect(page.getByTestId("status-badge")).toContainText("Idle")
    await reloadOpenConversation(page)
    await expect(transcript).toContainText(collectedWorkerAnswer)
    expect(fixture.errors).toEqual([])
    expect(fixture.state()).toMatchObject({ managerRequests: 3, workerRequests: 1, cancelled: false })
  } finally {
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("an ordinary manager yield keeps its worker alive until the actual result is collected", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the offline worker completion fixture")
  const fixture = await startWorkerCompletionFixture()
  let threadID = ""
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false }, memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const NativeEventSource = window.EventSource
      const observed = [] as unknown[]
      ;(window as Window & { __collectionEvents?: unknown[] }).__collectionEvents = observed
      window.EventSource = class extends NativeEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options)
          this.addEventListener("model_retry", (event) => observed.push(JSON.parse(event.data)))
        }
      }
    })
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    expect(threadID).toBeTruthy()
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the assigned inputs.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    await expect(transcript).toContainText("Collecting delegated work before completing this turn.")
    await expect(transcript).not.toContainText(prematureWorkerAnswer)
    await expect(page.getByTestId("status-badge")).toContainText("Working")
    await expect.poll(() => fixture.state().managerRequests).toBe(3)
    expect(fixture.state()).toMatchObject({ workerRequests: 1, cancelled: false })
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(1)
    expect(turns[0].status).toBe("running")
    expect((await (await request.get(`/api/threads/${threadID}`)).json()).thread.goal).toBe("")
    expect((await (await request.get("/api/schedules")).json()).schedules).toHaveLength(0)
    await expect.poll(() => page.evaluate(() => (window as Window & { __collectionEvents?: unknown[] }).__collectionEvents?.length ?? 0)).toBe(1)
    await page.screenshot({ path: info.outputPath("ordinary-yield-worker-still-running.png"), animations: "disabled" })
    fixture.allowResult()
    await expect(transcript).toContainText(collectedWorkerAnswer)
    await expect(page.getByTestId("status-badge")).toContainText("Idle")
    const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
    expect(trace.turn).toMatchObject({ id: turns[0].id, status: "done", final: collectedWorkerAnswer })
    expect(trace.events.filter((event: { kind: string }) => event.kind === "spawned")).toHaveLength(1)
    expect(trace.events.filter((event: { kind: string }) => ["cleanup", "generation_interrupted"].includes(event.kind))).toHaveLength(0)
    const receipt = trace.events.find((event: { kind: string; tool_call_id?: string }) => event.kind === "tool_result" && event.tool_call_id === "collect-original-worker")
    expect(JSON.parse(receipt.text).agents).toEqual([expect.objectContaining({ agent_id: fixture.state().workerID, generation: 1, status: "done", result: workerCompletionResult })])
    for (const event of trace.events.filter((event: { kind: string }) => ["agent_message", "delta", "done"].includes(event.kind))) expect(event.text ?? "").not.toContain(prematureWorkerAnswer)
    await page.unroute(history)
    await reloadOpenConversation(page)
    await expect(transcript).toContainText(collectedWorkerAnswer)
    await expect(transcript).not.toContainText(prematureWorkerAnswer)
    await expect(page.getByTestId("status-badge")).toContainText("Idle")
    expect(fixture.errors).toEqual([])
    expect(fixture.state()).toMatchObject({ managerRequests: 4, workerRequests: 1, cancelled: false })
    await page.screenshot({ path: info.outputPath("ordinary-collected-after-reload.png"), animations: "disabled" })
    await writeFile(info.outputPath("ordinary-worker-completion-evidence.json"), JSON.stringify({ trace, fixture: fixture.state(), errors: fixture.errors }, null, 2), { mode: 0o600 })
  } finally {
    await page.unroute(history)
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("a repeated completion waits for its worker and resumes once without human Continue", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the offline worker completion fixture")
  const fixture = await startWorkerCompletionFixture({ repeatFinal: true })
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false }, memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    await composer(page).fill("Inspect the assigned inputs.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    const pause = transcript.getByTestId("iteration-limit")
    await expect(pause).toContainText("resume once")
    await expect(pause).not.toContainText("tool-round limit")
    await expect(transcript).not.toContainText(prematureWorkerAnswer)
    expect(fixture.state()).toMatchObject({ managerRequests: 3, workerRequests: 1, cancelled: false })
    await reloadOpenConversation(page)
    await expect(pause).toContainText("resume once")
    await expect(pause.getByRole("button", { name: "Stop waiting for delegated results" })).toBeEnabled()
    await page.screenshot({ path: info.outputPath("worker-collection-awaiting-completion.png"), animations: "disabled" })
    fixture.allowResult()
    await expect(transcript).toContainText(collectedWorkerAnswer)
    await expect(pause).toContainText("Continuing to collect delegated results")
    await expect(pause.getByRole("button")).toHaveCount(0)
    await expect(page.getByTestId("status-badge")).toContainText("Idle")
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(1)
    const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
    expect(trace.events.filter((event: { kind: string }) => event.kind === "workers_collection_resumed")).toHaveLength(1)
    expect(trace.events.filter((event: { kind: string }) => event.kind === "max_iterations_continued")).toHaveLength(0)
    expect(trace.events.filter((event: { kind: string }) => event.kind === "model_retry")).toHaveLength(1)
    expect(fixture.state()).toMatchObject({ managerRequests: 5, workerRequests: 1, cancelled: false })
    expect(fixture.errors).toEqual([])
    await reloadOpenConversation(page)
    await expect(transcript).toContainText(collectedWorkerAnswer)
    await expandTurnProcess(transcript.getByTestId("turn-process"))
    await expect(pause).toContainText("Continuing to collect delegated results")
    await expect(pause.getByRole("button")).toHaveCount(0)
    await writeFile(info.outputPath("bounded-worker-completion-evidence.json"), JSON.stringify({ trace, fixture: fixture.state() }, null, 2), { mode: 0o600 })
  } finally {
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

test("declining a collection wait stops the original worker without a completion wake", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the offline worker completion fixture")
  const fixture = await startWorkerCompletionFixture({ repeatFinal: true })
  let threadID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false }, memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    await composer(page).fill("Inspect the assigned inputs.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    await transcript.getByRole("button", { name: "Stop waiting for delegated results", exact: true }).click()
    await expect(page.getByTestId("status-badge")).toContainText("Idle")
    await expect(transcript).toContainText("Stopped before collecting delegated results.")
    await expect(transcript).not.toContainText("stopped after")
    await expect(transcript).not.toContainText(prematureWorkerAnswer)
    await expect.poll(() => fixture.state().cancelled).toBe(true)
    const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
    expect(turns).toHaveLength(1)
    const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
    expect(trace.turn.status).toBe("cancelled")
    expect(trace.events.filter((event: { kind: string }) => event.kind === "workers_collection_resumed")).toHaveLength(0)
    expect(trace.events.filter((event: { kind: string }) => event.kind === "workers_collection_declined")).toHaveLength(1)
    expect(fixture.state()).toMatchObject({ managerRequests: 3, workerRequests: 1 })
    await reloadOpenConversation(page)
    await expect(transcript).toContainText("Stopped before collecting delegated results.")
    await page.screenshot({ path: info.outputPath("worker-collection-declined.png"), animations: "disabled" })
    await writeFile(info.outputPath("declined-worker-collection-evidence.json"), JSON.stringify({ trace, fixture: fixture.state() }, null, 2), { mode: 0o600 })
  } finally {
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})

for (const delivery of ["Reload", "cold paginated history"] as const) {
  test(`a declined worker collection stays readable after ${delivery}`, async ({ page, request, browser }, info) => {
    test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the real HTTP worker completion fixture")
    const fixture = await startWorkerCompletionFixture({ repeatFinal: true })
    let threadID = ""
    let cold: Awaited<ReturnType<typeof browser.newContext>> | undefined
    try {
      const { settings } = await (await request.get("/api/settings")).json()
      expect((await request.put("/api/settings", { data: {
        models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
        swarm: { ...settings.swarm, auto_title: false }, memory: { ...settings.memory, auto_review: false },
        ui: { ...settings.ui, locale: "en", transcript_mode: "user" },
      } })).ok()).toBe(true)
      await page.addInitScript(() => {
        const NativeEventSource = window.EventSource
        const declined: unknown[] = []
        ;(window as Window & { __collectionDeclines?: unknown[] }).__collectionDeclines = declined
        window.EventSource = class extends NativeEventSource {
          constructor(url: string | URL, options?: EventSourceInit) {
            super(url, options)
            this.addEventListener("workers_collection_declined", (event) => declined.push(JSON.parse(event.data)))
          }
        }
      })
      await freshConversation(page)
      threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
      expect(threadID).toBeTruthy()
      await composer(page).fill("Inspect the assigned inputs.")
      await composer(page).press("Enter")
      await expect(page.getByTestId("transcript").getByTestId("iteration-limit")).toContainText("resume once")
      await page.getByRole("button", { name: "Stop waiting for delegated results", exact: true }).click()
      await expectStoppedCollection(page)
      await expect.poll(() => fixture.state().cancelled).toBe(true)
      await expect.poll(() => page.evaluate(() => (window as Window & { __collectionDeclines?: unknown[] }).__collectionDeclines?.length ?? 0)).toBe(1)
      const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
      expect(turns).toHaveLength(1)
      await expect.poll(async () => {
        const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
        return trace.events.some((event: CompletionEvent) => event.kind === "finished" && event.agent_id === fixture.state().workerID && Boolean(event.err))
      }).toBe(true)
      const trace = await (await request.get(`/api/trace/${turns[0].id}`)).json()
      expect(trace.turn).toMatchObject({ id: turns[0].id, status: "cancelled", final: "", error: "stopped before collecting worker results" })
      const events = trace.events as CompletionEvent[]
      const spawn = events.find((event) => event.kind === "tool_result" && event.tool_call_id === "spawn-original-worker")!
      const identity = JSON.parse(spawn.text)
      expect(identity).toEqual({ agent_id: fixture.state().workerID, generation: 1 })
      const declined = events.filter((event) => event.kind === "workers_collection_declined")
      expect(declined).toHaveLength(1)
      const receipt = JSON.parse(declined[0].text)
      expect(receipt).toMatchObject({ worker_ids: [identity.agent_id], workers: [{ agent_id: identity.agent_id, generation: 1, running: true }] })
      expect(receipt.wait_id).toBeTruthy()
      expect(events.filter((event) => event.kind === "workers_collection_resumed" || event.kind === "max_iterations_continued")).toHaveLength(0)
      expect(events.filter((event) => event.kind === "spawned")).toHaveLength(1)
      expect(events.filter((event) => event.kind === "model_retry")).toHaveLength(1)
      const liveText = await page.getByTestId("transcript").innerText()
      expect(liveText).not.toContain('"wait_id"')
      expect(liveText).not.toContain('"worker_ids"')

      const pages: { before: number; events: CompletionEvent[]; has_more: boolean }[] = []
      let viewed = page
      if (delivery === "Reload") {
        await reloadOpenConversation(page)
      } else {
        // Put a later visible exchange in the private fixture database so the
        // conversation opens after the real Stop receipt's message boundary.
        const db = join(process.env.ZWAI_E2E_DATA_DIR ?? ".e2e-data", "zwai.db")
        execFileSync("python3", ["-c", `
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute("BEGIN IMMEDIATE")
    thread_id = sys.argv[2]
    seq, = db.execute("SELECT MAX(seq) FROM events WHERE thread_id = ?", (thread_id,)).fetchone()
    db.executemany("""
        INSERT INTO events (thread_id, seq, turn_id, agent_id, kind, text, created_at)
        VALUES (?, ?, 'later-history-fixture', 'manager', ?, ?, CURRENT_TIMESTAMP)
    """, [(thread_id, seq + 1, 'user_message', 'Later transcript prompt'),
          (thread_id, seq + 2, 'agent_message', sys.argv[3])])
`, db, threadID, ["Later transcript answer", ...Array.from({ length: 32 }, (_, i) => `Paragraph ${i + 1}.`)].join("\n\n")])
        cold = await browser.newContext({ baseURL: new URL(page.url()).origin, locale: "en-US", viewport: { width: 1440, height: 900 } })
        viewed = await cold.newPage()
        await viewed.route(new RegExp(`/api/threads/${threadID}/log(?:\\?|$)`), async (route) => {
          const url = new URL(route.request().url())
          const before = Number(url.searchParams.get("before") ?? 0)
          const response = await route.fetch()
          const body = await response.json()
          pages.push({ before, events: body.events, has_more: body.has_more })
          await route.fulfill({ response, json: body })
        })
        await viewed.goto("/")
        await viewed.getByTestId("dest-chats").click()
        await viewed.locator(`[data-testid="thread-row"][data-id="${threadID}"]`).getByTestId("row-label").click()
        await expect(viewed.getByText("Later transcript answer", { exact: true })).toBeAttached()
        expect(pages[0]).toMatchObject({ before: 0, has_more: true })
        expect(pages[0].events.some((event) => event.seq === declined[0].seq)).toBe(false)
        await readEarlierTranscript(viewed, viewed.getByText("Stopped before collecting delegated results.", { exact: true }))
        await expect.poll(() => pages.some((entry) => entry.before > 0 && entry.events.some((event) => event.seq === declined[0].seq))).toBe(true)
      }
      await expectStoppedCollection(viewed)
      const screenshot = info.outputPath(`worker-stop-${delivery === "Reload" ? "reload" : "paged"}.png`)
      await writeFile(screenshot, new Uint8Array(), { mode: 0o600, flag: "wx" })
      await viewed.screenshot({ path: screenshot, animations: "disabled" })
      const replayText = await viewed.getByTestId("transcript").innerText()
      const after = await (await request.get(`/api/trace/${turns[0].id}`)).json()
      expect(after.turn).toMatchObject(trace.turn)
      expect(after.events.filter((event: CompletionEvent) => event.kind === "workers_collection_declined")).toEqual(declined)
      expect(fixture.state()).toMatchObject({ managerRequests: 3, workerRequests: 1, workerID: identity.agent_id, cancelled: true })
      expect(fixture.errors).toEqual([])
      await writeFile(info.outputPath("worker-stop-replay-evidence.json"), JSON.stringify({ delivery, threadID, identity, receipt, trace, after, liveText, replayText, pages, fixture: fixture.state(), errors: fixture.errors }, null, 2), { mode: 0o600 })
      // The internal receipt remains durable Trace evidence, while every
      // public arrival path must retain the same human Stop explanation.
      await expect(viewed.getByTestId("transcript")).not.toContainText('"wait_id"')
      await expect(viewed.getByTestId("transcript")).not.toContainText('"worker_ids"')
    } finally {
      await cold?.close()
      if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
      await fixture.close()
    }
  })
}

test("ordinary worker progress clears a successful answer retry and keeps the successor running", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_WORKER_COMPLETION !== "1", "requires the real HTTP worker completion fixture")
  const fixture = await startWorkerCompletionFixture({ progress: true })
  let threadID = ""
  const history = /\/api\/threads\/[^/]+\/log(?:\?|$)/
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "collection-fixture", providers: [{ id: "collection-fixture", label: "Offline worker completion", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false, schedule_answer_check: true, schedule_answer_model: "chat" },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await page.addInitScript(() => {
      const prototype = window.EventSource.prototype
      const add = prototype.addEventListener
      const observed: CompletionEvent[] = []
      ;(window as Window & { __progressReceipts?: CompletionEvent[] }).__progressReceipts = observed
      Object.defineProperty(prototype, "addEventListener", {
        value(this: EventSource, type: string, listener: EventListenerOrEventListenerObject, options?: AddEventListenerOptions | boolean) {
          if (type === "worker_progress") {
            Reflect.apply(add, this, [type, (event: MessageEvent<string>) => observed.push(JSON.parse(event.data)), options])
          }
          Reflect.apply(add, this, [type, listener, options])
        },
      })
    })
    await freshConversation(page)
    threadID = (await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")) ?? ""
    await page.route(history, (route) => route.fulfill({ json: { events: [], has_more: false } }))
    await composer(page).fill("Inspect the assigned inputs and keep me updated.")
    await composer(page).press("Enter")
    const transcript = page.getByTestId("transcript")
    const waiting = transcript.getByText("Waiting 5s before checking the unpublished answer again.", { exact: true })
    await expect(waiting).toBeVisible()
    for (const phase of ["live", "replayed"]) {
      await expect(transcript.getByText(workerProgressAnswer, { exact: true })).toHaveCount(1)
      await expect(waiting).toHaveCount(0)
      await expect(transcript.getByTestId("iteration-limit")).toHaveCount(0)
      await expect(page.getByTestId("status-badge")).toContainText("Working")
      expect(fixture.state()).toMatchObject({ managerRequests: 4, workerRequests: 2, cancelled: false })
      if (phase === "live") {
        const progressReceipts = () => page.evaluate(() => (window as Window & { __progressReceipts?: CompletionEvent[] }).__progressReceipts ?? [])
        await expect.poll(async () => (await progressReceipts()).length).toBe(1)
        const receipts = await progressReceipts()
        expect(receipts?.[0]).toMatchObject({ thread_id: threadID, kind: "worker_progress" })
        expect(JSON.parse(receipts?.[0].text ?? "[]")).toEqual([expect.objectContaining({ agent_id: fixture.state().workerID, generation: 2, running: true })])
        await page.unroute(history)
        await reloadOpenConversation(page)
      }
    }
    expect((await request.post(`/api/threads/${threadID}/interrupt`)).ok()).toBe(true)
    await expect.poll(() => fixture.state().cancelled).toBe(true)
    expect(fixture.errors).toEqual([])
  } finally {
    await page.unroute(history)
    if (threadID) await request.post(`/api/threads/${threadID}/interrupt`, { timeout: 5000 }).catch(() => undefined)
    await fixture.close()
  }
})
