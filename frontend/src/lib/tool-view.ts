import { parseFileChange, type EditDiff } from "./edit-diff"
import type { MessageKey } from "./i18n"
import { memoryChangeView } from "./memory-diff"
import { isMCPTool } from "./mcp-progress"

/** How a built-in tool call should read on one line, and how its payload
 *  should look once expanded. Field names come from the tool schemas — not
 *  from anyone's example query. */

const PRIMARY: Record<string, string[]> = {
  exec: ["command"],
  web_search: ["query"],
  web_fetch: ["url"],
  read: ["file_path"],
  write: ["file_path"],
  edit: ["file_path"],
  ls: ["path"],
  tree: ["path"],
  glob: ["pattern", "path"],
  grep: ["pattern", "path"],
  python_runner: ["code"],
  screenshot: ["path"],
  spawn_agent: ["role"],
  send_message: ["text"],
  resume_agent: ["agent_id"],
  wait_agents: [],
  close_agent: ["agent_id"],
  memory: ["action", "content", "old_text"],
  skill_view: ["name"],
  skill_manage: ["action", "name", "sources"],
  query_history: ["sql"],
}

export type SearchHit = { title: string; url: string; snippet: string }

export type ToolView = {
  summary: string
  summaryKey?: MessageKey
  failed: boolean
  error?: string
  errorKey?: MessageKey
  body: string
  hits?: SearchHit[]
  noticeKey?: MessageKey
  /** Present for edit/write/memory/skill patch. Parsed once so the row and the expanded
   *  body share the same hunk instead of re-parsing the args. */
  diff?: EditDiff
}

export function summariseToolCall(name: string, args: string): string {
  // A query can be a complete retired note. Keep old instructions out of the collapsed row.
  if (name === "read_project_topic") return ""
  const obj = parseObject(args)
  if (name === "memory" || name === "skill_manage" || name === "skill_view") {
    return flatten(summariseMemoryCall(name, obj, args))
  }
  if (!obj) return flatten(args)
  if (name === "read_graph") {
    const fields = Object.entries(obj).map(([key, value]) => `${key}=${JSON.stringify(value)}`)
    return fields.length ? flatten(fields.join(" · ")) : "{}"
  }
  const keys = PRIMARY[name]
  if (keys) {
    const parts = keys.map((k) => asText(obj[k])).filter(Boolean)
    if (parts.length) return flatten(parts.join(" · "))
    return ""
  }
  for (const k of ["command", "query", "url", "file_path", "path", "pattern", "code", "text"]) {
    const v = asText(obj[k])
    if (v) return flatten(v)
  }
  for (const v of Object.values(obj)) {
    const t = asText(v)
    if (t) return flatten(t)
  }
  return flatten(args)
}

/** The raw exec invocation, newlines kept. The one-line summary flattens
 *  this; the expanded body must not, or a heredoc becomes unreadable. */
export function execCommand(args: string): string {
  const obj = parseObject(args)
  if (obj) return typeof obj.command === "string" ? obj.command : asText(obj.command)
  return args
}

/** Separate a literal leading cd for display. Shell expansions, escapes and
 * other control operators stay in the command because their meaning is dynamic. */
export function execPreview(command: string, args: string, workspace: string) {
  const prefix = /^[ \t]*cd[ \t]+(?:--[ \t]+)?(?:'([^'\r\n]+)'|"([^"\\$`!\r\n]+)"|([\w./+-]+))[ \t]*&&[ \t]*(?=[^&|#\s])/.exec(command)
  const target = prefix?.[1] ?? prefix?.[2] ?? prefix?.[3]
  const cwd = parseObject(args)?.cwd
  const base = typeof cwd === "string" && cwd.trim() && cwd !== "." ? cwd : ""
  // A relative cd following an explicit cwd needs both pieces of context.
  const literalCd = target && !target.startsWith("-") && (!base || target.startsWith("/"))
  const path = literalCd ? target : base
  const windows = /^(?:[a-z]:|\\\\)/i.test(workspace)
  const root = windows ? workspace.replaceAll("/", "\\").replace(/\\+$/, "") : workspace.replace(/\/+$/, "")
  const normalized = windows ? path.replaceAll("/", "\\") : path
  const separator = windows ? "\\" : "/"
  const relative = root && normalized.startsWith(root + separator)
    ? normalized.slice(root.length + 1) : undefined
  return {
    command: literalCd && prefix ? command.slice(prefix[0].length) : command,
    directory: !path || path === "." || (root && normalized === root)
      ? undefined : relative === undefined ? path : relative ? "./" + relative : undefined,
  }
}

/** The collapsed tool row is what a human sees without opening it. A refused
 *  memory write that only shows the note being stored looks like a mystery;
 *  the refusal is the thing they need. */
