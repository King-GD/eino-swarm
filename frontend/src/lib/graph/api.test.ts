import { afterEach, expect, it, vi } from "vitest"
import { graphAPI } from "./api"

afterEach(() => { vi.unstubAllGlobals() })

it("validates the exact project snapshot and keeps object identity on a 304", async () => {
  const body = { owner_id: "one", revision: 4, subjects: [], links: [], todos: [] }
  const fetcher = vi.fn()
    .mockResolvedValueOnce(Response.json(body, { headers: { ETag: 'W/"sample"' } }))
    .mockResolvedValueOnce(new Response(null, { status: 304 }))
    .mockResolvedValueOnce(Response.json({ ...body, owner_id: "two" }))
    .mockResolvedValueOnce(new Response(null, { status: 304 }))
  vi.stubGlobal("fetch", fetcher)
  const first = await graphAPI.project("one")
  expect(await graphAPI.project("one", undefined, first)).toBe(first)
  expect(fetcher.mock.calls[1][1].headers["If-None-Match"]).toBe('W/"sample"')
  expect((await graphAPI.project("two", undefined, first)).owner_id).toBe("two")
  expect(fetcher.mock.calls[2][1].headers).toBeUndefined()
  await expect(graphAPI.project("one")).rejects.toMatchObject({ status: 304 })
})
