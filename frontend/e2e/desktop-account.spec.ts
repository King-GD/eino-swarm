import { once } from "node:events"
import { createServer } from "node:http"
import { expect, test, type APIRequestContext, type Page } from "@playwright/test"

import type { RemoteStatus } from "../src/lib/types"
import { freshConversation, send, waitForIdle } from "./session"

const hub = "https://account.example"
const anonymous: RemoteStatus = {
  enabled: false, hub_url: hub, auth_mode: "independent", online: false,
  has_token: false, login_available: true,
}

async function fixture(page: Page, request: APIRequestContext, initial = anonymous) {
  const original = await (await request.get("/api/settings")).json()
  let current: RemoteStatus = { ...initial }
  let unavailable = false
  let refuseLogout = false
  const starts: unknown[] = []
  const logouts: unknown[] = []
  await page.route("**/api/settings", async (route) => {
    if (route.request().method() !== "GET") return route.continue()
    await route.fulfill({ json: {
      ...original, settings: { ...original.settings, remote: {
        ...original.settings.remote, enabled: current.enabled,
        hub_url: current.hub_url, auth_mode: current.auth_mode,
      } },
    } })
  })
  await page.route("**/api/remote/status", (route) => route.fulfill(unavailable
    ? { status: 503, json: { error: "fixture status unavailable" } }
    : { json: current }))
  await page.route("**/api/remote/bindings", (route) => route.fulfill({ json: { bindings: [] } }))
  await page.route("**/api/remote/login", async (route) => {
    if (route.request().method() === "DELETE") {
      current = { ...current, login: { state: "cancelled" } }
    } else {
      starts.push(route.request().postDataJSON())
      current = { ...current, enabled: true, auth_mode: "account", login: {
        state: "authorization_pending", user_code: "ABCD-1234-EF56-7890", host_fp: "1122334455667788",
      } }
    }
    await route.fulfill({ status: route.request().method() === "POST" ? 202 : 200, json: current })
  })
  await page.route("**/api/remote/logout", async (route) => {
    logouts.push(route.request().postDataJSON())
    if (refuseLogout) {
      current = { ...current, online: false, login: { ...current.login, state: "error", error_code: "logout_denied" } }
      return route.fulfill({ status: 500, json: { error: "Could not clear the account credential", code: "remote_logout_failed" } })
    }
    current = { ...current, has_token: false, online: false, login: { state: "signed_out" } }
    await route.fulfill({ json: current })
  })
  return {
    starts, logouts,
    setStatus(next: RemoteStatus) { current = next },
    getStatus() { return current },
    setUnavailable(value: boolean) { unavailable = value },
    setRefuseLogout(value: boolean) { refuseLogout = value },
  }
}

async function accountMenu(page: Page) {
  const trigger = page.getByTestId("desktop-account-trigger")
  await expect(trigger).toBeVisible()
  await trigger.click()
  return page.getByRole("menu")
}

test("account entry stays in the rail, preserves local use and restores keyboard focus", async ({ page, request }) => {
  const account = await fixture(page, request)
  await page.goto("/")
  const trigger = page.getByTestId("desktop-account-trigger")
  await expect(trigger).toBeVisible()
  await trigger.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("menuitem", { name: "Sign in", exact: true })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(trigger).toBeFocused()
  expect(account.starts).toEqual([])

  // Hiding the list preserves the destination rail and its account control.
  await page.getByRole("button", { name: "Hide conversations", exact: true }).click()
  await expect(trigger).toBeVisible()
  const rail = await page.getByTestId("dest-rail").boundingBox()
  const avatar = await trigger.boundingBox()
  expect(avatar && rail && avatar.y > rail.y + rail.height / 2).toBeTruthy()
  await page.getByRole("button", { name: "Show conversations", exact: true }).click()
  await freshConversation(page)
  await send(page, "Verify local conversation remains usable without a server account")
  await waitForIdle(page)
  expect(account.starts).toEqual([])
  expect(account.logouts).toEqual([])
})

