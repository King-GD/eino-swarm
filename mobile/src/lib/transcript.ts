import { generationEvent, identifiedOutput, recoverLegacyGeneration, type GenerationInterruption } from "./transcript-generation"
import {
  ASK_TOOL,
  parseAskToolArgs,
  completeAskAnswers,
  confirmedAskAnswers,
  parseAskWait,
  splitToolCall,
  type AskQuestion,
} from "./ask"
import type { RemoteEvent } from "./rpc"
import { imageGeneration, imageGenerationIsNewer, type ImageGeneration } from "../../../frontend/src/lib/image-generation"
import { t } from "./i18n"
import { gatewayImageCode } from "./paired-image-generation"
import { imageGenerationLabel } from "./image-generation-labels"
import { iterationConfirmationText, parseIterationConfirmation, settleIterationLimits, type IterationConfirmation } from "./iteration-limit"
import { flatten, jsonPreview, looksPacked } from "./tool-preview"
import { PROJECT_TOPIC_TOOL, scheduleToolNotice } from "./inbox-preview"
import { quietScheduleTurns, scheduleCompletionQuiet, scheduleReportOutcome } from "./schedule"
import { applyAnswerBackoff, modelBackoffNotice, scheduleAnswerBackoff, type ScheduleAnswerBackoff } from "../../../frontend/src/lib/transcript-backoff"
import { goalPauseKey, goalProgress, type GoalProgress } from "../../../frontend/src/lib/goal-progress"
import { goalVerification, type GoalVerification } from "../../../frontend/src/lib/goal-verification"

export type BlockKind =
  | "user"
  | "steer"
  | "answer"
  | "reasoning"
  | "tool"
  | "image_generation"
  | "question"
  | "notice"
  | "spawn"
  | "finish"
  | "error"
  | "turn_end"

import { appendGatewayAgentText, gatewayToolCallID, gatewayToolFailure, gatewayToolStage, type GatewayAgentText } from "./gateway-tool-events"

export type CompactBlock = {
  id: string
  kind: BlockKind
  text: string
  streaming?: boolean
  pending?: boolean
  failed?: boolean
  cancelled?: boolean
  toolName?: string
  toolProgress?: string
  gatewayActivity?: boolean
  gatewayAgent?: GatewayAgentText
  errorCode?: string
  errorMessage?: string
  activityOrder?: number
  callId?: string
  parentCallId?: string
  childTools?: CompactBlock[]
  args?: string
  hasImages?: boolean
  imageIDs?: string[]
  imageGeneration?: ImageGeneration
  questions?: AskQuestion[]
  answers?: Record<string, string>
  waitSeq?: number
  askResultSeq?: number
  turnId?: string
  agentId?: string
  messageId?: string
  reasoningSegment?: number
  writing?: boolean
  sourceSeq?: number
  graphSource?: { threadId: string; turnId: string; seq: number; rawText: string }
  cooldownId?: string
  scheduleCheck?: "fired" | "quiet" | "findings"
  scheduleQuiet?: boolean
  planMarkdown?: boolean
  peerTask?: { threadId?: string; turnId?: string; body: string }
  generation?: GenerationInterruption
  retryNotice?: boolean
  backoff?: ScheduleAnswerBackoff
  confirm?: IterationConfirmation
  goalProgress?: GoalProgress
  goalVerification?: GoalVerification
}

