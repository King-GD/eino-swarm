import { expect, test, type Locator, type Page } from "@playwright/test"
import { execFileSync } from "node:child_process"
import { mkdir, realpath, writeFile } from "node:fs/promises"
import { join, sep } from "node:path"
import type { GraphSubject, GraphView } from "../src/lib/graph/types"
import { graphFilesModel } from "./graph-file-fixture"

type Scene = { id: string; ring: string; x: number; y: number; radius: number; badge?: { x: number; y: number } }
type Stage = HTMLDivElement & {
  __graphScene?: () => Scene[]
  __graphLinks?: () => { from: string; to: string; scope: boolean; unverifiedLegacyReplay?: true }[]
  __graphHidden?: () => string[]
  __graphAnchor?: () => (Scene & { label: string; root: boolean; ties: string[] }) | null
}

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
async function serveGraph(page: Page, thread: string, at: (revision: number) => GraphView = (revision) => graphAt(thread, revision)) {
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
  await page.route(`**/api/threads/${thread}/graph?preview=1`, (route) => route.fulfill({ json: at(revision) }))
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

test("stored graph enrichment diagnostics appear only in Trace", async ({ page, request }) => {
  const title = "Graph enrichment Trace history"
  const created = await request.post("/api/threads", { data: { title } })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const diagnosticRows = [
    { kind: "graph_enrichment_retry", text: '{"action":"retry_source"}' },
    { kind: "graph_enrichment_review", text: '{"status":"completed"}' },
    { kind: "graph_enrichment_call", text: '{"phase":"review"}' },
    { kind: "graph_enrichment_parse", text: '{"reason":"wrong_field_type"}' },
  ]
  const rows = [
    { kind: "user_message", text: "Record the inspection" },
    ...diagnosticRows,
    { kind: "agent_message", text: "Inspection recorded" },
    { kind: "done", text: "Inspection recorded" },
  ]
  // Use the fixture thread and the real paged history endpoint. The worker's
  // Playwright data directory is private, and no provider owns these events.
  const database = join(process.env.ZWAI_E2E_DATA_DIR ?? ".e2e-data", "zwai.db")
  execFileSync("python3", ["-c", `
import json, sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.executemany("""
        INSERT INTO events (thread_id, seq, turn_id, agent_id, kind, text, created_at)
        VALUES (?, ?, 'graph-trace-turn', 'manager', ?, ?, '2026-01-01T00:00:00Z')
    """, [(sys.argv[2], i, row["kind"], row["text"]) for i, row in enumerate(json.load(sys.stdin), 1)])
`, database, thread.id], { input: JSON.stringify(rows) })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  const chat = page.getByTestId("transcript")
  await expect(chat.getByText("Inspection recorded", { exact: true })).toBeVisible()
  for (const { text } of diagnosticRows) await expect(chat.getByText(text, { exact: true })).toHaveCount(0)

  await page.getByRole("tab", { name: "Trace", exact: true }).click()
  await page.getByTestId("trace-log-toggle").click()
  const log = page.getByTestId("trace-log")
  for (const { kind, text } of diagnosticRows) {
    const row = log.getByRole("listitem").filter({ has: page.getByText(kind, { exact: true }) })
    await expect(row).toHaveCount(1)
    await expect(row).toContainText(text)
  }
})

test("work records paint linked tool results automatically and allow explicit replay", async ({ page, request }) => {
  const created = await request.post("/api/threads", { data: { title: "Local graph replay flow" } })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const threadPath = `/api/threads/${thread.id}`
  await expect(await request.patch(threadPath, { data: { model: graphFilesModel } })).toBeOK()
  const sent = await request.post(`${threadPath}/turns`, { data: { text: "Deliver a summary and a source list." } })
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
  const requests: string[] = []
  page.on("request", (req) => {
    const pathname = new URL(req.url()).pathname
    if (req.method() === "POST" && pathname.startsWith(`${threadPath}/graph/`)) requests.push(pathname)
  })
  const started = performance.now()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  const stage = panel.getByTestId("graph-stage")
  await expect.poll(async () => (await scene(stage)).length, { intervals: [25, 50, 100] }).toBeGreaterThan(1)
  test.info().annotations.push({ type: "first-canvas-observation", description: `${Math.round(performance.now() - started)}ms` })
  const recorded = await (await request.get(`${threadPath}/graph`)).json() as GraphView
  expect(recorded.links).toEqual(expect.arrayContaining([expect.objectContaining({ rel: "recorded_with" })]))
  expect(requests).toEqual([])

  const local = page.getByRole("button", { name: "Replay into the graph", exact: true })
  const semantic = page.getByRole("button", { name: "Enrich from text", exact: true })
  const extractPath = `${threadPath}/graph/extract`
  let releaseAdmission!: () => void
  const admission = new Promise<void>((resolve) => { releaseAdmission = resolve })
  await page.route(`**${extractPath}`, async (route) => {
    await admission
    await route.continue()
  })
  try {
    const submitted = page.waitForRequest((req) => req.method() === "POST" && new URL(req.url()).pathname === extractPath)
    await local.click()
    await page.getByRole("dialog", { name: "This graph already has records" }).getByRole("button", { name: "Write on the current graph" }).click()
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
  expect(requests).toEqual([`${threadPath}/graph/extract`])
  await expect(semantic).toBeEnabled()
  const graph = await (await request.get(`${threadPath}/graph`)).json() as GraphView
  expect(graph.revision).toBe(recorded.revision)
  const files = graph.subjects.filter((subject) => subject.kind === "file")
  expect(files).toHaveLength(2)
  expect(files.every((file) => file.name.includes("/results/") && file.attrs.path === file.name && file.evidence?.length)).toBe(true)
  const trace = await (await request.get(`/api/trace/${turn.id}`)).json()
  const processReceipts = trace.events.filter((event: { kind: string; tool_call_id?: string }) =>
    event.kind === "tool_result" && ["working-write", "working-read"].includes(event.tool_call_id ?? ""))
  expect(processReceipts).toHaveLength(2)
  expect(graph.links.some((link) => link.rel === "in_directory")).toBe(false)
  await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort()).toEqual(graph.subjects.map(({ id }) => id).sort())
  const admitted = page.waitForResponse((res) => new URL(res.url()).pathname === `${threadPath}/graph/enrich` && res.request().method() === "POST")
  await semantic.click()
  const enrichment = await admitted
  expect(enrichment.status()).toBe(202)
  expect(new URL(enrichment.url()).searchParams.has("mode")).toBe(false)
  expect(requests).toEqual([`${threadPath}/graph/extract`, `${threadPath}/graph/enrich`])

  const subjects = page.getByRole("button", { name: "Subjects and relationships", exact: true })
  await expect(subjects).toBeEnabled()
  const enrichmentBorder = await semantic.evaluate((button) => getComputedStyle(button).borderTopWidth)
  expect(await subjects.evaluate((button) => getComputedStyle(button).borderTopWidth)).toBe(enrichmentBorder)
  const subjectsAdmission = page.waitForResponse((res) => new URL(res.url()).pathname === `${threadPath}/graph/enrich` && res.request().method() === "POST")
  await subjects.click()
  const focused = await subjectsAdmission
  expect(focused.status()).toBe(202)
  expect(new URL(focused.url()).searchParams.get("mode")).toBe("subjects_and_links")
})

test("archived task recovery reopens the original work records and its project scope", async ({ page, request }, info) => {
  const share = info.outputPath("project-share")
  await mkdir(share, { recursive: true, mode: 0o700 })
  const projectResponse = await request.post("/api/projects", { data: { name: "Recovery graph project", workdir: share } })
  await expect(projectResponse).toBeOK()
  const { project } = await projectResponse.json()
  const created = await request.post("/api/threads", {
    data: { title: "Recovery graph conversation", project_id: project.id },
  })
  await expect(created).toBeOK()
  const { thread } = await created.json()
  const threadPath = `/api/threads/${thread.id}`
  const projectPath = `/api/projects/${project.id}`
  const waitForTurn = async (turnID: string) => {
    await expect.poll(async () => {
      const response = await request.get(`${threadPath}/turns`)
      const { turns } = await response.json()
      return turns.find(({ id }: { id: string }) => id === turnID)?.status
    }).toBe("done")
    await expect.poll(async () => (await (await request.get(threadPath)).json()).status.running).toBe(false)
  }
  await expect(await request.patch(threadPath, { data: { model: graphFilesModel } })).toBeOK()
  const sent = await request.post(`${threadPath}/turns`, { data: { text: "Deliver a summary and a source list." } })
  await expect(sent).toBeOK()
  await waitForTurn((await sent.json()).turn.id)
  const replayed = await request.post(`${threadPath}/graph/extract`)
  await expect(replayed).toBeOK()
  await waitForTurn((await replayed.json()).turn.id)

  const graphOf = async (ownerPath: string): Promise<GraphView> => {
    const result = await request.get(`${ownerPath}/graph`)
    await expect(result).toBeOK()
    return result.json()
  }
  const task = await graphOf(threadPath)
  expect(task.owner_id).toBe(thread.id)
  expect(task.subjects.length).toBeGreaterThan(1)
  expect(task.links.length).toBeGreaterThan(0)
  expect(task.links.some(({ rel }) => rel === "in_directory")).toBe(false)
  const projectRoot = await realpath(share)
  const files = task.subjects.filter(({ kind }) => kind === "file")
  expect(files).toHaveLength(2)
  for (const file of files) {
    expect((await realpath(String(file.attrs.path))).startsWith(projectRoot + sep)).toBe(true)
  }

  const readByPanel = (ownerPath: string) => page.waitForResponse((res) => {
    const url = new URL(res.url())
    return res.request().method() === "GET" && url.pathname === `${ownerPath}/graph` && url.searchParams.get("preview") === "1"
  })
  const records = page.getByRole("tab", { name: "Work records", exact: true })
  const panel = page.getByTestId("graph-panel")
  const stage = panel.getByTestId("graph-stage")
  const verifyPicture = async (expected: GraphView) => {
    await expect(panel).toContainText(`${expected.subjects.length} subjects · ${expected.links.length} links`)
    await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort())
      .toEqual(expected.subjects.map(({ id }) => id).sort())
    await expect.poll(() => stage.evaluate((el) => (el as Stage).__graphLinks?.())).toEqual(
      expected.links.map(({ from, to, rel }) => ({ from, to, scope: rel === "recorded_with" })),
    )
  }

  await page.goto("/")
  await page.getByTestId("dest-projects").click()
  const projectRow = page.getByRole("button", { name: "Recovery graph project", exact: true })
  if ((await projectRow.getAttribute("aria-expanded")) !== "true") await projectRow.click()
  await page.locator(`[data-testid="thread-row"][data-id="${thread.id}"]`).getByTestId("row-label").click()
  const activeRead = readByPanel(threadPath)
  await records.click()
  expect((await activeRead).ok()).toBe(true)
  await verifyPicture(task)
  await page.getByRole("button", { name: "Merge into project", exact: true }).click()
  await expect(page.getByText("Task graph merged into the project.")).toBeVisible()
  const mergedProject = await graphOf(projectPath)
  expect(mergedProject.owner_id).toBe(project.id)
  expect(mergedProject.subjects.length).toBe(task.subjects.length)
  expect(mergedProject.links.length).toBe(task.links.length)

  const archived = await request.patch(threadPath, { data: { archived: true } })
  await expect(archived).toBeOK()
  const roster = await request.get("/api/threads")
  await expect(roster).toBeOK()
  expect((await roster.json()).threads.some(({ id }: { id: string }) => id === thread.id)).toBe(false)

  // The recovery URL uses the existing desktop bootstrap reopen entry point.
  const reopened = page.waitForResponse((res) => res.request().method() === "GET" && new URL(res.url()).pathname === threadPath)
  await page.goto(`/?shell=desktop&recovery_thread=${encodeURIComponent(thread.id)}`)
  const archivedDetail = await reopened
  expect(archivedDetail.ok()).toBe(true)
  expect((await archivedDetail.json()).thread).toMatchObject({ id: thread.id, project_id: project.id, archived: true })
  const archivedTaskRead = readByPanel(threadPath)
  await records.click()
  const archivedTaskResponse = await archivedTaskRead
  expect(archivedTaskResponse.ok()).toBe(true)
  expect(await archivedTaskResponse.json()).toEqual(task)
  await verifyPicture(task)
  await writeFile(info.outputPath("archived-task-work-records.png"), await panel.screenshot(), { mode: 0o600 })

  const archivedProjectRead = readByPanel(projectPath)
  await page.getByRole("button", { name: "Current task", exact: true }).click()
  await page.getByRole("menuitemradio", { name: "Project graph", exact: true }).click()
  const archivedProjectResponse = await archivedProjectRead
  expect(archivedProjectResponse.ok()).toBe(true)
  expect(await archivedProjectResponse.json()).toEqual(mergedProject)
  await verifyPicture(mergedProject)
  await writeFile(info.outputPath("archived-task-project-work-records.png"), await panel.screenshot(), { mode: 0o600 })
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
    subject("phrase", "other", "Notes: initial findings"),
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
    // The artwork names the kind; each entry still quotes how many subjects
    // of that kind the record holds in its accessible name.
    const names = await legend.getByRole("listitem").locator("button").evaluateAll((items) =>
      items.map((item) => item.getAttribute("aria-label")))
    expect(names).toEqual(["IP · 1", "Vulnerability · 2"])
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
      return ((element as Stage).__graphScene?.() ?? []).map(({ id, x, y, radius }) => {
        // Sampled beside the white kind icon, still inside the coloured disc.
        const pixel = Array.from(ctx.getImageData(
          Math.round((x + radius * 0.8) * canvas.width / canvas.clientWidth),
          Math.round(y * canvas.height / canvas.clientHeight), 1, 1,
        ).data)
        return pixel.join(",") === expected[id === "ip" ? 0 : 1].join(",")
      })
    }, swatches)).toEqual([true, true, true])

    if (scope === panel) await panel.getByRole("button", { name: "Full screen" }).click()
  }
})

