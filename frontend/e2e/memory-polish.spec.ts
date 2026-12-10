import { expect, test } from "@playwright/test"

import type { MemoryEntries, ProjectMemory } from "../src/lib/types"

// Keep the structure of the real failure cases: shorthand with a numerical
// threshold and a separate condition and exception at the end of the entry.
const original = [
  "月报公开版＝复核者确认 2 项独立检查；任一项缺失先别外发。\n例外：内部草稿只在项目组内传阅，不能当公开版。",
  "Keep the name of the person who approved publication.",
]
const polished = [
  "公开发布月报前，复核者必须确认 2 项独立检查均已完成。任一项缺失时，不得对外发布。\n内部草稿仅限项目组传阅，不得作为公开版。",
  "Record the name of the person who approved publication.",
]

for (const scenario of ["cancel and apply", "concurrent edit"] as const) {
  test(`note polish shows the full original and proposal before save: ${scenario}`, async ({ page, request }, info) => {
    const name = `Notes polish ${scenario} ${Date.now()}`
    const { settings } = await (await request.get("/api/settings")).json()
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

    try {
      expect((await request.put("/api/settings", { data: { ui: { ...settings.ui, locale: "en" } } })).ok()).toBe(true)
      const response = await request.put(memoryPath, {
        data: { text: original.join("\n\n"), rev: (await readMemory()).rev },
      })
      expect(response.ok()).toBe(true)
      const { memory: initial } = await response.json() as { memory: MemoryEntries }
      expect(initial.entries).toEqual(original)
      expect(initial.records).toHaveLength(original.length)
      const viewed = await request.post(`${memoryPath}/notes/${initial.records![0].id}/view`)
      expect(viewed.ok()).toBe(true)
      const originalRecords = (await readMemory()).records!
      expect(originalRecords[0]).toMatchObject({ views: 1, last_viewed_at: expect.any(String) })

      await page.addInitScript(() => localStorage.setItem("zwai.locale", "en"))
      await page.goto("/")
      const openMemory = async () => {
        await page.getByRole("button", { name: `Project options for ${name}` }).click()
        await page.getByRole("menuitem", { name: "View skills" }).click()
      }
      await openMemory()
      const notes = page.getByRole("list", { name: "Project notes" })
      const rows = notes.getByRole("listitem")
      await expect(rows).toHaveText(original)
      await expect(page.getByRole("textbox", { name: "Project notes" })).toBeHidden()
      const firstNote = rows.first().locator("details")
      await firstNote.locator("summary").press("Enter")
      await expect(firstNote).toHaveAttribute("open", "")
      await expect(firstNote.getByText(original[0])).toHaveCSS("-webkit-line-clamp", "none")
      expect(await firstNote.getByText(original[0]).textContent()).toBe(original[0])

      // Script the model's proposal. The GET and subsequent revision-checked
      // PUT exercise the real browser-to-engine path against the private store.
      let previewRequests = 0
      await page.route(`**${memoryPath}/polish`, async (route) => {
        expect(route.request().method()).toBe("POST")
        expect(route.request().postDataJSON()).toEqual({ rev: initial.rev })
        previewRequests += 1
        if (scenario === "cancel and apply" && previewRequests === 1) {
          await route.fulfill({
            status: 502,
            json: { code: "note_polish_failed", error: "The model could not prepare a note preview." },
          })
          return
        }
        await route.fulfill({ json: { rev: initial.rev, entries: polished } })
      })
      const dialog = page.getByRole("dialog")
      const firstChange = dialog.getByRole("checkbox", { name: "Apply wording for note 1" })
      const secondChange = dialog.getByRole("checkbox", { name: "Apply wording for note 2" })
      const apply = dialog.getByRole("button", { name: "Apply changes", exact: true })
      const openPreview = async () => {
        const retryFirstRequest = scenario === "cancel and apply" && previewRequests === 0
        await page.getByRole("button", { name: "Improve notes", exact: true }).click()
        if (retryFirstRequest) {
          await expect(dialog.getByRole("alert")).toContainText("The model could not generate wording suggestions.")
          expect(await readMemory()).toMatchObject({ rev: initial.rev, entries: original })
          await dialog.getByRole("button", { name: "Try again" }).click()
        }
        await expect(dialog.getByText("Before", { exact: true })).toHaveCount(original.length)
        await expect(dialog.getByText("After", { exact: true })).toHaveCount(polished.length)
        for (const entry of [...original, ...polished]) {
          expect(await dialog.getByText(entry, { exact: true }).textContent()).toBe(entry)
        }
        await expect(firstChange).not.toBeChecked()
        await expect(secondChange).not.toBeChecked()
        await expect(apply).toBeDisabled()
        expect(await readMemory()).toMatchObject({ rev: initial.rev, entries: original })
      }
      await openPreview()
      await firstChange.check()
      await expect(apply).toBeEnabled()
      await page.screenshot({ path: info.outputPath("full-note-preview.png"), animations: "disabled" })

      let expected = polished
      let submitted = polished
      if (scenario === "cancel and apply") {
        await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
        await expect(dialog).toBeHidden()
        expect(await readMemory()).toMatchObject({ rev: initial.rev, entries: original })
        await openPreview()
        await firstChange.check()
        await secondChange.check()
      } else {
        submitted = [polished[0], original[1]]
        expected = [original[0], "Keep the names of both publication reviewers."]
        const concurrent = await request.put(memoryPath, { data: { text: expected.join("\n\n"), rev: initial.rev } })
        expect(concurrent.ok()).toBe(true)
      }
      const receipt = page.waitForResponse((response) =>
        response.request().method() === "PUT" && new URL(response.url()).pathname === memoryPath,
      )
      await apply.click()
      const save = await receipt
      expect(save.request().postDataJSON()).toEqual({
        text: submitted.join("\n\n"), rev: initial.rev, ordered_rewrite: true,
      })
      expect(save.status()).toBe(scenario === "concurrent edit" ? 409 : 200)
      if (scenario === "cancel and apply") {
        await expect(dialog).toBeHidden()
        await expect(rows).toHaveText(polished)
        const records = (await readMemory()).records
        const activity = (items: typeof originalRecords) => items.map(({ id, created_at, views, last_viewed_at }) =>
          ({ id, created_at, views, last_viewed_at }),
        )
        expect(records && activity(records)).toEqual(activity(originalRecords))
      } else {
        await expect(dialog.getByRole("alert")).toContainText("The saved notes changed.")
        await expect(apply).toBeDisabled()
      }
      expect(await readMemory()).toMatchObject({ entries: expected, text: expected.join("\n\n") })
      await page.reload()
      await openMemory()
      await expect(rows).toHaveText(expected)
    } finally {
      await request.put("/api/settings", { data: { ui: settings.ui } })
      await request.delete(projectPath)
    }
  })
}
