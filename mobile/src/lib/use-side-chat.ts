import { useCallback, useLayoutEffect, useRef, useState } from "react"
import type { SelectedMessageRef } from "../../../frontend/src/lib/selection"
import { linkFault } from "./client"
import { t } from "./i18n"
import type { RemoteLink } from "./link"
import { clipSideChatQuote, requestSideChat, requestSideChatHistory, SideChatFailure, sideChatQuestionTooLong } from "./remote-side-chat"
import type { SideChatExchange } from "./rpc"

export { SIDE_CHAT_QUESTION_BYTES, sideChatQuestionTooLong } from "./remote-side-chat"

export type SideChatSession = {
  question: string
  quote: string
  quoteSource?: SelectedMessageRef
  exchanges: SideChatExchange[]
  partial: string
  pending: boolean
  error: string
}

type Request = { link: RemoteLink; controller: AbortController }

const sideChatMemory = new Map<string, SideChatSession>()

function memoryKey(owner: string, threadId: string) {
  return `${owner}\0${threadId}`
}

function idleSession(session: SideChatSession): SideChatSession {
  return { ...session, pending: false, partial: "" }
}

export function resetSideChatMemory() {
  sideChatMemory.clear()
}

export function useSideChat(link: RemoteLink | null | undefined, threadId: string, owner: string) {
  const [session, setSession] = useState<SideChatSession | null>(null)
  const active = useRef<Request | null>(null)
  const sessionRef = useRef<SideChatSession | null>(null)
  const hydrateEpoch = useRef(0)
  const linkRef = useRef(link)
  const threadRef = useRef(threadId)
  const ownerRef = useRef(owner)
  sessionRef.current = session
  linkRef.current = link
  threadRef.current = threadId
  ownerRef.current = owner
  const key = memoryKey(owner, threadId)

  const abandon = useCallback(() => {
    const request = active.current
    active.current = null
    request?.controller.abort()
    return Boolean(request)
  }, [])

  const remember = useCallback((next: SideChatSession | null) => {
    if (next) sideChatMemory.set(key, idleSession(next))
    else sideChatMemory.delete(key)
  }, [key])

  useLayoutEffect(() => {
    hydrateEpoch.current++
    setSession(null)
    return () => {
      hydrateEpoch.current++
      abandon()
      const current = sessionRef.current
      if (current) sideChatMemory.set(key, idleSession(current))
    }
  }, [owner, threadId, abandon, key])

  useLayoutEffect(() => {
    hydrateEpoch.current++
    if (active.current && active.current.link !== link && abandon()) {
      setSession(current => current && { ...current, pending: false, partial: "", error: t("sideChat.interrupted") })
    }
  }, [link, abandon])

  const hydrate = () => {
    if (!link?.alive()) return
    const epoch = hydrateEpoch.current
    const startedLink = link
    const startedThread = threadId
    const startedOwner = owner
    void requestSideChatHistory(startedLink, startedThread).then(saved => {
      if (hydrateEpoch.current !== epoch || startedOwner !== ownerRef.current || startedThread !== threadRef.current || startedLink !== linkRef.current) return
      setSession(current => {
        if (!current) return current
        const extras = current.exchanges.filter(row => !saved.some(item => item.question === row.question && item.answer === row.answer))
        const next = { ...current, exchanges: saved.length ? [...saved, ...extras] : current.exchanges }
        remember(next)
        return next
      })
    }).catch(() => undefined)
  }

  const open = (quote?: string, source?: SelectedMessageRef) => setSession(current => {
    if (current && (quote === undefined || current.pending)) return current
    const clipped = quote === undefined ? "" : clipSideChatQuote(quote)
    const selection = { quote: clipped, quoteSource: clipped ? source : undefined }
    const restored = current ?? sideChatMemory.get(key) ?? {
      ...selection, question: "", exchanges: [], partial: "", pending: false, error: "",
    }
    const next = current ? { ...current, ...selection } : { ...restored, ...selection, pending: false, partial: "" }
    remember(next)
    hydrate()
    return next
  })
  const close = () => {
    abandon()
    remember(sessionRef.current)
    setSession(null)
  }
  const cancel = () => {
    if (abandon()) setSession(current => current && { ...current, pending: false, partial: "" })
  }
  const edit = (question: string) => setSession(current => current && !current.pending ? { ...current, question, error: "" } : current)
  const clearQuote = () => setSession(current => current && !current.pending ? { ...current, quote: "", quoteSource: undefined } : current)

  const ask = async () => {
    const question = session?.question.trim()
    if (!link?.alive() || !session || session.pending || active.current || !question || sideChatQuestionTooLong(question)) return
    const request = { link, controller: new AbortController() }
    active.current = request
    setSession({ ...session, pending: true, partial: "", error: "" })
    try {
      const answer = await requestSideChat(link, threadId, question, session.quote, session.exchanges, request.controller.signal, partial => {
        if (active.current === request) setSession(current => current && { ...current, partial })
      }, session.quoteSource)
      if (active.current !== request) return
      if (!link.alive()) throw new SideChatFailure("side_chat_cancelled")
      setSession(current => {
        if (!current) return current
        const next = { ...current, question: "", pending: false, partial: "", exchanges: [...current.exchanges, { question, answer }] }
        remember(next)
        return next
      })
    } catch (error) {
      if (active.current === request) {
        setSession(current => current && { ...current, pending: false, partial: "", error: sideChatError(error) })
      }
    } finally {
      if (active.current === request) active.current = null
    }
  }

  return { session, open, close, cancel, edit, clearQuote, ask }
}

function sideChatError(error: unknown): string {
  const code = error instanceof SideChatFailure ? error.message : linkFault(error).message
  switch (code) {
    case "unknown_op": return t("sideChat.upgrade")
    case "side_chat_busy": return t("sideChat.busy")
    case "side_chat_timeout":
    case "rpc timeout": return t("sideChat.timeout")
    case "side_chat_cancelled": return t("sideChat.interrupted")
    case "login_required": return t("sideChat.loginRequired")
    default: return linkFault(error).kind === "network" ? t("sideChat.interrupted") : t("sideChat.failed")
  }
}
