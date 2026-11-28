import { useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { api } from "@/lib/api"
import type { DesktopPeer, PeerDelegation, PeerTransferredFile } from "@/lib/desktop-peers"
import type { MessageKey } from "@/lib/i18n"
import { useT } from "@/lib/use-t"

const statusKeys: Record<string, MessageKey> = {
  pending: "peers.statePending",
  accepted: "peers.stateAccepted",
  running: "peers.stateRunning",
  completed: "peers.stateCompleted",
  failed: "peers.stateFailed",
  cancelled: "peers.stateCancelled",
  unavailable: "peers.unavailable",
}

interface DelegationDraft {
  id: string
  title: string
  text: string
  project_id?: string
  source_thread_id?: string
  files: File[]
}

function lastDelegationKey(device: DesktopPeer) {
  return `zwai.peer.last-delegation.${device.id}.${device.pub}`
}

function lastDelegation(device: DesktopPeer) {
  try {
    return localStorage.getItem(lastDelegationKey(device)) ?? ""
  } catch {
    return ""
  }
}

function rememberDelegation(device: DesktopPeer, id: string) {
  try {
    localStorage.setItem(lastDelegationKey(device), id)
  } catch {
    // Status remains queryable with the ID shown in the dialog.
  }
}

export function PeerActions({ device, projectId, projectName, threadId, sourceThreadId }: {
  device: DesktopPeer
  projectId: string
  projectName?: string
  threadId?: string
  sourceThreadId?: string
}) {
  const t = useT()
  const [action, setAction] = useState<"upload" | "message" | "delegate">()
  const [files, setFiles] = useState<File[]>([])
  const [message, setMessage] = useState("")
  const [messageId, setMessageId] = useState("")
  const [title, setTitle] = useState("")
  const [instructions, setInstructions] = useState("")
  const [attachments, setAttachments] = useState<File[]>([])
  const [preview, setPreview] = useState<DelegationDraft>()
  const [staged, setStaged] = useState<PeerTransferredFile[]>()
  const [attempted, setAttempted] = useState(false)
  const [lookupId, setLookupId] = useState(() => lastDelegation(device))
  const [delegation, setDelegation] = useState<PeerDelegation>()
  const [pending, setPending] = useState(false)
  const [receipt, setReceipt] = useState("")
  const [error, setError] = useState("")
  const controller = useRef<AbortController>(undefined)

  useEffect(() => () => controller.current?.abort(), [])

  async function perform(work: (signal: AbortSignal) => Promise<void>) {
    if (controller.current) return
    const request = new AbortController()
    controller.current = request
    setPending(true)
    setError("")
    setReceipt("")
    try {
      await work(request.signal)
    } catch (err) {
      if (!request.signal.aborted) setError(err instanceof Error ? err.message : String(err))
    } finally {
      if (!request.signal.aborted) {
        controller.current = undefined
        setPending(false)
      }
    }
  }

  function checkStatus() {
    const id = lookupId.trim()
    if (!id) return
    void perform(async (signal) => {
      const result = await api.desktopPeerCommand(device.id, "delegation", { id }, signal)
      if (signal.aborted) return
      setDelegation(result)
      const mayStillStart = !result.turn_id && (result.status === "accepted" || result.status === "pending")
      if (preview?.id === id && !mayStillStart) {
        setPreview(undefined)
        setStaged(undefined)
        setAttachments([])
        setAction(undefined)
      }
    })
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" disabled={pending || attempted && Boolean(preview)}
          onClick={() => setAction("upload")}>{t("peers.upload")}</Button>
        <Button type="button" variant="outline" size="sm" disabled={pending || attempted && Boolean(preview)}
          onClick={() => setAction("message")}>{t("peers.message")}</Button>
        <Button type="button" variant="outline" size="sm" disabled={pending || attempted && Boolean(preview)}
          onClick={() => setAction("delegate")}>{t("peers.delegate")}</Button>
      </div>
      {action === "upload" && (
        <form className="space-y-3 rounded-md border p-3" onSubmit={(event) => {
          event.preventDefault()
          if (!files.length) return
          void perform(async (signal) => {
            const result = await api.sendDesktopPeerFiles(device.id, files, signal)
            if (signal.aborted) return
            setFiles([])
            setAction(undefined)
            setReceipt(t("peers.sentFiles", { device: device.name, count: result.files.length }))
          })
        }}>
          <label className="block space-y-1">
            <span className="text-sm">{t("peers.chooseFiles")}</span>
            <input className="block max-w-full text-sm" type="file" multiple disabled={pending}
              onChange={(event) => setFiles(Array.from(event.currentTarget.files ?? []))} />
          </label>
          <Button type="submit" size="sm" disabled={!files.length || pending}>{t("peers.send")}</Button>
        </form>
      )}
      {action === "message" && (
        <form className="space-y-3 rounded-md border p-3" onSubmit={(event) => {
          event.preventDefault()
          const text = message.trim()
          if (!text) return
          const id = messageId || crypto.randomUUID()
          setMessageId(id)
          void perform(async (signal) => {
            await api.desktopPeerCommand(device.id, "message", { id, text, thread_id: threadId }, signal)
            if (signal.aborted) return
            setMessage("")
            setMessageId("")
            setAction(undefined)
            setReceipt(t("peers.messageSent", { device: device.name }))
          })
        }}>
          <label className="block space-y-1">
            <span className="text-sm">{t("peers.messageBody")}</span>
            <Textarea value={message} onChange={(event) => {
              setMessage(event.target.value)
              setMessageId("")
            }} disabled={pending} />
          </label>
          <Button type="submit" size="sm" disabled={!message.trim() || pending}>{t("peers.send")}</Button>
        </form>
      )}
      {action === "delegate" && !preview && (
        <form className="space-y-3 rounded-md border p-3" onSubmit={(event) => {
          event.preventDefault()
          if (!title.trim() || !instructions.trim()) return
          setAttempted(false)
          setPreview({
            id: crypto.randomUUID(), title: title.trim(), text: instructions.trim(),
            project_id: projectId || undefined, source_thread_id: sourceThreadId, files: attachments,
          })
        }}>
          <label className="block space-y-1">
            <span className="text-sm">{t("peers.taskTitle")}</span>
            <Input value={title} onChange={(event) => setTitle(event.target.value)} />
          </label>
          <label className="block space-y-1">
            <span className="text-sm">{t("peers.instructions")}</span>
            <Textarea value={instructions} onChange={(event) => setInstructions(event.target.value)} rows={4} />
          </label>
          <label className="block space-y-1">
            <span className="text-sm">{t("peers.attachFiles")}</span>
            <input type="file" multiple className="block max-w-full text-sm"
              onChange={(event) => setAttachments(Array.from(event.currentTarget.files ?? []))} />
          </label>
          {attachments.length > 0 && <AttachmentNames files={attachments} onClear={() => setAttachments([])} />}
          <Button type="submit" size="sm" disabled={!title.trim() || !instructions.trim()}>{t("peers.review")}</Button>
        </form>
      )}
      {action === "delegate" && preview && (
        <section className="space-y-3 rounded-md border p-3" aria-label={t("peers.review")}>
          <p className="text-sm">{t("peers.reviewDescription", { device: device.name })}</p>
          {projectName && <p className="break-words text-sm text-muted-foreground">{t("peers.projects")} · {projectName}</p>}
          <p className="break-words text-sm font-medium">{preview.title}</p>
          <p className="whitespace-pre-wrap break-words text-sm">{preview.text}</p>
          {preview.files.length > 0 && <AttachmentNames files={preview.files} />}
          {attempted && error && <p className="text-sm text-muted-foreground">{t("peers.statusUnknown")}</p>}
          <div className="flex flex-wrap gap-2">
            <Button type="button" size="sm" disabled={pending} onClick={() => {
              void perform(async (signal) => {
                const { files, ...draft } = preview
                let transferred = staged
                if (!transferred && files.length) {
                  transferred = (await api.sendDesktopPeerFiles(device.id, files, signal)).files
                  if (signal.aborted) return
                  if (!transferred || transferred.length !== files.length || transferred.some((file) => !file.done || !file.id || !file.path || !file.sha256)) {
                    throw new Error(t("peers.attachFailed"))
                  }
                  setStaged(transferred)
                }
                setAttempted(true)
                setLookupId(draft.id)
                rememberDelegation(device, draft.id)
                const result = await api.desktopPeerCommand(device.id, "delegate", { ...draft, attachments: transferred }, signal)
                if (signal.aborted) return
                setDelegation(result)
                setPreview(undefined)
                setStaged(undefined)
                setAttachments([])
                setTitle("")
                setInstructions("")
                setAction(undefined)
              })
            }}>{t("peers.confirm")}</Button>
            {!attempted && <Button type="button" variant="outline" size="sm"
              onClick={() => setPreview(undefined)}>{t("peers.edit")}</Button>}
          </div>
        </section>
      )}
      <form className="flex flex-wrap items-end gap-2" onSubmit={(event) => {
        event.preventDefault()
        checkStatus()
      }}>
        <label className="min-w-0 flex-1 space-y-1">
          <span className="text-sm">{t("peers.delegationId")}</span>
          <Input value={lookupId} onChange={(event) => setLookupId(event.target.value)} disabled={pending} />
        </label>
        <Button type="submit" variant="outline" size="sm" disabled={pending || !lookupId.trim()}>{t("peers.checkStatus")}</Button>
      </form>
      {pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {receipt && <p role="status" className="text-sm">{receipt}</p>}
      {delegation && (
        <section aria-label={t("peers.delegationStatus")} aria-live="polite" className="space-y-1 rounded-md border p-3 text-sm">
          <p className="font-medium">{statusKeys[delegation.status] ? t(statusKeys[delegation.status]) : delegation.status}</p>
          <p className="break-all text-xs text-muted-foreground">{delegation.id}</p>
          {delegation.result && <p className="whitespace-pre-wrap break-words">{delegation.result}</p>}
          {delegation.result_truncated && <p className="text-muted-foreground">{t("peers.resultPreview")}</p>}
          {delegation.error && <p className="text-destructive">{delegation.error}</p>}
        </section>
      )}
    </div>
  )
}

function AttachmentNames({ files, onClear }: { files: File[]; onClear?: () => void }) {
  const t = useT()
  return (
    <div className="space-y-1">
      <ul aria-label={t("peers.attachFiles")} className="space-y-1 text-sm">
        {files.map((file, index) => <li className="break-all" key={index}>{file.name}</li>)}
      </ul>
      {onClear && <Button type="button" variant="ghost" size="sm" onClick={onClear}>{t("peers.clearAttachments")}</Button>}
    </div>
  )
}