export function applyEvent(blocks: CompactBlock[], ev: RemoteEvent): CompactBlock[] {
  if (ev.kind === "engine_restore" || ev.kind === "worker_progress") return blocks
  if (ev.kind === "image_generation") {
    const next = imageGeneration(ev, ev.generated_image)
    if (!next) return blocks
    const prior = blocks.find((block) => block.imageGeneration?.id === next.id)
    if (!imageGenerationIsNewer(next, prior?.imageGeneration)) return blocks
    if (prior) return blocks.map((block) => block === prior ? { ...block, imageGeneration: next } : block)
    return blocks.concat({
      id: next.id, kind: "image_generation", text: "", turnId: ev.turn_id,
      agentId: ev.agent_id && ev.agent_id !== "manager" ? ev.agent_id : undefined, imageGeneration: next,
    })
  }
  // Filter in the combined list. The per-agent reducer writes back by
  // position and cannot remove rows interleaved with another agent's work.
  if (ev.kind === "failure_continued" && ev.turn_id && (!ev.agent_id || ev.agent_id === "manager")) {
    const kept = blocks.filter(b => b.agentId || b.turnId !== ev.turn_id ||
      !(b.kind === "error" || b.generation || b.retryNotice ||
        b.kind === "notice" && b.text === "Continuing from the failed step."))
    if (ev.text) kept.push({ id: blockId(ev), kind: "notice", text: ev.text, turnId: ev.turn_id, sourceSeq: ev.seq })
    return kept
  }
  if (ev.kind === "model_backoff") {
    const notice = modelBackoffNotice(ev.text)
    const backoff = scheduleAnswerBackoff(ev.text)
    if (!backoff?.recovered && (!notice || "traceOnly" in notice || notice.cooldownId && blocks.some((block) => block.cooldownId === notice.cooldownId))) return blocks
    const id = blockId(ev)
    if (blocks.some((block) => block.id === id)) return blocks
    const visible = notice && "text" in notice ? notice : undefined
    return applyAnswerBackoff(blocks, {
      id, kind: "notice", text: visible?.text ?? "", cooldownId: visible?.cooldownId, retryNotice: !backoff, backoff, turnId: ev.turn_id, sourceSeq: ev.seq,
    }, ev.seq, (block) => block.sourceSeq ?? 0)
  }
  if (ev.kind === "resumed" || ev.kind === "restart_resumed") {
    const owners = [...new Set(blocks.map((b) => b.agentId))]
    let next = blocks.slice()
    for (const owner of owners) {
      const own = next.filter((b) => b.agentId === owner)
      const recovered = recoverLegacyGeneration(own, ev)
      if (recovered === own) continue
      const replacements = new Map(recovered.map((b) => [b.id, b]))
      next = next.map((b) => replacements.get(b.id) ?? b).concat(recovered.filter((b) => !own.some((old) => old.id === b.id)))
    }
    return next
  }
  const worker = ev.agent_id && ev.agent_id !== "manager" ? ev.agent_id : undefined
  if (ev.kind === "finished" && worker) {
    const cancelled = cancelledWorkerFinish(worker, ev.err)
    const failed = Boolean(ev.err) && !cancelled
    return blocks.map((b) => b.agentId === worker ? settleWorkerBlock(b, failed) : b)
      .concat({ id: `${worker}:${blockId(ev)}`, kind: "finish", agentId: worker, text: ev.err || ev.text, failed, cancelled })
  }
  if (ev.kind === "cleanup") {
    const settled = applyEventForAgent(blocks.filter((b) => !b.agentId), ev)
    const kept = blocks.filter((b) => b.agentId)
    const closed = phoneAgents(blocks).filter((a) => a.status === "running")
      .map((a) => ({ id: `${a.id}:${blockId(ev)}`, kind: "finish" as const, agentId: a.id, text: "", cancelled: true }))
    return settled.concat(kept.map((b) => settleWorkerBlock(b, false)), closed)
  }
  const positions: number[] = []
  const own = blocks.filter((b, i) => {
    if (b.agentId !== worker) return false
    positions.push(i)
    return true
  })
  const reduced = applyEventForAgent(own, ev)
  const next = blocks.slice()
  for (let i = 0; i < reduced.length; i++) {
    const added = positions[i] === undefined
    let block = worker ? { ...reduced[i], agentId: worker, id: own.some((b) => b.id === reduced[i].id) ? reduced[i].id : `${worker}:${reduced[i].id}` } : reduced[i]
    if (added) block = { ...block, sourceSeq: ev.seq, turnId: block.turnId ?? ev.turn_id }
    // The legacy answer reducer can finish an existing streaming block in
    // place. Use the terminal event as the source, leaving its display row ID
    // and history ordering alone.
    if (reduced[i] !== own[i] && ev.graph_source && ev.turn_id && ev.seq > 0 &&
      ev.text === block.text && (block.kind === "user" || block.kind === "steer" || block.kind === "answer")) {
      block = { ...block, graphSource: { threadId: ev.thread_id, turnId: ev.turn_id, seq: ev.seq, rawText: ev.text } }
    } else if (block.graphSource && block.graphSource.rawText !== block.text) {
      block = { ...block, graphSource: undefined }
    }
    if (added) {
      // Unstored deltas all have sequence zero. Their rendered identities
      // must outlive the stream without colliding with a later model call.
      if (ev.seq <= 0) block = { ...block, id: liveBlockId(next, block.id) }
      next.push(block)
    } else next[positions[i]] = block
  }
  return next
}

function cancelledWorkerFinish(id: string, err?: string): boolean {
  // completeWorker emits this ID-bound prefix only after its own context cancels.
  const prefix = `swarm: agent ${id} cancelled: `
  return Boolean(err?.startsWith(prefix) && err.slice(prefix.length).trim())
}

function liveBlockId(blocks: CompactBlock[], id: string): string {
  let ordinal = blocks.length
  while (blocks.some((block) => block.id === `${id}:live:${ordinal}`)) ordinal++
  return `${id}:live:${ordinal}`
}

function settleWorkerBlock(block: CompactBlock, failed: boolean): CompactBlock {
  if (!block.streaming && !block.pending) return block
  return { ...block, streaming: false, pending: false, failed: failed || block.failed, toolProgress: undefined }
}

function isMCPTool(block: CompactBlock): boolean {
  return block.kind === "tool" && block.toolName?.startsWith("mcp_") === true
}

function matchesMCPCallTurn(block: CompactBlock, turnId?: string): boolean {
  // applyEvent already scopes worker blocks by agent. Their calls can outlive
  // the manager turn whose accumulator originally recorded the call.
  return Boolean(block.agentId) || block.turnId === turnId
}

