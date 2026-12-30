import { expect, test, type Locator, type Page, type Route } from "@playwright/test"

const sixHours = 6 * 60 * 60 * 1000
const offer = { status: "available", offer: { version: "9.9.9" } }

async function clock(page: Page) {
  await page.emulateMedia({ reducedMotion: "reduce" })
  await page.clock.install({ time: new Date("2026-10-12T00:00:00Z") })
  await page.clock.pauseAt(new Date("2026-10-12T00:00:01Z"))
}

async function foreground(page: Page) {
  await page.evaluate(() => {
    window.dispatchEvent(new Event("focus"))
    document.dispatchEvent(new Event("visibilitychange"))
  })
}

async function manualCheck(page: Page) {
  await page.getByRole("button", { name: "App menu", exact: true }).click()
  await page.getByRole("menuitem", { name: "Check for updates", exact: true }).click()
}

for (const arch of ["amd64", "arm64"]) {
  test(`Windows ${arch} checks for its ZIP and hands only that download to the native browser`, async ({ page }) => {
    const name = `zwai-9.9.9-windows-${arch}.zip`
    const root = "https://github.com/LubyRuffy/eino-swarm/releases/"
    const href = root + "download/v9.9.9/" + name
    const browser: string[] = []
    const requests: string[] = []
    await page.route("**/api/meta", async (route) => {
      const response = await route.fetch()
      const meta = await response.json()
      await route.fulfill({ response, json: { ...meta, capabilities: { ...meta.capabilities, open_url: true } } })
    })
    await page.route("**/api/update**", async (route) => {
      const req = route.request()
      const url = new URL(req.url())
      requests.push(req.method() + " " + url.pathname + url.search)
      const desktop = { version: "9.9.9", download_only: true, asset_name: name, asset_url: href, page_url: root + "tag/v9.9.9" }
      await route.fulfill({ json: url.search ? { status: "available", offer: desktop } : { status: "current" } })
    })
    await page.route("**/api/open", async (route) => {
      browser.push(route.request().postDataJSON().url)
      await route.fulfill({ json: { opened: href } })
    })
    await page.goto("/?shell=desktop")
    await expect.poll(() => requests.length).toBe(1)
    const before = page.url()
    await manualCheck(page)
    const notice = page.getByTestId("desktop-update-popover")
    await expect(notice.getByRole("status")).toContainText("Windows")
    await expect(notice).not.toContainText("macOS")
    await expect(notice).toContainText("zwai.exe")
    await expect(notice.getByRole("button", { name: "Update and restart", exact: true })).toHaveCount(0)
    const link = notice.getByRole("link", { name: "Download ZIP" })
    await expect(link).toHaveAttribute("href", href)
    // Wait for the placement to settle after the compact checking state.
    await expect.poll(async () => {
      const box = await notice.boundingBox()
      const instructions = await notice.getByRole("status").boundingBox()
      const action = await link.boundingBox()
      return !!(box && instructions && action && box.y >= 0 && box.x >= 0 &&
        box.y + box.height <= page.viewportSize()!.height &&
        box.x + box.width <= page.viewportSize()!.width &&
        action.y >= instructions.y + instructions.height)
    }).toBe(true)
    expect(browser).toEqual([])
    await link.click()
    await expect.poll(() => browser).toEqual([href])
    expect(page.url()).toBe(before)
    expect(requests).toEqual(["GET /api/update", "GET /api/update?fresh=1"])
  })
}

test("a long-lived desktop checks again after six hours and foreground events do not flood successful checks", async ({ page }) => {
  await clock(page)
  const urls: string[] = []
  let installs = 0
  await page.route("**/api/update**", async (route) => {
    if (new URL(route.request().url()).pathname === "/api/update/progress") {
      await route.fulfill({ json: { stage: "idle", downloaded_bytes: 0, total_bytes: 0 } })
    } else if (route.request().method() === "POST") {
      installs++
      await route.fulfill({ json: { status: "restarting" } })
    } else {
      urls.push(route.request().url())
      await route.fulfill({ json: urls.length === 1 ? { status: "current" } : offer })
    }
  })
  await page.goto("/?shell=desktop")
  await expect.poll(() => urls.length).toBe(1)
  await expect(page.getByTestId("desktop-update")).toHaveCount(0)
  for (let i = 0; i < 5; i++) await foreground(page)
  await page.clock.fastForward(sixHours - 1)
  expect(urls).toHaveLength(1)
  await page.clock.fastForward(1)
  const trigger = page.getByTestId("desktop-update-trigger")
  await expect(trigger).toHaveAttribute("aria-label", "Version 9.9.9 is available.")
  await expect(page.getByTestId("desktop-update-popover")).toHaveCount(0)
  await trigger.click()
  const popover = page.getByTestId("desktop-update-popover")
  await expect(popover.getByRole("status")).toHaveText("Update v9.9.9")
  expect(urls).toHaveLength(2)
  expect(urls.every((url) => !url.includes("fresh=1"))).toBe(true)
  expect(installs).toBe(0)
})

