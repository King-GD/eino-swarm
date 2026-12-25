import { expect, test } from "@playwright/test"
import { expandTurnProcess, freshConversation, reloadOpenConversation } from "./session"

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
  await page.emulateMedia({ reducedMotion: "no-preference" })
  const heights = await fold.evaluate(async (button: HTMLButtonElement) => {
    const frame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
    async function sample() {
      button.click()
      await frame()
      const rows = document.querySelector<HTMLElement>('[data-slot="process-rows"]')!
      const transition = rows.getAnimations().find(a => (a.effect as KeyframeEffect).getKeyframes().some(key => key.gridTemplateRows))
      if (!transition) throw new Error("Missing process height animation")
      transition.pause()
      const timing = transition.effect!.getTiming()
      transition.currentTime = (timing.delay ?? 0) + Number(timing.duration) / 2
      return rows.getBoundingClientRect().height
    }
    const opening = await sample()
    const rows = document.querySelector<HTMLElement>('[data-slot="process-rows"]')!
    for (const a of rows.getAnimations()) a.finish()
    await frame()
    const full = rows.getBoundingClientRect().height
    const closing = await sample()
    // Reopen before exit finishes: the pending exit must not remove live rows.
    button.click()
    await frame()
    return { opening, closing, full }
  })
  for (const middle of [heights.opening, heights.closing]) {
    expect(middle).toBeGreaterThan(0)
    expect(middle).toBeLessThan(heights.full)
  }
  await expect(page.getByTestId("work-fold")).toHaveCount(0)
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await page.getByTestId("thought-toggle").click()
  await expect(page.getByTestId("thought-scroll")).toBeVisible()
  await fold.click()
  await expect(page.getByTestId("thought-scroll")).toBeHidden()
  await expect(fold).toHaveAttribute("aria-expanded", "false")
  await page.emulateMedia({ reducedMotion: "reduce" })
  await fold.click()
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  expect(await page.locator('[data-slot="process-rows"]').evaluate(el => el.getAnimations().length)).toBe(0)
  await fold.click()
  await expect(page.locator('[data-slot="process-rows"]')).toHaveCount(0)
})

test("Find bypasses hidden image bookkeeping and exposes the next visible match", async ({ page }, info) => {
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const base = { thread_id: new URL(route.request().url()).pathname.split("/")[3], turn_id: "visible-work", agent_id: "manager", created_at: new Date().toISOString() }
    body.events = [
      { ...base, seq: 1, kind: "tool_call", text: 'generate_image({"prompt":"shared-marker"})', tool_call_id: "first" },
      { ...base, seq: 2, kind: "tool_result", text: '{"ok":true}', tool_call_id: "first" },
      { ...base, seq: 3, kind: "reasoning", text: "visible shared-marker" },
      { ...base, seq: 4, kind: "tool_call", text: 'generate_image({"prompt":"another"})', tool_call_id: "second" },
      { ...base, seq: 5, kind: "tool_result", text: '{ "ok": false, "code": "image_generation_failed" }', tool_call_id: "second" },
      { ...base, seq: 6, kind: "agent_message", text: "Replay finished" },
      { ...base, seq: 7, kind: "done", text: "Replay finished" },
    ]
    await route.fulfill({ response, json: body })
  })
  await freshConversation(page)
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("Replay finished")).toBeVisible()
  await page.keyboard.press("ControlOrMeta+f")
  const find = page.getByLabel("Find in conversation")
  await find.fill("shared-marker")
  await expect(transcript.getByTestId("thought-scroll")).toContainText("visible shared-marker")
  await expect(page.getByTestId("conversation-find-count")).toHaveText("1 / 1 results")
  const failed = transcript.getByRole("button", { name: /generate_image/ })
  await expect(failed).toHaveAttribute("aria-invalid", "true")
  await find.fill("image_generation_failed")
  await expect(failed).toHaveAttribute("aria-expanded", "true")
  const output = transcript.getByTestId("tool-output")
  await expect(output).toContainText("image_generation_failed")
  await expect(transcript.locator('[data-slot="process-rows"]')).toHaveCSS("opacity", "1")
  await expect(output).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath("failed-image-find.png") })
  await find.press("Escape")
  await expect(transcript.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
})

