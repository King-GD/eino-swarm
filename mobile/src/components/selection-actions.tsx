import { translationFailureMessage } from "../../../frontend/src/lib/translation-failure"
import { GATEWAY_CAPABILITY_REFRESH_EVENT } from "@/lib/gateway-capabilities"
import { usePairedFeature } from "@/lib/paired-capabilities"
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react"
import { GitBranch, Languages, Loader2, MessageCircleMore, MessageSquarePlus, Square, Volume2, X } from "lucide-react"
import type { SelectionContext } from "../../../frontend/src/lib/selection-context"
import { selectionTranslationMode } from "../../../frontend/src/lib/selection-language"
import { speechPlayback } from "../../../frontend/src/lib/speech-media"
import { speechText } from "../../../frontend/src/lib/speech-text"
import { Button } from "@/components/ui/button"
import { getLocale, subscribeLocale, t } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { cancelPhoneSpeech, synthesizePhoneSpeech, usePhoneSpeech } from "@/lib/phone-speech"
import { nextRPCId, OpCancelTranslation, OpTranslateSelection, OpTranslationDelta, PROTOCOL_V } from "@/lib/rpc"
import { speechFailureMessage } from "./speech-capture"

const actionClass = "h-11 flex-1 gap-1 whitespace-nowrap rounded-lg px-1 text-xs"

