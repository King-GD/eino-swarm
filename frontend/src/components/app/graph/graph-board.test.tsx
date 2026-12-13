import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { graphEn, type GraphTranslate } from "../../../lib/messages-graph"
import type { GraphView } from "../../../lib/graph/types"
import { ANCHOR_ID } from "../../../lib/graph/view-model"
import { GraphBoard } from "./graph-board"
import type { ViewLegendItem } from "./graph-view"

// force-graph needs a real canvas, so the board's own state is what this suite
// reads: what each of the two canvases is asked to paint.
const captured = vi.hoisted(() => ({
  side: undefined as undefined | Record<string, unknown>,
  dialog: undefined as undefined | Record<string, unknown>,
}))
vi.mock("./graph-view", () => ({
  GraphView: (props: { fill?: boolean }) => {
    if (props.fill) captured.dialog = props as Record<string, unknown>
    else captured.side = props as Record<string, unknown>
    return <div data-testid="graph-stub" />
  },
}))

const t: GraphTranslate = Object.assign((key: keyof typeof graphEn, vars?: Record<string, string | number>) => {
  let text: string = graphEn[key]
  for (const [name, value] of Object.entries(vars ?? {})) text = text.replaceAll(`{${name}}`, String(value))
  return text
}, { locale: "en" })

type Board = {
  nodes?: import("./graph-view").ViewNode[]
  linkLegend?: { entries: readonly { kind: string; label: string }[] }
  links?: import("./graph-view").ViewLink[]
  highlighted?: ReadonlySet<string>
  selected?: string | null
  drawn?: ReadonlySet<string>
  folded?: ReadonlySet<string>
  descendants?: ReadonlyMap<string, number>
  fixedKind?: string
  tree?: import("../../../lib/graph/view-model").SubjectTree
  legend?: ViewLegendItem[]
  onMergeKind?: (kind: string) => void
  onMergeAllKinds?: () => void
  onToggleKind?: (kind: string) => void
  onShowAllKinds?: () => void
  onToggleFold?: (id: string) => void
  onSelect?: (id: string | null) => void
}
const side = () => captured.side as Board
const A = ANCHOR_ID
const dialog = () => captured.dialog as Board

const subjects: GraphView["subjects"] = [
  { id: "s1", kind: "company", name: "Acme", attrs: {}, status: "confirmed", version: 1, updated_at: "" },
  { id: "s2", kind: "domain", name: "acme.example", attrs: {}, status: "lead", version: 1, updated_at: "" },
  { id: "s3", kind: "ip", name: "203.0.113.9", attrs: {}, status: "lead", version: 1, updated_at: "" },
  { id: "s4", kind: "domain", name: "other.example", attrs: {}, status: "lead", version: 1, updated_at: "" },
]
const view: GraphView = {
  owner_id: "th", revision: 1, total: 4, more: false, subjects,
  links: [{ id: "l1", from: "s1", to: "s2", rel: "owns" }, { id: "l2", from: "s2", to: "s3", rel: "resolves_to" }],
  todos: [],
}

const board = (props: Partial<React.ComponentProps<typeof GraphBoard>> = {}) => (
  <GraphBoard view={view} scope="task" t={t} {...props} />
)

