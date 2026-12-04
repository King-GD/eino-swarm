import { useEffect, useRef, useState, type FormEvent } from "react"
import { Button } from "../../ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "../../ui/dialog"
import { graphSourceDigest, graphTextareaSource, isCorrectableGraphLink, isStoredGraphSubject, resolveGraphSource, type GraphCorrectionAction,
  type GraphCorrectionDraft, type GraphCorrectionEndpoint, type GraphCorrectionRequest, type GraphCorrectionResult } from "../../../lib/graph/corrections"
import { attrLabel, kindDef, kindName, KINDS } from "../../../lib/graph/kinds"
import type { GraphSubject, GraphView } from "../../../lib/graph/types"
import type { GraphTranslate } from "../../../lib/messages-graph"

interface EndpointDraft {
  id: string
  kind: string
  values: Record<string, string>
}

const inputClass = "min-w-0 w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground"

function endpoint(id = ""): EndpointDraft {
  return { id, kind: "other", values: {} }
}

function identityFields(kind: string) {
  const definition = kindDef(kind)
  const keys = new Set(definition?.keys?.flatMap((key) => key.required ?? key.parts))
  return definition?.attrs.filter((attr) => !attr.secret && keys.has(attr.name)) ?? []
}

function wireEndpoint(draft: EndpointDraft): GraphCorrectionEndpoint | undefined {
  if (draft.id) return { id: draft.id }
  const attrs: Record<string, unknown> = {}
  for (const { name, type } of identityFields(draft.kind)) {
    const value = draft.values[name]?.trim()
    if (value) attrs[name] = type === "list" ? value.split(",").map((part) => part.trim()).filter(Boolean) : type === "int" ? Number(value) : value
  }
  return Object.keys(attrs).length ? { kind: draft.kind, attrs } : undefined
}

export function graphCorrectionError(error: unknown, t: GraphTranslate): string {
  if (error && typeof error === "object" && "code" in error && error.code === "graph_conflict") {
    return t("graph.correctionConflict")
  }
  return error instanceof Error && error.message ? error.message : t("graph.correctionFailed")
}

