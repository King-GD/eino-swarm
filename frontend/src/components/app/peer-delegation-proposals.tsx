import { Laptop } from "lucide-react"
import { useEffect, useId, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import type { PeerDraft } from "../../lib/desktop-peers"

type Label = "title" | "pending" | "failed" | "device" | "project" | "sent" | "approve" | "back" | "empty" | "refresh" | "more"

export function PeerDelegationProposals({ scope, threadId, disabled, buttonClassName, load, send, t }: {
  scope: object | string
  threadId: string
  disabled?: boolean
  buttonClassName: string
  load: (after: string | undefined, signal: AbortSignal) => Promise<{ drafts: PeerDraft[]; next?: string }>
  send: (id: string, signal: AbortSignal) => Promise<void>
  t: (key: `peerDrafts.${Label}`, vars?: Record<string, string | number>) => string
}) {
  const panelId = useId()
  const [openScope, setOpenScope] = useState<object | string>()
  const open = openScope === scope
  const [drafts, setDrafts] = useState<PeerDraft[]>([])
  const [next, setNext] = useState<string>()
  const [selected, setSelected] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const current = useRef<AbortController>(undefined)
  const draft = drafts.find((item) => item.id === selected)

  useEffect(() => () => {
    current.current?.abort()
    current.current = undefined
  }, [scope, threadId])

  async function execute(work: (signal: AbortSignal) => Promise<void>) {
    if (current.current) return
    const controller = new AbortController()
    current.current = controller
    setPending(true)
    setError("")
    try {
      await work(controller.signal)
    } catch (err) {
      if (!controller.signal.aborted) setError(err instanceof Error ? err.message : t("peerDrafts.failed"))
    } finally {
      if (current.current === controller) {
        current.current = undefined
        setPending(false)
      }
    }
  }

  function read(after?: string) {
    if (!after) setSelected("")
    void execute(async (signal) => {
      const page = await load(after, signal)
      if (signal.aborted) return
      const rows = page.drafts.filter((row) => row.thread_id === threadId)
      setDrafts((existing) => after
        ? [...existing, ...rows.filter((row) => !existing.some((item) => item.id === row.id))]
        : rows)
      setNext(page.next && page.next !== after ? page.next : undefined)
    })
  }

  function toggle() {
    if (open) {
      current.current?.abort()
      current.current = undefined
      setOpenScope(undefined)
      setPending(false)
      return
    }
    setOpenScope(scope)
    setDrafts([])
    setNext(undefined)
    read()
  }

  function approve() {
    if (!draft || draft.sent_at || draft.sent || !open || disabled) return
    const id = draft.id
    void execute(async (signal) => {
      await send(id, signal)
      if (signal.aborted) return
      setDrafts((items) => items.map((item) => item.id === id ? { ...item, sent: true } : item))
    })
  }

  return (
    <>
      <button type="button" className={buttonClassName} aria-expanded={open} aria-controls={open ? panelId : undefined}
        onClick={toggle}>
        <Laptop className="size-3.5" aria-hidden />{t("peerDrafts.title")}
      </button>
      {open && <section id={panelId} aria-label={t("peerDrafts.title")} className="min-w-0 basis-full space-y-2 rounded-md border bg-card p-2.5">
        {pending && <p role="status" className="text-xs text-muted-foreground">{t("peerDrafts.pending")}</p>}
        {error && <p role="alert" className="break-words text-sm text-destructive">{error}</p>}
        {draft ? (
          <>
            <div className="max-h-[25dvh] space-y-2 overflow-y-auto">
              <h2 className="break-words font-medium">{draft.title}</h2>
              <p className="break-all text-xs text-muted-foreground">{t("peerDrafts.device", { device: draft.device_name || draft.device_id })}</p>
              {draft.project_id && <p className="break-all text-xs text-muted-foreground">{t("peerDrafts.project", { project: draft.project_id })}</p>}
              <p className="whitespace-pre-wrap break-words text-sm">{draft.text}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {draft.sent_at || draft.sent ? <span role="status" className="text-sm">{t("peerDrafts.sent")}</span> : (
                <Button type="button" className="min-h-9 px-3 text-xs" disabled={pending || disabled} onClick={approve}>{t("peerDrafts.approve")}</Button>
              )}
              <Button type="button" variant="ghost" className="min-h-9 px-3 text-xs" onClick={() => setSelected("")} disabled={pending}>
                {t("peerDrafts.back")}
              </Button>
            </div>
          </>
        ) : (
          <>
            {!pending && !error && !drafts.length && <p className="text-sm text-muted-foreground">{t("peerDrafts.empty")}</p>}
            <ul className="max-h-[22dvh] divide-y overflow-y-auto empty:hidden">
              {drafts.map((row) => <li key={row.id}>
                <button type="button" className="w-full break-words py-2 text-left text-sm" onClick={() => { setError(""); setSelected(row.id) }}>
                  <span className="font-medium">{row.title}</span>
                  <span className="block text-xs text-muted-foreground">{row.device_name || row.device_id}{row.sent_at || row.sent ? ` · ${t("peerDrafts.sent")}` : ""}</span>
                </button>
              </li>)}
            </ul>
            <div className="flex gap-2">
              {next && <Button type="button" variant="outline" className="min-h-9 px-3 text-xs" disabled={pending}
                onClick={() => read(next)}>{t("peerDrafts.more")}</Button>}
              <Button type="button" variant="outline" className="min-h-9 px-3 text-xs" disabled={pending}
                onClick={() => read()}>{t("peerDrafts.refresh")}</Button>
            </div>
          </>
        )}
      </section>}
    </>
  )
}
