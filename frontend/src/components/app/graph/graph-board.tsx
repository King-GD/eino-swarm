import { Maximize2, X } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../ui/dialog"
import { ringStates, todoFootprint, todosForSubject } from "../../../lib/graph/analysis"
import { kindName, kindSlot } from "../../../lib/graph/kinds"
import { GRAPH_SCOPE_RELATION, graphPicture } from "../../../lib/graph/picture"
import { isCorrectableGraphLink, isStoredGraphSubject, type GraphCorrectionDraft } from "../../../lib/graph/corrections"
import type { GraphSubject, GraphView as GraphData } from "../../../lib/graph/types"
import type { GraphTranslate } from "../../../lib/messages-graph"
import {
  collapsedHidden, descendantCounts, drawnIds, kindCounts, mergeGroups, subjectTree, toggleCollapsed,
  toggleKindMerged, toggleKindVisible, visibleAncestor, mergeAllKinds, SHOW_ALL_KINDS, type KindModes,
} from "../../../lib/graph/view-model"
import { GraphView, type ViewLink, type ViewNode } from "./graph-view"
import { SubjectDetail } from "./subject-detail"
import { TodoList } from "./todo-list"

/** No fold and no switched-off kind: the picture the records alone describe. */
const OPEN_VIEW = new Set<string>()

/** The desktop and phone draw the same snapshot. The scope node groups
 *  disconnected records by ownership and stays outside subject details,
 *  to-do highlights and counts of stored links. */
