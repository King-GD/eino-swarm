import { expect, test } from "@playwright/test"
import { COMPACT_WORKSPACE_MAX } from "../src/lib/breakpoints"

test("home centers the input in the conversation pane at different window sizes", async ({ page }) => {
  await page.goto("/")
  const stage = page.getByTestId("composer-stage")
  await expect(stage.locator("#welcome-title")).toBeVisible()
  for (const viewport of [{ width: 1440, height: 900 }, { width: 820, height: 480 }]) {
    await page.setViewportSize(viewport)
    // Shrinking from 1440 to 820 crosses COMPACT_WORKSPACE_MAX and animates the
    // sidebar to its rail; measure both rects in one layout pass once settled.
    await expect.poll(async () => {
      return stage.evaluate((el, { width, height, expanded }) => {
        if (window.innerWidth !== width || window.innerHeight !== height) return Number.POSITIVE_INFINITY
        const sidebar = document.querySelector<HTMLElement>("[data-testid='conversation-list']")
        if (!sidebar || sidebar.getAttribute("data-expanded") !== expanded) return Number.POSITIVE_INFINITY
        if (sidebar.getAnimations().some(a => a instanceof CSSTransition && a.transitionProperty === "width")) {
          return Number.POSITIVE_INFINITY
        }
        const box = el.querySelector<HTMLElement>("[data-composer-box]")
        if (!box) return Number.POSITIVE_INFINITY
        const pane = el.getBoundingClientRect()
        const input = box.getBoundingClientRect()
        return Math.max(
          Math.abs(input.y + input.height / 2 - pane.y - pane.height / 2),
          Math.abs(input.x + input.width / 2 - pane.x - pane.width / 2),
        )
      }, { width: viewport.width, height: viewport.height, expanded: String(viewport.width > COMPACT_WORKSPACE_MAX) })
    }).toBeLessThan(2)
    await expect(stage.locator(".wb-idea").last()).toBeInViewport({ ratio: 1 })
  }
})

for (const theme of ["light", "dark"] as const) {
  test(`home uses FOFA surfaces and the current account name in ${theme} mode`, async ({ page }, info) => {
    await page.setViewportSize({ width: 887, height: 1176 })
    await page.addInitScript(mode => localStorage.setItem("zwai.theme", mode), theme)
    await page.route("**/api/meta", async route => {
      const response = await route.fetch()
      const meta = await response.json()
      await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, palette: "fofa" } } })
    })
    const remote = { enabled: true, hub_url: "https://example.test", auth_mode: "account" }
    await page.route("**/api/settings", async route => {
      if (route.request().method() !== "GET") return route.continue()
      const response = await route.fetch()
      const data = await response.json()
      await route.fulfill({ response, json: { ...data, settings: { ...data.settings, remote: { ...data.settings.remote, ...remote } } } })
    })
    await page.route("**/api/remote/status", route => route.fulfill({
      json: { ...remote, has_token: true, online: true,
        login: { state: "authorized", display_name: "Alex" } },
    }))
    await page.goto("/")
    const title = page.locator("#welcome-title")
    await expect(title).toHaveText("Hello, Alex")
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    await expect(page.getByTestId("thread-title")).toHaveCount(0)
    const corners = await page.locator(".wb-conversation-surface").evaluate(el => {
      const style = getComputedStyle(el)
      return [style.borderTopRightRadius, style.borderBottomRightRadius, style.marginRight]
    })
    expect(corners).toEqual(["0px", "0px", "0px"])
    const box = page.locator("[data-composer-box]")
    const edge = await box.evaluate(el => getComputedStyle(el).backgroundImage)
    // Read both theme tokens through the browser's own color serialization.
    const [lead, ink] = await page.evaluate(tokens => {
      const probe = document.createElement("span")
      document.body.append(probe)
      const colors = tokens.map(token => {
        probe.style.color = `hsl(var(${token}))`
        return getComputedStyle(probe).color
      })
      probe.remove()
      return colors
    }, [theme === "light" ? "--brand-from" : "--brand-to", "--primary"])
    expect(lead).toMatch(/^rgb\(/)
    expect(edge).toContain(`96deg, ${lead}`)
    const send = box.getByRole("button", { name: "Send", exact: true })
    const glyph = send.locator(".wb-submit-icon")
    for (const width of [1524, 1525]) {
      await page.setViewportSize({ width, height: 1212 })
      await expect.poll(async () => {
        const rect = await glyph.boundingBox()
        return rect !== null && Number.isInteger(rect.x)
      }).toBe(true)
    }
    await page.setViewportSize({ width: 887, height: 1176 })
    await expect(send).toBeDisabled()
    await expect(send).toHaveCSS("opacity", "1")
    await expect(glyph).toHaveCSS("color", ink)
    await expect.poll(async () => {
      const shadow = await box.evaluate(element => getComputedStyle(element).boxShadow)
      if (shadow === "none") return []
      // Chromium serializes transparent Tailwind shadow layers as rgba().
      const layers = shadow.split(/,(?![^()]*\))/)
      return layers.filter(layer => !/rgba\([^)]*,\s*0\)/.test(layer))
    }, { message: "FOFA input should have no visible shadow layers" }).toEqual([])
    // Returning from 1525 to 887 crosses COMPACT_WORKSPACE_MAX and animates the
    // sidebar to its rail; measure both rects in one layout pass once settled.
    await expect.poll(async () => {
      return box.evaluate(element => {
        const submit = element.querySelector<HTMLButtonElement>("button[aria-label='Send']")
        if (!submit) return null
        const frame = element.getBoundingClientRect()
        const button = submit.getBoundingClientRect()
        return {
          width: Math.round(button.width),
          height: Math.round(button.height),
          rightInset: Math.round(frame.right - button.right),
          bottomInset: Math.round(frame.bottom - button.bottom),
        }
      })
    }).toEqual({ width: 28, height: 28, rightInset: 19, bottomInset: 12 })
    await page.screenshot({ path: info.outputPath(`home-${theme}.png`), animations: "disabled" })
    await page.getByTestId("composer-input").fill("Check this workspace")
    await expect(send).toBeEnabled()
    await send.hover()
    await expect(send).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
    await expect(glyph).toHaveCSS("color", ink)
    await page.mouse.down()
    await expect(send).toHaveCSS("scale", "none")
    await expect(glyph).toHaveCSS("color", ink)
    await page.mouse.up()
    await expect(page.getByTestId("thread-title")).toBeVisible()
    await expect(title).toHaveCount(0)
  })
}

