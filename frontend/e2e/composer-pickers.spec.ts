import { expect, test } from "@playwright/test"
import { expectEditorText, composer, freshConversation, reloadOpenConversation, waitForDraftSaved, waitForIdle } from "./session"

test("switches the thinking level and keeps it after a reload", async ({ page }) => {
  await freshConversation(page)
  const level = page.getByLabel("Thinking level")
  // a fresh conversation starts on the model's own default
  await expect(level).toContainText("Default")

  await level.click()
  await page.getByRole("menuitemradio", { name: "High thinking" }).click()
  await expect(level).toContainText("High")

  // the choice is stored on the conversation; reload goes home, then the row brings it back
  await reloadOpenConversation(page)
  await expect(page.getByLabel("Thinking level")).toContainText("High")

  await level.click()
  await page.getByRole("menuitemradio", { name: "Thinking off (unverified)", exact: true }).click()
  await expect(level).toHaveText("Thinking off (unverified)")
  await reloadOpenConversation(page)
  await expect(level).toHaveText("Thinking off (unverified)")
  await level.click()
  await page.getByRole("menuitemradio", { name: "Default thinking", exact: true }).click()
  await expect(level).toHaveText("Default thinking")
})

test("sets Thinking off before the first message from the home composer", async ({ page }) => {
  await page.goto("/")
  await expect(page.locator("#welcome-title")).toBeVisible()
  const level = page.getByLabel("Thinking level")
  await level.click()
  await page.getByRole("menuitemradio", { name: "Thinking off (unverified)", exact: true }).click()
  await expect(level).toHaveText("Thinking off (unverified)")
  await waitForDraftSaved(page)
  await expect(page.locator('[data-testid="thread-row"][aria-current="true"]')).toHaveCount(0)
  await page.reload()
  await expect(level).toHaveText("Thinking off (unverified)")
  await composer(page).fill("Use the selected thinking level")
  await composer(page).press("Enter")
  await expect(page.getByTestId("transcript")).toBeVisible()
  await waitForIdle(page)
  await reloadOpenConversation(page)
  await expect(level).toHaveText("Thinking off (unverified)")
})

test("switches the model in the composer and keeps it after a reload", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  const initialModel = "model-with-a-long-catalog-name-".repeat(8)
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [
          { ...provider, model: initialModel, catalog: [initialModel, "beta"] },
        ],
      },
    },
  })
  try {
    await freshConversation(page)
    const toolbar = page.locator(".composer-toolbar")
    const actions = toolbar.locator(".wb-composer-actions")
    const picker = actions.getByRole("button", { name: "Model", exact: true })
    await expect(picker).toHaveText(initialModel)
    // A long catalog name must leave both the model trigger and Send inside
    // the composer, even when the left-hand controls have to wrap.
    const sidebar = page.locator("[data-sidebar-toggle]")
    for (const width of [1440, 1000]) {
      await page.setViewportSize({ width, height: 900 })
      await expect(sidebar).toHaveAttribute("aria-expanded", width === 1440 ? "true" : "false")
      // The sidebar can move the composer between browser calls. Measure the
      // toolbar and controls during the same layout calculation.
      const { left, right, attachTop, controls } = await toolbar.evaluate((element) => {
        const { left, right } = element.getBoundingClientRect()
        const attach = element.querySelector(`[data-testid="composer-add"]`)
        if (!attach) throw new Error("Composer control missing: Add files and tools")
        const attachTop = attach.getBoundingClientRect().top
        const controls = ["Model", "Send"].map((label) => {
          const button = element.querySelector(`.wb-composer-actions button[aria-label="${label}"]`)
          if (!button) throw new Error(`Composer control missing: ${label}`)
          const { left, right, top } = button.getBoundingClientRect()
          return { label, left, right, top }
        })
        return { left, right, attachTop, controls }
      })
      for (const control of controls) {
        expect(control.left, `${control.label} left edge at ${width}px`).toBeGreaterThanOrEqual(left)
        expect(control.right, `${control.label} right edge at ${width}px`).toBeLessThanOrEqual(right)
        expect(Math.abs(control.top - attachTop), `${control.label} stays on single row at ${width}px`).toBeLessThanOrEqual(4)
      }
    }
    await picker.click()
    await expect(page.getByLabel("Search models")).toBeVisible()
    await expect(page.getByRole("button", { name: "Refresh models" })).toBeVisible()
    await expect(page.getByRole("button", { name: "Edit providers" })).toBeVisible()
    await page.getByLabel("Search models").fill("beta")
    await page.getByRole("option", { name: /beta/ }).click()
    await expect(picker).toContainText("beta")
    await picker.click()
    await page.getByRole("button", { name: "Edit providers" }).click()
    const dialog = page.getByRole("dialog")
    await expect(dialog.getByRole("heading", { name: "Models", exact: true })).toBeVisible()
    const heading = (provider.label || provider.id).trim()
    await expect(
      dialog.getByRole("button", { name: `${heading} details` }),
    ).toBeVisible()
    await expect(dialog.getByRole("button", { name: "Add a provider" })).toBeVisible()
    await expect(dialog.getByRole("textbox", { name: "Provider" })).toHaveCount(0)
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await reloadOpenConversation(page)
    await expect(page.getByLabel("Model")).toContainText("beta")
  } finally {
    await request.put("/api/settings", {
      data: { models: settings.models },
    })
  }
})


