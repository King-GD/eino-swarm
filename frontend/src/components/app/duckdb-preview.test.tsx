import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { openDatabase, type DatabasePage } from "../../lib/documents/duckdb"
import { t } from "../../lib/i18n"
import { en } from "../../lib/messages-en"
import { DuckDBPreview } from "./duckdb-preview"

vi.mock("../../lib/documents/duckdb", () => ({ openDatabase: vi.fn() }))

const result: DatabasePage = {
  total: 1n, tableTotal: 1n, nulls: undefined,
  columns: [{ name: "note", type: "VARCHAR" }], rows: [["current"]], previous: 0, more: false, wide: false,
}
const tables = ["one", "two"].map((name) => ({ schema: "main", name }))
const preview = <DuckDBPreview source={new Uint8Array(12)} t={(key) => en[key]} />

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

it("ignores late pages after switching tables and aborts the worker on close", async () => {
  let resolve!: (data: DatabasePage) => void
  const pending = new Promise<DatabasePage>((done) => { resolve = done })
  const page = vi.fn().mockReturnValueOnce(pending).mockResolvedValue(result)
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  const { unmount } = render(preview)
  fireEvent.change(await screen.findByRole("combobox"), { target: { value: "1" } })
  expect(await screen.findByText("current")).toBeVisible()
  await act(async () => resolve({ ...result, rows: [["stale"]] }))
  expect(screen.queryByText("stale")).toBeNull()
  unmount()
  expect(vi.mocked(openDatabase).mock.calls[0][1].aborted).toBe(true)
})

it("keeps the other tables usable after one fails", async () => {
  const page = vi.fn().mockRejectedValueOnce(new Error()).mockResolvedValue(result)
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  render(preview)
  expect(await screen.findByRole("alert")).toHaveTextContent(en["files.dbPageError"])
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "1" } })
  expect(await screen.findByText("current")).toBeVisible()
  expect(screen.queryByRole("alert")).toBeNull()
})

it("terminates a stalled page and retries in a fresh worker", async () => {
  const page = vi.fn().mockReturnValueOnce(new Promise(() => {})).mockResolvedValue(result)
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  vi.useFakeTimers()
  await act(async () => { render(preview) })
  await act(() => vi.advanceTimersByTimeAsync(30001))
  expect(screen.getByRole("alert")).toHaveTextContent(en["files.dbTimeout"])
  expect(vi.mocked(openDatabase).mock.calls[0][1].aborted).toBe(true)
  await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Retry" })) })
  expect(screen.getByText("current")).toBeVisible()
})

it("disposes a completed read and follows the selected table by schema and name", async () => {
  const page = vi.fn().mockResolvedValue(result)
  const next = vi.fn().mockResolvedValue({ ...result, rows: [["new value"]] })
  vi.mocked(openDatabase)
    .mockResolvedValueOnce({ tables, limited: false, page })
    .mockResolvedValueOnce({ tables: [tables[1], { schema: "other", name: "two" }], limited: false, page: next })
  render(preview)
  expect(await screen.findByText("current")).toBeVisible()
  expect(vi.mocked(openDatabase).mock.calls[0][1].aborted).toBe(true)
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "1" } })
  expect(await screen.findByText("new value")).toBeVisible()
  expect(next).toHaveBeenCalledWith(0, 0, "", false)
  expect(screen.getByRole("combobox")).toHaveDisplayValue("main.two")
  expect(vi.mocked(openDatabase).mock.calls[1][1].aborted).toBe(true)
})

it("recovers if an update shortens a table or removes the selection", async () => {
  const page = vi.fn().mockResolvedValueOnce({ ...result, more: true })
    .mockResolvedValueOnce({ ...result, rows: [] })
    .mockResolvedValueOnce({ ...result, rows: [["shorter"]] })
    .mockResolvedValueOnce({ ...result, rows: [["replacement"]] })
  vi.mocked(openDatabase).mockResolvedValueOnce({ tables, limited: false, page })
    .mockResolvedValueOnce({ tables, limited: false, page })
    .mockResolvedValueOnce({ tables: [tables[0]], limited: false, page })
  render(preview)
  fireEvent.click(await screen.findByRole("button", { name: "Next page" }))
  expect(await screen.findByText("shorter")).toBeVisible()
  expect(screen.getByRole("button", { name: "Previous page" })).toBeDisabled()
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "1" } })
  expect(await screen.findByText("replacement")).toBeVisible()
  expect(screen.getByRole("combobox")).toHaveDisplayValue("main.one")
  expect(page.mock.calls).toEqual([[0, 0], [0, 1], [0, 0], [0, 0]].map(args => [...args, "", false]))
})

function serveCheckpoints(...versions: number[]) {
  const fetch = vi.fn(async () => {
    const bytes = new Uint8Array(12288)
    bytes[8192] = versions.shift()!
    return new Response(bytes, { status: 206, headers: {
      "Content-Range": "bytes 0-12287/45056", "Content-Length": String(bytes.length),
    } })
  })
  vi.stubGlobal("fetch", fetch)
  return fetch
}