export function toolRowSummary(view: ToolView): string {
  if (!view.failed || !view.error) return view.summary
  const err = flatten(view.error)
  if (!view.summary) return err
  if (view.summary.includes(err)) return view.summary
  return flatten(`${view.summary} · ${err}`)
}

export function imageToolFailed(result?: string, flagged?: boolean): boolean {
  return Boolean(flagged || (result && (errorPrefix(result) || parseObject(result)?.ok === false)))
}

export function viewTool(name: string, args: string, result?: string, flagged?: boolean): ToolView {
  const memory = name === "memory" ? memoryChangeView(args, result, flagged) : undefined
  const diff = memory?.diff ?? parseFileChange(name, args)
  const noticeKey = memory?.noticeKey
  const summary = summariseToolCall(name, args)
  const summaryKey = name === "query_history" && parseObject(args) && !summary ? "tool.historySchema" as const : undefined
  if (result === undefined) {
    return { summary, summaryKey, failed: Boolean(flagged), body: "", diff, noticeKey }
  }
  const prefix = errorPrefix(result)
  if (name === "generate_image") {
    return { summary, failed: imageToolFailed(result, flagged), error: prefix, body: result }
  }
  if (isMCPTool(name)) {
    const mcp = parseMCPResult(result)
    if (mcp) return { summary, failed: Boolean(flagged || mcp.failed), error: mcp.error, errorKey: mcp.errorKey, body: mcp.body }
  }
  if (name === "read_project_topic") {
    const payload = parseObject(result)
    const error = payload?.success === false ? asText(payload.error) || "refused" : prefix
    return { summary, failed: Boolean(flagged || error), error, body: result }
  }
  if (name === "query_history") {
    const obj = parseObject(result)
    const refused = obj?.ok === false
    const detail = isRecord(obj?.error) ? obj.error : undefined
    const error = refused ? asText(detail?.message) || asText(obj?.error) || asText(detail?.code) || "refused" : prefix
    return { summary, summaryKey, failed: Boolean(flagged || prefix || refused), error, body: result }
  }
  if (name === "exec" || name === "python_runner") {
    const run = parseRunResult(result)
    if (run) {
      const failed = Boolean(flagged || run.failed || (run.exitCode !== 0 && run.exitCode !== undefined))
      const body = [run.stdout, run.stderr].filter((s) => s.trim()).join("\n")
      const error = run.error || (failed ? `exit ${run.exitCode ?? "?"}` : undefined)
      return { summary, failed, error, body, diff }
    }
  }
  if (name === "web_search") {
    const hits = parseSearchHits(result)
    if (hits) {
      return { summary, failed: Boolean(flagged || prefix), error: prefix, body: "", hits, diff }
    }
  }
  const failed = Boolean(flagged || prefix)
  if (name === "memory" || name === "skill_manage" || name === "skill_view") {
    const mem = parseMemoryResult(result)
    if (mem) {
      return {
        summary,
        failed: Boolean(flagged || !mem.success),
        error: mem.error || prefix,
        body: diff || noticeKey ? "" : mem.body,
        diff,
        noticeKey,
      }
    }
  }
  // Status sentences (`ok: replaced block`, `Updated file … (N bytes)`) are not the
  // body once we have a hunk — the hunk is. Leaving them in body would
  // paint the same change twice if a later surface dumps view.body.
  return { summary, failed, error: prefix, body: diff ? "" : result, diff, noticeKey }
}

function summariseMemoryCall(
  name: string,
  obj: Record<string, unknown> | undefined,
  raw: string,
): string {
  if (!obj) return flatten(raw)
  if (name === "skill_view") return asText(obj.name)
  const action = asText(obj.action)
  if (name === "skill_manage") {
    const sources = Array.isArray(obj.sources)
      ? obj.sources.map(asText).filter(Boolean).join(", ")
      : ""
    return [action, asText(obj.name), sources].filter(Boolean).join(" · ")
  }
  const preview = asText(obj.content) || asText(obj.old_text)
  return [action, preview].filter(Boolean).join(" · ")
}

function parseMCPResult(raw: string): { failed: boolean; error?: string; errorKey?: MessageKey; body: string } | undefined {
  const obj = parseObject(raw)
  if (!obj) return undefined
  if (isRecord(obj.error) && typeof obj.error.code === "string") {
    return { failed: true, error: obj.error.code.replaceAll("_", " "), body: raw,
      errorKey: obj.error.code === "session_expired" ? "mcp.sessionExpired" : undefined }
  }
  if (!Array.isArray(obj.content)) return undefined
  const parts = obj.content.map((content) => isRecord(content) && content.type === "text" && typeof content.text === "string"
    ? content.text : JSON.stringify(content, null, 2))
  if (obj.structuredContent !== undefined) parts.push(JSON.stringify(obj.structuredContent, null, 2))
  const body = parts.join("\n")
  return { failed: obj.isError === true, error: obj.isError === true ? body || "MCP tool failed" : undefined, body }
}

