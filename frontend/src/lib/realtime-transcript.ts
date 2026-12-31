import { monoWAV } from "./pcm-wav"

export type SpeechRecognition = {
  recognize: (wav: Blob, signal: AbortSignal) => Promise<string>
  maxSeconds: number
  maxBytes: number
  label?: string
}
export type Line = { id: string; speaker: "user" | "model"; text: string; status?: "pending" | "failed" }

// Only the visible transcript can send speech to dictation. Keep a short
// pre-roll for the round trip to the server's speech detector. No second mic.
export class LiveTranscript {
  private lines: Line[] = []
  private blocks: Uint8Array[] = []
  private turn = ""
  private part = 0
  private recognition?: SpeechRecognition
  private active = false
  private jobs = new Map<string, AbortController>()
  private limit = 0
  private nativeInput = false
  constructor(private readonly publish: (lines: Line[]) => void) {}

  enable(recognition?: SpeechRecognition) {
    this.active = true
    this.publish(this.lines)
    this.recognition = recognition
    this.limit = recognition ? Math.floor(Math.min(150, recognition.maxSeconds * 10, (recognition.maxBytes - 44) / 4800)) : 0
  }

  disable(clear = false) {
    this.active = false
    this.recognition = undefined
    this.blocks = []
    this.turn = ""
    for (const job of this.jobs.values()) job.abort()
    this.jobs.clear()
    this.lines = clear ? [] : this.lines.filter(row => row.status !== "pending")
    this.publish([])
  }

  private set(line: Line, append = false) {
    if (!this.active) return
    const i = this.lines.findIndex(row => row.id === line.id)
    const text = ((append && i >= 0 ? this.lines[i].text : "") + line.text).slice(-4096)
    const next = { ...line, text }
    this.lines = i < 0 ? [...this.lines.slice(-31), next] : this.lines.map(row => row.id === line.id ? next : row)
    this.publish(this.lines)
  }

  typed(text: string) {
    this.set({ id: "typed:" + crypto.randomUUID(), speaker: "user", text })
  }

  answer(id: string, text: string, final = false) {
    this.set({ id: "model:" + id, speaker: "model", text }, !final)
  }

  input(item: string, text: string, final = false) {
    if (!this.active) return
    this.nativeInput = true
    this.blocks = []
    const id = "user:" + item
    this.jobs.get(id)?.abort()
    this.jobs.delete(id)
    this.set({ id, speaker: "user", text }, !final)
  }

  start(item: string) {
    if (!this.active || !item) return
    this.turn = "user:" + item
    this.part = 0
    if (!this.recognition || this.nativeInput) return
    // A small upload limit can already be full when speech detection arrives.
    if (this.blocks.length && this.blocks.length >= this.limit) this.flush()
    else this.set({ id: this.turn, speaker: "user", text: "", status: "pending" })
  }

  audio(block: Uint8Array) {
    if (!this.active || !this.recognition || this.nativeInput || !(this.limit > 0)) return
    this.blocks.push(block.slice())
    if (!this.turn && this.blocks.length > Math.min(this.limit, 8)) this.blocks.shift()
    if (this.turn && this.blocks.length >= this.limit) this.flush()
  }

  end() {
    if (this.turn && this.recognition && !this.nativeInput) this.flush()
    this.turn = ""
    this.blocks = []
  }

  private flush() {
    const recognition = this.recognition
    if (!recognition) return
    const blocks = this.blocks
    this.blocks = []
    if (this.part && !blocks.length) return
    const id = this.part ? this.turn + "/" + this.part : this.turn
    this.part++
    const update = (text: string, status?: Line["status"]) => this.set({ id, speaker: "user", text, ...(status && { status }) })
    if (!blocks.length || this.jobs.size >= 2) { update("", "failed"); return }
    const data = monoWAV(blocks.length * 2400, 24000)
    const pcm = new Uint8Array(data, 44)
    blocks.forEach((block, index) => pcm.set(block, index * 4800))
    const job = new AbortController()
    this.jobs.set(id, job)
    update("", "pending")
    void recognition.recognize(new Blob([data], { type: "audio/wav" }), job.signal).then(text => {
      if (!job.signal.aborted) update(text)
    }).catch(() => {
      if (!job.signal.aborted) update("", "failed")
    }).finally(() => { if (this.jobs.get(id) === job) this.jobs.delete(id) })
  }
}
