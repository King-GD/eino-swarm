import { expect, test } from "@playwright/test"

import { liveWorkFold, showDeveloperLog, userMessageGap } from "./composer-plate"
import { expectEditorText, composer, expandTurnProcess, filterFiles, freshConversation, openFiles, reloadOpenConversation, send, statusBadge, waitForIdle } from "./session"
import { pinTheme } from "./theme"

test.afterEach(async ({ request }) => {
  await request.put("/api/settings", { data: { ui: { transcript_mode: "user" } } })
})

test("shows response activity as soon as a turn starts", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const response = page.getByTestId("heartbeat").or(liveWorkFold(page)).or(page.getByTestId("planning-tail")).last()
  await expect(response).toBeVisible()
  await expect(response.locator(".animate-spin")).toBeVisible()
  const transcriptColumn = page.getByTestId("transcript").locator(":scope > .content-column")
  const composerBox = page.getByTestId("composer").locator("[data-composer-box]")
  for (const width of [1440, 887]) {
    await page.setViewportSize({ width, height: 900 })
    await expect.poll(async () => {
      const [text, box] = await Promise.all([transcriptColumn.boundingBox(), composerBox.boundingBox()])
      if (!text || !box) return Infinity
      return Math.max(Math.abs(text.x - box.x), Math.abs(text.x + text.width - box.x - box.width))
    }).toBeLessThanOrEqual(1)
  }
  await waitForIdle(page)
  await expect(response).toBeHidden()
})

