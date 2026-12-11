import { create } from "zustand"
import { modelCatalog, modelCatalogForRevision } from "@/store/app-models"

function shownComposerModel(
  state: { models: ModelInfo[]; threads: Thread[]; meta?: Meta },
  threadId: string,
): string | undefined {
  const thread = state.threads.find((row) => row.id === threadId)
  return composerRequestModel(state.models, thread?.provider_id || state.meta?.default_provider, thread?.model)
}

import { applyPinnedOrder } from "@/lib/reorder"
import {
  applyAppearance,
  appearanceToUI,
  beginThemeRepaint,
  normalizeAppearance,
  readAppearance,
  writeAppearance,
  type Appearance,
} from "@/lib/appearance"
import { ApiError, api } from "@/lib/api"
import { toastError } from "@/store/toasts"
import { graphAPI } from "@/lib/graph/api"
import type { GraphEnrichmentMode } from "@/lib/graph/types"
import type { DeliveryOptions, InsertMode } from "@/lib/delivery-mode"
import { parseSlashSubmit } from "@/lib/slash-core"
import { imageGenerationErrorKey } from "@/lib/messages-image-generation"
import {
  changeWorkspaceScope,
  emptyWorkspaceFiles,
  ensureWorkspaceDir,
  refreshWorkspaceFiles,
  removeWorkspaceFile,
  resetWorkspaceFileLoads,
  searchWorkspaceFiles,
} from "@/store/workspace-files"
import { dataGenerationChanged } from "@/lib/data-generation"
import { closeClient } from "@/lib/client-open"
import { listDestForThread, setDeskDest } from "@/lib/desk-nav"
import { desktopShell, startPresence } from "@/lib/shell"
import {
  applyLocale,
  normalizeLocalePref,
  readLocalePref,
  resolveLocale,
  t,
  writeLocalePref,
  type LocalePref,
} from "@/lib/i18n"
import type { SendImage } from "@/lib/paste-image"
import {
  setThreadRunning,
} from "@/lib/thread-title"
import {
  emptyTranscript,
  MANAGER_ID,
  placePendingEdit,
  resumeFailedTurnTranscript,
  rewindTranscript,
  type TranscriptState,
} from "@/lib/transcript"
import { composerRequestModel } from "@/lib/models"
import type {
  Attachment,
  FileEntry,
  FileScope,
  FileView,
  Followup,
  Meta,
  ModelInfo,
  Thread,
  ThreadStatus,
  Turn,
  UsageSnapshot,
} from "@/lib/types"
import { useProjects } from "./projects"
import { planAskActions } from "./app-plan"
import { followupActions } from "./app-followup"
import { scheduleActions, type ScheduleSlice } from "./app-schedule"
import { steerInjectActions } from "./app-steer"
import { dropQueued, withRunningClock } from "./app-stream"
import { loadOpenedThread, type OpenThreadStream } from "./app-open"
import { turnControlActions } from "./app-turn-controls"
import { applyThreadListing } from "./app-thread-list"
import {
  bumpFollowups,
  dropMatchingFollowups,
  liveTurnUserText,
} from "./followup-sync"
import { explicitComposerRecovery } from "@/lib/composer-recovery"
import { composerDraftSession } from "@/lib/composer-draft"
import {
  clearAskSubmissions,
  loadAgentHistory,
  loadOlderHistory,
  loadUntilTurnHistory,
  rememberRewind,
  resetThreadHistory,
} from "./thread-history"

export type Theme = "light" | "dark" | "system"

export interface AppState extends ScheduleSlice {
  completionVisit?: number
  meta?: Meta
  models: ModelInfo[]
  modelsRevision?: number
  threads: Thread[]
  activeId?: string
  freshThreadId?: string
  rejectedEdit?: { threadId: string; seq: number; text: string }
  creatingThread: boolean
  modelSettingsPending: boolean
  setModelSettingsPending: (pending: boolean) => void
  transcript: TranscriptState
  status: ThreadStatus
  graphRequests: ReadonlySet<string>
  pendingStop?: { turnId?: string }
  turns: Turn[]
  followups: Followup[]
  files: FileEntry[]
  /** Direct listings already fetched, keyed by workspace directory. "" is the root. */
  fileListings: Record<string, FileEntry[]>
  loadedFileDirs: string[]
  fileDirErrors: Record<string, string>
  workspace: string
  taskWorkspace?: string
  fileScope: FileScope
  fileView?: FileView
  usage?: UsageSnapshot
  /** The first tail page is ready, or fallback SSE replay has acknowledged.
   *  Context usage and other metadata can still be loading. */
  loaded: boolean
  /** Older event pages exist above the loaded tail. */
  historyHasMore: boolean
  historyLoading: boolean
  connected: boolean
  error?: string
  theme: Theme
  locale: LocalePref
  font: Appearance["font"]
  uiFontSize: Appearance["uiFontSize"]
  contentFont: Appearance["contentFont"]
  fontSize: Appearance["fontSize"]
  codeFont: Appearance["codeFont"]
  codeFontSize: Appearance["codeFontSize"]
  contentWidth: Appearance["contentWidth"]
  transcriptMode: Appearance["transcriptMode"]
  palette: Appearance["palette"]
  /** Which sub-agent the right-hand panel is showing, if any. */
  selectedAgent?: string
  /** Worker id whose log is being fetched after a click. */
  agentLogLoading?: string

