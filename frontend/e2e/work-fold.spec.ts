import { expect, test, type Page } from "@playwright/test"

/** User-view folding lives here so conversation.spec.ts stays under 1000. */
async function freshConversation(page: Page) {
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "New conversation", exact: true }).click()
  await expect(page.getByTestId("composer-input")).toBeVisible()
}

test("opens adjacent thinking and tools from one completed process row", async ({ page }) => {
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const base = { thread_id: new URL(route.request().url()).pathname.split("/")[3], turn_id: "mixed-work", agent_id: "manager", created_at: new Date().toISOString() }
    body.events = [
      { ...base, seq: 1, kind: "reasoning", text: "Mixed thought content" },
      { ...base, seq: 2, kind: "tool_call", text: 'exec({"command":"printf mixed"})', tool_call_id: "mixed-call" },
      { ...base, seq: 3, kind: "tool_result", text: '{"stdout":"Mixed tool content","exit_code":0}', tool_call_id: "mixed-call" },
      { ...base, seq: 4, kind: "agent_message", text: "Mixed answer" },
      { ...base, seq: 5, kind: "done", text: "Mixed answer" },
    ]
    await route.fulfill({ response, json: body })
  })
  await freshConversation(page)
  const fold = page.getByTestId("turn-process")
  await expect(fold).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("thought-scroll")).toBeHidden()
  await fold.click()
  await expect(page.getByTestId("work-fold")).toHaveCount(0)
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await page.getByTestId("thought-toggle").click()
  await expect(page.getByTestId("thought-scroll")).toBeVisible()
  await fold.click()
  await expect(page.getByTestId("thought-scroll")).toBeHidden()
  await expect(fold).toHaveAttribute("aria-expanded", "false")
})

for (const kind of ["reasoning", "tool"] as const) {
  test(`opens a single ${kind} without an outer group`, async ({ page }) => {
    // Replay fixtures exercise the same reducer and controls as stored history.
    await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
      const response = await route.fetch()
      const body = await response.json()
      const thread_id = new URL(route.request().url()).pathname.split("/")[3]
      const base = { thread_id, turn_id: "single-work", agent_id: "manager", created_at: new Date().toISOString() }
      body.events = kind === "reasoning"
        ? [{ ...base, seq: 1, kind, text: "Replay thought content" }]
        : [
            { ...base, seq: 1, kind: "tool_call", text: 'exec({"command":"printf replay"})', tool_call_id: "single-call" },
            { ...base, seq: 2, kind: "tool_result", text: '{"stdout":"Replay tool content","exit_code":0}', tool_call_id: "single-call" },
          ]
      body.events.push(
        { ...base, seq: 3, kind: "agent_message", text: "Replay answer" },
        { ...base, seq: 4, kind: "done", text: "Replay answer" },
      )
      await route.fulfill({ response, json: body })
    })
    await freshConversation(page)
    const transcript = page.getByTestId("transcript")
    await expect(transcript.getByText("Replay answer")).toBeVisible()
    await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
    await transcript.getByTestId("turn-process").click()
    const toggle = kind === "reasoning"
      ? transcript.getByTestId("thought-toggle")
      : transcript.getByRole("button", { name: /exec.*printf replay/ })
    const content = transcript.getByText(kind === "reasoning" ? "Replay thought content" : "Replay tool content", { exact: true })
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    await expect(content).toBeHidden()
    await toggle.click()
    await expect(content).toBeVisible()
    await page.screenshot({ path: `test-results/single-${kind}.png` })
    await toggle.click()
    await expect(content).toBeHidden()
  })
}

test("opening completed work loads historical rows directly and lets the reader inspect a tool", async ({ page }) => {
  let detailRequests = 0
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
    const url = new URL(route.request().url())
    const base = { thread_id: url.pathname.split("/")[3], turn_id: "archived", agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
    if (url.searchParams.has("work_from")) {
      detailRequests++
      return route.fulfill({ json: { events: [
        { ...base, seq: 2, kind: "reasoning", text: "Stored thought" },
        { ...base, seq: 3, kind: "tool_call", text: 'exec({"command":"printf archived"})', tool_call_id: "archived-call" },
        { ...base, seq: 4, kind: "tool_result", text: '{"stdout":"Stored output","exit_code":0}', tool_call_id: "archived-call" },
      ], has_more: false, seq: 4 } })
    }
    await route.fulfill({ json: { events: [
      { ...base, seq: 1, kind: "user_message", text: "Review stored work" },
      { ...base, seq: 5, kind: "agent_message", text: "Review complete" },
      { ...base, seq: 6, kind: "done", text: "Review complete", created_at: "2026-01-01T00:01:22Z" },
    ], history_work: [{ ...base, from: 2, through: 4, agent_ids: ["manager"], thinking: true, tools: 1 }], has_more: false, seq: 6 } })
  })
  await freshConversation(page)
  const process = page.getByRole("button", { name: "Took 1m 22s" })
  await expect(process).toHaveAttribute("aria-expanded", "false")
  expect(detailRequests).toBe(0)
  await process.click()
  const tool = page.getByRole("button", { name: /exec.*printf archived/ })
  await expect(tool).toBeVisible()
  expect(detailRequests).toBe(1)
  await expect(page.getByTestId("work-fold")).toHaveCount(0)
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await tool.click()
  await expect(page.getByText("Stored output", { exact: true })).toBeVisible()
  await process.click()
  await expect(tool).toHaveCount(0)
  await expect(page.getByText("Review complete", { exact: true })).toBeVisible()
})

test("keeps the current activity, elapsed time and disclosure on one visible line", async ({ page }) => {
  await page.route(/\/api\/threads\/[^/]+\/events\?/, async route => {
    const threadId = new URL(route.request().url()).pathname.split("/")[3]
    const base = { thread_id: threadId, agent_id: "manager", turn_id: "live-turn", created_at: new Date().toISOString() }
    const events = [
      { ...base, seq: 1, kind: "user_message", text: "Check progress" },
      { ...base, seq: 2, kind: "reasoning", text: "Review the file" },
      { ...base, seq: 3, kind: "tool_call", tool_call_id: "lookup", text: 'read({"file_path":"overview.txt"})' },
      { ...base, seq: 0, kind: "progress", text: JSON.stringify({ elapsed_ms: 9000, agents: [] }) },
    ]
    await route.fulfill({ contentType: "text/event-stream", body: "retry: 600000\n\n" + events.map(ev =>
      `event: ${ev.kind}\ndata: ${JSON.stringify(ev)}\n\n`).join("") })
  })
  await freshConversation(page)
  const row = page.getByTestId("work-fold")
  const activity = row.getByTestId("swap-line")
  const clock = row.getByTestId("live-elapsed")
  for (const width of [1280, 760]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(activity).toContainText("overview.txt")
    await expect(clock).toHaveText(/Working for \d+s/)
    await expect(row.locator(".animate-spin")).toHaveCount(1)
    await expect(page.getByTestId("heartbeat")).toHaveCount(0)
    const a = (await activity.boundingBox())!
    const c = (await clock.boundingBox())!
    expect(a.width).toBeGreaterThan(40)
    expect(c.width).toBeGreaterThan(40)
    expect(Math.abs(a.y + a.height / 2 - c.y - c.height / 2)).toBeLessThan(2)
  }
  await expect(row).toHaveAttribute("aria-expanded", "true")
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await row.click()
  await expect(page.getByTestId("thought-toggle")).toHaveCount(0)
})
