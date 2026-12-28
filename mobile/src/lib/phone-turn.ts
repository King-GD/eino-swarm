import { phoneOCRLabel } from "@/lib/ocr"
import type { ComposerExtra } from "@/components/composer"
import type { InsertMode } from "../../../frontend/src/lib/delivery-mode"

import { LinkFault, linkError, remoteError } from "./client"
import type { RemoteLink } from "./link"
import { inputOp, OpAnswer, OpContinue, OpDeliver, OpFollowupDrop, OpFollowupSelection, OpFollowupSteer, OpRetryFailed, OpSend, type FollowupView, type RemoteRequest, type RemoteResponse } from "./rpc"
import { t } from "./i18n"
import type { PhoneView } from "./session"
import { markRunning, withFollowupSnapshot } from "./session"
import { sendComposed } from "./turn-send"
import { draftFailure } from "./planning-draft"
import { pcWebSelection } from "./pc-web-execution"
import { gatewayImageCode } from "./paired-image-generation"
import { imageGenerationLabel } from "./image-generation-labels"
import type { ContinuePauseTarget } from "./iteration-limit"

type TurnDeps = {
  planningThread?: string
  link: () => RemoteLink | null
  view: () => PhoneView
  commit: (view: PhoneView) => void
  fail: (err: unknown) => void
  setError: (message: string) => void
  setPending: (pending: boolean) => void
  refreshModels?: () => void | Promise<void>
}

// Watch can advance before React has replaced a handler from a planning
// screen. Either observation restricts a submission from that conversation.
function requiresPlanning(deps: Pick<TurnDeps, "planningThread">, view: PhoneView, threadId: string) {
  return deps.planningThread === threadId || (view.detail?.id === threadId && view.detail.plan_on === true)
}

export function reasoningRefusal(response: RemoteResponse, refreshModels?: TurnDeps["refreshModels"]) {
  if (response.code !== "reasoning_effort_unsupported") return undefined
  void refreshModels?.()
  return t("reason.unsupported")
}

export async function continuePhoneTurn(link: RemoteLink | null, threadId: string, proceed: boolean, target?: ContinuePauseTarget): Promise<void> {
  if (!link?.alive()) throw new Error(linkError(new LinkFault("offline", "network")))
  let response
  try { response = await link.rpc({ op: OpContinue, thread_id: threadId, continue: proceed, ...target }) }
  catch (err) { throw new Error(linkError(err)) }
  if (!response.ok) throw new Error(remoteError(response.error || response.code || ""))
}

export async function retryPhoneTurn(deps: Pick<TurnDeps, "link" | "view" | "refreshModels">, threadId: string, turnId: string): Promise<void> {
  const link = deps.link()
  const view = deps.view()
  if (!link?.alive()) throw new Error(linkError(new LinkFault("offline", "network")))
  if (view.threadId !== threadId || view.detail?.running || !view.caughtUp || view.retryableTurnId !== turnId) {
    throw new Error(t("thread.retryUnavailable"))
  }
  let reply
  try {
    reply = await link.rpc({ op: OpRetryFailed, thread_id: threadId, expected_turn_id: turnId })
  } catch (error) {
    throw new Error(linkError(error))
  }
  if (!reply.ok) {
    if (reply.code === "no_failed_turn") throw new Error(t("thread.retryUnavailable"))
    throw new Error(phoneOCRLabel(reply.code) ?? reasoningRefusal(reply, deps.refreshModels) ?? remoteError(reply.error || reply.code || ""))
  }
}

export async function answerPhoneQuestion(
  deps: Pick<TurnDeps, "link" | "setError" | "setPending" | "planningThread" | "view">,
  threadId: string,
  answer: Pick<RemoteRequest, "text" | "call_id" | "answers" | "expected_turn_id">,
) {
  const target = deps.link()
  const planning = requiresPlanning(deps, deps.view(), threadId)
  if (!target?.alive()) {
    const message = linkError(new LinkFault("offline", "network"))
    if (answer.answers === undefined) deps.setError(message)
    throw draftFailure(new Error(message), planning)
  }
  deps.setPending(true)
  let response
  try {
    response = await target.rpc({ ...inputOp(OpAnswer, planning), thread_id: threadId, ...answer })
  } catch (error) {
    const message = linkError(error)
    if (answer.answers === undefined) deps.setError(message)
    throw draftFailure(new Error(message), planning)
  } finally {
    deps.setPending(false)
  }
  if (!response.ok) {
    const message = deliveryError(response)
    if (answer.answers === undefined) deps.setError(message)
    throw draftFailure(new Error(message), planning || response.code === "plan_changed")
  }
}

type SelectedFollowup = Pick<FollowupView, "id" | "seq">

export function sendPhoneQueue(deps: TurnDeps, op: typeof OpFollowupSteer | typeof OpFollowupDrop, threadId: string, item: SelectedFollowup) {
  return submitSelection(deps, threadId, item, { action: op })
}