  boot: () => Promise<void>
  refreshThreads: () => Promise<void>
  /** Re-read running flags without toasting a dropped packet. */
  syncThreads: () => Promise<void>
  /** Re-lists every endpoint and writes the catalogs. Does not reboot the
   *  conversation — boot() would yank the open thread. */
  refreshCatalogs: () => Promise<void>
  openThread: (id: string, opts?: { keepList?: boolean; freshlyCreated?: boolean }) => Promise<void>
  /** Fetch an older page of the event log. Sized from the scroller height. */
  loadOlder: (clientHeight?: number) => Promise<void>
  /** Keep paging until this turn's user row is in the transcript. */
  loadUntilTurn: (turnId: string, clientHeight?: number) => Promise<boolean>
  /** Lands in projectId. Omit it and the conversation sits in Recents. */
  newThread: (projectId?: string, draftKey?: string, title?: string) => Promise<string | undefined>
  /** Highlights a project and loads its memory. Does not filter the list. */
  selectProject: (projectId?: string) => Promise<void>
  pinThread: (id: string, pinned: boolean) => Promise<void>
  reviewNow: () => Promise<void>
  renameThread: (id: string, title: string) => Promise<void>
  deleteThread: (id: string) => Promise<void>
  reorderThreads: (ids: string[]) => Promise<void>
  send: (text: string, images?: SendImage[], opts?: DeliveryOptions & { steer?: boolean; command?: "goal" | "plan"; files?: string[]; fromEventSeq?: number; threadId?: string; historyReport?: boolean; skipAnswer?: boolean }) => Promise<boolean>
  /** Starts a turn that records what this conversation has already established. */
  extractGraph: (threadId: string, clear?: boolean, ownerId?: string, semantic?: boolean | GraphEnrichmentMode) => Promise<boolean>
  continueFailed: (turnId: string) => Promise<boolean>
  setGoal: (text: string, threadId?: string) => Promise<boolean>
  setPlan: (text: string, threadId?: string) => Promise<boolean>
  savePlan: (text: string) => Promise<void>
  leavePlan: () => Promise<void>
  implementPlan: () => Promise<void>
  answerAsk: (
    callId: string,
    answers: Record<string, { answers: string[] }>,
    expectedTurnId?: string,
  ) => Promise<void>
  editGoal: (text: string) => Promise<boolean>
  resumeGoal: () => Promise<void>
  compactThread: () => Promise<void>
  interrupt: () => Promise<void>
  preempt: () => Promise<void>
  retractSteer: (seq: number) => Promise<boolean>
  reviseSteer: (seq: number, text: string) => Promise<void>
  steerFollowup: (id: string, mode?: InsertMode, expectedTurnId?: string) => Promise<void>
  deleteFollowup: (id: string) => Promise<boolean>
  requeueFollowup: (id: string, text: string) => Promise<void>
  clearFollowups: () => Promise<void>
  refreshFollowups: () => Promise<void>
  extendTurn: (proceed: boolean) => Promise<void>
  upload: (files: File[], threadId?: string) => Promise<Attachment[]>
  refreshFiles: () => Promise<void>
  setFileScope: (scope: FileScope) => void
  ensureFileDir: (dir: string) => Promise<void>
  searchFiles: (query: string) => Promise<FileEntry[]>
  removeFile: (path: string) => Promise<void>
  setTheme: (t: Theme, opts?: { persist?: boolean }) => void
  setLocale: (pref: LocalePref, opts?: { persist?: boolean }) => void
  setAppearance: (patch: Partial<Appearance>, opts?: { persist?: boolean }) => void
  selectAgent: (id?: string) => void
  setError: (message?: string) => void
}

let threadStream: OpenThreadStream | undefined
let openGeneration = 0

/** Set while a conversation is being created. Someone who clicks "New
 *  conversation" starts typing immediately, and a send that read activeId
 *  before the new id arrived would run the turn in the conversation they just
 *  left — visibly nowhere. */
let creating: Promise<string | undefined> | undefined

/** Same draft already in flight. A leftover Enter / IME echo must not start
 *  the turn and also enqueue it. */
const inflightDrafts = new Set<string>()

function inflightKey(id: string | undefined, text: string) {
  return `${id ?? ""}:${text.trim()}`
}

const THEME_KEY = "zwai.theme"

