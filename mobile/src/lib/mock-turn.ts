import type { ImageRef } from "../../../frontend/src/lib/types"
import type { RemoteEvent } from "./rpc"

export type Step = { kind: string; turnID?: string; messageID?: string; text?: string; callID?: string; err?: string; agentID?: string; role?: string; at?: string; sourceThreadID?: string; sourceTurnID?: string; generatedImage?: ImageRef; imageIDs?: string[]; scheduleQuiet?: boolean }

export function mockTurnEvent(threadID: string, seq: number, callID: string | undefined, graphAvailable: boolean, step: Step): RemoteEvent {
  return {
    thread_id: threadID,
    turn_id: step.turnID,
    seq,
    kind: step.kind,
    message_id: step.messageID,
    agent_id: step.agentID,
    source_thread_id: step.sourceThreadID,
    source_turn_id: step.sourceTurnID,
    role: step.role,
    text: step.text ?? "",
    tool_call_id: callID,
    generated_image: step.generatedImage,
    graph_source: graphAvailable && Boolean(step.turnID && step.text && !step.err) &&
      ["user_message", "steer", "agent_message"].includes(step.kind) || undefined,
    has_images: step.imageIDs?.length ? true : undefined,
    image_ids: step.imageIDs,
    err: step.err,
    schedule_quiet: step.scheduleQuiet,
    created_at: step.at ?? new Date().toISOString(),
  }
}

/** A turn the phone can replay: a thought, work, then an answer. Generic on
 *  purpose — this is a rendering fixture, not a task the product knows. */
export function scriptedTurn(prompt: string): Step[] {
  const history = new URLSearchParams(location.search).get("history")
  if (history === "gateway-tools") {
    const call = (id: string, tool_name: string, args: object, failure?: string): Step => ({
      kind: "builtin_tool", agentID: "manager",
      text: JSON.stringify({ type: "aigateway.tool", request_id: "fixture", id, tool_name, arguments: JSON.stringify(args),
        status: failure ? "failed" : "completed", error_code: failure ? "mcp_tool_error" : undefined, error_message: failure }),
    })
    return [
      { kind: "user_message", text: prompt },
      call("one", "记录检索", { progress_message: "核对更新时间" }),
      call("two", "记录检索", { progress_message: "核对历史记录" }, "Input rejected"),
      call("three", "data_005", { value: "example.org", extra: "omit-this" }),
      { kind: "agent_message", text: "核对结束" },
      { kind: "done" },
    ]
  }
  const updates = history === "process"
  return [
    { kind: "user_message", text: prompt },
    { kind: "reasoning_delta", text: "Reading the current shape before touching it." },
    { kind: "reasoning", text: "Reading the current shape before touching it." },
    { kind: "tool_call", text: `read({"file_path":"src/lib/layout.ts"})`, callID: "" },
    { kind: "tool_result", text: "42 lines", callID: "" },
    ...(updates ? [{ kind: "agent_message", text: "The first check passed." }] : []),
    { kind: "tool_call", text: `exec({"command":"npm test -- layout"})`, callID: "" },
    { kind: "tool_result", text: "12 passed", callID: "" },
    { kind: "delta", text: "Here is what changed" },
    {
      kind: "agent_message",
      text: [
        "Here is what changed:",
        "",
        "- the column keeps its width on a narrow screen",
        "- the tail stays pinned while older rows page in",
        "",
        "```chart",
        '{"type":"bar","title":"Counts","x":"item","y":"n","unit":"n","data":[{"item":"a","n":1},{"item":"b","n":3}]}',
        "```",
        "",
        "Run `npm test` to see it green.",
      ].join("\n"),
    },
    { kind: "done" },
  ]
}

/** Isolates the phone's reasoning disclosure from its tool aggregation. */
export function reasoningOnlyTurn(running: boolean): Step[] {
  return [
    // A ready/history snapshot carries durable events, not seq-zero live deltas.
    { kind: "reasoning", agentID: "manager", text: "Reading the current shape before touching it." },
    ...(running ? [] : [
      { kind: "agent_message", agentID: "manager", text: "Here is what changed:" },
      { kind: "done", agentID: "manager" },
    ]),
  ]
}

export function predictionTurn(): Step[] {
  const turnID = "prediction-turn"
  return [
    { kind: "user_message", turnID, text: "Review the current results" },
    { kind: "agent_message", turnID, text: "The review is complete." },
    { kind: "done", turnID },
    { kind: "composer_prediction", turnID, agentID: "composer-prediction", text: "Check the remaining assumptions" },
  ]
}

export function streamedAgentsTurn(): Step[] {
  return [
    { kind: "agent_message", agentID: "manager", text: "Older manager answer" },
    { kind: "user_message", agentID: "manager", text: "Check the current workspace" },
  ]
}

export function hiddenSpawnTurn(waiting: boolean): Step[] {
  return [
    { kind: "agent_message", agentID: "manager", text: "Earlier answer" },
    { kind: "tool_call", agentID: "manager", callID: "hidden-spawn", text: "spawn_agent({})" },
    waiting ? { kind: "done", text: "" } : { kind: "tool_result", agentID: "manager", callID: "hidden-spawn", text: "started" },
  ]
}

// Exercise a host sending a raw lookup in its running row as well as the
// normal transcript containing a settled lookup followed by a pending one.
export function topicPreviewTurn(thread: { action: string }): Step[] {
  thread.action = 'read_project_topic({"query":"retired rule"})'
  return [
    { kind: "tool_call", text: thread.action, callID: "previous" },
    { kind: "tool_result", text: '{"success":true,"items":[{"text":"current rule"}]}', callID: "previous" },
    { kind: "tool_call", text: thread.action, callID: "pending" },
  ]
}
