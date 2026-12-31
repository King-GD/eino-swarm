// Only the realtime model can propose a call. Never interpret transcripts
// or typed text as commands. The local session handle stays off the wire.
type Definition = {
  name: string
  type: string
  description: string
  parameters: { properties: Record<string, { type: string }>; required?: string[] }
}
export type VoiceOffer = { tools?: Definition[]; tool_session?: string }
type Invocation = { call_id: string; name: string; arguments: string }
export type ToolRunner = (token: string, call: Invocation, signal: AbortSignal) => Promise<string>
export type ToolTask =
  | { phase: "confirm"; task: string }
  | { phase: "running" }
  | { phase: "done"; answer: string }
  | { phase: "failed" }

function checkedArgs(def: Definition, raw?: string) {
  if (typeof raw !== "string" || new TextEncoder().encode(raw).length > 4096) return
  try {
    const args = JSON.parse(raw)
    const { required, properties } = def.parameters
    if (!args || typeof args !== "object" || Array.isArray(args) || required?.some(k => !Object.hasOwn(args, k))) return
    for (const [key, value] of Object.entries(args)) {
      if (!Object.hasOwn(properties, key)) return
      const kind = properties[key].type
      if (kind === "integer" ? !Number.isSafeInteger(value) : typeof value !== kind) return
      if (typeof value === "number" && !Number.isFinite(value)) return
      if (typeof value === "string" && /[\u0000\u200b-\u200f\u202a-\u202e\u2066-\u2069]/.test(value)) return
    }
    // Display and submit exactly the same serialization.
    return JSON.stringify(args)
  } catch { return }
}

export class CallFunctions {
  private defs: Definition[] = []
  private token = ""
  private seen = new Set<string>()
  private pending?: Invocation
  private running = false

  constructor(
    private readonly run: ToolRunner,
    private readonly send: (event:
      | { type: "conversation.item.create"; item: { type: "function_call_output"; call_id: string; output: string } }
      | { type: "response.create" }) => void,
    private readonly display: (value?: ToolTask) => void,
    private readonly signal: AbortSignal,
  ) {}

  offer(session: { tools?: unknown; tool_choice?: unknown }, ticket: VoiceOffer) {
    this.defs = []
    if (session.tool_choice !== "auto" || !Array.isArray(session.tools) || session.tools.length ||
        !ticket.tool_session || !Array.isArray(ticket.tools) || !ticket.tools.length) return {}
    this.token = ticket.tool_session
    this.defs = ticket.tools
    return { tools: this.defs, tool_choice: "auto" }
  }

  receive(items: { type: string; name?: string; call_id?: string; status?: string; arguments?: string }[]) {
    if (!this.defs.length || this.signal.aborted) return
    for (const item of items) {
      const id = item?.call_id
      if (item?.type !== "function_call" || item.status !== "completed" || typeof id !== "string" ||
          !/^[a-zA-Z0-9_-]{1,128}$/.test(id) || this.seen.has(id) || this.seen.size >= 256) continue
      this.seen.add(id)
      const def = this.defs.find(d => d.name === item.name)
      const args = def && checkedArgs(def, item.arguments)
      if (!def || !args || this.pending || this.running) {
        this.reply(id, '{"error":"unavailable"}')
        continue
      }
      this.pending = { call_id: id, name: def.name, arguments: args }
      this.display({ phase: "confirm", task: def.name + " " + args })
    }
  }

  dismiss() {
    if (this.running) return
    if (this.pending) this.reply(this.pending.call_id, '{"error":"declined"}')
    this.pending = undefined
    this.display()
  }

  async approve() {
    if (!this.pending || this.signal.aborted || this.running) return
    const call = this.pending
    this.pending = undefined
    this.running = true
    this.display({ phase: "running" })
    let output: string
    try {
      output = await this.run(this.token, call, this.signal)
      if (this.signal.aborted) return
      if (typeof output !== "string" || new TextEncoder().encode(output).length > 8192) throw new Error("invalid output")
      this.display({ phase: "done", answer: output })
    } catch {
      if (this.signal.aborted) return
      this.display({ phase: "failed" })
      output = '{"error":"tool_failed"}'
    } finally {
      this.running = false
    }
    this.reply(call.call_id, output)
  }

  private reply(id: string, output: string) {
    if (this.signal.aborted) return
    this.send({ type: "conversation.item.create", item: { type: "function_call_output", call_id: id, output } })
    this.send({ type: "response.create" })
  }
}
