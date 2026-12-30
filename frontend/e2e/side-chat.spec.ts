import { expect, test, type Locator } from "@playwright/test"

import { expectEditorText, composer, freshConversation, openSavedConversation, selectConversation, send, statusBadge, waitForIdle } from "./session"
import { pinTheme } from "./theme"

test("asks follow-up questions about selected task text without feeding the task", async ({ page }) => {
  await freshConversation(page)
  const task = "Compare the two designs and summarize the tradeoffs."
  await send(page, task)
  const row = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const id = await row.getAttribute("data-id")
  expect(id).toBeTruthy()
  const thread = `/api/threads/${id}`
  const initial = (await (await page.request.get(thread)).json()).status
  expect(initial).toMatchObject({ running: true, turn_id: expect.any(String) })

  const transcript = page.getByTestId("transcript")
  const quote = "two designs"
  await transcript.getByText(task, { exact: true }).evaluate((node, quote) => {
    const text = node.firstChild!
    const start = text.textContent!.indexOf(quote)
    const range = document.createRange()
    range.setStart(text, start)
    range.setEnd(text, start + quote.length)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    document.dispatchEvent(new Event("selectionchange"))
  }, quote)
  await page.getByRole("menuitem", { name: "Ask in side chat" }).click()
  const side = page.getByRole("complementary", { name: "Side chat" })
  await expect(side.getByTestId("side-chat-quote")).toHaveText(quote)
  await expect(transcript).toBeVisible()
  const input = side.getByRole("textbox", { name: "Side chat question" })
  const submit = side.getByRole("button", { name: "Send side question" })
  const sideRequest = () => page.waitForRequest((req) => req.method() === "POST" && new URL(req.url()).pathname === thread + "/side-chat")

  const first = "What should I **inspect** first?"
  const firstRequest = sideRequest()
  await input.fill(first)
  await submit.click()
  expect((await firstRequest).postDataJSON()).toMatchObject({
    question: first, quote, quote_source: { turn_id: initial.turn_id, seq: expect.any(Number) },
  })
  const firstAnswer = `Side chat: ${first}`
  const log = side.getByRole("log")
  await expect(log).toContainText(first)
  await expect(log.locator("strong")).toHaveText("inspect")
  await expect(log).toContainText("Side chat: What should I inspect first?")

  const second = "Which tradeoff does that address?\n\n| A | B | C | D | E | F |\n|---|---|---|---|---|---|\n| 1 | 2 | 3 | 4 | 5 | 6 |"
  await input.fill(second)
  await input.press("Tab")
  const badge = side.locator('[data-slot="side-chat-readonly"]')
  const hint = page.getByText(/Side chat only reads this task/)
  await expect(badge).toBeFocused()
  await expect(hint).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(hint).toBeHidden()
  await expect(side).toBeVisible()
  await expect(badge).toBeFocused()
  await expect(input).toHaveValue(second)
  await expect(side.getByTestId("side-chat-quote")).toHaveText(quote)
  await expect(log).toContainText("Side chat: What should I inspect first?")

  const secondRequest = sideRequest()
  await submit.click()
  expect((await secondRequest).postDataJSON()).toMatchObject({
    question: second, quote, quote_source: { turn_id: initial.turn_id, seq: expect.any(Number) },
    history: [{ question: first, answer: firstAnswer }],
  })
  await expect(log.getByRole("cell", { name: "6" })).toBeVisible()
  expect(await log.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
  await waitForIdle(page)
  const { turns } = await (await page.request.get(thread + "/turns")).json()
  expect(turns).toHaveLength(1)
  expect(turns[0]).toMatchObject({ id: initial.turn_id, status: "done" })
  const { events } = await (await page.request.get(thread + "/log")).json()
  expect(JSON.stringify(events)).not.toContain(first)
  expect(JSON.stringify(events)).not.toContain(second)
  expect(JSON.stringify(await (await page.request.get(thread + "/followups")).json())).not.toContain(first)
  expect(JSON.stringify(await (await page.request.get(thread + "/followups")).json())).not.toContain(second)
  await expect(transcript.getByText(first, { exact: true })).toHaveCount(0)
})

async function expectCenteredIntro(side: Locator) {
  const log = side.getByRole("log")
  const intro = log.getByText(
    "Ask about this task while it continues. This conversation keeps its own side chat.",
    { exact: true },
  )
  await expect(intro).toBeVisible()
  await expect(intro).toHaveCSS("text-align", "center")
  const introBox = (await intro.boundingBox())!
  const center = await log.evaluate(el => {
    const box = el.getBoundingClientRect()
    const style = getComputedStyle(el)
    return {
      x: box.left + box.width / 2,
      y: (box.top + parseFloat(style.paddingTop) + box.bottom - parseFloat(style.paddingBottom)) / 2,
    }
  })
  const dock = (await side.locator('[data-slot="side-chat-dock"]').boundingBox())!
  expect(Math.abs(introBox.x + introBox.width / 2 - center.x)).toBeLessThan(1)
  expect(Math.abs(introBox.y + introBox.height / 2 - center.y)).toBeLessThan(1)
  expect(introBox.y + introBox.height).toBeLessThan(dock.y)
}

test("opens, resizes and selects a model in a task side chat", async ({ page }, info) => {
  await freshConversation(page)
  await composer(page).fill("/side What is known so far?")
  await composer(page).press("Enter")
  const side = page.getByRole("complementary", { name: "Side chat" })
  await expectCenteredIntro(side)
  await page.screenshot({ path: info.outputPath("side-chat-empty-centered.png") })
  await expect(side.getByRole("textbox", { name: "Side chat question" })).toHaveValue("What is known so far?")
  await expect(statusBadge(page)).toContainText("Idle")
  await expect(page.getByTestId("user-message")).toHaveCount(0)
  const start = (await side.boundingBox())!.width
  const separator = side.getByRole("separator", { name: "Resize side chat" })
  const edge = (await separator.boundingBox())!
  const x = edge.x + edge.width / 2
  const y = edge.y + edge.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x - 96, y, { steps: 4 })
  await page.mouse.up()
  await expect.poll(async () => (await side.boundingBox())!.width).toBe(start + 96)
  await separator.focus()
  await separator.press("ArrowRight")
  await expect.poll(async () => (await side.boundingBox())!.width).toBe(start + 72)

  const { models } = await (await page.request.get("/api/models")).json()
  const chosen = models.find((row: { ready: boolean; model: string }) => row.ready && row.model)
  expect(chosen).toBeTruthy()
  const picker = side.getByRole("button", { name: "Side chat model" })
  await expect(picker).toHaveText("Follow task model")
  await picker.click()
  await expect(picker).toHaveAttribute("aria-expanded", "true")
  await page.keyboard.press("Escape")
  await expect(picker).toHaveAttribute("aria-expanded", "false")
  await expect(side.getByRole("textbox", { name: "Side chat question" })).toHaveValue("What is known so far?")
  await picker.click()
  await page.getByRole("option", { name: chosen.label || chosen.model, exact: true }).click()
  const request = page.waitForRequest((req) => req.method() === "POST" && req.url().endsWith("/side-chat"))
  await side.getByRole("button", { name: "Send side question" }).click()
  expect((await request).postDataJSON()).toMatchObject({ provider_id: chosen.provider_id, model: chosen.model })
  await expect(side.getByRole("log")).toContainText("Side chat: What is known so far?")
  await expect(picker).toBeEnabled()
  await picker.click()
  await page.getByRole("option", { name: "Follow task model", exact: true }).click()
  await expect(picker).toHaveText("Follow task model")
  await expect(page.getByTestId("user-message")).toHaveCount(0)
  await side.getByRole("button", { name: "Close side chat" }).click()
  await expect(side).toHaveCount(0)
  await page.getByRole("button", { name: "Open side chat" }).click()
  await expect(side.getByRole("log")).toContainText("Side chat: What is known so far?")
  await expect(side.getByRole("textbox", { name: "Side chat question" })).toHaveValue("")
})

