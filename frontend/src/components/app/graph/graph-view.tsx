import ForceGraph from "force-graph"
import { Maximize, Maximize2, Minus, Plus } from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"
import type { Ring } from "../../../lib/graph/analysis"
import { cn } from "../../../lib/cn"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../../ui/tooltip"
import {
  badgeAt, badgeBox, drawLabels, drawLink, drawNode, drawPointerArea, drawRelations, NODE_RADIUS, parallelLinkBends, truncateLabel,
  type CanvasLink, type CanvasNode, type DrawState, type Palette,
} from "./graph-canvas"
import { KindLegend, MergeAllButton, ResetKindsButton, type InstallOverlayBack, type KindLegendText, type ViewLegendItem } from "./kind-legend"
import { ANCHOR_SLOT, SLOT_ICONS, slotToken, tokenAlpha, tokenColor } from "./kind-style"
import {
  branchIds, kindVisible, relatedTo, SHOW_ALL_KINDS, splitEdges, visibleAncestor,
  type KindModes, type SubjectTree,
} from "../../../lib/graph/view-model"

export type { ViewLegendItem }
export interface ViewNode { id: string; label: string; slot: number; ring: Ring; kind?: string; group?: number }
export interface ViewLink {
  id: string; from: string; to: string; label?: string; retracted: boolean
  scope?: true; unverifiedLegacyReplay?: boolean; classification?: true
}
export interface GraphSource { tree: SubjectTree; edges: readonly ViewLink[] }

const MIN_ZOOM = 0.05
const MAX_ZOOM = 1.5
const FLOW_FRAME_MS = 80
/** Pointer travel that still counts as a badge click rather than a drag. */
const DRAG_SLOP = 6
const NO_BRANCH = new Set<string>()
/** Dash units the flowing ring advances per frame. */
const FLOW_STEP = 0.6

