import { describe, expect, it, vi } from "vitest"
import { graphPicture } from "@/lib/graph/picture"
import type { GraphSubject } from "@/lib/graph/types"
import {
  badgeAt, badgeBox, drawLabels, drawLink, drawNode, drawPointerArea, NODE_RADIUS, parallelLinkBends, ringDash, truncateLabel, wrapLabel,
  type CanvasLink, type CanvasNode, type DrawState, type Palette,
} from "./graph-canvas"

const palette: Palette = { text: "t", muted: "m", background: "b", edge: "e", highlight: "h", slot: () => "k" }
const state = (patch: Partial<DrawState> = {}): DrawState => ({ highlighted: new Set(), selected: null, hovered: null, phase: 0, ...patch })
const node = (patch: Partial<CanvasNode> = {}): CanvasNode => ({ id: "a", label: "a", slot: 0, ring: "settled", radius: 9, x: 0, y: 0, ...patch })

function recorder() {
  const calls = { dash: [] as number[][], offsets: [] as number[], alpha: [] as number[] }
  let dash: number[] = []
  const ctx = {
    save: vi.fn(), restore: vi.fn(), beginPath: vi.fn(), arc: vi.fn(), fill: vi.fn(), moveTo: vi.fn(), lineTo: vi.fn(), quadraticCurveTo: vi.fn(), closePath: vi.fn(),
    setLineDash(pattern: number[]) { dash = pattern },
    stroke() { calls.dash.push(dash) },
    set lineDashOffset(value: number) { calls.offsets.push(value) },
    set globalAlpha(value: number) { calls.alpha.push(value) },
  } as unknown as CanvasRenderingContext2D
  return { ctx, calls }
}

/** A canvas that keeps what the draw calls painted, so a test can read the
 *  badge text, the icon or the alpha the user would end up seeing. */
function painter() {
  const calls = { arcs: [] as number[][], images: [] as number[][], texts: [] as string[] }
  const ctx = {
    globalAlpha: 1, fillStyle: "", strokeStyle: "", lineWidth: 0, font: "", textAlign: "", textBaseline: "",
    save() {}, restore() {}, beginPath() {}, fill() {}, stroke() {}, moveTo() {}, lineTo() {}, closePath() {},
    setLineDash() {},
    arc(...args: number[]) { calls.arcs.push(args) },
    fillText(text: string) { calls.texts.push(text) },
    drawImage(_image: unknown, x: number, y: number, width: number, height: number) { calls.images.push([x, y, width, height]) },
    measureText(text: string) { return { width: text.length * 8 } },
  }
  return { ctx: ctx as unknown as CanvasRenderingContext2D & { globalAlpha: number }, calls }
}

const image = (width = 22, height = 22) => ({ complete: true, naturalWidth: width, naturalHeight: height }) as HTMLImageElement