function settleMCPTool(block: CompactBlock, turnId?: string): CompactBlock {
  if (!isMCPTool(block) || !block.pending || (turnId && block.turnId !== turnId)) return block
  return { ...block, pending: false, toolProgress: undefined }
}

function applyEventForAgent(blocks: CompactBlock[], ev: RemoteEvent): CompactBlock[] {
  const identified = identifiedOutput(blocks, ev)
  if (identified) return identified
  const settled = ev.kind === "turn" ? settleIterationLimits(blocks) :
    ["done", "error", "max_iterations_continued"].includes(ev.kind)
      ? settleIterationLimits(blocks, ev.turn_id, ev.kind === "max_iterations_continued") : blocks
  const next = ev.kind === "spawned" ? recoverLegacyGeneration(settled, ev).slice() : settled.slice()
  switch (ev.kind) {
    case "builtin_tool": {
      let event
      try { event = JSON.parse(ev.text) } catch { return blocks }
      if (event?.type !== "aigateway.tool" || typeof event.tool_name !== "string") return blocks
      const callId = gatewayToolCallID(event.request_id, event.id)
      if (!callId) return blocks
      settleReasoning(next)
      const index = next.findIndex((block) => block.gatewayActivity && block.turnId === ev.turn_id && block.callId === callId)
      const existing = next[index]
      const parentCallId = gatewayToolCallID(event.request_id, event.parent_call_id)
      if (existing && (existing.parentCallId !== parentCallId || existing.toolName !== event.tool_name)) return blocks
      const gatewayAgent = existing?.gatewayAgent ?? (event.agent === true ? {} : undefined)
      let row: CompactBlock = {
        id: existing?.id ?? blockId(ev), kind: "tool", gatewayActivity: true, gatewayAgent, callId, parentCallId, turnId: ev.turn_id,
        activityOrder: existing?.activityOrder ?? ev.seq,
        toolName: event.tool_name, text: gatewayToolStage(event.stage) ||
          (typeof event.message === "string" && event.message) ||
          (typeof event.arguments !== "string" && typeof event.description === "string" ? event.description : ""),
        args: typeof event.arguments === "string" ? event.arguments : undefined,
        pending: event.status === "started" || event.status === "running", failed: event.status === "failed", cancelled: event.status === "cancelled",
        ...gatewayToolFailure(event.status, event.error_code, event.error_message),
      }
      if (event.schema === "agent_reasoning.v2" || event.schema === "agent_output.v2") {
        // A paginated reply can start after the lifecycle event. A typed
        // receipt carries enough identity to reconstruct that invocation.
        if (existing ? !existing.pending : event.agent !== true) return blocks
        const update = appendGatewayAgentText(gatewayAgent, event.schema, event.text, event.event_index, ev.seq)
        if (!update) return blocks
        row = { ...(existing ?? row), gatewayAgent: update }
      }
      if (index < 0) next.push(row)
      else next[index] = row
      return next
    }
    case "ask_ready":
    case "ask_recovered": {
      const card = parseAskWait(ev)
      if (!card) return next
      const i = lastIndex(next, (b) => b.kind === "question" && b.turnId === card.turnId && b.callId === card.callId)
      if (i >= 0) {
        if (completeAskAnswers(next[i].questions ?? [], next[i].answers) ||
            (next[i].waitSeq ?? 0) >= ev.seq || (next[i].askResultSeq ?? 0) >= ev.seq) return next
        next[i] = { ...next[i], ...card, pending: true }
      } else next.push({ id: blockId(ev), kind: "question", text: "", pending: true, ...card })
      return next
    }
    case "generation_interrupted":
    case "generation_recovered":
      return generationEvent(next, ev)
    case "task_message":
      if (!next.some((b) => b.id === blockId(ev))) {
        next.push({ id: blockId(ev), kind: "notice", peerTask: { threadId: ev.source_thread_id, turnId: ev.source_turn_id, body: ev.text ?? "" },
          text: t("notice.peerTask", { id: ev.source_thread_id ?? "", text: ev.text }) })
      }
      return next
    case "user_message":
      if (ev.text.startsWith("This turn is a scheduled check.")) return next
      next.push({
        id: blockId(ev),
        kind: "user",
        text: ev.text,
        hasImages: ev.has_images,
        imageIDs: ev.image_ids,
      })
      return next
    case "steer":
      next.push({
        id: blockId(ev), kind: "steer", text: ev.text, pending: ev.role === "human" ? true : undefined,
        hasImages: ev.has_images, imageIDs: ev.image_ids,
      })
      return next
    case "steer_consumed": {
      const seq = Number(ev.text)
      const i = lastIndex(next, (b) => b.kind === "steer" && b.sourceSeq === seq && b.turnId === ev.turn_id)
      if (i >= 0 && next[i].pending === true) next[i] = { ...next[i], pending: false }
      return next
    }
    case "steer_revised": {
      const rev = parseSteerRevision(ev.text)
      if (!rev) return next
      const i = lastIndex(
        next,
        (b) => b.kind === "steer" && b.id.startsWith(`${rev.seq}:`),
      )
      if (i >= 0) next[i] = { ...next[i], text: rev.text }
      return next
    }
    case "reasoning_delta": {
      const i = lastIndex(next, (b) => b.kind === "reasoning" && Boolean(b.streaming))
      if (i >= 0) {
        next[i] = { ...next[i], text: ev.text, streaming: true }
        return next
      }
      next.push({
        id: blockId(ev),
        kind: "reasoning",
        text: ev.text,
        streaming: true,
      })
      return next
    }
    case "reasoning": {
      const i = lastIndex(next, (b) => b.kind === "reasoning" && Boolean(b.streaming))
      if (i >= 0) {
        next[i] = {
          ...next[i],
          text: ev.text || next[i].text,
          streaming: false,
        }
        return next
      }
      if (ev.text) {
        next.push({ id: blockId(ev), kind: "reasoning", text: ev.text })
      }
      return next
    }
    case "delta": {
      settleReasoning(next)
      const i = lastIndex(next, (b) => b.kind === "answer" && Boolean(b.streaming))
      if (i >= 0) {
        next[i] = { ...next[i], text: ev.text }
        return next
      }
      // A late snapshot arrives after the answer was closed. It carries the
      // full text so far; pushing it stacks the same sentence again.
      const tail = tailAnswer(next)
      if (tail >= 0 && answerContinues(next[tail].text, ev.text)) {
        next[tail] = { ...next[tail], text: ev.text, streaming: true }
        return next
      }
      next.push({
        id: blockId(ev),
        kind: "answer",
        text: ev.text,
        streaming: true,
      })
      return next
    }
    case "agent_message": {
      settleReasoning(next)
      const i = lastIndex(next, (b) => b.kind === "answer" && Boolean(b.streaming))
      if (i >= 0) {
        next[i] = {
          ...next[i],
          text: ev.text || next[i].text,
          streaming: false,
        }
        return next
      }
      const tail = tailAnswer(next)
      if (tail >= 0 && ev.text && next[tail].text === ev.text && next[tail].turnId === ev.turn_id) return next
      if (ev.text) {
        next.push({ id: blockId(ev), kind: "answer", text: ev.text })
      }
      return next
    }
    case "tool_call":
    case "tool_call_delta": {
      settleReasoning(next)
      const parsed = splitToolCall(ev.text)
      const composing = ev.kind === "tool_call_delta"
      const mcp = parsed.name.startsWith("mcp_")
      if (parsed.name === ASK_TOOL && composing) return next
      if (parsed.name === ASK_TOOL && (!ev.agent_id || ev.agent_id === "manager") && ev.tool_call_id) {
        const questions = parseAskToolArgs(parsed.args)
        if (!questions) return next
        const i = lastIndex(next, (b) => b.turnId === ev.turn_id && Boolean(b.callId) && b.callId === ev.tool_call_id)
        if (i >= 0) {
          if (next[i].kind === "question") return next
          next[i] = {
            ...next[i],
            kind: "question",
            text: "",
            pending: false,
            callId: ev.tool_call_id,
            turnId: ev.turn_id,
            questions,
          }
          return next
        }
        next.push({
          id: blockId(ev),
          kind: "question",
          text: "",
          pending: false,
          callId: ev.tool_call_id,
          turnId: ev.turn_id,
          questions,
        })
        return next
      }
      if (!composing) {
        const notice = scheduleToolNotice(parsed.name, parsed.args)
        if (notice !== undefined) {
          if (notice) {
            next.push({ id: blockId(ev), kind: "notice", text: notice })
          }
          return next
        }
      }
      const i = lastIndex(next, (b) => {
        if (b.kind !== "tool" || !ev.tool_call_id || b.callId !== ev.tool_call_id) return false
        if ((!mcp && !isMCPTool(b)) || b.turnId === ev.turn_id) return true
        // A parked worker can finish composing the same output in a new manager turn.
        return Boolean(mcp && b.agentId && b.toolName === parsed.name && ev.message_id && b.messageId === ev.message_id)
      })
      if (i >= 0) {
        const prior = next[i]
        if (isMCPTool(prior) && (!prior.pending || (prior.agentId && composing && !prior.writing))) return next
        next[i] = {
          ...next[i],
          text: composing ? ev.text : parsed.name || ev.text,
          toolName: parsed.name || next[i].toolName,
          args: composing ? next[i].args : parsed.args,
          pending: true,
          writing: composing,
          messageId: ev.message_id,
        }
        return next
      }
      if (!parsed.name) return next
      next.push({
        id: blockId(ev),
        kind: "tool",
        text: composing ? ev.text : parsed.name || ev.text,
        toolName: parsed.name,
        args: composing ? "" : parsed.args,
        callId: ev.tool_call_id,
        ...(mcp ? { turnId: ev.turn_id } : {}),
        pending: true,
        writing: composing,
        messageId: ev.message_id,
      })
      return next
    }
    case "tool_result": {
      const i = lastIndex(
        next,
        (b) => Boolean(b.callId) && b.callId === ev.tool_call_id &&
          (b.kind === "question" ? b.turnId === ev.turn_id : !isMCPTool(b) || matchesMCPCallTurn(b, ev.turn_id)),
      )
      if (i >= 0) {
        if (next[i].kind === "question") {
          if (completeAskAnswers(next[i].questions ?? [], next[i].answers)) return next
          const answers = confirmedAskAnswers(next[i].questions ?? [], ev.text, ev.err)
          if (!answers && ev.seq > 0 && ev.seq < Math.max(next[i].waitSeq ?? 0, next[i].askResultSeq ?? 0)) return next
          next[i] = { ...next[i], pending: false, answers, askResultSeq: ev.seq }
          return next
        }
        next[i] = {
          ...next[i],
          pending: false,
          failed: Boolean(ev.err),
          text: ev.text || next[i].text,
          toolProgress: undefined,
        }
      }
      return next
    }
    case "tool_delta": {
      const i = lastIndex(
        next,
        (b) => b.kind === "tool" && (!ev.tool_call_id || b.callId === ev.tool_call_id),
      )
      if (i >= 0 && ev.text) {
        const tool = next[i]
        if (isMCPTool(tool)) {
          if (ev.tool_call_id && matchesMCPCallTurn(tool, ev.turn_id) && tool.pending && !tool.writing) {
            next[i] = { ...tool, toolProgress: ev.text }
          }
        } else next[i] = { ...tool, text: ev.text }
      }
      return next
    }
    case "spawned":
      next.push({
        id: blockId(ev),
        kind: "spawn",
        text: ev.role || ev.agent_id || "",
      })
      return next
    case "cleanup":
      return next.map((b) => settleMCPTool(b))
    case "error":
    case "done": {
      const cancelled = ev.err === "interrupted" || ev.err === "stopped before collecting worker results"
      const pendingStatus = cancelled ? "cancelled" : "unknown"
      const ended: CompactBlock = {
        id: ev.kind === "done" ? blockId(ev) : `${blockId(ev)}:end`, kind: "turn_end", text: ev.created_at,
      }
      const quiet = scheduleCompletionQuiet(next, ev)
      if (quiet !== undefined) ended.scheduleQuiet = quiet
      const settled = next.map((block): CompactBlock => {
        const current = ev.kind === "done" && block.streaming ? { ...block, streaming: false } : block
        if (current.turnId === ev.turn_id && current.imageGeneration?.status === "running") {
          return { ...current, imageGeneration: { ...current.imageGeneration, status: pendingStatus } }
        }
        return settleMCPTool(current, ev.turn_id)
      })
      if (ev.kind === "done" || ev.err?.startsWith("image_generation_") &&
        settled.some((block) => block.turnId === ev.turn_id && block.imageGeneration)) return settled.concat(ended)
      const code = gatewayImageCode(ev.err)
      return settled.concat({ id: blockId(ev), kind: cancelled ? "notice" : "error",
        text: code ? imageGenerationLabel(code) : ev.err || ev.text }, ended)
    }
    case "goal_progress": {
      const progress = goalProgress(ev)
      if (progress) next.push({ id: blockId(ev), kind: "notice", text: t("goal.checklist", { passed: progress.passed, total: progress.total }), goalProgress: progress, turnId: ev.turn_id })
      return next
    }
    case "goal_complete": {
      const notice: CompactBlock = { id: blockId(ev), kind: "notice", text: t("notice.goalCompleted") }
      const verification = goalVerification(ev)
      if (verification) Object.assign(notice, { goalVerification: verification, turnId: ev.turn_id, sourceSeq: ev.seq })
      next.push(notice)
      return next
    }
    case "workers_collection_resumed":
      next.push({ id: blockId(ev), kind: "notice", text: t("notice.collectionContinued") })
      return next
    case "max_iterations": {
      const confirm = parseIterationConfirmation(ev.text)
      if (confirm) {
        next.push({ id: blockId(ev), kind: "notice", turnId: ev.turn_id, text: iterationConfirmationText(confirm), confirm })
        return next
      }
      try {
        const pause = JSON.parse(ev.text ?? "") as { reason?: unknown; automatic_resume?: unknown }
        if (pause?.reason === "workers_uncollected") {
          next.push({ id: blockId(ev), kind: "notice", text: t(pause.automatic_resume === true ? "notice.collectionWaiting" : "notice.collectionPaused") })
          return next
        }
      } catch { /* Older pause events may contain plain text. */ }
      if (ev.text && !looksPacked(ev.text)) next.push({ id: blockId(ev), kind: "notice", text: ev.text })
      return next
    }
    case "max_iterations_continued":
      return next
    case "plan_updated":
      if (ev.text.trim()) next.push({ id: blockId(ev), kind: "notice", text: ev.text, planMarkdown: true })
      return next
    case "goal_capped":
    case "goal_idle": {
      const key = goalPauseKey(ev.text)
      if (key) next.push({ id: blockId(ev), kind: "notice", text: t(key) })
      else if (ev.text && !looksPacked(ev.text)) next.push({ id: blockId(ev), kind: "notice", text: ev.text })
      return next
    }
    case "goal":
    case "goal_blocked":
    case "goal_edited":
    case "goal_resumed":
    case "goal_continued":
    case "plan":
    case "plan_implemented":
    case "plan_cancelled":
    case "compacted":
      // Packed JSON here is a pulse/cap/retry envelope. Desktop never
      // paints it into the chat; a notice would be the elapsed_ms wall.
      if (ev.text && !looksPacked(ev.text)) {
        next.push({ id: blockId(ev), kind: "notice", text: ev.text })
      }
      return next
    case "model_retry": {
      const notice = modelRetryNotice(ev.text)
      if (notice) {
        next.push({ id: blockId(ev), kind: "notice", text: notice, retryNotice: true })
      }
      return next
    }
    case "progress":
      // Live chrome on desktop, not a transcript fact. Pulses are not
      // stored; stacking each one on the phone was a new JSON dump every
      // progress_interval_seconds.
      return next
    case "schedule":
      next.push({ id: blockId(ev), kind: "notice", text: "A wait is armed." })
      return next
    case "schedule_fired": {
      const text = ev.text.trim()
      next.push({
        id: blockId(ev),
        kind: "notice",
        text: !text || looksPacked(text) ? "Scheduled check." : text,
        scheduleCheck: "fired",
      })
      return next
    }
    case "schedule_report": {
      const outcome = scheduleReportOutcome(ev.text)
      if (ev.turn_id && outcome) {
        next.push({ id: blockId(ev), kind: "notice", text: "", scheduleCheck: outcome })
      }
      return next
    }
    case "schedule_skipped":
      return next
    case "schedule_cancelled":
      next.push({ id: blockId(ev), kind: "notice", text: "A wait was cancelled." })
      return next
    case "decision": {
      const text = ev.text.trim()
      if (text) next.push({ id: blockId(ev), kind: "notice", text, turnId: ev.turn_id })
      return next
    }
    case "composer_prediction":
      return next
    default:
      return next
  }
}

