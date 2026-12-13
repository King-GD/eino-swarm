import { describe, expect, it, vi } from "vitest"
import type { RemoteLink } from "./link"
import { workspaceMediaReader } from "./media-range"

const location = { scope: "project" as const, root: "project-view" }
const path = "results/中文朗读.m4a"
const fileSize = 48 * 1024 * 1024
const chunkSize = 36 * 1024

function fixture() {
  let modified = "original"
  const rpc = vi.fn(async ({ before }: { before: number }) => {
    const end = Math.min(fileSize, before + chunkSize)
    const data = new Uint8Array(end - before)
    for (let i = 0; i < data.length; i++) data[i] = (before + i) % 251
    return {
      ok: true,
      file_view: { root: location.root },
      file_chunk: {
        path, mime: "video/mp4", modified, size: fileSize, offset: before,
        next_offset: end, data: btoa(String.fromCharCode(...data)), more: end < fileSize,
      },
    }
  })
  const lifetime = new AbortController()
  const read = workspaceMediaReader({ rpc } as unknown as RemoteLink, "thread", path, location, "audio/mp4", lifetime.signal)
  return { read, rpc, lifetime, replace: () => { modified = "replacement" } }
}

describe("paired media byte ranges", () => {
  it("stops serving cached and new ranges when the preview ends", async () => {
    const { read, lifetime, rpc } = fixture()
    const { signal } = new AbortController()
    const probe = await read({ method: "GET", range: "bytes=0-1" }, signal)
    lifetime.abort()
    await expect(probe.body!.next()).rejects.toMatchObject({ name: "AbortError" })
    await expect(read({ method: "HEAD" }, signal)).rejects.toMatchObject({ name: "AbortError" })
    expect(rpc).toHaveBeenCalledOnce()
  })

  it("leaves the file unread until playback and serves WebKit's two-byte probe", async () => {
    const { read, rpc } = fixture()
    expect(rpc).not.toHaveBeenCalled()
    const probe = await read({ method: "GET", range: "bytes=0-1" }, new AbortController().signal)
    expect(probe).toMatchObject({
      status: 206,
      headers: { "Content-Type": "audio/mp4", "Content-Length": "2", "Content-Range": `bytes 0-1/${fileSize}` },
    })
    expect(await probe.body?.next()).toEqual({ done: false, value: Uint8Array.of(0, 1) })
    expect((await probe.body?.next())?.done).toBe(true)
    expect(rpc).toHaveBeenCalledTimes(1)
    expect(rpc.mock.calls[0][0]).toMatchObject({ file_scope: "project", file_root: location.root, file_path: path, before: 0 })
  })

  it("streams one chunk at a time and seeks to an arbitrary offset above 32 MiB", async () => {
    const { read, rpc } = fixture()
    const first = new AbortController()
    const result = await read({ method: "GET" }, first.signal)
    expect(result.headers["Content-Length"]).toBe(String(fileSize))
    expect((await result.body!.next()).value).toHaveLength(chunkSize)
    expect(rpc).toHaveBeenCalledTimes(1)
    expect((await result.body!.next()).value).toHaveLength(chunkSize)
    expect(rpc).toHaveBeenCalledTimes(2)
    first.abort()
    await expect(result.body!.next()).rejects.toMatchObject({ name: "AbortError" })

    const start = fileSize - 100
    const seek = await read({ method: "GET", range: `bytes=${start}-` }, new AbortController().signal)
    expect(rpc).toHaveBeenCalledTimes(2)
    const data = (await seek.body!.next()).value
    expect(data).toHaveLength(100)
    expect(data?.[0]).toBe(start % 251)
    expect(rpc.mock.calls.map(([request]) => request.before)).toEqual([0, chunkSize, start])
  })

  it("handles suffixes, unsatisfiable ranges, HEAD and a replaced same-size file", async () => {
    const { read, replace } = fixture()
    const { signal } = new AbortController()
    const invalid = await read({ method: "GET", range: `bytes=${fileSize}-` }, signal)
    expect(invalid).toMatchObject({ status: 416, headers: { "Content-Range": `bytes */${fileSize}` } })
    const head = await read({ method: "HEAD", range: "bytes=-5" }, signal)
    expect(head).toMatchObject({ status: 206, headers: { "Content-Length": "5" } })
    expect(head.body).toBeUndefined()
    replace()
    const response = await read({ method: "GET", range: "bytes=-5" }, signal)
    await expect(response.body!.next()).rejects.toThrow("changed during playback")
  })
})
