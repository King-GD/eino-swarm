import { activateComposer } from "./composer-controls"
import { expect, test, type Page } from "@playwright/test"

/** The inbox and a conversation against the scripted host. `tick=0` plays a
 *  turn as fast as the browser will paint it; the product path is the same
 *  screens over a real link. */
const WALKTHROUGH = "/?mock=1&tick=0"

test("phone shows the worker timeout limit without keeping a failed task running", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&history=timeout")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  await expect(page.getByTestId("transcript")).toContainText("3 consecutive watchdog timeouts")
  await expect(page.getByTestId("transcript")).toContainText("recurring check is paused")
  await expect(page.getByRole("button", { name: "停止" })).toHaveCount(0)
  await page.screenshot({ path: "test-results/worker-timeout-paused.png" })
})


test("an idle phone conversation shows peer provenance without starting another turn", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&history=peers")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  await expect(page.getByTestId("transcript")).toContainText("协作任务 peer-task：Peer coordination request.")
  await expect(page.getByRole("button", { name: "停止" })).toHaveCount(0)
  await page.screenshot({ path: "test-results/peer-task-source.png" })
})

test("a quiet scheduled check leaves one incoming peer notice on screen", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&history=quiet-peers")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("协作任务 peer-task：Peer coordination request.", { exact: true })).toBeVisible()
  await expect(transcript).not.toContainText("report_schedule")
  await expect(page.getByRole("button", { name: "停止" })).toHaveCount(0)
})

test("scheduled results stay separated by their completion timestamps on the phone", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto("/?mock=1&tick=0&history=turns")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  const transcript = page.getByTestId("transcript")
  const boundaries = transcript.getByTestId("turn-boundary")
  await expect(boundaries).toHaveCount(2)
  await expect(transcript).not.toContainText("This turn is a scheduled check.")
  expect(await boundaries.locator("time").evaluateAll((times) => times.map((time) => time.getAttribute("datetime"))))
    .toEqual(["2026-10-08T01:01:02Z", "2026-10-08T02:03:04Z"])
  await expect(transcript).toContainText("First completed run")
  await expect(transcript).toContainText("Second completed run")
})

test("phone opens the latest answer past hidden background events without Earlier", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto("/?mock=1&tick=0&history=hidden")
  const transcript = page.getByTestId("transcript")
  await expect(transcript).toContainText("Earlier answer")
  await expect(transcript).not.toContainText("这一轮暂无可显示消息")
  await expect(page.locator("form").getByRole("button", { name: "停止", exact: true })).toBeVisible()
  await page.getByRole("button", { name: "返回", exact: true }).click()
  const sameThread = page.getByTestId("project-stack").getByRole("button", { name: "打开 Trim the layout pass", exact: true })
  await expect(sameThread).toHaveCount(1)
  await sameThread.click()
  await expect(transcript).toContainText("Earlier answer")
  await expect(transcript).not.toContainText("这一轮暂无可显示消息")
  await expect(page.locator("form").getByRole("button", { name: "停止", exact: true })).toBeVisible()
})