describe("the ring around a subject", () => {
  // Dashed means "not analysed yet", so only a settled ring may be solid.
  it("is solid when settled or retracted and dashed otherwise", () => {
    expect(ringDash("settled")).toEqual([])
    expect(ringDash("retracted")).toEqual([])
    for (const ring of ["unanalyzed", "pending", "doing"] as const) expect(ringDash(ring).length).toBeGreaterThan(0)
  })

  it("flows only while the subject is being analysed", () => {
    for (const ring of ["unanalyzed", "pending", "settled"] as const) {
      const { ctx, calls } = recorder()
      drawNode(node({ ring }), ctx, 1, state({ phase: 4 }), palette)
      expect(calls.offsets, ring).toEqual([0])
    }
    const { ctx, calls } = recorder()
    drawNode(node({ ring: "doing" }), ctx, 1, state({ phase: 4 }), palette)
    expect(calls.offsets).toEqual([-4])
  })

  it("greys a retracted subject and dims what a focused to-do did not touch", () => {
    const retracted = recorder()
    drawNode(node({ ring: "retracted" }), retracted.ctx, 1, state(), palette)
    expect(retracted.calls.alpha).toEqual([0.45])
    const dimmed = recorder()
    drawNode(node(), dimmed.ctx, 1, state({ highlighted: new Set(["other"]) }), palette)
    expect(dimmed.calls.alpha).toEqual([0.3])
    const marked = recorder()
    drawNode(node(), marked.ctx, 1, state({ highlighted: new Set(["a"]) }), palette)
    expect(marked.calls.alpha).toEqual([])
  })

  it("marks the scope as the root with two glow rings around its diamond", () => {
    const { ctx, calls } = recorder()
    const scope = node({ scope: true })
    drawNode(scope, ctx, 1, state(), palette)
    expect(ctx.moveTo).toHaveBeenCalledTimes(1)
    expect(ctx.lineTo).toHaveBeenCalledTimes(3)
    // Two quiet rings say the picture reads from this node; the diamond is not
    // a subject ring, so it never carries an analysis dash offset.
    expect(ctx.arc).toHaveBeenCalledTimes(2)
    expect(calls.offsets).toEqual([])
    expect(calls.alpha).toEqual([0.25, 0.45, 1])
    drawPointerArea(scope, "red", ctx)
    expect(ctx.fill).toHaveBeenCalledTimes(1)
  })

  it("draws a merged kind's node like any subject: its label carries the count", () => {
    const plain = painter()
    drawNode(node(), plain.ctx, 1, state(), palette)
    const group = painter()
    drawNode(node({ group: 3 }), group.ctx, 1, state(), palette)
    expect(group.calls.arcs).toEqual(plain.calls.arcs)
  })

  it("keeps the hovered branch's ties outside it lit instead of fading them", () => {
    const link = (from: string, to: string) => ({
      source: node({ id: from, x: 0 }), target: node({ id: to, x: 100 }), retracted: false,
    }) as CanvasLink
    const hovered = state({ hovered: "a", branch: new Set(["a", "b"]), relationEnds: new Set(["z"]) })
    const { ctx, calls } = recorder()
    drawLink(link("a", "z"), ctx, 1, hovered, palette)
    expect(calls.alpha).toEqual([])
    const other = recorder()
    drawLink(link("b", "z"), other.ctx, 1, hovered, palette)
    expect(other.calls.alpha).toEqual([0.3])
  })
})

describe("the icon inside a subject", () => {
  it("paints the kind's artwork on the disc once it has decoded", () => {
    const ready = painter()
    drawNode(node({ slot: 3 }), ready.ctx, 1, state({ icons: new Map([[3, image()]]) }), palette)
    expect(ready.calls.images).toHaveLength(1)
    expect(ready.calls.images[0][2]).toBeLessThanOrEqual(NODE_RADIUS * 2)

    const loading = painter()
    drawNode(node({ slot: 3 }), loading.ctx, 1, state({ icons: new Map([[3, { complete: false, naturalWidth: 0 } as HTMLImageElement]]) }), palette)
    expect(loading.calls.images).toEqual([])
    const unknownKind = painter()
    drawNode(node({ slot: 99 }), unknownKind.ctx, 1, state({ icons: new Map([[3, image()]]) }), palette)
    expect(unknownKind.calls.images).toEqual([])
  })

  it("leaves the scope diamond without one", () => {
    const { ctx, calls } = painter()
    drawNode(node({ scope: true, slot: 3 }), ctx, 1, state({ icons: new Map([[3, image()]]) }), palette)
    expect(calls.images).toEqual([])
  })
})

