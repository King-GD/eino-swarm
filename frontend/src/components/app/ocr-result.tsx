import { useState } from "react"
import { Button } from "@/components/ui/button"
import { copyText } from "@/lib/copy-text"
import { mergeOCR, ocrLabel, type OCRPage } from "@/lib/ocr"
import { useT } from "@/lib/use-t"

export function OCRResult({ pages }: { pages: OCRPage[] }) {
  const { locale } = useT()
  const [copied, setCopied] = useState<boolean>()
  const text = mergeOCR(pages)
  return <section className="my-2 rounded-lg border border-border p-3" aria-label={ocrLabel(locale, "ocr_text")}>
    <div className="flex items-center justify-between gap-2">
      <strong className="text-sm">{ocrLabel(locale, "ocr_text")}</strong>
      {text && <Button variant="outline" size="sm" onClick={async () => setCopied(await copyText(text))}>
        {ocrLabel(locale, copied ? "ocr_copied" : "ocr_copy")}
      </Button>}
    </div>
    {copied === false && <p role="status">{ocrLabel(locale, "ocr_copy_failed")}</p>}
    {pages.map(page => <details key={page.index} open className="mt-2">
      <summary className="cursor-pointer text-sm text-muted-foreground">
        {page.index}/{page.total} {ocrLabel(locale, page.error ?? (!page.text ? "ocr_empty" : undefined))}
      </summary>
      {page.text && <div className="mt-1 max-h-80 select-text overflow-auto whitespace-pre-wrap break-words">{page.text}</div>}
    </details>)}
  </section>
}
