import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { composerDraftSession, type ComposerDraftRecord } from "@/lib/composer-draft"
import { dismissPrediction } from "@/lib/composer-prediction"
import { emptyTranscript } from "@/lib/transcript"
import { useApp } from "@/store/app"

import { NextStepChips } from "./next-step-chips"

const items = [
  "Check the remaining assumptions",
  "Export the asset inventory",
  "Re-run the two failed panels",
]

const realSend = useApp.getState().send

function seed(patch: Record<string, unknown> = {}) {
  useApp.setState({
    activeId: undefined,
    meta: undefined,
    threads: [],
    models: [],
    creatingThread: false,
    modelSettingsPending: false,
    error: undefined,
    transcript: emptyTranscript(),
    status: { running: false } as never,
    send: vi.fn(async () => true) as never,
    setGoal: vi.fn(async () => true) as never,
    setPlan: vi.fn(async () => true) as never,
    compactThread: vi.fn(async () => {}) as never,
    ...patch,
  } as never)
}

function mockDraftStorage(initial?: Partial<ComposerDraftRecord>) {
  const records = new Map<string, ComposerDraftRecord>()
  if (initial?.key) {
    records.set(initial.key, {
      key: initial.key, revision: 0, text: "", quotes: [], files: [], state: "editing", ...initial,
    })
  }
  vi.spyOn(api, "composerDraft").mockImplementation(async (key) => structuredClone(records.get(key) ?? {
    key, revision: 0, text: "", quotes: [], files: [], state: "editing",
  }))
  vi.spyOn(api, "saveComposerDraft").mockImplementation(async (draft) => {
    const saved = { ...structuredClone(draft), revision: draft.revision + 1 }
    records.set(draft.key, saved)
    return structuredClone(saved)
  })
  vi.spyOn(api, "deleteComposerDraft").mockImplementation(async (key, revision) => {
    const draft: ComposerDraftRecord = { key, revision: revision + 1, text: "", quotes: [], files: [], state: "editing" }
    records.set(key, draft)
    return structuredClone(draft)
  })
  return { records }
}

afterEach(() => {
  vi.restoreAllMocks()
  dismissPrediction(undefined)
  useApp.setState({
    activeId: undefined,
    transcript: emptyTranscript(),
    meta: undefined,
    threads: [],
    models: [],
    creatingThread: false,
    modelSettingsPending: false,
    error: undefined,
    send: realSend,
    status: {} as never,
  })
})