test("runs a swarm turn end to end and keeps it after a reload", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")

  // Single work rows keep their own live chrome; multiple rows share a ticker.
  await expect(liveWorkFold(page)).toBeVisible({ timeout: 15_000 })

  // live status must look alive: a sweep on the running line, or a
  // left-to-right marquee when the line does not fit. Frozen ellipsis is the
  // failure. The mock turn is long enough for wait_agents / heartbeat to land.
  await expect(
    page.locator('[data-marquee="shimmer"], [data-marquee="on"]').first(),
  ).toBeVisible({ timeout: 15_000 })
  await expect(liveWorkFold(page).locator("[data-marquee]").first()).toBeVisible()

  // Both worker roles must appear once. Parallel spawns share an ID counter,
  // so the suffix depends on which role registers first.
  const roster = page.getByTestId("agent-roster")
  const researcherRow = roster.locator('[data-agent-id^="researcher-"]')
  const reviewerRow = roster.locator('[data-agent-id^="reviewer-"]')
  await expect(researcherRow).toHaveCount(1)
  await expect(reviewerRow).toHaveCount(1)
  const researcherID = (await researcherRow.getAttribute("data-agent-id")) ?? ""
  const reviewerID = (await reviewerRow.getAttribute("data-agent-id")) ?? ""
  expect(researcherID).toMatch(/^researcher-\d+$/)
  expect(reviewerID).toMatch(/^reviewer-\d+$/)
  expect(researcherID).not.toBe(reviewerID)
  const researcher = roster.getByText(researcherID, { exact: true })
  const reviewer = roster.getByText(reviewerID, { exact: true })
  await expect(researcher).toBeVisible()
  await expect(reviewer).toBeVisible()

  // the transcript shows the delegation and then an answer
  const transcript = page.getByTestId("transcript")
  await waitForIdle(page)
  await expect(transcript.getByText("Two sub-agents ran in parallel")).toBeVisible()
  const answer = transcript.locator("[data-testid=assistant-message]", {
    hasText: "Two sub-agents ran in parallel",
  })
  const answerMeta = answer.getByTestId("message-meta")
  await expect(answer).toHaveAttribute("data-final-answer", "true")
  await expect(answerMeta.getByTestId("turn-boundary")).toHaveAttribute("data-outcome", "done")
  await expect(answerMeta).toHaveCSS("opacity", "1")
  const idle = await answerMeta.boundingBox()
  expect(idle?.height ?? 0).toBeGreaterThan(8)
  await answer.hover()
  await expect(answer.getByTestId("assistant-message-time")).toHaveAttribute("datetime", /^\d{4}-/)
  await expect(answerMeta).toHaveCSS("opacity", "1")
  expect((await answerMeta.boundingBox())?.height).toBe(idle?.height)
  const user = page.getByTestId("user-message").first()
  const userMeta = user.locator("xpath=following-sibling::*[@data-testid='message-meta']")
  await expect(userMeta).toHaveCSS("opacity", "0")
  const userIdle = await userMeta.boundingBox()
  expect(userIdle?.height ?? 0).toBeGreaterThan(8)
  await user.hover()
  await expect(userMeta).toHaveCSS("opacity", "1")
  expect((await userMeta.boundingBox())?.height).toBe(userIdle?.height)
  // WKWebView denies clipboard-write. The click must still copy via the
  // gesture-safe path and flip the control to Copied.
  await page.evaluate(() => {
    const clip = navigator.clipboard
    if (clip) clip.writeText = () => Promise.reject(new Error("denied"))
  })
  const copyMsg = userMeta.getByRole("button", { name: "Copy message" })
  await copyMsg.click()
  await expect(copyMsg).toHaveAttribute("title", "Copied")
  await expect(transcript.getByTestId("transcript-chart")).toBeVisible()
  await transcript.getByRole("tab", { name: "Table" }).click()
  await expect(
    transcript.getByTestId("transcript-chart").getByRole("table"),
  ).toBeVisible()
  await transcript.getByRole("tab", { name: "Chart" }).click()
  const chart = transcript.getByTestId("transcript-chart")
  await expect(chart.locator("svg")).toBeVisible()
  await chart.locator(".recharts-bar-rectangle").first().hover()
  await expect(chart.locator(".recharts-tooltip-wrapper .chart-tooltip-glass")).toBeVisible()
  await expect(transcript.getByTestId("turn-process")).toContainText("Took")
  await expect(answerMeta).not.toContainText("Worked for")
  const fileLink = answer.getByRole("button", { name: "Preview notes/researcher.md", exact: true })
  await fileLink.click()
  const preview = page.getByTestId("file-preview")
  await expect(preview.getByRole("heading", { name: "researcher notes" })).toBeVisible()
  await expect(preview.getByText("work/notes/researcher.md")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(preview).toBeHidden()

  // billed tokens land on the composer ring and the Trace tab, not as a
  // transcript row. A missing kind used to dump the JSON snapshot as a notice.
  await expect(page.getByTestId("context-meter")).toBeVisible()
  await expect(page.getByTestId("context-meter")).toHaveAttribute(
    "aria-label",
    /context used|tokens used/,
  )
  await expect(transcript.getByText(/context_tokens/)).toBeHidden()
  await page.getByRole("tab", { name: "Trace" }).click()
  await expect(page.getByTestId("trace-usage")).toBeVisible()
  await expect(page.getByTestId("trace-usage")).toContainText(/tokens/)
  // The event dump stays folded: a swarm turn would otherwise paint every
  // spawn/tool row into the sidebar.
  await expect(page.getByTestId("trace-log")).toHaveCount(0)
  await page.getByRole("tab", { name: "Agents" }).click()

  // Opening a worker must not put its chrome inside the scroller: a sticky
  // bar there covers the back button the moment the transcript is dragged.
  await researcher.click()
  await expect(page.getByTestId("agent-chrome")).toBeVisible()
  await expect(page.getByRole("button", { name: "Back to agents" })).toBeVisible()
  const agentLog = page.getByTestId("agent-scroller")
  await expect(agentLog).toBeVisible()
  // write stays collapsed like exec; the hunk is behind a click, not a
  // wall of additions and not the one-line status eino-tools returns.
  await expect(agentLog.getByTestId("file-diff")).toHaveCount(0)
  await expect(
    agentLog.getByRole("button", { name: /write/ }).getByTestId("edit-counts"),
  ).toBeVisible()
  await agentLog.getByRole("button", { name: /write/ }).click()
  const written = agentLog.getByTestId("file-diff")
  await expect(written).toBeVisible()
  await expect(written).toContainText("notes/researcher.md")
  await expect(written.locator('[data-diff="add"]').first()).toBeVisible()
  await expect(agentLog.getByText(/Updated file/)).toHaveCount(0)
  await expect
    .poll(async () =>
      agentLog.evaluate(
        (el) => el.scrollHeight - el.scrollTop - el.clientHeight <= 24,
      ),
    )
    .toBe(true)
  await page.getByRole("button", { name: "View system prompt" }).click()
  const prompt = page.getByRole("dialog")
  await expect(prompt).toBeVisible()
  await expect(prompt.getByTestId("agent-prompt")).toContainText("Environment")
  await expect(prompt.getByTestId("agent-prompt")).toContainText(
    "The tools run on this machine",
  )
  await page.getByRole("button", { name: "Close" }).click()
  await expect(prompt).toBeHidden()
  await page.getByRole("button", { name: "Back to agents" }).click()
  await expect(reviewer).toBeVisible()

  // The progress pulse is a live-only signal: it must leave nothing behind when
  // the turn ends, and its payload must never surface as a transcript row —
  // an unhandled event kind used to land in the timeline as a raw notice.
  await expect(page.getByTestId("heartbeat")).toBeHidden()
  await expect(transcript.getByText(/elapsed_ms/)).toBeHidden()

  // one user turn is not a conversation you jump around in
  await expect(page.getByTestId("turn-nav")).toBeHidden()

  const process = transcript.getByTestId("turn-process")
  if (await process.getAttribute("aria-expanded") === "false") await process.click()
  await expect(transcript.getByTestId("work-fold")).toHaveCount(0)
  await expect(transcript.getByTestId("thought-toggle").first()).toBeVisible()

  // Worker notes are intermediate files, not automatically promoted to results.
  const files = await openFiles(page)
  await files.getByRole("treeitem", { name: "Working files", exact: true }).click()
  await files.getByRole("treeitem", { name: "notes", exact: true }).click()
  await expect(files.getByRole("treeitem", { name: "researcher.md" })).toBeVisible()
  await expect(files.getByRole("treeitem", { name: "reviewer.md" })).toBeVisible()

  // a reload returns home; opening the row replays the turn from the event log
  await reloadOpenConversation(page)
  await expect(page.getByTestId("transcript").getByText("Two sub-agents ran in parallel")).toBeVisible()
  await expect(page.getByTestId("transcript").getByTestId("transcript-chart")).toBeVisible()
  await expect(statusBadge(page)).toContainText("Idle")
  await expect(page.getByTestId("context-meter")).toBeVisible()
  await page.getByRole("tab", { name: "Agents", exact: true }).click()
  await expect(researcherRow).toHaveCount(1)
  await expect(reviewerRow).toHaveCount(1)
  await expect(researcher).toBeVisible()
  await expect(reviewer).toBeVisible()
})