for (const kind of ["reasoning", "tool"] as const) {
  test(`opens a single ${kind} without an outer group`, async ({ page }, info) => {
    // Replay fixtures exercise the same reducer and controls as stored history.
    await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
      const response = await route.fetch()
      const body = await response.json()
      const thread_id = new URL(route.request().url()).pathname.split("/")[3]
      const base = { thread_id, turn_id: "single-work", agent_id: "manager", created_at: new Date().toISOString() }
      body.events = kind === "reasoning"
        ? [{ ...base, seq: 1, kind, text: "Replay thought content" }]
        : [
            { ...base, seq: 1, kind: "tool_call", text: 'web_fetch({"url":"https://fixture.invalid/replay"})', tool_call_id: "single-call" },
            { ...base, seq: 2, kind: "tool_result", text: "Replay tool content", tool_call_id: "single-call" },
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
    const process = transcript.getByTestId("turn-process")
    const toggle = kind === "reasoning"
      ? transcript.getByTestId("thought-toggle")
      : transcript.getByRole("button", { name: /web_fetch/ })
    const content = transcript.getByText(kind === "reasoning" ? "Replay thought content" : "Replay tool content", { exact: true })
    if (kind === "tool") {
      await expect(process).toHaveAttribute("aria-expanded", "false")
      await page.keyboard.press("ControlOrMeta+f")
      const find = page.getByLabel("Find in conversation")
      await find.fill("web_fetch")
      await expect(page.getByTestId("conversation-find-count")).toHaveText("1 / 1 results")
      await expect(toggle).toBeVisible()
      await expect(content).toBeHidden()
      await find.press("Escape")
      await expect(process).toHaveAttribute("aria-expanded", "false")
    }
    await process.click()
    await expect(toggle).toHaveAttribute("aria-expanded", "false")
    await expect(content).toBeHidden()
    await toggle.click()
    await expect(content).toBeVisible()
    await page.screenshot({ path: info.outputPath(`single-${kind}.png`) })
    await toggle.click()
    await expect(content).toBeHidden()
  })
}

test("opening completed work loads historical rows directly and lets the reader inspect a tool", async ({ page }) => {
  let detailRequests = 0
  const toolCount = 60
  const lastToolSeq = 2 + 2 * toolCount
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
    const url = new URL(route.request().url())
    const base = { thread_id: url.pathname.split("/")[3], turn_id: "archived", agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
    if (url.searchParams.has("work_from")) {
      detailRequests++
      return route.fulfill({ json: { events: [
        { ...base, seq: 2, kind: "reasoning", text: "Stored thought" },
        ...Array.from({ length: toolCount }, (_, i) => [
          { ...base, seq: 3 + i * 2, kind: "tool_call", text: `exec({"command":"printf archived-${i}"})`, tool_call_id: `call-${i}` },
          { ...base, seq: 4 + i * 2, kind: "tool_result", text: '{"stdout":"Stored output","exit_code":0}', tool_call_id: `call-${i}` },
        ]).flat(),
      ], has_more: false, seq: lastToolSeq } })
    }
    await route.fulfill({ json: { events: [
      { ...base, seq: 1, kind: "user_message", text: "Review stored work" },
      { ...base, seq: lastToolSeq + 1, kind: "agent_message", text: "Review complete" },
      { ...base, seq: lastToolSeq + 2, kind: "done", text: "Review complete", created_at: "2026-01-01T00:01:22Z" },
    ], history_work: [{ ...base, from: 2, through: lastToolSeq, agent_ids: ["manager"], thinking: true, tools: toolCount }], has_more: false, seq: lastToolSeq + 2 } })
  })
  await freshConversation(page)
  const process = page.getByRole("button", { name: "Took 1m 22s" })
  await expect(process).toHaveAttribute("aria-expanded", "false")
  expect(detailRequests).toBe(0)
  const startY = (await process.boundingBox())!.y
  await process.click()
  const tool = page.getByRole("button", { name: /^exec printf archived-0\b/ })
  await expect(tool).toBeAttached()
  // Let history hydration and the transcript ResizeObserver settle before measuring.
  await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  expect(Math.abs((await process.boundingBox())!.y - startY)).toBeLessThan(2)
  await expect(page.getByTestId("thought-toggle")).toBeInViewport()
  expect(detailRequests).toBe(1)
  await expect(page.getByTestId("work-fold")).toHaveCount(0)
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await tool.click()
  await expect(page.getByText("Stored output", { exact: true })).toBeVisible()
  await page.keyboard.press("ControlOrMeta+f")
  const find = page.getByLabel("Find in conversation")
  await find.fill("Stored thought")
  await expect(page.getByTestId("conversation-find-count")).toHaveText("1 / 1 results")
  await expect(page.getByTestId("thought-scroll")).toContainText("Stored thought")
  expect(detailRequests).toBe(1)
  await find.press("Escape")
  await process.click()
  await expect(tool).toHaveCount(0)
  await expect(page.getByText("Review complete", { exact: true })).toBeVisible()
})

