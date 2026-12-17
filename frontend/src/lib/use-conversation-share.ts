import { useEffect, useRef, useState } from "react"

import { conversationAPI, type ConversationSelection, type CreatedLink, type ShareAccount, type ShareSummary } from "@/lib/conversation-export"
import type { MessageKey } from "@/lib/i18n"

const errors: Record<string, MessageKey> = {
  export_changed: "export.changed",
  share_changed: "export.accountChanged",
  share_login: "export.login",
  share_unsupported: "export.unsupported",
  share_unavailable: "export.unavailable",
  share_uncertain: "export.uncertain",
  share_limit: "export.limit",
  share_size: "export.shareSize",
  share_request: "export.request",
}

function shareError(error: unknown, publishing = false): MessageKey {
  const code = (error as { code?: string })?.code
  if (code && Object.hasOwn(errors, code)) return errors[code]
  return publishing ? "export.uncertain" : "export.unavailable"
}

export interface ShareActions {
  target?: { threadID: string; selection: ConversationSelection }
  busy: boolean
  setBusy: (busy: boolean) => void
  onPublished: () => void
}

export function useConversationShare({ target, busy, setBusy, onPublished }: ShareActions) {
  const writing = useRef(false)
  const [account, setAccount] = useState<ShareAccount>()
  const [attempt, setAttempt] = useState(0)
  const [days, setDays] = useState(1)
  const [confirmed, setConfirmed] = useState(false)
  const [created, setCreated] = useState<CreatedLink>()
  const [error, setError] = useState<MessageKey>()
  const [revoked, setRevoked] = useState(false)
  const [revoking, setRevoking] = useState("")

  useEffect(() => {
    const controller = new AbortController()
    void conversationAPI.list(controller.signal).then(data => {
      if (!controller.signal.aborted) setAccount(data)
    }).catch(e => {
      if (!controller.signal.aborted) setError(shareError(e))
    })
    return () => controller.abort()
  }, [attempt])

  function retry() {
    setAccount(undefined)
    setError(undefined)
    setConfirmed(false)
    setRevoking("")
    setRevoked(false)
    setCreated(undefined)
    setAttempt(n => n + 1)
  }

  async function create() {
    if (!target || !confirmed || !account || busy || writing.current || created || revoked || error) return
    writing.current = true
    setBusy(true)
    try {
      const link = await conversationAPI.publish(target.threadID, target.selection, account.account, days, confirmed)
      setCreated(link)
      onPublished()
      setAccount({ ...account, shares: [link, ...account.shares] })
    } catch (cause) {
      setError(shareError(cause, true))
    } finally {
      setConfirmed(false)
      writing.current = false
      setBusy(false)
    }
  }

  async function revoke(item: ShareSummary) {
    if (revoking !== item.id || !account || busy || writing.current) return
    writing.current = true
    setBusy(true)
    setError(undefined)
    setRevoked(false)
    try {
      await conversationAPI.revoke(item.id, account.account)
      setAccount({ ...account, shares: account.shares.filter(s => s.id !== item.id) })
      if (item.id === created?.id) setCreated(undefined)
      setRevoked(true)
    } catch (cause) {
      setError(shareError(cause))
    } finally {
      setRevoking("")
      writing.current = false
      setBusy(false)
    }
  }

  const stale = error === "export.changed"
  const uncertain = error === "export.uncertain" || error === "export.accountChanged" || error === "export.limit"
  return {
    account, days, confirmed, created, error, revoked, revoking, stale, uncertain,
    refresh: retry, create, revoke, setConfirmed, setRevoking,
    changeExpiry: (value: string) => { setDays(Number(value)); setConfirmed(false) },
  }
}
