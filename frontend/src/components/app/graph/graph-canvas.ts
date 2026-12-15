import type { NodeObject } from "force-graph"
import type { Ring } from "../../../lib/graph/analysis"

export interface CanvasNode extends NodeObject {
  id: string
  label: string
  fullLabel?: string
  slot: number
  ring: Ring
  radius: number
  /** Set on a merged kind's node: how many subjects it stands for. */
  group?: number
  /** Kept in the layout for its settled position, but not painted. */
  hidden?: boolean
}

export interface CanvasLink {
  source: CanvasNode
  target: CanvasNode
  bend?: number
  retracted: boolean
  scope?: true
  unverifiedLegacyReplay?: boolean
}

export interface Palette {
  text: string
  muted: string
  background: string
  edge: string
  highlight: string
  /** Cross-branch relation lines revealed on hover; falls back to highlight. */
  relation?: string
  slot: (slot: number) => string
  /** Root glow rings use the root node's colour at these opacities. */
  rootRing?: (slot: number, alpha: number) => string
}

/** Mutable view state the draw callbacks read every frame. */
export interface DrawState {
  rootId?: string | null
  highlighted: Set<string>
  selected: string | null
  hovered: string | null
  /** Dash offset of the flowing ring; advances only while something is being analysed. */
  phase: number
  /** The branch under the pointer: the path to the root plus everything below
   *  it. While it is set it replaces the to-do highlight, so pointing at a
   *  subject always says something about that subject. */
  branch?: Set<string>
  /** Folded nodes, whose badge reads the count instead of the fold glyph. */
  folded?: ReadonlySet<string>
  /** Node id → how many nodes its badge quotes. */
  descendants?: ReadonlyMap<string, number>
  /** Palette slot → loaded icon, drawn white on the subject's colour. */
  icons?: ReadonlyMap<number, HTMLImageElement>
  /** Unmerged ties not present as edges on the current view (e.g. a merged
   *  member's real parent or child), drawn in the highlight colour on hover. */
  pathLinks?: readonly CanvasLink[]
  /** Cross-branch links revealed while hovering one of their endpoints. */
  relationLinks?: readonly CanvasLink[]
  /** When set, exactly these `source\ntarget` view edges light: a classification
   *  edge whose two ends happen to be lit is grouping, not a real tie. */
  litEdges?: ReadonlySet<string>
  /** The hovered node's neighbours outside its branch. They stay lit with the
   *  branch, but their own subtrees do not: a tie is not a descent. */
  relationEnds?: ReadonlySet<string>
}

/** Hovering a subject replaces what a focused to-do marks, and never adds to it:
 *  two overlapping emphases would say nothing about either. */
const emphasis = (state: DrawState) => (state.branch?.size ? state.branch : state.highlighted)

export const FONT_SIZE = 12
export const NODE_RADIUS = 9
const RING_SCALE = 1.35
export const BADGE_RADIUS = 7
const BADGE_GAP = 2
/** The hit circle closes the gap between outer ring and badge, so the pointer
 *  can slide from the node onto "−" without losing hover, yet clears the node. */
export const BADGE_HIT_RADIUS = BADGE_RADIUS + BADGE_GAP
/** Below this zoom the badge keeps a readable screen size instead of shrinking. */
const BADGE_MIN_ZOOM = 0.2
const DASH = [3, 3]
const RETRACTED_LINK_ALPHA = 0.4
const LABEL_CHARS = 22

export const truncateLabel = (label: string) => {
  const chars = Array.from(label)
  return chars.length > LABEL_CHARS ? `${chars.slice(0, LABEL_CHARS - 1).join("")}…` : label
}

/** A name on the canvas may take two lines before it is cut: file paths and
 *  Chinese titles lose their meaning when only the head survives. */
export const LABEL_MAX_WIDTH = 120
export const LABEL_MAX_LINES = 2

export function wrapLabel(ctx: CanvasRenderingContext2D, label: string, maxWidth = LABEL_MAX_WIDTH, maxLines = LABEL_MAX_LINES): string[] {
  if (ctx.measureText(label).width <= maxWidth) return [label]
  const lines: string[] = []
  let rest = Array.from(label)
  while (rest.length) {
    let count = 1
    while (count < rest.length && ctx.measureText(rest.slice(0, count + 1).join("")).width <= maxWidth) count++
    if (lines.length + 1 === maxLines && count < rest.length) {
      let tail = rest.join("")
      while (tail && ctx.measureText(`${tail}…`).width > maxWidth) tail = Array.from(tail).slice(0, -1).join("")
      lines.push(tail ? `${tail}…` : "…")
      return lines
    }
    lines.push(rest.slice(0, count).join(""))
    rest = rest.slice(count)
  }
  return lines
}

