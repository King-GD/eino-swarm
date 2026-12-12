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
  await expect(row).toHaveAttribute("aria-expanded", "false")
  await expect(page.getByTestId("thought-toggle")).toHaveCount(0)
  await row.click()
  await expect(row).toHaveAttribute("aria-expanded", "true")
  await expect(page.getByTestId("thought-toggle")).toBeVisible()
  await row.click()
  await expect(page.getByTestId("thought-toggle")).toHaveCount(0)
})

for (const reducedMotion of ["no-preference", "reduce"] as const) {
  test(`a standalone delegation wait stays visible with motion set to ${reducedMotion}`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion })
    await page.route(/\/api\/threads\/[^/]+\/events\?/, async route => {
      const thread_id = new URL(route.request().url()).pathname.split("/")[3]
      const base = { thread_id, agent_id: "manager", turn_id: "wait", created_at: new Date().toISOString() }
      const events = [
        { ...base, seq: 1, kind: "user_message", text: "Compare the reports" },
        { ...base, seq: 2, kind: "agent_message", text: "Collecting the reports." },
        { ...base, seq: 3, kind: "tool_call", tool_call_id: "collect", text: 'wait_agents({"agent_ids":["a","b"]})' },
      ]
      await route.fulfill({ contentType: "text/event-stream", body: "retry: 600000\n\n" + events.map(event =>
        `event: ${event.kind}\ndata: ${JSON.stringify(event)}\n\n`).join("") })
    })
    await freshConversation(page)
    const wait = page.getByTestId("single-work").getByRole("button", { name: /Collecting sub-agent results/ })
    await expect(wait).toBeVisible()
    await expect(wait.getByTestId("marquee")).toHaveAttribute("data-marquee", reducedMotion === "reduce" ? "off" : /^(on|shimmer)$/)
    await expect(wait.locator(".wb-wait-glyph")).toHaveCSS("animation-name", reducedMotion === "reduce" ? "none" : "spin")
    await wait.press("Enter")
    await expect(wait).toHaveAttribute("aria-expanded", "true")
    await expect(page.getByTestId("heartbeat")).toHaveCount(0)
  })
}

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
  await expect(page.getByTestId("single-work").getByTestId("marquee")).toHaveAttribute("data-marquee", "off")
})

type ActivityEvent = {
  kind: string; seq: number; text: string; tool_call_id?: string; err?: string; agent_id?: string; role?: string
}

async function replayActivity(page: Page) {
  await page.addInitScript(() => {
    const Original = window.EventSource
    window.EventSource = class extends Original {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init)
        const match = String(url).match(/\/api\/threads\/([^/]+)\/events\?/)
        if (!match) return
        const start = Date.now() - 34_000
        window.addEventListener("activity-batch", event => {
          if (this.readyState !== Original.OPEN) return
          for (const row of (event as CustomEvent<ActivityEvent[]>).detail) {
            const data = JSON.stringify({
              agent_id: "manager", ...row, thread_id: match[1], turn_id: "report",
              created_at: new Date(start + row.seq * 1000).toISOString(),
            })
            this.dispatchEvent(new MessageEvent(row.kind, { data }))
          }
        })
        this.addEventListener("open", () => { document.documentElement.dataset.activityReady = "true" })
      }
    }
  })
  return (...events: ActivityEvent[]) => page.evaluate(detail => {
    window.dispatchEvent(new CustomEvent("activity-batch", { detail }))
  }, events)
}

