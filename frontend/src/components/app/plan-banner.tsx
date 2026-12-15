import { useEffect, useRef, useState } from "react"
import { ChevronDown, ChevronRight, ListTodo, Pencil, Play, X } from "lucide-react"

import { MemoMarkdown } from "./markdown"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { composerPinClass } from "@/lib/chrome-type"
import { useT } from "@/lib/use-t"

/** Planning banner: draft markdown, Implement, leave planning. */
export function PlanBanner({
  mode,
  markdown,
  running,
  onImplement,
  onEdit,
  onLeave,
}: {
  mode?: boolean
  markdown?: string
  running?: boolean
  onImplement?: () => void
  onEdit?: (text: string, original: string) => Promise<boolean>
  onLeave?: () => void
}) {
  const t = useT()
  const [expanded, setExpanded] = useState(true)
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [draft, setDraft] = useState(markdown ?? "")
  const areaRef = useRef<HTMLTextAreaElement>(null)
  const open = useRef(false)
  const original = useRef("")

  useEffect(() => {
    if (!editing) setDraft(markdown ?? "")
  }, [markdown, editing])

  useEffect(() => {
    if (editing) areaRef.current?.focus()
  }, [editing])

  if (!mode) return null

  const save = async () => {
    if (!open.current) return
    open.current = false
    const next = draft.trim()
    // Live plan updates may have arrived while typing. Even an untouched
    // editor would write the old version back if compared to the live prop.
    if (next && next !== original.current.trim() && onEdit) {
      setSaving(true)
      const saved = await onEdit(next, original.current)
      setSaving(false)
      if (!saved) {
        open.current = true
        return
      }
    }
    setEditing(false)
  }

  const hasPlan = Boolean(markdown?.trim())
  const Chevron = expanded ? ChevronDown : ChevronRight

  return (
    <div data-testid="plan-banner" className={composerPinClass}>
      <div className="flex items-center gap-2">
        <ListTodo className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
        {hasPlan && !editing ? (
          <Button type="button" variant="ghost" size="sm" aria-expanded={expanded}
            onClick={() => setExpanded(value => !value)}>
            <Chevron />{t("plan.planning")}
          </Button>
        ) : <span className="shrink-0 text-muted-foreground">{t("plan.planning")}</span>}
        {editing ? (
          <Textarea
            ref={areaRef}
            id="plan-edit"
            data-testid="plan-edit"
            data-edit-draft="true"
            aria-label={t("plan.edit")}
            value={draft}
            disabled={saving}
            rows={6}
            className="min-h-20 flex-1"
            onChange={(e) => setDraft(e.target.value)}
            onBlur={save}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault()
                open.current = false
                setDraft(markdown ?? "")
                setEditing(false)
              }
            }}
          />
        ) : (
          <div className="flex min-w-0 flex-1 items-center justify-end">
            {!hasPlan ? <span className="flex-1 truncate text-muted-foreground">{t("plan.empty")}</span> : null}
            {onEdit ? (
              <Button type="button" variant="ghost" size="icon-sm" aria-label={t("plan.edit")} title={t("plan.edit")}
                onClick={() => {
                  open.current = true
                  original.current = markdown ?? ""
                  setDraft(original.current)
                  setEditing(true)
                  setExpanded(true)
                }}>
                <Pencil />
              </Button>
            ) : null}
          </div>
        )}
        {hasPlan && !running && !editing ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            data-testid="plan-implement"
            aria-label={t("plan.implement")}
            onClick={onImplement}
          >
            <Play />
          </Button>
        ) : null}
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("plan.leave")}
          onClick={onLeave}
        >
          <X />
        </Button>
      </div>
      {expanded && !editing && markdown?.trim() ? (
        <div data-testid="plan-text" className="md thin-scrollbar mt-1 max-h-[25dvh] overflow-auto overscroll-contain wrap-anywhere px-1 py-1 text-sm *:first:mt-0">
          <MemoMarkdown text={markdown} />
        </div>
      ) : null}
    </div>
  )
}