/** The ring is the analysis state: dashed while there is something left to do
 *  for the subject, flowing while it is being done, solid once settled. */
export function ringDash(ring: Ring): number[] {
  return ring === "settled" || ring === "retracted" ? [] : DASH
}

/** Where a subject's fold badge sits, in graph coordinates, on the lower-right
 *  diagonal beyond the outer ring — matching the EASM graph. */
export function badgeBox(node: CanvasNode, zoom: number) {
  const scale = Math.max(zoom || 1, BADGE_MIN_ZOOM)
  const radius = BADGE_RADIUS / scale
  const hitRadius = BADGE_HIT_RADIUS / scale
  const reach = (node.radius * RING_SCALE * scale + BADGE_GAP + BADGE_RADIUS) / scale / Math.SQRT2
  return {
    id: node.id,
    x: (node.x ?? 0) + reach,
    y: (node.y ?? 0) + reach,
    radius,
    hitRadius,
  }
}

/** What the badge says, or null when this node shows none. A folded branch
 *  always quotes its hidden count; an open branch reveals "−" only on hover. */
export function badgeLabel(node: CanvasNode, state: DrawState): string | null {
  const count = state.descendants?.get(node.id) ?? 0
  if (count < 1) return null
  if (state.folded?.has(node.id)) return count > 99 ? "99+" : `+${count}`
  return state.hovered === node.id ? "−" : null
}

/** The badge under a point, if any. Nodes are searched last-first so the one
 *  painted on top answers, as it does for the pointer. */
export function badgeAt(nodes: readonly CanvasNode[], x: number, y: number, zoom: number, state: DrawState): string | null {
  const counts = state.descendants
  if (!counts) return null
  for (let index = nodes.length - 1; index >= 0; index--) {
    const node = nodes[index]
    if (node.hidden || !(counts.get(node.id) ?? 0)) continue
    const box = badgeBox(node, zoom)
    if (Math.hypot(x - box.x, y - box.y) <= box.hitRadius) return node.id
  }
  return null
}

function drawBadge(node: CanvasNode, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette, color: string) {
  const label = badgeLabel(node, state)
  if (!label) return
  const scale = Math.max(zoom || 1, BADGE_MIN_ZOOM)
  const box = badgeBox(node, scale)
  const folded = state.folded?.has(node.id) === true
  ctx.save()
  ctx.beginPath(); ctx.arc(box.x, box.y, box.radius, 0, Math.PI * 2)
  if (folded) {
    ctx.fillStyle = color
    ctx.fill()
    ctx.fillStyle = palette.background
  } else {
    ctx.fillStyle = palette.background
    ctx.fill()
    ctx.strokeStyle = color
    ctx.lineWidth = Math.max(1, 1.4 / scale)
    ctx.stroke()
    ctx.fillStyle = color
  }
  const max = box.radius * 1.7
  let size = 10 / scale
  ctx.font = `600 ${size}px sans-serif`
  const width = ctx.measureText(label).width
  if (width > max) {
    size *= max / width
    ctx.font = `600 ${size}px sans-serif`
  }
  ctx.textAlign = "center"
  ctx.textBaseline = "middle"
  ctx.fillText(label, box.x, box.y)
  ctx.restore()
}

