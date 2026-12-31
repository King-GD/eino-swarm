export type Line = { id: string; speaker: "user" | "model"; text: string; interrupted?: boolean }

type Part = { type: string; text?: string; transcript?: string }
type Item = { id?: string; type: string; role?: string; name?: string; arguments?: string; call_id?: string; status?: string; content?: Part[] }

export type CallEvent = {
  type: string
  item_id?: string
  item?: Item
  transcript?: string
  text?: string
  session?: { model?: string; tools?: unknown; tool_choice?: unknown }
  response_id?: string
  response?: { id: string; status: string; output?: Item[] }
  delta?: string
}

// Only visible message content is a caption. Never treat a tool payload or
// the model's answer as a transcript of the caller.
export function messageText(item: Item | undefined, role: "assistant" | "user") {
  if (item?.type !== "message" || item.role !== role || !Array.isArray(item.content)) return ""
  return item.content.map(part => {
    if (role === "assistant" && part?.type === "output_text" && typeof part.text === "string") return part.text
    if (part?.type === (role === "assistant" ? "output_audio" : "input_audio") && typeof part.transcript === "string") return part.transcript
    return ""
  }).join("")
}

// Captions are a projection of this socket. A VAD event only reserves order
// for an asynchronous transcript. It never creates a visible row on its own.
export class LiveTranscript {
  private rows = new Map<string, Line | undefined>()
  private active = false
  constructor(private readonly publish: (lines: Line[]) => void) {}

  private visible() {
    return Array.from(this.rows.values()).filter((row): row is Line => !!row)
  }

  enable() {
    this.active = true
    this.publish(this.visible())
  }

  disable(clear = false) {
    this.active = false
    if (clear) this.rows.clear()
    else for (const [id, row] of this.rows) if (!row) this.rows.delete(id)
    this.publish([])
  }

  start(item: string) {
    const id = "user:" + item
    if (!this.active || !item || this.rows.has(id)) return
    // Bound unheard turns separately so background noise cannot evict text.
    const waiting = [...this.rows].filter(([, row]) => !row)
    if (waiting.length >= 32) this.rows.delete(waiting[0][0])
    this.rows.set(id, undefined)
  }

  private set(line: Line, append = false) {
    if (!this.active) return
    const previous = this.rows.get(line.id)?.text
    const text = ((append ? previous ?? "" : "") + line.text).slice(-4096)
    if (!text.trim() || text === previous) return
    this.rows.set(line.id, { ...line, text })
    const visible = this.visible()
    if (visible.length > 32) this.rows.delete(visible.shift()!.id)
    this.publish(visible)
  }

  interrupted(id: string) {
    const current = this.rows.get("model:" + id)
    if (!current || current.interrupted) return
    this.rows.set(current.id, { ...current, interrupted: true })
    if (this.active) this.publish(this.visible())
  }

  typed(text: string) {
    this.set({ id: "typed:" + crypto.randomUUID(), speaker: "user", text })
  }

  answer(id: string, text: string, final = false) {
    this.set({ id: "model:" + id, speaker: "model", text }, !final)
  }

  input(item: string, text: string, final = false) {
    this.set({ id: "user:" + item, speaker: "user", text }, !final)
  }
}
