import { MemoMarkdown } from "./markdown"
import { InlineQuote } from "./inline-quote"
import { parseQuotedMessage, type QuotedItem } from "@/lib/quote"
import { cn } from "@/lib/utils"

export function SentQuotes({ quotes }: { quotes: QuotedItem[] }) {
  return quotes.map((q, i) => <span key={i} className="whitespace-pre-wrap wrap-anywhere">
    <InlineQuote text={q.text} />{q.note}
  </span>)
}

export function QuotedMessageBody({
  text,
  uploads,
  className,
  align = "left",
  reveal,
}: {
  text: string
  uploads?: string[]
  className?: string
  align?: "left" | "right"
  reveal?: boolean
}) {
  const parsed = parseQuotedMessage(text, uploads)
  const body = parsed.body ? (
    <div className={cn("md wrap-anywhere [&_p]:whitespace-pre-wrap", !parsed.quotes.length && className)}>
      <MemoMarkdown text={parsed.body} />
    </div>
  ) : null
  if (!parsed.quotes.length && !parsed.fileNotice) return body
  return (
    <div
      className={cn(
        "flex min-w-0 max-w-full flex-col gap-1.5",
        align === "right" ? "items-end" : "items-start",
        className,
      )}
    >
      {body}
      <div data-reveal-quotes={reveal} className="min-w-0 max-w-full"><SentQuotes quotes={parsed.quotes} /></div>
      {parsed.fileNotice && <div className="whitespace-pre-wrap wrap-anywhere">{parsed.fileNotice.trim()}</div>}
    </div>
  )
}