export function drawNode(node: CanvasNode, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  if (node.hidden) return
  const x = node.x ?? 0
  const y = node.y ?? 0
  const retracted = node.ring === "retracted"
  const marked = emphasis(state).has(node.id) || state.relationEnds?.has(node.id) === true
  const color = retracted ? palette.muted : palette.slot(node.slot)
  const isRoot = node.id === state.rootId
  ctx.save()
  if (retracted) ctx.globalAlpha = 0.45
  if (isRoot) {
    // Root glow and two concentric rings, matching the EASM graph.
    const ringColor = (alpha: number) => (retracted ? palette.muted : palette.rootRing?.(node.slot, alpha) ?? color)
    ctx.shadowColor = color
    ctx.shadowBlur = 10
    ctx.lineWidth = 2
    ctx.strokeStyle = ringColor(0.1)
    ctx.beginPath(); ctx.arc(x, y, (node.radius * 2.5) / 1.2, 0, Math.PI * 2); ctx.stroke()
    ctx.shadowBlur = 0
    ctx.strokeStyle = ringColor(0.4)
    ctx.beginPath(); ctx.arc(x, y, (node.radius * 2.5) / 1.5, 0, Math.PI * 2); ctx.stroke()
  } else if (!retracted && emphasis(state).size && !marked) {
    ctx.globalAlpha = 0.3
  }
  ctx.strokeStyle = marked || node.id === state.selected ? palette.highlight : color
  ctx.lineWidth = Math.max(2, 0.5 / zoom)
  ctx.setLineDash(ringDash(node.ring))
  ctx.lineDashOffset = node.ring === "doing" ? -state.phase : 0
  ctx.beginPath(); ctx.arc(x, y, node.radius * RING_SCALE, 0, Math.PI * 2); ctx.stroke()
  ctx.setLineDash([])
  ctx.fillStyle = color
  ctx.beginPath(); ctx.arc(x, y, node.radius, 0, Math.PI * 2); ctx.fill()
  // The icon is white artwork, so it only reads on the coloured disc; the ring
  // and the dimming above stay visible around it.
  const icon = state.icons?.get(node.slot)
  if (icon?.complete && icon.naturalWidth) {
    const width = node.radius * 1.15
    const height = width * (icon.naturalHeight || icon.naturalWidth) / icon.naturalWidth
    ctx.drawImage(icon, x - width / 2, y - height / 2, width, height)
  }
  drawBadge(node, ctx, zoom, state, palette, color)
  ctx.restore()
}

/** force-graph finds the node under the pointer by painting every node in a
 *  unique colour on a hidden canvas. It reuses nodeCanvasObject there unless
 *  told otherwise, which would paint the real palette and make nodes
 *  unclickable, so the hit area is painted separately — including the badge
 *  hit circle so sliding onto "−" keeps hover active. */
export function drawPointerArea(node: CanvasNode, color: string, ctx: CanvasRenderingContext2D, zoom = 1, state?: DrawState) {
  if (node.hidden) return
  ctx.fillStyle = color
  ctx.beginPath()
  ctx.arc(node.x ?? 0, node.y ?? 0, node.radius * RING_SCALE + 2, 0, Math.PI * 2)
  ctx.fill()
  if (state && (state.descendants?.get(node.id) ?? 0) > 0) {
    const box = badgeBox(node, zoom)
    ctx.beginPath()
    ctx.arc(box.x, box.y, box.hitRadius, 0, Math.PI * 2)
    ctx.fill()
  }
}

export function parallelLinkBends(links: readonly { id: string; from: string; to: string }[]): Map<string, number> {
  const pairs = new Map<string, typeof links[number][]>()
  for (const link of links) {
    const key = JSON.stringify(link.from < link.to ? [link.from, link.to] : [link.to, link.from])
    const siblings = pairs.get(key) ?? []
    siblings.push(link)
    pairs.set(key, siblings)
  }
  const bends = new Map<string, number>()
  for (const siblings of pairs.values()) {
    if (siblings.length < 2) continue
    const laneWidth = Math.min(46, 180 / (siblings.length - 1))
    siblings.forEach((link, i) => {
      const direction = link.from < link.to ? 1 : -1
      bends.set(link.id, (i - (siblings.length - 1) / 2) * laneWidth * direction)
    })
  }
  return bends
}

function linkCurve(link: CanvasLink, rootId?: string | null) {
  const { source: start, target: end } = link
  // A link with an unpainted end would point at nothing.
  if (start.hidden || end.hidden) return
  const { x: sx, y: sy } = start
  const { x: tx, y: ty } = end
  if (sx === undefined || sy === undefined || tx === undefined || ty === undefined) return
  const dx = tx - sx, dy = ty - sy
  const length = Math.hypot(dx, dy)
  const startGap = start.id === rootId ? 17 : NODE_RADIUS * 1.6
  const endGap = end.id === rootId ? 17 : NODE_RADIUS * 1.6
  if (!Number.isFinite(length) || length <= startGap + endGap) return
  const ux = dx / length, uy = dy / length
  const bend = link.bend ?? 0
  return {
    x1: sx + startGap * ux, y1: sy + startGap * uy,
    x2: tx - endGap * ux, y2: ty - endGap * uy,
    cx: (sx + tx) / 2 - bend * uy, cy: (sy + ty) / 2 + bend * ux,
  }
}