test("aligns the side chat composer with the main composer in zwai and FOFA palettes including narrow resize", async ({ page }) => {
  const assertAligned = async () => {
    const metrics = await page.evaluate(() => {
      const mainEl = document.querySelector('[data-testid="composer"] [data-composer-box]')!
      const sideEl = document.querySelector("#side-chat [data-composer-box]")!
      const formEl = document.querySelector("#side-chat form")!
      const toolbar = sideEl.querySelector(".composer-toolbar")!
      const main = mainEl.getBoundingClientRect()
      const sideRect = sideEl.getBoundingClientRect()
      const items = Array.from(toolbar.children).flatMap((el) =>
        el.classList.contains("wb-composer-actions") ? Array.from(el.children) : [el],
      ).filter((el) => getComputedStyle(el).display !== "none")
      const rects = items.map((el) => el.getBoundingClientRect())
      const minTop = Math.min(...rects.map((r) => r.top))
      const maxTop = Math.max(...rects.map((r) => r.top))
      return {
        dh: Math.abs(Math.round(sideRect.height - main.height)),
        dt: Math.abs(Math.round(sideRect.top - main.top)),
        db: Math.abs(Math.round(sideRect.bottom - main.bottom)),
        borderTopWidth: parseFloat(getComputedStyle(formEl).borderTopWidth),
        wrapped: maxTop - minTop > 10,
        clippedRight: rects.some((r) => r.right > sideRect.right + 1),
        overflowX: toolbar.scrollWidth > toolbar.clientWidth + 1,
      }
    })
    expect(metrics.dh).toBeLessThanOrEqual(1)
    expect(metrics.dt).toBeLessThanOrEqual(1)
    expect(metrics.db).toBeLessThanOrEqual(1)
    expect(metrics.borderTopWidth).toBe(0)
    expect(metrics.wrapped).toBe(false)
    expect(metrics.clippedRight).toBe(false)
    expect(metrics.overflowX).toBe(false)
  }

  // 1. Default zwai palette at 384px.
  await freshConversation(page)
  await send(page, "Check alignment with the side chat composer.")
  await waitForIdle(page)
  await page.getByRole("button", { name: "Open side chat" }).click()
  const side = page.getByRole("complementary", { name: "Side chat" })
  await expect(side.locator("[data-composer-box]")).toBeVisible()
  await assertAligned()

  // 2. Real FOFA palette via pinTheme so Zustand and ComposerSendButton render the real FOFA magnifier.
  await pinTheme(page, "light", { palette: "fofa" })
  await freshConversation(page)
  await send(page, "Verify FOFA side chat composer alignment.")
  await waitForIdle(page)
  await page.getByRole("button", { name: "Open side chat" }).click()
  await expect(side.locator(".wb-submit-icon")).toBeVisible()
  await assertAligned()

  // Drag side chat down to its 260px minimum and verify single-row non-wrapping alignment.
  const separator = side.getByRole("separator", { name: "Resize side chat" })
  const dragBy = async (dx: number) => {
    const edge = (await separator.boundingBox())!
    await page.mouse.move(edge.x + edge.width / 2, edge.y + edge.height / 2)
    await page.mouse.down()
    await page.mouse.move(edge.x + edge.width / 2 + dx, edge.y + edge.height / 2, { steps: 4 })
    await page.mouse.up()
  }
  await dragBy(200)
  await expect.poll(async () => Math.round((await side.boundingBox())!.width)).toBe(260)
  await expectCenteredIntro(side)
  await assertAligned()

  // A wrapping draft re-measures its textarea height when the side chat width changes.
  await dragBy(-300)
  await expect.poll(async () => Math.round((await side.boundingBox())!.width)).toBeGreaterThanOrEqual(520)
  const input = side.getByRole("textbox", { name: "Side chat question" })
  await input.fill("This is a single continuous wrapping question intended to stay on one or two lines when wide and wrap across more lines when narrowed.")
  const wideHeight = (await input.boundingBox())!.height
  await dragBy(360)
  await expect.poll(async () => Math.round((await side.boundingBox())!.width)).toBe(260)
  await expect.poll(async () => (await input.boundingBox())!.height).toBeGreaterThan(wideHeight + 16)
  await expect(side.getByRole("button", { name: "Send side question" })).toBeVisible()

  await input.press("Tab")
  await expect(page.getByText(/Side chat only reads this task/)).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(side.locator('[data-slot="side-chat-readonly"]')).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(side).toHaveCount(0)
})