test("stays put when the reader scrolls up mid-stream and offers a jump back", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 360 })
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  const transcript = page.getByTestId("transcript")
  // Spawn rows are the first time the log is long enough to leave the live
  // edge. Catch it while the turn is still writing so a yank would still
  // be a yank, not a finished conversation settling.
  await expect(transcript.getByText(/^Started/).first()).toBeVisible({
    timeout: 30_000,
  })
  await expect
    .poll(async () =>
      transcript.evaluate((el) => el.scrollHeight - el.clientHeight > 40),
    )
    .toBe(true)
  await expect(statusBadge(page)).toContainText("Working")
  await expect(transcript.getByRole("heading", { name: "Result" })).toHaveCount(0)
  const before = await transcript.evaluate((el) => {
    el.scrollTop = 0
    el.dispatchEvent(new WheelEvent("wheel", { deltaY: -160, bubbles: true }))
    return { top: el.scrollTop, height: el.scrollHeight }
  })
  // Reading position must survive new content, including the manager answer
  // admitted at the end. The smaller viewport leaves the live edge while
  // workers are still active rather than waiting for that buffered answer.
  await expect.poll(() => transcript.evaluate((el) => el.scrollHeight)).toBeGreaterThan(before.height)
  await expect(transcript.getByRole("heading", { name: "Result" })).toBeVisible()
  const away = await transcript.evaluate((el) => ({
    top: el.scrollTop,
    gap: el.scrollHeight - el.scrollTop - el.clientHeight,
  }))
  expect(away.top).toBe(before.top)
  expect(away.gap).toBeGreaterThan(40)
  const jump = page.getByRole("button", { name: "Jump to latest" })
  await expect(jump).toBeVisible()
  await jump.click()
  await expect(jump).toBeHidden()
  await expect.poll(() => transcript.evaluate(
    (el) => el.scrollHeight - el.scrollTop - el.clientHeight,
  )).toBeLessThanOrEqual(1)
})

test("switching conversations lands at the latest turn", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 520 })
  await freshConversation(page)
  // Distinct from the other specs' first message so the generated sidebar
  // name is unique in the shared e2e data directory.
  const firstAsk = "Switch back and land on the latest turn of this conversation"
  await send(page, firstAsk)
  await waitForIdle(page)
  const secondAsk = "Second task: stay on the live edge after switching back"
  await send(page, secondAsk)
  await waitForIdle(page)
  const title = page.getByTestId("thread-title")
  await expect(title).not.toHaveText("New conversation")
  await expect(title).not.toHaveText(/…/, { timeout: 15_000 })
  const first = (await title.textContent()) ?? ""

  await page.getByRole("button", { name: "New conversation" }).click()
  await send(page, "First task: outline the work")
  await waitForIdle(page)
  const transcript = page.getByTestId("transcript")
  await transcript.evaluate((el) => {
    el.scrollTop = 0
  })

  await page.locator("aside").getByRole("button", { name: first, exact: true }).click()
  await expect(transcript.getByText(`Request: ${secondAsk}`)).toBeVisible()
  const pos = await transcript.evaluate((el) => ({
    overflow: el.scrollHeight - el.clientHeight,
    fromBottom: el.scrollHeight - el.scrollTop - el.clientHeight,
  }))
  expect(pos.overflow).toBeGreaterThan(80)
  expect(pos.fromBottom).toBeLessThanOrEqual(40)
  await expect(
    page.getByTestId("turn-nav").locator("[data-turn-nav-tick]").last(),
  ).toHaveAttribute("aria-current", "true")
})

test("names a conversation after the first turn", async ({ page }) => {
  await freshConversation(page)
  const ask =
    "Investigate the overdue items in the weekly status report for the ops team"
  await send(page, ask)
  await waitForIdle(page)

  const title = page.getByTestId("thread-title")
  await expect(title).not.toHaveText("New conversation")
  await expect(title).not.toHaveText(ask)
  // The placeholder is the truncated request plus an ellipsis; the generated
  // name is shorter and has none. Naming runs from the opening message, so
  // a long first turn cannot rename the sidebar after the fact.
  await expect(title).not.toHaveText(/…/, { timeout: 15_000 })
  await expect(title).toHaveText(/Investigate/)
  await expect(
    page.getByTestId("transcript").getByText(ask, { exact: true }),
  ).toBeVisible()
  await expect(page.getByTestId("transcript").getByText("title-namer")).toBeHidden()
})