export function drawLink(link: CanvasLink, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  const curve = linkCurve(link, state.rootId)
  if (!curve) return
  const { x1, y1, x2, y2, cx, cy } = curve
  const unverified = link.unverifiedLegacyReplay
  const active = emphasis(state)
  const marked = !unverified && (state.litEdges
    ? state.litEdges.has(`${link.source.id}\n${link.target.id}`)
    : active.has(link.source.id) && active.has(link.target.id))
  ctx.save()
  if (link.retracted) ctx.globalAlpha = RETRACTED_LINK_ALPHA
  else if (unverified) ctx.globalAlpha = 0.65
  // Links outside the highlighted branch fade further than nodes do, matching EASM.
  else if (!link.scope && active.size && !marked) ctx.globalAlpha = 0.15
  ctx.strokeStyle = ctx.fillStyle = link.scope || unverified ? palette.muted : marked ? palette.highlight : palette.edge
  ctx.lineWidth = marked ? Math.max(2, 0.8 / zoom) : Math.max(1, 0.25 / zoom)
  // A scope line is undirected and visually distinct from a relationship arrow.
  ctx.setLineDash(link.scope ? [3, 2.25] : unverified ? [1.5, 3] : [])
  ctx.beginPath(); ctx.moveTo(x1, y1)
  if (link.bend) ctx.quadraticCurveTo(cx, cy, x2, y2)
  else ctx.lineTo(x2, y2)
  ctx.stroke()
  if (link.scope) {
    ctx.restore()
    return
  }
  ctx.setLineDash([])
  const angle = Math.atan2(y2 - cy, x2 - cx)
  const ax = x2 + 2 * Math.cos(angle)
  const ay = y2 + 2 * Math.sin(angle)
  ctx.beginPath()
  ctx.moveTo(ax, ay)
  ctx.lineTo(ax - 10 * Math.cos(angle) - 4 * Math.cos(angle - Math.PI / 2), ay - 10 * Math.sin(angle) - 4 * Math.sin(angle - Math.PI / 2))
  ctx.lineTo(ax - 10 * Math.cos(angle) - 4 * Math.cos(angle + Math.PI / 2), ay - 10 * Math.sin(angle) - 4 * Math.sin(angle + Math.PI / 2))
  ctx.closePath()
  ctx.fill()
  ctx.restore()
}

/** Hover-only overlay lines: unmerged real ties (`pathLinks`, gold) and
 *  cross-branch relations (`relationLinks`, primary), matching EASM. They are
 *  not force links, so they never move the layout. */
export function drawRelations(ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  drawOverlayLinks(ctx, zoom, state.pathLinks, palette.highlight, state.rootId)
  drawOverlayLinks(ctx, zoom, state.relationLinks, palette.relation ?? palette.highlight, state.rootId)
}

function drawOverlayLinks(
  ctx: CanvasRenderingContext2D,
  zoom: number,
  links: readonly CanvasLink[] | undefined,
  color: string,
  rootId?: string | null,
) {
  if (!links?.length) return
  const alpha = ctx.globalAlpha
  ctx.save()
  ctx.strokeStyle = ctx.fillStyle = color
  ctx.lineWidth = Math.max(2, 0.8 / zoom)
  for (const link of links) {
    const curve = linkCurve(link, rootId)
    if (!curve) continue
    const { x1, y1, x2, y2, cx, cy } = curve
    ctx.globalAlpha = link.retracted ? RETRACTED_LINK_ALPHA : alpha
    ctx.setLineDash(link.scope ? [3, 2.25] : link.unverifiedLegacyReplay ? [1.5, 3] : [])
    ctx.beginPath(); ctx.moveTo(x1, y1)
    if (link.bend) ctx.quadraticCurveTo(cx, cy, x2, y2)
    else ctx.lineTo(x2, y2)
    ctx.stroke()
    if (link.scope) continue
    ctx.setLineDash([])
    const angle = Math.atan2(y2 - cy, x2 - cx)
    const ax = x2 + 2 * Math.cos(angle)
    const ay = y2 + 2 * Math.sin(angle)
    ctx.beginPath()
    ctx.moveTo(ax, ay)
    ctx.lineTo(ax - 10 * Math.cos(angle) - 4 * Math.cos(angle - Math.PI / 2), ay - 10 * Math.sin(angle) - 4 * Math.sin(angle - Math.PI / 2))
    ctx.lineTo(ax - 10 * Math.cos(angle) - 4 * Math.cos(angle + Math.PI / 2), ay - 10 * Math.sin(angle) - 4 * Math.sin(angle + Math.PI / 2))
    ctx.closePath()
    ctx.fill()
  }
  ctx.restore()
}

