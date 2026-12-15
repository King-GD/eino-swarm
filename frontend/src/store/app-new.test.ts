import { afterEach, describe, expect, it, vi } from "vitest"

import { api, ApiError } from "@/lib/api"
import { composerDraftSession, type ComposerDraftRecord } from "@/lib/composer-draft"
import type { Meta, Thread } from "@/lib/types"
import { createDraftThread } from "./app-new"

afterEach(() => vi.restoreAllMocks())

function storage(project: string, state: ComposerDraftRecord["state"] = "editing") {
  const key = "new:" + project
  const selection = { provider_id: "custom", model: "alternate", reasoning_effort: "low" }
  const rows = new Map<string, ComposerDraftRecord>()
  const empty = (key: string): ComposerDraftRecord => ({
    key, state: "editing", revision: 0, text: "", quotes: [], files: [],
  })
  rows.set(key, { ...empty(key), state, selection, text: "first message" })
  vi.spyOn(api, "composerDraft").mockImplementation(async key => rows.get(key) ?? empty(key))
  const save = vi.spyOn(api, "saveComposerDraft").mockImplementation(async record => {
    const saved = { ...record, revision: record.revision + 1 }
    rows.set(record.key, saved)
    return saved
  })
  const thread = { id: "th_" + project, title: "", project_id: project } as Thread
  const create = vi.spyOn(api, "createThread").mockResolvedValue(thread)
  return { create, key, rows, save, selection, thread }
}

describe("materializing a draft at its first Send", () => {
  it("persists the most recent model with the text before the first create, retaining the source until acknowledgement", async () => {
    const project = "custom"
    const { create, key, rows, save, selection, thread } = storage(project)
    const source = composerDraftSession(key)
    const release = source.retain()
    try {
      await source.load()
      source.update({ text: "updated input" })
      await source.chooseModel({ reasoning_effort: "high" })
      const expected = { ...selection, reasoning_effort: "high" }
      expect(rows.get(key)).toMatchObject({ text: "updated input", selection: expected })
      expect(create).not.toHaveBeenCalled()
      expect(await createDraftThread(project, key)).toEqual(thread)
      expect(create).toHaveBeenCalledWith(undefined, expected.provider_id, project, expected)
      expect(save.mock.invocationCallOrder[0]).toBeLessThan(create.mock.invocationCallOrder[0])
      const target = rows.get("thread:" + thread.id)
      expect(target).toMatchObject({ text: "updated input", state: "editing" })
      expect(target?.selection).toBeUndefined()
      expect(rows.get(key)?.text).toEqual(target?.text)
    } finally { release() }
  })

  it("honors a newly locked account without leaking the former model or dropping the chosen thinking level", async () => {
    const project = "locked"
    const { create, key } = storage(project)
    const meta = { model_policy: { mode: "gateway", configurable: false, ready: true, scope: "account" } } as Meta
    await createDraftThread(project, key, meta)
    expect(create).toHaveBeenCalledWith(undefined, undefined, project, { reasoning_effort: "low" })
  })

  it("does not create in the wrong project or on an ambiguous send", async () => {
    const { key, create } = storage("uncertain", "uncertain")
    await expect(createDraftThread("another", key)).rejects.toThrow(/project/)
    await expect(createDraftThread("uncertain", key)).rejects.toThrow(/draft/)
    expect(create).not.toHaveBeenCalled()
  })

  it("does not create an empty conversation if saving the draft restores a planning restriction", async () => {
    const project = "planning-save"
    const { create, key, save, selection } = storage(project)
    const source = composerDraftSession(key)
    const release = source.retain()
    try {
      await source.load()
      save.mockImplementationOnce(async draft => ({ ...draft, revision: draft.revision + 1, planning_only: true }))
      source.update({ text: "edited" })
      await expect(createDraftThread(project, key)).rejects.toThrow()
      expect(create).not.toHaveBeenCalled()
      expect(source.getSnapshot().draft).toMatchObject({ planning_only: true, selection, text: "edited" })
    } finally { release() }
  })

  it("leaves the visible editor intact and never creates a conversation if the first save conflicts", async () => {
    const { create, save, key } = storage("conflict")
    const source = composerDraftSession(key)
    const release = source.retain()
    try {
      await source.load()
      save.mockRejectedValue(new ApiError("changed elsewhere", 409, "draft_conflict"))
      source.update({ text: "keep me" })
      await expect(createDraftThread("conflict", key)).rejects.toThrow("changed elsewhere")
      expect(source.getSnapshot()).toMatchObject({ conflict: true, draft: { text: "keep me" } })
      await source.chooseModel({ model: "another" })
      expect(save).toHaveBeenCalledTimes(1)
      expect(create).not.toHaveBeenCalled()
    } finally { release() }
  })
})
