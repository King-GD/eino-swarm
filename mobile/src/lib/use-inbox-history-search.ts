import { useEffect, useMemo, useState } from "react"

import type { RemoteLink } from "./link"
import { OpSearchThreads, type ThreadSearchHit } from "./rpc"

const debounceMs = 250
const timeoutMs = 8_000

type Target = {
  link?: RemoteLink | null
  fingerprint: string
  dataGeneration?: number
  inboxRevision?: string
  connected: boolean
}

type SearchResult =
  | { status: "idle" | "pending" | "offline" | "unsupported" | "failed" }
  | { status: "done"; hits: ThreadSearchHit[] }

export function useInboxHistorySearch(query: string, { link, fingerprint, dataGeneration, inboxRevision, connected }: Target): SearchResult {
  const ready = connected && Boolean(link?.alive())
  // Rendering accepts only the result for this exact input and PC data
  // revision and generation, including when a previous result settles before cleanup.
  const scope = useMemo(() => ready && link && query ? { link, query, fingerprint, dataGeneration, inboxRevision } : undefined,
    [ready, link, query, fingerprint, dataGeneration, inboxRevision])
  const [settled, setSettled] = useState<{ scope: typeof scope; result: SearchResult }>()

  useEffect(() => {
    if (!scope) return
    const { link, query } = scope
    const controller = new AbortController()
    const run = async () => {
      let result: SearchResult
      try {
        const response = await link.rpc({ op: OpSearchThreads, query }, {
          signal: controller.signal,
          dropOnTimeout: false,
          timeoutMs,
        })
        if (response.ok && Array.isArray(response.search_hits)) result = { status: "done", hits: response.search_hits }
        else result = { status: response.code === "unknown_op" ? "unsupported" : "failed" }
      } catch {
        result = { status: "failed" }
      }
      if (!controller.signal.aborted) setSettled({ scope, result })
    }
    const timer = window.setTimeout(() => void run(), debounceMs)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [scope])

  if (!query) return { status: "idle" }
  if (!connected || (link && !ready)) return { status: "offline" }
  if (!scope) return { status: "idle" }
  return settled?.scope === scope ? settled.result : { status: "pending" }
}
