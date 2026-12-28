import { FILTERED_RESPONSE_MESSAGE, MODEL_REQUEST_BLOCKED } from "../../../frontend/src/lib/model-request-blocked"

/** OpenAI-compatible request and stream shapes for a phone that calls the
 *  endpoint itself. Two wires: chat/completions and responses. An empty
 *  thinking level is omitted — a non-reasoning endpoint rejects the field. */

export type ApiStyle = "chat" | "responses"

export type WirePart =
  | { kind: "text"; text: string }
  | { kind: "image"; mediaType: string; dataUrl: string }
  | { kind: "file"; name: string; mediaType: string; dataUrl: string }

export type WireTurn = {
  role: "user" | "assistant"
  parts: WirePart[]
}

export type StreamPiece = { text: string; reasoning: string }

export class ModelCallError extends Error {
  constructor(
    message: string,
    readonly kind: "http" | "timeout" | "abort" | "parse",
  ) {
    super(message)
    this.name = "ModelCallError"
  }
}

export class ResponsesTerminalError extends ModelCallError {
  constructor(readonly status: "incomplete" | "failed", readonly detail: string) {
    super(detail || `responses_${status}`, "http")
  }
}

const LEVELS = new Set(["none", "low", "medium", "high"])

/** Same levels as config.ReasoningEfforts. Anything else is the
 *  model's own default and must not be sent. */
export function normalizeReasoning(raw: string): string {
  const v = raw.trim().toLowerCase()
  return LEVELS.has(v) ? v : ""
}

/** A declaration can include levels a newer client will understand. Preserve
 *  the distinction between a missing declaration and a known empty menu. */
export function reasoningEfforts(raw: unknown): string[] | undefined {
  if (!Array.isArray(raw) || !raw.every(level => typeof level === "string" && level.length > 0 && level.trim() === level)) return undefined
  return [...new Set(raw.filter(level => LEVELS.has(level)))]
}

export function reasoningAllowed(levels: string[] | undefined, raw: string): boolean {
  const level = normalizeReasoning(raw)
  return !level || levels === undefined || levels.includes(level)
}

export function normalizeApiStyle(raw: string): ApiStyle {
  return raw.trim().toLowerCase() === "responses" ? "responses" : "chat"
}

