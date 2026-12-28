import { readFileSync } from "node:fs"
import { describe, expect, it } from "vitest"

import {
  clearSlashCommand,
  commandNeedsArgument,
  compactHint,
  completeSlashCommand,
  contextHint,
  filterSlashCommands,
  nextSlashIndex,
  normalizeSlashPrefix,
  parseSlashSubmit,
  slashAwaitingArg,
  slashDraft,
  slashSubmitReady,
  SLASH_COMMANDS,
  withSlashHints,
} from "./slash"

describe("slashDraft", () => {
  it("opens on a slash token at the caret, including after existing text", () => {
    expect(slashDraft("")).toBeNull()
    expect(slashDraft("hello")).toBeNull()
    expect(slashDraft("/")).toEqual({ query: "", start: 0, end: 1, afterText: false })
    expect(slashDraft("/go")).toEqual({ query: "go", start: 0, end: 3, afterText: false })
    expect(slashDraft("/goal")).toEqual({ query: "goal", start: 0, end: 5, afterText: false })
    expect(slashDraft("/goal ")).toBeNull()
    expect(slashDraft("hello /")).toEqual({ query: "", start: 6, end: 7, afterText: true })
    expect(slashDraft("hello /go")).toEqual({ query: "go", start: 6, end: 9, afterText: true })
    expect(slashDraft(" /goal")).toEqual({ query: "goal", start: 1, end: 6, afterText: false })
    expect(slashDraft("字/")).toEqual({ query: "", start: 1, end: 2, afterText: true })
    expect(slashDraft("foo/bar")).toBeNull()
    expect(slashDraft("https://")).toBeNull()
  })

  it("opens from the IME punctuation the Slash key emits in CJK mode", () => {
    expect(slashDraft("、")).toEqual({ query: "", start: 0, end: 1, afterText: false })
    expect(slashDraft("、go")).toEqual({ query: "go", start: 0, end: 3, afterText: false })
    expect(slashDraft("／")).toEqual({ query: "", start: 0, end: 1, afterText: false })
    expect(slashDraft("字、")).toEqual({ query: "", start: 1, end: 2, afterText: true })
  })

  it("closes once a known command already has its argument, even without a space", () => {
    expect(slashDraft("/goalkeep")).toEqual({ query: "goalkeep", start: 0, end: 9, afterText: false })
    expect(slashDraft("/goal持续推进")).toBeNull()
    expect(slashDraft("／goal持续推进")).toBeNull()
    expect(slashDraft("、goal持续推进")).toBeNull()
    expect(slashDraft("hello /goal持续推进")).toBeNull()
  })
})

describe("normalizeSlashPrefix", () => {
  it("rewrites IME slash runes so the box shows the catalog prefix", () => {
    expect(normalizeSlashPrefix("")).toBe("")
    expect(normalizeSlashPrefix("/go")).toBe("/go")
    expect(normalizeSlashPrefix("、")).toBe("/")
    expect(normalizeSlashPrefix("、go")).toBe("/go")
    expect(normalizeSlashPrefix("／goal")).toBe("/goal")
    expect(normalizeSlashPrefix("hello")).toBe("hello")
    expect(normalizeSlashPrefix("hello 、")).toBe("hello /")
    expect(normalizeSlashPrefix("字、")).toBe("字/")
  })
})

describe("slash menu after other text", () => {
  // The engine reads /plan only at the start; offering it after text would
  // complete into a line that is sent as an ordinary message.
  it("offers only the commands that act there", () => {
    const draft = slashDraft("hello /")
    expect(draft?.afterText).toBe(true)
    expect(filterSlashCommands(draft?.query ?? "", SLASH_COMMANDS, draft?.afterText).map((c) => c.id)).toEqual(["goal", "compact"])
    expect(filterSlashCommands("pl", SLASH_COMMANDS, true)).toEqual([])
    expect(slashDraft("  /")?.afterText).toBe(false)
    expect(filterSlashCommands("", SLASH_COMMANDS, false).map((c) => c.id)).toEqual(["goal", "plan", "image", "ocr", "compact"])
  })
})

describe("completeSlashCommand", () => {
  it("replaces the in-progress token with /name and a trailing space", () => {
    expect(completeSlashCommand("/", { start: 0, end: 1 }, "goal")).toBe("/goal ")
    expect(completeSlashCommand("/go", { start: 0, end: 3 }, "goal")).toBe(
      "/goal ",
    )
    expect(completeSlashCommand("hello /", { start: 6, end: 7 }, "plan")).toBe(
      "hello /plan ",
    )
  })
})

