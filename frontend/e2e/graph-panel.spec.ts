import { expect, test, type Locator, type Page } from "@playwright/test"
import type { GraphSubject, GraphView } from "../src/lib/graph/types"

type Scene = { id: string; ring: string; x: number; y: number }
type Stage = HTMLDivElement & { __graphScene?: () => Scene[] }

const subject = (id: string, kind: string, name: string, extra: Partial<GraphSubject> = {}): GraphSubject =>
  ({ id, kind, name, attrs: {}, status: "confirmed", version: 1, updated_at: "2026-01-01T00:00:00Z", ...extra })

/** One revision of a graph the way the API serves it. */
function graphAt(owner: string, revision: number): GraphView {
  const later = revision > 1
  return {
    owner_id: owner, revision, total: 4, more: false,
    subjects: [
      subject("s-org", "company", "Example Org"),
      subject("s-ip", "ip", "203.0.113.7", { found_by_todo: "t-find" }),
      subject("s-host", "domain", "host.example.test", { found_by_todo: "t-find" }),
      subject("s-old", "domain", "old.example.test", { status: "retracted" }),
    ],
    links: [
      { id: "l1", from: "s-org", to: "s-ip", rel: "owns", found_by_todo: "t-find" },
      { id: "l2", from: "s-org", to: "s-host", rel: "owns", found_by_todo: "t-find" },
      { id: "l3", from: "s-org", to: "s-old", rel: "was" },
    ],
    todos: [
      { id: "t-find", title: "Find the company's assets", about: "s-org", status: "done", position: 0, version: 1 },
      { id: "t-check", title: "Check the address", about: "s-ip", status: later ? "done" : "open", position: 1, version: later ? 2 : 1 },
      { id: "t-fail", title: "Verify the old name", about: "s-old", status: "failed", result: "host unreachable", position: 2, version: 1 },
    ],
  }
}

/** Serve a mutable graph and let the test push `graph_updated` over the real
 *  SSE listener, as the engine's poll does. */
async function serveGraph(page: Page, thread: string) {
  let revision = 1
  await page.addInitScript(() => {
    const Native = window.EventSource
    const active = new Set<EventSource>()
    class TrackedSource extends Native {
      constructor(url: string | URL, options?: EventSourceInit) { super(url, options); active.add(this) }
      close() { active.delete(this); super.close() }
    }
    window.EventSource = TrackedSource
    Object.assign(window, {
      emitGraphUpdated: (id: string, rev: number) => {
        for (const source of active) if (new URL(source.url).pathname === `/api/threads/${id}/events`)
          source.dispatchEvent(new MessageEvent("graph_updated", { data: JSON.stringify({ thread_id: id, revision: rev }) }))
      },
    })
  })
  await page.route(`**/api/threads/${thread}/graph?preview=1`, (route) => route.fulfill({ json: graphAt(thread, revision) }))
  return async (next: number) => {
    revision = next
    await page.evaluate(([id, rev]) => (window as unknown as { emitGraphUpdated: (a: string, b: number) => void }).emitGraphUpdated(id as string, rev as number), [thread, next])
  }
}

const scene = (stage: Locator) => stage.evaluate((el) => (el as Stage).__graphScene?.() ?? [])

test("graph source reads show their mode and limit in the transcript", async ({ page }) => {
  const title = "Graph source read transcript"
  const created = await page.request.post("/api/threads", { data: { title } })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const event = {
    thread_id: thread.id, turn_id: "graph-source-turn", agent_id: "manager",
    created_at: "2026-01-01T00:00:00.000Z", tool_call_id: "graph-source-call",
  }
  const events = [
    { ...event, seq: 1, kind: "tool_call", text: 'read_graph({"limit":30,"sources":true})' },
    { ...event, seq: 2, kind: "tool_result", text: '{"sources":[{"ref":8,"tool":"exec","call_seq":7}]}' },
  ]
  await page.route(new RegExp(`/api/threads/${thread.id}/log(?:\\?|$)`), async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { ...body, events, roster: [], has_more: false } })
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const row = page.getByTestId("transcript").getByRole("button", { name: /read_graph.*limit=30.*sources=true/ })
  await expect(row).toHaveAttribute("aria-expanded", "false")
  await row.click()
  await expect(page.getByTestId("transcript").getByTestId("tool-output")).toHaveText(events[1].text)
})

