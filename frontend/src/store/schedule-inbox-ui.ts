import { create } from "zustand"

import { inboxStatusTab, type InboxFilter } from "@/lib/schedule-view"
import type { Schedule, ScheduleRun } from "@/lib/types"

type InboxDrawer = { mode: "create" } | { mode: "edit"; schedule: Schedule }

type InboxUI = {
  drawer: InboxDrawer | null
  dialogRevision: number
  filter: InboxFilter
  query: string
  runs: ScheduleRun[]
  reset: () => void
  setQuery: (query: string) => void
  setFilter: (filter: InboxFilter) => void
  setRuns: (runs: ScheduleRun[]) => void
  openCreate: () => void
  openEdit: (row: Schedule) => void
  showEdit: (row: Schedule) => void
  closeDrawer: () => void
}

const fresh = () => ({
  drawer: null,
  filter: "active" as const,
  query: "",
  runs: [] as ScheduleRun[],
})

export const useScheduleInboxUI = create<InboxUI>((set) => ({
  ...fresh(),
  dialogRevision: 0,
  reset: () => set(fresh()),
  setQuery: (query) => set({ query }),
  setFilter: (filter) => set({ filter }),
  setRuns: (runs) => set({ runs }),
  openCreate: () => set((s) => ({ drawer: { mode: "create" }, dialogRevision: s.dialogRevision + 1 })),
  openEdit: (schedule) => set((s) => ({
    drawer: { mode: "edit", schedule },
    dialogRevision: s.dialogRevision + 1,
  })),
  showEdit: (schedule) => set((s) => ({
    drawer: { mode: "edit", schedule },
    dialogRevision: s.dialogRevision + 1,
    filter: inboxStatusTab(schedule.status),
    query: "",
  })),
  closeDrawer: () => set({ drawer: null }),
}))

export function resetScheduleInboxUI() {
  useScheduleInboxUI.getState().reset()
}