test("carries context across turns", async ({ page }) => {
  await freshConversation(page)
  await send(page, "First task: outline the work")
  await waitForIdle(page)
  await send(page, "Second task: tighten that outline")
  await waitForIdle(page)

  const transcript = page.getByTestId("transcript")
  await expect(
    transcript.getByText("First task: outline the work", { exact: true }),
  ).toBeVisible()
  await expect(
    transcript.getByText("Second task: tighten that outline", { exact: true }),
  ).toBeVisible()
  // one footer per turn, not one for the conversation
  await expect(transcript.getByTestId("turn-boundary")).toHaveCount(2)

  // two user turns is the point the left rail appears: hover lists them,
  // click jumps to the earlier one instead of making the user scroll it.
  const nav = page.getByTestId("turn-nav")
  await expect(nav).toBeVisible()
  await expect(
    nav.locator('[data-turn-nav-tick][aria-current="true"]'),
  ).toHaveAttribute("data-turn-nav-tick", /.+/)
  // Idle at the live edge: the last user turn, not the first tick.
  const ticks = nav.locator("[data-turn-nav-tick]")
  await expect(ticks.last()).toHaveAttribute("aria-current", "true")
  // The final render may still be following the live edge. Wheel in the
  // gutter to leave it like a reader, avoiding the nested chart scroller.
  await transcript.hover({ position: { x: 12, y: 24 } })
  const height = await transcript.evaluate(el => el.scrollHeight)
  await page.mouse.wheel(0, -height)
  await expect.poll(() => transcript.evaluate(el => el.scrollTop)).toBe(0)
  // At the top, a second input lower in the pane must not own the rail.
  await expect(ticks.first()).toHaveAttribute("aria-current", "true")
  await ticks.last().click()
  await expect(ticks.last()).toHaveAttribute("aria-current", "true")
  await nav.hover()
  const list = page.getByTestId("turn-nav-list")
  await expect(list).toHaveClass(/w-96/)
  await expect(list.getByText("Jump to")).toBeVisible()
  await expect(list.getByText("First task: outline the work")).toBeVisible()
  await expect(list.getByText("Second task: tighten that outline")).toBeVisible()
  const firstRow = list.getByRole("button", { name: "First task: outline the work" })
  await expect(firstRow.locator(".wb-turn-number")).toHaveText("1")
  await expect(firstRow.getByText("First task: outline the work")).toHaveClass(/line-clamp-2/)
  await firstRow.click()
  await expect(
    transcript.getByText("First task: outline the work", { exact: true }),
  ).toBeInViewport()
  expect(await userMessageGap(transcript, "First task: outline the work")).toBeLessThan(72)
})

test("pins unread steering under the working line", async ({ page }) => {
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  // Type while it is still spawning. wait_agents returns on the first
  // finish, so the old tray round-trip (Enter → Steer click) lost the
  // unread window and the pin never painted.
  const nudge = "prefer the shorter path"
  await composer(page).fill(nudge)
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout: 30_000 })
  await composer(page).press("ControlOrMeta+Enter")
  const transcript = page.getByTestId("transcript")
  // Pin and position have to be the same snapshot: a later model round
  // unmounts queued-steers in well under the next await.
  await expect
    .poll(async () => {
      return transcript.evaluate((el, text) => {
        const queuedEl = el.querySelector('[data-testid="queued-steers"]')
        if (!queuedEl || !(queuedEl.textContent ?? "").includes(text)) {
          return "waiting"
        }
        const pulse = el.querySelector('[data-testid="heartbeat"]')
        if (pulse) {
          return pulse.compareDocumentPosition(queuedEl) & Node.DOCUMENT_POSITION_FOLLOWING
            ? "after-pulse"
            : "before-pulse"
        }
        const wait = Array.from(el.querySelectorAll("[data-marquee]")).find((n) =>
          (n.textContent ?? "").includes("Waiting for"),
        )
        if (!wait) return "after-body"
        return wait.compareDocumentPosition(queuedEl) & Node.DOCUMENT_POSITION_FOLLOWING
          ? "after-wait"
          : "before-wait"
      }, nudge)
    })
    .toMatch(/^after-/)
  await expect(statusBadge(page)).toContainText("Working")
})

test("retracts unread steering so the manager never sees it", async ({ page }) => {
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  const nudge = "prefer the shorter path"
  await composer(page).fill(nudge)
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout: 30_000 })
  await composer(page).press("ControlOrMeta+Enter")
  const queued = page.getByTestId("queued-steers")
  await expect(queued).toContainText(nudge, { timeout: 30_000 })
  await expect(
    queued.getByRole("button", { name: "Abort the current tool and inject queued steering" }),
  ).toBeVisible()
  await queued.getByRole("button", { name: "Remove this unread steering" }).click()
  await expect(page.getByTestId("queued-steers")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Working")
})

test("editing an unread steer pulls it into the composer and queues the send", async ({ page }) => {
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  const nudge = "prefer the shorter path"
  await composer(page).fill(nudge)
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout: 30_000 })
  await composer(page).press("ControlOrMeta+Enter")
  const queued = page.getByTestId("queued-steers")
  await expect(queued).toContainText(nudge, { timeout: 30_000 })
  await queued.getByRole("button", { name: "Edit this unread steering" }).click()
  const box = composer(page)
  await expectEditorText(box, nudge)
  await expect(page.getByTestId("queued-steers")).toHaveCount(0)
  const edited = "prefer the longer path"
  await box.fill(edited)
  await box.press("Enter")
  await expect(page.getByTestId("followup-queue")).toContainText(edited)
  await expect(page.getByTestId("queued-steers")).toHaveCount(0)
})

test("interrupts the current tool so unread steering lands now", async ({ page }) => {
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  const nudge = "prefer the shorter path"
  await composer(page).fill(nudge)
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout: 30_000 })
  await composer(page).press("ControlOrMeta+Enter")
  const queued = page.getByTestId("queued-steers")
  await expect(queued).toContainText(nudge, { timeout: 30_000 })
  await queued
    .getByRole("button", { name: "Abort the current tool and inject queued steering" })
    .click()
  // Stop would cancel the turn. Interrupt keeps this one running.
  await expect(statusBadge(page)).toContainText("Working")
  await expect(statusBadge(page)).not.toContainText("Idle")
})

