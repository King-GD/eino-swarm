import { expect, it, vi } from "vitest"
import type { GatewaySession } from "./gateway-account"
import type { SavedLink } from "./store"
import { inputPreference, pruneInputPreferences, writeInputPreference } from "./phone-input-preferences"

const pc: SavedLink = { fingerprint: "pc-a", hostPub: "host", hubURL: "https://hub.test", ticket: "private-ticket", sessionID: "session" }
const session: GatewaySession = { origin: "https://gateway.test", token: "private-token", user: { id: "user", username: "name" },
  device: { id: "mobile", expires_at: "2099-01-01T00:00:00Z" } }

it("isolates the computer selection by grant and account, independently of the phone switch", () => {
  expect(inputPreference(pc, session)).toEqual({ enabled: true, manual: false })
  expect(writeInputPreference(undefined, session, { manual: true })).toBe(false)
  expect(writeInputPreference(pc, session, { manual: true })).toBe(true)
  expect(writeInputPreference(pc, session, { enabled: false })).toBe(true)
  expect(inputPreference(pc, session)).toEqual({ manual: true, enabled: false })
  for (const other of [{ ...pc, fingerprint: "other" }, { ...pc, ticket: "replacement" }]) {
    expect(inputPreference(other, session)).toEqual({ manual: false, enabled: false })
  }
  expect(inputPreference(pc, { ...session, user: { ...session.user, id: "other" } }).manual).toBe(false)
  expect(inputPreference(pc, null).manual).toBe(false)
  expect(writeInputPreference(pc, null, { manual: true })).toBe(true)
  expect(writeInputPreference(pc, session, { manual: false })).toBe(true)
  expect(inputPreference(pc, session).manual).toBe(false)
  expect(inputPreference(pc, null).manual).toBe(true)
  const raw = localStorage.getItem("zwai.phone.dictation")!
  expect(raw).not.toContain(session.origin)
  expect(raw).not.toContain(session.token)
  expect(raw).not.toContain(pc.ticket)
  pruneInputPreferences([])
  expect(inputPreference(pc, null)).toEqual({ manual: false, enabled: false })
})

it("reports a failed preference write and retains the previous choice", () => {
  writeInputPreference(pc, session, { manual: true })
  const save = vi.spyOn(localStorage, "setItem").mockImplementation(() => { throw new Error("storage") })
  try {
    expect(writeInputPreference(pc, session, { manual: false })).toBe(false)
    expect(inputPreference(pc, session).manual).toBe(true)
  } finally { save.mockRestore() }
})