export function GraphCorrectionDialog({ draft, view, t, submit, onSaved, onClose, container }: {
  draft: GraphCorrectionDraft
  view?: GraphView
  t: GraphTranslate
  submit: (request: GraphCorrectionRequest) => Promise<GraphCorrectionResult>
  onSaved: (result: GraphCorrectionResult) => void
  onClose: () => void
  container?: HTMLElement | null
}) {
  const [link, setLink] = useState(draft.link)
  const [action, setAction] = useState(draft.action)
  const [from, setFrom] = useState(() => endpoint(draft.link?.from))
  const [to, setTo] = useState(() => endpoint(draft.link?.to))
  const [rel, setRel] = useState(draft.link?.rel ?? "")
  const [detail, setDetail] = useState(String(draft.link?.attrs?.detail ?? ""))
  const [reason, setReason] = useState("")
  const [source, setSource] = useState(() => draft.source ? resolveGraphSource(draft.source) : undefined)
  const [reselect, setReselect] = useState(Boolean(draft.source && !source))
  const original = useRef<HTMLTextAreaElement>(null)
  const [error, setError] = useState<string>()
  const [pending, setPending] = useState(false)
  const inFlight = useRef(false)
  const alive = useRef(true)
  const lastRequest = useRef<{ body: string; id: string }>(undefined)
  const digest = useRef<Promise<string | undefined>>(undefined)
  useEffect(() => {
    alive.current = true
    return () => { alive.current = false }
  }, [])

  const subjects = view?.subjects.filter(isStoredGraphSubject) ?? []
  const subjectIDs = new Set(subjects.map((subject) => subject.id))
  const names = new Map(subjects.map((subject) => [subject.id, subject.name]))
  const edges = view?.links.filter((edge) => isCorrectableGraphLink(edge, subjectIDs)) ?? []
  const labels = (edge: NonNullable<typeof link>) => `${names.get(edge.from) ?? edge.from} → ${edge.rel} → ${names.get(edge.to) ?? edge.to}`
  const invalidLink = !!link && !!view && !edges.some((edge) => edge.id === link.id && edge.version === link.version)
  const hasEndpoints = action === "add" || action === "replace"
  const wireFrom = hasEndpoints ? wireEndpoint(from) : undefined
  const wireTo = hasEndpoints ? wireEndpoint(to) : undefined
  const invalid = invalidLink || (action !== "add" && !link?.version) || (draft.source && (!source || reselect)) ||
    (hasEndpoints && (!wireFrom || !wireTo || !rel.trim())) || (action === "withdraw" && !reason.trim())

  const changeRecord = (id: string) => {
    const next = edges.find((edge) => edge.id === id)
    setLink(next)
    setAction(next ? "edit" : "add")
    setFrom(endpoint(next?.from))
    setTo(endpoint(next?.to))
    setRel(next?.rel ?? "")
    setDetail(String(next?.attrs?.detail ?? ""))
    setReason("")
    setError(undefined)
  }

  const useSelectedSource = () => {
    const field = original.current
    if (!draft.source || !field) return
    const selected = graphTextareaSource(draft.source, field.selectionStart, field.selectionEnd)
    if (!selected) return
    setSource(selected)
    setReselect(false)
    setError(undefined)
  }

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (invalid || inFlight.current) return
    const values: Omit<GraphCorrectionRequest, "request_id"> = {
      action, link_id: link?.id, link_version: link?.version, from: wireFrom, to: wireTo,
      rel: hasEndpoints ? rel.trim() : undefined,
      detail: action === "withdraw" ? undefined : detail.trim(),
      reason: reason.trim() || undefined, source,
    }
    inFlight.current = true
    setPending(true)
    setError(undefined)
    try {
      if (source && draft.source) {
        digest.current ??= graphSourceDigest(draft.source.rawText)
        values.source = { ...source, event_sha256: await digest.current }
      }
      const body = JSON.stringify(values)
      if (lastRequest.current?.body !== body) lastRequest.current = { body, id: crypto.randomUUID() }
      const result = await submit({ ...values, request_id: lastRequest.current.id })
      if (alive.current) onSaved(result)
    } catch (error) {
      if (alive.current) setError(graphCorrectionError(error, t))
    } finally {
      inFlight.current = false
      if (alive.current) setPending(false)
    }
  }

  return <Dialog open onOpenChange={(open) => { if (!open && !pending) onClose() }}>
    <DialogContent container={container} hideClose className="max-h-[90dvh] w-[calc(100%-1.5rem)] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{t("graph.correctionOpen")}</DialogTitle>
        <DialogDescription>{t("graph.correctionTask")}</DialogDescription>
      </DialogHeader>
      <form className="grid gap-3" onSubmit={(event) => void save(event)}>
        <fieldset disabled={pending} className="grid min-w-0 gap-3">
          {draft.source ? <section className="grid gap-1.5 text-sm" aria-label={t("graph.correctionSource")}>
            <strong className="text-xs">{t("graph.correctionSource")}</strong>
            {reselect ? <>
              <label className="grid gap-1">
                {t("graph.correctionReselect")}
                <textarea ref={original} readOnly rows={5} value={draft.source.rawText} className={inputClass} />
              </label>
              <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={useSelectedSource}>
                {t("graph.correctionUseSelection")}
              </Button>
            </> : <>
              <blockquote className="m-0 max-h-28 overflow-y-auto whitespace-pre-wrap break-words rounded-md bg-muted p-2">{source?.quote}</blockquote>
              <Button type="button" variant="ghost" size="sm" className="justify-self-start" onClick={() => setReselect(true)}>
                {t("graph.correctionChangeSource")}
              </Button>
            </>}
          </section> : <p className="m-0 text-sm text-muted-foreground">{t("graph.correctionManual")}</p>}
          {(!draft.link && edges.length > 0) ? <label className="grid gap-1 text-sm">
            {t("graph.correctionRecord")}
            <select value={link?.id ?? ""} className={inputClass} onChange={(event) => changeRecord(event.target.value)}>
              <option value="">{t("graph.correctionAdd")}</option>
              {edges.map((edge) => <option key={edge.id} value={edge.id}>{labels(edge)}</option>)}
            </select>
          </label> : null}
          {link ? <>
            <p className="m-0 break-words text-sm text-muted-foreground">{labels(link)}</p>
            <label className="grid gap-1 text-sm">
              {t("graph.correctionOperation")}
              <select value={action} className={inputClass} onChange={(event) => setAction(event.target.value as GraphCorrectionAction)}>
                <option value="edit">{t("graph.correctionEdit")}</option>
                <option value="replace">{t("graph.correctionReplace")}</option>
                <option value="withdraw">{t("graph.correctionWithdraw")}</option>
              </select>
            </label>
          </> : null}
          {hasEndpoints ? <>
            <div className="grid gap-3 sm:grid-cols-2">
              <EndpointFields title={t("graph.correctionFrom")} draft={from} subjects={subjects} onChange={setFrom} t={t} />
              <EndpointFields title={t("graph.correctionTo")} draft={to} subjects={subjects} onChange={setTo} t={t} />
            </div>
            <label className="grid gap-1 text-sm">
              {t("graph.correctionRel")}
              <input className={inputClass} required value={rel} onChange={(event) => setRel(event.target.value)} />
            </label>
          </> : null}
          {action === "withdraw" ? <label className="grid gap-1 text-sm">
            {t("graph.correctionReason")}
            <textarea className={inputClass} required rows={2} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label> : <label className="grid gap-1 text-sm">
            {t("graph.correctionDetail")}
            <textarea className={inputClass} rows={2} value={detail} onChange={(event) => setDetail(event.target.value)} />
          </label>}
        </fieldset>
        {(error || invalidLink) ? <p role="alert" className="m-0 text-sm text-destructive">{error ?? t("graph.correctionUnavailable")}</p> : null}
        <DialogFooter className="flex-row flex-wrap justify-end">
          <Button type="button" variant="outline" disabled={pending} onClick={onClose}>{t("graph.extractCancel")}</Button>
          <Button type="submit" disabled={pending || invalid}>{t(pending ? "graph.correctionSaving" : "graph.correctionSave")}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
}