test("online retries an initial failure and later background errors preserve the available update", async ({ page }) => {
  await clock(page)
  let checks = 0
  await page.route("**/api/update**", async (route) => {
    checks++
    if (checks === 1) await route.abort("internetdisconnected")
    else await route.fulfill({ json: checks === 3 ? { status: "error", message: "release request timed out" } : offer })
  })
  const offline = page.waitForEvent("requestfailed", (request) => request.url().includes("/api/update"))
  await page.goto("/?shell=desktop")
  await offline
  await expect(page.getByTestId("desktop-update")).toHaveCount(0)
  await page.evaluate(() => window.dispatchEvent(new Event("online")))
  const trigger = page.getByTestId("desktop-update-trigger")
  await expect(trigger).toHaveAttribute("aria-label", "Version 9.9.9 is available.")
  expect(checks).toBe(2)
  await page.clock.fastForward(sixHours)
  await expect.poll(() => checks).toBe(3)
  await expect(trigger).toHaveAttribute("aria-label", "Version 9.9.9 is available.")
  await foreground(page)
  await expect.poll(() => checks).toBe(4)
  await expect(trigger).toHaveAttribute("aria-label", "Version 9.9.9 is available.")
  await foreground(page)
  expect(checks).toBe(4)
})

test("a Mac window opens its cached offer after a phone restart without starting a second install", async ({ page }) => {
  const calls: string[] = []
  await page.route("**/api/update**", async (route) => {
    const path = new URL(route.request().url()).pathname
    calls.push(route.request().method() + " " + path)
    await route.fulfill({ json: path.endsWith("/progress")
      ? { stage: "restarting", version: "9.9.9", downloaded_bytes: 10, total_bytes: 10 } : offer })
  })
  await page.goto("/?shell=desktop")
  await page.getByTestId("desktop-update-trigger").click()
  const notice = page.getByTestId("desktop-update-popover")
  await expect(notice.getByRole("status")).toContainText("will reopen")
  await expect(notice.getByRole("button", { name: /Retry|^Update and restart$/ })).toHaveCount(0)
  expect(calls).toEqual(["GET /api/update", "GET /api/update/progress"])
})

test("temporary Mac copies withdraw stale installs and explain where to reopen", async ({ page }) => {
  const requests: string[] = []
  await page.route("**/api/update**", async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    if (url.pathname.endsWith("/progress")) {
      await route.fulfill({ json: { stage: "idle" } })
      return
    }
    requests.push(req.method() + url.search)
    if (req.method() === "POST") {
      await route.fulfill({ status: 409, json: { code: "temporary_mac_app", error: "temporary" } })
    } else {
      await route.fulfill({ json: requests.length === 1 ? offer : { status: "unsupported", reason: "temporary_mac_app" } })
    }
  })
  await page.goto("/?shell=desktop")
  await page.getByTestId("desktop-update-trigger").click()
  const notice = page.getByTestId("desktop-update-popover")
  await notice.getByRole("button", { name: "Update and restart", exact: true }).click()
  for (const manual of [false, true]) {
    if (manual) await manualCheck(page)
    await expect(notice.getByRole("status")).toContainText(/temporary copy.*Applications/)
    await expect(notice.getByRole("button", { name: /Retry|^Update and restart$/ })).toHaveCount(0)
    await notice.getByRole("button", { name: "Close update notice" }).click()
    await expect(page.getByTestId("desktop-update")).toHaveCount(0)
  }
  expect(requests).toEqual(["GET", "POST", "GET?fresh=1"])
})