test("the corner button becomes Send once a running turn has a draft", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible()
  const later = "queue from the button"
  await composer(page).fill(later)
  const sendButton = page.getByRole("button", { name: "Send", exact: true })
  await expect(sendButton).toBeVisible()
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toHaveCount(0)
  await sendButton.click()
  await expect(page.getByTestId("followup-queue")).toContainText(later)
  // The click queued. It did not cancel the turn that was already running.
  await expect(statusBadge(page)).toContainText("Working")
  await expect(statusBadge(page)).not.toContainText("Idle")
})

test("Enter while working queues until the turn finishes", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const later = "after the current turn"
  await composer(page).fill(later)
  await composer(page).press("Enter")
  await expect(page.getByTestId("followup-queue")).toContainText(later)
  await expect(page.getByTestId("transcript").getByTestId("steer")).toHaveCount(0)
  await expect(
    page.getByTestId("transcript").getByText(later, { exact: true }),
  ).toBeVisible({ timeout: 60_000 })
  await expect(page.getByTestId("followup-queue")).toHaveCount(0)
})

test("Steer on a queued row after Stop starts that text as the next turn", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  await page.getByRole("tab", { name: "Agents" }).click()
  await expect(page.getByTestId("agent-roster").getByText("Active (2)", { exact: true })).toBeVisible()
  const later = "continue after the stop"
  await composer(page).fill(later)
  await composer(page).press("Enter")
  const tray = page.getByTestId("followup-queue")
  await expect(tray).toContainText(later)
  await page.getByRole("button", { name: "Stop", exact: true }).click()
  await waitForIdle(page)
  await expect(tray).toContainText(later)
  await tray.getByRole("button", { name: `Steer: ${later}` }).click()
  await expect(page.getByTestId("followup-queue")).toHaveCount(0)
  await expect(page.getByTestId("user-message").filter({ hasText: later })).toBeVisible({
    timeout: 30_000,
  })
  await expect(page.getByTestId("steer").filter({ hasText: later })).toHaveCount(0)
})

test("Steer on a queued row injects and empties the tray", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const later = "narrow the current turn"
  await composer(page).fill(later)
  await composer(page).press("Enter")
  const tray = page.getByTestId("followup-queue")
  await expect(tray).toContainText(later)
  await tray.getByRole("button", { name: `Steer: ${later}` }).click()
  await expect(page.getByTestId("followup-queue")).toHaveCount(0)
  await expect(page.getByTestId("steer")).toContainText(later)
})

test("PC sends by default to the queue and interrupts for the selected row", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const first = "leave this for the next turn"
  const second = "interrupt for this specific message"
  const tray = page.getByTestId("followup-queue")
  for (const message of [first, second]) {
    await composer(page).fill(message)
    await expect(page.getByRole("button", { name: "Send options", exact: true })).toBeEnabled()
    await composer(page).press("Enter")
    await expect(tray).toContainText(message)
  }
  const delivered = page.waitForRequest((request) => request.method() === "POST" && /\/followups\/[^/]+\/steer$/.test(request.url()))
  await tray.getByRole("button", { name: `Send options for ${second}` }).click()
  await page.getByRole("menuitem", { name: "Interrupt and insert", exact: true }).click()
  expect((await delivered).postDataJSON()).toMatchObject({ mode: "interrupt", expected_turn_id: expect.any(String) })
  await expect(tray).not.toContainText(second)
  await expect(page.getByTestId("transcript")).toContainText(second)
})

test("editing a queued follow-up pulls it into the composer and queues it at the back", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  const first = "queued first"
  const second = "queued second"
  await composer(page).fill(first)
  await composer(page).press("Enter")
  await composer(page).fill(second)
  await composer(page).press("Enter")
  const tray = page.getByTestId("followup-queue")
  await expect(tray).toContainText(first)
  await expect(tray).toContainText(second)
  await tray.getByRole("button", { name: `Edit queued message: ${first}` }).click()
  const box = composer(page)
  await expectEditorText(box, first)
  await expect(tray).not.toContainText(first)
  await expect(tray).toContainText(second)
  await box.fill("queued first edited")
  await box.press("Enter")
  const rows = tray.locator("li")
  await expect(rows.nth(0)).toContainText(second)
  await expect(rows.nth(1)).toContainText("queued first edited")
})

test("uploads a file into the workspace and offers it back", async ({ page }) => {
  await freshConversation(page)
  await page.getByTestId("file-input").setInputFiles({
    name: "brief.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("the material to work from"),
  })
  // it shows as a chip in the composer before it is sent anywhere
  await expect(page.getByText("brief.txt", { exact: true })).toBeVisible()
  await send(page, "Use the attached material")
  await waitForIdle(page)

  await expect(page.getByTestId("user-message")).toContainText("uploads/brief.txt")

  const files = await filterFiles(page, "brief.txt")
  await expect(files.getByRole("treeitem", { name: "brief.txt" })).toBeVisible()
  await expect(files.getByText("yours")).toBeVisible()
})

