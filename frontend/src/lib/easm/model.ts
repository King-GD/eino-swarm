import type { EasmText } from "./messages"
import type { DisplayKind, EasmBasis, EasmComponent, EasmEdge, EasmNode, EasmResult, FeatureKind, TagType } from "./types"

/** One drawable cross-branch link. Several types between the same pair draw as
 *  one line, solid when any of them is confirmed. */
export interface RelationLink {
  source: string
  target: string
  confirmed: boolean
}

/** Card feature groups, in the reference order; asset cards also list domains. */
export const FEATURE_GROUPS: (FeatureKind | "domain")[] = ["cert", "org", "asn", "icon_hash", "domain", "ipc", "fid", "icp", "mx", "vuln", "url", "person", "address", "other"]
const TAG_ORDER: TagType[] = ["hot", "kev", "cve"]

export const displayKind = (node: EasmNode): DisplayKind =>
  node.kind === "feature" ? node.featureKind ?? "org" : node.kind

export const kindLabel = (kind: DisplayKind, text: EasmText): string => text.kinds[kind]

/** Display the confirmed subject's source tree without rewriting saved clues. */
export function projectEasmResult(result: EasmResult): EasmResult {
  const root = result.nodes.find((node) => node.kind === "root")
  if (!root) return result

  const candidates = new Set<string>()
  const serials = new Set<string>()
  for (const node of result.nodes) {
    const savedSerial = node.detail?.serial
    const serial = displayKind(node) === "cert" && typeof savedSerial === "string" ? savedSerial.trim() : ""
    // Older portraits could save one node per issuer for the same serial.
    // Node order is discovery order, so only the first keeps its source link.
    if (serial && serials.has(serial)) continue
    if (serial) serials.add(serial)
    candidates.add(node.id)
  }
  const children = new Map<string, string[]>()
  for (const { source, target } of result.edges) {
    if (!candidates.has(source) || !candidates.has(target)) continue
    const targets = children.get(source) ?? []
    targets.push(target)
    children.set(source, targets)
  }

  const reachable = new Set<string>()
  const pending = [root.id]
  while (pending.length) {
    const id = pending.pop()!
    if (reachable.has(id)) continue
    reachable.add(id)
    for (const child of children.get(id) ?? []) pending.push(child)
  }

  if (reachable.size === result.nodes.length) return result
  return {
    ...result,
    nodes: result.nodes.filter((node) => reachable.has(node.id)),
    edges: result.edges.filter((edge) => reachable.has(edge.source) && reachable.has(edge.target)),
  }
}

const GROUP_NODE = Symbol("EASM group node")

/** A saved ID can use any prefix. Group identity belongs to the drawn graph. */
export function groupKind(node: EasmNode): DisplayKind | undefined {
  return GROUP_NODE in node ? displayKind(node) : undefined
}

export function groupId(kind: DisplayKind, savedNodeIds?: ReadonlySet<string>): string {
  const base = `group:${kind}`
  let id = base
  for (let suffix = 1; savedNodeIds?.has(id); suffix++) id = `${base}:${suffix}`
  return id
}

/** How one node type is drawn: as itself, merged into a group node, or not at all. */
export type KindMode = "show" | "group" | "hide"

/** The view's per-type choice. `fallback` covers every type without its own
 *  entry, so "merge all" also merges a type that arrives in a later batch.
 *  `mergedWhenHidden` holds the hidden types that were merged when hidden:
 *  hiding only decides whether a type is drawn, so showing it again must not
 *  drop the user's merge. */
export interface KindModes {
  fallback: KindMode
  byKind: ReadonlyMap<DisplayKind, KindMode>
  mergedWhenHidden?: ReadonlySet<DisplayKind>
}

export const SHOW_ALL_KINDS: KindModes = { fallback: "show", byKind: new Map() }

/** The target is the graph's anchor; it can be neither merged nor hidden. */
export const kindMode = (modes: KindModes, kind: DisplayKind): KindMode =>
  kind === "root" ? "show" : modes.byKind.get(kind) ?? modes.fallback

