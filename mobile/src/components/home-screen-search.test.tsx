import { act, fireEvent, render, screen, within } from "@testing-library/react"
import type { ComponentProps } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import type { RemoteLink } from "@/lib/link"
import { OpSearchThreads, type RemoteResponse } from "@/lib/rpc"
import { HomeScreen } from "./home-screen"

type HomeProps = ComponentProps<typeof HomeScreen>
type RPC = RemoteLink["rpc"]

function pc() {
  const calls: {
    request: Parameters<RPC>[0]
    options: Parameters<RPC>[1]
    resolve: (value: RemoteResponse) => void
    reject: (error: Error) => void
  }[] = []
  const link: RemoteLink = {
    path: "relay",
    alive: () => true,
    rpc: vi.fn<RPC>((request, options) => new Promise<RemoteResponse>((resolve, reject) => {
      calls.push({ request, options, resolve, reject })
    })),
    close: vi.fn(),
    announceDevice: vi.fn(),
  }
  return { link, calls }
}

function props(patch: Partial<HomeProps> = {}): HomeProps {
  return {
    hosts: [], activeFingerprint: "desk-a", projects: [],
    threads: [{ id: "recent", title: "Latest task", running: false, last_active_at: "" }],
    running: [], more: true, path: "relay", onOpen: vi.fn(), onMore: vi.fn(),
    onNewChat: vi.fn(), onSelectHost: vi.fn(), onAddHost: vi.fn(), onUnlink: vi.fn(),
    ...patch,
  }
}

function query(value: string) {
  fireEvent.change(screen.getByRole("searchbox", { name: "Search conversations" }), { target: { value } })
}

function advance(ms = 250) {
  return act(async () => vi.advanceTimersByTimeAsync(ms))
}

function respond(call: ReturnType<typeof pc>["calls"][number], patch: Partial<RemoteResponse>) {
  return act(async () => call.resolve({ v: 1, id: "search", ok: true, ...patch }))
}