describe("clearSlashCommand", () => {
  it("drops the slash token and keeps the preceding text", () => {
    expect(clearSlashCommand("/goal ")).toBe("")
    expect(clearSlashCommand("hello /goal ")).toBe("hello")
    expect(clearSlashCommand("keep going")).toBe("keep going")
  })
})

describe("slashAwaitingArg", () => {
  it("is the command id only while the argument is still missing", () => {
    expect(slashAwaitingArg("/goal")).toBe("goal")
    expect(slashAwaitingArg("/goal ")).toBe("goal")
    expect(slashAwaitingArg("/plan")).toBe("plan")
    expect(slashAwaitingArg("/goal keep going")).toBeNull()
    expect(slashAwaitingArg("/compact")).toBeNull()
    expect(slashAwaitingArg("/")).toBeNull()
  })
})

describe("slashSubmitReady", () => {
  it("is true for compact immediately and for goal/plan once they have an argument", () => {
    expect(slashSubmitReady("/compact")).toBe(true)
    expect(slashSubmitReady("/goal")).toBe(false)
    expect(slashSubmitReady("/goal ")).toBe(false)
    expect(slashSubmitReady("/goal keep going")).toBe(true)
    expect(slashSubmitReady("/plan inspect")).toBe(true)
    expect(slashSubmitReady("hello")).toBe(false)
  })
})

describe("filterSlashCommands", () => {
  it("lists every command for a bare slash", () => {
    const names = filterSlashCommands("").map((c) => c.name)
    expect(names).toEqual(["goal", "plan", "image", "ocr", "compact"])
  })

  it("filters by prefix without requiring a particular sample task", () => {
    expect(filterSlashCommands("goa").map((c) => c.id)).toEqual(["goal"])
    expect(filterSlashCommands("pla").map((c) => c.id)).toEqual(["plan"])
    expect(filterSlashCommands("comp").map((c) => c.id)).toEqual(["compact"])
    expect(filterSlashCommands("nope")).toEqual([])
  })
})

describe("parseSlashSubmit", () => {
  it("reads a command name and optional argument", () => {
    expect(parseSlashSubmit("/compact")).toEqual({ id: "compact", arg: "" })
    expect(parseSlashSubmit("  /compact  ")).toEqual({ id: "compact", arg: "" })
    expect(parseSlashSubmit("/goal")).toEqual({ id: "goal", arg: "" })
    expect(parseSlashSubmit("/plan")).toEqual({ id: "plan", arg: "" })
    expect(parseSlashSubmit("/plan keep going")).toEqual({
      id: "plan",
      arg: "keep going",
    })
    expect(parseSlashSubmit("/goal keep going")).toEqual({
      id: "goal",
      arg: "keep going",
    })
    expect(parseSlashSubmit("/GOAL Keep going")).toEqual({
      id: "goal",
      arg: "Keep going",
    })
    expect(parseSlashSubmit("/plan inspect then change")).toEqual({
      id: "plan",
      arg: "inspect then change",
    })
    expect(parseSlashSubmit("/nope")).toBeNull()
    expect(parseSlashSubmit("goal")).toBeNull()
  })

  it("still reads the command when the objective is glued on without a space", () => {
    expect(parseSlashSubmit("/goal持续推进")).toEqual({
      id: "goal",
      arg: "持续推进",
    })
    expect(parseSlashSubmit("/GOAL持续推进")).toEqual({
      id: "goal",
      arg: "持续推进",
    })
    expect(parseSlashSubmit("／goal keep going")).toEqual({
      id: "goal",
      arg: "keep going",
    })
    expect(parseSlashSubmit("、goal keep going")).toEqual({
      id: "goal",
      arg: "keep going",
    })
    expect(parseSlashSubmit("hello /goal keep going")).toBeNull()
    expect(parseSlashSubmit("see foo/bar")).toBeNull()
    expect(parseSlashSubmit("/goals")).toBeNull()
    expect(parseSlashSubmit("/compacted")).toBeNull()
  })
})

