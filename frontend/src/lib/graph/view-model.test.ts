import { describe, expect, it } from "vitest"
import {
  allKindsMerged, branchIds, collapsedHidden, descendantCounts, drawnIds, isTreeEdge, kindCounts, mergeAllKinds, mergeGroups,
  SHOW_ALL_KINDS, splitEdges, subjectTree, toggleCollapsed, toggleKindMerged, toggleKindVisible, visibleAncestor,
  type FoldEdge, type FoldNode,
} from "./view-model"

const node = (id: string, kind = "domain"): FoldNode => ({ id, kind })
const edge = (from: string, to: string): FoldEdge => ({ from, to })

describe("the tree the canvas folds", () => {
  it("starts from the most connected subject", () => {
    const tree = subjectTree([node("a"), node("b"), node("c")], [edge("b", "a"), edge("b", "c")])
    expect(tree.rootId).toBe("b")
    expect(tree.parent.get("a")).toBe("b")
    expect(tree.parent.get("c")).toBe("b")
  })

  it("breaks a degree tie by id so a reload keeps the same shape", () => {
    const tree = subjectTree([node("b"), node("a")], [edge("a", "b")])
    expect(tree.rootId).toBe("a")
  })

  it("gives every disconnected component its own start instead of dropping it", () => {
    const tree = subjectTree([node("a"), node("b"), node("c"), node("d")], [edge("a", "b")])
    expect(tree.rootId).toBe("a")
    expect(tree.parent.get("b")).toBe("a")
    // c and d touch no link, so each is its own component's start rather than absent.
    expect(tree.roots).toEqual(["a", "c", "d"])
  })

  it("ignores a link to a subject that is not on this page and self links", () => {
    const tree = subjectTree([node("a")], [edge("a", "a"), edge("a", "missing")])
    expect(tree.children.get("a")).toBeUndefined()
  })

  it("covers a cycle exactly once instead of following it forever", () => {
    const tree = subjectTree([node("a"), node("b"), node("c")], [edge("a", "b"), edge("b", "c"), edge("c", "a")])
    expect([...tree.parent.keys()].sort()).toEqual(["b", "c"])
  })

  it("keeps the shape stable when two relations connect the same subjects", () => {
    // A second recorded relation is not a second neighbour: counting it twice
    // would make that pair look more connected and move the whole tree.
    const once = subjectTree([node("a"), node("b"), node("c"), node("d")],
      [edge("a", "b"), edge("c", "d")])
    const twice = subjectTree([node("a"), node("b"), node("c"), node("d")],
      [edge("a", "b"), edge("c", "d"), edge("c", "d")])
    expect(twice.rootId).toBe(once.rootId)
    expect([...twice.parent]).toEqual([...once.parent])
  })

  it("splits cross-branch verified links out of the default tree and draws one line per pair while keeping unverified history", () => {
    const nodes = [node("root"), node("a"), node("b"), node("c"), node("d"), node("e")]
    const verified = [
      { id: "r-a", from: "root", to: "a" },
      { id: "r-a-2", from: "root", to: "a" },
      { id: "r-b", from: "root", to: "b" },
      { id: "r-e", from: "root", to: "e" },
      { id: "a-c", from: "a", to: "c" },
      { id: "b-d", from: "b", to: "d" },
      { id: "cross", from: "c", to: "d" },
      { id: "cross-2", from: "d", to: "c" },
    ]
    const unverified = { id: "legacy", from: "root", to: "d", unverifiedLegacyReplay: true }
    const unverifiedSamePair = { id: "legacy-on-verified", from: "root", to: "a", unverifiedLegacyReplay: true }
    const tree = subjectTree(nodes, verified)
    expect(tree.rootId).toBe("root")
    expect(isTreeEdge(tree, verified[0])).toBe(true)
    expect(isTreeEdge(tree, verified[6])).toBe(false)
    const { treeEdges, relationEdges } = splitEdges(tree, [...verified, unverified, unverifiedSamePair])
    expect(treeEdges.map((e) => e.id)).toEqual(["r-a", "r-b", "r-e", "a-c", "b-d", "legacy"])
    expect(relationEdges.map((e) => e.id)).toEqual(["cross"])
  })
})

