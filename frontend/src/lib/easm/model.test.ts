import { easmText } from "./messages"
import { describe, expect, it } from "vitest"
import { isEasmResult } from "./data"
import {
  applyKindModes, basisText, branchIds, collapsedHidden, descendantCounts, displayKind, foldByKind, graphLabel, groupId, highlightIds, hotDays, hoverIds, indexResult, isSafeLink,
  allKindsMerged, kindCounts, kindLabel, kindMode, mergeAllKinds, resultKinds, SHOW_ALL_KINDS, toggleKindHidden, toggleKindMerged,
  unmergeAllKinds, withKindMode, type KindModes,
  layoutOrder, nodeRadius, primaryTree, projectEasmResult, searchNodes, sortComponents, summaryStats, validity, visibleIds, wrapLabel,
} from "./model"
import type { EasmNode, EasmResult } from "./types"

const node = (id: string, kind: EasmNode["kind"], extra: Partial<EasmNode> = {}): EasmNode => ({ id, kind, label: id, ...extra })
// The root has two company children. The domain links to its certificate.
const result: EasmResult = {
  schema_version: 1, collection: { status: "done", steps: [] }, title: "EASM",
  nodes: [node("r", "root"), node("c", "company"), node("d", "domain"), node("o", "company"),
    node("cert", "feature", { featureKind: "cert", label: "*.example.test", detail: { serial: "0011223344556677" } }),
    node("mx", "feature", { featureKind: "mx" })],
  edges: [{ source: "r", target: "c", confirmed: true }, { source: "c", target: "d" }, { source: "d", target: "cert" }, { source: "r", target: "o" }],
  heat: [], components: [],
}

const zh = easmText("zh")

