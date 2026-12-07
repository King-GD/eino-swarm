/** What the work graph adds on top of the raw snapshot: which kinds the user
 *  switched off, and the spanning forest the canvas folds. Neither is stored:
 *  both are a way of reading the saved record, never a change to it. */

export interface KindModes {
  /** Kinds the user switched off. Every other kind is drawn. */
  hidden: ReadonlySet<string>
  /** Kinds drawn as one group node, as in the EASM graph. A hidden kind is
   *  never merged: the two say different things about the same records. */
  merged: ReadonlySet<string>
}

export type KindMode = "show" | "hide" | "merge"

export const SHOW_ALL_KINDS: KindModes = { hidden: new Set(), merged: new Set() }

export const kindMode = (modes: KindModes, kind: string): KindMode =>
  modes.hidden.has(kind) ? "hide" : modes.merged.has(kind) ? "merge" : "show"

export const kindVisible = (modes: KindModes, kind: string) => !modes.hidden.has(kind)

/** Switch one kind off, or back on. The subject's own kind is never switched
 *  off: a graph without its subject says nothing. Hiding a merged kind
 *  unmerges it, so showing it again returns its own nodes rather than a group. */
export function toggleKindVisible(modes: KindModes, kind: string, fixed?: string): KindModes {
  if (kind === fixed) return modes
  const hidden = new Set(modes.hidden)
  if (hidden.has(kind)) hidden.delete(kind)
  else hidden.add(kind)
  const merged = new Set(modes.merged)
  if (hidden.has(kind)) merged.delete(kind)
  return { hidden, merged }
}

/** Merge one kind into a group node, or split it back into its subjects. */
export function toggleKindMerged(modes: KindModes, kind: string, fixed?: string): KindModes {
  if (kind === fixed || modes.hidden.has(kind)) return modes
  const merged = new Set(modes.merged)
  if (merged.has(kind)) merged.delete(kind)
  else merged.add(kind)
  return { hidden: new Set(modes.hidden), merged }
}

/** Merge every kind the user can still see. Hidden kinds stay hidden. */
export function mergeAllKinds(modes: KindModes, kinds: readonly string[]): KindModes {
  return { hidden: new Set(modes.hidden), merged: new Set(kinds.filter((kind) => !modes.hidden.has(kind))) }
}

export const allKindsMerged = (modes: KindModes, kinds: readonly string[]) => {
  const shown = kinds.filter((kind) => !modes.hidden.has(kind))
  return shown.length > 0 && shown.every((kind) => modes.merged.has(kind))
}

export interface FoldNode {
  id: string
  kind?: string
  /** Set on the node that stands for a merged kind: how many subjects it holds. */
  group?: number
}

export interface FoldEdge {
  from: string
  to: string
}

/** The tree the canvas folds. A work graph is a general graph, so this is a
 *  spanning forest, not a hierarchy the records carry: folding only decides
 *  what one node hides, and every saved link stays drawn. */
export interface SubjectTree {
  /** The node the whole picture hangs from, or null for an empty graph. */
  rootId: string | null
  /** Every component's start, primary first. A forest root has no parent. */
  roots: string[]
  parent: Map<string, string>
  children: Map<string, string[]>
}

/** Each component starts from its most connected subject, with the ID as
 *  a tie-break so the same records keep the same shape. */
export function subjectTree(nodes: readonly FoldNode[], edges: readonly FoldEdge[]): SubjectTree {
  const known = new Set(nodes.map((node) => node.id))
  // A repeated relation between the same two subjects is still one neighbour.
  // Counting it twice would make that pair look more connected and so move the
  // tree the canvas folds.
  const adjacent = new Map<string, Set<string>>(nodes.map((node) => [node.id, new Set<string>()]))
  for (const { from, to } of edges) {
    if (from === to || !known.has(from) || !known.has(to)) continue
    adjacent.get(from)!.add(to)
    adjacent.get(to)!.add(from)
  }
  const byDegree = [...known].sort((a, b) =>
    adjacent.get(b)!.size - adjacent.get(a)!.size || (a < b ? -1 : a > b ? 1 : 0))

  const parent = new Map<string, string>()
  const children = new Map<string, string[]>()
  const roots: string[] = []
  const seen = new Set<string>()
  const grow = (start: string) => {
    roots.push(start)
    seen.add(start)
    const pending = [start]
    for (let index = 0; index < pending.length; index++) {
      const current = pending[index]
      for (const next of adjacent.get(current)!) {
        if (seen.has(next)) continue
        seen.add(next)
        parent.set(next, current)
        const list = children.get(current) ?? []
        list.push(next)
        children.set(current, list)
        pending.push(next)
      }
    }
  }
  for (const id of byDegree) if (!seen.has(id)) grow(id)
  return { rootId: roots[0] ?? null, roots, parent, children }
}

