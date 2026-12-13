import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { api, ApiError } from "@/lib/api"
import { useT } from "@/lib/use-t"

export function ProjectKnowledge({ projectId }: { projectId: string }) {
  const t = useT()
  const [saved, setSaved] = useState<{ rev: string; text: string }>()
  const [draft, setDraft] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<"memory.knowledgeConflict" | "memory.knowledgeError">()
  const update = async (save: boolean) => {
    if (pending) return
    setPending(true)
    setError(undefined)
    try {
      const document = await api.projectKnowledge(projectId, save && saved ? { rev: saved.rev, text: draft } : undefined)
      setSaved(document)
      setDraft(document.text)
    } catch (reason) {
      setError(reason instanceof ApiError && reason.status === 409 ? "memory.knowledgeConflict" : "memory.knowledgeError")
    } finally {
      setPending(false)
    }
  }
  return (
    <details className="shrink-0 text-xs" onToggle={(event) => {
      if (event.currentTarget.open && !saved) void update(false)
    }}>
      <summary className="cursor-pointer font-semibold text-muted-foreground">{t("memory.knowledge")}</summary>
      <p className="my-2 text-muted-foreground">{t("memory.knowledgeHint")}</p>
      {saved && <Textarea aria-label={t("memory.knowledge")} rows={5} value={draft} disabled={pending}
        onChange={(event) => setDraft(event.target.value)} />}
      {error && <p role="alert">{t(error)}</p>}
      {saved || error ? <div className="mt-1 flex gap-2">
        {saved && <Button size="sm" disabled={pending || saved.text === draft || error === "memory.knowledgeConflict"}
          onClick={() => void update(true)}>{t("memory.saveKnowledge")}</Button>}
        <Button size="sm" variant="ghost" disabled={pending} onClick={() => void update(false)}>{t("memory.reloadKnowledge")}</Button>
      </div> : <span>{t("memory.loading")}</span>}
    </details>
  )
}