test("the legend switches a kind off and a fold badge folds its branch", async ({ page, request }) => {
  const response = await request.post("/api/threads", { data: { title: "Graph legend and folds" } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const view: GraphView = {
    owner_id: thread.id, revision: 1, total: 4, more: false,
    subjects: [
      subject("org", "company", "Example Org"),
      subject("ip", "ip", "203.0.113.7"),
      subject("host", "domain", "host.example.test"),
      subject("old", "domain", "old.example.test"),
    ],
    links: [
      { id: "l1", from: "org", to: "ip", rel: "owns" },
      { id: "l2", from: "org", to: "host", rel: "owns" },
      { id: "l3", from: "org", to: "old", rel: "was" },
    ],
    todos: [],
  }
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: view }))
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "Graph legend and folds", exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  const stage = panel.getByTestId("graph-stage")
  const canvas = stage.locator("canvas")
  // Sorted: the hook answers in layout order, which is not what the fold means.
  const hidden = async () => (await stage.evaluate((element) => (element as Stage).__graphHidden?.() ?? [])).sort()
  const ids = async () => (await scene(stage)).map(({ id }) => id).sort()
  await expect.poll(() => ids()).toEqual(["host", "ip", "old", "org"])

  const legend = panel.getByRole("list", { name: "Subject kinds" })
  const domains = legend.getByRole("button", { name: /^Domain/ })
  await expect(domains).toHaveAttribute("data-kind-mode", "show")
  // Each kind's menu hides or merges it, as the EASM graph's legend does.
  await domains.click()
  await page.getByRole("menuitem", { name: "Hide this subject kind" }).click()
  await expect(legend.getByRole("button", { name: /^Domain/ })).toHaveAttribute("data-kind-mode", "hide")
  await expect.poll(hidden).toEqual(["host", "old"].sort())
  // A switched-off kind keeps its place, so switching it on does not relayout.
  await expect.poll(() => ids()).toEqual(["host", "ip", "old", "org"])
  await panel.getByRole("button", { name: "Show all kinds" }).click()
  await expect.poll(hidden).toEqual([])

  async function rootPoint(target: "node" | "badge") {
    const sample: { point: { x: number; y: number } | null } = { point: null }
    await expect.poll(async () => {
      sample.point = await stage.evaluate(async (element, target) => {
        const read = () => {
          const root = (element as Stage).__graphScene?.().find(({ id }) => id === "org")
          return target === "badge" ? root?.badge : root
        }
        const first = read()
        if (!first) return null
        for (let frame = 0; frame < 3; frame++) {
          await new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
          const next = read()
          if (!next || Math.hypot(next.x - first.x, next.y - first.y) > 0.5) return null
        }
        return { x: first.x, y: first.y }
      }, target)
      return sample.point
    }, { message: `The graph root ${target} should settle before input` }).not.toBeNull()
    return sample.point!
  }

  // The most connected subject starts the branch that hangs from the task anchor.
  await canvas.hover({ position: await rootPoint("node") })
  await expect.poll(() => stage.evaluate((element) => (element as HTMLElement).style.cursor)).toBe("pointer")
  await canvas.click({ position: await rootPoint("badge") })
  await expect.poll(hidden).toEqual(["host", "ip", "old"].sort())
  await canvas.click({ position: await rootPoint("badge") })
  await expect.poll(hidden).toEqual([])

  // Merging runs last: EASM-style grouping keeps the real members hidden under
  // their collapsed `kind:domain` group node until the user opens its badge.
  const visibleIds = async () => {
    const off = new Set(await hidden())
    return (await ids()).filter((id) => !off.has(id))
  }
  await legend.getByRole("button", { name: /^Domain/ }).click()
  await page.getByRole("menuitem", { name: "Merge this subject kind" }).click()
  await expect.poll(() => visibleIds()).toEqual(["ip", "kind:domain", "org"])
  await expect.poll(hidden).toEqual(["host", "old"])
  await expect(legend.getByRole("button", { name: /^Domain/ })).toHaveAttribute("data-kind-mode", "merge")
  await legend.getByRole("button", { name: /^Domain/ }).click()
  await page.getByRole("menuitem", { name: "Split this subject kind again" }).click()
  await expect.poll(() => visibleIds()).toEqual(["host", "ip", "old", "org"])
  await expect.poll(hidden).toEqual([])

  await panel.getByRole("button", { name: "Full screen" }).click()
  const dialog = page.getByRole("dialog", { name: "Work graph" })
  const expandedDomains = dialog.getByRole("button", { name: /^Domain/ })
  await expandedDomains.press("Enter")
  const menu = page.getByRole("menu", { name: "Domain · 2", exact: true })
  await expect(menu.getByRole("menuitem", { name: "Hide this subject kind" })).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(menu.getByRole("menuitem", { name: "Merge this subject kind" })).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(menu).toBeHidden()
  await expect(expandedDomains).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()

  // Mark the viewport as user-controlled before the legend changes its links.
  await canvas.click({ position: { x: 20, y: 20 } })
  await domains.click()
  await page.getByRole("menuitem", { name: "Hide this subject kind" }).click()
  // Hiding leaves the nodes in the layout but removes their edges. The next
  // wheel gesture must win over the old viewport saved for that update.
  await expect.poll(() => stage.evaluate((el) => (el as Stage).__graphLinks?.().length)).toBe(1)
  const radius = async () => (await scene(stage)).find(({ id }) => id === "org")!.radius
  const beforeWheel = await radius()
  await canvas.hover()
  await page.mouse.wheel(0, -200)
  await expect.poll(radius).toBeGreaterThan(beforeWheel)
})

