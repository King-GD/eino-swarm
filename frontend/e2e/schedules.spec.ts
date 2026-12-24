import { expect, test, type Locator, type Page, type Response } from "@playwright/test"
import { writeFile } from "node:fs/promises"
import { scheduleSidebarLayout } from "./schedule-sidebar-layout"
import { freshConversation, openConversationList, reloadOpenConversation } from "./session"

const statusBadge = (page: Page) => page.getByTestId("status-badge")

async function waitForIdle(page: Page) {
  await expect(statusBadge(page)).toContainText("Idle", { timeout: 60_000 })
}

async function openInbox(page: Page) {
  await page.getByTestId("schedule-inbox").click()
  await expect(page.getByTestId("schedule-page")).toBeVisible()
  await expect(page.getByTestId("side-panel")).toHaveCount(0)
}

const scheduleRow = (page: Page, id: string) => page.locator(`[data-testid="schedule-row"][data-schedule-id="${id}"]`)

async function rowMenu(page: Page, row: Locator) {
  await row.getByRole("button", { name: /^Actions for / }).click()
  const menu = page.getByRole("menu").and(page.locator('[data-state="open"]'))
  await expect(menu).toBeVisible()
  return menu
}

async function editRow(page: Page, row: Locator) {
  await (await rowMenu(page, row)).getByRole("menuitem", { name: "Edit task" }).click()
  return page.getByTestId("schedule-edit-dialog")
}

function responseFor(page: Page, method: string, path: string): Promise<Response> {
  return page.waitForResponse((response) => response.request().method() === method && new URL(response.url()).pathname === path)
}

async function revealThread(page: Page, id: string) {
  const row = page.locator(`[data-testid="thread-row"][data-id="${id}"]`)
  if ((await row.count()) === 0) {
    const more = page.getByRole("button", { name: "Show more" })
    if ((await more.count()) > 0) await more.click()
  }
  await expect(row).toBeVisible()
  return row
}

