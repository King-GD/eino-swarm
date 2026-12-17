import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"

const source = readFileSync(new URL("../../internal/desktop/recovery_probe.go", import.meta.url), "utf8")
const template = source.match(/return fmt\.Sprintf\(`([\s\S]*?)`, origin, string\(payload\)\)/)?.[1]
if (!template) throw new Error("missing native recovery probe")

async function checkProbe(page: Page, zoom: string) {
  const payload = { type: "zwai:recovery", session: "desktop", generation: 2, challenge: zoom, document: 0 }
  const script = template!.replace("%s", JSON.stringify(new URL(page.url()).origin)).replace("%s", JSON.stringify(payload))
  const result = await page.evaluate(async ({ script, zoom }) => {
    document.documentElement.style.zoom = zoom
    const messages: string[] = []
    const host = window as Window & { _wails?: { invoke: (message: string) => void } }
    const previous = host._wails
    host._wails = { invoke: message => messages.push(message) }
    try {
      const observer = new MutationObserver(() => {})
      observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true })
      window.eval(script)
      const mutations = observer.takeRecords().length
      observer.disconnect()
      await new Promise(requestAnimationFrame)
      const early = messages.some(message => message.includes('"challenge"'))
      await new Promise(requestAnimationFrame)
      const receipt = messages.find(message => message.includes('"challenge"'))
      return { mutations, early, receipt: receipt && JSON.parse(receipt) }
    } finally {
      host._wails = previous
    }
  }, { script, zoom })
  expect(result).toMatchObject({ mutations: 0, early: false, receipt: payload })
  await expect(page.locator("#zwai-native-render-probe")).toHaveCount(0)
}

test("Mac desktop probes leave the corner untouched across zoom, modal and inner scrolling", async ({ page }) => {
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