test("sidebar account login shows review and account identity and shares Phone status", async ({ page, request }, testInfo) => {
  const account = await fixture(page, request)
  await page.goto("/")
  const menu = await accountMenu(page)
  await menu.getByRole("menuitem", { name: "Sign in", exact: true }).click()
  const panel = page.getByTestId("desktop-account-dialog")
  await expect(panel).toBeVisible()
  await expect(panel.getByText("ABCD-1234-EF56-7890", { exact: true })).toBeVisible()
  await expect(panel.getByText("1122334455667788", { exact: true })).toBeVisible()
  expect(account.starts).toEqual([{ enable_account: true }])
  const signOut = panel.getByRole("button", { name: "Sign out", exact: true })
  await expect(panel.getByRole("button", { name: "Cancel sign-in" })).toBeVisible()
  await expect(signOut).toHaveCount(0)
  await page.screenshot({ path: testInfo.outputPath("account-login.png"), animations: "disabled" })

  account.setStatus({ ...account.getStatus(), login: { state: "account_pending" } })
  await expect(panel.getByText("Waiting for administrator approval. No device is connected yet.")).toBeVisible()
  await expect(signOut).toHaveCount(0)
  account.setStatus({ ...account.getStatus(), login: { state: "account_rejected" } })
  await expect(panel.getByText("This account was rejected. Ask an administrator to review it.")).toBeVisible()
  await expect(signOut).toHaveCount(0)
  account.setStatus({ ...account.getStatus(), has_token: true, login: {
    state: "authorized", username: "nosec_fixture_account_0123456789abcdef", display_name: "Fixture Account",
  } })
  await expect(panel.getByText("Authorized. Waiting for this PC to connect to the hub.")).toBeVisible()
  await expect(signOut).toBeVisible()
  await expect(panel.getByText("Account: Fixture Account", { exact: true })).toBeVisible()
  await panel.getByRole("button", { name: "Close", exact: true }).click()
  const signedIn = await accountMenu(page)
  await expect(signedIn.getByText("Fixture Account", { exact: true })).toBeVisible()
  await expect(signedIn.getByText("Signed in · PC offline", { exact: true })).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath("account-menu.png"), animations: "disabled" })
  await signedIn.getByRole("menuitem", { name: "Account details", exact: true }).click()
  await panel.getByRole("button", { name: "Connection settings", exact: true }).click()
  const fromDialogSettings = page.getByRole("dialog")
  await expect(fromDialogSettings.getByRole("tab", { name: "Phone", exact: true })).toHaveAttribute("aria-selected", "true")
  await expect(fromDialogSettings.getByText("Authorized. Waiting for this PC to connect to the hub.")).toBeVisible()
  await expect(fromDialogSettings.getByText("Account: Fixture Account", { exact: true })).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath("account-settings.png"), animations: "disabled" })
  await fromDialogSettings.getByRole("button", { name: "Back to app", exact: true }).click()
  const afterSettings = await accountMenu(page)
  await afterSettings.getByRole("menuitem", { name: "Account details", exact: true }).focus()
  await page.keyboard.press("Escape")
  await expect(page.getByTestId("desktop-account-trigger")).toBeFocused()

  // Both the dialog button and the original direct menu entry own a handoff.
  const settingsMenu = await accountMenu(page)
  await settingsMenu.getByRole("menuitem", { name: "Connection settings", exact: true }).click()
  const settings = page.getByRole("dialog")
  await expect(settings.getByRole("tab", { name: "Phone", exact: true })).toHaveAttribute("aria-selected", "true")
  await expect(settings.getByText("Authorized. Waiting for this PC to connect to the hub.")).toBeVisible()
  account.setStatus({ ...account.getStatus(), online: true })
  await expect(settings.getByText("This PC is authorized and connected to the hub.")).toBeVisible()
  await expect(settings.getByRole("button", { name: "Show pairing QR", exact: true })).toHaveCount(0)
  expect(account.starts).toHaveLength(1)
})