test("a phone lists PC outputs and previews a file without leaving the conversation", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 })
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "产出物" }).click()
  await expect(page.getByRole("button", { name: "outputs" })).toBeVisible()
  await expect(page.getByRole("button", { name: "report.md" })).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320)
  await page.getByRole("button", { name: "outputs" }).click()
  await expect(page.getByRole("button", { name: "report.md" })).toBeVisible()
  await page.getByRole("button", { name: "report.md" }).click()
  await expect(page.getByTestId("phone-file-preview")).toContainText("Verified output")
  await expect(page.getByRole("heading", { name: "Verified output", level: 1 })).toBeVisible()
  await expect(page.getByTestId("phone-file-preview").locator("blockquote")).toHaveText("A finding")
  await expect(page.getByTestId("phone-file-preview").locator("li")).toHaveText("First result")
  await page.screenshot({ path: "test-results/outputs-markdown.png" })
  await page.getByRole("button", { name: "返回列表" }).click()
  await page.getByRole("button", { name: "sample.go" }).click()
  const code = page.getByTestId("phone-file-preview").locator("pre")
  await expect(code).toHaveText('package main\n\nconst value = "hello"\n')
  await expect(code.locator(".text-syntax-keyword")).toHaveCount(2)
  expect(await code.locator(".text-syntax-keyword").first().evaluate((el) => getComputedStyle(el).color))
    .not.toBe(await code.evaluate((el) => getComputedStyle(el).color))
  await page.screenshot({ path: "test-results/outputs-code-light.png" })
  await page.evaluate(() => document.documentElement.classList.add("dark"))
  expect(await code.locator(".text-syntax-keyword").first().evaluate((el) => getComputedStyle(el).color))
    .not.toBe(await code.evaluate((el) => getComputedStyle(el).color))
  await page.screenshot({ path: "test-results/outputs-code-dark.png" })
  await page.getByRole("button", { name: "返回列表" }).click()
  await expect(page.getByTestId("phone-file-browser")).toBeVisible()
  await page.evaluate(() => (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())
  await expect(page.getByRole("button", { name: "产出物" })).toBeVisible()
})

test("a waiting phone stays within its viewport when the message field is focused", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Watch the nightly export$/ }).first().click()
  const message = page.getByRole("textbox", { name: "消息", exact: true })
  // iOS zooms a focused text field below 16px, moving the header beneath the
  // status bar and clipping the right edge even after the keyboard closes.
  expect(await message.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16)
  await message.focus()
  const banner = page.getByTestId("schedule-banner")
  await expect(banner).toBeVisible()
  await expect.poll(async () => (await banner.boundingBox())!.x).toBe(0)
  for (const width of [320, 375, 402]) {
    await page.setViewportSize({ width, height: 812 })
    for (const name of ["立即运行", "取消等待"]) {
      const box = await banner.getByRole("button", { name }).boundingBox()
      expect(box).not.toBeNull()
      expect(box!.x).toBeGreaterThanOrEqual(0)
      expect(box!.x + box!.width).toBeLessThanOrEqual(width)
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
  }
})

test("switching PCs stays on the selected inbox instead of opening its latest conversation", async ({ page }) => {
  await page.addInitScript(() => {
    const link = (fingerprint: string, label: string) => ({
      hubURL: "http://127.0.0.1:0", ticket: "mock", hostPub: "A".repeat(43),
      sessionID: "ab".repeat(16), fingerprint, label,
    })
    localStorage.setItem("zwai.remote.links", JSON.stringify([
      link("walkthrough", "Walkthrough PC"), link("another", "Another PC"),
    ]))
    localStorage.setItem("zwai.remote.active", "walkthrough")
  })
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("tab", { name: "Another PC" }).click()
  await expect(page.getByRole("tablist")).toBeVisible()
  await expect(page.getByTestId("transcript")).toHaveCount(0)
})

test("phone model chooser uses the app type scale and keeps long names on screen", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 812 })
  await page.addInitScript(() => {
    localStorage.setItem("zwai.phone.providers", JSON.stringify([{
      id: "p-test", label: "Demo", baseURL: "https://endpoint.invalid/v1",
      apiKey: "", api: "chat", model: "small",
      catalog: ["small", "a-very-long-model-name-that-must-wrap-inside-the-phone"],
      timeoutSeconds: 300,
    }]))
  })
  await page.goto("/")
  await activateComposer(page)
  await page.getByRole("button", { name: "模型" }).tap()
  const picker = page.getByRole("dialog", { name: "模型" })
  await expect(picker).toBeVisible()
  const longName = picker.getByRole("radio", { name: "a-very-long-model-name-that-must-wrap-inside-the-phone" })
  await expect(longName).toHaveCSS("font-size", "14px")
  await expect(longName).toBeInViewport()
  await longName.click()
  await expect(picker).toHaveCount(0)
  await activateComposer(page)
  const model = page.getByRole("button", { name: "模型" })
  await expect(model).toHaveAccessibleDescription(/a-very-long-model-name/)
  const label = model.getByText("a-very-long-model-name-that-must-wrap-inside-the-phone", { exact: true })
  const size = await label.evaluate((node) => ({ full: node.scrollWidth, visible: node.clientWidth }))
  expect(size.visible).toBeGreaterThan(32)
  expect(size.visible).toBeLessThan(size.full)
  await expect(page.getByTestId("message-composer").getByRole("button", { name: "发送", exact: true })).toBeInViewport()
})

