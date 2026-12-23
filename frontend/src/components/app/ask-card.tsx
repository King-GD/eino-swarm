import { Check } from "lucide-react"
import { useId, useState } from "react"
import { useShallow } from "zustand/react/shallow"

import { StaticMarkdown } from "@/lib/static-markdown"
import { AskMark } from "@/components/app/ask-mark"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { ASK_OTHER_ID, completeAskAnswers, type AskCard, type AskQuestion } from "@/lib/transcript-ask"
import { cn } from "@/lib/utils"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

/** Keep the pending form next to the editor while the transcript scrolls. */
export function PendingAskDock() {
  const threadId = useApp(s => s.activeId)
  const cards = useApp(useShallow(s => {
    if (!s.activeId || !s.status.awaiting_answer) return []
    return (s.transcript.agents.manager?.blocks ?? []).flatMap(block =>
      block.question?.pending && (!s.status.turn_id || block.turnId === s.status.turn_id)
        ? [block] : [])
  }))
  if (!cards.length) return null
  return (
    <div data-testid="pending-asks" data-find-ask-dock="" className="pointer-events-auto max-h-[45dvh] overflow-y-auto overscroll-contain">
      {cards.map(block => (
        <AskCardView key={`${threadId}:${block.turnId}:${block.id}:${block.question!.waitSeq ?? 0}`}
          card={block.question!} turnId={block.turnId} />
      ))}
    </div>
  )
}

type AskCardProps = { card: AskCard; turnId?: string }

export function AskCardView(props: AskCardProps) {
  return props.card.pending ? <AskForm {...props} /> : <AnsweredQuestions card={props.card} />
}

function AskForm({ card, turnId }: AskCardProps) {
  const t = useT()
  const answerAsk = useApp((s) => s.answerAsk)
  const [picks, setPicks] = useState<Record<string, string>>({})
  const [other, setOther] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)

  const send = async (answers: Record<string, string>) => {
    if (!card.pending || busy) return
    setBusy(true)
    try {
      const body: Record<string, { answers: string[] }> = {}
      for (const [id, text] of Object.entries(answers)) {
        body[id] = { answers: [text] }
      }
      await answerAsk(card.callId, body, turnId)
    } finally {
      setBusy(false)
    }
  }

  const resolve = (nextPicks = picks, nextOther = other) => {
    const out: Record<string, string> = {}
    for (const q of card.questions) {
      const optId = nextPicks[q.id]
      if (!optId) return null
      if (optId === ASK_OTHER_ID) {
        const text = (nextOther[q.id] ?? "").trim()
        if (!text) return null
        out[q.id] = text
        continue
      }
      const label = q.options.find((o) => o.id === optId)?.label
      if (!label) return null
      out[q.id] = label
    }
    return out
  }

  const pick = (questionId: string, optionId: string) => {
    const next = { ...picks, [questionId]: optionId }
    setPicks(next)
    if (optionId !== ASK_OTHER_ID) {
      setOther((prev) => ({ ...prev, [questionId]: "" }))
    }
  }

  const submit = () => {
    const all = resolve()
    if (all) void send(all)
  }

  const ready = resolve() !== null

  return (
    <div
      data-testid="ask-card"
      className="relative my-3 w-full rounded-2xl border border-[var(--ask-card-border,hsl(var(--ask)))] bg-card p-4 shadow-md"
    >
      <div className="flex items-center gap-2">
        <AskMark className="size-3.5" pulse={false} />
        <p className="text-(length:--chrome-font-size) font-medium text-ask">{t("ask.needsYou")}</p>
      </div>
      <p className="mt-1 text-xs text-muted-foreground">{t("ask.hint")}</p>
      <form
        className="mt-3 flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        {card.questions.map((q) => (
          <AskQuestionBlock
            key={q.id}
            question={q}
            pickId={picks[q.id]}
            otherText={other[q.id] ?? ""}
            busy={busy}
            onPick={(optionId) => pick(q.id, optionId)}
            onOther={(text) =>
              setOther((prev) => ({ ...prev, [q.id]: text }))
            }
          />
        ))}
        <div className="flex justify-end">
          <Button
            type="submit"
            disabled={busy || !ready}
            data-testid="ask-submit"
          >
            {t("ask.submit")}
          </Button>
        </div>
      </form>
    </div>
  )
}