test("local replay paints linked work from stored tool results and semantic enrichment is explicit", async ({ page, request }) => {
  const created = await request.post("/api/threads", { data: { title: "Local graph replay flow" } })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const threadPath = `/api/threads/${thread.id}`
  const sent = await request.post(`${threadPath}/turns`, { data: { text: "Gather and write a short report." } })
  await expect(sent).toBeOK()
  const { turn } = await sent.json()
  await expect.poll(async () => {
    const response = await request.get(`${threadPath}/turns`)
    const body = await response.json()
    return body.turns.find((row: { id: string }) => row.id === turn.id)?.status
  }).toBe("done")

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByTestId("thread-row").filter({ has: page.getByText("Local graph replay flow", { exact: true }) }).getByTestId("row-label").click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  const local = page.getByRole("button", { name: "Replay into the graph", exact: true })
  const semantic = page.getByRole("button", { name: "Enrich from text", exact: true })
  await expect(local).toBeEnabled()
  const requests: string[] = []
  page.on("request", (req) => {
    const pathname = new URL(req.url()).pathname
    if (req.method() === "POST" && pathname.startsWith(`${threadPath}/graph/`)) requests.push(pathname)
  })
  const extractPath = `${threadPath}/graph/extract`
  let releaseAdmission!: () => void
  const admission = new Promise<void>((resolve) => { releaseAdmission = resolve })
  await page.route(`**${extractPath}`, async (route) => {
    await admission
    await route.continue()
  })
  const started = performance.now()
  try {
    const submitted = page.waitForRequest((req) => req.method() === "POST" && new URL(req.url()).pathname === extractPath)
    await local.click()
    await submitted
    await page.getByRole("tab", { name: "Files", exact: true }).click()
    await page.getByRole("tab", { name: "Work records", exact: true }).click()
    await expect(panel).toBeVisible()
    await expect(semantic).toBeVisible()
    await expect(local).toBeDisabled()
    await expect(semantic).toBeDisabled()
    await semantic.evaluate((button: HTMLButtonElement) => button.click())
    expect(requests).toEqual([extractPath])
  } finally {
    releaseAdmission()
  }
  const stage = panel.getByTestId("graph-stage")
  await expect.poll(async () => (await scene(stage)).length, { intervals: [25, 50, 100] }).toBeGreaterThan(1)
  test.info().annotations.push({ type: "first-canvas-observation", description: `${Math.round(performance.now() - started)}ms` })
  expect(requests).toEqual([`${threadPath}/graph/extract`])
  const graph = await (await request.get(`${threadPath}/graph`)).json() as GraphView
  expect(graph.links.some((link) => link.rel === "in_directory")).toBe(true)
  expect(graph.subjects.some((subject) => subject.evidence?.length)).toBe(true)
  await expect(semantic).toBeEnabled()
  const admitted = page.waitForResponse((res) => new URL(res.url()).pathname === `${threadPath}/graph/enrich` && res.request().method() === "POST")
  await semantic.click()
  expect((await admitted).status()).toBe(202)
  expect(requests).toEqual([`${threadPath}/graph/extract`, `${threadPath}/graph/enrich`])
})

async function ringOf(stage: Locator, id: string) {
  return (await scene(stage)).find((node) => node.id === id)?.ring
}