export const useApp = create<AppState>((set, get, store) => ({
  models: [],
  threads: [],
  creatingThread: false,
  modelSettingsPending: false,
  setModelSettingsPending: (modelSettingsPending) => set({ modelSettingsPending }),
  transcript: emptyTranscript(),
  status: { running: false },
  graphRequests: new Set(),
  turns: [],
  followups: [],
  ...emptyWorkspaceFiles(),
  loaded: false,
  historyHasMore: false,
  historyLoading: false,
  connected: false,
  theme: readTheme(),
  locale: readLocalePref(),
  ...readAppearance(),

  boot: async () => {
    applyTheme(get().theme)
    applyLocale(get().locale)
    applyAppearance(normalizeAppearance({
      font: get().font,
      ui_font_size: get().uiFontSize,
      content_font: get().contentFont,
      font_size: get().fontSize,
      code_font: get().codeFont,
      code_font_size: get().codeFontSize,
      content_width: get().contentWidth,
      transcript_mode: get().transcriptMode,
      palette: get().palette,
    }))
    startPresence(api, desktopShell() ? "desktop" : "web")
    // The theme menu works before /api/meta answers. A choice made meanwhile
    // is newer than whatever the reply carries.
    const themeChoice = themeChoices
    try {
      const [meta, models, threads] = await Promise.all([
        api.meta().then((meta) => {
          if (meta.ui) {
            get().setAppearance(normalizeAppearance(meta.ui), { persist: false })
          }
          const locale = meta.ui?.locale || meta.locale
          if (locale) {
            get().setLocale(normalizeLocalePref(locale), { persist: false })
          }
          // Desktop binds a fresh loopback port per engine, so localStorage
          // alone forgets the theme. config.yaml wins once it has one; until
          // then an explicit light/dark from this origin is carried over so an
          // upgrade does not reset it.
          const theme = parseTheme(meta.ui?.theme)
          if (themeChoices !== themeChoice) {
            // The user picked a theme while this read was in flight.
          } else if (theme) {
            get().setTheme(theme, { persist: false })
          } else if (meta.ui && get().theme !== "system") {
            migrateTheme(get().theme, themeChoice)
          }
          return meta
        }),
        api.models(),
        api.threads(),
        useProjects.getState().refresh(),
      ])
      set({ meta, ...modelCatalog(models), threads })
      await get().refreshSchedules()
      // Home page on launch. Nothing is selected: sidebar order is not
      // a remembered conversation.
      const recovery = explicitComposerRecovery(window.location.search)
      if (recovery.threadId) await get().openThread(recovery.threadId)
      else if (recovery.projectId && useProjects.getState().projects.some((project) => project.id === recovery.projectId)) {
        await get().selectProject(recovery.projectId)
      }
    } catch (e) {
      set({ error: message(e) })
    }
  },

  refreshThreads: async () => {
    const baseline = get().threads
    try {
      const incoming = await api.threads()
      set((s) => ({
        threads: applyThreadListing(s.threads, incoming, s.activeId, s.status, baseline),
      }))
    } catch (e) {
      set({ error: message(e) })
    }
    await get().refreshSchedules()
  },

  /** Keep folder progress current without toasting on a dropped packet. */
  syncThreads: async () => {
    const { threads: baseline, meta: baselineMeta, models: baselineModels, modelsRevision } = get()
    try {
      const [incoming, meta] = await Promise.all([
        api.threads(),
        api.meta().catch(() => undefined),
      ])
      const listed = meta && await modelCatalogForRevision(meta.models_revision, modelsRevision)
      if (meta && dataGenerationChanged(baselineMeta?.data_generation, meta.data_generation)) {
        await useProjects.getState().refresh({ revision: meta.projects_revision })
        clearAskSubmissions()
        set((s) => {
          const still = s.activeId != null && incoming.some((row) => row.id === s.activeId)
          return {
            threads: incoming,
            meta,
            ...(listed && s.models === baselineModels ? modelCatalog(listed) : {}),
            ...(still ? {} : {
              activeId: undefined,
              transcript: emptyTranscript(),
              status: { running: false },
            }),
          }
        })
        return
      }
      // The account portrait can switch modes while the listing is in flight.
      const currentMeta = get().meta
      const sameMode = currentMeta?.product_mode === meta?.product_mode &&
        currentMeta?.model_policy?.mode === meta?.model_policy?.mode
      const publish = meta && (currentMeta === baselineMeta || (sameMode && currentMeta?.models_revision === meta.models_revision))
      set((s) => ({
        threads: applyThreadListing(s.threads, incoming, s.activeId, s.status, baseline),
        ...(publish ? { meta } : {}),
        ...(publish && listed && s.models === baselineModels ? modelCatalog(listed) : {}),
      }))
      if (meta?.projects_revision) {
        await useProjects.getState().refresh({ revision: meta.projects_revision, silent: true })
      }
    } catch {
      // A background tick is not a user action.
    }
  },

  refreshCatalogs: async () => {
    const baseline = get().models
    try {
      await api.refreshModelCatalogs()
    } catch (e) {
      set({ error: message(e) })
    }
    try {
      const listed = await api.models()
      set((s) => s.models !== baseline && s.modelsRevision !== listed.models_revision ? {} : modelCatalog(listed))
    } catch (e) {
      set({ error: message(e) })
    }
  },

  selectProject: async (projectId) => {
    useProjects.getState().select(projectId)
    await useProjects.getState().loadMemory(projectId)
  },

  reviewNow: async () => {
    const id = get().activeId
    if (!id) {
      useProjects.getState().endReview("Open a conversation first.")
      return
    }
    useProjects.getState().beginReview(id, useProjects.getState().memoryProjectId, get().transcript.lastSeq)
    try {
      const { turn } = await api.reviewThread(id)
      if (turn?.id) useProjects.getState().awaitReview(turn.id, id)
    } catch (e) {
      // Idle is an answer: no finished turn, or memory is off. The banner
      // would make it look like the app broke; the panel is where they clicked.
      if (e instanceof ApiError && e.code === "idle") {
        useProjects.getState().endReview(
          "Nothing to review. Finish a turn in this project first.", id,
        )
        return
      }
      useProjects.getState().endReview(undefined, id)
      set({ error: message(e) })
    }
  },

  openThread: async (id, opts) => {
    set((s) => ({ completionVisit: (s.completionVisit ?? 0) + 1 }))
    // Leave Scheduled even when this conversation is already open; Open
    // findings would otherwise be a no-op and leave the page up. A project
    // topic stays on the project list; a loose one opens Conversations.
    // keepList leaves the rail where the reader already put it.
    const known = get().threads.find((th) => th.id === id)
    const guess = listDestForThread(known?.project_id)
    if (!opts?.keepList) setDeskDest(guess)
    closeClient()
    if (get().scheduleInboxOpen) {
      set({ scheduleInboxOpen: false, error: undefined })
    }
    if (get().activeId === id) return
    const generation = ++openGeneration
    dropQueued()
    threadStream?.close()
    threadStream = undefined
    resetThreadHistory()
    resetWorkspaceFileLoads()
    set((s) => ({
      activeId: id,
      freshThreadId: opts?.freshlyCreated ? id : undefined,
      error: undefined,
      transcript: emptyTranscript(),
      turns: [],
      followups: [],
      ...emptyWorkspaceFiles(),
      loaded: false,
      historyHasMore: false,
      historyLoading: false,
      selectedAgent: undefined,
      agentLogLoading: undefined,
      status: { running: false },
      pendingStop: undefined,
      usage: undefined,
      // The header clock dies with `status`. Keep the row's progress mark
      // so switching away from a live turn does not make the folder look idle.
      threads:
        s.activeId && s.activeId !== id && s.status.running
          ? setThreadRunning(
              s.threads,
              s.activeId,
              true,
              Boolean(s.status.awaiting_answer),
            )
          : s.threads,
    }))

    await loadOpenedThread(
      id, get, set,
      () => get().activeId === id && generation === openGeneration,
      (stream) => { threadStream = stream }, message, guess, store.subscribe, opts?.keepList,
    )
  },

  loadOlder: async (clientHeight) => {
    await loadOlderHistory(get, set, message, clientHeight)
  },

  loadUntilTurn: async (turnId, clientHeight) =>
    loadUntilTurnHistory(get, turnId, clientHeight),

  newThread: async (projectId, draftKey, title) => {
    set({ creatingThread: true })
    creating = (async () => {
      try {
        // Stamp before the create round-trip: a listing refresh that lands
        // while we wait must not idle the folder we are about to leave.
        const keepId = get().activeId
        const keepBusy = Boolean(keepId && get().status.running)
        const keepAsking = Boolean(get().status.awaiting_answer)
        if (keepBusy && keepId) {
          set((s) => ({
            threads: setThreadRunning(s.threads, keepId, true, keepAsking),
          }))
        }
        const thread = await api.createThread(title, undefined, projectId)
        // The recovery attribution must not advertise a new empty scope
        // while the only durable copy still belongs to the home composer.
        if (draftKey) await composerDraftSession(draftKey).transferTo(composerDraftSession(`thread:${thread.id}`))
        set((s) => {
          const rest = s.threads.filter((t) => t.id !== thread.id)
          return {
            threads: [
              thread,
              ...(keepBusy && keepId
                ? setThreadRunning(rest, keepId, true, keepAsking)
                : rest),
            ],
          }
        })
        await get().openThread(thread.id, { freshlyCreated: true })
        return thread.id
      } catch (e) {
        set({ error: message(e) })
        return undefined
      }
    })()
    try {
      return await creating
    } finally {
      creating = undefined
      set({ creatingThread: false })
    }
  },

  pinThread: async (id, pinned) => {
    try {
      const updated = await api.patchThread(id, { pinned })
      set((s) => ({
        threads: s.threads.map((t) => (t.id === id ? { ...t, ...updated } : t)),
      }))
    } catch (e) {
      set({ error: message(e) })
    }
  },

  renameThread: async (id, title) => {
    try {
      const updated = await api.patchThread(id, { title })
      set((s) => ({
        threads: s.threads.map((t) => (t.id === id ? updated : t)),
      }))
    } catch (e) {
      set({ error: message(e) })
    }
  },

  deleteThread: async (id) => {
    try {
      await api.deleteThread(id)
      clearAskSubmissions(id)
      const remaining = get().threads.filter((t) => t.id !== id)
      set({ threads: remaining })
      if (get().activeId === id) {
        threadStream?.close()
        threadStream = undefined
        set({ activeId: undefined, transcript: emptyTranscript(), loaded: false, followups: [], pendingStop: undefined })
        if (remaining.length > 0) await get().openThread(remaining[0].id)
      }
    } catch (e) {
      set({ error: message(e) })
    }
  },

  reorderThreads: async (ids) => {
    set({ threads: applyPinnedOrder(get().threads, ids) })
    try {
      const listed = await api.reorderThreads(ids)
      set({ threads: listed })
    } catch (e) {
      set({ error: message(e) })
      await get().refreshThreads()
    }
  },

  send: async (text, images, opts) => {
    if (get().meta?.startup === "restoring") return false
    if (opts?.fromEventSeq) {
      const id = get().activeId
      if (!id) return false
      const generation = openGeneration
      const from = opts.fromEventSeq
      const cut = get().transcript.agents[MANAGER_ID]?.blocks.find(
        (b) => b.kind === "user" && b.seq === from,
      )
      // Before any await: this bubble stays with the new text, everything
      // below it is gone. Waiting on currentThread first would paint the
      // unedited bubble for a frame, which is the opposite of Codex.
      rememberRewind(id, from, get().transcript.lastSeq)
      dropQueued()
      bumpFollowups()
      set((s) => ({
        transcript: placePendingEdit(
          rewindTranscript(s.transcript, from),
          text,
          cut?.images,
        ),
        followups: [],
        rejectedEdit: undefined,
        status: withRunningClock(s.status),
        threads: s.activeId ? setThreadRunning(s.threads, s.activeId, true) : s.threads,
        error: undefined,
      }))
      try {
        const shown = shownComposerModel(get(), id)
        if (opts.historyReport) await api.startTurn(id, text, images, opts.files, from, true, shown)
        else await api.startTurn(id, text, images, opts.files, from, undefined, shown)
        void get().refreshFollowups()
        void get().refreshThreads()
        return true
      } catch (e) {
        if (get().activeId !== id || openGeneration !== generation) return false
        set({ activeId: undefined })
        const recovery = get().openThread(id)
        const recoveryGeneration = openGeneration
        await recovery
        if (get().activeId === id && openGeneration === recoveryGeneration) {
          set({ error: message(e), rejectedEdit: { threadId: id, seq: from, text } })
          if (cut?.turnId) await get().loadUntilTurn(cut.turnId)
        }
        return false
      }
    }
    const command = opts?.command ?? (parseSlashSubmit(text)?.id === "image" ? "image" : undefined)
    const target = opts?.threadId ?? (creating ? undefined : get().activeId)
    const key = inflightKey(target, text)
    if (inflightDrafts.has(key)) return false
    inflightDrafts.add(key)
    try {
      let id = target ?? await currentThread(get)
      if (!id) {
        id = await get().newThread()
        if (!id) return false
      }
      const status = id === get().activeId ? get().status : (await api.thread(id)).status
      // A live question is not a follow-up: Enter is Other for every
      // unanswered prompt. Queueing here would wait for a turn that cannot
      // finish until this answer lands.
      if (!command && !opts?.historyReport && !opts?.skipAnswer && status.awaiting_answer) {
        if (images?.length || opts?.files?.length) {
          set({ error: "Attachments cannot be sent as an answer to a pending question. Answer the question with text first; the draft was kept." })
          return false
        }
        const turn = status.turn_id
        const call = id === get().activeId
          ? get().transcript.agents.manager?.blocks.filter((block) =>
            block.turnId === turn && block.question?.pending).at(-1)?.question?.callId
          : undefined
        await api.answerTurn(id, { text, ...(turn ? { expected_turn_id: turn } : {}), ...(call ? { call_id: call } : {}) })
        set({ error: undefined })
        return true
      }
      // Pasted images have nowhere to wait: the follow-up row is text. They
      // inject now rather than being dropped on the floor.
      const deliveryMode = !command && !opts?.historyReport ? opts?.deliveryMode : undefined
      const queue =
        !command &&
        !opts?.historyReport &&
        !deliveryMode &&
        !opts?.steer &&
        status.running &&
        !(images && images.length > 0) &&
        !(opts?.files && opts.files.length > 0)
      if (queue) {
        if (id === get().activeId && liveTurnUserText(status, get().transcript) === text.trim()) {
          return false
        }
        try {
          const item = await api.enqueueFollowup(id, text)
          bumpFollowups()
          set((s) => s.activeId === id ? { followups: [...s.followups, item] } : {})
          return true
        } catch (e) {
          if (!(e instanceof ApiError && e.code === "idle")) throw e
        }
      }
      if (!command && opts?.steer && id === get().activeId) {
        const kept = dropMatchingFollowups(get().followups, text)
        if (kept.length !== get().followups.length) {
          const dropped = get().followups.filter((f) => !kept.includes(f))
          bumpFollowups()
          set({ followups: kept })
          await Promise.all(
            dropped.map((f) => api.deleteFollowup(id, f.id).catch(() => undefined)),
          )
        }
      }
      // Event sequences belong to one conversation, including after navigation.
      const sentSeq = get().activeId === id ? get().transcript.lastSeq : 0
      // Plan entry must reject a newly busy target, while goals may update its live turn.
      const shown = shownComposerModel(get(), id)
      const delivery = deliveryMode && await api.deliver(id, deliveryMode, text, images, opts?.files, shown, opts?.expectedTurnId)
      if (delivery && delivery.followup) {
        const item = delivery.followup
        bumpFollowups()
        if (get().activeId === id) set((s) => ({ followups: [...s.followups.filter((row) => row.id !== item.id), item] }))
        return true
      }
      const accepted = delivery
        ? { steered: Boolean(delivery.steer_seq), turn: delivery.turn }
        : opts?.historyReport
        ? { steered: false, turn: await api.startTurn(id, text, images, opts?.files, undefined, true, shown) }
        : (command === "plan" || command === "image")
          ? { steered: false, turn: await api.startTurn(id, text, images, opts?.files, undefined, undefined, shown) }
          : await api.steer(id, text, images, opts?.files, shown)
      set((s) => {
        // The acknowledgement may arrive after this turn's terminal event.
        if (s.activeId !== id || (!s.status.running &&
          ((accepted.turn?.id && (s.status.turn_id === accepted.turn.id ||
            s.transcript.turns.some((t) => t.id === accepted.turn?.id && t.status !== "running"))) ||
            (accepted.steered && s.transcript.lastSeq > sentSeq)))) return {}
        return {
          status: withRunningClock(s.status),
          threads: setThreadRunning(s.threads, id, true),
        }
      })
      void get().refreshFollowups()
      void get().refreshThreads()
      return true
    } catch (e) {
      set({ error: command === "image" ? imageSendError(e, get().locale) : message(e) })
      return false
    } finally {
      inflightDrafts.delete(key)
    }
  },

  extractGraph: async (threadId, clear = false, ownerId, semantic = false) => {
    const { activeId, status, graphRequests, meta } = get()
    if (!threadId || meta?.startup === "restoring" ||
        (activeId === threadId && status.running) || graphRequests.has(threadId)) return false
    set({ graphRequests: new Set(graphRequests).add(threadId), error: undefined })
    try {
      const turn = await graphAPI.extract(threadId, clear, ownerId, semantic)
      set((s) => {
        if (s.activeId !== threadId || (!s.status.running &&
          (s.status.turn_id === turn.id || s.transcript.turns.some((t) => t.id === turn.id && t.status !== "running")))) return {}
        return {
          error: undefined,
          status: withRunningClock(s.status, { turn_id: turn.id }),
          threads: setThreadRunning(s.threads, threadId, true),
          turns: s.turns.some((item) => item.id === turn.id) ? s.turns : [...s.turns, turn],
        }
      })
      void get().refreshThreads()
      return true
    } catch (e) {
      if (get().activeId === threadId) set({ error: message(e) })
      return false
    } finally {
      set((s) => {
        const graphRequests = new Set(s.graphRequests)
        graphRequests.delete(threadId)
        return { graphRequests }
      })
    }
  },

  continueFailed: async (turnId) => {
    const { activeId: id, meta, transcript } = get()
    if (meta?.startup === "restoring") return false
    if (!id || !turnId) return false
    const generation = openGeneration
    const failedSeq = transcript.turns.find((turn) => turn.id === turnId)?.completedSeq
    try {
      await api.continueFailedTurn(id, turnId)
      if (openGeneration !== generation) return true
      set((s) => {
        // A retry keeps its turn ID. A different terminal receipt for that
        // turn means the stream already settled the new attempt.
        const completedSeq = s.transcript.turns.find((turn) => turn.id === turnId)?.completedSeq
        if (s.activeId === id && completedSeq !== undefined && completedSeq !== failedSeq) return {}
        const threads = setThreadRunning(s.threads, id, true)
        if (s.activeId !== id) return { threads }
        const elapsed = Math.max(0, s.turns.find((turn) => turn.id === turnId)?.duration_ms ?? 0)
        const started = new Date(Date.now() - elapsed).toISOString()
        const clock = s.status.turn_id === turnId && s.status.running && s.status.started_at
          ? { ...s.status, awaiting_continue: false }
          : withRunningClock(s.status, { turn_id: turnId, started_at: started, awaiting_continue: false })
        return {
          threads,
          error: undefined,
          status: clock,
          transcript: resumeFailedTurnTranscript(s.transcript, turnId),
        }
      })
      return true
    } catch (e) {
      if (get().activeId === id && openGeneration === generation) set({ error: message(e) })
      return false
    }
  },

  setGoal: async (text, threadId) => {
    let id = threadId ?? await currentThread(get)
    if (!id) {
      id = await get().newThread()
      if (!id) return false
    }
    try {
      const running = id === get().activeId ? get().status.running : (await api.thread(id)).status.running
      if (text.trim() && !running) {
        // Let the engine interpret the command once, preserving command literals
        // inside its argument. Steer also handles a turn starting during this send.
        set({ error: undefined })
        return await get().send(`/goal ${text}`, undefined, { threadId: id, command: "goal" })
      }
      const updated = await api.patchThread(id, { goal: text })
      set((s) => ({
        threads: s.threads.map((t) => (t.id === id ? { ...t, ...updated } : t)),
        error: undefined,
      }))
      return true
    } catch (e) {
      set({ error: message(e) })
      return false
    }
  },

  editGoal: async (text) => {
    const id = get().activeId
    if (!id || get().meta?.startup === "restoring") return false
    try {
      const updated = await api.patchThread(id, { goal: text, goal_edit: true })
      set((s) => ({
        threads: s.threads.map((t) => (t.id === id ? { ...t, ...updated } : t)),
        error: undefined,
      }))
      return true
    } catch (e) {
      set({ error: message(e) })
      return false
    }
  },

  resumeGoal: async () => {
    const id = get().activeId
    if (!id) return
    try {
      const updated = await api.patchThread(id, { goal_resume: true })
        set((s) => ({
          threads: setThreadRunning(
            s.threads.map((t) => (t.id === id ? { ...t, ...updated } : t)),
            id,
            Boolean(updated.running),
          ),
          status: updated.running ? withRunningClock(s.status) : s.status,
          error: undefined,
        }))
    } catch (e) {
      set({ error: message(e) })
    }
  },

  ...planAskActions(set, get, {
    currentThread: () => currentThread(get),
    openGeneration: () => openGeneration,
    fail: message,
    withRunningClock,
  }),

  ...scheduleActions(set, get, { fail: message }),

  ...steerInjectActions(set, get, message),

  compactThread: async () => {
    const id = get().activeId
    if (!id) return
    try {
      const got = await api.compactThread(id)
      set((s) => ({
        threads: s.threads.map((t) => (t.id === id ? { ...t, ...got.thread } : t)),
        usage: got.usage ?? s.usage,
        error: undefined,
      }))
    } catch (e) {
      set({ error: message(e) })
    }
  },

  ...followupActions(set, get, message),

  ...turnControlActions(set, get, () => openGeneration, () => threadStream?.reconnect(), message),

  upload: async (files, threadId) => {
    const target = threadId ?? (creating ? undefined : get().activeId)
    let id = target ?? await currentThread(get)
    if (!id) {
      id = await get().newThread()
      if (!id) return []
    }
    try {
      const saved = await api.upload(id, files)
      await get().refreshFiles()
      return saved
    } catch (e) {
      set({ error: message(e) })
      return []
    }
  },

  refreshFiles: () => refreshWorkspaceFiles(get, set).catch(() => {
    // The Files panel is secondary; a failure here must not break the chat.
  }),
  setFileScope: (fileScope) => {
    if (changeWorkspaceScope(get, set, fileScope)) void get().refreshFiles()
  },
  ensureFileDir: (dir) => ensureWorkspaceDir(get, set, dir),
  searchFiles: (query) => searchWorkspaceFiles(get, query),

  removeFile: (path) => removeWorkspaceFile(get, (error) => set({ error }), path),

  setTheme: (theme, opts) => {
    try {
      // A first-paint cache. config.yaml is the record that survives the
      // desktop origin changing.
      localStorage.setItem(THEME_KEY, theme)
    } catch {
      // Not remembering the choice is better than refusing to apply it.
    }
    applyTheme(theme)
    set({ theme })
    if (opts?.persist === false) return
    themeChoices++
    saveTheme(theme)
  },

  setLocale: (pref, opts) => {
    const locale = normalizeLocalePref(pref)
    writeLocalePref(locale)
    applyLocale(locale)
    set({ locale })
    if (opts?.persist === false) return
    persistUI({ locale })
  },

  setAppearance: (patch, opts) => {
    const cur = get()
    const next = normalizeAppearance({
      font: patch.font ?? cur.font,
      ui_font_size: patch.uiFontSize ?? cur.uiFontSize,
      content_font: patch.contentFont ?? cur.contentFont,
      font_size: patch.fontSize ?? cur.fontSize,
      code_font: patch.codeFont ?? cur.codeFont,
      code_font_size: patch.codeFontSize ?? cur.codeFontSize,
      content_width: patch.contentWidth ?? cur.contentWidth,
      transcript_mode: patch.transcriptMode ?? cur.transcriptMode,
      palette: patch.palette ?? cur.palette,
    })
    writeAppearance(next)
    applyAppearance(next)
    set(next)
    if (opts?.persist === false) return
    persistUI(changedUI(patch, next))
  },

  selectAgent: (selectedAgent) => {
    set({ selectedAgent, agentLogLoading: undefined })
    if (selectedAgent) void loadAgentHistory(get, set, message, selectedAgent)
  },
  setError: (error) => set({ error }),
}))