function AnsweredQuestions({ card }: { card: AskCard }) {
  const t = useT()
  const answered = completeAskAnswers(card.questions, card.answers)
  return (
    <div data-testid="ask-card" className="my-2 w-full rounded-xl border bg-card px-4 py-3 text-(length:--chrome-font-size)">
      <p className="mb-1 text-xs text-muted-foreground">{t(answered ? "ask.answered" : "ask.unanswered")}</p>
      <dl className="divide-y wrap-anywhere">
        {card.questions.map((q) => {
          const answer = card.answers?.[q.id]
          const choice = q.options.find((o) => o.id !== ASK_OTHER_ID && o.label === answer)
          return (
            <div key={q.id} className="py-2 first:pt-0 last:pb-0">
              <dt>
                {q.header && <p className="text-xs text-muted-foreground"><StaticMarkdown text={q.header} inline /></p>}
                <div className="md"><StaticMarkdown text={q.prompt} /></div>
              </dt>
              {answered && (
                <dd className="mt-1 flex items-start gap-2 font-medium">
                  <Check aria-hidden className="mt-0.5 size-4 shrink-0 text-primary" />
                  <span className="min-w-0 whitespace-pre-wrap">
                    {choice ? <StaticMarkdown text={choice.label} inline /> : answer}
                  </span>
                </dd>
              )}
            </div>
          )
        })}
      </dl>
    </div>
  )
}

function AskQuestionBlock({
  question,
  pickId,
  otherText,
  busy,
  onPick,
  onOther,
}: {
  question: AskQuestion
  pickId?: string
  otherText: string
  busy: boolean
  onPick: (optionId: string) => void
  onOther: (text: string) => void
}) {
  const t = useT()
  const promptId = useId()
  const otherOn = pickId === ASK_OTHER_ID

  return (
    <div className="rounded-xl border bg-background px-2 py-3">
      {question.header ? (
        <p data-find-ask-text="" className="mb-1 px-2 text-xs text-muted-foreground"><StaticMarkdown text={question.header} inline /></p>
      ) : null}
      <div id={promptId} data-find-ask-text="" className="md wrap-anywhere px-2 text-(length:--chrome-font-size) font-medium leading-snug">
        <StaticMarkdown text={question.prompt} />
      </div>
      <div
        role="radiogroup"
        aria-labelledby={promptId}
        className="mt-2 flex flex-col"
        onKeyDown={(e) => {
          if (e.target instanceof HTMLTextAreaElement) return
          const n = Number(e.key)
          if (!Number.isInteger(n) || n < 1 || n > question.options.length) return
          e.preventDefault()
          onPick(question.options[n - 1].id)
        }}
      >
        {question.options.map((o, i) => {
          const selected = pickId === o.id
          const label = o.id === ASK_OTHER_ID ? t("ask.other") : o.label +
            (o.id === question.recommended_option_id ? t("ask.recommendedSuffix") : "")
          const labelId = `${promptId}-label-${i}`
          const descriptionId = o.description ? `${promptId}-option-${i}` : undefined
          return (
            <button
              key={o.id}
              type="button"
              role="radio"
              aria-checked={selected}
              disabled={busy}
              data-testid={`ask-option-${o.id}`}
              aria-labelledby={labelId}
              aria-describedby={descriptionId}
              className={cn(
                "flex items-center gap-3 rounded-lg px-2 py-2.5 text-left text-(length:--chrome-font-size) transition-colors",
                "hover:bg-muted hover:text-accent-foreground",
                "focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
                selected && "bg-muted text-accent-foreground",
              )}
              onClick={() => onPick(o.id)}
            >
              <span className="w-5 shrink-0 text-(length:--chrome-font-size) tabular-nums text-muted-foreground">
                {i + 1}.
              </span>
              <span className="min-w-0 flex-1">
                <span id={labelId} className="block wrap-anywhere leading-snug"><StaticMarkdown text={label} inline /></span>
                {o.description ? (
                  <span id={descriptionId} className="mt-0.5 block wrap-anywhere text-xs text-muted-foreground">
                    <StaticMarkdown text={o.description} inline />
                  </span>
                ) : null}
              </span>
              <span
                aria-hidden
                className={cn(
                  "flex size-4 shrink-0 items-center justify-center rounded-full border",
                  selected
                    ? "border-primary"
                    : "border-muted-foreground/40",
                )}
              >
                {selected ? (
                  <span className="size-2 rounded-full bg-primary" />
                ) : null}
              </span>
            </button>
          )
        })}
      </div>
      {otherOn ? (
        <Textarea
          id={`ask-other-${question.id}`}
          data-testid={`ask-other-${question.id}`}
          data-ask-other="true"
          aria-label={t("ask.other")}
          rows={2}
          className="mt-2 min-h-12"
          placeholder={t("ask.otherPlaceholder")}
          value={otherText}
          disabled={busy}
          onChange={(e) => onOther(e.target.value)}
        />
      ) : null}
    </div>
  )
}
