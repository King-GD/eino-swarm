import { useState } from "react"
import { Check, Copy, Pencil } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/input"
import { missingAttachmentData } from "@/lib/attachments"
import { copyText } from "@/lib/copy-text"
import type { DirectMessage } from "@/lib/direct-threads"
import { t } from "@/lib/i18n"
import { displayQuotedText, formatQuotedMessage, parseQuotedMessage } from "@/lib/quote"

const actionClass = "size-11 rounded-md px-0 text-muted-foreground active:bg-accent"

export function DirectInputActions({ text, onEdit, editDisabled }: {
  text: string
  onEdit?: () => void
  editDisabled: boolean
}) {
  const [copy, setCopy] = useState<"copied" | "failed">()
  return (
    <>
      <div className="flex items-center">
        {text ? (
          <Button type="button" variant="ghost" className={actionClass}
            aria-label={t(copy === "copied" ? "chat.messageCopied" : "chat.copyMessage")}
            onClick={() => { void copyText(displayQuotedText(text)).then((ok) => setCopy(ok ? "copied" : "failed")) }}>
            {copy === "copied" ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />}
          </Button>
        ) : null}
        {onEdit ? (
          <Button type="button" variant="ghost" className={actionClass} aria-label={t("editInput.title")}
            disabled={editDisabled} onClick={onEdit}>
            <Pencil className="size-4" aria-hidden />
          </Button>
        ) : null}
      </div>
      {copy === "failed" ? <p role="alert" className="text-xs text-destructive">{t("chat.copyMessageFailed")}</p> : null}
    </>
  )
}

export function DirectInputEditor({ message, disabled, onCancel, onSubmit }: {
  message: DirectMessage
  disabled: boolean
  onCancel: () => void
  onSubmit: (text: string) => Promise<void>
}) {
  const { quotes, body } = parseQuotedMessage(message.text)
  const [draft, setDraft] = useState(body)
  const [error, setError] = useState("")
  const replacement = formatQuotedMessage(quotes, draft)
  const missing = missingAttachmentData(message)
  const canSend = !disabled && !missing && Boolean(replacement || message.attachments?.length)

  return (
    <form className="ml-auto flex w-full max-w-md flex-col gap-2 rounded-2xl border border-border bg-secondary p-3"
      aria-label={t("editInput.title")}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || event.nativeEvent.isComposing) return
        event.stopPropagation()
        onCancel()
      }}
      onSubmit={(event) => {
        event.preventDefault()
        if (!canSend) return
        setError("")
        void onSubmit(replacement).catch((cause: Error) => setError(cause.message))
      }}>
      {quotes.map((quote, i) => (
        <div key={i} className="flex flex-col gap-0.5 text-xs text-muted-foreground">
          <p className="line-clamp-2 whitespace-pre-wrap wrap-break-word">
            {t("quote.selected")}: {quote.text}
          </p>
          {quote.note ? (
            <p className="whitespace-pre-wrap wrap-break-word text-foreground">
              <span className="text-muted-foreground">{t("quote.userComment")}: </span>{quote.note}
            </p>
          ) : null}
        </div>
      ))}
      {message.attachments?.length ? (
        <ul className="text-xs text-muted-foreground">
          {message.attachments.map((item, i) => <li key={i} className="truncate">{item.name}</li>)}
        </ul>
      ) : null}
      <Textarea aria-label={t("editInput.title")} className="min-h-20 text-base" rows={3} value={draft}
        onChange={(event) => setDraft(event.target.value)} />
      <p className="text-xs text-muted-foreground">{t(missing ? "chat.repeatAttachmentsMissing" : "chat.editRewind")}</p>
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="outline" className="min-h-11" onClick={onCancel}>{t("editInput.cancel")}</Button>
        <Button type="submit" className="min-h-11" disabled={!canSend}>{t("editInput.resend")}</Button>
      </div>
    </form>
  )
}
