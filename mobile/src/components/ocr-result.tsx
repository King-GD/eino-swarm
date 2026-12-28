import { useState } from "react"
import { Button } from "@/components/ui/button"
import { copyText } from "@/lib/copy-text"
import { mergeOCR, type OCRPage } from "../../../frontend/src/lib/ocr"
import { phoneOCRLabel as label, readOCRPage } from "@/lib/ocr"
import type { RemoteLink } from "@/lib/link"

export function OCRResult({ pages, link, threadId, turnId }: {
  pages: OCRPage[]; link?: RemoteLink; threadId?: string; turnId?: string
}) {
  const [loaded, setLoaded] = useState<Record<number, string>>({})
  const [notice, setNotice] = useState("")
  const [loading, setLoading] = useState(false)
  const full = pages.map(page => page.clipped && loaded[page.seq] ? { ...page, text: loaded[page.seq], clipped: false } : page)
  const incomplete = full.some(page => page.clipped && !page.error)
  const text = mergeOCR(full)
  async function load() {
    if (!link || !threadId || !turnId) return
    setLoading(true)
    setNotice("")
    try {
      for (const page of full) if (page.clipped && !page.error) {
        const value = await readOCRPage(link, threadId, turnId, page)
        setLoaded(old => ({ ...old, [page.seq]: value }))
      }
    } catch { setNotice("ocr_load_failed") } finally { setLoading(false) }
  }
  return <section aria-label={label("ocr_text")} className="my-2 rounded-lg border border-border p-3">
    <div className="flex items-center justify-between gap-2">
      <strong className="text-sm">{label("ocr_text")}</strong>
      {incomplete ? <Button variant="outline" disabled={loading || !link} onClick={load}>{label("ocr_load")}</Button>
        : text && <Button variant="outline" onClick={async () => setNotice(await copyText(text) ? "ocr_copied" : "ocr_copy_failed")}>{label("ocr_copy")}</Button>}
    </div>
    {notice && <p role="status">{label(notice)}</p>}
    {full.map(page => <details key={page.index} open className="mt-2">
      <summary className="text-sm text-muted-foreground">
        {page.index}/{page.total} {label(page.error ?? (!page.text ? "ocr_empty" : undefined))}
      </summary>
      {page.text && <div className="mt-1 max-h-80 select-text overflow-auto whitespace-pre-wrap break-words">{page.text}</div>}
    </details>)}
  </section>
}
