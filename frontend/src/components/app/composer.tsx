import { PendingAskDock } from "./ask-card"
import { CapabilityNotice } from "./capability-notice"
import { ocrLabel } from "@/lib/ocr"
import { ComposerContextMeter, ComposerSlashMenu } from "./composer-widgets"
import { VoiceInputControl } from "./voice-input-control"
import { useComposerSpeech } from "@/lib/use-composer-speech"
import { afterBrandLaunch } from "@/lib/brand-launch"
import { LoaderCircle, ShieldCheck, Square } from "lucide-react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type DragEvent, type KeyboardEvent, type SetStateAction } from "react"
import { ComposerDraftStatus } from "@/components/app/composer-draft-status"
import { useComposerDraft } from "@/lib/use-composer-draft"
import { composerDraftSession, draftFile, type LocalDraftFile } from "@/lib/composer-draft"
import { composerDelivery, filesForSend } from "@/lib/composer-delivery"

import { ComposerAttachments } from "@/components/app/composer-attachments"
import { InlineEditor } from "./inline-editor"
import type { InlineDraft } from "@/lib/inline-draft"
import { useInlineDraft } from "./use-inline-draft"
import { ComposerAddMenu } from "@/components/app/composer-add-menu"
import { DeliveryMenu } from "@/components/app/delivery-menu"
import { ModelPicker } from "@/components/app/model-picker"
import { GoalBanner } from "@/components/app/goal-banner"
import { PlanBanner } from "@/components/app/plan-banner"
import { ScheduleBanner } from "@/components/app/schedule-banner"
import { QueueTray } from "@/components/app/queue-tray"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { ThinkingPicker } from "./thinking-picker"
import { ComposerSendButton } from "./composer-send"
import { Textarea } from "@/components/ui/textarea"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import {
  composerCornerActions,
  composerDraftSubmittable,
} from "@/lib/composer-actions"
import { clearComposerPad, resizeComposerArea, syncComposerPad } from "@/lib/composer-chrome"
import {
  filesFromDataTransfer,
  isFileDrag,
} from "@/lib/composer-drop"
import { afterImeSettles, enterSendsMessage, imeOwnsKey } from "@/lib/ime"
import {
  clearSlashCommand,
  commandNeedsArgument,
  completeSlashCommand,
  filterSlashCommands,
  localizedSlashCommands,
  nextSlashIndex,
  parseSlashSubmit,
  slashDraft,
  stripSlashToken,
  normalizeSlashPrefix,
  type SlashCommand,
} from "@/lib/slash"
import {
  isPasteImage,
  MAX_PASTE_IMAGES,
  MAX_PASTE_IMAGE_BYTES,
  filesFromClipboard,
  plainTextFromClipboard,
  recoverDroppedPaste,
  revokePasteImages,
  toSendImages,
  type PasteImage,
  type SendImage,
} from "@/lib/paste-image"
import { lastFailedTurnError } from "@/lib/transcript"
import type { GoalVerificationProgress } from "@/lib/goal-verification-progress"
import { formatQuotedMessage, uploadNotice, type Quote } from "@/lib/quote"
import type { Attachment, Followup, ModelInfo, UsageSnapshot } from "@/lib/types"
import { windowForSelection } from "@/lib/usage"
import { displayedModel } from "@/lib/models"
import { refreshCapabilities } from "@/lib/refresh-capabilities"
import { useT } from "@/lib/use-t"
import { chromeTypeClass, contentTypeClass } from "@/lib/chrome-type"
import { cn } from "@/lib/utils"
import { activeWake } from "@/lib/schedule-view"
import { dismissPrediction, predictionToInsert, predictionsEnabled, useDismissedPredictionTurn } from "@/lib/composer-prediction"
import { emptyPredictionDraft } from "@/lib/composer-prediction-policy"
import { useApp } from "@/store/app"
import type { DeliveryMode, DeliveryOptions, InsertMode } from "@/lib/delivery-mode"

const composerTextLayout = `${contentTypeClass} px-4 py-3`

/** The composer. Enter while a turn is running queues a follow-up for after
 *  it finishes. ⌘Enter (or Steer on a queued row) injects into this turn. */
