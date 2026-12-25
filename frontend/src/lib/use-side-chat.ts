import { useCallback, useLayoutEffect, useRef } from "react"

import { useVisibleDest } from "@/components/app/dest-rail"
import type { SelectedMessageRef } from "@/lib/selection"
import { useApp } from "@/store/app"
import { useSideChat } from "@/store/app-side-chat"

export function useSideChatScope(activeId: string | undefined) {
  const pane = useVisibleDest()
  const owner = pane === "scheduled" ? undefined : activeId
  const shown = useSideChat((s) => Boolean(owner && s.openIds[owner] && s.sessions[owner]))
  const button = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    useSideChat.getState().select(owner)
  }, [owner])

  const open = useCallback((options?: { question?: string; quote?: string; quoteSource?: SelectedMessageRef }) => {
    if (!owner || useApp.getState().activeId !== owner) return false
    return useSideChat.getState().open(owner, options)
  }, [owner])

  const close = useCallback(() => {
    if (owner) useSideChat.getState().close(owner)
    button.current?.focus()
  }, [owner])

  const toggle = owner ? { open: shown, buttonRef: button, toggle: () => shown ? close() : open() } : undefined
  const fromQuote = owner ? (quote: string, quoteSource?: SelectedMessageRef) => open({ quote, quoteSource }) : undefined
  const fromComposer = (question: string) => open(question ? { question } : undefined)
  return { owner, shown, toggle, fromQuote, fromComposer, close }
}