test("keeps a waiting side chat after switching conversations and back", async ({ page }) => {
  await freshConversation(page)
  await send(page, "Compare the two designs and summarize the tradeoffs.")
  await waitForIdle(page)
  const first = page.locator('[data-testid="thread-row"][aria-current="true"]')
  const firstId = await first.getAttribute("data-id")
  expect(firstId).toBeTruthy()
  await page.getByRole("button", { name: "Open side chat" }).click()
  const side = page.getByRole("complementary", { name: "Side chat" })
  await side.getByRole("textbox", { name: "Side chat question" }).fill("What is known so far?")
  const pending = page.waitForRequest((req) => req.method() === "POST" && req.url().includes("/side-chat"))
  await side.getByRole("button", { name: "Send side question" }).click()
  await pending
  const secondId = await openSavedConversation(page)
  await expect(side).toHaveCount(0)
  await selectConversation(page, firstId!)
  await expect(side.getByRole("log")).toContainText("Side chat: What is known so far?")
  await selectConversation(page, secondId)
  await expect(side).toHaveCount(0)
})

test("replaces the side quotation without changing either question", async ({ page }) => {
  await freshConversation(page)
  await send(page, "config/secret.key\n\n把签名逻辑移至服务端")
  await waitForIdle(page)
  await composer(page).fill("main draft")
  const side = page.getByRole("complementary", { name: "Side chat" })
  const input = side.getByRole("textbox", { name: "Side chat question" })
  for (const text of ["config/secret.key", "把签名逻辑移至服务端"]) {
    await page.getByTestId("user-message").first().getByText(text, {exact:true}).selectText()
    await page.getByRole("menuitem", {name:"Ask in side chat"}).click()
    await expect(input).toBeFocused()
    await expect(side.getByTestId("side-chat-quote")).toHaveText(text)
    if (text === "config/secret.key") await input.fill("side question")
    await expect(input).toHaveValue("side question")
    await expectEditorText(composer(page), "main draft")
  }
  const edge = (await side.getByRole("separator", { name: "Resize side chat" }).boundingBox())!
  await page.mouse.move(edge.x + 1, edge.y + 10)
  await page.mouse.down()
  await page.mouse.move(edge.x + 65, edge.y + 10, {steps:4})
  await page.mouse.up()
  await expect.poll(async () => Math.round((await side.boundingBox())!.width)).toBe(320)
  const width = (await side.locator(".inline-quote-pill").boundingBox())!.width
  expect(width).toBeLessThanOrEqual(195)
  expect(await input.evaluate(el => parseFloat(getComputedStyle(el).textIndent))).toBeGreaterThan(width)
})
