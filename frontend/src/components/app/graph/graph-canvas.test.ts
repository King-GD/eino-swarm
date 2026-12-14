import { describe, expect, it, vi } from "vitest"
import { graphPicture } from "@/lib/graph/picture"
import type { GraphSubject } from "@/lib/graph/types"
import {
  BADGE_HIT_RADIUS, BADGE_RADIUS, badgeAt, badgeBox, badgeLabel, drawLabels, drawLink, drawNode, drawPointerArea, drawRelations,
  NODE_RADIUS, parallelLinkBends, ringDash, truncateLabel, wrapLabel,
  type CanvasLink, type CanvasNode, type DrawState, type Palette,
} from "./graph-canvas"

const palette: Palette = {
  text: "t", muted: "m", background: "b", edge: "e", highlight: "h", relation: "r",
  slot: () => "k", rootRing: (_slot, alpha) => `ring(${alpha})`,
}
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

  it("draws a merged kind's node like any subject: its label carries the count", () => {
    const plain = painter()
    drawNode(node(), plain.ctx, 1, state(), palette)
    const group = painter()
    drawNode(node({ group: 3 }), group.ctx, 1, state(), palette)
    expect(group.calls.arcs).toEqual(plain.calls.arcs)
  })

  it("draws the root node with EASM double concentric rings and soft glow", () => {
    const strokes: { color: string; blur: number }[] = []
    const canvas = {
      globalAlpha: 1, fillStyle: "", strokeStyle: "", shadowColor: "", shadowBlur: 0, lineWidth: 0, lineDashOffset: 0,
      save: vi.fn(), restore: vi.fn(), beginPath: vi.fn(), arc: vi.fn(), fill: vi.fn(), setLineDash: vi.fn(),
      stroke() { strokes.push({ color: canvas.strokeStyle, blur: canvas.shadowBlur }) },
    }
    const ctx = canvas as unknown as CanvasRenderingContext2D
    drawNode(node({ id: "root" }), ctx, 1, state({ rootId: "root" }), palette)
    expect(strokes).toEqual([
      { color: "ring(0.1)", blur: 10 },
      { color: "ring(0.4)", blur: 0 },
      { color: "k", blur: 0 },
    ])
  })

  it("keeps each hover overlay's color and dims only the retracted strokes and arrowheads", () => {
    const link = (id: string, retracted: boolean): CanvasLink => ({
      source: node({ id: "a", x: 0 }), target: node({ id, x: 100 }), retracted,
    })
    const strokes: { color: string; alpha: number }[] = []
    const fills: typeof strokes = []
    let savedAlpha = 1
    const canvas = {
      globalAlpha: 1, strokeStyle: "", fillStyle: "", lineWidth: 0,
      save() { savedAlpha = canvas.globalAlpha },
      restore() { canvas.globalAlpha = savedAlpha },
      beginPath: vi.fn(), moveTo: vi.fn(), lineTo: vi.fn(),
      quadraticCurveTo: vi.fn(), closePath: vi.fn(), setLineDash: vi.fn(),
      stroke() { strokes.push({ color: canvas.strokeStyle, alpha: canvas.globalAlpha }) },
      fill() { fills.push({ color: canvas.fillStyle, alpha: canvas.globalAlpha }) },
    }
    const ctx = canvas as unknown as CanvasRenderingContext2D
    drawRelations(ctx, 1, state(), palette)
    expect(strokes).toEqual([])
    drawRelations(ctx, 1, state({
      hovered: "a",
      pathLinks: [link("b", true), link("c", false)],
      relationLinks: [link("y", true), link("z", false)],
    }), palette)
    expect(strokes).toEqual([
      { color: "h", alpha: 0.4 }, { color: "h", alpha: 1 },
      { color: "r", alpha: 0.4 }, { color: "r", alpha: 1 },
    ])
    expect(fills).toEqual(strokes)
    expect(canvas.globalAlpha).toBe(1)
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

})