test("the task table creates, runs, pauses, edits and deletes independent tasks", async ({ page, request }) => {
  const taskIDs: string[] = []
  const runRequests: string[] = []
  let newThreadRequests = 0
  const threadIDs = async () => {
    const { threads } = await (await request.get("/api/threads")).json()
    return threads.map((thread: { id: string }) => thread.id).sort()
  }
  const selectedThread = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const readTask = async (id: string) => (await (await request.get(`/api/schedules/${id}`)).json())
  const later = new Date(Date.now() + 12 * 60 * 60 * 1000)
  const clock = (hour: number, minute: number) => [hour, minute].map((value) => String(value).padStart(2, "0")).join(":")
  const time = clock(later.getHours(), later.getMinutes())
  const createTask = async (prompt: string) => {
    await page.getByTestId("schedule-create").click()
    const dialog = page.getByRole("dialog", { name: "New scheduled task" })
    await expect(dialog.getByLabel("Task")).toBeFocused()
    await expect(dialog.getByRole("button", { name: "Confirm" })).toBeDisabled()
    await expect(dialog.getByLabel("Repeat")).toHaveText("Daily")
    await expect(dialog.getByLabel("Time")).toHaveValue("09:00")
    await dialog.getByLabel("Task").fill(prompt)
    await dialog.getByLabel("Time").fill(time)
    const created = responseFor(page, "POST", "/api/schedules")
    await dialog.getByRole("button", { name: "Confirm" }).click()
    const response = await created
    expect(response.status()).toBe(201)
    expect(response.request().postDataJSON()).toEqual({
      kind: "standalone", prompt, cron: `${later.getMinutes()} ${later.getHours()} * * *`,
    })
    const { schedule } = await response.json()
    taskIDs.push(schedule.id)
    await expect(dialog).toHaveCount(0)
    await expect.poll(async () => (await readTask(schedule.id)).schedule.title_auto).toBe(false)
    const { title } = (await readTask(schedule.id)).schedule
    expect(title.trim()).toBeTruthy()
    await expect(scheduleRow(page, schedule.id).getByRole("button", { name: title, exact: true })).toBeVisible()
    return { id: schedule.id as string, title: title as string }
  }
  const start = async (id: string, expectLive = false) => {
    const targetRequest = expectLive ? page.waitForResponse((response) => {
      return response.request().method() === "GET" && /^\/api\/threads\/[^/]+$/.test(new URL(response.url()).pathname)
    }) : undefined
    const receipt = responseFor(page, "POST", `/api/schedules/${id}/run`)
    await (await rowMenu(page, scheduleRow(page, id))).getByRole("menuitem", { name: "Run now" }).click()
    const accepted = await receipt
    expect(accepted.status()).toBe(202)
    const { turn } = await accepted.json()
    await expect(page.getByTestId("schedule-page")).toHaveCount(0)
    await expect(selectedThread).toHaveAttribute("data-id", turn.thread_id)
    if (targetRequest) {
      const opened = await (await targetRequest).json()
      expect(opened.thread.id).toBe(turn.thread_id)
      expect(opened.status).toMatchObject({ running: true, turn_id: turn.id })
    }
    return turn as { id: string; thread_id: string }
  }

  try {
    await freshConversation(page)
    page.on("request", (req) => {
      const path = new URL(req.url()).pathname
      if (req.method() === "POST" && /^\/api\/schedules\/[^/]+\/run$/.test(path)) runRequests.push(path)
      if (req.method() === "POST" && path === "/api/threads") newThreadRequests++
    })
    const before = await threadIDs()
    await openInbox(page)
    const header = page.getByRole("banner")
    await expect(header.getByRole("heading", { name: "Scheduled" })).toHaveAttribute("id", "schedule-page-title")
    for (const name of ["Open terminal", "Open side chat", "Toggle side panel", "Export & share"]) {
      await expect(header.getByRole("button", { name })).toHaveCount(0)
    }
    const first = await createTask("Review the pending inventory changes.")
    const second = await createTask("Summarize the release readiness checks.")
    const firstRow = scheduleRow(page, first.id)
    const secondRow = scheduleRow(page, second.id)
    const firstName = firstRow.getByRole("button", { name: first.title, exact: true })
    const secondName = secondRow.getByRole("button", { name: second.title, exact: true })

    await firstName.click()
    await expect(page.getByText("This task has not run yet and has no conversation.")).toBeVisible()
    expect(await threadIDs()).toEqual(before)
    expect(newThreadRequests).toBe(0)
    expect(runRequests).toEqual([])

    const turnA = await start(first.id, true)
    expect(runRequests).toEqual([`/api/schedules/${first.id}/run`])
    expect((await readTask(second.id)).schedule.run_count).toBe(0)
    expect((await readTask(second.id)).runs).toEqual([])
    await expect.poll(async () => (await readTask(first.id)).runs[0]?.status).toBe("findings")
    await waitForIdle(page)
    await expect(page.getByTestId("schedule-notice")).toContainText("Scheduled check.")
    await expect(page.getByTestId("user-message")).toHaveCount(0)

    await openInbox(page)
    const turnB = await start(second.id)
    expect(turnB.thread_id).not.toBe(turnA.thread_id)
    expect(runRequests).toEqual([`/api/schedules/${first.id}/run`, `/api/schedules/${second.id}/run`])
    await expect.poll(async () => (await readTask(second.id)).runs[0]?.status).toBe("findings")
    await waitForIdle(page)
    for (const { button, id } of [{ button: firstName, id: turnA.thread_id }, { button: secondName, id: turnB.thread_id }]) {
      await openInbox(page)
      await button.click()
      await expect(selectedThread).toHaveAttribute("data-id", id)
    }

    await openInbox(page)
    const toggle = firstRow.getByRole("switch")
    await expect(toggle).toBeChecked()
    await toggle.click()
    await expect(toggle).not.toBeChecked()
    await expect(firstRow.getByTestId("schedule-next-run")).toHaveText("Paused")
    await expect(firstRow.getByText("Paused", { exact: true })).toHaveCount(2)
    const pausedMenu = await rowMenu(page, firstRow)
    await expect(pausedMenu.getByRole("menuitem", { name: "Run now" })).toBeDisabled()
    await page.keyboard.press("Escape")
    await expect(pausedMenu).toHaveCount(0)
    await expect(page.getByTestId("schedule-page")).toBeVisible()
    await toggle.click()
    await expect(toggle).toBeChecked()
    await expect(firstRow.getByText("Enabled", { exact: true })).toBeVisible()
    const activeMenu = await rowMenu(page, firstRow)
    await expect(activeMenu.getByRole("menuitem", { name: "Run now" })).toBeEnabled()
    await page.keyboard.press("Escape")
    await expect(activeMenu).toHaveCount(0)
    await expect(page.getByTestId("schedule-page")).toBeVisible()

    const previous = (await readTask(first.id)).schedule
    const previousNext = await firstRow.getByTestId("schedule-next-run").innerText()
    const editor = await editRow(page, firstRow)
    await expect(editor.getByLabel("Task")).toHaveValue(previous.prompt)
    await expect(editor.getByLabel("Time")).toHaveValue(time)
    const newTime = clock(later.getHours(), (later.getMinutes() + 30) % 60)
    await editor.getByLabel("Task").fill("Review this week's inventory changes.")
    await editor.getByLabel("Time").fill(newTime)
    await editor.getByRole("button", { name: "Save changes" }).click()
    await expect(editor).toHaveCount(0)
    await expect(firstName).toBeVisible()
    await expect(firstRow.getByTestId("schedule-plan")).toHaveText(`Daily ${newTime}`)
    await expect(firstRow.getByTestId("schedule-next-run")).not.toHaveText(previousNext)
    expect((await readTask(first.id)).schedule).toMatchObject({
      title: first.title, prompt: "Review this week's inventory changes.",
    })
    expect((await readTask(first.id)).schedule.next_run_at).not.toBe(previous.next_run_at)

    const file = { name: "inspection-record.txt", mimeType: "text/plain", buffer: Buffer.from("Submitted inspection record.\n") }
    const savedFile = await request.post(`/api/threads/${turnA.thread_id}/files`, { multipart: { file } })
    expect(savedFile.status()).toBe(201)
    const { files } = await savedFile.json()
    const recordedTurn = (await (await request.get(`/api/trace/${turnA.id}`)).json()).turn
    expect(recordedTurn.status).toBe("done")
    const preservedTask = (await readTask(second.id)).schedule
    await (await rowMenu(page, firstRow)).getByRole("menuitem", { name: "Delete task" }).click()
    const confirm = page.getByRole("dialog", { name: `Delete “${first.title}”?` })
    await expect(confirm).toContainText("Its conversation, historical results, and files are kept.")
    const deleted = responseFor(page, "DELETE", `/api/schedules/${first.id}`)
    await confirm.getByRole("button", { name: "Delete task" }).click()
    expect((await deleted).status()).toBe(204)
    await expect(firstRow).toHaveCount(0)
    await expect(secondName).toBeVisible()
    await page.reload()
    await openInbox(page)
    await expect(secondName).toBeVisible()
    await expect(firstRow).toHaveCount(0)
    expect((await readTask(first.id)).schedule.status).toBe("cancelled")
    expect((await readTask(second.id)).schedule).toEqual(preservedTask)
    await (await revealThread(page, turnA.thread_id)).getByTestId("row-label").click()
    await expect(selectedThread).toHaveAttribute("data-id", turnA.thread_id)
    await expect(page.getByTestId("transcript")).toContainText(recordedTurn.final)
    expect((await (await request.get(`/api/trace/${turnA.id}`)).json()).turn).toEqual(recordedTurn)
    const download = await request.get(`/api/threads/${turnA.thread_id}/download/${files[0].rel_path}`)
    expect(download.ok()).toBe(true)
    expect(await download.body()).toEqual(file.buffer)
  } finally {
    for (const id of taskIDs) expect((await request.delete(`/api/schedules/${id}`)).ok()).toBe(true)
  }
})

