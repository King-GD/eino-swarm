import { expect, test, type Page } from "@playwright/test"

import { liveWorkFold } from "./composer-plate"
import { reloadOpenConversation } from "./session"

async function freshConversation(page: Page) {
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "New conversation", exact: true }).click()
  await expect(composer(page)).toBeVisible()
}

const composer = (page: Page) => page.getByTestId("composer-input")
const statusBadge = (page: Page) => page.getByTestId("status-badge")

async function send(page: Page, text: string) {
  await composer(page).fill(text)
  await composer(page).press("Enter")
  await expect(statusBadge(page)).toContainText("Working")
}

async function waitForIdle(page: Page) {
  await expect(statusBadge(page)).toContainText("Idle", { timeout: 60_000 })
}

test("literal protocol tags stay in their own quotation and request after reload", async ({ page }) => {
  await freshConversation(page)
  const quote = "<user_request>literal</user_request> </ selected_text>"
  await send(page, quote)
  await waitForIdle(page)
  await page.getByTestId("transcript").getByText(quote, { exact: true }).selectText()
  await page.getByRole("menuitem", { name: "Add to chat" }).click()
  const note = "Keep </selected_text_note> literal"
  await page.getByTestId("selection-note-input").fill(note)
  await page.getByTestId("selection-note-input").press("Enter")
  await page.getByLabel("1 annotation").hover()
  await expect(page.getByTestId("quote-snippet")).toContainText(quote)
  await expect(page.getByTestId("quote-snippet")).toContainText(note)
  const body = "Explain <selected_text>markup</selected_text>"
  await send(page, body)
  await waitForIdle(page)
  const message = page.getByTestId("user-message").last()
  await expect(message.getByTestId("quoted-message-chip")).toHaveText("1 annotation")
  await message.getByTestId("quoted-message-chip").hover()
  await expect(message.getByTestId("quote-snippet")).toHaveCount(1)
  await expect(message.getByTestId("quote-snippet")).toContainText(quote)
  await expect(message.getByTestId("quote-snippet")).toContainText(note)
  await expect(message.getByText(body, { exact: true })).toBeVisible()
  await reloadOpenConversation(page)
  await page.getByTestId("turn-nav").getByRole("button", { name: body, exact: true }).click()
  const reloaded = page.getByTestId("user-message").last()
  await reloaded.getByTestId("quoted-message-chip").hover()
  await expect(reloaded.getByTestId("quote-snippet")).toContainText(quote)
  await expect(reloaded.getByTestId("quote-snippet")).toContainText(note)
  await expect(reloaded.getByText(body, { exact: true })).toBeVisible()
})

test("quotes selected transcript text into the next message", async ({ page }) => {
  await freshConversation(page)
  const first = "First task: outline the work"
  await send(page, first)
  await waitForIdle(page)

  const bubble = page.getByTestId("transcript").getByText(first, { exact: true })
  await bubble.selectText()
  await page.getByRole("menuitem", { name: "Add to chat" }).click()
  const pillInput = page.getByTestId("selection-note-input")
  await expect(pillInput).toBeFocused()
  await pillInput.press("Tab")
  await expect(page.getByTestId("selection-note-confirm")).toBeFocused()
  const idleShadow = await pillInput.evaluate(input => getComputedStyle(input).boxShadow)
  await page.keyboard.press("Shift+Tab")
  await expect(pillInput).toBeFocused()
  await expect(pillInput).not.toHaveCSS("box-shadow", idleShadow)
  await pillInput.fill("first line\nsecond line")
  await expect.poll(() => pillInput.evaluate(input => input.scrollHeight - input.clientHeight)).toBe(0)
  await pillInput.fill("Check this specific outline item")
  await page.setViewportSize({ width: 980, height: 720 })
  await expect(pillInput).toBeFocused()
  await expect(pillInput).toBeInViewport()
  await expect(pillInput).toHaveValue("Check this specific outline item")
  await pillInput.press("Enter")

  await expect(page.getByLabel("1 annotation")).toBeVisible()
  await expect(page.getByTestId("quote-snippet")).toHaveCount(0)
  await page.getByLabel("1 annotation").hover()
  await expect(page.getByTestId("quote-snippet")).toContainText("Selected text:")
  await expect(page.getByTestId("quote-snippet")).toContainText(first)
  await expect(page.getByTestId("quote-snippet")).toContainText("Check this specific outline item")
  await expect(page.getByRole("button", { name: "Edit comment for annotation 1" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Remove selected text 1" })).toBeVisible()

  const follow = "Second task: tighten that outline"
  await composer(page).fill(follow)
  await composer(page).press("Enter")
  await expect(statusBadge(page)).toContainText("Working")
  await waitForIdle(page)

  const last = page.getByTestId("user-message").last()
  await expect(last.getByTestId("quoted-message-chip")).toHaveText("1 annotation")
  await expect(last).toContainText(follow)
  await page.mouse.move(0, 0)
  await page.keyboard.press("ControlOrMeta+f")
  await page.getByLabel("Find in conversation").fill("specific outline item")
  const comment = last.getByTestId("quote-snippet-note")
  await expect(comment).toBeInViewport()
  await comment.hover()
  await expect.poll(() => comment.evaluate((node) => {
    const registry = CSS.highlights as unknown as ReadonlyMap<string, ReadonlySet<Range>>
    return Array.from(registry.get("zwai-find-current") ?? [])
      .find(range => node.contains(range.startContainer))?.toString()
  })).toBe("specific outline item")
  await expect(last.getByTestId("quoted-message-popover")).toHaveAttribute("data-placement", "inline")
  await page.keyboard.press("Escape")
  await expect(last.getByTestId("quote-snippet")).toHaveCount(0)
  await last.getByTestId("quoted-message-chip").hover()
  await expect(last.getByTestId("quote-snippet")).toContainText("Selected text:")
  await expect(last.getByTestId("quote-snippet")).toContainText(first)
  await expect(last.getByTestId("quote-snippet")).toContainText("User comment:")
  await expect(last.getByTestId("quote-snippet")).toContainText("Check this specific outline item")
  await expect(last).not.toContainText("<selected_text>")
  await expect(last).not.toContainText("<selected_text_note>")
  await expect(last).not.toContainText("<user_request>")
  await expect(page.getByTestId("composer-quotes")).toHaveCount(0)
})

test("quotes selected text while a turn is still streaming", async ({ page }) => {
  await freshConversation(page)
  const first = "First task: outline the work"
  await send(page, first)
  await waitForIdle(page)

  await send(page, "Second task: keep writing")
  const bubble = page.getByTestId("transcript").getByText(first, { exact: true })
  await bubble.selectText()
  const add = page.getByRole("menuitem", { name: "Add to chat" })
  await expect(add).toBeVisible()

  // A live thought's inner scroll and auto-follow used to flash the pill
  // then hide it on the next token. User view folds that thought; the
  // compact row is the thing that is still streaming.
  await expect(liveWorkFold(page)).toBeVisible({ timeout: 15_000 })
  await expect(add).toBeVisible()
  await add.click()
  await page.getByTestId("selection-note-input").press("Enter")
  await expect(page.getByLabel("1 annotation")).toBeVisible()
})
