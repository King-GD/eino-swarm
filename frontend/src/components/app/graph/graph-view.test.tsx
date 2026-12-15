import { act, fireEvent, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { KINDS, kindSlot } from "../../../lib/graph/kinds"
import { mergeAllKinds, SHOW_ALL_KINDS, toggleKindMerged, toggleKindVisible } from "../../../lib/graph/view-model"
import { GraphView } from "./graph-view"
import { ANCHOR_SLOT, kindToken, SLOT_ICONS, slotToken } from "./kind-style"

type Viewport = { zoom: number; x: number; y: number }

const captured = vi.hoisted(() => ({
  hover: (_node: { id: string }) => {},
  nodeDrag: (_node: { id: string; fullLabel?: string; radius?: number; x?: number; y?: number }) => {},
  engineTick: () => {},
  nodeLabel: (_node: { label: string }): string | HTMLElement => "unset",
  nodeVisibility: undefined as undefined | ((node: { hidden?: boolean }) => boolean),
  linkVisibility: undefined as undefined | ((link: { source: { hidden?: boolean }; target: { hidden?: boolean } }) => boolean),
  viewport: () => ({ zoom: 1, x: 0, y: 0 }),
  changeViewport: (_viewport: Viewport) => {},
}))

vi.mock("force-graph", () => ({
  default: function ForceGraph(mount: HTMLElement) {
    let data = { nodes: [] as { id: string; x?: number; y?: number }[], links: [] as { retracted?: boolean }[] }
    let viewport: Viewport = { zoom: 1, x: 0, y: 0 }
    let onZoom = () => {}
    const changeViewport = (next: Viewport) => { viewport = next; onZoom() }
    captured.viewport = () => viewport
    captured.changeViewport = changeViewport
    const canvas = mount.appendChild(document.createElement("canvas"))
    canvas.addEventListener("wheel", (event) => {
      // d3-zoom consumes wheel on the canvas before reporting the transform.
      event.stopImmediatePropagation()
      changeViewport({ ...viewport, zoom: viewport.zoom + 0.5 })
    })
    const proxy: object = new Proxy({}, {
      get(_target, prop) {
        if (prop === "graphData") {
          return (next?: typeof data) => {
            if (next) {
              for (const node of next.nodes) {
                node.x ??= 0
                node.y ??= 0
              }
              data = next
            }
            return next ? proxy : data
          }
        }
        if (prop === "onZoom") return (fn: () => void) => { onZoom = fn; return proxy }
        if (prop === "zoom") return (zoom?: number) => {
          if (zoom === undefined) return viewport.zoom
          changeViewport({ ...viewport, zoom })
          return proxy
        }
        if (prop === "centerAt") return (x?: number, y?: number) => {
          if (x === undefined || y === undefined) return { x: viewport.x, y: viewport.y }
          changeViewport({ ...viewport, x, y })
          return proxy
        }
        if (prop === "onNodeHover") return (fn: typeof captured.hover) => { captured.hover = fn; return proxy }
        if (prop === "onNodeDrag") return (fn: typeof captured.nodeDrag) => { captured.nodeDrag = fn; return proxy }
        if (prop === "onEngineTick") return (fn: typeof captured.engineTick) => { captured.engineTick = fn; return proxy }
        if (prop === "graph2ScreenCoords") return (x = 0, y = 0) => ({ x: x + 150, y: y + 140 })
        if (prop === "nodeLabel") return (fn: typeof captured.nodeLabel) => { captured.nodeLabel = fn; return proxy }
        if (prop === "nodeVisibility") return (fn?: typeof captured.nodeVisibility) => { if (fn) captured.nodeVisibility = fn; return fn ? proxy : captured.nodeVisibility }
        if (prop === "linkVisibility") return (fn?: typeof captured.linkVisibility) => { if (fn) captured.linkVisibility = fn; return fn ? proxy : captured.linkVisibility }
        return () => proxy
      },
    })
    return proxy
  },
}))

const text = {
  graph: "Graph", legend: "Subject kinds", empty: "Empty", fit: "Fit", zoomIn: "In", zoomOut: "Out",
  hideKind: "Hide this kind", showKind: "Show this kind", showAllKinds: "Show all kinds",
  mergeKind: "Merge this kind", unmergeKind: "Split this kind",
  mergeAllKinds: "Merge all kinds", unmergeAllKinds: "Unmerge all kinds",
  kindHidden: "hidden", kindMerged: "merged",
  hiddenKinds: (n: number) => `${n} hidden`,
  mergedKinds: (n: number) => `${n} merged`,
}
const legend = [{ kind: "domain", label: "Domain", count: 2 }, { kind: "other", label: "Other", count: 1 }]
const view = (props: Partial<React.ComponentProps<typeof GraphView>> = {}) => (
  <GraphView nodes={[]} links={[]} highlighted={new Set()} selected={null} legend={[]} text={text} onSelect={() => {}} {...props} />
)

describe("the kind legend", () => {
  it("hides a kind from its menu, and the entry says so without leaving", async () => {
    const user = userEvent.setup()
    const onToggleKind = vi.fn()
    const onShowAllKinds = vi.fn()
    const { rerender } = render(view({ legend, modes: SHOW_ALL_KINDS, onToggleKind, onShowAllKinds }))
    // The artwork names the kind; the label and count stay in the accessible name.
    const domain = screen.getByRole("button", { name: "Domain · 2" })
    expect(domain).toHaveAttribute("data-kind-mode", "show")
    expect(screen.queryByRole("button", { name: "Show all kinds" })).toBeNull()
    await user.click(screen.getByRole("button", { name: "Domain · 2" }))
    await user.click(screen.getByRole("menuitem", { name: "Hide this kind" }))
    expect(onToggleKind).toHaveBeenCalledWith("domain")

    rerender(view({ legend, modes: toggleKindVisible(SHOW_ALL_KINDS, "domain"), onToggleKind, onShowAllKinds }))
    expect(screen.getByRole("button", { name: "Domain · 2 · hidden" })).toHaveAttribute("data-kind-mode", "hide")
    expect(screen.getByRole("button", { name: "Other · 1" })).toHaveAttribute("data-kind-mode", "show")
    fireEvent.click(screen.getByRole("button", { name: "Show all kinds" }))
    expect(onShowAllKinds).toHaveBeenCalled()
  })

  it("merges one kind into a group and splits it again from the same menu", async () => {
    const user = userEvent.setup()
    const onMergeKind = vi.fn()
    const { rerender } = render(view({ legend, modes: SHOW_ALL_KINDS, onMergeKind }))
    await user.click(screen.getByRole("button", { name: "Domain · 2" }))
    // A hidden kind cannot be merged: the menu keeps the action, disabled.
    expect(screen.getByRole("menuitem", { name: "Merge this kind" })).not.toHaveAttribute("aria-disabled")
    await user.click(screen.getByRole("menuitem", { name: "Merge this kind" }))
    expect(onMergeKind).toHaveBeenCalledWith("domain")

    rerender(view({ legend, modes: toggleKindMerged(SHOW_ALL_KINDS, "domain"), onMergeKind }))
    expect(screen.getByRole("button", { name: "Domain · 2 · merged" })).toHaveAttribute("data-kind-mode", "merge")
    await user.click(screen.getByRole("button", { name: "Domain · 2 · merged" }))
    await user.click(screen.getByRole("menuitem", { name: "Split this kind" }))
    expect(onMergeKind).toHaveBeenCalledTimes(2)
  })

  it("merges every kind from the toolbar, swaps its tooltip, hides reset while merge-all can undo it, and leaves a root-only fixed kind unmerged", () => {
    const onMergeAllKinds = vi.fn()
    const onShowAllKinds = vi.fn()
    const { rerender } = render(view({ legend, modes: SHOW_ALL_KINDS, fixedKind: "other", onMergeAllKinds, onShowAllKinds }))
    const all = screen.getByRole("button", { name: "Merge all kinds" })
    expect(all).toHaveAttribute("aria-pressed", "false")
    expect(all).toHaveAttribute("title", "Merge all kinds")
    expect(screen.queryByRole("button", { name: "Show all kinds" })).toBeNull()
    fireEvent.click(all)
    expect(onMergeAllKinds).toHaveBeenCalled()

    rerender(view({ legend, modes: mergeAllKinds(SHOW_ALL_KINDS), fixedKind: "other", onMergeAllKinds, onShowAllKinds }))
    const pressed = screen.getByRole("button", { name: "Merge all kinds" })
    expect(pressed).toHaveAttribute("aria-pressed", "true")
    expect(pressed).toHaveAttribute("title", "Unmerge all kinds")
    // Merge-all itself undoes full merging, so Reset stays invisible in its reserved slot.
    expect(screen.queryByRole("button", { name: "Show all kinds" })).toBeNull()
    expect(screen.getByRole("button", { name: "Other · 1" })).toHaveAttribute("data-kind-mode", "show")
    expect(screen.getByRole("button", { name: "Domain · 2 · merged" })).toHaveAttribute("data-kind-mode", "merge")
  })

  it.each(["{Enter}", " "])("opens a kind menu with %j and restores focus on Escape", async (key) => {
    const user = userEvent.setup()
    render(view({ legend, modes: SHOW_ALL_KINDS, onToggleKind: vi.fn(), onMergeKind: vi.fn() }))
    const trigger = screen.getByRole("button", { name: "Domain · 2" })
    trigger.focus()
    await user.keyboard(key)
    const hideItem = screen.getByRole("menuitem", { name: "Hide this kind" })
    const mergeItem = screen.getByRole("menuitem", { name: "Merge this kind" })
    expect(hideItem).toHaveFocus()
    await user.keyboard("{ArrowDown}")
    expect(mergeItem).toHaveFocus()
    await user.keyboard("{ArrowUp}")
    expect(hideItem).toHaveFocus()
    await user.keyboard("{Escape}")
    expect(screen.queryByRole("menu", { name: "Domain · 2" })).toBeNull()
    expect(trigger).toHaveFocus()
  })

  it("filters hidden nodes and links directly through ForceGraph visibility callbacks", () => {
    render(view({ nodes: [{ id: "a", label: "A", slot: 0, ring: "settled" }] }))
    expect(captured.nodeVisibility?.({ hidden: false })).toBe(true)
    expect(captured.nodeVisibility?.({ hidden: true })).toBe(false)
    expect(captured.linkVisibility?.({ source: { hidden: false }, target: { hidden: false } })).toBe(true)
    expect(captured.linkVisibility?.({ source: { hidden: false }, target: { hidden: true } })).toBe(false)
  })

  it("draws the kind's artwork in its entry", () => {
    render(view({ legend }))
    const entry = screen.getByRole("button", { name: "Domain · 2" })
    expect(entry.querySelector("[aria-hidden]")).toHaveStyle({ backgroundColor: "hsl(var(--easm-domain))" })
  })
})

describe("the side-panel graph", () => {
  it("gives each catalog kind its own color in both the legend and the canvas", () => {
    const colors = KINDS.map(({ id }) => kindToken(id))
    expect(new Set(colors).size).toBe(KINDS.length)
    expect(KINDS.map(({ id }) => slotToken(kindSlot(id)))).toEqual(colors)
  })

  it("paints the task anchor in its own colour and icon, after every catalog kind", () => {
    expect(ANCHOR_SLOT).toBe(KINDS.length)
    expect(slotToken(ANCHOR_SLOT)).toBe("--graph-task")
    expect(KINDS.map(({ id }) => kindToken(id))).not.toContain("--graph-task")
    expect(SLOT_ICONS).toHaveLength(KINDS.length + 1)
    expect(SLOT_ICONS.slice(0, KINDS.length)).not.toContain(SLOT_ICONS[ANCHOR_SLOT])
  })

  it("keeps its height as a minimum so a long list cannot squeeze it", () => {
    render(<GraphView nodes={[]} links={[]} highlighted={new Set()} selected={null} legend={[]} text={text} onSelect={() => {}} />)
    const stage = screen.getByRole("group", { name: "Graph" })
    expect(stage).toHaveClass("shrink-0")
    expect(stage).toHaveStyle({ height: "280px", minHeight: "280px" })
    expect(screen.queryByRole("list", { name: "Subject kinds" })).not.toBeInTheDocument()
  })

  it("shows the original sidebar name as plain text even when it contains markup", () => {
    const label = "<b>merchant-settlement-review.xlsx</b>"
    render(view({ nodes: [{ id: "n", label, slot: 0, ring: "settled" }] }))
    fireEvent.pointerEnter(screen.getByTestId("graph-stage"))
    act(() => captured.hover({ id: "n" }))
    const tooltip = screen.getByTestId("graph-hover-name")
    expect(tooltip).toHaveTextContent(label)
    expect(tooltip).toHaveProperty("childElementCount", 0)
    const anchor = screen.getByTestId("graph-hover-anchor")
    expect(anchor).toHaveStyle({ left: "141px", top: "131px", width: "18px", height: "18px" })

    // Reproject when the hovered node moves during dragging or layout ticks.
    act(() => captured.nodeDrag({ id: "n", fullLabel: label, radius: 9, x: 40, y: 20 }))
    expect(screen.getByTestId("graph-hover-anchor")).toHaveStyle({ left: "181px", top: "151px", width: "18px", height: "18px" })
  })

  it("keeps the enlarged graph free of duplicate tooltips", () => {
    render(<GraphView fill nodes={[{ id: "n", label: "one subject", slot: 0, ring: "settled" }]} links={[]} highlighted={new Set()} selected={null} legend={[]} text={text} onSelect={() => {}} />)
    expect(captured.nodeLabel({ label: "one subject" })).toBe("")
    fireEvent.pointerEnter(screen.getByTestId("graph-stage"))
    act(() => captured.hover({ id: "n" }))
    expect(screen.queryByTestId("graph-hover-name")).toBeNull()
  })

  it("fills the enlarged dialog instead of locking that minimum", () => {
    render(<GraphView nodes={[]} links={[]} highlighted={new Set()} selected={null} fill legend={[]} text={text} onSelect={() => {}} />)
    const stage = screen.getByRole("group", { name: "Graph" })
    expect(stage).not.toHaveClass("shrink-0")
    expect(stage).not.toHaveStyle({ minHeight: "280px" })
  })
})

describe("the graph viewport after an edge-only update", () => {
  afterEach(() => vi.restoreAllMocks())

  it.each(["wheel", "pan", "toolbar", "automatic zoom"] as const)("handles %s without losing the chosen view", (input) => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(300)
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(280)
    const nodes = [
      { id: "a", label: "A", slot: 0, ring: "settled" as const },
      { id: "b", label: "B", slot: 0, ring: "settled" as const },
    ]
    const { container, rerender } = render(view({
      nodes, links: [{ id: "ab", from: "a", to: "b", retracted: false }],
    }))
    const canvas = container.querySelector("canvas")!
    fireEvent.click(screen.getByRole("button", { name: "Out" }))
    const before = captured.viewport()
    expect(before.zoom).toBeCloseTo(0.7)
    rerender(view({ nodes }))

    if (input === "wheel") {
      fireEvent.wheel(canvas)
      expect(captured.viewport().zoom).toBeCloseTo(1.2)
    } else if (input === "pan") {
      fireEvent.pointerDown(canvas, { button: 0 })
      captured.changeViewport({ ...before, x: 24, y: 12 })
      expect(captured.viewport()).toEqual({ ...before, x: 24, y: 12 })
    } else if (input === "toolbar") {
      fireEvent.click(screen.getByRole("button", { name: "In" }))
      expect(captured.viewport().zoom).toBeCloseTo(1)
    } else {
      captured.changeViewport({ zoom: 0.9, x: 24, y: 12 })
      expect(captured.viewport()).toEqual(before)
    }
  })
})