for (const theme of ["light", "dark"] as const) {
  test(`FOFA home has no earth background in ${theme} mode`, async ({ page }, info) => {
    const earthRequests: string[] = []
    page.on("request", request => {
      if (request.url().includes("fofa-earth")) earthRequests.push(request.url())
    })
    await page.setViewportSize({ width: 887, height: 1176 })
    await page.addInitScript(mode => localStorage.setItem("zwai.theme", mode), theme)
    await page.route("**/api/meta", async route => {
      const response = await route.fetch()
      const meta = await response.json()
      await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, palette: "fofa" } } })
    })
    await page.goto("/")
    await expect(page.locator("#welcome-title")).toBeVisible()
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    expect(await page.locator("html").evaluate(el => el.classList.contains("dark"))).toBe(theme === "dark")
    const stage = page.getByTestId("composer-stage")
    await expect(stage.locator(".wb-home-earth")).toHaveCount(0)
    await page.screenshot({ path: info.outputPath(`home-${theme}.png`), animations: "disabled" })
    expect(earthRequests).toEqual([])
    await stage.locator(".wb-idea").first().click()
    await expect(page.getByTestId("composer-input")).not.toHaveValue("")
  })
}

test("home shows no earth outside the FOFA palette", async ({ page }) => {
  await page.goto("/")
  await expect(page.locator("#welcome-title")).toBeVisible()
  await expect(page.locator("html")).not.toHaveAttribute("data-palette", "fofa")
  await expect(page.getByTestId("composer-stage").locator(".wb-home-earth")).toHaveCount(0)
})

test("new conversation keeps the welcome surface mounted while its log loads", async ({ page }) => {
  await page.goto("/")
  const heading = page.locator("#welcome-title")
  const dock = page.getByTestId("composer-dock")
  await expect(heading).toBeVisible()
  const welcome = await heading.elementHandle()
  const before = await dock.boundingBox()
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  await page.route("**/api/threads/*/log?**", async route => { await pending; await route.continue() })
  const requested = page.waitForRequest("**/api/threads/*/log?**")
  await page.getByRole("button", { name: "New conversation", exact: true }).click()
  try {
    await requested
    await expect(dock).toHaveCSS("opacity", "1")
    await expect(page.getByTestId("transcript")).toHaveCount(0)
    await expect(page.getByTestId("side-panel")).toHaveCount(0)
    expect(await welcome!.evaluate(el => el.isConnected)).toBe(true)
    expect(await dock.boundingBox()).toEqual(before)
  } finally { release() }
  await expect(page.getByTestId("composer-input")).toBeEnabled()
  await expect(page.getByTestId("composer-input")).toBeFocused()
})

