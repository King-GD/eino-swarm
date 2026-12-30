import { expect, test, type Locator, type Page } from "@playwright/test"

import { expectEditorText, freshConversation, reloadOpenConversation, waitForDraftSaved, waitForIdle } from "./session"
import { expectTheme, followSystemTheme } from "./theme"

const builtin = [
  ["read", "Read file", "读取文件"],
  ["write", "Write file", "写入文件"],
  ["edit", "Edit file", "编辑文件"],
  ["exec", "Run command", "运行命令"],
  ["web_search", "Web search", "网页搜索"],
  ["web_fetch", "Fetch page", "获取网页"],
  ["python_runner", "Run Python", "运行 Python"],
  ["screenshot", "Screenshot", "截图"],
] as const

const addTrigger = (page: Page) => page.getByTestId("composer-add")
const addMenu = (page: Page) => page.getByTestId("composer-add-menu")
const toolsTrigger = (page: Page) => page.getByTestId("composer-tools")
const toolsMenu = (page: Page) => page.getByTestId("composer-tools-menu")
const choice = (menu: Locator, name: string) => menu.getByRole("menuitemcheckbox", { name, exact: true })

async function openTools(page: Page) {
  await addTrigger(page).click()
  await toolsTrigger(page).press("ArrowRight")
  const menu = toolsMenu(page)
  await expect(menu).toBeVisible()
  return menu
}

const viewports = [[1440, 900], [1024, 600], [828, 714], [390, 550]]
type Rect = NonNullable<Awaited<ReturnType<Locator["boundingBox"]>>>

async function expectToolGeometry(page: Page, rootBox: Rect, rowBox: Rect) {
  const menu = toolsMenu(page)
  const { width, height } = page.viewportSize()!
  await expect.poll(() => menu.evaluate((el) => {
    const pane = el.getBoundingClientRect()
    const root = document.querySelector<HTMLElement>('[data-testid="composer-add-menu"]')!
    const rootRect = root.getBoundingClientRect()
    const toolbar = document.querySelector<HTMLElement>(".composer-toolbar")!
    const [header, list, footer] = Array.from(el.children, (child) => child.getBoundingClientRect())
    const overlaps = (first: DOMRect, second: DOMRect) => first.right > second.left && second.right > first.left &&
      first.bottom > second.top && second.bottom > first.top
    const controls = Array.from(toolbar.querySelectorAll("button:not(:disabled)"))
    const blockedControls = controls.filter((control) => {
      const rect = control.getBoundingClientRect()
      if (!rect.width || !rect.height) return false
      const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2)
      return overlaps(rect, pane) || !control.contains(hit)
    }).map((control) => control.getAttribute("aria-label") ?? control.textContent?.trim())
    return {
      overflow: Number(pane.left < 11.5 || pane.right > innerWidth - 11.5 || pane.top < 11.5 || pane.bottom > innerHeight - 11.5),
      overlap: Number(getComputedStyle(root).visibility === "visible" && overlaps(rootRect, pane))
        + Number(header.bottom > list.top || footer.top < list.bottom),
      switchOutside: Array.from(el.querySelectorAll('[role="menuitemcheckbox"]')).filter((toggle) => {
        const { left, right, height } = toggle.getBoundingClientRect()
        return left < list.left || right > list.left + el.children[1].clientWidth || height > 15
      }).length,
      stable: getComputedStyle(el.children[1]).scrollbarGutter,
      scrollbarWidth: getComputedStyle(el.children[1]).scrollbarWidth,
      scrollbarMatchesBorder: getComputedStyle(el.children[1]).scrollbarColor ===
        `${getComputedStyle(el.children[1]).borderTopColor} rgba(0, 0, 0, 0)`,
      blockedControls,
      toolbarOverlap: el.getAttribute("data-placement") === "drill-in" && overlaps(toolbar.getBoundingClientRect(), pane),
    }
  })).toEqual({
    overflow: 0,
    overlap: 0,
    switchOutside: 0,
    stable: "stable",
    scrollbarWidth: "thin",
    scrollbarMatchesBorder: true,
    blockedControls: [],
    toolbarOverlap: false,
  })

  const pane = (await menu.boundingBox())!
  const side = await menu.getAttribute("data-placement") === "side"
  const toolbar = (await page.locator(".composer-toolbar").boundingBox())!
  const maxHeight = height <= 560 ? 280 : 340
  expect(pane.width).toBeCloseTo(Math.min(248, width - 24), 0)
  expect(pane.x).toBeCloseTo(side ? rootBox.x + rootBox.width + 6 : Math.max(12, Math.min(rootBox.x, width - pane.width - 12)), 0)
  if (side) {
    expect(pane.height).toBeCloseTo(maxHeight, 0)
    const anchored = Math.max(12, Math.min(rowBox.y - 10, height - pane.height - 12))
    if (Math.abs(pane.y - anchored) > 0.5) expect(pane.y + pane.height).toBeCloseTo(toolbar.y - 6, 0)
    const rowCenter = rowBox.y + rowBox.height / 2
    expect(pane.y).toBeLessThan(rowCenter)
    expect(pane.y + pane.height).toBeGreaterThan(rowCenter)
  } else {
    expect(pane.height).toBeCloseTo(Math.min(maxHeight, toolbar.y - 6 - 12), 0)
    expect(pane.y + pane.height).toBeCloseTo(toolbar.y - 6, 0)
  }
  return side
}