/** The same choice with one type changed; an entry equal to the fallback is dropped.
 *  Any mode but `hide` is a fresh choice, so it forgets the merge kept while hidden. */
export function withKindMode(modes: KindModes, kind: DisplayKind, mode: KindMode): KindModes {
  const byKind = new Map(modes.byKind)
  if (mode === modes.fallback) byKind.delete(kind)
  else byKind.set(kind, mode)
  const mergedWhenHidden = new Set(modes.mergedWhenHidden)
  if (mode !== "hide") mergedWhenHidden.delete(kind)
  return { fallback: modes.fallback, byKind, mergedWhenHidden }
}

/** Hide a drawn type, remembering a merge; show a hidden one as it was before. */
export function toggleKindHidden(modes: KindModes, kind: DisplayKind): KindModes {
  const mode = kindMode(modes, kind)
  if (mode === "hide") return withKindMode(modes, kind, modes.mergedWhenHidden?.has(kind) ? "group" : "show")
  const next = withKindMode(modes, kind, "hide")
  return mode === "group" ? { ...next, mergedWhenHidden: new Set(next.mergedWhenHidden).add(kind) } : next
}

/** Merge a shown type or unmerge a merged one. A hidden type has nothing to merge. */
export function toggleKindMerged(modes: KindModes, kind: DisplayKind): KindModes {
  const mode = kindMode(modes, kind)
  if (mode === "hide") return modes
  return withKindMode(modes, kind, mode === "group" ? "show" : "group")
}

const hiddenKinds = (modes: KindModes) => [...modes.byKind].filter(([, mode]) => mode === "hide").map(([kind]) => kind)

/** "Merge all types" keeps the types the user hid hidden; they come back merged
 *  like the rest when shown again. */
export function mergeAllKinds(modes: KindModes): KindModes {
  const hidden = hiddenKinds(modes)
  return { fallback: "group", byKind: new Map(hidden.map((kind) => [kind, "hide"])), mergedWhenHidden: new Set(hidden) }
}

/** Undo "merge all types": every drawn type is shown, hidden types stay hidden
 *  and come back unmerged. */
export function unmergeAllKinds(modes: KindModes): KindModes {
  return { fallback: "show", byKind: new Map(hiddenKinds(modes).map((kind) => [kind, "hide"])), mergedWhenHidden: new Set() }
}

/** Whether every type still drawn is merged, which is when the Layers button reads as on. */
export function allKindsMerged(modes: KindModes, kinds: readonly DisplayKind[]): boolean {
  const drawn = kinds.filter((kind) => kindMode(modes, kind) !== "hide")
  return drawn.length > 0 && drawn.every((kind) => kindMode(modes, kind) === "group")
}

/** Every type in the result except the target, in first-appearance order. */
export function resultKinds(nodes: EasmNode[]): DisplayKind[] {
  return [...new Set(nodes.filter((node) => node.kind !== "root").map(displayKind))]
}

export function kindCounts(nodes: EasmNode[]): Map<DisplayKind, number> {
  const counts = new Map<DisplayKind, number>()
  for (const node of nodes) if (node.kind !== "root") counts.set(displayKind(node), (counts.get(displayKind(node)) ?? 0) + 1)
  return counts
}

/** The graph as the per-type choice draws it. A merged type hangs under one
 *  group node tied to the target; its members keep only that group edge, since
 *  grouping is a classification. A hidden type is left out. A shown node whose
 *  first parent was merged or hidden hangs from its nearest shown ancestor
 *  instead, so taking a type away never takes the clues found through it, and
 *  folding a group leaves them drawn. */
