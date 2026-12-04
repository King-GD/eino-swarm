import { describe, expect, it } from "vitest"
import {
  allKindsMerged, branchIds, collapsedHidden, descendantCounts, drawnIds, kindCounts, mergeAllKinds, mergeGroups,
  SHOW_ALL_KINDS, subjectTree, toggleCollapsed, toggleKindMerged, toggleKindVisible, visibleAncestor,
  type FoldEdge, type FoldNode,
} from "./view-model"

const node = (id: string, kind = "domain", scope = false): FoldNode => ({ id, kind, ...(scope ? { scope: true as const } : {}) })
const edge = (from: string, to: string): FoldEdge => ({ from, to })

describe("the tree the canvas folds", () => {
  it("hangs the whole picture from the scope node when the task has one", () => {
    const tree = subjectTree(
      [node("s1"), node("s2"), node("s3"), node("task", "other", true)],
      [edge("task", "s1"), edge("task", "s3"), edge("s1", "s2")],
    )
    expect(tree.rootId).toBe("task")
    expect(tree.parent.get("s1")).toBe("task")
    expect(tree.parent.get("s2")).toBe("s1")
  })

  it("starts from the most connected subject without a scope node", () => {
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
})

describe("folding a branch", () => {
  const tree = subjectTree(
    [node("root", "other", true), node("a"), node("b"), node("c")],
    [edge("root", "a"), edge("a", "b"), edge("b", "c")],
  )

  it("hides everything below the collapsed node and nothing above it", () => {
    expect([...collapsedHidden(tree, new Set(["a"]))].sort()).toEqual(["b", "c"])
  })

  it("folds a nested collapse once even when both ancestors are folded", () => {
    expect([...collapsedHidden(tree, new Set(["a", "b"]))].sort()).toEqual(["b", "c"])
  })

  it("counts descendants for the badge without counting the node itself", () => {
    const counts = descendantCounts(tree)
    expect(counts.get("root")).toBe(3)
    expect(counts.get("a")).toBe(2)
    expect(counts.get("c")).toBe(0)
  })

  it("lights the path to the root and the whole branch below the hovered node", () => {
    expect([...branchIds(tree, "b")].sort()).toEqual(["a", "b", "c", "root"])
    expect([...branchIds(tree, "root")].sort()).toEqual(["a", "root"])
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
  const nodes = [node("root", "", true), node("a", "domain"), node("b", "domain"), node("c", "ip")]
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

  it("keeps the scope node out of a merged kind", () => {
    const picture = mergeGroups(nodes, edges, mergeAllKinds(SHOW_ALL_KINDS, ["domain", "ip"]))
    expect(picture.nodes.map((n) => n.id).sort()).toEqual(["kind:domain", "kind:ip", "root"])
    expect(picture.edges).toEqual([{ from: "root", to: "kind:domain" }, { from: "root", to: "kind:ip" }])
  })
})

describe("what the canvas paints", () => {
  const nodes = [node("root", "", true), node("a", "domain"), node("b", "domain"), node("c", "ip")]

  it("keeps a folded branch and a switched-off kind out of the picture", () => {
    const tree = subjectTree(nodes, [edge("root", "a"), edge("a", "b"), edge("root", "c")])
    expect([...drawnIds(nodes, SHOW_ALL_KINDS, new Set()).values()]).toEqual(["root", "a", "b", "c"])
    // A hidden kind still leaves the other kinds' subjects in place.
    expect([...drawnIds(nodes, { hidden: new Set(["ip"]), merged: new Set() }, new Set())]).toEqual(["root", "a", "b"])
    const folded = collapsedHidden(tree, new Set(["a"]))
    expect([...drawnIds(nodes, SHOW_ALL_KINDS, folded)]).toEqual(["root", "a", "c"])
  })

  it("never drops the scope node, which no legend can switch off", () => {
    expect([...drawnIds(nodes, { hidden: new Set(["", "domain", "ip"]), merged: new Set() }, new Set())]).toEqual(["root"])
  })

  it("keeps the subject the picture hangs from even when its kind is off", () => {
    // Without the anchor the remaining kinds would describe an unrooted forest.
    expect([...drawnIds(nodes, { hidden: new Set(["domain"]), merged: new Set() }, new Set(), "a")]).toEqual(["root", "a", "c"])
    expect([...drawnIds(nodes, { hidden: new Set(["domain"]), merged: new Set() }, new Set())]).toEqual(["root", "c"])
  })

  it("counts the subjects of each kind for the legend, scope excluded", () => {
    const counts = kindCounts(nodes)
    expect(counts.get("domain")).toBe(2)
    expect(counts.get("ip")).toBe(1)
    expect(counts.has("")).toBe(false)
  })
})