function readPalette(element: Element): Palette {
  return {
    text: tokenColor(element, "--foreground"),
    muted: tokenColor(element, "--muted-foreground"),
    background: tokenColor(element, "--card"),
    edge: tokenColor(element, "--easm-edge"),
    highlight: tokenColor(element, "--easm-highlight"),
    relation: tokenColor(element, "--primary"),
    slot: (slot) => tokenColor(element, slotToken(slot)),
    rootRing: (slot, alpha) => tokenAlpha(element, slotToken(slot), alpha),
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

/** Test hook: where each painted subject sits on screen and which ring it wears,
 *  so a browser test can click a node and read its state off a canvas. */
export interface GraphSceneNode {
  id: string
  ring: Ring
  x: number
  y: number
  radius: number
  /** Where the fold badge sits on screen, when that node has one. */
  badge?: { x: number; y: number }
}

export interface GraphStageElement extends HTMLDivElement {
  __graphScene?: () => GraphSceneNode[]
  __graphLinks?: () => { from: string; to: string; scope: boolean; unverifiedLegacyReplay?: true }[]
  __graphHidden?: () => string[]
  /** The task or project anchor, where it sits and which subjects it ties. */
  __graphAnchor?: () => (GraphSceneNode & { label: string; root: boolean; ties: string[] }) | null
}

const toolButton = "focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-foreground grid size-7 place-items-center rounded-md border bg-card/95 text-muted-foreground shadow-sm hover:border-primary hover:text-primary"
/** The link legend is words, not artwork, so it keeps a readable backing. */
const legendText = "m-0 flex min-w-0 list-none flex-wrap justify-end gap-x-3 gap-y-1 rounded-md border bg-card/95 px-2 py-1 text-xs text-card-foreground"

export function GraphView({ nodes, links, highlighted, selected, active = true, height = 280, fill = false, legend, linkLegend, text, modes, fixedKind, tree, source, groups, folded, hiddenByCollapse, descendants, drawn, installOverlayBack, onSelect, onExpand, onToggleKind, onMergeKind, onMergeAllKinds, onShowAllKinds, onToggleFold }: {
  nodes: readonly ViewNode[]
  links: readonly ViewLink[]
  highlighted: ReadonlySet<string>
  selected: string | null
  active?: boolean
  height?: number
  /** Fill the parent instead of using a fixed height. The enlarged dialog uses this. */
  fill?: boolean
  legend: readonly ViewLegendItem[]
  linkLegend?: { name: string; entries: readonly { kind: "scope" | "unverified"; label: string }[] }
  text: KindLegendText & {
    graph: string; empty: string; fit: string; zoomIn: string; zoomOut: string; expand?: string
  }
  /** Per-kind display choice. Without it every catalog kind is shown unmerged. */
  modes?: KindModes
  /** A kind that holds only the anchor root: never hidden or merged away. */
  fixedKind?: string
  /** The spanning forest hover and folding read. Folding is a view of the same
   *  records, so the two canvases share it instead of deriving their own. */
  tree?: SubjectTree
  /** The unmerged graph before kind grouping: hover reads real ties from it. */
  source?: GraphSource
  /** Group node ids → kind they classify, so hover knows which nodes are groups. */
  groups?: ReadonlyMap<string, string>
  folded?: ReadonlySet<string>
  /** Nodes currently hidden by a collapsed branch or folded kind group. */
  hiddenByCollapse?: ReadonlySet<string>
  descendants?: ReadonlyMap<string, number>
  /** Node ids to paint. Everything else keeps its settled layout position. */
  drawn?: ReadonlySet<string>
  installOverlayBack?: InstallOverlayBack
  onSelect: (id: string | null) => void
  onExpand?: () => void
  onToggleKind?: (kind: string) => void
  onMergeKind?: (kind: string) => void
  onMergeAllKinds?: () => void
  onShowAllKinds?: () => void
  onToggleFold?: (id: string) => void
}) {
  const reducedMotion = usePrefersReducedMotion()
  const stageRef = useRef<HTMLDivElement>(null)
  const [hoverTip, setHoverTip] = useState<{ id: string; label: string; left: number; top: number; size: number }>()
  const mountRef = useRef<HTMLDivElement>(null)
  const graphRef = useRef<InstanceType<typeof ForceGraph<CanvasNode, CanvasLink>> | null>(null)
  const nodesRef = useRef<CanvasNode[]>([])
  const nodeKindRef = useRef<Map<string, string>>(new Map())
  const realViewPairsRef = useRef<Set<string>>(new Set())
  const relationLinksRef = useRef<CanvasLink[]>([])
  const paletteRef = useRef<Palette | null>(null)
  const drawState = useRef<DrawState>({ rootId: tree?.rootId ?? null, highlighted: new Set(), selected: null, hovered: null, phase: 0 })
  // The mount effect owns the canvas for its whole lifetime, so the tree and
  // unmerged source it reads on hover travel by ref instead of remounting.
  const treeRef = useRef<SubjectTree | undefined>(tree)
  treeRef.current = tree
  const sourceRef = useRef<GraphSource | undefined>(source)
  sourceRef.current = source
  const groupsRef = useRef<ReadonlyMap<string, string> | undefined>(groups)
  groupsRef.current = groups
  const modesRef = useRef<KindModes | undefined>(modes)
  modesRef.current = modes
  const fixedKindRef = useRef<string | undefined>(fixedKind)
  fixedKindRef.current = fixedKind
  const drawnRef = useRef<ReadonlySet<string> | undefined>(drawn)
  drawnRef.current = drawn
  const hiddenByCollapseRef = useRef<ReadonlySet<string> | undefined>(hiddenByCollapse)
  hiddenByCollapseRef.current = hiddenByCollapse
  /** Hover anchor whose revealed collapsed neighbours stay visible while the
   *  pointer rests on the anchor or any node it revealed, matching EASM. */
  const anchorRef = useRef<string | null>(null)
  const revealedRef = useRef<Set<string>>(new Set())
  /** A badge click must not also read as a background click that clears the selection. */
  const swallowedClick = useRef(false)
  const userMoved = useRef(false)
  const fitOnStop = useRef(false)
  const pendingFit = useRef(false)
  const retainedViewport = useRef<{ zoom: number; x: number; y: number } | null>(null)
  const activeRef = useRef(active)
  activeRef.current = active
  const onSelectRef = useRef(onSelect)
  onSelectRef.current = onSelect
  const onFoldRef = useRef(onToggleFold)
  onFoldRef.current = onToggleFold
  const flowing = !reducedMotion && nodes.some((node) => node.ring === "doing")

  const repaint = useCallback(() => {
    const graph = graphRef.current
    if (!graph) return
    graph.nodeVisibility(graph.nodeVisibility()).linkVisibility(graph.linkVisibility()).nodeCanvasObject(graph.nodeCanvasObject())
  }, [])

  const projectHoverTip = useCallback((node: CanvasNode | undefined) => {
    if (!node?.fullLabel) {
      setHoverTip(undefined)
      return
    }
    const stage = stageRef.current
    const graph = graphRef.current
    const point = graph?.graph2ScreenCoords?.(node.x ?? 0, node.y ?? 0)
    const zoom = graph?.zoom?.()
    const radius = Math.max(8, (node.radius ?? NODE_RADIUS) * (typeof zoom === "number" && Number.isFinite(zoom) ? zoom : 1))
    const stageWidth = stage?.clientWidth ?? 0
    const stageHeight = stage?.clientHeight ?? 0
    const cx = point && Number.isFinite(point.x) ? point.x : stageWidth / 2
    const cy = point && Number.isFinite(point.y) ? point.y : stageHeight / 2
    const size = Math.round(radius * 2)
    const maxLeft = stageWidth > 0 ? Math.max(0, stageWidth - size) : Infinity
    const maxTop = stageHeight > 0 ? Math.max(0, stageHeight - size) : Infinity
    const left = Math.round(Math.max(0, Math.min(maxLeft, cx - radius)))
    const top = Math.round(Math.max(0, Math.min(maxTop, cy - radius)))
    setHoverTip((prev) =>
      prev && prev.id === node.id && prev.label === node.fullLabel && prev.left === left && prev.top === top && prev.size === size
        ? prev
        : { id: node.id, label: node.fullLabel!, left, top, size },
    )
  }, [])

  /** Recompute hover anchor, temporarily revealed collapsed neighbours, real
   *  unmerged ties (`litEdges` / `pathLinks`) and cross-branch relations,
   *  matching EASM's `AssetGraph.applyHighlight`. Only a fresh node entry
   *  (`fresh = true`) sets a new reveal anchor, so folding a branch under the
   *  pointer ends the preview instead of immediately revealing it again. */
  const applyHover = useCallback((hoveredId: string | null, fresh = false) => {
    const stage = stageRef.current
    const byId = new Map(nodesRef.current.map((node) => [node.id, node] as const))
    const baseDrawn = drawnRef.current
    const prevHovered = drawState.current.hovered
    const isCurrentlyVisible = (id: string) =>
      !baseDrawn || baseDrawn.has(id) || revealedRef.current.has(id)
    const hoveredNode = hoveredId && isCurrentlyVisible(hoveredId) ? byId.get(hoveredId) : undefined
    const activeId = hoveredNode?.id ?? null
    drawState.current.hovered = activeId
    projectHoverTip(hoveredNode)

    if (activeId === null) {
      anchorRef.current = null
    } else if (fresh && activeId !== prevHovered && activeId !== anchorRef.current && !revealedRef.current.has(activeId)) {
      anchorRef.current = activeId
    }
    if (anchorRef.current && baseDrawn && !baseDrawn.has(anchorRef.current)) {
      anchorRef.current = null
    }

    const src = sourceRef.current
    const anchor = anchorRef.current
    const isAnchorGroup = anchor !== null && groupsRef.current?.has(anchor) === true
    const direct = src && anchor && !isAnchorGroup ? relatedTo(src.tree, src.edges, anchor) : null
    const collapsedHiddenSet = hiddenByCollapseRef.current
    const activeModes = modesRef.current
    const nextRevealed = new Set<string>()
    if (direct && collapsedHiddenSet?.size) {
      for (const id of direct.ids) {
        if (!collapsedHiddenSet.has(id)) continue
        const kind = nodeKindRef.current.get(id)
        if (id !== src?.tree.rootId && kind && activeModes && !kindVisible(activeModes, kind, fixedKindRef.current)) continue
        if (byId.has(id)) nextRevealed.add(id)
      }
    }
    revealedRef.current = nextRevealed
    for (const node of nodesRef.current) {
      node.hidden = baseDrawn ? !(baseDrawn.has(node.id) || nextRevealed.has(node.id)) : false
    }

    const effectiveDrawn = new Set<string>()
    for (const node of nodesRef.current) if (!node.hidden) effectiveDrawn.add(node.id)
    const held = activeId !== null && (activeId === anchor || nextRevealed.has(activeId))
    const target = held ? anchor : activeId ?? anchor
    const isTargetGroup = target !== null && groupsRef.current?.has(target) === true
    const related = src && target && !isTargetGroup ? relatedTo(src.tree, src.edges, target, effectiveDrawn) : null
    if (related) {
      const branchSet = new Set<string>()
      const viewTree = treeRef.current
      for (const id of related.ids) {
        const shown = effectiveDrawn.has(id) ? id : (viewTree ? visibleAncestor(viewTree, id, effectiveDrawn) : null)
        if (shown) branchSet.add(shown)
      }
      const onView = related.links.filter((link) => effectiveDrawn.has(link.from) && effectiveDrawn.has(link.to))
      const ties = onView.filter((link) => !link.relation)
      const toCanvas = (subset: typeof onView): CanvasLink[] => subset.flatMap((link) => {
        const from = byId.get(link.from), to = byId.get(link.to)
        return from && to ? [{
          source: from, target: to, retracted: link.retracted === true,
          scope: link.scope, unverifiedLegacyReplay: link.unverifiedLegacyReplay,
        }] : []
      })
      const litEdges = new Set<string>()
      const missingTies: typeof ties = []
      for (const link of ties) {
        const pair = `${link.from}\n${link.to}`
        if (realViewPairsRef.current.has(pair)) {
          litEdges.add(pair)
          litEdges.add(`${link.to}\n${link.from}`)
        } else {
          missingTies.push(link)
        }
      }
      drawState.current.branch = branchSet
      drawState.current.litEdges = litEdges
      drawState.current.pathLinks = toCanvas(missingTies)
      drawState.current.relationLinks = toCanvas(onView.filter((link) => link.relation))
      drawState.current.relationEnds = new Set()
    } else {
      const branch = treeRef.current
      const branchSet = activeId && branch ? branchIds(branch, activeId) : NO_BRANCH
      drawState.current.branch = branchSet
      drawState.current.litEdges = undefined
      drawState.current.pathLinks = []
      const activeRelations: CanvasLink[] = []
      const ends = new Set<string>()
      if (activeId) {
        for (const link of relationLinksRef.current) {
          if (link.source.hidden || link.target.hidden) continue
          if (link.source.id !== activeId && link.target.id !== activeId) continue
          activeRelations.push(link)
          const other = link.source.id === activeId ? link.target.id : link.source.id
          if (!branchSet.has(other)) ends.add(other)
        }
      }
      drawState.current.relationLinks = activeRelations
      drawState.current.relationEnds = ends
    }
    if (stage) stage.style.cursor = activeId ? "pointer" : "grab"
  }, [projectHoverTip])

  const fit = useCallback(() => {
    const graph = graphRef.current
    const painted = nodesRef.current.filter((node) => !node.hidden && Number.isFinite(node.x))
    if (!graph || !painted.length) return
    retainedViewport.current = null
    // Unpainted nodes must not widen the frame: a folded branch is not in the picture.
    graph.zoomToFit(0, 36, (node) => !node.hidden)
    if (graph.zoom() > 1) graph.zoom(1)
    repaint()
  }, [repaint])

  const settleFit = useCallback(() => {
    const stage = stageRef.current
    const mount = mountRef.current
    const graph = graphRef.current
    if (!stage || !mount || !graph) return
    if (!nodesRef.current.length) {
      pendingFit.current = false
      mount.style.opacity = "1"
      return
    }
    if (!stage.clientWidth || !stage.clientHeight || !nodesRef.current.some((node) => !node.hidden && Number.isFinite(node.x))) return
    pendingFit.current = false
    fit()
    mount.style.opacity = "1"
  }, [fit])

  const markUserMoved = useCallback(() => {
    retainedViewport.current = null
    userMoved.current = true
  }, [])

  // One graph instance per mount; data changes swap its contents.
  useEffect(() => {
    const stage = stageRef.current
    const mount = mountRef.current
    if (!stage || !mount) return
    paletteRef.current = readPalette(stage)
    const palette = () => paletteRef.current ?? readPalette(stage)
    // Icons decode once and repaint when they land; until then the disc alone
    // still names the kind by its colour.
    const icons = new Map<number, HTMLImageElement>()
    SLOT_ICONS.forEach((src, slot) => {
      const image = new Image()
      image.onload = () => repaint()
      image.src = src
      icons.set(slot, image)
    })
    drawState.current.icons = icons
    let pointerInside = false
    const entered = () => {
      if (pointerInside) return
      pointerInside = true
      // ForceGraph remembers the last hit outside the canvas. Reset it on
      // entry so a direct return to the same node emits onNodeHover again.
      graphRef.current?.enablePointerInteraction(false).enablePointerInteraction(true)
    }
    const left = () => {
      pointerInside = false
      if (!drawState.current.hovered && !anchorRef.current) return
      applyHover(null, true)
      repaint()
    }
    // Clear the saved view before ForceGraph handles the gesture on the canvas.
    stage.addEventListener("wheel", markUserMoved, { capture: true, passive: true })
    stage.addEventListener("pointerdown", markUserMoved, true)
    stage.addEventListener("pointerenter", entered)
    stage.addEventListener("pointermove", entered)
    stage.addEventListener("pointerleave", left)
    // A fold badge sits outside the disc; resolve its press/release here in
    // graph coordinates so clicking the badge toggles the fold without selecting.
    let pressed: { id: string; x: number; y: number } | null = null
    const toGraph = (event: PointerEvent) => {
      const graph = graphRef.current
      const rect = mount.getBoundingClientRect()
      return graph?.screen2GraphCoords(event.clientX - rect.left, event.clientY - rect.top)
    }
    const pressBadge = (event: PointerEvent) => {
      swallowedClick.current = false
      const graph = graphRef.current
      const point = event.button === 0 ? toGraph(event) : undefined
      const id = graph && point ? badgeAt(nodesRef.current, point.x, point.y, graph.zoom(), drawState.current) : null
      pressed = id ? { id, x: event.clientX, y: event.clientY } : null
    }
    const releaseBadge = (event: PointerEvent) => {
      const badge = pressed
      pressed = null
      // Panning the canvas starts on the same pointer, so travel cancels the fold.
      if (!badge || Math.hypot(event.clientX - badge.x, event.clientY - badge.y) > DRAG_SLOP) return
      swallowedClick.current = true
      // Folding/opening ends any active hover preview, matching EASM.
      anchorRef.current = null
      revealedRef.current = new Set()
      onFoldRef.current?.(badge.id)
    }
    stage.addEventListener("pointerdown", pressBadge, true)
    stage.addEventListener("pointerup", releaseBadge, true)
    const syncHoveredTip = () => {
      const activeHovered = drawState.current.hovered
      if (activeHovered) {
        projectHoverTip(nodesRef.current.find((node) => node.id === activeHovered))
      }
    }
    const graph = new ForceGraph<CanvasNode, CanvasLink>(mount)
      .width(stage.clientWidth).height(stage.clientHeight)
      .minZoom(MIN_ZOOM).maxZoom(MAX_ZOOM).cooldownTime(12000)
      .nodeId("id").nodeVal((n) => n.radius * 2.5)
      .nodeLabel(() => "").linkLabel(() => "")
      // Match EASM: filter hidden nodes/links directly at ForceGraph so hidden
      // branches skip hit testing and edge draw passes cleanly.
      .nodeVisibility((n) => !n.hidden)
      .linkVisibility((l) => !l.source.hidden && !l.target.hidden)
      .nodeCanvasObject((n, ctx, zoom) => drawNode(n, ctx, zoom, drawState.current, palette()))
      .linkCanvasObject((l, ctx, zoom) => drawLink(l, ctx, zoom, drawState.current, palette()))
      .nodePointerAreaPaint((n, color, ctx) => drawPointerArea(n, color, ctx, graph.zoom(), drawState.current))
      .linkPointerAreaPaint(() => {})
      .onRenderFramePost((ctx) => {
        const zoom = graph.zoom()
        const origin = graph.screen2GraphCoords(0, 0)
        const activePalette = palette()
        drawRelations(ctx, zoom, drawState.current, activePalette)
        drawLabels(ctx, zoom, nodesRef.current, {
          left: origin.x, top: origin.y,
          right: origin.x + graph.width() / zoom, bottom: origin.y + graph.height() / zoom,
        }, drawState.current, activePalette, fill)
      })
      .onNodeClick((n) => {
        if (swallowedClick.current) { swallowedClick.current = false; return }
        onSelectRef.current(n.id)
      })
      .onBackgroundClick(() => {
        // The pointer came off a fold badge; that click was not a background one.
        if (swallowedClick.current) { swallowedClick.current = false; return }
        onSelectRef.current(null)
      })
      .onNodeHover((n) => {
        applyHover(pointerInside ? (n?.id ?? null) : null, true)
        repaint()
      })
      .onZoom(() => {
        // ForceGraph auto-scales some graphData updates before painting; keep
        // the user's viewport intact across topology swaps, matching EASM.
        const retained = retainedViewport.current
        if (retained && graphRef.current) {
          retainedViewport.current = null
          graphRef.current.zoom(retained.zoom).centerAt(retained.x, retained.y)
        }
        syncHoveredTip()
      })
      .onNodeDrag((n) => {
        if (n && drawState.current.hovered === n.id) projectHoverTip(n)
      })
      .onNodeDragEnd((n) => {
        if (n && drawState.current.hovered === n.id) projectHoverTip(n)
      })
      // The layout takes seconds to settle; framing it only then leaves the
      // first seconds showing an empty corner.
      .onEngineTick(() => {
        if (pendingFit.current) settleFit()
        syncHoveredTip()
      })
      .onEngineStop(() => {
        if (pendingFit.current || (fitOnStop.current && !userMoved.current)) settleFit()
        fitOnStop.current = false
        syncHoveredTip()
      })
    graph.d3Force("charge")?.strength(-220)
    graph.d3Force("link")?.distance(70)
    graph.d3Force("center")?.strength(0.1)
    graphRef.current = graph
    const sceneNode = (node: CanvasNode) => {
      const point = graph.graph2ScreenCoords(node.x ?? 0, node.y ?? 0)
      const box = !node.hidden && drawState.current.descendants?.get(node.id) ? badgeBox(node, graph.zoom()) : undefined
      const badge = box ? graph.graph2ScreenCoords(box.x, box.y) : undefined
      // The disc radius on screen, so a reader can sample the colour beside the icon.
      return { id: node.id, ring: node.ring, x: point.x, y: point.y, radius: node.radius * graph.zoom(), ...(badge ? { badge } : {}) }
    }
    // The scene and link hooks read the records; the task anchor and its
    // dashed ties have their own hook.
    const isAnchor = (node: CanvasNode) => node.slot === ANCHOR_SLOT
    ;(stage as GraphStageElement).__graphScene = () => nodesRef.current.filter((node) => !isAnchor(node)).map(sceneNode)
    ;(stage as GraphStageElement).__graphAnchor = () => {
      const anchor = nodesRef.current.find(isAnchor)
      if (!anchor) return null
      const ties = graph.graphData().links.filter((link) => link.source.id === anchor.id).map((link) => link.target.id)
      return { ...sceneNode(anchor), label: anchor.label, root: drawState.current.rootId === anchor.id, ties }
    }
    ;(stage as GraphStageElement).__graphHidden = () => nodesRef.current.filter((node) => node.hidden).map((node) => node.id)
    ;(stage as GraphStageElement).__graphLinks = () => graph.graphData().links.filter((link) => !isAnchor(link.source)).map((link) => ({
      from: link.source.id, to: link.target.id, scope: link.scope === true,
      ...(link.unverifiedLegacyReplay ? { unverifiedLegacyReplay: true as const } : {}),
    }))
    const resize = new ResizeObserver(() => {
      if (!stage.clientWidth || !stage.clientHeight || (graph.width() === stage.clientWidth && graph.height() === stage.clientHeight)) return
      graph.width(stage.clientWidth).height(stage.clientHeight)
      if (pendingFit.current || (fitOnStop.current && !userMoved.current)) settleFit()
      else if (!userMoved.current) fit()
    })
    resize.observe(stage)
    const theme = new MutationObserver(() => { paletteRef.current = readPalette(stage); repaint() })
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-palette"] })
    const pause = () => (document.hidden || !activeRef.current ? graph.pauseAnimation() : graph.resumeAnimation())
    document.addEventListener("visibilitychange", pause)
    pause()
    return () => {
      document.removeEventListener("visibilitychange", pause)
      stage.removeEventListener("wheel", markUserMoved, true)
      stage.removeEventListener("pointerdown", markUserMoved, true)
      stage.removeEventListener("pointerenter", entered)
      stage.removeEventListener("pointermove", entered)
      stage.removeEventListener("pointerleave", left)
      stage.removeEventListener("pointerdown", pressBadge, true)
      stage.removeEventListener("pointerup", releaseBadge, true)
      resize.disconnect()
      theme.disconnect()
      delete (stage as GraphStageElement).__graphScene
      delete (stage as GraphStageElement).__graphLinks
      delete (stage as GraphStageElement).__graphHidden
      graph._destructor()
      graphRef.current = null
    }
  }, [applyHover, fill, fit, markUserMoved, repaint, settleFit])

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
    nodeKindRef.current = new Map(nodes.flatMap((node) => node.kind ? [[node.id, node.kind] as const] : []))
    const next: CanvasNode[] = nodes.map((node) => Object.assign(previous.get(node.id) ?? {}, {
      id: node.id, label: truncateLabel(node.label), fullLabel: node.label, slot: node.slot, ring: node.ring, radius: NODE_RADIUS,
      group: node.group, hidden: drawn ? !drawn.has(node.id) : false,
    }))
    const byId = new Map(next.map((node) => [node.id, node] as const))
    const { treeEdges, relationEdges } = tree ? splitEdges(tree, links) : { treeEdges: links, relationEdges: [] as readonly ViewLink[] }
    const realPairs = new Set<string>()
    for (const link of treeEdges) {
      if (link.classification) continue
      realPairs.add(`${link.from}\n${link.to}`)
      realPairs.add(`${link.to}\n${link.from}`)
    }
    realViewPairsRef.current = realPairs
    const toCanvasLinks = (subset: readonly ViewLink[]) => {
      const bends = parallelLinkBends(subset)
      return subset.flatMap((link) => {
        const source = byId.get(link.from)
        const target = byId.get(link.to)
        return source && target ? [{ source, target, bend: bends.get(link.id), retracted: link.retracted,
          scope: link.scope, unverifiedLegacyReplay: link.unverifiedLegacyReplay }] : []
      })
    }
    const edges = toCanvasLinks(treeEdges)
    relationLinksRef.current = toCanvasLinks(relationEdges)
    drawState.current.rootId = tree?.rootId ?? null
    if (previous.size) {
      const neighbors = new Map<string, string[]>()
      for (const edge of edges) {
        const fromList = neighbors.get(edge.source.id) ?? []
        const toList = neighbors.get(edge.target.id) ?? []
        fromList.push(edge.target.id)
        toList.push(edge.source.id)
        neighbors.set(edge.source.id, fromList)
        neighbors.set(edge.target.id, toList)
      }
      const siblings = new Map([...neighbors].map(([id, ids]) => [id, ids.filter((nid) => previous.has(nid)).length]))
      const root = byId.get(tree?.rootId ?? "") ?? next[0]
      // Grow each new branch outward from its connected node in a golden-angle
      // spiral instead of random jitter, matching EASM.
      for (const node of next) {
        if (Number.isFinite(node.x) && Number.isFinite(node.y)) continue
        const anchor = (neighbors.get(node.id) ?? []).map((id) => byId.get(id))
          .find((neighbor) => neighbor && Number.isFinite(neighbor.x) && Number.isFinite(neighbor.y)) ?? root
        if (!anchor) continue
        const sibling = siblings.get(anchor.id) ?? 0
        siblings.set(anchor.id, sibling + 1)
        const outward = Math.atan2((anchor.y ?? 0) - (root?.y ?? 0), (anchor.x ?? 0) - (root?.x ?? 0))
        const angle = outward + sibling * Math.PI * (3 - Math.sqrt(5))
        const distance = 40 * Math.sqrt(sibling + 1)
        const branchOffset = anchor === root ? 0 : 50
        node.x = (anchor.x ?? 0) + Math.cos(outward) * branchOffset + Math.cos(angle) * distance
        node.y = (anchor.y ?? 0) + Math.sin(outward) * branchOffset + Math.sin(angle) * distance
      }
    }
    const before = graph.graphData()
    const changed = next.length !== before.nodes.length || next.some((node, i) => node !== before.nodes[i]) ||
      edges.length !== before.links.length ||
      edges.some((edge, i) => before.links[i].source.id !== edge.source.id || before.links[i].target.id !== edge.target.id)
    nodesRef.current = next
    const stage = stageRef.current
    const mount = mountRef.current
    if (!before.nodes.length && next.length) {
      pendingFit.current = true
      userMoved.current = false
      if (stage && mount && stage.clientWidth && stage.clientHeight) {
        mount.style.opacity = "0"
      }
    }
    if (changed) {
      fitOnStop.current = !before.nodes.length || !userMoved.current
      if (pendingFit.current) {
        retainedViewport.current = null
      } else {
        const zoom = graph.zoom()
        const center = graph.centerAt()
        retainedViewport.current = typeof zoom === "number" && center && typeof center.x === "number" && typeof center.y === "number"
          ? { zoom, x: center.x, y: center.y } : null
      }
      graph.warmupTicks(pendingFit.current ? 300 : 0).graphData({ nodes: next, links: edges })
    } else {
      before.links.forEach((link, i) => {
        link.bend = edges[i].bend
        link.retracted = edges[i].retracted
        link.scope = edges[i].scope
        link.unverifiedLegacyReplay = edges[i].unverifiedLegacyReplay
      })
    }
    applyHover(drawState.current.hovered)
    if (!next.length || pendingFit.current) settleFit()
    repaint()
  }, [nodes, links, drawn, tree, source, groups, hiddenByCollapse, modes, applyHover, repaint, settleFit])

  useEffect(() => {
    drawState.current.highlighted = new Set(highlighted)
    drawState.current.selected = selected
    repaint()
  }, [highlighted, selected, repaint])

  // Folds and badges are view state of the same settled nodes, so they repaint
  // without touching the layout.
  useEffect(() => {
    drawState.current.folded = folded
    drawState.current.descendants = descendants
    repaint()
  }, [folded, descendants, repaint])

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
    markUserMoved()
    graph.zoom(Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, graph.zoom() + step)), 300)
  }

  const activeModes = modes ?? SHOW_ALL_KINDS
  const legendKinds = legend.map(({ kind }) => kind)

  return (
    <div className={cn("relative flex flex-col overflow-hidden rounded-xl border bg-card", fill ? "h-full min-h-0" : "shrink-0")}>
      {/* A wrapped legend must leave room for the graph, especially on a phone. */}
      <div className="relative z-10 flex shrink-0 flex-wrap items-start justify-between gap-x-[12px] gap-y-[8px] p-2">
        <div className="flex max-w-full flex-wrap gap-x-[6px] gap-y-[8px]">
          <button type="button" className={toolButton} aria-label={text.zoomIn} title={text.zoomIn} onClick={() => zoomBy(0.3)}><Plus className="size-4" aria-hidden /></button>
          <button type="button" className={toolButton} aria-label={text.zoomOut} title={text.zoomOut} onClick={() => zoomBy(-0.3)}><Minus className="size-4" aria-hidden /></button>
          <button type="button" className={toolButton} aria-label={text.fit} title={text.fit} onClick={() => { userMoved.current = false; fit() }}><Maximize className="size-4" aria-hidden /></button>
          {onExpand && text.expand ? <button type="button" className={toolButton} aria-label={text.expand} title={text.expand} onClick={onExpand}><Maximize2 className="size-4" aria-hidden /></button> : null}
          {onMergeAllKinds ? <MergeAllButton kinds={legendKinds} modes={activeModes} fixedKind={fixedKind} text={text} onClick={onMergeAllKinds} className={toolButton} /> : null}
          {onShowAllKinds ? <ResetKindsButton kinds={legendKinds} modes={activeModes} fixedKind={fixedKind} text={text} onClick={onShowAllKinds} className={toolButton} /> : null}
        </div>
        <div className="flex min-w-0 max-w-full flex-col items-end gap-[4px]">
          <KindLegend legend={legend} modes={activeModes} fixedKind={fixedKind} text={text}
            active={active} installOverlayBack={installOverlayBack} onToggleKind={onToggleKind} onMergeKind={onMergeKind} />
          {linkLegend && linkLegend.entries.length > 0 && (
            <ul role="list" aria-label={linkLegend.name} className={legendText}>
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
      <div ref={stageRef} role="group" aria-label={text.graph} data-testid="graph-stage"
        data-flowing={flowing ? "true" : "false"} className={cn("relative overflow-hidden", fill ? "min-h-0 flex-1" : "shrink-0")}
        style={fill ? undefined : { height, minHeight: height }}>
        <div ref={mountRef} className="absolute inset-0" />
        {!fill && active && hoverTip && (
          <TooltipProvider>
            <Tooltip key={hoverTip.id} defaultOpen>
              <TooltipTrigger asChild>
                <span
                  data-testid="graph-hover-anchor"
                  className="pointer-events-none absolute"
                  style={{ left: hoverTip.left, top: hoverTip.top, width: hoverTip.size, height: hoverTip.size }}
                />
              </TooltipTrigger>
              <TooltipContent
                side="top"
                sideOffset={8}
                sticky="always"
                collisionBoundary={stageRef.current}
                collisionPadding={8}
                aria-label={hoverTip.label}
                className="pointer-events-none max-w-[min(22rem,var(--radix-tooltip-content-available-width))] whitespace-pre-wrap wrap-anywhere"
              >
                <span data-testid="graph-hover-name">{hoverTip.label}</span>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )}
        {!nodes.length ? <p className="pointer-events-none absolute inset-0 m-0 grid place-items-center px-6 text-center text-xs text-muted-foreground">{text.empty}</p> : null}
      </div>
    </div>
  )
}
