import { expect, test } from "@playwright/test"

test("memory has one primary control and preserves advanced choices across reloads in Chinese", async ({ page, request }, info) => {
  const read = async () => {
    const response = await request.get("/api/settings")
    expect(response.ok()).toBe(true)
    return (await response.json()).settings
  }
  const original = await read()
  const memory = {
    ...original.memory, enabled: true, auto_review: false, relevant_context: false,
    auto_dream: true, entry_max: 310, skill_stale_days: 45,
  }
  const dialog = page.getByRole("dialog")
  const master = dialog.getByRole("switch", { name: "启用记忆" })
  const advanced = dialog.getByRole("button", { name: "高级设置", exact: true })
  const search = dialog.getByLabel("搜索设置", { exact: true })
  const open = async () => {
    await page.getByRole("button", { name: "设置", exact: true }).click()
    await dialog.getByRole("tab", { name: "记忆", exact: true }).click()
    await expect(dialog.getByRole("switch")).toHaveCount(1)
    await expect(dialog.getByRole("spinbutton")).toHaveCount(0)
  }
  const close = async () => {
    await dialog.getByRole("button", { name: "返回应用" }).click()
    await expect(dialog).toBeHidden()
  }
  try {
    expect((await request.put("/api/settings", { data: { memory, ui: { locale: "zh" } } })).ok()).toBe(true)
    await page.goto("/")
    await open()
    await expect(master).toBeChecked()
    await expect(advanced).toHaveAttribute("aria-expanded", "false")
    await page.screenshot({ path: info.outputPath("memory-zh.png"), animations: "disabled" })

    await advanced.press("Enter")
    await expect(advanced).toHaveAttribute("aria-expanded", "true")
    await expect(dialog.getByRole("switch", { name: "会话结束时复盘" })).not.toBeChecked()
    await expect(dialog.getByRole("switch", { name: "按任务召回项目知识（实验）" })).not.toBeChecked()
    await expect(dialog.getByLabel("单条笔记上限（字符）")).toHaveValue("310")
    await advanced.press("Space")
    await expect(dialog.getByRole("switch")).toHaveCount(1)
    await master.click()
    await expect(advanced).toHaveCount(0)
    await close()
    await expect.poll(async () => (await read()).memory).toEqual({ ...memory, enabled: false })

    await page.reload()
    await open()
    await expect(master).not.toBeChecked()
    await expect(advanced).toHaveCount(0)
    await page.screenshot({ path: info.outputPath("memory-off-zh.png"), animations: "disabled" })
    await master.click()
    await expect(advanced).toHaveAttribute("aria-expanded", "false")
    await close()
    await expect.poll(async () => (await read()).memory).toEqual(memory)

    await page.reload()
    await page.getByRole("button", { name: "设置", exact: true }).click()
    await search.fill("召回")
    await expect(advanced).toHaveAttribute("aria-expanded", "true")
    await expect(dialog.getByRole("switch", { name: "按任务召回项目知识（实验）" })).not.toBeChecked()
    await expect(dialog.getByRole("switch", { name: "会话结束时复盘" })).toHaveCount(0)
    await search.fill("复盘推理级别")
    await expect(dialog.getByRole("switch", { name: "会话结束时复盘" })).not.toBeChecked()
    await search.fill("单条笔记上限")
    await expect(dialog.getByLabel("单条笔记上限（字符）")).toHaveValue("310")
    await search.clear()
    await expect(advanced).toHaveAttribute("aria-expanded", "false")
    await expect(dialog.getByRole("switch")).toHaveCount(1)
    await close()
    expect((await read()).memory).toEqual(memory)
  } finally {
    const restored = await request.put("/api/settings", {
      data: { memory: original.memory, ui: { locale: original.ui.locale } },
    })
    if (page.url().startsWith("http")) await page.evaluate(() => localStorage.removeItem("zwai.locale"))
    expect(restored.ok()).toBe(true)
    const final = await read()
    expect(final.memory).toEqual(original.memory)
    expect(final.ui.locale).toBe(original.ui.locale)
  }
})
