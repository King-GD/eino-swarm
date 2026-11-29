import { readFileSync } from "node:fs"

import { expect, test } from "@playwright/test"

import { RELEASE_REPO, RELEASES_LATEST_URL } from "../src/lib/app-update"

const shell = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8")) as {
  version: string
}

function bump(version: string): string {
  const [major, minor, patch] = version.split(".").map(Number)
  return `${major}.${minor}.${patch + 1}`
}

function release(version: string) {
  return {
    tag_name: "v" + version,
    html_url: "https://github.com/" + RELEASE_REPO + "/releases/tag/v" + version,
    draft: false,
    prerelease: false,
    assets: [
      {
        name: "zwai-" + version + "-android.apk",
        browser_download_url:
          "https://github.com/" +
          RELEASE_REPO +
          "/releases/download/v" +
          version +
          "/zwai-" +
          version +
          "-android.apk",
      },
    ],
  }
}

test("the menu check shows progress, then latest, an update, or the feed error", async ({ page }) => {
  let mode: "update" | "current" | "error" = "update"
  await page.route(RELEASES_LATEST_URL, async (route) => {
    if (mode === "error") {
      await route.fulfill({
        status: 403,
        contentType: "application/json",
        body: JSON.stringify({ message: "feed refused the check" }),
      })
      return
    }
    if (mode === "update") await new Promise((r) => setTimeout(r, 400))
    const version = mode === "current" ? shell.version : bump(shell.version)
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(release(version)),
    })
  })

  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "检查新版本" }).click()

  await expect(page.getByRole("status")).toHaveText("正在获取版本")
  await expect(page.getByRole("progressbar")).toBeVisible()
  await expect(page.getByRole("status")).toHaveText(`有新版本 ${bump(shell.version)}，是否升级？`)
  await expect(page.getByRole("button", { name: "更新" })).toBeVisible()
  await page.getByRole("dialog", { name: "检查新版本" }).getByRole("button", { name: "以后再说" }).click()
  await expect(page.getByRole("dialog", { name: "检查新版本" })).toHaveCount(0)

  mode = "error"
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "检查新版本" }).click()
  await expect(page.getByRole("alert")).toHaveText("feed refused the check")
  await expect(page.getByRole("button", { name: "更新" })).toHaveCount(0)
  await page.getByRole("dialog", { name: "检查新版本" }).getByRole("button", { name: "关闭" }).click()

  mode = "current"
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "检查新版本" }).click()
  await expect(page.getByRole("status")).toHaveText("已经是最新版本")
  await expect(page.getByRole("button", { name: "更新" })).toHaveCount(0)
})

test("the Android menu skips a newer desktop-only Release", async ({ page }) => {
  await page.addInitScript((version) => {
    Object.assign(window, {
      CapacitorCustomPlatform: { name: "android" },
      Capacitor: {
        PluginHeaders: [{ name: "App", methods: [{ name: "getInfo", rtype: "promise" }] }],
        nativePromise: async (plugin: string, method: string) => {
          if (plugin === "App" && method === "getInfo") return { version }
          throw new Error("unsupported test bridge call")
        },
      },
    })
  }, shell.version)
  const androidVersion = bump(shell.version)
  const macVersion = bump(androidVersion)
  const macOnly = { ...release(macVersion), assets: [{ name: `zwai-${macVersion}-darwin-arm64.zip` }] }
  await page.route(RELEASES_LATEST_URL, async (route) => {
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(macOnly) })
  })
  await page.route("https://api.github.com/repos/LubyRuffy/eino-swarm/releases?*", async (route) => {
    await route.fulfill({ status: 200, contentType: "application/json",
      body: JSON.stringify([macOnly, release(androidVersion)]) })
  })
  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "检查新版本" }).click()
  const dialog = page.getByRole("dialog", { name: "检查新版本" })
  await expect(dialog.getByRole("status")).toHaveText(`有新版本 ${androidVersion}，是否升级？`)
  await expect(dialog.getByRole("button", { name: "更新" })).toBeVisible()
})

test("an Android update stays above the signed-out user center", async ({ page }) => {
  const next = bump(shell.version)
  await page.addInitScript((version) => {
    localStorage.removeItem("zwai.phone.mode")
    Object.assign(window, {
      CapacitorCustomPlatform: { name: "android" },
      Capacitor: {
        PluginHeaders: [{ name: "App", methods: [{ name: "getInfo", rtype: "promise" }] }],
        nativePromise: async (plugin: string, method: string) => {
          if (plugin === "App" && method === "getInfo") return { version }
          throw new Error("unsupported test bridge call")
        },
      },
    })
  }, shell.version)
  await page.route(RELEASES_LATEST_URL, async (route) => {
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(release(next)) })
  })
  await page.goto("/")
  const banner = page.getByTestId("app-update")
  const heading = page.getByRole("heading", { name: "用户中心", exact: true })
  await expect(banner).toBeVisible()
  await expect(banner.getByRole("status")).toHaveText(`有新版本 ${next}`)
  const placed = await page.evaluate(() => {
    const offer = document.querySelector("[data-testid=app-update]")
    const account = document.querySelector("[data-testid=gateway-account]")
    const title = document.querySelector("h1")
    if (!offer || !account || !title) return null
    const offerBox = offer.getBoundingClientRect()
    const titleBox = title.getBoundingClientRect()
    return {
      outside: !account.contains(offer),
      above: offerBox.bottom <= titleBox.top + 1,
    }
  })
  expect(placed).toEqual({ outside: true, above: true })
  await heading.evaluate((title) => title.parentElement?.parentElement?.scrollTo(0, 400))
  await expect(banner).toBeVisible()
  expect(await banner.boundingBox()).not.toBeNull()
})

