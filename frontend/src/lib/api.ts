import { ApiError } from "./api-error"
import { readTranslation } from "./api-translation"
import { notifyEngineRestoring } from "./engine-startup"
import { readSSE } from "./api-event-stream"
import { desktopProcessID, desktopShell } from "./shell"
import { readLocalePref, resolveLocale, t } from "./i18n"
import type { DeliveryMode, InsertMode } from "./delivery-mode"
import type { SelectionContext } from "./selection-context"
import type { SelectionTranslationMode } from "./selection-language"
import type { SelectedMessageRef } from "./selection"

import type {
  Attachment,
  ContinueTarget,
  FileEntry,
  FileLocation,
  FileView,
  ExternalSkill,
  ExternalSkillInfo,
  MemoryEntries,
  MemoryChange,
  Meta,
  ModelInfo,
  NoteRecord,
  Project,
  ProjectMemory,
  RemoteBinding,
  RemoteOffer,
  RemoteStatus,
  Settings,
  SettingsPatch,
  SearchResult,
  Skill,
  SkillCopyResult,
  SkillTidyReport,
  SwarmEvent,
  Thread,
  ThreadStatus,
  ToolDescriptor,
  Turn,
  Followup,
  UsageSnapshot,
  Schedule,
  ScheduleCreate,
  SchedulePatch,
  ScheduleRun,
} from "./types"
import { defaultClientsSettings, defaultRemoteSettings, defaultSearchSettings } from "./types"
import { normalizeUISettings } from "./appearance"
import { defaultSpeechSettings } from "./speech-types"
import type { ClientCatalog } from "./local-clients"
import type { SendImage } from "./paste-image"
import type { ThreadLog } from "./thread-log"
import { distillationPath, type DistillRequest, type DistillResult } from "./distillation"
import type { ComposerDraftRecord, ComposerSelection } from "./composer-draft"
import type { MCPServerInput, MCPServerView, MCPToolCatalog } from "./mcp-settings"

/** The fields a project dialog can send. Each is optional so a patch changes
 *  only what the user touched. */
export interface ProjectPatch {
  instruction_revision?: number
  instruction_decision?: import("./project-instructions").InstructionDecision
  name?: string
  system_prompt?: string
  workdir?: string
  memory_enabled?: boolean
}

export interface SideChatExchange {
  question: string
  answer: string
}

/** Errors from the API carry the server's message, because it is written for
 *  the person reading it — "the conversation is already running a turn" is
 *  more use than "409". */
export interface BackupRequest {
  kind: "full" | "project"
  project_id?: string
  omit_secrets?: boolean
  output?: string
  skip_active?: boolean
  skip_unreadable?: boolean
}

export interface BackupManifest {
  kind: string
  project_id?: string
  includes_secrets?: boolean
  skipped_symlinks?: number
  skipped_special_files?: number
  skipped_unreadable?: string[]
  counts?: { projects?: number; threads?: number }
  omitted_threads?: { id: string; title: string }[]
}

export interface BackupReport {
  manifest: BackupManifest & {
    external_workdirs?: { project_id: string; path: string }[]
  }
  conflicts: { table: string; id: string; owner?: string }[]
  action: "replace-all" | "add-project" | "replace-project" | "blocked"
}

export interface BackupProgress {
  running: boolean
  phase?: "snapshot" | "files" | "archive" | "restore"
  done: number
  total: number
}

export interface BackupRestoreRequest {
  path: string
  confirm: boolean
  replace?: boolean
  replace_project?: boolean
}

export { ApiError } from "./api-error"

/** One beat of a streaming tidy: scan, prose so far, or a skill write. */
export interface TidyStreamEvent {
  stale_candidates?: string[]
  phase?: string
  scanned?: number
  text?: string
  action?: string
  name?: string
}

export interface TidySkillsResult {
  memory: ProjectMemory
  report: SkillTidyReport
  changes: MemoryChange[]
  folded: boolean
}

async function streamTidy(
  projectId: string,
  onEvent?: (ev: TidyStreamEvent) => void,
): Promise<TidySkillsResult> {
  return streamTidyAt(`/api/projects/${projectId}/memory/tidy-skills`, onEvent)
}

