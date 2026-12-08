/** What the work graph adds on top of the raw snapshot: which kinds the user
 *  switched off, and the spanning forest the canvas folds. Neither is stored:
 *  both are a way of reading the saved record, never a change to it. */

export type KindMode = "show" | "hide" | "merge"

/** Per-kind display choice, matching EASM's `KindModes`.
 *  `fallback` covers any kind without an explicit entry in `byKind`, so
 *  "Merge all kinds" automatically merges kinds that arrive in later snapshots.
 *  `mergedWhenHidden` remembers hidden kinds that were merged before hiding,
 *  so showing them again restores their merge state. */
export interface KindModes {
  fallback: "show" | "merge"
  byKind: ReadonlyMap<string, KindMode>
  mergedWhenHidden?: ReadonlySet<string>
}

export const SHOW_ALL_KINDS: KindModes = { fallback: "show", byKind: new Map() }

export const kindMode = (modes: KindModes, kind: string, fixed?: string): KindMode =>
  kind === fixed ? "show" : (modes.byKind.get(kind) ?? modes.fallback)

export const kindVisible = (modes: KindModes, kind: string, fixed?: string) =>
  kindMode(modes, kind, fixed) !== "hide"

/** Update one kind's mode; entries matching `fallback` are omitted.
 *  Any non-hide choice forgets the merge memory kept while hidden. */
export function withKindMode(modes: KindModes, kind: string, mode: KindMode): KindModes {
  const byKind = new Map(modes.byKind)
  if (mode === modes.fallback) byKind.delete(kind)
  else byKind.set(kind, mode)
  const mergedWhenHidden = new Set(modes.mergedWhenHidden)
  if (mode !== "hide") mergedWhenHidden.delete(kind)
  return { fallback: modes.fallback, byKind, mergedWhenHidden }
}

/** Hide a drawn kind (remembering a merge); show a hidden one as it was before.
 *  A root-only `fixed` kind stays drawn so the graph keeps its anchor. */
export function toggleKindVisible(modes: KindModes, kind: string, fixed?: string): KindModes {
  if (kind === fixed) return modes
  const mode = kindMode(modes, kind)
  if (mode === "hide") return withKindMode(modes, kind, modes.mergedWhenHidden?.has(kind) ? "merge" : "show")
  const next = withKindMode(modes, kind, "hide")
  return mode === "merge" ? { ...next, mergedWhenHidden: new Set(next.mergedWhenHidden).add(kind) } : next
}

/** Merge a shown kind into a group node, or split a merged one back into its
 *  subjects. A hidden or root-only `fixed` kind is unchanged. */
export function toggleKindMerged(modes: KindModes, kind: string, fixed?: string): KindModes {
  if (kind === fixed) return modes
  const mode = kindMode(modes, kind)
  if (mode === "hide") return modes
  return withKindMode(modes, kind, mode === "merge" ? "show" : "merge")
}

const hiddenKinds = (modes: KindModes) =>
  [...modes.byKind].filter(([, mode]) => mode === "hide").map(([kind]) => kind)

/** "Merge all kinds" keeps hidden kinds hidden; they come back merged when shown
 *  again, and newly arriving kinds start merged too. */
export function mergeAllKinds(modes: KindModes): KindModes {
  const hidden = hiddenKinds(modes)
  return {
    fallback: "merge",
    byKind: new Map(hidden.map((kind) => [kind, "hide"] as const)),
    mergedWhenHidden: new Set(hidden),
  }
}

/** Undo "merge all kinds": every drawn kind is shown unmerged; hidden kinds
 *  stay hidden and return unmerged when shown again. */
export function unmergeAllKinds(modes: KindModes): KindModes {
  return {
    fallback: "show",
    byKind: new Map(hiddenKinds(modes).map((kind) => [kind, "hide"] as const)),
    mergedWhenHidden: new Set(),
  }
}

/** Whether every drawn (non-fixed) kind is merged, which turns the Merge-all
 *  toolbar button on. */