describe("HomeScreen PC history search", () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it("holds the search viewport until the PC click and switches exactly once without clearing the query", () => {
    const hosts = ["desk-a", "desk-b"].map(fingerprint => ({
      fingerprint, label: fingerprint, hubURL: "https://hub.invalid", hostPub: fingerprint, sessionID: fingerprint, ticket: fingerprint,
    }))
    const input = props({ hosts })
    render(<HomeScreen {...input} />)
    const search = screen.getByRole("searchbox")
    const tab = screen.getByRole("tab", { name: "desk-b" })
    expect(fireEvent.mouseDown(tab)).toBe(true)
    act(() => search.focus())
    query("work")
    // A press can turn into a horizontal swipe. Only click commits the switch.
    fireEvent.pointerDown(tab)
    fireEvent.pointerCancel(tab)
    expect(search).toHaveFocus()
    expect(fireEvent.mouseDown(tab)).toBe(false)
    expect(search).toHaveFocus()
    expect(input.onSelectHost).not.toHaveBeenCalled()
    fireEvent.mouseUp(tab)
    fireEvent.click(tab)
    expect(input.onSelectHost).toHaveBeenCalledExactlyOnceWith("desk-b")
    expect(search).not.toHaveFocus()
    expect(search).toHaveValue("work")
  })

  it("debounces across the link, opens an unloaded history hit, and lists remote results in host order", async () => {
    const { link, calls } = pc()
    const input = props({
      pcLink: link,
      threads: [
        { id: "listed", title: "workbook notes", running: false, last_active_at: "" },
        { id: "local", title: "Local preview", summary: "open the workbook", running: false, last_active_at: "" },
      ],
    })
    render(<HomeScreen {...input} />)

    query("work")
    await advance(150)
    query("  workbook  ")
    await advance(249)
    expect(calls).toHaveLength(0)
    expect(screen.getByRole("status")).toHaveTextContent("Searching PC history")
    expect(screen.queryByText("No conversation matches that.")).not.toBeInTheDocument()
    await advance(1)
    expect(calls.map(({ request }) => request)).toEqual([{ op: OpSearchThreads, query: "workbook" }])
    expect(calls[0].options).toMatchObject({ dropOnTimeout: false, timeoutMs: 8_000 })

    await respond(calls[0], { search_hits: [
      { thread_id: "unloaded", title: "An older delivery", snippet: "The workbook was reviewed" },
      { thread_id: "listed", title: "workbook notes", snippet: "The matching line" },
      { thread_id: "semantic", title: "A related delivery", snippet: "Spreadsheet audit", source: "semantic" },
    ] })
    const list = screen.getByRole("heading", { name: "PC search results" }).closest("section")!
    expect(within(list).getAllByRole("button").map((button) => button.getAttribute("aria-label")))
      .toEqual(["Open An older delivery", "Open workbook notes", "Open A related delivery"])
    expect(screen.getByText("The workbook was reviewed")).toBeInTheDocument()
    expect(screen.getAllByRole("button", { name: "Open workbook notes" })).toHaveLength(1)
    expect(screen.getByRole("button", { name: "Open Local preview" })).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Open An older delivery" }))
    expect(input.onOpen).toHaveBeenCalledWith("unloaded", "An older delivery")
  })

  it("ignores replies for obsolete queries, PC links and data generations, including empty replies", async () => {
    const first = pc()
    const second = pc()
    const input = props({ pcLink: first.link, dataGeneration: 2 })
    const view = render(<HomeScreen {...input} />)

    query("first")
    await advance()
    query("second")
    await advance()
    expect(first.calls[0].options?.signal?.aborted).toBe(true)
    await respond(first.calls[0], { search_hits: [{ thread_id: "obsolete-query", title: "Obsolete query", snippet: "" }] })
    expect(screen.queryByRole("button", { name: "Open Obsolete query" })).not.toBeInTheDocument()

    const otherPC = { ...input, pcLink: second.link, activeFingerprint: "desk-b" }
    view.rerender(<HomeScreen {...otherPC} />)
    await advance()
    expect(first.calls[1].options?.signal?.aborted).toBe(true)
    await respond(first.calls[1], { search_hits: [] })
    expect(screen.queryByText("No conversation matches that.")).not.toBeInTheDocument()
    view.rerender(<HomeScreen {...otherPC} dataGeneration={3} />)
    await advance()
    expect(second.calls[0].options?.signal?.aborted).toBe(true)
    await respond(second.calls[0], { search_hits: [{ thread_id: "obsolete-generation", title: "Old data", snippet: "" }] })
    expect(screen.queryByRole("button", { name: "Open Old data" })).not.toBeInTheDocument()
    await respond(second.calls[1], { search_hits: [] })
    expect(screen.getByText("No conversation matches that.")).toBeInTheDocument()
  })

  it("revalidates an unchanged query when the PC catalog changes and drops old replies", async () => {
    const { link, calls } = pc()
    const input = { ...props({ pcLink: link }), inboxRevision: "before" }
    const view = render(<HomeScreen {...input} />)
    const deleted = { thread_id: "history-only", title: "Earlier delivery", snippet: "Priority workbook" }

    query("workbook")
    await advance()
    await respond(calls[0], { search_hits: [deleted] })
    expect(screen.getByRole("button", { name: "Open Earlier delivery" })).toBeInTheDocument()

    view.rerender(<HomeScreen {...input} threads={input.threads.slice()} />)
    await advance()
    expect(calls).toHaveLength(1)

    view.rerender(<HomeScreen {...input} inboxRevision="after-delete" />)
    expect(screen.queryByRole("button", { name: "Open Earlier delivery" })).not.toBeInTheDocument()
    expect(screen.getByRole("status")).toHaveTextContent("Searching PC history")
    await advance()
    expect(calls[1].request.query).toBe("workbook")

    view.rerender(<HomeScreen {...input} inboxRevision="current" />)
    expect(calls[1].options?.signal?.aborted).toBe(true)
    await respond(calls[1], { search_hits: [deleted] })
    expect(screen.queryByRole("button", { name: "Open Earlier delivery" })).not.toBeInTheDocument()
    await advance()
    await respond(calls[2], { search_hits: [] })
    expect(screen.getByText("No conversation matches that.")).toBeInTheDocument()
    expect(screen.getByRole("searchbox")).toHaveValue("workbook")
  })

  it.each([
    ["unknown_op", "This PC needs an update to search conversation history."],
    ["response_too_large", "Could not search PC history."],
    ["rpc timeout", "Could not search PC history."],
    ["missing search_hits", "Could not search PC history."],
  ])("keeps loaded matches and describes the search limit after %s", async (code, notice) => {
    const { link, calls } = pc()
    render(<HomeScreen {...props({ pcLink: link })} />)

    query("latest")
    await advance()
    if (code === "rpc timeout") await act(async () => calls[0].reject(new Error(code)))
    else if (code === "missing search_hits") await respond(calls[0], {})
    else await respond(calls[0], { ok: false, code })
    expect(screen.getByRole("status")).toHaveTextContent(notice)
    expect(screen.getByRole("button", { name: "Open Latest task" })).toBeInTheDocument()

    query("missing")
    await advance()
    await respond(calls[1], { ok: false, code: "unknown_op" })
    expect(screen.getByRole("status")).toHaveTextContent("Showing matches in loaded conversations.")
    expect(screen.queryByText("No conversation matches that.")).not.toBeInTheDocument()
  })

  it("retains the query on reconnect and searches the new PC connection after it is ready", async () => {
    const { link, calls } = pc()
    const input = props({ pcLink: link, connected: false })
    const view = render(<HomeScreen {...input} />)

    query("latest")
    await advance()
    expect(screen.getByRole("status")).toHaveTextContent("Connect to this PC to search its history.")
    expect(calls).toHaveLength(0)
    view.rerender(<HomeScreen {...input} connected />)
    await advance()
    expect(calls).toHaveLength(1)
    expect(calls[0].request.query).toBe("latest")
    fireEvent.click(screen.getByRole("button", { name: "Clear search" }))
    expect(calls[0].options?.signal?.aborted).toBe(true)
    query("   ")
    await advance()
    expect(calls).toHaveLength(1)
    expect(screen.getByRole("button", { name: "More" })).toBeInTheDocument()
  })
})