export function applyKindModes(result: EasmResult, modes: KindModes, label: (kind: DisplayKind) => string, savedNodeIds?: ReadonlySet<string>): EasmResult {
  const root = result.nodes.find((node) => node.kind === "root")
  if (!root || (modes.fallback === "show" && [...modes.byKind.values()].every((mode) => mode === "show"))) return result
  const modeOf = (node: EasmNode) => node.id === root.id ? "show" : kindMode(modes, displayKind(node))
  const kept = new Set(result.nodes.filter((node) => modeOf(node) === "show").map((node) => node.id))
  // The edge that first reached each node, as primaryTree chooses it.
  const firstEdge = new Map<string, EasmEdge>()
  for (const edge of result.edges) if (edge.source !== edge.target && !firstEdge.has(edge.target)) firstEdge.set(edge.target, edge)
  const shownAncestor = (id: string) => {
    const seen = new Set([id])
    for (let up = firstEdge.get(id)?.source; up !== undefined && !seen.has(up); up = firstEdge.get(up)?.source) {
      if (kept.has(up)) return up
      seen.add(up)
    }
    return root.id
  }

  const nodes = result.nodes.filter((node) => kept.has(node.id))
  const edges: EasmEdge[] = []
  const reached = new Set<string>()
  for (const edge of result.edges) {
    if (!kept.has(edge.source) || !kept.has(edge.target)) continue
    edges.push(edge)
    if (edge.source !== edge.target) reached.add(edge.target)
  }
  for (const node of nodes) {
    const first = firstEdge.get(node.id)
    if (node.id === root.id || !first || reached.has(node.id)) continue
    const edge: EasmEdge = { source: shownAncestor(node.id), target: node.id }
    if (first.confirmed !== undefined) edge.confirmed = first.confirmed
    edges.push(edge)
  }

  const members = new Map<DisplayKind, EasmNode[]>()
  for (const node of result.nodes) {
    if (modeOf(node) !== "group") continue
    const kind = displayKind(node)
    const list = members.get(kind) ?? []
    list.push(node)
    members.set(kind, list)
  }
  const reservedIds = savedNodeIds ?? new Set(result.nodes.map((node) => node.id))
  for (const [kind, list] of members) {
    const id = groupId(kind, reservedIds)
    const group = { id, kind: list[0].kind, featureKind: list[0].featureKind, label: label(kind), [GROUP_NODE]: true }
    nodes.push(group)
    edges.push({ source: root.id, target: id, confirmed: true })
    for (const member of list) {
      nodes.push(member)
      edges.push({ source: id, target: member.id, confirmed: true })
    }
  }
  return { ...result, nodes, edges }
}

/** "Merge all types": every node of one kind under a single group tied to the root. */
export function foldByKind(result: EasmResult, label: (kind: DisplayKind) => string): EasmResult {
  return applyKindModes(result, { fallback: "group", byKind: new Map() }, label)
}

/** The tree the canvas shrinks with: every node hangs under the first clue that
 *  introduced it. Later observations stay as evidence, not as a second parent. */
export interface EasmTree {
  parent: Map<string, string>
  children: Map<string, string[]>
}

export function primaryTree(edges: EasmEdge[]): EasmTree {
  const parent = new Map<string, string>()
  const children = new Map<string, string[]>()
  for (const { source, target } of edges) {
    if (source === target || parent.has(target)) continue
    parent.set(target, source)
    const list = children.get(source) ?? []
    list.push(target)
    children.set(source, list)
  }
  return { parent, children }
}

/** Everything a collapsed node stands for. Hidden nodes keep their settled
 *  positions, so expanding again returns the branch where the user left it. */
export function collapsedHidden(tree: EasmTree, collapsed: ReadonlySet<string>): Set<string> {
  const hidden = new Set<string>()
  for (const id of collapsed) {
    const pending = [...(tree.children.get(id) ?? [])]
    while (pending.length) {
      const child = pending.pop()!
      // A cycle can walk back to the node this fold starts from; it stays drawn.
      if (child === id || hidden.has(child)) continue
      hidden.add(child)
      // Its own walk hides the subtree, but the node itself still disappears
      // under the collapsed ancestor: folding the root must fold every group.
      if (collapsed.has(child)) continue
      pending.push(...(tree.children.get(child) ?? []))
    }
  }
  return hidden
}

