import { create } from "zustand"
import type { Meta } from "@/lib/types"
import type { GraphCorrectionDraft, GraphCorrectionResult } from "@/lib/graph/corrections"

export function canCorrectWorkRecords(meta?: Meta) {
  return !!meta && meta.swarm?.graph !== false && meta.startup !== "restoring"
}

interface CorrectionScope { threadId: string; generation: number }

interface CorrectionSession extends CorrectionScope {
  id: string
  draft: GraphCorrectionDraft
}

interface CorrectionReceipt extends CorrectionScope {
  result: GraphCorrectionResult
  undoRequestId: string
  undone?: boolean
}

interface CorrectionState {
  session?: CorrectionSession
  receipt?: CorrectionReceipt
  open: (threadId: string, generation: number, draft: GraphCorrectionDraft) => void
  close: (id: string) => void
  saved: (session: CorrectionSession, result: GraphCorrectionResult) => void
  undone: (undoRequestId: string) => void
}

export const useGraphCorrections = create<CorrectionState>((set) => ({
  open: (threadId, generation, draft) => set({ session: { threadId, generation, draft, id: crypto.randomUUID() } }),
  close: (id) => set((state) => state.session?.id === id ? { session: undefined } : state),
  saved: (session, result) => set((state) => state.session?.id === session.id ? {
    session: undefined,
    receipt: { threadId: session.threadId, generation: session.generation, result, undoRequestId: crypto.randomUUID() },
  } : state),
  undone: (undoRequestId) => set((state) => state.receipt?.undoRequestId === undoRequestId ? {
    receipt: { ...state.receipt, undone: true },
  } : state),
}))