test("work graphs distinguish IPs and vulnerabilities and explain the visible node colors", async ({ page, request }) => {
  const title = "Work graph color legend"
  const response = await request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const subjects = [
    subject("ip", "ip", "192.0.2.1"),
    subject("vuln-1", "vuln", "Example vulnerability A"),
    subject("vuln-2", "vuln", "Example vulnerability B"),
    subject("file", "file", "/tmp/unlinked.txt"),
  ]
  const view: GraphView = {
    owner_id: thread.id, revision: 1, total: subjects.length, more: false, subjects, todos: [],
    links: [
      { id: "l1", from: "ip", to: "vuln-1", rel: "affects" },
      { id: "l2", from: "ip", to: "vuln-2", rel: "affects" },
    ],
  }
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: view }))
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")

  for (const scope of [panel, page.getByRole("dialog")]) {
    const legend = scope.getByRole("list", { name: "Subject kinds" })
    await expect(legend).toBeVisible()
    await expect(legend.getByRole("listitem")).toHaveText(["IP", "Vulnerability"])
    const swatches = await legend.getByRole("listitem").locator("[aria-hidden]").evaluateAll((items) =>
      items.map((item) => getComputedStyle(item).backgroundColor))
    expect(swatches[0]).not.toEqual(swatches[1])
    expect(swatches).not.toContain("rgba(0, 0, 0, 0)")

    const stage = scope.getByTestId("graph-stage")
    await expect.poll(() => stage.evaluate((element, colors) => {
      const canvas = element.querySelector("canvas")!
      const ctx = canvas.getContext("2d")!
      const sample = document.createElement("canvas").getContext("2d")!
      const expected = colors.map((color) => {
        sample.fillStyle = color
        sample.fillRect(0, 0, 1, 1)
        return Array.from(sample.getImageData(0, 0, 1, 1).data)
      })
      return ((element as Stage).__graphScene?.() ?? []).map(({ id, x, y }) => {
        const pixel = Array.from(ctx.getImageData(
          Math.round(x * canvas.width / canvas.clientWidth),
          Math.round(y * canvas.height / canvas.clientHeight), 1, 1,
        ).data)
        return pixel.join(",") === expected[id === "ip" ? 0 : 1].join(",")
      })
    }, swatches)).toEqual([true, true, true])

    if (scope === panel) await panel.getByRole("button", { name: "Full screen" }).click()
  }
})

test("file names stay readable on the canvas and follow zoom", async ({ page, request }) => {
  const response = await request.post("/api/threads", { data: { title: "Graph file labels" } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const directory = "/workspace/projects/shared-prefix/records"
  const subjects = [subject("plan", "file", `${directory}/plan.md`), subject("findings", "file", `${directory}/findings.csv`)]
  const view: GraphView = {
    owner_id: thread.id, revision: 1, total: subjects.length, more: false,
    subjects, links: [{ id: "l1", from: "plan", to: "findings", rel: "produced" }], todos: [],
  }
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: view }))
  // Read the text actually painted on each canvas in its latest frame.
  await page.addInitScript(() => {
    const prototype = CanvasRenderingContext2D.prototype
    const { clearRect, fillText } = prototype
    prototype.clearRect = function (...args) {
      ;(this.canvas as HTMLCanvasElement & { labels?: string[] }).labels = []
      clearRect.apply(this, args)
    }
    prototype.fillText = function (...args) {
      ;(this.canvas as HTMLCanvasElement & { labels?: string[] }).labels?.push(args[0])
      fillText.apply(this, args)
    }
  })
  const labels = (stage: Locator) => stage.locator("canvas").evaluate((element) =>
    (element as HTMLCanvasElement & { labels?: string[] }).labels ?? [])

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "Graph file labels", exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  await expect.poll(() => labels(panel.getByTestId("graph-stage"))).toEqual(["plan.md", "findings.csv"])

  await panel.getByRole("button", { name: "Full screen" }).click()
  const dialog = page.getByRole("dialog")
  const stage = dialog.getByTestId("graph-stage")
  await expect.poll(() => labels(stage)).toEqual(["plan.md", "findings.csv"])
  const box = (await stage.boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.wheel(0, 2500)
  await expect.poll(() => labels(stage)).toEqual([])
  await expect.poll(async () => (await scene(stage)).length).toBe(2)

  await dialog.getByRole("button", { name: "Fit graph to view" }).click()
  await expect.poll(() => labels(stage)).toEqual(["plan.md", "findings.csv"])
  // The dialog opening transition and the force layout can move the target.
  const stageCanvas = stage.locator("canvas")
  await expect.poll(async () => {
    const plan = (await scene(stage)).find((point) => point.id === "plan")!
    await stageCanvas.hover({ position: { x: plan.x, y: plan.y } })
    return stage.evaluate((el) => (el as HTMLElement).style.cursor)
  }).toBe("pointer")
  await page.mouse.down()
  await page.mouse.up()
  await expect(dialog.getByRole("region", { name: subjects[0].name })).toBeVisible()
})