test("worker activity opens in its own phone view without becoming a manager answer", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&agents=1")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  const transcript = page.getByTestId("transcript")
  await expect(transcript).toContainText("Here is what changed:")
  await expect(transcript).not.toContainText("worker answer")
  await page.getByRole("button", { name: "子 Agent (0)" }).click()
  const finished = page.getByRole("heading", { name: "已结束 (1)" })
  await expect(finished).toBeVisible()
  expect((await finished.boundingBox())?.y).toBeLessThan(200)
  await expect(page.getByTestId("agent-roster")).toContainText("reader")
  await page.getByTestId("agent-roster").getByRole("button").click()
  await expect(transcript).toContainText("worker answer")
  await expect(transcript).not.toContainText("Here is what changed:")
  await page.getByRole("button", { name: "返回" }).click()
  await expect(page.getByTestId("agent-roster")).toBeVisible()
  await page.getByTestId("agent-roster").getByRole("button").click()
  expect(await page.evaluate(() => (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())).toBe(true)
  await expect(page.getByTestId("agent-roster")).toBeVisible()
  expect(await page.evaluate(() => (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())).toBe(true)
  await expect(page.getByRole("button", { name: "子 Agent (0)" })).toBeVisible()
  expect(await page.evaluate(() => (window as Window & { __zwaiAndroidBack?: () => boolean }).__zwaiAndroidBack?.())).toBe(true)
  await expect(page.getByRole("button", { name: /^打开 Sweep the unused exports$/ })).toBeVisible()
})

test("phone send defaults to queue and the selected row can interrupt this turn", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&queue=1")
  const queue = page.getByTestId("followup-queue")
  await expect(queue).toContainText("first waiting message")
  await expect(queue).toContainText("second waiting message")

  const input = page.getByLabel("消息", { exact: true })
  await input.fill("a new message for the next turn")
  await page.getByRole("button", { name: "跟进", exact: true }).click()
  await expect(queue).toContainText("a new message for the next turn")
  await input.fill("a correction at the next model call")
  await page.getByRole("button", { name: "发送方式", exact: true }).click()
  await page.getByRole("menuitem", { name: "插入本轮", exact: true }).click()
  const transcript = page.getByTestId("transcript")
  await expect(transcript).toContainText("a correction at the next model call")
  await expect(transcript).toContainText("等待插入")
  await queue.getByRole("button", { name: "second waiting message 的发送选项" }).click()
  await page.getByRole("menuitem", { name: "中断并插入", exact: true }).click()

  await expect(queue).toContainText("first waiting message")
  await expect(queue).not.toContainText("second waiting message")
  await expect(transcript).toContainText("second waiting message")
  await expect(transcript).toContainText("已送入模型")
  await expect(page.getByText("服务端拒绝了这次请求", { exact: false })).toHaveCount(0)
})