describe("folding a branch", () => {
  const tree = subjectTree(
    [node("root", "other"), node("a"), node("b"), node("c"), node("x"), node("y")],
    [edge("root", "a"), edge("a", "b"), edge("b", "c"), edge("root", "x"), edge("root", "y")],
  )

  it("hides everything below the collapsed node and nothing above it", () => {
    expect([...collapsedHidden(tree, new Set(["a"]))].sort()).toEqual(["b", "c"])
  })

  it("folds a nested collapse once even when both ancestors are folded", () => {
    expect([...collapsedHidden(tree, new Set(["a", "b"]))].sort()).toEqual(["b", "c"])
  })

  it("counts descendants for the badge without counting the node itself", () => {
    const counts = descendantCounts(tree)
    expect(counts.get("root")).toBe(5)
    expect(counts.get("a")).toBe(2)
    expect(counts.get("c")).toBe(0)
  })

  it("lights the path to the root and the whole branch below the hovered node", () => {
    expect([...branchIds(tree, "b")].sort()).toEqual(["a", "b", "c", "root"])
    expect([...branchIds(tree, "root")].sort()).toEqual(["a", "root", "x", "y"])
    expect(branchIds(tree, null).size).toBe(0)
  })

  it("moves a selection up to the node that still hides it", () => {
    const drawn = new Set(["root", "a"])
    expect(visibleAncestor(tree, "c", drawn)).toBe("a")
    expect(visibleAncestor(tree, "a", drawn)).toBe("a")
    expect(visibleAncestor(tree, "missing", drawn)).toBeNull()
  })

  it("toggles one node without touching the folds it was given", () => {
    const folded = new Set(["a"])
    expect([...toggleCollapsed(folded, "b")].sort()).toEqual(["a", "b"])
    expect([...toggleCollapsed(folded, "a")]).toEqual([])
    expect([...folded]).toEqual(["a"])
  })
})

describe("switching a kind off", () => {  it("toggles one kind and refuses to hide the fixed kind", () => {
    const off = toggleKindVisible(SHOW_ALL_KINDS, "domain")
    expect([...off.hidden]).toEqual(["domain"])
    expect([...toggleKindVisible(off, "domain").hidden]).toEqual([])
    expect(toggleKindVisible(SHOW_ALL_KINDS, "company", "company")).toBe(SHOW_ALL_KINDS)
  })

  it("does not mutate the modes it is given", () => {
    const before = new Set(["ip"])
    toggleKindVisible({ hidden: before, merged: new Set() }, "domain")
    expect([...before]).toEqual(["ip"])
  })
})