/** The branch a hovered node stands on: its first-reach path back to the
 *  root and everything below it. Cycles cannot loop the walk. */
export function branchIds(tree: EasmTree, id: string | null): Set<string> {
  if (!id) return new Set()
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

/** The nodes to light while one is hovered. The root stops at its first level:
 *  lighting every leaf under it says no more than the whole graph already does. */
export function hoverIds(tree: EasmTree, id: string | null, rootId: string | null): Set<string> {
  if (!id) return new Set()
  if (id !== rootId) return branchIds(tree, id)
  return new Set([id, ...(tree.children.get(id) ?? [])])
}

/** Node id → how many nodes its badge quotes. Cycles cannot inflate a count. */
export function descendantCounts(tree: EasmTree): Map<string, number> {
  const counts = new Map<string, number>()
  const remaining = new Map<string, number>()
  for (const [id, children] of tree.children) {
    counts.set(id, 0)
    if (children.length) remaining.set(id, children.length)
  }

  // Each node has one first-source parent. Once its children are counted, pass
  // the size of its subtree up exactly once, starting with the leaves.
  const ready = [...tree.parent.keys()].filter((id) => !remaining.has(id))
  while (ready.length) {
    const id = ready.pop()!
    const parent = tree.parent.get(id)
    if (parent === undefined) continue
    counts.set(parent, counts.get(parent)! + (counts.get(id) ?? 0) + 1)
    const left = remaining.get(parent)! - 1
    if (left) remaining.set(parent, left)
    else {
      remaining.delete(parent)
      ready.push(parent)
    }
  }

  // Only cycles remain. Each member can reach the other members and all the
  // branches already counted for them, but its own badge excludes itself.
  for (const start of remaining.keys()) {
    const cycle: string[] = []
    let size = 0
    for (let id: string | undefined = start; id !== undefined && remaining.delete(id); id = tree.parent.get(id)) {
      cycle.push(id)
      size += counts.get(id)! + 1
    }
    for (const id of cycle) counts.set(id, size - 1)
  }
  return counts
}

/** Precomputed lookups the graph, card and search share. */
export interface EasmIndex {
  byId: Map<string, EasmNode>
  rootId: string | null
  degree: Map<string, number>
  /** Feature id → the non-feature nodes it connects. */
  members: Map<string, string[]>
  related: Map<string, Set<string>>
  filingDomains: Map<string, Set<string>>
  confirmedLinks: Map<string, Set<string>>
  children: Map<string, EasmNode[]>
  tree: EasmTree
  /** Node id → descendants behind its collapse badge. */
  descendants: Map<string, number>
  /** Root first, then each kind in first-appearance order. */
  legend: DisplayKind[]
  /** Node id → the cross-branch links it takes part in, either end. */
  relations: Map<string, RelationLink[]>
}

// Saved IDs can contain separators, so encode a tuple rather than joining IDs.
const undirectedPair = (a: string, b: string) => JSON.stringify(a < b ? [a, b] : [b, a])

/** Relations the graph can draw: both ends on this view, neither the target
 *  (everything already hangs from it), and not repeating a drawn edge.
 *  Keep the first confirmed direction for a pair, or the first pending one. */
export function relationLinks(result: EasmResult, byId: ReadonlyMap<string, EasmNode>, rootId: string | null): Map<string, RelationLink[]> {
  const byNode = new Map<string, RelationLink[]>()
  if (!result.relations?.length) return byNode
  const drawn = new Set(result.edges.map((edge) => undirectedPair(edge.source, edge.target)))
  const links = new Map<string, RelationLink>()
  for (const relation of result.relations) {
    const { source, target } = relation ?? {}
    if (typeof source !== "string" || typeof target !== "string" || source === target || !byId.has(source) || !byId.has(target)) continue
    const key = undirectedPair(source, target)
    if (source === rootId || target === rootId || drawn.has(key)) continue
    const known = links.get(key)
    if (!known || (!known.confirmed && relation.confirmed === true)) links.set(key, { source, target, confirmed: relation.confirmed === true })
  }
  for (const link of links.values()) {
    for (const id of [link.source, link.target]) {
      const adjacent = byNode.get(id) ?? []
      adjacent.push(link)
      byNode.set(id, adjacent)
    }
  }
  return byNode
}

/** The links to draw while one node is hovered: only that node's own, so a hover
 *  never lights half the graph, and none from the target. A link whose other
 *  end is hidden, merged away or collapsed is not drawn. */
export function hoverRelations(index: Pick<EasmIndex, "relations" | "rootId">, id: string | null, drawn: ReadonlySet<string>): RelationLink[] {
  if (!id || id === index.rootId) return []
  return (index.relations.get(id) ?? []).filter((link) => drawn.has(link.source) && drawn.has(link.target))
}

/** A line a hover or pin draws over the frame: a tie from the unmerged graph,
 *  or a cross-branch relation when `relation` is set. */
export interface RelatedLink { source: string; target: string; confirmed: boolean; relation: boolean }

/** What one node is tied to in the unmerged graph: its first-reach path to the
 *  target, every node it shares an edge with, and its cross-branch relations.
 *  Merging a type only regroups its nodes, so these ties must outlive the view.
 *  Hover also lights descendants that are already drawn. Omit drawn nodes
 *  when deciding which direct ties to reveal through a fold.
 *  Null for the target and for nodes the unmerged graph lacks (group nodes):
 *  the view's own tree answers for those. */
export function relatedTo(source: EasmIndex, edges: readonly EasmEdge[], id: string | null, drawn?: ReadonlySet<string>): { ids: Set<string>; links: RelatedLink[] } | null {
  if (!id || id === source.rootId || !source.byId.has(id)) return null
  const ids = new Set([id])
  const links: RelatedLink[] = []
  const seen = new Set<string>()
  const add = (from: string, to: string, confirmed: boolean, relation: boolean) => {
    const pair = undirectedPair(from, to)
    if (seen.has(pair)) return
    seen.add(pair)
    ids.add(from)
    ids.add(to)
    links.push({ source: from, target: to, confirmed, relation })
  }
  let child = id
  let up = source.tree.parent.get(id)
  while (up !== undefined && !ids.has(up)) {
    add(up, child, source.confirmedLinks.get(up)?.has(child) === true, false)
    child = up
    up = source.tree.parent.get(up)
  }
  for (const edge of edges) {
    if (edge.source === edge.target || (edge.source !== id && edge.target !== id)) continue
    if (source.byId.has(edge.source) && source.byId.has(edge.target)) add(edge.source, edge.target, edge.confirmed === true, false)
  }
  for (const link of source.relations.get(id) ?? []) add(link.source, link.target, link.confirmed, true)
  if (drawn) {
    for (const descendant of branchIds(source.tree, id)) {
      if (!drawn.has(descendant)) continue
      ids.add(descendant)
      const parent = source.tree.parent.get(descendant)
      if (parent !== undefined && drawn.has(parent)) {
        add(parent, descendant, source.confirmedLinks.get(parent)?.has(descendant) === true, false)
      }
    }
  }
  return { ids, links }
}

export function indexResult(result: EasmResult): EasmIndex {
  const byId = new Map(result.nodes.map((node) => [node.id, node]))
  const degree = new Map(result.nodes.map((node) => [node.id, 0]))
  const members = new Map<string, string[]>()
  const related = new Map<string, Set<string>>()
  const filingDomains = new Map<string, Set<string>>()
  const confirmedLinks = new Map<string, Set<string>>()
  const children = new Map<string, EasmNode[]>()
  for (const edge of result.edges) {
    degree.set(edge.source, (degree.get(edge.source) ?? 0) + 1)
    degree.set(edge.target, (degree.get(edge.target) ?? 0) + 1)
    const child = byId.get(edge.target)
    if (child && edge.source !== edge.target && byId.has(edge.source)) {
      const directChildren = children.get(edge.source) ?? []
      directChildren.push(child)
      children.set(edge.source, directChildren)
    }
    for (const [a, b] of [[edge.source, edge.target], [edge.target, edge.source]]) {
      if (a !== b && byId.has(a) && byId.has(b)) {
        const neighbors = related.get(a) ?? new Set<string>()
        neighbors.add(b)
        related.set(a, neighbors)
      }
      if (edge.confirmed === true && a !== b && byId.has(a) && byId.has(b)) {
        const links = confirmedLinks.get(a) ?? new Set<string>()
        links.add(b)
        confirmedLinks.set(a, links)
      }
      if (byId.get(a)?.kind !== "feature" || byId.get(b)?.kind === "feature" || !byId.has(b)) continue
      const list = members.get(a) ?? []
      if (!list.includes(b)) list.push(b)
      members.set(a, list)
      const feature = byId.get(a)?.featureKind
      if (byId.get(b)?.kind !== "domain") continue
      if (feature === "icp" && a === edge.source && edge.confirmed === true) {
        const domains = filingDomains.get(a) ?? new Set()
        domains.add(b)
        filingDomains.set(a, domains)
      }
    }
  }
  const kinds = [...new Set(result.nodes.map(displayKind))]
  const legend = kinds.includes("root") ? ["root" as DisplayKind, ...kinds.filter((k) => k !== "root")] : kinds
  const tree = primaryTree(result.edges)
  return {
    byId, rootId: result.nodes.find((node) => node.kind === "root")?.id ?? null, degree, members, related,
    filingDomains, confirmedLinks, children, tree, descendants: descendantCounts(tree), legend,
    relations: relationLinks(result, byId, result.nodes.find((node) => node.kind === "root")?.id ?? null),
  }
}

/** Show the target while results arrive. Other nodes need a visible neighbour. */
export function visibleIds(nodes: EasmNode[], edges: EasmEdge[], hidden?: ReadonlySet<DisplayKind>): Set<string> {
  const candidates = new Set<string>()
  const connected = new Set<string>()
  for (const node of nodes) {
    if (hidden?.has(displayKind(node))) continue
    candidates.add(node.id)
    if (node.kind === "root") connected.add(node.id)
  }
  for (const edge of edges) {
    if (edge.source !== edge.target && candidates.has(edge.source) && candidates.has(edge.target)) {
      connected.add(edge.source)
      connected.add(edge.target)
    }
  }
  return connected
}

/** The path from the selected node back to the root plus its direct children. */
export function highlightIds(edges: EasmEdge[], id: string | null): Set<string> {
  if (!id) return new Set()
  const parents = new Map<string, string[]>()
  for (const edge of edges) parents.set(edge.target, [...(parents.get(edge.target) ?? []), edge.source])
  const highlighted = new Set<string>()
  const pending = [id]
  while (pending.length) {
    const current = pending.pop()!
    if (highlighted.has(current)) continue
    highlighted.add(current)
    pending.push(...(parents.get(current) ?? []))
  }
  for (const edge of edges) if (edge.source === id) highlighted.add(edge.target)
  return highlighted
}

/** Depth-first order from the root. The force layout seeds positions in node
 *  order, so this keeps branches together the way the reference graph does. */
export function layoutOrder(nodes: EasmNode[], edges: EasmEdge[], rootId: string | null) {
  const drawable = visibleIds(nodes, edges)
  const byId = new Map(nodes.filter((node) => drawable.has(node.id)).map((node) => [node.id, node]))
  const children = new Map<string, EasmEdge[]>()
  for (const edge of edges) {
    if (edge.source !== edge.target && byId.has(edge.source) && byId.has(edge.target)) {
      children.set(edge.source, [...(children.get(edge.source) ?? []), edge])
    }
  }
  const visited = new Set<string>()
  const orderedNodes: EasmNode[] = []
  const orderedEdges: EasmEdge[] = []
  const visit = (start: string) => {
    const stack = [start]
    while (stack.length) {
      const id = stack.pop()!
      if (visited.has(id) || !byId.has(id)) continue
      visited.add(id)
      orderedNodes.push(byId.get(id)!)
      const next = children.get(id) ?? []
      orderedEdges.push(...next)
      for (let i = next.length - 1; i >= 0; i--) stack.push(next[i].target)
    }
  }
  if (rootId) visit(rootId)
  for (const id of byId.keys()) visit(id)
  return { nodes: orderedNodes, edges: orderedEdges }
}

/** Disc radius in graph units; IP count grows a node, capped like the reference. */
export function nodeRadius(ipCount?: number) {
  const ips = Number.isFinite(ipCount) && (ipCount as number) >= 0 ? (ipCount as number) : 0
  return Math.min(20 + Math.sqrt(ips / 100), 50) / 2.5
}

/** Short canvas label. Certificates and ICP numbers are long identifiers, so
 *  the graph shows their tail and the card shows them in full. */
export function graphLabel(node: EasmNode, text: EasmText) {
  if (groupKind(node)) return node.label
  if (node.featureKind === "cert") return text.certificateLabel((node.detail?.serial || node.label).slice(-6))
  if (node.featureKind === "icp") return `ICP · …${node.label.slice(-7)}`
  return node.label
}

/** Wrap at a fixed pixel width, character by character (CJK has no spaces). */
export function wrapLabel(text: string, width: (s: string) => number, max: number): string[] {
  const lines = [""]
  for (const char of text) {
    const last = lines[lines.length - 1]
    if (last && width(last + char) > max) lines.push(char)
    else lines[lines.length - 1] = last + char
  }
  return lines
}

export function searchNodes(nodes: EasmNode[], query: string, visible: ReadonlySet<string>) {
  const q = query.trim().toLowerCase()
  if (!q) return []
  return nodes.filter((node) => visible.has(node.id) && `${node.label} ${node.detail?.serial ?? ""}`.toLowerCase().includes(q))
}

export function summaryStats(summary: EasmResult["summary"], text: EasmText): [number, string][] {
  const rows: [number | undefined, string][] = [[summary?.clues, text.stats.clues], [summary?.fofa_assets, text.stats.fofa_assets], [summary?.fofa_ips, text.stats.fofa_ips]]
  return rows.filter((row): row is [number, string] => Number.isFinite(row[0]))
}

export interface ComponentRow extends EasmComponent {
  tags: NonNullable<EasmComponent["tags"]>
}

/** Tagged components first (hot > KEV > CVE), then by count, then name. */
export function sortComponents(components: EasmComponent[]): ComponentRow[] {
  const rank = (row: ComponentRow) => Math.min(3, ...row.tags.map((tag) => TAG_ORDER.indexOf(tag.type)))
  return components
    .map((component) => ({ ...component, tags: [...(component.tags ?? [])].sort((a, b) => TAG_ORDER.indexOf(a.type) - TAG_ORDER.indexOf(b.type)) }))
    .sort((a, b) => rank(a) - rank(b) || b.count - a.count || a.name.localeCompare(b.name, "zh-CN"))
}

/** Trending days: the stated count, else the distinct evidence dates. */
export function hotDays(row: ComponentRow) {
  const hot = row.tags.find((tag) => tag.type === "hot")
  if (!hot) return null
  return Number.isInteger(row.hot_days) ? (row.hot_days as number) : new Set((hot.evidence ?? []).map((e) => e.date).filter(Boolean)).size
}

export function validity(text: EasmText, notBefore?: string, notAfter?: string) {
  return notBefore && notAfter ? text.validity(notBefore.slice(0, 10), notAfter.slice(0, 10)) : ""
}

export const isSafeLink = (url?: string) => {
  try { return !!url && new URL(url).protocol === "https:" } catch { return false }
}


/** One line of saved evidence. The producer stores only structured fields;
 *  the record name in `via` is shown as the source returned it. */
export function basisText(basis: EasmBasis, text: EasmText) {
  return text.basis(text.basisSources[basis.source] ?? basis.source, basis.via, basis.date?.slice(0, 10))
}