export function pendingAsk(blocks: CompactBlock[]): CompactBlock | undefined {
  return [...blocks].reverse().find((b) => b.kind === "question" && b.pending)
}

export type PhoneAgent = {
  id: string
  role: string
  status: "running" | "done" | "failed" | "cancelled"
  blocks: CompactBlock[]
  activity: string
}

const quietScheduleChatKinds = new Set<BlockKind>(["user", "answer", "reasoning", "tool", "notice", "turn_end"])

export function managerBlocks(blocks: CompactBlock[], quiet = quietScheduleTurns(blocks)): CompactBlock[] {
  return blocks.filter((block) => {
    if (block.agentId || block.scheduleCheck === "quiet" || block.scheduleCheck === "findings") return false
    return Boolean(block.peerTask) || !block.turnId || !quiet.has(block.turnId) || !quietScheduleChatKinds.has(block.kind)
  })
}

export function phoneAgents(blocks: CompactBlock[]): PhoneAgent[] {
  const interrupted = new Set(blocks.filter((b) => b.generation && b.messageId).map((b) => `${b.agentId}:${b.messageId}`))
  const agents = new Map<string, PhoneAgent>()
  for (const block of blocks) {
    const id = block.agentId
    if (!id) continue
    let agent = agents.get(id)
    if (!agent) {
      agent = { id, role: id, status: "running", blocks: [], activity: "" }
      agents.set(id, agent)
    }
    if (block.kind === "spawn") {
      agent.role = block.text || agent.role
      agent.status = "running"
    } else if (block.kind === "finish") {
      agent.status = block.cancelled ? "cancelled" : block.failed ? "failed" : "done"
      if (block.failed) agent.activity = block.text.slice(0, 80)
      else if (block.cancelled) agent.activity = ""
    } else if (block.kind === "answer" || block.kind === "reasoning") {
      if (!block.messageId || !interrupted.has(`${id}:${block.messageId}`)) {
        agent.status = "running"
        agent.activity = lastLine(block.text).slice(0, 80)
      }
    } else if (block.kind === "tool") {
      agent.status = "running"
      agent.activity = block.toolName || block.text.slice(0, 80)
    }
    if (block.kind !== "finish" || block.failed || block.cancelled) agent.blocks.push(block)
  }
  return [...agents.values()]
}