describe("NextStepChips", () => {
  it.each([
    ["message", items[0]],
    ["goal", "/goal process updates"],
    ["plan", "/plan check dependencies"],
    ["image", "/image a small icon"],
  ])("carries the original planning restriction for %s suggestions across draft storage", async (kind, item) => {
    const activeId = "th_suggestion_" + kind
    const key = `thread:${activeId}`
    const { records } = mockDraftStorage()
    const setGoal = vi.fn()
    const setPlan = vi.fn()
    let saved: ComposerDraftRecord | undefined
    const send = vi.fn(async (_text: string, _images: unknown, options?: { onPlanningRefused?: () => void }) => {
      saved = records.get(key)
      options?.onPlanningRefused?.()
      return false
    })
    seed({ activeId, threads: [{ id: activeId, plan_mode: true }], send, setGoal, setPlan,
      transcript: { ...emptyTranscript(), prediction: { items: [item], text: item, turnId: "tn_scope" } },
    })
    render(<NextStepChips turnId="tn_scope" />)
    await waitFor(() => expect(screen.getByText(item).closest("button")).not.toBeDisabled())
    fireEvent.click(screen.getByText(item))
    await waitFor(() => expect(send).toHaveBeenCalledWith(item, undefined, expect.objectContaining({
      threadId: activeId, planningOnly: true,
      ...(kind === "goal" || kind === "plan" ? { command: kind } : {}),
    })))
    expect(saved).toMatchObject({ text: item, state: "sending", planning_only: true })
    await waitFor(() => expect(records.get(key)).toMatchObject({ text: item, state: "editing", planning_only: true }))
    expect(setGoal).not.toHaveBeenCalled()
    expect(setPlan).not.toHaveBeenCalled()
    expect(send).toHaveBeenCalledOnce()
  })

  it("does not replace an emptied planning draft with a suggestion", async () => {
    const activeId = "th_empty_protected"
    const key = `thread:${activeId}`
    const { records } = mockDraftStorage({ key, planning_only: true })
    const send = vi.fn(async () => true)
    seed({ activeId, transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } }, send })
    render(<NextStepChips turnId="tn_1" />)
    const draft = composerDraftSession(key)
    await waitFor(() => expect(draft.getSnapshot().loaded).toBe(true))
    const chip = screen.getByText(items[0]).closest("button")
    expect(chip).toBeDisabled()
    fireEvent.click(chip!)
    await expect(draft.beginSendText(items[0])).rejects.toThrow()
    expect(records.get(key)).toMatchObject({ text: "", revision: 0, planning_only: true })
    expect(send).not.toHaveBeenCalled()
  })

  it("renders shared Button primitives and sends the clicked suggestion via queued delivery", async () => {
    const send = vi.fn(async () => true)
    seed({ transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } }, send })
    render(<NextStepChips turnId="tn_1" />)
    const buttons = screen.getAllByRole("button")
    expect(buttons).toHaveLength(3)
    expect(buttons[0]).toHaveAttribute("data-button-variant", "ghost")
    fireEvent.click(screen.getByText(items[1]))
    await waitFor(() => expect(send).toHaveBeenCalledWith(items[1], undefined, { deliveryMode: "queue", skipAnswer: true }))
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("dispatches command-shaped suggestions like the composer does", async () => {
    const send = vi.fn(async () => true)
    const setGoal = vi.fn(async () => true)
    const setPlan = vi.fn(async () => true)
    const compactThread = vi.fn(async () => {})
    const commands = ["/goal keep the inventory current", "/plan split the export", "/image a status diagram"]
    seed({
      transcript: { ...emptyTranscript(), prediction: { items: commands, text: commands[0], turnId: "tn_1" } },
      send, setGoal, setPlan, compactThread,
    })
    const { rerender } = render(<NextStepChips turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[0]))
    await waitFor(() => expect(setGoal).toHaveBeenCalledWith("keep the inventory current", undefined))
    expect(send).not.toHaveBeenCalled()

    rerender(<NextStepChips key="plan" turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[1]))
    await waitFor(() => expect(setPlan).toHaveBeenCalledWith("split the export", undefined))

    rerender(<NextStepChips key="image" turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[2]))
    await waitFor(() => expect(send).toHaveBeenCalledWith(commands[2], undefined, undefined))

    useApp.setState({
      transcript: { ...emptyTranscript(), prediction: { items: ["/compact"], text: "/compact", turnId: "tn_2" } },
    })
    rerender(<NextStepChips key="compact" turnId="tn_2" />)
    fireEvent.click(screen.getByText("/compact"))
    await waitFor(() => expect(compactThread).toHaveBeenCalledTimes(1))
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("persists uncertain send state when delivery acknowledgement is lost and blocks duplicate clicks", async () => {
    const threadId = "th_uncertain_chip"
    const key = `thread:${threadId}`
    const { records } = mockDraftStorage()
    const send = vi.fn(async () => false)
    seed({
      activeId: threadId,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send,
    })
    render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(screen.getByText(items[0]).closest("button")).not.toBeDisabled())

    fireEvent.click(screen.getByText(items[0]))
    await waitFor(() => expect(records.get(key)?.state).toBe("uncertain"))
    expect(records.get(key)?.text).toBe(items[0])

    // Chips stay disabled while the uncertain draft is unresolved, preventing duplicates.
    const button = screen.getByText(items[0]).closest("button")!
    expect(button).toBeDisabled()
    fireEvent.click(button)
    expect(send).toHaveBeenCalledTimes(1)
  })

  it("clears the durable draft after an acknowledged chip send", async () => {
    const threadId = "th_acked_chip"
    const key = `thread:${threadId}`
    const { records } = mockDraftStorage()
    const send = vi.fn(async () => true)
    seed({
      activeId: threadId,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send,
    })
    render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(screen.getByText(items[1]).closest("button")).not.toBeDisabled())

    fireEvent.click(screen.getByText(items[1]))
    await waitFor(() => expect(send).toHaveBeenCalledWith(items[1], undefined, { deliveryMode: "queue", skipAnswer: true, threadId }))
    await waitFor(() => expect(records.get(key)?.text).toBe(""))
    expect(records.get(key)?.state).toBe("editing")
  })

  it("locks the shared draft synchronously before save resolves and binds delivery to the clicked thread", async () => {
    const threadA = "th_nav_a"
    const threadB = "th_nav_b"
    const keyA = `thread:${threadA}`
    const records = new Map<string, ComposerDraftRecord>()
    let releaseSave!: (saved: ComposerDraftRecord) => void
    vi.spyOn(api, "composerDraft").mockImplementation(async (key) => structuredClone(records.get(key) ?? {
      key, revision: 0, text: "", quotes: [], files: [], state: "editing",
    }))
    const saveSpy = vi.spyOn(api, "saveComposerDraft").mockImplementation((draft) => new Promise<ComposerDraftRecord>((resolve) => {
      releaseSave = (saved) => { records.set(draft.key, saved); resolve(structuredClone(saved)) }
    }))
    vi.spyOn(api, "deleteComposerDraft").mockImplementation(async (key, revision) => {
      const draft: ComposerDraftRecord = { key, revision: revision + 1, text: "", quotes: [], files: [], state: "editing" }
      records.set(key, draft)
      return structuredClone(draft)
    })

    const send = vi.fn(async () => true)
    seed({
      activeId: threadA,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send,
    })
    render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(screen.getByText(items[0]).closest("button")).not.toBeDisabled())

    fireEvent.click(screen.getByText(items[0]))
    // The shared draft enters "sending" synchronously before the save resolves,
    // locking the main composer against concurrent edits.
    expect(composerDraftSession(keyA).getSnapshot().draft.state).toBe("sending")
    expect(composerDraftSession(keyA).getSnapshot().draft.text).toBe(items[0])

    // Switching to another conversation while the draft save is in flight must
    // still deliver the click to thread A, never thread B.
    await waitFor(() => expect(saveSpy).toHaveBeenCalledTimes(1))
    useApp.setState({ activeId: threadB })
    releaseSave({ key: keyA, revision: 1, text: items[0], quotes: [], files: [], state: "sending" })

    await waitFor(() => expect(send).toHaveBeenCalledWith(items[0], undefined, { deliveryMode: "queue", skipAnswer: true, threadId: threadA }))
    await waitFor(() => expect(records.get(keyA)?.text).toBe(""))
  })

  it("queues instead of answering if a question opens while chip draft saving is in flight", async () => {
    const threadId = "th_question_race"
    const { records } = mockDraftStorage()
    const answerSpy = vi.spyOn(api, "answerTurn").mockResolvedValue({} as never)
    const deliverSpy = vi.spyOn(api, "deliver").mockResolvedValue({
      followup: { id: "fu_1", thread_id: threadId, text: items[0], created_at: "2026-01-01T00:00:00Z" },
    } as never)
    useApp.setState({
      activeId: threadId,
      status: { running: false, awaiting_answer: false } as never,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send: realSend,
      followups: [],
    } as never)
    vi.spyOn(api, "saveComposerDraft").mockImplementation(async (draft) => {
      const saved = { ...structuredClone(draft), revision: draft.revision + 1 }
      records.set(draft.key, saved)
      useApp.setState({ status: { running: true, turn_id: "tn_q", awaiting_answer: true } as never })
      return structuredClone(saved)
    })
    render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(screen.getByText(items[0]).closest("button")).not.toBeDisabled())

    fireEvent.click(screen.getByText(items[0]))
    await waitFor(() => expect(deliverSpy).toHaveBeenCalledTimes(1))
    expect(answerSpy).not.toHaveBeenCalled()
  })

  it("preserves a quotation added while chip draft saving is in flight", async () => {
    const threadId = "th_quote_race"
    const key = `thread:${threadId}`
    const records = new Map<string, ComposerDraftRecord>()
    let releaseFirstSave!: () => void
    let saveCalls = 0
    vi.spyOn(api, "composerDraft").mockImplementation(async (k) => structuredClone(records.get(k) ?? {
      key: k, revision: 0, text: "", quotes: [], files: [], state: "editing",
    }))
    vi.spyOn(api, "saveComposerDraft").mockImplementation((draft) => {
      saveCalls++
      const commit = () => {
        const saved = { ...structuredClone(draft), revision: draft.revision + 1 }
        records.set(draft.key, saved)
        return structuredClone(saved)
      }
      if (saveCalls === 1) {
        return new Promise<ComposerDraftRecord>((resolve) => {
          releaseFirstSave = () => resolve(commit())
        })
      }
      return Promise.resolve(commit())
    })
    const clearSpy = vi.spyOn(api, "deleteComposerDraft").mockImplementation(async (k, revision) => {
      const draft: ComposerDraftRecord = { key: k, revision: revision + 1, text: "", quotes: [], files: [], state: "editing" }
      records.set(k, draft)
      return structuredClone(draft)
    })

    const send = vi.fn(async () => true)
    seed({
      activeId: threadId,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send,
    })
    render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(screen.getByText(items[0]).closest("button")).not.toBeDisabled())

    fireEvent.click(screen.getByText(items[0]))
    await waitFor(() => expect(saveCalls).toBe(1))

    // A quotation added via the selection menu while the chip draft save is in
    // flight must survive completeSend rather than being cleared as delivered.
    const session = composerDraftSession(key)
    session.update({ quotes: [{ id: "q1", text: "quoted finding" }] })
    releaseFirstSave()

    await waitFor(() => expect(send).toHaveBeenCalledWith(items[0], undefined, { deliveryMode: "queue", skipAnswer: true, threadId }))
    await waitFor(() => expect(session.getSnapshot().draft.state).toBe("editing"))
    expect(clearSpy).not.toHaveBeenCalled()
    expect(session.getSnapshot().draft.quotes).toEqual([{ id: "q1", text: "quoted finding" }])
  })

  it("preserves newer text if a chip draft save fails after concurrent text arrives", async () => {
    const key = "thread:th_speech_fail"
    let rejectSave!: (err: Error) => void
    vi.spyOn(api, "composerDraft").mockResolvedValue({
      key, revision: 0, text: "", quotes: [], files: [], state: "editing",
    })
    vi.spyOn(api, "saveComposerDraft").mockImplementation(() => new Promise<ComposerDraftRecord>((_, reject) => {
      rejectSave = reject
    }))
    const session = composerDraftSession(key)
    await session.load()

    const pending = session.beginSendText(items[0])
    await waitFor(() => expect(rejectSave).toBeTypeOf("function"))

    // Newer text (such as a pending speech transcription) arrives before the save fails.
    session.update({ text: "spoken follow-up" })
    rejectSave(new Error("network failed"))

    await expect(pending).rejects.toThrow("network failed")
    expect(session.getSnapshot().draft.state).toBe("editing")
    expect(session.getSnapshot().draft.text).toBe("spoken follow-up")
  })

  it("keeps an unsaved draft clear dirty when a subsequent chip save fails", async () => {
    const key = "thread:th_dirty_clear_fail"
    const records = new Map<string, ComposerDraftRecord>([
      [key, { key, revision: 1, text: "old draft", quotes: [], files: [], state: "editing" }],
    ])
    vi.spyOn(api, "composerDraft").mockImplementation(async (k) => structuredClone(records.get(k)!))
    let failNext = true
    const saveSpy = vi.spyOn(api, "saveComposerDraft").mockImplementation(async (draft) => {
      if (failNext) {
        failNext = false
        throw new Error("storage offline")
      }
      const saved = { ...structuredClone(draft), revision: draft.revision + 1 }
      records.set(draft.key, saved)
      return structuredClone(saved)
    })

    const session = composerDraftSession(key)
    await session.load()
    // User clears the saved draft; debounce has not persisted the clear yet.
    session.update({ text: "" })
    expect(session.getSnapshot().saved).toBe(false)

    await expect(session.beginSendText(items[0])).rejects.toThrow("storage offline")
    expect(session.getSnapshot().draft.state).toBe("editing")
    expect(session.getSnapshot().draft.text).toBe("")
    expect(session.getSnapshot().saved).toBe(false)

    // Retry / flush after storage recovers must still persist the cleared draft.
    await session.flush()
    expect(saveSpy).toHaveBeenCalledTimes(2)
    expect(records.get(key)?.text).toBe("")
    expect(session.getSnapshot().saved).toBe(true)
  })

  it("does not overwrite an existing unsent draft and seeds bare commands into an empty draft", async () => {
    const busyThread = "th_existing_draft"
    const busyKey = `thread:${busyThread}`
    mockDraftStorage({ key: busyKey, text: "already typing", revision: 1 })
    const send = vi.fn(async () => true)
    seed({
      activeId: busyThread,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      send,
    })
    const { unmount } = render(<NextStepChips turnId="tn_1" />)
    await waitFor(() => expect(composerDraftSession(busyKey).getSnapshot().loaded).toBe(true))
    expect(screen.getByText(items[0]).closest("button")).toBeDisabled()
    fireEvent.click(screen.getByText(items[0]))
    expect(send).not.toHaveBeenCalled()
    expect(composerDraftSession(busyKey).getSnapshot().draft.text).toBe("already typing")
    unmount()

    const emptyThread = "th_bare_cmd"
    const emptyKey = `thread:${emptyThread}`
    mockDraftStorage()
    seed({
      activeId: emptyThread,
      transcript: { ...emptyTranscript(), prediction: { items: ["/goal", "/side check logs"], text: "/goal", turnId: "tn_2" } },
      send,
    })
    render(<NextStepChips turnId="tn_2" />)
    await waitFor(() => expect(screen.getByText("/goal").closest("button")).not.toBeDisabled())
    fireEvent.click(screen.getByText("/goal"))
    expect(composerDraftSession(emptyKey).getSnapshot().draft.text).toBe("/goal ")
    expect(send).not.toHaveBeenCalled()
  })

  it("respects Escape dismissal, restoring, modelSettingsPending, unavailable effort, and busy guards", () => {
    seed({
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      meta: { startup: "restoring" } as never,
    })
    const { rerender } = render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()

    seed({
      modelSettingsPending: true,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
    })
    rerender(<NextStepChips turnId="tn_1" />)
    expect(screen.getByText(items[0]).closest("button")).toBeDisabled()

    seed({
      activeId: "th_eff",
      threads: [{ id: "th_eff", provider_id: "p1", model: "m1", reasoning_effort: "high" }],
      models: [{ id: "p1\tm1", provider_id: "p1", model: "m1", reasoning_efforts: ["low"] }],
      meta: { reasoning_levels: ["low", "high"] } as never,
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
    })
    mockDraftStorage()
    rerender(<NextStepChips turnId="tn_1" />)
    expect(screen.getByText(items[0]).closest("button")).toBeDisabled()

    dismissPrediction("tn_1")
    rerender(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("leaves an older turn's answer without a row", () => {
    seed({ transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_2" } } })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
    expect(screen.queryByTestId("next-step-chips-loading")).toBeNull()
  })

  it("keeps a placeholder while the suggestion is still being generated", () => {
    seed({ transcript: { ...emptyTranscript(), predictingTurn: "tn_1" } })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.getByTestId("next-step-chips-loading")).toBeVisible()
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("stops offering suggestions once the turn is no longer idle or feature is switched off", () => {
    const running = { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } }
    seed({ transcript: running, status: { running: true } as never })
    const { rerender } = render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()

    seed({
      transcript: running,
      meta: { swarm: { composer_predictions: false } } as never,
    })
    rerender(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })
})