test("a thread wake from REST shows a banner that cancel removes", async ({
  page,
  request,
}) => {
  await freshConversation(page)

  const threadId = await page
    .locator('[data-testid="thread-row"][aria-current="true"]')
    .getAttribute("data-id")
  expect(threadId).toBeTruthy()

  const created = await request.post("/api/schedules", {
    data: {
      kind: "thread",
      thread_id: threadId,
      prompt: "Continue the wait.",
      every_s: 60,
    },
  })
  expect(created.status()).toBe(201)

  await page.reload()
  await expect(page.getByTestId("composer-input")).toBeVisible()
  const row = await revealThread(page, threadId!)
  if ((await row.getAttribute("aria-current")) !== "true") {
    await row.getByTestId("row-label").click()
  }

  await expect(page.getByTestId("schedule-banner")).toBeVisible()
  await expect(
    page.getByTestId("schedule-banner").getByRole("button", { name: "Run now" }),
  ).toBeVisible()
  await expect(statusBadge(page)).toContainText("Waiting")
  await expect(row.getByTestId("wait-mark")).toBeVisible()
  await page
    .getByTestId("schedule-banner")
    .getByRole("button", { name: "Cancel wait" })
    .click()
  await expect(page.getByTestId("schedule-banner")).toHaveCount(0)
  await expect(statusBadge(page)).toContainText("Idle")
  await expect(row.getByTestId("wait-mark")).toHaveCount(0)
})

test("a thread wake banner can run now instead of waiting", async ({
  page,
  request,
}) => {
  test.setTimeout(120_000)
  await freshConversation(page)

  const threadId = await page
    .locator('[data-testid="thread-row"][aria-current="true"]')
    .getAttribute("data-id")
  expect(threadId).toBeTruthy()

  const created = await request.post("/api/schedules", {
    data: {
      kind: "thread",
      thread_id: threadId,
      prompt: "Continue the wait.",
      every_s: 60,
    },
  })
  expect(created.status()).toBe(201)
  const { schedule } = await created.json()
  try {
    await page.reload()
    await expect(page.getByTestId("composer-input")).toBeVisible()
    const row = await revealThread(page, threadId!)
    if ((await row.getAttribute("aria-current")) !== "true") {
      await row.getByTestId("row-label").click()
    }

    await expect(page.getByTestId("schedule-banner")).toBeVisible()
    await expect(statusBadge(page)).toContainText("Waiting")
    await expect(row.getByTestId("wait-mark")).toBeVisible()
    await page
      .getByTestId("schedule-banner")
      .getByRole("button", { name: "Run now" })
      .click()
    await expect(statusBadge(page)).toContainText("Working")
    await expect(page.getByTestId("schedule-banner")).toHaveCount(0)
    await expect(
      page.getByTestId("schedule-notice").filter({ hasText: "Scheduled check." }),
    ).toBeVisible()
    await expect(statusBadge(page)).toContainText("Waiting", { timeout: 60_000 })
    await expect(page.getByTestId("schedule-banner")).toBeVisible()
    await expect(row.getByTestId("wait-mark")).toBeVisible()
  } finally {
    expect((await request.delete(`/api/schedules/${schedule.id}`)).ok()).toBe(true)
  }
})

test("unattended quiet checks update the wait and Run now keeps its answer", async ({ page, request }, info) => {
  test.skip(process.env.ZWAI_MOCK_SCHEDULE_QUIET !== "1", "requires the offline quiet report")
  await freshConversation(page)
  const threadId = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
  expect(threadId).toBeTruthy()
  const other = await request.post("/api/threads", { data: { title: "Another conversation" } })
  expect(other.status()).toBe(201)
  const otherID = (await other.json()).thread.id as string
  await (await revealThread(page, otherID)).getByTestId("row-label").click()
  await expect(page.getByTestId("thread-title")).toHaveText("Another conversation")
  const everySeconds = 30
  const created = await request.post("/api/schedules", {
    data: { kind: "thread", thread_id: threadId, title: "Recurring check", prompt: "Inspect the current state.", every_s: everySeconds },
  })
  expect(created.status()).toBe(201)
  const { schedule } = await created.json()
  const schedulePath = `/api/schedules/${schedule.id}`
  const banner = page.getByTestId("schedule-banner")
  const transcript = page.getByTestId("transcript")
  const armed = transcript.getByTestId("schedule-notice").filter({ hasText: "A wait is armed." })
  const waitForReport = async (count: number) => {
    await expect.poll(async () => {
      const { runs } = await (await request.get(schedulePath)).json()
      return runs.filter((run: { status: string }) => run.status !== "running").length
    }, { timeout: 45_000 }).toBe(count)
    const { schedule: current, runs } = await (await request.get(schedulePath)).json()
    const trace = await (await request.get(`/api/trace/${runs[count - 1].turn_id}`)).json()
    expect(trace.turn).toMatchObject({ status: "done" })
    const report = trace.events.find((event: { kind: string }) => event.kind === "schedule_report")
    expect(JSON.parse(report.text)).toMatchObject({ findings: "", quiet: true })
    expect(Date.parse(current.next_run_at) - Date.parse(current.last_run_at)).toBe(everySeconds * 1000)
    return {
      current: current as { last_run_at: string; next_run_at: string },
      runStatus: runs[count - 1].status as string,
      answer: (trace.turn.final as string).trim(),
    }
  }

  try {
    const automatic = await waitForReport(1)
    expect(automatic.runStatus).toBe("quiet")
    expect(automatic.answer).toBeTruthy()
    await (await revealThread(page, threadId!)).getByTestId("row-label").click()
    await expect(banner.getByTestId("schedule-next")).toBeVisible()
    await expect(armed).toBeVisible()
    await expect(banner.getByTestId("schedule-last")).toHaveAttribute("datetime", automatic.current.last_run_at)
    await expect(armed.getByTestId("schedule-last")).toHaveAttribute("datetime", automatic.current.last_run_at)
    await expect(banner.getByTestId("schedule-next")).toHaveAttribute("datetime", automatic.current.next_run_at)
    await expect(transcript.getByText(automatic.answer, { exact: true })).toHaveCount(0)
    await expect(transcript.getByTestId("turn-boundary")).toHaveCount(0)

    await banner.getByRole("button", { name: "Run now" }).click()
    const manual = await waitForReport(2)
    expect(manual.answer).toBeTruthy()
    const answer = transcript.getByText(manual.answer, { exact: true })
    expect(Date.parse(manual.current.last_run_at)).toBeGreaterThan(Date.parse(automatic.current.last_run_at))
    await expect(banner.getByTestId("schedule-last")).toHaveAttribute("datetime", manual.current.last_run_at)
    await expect(banner.getByTestId("schedule-next")).toHaveAttribute("datetime", manual.current.next_run_at)
    await expect(armed.getByTestId("schedule-last")).toHaveAttribute("datetime", manual.current.last_run_at)
    await expect(answer).toBeVisible()
    await expect(transcript.getByTestId("turn-boundary")).toHaveCount(1)

    await (await revealThread(page, otherID)).getByTestId("row-label").click()
    await expect(page.getByTestId("thread-title")).toHaveText("Another conversation")
    await (await revealThread(page, threadId!)).getByTestId("row-label").click()
    await expect(answer).toBeVisible()
    await reloadOpenConversation(page)
    await expect(answer).toBeVisible()
    await expect(transcript.getByTestId("turn-boundary")).toHaveCount(1)
    await expect(banner.getByTestId("schedule-last")).toContainText("Last check")
    await page.screenshot({ path: info.outputPath("quiet-check-wait.png"), animations: "disabled" })

    await openInbox(page)
    const row = page.getByTestId("schedule-row").filter({ hasText: "Recurring check" })
    await expect(row.getByTestId("schedule-next-run")).toBeVisible()
  } finally {
    expect((await request.delete(schedulePath)).ok()).toBe(true)
  }
})

