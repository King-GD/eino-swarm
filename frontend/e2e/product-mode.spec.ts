import { expect, test } from "@playwright/test"

test("signed-out desktop users can start an in-app Windows update without unlocking chat", async ({ page }) => {
  test.skip(process.env.ZWAI_E2E_FOFA !== "1", "requires the first-run sign-in screen")
  const name = "zwai-9.9.9-windows-arm64.zip"
  const releases = "https://github.com/LubyRuffy/eino-swarm/releases/"
  const href = releases + "download/v9.9.9/" + name
  const checks: string[] = []
  await page.route("**/api/update**", async (route) => {
    const req = route.request()
    const { pathname, search } = new URL(req.url())
    checks.push(req.method() + " " + pathname + search)
    const offer = {
      version: "9.9.9", asset_name: name, asset_url: href,
      page_url: releases + "tag/v9.9.9",
    }
    if (pathname.endsWith("/progress")) {
      await route.fulfill({ json: { stage: "installing", version: "9.9.9", downloaded_bytes: 4096, total_bytes: 4096 } })
    } else if (req.method() === "POST") {
      expect(req.postDataJSON()).toEqual({ version: "9.9.9" })
      await route.fulfill({ json: { status: "restarting" } })
    } else {
      await route.fulfill({ json: search ? { status: "available", offer } : { status: "current" } })
    }
  })

  await page.setViewportSize({ width: 960, height: 760 })
  await page.goto("/?shell=desktop")
  const login = page.getByTestId("login-required")
  const chat = page.getByTestId("composer-stage")
  const menu = page.getByRole("button", { name: "App menu", exact: true })
  const check = page.getByRole("menuitem", { name: "Check for updates", exact: true })
  await expect(login).toBeVisible()
  await expect(chat).toHaveJSProperty("inert", true)
  await expect.poll(() => checks).toEqual(["GET /api/update"])

  // With just the icon rail, most of the menu overlaps the sign-in screen.
  // A visible menu item can still be behind it and receive no pointer events.
  for (const expanded of [false, true]) {
    const sidebar = page.getByTestId("conversation-list")
    if (await sidebar.getAttribute("data-expanded") !== String(expanded)) {
      await page.locator("[data-sidebar-toggle]").click()
    }
    await expect(sidebar).toHaveAttribute("data-expanded", String(expanded))
    await menu.click()
    await check.click({ timeout: 5000 })
    const notice = page.getByTestId("desktop-update-popover")
    const install = notice.getByRole("button", { name: "Update and restart", exact: true })
    await expect(notice.getByRole("link", { name: "Download ZIP" })).toHaveCount(0)
    if (expanded) {
      await install.press("Enter")
      await expect(page.getByTestId("desktop-update").getByRole("status")).toContainText("will reopen")
    } else {
      await install.click({ trial: true })
      await notice.getByRole("button", { name: "Not now" }).click()
      await expect(notice).toBeHidden()
    }
    await expect(login).toBeVisible()
    await expect(chat).toHaveJSProperty("inert", true)
  }
  expect(checks.filter(request => !request.endsWith("/progress"))).toEqual([
    "GET /api/update", "GET /api/update?fresh=1", "GET /api/update?fresh=1", "POST /api/update",
  ])
})