describe("trailing goal commands", () => {
  const cases = JSON.parse(readFileSync("../internal/slash/testdata/trailing-goal.json", "utf8")) as { text: string; objective?: string }[]
  it.each(cases)("parses the shared task/literal fixture: $text", ({ text, objective }) => {
    expect(parseSlashSubmit(text)).toEqual(objective ? { id: "goal", arg: objective } : null)
    expect(slashAwaitingArg(text)).toBeNull()
    if (objective) expect(slashSubmitReady(text)).toBe(true)
    else { const draft = slashDraft(text); expect(draft ? filterSlashCommands(draft.query) : []).toEqual([]) }
  })

  // A token after other text used to act on only the words after it: the
  // desktop set that goal, entered plan mode or compacted and dropped the
  // rest, while the engine reads the same line from the phone as a message.
  it("keeps an empty goal waiting and reads a command token after other text as prose", () => {
    expect(parseSlashSubmit(" /goal \n")).toEqual({ id: "goal", arg: "" })
    expect(slashAwaitingArg(" /goal \n")).toBe("goal")
    expect(parseSlashSubmit("/goal 检查当前状态")).toEqual({ id: "goal", arg: "检查当前状态" })
    for (const text of ["before /goal after", "before /plan after", "before /compact", "before /compact after", "before /plan "]) {
      expect(parseSlashSubmit(text)).toBeNull()
      expect(slashAwaitingArg(text)).toBeNull()
    }
  })

  const shared = JSON.parse(readFileSync("../internal/slash/testdata/submit-commands.json", "utf8")) as { text: string; command?: string; arg?: string }[]
  it.each(shared)("submits what the engine reads: $text", ({ text, command, arg }) => {
    expect(parseSlashSubmit(text)).toEqual(command ? { id: command, arg } : null)
  })

  it("keeps a leading command in charge when its argument contains a goal token", () => {
    expect(parseSlashSubmit("/goal Inspect the operation /goal")).toEqual({ id: "goal", arg: "Inspect the operation /goal" })
    expect(parseSlashSubmit("/plan Inspect the operation /goal")).toEqual({ id: "plan", arg: "Inspect the operation /goal" })
    expect(parseSlashSubmit("/goal /tmp/assigned")).toEqual({ id: "goal", arg: "/tmp/assigned" })
  })

  it.each(["Inspect /tmp/中文/goal", "Inspect ./中文/goal", "Inspect C:\\中文/goal"])("keeps a command-like path as an ordinary message: %s", (text) => {
    expect(parseSlashSubmit(text)).toBeNull()
    expect(slashDraft(text)).toBeNull()
  })
})

describe("contextHint", () => {
  it("is a percentage of the configured budget", () => {
    expect(contextHint(40_000, 80_000)).toBe("50% full")
    expect(contextHint(0, 80_000)).toBe("0% full")
    expect(contextHint(100, 0)).toBeUndefined()
  })
})

describe("withSlashHints", () => {
  it("attaches a live hint without inventing commands", () => {
    const [compact] = withSlashHints(SLASH_COMMANDS, {
      compact: "12% full",
    }).filter((c) => c.id === "compact")
    expect(compact.hint).toBe("12% full")
    expect(SLASH_COMMANDS.find((c) => c.id === "compact")?.hint).toBeUndefined()
  })
})

describe("compactHint", () => {
  it("prefers the token window, then the char budget", () => {
    expect(compactHint(40, 80, 1, 100)).toBe("50% full")
    expect(compactHint(0, 0, 20, 80)).toBe("25% full")
    expect(compactHint(0, 0, 0, 0)).toBeUndefined()
    expect(compactHint(0, 80, 0, 100)).toBeUndefined()
    expect(compactHint(0, 0, 0, 80)).toBeUndefined()
  })
})

describe("commandNeedsArgument", () => {
  it("goal and plan wait for more text", () => {
    expect(commandNeedsArgument("goal")).toBe(true)
    expect(commandNeedsArgument("plan")).toBe(true)
    expect(commandNeedsArgument("compact")).toBe(false)
  })
})

describe("nextSlashIndex", () => {
  it("clamps to the visible rows", () => {
    expect(nextSlashIndex(0, 2, 1)).toBe(1)
    expect(nextSlashIndex(1, 2, 1)).toBe(1)
    expect(nextSlashIndex(0, 2, -1)).toBe(0)
    expect(nextSlashIndex(3, 0, 1)).toBe(0)
  })
})
