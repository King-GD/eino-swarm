import { expect, test as base, type Locator, type Page, type TestInfo } from "@playwright/test"

import { openConversationList } from "./session"
import { expectTheme, followSystemTheme } from "./theme"

const record = process.env.ZWAI_E2E_PIN_CHAT_EVIDENCE === "1"
const test = base.extend<{
  seed: {
    thread: (title: string, project_id?: string) => Promise<string>
    project: (name: string) => Promise<string>
    pin: (id: string) => Promise<void>
  }
}>({
  seed: async ({ request }, use) => {
    const paths: string[] = []
    const create = async (kind: "thread" | "project", data: Record<string, string | undefined>) => {
      const path = `/api/${kind}s`
      const response = await request.post(path, { data })
      expect(response.status()).toBe(201)
      const id: string = (await response.json())[kind].id
      paths.unshift(`${path}/${id}`)
      return id
    }
    try {
      await use({
        thread: (title, project_id) => create("thread", { title, project_id }),
        project: (name) => create("project", { name }),
        pin: async (id) => {
          const response = await request.patch(`/api/threads/${id}`, { data: { pinned: true } })
          expect(response.ok()).toBe(true)
        },
      })
    } finally {
      for (const path of paths) {
        const response = await request.delete(path)
        expect(response.ok() || response.status() === 404).toBe(true)
      }
    }
  },
})

const rows = (root: Locator) => root.getByTestId("thread-row")
const row = (root: Locator, id: string) => rows(root).and(root.locator(`[data-id="${id}"]`))
const ids = (list: Locator) => rows(list).evaluateAll(elements => elements.map(el => el.getAttribute("data-id")))
const more = (item: Locator) => item.getByRole("button", {
  name: /^(More|更多)$/,
  includeHidden: true,
})
const menu = (page: Page) => page.getByRole("menu")
const item = (page: Page, name: string) => menu(page).getByRole("menuitem", { name, exact: true })

async function openMenu(page: Page, target: Locator) {
  await target.hover()
  await more(target).click()
  await expect(menu(page)).toBeVisible()
}

function settledBackgroundColor(target: Locator) {
  return target.evaluate(async el => {
    // getAnimations flushes pending style changes before reporting CSS transitions.
    // Recheck after waiting in case another style change replaced a transition.
    while (true) {
      const transitions = el.getAnimations().filter(animation =>
        animation instanceof CSSTransition &&
        animation.transitionProperty === "background-color" &&
        animation.playState !== "finished",
      )
      if (transitions.length === 0) return getComputedStyle(el).backgroundColor
      await Promise.allSettled(transitions.map(transition => transition.finished))
    }
  })
}

async function screenshot(page: Page, info: TestInfo, name: string) {
  if (record) await page.screenshot({ path: info.outputPath(`${name}.png`), animations: "disabled" })
}

async function expectMoreTooltip(page: Page, theme: "light" | "dark", name = "更多") {
  const tip = page.getByRole("tooltip", { name })
  await expect(tip).toBeVisible()
  const { backgroundColor, color } = await page.evaluate(() => {
    const swatch = document.createElement("span")
    swatch.hidden = true
    swatch.style.backgroundColor = "hsl(var(--popover))"
    swatch.style.color = "hsl(var(--popover-foreground))"
    document.body.append(swatch)
    const { backgroundColor, color } = getComputedStyle(swatch)
    swatch.remove()
    return { backgroundColor, color }
  })
  await expect(tip).toHaveCSS("background-color", backgroundColor)
  await expect(tip).toHaveCSS("border", `1px solid ${color}`)
  await expect(tip).toHaveCSS("color", color)
  await expect(tip).toHaveCSS("border-radius", "0px")
  await expect(tip).toHaveCSS("box-shadow", "none")

  // Chromium serializes the computed HSL colors as RGB channels.
  const [backgroundLevel, textLevel] = [backgroundColor, color].map(value => {
    const [red, green, blue] = value.match(/\d+/g)!.map(Number)
    return (red + green + blue) / 3
  })
  if (theme === "light") {
    expect(backgroundLevel).toBe(255)
    expect(textLevel).toBeLessThan(128)
  } else {
    expect(backgroundLevel).toBeLessThan(128)
    expect(textLevel).toBeGreaterThan(128)
  }
  return tip
}

