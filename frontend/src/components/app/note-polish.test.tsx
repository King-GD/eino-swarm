import { render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"

import { api, ApiError } from "@/lib/api"
import type { MemoryEntries } from "@/lib/types"
import { useApp } from "@/store/app"

import { NotePolish } from "./note-polish"

const original = ["Verify the condition before publishing.", "Record the recipient."]
const proposed = ["Before publishing, verify the condition.", "Keep a record of the recipient."]
const memory: MemoryEntries = {
  text: original.join("\n\n"),
  entries: original,
  chars: original.join("\n\n").length,
  limit: 2200,
  rev: "old-revision",
}

async function openNotePolish(snapshot = memory) {
  const user = userEvent.setup()
  const save = vi.fn().mockResolvedValue(undefined)
  useApp.setState({ locale: "en" })
  render(<NotePolish projectId="pj_test" memory={snapshot} onSave={save} />)
  await user.click(screen.getByRole("button", { name: "Improve notes" }))
  const dialog = within(await screen.findByRole("dialog", { name: "Improve notes" }))
  return { dialog, save, user }
}

describe("note polish feedback", () => {
  afterEach(() => vi.restoreAllMocks())

  it("distinguishes provider failure from a rejected preview and retries without closing the dialog", async () => {
    const preview = vi.spyOn(api, "previewNotePolish")
      .mockRejectedValueOnce(new ApiError("private-provider-detail", 502, "note_polish_failed"))
      .mockRejectedValueOnce(new ApiError("private-proposal-detail", 422, "note_polish_invalid"))
      .mockResolvedValueOnce({ rev: memory.rev, entries: proposed })
    const { dialog, user, save } = await openNotePolish()

    expect(await dialog.findByRole("alert")).toHaveTextContent("The model could not generate wording suggestions.")
    await user.click(dialog.getByRole("button", { name: "Try again" }))
    expect(await dialog.findByRole("alert")).toHaveTextContent("The model returned an unusable preview.")
    expect(dialog.queryByText(/private-.*-detail/)).not.toBeInTheDocument()
    await user.click(dialog.getByRole("button", { name: "Try again" }))

    expect(await dialog.findByText(proposed[0])).toBeVisible()
    expect(dialog.getByText(original[0])).toBeVisible()
    expect(dialog.queryByRole("alert")).not.toBeInTheDocument()
    expect(dialog.getByRole("button", { name: "Apply changes" })).toBeDisabled()
    expect(preview).toHaveBeenCalledTimes(3)
    for (const [project, revision] of preview.mock.calls) {
      expect([project, revision]).toEqual(["pj_test", memory.rev])
    }
    expect(save).not.toHaveBeenCalled()
  })

  it.each([
    [new ApiError("off", 409, "note_polish_disabled"), "Project memory is disabled."],
    [new ApiError("gone", 404, "not_found"), "The project could not be found."],
    [new ApiError("missing route", 404), "The current service could not open this preview."],
    [new ApiError("conflict", 409, "conflict"), "The saved notes changed."],
  ])("provides a specific next step when preview returns %s", async (failure, message) => {
    vi.spyOn(api, "previewNotePolish").mockRejectedValue(failure)
    const { dialog, save } = await openNotePolish()

    expect(await dialog.findByRole("alert")).toHaveTextContent(message)
    expect(dialog.queryByRole("button", { name: "Try again" })).not.toBeInTheDocument()
    expect(dialog.getByRole("button", { name: "Apply changes" })).toBeDisabled()
    expect(save).not.toHaveBeenCalled()
  })

  it("keeps valid choices available when some suggestions could not be preserved", async () => {
    vi.spyOn(api, "previewNotePolish").mockResolvedValue({
      rev: memory.rev, entries: [proposed[0], original[1]], skipped: 1,
    })
    const { dialog, user, save } = await openNotePolish()

    expect(await dialog.findByRole("status")).toHaveTextContent("The original wording was kept for 1 of the notes")
    expect(dialog.queryByRole("checkbox", { name: "Apply wording for note 2" })).not.toBeInTheDocument()
    await user.click(dialog.getByRole("checkbox", { name: "Apply wording for note 1" }))
    await user.click(dialog.getByRole("button", { name: "Apply changes" }))

    expect(save).toHaveBeenCalledWith([proposed[0], original[1]].join("\n\n"), memory.rev, "pj_test", true)
  })

  it("offers another attempt when every proposed rewrite was skipped", async () => {
    vi.spyOn(api, "previewNotePolish").mockResolvedValue({ rev: memory.rev, entries: original, skipped: 2 })
    const { dialog, save } = await openNotePolish()

    expect(await dialog.findByText(/The original wording was kept for 2/)).toBeVisible()
    expect(dialog.getByRole("button", { name: "Try again" })).toBeEnabled()
    expect(dialog.queryByRole("checkbox")).not.toBeInTheDocument()
    expect(save).not.toHaveBeenCalled()
  })

  it("lets the user choose a fitting subset when all suggestions together exceed the budget", async () => {
    vi.spyOn(api, "previewNotePolish").mockResolvedValue({ rev: memory.rev, entries: proposed })
    const limit = memory.chars + Math.max(...proposed.map((entry, index) => entry.length - original[index].length))
    const { dialog, user, save } = await openNotePolish({ ...memory, limit })
    const first = await dialog.findByRole("checkbox", { name: "Apply wording for note 1" })
    const second = dialog.getByRole("checkbox", { name: "Apply wording for note 2" })
    const apply = dialog.getByRole("button", { name: "Apply changes" })
    await user.click(first)
    await user.click(second)
    expect(dialog.getByRole("alert")).toHaveTextContent(`The selected changes exceed the ${limit}-character budget.`)
    expect(apply).toBeDisabled()
    await user.click(second)
    await user.click(apply)
    expect(save).toHaveBeenCalledWith([proposed[0], original[1]].join("\n\n"), memory.rev, "pj_test", true)
  })

  it("preserves the preview and selected changes when saving fails, then retries the same revision", async () => {
    const preview = vi.spyOn(api, "previewNotePolish").mockResolvedValue({ rev: memory.rev, entries: proposed })
    const { dialog, user, save } = await openNotePolish()
    save.mockRejectedValueOnce(new Error("failed to save"))
    const selected = await dialog.findByRole("checkbox", { name: "Apply wording for note 1" })
    await user.click(selected)
    const apply = dialog.getByRole("button", { name: "Apply changes" })
    await user.click(apply)

    expect(await dialog.findByRole("alert")).toHaveTextContent("Could not save the selected changes.")
    expect(selected).toBeChecked()
    expect(dialog.getByText(original[0])).toBeVisible()
    expect(dialog.getByText(proposed[0])).toBeVisible()
    expect(apply).toBeEnabled()
    await user.click(apply)

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument())
    const args = [[proposed[0], original[1]].join("\n\n"), memory.rev, "pj_test", true]
    expect(save.mock.calls).toEqual([args, args])
    expect(preview).toHaveBeenCalledTimes(1)
  })

  it("keeps the comparison visible and prevents resubmitting a conflicted save", async () => {
    vi.spyOn(api, "previewNotePolish").mockResolvedValue({ rev: memory.rev, entries: proposed })
    const { dialog, user, save } = await openNotePolish()
    save.mockRejectedValueOnce(new ApiError("changed", 409, "conflict"))
    const selected = await dialog.findByRole("checkbox", { name: "Apply wording for note 1" })
    await user.click(selected)
    const apply = dialog.getByRole("button", { name: "Apply changes" })
    await user.click(apply)

    expect(await dialog.findByRole("alert")).toHaveTextContent("The saved notes changed.")
    expect(apply).toBeDisabled()
    expect(selected).toBeChecked()
    expect(dialog.getByText(proposed[0])).toBeVisible()
  })
})
