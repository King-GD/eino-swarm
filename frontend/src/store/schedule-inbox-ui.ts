import { create } from "zustand"

import type { Schedule } from "@/lib/types"

type ScheduleDialog = { mode: "create" } | { mode: "edit"; schedule: Schedule }

type InboxUI = {
  drawer: ScheduleDialog | null
  dialogRevision: number
  openCreate: () => void
  openEdit: (row: Schedule) => void
  closeDrawer: () => void
}

export const useScheduleInboxUI = create<InboxUI>((set) => ({
  drawer: null,
  dialogRevision: 0,
  openCreate: () => set((s) => ({ drawer: { mode: "create" }, dialogRevision: s.dialogRevision + 1 })),
  openEdit: (schedule) => set((s) => ({
    drawer: { mode: "edit", schedule },
    dialogRevision: s.dialogRevision + 1,
  })),
  closeDrawer: () => set({ drawer: null }),
}))

export function resetScheduleInboxUI() {
  useScheduleInboxUI.getState().closeDrawer()
}
