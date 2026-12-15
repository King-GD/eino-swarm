import { expect, test, type Page } from "@playwright/test"

import { pinTheme } from "./theme"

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
    await page.mouse.up()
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
    await expect(page.getByTestId("composer-input")).not.toHaveValue("")
  })
}

test("FOFA home earth stays inside the narrowest tall layout", async ({ page }) => {
  // Below the 600px container breakpoint the earth gets a smaller height cap;
  // that cap must still respect the 2.4 aspect ratio against the width, or a
  // 320px window with room to grow vertically scrolls sideways.
  await page.setViewportSize({ width: 320, height: 970 })
  await pinTheme(page, "light", { palette: "fofa" })
  await page.goto("/")
  await expect(page.locator("#welcome-title")).toBeVisible()
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  await expect(page.getByTestId("composer-stage").locator(".wb-home-earth")).toBeVisible()
  await expect.poll(() => page.evaluate(() => {
    const stage = document.querySelector<HTMLElement>("[data-testid='composer-stage']")
    const earth = stage?.querySelector<HTMLElement>(".wb-home-earth")
    if (!stage || !earth) return null
    const scrollers = [document.documentElement, document.querySelector<HTMLElement>(".wb-conversation-surface"), stage]
    const e = earth.getBoundingClientRect()
    const s = stage.getBoundingClientRect()
    return {
      overflow: scrollers.map(el => el ? el.scrollWidth - el.clientWidth : null),
      earthInside: Math.floor(e.left) >= Math.floor(s.left) && Math.ceil(e.right) <= Math.ceil(s.right),
    }
  }), { message: "FOFA home must not overflow horizontally at 320x970" }).toEqual({ overflow: [0, 0, 0], earthInside: true })
})

test("FOFA home earth keeps a stable size while typing multiline text and clearing it", async ({ page }) => {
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

  const snapshot = async () => {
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

  const empty = await snapshot()
  expect(empty.earthBox.height).toBeGreaterThan(200)
  expect(empty.earthBox.y).toBeGreaterThanOrEqual(empty.ideasBox!.y + empty.ideasBox!.height)
  expect(empty.overflow).toEqual([0, 0, 0])

  const multiline = Array.from({ length: 12 }, (_, i) => `Line ${i + 1} of a longer request`).join("\n")
  const draftSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
  await input.fill(multiline)
  await expect.poll(async () => (await input.boundingBox())!.height).toBeGreaterThanOrEqual(195)
  await expect(ideas).toBeHidden()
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

  const draftCleared = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
  await input.fill("")
  await expect.poll(async () => (await input.boundingBox())!.height).toBeLessThanOrEqual(empty.inputBox.height + 1)
  await expect(ideas).toBeVisible()
  await draftCleared

  const cleared = await snapshot()
  expect(Math.abs(cleared.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
  expect(Math.abs(cleared.composerBox.y - empty.composerBox.y)).toBeLessThan(1)
  expect(Math.abs(cleared.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
  expect(Math.abs(cleared.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
  expect(Math.abs(cleared.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
  expect(cleared.earthBox.y).toBeGreaterThanOrEqual(cleared.ideasBox!.y + cleared.ideasBox!.height)
  expect(cleared.overflow).toEqual([0, 0, 0])

  // Uploading workspace files and dropping an image also keep the title and
  // earth stationary while hiding suggestions until everything is removed.
  const fileSaved = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
  await page.getByTestId("file-input").setInputFiles([
    { name: "report.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n%test\n") },
    { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("draft notes") },
  ])
  await expect(page.getByTestId("composer-attachments")).toBeVisible()
  await expect(ideas).toBeHidden()
  await fileSaved

  const withFiles = await snapshot()
  expect(Math.abs(withFiles.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
  expect(Math.abs(withFiles.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
  expect(Math.abs(withFiles.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
  expect(Math.abs(withFiles.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
  expect(withFiles.overflow).toEqual([0, 0, 0])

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
  await expect(page.getByTestId("composer-images")).toBeVisible()
  await expect(ideas).toBeHidden()
  await imageSaved

  const withFilesAndImage = await snapshot()
  expect(Math.abs(withFilesAndImage.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
  expect(Math.abs(withFilesAndImage.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
  expect(Math.abs(withFilesAndImage.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
  expect(Math.abs(withFilesAndImage.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
  expect(withFilesAndImage.overflow).toEqual([0, 0, 0])

  for (const name of ["preview.png", "report.pdf", "notes.txt"]) {
    const removed = page.waitForResponse(r => r.url().includes("/api/composer/drafts/") && r.request().method() === "PUT" && r.ok())
    await page.getByRole("button", { name: `Remove ${name}`, exact: true }).click()
    await removed
  }
  await expect(page.getByTestId("composer-attachments")).toHaveCount(0)
  await expect(page.getByTestId("composer-images")).toHaveCount(0)
  await expect(ideas).toBeVisible()

  const restored = await snapshot()
  expect(Math.abs(restored.titleBox.y - empty.titleBox.y)).toBeLessThan(1)
  expect(Math.abs(restored.composerBox.y - empty.composerBox.y)).toBeLessThan(1)
  expect(Math.abs(restored.earthBox.width - empty.earthBox.width)).toBeLessThan(1)
  expect(Math.abs(restored.earthBox.height - empty.earthBox.height)).toBeLessThan(1)
  expect(Math.abs(restored.earthBox.y - empty.earthBox.y)).toBeLessThan(1)
  expect(restored.earthBox.y).toBeGreaterThanOrEqual(restored.ideasBox!.y + restored.ideasBox!.height)
  expect(restored.overflow).toEqual([0, 0, 0])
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
