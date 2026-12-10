import { expect, test } from "@playwright/test"

for (const palette of ["zwai", "fofa"] as const) {
  for (const theme of ["light", "dark"] as const) {
    test(`first paint and native window use the ${palette} ${theme} palette background`, async ({ page }) => {
      await page.addInitScript(({ palette, theme }) => {
        localStorage.setItem("zwai.theme", theme)
        localStorage.setItem("zwai.appearance", JSON.stringify({ palette }))
      }, { palette, theme })
      await page.route("**/api/meta", async route => {
        const response = await route.fetch()
        const meta = await response.json()
        await route.fulfill({ response, json: { ...meta, ui: { ...meta.ui, palette } } })
      })

      // Capture the document with the app bundle unavailable, as it looks
      // before the main stylesheet has arrived or React has mounted.
      const appAssets = /\/assets\/[^/]+\.(?:js|css)$/
      await page.route(appAssets, route => route.abort())
      await page.goto("/?shell=desktop&pid=9000&recovery=1")
      await expect(page.locator("#root")).toBeEmpty()
      const root = page.locator("html")
      const firstPaint = await root.evaluate(node => getComputedStyle(node).backgroundColor)

      await page.unroute(appAssets)
      const [nativeWrite] = await Promise.all([
        page.waitForResponse(response => response.url().endsWith("/api/desktop/window-background")
          && response.request().method() === "PUT"),
        page.reload(),
      ])
      await expect(page.locator("#welcome-title")).toBeVisible()
      await expect(root).toHaveAttribute("data-palette", palette)
      const loaded = await root.evaluate(node => {
        const token = getComputedStyle(node).getPropertyValue("--background")
        const sample = document.createElement("span")
        sample.style.backgroundColor = `hsl(${token})`
        document.body.append(sample)
        const paletteColor = getComputedStyle(sample).backgroundColor
        sample.remove()
        return { paletteColor, rootColor: getComputedStyle(node).backgroundColor }
      })
      const channels = loaded.paletteColor.match(/^rgb\((\d+), (\d+), (\d+)\)$/)?.slice(1).map(Number)
      expect(channels).toHaveLength(3)
      expect(firstPaint).toBe(loaded.paletteColor)
      expect(loaded.rootColor).toBe(loaded.paletteColor)
      expect(nativeWrite.status()).toBe(204)
      expect(nativeWrite.request().postDataJSON()).toEqual({ colour: channels })
    })
  }
}
