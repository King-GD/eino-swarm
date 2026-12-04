import { expect, test } from "@playwright/test"

test("home centers the input in the conversation pane at different window sizes", async ({ page }) => {
  await page.goto("/")
  const stage = page.getByTestId("composer-stage")
  await expect(stage.locator("#welcome-title")).toBeVisible()
  for (const viewport of [{ width: 1440, height: 900 }, { width: 820, height: 480 }]) {
    await page.setViewportSize(viewport)
    const pane = (await stage.boundingBox())!
    const input = (await stage.locator("[data-composer-box]").boundingBox())!
    expect(Math.abs(input.y + input.height / 2 - pane.y - pane.height / 2)).toBeLessThan(2)
    expect(Math.abs(input.x + input.width / 2 - pane.x - pane.width / 2)).toBeLessThan(2)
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
    await page.getByTestId("composer-input").focus()
    await expect.poll(async () => {
      const shadow = await box.evaluate(element => getComputedStyle(element).boxShadow)
      if (shadow === "none") return []
      // Chromium serializes transparent Tailwind shadow layers as rgba().
      const layers = shadow.split(/,(?![^()]*\))/)
      return layers.filter(layer => !/rgba\([^)]*,\s*0\)/.test(layer))
    }, { message: "FOFA input should have no visible shadow layers" }).toEqual([])
    // The sidebar can still be moving after resize. Measure both rectangles
    // in the same frame and keep the exact settled spacing requirement.
    await expect.poll(() => send.evaluate(button => {
      const frame = button.closest("[data-composer-box]")!.getBoundingClientRect()
      const rect = button.getBoundingClientRect()
      return [rect.width, rect.height, Math.round(frame.right - rect.right), Math.round(frame.bottom - rect.bottom)]
    })).toEqual([28, 28, 19, 12])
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
  test(`FOFA home keeps the earth below the suggestions in ${theme} mode`, async ({ page }, info) => {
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
    await expect(stage.locator(".wb-home-earth")).toBeVisible()
    const earth = await stage.locator(".wb-home-earth").boundingBox()
    const ideas = await stage.locator(".wb-ideas").boundingBox()
    expect(earth!.y).toBeGreaterThanOrEqual(ideas!.y + ideas!.height)
    await page.screenshot({ path: info.outputPath(`home-${theme}.png`), animations: "disabled" })
    expect(earthRequests.length).toBeGreaterThan(0)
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

for (const theme of ["light", "dark"] as const) {
  test(`FOFA launch and sidebar artwork follow the ${theme} theme`, async ({ page }) => {
    await page.addInitScript(mode => localStorage.setItem("zwai.theme", mode), theme)
    await page.route("**/api/update*", route => route.fulfill({ json: { status: "current" } }))
    const launch = page.waitForResponse(response =>
      response.url().endsWith(`/fofa-one-launch-${theme}.svg`) && response.ok(),
    )
    await page.goto("/?shell=desktop")
    await launch
    await expect(page.locator(".fofa-launch-lockup .fofa-alpha")).toHaveText("Alpha")
    await expect(page.locator(".fofa-one-launch")).toHaveCount(0)
    const logo = page.locator(".wb-brand img:visible")
    const toggle = page.locator("[data-sidebar-toggle]")
    async function expectArtwork(shape: "logo" | "mark") {
      const badge = page.getByRole("img", { name: "FOFA One Alpha" }).getByText("Alpha")
      await expect(badge).toBeVisible()
      await expect(logo).toHaveClass(`wb-${shape}-${theme}`)
      await logo.evaluate((image: HTMLImageElement) => image.decode())
    }
    await expectArtwork("logo")
    await toggle.click()
    await expectArtwork("mark")
    await toggle.click()
    await expectArtwork("logo")
  })
}

test("FOFA keeps live progress below the header and folds it on completion and reload", async ({ page, request }) => {
  const { freshConversation, send, waitForIdle, reloadOpenConversation } = await import("./session")
  const original = (await (await request.get("/api/settings")).json()).settings.ui
  try {
    await expect(await request.put("/api/settings", { data: { ui: { ...original, palette: "fofa", transcript_mode: "user" } } })).toBeOK()
    await freshConversation(page)
    await send(page, "Look at this from two angles and merge the findings")
    const transcript = page.getByTestId("transcript")
    const answers = transcript.getByTestId("assistant-message")
    await expect(answers.first()).toBeVisible()
    const live = transcript.getByTestId("heartbeat")
    await expect(live).toBeVisible()
    expect((await live.boundingBox())!.y).toBeLessThan((await answers.first().boundingBox())!.y)
    await expect(transcript.getByTestId("thought-toggle")).toHaveCount(0)
    await waitForIdle(page)
    const fold = transcript.getByTestId("turn-process")
    await expect(fold).toHaveAttribute("aria-expanded", "false")
    await expect(answers).toHaveCount(1)
    await expect(answers).toContainText("Two sub-agents ran in parallel")
    await fold.click()
    await expect(answers.nth(1)).toBeVisible()
    await reloadOpenConversation(page)
    await expect(fold).toHaveAttribute("aria-expanded", "false")
    await expect(answers).toHaveCount(1)
  } finally {
    await request.put("/api/settings", { data: { ui: original } })
  }
})

test("shrinking folds the inspector then the list and restores desktop choices", async ({ page }) => {
  const { freshConversation, send, waitForIdle } = await import("./session")
  const resize = (width: number) => page.setViewportSize({ width, height: 800 })
  const list = page.locator("[data-sidebar-toggle]")
  const panel = page.getByTestId("side-panel")
  const toggle = page.getByRole("button", { name: "Toggle side panel" })
  await resize(1255)
  await freshConversation(page)
  await send(page, "Check the responsive conversation layout")
  await waitForIdle(page)
  await expect(panel).toBeVisible()
  await toggle.click()
  await toggle.click()
  await resize(1080)
  await expect(panel).toBeHidden()
  await expect(list).toHaveAttribute("aria-expanded", "true")
  await resize(980)
  await expect(list).toHaveAttribute("aria-expanded", "false")
  await list.click()
  await expect(list).toHaveAttribute("aria-expanded", "true")
  await list.click()
  await toggle.click()
  await expect(panel).toBeVisible()
  await resize(1255)
  await expect(list).toHaveAttribute("aria-expanded", "true")
  await expect(panel).toBeVisible()
  await toggle.click()
  await list.click()
  await resize(980)
  await expect(panel).toBeHidden()
  await resize(1255)
  await expect(panel).toBeHidden()
  await expect(list).toHaveAttribute("aria-expanded", "false")
})
