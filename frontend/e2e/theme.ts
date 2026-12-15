import { expect, test, type APIRequestContext, type Page } from "@playwright/test"

export type ThemeMode = "light" | "dark" | "system"

// The saved theme lives in the shared engine, so a page no longer follows the
// system just because it is new. Pin the mode for this page only: the server
// preference the other specs read stays untouched.
export async function pinTheme(page: Page, theme: ThemeMode, ui: Record<string, string> = {}) {
  await page.addInitScript(mode => localStorage.setItem("zwai.theme", mode), theme)
  await page.route("**/api/meta", async route => {
    const response = await route.fetch()
    const meta = await response.json()
    await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, ...ui, theme } } })
  })
}

// For cases that drive light and dark through emulateMedia.
export function followSystemTheme(page: Page, ui: Record<string, string> = {}) {
  return pinTheme(page, "system", ui)
}

// Assert before every appearance screenshot, so a pinned theme cannot yield
// two identical "light" and "dark" captures that still pass.
export async function expectTheme(page: Page, theme: "light" | "dark") {
  const root = page.locator("html")
  if (theme === "dark") await expect(root).toHaveClass(/\bdark\b/)
  else await expect(root).not.toHaveClass(/\bdark\b/)
}

// For cases that save a theme through the app. Returns a restore callback to
// run in `finally`, putting back the theme the server had before the case.
export async function keepServerTheme(request: APIRequestContext) {
  const response = await request.get("/api/settings")
  expect(response.ok()).toBe(true)
  const theme: string = (await response.json()).settings.ui?.theme || "system"
  return async () => {
    expect((await request.put("/api/settings", { data: { ui: { theme } } })).ok()).toBe(true)
  }
}

// Call at the top of a spec file whose cases switch the theme in the app.
// afterEach still runs when a case fails, so a failure cannot leak a theme.
export function restoreServerThemeAfterEach() {
  let restore: (() => Promise<void>) | undefined
  test.beforeEach(async ({ request }) => { restore = await keepServerTheme(request) })
  test.afterEach(async () => { await restore?.(); restore = undefined })
}
