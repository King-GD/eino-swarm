import { expect, test } from "@playwright/test"

import type { ProjectMemory } from "../src/lib/types"
import { openSidePanel, send, waitForIdle } from "./session"

// Each test starts with a fresh, empty browser profile.
test.afterEach(async ({ page }) => {
  if (page.url().startsWith("http")) await page.evaluate(() => localStorage.removeItem("zwai.locale"))
})

test("generated notes show real usage and can be sorted without editing them", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const name = `Note activity ${Date.now()}`
  const created = await request.post("/api/projects", { data: { name } })
  expect(created.ok()).toBe(true)
  const { project } = await created.json()
  const projectPath = `/api/projects/${project.id}`
  const memoryPath = `${projectPath}/memory`
  const readMemory = async () => {
    const response = await request.get(memoryPath)
    expect(response.ok()).toBe(true)
    const { memory } = await response.json() as { memory: ProjectMemory }
    return memory.memory
  }
  const olderMessage = "Keep the signed inspection receipt."
  const newerMessage = "Record the reviewer before exporting."
  try {
    expect((await request.put("/api/settings", { data: {
      memory: { ...settings.memory, enabled: true, auto_review: true, auto_prune_notes: false },
      ui: { ...settings.ui, locale: "en" },
    } })).ok()).toBe(true)
    await page.addInitScript(() => localStorage.setItem("zwai.locale", "en"))
    await page.goto("/")
    await page.getByTestId("dest-projects").click()
    await page.getByRole("button", { name: `New conversation in ${name}` }).click()
    await send(page, olderMessage)
    await waitForIdle(page)
    await expect.poll(async () => (await readMemory()).records?.some((note) => note.generated && note.text.includes(olderMessage))).toBe(true)
    await send(page, newerMessage)
    await waitForIdle(page)
    await expect.poll(async () => (await readMemory()).records?.some((note) => note.generated && note.text.includes(newerMessage))).toBe(true)
    const before = await readMemory()
    const older = before.records!.find((note) => note.text.includes(olderMessage))!
    const newer = before.records!.find((note) => note.text.includes(newerMessage))!
    expect(older).toMatchObject({ generated: true, views: 0, activations: 1 })
    expect(older.created_at).toBeTruthy()
    expect(older.updated_at).toBeTruthy()
    expect(older.last_activated_at).toBeTruthy()

    const panel = await openSidePanel(page)
    await panel.getByRole("tab", { name: /^Memory\b/ }).click()
    await panel.getByRole("button", { name: "Reload memory" }).click()
    await panel.getByRole("button", { name: "Note activity" }).click()
    const list = panel.getByTestId("memory-note-card")
    const oldCard = list.filter({ hasText: older.text })
    await expect(list.first()).toContainText(newer.text)
    await expect(oldCard).toContainText("1 activation")
    await expect(oldCard).toContainText("0 views")
    expect((await readMemory()).records!.find((note) => note.id === older.id)?.views).toBe(0)

    const viewPath = `${memoryPath}/notes/${older.id}/view`
    const receipt = page.waitForResponse((res) => new URL(res.url()).pathname === viewPath && res.request().method() === "POST")
    const openNote = oldCard.getByRole("button", { name: older.text })
    await openNote.click()
    expect((await receipt).ok()).toBe(true)
    await expect(oldCard).toContainText("1 view")
    await expect(oldCard.locator("time").first()).toHaveAttribute("datetime", older.created_at!)
    await expect(oldCard.locator("time").nth(1)).toHaveAttribute("datetime", older.updated_at!)
    await expect(oldCard.locator("time").nth(2)).toHaveAttribute("datetime", older.last_activated_at!)
    await expect(oldCard.locator("time").nth(3)).toBeVisible()

    await panel.getByRole("combobox", { name: "Sort notes" }).click()
    await page.getByRole("option", { name: "Most viewed" }).click()
    await expect(list.first()).toContainText(older.text)
    await openNote.click()
    await panel.getByRole("button", { name: "Note activity" }).click()
    await panel.getByRole("button", { name: "Note activity" }).click()
    await expect(oldCard).toContainText("1 view")
    const after = await readMemory()
    expect(after.text).toBe(before.text)
    expect(after.rev).toBe(before.rev)
    expect(after.records!.find((note) => note.id === older.id)).toMatchObject({ views: 1, last_viewed_at: expect.any(String) })
  } finally {
    await request.put("/api/settings", { data: { memory: settings.memory, ui: settings.ui } })
    await request.delete(projectPath)
  }
})

test("automatic note archiving is opt-in and saves both limits", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    expect((await request.put("/api/settings", { data: {
      memory: { ...settings.memory, enabled: true, auto_prune_notes: false },
      ui: { ...settings.ui, locale: "en" },
    } })).ok()).toBe(true)
    await page.addInitScript(() => localStorage.setItem("zwai.locale", "en"))
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Memory", exact: true }).click()
    await dialog.getByRole("button", { name: "Advanced settings", expanded: false }).click()
    const toggle = dialog.getByRole("switch", { name: "Automatically archive inactive notes" })
    const days = dialog.getByLabel("Minimum inactivity (days)")
    const uses = dialog.getByLabel("Maximum total uses")
    await expect(toggle).not.toBeChecked()
    await expect(days).toBeHidden()
    await toggle.click()
    await days.fill("120")
    await uses.fill("3")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.memory).toMatchObject({
      auto_prune_notes: true,
      note_prune_inactive_days: 120,
      note_prune_max_uses: 3,
    })
  } finally {
    await request.put("/api/settings", { data: { memory: settings.memory, ui: settings.ui } })
  }
})