test("the compact and full-screen graphs keep disconnected records visible after filtering legacy prose", async ({ page, request }) => {
  const title = "Graph with disconnected records"
  const response = await request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const view: GraphView = {
    owner_id: thread.id, revision: 1, more: true, total: 2500, todos: [],
    subjects: [
      subject("company", "company", "Example Org"), subject("host", "domain", "host.example.test"),
      subject("file", "file", "/work/findings.csv"), subject("phrase", "other", "Notes: initial findings"),
      subject("repo", "repo", "example/app"), subject("url", "url", "https://site.example.test"),
    ],
    links: [
      { id: "1", from: "company", to: "host", rel: "owns" },
      { id: "2", from: "host", to: "phrase", rel: "notes" },
      { id: "3", from: "phrase", to: "file", rel: "notes" },
      { id: "4", from: "repo", to: "url", rel: "homepage" },
    ],
  }
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: view }))
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()

  const panel = page.getByTestId("graph-panel")
  await expect(panel).toContainText("5 subjects · 2 links · Showing 5 of 2500 subjects.")
  for (const area of [panel, page.getByRole("dialog")]) {
    const stage = area.getByTestId("graph-stage")
    await expect.poll(async () => (await scene(stage)).map(({ id }) => id)).toEqual(["company", "host", "file", "repo", "url"])
    await expect.poll(() => stage.evaluate((el) => (el as Stage).__graphLinks?.())).toEqual([
      { from: "company", to: "host", scope: false }, { from: "repo", to: "url", scope: false },
    ])
    // The disconnected groups and the lone file all hang from the task anchor.
    await expect.poll(() => stage.evaluate((el) => (el as Stage).__graphAnchor?.()?.ties.sort())).toEqual(["company", "file", "repo"])
    if (area === panel) await panel.getByRole("button", { name: "Full screen" }).click()
  }
})

