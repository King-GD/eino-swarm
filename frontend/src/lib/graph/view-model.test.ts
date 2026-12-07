import { describe, expect, it } from "vitest"
import {
  allKindsMerged, applyKindModes, branchIds, collapsedHidden, descendantCounts, drawnIds, isTreeEdge, kindCounts,
  mergeAllKinds, relatedTo, SHOW_ALL_KINDS, splitEdges, subjectTree, toggleCollapsed, toggleKindMerged,
  toggleKindVisible, unmergeAllKinds, visibleAncestor,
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

describe("merging a kind (EASM star grouping and unmerged hover ties)", () => {
  const nodes = [node("root", "company"), node("a", "domain"), node("b", "domain"), node("c", "ip"), node("d", "cert")]
  const edges = [
    { id: "r-a", from: "root", to: "a" },
    { id: "a-b", from: "a", to: "b" },
    { id: "r-c", from: "root", to: "c" },
    { id: "c-d", from: "c", to: "d" },
    { id: "b-d", from: "b", to: "d" },
  ]
  const sourceTree = subjectTree(nodes, edges, "root")
  const classify = (from: string, to: string, id: string) => ({ id, from, to })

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

  it("merges and unmerges every shown kind at once while leaving a hidden one out", () => {
    const hidden = toggleKindVisible(SHOW_ALL_KINDS, "ip")
    const all = mergeAllKinds(hidden, ["domain", "ip"])
    expect([...all.merged]).toEqual(["domain"])
    expect(allKindsMerged(all, ["domain", "ip"])).toBe(true)
    expect(allKindsMerged(hidden, ["domain", "ip"])).toBe(false)
    const undone = unmergeAllKinds(all)
    expect([...undone.merged]).toEqual([])
    expect([...undone.hidden]).toEqual(["ip"])
  })

  it("hangs each merged kind under one group tied to root with its real members below it", () => {
    const modes = toggleKindMerged(SHOW_ALL_KINDS, "domain")
    const applied = applyKindModes(nodes, edges, sourceTree, modes, classify)
    expect(applied.tree.rootId).toBe("root")
    expect(applied.groups.get("kind:domain")).toBe("domain")
    expect(applied.tree.children.get("kind:domain")?.sort()).toEqual(["a", "b"])
    expect(applied.tree.parent.get("kind:domain")).toBe("root")
    // Unmerged kinds stay attached to root without losing their branch.
    expect(applied.tree.parent.get("c")).toBe("root")
    expect(applied.tree.parent.get("d")).toBe("c")
  })

  it("merges all non-root kinds into star groups around root while keeping root unmerged", () => {
    const modes = mergeAllKinds(SHOW_ALL_KINDS, ["company", "domain", "ip", "cert"])
    const applied = applyKindModes(nodes, edges, sourceTree, modes, classify)
    expect(applied.tree.rootId).toBe("root")
    expect([...applied.groups.keys()].sort()).toEqual(["kind:cert", "kind:domain", "kind:ip"])
    expect(applied.tree.children.get("root")?.sort()).toEqual(["kind:cert", "kind:domain", "kind:ip"])
    expect(applied.tree.children.get("kind:domain")?.sort()).toEqual(["a", "b"])
    expect(applied.tree.children.get("kind:ip")).toEqual(["c"])
    expect(applied.tree.children.get("kind:cert")).toEqual(["d"])
  })

  it("re-attaches a shown child to its nearest shown ancestor when its parent's kind merges", () => {
    const modes = toggleKindMerged(SHOW_ALL_KINDS, "ip")
    const applied = applyKindModes(nodes, edges, sourceTree, modes, classify)
    expect(applied.tree.parent.get("d")).toBe("root")
    expect(applied.tree.parent.get("c")).toBe("kind:ip")
  })

  it("reserves subject ids so a group id never collides with an existing subject id", () => {
    const colliding = [node("root", "company"), node("kind:domain", "ip"), node("a", "domain")]
    const collidingEdges = [{ id: "e1", from: "root", to: "kind:domain" }, { id: "e2", from: "root", to: "a" }]
    const tree = subjectTree(colliding, collidingEdges, "root")
    const applied = applyKindModes(colliding, collidingEdges, tree, toggleKindMerged(SHOW_ALL_KINDS, "domain"), classify)
    const ids = applied.nodes.map((n) => n.id)
    expect(new Set(ids).size).toBe(ids.length)
    expect([...applied.groups.keys()]).toEqual(["kind:domain~2"])
  })

  it("reads real unmerged ties and cross-branch relations for an expanded member on hover", () => {
    // Hovering b (an expanded member of kind:domain) reads real ties: root -> a -> b and cross-branch b -> d.
    const direct = relatedTo(sourceTree, edges, "b")!
    expect([...direct.ids].sort()).toEqual(["a", "b", "d", "root"])
    expect(direct.links).toEqual(expect.arrayContaining([
      expect.objectContaining({ from: "root", to: "a", relation: false }),
      expect.objectContaining({ from: "a", to: "b", relation: false }),
      expect.objectContaining({ from: "b", to: "d", relation: true }),
    ]))
    // Root and unknown/group ids return null so the view tree answers for them.
    expect(relatedTo(sourceTree, edges, "root")).toBeNull()
    expect(relatedTo(sourceTree, edges, "kind:domain")).toBeNull()
    expect(relatedTo(sourceTree, edges, null)).toBeNull()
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
