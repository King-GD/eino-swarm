import { Capacitor, registerPlugin, type PluginListenerHandle } from "@capacitor/core"
import { sha256 } from "@noble/hashes/sha2.js"
import { bytesToHex, utf8 } from "./bytes"
import type { RemoteLink } from "./link"
import { pcWebSelection } from "./pc-web-execution"
import { OpList, OpMeta, OpStart, type ProjectView } from "./rpc"
import type { SavedLink } from "./store"

export type Destination = { host: string; project: string }
export type Share = { id: string; text: string; destination?: Destination }
export type ShareHost = { id: string; name: string; projects?: ProjectView[] }
export type Borrow = (pc: SavedLink) => Promise<RemoteLink>
export const incoming = registerPlugin<{
  peek(): Promise<{ item?: Share }>
  finish(options: { id: string; destination?: Destination }): Promise<void>
  sync(options: { hosts: ShareHost[]; active: string }): Promise<void>
  addListener(event: "available", callback: () => void): Promise<PluginListenerHandle>
}>("IncomingShare")

export const supportsSharing = () => Capacitor.isPluginAvailable("IncomingShare")

// Only a scoped identifier and display data cross into the iOS extension.
export function hostKey(h: SavedLink) {
  return bytesToHex(sha256(utf8(JSON.stringify([h.gatewayOrigin, h.gatewayOwnerID, h.gatewayHostID, h.fingerprint, h.hostPub]))))
}

const lastKey = "zwai.phone.share.destination"
export function rememberShare(destination: Destination) {
  try { localStorage.setItem(lastKey, JSON.stringify(destination)) } catch { /* optional preference */ }
}

export function initialDestination(item: Share, hosts: SavedLink[], active: string): Destination {
  // An explicit extension choice must never silently move to a different PC.
  if (item.destination) return item.destination
  let last: Destination | undefined
  try { last = JSON.parse(localStorage.getItem(lastKey) || "null") } catch { /* ignore invalid settings */ }
  if (last && typeof last.project === "string" && hosts.some(h => hostKey(h) === last?.host)) return last
  const pc = hosts.find(h => h.fingerprint === active) ?? hosts[0]
  return { host: pc ? hostKey(pc) : "", project: "" }
}

export async function shareProjects(link: RemoteLink) {
  const r = await link.rpc({ op: OpList })
  if (!r.ok) throw new Error("offline")
  return (r.projects ?? []).map(({ id, name }) => ({ id, name }))
}

export async function startShare(borrow: Borrow, pc: SavedLink, project: string, text: string) {
  const link = await borrow(pc)
  const meta = await link.rpc({ op: OpMeta })
  if (!meta.ok || meta.startup !== "ready") throw new Error("unavailable")
  link.webExecutionSupported = meta.web_execution_supported === true
  const selection = await pcWebSelection(link)
  if (project && !(await shareProjects(link)).some(p => p.id === project)) throw new Error("missing")
  // Revalidate the account and transport after all asynchronous reads.
  if (await borrow(pc) !== link || !link.alive()) throw new Error("offline")
  return link.rpc({ op: OpStart, text, project_id: project || undefined, ...selection })
}