test("selected answer text becomes a removable quote in the next phone message", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await page.getByRole("textbox", { name: "消息", exact: true }).fill("show result")
  await page.getByRole("button", { name: "跟进" }).click()
  const source = page.getByTestId("transcript").getByText("Here is what changed:")
  await expect(source).toBeVisible()
  await source.evaluate((element) => {
    const range = document.createRange()
    range.selectNodeContents(element)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  })
  await page.getByRole("button", { name: "加入对话" }).click()
  await expect(page.getByTestId("quote-comment-sheet")).toContainText("Here is what changed:")
  const noteInput = page.getByTestId("selection-note-input")
  expect(await noteInput.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16)
  await noteInput.fill(Array(8).fill("请展开说明原因").join("\n"))
  await page.getByTestId("selection-note-confirm").click()
  await expect(page.getByTestId("quote-chip")).toContainText("1 条引用")
  await page.getByRole("textbox", { name: "消息", exact: true }).fill("解释这一句")
  await page.getByRole("button", { name: /^(跟进|发送)$/ }).click()
  const sentChip = page.getByTestId("quoted-message-chip").last()
  await sentChip.click()
  await expect(page.getByTestId("quoted-message-popover")).toContainText("Here is what changed:")
  await expect(page.getByTestId("quoted-message-popover")).toContainText("请展开说明原因")
  await expect(page.getByTestId("transcript")).toContainText("解释这一句")
  await expect(page.getByTestId("quote-drafts")).toHaveCount(0)
  await page.getByTestId("quoted-message-popover").getByText("Here is what changed:", { exact: true }).evaluate(element => {
    window.getSelection()?.selectAllChildren(element)
    document.dispatchEvent(new Event("selectionchange"))
  })
  await page.getByRole("button", { name: "加入对话" }).click({ timeout: 5000 })
  await expect(page.getByTestId("quote-comment-sheet")).toContainText("Here is what changed:")
})

test("Add to chat stays beside a phone selection below the native text menu", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto(WALKTHROUGH)
  await page.getByRole("textbox", { name: "消息", exact: true }).fill("show result")
  await page.getByRole("button", { name: "跟进" }).click()
  const source = page.getByTestId("transcript").getByText("Here is what changed:")
  await source.scrollIntoViewIfNeeded()
  await source.evaluate((element) => {
    element.scrollIntoView({ block: "center" })
    const range = document.createRange()
    range.selectNodeContents(element)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  })

  const selection = await page.evaluate(() => {
    const range = window.getSelection()?.getRangeAt(0)
    const rect = range?.getBoundingClientRect()
    return rect ? { bottom: rect.bottom, center: rect.left + rect.width / 2 } : null
  })
  expect(selection).not.toBeNull()
  const action = await page.getByRole("button", { name: "加入对话" }).boundingBox()
  expect(action).not.toBeNull()
  // The native Copy/Select toolbar owns the space above the highlight.
  expect(action!.y - selection!.bottom).toBeGreaterThanOrEqual(56)
  expect(action!.y - selection!.bottom).toBeLessThanOrEqual(80)
  expect(Math.abs(action!.x + action!.width / 2 - selection!.center)).toBeLessThanOrEqual(96)
  expect(action!.x).toBeGreaterThanOrEqual(8)
  expect(action!.x + action!.width).toBeLessThanOrEqual(367)
})

test("Add to chat gets its own row below a bottom transcript selection", async ({ page }) => {
  // Keep this transcript overflowing: a taller viewport legitimately has
  // enough space for the floating toolbar below the selected paragraph.
  await page.setViewportSize({ width: 375, height: 560 })
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: /^打开 Sweep the unused exports$/ }).click()
  await page.locator(".screen-push").evaluate((el) => Promise.all(el.getAnimations().map((animation) => animation.finished)))
  const source = page.getByTestId("transcript").getByText("Run npm test to see it green.")
  await source.evaluate((element) => {
    element.scrollIntoView({ block: "end" })
    const range = document.createRange()
    range.selectNodeContents(element)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  })
  const selection = await page.evaluate(() => {
    const rects = window.getSelection()?.getRangeAt(0).getClientRects()
    const rect = rects?.item(rects.length - 1)
    return rect ? { left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom } : null
  })
  const action = await page.getByRole("button", { name: "加入对话" }).boundingBox()
  expect(selection).not.toBeNull()
  expect(action).not.toBeNull()
  expect(action!.y - selection!.bottom).toBeGreaterThanOrEqual(6)
  // Copy controls and the durable completion timestamp belong to the
  // transcript too. The separate action row follows that whole viewport;
  // a fixed text-to-button gap mistakes this metadata for misplaced chrome.
  const transcript = await page.getByTestId("transcript").boundingBox()
  expect(transcript).not.toBeNull()
  const rowGap = action!.y - (transcript!.y + transcript!.height)
  expect(rowGap).toBeGreaterThanOrEqual(0)
  expect(rowGap).toBeLessThanOrEqual(8)
  expect(action!.x + action!.width).toBeLessThanOrEqual(367)
})

