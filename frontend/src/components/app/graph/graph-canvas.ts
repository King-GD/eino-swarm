import type { NodeObject } from "force-graph"
import type { Ring } from "../../../lib/graph/analysis"

export interface CanvasNode extends NodeObject {
  id: string
  label: string
  slot: number
  ring: Ring
  radius: number
  scope?: true
  /** Set on a merged kind's node: how many subjects it stands for. */
  group?: number
  /** Kept in the layout for its settled position, but not painted. */
  hidden?: boolean
}

export interface CanvasLink {
  source: CanvasNode
  target: CanvasNode
  label?: string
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
  slot: (slot: number) => string
}

/** Mutable view state the draw callbacks read every frame. */
export interface DrawState {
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
const BADGE_RADIUS = 7
/** Below this zoom the badge keeps a readable screen size instead of shrinking. */
const BADGE_MIN_ZOOM = 0.2
const DASH = [3, 3]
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

/** Where a subject's fold badge sits, in graph coordinates. It clears the disc
 *  on purpose: force-graph hit-tests the disc, so a badge inside it would toggle
 *  the fold and select the subject with one click. */
export function badgeBox(node: CanvasNode, zoom: number) {
  const scale = 1 / Math.max(zoom, BADGE_MIN_ZOOM)
  const radius = BADGE_RADIUS * scale
  const distance = node.radius * RING_SCALE + 3 * scale + radius
  const angle = -Math.PI / 4
  return {
    id: node.id,
    x: (node.x ?? 0) + Math.cos(angle) * distance,
    y: (node.y ?? 0) + Math.sin(angle) * distance,
    radius,
  }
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
    if (Math.hypot(x - box.x, y - box.y) <= box.radius) return node.id
  }
  return null
}

function drawBadge(node: CanvasNode, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  const count = state.descendants?.get(node.id) ?? 0
  if (!count) return
  const folded = state.folded?.has(node.id) === true
  const box = badgeBox(node, zoom)
  ctx.save()
  // An open branch keeps a quiet glyph so the fold is still reachable without a
  // pointer (a phone has no hover); the count and the hovered badge are solid.
  if (!folded && node.id !== state.hovered && node.id !== state.selected) ctx.globalAlpha *= 0.55
  ctx.beginPath(); ctx.arc(box.x, box.y, box.radius, 0, Math.PI * 2)
  ctx.fillStyle = palette.background
  ctx.fill()
  ctx.strokeStyle = palette.edge
  ctx.lineWidth = Math.max(1, 0.4 / zoom)
  ctx.stroke()
  ctx.fillStyle = folded || node.id === state.hovered ? palette.text : palette.muted
  ctx.font = `${box.radius * 1.15}px sans-serif`
  ctx.textAlign = "center"
  ctx.textBaseline = "middle"
  ctx.fillText(folded ? `+${count}` : "−", box.x, box.y)
  ctx.restore()
}

export function drawNode(node: CanvasNode, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  if (node.hidden) return
  const x = node.x ?? 0
  const y = node.y ?? 0
  if (node.scope) {
    const size = node.radius * RING_SCALE
    ctx.save()
    // Two quiet rings and a glow, as the reference graph marks its root: the
    // picture reads from this node before any subject does.
    ctx.strokeStyle = palette.slot(node.slot)
    ctx.lineWidth = Math.max(1.5, 0.4 / zoom)
    ctx.globalAlpha = 0.25
    ctx.beginPath(); ctx.arc(x, y, size * 2.1, 0, Math.PI * 2); ctx.stroke()
    ctx.globalAlpha = 0.45
    ctx.beginPath(); ctx.arc(x, y, size * 1.55, 0, Math.PI * 2); ctx.stroke()
    ctx.globalAlpha = 1
    ctx.shadowColor = palette.slot(node.slot)
    ctx.shadowBlur = 10
    ctx.strokeStyle = palette.muted
    ctx.fillStyle = palette.background
    ctx.lineWidth = Math.max(2, 0.5 / zoom)
    ctx.beginPath()
    ctx.moveTo(x, y - size)
    ctx.lineTo(x + size, y)
    ctx.lineTo(x, y + size)
    ctx.lineTo(x - size, y)
    ctx.closePath()
    ctx.fill(); ctx.stroke()
    ctx.restore()
    // The scope node is the tree's root, so its badge folds the whole picture.
    drawBadge(node, ctx, zoom, state, palette)
    return
  }
  const retracted = node.ring === "retracted"
  const marked = emphasis(state).has(node.id) || state.relationEnds?.has(node.id) === true
  const color = retracted ? palette.muted : palette.slot(node.slot)
  ctx.save()
  if (retracted) ctx.globalAlpha = 0.45
  else if (emphasis(state).size && !marked) ctx.globalAlpha = 0.3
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
  ctx.restore()
  drawBadge(node, ctx, zoom, state, palette)
}

