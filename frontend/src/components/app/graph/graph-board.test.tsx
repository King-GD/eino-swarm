import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { graphEn, type GraphTranslate } from "../../../lib/messages-graph"
import type { GraphView } from "../../../lib/graph/types"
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
  links?: import("./graph-view").ViewLink[]
  highlighted?: ReadonlySet<string>
  selected?: string | null
  drawn?: ReadonlySet<string>
  descendants?: ReadonlyMap<string, number>
  legend?: ViewLegendItem[]
  onMergeKind?: (kind: string) => void
  onToggleKind?: (kind: string) => void
  onShowAllKinds?: () => void
  onToggleFold?: (id: string) => void
  onSelect?: (id: string | null) => void
}
const side = () => captured.side as Board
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
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4"])
    act(() => side().onToggleKind!("domain"))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3"])
    act(() => side().onShowAllKinds!())
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4"])
  })

  it("leaves one real subject visible when every kind is switched off", () => {
    render(board())
    for (const kind of ["company", "domain", "ip"]) act(() => side().onToggleKind!(kind))
    expect([...side().drawn!]).toEqual(["s2"])
  })

  it("folds one branch away and moves the selection up to what still hides it", () => {
    render(board())
    act(() => side().onSelect!("s3"))
    expect(screen.getByRole("region", { name: "203.0.113.9" })).toBeVisible()
    // s2 starts this component. Folding it does not touch the standalone s4.
    act(() => side().onToggleFold!("s2"))
    expect([...side().drawn!].sort()).toEqual(["s2", "s4"])
    expect(screen.getByRole("region", { name: "acme.example" })).toBeVisible()
    act(() => side().onToggleFold!("s2"))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4"])
  })

  it("hands the same fold and kind filter to the enlarged dialog", () => {
    render(board())
    act(() => side().onToggleKind!("ip"))
    act(() => side().onToggleFold!("s2"))
    fireEvent.click(screen.getByRole("button", { name: "Full screen" }))
    expect(dialog().drawn).toBe(side().drawn)
    expect([...dialog().drawn!].sort()).toEqual(["s2", "s4"])
  })

  it("keeps the subject the picture hangs from when its kind is switched off", () => {
    // The most connected subject (s2, a domain) starts the picture.
    const connected: GraphView = {
      ...view,
      links: [...view.links, { id: "l3", from: "s2", to: "s4", rel: "also_resolves_to" }],
    }
    render(board({ view: connected }))
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3", "s4"])
    act(() => side().onToggleKind!("domain"))
    // s4 goes with its kind; s2 stays as the anchor the picture is read from.
    expect([...side().drawn!].sort()).toEqual(["s1", "s2", "s3"])
  })

  it("says a folded count stops at the subjects this page loaded", () => {
    render(board({ view: { ...view, more: true, total: 12 } }))
    expect(screen.queryByText(/only the subjects loaded here/)).toBeNull()
    act(() => side().onToggleFold!("s2"))
    expect(screen.getByText(/only the subjects loaded here/)).toBeVisible()
  })
})

describe("the work-graph board's relations and groups", () => {
  // Two relations can run between one pair. Both are recorded facts, so both
  // must reach the canvas, before and after another kind is merged.
  const related: GraphView = {
    ...view,
    links: [...view.links, { id: "second", from: "s1", to: "s2", rel: "uses" }],
  }
  const pair = () => side().links!.filter((edge) => edge.from === "s1" && edge.to === "s2")
    .map(({ id, label }) => [id, label])

  it("paints each recorded relation between the same subjects", () => {
    render(board({ view: related }))
    expect(pair()).toEqual([["l1", "owns"], ["second", "uses"]])
  })

  it("keeps both relations when an unrelated kind is merged", () => {
    render(board({ view: related }))
    act(() => side().onMergeKind!("ip"))
    expect(pair()).toEqual([["l1", "owns"], ["second", "uses"]])
  })

  it("carries the scope, unverified and withdrawn marks onto a merged group", () => {
    const marked: GraphView = {
      ...view,
      subjects: subjects.map((subject) => subject.id === "s3" ? { ...subject, status: "retracted" as const } : subject),
      links: [
        ...view.links,
        { id: "legacy", from: "s1", to: "s4", rel: "mentions", unverified_legacy_replay: true },
        { id: "membership", from: "s1", to: "s4", rel: "recorded_with" },
      ],
    }
    render(board({ view: marked }))
    act(() => side().onMergeKind!("domain"))
    // s2 and s4 are one group now: the legacy relation keeps its label and its
    // unverified mark, the recorded membership stays dashed, and
    // the withdrawn subject still greys the relation that reaches it.
    expect(side().links).toContainEqual(expect.objectContaining({
      from: "s1", to: "kind:domain", label: "mentions", unverifiedLegacyReplay: true,
    }))
    expect(side().links).toContainEqual(expect.objectContaining({ id: "membership", from: "s1", to: "kind:domain", scope: true }))
    expect(side().links).toContainEqual(expect.objectContaining({ from: "kind:domain", to: "s3", retracted: true }))
  })

  it("keeps a highlighted to-do's subject highlighted after its kind merges", () => {
    render(board({ view: { ...view, todos: [
      { id: "t1", title: "Review the domain", about: "s2", status: "done", position: 1, version: 1 },
    ] } }))
    fireEvent.click(screen.getByRole("button", { name: /Review the domain/ }))
    expect(side().highlighted?.has("s2")).toBe(true)
    act(() => side().onMergeKind!("domain"))
    expect(side().highlighted?.has("kind:domain")).toBe(true)
  })

  it("keeps a corrected relationship's highlight on the group that absorbed its end", () => {
    render(board({ view, highlightedLinkId: "l1" }))
    expect(side().highlighted?.has("s2")).toBe(true)
    act(() => side().onMergeKind!("domain"))
    expect(side().highlighted?.has("kind:domain")).toBe(true)
    expect(side().highlighted?.has("s1")).toBe(true)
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
})