test("a public avatar loads without a referrer and a failed image returns to the initial", async ({ page, request }) => {
  const picture = "https://images.fofa.info/a.png?v=1"
  const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64")
  await page.route((url) => url.href === picture, (route) => route.fulfill({ status: 200, contentType: "image/png", body: png }))
  await page.route((url) => url.href === "https://images.fofa.info/missing.png", (route) => route.abort())
  const account = await fixture(page, request, {
    ...anonymous, enabled: true, auth_mode: "account", has_token: true,
    login: { state: "authorized", display_name: "Fixture Account", avatar_url: picture },
  })
  await page.goto("/")
  const trigger = page.getByTestId("desktop-account-trigger")
  const image = trigger.locator("img")
  await expect(image).toHaveAttribute("src", picture)
  await expect(image).toHaveAttribute("referrerpolicy", "no-referrer")
  account.setStatus({
    ...account.getStatus(),
    login: { state: "authorized", display_name: "Fixture Account", avatar_url: "https://images.fofa.info/missing.png" },
  })
  await expect(trigger).toHaveText("F")
  await expect(trigger.locator("img")).toHaveCount(0)
  account.setStatus({
    ...account.getStatus(),
    login: { state: "authorized", display_name: "Other Name", avatar_url: "javascript:alert(1)" },
  })
  await expect(trigger).toHaveText("O")
  await expect(trigger.locator("img")).toHaveCount(0)
})

test("an authorized PC with the connection off is not described as waiting", async ({ page, request }) => {
  const account = await fixture(page, request)
  account.setStatus({
    enabled: false, hub_url: hub, auth_mode: "account", online: false,
    has_token: true, login_available: true,
    login: { state: "authorized", username: "nosec_fixture_account_0123456789abcdef", display_name: "Fixture Account" },
    error: "remote: authorized host connection failed",
  })
  const saves: unknown[] = []
  await page.route("**/api/settings", async (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    const body = route.request().postDataJSON() as { remote?: { enabled?: boolean } }
    saves.push(body)
    account.setStatus({ ...account.getStatus(), enabled: true, error: undefined })
    await route.fulfill({ json: { settings: {
      tools: { disabled: [], enabled: [] }, ui: {}, search: {}, clients: {}, remote: body.remote,
    } } })
  })
  await page.goto("/")
  const menu = await accountMenu(page)
  await expect(menu.getByText("Signed in · PC connection is off", { exact: true })).toBeVisible()
  await expect(menu.getByText("Signed in · PC offline", { exact: true })).toHaveCount(0)
  await menu.getByRole("menuitem", { name: "Account details", exact: true }).click()
  const panel = page.getByTestId("desktop-account-dialog")
  await expect(panel.getByText("Signed in, but this PC's connection is off, so it is not connecting to the hub.")).toBeVisible()
  await expect(panel.getByText("Authorized. Waiting for this PC to connect to the hub.")).toHaveCount(0)
  await expect(panel.getByText("remote: authorized host connection failed")).toHaveCount(0)
  const toggle = panel.getByRole("switch", { name: "This PC's connection", exact: true })
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect.poll(() => saves.length).toBe(1)
  expect(saves[0]).toMatchObject({ remote: { enabled: true, hub_url: hub, auth_mode: "account" } })
  expect(account.starts).toEqual([])
  await expect(panel.getByText("Authorized. Waiting for this PC to connect to the hub.")).toBeVisible()
})

