import { expect, test } from "@playwright/test"
import { mkdir, writeFile } from "node:fs/promises"
import { createServer } from "node:http"
import { freshConversation, reloadOpenConversation, statusBadge } from "./session"

const thought = "Inspecting the recorded verification."
const result = "The assigned inputs passed verification."
const final = "The check is complete."
const fileContents = "Offline verification receipt"
const readCallID = "verification-read"
const reportCallID = "verification-report"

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

async function startModel(file: string) {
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
        if (JSON.parse(receipt(reportCallID)).quiet !== true) throw new Error("The empty report did not reach the manager")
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
        chunk({ content: result })
        call(readCallID, "read", { file_path: file })
      } else if (round === 2) {
        chunk({ role: "assistant" })
        call(reportCallID, "report_schedule", { findings: "" })
      } else {
        chunk({ role: "assistant", content: final })
      }
      chunk({}, round === 3 ? "stop" : "tool_calls")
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

test("a watched automatic empty report keeps the check visible during work and after reload", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT !== "1", "requires the gated schedule transcript model")
  await mkdir(info.outputDir, { recursive: true })
  const file = info.outputPath("verification.txt")
  await writeFile(file, fileContents, { mode: 0o600 })
  const model = await startModel(file)
  let scheduleID = ""
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "quiet-transcript", providers: [{ id: "quiet-transcript", label: "Offline schedule transcript",
        base_url: model.url, model: "fixture-model", api_key: "", api_mode: "chat_completions" }] },
      swarm: { ...settings.swarm, auto_title: false, composer_predictions: false, schedule_min_interval_seconds: 1 },
      memory: { ...settings.memory, auto_review: false },
      ui: { ...settings.ui, transcript_mode: "developer" },
    } })).ok()).toBe(true)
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