export const allKindsMerged = (modes: KindModes, kinds: readonly string[], fixed?: string) => {
  const shown = kinds.filter((kind) => kind !== fixed && kindMode(modes, kind, fixed) !== "hide")
  return shown.length > 0 && shown.every((kind) => kindMode(modes, kind, fixed) === "merge")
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

/** Each component starts from its most connected subject (or `preferRoot` when
 *  present), with the ID as a tie-break so the same records keep the same shape. */
export function subjectTree(nodes: readonly FoldNode[], edges: readonly FoldEdge[], preferRoot?: string | null): SubjectTree {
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
  if (preferRoot && known.has(preferRoot)) {
    const index = byDegree.indexOf(preferRoot)
    if (index > 0) {
      byDegree.splice(index, 1)
      byDegree.unshift(preferRoot)
    }
  }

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

/** Stable canvas id of the task or project anchor. */
export const ANCHOR_ID = "work-graph-scope"

/** Hang every component of a non-empty picture from one task or project
 *  anchor, so a later round's unrelated subjects stay in the same picture.
 *  The anchor is the tree root. Each component is tied once, at the subject
 *  its own tree starts from (its most connected subject). These scope ties
 *  are drawn dashed and are never stored relationships. */
export function withAnchor<N extends FoldNode, E extends FoldEdge & { unverifiedLegacyReplay?: boolean }>(
  nodes: readonly N[],
  edges: readonly E[],
  makeNode: (id: string) => N,
  makeEdge: (from: string, to: string, id: string) => E,
): { nodes: N[]; edges: E[]; anchorId: string | null } {
  if (!nodes.length) return { nodes: [...nodes], edges: [...edges], anchorId: null }
  // A subject id is an opaque string the record chose and can spell this one.
  const used = new Set(nodes.map((node) => node.id))
  let anchorId = ANCHOR_ID
  while (used.has(anchorId)) anchorId += "-"
  const starts = subjectTree(nodes, edges.filter((edge) => !edge.unverifiedLegacyReplay)).roots
  return {
    nodes: [makeNode(anchorId), ...nodes],
    edges: [...edges, ...starts.map((to) => makeEdge(anchorId, to, `${anchorId}:${to}`))],
    anchorId,
  }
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
  const bestByPair = new Map<string, T>()
  for (const edge of edges) {
    const pair = undirectedPair(edge.from, edge.to)
    const existing = bestByPair.get(pair)
    if (!existing || edgeRank(edge) > edgeRank(existing)) bestByPair.set(pair, edge)
  }

  const treeEdges: T[] = []
  const relationEdges: T[] = []
  for (const edge of bestByPair.values()) {
    if (edge.unverifiedLegacyReplay || isTreeEdge(tree, edge)) treeEdges.push(edge)
    else relationEdges.push(edge)
  }
  return { treeEdges, relationEdges }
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

/** Node id → how many subjects its badge quotes. Cycles cannot inflate a count. */
export function descendantCounts(
  tree: SubjectTree,
  subjectWeight: (id: string) => number = () => 1,
  hiddenSubjects?: ReadonlyMap<string, number>,
): Map<string, number> {
  // Every node answers, so a caller never has to tell "no children" from
  // "unknown node" when it decides whether to paint a badge.
  const counts = new Map<string, number>(
    [...tree.roots, ...tree.parent.keys()].map((id) => [id, hiddenSubjects?.get(id) ?? 0] as const))
  const remaining = new Map<string, number>()
  for (const [id, children] of tree.children) if (children.length) remaining.set(id, children.length)
  const ready = [...tree.parent.keys()].filter((id) => !remaining.has(id))
  while (ready.length) {
    const id = ready.pop()!
    const parent = tree.parent.get(id)
    if (parent === undefined) continue
    counts.set(parent, (counts.get(parent) ?? 0) + (counts.get(id) ?? 0) + subjectWeight(id))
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
      size += (counts.get(id) ?? 0) + subjectWeight(id)
    }
    for (const id of cycle) counts.set(id, size - subjectWeight(id))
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

/** One real tie from the unmerged source graph, revealed or highlighted on hover. */
export interface RelatedLink {
  from: string
  to: string
  retracted?: boolean
  scope?: true
  unverifiedLegacyReplay?: boolean
  /** True when this tie is a cross-branch relation outside the source tree. */
  relation: boolean
}

/** What one real subject is tied to in the unmerged graph: its path back to its
 *  component root, every subject it shares an edge with (including cross-branch
 *  relations), and any already-drawn descendants when `drawn` is supplied.
 *  Matches EASM's `relatedTo`: returns null for the root, group nodes, or
 *  unknown ids so the view's own tree answers for those. */
export function relatedTo<T extends FoldEdge & { retracted?: boolean; scope?: true; unverifiedLegacyReplay?: boolean }>(
  sourceTree: SubjectTree,
  sourceEdges: readonly T[],
  id: string | null,
  drawn?: ReadonlySet<string>,
): { ids: Set<string>; links: RelatedLink[] } | null {
  if (!id || id === sourceTree.rootId) return null
  const known = new Set<string>([...sourceTree.roots, ...sourceTree.parent.keys()])
  if (!known.has(id)) return null

  const bestByPair = new Map<string, T>()
  for (const edge of sourceEdges) {
    if (edge.from === edge.to || !known.has(edge.from) || !known.has(edge.to)) continue
    const pair = undirectedPair(edge.from, edge.to)
    const existing = bestByPair.get(pair)
    if (!existing || edgeRank(edge) > edgeRank(existing)) bestByPair.set(pair, edge)
  }

  const ids = new Set<string>([id])
  const links: RelatedLink[] = []
  const seen = new Set<string>()
  const add = (edge: T, relation: boolean) => {
    const pair = undirectedPair(edge.from, edge.to)
    if (seen.has(pair)) return
    seen.add(pair)
    ids.add(edge.from)
    ids.add(edge.to)
    links.push({
      from: edge.from, to: edge.to,
      retracted: edge.retracted, scope: edge.scope, unverifiedLegacyReplay: edge.unverifiedLegacyReplay,
      relation,
    })
  }

  let child = id
  let up = sourceTree.parent.get(id)
  while (up !== undefined && !ids.has(up)) {
    const edge = bestByPair.get(undirectedPair(up, child))
    if (edge) add(edge, false)
    else ids.add(up)
    child = up
    up = sourceTree.parent.get(up)
  }
  for (const edge of bestByPair.values()) {
    if (edge.from !== id && edge.to !== id) continue
    const isCross = !edge.unverifiedLegacyReplay && !isTreeEdge(sourceTree, edge)
    add(edge, isCross)
  }
  if (drawn) {
    for (const descendant of branchIds(sourceTree, id, null)) {
      if (!drawn.has(descendant)) continue
      ids.add(descendant)
      const parent = sourceTree.parent.get(descendant)
      if (parent !== undefined && drawn.has(parent)) {
        const edge = bestByPair.get(undirectedPair(parent, descendant))
        if (edge) add(edge, false)
      }
    }
  }
  return { ids, links }
}

/** EASM-style per-kind grouping: every merged kind hangs under a single group
 *  node tied directly to the root, with its real members kept as children under
 *  that group (starting folded with `+N`). Unmerged nodes whose parent was
 *  merged or hidden re-attach to their nearest shown ancestor so hiding/merging
 *  one kind never drops clues found through it. */
export function applyKindModes<T extends FoldEdge & { id?: string; retracted?: boolean; scope?: true; unverifiedLegacyReplay?: boolean }>(
  nodes: readonly FoldNode[],
  edges: readonly T[],
  sourceTree: SubjectTree,
  modes: KindModes,
  makeClassificationEdge: (from: string, to: string, id: string) => T,
): { nodes: FoldNode[]; edges: T[]; groups: Map<string, string>; tree: SubjectTree; descendants: Map<string, number> } {
  const rootId = sourceTree.rootId
  const modeOf = (node: FoldNode): KindMode =>
    node.id === rootId ? "show" : (node.kind ? kindMode(modes, node.kind) : "show")

  if (!rootId || !nodes.some((node) => modeOf(node) !== "show")) {
    return { nodes: [...nodes], edges: [...edges], groups: new Map(), tree: sourceTree, descendants: descendantCounts(sourceTree) }
  }

  const membersByKind = new Map<string, FoldNode[]>()
  for (const node of nodes) {
    if (modeOf(node) !== "merge" || !node.kind) continue
    const list = membersByKind.get(node.kind) ?? []
    list.push(node)
    membersByKind.set(node.kind, list)
  }

  const kept = new Set(nodes.filter((node) => modeOf(node) === "show").map((node) => node.id))
  const shownAncestor = (id: string) => {
    const seen = new Set([id])
    for (let up = sourceTree.parent.get(id); up !== undefined && !seen.has(up); up = sourceTree.parent.get(up)) {
      if (kept.has(up)) return up
      seen.add(up)
    }
    return null
  }

  // Hidden nodes stay in `nextNodes` (with no active edges) so they keep their
  // settled layout positions while `drawnIds` leaves them unpainted.
  const nextNodes: FoldNode[] = nodes.filter((node) => modeOf(node) !== "merge")
  const nextEdges: T[] = []
  const reached = new Set<string>()
  for (const edge of edges) {
    if (!kept.has(edge.from) || !kept.has(edge.to)) continue
    nextEdges.push(edge)
    if (!edge.unverifiedLegacyReplay) {
      if (sourceTree.parent.get(edge.to) === edge.from) reached.add(edge.to)
      if (sourceTree.parent.get(edge.from) === edge.to) reached.add(edge.from)
    }
  }
  // Switched-off subjects still count under their nearest shown source ancestor.
  const hiddenSubjects = new Map<string, number>()
  for (const node of nodes) {
    if (node.id === rootId || reached.has(node.id) || modeOf(node) === "merge") continue
    const ancestor = shownAncestor(node.id)
    if (ancestor === null) continue
    if (kept.has(node.id)) nextEdges.push(makeClassificationEdge(ancestor, node.id, `reparent:${ancestor}:${node.id}`))
    else hiddenSubjects.set(ancestor, (hiddenSubjects.get(ancestor) ?? 0) + 1)
  }

  const used = new Set(nodes.map((node) => node.id))
  const groups = new Map<string, string>()
  for (const [kind, members] of membersByKind) {
    const gid = claimGroupId(kind, used)
    groups.set(gid, kind)
    nextNodes.push({ id: gid, kind, group: members.length })
    nextEdges.push(makeClassificationEdge(rootId, gid, `group:${gid}`))
    for (const member of members) {
      nextNodes.push(member)
      nextEdges.push(makeClassificationEdge(gid, member.id, `member:${gid}:${member.id}`))
    }
  }
  const tree = subjectTree(nextNodes, nextEdges.filter((edge) => !edge.unverifiedLegacyReplay), rootId)
  const descendants = descendantCounts(tree, (id) => groups.has(id) ? 0 : 1, hiddenSubjects)
  return { nodes: nextNodes, edges: nextEdges, groups, tree, descendants }
}
