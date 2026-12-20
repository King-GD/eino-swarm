import { expect, it, vi } from "vitest"
import { hostKey, initialDestination, rememberShare, startShare } from "./incoming-share"
import type { RemoteLink } from "./link"
import { OpList, OpMeta, OpStart } from "./rpc"

const first = { fingerprint: "one", hostPub: "pub", ticket: "ticket", sessionID: "id", hubURL: "https://hub.invalid" }
const second = { ...first, fingerprint: "two" }
const item = { id: "1", text: "shared text" }

it("defaults to the saved PC/project, gives an explicit extension pick priority, and drops removed PCs", () => {
  const last = { host: hostKey(second), project: "p" }
  const explicit = { host: hostKey(first), project: "" }
  rememberShare(last)
  expect(initialDestination(item, [first, second], "one")).toEqual(last)
  expect(initialDestination({ ...item, destination: explicit }, [first, second], "two")).toEqual(explicit)
  expect(initialDestination(item, [first], "one")).toEqual(explicit)
  expect(initialDestination({ ...item, destination: last }, [first], "one")).toEqual(last)
  expect(hostKey({ ...second, gatewayOwnerID: "other" })).not.toBe(last.host)
})

it("starts once on the selected live PC and refuses a removed project, revoked link or restoring engine", async () => {
  const rpc = vi.fn(async ({ op }: { op: string }) => ({ ok: true, startup: "ready", projects: op === OpList ? [{ id: "p" }] : [] }))
  const link = { alive: () => true, webExecutionSupported: false, rpc } as unknown as RemoteLink
  const borrow = vi.fn(async () => link)
  await startShare(borrow, second, "p", item.text)
  expect(borrow).toHaveBeenCalledWith(second)
  expect(rpc).toHaveBeenLastCalledWith({ op: OpStart, project_id: "p", text: item.text })
  await expect(startShare(borrow, second, "deleted", item.text)).rejects.toThrow()
  borrow.mockResolvedValueOnce(link).mockRejectedValueOnce(new Error("revoked"))
  await expect(startShare(borrow, second, "p", item.text)).rejects.toThrow()
  rpc.mockResolvedValueOnce({ ok: true, startup: "restoring", projects: [] })
  await expect(startShare(borrow, second, "", item.text)).rejects.toThrow()
  expect(rpc).toHaveBeenLastCalledWith({ op: OpMeta })
  expect(rpc.mock.calls.filter(([req]) => req.op === OpStart)).toHaveLength(1)
})