describe("EASM model", () => {
  it("shows only root-reachable clues and keeps a certificate under its first saved source", () => {
    const certificate = result.nodes[4]
    const other = node("other-domain", "domain", { detail: { features: [{ kind: "cert", value: certificate.label, node_id: certificate.id }] } })
    const duplicate = node("newer-cert", "feature", { featureKind: "cert", detail: { ...certificate.detail, issuer: "Other CA" } })
    const detached = [node("detached-a", "company"), node("detached-b", "company")]
    const saved: EasmResult = {
      ...result, nodes: [...result.nodes, other, duplicate, ...detached],
      edges: [
        { source: "r", target: other.id }, { source: other.id, target: duplicate.id }, ...result.edges,
        { source: "detached-a", target: "detached-b" }, { source: "detached-b", target: "detached-a" },
      ],
    }
    const projection = projectEasmResult(saved)
    const index = indexResult(projection)
    expect(projection.nodes.map((item) => item.id)).toEqual(["r", "c", "d", "o", "cert", other.id])
    expect(projection.edges).toEqual([saved.edges[0], ...result.edges])
    expect(index.children.get("d")).toEqual([certificate])
    expect(index.children.has(other.id)).toBe(false)
    expect(saved.nodes).toContain(duplicate)
    expect(saved.edges).toContainEqual({ source: "detached-b", target: "detached-a" })
  })

  it("derives feature members and groups asset organizations apart from certificate subjects", () => {
    const index = indexResult(result)
    expect(index.rootId).toBe("r")
    expect(index.members.get("cert")).toEqual(["d"])
    expect(index.members.has("mx")).toBe(false)
    expect(index.children.get("r")?.map((child) => child.id)).toEqual(["c", "o"])
    expect(index.children.get("d")?.map((child) => child.id)).toEqual(["cert"])
    expect(index.children.has("cert")).toBe(false)
    expect(index.degree.get("c")).toBe(2)
    expect(index.legend).toEqual(["root", "company", "domain", "cert", "mx"])
    expect(displayKind(result.nodes[3])).toBe("company")
    expect(displayKind(node("subject", "feature", { featureKind: "org" }))).toBe("org")
    expect(kindLabel("company", zh)).toBe("关联组织")
    expect(kindLabel("org", zh)).toBe("证书组织")
    expect(kindLabel("root", zh)).toBe("目标企业")
    expect(kindLabel("cert", zh)).toBe("域名证书")
    expect(displayKind(result.nodes[4])).toBe("cert")
  })

  it("hides a kind without stranding nodes that lose their only link", () => {
    expect([...visibleIds(result.nodes, result.edges)].sort()).toEqual(["c", "cert", "d", "o", "r"])
    // Hiding company leaves the root and the domain-certificate link.
    expect([...visibleIds(result.nodes, result.edges, new Set(["company"]))].sort()).toEqual(["cert", "d", "r"])
  })

  it("lights only the first level while the root is hovered", () => {
    const tree = primaryTree(result.edges)
    // Everything lit under the root says nothing more than the graph already
    // shows, so the root stops at its direct children.
    expect([...hoverIds(tree, "r", "r")].sort()).toEqual(["c", "o", "r"])
    // Another node keeps its whole branch, root to leaves.
    expect([...hoverIds(tree, "c", "r")].sort()).toEqual(["c", "cert", "d", "r"])
    expect(hoverIds(tree, null, "r").size).toBe(0)
  })

  it("highlights the path back to the root and the direct children", () => {
    expect([...highlightIds(result.edges, "c")].sort()).toEqual(["c", "d", "r"])
    expect(highlightIds(result.edges, null).size).toBe(0)
  })

  it("lights a hovered node's path to the root and its whole subtree", () => {
    const tree = primaryTree(result.edges)
    // c sits under r and carries d → cert; the sibling o stays dark.
    expect([...branchIds(tree, "c")].sort()).toEqual(["c", "cert", "d", "r"])
    expect([...branchIds(tree, "cert")].sort()).toEqual(["c", "cert", "d", "r"])
    expect([...branchIds(tree, "r")].sort()).toEqual(["c", "cert", "d", "o", "r"])
    expect(branchIds(tree, null).size).toBe(0)
    // A cycle in the first-reach tree cannot loop either walk.
    const loop = primaryTree([{ source: "a", target: "b" }, { source: "b", target: "a" }])
    expect([...branchIds(loop, "a")].sort()).toEqual(["a", "b"])
  })

  it("keeps isolated observations out of the layout until a link arrives", () => {
    const invalidEdges = [{ source: "mx", target: "mx" }, { source: "mx", target: "missing" }]
    const ordered = layoutOrder(result.nodes, [...result.edges, ...invalidEdges], "r")
    expect(ordered.nodes.map((n) => n.id)).toEqual(["r", "c", "d", "cert", "o"])
    expect(ordered.edges).toHaveLength(result.edges.length)
    expect(ordered.edges).toEqual(expect.arrayContaining(result.edges))
    expect(layoutOrder(result.nodes, [], "r").nodes.map((n) => n.id)).toEqual(["r"])

    const link = { source: "d", target: "mx", confirmed: false }
    const updated = layoutOrder(result.nodes, [...result.edges, link], "r")
    expect(updated.nodes.map((n) => n.id)).toEqual(["r", "c", "d", "cert", "mx", "o"])
    expect(updated.edges).toContainEqual(link)
  })

  it("sizes, labels and wraps nodes like the reference graph", () => {
    expect(nodeRadius()).toBe(8)
    expect(nodeRadius(-5)).toBe(8)
    expect(nodeRadius(1e9)).toBe(20)
    expect(graphLabel(result.nodes[4], zh)).toBe("证书 · 556677")
    expect(graphLabel(node("i", "feature", { featureKind: "icp", label: "京ICP备12345678号" }), zh)).toBe("ICP · …345678号")
    expect(graphLabel(result.nodes[1], zh)).toBe("c")
    expect(wrapLabel("abcdef", (s) => s.length, 4)).toEqual(["abcd", "ef"])
  })

  it("searches visible nodes by label and certificate serial", () => {
    const all = new Set(result.nodes.map((n) => n.id))
    expect(searchNodes(result.nodes, "556677", all).map((n) => n.id)).toEqual(["cert"])
    expect(searchNodes(result.nodes, "  ", all)).toEqual([])
    expect(searchNodes(result.nodes, "cert", new Set())).toEqual([])
  })

  it("lists only the summary figures that were supplied, keeping a real zero", () => {
    expect(summaryStats({ clues: 0, fofa_ips: 4 }, zh)).toEqual([[0, "个线索"], [4, "个资产 IP"]])
    expect(summaryStats(undefined, zh)).toEqual([])
  })

  it("sorts tagged components first and counts 热搜 days", () => {
    const rows = sortComponents([
      { name: "b", count: 50 },
      { name: "a", count: 1, tags: [{ type: "cve" }, { type: "hot", evidence: [{ title: "t", date: "2026-11-01" }, { title: "t", date: "2026-11-01" }] }] },
      { name: "c", count: 9, tags: [{ type: "kev" }] },
      { name: "d", count: 50 },
    ])
    expect(rows.map((r) => r.name)).toEqual(["a", "c", "b", "d"])
    expect(rows[0].tags.map((t) => t.type)).toEqual(["hot", "cve"])
    expect(hotDays(rows[0])).toBe(1)
    expect(hotDays({ ...rows[0], hot_days: 4 })).toBe(4)
    expect(hotDays(rows[1])).toBeNull()
  })

  it("formats certificate validity and allows only https links", () => {
    expect(validity(zh, "2026-01-01T00:00:00Z", "2027-01-01")).toBe("2026-01-01 至 2027-01-01")
    expect(validity(zh, "2026-01-01")).toBe("")
    expect(isSafeLink("https://example.test/a")).toBe(true)
    expect(isSafeLink("http://example.test/a")).toBe(false)
    expect(isSafeLink("javascript:alert(1)")).toBe(false)
    expect(isSafeLink("not a url")).toBe(false)
  })
})