test("collapses a workspace directory in Files", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Look at this from two angles and merge the findings")
  await waitForIdle(page)
  const files = await openFiles(page)
  await files.getByRole("treeitem", { name: "Working files", exact: true }).click()
  await files.getByRole("treeitem", { name: "notes", exact: true }).click()
  await expect(files.getByRole("treeitem", { name: "researcher.md" })).toBeVisible()
  await files.getByRole("treeitem", { name: "notes", exact: true }).click()
  await expect(files.getByRole("treeitem", { name: "researcher.md" })).toHaveCount(0)
  await files.getByLabel("Filter files").fill("reviewer")
  await expect(files.getByRole("treeitem", { name: "reviewer.md" })).toBeVisible()
  await expect(files.getByRole("treeitem", { name: "researcher.md" })).toHaveCount(0)
})

test("copies the turn id from Trace without a duplicate in the title bar", async ({ page, context }) => {
  await freshConversation(page)
  await send(page, "Something worth tracing")

  await page.getByRole("tab", { name: "Trace" }).click()
  const panel = page.getByRole("tabpanel")
  const turnId = panel.getByText(/^tn_/)
  await expect(turnId).toBeVisible()
  const titleBar = page.getByRole("banner")
  await expect(titleBar.getByTestId("status-badge")).toContainText("Working")
  expect(await titleBar.getByRole("button", { name: "Copy", exact: true }).count()).toBe(0)
  await context.grantPermissions(["clipboard-read", "clipboard-write"], { origin: new URL(page.url()).origin })
  await panel.getByRole("button", { name: "Copy", exact: true }).click()
  const id = await turnId.innerText()
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(id)

  await waitForIdle(page)
  await expect(page.getByTestId("trace-log")).toHaveCount(0)
  // Parallel spawns share the registry's sequence; either role may take 1.
  // The timeline must still show the researcher's actual numbered identity.
  await page.getByTestId("trace-log-toggle").click()
  await expect(page.getByTestId("trace-log").getByText(/^researcher-\d+$/, { exact: true }).first()).toBeVisible()
})

test("Trace keeps the entire turn id selectable after copy is denied at minimum panel width", async ({ page }) => {
  await pinTheme(page, "light", { font: "mono", ui_font_size: "large", code_font_size: "large" })
  await page.addInitScript(() => localStorage.setItem("zwai.panel.width", "280"))
  await freshConversation(page)
  await send(page, "Compare the two approaches")
  await waitForIdle(page)
  const panel = page.getByTestId("side-panel")
  await panel.getByRole("tab", { name: "Trace" }).click()
  await expect(panel).toHaveCSS("width", "280px")
  const id = panel.getByText(/^tn_/).first()
  const original = await id.innerText()
  expect(original).toMatch(/^tn_.+/)
  const copy = panel.getByRole("button", { name: "Copy", exact: true })
  await page.evaluate(() => {
    document.execCommand = () => false
    Object.defineProperty(navigator, "clipboard", {
      value: {
        writeText: async (text: string) => {
          if (!sessionStorage.getItem("attempted")) {
            sessionStorage.setItem("attempted", "1")
            throw new Error("denied")
          }
          sessionStorage.setItem("written", text)
        },
      },
    })
  })
  await copy.press("Enter")
  await expect(panel.getByRole("alert")).toContainText("Select and copy manually")
  await expect(copy).toBeFocused()
  const box = (await id.boundingBox())!
  expect(box.width).toBeGreaterThan(0)
  expect(await id.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.mouse.move(box.x + 0.1, box.y + 2)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width - 1, box.y + box.height - 2, { steps: 12 })
  await page.mouse.up()
  expect(await page.evaluate(() => String(getSelection()))).toBe(original)
  await copy.press("Space")
  await expect(copy).toBeFocused()
  await expect(panel.getByRole("alert")).toHaveCount(0)
  expect(await page.evaluate(() => sessionStorage.getItem("written"))).toBe(original)
})

test("Enter that confirmed the IME does not send the draft", async ({ page }) => {
  await freshConversation(page)
  const input = composer(page)
  await input.fill("draft still in the box")
  // WebKit (and this test) fires compositionend, then the Enter that kept
  // leftover Latin, with isComposing already false. That key belongs to
  // the IME; sending would dump a half-composed line.
  // String, not a closure: this file is typechecked without DOM libs.
  await input.evaluate(`(el) => {
    el.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }))
    el.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true }))
    el.dispatchEvent(new KeyboardEvent("keydown", {
      key: "Enter",
      bubbles: true,
      cancelable: true,
    }))
  }`)
  await expect(statusBadge(page)).toContainText("Idle")
  await expectEditorText(input, "draft still in the box")
  // Empty conversations have no transcript yet. If that Enter had sent,
  // the draft would be a user bubble and the box would be empty.
  await expect(page.getByTestId("transcript")).toHaveCount(0)

  await page.evaluate(
    `() => new Promise((r) => requestAnimationFrame(() => r(undefined)))`,
  )
  await input.press("Enter")
  await expect(statusBadge(page)).toContainText("Working")
})