export function deliverPhoneFollowup(deps: TurnDeps, threadId: string, item: SelectedFollowup, mode: InsertMode, turnId: string) {
  return submitSelection(deps, threadId, item, { action: OpDeliver, mode, turnId })
}

// A new operation makes an older PC refuse instead of ignoring a revision.
// Capture the displayed row, even if Watch already holds a newer one.
async function submitSelection(
  deps: TurnDeps,
  threadId: string,
  item: SelectedFollowup,
  choice: { action: typeof OpFollowupSteer | typeof OpFollowupDrop } | { action: typeof OpDeliver; mode: InsertMode; turnId: string },
) {
  const target = deps.link()
  if (!target?.alive()) {
    deps.setError(linkError(new LinkFault("offline", "network")))
    return
  }
  const before = deps.view()
  const planning = choice.action !== OpFollowupDrop && requiresPlanning(deps, before, threadId)
  try {
    const response = await target.rpc({
      op: OpFollowupSelection, thread_id: threadId, followup_id: item.id,
      selection: { action: choice.action, seq: item.seq, ...(planning ? { planning_only: true } : {}) },
      ...(choice.action === OpDeliver ? { mode: choice.mode, expected_turn_id: choice.turnId } : {}),
    })
    const view = deps.view()
    if (deps.link() !== target || view.threadId !== threadId) return
    if (!response.ok) {
      if (response.code === "followup_changed") {
        const next = followupsFromReply(view, before.followups, response)
        if (next !== view) deps.commit(next)
      }
      deps.setError(deliveryError(response))
      return
    }
    const next = followupsFromReply(view, before.followups, response, item)
    if (next !== view) deps.commit(next)
  } catch (e) {
    deps.fail(e)
  }
}

export async function sendPhoneTurn(
  deps: TurnDeps,
  op: string,
  threadId: string,
  text: string,
  extra?: ComposerExtra,
  insertion?: { mode: InsertMode; turnId: string },
) {
  const target = deps.link()
  const before = deps.view()
  const planning = requiresPlanning(deps, before, threadId)
  if (!target?.alive()) {
    deps.setError(linkError(new LinkFault("offline", "network")))
    throw draftFailure(new Error("offline"), planning)
  }
  deps.setPending(true)
  try {
    const request = { ...inputOp(op, planning), thread_id: threadId, text, ...await pcWebSelection(target), ...(op === OpDeliver ? {
      mode: insertion?.mode ?? ("queue" as const), expected_turn_id: insertion?.turnId,
    } : {}) }
    const rpc = (req: Parameters<typeof target.rpc>[0]) => target.rpc(req)
    let r = await sendComposed(rpc, request, extra)
    // An older PC can still send ordinary text using its legacy default.
    // Its attachment send would steer, so it needs an explicit upgrade.
    if (!planning && op === OpDeliver && r.code === "unknown_op" && !insertion && !extra?.files.length && !extra?.images.length) {
      r = await sendComposed(rpc, { ...request, op: OpSend }, extra)
    }
    if (!r.ok) {
      const imageCode = gatewayImageCode(r.code)
      deps.setError(phoneOCRLabel(r.code) ?? reasoningRefusal(r, deps.refreshModels) ?? (imageCode ? imageGenerationLabel(imageCode) : deliveryError(r)))
      throw draftFailure(new Error("refused"), planning || r.code === "plan_changed")
    }
    const view = deps.view()
    if (deps.link() !== target || view.threadId !== threadId) return
    const next = (op === OpSend || r.delivery?.turn_id && !r.delivery.steer_seq) && view.lastSeq === before.lastSeq ? markRunning(view) : view
    deps.commit(followupsFromReply(next, before.followups, r))
  } catch (e) {
    if (!(e instanceof Error && (e.message === "refused" || e.message === "offline"))) deps.fail(e)
    throw draftFailure(e, planning)
  } finally {
    deps.setPending(false)
  }
}

function followupsFromReply(
  view: PhoneView,
  before: PhoneView["followups"],
  reply: RemoteResponse,
  removed?: SelectedFollowup,
): PhoneView {
  if (reply.followup_snapshot || view.followups === before && reply.followups) return withFollowupSnapshot(view, reply)
  // A snapshot read can fail after the PC has applied the selection.
  // That acknowledgement covers only the displayed revision.
  if (!removed) return view
  const followups = view.followups.filter((row) => row.id !== removed.id || row.seq !== removed.seq)
  return followups.length === view.followups.length ? view : { ...view, followups }
}

function deliveryError(response: RemoteResponse) {
  if (response.code === "followup_changed") return t("delivery.queueChanged")
  if (response.code === "plan_changed") return t("delivery.planChanged")
  if (response.code === "followup_planning_required") return t("delivery.planningRequired")
  if (response.code === "delivery_turn_changed") return t("delivery.turnChanged")
  if (response.code === "unknown_op") return t("delivery.updatePC")
  return remoteError(response.error || response.code || "")
}