/** Whether an edge connects a parent and child in the spanning forest. */
export const isTreeEdge = (tree: SubjectTree, edge: FoldEdge) =>
  tree.parent.get(edge.to) === edge.from || tree.parent.get(edge.from) === edge.to

const undirectedPair = (a: string, b: string) => JSON.stringify(a < b ? [a, b] : [b, a])

/** Stronger evidence wins when multiple recorded relations share the same two
 *  endpoints on the canvas: verified > retracted > scope > unverified replay. */
const edgeRank = (edge: { retracted?: boolean; scope?: true; unverifiedLegacyReplay?: boolean }) =>
  edge.unverifiedLegacyReplay ? 0 : edge.scope ? 1 : edge.retracted ? 2 : 3

/** Partition edges into the spanning-forest links drawn by default (plus
 *  unverified replay links that have no verified link on the same pair) and
 *  cross-branch verified relations revealed only while hovering an endpoint.
 *  Matching EASM, each node pair draws at most one straight line on the canvas
 *  (all recorded relations stay readable in details). */
export function splitEdges<T extends FoldEdge & { retracted?: boolean; scope?: true; unverifiedLegacyReplay?: boolean }>(
  tree: SubjectTree,
  edges: readonly T[],
): { treeEdges: T[]; relationEdges: T[] } {
  const treeByPair = new Map<string, T>()
  const relationByPair = new Map<string, T>()
  const pick = (bucket: Map<string, T>, pair: string, edge: T) => {
    const existing = bucket.get(pair)
    if (!existing || edgeRank(edge) > edgeRank(existing)) bucket.set(pair, edge)
  }
  for (const edge of edges) {
    const pair = undirectedPair(edge.from, edge.to)
    if (edge.unverifiedLegacyReplay || isTreeEdge(tree, edge)) pick(treeByPair, pair, edge)
    else pick(relationByPair, pair, edge)
  }
  for (const pair of treeByPair.keys()) relationByPair.delete(pair)
  return { treeEdges: [...treeByPair.values()], relationEdges: [...relationByPair.values()] }
}

/** Nodes a set of collapsed branches hides. A fold keeps its members' settled
 *  positions, so expanding returns the branch where the user left it. */
export function collapsedHidden(tree: SubjectTree, collapsed: ReadonlySet<string>): Set<string> {
  const hidden = new Set<string>()
  for (const id of collapsed) {
    const pending = [...(tree.children.get(id) ?? [])]
    while (pending.length) {
      const child = pending.pop()!
      // A cycle can walk back to the node this fold starts from; it stays drawn.
      if (child === id || hidden.has(child)) continue
      hidden.add(child)
      if (collapsed.has(child)) continue
      pending.push(...(tree.children.get(child) ?? []))
    }
  }
  return hidden
}

/** Node id → how many nodes its badge quotes. Cycles cannot inflate a count. */
export function descendantCounts(tree: SubjectTree): Map<string, number> {
  // Every node answers, so a caller never has to tell "no children" from
  // "unknown node" when it decides whether to paint a badge.
  const counts = new Map<string, number>(
    [...tree.roots, ...tree.parent.keys()].map((id) => [id, 0] as const))
  const remaining = new Map<string, number>()
  for (const [id, children] of tree.children) if (children.length) remaining.set(id, children.length)
  const ready = [...tree.parent.keys()].filter((id) => !remaining.has(id))
  while (ready.length) {
    const id = ready.pop()!
    const parent = tree.parent.get(id)
    if (parent === undefined) continue
    counts.set(parent, (counts.get(parent) ?? 0) + (counts.get(id) ?? 0) + 1)
    const left = remaining.get(parent)! - 1
    if (left) remaining.set(parent, left)
    else {
      remaining.delete(parent)
      ready.push(parent)
    }
  }
  // Only cycles remain: each member reaches the other members and the
  // branches already counted for them, but its own badge excludes itself.
  for (const start of remaining.keys()) {
    const cycle: string[] = []
    let size = 0
    for (let id: string | undefined = start; id !== undefined && remaining.delete(id); id = tree.parent.get(id)) {
      cycle.push(id)
      size += (counts.get(id) ?? 0) + 1
    }
    for (const id of cycle) counts.set(id, size - 1)
  }
  return counts
}

/** The branch a hovered node stands on: its first-reach path back to the root
 *  and everything below it. The root stops at its first level, where lighting
 *  every leaf would say no more than the whole picture already does. */
export function branchIds(tree: SubjectTree, id: string | null, rootId: string | null = tree.rootId): Set<string> {
  if (!id) return new Set()
  if (id === rootId) return new Set([id, ...(tree.children.get(id) ?? [])])
  const ids = new Set([id])
  for (let up = tree.parent.get(id); up !== undefined && !ids.has(up); up = tree.parent.get(up)) ids.add(up)
  const pending = [...(tree.children.get(id) ?? [])]
  while (pending.length) {
    const child = pending.pop()!
    if (ids.has(child)) continue
    ids.add(child)
    pending.push(...(tree.children.get(child) ?? []))
  }
  return ids
}