async function streamTidyAt(
  url: string,
  onEvent?: (ev: TidyStreamEvent) => void,
): Promise<TidySkillsResult> {
  const res = await fetch(url, {
    method: "POST",
    headers: { Accept: "text/event-stream" },
  })
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`
    let code: string | undefined
    let details: Record<string, unknown> | undefined
    try {
      const body = await res.json()
      if (body && typeof body === "object") details = body as Record<string, unknown>
      if (body?.error) message = body.error
      if (body?.code) code = body.code
    } catch {
      // a non-JSON refusal is still a refusal
    }
    if ([401, 403].includes(res.status) || code === "model_selection_disabled") window.dispatchEvent(new Event("zwai.capabilities.rejected"))
    notifyEngineRestoring(code)
    throw new ApiError(message, res.status, code, details)
  }
  let done: TidySkillsResult | undefined
  let failed: string | undefined
  await readSSE(res, (name, data) => {
    if (name === "tidy") {
      onEvent?.(data as TidyStreamEvent)
      return
    }
    if (name === "done") done = data as TidySkillsResult
    if (name === "error") {
      const body = data as { error?: string }
      failed = body.error || "tidy failed"
    }
  })
  if (failed) throw new ApiError(failed, 500)
  if (!done?.report || !done.memory) throw new ApiError("tidy ended without a result", 500)
  return done
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await requestResponse(path, init)
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export async function requestResponse(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(path, {
    ...init,
    headers: {
      ...(init?.body && !(init.body instanceof FormData)
        ? { "Content-Type": "application/json" }
        : {}),
      ...init?.headers,
    },
  })
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`
    let code: string | undefined
    let details: Record<string, unknown> | undefined
    try {
      const body = await res.json()
      if (body && typeof body === "object") details = body as Record<string, unknown>
      if (body?.error) message = body.error
      if (body?.code) code = body.code
    } catch {
      // a non-JSON error body is still an error; the status line will do
    }
    if (res.status === 404) {
      const locale = resolveLocale(readLocalePref())
      if (code === "followup_unavailable") message = t(locale, "queue.unavailable")
      else if (code === "thread_not_found") message = t(locale, "api.threadNotFound")
      else if (message === "store: not found" || code === "not_found") {
        // Prefer the server's route template: record IDs belong in diagnostics,
        // and query strings may contain private input.
        const route = String(details?.route ?? path).split("?")[0]
          .replace(/\/[a-z]+_[0-9a-f]{16}(?=\/|$)/g, "/:id")
        message = t(locale, "api.recordNotFound", { method: init?.method ?? "GET", route })
      }
    }
    if ([401, 403].includes(res.status) || code === "model_selection_disabled" || code === "reasoning_effort_unsupported") {
      window.dispatchEvent(new Event("zwai.capabilities.rejected"))
    }
    notifyEngineRestoring(code)
    throw new ApiError(message, res.status, code, details)
  }
  return res
}

async function translateSelection(id: string, input: {
  text: string
  context?: SelectionContext
  translation_mode: SelectionTranslationMode
}, signal: AbortSignal, preview?: (text: string) => void): Promise<{ text: string }> {
  const res = await requestResponse(`/api/threads/${id}/translation`, {
    headers: { Accept: "text/event-stream" },
    method: "POST",
    body: JSON.stringify(input),
    signal,
  })
  return readTranslation(res, preview)
}

export type NotePolishPhase = "reading" | "waiting" | "generating" | "validating"
export type NotePolishPreview = {
  rev: string
  entries: string[]
  reasons?: Record<number, string>
  skipped?: number
  unhelpful?: number
}

async function previewNotePolish(
  projectId: string, rev: string, signal: AbortSignal, onPhase?: (phase: NotePolishPhase) => void,
): Promise<NotePolishPreview> {
  const res = await requestResponse(`/api/projects/${encodeURIComponent(projectId)}/memory/polish`, {
    method: "POST",
    headers: { Accept: "text/event-stream" },
    body: JSON.stringify({ rev }),
    signal,
  })
  if (!res.headers.get("Content-Type")?.startsWith("text/event-stream")) return res.json()
  let preview: NotePolishPreview | undefined
  let failure: ApiError | undefined
  await readSSE(res, (kind, data) => {
    if (!data || typeof data !== "object") return
    if (kind === "phase" && "phase" in data) {
      const phase = data.phase
      if (phase === "reading" || phase === "waiting" || phase === "generating" || phase === "validating") onPhase?.(phase)
    }
    if (kind === "done") {
      preview = data as NotePolishPreview
      return false
    }
    if (kind === "error" && "error" in data && typeof data.error === "string") {
      const code = "code" in data && typeof data.code === "string" ? data.code : undefined
      const status = "status" in data && typeof data.status === "number" ? data.status : 502
      failure = new ApiError(data.error, status, code)
      return false
    }
  })
  if (failure) throw failure
  if (!preview) throw new ApiError("Preview ended without a result", 502, "note_polish_invalid")
  return preview
}

async function askSideChat(
  id: string,
  body: { question: string; quote?: string; quote_source?: SelectedMessageRef; history?: SideChatExchange[]; provider_id?: string; model?: string },
  signal: AbortSignal,
  onDelta: (text: string, replace?: boolean) => void,
): Promise<{ answer: string }> {
  const res = await requestResponse(`/api/threads/${id}/side-chat`, {
    method: "POST",
    headers: { Accept: "text/event-stream" },
    body: JSON.stringify(body),
    signal,
  })
  let answer: string | undefined
  let failure: ApiError | undefined
  await readSSE(res, (kind, data) => {
    if (answer !== undefined || failure || !data || typeof data !== "object") return
    if (kind === "delta" && "text" in data && typeof data.text === "string") {
      onDelta(data.text, "replace" in data && data.replace === true)
    }
    if (kind === "done" && "answer" in data && typeof data.answer === "string") answer = data.answer
    if (kind === "error" && "error" in data && typeof data.error === "string") {
      const code = "code" in data && typeof data.code === "string" ? data.code : undefined
      failure = new ApiError(data.error, code === "side_chat_timeout" ? 504 : 502, code)
    }
  })
  if (failure) throw failure
  if (!answer?.trim()) {
    throw new ApiError(t(resolveLocale(readLocalePref()), "sideChat.incomplete"), 502, "side_chat_unavailable")
  }
  return { answer }
}