/** force-graph finds the node under the pointer by painting every node in a
 *  unique colour on a hidden canvas. It reuses nodeCanvasObject there unless
 *  told otherwise, which would paint the real palette and make nodes
 *  unclickable, so the hit area is painted separately. */
export function drawPointerArea(node: CanvasNode, color: string, ctx: CanvasRenderingContext2D) {
  if (node.scope || node.hidden) return
  ctx.fillStyle = color
  ctx.beginPath()
  ctx.arc(node.x ?? 0, node.y ?? 0, node.radius * RING_SCALE + 2, 0, Math.PI * 2)
  ctx.fill()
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

function linkCurve(link: CanvasLink) {
  const { source: start, target: end } = link
  // A link with an unpainted end would point at nothing.
  if (start.hidden || end.hidden) return
  const { x: sx, y: sy } = start
  const { x: tx, y: ty } = end
  if (sx === undefined || sy === undefined || tx === undefined || ty === undefined) return
  const dx = tx - sx, dy = ty - sy
  const length = Math.hypot(dx, dy)
  const gap = NODE_RADIUS * 1.6
  if (!Number.isFinite(length) || length <= gap * 2) return
  const ux = dx / length, uy = dy / length
  const bend = link.bend ?? 0
  return {
    x1: sx + gap * ux, y1: sy + gap * uy,
    x2: tx - gap * ux, y2: ty - gap * uy,
    cx: (sx + tx) / 2 - bend * uy, cy: (sy + ty) / 2 + bend * ux,
  }
}

export function drawLink(link: CanvasLink, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  const curve = linkCurve(link)
  if (!curve) return
  const { x1, y1, x2, y2, cx, cy } = curve
  const unverified = link.unverifiedLegacyReplay
  const active = emphasis(state)
  const ends = state.relationEnds
  // A tie leaving the hovered branch is the point of pointing at a subject:
  // it stays lit even though its far end is outside the branch.
  const related = !unverified && !!ends?.size &&
    ((state.hovered === link.source.id && ends.has(link.target.id)) ||
      (state.hovered === link.target.id && ends.has(link.source.id)))
  const marked = !unverified && ((active.has(link.source.id) && active.has(link.target.id)) || related)
  ctx.save()
  if (link.retracted) ctx.globalAlpha = 0.4
  else if (unverified) ctx.globalAlpha = 0.65
  else if (!link.scope && active.size && !marked) ctx.globalAlpha = 0.3
  ctx.strokeStyle = ctx.fillStyle = link.scope || unverified ? palette.muted : marked ? palette.highlight : palette.edge
  ctx.lineWidth = marked ? Math.max(2, 0.8 / zoom) : Math.max(1, 0.25 / zoom)
  // A scope line is undirected and visually distinct from a relationship arrow.
  const dashScale = Math.max(1, 1 / zoom)
  ctx.setLineDash(link.scope ? [4 * dashScale, 3 * dashScale] : unverified ? [2 * dashScale, 4 * dashScale] : [])
  ctx.beginPath(); ctx.moveTo(x1, y1)
  if (link.bend) ctx.quadraticCurveTo(cx, cy, x2, y2)
  else ctx.lineTo(x2, y2)
  ctx.stroke()
  if (link.scope) {
    ctx.restore()
    return
  }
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

type Bounds = { left: number; top: number; right: number; bottom: number }

function overlaps(a: Bounds, b: Bounds): boolean {
  return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top
}

/** Lay out labels in graph coordinates using the current canvas bounds and
 * zoom. Only the focused labels may move above their node to find room. */
export function drawLabels(ctx: CanvasRenderingContext2D, zoom: number, nodes: readonly CanvasNode[], viewport: Bounds, state: DrawState, palette: Palette, links: readonly CanvasLink[] = []) {
  const rings: Bounds[] = []
  const active = emphasis(state)
  const candidates = nodes.flatMap((node) => {
    const { x, y } = node
    if (node.hidden || x === undefined || y === undefined || !Number.isFinite(x) || !Number.isFinite(y)) return []
    const radius = node.radius * RING_SCALE + Math.max(1, 0.25 / zoom)
    const ring = { left: x - radius, top: y - radius, right: x + radius, bottom: y + radius }
    if (!overlaps(ring, viewport)) return []
    rings.push(ring)
    if (x < viewport.left || x > viewport.right || y < viewport.top || y > viewport.bottom || !node.label) return []
    const priority = node.id === state.hovered ? 3 : node.id === state.selected ? 2 : node.scope || active.has(node.id) ? 1 : 0
    if (!priority && node.radius * zoom * 2 < FONT_SIZE / 2) return []
    return [{ node, x, ring, priority }]
  }).sort((a, b) => b.priority - a.priority)
  if (!candidates.length && !links.length) return

  ctx.save()
  ctx.textAlign = "center"
  ctx.textBaseline = "top"
  ctx.lineJoin = "round"
  const font = Math.max(FONT_SIZE, FONT_SIZE * zoom) / zoom
  const padding = 2 / zoom
  const gap = 4 / zoom
  ctx.font = `400 ${font}px sans-serif`
  ctx.strokeStyle = palette.background
  ctx.lineWidth = 3 / zoom
  const placed: Bounds[] = []
  const lineHeight = font * 1.15
  for (const { node, x, ring, priority } of candidates) {
    const lines = wrapLabel(ctx, node.label)
    const halfWidth = Math.max(...lines.map((line) => ctx.measureText(line).width)) / 2 + padding
    if (halfWidth * 2 > viewport.right - viewport.left) continue
    const height = lineHeight * lines.length
    const center = Math.min(viewport.right - halfWidth, Math.max(viewport.left + halfWidth, x))
    const below = ring.bottom + gap
    const rows = priority ? [below, ring.top - gap - height] : [below]
    for (const y of rows) {
      const box = { left: center - halfWidth, top: y - padding, right: center + halfWidth, bottom: y + height + padding }
      if (box.top < viewport.top || box.bottom > viewport.bottom ||
          placed.some((label) => overlaps(label, box)) || rings.some((other) => overlaps(other, box))) continue
      placed.push(box)
      ctx.fillStyle = priority || !active.size ? palette.text : palette.muted
      lines.forEach((line, index) => {
        ctx.strokeText(line, center, y + index * lineHeight)
        ctx.fillText(line, center, y + index * lineHeight)
      })
      break
    }
  }
  drawLinkLabels(ctx, zoom, links, viewport, state, palette, placed, rings)
  ctx.restore()
}

function drawLinkLabels(ctx: CanvasRenderingContext2D, zoom: number, links: readonly CanvasLink[], viewport: Bounds,
  state: DrawState, palette: Palette, placed: Bounds[], rings: Bounds[]) {
  const font = Math.max(11, 11 * zoom) / zoom
  const padding = 2 / zoom
  const labels = links.flatMap((link) => {
    if (link.scope || !link.label) return []
    const focused = [link.source.id, link.target.id].some((id) => id === state.selected || id === state.hovered || state.highlighted.has(id))
    if (!focused && zoom < 0.5) return []
    const curve = linkCurve(link)
    if (!curve) return []
    return [{ link, label: truncateLabel(link.label), curve, focused }]
  }).sort((a, b) => Number(b.focused) - Number(a.focused))
  ctx.font = `500 ${font}px sans-serif`
  for (const { link, label, curve, focused } of labels) {
    const halfWidth = ctx.measureText(label).width / 2 + padding
    const halfHeight = font / 2 + padding
    const dx = curve.x2 - curve.x1, dy = curve.y2 - curve.y1
    const length = Math.hypot(dx, dy)
    const nx = -dy / length, ny = dx / length
    const beside = Math.abs(nx) * halfWidth + Math.abs(ny) * halfHeight + font
    // Prefer a point on the arrow. If node labels cover it, try just beside its midpoint.
    for (const [t, offset] of [[0.5, 0], [0.65, 0], [0.35, 0], [0.8, 0], [0.2, 0], [0.5, beside], [0.5, -beside]]) {
      const u = 1 - t
      const x = u * u * curve.x1 + 2 * u * t * curve.cx + t * t * curve.x2 + nx * offset
      const y = u * u * curve.y1 + 2 * u * t * curve.cy + t * t * curve.y2 + ny * offset
      const left = x - halfWidth, right = x + halfWidth
      const top = y - halfHeight, bottom = y + halfHeight
      const box = { left, top, right, bottom }
      if (left < viewport.left || right > viewport.right || top < viewport.top || bottom > viewport.bottom ||
          placed.some((other) => overlaps(other, box)) || rings.some((ring) => overlaps(ring, box))) continue
      placed.push(box)
      ctx.fillStyle = link.unverifiedLegacyReplay || link.retracted || (!focused && state.highlighted.size) ? palette.muted : palette.text
      ctx.strokeText(label, x, top + padding)
      ctx.fillText(label, x, top + padding)
      break
    }
  }
}