test("manual checks explain unsupported builds and let the user retry and close errors", async ({ page }) => {
  const fresh: boolean[] = []
  await page.route("**/api/update**", async (route) => {
    fresh.push(new URL(route.request().url()).searchParams.get("fresh") === "1")
    const response = fresh.length <= 2
      ? { status: "unsupported", reason: "development", message: "development build" }
      : fresh.length === 3 ? { status: "error", message: "GitHub release metadata request timed out after waiting for TLS handshake" } : { status: "current" }
    await route.fulfill({ json: response })
  })
  await page.goto("/?shell=desktop")
  await expect.poll(() => fresh.length).toBe(1)
  await manualCheck(page)
  const notice = page.getByTestId("desktop-update")
  const popover = page.getByTestId("desktop-update-popover")
  await expect(popover.getByRole("status")).toHaveText("Development build; updates unavailable.")
  await expect(popover.getByRole("alert")).toHaveCount(0)
  await expect(popover.getByRole("button", { name: /Retry/ })).toHaveCount(0)
  // Popover portals above the sidebar/composer stacking context so its right edge is never occluded.
  const hitPopover = await popover.evaluate((el) => {
    const rect = el.getBoundingClientRect()
    const hit = document.elementFromPoint(rect.right - 6, rect.top + rect.height / 2)
    return {
      insideViewport: rect.left >= 0 && rect.right <= window.innerWidth && rect.top >= 0 && rect.bottom <= window.innerHeight,
      ownsRightEdge: Boolean(hit && el.contains(hit)),
    }
  })
  expect(hitPopover).toEqual({ insideViewport: true, ownsRightEdge: true })
  await popover.getByRole("button", { name: "Close update notice" }).click()
  await expect(notice).toHaveCount(0)
  await manualCheck(page)
  const longError = "GitHub release metadata request timed out after waiting for TLS handshake"
  await expect(popover.getByRole("alert")).toHaveText(longError)
  // Also verify narrow mobile-width viewport (<= 660px) with collapsed sidebar keeps long error inside viewport & unoccluded.
  await page.setViewportSize({ width: 480, height: 800 })
  await expect.poll(() => popover.evaluate((el) => {
    const rect = el.getBoundingClientRect()
    const hit = document.elementFromPoint(rect.right - 6, rect.top + rect.height / 2)
    return {
      insideViewport: rect.left >= 0 && rect.right <= window.innerWidth && rect.top >= 0 && rect.bottom <= window.innerHeight,
      ownsRightEdge: Boolean(hit && el.contains(hit)),
    }
  })).toEqual({ insideViewport: true, ownsRightEdge: true })
  await page.setViewportSize({ width: 1280, height: 800 })
  await popover.getByRole("button", { name: "Retry update check" }).click()
  await expect(popover.getByRole("status")).toHaveText("This is the latest version")
  await popover.getByRole("button", { name: "Close update notice" }).click()
  await expect(notice).toHaveCount(0)
  expect(fresh).toEqual([false, true, true, true])
})

test("a pending install blocks checks and keeps only one explicitly confirmed install", async ({ page }) => {
  await clock(page)
  let checks = 0
  let installs = 0
  let finish!: () => Promise<void>
  await page.route("**/api/update**", async (route) => {
    if (new URL(route.request().url()).pathname === "/api/update/progress") {
      await route.fulfill({ json: { stage: "idle", downloaded_bytes: 0, total_bytes: 0 } })
    } else if (route.request().method() === "POST") {
      installs++
      finish = () => route.fulfill({ json: { status: "restarting" } })
    } else {
      checks++
      await route.fulfill({ json: offer })
    }
  })
  await page.goto("/?shell=desktop")
  const notice = page.getByTestId("desktop-update")
  const popover = page.getByTestId("desktop-update-popover")
  await page.getByTestId("desktop-update-trigger").click()
  await popover.getByRole("button", { name: "Update and restart", exact: true }).click()
  await expect(popover).toHaveCount(0)
  await expect(notice.getByRole("progressbar")).toBeVisible()
  await expect(notice.getByRole("status")).toHaveText("Downloading the update")
  await expect.poll(() => installs).toBe(1)
  await foreground(page)
  await page.evaluate(() => window.dispatchEvent(new Event("online")))
  await page.clock.fastForward(sixHours)
  await manualCheck(page)
  expect(checks).toBe(1)
  expect(installs).toBe(1)
  await expect(popover.getByRole("status")).toHaveText("Downloading the update")
  await expect(popover.getByRole("button", { name: "Update and restart", exact: true })).toHaveCount(0)
  await finish()
  await expect(popover.getByRole("status")).toHaveText("Installing the update. FOFA One will reopen.")
})

