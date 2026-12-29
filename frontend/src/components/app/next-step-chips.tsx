import { useEffect, useRef, useState } from "react"
import { ArrowUpRight } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { officialModelLock } from "@/lib/account-models"
import { composerDraftKey } from "@/lib/composer-draft"
import { composerDelivery } from "@/lib/composer-delivery"
import { nextStepView, predictionsEnabled, useDismissedPredictionTurn } from "@/lib/composer-prediction"
import { emptyPredictionDraft } from "@/lib/composer-prediction-policy"
import { displayedModel } from "@/lib/models"
import { commandNeedsArgument, localizedSlashCommands, parseSlashSubmit } from "@/lib/slash"
import { useComposerDraft } from "@/lib/use-composer-draft"
import { useComposerSpeechBusy } from "@/lib/use-composer-speech"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"
import { stopIsPending } from "@/store/app-turn-controls"

/** The engine settles every request inside its own deadline. A placeholder
 *  that outlives that means the engine went away mid-call, so stop promising a
 *  suggestion rather than spinning forever. */
const SETTLE_DEADLINE_MS = 40_000

/** Next-step suggestions for one finished turn.
 *
 *  They read the store directly, the way WaitProgress and SpawnRow already do.
 *  Threading a send callback through Transcript / BlockView / Answer would add
 *  a prop to three signatures and break their memo chain for a row that is
 *  already subscribed to this state.
 *
 *  The row belongs to the turn that produced it: a newer turn clears
 *  `transcript.prediction`, so an older answer's chips disappear instead of
 *  staying clickable against the wrong context. */
