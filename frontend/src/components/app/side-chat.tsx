import { InlineQuote } from "./inline-quote"
import { Eye, Square, X } from "lucide-react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"

import { ComposerSendButton } from "@/components/app/composer-send"
import { MemoMarkdown } from "@/components/app/markdown"
import { ModelPicker } from "@/components/app/model-picker"
import { ResizeHandle } from "@/components/app/resize-handle"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { chromeTypeClass, contentTypeClass } from "@/lib/chrome-type"
import { clearComposerPad, resizeComposerArea, syncComposerPad } from "@/lib/composer-chrome"
import { afterImeSettles, enterSendsMessage } from "@/lib/ime"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"
import { SIDE_CHAT_QUESTION_BYTES, sideChatQuestionTooLong, useSideChat } from "@/store/app-side-chat"

export function SideChat({ threadId, onClose }: { threadId: string; onClose: () => void }) {
  const t = useT()
  const session = useSideChat((s) => s.openIds[threadId] ? s.sessions[threadId] : undefined)
  const models = useApp((s) => s.models)
  const hideModels = useApp((s) => s.meta?.model_policy ? !s.meta.model_policy.configurable : s.meta?.product_mode === "fofa")
  const [width, setWidth] = useState(384)
  const [modelMenuOpen, setModelMenuOpen] = useState(false)
  const [draftOverflows, setDraftOverflows] = useState(false)
  const input = useRef<HTMLTextAreaElement>(null)
  const quoteRef = useRef<HTMLDivElement>(null)
  const dock = useRef<HTMLFormElement>(null)
  const log = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const settle = useRef<(() => void) | null>(null)
  useEffect(() => () => settle.current?.(), [])

  const focus = session?.focus
  useEffect(() => {
    if (focus) input.current?.focus({ preventScroll: true })
  }, [focus])
  const count = session?.exchanges.length
  const preview = session?.preview
  const pending = Boolean(session?.request)
  const question = session?.question ?? ""
  const visibleDraft = pending ? "" : question
  useEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight
  }, [count, pending, preview])

  useEffect(() => {
    if (pending || hideModels) setModelMenuOpen(false)
  }, [pending, hideModels])

  const hasSession = Boolean(session)
  const resizeArea = useCallback(() => {
    const quote = quoteRef.current?.firstElementChild
    if (input.current) input.current.style.textIndent = quote ? (quote.getBoundingClientRect().width + 6) + "px" : ""
    const capped = resizeComposerArea(input.current, { composing: composing.current })
    if (capped != null) setDraftOverflows(capped)
  }, [])
  useLayoutEffect(() => {
    if (!hasSession) return
    resizeArea()
  }, [hasSession, visibleDraft, session?.quote, resizeArea])

  useLayoutEffect(() => {
    const el = input.current
    if (!hasSession || !el || typeof ResizeObserver === "undefined") return
    let lastWidth = el.clientWidth
    const ro = new ResizeObserver(() => {
      if (el.clientWidth === lastWidth) return
      lastWidth = el.clientWidth
      resizeArea()
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [hasSession, resizeArea])

  useLayoutEffect(() => {
    const el = dock.current
    if (!hasSession || !el) return
    const apply = () => {
      const scroller = log.current
      const pinned = scroller ? scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 8 : false
      syncComposerPad(el, el.offsetHeight)
      if (scroller && pinned) scroller.scrollTop = scroller.scrollHeight
    }
    apply()
    if (typeof ResizeObserver === "undefined") {
      return () => clearComposerPad(el)
    }
    const ro = new ResizeObserver(apply)
    ro.observe(el)
    return () => {
      ro.disconnect()
      clearComposerPad(el)
    }
  }, [hasSession])

  if (!session) return null
  const tooLong = sideChatQuestionTooLong(session.question)
  const canSend = !pending && !tooLong && session.question.trim() !== ""
  const ask = () => {
    if (!canSend) return
    setModelMenuOpen(false)
    input.current?.focus({ preventScroll: true })
    void useSideChat.getState().ask()
  }

  return (
    <aside
      id="side-chat"
      aria-labelledby="side-chat-title"
      className="relative flex h-full max-w-[55%] min-w-0 shrink-0 flex-col border-l border-border bg-card"
      style={{ width }}
      onKeyDown={(event) => {
        // Radix dismisses the read-only hint during capture and consumes that Escape.
        if (event.key !== "Escape" || event.defaultPrevented || event.nativeEvent.isComposing || composing.current || modelMenuOpen) return
        event.stopPropagation()
        onClose()
      }}
    >
      <ResizeHandle width={width} onWidthChange={setWidth} edge="left" label={t("sideChat.resize")} min={260} max={720} />
      <div className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-3 py-2">
        <h2 id="side-chat-title" className="text-(length:--chrome-font-size) font-medium">{t("sideChat.title")}</h2>
        <Button type="button" variant="ghost" size="icon-sm" aria-label={t("sideChat.close")} onClick={onClose}>
          <X />
        </Button>
      </div>
      <div data-composer-stage="" data-slot="side-chat-stage" className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
        <div ref={log} role="log" aria-label={t("sideChat.messages")} className="thin-scrollbar min-h-0 flex-1 space-y-4 overflow-auto p-3 pb-composer text-(length:--chrome-font-size)">
          {session.exchanges.length === 0 && !pending ? (
            <div className="flex min-h-full items-center justify-center text-center">
              <p className="text-muted-foreground">{t("sideChat.intro")}</p>
            </div>
          ) : session.exchanges.map(({ question, answer }, index) => (
            <div key={index} className="space-y-2">
              <p className="ml-5 rounded-lg bg-muted px-3 py-2 wrap-anywhere whitespace-pre-wrap">
                <span className="sr-only">{t("sideChat.you")} </span>
                {question}
              </p>
              <SideAnswer text={answer} />
            </div>
          ))}
          {pending ? (
            <div className="space-y-2" aria-live="off">
              <p className="ml-5 rounded-lg bg-muted px-3 py-2 wrap-anywhere whitespace-pre-wrap">
                <span className="sr-only">{t("sideChat.you")} </span>
                {session.question.trim()}
              </p>
              {preview ? <SideAnswer text={preview} streaming /> : null}
            </div>
          ) : null}
        </div>
        <div data-slot="side-chat-composer" className="pointer-events-none absolute inset-x-0 bottom-0 z-10">
          <div aria-hidden className="composer-fade pointer-events-none absolute inset-x-0 bottom-full" />
          <div aria-hidden className="composer-slab pointer-events-none absolute inset-0" />
          <form
            ref={dock}
            data-slot="side-chat-dock"
            className="pointer-events-auto relative z-10 px-3 pb-3"
            onSubmit={(event) => {
              event.preventDefault()
              ask()
            }}
          >
            <div
              data-composer-box=""
              data-menu-open={modelMenuOpen ? "model" : undefined}
              className="relative rounded-[var(--composer-radius,1rem)] border border-[var(--composer-border,hsl(var(--border)))] bg-card bg-[image:var(--composer-rim,none)] [background-clip:var(--composer-clip,border-box)] [background-origin:border-box] shadow-sm transition-shadow [--tw-shadow-color:var(--composer-shadow)] focus-within:border-[var(--composer-border,hsl(var(--ring)))] focus-within:shadow-md data-[menu-open]:border-[var(--composer-border,hsl(var(--ring)))] data-[menu-open]:shadow-md"
            >
              <div className="relative overflow-hidden">
                {session.quote && <div ref={quoteRef} className={cn(contentTypeClass, "absolute left-4 top-3 w-[calc(100%-2rem)] pointer-events-none [&>span]:pointer-events-auto")}>
                  <InlineQuote side text={session.quote} remove={useSideChat.getState().clearQuote} />
                </div>}
                <Textarea
                  ref={input}
                  value={visibleDraft}
                  onScroll={event => {
                    if (quoteRef.current) quoteRef.current.style.transform = "translateY(-" + event.currentTarget.scrollTop + "px)"
                  }}
                  rows={1}
                  aria-label={t("sideChat.question")}
                  aria-invalid={tooLong || undefined}
                  aria-describedby={tooLong ? "side-chat-question-length" : undefined}
                  placeholder={t("sideChat.placeholder")}
                  maxLength={SIDE_CHAT_QUESTION_BYTES}
                  readOnly={pending}
                  className={cn(
                    contentTypeClass,
                    "px-4 py-3 max-h-[200px] min-h-[44px] overflow-y-auto rounded-none border-0 bg-transparent shadow-none focus-visible:ring-0",
                    draftOverflows ? "thin-scrollbar" : "composer-scroll-fit",
                  )}
                  onChange={(event) => useSideChat.getState().edit(event.target.value)}
                  onCompositionStart={() => {
                    settle.current?.()
                    composing.current = true
                  }}
                  onCompositionEnd={() => {
                    settle.current?.()
                    settle.current = afterImeSettles(() => {
                      composing.current = false
                      resizeArea()
                    })
                  }}
                  onKeyDown={(event) => {
                    if (!enterSendsMessage(event.nativeEvent, composing.current)) return
                    event.preventDefault()
                    ask()
                  }}
                />
              </div>
              {tooLong ? (
                <p id="side-chat-question-length" className="px-4 pb-1 text-(length:--chrome-font-size) text-destructive">
                  {t("sideChat.questionTooLong")}
                </p>
              ) : null}
              {session.error ? (
                <p role="alert" className="px-4 pb-1 wrap-anywhere text-(length:--chrome-font-size) text-destructive">
                  {session.error}
                </p>
              ) : null}
              <div className="composer-toolbar flex flex-nowrap items-center gap-1 px-2 pb-2">
                <TooltipProvider delayDuration={200}>
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Badge
                        variant="outline"
                        tabIndex={0}
                        data-slot="side-chat-readonly"
                        className={cn(
                          chromeTypeClass,
                          "h-[var(--wb-control)] shrink-0 gap-1.5 border-transparent px-2 text-[length:var(--chrome-font-size)] font-medium text-muted-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
                        )}
                      >
                        <Eye className="size-3.5 shrink-0" aria-hidden="true" />
                        <span data-slot="side-chat-readonly-label">{t("sideChat.readOnly")}</span>
                      </Badge>
                    </TooltipTrigger>
                    {/* Unmount on close so the exit animation cannot consume a second Escape. */}
                    <TooltipContent className="data-[state=closed]:hidden">
                      {t("sideChat.readOnlyHint")}
                    </TooltipContent>
                  </Tooltip>
                </TooltipProvider>
                <div className="wb-composer-actions flex min-w-0 flex-[1_1_min-content] items-center justify-end gap-1">
                  {hideModels ? null : (
                    <ModelPicker
                      open={modelMenuOpen}
                      onOpenChange={setModelMenuOpen}
                      models={models}
                      providerId={session.model?.provider_id}
                      model={session.model?.model}
                      onChange={useSideChat.getState().selectModel}
                      label={t("sideChat.model")}
                      defaultLabel={t("sideChat.followModel")}
                      disabled={pending}
                    />
                  )}
                  {pending ? (
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span role="status" data-slot="side-chat-status" className="truncate text-(length:--chrome-font-size) text-muted-foreground">
                        {t(preview ? "sideChat.streaming" : "sideChat.thinking")}
                      </span>
                      <Button
                        type="button"
                        variant="secondary"
                        size="icon"
                        className="size-8 shrink-0 rounded-full"
                        aria-label={t("sideChat.cancel")}
                        title={t("sideChat.cancel")}
                        onClick={useSideChat.getState().cancel}
                      >
                        <Square className="size-3.5 fill-current" />
                      </Button>
                    </div>
                  ) : (
                    <ComposerSendButton
                      type="submit"
                      label={t("sideChat.send")}
                      disabled={!canSend}
                      emptyDraft={!pending && !tooLong && session.question.trim() === ""}
                    />
                  )}
                </div>
              </div>
            </div>
          </form>
        </div>
      </div>
    </aside>
  )
}

function SideAnswer({ text, streaming }: { text: string; streaming?: boolean }) {
  const t = useT()
  return (
    <div className="wrap-anywhere">
      <span className="sr-only">{t("sideChat.title")} </span>
      <div className="md">
        <MemoMarkdown text={text} streaming={streaming} />
      </div>
    </div>
  )
}