test("a delayed startup response cannot hide the result of a newer manual check", async ({ page }) => {
  let finishStartup!: () => Promise<void>
  await page.route("**/api/update**", async (route) => {
    if (new URL(route.request().url()).searchParams.get("fresh") === "1") {
      await route.fulfill({ json: offer })
    } else {
      finishStartup = () => route.fulfill({ json: { status: "current" } })
    }
  })
  await page.goto("/?shell=desktop")
  await manualCheck(page)
  const popover = page.getByTestId("desktop-update-popover")
  await expect(popover.getByRole("status")).toHaveText("Update v9.9.9")
  await finishStartup()
  await expect(popover.getByRole("status")).toHaveText("Update v9.9.9")
})

test("a browser tab does not check or offer desktop updates", async ({ page }) => {
  let checks = 0
  await page.route("**/api/update**", async (route) => {
    checks++
    await route.fulfill({ json: offer })
  })
  await page.goto("/")
  await foreground(page)
  await page.evaluate(() => window.dispatchEvent(new Event("online")))
  await page.getByRole("button", { name: "App menu", exact: true }).click()
  await expect(page.getByRole("menuitem", { name: "Check for updates", exact: true })).toHaveCount(0)
  await expect(page.getByTestId("desktop-update")).toHaveCount(0)
  expect(checks).toBe(0)
})

// Keep the install response pending while the real controller polls changing
// backend snapshots. GET check counts exclude those independent observations.
async function installationFeed(page: Page, release: { status: string; offer: { version: string; asset_name?: string } } = offer) {
  const state = {
    checks: 0,
    versions: [] as string[],
    polls: 0,
    failPoll: false,
    progress: { stage: "downloading", version: "9.9.9", downloaded_bytes: 1024, total_bytes: 4096 },
  }
  const pending: Route[] = []
  await page.route("**/api/update**", async (route) => {
    const request = route.request()
    if (new URL(request.url()).pathname === "/api/update/progress") {
      state.polls++
      if (state.failPoll) await route.abort("failed")
      else await route.fulfill({ json: state.progress })
    } else if (request.method() === "POST") {
      expect(request.postDataJSON()).toEqual({ version: "9.9.9" })
      state.versions.push(request.postDataJSON().version)
      pending.push(route)
    } else {
      state.checks++
      await route.fulfill({ json: release })
    }
  })
  return {
    state,
    async finish(status: number, json: Record<string, string>) {
      const route = pending.shift()
      expect(route, "an explicit install request must be pending").toBeDefined()
      await route!.fulfill({ status, json })
    },
  }
}