function parseMemoryResult(raw: string): { success: boolean; error?: string; body: string } | undefined {
  const obj = parseObject(raw)
  if (!obj || typeof obj.success !== "boolean") return undefined
  if (obj.success === false) {
    return { success: false, error: asText(obj.error) || "refused", body: memoryFailureBody(obj) }
  }
  const parts: string[] = []
  const usage = asText(obj.usage)
  if (usage) parts.push(usage)
  if (Array.isArray(obj.entries)) {
    for (const e of obj.entries) {
      const t = asText(e)
      if (t) parts.push(t)
    }
  }
  const name = asText(obj.name)
  if (name) parts.push(name)
  const body = asText(obj.body)
  if (body) parts.push(body)
  return { success: true, body: parts.join("\n") }
}

function memoryFailureBody(obj: Record<string, unknown>): string {
  const entries = Array.isArray(obj.current_entries)
    ? obj.current_entries.map(asText).filter(Boolean)
    : []
  if (entries.length) return entries.join("\n")
  const available = Array.isArray(obj.available)
    ? obj.available.map(asText).filter(Boolean)
    : []
  // Repeating error as the body is how a refused skill_view showed the same
  // line twice. Extra context (what is stored / which skills exist) is the
  // only thing the body is for.
  return available.join("\n")
}

function parseRunResult(raw: string): {
  stdout: string
  stderr: string
  failed: boolean
  exitCode?: number
  error?: string
} | undefined {
  const obj = parseObject(raw)
  if (!obj) return undefined
  if (!("stdout" in obj) && !("stderr" in obj) && !("exit_code" in obj) && !("failed" in obj)) {
    return undefined
  }
  const exitCode = asNumber(obj.exit_code)
  return {
    stdout: asText(obj.stdout),
    stderr: asText(obj.stderr),
    failed: obj.failed === true,
    exitCode,
    error: asText(obj.error) || undefined,
  }
}

function parseSearchHits(raw: string): SearchHit[] | undefined {
  const val = parseJSON(raw)
  if (val === undefined) return undefined
  const rows = Array.isArray(val)
    ? val
    : isRecord(val)
      ? arrayOf(val.results) ?? arrayOf(val.items) ?? arrayOf(val.data)
      : undefined
  if (!rows) return undefined
  const hits: SearchHit[] = []
  for (const row of rows) {
    if (!isRecord(row)) continue
    const title = asText(row.title) || asText(row.name)
    const url = asText(row.url) || asText(row.link) || asText(row.href)
    const snippet =
      asText(row.snippet) ||
      asText(row.summary) ||
      asText(row.body) ||
      asText(row.content) ||
      asText(row.description)
    if (!title && !url && !snippet) continue
    hits.push({ title: title || url, url, snippet })
  }
  return hits.length ? hits : undefined
}

function errorPrefix(raw: string): string | undefined {
  const t = raw.trim()
  if (/^error:/i.test(t)) return t.replace(/^error:\s*/i, "")
  return undefined
}

function parseObject(raw: string): Record<string, unknown> | undefined {
  const v = parseJSON(raw)
  return isRecord(v) ? v : undefined
}

function parseJSON(raw: string): unknown {
  try {
    return JSON.parse(raw)
  } catch {
    return undefined
  }
}

function arrayOf(v: unknown): unknown[] | undefined {
  return Array.isArray(v) ? v : undefined
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return Boolean(v) && typeof v === "object" && !Array.isArray(v)
}

function asText(v: unknown): string {
  if (typeof v === "string") return v.trim()
  if (typeof v === "number" || typeof v === "boolean") return String(v)
  return ""
}

function asNumber(v: unknown): number | undefined {
  if (typeof v === "number" && Number.isFinite(v)) return v
  if (typeof v === "string" && v.trim() && Number.isFinite(Number(v))) return Number(v)
  return undefined
}

function flatten(s: string): string {
  return s.replace(/\s+/g, " ").trim()
}

/** Tools whose successful result means the project's files on disk changed. */
export const MEMORY_WRITE_TOOLS = new Set(["memory", "skill_manage"])

/** A memory/skill tool result that actually wrote something. A duplicate add
 *  reports success with changed: false — that is not a write. */
export function memoryWriteLanded(result?: string): boolean {
  const obj = parseObject(result ?? "")
  if (!obj || obj.success !== true) return false
  return obj.changed !== false
}
