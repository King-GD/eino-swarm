/** A hand-picked side panel state, remembered with the conversation it was
 *  picked in. Without the thread, one click pinned the panel open or shut for
 *  every later conversation and the automatic open/close never ran again. */
export type PanelChoice = { thread: string | undefined; open: boolean } | null

export function choosePanel(thread: string | undefined, open: boolean): PanelChoice {
  return { thread, open }
}

/** The hand-picked state while still in that conversation, else `auto`. */
export function panelOpenFor(choice: PanelChoice, thread: string | undefined, auto: boolean): boolean {
  return choice && choice.thread === thread ? choice.open : auto
}