async function expectAccessBadge(page: Page, name: string, hint: string) {
  const badge = page.locator(".composer-toolbar").getByText(name, { exact: true })
  const badgeBox = (await badge.boundingBox())!
  const pane = (await toolsMenu(page).boundingBox())!
  const overlap = Math.max(0, Math.min(badgeBox.x + badgeBox.width, pane.x + pane.width) - Math.max(badgeBox.x, pane.x)) *
    Math.max(0, Math.min(badgeBox.y + badgeBox.height, pane.y + pane.height) - Math.max(badgeBox.y, pane.y))
  expect(overlap).toBe(0)
  await badge.hover({ timeout: 5_000 })
  const tooltip = page.getByRole("tooltip").filter({ hasText: hint })
  await expect(tooltip).toBeVisible()
  await page.mouse.move(5, 5, { steps: 8 })
  await expect(tooltip).toBeHidden()
  await expect(toolsMenu(page)).toBeVisible()
}

for (const [width, height] of viewports) {
  test(`Chinese add menu and tooltip fit ${width}×${height}`, async ({ page, request }, info) => {
    const { settings } = await (await request.get("/api/settings")).json()
    try {
      await expect(await request.put("/api/settings", { data: { ui: { locale: "zh" } } })).toBeOK()
      await page.setViewportSize({ width, height })
      await page.goto("/")
      const add = addTrigger(page)
      await expect(add).toHaveAccessibleName("添加文件与工具")
      await expect(page.locator(".composer-toolbar").getByRole("button", { name: "添加文件", exact: true })).toHaveCount(0)
      await expect(page.locator(".composer-toolbar").getByRole("button", { name: "工具", exact: true })).toHaveCount(0)
      const tooltip = page.getByTestId("composer-add-tooltip")
      await add.hover()
      await expect(page.getByRole("tooltip")).toHaveText("可添加文件、工具")
      await expect(add).toHaveAccessibleDescription("可添加文件、工具")
      await expect(tooltip).toHaveCSS("background-color", "rgb(64, 64, 64)")
      await expect(tooltip).toHaveCSS("color", "rgb(255, 255, 255)")
      await expect(tooltip).toHaveCSS("border-radius", "8px")
      await expect(tooltip).toHaveCSS("padding", "8px 10px")
      await expect(tooltip).toHaveCSS("font-size", "12px")
      await expect(tooltip).toHaveCSS("font-weight", "600")
      await expect(tooltip).toHaveCSS("line-height", "16.8px")
      await expect(tooltip).toHaveCSS("white-space", "nowrap")
      await expect(tooltip).toHaveCSS("overflow", "visible")
      const geometry = await tooltip.evaluate((el) => {
        const text = Array.from(el.childNodes).find((child) => child.nodeType === Node.TEXT_NODE)!
        const range = document.createRange()
        range.selectNode(text)
        const words = range.getBoundingClientRect()
        const box = el.getBoundingClientRect()
        const arrow = el.querySelector("svg")!
        const arrowBox = arrow.getBoundingClientRect()
        const button = document.querySelector('[data-testid="composer-add"]')!.getBoundingClientRect()
        return {
          textClipped: Number(words.left < box.left || words.right > box.right || words.top < box.top || words.bottom > box.bottom),
          overflow: Number(box.left < 8 || box.right > innerWidth - 8 || box.top < 8 || arrowBox.bottom > innerHeight - 8),
          arrowWidth: arrowBox.width,
          arrowHeight: arrowBox.height,
          arrowColor: getComputedStyle(arrow).fill,
          arrowVisible: getComputedStyle(arrow.parentElement!).visibility === "visible",
          arrowOffset: Math.abs((arrowBox.left + arrowBox.right - button.left - button.right) / 2),
          gap: button.top - arrowBox.bottom,
        }
      })
      expect(geometry).toMatchObject({ textClipped: 0, overflow: 0, arrowWidth: 10, arrowHeight: 5, arrowVisible: true, arrowColor: "rgb(64, 64, 64)" })
      expect(geometry.arrowOffset).toBeLessThanOrEqual(1)
      expect(geometry.gap).toBeCloseTo(8, 0)
      await page.screenshot({ path: info.outputPath(`add-tooltip-zh-${width}x${height}.png`), animations: "disabled" })
      await tooltip.hover()
      await expect(tooltip).toBeVisible()
      await page.keyboard.press("Escape")
      await expect(tooltip).toBeHidden()
      await page.mouse.move(1, 1)
      await add.hover()
      await expect(tooltip).toBeVisible()
      await add.click()
      await expect(tooltip).toBeHidden()

      const root = addMenu(page)
      const menu = toolsMenu(page)
      await expect(root.getByRole("button", { name: "添加文件", exact: true })).toBeVisible()
      await expect(root.getByRole("button", { name: "工具", exact: true })).toHaveAttribute("aria-expanded", "false")
      const anchor = (await add.boundingBox())!
      const rootBox = (await root.boundingBox())!
      expect(rootBox.y + rootBox.height).toBeLessThanOrEqual(anchor.y)
      expect(rootBox.x).toBeGreaterThanOrEqual(12)
      expect(rootBox.x + rootBox.width).toBeLessThanOrEqual(width - 12)
      const rowBox = (await toolsTrigger(page).boundingBox())!
      await toolsTrigger(page).click()
      // At 1024×600 the welcome toolbar sits too high to raise the full side pane above its controls.
      await expect(menu).toHaveAttribute("data-placement", width === 390 || height === 600 ? "drill-in" : "side")
      await expect(menu.getByRole("menuitemcheckbox")).toHaveCount(8)
      for (const [name, , title] of builtin) await expect(choice(menu, `${title} (${name})`)).toBeAttached()
      const side = await expectToolGeometry(page, rootBox, rowBox)
      await expectAccessBadge(page, "完整权限", "代理可以读写这个会话工作区里的文件")
      await page.screenshot({ path: info.outputPath(`add-tools-zh-${width}x${height}.png`), animations: "disabled" })

      const filter = menu.getByRole("textbox", { name: "筛选工具" })
      const mcpStatus = menu.getByText("还没有配置 MCP 服务器")
      await expect(mcpStatus).toBeAttached()
      if (width === 390) {
        const list = menu.getByTestId("composer-tools-list")
        const { top, end } = await list.evaluate((el) => {
          el.scrollTop = el.scrollHeight
          return { top: el.scrollTop, end: el.scrollHeight - el.clientHeight }
        })
        expect(top).toBeGreaterThan(0)
        expect(Math.abs(top - end)).toBeLessThanOrEqual(1)
        await expect(choice(menu, "截图 (screenshot)")).toBeInViewport({ ratio: 1 })
        await expect(mcpStatus).toBeInViewport({ ratio: 1 })

        const settings = menu.getByRole("button", { name: "工具设置" })
        await expect(filter).toBeInViewport({ ratio: 1 })
        await filter.click()
        await expect(filter).toBeFocused()
        await expect(settings).toBeInViewport({ ratio: 1 })
        await settings.click({ trial: true })
      }
      await expect(menu.getByText(/下一次模型请求/)).toHaveCount(0)
      await filter.fill("Python")
      await expect(menu.getByRole("menuitemcheckbox")).toHaveCount(1)
      await expect(choice(menu, "运行 Python (python_runner)")).toBeVisible()
      if (width === 1440) await page.screenshot({ path: info.outputPath("tools-search-python-zh.png"), animations: "disabled" })
      await filter.fill("no-such-tool")
      await expect(menu.getByText("没有找到相关工具", { exact: true })).toBeVisible()
      if (width === 1440) await page.screenshot({ path: info.outputPath("tools-empty-search-zh.png"), animations: "disabled" })
      await menu.getByRole("button", { name: "清空搜索" }).click()
      await expect(filter).toBeFocused()
      await expect(menu.getByRole("menuitemcheckbox")).toHaveCount(8)
      if (side) await filter.press("Escape")
      else await menu.getByRole("button", { name: "返回添加菜单" }).click()
      await expect(root).toBeVisible()
      await expect(toolsTrigger(page)).toBeFocused()
      await page.keyboard.press("Escape")
      await expect(root).toBeHidden()
      await expect(add).toBeFocused()
    } finally {
      await expect(await request.put("/api/settings", { data: { ui: { locale: settings.ui.locale } } })).toBeOK()
      await page.evaluate(() => localStorage.removeItem("zwai.locale"))
    }
  })
}

