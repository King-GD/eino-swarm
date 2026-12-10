import { expect, test, type Page } from "@playwright/test"
import { composer, waitForDraftSaved } from "./session"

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
  await expect(input).toHaveValue(draft)
  await expect(input).toBeFocused()
  return { cover, input, sends: () => sends }
}

for (const key of ["Enter", "Space", "Escape"]) {
  test(`startup consumes ${key} through release before unlocking the composer`, async ({ page }) => {
    const { cover, input, sends } = await coldLaunchWithDraft(page)

    await page.keyboard.down(key)
    await expect(cover).toHaveCount(0, { timeout: 750 })
    await page.keyboard.down(key)
    await page.keyboard.up(key)
    await expect(input).toHaveValue(draft)
    expect(sends()).toBe(0)

    await page.keyboard.press("End")
    await page.keyboard.type(" edited")
    await expect(input).toHaveValue(`${draft} edited`)
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("user-message").first()).toContainText(`${draft} edited`)
    expect(sends()).toBe(1)
  })
}

test("a click during the startup fade dismisses the cover without sending the saved draft", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)
  const send = page.getByRole("button", { name: "Send", exact: true })
  await expect(send).toBeEnabled()
  const point = await send.boundingBox()
  expect(point).not.toBeNull()

  // Freeze the real exit animations at their start so the click is delivered
  // while the rendered backdrop is still fully opaque.
  const opacity = await cover.evaluate(async element => {
    if (!element.classList.contains("is-leaving")) {
      await new Promise<void>(resolve => {
        const observer = new MutationObserver(() => {
          if (!element.classList.contains("is-leaving")) return
          observer.disconnect()
          resolve()
        })
        observer.observe(element, { attributeFilter: ["class"] })
      })
    }
    getComputedStyle(element, "::before").opacity
    for (const animation of element.getAnimations({ subtree: true })) {
      animation.pause()
      animation.currentTime = 0
    }
    return getComputedStyle(element, "::before").opacity
  })
  expect(opacity).toBe("1")
  await page.mouse.click(point!.x + point!.width / 2, point!.y + point!.height / 2)
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expect(input).toHaveValue(draft)
  expect(sends()).toBe(0)

  await send.click()
  await expect(page.getByTestId("user-message").first()).toContainText(draft)
  expect(sends()).toBe(1)
})