test("create dialog keeps controls reachable on a narrow screen in both themes", async ({ page }, info) => {
  await page.addInitScript(() => {
    localStorage.setItem("zwai.theme", "system")
    localStorage.setItem("zwai.sidebar.width", "480")
  })
  await freshConversation(page)
  await openInbox(page)
  const trigger = page.getByTestId("schedule-create")
  await trigger.click()
  const dialog = page.getByRole("dialog", { name: "New scheduled task" })
  await expect(dialog.getByLabel("Task")).toBeFocused()
  await page.screenshot({ path: info.outputPath("schedule-create-light.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await trigger.click()

  await page.setViewportSize({ width: 360, height: 600 })
  await page.emulateMedia({ colorScheme: "dark" })
  await expect(page.locator("html")).toHaveClass(/dark/)
  await page.keyboard.press("Tab")
  await expect(dialog.getByLabel("Repeat")).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await page.getByRole("option", { name: "Monthly" }).click()
  await dialog.getByLabel("Day of month").click()
  await page.getByRole("option", { name: "31", exact: true }).click()
  await expect(dialog.getByLabel("Day of month")).toHaveText("31")
  await dialog.getByLabel("Time").fill("00:00")
  await dialog.getByLabel("Task").fill("  ")
  await expect(dialog.getByRole("button", { name: "Confirm" })).toBeDisabled()
  await dialog.getByLabel("Task").fill("Inspect the current state.")
  await expect(dialog.getByRole("button", { name: "Confirm" })).toBeInViewport()
  const bounds = await dialog.boundingBox()
  expect(bounds!.x).toBeGreaterThanOrEqual(0)
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(360)
  await page.screenshot({ path: info.outputPath("schedule-create-dark-narrow.png"), animations: "disabled" })

  await dialog.getByLabel("Repeat").click()
  await page.getByRole("option", { name: "Once", exact: true }).click()
  await expect(dialog.getByLabel("Delay")).toHaveValue("10")
  await dialog.getByLabel("Unit").click()
  await page.getByRole("option", { name: "seconds", exact: true }).click()
  await dialog.getByLabel("Delay").fill("0")
  await expect(dialog.getByRole("button", { name: "Confirm" })).toBeDisabled()
  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)
  await expect(page.getByTestId("schedule-page")).toBeVisible()
})

test("the cron clock shows the engine timezone when the browser uses another zone", async ({ browser, baseURL, request }) => {
  const meta = await request.get("/api/meta")
  expect(meta.ok()).toBe(true)
  const { timezone } = (await meta.json()) as { timezone?: string }
  expect(timezone).toBeTruthy()
  const timezoneId = timezone === "America/New_York" ? "Asia/Shanghai" : "America/New_York"
  const context = await browser.newContext({ baseURL, timezoneId, locale: "en-US" })
  try {
    const page = await context.newPage()
    await page.goto("/")
    await openInbox(page)
    await page.getByTestId("schedule-create").click()
    const labels = await page.evaluate((engineZone) => {
      const label = (timeZone?: string) => new Intl.DateTimeFormat("en", {
        timeZone, timeZoneName: "longGeneric",
      }).formatToParts().find((part) => part.type === "timeZoneName")?.value
      let engine: string | undefined
      try { engine = label(engineZone) } catch { engine = engineZone }
      return { engine, browser: label(), browserZone: Intl.DateTimeFormat().resolvedOptions().timeZone }
    }, timezone)
    expect(labels.browserZone).toBe(timezoneId)
    expect(labels.engine).toBeTruthy()
    expect(labels.engine).not.toBe(labels.browser)
    const time = page.getByRole("dialog", { name: "New scheduled task" }).getByLabel("Time")
    await expect(time).toHaveAccessibleDescription(labels.engine!)
    await expect(time).not.toHaveAccessibleDescription(labels.browser!)
  } finally {
    await context.close()
  }
})

test("inbox editor can move a wait onto an existing conversation", async ({ page, request }) => {
  const createdThread = await request.post("/api/threads", {
    data: { title: "Kept chat" },
  })
  expect(createdThread.ok()).toBeTruthy()
  const threadID = ((await createdThread.json()) as { thread: { id: string } }).thread.id

  await page.goto("/")
  const created = await request.post("/api/schedules", {
    data: {
      kind: "standalone",
      title: "Retarget wait",
      prompt: "Continue the wait.",
      every_s: 3600,
    },
  })
  expect(created.status()).toBe(201)
  const before = ((await created.json()) as { schedule: { id: string; next_run_at: string } }).schedule

  try {
    await openInbox(page)
    await editRow(page, scheduleRow(page, before.id))
    await page.getByRole("dialog", { name: "Edit scheduled task" }).getByRole("button", { name: "Runs in" }).click()
    const destination = page.getByRole("dialog", { name: "Runs in", exact: true })
    await destination.getByLabel("Runs in").click()
    await page.getByRole("combobox", { name: "Search chats" }).fill("Kept")
    await page.getByRole("option", { name: "Kept chat" }).click()
    await expect(destination.getByRole("button", { name: "Runs in" })).toHaveText("Kept chat")
    await expect(destination.getByRole("combobox", { name: "Project", exact: true })).toHaveCount(0)
    await destination.getByRole("button", { name: "Save changes" }).click()
    await expect(destination).toHaveCount(0)
    await expect
      .poll(async () => {
        const body = (await (await request.get(`/api/schedules/${before.id}`)).json()) as {
          schedule?: { kind?: string; thread_id?: string; next_run_at?: string; every_s?: number }
        }
        const row = body.schedule
        return (
          row?.kind === "thread" &&
          row.thread_id === threadID &&
          row.next_run_at === before.next_run_at &&
          row.every_s === 3600
        )
      })
      .toBeTruthy()
  } finally {
    expect((await request.delete(`/api/schedules/${before.id}`)).ok()).toBe(true)
  }
})

test("edit keeps a custom cron, generated name and next run on a prompt-only save", async ({ page, request }, info) => {
  await freshConversation(page)
  const currentHour = new Date().getHours()
  const originalCron = `0 ${(currentHour + 6) % 24},${(currentHour + 12) % 24} * * *`
  const created = await request.post("/api/schedules", {
    data: { kind: "standalone", prompt: "Inspect the selected inputs.", cron: originalCron },
  })
  expect(created.status()).toBe(201)
  const { schedule } = await created.json()
  const path = `/api/schedules/${schedule.id}`
  try {
    await expect.poll(async () => (await (await request.get(path)).json()).schedule.title_auto).toBe(false)
    const before = (await (await request.get(path)).json()).schedule
    await openInbox(page)
    const row = page.locator(`[data-schedule-id="${schedule.id}"]`)
    const dialog = page.getByRole("dialog", { name: "Edit scheduled task" })
    await editRow(page, row)
    await expect(dialog.getByLabel("Repeat")).toHaveText("Custom Cron")
    await expect(dialog.getByLabel("Cron")).toHaveValue(originalCron)
    await expect(dialog.getByLabel("Task")).toBeFocused()
    const save = dialog.getByRole("button", { name: "Save changes" })
    await expect(save).toBeDisabled()
    await dialog.getByLabel("Task").fill(" Check again. ")
    await page.screenshot({ path: info.outputPath("schedule-edit-custom-cron.png"), animations: "disabled" })
    const patch = page.waitForResponse((response) => response.request().method() === "PATCH" && new URL(response.url()).pathname === path)
    await save.click()
    const response = await patch
    expect(response.ok()).toBe(true)
    expect(response.request().postDataJSON()).toEqual({ prompt: "Check again." })
    await expect(dialog).toHaveCount(0)
    expect((await (await request.get(path)).json()).schedule).toMatchObject({
      title: before.title, prompt: "Check again.", cron: originalCron, next_run_at: before.next_run_at,
    })

    await editRow(page, row)
    await dialog.getByLabel("Repeat").click()
    await page.getByRole("option", { name: "Weekly", exact: true }).click()
    await dialog.getByLabel("Day of week").click()
    await page.getByRole("option", { name: "Sun", exact: true }).click()
    await dialog.getByLabel("Time").fill("23:59")
    await save.click()
    await expect(dialog).toHaveCount(0)
    const after = (await (await request.get(path)).json()).schedule
    expect(after).toMatchObject({ title: before.title, prompt: "Check again.", cron: "59 23 * * 0" })
    expect(after.next_run_at).not.toBe(before.next_run_at)
  } finally {
    expect((await request.delete(path)).ok()).toBe(true)
  }
})

for (const trigger of ["Run now", "Automatic fire"] as const) {
  test(`${trigger} accepts a text result without inventing tool activity`, async ({ page, request }, info) => {
    const created = await request.post("/api/schedules", { data: {
      kind: "standalone", title: "Completion evidence", prompt: "Check the current state.",
      ...(trigger === "Run now" ? { every_s: 3600 } : { delay_s: 30 }),
    } })
    expect(created.status()).toBe(201)
    const { schedule } = await created.json()
    try {
      await page.goto("/")
      await openInbox(page)
      const row = scheduleRow(page, schedule.id)
      let acceptedTurnID = ""
      if (trigger === "Run now") {
        const accepted = page.waitForResponse((response) => response.request().method() === "POST" && new URL(response.url()).pathname === `/api/schedules/${schedule.id}/run`)
        await (await rowMenu(page, row)).getByRole("menuitem", { name: "Run now" }).click()
        acceptedTurnID = (await (await accepted).json()).turn.id
      }
      let completed: { id: string; turn_id: string; thread_id: string; status: string; summary: string } | undefined
      await expect.poll(async () => {
        const body = await (await request.get(`/api/schedules/${schedule.id}`)).json()
        completed = body.runs[0]
        return completed?.status
      }, { timeout: 60_000 }).toBe("findings")
      const body = await (await request.get(`/api/schedules/${schedule.id}`)).json()
      expect(body.runs).toHaveLength(1)
      if (acceptedTurnID) expect(completed!.turn_id).toBe(acceptedTurnID)
      const trace = await (await request.get(`/api/trace/${completed!.turn_id}`)).json()
      expect(trace.turn).toMatchObject({
        id: completed!.turn_id, thread_id: completed!.thread_id,
        schedule_run_id: completed!.id, status: "done", final: completed!.summary,
      })
      expect(trace.turn.final.trim()).not.toBe("")
      const turns = await (await request.get(`/api/threads/${completed!.thread_id}/turns`)).json()
      expect(turns.turns).toHaveLength(1)
      const events = trace.events as Array<{ kind: string; turn_id: string; thread_id: string; agent_id?: string }>
      expect(events.every(ev => ev.turn_id === completed!.turn_id && ev.thread_id === completed!.thread_id)).toBe(true)
      expect(events.filter(ev => ["model_retry", "tool_call", "tool_result", "schedule_report", "spawned", "error"].includes(ev.kind))).toHaveLength(0)
      expect(events.filter(ev => ev.kind === "agent_message" && ev.agent_id === "manager")).toHaveLength(1)
      expect(trace.llm_calls.filter((call: { agent_id: string }) => call.agent_id === "manager")).toHaveLength(1)
      if (trigger === "Automatic fire") {
        await expect(row.getByTestId("schedule-next-run")).toHaveText("Done")
        await row.getByRole("button", { name: "Completion evidence", exact: true }).click()
      }
      const transcript = page.getByTestId("transcript")
      await expect(transcript).toContainText(trace.turn.final)
      await expect(transcript.getByTestId("assistant-message")).toHaveCount(1)
      await expect(transcript).not.toContainText("scheduled check ended without")
      await expect(transcript).not.toContainText("Continuing the scheduled check.")
      await expect(transcript).not.toContainText("Retrying after a model error.")
      await expect(transcript.getByRole("button", { name: /^report_schedule/ })).toHaveCount(0)
      await page.screenshot({ path: info.outputPath("text-result.png"), animations: "disabled" })
      await reloadOpenConversation(page)
      await expect(transcript.getByTestId("assistant-message")).toHaveCount(1)
      await expect(transcript).toContainText(trace.turn.final)
      await expect(transcript).not.toContainText("scheduled check ended without")
      await writeFile(info.outputPath("text-result-evidence.json"), JSON.stringify({ schedule, completed, trace, turns }, null, 2), { mode: 0o600 })
      if (trigger === "Automatic fire") {
        await openInbox(page)
        const finished = (await (await request.get(`/api/schedules/${schedule.id}`)).json()).schedule
        await expect(row.getByTestId("schedule-next-run")).toHaveText("Done")
        await (await rowMenu(page, row)).getByRole("menuitem", { name: "Delete task" }).click()
        await page.getByRole("dialog").getByRole("button", { name: "Delete task" }).click()
        // The PR 2 offline engine acknowledges the DELETE but retains a done
        // standalone row. PR 1 adds persistent deletion and the target projection.
        if (finished.target_thread_id) {
          await expect(row).toHaveCount(0)
        } else {
          await expect(page.getByRole("alert")).toHaveText(/did not remove the completed task/)
          await expect(row).toBeVisible()
        }
        const preserved = await request.get(`/api/threads/${completed!.thread_id}/turns`)
        expect(preserved.ok()).toBe(true)
        expect(await preserved.json()).toEqual(turns)
      }
    } finally {
      expect((await request.delete(`/api/schedules/${schedule.id}`)).ok()).toBe(true)
    }
  })
}

test("conversation rail opens the wait bound to this chat", async ({ page, request }) => {
  await freshConversation(page)
  const threadId = await page
    .locator('[data-testid="thread-row"][aria-current="true"]')
    .getAttribute("data-id")
  expect(threadId).toBeTruthy()
  const created = await request.post("/api/schedules", {
    data: {
      kind: "thread",
      thread_id: threadId,
      title: "Bound check",
      prompt: "Continue the wait.",
      every_s: 3600,
    },
  })
  expect(created.status()).toBe(201)
  const { schedule } = await created.json()
  try {
    const rail = page.getByTestId("conversation-schedules")
    await expect(rail).toBeVisible({ timeout: 15_000 })
    await rail.getByRole("button", { name: /Bound check/ }).click()
    await expect(page.getByTestId("schedule-edit-dialog")).toBeVisible()
    await expect(page.getByRole("dialog").getByLabel("Task")).toHaveValue("Continue the wait.")
  } finally {
    expect((await request.delete(`/api/schedules/${schedule.id}`)).ok()).toBe(true)
  }
})

test("completed one-shot leaves the conversation rail and remains in the task table", async ({ page, request }) => {
  await freshConversation(page)
  const threadId = await page
    .locator('[data-testid="thread-row"][aria-current="true"]')
    .getAttribute("data-id")
  expect(threadId).toBeTruthy()
  const created = await request.post("/api/schedules", { data: {
    kind: "thread", thread_id: threadId, title: "One-shot check",
    prompt: "Check the current state.", delay_s: 3600,
  } })
  expect(created.status()).toBe(201)
  const { schedule } = await created.json()
  try {
    const rail = page.getByTestId("conversation-schedules")
    await expect(rail).toContainText("One-shot check")
    expect((await request.patch(`/api/schedules/${schedule.id}`, {
      data: { status: "paused" },
    })).ok()).toBe(true)
    await expect(rail).toContainText("Paused")
    await expect(rail).not.toContainText("Next run now")
    expect((await request.patch(`/api/schedules/${schedule.id}`, {
      data: { status: "active" },
    })).ok()).toBe(true)
    await page.getByTestId("schedule-banner").getByRole("button", { name: "Run now" }).click()
    await expect.poll(async () => {
      const body = await (await request.get(`/api/schedules/${schedule.id}`)).json()
      return [body.schedule.status, body.runs[0]?.status]
    }).toEqual(["done", "findings"])
    await expect(rail).toHaveCount(0)
    await waitForIdle(page)

    // A reload must derive the same view from persisted history, rather than
    // only hiding a row locally when the terminal event arrives.
    await page.reload()
    const row = await revealThread(page, threadId!)
    await row.getByTestId("row-label").click()
    await expect(page.getByTestId("composer-input")).toBeVisible()
    await expect(page.getByTestId("conversation-schedules")).toHaveCount(0)
    await openInbox(page)
    const completed = page.getByTestId("schedule-row").filter({ hasText: "One-shot check" })
    await expect(completed).toContainText("Done")
    await expect(completed).not.toContainText("Next run now")
    await editRow(page, completed)
    const details = page.getByRole("dialog", { name: "One-shot check", exact: true })
    await expect(details.getByText("Runs in", { exact: true })).toBeVisible()
    await expect(details.getByRole("button", { name: "Runs in" })).toHaveCount(0)
    await expect(details.getByRole("button", { name: "Save changes" })).toHaveCount(0)
  } finally {
    expect((await request.delete(`/api/schedules/${schedule.id}`)).ok()).toBe(true)
  }
})

test("standalone findings reuse a project row with links to the task and its origin", async ({ page, request }, info) => {
  const createdProject = await request.post("/api/projects", { data: { name: "Schedule provenance project" } })
  expect(createdProject.status()).toBe(201)
  const { project } = await createdProject.json()
  const createdOrigin = await request.post("/api/threads", { data: { title: "Original conversation", project_id: project.id } })
  expect(createdOrigin.status()).toBe(201)
  const { thread: origin } = await createdOrigin.json()
  const createdSchedule = await request.post("/api/schedules", {
    data: {
      kind: "standalone", title: "Project monitor", prompt: "Check for changes.",
      origin_thread_id: origin.id, project_id: project.id, every_s: 3600,
    },
  })
  expect(createdSchedule.status()).toBe(201)
  const { schedule } = await createdSchedule.json()
  const schedulePath = `/api/schedules/${schedule.id}`
  try {
    const fire = async (count: number) => {
      const started = await request.post(`${schedulePath}/run`)
      expect(started.status()).toBe(202)
      await expect.poll(async () => {
        const { runs } = await (await request.get(schedulePath)).json()
        return runs.filter((run: { status: string }) => run.status === "findings").length
      }).toBe(count)
      const { turn } = await started.json()
      return turn
    }
    const first = await fire(1)
    const second = await fire(2)
    expect(second.thread_id).toBe(first.thread_id)
    expect(second.id).not.toBe(first.id)

    const { threads } = await (await request.get(`/api/threads?project=${project.id}`)).json()
    expect(threads.map((thread: { id: string }) => thread.id).sort()).toEqual([first.thread_id, origin.id].sort())
    const { runs } = await (await request.get(schedulePath)).json()
    expect(runs.map((run: { turn_id: string; unread: boolean }) => [run.turn_id, run.unread])).toEqual([
      [first.id, true], [second.id, true],
    ])
    for (const turn of [first, second]) {
      const trace = await request.get(`/api/trace/${turn.id}`)
      expect(trace.ok()).toBe(true)
      expect((await trace.json()).turn.thread_id).toBe(first.thread_id)
    }

    // Project PR 1's wire fields while the PR 2 engine stores the runs and read receipts.
    await page.route(/\/api\/schedules(?:\/[^/?]+)?$/, async (route) => {
      const response = await route.fetch()
      const body = await response.json()
      const row = body.schedule ?? body.schedules?.find((item: { id: string }) => item.id === schedule.id)
      if (row?.id === schedule.id) {
        row.target_thread_id = first.thread_id
        row.running = false
      }
      await route.fulfill({ response, json: body })
    })
    await page.goto("/")
    await page.getByTestId("dest-projects").click()
    const projectRow = page.getByRole("button", { name: project.name, exact: true })
    const result = page.locator(`[data-testid="thread-row"][data-id="${first.thread_id}"]`)
    if (!(await result.isVisible())) await projectRow.click()
    await expect(result).toBeVisible()
    await expect(result).toContainText("Project monitor")
    await expect(result).not.toContainText(schedule.id)
    await expect(result).not.toContainText("Scheduled result")
    await expect(result).not.toContainText("Source ·")
    await page.getByRole("button", { name: "Original conversation", exact: true }).hover()
    await page.screenshot({ path: info.outputPath("scheduled-result-project-row.png"), animations: "disabled" })

    await openInbox(page)
    await scheduleRow(page, schedule.id).getByRole("button", { name: "Project monitor", exact: true }).click()
    await expect(page.getByTestId("thread-title")).toHaveText("Project monitor")
    await expect(page.getByTestId("schedule-notice")).toHaveCount(2)
    await expect(page.getByTestId("user-message")).toHaveCount(0)
    await expect(result).toHaveAttribute("aria-current", "true")
    await expect.poll(async () => {
      const { runs } = await (await request.get(schedulePath)).json()
      return runs.every((run: { unread: boolean }) => !run.unread)
    }).toBe(true)
  } finally {
    expect((await request.delete(schedulePath)).ok()).toBe(true)
  }
})

test("Scheduled shares the scrollable Conversation sidebar at the same viewport", async ({ page, request }, info) => {
  await page.setViewportSize({ width: 1280, height: 470 })
  const threadIds: string[] = []
  const titles = Array.from({ length: 16 }, (_, index) => `Conversation for schedule layout ${index + 1}`)
  titles.push("A long conversation title that has to fit on one row and keep the trailing action reachable")
  try {
    for (const title of titles) {
      const seed = await request.post("/api/threads", { data: { title } })
      expect(seed.status()).toBe(201)
      threadIds.push((await seed.json()).thread.id)
    }
    await page.goto("/")
    await openConversationList(page)
    await page.getByTestId("dest-chats").click()
    const section = page.getByTestId("recents-list")
    await section.getByTestId("sidebar-show-more").click()
    const longRow = page.locator(`[data-testid="thread-row"][data-id="${threadIds.at(-1)}"]`)
    await longRow.getByTestId("row-label").click()
    await expect(longRow).toHaveAttribute("aria-current", "true")
    const layout = () => scheduleSidebarLayout(section, threadIds)

    const scroll = section.locator("..")
    await scroll.evaluate((node) => { node.scrollTop = 180 })
    const chats = await layout()
    expect(chats.rows).toHaveLength(threadIds.length)
    expect(chats.xOverflow).toBe(0)
    expect(chats.yOverflow).toBeGreaterThan(0)
    expect(chats.scrollTop).toBeGreaterThan(0)
    expect(chats.rows.find((row) => row.id === threadIds.at(-1))?.truncated).toBe(true)
    for (const [index, row] of chats.rows.entries()) {
      expect(row.label.x + row.label.width).toBeLessThanOrEqual(row.action.x)
      const next = chats.rows[index + 1]
      if (next) expect(row.bounds.y + row.bounds.height).toBeLessThanOrEqual(next.bounds.y)
    }
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "sidebar-conversations.png"), animations: "disabled" })
    await openInbox(page)
    await expect(section.locator('[aria-current="true"]')).toHaveCount(0)
    expect(await layout()).toEqual(chats)
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "sidebar-scheduled.png"), animations: "disabled" })
    await scroll.evaluate((node) => { node.scrollTop = node.scrollHeight })
    expect((await layout()).scrollTop).toBeGreaterThan(chats.scrollTop)
    const target = page.locator(`[data-testid="thread-row"][data-id="${threadIds[0]}"]`)
    await target.hover()
    await target.getByRole("button", { name: "More" }).click()
    await page.getByRole("menuitem", { name: "Rename" }).click()
    const rename = section.getByRole("textbox")
    await expect(rename).toBeFocused()
    await rename.fill("Unsaved conversation title")
    await rename.press("Escape")
    await expect(page.getByTestId("schedule-page")).toBeVisible()
    await expect(target.getByTestId("row-label")).toHaveText(titles[0])
    await target.getByTestId("row-label").click()
    await expect(page.getByTestId("schedule-page")).toHaveCount(0)
    await expect(target).toHaveAttribute("aria-current", "true")

    await openInbox(page)
    let creates = 0
    page.on("request", (req) => {
      if (req.method() === "POST" && new URL(req.url()).pathname === "/api/threads") creates++
    })
    await section.getByTestId("recents-new").click()
    await expect(page.getByTestId("schedule-page")).toHaveCount(0)
    await expect(page.getByTestId("composer-input")).toBeEnabled()
    await expect(section.locator('[aria-current="true"]')).toHaveCount(0)
    expect(creates).toBe(0)
  } finally {
    for (const id of threadIds) expect((await request.delete(`/api/threads/${id}`)).ok()).toBe(true)
  }
})

