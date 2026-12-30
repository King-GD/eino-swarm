import { expect, test, type Page } from "@playwright/test"

import { editorText, waitForDraftSaved } from "./session"
import { pinTheme } from "./theme"

/** The title can appear while the home draft is still marked as sending.
 * Closing the page then leaves the next window with an uncertain send. */
async function waitForHomeClear(page: Page) {
  const response = await page.waitForResponse(res =>
    res.request().method() === "DELETE" && new URL(res.url()).pathname === "/api/composer/drafts/new%3Ahome")
  expect(response.status()).toBe(200)
  expect((await response.json()).draft).toMatchObject({ key: "new:home", state: "editing", text: "", files: [] })
}

for (const hasProjects of [true, false]) {
  test(`home applies appearance while the ${hasProjects ? "populated" : "empty"} project list loads`, async ({ page, request }) => {
    const projectName = "Project on slow startup"
    let projectId: string | undefined
    if (hasProjects) {
      const created = await request.post("/api/projects", { data: { name: projectName } })
      await expect(created).toBeOK()
      projectId = (await created.json()).project.id
    }
    let releaseProjects!: () => void
    let releaseSchedules!: () => void
    const projectsPending = new Promise<void>(resolve => { releaseProjects = resolve })
    const schedulesPending = new Promise<void>(resolve => { releaseSchedules = resolve })
    try {
      // Only this browser gets the override. The server locale and palette
      // stay available to the other tests unchanged.
      await page.route("**/api/meta", async route => {
        const response = await route.fetch()
        const meta = await response.json()
        await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, locale: "zh", palette: "fofa" } } })
      })
      await page.route("**/api/projects", async route => {
        await projectsPending
        if (hasProjects) await route.continue()
        else await route.fulfill({ json: { projects: [] } })
      })
      await page.route("**/api/schedules", async route => {
        await schedulesPending
        await route.continue()
      })

      const projectsRequested = page.waitForRequest("**/api/projects")
      await page.goto("/")
      await projectsRequested
      const list = page.getByTestId("project-list")
      const empty = list.getByText(/A project shares a folder|项目提供共享目录/)
      const root = page.locator("html")
      await expect(list).toBeVisible()
      await expect(empty).toHaveCount(0, { timeout: 1500 })
      await expect(root).toHaveAttribute("lang", "zh-CN", { timeout: 5000 })
      await expect(root).toHaveAttribute("data-palette", "fofa")
      await expect(page.getByRole("button", { name: "新对话", exact: true })).toBeVisible()

      const schedulesRequested = page.waitForRequest("**/api/schedules")
      releaseProjects()
      await schedulesRequested
      if (hasProjects) {
        await expect(list.getByRole("button", { name: projectName, exact: true })).toBeVisible()
        await expect(empty).toHaveCount(0)
      } else {
        await expect(empty).toBeVisible()
      }
      await expect(root).toHaveAttribute("lang", "zh-CN")
      await expect(root).toHaveAttribute("data-palette", "fofa")

      const schedulesResponse = page.waitForResponse("**/api/schedules")
      releaseSchedules()
      expect((await schedulesResponse).ok()).toBe(true)
    } finally {
      releaseProjects()
      releaseSchedules()
      await page.unrouteAll({ behavior: "wait" })
      if (projectId) await expect(await request.delete(`/api/projects/${projectId}`)).toBeOK()
    }
  })
}

test("home centers the input in the conversation pane at different window sizes", async ({ page }) => {
  await page.goto("/")
  const stage = page.getByTestId("composer-stage")
  await expect(stage.locator("#welcome-title")).toBeVisible()
  for (const viewport of [{ width: 1440, height: 900 }, { width: 820, height: 480 }]) {
    await page.setViewportSize(viewport)
    // Crossing the compact sidebar breakpoint animates the rail width; wait for
    // both boxes to settle in the same layout frame.
    await expect.poll(async () => {
      return stage.evaluate(el => {
        const box = el.querySelector("[data-composer-box]")
        if (!box) return false
        const pane = el.getBoundingClientRect()
        const input = box.getBoundingClientRect()
        return (
          Math.abs(input.y + input.height / 2 - pane.y - pane.height / 2) < 2 &&
          Math.abs(input.x + input.width / 2 - pane.x - pane.width / 2) < 2
        )
      })
    }).toBe(true)
    await expect(stage.locator(".wb-idea").last()).toBeInViewport({ ratio: 1 })
  }
})