describe("the fold badge", () => {
  const folded = state({ descendants: new Map([["a", 3]]), folded: new Set(["a"]) })

  it("quotes the hidden branch by count and sits clear of the disc", () => {
    const { ctx, calls } = painter()
    drawNode(node(), ctx, 1, folded, palette)
    expect(calls.texts).toEqual(["+3"])
    const box = badgeBox(node(), 1)
    // The disc is force-graph's hit area, so the badge starts outside it.
    expect(Math.hypot(box.x, box.y)).toBeGreaterThan(NODE_RADIUS * 1.35 + 2 + box.radius - 0.01)
  })

  it("shows the fold glyph on an open branch so a phone can reach it", () => {
    const { ctx, calls } = painter()
    drawNode(node(), ctx, 1, state({ descendants: new Map([["a", 3]]) }), palette)
    expect(calls.texts).toEqual(["−"])
  })

  it("answers only a press on the badge of a painted branch", () => {
    const open = state({ descendants: new Map([["a", 3]]) })
    const box = badgeBox(node(), 1)
    expect(badgeAt([node()], box.x, box.y, 1, open)).toBe("a")
    expect(badgeAt([node()], 0, 0, 1, open)).toBeNull()
    expect(badgeAt([node({ hidden: true })], box.x, box.y, 1, open)).toBeNull()
    // A leaf has no branch to fold, so it carries no badge to press.
    expect(badgeAt([node()], box.x, box.y, 1, state())).toBeNull()
  })
})

describe("what a switched-off subject leaves behind", () => {
  it("paints no disc, no hit area and no link to it", () => {
    const painted = painter()
    drawNode(node({ hidden: true }), painted.ctx, 1, state(), palette)
    expect(painted.calls.arcs).toEqual([])
    expect(painted.ctx.fillStyle).toBe("")
    drawPointerArea(node({ hidden: true }), "rgb(1, 2, 3)", painted.ctx)
    expect(painted.ctx.fillStyle).toBe("")
    const { ctx, calls } = recorder()
    drawLink({ source: node({ id: "a", hidden: true }), target: node({ id: "b", x: 100 }), retracted: false }, ctx, 1, state(), palette)
    expect(calls.dash).toEqual([])
  })
})

describe("hovering a subject", () => {
  const branch = state({ highlighted: new Set(["a"]), branch: new Set(["b"]) })

  it("lights the hovered branch instead of the focused to-do", () => {
    const dimmed = painter()
    drawNode(node({ id: "a" }), dimmed.ctx, 1, branch, palette)
    expect(dimmed.ctx.globalAlpha).toBe(0.3)
    const lit = painter()
    drawNode(node({ id: "b" }), lit.ctx, 1, branch, palette)
    expect(lit.ctx.globalAlpha).toBe(1)
  })

  it("dims a link that leaves the branch and keeps one inside it", () => {
    const link = (from: string, to: string): CanvasLink => ({
      source: node({ id: from, x: 0 }), target: node({ id: to, x: 100 }), retracted: false,
    })
    const outside = recorder()
    drawLink(link("a", "c"), outside.ctx, 1, branch, palette)
    expect(outside.calls.alpha).toEqual([0.3])
    const inside = recorder()
    drawLink(link("b", "c2"), inside.ctx, 1, state({ branch: new Set(["b", "c2"]) }), palette)
    expect(inside.calls.alpha).toEqual([])
  })
})