describe("merging a kind", () => {
  const nodes = [node("root", "company"), node("a", "domain"), node("b", "domain"), node("c", "ip")]
  const edges = [edge("root", "a"), edge("a", "b"), edge("root", "c")]

  it("switches one kind between merged and split without touching the others", () => {
    const merged = toggleKindMerged(SHOW_ALL_KINDS, "domain")
    expect([...merged.merged]).toEqual(["domain"])
    expect([...toggleKindMerged(merged, "domain").merged]).toEqual([])
    expect(toggleKindMerged(SHOW_ALL_KINDS, "domain", "domain")).toBe(SHOW_ALL_KINDS)
  })

  it("refuses to merge a hidden kind, and hiding a merged kind unmerges it", () => {
    const hidden = toggleKindVisible(SHOW_ALL_KINDS, "domain")
    expect(toggleKindMerged(hidden, "domain")).toBe(hidden)
    const both = toggleKindMerged(hidden, "ip")
    expect([...toggleKindVisible(both, "ip").merged]).toEqual([])
  })

  it("merges every shown kind at once and leaves a hidden one out", () => {
    const hidden = toggleKindVisible(SHOW_ALL_KINDS, "ip")
    const all = mergeAllKinds(hidden, ["domain", "ip"])
    expect([...all.merged]).toEqual(["domain"])
    expect(allKindsMerged(all, ["domain", "ip"])).toBe(true)
    expect(allKindsMerged(hidden, ["domain", "ip"])).toBe(false)
  })

  it("draws one node per merged kind and rewires its links", () => {
    const modes = toggleKindMerged(SHOW_ALL_KINDS, "domain")
    const picture = mergeGroups(nodes, edges, modes)
    expect(picture.nodes.map((n) => n.id).sort()).toEqual(["c", "kind:domain", "root"])
    expect(picture.nodes.find((n) => n.id === "kind:domain")?.group).toBe(2)
    // a and b collapsed into the group: a-b was a loop and root-a is the tie.
    expect(picture.edges).toEqual([{ from: "root", to: "kind:domain" }, { from: "root", to: "c" }])
  })

  it("preserves a subject whose kind was not merged", () => {
    const picture = mergeGroups(nodes, edges, mergeAllKinds(SHOW_ALL_KINDS, ["domain", "ip"]))
    expect(picture.nodes.map((n) => n.id).sort()).toEqual(["kind:domain", "kind:ip", "root"])
    expect(picture.edges).toEqual([{ from: "root", to: "kind:domain" }, { from: "root", to: "kind:ip" }])
  })

  // Two relations can run between one pair of subjects. The merge has to carry
  // each painted relation through the rewire instead of looking one up again by
  // its endpoints, which is how the second relation used to become a copy of
  // the first.
  const statement = (edge: FoldEdge & { label?: string }) => edge.label ?? ""

  it("keeps each recorded relation between the same two subjects", () => {
    const picture = mergeGroups(nodes, [
      { from: "a", to: "c", id: "owns", label: "owns" },
      { from: "a", to: "c", id: "uses", label: "uses" },
    ], toggleKindMerged(SHOW_ALL_KINDS, "ip"), statement)
    expect(picture.edges.map((edge) => [edge.id, edge.label])).toEqual([["owns", "owns"], ["uses", "uses"]])
  })

  it("folds only the relations that become the same statement", () => {
    const picture = mergeGroups(nodes, [
      { from: "c", to: "a", id: "first", label: "owns" },
      { from: "c", to: "b", id: "second", label: "owns" },
      { from: "c", to: "a", id: "third", label: "uses" },
    ], toggleKindMerged(SHOW_ALL_KINDS, "domain"), statement)
    // a and b are one group, so the two `owns` arrows are one arrow; `uses`
    // still says something else and stays.
    expect(picture.edges.map((edge) => [edge.id, edge.from, edge.to, edge.label])).toEqual([
      ["first", "c", "kind:domain", "owns"],
      ["third", "c", "kind:domain", "uses"],
    ])
  })

  it("keeps both directions of one relation", () => {
    // Direction is part of what the record says, so the two arrows between one
    // pair stay two arrows even when their label matches.
    const picture = mergeGroups(nodes, [
      { from: "a", to: "c", id: "forward", label: "owns" },
      { from: "c", to: "a", id: "reverse", label: "owns" },
    ], toggleKindMerged(SHOW_ALL_KINDS, "ip"), statement)
    expect(picture.edges.map((edge) => [edge.id, edge.from, edge.to])).toEqual([
      ["forward", "a", "kind:ip"],
      ["reverse", "kind:ip", "a"],
    ])
  })

  it("leaves untouched relations alone when another kind is merged", () => {
    const untouched = [
      { from: "a", to: "b", id: "first", label: "owns" },
      { from: "a", to: "b", id: "second", label: "owns" },
    ]
    const picture = mergeGroups(nodes, untouched, toggleKindMerged(SHOW_ALL_KINDS, "ip"), statement)
    expect(picture.edges).toEqual(untouched)
  })

  it("reserves subject ids even when their own kind is merged", () => {
    const picture = mergeGroups([node("kind:domain", "domain"), node("a", "domain")],
      [edge("kind:domain", "a")], toggleKindMerged(SHOW_ALL_KINDS, "domain"))
    expect(picture.remap.get("kind:domain")).not.toBe("kind:domain")
    expect(picture.nodes[0].group).toBe(2)
  })

  it("gives a merged group an id that no subject already uses", () => {
    // A subject id is opaque, so it can spell a group id. Two nodes sharing one
    // id would make the canvas paint one of them over the other.
    const picture = mergeGroups([node("kind:domain", "ip"), node("a", "domain")],
      [edge("kind:domain", "a")], toggleKindMerged(SHOW_ALL_KINDS, "domain"))
    const ids = picture.nodes.map((n) => n.id)
    expect(new Set(ids).size).toBe(ids.length)
    expect(picture.edges).toHaveLength(1)
    expect(picture.remap.get("a")).not.toBe("kind:domain")
  })
})

describe("what the canvas paints", () => {
  const nodes = [node("root", "company"), node("a", "domain"), node("b", "domain"), node("c", "ip")]

  it("keeps a folded branch and a switched-off kind out of the picture", () => {
    const tree = subjectTree(nodes, [edge("a", "root"), edge("a", "b"), edge("root", "c"), edge("a", "c")])
    expect([...drawnIds(nodes, SHOW_ALL_KINDS, new Set()).values()]).toEqual(["root", "a", "b", "c"])
    // A hidden kind still leaves the other kinds' subjects in place.
    expect([...drawnIds(nodes, { hidden: new Set(["ip"]), merged: new Set() }, new Set())]).toEqual(["root", "a", "b"])
    const folded = collapsedHidden(tree, new Set(["a"]))
    expect([...drawnIds(nodes, SHOW_ALL_KINDS, folded)]).toEqual(["a"])
  })

  it("keeps the subject the picture hangs from even when its kind is off", () => {
    // Without the anchor the remaining kinds would describe an unrooted forest.
    expect([...drawnIds(nodes, { hidden: new Set(["domain"]), merged: new Set() }, new Set(), "a")]).toEqual(["root", "a", "c"])
    expect([...drawnIds(nodes, { hidden: new Set(["domain"]), merged: new Set() }, new Set())]).toEqual(["root", "c"])
  })

  it("counts the subjects of each kind for the legend", () => {
    const counts = kindCounts(nodes)
    expect(counts.get("domain")).toBe(2)
    expect(counts.get("ip")).toBe(1)
    expect(counts.get("company")).toBe(1)
  })
})