function blockId(ev: RemoteEvent): string {
  return `${ev.seq}:${ev.kind}:${ev.tool_call_id ?? ""}`
}

// A classified retry names the side that failed. An older envelope is only
// an attempt counter, so it stays off the chat.
function modelRetryNotice(text: string): string {
  try {
    const body = JSON.parse(text) as { reason?: string }
    switch (body?.reason) {
      case "scheduled_tool_prose":
        return "The model printed a tool call as text. The call did not run. Requesting a correction."
      case "schedule_claim_unverified":
        return "Checking the schedule before reporting it as arranged."
      case "workers_uncollected":
        return "Collecting delegated work before completing this turn."
      case "graph_unrecorded":
        return "Recording this turn's results on the working graph."
      case "context_overflow":
        return "The prompt exceeds the model window. Compressing and trying once."
      case "invalid_tool_json":
        return "The model returned a tool call that was not valid JSON. Retrying."
      case "rate_limited":
        return "The model service is rate limiting requests. Retrying."
      case "model_unavailable":
        return "The model service is unavailable. Retrying."
      case "model_response_invalid":
        return "The model service returned a response that could not be decoded. Retrying."
      case "model_transport":
        return "The connection to the model service dropped. Retrying."
      case "model_read_timeout":
        return "Model response read timed out. Retrying."
      case "model_idle":
        return "The model service stopped sending data. Retrying."
      default:
        return ""
    }
  } catch {
    return ""
  }
}