export function Composer({
  running,
  activeTurnId,
  waitingForAnswer,
  compressing,
  models,
  provider,
  model,
  onModelChange,
  reasoning,
  reasoningLevels,
  onReasoningChange,
  modelSettingsPending,
  onSend,
  onResolveThread,
  draftKey,
  onStop,
  stopping,
  onUpload,
  onRefreshModels,
  onEditProviders,
  disabled: readOnly,
  creatingThread,
  restoring,
  canStopWhileRestoring,
  prefill,
  prefillToken,
  focusSignal,
  quotes,
  onQuotesChange,
  followups,
  onSteerFollowup,
  onDeleteFollowup,
  onEditFollowup,
  onClearFollowups,
  usage,
  goal,
  goalComplete,
  goalBlocked,
  goalBlockReason,
  goalVerification,
  goalCapped,
  goalIdle,
  goalPauseReason,
  goalStartedAt,
  contextChars,
  contextBudget,
  onSetGoal,
  onClearGoal,
  onEditGoal,
  onResumeGoal,
  onCompact,
  onOpenSideChat,
  planMode,
  planMarkdown,
  awaitingAnswer,
  onSetPlan,
  onSavePlan,
  onImplementPlan,
  onLeavePlan,
}: {
  running: boolean
  /** Live auto-compact. The transcript already has a notice; this banner is
   *  so a queued follow-up is not mistaken for a freeze. */
  compressing?: boolean
  models: ModelInfo[]
  provider?: string
  model?: string
  onModelChange: (providerId: string, model: string) => void
  /** The conversation's thinking level: "" for the model's default. */
  reasoning?: string
  /** Explicit levels the server offers, in order. */
  reasoningLevels: string[]
  onReasoningChange: (level: string) => void
  modelSettingsPending?: boolean
  activeTurnId?: string
  waitingForAnswer?: boolean
  onSend: (text: string, images?: SendImage[], opts?: DeliveryOptions & { files?: string[]; threadId?: string }) => void | boolean | Promise<boolean>
  onResolveThread?: () => Promise<string | undefined>
  draftKey?: string
  onStop: () => void
  stopping?: boolean
  onUpload: (files: File[], threadId?: string) => Promise<Attachment[]>
  onRefreshModels?: () => Promise<void>
  onEditProviders?: () => void
  disabled?: boolean
  creatingThread?: boolean
  restoring?: boolean
  canStopWhileRestoring?: boolean
  /** Bumped by the empty state (or a shortcut) to drop text into the box
   *  without the composer being a controlled field of the whole app. */
  prefill?: string
  prefillToken?: number
  focusSignal: number
  /** Snippets pulled out of the transcript. Shown as chips, then tagged
   *  onto the send so the model can tell a highlight from the request. */
  quotes?: Quote[]
  onQuotesChange?: (quotes: Quote[]) => void
  followups?: Followup[]
  onSteerFollowup?: (item: Followup, mode?: InsertMode) => void
  onDeleteFollowup?: (item: Followup) => void
  /** Pull this waiting row into the box. The caller removes it from the tray. */
  onEditFollowup?: (item: Followup) => void
  onClearFollowups?: (items: Followup[]) => void
  usage?: UsageSnapshot | null
  goal?: string
  goalComplete?: boolean
  goalBlocked?: boolean
  goalBlockReason?: string
  goalVerification?: GoalVerificationProgress | null
  goalCapped?: boolean
  goalIdle?: boolean
  goalPauseReason?: string
  goalStartedAt?: string
  contextChars?: number
  contextBudget?: number
  onSetGoal?: (text: string, threadId?: string) => void | boolean | Promise<boolean>
  onClearGoal?: () => boolean | Promise<boolean>
  onEditGoal?: (text: string) => boolean | Promise<boolean>
  onResumeGoal?: () => void
  onCompact?: () => void
  onOpenSideChat?: (question: string) => boolean
  planMode?: boolean
  planMarkdown?: string
  awaitingAnswer?: boolean
  onSetPlan?: (text: string, threadId?: string) => void | boolean | Promise<boolean>
  onSavePlan?: (text: string, original: string) => Promise<boolean>
  onImplementPlan?: () => void
  onLeavePlan?: () => void
}) {
  const t = useT()
  const lastTurnError = useApp((s) => lastFailedTurnError(s.transcript.turns))
  const parkedWait = useApp(
    (s) =>
      !s.status.running &&
      Boolean(s.status.waiting || activeWake(s.schedules, s.activeId)),
  )
  const prediction = useApp((s) => s.transcript.prediction)
  const predictionsOn = useApp((s) => predictionsEnabled(s.meta?.swarm?.composer_predictions))
  const hideModels = useApp((s) => s.meta?.model_policy ? !s.meta.model_policy.configurable : s.meta?.product_mode === "fofa")
  const dismissedPredictionTurn = useDismissedPredictionTurn()
  const durable = useComposerDraft(draftKey)
  const [localText, setLocalText] = useState("")
  const [localFiles, setLocalFiles] = useState<LocalDraftFile[]>([])
  const stored = durable.snapshot?.draft
  const text = stored?.text ?? localText
  const uploads = stored?.uploads ?? []
  const fileNotice = uploadNotice(uploads)
  const attachments = durable.snapshot?.draft.files ?? localFiles
  const pending = attachments.filter((file) => file.kind === "file").map((file) => file.file)
  const pasted = attachments.filter((file) => file.kind === "image").map((file) => ({
    id: file.id, name: file.name, mime: file.mime, file: file.file, previewUrl: file.previewUrl || "",
  }))
  const setText = (next: SetStateAction<string>) => durable.session
    ? durable.session.update({ text: (typeof next === "function" ? next(text) : next) }) : setLocalText(next)
  const addAttachments = (files: File[], workspaceOnly = false) => {
    if (durable.session) {
      if (workspaceOnly) durable.session.addFiles(files, "file")
      else durable.session.addSelection(files)
      return
    }
    let remaining = MAX_PASTE_IMAGES - pasted.length
    const incoming = files.flatMap(file => {
      if (workspaceOnly || !isPasteImage(file)) return [draftFile(file, "file")]
      if (file.size > MAX_PASTE_IMAGE_BYTES || remaining <= 0) return []
      remaining--
      return [draftFile(file, "image")]
    })
    setLocalFiles(previous => [...previous, ...incoming])
  }
  const removeAttachments = (id?: string) => {
    const files = id ? attachments.filter(item => item.id !== id) : []
    if (durable.session) durable.session.update({ files })
    else {
      revokePasteImages(pasted.filter(image => !id || image.id === id))
      setLocalFiles(files)
    }
  }
  const [submitting, setSubmitting] = useState(false)
  const [slashRejected, setSlashRejected] = useState<"attachments" | "side" | "ocr">()
  const submittingRef = useRef(false)
  const requiresPlanning = Boolean(durable.snapshot?.draft.planning_only && !planMode)
  const disabled = readOnly || creatingThread || restoring || submitting || Boolean(durable.snapshot && (!durable.snapshot.loaded || durable.snapshot.busy || durable.snapshot.conflict || durable.snapshot.draft.state !== "editing"))
  const quoted = durable.snapshot?.draft.quotes ?? quotes ?? []
  // The eligible prediction object, gated on everything that makes a ghost
  // suggestion inappropriate right now. Tab-insert and the chip row below the
  // last answer both read from this, so they agree on when a suggestion is
  // live.
  const suggestion =
    predictionsOn && !running && !awaitingAnswer && !disabled &&
    emptyPredictionDraft(text, quoted.length, uploads.length + pending.length + pasted.length) &&
    prediction && prediction.turnId !== dismissedPredictionTurn
      ? prediction
      : undefined
  const suggestionText = suggestion?.text ?? ""
  const visibleSuggestion = !stopping && text === "" ? suggestionText : ""
  const [uploading, setUploading] = useState(false)
  const [composerMenu, setComposerMenu] = useState<null | "model" | "tools" | "thinking">(null)
  const showComposerMenu = (which: "model" | "tools" | "thinking", next: boolean) => {
    setComposerMenu((current) => (next ? which : current === which ? null : current))
  }
  const [slashIndex, setSlashIndex] = useState(0)
  const [draftOverflows, setDraftOverflows] = useState(false)
  const areaRef = useRef<HTMLTextAreaElement>(null)
  const focusInline = useRef<(() => void) | null>(null)
  const suggestionMeasureRef = useRef<HTMLDivElement>(null)
  const speechInput = useComposerSpeech({ scope: draftKey, text, onText: setText, textarea: areaRef, disabled: Boolean(disabled) })
  const pinCaret = useRef<number | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const dockRef = useRef<HTMLDivElement>(null)
  // WebKit fires compositionend, then the Enter that confirmed leftover
  // Latin, with isComposing already false. Stay "composing" until that
  // keydown has run, or leftover English becomes a send.
  const composingRef = useRef(false)
  const cancelImeSettle = useRef<(() => void) | null>(null)
  const pastedRef = useRef<PasteImage[]>([])
  pastedRef.current = pasted
  // CJK IMEs write the committed string back after we clear the box.
  // Swallow that echo so a leftover Enter cannot queue the live turn.
  const echoRef = useRef("")
  useLayoutEffect(() => { echoRef.current = "" }, [draftKey, durable.snapshot?.restoredAt])
  const pastedOverEcho = useRef(false)
  // Recovery waits until after this task. A microtask runs before the
  // browser inserts, so it used to write the paste and then the browser
  // wrote it again.
  const pasteRecover = useRef<number | null>(null)

  useEffect(() => () => cancelImeSettle.current?.(), [])
  useEffect(
    () => () => {
      if (pasteRecover.current != null) window.clearTimeout(pasteRecover.current)
    },
    [],
  )
  useEffect(() => () => { if (!draftKey) revokePasteImages(pastedRef.current) }, [draftKey])

  // The box sits on the transcript. Without this pad the last line hides
  // under it, which is the whole reason the fade exists.
  useLayoutEffect(() => {
    const el = dockRef.current
    if (!el) return
    const apply = () => syncComposerPad(el, el.offsetHeight)
    apply()
    if (typeof ResizeObserver === "undefined") {
      return () => clearComposerPad(el)
    }
    const ro = new ResizeObserver(apply)
    ro.observe(el)
    return () => {
      ro.disconnect()
      clearComposerPad(el)
    }
  }, [])

  useEffect(() => {
    if (!prefillToken) return
    setText(prefill ?? "")
    // A pulled-in queue edit has to submit as a follow-up. Images and files
    // cannot wait in that queue; leaving them attached would inject this turn.
    removeAttachments()
  }, [prefillToken, prefill])

  // Grow with the text, but stop before the composer eats the conversation.
  // IME preedit fires onChange; measuring with height:auto there jumps the
  // candidate window and feels like a stuck key.
  const resizeArea = useCallback(() => {
    const capped = resizeComposerArea(areaRef.current, {
      composing: composingRef.current,
      suggestionHeight: suggestionMeasureRef.current?.getBoundingClientRect().height,
    })
    if (capped != null) setDraftOverflows(capped)
  }, [])
  useLayoutEffect(() => {
    resizeArea()
    const measure = suggestionMeasureRef.current
    if (!measure || typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(resizeArea)
    observer.observe(measure)
    return () => observer.disconnect()
  }, [text, visibleSuggestion, resizeArea])

  // Menu click blurs the textarea. Pin the caret after `/goal ` lands so
  // the pick is a completion, not a vanished slash.
  useLayoutEffect(() => {
    const pos = pinCaret.current
    if (pos == null) return
    pinCaret.current = null
    const el = areaRef.current
    if (!el) return
    el.focus()
    el.setSelectionRange(pos, pos)
  }, [text])

  useLayoutEffect(() => {
    if (disabled) return
    // The desktop launch cover keeps the page inert, so focus once it closes.
    return afterBrandLaunch(() => {
      if (focusInline.current) return focusInline.current()
      const el = areaRef.current
      if (!el) return
      el.focus()
      el.setSelectionRange(el.value.length, el.value.length)
    })
  }, [focusSignal, disabled])

  useEffect(() => { setSlashRejected(undefined) }, [draftKey, text, pending.length, pasted.length, quoted.length])
  const changeQuotes = (next: Quote[]) => durable.session ? durable.session.update({ quotes: next }) : onQuotesChange?.(next)
  const changeInline = (next: InlineDraft) => {
    echoRef.current = ""
    if (durable.session) durable.session.update(next)
    else { setText(next.text); changeQuotes(next.quotes) }
  }
  const { inline, setInline, initialCaret, explicit } = useInlineDraft(areaRef, draftKey, changeInline)
  const meterWindow = windowForSelection(models, provider, model)
  const selectedModel = displayedModel(models, provider, model)
  const declaredEfforts = selectedModel?.reasoning_efforts
  const availableEfforts = declaredEfforts === undefined ? reasoningLevels : reasoningLevels.filter(level => declaredEfforts.includes(level))
  const unavailableEffort = declaredEfforts !== undefined && Boolean(reasoning && !availableEfforts.includes(reasoning))
  const draft = quoted.length ? undefined : slashDraft(text)
  const commands = localizedSlashCommands(t.locale, Boolean(onOpenSideChat))
  const slash = parseSlashSubmit(text, commands)
  // WebKit smart punctuation can change the flag and quotes in a verification command.
  const goalCommand = slash?.id === "goal"
  // Hints (the compact %) live in ComposerSlashMenu so a usage pulse cannot
  // re-render this textarea mid-IME. Keyboard handling only needs the ids.
  const slashItems = draft
    ? filterSlashCommands(draft.query, commands, draft.afterText)
    : []
  const slashOpen = slashItems.length > 0 && slash?.id !== "ocr"
  const awaitingArg = slash && commandNeedsArgument(slash.id) && !slash.arg ? slash.id : undefined
  const sendReady = Boolean(slash && !awaitingArg)
  const awaitingArgument = Boolean(awaitingArg)
  // Same predicate as the corner swap. A quote, file, or image with an
  // empty box is still a submit; whitespace and a half-typed /goal are not.
  const submittable = composerDraftSubmittable({
    text,
    attachmentCount: pending.length + uploads.length,
    quoteCount: quoted.length,
    imageCount: pasted.length,
    slashOpen,
    slashReady: sendReady,
    awaitingArgument,
  })
  const sendUnavailable = requiresPlanning || Boolean(disabled) || speechInput.busy || uploading
  const sendDisabled = sendUnavailable || !submittable || Boolean(modelSettingsPending) ||
    (unavailableEffort && !(slash?.id === "ocr" && !slash.arg) && !waitingForAnswer && slash?.id !== "side" && slash?.id !== "compact")
  const restoreStop = Boolean(restoring && canStopWhileRestoring)
  const corner = restoreStop ? { stop: true, send: true } : composerCornerActions({
    running,
    submittable,
    awaitingArgument,
  })

  useEffect(() => {
    setSlashIndex(0)
  }, [draft?.query])

  const openSideQuestion = (question: string) => {
    if (disabled) return
    if (onOpenSideChat?.(question)) {
      echoRef.current = text.trim()
      setText("")
    } else {
      setSlashRejected("side")
    }
  }

  const pickCommand = (cmd: SlashCommand) => {
    if (!draft) return
    if (cmd.id === "side") {
      openSideQuestion("")
      return
    }
    if (cmd.id === "compact") {
      setText(stripSlashToken(text, draft).trimEnd())
      onCompact?.()
      return
    }
    const next = completeSlashCommand(text, draft, cmd.name)
    pinCaret.current = next.length
    setText(next)
  }

  const menuKey = (e: KeyboardEvent<HTMLElement>) => {
    if (slashOpen) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault()
        setSlashIndex(i => nextSlashIndex(i, slashItems.length, e.key === "ArrowDown" ? 1 : -1))
        return
      }
      if (e.key === "Escape") {
        e.preventDefault()
        e.stopPropagation()
        setText(draft ? stripSlashToken(text, draft) : "")
        return
      }
      if (e.key === "Tab") {
        e.preventDefault()
        const cmd = slashItems[Math.min(slashIndex, slashItems.length - 1)]
        if (cmd) pickCommand(cmd)
        return
      }
    }
    if (
      e.key === "Tab" && !e.shiftKey && !e.altKey && !e.metaKey && !e.ctrlKey &&
      !composingRef.current
    ) {
      const insert = predictionToInsert(text, suggestionText)
      if (insert) {
        e.preventDefault()
        setText(insert)
        return
      }
    }
    if (e.key === "Escape" && suggestion) {
      e.preventDefault()
      e.stopPropagation()
      dismissPrediction(prediction?.turnId)
      return
    }
    if (e.key === "Escape" && awaitingArg) {
      e.preventDefault()
      e.stopPropagation()
      setText(clearSlashCommand(text))
      return
    }
  }

  const submit = async (mode: DeliveryMode = "queue") => {
    if (submittingRef.current || requiresPlanning || disabled || speechInput.busy || modelSettingsPending) return
    if (slash?.id === "side") {
      openSideQuestion(slash.arg)
      return
    }
    // A glued argument belongs to the command, even while the picker is open.
    if (slashOpen && !slash?.arg) {
      const cmd = slashItems[Math.min(slashIndex, slashItems.length - 1)]
      if (cmd) pickCommand(cmd)
      return
    }
    if (slash?.id === "ocr") {
      if (uploads.length || !attachments.length || attachments.length > MAX_PASTE_IMAGES || pending.some(file => !isPasteImage(file)) || quoted.length) {
        setSlashRejected("ocr")
        return
      }
    } else if (slash) {
      if (slash.id === "compact") {
        setText("")
        onCompact?.()
        return
      }
      if (!slash.arg) return
      if (uploads.length || pending.length || pasted.length || quoted.length) {
        setSlashRejected("attachments")
        return
      }
    }
    if (unavailableEffort && !(slash?.id === "ocr" && !slash.arg) && !waitingForAnswer && (mode === "queue" || !activeTurnId)) return
    const payload = formatQuotedMessage(quoted, text)
    if (!payload && !uploads.length && pending.length === 0 && pasted.length === 0) return
    if (echoRef.current && payload.trim() === echoRef.current) return
    submittingRef.current = true
    setSubmitting(true)
    const sourceSession = durable.session
    const delivery = composerDelivery(planMode)
    const releaseSource = sourceSession?.retain()
    let session = sourceSession
    let receipt: Awaited<ReturnType<NonNullable<typeof session>["beginSend"]>> | undefined
    let sourceReceipt: typeof receipt
    try {
      const threadId = onResolveThread ? await onResolveThread() : undefined
      if (onResolveThread && !threadId) throw new Error("Could not create the draft's conversation.")
      if (session && threadId && session.key !== `thread:${threadId}`) {
        session = composerDraftSession(`thread:${threadId}`)
      }
      if (session) receipt = await session.beginSend(planMode)
      if (sourceSession && sourceSession !== session) sourceReceipt = await sourceSession.beginSend(planMode)
      let accepted: void | boolean
      if (slash?.id === "image") {
        accepted = await onSend(payload, undefined, planMode ? { threadId, ...delivery.options } : threadId ? { threadId } : undefined)
      } else if (slash?.id === "ocr") {
        // A paperclip normally uploads workspace files. OCR reads only the
        // current draft bytes in selection order, including picked images.
        const selected = session?.getSnapshot().draft.files ?? attachments
        if (selected.some(item => !isPasteImage(item.file))) {
          delivery.refused()
          setSlashRejected("ocr")
          throw new Error("ocr_images_required")
        }
        const images = await toSendImages(selected.map(item => ({ ...item, previewUrl: item.previewUrl || "" })))
        accepted = await onSend(payload, images, { ...delivery.options, threadId, onOCRRefused: delivery.refused })
      } else if (slash?.arg) {
        const action = slash.id === "plan" ? onSetPlan : onSetGoal
        const result = threadId ? action?.(slash.arg, threadId) : action?.(slash.arg)
        accepted = result instanceof Promise ? await result : result
      } else {
        let uploaded: Attachment[] = []
        const { uploadList, imageList } = filesForSend(session, pending, pasted)
        if (uploadList.length > 0) {
          setUploading(true)
          uploaded = (await (threadId ? onUpload(uploadList, threadId) : onUpload(uploadList))) ?? []
          if (uploaded.length !== uploadList.length) throw new Error("The attachments were not completely uploaded. The draft was kept.")
          if (session && receipt) receipt = await session.recordUploads(receipt, uploaded.map(a => a.rel_path))
        }
        const images = imageList.length > 0 ? await toSendImages(imageList) : undefined
        const files = uploads.concat(session
          ? session.getSnapshot().draft.files.flatMap(f => f.uploaded ? [f.uploaded] : [])
          : uploaded.map(a => a.rel_path))
        const result = onSend(payload, images, {
          ...delivery.options,
          deliveryMode: mode, expectedTurnId: mode === "queue" ? undefined : activeTurnId,
          files: files.length > 0 ? files : undefined,
          ...(threadId ? { threadId } : {}),
        })
        accepted = result instanceof Promise ? await result : result
      }
      if (accepted === false) throw new Error("The send was not acknowledged. The draft was kept.")
      setInline(false)
      explicit.current = false
      initialCaret.current = undefined
      echoRef.current = slash?.id === "ocr" ? "" : payload.trim()
      if (session && receipt) await session.completeSend(receipt)
      else { setText(""); changeQuotes([]); removeAttachments() }
      if (sourceSession && sourceReceipt) await sourceSession.completeSend(sourceReceipt)
    } catch {
      await delivery.failed(session, receipt)
      await delivery.failed(sourceSession, sourceReceipt)
    } finally { releaseSource?.(); submittingRef.current = false; setSubmitting(false); setUploading(false) }
  }

  const onFileDrag = (e: DragEvent<HTMLDivElement>) => {
    if (!isFileDrag(e.dataTransfer)) return
    // Without this the browser navigates to the dropped file.
    e.preventDefault()
    e.stopPropagation()
    if (e.dataTransfer) e.dataTransfer.dropEffect = disabled ? "none" : "copy"
  }

  const onFileDrop = (e: DragEvent<HTMLDivElement>) => {
    if (!isFileDrag(e.dataTransfer)) return
    e.preventDefault()
    e.stopPropagation()
    if (disabled) return
    const files = filesFromDataTransfer(e.dataTransfer)
    if (!files.length) return
    addAttachments(files)
  }

  return (
    <div
      data-testid="composer" data-slot="composer"
      className="pointer-events-none absolute inset-x-0 bottom-0 z-10"
    >
      {/* Codex-style: pins + box are one plate on the transcript. A
          hairline would turn it into a docked toolbar. The slab hides
          chip gaps; the fade is only the join above that plate. */}
      <div
        aria-hidden
        data-testid="composer-fade"
        className="composer-fade pointer-events-none absolute inset-x-0 bottom-full"
      />
      <div
        aria-hidden
        data-testid="composer-slab"
        className="composer-slab pointer-events-none absolute inset-0"
      />
      <div
        ref={dockRef}
        data-testid="composer-dock" data-slot="composer-dock"
        aria-disabled={readOnly || creatingThread || undefined}
        className={cn(
          "relative z-10 content-column content-gutter pb-3",
          readOnly ? "pointer-events-none opacity-60" : disabled ? "pointer-events-none" : "pointer-events-auto",
        )}
      >
        <div
          data-testid="composer-pins"
          data-find-ask-host=""
          className="relative z-10 mb-1.5 flex flex-col gap-1 empty:hidden"
        >
          <PlanBanner
            key={`plan-${draftKey}`}
            mode={planMode}
            markdown={planMarkdown}
            running={running}
            onImplement={onImplementPlan}
            onEdit={onSavePlan}
            onLeave={onLeavePlan}
          />
          <GoalBanner
            key={draftKey}
            goal={goal ?? ""}
            complete={goalComplete}
            blocked={goalBlocked}
            blockReason={goalBlockReason}
            verification={goalVerification}
            turnError={goalBlocked ? lastTurnError : undefined}
            capped={goalCapped}
            idle={goalIdle}
            pauseReason={goalPauseReason}
            running={running}
            disabled={restoring}
            waiting={parkedWait}
            startedAt={goalStartedAt}
            onClear={() => onClearGoal?.() ?? false}
            onEdit={onEditGoal}
            onResume={onResumeGoal}
          />
          <ScheduleBanner />
          <PendingAskDock />
        </div>
        <div
          data-testid="composer-drop"
          className="relative"
          onDragEnter={onFileDrag}
          onDragOver={onFileDrag}
          onDrop={onFileDrop}
        >
          <QueueTray
            items={followups ?? []}
            turnId={activeTurnId}
            disabled={disabled || waitingForAnswer || (running && !activeTurnId)}
            onSteer={(item, mode) => onSteerFollowup?.(item, mode)}
            onDelete={(item) => onDeleteFollowup?.(item)}
            onEdit={(item) => onEditFollowup?.(item)}
            onClear={(items) => onClearFollowups?.(items)}
          />
          {compressing ? (
            <p
              data-testid="compressing-banner"
              className="mb-2 text-(length:--chrome-font-size) text-muted-foreground"
            >
              {t("notice.compressing")}
            </p>
          ) : null}
          <div className="relative">
            {draft && slashOpen ? (
              <ComposerSlashMenu
                commands={slashItems}
                activeIndex={Math.min(slashIndex, slashItems.length - 1)}
                usage={usage}
                window={meterWindow}
                contextChars={contextChars ?? 0}
                contextBudget={contextBudget ?? 0}
                onHover={setSlashIndex}
                onSelect={pickCommand}
              />
            ) : null}
          <div
            data-composer-box=""
            data-menu-open={composerMenu ?? undefined}
            className={
              // A palette may swap the hairline for a gradient rim painted
              // under the padding box; the card fill stays on top of it.
              "relative rounded-[var(--composer-radius,1rem)] border border-[var(--composer-border,hsl(var(--border)))] bg-card bg-[image:var(--composer-rim,none)] [background-clip:var(--composer-clip,border-box)] [background-origin:border-box] shadow-sm transition-shadow [--tw-shadow-color:var(--composer-shadow)] focus-within:border-[var(--composer-border,hsl(var(--ring)))] focus-within:shadow-md data-[menu-open]:border-[var(--composer-border,hsl(var(--ring)))] data-[menu-open]:shadow-md"
            }
          >
          {durable.session && durable.snapshot ? <ComposerDraftStatus session={durable.session} snapshot={durable.snapshot} disabled={readOnly || creatingThread || restoring} requiresPlanning={requiresPlanning} onReturnToPlanning={onSetPlan && (() => void onSetPlan(""))} /> : null}
          {fileNotice && <div className="px-4 whitespace-pre-wrap wrap-anywhere">{fileNotice.trim()}</div>}
          {slashRejected ? (
            <p role="alert" className="pointer-events-auto px-4 py-1 text-(length:--chrome-font-size) text-destructive">
              {slashRejected === "ocr" ? ocrLabel(t.locale, "ocr_images_required") : t(slashRejected === "side" ? "sideChat.openUnavailable" : "draft.slashTextOnly")}
            </p>
          ) : null}
          {unavailableEffort ? (
            <p role="status" className="pointer-events-auto px-4 py-1 text-(length:--chrome-font-size) text-destructive">
              {t("composer.thinkingChoose")}
            </p>
          ) : null}
          <CapabilityNotice />
          <ComposerAttachments files={attachments} uploading={uploading} disabled={disabled} onRemove={removeAttachments} />
          {awaitingArg ? (
            <p
              data-testid="composer-command-hint"
              className="px-4 pt-2 text-(length:--chrome-font-size) text-muted-foreground"
            >
              {awaitingArg === "goal"
                ? t("composer.placeholderGoal")
                : t(awaitingArg === "image" ? "composer.placeholderImage" : "composer.placeholderPlan")}
            </p>
          ) : null}
          {visibleSuggestion && (
            <div
              ref={suggestionMeasureRef}
              aria-hidden="true"
              className={cn(composerTextLayout, "invisible pointer-events-none absolute inset-x-0 bottom-0 whitespace-pre-wrap wrap-break-word")}
            >
              {visibleSuggestion}
            </div>
          )}
          {inline || quoted.length ? <InlineEditor key={draftKey} value={{ text, quotes: quoted }}
            captureSpeech={speechInput.captureInline} focusRef={focusInline} initialCaret={initialCaret.current} disabled={disabled}
            className={cn(composerTextLayout, "min-h-[44px] max-h-[200px] overflow-y-auto")}
            change={next => {
              setInline(true)
              changeInline(next)
            }}
            attach={data => {
              const files = filesFromClipboard(data)
              if (files.length) addAttachments(files)
              return files.length > 0
            }}
            menuKey={menuKey}
            send={steer => void submit(steer && activeTurnId && !waitingForAnswer ? "steer" : "queue")}
          /> : <Textarea
            onPointerUp={() => { explicit.current = true }}
            onKeyUp={event => { if (/^(Arrow|Home|End)/.test(event.key)) explicit.current = true }}
            ref={areaRef}
            value={text}
            rows={1}
            disabled={disabled}
            spellCheck={goalCommand ? false : undefined}
            aria-busy={creatingThread || undefined}
            data-testid="composer-input" data-slot="composer-input"
            data-prediction={suggestion ? "true" : undefined}
            title={suggestion ? t("composer.predictionHint") : undefined}
            data-slash-open={slashOpen ? "true" : undefined}
            data-goal-draft={awaitingArg === "goal" ? "true" : undefined}
            data-plan-draft={awaitingArg === "plan" ? "true" : undefined}
            aria-expanded={slashOpen}
            aria-controls={slashOpen ? "slash-menu" : undefined}
            placeholder={
              stopping
                ? t("composer.stopping")
                : readOnly
                  ? t("sidebar.clientReadOnly")
                  : awaitingAnswer
                    ? t("composer.placeholderAsk")
                    : running
                      ? t("composer.placeholderRunning")
                      : suggestionText || t("composer.placeholder")
            }
            className={cn(
              composerTextLayout,
              "max-h-[200px] min-h-[44px] overflow-y-auto rounded-none border-0 bg-transparent shadow-none focus-visible:ring-0",
              // Creating the thread takes one round trip; dimming the draft for
              // it reads as a flash. Every other disabled state stays visible.
              creatingThread && "disabled:opacity-100 disabled:cursor-progress",
              draftOverflows ? "thin-scrollbar" : "composer-scroll-fit",
            )}
            onChange={(e) => {
              const next = normalizeSlashPrefix(e.target.value)
              const pasted = pastedOverEcho.current
              pastedOverEcho.current = false
              if (!pasted && echoRef.current && next.trim() === echoRef.current) {
                setText("")
                return
              }
              echoRef.current = ""
              setText(next)
            }}
            onPaste={(e) => {
              const files = filesFromClipboard(e.clipboardData)
              if (files.length > 0) {
                e.preventDefault()
                addAttachments(files)
                return
              }
              const incoming = plainTextFromClipboard(e.clipboardData)
              if (!incoming) return
              pastedOverEcho.current = true
              const el = e.currentTarget
              const before = el.value
              const start = el.selectionStart ?? before.length
              const end = el.selectionEnd ?? before.length
              if (pasteRecover.current != null) window.clearTimeout(pasteRecover.current)
              pasteRecover.current = window.setTimeout(() => {
                pasteRecover.current = null
                // onChange already accepted a paste the browser inserted.
                // Recovering after that writes the same text a second time.
                if (!pastedOverEcho.current) return
                pastedOverEcho.current = false
                const recovered = recoverDroppedPaste(before, start, end, el.value, incoming)
                if (!recovered) return
                echoRef.current = ""
                const next = normalizeSlashPrefix(recovered.text)
                pinCaret.current = next.length === recovered.text.length ? recovered.caret : next.length
                setText(next)
              }, 0)
            }}
            onCompositionStart={() => {
              cancelImeSettle.current?.()
              composingRef.current = true
            }}
            onCompositionEnd={() => {
              cancelImeSettle.current?.()
              cancelImeSettle.current = afterImeSettles(() => {
                composingRef.current = false
                cancelImeSettle.current = null
                resizeArea()
              })
            }}
            onKeyDown={(e) => {
              // Keys the IME is using are not composer commands: an Esc that
              // cancels candidates must not clear the draft.
              if (imeOwnsKey(e.nativeEvent, composingRef.current)) return
              menuKey(e)
              if (e.defaultPrevented) return
              // Enter sends; Shift+Enter is a newline. An IME confirm —
              // keep leftover Latin as typed — is not a send, and must
              // not be preventDefault'd or the IME cannot commit.
              if (!enterSendsMessage(e.nativeEvent, composingRef.current)) return
              e.preventDefault()
              void submit((e.metaKey || e.ctrlKey) && activeTurnId && !waitingForAnswer ? "steer" : "queue")
            }}
          />}

          <div className="composer-toolbar flex flex-wrap items-center gap-1 px-2 pb-2">
            <input
              ref={fileRef}
              type="file"
              multiple
              className="hidden"
              data-testid="file-input"
              onChange={(e) => {
                const files = Array.from(e.target.files ?? [])
                if (!disabled && files.length > 0) addAttachments(files, true)
                e.target.value = ""
              }}
            />
            <ComposerAddMenu
              disabled={readOnly || creatingThread}
              attachDisabled={disabled}
              onAttach={() => fileRef.current?.click()}
              open={composerMenu === "tools"}
              onOpenChange={(next) => showComposerMenu("tools", next)}
            />

            {availableEfforts.length > 0 || unavailableEffort ? (
              <ThinkingPicker levels={availableEfforts} value={reasoning ?? ""} onChange={onReasoningChange}
                unverified={declaredEfforts === undefined} unavailable={unavailableEffort} disabled={modelSettingsPending || disabled}
                open={composerMenu === "thinking"} onOpenChange={(next) => {
                  showComposerMenu("thinking", next)
                  if (next && selectedModel?.source === "account") void refreshCapabilities().catch(() => undefined)
                }} />
            ) : null}

            <Tooltip>
              <TooltipTrigger asChild>
                <Badge
                  variant="outline"
                  className={cn(
                    chromeTypeClass,
                    "h-7 shrink-0 gap-1.5 border-transparent px-2 text-[length:var(--chrome-font-size)] font-medium text-content-foreground",
                  )}
                >
                  <ShieldCheck className="size-3.5" />
                  {t("composer.fullAccess")}
                </Badge>
              </TooltipTrigger>
              <TooltipContent>
                {t("composer.fullAccessHint")}
              </TooltipContent>
            </Tooltip>

            <div className="wb-composer-actions flex flex-[1_1_min-content] items-center justify-end gap-1">
              {hideModels ? null : (
                <ModelPicker
                  open={composerMenu === "model"}
                  onOpenChange={(next) => showComposerMenu("model", next)}
                  models={models}
                  providerId={provider}
                  model={model}
                  onChange={onModelChange}
                  disabled={modelSettingsPending || disabled}
                  onRefresh={onRefreshModels}
                  onEdit={onEditProviders}
                />
              )}
              <ComposerContextMeter
                usage={usage}
                window={meterWindow}
                scale={contextBudget ?? 0}
              />
              {corner.stop ? (
                <Button
                  size="icon"
                  variant="secondary"
                  className={cn("size-8 shrink-0 rounded-full", restoreStop && "pointer-events-auto")}
                  disabled={stopping}
                  onClick={onStop}
                  aria-label={t(stopping ? "composer.stopping" : "composer.stop")}
                  title={t(stopping ? "composer.stopping" : "composer.stop")}
                >
                  {stopping ? (
                    <LoaderCircle className="size-3.5 motion-safe:animate-spin" />
                  ) : <Square className="size-3.5 fill-current" />}
                </Button>
              ) : null}
              <VoiceInputControl control={speechInput} />
              {running && activeTurnId && !waitingForAnswer && corner.send && !slash ? (
                <DeliveryMenu disabled={sendUnavailable || !submittable || Boolean(modelSettingsPending)} onSelect={(mode) => void submit(mode)} />
              ) : null}
              {corner.send ? (
                <ComposerSendButton
                  disabled={sendDisabled}
                  emptyDraft={!sendUnavailable && !text.trim() && !submittable}
                  onSend={() => void submit()}
                />
              ) : null}
            </div>
          </div>
        </div>
        </div>
        </div>
      </div>
    </div>
  )
}
