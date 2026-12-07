import ForceGraph from "force-graph"
import { Maximize, Maximize2, Minus, Plus } from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"
import type { Ring } from "../../../lib/graph/analysis"
import { cn } from "../../../lib/cn"
import {
  drawLabels, drawLink, drawNode, drawPointerArea, NODE_RADIUS, parallelLinkBends, truncateLabel,
  type CanvasLink, type CanvasNode, type DrawState, type Palette,
} from "./graph-canvas"
import { kindCssColor, slotToken, tokenColor } from "./kind-style"

export interface ViewNode { id: string; label: string; slot: number; ring: Ring; scope?: true }
export interface ViewLink { id: string; from: string; to: string; label?: string; retracted: boolean; scope?: true; unverifiedLegacyReplay?: boolean }

const MIN_ZOOM = 0.05
const MAX_ZOOM = 1.5
const FLOW_FRAME_MS = 80
/** Dash units the flowing ring advances per frame. */
const FLOW_STEP = 0.6

function readPalette(element: Element): Palette {
  return {
    text: tokenColor(element, "--foreground"),
    muted: tokenColor(element, "--muted-foreground"),
    background: tokenColor(element, "--card"),
    edge: tokenColor(element, "--easm-edge"),
    highlight: tokenColor(element, "--easm-highlight"),
    slot: (slot) => tokenColor(element, slotToken(slot)),
  }
}

/** The flowing ring is motion only the user asked to see; with reduced motion
 *  it stays a static dashed ring, which still reads as "in progress". */
export function usePrefersReducedMotion() {
  const [reduced, setReduced] = useState(() => typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches)
  useEffect(() => {
    const query = window.matchMedia?.("(prefers-reduced-motion: reduce)")
    if (!query) return
    const update = () => setReduced(query.matches)
    query.addEventListener("change", update)
    return () => query.removeEventListener("change", update)
  }, [])
  return reduced
}

/** Test hook: where each subject sits on screen and which ring it wears, so a
 *  browser test can click a node and read its state off a canvas. */
export interface GraphStageElement extends HTMLDivElement {
  __graphScene?: () => { id: string; ring: Ring; x: number; y: number }[]
  __graphLinks?: () => { from: string; to: string; scope: boolean; unverifiedLegacyReplay?: true }[]
}

const toolButton = "grid size-7 place-items-center rounded-md border bg-card/95 text-muted-foreground shadow-sm hover:border-primary hover:text-primary"
const legendList = "m-0 flex min-w-0 list-none flex-wrap justify-end gap-x-3 gap-y-1 rounded-md border bg-card/95 px-2 py-1 text-xs text-card-foreground"