function parseSteerRevision(text: string): { seq: number; text: string } | undefined {
  const raw = text.trim()
  if (!raw) return
  try {
    const parsed = JSON.parse(raw) as { seq?: unknown; text?: unknown }
    const seq = Number(parsed.seq)
    if (!Number.isInteger(seq) || seq <= 0 || typeof parsed.text !== "string") return
    return { seq, text: parsed.text }
  } catch {
    return
  }
}

function lastIndex(
  blocks: CompactBlock[],
  pred: (b: CompactBlock) => boolean,
): number {
  for (let i = blocks.length - 1; i >= 0; i--) {
    if (pred(blocks[i])) return i
  }
  return -1
}

function settleReasoning(blocks: CompactBlock[]) {
  const i = lastIndex(blocks, (b) => b.kind === "reasoning" && Boolean(b.streaming))
  if (i >= 0) blocks[i] = { ...blocks[i], streaming: false }
}

const ANSWER_BOUNDARY = new Set<BlockKind>([
  "tool",
  "question",
  "user",
  "steer",
  "spawn",
  "error",
])

/** The answer still on the tail, until a later turn of speech starts. */
function tailAnswer(blocks: CompactBlock[]): number {
  for (let i = blocks.length - 1; i >= 0; i--) {
    const kind = blocks[i].kind
    if (ANSWER_BOUNDARY.has(kind)) return -1
    if (kind === "answer") return i
  }
  return -1
}