/** The conversation an action should apply to, once any conversation being
 *  created has arrived. */
async function currentThread(get: () => AppState): Promise<string | undefined> {
  if (creating) await creating
  return get().activeId
}

function imageSendError(error: unknown, locale: AppState["locale"]): string {
  const key = error instanceof ApiError ? imageGenerationErrorKey(error.code) : undefined
  return key ? t(resolveLocale(locale), key) : message(error)
}

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

type UIPatch = NonNullable<Parameters<typeof api.saveSettings>[0]["ui"]>

// Each chrome action sends only what it changed; the server keeps the rest.
// Writing this tab's whole cache would undo a palette or language another
// window saved since this one loaded.
function persistUI(ui: UIPatch) {
  if (!Object.keys(ui).length) return
  void api.saveSettings({ ui }).catch(() => undefined)
}

const UI_FIELD: Record<keyof Appearance, keyof ReturnType<typeof appearanceToUI>> = {
  font: "font",
  uiFontSize: "ui_font_size",
  contentFont: "content_font",
  fontSize: "font_size",
  codeFont: "code_font",
  codeFontSize: "code_font_size",
  contentWidth: "content_width",
  transcriptMode: "transcript_mode",
  palette: "palette",
}

function changedUI(patch: Partial<Appearance>, next: Appearance): UIPatch {
  const ui = appearanceToUI(next, "system")
  const out: Record<string, string> = {}
  for (const key of Object.keys(patch) as Array<keyof Appearance>) {
    if (patch[key] === undefined || !UI_FIELD[key]) continue
    out[UI_FIELD[key]] = ui[UI_FIELD[key]]
  }
  return out
}

