import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { graphAPI } from "@/lib/graph/api"
import { publishGraphEvent } from "@/lib/graph/events"
import type { GraphView } from "@/lib/graph/types"
import type { Turn } from "@/lib/types"
import { useApp } from "@/store/app"
import { useGraph } from "@/store/graph"
import { ANCHOR_ID } from "@/lib/graph/view-model"
import { GraphPanel } from "./graph-panel"
import type { ViewLink, ViewNode } from "./graph-view"

vi.mock("@/lib/graph/api", () => ({ graphAPI: { thread: vi.fn(), project: vi.fn(), merge: vi.fn() } }))

// force-graph needs a real canvas; the drawing is covered by graph-canvas tests
// and the browser flow by Playwright. This stand-in records what the panel asks it to draw.
const drawn = vi.hoisted(() => ({ nodes: [] as ViewNode[], links: [] as ViewLink[], highlighted: new Set<string>(), selected: null as string | null, select: (_id: string | null) => {} }))
vi.mock("./graph-view", () => ({
  GraphView: (props: { nodes: ViewNode[]; links: ViewLink[]; highlighted: ReadonlySet<string>; selected: string | null; onSelect: (id: string | null) => void }) => {
    drawn.nodes = props.nodes
    drawn.links = props.links
    drawn.highlighted = new Set(props.highlighted)
    drawn.selected = props.selected
    drawn.select = props.onSelect
    return <div data-testid="graph-stub" />
  },
}))

// Every non-empty picture hangs from the task or project anchor; most cases
// read the recorded subjects and links drawn beside it.
const subjectNodes = () => drawn.nodes.filter((node) => node.id !== ANCHOR_ID)
const recordLinks = () => drawn.links.filter((link) => link.from !== ANCHOR_ID)
const anchorTies = () => drawn.links.filter((link) => link.from === ANCHOR_ID).map(({ to }) => to)

const view: GraphView = {
  owner_id: "th", revision: 4, total: 3, more: false,
  subjects: [
    { id: "s1", kind: "company", name: "Acme", attrs: { name: "Acme" }, status: "confirmed", version: 1, updated_at: "" },
    { id: "s2", kind: "repo", name: "acme/app", attrs: { path: "acme/app", url: "https://git.example/acme/app" }, status: "lead", credentials: ["password"], found_by_todo: "t1", version: 1, updated_at: "" },
    { id: "s3", kind: "ip", name: "203.0.113.9", attrs: {}, status: "retracted", version: 1, updated_at: "" },
  ],
  links: [
    { id: "l1", from: "s1", to: "s2", rel: "owns", attrs: { detail: "The company published the repository." }, found_by_todo: "t1" },
    { id: "l2", from: "s2", to: "s3", rel: "uses" },
  ],
  todos: [
    { id: "t2", title: "Check the repository", about: "s2", status: "doing", updated_turn_id: "active", position: 1, version: 1 },
    { id: "t1", title: "Find the company's code", about: "s1", status: "done", position: 0, version: 1 },
    { id: "t3", title: "Verify the address", about: "s3", status: "failed", result: "host unreachable", position: 2, version: 1 },
  ],
}

beforeEach(() => {
  useGraph.setState({ owner: undefined, view: undefined, loading: false, connected: false, error: undefined })
  vi.mocked(graphAPI.thread).mockReset().mockResolvedValue(view)
})

afterEach(() => useApp.setState({ activeId: undefined, status: { running: false }, turns: [] }))