test("keeps hosted-tool thinking segments in run order after expand and reload", async ({ page }) => {
  // Replay the stored rows a hosted-tool turn writes. Collapse and reload
  // used to merge later thinking back into the first thought because those
  // rows share one output identity.
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    const thread_id = new URL(route.request().url()).pathname.split("/")[3]
    const base = { thread_id, turn_id: "hosted-thoughts", agent_id: "manager", message_id: "output", created_at: new Date().toISOString() }
    const cloud = (seq: number, id: string, tool_name: string, status: string) => ({
      ...base, seq, kind: "builtin_tool",
      text: JSON.stringify({ type: "aigateway.tool", request_id: "req", id, tool_name, status }),
    })
    body.events = [
      { ...base, seq: 1, kind: "user_message", text: "Look up the fixture", message_id: undefined },
      { ...base, seq: 2, kind: "reasoning", text: "Need the first lookup.", reasoning_segment: 0 },
      cloud(3, "lookup-a", "lookup_one", "started"),
      cloud(4, "lookup-a", "lookup_one", "completed"),
      { ...base, seq: 5, kind: "reasoning", text: "Need a second lookup.", reasoning_segment: 1 },
      cloud(6, "lookup-b", "lookup_two", "started"),
      cloud(7, "lookup-b", "lookup_two", "completed"),
      { ...base, seq: 8, kind: "reasoning", text: "Ready to answer.", reasoning_segment: 2 },
      { ...base, seq: 9, kind: "agent_message", text: "The fixture is available." },
      { ...base, seq: 10, kind: "done", text: "The fixture is available." },
    ]
    await route.fulfill({ response, json: body })
  })
  await freshConversation(page)
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("The fixture is available.")).toBeVisible()
  const assertOrder = async () => {
    await expandTurnProcess(transcript.getByTestId("turn-process"))
    const thoughts = transcript.getByTestId("thought-toggle")
    await expect(thoughts).toHaveCount(3)
    for (let i = 0; i < 3; i++) {
      if (await thoughts.nth(i).getAttribute("aria-expanded") === "false") await thoughts.nth(i).click()
    }
    const rows = [
      transcript.getByText("Need the first lookup.", { exact: true }),
      transcript.getByTestId("cloud-tool-notice").filter({ hasText: "lookup_one" }),
      transcript.getByText("Need a second lookup.", { exact: true }),
      transcript.getByTestId("cloud-tool-notice").filter({ hasText: "lookup_two" }),
      transcript.getByText("Ready to answer.", { exact: true }),
    ]
    let previous = -1
    for (const row of rows) {
      await expect(row).toBeVisible()
      const box = await row.boundingBox()
      expect(box).toBeTruthy()
      expect(box!.y).toBeGreaterThan(previous)
      previous = box!.y
    }
  }
  await assertOrder()
  await reloadOpenConversation(page)
  await expect(page.getByTestId("transcript").getByText("The fixture is available.")).toBeVisible()
  await assertOrder()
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

test("a completed wait shows a compact status in the transcript", async ({ page }) => {
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, async route => {
    const response = await route.fetch()
    const base = { thread_id: new URL(route.request().url()).pathname.split("/")[3], turn_id: "wait-outcome", agent_id: "manager", created_at: new Date().toISOString() }
    const call = { tool_call_id: "wait-status" }
    await route.fulfill({ response, json: { ...await response.json(), events: [
      { ...base, ...call, seq: 1, kind: "tool_call", text: 'wait_agents({"agent_ids":["a","b"]})' },
      { ...base, ...call, seq: 2, kind: "tool_result", text: '{"agents":[{"agent_id":"a","status":"done"},{"agent_id":"b","status":"running"}],"timed_out":false}' },
      { ...base, seq: 3, kind: "agent_message", text: "Wait snapshot" },
      { ...base, seq: 4, kind: "done", text: "Wait snapshot" },
    ] } })
  })
  await freshConversation(page)
  await page.getByTestId("turn-process").click()
  await expect(page.getByText("Completed", { exact: true })).toBeVisible()
})
