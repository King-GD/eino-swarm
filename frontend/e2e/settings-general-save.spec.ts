import { expect, test as base, type Locator, type Page } from "@playwright/test"
import type { SettingsPatch } from "../src/lib/types"

const settingsURL = "**/api/settings"

const test = base.extend<{ general: Locator }>({
  general: async ({ page, request }, use) => {
    const { settings } = await (await request.get("/api/settings")).json()
    try {
      await expect(await request.put("/api/settings", {
        data: { ui: { locale: "en", font: "system" } },
      })).toBeOK()
      await page.goto("/")
      await page.getByRole("button", { name: "Settings", exact: true }).click()
      const dialog = page.getByRole("dialog")
      await dialog.getByRole("tab", { name: "General", exact: true }).click()
      await use(dialog)
    } finally {
      await page.close()
      await expect(await request.put("/api/settings", { data: { ui: settings.ui } })).toBeOK()
    }
  },
})

async function choose(page: Page, dialog: Locator, label: string, option: string) {
  await dialog.getByRole("combobox", { name: label, exact: true }).click()
  await page.getByRole("option", { name: option, exact: true }).click()
}

function settingsWrite(page: Page, status: number) {
  return page.waitForResponse(response => response.url().endsWith("/api/settings")
    && response.request().method() === "PUT" && response.status() === status)
}

test("a failed language save keeps Settings open and retries the same choice", async ({ page, request, general }) => {
  let rejectWrite = true
  const writes: SettingsPatch[] = []
  await page.route(settingsURL, async route => {
    if (route.request().method() !== "PUT") return route.continue()
    writes.push(route.request().postDataJSON())
    if (!rejectWrite) return route.continue()
    await route.fulfill({ status: 500, json: { error: "Settings storage unavailable" } })
  })

  const failed = settingsWrite(page, 500)
  await choose(page, general, "Language", "中文")
  await failed
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
  const notice = general.locator(".settings-save-status")
  await expect(notice).toHaveText("有更改未保存", { timeout: 4000 })
  const back = general.getByRole("button", { name: "返回应用", exact: true })

  const failedRetry = settingsWrite(page, 500)
  await back.click()
  await failedRetry
  await expect(notice).toHaveText("有更改未保存")
  const { settings } = await (await request.get("/api/settings")).json()
  expect(settings.ui.locale).toBe("en")

  rejectWrite = false
  await back.click()
  await expect(general).toBeHidden()
  expect(writes).toHaveLength(3)
  expect(writes[0]).toMatchObject({ ui: { locale: "zh" } })
  expect(writes[1]).toEqual(writes[0])
  expect(writes[2]).toEqual(writes[0])
  await page.reload()
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
})

test("changing the UI font previews immediately and writes through Settings once", async ({ page, general }) => {
  const writes: SettingsPatch[] = []
  await page.route(settingsURL, async route => {
    if (route.request().method() === "PUT") writes.push(route.request().postDataJSON())
    await route.continue()
  })
  await choose(page, general, "UI font", "Serif")
  await expect(page.locator("html")).toHaveAttribute("data-font", "serif")
  await general.getByRole("button", { name: "Back to app", exact: true }).click()
  await expect(general).toBeHidden()
  expect(writes).toHaveLength(1)
  expect(writes[0]).toMatchObject({ ui: { locale: "en", font: "serif" } })
  await page.reload()
  await expect(page.locator("html")).toHaveAttribute("data-font", "serif")
})

test("returning after rapid language and font changes saves the latest choices", async ({ page, request, general }) => {
  await choose(page, general, "Language", "中文")
  await choose(page, general, "UI 字体", "衬线")
  await general.getByRole("button", { name: "返回应用", exact: true }).click()
  await expect(general).toBeHidden()

  const { settings } = await (await request.get("/api/settings")).json()
  expect(settings.ui).toMatchObject({ locale: "zh", font: "serif" })
  await page.reload()
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
  await expect(page.locator("html")).toHaveAttribute("data-font", "serif")
})
