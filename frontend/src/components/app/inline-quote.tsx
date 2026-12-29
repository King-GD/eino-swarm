import { useId, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { useT } from "@/lib/use-t"

export function InlineQuote({ text, remove, index = 0, side = false }: {
  text: string; remove?: () => void; index?: number; side?: boolean
}) {
  const t = useT()
  const label = useRef<HTMLSpanElement>(null)
  const preview = useRef<HTMLSpanElement>(null)
  const tipId = useId()
  const [tip, setTip] = useState<DOMRect>()
  function show() {
    const el = label.current
    if (el?.parentElement && el.scrollWidth > el.clientWidth) setTip(el.parentElement.getBoundingClientRect())
  }
  return <span className="inline-quote-pill" data-testid={side ? undefined : "inline-quote-pill"}
    onMouseEnter={show}
    onMouseLeave={() => { if (!label.current?.matches(":focus-visible")) setTip(undefined) }}>
    <span aria-hidden className="inline-quote-mark">“</span>
    <span ref={label} data-testid={side ? "side-chat-quote" : undefined} className="inline-quote-label"
      tabIndex={0} aria-describedby={tip ? tipId : undefined}
      onFocus={show} onBlur={() => setTip(undefined)}
      onKeyDownCapture={event => {
        const el = preview.current
        if (event.key === "Enter" || event.key === " ") show()
        else if (!el) return
        else if (event.key === "Escape") setTip(undefined)
        else if (event.key === "Home") el.scrollTop = 0
        else if (event.key === "End") el.scrollTop = el.scrollHeight
        else if (event.key === "PageDown") el.scrollTop += el.clientHeight
        else if (event.key === "PageUp") el.scrollTop -= el.clientHeight
        else if (event.key === "ArrowDown") el.scrollTop += 40
        else if (event.key === "ArrowUp") el.scrollTop -= 40
        else return
        event.preventDefault()
        event.stopPropagation()
      }}>{text}</span>
    {remove && <button type="button" className="inline-quote-del"
      aria-label={side ? t("sideChat.removeQuote") : t("quote.remove", { n: index + 1 })}
      onMouseDown={event => event.preventDefault()} onClick={remove}>×</button>}
    {tip && createPortal(<span ref={preview} id={tipId} role="tooltip" className="inline-quote-tip thin-scrollbar" style={{
      minWidth: Math.min(tip.width, innerWidth - 16),
      left: Math.max(8, Math.min(tip.left, innerWidth - 376)),
      ...(tip.top > innerHeight / 2 ? { bottom: innerHeight - tip.top } : { top: tip.bottom }),
    }}>{text}</span>, document.body)}
  </span>
}