function turnBody(
  text: string,
  images?: SendImage[],
  files?: string[],
  fromEventSeq?: number,
  historyReport?: boolean,
  model?: string,
) {
  const body: {
    text: string
    images?: SendImage[]
    files?: string[]
    from_event_seq?: number
    history_report?: boolean
    model?: string
  } = { text }
  if (images && images.length > 0) body.images = images
  if (files && files.length > 0) body.files = files
  if (fromEventSeq && fromEventSeq > 0) body.from_event_seq = fromEventSeq
  if (historyReport) body.history_report = true
  if (model?.trim()) body.model = model.trim()
  return body
}

// A config written by an older build can still carry null tool lists, and the
// settings UI reads them as arrays.
function withToolLists(s: Settings): Settings {
  return {
    ...s,
    tools: {
      ...s.tools,
      disabled: s.tools.disabled ?? [],
      enabled: s.tools.enabled ?? [],
    },
    // normalizeUISettings keeps the appearance tokens only. The theme the
    // server recorded still has to reach the caller: a window carrying over an
    // old theme adopts the one another window saved first. Settings saves
    // normalize again before sending, so this cannot write a stale theme back.
    ui: { ...normalizeUISettings(s.ui), ...(s.ui?.theme ? { theme: s.ui.theme } : {}) },
    remote: defaultRemoteSettings(s.remote),
    search: defaultSearchSettings(s.search),
    clients: defaultClientsSettings(s.clients),
    speech: defaultSpeechSettings(s.speech),
  }
}

export interface DesktopUpdateOffer {
  version: string
  page_url?: string
  asset_url?: string
  asset_name?: string
  download_only?: boolean
}

export interface DesktopUpdate {
  status: "current" | "available" | "restarting" | "pending" | "unsupported" | "error"
  restart_version?: string
  reason?: string
  current?: string
  message?: string
  offer?: DesktopUpdateOffer
}

export interface DesktopUpdateProgress {
  stage: "idle" | "checking" | "downloading" | "installing" | "restarting" | "pending" | "error"
  restart_version?: string
  version?: string
  downloaded_bytes: number
  total_bytes: number
  error?: string
}

export { dismissDesktopVersion, dismissedDesktopVersion } from "./desktop-update"

function fileQuery(location?: FileLocation, params = new URLSearchParams()): string {
  if (location?.scope === "project") params.set("scope", location.scope)
  if (location?.root) params.set("file_root", location.root)
  const query = params.toString()
  return query ? `?${query}` : ""
}

