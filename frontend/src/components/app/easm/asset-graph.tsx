import ForceGraph from "force-graph"
import { Loader2, Search } from "lucide-react"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import enlargeIcon from "../../../assets/easm/enlarge.svg"
import shrinkIcon from "../../../assets/easm/shrink.svg"
import fitIcon from "../../../assets/easm/zoomfit.svg"
import { Button } from "../../ui/button"
import { Input } from "../../ui/input"
import {
  collapsedHidden, displayKind, graphLabel, highlightIds, hoverIds, hoverRelations, kindLabel, kindMode, layoutOrder, nodeRadius, relatedTo, searchNodes, SHOW_ALL_KINDS, summaryStats, visibleIds,
  toggleKindHidden, wrapLabel, type EasmIndex, type EasmTree, type KindModes, type RelatedLink,
} from "../../../lib/easm/model"
import { useEasmText } from "../../../lib/easm/messages"
import type { DisplayKind, EasmNode, EasmResult } from "../../../lib/easm/types"
import { cn } from "@/lib/cn"
import { badgeCenter, BADGE_HIT_RADIUS, chooseLabels, drawLabels, drawLink, drawNode, drawRelations, FONT_SIZE, MAX_LABEL_WIDTH, type DrawState, type GraphLink, type GraphNode, type Palette } from "./graph-canvas"
import { KIND_ICONS, KIND_TOKENS, tokenColor } from "./kind-style"
import { KindLegend, MergeAllButton } from "./kind-legend"
import { NodeCard } from "./node-card"

/** Tests and the dialog read a node's on-canvas point to click it. */
export interface GraphElement extends HTMLDivElement {
  __easmNodePoint?: (id: string) => { x: number; y: number } | undefined
  __easmBadgePoint?: (id: string) => { x: number; y: number } | undefined
}

type Focus = { id: string; mode: "path" | "node" } | null

const MIN_ZOOM = 0.01
const MAX_ZOOM = 1.5
let measureContext: CanvasRenderingContext2D | null = null
function measure(text: string) {
  measureContext ??= document.createElement("canvas").getContext("2d")
  if (!measureContext) return text.length * FONT_SIZE
  measureContext.font = `${FONT_SIZE}px sans-serif`
  return measureContext.measureText(text).width
}

function readPalette(element: Element): Palette {
  const kinds = new Map(Object.entries(KIND_TOKENS).map(([kind, token]) => [kind, tokenColor(element, token)]))
  const root = getComputedStyle(element).getPropertyValue(KIND_TOKENS.root).trim()
  return {
    text: tokenColor(element, "--foreground"),
    muted: tokenColor(element, "--muted-foreground"),
    background: tokenColor(element, "--card"),
    edge: tokenColor(element, "--easm-edge"),
    highlight: tokenColor(element, "--easm-highlight"),
    relation: tokenColor(element, "--primary"),
    kind: (kind: DisplayKind) => kinds.get(kind) ?? "gray",
    rootRing: (alpha: number) => `hsl(${root} / ${alpha})`,
  }
}

function MaskIcon({ src }: { src: string }) {
  return <span aria-hidden className="size-4 bg-current" style={{ mask: `url("${src}") no-repeat center / contain`, WebkitMask: `url("${src}") no-repeat center / contain` }} />
}

const toolButton = "grid size-7 place-items-center rounded-md border bg-card/95 text-muted-foreground shadow-sm hover:border-primary hover:text-primary"

const NO_COLLAPSED: ReadonlySet<string> = new Set()

/** The nearest ancestor still drawn. A collapsed branch must not strand the
 *  selection or its card on a node the canvas no longer paints. */
function visibleAncestor(tree: EasmTree, id: string, drawn: ReadonlySet<string>): string | null {
  const seen = new Set<string>()
  let current: string | null = id
  while (current && !seen.has(current)) {
    if (drawn.has(current)) return current
    seen.add(current)
    current = tree.parent.get(current) ?? null
  }
  return null
}

/** The path from the root down to the node's parent, so a search hit can open
 *  every collapsed branch above it. */
function ancestorsOf(tree: EasmTree, id: string): string[] {
  const seen = new Set<string>()
  const path: string[] = []
  let current = tree.parent.get(id)
  while (current && !seen.has(current)) {
    seen.add(current)
    path.push(current)
    current = tree.parent.get(current)
  }
  return path
}

const pairKey = (a: string, b: string) => `${a}\n${b}`
/** How long revealed nodes stay after the pointer leaves every node. */
const REVEAL_LINGER_MS = 0

