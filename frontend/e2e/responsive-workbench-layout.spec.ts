import { expect, test, type Locator, type Page } from "@playwright/test"
import { freshConversation } from "./session"

async function dragPanelToWidth(page: Page, panel: Locator, targetWidth: number) {
  const handle = panel.getByRole("separator", { name: "Resize the side panel" })
  const box = await handle.boundingBox()
  const panelBox = await panel.boundingBox()
  if (!box || !panelBox) throw new Error("Panel resize handle unavailable")
  const deltaX = panelBox.width - targetWidth
  const startX = box.x + box.width / 2
  const startY = box.y + box.height / 2
  await page.mouse.move(startX, startY)
  await page.mouse.down()
  await page.mouse.move(startX + deltaX, startY, { steps: 10 })
  await page.mouse.up()
}

test("keeps composer single-row at normal widths and keeps Send inside narrow panes", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  const longModel = "glm-5.3-flash-preview-ultra-long-catalog-identifier-2026"
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [{ ...provider, model: longModel, catalog: [longModel, "beta"] }],
      },
    },
  })
  try {
    await page.setViewportSize({ width: 1280, height: 820 })
    await freshConversation(page)
    const toolbar = page.locator(".composer-toolbar")

    // Normal and medium widths: stays on a single horizontal row while truncating the model name.
    for (const width of [1280, 1000]) {
      await page.setViewportSize({ width, height: 820 })
      const metrics = await toolbar.evaluate((el) => {
        const box = el.getBoundingClientRect()
        const attach = el.querySelector('button[aria-label="Attach files"]')?.getBoundingClientRect()
        const model = el.querySelector('.wb-composer-actions button[aria-label="Model"]')?.getBoundingClientRect()
        const send = el.querySelector('.wb-composer-actions button[aria-label="Send"]')?.getBoundingClientRect()
        if (!attach || !model || !send) throw new Error("Missing composer controls")
        return { box, attach, model, send }
      })
      expect(Math.abs(metrics.model.top - metrics.attach.top), `Model row at ${width}px`).toBeLessThanOrEqual(4)
      expect(Math.abs(metrics.send.top - metrics.attach.top), `Send row at ${width}px`).toBeLessThanOrEqual(4)
      expect(metrics.model.right, `Model right at ${width}px`).toBeLessThanOrEqual(metrics.box.right + 1)
      expect(metrics.send.right, `Send right at ${width}px`).toBeLessThanOrEqual(metrics.box.right + 1)
    }

    // Extreme narrow viewport: fallback wrap keeps Send and Model completely inside the toolbar.
    await page.setViewportSize({ width: 400, height: 820 })
    await expect(page.locator("[data-sidebar-toggle]")).toHaveAttribute("aria-expanded", "false")
    await page.locator("[data-workspace-sidebar]").evaluate(async sidebar => {
      await Promise.allSettled(sidebar.getAnimations().map(animation => animation.finished))
    })
    const narrow = await toolbar.evaluate((el) => {
      const box = el.getBoundingClientRect()
      const model = el.querySelector('.wb-composer-actions button[aria-label="Model"]')?.getBoundingClientRect()
      const send = el.querySelector('.wb-composer-actions button[aria-label="Send"]')?.getBoundingClientRect()
      if (!model || !send) throw new Error("Missing composer controls at 400px")
      return { box, model, send }
    })
    expect(narrow.model.left).toBeGreaterThanOrEqual(narrow.box.left - 1)
    expect(narrow.model.right).toBeLessThanOrEqual(narrow.box.right + 1)
    expect(narrow.send.left).toBeGreaterThanOrEqual(narrow.box.left - 1)
    expect(narrow.send.right, JSON.stringify(narrow)).toBeLessThanOrEqual(narrow.box.right + 1)

    await page.setViewportSize({ width: 1280, height: 820 })
    const overlaps = await toolbar.evaluate((bar) => {
      const box = bar.closest<HTMLElement>("[data-composer-box]")!
      const actions = bar.querySelector<HTMLElement>(".wb-composer-actions")!
      const controls = Array.from(bar.children).filter(child => child !== actions && child.clientWidth)
      const failures: number[] = []
      const original = box.style.width
      try {
        for (let width = 320; width <= 600; width += 8) {
          box.style.width = `${width}px`
          const bounds = bar.getBoundingClientRect()
          const buttons = Array.from(actions.querySelectorAll("button")).filter(button => button.clientWidth)
          const rects = [...controls, ...buttons].map(control => control.getBoundingClientRect())
          if (rects.some((rect, index) => rect.left < bounds.left - 1 || rect.right > bounds.right + 1 ||
            rects.slice(index + 1).some(other => rect.left < other.right && rect.right > other.left &&
              rect.top < other.bottom && rect.bottom > other.top))) failures.push(width)
        }
      } finally {
        box.style.width = original
      }
      return failures
    })
    expect(overlaps).toEqual([])
  } finally {
    await request.put("/api/settings", { data: { models: settings.models } })
  }
})

test("moves overflowing inspector tabs into the More menu, restores focus, and recovers on widen", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 820 })
  await freshConversation(page)

  const panel = page.getByTestId("side-panel")
  if (!(await panel.isVisible())) {
    await page.locator("[data-panel-toggle]").click()
  }
  await expect(panel).toBeVisible()

  // Shrink side panel to minimum width (280px) so trailing tabs overflow.
  await dragPanelToWidth(page, panel, 280)
  const moreBtn = panel.getByTestId("panel-more-tabs")
  await expect(moreBtn).toBeVisible()

  // Verify no horizontal overflow and every visible tab fits inside the tablist.
  const fit = await panel.locator('[role="tablist"]').evaluate((list) => {
    const listRect = list.getBoundingClientRect()
    const tabs = Array.from(list.querySelectorAll('[role="tab"]')).map((el) => el.getBoundingClientRect())
    return {
      scrollWidth: list.scrollWidth,
      clientWidth: list.clientWidth,
      allInside: tabs.every((r) => r.left >= listRect.left - 1 && r.right <= listRect.right + 1),
    }
  })
  expect(fit.scrollWidth).toBeLessThanOrEqual(fit.clientWidth + 1)
  expect(fit.allInside).toBe(true)

  // Open the More menu and select the first hidden tab.
  await moreBtn.click()
  const firstMenuItem = page.getByRole("menuitem").first()
  const hiddenTabLabel = ((await firstMenuItem.textContent()) ?? "").trim()
  expect(hiddenTabLabel.length).toBeGreaterThan(0)
  await firstMenuItem.click()

  // Selected tab becomes visible, active, and receives focus.
  const activated = panel.getByRole("tab", { name: hiddenTabLabel })
  await expect(activated).toBeVisible()
  await expect(activated).toHaveAttribute("aria-selected", "true")
  await expect(activated).toBeFocused()

  // Widening the panel restores all tabs and removes the More button.
  await dragPanelToWidth(page, panel, 480)
  await expect(moreBtn).toHaveCount(0)
})
