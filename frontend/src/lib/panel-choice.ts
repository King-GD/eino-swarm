/** A hand-picked side panel state, remembered with the conversation it was
 *  picked in. Without the thread, one click pinned the panel open or shut for
 *  every later conversation and the automatic open/close never ran again.
 *  `pending`: picked while a new conversation was still being created, so the
 *  thread it belongs to has no id yet. */
export type PanelChoice = { thread: string | undefined; open: boolean; pending?: boolean } | null

export function choosePanel(thread: string | undefined, open: boolean, creating = false): PanelChoice {
  return creating ? { thread: undefined, open, pending: true } : { thread, open }
}

/** Files a pending pick under the conversation that creation opened. */
export function settlePanel(choice: PanelChoice, thread: string | undefined): PanelChoice {
  return choice?.pending ? { thread, open: choice.open } : choice
}

/** The hand-picked state while still in that conversation, else `auto`. */
export function panelOpenFor(choice: PanelChoice, thread: string | undefined, auto: boolean): boolean {
  if (!choice) return auto
  return choice.pending || choice.thread === thread ? choice.open : auto
}