for (const theme of ["light", "dark"] as const) {
  test(`home uses FOFA surfaces and the current account name in ${theme} mode`, async ({ page }, info) => {
    await page.setViewportSize({ width: 887, height: 1176 })
    await pinTheme(page, theme, { palette: "fofa" })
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
    await Promise.all([waitForHomeClear(page), page.mouse.up()])
    await expect(page.getByTestId("thread-title")).toBeVisible()
    await expect(title).toHaveCount(0)
  })
}

for (const theme of ["light", "dark"] as const) {
  test(`FOFA home renders lightweight static earth and pulse beacons below suggestions in ${theme} mode`, async ({ page }, info) => {
    const earthRequests: string[] = []
    page.on("request", request => {
      if (request.url().includes("fofa-earth")) earthRequests.push(request.url())
    })
    await page.setViewportSize({ width: 887, height: 1176 })
    await page.emulateMedia({ colorScheme: theme === "dark" ? "light" : "dark" })
    await pinTheme(page, theme, { palette: "fofa" })
    const poster = page.waitForResponse(response => response.url().includes(`fofa-earth-${theme}-`))
    await page.goto("/")
    await expect(page.locator("#welcome-title")).toBeVisible()
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    expect(await page.locator("html").evaluate(el => el.classList.contains("dark"))).toBe(theme === "dark")
    expect((await poster).ok()).toBe(true)
    const stage = page.getByTestId("composer-stage")
    const earth = stage.locator(".wb-home-earth")
    await expect(earth).toBeVisible()
    await expect(earth.locator(".wb-earth-pulse")).toHaveCount(3)
    await expect(earth.locator("canvas")).toHaveCount(0)
    const earthBox = (await earth.boundingBox())!
    const ideasBox = (await stage.locator(".wb-ideas").boundingBox())!
    expect(earthBox.y).toBeGreaterThanOrEqual(ideasBox.y + ideasBox.height)
    // 887x1176 is tall and narrow, and below COMPACT_WORKSPACE_MAX the sidebar
    // sits on its rail. The earth's height cap must respect its 2.4 aspect
    // ratio against the available width, or the workspace scrolls sideways.
    await expect.poll(() => page.evaluate(() => {
      const stage = document.querySelector<HTMLElement>("[data-testid='composer-stage']")
      const earth = stage?.querySelector<HTMLElement>(".wb-home-earth")
      if (!stage || !earth) return null
      const scrollers = [document.documentElement, document.querySelector<HTMLElement>(".wb-conversation-surface"), stage]
      return {
        overflow: scrollers.map(el => el ? el.scrollWidth - el.clientWidth : null),
        earthInside: Math.ceil(earth.getBoundingClientRect().right) <= Math.ceil(stage.getBoundingClientRect().right),
      }
    }), { message: "FOFA home must not overflow horizontally at 887x1176" }).toEqual({ overflow: [0, 0, 0], earthInside: true })
    await page.screenshot({ path: info.outputPath(`home-${theme}.png`), animations: "disabled" })
    expect(earthRequests).toEqual([expect.stringContaining(`fofa-earth-${theme}-`)])
    await stage.locator(".wb-idea").first().click()
    await expect.poll(() => editorText(page.getByTestId("composer-input"))).not.toBe("")
    await waitForDraftSaved(page)
    await page.getByTestId("composer-input").fill("")
    await waitForDraftSaved(page)
  })
}

