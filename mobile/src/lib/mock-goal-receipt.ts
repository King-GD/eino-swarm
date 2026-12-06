import { goalVerification } from "../../../frontend/src/lib/goal-verification"
import type { Step } from "./mock-turn"
import type { FileChunk, RemoteEvent, RemoteRequest } from "./rpc"

export function insertMockGoalCompletion(steps: Step[], goal: string | undefined, turnId: string): string | undefined {
  const params = new URLSearchParams(location.search)
  if (!goal || params.get("history") !== "goal-complete") return
  const callID = params.get("verified") === "1" ? turnId + "-exec-check" : undefined
  if (callID) {
    steps.splice(-1, 0,
      { kind: "tool_call", agentID: "manager", callID, text: 'exec({"command":"true"})' },
      { kind: "tool_result", agentID: "manager", callID,
        text: '{"full_command":"true","exit_code":0,"failed":false,"status":"exited","stdout":"Original verification output"}' },
    )
  }
  steps.splice(-1, 0, { kind: "goal_complete", agentID: "manager", text: '{"summary":"Current evidence verified."}' })
  return callID
}

export function mockGoalVerificationReceipt(events: RemoteEvent[], request: Pick<RemoteRequest, "thread_id" | "expected_turn_id" | "from_event_seq" | "before">): FileChunk | undefined {
  const completion = events.find(event => event.kind === "goal_complete" && event.seq === request.from_event_seq &&
    event.thread_id === request.thread_id && event.turn_id === request.expected_turn_id)
  if (!completion) return
  const proof = goalVerification(completion)
  const result = proof && events.find(event => event.kind === "tool_result" && event.seq === proof.resultSeq &&
    event.thread_id === completion.thread_id && event.turn_id === completion.turn_id &&
    event.agent_id === "manager" && event.tool_call_id === proof.callId)
  if (!proof || !result?.text) return
  const run = JSON.parse(result.text) as { full_command: string; exit_code: number; stdout?: string; stderr?: string }
  const bytes = new TextEncoder().encode(JSON.stringify({
    call_id: proof.callId, result_seq: proof.resultSeq, command: run.full_command,
    exit_code: run.exit_code, stdout: run.stdout, stderr: run.stderr,
  }))
  const offset = request.before ?? 0
  if (offset < 0 || offset > bytes.length) return
  const data = btoa(Array.from(bytes.subarray(offset), byte => String.fromCharCode(byte)).join(""))
  return {
    path: request.expected_turn_id + ":" + request.from_event_seq, size: bytes.length,
    mime: "application/json", name: "receipt.json", offset, next_offset: bytes.length, data, more: false,
  }
}