test("keeps the inspected tools open when the manager reads an earlier steer", async ({ page }) => {
  const emit = await replayActivity(page)
  await freshConversation(page)
  await expect(page.locator("html")).toHaveAttribute("data-activity-ready", "true")
  await emit(
    { seq: 1, kind: "user_message", text: "Review records" },
    { seq: 2, kind: "steer", role: "human", text: "Include adjustments" },
    { seq: 3, kind: "tool_call", tool_call_id: "first", text: 'read({"file_path":"summary.csv"})' },
    { seq: 4, kind: "tool_call", tool_call_id: "second", text: 'read({"file_path":"changes.csv"})' },
  )
  const transcript = page.getByTestId("transcript")
  const group = transcript.getByTestId("work-fold")
  await expect(transcript.getByTestId("queued-steers")).toContainText("Include adjustments")
  await group.press("Space")
  await expect(group).toHaveAttribute("aria-expanded", "true")
  await emit(
    { seq: 5, kind: "tool_result", tool_call_id: "first", text: "Ready" },
    { seq: 6, kind: "tool_result", tool_call_id: "second", text: "Ready" },
    { seq: 7, kind: "steer_consumed", text: "2" },
  )
  await expect(transcript.getByTestId("steer")).toContainText("Include adjustments")
  await expect(transcript.getByTestId("queued-steers")).toHaveCount(0)
  await expect(group).toBeFocused()
  await expect(group).toHaveAttribute("aria-expanded", "true")
  await expect(transcript.getByRole("button", { name: /summary\.csv/ })).toBeVisible()
  await page.keyboard.press("Space")
  await expect(group).toHaveAttribute("aria-expanded", "false")
})

test("keeps the keyboard disclosure open through the first worker and its spawn receipt", async ({ page }) => {
  const emit = await replayActivity(page)
  await freshConversation(page)
  await expect(page.locator("html")).toHaveAttribute("data-activity-ready", "true")
  await emit(
    { seq: 1, kind: "user_message", text: "Review records" },
    { seq: 2, kind: "tool_call_delta", tool_call_id: "new", text: "spawn_agent(64)" },
  )
  const transcript = page.getByTestId("transcript")
  const group = transcript.getByTestId("work-fold")
  await group.press("Space")
  await expect(group).toHaveAttribute("aria-expanded", "true")
  await emit(
    { seq: 3, kind: "tool_call", tool_call_id: "new", text: "spawn_agent({})" },
    { seq: 4, kind: "spawned", agent_id: "worker_1", role: "Reviewer", text: "Check totals" },
  )
  const worker = transcript.getByRole("button", { name: /Reviewer/ })
  await expect(worker).toBeVisible()
  await expect(group).toBeFocused()
  await emit(
    { seq: 5, kind: "tool_result", tool_call_id: "new", text: "started" },
    { seq: 6, kind: "tool_call", tool_call_id: "read", text: 'read({"file_path":"changes.csv"})' },
  )
  await expect(group).toContainText("changes.csv")
  await expect(worker).toBeVisible()
  await expect(group).toBeFocused()
  await page.keyboard.press("Space")
  await expect(group).toHaveAttribute("aria-expanded", "false")
  await expect(worker).toBeHidden()
})