async function expectRed(locator: Locator, property: "color" | "backgroundColor") {
  const color = await locator.evaluate((element, name) => getComputedStyle(element)[name], property)
  const channels = color.match(/^rgba?\((\d+), (\d+), (\d+)/)?.slice(1).map(Number)
  expect(channels, `computed ${property} must be an RGB red: ${color}`).toBeDefined()
  const [red, green, blue] = channels!
  expect(red).toBeGreaterThan(150)
  expect(red).toBeGreaterThan(green * 2)
  expect(red).toBeGreaterThan(blue * 2)
}

test("a Windows install stays in the app, shows a failure and retries the confirmed version", async ({ page }) => {
  await clock(page)
  const feed = await installationFeed(page, {
    ...offer,
    offer: { ...offer.offer, asset_name: "zwai-9.9.9-windows-arm64.zip" },
  })
  const external: string[] = []
  await page.route("**/api/open", route => {
    external.push(route.request().url())
    return route.abort()
  })
  page.on("popup", popup => external.push(popup.url()))
  await page.goto("/?shell=desktop")
  const notice = page.getByTestId("desktop-update")
  const popover = page.getByTestId("desktop-update-popover")
  await page.getByTestId("desktop-update-trigger").click()
  await expect(popover.getByRole("link", { name: "Download ZIP" })).toHaveCount(0)
  await popover.getByRole("button", { name: "Update and restart", exact: true }).press("Enter")
  await expect(notice.getByRole("status")).toHaveText("Downloading the update · 25% (1.0 KB / 4.0 KB)")
  await expect(notice.getByRole("progressbar", { name: "Update download progress" })).toHaveAttribute("aria-valuenow", "25")
  await feed.finish(503, { error: "update download timed out" })
  await expect(popover.getByRole("alert")).toHaveText("update download timed out")
  const stoppedPolls = feed.state.polls
  await page.clock.fastForward(2000)
  expect(feed.state.polls).toBe(stoppedPolls)

  for (const theme of ["light", "dark"]) {
    await page.evaluate((dark) => document.documentElement.classList.toggle("dark", dark), theme === "dark")
    await expectRed(popover.getByRole("alert"), "color")
    await expectRed(popover.getByRole("button", { name: "Retry update installation" }), "backgroundColor")
  }
  await foreground(page)
  await page.evaluate(() => window.dispatchEvent(new Event("online")))
  await expect(popover.getByRole("alert")).toHaveText("update download timed out")
  expect(feed.state.checks).toBe(1)

  feed.state.progress = { ...feed.state.progress, downloaded_bytes: 2048 }
  await popover.getByRole("button", { name: "Retry update installation" }).click()
  await expect(notice.getByRole("status")).toHaveText("Downloading the update · 50% (2.0 KB / 4.0 KB)")
  await expect(popover).toHaveCount(0)
  expect(feed.state.versions).toEqual(["9.9.9", "9.9.9"])
  expect(feed.state.checks).toBe(1)
  await feed.finish(200, { status: "restarting" })
  await expect(notice.getByRole("status")).toHaveText("Installing the update. FOFA One will reopen.")
  const finishedPolls = feed.state.polls
  await page.clock.fastForward(2000)
  expect(feed.state.polls).toBe(finishedPolls)
  expect(external).toEqual([])
})

test("download observations show real bytes, tolerate polling failure and distinguish unknown size from installation", async ({ page }) => {
  await clock(page)
  const feed = await installationFeed(page)
  await page.goto("/?shell=desktop")
  const notice = page.getByTestId("desktop-update")
  const popover = page.getByTestId("desktop-update-popover")
  await page.getByTestId("desktop-update-trigger").click()
  await popover.getByRole("button", { name: "Update and restart", exact: true }).click()
  await expect(notice.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "25")
  feed.state.progress = { ...feed.state.progress, downloaded_bytes: 3072 }
  await page.clock.fastForward(500)
  await expect(notice.getByRole("status")).toHaveText("Downloading the update · 75% (3.0 KB / 4.0 KB)")
  await expect(notice.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "75")

  feed.state.failPoll = true
  const beforeFailure = feed.state.polls
  await page.clock.fastForward(500)
  await expect.poll(() => feed.state.polls).toBe(beforeFailure + 1)
  await expect(popover.getByRole("alert")).toHaveCount(0)
  await expect(notice.getByRole("status")).toHaveText("Downloading the update · 75% (3.0 KB / 4.0 KB)")
  await expect(popover.getByRole("button", { name: /Retry/ })).toHaveCount(0)
  await manualCheck(page)
  expect(feed.state.checks).toBe(1)
  expect(feed.state.versions).toEqual(["9.9.9"])

  feed.state.failPoll = false
  feed.state.progress = { ...feed.state.progress, downloaded_bytes: 4096, total_bytes: 0 }
  await page.clock.fastForward(500)
  await expect(popover.getByRole("status")).toHaveText("Downloading the update · 4.0 KB downloaded")
  await expect(popover.getByRole("status")).not.toContainText("%")
  await expect(notice.getByRole("progressbar")).not.toHaveAttribute("aria-valuenow")

  feed.state.progress = { ...feed.state.progress, stage: "installing" }
  await page.clock.fastForward(500)
  await expect(popover.getByRole("status")).toHaveText("Installing the update")
  await expect(notice.getByRole("progressbar")).toHaveCount(0)
  await expect(popover.getByRole("button", { name: /Retry/ })).toHaveCount(0)
  await feed.finish(200, { status: "restarting" })
  await expect(popover.getByRole("status")).toHaveText("Installing the update. FOFA One will reopen.")
  const stoppedPolls = feed.state.polls
  await page.clock.fastForward(2000)
  expect(feed.state.polls).toBe(stoppedPolls)
})

test("Windows observes an accepted restart after reload and explains recovery when handoff is still pending", async ({ page }) => {
  await clock(page)
  let installs = 0
  let waiting = false
  let expired = false
  let polls = 0
  await page.route("**/api/update**", async route => {
    const request = route.request()
    const restart = { restart_version: "9.9.9" }
    if (request.method() === "POST") {
      expect(request.postDataJSON()).toEqual({ version: "9.9.9" })
      installs++
      waiting = true
      await route.fulfill({ json: { status: "restarting", ...restart } })
    } else if (new URL(request.url()).pathname.endsWith("/progress")) {
      polls++
      await route.fulfill({ json: {
        stage: waiting ? expired ? "pending" : "restarting" : "idle",
        downloaded_bytes: 0, total_bytes: 0, ...restart,
      } })
    } else {
      await route.fulfill({ json: waiting ? { status: expired ? "pending" : "restarting", ...restart } : {
        status: "available", offer: { version: "9.9.9", asset_name: "zwai-9.9.9-windows-amd64.zip" },
      } })
    }
  })

  await page.goto("/?shell=desktop")
  const notice = page.getByTestId("desktop-update")
  const popover = page.getByTestId("desktop-update-popover")
  const restarting = "Installing the update. FOFA One will reopen."
  await page.getByTestId("desktop-update-trigger").click()
  await popover.getByRole("button", { name: "Update and restart" }).click()
  await expect(notice.getByRole("status")).toHaveText(restarting)
  await expect.poll(() => installs).toBe(1)

  await page.reload()
  await expect(notice.getByRole("status")).toHaveText(restarting)
  const previousPolls = polls
  expired = true
  await page.clock.fastForward(1500)
  const instruction = /Open the updated zwai.exe from the installation folder/
  await expect(popover.getByRole("status")).toHaveText(instruction)
  await expect(popover.getByRole("button", { name: /Retry|Update and restart/ })).toHaveCount(0)
  expect(polls).toBeGreaterThan(previousPolls)
  const finalPolls = polls
  await page.clock.fastForward(1500)
  expect(polls).toBe(finalPolls)

  await page.reload()
  const composer = page.getByTestId("composer-input")
  await expect(composer).toBeFocused()
  await expect(popover.getByRole("status")).toHaveText(instruction)
  // The popover registers its outside-pointer listener on the next timer tick.
  await page.clock.resume()
  await composer.click()
  await expect(popover).toHaveCount(0)
  await expect(composer).toBeFocused()
  expect(installs).toBe(1)
})

for (const input of ["mouse", "keyboard"]) {
  test(`App menu hands focus to the update notice by ${input}`, async ({ page }) => {
    let checks = 0
    let reply: Route | undefined
    await page.route("**/api/update**", async (route) => {
      if (new URL(route.request().url()).searchParams.has("fresh")) {
        checks++
        reply = route
      } else {
        await route.fulfill({ json: { status: "current" } })
      }
    })
    await page.goto("/?shell=desktop")
    await expect(page.getByRole("textbox")).toBeFocused()
    const menu = page.getByRole("button", { name: "App menu", exact: true })
    const notice = page.getByTestId("desktop-update-popover")
    if (input === "mouse") {
      await manualCheck(page)
    } else {
      await menu.press("Enter")
      await expect(page.getByRole("menuitem").first()).toBeFocused()
      await page.keyboard.press("End")
      await expect(page.getByRole("menuitem", { name: "Check for updates" })).toBeFocused()
      await page.keyboard.press("Enter")
    }
    await expect.poll(() => checks).toBe(1)
    await expect(page.locator('[role="menu"]')).toHaveCount(0)
    await expect(notice).toBeFocused()
    await expect(notice.getByRole("status")).toHaveText("Checking the latest version")
    await reply!.fulfill({ json: input === "mouse" ? { status: "current" } : offer })
    await expect(notice.getByRole("status")).toHaveText(input === "mouse" ? "This is the latest version" : "Update v9.9.9")
    await page.keyboard.press("Escape")
    await expect(notice).toHaveCount(0)
    await menu.press("Enter")
    await expect(page.getByRole("menu")).toBeVisible()
    await page.keyboard.press("Escape")
    await expect(menu).toBeFocused()
    await menu.click()
    await expect(page.getByRole("menu")).toBeVisible()
    await page.getByRole("menu").evaluate(el => Promise.all(el.getAnimations().map(a => a.finished)))
    await page.mouse.click(900, 100)
    await expect(page.getByRole("menu")).toHaveCount(0)
    expect(checks).toBe(1)
  })
}
