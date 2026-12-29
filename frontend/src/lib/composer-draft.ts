import { api, ApiError } from "./api"
import { emptyPredictionDraft } from "./composer-prediction-policy"
import { readLocalePref, resolveLocale, t } from "./i18n"
import { isPasteImage, visionMIME } from "./paste-image"
import { composerDraftFromStored, type Quote } from "./quote"

export type ComposerDraftState = "editing" | "sending" | "uncertain"
export interface ComposerDraftFile {
  id: string
  name: string
  mime: string
  kind: "file" | "image"
  size: number
  uploaded?: string
  last_modified: number
}
export interface ComposerSelection {
  provider_id?: string
  model?: string
  reasoning_effort?: string
}
export interface ComposerDraftRecord {
  key: string
  revision: number
  text: string
  quotes: Quote[]
  uploads?: string[]
  wire_body?: boolean
  files: ComposerDraftFile[]
  selection?: ComposerSelection
  state: ComposerDraftState
  planning_only?: boolean
  updated_at?: string
}
export interface LocalDraftFile extends ComposerDraftFile { file: File; previewUrl?: string }

export function draftFile(file: File, kind: ComposerDraftFile["kind"]): LocalDraftFile {
  return {
    id: crypto.randomUUID(), name: file.name, mime: kind === "image" ? visionMIME(file) : file.type,
    kind, size: file.size, last_modified: file.lastModified, file,
    previewUrl: kind === "image" ? URL.createObjectURL?.(file) : undefined,
  }
}

export interface LocalComposerDraft extends Omit<ComposerDraftRecord, "files"> { files: LocalDraftFile[] }
export interface ComposerDraftSnapshot {
  // A restored snapshot can deliberately repeat the last sent text.
  restoredAt?: number
  draft: LocalComposerDraft
  loaded: boolean
  loading: boolean
  saving: boolean
  saved: boolean
  error?: string
  conflict?: boolean
  busy?: boolean
}
type DraftFollowup = { id: string; seq: number }
export interface ComposerDraftTransport {
  load: (key: string) => Promise<ComposerDraftRecord>
  file: (key: string, id: string) => Promise<Blob>
  save: (record: ComposerDraftRecord & { from_followup?: DraftFollowup; from_steer_seq?: number; replace_draft?: boolean }, files: Map<string, File>) => Promise<ComposerDraftRecord>
  clear: (key: string, revision: number) => Promise<ComposerDraftRecord>
}
export interface DraftSend { revision: number; generation: number }

const transport: ComposerDraftTransport = {
  load: (key) => api.composerDraft(key),
  file: (key, id) => api.composerDraftFile(key, id),
  save: (draft, files) => api.saveComposerDraft(draft, files),
  clear: (key, revision) => api.deleteComposerDraft(key, revision),
}

function emptyDraft(key: string): LocalComposerDraft {
  return { key, revision: 0, text: "", quotes: [], files: [], state: "editing" }
}
function errorMessage(error: unknown): string { return error instanceof Error ? error.message : String(error) }
function unreadableAttachment(): string { return t(resolveLocale(readLocalePref()), "draft.unreadable") }
function readFileBytes(file: File): Promise<ArrayBuffer> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer) resolve(reader.result)
      else reject(new Error(unreadableAttachment()))
    }
    reader.onerror = () => reject(reader.error ?? new Error(unreadableAttachment()))
    reader.readAsArrayBuffer(file)
  })
}
function revoke(file: LocalDraftFile) { if (file.previewUrl) URL.revokeObjectURL?.(file.previewUrl) }
function recordOf(draft: LocalComposerDraft): ComposerDraftRecord {
  return { ...draft, files: draft.files.map(({ file: _file, previewUrl: _url, ...meta }) => meta) }
}

/** A scope owns its pending writes even after the visible conversation changes.
 *  Only acknowledged revisions are called saved; bytes are uploaded once. */
export class ComposerDraftSession {
  private snapshot: ComposerDraftSnapshot
  private listeners = new Set<() => void>()
  private generation = 0
  private savedGeneration = 0
  private replaceRevision?: number
  private persisted = new Set<string>()
  private loading?: Promise<void>
  private writing?: Promise<void>
  private timer?: ReturnType<typeof setTimeout>
  private reads = new Map<string, Promise<File>>()
  private users = 0
  private collectionQueued = false

