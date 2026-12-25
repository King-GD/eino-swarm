import { create } from "zustand"

import { api, type SideChatExchange } from "@/lib/api"
import type { SelectedMessageRef } from "@/lib/selection"
import { errorMessage } from "@/store/toasts"

export const SIDE_CHAT_QUESTION_BYTES = 4096
const QUOTE_BYTES = 4096
const HISTORY_PAIRS = 4
const encoder = new TextEncoder()

export function sideChatQuestionTooLong(question: string): boolean {
  return encoder.encode(question.trim()).byteLength > SIDE_CHAT_QUESTION_BYTES
}

function clipUTF8(text: string, limit: number): string {
  const bytes = encoder.encode(text)
  if (bytes.length <= limit) return text
  const suffix = "…"
  let end = limit - encoder.encode(suffix).length
  // Leave a whole UTF-8 character before the truncation marker.
  while ((bytes[end] & 0xc0) === 0x80) end--
  return new TextDecoder().decode(bytes.subarray(0, end)) + suffix
}

interface SideChatSession {
  threadId: string
  question: string
  quote: string
  quoteSource?: SelectedMessageRef
  exchanges: SideChatExchange[]
  focus: number
  model?: { provider_id: string; model: string }
  preview?: string
  request?: AbortController
  error?: string
  loaded?: boolean
}

interface SideChatStore {
  sessions: Record<string, SideChatSession>
  openIds: Record<string, boolean>
  session?: SideChatSession
  open: (threadId: string, options?: { question?: string; quote?: string; quoteSource?: SelectedMessageRef }) => boolean
  close: (threadId?: string) => void
  hide: (threadId?: string) => void
  select: (threadId?: string) => void
  reset: () => void
  cancel: () => void
  edit: (question: string) => void
  clearQuote: () => void
  selectModel: (providerId: string, model: string) => void
  ask: () => Promise<void>
}

function blankSession(threadId: string): SideChatSession {
  return { threadId, question: "", quote: "", exchanges: [], focus: 0 }
}

function visibleSession(sessions: Record<string, SideChatSession>, openIds: Record<string, boolean>, threadId?: string) {
  return threadId && openIds[threadId] ? sessions[threadId] : undefined
}

function patchSession(
  set: (partial: Partial<SideChatStore> | ((state: SideChatStore) => Partial<SideChatStore>)) => void,
  threadId: string,
  update: (session: SideChatSession) => SideChatSession,
) {
  set((state) => {
    const current = state.sessions[threadId]
    if (!current) return {}
    const next = update(current)
    const sessions = { ...state.sessions, [threadId]: next }
    return { sessions, session: visibleSession(sessions, state.openIds, state.session?.threadId ?? threadId) }
  })
}

function mergeExchanges(saved: SideChatExchange[], local: SideChatExchange[]): SideChatExchange[] {
  const extras = local.filter((row) => !saved.some((item) => item.question === row.question && item.answer === row.answer))
  return [...saved, ...extras]
}

async function hydrate(threadId: string) {
  try {
    const saved = await api.sideChat(threadId)
    useSideChat.setState((state) => {
      const current = state.sessions[threadId]
      if (!current || current.loaded) return {}
      const next = { ...current, exchanges: mergeExchanges(saved, current.exchanges), loaded: true }
      const sessions = { ...state.sessions, [threadId]: next }
      return { sessions, session: visibleSession(sessions, state.openIds, state.session?.threadId) }
    })
  } catch {
    // Keep the panel usable; the next open retries the saved history.
  }
}

export const useSideChat = create<SideChatStore>((set, get) => ({
  sessions: {},
  openIds: {},
  open: (threadId, { question, quote, quoteSource } = {}) => {
    const previous = get().sessions[threadId]
    if (previous?.request && question) return false
    if (previous && question && previous.question.trim() && get().openIds[threadId]) return false
    const session = previous ?? blankSession(threadId)
    const next = {
      ...session,
      question: question ?? session.question,
      quote: quote === undefined ? session.quote : clipUTF8(quote, QUOTE_BYTES),
      quoteSource: quote === undefined ? session.quoteSource : quote ? quoteSource : undefined,
      focus: session.focus + 1,
    }
    const sessions = { ...get().sessions, [threadId]: next }
    const openIds = { ...get().openIds, [threadId]: true }
    set({ sessions, openIds, session: next })
    if (!next.loaded) void hydrate(threadId)
    return true
  },
  close: (threadId) => {
    get().hide(threadId)
  },
  hide: (threadId) => {
    const id = threadId ?? get().session?.threadId
    if (!id) return
    const openIds = { ...get().openIds, [id]: false }
    set({ openIds, session: get().session?.threadId === id ? undefined : get().session })
  },
  select: (threadId) => {
    set({ session: visibleSession(get().sessions, get().openIds, threadId) })
  },
  reset: () => {
    for (const session of Object.values(get().sessions)) session.request?.abort()
    set({ sessions: {}, openIds: {}, session: undefined })
  },
  cancel: () => {
    const session = get().session
    if (!session?.request) return
    patchSession(set, session.threadId, (current) => ({
      ...current, request: undefined, preview: undefined, focus: current.focus + 1,
    }))
    session.request.abort()
  },
  edit: (question) => {
    const session = get().session
    if (session) patchSession(set, session.threadId, (current) => ({ ...current, question, error: undefined }))
  },
  clearQuote: () => {
    const session = get().session
    if (session) patchSession(set, session.threadId, (current) => ({ ...current, quote: "", quoteSource: undefined }))
  },
  selectModel: (providerId, model) => {
    const session = get().session
    if (session && !session.request) {
      patchSession(set, session.threadId, (current) => ({
        ...current, model: providerId && model ? { provider_id: providerId, model } : undefined,
      }))
    }
  },
  ask: async () => {
    const session = get().session
    const question = session?.question.trim()
    if (!session || session.request || !question || sideChatQuestionTooLong(question)) return
    const request = new AbortController()
    const threadId = session.threadId
    patchSession(set, threadId, (current) => ({ ...current, request, error: undefined }))
    try {
      const { answer } = await api.askSideChat(threadId, {
        question,
        quote: session.quote || undefined,
        quote_source: session.quoteSource,
        history: session.exchanges.slice(-HISTORY_PAIRS),
        ...session.model,
      }, request.signal, (delta, replace) => {
        const current = get().sessions[threadId]
        if (current?.request !== request) return
        patchSession(set, threadId, (row) => ({ ...row, preview: replace ? delta : (row.preview ?? "") + delta }))
      })
      const current = get().sessions[threadId]
      // Cancelling relinquishes this response, including when the transport
      // returns after abort was requested. Navigation keeps the same request.
      if (current?.request !== request) return
      patchSession(set, threadId, (row) => ({
        ...row,
        request: undefined,
        preview: undefined,
        question: "",
        exchanges: [...row.exchanges, { question, answer }],
      }))
    } catch (error) {
      const current = get().sessions[threadId]
      if (current?.request !== request) return
      patchSession(set, threadId, (row) => ({
        ...row, request: undefined, preview: undefined, error: errorMessage(error),
      }))
    }
  },
}))