// Every label exists in both languages, so switching the app locale never
// leaves a blank badge or an untranslated card heading.
describe("EASM copy", () => {
  it("has the same keys in English and Chinese and follows the locale", () => {
    const en = easmText("en")
    expect(Object.keys(en).sort()).toEqual(Object.keys(zh).sort())
    for (const key of ["kinds", "featureGroups", "tags", "basisSources", "stats"] as const) {
      expect(Object.keys(en[key]).sort()).toEqual(Object.keys(zh[key]).sort())
    }
    expect(kindLabel("cert", en)).toBe(en.kinds.cert)
    expect(easmText("zh-CN")).toBe(zh)
    expect(basisText({ source: "filings", via: "R-1", date: "2026-01-02T00:00:00Z" }, en)).toContain("R-1")
    expect(basisText({ source: "unknown_source" }, en)).toContain("unknown_source")
  })
})

// Folding is a view concern: the saved clues never change, so the tree the
// user folds must come from the same edges the canvas draws.
describe("EASM collapse tree", () => {
  const branch: EasmResult = {
    schema_version: 1, title: "EASM", collection: { status: "done", steps: [] },
    nodes: [
      node("r", "root"), node("c", "company"), node("d", "domain"),
      node("cert", "feature", { featureKind: "cert", label: "*.example.test" }),
      node("n1", "domain"), node("n2", "domain"), node("n3", "domain"),
    ],
    edges: [
      { source: "r", target: "c" }, { source: "c", target: "d" }, { source: "d", target: "cert" },
      { source: "cert", target: "n1" }, { source: "cert", target: "n2" }, { source: "cert", target: "n3" },
    ],
    heat: [], components: [],
  }

  it("folds every clue under a certificate and quotes how many it hides", () => {
    const index = indexResult(branch)
    expect(index.tree.parent.get("cert")).toBe("d")
    expect(collapsedHidden(index.tree, new Set(["cert"]))).toEqual(new Set(["n1", "n2", "n3"]))
    expect(index.descendants.get("cert")).toBe(3)
    expect(index.descendants.get("d")).toBe(4)
    expect(index.descendants.has("n1")).toBe(false)
    expect(descendantCounts(primaryTree(branch.edges))).toEqual(index.descendants)
  })

  it("keeps a nested branch folded while its parent opens", () => {
    const index = indexResult(branch)
    const outerOnly = collapsedHidden(index.tree, new Set(["d"]))
    expect(outerOnly.has("cert")).toBe(true)
    expect(outerOnly.has("n1")).toBe(true)
    // Opening the certificate alone leaves the domain's fold in place.
    const innerOnly = collapsedHidden(index.tree, new Set(["cert"]))
    expect(innerOnly.has("d")).toBe(false)
  })

  it("hides a folded branch under its folded ancestor", () => {
    // Fold-by-kind keeps every group folded while the root is open; folding
    // the root must take those groups with it instead of leaving them drawn.
    const index = indexResult(branch)
    const hidden = collapsedHidden(index.tree, new Set(["r", "cert"]))
    expect(hidden).toEqual(new Set(["c", "d", "cert", "n1", "n2", "n3"]))
    expect(collapsedHidden(index.tree, new Set(["r"]))).toEqual(new Set(["c", "d", "cert", "n1", "n2", "n3"]))
  })

  it("keeps the first clue that introduced a node as its only parent", () => {
    const tree = primaryTree([{ source: "a", target: "x" }, { source: "b", target: "x" }])
    expect(tree.parent.get("x")).toBe("a")
    expect(tree.children.get("b")).toBeUndefined()
  })

  it("never hides a collapsed node behind its own descendant", () => {
    const tree = primaryTree([{ source: "a", target: "b" }, { source: "b", target: "a" }])
    expect(collapsedHidden(tree, new Set(["a"]))).toEqual(new Set(["b"]))
    expect(descendantCounts(tree).get("a")).toBe(1)
  })

  it("counts a deep saved graph with work proportional to its first-source edges", () => {
    const size = 6_400
    const nodes = [node("r", "root"), ...Array.from({ length: size }, (_, index) => node(`c${index}`, "company"))]
    const edges = nodes.slice(1).map((target, index) => ({ source: nodes[index].id, target: target.id }))
    const saved = { ...branch, nodes, edges }
    expect(isEasmResult(saved)).toBe(true)

    const tree = primaryTree(edges)
    let reads = 0
    const countReads = <T>(map: Map<string, T>) => {
      const get = map.get.bind(map)
      map.get = (id) => { reads++; return get(id) }
    }
    countReads(tree.parent)
    countReads(tree.children)
    const counts = descendantCounts(tree)
    expect(reads).toBeLessThanOrEqual(2 * edges.length)
    expect(counts.get("r")).toBe(size)
    expect(counts.get("c1000")).toBe(size - 1001)
    expect(counts.get(`c${size - 2}`)).toBe(1)
    expect(counts.has(`c${size - 1}`)).toBe(false)
    expect(indexResult(saved).descendants).toEqual(counts)
  })

  it("counts the branches of a detached cycle once from each member", () => {
    const tree = primaryTree([
      { source: "root", target: "leaf" }, { source: "a", target: "b" }, { source: "b", target: "a" },
      { source: "a", target: "c" }, { source: "c", target: "d" }, { source: "b", target: "e" },
      { source: "x", target: "y" }, { source: "y", target: "x" },
    ])
    expect(descendantCounts(tree)).toEqual(new Map([["root", 1], ["a", 4], ["b", 4], ["c", 1], ["x", 1], ["y", 1]]))
  })
})

