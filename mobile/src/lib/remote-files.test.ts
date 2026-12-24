import { describe, expect, it, vi } from "vitest"

import type { RemoteLink } from "./link"
import { listWorkspaceFiles, listWorkspaceView, maxInlinePreviewBytes, maxPhoneFileBytes, previewKind, readWorkspaceFile } from "./remote-files"
import type { RemoteResponse } from "./rpc"

function link(responses: Partial<RemoteResponse>[]) {
  const rpc = vi.fn(async () => ({ v: 1, id: "", ok: true, ...responses.shift() } as RemoteResponse))
  return { path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn(), rpc } as RemoteLink & { rpc: typeof rpc }
}

describe("phone workspace files", () => {
  it("collects every page while preserving the PC workspace paths", async () => {
    const remote = link([
      { files: [{ path: "outputs", name: "outputs", size: 0, dir: true, modified: "", uploaded: false }], more: true, next: "1" },
      { files: [{ path: "outputs/report.md", name: "report.md", size: 4, dir: false, modified: "", uploaded: false }] },
    ])
    expect((await listWorkspaceFiles(remote, "t1")).map((f) => f.path)).toEqual(["outputs", "outputs/report.md"])
    expect(remote.rpc).toHaveBeenNthCalledWith(2, { op: "files", thread_id: "t1", cursor: "1" })
  })

  it("repeats the opened directory and the search on every page", async () => {
    const row = (path: string) => ({ path, name: path.split("/").at(-1)!, size: 1, dir: false, modified: "", uploaded: false })
    const remote = link([
      { files: [row("notes/a.md")], more: true, next: "1" },
      { files: [row("notes/b.md")] },
    ])
    expect((await listWorkspaceFiles(remote, "t1", "notes", "md")).map((file) => file.path)).toEqual([
      "notes/a.md", "notes/b.md",
    ])
    expect(remote.rpc).toHaveBeenNthCalledWith(1, {
      op: "files", thread_id: "t1", directory: "notes", text: "md",
    })
    expect(remote.rpc).toHaveBeenNthCalledWith(2, {
      op: "files", thread_id: "t1", directory: "notes", text: "md", cursor: "1",
    })
  })

  it("restarts an invalidated file listing at its first page within the original scope", async () => {
    const row = (name: string) => ({ path: `reports/${name}`, name, size: 1, dir: false, modified: "", uploaded: false })
    const view = { root: "project-root", isolated: false, has_project: true }
    const remote = link([
      { file_view: view, files: [row("deleted.md"), row("kept.md")], more: true, next: "before" },
      { ok: false, code: "file_listing_changed" },
      { file_view: view, files: [row("added.md"), row("kept.md")], more: true, next: "after" },
      { file_view: view, files: [row("later.md")] },
    ])
    const got = await listWorkspaceView(remote, "t1", "reports", "", { scope: "project" })
    expect(got.files.map((file) => file.name)).toEqual(["added.md", "kept.md", "later.md"])
    expect(remote.rpc).toHaveBeenNthCalledWith(3, {
      op: "files", thread_id: "t1", directory: "reports", cursor: undefined, text: undefined,
      file_scope: "project", file_root: view.root,
    })
  })

  it("reports a continuously changing listing without accumulating partial results", async () => {
    const first = { files: [], more: true, next: "continuation" }
    const changed = { ok: false, code: "file_listing_changed" }
    const remote = link([first, changed, first, changed, first, changed])
    await expect(listWorkspaceFiles(remote, "t1")).rejects.toMatchObject({ code: "file_listing_changed" })
    expect(remote.rpc).toHaveBeenCalledTimes(6)
  })

  it.each(["replacement", "missing revision", "new revision", "different root", "missing root", "gap", "stable"])(
    "checks identity before reporting progress on a second chunk: %s", async (scenario) => {
      const view = { root: "original", isolated: true, has_project: false }
      const common = { path: "item", name: "item", size: 4, mime: "text/plain", modified: "100" }
      const remote = link([
        { file_view: view, file_chunk: { ...common, modified: scenario === "new revision" ? undefined : "100",
          offset: 0, next_offset: 2, data: btoa("ab"), more: true } },
        { file_view: scenario === "missing root" ? undefined : { ...view, root: scenario === "different root" ? "other" : view.root },
          file_chunk: { ...common, modified: scenario === "missing revision" ? undefined : scenario === "replacement" ? "101" : "100",
            offset: scenario === "gap" ? 3 : 2, next_offset: 4, data: btoa("cd"), more: false } },
      ])
      const onProgress = vi.fn()
      const read = readWorkspaceFile(remote, "thread", "item", { signal: new AbortController().signal, onProgress })
      if (scenario === "stable") {
        expect(new TextDecoder().decode((await read).bytes)).toBe("abcd")
        expect(onProgress.mock.calls).toEqual([[2, 4], [4, 4]])
      } else {
        await expect(read).rejects.toThrow(/changed/)
        expect(onProgress.mock.calls).toEqual([[2, 4]])
      }
      expect(remote.rpc).toHaveBeenNthCalledWith(2, expect.objectContaining({ file_root: view.root }), expect.anything())
    },
  )

  it("does not deliver a download cancelled by the final progress handler", async () => {
    const controller = new AbortController()
    const remote = link([{ file_chunk: { path: "item", name: "item", size: 1, mime: "text/plain",
      offset: 0, next_offset: 1, data: btoa("x"), more: false } }])
    await expect(readWorkspaceFile(remote, "thread", "item", {
      signal: controller.signal, onProgress: () => controller.abort(),
    })).rejects.toMatchObject({ name: "AbortError" })
  })

  it("reassembles bounded chunks and rejects a stalled or oversized response", async () => {
    const remote = link([
      { file_chunk: { path: "a.txt", name: "a.txt", size: 5, mime: "text/plain", offset: 0,
        next_offset: 3, data: btoa("abc"), more: true } },
      { file_chunk: { path: "a.txt", name: "a.txt", size: 5, mime: "text/plain", offset: 3,
        next_offset: 5, data: btoa("de"), more: false } },
    ])
    const got = await readWorkspaceFile(remote, "t1", "a.txt")
    expect(new TextDecoder().decode(got.bytes)).toBe("abcde")
    expect(remote.rpc).toHaveBeenNthCalledWith(2, {
      op: "file_chunk", thread_id: "t1", file_path: "a.txt", before: 3,
    }, undefined)
    const stalled = link([{ file_chunk: { path: "a.txt", name: "a.txt", size: 2, mime: "text/plain",
      offset: 0, next_offset: 0, data: "", more: true } }])
    await expect(readWorkspaceFile(stalled, "t1", "a.txt")).rejects.toThrow(/no progress/)
    const huge = link([{ file_chunk: { path: "a.txt", name: "a.txt", size: 33 * 1024 * 1024,
      mime: "text/plain", offset: 0, next_offset: 0, data: "", more: true } }])
    await expect(readWorkspaceFile(huge, "t1", "a.txt")).rejects.toMatchObject({ code: "file_too_large" })
  })

  it.each(["image/png", "image/jpeg", "image/gif", "image/webp"])(
    "previews %s up to the phone transfer limit", (mime) => {
      expect(previewKind("image", mime, maxPhoneFileBytes)).toBe("image")
      expect(previewKind("image", mime, maxPhoneFileBytes + 1)).toBe("download")
    },
  )

  it("keeps large documents and SVG outside inline preview", () => {
    expect(previewKind("notes.md", "text/markdown", maxInlinePreviewBytes + 1)).toBe("download")
    expect(previewKind("image.svg", "image/svg+xml", maxInlinePreviewBytes + 1)).toBe("download")
    expect(previewKind("report.pdf", "application/pdf", maxInlinePreviewBytes + 1)).toBe("download")
  })

  it("previews audio up to the phone transfer limit without treating video as audio", () => {
    expect(previewKind("recording.WAV", "application/octet-stream", maxPhoneFileBytes)).toBe("audio")
    expect(previewKind("recording.WAV", "audio/wav", maxPhoneFileBytes + 1)).toBe("download")
    expect(previewKind("audio", "audio/mp4", 100)).toBe("audio")
    expect(previewKind("recording.m4a", "audio/m4a", 100)).toBe("audio")
    expect(previewKind("recording.M4A", "video/mp4", 100)).toBe("audio")
    expect(previewKind("recording.m4a", "application/mp4", 100)).toBe("audio")
    expect(previewKind("recording.m4a", "text/html", 100)).toBe("text")
    expect(previewKind("screen.mp4", "video/mp4", 100)).toBe("download")
  })

  it("recognizes DuckDB within the paired file limit", () => {
    const header = new TextEncoder().encode("12345678DUCK")
    expect(previewKind("orders.DUCKDB", "application/octet-stream", 10 << 20, header)).toBe("duckdb")
    expect(previewKind("orders.ddb", "application/octet-stream", maxPhoneFileBytes + 1, header)).toBe("download")
    expect(previewKind("orders.db", "application/octet-stream", 10, header.slice(0, 10))).toBe("download")
  })

  it("never renders agent HTML or SVG as same-origin markup", () => {
    expect(previewKind("index.html", "text/html", 10)).toBe("text")
    expect(previewKind("table.tsv", "application/octet-stream", 10)).toBe("text")
    expect(previewKind("notes.MDX", "application/octet-stream", 10)).toBe("text")
    expect(previewKind("image.svg", "image/svg+xml", 10)).toBe("text")
    expect(previewKind("photo.png", "image/png", 10)).toBe("image")
    expect(previewKind("report.pdf", "application/pdf", 10)).toBe("pdf")
    expect(previewKind("archive.zip", "application/zip", 10)).toBe("download")
    expect(previewKind("book.epub", "application/octet-stream", 10)).toBe("document")
    expect(previewKind("sheet.xlsx", "application/octet-stream", 10)).toBe("document")
    expect(previewKind("slides.pptx", "application/octet-stream", 10)).toBe("document")
    expect(previewKind("notes.docx", "application/octet-stream", 10)).toBe("document")
    expect(previewKind("notes.docx", "application/octet-stream", 8 * 1024 * 1024 + 1)).toBe("download")
  })
})
