import { expect, it } from "vitest"
import { defaultSQL, nullRate, querySource } from "./duckdb-sql"

it("quotes table identifiers and passes the whole statement as a single string", () => {
  const table = { schema: "a.b", name: 'a"b' }
  expect(defaultSQL(table)).toBe('SELECT * FROM "a.b"."a""b"')
  expect(querySource(table, "where note = 'a;b'")).toBe(`query('SELECT * FROM "a.b"."a""b" where note = ''a;b''')`)
  expect(querySource(table, "SELECT 'x'; SELECT 2")).toBe("query('SELECT ''x''; SELECT 2')")
  expect(() => querySource(table, "SELECT 1\0")).toThrow()
})

it("distinguishes empty results, rounded rates and exact endpoints", () => {
  expect(nullRate(0n, 0n)).toBe("—")
  expect(nullRate(0n, 1n)).toBe("0%")
  expect(nullRate(2n, 3n)).toBe("66.67%")
  expect(nullRate(1n, 20000n)).toBe("0.01%")
  expect(nullRate(1n, 9007199254740993n)).toBe("<0.01%")
  expect(nullRate(9007199254740992n, 9007199254740993n)).toBe(">99.99%")
  expect(nullRate(2n, 2n)).toBe("100%")
})