/** Only http(s). A pasted script or file URL must not become a request. */
export function httpBaseURL(raw: string): string | null {
  const text = raw.trim()
  if (!text) return null
  let url: URL
  try {
    url = new URL(text)
  } catch {
    return null
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return null
  if (!url.hostname) return null
  return url.toString().replace(/\/+$/, "")
}

export function modelsURL(baseURL: string): string {
  return baseURL.replace(/\/+$/, "") + "/models"
}

export function completionURL(baseURL: string, api: ApiStyle): string {
  const base = baseURL.replace(/\/+$/, "")
  return base + (api === "responses" ? "/responses" : "/chat/completions")
}

export function chatRequestBody(
  model: string,
  turns: WireTurn[],
  reasoning: string,
  baseURL = "",
): Record<string, unknown> {
  const body: Record<string, unknown> = {
    model,
    stream: true,
    messages: turns.map(chatMessage),
  }
  const effort = normalizeReasoning(reasoning)
  if (effort === "none") Object.assign(body, chatThinkingOffFields(baseURL))
  else if (effort) body.reasoning_effort = effort
  return body
}

// Match the PC provider's Chat Completions dialects. The endpoint
// determines the field even when several providers sell the same model.
function chatThinkingOffFields(baseURL: string): Record<string, unknown> {
  const host = baseURL ? new URL(baseURL).hostname : ""
  if (host === "open.bigmodel.cn" || host === "api.z.ai") {
    return { thinking: { type: "disabled" } }
  }
  if (host === "openrouter.ai") return { reasoning: { enabled: false } }
  if (host.startsWith("dashscope") && host.endsWith(".aliyuncs.com")) return { enable_thinking: false }
  return { reasoning_effort: "none" }
}

export function responsesRequestBody(
  model: string,
  turns: WireTurn[],
  reasoning: string,
  opts?: { summary?: boolean },
): Record<string, unknown> {
  const body: Record<string, unknown> = {
    model,
    stream: true,
    input: turns.map(responsesMessage),
  }
  const effort = normalizeReasoning(reasoning)
  // effort alone can reason and return no readable text. summary is the
  // part the responses API will actually send. A front that rejects the
  // field is retried without it; the default stays on.
  if (effort) {
    body.reasoning =
      effort === "none" || opts?.summary === false ? { effort } : { effort, summary: "auto" }
  }
  return body
}

function chatMessage(turn: WireTurn): Record<string, unknown> {
  const text = joinText(turn.parts)
  const rich = turn.parts.filter((part) => part.kind !== "text")
  if (rich.length === 0) return { role: turn.role, content: text }
  const content: Record<string, unknown>[] = []
  if (text) content.push({ type: "text", text })
  for (const part of rich) {
    if (part.kind === "image") {
      content.push({ type: "image_url", image_url: { url: part.dataUrl } })
    } else if (part.kind === "file") {
      content.push({
        type: "file",
        file: { filename: part.name, file_data: part.dataUrl },
      })
    }
  }
  return { role: turn.role, content }
}

type ResponsesInputPart =
  | { type: "input_text"; text: string }
  | { type: "input_image"; image_url: string }
  | { type: "input_file"; filename: string; file_data: string }

function responsesMessage(turn: WireTurn): { role: WireTurn["role"]; content: string | ResponsesInputPart[] } {
  // A saved reply is a new input message, so plain assistant text uses the
  // string form. Rich history stays in order as input parts.
  if (turn.role === "assistant" && turn.parts.every((part) => part.kind === "text")) {
    return { role: turn.role, content: joinText(turn.parts) }
  }
  const content: ResponsesInputPart[] = []
  for (const part of turn.parts) {
    if (part.kind === "text") {
      if (part.text) content.push({ type: "input_text", text: part.text })
    } else if (part.kind === "image") {
      content.push({ type: "input_image", image_url: part.dataUrl })
    } else {
      content.push({
        type: "input_file",
        filename: part.name,
        file_data: part.dataUrl,
      })
    }
  }
  if (content.length === 0) content.push({ type: "input_text", text: "" })
  return { role: turn.role, content }
}

function joinText(parts: WirePart[]): string {
  return parts
    .filter((part) => part.kind === "text")
    .map((part) => part.text)
    .filter(Boolean)
    .join("\n\n")
}

export type SSEEvent = { event: string; data: string }

export function normalizeNewlines(raw: string): string {
  return raw.replace(/\r\n/g, "\n").replace(/\r/g, "\n")
}

/** Events are split on a blank line. A trailing partial stays in rest so
 *  the next chunk can finish it. */
export function takeSSE(buffer: string): { events: SSEEvent[]; rest: string } {
  const events: SSEEvent[] = []
  let rest = buffer
  for (;;) {
    const cut = rest.indexOf("\n\n")
    if (cut < 0) break
    const raw = rest.slice(0, cut)
    rest = rest.slice(cut + 2)
    const ev = parseSSEBlock(raw)
    if (ev) events.push(ev)
  }
  return { events, rest }
}

function parseSSEBlock(raw: string): SSEEvent | null {
  let event = ""
  const data: string[] = []
  for (const line of raw.split("\n")) {
    if (!line || line.startsWith(":")) continue
    const idx = line.indexOf(":")
    const field = idx < 0 ? line : line.slice(0, idx)
    let value = idx < 0 ? "" : line.slice(idx + 1)
    if (value.startsWith(" ")) value = value.slice(1)
    if (field === "event") event = value
    else if (field === "data") data.push(value)
  }
  if (!event && data.length === 0) return null
  return { event, data: data.join("\n") }
}

const resentMinRunes = 12

const thoughtOpens = [
  { name: "thinking", open: "<thinking>" },
  { name: "think", open: "<think>" },
] as const

/** Pulls a thought the endpoint wrapped in think tags out of the answer.
 *  An unfinished opener stays in the thought. A trailing prefix of an opener
 *  is held back until the next chunk, unless flush is set at the end. */
export function peelThought(raw: string, flush = false): { text: string; reasoning: string } {
  let text = ""
  let reasoning = ""
  let rest = raw
  while (rest) {
    let at = -1
    let open = ""
    let name = ""
    for (const tag of thoughtOpens) {
      const i = rest.indexOf(tag.open)
      if (i >= 0 && (at < 0 || i < at)) {
        at = i
        open = tag.open
        name = tag.name
      }
    }
    if (at < 0) {
      text += rest
      break
    }
    text += rest.slice(0, at)
    const after = at + open.length
    const close = `</${name}>`
    const end = rest.indexOf(close, after)
    if (end < 0) {
      reasoning += rest.slice(after)
      break
    }
    reasoning += rest.slice(after, end)
    rest = rest.slice(end + close.length)
  }
  if (!flush) {
    const held = trailingTagPrefix(text)
    if (held) text = text.slice(0, text.length - held.length)
  }
  return { text, reasoning }
}

function trailingTagPrefix(text: string): string {
  const max = "<thinking>".length - 1
  const start = Math.max(0, text.length - max)
  for (let i = start; i < text.length; i++) {
    const suffix = text.slice(i)
    if (suffix.includes(">")) continue
    if (thoughtOpens.some((tag) => tag.open.startsWith(suffix))) return suffix
  }
  return ""
}

/** A gateway that puts the whole buffer in every chunk must not paint the
 *  sentence again. A one-rune repeat is still a repeat; a sentence-sized
 *  echo is the snapshot. Same rule as signal.absorbChunk. */
export function absorbChunk(prev: string, chunk: string): string {
  if (!chunk) return prev
  if (!prev) return chunk
  if (chunk === prev && [...prev].length >= resentMinRunes) return prev
  if (chunk.length > prev.length && chunk.startsWith(prev)) return chunk
  return prev + chunk
}

/** A JSON reply can contain the letters "data:" inside the answer. Only a
 *  body that starts as an SSE frame is a stream. */
export function looksLikeSSE(raw: string): boolean {
  const line = raw.trimStart()
  return line.startsWith("data:") || line.startsWith("event:")
}

type CompletionData = {
  piece: StreamPiece | "done" | null
  json?: unknown
  /** Undefined unless the frame claims to be a Responses completion. */
  responseCompleted?: boolean
}

/** Decode the stream frame before accepting either its delta or terminal. */
export function decodeCompletionData(data: string, thinkingOff = false, event = ""): CompletionData {
  const trimmed = data.trim()
  if (!trimmed) return { piece: null }
  if (trimmed === "[DONE]") return { piece: "done" }
  let json: unknown
  try {
    json = JSON.parse(trimmed)
  } catch {
    return { piece: null }
  }
  assertNoError(json, event)
  if (thinkingOff) checkThinkingOffUsage(json)
  const root = asRecord(json)
  const kind = stringOf(root?.type)
  const responseCompleted = kind === "response.completed" || event === "response.completed"
    ? (!kind || kind === "response.completed") && (!event || event === "response.completed") &&
      asRecord(root?.response)?.status === "completed"
    : undefined
  return { piece: deltaPiece(json), json, responseCompleted }
}

// Chat Completions can end with [DONE] after a length cap or refusal.
// Only the choice itself can certify a complete transcription or transformation.
export function ocrChatFinished(json: unknown): boolean {
  const choice = firstRecord(asRecord(json)?.choices)
  const payload = asRecord(choice?.delta) ?? asRecord(choice?.message)
  const reason = choice?.finish_reason
  if (reason === "content_filter" || payload?.refusal) throw new ModelCallError(MODEL_REQUEST_BLOCKED, "http")
  if (firstRecord(payload?.tool_calls) || payload?.function_call || (reason != null && reason !== "stop")) {
    throw new ModelCallError("ocr_incomplete", "parse")
  }
  return reason === "stop"
}

export function isCompletedResponsesJSON(json: unknown): boolean {
  const root = asRecord(json)
  return root?.object === "response" && root.status === "completed"
}

export function replyFromJSON(json: unknown, thinkingOff = false): StreamPiece {
  assertNoError(json)
  if (thinkingOff) checkThinkingOffUsage(json)
  const root = asRecord(json)
  const direct = recordPiece(root)
  if (direct.text || direct.reasoning) return direct
  // response.completed wraps the finished reply one level down.
  return recordPiece(asRecord(root?.response))
}

function checkThinkingOffUsage(json: unknown) {
  const root = asRecord(json)
  const usage = asRecord(root?.usage ?? asRecord(root?.response)?.usage)
  const details = asRecord(usage?.completion_tokens_details ?? usage?.output_tokens_details)
  if (typeof details?.reasoning_tokens === "number" && details.reasoning_tokens > 0) {
    throw new ModelCallError("thinking_off_ignored", "parse")
  }
}

function recordPiece(root: Record<string, unknown> | null): StreamPiece {
  const choice = firstRecord(root?.choices)
  const message = asRecord(choice?.message) ?? choice
  const parts = contentParts(message?.content)
  const fromChoice = parts.text || textOf(choice?.text)
  const fromReason =
    parts.reasoning ||
    textish(message?.reasoning_content) ||
    textish(message?.reasoning) ||
    textish(message?.reasoning_details)
  if (fromChoice || fromReason) return { text: fromChoice, reasoning: fromReason }
  const kind = stringOf(root?.type)
  if (kind.endsWith(".done")) {
    const text = stringOf(root?.text)
    if (text) return { text, reasoning: "" }
  }
  return outputPiece(root)
}

export type CatalogModel = { id: string; reasoningEfforts?: string[] }

export function catalogModels(body: unknown): CatalogModel[] {
  const data = asRecord(body)?.data
  if (!Array.isArray(data)) return []
  const efforts = new Map<string, string[] | undefined>()
  for (const row of data) {
    const model = asRecord(row)
    const kind = stringOf(model?.model_type).trim().toLowerCase()
    // Voice and other explicitly classified non-chat models belong to their
    // dedicated controls, while legacy unclassified chat catalogs still work.
    if (kind && kind !== "chat") continue
    const id = stringOf(model?.id).trim()
    if (!id) continue
    // Duplicate IDs cannot prove which route declaration applies.
    efforts.set(id, efforts.has(id) ? undefined : reasoningEfforts(model?.reasoning_efforts))
  }
  return Array.from(efforts, ([id, reasoningEfforts]) => ({ id, reasoningEfforts }))
}

export function errorText(raw: string, status: number): string {
  const trimmed = raw.trim()
  if (!trimmed) return String(status)
  try {
    const message = errorMessage(JSON.parse(trimmed))
    if (message) return clip(message)
  } catch {
    // The body was not JSON. The status line is still the failure.
  }
  return clip(trimmed.replace(/\s+/g, " "))
}

export function redact(message: string, secret: string): string {
  const key = secret.trim()
  if (!key) return message
  return message.split(key).join("•••")
}

function deltaPiece(json: unknown): StreamPiece | null {
  const root = asRecord(json)
  if (!root) return null
  const type = stringOf(root.type)
  if (type.endsWith(".done") || type === "response.completed") return null
  if (type.includes("reasoning")) {
    const extra = typeof root.delta === "string" ? root.delta : textish(root.delta)
    if (extra) return { text: "", reasoning: extra }
  }
  if (typeof root.delta === "string" && (type.includes("output_text") || type === "")) {
    return { text: root.delta, reasoning: "" }
  }
  const choice = firstRecord(root.choices)
  const delta = asRecord(choice?.delta)
  if (!delta) return null
  const parts = contentParts(delta.content)
  const text = parts.text || stringOf(delta.text)
  const reasoning =
    parts.reasoning ||
    textish(delta.reasoning_content) ||
    textish(delta.reasoning) ||
    textish(delta.reasoning_text) ||
    textish(delta.reasoning_details)
  if (!text && !reasoning) return null
  return { text, reasoning }
}

function outputPiece(root: Record<string, unknown> | null): StreamPiece {
  const output = root?.output
  if (!Array.isArray(output)) {
    const text = stringOf(root?.output_text)
    return { text, reasoning: "" }
  }
  let text = ""
  let reasoning = ""
  for (const item of output) {
    const row = asRecord(item)
    if (!row) continue
    if (row.type === "reasoning" || isThoughtKind(stringOf(row.type))) {
      const parts = contentParts(row.content)
      reasoning += summaryText(row.summary) + parts.reasoning + parts.text
      continue
    }
    const parts = contentParts(row.content)
    reasoning += parts.reasoning
    text += parts.text
  }
  return { text, reasoning }
}

function summaryText(summary: unknown): string {
  if (typeof summary === "string") return summary
  if (!Array.isArray(summary)) return ""
  return summary.map((item) => stringOf(asRecord(item)?.text)).join("")
}

function assertNoError(json: unknown, event = "") {
  const root = asRecord(json)
  const type = stringOf(root?.type) || event
  let status = root?.status
  if (type === "response.incomplete") status = "incomplete"
  else if (type === "response.failed") status = "failed"
  else if (root?.object !== "response" && !Array.isArray(root?.output)) status = undefined

  // Classify only terminal frames. Keep non-filtering failures and token
  // limits distinct and prevent a refused call from falling back to Chat.
  const response = asRecord(root?.response) ?? root
  const failure = asRecord(response?.error) ?? response
  if (status === "incomplete" && asRecord(response?.incomplete_details)?.reason === "content_filter") {
    throw new ResponsesTerminalError("incomplete", MODEL_REQUEST_BLOCKED)
  }
  if ((type === "error" || status === "failed") &&
      failure?.code === "server_error" && failure.message === FILTERED_RESPONSE_MESSAGE) {
    throw new ResponsesTerminalError("failed", MODEL_REQUEST_BLOCKED)
  }
  const message = errorMessage(json)
  if (status === "incomplete" || status === "failed") {
    throw new ResponsesTerminalError(status, clip(message || errorMessage(root?.response)))
  }
  if (!message) return
  throw new ModelCallError(clip(message), "http")
}

function errorMessage(json: unknown): string {
  const root = asRecord(json)
  if (!root) return ""
  const type = stringOf(root.type)
  const err = asRecord(root.error)
  if ((err?.code ?? root.code) === "prompt_attack_blocked") return MODEL_REQUEST_BLOCKED
  if (type.includes("failed")) {
    const nested = errorMessage(root.response) || errorMessage(root.error)
    if (nested) return nested
  }
  if (root.error == null && type !== "error") return ""
  if (typeof root.error === "string") return root.error
  return stringOf(err?.message) || stringOf(root.message)
}

function textOf(content: unknown): string {
  return contentParts(content).text
}

function contentParts(content: unknown): { text: string; reasoning: string } {
  if (typeof content === "string") return { text: content, reasoning: "" }
  if (!Array.isArray(content)) return { text: "", reasoning: "" }
  let text = ""
  let reasoning = ""
  for (const part of content) {
    const row = asRecord(part)
    const value = stringOf(row?.text) || stringOf(row?.refusal)
    if (isThoughtKind(stringOf(row?.type))) reasoning += value
    else text += value
  }
  return { text, reasoning }
}

function isThoughtKind(kind: string): boolean {
  return kind.includes("reason") || kind === "thinking" || kind === "thought"
}

function textish(value: unknown): string {
  if (typeof value === "string") return value
  if (Array.isArray(value)) return value.map(textish).join("")
  const row = asRecord(value)
  if (!row) return ""
  return (
    stringOf(row.text) ||
    stringOf(row.reasoning) ||
    stringOf(row.content) ||
    summaryText(row.summary)
  )
}

function asRecord(value: unknown): Record<string, unknown> | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null
  return value as Record<string, unknown>
}

function firstRecord(value: unknown): Record<string, unknown> | null {
  if (!Array.isArray(value) || value.length === 0) return null
  return asRecord(value[0])
}

function stringOf(value: unknown): string {
  return typeof value === "string" ? value : ""
}

function clip(message: string): string {
  const flat = message.replace(/\s+/g, " ").trim()
  return flat.length > 400 ? flat.slice(0, 400) : flat
}