test.use({
  video: record ? { mode: "on", size: { width: 1440, height: 900 } } : "off",
  launchOptions: record ? { slowMo: 280 } : undefined,
})

test("pins, folds, reloads and unpins either copy without affecting project pins", async ({ page, seed }, info) => {
  await followSystemTheme(page, { locale: "zh", palette: "fofa" })
  await page.addInitScript(() => localStorage.setItem("zwai.locale", "zh"))
  await page.emulateMedia({ colorScheme: "light" })
  const project = await seed.project("发布计划")
  const projectThread = await seed.thread("项目发布计划", project)
  await seed.pin(projectThread)
  await seed.thread("会议纪要")
  const first = await seed.thread("每周进度")
  const second = await seed.thread("待办清单")

  await page.goto("/")
  await openConversationList(page)
  const chats = page.getByTestId("dest-chats")
  const projects = page.getByTestId("dest-projects")
  const pinned = page.getByTestId("pinned-recents-list")
  const pinnedProjects = page.getByTestId("pinned-list")
  const recents = page.getByTestId("recents-list")
  const fold = pinned.getByRole("button", { name: "置顶", exact: true })
  const foldProjects = pinnedProjects.getByRole("button", { name: "置顶", exact: true })
  const firstRecent = row(recents, first)
  const secondRecent = row(recents, second)
  const firstPin = row(pinned, first)
  const secondPin = row(pinned, second)

  await chats.click()
  await expectTheme(page, "light")
  await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  await expect(firstRecent).toBeVisible()
  await expect(secondRecent).toBeVisible()
  const original = await ids(recents)
  await expect(pinned).toHaveCount(0)
  await expect(pinnedProjects).toHaveCount(0)

  await expect(more(firstRecent)).not.toHaveAttribute("title")
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")
  await expect(more(firstRecent)).toHaveCSS("pointer-events", "none")
  const normal = await settledBackgroundColor(firstRecent)
  await firstRecent.hover()
  await expect(firstRecent).not.toHaveCSS("background-color", normal)
  await expect(secondRecent).toHaveCSS("background-color", normal)
  await expect(more(firstRecent)).toHaveCSS("opacity", "1")
  await expect(more(secondRecent)).toHaveCSS("opacity", "0")
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await screenshot(page, info, "01-only-hovered-row")
  await more(firstRecent).hover()
  await expectMoreTooltip(page, "light")
  await screenshot(page, info, "02-more-tooltip-light")
  await chats.hover()
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await expect(firstRecent).toHaveCSS("background-color", normal)
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")
  await expect(more(firstRecent)).toHaveCSS("pointer-events", "none")

  await firstRecent.hover()
  await more(firstRecent).hover()
  await expectMoreTooltip(page, "light")
  await more(firstRecent).click()
  await expect(menu(page).getByRole("menuitem")).toHaveText(["置顶", "重命名", "导出与分享", "删除"])
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await item(page, "置顶").hover()
  await expect(firstRecent).not.toHaveCSS("background-color", normal)
  await expect(more(firstRecent)).toHaveCSS("opacity", "1")
  await item(page, "置顶").click()
  await expect(firstPin).toBeVisible()
  expect(await pinned.evaluate(el => el.nextElementSibling?.getAttribute("data-testid")))
    .toBe("recents-list")
  expect(await ids(recents)).toEqual(original)
  await secondRecent.hover()
  await expect(more(secondRecent)).toHaveCSS("opacity", "1")
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")
  await expect(more(firstRecent)).toHaveCSS("pointer-events", "none")
  await expect(more(firstPin)).toHaveCSS("opacity", "0")
  await screenshot(page, info, "03-pinned-and-original")

  await firstRecent.getByRole("button", { name: "每周进度", exact: true }).focus()
  await page.keyboard.press("Tab")
  await expect(more(firstRecent)).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(menu(page)).toBeVisible()
  await page.mouse.click(760, 200)
  await expect(menu(page)).toHaveCount(0)
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")

  await fold.click()
  await expect(fold).toHaveAttribute("aria-expanded", "false")
  await expect(rows(pinned)).toHaveCount(0)
  expect(await ids(recents)).toEqual(original)
  await screenshot(page, info, "04-pinned-collapsed")
  await page.reload()
  await expect(fold).toHaveAttribute("aria-expanded", "false")
  await expect(rows(pinned)).toHaveCount(0)
  await fold.click()
  await expect(firstPin).toBeVisible()
  await screenshot(page, info, "05-pinned-expanded")
  await fold.click()

  await projects.click()
  await expect(row(pinnedProjects, projectThread)).toBeVisible()
  await expect(row(pinnedProjects, first)).toHaveCount(0)
  await expect(pinned).toHaveCount(0)
  await foldProjects.click()
  await expect(foldProjects).toHaveAttribute("aria-expanded", "false")
  await chats.click()
  await expect(fold).toHaveAttribute("aria-expanded", "false")
  await openMenu(page, secondRecent)
  await item(page, "置顶").click()
  await expect(fold).toHaveAttribute("aria-expanded", "true")
  await expect.poll(() => ids(pinned)).toEqual([second, first])
  expect(await ids(recents)).toEqual(original)
  await projects.click()
  await expect(foldProjects).toHaveAttribute("aria-expanded", "false")
  await chats.click()

  await firstPin.hover()
  await expect(firstPin).not.toHaveCSS("background-color", normal)
  await expect(firstRecent).toHaveCSS("background-color", normal)
  await expect(more(firstPin)).toHaveCSS("opacity", "1")
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")
  await firstRecent.hover()
  await expect(firstPin).toHaveCSS("background-color", normal)
  await expect(more(firstPin)).toHaveCSS("opacity", "0")
  await expect(more(firstRecent)).toHaveCSS("opacity", "1")
  await page.reload()
  await expect(fold).toHaveAttribute("aria-expanded", "true")
  await expect.poll(() => ids(pinned)).toEqual([second, first])
  expect(await ids(recents)).toEqual(original)
  await screenshot(page, info, "06-pins-after-reload")

  await page.emulateMedia({ colorScheme: "dark" })
  await expectTheme(page, "dark")
  await firstPin.hover()
  await more(firstPin).hover()
  await expectMoreTooltip(page, "dark")
  await screenshot(page, info, "07-more-tooltip-dark")
  await firstPin.getByTestId("row-label").click()
  await expect(firstPin).toHaveAttribute("aria-current", "true")
  await expect(firstRecent).toHaveAttribute("aria-current", "true")
  await chats.hover()
  const selectedDark = await settledBackgroundColor(firstPin)
  await firstPin.hover()
  await expect(firstPin).not.toHaveCSS("background-color", selectedDark)
  await expect(firstRecent).toHaveCSS("background-color", selectedDark)
  await chats.hover()
  await expect(page.getByRole("tooltip")).toHaveCount(0)

  await page.setViewportSize({ width: 400, height: 820 })
  await expect(page.locator("[data-sidebar-toggle]")).toHaveAttribute("aria-expanded", "false")
  await openConversationList(page)
  await expect(firstPin).toBeVisible()
  await expect(firstRecent).toBeVisible()
  await expect(secondPin).toBeVisible()
  await secondPin.getByRole("button", { name: "待办清单", exact: true }).focus()
  await page.keyboard.press("Tab")
  await expect(more(secondPin)).toBeFocused()
  await expect(more(secondPin)).toHaveCSS("opacity", "1")
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "取消置顶")).toBeFocused()
  await expect(menu(page).getByRole("menuitem").first()).toHaveText("取消置顶")
  await expect(page.getByRole("tooltip")).toHaveCount(0)
  await screenshot(page, info, "08-keyboard-menu-narrow")
  await page.keyboard.press("Escape")
  await expect(more(secondPin)).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "取消置顶")).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(secondPin).toHaveCount(0)
  await expect(more(secondRecent)).toBeFocused()
  await screenshot(page, info, "10-keyboard-focus-returned")
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.emulateMedia({ colorScheme: "light" })
  await expectTheme(page, "light")
  await openMenu(page, secondRecent)
  await expect(menu(page).getByRole("menuitem").first()).toHaveText("置顶")
  await item(page, "置顶").click()
  await expect(secondPin).toBeVisible()
  await openMenu(page, secondRecent)
  await item(page, "取消置顶").click()
  await expect(secondPin).toHaveCount(0)
  expect(await ids(recents)).toEqual(original)

  await expect(secondRecent).not.toHaveAttribute("aria-current", "true")
  await chats.hover()
  const idle = await settledBackgroundColor(secondRecent)
  for (const [key, name, saved, screenshotName] of [
    ["Enter", "待办清单更新", "待办清单更新", "13-rename-saved"],
    ["Escape", "这次修改应取消", "待办清单更新", "14-rename-cancelled"],
  ]) {
    await openMenu(page, secondRecent)
    await item(page, "重命名").click()
    const editor = recents.getByRole("textbox")
    await editor.fill(name)
    await editor.press(key)
    await expect(secondRecent.getByTestId("row-label")).toHaveText(saved)
    await chats.hover()
    await expect(secondRecent).toHaveCSS("background-color", idle)
    await expect(more(secondRecent)).toHaveCSS("opacity", "0")
    await screenshot(page, info, screenshotName)
  }

  await openMenu(page, firstPin)
  await item(page, "取消置顶").click()
  await expect(pinned).toHaveCount(0)
  expect(await ids(recents)).toEqual(original)
  await openMenu(page, firstRecent)
  await expect(menu(page).getByRole("menuitem").first()).toHaveText("置顶")
  await screenshot(page, info, "09-unpin-synced")
  await item(page, "置顶").click()
  await firstPin.getByTestId("row-label").click()
  await expect(firstPin).toHaveAttribute("aria-current", "true")
  await expect(firstRecent).toHaveAttribute("aria-current", "true")
  await chats.hover()
  await expect(more(firstPin)).toHaveCSS("opacity", "0")
  const selected = await settledBackgroundColor(firstPin)
  await firstPin.hover()
  await expect(firstPin).not.toHaveCSS("background-color", selected)
  await expect(firstRecent).toHaveCSS("background-color", selected)
  await expect(more(firstPin)).toHaveCSS("opacity", "1")
  await expect(more(firstRecent)).toHaveCSS("opacity", "0")
  await screenshot(page, info, "11-selected-row-hover")
  await chats.hover()
  await expect(firstPin).toHaveCSS("background-color", selected)
  await expect(more(firstPin)).toHaveCSS("opacity", "0")

  await openMenu(page, firstPin)
  await item(page, "重命名").click()
  const rename = pinned.getByRole("textbox")
  await rename.fill("每周进度更新")
  await rename.press("Enter")
  await expect(firstPin.getByTestId("row-label")).toHaveText("每周进度更新")
  await expect(firstRecent.getByTestId("row-label")).toHaveText("每周进度更新")
  await openMenu(page, firstRecent)
  await item(page, "导出与分享").click()
  await expect(page.getByTestId("conversation-export")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByTestId("conversation-export")).toHaveCount(0)
  await openMenu(page, firstRecent)
  await item(page, "删除").click()
  await page.getByRole("button", { name: "删除会话" }).click()
  await expect(firstRecent).toHaveCount(0)
  await expect(pinned).toHaveCount(0)

  await projects.click()
  await expect(foldProjects).toHaveAttribute("aria-expanded", "false")
  await foldProjects.click()
  const folder = page.getByRole("button", { name: "发布计划", exact: true })
  await expect(folder).toHaveAttribute("aria-expanded", "false")
  const projectPin = row(pinnedProjects, projectThread)
  await projectPin.getByRole("button", { name: "项目发布计划", exact: true }).focus()
  await page.keyboard.press("Tab")
  await expect(more(projectPin)).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "取消置顶")).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(projectPin).toHaveCount(0)
  await expect(folder).toBeFocused()
})

