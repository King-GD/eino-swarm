import { describe, expect, it, vi } from "vitest"
import { ComposerDraftSession, type ComposerDraftRecord, type ComposerDraftTransport } from "./composer-draft"
import { ApiError } from "./api"
import { formatQuotedMessage } from "./quote"
import { composerDelivery } from "./composer-delivery"

function fixture(key = "thread:a") {
  let stored: ComposerDraftRecord = { key, revision: 0, text: "", quotes: [], files: [], state: "editing" }
  const blobs = new Map<string, File>()
  const transport: ComposerDraftTransport = {
    load: vi.fn(async () => structuredClone(stored)),
    file: vi.fn(async (_key, id) => blobs.get(id)!),
    save: vi.fn(async (next, files) => {
      if (next.revision !== stored.revision) throw new Error("draft conflict")
      files.forEach((file: File, id: string) => blobs.set(id, file))
      stored = { ...structuredClone(next), revision: stored.revision + 1 }
      return structuredClone(stored)
    }),
    clear: vi.fn(async (_key, revision) => {
      if (revision !== stored.revision) throw new Error("draft conflict")
      stored = { ...stored, revision: stored.revision + 1, text: "", quotes: [], files: [], state: "editing", planning_only: undefined }
      return structuredClone(stored)
    }),
  }
  return { transport, blobs, stored: () => stored }
}