for (const [width, height] of viewports) {
  test(`saved conversation keeps its composer controls reachable at ${width}×${height}`, async ({ page }, info) => {
    await page.setViewportSize({ width, height })
    await freshConversation(page)
    const input = page.getByTestId("composer-input")
    await input.fill("Check the saved conversation toolbar")
    await input.press("Enter")
    await expect(page.getByTestId("transcript")).toBeVisible()
    await waitForIdle(page)
    if (width === 390) {
      // Selecting the saved conversation leaves the narrow sidebar over the composer.
      const sidebar = page.locator("[data-sidebar-toggle]")
      if (await sidebar.getAttribute("aria-expanded") === "true") await sidebar.click()
      await expect(sidebar).toHaveAttribute("aria-expanded", "false")
    }
    const toolbar = (await page.locator(".composer-toolbar").boundingBox())!
    expect(toolbar.y + toolbar.height).toBeGreaterThan(height - 35)
    await addTrigger(page).click({ timeout: 5_000 })
    const rootBox = (await addMenu(page).boundingBox())!
    const rowBox = (await toolsTrigger(page).boundingBox())!
    await toolsTrigger(page).press("ArrowRight")
    await expect(toolsMenu(page)).toHaveAttribute("data-placement", width === 390 ? "drill-in" : "side")
    await expect(toolsMenu(page).getByRole("menuitemcheckbox")).toHaveCount(8)
    await expectToolGeometry(page, rootBox, rowBox)
    await expectAccessBadge(page, "Full access", "Agents can read and write files")
    await page.screenshot({ path: info.outputPath(`add-tools-thread-${width}x${height}.png`), animations: "disabled" })
    await addTrigger(page).click()
    await expect(toolsMenu(page)).toBeHidden()
    await expect(addTrigger(page)).toHaveAttribute("aria-expanded", "false")
  })
}

