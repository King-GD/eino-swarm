import { expect, test } from "@playwright/test"
import { freshConversation } from "./session"

test("jump to latest supersedes an earlier turn jump when later live blocks arrive", async ({ page }, info) => {
  await page.setViewportSize({ width: 1280, height: 520 })
  const title = `Latest view stays selected ${info.workerIndex}-${info.retry}`
  const created = await page.request.post("/api/threads", { data: { title } })
  expect(created.ok()).toBe(true)
  const { thread } = await created.json()
  const base = { thread_id: thread.id, agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
  const answer = Array.from({ length: 16 }, (_, index) => `Recorded finding ${index + 1}: the current evidence is ready for review.`).join("\n\n")
  const events = [
    { ...base, seq: 1, turn_id: "earlier-turn", kind: "user_message", text: "Review the earlier findings." },
    { ...base, seq: 2, turn_id: "earlier-turn", kind: "agent_message", message_id: "earlier-answer", text: answer },
    { ...base, seq: 3, turn_id: "earlier-turn", kind: "done", text: "Earlier review complete." },
    { ...base, seq: 4, turn_id: "latest-turn", kind: "user_message", text: "Review the current findings." },
    { ...base, seq: 5, turn_id: "latest-turn", kind: "agent_message", message_id: "latest-answer", text: answer },
  ]
  await page.route(new RegExp(`/api/threads/${thread.id}/log(?:\\?|$)`), (route) => route.fulfill({ json: { events, roster: [], has_more: false } }))

  let releaseFirst!: () => void
  let releaseSecond!: () => void
  const first = new Promise<void>((resolve) => { releaseFirst = resolve })
  const second = new Promise<void>((resolve) => { releaseSecond = resolve })
  let delivery = 0
  await page.route(new RegExp(`/api/threads/${thread.id}/events(?:\\?|$)`), async (route) => {
    const batch = ++delivery
    if (batch > 2) { await route.fulfill({ status: 204 }); return }
    await (batch === 1 ? first : second)
    const event = { ...base, turn_id: "latest-turn", seq: 5 + batch, kind: "agent_message", message_id: `live-answer-${batch}`, text: `Live finding batch ${batch} is available.` }
    await route.fulfill({ contentType: "text/event-stream", body: `id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event)}\n\n` })
  })

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const transcript = page.getByTestId("transcript")
  const answerStart = page.getByRole("button", { name: "Start of answer" })
  const ticks = page.getByTestId("turn-nav").locator("[data-turn-nav-tick]")
  await expect(ticks).toHaveCount(2)
  await expect(ticks.last()).toHaveAttribute("aria-current", "true")
  await ticks.first().click()
  await expect(ticks.first()).toHaveAttribute("aria-current", "true")

  // New content offers the explicit live-edge action. No wheel event is used:
  // that used to be the only action that cancelled a remembered turn jump.
  releaseFirst()
  await expect(transcript).toContainText("Live finding batch 1 is available.")
  const jump = page.getByTestId("jump-to-latest")
  await expect(jump).toBeVisible()
  await jump.click()
  await expect(jump).toBeHidden()
  await expect.poll(() => transcript.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThanOrEqual(24)

  // The next SSE connection releases a separate block after the click. It
  // must follow the latest view rather than re-apply the old rail selection.
  releaseSecond()
  await expect(transcript).toContainText("Live finding batch 2 is available.")
  await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await page.screenshot({ path: info.outputPath("jump-latest-after-late-block.png") })
  await expect.poll(() => transcript.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThanOrEqual(24)
  await expect(jump).toBeHidden()
  await expect(ticks.last()).toHaveAttribute("aria-current", "true")
  await expect(answerStart).toBeVisible()
  await expect(answerStart).toHaveAttribute("title", "Start of answer")
  await answerStart.hover()
  await page.waitForTimeout(250)
  await expect(page.getByRole("tooltip")).toHaveText("Start of answer")
  await page.screenshot({ path: info.outputPath("answer-start-hover.png") })
})

for (const followUp of [false, true]) {
  test(`${followUp ? "follow-up" : "first"} turn folds inline thought and follows the latest line`, async ({ page }) => {
    await page.setViewportSize({ width: 1000, height: 560 })
    const thought = Array.from({ length: 36 }, (_, i) => `Inspecting record ${i}`).join("\n")
    const summary = "Summary of results"
    const batchOne = `${summary}\n\n` + "Initial finding.\n\n".repeat(6)
    const fullReply = batchOne + "Additional finding.\n\n".repeat(34) + "Review complete."
    let releaseAnswer!: () => void
    let releaseMore!: () => void
    let releaseTail!: () => void
    const answerReady = new Promise<void>(resolve => { releaseAnswer = resolve })
    const moreReady = new Promise<void>(resolve => { releaseMore = resolve })
    const tailReady = new Promise<void>(resolve => { releaseTail = resolve })
    let batch = 0
    await page.route(/\/api\/threads\/[^/]+\/events(?:\?|$)/, async route => {
      const thread_id = new URL(route.request().url()).pathname.split("/")[3]
      const base = { thread_id, turn_id: "review", agent_id: "manager", created_at: new Date().toISOString() }
      const n = ++batch
      if (n > 4) return route.fulfill({ status: 204 })
      if (n === 2) await answerReady
      if (n === 3) await moreReady
      if (n === 4) await tailReady
      const rows = n === 1 ? [
        ...(followUp ? [
          { seq: 1, turn_id: "past", kind: "user_message", text: "Prior question" },
          { seq: 2, turn_id: "past", kind: "agent_message", message_id: "history", text: "Earlier context.\n\n".repeat(48) },
          { seq: 3, turn_id: "past", kind: "done" },
        ] : []),
        { seq: followUp ? 4 : 1, kind: "user_message", text: "Review the records" },
        { seq: 0, kind: "reasoning_delta", text: thought, message_id: "plan" },
      ] : n === 2 ? [
        { seq: followUp ? 5 : 2, kind: "reasoning", text: thought, message_id: "plan" },
        { seq: 0, kind: "delta", text: batchOne, message_id: "summary" },
      ] : n === 3 ? [
        { seq: followUp ? 6 : 3, kind: "agent_message", text: fullReply, message_id: "summary" },
        { seq: followUp ? 7 : 4, kind: "done", text: fullReply },
      ] : [
        { seq: followUp ? 8 : 5, turn_id: "next", kind: "user_message", text: "Follow up" },
        { seq: followUp ? 9 : 6, turn_id: "next", kind: "agent_message", message_id: "tail", text: "Latest follow-up reply." },
        { seq: followUp ? 10 : 7, turn_id: "next", kind: "done", text: "Latest follow-up reply." },
      ]
      await route.fulfill({ contentType: "text/event-stream", body: "retry: 80\n\n" + rows.map(row =>
        `event: ${row.kind}\ndata: ${JSON.stringify({ ...base, ...row })}\n\n`).join("") })
    })
    await freshConversation(page)
    const pane = page.getByTestId("transcript")
    const gap = () => pane.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight)
    const body = pane.getByTestId("thought-scroll")
    await expect(body).toContainText("Inspecting record 35")
    await expect(body).toHaveClass(/thought-scroll/)
    await expect(pane.getByTestId("thought-fade")).toBeVisible()
    expect(await body.evaluate(el => el.clientHeight)).toBeCloseTo(195, 0)
    expect(await body.evaluate(el => el.scrollHeight - el.clientHeight)).toBeGreaterThan(0)
    await expect(pane.getByTestId("work-fold")).toHaveCount(0)
    await expect.poll(gap).toBeLessThanOrEqual(2)

    if (followUp) {
      // Reading mode: wheel up outside the nested thought scroller while thinking streams, verify position holds.
      await pane.hover({ position: { x: 240, y: 60 } })
      await page.mouse.wheel(0, -180)
      await expect.poll(() => gap()).toBeGreaterThan(100)
      const heldTop = await pane.evaluate(el => el.scrollTop)
      const heldLine = pane.getByTestId("thought-toggle")
      const heldY = (await heldLine.boundingBox())!.y
      releaseAnswer()
      await expect(pane).toContainText(summary)
      expect(Math.abs((await pane.evaluate(el => el.scrollTop)) - heldTop)).toBeLessThan(3)
      expect(Math.abs((await heldLine.boundingBox())!.y - heldY)).toBeLessThan(2)
      await expect(body).toBeVisible()
      const jump = page.getByTestId("jump-to-latest")
      await expect(jump).toBeVisible()
      await jump.click()
      await expect.poll(gap).toBeLessThanOrEqual(2)
    } else {
      releaseAnswer()
      await expect(pane).toContainText(summary)
      await page.waitForTimeout(120)
    }

    releaseMore()
    await expect(pane.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
    await expect.poll(gap).toBeLessThanOrEqual(2)
    await expect(pane.getByText("Review complete.", { exact: true })).toBeInViewport({ ratio: 1 })
    await expect(page.getByTestId("jump-to-latest")).toBeHidden()

    // Manual expand review of folded thinking still works.
    const processToggle = pane.getByTestId("turn-process")
    await processToggle.scrollIntoViewIfNeeded()
    const headingY = (await processToggle.boundingBox())!.y
    await processToggle.click()
    await expect(processToggle).toHaveAttribute("aria-expanded", "true")
    await expect.poll(() => pane.locator('[data-slot="process-rows"]').evaluate(el => el.getAnimations().length)).toBe(0)
    expect(Math.abs((await processToggle.boundingBox())!.y - headingY)).toBeLessThan(2)
    await pane.getByTestId("thought-toggle").click()
    await expect(pane.getByTestId("thought-scroll")).toContainText("Inspecting record 0")
    await expect.poll(() => body.evaluate(el => el.scrollTop)).toBe(0)
    await processToggle.click()
    await expect(processToggle).toHaveAttribute("aria-expanded", "false")
    await expect(body).toHaveCount(0)
    expect(Math.abs((await processToggle.boundingBox())!.y - headingY)).toBeLessThan(2)

    // New turn after returning to bottom resumes automatic follow.
    await page.evaluate(() => {
      const el = document.querySelector<HTMLElement>("[data-testid=transcript]")!
      el.scrollTop = el.scrollHeight
    })
    releaseTail()
    await expect(pane).toContainText("Latest follow-up reply.")
    await expect.poll(gap).toBeLessThanOrEqual(2)
  })
}