describe("the fold badge", () => {
  const folded = state({ descendants: new Map([["a", 3]]), folded: new Set(["a"]) })

  it("quotes the hidden branch by count on the lower-right diagonal clear of the ring", () => {
    const { ctx, calls } = painter()
    drawNode(node(), ctx, 1, folded, palette)
    expect(calls.texts).toEqual(["+3"])
    expect(badgeLabel(node(), state({ descendants: new Map([["a", 120]]), folded: new Set(["a"]) }))).toBe("99+")
    const box = badgeBox(node(), 1)
    expect(box.x).toBeGreaterThan(0)
    expect(box.y).toBeGreaterThan(0)
    // The painted badge clears the outer ring and its hit circle touches it.
    expect(Math.hypot(box.x, box.y) - BADGE_RADIUS).toBeGreaterThan(NODE_RADIUS * 1.35)
    expect(Math.hypot(box.x, box.y) - BADGE_HIT_RADIUS).toBeCloseTo(NODE_RADIUS * 1.35, 5)
  })

  it("stays silent on an open branch until hovered, matching EASM", () => {
    const idle = painter()
    drawNode(node(), idle.ctx, 1, state({ descendants: new Map([["a", 3]]) }), palette)
    expect(idle.calls.texts).toEqual([])
    const selected = painter()
    drawNode(node(), selected.ctx, 1, state({ descendants: new Map([["a", 3]]), selected: "a" }), palette)
    expect(selected.calls.texts).toEqual([])
    const hovered = painter()
    drawNode(node(), hovered.ctx, 1, state({ descendants: new Map([["a", 3]]), hovered: "a" }), palette)
    expect(hovered.calls.texts).toEqual(["−"])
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

  it("dims a link that leaves the branch to EASM's 0.15 alpha and keeps one inside it", () => {
    const link = (from: string, to: string): CanvasLink => ({
      source: node({ id: from, x: 0 }), target: node({ id: to, x: 100 }), retracted: false,
    })
    const outside = recorder()
    drawLink(link("a", "c"), outside.ctx, 1, branch, palette)
    expect(outside.calls.alpha).toEqual([0.15])
    const inside = recorder()
    drawLink(link("b", "c2"), inside.ctx, 1, state({ branch: new Set(["b", "c2"]) }), palette)
    expect(inside.calls.alpha).toEqual([])
  })
})

describe("links", () => {
  it("keeps the subjects after their old relationship is superseded", () => {
    const subjects: GraphSubject[] = ["a", "b"].map(id => ({
      id, kind: "other", name: id, attrs: {}, status: "lead", version: 1, updated_at: "",
    }))
    const picture = graphPicture({
      subjects,
      links: [{ id: "old", from: "a", to: "b", rel: "contains", status: "superseded" }],
    })
    expect(picture.subjects).toEqual(subjects)
    expect(picture.links).toEqual([])
  })

  it("draws recorded relationships as solid arrows, unverified links as dense dotted arrows, and membership as dashed lines", () => {
    const { ctx, calls } = recorder()
    const link: CanvasLink = { source: node({ id: "a", x: 0 }), target: node({ id: "b", x: 100 }), retracted: false }
    drawLink(link, ctx, 1, state(), palette)
    drawLink({ ...link, retracted: true }, ctx, 1, state(), palette)
    drawLink({ ...link, unverifiedLegacyReplay: true }, ctx, 1, state(), palette)
    drawLink({ ...link, scope: true }, ctx, 1, state(), palette)
    expect(calls.dash).toEqual([[], [], [1.5, 3], [3, 2.25]])
    expect(calls.alpha).toEqual([0.4, 0.65])
    expect(ctx.fill).toHaveBeenCalledTimes(3)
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
  const paint = (nodes: CanvasNode[], focus = state(), bounds = viewport, zoom = 1, expanded = false) => {
    const fillText = vi.fn<(label: string, x: number, y: number) => void>()
    const ctx = {
      save: vi.fn(), restore: vi.fn(), strokeText: vi.fn(), fillText, font: "",
      measureText(this: { font: string }, text: string) {
        const fontSize = Number.parseFloat(this.font.split(" ")[1])
        return { width: Array.from(text).length * fontSize * 2 / 3 }
      },
    } as unknown as CanvasRenderingContext2D
    drawLabels(ctx, zoom, nodes, bounds, focus, palette, expanded)
    return fillText.mock.calls
  }
  const names = (calls: ReturnType<typeof paint>) => calls.map(([label]) => label)

  it("keeps titles clear of rings and fold badges peeking into the viewport", () => {
    const title = named("title", 23, 100)
    const branch = named("branch", -15, 118)
    const folded = state({ descendants: new Map([["branch", 1]]), folded: new Set(["branch"]) })
    expect(paint([title, named("edge", -5, 132)])[0][2]).toBeLessThan(100)
    expect(paint([title, branch], folded)[0][2]).toBeLessThan(100)
    expect(paint([title, branch])[0][2]).toBeGreaterThan(100)
    expect(paint([title, { ...branch, hidden: true }], folded)[0][2]).toBeGreaterThan(100)
  })

  it.each([8, 30])("names up to %i visible nodes and keeps selected and hovered names above the limit", (limit) => {
    const nodes = Array.from({ length: limit + 1 }, (_, index) => named(`n${index}`, 50 + index * 45, 100))
    const render = (focus = state(), bounds = { ...viewport, right: 1500 }) => names(paint(nodes, focus, bounds, 1, limit === 30))
    expect(render()).toEqual([])
    expect(render(state({ selected: "n0", hovered: "n1" })).sort()).toEqual(["n0", "n1"])
    expect(render(state({ selected: "n0", hovered: "n0" }))).toEqual(["n0"])
    const visible = nodes.slice(0, limit).map(node => node.label)
    expect(render(state(), { ...viewport, right: nodes[limit].x! - 1 })).toEqual(visible)
    nodes[limit].hidden = true
    expect(render()).toEqual(visible)
  })

  it.each([8, 30])("names a hovered edge ring without counting it toward the %i-node limit", limit => {
    const inside = Array.from({ length: limit }, (_, index) => named(`n${index}`, 100 + index * 45, 100))
    const bounds = { ...viewport, right: 1500 }
    const edge = named("edge", -1, 100)
    const render = (nodes: CanvasNode[]) => names(paint(nodes, state({ hovered: edge.id }), bounds, 1, limit === 30))
    expect(render([edge, ...inside])).toEqual(["edge", ...inside.map(node => node.label)])
    expect(render([edge, ...inside, named("extra", 100, 200)])).toEqual(["edge"])
    expect(render([named("edge", -100, 100)])).toEqual([])
  })

  it("names a full-screen branch when only its fold badge is visible and hovered", () => {
    const branch = named("branch", -15, 100)
    const focus = state({ hovered: branch.id, descendants: new Map([[branch.id, 1]]), folded: new Set([branch.id]) })
    expect(names(paint([branch], focus, viewport, 1, true))).toEqual(["branch"])
    expect(names(paint([branch], state({ hovered: branch.id }), viewport, 1, true))).toEqual([])
  })

  it("separates adjacent two-line titles on opposite sides of their nodes", () => {
    const calls = paint([named("abcdefghijklmnopqrst", 180, 100), named("ABCDEFGHIJKLMNOPQRST", 242, 105)], state(), viewport, 1, true)
    expect(calls).toHaveLength(4)
    expect(calls[0][2]).toBeGreaterThan(110)
    expect(calls[3][2]).toBeLessThan(90)
  })

  it("keeps sidebar titles on one line while full screen keeps two", () => {
    const title = named("abcdefghijklmnopqrst", 180, 100)
    expect(names(paint([title]))).toEqual(["abcdefghijk…"])
    expect(names(paint([title], state(), viewport, 1, true)).join("")).toBe(title.label)
  })

  it("gives scarce label space to the hovered and selected subjects", () => {
    const close = [named("ordinary", 100, 100), named("selected", 114, 100), named("hovered", 128, 100)]
    const narrow = { ...viewport, left: 55, right: 175 }
    expect(names(paint(close, state({ selected: "selected", hovered: "hovered" }), narrow))).toEqual(["hovered", "selected"])
    expect(names(paint(close, state({ selected: "selected" })))).toContain("selected")
  })

  it("uses free space beside a subject when nodes block both vertical positions", () => {
    const calls = paint([named("title", 100, 100), named("next", 100, 135), named("previous", 100, 65)])
    expect(calls[0][0]).toBe("title")
    expect(calls[0][1]).toBeGreaterThan(130)
  })

  it("keeps a title off the node directly below it", () => {
    const calls = paint([named("title", 100, 100), named("next", 100, 135)])
    expect(calls[0][2]).toBeLessThan(90)
  })

  it("keeps the hovered node's label readable even when zoomed out", () => {
    const small = named("report.md", 200, 100)
    const zoom = 0.1
    const bounds = { ...viewport, right: viewport.right / zoom, bottom: viewport.bottom / zoom }
    expect(names(paint([small], state(), bounds, zoom))).toEqual([small.label])
    expect(names(paint([small], state({ hovered: small.id }), bounds, zoom))).toEqual([small.label])
  })

  it("does not name a subject the canvas stopped painting", () => {
    expect(names(paint([{ ...named("folded", 120, 100), hidden: true }], state({ hovered: "folded" })))).toEqual([])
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

    drawPointerArea(node({ x: 3, y: 4, radius: 9 }), "rgb(1, 2, 3)", ctx, 1, state({ descendants: new Map([["a", 2]]) }))
    expect(arcs).toHaveLength(3)
    expect(arcs[2][0]).toBeGreaterThan(3)
    expect(arcs[2][1]).toBeGreaterThan(4)
  })
})
