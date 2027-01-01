import { useCallback, useEffect, useLayoutEffect, useRef, type RefObject } from "react"

import { COMPOSER_STAGE_ATTR } from "./composer-chrome"
import { FIND_IGNORE_ATTR, FIND_REPAINT_MS } from "./find"
import { applyFindHighlights, clearFindHighlights, scrollRangeIntoView } from "./find-dom"

function pendingAskHost(transcript: HTMLElement) {
  return transcript.closest(`[${COMPOSER_STAGE_ATTR}]`)?.querySelector("[data-find-ask-host]")
}

export function useTranscriptFind({
  scrollerRef,
  loaded,
  threadId,
  query,
  index,
  onCount,
  unpin,
  onProgrammaticScroll,
}: {
  scrollerRef: RefObject<HTMLDivElement | null>
  loaded: boolean
  threadId?: string
  query: string
  index: number
  onCount?: (total: number) => void
  unpin: () => void
  onProgrammaticScroll?: (before: number, smoothTarget?: number) => void
}) {
  const scrolled = useRef<{ key: string; scroller: HTMLElement; root: HTMLElement } | null>(null)
  const paint = useCallback(() => {
    const root = scrollerRef.current
    if (!root || !query.trim()) {
      clearFindHighlights()
      onCount?.(0)
      scrolled.current = null
      return
    }

    const dock = pendingAskHost(root)?.querySelector<HTMLElement>("[data-find-ask-dock]")
    const questions = dock
      ? Array.from(dock.querySelectorAll<HTMLElement>("[data-find-ask-text]"), (text) => ({ root: text, scroller: dock }))
      : []
    const { current, total } = applyFindHighlights(root, query, index, questions)
    onCount?.(total)
    if (!current) {
      scrolled.current = null
      return
    }

    const key = `${threadId}\0${query}\0${index}`
    if (scrolled.current?.key !== key || scrolled.current.scroller !== current.scroller || scrolled.current.root !== current.root) {
      scrolled.current = { key, scroller: current.scroller, root: current.root }
      const before = current.scroller === root ? root.scrollTop : 0
      if (current.scroller === root) unpin()
      const smoothTarget = scrollRangeIntoView(current.scroller, current.range)
      if (current.scroller === root) onProgrammaticScroll?.(before, typeof smoothTarget === "number" ? smoothTarget : undefined)
    }
  }, [scrollerRef, threadId, query, index, onCount, unpin, onProgrammaticScroll])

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
    const options = {
      subtree: true,
      childList: true,
      characterData: true,
      attributeFilter: [FIND_IGNORE_ATTR, "aria-hidden"],
    }
    observer.observe(root, options)
    // Observe the stable pins container so ask arrivals and removals update Find.
    const host = pendingAskHost(root)
    if (host) observer.observe(host, options)
    return () => {
      observer.disconnect()
      window.clearTimeout(timer)
    }
  }, [scrollerRef, query, paint, loaded])
}