test("desktop mouse and keyboard navigate the nested tools pane and resize into drill-in", async ({ page }) => {
  await page.goto("/")
  const add = addTrigger(page)
  const tool = toolsTrigger(page)
  const root = addMenu(page)
  const menu = toolsMenu(page)
  await add.hover()
  await expect(page.getByRole("tooltip")).toHaveText("Add files and tools")
  await page.mouse.move(1, 1)
  await expect(page.getByTestId("composer-add-tooltip")).toBeHidden()
  await add.click()
  await tool.hover()
  await expect(menu).toHaveAttribute("data-placement", "side")
  const row = (await tool.boundingBox())!
  const panel = (await menu.boundingBox())!
  const rowCenter = row.y + row.height / 2
  expect(rowCenter).toBeGreaterThan(panel.y)
  expect(rowCenter).toBeLessThan(panel.y + panel.height)
  await page.mouse.move(row.x + row.width - 4, rowCenter)
  await page.mouse.move(panel.x + 8, rowCenter, { steps: 10 })
  await expect(menu).toBeVisible()
  const body = { x: page.viewportSize()!.width - 20, y: 100 }
  await page.mouse.move(body.x, body.y)
  await expect(menu).toBeHidden()
  await tool.hover()
  await expect(menu).toBeVisible()
  await page.mouse.move(body.x, body.y)
  await expect(menu).toBeHidden()
  await tool.hover()
  await expect(menu).toBeVisible()
  await tool.click()
  await page.mouse.move(body.x, body.y)
  // An explicit expansion stays open through the full mouse-exit grace interval.
  await page.waitForTimeout(240)
  await expect(menu).toBeVisible()
  const attach = root.getByRole("button", { name: "Add files", exact: true })
  await tool.click()
  await expect(menu).toBeHidden()

  await attach.hover()
  await tool.hover()
  await expect(menu).toBeVisible()
  await attach.hover()
  await expect(menu).toBeHidden()
  for (const key of ["Enter", "Space", "ArrowRight"]) {
    await tool.press(key)
    const search = menu.getByRole("textbox", { name: "Filter tools" })
    await expect(search).toBeFocused()
    await search.fill("python")
    await search.press("ArrowLeft")
    await expect(search).toBeFocused()
    await expect(menu).toBeVisible()
    const python = choice(menu, "Run Python (python_runner)")
    await expect(python).toBeVisible()
    await search.press("ArrowDown")
    await expect(python).toBeFocused()
    await page.keyboard.press("ArrowLeft")
    await expect(tool).toBeFocused()
    await expect(menu).toBeHidden()
  }

  await tool.press("ArrowRight")
  const search = menu.getByRole("textbox", { name: "Filter tools" })
  const read = choice(menu, "Read file (read)")
  await expect(read).toBeVisible()
  await search.press("ArrowDown")
  await expect(read).toBeFocused()
  await page.keyboard.press("Home")
  await expect(menu.getByRole("menuitem", { name: "Details for Read file" })).toBeFocused()
  await expect(page.getByRole("tooltip")).toContainText("Read a text file")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("tooltip")).toBeHidden()
  await expect(menu).toBeVisible()
  await expect(menu.getByRole("menuitem", { name: "Details for Read file" })).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(menu).toBeHidden({ timeout: 2_000 })
  await expect(tool).toBeFocused()

  await tool.press("ArrowRight")
  await page.setViewportSize({ width: 390, height: 550 })
  await expect(menu).toHaveAttribute("data-placement", "drill-in")
  await expect(root).toBeHidden()
  await page.keyboard.press("Escape")
  await expect(root).toBeVisible()
  await tool.hover()
  // Allow a complete hover-open interval before proving that hover did not drill in.
  await page.waitForTimeout(200)
  await expect(menu).toBeHidden()
  await tool.click()
  await expect(menu).toBeVisible()
  await expect(menu.getByRole("textbox")).toBeFocused()
  await menu.getByRole("button", { name: "Back to add menu" }).click()
  await expect(tool).toBeFocused()
})