describe("links", () => {
  it("keeps the subjects connected through scope after their old relationship is superseded", () => {
    const subjects: GraphSubject[] = ["a", "b"].map(id => ({
      id, kind: "other", name: id, attrs: {}, status: "lead", version: 1, updated_at: "",
    }))
    const picture = graphPicture({
      subjects,
      links: [{ id: "old", from: "a", to: "b", rel: "contains", status: "superseded" }],
    })
    expect(picture.subjects).toEqual(subjects)
    expect(picture.links).toEqual([])
    expect(picture.scope?.representatives).toEqual(["a", "b"])
  })

  it("draws recorded relationships as solid arrows and membership as dashed lines", () => {
    const { ctx, calls } = recorder()
    const link: CanvasLink = { source: node({ id: "a", x: 0 }), target: node({ id: "b", x: 100 }), retracted: false }
    drawLink(link, ctx, 1, state(), palette)
    drawLink({ ...link, retracted: true }, ctx, 1, state(), palette)
    drawLink({ ...link, scope: true }, ctx, 1, state(), palette)
    expect(calls.dash).toEqual([[], [], [4, 3]])
    expect(calls.alpha).toEqual([0.4])
    expect(ctx.fill).toHaveBeenCalledTimes(2)
  })

  it("separates reciprocal arrows and keeps each arrowhead at its target", () => {
    const edges = [{ id: "first", from: "a", to: "b" }, { id: "reverse", from: "b", to: "a" }]
    const bends = parallelLinkBends(edges)
    const a = node({ id: "a", x: 100, y: 100 }), b = node({ id: "b", x: 240, y: 100 })
    const { ctx } = recorder()
    drawLink({ source: a, target: b, retracted: false, bend: bends.get("first") }, ctx, 1, state(), palette)
    drawLink({ source: b, target: a, retracted: false, bend: bends.get("reverse") }, ctx, 1, state(), palette)
    const [forward, reverse] = vi.mocked(ctx.quadraticCurveTo).mock.calls
    expect(forward[1]).toBeLessThan(100)
    expect(reverse[1]).toBeGreaterThan(100)
    const moves = vi.mocked(ctx.moveTo).mock.calls
    expect(moves[1][0]).toBeGreaterThan(200)
    expect(moves[3][0]).toBeLessThan(140)
  })
})

