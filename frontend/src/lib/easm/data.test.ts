import { describe, expect, it } from "vitest"
import { isEasmResult, sectionLoading } from "./data"
import { projectEasmResult } from "./model"
import type { EasmResult } from "./types"

const fixture: EasmResult = {
  schema_version: 1, title: "Fixture portrait",
  collection: { status: "done", steps: [] },
  nodes: [
    { id: "root|x", kind: "root", label: "x" },
    { id: "domain|x.test", kind: "domain", label: "x.test" },
  ],
  edges: [{ source: "root|x", target: "domain|x.test" }],
  heat: [{ date: "2026-01-01", value: 1 }, { date: "2026-01-02", value: 2 }],
  components: [{ name: "nginx", count: 1, tags: [{ type: "hot" }, { type: "cve" }] }],
}

describe("EASM snapshot relationships", () => {
  it("accepts a valid empty state and cumulative snapshots", () => {
    expect(isEasmResult({ ...fixture, nodes: [], edges: [], heat: [], components: [] })).toBe(true)
    expect(isEasmResult({ ...fixture, nodes: fixture.nodes.slice(0, 1), edges: [] })).toBe(true)
    expect(isEasmResult(fixture)).toBe(true)
    expect(isEasmResult({ ...fixture, schema_version: 2 })).toBe(false)
    expect(isEasmResult({ ...fixture, title: "" })).toBe(false)
    expect(isEasmResult(null)).toBe(false)
    expect(isEasmResult({ ...fixture, collection: undefined })).toBe(false)
  })

  it("shows loading only for steps an older host is still collecting", () => {
    const result: EasmResult = { ...fixture, collection: { status: "running", steps: [
      { id: "heat", status: "running" },
      { id: "components", status: "pending" },
      { id: "summary", status: "done" },
      { id: "clouds", status: "skipped", code: "no_query" },
    ] } }
    expect(sectionLoading(result, "heat", "running")).toBe(true)
    expect(sectionLoading(result, "components", "running")).toBe(true)
    expect(sectionLoading(result, "summary", "running")).toBe(false)
    expect(sectionLoading(result, "clouds", "running")).toBe(false)
    expect(sectionLoading(result, "organizations", "running")).toBe(false)
    // The saved step can still say "running" after restart or Stop.
    expect(sectionLoading(result, "heat", "interrupted")).toBe(false)
    expect(sectionLoading(result, "heat", "finished")).toBe(false)
    expect(sectionLoading(result, "heat")).toBe(false)
  })

  it("rejects duplicate IDs, invalid roots and dangling references", () => {
    expect(isEasmResult({ ...fixture, nodes: [...fixture.nodes, fixture.nodes[1]] })).toBe(false)
    expect(isEasmResult({ ...fixture, nodes: fixture.nodes.slice(1) })).toBe(false)
    expect(isEasmResult({ ...fixture, nodes: [...fixture.nodes, { ...fixture.nodes[0], id: "root|two" }] })).toBe(false)
    expect(isEasmResult({ ...fixture, edges: [{ source: "root|x", target: "missing" }] })).toBe(false)
    const nodes = [{ ...fixture.nodes[0], detail: { features: [{ kind: "domain", value: "x.test", node_id: "missing" }] } }]
    expect(isEasmResult({ ...fixture, nodes, edges: [] })).toBe(false)
    nodes[0].detail.features[0].node_id = "root|x"
    expect(isEasmResult({ ...fixture, nodes, edges: [] })).toBe(true)
  })

  it("preserves an older missing source without drawing its detached clue", () => {
    const detached = { id: "domain|detached.test", kind: "domain", label: "detached.test" } as const
    const edge = { source: "company|missing", target: detached.id, confirmed: true }
    const saved = { ...fixture, nodes: [...fixture.nodes, detached], edges: [...fixture.edges, edge] }
    expect(isEasmResult(saved)).toBe(true)
    expect(projectEasmResult(saved)).toEqual(fixture)
    expect(saved.nodes).toContain(detached)
    expect(saved.edges).toContain(edge)

    for (const source of ["", 0, null, undefined]) {
      expect(isEasmResult({ ...saved, edges: [...fixture.edges, { ...edge, source }] })).toBe(false)
    }
  })

  it("rejects invalid or unsorted dates and repeated component tag types", () => {
    expect(isEasmResult({ ...fixture, heat: [...fixture.heat].reverse() })).toBe(false)
    expect(isEasmResult({ ...fixture, heat: [fixture.heat[0], fixture.heat[0]] })).toBe(false)
    expect(isEasmResult({ ...fixture, heat: [{ date: "2026-02-30", value: 1 }] })).toBe(false)
    expect(isEasmResult({ ...fixture, components: [{ name: "nginx", count: 1, tags: [{ type: "hot" }, { type: "hot" }] }] })).toBe(false)
  })

  it("rejects a second incoming edge, a self edge or a source for the root", () => {
    const nodes: EasmResult["nodes"] = [...fixture.nodes, { id: "company", kind: "company", label: "Company" }]
    for (const edge of [
      { source: "company", target: "domain|x.test" },
      { source: "company", target: "company" },
      { source: "company", target: "root|x" },
      fixture.edges[0],
    ]) {
      expect(isEasmResult({ ...fixture, nodes, edges: [...fixture.edges, edge] })).toBe(false)
    }
    expect(isEasmResult({ ...fixture, nodes, edges: [...fixture.edges, { source: "root|x", target: "company" }] })).toBe(true)
  })
})
