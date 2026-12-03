import { expect, it } from "vitest"
import { applyKindModes, collapsedHidden, groupId, indexResult, relatedTo } from "./model"
import type { EasmResult } from "./types"

// A target, one company, two people found through it, and a cross-branch
// relation. Structure only: label words carry no meaning.
const portrait: EasmResult = {
  schema_version: 1, title: "T", collection: { status: "done", steps: [] }, heat: [], components: [],
  nodes: [
    { id: "r", kind: "root", label: "R" },
    { id: "c", kind: "company", label: "C" },
    { id: "p1", kind: "feature", featureKind: "person", label: "P1" },
    { id: "p2", kind: "feature", featureKind: "person", label: "P2" },
    { id: "d", kind: "domain", label: "D" },
  ],
  edges: [
    { source: "r", target: "c", confirmed: true }, { source: "c", target: "p1", confirmed: true },
    { source: "c", target: "p2" }, { source: "r", target: "d", confirmed: true },
  ],
  relations: [{ source: "p1", target: "d", type: "same_entity", confirmed: false }],
}

it("keeps a merged member tied to the clue that found it, not to its group", () => {
  const source = indexResult(portrait)
  const related = relatedTo(source, portrait.edges, "p1")!
  expect([...related.ids].sort()).toEqual(["c", "d", "p1", "r"])
  expect(related.links).toEqual(expect.arrayContaining([
    { source: "c", target: "p1", confirmed: true, relation: false },
    { source: "r", target: "c", confirmed: true, relation: false },
    { source: "p1", target: "d", confirmed: false, relation: true },
  ]))
  // The sibling found through the same clue is not tied to it.
  expect(related.ids.has("p2")).toBe(false)
  // Merging only regroups: the unmerged ties are what a hover lights.
  const merged = applyKindModes(portrait, { fallback: "show", byKind: new Map([["person", "group"]]) }, () => "G")
  expect(merged.edges.some((edge) => edge.source === "c" && edge.target === "p1")).toBe(false)
  expect(relatedTo(source, portrait.edges, "p1")!.ids).toEqual(related.ids)
})

it("names the related nodes a collapsed group hides, leaving the rest folded", () => {
  const merged = applyKindModes(portrait, { fallback: "show", byKind: new Map([["person", "group"]]) }, () => "G")
  const hidden = collapsedHidden(indexResult(merged).tree, new Set([groupId("person")]))
  const related = relatedTo(indexResult(portrait), portrait.edges, "c")!
  expect([...related.ids].filter((id) => hidden.has(id)).sort()).toEqual(["p1", "p2"])
  const fromDomain = relatedTo(indexResult(portrait), portrait.edges, "d")!
  expect([...fromDomain.ids].filter((id) => hidden.has(id))).toEqual(["p1"])
})

it("lights a visible grandchild and its saved link without revealing the folded grandchild", () => {
  const deeper: EasmResult = {
    ...portrait,
    nodes: [...portrait.nodes, { id: "cert", kind: "feature", featureKind: "cert", label: "Certificate" }],
    edges: [...portrait.edges, { source: "p1", target: "cert", confirmed: true }],
  }
  const source = indexResult(deeper)
  const direct = relatedTo(source, deeper.edges, "c")!
  expect(direct.ids.has("cert")).toBe(false)
  const drawn = new Set(deeper.nodes.map((node) => node.id))
  const highlight = relatedTo(source, deeper.edges, "c", drawn)!
  const link = { source: "p1", target: "cert", confirmed: true, relation: false }
  expect(highlight.ids.has("cert")).toBe(true)
  expect(highlight.ids.has("d")).toBe(false)
  expect(highlight.links).toContainEqual(link)
  drawn.delete("cert")
  expect(relatedTo(source, deeper.edges, "c", drawn)).toEqual(direct)
})

it("leaves the target, group nodes and missing ids to the view's own tree", () => {
  const source = indexResult(portrait)
  expect(relatedTo(source, portrait.edges, "r")).toBeNull()
  expect(relatedTo(source, portrait.edges, groupId("person"))).toBeNull()
  expect(relatedTo(source, portrait.edges, null)).toBeNull()
})