describe("labels", () => {
  const viewport = { left: 0, top: 0, right: 600, bottom: 280 }
  const named = (label: string, x: number, y: number, radius = 9) => node({ id: label, label, x, y, radius })
  const paint = (nodes: CanvasNode[], focus = state(), bounds = viewport, zoom = 1, links: CanvasLink[] = []) => {
    const fillText = vi.fn<(label: string, x: number, y: number) => void>()
    const ctx = {
      save: vi.fn(), restore: vi.fn(), strokeText: vi.fn(), fillText,
      measureText: (text: string) => ({ width: text.length * 8 }),
    } as unknown as CanvasRenderingContext2D
    drawLabels(ctx, zoom, nodes, bounds, focus, palette, links)
    return fillText.mock.calls
  }
  const names = (calls: ReturnType<typeof paint>) => calls.map(([label]) => label)

  it("keeps more than 14 names when they fit and recomputes after the canvas narrows", () => {
    const spread = Array.from({ length: 20 }, (_, i) => named(`n${i}`, 24 + i % 10 * 57, 30 + Math.floor(i / 10) * 70))
    expect(names(paint(spread))).toEqual(spread.map((n) => n.label))
    expect(names(paint(spread, state(), { ...viewport, right: 90 }))).toEqual(["n0", "n1", "n10", "n11"])
  })

  it("leaves node rings clear and gives the available space to the focused label", () => {
    const crowded = [named("ordinary", 120, 100), named("highlighted", 170, 100), named("selected", 160, 100), named("hovered", 190, 100)]
    expect(names(paint(crowded.slice(0, 2)))).toEqual(["ordinary"])
    expect(names(paint(crowded, state({ hovered: "hovered", selected: "selected", highlighted: new Set(["highlighted"]) })))[0]).toBe("hovered")
    expect(names(paint(crowded, state({ selected: "selected", highlighted: new Set(["highlighted"]) })))[0]).toBe("selected")
    expect(names(paint(crowded, state({ highlighted: new Set(["highlighted"]) })))[0]).toBe("highlighted")
    expect(paint([named("blocked", 120, 100), named("ring", 120, 125)]).find(([label]) => label === "blocked")).toBeUndefined()
  })

  it("hides labels on tiny nodes when zoomed out and keeps them available on focus", () => {
    const small = named("report.md", 200, 100)
    expect(names(paint([small], state(), viewport, 0.2))).toEqual([])
    expect(names(paint([small], state({ selected: small.id }), viewport, 0.2))).toEqual([small.label])
    expect(names(paint([small], state(), viewport, 0.6))).toEqual([small.label])
    expect(names(paint([{ ...small, label: "Current task", scope: true }], state(), viewport, 0.2))).toEqual(["Current task"])
  })

  it("does not name a subject the canvas stopped painting", () => {
    expect(names(paint([{ ...named("folded", 120, 100), hidden: true }]))).toEqual([])
  })

  it("keeps labels on the canvas and skips unplaced nodes", () => {
    const edge = named("report.md", 1, 273)
    const calls = paint([edge, node({ x: undefined }), node({ y: Number.NaN })], state({ hovered: edge.id }))
    expect(calls).toEqual([[edge.label, expect.any(Number), expect.any(Number)]])
    expect(calls[0][1]).toBeGreaterThan(36)
    expect(calls[0][2]).toBeLessThan(edge.y! - edge.radius)
    expect(paint([edge], state({ hovered: edge.id }), { ...viewport, right: 30 })).toEqual([])
  })

  it("wraps a long name onto a second line before cutting it", () => {
    const ctx = { measureText: (text: string) => ({ width: Array.from(text).length * 8 }) } as unknown as CanvasRenderingContext2D
    expect(wrapLabel(ctx, "short")).toEqual(["short"])
    const wrapped = wrapLabel(ctx, "a".repeat(40))
    expect(wrapped).toHaveLength(2)
    expect(wrapped[1].endsWith("…")).toBe(true)
  })

  it("shows relation labels without covering nearby rings, node names or scope links", () => {
    const a = named("left", 80, 100), b = named("right", 240, 100)
    const links: CanvasLink[] = [
      { source: a, target: b, label: "maintains", retracted: false, bend: -46 },
      { source: b, target: a, label: "reports to", retracted: false, bend: -46 },
      { source: a, target: b, label: "recorded_with", retracted: false, scope: true },
    ]
    expect(names(paint([a, b], state(), viewport, 1, links))).toEqual(["left", "right", "maintains", "reports to"])
    expect(names(paint([a, b], state(), viewport, 0.2, links))).toEqual([])
    const middle = named("middle", 160, 100, 28)
    expect(names(paint([a, b, middle], state(), viewport, 1, [{ ...links[0], bend: 0 }]))).toEqual(["left", "right", "middle"])
  })

  it("places a predicate beside a short diagonal arrow when node names take up its center", () => {
    const source = named("plan.md", 216, 120), target = named("findings.csv", 150, 154)
    const calls = paint([source, target], state(), viewport, 1, [{ source, target, label: "produced", retracted: false }])
    expect(names(calls)).toEqual(["plan.md", "findings.csv", "produced"])
    expect(calls[2][2]).toBeLessThan(source.y!)
  })

  it("shortens a long name by characters, not bytes", () => {
    expect(truncateLabel("short")).toBe("short")
    const long = "企业".repeat(20)
    expect(Array.from(truncateLabel(long)).length).toBe(22)
    expect(truncateLabel(long).endsWith("…")).toBe(true)
  })
})

describe("the pointer hit area", () => {
  // force-graph identifies the node under the cursor by colour on a hidden
  // canvas; painting the real palette there made nodes impossible to click.
  it("is one disc in exactly the colour force-graph asks for, covering the ring", () => {
    const fills: string[] = []
    const arcs: number[][] = []
    const ctx = {
      beginPath: vi.fn(), fill: vi.fn(),
      set fillStyle(value: string) { fills.push(value) },
      arc: (...args: number[]) => { arcs.push(args) },
    } as unknown as CanvasRenderingContext2D
    drawPointerArea(node({ x: 3, y: 4, radius: 9 }), "rgb(1, 2, 3)", ctx)
    expect(fills).toEqual(["rgb(1, 2, 3)"])
    expect(arcs).toHaveLength(1)
    expect(arcs[0].slice(0, 2)).toEqual([3, 4])
    expect(arcs[0][2]).toBeGreaterThan(9 * 1.35)
  })
})