test("switches directly between all composer pickers without flashing the frame or losing the draft", async ({page}) => {
  await page.goto("/")
  const sidebar = page.getByTestId("conversation-list")
  const newChat = sidebar.getByRole("button", {name: "New conversation", exact: true})
  await expect(sidebar.locator(".wb-new-row").getByRole("button")).toHaveAccessibleName("New conversation")
  await newChat.click()
  const input = composer(page)
  await input.fill("Keep this draft")
  await page.locator("#welcome-title").click()
  const frame = page.locator("[data-composer-box]")
  const surface = () => frame.evaluate(el => {
    const css = getComputedStyle(el)
    const rect = el.getBoundingClientRect()
    return [rect.x, rect.y, rect.width, rect.height, css.borderColor, css.outlineStyle, css.boxShadow]
  })
  // The frame may show focus, but it must not move. Menus mount outside it,
  // so a lost focus-within would flash the resting border between menus.
  const settled = async () => {
    await frame.evaluate(el => Promise.all(el.getAnimations().map(a => a.finished)))
    return surface()
  }
  const resting = await settled()
  await input.click()
  const idle = await settled()
  expect(idle.slice(0, 4)).toEqual(resting.slice(0, 4))
  const pickers = {
    model: page.getByRole("button", {name: "Model", exact: true}),
    tools: page.getByTestId("composer-add"),
    thinking: page.getByLabel("Thinking level"),
  }
  // Every directed pair, including the handoff from a menu to model search.
  for (const name of ["model", "tools", "thinking", "model", "thinking", "tools", "model"] as const) {
    await pickers[name].click()
    const panel = page.locator(`[data-composer-popup="${name}"]`)
    await expect(panel).toBeVisible()
    await expect(page.locator("[data-composer-popup]")).toHaveCount(1)
    if (name === "model") await expect(panel.getByRole("combobox")).toBeFocused()
    if (name === "tools") {
      await expect(page.getByTestId("composer-add-menu")).toBeVisible()
      await page.getByTestId("composer-tools").press("ArrowRight")
      await expect(panel.getByRole("textbox")).toBeFocused()
      await expect(panel.getByRole("group", { name: "Built-in" })).toBeVisible()
    }
    // Loaded tool rows resize the menu before Radix updates its position.
    await expect(async () => {
      const menu = (await panel.boundingBox())!
      const draft = (await input.boundingBox())!
      const button = (await pickers[name].boundingBox())!
      const menuBottom = menu.y + menu.height
      expect(menuBottom).toBeGreaterThan(draft.y + draft.height / 2)
      expect(menuBottom).toBeLessThanOrEqual(button.y)
      expect(menu.x).toBeLessThan(draft.x + draft.width)
      expect(menu.x + menu.width).toBeGreaterThan(draft.x)
    }).toPass({ timeout: 4000 })
    expect(await settled()).toEqual(idle)
    await expectEditorText(input, "Keep this draft")
  }
  await page.keyboard.press("Escape")
  await expect(pickers.model).toBeFocused()
  await pickers.thinking.click()
  await input.click({position: {x: 8, y: 8}})
  await expect(page.locator("[data-composer-popup]")).toHaveCount(0)
  await expect(input).toBeFocused()
  await pickers.tools.click()
  await pickers.tools.click()
  await expect(page.locator("[data-composer-popup]")).toHaveCount(0)
  await input.fill("")
  await waitForDraftSaved(page)
})

test("home has one input surface and the folded title bar shares its background", async ({ page }) => {
  await page.goto("/")
  const input = composer(page)
  await input.click()
  const frame = page.locator("[data-composer-box]")
  const toolbar = frame.locator(".composer-toolbar")
  expect(await toolbar.evaluate(el => getComputedStyle(el).borderTopWidth)).toBe("0px")
  const dock = await page.getByTestId("composer-dock").boundingBox()
  const box = await frame.boundingBox()
  expect(dock!.x).toBeCloseTo(box!.x, 0)
  expect(dock!.width).toBeCloseTo(box!.width, 0)
  const sidebar = page.getByTestId("conversation-list")
  expect(await sidebar.evaluate(el => getComputedStyle(el).borderRightWidth)).toBe("0px")
  const handle = sidebar.getByRole("separator")
  await handle.hover()
  expect(await handle.evaluate(el => getComputedStyle(el, "::after").width)).toBe("1px")
  expect((await handle.boundingBox())!.width).toBeGreaterThanOrEqual(8)
  const brand = sidebar.locator(".wb-brand")
  const newChat = sidebar.getByRole("button", { name: "New conversation", exact: true })
  await expect(brand).toBeVisible()
  const rect = await brand.boundingBox()
  expect(rect!.y + rect!.height).toBeLessThanOrEqual((await newChat.boundingBox())!.y)
  await page.getByRole("button", { name: "Hide conversations" }).click()
  const leading = page.getByTestId("titlebar-leading")
  await expect(leading).toHaveAttribute("data-expanded", "false")
  const colors = await leading.evaluate(el => [el, el.closest("header")!].map(n => getComputedStyle(n).backgroundColor))
  expect(colors[0]).toBe(colors[1])
  await expect(brand.locator("img:visible")).toBeVisible()
  const icon = (await brand.boundingBox())!
  expect(icon.y + icon.height).toBeLessThanOrEqual((await newChat.boundingBox())!.y)
})