async function backToInbox(page: Page) {
  await page.getByRole("button", { name: "返回" }).click()
  await expect(page.getByRole("tablist", { name: "电脑" })).toBeVisible()
}

test("the inbox separates live work from recents and says how old a row is", async ({
  page,
}) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)

  await expect(page.getByRole("tab", { name: /Walkthrough PC/ })).toBeVisible()
  await expect(page.getByText("进行中", { exact: true }).first()).toBeVisible()

  // Running is happening now, so it carries no age; a wait does. The same
  // row also sits under its project. Recents still does not repeat it.
  const live = page.getByRole("button", { name: /^打开 Trim the layout pass$/ })
  await expect(live).toHaveCount(2)
  await expect(live.nth(0).getByTestId("row-state")).toHaveAttribute("data-state", "running")
  await expect(live.nth(1).getByTestId("row-state")).toHaveAttribute("data-state", "running")
  await expect(live.nth(0)).not.toContainText("前")
  await expect(live.nth(1)).not.toContainText("前")
  const parked = page.getByRole("button", { name: /^打开 Watch the nightly export$/ })
  await expect(parked).toHaveCount(2)
  await expect(parked.nth(0).getByTestId("row-state")).toHaveAttribute("data-state", "waiting")
  await expect(parked.nth(1).getByTestId("row-state")).toHaveAttribute("data-state", "waiting")
  // A parked wait has no live action; its own summary is what the row says.
  await expect(parked.nth(0)).toContainText("Checking again after the next run")
  await expect(parked.nth(0)).toContainText("前")
  await expect(parked.nth(1)).toContainText("Checking again after the next run")

  const idle = page.getByRole("button", { name: /^打开 Sweep the unused exports$/ })
  await expect(idle.getByTestId("row-state")).toHaveCount(0)
  await expect(idle).toContainText("分钟前")
})

test("a turn plays into the transcript and folds its work behind the answer", async ({
  page,
}) => {
  await page.goto(WALKTHROUGH)
  const box = page.getByRole("textbox", { name: "消息", exact: true })
  await expect(box).toBeVisible()

  await box.fill("walk the transcript")
  await page.getByRole("button", { name: "跟进" }).click()

  const transcript = page.getByTestId("transcript")
  await expect(transcript.getByText("walk the transcript")).toBeVisible()
  await expect(transcript.getByText("Here is what changed:")).toBeVisible()
  await expect(transcript.getByTestId("phone-chart")).toBeVisible()
  await transcript.getByRole("tab", { name: "表格" }).click()
  await expect(transcript.getByRole("table", { name: "Counts" })).toBeVisible()

  // Tools do not each get a chat row; they collapse behind one fold.
  await expect(transcript.getByTestId("work-fold").last()).toContainText("2 个工具")
  await expect(transcript.getByText("npm test -- layout")).toHaveCount(0)
  await transcript.getByTestId("work-fold").last().click()
  await expect(transcript.getByText("exec").first()).toBeVisible()

  // The turn is over, so the composer returns to Send.
  await expect(page.getByRole("button", { name: "停止" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "发送" })).toBeVisible()
})

