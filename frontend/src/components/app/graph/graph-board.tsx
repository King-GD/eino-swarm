import { Maximize2, X } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../ui/dialog"
import { ringStates, todoFootprint, todosForSubject } from "../../../lib/graph/analysis"
import { kindName, kindSlot } from "../../../lib/graph/kinds"
import { GRAPH_SCOPE_RELATION, graphPicture } from "../../../lib/graph/picture"
import { isCorrectableGraphLink, isStoredGraphSubject, type GraphCorrectionDraft } from "../../../lib/graph/corrections"
import type { GraphSubject, GraphView as GraphData } from "../../../lib/graph/types"
import type { GraphTranslate } from "../../../lib/messages-graph"
import {
  allKindsMerged, applyKindModes, collapsedHidden, drawnIds, kindCounts, kindMode, mergeAllKinds,
  SHOW_ALL_KINDS, subjectTree, toggleCollapsed, toggleKindMerged, toggleKindVisible, unmergeAllKinds, visibleAncestor, withAnchor,
  type KindModes,
} from "../../../lib/graph/view-model"
import { GraphView, type ViewLink, type ViewNode } from "./graph-view"
import { ANCHOR_SLOT } from "./kind-style"
import type { InstallOverlayBack } from "./kind-legend"
import { GroupDetail, SubjectDetail } from "./subject-detail"
import { TodoList } from "./todo-list"

/** No fold and no switched-off kind: the picture the records alone describe. */
const OPEN_VIEW = new Set<string>()

