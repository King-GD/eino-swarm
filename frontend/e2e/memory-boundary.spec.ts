import { expect, test } from "@playwright/test"
import fs from "node:fs/promises"
import path from "node:path"

// Each test starts with a fresh, empty browser profile.
test.afterEach(async ({ page }) => {
  if (page.url().startsWith("http")) await page.evaluate(() => localStorage.removeItem("zwai.locale"))
})

test("a rejected notes draft remains editable and saves after correction", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const name = `Note editing ${Date.now()}`
  const response = await request.post("/api/projects", { data: { name } })
  expect(response.ok()).toBe(true)
  const { project } = await response.json()
  const memoryPath = `/api/projects/${project.id}/memory`
  const savedText = "Retain author attribution."
  const invalidDraft = `${savedText}\n\n——`
  try {
    const configured = await request.put("/api/settings", { data: { ui: { ...settings.ui, locale: "en" } } })
    expect(configured.ok()).toBe(true)
    const seed = await request.put(memoryPath, { data: { text: savedText } })
    expect(seed.ok()).toBe(true)
    const { memory: before } = await seed.json()

    await page.goto("/")
    await page.evaluate(() => localStorage.setItem("zwai.locale", "en"))
    await page.reload()
    await page.getByRole("button", { name: `Project options for ${name}` }).click()
    await page.getByRole("menuitem", { name: "View skills" }).click()
    const list = page.getByRole("list", { name: "Project notes" })
    await expect(list).toContainText(savedText)
    const notes = page.getByRole("textbox", { name: "Project notes" })
    const save = page.getByRole("button", { name: "Save notes" })
    await expect(notes).toBeHidden()
    await page.getByRole("button", { name: "Edit notes", exact: true }).click()
    await expect(notes).toHaveValue(savedText)

    await notes.fill(invalidDraft)
    const rejected = page.waitForResponse(res => res.url().endsWith(memoryPath) && res.request().method() === "PUT")
    await save.click()
    const refusal = await rejected
    expect(refusal.status()).toBe(400)
    expect((await refusal.json()).error).toEqual(expect.any(String))
    await expect(notes).toHaveValue(invalidDraft)
    await expect(save).toBeEnabled()
    const afterRefusal = await (await request.get(memoryPath)).json()
    expect(afterRefusal.memory.memory).toMatchObject({ text: savedText, rev: before.rev })

    const corrected = `${savedText}\n\n保持原顺序。`
    await notes.fill(corrected)
    await save.click()
    await expect(save).toBeHidden()
    await expect(notes).toBeHidden()
    await expect(list).toContainText("保持原顺序。")
    const afterSave = await (await request.get(memoryPath)).json()
    expect(afterSave.memory.memory.text).toBe(corrected)
  } finally {
    await request.put("/api/settings", { data: { ui: settings.ui } })
    await request.delete(`/api/projects/${project.id}`)
  }
})

test("folding the inspector preserves unsaved project notes", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const name = `Resize notes ${Date.now()}`
  const created = await request.post("/api/projects", { data: { name } })
  expect(created.ok()).toBe(true)
  const { project } = await created.json()
  const memoryPath = `/api/projects/${project.id}/memory`
  const saved = "Keep the review checklist."
  const draft = `${saved}\nInclude the new test cases.`
  try {
    expect((await request.put("/api/settings", { data: { ui: { ...settings.ui, locale: "en" } } })).ok()).toBe(true)
    expect((await request.put(memoryPath, { data: { text: saved } })).ok()).toBe(true)
    await page.addInitScript(() => localStorage.setItem("zwai.locale", "en"))
    await page.goto("/")
    await page.getByRole("button", { name: `Project options for ${name}` }).click()
    await page.getByRole("menuitem", { name: "View skills" }).click()
    await page.getByRole("button", { name: "Edit notes", exact: true }).click()
    const notes = page.getByRole("textbox", { name: "Project notes" })
    const save = page.getByRole("button", { name: "Save notes" })
    await expect(notes).toHaveValue(saved)
    await notes.fill(draft)
    await expect(save).toBeEnabled()

    await page.setViewportSize({ width: 1100, height: 900 })
    await expect(notes).toBeHidden()
    await page.getByRole("button", { name: "Toggle side panel", exact: true }).click()
    await expect(notes).toHaveValue(draft, { timeout: 5_000 })
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(notes).toHaveValue(draft)
    const beforeSave = await (await request.get(memoryPath)).json()
    expect(beforeSave.memory.memory.text).toBe(saved)

    await save.click()
    await expect(save).toBeHidden()
    const afterSave = await (await request.get(memoryPath)).json()
    expect(afterSave.memory.memory.text).toBe(draft)
  } finally {
    await request.put("/api/settings", { data: { ui: settings.ui } })
    await request.delete(`/api/projects/${project.id}`)
  }
})

