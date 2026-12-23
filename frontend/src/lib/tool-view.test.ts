import { describe, expect, it } from "vitest"

import { toolPaths } from "./tool-paths"
import { execCommand, execPreview, summariseToolCall, toolRowSummary, viewTool } from "./tool-view"

describe("summariseToolCall", () => {
  it("shows the command, not the JSON envelope", () => {
    expect(summariseToolCall("exec", `{"command":"echo hi","cwd":"."}`)).toBe("echo hi")
    expect(summariseToolCall("exec", `{"command":"echo hi"}`)).not.toMatch(/[{"]/)
    expect(summariseToolCall("exec", `{"cwd":"."}`)).toBe("")
  })

  it("shows the search query, not the JSON envelope", () => {
    expect(summariseToolCall("web_search", `{"query":"alpha terms"}`)).toBe("alpha terms")
    expect(summariseToolCall("web_search", `{"query":"alpha terms"}`)).not.toContain("query")
  })

  it("joins a pattern with its path when both are present", () => {
    expect(summariseToolCall("grep", `{"pattern":"TODO","path":"src"}`)).toBe("TODO · src")
    expect(summariseToolCall("wait_agents", `{"timeout_s":60,"agent_ids":["a-1"]}`)).toBe("")
  })

  it("shows the names and values of graph read parameters", () => {
    expect(summariseToolCall("read_graph", '{"limit":30,"sources":true}')).toBe("limit=30 · sources=true")
    expect(summariseToolCall("read_graph", '{"kind_schema":"domain"}')).toBe('kind_schema="domain"')
    expect(summariseToolCall("read_graph", '{"todos":true,"status":"open","offset":0}')).toBe('todos=true · status="open" · offset=0')
    expect(summariseToolCall("read_graph", "{}")).toBe("{}")
  })

  it("falls back to flattened text when args are not JSON", () => {
    expect(summariseToolCall("exec", "echo hi")).toBe("echo hi")
  })

  it("names a skill merge by the keeper and the sources", () => {
    expect(
      summariseToolCall(
        "skill_manage",
        JSON.stringify({
          action: "merge",
          name: "a-procedure",
          sources: ["a-procedure-notes", "a-procedure-send"],
        }),
      ),
    ).toBe("merge · a-procedure · a-procedure-notes, a-procedure-send")
  })

  it("flattens a multiline command for the one-line summary", () => {
    expect(summariseToolCall("exec", JSON.stringify({ command: "echo hi\n&& ls" }))).toBe(
      "echo hi && ls",
    )
  })
})

describe("execCommand", () => {
  it("keeps newlines so expand can show the whole invocation", () => {
    expect(execCommand(JSON.stringify({ command: "cat <<END\nline\nEND", cwd: "." }))).toBe(
      "cat <<END\nline\nEND",
    )
  })

  it("is empty when there is no command", () => {
    expect(execCommand(`{"cwd":"."}`)).toBe("")
    expect(execCommand("")).toBe("")
  })
})

describe("viewTool", () => {
  it("keeps history SQL ahead of bound values and labels schema discovery for translation", () => {
    expect(summariseToolCall("query_history", JSON.stringify({ params: ["project-a"], sql: "SELECT id\nFROM threads" }))).toBe("SELECT id FROM threads")
    const schema = viewTool("query_history", "{}")
    expect(schema.summary).toBe("")
    expect(schema.summaryKey).toBe("tool.historySchema")
    expect(viewTool("query_history", '{"sql":"  "}').summaryKey).toBe("tool.historySchema")
  })

  it("shows a recoverable history refusal as failed while preserving the complete result", () => {
    const raw = JSON.stringify({ ok: false, context: { project_id: "project-a" }, error: { code: "query_failed", message: "Only read-only history queries are permitted" } })
    const view = viewTool("query_history", '{"sql":"DELETE FROM messages"}', raw)
    expect(view.failed).toBe(true)
    expect(view.error).toBe("Only read-only history queries are permitted")
    expect(view.body).toBe(raw)
    expect(toolRowSummary(view)).toBe("DELETE FROM messages · Only read-only history queries are permitted")
  })

  it("does not treat error wording inside a successful history row as a failed query", () => {
    const raw = JSON.stringify({ ok: true, columns: ["content"], rows: [["An earlier query failed: only read-only queries are permitted"]] })
    const view = viewTool("query_history", '{"sql":"SELECT content FROM messages"}', raw)
    expect(view.failed).toBe(false)
    expect(view.error).toBeUndefined()
    expect(view.body).toBe(raw)
  })

  it("surfaces a failed command in red-ready fields, not as pretty JSON", () => {
    const raw = JSON.stringify({
      exit_code: 127,
      stdout: "",
      stderr: "not found",
      failed: true,
      error: "exit status 127",
      full_command: "nope",
    })
    const view = viewTool("exec", `{"command":"nope"}`, raw)
    expect(view.summary).toBe("nope")
    expect(view.failed).toBe(true)
    expect(view.error).toBe("exit status 127")
    expect(view.body).toBe("not found")
    expect(view.body).not.toContain("full_command")
    expect(view.body).not.toContain("{")
  })

  it("shows stdout for a successful command", () => {
    const raw = JSON.stringify({ exit_code: 0, stdout: "ok\nline", stderr: "", failed: false })
    const view = viewTool("exec", `{"command":"echo ok"}`, raw)
    expect(view.failed).toBe(false)
    expect(view.body).toBe("ok\nline")
  })

  it("marks MCP protocol failures without guessing from successful text content", () => {
    const name = "mcp_local_lookup_012345abcdef"
    const failed = viewTool(name, '{"id":"record"}', JSON.stringify({
      isError: true, content: [{ type: "text", text: "Record unavailable" }],
    }))
    expect(failed.failed).toBe(true)
    expect(failed.error).toBe("Record unavailable")
    expect(failed.body).toBe("Record unavailable")
    const success = viewTool(name, "{}", JSON.stringify({
      content: [{ type: "text", text: "An earlier request failed" }], structuredContent: { count: 2 },
    }))
    expect(success.failed).toBe(false)
    expect(success.body).toContain("An earlier request failed")
    expect(success.body).toContain('"count": 2')
  })

  it("shows MCP connection failures and retains unfamiliar content blocks", () => {
    const failure = viewTool("mcp_local_lookup_012345abcdef", "{}", JSON.stringify({
      error: { code: "connection_failed", server_id: "local" },
    }))
    expect(failure.failed).toBe(true)
    expect(failure.error).toBe("connection failed")
    const raw = JSON.stringify({ content: [{ type: "resource_link", name: "Report", uri: "resource:report" }] })
    expect(viewTool("mcp_local_lookup_012345abcdef", "{}", raw).body).toContain("resource:report")
    expect(viewTool("unrelated", "{}", raw).body).toBe(raw)
    expect(viewTool("mcp_local_lookup_012345abcdef", "{}", "truncated receipt").body).toBe("truncated receipt")
  })

  it("lists search hits instead of dumping JSON", () => {
    const raw = JSON.stringify({
      message: "ok",
      results: [
        { title: "One", url: "https://example.invalid/one", summary: "first hit" },
        { title: "Two", url: "https://example.invalid/two" },
      ],
    })
    const view = viewTool("web_search", `{"query":"alpha terms"}`, raw)
    expect(view.hits).toHaveLength(2)
    expect(view.hits?.[0]).toEqual({
      title: "One",
      url: "https://example.invalid/one",
      snippet: "first hit",
    })
    expect(view.body).toBe("")
  })

  it("treats an error: prefix as a failed call", () => {
    const view = viewTool("web_fetch", `{"url":"https://example.invalid"}`, "error: timed out")
    expect(view.failed).toBe(true)
    expect(view.error).toBe("timed out")
  })

  it("shows a memory write as the action and the note, not the JSON", () => {
    expect(summariseToolCall("memory", `{"action":"add","content":"User prefers terse replies"}`)).toBe(
      "add · User prefers terse replies",
    )
    const view = viewTool(
      "memory",
      `{"action":"add","content":"User prefers terse replies"}`,
      JSON.stringify({ success: true, changed: true, usage: "24/2200", entries: ["User prefers terse replies"] }),
    )
    expect(view.failed).toBe(false)
    expect(view.body).toBe("")
    expect(view.diff).toMatchObject({ path: "MEMORY.md", added: 1, removed: 0 })
    expect(view.noticeKey).toBe("tool.memoryPreview")
  })

  it("flags a refused memory write and shows the attempted change", () => {
    const view = viewTool(
      "memory",
      `{"action":"add","content":"another"}`,
      JSON.stringify({
        success: false,
        error: "memory is at 30/30 characters",
        current_entries: ["the one that is already there"],
      }),
    )
    expect(view.failed).toBe(true)
    expect(view.error).toContain("30/30")
    expect(view.body).toBe("")
    expect(view.diff?.hunks[0].lines).toEqual([{ op: "add", text: "another" }])
    expect(view.noticeKey).toBe("tool.requestedChange")
  })

  it("shows a missing skill once, and lists the ones that exist", () => {
    const view = viewTool(
      "skill_view",
      `{"name":"absent"}`,
      JSON.stringify({
        success: false,
        error: 'no skill named "absent". skill_view only opens skills recorded in this project\'s memory',
        available: ["present"],
      }),
    )
    expect(view.failed).toBe(true)
    expect(view.error).toContain("absent")
    expect(view.body).toBe("present")
    expect(view.body).not.toContain("no skill named")
  })

  it("does not repeat a missing-skill error when nothing is recorded", () => {
    const view = viewTool(
      "skill_view",
      `{"name":"absent"}`,
      JSON.stringify({
        success: false,
        error: 'no skill named "absent". skill_view only opens skills recorded in this project\'s memory',
        available: [],
      }),
    )
    expect(view.failed).toBe(true)
    expect(view.error).toContain("absent")
    expect(view.body).toBe("")
  })
})

describe("toolRowSummary", () => {
  it("puts a memory refusal on the collapsed row, not just the note that did not land", () => {
    const view = viewTool(
      "memory",
      `{"action":"replace","content":"a longer status"}`,
      JSON.stringify({
        success: false,
        error: "memory is at 2200/2200 characters; this write exceeds the limit by 40. Do not retry the same write.",
        current_entries: ["the one that is already there"],
      }),
    )
    const row = toolRowSummary(view)
    expect(row).toContain("replace")
    expect(row).toContain("Do not retry")
    expect(row).toContain("2200/2200")
  })

  it("leaves a successful row as the action and the note", () => {
    const view = viewTool(
      "memory",
      `{"action":"add","content":"a durable fact"}`,
      JSON.stringify({ success: true, changed: true, usage: "14/2200", entries: ["a durable fact"] }),
    )
    expect(toolRowSummary(view)).toBe("add · a durable fact")
  })
})

describe("file change view", () => {
  it("shows a successful skill patch as a diff instead of repeating its name", () => {
    const view = viewTool("skill_manage", JSON.stringify({
      action: "patch", name: "release-checklist", old_text: "old step", new_text: "new step",
    }), JSON.stringify({ success: true, name: "release-checklist" }))
    expect(view).toMatchObject({
      summary: "patch · release-checklist", failed: false, body: "",
      diff: { path: "release-checklist", added: 1, removed: 1 },
    })
  })

  it("keeps the refusal alongside an attempted skill patch", () => {
    const view = viewTool("skill_manage", JSON.stringify({
      action: "patch", name: "release-checklist", old_text: "missing step", new_text: "new step",
    }), JSON.stringify({ success: false, error: "text not found" }))
    expect(view.failed).toBe(true)
    expect(view.error).toBe("text not found")
    expect(toolRowSummary(view)).toContain("text not found")
    expect(view.diff?.hunks[0].lines).toContainEqual({ op: "del", text: "missing step" })
  })

  it("puts the path on an edit summary and the plus/minus counts on the hunk, not the JSON envelope", () => {
    const view = viewTool(
      "edit",
      JSON.stringify({
        file_path: "pkg/alpha.go",
        search_block: "return 0",
        replace_block: "return 1",
      }),
      "ok: replaced block in pkg/alpha.go",
    )
    expect(view.summary).toBe("pkg/alpha.go")
    expect(view.summary).not.toMatch(/\+1/)
    expect(view.summary).not.toContain("search_block")
    expect(view.summary).not.toContain("{")
    expect(toolRowSummary(view)).toBe("pkg/alpha.go")
    expect(view.diff?.added).toBe(1)
    expect(view.diff?.removed).toBe(1)
    expect(view.body).toBe("")
  })

  it("counts only a deletion when replace_block is empty", () => {
    const view = viewTool(
      "edit",
      JSON.stringify({
        file_path: "notes.txt",
        search_block: "beta\n",
        replace_block: "",
      }),
      "ok: replaced block in notes.txt",
    )
    expect(view.summary).toBe("notes.txt")
    expect(view.diff?.added).toBe(0)
    expect(view.diff?.removed).toBe(1)
  })

  it("puts the write path on the summary and the added-line count on the hunk, not the status sentence", () => {
    const view = viewTool(
      "write",
      JSON.stringify({
        file_path: "pkg/alpha.go",
        content: "package alpha\nfunc Alpha() {}\n",
      }),
      "Updated file /resolved/pkg/alpha.go (32 bytes)",
    )
    expect(view.summary).toBe("pkg/alpha.go")
    expect(view.summary).not.toContain("content")
    expect(view.summary).not.toContain("{")
    expect(toolRowSummary(view)).toBe("pkg/alpha.go")
    expect(view.diff?.added).toBe(2)
    expect(view.body).toBe("")
  })

  it("does not advertise +0 on an empty write, but still attaches the hunk", () => {
    const view = viewTool(
      "write",
      JSON.stringify({ file_path: "pkg/alpha.go", content: "" }),
      "Updated file /resolved/pkg/alpha.go (0 bytes)",
    )
    expect(view.summary).toBe("pkg/alpha.go")
    expect(view.summary).not.toMatch(/\+0/)
    expect(view.diff?.added).toBe(0)
    expect(view.diff?.hunks[0].lines).toEqual([])
  })

  it("attaches the hunk while the call is still pending", () => {
    const view = viewTool(
      "edit",
      JSON.stringify({
        file_path: "pkg/alpha.go",
        search_block: "return 0",
        replace_block: "return 1",
      }),
    )
    expect(view.diff?.added).toBe(1)
    expect(view.body).toBe("")
  })
})

describe("execPreview", () => {
  it.each([
    ['cd "/tmp/task root" && make check', "make check", undefined],
    ["cd -- '/tmp/task root/nested dir' && make check", "make check", "./nested dir"],
    ["cd ./nested && make check", "make check", "./nested"],
    ["cd nested && make check", "make check", "nested"],
    ["cd /tmp/task-other && make check", "make check", "/tmp/task-other"],
    ['cd "$HOME" && make check', 'cd "$HOME" && make check', undefined],
    ["cd - && make check", "cd - && make check", undefined],
    ["cd /tmp/task && # comment", "cd /tmp/task && # comment", undefined],
    ["cd /tmp/task || make check", "cd /tmp/task || make check", undefined],
  ])("previews %s", (command, action, directory) => {
    expect(execPreview(command, "{}", toolPaths("/tmp/task root"))).toEqual({ command: action, directory })
  })

  it("retains a relative cd when the call has a separate working directory", () => {
    expect(execPreview("cd ./nested && make check", '{"cwd":"frontend"}', toolPaths("/tmp/task"))).toEqual({
      command: "cd ./nested && make check", directory: "frontend",
    })
  })

  it("keeps POSIX backslashes literal and recognizes Windows separators", () => {
    expect(execPreview("pwd", JSON.stringify({ cwd: "/tmp/task\\nested" }), toolPaths("/tmp/task")).directory)
      .toBe("/tmp/task\\nested")
    expect(execPreview("pwd", JSON.stringify({ cwd: "C:\\task/nested" }), toolPaths("C:\\task")).directory)
      .toBe("./nested")
  })

  it("shows the explicit cwd after the command", () => {
    expect(execPreview("make check", '{"cwd":"frontend"}', toolPaths("/tmp/task"))).toEqual({
      command: "make check", directory: "frontend",
    })
  })
})

it("keeps retired wording and continuation tokens out of topic summaries", () => {
  for (const args of ['{"query":"old wording"}', '{"cursor":"private"}', '{"query":"incomplete']) {
    const current = '{"success":true,"items":[{"text":"new wording"}]}'
    expect(viewTool("read_project_topic", args, current)).toMatchObject({ summary: "", failed: false, body: current })
    expect(viewTool("read_project_topic", args, '{"success":false,"error":"changed"}')).toMatchObject({ summary: "", failed: true, error: "changed" })
  }
})

describe("workspace paths in compact previews", () => {
  const project = "/tmp/build [x]+"
  const task = project + "/tasks/current"

  it("shortens every embedded task or project root, including assignments and quoted arguments", () => {
    const command = `OUT="${task}/results" && cp '${project}/src/module.ts' "${task}/work"`
    expect(execPreview(command, JSON.stringify({ cwd: project + "/src" }), toolPaths(task, project))).toEqual({
      command: `OUT="./results" && cp '@/src/module.ts' "./work"`,
      directory: "@/src",
    })
  })

  it("keeps siblings, unrelated path components, URLs and relative paths", () => {
    const command = "cat /tmp/box-old/a /other/tmp/box/b https://host/tmp/box/c ./tmp/box/d"
    expect(execPreview(command, "{}", toolPaths("/tmp/box")).command).toBe(command)
  })

  it("handles Windows separators without treating POSIX backslashes as separators", () => {
    expect(execPreview('type "C:/dev/app/file" "C:\\dev\\app\\other"', "{}", toolPaths("C:\\dev\\app")).command)
      .toBe('type "./file" "./other"')
    expect(execPreview("echo /app\\file /app/file", "{}", toolPaths("/app")).command).toBe("echo /app\\file ./file")
  })
})

it("shortens file fields without changing the diff, search pattern or unrelated text", () => {
  const paths = toolPaths("/project/task/", "/project")
  const file_path = "/project/task/work/src/entry.ts"
  const args = JSON.stringify({ file_path, content: "export {}" })
  const view = viewTool("write", args, "ok", false, paths)
  expect(view.summary).toBe("./work/src/entry.ts")
  expect(view.diff?.path).toBe(file_path)
  expect(summariseToolCall("read", args, paths)).toBe("./work/src/entry.ts")
  expect(summariseToolCall("ls", '{"path":"/project/task-old"}', paths)).toBe("@/task-old")
  expect(summariseToolCall("grep", '{"path":"/project/src","pattern":"/project/"}', paths)).toBe("/project/ · @/src")
  expect(summariseToolCall("web_search", '{"query":"/project/src"}', paths)).toBe("/project/src")
  expect(summariseToolCall("read", args, toolPaths())).toBe(file_path)
  expect(summariseToolCall("read", args, toolPaths("/project", "/project"))).toBe("./task/work/src/entry.ts")
})
