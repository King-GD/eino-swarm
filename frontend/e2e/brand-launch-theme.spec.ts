import { expect, test, type Page } from "@playwright/test"
import { expectTheme, keepServerTheme } from "./theme"

// Desktop relaunches bind a fresh port, so the cover can open with no cached
// theme and pick the system one before /api/meta brings the saved theme. The
// wordmark must follow, or a light-theme mark sits on a dark cover and the
// launch shows an almost blank window.
test("the cold launch wordmark follows a saved dark theme on a light system", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" })
  await page.route("**/api/meta", async (route) => {
    const response = await route.fetch()
    const meta = await response.json()
    await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, theme: "dark" } } })
  })
  await page.goto("/?shell=desktop&pid=9300", { waitUntil: "domcontentloaded" })

  const cover = page.locator(".fofa-one-launch")
  await expect(cover).toBeVisible()
  await expect(page.locator("html")).toHaveClass(/\bdark\b/)
  await expect(cover.locator("img")).toHaveAttribute("src", "/fofa-one-launch-dark.svg")

  // What the window shows, not what the DOM says: a dark cover with a visible mark.
  await expect.poll(async () => tone(page, await cover.screenshot()), { timeout: 1800 })
    .toMatchObject({ dark: true, drawn: true })
})

test("a legacy theme migration refused during restoration reaches settings after readiness", async ({ page, request }) => {
  const restore = await keepServerTheme(request)
  const settingsTheme = async () => (await (await request.get("/api/settings")).json()).settings.ui?.theme
  const expected = (await settingsTheme()) || "dark"
  const writes: unknown[] = []
  const migration = { ui: { theme: "dark", theme_if_unset: true } }
  let phase: "boot" | "restoring" | "ready" = "boot"

  try {
    await page.emulateMedia({ colorScheme: "light" })
    await page.addInitScript(() => localStorage.setItem("zwai.theme", "dark"))
    await page.route("**/api/meta", async (route) => {
      if (phase === "ready") return route.continue()
      const response = await route.fetch()
      const meta = await response.json()
      await route.fulfill({ response, json: {
        ...meta, startup: phase === "restoring" ? "restoring" : "ready", ui: { ...meta.ui, theme: "" },
      } })
    })
    await page.route("**/api/settings", async (route) => {
      if (route.request().method() !== "PUT") return route.continue()
      writes.push(route.request().postDataJSON())
      if (writes.length !== 1) return route.continue()
      phase = "restoring"
      await route.fulfill({ status: 409, json: { code: "restoring", error: "Engine is restoring unfinished tasks." } })
    })

    await page.goto("/")
    await expect(page.getByTestId("engine-startup")).toBeVisible()
    await expectTheme(page, "dark")
    expect(writes).toEqual([migration])

    const saved = page.waitForResponse(response =>
      response.url().endsWith("/api/settings") && response.request().method() === "PUT" && response.ok())
    phase = "ready"
    await saved
    expect(writes).toEqual([migration, migration])
    expect(await settingsTheme()).toBe(expected)
    await expectTheme(page, expected === "dark" ? "dark" : "light")
  } finally {
    await restore()
  }
})

async function tone(page: Page, png: Buffer) {
  return page.evaluate(async (data) => {
    const image = new Image()
    image.src = "data:image/png;base64," + data
    await image.decode()
    const canvas = document.createElement("canvas")
    canvas.width = image.width
    canvas.height = image.height
    const context = canvas.getContext("2d")!
    context.drawImage(image, 0, 0)
    const pixels = context.getImageData(0, 0, canvas.width, canvas.height).data
    let sum = 0
    let min = 255
    let max = 0
    for (let i = 0; i < pixels.length; i += 4) {
      const light = (pixels[i] * 299 + pixels[i + 1] * 587 + pixels[i + 2] * 114) / 1000
      sum += light
      min = Math.min(min, light)
      max = Math.max(max, light)
    }
    return { dark: sum / (pixels.length / 4) < 90, drawn: max - min > 90 }
  }, png.toString("base64"))
}