  constructor(readonly key: string, private client: ComposerDraftTransport = transport, private onUnused?: () => void) {
    this.snapshot = { draft: emptyDraft(key), loaded: false, loading: false, saving: false, saved: false }
  }
  getSnapshot = () => this.snapshot
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener); this.collectWhenUnused() }
  }
  /** A send owns its source across navigation, not just while it has a subscriber. */
  retain() {
    this.users++
    let released = false
    return () => {
      if (released) return
      released = true
      this.users--
      this.collectWhenUnused()
    }
  }
  private async using<T>(operation: () => Promise<T>): Promise<T> {
    const release = this.retain()
    try { return await operation() } finally { release() }
  }
  private collectWhenUnused() {
    if (!this.onUnused || this.collectionQueued) return
    this.collectionQueued = true
    // React can unsubscribe/resubscribe during the same commit. Neither that
    // handoff nor an operation awaiting a storage ACK can invalidate its files.
    queueMicrotask(() => {
      this.collectionQueued = false
      const state = this.snapshot
      if (this.listeners.size || this.users || this.loading || this.writing || this.timer
          || !state.loaded || !state.saved || state.busy || state.error || state.conflict
          || state.draft.state === "sending" || this.savedGeneration !== this.generation) return
      state.draft.files.forEach(revoke)
      this.onUnused?.()
      this.onUnused = undefined
    })
  }
  private publish(patch: Partial<ComposerDraftSnapshot>) {
    this.snapshot = { ...this.snapshot, ...patch }
    this.listeners.forEach((listener) => listener())
  }

  load(): Promise<void> {
    return this.using(async () => {
      if (this.snapshot.loaded) return Promise.resolve()
      if (this.loading) return this.loading
      this.publish({ loading: true, error: undefined })
      this.loading = this.readStored().then((draft) => {
        this.persisted = new Set(draft.files.map((file) => file.id))
        this.publish({ draft, loaded: true, saved: true })
      }).catch((error: unknown) => {
        this.publish({ error: errorMessage(error) })
        throw error
      }).finally(() => { this.loading = undefined; this.publish({ loading: false }) })
      return this.loading
    })
  }

  private async readStored(): Promise<LocalComposerDraft> {
    const stored = await this.client.load(this.key)
    if (stored.wire_body && stored.uploads?.length && !stored.quotes.length) {
      const { body, quotes } = composerDraftFromStored(stored.text)
      stored.text = body
      stored.quotes = quotes
      delete stored.wire_body
    }
    const files: LocalDraftFile[] = []
    try {
      for (const meta of stored.files) {
        const bytes = await this.client.file(this.key, meta.id)
        if (bytes.size !== meta.size) throw new Error("The saved attachment could not be restored completely.")
        const file = new File([bytes], meta.name, { type: meta.mime, lastModified: meta.last_modified })
        files.push({ ...meta, file, previewUrl: meta.kind === "image" ? URL.createObjectURL?.(file) : undefined })
      }
      return { ...stored, files, state: stored.state === "sending" ? "uncertain" : stored.state }
    } catch (error) { files.forEach(revoke); throw error }
  }

  async chooseModel(patch: ComposerSelection) {
    return this.using(async () => {
      await this.load()
      const { draft, conflict, busy } = this.snapshot
      if (!this.key.startsWith("new:") || conflict || busy || draft.state !== "editing") return
      this.update({ selection: { ...draft.selection, ...patch } })
      await this.flush()
    })
  }

  update(patch: Partial<Pick<LocalComposerDraft, "text" | "quotes" | "files" | "state" | "planning_only" | "selection">>) {
    if (!this.snapshot.loaded) return
    const draft = { ...this.snapshot.draft, ...patch }
    const reason = invalidFiles(draft.files)
    if (reason) {
      const oldIds = new Set(this.snapshot.draft.files.map((file) => file.id))
      draft.files.filter((file) => !oldIds.has(file.id)).forEach(revoke)
      this.publish({ error: reason, saved: false }); return
    }
    const kept = new Set(draft.files.map((file) => file.id))
    this.snapshot.draft.files.filter((file) => !kept.has(file.id)).forEach(revoke)
    this.generation++
    this.publish({ draft, saved: false, error: this.snapshot.conflict ? this.snapshot.error : undefined })
    if (!this.snapshot.conflict) this.schedule()
    this.startReads()
  }

  addFiles(files: File[], kind: ComposerDraftFile["kind"]) {
    this.update({ files: [...this.snapshot.draft.files, ...files.map(file => draftFile(file, kind))] })
  }
  addSelection(files: File[]) {
    const incoming = files.map(file => draftFile(file, isPasteImage(file) ? "image" : "file"))
    this.update({ files: [...this.snapshot.draft.files, ...incoming] })
  }

  private schedule() {
    if (this.timer) clearTimeout(this.timer)
    this.timer = setTimeout(() => { this.timer = undefined; void this.flush().catch(() => undefined) }, 150)
  }

  async flush(): Promise<void> {
    return this.using(async () => {
      if (this.timer) { clearTimeout(this.timer); this.timer = undefined }
      await this.load()
      if (this.writing) { await this.writing; return this.flush() }
      if (this.generation === this.savedGeneration) return
      this.publish({ saving: true, error: undefined })
      this.writing = (async () => {
        while (this.savedGeneration !== this.generation) {
          const generation = this.generation
          const draft = this.snapshot.draft
          const files = new Map<string, File>()
          for (const file of draft.files) {
            if (this.persisted.has(file.id)) continue
            const ready = await this.retainBytes(file)
            files.set(file.id, new File([ready], draftPartName(ready.name), { type: ready.type, lastModified: ready.lastModified }))
          }
          const record = recordOf(draft)
          const replacing = draft.revision === this.replaceRevision
          const saved = await this.client.save(replacing ? { ...record, replace_draft: true } : record, files)
          this.replaceRevision = undefined
          this.savedGeneration = generation
          this.persisted = new Set(draft.files.map((file) => file.id))
          // A newer server revision can narrow an older editor's request.
          const local = this.snapshot.draft
          this.publish({
            draft: { ...local, revision: saved.revision, uploads: saved.uploads, ...(saved.planning_only ? { planning_only: true } : {}) },
            saved: this.savedGeneration === this.generation,
          })
        }
      })().catch((error: unknown) => {
        this.publish({ error: errorMessage(error), saved: false, conflict: error instanceof ApiError && error.code === "draft_conflict" })
        throw error
      }).finally(() => { this.writing = undefined; this.publish({ saving: false }) })
      return this.writing
    })
  }

  async beginSend(planning?: boolean): Promise<DraftSend> {
    return this.using(async () => {
      const markerGeneration = this.generation + 1
      await this.flush()
      if (this.snapshot.draft.state !== "editing") throw new Error("Check the conversation before retrying this draft.")
      if (this.snapshot.draft.planning_only && !planning) throw new Error(t(resolveLocale(readLocalePref()), "draft.planningOnly"))
      // Bind scope before dispatch, including when a lost response leaves
      // the persisted marker as the only recoverable copy.
      this.update({ state: "sending", ...(planning ? { planning_only: true } : {}) })
      try {
        await this.flush()
      } catch (error) {
        const { draft } = this.getSnapshot()
        if (draft.state === "sending") {
          this.generation++
          this.publish({ draft: { ...draft, state: "editing" }, saved: false })
        }
        throw error
      }
      return { revision: this.snapshot.draft.revision, generation: markerGeneration }
    })
  }
  /** Atomically claim an empty editing draft for a chip delivery. Marks the
   *  shared draft `"sending"` synchronously before any await so the main
   *  composer locks immediately and cannot accept edits while the draft saves. */
  async beginSendText(text: string, planning?: boolean): Promise<DraftSend> {
    if (!this.snapshot.loaded || this.snapshot.busy || this.snapshot.conflict || this.snapshot.draft.state !== "editing") {
      throw new Error("Check the conversation before retrying this draft.")
    }
    const cur = this.snapshot.draft
    if (cur.planning_only || cur.uploads?.length || !emptyPredictionDraft(cur.text, cur.quotes.length, cur.files.length)) {
      throw new Error("Send or clear the current draft before using a suggestion.")
    }
    const prevGeneration = this.generation
    const prevText = cur.text
    this.update({ text, state: "sending", ...(planning ? { planning_only: true } : {}) })
    const generation = this.generation
    return this.using(async () => {
      try {
        await this.flush()
        return { revision: this.snapshot.draft.revision, generation }
      } catch (error) {
        if (this.snapshot.draft.state === "sending") {
          if (this.generation === generation) {
            this.generation = prevGeneration
            this.publish({
              draft: { ...this.snapshot.draft, text: prevText, state: "editing", planning_only: cur.planning_only },
              saved: this.savedGeneration === this.generation && !this.snapshot.conflict,
            })
          } else {
            this.update(this.snapshot.draft.text === text ? { text: prevText, state: "editing", planning_only: cur.planning_only } : { state: "editing" })
          }
        }
        throw error
      }
    })
  }
  async transferTo(target: ComposerDraftSession) {
    return this.using(async () => {
      const releaseTarget = target.retain()
      try {
        await this.flush()
        await target.load()
        const existing = target.getSnapshot().draft
        if (existing.text || existing.quotes.length || existing.uploads?.length || existing.files.length) throw new Error("The destination already has a draft. The original draft was kept.")
        const source = this.snapshot.draft
        target.update({ text: source.text, quotes: source.quotes, files: source.files.map((file) => ({
          ...file, previewUrl: file.kind === "image" ? URL.createObjectURL?.(file.file) : undefined,
        })), state: source.state, planning_only: source.planning_only || existing.planning_only })
        await target.flush()
        // A native probe may still identify this source. Keep it until the
        // actual send is acknowledged, including its immutable attachment bytes.
      } finally { releaseTarget() }
    })
  }
  // Bind successful uploads to the original immutable files before delivery.
  async recordUploads(sent: DraftSend, paths: string[]): Promise<DraftSend> {
    const { draft } = this.snapshot
    if (draft.state !== "sending" || draft.revision !== sent.revision || this.generation !== sent.generation)
      throw new Error("The draft changed during upload.")
    let index = 0
    const files = draft.files.map(file => file.kind === "file" && !file.uploaded
      ? { ...file, uploaded: paths[index++] } : file)
    if (index !== paths.length || paths.some(path => !path)) throw new Error("Incomplete upload.")
    this.update({ files })
    const generation = this.generation
    await this.flush()
    if (generation !== this.generation) throw new Error("The draft changed during upload.")
    return { revision: this.snapshot.draft.revision, generation }
  }

  async markUncertain() { return this.using(async () => { this.update({ state: "uncertain" }); await this.flush() }) }
  // A definite pre-admission refusal can reopen only its own in-flight
  // draft. A late response cannot acknowledge or unlock a later send.
  async rejectSend(sent: DraftSend) {
    return this.using(async () => {
      const { draft } = this.snapshot
      if (draft.state !== "sending" || draft.revision !== sent.revision || sent.generation !== this.generation) return
      this.update({ state: "editing" })
      await this.flush()
    })
  }
  async resumeEditing() { return this.using(async () => { this.update({ state: "editing" }); await this.flush() }) }
  async importQueuedDraft(raw: string, remove: () => Promise<boolean>, source?: DraftFollowup | { steerSeq: number }, planning?: boolean) {
    return this.using(async () => {
      await this.load()
      await this.flush()
      const current = this.snapshot.draft
      if (current.text || current.quotes.length || current.uploads?.length || current.files.length) throw new Error("Send or delete the current draft before editing a queued message. The queue was kept.")
      this.publish({ busy: true, saved: false, error: undefined })
      try {
        const parsed = composerDraftFromStored(raw)
        const saved = await this.client.save({
          ...recordOf(current), text: parsed.body, quotes: parsed.quotes, files: [], state: "editing",
          ...(source && "id" in source ? { from_followup: source } : {}),
          ...(source && "steerSeq" in source ? { from_steer_seq: source.steerSeq } : {}),
          ...(planning ? { planning_only: true } : {}),
        }, new Map())
        let removed = false
        let removalError: unknown
        try { removed = await remove() } catch (error) { removalError = error }
        this.generation++
        this.savedGeneration = this.generation
        this.persisted.clear()
        this.publish({ draft: { ...saved, files: [] }, saved: true, restoredAt: this.generation })
        if (!removed) {
          await this.markUncertain()
          throw removalError ?? new Error("The draft was saved, but the queued message could not be removed. Check the queue before sending this copy.")
        }
      } catch (error) {
        this.publish({ error: errorMessage(error), conflict: error instanceof ApiError && error.code === "draft_conflict" })
        throw error
      } finally { this.publish({ busy: false }) }
    })
  }
  async useStoredDraft() {
    return this.using(async () => {
      try {
        const stored = await this.readStored()
        this.snapshot.draft.files.forEach(revoke)
        this.generation++
        this.savedGeneration = this.generation
        this.persisted = new Set(stored.files.map((file) => file.id))
        this.replaceRevision = undefined
        this.publish({ draft: stored, saved: true, error: undefined, conflict: false, restoredAt: this.generation })
      } catch (error) { this.publish({ error: errorMessage(error) }); throw error }
    })
  }
  async saveCurrentDraft() {
    return this.using(async () => {
      try {
        const stored = await this.client.load(this.key)
        this.persisted = new Set(stored.files.map((file) => file.id))
        this.replaceRevision = stored.revision
        this.generation++
        this.publish({ draft: { ...this.snapshot.draft, revision: stored.revision }, conflict: false, restoredAt: this.generation })
        await this.flush()
      } catch (error) { this.publish({ error: errorMessage(error) }); throw error }
    })
  }
  async completeSend(sent: DraftSend) {
    return this.using(async () => {
      if (sent.generation !== this.generation) { this.update({ state: "editing" }); await this.flush(); return }
      await this.clear(sent.revision)
    })
  }
  async discard() {
    return this.using(async () => {
      // A file the page can no longer read must not trap Delete on the same failed upload.
      try { await this.flush() } catch { /* the explicit delete still removes this draft */ }
      await this.clear(this.snapshot.draft.revision)
    })
  }
  private async clear(revision: number) {
    const generation = this.generation
    try {
      const cleared = await this.client.clear(this.key, revision)
      if (generation !== this.generation) {
        this.persisted.clear()
        const { draft } = this.snapshot
        this.publish({ draft: { ...draft, state: draft.state === "sending" ? "editing" : draft.state, revision: cleared.revision }, saved: false })
        this.schedule()
        return
      }
      this.snapshot.draft.files.forEach(revoke)
      this.persisted.clear()
      this.generation++
      this.savedGeneration = this.generation
      this.publish({ draft: { ...cleared, files: [] }, saved: true, error: undefined })
    } catch (error) { this.publish({ error: errorMessage(error) }); throw error }
  }

  private startReads() {
    for (const row of this.snapshot.draft.files) {
      if (!this.persisted.has(row.id) && !this.reads.has(row.id)) void this.retainBytes(row).catch(() => undefined)
    }
  }

  // Reading starts while the file input or drop is still delivering the file.
  // WebKit can report the name and size, then fail the later draft upload.
  private retainBytes(row: LocalDraftFile): Promise<File> {
    const existing = this.reads.get(row.id)
    if (existing) return existing
    const source = row.file
    let pending!: Promise<File>
    pending = (async () => {
      let bytes: ArrayBuffer
      try { bytes = await readFileBytes(source) } catch { throw new Error(unreadableAttachment()) }
      if (bytes.byteLength !== source.size) throw new Error(unreadableAttachment())
      const copy = new File([bytes], source.name, { type: source.type, lastModified: source.lastModified })
      const files = this.snapshot.draft.files.map((file) => file.id === row.id && file.file === source ? { ...file, file: copy } : file)
      if (files.some((file, index) => file.file !== this.snapshot.draft.files[index]?.file)) {
        this.publish({ draft: { ...this.snapshot.draft, files } })
      }
      return copy
    })().catch((error: unknown) => {
      if (this.reads.get(row.id) === pending) this.reads.delete(row.id)
      throw error
    })
    this.reads.set(row.id, pending)
    return pending
  }
}

