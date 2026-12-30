import { useLayoutEffect, useRef, useState, type RefObject } from "react"
import { insertAtom, type InlineDraft } from "@/lib/inline-draft"

export function useInlineDraft(areaRef: RefObject<HTMLTextAreaElement | null>, draftKey: string | undefined, change: (next: InlineDraft) => void) {
  const [inline, setInline] = useState(false)
  const initialCaret = useRef<number | undefined>(undefined)
  const explicit = useRef(false)
  useLayoutEffect(() => {
    const el = areaRef.current
    if (!el) return
    const add = (event: Event) => {
      if (el.disabled) return
      const at = explicit.current ? el.selectionStart : 0
      initialCaret.current = explicit.current ? at + 1 : el.value.length + 1
      const next = insertAtom({ text: el.value, quotes: [] }, (event as CustomEvent<string>).detail, at)
      setInline(true)
      change(next)
    }
    el.addEventListener("insert-quote", add)
    return () => el.removeEventListener("insert-quote", add)
  })
  useLayoutEffect(() => { setInline(false); explicit.current = false; initialCaret.current = undefined }, [draftKey])
  return { inline, setInline, initialCaret, explicit }
}
