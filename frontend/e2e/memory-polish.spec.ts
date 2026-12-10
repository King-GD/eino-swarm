import { createServer, type ServerResponse } from "node:http"
import { expect, test } from "@playwright/test"

import type { MemoryEntries, ProjectMemory } from "../src/lib/types"

// Keep the structure of the real failure cases: shorthand with a numerical
// threshold and a separate condition and exception at the end of the entry.
const original = [
  "月报公开版＝复核者确认 2 项独立检查；任一项缺失先别外发。\n例外：内部草稿只在项目组内传阅，不能当公开版。",
  "Receipts: archive once Finance verifies amounts. Mismatch: retain original files.",
  "Upload only receipts with approval.",
]
const proposals = [
  "公开发布月报前，复核者必须确认 2 项独立检查均已完成。任一项缺失时，不得对外发布。\n内部草稿仅限项目组传阅，不得作为公开版。",
  "Archive receipts after Finance verifies their amounts. If the amounts do not match, keep the original files.",
]
const polished = [...proposals, original[2]]
const reasons: Record<number, string> = {
  1: "Explains which checks must happen before a public release and where internal drafts may be shared.",
  2: "Identifies who must verify the amounts before archiving and what to preserve when they differ.",
}

const previewEvents = ["reading", "waiting", "generating", "validating"] as const

function eventFrame(name: string, payload: unknown) {
  return `event: ${name}\ndata: ${JSON.stringify(payload)}\n\n`
}

async function heldPreview() {
  let active: ServerResponse | undefined
  const server = createServer((incoming, response) => {
    incoming.resume()
    response.writeHead(200, { "Content-Type": "text/event-stream" })
    response.flushHeaders()
    active = response
  })
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  const address = server.address()
  if (!address || typeof address === "string") throw new Error("Preview fixture did not listen")
  return {
    url: `http://127.0.0.1:${address.port}/polish`,
    phase: async (phase: typeof previewEvents[number]) => {
      await expect.poll(() => Boolean(active)).toBe(true)
      active!.write(eventFrame("phase", { phase }))
    },
    timeout: () => active!.end(eventFrame("error", {
      code: "note_polish_timeout", error: "The preview timed out.", status: 504,
    })),
    close: () => new Promise<void>((resolve, reject) => {
      server.close((error) => error ? reject(error) : resolve())
      server.closeAllConnections()
    }),
  }
}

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

    let held: Awaited<ReturnType<typeof heldPreview>> | undefined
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

      // Hold the first preview between SSE phase events so each visible label
      // is observed before the next event. The real backend still owns notes
      // and the subsequent version-checked write.
      if (scenario === "cancel and apply") held = await heldPreview()
      let previewRequests = 0
      // The server has left the cosmetic edit at its original text and
      // reported its omission. Only the two useful candidates have reasons.
      const preview = { rev: initial.rev, entries: polished, reasons, unhelpful: 1 }
      await page.route(`**${memoryPath}/polish`, async (route) => {
        expect(route.request().method()).toBe("POST")
        expect(route.request().headers().accept).toContain("text/event-stream")
        expect(route.request().postDataJSON()).toEqual({ rev: initial.rev })
        previewRequests += 1
        if (held && previewRequests === 1) {
          await route.continue({ url: held.url })
          return
        }
        if (held) {
          await route.fulfill({
            contentType: "text/event-stream",
            body: previewEvents.map((phase) => eventFrame("phase", { phase })).join("") +
              eventFrame("done", preview),
          })
          return
        }
        // Exercise the JSON response for the same POST.
        await route.fulfill({ json: preview })
      })
      const dialog = page.getByRole("dialog")
      const firstChange = dialog.getByRole("checkbox", { name: "Apply wording for note 1" })
      const secondChange = dialog.getByRole("checkbox", { name: "Apply wording for note 2" })
      const apply = dialog.getByRole("button", { name: "Apply changes", exact: true })
      const openPreview = async () => {
        const timedOutRequest = held && previewRequests === 0 ? held : undefined
        await page.getByRole("button", { name: "Improve notes", exact: true }).click()
        if (timedOutRequest) {
          const status = dialog.getByRole("status")
          await expect(status).toHaveText("Reading notes…")
          await timedOutRequest.phase("reading")
          await timedOutRequest.phase("waiting")
          await expect(status).toHaveText("Waiting for the model…")
          await timedOutRequest.phase("generating")
          await expect(status).toHaveText("Generating suggestions…")
          await timedOutRequest.phase("validating")
          await expect(status).toHaveText("Checking suggestions…")
          await expect(apply).toBeDisabled()
          expect(await readMemory()).toMatchObject({ rev: initial.rev, entries: original })
          timedOutRequest.timeout()
          await expect(dialog.getByRole("alert")).toContainText("The preview timed out. Try again to request a new preview.")
          await expect(status).toBeHidden()
          await expect(apply).toBeHidden()
          expect(await readMemory()).toMatchObject({ rev: initial.rev, entries: original })
          await dialog.getByRole("button", { name: "Try again" }).click()
        }
        await expect(dialog.getByText("Before", { exact: true })).toHaveCount(proposals.length)
        await expect(dialog.getByText("After", { exact: true })).toHaveCount(proposals.length)
        await expect(dialog.getByText("Why this is clearer", { exact: true })).toHaveCount(proposals.length)
        await expect(dialog.getByRole("status").filter({ hasText: "made surface edits" })).toBeVisible()
        for (const [index, replacement] of proposals.entries()) {
          const rationale = reasons[index + 1]
          const card = dialog.locator("section").filter({ hasText: rationale })
          await expect(card.getByRole("checkbox", { name: `Apply wording for note ${index + 1}` })).not.toBeChecked()
          for (const entry of [original[index], replacement, rationale]) {
            expect(await card.getByText(entry, { exact: true }).textContent()).toBe(entry)
          }
        }
        await expect(dialog.getByRole("checkbox", { name: "Apply wording for note 3" })).toHaveCount(0)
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
        submitted = [polished[0], original[1], original[2]]
        expected = [original[0], "Archive only after both finance reviewers have signed off.", original[2]]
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
      await held?.close()
      await request.put("/api/settings", { data: { ui: settings.ui } })
      await request.delete(projectPath)
    }
  })
}