function EndpointFields({ title, draft, subjects, onChange, t }: {
  title: string
  draft: EndpointDraft
  subjects: GraphSubject[]
  onChange: (draft: EndpointDraft) => void
  t: GraphTranslate
}) {
  const kinds = KINDS.filter((kind) => identityFields(kind.id).length > 0)
  return <fieldset className="grid min-w-0 gap-2 rounded-md border p-2">
    <legend className="px-1 text-sm font-medium">{title}</legend>
    <select aria-label={title} className={inputClass} value={draft.id} onChange={(event) => onChange(endpoint(event.target.value))}>
      <option value="">{t("graph.correctionNewSubject")}</option>
      {subjects.map((subject) => <option key={subject.id} value={subject.id}>{subject.name} · {kindName(subject.kind, t.locale)}</option>)}
    </select>
    {!draft.id ? <>
      <label className="grid gap-1 text-xs">
        {t("graph.correctionKind")}
        <select className={inputClass} value={draft.kind} onChange={(event) => onChange({ ...endpoint(), kind: event.target.value })}>
          {kinds.map((kind) => <option key={kind.id} value={kind.id}>{kindName(kind.id, t.locale)}</option>)}
        </select>
      </label>
      {identityFields(draft.kind).map(({ name, type }) => <label key={name} className="grid gap-1 text-xs">
        {attrLabel(draft.kind, name, t.locale)}
        <input className={inputClass} type={type === "int" ? "number" : "text"} value={draft.values[name] ?? ""}
          onChange={(event) => onChange({ ...draft, values: { ...draft.values, [name]: event.target.value } })} />
      </label>)}
    </> : null}
  </fieldset>
}
