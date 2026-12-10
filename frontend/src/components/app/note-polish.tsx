import { Loader2, WandSparkles } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { api, ApiError } from "@/lib/api"
import type { MemoryEntries } from "@/lib/types"
import { useT } from "@/lib/use-t"

export function NotePolish({ projectId, memory, onSave }: {
  projectId: string
  memory: MemoryEntries
  onSave: (text: string, rev: string, projectId: string, orderedRewrite: boolean) => Promise<void>
}) {
  const t = useT()
  const request = useRef<AbortController | undefined>(undefined)
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [review, setReview] = useState<{ source: MemoryEntries; suggested: string[] }>()
  const [selected, setSelected] = useState<number[]>([])
  const [error, setError] = useState<string>()

  useEffect(() => () => request.current?.abort(), [])

  const fail = (err: unknown) => {
    setError(err instanceof ApiError && err.code === "conflict" ? t("memory.polishConflict") : t("memory.polishError"))
  }

  const changeOpen = (next: boolean) => {
    if (saving) return
    setOpen(next)
    request.current?.abort()
    setReview(undefined)
    setError(undefined)
    setSelected([])
    if (!next) return
    const source = memory
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    void api.previewNotePolish(projectId, source.rev, controller.signal).then((preview) => {
      if (controller.signal.aborted) return
      if (preview.rev !== source.rev || preview.entries?.length !== source.entries.length) {
        setError(t("memory.polishConflict"))
        return
      }
      setReview({ source, suggested: preview.entries })
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) fail(err)
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
  }

  const changes = review?.source.entries.flatMap((before, index) => {
    const after = review.suggested[index]
    return before === after ? [] : [{ before, after, index }]
  }) ?? []
  const text = review?.source.entries.map((entry, index) => selected.includes(index) ? review.suggested[index] : entry).join("\n\n") ?? ""
  const overLimit = Array.from(text).length > memory.limit
  const stale = Boolean(review && review.source.rev !== memory.rev)
  const canApply = !saving && !loading && !error && !stale && !overLimit && selected.length > 0

  const apply = async () => {
    if (!review || !canApply) return
    setSaving(true)
    try {
      await onSave(text, review.source.rev, projectId, true)
      setOpen(false)
    } catch (err) {
      fail(err)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogTrigger asChild>
        <Button variant="ghost" size="sm">
          <WandSparkles aria-hidden="true" />
          {t("memory.polish")}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh_-_2rem)] w-[calc(100%_-_2rem)] max-w-2xl grid-rows-[auto_minmax(0,1fr)_auto]" hideClose={saving}>
        <DialogHeader>
          <DialogTitle>{t("memory.polish")}</DialogTitle>
          <DialogDescription>{t("memory.polishHint")}</DialogDescription>
        </DialogHeader>
        <div className="min-h-0 space-y-3 overflow-auto">
          {loading && (
            <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 aria-hidden="true" className="size-4 animate-spin" />{t("memory.polishLoading")}
            </p>
          )}
          {error || stale ? <p role="alert" className="text-sm text-destructive">{error ?? t("memory.polishConflict")}</p> : null}
          {overLimit ? <p role="alert" className="text-sm text-destructive">{t("memory.polishLimit", { limit: memory.limit })}</p> : null}
          {review && changes.length === 0 ? <p role="status" className="text-sm">{t("memory.polishNoChanges")}</p> : null}
          {changes.map(({ index, before, after }) => (
            <section key={index} className="space-y-2 rounded-md border p-3">
              <label className="flex items-center gap-2 text-sm font-medium">
                <input
                  type="checkbox"
                  checked={selected.includes(index)}
                  disabled={saving}
                  onChange={(event) => {
                    const checked = event.currentTarget.checked
                    setSelected((previous) => checked ? [...previous, index] : previous.filter((item) => item !== index))
                  }}
                />
                {t("memory.polishNote", { number: index + 1 })}
              </label>
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="min-w-0 space-y-1">
                  <p className="text-xs font-medium text-muted-foreground">{t("memory.polishBefore")}</p>
                  <p className="whitespace-pre-wrap break-words text-sm">{before}</p>
                </div>
                <div className="min-w-0 space-y-1">
                  <p className="text-xs font-medium text-muted-foreground">{t("memory.polishAfter")}</p>
                  <p className="whitespace-pre-wrap break-words text-sm">{after}</p>
                </div>
              </div>
            </section>
          ))}
        </div>
        <DialogFooter>
          <Button variant="outline" disabled={saving} onClick={() => changeOpen(false)}>{t("memory.polishCancel")}</Button>
          <Button disabled={!canApply} onClick={() => void apply()}>{t("memory.polishApply")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