function draftPartName(name: string): string {
  let out = ""
  for (const ch of name) {
    const code = ch.codePointAt(0) ?? 0
    out += code === 0x7f || (code < 0x20 && code !== 0x09) ? "_" : ch
  }
  const trimmed = out.trim()
  return trimmed || "attachment"
}

function invalidFiles(files: LocalDraftFile[]): string | undefined {
  if (files.length > 32 || files.reduce((n, file) => n + file.size, 0) > 256 * 1024 * 1024) {
    return "Draft attachments exceed 32 files or 256 MiB. The previous draft was kept."
  }
  const images = files.filter((file) => file.kind === "image")
  if (images.length > 8 || images.some((file) => file.size > 8 * 1024 * 1024)) {
    return "A draft supports 8 images, up to 8 MiB each. The previous draft was kept."
  }
}

const sessions = new Map<string, ComposerDraftSession>()
export function composerDraftSession(key: string) {
  let session = sessions.get(key)
  if (!session) {
    const created = new ComposerDraftSession(key, transport, () => { if (sessions.get(key) === created) sessions.delete(key) })
    sessions.set(key, created)
    session = created
  }
  return session
}
export function composerDraftKey(threadId?: string, projectId?: string) { return threadId ? `thread:${threadId}` : `new:${projectId || "home"}` }
