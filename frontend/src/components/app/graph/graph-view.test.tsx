import { render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { KINDS, kindSlot } from "../../../lib/graph/kinds"
import { GraphView } from "./graph-view"
import { kindToken, slotToken } from "./kind-style"

const captured = vi.hoisted(() => ({ nodeLabel: (_node: { label: string }) => "unset" }))

vi.mock("force-graph", () => ({
  default: function ForceGraph() {
    let data = { nodes: [] as { id: string }[], links: [] as { retracted?: boolean }[] }
    const proxy: object = new Proxy({}, {
      get(_target, prop) {
        if (prop === "graphData") {
          return (next?: typeof data) => {
            if (next) data = next
            return next ? proxy : data
          }
        }
        if (prop === "nodeLabel") return (fn: typeof captured.nodeLabel) => { captured.nodeLabel = fn; return proxy }
        return () => proxy
      },
    })
    return proxy
  },
}))

const text = { graph: "Graph", legend: "Subject kinds", empty: "Empty", fit: "Fit", zoomIn: "In", zoomOut: "Out" }

describe("the side-panel graph", () => {
  it("gives each catalog kind its own color in both the legend and the canvas", () => {
    const colors = KINDS.map(({ id }) => kindToken(id))
    expect(new Set(colors).size).toBe(KINDS.length)
    expect(KINDS.map(({ id }) => slotToken(kindSlot(id)))).toEqual(colors)
  })

  it("keeps its height as a minimum so a long list cannot squeeze it", () => {
    render(<GraphView nodes={[]} links={[]} highlighted={new Set()} selected={null} legend={[]} text={text} onSelect={() => {}} />)
    const stage = screen.getByRole("group", { name: "Graph" }).parentElement!
    expect(stage).toHaveClass("shrink-0")
    expect(stage).toHaveStyle({ height: "280px", minHeight: "280px" })
    expect(screen.queryByRole("list", { name: "Subject kinds" })).not.toBeInTheDocument()
  })

  it("names a node on the canvas only, with no second label under the pointer", () => {
    render(<GraphView nodes={[{ id: "n", label: "one subject", slot: 0, ring: "settled" }]} links={[]} highlighted={new Set()} selected={null} legend={[]} text={text} onSelect={() => {}} />)
    expect(captured.nodeLabel({ label: "one subject" })).toBe("")
  })

  it("fills the enlarged dialog instead of locking that minimum", () => {
    render(<GraphView nodes={[]} links={[]} highlighted={new Set()} selected={null} fill legend={[]} text={text} onSelect={() => {}} />)
    const stage = screen.getByRole("group", { name: "Graph" }).parentElement!
    expect(stage).not.toHaveClass("shrink-0")
    expect(stage).not.toHaveStyle({ minHeight: "280px" })
  })
})