export function GraphBoard({ view, scope, runningTurnId, visible = true, connected = true, t, onCorrect, highlightedLinkId }: {
  view: GraphData
  scope: "task" | "project"
  runningTurnId?: string
  visible?: boolean
  connected?: boolean
  t: GraphTranslate
  onCorrect?: (draft: GraphCorrectionDraft) => void
  highlightedLinkId?: string
}) {
  const [selected, setSelected] = useState<string | null>(null)
  const [focusedTodo, setFocusedTodo] = useState<string | null>(null)
  const [expanded, setExpanded] = useState(false)
  // Folding and switching a kind off are views of the same saved records. They
  // live here because the side panel and the enlarged dialog draw one picture.
  const [modes, setModes] = useState<KindModes>(SHOW_ALL_KINDS)
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(OPEN_VIEW)
  const graph = useMemo(() => graphPicture({ subjects: view.subjects, links: view.links }), [view.subjects, view.links])
  const { subjects, links } = graph
  const todos = useMemo(() => [...view.todos].sort((a, b) => a.position - b.position), [view.todos])
  const scopeLabel = t(scope === "task" ? "graph.taskScope" : "graph.projectScope")
  const picture = usePicture(graph, todos, runningTurnId, focusedTodo, scopeLabel)
  const highlighted = useMemo(() => {
    const edge = links.find((link) => link.id === highlightedLinkId)
    return edge ? new Set([...picture.highlighted, edge.from, edge.to]) : picture.highlighted
  }, [highlightedLinkId, links, picture.highlighted])
  const scopeDescription = picture.edges.some((edge) => edge.scope) ? t("graph.scopeLinks") : undefined
  const linkLegendEntries: { kind: "scope" | "unverified"; label: string }[] = []
  if (scopeDescription) linkLegendEntries.push({ kind: "scope", label: t("graph.scopeLink") })
  if (picture.edges.some((edge) => edge.unverifiedLegacyReplay)) {
    linkLegendEntries.push({ kind: "unverified", label: t("graph.unverifiedReplayLink") })
  }
  // A merged kind is drawn as one node that quotes its member count; the rest
  // of the picture (counts, names, details) still reads the saved subjects.
  const merged = useMemo(() => mergeGroups(
    picture.nodes.map((node) => ({ id: node.id, kind: node.kind, scope: node.scope })),
    picture.edges, modes,
  ), [picture.nodes, picture.edges, modes])
  // A merged edge that matches a saved link keeps its flags; one the merge
  // created (two members of the same group) is a plain relation.
  const canvasEdges = useMemo<ViewLink[]>(() => merged.edges.map((edge) => {
    const original = picture.edges.find((painted) => painted.from === edge.from && painted.to === edge.to)
    return original ?? { id: `${edge.from}-${edge.to}`, from: edge.from, to: edge.to, retracted: false }
  }), [merged.edges, picture.edges])
  const canvasNodes = useMemo<ViewNode[]>(() => merged.nodes.map((node) => {
    const original = picture.nodes.find((painted) => painted.id === node.id)
    if (original) return original
    const kind = node.kind ?? ""
    return {
      id: node.id, kind, slot: kindSlot(kind), ring: "settled",
      label: `${kindName(kind, t.locale)} · ${node.group ?? 0}`, group: node.group ?? 0,
    }
  }), [merged.nodes, picture.nodes, t.locale])
  const fold = useMemo(() => {
    const tree = subjectTree(
      canvasNodes.map((node) => ({ id: node.id, kind: node.kind ?? "", scope: node.scope })),
      canvasEdges,
    )
    const hidden = collapsedHidden(tree, collapsed)
    // The tree's root stays drawn: a picture with no anchor says nothing.
    return { tree, hidden, counts: descendantCounts(tree), drawn: drawnIds(canvasNodes, modes, hidden, tree.rootId) }
  }, [canvasNodes, canvasEdges, collapsed, modes])
  const legend = useMemo(() => {
    const counts = kindCounts(picture.nodes)
    return [...new Set(subjects.map((subject) => subject.kind))]
      .sort((a, b) => kindSlot(a) - kindSlot(b))
      .map((kind) => ({ kind, label: kindName(kind, t.locale), count: counts.get(kind) ?? 0 }))
  }, [subjects, picture.nodes, t.locale])
  const toggleKind = (kind: string) => setModes((current) => toggleKindVisible(current, kind))
  const mergeKind = (kind: string) => setModes((current) => toggleKindMerged(current, kind))
  const mergeAll = () => setModes((current) => mergeAllKinds(current, legend.map((entry) => entry.kind)))
  const showAllKinds = () => setModes(SHOW_ALL_KINDS)
  const toggleFold = (id: string) => setCollapsed((current) => toggleCollapsed(current, id))
  // A selection never points at a node the canvas stopped painting.
  useEffect(() => {
    setSelected((current) => (current && !fold.drawn.has(current)
      ? visibleAncestor(fold.tree, current, fold.drawn) : current))
  }, [fold])
  const truncated = view.more && view.subjects.length < view.total
  const selectedSubject = subjects.find((subject) => subject.id === selected)
  const subjectIDs = useMemo(() => new Set(subjects.filter(isStoredGraphSubject).map((subject) => subject.id)), [subjects])
  const relationships = selectedSubject ? links.filter((link) => link.rel !== GRAPH_SCOPE_RELATION &&
    (link.from === selectedSubject.id || link.to === selectedSubject.id)) : []
  const shownTodos = selectedSubject ? todosForSubject(selectedSubject, todos) : todos
  const select = (id: string | null) => { setSelected(id); if (id) setFocusedTodo(null) }
  const focus = (id: string | null) => { setFocusedTodo(id); if (id) setSelected(null) }

  const canvas = (large: boolean) => (
    <GraphView nodes={canvasNodes} links={canvasEdges} highlighted={highlighted} selected={selected}
      active={visible && (large ? expanded : !expanded)} fill={large} legend={legend}
      modes={modes} tree={fold.tree} folded={collapsed} descendants={fold.counts} drawn={fold.drawn}
      onToggleKind={toggleKind} onMergeKind={mergeKind} onMergeAllKinds={mergeAll} onShowAllKinds={showAllKinds} onToggleFold={toggleFold}
      linkLegend={{ name: t("graph.linkLegend"), entries: linkLegendEntries }}
      text={{
        graph: t("graph.graph"), legend: t("graph.legend"), empty: t("graph.empty"), fit: t("graph.fit"),
        zoomIn: t("graph.zoomIn"), zoomOut: t("graph.zoomOut"),
        hideKind: t("graph.hideKind"), showKind: t("graph.showKind"), showAllKinds: t("graph.showAllKinds"),
        mergeKind: t("graph.mergeKind"), unmergeKind: t("graph.unmergeKind"), mergeAllKinds: t("graph.mergeAllKinds"),
        kindHidden: t("graph.kindHidden"), kindMerged: t("graph.kindMerged"),
      }}
      onSelect={select} />
  )
  const details = (
    <>
      {selectedSubject ? (
        <SubjectDetail subject={selectedSubject} ring={picture.rings.get(selectedSubject.id) ?? "unanalyzed"} t={t} onClose={() => setSelected(null)} />
      ) : null}
      {relationships.length ? <section aria-label={t("graph.correctionRelationships")}
        className="rounded-xl border bg-card p-3">
        <h3 className="m-0 text-xs font-medium">{t("graph.correctionRelationships")}</h3>
        <ul className="m-0 mt-2 grid list-none gap-2 p-0 text-xs">
          {relationships.map((link) => {
            const detail = link.attrs?.detail
            return <li key={link.id} className="flex items-start gap-2">
              <div className="min-w-0 flex-1 wrap-anywhere">
                <div>{picture.names.get(link.from)} → <strong>{link.rel}</strong> → {picture.names.get(link.to)}</div>
                {typeof detail === "string" && detail ? <div className="mt-0.5 text-muted-foreground">{detail}</div> : null}
                {link.human_recorded ? <div className="text-muted-foreground">{t("graph.correctionHuman")}</div> : null}
                {link.unverified_legacy_replay ? <div className="text-muted-foreground">{t("graph.unverifiedReplayLink")}</div> : null}
              </div>
              {scope === "task" && onCorrect && isCorrectableGraphLink(link, subjectIDs) ?
                <button type="button" className="min-h-8 shrink-0 rounded border px-2 hover:bg-muted"
                  onClick={() => onCorrect({ action: "edit", link })}>{t("graph.correctionOpen")}</button> : null}
            </li>
          })}
        </ul>
      </section> : null}
      <TodoSection todos={shownTodos} names={picture.names} selected={selectedSubject} focused={focusedTodo} runningTurnId={runningTurnId} t={t}
        onClear={() => setSelected(null)} onFocus={focus} />
    </>
  )

  return (
    <div className="flex min-h-0 flex-col gap-3 overflow-y-auto p-3" data-testid="graph-panel">
      <div className="flex items-center justify-between gap-2">
        <p className="m-0 text-[11px] text-muted-foreground">
          {t("graph.counts", { subjects: subjects.length, links: links.length })}
          {truncated ? ` · ${t("graph.truncated", { shown: subjects.length, total: view.total })}` : ""}
        </p>
        <button type="button" className="grid size-7 place-items-center rounded-md border bg-card text-muted-foreground hover:border-primary hover:text-primary"
          aria-label={t("graph.expand")} title={t("graph.expand")} onClick={() => setExpanded(true)}>
          <Maximize2 className="size-4" aria-hidden />
        </button>
      </div>
      {!connected ? <p role="status" className="m-0 text-[11px] text-muted-foreground">{t("graph.disconnected")}</p> : null}
      {scopeDescription ? <p className="m-0 text-[11px] text-muted-foreground">{scopeDescription}</p> : null}
      {canvas(false)}
      {truncated && collapsed.size > 0 ? <p className="m-0 text-[11px] text-muted-foreground">{t("graph.foldLoadedOnly")}</p> : null}
      {!expanded && details}
      <Dialog open={expanded} onOpenChange={setExpanded}>
        <DialogContent className="flex h-[94dvh] w-[96vw] max-w-none flex-col gap-0 overflow-hidden p-0">
          <header className="shrink-0 border-b px-5 py-4 pr-12">
            <DialogTitle>{t("graph.graph")}</DialogTitle>
            <DialogDescription className={scopeDescription ? "mt-1 text-xs" : "sr-only"}>{scopeDescription ?? t("graph.expand")}</DialogDescription>
          </header>
          <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 overflow-y-auto p-4 md:grid-cols-[minmax(0,1.7fr)_minmax(280px,0.9fr)] md:overflow-hidden">
            <div className="min-h-[70dvh] md:min-h-0">{canvas(true)}</div>
            <div className="flex min-h-0 flex-col gap-3 overflow-y-auto">{details}</div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function usePicture({ subjects, links, scope }: ReturnType<typeof graphPicture>, todos: GraphData["todos"], runningTurnId: string | undefined, focusedTodo: string | null, scopeLabel: string) {
  const rings = useMemo(() => ringStates(subjects, todos, runningTurnId), [subjects, todos, runningTurnId])
  const nodes = useMemo<ViewNode[]>(() => {
    const result: ViewNode[] = subjects.map((subject) => ({
      id: subject.id, kind: subject.kind,
      label: subject.kind === "file" ? subject.name.split(/[/\\]/).filter(Boolean).pop() ?? subject.name : subject.name,
      slot: kindSlot(subject.kind), ring: rings.get(subject.id) ?? "unanalyzed",
    }))
    if (scope) result.push({ id: scope.id, label: scopeLabel, slot: 0, ring: "settled", scope: true })
    return result
  }, [subjects, rings, scope, scopeLabel])
  const edges = useMemo<ViewLink[]>(() => {
    const retracted = new Set(subjects.filter((subject) => subject.status === "retracted").map((subject) => subject.id))
    const result: ViewLink[] = links.map((link) => ({
      id: link.id, from: link.from, to: link.to,
      label: link.rel === GRAPH_SCOPE_RELATION ? undefined : link.rel,
      retracted: retracted.has(link.from) || retracted.has(link.to),
      scope: link.rel === GRAPH_SCOPE_RELATION ? true : undefined,
      unverifiedLegacyReplay: link.rel !== GRAPH_SCOPE_RELATION && link.unverified_legacy_replay,
    }))
    if (scope) {
      for (const to of scope.representatives) {
        result.push({ id: `${scope.id}-${to}`, from: scope.id, to, retracted: false, scope: true })
      }
    }
    return result
  }, [subjects, links, scope])
  const names = useMemo(() => new Map(subjects.map((subject) => [subject.id, subject.name])), [subjects])
  const highlighted = useMemo(() => {
    const todo = todos.find((candidate) => candidate.id === focusedTodo)
    return todo ? todoFootprint(todo, subjects, links) : new Set<string>()
  }, [todos, focusedTodo, subjects, links])
  return { rings, nodes, edges, names, highlighted }
}

function TodoSection({ todos, names, selected, focused, runningTurnId, t, onClear, onFocus }: {
  todos: GraphData["todos"]
  names: Map<string, string>
  selected?: GraphSubject
  focused: string | null
  runningTurnId?: string
  t: GraphTranslate
  onClear: () => void
  onFocus: (id: string | null) => void
}) {
  return (
    <section aria-label={t("graph.todos")} className="flex flex-col gap-1.5">
      <h3 className="m-0 flex items-center gap-2 text-xs font-medium">
        {t("graph.todos")}
        {selected ? (
          <button type="button" onClick={onClear} title={t("graph.filterClear")}
            className="inline-flex max-w-full items-center gap-1 rounded-full border bg-muted px-2 py-0.5 text-[11px] font-normal">
            <span className="truncate">{t("graph.filterOn", { name: selected.name })}</span>
            <X className="size-3 shrink-0" aria-hidden />
          </button>
        ) : null}
      </h3>
      <TodoList todos={todos} subjectNames={names} focused={focused} runningTurnId={runningTurnId} t={t} onFocus={onFocus} />
    </section>
  )
}
