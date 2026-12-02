import { useRef, useState } from "react"
import { linkError, remoteError } from "./client"
import { t } from "./i18n"
import type { RemoteLink } from "./link"
import { OpGraphEnrich, OpGraphExtract } from "./rpc"
import { markRunning, type PhoneView } from "./session"

export type GraphReplayMode = "local" | "semantic"

type Submission = { link: RemoteLink; threadId: string; mode: GraphReplayMode }

export type PhoneGraphReplay = {
  pending?: GraphReplayMode
  start: (mode: GraphReplayMode, clearOwner?: string) => Promise<string | undefined>
}

// Keep admission pending in the phone shell while the Work records screen
// closes or changes scope. After admission, the conversation watch owns status.
export function usePhoneGraphReplay(deps: {
  link: () => RemoteLink | null
  view: () => PhoneView
  commit: (view: PhoneView) => void
}, link: RemoteLink | null, threadId: string | null): PhoneGraphReplay {
  const requests = useRef(new Set<Submission>())
  const [pending, setPending] = useState<Submission[]>([])
  const current = (request: Submission) => request.link === link && request.threadId === threadId

  return {
    pending: pending.find(current)?.mode,
    start: async (mode, clearOwner) => {
      if (!link?.alive() || !threadId || deps.link() !== link || deps.view().threadId !== threadId ||
        deps.view().detail?.running || Array.from(requests.current).some(current)) return
      const request = { link, threadId, mode }
      requests.current.add(request)
      setPending(Array.from(requests.current))
      try {
        const options = { dropOnTimeout: false }
        const reply = await link.rpc(mode === "semantic"
          ? { op: OpGraphEnrich, thread_id: threadId }
          : { op: OpGraphExtract, thread_id: threadId, graph_clear: clearOwner ? true : undefined, graph_owner: clearOwner }, options)
        if (reply.code === "unknown_op") return t("workRecords.updatePC")
        if (!reply.ok || !reply.turn_id) return remoteError(reply.error || reply.code || "")
        const view = deps.view()
        const ended = view.events.some((event) => event.turn_id === reply.turn_id && (event.kind === "done" || event.kind === "error")) ||
          view.detail?.turns?.some((turn) => turn.id === reply.turn_id && turn.status !== "running")
        if (deps.link() === link && view.threadId === threadId && !ended) {
          deps.commit(markRunning(view, { turn_id: reply.turn_id, graph_replay_mode: mode }))
        }
      } catch (error) {
        return linkError(error)
      } finally {
        requests.current.delete(request)
        setPending(Array.from(requests.current))
      }
    },
  }
}