test("a phone conversation renders a gradient under its line chart", async ({ page }, info) => {
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByRole("button", { name: "打开 Sweep the unused exports", exact: true }).click()
  const line = { type: "line", title: "Trend fixture", points: [{ label: "a", value: 4 }, { label: "b", value: 11 }, { label: "c", value: 8 }] }
  await page.getByLabel("消息", { exact: true }).fill("```chart\n" + JSON.stringify(line) + "\n```")
  await page.locator("form").getByRole("button", { name: "发送", exact: true }).click()
  const chart = page.getByRole("figure", { name: line.title })
  await expect(chart).toBeVisible()
  const plot = chart.getByTestId("phone-chart-plot")
  const gradient = plot.locator("linearGradient")
  const id = await gradient.getAttribute("id")
  expect(id).toBeTruthy()
  await expect(plot.locator("path")).toHaveAttribute("fill", `url(#${id})`)
  await expect(gradient.locator('stop[offset="1"]')).toHaveAttribute("stop-opacity", "0")
  await chart.screenshot({ path: info.outputPath("phone-line-gradient.png") })
})

test("a short conversation sits on the composer instead of under a blank screen", async ({
  page,
}) => {
  await page.goto(WALKTHROUGH)
  const transcript = page.getByTestId("transcript")
  await expect(transcript).toBeVisible()

  const gap = await transcript.evaluate((el) => {
    const column = el.firstElementChild as HTMLElement
    return column.getBoundingClientRect().bottom - el.getBoundingClientRect().bottom
  })
  expect(Math.abs(gap)).toBeLessThan(24)
})

// The inbox is for reading what runs; starting is a screen that asks which
// PC and which project first.
test("new chat keeps the project row and the message box inside a narrow screen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 568 })
  await page.goto(WALKTHROUGH)
  await backToInbox(page)
  await page.getByTestId("new-chat").click()
  // The screen slides in. Measuring during that slide reports a column
  // that has not yet landed.
  await page.locator(".screen-push").evaluate((el) =>
    Promise.all(el.getAnimations().map((a) => a.finished)),
  )

  await activateComposer(page)
  const width = page.viewportSize()?.width ?? 0
  // The column used to size itself to the chips and the model row, so both
  // ran past a narrow phone.
  for (const locator of [
    page.locator("main"),
    page.getByRole("radiogroup", { name: "项目" }),
    page.getByLabel("新消息"),
    page.getByLabel("模型"),
  ]) {
    const box = await locator.boundingBox()
    expect(box).toBeTruthy()
    expect(box!.x).toBeGreaterThanOrEqual(-1)
    expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1)
  }
})

test("New chat picks a PC and a project, then opens what it started", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)
  await expect(page.getByLabel("新消息")).toHaveCount(0)

  await page.getByTestId("new-chat").click()
  await expect(page.getByRole("radiogroup", { name: "电脑" }).getByRole("radio")).toHaveCount(1)
  await page.getByRole("radio", { name: "Field notes" }).click()
  await page.getByLabel("新消息").fill("a fresh one")
  await page.getByRole("button", { name: "开始" }).click()

  await expect(page.getByRole("heading", { name: "a fresh one" })).toBeVisible()
  await expect(page.getByTestId("transcript").getByText("Here is what changed:")).toBeVisible()
})

test("a project row opens new chat already in that project", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)
  const startHere = page.getByRole("button", { name: "在Field notes新建对话" })
  await expect(startHere).toHaveText("")
  await startHere.click()
  await expect(page.getByRole("radio", { name: "Field notes" })).toBeChecked()
  await expect(page.getByRole("radio", { name: "默认" })).not.toBeChecked()
})

test("a project folds and the live row under it stays in progress", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)

  const folder = page.getByRole("button", { name: "Platform", exact: true })
  await expect(folder).toHaveAttribute("aria-expanded", "true")
  await folder.click()
  await expect(folder).toHaveAttribute("aria-expanded", "false")
  await expect(page.getByRole("button", { name: /^打开 Sweep the unused exports$/ })).toHaveCount(0)
  await expect(page.getByRole("button", { name: /^打开 Trim the layout pass$/ })).toHaveCount(1)
  await expect(page.getByRole("button", { name: "在Platform新建对话" })).toBeVisible()
  await expect(page.getByRole("button", { name: /^打开 Summarise this week$/ })).toBeVisible()

  await folder.click()
  await expect(page.getByRole("button", { name: /^打开 Sweep the unused exports$/ })).toBeVisible()
  await expect(page.getByRole("button", { name: /^打开 Trim the layout pass$/ })).toHaveCount(2)
})