for (const palette of ["zwai", "fofa"]) {
  test(`keeps commentary in place until the final answer in ${palette}`, async ({ page }, info) => {
    await page.setViewportSize({ width: 1100, height: 780 })
    await page.route("**/api/meta", async route => {
      const response = await route.fetch()
      const meta = await response.json()
      await route.fulfill({ response, json: {
        ...meta, ui: { ...meta.ui, locale: "zh", palette, transcript_mode: "user" },
        swarm: { ...meta.swarm, composer_predictions: false },
        speech_by_source: {},
        speech: { ...meta.speech, output: { ...meta.speech?.output, enabled: true, ready: true } },
      } })
    })
    const emit = await replayActivity(page)
    const capture = (name: string) => page.screenshot({ path: info.outputPath(`${palette}-${name}.png`), animations: "disabled" })
    await page.goto("/")
    await expect(page.locator("html")).toHaveAttribute("data-palette", palette)
    await expect(page.locator("#welcome-title")).toBeVisible()
    await capture("home")
    await page.getByRole("button", { name: "新对话", exact: true }).click()
    await expect(page.locator("html")).toHaveAttribute("data-activity-ready", "true")
    await expect(page.getByTestId("composer-input")).toBeEnabled()
    const progress = "两份清单已读完。我会再核对交付日期和负责人。"
    const answer = "两份清单中有 **2 处变更**。\n\n| 项目 | 原计划 | 最新计划 |\n|---|---|---|\n| 交付日期 | 6 月 12 日 | 6 月 15 日 |\n| 负责人 | 设计组 | 研发组 |"
    await emit(
      { seq: 1, kind: "user_message", text: "对比两份项目清单，整理这次调整的内容。" },
      { seq: 2, kind: "reasoning", text: "internal draft" },
      { seq: 3, kind: "tool_call", tool_call_id: "old", text: 'read({"file_path":"原计划.md"})' },
      { seq: 4, kind: "tool_result", tool_call_id: "old", text: "原计划" },
      { seq: 5, kind: "tool_call", tool_call_id: "new", text: 'read({"file_path":"最新计划.md"})' },
      { seq: 6, kind: "tool_result", tool_call_id: "new", text: "最新计划" },
      { seq: 7, kind: "agent_message", text: progress },
      { seq: 8, kind: "reasoning", text: "internal draft" },
      { seq: 9, kind: "tool_call", tool_call_id: "extra", text: 'read({"file_path":"补充说明.md"})' },
    )
    const transcript = page.getByTestId("transcript")
    const groups = transcript.getByTestId("work-fold")
    const note = transcript.getByText(progress)
    const process = transcript.getByTestId("turn-process")
    await expect(groups).toHaveCount(2)
    await expect(groups.last()).toContainText("补充说明.md")
    await expect(transcript).not.toContainText("internal draft")
    await expect(page.getByTestId("composer-input")).toBeInViewport()
    await capture("live")
    const top = (await note.boundingBox())!.y
    const commentary = transcript.getByTestId("assistant-message").filter({ hasText: progress })
    await commentary.hover()
    const actions = commentary.getByTestId("message-meta")
    await expect(actions).toHaveCSS("opacity", "1")
    await expect(actions.getByRole("button", { name: "复制", exact: true })).toBeEnabled()
    await expect(actions.getByRole("button", { name: "朗读", exact: true })).toBeEnabled()
    await expect(commentary.getByTestId("assistant-message-time")).toHaveCount(0)
    const actionBox = (await actions.boundingBox())!
    const noteBox = (await note.boundingBox())!
    expect(actionBox.y).toBeLessThan(noteBox.y + noteBox.height)
    expect(actionBox.x).toBeGreaterThanOrEqual(noteBox.x + noteBox.width)
    await capture("actions")
    await page.getByTestId("composer-input").hover()
    await emit(
      { seq: 10, kind: "tool_result", tool_call_id: "extra", text: "缺少补充说明", err: "missing" },
      { seq: 11, kind: "tool_call", tool_call_id: "check", text: 'read({"file_path":"变更记录.md"})' },
    )
    await expect(groups.last()).toHaveAttribute("aria-invalid", "true")
    await expect(groups.last().getByTestId("swap-line")).toContainText("变更记录.md")
    await expect(transcript.getByTestId("swap-line")).toHaveCount(1)
    expect(Math.abs((await note.boundingBox())!.y - top)).toBeLessThan(2)
    await emit({ seq: 12, kind: "tool_result", tool_call_id: "check", text: "已核对" })
    await expect(groups.last()).toContainText("已返回")
    await emit({ seq: 0, kind: "delta", text: answer })
    await expect(transcript.getByRole("table")).toBeVisible()
    await expect(note).toBeVisible()
    await expect(process).toHaveCount(0)
    await emit({ seq: 13, kind: "agent_message", text: answer }, { seq: 34, kind: "done", text: answer })
    await expect(process).toHaveAttribute("aria-expanded", "false")
    await expect(groups).toHaveCount(0)
    await expect(transcript.getByTestId("assistant-message")).toHaveCount(1)
    await expect(transcript.getByRole("table")).toBeVisible()
    await capture("done")
    await process.press("Enter")
    await expect(note).toBeVisible()
    await expect(groups).toHaveCount(2)
    await expect(groups.last()).toHaveAttribute("aria-invalid", "true")
    await groups.last().press("Space")
    await expect(transcript.getByRole("button", { name: /补充说明.md/ })).toHaveAttribute("aria-invalid", "true")
    await capture("details")
    await process.click()
    await expect(note).toHaveCount(0)
    const sidebar = page.locator("[data-sidebar-toggle]")
    await sidebar.click()
    await expect(sidebar).toHaveAttribute("aria-expanded", "false")
    await expect(transcript.getByRole("table")).toBeInViewport()
    await capture("rail")
  })
}