test("FOFA home earth stays inside the narrowest tall layout and clear of wrapped suggestions", async ({ page }) => {
  // Below the 600px container breakpoint the earth gets a smaller height cap;
  // that cap must respect both the 2.4 aspect ratio against width (320x970)
  // and wrapped suggestions on a narrow, short window (320x580).
  await page.setViewportSize({ width: 320, height: 970 })
  await pinTheme(page, "light", { palette: "fofa" })
  await page.goto("/")
  await expect(page.locator("#welcome-title")).toBeVisible()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  const stage = page.getByTestId("composer-stage")
  const earth = stage.locator(".wb-home-earth")
  const ideas = stage.locator(".wb-ideas")
  await expect(earth).toBeVisible()
  for (const vp of [{ width: 320, height: 970 }, { width: 320, height: 580 }]) {
    await page.setViewportSize(vp)
    await expect.poll(() => page.evaluate(() => {
      const s = document.querySelector<HTMLElement>("[data-testid='composer-stage']")
      const e = s?.querySelector<HTMLElement>(".wb-home-earth")
      const i = s?.querySelector<HTMLElement>(".wb-ideas")
      if (!s || !e || !i) return null
      const scrollers = [document.documentElement, document.querySelector<HTMLElement>(".wb-conversation-surface"), s]
      const er = e.getBoundingClientRect()
      const sr = s.getBoundingClientRect()
      const ir = i.getBoundingClientRect()
      return {
        overflow: scrollers.map(el => el ? el.scrollWidth - el.clientWidth : null),
        earthInside: Math.floor(er.left) >= Math.floor(sr.left) && Math.ceil(er.right) <= Math.ceil(sr.right),
        clearOfIdeas: er.height === 0 || er.y >= ir.y + ir.height,
      }
    }), { message: `FOFA home earth must fit without overflowing or overlapping ideas at ${vp.width}x${vp.height}` }).toEqual({
      overflow: [0, 0, 0],
      earthInside: true,
      clearOfIdeas: true,
    })
  }
})