/** Counts the user's theme picks, so a boot read that started earlier can
 *  tell it is stale. */
let themeChoices = 0
let themeQueue: Promise<void> = Promise.resolve()
let themePending: Theme | undefined
let themeRetry: ReturnType<typeof setTimeout> | undefined
const THEME_RETRY_MS = 2000
const THEME_ATTEMPTS = 5

// Writes go one at a time and only the newest unsent pick is sent, so the
// last choice is the one config.yaml keeps. A failed write (409 while the
// engine restores) is retried; after the last attempt the user is told the
// theme only applies to this window.
function saveTheme(theme: Theme) {
  themePending = theme
  if (themeRetry !== undefined) {
    clearTimeout(themeRetry)
    themeRetry = undefined
  }
  themeQueue = themeQueue.then(() => flushTheme(1))
}

async function flushTheme(attempt: number) {
  const theme = themePending
  if (theme === undefined) return
  themePending = undefined
  try {
    await api.saveSettings({ ui: { theme } })
  } catch {
    if (themePending !== undefined) return
    if (attempt >= THEME_ATTEMPTS) {
      toastError(t(resolveLocale(useApp.getState().locale), "theme.saveFailed"), { id: "theme-save" })
      return
    }
    themePending = theme
    themeRetry = setTimeout(() => {
      themeRetry = undefined
      themeQueue = themeQueue.then(() => flushTheme(attempt + 1))
    }, THEME_RETRY_MS)
  }
}

