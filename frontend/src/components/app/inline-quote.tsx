import { useRef, useState } from "react"
import { createPortal } from "react-dom"
import { useT } from "@/lib/use-t"

export function InlineQuote({ text, remove, index = 0, side = false }: {
  text: string; remove?: () => void; index?: number; side?: boolean
}) {
  const t = useT()
  const label = useRef<HTMLSpanElement>(null)
  const [tip, setTip] = useState<DOMRect>()
  return <span className="inline-quote-pill" data-testid={side ? undefined : "inline-quote-pill"}
    onMouseEnter={event => {
      const el = label.current
      if (el && el.scrollWidth > el.clientWidth) setTip(event.currentTarget.getBoundingClientRect())
    }}
    onMouseLeave={() => setTip(undefined)}>
    <span aria-hidden className="inline-quote-mark">“</span>
    <span ref={label} data-testid={side ? "side-chat-quote" : undefined} className="inline-quote-label">{text}</span>
    {remove && <button type="button" className="inline-quote-del"
      aria-label={side ? t("sideChat.removeQuote") : t("quote.remove", { n: index + 1 })}
      onMouseDown={event => event.preventDefault()} onClick={remove}>×</button>}
    {tip && createPortal(<span role="tooltip" className="inline-quote-tip thin-scrollbar" style={{
      minWidth: Math.min(tip.width, innerWidth - 16),
      left: Math.max(8, Math.min(tip.left, innerWidth - 376)),
      ...(tip.top > innerHeight / 2 ? { bottom: innerHeight - tip.top } : { top: tip.bottom }),
    }}>{text}</span>, document.body)}
  </span>
}
