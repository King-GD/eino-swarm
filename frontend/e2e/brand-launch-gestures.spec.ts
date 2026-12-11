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

// Drafts persist in the shared engine. Tests that end without sending must not
// leave one behind for later specs that expect an empty home composer.
test.afterEach(async ({ page }) => {
  const input = composer(page)
  if (!(await input.count()) || (await input.inputValue()) === "") return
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

test("an app shortcut during startup reaches the workspace and reveals it", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)

  await page.keyboard.press("ControlOrMeta+k")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expect(page.getByPlaceholder("Search conversations, or type a command…")).toBeVisible()
  await expect(input).toHaveValue(draft)
  expect(sends()).toBe(0)
  await page.keyboard.press("Escape")
})

test("an Option edit during startup reveals the draft before changing it", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)
  await input.evaluate(element => {
    const seen: boolean[] = []
    ;(window as Window & { __launchEditCovered?: boolean[] }).__launchEditCovered = seen
    element.addEventListener("input", () => seen.push(document.querySelector(".fofa-one-launch") !== null))
  })

  // A plain End passes through the cover and puts the caret after the last word.
  await page.keyboard.press("End")
  await expect(cover).toBeVisible()
  await page.keyboard.press("Alt+Backspace")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expect(input).toHaveValue(draft.slice(0, draft.lastIndexOf(" ") + 1))
  const covered = await page.evaluate(() => (window as Window & { __launchEditCovered?: boolean[] }).__launchEditCovered)
  expect(covered).toEqual([false])
  expect(sends()).toBe(0)
})

test("Option+Space during startup only dismisses the cover, even as a no-break space", async ({ page }) => {
  const { cover, input, sends } = await coldLaunchWithDraft(page)

  // Chromium cannot synthesize the native macOS key value, so dispatch the
  // event US/ABC layouts produce: key U+00A0 on the physical Space key.
  const prevented = await input.evaluate(element => {
    const send = (type: "keydown" | "keyup") => {
      const event = new KeyboardEvent(type, { key: " ", code: "Space", altKey: true, bubbles: true, cancelable: true })
      element.dispatchEvent(event)
      return event.defaultPrevented
    }
    return { down: send("keydown"), up: send("keyup") }
  })
  expect(prevented).toEqual({ down: true, up: true })
  await expect(cover).toHaveCount(0, { timeout: 750 })
  await expect(input).toHaveValue(draft)
  expect(sends()).toBe(0)
})

for (const chord of ["Alt+Enter", "ControlOrMeta+Enter"]) {
  test(`${chord} during startup dismisses the cover without sending the saved draft`, async ({ page }) => {
    const { cover, input, sends } = await coldLaunchWithDraft(page)

    await page.keyboard.press(chord)
    await expect(cover).toHaveCount(0, { timeout: 750 })
    await expect(input).toHaveValue(draft)
    await expect(page.getByTestId("user-message")).toHaveCount(0)
    expect(sends()).toBe(0)
  })
}

for (const form of ["isComposing", "keyCode 229"] as const) {
  test(`an IME commit (${form}) during startup is not swallowed`, async ({ page }) => {
    const { cover, input, sends } = await coldLaunchWithDraft(page)

    const prevented = await input.evaluate((element, form) => {
      const event = new KeyboardEvent("keydown", {
        key: "Enter", code: "Enter", bubbles: true, cancelable: true, isComposing: form === "isComposing",
      })
      if (form === "keyCode 229") Object.defineProperty(event, "keyCode", { value: 229 })
      element.dispatchEvent(event)
      return event.defaultPrevented
    }, form)
    expect(prevented).toBe(false)
    await expect(cover).toHaveCount(0, { timeout: 750 })
    await expect(input).toHaveValue(draft)
    expect(sends()).toBe(0)
  })
}

test("a dismissal key whose keyup was lost does not swallow the next press", async ({ page }) => {
  const { cover, input } = await coldLaunchWithDraft(page)

  await page.keyboard.down("Escape")
  await expect(cover).toHaveCount(0, { timeout: 750 })
  const prevented = await input.evaluate(element => {
    const press = (repeat: boolean) => {
      const event = new KeyboardEvent("keydown", { key: "Escape", code: "Escape", repeat, bubbles: true, cancelable: true })
      element.dispatchEvent(event)
      return event.defaultPrevented
    }
    return { repeat: press(true), fresh: press(false) }
  })
  expect(prevented).toEqual({ repeat: true, fresh: false })
})