// The server stores the carried-over theme only while it still has none, and
// answers with what it kept, so a choice another window saved wins.
function migrateTheme(theme: Theme, choice: number) {
  void api
    .saveSettings({ ui: { theme, theme_if_unset: true } })
    .then((settings) => {
      const kept = parseTheme(settings?.ui?.theme)
      if (kept && kept !== useApp.getState().theme && themeChoices === choice) {
        useApp.getState().setTheme(kept, { persist: false })
      }
    })
    .catch(() => undefined)
}

/** A recorded theme, or undefined when config.yaml has none yet. */
function parseTheme(value: string | undefined): Theme | undefined {
  return value === "light" || value === "dark" || value === "system"
    ? value
    : undefined
}

function readTheme(): Theme {
  // Storage can be missing or throw outright (private browsing, an embedded
  // webview). The theme is a preference, not something worth failing to start
  // the app over.
  try {
    const stored = localStorage.getItem(THEME_KEY)
    return stored === "light" || stored === "dark" ? stored : "system"
  } catch {
    return "system"
  }
}

export function applyTheme(theme: Theme) {
  if (typeof document === "undefined") return
  const dark =
    theme === "dark" ||
    (theme === "system" &&
      window.matchMedia?.("(prefers-color-scheme: dark)").matches)
  const next = Boolean(dark)
  const root = document.documentElement
  if (root.classList.contains("dark") === next) return
  beginThemeRepaint(root)
  root.classList.toggle("dark", next)
}