test("the task table and actions remain legible in Chinese, dark mode and narrow layouts", async ({ page, request }, info) => {
  const taskIDs: string[] = []
  const { settings } = await (await request.get("/api/settings")).json()
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" })
  await page.addInitScript(() => {
    localStorage.setItem("zwai.theme", "system")
    localStorage.setItem("zwai.sidebar.width", "480")
  })
  await page.goto("/")
  const originalLocale = await page.evaluate(() => localStorage.getItem("zwai.locale"))
  try {
    const localized = await request.put("/api/settings", { data: { ui: { locale: "zh", palette: "fofa" } } })
    expect(localized.ok()).toBe(true)
    for (const { title, cron, paused } of [
      { title: "每周汇总发布进展", cron: "25 10 * * 3", paused: false },
      { title: "整理待处理的反馈和后续事项", cron: "40 16 * * 1-5", paused: true },
    ]) {
      const response = await request.post("/api/schedules", { data: { kind: "standalone", title, prompt: title, cron } })
      expect(response.status()).toBe(201)
      const { schedule } = await response.json()
      taskIDs.push(schedule.id)
      if (paused) expect((await request.patch(`/api/schedules/${schedule.id}`, { data: { status: "paused" } })).ok()).toBe(true)
    }
    await page.reload()
    await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    await openInbox(page)
    const table = page.getByRole("table", { name: "定时任务" })
    for (const label of ["任务名称", "执行计划", "下次执行", "启用", "操作"]) {
      await expect(table.getByRole("columnheader", { name: label })).toHaveCount(1)
    }
    await expect(page.getByTestId("titlebar-leading")).toHaveCSS("width", "480px")
    await expect(page.getByTestId("schedule-create")).toHaveText("新建任务")
    const enabled = scheduleRow(page, taskIDs[0])
    await expect(enabled.getByText("已启用")).toBeVisible()
    await expect(scheduleRow(page, taskIDs[1]).getByTestId("schedule-next-run")).toHaveText("已暂停")
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-light.png"), animations: "disabled" })
    const trigger = enabled.getByRole("button", { name: "每周汇总发布进展的操作" })
    await trigger.click()
    for (const label of ["立即运行", "编辑任务", "删除任务"]) {
      await expect(page.getByRole("menuitem", { name: label })).toBeVisible()
    }
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-actions.png"), animations: "disabled" })
    await page.keyboard.press("Escape")
    await expect(page.getByRole("menu")).toHaveCount(0)
    await page.emulateMedia({ colorScheme: "dark" })
    await expect(page.locator("html")).toHaveClass(/dark/)
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-dark.png"), animations: "disabled" })

    await page.setViewportSize({ width: 380, height: 680 })
    await page.emulateMedia({ colorScheme: "light" })
    await expect(page.locator("html")).not.toHaveClass(/dark/)
    const sidebarToggle = page.locator("[data-sidebar-toggle]")
    await expect(sidebarToggle).toHaveAttribute("aria-expanded", "false")
    await sidebarToggle.click()
    await expect(sidebarToggle).toHaveAttribute("aria-expanded", "true")
    const create = page.getByTestId("schedule-create")
    await expect(create).toBeInViewport({ ratio: 1 })
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-narrow-expanded.png"), animations: "disabled" })
    await create.click()
    await expect(page.getByTestId("schedule-create-dialog")).toBeVisible()
    await page.keyboard.press("Escape")
    await sidebarToggle.click()
    const scroller = page.getByTestId("schedule-table-scroll")
    expect(await scroller.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(380)
    await expect(page.getByTestId("schedule-create")).toBeInViewport()
    await expect(enabled.getByRole("button", { name: "每周汇总发布进展", exact: true })).toBeInViewport()
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-narrow.png"), animations: "disabled" })
    await scroller.press("ArrowRight")
    await expect.poll(() => scroller.evaluate((node) => node.scrollLeft)).toBeGreaterThan(0)
    await scroller.evaluate((node) => { node.scrollLeft = node.scrollWidth })
    await expect(enabled.getByRole("switch")).toBeInViewport()
    await expect(trigger).toBeInViewport()
    await trigger.click()
    await expect(page.getByRole("menuitem", { name: "编辑任务" })).toBeInViewport()
    await page.screenshot({ path: info.outputPath("schedule-page-evidence", "schedule-page-narrow-actions.png"), animations: "disabled" })
  } finally {
    for (const id of taskIDs) expect((await request.delete(`/api/schedules/${id}`)).ok()).toBe(true)
    const restored = await request.put("/api/settings", { data: { ui: { locale: settings.ui.locale, palette: settings.ui.palette } } })
    expect(restored.ok()).toBe(true)
    await page.reload()
    await page.evaluate((previous) => {
      if (previous === null) localStorage.removeItem("zwai.locale")
      else localStorage.setItem("zwai.locale", previous)
    }, originalLocale)
  }
})