test("FOFA home earth keeps a stable size while typing multiline text, attaching files, and clearing", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await pinTheme(page, "light", { palette: "fofa" })
  await page.goto("/")
  const title = page.locator("#welcome-title")
  await expect(title).toBeVisible()
  const stage = page.getByTestId("composer-stage")
  const box = stage.locator("[data-composer-box]")
  const input = page.getByTestId("composer-input")
  const earth = stage.locator(".wb-home-earth")
  const ideas = stage.locator(".wb-ideas")
  await expect(earth).toBeVisible()
  await expect(ideas).toBeVisible()
  await expect(earth).toHaveCSS("opacity", "1")

  const snapshot = async (expanded = true) => {
    // The rail animates across the compact breakpoint. Measure the earth
    // only after this viewport's sidebar state and width have settled.
    const list = page.getByTestId("conversation-list")
    await expect(list).toHaveAttribute("data-expanded", String(expanded))
    await expect.poll(() => list.evaluate(el => el.getAnimations().some(animation =>
      animation instanceof CSSTransition && animation.transitionProperty === "width",
    ))).toBe(false)
    const titleBox = (await title.boundingBox())!
    const composerBox = (await box.boundingBox())!
    const earthBox = (await earth.boundingBox())!
    const ideasBox = await ideas.boundingBox()
    const inputBox = (await input.boundingBox())!
    const stageBox = (await stage.boundingBox())!
    const overflow = await page.evaluate(() => {
      const s = document.querySelector<HTMLElement>("[data-testid='composer-stage']")
      return [document.documentElement, document.querySelector<HTMLElement>(".wb-conversation-surface"), s]
        .map(el => el ? el.scrollWidth - el.clientWidth : null)
    })
    return { titleBox, composerBox, earthBox, ideasBox, inputBox, stageBox, overflow }
  }

  try {
    const empty = await snapshot()
    expect(empty.earthBox.height).toBeGreaterThan(200)
    expect(empty.earthBox.y).toBeGreaterThanOrEqual(empty.ideasBox!.y + empty.ideasBox!.height)
    expect(empty.overflow).toEqual([0, 0, 0])

    const multiline = Array.from({ length: 12 }, (_, i) => `Line ${i + 1} of a longer request`).join("\n")
    const draftSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await input.fill(multiline)
    await expect.poll(async () => (await input.boundingBox())!.height).toBeGreaterThanOrEqual(195)
    await expect(ideas).toBeHidden()
    await expect(earth).toHaveCSS("opacity", "0.35")
    await draftSaved

    const filled = await snapshot()
    expect(Math.abs(filled.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
    expect(Math.abs(filled.composerBox.y - empty.composerBox.y)).toBeLessThan(1)
    expect(filled.composerBox.height).toBeGreaterThan(empty.composerBox.height + 100)
    expect(Math.abs(filled.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
    expect(Math.abs(filled.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
    expect(Math.abs(filled.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
    expect(Math.ceil(filled.earthBox.x + filled.earthBox.width)).toBeLessThanOrEqual(Math.ceil(filled.stageBox.x + filled.stageBox.width))
    expect(filled.overflow).toEqual([0, 0, 0])
    await expect(earth.locator(".wb-earth-pulse")).toHaveCount(3)

    // Attaching multiple files and dropping an image inside the composer keeps
    // the title, composer top edge, and dimmed earth completely stationary.
    const fileSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await page.getByTestId("file-input").setInputFiles([
      { name: "report.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n%test\n") },
      { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("draft notes") },
    ])
    await expect(page.getByTestId("composer-selection")).toBeVisible()
    await expect(page.getByTestId("composer-attachments")).toHaveCount(2)
    await fileSaved

    const imageSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await page.getByTestId("composer-drop").evaluate(async el => {
      const canvas = document.createElement("canvas")
      canvas.width = 32
      canvas.height = 32
      const ctx = canvas.getContext("2d")!
      ctx.fillStyle = "#2486ff"
      ctx.fillRect(0, 0, 32, 32)
      const blob = await new Promise<Blob>(resolve => canvas.toBlob(b => resolve(b!), "image/png"))
      const dt = new DataTransfer()
      dt.items.add(new File([blob], "preview.png", { type: "image/png" }))
      el.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: dt }))
    })
    await expect(page.getByTestId("composer-images")).toHaveCount(1)
    await imageSaved

    const combined = await snapshot()
    expect(Math.abs(combined.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
    expect(Math.abs(combined.composerBox.y - empty.composerBox.y)).toBeLessThan(1)
    expect(Math.abs(combined.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
    expect(Math.abs(combined.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
    expect(Math.abs(combined.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
    expect(combined.overflow).toEqual([0, 0, 0])
    await expect(ideas).toBeHidden()
    await expect(earth).toHaveCSS("opacity", "0.35")

    // On a short 820x480 window, the top anchor and bottom earth stay fixed
    // while overflow scrolls inside the stage rather than shrinking Row 1.
    await page.setViewportSize({ width: 820, height: 480 })
    const shortCombined = await snapshot(false)
    const scroll = await stage.evaluate(element => {
      const composer = element.querySelector("[data-slot=composer]")!
      const bottom = composer.getBoundingClientRect().bottom - element.getBoundingClientRect().top + element.scrollTop
      return { height: element.scrollHeight, limit: Math.max(element.clientHeight, Math.ceil(bottom) + 16) }
    })
    expect(scroll.height).toBeLessThanOrEqual(scroll.limit)
    await page.setViewportSize({ width: 1440, height: 900 })

    // Clear text and remove all files/images; suggestions and earth opacity restore.
    const textCleared = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await input.fill("")
    await textCleared
    await expect(ideas).toBeHidden()
    await expect(earth).toHaveCSS("opacity", "0.35")

    for (const name of ["preview.png", "report.pdf", "notes.txt"]) {
      const removed = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
      await page.getByRole("button", { name: `Remove ${name}`, exact: true }).click()
      await removed
    }
    await expect(page.getByTestId("composer-selection")).toHaveCount(0)
    await expect(ideas).toBeVisible()
    await expect(earth).toHaveCSS("opacity", "1")

    const restored = await snapshot()
    expect(Math.abs(restored.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
    expect(Math.abs(restored.composerBox.y - empty.composerBox.y)).toBeLessThan(1)
    expect(Math.abs(restored.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
    expect(Math.abs(restored.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
    expect(Math.abs(restored.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
    expect(restored.earthBox.y).toBeGreaterThanOrEqual(restored.ideasBox!.y + restored.ideasBox!.height)
    expect(restored.overflow).toEqual([0, 0, 0])

    // Compare short window empty vs heavy draft: Row 1 and earth stay fixed.
    await page.setViewportSize({ width: 820, height: 480 })
    const shortEmpty = await snapshot(false)
    expect(Math.abs(shortCombined.titleBox.y - shortEmpty.titleBox.y)).toBeLessThan(1)
    expect(Math.abs(shortCombined.composerBox.y - shortEmpty.composerBox.y)).toBeLessThan(1)
    expect(Math.abs(shortCombined.earthBox.width - shortEmpty.earthBox.width)).toBeLessThan(1)
    expect(Math.abs(shortCombined.earthBox.height - shortEmpty.earthBox.height)).toBeLessThan(1)
    expect(Math.abs(shortCombined.earthBox.y - shortEmpty.earthBox.y)).toBeLessThan(1)
  } finally {
    // Always leave the shared new:home draft clean if an assertion fails mid-test.
    if ((await editorText(input)) !== "") {
      const p = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok()).catch(() => undefined)
      await input.fill("")
      await p
    }
    while (await page.locator("[data-testid='composer-selection'] button").count() > 0) {
      const p = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok()).catch(() => undefined)
      await page.locator("[data-testid='composer-selection'] button").first().click()
      await p
    }
  }
})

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
  const input = page.getByTestId("composer-input")
  await expect(input).toBeFocused()
  await input.fill("Open the first turn")
  const cleared = waitForHomeClear(page)
  await input.press("Enter")
  try {
    await requested
    await expect(dock).toHaveCSS("opacity", "1")
    await expect(page.getByTestId("transcript")).toHaveCount(0)
    await expect(page.getByTestId("side-panel")).toHaveCount(0)
    expect(await welcome!.evaluate(el => el.isConnected)).toBe(true)
    expect(await dock.boundingBox()).toEqual(before)
  } finally { release() }
  await cleared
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
  await pinTheme(page, "system", { palette: "fofa" })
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
  await pinTheme(page, "dark")
  await freshConversation(page)
  await send(page, "Check the original dark message colors.")
  const bubble = page.getByTestId("user-message").first()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "zwai")
  await expect(bubble).toHaveCSS("color", "rgb(242, 242, 242)")
  await expect(bubble).toHaveCSS("background-color", "rgb(36, 36, 40)")
})

for (const theme of ["light", "dark"] as const) {
  test(`FOFA launch and sidebar artwork follow the ${theme} theme and skip on recovery`, async ({ page }) => {
    await pinTheme(page, theme)
    await page.route("**/api/update*", route => route.fulfill({ json: { status: "current" } }))
    const launch = page.waitForResponse(response =>
      response.url().endsWith(`/fofa-one-launch-${theme}.svg`) && response.ok(),
    )
    await page.goto("/?shell=desktop&pid=9001")
    await launch
    await expect(page.locator(".fofa-launch-lockup .fofa-alpha")).toHaveText("Alpha")
    // Pressing Escape skips the launch splash immediately instead of blocking.
    await page.keyboard.press("Escape")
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

    // Recovery successor launches skip the brand launch splash completely.
    await page.goto("/?shell=desktop&pid=9002&recovery=1")
    await expect(page.locator(".fofa-one-launch")).toHaveCount(0)
    await expect(page.locator("#welcome-title")).toBeVisible()
  })
}

for (const layout of [
  { name: "expanded", start: { width: 1440, height: 900 }, resize: { width: 1280, height: 860 }, expanded: "true" },
  { name: "collapsed", start: { width: 900, height: 720 }, resize: { width: 860, height: 700 }, expanded: "false" },
] as const) {
  test(`the launch exit fades in place with the ${layout.name} sidebar artwork visible through a resize`, async ({ page }) => {
    await page.setViewportSize(layout.start)
    await page.route("**/api/update*", route => route.fulfill({ json: { status: "current" } }))
    await page.addInitScript(() => {
      type Exit = {
        start: number; end: number; frames: number; hidden: number; resizedCovered: boolean
        calls: { target: string; keyframes: string; delay: number; duration: number }[]
      }
      const exit: Exit = { start: 0, end: 0, frames: 0, hidden: 0, resizedCovered: false, calls: [] }
      ;(window as unknown as { __launchExit: Exit }).__launchExit = exit
      addEventListener("resize", () => {
        if (exit.start && document.querySelector(".fofa-one-launch")) exit.resizedCovered = true
      })
      const shown = (element: Element) => {
        if (element.getBoundingClientRect().width <= 0) return false
        let opacity = 1
        for (let node: Element | null = element; node && node !== document.body; node = node.parentElement) {
          const style = getComputedStyle(node)
          if (style.visibility !== "visible" || style.display === "none") return false
          opacity *= Number(style.opacity)
        }
        return opacity > 0.99
      }
      const sample = () => {
        exit.frames++
        const logo = Array.from(document.querySelectorAll(".wb-brand img")).some(shown)
        const badge = Array.from(document.querySelectorAll(".wb-brand .fofa-alpha")).some(shown)
        if (!logo || !badge) exit.hidden++
        if (document.querySelector(".fofa-one-launch")) requestAnimationFrame(sample)
        else exit.end = performance.now()
      }
      const animate = Element.prototype.animate
      Element.prototype.animate = function (keyframes, options) {
        if (this.closest(".fofa-one-launch")) {
          const timing = typeof options === "object" ? options : {}
          exit.calls.push({
            target: this.className,
            keyframes: JSON.stringify(keyframes),
            delay: Number(timing.delay ?? 0),
            duration: Number(timing.duration ?? options ?? 0),
          })
          if (!exit.start) {
            exit.start = performance.now()
            sample()
          }
        }
        return animate.call(this, keyframes, options)
      }
    })
    await page.goto(`/?shell=desktop&pid=${layout.name === "expanded" ? 9010 : 9011}`)
    await expect(page.locator(".fofa-one-launch")).toBeVisible()
    await expect(page.getByTestId("conversation-list")).toHaveAttribute("data-expanded", layout.expanded)
    await page.waitForFunction(() => (window as unknown as { __launchExit: { start: number } }).__launchExit.start > 0, null, { timeout: 8000 })
    await page.setViewportSize(layout.resize)
    await expect(page.locator(".fofa-one-launch")).toHaveCount(0)
    await page.waitForFunction(() => (window as unknown as { __launchExit: { end: number } }).__launchExit.end > 0)

    const exit = await page.evaluate(() => (window as unknown as { __launchExit: unknown }).__launchExit) as {
      start: number; end: number; frames: number; hidden: number; resizedCovered: boolean
      calls: { target: string; keyframes: string; delay: number; duration: number }[]
    }
    const lockup = exit.calls.find(call => call.target.includes("fofa-launch-lockup"))
    const cover = exit.calls.find(call => call.target.includes("fofa-one-launch"))
    expect(lockup).toBeTruthy()
    expect(cover).toBeTruthy()
    expect(exit.calls.map(call => call.keyframes).join()).not.toContain("translate")
    // The wordmark scales down slightly while it fades.
    const scales = [...lockup!.keyframes.matchAll(/scale\(([\d.]+)\)/g)].map(match => Number(match[1]))
    expect(scales.at(-1)).toBeGreaterThan(0.9)
    expect(scales.at(-1)).toBeLessThan(1)
    // The cover starts dissolving before the wordmark has finished fading.
    expect(cover!.delay).toBeGreaterThan(0)
    expect(cover!.delay).toBeLessThan(lockup!.duration)
    // A resize while the cover is still up does not cut the exit short.
    expect(exit.resizedCovered).toBe(true)
    expect(exit.end - exit.start).toBeGreaterThanOrEqual((cover!.delay + cover!.duration) * 0.9)
    // The sidebar logo and badge stay fully visible on every sampled frame.
    expect(exit.frames).toBeGreaterThan(3)
    expect(exit.hidden).toBe(0)
  })
}

test("FOFA light sidebar keeps the Alpha badge superscripted and matches the Settings rail surface", async ({ page }) => {
  await pinTheme(page, "light", { palette: "fofa" })
  await page.goto("/")
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  const sidebar = page.getByTestId("conversation-list")
  const brand = sidebar.locator(".wb-brand")
  const logo = brand.locator("img:visible")
  const badge = brand.getByRole("img", { name: "FOFA One Alpha" }).getByText("Alpha")
  const search = brand.getByRole("button", { name: "Search conversations" })
  const newChat = sidebar.getByRole("button", { name: "New conversation", exact: true })

  async function expectSuperscript() {
    await expect(sidebar).toHaveAttribute("data-expanded", "true")
    await expect(logo).toBeVisible()
    await expect(badge).toBeVisible()
    await logo.evaluate((img: HTMLImageElement) => img.decode())
    await expect(async () => {
      const [sbBox, brandBox, logoBox, badgeBox, searchBox, newChatBox] = await Promise.all([
        sidebar.boundingBox(),
        brand.boundingBox(),
        logo.boundingBox(),
        badge.boundingBox(),
        search.boundingBox(),
        newChat.boundingBox(),
      ])
      expect(sbBox && brandBox && logoBox && badgeBox && searchBox && newChatBox).toBeTruthy()
      expect(badgeBox!.x).toBeGreaterThanOrEqual(logoBox!.x + logoBox!.width - 2)
      expect(badgeBox!.x + badgeBox!.width).toBeLessThan(searchBox!.x)
      expect(searchBox!.x).toBeGreaterThanOrEqual(brandBox!.x)
      expect(searchBox!.x + searchBox!.width).toBeLessThanOrEqual(brandBox!.x + brandBox!.width + 0.5)
      expect(badgeBox!.x + badgeBox!.width).toBeLessThanOrEqual(brandBox!.x + brandBox!.width + 0.5)
      expect(badgeBox!.y).toBeLessThan(logoBox!.y)
      expect(badgeBox!.y).toBeGreaterThanOrEqual(sbBox!.y)
      expect(badgeBox!.height).toBeLessThan(logoBox!.height * 0.55)
      expect(badgeBox!.y + badgeBox!.height).toBeLessThan(logoBox!.y + logoBox!.height / 2)
      expect(brandBox!.y + brandBox!.height).toBeLessThanOrEqual(newChatBox!.y)
    }).toPass({ timeout: 4000 })
  }

  await expectSuperscript()

  // FOFA light sidebar surface matches Settings rail and separates from the white conversation canvas.
  const readRgb = (el: Element) => {
    const canvas = document.createElement("canvas")
    canvas.width = 1
    canvas.height = 1
    const ctx = canvas.getContext("2d")!
    ctx.fillStyle = getComputedStyle(el).backgroundColor
    ctx.fillRect(0, 0, 1, 1)
    return Array.from(ctx.getImageData(0, 0, 1, 1).data.slice(0, 3))
  }
  const [sidebarBg, surfaceBg] = await Promise.all([
    sidebar.evaluate(readRgb),
    page.locator(".wb-conversation-surface").evaluate(readRgb),
  ])
  expect(sidebarBg).not.toEqual(surfaceBg)

  await page.getByTestId("dest-rail").getByRole("button", { name: "Settings" }).click()
  const settingsRail = page.locator("[data-settings-rail]")
  await expect(settingsRail).toBeVisible()
  const settingsRailBg = await settingsRail.evaluate(readRgb)
  expect(sidebarBg).toEqual(settingsRailBg)
  await page.getByRole("button", { name: "Back to app" }).click()
  await expect(sidebar).toBeVisible()

  // Navigation items remain interactive and highlight cleanly.
  await search.click()
  const palette = page.getByRole("dialog").filter({ has: page.getByRole("combobox") })
  await expect(palette).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(palette).toHaveCount(0)

  const projects = page.getByTestId("dest-projects")
  const chats = page.getByTestId("dest-chats")
  await projects.click()
  await expect(projects).toHaveAttribute("aria-current", "page")
  await chats.click()
  await expect(chats).toHaveAttribute("aria-current", "page")
  await newChat.click()
  await expect(page.locator("#welcome-title")).toBeVisible()

  // Collapse, expand, and reload keep the superscript badge aligned without clipping or overflow.
  const toggle = page.locator("[data-sidebar-toggle]")
  await toggle.click()
  await expect(sidebar).toHaveAttribute("data-expanded", "false")
  await expect(badge).toBeVisible()
  await toggle.click()
  await expectSuperscript()
  await page.reload()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  await expectSuperscript()
})

test("FOFA home composer keeps the shared content font size across typing, submission, and font-size settings", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await pinTheme(page, "light", { palette: "fofa" })
  await page.goto("/")

  const stage = page.getByTestId("composer-stage")
  const box = stage.locator("[data-composer-box]")
  const input = page.getByTestId("composer-input")
  const toolbar = box.locator(".composer-toolbar")
  const title = page.locator("#welcome-title")
  await expect(title).toBeVisible()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")

  const readMetrics = () => input.evaluate(el => {
    const s = getComputedStyle(el)
    const root = getComputedStyle(document.documentElement)
    return {
      fontSize: s.fontSize,
      lineHeight: s.lineHeight,
      uiFontSize: root.getPropertyValue("--ui-font-size").trim(),
      chromeFontSize: root.getPropertyValue("--chrome-font-size").trim(),
    }
  })

  // Empty welcome composer matches the medium content token (13px / 19.5px).
  await expect(input).toHaveCSS("margin-bottom", "6px")
  await input.evaluate(el => el.style.setProperty("--spacing-composer-gap", "12px"))
  await expect(input).toHaveCSS("margin-bottom", "12px")
  await input.evaluate(el => el.style.removeProperty("--spacing-composer-gap"))
  const emptyMetrics = await readMetrics()
  expect(emptyMetrics.fontSize).toBe(emptyMetrics.uiFontSize)
  expect(emptyMetrics.fontSize).toBe("13px")
  expect(Number.parseFloat(emptyMetrics.lineHeight)).toBeCloseTo(19.5, 1)

  const titleBefore = (await title.boundingBox())!
  const boxBefore = (await box.boundingBox())!

  // Typing a multiline CJK request keeps the same font size, leaves breathing room
  // above the toolbar when scrolled at max-height, and keeps the title anchored.
  const multiline = [
    "请分析该对象是否与持续事件有关，并输出可核验的调查结果。",
    "",
    "重点包括：",
    "1. 确认该标识对应的真实地址、标签或其他对象，无法确认时说明原因。",
    "2. 汇总首次出现、最近出现、活跃天数、地区、运营商、端口、协议、服务与历史变化。",
    "3. 按时间整理相关连接、请求、失败记录、扫描特征与异常行为。",
    "4. 区分观测数据、请求来源、目标资产、标签记录与日志证据。",
    "5. 列出进一步核查步骤与可验证结论。",
    "6. 补充关联主机与证书链路变化。",
  ].join("\n")

  try {
    const draftSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await input.fill(multiline)
    await draftSaved
    await expect.poll(async () => (await input.boundingBox())!.height).toBeGreaterThanOrEqual(195)

    const filledMetrics = await readMetrics()
    expect(filledMetrics.fontSize).toBe("13px")
    expect(Number.parseFloat(filledMetrics.lineHeight)).toBeCloseTo(19.5, 1)

    const [titleAfter, boxAfter, inputRect, toolbarRect] = await Promise.all([
      title.boundingBox(),
      box.boundingBox(),
      input.boundingBox(),
      toolbar.boundingBox(),
    ])
    expect(Math.abs(titleAfter!.y - titleBefore.y)).toBeLessThan(1)
    expect(Math.abs(boxAfter!.y - boxBefore.y)).toBeLessThan(1)
    expect(toolbarRect!.y - (inputRect!.y + inputRect!.height)).toBeGreaterThanOrEqual(5)

    // Sending transitions from welcome to thread with identical composer and user-bubble font size.
    const send = box.getByRole("button", { name: "Send", exact: true })
    await expect(send).toBeEnabled()
    await Promise.all([waitForHomeClear(page), send.click()])
    await expect(page.getByTestId("thread-title")).toBeVisible()

    const threadMetrics = await readMetrics()
    expect(threadMetrics.fontSize).toBe("13px")
    expect(threadMetrics.fontSize).toBe(emptyMetrics.fontSize)

    const userBubbleSize = await page.locator(".wb-user-message").first().evaluate(el => getComputedStyle(el).fontSize)
    expect(userBubbleSize).toBe("13px")

    // Returning to a new conversation keeps 13px with zero jump.
    await page.getByRole("button", { name: "New conversation", exact: true }).click()
    await expect(title).toBeVisible()
    expect((await readMetrics()).fontSize).toBe("13px")

    // Font size settings scale monotonically on the FOFA home composer (12px < 13px < 16px).
    for (const [token, expected] of [["small", "12px"], ["medium", "13px"], ["large", "16px"]] as const) {
      await page.unroute("**/api/meta")
      await pinTheme(page, "light", { palette: "fofa", ui_font_size: token, font_size: "ui" })
      await page.reload()
      await expect(title).toBeVisible()
      await expect(page.locator("html")).toHaveAttribute("data-ui-font-size", token)
      expect((await readMetrics()).fontSize).toBe(expected)
    }

    // Dark mode and narrow viewport keep the same medium content size without overflow.
    await page.unroute("**/api/meta")
    await pinTheme(page, "dark", { palette: "fofa", ui_font_size: "medium", font_size: "ui" })
    await page.setViewportSize({ width: 520, height: 760 })
    await page.reload()
    await expect(title).toBeVisible()
    expect((await readMetrics()).fontSize).toBe("13px")
  } finally {
    await page.unrouteAll({ behavior: "ignoreErrors" })
    if ((await editorText(input).catch(() => "")) !== "") {
      const p = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok()).catch(() => undefined)
      await input.fill("").catch(() => undefined)
      await p
    }
  }
})