test("search narrows the inbox to the row that was typed", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)

  await page.getByLabel("搜索对话").fill("nightly")
  await expect(page.getByRole("button", { name: /^打开 Watch the nightly export$/ })).toHaveCount(2)
  await expect(page.getByRole("button", { name: /^打开 Trim the layout pass$/ })).toHaveCount(0)

  await page.getByRole("button", { name: "清除搜索" }).click()
  await expect(page.getByRole("button", { name: /^打开 Trim the layout pass$/ })).toHaveCount(2)
})

// An In progress row is not always a turn. A wait opens onto its own
// controls; Stop there would abort nothing. (The one-frame stub that a tap
// paints before `open` answers is `resume.test.ts` — Playwright waits past
// it.)
test("tapping a parked wait opens a wait, not a turn you can stop", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)

  await page.getByRole("button", { name: /^打开 Watch the nightly export$/ }).first().click()
  await expect(page.getByRole("heading", { name: "Watch the nightly export" })).toBeVisible()
  await expect(page.getByRole("button", { name: "停止" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "立即运行" })).toBeVisible()
})

test("the composer grows with the text and an empty live draft offers Stop", async ({
  page,
}) => {
  await page.goto(WALKTHROUGH)
  const box = page.getByRole("textbox", { name: "消息", exact: true })
  const send = page.getByRole("button", { name: /^(跟进|发送)$/ })
  await expect(page.locator("form").getByRole("button", { name: "停止" })).toBeEnabled()

  const oneLine = await box.evaluate((el) => el.clientHeight)
  await box.fill("one\ntwo\nthree\nfour")
  await expect(send).toBeEnabled()
  expect(await box.evaluate((el) => el.clientHeight)).toBeGreaterThan(oneLine)

  await box.fill("   ")
  await expect(send).toHaveCount(0)
  await expect(page.locator("form").getByRole("button", { name: "停止" })).toBeEnabled()
})

test("a page loaded with more is still there after the inbox refreshes", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await backToInbox(page)
  const recent = page.getByTestId("inbox-list").locator("section").filter({
    has: page.getByRole("heading", { name: "最近", exact: true }),
  })
  await recent.getByRole("button", { name: "更多" }).click()
  const older = page.getByRole("button", { name: /^打开 Page past the first$/ })
  await expect(older).toBeVisible()
  await page.waitForTimeout(2500)
  await expect(older).toBeVisible()
  await expect(recent.getByRole("button", { name: "更多" })).toHaveCount(0)
})

test("opening a conversation shows loading before the transcript", async ({ page }) => {
  await page.goto("/?mock=1&tick=0&pause=open")
  await expect(page.getByRole("status")).toContainText("加载中")
  await expect(page.getByTestId("transcript")).toBeVisible()
  await expect(page.getByRole("status")).toHaveCount(0)
})

test("the composer can pick a model, a thinking level, and a file", async ({ page }) => {
  await page.goto(WALKTHROUGH)
  await page.getByRole("button", { name: "添加", exact: true }).click()
  await expect(page.getByRole("menuitem", { name: "添加文件" })).toBeVisible()
  await page.keyboard.press("Escape")
  await activateComposer(page)
  await page.getByRole("button", { name: "模型" }).tap()
  await expect(page.getByRole("dialog", { name: "模型" }).getByRole("radio", { name: "scripted" })).toHaveCount(1)
  await page.keyboard.press("Escape")
  await activateComposer(page)
  await page.getByRole("button", { name: "思考强度", exact: true }).tap()
  await expect(page.getByRole("dialog", { name: "思考强度" }).getByRole("radio", { name: "低思考" })).toBeVisible()
})