describe("fold same-type nodes", () => {
  const label = (kind: Parameters<typeof kindLabel>[0]) => kindLabel(kind, zh)

  it("hangs every node of one kind under a single group tied to the root", () => {
    const folded = foldByKind(result, label)
    const tree = primaryTree(folded.edges)
    // company, domain, cert and mx each get one group; the root keeps no other child.
    expect(tree.children.get("r")).toEqual([groupId("company"), groupId("domain"), groupId("cert"), groupId("mx")])
    expect(tree.children.get(groupId("company"))).toEqual(["c", "o"])
    // The domain sat under a company; folded, its group is its only parent.
    expect(tree.parent.get("d")).toBe(groupId("domain"))
    expect(folded.edges.filter((edge) => edge.target === "d")).toHaveLength(1)
    // A lone node of its kind is still a group of one.
    expect(tree.children.get(groupId("mx"))).toEqual(["mx"])
    // Every original node survives once.
    for (const original of result.nodes) expect(folded.nodes.filter((n) => n.id === original.id)).toHaveLength(1)
  })

  it("draws a group with its kind's icon and name, not a member's label", () => {
    const folded = foldByKind(result, label)
    const group = folded.nodes.find((n) => n.id === groupId("cert"))!
    expect(displayKind(group)).toBe("cert")
    expect(graphLabel(group, zh)).toBe(kindLabel("cert", zh))
  })

  it("counts a group's members behind its badge", () => {
    const index = indexResult(foldByKind(result, label))
    expect(index.descendants.get(groupId("company"))).toBe(2)
    expect(index.descendants.get(groupId("mx"))).toBe(1)
    // All groups folded leaves only the root and the groups drawn.
    const groups = new Set([...index.tree.children.get("r")!])
    const hidden = collapsedHidden(index.tree, groups)
    expect(hidden).toEqual(new Set(result.nodes.filter((n) => n.kind !== "root").map((n) => n.id)))
  })

  it("leaves a result without a subject root unchanged", () => {
    const rootless = { ...result, nodes: result.nodes.filter((n) => n.kind !== "root") }
    expect(foldByKind(rootless, label)).toBe(rootless)
  })
})