type Bounds = { left: number; top: number; right: number; bottom: number }

type PositionedNode = CanvasNode & { x: number; y: number }

function isPositioned(node: CanvasNode): node is PositionedNode {
  return !node.hidden && Number.isFinite(node.x) && Number.isFinite(node.y)
}

function overlaps(box: Bounds, other: Bounds) {
  return box.left < other.right && box.right > other.left && box.top < other.bottom && box.bottom > other.top
}

export function drawLabels(ctx: CanvasRenderingContext2D, zoom: number, nodes: readonly CanvasNode[], viewport: Bounds, state: DrawState, palette: Palette, expanded: boolean) {
  const visible = nodes.filter((node): node is PositionedNode =>
    isPositioned(node) &&
    node.x >= viewport.left && node.x <= viewport.right && node.y >= viewport.top && node.y <= viewport.bottom)
  const showAll = visible.length <= (expanded ? 30 : 8)
  if (!showAll && !state.hovered && !state.selected) return
  const priority = (node: PositionedNode) => node.id === state.hovered ? 2 : node.id === state.selected ? 1 : 0
  const candidates = visible.filter(node => node.label && (showAll || priority(node)))
  const occupied: Bounds[] = []
  const reserve = (x: number, y: number, radius: number) => {
    const box = { left: x - radius, right: x + radius, top: y - radius, bottom: y + radius }
    if (!overlaps(box, viewport)) return false
    occupied.push(box)
    return true
  }
  for (const node of nodes) {
    if (!isPositioned(node)) continue
    const ringVisible = reserve(node.x, node.y, node.radius * (node.id === state.rootId ? 2.1 : RING_SCALE))
    let badgeVisible = false
    if (badgeLabel(node, state)) {
      const badge = badgeBox(node, zoom)
      badgeVisible = reserve(badge.x, badge.y, badge.radius)
    }
    if (node.id === state.hovered && node.label && (ringVisible || badgeVisible) && !visible.includes(node)) {
      candidates.push(node)
    }
  }
  for (const node of candidates.sort((first, second) => priority(second) - priority(first))) {
    drawLabel(ctx, zoom, node, viewport, state, palette, occupied, expanded)
  }
}

function drawLabel(ctx: CanvasRenderingContext2D, zoom: number, node: PositionedNode, viewport: Bounds, state: DrawState, palette: Palette, occupied: Bounds[], expanded: boolean) {
  const { x, y } = node

  ctx.save()
  ctx.textAlign = "center"
  ctx.textBaseline = "top"
  ctx.lineJoin = "round"
  const labelScale = Math.max(1, 1 / zoom)
  const font = FONT_SIZE * labelScale
  const lineHeight = font * 1.35
  const padding = 2 / zoom
  ctx.font = `${node.id === state.rootId ? 600 : 400} ${font}px sans-serif`
  ctx.strokeStyle = palette.background
  ctx.lineWidth = 3 / zoom
  ctx.fillStyle = palette.text
  const lines = expanded
    ? wrapLabel(ctx, node.label, LABEL_MAX_WIDTH * labelScale)
    : wrapLabel(ctx, node.label, 8 * font, 1)
  const halfWidth = Math.max(...lines.map((line) => ctx.measureText(line).width)) / 2 + padding
  if (halfWidth * 2 > viewport.right - viewport.left) {
    ctx.restore()
    return
  }
  const height = lineHeight * lines.length
  const center = Math.min(viewport.right - halfWidth, Math.max(viewport.left + halfWidth, x))
  const gap = node.radius * 2.1 + 5 / zoom
  const positions = [
    [center, y + gap], [center, y - gap - height],
    [x + gap + halfWidth, y - height / 2], [x - gap - halfWidth, y - height / 2],
  ]
  for (const [middle, top] of positions) {
    const box = { left: middle - halfWidth, right: middle + halfWidth, top: top - padding, bottom: top + height + padding }
    if (box.left < viewport.left || box.right > viewport.right || box.top < viewport.top || box.bottom > viewport.bottom) continue
    if (occupied.some(other => overlaps(box, other))) continue
    occupied.push(box)
    lines.forEach((line, index) => {
      ctx.strokeText(line, middle, top + index * lineHeight)
      ctx.fillText(line, middle, top + index * lineHeight)
    })
    break
  }
  ctx.restore()
}