test("the work-record panel draws the graph, its rings and to-dos, and follows revisions", async ({ page, request }) => {
  const response = await request.post("/api/threads", { data: { title: "Graph panel fixture" } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const publish = await serveGraph(page, thread.id)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "Graph panel fixture", exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()

  const panel = page.getByTestId("graph-panel")
  await expect(panel).toBeVisible()
  const stage = panel.getByTestId("graph-stage")
  await expect.poll(async () => (await scene(stage)).length).toBe(4)
  // A real canvas, not an empty placeholder: force-graph painted something.
  await expect(stage.locator("canvas")).toBeVisible()
  const painted = await stage.locator("canvas").evaluate((canvas) => {
    const c = canvas as HTMLCanvasElement
    const data = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data
    for (let i = 3; i < data.length; i += 4) if (data[i] !== 0) return true
    return false
  })
  expect(painted).toBe(true)

  // Rings come from the to-dos: settled by a done to-do, pending by an open one,
  // retracted greyed. Nothing runs here, so nothing flows.
  await expect.poll(() => ringOf(stage, "s-org")).toBe("settled")
  expect(await ringOf(stage, "s-ip")).toBe("pending")
  expect(await ringOf(stage, "s-host")).toBe("unanalyzed")
  expect(await ringOf(stage, "s-old")).toBe("retracted")
  await expect(stage).toHaveAttribute("data-flowing", "false")

  const todos = panel.getByRole("list", { name: "To-dos" })
  await expect(todos.getByRole("button")).toHaveCount(3)
  await expect(todos.getByText("Find the company's assets")).toHaveClass(/line-through/)
  await expect(todos.getByText("Check the address")).not.toHaveClass(/line-through/)
  await expect(todos.getByText("host unreachable")).toBeVisible()

  // Clicking a to-do marks what it touched; clicking again clears it.
  const find = todos.getByRole("button", { name: /Find the company's assets/ })
  await find.click()
  await expect(find).toHaveAttribute("aria-pressed", "true")
  await find.click()
  await expect(find).toHaveAttribute("aria-pressed", "false")

  // Clicking a subject on the canvas filters the list to it and shows its details.
  // The layout keeps moving while it cools; click once the node holds still,
  // after a hover so the canvas has picked it.
  const box = (await stage.boundingBox())!
  const at = async () => (await scene(stage)).find((node) => node.id === "s-ip")!
  let last = await at()
  await expect.poll(async () => {
    const now = await at()
    const still = Math.hypot(now.x - last.x, now.y - last.y) < 0.5
    last = now
    return still
  }, { intervals: [300] }).toBe(true)
  await page.mouse.move(box.x + last.x - 2, box.y + last.y - 2)
  await page.mouse.move(box.x + last.x, box.y + last.y)
  // force-graph repaints its hit-test canvas on a throttle; the pointer cursor
  // is the sign that it has found the node under the mouse.
  await expect.poll(() => stage.evaluate((el) => (el as HTMLElement).style.cursor)).toBe("pointer")
  await page.mouse.click(box.x + last.x, box.y + last.y)
  await expect(panel.getByRole("region", { name: "203.0.113.7" })).toBeVisible()
  await expect(todos.getByRole("button")).toHaveCount(2)
  await panel.getByRole("button", { name: /To-dos for 203.0.113.7/ }).click()
  await expect(todos.getByRole("button")).toHaveCount(3)

  // A new revision arrives over SSE: the open to-do settles and its ring with it.
  await publish(2)
  await expect.poll(() => ringOf(stage, "s-ip")).toBe("settled")
  await expect(todos.getByText("Check the address")).toHaveClass(/line-through/)
})

test("merging keeps the task graph selected until the user opens the project graph", async ({ page, request }) => {
  const projectResponse = await request.post("/api/projects", { data: { name: "Graph destination" } })
  await expect(projectResponse).toBeOK()
  const { project } = await projectResponse.json()
  const threadResponse = await request.post("/api/threads", {
    data: { title: "Graph scope fixture", project_id: project.id },
  })
  await expect(threadResponse).toBeOK()
  const { thread } = await threadResponse.json()
  const threadPath = `/api/threads/${thread.id}`
  const projectPath = `/api/projects/${project.id}`
  let projectReads = 0
  // Supply labels over real read responses so the two empty fixture scopes are
  // distinguishable. The merge request still reaches the actual server.
  for (const [path, title, owner] of [
    [threadPath, "Findings in this task", thread.id],
    [projectPath, "Earlier project findings", project.id],
  ]) {
    await page.route(`**${path}/graph?preview=1`, async (route) => {
      if (path === projectPath) projectReads++
      const response = await route.fetch()
      const view: GraphView = await response.json()
      expect(view.owner_id).toBe(owner)
      await route.fulfill({ response, json: {
        ...view, todos: [{ id: owner, title, status: "open", position: 0, version: 1 }],
      } })
    })
  }
  await page.goto("/")
  await page.getByTestId("dest-projects").click()
  const projectRow = page.getByRole("button", { name: "Graph destination", exact: true })
  if ((await projectRow.getAttribute("aria-expanded")) !== "true") await projectRow.click()
  await page.locator(`[data-testid="thread-row"][data-id="${thread.id}"]`).getByTestId("row-label").click()
  const records = page.getByRole("tab", { name: "Work records", exact: true })
  await records.click()
  const panel = page.getByTestId("graph-panel")
  const taskScope = page.getByRole("button", { name: "Current task", exact: true })
  const projectScope = page.getByRole("button", { name: "Project graph", exact: true })
  await expect(panel.getByText("Findings in this task")).toBeVisible()
  await expect(taskScope).toHaveAttribute("aria-expanded", "false")
  await expect(projectScope).toHaveCount(0)

  const response = page.waitForResponse((res) =>
    res.request().method() === "POST" && new URL(res.url()).pathname === `${threadPath}/graph/merge`)
  await page.getByRole("button", { name: "Merge into project" }).click()
  const merged = await response
  expect(merged.ok()).toBe(true)
  expect(merged.request().postDataJSON()).toEqual({ project_id: project.id })
  expect(await merged.json()).toMatchObject({ owner_id: project.id })
  await expect(page.getByText("Task graph merged into the project.")).toBeVisible()
  await expect(panel.getByText("Findings in this task")).toBeVisible()
  await expect(taskScope).toHaveAttribute("aria-expanded", "false")
  await expect(projectScope).toHaveCount(0)
  expect(projectReads).toBe(0)

  await taskScope.click()
  await expect(page.getByRole("menuitemradio", { name: "Current task", checked: true })).toBeVisible()
  await page.getByRole("menuitemradio", { name: "Project graph", checked: false }).click()
  await expect(panel.getByText("Earlier project findings")).toBeVisible()
  await expect(projectScope).toHaveAttribute("aria-expanded", "false")
  await expect(panel.getByText("Findings in this task")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Replay into the graph" })).toHaveCount(0)

  await projectScope.press("Enter")
  const taskOption = page.getByRole("menuitemradio", { name: "Current task", checked: false })
  await expect(taskOption).toBeFocused()
  await expect(page.getByRole("menuitemradio", { name: "Project graph", checked: true })).toBeVisible()
  await page.keyboard.press("Enter")
  await expect(taskScope).toBeFocused()
  await expect(panel.getByText("Findings in this task")).toBeVisible()

  await taskScope.click()
  await page.getByRole("menuitemradio", { name: "Project graph" }).click()
  await expect(panel.getByText("Earlier project findings")).toBeVisible()
  await page.getByRole("tab", { name: "Files", exact: true }).click()
  await records.click()
  await expect(taskScope).toHaveAttribute("aria-expanded", "false")
  await expect(panel.getByText("Findings in this task")).toBeVisible()
})