// Each type is shown, merged or hidden on its own. Taking one type away must
// not take away the clues that were found through it: they move up to the
// nearest node still drawn.
describe("per-type show, merge and hide", () => {
  const label = (kind: Parameters<typeof kindLabel>[0]) => kindLabel(kind, zh)
  const only = (kind: Parameters<typeof kindLabel>[0], mode: "group" | "hide"): KindModes => withKindMode(SHOW_ALL_KINDS, kind, mode)
  const ids = (r: EasmResult) => r.nodes.map((n) => n.id)

  it("returns the original graph while every type is shown", () => {
    expect(applyKindModes(result, SHOW_ALL_KINDS, label)).toBe(result)
    expect(applyKindModes(result, withKindMode(only("domain", "hide"), "domain", "show"), label)).toBe(result)
  })

  it("hides one type and hangs its children from the nearest shown ancestor", () => {
    const view = applyKindModes(result, only("domain", "hide"), label)
    const tree = primaryTree(view.edges)
    expect(ids(view)).not.toContain("d")
    expect(view.edges.some((e) => e.source === "d" || e.target === "d")).toBe(false)
    // The certificate was found through the domain; it now hangs from the company.
    expect(tree.parent.get("cert")).toBe("c")
    expect(visibleIds(view.nodes, view.edges).has("cert")).toBe(true)
    // Untouched branches keep their own edges.
    expect(tree.parent.get("c")).toBe("r")
    expect(tree.parent.get("o")).toBe("r")
  })

  it("climbs past several taken-away levels to the target", () => {
    const modes = withKindMode(only("company", "hide"), "domain", "hide")
    const tree = primaryTree(applyKindModes(result, modes, label).edges)
    expect(tree.parent.get("cert")).toBe("r")
  })

  it("merges one type into a group and keeps the other types where they were", () => {
    const view = applyKindModes(result, only("domain", "group"), label)
    const tree = primaryTree(view.edges)
    expect(tree.children.get(groupId("domain"))).toEqual(["d"])
    expect(tree.parent.get(groupId("domain"))).toBe("r")
    expect(view.edges.filter((e) => e.target === "d")).toHaveLength(1)
    // The certificate stays drawn when the domain group is folded.
    expect(tree.parent.get("cert")).toBe("c")
    expect(collapsedHidden(tree, new Set([groupId("domain")]))).toEqual(new Set(["d"]))
    expect(ids(view)).not.toContain(groupId("company"))
  })

  it("keeps group IDs distinct from saved nodes, including hidden and detached clues", () => {
    const member = node("group:domain", "domain")
    const hidden = node("group:domain:1", "company")
    const detached = node("group:domain:2", "domain")
    const saved: EasmResult = {
      ...result,
      nodes: [result.nodes[0], member, hidden, detached],
      edges: [{ source: "r", target: member.id }, { source: "r", target: hidden.id }],
    }
    const savedIds = new Set(ids(saved))
    const projected = projectEasmResult(saved)
    const merged = applyKindModes(projected, only("domain", "group"), label, savedIds)
    const combined = applyKindModes(projected, withKindMode(only("domain", "group"), "company", "hide"), label, savedIds)

    const group = merged.nodes.find((item) => !savedIds.has(item.id))!
    expect(new Set(ids(merged)).size).toBe(merged.nodes.length)
    expect(group).toBeDefined()
    expect(combined.nodes.find((item) => item.id === group.id)).toEqual(group)
    expect(merged.nodes.find((item) => item.id === member.id)).toBe(member)
    expect(merged.edges).toEqual([
      { source: "r", target: hidden.id },
      { source: "r", target: group.id, confirmed: true },
      { source: group.id, target: member.id, confirmed: true },
    ])
  })

  it("uses the usual certificate label for a saved node with a group-like ID", () => {
    const certificate = node("group:cert", "feature", { featureKind: "cert", detail: { serial: "serial-123456" } })
    expect(graphLabel(certificate, zh)).toBe(zh.certificateLabel("123456"))
  })

  it("merges every type, including one that arrives later, through the fallback", () => {
    const modes: KindModes = { fallback: "group", byKind: new Map() }
    expect(applyKindModes(result, modes, label)).toEqual(foldByKind(result, label))
    expect(kindMode(modes, "vuln")).toBe("group")
    // A single type can opt out of merge-all.
    const shownDomain = withKindMode(modes, "domain", "show")
    expect(shownDomain.byKind.get("domain")).toBe("show")
    const tree = primaryTree(applyKindModes(result, shownDomain, label).edges)
    expect(tree.parent.get("d")).toBe("r")
    expect(tree.parent.get("cert")).toBe(groupId("cert"))
  })

  it("never merges or hides the target", () => {
    expect(kindMode({ fallback: "hide", byKind: new Map([["root", "hide"]]) }, "root")).toBe("show")
    expect(ids(applyKindModes(result, { fallback: "hide", byKind: new Map() }, label))).toEqual(["r"])
  })

  it("merges all types without bringing back a hidden one", () => {
    const modes = mergeAllKinds(withKindMode(only("mx", "hide"), "domain", "show"))
    expect(kindMode(modes, "mx")).toBe("hide")
    expect(kindMode(modes, "domain")).toBe("group")
    expect(kindMode(modes, "vuln")).toBe("group")
  })

  it("drops an entry that matches the fallback", () => {
    expect(withKindMode(only("mx", "hide"), "mx", "show").byKind.size).toBe(0)
  })

  // Hiding only decides whether a type is drawn; showing it again must not
  // throw away a merge the user chose.
  it("brings a merged type back merged after hiding it", () => {
    const hidden = toggleKindHidden(only("domain", "group"), "domain")
    expect(kindMode(hidden, "domain")).toBe("hide")
    expect(kindMode(toggleKindHidden(hidden, "domain"), "domain")).toBe("group")
    // A type that was shown when hidden comes back shown.
    const plain = toggleKindHidden(SHOW_ALL_KINDS, "mx")
    expect(kindMode(toggleKindHidden(plain, "mx"), "mx")).toBe("show")
  })

  it("forgets the kept merge once a hidden type gets a fresh choice", () => {
    const hidden = toggleKindHidden(only("domain", "group"), "domain")
    const shown = withKindMode(hidden, "domain", "show")
    expect(kindMode(toggleKindHidden(toggleKindHidden(shown, "domain"), "domain"), "domain")).toBe("show")
  })

  it("merges and unmerges a shown type, and leaves a hidden one alone", () => {
    const merged = toggleKindMerged(SHOW_ALL_KINDS, "domain")
    expect(kindMode(merged, "domain")).toBe("group")
    expect(kindMode(toggleKindMerged(merged, "domain"), "domain")).toBe("show")
    const hidden = only("mx", "hide")
    expect(toggleKindMerged(hidden, "mx")).toBe(hidden)
  })

  it("undoes merge all and keeps hidden types hidden either way", () => {
    const kinds = ["company", "domain", "mx"] as const
    const merged = mergeAllKinds(only("mx", "hide"))
    expect(allKindsMerged(merged, kinds)).toBe(true)
    // A type hidden before merge all comes back merged like the rest.
    expect(kindMode(toggleKindHidden(merged, "mx"), "mx")).toBe("group")
    const undone = unmergeAllKinds(merged)
    expect(kinds.map((kind) => kindMode(undone, kind))).toEqual(["show", "show", "hide"])
    expect(allKindsMerged(undone, kinds)).toBe(false)
    expect(kindMode(toggleKindHidden(undone, "mx"), "mx")).toBe("show")
  })

  it("does not read as all merged when every type is hidden or only some are merged", () => {
    expect(allKindsMerged({ fallback: "hide", byKind: new Map() }, ["domain"])).toBe(false)
    expect(allKindsMerged(only("domain", "group"), ["domain", "mx"])).toBe(false)
  })

  it("lists and counts the types without the target", () => {
    expect(resultKinds(result.nodes)).toEqual(["company", "domain", "cert", "mx"])
    expect(kindCounts(result.nodes)).toEqual(new Map([["company", 2], ["domain", 1], ["cert", 1], ["mx", 1]]))
  })
})