/** The desktop and phone draw the same snapshot. */
export function GraphBoard({ view, scope, runningTurnId, visible = true, connected = true, t, onCorrect, highlightedLinkId, installOverlayBack }: {
  view: GraphData
  scope: "task" | "project"
  runningTurnId?: string
  visible?: boolean
  connected?: boolean
  t: GraphTranslate
  onCorrect?: (draft: GraphCorrectionDraft) => void
  highlightedLinkId?: string
  installOverlayBack?: InstallOverlayBack
}) {
  const [selected, setSelected] = useState<string | null>(null)
  const [focusedTodo, setFocusedTodo] = useState<string | null>(null)
  const [expanded, setExpanded] = useState(false)
  useEffect(() => {
    if (visible && expanded) return installOverlayBack?.(() => { setExpanded(false); return true })
  }, [visible, expanded, installOverlayBack])
  // Folding and switching a kind off are views of the same saved records. They
  // live here because the side panel and the enlarged dialog draw one picture.
  const [modes, setModes] = useState<KindModes>(SHOW_ALL_KINDS)
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(OPEN_VIEW)
  // Merged kind groups start folded with `+N`; only groups the user clicked to
  // open are remembered, matching EASM.
  const [openGroups, setOpenGroups] = useState<ReadonlySet<string>>(OPEN_VIEW)
  // Switching to a different task/project graph starts with a fresh tree,
  // matching EASM's subject-change reset; live revisions of the same graph keep folds.
  const ownerKey = `${scope}:${view.owner_id}`
  const previousOwner = useRef(ownerKey)
  useEffect(() => {
    if (previousOwner.current === ownerKey) return
    previousOwner.current = ownerKey
    setCollapsed(OPEN_VIEW)
    setOpenGroups(OPEN_VIEW)
    setSelected(null)
    setFocusedTodo(null)
  }, [ownerKey])
  const graph = useMemo(() => graphPicture({ subjects: view.subjects, links: view.links }), [view.subjects, view.links])
  const { subjects, links } = graph
  const todos = useMemo(() => [...view.todos].sort((a, b) => a.position - b.position), [view.todos])
  const picture = usePicture(graph, todos, runningTurnId, focusedTodo)
  // The task or project is the root every component hangs from, so a later
  // round's unrelated subjects stay in the same picture instead of floating.
  const anchorLabel = t(scope === "task" ? "graph.taskScope" : "graph.projectScope")
  const anchored = useMemo(() => withAnchor<ViewNode, ViewLink>(picture.nodes, picture.edges,
    (id) => ({ id, label: anchorLabel, slot: ANCHOR_SLOT, ring: "settled" }),
    (from, to, id) => ({ id, from, to, retracted: false, scope: true })),
  [picture.nodes, picture.edges, anchorLabel])
  const { anchorId } = anchored
  const linkLegendEntries: { kind: "scope" | "unverified"; label: string }[] = []
  if (anchored.edges.some((edge) => edge.scope)) linkLegendEntries.push({ kind: "scope", label: t("graph.scopeLink") })
  if (picture.edges.some((edge) => edge.unverifiedLegacyReplay)) {
    linkLegendEntries.push({ kind: "unverified", label: t("graph.unverifiedReplayLink") })
  }
  const sourceTree = useMemo(
    () => subjectTree(anchored.nodes, anchored.edges.filter((edge) => !edge.unverifiedLegacyReplay), anchorId),
    [anchored.nodes, anchored.edges, anchorId],
  )
  const source = useMemo(() => ({ tree: sourceTree, edges: anchored.edges }), [sourceTree, anchored.edges])
  // EASM-style grouping: each merged kind hangs from a group node tied directly
  // to the root with its real members below it, starting folded with `+N`.
  const applied = useMemo(() => applyKindModes(
    anchored.nodes,
    anchored.edges,
    sourceTree,
    modes,
    (from, to, id) => ({
      id, from, to, classification: true as const,
      // The anchor is not a subject, so nothing leaving it can be a recorded
      // relationship: a group it carries, or a subject re-hung there after its
      // kind was switched off, stays a dashed membership line. An arrow would
      // read as a relation the conversation never stated.
      ...(from === anchorId ? { scope: true as const } : {}),
      retracted: picture.retractedSubjects.has(from) || picture.retractedSubjects.has(to),
    }),
  ), [anchored.nodes, anchored.edges, picture.retractedSubjects, sourceTree, modes, anchorId])
  const canvasEdges = applied.edges
  const canvasNodes = useMemo<ViewNode[]>(() => applied.nodes.map((node) => {
    const original = anchored.nodes.find((painted) => painted.id === node.id)
    if (original) return original
    const kind = node.kind ?? ""
    return {
      id: node.id, kind, slot: kindSlot(kind), ring: "settled",
      label: kindName(kind, t.locale), group: node.group ?? 0,
    }
  }), [applied.nodes, anchored.nodes, t.locale])
  const fold = useMemo(() => {
    // Folding the anchor would hide the whole picture, so it has no badge.
    const counts = new Map(applied.descendants)
    if (anchorId) counts.delete(anchorId)
    const activeCollapsed = new Set(collapsed)
    for (const [gid, kind] of applied.groups) if (!openGroups.has(kind)) activeCollapsed.add(gid)
    for (const id of activeCollapsed) if (!(counts.get(id) ?? 0)) activeCollapsed.delete(id)
    const hidden = collapsedHidden(applied.tree, activeCollapsed)
    // The tree's root stays drawn: a picture with no anchor says nothing.
    return {
      tree: applied.tree, activeCollapsed, hidden, counts,
      drawn: drawnIds(canvasNodes, modes, hidden, applied.tree.rootId),
    }
  }, [applied.tree, applied.groups, applied.descendants, canvasNodes, collapsed, openGroups, modes])
  // A folded group stands for its hidden members, so to-do and corrected-link
  // highlights land on the visible ancestor until the group is expanded.
  const highlighted = useMemo(() => {
    const ids = new Set<string>()
    const mark = (id: string) => {
      const target = fold.drawn.has(id) ? id : visibleAncestor(fold.tree, id, fold.drawn)
      if (target) ids.add(target)
    }
    for (const id of picture.highlighted) mark(id)
    const edge = links.find((link) => link.id === highlightedLinkId)
    if (edge) {
      mark(edge.from)
      mark(edge.to)
    }
    return ids
  }, [highlightedLinkId, links, fold.drawn, fold.tree, picture.highlighted])
  const countsByKind = useMemo(() => kindCounts(picture.nodes), [picture.nodes])
  const legend = useMemo(() => [...new Set(subjects.map((subject) => subject.kind))]
    .sort((a, b) => kindSlot(a) - kindSlot(b))
    .map((kind) => ({ kind, label: kindName(kind, t.locale), count: countsByKind.get(kind) ?? 0 })),
  [subjects, countsByKind, t.locale])
  const changeModes = (next: KindModes) => {
    setModes(next)
    setOpenGroups((open) => new Set([...open].filter((kind) => kindMode(next, kind) === "merge")))
  }
  const toggleKind = (kind: string) => changeModes(toggleKindVisible(modes, kind))
  const mergeKind = (kind: string) => changeModes(toggleKindMerged(modes, kind))
  const mergeAll = () => {
    const kinds = legend.map((entry) => entry.kind)
    changeModes(allKindsMerged(modes, kinds) ? unmergeAllKinds(modes) : mergeAllKinds(modes))
  }
  const showAllKinds = () => changeModes(SHOW_ALL_KINDS)
  const toggleFold = (id: string) => {
    const groupKind = applied.groups.get(id)
    if (groupKind !== undefined) {
      setOpenGroups((current) => toggleCollapsed(current, groupKind))
      return
    }
    setCollapsed((current) => toggleCollapsed(current, id))
  }
  // A selection never points at a node the canvas stopped painting.
  useEffect(() => {
    setSelected((current) => (current && !fold.drawn.has(current)
      ? visibleAncestor(fold.tree, current, fold.drawn) : current))
  }, [fold])
  const truncated = view.more && view.subjects.length < view.total
  const selectedSubject = subjects.find((subject) => subject.id === selected)
  const selectedGroupKind = selected ? applied.groups.get(selected) : undefined
  const selectedGroupMembers = useMemo(() => {
    if (!selected || !selectedGroupKind) return [] as GraphSubject[]
    const memberIds = new Set(applied.tree.children.get(selected) ?? [])
    return subjects.filter((subject) => memberIds.has(subject.id))
  }, [selected, selectedGroupKind, applied.tree, subjects])
  const subjectIDs = useMemo(() => new Set(subjects.filter(isStoredGraphSubject).map((subject) => subject.id)), [subjects])
  const relationships = selectedSubject ? links.filter((link) => link.rel !== GRAPH_SCOPE_RELATION &&
    (link.from === selectedSubject.id || link.to === selectedSubject.id)) : []
  const shownTodos = selectedSubject ? todosForSubject(selectedSubject, todos) : todos
  // The anchor is not a subject: it has no details or relationships to open.
  const select = (id: string | null) => {
    const subject = id === anchorId ? null : id
    setSelected(subject)
    if (subject) setFocusedTodo(null)
  }
  const focus = (id: string | null) => { setFocusedTodo(id); if (id) setSelected(null) }

  const canvas = (large: boolean) => (
    <GraphView nodes={canvasNodes} links={canvasEdges} highlighted={highlighted} selected={selected}
      active={visible && (large ? expanded : !expanded)} fill={large} legend={legend}
      installOverlayBack={installOverlayBack}
      modes={modes} tree={fold.tree} source={source} groups={applied.groups}
      folded={fold.activeCollapsed} hiddenByCollapse={fold.hidden} descendants={fold.counts} drawn={fold.drawn}
      onToggleKind={toggleKind} onMergeKind={mergeKind} onMergeAllKinds={mergeAll} onShowAllKinds={showAllKinds} onToggleFold={toggleFold}
      linkLegend={{ name: t("graph.linkLegend"), entries: linkLegendEntries }}
      text={{
        graph: t("graph.graph"), legend: t("graph.legend"), empty: t("graph.empty"), fit: t("graph.fit"),
        zoomIn: t("graph.zoomIn"), zoomOut: t("graph.zoomOut"),
        hideKind: t("graph.hideKind"), showKind: t("graph.showKind"), showAllKinds: t("graph.showAllKinds"),
        mergeKind: t("graph.mergeKind"), unmergeKind: t("graph.unmergeKind"),
        mergeAllKinds: t("graph.mergeAllKinds"), unmergeAllKinds: t("graph.unmergeAllKinds"),
        kindHidden: t("graph.kindHidden"), kindMerged: t("graph.kindMerged"),
        hiddenKinds: (n) => t("graph.hiddenKinds", { n }),
        mergedKinds: (n) => t("graph.mergedKinds", { n }),
      }}
      onSelect={select} />
  )
  const details = (
    <>
      {selectedSubject ? (
        <SubjectDetail subject={selectedSubject} ring={picture.rings.get(selectedSubject.id) ?? "unanalyzed"} t={t} onClose={() => setSelected(null)} />
      ) : selected && selectedGroupKind ? (
        <GroupDetail kind={selectedGroupKind} members={selectedGroupMembers} folded={fold.activeCollapsed.has(selected)} t={t}
          onClose={() => setSelected(null)} onToggleFold={() => toggleFold(selected)}
          onPickMember={(memberId) => {
            setOpenGroups((current) => new Set(current).add(selectedGroupKind))
            setSelected(memberId)
          }} />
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
      {subjects.length || todos.length ? <p className="m-0 text-[11px] text-muted-foreground">
        {t("graph.breakdown", {
          confirmed: subjects.filter(subject => subject.status === "confirmed").length,
          leads: subjects.filter(subject => subject.status === "lead").length,
          open: todos.filter(todo => todo.status === "open" || todo.status === "doing").length,
          done: todos.filter(todo => todo.status === "done").length,
        })}
      </p> : null}
      {canvas(false)}
      {truncated && fold.activeCollapsed.size > 0 ? <p className="m-0 text-[11px] text-muted-foreground">{t("graph.foldLoadedOnly")}</p> : null}
      {!expanded && details}
      <Dialog open={expanded} onOpenChange={setExpanded}>
        <DialogContent className="flex h-[94dvh] w-[96vw] max-w-none flex-col gap-0 overflow-hidden p-0">
          <header className="shrink-0 border-b px-5 py-4 pr-12">
            <DialogTitle>{t("graph.graph")}</DialogTitle>
            <DialogDescription className="sr-only">{t("graph.expand")}</DialogDescription>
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

function usePicture({ subjects, links }: ReturnType<typeof graphPicture>, todos: GraphData["todos"], runningTurnId: string | undefined, focusedTodo: string | null) {
  const rings = useMemo(() => ringStates(subjects, todos, runningTurnId), [subjects, todos, runningTurnId])
  const nodes = useMemo<ViewNode[]>(() => subjects.map((subject) => ({
    id: subject.id, kind: subject.kind,
    label: subject.kind === "file" ? subject.name.split(/[/\\]/).filter(Boolean).pop() ?? subject.name : subject.name,
    slot: kindSlot(subject.kind), ring: rings.get(subject.id) ?? "unanalyzed",
  })), [subjects, rings])
  const { edges, retractedSubjects } = useMemo(() => {
    const retractedSubjects = new Set(subjects.filter((subject) => subject.status === "retracted").map((subject) => subject.id))
    const edges = links.map<ViewLink>((link) => ({
      id: link.id, from: link.from, to: link.to,
      label: link.rel === GRAPH_SCOPE_RELATION ? undefined : link.rel,
      retracted: retractedSubjects.has(link.from) || retractedSubjects.has(link.to),
      scope: link.rel === GRAPH_SCOPE_RELATION ? true : undefined,
      unverifiedLegacyReplay: link.rel !== GRAPH_SCOPE_RELATION && link.unverified_legacy_replay,
    }))
    return { edges, retractedSubjects }
  }, [subjects, links])
  const names = useMemo(() => new Map(subjects.map((subject) => [subject.id, subject.name])), [subjects])
  const highlighted = useMemo(() => {
    const todo = todos.find((candidate) => candidate.id === focusedTodo)
    return todo ? todoFootprint(todo, subjects, links) : new Set<string>()
  }, [todos, focusedTodo, subjects, links])
  return { rings, nodes, edges, retractedSubjects, names, highlighted }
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
