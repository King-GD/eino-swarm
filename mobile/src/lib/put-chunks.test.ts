import { describe, expect, it } from "vitest"

import { chunkBytes, fullChunkFits, isVisionFile, putFrames, putName } from "./put-chunks"
import { stageFiles } from "./stage-files"

describe("put chunks", () => {
  it("keeps a full chunk under a pairlink frame", () => {
    expect(fullChunkFits()).toBe(true)
  })

  it("splits on the chunk size and round-trips the bytes", () => {
    const bytes = new Uint8Array([1, 2, 3, 4, 5])
    expect(chunkBytes(bytes, 2).map((p) => [...p])).toEqual([[1, 2], [3, 4], [5]])
    const frames = putFrames("up", "notes.txt", "text/plain", bytes)
    expect(frames).toHaveLength(1)
    expect(frames[0].part).toBe(1)
    expect(frames[0].parts).toBe(1)
    expect(frames[0].put_id).toBe("up")
    const joined = frames
      .map((f) => Uint8Array.from(atob(f.data ?? ""), (c) => c.charCodeAt(0)))
      .reduce((acc, part) => {
        const next = new Uint8Array(acc.length + part.length)
        next.set(acc)
        next.set(part, acc.length)
        return next
      }, new Uint8Array())
    expect([...joined]).toEqual([1, 2, 3, 4, 5])
  })

  it("uses the last path segment and does not treat a text name as an image", () => {
    expect(putName("dir/notes.txt", "text/plain")).toBe("notes.txt")
    expect(putName("..", "image/png")).toBe("image.png")
    expect(putName("", "text/plain")).toBe("upload")
    expect(isVisionFile({ name: "notes.txt", type: "text/plain" })).toBe(false)
    expect(isVisionFile({ name: "shot.png", type: "" })).toBe(true)
    expect(isVisionFile({ name: "notes.txt", type: "image/png" })).toBe(true)
  })

  it("preserves the selected file name when forming the upload", () => {
    expect(putName("dir/ note.txt ", "text/plain")).toBe(" note.txt ")
    expect(putName("   ", "text/plain")).toBe("upload")
    const longName = "a".repeat(254) + "📷.png"
    expect(putName(longName, "")).toBe(longName)
  })

  it("stages the exact two siblings under separate upload IDs", async () => {
    const names = [" note.txt ", "note.txt"]
    const files = names.map((name) => {
      const file = new File([name], name, { type: "text/plain" })
      Object.defineProperty(file, "arrayBuffer", { value: async () => new TextEncoder().encode(name).buffer })
      return file
    })
    const uploaded: { id?: string; name?: string; body: string }[] = []
    const ids = await stageFiles(async request => {
      uploaded.push({ id: request.put_id, name: request.name, body: atob(request.data ?? "") })
      return { v: 1, id: "frame", ok: true }
    }, files)
    expect(new Set(ids).size).toBe(2)
    expect(uploaded).toEqual(names.map((name, index) => ({ id: ids[index], name, body: name })))
  })

  it("classifies generic photos consistently with the paired PC", () => {
    for (const type of ["public.jpeg", "application/binary", "application/octet-stream", "binary/octet-stream", "application/x-octet-stream"]) {
      expect(isVisionFile({ name: "photo.JPEG", type })).toBe(true)
      expect(isVisionFile({ name: "photo.JPEG ", type })).toBe(false)
    }
    for (const type of ["text/plain", "application/pdf"]) {
      expect(isVisionFile({ name: "document.png", type })).toBe(false)
    }
  })
})