test("three clicks on the account portrait reveal model controls", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_FOFA !== "1", "runs against an unseeded FOFA install")
  // The web harness has no system browser, so the server reports sign-in as
  // unavailable. Desktop does not. The portrait lives behind that menu entry.
  await page.route("**/api/remote/status", async (route) => {
    const status = await (await route.fetch()).json()
    await route.fulfill({ json: { ...status, login_available: true } })
  })
  await page.route("**/api/remote/login", async (route) => {
    if (route.request().method() !== "POST") return route.continue()
    await route.fulfill({
      status: 202,
      json: {
        enabled: true, auth_mode: "account", online: false, has_token: false, login_available: true,
        login: { state: "authorization_pending", user_code: "ABCD-1234-EF56-7890" },
      },
    })
  })
  await page.goto("/")
  await expect(page.getByTestId("login-required")).toBeVisible()
  await expect(page.getByRole("button", { name: "Not now" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Use my own model service" })).toHaveCount(0)
  await expect(page.getByLabel("Model")).toHaveCount(0)

  await page.getByRole("button", { name: "Settings" }).click()
  const settings = page.getByRole("dialog")
  await settings.getByRole("tab", { name: "Models" }).click()
  await expect(settings.getByRole("switch", { name: "Voice input" })).toBeVisible()
  await expect(settings.getByRole("tab", { name: "Speech" })).toHaveCount(0)
  await expect(settings.getByRole("button", { name: "Add a provider" })).toHaveCount(0)
  await expect(settings.getByLabel("API base URL")).toHaveCount(0)
  await expect(settings.getByLabel("API key")).toHaveCount(0)
  await settings.getByRole("button", { name: "Back to app" }).click()

  await page.getByRole("button", { name: "Account" }).click()
  await page.getByRole("menuitem", { name: "Sign in", exact: true }).click()
  const account = page.getByTestId("desktop-account-dialog")
  const portrait = account.getByTestId("account-portrait")
  await portrait.click()
  await portrait.click()
  await portrait.click()
  const localMode = account.getByRole("group", { name: "Switch to local mode?", exact: true })
  const cancel = localMode.getByRole("button", { name: "Cancel", exact: true })
  await expect(cancel)
    .toHaveAccessibleDescription("Switch to local mode? Available models and settings depend on the mode.")
  await cancel.click()
  await expect(portrait).toBeFocused()
  await expect(portrait).toHaveAccessibleName("Account portrait", { timeout: 4000 })
  await portrait.click()
  await portrait.click()
  await portrait.click()
  // The debug gesture only asks: LOCAL is written after the confirmation.
  await localMode.getByRole("button", { name: "Switch mode", exact: true }).click()
  await expect(portrait).toBeFocused()
  await expect(portrait).toHaveAccessibleName("Account portrait")
  await expect.poll(async () => {
    const meta = await (await request.get("/api/meta")).json()
    return meta.product_mode
  }).toBe("local")
  await account.getByRole("button", { name: "Close" }).click()
  await expect(page.getByTestId("login-required")).toHaveCount(0)
  const model = page.getByRole("button", { name: "Model", exact: true })
  await expect(model).toBeVisible()
  await model.click()
  await expect(page.getByLabel("Search models")).toBeFocused()
  await expect(page.getByRole("option").first()).toBeVisible()
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "Settings" }).click()
  await expect(page.getByRole("dialog").getByRole("tab", { name: "Models" })).toBeVisible()
  await page.getByRole("dialog").getByRole("tab", { name: "Models" }).click()
  await expect(page.getByRole("dialog").getByRole("button", { name: "Add a provider" })).toBeVisible()
  await page.getByRole("button", { name: "Back to app" }).click()

  await page.getByRole("button", { name: "Account" }).click()
  await page.getByRole("menuitem", { name: /Sign in|Account details/ }).click()
  const restored = page.getByTestId("desktop-account-dialog").getByTestId("account-portrait")
  await restored.click()
  await restored.click()
  await restored.click()
  await page.getByTestId("desktop-account-dialog").getByRole("button", { name: "Switch mode", exact: true }).click()
  await expect.poll(async () => {
    const meta = await (await request.get("/api/meta")).json()
    return meta.product_mode
  }).toBe("fofa")
  await page.getByTestId("desktop-account-dialog").getByRole("button", { name: "Close" }).click()
  await expect(page.getByLabel("Model")).toHaveCount(0)
  await page.getByRole("button", { name: "Settings" }).click()
  await page.getByRole("dialog").getByRole("tab", { name: "Models" }).click()
  await expect(page.getByRole("dialog").getByRole("switch", { name: "Voice input" })).toBeVisible()
  await expect(page.getByRole("dialog").getByRole("button", { name: "Add a provider" })).toHaveCount(0)
})
