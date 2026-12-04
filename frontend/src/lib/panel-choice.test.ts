import { describe, expect, it } from "vitest"

import { choosePanel, panelOpenFor, settlePanel } from "./panel-choice"

describe("side panel choice", () => {
  it("follows the automatic state until someone picks one", () => {
    expect(panelOpenFor(null, "a", true)).toBe(true)
    expect(panelOpenFor(null, "a", false)).toBe(false)
  })

  it("keeps a hand-picked state inside the conversation it was picked in", () => {
    expect(panelOpenFor(choosePanel("a", false), "a", true)).toBe(false)
    expect(panelOpenFor(choosePanel("a", true), "a", false)).toBe(true)
  })

  // Closing the panel once used to hide it in every conversation opened later,
  // including ones with running agents the panel exists to show.
  it("returns to the automatic state in another conversation", () => {
    expect(panelOpenFor(choosePanel("a", false), "b", true)).toBe(true)
    expect(panelOpenFor(choosePanel("a", true), "b", false)).toBe(false)
  })

  it("treats the fresh, unsaved conversation as its own conversation", () => {
    expect(panelOpenFor(choosePanel(undefined, false), undefined, true)).toBe(false)
    expect(panelOpenFor(choosePanel(undefined, false), "a", true)).toBe(true)
  })

  // ⌘\ pressed while ⌘N is still creating the thread used to be filed under
  // the previous conversation, so the panel folded again once the new id
  // arrived.
  it("holds a pick made during creation and files it under the new conversation", () => {
    const pending = choosePanel("old", true, true)
    expect(panelOpenFor(pending, "old", false)).toBe(true)
    expect(panelOpenFor(pending, "new", false)).toBe(true)
    const settled = settlePanel(pending, "new")
    expect(settled).toEqual({ thread: "new", open: true })
    expect(panelOpenFor(settled, "new", false)).toBe(true)
    expect(panelOpenFor(settled, "other", false)).toBe(false)
  })

  it("leaves a settled pick and no pick alone", () => {
    const picked = choosePanel("a", false)
    expect(settlePanel(picked, "b")).toBe(picked)
    expect(settlePanel(null, "b")).toBeNull()
  })
})
