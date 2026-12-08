import { olderThreadSeed, type MockThread } from "./mock-threads"
import { OpSearchThreads, type RemoteRequest, type RemoteResponse } from "./rpc"

const historicalText = "The coral-envelope decision is recorded."

export function mockSearchThread(): MockThread | undefined {
  if (new URLSearchParams(location.search).get("inbox-search") !== "history") return
  const thread = olderThreadSeed()
  const created_at = new Date().toISOString()
  thread.events = [
    { thread_id: thread.id, turn_id: "older-search-turn", seq: 1, kind: "user_message", text: historicalText, created_at },
    { thread_id: thread.id, turn_id: "newer-search-turn", seq: 2, kind: "user_message", text: "The review is complete.", created_at },
  ]
  return thread
}

export function mockSearchReply(req: Pick<RemoteRequest, "op" | "query">, thread?: MockThread): Pick<RemoteResponse, "ok" | "code" | "search_hits"> {
  if (req.op !== OpSearchThreads || !thread) return { ok: false, code: "unknown_op" }
  const query = req.query?.trim().toLowerCase()
  return {
    ok: true,
    search_hits: query && historicalText.toLowerCase().includes(query)
      ? [{ thread_id: thread.id, title: thread.title, snippet: historicalText, source: "fts" }]
      : [],
  }
}
