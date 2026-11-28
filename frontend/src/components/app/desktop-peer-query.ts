import { useCallback, useEffect, useRef, useState } from "react"

type Cursor = number | string

interface Page<Item, Offset extends Cursor> {
  items: Item[]
  next?: Offset
}

interface PageView<Item, Offset extends Cursor> extends Page<Item, Offset> {
  pending: boolean
  error?: string
}

export function usePeerPage<Item, Offset extends Cursor>(
  load: (offset: Offset | undefined, signal: AbortSignal) => Promise<Page<Item, Offset>>,
  olderFirst = false,
) {
  const [view, setView] = useState<PageView<Item, Offset>>({ items: [], pending: true })
  const current = useRef<AbortController>(undefined)
  const read = useCallback((offset?: Offset) => {
    current.current?.abort()
    const request = new AbortController()
    current.current = request
    setView((existing) => ({ items: offset ? existing.items : [], pending: true, next: offset }))
    void load(offset, request.signal).then(
      (page) => {
        if (request.signal.aborted) return
        setView((existing) => ({
          items: olderFirst ? [...page.items, ...existing.items] : [...existing.items, ...page.items],
          next: page.next,
          pending: false,
        }))
      },
      (err) => {
        if (!request.signal.aborted) {
          setView((existing) => ({ ...existing, pending: false, error: String(err.message ?? err) }))
        }
      },
    )
  }, [load, olderFirst])

  useEffect(() => {
    read()
    return () => current.current?.abort()
  }, [read])

  return { ...view, read }
}