test("sidebar width reverses in place and respects reduced motion", async ({ page }) => {
  await page.setViewportSize({ width: 1807, height: 1214 })
  await page.emulateMedia({ reducedMotion: "no-preference" })
  await page.goto("/")
  const toggle = page.locator("[data-sidebar-toggle]")
  const list = page.getByTestId("conversation-list")
  const start = (await toggle.boundingBox())!
  const expanded = (await list.boundingBox())!.width
  await toggle.click()
  const midway = await list.evaluate(el => {
    const transition = el.getAnimations().find(a => a instanceof CSSTransition && a.transitionProperty === "width")
    if (!transition) return null
    transition.pause()
    transition.currentTime = Number(transition.effect!.getTiming().duration) / 2
    return el.getBoundingClientRect().width
  })
  expect(midway).not.toBeNull()
  expect(midway!).toBeLessThan(expanded)
  expect(midway!).toBeGreaterThan(40)
  await toggle.click()
  await expect.poll(async () => (await list.boundingBox())!.width).toBe(expanded)
  expect((await toggle.boundingBox())!.x).toBe(start.x)
  await page.emulateMedia({ reducedMotion: "reduce" })
  await toggle.focus()
  await page.keyboard.press("ControlOrMeta+b")
  await expect(toggle).toHaveAttribute("aria-expanded", "false")
  expect(await list.evaluate(el => el.getAnimations().length)).toBe(0)
  await expect(toggle).toBeFocused()
})

test("shrinking folds the inspector, then the list, and restores the desktop layout", async ({ page }) => {
  const { freshConversation, send, waitForIdle } = await import("./session")
  const resize = (width: number) => page.setViewportSize({ width, height: 800 })
  const list = page.locator("[data-sidebar-toggle]")
  const panel = page.getByTestId("side-panel")
  const toggle = page.getByRole("button", { name: "Toggle side panel", exact: true })
  await resize(1255)
  await freshConversation(page)
  await send(page, "Check the responsive conversation layout")
  await waitForIdle(page)
  await expect(panel).toBeVisible()
  // Open and close it once so the desktop choice is explicitly "open".
  await toggle.click()
  await toggle.click()
  await expect(panel).toBeVisible()
  // The docked panel folds before the list: 1040–1119 keeps the list.
  await resize(1080)
  await expect(panel).toBeHidden()
  await expect(list).toHaveAttribute("aria-expanded", "true")
  // Below 1040 the list folds to its rail, and a narrow window can reopen it
  // without becoming the desktop preference.
  await resize(980)
  await expect(list).toHaveAttribute("aria-expanded", "false")
  await list.click()
  await expect(list).toHaveAttribute("aria-expanded", "true")
  await list.click()
  await expect(list).toHaveAttribute("aria-expanded", "false")
  await toggle.click()
  await expect(panel).toBeVisible()
  // Widening restores the wide layout the reader left, not the narrow one.
  await resize(1255)
  await expect(list).toHaveAttribute("aria-expanded", "true")
  await expect(panel).toBeVisible()
  // A desktop choice of "hidden" survives a round trip through a narrow window.
  await toggle.click()
  await list.click()
  await expect(panel).toBeHidden()
  await resize(980)
  await expect(panel).toBeHidden()
  await resize(1255)
  await expect(panel).toBeHidden()
  await expect(list).toHaveAttribute("aria-expanded", "false")
})

test("FOFA user bubbles retain their surface in both themes", async ({ page }) => {
  const { freshConversation, send } = await import("./session")
  await page.addInitScript(() => localStorage.setItem("zwai.theme", "system"))
  await page.route("**/api/meta", async route => {
    const response = await route.fetch()
    const meta = await response.json()
    await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, palette: "fofa" } } })
  })
  await page.emulateMedia({ colorScheme: "dark" })
  await freshConversation(page)
  await send(page, "Check how this request appears in each theme.")
  const bubble = page.getByTestId("user-message").first()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  await expect(bubble).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  await expect(bubble).toHaveCSS("color", "rgb(255, 255, 255)")
  await expect(bubble).toHaveCSS("border-left-width", "0px")

  await page.emulateMedia({ colorScheme: "light" })
  await expect(bubble).toHaveCSS("background-image", /linear-gradient.*linear-gradient/)
})

test("zwai dark user bubbles keep the original neutral colors", async ({ page }) => {
  const { freshConversation, send } = await import("./session")
  await page.addInitScript(() => localStorage.setItem("zwai.theme", "dark"))
  await freshConversation(page)
  await send(page, "Check the original dark message colors.")
  const bubble = page.getByTestId("user-message").first()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "zwai")
  await expect(bubble).toHaveCSS("color", "rgb(242, 242, 242)")
  await expect(bubble).toHaveCSS("background-color", "rgb(36, 36, 40)")
})
