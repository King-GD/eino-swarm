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
  drawn?: ReadonlySet<string>
  descendants?: ReadonlyMap<string, number>
  legend?: ViewLegendItem[]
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
// s4 touches no link, so the picture grows a scope node that groups it.
const view: GraphView = {
  owner_id: "th", revision: 1, total: 4, more: false, subjects,
  links: [{ id: "l1", from: "s1", to: "s2", rel: "owns" }, { id: "l2", from: "s2", to: "s3", rel: "resolves_to" }],
  todos: [],
}
const scopeId = "work-graph-scope"

const board = (props: Partial<React.ComponentProps<typeof GraphBoard>> = {}) => (
  <GraphBoard view={view} scope="task" running={false} t={t} {...props} />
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
    expect(side().descendants?.get(scopeId)).toBe(4)
    expect(side().descendants?.get("s1")).toBe(2)
  })

  it("keeps a switched-off kind in the layout and takes it out of the picture", () => {
    render(board())
    expect([...side().drawn!].sort()).toEqual([scopeId, "s1", "s2", "s3", "s4"].sort())
    act(() => side().onToggleKind!("domain"))
    expect([...side().drawn!].sort()).toEqual([scopeId, "s1", "s3"].sort())
    act(() => side().onShowAllKinds!())
    expect([...side().drawn!].sort()).toEqual([scopeId, "s1", "s2", "s3", "s4"].sort())
  })

  it("never lets the scope node be switched off with the kinds around it", () => {
    render(board())
    for (const kind of ["company", "domain", "ip"]) act(() => side().onToggleKind!(kind))
    expect([...side().drawn!]).toEqual([scopeId])
  })

  it("folds one branch away and moves the selection up to what still hides it", () => {
    render(board())
    act(() => side().onSelect!("s2"))
    expect(screen.getByRole("region", { name: "acme.example" })).toBeVisible()
    // s1 is the fold the branch hangs from: folding it hides s2 and s3.
    act(() => side().onToggleFold!("s1"))
    expect([...side().drawn!].sort()).toEqual([scopeId, "s1", "s4"].sort())
    expect(screen.getByRole("region", { name: "Acme" })).toBeVisible()
    act(() => side().onToggleFold!("s1"))
    expect([...side().drawn!].sort()).toEqual([scopeId, "s1", "s2", "s3", "s4"].sort())
  })

  it("hands the same fold and kind filter to the enlarged dialog", () => {
    render(board())
    act(() => side().onToggleKind!("ip"))
    act(() => side().onToggleFold!("s1"))
    fireEvent.click(screen.getByRole("button", { name: "Full screen" }))
    expect(dialog().drawn).toBe(side().drawn)
    expect([...dialog().drawn!].sort()).toEqual([scopeId, "s1", "s4"].sort())
  })

  it("keeps the subject the picture hangs from when its kind is switched off", () => {
    // All four subjects connected: no scope node, and the most connected one
    // (s2, a domain) is the picture's root.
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
    act(() => side().onToggleFold!("s1"))
    expect(screen.getByText(/only the subjects loaded here/)).toBeVisible()
  })
})