describe("Durable composer snapshots", () => {
  it.each([true, false])("decodes only a marked legacy steer body with upload provenance %s", async linked => {
    const f = fixture()
    const body = "R\n\nAttached files:\n- uploads/one.txt"
    const wire = formatQuotedMessage([{ text: "A", note: "q" }], body)
    Object.assign(f.stored(), linked ? { text: wire, uploads: ["uploads/one.txt"], wire_body: true }
      : { text: wire + "\n\nAttached files:\n- uploads/one.txt" })
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    const { draft } = session.getSnapshot()
    expect(draft.text).toBe(linked ? body : f.stored().text)
    expect(draft.quotes).toHaveLength(linked ? 1 : 0)
    expect(formatQuotedMessage(draft.quotes, draft.text)).toBe(f.stored().text)
    expect(draft.wire_body).toBeUndefined()
  })

  it("restores the empty unmarked composer after a suggested message could not be saved", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    vi.mocked(f.transport.save).mockRejectedValueOnce(new Error("out of space"))
    await expect(session.beginSendText("Prepare", true)).rejects.toThrow("out of space")
    expect(session.getSnapshot().draft).toMatchObject({ text: "", state: "editing" })
    expect(session.getSnapshot().draft.planning_only).toBeFalsy()
    await session.beginSendText("Independent")
    expect(f.stored().planning_only).toBeFalsy()
  })

  it("reopens a planning suggestion with a missing response as restricted and uncertain", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    const sent = await session.beginSendText("Prepare", true)
    await composerDelivery(true).failed(session, sent)
    const restored = new ComposerDraftSession("thread:a", f.transport)
    await restored.load()
    expect(restored.getSnapshot().draft).toMatchObject({ text: "Prepare", state: "uncertain", planning_only: true })
    await restored.resumeEditing()
    await expect(restored.beginSend()).rejects.toThrow()
  })

  it("retains the scope across a lost response, an edit and a cold restart", async () => {
    const f = fixture()
    const initial = new ComposerDraftSession("thread:a", f.transport)
    await initial.load()
    initial.update({ text: "Initial" })
    await initial.beginSend(true)
    expect(f.stored()).toMatchObject({ state: "sending", planning_only: true })
    const reopened = new ComposerDraftSession("thread:a", f.transport)
    await reopened.load()
    expect(reopened.getSnapshot().draft.state).toBe("uncertain")
    await reopened.resumeEditing()
    reopened.update({ text: "Revised" })
    await reopened.flush()
    expect(f.stored()).toMatchObject({ text: "Revised", state: "editing", planning_only: true })
    await expect(reopened.beginSend()).rejects.toThrow()
    expect(f.stored().state).toBe("editing")
    const sent = await reopened.beginSend(true)
    await reopened.rejectSend(sent)
    await reopened.flush()
    expect(f.stored()).toMatchObject({ text: "Revised", state: "editing", planning_only: true })
    await reopened.discard()
    expect(reopened.getSnapshot().draft.planning_only).toBeFalsy()
    reopened.update({ text: "New input" })
    await reopened.beginSend()
    expect(f.stored().planning_only).toBeFalsy()
  })

  it("keeps the scope when copying to the first conversation and choosing a local version", async () => {
    const f = fixture("new:home")
    const source = new ComposerDraftSession("new:home", f.transport)
    await source.load()
    source.update({ text: "Initial" })
    await source.rejectSend(await source.beginSend(true))
    const g = fixture()
    const dest = new ComposerDraftSession("thread:a", g.transport)
    await source.transferTo(dest)
    expect(g.stored().planning_only).toBe(true)
    const other = new ComposerDraftSession("thread:a", g.transport)
    await other.load()
    other.update({ text: "Other" })
    await other.flush()
    dest.update({ text: "Local" })
    await dest.saveCurrentDraft()
    expect(g.stored()).toMatchObject({ text: "Local", planning_only: true })
    await expect(dest.beginSend()).rejects.toThrow()
  })

  it("does not claim a whitespace draft for a suggested message", async () => {
    const { transport, stored } = fixture()
    const session = new ComposerDraftSession("thread:a", transport)
    await session.load()
    session.update({ text: " \n\t" })
    await session.flush()
    await expect(session.beginSendText("suggestion")).rejects.toThrow()
    expect(stored()).toMatchObject({ text: " \n\t", revision: 1, state: "editing" })
  })

  it.each(["initial save", "marker save", "clear"])("preserves a quotation added during %s after the original send succeeds", async (stage) => {
    const { transport, stored } = fixture()
    const session = new ComposerDraftSession("thread:a", transport)
    await session.load()
    session.update({ text: "original" })
    if (stage !== "initial save") await session.flush()
    const quotes = [{ id: "late", text: "added after submit" }]
    const save = transport.save
    const clear = transport.clear
    if (stage === "clear") {
      transport.clear = async (key, revision) => {
        session.update({ quotes })
        return clear(key, revision)
      }
    } else {
      transport.save = async (record, files) => {
        transport.save = save
        session.update({ quotes })
        return save(record, files)
      }
    }
    const receipt = await session.beginSend()
    await session.completeSend(receipt)
    await session.flush()
    expect(stored()).toMatchObject({ quotes, state: "editing" })
    expect(session.getSnapshot()).toMatchObject({ saved: true, draft: { quotes, state: "editing" } })
  })

  it.each([false, true])("keeps a failed send marker editable after saving again (conflict: %s)", async (conflict) => {
    const fixtureState = fixture()
    const session = new ComposerDraftSession("thread:a", fixtureState.transport)
    await session.load()
    session.update({ text: "retained", quotes: [{ id: "q", text: "context" }] })
    session.addFiles([new File(["bytes"], "input.bin")], "file")
    await session.flush()
    const before = session.getSnapshot().draft
    const failure = conflict ? new ApiError("newer", 409, "draft_conflict") : new Error("offline")
    vi.mocked(fixtureState.transport.save).mockRejectedValueOnce(failure)
    await expect(session.beginSend()).rejects.toBe(failure)
    expect(session.getSnapshot()).toMatchObject({ draft: before, saved: false, conflict, error: failure.message })
    if (conflict) await session.saveCurrentDraft()
    else await session.flush()
    expect(fixtureState.stored()).toMatchObject({ state: "editing", text: before.text, quotes: before.quotes, revision: 2 })
    expect(fixtureState.stored().files[0].id).toBe(before.files[0].id)
    expect(session.getSnapshot()).toMatchObject({ saved: true, conflict: false, error: undefined })
    expect(fixtureState.transport.clear).not.toHaveBeenCalled()
  })

  it("saves text, quotes and unchanged file/image bytes together and restores a new session", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "mixed 中文", quotes: [{ id: "q1", text: "context" }] })
    const file = new File([new Uint8Array([0, 255, 12])], "bytes.bin", { type: "application/octet-stream", lastModified: 123 })
    session.addFiles([file], "file")
    const pixels = Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="), (c) => c.charCodeAt(0))
    session.addFiles([new File([pixels], "photo.png", { type: "image/png" })], "image")
    await session.flush()
    expect(f.stored()).toMatchObject({ text: "mixed 中文", quotes: [{ id: "q1", text: "context" }] })
    expect(f.stored().files.map((file) => file.kind)).toEqual(["file", "image"])
    expect(f.blobs.size).toBe(2)
    const recovered = new ComposerDraftSession("thread:a", f.transport)
    await recovered.load()
    expect(recovered.getSnapshot().draft.text).toBe("mixed 中文")
    expect(recovered.getSnapshot().draft.files[0].file.size).toBe(3)
    expect(recovered.getSnapshot().draft.files[0].file.lastModified).toBe(123)
    expect(recovered.getSnapshot().draft.files[1].file.type).toBe("image/png")
    expect(recovered.getSnapshot().draft.files[1].file.size).toBe(pixels.length)
    expect(await new Promise((resolve) => {
      const reader = new FileReader()
      reader.onload = () => resolve([...new Uint8Array(reader.result as ArrayBuffer)])
      reader.readAsArrayBuffer(recovered.getSnapshot().draft.files[0].file)
    })).toEqual([0, 255, 12])
    session.update({ text: "later edit" })
    await session.flush()
    expect(vi.mocked(f.transport.save).mock.calls.at(-1)?.[1].size).toBe(0)
  })

  it("keeps a failed save and requires an acknowledged transaction before send", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "not yet saved" })
    vi.mocked(f.transport.save).mockRejectedValueOnce(new Error("quota exceeded"))
    await expect(session.beginSend()).rejects.toThrow("quota exceeded")
    expect(session.getSnapshot()).toMatchObject({ draft: { text: "not yet saved" }, saved: false, error: "quota exceeded" })
    await session.flush()
    const sent = await session.beginSend()
    expect(f.stored().state).toBe("sending")
    await session.completeSend(sent)
    expect(session.getSnapshot().draft.text).toBe("")
    expect(f.stored().revision).toBeGreaterThan(sent.revision)
  })

  it("restores an interrupted send as uncertain and never sends it automatically", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "server may have accepted" })
    await session.beginSend()
    const recovered = new ComposerDraftSession("thread:a", f.transport)
    await recovered.load()
    expect(recovered.getSnapshot().draft.state).toBe("uncertain")
    await expect(recovered.beginSend()).rejects.toThrow()
    expect(recovered.getSnapshot().draft.text).toBe("server may have accepted")
    await recovered.resumeEditing()
    expect(recovered.getSnapshot().draft.state).toBe("editing")
  })

  it("keeps the original snapshot when deleting it fails", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "preserve on delete failure" })
    await session.flush()
    vi.mocked(f.transport.clear).mockRejectedValueOnce(new Error("disk unavailable"))
    await expect(session.discard()).rejects.toThrow("disk unavailable")
    expect(session.getSnapshot()).toMatchObject({ draft: { text: "preserve on delete failure" }, error: "disk unavailable" })
  })

  it("keeps the original new-conversation draft through migration and an interrupted send", async () => {
    const source = fixture("new:home")
    const destination = fixture("thread:new")
    const home = new ComposerDraftSession("new:home", source.transport)
    const thread = new ComposerDraftSession("thread:new", destination.transport)
    await home.load()
    home.update({ text: "first message", quotes: [{ id: "q", text: "context" }] })
    home.addFiles([new File(["original bytes"], "file.txt")], "file")
    await home.transferTo(thread)
    expect(source.stored().text).toBe("first message")
    expect(destination.stored().text).toBe("first message")
    expect(destination.blobs.size).toBe(1)
    const targetReceipt = await thread.beginSend()
    const sourceReceipt = await home.beginSend()
    const staleNativeProbe = new ComposerDraftSession("new:home", source.transport)
    await staleNativeProbe.load()
    expect(staleNativeProbe.getSnapshot().draft).toMatchObject({ state: "uncertain", text: "first message" })
    await thread.completeSend(targetReceipt)
    await home.completeSend(sourceReceipt)
    expect(source.stored().text).toBe("")
    expect(destination.stored().text).toBe("")
  })

  it("does not remove the source when destination storage fails during migration", async () => {
    const source = fixture("new:home")
    const destination = fixture("thread:new")
    const home = new ComposerDraftSession("new:home", source.transport)
    await home.load()
    home.update({ text: "not moved yet" })
    vi.mocked(destination.transport.save).mockRejectedValueOnce(new Error("disk full"))
    await expect(home.transferTo(new ComposerDraftSession("thread:new", destination.transport))).rejects.toThrow("disk full")
    expect(source.stored().text).toBe("not moved yet")
    expect(source.transport.clear).not.toHaveBeenCalled()
  })

  it("opens only the definitely refused planning send for editing and keeps attachment bytes", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "Compare the alternatives" })
    session.addFiles([new File(["evidence"], "evidence.txt")], "file")
    const first = composerDelivery(true)
    const sent = await session.beginSend(true)
    first.options.onPlanningRefused?.()
    await first.failed(session, sent)
    expect(f.stored()).toMatchObject({ text: "Compare the alternatives", state: "editing", planning_only: true })
    expect(f.blobs.size).toBe(1)
    const next = await session.beginSend(true)
    await first.failed(session, sent)
    expect(f.stored().state).toBe("sending")
    await composerDelivery(true).failed(session, next)
    expect(f.stored().state).toBe("uncertain")
    expect(f.transport.clear).not.toHaveBeenCalled()
  })

  it("does not clear a newer draft when an earlier send acknowledgement arrives", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "submitted" })
    const sent = await session.beginSend()
    session.update({ text: "newer input", state: "editing" })
    await session.completeSend(sent)
    await session.flush()
    expect(f.stored().text).toBe("newer input")
    expect(f.transport.clear).not.toHaveBeenCalled()
  })

  it("preserves the prior draft and exposes rejected attachment limits", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "keep existing" })
    await session.flush()
    session.addFiles(Array.from({ length: 33 }, (_, i) => new File(["x"], `file${i}.txt`)), "file")
    expect(session.getSnapshot()).toMatchObject({ draft: { text: "keep existing", files: [] }, error: expect.stringContaining("32 files") })
    expect(f.stored().files).toEqual([])
  })

  it("does not call an incomplete attachment restore saved or allow sending it", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.addFiles([new File(["long bytes"], "file.txt")], "file")
    await session.flush()
    vi.mocked(f.transport.file).mockResolvedValueOnce(new Blob(["short"]))
    const recovery = new ComposerDraftSession("thread:a", f.transport)
    await expect(recovery.load()).rejects.toThrow("completely")
    expect(recovery.getSnapshot()).toMatchObject({ loaded: false, saved: false })
  })

  it("requires an explicit version choice after a revision conflict", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "local version" })
    vi.mocked(f.transport.save).mockRejectedValueOnce(new ApiError("another window changed", 409, "draft_conflict"))
    await expect(session.flush()).rejects.toThrow()
    expect(session.getSnapshot()).toMatchObject({ conflict: true, draft: { text: "local version" } })
    await session.saveCurrentDraft()
    expect(f.stored().text).toBe("local version")
    session.update({ text: "discard only by explicit action" })
    await session.useStoredDraft()
    expect(session.getSnapshot().draft.text).toBe("local version")
  })

  it("does not erase input entered while an explicit delete is awaiting its acknowledgement", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "old draft" })
    await session.flush()
    let release!: () => void
    const blocked = new Promise<void>((done) => { release = done })
    const clear = f.transport.clear
    f.transport.clear = async (key, revision) => { await blocked; return clear(key, revision) }
    const deleting = session.discard()
    await new Promise((resolve) => setTimeout(resolve, 0))
    session.update({ text: "new input during delete" })
    release()
    await deleting
    await session.flush()
    expect(session.getSnapshot().draft.text).toBe("new input during delete")
    expect(f.stored().text).toBe("new input during delete")
  })

  it.each([true, false])("persists uploaded paths across reload when queued removal returns %s", async removed => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    const save = f.transport.save
    f.transport.save = (draft, files) => save(draft.from_steer_seq === 9 ? { ...draft, uploads: ["uploads/one.txt"] } : draft, files)
    const raw = formatQuotedMessage([{ text: "A", note: "question" }], "request")
    const imported = session.importQueuedDraft(raw, async () => removed, { steerSeq: 9 })
    if (removed) await imported
    else await expect(imported).rejects.toThrow("could not be removed")
    const reopened = new ComposerDraftSession("thread:a", f.transport)
    await reopened.load()
    const { draft } = reopened.getSnapshot()
    expect(draft.state).toBe(removed ? "editing" : "uncertain")
    expect(draft.files).toEqual([])
    expect(draft.text).toBe("request")
    expect(draft.uploads).toEqual(["uploads/one.txt"])
    expect(formatQuotedMessage(draft.quotes, draft.text)).toBe(raw)
  })

  it("binds the original steer even when its removal is uncertain", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    await expect(session.importQueuedDraft("pending", async () => false, { steerSeq: 9 }, true)).rejects.toThrow()
    const first = vi.mocked(f.transport.save).mock.calls[0][0]
    expect(first).toMatchObject({ from_steer_seq: 9, planning_only: true })
    expect(first).not.toHaveProperty("from_followup")
    expect(session.getSnapshot().draft).toMatchObject({ state: "uncertain", planning_only: true })
    await session.resumeEditing()
    await expect(session.beginSend()).rejects.toThrow()
  })

  it("includes the queue revision in the first save and keeps its planning scope", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    const source = { id: "pending", seq: 0 }
    const remove = vi.fn(async () => true)
    await session.importQueuedDraft("queued", remove, source, true)
    expect(f.transport.save).toHaveBeenCalledWith(expect.objectContaining({
      from_followup: source, planning_only: true, state: "editing",
    }), expect.any(Map))
    expect(remove).toHaveBeenCalledOnce()
    expect(session.getSnapshot().draft.planning_only).toBe(true)
    await expect(session.beginSend()).rejects.toThrow()
  })

  it("does not delete a queued source until its draft copy is durably saved", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    const remove = vi.fn(async () => true)
    vi.mocked(f.transport.save).mockRejectedValueOnce(new Error("disk full"))
    await expect(session.importQueuedDraft("queued input", remove)).rejects.toThrow("disk full")
    expect(remove).not.toHaveBeenCalled()
    await session.importQueuedDraft("queued input", async () => {
      expect(f.stored().text).toBe("queued input")
      expect(session.getSnapshot().draft.text).toBe("")
      return true
    })
    expect(session.getSnapshot().draft.text).toBe("queued input")
  })

  it("keeps both the saved copy and original queue when removal fails, without retrying", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    const remove = vi.fn(async () => false)
    await expect(session.importQueuedDraft("queued input", remove)).rejects.toThrow("could not be removed")
    expect(remove).toHaveBeenCalledOnce()
    expect(f.stored()).toMatchObject({ text: "queued input", state: "uncertain" })
    expect(session.getSnapshot()).toMatchObject({ draft: { text: "queued input", state: "uncertain" }, error: expect.stringContaining("queue") })
  })

  it("saves a file whose name contains header bytes and keeps the original name", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "分析文档" })
    const payload = new Uint8Array([0x50, 0x4b, 0x03, 0x04, 0x7f])
    session.addFiles([new File([payload], "FOFA_\u007fname.xlsx", { type: "application/octet-stream", lastModified: 9 })], "file")
    await session.flush()
    expect(f.stored().text).toBe("分析文档")
    expect(f.stored().files[0].name).toBe("FOFA_\u007fname.xlsx")
    const uploaded = [...f.blobs.values()][0]
    expect(uploaded.name).toBe("FOFA__name.xlsx")
    expect(session.getSnapshot().draft.files[0].file.name).toBe("FOFA_\u007fname.xlsx")
    expect(await new Promise<number[]>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve([...new Uint8Array(reader.result as ArrayBuffer)])
      reader.onerror = () => reject(reader.error)
      reader.readAsArrayBuffer(uploaded)
    })).toEqual([...payload])
  })

  it("reports a file that cannot be read and still deletes the draft", async () => {
    const f = fixture()
    const session = new ComposerDraftSession("thread:a", f.transport)
    await session.load()
    session.update({ text: "分析文档" })
    const realReader = globalThis.FileReader
    class BrokenReader {
      result: ArrayBuffer | null = null
      error = new DOMException("security scope")
      onload: (() => void) | null = null
      onerror: (() => void) | null = null
      readAsArrayBuffer() { queueMicrotask(() => this.onerror?.()) }
    }
    vi.stubGlobal("FileReader", BrokenReader)
    try {
      const file = new File([new Uint8Array([1, 2, 3])], "FOFA_Global_Crypto_Exchange.xlsx")
      session.addFiles([file], "file")
      await expect(session.flush()).rejects.toThrow(/could not be read|读不出来/)
      expect(vi.mocked(f.transport.save)).not.toHaveBeenCalled()
      expect(session.getSnapshot().draft.text).toBe("分析文档")
      expect(session.getSnapshot().draft.files).toHaveLength(1)
      await session.discard()
      expect(session.getSnapshot().draft).toMatchObject({ text: "", files: [] })
    } finally {
      vi.stubGlobal("FileReader", realReader)
    }
  })
})
