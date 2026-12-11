import { expect, test, type Page } from "@playwright/test"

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