test("a later round's unrelated subjects hang from the same task anchor instead of floating", async ({ page, request }) => {
  const title = "Graph rounds share one anchor"
  const response = await request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const first = [subject("a", "company", "Example Org"), subject("b", "domain", "org.example.test")]
  const later = [subject("c", "repo", "example/app"), subject("d", "url", "https://app.example.test"), subject("e", "file", "/work/notes.md")]
  const at = (revision: number): GraphView => ({
    owner_id: thread.id, revision, more: false, todos: [],
    subjects: revision === 1 ? first : [...first, ...later],
    total: revision === 1 ? first.length : first.length + later.length,
    links: [
      { id: "ab", from: "a", to: "b", rel: "owns" },
      ...(revision === 1 ? [] : [{ id: "cd", from: "c", to: "d", rel: "homepage" }]),
    ],
  })
  const publish = await serveGraph(page, thread.id, at)
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const stage = page.getByTestId("graph-panel").getByTestId("graph-stage")
  const anchor = () => stage.evaluate((el) => {
    const found = (el as Stage).__graphAnchor?.()
    return found ? { id: found.id, label: found.label, root: found.root, ties: [...found.ties].sort() } : null
  })

  // One group still hangs from the anchor, so the root does not move later.
  await expect.poll(anchor).toEqual({ id: "work-graph-scope", label: "Current task", root: true, ties: ["a"] })
  await publish(2)
  await expect.poll(async () => (await scene(stage)).map(({ id }) => id).sort()).toEqual(["a", "b", "c", "d", "e"])
  await expect.poll(anchor).toEqual({ id: "work-graph-scope", label: "Current task", root: true, ties: ["a", "c", "e"] })
  // Anchor ties are drawn on the canvas but are not recorded relationships.
  expect(await stage.evaluate((el) => (el as Stage).__graphLinks?.())).toEqual([
    { from: "a", to: "b", scope: false }, { from: "c", to: "d", scope: false },
  ])
  await expect(page.getByTestId("graph-panel")).toContainText("5 subjects · 2 links")

  // The anchor wears its own colour, beside its icon inside the disc.
  await expect.poll(() => stage.evaluate((element) => {
    const found = (element as Stage).__graphAnchor?.()
    if (!found) return false
    const canvas = element.querySelector("canvas")!
    const sample = document.createElement("canvas").getContext("2d")!
    sample.fillStyle = `hsl(${getComputedStyle(element).getPropertyValue("--graph-task").trim()})`
    sample.fillRect(0, 0, 1, 1)
    const expected = Array.from(sample.getImageData(0, 0, 1, 1).data).join(",")
    const pixel = Array.from(canvas.getContext("2d")!.getImageData(
      Math.round((found.x + found.radius * 0.8) * canvas.width / canvas.clientWidth),
      Math.round(found.y * canvas.height / canvas.clientHeight), 1, 1,
    ).data).join(",")
    return pixel === expected
  })).toBe(true)
})

