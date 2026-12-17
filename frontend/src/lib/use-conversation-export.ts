import { useEffect, useState } from "react"

import {
  conversationAPI, conversationFilename, saveConversationFile,
  type ConversationPreview, type ConversationSelection, type DocumentFormat,
} from "@/lib/conversation-export"
import type { MessageKey } from "@/lib/i18n"
import { useT } from "@/lib/use-t"

type View = "select" | "review" | "manage"

export function useExportDialog(threadID?: string) {
  const t = useT()
  const [view, setView] = useState<View>(threadID ? "select" : "manage")
  const [published, setPublished] = useState(false)
  const [revision, setRevision] = useState(0)
  const [preview, setPreview] = useState<ConversationPreview>()
  const [chosen, setChosen] = useState<Set<number>>(new Set())
  const [includeTitle, setIncludeTitle] = useState(true)
  const [pending, setPending] = useState<DocumentFormat | "share">()
  const [error, setError] = useState<MessageKey>()
  const [notice, setNotice] = useState<MessageKey>()

  useEffect(() => {
    if (!threadID) return
    const controller = new AbortController()
    void conversationAPI.preview(threadID, controller.signal).then(doc => {
      if (controller.signal.aborted) return
      setPreview(doc)
      // A changed preview can include new private messages. Selecting again is deliberate.
      setChosen(revision === 0 ? new Set(doc.messages.map((_, i) => i)) : new Set())
    }).catch(e => {
      if (!controller.signal.aborted) setError(e?.code === "export_too_large" ? "export.sourceSize" : "export.previewFailed")
    })
    return () => controller.abort()
  }, [threadID, revision])

  function switchTo(next: View) {
    setNotice(undefined)
    setError(undefined)
    setPublished(false)
    setView(next)
  }

  function reload() {
    switchTo("select")
    setPreview(undefined)
    setIncludeTitle(false)
    setChosen(new Set())
    setRevision(r => r + 1)
  }

  const total = preview?.messages.length ?? 0
  const busy = !!pending
  const selection: ConversationSelection = {
    revision: preview?.revision ?? "", hide_title: !includeTitle,
    indices: [...chosen].sort((a, b) => a - b),
  }
  const title = includeTitle && preview ? preview.title : ""
  const stale = error === "export.changed"
  const disabled = !chosen.size || busy || stale

  async function download(format: DocumentFormat) {
    if (!threadID || !preview || disabled) return
    setError(undefined)
    setNotice(undefined)
    setPending(format)
    try {
      const blob = await conversationAPI.file(threadID, selection, format, t.locale)
      const status = await saveConversationFile(blob, {
        filename: conversationFilename(title, format), title: t("export.save"), buttonText: t("project.save"),
      })
      if (status !== "cancelled") setNotice(status === "saved" ? "export.saved" : "export.download")
    } catch (cause) {
      const code = (cause as { code?: string })?.code
      setError(code === "export_changed" ? "export.changed" : code === "export_too_large" ? "export.size" : "export.failed")
    } finally {
      setPending(undefined)
    }
  }

  function toggle(index: number) {
    setNotice(undefined)
    setChosen(previous => {
      const next = new Set(previous)
      if (next.has(index)) next.delete(index)
      else next.add(index)
      return next
    })
  }

  function selectAll(select: boolean) {
    setNotice(undefined)
    setChosen(new Set(select ? preview?.messages.map((_, i) => i) : []))
  }

  return {
    view, published, preview, chosen, includeTitle, pending, error, notice, total, busy, title, stale, disabled,
    switchTo, reload, download, toggle, selectAll,
    review: view === "review" && !published && threadID ? { threadID, selection } : undefined,
    setIncludeTitle: (value: boolean) => { setNotice(undefined); setIncludeTitle(value) },
    setSharing: (active: boolean) => setPending(active ? "share" : undefined),
    onPublished: () => setPublished(true),
  }
}