test("Add files opens the existing chooser and retains the selected draft file after reload", async ({ page }) => {
  await freshConversation(page)
  await addTrigger(page).click()
  const [chooser] = await Promise.all([
    page.waitForEvent("filechooser"),
    addMenu(page).getByRole("button", { name: "Add files", exact: true }).click(),
  ])
  expect(chooser.isMultiple()).toBe(true)
  expect(await chooser.element().getAttribute("data-testid")).toBe("file-input")
  await expect(addMenu(page)).toBeHidden()
  await chooser.setFiles({ name: "composer-add.txt", mimeType: "text/plain", buffer: Buffer.from("composer attachment bytes") })
  await expect(page.getByTestId("composer-attachments")).toContainText("composer-add.txt")
  await waitForDraftSaved(page)
  await reloadOpenConversation(page)
  await expect(page.getByTestId("composer-attachments")).toContainText("composer-add.txt")
})

test("all eight switches synchronize both ways with full tool settings, including a held write", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  let captured = false
  try {
    await freshConversation(page)
    await page.getByTestId("composer-input").fill("keep this draft")
    const menu = await openTools(page)
    await expect(menu.getByRole("menuitemcheckbox")).toHaveCount(8)
    await page.route("**/api/settings", async (route) => {
      if (route.request().method() === "PUT" && !captured && route.request().postDataJSON().tools) {
        captured = true
        await held
      }
      await route.continue()
    })

    const previous = new Map<string, boolean>()
    for (const [name, title] of builtin) {
      const row = choice(menu, `${title} (${name})`)
      const wasOn = (await row.getAttribute("aria-checked")) === "true"
      previous.set(name, wasOn)
      await row.click()
      await expect(row).toHaveAttribute("aria-checked", String(!wasOn))
    }
    await expect.poll(() => captured).toBe(true)
    await menu.getByRole("button", { name: "Tool settings", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Settings" })
    await expect(dialog).toBeHidden()
    await expect(menu).toBeVisible()

    release()
    await expect(dialog.getByRole("heading", { name: "Tools", exact: true })).toBeVisible()
    await expect(dialog.getByRole("tab", { name: "Built-in", exact: true })).toHaveAttribute("aria-selected", "true")
    await expect(dialog.getByRole("tab", { name: "MCP", exact: true })).toBeVisible()
    for (const section of ["Web tool execution", "Files", "Shell", "Web", "Proxy", "Task panel plugins", "Limits"]) {
      await expect(dialog.getByText(section, { exact: true })).toBeVisible()
    }
    await page.screenshot({ path: info.outputPath("tools-settings-en.png"), animations: "disabled" })
    const limits = dialog.getByText("Limits", { exact: true })
    await limits.scrollIntoViewIfNeeded()
    await expect(limits).toBeInViewport()
    await page.screenshot({ path: info.outputPath("tools-settings-options-en.png"), animations: "disabled" })
    for (const [name, title] of builtin) {
      const control = dialog.getByRole("switch", { name: new RegExp(`^${title}`) })
      await expect(control).toHaveAttribute("aria-checked", String(!previous.get(name)))
      await control.click()
      await expect(control).toHaveAttribute("aria-checked", String(previous.get(name)))
    }
    const mcp = dialog.getByRole("tab", { name: "MCP", exact: true })
    await mcp.click()
    await expect(mcp).toHaveAttribute("aria-selected", "true")
    await expect(dialog.getByRole("button", { name: "Add server", exact: true })).toBeVisible()
    await page.screenshot({ path: info.outputPath("tools-settings-mcp-en.png"), animations: "disabled" })
    await dialog.getByRole("button", { name: "Back to app", exact: true }).click()
    await expect(dialog).toBeHidden()
    await expectEditorText(page.getByTestId("composer-input"), "keep this draft")

    // Verify the reverse direction after a reload and direct server read.
    const restored = await (await request.get("/api/settings")).json()
    expect(restored.settings.tools).toEqual(settings.tools)
    await reloadOpenConversation(page)
    await openTools(page)
    for (const [name, title] of builtin) {
      await expect(choice(menu, `${title} (${name})`)).toHaveAttribute("aria-checked", String(previous.get(name)))
    }
  } finally {
    release()
    await expect(await request.put("/api/settings", { data: { tools: settings.tools } })).toBeOK()
  }
})

test("MCP groups preserve remote switches, loading, errors and empty responses", async ({ page, request }) => {
  const servers = [
    { id: "composer-desk", name: "Composer desk", enabled: true },
    { id: "composer-broken", name: "Broken desk", enabled: true },
    { id: "composer-empty", name: "Empty desk", enabled: true },
    { id: "composer-hidden", name: "Hidden desk", enabled: false },
  ]
  let release!: () => void
  const held = new Promise<void>((resolve) => { release = resolve })
  try {
    for (const { id, ...server } of servers) {
      await expect(await request.put(`/api/mcp/${id}`, {
        data: { ...server, transport: "stdio", command: "true", args: [], timeout_seconds: 1 },
      })).toBeOK()
    }
    await page.route("**/api/mcp/composer-desk/inspect", async (route) => {
      await held
      await route.fulfill({ json: { tools: [{ name: "lookup", description: "Look up a record" }] } })
    })
    await page.route("**/api/mcp/composer-empty/inspect", (route) => route.fulfill({ json: { tools: [] } }))
    await freshConversation(page)
    const menu = await openTools(page)
    const desk = menu.getByRole("button", { name: "Composer desk" })
    await expect(desk).toHaveAttribute("aria-expanded", "false")
    await expect(menu.getByRole("group", { name: "Hidden desk" })).toHaveCount(0)
    await expect(menu.getByText("Servers switched off in Settings are not listed.")).toBeAttached()
    await desk.click()
    await expect(menu.getByRole("group", { name: "Composer desk" }).getByText("Loading tools…")).toBeVisible()
    release()
    const lookup = choice(menu, "Composer desk (lookup)")
    await expect(lookup).toHaveAttribute("aria-checked", "true")
    await menu.getByRole("button", { name: "Empty desk" }).click()
    await expect(menu.getByText("This server has no tools.")).toBeAttached()
    await expect(menu.getByRole("group", { name: "Broken desk" }).getByRole("alert")).toHaveText("Could not list tools")
    const filter = menu.getByRole("textbox", { name: "Filter tools" })
    await filter.fill("lookup")
    await expect(lookup).toBeVisible()
    await expect(menu.getByRole("menuitemcheckbox")).toHaveCount(1)
    await lookup.click()
    await expect(lookup).toHaveAttribute("aria-checked", "false")
    await expect.poll(async () => {
      const { servers } = await (await request.get("/api/mcp")).json()
      const server = servers.find((item: { id: string }) => item.id === "composer-desk")
      return { enabled: server.enabled, disabled: server.disabled_tools }
    }).toEqual({ enabled: true, disabled: ["lookup"] })
    await reloadOpenConversation(page)
    await openTools(page)
    await filter.fill("lookup")
    await expect(lookup).toHaveAttribute("aria-checked", "false")
  } finally {
    release()
    for (const { id } of servers) await request.delete(`/api/mcp/${id}`)
  }
})

test("FOFA switches keep a white thumb in the tools menu and settings", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await expect(await request.put("/api/settings", { data: { ui: { palette: "fofa" } } })).toBeOK()
    await followSystemTheme(page)
    await page.emulateMedia({ colorScheme: "dark" })
    await freshConversation(page)
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
    await expectTheme(page, "dark")
    const menu = await openTools(page)
    const read = choice(menu, "Read file (read)")
    const thumb = read.locator("span")
    await expect(read).toHaveAttribute("aria-checked", "true")
    await expect(thumb).toHaveCSS("background-color", "rgb(255, 255, 255)")
    await read.click()
    await expect(read).toHaveAttribute("aria-checked", "false")
    await expect(read).toHaveCSS("background-color", "rgb(126, 142, 158)")
    await expect(thumb).toHaveCSS("background-color", "rgb(255, 255, 255)")
    await page.screenshot({ path: info.outputPath("fofa-switches-dark.png"), animations: "disabled" })

    await page.emulateMedia({ colorScheme: "light" })
    await expectTheme(page, "light")
    await expect(thumb).toHaveCSS("background-color", "rgb(255, 255, 255)")
    await page.screenshot({ path: info.outputPath("fofa-switches-light.png"), animations: "disabled" })
    await menu.getByRole("button", { name: "Tool settings", exact: true }).click()
    const settingsSwitch = page.getByRole("dialog", { name: "Settings" }).getByRole("switch", { name: /^Read file/ })
    await expect(settingsSwitch).toHaveAttribute("data-state", "unchecked")
    await expect(settingsSwitch).toHaveCSS("background-color", "rgb(126, 142, 158)")
    await expect(settingsSwitch.locator("span")).toHaveCSS("background-color", "rgb(255, 255, 255)")
  } finally {
    await expect(await request.put("/api/settings", {
      data: { ui: { palette: settings.ui.palette }, tools: settings.tools },
    })).toBeOK()
  }
})
