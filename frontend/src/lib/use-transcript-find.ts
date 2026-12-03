import { useCallback, useEffect, useLayoutEffect, useRef, type RefObject } from "react"

import { FIND_IGNORE_ATTR, FIND_REPAINT_MS } from "./find"
import { applyFindHighlights, clearFindHighlights, scrollRangeIntoView } from "./find-dom"

export function useTranscriptFind({
  scrollerRef,
  loaded,
  threadId,
  query,
  index,
  onCount,
  unpin,
}: {
  scrollerRef: RefObject<HTMLDivElement | null>
  loaded: boolean
  threadId?: string
  query: string
  index: number
  onCount?: (total: number) => void
  unpin: () => void
}) {
  const scrolled = useRef("")
  const paint = useCallback(() => {
    const root = scrollerRef.current
    if (!root || !query.trim()) {
      clearFindHighlights()
      onCount?.(0)
      scrolled.current = ""
      return
    }

    const painted = applyFindHighlights(root, query, index)
    onCount?.(painted.total)
    if (!painted.current) {
      scrolled.current = ""
      return
    }

    const key = `${threadId}\0${query}\0${index}`
    if (scrolled.current !== key) {
      scrolled.current = key
      unpin()
      scrollRangeIntoView(root, painted.current)
    }
  }, [scrollerRef, threadId, query, index, onCount, unpin])

  // Query and index changes can reveal rows in this render.
  useLayoutEffect(() => {
    paint()
    return () => clearFindHighlights()
  }, [paint, loaded])

  // Disclosures and fetched history can change the visible DOM without a new
  // transcript block. Coalesce those changes with any streamed text updates.
  useEffect(() => {
    const root = scrollerRef.current
    if (!root || !query.trim()) return
    let timer: number | undefined
    const observer = new MutationObserver(() => {
      if (timer !== undefined) return
      timer = window.setTimeout(() => {
        timer = undefined
        paint()
      }, FIND_REPAINT_MS)
    })
    observer.observe(root, {
      subtree: true,
      childList: true,
      characterData: true,
      attributeFilter: [FIND_IGNORE_ATTR, "aria-hidden"],
    })
    return () => {
      observer.disconnect()
      window.clearTimeout(timer)
    }
  }, [scrollerRef, query, paint, loaded])
}
