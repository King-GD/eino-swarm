import { translationFailureMessage } from "@/lib/translation-failure"
import { selectionTranslationAvailable } from "@/lib/model-policy"
import { refreshCapabilities } from "@/lib/refresh-capabilities"
import { ArrowUp, GitBranch, Languages, Loader2, MessageSquare, MessageSquarePlus, Square, Volume2 } from "lucide-react"
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { ApiError, api } from "@/lib/api"
import { afterImeSettles, imeOwnsKey } from "@/lib/ime"
import {
  QUOTE_SELECTION_EVENT,
  menuPosition,
  nextMenuSelection,
  readTextSelection,
  type PageSelection,
  type SelectedMessageRef,
} from "@/lib/selection"
import { selectionTranslationMode } from "@/lib/selection-language"
import type { GraphCorrectionSourceDraft } from "@/lib/graph/corrections"
import { speechPlayback } from "@/lib/speech-media"
import { synthesizeSpeech } from "@/lib/speech-api"
import { speechFailureMessage } from "@/lib/speech-error"
import { useConversationSpeech } from "@/lib/use-conversation-speech"
import { speechText } from "@/lib/speech-text"
import { useT } from "@/lib/use-t"
import { TERMINAL_SELECTION_EVENT, type TerminalSelection } from "@/lib/terminal"
import { useApp } from "@/store/app"
import { toastError } from "@/store/toasts"

/** One playback owner for the selection menu. Leaving the menu stops it. */
export const selectionSpeechKey = "selection"

function sameRange(a?: Range, b?: Range): boolean {
  return !!a && !!b && a.startContainer === b.startContainer && a.startOffset === b.startOffset &&
    a.endContainer === b.endContainer && a.endOffset === b.endOffset
}

export const ACTIVE_HIGHLIGHT_KEY = "zwai-quote-active"

type SelectionTranslation = { status: "loading" | "done" | "error"; text: string; error?: string }

function paintActiveHighlight(range: Range | null) {
  if (typeof CSS === "undefined" || !("highlights" in CSS)) return
  const registry = (CSS as unknown as { highlights?: Map<string, unknown> }).highlights
  if (!registry) return
  if (!range || typeof Highlight === "undefined") {
    registry.delete(ACTIVE_HIGHLIGHT_KEY)
    return
  }
  try {
    registry.set(ACTIVE_HIGHLIGHT_KEY, new Highlight(range))
  } catch {
    registry.delete(ACTIVE_HIGHLIGHT_KEY)
  }
}

/** Offers quote actions after a selection inside a quote source settles.
 *  Choosing Add to chat replaces the toolbar with a compact pill right over
 *  the selection so the user can type an optional comment and press Enter. */
