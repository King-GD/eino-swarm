import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { createHash, randomBytes } from "node:crypto"

const source = readFileSync(new URL("../../internal/desktop/recovery_probe.go", import.meta.url), "utf8")
const template = source.match(/return fmt\.Sprintf\(`([\s\S]*?)`, origin, string\(payload\), recoveryPaintCode\(challenge\)\)/)?.[1]
if (!template) throw new Error("missing native recovery probe")

async function checkProbe(page: Page, zoom: string) {
  const challenge = randomBytes(16).toString("hex")
  const payload = { type: "zwai:recovery", session: "desktop", generation: 2, challenge, document: 0 }
  const code = Array.from(createHash("sha256").update(challenge).digest().subarray(0, 16),
    byte => byte.toString(2).padStart(8, "0")).join("")
  const script = template!.replace("%s", JSON.stringify(new URL(page.url()).origin))
    .replace("%s", JSON.stringify(payload)).replace("%s", code).replaceAll("%%", "%")
  const result = await page.evaluate(async ({ script, zoom }) => {
    document.documentElement.style.zoom = zoom
    const messages: string[] = []
    const host = window as Window & { _wails?: { invoke: (message: string) => void } }
    const previous = host._wails
    host._wails = { invoke: message => messages.push(message) }
    try {
      const focus = document.activeElement
      window.eval(script)
      await new Promise(requestAnimationFrame)
      const early = messages.some(message => message.includes('"challenge"'))
      await new Promise(requestAnimationFrame)
      const receipt = messages.find(message => message.includes('"challenge"'))
      return { focusPreserved: focus === document.activeElement, early, receipt: receipt && JSON.parse(receipt) }
    } finally {
      host._wails = previous
    }
  }, { script, zoom })
  expect(result).toMatchObject({ focusPreserved: true, early: false, receipt: payload })
  await expect(page.locator("#zwai-native-render-probe")).toHaveCount(0)
  const edge = page.locator("#zwai-paint")
  await expect(edge).toHaveCSS("pointer-events", "none")
  const screenshot = await page.screenshot({ clip: { x: 0, y: 0, width: page.viewportSize()!.width, height: 2 } })
  const matches = await edge.evaluate(async (element, { code, png }) => {
    const canvas = element as HTMLCanvasElement
    const pixels = canvas.getContext("2d")!.getImageData(0, 0, canvas.width, 1).data
    if (pixels.some((value, index) => index % 4 === 3 && value > 2)) return -1
    const image = new Image()
    image.src = `data:image/png;base64,${png}`
    await image.decode()
    const sample = document.createElement("canvas").getContext("2d")!
    sample.imageSmoothingEnabled = false
    sample.drawImage(image, 0, 0, 256, 1)
    const row = sample.getImageData(0, 0, 256, 1).data
    return Array.from(code).filter((bit, index) => {
      const offset = index * 8
      const delta = row[offset] - row[offset + 2] - row[offset + 4] + row[offset + 6]
      return bit === "1" ? delta >= 2 : delta <= -2
    }).length
  }, { code, png: screenshot.toString("base64") })
  expect(matches).toBeGreaterThanOrEqual(112)
}

test("Mac desktop paint proof survives zoom, modal and inner scrolling without a corner block", async ({ page, browserName }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "platform", { value: "MacIntel" }))
  await page.emulateMedia({ reducedMotion: "reduce" })
  await page.setViewportSize({ width: 1280, height: 680 })
  await page.goto("/?shell=desktop")
  await expect(page.getByRole("banner").first()).toBeVisible()
  for (const target of ["html", "body", "#root"]) {
    await expect(page.locator(target)).toHaveCSS("overscroll-behavior-y", "none")
    await expect(page.locator(target)).toHaveCSS("overflow-y", "hidden")
  }
  await checkProbe(page, "100%")
  if (browserName === "chromium") {
    const session = await page.context().newCDPSession(page)
    await session.send("Emulation.setPageScaleFactor", { pageScaleFactor: 1.25 })
    await checkProbe(page, "100%")
    expect(await page.locator("#zwai-paint").evaluate(edge =>
      Math.abs(edge.getBoundingClientRect().width - window.visualViewport!.width))).toBeLessThan(1)
    await session.send("Emulation.setPageScaleFactor", { pageScaleFactor: 1 })
    await session.detach()
  }
  await page.mouse.move(10, 120)
  await page.mouse.wheel(0, -600)
  await checkProbe(page, "110%")
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  const settings = page.getByRole("dialog")
  await expect(settings).toBeVisible()
  await checkProbe(page, "125%")
  await expect.poll(() => settings.evaluate(root => {
    const pane = Array.from(root.querySelectorAll<HTMLElement>("*")).find(element =>
      element.clientHeight > 0 && element.scrollHeight > element.clientHeight + 8 && /(auto|scroll)/.test(getComputedStyle(element).overflowY))
    if (!pane) return 0
    pane.scrollTop = 120
    return pane.scrollTop
  })).toBeGreaterThan(0)
  await settings.getByRole("button", { name: "Back to app" }).click()
  await expect(settings).toBeHidden()
  await page.setViewportSize({ width: 420, height: 640 })
  await page.emulateMedia({ colorScheme: "dark" })
  await page.evaluate(() => {
    const modal = document.createElement("dialog")
    modal.textContent = "Confirm"
    document.body.append(modal)
    modal.showModal()
  })
  await checkProbe(page, "100%")
  await page.keyboard.press("Escape")
  await expect(page.locator("dialog:modal")).toHaveCount(0)
  expect(await page.evaluate(() => window.scrollY)).toBe(0)
})

test("ordinary web windows keep their existing viewport behavior", async ({ page }) => {
  await page.goto("/")
  await expect(page.getByRole("banner").first()).toBeVisible()
  await expect(page.locator("html")).not.toHaveClass(/mac-desktop/)
})
