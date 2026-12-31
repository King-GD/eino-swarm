import { describe, expect, it } from "vitest"

import { thoughtExpanded } from "./thought-scroll"

describe("thought disclosure", () => {
  // The chevron has to work while tokens are still arriving. Defaulting
  // open is fine; OR-ing streaming on top of the click is what made the
  // button a no-op.
  it("lets the reader hide a live thought", () => {
    expect(thoughtExpanded(true, null)).toBe(true)
    expect(thoughtExpanded(true, false)).toBe(false)
    expect(thoughtExpanded(true, true)).toBe(true)
  })

  it("stays closed after it finishes unless the reader opens it", () => {
    expect(thoughtExpanded(false, null)).toBe(false)
    expect(thoughtExpanded(false, true)).toBe(true)
    expect(thoughtExpanded(false, false)).toBe(false)
  })

  it("holds a thought open while the reader is actively reading, unless explicitly collapsed", () => {
    expect(thoughtExpanded(false, null, true)).toBe(true)
    expect(thoughtExpanded(false, false, true)).toBe(false)
    expect(thoughtExpanded(true, false, true)).toBe(false)
  })
})
