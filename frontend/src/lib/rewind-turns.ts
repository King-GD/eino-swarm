export type RewindTurnBounds = {
  rewind_turns?: string[]
  rewind_from_turn?: string
  rewind_from_turn_seq?: number
  rewind_through_turn_seq?: number
}

/** Turn ordinals are independent of event cursors. A sparse preview can omit
 * the first deleted turn, while a fresh list can already contain its replacement. */
export function retainTurnsAfterRewind<T extends { id: string; seq?: number }>(
  rows: T[], events: (RewindTurnBounds & { kind: string })[],
): T[] {
  let kept = rows
  for (const marker of events) {
    if (marker.kind !== "rewound") continue
    const from = marker.rewind_from_turn_seq ?? 0
    const through = marker.rewind_through_turn_seq ?? 0
    const first = marker.rewind_from_turn ? kept.findIndex((row) => row.id === marker.rewind_from_turn) : -1
    const next = kept.filter((row, index) => {
      if (row.id === marker.rewind_from_turn || marker.rewind_turns?.includes(row.id)) return false
      if (row.seq !== undefined && row.seq > 0 && from > 0 && through >= from) return row.seq < from || row.seq > through
      return first < 0 || index < first
    })
    if (next.length !== kept.length) kept = next
  }
  return kept
}