export function GraphView({ nodes, links, highlighted, selected, active = true, height = 280, fill = false, legend, linkLegend, text, onSelect, onExpand }: {
  nodes: readonly ViewNode[]
  links: readonly ViewLink[]
  highlighted: ReadonlySet<string>
  selected: string | null
  active?: boolean
  height?: number
  /** Fill the parent instead of using a fixed height. The enlarged dialog uses this. */
  fill?: boolean
  legend: readonly { kind: string; label: string }[]
  linkLegend?: { name: string; entries: readonly { kind: "scope" | "unverified"; label: string }[] }
  text: { graph: string; legend: string; empty: string; fit: string; zoomIn: string; zoomOut: string; expand?: string }
  onSelect: (id: string | null) => void
  onExpand?: () => void
}) {
  const reducedMotion = usePrefersReducedMotion()
  const stageRef = useRef<HTMLDivElement>(null)
  const mountRef = useRef<HTMLDivElement>(null)
  const graphRef = useRef<InstanceType<typeof ForceGraph<CanvasNode, CanvasLink>> | null>(null)
  const nodesRef = useRef<CanvasNode[]>([])
  const paletteRef = useRef<Palette | null>(null)
  const drawState = useRef<DrawState>({ highlighted: new Set(), selected: null, hovered: null, phase: 0 })
  const userMoved = useRef(false)
  const fitOnStop = useRef(false)
  const fitOnFirstTick = useRef(false)
  const activeRef = useRef(active)
  activeRef.current = active
  const onSelectRef = useRef(onSelect)
  onSelectRef.current = onSelect
  const flowing = !reducedMotion && nodes.some((node) => node.ring === "doing")

  const repaint = useCallback(() => {
    const graph = graphRef.current
    if (graph) graph.nodeCanvasObject(graph.nodeCanvasObject())
  }, [])

  const fit = useCallback(() => {
    const graph = graphRef.current
    if (!graph || !nodesRef.current.length || !Number.isFinite(nodesRef.current[0].x)) return
    graph.zoomToFit(0, 36)
    if (graph.zoom() > 1) graph.zoom(1)
    repaint()
  }, [repaint])

  // One graph instance per mount; data changes swap its contents.
  useEffect(() => {
    const stage = stageRef.current
    const mount = mountRef.current
    if (!stage || !mount) return
    paletteRef.current = readPalette(stage)
    const palette = () => paletteRef.current ?? readPalette(stage)
    const moved = () => { userMoved.current = true }
    stage.addEventListener("wheel", moved, { passive: true })
    stage.addEventListener("pointerdown", moved)
    const graph = new ForceGraph<CanvasNode, CanvasLink>(mount)
      .width(stage.clientWidth).height(stage.clientHeight)
      .minZoom(MIN_ZOOM).maxZoom(MAX_ZOOM).cooldownTime(8000)
      .nodeId("id").nodeVal((n) => n.radius * 2.5)
      // The canvas already draws the name. The library tooltip would add a second one under the pointer.
      .nodeLabel(() => "").linkLabel(() => "")
      .nodeCanvasObject((n, ctx, zoom) => drawNode(n, ctx, zoom, drawState.current, palette()))
      .linkCanvasObject((l, ctx, zoom) => drawLink(l, ctx, zoom, drawState.current, palette()))
      .nodePointerAreaPaint(drawPointerArea)
      .linkPointerAreaPaint(() => {})
      .onRenderFramePost((ctx) => {
        const zoom = graph.zoom()
        const origin = graph.screen2GraphCoords(0, 0)
        drawLabels(ctx, zoom, nodesRef.current, {
          left: origin.x, top: origin.y,
          right: origin.x + graph.width() / zoom, bottom: origin.y + graph.height() / zoom,
        }, drawState.current, palette(), graph.graphData().links)
      })
      .onNodeClick((n) => onSelectRef.current(n.id))
      .onBackgroundClick(() => onSelectRef.current(null))
      .onNodeHover((n) => { drawState.current.hovered = n?.id ?? null; stage.style.cursor = n ? "pointer" : "grab"; repaint() })
      // The layout takes seconds to settle; framing it only then leaves the
      // first seconds showing an empty corner.
      .onEngineTick(() => {
        if (!fitOnFirstTick.current) return
        fitOnFirstTick.current = false
        if (!userMoved.current) fit()
      })
      .onEngineStop(() => {
        if (fitOnStop.current && !userMoved.current) fit()
        fitOnStop.current = false
      })
    graph.d3Force("charge")?.strength(-220)
    graph.d3Force("link")?.distance(70)
    graph.d3Force("center")?.strength(0.1)
    graphRef.current = graph
    ;(stage as GraphStageElement).__graphScene = () => nodesRef.current.map((node) => {
      const point = graph.graph2ScreenCoords(node.x ?? 0, node.y ?? 0)
      return { id: node.id, ring: node.ring, x: point.x, y: point.y }
    })
    ;(stage as GraphStageElement).__graphLinks = () => graph.graphData().links.map((link) => ({
      from: link.source.id, to: link.target.id, scope: link.scope === true,
      ...(link.unverifiedLegacyReplay ? { unverifiedLegacyReplay: true as const } : {}),
    }))
    const resize = new ResizeObserver(() => {
      if (!stage.clientWidth || !stage.clientHeight) return
      graph.width(stage.clientWidth).height(stage.clientHeight)
      if (!userMoved.current) fit()
    })
    resize.observe(stage)
    const theme = new MutationObserver(() => { paletteRef.current = readPalette(stage); repaint() })
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-palette"] })
    const pause = () => (document.hidden || !activeRef.current ? graph.pauseAnimation() : graph.resumeAnimation())
    document.addEventListener("visibilitychange", pause)
    pause()
    return () => {
      document.removeEventListener("visibilitychange", pause)
      stage.removeEventListener("wheel", moved)
      stage.removeEventListener("pointerdown", moved)
      resize.disconnect()
      theme.disconnect()
      delete (stage as GraphStageElement).__graphScene
      delete (stage as GraphStageElement).__graphLinks
      graph._destructor()
      graphRef.current = null
    }
  }, [fit, repaint])

  useEffect(() => {
    const graph = graphRef.current
    if (graph) document.hidden || !active ? graph.pauseAnimation() : graph.resumeAnimation()
  }, [active])

  // Positions carry over by id, so a subject that stays does not jump when a
  // neighbour arrives; a newcomer starts beside the subject it is linked to.
  useEffect(() => {
    const graph = graphRef.current
    if (!graph) return
    const previous = new Map(nodesRef.current.map((node) => [node.id, node] as const))
    const next: CanvasNode[] = nodes.map((node) => Object.assign(previous.get(node.id) ?? {}, {
      id: node.id, label: truncateLabel(node.label), slot: node.slot, ring: node.ring, radius: NODE_RADIUS, scope: node.scope,
    }))
    const byId = new Map(next.map((node) => [node.id, node] as const))
    const bends = parallelLinkBends(links)
    const edges = links.flatMap((link) => {
      const source = byId.get(link.from)
      const target = byId.get(link.to)
      return source && target ? [{ source, target, label: link.label, bend: bends.get(link.id), retracted: link.retracted,
        scope: link.scope, unverifiedLegacyReplay: link.unverifiedLegacyReplay }] : []
    })
    if (previous.size) {
      for (const node of next) {
        if (Number.isFinite(node.x)) continue
        const anchor = edges.map((edge) => edge.source === node ? edge.target : edge.target === node ? edge.source : undefined)
          .find((other) => other && Number.isFinite(other.x))
        const angle = Math.random() * Math.PI * 2
        node.x = (anchor?.x ?? 0) + Math.cos(angle) * 40
        node.y = (anchor?.y ?? 0) + Math.sin(angle) * 40
      }
    }
    const before = graph.graphData()
    const changed = next.length !== before.nodes.length || next.some((node, i) => node !== before.nodes[i]) ||
      edges.length !== before.links.length ||
      edges.some((edge, i) => before.links[i].source.id !== edge.source.id || before.links[i].target.id !== edge.target.id)
    nodesRef.current = next
    if (changed) {
      fitOnStop.current = !before.nodes.length || !userMoved.current
      fitOnFirstTick.current = fitOnStop.current
      if (!before.nodes.length) userMoved.current = false
      graph.warmupTicks(before.nodes.length ? 0 : 120).graphData({ nodes: next, links: edges })
    } else {
      before.links.forEach((link, i) => {
        link.label = edges[i].label
        link.bend = edges[i].bend
        link.retracted = edges[i].retracted
        link.scope = edges[i].scope
        link.unverifiedLegacyReplay = edges[i].unverifiedLegacyReplay
      })
    }
    repaint()
  }, [nodes, links, repaint])

  useEffect(() => {
    drawState.current.highlighted = new Set(highlighted)
    drawState.current.selected = selected
    repaint()
  }, [highlighted, selected, repaint])

  // force-graph stops painting when its layout settles, so the flow is driven
  // here and only while a subject is actually being analysed.
  useEffect(() => {
    if (!flowing || !active) return
    const timer = window.setInterval(() => {
      if (document.hidden) return
      drawState.current.phase = (drawState.current.phase + FLOW_STEP) % 6
      repaint()
    }, FLOW_FRAME_MS)
    return () => window.clearInterval(timer)
  }, [flowing, active, repaint])

  const zoomBy = (step: number) => {
    const graph = graphRef.current
    if (!graph) return
    userMoved.current = true
    graph.zoom(Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, graph.zoom() + step)), 300)
  }

  return (
    // The side panel is a column. This box hides overflow, so a flex parent
    // will shrink it to nothing and give the room to the to-do list. The
    // chosen height is also the minimum; the list scrolls instead.
    <div className={cn("relative overflow-hidden rounded-xl border bg-card", fill ? "h-full min-h-0" : "shrink-0")} style={fill ? undefined : { height, minHeight: height }}>
      <div ref={stageRef} role="group" aria-label={text.graph} data-testid="graph-stage"
        data-flowing={flowing ? "true" : "false"} className="absolute inset-0 overflow-hidden">
        <div ref={mountRef} className="absolute inset-0" />
      </div>
      {!nodes.length ? <p className="pointer-events-none absolute inset-0 m-0 grid place-items-center px-6 text-center text-xs text-muted-foreground">{text.empty}</p> : null}
      <div className="pointer-events-none absolute inset-x-2 top-2 z-10 flex items-start justify-between gap-2">
        <div className="flex shrink-0 gap-1.5 [&>button]:pointer-events-auto">
          <button type="button" className={toolButton} aria-label={text.zoomIn} title={text.zoomIn} onClick={() => zoomBy(0.3)}><Plus className="size-4" aria-hidden /></button>
          <button type="button" className={toolButton} aria-label={text.zoomOut} title={text.zoomOut} onClick={() => zoomBy(-0.3)}><Minus className="size-4" aria-hidden /></button>
          <button type="button" className={toolButton} aria-label={text.fit} title={text.fit} onClick={() => { userMoved.current = false; fit() }}><Maximize className="size-4" aria-hidden /></button>
          {onExpand && text.expand ? <button type="button" className={toolButton} aria-label={text.expand} title={text.expand} onClick={onExpand}><Maximize2 className="size-4" aria-hidden /></button> : null}
        </div>
        <div className="flex min-w-0 flex-col items-end gap-1">
          {legend.length > 0 && (
            <ul role="list" aria-label={text.legend} className={legendList}>
              {legend.map(({ kind, label }) => (
                <li key={kind} className="flex min-w-0 items-center gap-1.5">
                  <span aria-hidden className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: kindCssColor(kind) }} />
                  <span className="wrap-anywhere">{label}</span>
                </li>
              ))}
            </ul>
          )}
          {linkLegend && linkLegend.entries.length > 0 && (
            <ul role="list" aria-label={linkLegend.name} className={legendList}>
              {linkLegend.entries.map(({ kind, label }) => (
                <li key={kind} className="flex min-w-0 items-center gap-1.5">
                  <span aria-hidden className="flex w-4 shrink-0 items-center text-muted-foreground">
                    <span className={cn("flex-1 border-t-2 border-current", kind === "scope" ? "border-dashed" : "border-dotted")} />
                    {kind === "unverified" && <span className="size-0 border-y-[3px] border-l-[4px] border-y-transparent" />}
                  </span>
                  <span className="wrap-anywhere">{label}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  )
}