it.each(["error", "success"])("discards a concurrent rewrite after query %s and retries once", async (outcome) => {
  const fetch = serveCheckpoints(1, 2, 2, 2)
  const page = vi.fn()
  if (outcome === "error") page.mockRejectedValueOnce(new Error())
  else page.mockResolvedValueOnce({ ...result, rows: [["stale"]] })
  page.mockResolvedValueOnce(result)
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  render(<DuckDBPreview source="/download?scope=project&file_root=selected" t={(key) => en[key]} />)
  expect(await screen.findByText("current")).toBeVisible()
  expect(screen.queryByText("stale")).toBeNull()
  const calls = vi.mocked(openDatabase).mock.calls
  expect(calls).toHaveLength(2)
  expect(calls[0][0]).not.toBe(calls[1][0])
  for (const [url, signal] of calls) {
    expect(signal.aborted).toBe(true)
    expect(String(url)).toContain("scope=project&file_root=selected")
    expect(fetch).toHaveBeenCalledWith(url, expect.objectContaining({
      mode: "same-origin", cache: "no-store", headers: { Range: "bytes=0-12287" },
    }))
  }
})

it("does not publish a catalog from a rewritten file", async () => {
  let releaseAfter!: () => void
  const heldAfter = new Promise<void>((resolve) => { releaseAfter = resolve })
  let reads = 0
  vi.stubGlobal("fetch", vi.fn(async () => {
    reads += 1
    if (reads === 2) await heldAfter
    const bytes = new Uint8Array(12288)
    bytes[8192] = reads === 1 ? 1 : 2
    return new Response(bytes, { status: 206, headers: {
      "Content-Range": "bytes 0-12287/45056", "Content-Length": String(bytes.length),
    } })
  }))
  const page = vi.fn().mockResolvedValue(result)
  vi.mocked(openDatabase)
    .mockResolvedValueOnce({ tables: [{ schema: "main", name: "stale" }], limited: false, page })
    .mockResolvedValueOnce({ tables, limited: false, page })
  render(<DuckDBPreview source="/download" t={(key) => en[key]} />)
  await vi.waitFor(() => expect(reads).toBe(2))
  expect(screen.queryByRole("combobox")).toBeNull()
  expect(screen.queryByRole("option", { name: "main.stale" })).toBeNull()
  releaseAfter()
  expect(await screen.findByText("current")).toBeVisible()
  expect(screen.getByRole("combobox")).toHaveDisplayValue("main.one")
})

it("bounds retries during writes and allows a later manual retry", async () => {
  serveCheckpoints(1, 2, 2, 3, 3, 3)
  const page = vi.fn().mockResolvedValue(result)
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  render(<DuckDBPreview source="/download" t={(key) => en[key]} />)
  expect(await screen.findByRole("alert")).toHaveTextContent(en["files.dbChanging"])
  expect(page).toHaveBeenCalledTimes(2)
  expect(screen.queryByText("current")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Retry" }))
  expect(await screen.findByText("current")).toBeVisible()
  expect(page).toHaveBeenCalledTimes(3)
})

it("cancels an ignored range without opening a worker", async () => {
  const response = new Response("full response")
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response))
  render(<DuckDBPreview source="/download" t={(key) => en[key]} />)
  expect(await screen.findByRole("alert")).toHaveTextContent(en["files.dbError"])
  expect(response.bodyUsed).toBe(true)
  expect(openDatabase).not.toHaveBeenCalled()
})

it("formats exact totals and keeps the applied SQL separate from edits while paging", async () => {
  const total = 9007199254740993n
  const page = vi.fn().mockResolvedValueOnce({ ...result, total, tableTotal: total })
    .mockResolvedValueOnce({ ...result, total: 2n, tableTotal: total, more: true })
    .mockResolvedValueOnce({ ...result, total: 2n, tableTotal: total })
  vi.mocked(openDatabase).mockResolvedValue({ tables, limited: false, page })
  render(<DuckDBPreview source={new Uint8Array(12)} t={(key, vars) => t("zh", key, vars)} />)
  expect(await screen.findByText(`第 1–1 行，共 ${total.toLocaleString()} 行`)).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "SQL" }))
  const editor = screen.getByRole("textbox", { name: "SQL 查询" })
  expect(editor).toHaveValue('SELECT * FROM "main"."one"')
  const sql = "WHERE note IS NOT NULL"
  fireEvent.change(editor, { target: { value: sql } })
  fireEvent.click(screen.getByRole("button", { name: "运行查询" }))
  expect(await screen.findByText("查询结果第 1–1 行，共 2 行")).toBeVisible()
  expect(screen.getByText(`所选表共 ${total.toLocaleString()} 行`)).toBeVisible()
  fireEvent.change(editor, { target: { value: "WHERE false" } })
  fireEvent.click(screen.getByRole("button", { name: "下一页" }))
  expect(await screen.findByText("查询结果第 2–2 行，共 2 行")).toBeVisible()
  expect(page).toHaveBeenLastCalledWith(0, 1, sql, false)
})

it("does not redirect a filter to a different table after replacement", async () => {
  const page = vi.fn().mockResolvedValue(result)
  const replacement = vi.fn().mockResolvedValue(result)
  vi.mocked(openDatabase).mockResolvedValueOnce({ tables, limited: false, page })
    .mockResolvedValue({ tables: tables.slice(1), limited: false, page: replacement })
  render(preview)
  fireEvent.click(await screen.findByRole("button", { name: "SQL" }))
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "WHERE note IS NULL" } })
  fireEvent.click(screen.getByRole("button", { name: "Run query" }))
  expect(await screen.findByRole("alert")).toHaveTextContent(en["files.dbMissingTable"])
  expect(screen.getByRole("button", { name: "NULL rates" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "Run query" })).toBeDisabled()
  expect(replacement).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Reset" }))
  expect(await screen.findByText("current")).toBeVisible()
  expect(replacement).toHaveBeenCalledWith(0, 0, "", false)
})
