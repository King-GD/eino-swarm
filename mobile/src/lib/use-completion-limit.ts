import { useCallback, useEffect, useRef, useState } from "react"
import { t } from "./i18n"
import type { RemoteLink } from "./link"
import { OpGetCompletionLimit, OpSetCompletionLimit } from "./rpc"

export function positiveCompletionTokens(text: string): number | null {
  const n = Number(text)
  return /^\d+$/.test(text) && Number.isSafeInteger(n) && n >= 1 ? n : null
}

export function useCompletionLimit(link: RemoteLink | null) {
  const [value, setValue] = useState<number | null>(null)
  const [draft, setDraft] = useState("")
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")
  const [unsupported, setUnsupported] = useState(false)
  const [saved, setSaved] = useState(false)
  const active = useRef(link)
  const generation = useRef(0)
  const loadedLink = useRef<RemoteLink | null>(null)
  const job = useRef<object | null>(null)
  active.current = link

  const reload = useCallback(async () => {
    const target = active.current
    if (job.current) return
    if (!target?.alive()) { setLoading(false); setError(t("completionLimit.disconnected")); return }
    const token = {}; job.current = token
    const gen = ++generation.current
    const current = () => active.current === target && generation.current === gen
    setLoading(true); setError(""); setUnsupported(false); setSaved(false)
    try {
      const r = await target.rpc({ op: OpGetCompletionLimit }, { dropOnTimeout: false })
      if (!current()) return
      const next = r.max_completion_tokens
      if (!r.ok || !Number.isSafeInteger(next) || (next ?? 0) < 1) {
        setUnsupported(r.code === "unknown_op")
        setError(t(r.code === "unknown_op" ? "completionLimit.unsupported" : "completionLimit.loadFailed"))
        return
      }
      loadedLink.current = target
      setValue(next!); setDraft(String(next))
    } catch {
      if (current()) setError(t("completionLimit.loadFailed"))
    } finally {
      if (job.current === token) job.current = null
      if (current()) setLoading(false)
    }
  }, [])

  useEffect(() => {
    generation.current++; job.current = null; loadedLink.current = null
    setValue(null); setDraft(""); setSaving(false); setError(""); setUnsupported(false); setSaved(false)
    void reload()
    return () => { generation.current++; job.current = null }
  }, [link, reload])

  const parsed = positiveCompletionTokens(draft)
  const invalid = draft !== "" && parsed === null
  const changed = value !== null && parsed !== null && parsed !== value
  const save = async () => {
    const target = active.current
    if (job.current || !changed || parsed === null || unsupported || loadedLink.current !== target) return
    if (!target?.alive()) { setError(t("completionLimit.disconnected")); return }
    const token = {}; job.current = token
    const gen = ++generation.current
    const current = () => active.current === target && generation.current === gen
    setSaving(true); setError(""); setSaved(false)
    try {
      const r = await target.rpc({ op: OpSetCompletionLimit, max_completion_tokens: parsed }, { dropOnTimeout: false })
      if (!current()) return
      const next = r.max_completion_tokens
      if (!r.ok || !Number.isSafeInteger(next) || (next ?? 0) < 1) {
        setUnsupported(r.code === "unknown_op")
        setError(t(r.code === "unknown_op" ? "completionLimit.unsupported" : r.code === "bad_request" ? "completionLimit.rejected" : r.code === "save_failed" ? "completionLimit.saveFailed" : "completionLimit.saveUnconfirmed"))
        return
      }
      loadedLink.current = target
      setValue(next!); setDraft(String(next)); setSaved(true)
    } catch {
      if (current()) setError(t("completionLimit.saveUnconfirmed"))
    } finally {
      if (job.current === token) job.current = null
      if (current()) setSaving(false)
    }
  }
  const edit = (text: string) => {
    if (job.current) return
    setDraft(text); setSaved(false); setError("")
  }
  return { value, draft, loading, saving, error, unsupported, saved, invalid, changed, reload, save, edit }
}
