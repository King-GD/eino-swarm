import * as Dialog from "@radix-ui/react-dialog"
import { ArrowUp, Square, X } from "lucide-react"
import { memo, useEffect, useLayoutEffect, useRef, useState } from "react"

import { PhoneMarkdown } from "@/components/markdown"
import { Button } from "@/components/ui/button"
import { installAndroidBack } from "@/lib/android-back"
import { t } from "@/lib/i18n"
import { SIDE_CHAT_QUESTION_BYTES, sideChatQuestionTooLong, type useSideChat } from "@/lib/use-side-chat"

const SideAnswer = memo(PhoneMarkdown)

export function PhoneSideChat({ chat, ready, onDismissPreview }: {
  chat: ReturnType<typeof useSideChat>
  ready: boolean
  onDismissPreview?: () => void
}) {
  const { session, close, ask, cancel, edit, clearQuote } = chat
  const content = useRef<HTMLDivElement>(null)
  const log = useRef<HTMLDivElement>(null)
  const closeRef = useRef(close)
  const composing = useRef(false)
  const [keyboardInset, setKeyboardInset] = useState(0)
  const partial = session?.partial
  const exchangeCount = session?.exchanges.length

  closeRef.current = close
  // Keep the dialog mounted so Back returns to its draft, scroll and file trigger.
  useEffect(() => {
    if (onDismissPreview) return
    return installAndroidBack(() => { closeRef.current(); return true })
  }, [onDismissPreview])
  useLayoutEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight
  }, [partial, exchangeCount])
  useLayoutEffect(() => {
    const frame = content.current?.parentElement
    const viewport = window.visualViewport
    if (!frame || !viewport) return
    // iOS can shrink only the visual viewport when the keyboard opens.
    const measure = () => {
      const visibleBottom = viewport.offsetTop + viewport.height
      setKeyboardInset(viewport.scale === 1 ? Math.max(0, frame.getBoundingClientRect().bottom - visibleBottom) : 0)
    }
    measure()
    viewport.addEventListener("resize", measure)
    viewport.addEventListener("scroll", measure)
    window.addEventListener("resize", measure)
    return () => {
      viewport.removeEventListener("resize", measure)
      viewport.removeEventListener("scroll", measure)
      window.removeEventListener("resize", measure)
    }
  }, [])

  if (!session) return null
  const tooLong = sideChatQuestionTooLong(session.question)
  const canAsk = ready && !session.pending && Boolean(session.question.trim()) && !tooLong

  return (
    <Dialog.Content ref={content} aria-describedby={undefined}
      inert={Boolean(onDismissPreview)} aria-hidden={Boolean(onDismissPreview)}
      className="absolute inset-0 z-30 mx-auto flex min-h-0 min-w-0 max-w-lg flex-col overflow-hidden bg-background"
      style={{ bottom: keyboardInset || undefined, visibility: onDismissPreview ? "hidden" : undefined }}
      onInteractOutside={(event) => event.preventDefault()}
      onEscapeKeyDown={(event) => {
        if (event.isComposing || composing.current) event.preventDefault()
        else if (onDismissPreview) {
          event.preventDefault()
          onDismissPreview()
        }
      }}>
      <header className="flex min-h-12 shrink-0 items-center justify-between gap-2 border-b border-border px-3">
        <Dialog.Title className="min-w-0 truncate text-sm font-medium">{t("sideChat.title")}</Dialog.Title>
        <Dialog.Close asChild>
          <Button type="button" variant="ghost" className="size-11 shrink-0 px-0" aria-label={t("sideChat.close")}>
            <X className="size-5" aria-hidden />
          </Button>
        </Dialog.Close>
      </header>
      <div ref={log} role="log" aria-label={t("sideChat.messages")}
        className="min-h-0 min-w-0 flex-1 space-y-4 overflow-auto overscroll-contain px-3 py-3 text-base">
        {session.exchanges.map(({ question, answer }, index) => (
          <div key={index} className="space-y-2">
            <SideQuestion text={question} />
            <SideAnswer text={answer} className="text-base wrap-anywhere" />
          </div>
        ))}
        {session.pending ? <div className="space-y-2" aria-live="off">
          <SideQuestion text={session.question.trim()} />
          {partial ? (
            <div data-testid="side-chat-partial">
              <SideAnswer text={partial} className="text-base wrap-anywhere" streaming />
            </div>
          ) : null}
        </div> : null}
      </div>
      <form className="min-w-0 shrink-0 space-y-2 border-t border-border p-3" onSubmit={(event) => {
        event.preventDefault()
        if (canAsk) void ask()
      }}>
        {session.quote ? <div className="flex min-w-0 items-start gap-1 rounded-lg bg-muted px-2 py-1">
          <blockquote data-testid="side-chat-quote" className="max-h-20 min-w-0 flex-1 overflow-auto whitespace-pre-wrap wrap-anywhere py-1 text-sm text-muted-foreground">
            {session.quote}
          </blockquote>
          <Button type="button" variant="ghost" className="size-11 shrink-0 px-0" aria-label={t("sideChat.removeQuote")}
            disabled={session.pending} onClick={clearQuote}>
            <X className="size-4" aria-hidden />
          </Button>
        </div> : null}
        {session.error ? <p role="alert" className="wrap-anywhere text-sm text-destructive">{session.error}</p> : null}
        {tooLong ? <p id="side-chat-question-length" className="text-sm text-destructive">{t("sideChat.tooLong")}</p> : null}
        <div className="flex min-w-0 items-end gap-2">
          <textarea value={session.pending ? "" : session.question} readOnly={session.pending} rows={2}
            className="min-w-0 flex-1 resize-none rounded-lg border border-input bg-card px-3 py-2 text-base focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
            aria-label={t("sideChat.question")} placeholder={t("sideChat.question")} maxLength={SIDE_CHAT_QUESTION_BYTES}
            aria-invalid={tooLong || undefined} aria-describedby={tooLong ? "side-chat-question-length" : undefined}
            onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }}
            onChange={(event) => edit(event.target.value)} />
          {session.pending ? <Button type="button" variant="outline" className="size-11 shrink-0 px-0" aria-label={t("sideChat.cancel")} onClick={(event) => {
            // Cancel replaces this button with Submit before the click's default action.
            event.preventDefault()
            cancel()
          }}>
            <Square className="size-4" fill="currentColor" aria-hidden />
          </Button> : <Button type="submit" className="size-11 shrink-0 px-0" aria-label={t("sideChat.send")} disabled={!canAsk}>
            <ArrowUp className="size-5" aria-hidden />
          </Button>}
        </div>
        {session.pending ? <p role="status" className="text-xs text-muted-foreground">{t(partial ? "sideChat.streaming" : "sideChat.thinking")}</p> : null}
        {!ready && !session.error ? <p role="status" className="text-xs text-muted-foreground">{t("sideChat.waitingForPC")}</p> : null}
      </form>
    </Dialog.Content>
  )
}

function SideQuestion({ text }: { text: string }) {
  return <p className="ml-6 rounded-lg bg-muted px-3 py-2 whitespace-pre-wrap wrap-anywhere">
    <span className="sr-only">{t("sideChat.you")} </span>{text}
  </p>
}
