import { expect, it } from "vitest"
import { hoverRelations, indexResult } from "./model"
import type { EasmResult } from "./types"

// A target with two branches; the relation links a leaf of one to a node of
// the other. Structure only: the words in labels carry no meaning.
function portrait(relations: EasmResult["relations"]): EasmResult {
  return {
    schema_version: 1, title: "T", collection: { status: "done", steps: [] }, heat: [], components: [],
    nodes: [
      { id: "r", kind: "root", label: "R" },
      { id: "a", kind: "domain", label: "A" },
      { id: "a1", kind: "feature", featureKind: "icp", label: "A1" },
      { id: "b", kind: "domain", label: "B" },
      { id: "b1", kind: "feature", featureKind: "cert", label: "B1" },
    ],
    edges: [
      { source: "r", target: "a", confirmed: true }, { source: "a", target: "a1", confirmed: true },
      { source: "r", target: "b", confirmed: true }, { source: "b", target: "b1" },
    ],
    relations,
  }
}
const all = new Set(["r", "a", "a1", "b", "b1"])

it("draws a hovered node's own cross-branch links from either end", () => {
  const index = indexResult(portrait([{ source: "a1", target: "b", type: "icp_covers", confirmed: true }]))
  expect(hoverRelations(index, "a1", all)).toEqual([{ source: "a1", target: "b", confirmed: true }])
  expect(hoverRelations(index, "b", all)).toEqual([{ source: "a1", target: "b", confirmed: true }])
  // A node on the same branch as one end has no line of its own.
  expect(hoverRelations(index, "a", all)).toEqual([])
  expect(hoverRelations(index, "b1", all)).toEqual([])
})

it("keeps pending relations dashed and merges duplicate pairs toward confirmed", () => {
  const pending = indexResult(portrait([{ source: "a1", target: "b1", type: "published_on", confirmed: false }]))
  expect(hoverRelations(pending, "a1", all)).toEqual([{ source: "a1", target: "b1", confirmed: false }])
  const twice = indexResult(portrait([
    { source: "a1", target: "b1", type: "published_on", confirmed: false },
    { source: "a1", target: "b1", type: "cert_covers", confirmed: true },
  ]))
  expect(hoverRelations(twice, "a1", all)).toEqual([{ source: "a1", target: "b1", confirmed: true }])
})

it("never draws a relation for the target, a tree edge, a missing node or a hidden end", () => {
  const index = indexResult(portrait([
    { source: "r", target: "b1", type: "same_entity", confirmed: true },
    { source: "a", target: "a1", type: "icp_covers", confirmed: true },
    { source: "b1", target: "a", type: "cert_covers", confirmed: true },
    { source: "a1", target: "gone", type: "icp_covers", confirmed: true },
  ]))
  expect(hoverRelations(index, "r", all)).toEqual([])
  expect(index.relations.get("a1")).toBeUndefined()
  expect(hoverRelations(index, "b1", all)).toEqual([{ source: "b1", target: "a", confirmed: true }])
  // Hidden by type, merged away or collapsed: the far end is not drawn.
  expect(hoverRelations(index, "b1", new Set(["r", "b", "b1"]))).toEqual([])
})

it("treats a portrait without relations like before", () => {
  const index = indexResult(portrait(undefined))
  expect(index.relations.size).toBe(0)
  expect(hoverRelations(index, "a1", all)).toEqual([])
})