describe("the work-graph board", () => {
  it("separates leads and confirmed subjects, flags stale work and keeps settlement evidence visible", () => {
    const data: GraphView = { ...view,
      subjects: [{ ...subjects[0], evidence: [{ turn_id: "turn-proof", seq: 7 }, { turn_id: "gone", seq: 3, unavailable: true }] }, ...subjects.slice(1)],
      todos: [
        { id: "old", about: "s1", title: "Follow up", status: "open", updated_at: "2020-01-01T00:00:00Z", position: 1, version: 1 },
        { id: "finished", about: "s1", title: "Delivery", status: "done", result: "Delivered", position: 2, version: 1 },
      ],
    }
    render(board({ view: data }))
    expect(screen.getByText("1 confirmed · 3 leads · 1 open · 1 done")).toBeVisible()
    expect(screen.getByText(graphEn["graph.staleTodo"])).toBeVisible()
    expect(screen.getByText(graphEn["graph.checkEvidence"])).toBeVisible()
    expect(screen.getByText("Delivered")).toBeVisible()
    act(() => side().onSelect!("s1"))
    fireEvent.click(screen.getByText("Source turns and events"))
    expect(screen.getByText("turn-proof #7")).toBeVisible()
    expect(screen.queryByText(/gone #3/)).toBeNull()
    expect(data.todos.map(todo => todo.status)).toEqual(["open", "done"])
  })

  it("quotes each kind's subject count in the legend", () => {
    render(board())
    // Catalog order, so the legend does not reshuffle as subjects arrive.
    expect(side().legend).toEqual([
      { kind: "ip", label: "IP", count: 1 },
      { kind: "domain", label: "Domain", count: 2 },
      { kind: "company", label: "Company", count: 1 },
    ])
    expect(side().descendants?.get("s2")).toBe(2)
    expect(side().descendants?.get("s4")).toBe(0)
  })

  it("keeps a switched-off kind in the layout and takes it out of the picture", () => {
    render(board())
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4", A])
    act(() => side().onToggleKind!("domain"))
    expect([...side().drawn!].sort()).toEqual(["s1", "s3", A])
    act(() => side().onShowAllKinds!())
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4", A])
  })

  it("keeps only the task anchor when every kind is switched off", () => {
    render(board())
    for (const kind of ["company", "domain", "ip"]) act(() => side().onToggleKind!(kind))
    expect([...side().drawn!]).toEqual([A])
  })

  it("keeps the recorded branch count and fold when all descendant kinds are switched off", () => {
    render(board({ view: {
      ...view,
      subjects: subjects.map((subject) => subject.id === "s4"
        ? { ...subject, kind: "ip", name: "203.0.113.10" } : subject),
    } }))
    act(() => side().onToggleFold!("s2"))
    expect(side().descendants?.get("s2")).toBe(2)
    act(() => side().onToggleKind!("ip"))
    expect(side().descendants?.get("s2")).toBe(2)
    act(() => side().onToggleKind!("company"))
    expect(side().descendants?.get("s2")).toBe(2)
    expect(side().folded?.has("s2")).toBe(true)
    act(() => side().onShowAllKinds!())
    expect([...side().drawn!].sort()).toEqual(["s2", "s4", A])
    act(() => side().onToggleFold!("s2"))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4", A])
  })

  it("folds one branch away and moves the selection up to what still hides it", () => {
    render(board())
    act(() => side().onSelect!("s3"))
    expect(screen.getByRole("region", { name: "203.0.113.9" })).toBeVisible()
    // s2 starts this component. Folding it does not touch the standalone s4.
    act(() => side().onToggleFold!("s2"))
    expect([...side().drawn!].sort()).toEqual(["s2", "s4", A])
    expect(screen.getByRole("region", { name: "acme.example" })).toBeVisible()
    act(() => side().onToggleFold!("s2"))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4", A])
  })

  it("hands the same fold and kind filter to the enlarged dialog", () => {
    render(board())
    act(() => side().onToggleKind!("ip"))
    act(() => side().onToggleFold!("s2"))
    fireEvent.click(screen.getByRole("button", { name: "Full screen" }))
    expect(dialog().drawn).toBe(side().drawn)
    expect([...dialog().drawn!].sort()).toEqual(["s2", "s4", A])
  })

  it("hangs a switched-off subject's branch from the task anchor", () => {
    // The most connected subject (s2, a domain) starts its component.
    const connected: GraphView = {
      ...view,
      links: [...view.links, { id: "l3", from: "s2", to: "s4", rel: "also_resolves_to" }],
    }
    render(board({ view: connected }))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4", A])
    act(() => side().onToggleKind!("domain"))
    // Every subject kind can be switched off; what s2 tied stays reachable.
    expect([...side().drawn!].sort()).toEqual(["s1", "s3", A])
    expect(side().tree?.parent.get("s1")).toBe(A)
    expect(side().tree?.parent.get("s3")).toBe(A)
    // The regrouped ties are still membership lines, not records: an arrow from
    // the anchor would read as a relationship the conversation never stated.
    const ties = side().links!.filter((edge) => edge.from === A)
    expect(ties.map(({ to }) => to).sort()).toEqual(["s1", "s3"])
    expect(ties.every((edge) => edge.scope)).toBe(true)
  })

  it("hangs every component from one task anchor at its most connected subject", () => {
    render(board())
    expect(side().tree?.rootId).toBe(A)
    expect(side().nodes?.[0]).toEqual(expect.objectContaining({ id: A, label: "Current task", ring: "settled" }))
    expect(side().nodes?.[0].kind).toBeUndefined()
    // s2 (degree 2) starts s1-s2-s3; standalone s4 is its own component.
    const ties = side().links!.filter((edge) => edge.from === A)
    expect(ties.map(({ to }) => to).sort()).toEqual(["s2", "s4"])
    expect(ties.every((edge) => edge.scope && !edge.label && !edge.retracted)).toBe(true)
    expect(side().linkLegend?.entries.map(({ kind }) => kind)).toEqual(["scope"])
    // The anchor is not a catalog kind, so the legend and its counts skip it.
    expect(side().legend?.map(({ kind }) => kind)).toEqual(["ip", "domain", "company"])
  })

  it("names the anchor after the project in the project graph", () => {
    render(board({ scope: "project" }))
    expect(side().nodes?.[0]).toEqual(expect.objectContaining({ id: A, label: "Project graph" }))
  })

  it("keeps one anchor and the same root when a later round adds an unrelated group", () => {
    const one: GraphView = { ...view, subjects: subjects.slice(0, 3), total: 3 }
    const { rerender } = render(board({ view: one }))
    expect(side().tree?.rootId).toBe(A)
    expect(side().links!.filter((edge) => edge.from === A).map(({ to }) => to)).toEqual(["s2"])
    rerender(board({ view: { ...one, revision: 2, total: 4, subjects } }))
    expect(side().tree?.rootId).toBe(A)
    expect(side().nodes?.filter((node) => node.id === A)).toHaveLength(1)
    expect(side().links!.filter((edge) => edge.from === A).map(({ to }) => to).sort()).toEqual(["s2", "s4"])
  })

  it("does not open details for the anchor", () => {
    render(board())
    act(() => side().onSelect!("s3"))
    expect(screen.getByRole("region", { name: "203.0.113.9" })).toBeVisible()
    act(() => side().onSelect!(A))
    expect(side().selected).toBeNull()
    expect(screen.queryByRole("region", { name: "Current task" })).toBeNull()
  })

  it("draws no anchor for an empty graph", () => {
    render(board({ view: { ...view, subjects: [], links: [], total: 0 } }))
    expect(side().nodes).toEqual([])
    expect(side().links).toEqual([])
    expect(side().linkLegend?.entries).toEqual([])
  })

  it("says a folded count stops at the subjects this page loaded", () => {
    render(board({ view: { ...view, more: true, total: 12 } }))
    expect(screen.queryByText(/only the subjects loaded here/)).toBeNull()
    act(() => side().onToggleFold!("s2"))
    expect(screen.getByText(/only the subjects loaded here/)).toBeVisible()
  })
})

describe("the work-graph board's EASM-style groups and folds", () => {
  const related: GraphView = {
    ...view,
    links: [...view.links, { id: "second", from: "s1", to: "s2", rel: "uses" }],
  }
  const pair = () => side().links!.filter((edge) => edge.from === "s1" && edge.to === "s2")
    .map(({ id, label }) => [id, label])

  it("passes recorded relations and keeps them when an unrelated kind is grouped", () => {
    render(board({ view: related }))
    expect(pair()).toEqual([["l1", "owns"], ["second", "uses"]])
    act(() => side().onMergeKind!("ip"))
    expect(pair()).toEqual([["l1", "owns"], ["second", "uses"]])
  })

  it("starts a merged kind group folded and expands its members when the group badge is toggled", () => {
    render(board())
    // s3 is ip. Merging ip hangs kind:ip under the task anchor, folded.
    act(() => side().onMergeKind!("ip"))
    expect(side().drawn?.has("kind:ip")).toBe(true)
    expect(side().drawn?.has("s3")).toBe(false)
    expect(side().descendants?.get("kind:ip")).toBe(1)

    // Toggling the group badge opens kind:ip and reveals its member s3.
    act(() => side().onToggleFold!("kind:ip"))
    expect(side().drawn?.has("kind:ip")).toBe(true)
    expect(side().drawn?.has("s3")).toBe(true)
  })

  it("counts merged members under their group and gives the anchor no fold badge", () => {
    render(board({ view: { ...view, subjects: subjects.slice(0, 3), total: 3 } }))
    expect(side().descendants?.get("s2")).toBe(2)
    expect(side().descendants?.has(A)).toBe(false)

    act(() => side().onMergeKind!("ip"))
    expect(side().tree?.parent.get("kind:ip")).toBe(A)
    expect(side().descendants?.get("s2")).toBe(1)
    expect(side().descendants?.get("kind:ip")).toBe(1)

    act(() => side().onMergeAllKinds!())
    expect(side().descendants?.has(A)).toBe(false)
    expect([...side().drawn!].sort()).toEqual(["kind:company", "kind:domain", "kind:ip", A])
  })

  it.each(["s2", "s3"])("dims group lines only where they touch retracted subject %s", (retractedId) => {
    const marked: GraphView = {
      ...view,
      subjects: subjects.map((subject) => subject.id === retractedId ? { ...subject, status: "retracted" } : subject),
    }
    render(board({ view: marked }))
    act(() => side().onMergeKind!("ip"))
    act(() => side().onToggleFold!("kind:ip"))
    expect(side().drawn?.has("s3")).toBe(true)
    expect(side().links).toEqual(expect.arrayContaining([
      expect.objectContaining({ from: A, to: "kind:ip", classification: true, retracted: false }),
      expect.objectContaining({ from: "kind:ip", to: "s3", classification: true, retracted: retractedId === "s3" }),
    ]))
  })

  it("keeps a highlighted to-do on the folded group and moves it to the member when expanded", () => {
    render(board({ view: { ...view, todos: [
      { id: "t1", title: "Check the IP", about: "s3", status: "done", position: 1, version: 1 },
    ] } }))
    fireEvent.click(screen.getByRole("button", { name: /Check the IP/ }))
    expect(side().highlighted?.has("s3")).toBe(true)
    act(() => side().onMergeKind!("ip"))
    expect(side().highlighted?.has("kind:ip")).toBe(true)
    act(() => side().onToggleFold!("kind:ip"))
    expect(side().highlighted?.has("s3")).toBe(true)
  })

  it("keeps a corrected relationship's highlight on the folded group that hides its end", () => {
    render(board({ view, highlightedLinkId: "l2" }))
    expect(side().highlighted?.has("s3")).toBe(true)
    act(() => side().onMergeKind!("ip"))
    expect(side().highlighted?.has("kind:ip")).toBe(true)
    expect(side().highlighted?.has("s2")).toBe(true)
  })

  it("does not fold one verified branch through an unverified link", () => {
    const branched: GraphView = {
      ...view,
      subjects: subjects.map((subject, i) => ({ ...subject, id: ["a", "b", "x", "y"][i] })),
      links: [
        { id: "ax", from: "a", to: "x", rel: "owns" },
        { id: "by", from: "b", to: "y", rel: "owns" },
        { id: "ay", from: "a", to: "y", rel: "mentions", unverified_legacy_replay: true },
      ],
    }
    render(board({ view: branched }))
    act(() => side().onToggleFold!("a"))
    expect(side().drawn?.has("x")).toBe(false)
    expect(side().drawn?.has("y")).toBe(true)
  })

  it("lets every subject kind go, reparents children when an intermediate kind hides, and merges newly arriving kinds after merge-all", () => {
    const rooted: GraphView = {
      owner_id: "th", revision: 1, total: 4, more: false,
      subjects: [
        { id: "a-top", kind: "company", name: "Acme", attrs: {}, status: "confirmed", version: 1, updated_at: "" },
        { id: "m", kind: "ip", name: "203.0.113.1", attrs: {}, status: "lead", version: 1, updated_at: "" },
        { id: "c", kind: "domain", name: "acme.example", attrs: {}, status: "retracted", version: 1, updated_at: "" },
        { id: "b", kind: "url", name: "https://acme.example", attrs: {}, status: "lead", version: 1, updated_at: "" },
      ],
      links: [
        { id: "rm", from: "a-top", to: "m", rel: "owns" },
        { id: "mc", from: "m", to: "c", rel: "resolves_to" },
        { id: "rb", from: "a-top", to: "b", rel: "exposes" },
      ],
      todos: [],
    }
    const { rerender } = render(board({ view: rooted }))
    // The kindless anchor is the root, so no subject kind is pinned.
    expect(side().fixedKind).toBeUndefined()
    expect(side().tree?.rootId).toBe(A)

    // Hiding the intermediate ip kind re-attaches domain c directly under a-top.
    act(() => side().onToggleKind!("ip"))
    expect(side().tree?.parent.get("c")).toBe("a-top")
    expect(side().drawn?.has("c")).toBe(true)
    expect(side().drawn?.has("m")).toBe(false)
    expect(side().descendants?.get("a-top")).toBe(3)
    expect(side().links).toContainEqual(expect.objectContaining({
      from: "a-top", to: "c", classification: true, retracted: true,
    }))

    // Merge-all keeps ip hidden, merges a-top's company kind like any other and
    // automatically merges a newly arriving cert kind, all under the anchor.
    act(() => side().onMergeAllKinds!())
    const expandedView: GraphView = {
      ...rooted, revision: 2, total: 5,
      subjects: [...rooted.subjects, { id: "k", kind: "cert", name: "TLS cert", attrs: {}, status: "lead", version: 1, updated_at: "" }],
      links: [...rooted.links, { id: "rk", from: "a-top", to: "k", rel: "signs" }],
    }
    rerender(board({ view: expandedView }))
    expect(side().drawn?.has("kind:cert")).toBe(true)
    expect(side().drawn?.has("k")).toBe(false)
    expect(side().drawn?.has("kind:company")).toBe(true)
    expect(side().drawn?.has("a-top")).toBe(false)
    expect(side().drawn?.has(A)).toBe(true)
    for (const group of ["kind:cert", "kind:company", "kind:domain", "kind:url"]) {
      expect(side().tree?.parent.get(group)).toBe(A)
    }
    expect(side().descendants?.get("kind:domain")).toBe(1)
  })

  it("shows a group detail card when selecting a merged group and lets the user expand or jump to a member", () => {
    render(board())
    act(() => side().onMergeKind!("ip"))
    act(() => side().onSelect!("kind:ip"))
    const groupCard = screen.getByRole("region", { name: "IP" })
    expect(groupCard).toBeVisible()
    expect(groupCard).toHaveTextContent("1 subjects")
    expect(groupCard).toHaveTextContent("203.0.113.9")

    // Clicking a member opens the folded group and switches selection to that real subject.
    fireEvent.click(screen.getByRole("button", { name: /203\.0\.113\.9/ }))
    expect(side().drawn?.has("s3")).toBe(true)
    expect(screen.getByRole("region", { name: "203.0.113.9" })).toBeVisible()
  })

  it("resets folds and selection when switching to another graph owner while keeping them across live revisions", () => {
    const { rerender } = render(board())
    act(() => side().onToggleFold!("s2"))
    act(() => side().onSelect!("s2"))
    expect(side().drawn?.has("s3")).toBe(false)

    // Same owner_id and scope (new revision): fold and selection stay intact.
    rerender(board({ view: { ...view, revision: 2 } }))
    expect(side().drawn?.has("s3")).toBe(false)
    expect(side().selected).toBe("s2")

    // Switching scope to project resets folds and selection cleanly.
    rerender(board({ scope: "project", view: { ...view, owner_id: "proj-1", revision: 1 } }))
    expect(side().drawn?.has("s3")).toBe(true)
    expect(side().selected).toBeNull()
  })
})