/** A delta is the text so far. Equal or longer-with-the-same-prefix continues
 *  the bubble. A shorter different start is a new sentence. */
function answerContinues(prev: string, next: string): boolean {
  if (!prev || !next) return false
  return next === prev || next.startsWith(prev)
}

const OMITTED_TOOLS = new Set(["spawn_agent", "close_agent", ASK_TOOL])

export type PhoneItem =
  | { type: "block"; block: CompactBlock }
  | { type: "work"; blocks: CompactBlock[] }

export type PhoneTickerKind =
  | "thinking"
  | "planning"
  | "editing"
  | "reading"
  | "exec"
  | "using"

export type PhoneTicker = {
  kind: PhoneTickerKind
  detail: string
}

/** Bookkeeping the phone never paints. Skipping it keeps a thought and the
 *  next real tool in one fold. */
export function isPhoneOmitted(block: CompactBlock): boolean {
  if (block.gatewayActivity) return false
  if (block.kind === "question") {
    return !block.pending && !completeAskAnswers(block.questions ?? [], block.answers)
  }
  if (block.kind === "spawn" || (block.kind === "finish" && !block.failed && !block.cancelled)) return true
  if (block.kind !== "tool") return false
  const name = block.toolName ?? ""
  if (OMITTED_TOOLS.has(name)) return true
  return scheduleToolNotice(name, block.args || "") === ""
}

function isAlwaysVisible(block: CompactBlock): boolean {
  return (
    block.gatewayActivity === true ||
    block.kind === "user" ||
    block.kind === "steer" ||
    block.kind === "answer" ||
    block.kind === "question" ||
    (block.kind === "finish" && block.cancelled === true) ||
    block.kind === "error" ||
    block.kind === "notice" ||
    block.kind === "turn_end"
  )
}

/** Compact mode (the phone default) folds consecutive thinking and tools.
 *  An answer stays on screen and splits the group. */
export function foldPhoneItems(blocks: CompactBlock[]): PhoneItem[] {
  const items: PhoneItem[] = []
  let group: CompactBlock[] = []
  const flush = () => {
    if (group.length === 0) return
    items.push({ type: "work", blocks: group })
    group = []
  }
  for (const block of groupGatewayAgents(blocks)) {
    if (isPhoneOmitted(block)) continue
    if (isAlwaysVisible(block)) {
      flush()
      items.push({ type: "block", block })
      continue
    }
    if (block.kind === "reasoning" || block.kind === "tool") {
      group.push(block)
      continue
    }
    flush()
    items.push({ type: "block", block })
  }
  flush()
  return items
}