test("cancelling a replacement restores the original account and allows sign-out", async ({ page, request }) => {
  // Exercise the actual engine's login, cancel and logout endpoints.
  const original = (await (await request.get("/api/settings")).json()).settings.remote
  let origin = "", starts = 0, logouts = 0
  const gateway = createServer((req, res) => {
    req.resume()
    const reply = (data: unknown, status = 200) => res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify({ data }))
    if (req.url === "/admin/api/v1/auth/desktop/start") {
      starts++
      reply({ device_code: "d".repeat(64), user_code: "PUBLIC", verification_uri: origin + "/login?desktop_code=PUBLIC",
        expires_at: new Date(Date.now() + 300_000).toISOString(), interval: 5 }, 201)
    } else if (req.url === "/admin/api/v1/auth/desktop/poll") {
      reply(starts === 1 ? { status: "authorized", host_id: "a".repeat(32), user: { id: "b".repeat(32), username: "original-user" } }
        : { status: "authorization_pending" })
    } else if (req.url === "/admin/api/v1/auth/desktop/logout") {
      logouts++
      reply({ logged_out: true })
    } else res.writeHead(404).end()
  })
  gateway.listen(0, "127.0.0.1")
  await once(gateway, "listening")
  try {
    const address = gateway.address()
    if (!address || typeof address === "string") throw new Error("Missing test gateway address")
    origin = `http://127.0.0.1:${address.port}`
    const remote = { ...original, enabled: true, auth_mode: "account", hub_url: origin }
    expect((await request.put("/api/settings", { data: { remote } })).ok()).toBeTruthy()
    await page.goto("/")
    const menu = await accountMenu(page)
    await menu.getByRole("menuitem", { name: "Sign in", exact: true }).click()
    const panel = page.getByTestId("desktop-account-dialog")
    const signOut = panel.getByRole("button", { name: "Sign out", exact: true })
    await expect(signOut).toBeEnabled()
    await panel.getByRole("button", { name: "Reconnect as a new device" }).click()
    await page.getByRole("button", { name: "Confirm reconnect" }).click()
    await expect(panel.getByText("PUBLIC", { exact: true })).toBeVisible()
    await expect(signOut).toHaveCount(0)
    await panel.getByRole("button", { name: "Cancel sign-in" }).click()
    await expect(panel.getByText("Account: original-user", { exact: true })).toBeVisible()
    await expect(signOut).toBeEnabled()
    expect(logouts).toBe(0)
    await signOut.click()
    await expect(panel.getByRole("button", { name: "Sign in", exact: true })).toBeEnabled()
    expect(logouts).toBe(2) // The active and staged credentials are both revoked.
  } finally {
    gateway.close()
    expect((await request.put("/api/settings", { data: { remote: original } })).ok()).toBeTruthy()
  }
})

test("logout failure retains identity and successful logout keeps local conversations", async ({ page, request }) => {
  const account = await fixture(page, request, { ...anonymous, enabled: true, auth_mode: "account", has_token: true, online: true, login: { state: "authorized", username: "fixture-account", host_id: "pc", user_id: "owner" } })
  await freshConversation(page)
  await send(page, "Keep this local conversation while signing out of the server")
  await waitForIdle(page)
  const conversation = await page.getByTestId("thread-title").innerText()
  account.setRefuseLogout(true)
  const menu = await accountMenu(page)
  await menu.getByRole("menuitem", { name: "Sign out", exact: true }).click()
  const panel = page.getByTestId("desktop-account-dialog")
  await expect(panel.getByRole("alert")).toHaveText("The account action could not finish. Refresh the status or try again.")
  await panel.getByRole("button", { name: "Close", exact: true }).click()
  const retry = await accountMenu(page)
  await expect(retry.getByText("fixture-account", { exact: true })).toBeVisible()
  account.setRefuseLogout(false)
  await retry.getByRole("menuitem", { name: "Retry sign-out", exact: true }).click()
  await expect(panel.getByText("Sign in to associate this PC with your account.", { exact: true })).toBeVisible()
  await panel.getByRole("button", { name: "Close", exact: true }).click()
  const signedOut = await accountMenu(page)
  await expect(signedOut.getByRole("menuitem", { name: "Sign in", exact: true })).toBeVisible()
  await expect(signedOut.getByText("fixture-account", { exact: true })).toHaveCount(0)
  await page.keyboard.press("Escape")
  expect(account.logouts).toEqual([{}, {}])
  await expect(page.getByTestId("thread-title")).toHaveText(conversation)
  await send(page, "Continue the same local conversation after server sign out")
  await waitForIdle(page)
  expect(account.starts).toEqual([])
})