test("shows the complete pinned section while Recents keeps its preview and drag order", async ({ page, seed }, info) => {
  await followSystemTheme(page, { palette: "zwai" })
  await page.emulateMedia({ colorScheme: "light" })
  const saved: string[] = []
  for (let index = 1; index <= 6; index++) {
    const id = await seed.thread(`Pinned topic ${index}`)
    saved.unshift(id)
    await seed.pin(id)
  }
  await page.goto("/")
  await openConversationList(page)
  await page.getByTestId("dest-chats").click()
  const pinned = page.getByTestId("pinned-recents-list")
  const recents = page.getByTestId("recents-list")
  const preview = recents.getByRole("button", { name: "Show more", exact: true })
  await expect.poll(() => ids(pinned)).toEqual(saved)
  await expect(row(recents, saved[4])).toBeVisible()
  await expect(row(recents, saved[5])).toHaveCount(0)
  await expect(more(row(pinned, saved[0]))).toHaveAccessibleName("More")
  await preview.click()
  await expect(row(recents, saved[5])).toBeVisible()
  await row(recents, saved[1]).dragTo(row(recents, saved[0]))
  const reordered = [saved[1], saved[0], ...saved.slice(2)]
  await expect.poll(async () => (await ids(recents)).slice(0, 6)).toEqual(reordered)
  expect(await ids(pinned)).toEqual(saved)
  await page.reload()
  await expect.poll(async () => (await ids(recents)).slice(0, 5)).toEqual(reordered.slice(0, 5))
  await expect.poll(() => ids(pinned)).toEqual(saved)

  await page.setViewportSize({ width: 1440, height: 500 })
  await preview.click()
  const bottomRow = row(recents, saved[4])
  const scrollArea = page.locator("[data-sidebar-thread-scroll]")
  await bottomRow.evaluate((el) => {
    const area = el.closest("[data-sidebar-thread-scroll]")!
    area.scrollTop += el.getBoundingClientRect().bottom - area.getBoundingClientRect().bottom + 2
  })
  const area = (await scrollArea.boundingBox())!
  const bottom = (await bottomRow.boundingBox())!
  expect(area.y + area.height - bottom.y - bottom.height).toBeLessThan(7)
  await page.mouse.move(bottom.x + bottom.width / 2, bottom.y + bottom.height / 2)
  await more(bottomRow).hover()
  await expectTheme(page, "light")
  await expect(page.locator("html")).toHaveAttribute("data-palette", "zwai")
  const tip = await expectMoreTooltip(page, "light", "More")
  await expect(tip).toHaveAttribute("data-side", "top")
  const bounds = (await tip.boundingBox())!
  expect(bounds.y).toBeGreaterThanOrEqual(area.y)
  expect(bounds.y + bounds.height).toBeLessThanOrEqual(bottom.y + bottom.height)
  expect(bounds.x).toBeGreaterThanOrEqual(0)
  expect(bounds.x + bounds.width).toBeLessThanOrEqual(page.viewportSize()!.width)
  expect(await scrollArea.getByRole("tooltip").count()).toBe(0)
  await screenshot(page, info, "12-tooltip-at-scroll-bottom")
  await page.emulateMedia({ colorScheme: "dark" })
  await expectTheme(page, "dark")
  await expectMoreTooltip(page, "dark", "More")
})