export function NextStepChips({ turnId }: { turnId: string }) {
  const t = useT()
  const activeId = useApp((s) => s.activeId)
  const meta = useApp((s) => s.meta)
  const prediction = useApp((s) => s.transcript.prediction)
  const predictingTurn = useApp((s) => s.transcript.predictingTurn)
  const enabled = predictionsEnabled(meta?.swarm?.composer_predictions)
  const busy = useApp(
    (s) => s.status.running || s.transcript.running || Boolean(s.status.awaiting_answer),
  )
  const restoring = meta?.startup === "restoring"
  const creatingThread = useApp((s) => s.creatingThread)
  const modelSettingsPending = useApp((s) => s.modelSettingsPending)
  const stopping = useApp(stopIsPending)
  const thread = useApp((s) => s.threads?.find((row) => row.id === s.activeId))
  const models = useApp((s) => s.models ?? [])
  const send = useApp((s) => s.send)
  const setGoal = useApp((s) => s.setGoal)
  const setPlan = useApp((s) => s.setPlan)
  const compactThread = useApp((s) => s.compactThread)
  const dismissedTurn = useDismissedPredictionTurn()
  const draftKey = activeId ? composerDraftKey(activeId) : undefined
  const durable = useComposerDraft(draftKey)
  const speechBusy = useComposerSpeechBusy(draftKey)

  const [expired, setExpired] = useState<string>()
  const [sending, setSending] = useState<string>()
  const [submittedTurn, setSubmittedTurn] = useState<string>()
  const [uncertainTurn, setUncertainTurn] = useState<string>()
  const submittingRef = useRef(false)

  useEffect(() => {
    submittingRef.current = false
    setSending(undefined)
    setSubmittedTurn(undefined)
    setUncertainTurn(undefined)
  }, [turnId])

  useEffect(() => {
    if (predictingTurn !== turnId) {
      setExpired((cur) => (cur === turnId ? undefined : cur))
      return
    }
    const id = window.setTimeout(() => setExpired(turnId), SETTLE_DEADLINE_MS)
    return () => window.clearTimeout(id)
  }, [predictingTurn, turnId])

  const lockedModel = officialModelLock(meta?.account_models, meta?.model_policy)
  const provider = (lockedModel ? undefined : thread?.provider_id) || meta?.default_provider
  const model = lockedModel ? undefined : thread?.model
  const reasoning = thread?.reasoning_effort ?? ""
  const reasoningLevels = meta?.reasoning_levels ?? []
  const declaredEfforts = displayedModel(models, provider, model)?.reasoning_efforts
  const availableEfforts = declaredEfforts === undefined
    ? reasoningLevels
    : reasoningLevels.filter((level) => declaredEfforts.includes(level))
  const unavailableEffort = declaredEfforts !== undefined && Boolean(reasoning && !availableEfforts.includes(reasoning))

  const draft = durable.snapshot?.draft
  const draftBlocked = Boolean(
    durable.snapshot &&
    (!durable.snapshot.loaded || durable.snapshot.busy || durable.snapshot.conflict || durable.snapshot.draft.state !== "editing"),
  )
  const hasExistingDraft = Boolean(
    draft && (draft.planning_only || draft.uploads?.length || !emptyPredictionDraft(draft.text, draft.quotes.length, draft.files.length)),
  )

  const deliver = async (item: string) => {
    if (submittingRef.current || restoring || creatingThread || stopping || modelSettingsPending || speechBusy) return
    const targetThreadId = activeId
    const commands = localizedSlashCommands(t.locale, true)
    const slash = parseSlashSubmit(item, commands)
    if (slash?.id === "compact") {
      submittingRef.current = true
      setSending(item)
      try {
        await compactThread()
        if (!useApp.getState().error && useApp.getState().activeId === targetThreadId) {
          setSubmittedTurn(turnId)
        }
      } catch {
        // Error state is reported by compactThread; release the button.
      } finally {
        submittingRef.current = false
        setSending(undefined)
      }
      return
    }
    if (slash && (slash.id === "side" || (commandNeedsArgument(slash.id) && !slash.arg))) {
      // Commands that need side-chat UI or an argument seed an empty composer
      // draft rather than silently dropping the click or queuing raw text.
      if (durable.session && !draftBlocked && !hasExistingDraft) {
        durable.session.update({ text: commandNeedsArgument(slash.id) && !slash.arg ? `${item} ` : item })
      }
      return
    }
    if (unavailableEffort || draftBlocked || hasExistingDraft || uncertainTurn === turnId) return

    submittingRef.current = true
    setSending(item)
    // The draft marker may still be saving when another client leaves planning.
    const planning = thread?.plan_mode
    const delivery = composerDelivery(planning)
    const session = durable.session
    const release = session?.retain()
    let receipt: Awaited<ReturnType<NonNullable<typeof session>["beginSendText"]>> | undefined
    try {
      if (session) {
        receipt = await session.beginSendText(item, planning)
      }
      const targetOpts = targetThreadId ? { threadId: targetThreadId, ...delivery.options } : undefined
      let accepted: boolean
      if (planning && (slash?.id === "goal" || slash?.id === "plan")) {
        accepted = await send(`/${slash.id} ${slash.arg}`, undefined, { ...targetOpts, command: slash.id })
      } else if (slash?.id === "goal") accepted = await setGoal(slash.arg, targetThreadId)
      else if (slash?.id === "plan") accepted = await setPlan(slash.arg, targetThreadId)
      else if (slash?.id === "image") accepted = await send(item, undefined, targetOpts)
      else accepted = await send(item, undefined, { deliveryMode: "queue", skipAnswer: true, ...targetOpts })
      if (!accepted) throw new Error("The send was not acknowledged. The draft was kept.")
      if (session && receipt) await session.completeSend(receipt)
      if (useApp.getState().activeId === targetThreadId) setSubmittedTurn(turnId)
    } catch {
      if (session && receipt) await delivery.failed(session, receipt)
      else if (!session) setUncertainTurn(turnId)
    } finally {
      release?.()
      submittingRef.current = false
      setSending(undefined)
    }
  }

  // A running turn already owns the composer. Offering the previous answer's
  // suggestions now would invite a message that lands in the wrong place.
  if (busy || restoring || dismissedTurn === turnId || submittedTurn === turnId) return null
  const view = nextStepView({ prediction, predictingTurn }, turnId, enabled)
  if (view.kind === "none") return null
  if (view.kind === "loading") {
    if (expired === turnId) return null
    return (
      <div
        data-testid="next-step-chips-loading"
        role="status"
        className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5"
      >
        <span className="sr-only">{t("composer.suggestionsLoading")}</span>
        <Skeleton className="h-6 w-24 rounded-full" />
        <Skeleton className="h-6 w-32 rounded-full" />
        <Skeleton className="h-6 w-20 rounded-full" />
      </div>
    )
  }
  const chipsDisabled = Boolean(
    sending || creatingThread || stopping || modelSettingsPending || speechBusy || unavailableEffort || draftBlocked || hasExistingDraft || uncertainTurn === turnId,
  )
  return (
    <div
      data-testid="next-step-chips"
      role="group"
      aria-label={t("composer.suggestionsLabel")}
      className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5 motion-safe:animate-pop-in"
    >
      {view.items.map((item) => (
        <Button
          key={item}
          type="button"
          variant="ghost"
          size="sm"
          title={item}
          disabled={chipsDisabled}
          onClick={() => void deliver(item)}
          className={cn(
            "group/chip h-auto max-w-full min-w-0 justify-start gap-1 rounded-full border border-transparent bg-muted/60 px-2.5 py-1 text-left font-normal text-(length:--chrome-font-size) text-muted-foreground",
            "hover:border-border hover:bg-accent hover:text-accent-foreground [&_svg]:size-3",
          )}
        >
          <span className="truncate">{item}</span>
          <ArrowUpRight
            aria-hidden
            className="shrink-0 opacity-0 transition-opacity group-hover/chip:opacity-60"
          />
        </Button>
      ))}
    </div>
  )
}
