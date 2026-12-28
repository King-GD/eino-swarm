import { sha256 } from "@noble/hashes/sha2.js"
import { bytesToHex, utf8 } from "./bytes"
import type { GatewaySession } from "./gateway-account"
import { speechBinding } from "./speech-cache"
import type { SavedLink } from "./store"

const storageKey = "zwai.phone.dictation"
type Preferences = { enabled: boolean; computers: Record<string, string[]> }

function preferences(): Preferences {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || "{}")
    return { enabled: saved.enabled !== false, computers: saved.computers && typeof saved.computers === "object" ? saved.computers : {} }
  } catch { return { enabled: true, computers: {} } }
}

function account(session: GatewaySession | null) {
  return session ? bytesToHex(sha256(utf8(JSON.stringify([session.origin, session.user.id, session.device.id])))) : "paired"
}

export function inputPreference(pc: SavedLink | undefined, session: GatewaySession | null) {
  const { enabled, computers } = preferences()
  const rows = pc && computers[speechBinding(pc)]
  return { enabled, manual: Array.isArray(rows) && rows.includes(account(session)) }
}

export function writeInputPreference(pc: SavedLink | undefined, session: GatewaySession | null, change: { enabled: boolean } | { manual: boolean }) {
  const prefs = preferences()
  if ("enabled" in change) prefs.enabled = change.enabled
  else {
    if (!pc) return false
    const key = speechBinding(pc)
    const accounts = new Set<string>(Array.isArray(prefs.computers[key]) ? prefs.computers[key] : [])
    if (change.manual) accounts.add(account(session))
    else accounts.delete(account(session))
    if (accounts.size) prefs.computers[key] = [...accounts]
    else delete prefs.computers[key]
  }
  try { localStorage.setItem(storageKey, JSON.stringify(prefs)); return true }
  catch { return false }
}

export function pruneInputPreferences(pcs: SavedLink[]) {
  const prefs = preferences()
  const bindings = new Set(pcs.map(speechBinding))
  const obsolete = Object.keys(prefs.computers).filter(key => !bindings.has(key))
  if (!obsolete.length) return
  for (const key of obsolete) delete prefs.computers[key]
  try { localStorage.setItem(storageKey, JSON.stringify(prefs)) } catch { /* A new grant has a different binding. */ }
}
