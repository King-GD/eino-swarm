import { expect, test } from "@playwright/test"

test("the named recovery event restores the original ask before any history refresh, then one answer survives reload", async ({ page }, info) => {
  const title = `Ask restart replay ${info.workerIndex}`
  const response = await page.request.post("/api/threads", { data: { title } })
  expect(response.ok()).toBe(true)
  const created = await response.json()
  const id = created.thread?.id ?? created.id
  expect(id).toBeTruthy()
  const args = JSON.stringify({ questions: [{ id: "path", prompt: "Choose a path", options: [{ id: "one", label: "First" }, { id: "two", label: "Second" }] }] })
  const base = { thread_id: id, turn_id: "restart-ask-turn", agent_id: "manager", tool_call_id: "ask-original", created_at: "2026-10-23T12:00:00Z" }
  const recovered = { ...base, seq: 5, kind: "ask_recovered", text: args }
  const events = [
    { ...base, seq: 1, kind: "user_message", text: "Inspect the workspace" },
    { ...base, seq: 2, kind: "tool_call", text: `ask_user(${args})` },
    { ...base, seq: 3, kind: "tool_result", text: '{"outcome":"unknown","error":"outcome_unknown"}' },
    { ...base, seq: 4, kind: "engine_restart_checkpoint", text: '{"pause":"ask","manager_history":["private seed"]}' },
  ]
  let answered = false, logReads = 0, answers = 0, streams = 0
  let release!: () => void
  const barrier = new Promise<void>((resolve) => { release = resolve })
  await page.route(`**/api/threads/${id}/log*`, async (route) => {
    logReads++
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { ...body, events, has_more: false } })
  })
  await page.route(`**/api/threads/${id}`, async (route) => {
    if (route.request().method() !== "GET") return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { ...body, status: { running: !answered, turn_id: base.turn_id, awaiting_answer: !answered && events.some((e) => e.kind === "ask_recovered") } } })
  })
  await page.route(`**/api/threads/${id}/events*`, async (route) => {
    if (++streams === 1) await barrier
    const status = { running: !answered, turn_id: base.turn_id, awaiting_answer: !answered }
    const body = `event: ready\ndata: ${JSON.stringify({ seq: answered ? 7 : 4, status })}\n\n` +
      (!answered ? `event: ask_recovered\nid: 5\ndata: ${JSON.stringify(recovered)}\n\n` : "")
    await route.fulfill({ contentType: "text/event-stream", body })
  })
  await page.route(`**/api/threads/${id}/answers`, async (route) => {
    answers++
    expect(route.request().postDataJSON()).toMatchObject({
      expected_turn_id: base.turn_id, call_id: "ask-original", answers: { path: { answers: ["First"] } },
    })
    answered = true
    events.push({ ...base, seq: 6, kind: "tool_result", text: '{"answers":{"path":{"answers":["First"]}}}' }, { ...base, seq: 7, kind: "done", text: "" })
    await route.fulfill({ json: { answered: true } })
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const card = page.getByTestId("ask-card")
  await expect(page.getByText("Inspect the workspace", { exact: true })).toBeVisible()
  await expect(card).toHaveCount(0)
  const readsBeforeLive = logReads
  events.push(recovered)
  release()
  await expect(card.getByTestId("ask-submit")).toBeVisible()
  await expect(card.getByRole("radio")).toHaveCount(3)
  expect(logReads).toBe(readsBeforeLive)
  await expect(page.getByTestId("status-badge")).toContainText("Your turn")
  await page.screenshot({ path: info.outputPath("ask-original-recovered-live.png") })
  await page.reload()
  await page.getByRole("button", { name: title, exact: true }).click()
  await expect(card.getByTestId("ask-submit")).toBeVisible()
  await card.getByRole("radio", { name: "First", exact: true }).click()
  await card.getByTestId("ask-submit").click()
  await expect.poll(() => answers).toBe(1)
  await page.reload()
  await page.getByRole("button", { name: title, exact: true }).click()
  await expect(card).toHaveCount(0)
  await page.getByTestId("turn-process").click()
  await expect(card).toContainText("Answered")
  await expect(card).toContainText("First")
  await expect(card.getByTestId("ask-submit")).toHaveCount(0)
  await expect(card.getByRole("radio")).toHaveCount(0)
  await expect(page.getByTestId("status-badge")).toContainText("Idle")
  expect(answers).toBe(1)
  await page.getByRole("tab", { name: "Trace", exact: true }).click()
  await page.getByRole("button", { name: /Full log/ }).click()
  await expect(page.getByTestId("trace-log")).toContainText("ask_recovered")
  await expect(page.getByTestId("trace-log")).toContainText("ask-original")
  await expect(page.getByTestId("trace-log")).not.toContainText("private seed")
  await page.screenshot({ path: info.outputPath("ask-original-settled-trace.png") })
})