test("unverified replay and recorded membership retain distinct line styles", async ({ page, request }) => {
  const title = "Unverified graph history"
  const response = await request.post("/api/threads", { data: { title } })
  await expect(response).toBeOK()
  const { thread } = await response.json()
  const view: GraphView = {
    owner_id: thread.id, revision: 1, more: false, total: 3, todos: [],
    subjects: [
      subject("desk", "company", "Booking Desk"),
      subject("room", "other", "AlderRoom"),
      subject("archive", "file", "/work/booking-log.md"),
    ],
    links: [
      { id: "confirmed", from: "desk", to: "room", rel: "confirmed_booking_at" },
      { id: "legacy", from: "room", to: "archive", rel: "listed_in", unverified_legacy_replay: true },
      { id: "membership", from: "desk", to: "archive", rel: "recorded_with" },
    ],
  }
  await page.route(`**/api/threads/${thread.id}/graph?preview=1`, (route) => route.fulfill({ json: view }))
  await page.addInitScript(() => {
    const strokes = new WeakMap<HTMLCanvasElement, Set<string>>()
    const nativeStroke = CanvasRenderingContext2D.prototype.stroke
    CanvasRenderingContext2D.prototype.stroke = function (this: CanvasRenderingContext2D, path?: Path2D) {
      const dash = this.getLineDash()
      if (dash.length === 2 && dash[1] > 0) {
        const recorded = strokes.get(this.canvas) ?? new Set<string>()
        recorded.add(`${(dash[0] / dash[1]).toFixed(2)}:${this.globalAlpha.toFixed(2)}`)
        strokes.set(this.canvas, recorded)
      }
      return Reflect.apply(nativeStroke, this, path ? [path] : [])
    }
    Object.assign(window, { graphStrokes: (canvas: HTMLCanvasElement) => Array.from(strokes.get(canvas) ?? []) })
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  for (const area of [panel, page.getByRole("dialog")]) {
    const legend = area.getByRole("list", { name: "Link types" })
    await expect(legend.getByRole("listitem")).toHaveText(["Same task or project", "Unverified history"])
    const stage = area.getByTestId("graph-stage")
    await expect.poll(() => stage.evaluate((element) => (element as Stage).__graphLinks?.())).toEqual([
      { from: "desk", to: "room", scope: false },
      { from: "room", to: "archive", scope: false, unverifiedLegacyReplay: true },
      { from: "desk", to: "archive", scope: true },
    ])
    await expect.poll(() => stage.locator("canvas").first().evaluate((canvas: HTMLCanvasElement) =>
      (window as unknown as { graphStrokes: (canvas: HTMLCanvasElement) => string[] }).graphStrokes(canvas))).toEqual(
      expect.arrayContaining(["0.50:0.65", "1.33:1.00"]),
    )
    if (area === panel) await panel.getByRole("button", { name: "Full screen" }).click()
  }
})

test("hover reveals the complete sidebar filename without its directory", async ({ page, request }) => {
  const title = "Long graph names"
  const { thread } = await (await request.post("/api/threads", { data: { title } })).json()
  const filename = `review  ${"跨境结算与退款对账".repeat(26)}.xlsx`
  await serveGraph(page, thread.id, revision => ({
    owner_id: thread.id, revision, total: 1, more: false, links: [], todos: [],
    subjects: [subject("file", "file", `/workspace/reports/${filename}`)],
  }))
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  const row = page.locator(`[data-testid="thread-row"][data-id="${thread.id}"]`)
  await row.getByRole("button", { name: title, exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const stage = page.getByTestId("graph-panel").getByTestId("graph-stage")
  await expect.poll(async () => (await scene(stage)).length).toBe(1)
  await expect.poll(async () => {
    const [file] = await scene(stage)
    await stage.locator("canvas").hover({ position: { x: file.x, y: file.y } })
    return page.getByRole("tooltip").allTextContents()
  }).toEqual([filename])
  const tooltip = page.getByTestId("graph-hover-name")
  expect(await tooltip.innerText()).toBe(filename)
  const nameFits = () => tooltip.evaluate(element => {
    const range = document.createRange()
    range.selectNodeContents(element)
    const box = range.getBoundingClientRect()
    let top = 0, left = 0, bottom = innerHeight, right = innerWidth
    for (let parent = element.parentElement; parent; parent = parent.parentElement) {
      if (getComputedStyle(parent).overflow === "visible") continue
      const bounds = parent.getBoundingClientRect()
      top = Math.max(top, bounds.top)
      bottom = Math.min(bottom, bounds.bottom)
      left = Math.max(left, bounds.left)
      right = Math.min(right, bounds.right)
    }
    return box.height > 0 && box.top >= top && box.bottom <= bottom && box.left >= left && box.right <= right
  })
  await expect.poll(nameFits).toBe(true)
  await page.keyboard.press("Escape")
  await expect(tooltip).toBeHidden({ timeout: 2000 })
  await page.mouse.move(0, 0)
  // Jump straight back onto the same node, without crossing canvas background.
  await expect(page.getByTestId("graph-hover-anchor")).toHaveCount(0)
  const [sameFile] = await scene(stage)
  await stage.locator("canvas").hover({ position: { x: sameFile.x, y: sameFile.y } })
  await expect(tooltip).toBeVisible({ timeout: 3000 })
  expect(await tooltip.innerText()).toBe(filename)
  await page.mouse.move(0, 0)
  await expect(tooltip).toBeHidden()
  await page.setViewportSize({ width: 600, height: 800 })
  await expect(stage).toBeHidden()
  await page.getByRole("button", { name: "Toggle side panel" }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  await expect(stage).toBeVisible()
  await expect(async () => {
    // A tooltip that appeared between attempts can cover the canvas corner.
    // Read it before moving, and re-enter from outside the panel if needed.
    if (await tooltip.isVisible()) return
    await page.mouse.move(0, 0)
    const [file] = await scene(stage)
    await stage.locator("canvas").hover({ position: { x: file.x, y: file.y } })
    await expect(tooltip).toBeVisible({ timeout: 500 })
  }).toPass({ timeout: 5000 })
  expect(await tooltip.innerText()).toBe(filename)
  await expect.poll(nameFits, { timeout: 3000 }).toBe(true)
  await page.mouse.move(0, 0)
  await expect(tooltip).toBeHidden()
})

test("small graphs show file names in both views and the directed relationship in details", async ({ page, request }) => {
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
  // A fold badge paints a glyph or a count, not a subject name.
  const labels = (stage: Locator) => stage.locator("canvas").evaluate((element) =>
    ((element as HTMLCanvasElement & { labels?: string[] }).labels ?? []).filter((text) => !/^(?:[+−]\d*|99\+)$/.test(text)))

  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "Graph file labels", exact: true }).click()
  await page.getByRole("tab", { name: "Work records", exact: true }).click()
  const panel = page.getByTestId("graph-panel")
  await expect.poll(async () => (await scene(panel.getByTestId("graph-stage"))).length).toBe(2)
  const fileLabels = expect.arrayContaining(["plan.md", "findings.csv"])
  await expect.poll(() => labels(panel.getByTestId("graph-stage"))).toEqual(fileLabels)

  await panel.getByRole("button", { name: "Full screen" }).click()
  const dialog = page.getByRole("dialog")
  const stage = dialog.getByTestId("graph-stage")
  await expect.poll(async () => (await scene(stage)).length).toBe(2)
  await expect.poll(() => labels(stage)).toEqual(fileLabels)

  const stageCanvas = stage.locator("canvas")
  await expect.poll(async () => {
    const plan = (await scene(stage)).find((point) => point.id === "plan")!
    await stageCanvas.hover({ position: { x: plan.x, y: plan.y } })
    return stage.evaluate((el) => (el as HTMLElement).style.cursor)
  }).toBe("pointer")
  await expect.poll(() => labels(stage)).toEqual(fileLabels)
  await page.mouse.down()
  await page.mouse.up()
  await expect(dialog.getByRole("region", { name: subjects[0].name })).toBeVisible()
  await expect(dialog.getByRole("region", { name: "Relationships" })).toContainText(`${subjects[0].name} → produced → ${subjects[1].name}`)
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
  const check = todos.getByRole("button", { name: /Check the address/ })
  await expect(todos.getByRole("button")).toHaveCount(3)
  await expect(todos.getByText("Find the company's assets")).toHaveClass(/line-through/)
  await expect(todos.getByText("Check the address")).not.toHaveClass(/line-through/)
  await expect(check.getByText("Open", { exact: true })).toBeVisible()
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
  await expect(check.getByText("Done", { exact: true })).toBeVisible()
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