export function SelectionMenu({
  threadId,
  onAdd,
  onAsk,
  onGraphCorrection,
}: {
  threadId?: string
  onAdd: (text: string, note?: string) => void
  onAsk?: (text: string, source?: SelectedMessageRef) => void
  onGraphCorrection?: (source: GraphCorrectionSourceDraft) => void
}) {
  const t = useT()
  const { snapshot: speech, conversation, providerId } = useConversationSpeech(threadId)
  const playback = useSyncExternalStore(speechPlayback.subscribe, speechPlayback.getSnapshot)
  const [active, setActive] = useState<PageSelection | null>(null)
  const [clearSelection, setClearSelection] = useState<(() => void) | null>(null)
  const [translation, setTranslation] = useState<SelectionTranslation | null>(null)
  const [annotating, setAnnotating] = useState(false)
  const [noteDraft, setNoteDraft] = useState("")
  const annotatingRef = useRef(false)
  const noteDraftRef = useRef("")
  const savedRangeRef = useRef<Range | null>(null)
  const noteInputRef = useRef<HTMLTextAreaElement>(null)
  const [multiline, setMultiline] = useState(false)
  const composingRef = useRef(false)
  const imeEscape = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)
  const translateAbort = useRef<AbortController | null>(null)
  const menu = useRef<HTMLDivElement>(null)
  annotatingRef.current = annotating
  noteDraftRef.current = noteDraft
  const canAsk = Boolean(onAsk && !clearSelection)
  const graphSource = !clearSelection && active?.graphSource?.threadId === threadId ? active?.graphSource : undefined
  const selectionText = active?.text ?? ""
  const translationText = active?.translationText ?? selectionText
  const prose = useMemo(() => speechText(selectionText), [selectionText])
  const canRead = Boolean(speech?.output.enabled && speech.output.ready && prose)
  const translationAllowed = useApp(s => selectionTranslationAvailable(s.meta?.model_policy, s.threads.find(th => th.id === threadId)?.provider_id || s.meta?.default_provider))
  useEffect(() => { if (active) void refreshCapabilities().catch(() => undefined) }, [Boolean(active)])
  const translationMode = translationAllowed && threadId ? selectionTranslationMode(translationText, t.locale) : undefined
  const reading = playback.key === selectionSpeechKey && playback.state !== "idle"

  useEffect(() => {
    let pressed = false
    let downRange: Range | undefined
    let settledRange: Range | undefined
    const selectedRange = () => {
      const sel = window.getSelection()
      if (sel?.rangeCount && !sel.isCollapsed) return sel.getRangeAt(0)
    }
    let dismissedClick = false
    let terminal: TerminalSelection | null = null

    const fromEventTarget = (target: EventTarget | null) =>
      target instanceof Element && target.closest("[data-testid=selection-menu]")

    const apply = (clearIfEmpty: boolean) => {
      const live = terminal?.selection ?? readTextSelection()
      settledRange = live && !terminal ? selectedRange()?.cloneRange() : undefined
      if (live) {
        document.dispatchEvent(new Event(QUOTE_SELECTION_EVENT))
      }
      setActive((current) => nextMenuSelection(current, live, clearIfEmpty))
    }

    const onMouseDown = (event: MouseEvent) => {
      if (event.button !== 0 || fromEventTarget(event.target)) return
      if (annotatingRef.current && noteDraftRef.current.trim()) return
      pressed = true
      dismissedClick = false
      downRange = selectedRange()?.cloneRange()
    }
    const onMouseUp = (event: MouseEvent) => {
      if (event.button !== 0) return
      pressed = false
      if (fromEventTarget(event.target)) return
      if (annotatingRef.current) {
        if (noteDraftRef.current.trim()) return
        paintActiveHighlight(null)
        savedRangeRef.current = null
        setAnnotating(false)
        setNoteDraft("")
      }
      const insideTerminal = Boolean(
        terminal && event.target instanceof Node && terminal.source.contains(event.target),
      )
      if (terminal && !insideTerminal) {
        terminal = null
        setClearSelection(null)
      }
      // A single click that does not paint a new range is leaving the
      // selection. Chromium still reports the old range at mouseup, then
      // collapses it. The later selectionchange must not restore the menu:
      // the same event is how streaming keeps a snapshot.
      if (!insideTerminal && event.detail === 1 && sameRange(selectedRange(), downRange)) {
        dismissedClick = true
        setActive(null)
        return
      }
      dismissedClick = false
      apply(true)
    }
    const onSelectionChange = () => {
      // While the pointer is down the range is still being painted; wait.
      // A click that did not paint a new range already dismissed the menu.
      // A queued selectionchange for the same range can arrive after
      // streaming has already appended more prose around the selection.
      if (pressed || dismissedClick || annotatingRef.current || sameRange(selectedRange(), settledRange)) return
      apply(false)
    }
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        const owned = imeEscape.current || imeOwnsKey(event, composingRef.current)
        imeEscape.current = false
        if (owned) return
        hide()
        return
      }
      if (!fromEventTarget(event.target) && !annotatingRef.current) apply(true)
    }
    const hide = () => {
      if (speechPlayback.getSnapshot().key === selectionSpeechKey) speechPlayback.stop()
      translateAbort.current?.abort()
      paintActiveHighlight(null)
      savedRangeRef.current = null
      terminal = null
      settledRange = undefined
      dismissedClick = false
      setAnnotating(false)
      setNoteDraft("")
      setClearSelection(null)
      setActive(null)
    }
    const onTerminalSelection = (event: Event) => {
      const next = (event as CustomEvent<TerminalSelection>).detail
      if (!next.selection) {
        if (terminal?.source === next.source) hide()
        return
      }
      window.getSelection()?.removeAllRanges()
      terminal = next
      setClearSelection(() => () => {
        hide()
        next.clear()
      })
      if (!pressed) apply(true)
    }
    const onUserPan = (event: Event) => {
      if (fromEventTarget(event.target) || annotatingRef.current) return
      hide()
    }
    // Streaming output may scroll a different pane. Keep the settled snapshot;
    // wheel/touch gestures below already dismiss deliberate user movement.
    const onScroll = (event: Event) => {
      if (terminal || pressed || dismissedClick || annotatingRef.current || fromEventTarget(event.target)) return
      const range = selectedRange()
      if (!range?.getBoundingClientRect || !sameRange(range, settledRange)) return
      // A scroll can move the anchor, but appended tokens must not change
      // the context that was captured when the reader selected the word.
      const rect = range.getBoundingClientRect()
      setActive(current => current && { ...current, rect })
    }

    const onResize = () => {
      if (!annotatingRef.current) return hide()
      const range = savedRangeRef.current
      const rect = range?.commonAncestorContainer.isConnected && range.getBoundingClientRect?.()
      setActive(current => current && {
        ...current,
        rect: rect && (rect.width || rect.height) ? rect : current.rect,
      })
    }

    document.addEventListener("mousedown", onMouseDown)
    document.addEventListener("mouseup", onMouseUp)
    document.addEventListener("selectionchange", onSelectionChange)
    document.addEventListener("keyup", onKeyUp)
    document.addEventListener("scroll", onScroll, true)
    document.addEventListener("wheel", onUserPan, { capture: true, passive: true })
    document.addEventListener("touchmove", onUserPan, { capture: true, passive: true })
    window.addEventListener("resize", onResize)
    document.addEventListener(TERMINAL_SELECTION_EVENT, onTerminalSelection)
    return () => {
      paintActiveHighlight(null)
      document.removeEventListener("mousedown", onMouseDown)
      document.removeEventListener("mouseup", onMouseUp)
      document.removeEventListener("selectionchange", onSelectionChange)
      document.removeEventListener("keyup", onKeyUp)
      document.removeEventListener("scroll", onScroll, true)
      document.removeEventListener("wheel", onUserPan, true)
      document.removeEventListener("touchmove", onUserPan, true)
      window.removeEventListener("resize", onResize)
      document.removeEventListener(TERMINAL_SELECTION_EVENT, onTerminalSelection)
    }
  }, [])

  // Identical text can have a different meaning at a different occurrence.
  useLayoutEffect(() => {
    setTranslation(null)
    return () => translateAbort.current?.abort()
  }, [translationText, active?.context?.before, active?.context?.after, threadId, providerId, translationMode])

  useLayoutEffect(() => {
    setAnnotating(false)
    setNoteDraft("")
    setMultiline(false)
    paintActiveHighlight(null)
    savedRangeRef.current = null
  }, [selectionText, active?.context?.before, active?.context?.after, threadId])

  useEffect(() => {
    if (annotating) {
      paintActiveHighlight(savedRangeRef.current)
      noteInputRef.current?.focus()
    } else {
      composingRef.current = false
      imeEscape.current = false
      setMultiline(false)
      paintActiveHighlight(null)
    }
  }, [annotating])

  useLayoutEffect(() => {
    const el = noteInputRef.current
    if (!annotating || !el) return
    el.style.height = "auto"
    const nextH = Math.min(el.scrollHeight + el.offsetHeight - el.clientHeight, 96)
    el.style.height = `${nextH}px`
    setMultiline(nextH > 30 || noteDraft.includes("\n"))
  }, [annotating, noteDraft])

  useEffect(() => () => {
    cancelIme.current?.()
    paintActiveHighlight(null)
  }, [])

  useEffect(() => () => {
    if (speechPlayback.getSnapshot().key === selectionSpeechKey) speechPlayback.stop()
  }, [selectionText, providerId])

  useEffect(() => {
    const hidden = () => {
      if (document.hidden && speechPlayback.getSnapshot().key === selectionSpeechKey) speechPlayback.stop()
    }
    document.addEventListener("visibilitychange", hidden)
    return () => document.removeEventListener("visibilitychange", hidden)
  }, [])

  useEffect(() => {
    if (!canRead && speechPlayback.getSnapshot().key === selectionSpeechKey) speechPlayback.stop()
  }, [canRead])

  useLayoutEffect(() => {
    const el = menu.current
    if (!active || !el) return
    const { left, top, place } = menuPosition(active.rect, windowViewport(), el.offsetWidth, el.offsetHeight)
    el.style.left = `${left}px`
    el.style.top = `${top}px`
    el.style.transform = place === "above" ? "translate(-50%, -100%)" : "translate(-50%, 0)"
  }, [active, annotating, multiline, canAsk, canRead, translationMode, onGraphCorrection, t.locale, translation?.status, translation?.text])

  if (!active) return null
  const choose = (action: (text: string) => void) => {
    if (speechPlayback.getSnapshot().key === selectionSpeechKey) speechPlayback.stop()
    translateAbort.current?.abort()
    paintActiveHighlight(null)
    savedRangeRef.current = null
    clearSelection?.()
    window.getSelection()?.removeAllRanges()
    setAnnotating(false)
    setNoteDraft("")
    setActive(null)
    action(active.text)
  }
  const beginAnnotate = () => {
    const sel = window.getSelection()
    savedRangeRef.current = sel && sel.rangeCount > 0 ? sel.getRangeAt(0).cloneRange() : null
    setTranslation(null)
    setAnnotating(true)
  }
  const commitAnnotation = () => {
    const note = noteDraft
    choose((text) => onAdd(text, note))
  }
  const read = () => {
    if (!speech || !canRead) return
    if (reading) {
      speechPlayback.stop()
      return
    }
    void speechPlayback.play(selectionSpeechKey, active.text, {
      chunkChars: speech.limits.chunk_chars,
      synthesize: (part, signal, language) => synthesizeSpeech(part, signal, speech.limits.output_bytes, conversation, language),
    }).catch((error: unknown) => {
      const message = speechFailureMessage(error, t)
      if (message) toastError(message, { title: t("speech.output") })
    })
  }
  const translate = () => {
    if (!threadId || !translationMode || translation?.status === "loading") return
    translateAbort.current?.abort()
    const controller = new AbortController()
    translateAbort.current = controller
    setTranslation({ status: "loading", text: "" })
    void api.translateSelection(threadId, {
      text: translationText, context: active.context, translation_mode: translationMode,
    }, controller.signal, (text) => {
      if (!controller.signal.aborted) setTranslation({ status: "loading", text })
    }).then(
      (result) => {
        if (controller.signal.aborted) return
        if (!result.text.trim()) {
          setTranslation({ status: "error", text: "", error: t("translation.empty") })
          return
        }
        setTranslation({ status: "done", text: result.text })
      },
      (error: unknown) => {
        if (controller.signal.aborted) return
        const message = error instanceof ApiError
          ? error.code === "selection_translation_too_long" ? t("selection.translateTooLong")
            : translationFailureMessage(t, error.code, error.details?.translation_failure)
          : t("translation.engine")
        setTranslation({
          status: "error",
          text: "",
          error: message,
        })
      },
    )
  }
  const readLabel = reading ? t("speech.stopReading") : t("speech.read")

  return (
    <div
      ref={menu}
      data-testid="selection-menu"
      role={annotating ? "dialog" : "menu"}
      aria-label={t("selection.menu")}
      className={
        annotating
          ? `fixed z-50 flex w-[min(22rem,calc(100vw-1.5rem))] gap-2 border border-border/90 bg-popover py-1.5 pl-4 pr-1.5 text-popover-foreground shadow-lg ${multiline ? "items-end rounded-2xl" : "items-center rounded-full"}`
          : "fixed z-50 flex max-h-[calc(100vh-1rem)] w-max max-w-[calc(100vw-1rem)] flex-col overflow-auto overscroll-contain rounded-xl border border-border bg-popover p-0.5 text-popover-foreground shadow-md"
      }
    >
      {annotating ? (
        <>
          <Textarea
            ref={noteInputRef}
            rows={1}
            data-testid="selection-note-input"
            aria-label={t("selection.annotatePlaceholder")}
            placeholder={t("selection.annotatePlaceholder")}
            value={noteDraft}
            className="max-h-24 min-h-6 min-w-0 flex-1 overflow-y-auto border-transparent bg-transparent px-0 py-px text-sm leading-6 text-foreground shadow-none placeholder:text-muted-foreground/70"
            onChange={(e) => setNoteDraft(e.target.value)}
            onCompositionStart={() => {
              cancelIme.current?.()
              composingRef.current = true
            }}
            onCompositionEnd={() => {
              cancelIme.current?.()
              cancelIme.current = afterImeSettles(() => {
                composingRef.current = false
                cancelIme.current = null
              })
            }}
            onKeyDown={(e) => {
              const owned = imeOwnsKey(e.nativeEvent, composingRef.current)
              if (e.key === "Escape" || e.code === "Escape") imeEscape.current = owned
              if (owned) return
              if (e.key === "Escape") {
                e.preventDefault()
                e.stopPropagation()
                paintActiveHighlight(null)
                savedRangeRef.current = null
                setAnnotating(false)
                setNoteDraft("")
                setActive(null)
                return
              }
              if (e.key === "Enter" && !e.shiftKey && !e.altKey) {
                e.preventDefault()
                commitAnnotation()
              }
            }}
          />
          <Button
            type="button"
            size="icon"
            data-testid="selection-note-confirm"
            aria-label={t("selection.annotateConfirm")}
            className="size-8 cursor-pointer rounded-full bg-foreground text-background hover:bg-foreground/90"
            onClick={commitAnnotation}
          >
            <ArrowUp className="size-4" />
          </Button>
        </>
      ) : (
        <>
          <div className="flex shrink-0 flex-wrap">
            <Button
              role="menuitem"
              variant="ghost"
              size="sm"
              onMouseDown={(event) => event.preventDefault()}
              onClick={beginAnnotate}
            >
              <MessageSquarePlus />
              {t("selection.add")}
            </Button>
            {graphSource && onGraphCorrection ? (
              <Button role="menuitem" variant="ghost" size="sm" onMouseDown={(event) => event.preventDefault()}
                onClick={() => choose(() => onGraphCorrection(graphSource))}>
                <GitBranch />
                {t("graph.correctionOpen")}
              </Button>
            ) : null}
            {onAsk && canAsk ? (
              <Button
                role="menuitem"
                variant="ghost"
                size="sm"
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => choose((text) => onAsk(text, graphSource && { turn_id: graphSource.turnId, seq: graphSource.seq }))}
              >
                <MessageSquare />
                {t("selection.sideChat")}
              </Button>
            ) : null}
            {canRead ? (
              <Button
                role="menuitem"
                variant="ghost"
                size="sm"
                aria-label={readLabel}
                onMouseDown={(event) => event.preventDefault()}
                onClick={read}
              >
                {reading && playback.state === "loading" ? <Loader2 className="animate-spin" /> : reading ? <Square className="fill-current" /> : <Volume2 />}
                {readLabel}
              </Button>
            ) : null}
            {translationMode ? (
              <Button
                role="menuitem"
                variant="ghost"
                size="sm"
                aria-busy={translation?.status === "loading"}
                disabled={translation?.status === "loading"}
                onMouseDown={(event) => event.preventDefault()}
                onClick={translate}
              >
                {translation?.status === "loading" ? <Loader2 className="animate-spin" /> : <Languages />}
                {t("selection.translate")}
              </Button>
            ) : null}
          </div>
          {translation ? (
            <div
              role="status"
              aria-live="polite"
              aria-label={t("selection.translation")}
              aria-busy={translation.status === "loading"}
              className="max-h-[min(45vh,26rem)] w-md min-w-full max-w-full overflow-auto overscroll-contain border-t border-border px-3 py-2 text-sm leading-relaxed whitespace-pre-wrap wrap-anywhere"
            >
              {translation.status === "loading" && !translation.text ? t("selection.translating")
                : translation.status === "error" ? <span className="text-destructive">{translation.error}</span>
                : translation.text}
            </div>
          ) : null}
        </>
      )}
    </div>
  )
}

function windowViewport() {
  return { width: window.innerWidth, height: window.innerHeight }
}