test("a restored form can be answered even when the earlier acceptance arrives late", async ({ page }, info) => {
  const title = `Restore after answer request ${info.workerIndex}`
  const response = await page.request.post("/api/threads", { data: { title } })
  expect(response.ok()).toBe(true)
  const created = await response.json()
  const id = created.thread?.id ?? created.id
  expect(id).toBeTruthy()
  const base = { thread_id: id, turn_id: "restored-turn", agent_id: "manager", tool_call_id: "restored-ask", created_at: "2026-10-23T12:00:00Z" }
  const args = JSON.stringify({ questions: [{ id: "path", prompt: "Choose a **route**", options: [{ id: "one", label: "**First**", description: "Use `one`" }, { id: "two", label: "Second" }] }] })
  const waiting = { running: true, turn_id: base.turn_id, awaiting_answer: true }
  await page.addInitScript((threadId: string) => {
    const NativeEventSource = window.EventSource
    window.EventSource = class extends NativeEventSource {
      private readonly forward = (event: Event) => {
        for (const row of (event as CustomEvent<{ kind: string }[]>).detail) {
          this.dispatchEvent(new MessageEvent(row.kind, { data: JSON.stringify(row) }))
        }
      }
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init)
        if (new URL(url, location.href).pathname === `/api/threads/${threadId}/events`) {
          window.addEventListener("send-ask-recovery-events", this.forward)
        }
      }
      close() {
        window.removeEventListener("send-ask-recovery-events", this.forward)
        super.close()
      }
    }
  }, id)
  await page.route(`**/api/threads/${id}/log*`, (route) => route.fulfill({ json: {
    events: [
      { ...base, seq: 1, kind: "tool_call", text: `ask_user(${args})` },
      { ...base, seq: 2, kind: "ask_ready", text: args },
    ],
    has_more: false,
    seq: 2,
  } }))
  await page.route(`**/api/threads/${id}/events*`, (route) => route.fulfill({
    contentType: "text/event-stream",
    body: `retry: 600000\n\nevent: ready\ndata: ${JSON.stringify({ seq: 2, status: waiting })}\n\n`,
  }))
  let release!: () => void
  const firstResponse = new Promise<void>((resolve) => { release = resolve })
  const submitted: unknown[] = []
  await page.route(`**/api/threads/${id}/answers`, async (route) => {
    submitted.push(route.request().postDataJSON())
    if (submitted.length === 1) await firstResponse
    await route.fulfill({ status: 202, json: { answered: true } })
  })
  try {
    await page.goto("/")
    await page.getByTestId("dest-chats").click()
    await page.getByRole("button", { name: title, exact: true }).click()
    const form = page.getByTestId("pending-asks")
    const first = form.getByRole("radio", { name: "First", exact: true })
    await expect(form.locator("strong")).toHaveText(["route", "First"])
    await expect(first.locator("code")).toHaveText("one")
    await first.click()
    await form.getByTestId("ask-submit").click()
    const expected = { expected_turn_id: base.turn_id, call_id: base.tool_call_id }
    const firstAnswer = { ...expected, answers: { path: { answers: ["**First**"] } } }
    await expect.poll(() => submitted).toEqual([firstAnswer])

    await page.evaluate((rows) => window.dispatchEvent(new CustomEvent("send-ask-recovery-events", { detail: rows })), [
      { ...base, seq: 3, kind: "tool_result", text: '{"outcome":"unknown","error":"outcome_unknown"}' },
      { ...base, seq: 4, kind: "ask_recovered", text: args },
    ])
    await expect(page.getByTestId("status-badge")).toContainText("Your turn")
    await expect(first).toHaveAttribute("aria-checked", "false")
    const accepted = page.waitForResponse((reply) => new URL(reply.url()).pathname.endsWith("/answers"))
    release()
    expect((await accepted).status()).toBe(202)
    await form.getByRole("radio", { name: "Second", exact: true }).click()
    await form.getByTestId("ask-submit").click()
    await expect.poll(() => submitted).toEqual([
      firstAnswer,
      { ...expected, answers: { path: { answers: ["Second"] } } },
    ])
    await expect(form).toHaveCount(0)
  } finally {
    release()
  }
})