describe("the work-record panel", () => {
  it("keeps the running status with scope and all actions in a separate wrapping group", async () => {
    render(<GraphPanel threadId="th" projectId="pj" running replayMode="semantic" />)
    await screen.findByTestId("graph-stub")
    const scope = screen.getByRole("button", { name: "Current task" }).parentElement!
    const actions = screen.getByRole("button", { name: "Replay into the graph" }).parentElement!
    expect(within(scope).getByRole("status")).toHaveTextContent("Reading completed answers")
    expect(within(scope).getAllByRole("button")).toHaveLength(1)
    expect(within(actions).getAllByRole("button")).toHaveLength(5)
    expect(within(actions).getByRole("button", { name: "Merge into project" })).toBeVisible()
  })

  it("blocks both actions from live status even before the new turn reaches the transcript", async () => {
    useApp.setState({ activeId: "th" })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    fireEvent.click(screen.getByRole("button", { name: "Replay into the graph" }))
    const dialog = await screen.findByRole("dialog")

    act(() => useApp.setState({
      status: { running: true, turn_id: "enrich" },
      turns: [{ id: "enrich", graph_replay_mode: "semantic" } as Turn],
    }))
    expect(within(dialog).getByRole("button", { name: "Write on the current graph" })).toBeDisabled()
    expect(within(dialog).getByRole("button", { name: "Clear, then write" })).toBeDisabled()
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
    expect(screen.getByRole("button", { name: "Replay into the graph" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Enrich from text" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Subjects and relationships" })).toBeDisabled()
    expect(screen.getByText("Reading completed answers with the selected model…")).toBeVisible()

    act(() => useApp.setState({ status: { running: false, turn_id: "enrich" } }))
    expect(screen.getByRole("button", { name: "Replay into the graph" })).toBeEnabled()
    expect(screen.getByRole("button", { name: "Enrich from text" })).toBeEnabled()
    expect(screen.getByRole("button", { name: "Subjects and relationships" })).toBeEnabled()
  })

  it("lists to-dos in order with done struck through and a failure's reason shown", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValueOnce({ ...view, todos: [...view.todos,
      { id: "t4", title: "Old search plan", status: "superseded", position: 3, version: 2 },
    ] })
    render(<GraphPanel threadId="th" running />)
    const list = await screen.findByRole("list", { name: "To-dos" })
    expect(screen.queryByRole("button", { name: "Current task" })).toBeNull()
    const rows = within(list).getAllByRole("button")
    expect(rows.map((row) => row.textContent)).toEqual([
      expect.stringContaining("Find the company's code"),
      expect.stringContaining("Check the repository"),
      expect.stringContaining("Verify the address"),
      expect.stringContaining("Old search plan"),
    ])
    expect(within(list).getByText("Find the company's code")).toHaveClass("line-through")
    expect(within(list).getByText("Check the repository")).not.toHaveClass("line-through")
    expect(within(list).getByText("Done")).toBeVisible()
    expect(within(list).getByText("Open")).toBeVisible()
    expect(within(list).getByText("Failed")).toBeVisible()
    expect(within(list).getByText("Superseded")).toBeVisible()
    expect(within(list).getByText("host unreachable")).toBeInTheDocument()
  })

  it("shows progress only when the active turn owns the work", async () => {
    useApp.setState({ activeId: "th", status: { running: true, turn_id: "active" } })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(Object.fromEntries(subjectNodes().map((node) => [node.id, node.ring]))).toEqual({ s1: "settled", s2: "doing", s3: "retracted" })
    expect(screen.getByText("In progress")).toBeVisible()
    act(() => useApp.setState({ status: { running: true, turn_id: "later" } }))
    await waitFor(() => expect(subjectNodes().find((node) => node.id === "s2")?.ring).toBe("pending"))
    expect(screen.queryByText("In progress")).toBeNull()
    expect(screen.getByText("Open")).toBeVisible()
  })

  it("labels files by their leaf names while keeping the original paths in their details", async () => {
    const paths = ["/shared/workspaces/analysis/report.md", "C:\\workspaces\\analysis\\资料\\", "notes.txt", "/"]
    const files = paths.map((name, i) => ({ ...view.subjects[0], id: `file-${i}`, kind: "file", name, attrs: { path: name } }))
    vi.mocked(graphAPI.thread).mockResolvedValueOnce({
      ...view, subjects: [...view.subjects, ...files], links: [...view.links, ...files.map((file) => ({ id: file.id, from: "s1", to: file.id, rel: "uses" }))],
    })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(subjectNodes().map(({ label }) => label)).toEqual(["Acme", "acme/app", "203.0.113.9", "report.md", "资料", "notes.txt", "/"])
    act(() => drawn.select(files[0].id))
    expect(await screen.findByRole("region", { name: paths[0] })).toBeVisible()
  })

  it("shows and clears in-progress rings at the same committed revision", async () => {
    const stable: GraphView = {
      ...view, todos: view.todos.map((todo) => todo.status === "doing" ? { ...todo, status: "open" } : todo),
    }
    vi.mocked(graphAPI.thread).mockResolvedValue(stable)
    useApp.setState({ activeId: "th", status: { running: true, turn_id: "active" } })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    const subjectRing = () => subjectNodes().find((node) => node.id === "s2")?.ring
    const preview = () => publishGraphEvent("th", { kind: "preview", ownerId: "th", revision: view.revision })
    expect(subjectRing()).toBe("pending")
    vi.mocked(graphAPI.thread).mockResolvedValueOnce(view)
    await act(async () => preview())
    expect(subjectRing()).toBe("doing")
    expect(useGraph.getState().view?.revision).toBe(view.revision)
    await act(async () => preview())
    expect(subjectRing()).toBe("pending")
    expect(useGraph.getState().view?.revision).toBe(view.revision)
  })

  it("marks what a to-do touched, and clears it on a second click", async () => {
    render(<GraphPanel threadId="th" running />)
    const row = (await screen.findByText("Find the company's code")).closest("button")!
    fireEvent.click(row)
    expect([...drawn.highlighted].sort()).toEqual(["s1", "s2"])
    expect(row).toHaveAttribute("aria-pressed", "true")
    fireEvent.click(row)
    expect(drawn.highlighted.size).toBe(0)
  })

  it("filters the to-dos to a selected subject and shows its details", async () => {
    render(<GraphPanel threadId="th" running />)
    await screen.findByTestId("graph-stub")
    drawn.select("s2")
    const detail = await screen.findByRole("region", { name: "acme/app" })
    expect(within(detail).getByText(/Lead/)).toBeInTheDocument()
    const relations = screen.getByRole("region", { name: "Relationships" })
    expect(relations).toHaveTextContent("Acme → owns → acme/app")
    expect(within(relations).getByText("The company published the repository.")).toBeVisible()
    expect(within(relations).queryByRole("button")).toBeNull()
    const list = screen.getByRole("list", { name: "To-dos" })
    // Subject s2 was found by t1 and has its own to-do t2.
    expect(within(list).getAllByRole("button").map((row) => row.textContent)).toEqual([
      expect.stringContaining("Find the company's code"),
      expect.stringContaining("Check the repository"),
    ])
    fireEvent.click(screen.getByTitle("Show all to-dos"))
    expect(within(screen.getByRole("list", { name: "To-dos" })).getAllByRole("button")).toHaveLength(3)
  })

  // A credential is never sent to this reader; the panel can only say one exists.
  it("shows a stored credential as a mask and never its value", async () => {
    render(<GraphPanel threadId="th" running />)
    await screen.findByTestId("graph-stub")
    drawn.select("s2")
    const detail = await screen.findByRole("region", { name: "acme/app" })
    expect(within(detail).getByLabelText("Hidden")).toHaveTextContent("••••••")
  })

  it("starts a catch-up turn from this conversation and not while one is running", async () => {
    const onExtract = vi.fn(async () => true)
    const { rerender } = render(<GraphPanel threadId="th" onExtract={onExtract} />)
    await screen.findByTestId("graph-stub")
    fireEvent.click(screen.getByRole("button", { name: "Replay into the graph" }))
    expect(onExtract).not.toHaveBeenCalled()
    const ask = await screen.findByRole("dialog")
    expect(within(ask).queryByText(/other conversations/)).toBeNull()
    fireEvent.click(within(ask).getByRole("button", { name: "Cancel" }))
    expect(onExtract).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Replay into the graph" }))
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Write on the current graph" }))
    expect(onExtract).toHaveBeenCalledWith("th", false)
    rerender(<GraphPanel threadId="th" running onExtract={onExtract} />)
    expect(screen.getByRole("button", { name: "Replay into the graph" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Enrich from text" })).toBeDisabled()
    expect(screen.queryByText("Adding supported tool results from completed rounds…")).toBeNull()
    rerender(<GraphPanel threadId="th" running replayMode="local" onExtract={onExtract} />)
    const status = screen.getByText("Adding supported tool results from completed rounds…")
    expect(status).toBeTruthy()
    expect(status).not.toHaveClass("mr-auto")
    rerender(<GraphPanel projectId="pj" onExtract={onExtract} />)
    expect(screen.queryByRole("button", { name: "Project graph" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Replay into the graph" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Enrich from text" })).toBeNull()
  })

  it("opens the task graph, merges only into its assigned project, and switches scope explicitly", async () => {
    const onExtract = vi.fn(async () => true)
    vi.mocked(graphAPI.project).mockReset().mockResolvedValue({
      ...view, owner_id: "pj", todos: [{ ...view.todos[0], title: "Shared project finding" }],
    })
    vi.mocked(graphAPI.merge).mockReset().mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined)
    const { unmount } = render(<GraphPanel threadId="th" projectId="pj" onExtract={onExtract} />)
    await screen.findByText("Check the repository")
    expect(screen.getByRole("button", { name: "Current task" })).toHaveAttribute("aria-haspopup", "menu")
    expect(screen.getByRole("button", { name: "Current task" })).not.toHaveClass("mr-auto")
    expect(screen.queryByRole("button", { name: "Project graph" })).toBeNull()
    expect(graphAPI.project).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole("button", { name: "Merge into project" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not merge the task graph")
    fireEvent.click(screen.getByRole("button", { name: "Merge into project" }))
    await screen.findByText("Task graph merged into the project.")
    expect(graphAPI.merge).toHaveBeenLastCalledWith("th", "pj")
    expect(screen.getByRole("button", { name: "Current task" })).toHaveAttribute("aria-expanded", "false")
    expect(graphAPI.project).not.toHaveBeenCalled()
    expect(screen.getByText("Check the repository")).toBeInTheDocument()

    fireEvent.click(screen.getByRole("button", { name: "Replay into the graph" }))
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Cancel" }))
    fireEvent.keyDown(screen.getByRole("button", { name: "Current task" }), { key: "Enter" })
    expect(await screen.findByRole("menuitemradio", { name: "Current task", checked: true })).toBeVisible()
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Project graph", checked: false }))
    await screen.findByText("Shared project finding")
    expect(screen.getByRole("button", { name: "Project graph" })).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByRole("dialog")).toBeNull()
    expect(screen.queryByRole("button", { name: "Replay into the graph" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Merge into project" })).toBeNull()
    expect(onExtract).not.toHaveBeenCalled()

    unmount()
    render(<GraphPanel threadId="th" projectId="pj" />)
    await screen.findByText("Check the repository")
    expect(screen.getByRole("button", { name: "Current task" })).toHaveAttribute("aria-expanded", "false")
  })

  it("does not show a delayed project snapshot after returning to the task", async () => {
    let finishRead!: (value: GraphView) => void
    vi.mocked(graphAPI.project).mockReturnValueOnce(new Promise((resolve) => { finishRead = resolve }))
    render(<GraphPanel threadId="th" projectId="pj" />)
    await screen.findByText("Check the repository")
    fireEvent.keyDown(screen.getByRole("button", { name: "Current task" }), { key: "Enter" })
    fireEvent.click(await screen.findByRole("menuitemradio", { name: "Project graph" }))
    expect(screen.queryByText("Check the repository")).toBeNull()
    fireEvent.keyDown(screen.getByRole("button", { name: "Project graph" }), { key: "Enter" })
    fireEvent.click(await screen.findByRole("menuitemradio", { name: "Current task" }))
    await screen.findByText("Check the repository")
    await act(async () => finishRead({
      ...view, owner_id: "pj", todos: [{ ...view.todos[0], title: "Obsolete project finding" }],
    }))
    expect(screen.queryByText("Obsolete project finding")).toBeNull()
  })

  it("keeps all visible records reachable without turning hidden or missing links into facts", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValue({
      ...view,
      subjects: [...view.subjects, {
        id: "s4", kind: "other", name: "Option: stop the leak", attrs: { name: "Option: stop the leak" },
        status: "lead", version: 1, updated_at: "",
      }, {
        id: "s5", kind: "domain", name: "alone.example", attrs: {}, status: "lead", version: 1, updated_at: "",
      }, {
        id: "s6", kind: "other", name: "two words", attrs: { name: "two words" },
        status: "lead", version: 1, updated_at: "",
      }, {
        id: "s7", kind: "domain", name: "kept.example", attrs: {}, status: "lead", version: 1, updated_at: "",
      }],
      total: 12,
      more: true,
      links: [...view.links,
        { id: "l3", from: "s1", to: "s6", rel: "notes" },
        { id: "l4", from: "s7", to: "s6", rel: "notes" },
        { id: "l5", from: "s5", to: "s5", rel: "self" },
        { id: "l6", from: "s7", to: "not-in-this-page", rel: "owns" },
      ],
    })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    const ids = ["s1", "s2", "s3", "s5", "s7"]
    expect(subjectNodes().map(({ id }) => id)).toEqual(ids)
    expect(recordLinks().map(({ id }) => id)).toEqual(["l1", "l2"])
    expect(screen.getByText(/5 subjects · 2 links.*Showing 5 of 12 subjects/)).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: "Full screen" }))
    expect(await screen.findByRole("dialog")).toBeInTheDocument()
    expect(screen.getByRole("heading", { name: "Work graph" })).toBeInTheDocument()
    expect(subjectNodes().map(({ id }) => id)).toEqual(ids)
  })

  it("draws a valid standalone subject without requiring an invented link", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValue({
      ...view, subjects: [view.subjects[0]], links: [], total: 1,
    })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(subjectNodes().map(({ id }) => id)).toEqual(["s1"])
    expect(recordLinks()).toEqual([])
    // The lone subject still hangs from the task anchor, by a dashed scope tie.
    expect(drawn.nodes[0]).toEqual(expect.objectContaining({ id: ANCHOR_ID, label: "Current task" }))
    expect(drawn.links).toEqual([expect.objectContaining({ from: ANCHOR_ID, to: "s1", scope: true })])
    expect(screen.getByText("1 subjects · 0 links")).toBeVisible()
  })

  it("draws a new relationship when its revision arrives", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValue({ ...view, links: [view.links[0]] })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(subjectNodes().map(({ id }) => id)).toEqual(["s1", "s2", "s3"])
    expect(recordLinks().map(({ id }) => id)).toEqual(["l1"])
    // s3 has no relationship yet, so it hangs from the anchor beside s1-s2
    // (tied at s1: equally connected, the lower id starts that component).
    expect(anchorTies().sort()).toEqual(["s1", "s3"])

    vi.mocked(graphAPI.thread).mockResolvedValue({ ...view, revision: view.revision + 1 })
    await act(async () => publishGraphEvent("th", { kind: "revision", ownerId: "th", revision: view.revision + 1 }))
    expect(subjectNodes().map(({ id }) => id)).toEqual(["s1", "s2", "s3"])
    expect(recordLinks().filter((link) => link.scope)).toEqual([])
    expect(recordLinks().map(({ id }) => id)).toEqual(["l1", "l2"])
    // One component now, so the anchor ties it once at its most connected subject.
    expect(anchorTies()).toEqual(["s2"])
  })

  it("draws stored replay membership as dashed while counting the durable link", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValue({ ...view, links: [view.links[0], { ...view.links[1], rel: "recorded_with" }] })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(subjectNodes().map(({ id }) => id)).toEqual(["s1", "s2", "s3"])
    expect(recordLinks().filter((link) => link.scope).map(({ id }) => id)).toEqual(["l2"])
    expect(screen.getByText("3 subjects · 2 links")).toBeVisible()
  })

  it("keeps repeated preview refs from replacing a stored subject", async () => {
    vi.mocked(graphAPI.thread).mockResolvedValue({
      ...view,
      subjects: [...view.subjects.slice(0, 2), { ...view.subjects[0], name: "Conflicting preview" }],
      links: [],
    })
    render(<GraphPanel threadId="th" />)
    await screen.findByTestId("graph-stub")
    expect(subjectNodes().map(({ label }) => label)).toEqual(["Acme", "acme/app"])
    expect(recordLinks()).toEqual([])
  })

  it("reports a failed read and retries on request", async () => {
    vi.mocked(graphAPI.thread).mockRejectedValueOnce(new Error("offline"))
    render(<GraphPanel threadId="th" />)
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load work records.")
    fireEvent.click(screen.getByRole("button", { name: "Retry" }))
    expect(await screen.findByTestId("graph-stub")).toBeInTheDocument()
  })
})