export function SelectionActions({ text, context, threadId, link, providerID, onAdd, onDismiss, onExpand, onSideChat, onGraphCorrection }: {
  text: string
  context?: SelectionContext
  threadId: string
  providerID?: string
  link?: RemoteLink
  onAdd: () => void
  onSideChat?: () => void
  onGraphCorrection?: () => void
  onDismiss: () => void
  onExpand: () => void
}) {
  const locale = useSyncExternalStore(subscribeLocale, getLocale)
  const speech = usePhoneSpeech(providerID)
  useEffect(() => { window.dispatchEvent(new Event(GATEWAY_CAPABILITY_REFRESH_EVENT)) }, [])
  const playback = useSyncExternalStore(speechPlayback.subscribe, speechPlayback.getSnapshot, speechPlayback.getSnapshot)
  const speechKey = `phone-selection:${threadId}`
  const reading = playback.key === speechKey && playback.state !== "idle"
  const prose = useMemo(() => Boolean(speechText(text)), [text])
  const canRead = speech.outputReady && prose
  const translationAllowed = usePairedFeature(link, providerID, "translation")
  const translationMode = translationAllowed && link && threadId ? selectionTranslationMode(text, locale) : undefined
  const [translation, setTranslation] = useState<{ status: "loading" | "done" | "error"; text: string } | null>(null)
  const [readError, setReadError] = useState("")
  const request = useRef<AbortController | null>(null)
  const alive = useRef(true)

  useEffect(() => {
    alive.current = true
    const stop = () => {
      request.current?.abort()
      if (speechPlayback.getSnapshot().key === speechKey) speechPlayback.stop()
    }
    const visibility = () => { if (document.hidden) { stop(); onDismiss() } }
    document.addEventListener("visibilitychange", visibility)
    return () => {
      alive.current = false
      stop()
      document.removeEventListener("visibilitychange", visibility)
    }
    // Parent keys the panel by thread, text and context so repeated words cannot share a translation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [speechKey, link, providerID])

  useEffect(() => {
    if (!canRead && speechPlayback.getSnapshot().key === speechKey) speechPlayback.stop()
  }, [canRead, speechKey])

  const read = () => {
    setReadError("")
    if (reading) { speechPlayback.stop(); return }
    if (!canRead || !speech.snapshot) return
    cancelPhoneSpeech()
    void speechPlayback.play(speechKey, text, {
      chunkChars: speech.snapshot.limits.chunk_chars,
      synthesize: (part, signal, language) => synthesizePhoneSpeech(part, signal, providerID, language),
    }).catch((error) => { if (alive.current) setReadError(speechFailureMessage(error)) })
  }

  useLayoutEffect(() => {
    setTranslation(null)
    return () => request.current?.abort()
  }, [link, providerID, threadId, text, context?.before, context?.after, translationMode])

  const translate = () => {
    if (!translationMode || !link?.alive() || translation?.status === "loading") return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const id = nextRPCId()
    const cancel = () => {
      void link.rpc({ op: OpCancelTranslation, call_id: id }, { dropOnTimeout: false }).catch(() => {})
    }
    controller.signal.addEventListener("abort", cancel, { once: true })
    setTranslation({ status: "loading", text: "" })
    onExpand()
    void link.rpc({ id, op: OpTranslateSelection, translation_stream: true, thread_id: threadId, text, context, translation_mode: translationMode }, {
      signal: controller.signal, timeoutMs: 65000, dropOnTimeout: false,
      onTranslationDelta: (frame) => {
        if (controller.signal.aborted || request.current !== controller || !alive.current ||
          !frame.ok || frame.v !== PROTOCOL_V || frame.op !== OpTranslationDelta || frame.id !== id ||
          frame.thread_id !== threadId || frame.translation_mode !== translationMode) return
        const delta = frame.translation_delta
        if (!delta || typeof delta.text !== "string") return
        setTranslation(prev => prev?.status === "loading"
          ? { status: "loading", text: delta.replace ? delta.text : prev.text + delta.text } : prev)
      },
    }).then((response) => {
      if (controller.signal.aborted || !alive.current) return
      if (!response.ok || !response.translation?.trim()) {
        const message = response.ok ? t("translation.empty")
          : response.code === "unknown_op" ? t("selection.updatePC")
          : response.code === "selection_translation_too_long" ? t("selection.tooLong")
          : translationFailureMessage(t, response.code, response.translation_failure)
        setTranslation({ status: "error", text: message })
      } else if ((response.translation_mode ?? "zh") !== translationMode) {
        // Older PCs ignore translation_mode and return the Chinese-only result.
        setTranslation({ status: "error", text: t("selection.updatePC") })
      } else setTranslation({ status: "done", text: response.translation })
    }).catch((error: unknown) => {
      if (!controller.signal.aborted && alive.current) {
        cancel()
        setTranslation({ status: "error", text: t(error instanceof Error && error.message === "rpc timeout" ? "translation.pcTimeout" : "translation.engine") })
      }
    }).finally(() => {
      controller.signal.removeEventListener("abort", cancel)
      if (request.current === controller) request.current = null
    })
  }

  return <>
    <div role="toolbar" aria-label={t("selection.actions")} className="flex flex-wrap select-none items-center gap-0.5 p-1">
      <Button className={actionClass} onClick={onAdd}>
        <MessageSquarePlus aria-hidden className="size-4 shrink-0" />{t("quote.add")}
      </Button>
      {canRead ? <Button variant="ghost" className={actionClass} onClick={read}
        aria-label={t(reading ? "speech.stop" : "speech.read")} data-playback-state={reading ? playback.state : "idle"}>
        {reading && playback.state === "loading" ? <Loader2 aria-hidden className="size-4 animate-spin motion-reduce:animate-none" /> : reading ? <Square aria-hidden className="size-4" /> : <Volume2 aria-hidden className="size-4" />}
        {t(reading ? "thread.stop" : "speech.read")}
      </Button> : null}
      {translationMode ? <Button variant="ghost" className={actionClass} onClick={translate} disabled={translation?.status === "loading"}>
        {translation?.status === "loading" ? <Loader2 aria-hidden className="size-4 animate-spin motion-reduce:animate-none" /> : <Languages aria-hidden className="size-4" />}
        {t("selection.translate")}
      </Button> : null}
      {onSideChat ? <Button type="button" variant="ghost" className="size-11 shrink-0 rounded-lg px-0"
        aria-label={t("sideChat.quote")} title={t("sideChat.quote")} onClick={onSideChat}>
        <MessageCircleMore className="size-4" aria-hidden />
      </Button> : null}
      {onGraphCorrection ? <Button type="button" variant="ghost" className={actionClass}
        onClick={onGraphCorrection}>
        <GitBranch className="size-4 shrink-0" aria-hidden />{t("workRecords.correctSelection")}
      </Button> : null}
      <Button variant="ghost" className="size-11 shrink-0 rounded-lg px-0" aria-label={t("selection.close")} onClick={onDismiss}><X aria-hidden className="size-4" /></Button>
    </div>
    {readError ? <p role="alert" className="px-3 pb-2 text-sm text-destructive">{readError}</p> : null}
    {translation ? <section aria-label={t("selection.translation")} aria-live="polite" aria-busy={translation.status === "loading"}
      className="max-h-40 overflow-y-auto overscroll-contain border-t border-border px-3 py-2 text-sm leading-relaxed whitespace-pre-wrap break-words select-text">
      <p role={translation.status === "error" ? "alert" : undefined}>{translation.status === "loading" && !translation.text ? t("selection.translating") : translation.text}</p>
    </section> : null}
  </>
}
