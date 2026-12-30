import { expect, test, type Page } from "@playwright/test"

import { expectEditorText, composer, freshConversation, send, statusBadge, waitForIdle } from "./session"

const suggestion = "Continue from the latest reply"

test("a finished reply offers a next step that Tab inserts", async ({ page }) => {
  await freshConversation(page)
  await send(page, "hello")
  await waitForIdle(page)
  const input = composer(page)
  await expect(page.getByTestId("lex-hint")).toBeVisible()
  await expect(page.getByTestId("lex-hint")).toHaveText(suggestion)
  await input.fill(" \n  ")
  await input.press("Tab")
  await expectEditorText(input, " \n  ")
  await expect(page.getByTestId("next-step-chips").getByRole("button").first()).toBeDisabled()
  await input.fill("")
  await expect(input).toHaveAttribute("data-prediction", "true")
  await input.press("Tab")
  await expectEditorText(input, suggestion)
  await expect(statusBadge(page)).toContainText("Idle")
  await input.fill("")
  await expect(input).toHaveAttribute("data-prediction", "true")
  await input.press("Escape")
  await expect(input).not.toHaveAttribute("data-prediction", "true")
})

test("sends a suggested next step from under the latest answer", async ({ page }) => {
  await freshConversation(page)
  await send(page, "hello")
  await waitForIdle(page)
  const chips = page.getByTestId("next-step-chips")
  await expect(chips).toBeVisible()
  const chip = chips.getByRole("button").first()
  await expect(chip).toHaveText(suggestion)

  await chip.click()
  await expect(statusBadge(page)).toContainText("Working")
  await expectEditorText(composer(page), "")
  await expect(page.getByTestId("next-step-chips")).toHaveCount(0)
  await waitForIdle(page)

  // Only the newest answer carries a clickable row; the first exchange keeps
  // its answer but loses its chips, so an old suggestion cannot be sent now.
  await expect(page.getByTestId("assistant-message")).toHaveCount(2)
  await expect(page.getByTestId("next-step-chips")).toHaveCount(1)
})

async function predict(page: Page, hint: string) {
  await page.addInitScript((text) => {
    window.EventSource = class extends EventSource {
      constructor(url: string | URL, options?: EventSourceInit) {
        super(url, options)
        this.addEventListener("composer_prediction", (event: MessageEvent<string>) => {
          if (!event.isTrusted) return
          event.stopImmediatePropagation()
          this.dispatchEvent(new MessageEvent("composer_prediction", {
            data: JSON.stringify({ ...JSON.parse(event.data), text }),
          }))
        })
      }
    }
  }, hint)
}

test("keeps wrapped suggestions visible as the composer narrows", async ({ page }) => {
  const hint = "请补充这几个阶段的完成情况、需要确认的材料与接下来要做的工作，并把每项任务的当前状态写入项目记录。请检查描述是否完整、核对所有截止日期，再把整理后的记录放在共享文件夹供同事查看。"
  await predict(page, hint)
  await freshConversation(page)
  const input = composer(page)
  const width = () => input.evaluate(el => el.clientWidth)
  const height = () => input.evaluate(el => el.clientHeight)
  const clipping = () => input.evaluate(el => el.scrollHeight - el.clientHeight)
  await send(page, "Review the notes")
  await waitForIdle(page)
  await expect(page.getByTestId("lex-hint")).toBeVisible()
  await expect(page.getByTestId("lex-hint")).toHaveText(hint)
  await expectEditorText(input, "")
  await expect.poll(clipping).toBeLessThanOrEqual(1)
  const wideWidth = await width()
  const wideHeight = await height()

  // Below COMPACT_WORKSPACE_MAX the sidebar collapses to its narrow rail, so
  // shrink far enough that the composer itself narrows and wraps another line.
  await page.setViewportSize({ width: 520, height: 900 })
  await expect.poll(width).toBeLessThan(wideWidth)
  await expect.poll(height).toBeGreaterThan(wideHeight)
  await expect.poll(clipping).toBeLessThanOrEqual(1)
  const narrowHeight = await height()

  await input.press("Tab")
  await expectEditorText(input, hint)
  await expect(statusBadge(page)).toContainText("Idle")
  await input.fill("")
  await expect(page.getByTestId("lex-hint")).toBeVisible()
  await expect(page.getByTestId("lex-hint")).toHaveText(hint)
  await input.press("Escape")
  await expect(input).not.toHaveAttribute("data-prediction")
  await expect.poll(height).toBeLessThan(narrowHeight)
})

for (const [language, hint] of [
  ["Chinese", "核对文件内容并汇总进度。".repeat(25)],
  ["English", "Check each entry and update the list. ".repeat(18).trim()],
]) {
  test(`long ${language} prediction shares the editor hit area`, async ({ page }) => {
    await predict(page, hint)
    await freshConversation(page)
    await send(page, "Review the notes")
    await waitForIdle(page)
    const input = composer(page)
    const layer = page.getByTestId("lex-hint")
    await expect(layer).toHaveText(hint)
    for (const width of [320, 380]) {
      await page.setViewportSize({ width, height: 900 })
      await expect.poll(() => layer.evaluate(el => el.scrollHeight)).toBeGreaterThan(200)
      await expect.poll(() => input.evaluate(el => el.clientHeight)).toBe(200)
      await expect.poll(() => layer.evaluate(el => el.parentElement!.clientHeight)).toBe(200)
      await input.evaluate(el => el.blur())
      await input.click({ position: { x: 40, y: 195 } })
      await expect(input).toBeFocused()
    }
    await input.press("Tab")
    await expectEditorText(input, hint)
    await expect.poll(() => input.evaluate(el => el.scrollHeight)).toBeGreaterThan(200)
    await expect.poll(() => input.evaluate(el => el.clientHeight)).toBe(200)
    await input.fill("")
    await expect(layer).toHaveText(hint)
    await input.press("Escape")
    await expect(input).not.toHaveAttribute("data-prediction")
    await expect.poll(() => input.evaluate(el => el.clientHeight)).toBeLessThan(200)
  })
}