/** Fold or open one node's branch. */
export function toggleCollapsed(collapsed: ReadonlySet<string>, id: string): Set<string> {
  const next = new Set(collapsed)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  return next
}

/** What the canvas paints. A switched-off kind and a folded branch both stay in
 *  the layout data, so opening either one returns the node where it settled.
 *  `keep` is the subject the picture hangs from: hiding its kind still leaves it
 *  drawn, because a picture read from nothing says nothing. */
export function drawnIds(nodes: readonly FoldNode[], modes: KindModes, hidden: ReadonlySet<string>,
  keep?: string | null): Set<string> {
  const drawn = new Set<string>()
  for (const node of nodes) {
    if (hidden.has(node.id)) continue
    if (node.id !== keep && node.kind && !kindVisible(modes, node.kind)) continue
    drawn.add(node.id)
  }
  return drawn
}

/** How many recorded subjects of each kind the legend quotes. Folded and
 *  switched-off subjects still count: the number says what the graph holds. */
export function kindCounts(nodes: readonly FoldNode[]): Map<string, number> {
  const counts = new Map<string, number>()
  for (const node of nodes) {
    if (!node.kind) continue
    counts.set(node.kind, (counts.get(node.kind) ?? 0) + 1)
  }
  return counts
}

/** The nearest ancestor still drawn, so a selection never points at a node
 *  the canvas no longer paints. */
export function visibleAncestor(tree: SubjectTree, id: string, drawn: ReadonlySet<string>): string | null {
  const seen = new Set<string>()
  let current: string | null = id
  while (current && !seen.has(current)) {
    if (drawn.has(current)) return current
    seen.add(current)
    current = tree.parent.get(current) ?? null
  }
  return null
}

/** Group node id for a merged kind. Prefixed, so it usually differs from a
 *  subject id; `mergeGroups` checks the picture, because a subject id is an
 *  opaque string the record chose and can spell this one. */
export const groupId = (kind: string) => `kind:${kind}`

/** Reserve a group id across both the stored and projected views. */
function claimGroupId(kind: string, used: Set<string>): string {
  let id = groupId(kind)
  for (let suffix = 2; used.has(id); suffix++) id = `${groupId(kind)}~${suffix}`
  used.add(id)
  return id
}

/** The picture with merged kinds drawn as one node each. Links to a member
 *  become links to its group; loops and repeats of the same statement collapse.
 *  The group keeps the member count, so the picture still says how much it
 *  stands for.
 *
 *  `sameStatement` says when two painted edges say the same thing between the
 *  same nodes, which is the only case a merge may fold into one arrow. The
 *  default compares endpoints only, which is all a plain spanning edge states.
 *  `remap` answers what node stands for a subject, so a selection or a
 *  highlight can follow the subject into its group. */
export function mergeGroups<T extends FoldEdge>(nodes: readonly FoldNode[], edges: readonly T[],
  modes: KindModes, sameStatement: (edge: T) => string = () => "",
): { nodes: FoldNode[]; edges: T[]; remap: Map<string, string> } {
  const remap = new Map<string, string>()
  if (!modes.merged.size) return { nodes: [...nodes], edges: [...edges], remap }
  const members = new Map<string, string[]>()
  for (const node of nodes) {
    if (!node.kind || !modes.merged.has(node.kind)) continue
    const list = members.get(node.kind) ?? []
    list.push(node.id)
    members.set(node.kind, list)
  }
  if (!members.size) return { nodes: [...nodes], edges: [...edges], remap }
  const next = nodes.filter((node) => !(node.kind && modes.merged.has(node.kind)))
  const used = new Set(nodes.map((node) => node.id))
  for (const [kind, ids] of members) {
    const id = claimGroupId(kind, used)
    for (const member of ids) remap.set(member, id)
    next.push({ id, kind, group: ids.length })
  }
  const seen = new Set<string>()
  const merged: T[] = []
  for (const edge of edges) {
    const from = remap.get(edge.from) ?? edge.from
    const to = remap.get(edge.to) ?? edge.to
    if (from === edge.from && to === edge.to) {
      merged.push(edge)
      continue
    }
    if (from === to) continue
    const key = JSON.stringify([from, to, sameStatement(edge)])
    if (seen.has(key)) continue
    seen.add(key)
    // The record itself is carried over: its id, label and marks say what the
    // relation is, and only its ends were redirected to the group.
    merged.push({ ...edge, from, to })
  }
  return { nodes: next, edges: merged, remap }
}
