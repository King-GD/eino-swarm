import { useId, useRef, useState } from "react"
import { Popover, PopoverAnchor, PopoverContent } from "@/components/ui/popover"
import { useT } from "@/lib/use-t"

export function InlineQuote({ text, remove, index = 0, side = false }: {
  text: string; remove?: () => void; index?: number; side?: boolean
}) {
  const t = useT()
  const label = useRef<HTMLSpanElement>(null)
  const preview = useRef<HTMLDivElement>(null)
  const tipId = useId()
  const [tip, setTip] = useState(false)
  function show() {
    const el = label.current
    setTip(!!el && el.scrollWidth > el.clientWidth)
  }
  return <Popover open={tip} onOpenChange={setTip}>
    <PopoverAnchor asChild>
      <span className="inline-quote-pill" data-testid={side ? undefined : "inline-quote-pill"}
        onMouseEnter={show}
        onMouseLeave={() => { if (!label.current?.matches(":focus-visible")) setTip(false) }}>
        <span aria-hidden className="inline-quote-mark">“</span>
        <span ref={label} data-testid={side ? "side-chat-quote" : undefined} className="inline-quote-label"
          tabIndex={0} aria-describedby={tip ? tipId : undefined}
          onFocus={show} onBlur={() => setTip(false)}
          onKeyDownCapture={event => {
            const el = preview.current
            if (event.key === "Enter" || event.key === " ") show()
            else if (!el) return
            else if (event.key === "Escape") setTip(false)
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
        <PopoverContent ref={preview} id={tipId} role="tooltip" align="start" side="top" sideOffset={0}
          onFocusOutside={event => { if (event.target === label.current) event.preventDefault() }}
          hideWhenDetached onOpenAutoFocus={event => event.preventDefault()} onCloseAutoFocus={event => event.preventDefault()}
          className="inline-quote-tip thin-scrollbar max-h-[42vh] max-w-[min(360px,92vw)] overflow-auto overscroll-contain whitespace-pre-wrap wrap-anywhere p-2.5">
          {text}
        </PopoverContent>
      </span>
    </PopoverAnchor>
  </Popover>
}