test("home, account and settings share action type and pointer and keyboard feedback", async ({ page, request }) => {
  await fixture(page, request, {
    ...anonymous, auth_mode: "account", has_token: true,
    login: { state: "authorized", display_name: "Preview" },
  })
  await page.emulateMedia({ reducedMotion: "reduce" })
  await page.goto("/")
  const home = page.locator(".wb-idea").first()
  const font = await home.evaluate(el => {
    const s = getComputedStyle(el)
    return { family: s.fontFamily, size: s.fontSize, weight: s.fontWeight, line: s.lineHeight }
  })
  const box = await home.boundingBox()
  await home.hover()
  await expect(home).toHaveCSS("cursor", "pointer")
  await expect(home).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  await expect(home).toHaveCSS("transition-duration", "0s")
  const hoverInk = await home.evaluate(el => getComputedStyle(el).color)
  const hoverFill = await home.evaluate(el => getComputedStyle(el).backgroundColor)
  await page.mouse.down()
  await expect(home).not.toHaveCSS("background-color", hoverFill)
  expect(await home.boundingBox()).toEqual(box)
  await page.mouse.move(0, 0)
  await page.mouse.up()

  const menu = await accountMenu(page)
  const details = menu.getByRole("menuitem", { name: "Account details" })
  await details.hover()
  await expect(details).toHaveCSS("color", hoverInk)
  await expect(details).toHaveCSS("background-color", hoverFill)
  await details.click()
  const account = page.getByTestId("desktop-account-dialog")
  const refresh = account.getByRole("button", { name: "Refresh account status" })
  await refresh.hover()
  await expect(refresh).toHaveCSS("color", hoverInk)
  await expect(refresh).toHaveCSS("background-color", hoverFill)
  await page.keyboard.press("Tab")
  await refresh.focus()
  await expect(refresh).toHaveCSS("outline-style", "solid")
  await expect(refresh).toHaveCSS("box-shadow", "none")
  await account.getByRole("button", { name: "Connection settings" }).click()
  const back = page.getByRole("button", { name: "Back to app" })
  await back.hover()
  await expect(back).toHaveCSS("color", hoverInk)
  await expect(back).toHaveCSS("background-color", hoverFill)
  await expect(back).toHaveCSS("font-family", font.family)
  await expect(back).toHaveCSS("font-size", font.size)
  await expect(back).toHaveCSS("font-weight", font.weight)
  await expect(back).toHaveCSS("line-height", font.line)
})

test("the portrait debug entry names the target mode and can be cancelled", async ({ page, request }, testInfo) => {
  await fixture(page, request, {
    ...anonymous, enabled: true, auth_mode: "account", has_token: true,
    login: { state: "authorized", display_name: "Fixture Account" },
  })
  const saves: Array<{ product?: { mode?: string } }> = []
  await page.route("**/api/settings", async (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    const save = route.request().postDataJSON()
    saves.push(save)
    // product-mode.spec.ts covers persistence with its own server.
    const response = await request.get("/api/settings")
    const { settings } = await response.json()
    await route.fulfill({
      response,
      json: { settings: { ...settings, product: { ...settings.product, ...save.product } } },
    })
  })
  await page.goto("/")
  const menu = await accountMenu(page)
  await menu.getByRole("menuitem", { name: "Account details", exact: true }).click()
  const panel = page.getByTestId("desktop-account-dialog")
  const portrait = panel.getByTestId("account-portrait")
  await portrait.click()
  await portrait.click()
  await portrait.click()

  const target = "Switch to gateway mode?"
  const hint = "Available models and settings depend on the mode."
  const cancel = panel.getByRole("button", { name: "Cancel", exact: true })
  const switchMode = panel.getByRole("button", { name: "Switch mode", exact: true })
  await expect(cancel).toBeFocused()
  await expect(cancel).toHaveAccessibleDescription(`${target} ${hint}`, { timeout: 4000 })
  await expect(switchMode).toHaveAccessibleDescription(`${target} ${hint}`)
  const confirm = panel.getByRole("group", { name: target, exact: true })
  await expect(confirm).toBeVisible()
  await expect(confirm).toHaveAccessibleDescription(hint)
  await page.keyboard.press("Tab")
  await expect(switchMode).toBeFocused()
  await page.keyboard.press("Shift+Tab")
  await expect(cancel).toBeFocused()
  await page.screenshot({ path: testInfo.outputPath("account-mode-confirm.png"), animations: "disabled" })
  expect(saves).toEqual([])

  const buttonRowOffset = async () => {
    const [cancelBox, switchBox] = await Promise.all([cancel.boundingBox(), switchMode.boundingBox()])
    return switchBox!.y - cancelBox!.y
  }
  await expect.poll(buttonRowOffset).toBe(0)
  for (const width of [520, 390]) {
    await page.setViewportSize({ width, height: 900 })
    await expect.poll(buttonRowOffset, { timeout: 4000 }).toBeGreaterThan(0)
  }
  await page.screenshot({ path: testInfo.outputPath("account-mode-confirm-narrow.png"), animations: "disabled" })

  await cancel.click()
  await expect(confirm).toHaveCount(0)
  await expect(portrait).toBeFocused()
  await expect(portrait).toHaveAccessibleName("Fixture Account")
  expect(saves).toEqual([])

  // The gesture is only a question: the same three clicks still switch once
  // the reader confirms the target.
  await portrait.click()
  await portrait.click()
  await portrait.click()
  const [saved] = await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/api/settings") && response.request().method() === "PUT"),
    switchMode.click(),
  ])
  expect(saved.ok()).toBe(true)
  expect(saves).toHaveLength(1)
  expect(saves[0]).toMatchObject({ product: { mode: "fofa" } })
  expect((await (await request.get("/api/meta")).json()).product_mode).toBe("local")
})

