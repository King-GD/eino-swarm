import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { openDatabase, type DatabasePage } from "../../lib/documents/duckdb"
import { en } from "../../lib/messages-en"
import { DuckDBPreview } from "./duckdb-preview"

vi.mock("../../lib/documents/duckdb", () => ({ openDatabase: vi.fn() }))

const result: DatabasePage = {
  columns: [{ name: "note", type: "VARCHAR" }], rows: [["current"]], previous: 0, more: false, wide: false,
}
const tables = ["one", "two"].map((name) => ({ schema: "main", name }))
const preview = <DuckDBPreview source="/download" t={(key) => en[key]} />

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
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
