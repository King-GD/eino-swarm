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
  /** Absent on the scope node, which is not one of the catalog kinds. */
  kind?: string
  scope?: true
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

/** Every node reaches the cover exactly once.
 *  The scope node is the root whenever it exists: it is the only node that
 *  stands for the whole task. Without it the most connected subject starts,
 *  with the id as tie-break so a reload keeps the same shape. Disconnected
 *  components start from their own most connected node rather than dangling. */
export function subjectTree(nodes: readonly FoldNode[], edges: readonly FoldEdge[]): SubjectTree {
  const known = new Set(nodes.map((node) => node.id))
  const adjacent = new Map<string, string[]>(nodes.map((node) => [node.id, []]))
  for (const { from, to } of edges) {
    if (from === to || !known.has(from) || !known.has(to)) continue
    adjacent.get(from)!.push(to)
    adjacent.get(to)!.push(from)
  }
  const scope = nodes.find((node) => node.scope)
  const byDegree = [...known].sort((a, b) =>
    adjacent.get(b)!.length - adjacent.get(a)!.length || (a < b ? -1 : a > b ? 1 : 0))
  if (scope) byDegree.splice(byDegree.indexOf(scope.id), 1)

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
  if (scope) grow(scope.id)
  for (const id of byDegree) if (!seen.has(id)) grow(id)
  return { rootId: roots[0] ?? null, roots, parent, children }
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
    // The scope node is not one of the catalog kinds, so no legend can hide it.
    if (!node.scope && node.id !== keep && node.kind && !kindVisible(modes, node.kind)) continue
    drawn.add(node.id)
  }
  return drawn
}

/** How many recorded subjects of each kind the legend quotes. Folded and
 *  switched-off subjects still count: the number says what the graph holds. */
export function kindCounts(nodes: readonly FoldNode[]): Map<string, number> {
  const counts = new Map<string, number>()
  for (const node of nodes) {
    if (node.scope || !node.kind) continue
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

/** Group node id for a merged kind. Prefixed, so it can never collide with a
 *  subject id (those are opaque strings the record chose). */
export const groupId = (kind: string) => `kind:${kind}`

/** The picture with merged kinds drawn as one node each. Links to a member
 *  become links to its group; loops and repeats collapse. The group keeps the
 *  member count, so the picture still says how much it stands for. */
export function mergeGroups(nodes: readonly FoldNode[], edges: readonly FoldEdge[],
  modes: KindModes): { nodes: FoldNode[]; edges: FoldEdge[] } {
  if (!modes.merged.size) return { nodes: [...nodes], edges: [...edges] }
  const groups = new Map<string, number>()
  const remap = new Map<string, string>()
  for (const node of nodes) {
    // The scope node belongs to no kind, so no legend can merge it.
    if (node.scope || !node.kind || !modes.merged.has(node.kind)) continue
    remap.set(node.id, groupId(node.kind))
    groups.set(node.kind, (groups.get(node.kind) ?? 0) + 1)
  }
  if (!groups.size) return { nodes: [...nodes], edges: [...edges] }
  const next = nodes.filter((node) => !remap.has(node.id))
  for (const [kind, count] of groups) next.push({ id: groupId(kind), kind, group: count })
  const seen = new Set<string>()
  const merged: FoldEdge[] = []
  for (const edge of edges) {
    const from = remap.get(edge.from) ?? edge.from
    const to = remap.get(edge.to) ?? edge.to
    if (from === to) continue
    const key = `${from}\n${to}`
    if (seen.has(key)) continue
    seen.add(key)
    merged.push({ from, to })
  }
  return { nodes: next, edges: merged }
}
