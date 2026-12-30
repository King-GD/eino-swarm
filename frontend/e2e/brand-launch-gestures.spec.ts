import { expect, test, type Page } from "@playwright/test"
import { editorText, expectEditorText, composer, waitForDraftSaved } from "./session"

const draft = "Saved before desktop launch"

async function coldLaunchWithDraft(page: Page) {
  await page.emulateMedia({ reducedMotion: "no-preference" })
  await page.goto("/")
  const input = composer(page)
  await input.fill(draft)
  await waitForDraftSaved(page)

  let sends = 0
  page.on("request", request => {
    if (request.method() === "POST" && new URL(request.url()).pathname === "/api/threads") sends++
  })
  await page.goto("/?shell=desktop&pid=9100", { waitUntil: "domcontentloaded" })
  const cover = page.locator(".fofa-one-launch")
  await expect(cover).toBeVisible()
  await expectEditorText(input, draft)
  // The cover is modal: the restored composer is inert behind it.
  expect(await cover.evaluate(element => element.matches(":modal"))).toBe(true)
  await expect(input).not.toBeFocused()
  expect(await input.evaluate(element => { element.focus(); return document.activeElement === element })).toBe(false)
  return { cover, input, sends: () => sends }
}

// Drafts persist in the shared engine. Tests that end without sending must not
// leave one behind for later specs that expect an empty home composer.
test.afterEach(async ({ page }) => {
  const input = composer(page)
  if (!(await input.count()) || (await editorText(input)) === "") return
  const key = await page.evaluate(() => (window as Window & {
    __zwaiRecoveryAttribution?: { draft_key: string }
  }).__zwaiRecoveryAttribution?.draft_key)
  await input.fill("")
  if (!key) return
  await expect.poll(async () => {
    const response = await page.request.get(`/api/composer/drafts/${encodeURIComponent(key)}`)
    if (response.status() === 404) return ""
    if (!response.ok()) return null
    return (await response.json()).draft?.text ?? ""
  }).toBe("")
})

for (const key of ["Enter", "Space", "Escape"]) {
  test(`${key} held through startup skips it, then the composer takes focus`, async ({ page }) => {
    const { cover, input, sends } = await coldLaunchWithDraft(page)

    await page.keyboard.down(key)
    await expect(cover).toHaveCount(0, { timeout: 750 })
    await page.keyboard.down(key) // auto-repeat
    await page.keyboard.up(key)
    await expectEditorText(input, draft)
    await expect(input).toBeFocused()
    expect(sends()).toBe(0)

    await page.keyboard.press("End")
    await page.keyboard.type(" edited")
    await expectEditorText(input, `${draft} edited`)
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("user-message").first()).toContainText(`${draft} edited`)
    expect(sends()).toBe(1)
  })
}

for (const chord of ["Alt+Enter", "ControlOrMeta+Enter", "Alt+Space"]) {
  test(`${chord} during startup skips it without sending the saved draft`, async ({ page }) => {
    const { cover, input, sends } = await coldLaunchWithDraft(page)

    await page.keyboard.press(chord)
    await expect(cover).toHaveCount(0, { timeout: 750 })
    await expectEditorText(input, draft)
    await expect(page.getByTestId("user-message")).toHaveCount(0)
    expect(sends()).toBe(0)
  })
}

// People often let go of Alt before Enter. The Enter still repeating after
// the cover closes lands in the focused composer and would send the draft.
test("Alt+Enter with Alt released first skips startup without sending the saved draft", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)

  await page.keyboard.down("Alt")
  await page.keyboard.down("Enter")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await page.keyboard.up("Alt")
  await page.keyboard.down("Enter") // auto-repeat
  await page.keyboard.down("Enter")
  await page.keyboard.up("Enter")
  await expectEditorText(input, draft)
  await expect(input).toBeFocused()
  await expect(page.getByTestId("user-message")).toHaveCount(0)
  expect(sends()).toBe(0)
})

test("typing, edits, and committed text cannot reach the draft while covered", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)

  await page.keyboard.press("End")
  await page.keyboard.type("abc")
  await page.keyboard.press("Backspace")
  await page.keyboard.press("Alt+Backspace")
  // insertText is what an IME commit or a dictation delivers.
  await page.keyboard.insertText("候选")
  await expect(cover).toBeVisible()
  await expectEditorText(input, draft)
  await page.keyboard.press("Escape")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expectEditorText(input, draft)
  expect(sends()).toBe(0)
})

test("an app shortcut waits for the cover instead of acting behind it", async ({ page }) => {
  const { cover, input } = await coldLaunchWithDraft(page)

  await page.keyboard.press("ControlOrMeta+k")
  await expect(cover).toBeVisible()
  await expect(page.getByPlaceholder("Search conversations, or type a command…")).toHaveCount(0)
  await page.keyboard.press("Escape")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expectEditorText(input, draft)
})

test("a click over a control skips the cover without reaching the control", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)
  const send = page.getByRole("button", { name: "Send", exact: true })
  const point = await send.boundingBox()
  expect(point).not.toBeNull()

  await page.mouse.click(point!.x + point!.width / 2, point!.y + point!.height / 2)
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expectEditorText(input, draft)
  expect(sends()).toBe(0)

  await send.click()
  await expect(page.getByTestId("user-message").first()).toContainText(draft)
  expect(sends()).toBe(1)
})
