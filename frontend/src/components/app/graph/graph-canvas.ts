import type { NodeObject } from "force-graph"
import type { Ring } from "../../../lib/graph/analysis"

export interface CanvasNode extends NodeObject {
  id: string
  label: string
  slot: number
  ring: Ring
  radius: number
  scope?: true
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
}

export const FONT_SIZE = 12
export const NODE_RADIUS = 9
const RING_SCALE = 1.35
const DASH = [3, 3]
const LABEL_CHARS = 22

export const truncateLabel = (label: string) => {
  const chars = Array.from(label)
  return chars.length > LABEL_CHARS ? `${chars.slice(0, LABEL_CHARS - 1).join("")}…` : label
}

/** The ring is the analysis state: dashed while there is something left to do
 *  for the subject, flowing while it is being done, solid once settled. */
export function ringDash(ring: Ring): number[] {
  return ring === "settled" || ring === "retracted" ? [] : DASH
}

export function drawNode(node: CanvasNode, ctx: CanvasRenderingContext2D, zoom: number, state: DrawState, palette: Palette) {
  const x = node.x ?? 0
  const y = node.y ?? 0
  if (node.scope) {
    const size = node.radius * RING_SCALE
    ctx.save()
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
    return
  }
  const retracted = node.ring === "retracted"
  const marked = state.highlighted.has(node.id)
  const color = retracted ? palette.muted : palette.slot(node.slot)
  ctx.save()
  if (retracted) ctx.globalAlpha = 0.45
  else if (state.highlighted.size && !marked) ctx.globalAlpha = 0.3
  ctx.strokeStyle = marked || node.id === state.selected ? palette.highlight : color
  ctx.lineWidth = Math.max(2, 0.5 / zoom)
  ctx.setLineDash(ringDash(node.ring))
  ctx.lineDashOffset = node.ring === "doing" ? -state.phase : 0
  ctx.beginPath(); ctx.arc(x, y, node.radius * RING_SCALE, 0, Math.PI * 2); ctx.stroke()
  ctx.setLineDash([])
  ctx.fillStyle = color
  ctx.beginPath(); ctx.arc(x, y, node.radius, 0, Math.PI * 2); ctx.fill()
  ctx.restore()
}

/** force-graph finds the node under the pointer by painting every node in a
 *  unique colour on a hidden canvas. It reuses nodeCanvasObject there unless
 *  told otherwise, which would paint the real palette and make nodes
 *  unclickable, so the hit area is painted separately. */
export function drawPointerArea(node: CanvasNode, color: string, ctx: CanvasRenderingContext2D) {
  if (node.scope) return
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
  const marked = !unverified && state.highlighted.has(link.source.id) && state.highlighted.has(link.target.id)
  ctx.save()
  if (link.retracted) ctx.globalAlpha = 0.4
  else if (unverified) ctx.globalAlpha = 0.65
  else if (!link.scope && state.highlighted.size && !marked) ctx.globalAlpha = 0.3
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
  const candidates = nodes.flatMap((node) => {
    const { x, y } = node
    if (x === undefined || y === undefined || !Number.isFinite(x) || !Number.isFinite(y)) return []
    const radius = node.radius * RING_SCALE + Math.max(1, 0.25 / zoom)
    const ring = { left: x - radius, top: y - radius, right: x + radius, bottom: y + radius }
    if (!overlaps(ring, viewport)) return []
    rings.push(ring)
    if (x < viewport.left || x > viewport.right || y < viewport.top || y > viewport.bottom || !node.label) return []
    const priority = node.id === state.hovered ? 3 : node.id === state.selected ? 2 : node.scope || state.highlighted.has(node.id) ? 1 : 0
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
  for (const { node, x, ring, priority } of candidates) {
    const halfWidth = ctx.measureText(node.label).width / 2 + padding
    if (halfWidth * 2 > viewport.right - viewport.left) continue
    const center = Math.min(viewport.right - halfWidth, Math.max(viewport.left + halfWidth, x))
    const below = ring.bottom + gap
    const rows = priority ? [below, ring.top - gap - font] : [below]
    for (const y of rows) {
      const box = { left: center - halfWidth, top: y - padding, right: center + halfWidth, bottom: y + font + padding }
      if (box.top < viewport.top || box.bottom > viewport.bottom ||
          placed.some((label) => overlaps(label, box)) || rings.some((other) => overlaps(other, box))) continue
      placed.push(box)
      ctx.fillStyle = priority || !state.highlighted.size ? palette.text : palette.muted
      ctx.strokeText(node.label, center, y)
      ctx.fillText(node.label, center, y)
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