test("one Android download follows navigation and the manual update sheet", async ({ page }) => {
  const next = bump(shell.version)
  await page.addInitScript((version) => {
    type Progress = (value: { received: number; total: number }) => void
    const listeners = new Map<string, Progress>()
    const installs: (() => void)[] = []
    let nextListener = 0
    Object.assign(window, {
      testAppUpdate: {
        calls: () => ({ installs: installs.length, listeners: listeners.size }),
        progress: (received: number) => listeners.forEach((notify) => notify({ received, total: 100 })),
        finish: () => installs.forEach((resolve) => resolve()),
      },
      CapacitorCustomPlatform: { name: "android" },
      Capacitor: {
        PluginHeaders: [
          { name: "App", methods: [{ name: "getInfo", rtype: "promise" }] },
          { name: "AppUpdate", methods: [
            { name: "addListener" }, { name: "removeListener" }, { name: "install", rtype: "promise" },
          ] },
        ],
        nativeCallback(plugin: string, method: string, options: { callbackId: string }, notify: Progress) {
          if (plugin !== "AppUpdate") throw new Error("unsupported test bridge call")
          if (method === "addListener") {
            const id = String(++nextListener)
            listeners.set(id, notify)
            return id
          }
          if (method === "removeListener") listeners.delete(options.callbackId)
        },
        nativePromise(plugin: string, method: string) {
          if (plugin === "App" && method === "getInfo") return Promise.resolve({ version })
          if (plugin === "AppUpdate" && method === "install") return new Promise<void>((resolve) => installs.push(resolve))
          throw new Error("unsupported test bridge call")
        },
      },
    })
  }, shell.version)
  await page.route(RELEASES_LATEST_URL, (route) => route.fulfill({ json: release(next) }))
  await page.goto("/?mock=1&tick=0")

  const banner = page.getByTestId("app-update")
  const update = (view: typeof banner) => view.getByRole("button", { name: "更新", exact: true })
  await update(banner).click()
  await expect.poll(() => page.evaluate(() => window.testAppUpdate.calls())).toEqual({ installs: 1, listeners: 1 })
  await page.evaluate(() => window.testAppUpdate.progress(40))
  await expect(banner.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40")

  // The inbox shares a branch with the thread, but opening User center used
  // to mount a second banner with a fresh, actionable offer over the first.
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "用户中心" }).click()
  await expect(page.getByRole("dialog", { name: "用户中心" })).toBeVisible()
  await expect(banner).toHaveCount(1)
  await expect(banner.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40")
  await expect(update(banner)).toBeDisabled()
  await page.getByRole("dialog", { name: "用户中心" }).getByRole("button", { name: "关闭" }).click()

  await page.getByTestId("new-chat").click()
  await expect(page.getByLabel("新消息")).toBeVisible()
  await expect(banner.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: "菜单" }).click()
  await page.getByRole("menuitem", { name: "检查新版本" }).click()
  const sheet = page.getByRole("dialog", { name: "检查新版本" })
  await expect(sheet.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40")
  await expect(update(sheet)).toBeDisabled()
  await page.evaluate(() => window.testAppUpdate.progress(75))
  await expect(sheet.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "75")
  await page.getByRole("button", { name: "关闭" }).click()
  await expect(banner.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "75")
  await page.evaluate(() => window.testAppUpdate.finish())
  await expect.poll(() => page.evaluate(() => window.testAppUpdate.calls())).toEqual({ installs: 1, listeners: 0 })
  await expect(banner.getByRole("progressbar")).toHaveCount(0)
})

declare global {
  interface Window {
    testAppUpdate: {
      calls(): { installs: number; listeners: number }
      progress(received: number): void
      finish(): void
    }
  }
}

test("the iOS menu has no GitHub installer check", async ({ page }) => {
  await page.addInitScript((version) => {
    Object.assign(window, {
      CapacitorCustomPlatform: { name: "ios" },
      Capacitor: {
        PluginHeaders: [{ name: "App", methods: [{ name: "getInfo", rtype: "promise" }] }],
        nativePromise: async (plugin: string, method: string) => {
          if (plugin === "App" && method === "getInfo") return { version }
          throw new Error("unsupported test bridge call")
        },
      },
    })
  }, shell.version)
  let checks = 0
  await page.route(RELEASES_LATEST_URL, async (route) => {
    checks += 1
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(release(bump(shell.version))) })
  })
  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "返回" }).click()
  await page.getByRole("button", { name: "菜单" }).click()
  await expect(page.getByRole("menuitem", { name: "检查新版本" })).toHaveCount(0)
  await expect(page.getByTestId("app-version")).toContainText(shell.version)
  expect(checks).toBe(0)
})