export function AssetGraph({ result, index, source, loading = false, expanded = false, mobile = false, visible: active = true, collapsed = NO_COLLAPSED, onCollapseChange, kinds, counts, allNodes, modes = SHOW_ALL_KINDS, onModesChange }: {
  result: EasmResult
  index: EasmIndex
  /** The graph before merging: hover reads a node's real ties from it. */
  source?: { result: EasmResult; index: EasmIndex }
  loading?: boolean
  expanded?: boolean
  mobile?: boolean
  visible?: boolean
  /** Collapsed branches. The panel owns them so the side panel and the dialog
   *  show the same tree. */
  collapsed?: ReadonlySet<string>
  onCollapseChange?: (next: Set<string>) => void
  /** Every type in the unfiltered result, so a hidden type keeps its legend icon. */
  kinds?: DisplayKind[]
  counts?: ReadonlyMap<DisplayKind, number>
  /** The unfiltered nodes, so search can say a match sits in a hidden type. */
  allNodes?: EasmNode[]
  /** Show, merge or hide per type; the panel owns it like the collapse state. */
  modes?: KindModes
  onModesChange?: (next: KindModes) => void
}) {
  const text = useEasmText()
  const textRef = useRef(text)
  textRef.current = text
  const [hiddenHit, setHiddenHit] = useState<{ id: string; kind: DisplayKind } | null>(null)
  const [selected, setSelected] = useState<string | null>(index.rootId ?? result.nodes[0]?.id ?? null)
  const [focus, setFocus] = useState<Focus>(null)
  const [cardId, setCardId] = useState<string | null>(null)
  const [query, setQuery] = useState("")
  const view = useMemo(() => layoutOrder(result.nodes, result.edges, index.rootId), [result, index.rootId])
  // Collapsing hides a branch without touching the layout: hidden nodes keep
  // their settled positions, so expanding returns the branch where it was.
  const hiddenByCollapse = useMemo(() => collapsed.size ? collapsedHidden(index.tree, collapsed) : null, [collapsed, index.tree])
  // Hovering a node draws, on their own, the related nodes a collapsed branch
  // or group hides; the rest stays folded. Click keeps opening the card. The
  // anchor holds while the pointer sits on a node it revealed, so the nodes that
  // appear under the pointer cannot take the hover over; leaving every node
  // folds them away again.
  const [anchor, setAnchor] = useState<string | null>(null)
  const anchorRelated = useMemo(() => source ? relatedTo(source.index, source.result.edges, anchor) : null, [source, anchor])
  const revealed = useMemo(() => {
    if (!anchorRelated || !hiddenByCollapse) return null
    const ids = [...anchorRelated.ids].filter((id) => hiddenByCollapse.has(id))
    return ids.length ? new Set(ids) : null
  }, [anchorRelated, hiddenByCollapse])
  const visible = useMemo(() => {
    const base = visibleIds(view.nodes, view.edges)
    if (!hiddenByCollapse) return base
    const next = new Set(base)
    for (const id of hiddenByCollapse) if (!revealed?.has(id)) next.delete(id)
    return next
  }, [view, hiddenByCollapse, revealed])
  const shownPairs = useMemo(() => new Set(result.edges.flatMap((edge) => [pairKey(edge.source, edge.target), pairKey(edge.target, edge.source)])), [result.edges])
  const currentSelection = (selected && visibleAncestor(index.tree, selected, visible)) ?? index.rootId

  const sectionRef = useRef<HTMLElement>(null)
  const stageRef = useRef<GraphElement>(null)
  const canvasMountRef = useRef<HTMLDivElement>(null)
  const cardRef = useRef<HTMLElement>(null)
  const graphRef = useRef<InstanceType<typeof ForceGraph<GraphNode, GraphLink>> | null>(null)
  const drawState = useRef<DrawState>({ rootId: index.rootId, highlighted: new Set(), labels: new Map(), icons: new Map() })
  const paletteRef = useRef<Palette | null>(null)
  const nodesRef = useRef<GraphNode[]>([])
  const visibleRef = useRef<Set<string>>(new Set())
  const hoveredRef = useRef<string | null>(null)
  const treeRef = useRef(index.tree)
  treeRef.current = index.tree
  const indexRef = useRef(index)
  indexRef.current = index
  const sourceRef = useRef(source)
  sourceRef.current = source
  const anchorRef = useRef(anchor)
  anchorRef.current = anchor
  const revealedRef = useRef(revealed)
  revealedRef.current = revealed
  const revealTimer = useRef(0)
  const shownPairsRef = useRef(shownPairs)
  shownPairsRef.current = shownPairs
  // The click focus highlight; a hovered branch replaces it until the pointer leaves.
  const focusHighlightRef = useRef<Set<string>>(new Set())
  const focusRef = useRef({ selected, cardId })
  const labelTimer = useRef(0)
  const lastLabels = useRef(0)
  const lastAutoFit = useRef(0)
  const retainedViewport = useRef<{ zoom: number; x: number; y: number } | null>(null)
  const activeRef = useRef(active)
  activeRef.current = active
  const fitOnStop = useRef(false)
  // First data is fitted before it appears.
  const pendingFit = useRef(false)
  // The settled layout is fitted again unless the user has panned or zoomed.
  const userMoved = useRef(false)
  focusRef.current = { selected: currentSelection, cardId }

  const stats = summaryStats(result.summary, text)
  const graphKinds = new Set(view.nodes.map(displayKind))
  const legend = kinds ?? index.legend.filter((kind) => kind !== "root" && graphKinds.has(kind))
  const hiddenKinds = legend.filter((kind) => kindMode(modes, kind) === "hide").length
  const mergedKinds = legend.filter((kind) => kindMode(modes, kind) === "group").length

  useEffect(() => {
    setSelected(currentSelection)
    setFocus((current) => current && visible.has(current.id) ? current : null)
    setCardId((current) => {
      if (!current || visible.has(current)) return current
      // A hidden type takes its nodes out of the graph, and their card with them.
      if (!index.byId.has(current)) return null
      // A collapsed branch moves the card up to the node that hides it.
      return hiddenByCollapse?.has(current) ? visibleAncestor(index.tree, current, visible) : current
    })
    drawState.current.rootId = index.rootId
    if (stageRef.current) stageRef.current.dataset.selectedId = currentSelection ?? ""
  }, [currentSelection, index.byId, index.rootId, visible, hiddenByCollapse, index.tree])

  const repositionCard = useCallback(() => {
    const graph = graphRef.current
    const card = cardRef.current
    const section = sectionRef.current
    const stage = stageRef.current
    const id = focusRef.current.cardId
    if (!graph || !card || !section || !stage || !id) return
    const node = nodesRef.current.find((n) => n.id === id)
    const point = node && visibleRef.current.has(id) && Number.isFinite(node.x)
      ? graph.graph2ScreenCoords(node.x ?? 0, node.y ?? 0)
      : { x: stage.clientWidth / 2, y: stage.clientHeight / 2 }
    const x = stage.offsetLeft + point.x
    const y = stage.offsetTop + point.y
    const width = card.offsetWidth
    const height = card.offsetHeight
    let left = x + 24
    if (left + width > section.clientWidth - 12) left = x - width - 24
    card.style.left = `${Math.max(12, Math.min(left, section.clientWidth - width - 12))}px`
    card.style.top = `${Math.max(12, Math.min(y - 40, section.clientHeight - height - 12))}px`
  }, [])

  const updateLabels = useCallback(() => {
    window.clearTimeout(labelTimer.current)
    labelTimer.current = 0
    const graph = graphRef.current
    const stage = stageRef.current
    if (!graph || !stage || !nodesRef.current.length || !Number.isFinite(nodesRef.current[0].x)) return
    drawState.current.labels = chooseLabels(nodesRef.current.filter((n) => visibleRef.current.has(n.id)), { hovered: hoveredRef.current })
    stage.dataset.visibleLabels = String(drawState.current.labels.size)
    lastLabels.current = performance.now()
    graph.nodeCanvasObject(graph.nodeCanvasObject())
    repositionCard()
  }, [repositionCard])
  const queueLabels = useCallback((delay = 0) => {
    window.clearTimeout(labelTimer.current)
    labelTimer.current = window.setTimeout(updateLabels, delay)
  }, [updateLabels])

  // Hovering a node lights its whole branch, root to leaves, and fades the
  // rest; the root stops at one level, where leaving it restores whatever the
  // last click focused.
  const applyHighlight = useCallback(() => {
    const hovered = hoveredRef.current
    const nodes = new Map(nodesRef.current.map((node) => [node.id, node]))
    const toLinks = (links: Pick<RelatedLink, "source" | "target" | "confirmed">[]) => links.flatMap(({ source, target, confirmed }) => {
      const from = nodes.get(source), to = nodes.get(target)
      return from && to ? [{ source: from, target: to, confirmed }] : []
    })
    const drawn = visibleRef.current
    const current = sourceRef.current
    // Ties come from the unmerged graph, so merging a type never cuts a node
    // off from the clue that found it. A tie hidden by a fold lights the node
    // that hides it.
    // A node the anchor revealed answers for the anchor, not for itself.
    const held = hovered !== null && (hovered === anchorRef.current || revealedRef.current?.has(hovered) === true)
    const target = held ? anchorRef.current : hovered ?? anchorRef.current
    const related = current ? relatedTo(current.index, current.result.edges, target) : null
    if (related) {
      const highlighted = new Set<string>()
      for (const id of related.ids) {
        const shown = drawn.has(id) ? id : visibleAncestor(treeRef.current, id, drawn)
        if (shown) highlighted.add(shown)
      }
      const onView = related.links.filter((link) => drawn.has(link.source) && drawn.has(link.target))
      const ties = onView.filter((link) => !link.relation)
      drawState.current.highlighted = highlighted
      drawState.current.litEdges = new Set(ties.flatMap((link) => [pairKey(link.source, link.target), pairKey(link.target, link.source)]))
      drawState.current.pathLinks = toLinks(ties.filter((link) => !shownPairsRef.current.has(pairKey(link.source, link.target))))
      drawState.current.relationLinks = toLinks(onView.filter((link) => link.relation))
      drawState.current.relationEnds = new Set()
    } else {
      drawState.current.highlighted = hovered ? hoverIds(treeRef.current, hovered, drawState.current.rootId) : focusHighlightRef.current
      // The hovered node's own cross-branch links light their far end and draw
      // a line to it; nothing is drawn for them otherwise.
      const links = hoverRelations(indexRef.current, hovered, drawn)
      drawState.current.litEdges = undefined
      drawState.current.pathLinks = []
      drawState.current.relationLinks = toLinks(links)
      drawState.current.relationEnds = new Set(links.flatMap((link) => [link.source, link.target]))
    }
    const stage = stageRef.current
    if (stage) {
      stage.dataset.pathLines = String(drawState.current.pathLinks.length)
      stage.dataset.highlightedNodes = String(new Set([...drawState.current.highlighted, ...drawState.current.relationEnds]).size)
      stage.dataset.relationLines = String(drawState.current.relationLinks.length)
      stage.dataset.hoveredId = hovered ?? ""
    }
  }, [])

  // Fit the whole visible view; the reference never zooms past 1:1, where one
  // node and its label would fill the canvas.
  const fit = useCallback(() => {
    const graph = graphRef.current
    if (!graph || !nodesRef.current.length || !Number.isFinite(nodesRef.current[0].x)) return
    retainedViewport.current = null
    graph.zoomToFit(0, 40, (n) => visibleRef.current.has(n.id))
    if (graph.zoom() > 1) graph.zoom(1)
    queueLabels()
  }, [queueLabels])

  const fitRef = useRef(() => {})
  fitRef.current = () => fit()

  // Reveal the canvas only once it holds the whole fitted view. The frames
  // between a data swap and its fit would otherwise show whatever node happens
  // to sit at the origin, then the real graph.
  const settleFit = useCallback(() => {
    const stage = stageRef.current
    const graph = graphRef.current
    if (!stage?.clientWidth || !stage.clientHeight || !graph ||
      graph.width() !== stage.clientWidth || graph.height() !== stage.clientHeight ||
      !nodesRef.current.length || !Number.isFinite(nodesRef.current[0].x)) return
    pendingFit.current = false
    fitRef.current()
    stage.style.opacity = "1"
    stage.dataset.ready = "true"
  }, [])

  const select = useCallback((id: string, open: boolean, locate: boolean, mode: "path" | "node" = "path") => {
    if (!index.byId.has(id)) return
    if (open) setCardId(id)
    if (!visible.has(id)) return
    if (!open) setCardId(null)
    setSelected(id)
    setFocus({ id, mode })
    const graph = graphRef.current
    const node = nodesRef.current.find((n) => n.id === id)
    if (locate && graph && node) {
      retainedViewport.current = null
      userMoved.current = true
      graph.centerAt(node.x, node.y, 1000).zoom(MAX_ZOOM, 1000)
    }
  }, [index.byId, visible])
  const selectRef = useRef(select)
  selectRef.current = select

  const collapsedRef = useRef(collapsed)
  collapsedRef.current = collapsed
  const onCollapseRef = useRef(onCollapseChange)
  onCollapseRef.current = onCollapseChange

  const toggleCollapse = useCallback((id: string) => {
    const next = new Set(collapsedRef.current)
    if (next.has(id)) next.delete(id)
    else if ((index.descendants.get(id) ?? 0) > 0) next.add(id)
    else return
    onCollapseRef.current?.(next)
  }, [index.descendants])
  const toggleCollapseRef = useRef(toggleCollapse)
  toggleCollapseRef.current = toggleCollapse

  // A search hit inside a collapsed branch opens its path first; the selection
  // waits here until the next render draws that node.
  const pendingSelect = useRef<string | null>(null)

  // One graph instance per mount; view changes swap its data.
  useEffect(() => {
    const stage = stageRef.current
    const canvasMount = canvasMountRef.current
    if (!stage || !canvasMount) return
    paletteRef.current = readPalette(stage)
    for (const [kind, src] of Object.entries(KIND_ICONS)) {
      const image = new Image()
      image.onload = () => graphRef.current?.nodeCanvasObject(graphRef.current.nodeCanvasObject())
      image.src = src
      drawState.current.icons.set(kind as DisplayKind, image)
    }
    const palette = () => paletteRef.current ?? readPalette(stage)
    const moved = () => { retainedViewport.current = null; userMoved.current = true }
    stage.addEventListener("wheel", moved, { passive: true })
    stage.addEventListener("pointerdown", moved)
    // The graph only reports hover while the pointer moves over the canvas, so
    // leaving the stage straight from a node would keep its branch lit and its
      window.clearTimeout(revealTimer.current)
      setAnchor(null)
    // badge showing.
    const left = () => {
      if (!hoveredRef.current) return
      hoveredRef.current = null
      drawState.current.hoveredId = null
      stage.style.cursor = "grab"
      applyHighlight()
      queueLabels()
    }
    stage.addEventListener("pointerleave", left)
    const graph = new ForceGraph<GraphNode, GraphLink>(canvasMount)
      .width(stage.clientWidth).height(stage.clientHeight)
      .minZoom(MIN_ZOOM).maxZoom(MAX_ZOOM).cooldownTime(15000)
      .nodeId("id").nodeVal((n) => n.radius * 2.5)
      .nodeLabel(() => "")
      .nodeVisibility((n) => visibleRef.current.has(n.id))
      .linkVisibility((l) => visibleRef.current.has(l.source.id) && visibleRef.current.has(l.target.id))
      .nodeCanvasObject((n, ctx, zoom) => drawNode(n, ctx, zoom, drawState.current, palette()))
      // The hit area covers the badge too: a pointer that reaches the lower-right
      // corner must reveal "−" there rather than fall through the background.
      // The badge circle only touches the node ring, so the node keeps its clicks.
      .nodePointerAreaPaint((n, color, ctx, zoom) => {
        ctx.fillStyle = color
        ctx.beginPath(); ctx.arc(n.x ?? 0, n.y ?? 0, n.radius * 1.25, 0, Math.PI * 2); ctx.fill()
        if ((drawState.current.descendants?.get(n.id) ?? 0) > 0) {
          const center = badgeCenter(n, zoom || 1)
          ctx.beginPath(); ctx.arc(center.x, center.y, BADGE_HIT_RADIUS / (zoom || 1), 0, Math.PI * 2); ctx.fill()
        }
      })
      .linkCanvasObject((l, ctx, zoom) => drawLink(l, ctx, zoom, drawState.current, palette()))
      .onRenderFramePost((ctx, zoom) => {
        drawRelations(ctx, zoom, drawState.current, palette())
        drawLabels(ctx, zoom, drawState.current, palette())
      })
      .linkLabel(() => "")
      .onNodeClick((n, event) => {
        // The badge sits outside the node circle, so the click has to be
        // judged in screen pixels against the same geometry that paints it.
        const current = graphRef.current
        const count = drawState.current.descendants?.get(n.id) ?? 0
        if (current && count) {
          const origin = current.graph2ScreenCoords(n.x ?? 0, n.y ?? 0)
          const zoom = current.zoom()
          const center = badgeCenter(n, zoom)
          const x = origin.x + (center.x - (n.x ?? 0)) * zoom
          const y = origin.y + (center.y - (n.y ?? 0)) * zoom
          if (Math.hypot((event.offsetX ?? 0) - x, (event.offsetY ?? 0) - y) < BADGE_HIT_RADIUS) {
            toggleCollapseRef.current(n.id)
            return
          }
        }
        selectRef.current(n.id, true, false)
      })
      .onBackgroundClick(() => { setCardId(null); setFocus(null) })
      .onNodeHover((n) => {
        const id = n?.id ?? null
        window.clearTimeout(revealTimer.current)
        if (id === null) revealTimer.current = window.setTimeout(() => setAnchor(null), REVEAL_LINGER_MS)
        else if (id !== anchorRef.current && !revealedRef.current?.has(id)) setAnchor(id)
        hoveredRef.current = id
        drawState.current.hoveredId = hoveredRef.current
        stage.style.cursor = n ? "pointer" : "grab"
        applyHighlight()
        queueLabels()
      })
      .onZoom(({ k }) => {
        // ForceGraph auto-scales some graphData updates before painting.
        const retained = retainedViewport.current
        if (retained && graphRef.current) {
          retainedViewport.current = null
          graphRef.current.zoom(retained.zoom).centerAt(retained.x, retained.y)
          return
        }
        stage.dataset.zoom = String(k)
        stage.dataset.viewportMoving = "true"
        queueLabels(160)
        repositionCard()
      })
      .onZoomEnd(() => { delete stage.dataset.viewportMoving; queueLabels(160) })
      .onNodeDrag(() => repositionCard())
      .onEngineTick(() => {
        stage.dataset.layoutMoving = "true"
        if (pendingFit.current) settleFit()
        if (fitOnStop.current && !userMoved.current && performance.now() - lastAutoFit.current >= 200) {
          lastAutoFit.current = performance.now()
          fitRef.current()
        }
        if (!stage.dataset.viewportMoving && performance.now() - lastLabels.current >= 100) updateLabels()
      })
      .onEngineStop(() => {
        stage.dataset.layoutMoving = "false"
        if (pendingFit.current || (fitOnStop.current && !userMoved.current)) settleFit()
        fitOnStop.current = false
        updateLabels()
      })
    graph.d3Force("charge")?.strength(-300)
    graph.d3Force("link")?.distance(150)
    graph.d3Force("center")?.strength(0.1)
    graphRef.current = graph
    stage.dataset.zoom = String(graph.zoom())
    stage.__easmNodePoint = (id) => { const n = nodesRef.current.find((node) => node.id === id); return n && graph.graph2ScreenCoords(n.x ?? 0, n.y ?? 0) }
    stage.__easmBadgePoint = (id) => {
      const n = nodesRef.current.find((node) => node.id === id)
      if (!n) return undefined
      const zoom = graph.zoom() || 1
      const center = badgeCenter(n, zoom)
      const origin = graph.graph2ScreenCoords(n.x ?? 0, n.y ?? 0)
      return { x: origin.x + (center.x - (n.x ?? 0)) * zoom, y: origin.y + (center.y - (n.y ?? 0)) * zoom }
    }
    // The tab or dialog can lay out after mount; refit whenever the canvas size changes.
    const resize = new ResizeObserver(() => {
      if (!stage.clientWidth || !stage.clientHeight || (graph.width() === stage.clientWidth && graph.height() === stage.clientHeight)) return
      graph.width(stage.clientWidth).height(stage.clientHeight)
      if (pendingFit.current || (fitOnStop.current && !userMoved.current)) settleFit()
    })
    resize.observe(stage)
    // The transparent canvas uses the card background. Repaint the drawn colors on theme changes.
    const theme = new MutationObserver(() => {
      paletteRef.current = readPalette(stage)
      graph.nodeCanvasObject(graph.nodeCanvasObject())
    })
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-palette"] })
    const pause = () => (document.hidden || !activeRef.current ? graph.pauseAnimation() : graph.resumeAnimation())
    document.addEventListener("visibilitychange", pause)
    pause()
    return () => {
      document.removeEventListener("visibilitychange", pause)
      stage.removeEventListener("wheel", moved)
      stage.removeEventListener("pointerdown", moved)
      stage.removeEventListener("pointerleave", left)
      resize.disconnect()
      window.clearTimeout(revealTimer.current)
      theme.disconnect()
      window.clearTimeout(labelTimer.current)
      graph._destructor()
      graphRef.current = null
      delete stage.__easmNodePoint
    }
  }, [queueLabels, repositionCard, settleFit, updateLabels])

  useEffect(() => {
    const graph = graphRef.current
    if (graph) document.hidden || !active ? graph.pauseAnimation() : graph.resumeAnimation()
  }, [active])

  useEffect(() => {
    const graph = graphRef.current
    const stage = stageRef.current
    if (!graph || !stage) return
    const previousNodes = nodesRef.current
    const previousById = new Map(previousNodes.map((node) => [node.id, node] as const))
    const nodes: GraphNode[] = view.nodes.map((node) => {
      const lines = wrapLabel(graphLabel(node, textRef.current), measure, MAX_LABEL_WIDTH)
      return Object.assign(previousById.get(node.id) ?? {}, {
        id: node.id, node, kind: displayKind(node), radius: nodeRadius(node.ip_count), lines,
        labelWidth: Math.max(...lines.map(measure)), degree: index.degree.get(node.id) ?? 0,
      })
    })
    const byId = new Map(nodes.map((n) => [n.id, n]))
    if (previousNodes.length) {
      const neighbors = new Map<string, string[]>()
      for (const { source, target } of view.edges) {
        const sources = neighbors.get(source) ?? []
        const targets = neighbors.get(target) ?? []
        sources.push(target)
        targets.push(source)
        neighbors.set(source, sources)
        neighbors.set(target, targets)
      }
      const siblings = new Map([...neighbors].map(([id, ids]) => [id, ids.filter((id) => previousById.has(id)).length]))
      const root = byId.get(index.rootId ?? "") ?? previousNodes[0]
      // Grow each new branch from its connected node instead of the layout origin.
      for (const node of nodes) {
        if (Number.isFinite(node.x) && Number.isFinite(node.y)) continue
        const anchor = (neighbors.get(node.id) ?? []).map((id) => byId.get(id))
          .find((neighbor) => neighbor && Number.isFinite(neighbor.x) && Number.isFinite(neighbor.y)) ?? root
        const sibling = siblings.get(anchor.id) ?? 0
        siblings.set(anchor.id, sibling + 1)
        const outward = Math.atan2((anchor.y ?? 0) - (root.y ?? 0), (anchor.x ?? 0) - (root.x ?? 0))
        const angle = outward + sibling * Math.PI * (3 - Math.sqrt(5))
        const distance = 40 * Math.sqrt(sibling + 1)
        const branchOffset = anchor === root ? 0 : 90
        node.x = (anchor.x ?? 0) + Math.cos(outward) * branchOffset + Math.cos(angle) * distance
        node.y = (anchor.y ?? 0) + Math.sin(outward) * branchOffset + Math.sin(angle) * distance
      }
    }
    const previousLinks = graph.graphData().links
    const changedTopology =
      nodes.length !== previousNodes.length || nodes.some((node, i) => node !== previousNodes[i]) ||
      view.edges.length !== previousLinks.length ||
      view.edges.some((edge, i) => previousLinks[i].source.id !== edge.source || previousLinks[i].target.id !== edge.target)
    nodesRef.current = nodes
    drawState.current.labels = new Map()
    if (changedTopology) fitOnStop.current = !previousNodes.length || !userMoved.current
    // A hidden tab can receive more snapshots before its first fit runs.
    if (!previousNodes.length && nodes.length) {
      pendingFit.current = true
      delete stage.dataset.ready
      stage.style.opacity = "0"
      userMoved.current = false
    }
    if (changedTopology) {
      retainedViewport.current = pendingFit.current ? null : { zoom: graph.zoom(), ...graph.centerAt() }
      const links = view.edges.map((edge) => ({
        source: byId.get(edge.source)!, target: byId.get(edge.target)!, confirmed: edge.confirmed,
      }))
      stage.dataset.layouts = String(Number(stage.dataset.layouts ?? 0) + 1)
      // An empty panel can finish its simulation before the first results arrive.
      graph.warmupTicks(pendingFit.current ? 300 : 0).graphData({ nodes, links })
    } else {
      previousLinks.forEach((link, index) => { link.confirmed = view.edges[index].confirmed })
      graph.nodeCanvasObject(graph.nodeCanvasObject()).linkCanvasObject(graph.linkCanvasObject())
    }
    if (!nodes.length) {
      pendingFit.current = false
      stage.style.opacity = "1"
      stage.dataset.ready = "true"
      stage.dataset.visibleLabels = "0"
    } else if (pendingFit.current) queueMicrotask(settleFit)
    queueLabels()
    if (document.hidden || !activeRef.current) graph.pauseAnimation()
  }, [view, index.degree, index.rootId, settleFit, queueLabels])

  useEffect(() => {
    visibleRef.current = visible
    const graph = graphRef.current
    if (!graph) return
    graph.nodeVisibility(graph.nodeVisibility()).linkVisibility(graph.linkVisibility())
    queueLabels()
  // Runs after visibleRef has the revealed nodes, so their lines can be drawn.
  useEffect(() => {
    applyHighlight()
    const stage = stageRef.current
    if (stage) {
      stage.dataset.anchorId = anchor ?? ""
      stage.dataset.revealedNodes = String(revealed?.size ?? 0)
    }
    queueLabels()
  }, [anchor, revealed, visible, applyHighlight, queueLabels])

  }, [visible, queueLabels])

  useEffect(() => {
    drawState.current.collapsed = collapsed
    drawState.current.descendants = index.descendants
    if (stageRef.current) {
      stageRef.current.dataset.collapsedNodes = String(collapsed.size)
      stageRef.current.dataset.visibleNodes = String(visible.size)
    }
    queueLabels()
  }, [collapsed, index.descendants, visible, queueLabels])

  useEffect(() => {
    drawState.current.selectedId = currentSelection
    drawState.current.cardId = cardId
    queueLabels()
  }, [currentSelection, cardId, queueLabels])

  useEffect(() => {
    focusHighlightRef.current = focus?.mode === "node" ? new Set([focus.id]) : highlightIds(result.edges, focus?.id ?? null)
    applyHighlight()
    queueLabels()
  }, [focus, result.edges, queueLabels, applyHighlight])

  useEffect(() => { if (cardId) requestAnimationFrame(repositionCard) }, [cardId, repositionCard])

  const search = () => {
    setHiddenHit(null)
    // Search reads every node, not just the drawn ones: a hit inside a
    // collapsed branch must still be reachable from the search box.
    const first = searchNodes(result.nodes, query, new Set(result.nodes.map((node) => node.id)))[0]
    if (!first) {
      // A hidden type is not on the graph at all. Say so instead of
      // reporting nothing, and leave showing it to the user.
      const hidden = allNodes?.length ? searchNodes(allNodes, query, new Set(allNodes.map((node) => node.id)))[0] : undefined
      if (hidden && kindMode(modes, displayKind(hidden)) === "hide") setHiddenHit({ id: hidden.id, kind: displayKind(hidden) })
      return
    }
    const blocked = ancestorsOf(index.tree, first.id).filter((id) => collapsedRef.current.has(id))
    if (blocked.length) {
      const next = new Set(collapsedRef.current)
      for (const id of blocked) next.delete(id)
      pendingSelect.current = first.id
      onCollapseRef.current?.(next)
      return
    }
    select(first.id, false, true, "node")
  }

  // A hit whose type was just shown can land under a branch the user
  // collapsed; open that path too before selecting it.
  useEffect(() => {
    const id = pendingSelect.current
    if (!id || !index.byId.has(id)) return
    if (!visible.has(id)) {
      const blocked = ancestorsOf(index.tree, id).filter((up) => collapsedRef.current.has(up))
      if (!blocked.length) return
      const next = new Set(collapsedRef.current)
      for (const up of blocked) next.delete(up)
      onCollapseRef.current?.(next)
      return
    }
    pendingSelect.current = null
    select(id, false, true, "node")
  }, [visible, select, index.byId, index.tree])

  const showHiddenHit = () => {
    if (!hiddenHit) return
    pendingSelect.current = hiddenHit.id
    // A type merged before it was hidden comes back merged; the pending
    // selection then opens the hit's group like any collapsed branch.
    onModesChange?.(toggleKindHidden(modes, hiddenHit.kind))
    setHiddenHit(null)
  }

  const zoomBy = (step: number) => {
    const graph = graphRef.current
    if (!graph) return
    retainedViewport.current = null
    userMoved.current = true
    graph.zoom(Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, graph.zoom() + step)), 500)
  }

  const cardNode = cardId ? index.byId.get(cardId) : undefined
  return (
    <div className={cn("flex min-h-0 flex-col gap-2", expanded && "h-full max-md:min-h-[460px]")}>
      <div className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden />
        <Input type="search" aria-label={text.search} placeholder={text.searchPlaceholder} value={query} className="h-8 pl-8 text-xs"
          onChange={(e) => { setQuery(e.target.value); setHiddenHit(null) }} onKeyDown={(e) => { if (e.key === "Enter") search() }} />
      </div>
      {hiddenHit ? (
        <p role="status" data-testid="easm-hidden-hit" className="m-0 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {text.hiddenMatch(kindLabel(hiddenHit.kind, text))}
          <Button size="sm" variant="outline" className="h-6 px-2 text-xs" onClick={showHiddenHit}>{text.showKind}</Button>
        </p>
      ) : null}
      <section ref={sectionRef} aria-label={text.graph} className={cn("relative flex min-h-0 flex-col overflow-hidden rounded-xl border bg-card", expanded ? "flex-1" : "")}>
        {stats.length || hiddenKinds || mergedKinds ? (
          <p className="m-0 flex flex-wrap items-center gap-x-1 border-b px-3 py-2.5 text-[11px] text-muted-foreground">
            {stats.map(([count, label], i) => (
              <span key={label} className="whitespace-nowrap">
                {i ? <span aria-hidden className="mx-1.5">·</span> : null}
                <b className="text-xs font-semibold text-foreground tabular-nums">{count}</b> {label}
              </span>
            ))}
            {/* Never leave the user wondering where nodes went: name what the
                type choice took away and offer the way back. */}
            {hiddenKinds || mergedKinds ? (
              <span data-testid="easm-kind-status" className="ml-auto flex items-center gap-1.5 whitespace-nowrap">
                {hiddenKinds ? <span>{text.hiddenKinds(hiddenKinds)}</span> : null}
                {hiddenKinds && mergedKinds ? <span aria-hidden>·</span> : null}
                {mergedKinds ? <span>{text.mergedKinds(mergedKinds)}</span> : null}
                <button type="button" className="text-primary underline-offset-2 hover:underline" onClick={() => onModesChange?.(SHOW_ALL_KINDS)}>{text.resetKinds}</button>
              </span>
            ) : null}
          </p>
        ) : null}
        <div className={cn("relative", expanded ? "min-h-0 flex-1" : "h-[460px]")}>
          {/* Hidden until the first fit (settleFit reveals it): the frames
              between mount and fit would otherwise paint whatever node sits at
              the origin. */}
          <div ref={stageRef} data-testid="easm-graph" role="group" aria-label={text.graphNetwork} className="absolute inset-0 overflow-hidden" style={{ opacity: 0 }}>
            <div ref={canvasMountRef} className="absolute inset-0" />
          </div>
          {!view.nodes.length ? loading ? (
            <div role="progressbar" aria-label={text.graphLoading} className="pointer-events-none absolute inset-0 flex items-center justify-center text-muted-foreground">
              <Loader2 className="size-5 motion-safe:animate-spin" aria-hidden />
            </div>
          ) : <p className="pointer-events-none absolute inset-0 m-0 grid place-items-center text-xs text-muted-foreground">{text.graphEmpty}</p> : null}
          <div className="pointer-events-none absolute inset-x-3 top-3 z-10 flex justify-between gap-2">
            <div role="group" aria-label={text.graphActions} className="flex shrink-0 items-start gap-1.5 [&>button]:pointer-events-auto">
              {!mobile ? <>
                <button type="button" className={toolButton} aria-label={text.zoomInGraph} title={text.zoomIn} onClick={() => zoomBy(0.3)}><MaskIcon src={enlargeIcon} /></button>
                <button type="button" className={toolButton} aria-label={text.zoomOutGraph} title={text.zoomOut} onClick={() => zoomBy(-0.3)}><MaskIcon src={shrinkIcon} /></button>
              </> : null}
              <button type="button" className={toolButton} aria-label={text.fit} title={text.fit} onClick={fit}><MaskIcon src={fitIcon} /></button>
              {onModesChange && legend.length ? <MergeAllButton kinds={legend} modes={modes} onChange={onModesChange} className={toolButton} /> : null}
            </div>
            {legend.length ? <KindLegend kinds={legend} counts={counts} modes={modes} onChange={onModesChange} /> : null}
          </div>
        </div>
        {cardNode ? (
          <NodeCard key={cardNode.id} ref={mobile ? undefined : cardRef}
            className={mobile ? "bottom-3 left-3 max-h-[400px]" : undefined}
            node={cardNode} index={index}
            // Touch has no hover for the canvas badge, so the phone's card keeps
            // the fold control; on the desktop the badge is the one affordance.
            collapse={mobile && (index.descendants.get(cardNode.id) ?? 0) > 0 ? {
              collapsed: collapsed.has(cardNode.id),
              count: index.descendants.get(cardNode.id) ?? 0,
              onToggle: () => toggleCollapse(cardNode.id),
            } : undefined}
            onSelect={(id) => select(id, true, true)} onClose={() => { setCardId(null); setFocus(null) }} />
        ) : null}
      </section>
    </div>
  )
}