test("pauses at the tool-round cap instead of failing the turn", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  await request.put("/api/settings", {
    data: { swarm: { ...settings.swarm, manager_max_iterations: 1 } },
  })
  try {
    await freshConversation(page)
    await send(page, "Look at this from two angles")
    const card = page.getByTestId("iteration-limit")
    await expect(card).toBeVisible({ timeout: 30_000 })
    await expect(statusBadge(page)).toContainText("Waiting")
    await expect(card).toContainText("This continuation still adds the rounds above")
    await card.getByRole("button", { name: "Manager tool rounds" }).click()
    const dialog = page.getByRole("dialog")
    const rounds = dialog.getByLabel("Manager tool rounds")
    await expect(rounds).toBeVisible()
    await expect(rounds).toBeFocused()
    await expect(dialog.getByRole("tab", { name: "Swarm" })).toHaveAttribute("aria-selected", "true")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const threadId = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    const { status } = await (await request.get(`/api/threads/${threadId}`)).json()
    expect(status.continue_pause_id).toBeTruthy()
    const decision = page.waitForRequest((req) => req.method() === "POST" && new URL(req.url()).pathname === `/api/threads/${threadId}/continue`)
    await card.getByRole("button", { name: "Stop at the tool-round limit" }).click()
    expect((await decision).postDataJSON()).toEqual({
      continue: false, expected_turn_id: status.turn_id, continue_pause_id: status.continue_pause_id,
    })
    await waitForIdle(page)
    await expect(page.getByTestId("transcript")).not.toContainText("NodeRunError")
    await expect(card.getByText(/Stopped after/)).toBeVisible()
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})

test("continuing at the tool-round cap finishes the turn", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  await request.put("/api/settings", {
    data: { swarm: { ...settings.swarm, manager_max_iterations: 2 } },
  })
  try {
    await freshConversation(page)
    await send(page, "Look at this from two angles and merge the findings")
    const card = page.getByTestId("iteration-limit")
    await expect(card).toBeVisible({ timeout: 30_000 })
    // A small cap is hit more than once before the scripted swarm answers.
    // Keep extending until the turn actually ends, instead of clicking a
    // handful of times while the next pause has not been drawn yet.
    await expect(async () => {
      if ((await statusBadge(page).textContent())?.includes("Idle")) return
      await page
        .getByRole("button", { name: "Continue for more tool rounds" })
        .click({ timeout: 1_000 })
    }).toPass({ timeout: 60_000 })
    await waitForIdle(page)
    await expect(page.getByTestId("transcript")).toContainText(
      "Two sub-agents ran in parallel",
    )
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})

test("edits a sent message in place and restarts from there", async ({
  page,
}) => {
  await freshConversation(page)
  const first = "Look at this from **two angles** and merge the findings"
  const second = "Now compare those findings with the first pass"
  await send(page, first)
  await waitForIdle(page)
  await send(page, second)
  await waitForIdle(page)
  await expect(page.getByTestId("user-message")).toHaveCount(2)

  await expect(page.getByTestId("user-message").first().locator("strong")).toHaveText("two angles")
  await page.getByTestId("user-message").first().hover()
  await page.getByRole("button", { name: "Edit message" }).first().click()
  const editor = page.getByTestId("user-message-editor")
  await expect(editor).toBeVisible()
  await expectEditorText(editor.getByRole("textbox", { name: "Edit message" }), first)
  await expectEditorText(composer(page), "")
  const edited = "Look at this from two angles and merge the findings again"
  await editor.getByRole("textbox", { name: "Edit message" }).fill(edited)
  await editor.getByRole("button", { name: "Send" }).click()

  await expect(page.getByTestId("user-message")).toHaveCount(1)
  await expect(page.getByTestId("user-message")).toHaveText(edited)
  await expect(page.getByTestId("transcript")).not.toContainText(second)
  await expect(statusBadge(page)).toContainText("Working")
  await waitForIdle(page)
})

test("slash menu lists built-in commands", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/")
  const menu = page.getByTestId("slash-menu")
  await expect(menu).toBeVisible()
  await expect(page.getByTestId("slash-command-goal")).toBeVisible()
  await expect(page.getByTestId("slash-command-plan")).toBeVisible()
  await expect(page.getByTestId("slash-command-compact")).toBeVisible()
  await expect(page.getByTestId("slash-command-compact")).not.toContainText("% full")
  await composer(page).press("ArrowDown")
  await expect(page.getByTestId("slash-command-plan")).toHaveAttribute(
    "aria-selected",
    "true",
  )
  await composer(page).press("Escape")
  await expect(menu).toBeHidden()
})

test("slash menu opens after existing text", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("hello /")
  await expect(page.getByTestId("slash-menu")).toBeVisible()
  await expect(page.getByTestId("slash-command-goal")).toBeVisible()
  await composer(page).press("Escape")
  await expect(page.getByTestId("slash-menu")).toHaveCount(0)
  await expectEditorText(composer(page), "hello ")
})

test("slash menu opens from the IME punctuation comma", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("、")
  await expect(page.getByTestId("slash-menu")).toBeVisible()
  await expectEditorText(composer(page), "/")
  await expect(page.getByTestId("slash-command-goal")).toBeVisible()
})

test("goal command pins a standing objective", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/")
  await page.getByTestId("slash-command-goal").click()
  await expect(page.getByTestId("slash-menu")).toHaveCount(0)
  await expectEditorText(composer(page), "/goal ")
  await composer(page).fill("/goal keep going")
  await composer(page).press("Enter")
  await expect(page.getByTestId("goal-banner")).toContainText("keep going")
  await expect(page.getByTestId("goal-banner")).toContainText("Pursuing")
  await expect(statusBadge(page)).toContainText("Working")
  await page.getByRole("button", { name: "Clear goal" }).click()
  await expect(page.getByTestId("goal-banner")).toHaveCount(0)
})

