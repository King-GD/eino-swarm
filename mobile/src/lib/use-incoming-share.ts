import { Capacitor } from "@capacitor/core"
import { useCallback, useEffect, useRef, useState } from "react"
import { hostKey, incoming, shareProjects, type Borrow, type Share, type ShareHost } from "./incoming-share"
import { usePhoneVisibility } from "./phone-visibility"
import type { ProjectView } from "./rpc"
import { linkLabel, type SavedLink } from "./store"

// Match a native queue item by id. Visibility, bridge events and StrictMode
// may all observe it before the user decides what to do with it.
export function useIncomingShare() {
  const [item, setItem] = useState<Share>()
  const generation = useRef(0)
  const read = useCallback(() => {
    const n = ++generation.current
    void incoming.peek().then(({ item }) => {
      if (n === generation.current && item?.text.trim()) setItem(current => current ?? item)
    }).catch(() => undefined)
  }, [])
  usePhoneVisibility(read)
  useEffect(() => {
    const handle = incoming.addListener("available", read).catch(() => undefined)
    read()
    return () => {
      generation.current++
      void handle.then(h => h?.remove())
    }
  }, [read])
  return { item, next: () => { setItem(undefined); read() } }
}

export function useShareCatalog(hosts: SavedLink[], active: string, projects: ProjectView[] | undefined, borrow: Borrow) {
  const ios = Capacitor.getPlatform() === "ios"
  const selected = hosts.find(h => h.fingerprint === active)
  const activeKey = selected ? hostKey(selected) : ""
  const names = JSON.stringify(hosts.map(h => ({ id: hostKey(h), name: linkLabel(h, hosts) })))
  const live = JSON.stringify(projects?.map(({ id, name }) => ({ id, name })))
  const current = useRef(hosts)
  current.current = hosts
  useEffect(() => {
    if (!ios) return
    let stopped = false
    const rows: ShareHost[] = JSON.parse(names)
    const publish = () => incoming.sync({ hosts: rows, active: activeKey }).catch(() => undefined)
    const activeRow = rows.find(h => h.id === activeKey)
    if (activeRow && live) activeRow.projects = JSON.parse(live)
    void publish()
    // Inactive machines use the same retained transports as the PC picker.
    for (const pc of current.current) {
      const row = rows.find(h => h.id === hostKey(pc))
      if (!row || row === activeRow) continue
      void Promise.resolve().then(() => borrow(pc)).then(shareProjects).then(list => {
        if (stopped) return
        row.projects = list
        return publish()
      }).catch(() => undefined)
    }
    return () => { stopped = true }
  }, [ios, names, activeKey, live, borrow])
  useEffect(() => () => {
    if (ios) void incoming.sync({ hosts: [], active: "" }).catch(() => undefined)
  }, [ios])
}