test("a refused system-browser open shows the sign-in address", async ({ page, request }, testInfo) => {
  const url = "https://account.example/device"
  await fixture(page, request, {
    ...anonymous, enabled: true, auth_mode: "account",
    login: { state: "authorization_pending", user_code: "ABCD-1234", verification_uri: url },
  })
  // Only the desktop window advertises open_url; the web harness never does.
  await page.route("**/api/meta", async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { ...body, capabilities: { ...body.capabilities, open_url: true } } })
  })
  const opened: string[] = []
  await page.route("**/api/open", async (route) => {
    opened.push((route.request().postDataJSON() as { url: string }).url)
    await route.fulfill({ status: 500, json: { error: "no browser on this host" } })
  })

  await page.goto("/?shell=desktop")
  const menu = await accountMenu(page)
  await menu.getByRole("menuitem", { name: "Account details", exact: true }).click()
  const panel = page.getByTestId("desktop-account-dialog")
  const link = panel.getByRole("link", { name: "Open sign-in page", exact: true })
  await expect(link).toHaveAttribute("href", url)
  await link.click()
  const notice = page.getByRole("alert").filter({ hasText: "Could not open the link. Copy it into your browser." })
  await expect(notice.getByText(url, { exact: true })).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath("account-link-refused.png"), animations: "disabled" })
  expect(opened).toEqual([url])
  await expect(panel.getByRole("link", { name: url, exact: true })).toBeVisible()
})

test("an accepted system-browser open leaves the app silent", async ({ page, request }) => {
  await fixture(page, request, {
    ...anonymous, enabled: true, auth_mode: "account",
    login: { state: "authorization_pending", user_code: "ABCD-1234", verification_uri: "https://account.example/device" },
  })
  await page.route("**/api/meta", async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { ...body, capabilities: { ...body.capabilities, open_url: true } } })
  })
  const opened: string[] = []
  await page.route("**/api/open", async (route) => {
    const url = (route.request().postDataJSON() as { url: string }).url
    opened.push(url)
    await route.fulfill({ json: { opened: url } })
  })

  await page.goto("/?shell=desktop")
  const menu = await accountMenu(page)
  await menu.getByRole("menuitem", { name: "Account details", exact: true }).click()
  await page.getByTestId("desktop-account-dialog").getByRole("link", { name: "Open sign-in page", exact: true }).click()
  await expect.poll(() => opened).toEqual(["https://account.example/device"])
  await expect(page.getByRole("alert")).toHaveCount(0)
})