function groupGatewayAgents(blocks: CompactBlock[]): CompactBlock[] {
  if (!blocks.some((block) => block.gatewayAgent)) return blocks
  const callById = new Map<string, CompactBlock>()
  const children = new Map<CompactBlock, CompactBlock[]>()
  const root: CompactBlock[] = []
  const invocation = (block: CompactBlock, id: string) => JSON.stringify([block.turnId, id])
  for (const block of blocks) {
    if (block.gatewayActivity && block.callId) callById.set(invocation(block, block.callId), block)
  }
  for (const block of blocks) {
    if (block.gatewayActivity && !block.gatewayAgent && block.parentCallId) {
      // A replay page can contain a fetch before the only retained receipt
      // for its parent search. Resolve ancestry from the whole page.
      const seen = new Set([block])
      let delegate = callById.get(invocation(block, block.parentCallId))
      while (delegate && !delegate.gatewayAgent && delegate.parentCallId && !seen.has(delegate)) {
        seen.add(delegate)
        delegate = callById.get(invocation(block, delegate.parentCallId))
      }
      if (delegate?.gatewayAgent) {
        const tools = children.get(delegate) ?? []
        tools.push(block)
        children.set(delegate, tools)
        continue
      }
    }
    root.push(block)
  }
  return root.map((block) => children.has(block) ? { ...block, childTools: children.get(block) } : block)
}

export function gatewayAgentRows(block: CompactBlock): CompactBlock[] {
  const parts: CompactBlock[] = (block.gatewayAgent?.parts ?? []).map(({ kind, text, order }) => ({
    id: `${block.id}:${kind}:${order}`, kind, text, activityOrder: order,
  }))
  const sorted = parts.concat(block.childTools ?? []).sort((a, b) => (a.activityOrder ?? 0) - (b.activityOrder ?? 0))
  const rows: CompactBlock[] = []
  for (const row of sorted) {
    const prior = rows.at(-1)
    if (row.kind !== "tool" && prior?.kind === row.kind) prior.text += row.text
    else rows.push(row)
  }
  const last = rows.at(-1)
  if (last?.kind === "answer" && block.pending) last.streaming = true
  return rows
}

const PHONE_TAIL_BLOCKER = new Set(["question", "error"])

/** Quiet gap after a closed answer. The ticker belongs under that text.
 *  A streaming answer is the activity; a question or an error is the tail
 *  instead. A pending tool is not this gap. */
export function phonePlanningTail(items: PhoneItem[], running: boolean): boolean {
  if (!running) return false
  let last = -1
  let blocks: CompactBlock[] | undefined
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (item.type === "block" && item.block.kind === "turn_end") {
      last = -1
      blocks = undefined
      continue
    }
    if (item.type !== "work") continue
    last = i
    blocks = item.blocks
  }
  if (!blocks) return false
  let sawAnswer = false
  for (let i = last + 1; i < items.length; i++) {
    const item = items[i]
    if (item.type !== "block") continue
    const kind = item.block.kind
    if (PHONE_TAIL_BLOCKER.has(kind)) return false
    if (kind !== "answer") continue
    if (item.block.streaming) return false
    sawAnswer = true
  }
  if (!sawAnswer) return false
  return phoneWorkTicker(blocks, true)?.kind === "planning"
}

/** One current activity on the live tail. Idle folds keep the count. */
export function phoneWorkTicker(
  blocks: CompactBlock[],
  running: boolean,
): PhoneTicker | null {
  if (!running) return null
  let pending: CompactBlock | undefined
  let thought: CompactBlock | undefined
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]
    if (!pending && b.kind === "tool" && b.pending) pending = b
    if (!thought && b.kind === "reasoning" && b.streaming) thought = b
  }
  if (pending) return toolTicker(pending)
  if (thought) return { kind: "thinking", detail: lastLine(thought.text) }
  return { kind: "planning", detail: "" }
}

export function formatPhoneTicker(frame: PhoneTicker): string {
  switch (frame.kind) {
    case "planning":
      return t("thread.planningMoves")
    case "thinking":
      return frame.detail.trim() || t("thread.thinking")
    case "editing":
      return t("thread.workEditing", { name: frame.detail })
    case "reading":
      return t("thread.workReading", { name: frame.detail })
    case "exec":
      return t("thread.workExec", { name: frame.detail })
    default:
      return frame.detail
  }
}

function toolTicker(block: CompactBlock): PhoneTicker {
  if (block.toolName === PROJECT_TOPIC_TOOL) return { kind: "using", detail: PROJECT_TOPIC_TOOL }
  if (block.toolProgress) return { kind: "using", detail: lastLine(block.toolProgress) }
  const name = block.toolName || ""
  const preview = jsonPreview(block.args) || jsonPreview(block.text)
  if (name === "read") {
    return { kind: "reading", detail: fileLeaf(preview) || name }
  }
  if (name === "edit" || name === "write") {
    return { kind: "editing", detail: fileLeaf(preview) || name }
  }
  if (name === "exec" || name === "python_runner") {
    return { kind: "exec", detail: flatten(preview) || name }
  }
  const detail = preview && preview !== name ? `${name}  ${preview}` : name
  return { kind: "using", detail }
}

function fileLeaf(path: string): string {
  const s = path.trim().replace(/\\/g, "/")
  if (!s) return ""
  const i = s.lastIndexOf("/")
  return i >= 0 ? s.slice(i + 1) : s
}

function lastLine(text: string): string {
  const lines = text.split("\n").map((row) => row.trim()).filter(Boolean)
  return lines[lines.length - 1] ?? ""
}
