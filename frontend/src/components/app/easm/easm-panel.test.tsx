import { fireEvent, render, screen } from "@testing-library/react"
import type { ComponentProps } from "react"
import { expect, it, vi } from "vitest"
import { SHOW_ALL_KINDS } from "../../../lib/easm/model"
import type { EasmResult } from "../../../lib/easm/types"
import type { AssetGraph } from "./asset-graph"
import { EasmPanel } from "./easm-panel"

const seen = vi.hoisted(() => vi.fn<(props: ComponentProps<typeof AssetGraph>) => void>())
vi.mock("./asset-graph", () => ({
  AssetGraph: (props: ComponentProps<typeof AssetGraph>) => {
    seen(props)
    return <>
      <button type="button" onClick={() => props.onModesChange?.({ fallback: "show", byKind: new Map([["domain", "hide"]]) })}>
        Hide domains
      </button>
      <button type="button" onClick={() => props.onModesChange?.(SHOW_ALL_KINDS)}>Show all</button>
    </>
  },
}))

it("shares the source index when showing all nodes and keeps the filtered index separate", () => {
  const result: EasmResult = {
    schema_version: 1, title: "Subject", collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [{ id: "root", kind: "root", label: "Subject" }, { id: "domain", kind: "domain", label: "example.test" }],
    edges: [{ source: "root", target: "domain", confirmed: true }],
  }
  render(<EasmPanel result={result} savedNodeIds={new Set(result.nodes.map((node) => node.id))} />)
  const graph = () => seen.mock.lastCall![0]
  const source = graph().source!.index
  expect(graph().index === source).toBe(true)

  fireEvent.click(screen.getByRole("button", { name: "Hide domains" }))
  expect(graph().index.byId.has("domain")).toBe(false)
  expect(graph().source!.index).toBe(source)
  expect(source.byId.has("domain")).toBe(true)

  fireEvent.click(screen.getByRole("button", { name: "Show all" }))
  expect(graph().index === source).toBe(true)
})