test("a standing objective completes after the scripted run", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/goal keep going")
  await composer(page).press("Enter")
  await expect(page.getByTestId("goal-banner")).toContainText("Pursuing")
  await waitForIdle(page)
  await expect(page.getByTestId("goal-banner")).toHaveCount(0)
  await expect(page.getByTestId("transcript")).toContainText(
    "Standing objective completed.",
  )
  await expect(page.getByTestId("user-message")).toHaveCount(1)
})

test("a standing objective is not paused by the tool-round slice", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  await request.put("/api/settings", {
    data: { swarm: { ...settings.swarm, goal_session_max_iterations: 1, goal_max_auto_turns: 1 } },
  })
  try {
    await freshConversation(page)
    await composer(page).fill("/goal keep going")
    await composer(page).press("Enter")
    await waitForIdle(page)
    await expect(page.getByTestId("goal-banner")).toHaveCount(0)
    await expect(page.getByTestId("transcript")).toContainText("Standing objective completed.")
    await expect(page.getByTestId("goal-session")).toHaveCount(0)
    await expect(page.getByTestId("user-message")).toHaveCount(1)
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})

test("a slash goal starts pursuing without a second human message", async ({
  page,
}) => {
  await freshConversation(page)
  await composer(page).fill("/goal keep going")
  await composer(page).press("Enter")
  await expect(page.getByTestId("goal-banner")).toContainText("Pursuing")
  await expect(page.getByTestId("goal-start")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Working")
  await waitForIdle(page)
  await expect(page.getByTestId("goal-banner")).toHaveCount(0)
})

test("the standing objective can be edited in place", async ({ page }) => {
  await freshConversation(page)
  await composer(page).fill("/goal keep going")
  await composer(page).press("Enter")
  await page.getByTestId("goal-text").click()
  const box = page.getByTestId("goal-edit")
  await box.fill("keep going, tighter")
  await box.press("Enter")
  await expect(page.getByTestId("goal-banner")).toContainText("keep going, tighter")
  await expect(page.getByTestId("transcript")).toContainText(
    "Standing objective updated.",
  )
})

test("auto-compacts when prompt tokens pass the configured budget", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const providers = settings.models.providers.map((p: { context_window?: number }, i: number) =>
    i === 0 ? { ...p, context_window: 250 } : p,
  )
  await request.put("/api/settings", {
    data: {
      swarm: {
        ...settings.swarm,
        compact_keep_messages: 2,
        auto_compact_tokens: 200,
      },
      models: { default: settings.models.default, providers },
    },
  })
  try {
    await freshConversation(page)
    await send(page, "the first request")
    await waitForIdle(page)
    const before = await page.getByTestId("user-message").count()
    await send(page, "the second request")
    await waitForIdle(page)
    const transcript = page.getByTestId("transcript")
    await expandTurnProcess(transcript.getByTestId("turn-process").last())
    await expect(transcript).toContainText("Context compressed")
    await expect(transcript).toContainText("tokens")
    await expect(page.getByTestId("user-message")).toHaveCount(before + 1)
    await page.getByTestId("compact-briefing-open").last().click()
    const briefing = page.getByTestId("compact-briefing")
    await expect(briefing).toBeVisible()
    await expect(briefing).not.toContainText("through_seq")
    await expect(briefing).not.toHaveText(/^\s*$/)
  } finally {
    await request.put("/api/settings", {
      data: { swarm: settings.swarm, models: settings.models },
    })
  }
})

test("compact folds earlier turns without rewriting the transcript", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  await request.put("/api/settings", {
    data: { swarm: { ...settings.swarm, compact_keep_messages: 2 } },
  })
  try {
    await freshConversation(page)
    await send(page, "First request in this conversation")
    await waitForIdle(page)
    await send(page, "Second request in this conversation")
    await waitForIdle(page)
    const before = await page.getByTestId("user-message").count()
    await composer(page).fill("/compact")
    await composer(page).press("Enter")
    await expect(page.getByTestId("transcript")).toContainText(
      "Context compressed",
    )
    await expect(page.getByTestId("user-message")).toHaveCount(before)
    await page.getByTestId("compact-briefing-open").last().click()
    const briefing = page.getByTestId("compact-briefing")
    await expect(briefing).toBeVisible()
    await expect(briefing).not.toContainText("through_seq")
    await expect(briefing).not.toHaveText(/^\s*$/)
    await expect(page.getByRole("dialog")).toHaveCount(0)
    await page.getByRole("button", { name: "Hide briefing", exact: true }).last().click()
    await expect(briefing).toHaveCount(0)
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})

test("Stop closes in-flight tools instead of leaving them spinning", async ({ page }) => {
  await freshConversation(page)
  await showDeveloperLog(page)
  await send(page, "Look at this from two angles and merge the findings")
  await expect(page.getByText(/Waiting for/)).toBeVisible({ timeout: 30_000 })
  await page.getByRole("button", { name: "Stop", exact: true }).click()
  await waitForIdle(page)
  await expect(page.getByText("interrupted")).toBeVisible()
  await expect(page.locator(".animate-spin")).toHaveCount(0)
})