export const api = {
  composerDraft: (key: string) => request<{ draft: ComposerDraftRecord }>(
    `/api/composer/drafts/${encodeURIComponent(key)}`, { headers: { "X-Draft-Uploads": "separate" } },
  ).then((r) => r.draft),
  saveComposerDraft: (draft: ComposerDraftRecord, files: Map<string, File>) => {
    const body = new FormData()
    body.append("snapshot", JSON.stringify(draft))
    files.forEach((file, id) => body.append(`file.${id}`, file))
    return request<{ draft: ComposerDraftRecord }>(`/api/composer/drafts/${encodeURIComponent(draft.key)}`, {
      method: "PUT", body, headers: { "X-Draft-Uploads": "separate" },
    }).then((r) => r.draft)
  },
  composerDraftFile: async (key: string, id: string) => {
    const res = await fetch(`/api/composer/drafts/${encodeURIComponent(key)}/files/${encodeURIComponent(id)}`)
    if (!res.ok) throw new ApiError("Could not restore the saved attachment.", res.status)
    return res.blob()
  },
  deleteComposerDraft: (key: string, revision: number) => request<{ draft: ComposerDraftRecord }>(
    `/api/composer/drafts/${encodeURIComponent(key)}?revision=${revision}`, { method: "DELETE" },
  ).then((r) => r.draft),
  meta: () => request<Meta>("/api/meta"),

  backupCreate: (body: BackupRequest) =>
    request<BackupManifest>("/api/backup?summary=1", { method: "POST", body: JSON.stringify(body) }),

  backupProgress: () => request<BackupProgress>("/api/backup/progress"),

  backupDownload: async (body: BackupRequest) => {
    const res = await requestResponse("/api/backup", { method: "POST", body: JSON.stringify(body) })
    const count = (name: string) => {
      const n = Number(res.headers.get(name))
      return Number.isSafeInteger(n) && n > 0 ? n : 0
    }
    return {
      blob: await res.blob(),
      skippedSymlinks: count("X-Zwai-Skipped-Symlinks"),
      skippedSpecialFiles: count("X-Zwai-Skipped-Special-Files"),
      skippedUnreadable: count("X-Zwai-Skipped-Unreadable"),
    }
  },

  backupPreview: (body: { path: string }) =>
    request<BackupReport>("/api/backup/preview?summary=1", { method: "POST", body: JSON.stringify(body) }),

  backupPreviewFile: (file: Blob) =>
    request<BackupReport>("/api/backup/preview?summary=1", {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/octet-stream" },
    }),

  backupRestore: (body: BackupRestoreRequest) =>
    request<BackupManifest>("/api/backup/restore?summary=1", { method: "POST", body: JSON.stringify(body) }),

  backupRestoreFile: (file: Blob, flags: { replace?: boolean; replace_project?: boolean }) => {
    const query = new URLSearchParams({ confirm: "1", summary: "1" })
    if (flags.replace) query.set("replace", "1")
    if (flags.replace_project) query.set("replace_project", "1")
    return request<BackupManifest>("/api/backup/restore?" + query.toString(), {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/octet-stream" },
    })
  },

  desktopUpdate: (fresh = false) =>
    request<DesktopUpdate>("/api/update" + (fresh ? "?fresh=1" : "")),

  installDesktopUpdate: (version: string) =>
    request<{ status: string; restart_version?: string }>("/api/update", {
      method: "POST",
      body: JSON.stringify({ version }),
    }),

  desktopUpdateProgress: (signal: AbortSignal) =>
    request<DesktopUpdateProgress>("/api/update/progress", { signal }),

  presence: (surface: "desktop" | "web" | "tui") => {
    const pid = surface === "desktop" ? desktopProcessID(window.location.search) : undefined
    return request<{ id: string }>("/api/presence", {
      method: "POST",
      body: JSON.stringify({ surface, ...(pid ? { pid } : {}) }),
    })
  },

  /** Keeps the shell counted until the page closes. EventSource reconnects
   *  the same id, which the engine treats as one client. */
  holdPresence: (id: string) => {
    const stream = new EventSource(`/api/presence/${encodeURIComponent(id)}`)
    return () => stream.close()
  },

  settings: () =>
    request<{ settings: Settings }>("/api/settings").then((r) =>
      withToolLists(r.settings),
    ),
  saveSettings: (patch: SettingsPatch) =>
    request<{ settings: Settings }>("/api/settings", {
      method: "PUT",
      body: JSON.stringify(patch),
    }).then((r) => withToolLists(r.settings)),

  clients: (before?: string) => {
    const q = before ? `?before=${encodeURIComponent(before)}` : ""
    return request<ClientCatalog>(`/api/clients${q}`)
  },
  clientTask: (id: string, before?: number) => {
    const params = new URLSearchParams({ id })
    if (before && before > 0) params.set("before", String(before))
    return request<import("@/lib/local-clients").ClientTranscript>(
      `/api/clients/task?${params.toString()}`,
    )
  },

  search: (q: string, limit?: number) => {
    const params = new URLSearchParams({ q })
    if (limit && limit > 0) params.set("limit", String(limit))
    return request<SearchResult>(`/api/search?${params.toString()}`)
  },

  models: () =>
    request<{ models: ModelInfo[]; default: string; mock: boolean; models_revision?: number }>(
      "/api/models",
    ),
  refreshModelCatalogs: () => request<void>("/api/models/refresh", { method: "POST" }),
  discoverModels: (body: {
    provider_id?: string
    base_url?: string
    api_key?: string
  }) =>
    request<{ models: string[]; context_windows?: Record<string, number> }>(
      "/api/models/discover",
      {
        method: "POST",
        body: JSON.stringify(body),
      },
    ),
  tools: () =>
    request<{ catalog: ToolDescriptor[]; enabled: string[] }>("/api/tools"),

  mcpServers: (signal?: AbortSignal) =>
    request<{ servers: MCPServerView[] }>("/api/mcp", { signal }).then((r) => r.servers),
  mcpPolicy: (signal?: AbortSignal) =>
    request<{ direct_load_percent?: number }>("/api/mcp", { signal }).then(
      (r) => r.direct_load_percent ?? 5,
    ),
  saveMCPPolicy: (percent: number) =>
    request<{ direct_load_percent: number }>("/api/mcp/policy", {
      method: "PUT",
      body: JSON.stringify({ direct_load_percent: percent }),
    }).then((r) => r.direct_load_percent),
  saveMCPServer: (server: MCPServerInput, createOnly = false) =>
    request<{ server: MCPServerView }>(`/api/mcp/${encodeURIComponent(server.id)}`, {
      method: "PUT", body: JSON.stringify(server),
      ...(createOnly ? { headers: { "If-None-Match": "*" } } : {}),
    }).then((r) => r.server),
  importMCPServers: (content: string) =>
    request<{ servers: MCPServerView[] }>("/api/mcp/import", { method: "POST", body: content }).then((r) => r.servers),
  deleteMCPServer: (id: string) =>
    request<unknown>(`/api/mcp/${encodeURIComponent(id)}`, { method: "DELETE" }),
  inspectMCPServer: (id: string, signal?: AbortSignal) =>
    request<MCPToolCatalog>(`/api/mcp/${encodeURIComponent(id)}/inspect`, { method: "POST", signal }),

  projects: () =>
    request<{ projects: Project[] }>("/api/projects").then((r) => r.projects),
  project: (id: string, signal?: AbortSignal) =>
    request<{ project: Project }>(`/api/projects/${id}`, { signal, cache: "no-store" }).then((r) => r.project),
  instructionVersion: (id: string, revision: number) =>
    request<{ version: import("./project-instructions").InstructionVersion }>(`/api/projects/${id}?instruction_version=${revision}`, { cache: "no-store" }).then((r) => r.version),
  createProject: (patch: ProjectPatch) =>
    request<{ project: Project }>("/api/projects", {
      method: "POST",
      body: JSON.stringify(patch),
    }).then((r) => r.project),
  patchProject: (id: string, patch: ProjectPatch) =>
    request<{ project: Project }>(`/api/projects/${id}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    }).then((r) => r.project),
  deleteProject: (id: string) =>
    request<void>(`/api/projects/${id}`, { method: "DELETE" }),
  reorderProjects: (ids: string[]) =>
    request<{ projects: Project[] }>("/api/projects/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }).then((r) => r.projects),

  distillStatus: (projectId: string, signal?: AbortSignal) =>
    request<DistillResult>(distillationPath(projectId), { signal, cache: "no-store" }),
  startDistillation: (projectId: string, input: DistillRequest) =>
    request<DistillResult>(distillationPath(projectId), { method: "POST", body: JSON.stringify(input) }),

  memory: (projectId: string) =>
    request<{ memory: ProjectMemory }>(`/api/projects/${projectId}/memory`).then(
      (r) => r.memory,
    ),
  projectKnowledge: (projectId: string, document?: { text: string; rev: string }) =>
    request<{ text: string; rev: string }>(`/api/projects/${encodeURIComponent(projectId)}/memory/knowledge`,
      document ? { method: "PUT", body: JSON.stringify(document) } : {}),
  saveMemory: (projectId: string, text: string, rev?: string, orderedRewrite?: boolean) =>
    request<{ memory: MemoryEntries }>(`/api/projects/${projectId}/memory`, {
      method: "PUT",
      body: JSON.stringify({ text, rev, ordered_rewrite: orderedRewrite }),
    }).then((r) => r.memory),
  previewNotePolish,
  viewMemoryNote: (projectId: string, noteId: string) =>
    request<{ note: NoteRecord }>(
      `/api/projects/${encodeURIComponent(projectId)}/memory/notes/${encodeURIComponent(noteId)}/view`,
      { method: "POST" },
    ).then((r) => r.note),
  skill: (projectId: string, name: string) =>
    request<{ skill: Skill }>(
      `/api/projects/${projectId}/skills/${encodeURIComponent(name)}`,
    ).then((r) => r.skill),
  deleteSkill: (projectId: string, name: string) =>
    request<void>(
      `/api/projects/${projectId}/skills/${encodeURIComponent(name)}`,
      { method: "DELETE" },
    ),
  externalSkills: (projectId: string, signal?: AbortSignal) =>
    request<{ skills: ExternalSkillInfo[] }>(`/api/projects/${projectId}/installed-skills`, { signal })
      .then((r) => r.skills ?? []),
  installExternalSkill: (projectId: string, file: File) =>
    request<ExternalSkillInfo>(`/api/projects/${projectId}/installed-skills`, {
      method: "POST",
      headers: { "Content-Type": "application/zip" },
      body: file,
    }),
  externalSkill: (projectId: string, name: string) =>
    request<ExternalSkill>(`/api/projects/${projectId}/installed-skills/${encodeURIComponent(name)}`),
  removeExternalSkill: (projectId: string, name: string) =>
    request<void>(`/api/projects/${projectId}/installed-skills/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),
  copySkills: (
    projectId: string,
    body: { to_project: string; names?: string[]; as?: string },
  ) =>
    request<SkillCopyResult>(`/api/projects/${projectId}/skills/copy`, {
      method: "POST",
      body: JSON.stringify(body),
    }).then((r) => ({
      copied: r.copied ?? [],
      skipped: r.skipped ?? [],
    })),
  pullSkill: (projectId: string, name: string, force = false) =>
    request<{ skill: Skill }>(
      `/api/projects/${projectId}/skills/${encodeURIComponent(name)}/pull`,
      { method: "POST", body: JSON.stringify({ force }) },
    ).then((r) => r.skill),
  tidySkills: (
    projectId: string,
    onEvent?: (ev: TidyStreamEvent) => void,
  ) => streamTidy(projectId, onEvent),
  library: () =>
    request<{ memory: ProjectMemory }>("/api/library").then((r) => r.memory),
  librarySkill: (name: string) =>
    request<{ skill: Skill }>(`/api/library/skills/${encodeURIComponent(name)}`).then(
      (r) => r.skill,
    ),
  deleteLibrarySkill: (name: string) =>
    request<void>(`/api/library/skills/${encodeURIComponent(name)}`, { method: "DELETE" }),
  copyLibrarySkills: (body: { to_project: string; names?: string[]; as?: string }) =>
    request<SkillCopyResult>("/api/library/skills/copy", {
      method: "POST",
      body: JSON.stringify(body),
    }).then((r) => ({
      copied: r.copied ?? [],
      skipped: r.skipped ?? [],
    })),
  tidyLibrary: (onEvent?: (ev: TidyStreamEvent) => void) =>
    streamTidyAt("/api/library/tidy-skills", onEvent),

  threads: (archived = false, projectId?: string) => {
    const params = new URLSearchParams()
    if (archived) params.set("archived", "1")
    if (projectId) params.set("project", projectId)
    const query = params.toString()
    return request<{ threads: Thread[] }>(
      `/api/threads${query ? `?${query}` : ""}`,
    ).then((r) => r.threads)
  },
  createThread: (title?: string, providerId?: string, projectId?: string, selection?: ComposerSelection) =>
    request<{ thread: Thread }>("/api/threads", {
      method: "POST",
      body: JSON.stringify({
        title,
        provider_id: providerId,
        project_id: projectId,
        model: selection?.model,
        reasoning_effort: selection?.reasoning_effort,
      }),
    }).then((r) => r.thread),
  thread: (id: string) =>
    request<{ thread: Thread; status: ThreadStatus; usage?: UsageSnapshot }>(
      `/api/threads/${id}`,
    ),
  readThread: (id: string, completedSeq: number) =>
    request<{ thread: Thread }>(`/api/threads/${id}/read`, {
      method: "POST", body: JSON.stringify({ completed_seq: completedSeq }),
    }),
  patchThread: (
    id: string,
    patch: {
      title?: string
      archived?: boolean
      provider_id?: string
      model?: string
      reasoning_effort?: string
      project_id?: string
      goal?: string
      goal_edit?: boolean
      goal_resume?: boolean
      plan_mode?: boolean
      plan_markdown?: string
      expected_plan_markdown?: string
      pinned?: boolean
    },
  ) =>
    request<{ thread: Thread }>(`/api/threads/${id}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    }).then((r) => r.thread),
  recoverWorkerModels: (id: string, providerId: string, model: string) =>
    request<{ configurations: number }>(`/api/threads/${id}/worker-model-recovery`, {
      method: "POST", body: JSON.stringify({ provider_id: providerId, model }),
    }),
  compactThread: (id: string) =>
    request<{ thread: Thread; status: ThreadStatus; usage?: UsageSnapshot }>(
      `/api/threads/${id}/compact`,
      { method: "POST" },
    ),
  deleteThread: (id: string) =>
    request<void>(`/api/threads/${id}`, { method: "DELETE" }),
  reorderThreads: (ids: string[], projectId?: string) => {
    const params = new URLSearchParams()
    if (projectId) params.set("project", projectId)
    const query = params.toString()
    return request<{ threads: Thread[] }>(
      `/api/threads/reorder${query ? `?${query}` : ""}`,
      { method: "PUT", body: JSON.stringify({ ids }) },
    ).then((r) => r.threads)
  },

  askSideChat,
  sideChat: (id: string) =>
    request<{ exchanges: SideChatExchange[] }>(`/api/threads/${id}/side-chat`).then((r) => r.exchanges ?? []),
  translateSelection,
  startTurn: (
    id: string,
    text: string,
    images?: SendImage[],
    files?: string[],
    fromEventSeq?: number,
    historyReport?: boolean,
    model?: string,
    removeImageIds?: string[],
    planningOnly?: boolean,
  ) =>
    request<{ turn: Turn }>(`/api/threads/${id}/turns`, {
      method: "POST",
      body: JSON.stringify({ ...turnBody(text, images, files, fromEventSeq, historyReport, model), remove_image_ids: removeImageIds, planning_only: planningOnly }),
    }).then((r) => r.turn),
  /** Continues the latest failed turn from the context it had when the call
   *  failed. This does not rewind or resend the user message. */
  continueFailedTurn: (id: string, turnId: string) =>
    request<{ turn: Turn }>(`/api/threads/${id}/retry`, {
      method: "POST",
      body: JSON.stringify({ turn_id: turnId }),
    }).then((r) => r.turn),
  /** Injects into a running turn. Idle conversations start a turn instead,
   *  so a Steer click that lost the race still lands. */
  steer: (id: string, text: string, images?: SendImage[], files?: string[], model?: string, planningOnly?: boolean) =>
    request<{ steered: boolean; turn?: Turn }>(`/api/threads/${id}/steer`, {
      method: "POST",
      body: JSON.stringify({ ...turnBody(text, images, files, undefined, undefined, model), planning_only: planningOnly }),
    }),
  followups: (id: string) =>
    request<{ followups: Followup[] }>(`/api/threads/${id}/followups`).then(
      (r) => r.followups ?? [],
    ),
  deliver: (id: string, mode: DeliveryMode, text: string, images?: SendImage[], files?: string[], model?: string, expectedTurnId?: string, planningOnly?: boolean) =>
    request<{ turn?: Turn; followup?: Followup; turn_id?: string; steer_seq?: number; preempted?: boolean }>(`/api/threads/${id}/deliver`, {
      method: "POST",
      body: JSON.stringify({ ...turnBody(text, images, files, undefined, undefined, model), mode, expected_turn_id: expectedTurnId, planning_only: planningOnly }),
    }),
  enqueueFollowup: (id: string, text: string, planningOnly?: boolean) =>
    request<{ followup: Followup }>(`/api/threads/${id}/followups`, {
      method: "POST",
      body: JSON.stringify({ text, planning_only: planningOnly }),
    }).then((r) => r.followup),
  deleteFollowup: (id: string, fid: string, expectedSeq?: number) =>
    request<void>(`/api/threads/${id}/followups/${fid}${expectedSeq === undefined ? "" : "?expected_seq=" + expectedSeq}`, { method: "DELETE" }),
  requeueFollowup: (id: string, fid: string, text: string, planningOnly?: boolean) =>
    request<{ followup: Followup }>(`/api/threads/${id}/followups/${fid}`, {
      method: "PATCH",
      body: JSON.stringify({ text, planning_only: planningOnly }),
    }).then((r) => r.followup),
  /** Injects a queued row into the running turn. A stopped turn starts it
   *  as the next one (`steered: false` plus `turn`), same as `steer`. */
  steerFollowup: (id: string, fid: string, mode?: InsertMode, expectedTurnId?: string, planningOnly?: boolean, expectedSeq?: number) =>
    request<{ steered: boolean; turn?: Turn }>(`/api/threads/${id}/followups/${fid}/steer`, {
      method: "POST",
      ...(mode || planningOnly || expectedSeq !== undefined ? { body: JSON.stringify({ mode, expected_turn_id: expectedTurnId, planning_only: planningOnly, expected_followup_seq: expectedSeq }) } : {}),
    }),
  /** Aborts the current manager tool/generate so unread steering lands now.
   *  Workers stay up. Stop is still POST …/interrupt. */
  preempt: (id: string) =>
    request<{ preempted: boolean }>(`/api/threads/${id}/preempt`, {
      method: "POST",
    }),
  /** Drops one unread steer by the timeline seq. The model never sees it. */
  retractSteer: (id: string, seq: number) =>
    request<void>(`/api/threads/${id}/steers/${seq}`, { method: "DELETE" }),
  /** Replaces the caption of one unread steer. The slot stays put. */
  reviseSteer: (id: string, seq: number, text: string) =>
    request<{ revised: boolean }>(`/api/threads/${id}/steers/${seq}`, {
      method: "PATCH",
      body: JSON.stringify({ text }),
    }),
  interrupt: (id: string) =>
    request<{ interrupted: boolean }>(`/api/threads/${id}/interrupt`, {
      method: "POST",
    }),
  continueTurn: (id: string, proceed: boolean, target?: ContinueTarget) =>
    request<{ continued: boolean }>(`/api/threads/${id}/continue`, {
      method: "POST",
      body: JSON.stringify({ continue: proceed, expected_turn_id: target?.turnId, continue_pause_id: target?.pauseId }),
    }),
  answerTurn: (
    id: string,
    body: { expected_turn_id?: string; call_id?: string; planning_only?: boolean; text?: string; answers?: Record<string, { answers: string[] }> },
  ) =>
    request<{ answered: boolean }>(`/api/threads/${id}/answers`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  implementPlan: (id: string, reviewed: string) =>
    request<{ turn: Turn }>(`/api/threads/${id}/plan/implement`, {
      method: "POST",
      body: JSON.stringify({ expected_plan_markdown: reviewed }),
    }),
  /** Re-reads the last finished turn and curates the project's memory again.
   *  Accepted, not done: the result arrives on the event stream. */
  reviewThread: (id: string) =>
    request<{ turn: Turn }>(`/api/threads/${id}/review`, { method: "POST" }),
  turns: (id: string) =>
    request<{ turns: Turn[] }>(`/api/threads/${id}/turns`).then((r) => r.turns),
  /** Newest stored events, oldest first. `before` pages upward from a seq. */
  threadLog: (id: string, opts?: { before?: number; limit?: number; view?: "messages" }) => {
    const params = new URLSearchParams()
    if (opts?.before && opts.before > 0) params.set("before", String(opts.before))
    if (opts?.limit && opts.limit > 0) params.set("limit", String(opts.limit))
    if (opts?.view) params.set("view", opts.view)
    const query = params.toString()
    return request<ThreadLog>(`/api/threads/${id}/log${query ? `?${query}` : ""}`)
  },
  threadHistoryWork: (id: string, from: number, through: number, since: number, signal: AbortSignal) => {
    const params = new URLSearchParams({
      work_from: String(from), work_through: String(through), since: String(since),
    })
    return request<{ events: SwarmEvent[]; seq: number; has_more: boolean }>(
      `/api/threads/${id}/log?${params}`, { signal },
    )
  },
  /** One worker's stored rows. The conversation tail often dropped them. */
  agentLog: (id: string, agentId: string) =>
    request<{ events: SwarmEvent[] }>(
      `/api/threads/${id}/agents/${encodeURIComponent(agentId)}/log`,
    ),

  files: (id: string, dir?: string, location?: FileLocation) => {
    const params = new URLSearchParams()
    if (dir) params.set("dir", dir)
    return request<{ workspace: string; files: FileEntry[]; file_view?: FileView }>(
      `/api/threads/${id}/files${fileQuery(location, params)}`,
    )
  },
  /** Every listed path that contains query. Not a capped sample. */
  searchFiles: (id: string, query: string, location?: FileLocation) =>
    request<{ workspace: string; files: FileEntry[]; file_view?: FileView }>(
      `/api/threads/${id}/files${fileQuery(location, new URLSearchParams({ q: query }))}`,
    ),
  upload: (id: string, files: File[]) => {
    const form = new FormData()
    for (const f of files) form.append("files", f)
    return request<{ files: Attachment[] }>(`/api/threads/${id}/files`, {
      method: "POST",
      body: form,
    }).then((r) => r.files)
  },
  downloadURL: (id: string, path: string, location?: FileLocation, mediaPreview = false) =>
    `/api/threads/${id}/download/${path.split("/").map(encodeURIComponent).join("/")}${fileQuery(location, mediaPreview ? new URLSearchParams({ preview: "media" }) : undefined)}`,
  generatedImageURL: (id: string, imageId: string) =>
    `/api/threads/${encodeURIComponent(id)}/generated-images/${encodeURIComponent(imageId)}`,

  inputImageURL: (id: string, imageId: string) =>
    `/api/threads/${id}/input-images/${encodeURIComponent(imageId)}`,
  extractImageText: (id: string, imageId: string, signal: AbortSignal) =>
    request<{ text: string }>(
      `/api/threads/${encodeURIComponent(id)}/input-images/${encodeURIComponent(imageId)}/ocr`,
      { method: "POST", signal },
    ),
  deleteFile: (id: string, path: string, location?: FileLocation) =>
    request<void>(
      `/api/threads/${id}/download/${path.split("/").map(encodeURIComponent).join("/")}${fileQuery(location)}`,
      { method: "DELETE" },
    ),
  reveal: (id: string, path?: string, location?: FileLocation) =>
    request<{ revealed: string }>(`/api/threads/${id}/reveal${fileQuery(location)}`, {
      method: "POST",
      body: JSON.stringify({ path: path ?? "" }),
    }),
  openURL: (url: string) =>
    request<{ opened: string }>("/api/open", {
      method: "POST",
      body: JSON.stringify({ url }),
    }),

  trace: (turnId: string) =>
    request<{ turn: Turn; events: SwarmEvent[]; llm_calls: unknown[] }>(
      `/api/trace/${turnId}`,
    ),

  threadSchedules: (id: string) =>
    request<{ schedules: Schedule[]; created_by: string[] }>(
      `/api/threads/${id}/schedules`,
    ),

  schedules: (opts?: { status?: string; kind?: string }) => {
    const params = new URLSearchParams()
    if (opts?.status) params.set("status", opts.status)
    if (opts?.kind) params.set("kind", opts.kind)
    const query = params.toString()
    return request<{ schedules: Schedule[]; unread: number }>(
      `/api/schedules${query ? `?${query}` : ""}`,
    )
  },
  createSchedule: (body: ScheduleCreate) =>
    request<{ schedule: Schedule }>("/api/schedules", {
      method: "POST",
      body: JSON.stringify(body),
    }).then((r) => r.schedule),
  schedule: (id: string) =>
    request<{ schedule: Schedule; runs: ScheduleRun[] }>(`/api/schedules/${id}`),
  patchSchedule: (id: string, patch: SchedulePatch) =>
    request<{ schedule: Schedule }>(`/api/schedules/${id}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    }).then((r) => r.schedule),
  deleteSchedule: (id: string) =>
    request<void>(`/api/schedules/${id}`, { method: "DELETE" }),
  runSchedule: (id: string) =>
    request<{ turn: Turn }>(`/api/schedules/${id}/run`, { method: "POST" }).then(
      (r) => r.turn,
    ),
  markScheduleRunRead: (rid: string) =>
    request<void>(`/api/schedules/runs/${rid}/read`, { method: "POST" }),

  remoteStatus: (signal?: AbortSignal) => request<RemoteStatus>("/api/remote/status", { signal }),
  startRemoteLogin: (newDevice = false, enableAccount = false) => request<RemoteStatus>("/api/remote/login", {
    method: "POST",
    body: JSON.stringify({
      ...(newDevice ? { new_device: true, confirmed: true } : {}),
      ...(enableAccount ? { enable_account: true } : {}),
      ...(desktopShell() ? { open_browser: true } : {}),
    }),
  }),
  cancelRemoteLogin: () => request<RemoteStatus>("/api/remote/login", { method: "DELETE" }),
  logoutRemote: () => request<RemoteStatus>("/api/remote/logout", { method: "POST", body: "{}" }),
  saveRemoteToken: (token: string) =>
    request<RemoteStatus>("/api/remote/token", {
      method: "PUT",
      body: JSON.stringify({ token }),
    }),
  remoteOffer: () =>
    request<RemoteOffer>("/api/remote/offer", { method: "POST", body: "{}" }),
  remoteBindings: () =>
    request<{ bindings: RemoteBinding[] }>("/api/remote/bindings").then(
      (r) => r.bindings ?? [],
    ),
  revokeRemoteBinding: (id: string) =>
    request<{ revoked: boolean }>(`/api/remote/bindings/${id}/revoke`, {
      method: "POST",
      body: "{}",
    }),
}
