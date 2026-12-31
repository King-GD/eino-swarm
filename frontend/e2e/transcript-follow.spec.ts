import { expect, test, type Locator, type Page } from "@playwright/test"
import { freshConversation } from "./session"
import { pinTheme } from "./theme"

test.use({ headless: true, viewport: { width: 1280, height: 800 } })

const thought = Array.from({ length: 32 }, (_, i) => `第 ${i + 1} 步，核对样本的字段和来源。`).join("\n")
const answer = Array.from({ length: 35 }, (_, i) => `第 ${i + 1} 条记录已核实。`).join("\n\n")

// Drive the real EventSource listeners one frame at a time, leaving the
// offline engine's history and locale untouched for the next test.
async function openStream(page: Page, hasMore = false) {
  await pinTheme(page, "light", { palette: "fofa", locale: "zh", transcript_mode: "user" })
  await page.route(/\/api\/threads\/[^/]+\/log(?:\?|$)/, route => {
    const url = new URL(route.request().url())
    const thread_id = url.pathname.split("/")[3]
    const base = { thread_id, agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
    if (url.searchParams.has("before")) {
      return route.fulfill({ json: { roster: [], has_more: false, events: [
        { ...base, seq: 1, turn_id: "older", kind: "user_message", text: "更早的记录" },
        { ...base, seq: 2, turn_id: "older", kind: "agent_message", text: answer },
        { ...base, seq: 3, turn_id: "older", kind: "done", text: answer },
      ] } })
    }
    return route.fulfill({ json: { roster: [], has_more: hasMore, events: [
      { ...base, seq: 4, turn_id: "earlier", kind: "user_message", text: "检查上一批记录" },
      { ...base, seq: 5, turn_id: "earlier", kind: "agent_message", text: answer },
      { ...base, seq: 6, turn_id: "earlier", kind: "done", text: answer },
    ] } })
  })
  await page.addInitScript(() => {
    const Native = window.EventSource
    window.EventSource = class extends Native {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init)
        if (!this.url.includes("/events?")) return
        const thread_id = new URL(this.url).pathname.split("/")[3]
        this.addEventListener("ready", () => { document.documentElement.dataset.streamReady = "true" })
        window.addEventListener("fixture-event", event => {
          const detail = (event as CustomEvent).detail
          const data = JSON.stringify({ thread_id, turn_id: "current", agent_id: "manager",
            created_at: new Date().toISOString(), seq: 0, ...detail })
          this.dispatchEvent(new MessageEvent(detail.kind, { data }))
        })
      }
    }
  })
  await freshConversation(page)
  const root = page.getByTestId("transcript")
  await expect(page.locator("html")).toHaveAttribute("data-stream-ready", "true")
  await emit(page, "user_message", "核对当前批次", 7)
  await expect(root.getByTestId("user-message").last()).toHaveText("核对当前批次")
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  return root
}

async function emit(page: Page, kind: string, text: string, seq = 0) {
  await page.evaluate(detail => window.dispatchEvent(new CustomEvent("fixture-event", { detail })), { kind, text, seq })
}

function gap(root: Locator) {
  return root.evaluate(el => el.scrollHeight - el.clientHeight - el.scrollTop)
}

