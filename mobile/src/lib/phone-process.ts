import type { HistoryWork } from "./rpc"
import { dropPackedJson } from "./tool-preview"
import type { PhoneItem } from "./transcript"

type Row = {
  item: PhoneItem | { type: "history"; range: HistoryWork }
  completed?: string
  process?: { key: string; heading: boolean; turnId?: string; focusSeq?: number }
}

// The compact history protocol sends ranges between visible events, without
// turn IDs. Merge them before folding so a closed turn never fetches detail.
export function phoneProcessRows(items: PhoneItem[], ranges: HistoryWork[], directId?: string): Row[] {
  const rows: Row[] = []
  const pending = new Map<string | undefined, Row[]>()
  // Retry reuses the turn ID and retains the earlier failure's divider.
  // Only the newest terminal owns the disclosure for that turn.
  const lastEnd = new Map<string, PhoneItem>()
  for (const item of items) {
    if (item.type === "block" && item.block.kind === "turn_end" && item.block.turnId) {
      lastEnd.set(item.block.turnId, item)
    }
  }
  let cursor = 0
  function append(row: Row, turnId?: string) {
    rows.push(row)
    const group = pending.get(turnId) ?? []
    group.push(row)
    pending.set(turnId, group)
  }

  function complete(turnId: string | undefined, key: string) {
    const group = pending.get(turnId)
    pending.delete(turnId)
    if (!group?.length) return
    const details: Row[] = []
    let final: Row | undefined
    for (const row of group) {
      const { item } = row
      if (item.type === "block" && item.block.kind === "answer") {
        if (!dropPackedJson(item.block.text)) continue
        final = row
      }
      details.push(row)
    }
    // An interrupted request can leave only tool receipts and an error.
    // Keep those diagnostics accessible in the absence of a reply.
    if (!final) return
    const earlier = details.filter(row => row !== final)
    // A single work summary, thought or deferred range already has a
    // disclosure. Reset the live choice at completion without nesting another.
    const only = earlier.length === 1 ? earlier[0] : undefined
    if (only && (only.item.type === "history" || only.item.type === "work" &&
      (only.item.blocks.length === 1 || only.item.blocks.some(block => block.kind === "tool")))) {
      only.completed = key
      return
    }
    // Earlier targets the first newly prepended reply. Give its position
    // to the heading while the reply itself is unmounted.
    const firstAnswer = earlier.find(({ item }) => item.type === "block" && item.block.kind === "answer")?.item
    const focusSeq = firstAnswer?.type === "block" ? firstAnswer.block.sourceSeq : undefined
    earlier.forEach((row, index) => {
      row.process = { key, heading: index === 0, turnId, focusSeq }
    })
  }

  for (const item of items) {
    const first = item.type === "work" ? item.blocks[0] : item.block
    const turnId = first.turnId
    while (cursor < ranges.length && ranges[cursor].from < (first.sourceSeq || Infinity)) {
      append({ item: { type: "history", range: ranges[cursor++] } }, turnId)
    }
    if (item.type === "work" || first.kind === "tool" || first.kind === "answer") {
      append({ item }, turnId)
      continue
    }
    if (first.kind === "user") pending.delete(turnId)
    if (first.kind === "turn_end" && !first.agentId && (!turnId || lastEnd.get(turnId) === item)) complete(turnId, first.id)
    rows.push({ item })
  }
  // Direct chat renders exactly one assistant message per log and has no
  // turn_end event. An idle paired log alone cannot establish completion.
  if (directId) complete(undefined, directId)
  for (; cursor < ranges.length; cursor++) rows.push({ item: { type: "history", range: ranges[cursor] } })
  return rows
}