// The distinction must be visible where users edit memory, in either language.
test("the memory panel explains the different loading rules in both languages", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const name = `Boundary ${Date.now()}`
  const response = await request.post("/api/projects", { data: { name } })
  expect(response.ok()).toBe(true)
  const { project } = await response.json()
  try {
    const configured = await request.put("/api/settings", { data: { ui: { ...settings.ui, locale: "en" } } })
    expect(configured.ok()).toBe(true)
    await page.goto("/")
    await page.evaluate(() => localStorage.setItem("zwai.locale", "en"))
    await page.reload()
    await page.getByRole("button", { name: `Project options for ${name}` }).click()
    await page.getByRole("menuitem", { name: "View skills" }).click()
    await expect(page.getByText(/Notes accompany every project turn/)).toBeVisible()
    await expect(page.getByText(/Without these procedures.*cannot complete/)).toBeVisible()
    await expect(page.getByText(/Names and descriptions are always listed/)).toBeVisible()
    await page.screenshot({ path: info.outputPath("memory-boundary-en.png"), animations: "disabled" })

    await page.getByRole("button", { name: "App menu" }).click()
    await page.getByRole("menuitem", { name: "Switch language" }).click()
    await expect(page.getByText(/项目每轮都会带上这些笔记/)).toBeVisible()
    await expect(page.getByText(/不看做不成/)).toBeVisible()
    await expect(page.getByText(/平时只列名称与描述，用到再打开/)).toBeVisible()
    await page.screenshot({ path: info.outputPath("memory-boundary-zh.png"), animations: "disabled" })
  } finally {
    await request.put("/api/settings", { data: { ui: settings.ui } })
    await request.delete(`/api/projects/${project.id}`)
  }
})


test("skill usage and the editable stale threshold are visible in the memory panel", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const name = `Usage ${Date.now()}`
  const response = await request.post("/api/projects", { data: { name } })
  expect(response.ok()).toBe(true)
  const { project } = await response.json()
  const oldViewed = new Date(Date.now() - 40 * 86_400_000).toISOString()
  try {
    const configured = await request.put("/api/settings", { data: { memory: { ...settings.memory, skill_stale_days: 30 }, ui: { ...settings.ui, locale: "en" } } })
    expect(configured.ok()).toBe(true)
    for (const skill of ["older-procedure", "current-procedure"]) {
      const dir = path.join(project.memory_dir, "skills", skill)
      await fs.mkdir(dir, { recursive: true })
      await fs.writeFile(path.join(dir, "SKILL.md"), `---\nname: ${skill}\ndescription: When the recorded checks apply\n---\n\n1. Inspect the inputs.\n2. Verify the result.\n`)
    }
    await fs.writeFile(path.join(project.memory_dir, "skills", "older-procedure", "usage.json"), JSON.stringify({ views: 9, last_viewed_at: oldViewed }))
    await page.goto("/")
    await page.evaluate(() => localStorage.setItem("zwai.locale", "en"))
    await page.reload()
    await page.getByRole("button", { name: `Project options for ${name}` }).click()
    await page.getByRole("menuitem", { name: "View skills" }).click()
    const oldCard = page.getByTestId("skill-card").filter({ hasText: "older-procedure" })
    const currentCard = page.getByTestId("skill-card").filter({ hasText: "current-procedure" })
    await expect(oldCard.getByTestId("skill-usage")).toContainText("9 views")
    // Go's RFC3339 encoder trims trailing fractional zeros; compare the
    // represented instant so .410Z and .41Z do not create a timing flake.
    await expect.poll(async () => Date.parse((await oldCard.getByText(/^Last viewed /).getAttribute("datetime")) ?? "")).toBe(Date.parse(oldViewed))
    await expect(oldCard.getByText("Stale candidate", { exact: true })).toBeVisible()
    await expect(currentCard.getByTestId("skill-usage")).toContainText("Never viewed")
    await expect(currentCard.getByText("Stale candidate", { exact: true })).toHaveCount(0)
    await expect(currentCard.getByTestId("skill-cost")).toHaveText(/^Index \d+ chars · body \d+ chars$/)
    // Only the never-opened skill counts toward the unviewed part of the index.
    const listed = await (await request.get(`/api/projects/${project.id}/memory`)).json()
    const unviewed = listed.memory.skills.find((s: { name: string }) => s.name === "current-procedure").index_chars
    expect(listed.memory.skill_index).toMatchObject({ listed: 2, unviewed_chars: unviewed })
    await expect(page.getByTestId("skill-index-cost")).toContainText(`; ${unviewed} of it is skills no agent has opened`)
    await page.screenshot({ path: info.outputPath("memory-usage-en.png"), animations: "disabled" })

    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Memory", exact: true }).click()
    await dialog.getByRole("button", { name: "Advanced settings", expanded: false }).click()
    const threshold = dialog.getByLabel("Unviewed skill threshold (days)")
    await expect(threshold).toHaveValue("30")
    await threshold.fill("45")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.memory.skill_stale_days).toBe(45)
    await page.getByRole("button", { name: "Reload memory" }).click()
    await expect(oldCard.getByText("Stale candidate", { exact: true })).toHaveCount(0)
    await page.getByRole("button", { name: "App menu" }).click()
    await page.getByRole("menuitem", { name: "Switch language" }).click()
    await expect(oldCard.getByTestId("skill-usage")).toContainText("查看 9 次")
    await expect(currentCard.getByTestId("skill-usage")).toContainText("从未查看")
    await page.screenshot({ path: info.outputPath("memory-usage-zh.png"), animations: "disabled" })
  } finally {
    await request.put("/api/settings", { data: { memory: settings.memory, ui: settings.ui } })
    await request.delete(`/api/projects/${project.id}`)
  }
})