test("thoughts wrap within ten lines, scroll independently and let the reader return to latest", async ({ page }, info) => {
  const root = await openStream(page)
  const bubble = root.getByTestId("user-message").last()
  await expect(bubble).toHaveCSS("background-image", /linear-gradient.*linear-gradient/)
  const fill = await bubble.evaluate(el => {
    const style = getComputedStyle(el)
    return [style.getPropertyValue("--user-bubble-fill"), style.getPropertyValue("--muted")]
  })
  expect(fill[0]).toBe(`hsl(${fill[1].trim()})`)
  const body = root.getByTestId("thought-scroll")
  const fade = root.getByTestId("thought-fade")
  for (const lines of [3, 4, 10, 11, 14, 32]) {
    const text = thought.split("\n").slice(0, lines).join("\n")
    await emit(page, "reasoning_delta", text)
    await expect(body).toHaveText(text)
    await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
    await expect.poll(() => gap(body)).toBeLessThanOrEqual(1)
    const metrics = await body.evaluate(el => ({
      height: el.clientHeight, content: el.scrollHeight, top: el.scrollTop,
      line: parseFloat(getComputedStyle(el.querySelector("p")!).lineHeight),
    }))
    console.log("Thought geometry", { lines, ...metrics })
    expect(Math.abs(metrics.height - Math.min(lines, 10) * metrics.line)).toBeLessThanOrEqual(1)
    if (lines <= 10) {
      expect(metrics.content).toBe(metrics.height)
      await expect(fade).toHaveCount(0)
    } else {
      expect(metrics.content).toBeGreaterThan(metrics.height)
      await expect(fade).toBeVisible()
    }
    if (lines === 3) await page.screenshot({ path: info.outputPath("bubble-and-thought.png") })
  }
  await expect(body).toHaveCSS("border-left-width", "2px")
  await expect(body).toHaveCSS("border-top-width", "0px")
  await expect(body).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  await expect(body).toHaveCSS("overflow-y", "auto")
  await expect(body).toHaveCSS("overscroll-behavior-y", "contain")
  const outer = await root.evaluate(el => el.scrollTop)
  await body.hover()
  await page.mouse.wheel(0, -160)
  await expect.poll(() => gap(body)).toBeGreaterThan(100)
  const inner = await body.evaluate(el => el.scrollTop)
  const wrapped = thought + "\n" + "A".repeat(220)
  await emit(page, "reasoning_delta", wrapped)
  await expect(body).toHaveText(wrapped)
  await expect.poll(() => gap(body)).toBeGreaterThan(160)
  expect(await body.evaluate(el => el.scrollTop)).toBe(inner)
  expect(await body.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0)
  await page.mouse.wheel(0, -inner)
  await expect.poll(() => body.evaluate(el => el.scrollTop)).toBe(0)
  await expect(fade).toHaveCount(0)
  await page.mouse.wheel(0, -120)
  await expect.poll(() => root.evaluate(async el => {
    await new Promise(requestAnimationFrame)
    await new Promise(requestAnimationFrame)
    return el.scrollTop
  })).toBe(outer)
  // Cross the window in two gestures so the second can finish a native
  // overscroll rebound at the top before reaching the live edge.
  await page.mouse.wheel(0, 160)
  await expect.poll(() => body.evaluate(el => el.scrollTop)).toBeGreaterThan(0)
  await page.mouse.wheel(0, await gap(body) + 30)
  await expect.poll(() => gap(body)).toBeLessThanOrEqual(1)
  await expect(fade).toBeVisible()
  await page.mouse.wheel(0, 120)
  await expect.poll(() => root.evaluate(async el => {
    await new Promise(requestAnimationFrame)
    await new Promise(requestAnimationFrame)
    return el.scrollTop
  })).toBe(outer)
  await page.screenshot({ path: info.outputPath("thinking.png") })
  const outerAfter = await root.evaluate(el => el.scrollTop)
  console.log("Inner wheel", { inner, outer, outerAfter })
  expect(outerAfter).toBe(outer)
  await expect(page.getByTestId("jump-to-latest")).toBeHidden()

  await root.hover({ position: { x: 16, y: 80 } })
  await page.mouse.wheel(0, -230)
  await expect.poll(() => gap(root)).toBeGreaterThan(150)
  const top = await root.evaluate(el => el.scrollTop)
  await emit(page, "reasoning", wrapped, 8)
  await emit(page, "delta", answer)
  await expect(root.getByTestId("assistant-message").last()).toContainText("第 35 条")
  await expect(root.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
  await expect.poll(() => root.evaluate(el => el.scrollTop)).toBe(top)
  const jump = page.getByTestId("jump-to-latest")
  await expect(jump).toBeVisible()
  await expect(jump).toHaveAccessibleName("查看最新")
  await expect(jump).toHaveCSS("opacity", "1")
  await page.screenshot({ path: info.outputPath("reading.png") })
  await jump.click()
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await expect(body).toHaveCount(0)
  await expect(jump).toBeHidden()
  await page.screenshot({ path: info.outputPath("latest.png") })
})

test("a manual process toggle keeps the selected title in place, including a reversal", async ({ page }, info) => {
  const root = await openStream(page)
  await emit(page, "reasoning_delta", thought)
  await expect(root.getByTestId("thought-scroll")).toBeVisible()
  await emit(page, "reasoning", thought, 8)
  await emit(page, "agent_message", answer, 9)
  await emit(page, "done", answer, 10)
  const process = root.getByTestId("turn-process")
  await expect(process).toHaveAttribute("aria-expanded", "false")
  await expect(root.locator("[data-slot=process-rows]")).toHaveCount(0)
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await root.hover({ position: { x: 16, y: 80 } })
  const y = (await process.boundingBox())!.y
  await page.mouse.wheel(0, y - 250)
  await expect.poll(async () => Math.abs((await process.boundingBox())!.y - 250)).toBeLessThanOrEqual(1)
  const heading = (await process.boundingBox())!
  const start = heading.y
  await process.click()
  const toggle = root.getByTestId("thought-toggle")
  await expect(toggle).toBeVisible()
  await expect.poll(() => root.locator("[data-slot=process-rows]").evaluate(el => el.getAnimations().length)).toBe(0)
  await process.evaluate(async (button: HTMLButtonElement) => {
    button.click()
    await new Promise(requestAnimationFrame)
    button.click()
  })
  await expect(process).toHaveAttribute("aria-expanded", "true")
  await expect(toggle).toBeVisible()
  await expect.poll(() => toggle.evaluate(async el => {
    // The reversed grid can still be translating when the button first
    // becomes visible. Sample the title once the grid is fully open.
    await new Promise(requestAnimationFrame)
    const rect = el.getBoundingClientRect()
    const grid = el.closest("[data-slot=process-rows]")!
    return grid.getAnimations().length === 0 && getComputedStyle(grid).transform === "none" &&
      grid.getBoundingClientRect().bottom >= rect.bottom &&
      el.contains(document.elementFromPoint(rect.x + 20, rect.y + rect.height / 2))
  })).toBe(true)
  // A locator click can scroll a nested disclosure into view even when the
  // pointer is already over it. Measure the actual click, without that scroll.
  const target = (await toggle.boundingBox())!
  await page.mouse.move(target.x + 20, target.y + target.height / 2)
  await page.mouse.click(target.x + 20, target.y + target.height / 2)
  await expect(root.getByTestId("thought-scroll")).toBeVisible()
  const thoughtBody = root.getByTestId("thought-scroll")
  await expect.poll(() => thoughtBody.evaluate(el => el.clientHeight)).toBe(195)
  expect(await thoughtBody.evaluate(el => el.scrollTop)).toBe(0)
  await expect(root.getByTestId("thought-fade")).toHaveCount(0)
  await expect(toggle).toHaveAttribute("aria-expanded", "true")
  await expect.poll(() => thoughtBody.evaluate(el => el.closest("[data-slot=thought-collapse]")!.getAnimations().length)).toBe(0)
  expect(Math.abs((await toggle.boundingBox())!.y - target.y)).toBeLessThanOrEqual(1)
  expect(Math.abs((await process.boundingBox())!.y - start)).toBeLessThanOrEqual(1)
  await page.screenshot({ path: info.outputPath("expanded.png") })
  await thoughtBody.hover()
  await page.mouse.wheel(0, 120)
  await expect.poll(() => thoughtBody.evaluate(el => el.scrollTop)).toBeGreaterThan(0)
  const scrolled = await thoughtBody.evaluate(el => el.scrollTop)
  await page.mouse.click(target.x + 20, target.y + target.height / 2)
  await expect(thoughtBody).toHaveCount(0)
  await page.mouse.click(target.x + 20, target.y + target.height / 2)
  await expect(thoughtBody).toBeVisible()
  await expect.poll(() => thoughtBody.evaluate(el => el.closest("[data-slot=thought-collapse]")!.getAnimations().length)).toBe(0)
  const reopened = await thoughtBody.evaluate(el => el.scrollTop)
  console.log("Reopened thought", { scrolled, reopened })
  expect(reopened).toBe(0)
  await expect(root.getByTestId("thought-fade")).toHaveCount(0)
  expect(Math.abs((await toggle.boundingBox())!.y - target.y)).toBeLessThanOrEqual(1)
  await page.mouse.click(heading.x + 10, start + heading.height / 2)
  await expect(root.locator("[data-slot=process-rows]")).toHaveCount(0)
  await expect(root.getByTestId("thought-scroll")).toHaveCount(0)
  const end = (await process.boundingBox())!.y
  console.log("Process title", { start, end })
  expect(Math.abs(end - start)).toBeLessThanOrEqual(1)
  await page.screenshot({ path: info.outputPath("collapsed.png") })
})

test("a reader holds the live process across completion and releases it with End", async ({ page }, info) => {
  const root = await openStream(page)
  const longThought = thought + "\n" + thought
  await emit(page, "reasoning_delta", longThought)
  await expect(root.getByTestId("thought-scroll")).toContainText("第 32 步")
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await expect(root.locator("[data-live=true] [data-slot=process-rows]")).toBeVisible()
  await root.hover({ position: { x: 16, y: 80 } })
  await page.mouse.wheel(0, -60)
  await expect.poll(() => gap(root)).toBeGreaterThan(40)
  await expect(root.getByTestId("thought-scroll")).toBeInViewport({ ratio: 0.2 })
  await expect.poll(() => root.evaluate(async el => {
    const top = el.scrollTop
    await new Promise(requestAnimationFrame)
    return el.scrollTop - top
  })).toBe(0)
  const body = root.getByTestId("thought-scroll")
  const before = (await body.boundingBox())!.y
  await emit(page, "reasoning", longThought, 8)
  await emit(page, "agent_message", answer, 9)
  await emit(page, "done", answer, 10)
  const process = root.getByTestId("turn-process")
  await expect(process).toHaveAttribute("aria-expanded", "true")
  await expect(body).toBeInViewport({ ratio: 0.2 })
  const after = (await body.boundingBox())!.y
  console.log("Reading position", { before, after })
  expect(Math.abs(after - before)).toBeLessThanOrEqual(1)
  await page.screenshot({ path: info.outputPath("held.png") })
  await root.focus()
  await page.keyboard.press("End")
  await expect(process).toHaveAttribute("aria-expanded", "false")
  await expect(root.locator("[data-slot=process-rows]")).toHaveCount(0)
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await page.screenshot({ path: info.outputPath("released.png") })
})

test("a history prepend keeps the visible row and leaves subsequent growth to the reader", async ({ page }) => {
  const root = await openStream(page, true)
  const old = root.getByTestId("assistant-message").last()
  const oldTop = await root.evaluate(el => {
    el.scrollTop = 100
    return el.querySelector('[data-testid="assistant-message"]')!.getBoundingClientRect().top
  })
  await expect(root).toContainText("更早的记录")
  await expect.poll(async () => Math.abs((await old.boundingBox())!.y - oldTop)).toBeLessThanOrEqual(1)
  const before = await root.evaluate(el => el.scrollTop)
  await emit(page, "reasoning_delta", thought)
  await expect(root.getByTestId("thought-scroll")).toContainText("第 32 步")
  await expect(page.getByTestId("jump-to-latest")).toBeVisible()
  expect(await root.evaluate(el => el.scrollTop)).toBe(before)
})

test("a wheel during automatic collapse keeps the visible answer steady frame by frame", async ({ page }) => {
  const root = await openStream(page)
  await emit(page, "reasoning_delta", thought)
  await expect(root.getByTestId("thought-scroll")).toContainText("第 32 步")
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  // Pause the real transition at its first frame so the wheel lands during
  // the fold on both engines, even on a slow test host.
  const longAnswer = answer + "\n\n" + answer
  await emit(page, "delta", longAnswer)
  const fold = root.locator("[data-slot=thought-collapse]")
  await fold.evaluate(async el => {
    while (!el.getAnimations().length) await new Promise(requestAnimationFrame)
    el.getAnimations()[0].pause()
  })
  const message = root.getByTestId("assistant-message").last()
  await expect(message).toContainText("第 35 条")
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await root.hover({ position: { x: 16, y: 80 } })
  await page.mouse.wheel(0, -180)
  await expect.poll(() => gap(root)).toBeGreaterThan(150)
  const samples = await message.evaluate(async el => {
    const row = document.querySelector<HTMLElement>("[data-slot=thought-collapse]")!
    const animation = row.getAnimations()[0]
    const viewport = el.closest('[data-testid="transcript"]')!.getBoundingClientRect()
    const paragraph = Array.from(el.querySelectorAll("p")).find(p => {
      const rect = p.getBoundingClientRect()
      return rect.top >= viewport.top && rect.bottom <= viewport.bottom
    })!
    const positions = [paragraph.getBoundingClientRect().top]
    const observer = new ResizeObserver(() => positions.push(paragraph.getBoundingClientRect().top))
    observer.observe(row)
    animation.play()
    await animation.finished
    await new Promise(requestAnimationFrame)
    observer.disconnect()
    positions.push(paragraph.getBoundingClientRect().top)
    return positions
  })
  const drift = Math.max(...samples) - Math.min(...samples)
  console.log("Automatic collapse", { samples, drift })
  expect(samples.length).toBeGreaterThan(2)
  expect(drift).toBeLessThanOrEqual(1)
  const before = (await message.boundingBox())!.y
  await emit(page, "delta", longAnswer + "\n\n继续核对")
  await expect(message).toContainText("继续核对")
  await expect(page.getByTestId("jump-to-latest")).toBeVisible()
  expect(Math.abs((await message.boundingBox())!.y - before)).toBeLessThanOrEqual(1)
  await page.mouse.wheel(0, 900)
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
  await expect(page.getByTestId("jump-to-latest")).toBeHidden()
  await emit(page, "delta", longAnswer + "\n\n" + answer)
  await expect.poll(() => gap(root)).toBeGreaterThan(1)
  await expect.poll(() => gap(root)).toBeLessThanOrEqual(1)
})
