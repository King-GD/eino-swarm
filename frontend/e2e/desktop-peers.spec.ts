import { readFile } from "node:fs/promises"
import { createServer, request } from "node:http"
import type { AddressInfo } from "node:net"
import { expect, test } from "@playwright/test"

const peerTest = test.extend<{ peerOrigin: { url: string; downloads: URLSearchParams[] } }>({
  peerOrigin: async ({ baseURL }, use) => {
    const downloads: URLSearchParams[] = []
    const server = createServer((req, res) => {
      const url = new URL(req.url ?? "/", baseURL)
      // Chromium downloads from an anchor bypass page.route. Serve the file on
      // a real loopback response while forwarding the application from its
      // normal Playwright server.
      if (req.method === "GET" && url.pathname === "/api/peers/device-b/file") {
        downloads.push(url.searchParams)
        res.writeHead(200, {
          "Content-Disposition": 'attachment; filename="report.txt"',
          "Content-Type": "application/octet-stream",
        })
        res.end("hello")
        return
      }
      const upstream = request(url, { method: req.method, headers: req.headers }, (reply) => {
        res.writeHead(reply.statusCode ?? 502, reply.headers)
        reply.pipe(res)
      })
      upstream.on("error", () => res.destroy())
      res.on("close", () => upstream.destroy())
      req.pipe(upstream)
    })
    await new Promise<void>((resolve, reject) => {
      server.once("error", reject)
      server.listen(0, "127.0.0.1", resolve)
    })
    try {
      await use({ url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/`, downloads })
    } finally {
      await new Promise<void>((resolve, reject) => {
        server.close((err) => err ? reject(err) : resolve())
        server.closeAllConnections()
      })
    }
  },
})

peerTest("browses archived work, transfers a file and confirms delegation to the selected computer", async ({ page, peerOrigin }) => {
  const calls: { op: string; payload: Record<string, unknown>; confirmed?: boolean }[] = []
  let enabled = false
  const sentBytes: string[] = []
  const publicRoster = () => ({
    enabled, online: enabled, state: enabled ? "online" : "disabled",
    devices: enabled ? [
      { id: "device-b", name: "Studio", online: true, pub: "key-b" },
      { id: "device-c", name: "Travel", online: false, pub: "key-c" },
    ] : [],
  })
  await page.route("**/api/peers", (route) => route.fulfill({ json: publicRoster() }))
  await page.route("**/api/peers/settings", (route) => {
    expect(route.request().method()).toBe("PUT")
    enabled = route.request().postDataJSON().enabled
    return route.fulfill({ json: publicRoster() })
  })
  await page.route("**/api/peers/device-b/command", (route) => {
    const call = route.request().postDataJSON() as (typeof calls)[number]
    calls.push(call)
    switch (call.op) {
      case "projects": return route.fulfill({ json: call.payload.cursor
        ? { projects: [{ id: "proj", name: "Shared project" }] }
        : { projects: [{ id: "initial", name: "First project" }], next_cursor: "initial" } })
      case "tasks": return route.fulfill({ json: { tasks: [{ id: "task-1", title: "Research notes", archived: true, status: "done" }] } })
      case "history": return route.fulfill({ json: call.payload.before
        ? { events: [{ seq: 5, kind: "user_message", text: "Previous question" }] }
        : call.payload.seq
          ? { events: [{ event_id: 109, seq: 9, kind: "agent_message", text: " with evidence", content_bytes: 29 }] }
          : { events: [{ event_id: 109, seq: 9, kind: "agent_message", text: "Archived result", content_bytes: 29, next_offset: 15 }], next_before: 9 } })
      case "files": return route.fulfill({ json: { files: call.payload.scope === "task"
        ? [{ name: "report.txt", path: "results/report.txt", size: 5 }] : [] } })
      case "message": return route.fulfill({ json: { id: call.payload.id, status: "stored" } })
      case "delegate": return calls.filter((row) => row.op === "delegate").length === 1
        ? route.fulfill({ status: 503, json: { error: "The target is restoring" } })
        : route.fulfill({ json: { id: call.payload.id, status: "accepted" } })
      case "delegation": return route.fulfill({ json: calls.filter((row) => row.op === "delegate").length === 1
        ? { id: call.payload.id, status: "pending" }
        : { id: call.payload.id, status: "completed", result: "Artifact verified" } })
      default: return route.fulfill({ status: 400, json: { error: "Unknown fixture operation" } })
    }
  })
  await page.route("**/api/peers/device-b/file**", (route) => {
    if (route.request().method() !== "POST") return route.continue()
    const body = route.request().postDataBuffer()?.toString() ?? ""
    sentBytes.push(body)
    if (body.includes('filename="task-input.txt"')) {
      return route.fulfill({ json: { files: [{
        id: "attachment-id", name: "task-input.txt", path: "shared/task-input.txt", sha256: "attachment-sha",
        size: 5, offset: 5, done: true,
      }] } })
    }
    return route.fulfill({ json: { files: [{ name: "local.txt", path: "local.txt", size: 4 }] } })
  })
  await page.route("**/api/peers/inbox", (route) => route.fulfill({ json: {
    files: [{ name: "review.txt", path: "review.txt", size: 10 }],
    messages: [{ id: "note-1", source_device: "device-b", text: "A note from Studio" }],
  } }))

  await page.goto(peerOrigin.url)
  const trigger = page.getByRole("button", { name: "Other devices" })
  await trigger.focus()
  await page.keyboard.press("Enter")
  const dialog = page.getByRole("dialog", { name: "Other devices" })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByText("Enable collaboration on this computer to get started.")).toBeVisible()
  await dialog.getByRole("button", { name: "Enable collaboration" }).click()
  await expect(dialog.getByRole("button", { name: "Travel Offline" })).toBeDisabled()
  await dialog.getByRole("button", { name: "Studio Online" }).click()
  await dialog.getByRole("button", { name: "Load more projects" }).click()
  await dialog.getByLabel("Projects").selectOption("proj")
  await dialog.getByLabel("Archive status").selectOption("archived")
  await dialog.getByLabel("Execution status").selectOption("done")
  await dialog.getByRole("searchbox", { name: "Search tasks" }).fill("Research")
  await dialog.getByRole("button", { name: "Search", exact: true }).click()
  await dialog.getByRole("button", { name: "Research notes Completed Archived" }).click()
  expect(calls.filter((call) => call.op === "tasks").at(-1)?.payload).toMatchObject({
    query: "Research", project_id: "proj", archive: "archived", status: "done",
  })
  await expect(dialog.getByText("Archived result")).toBeVisible()
  await dialog.getByRole("button", { name: "Load earlier messages" }).click()
  await expect(dialog.getByRole("region", { name: "History" }).locator("li")).toHaveText([
    /Previous question/, /Archived result/,
  ])
  await dialog.getByRole("button", { name: "Read more" }).click()
  await expect(dialog.getByText("Archived result with evidence")).toBeVisible()
  expect(calls.find((call) => call.op === "history" && call.payload.seq)?.payload).toMatchObject({
    thread_id: "task-1", seq: 9, event_id: 109, offset: 15,
  })

  expect(calls.filter((call) => call.op === "files")).toHaveLength(0)
  await dialog.getByRole("button", { name: "Files", exact: true }).click()
  const downloadEvent = page.waitForEvent("download")
  await dialog.getByRole("link", { name: "Download report.txt" }).click()
  const download = await downloadEvent
  expect(download.suggestedFilename()).toBe("report.txt")
  expect(await download.failure()).toBeNull()
  expect(await readFile(await download.path(), "utf8")).toBe("hello")
  expect(peerOrigin.downloads.map((params) => Object.fromEntries(params))).toEqual([{
    scope: "task", thread_id: "task-1", path: "results/report.txt",
  }])

  await dialog.getByRole("button", { name: "Send files" }).click()
  await dialog.getByLabel("Choose files").setInputFiles({ name: "local.txt", mimeType: "text/plain", buffer: Buffer.from("ping") })
  await dialog.getByRole("button", { name: "Send", exact: true }).click()
  await expect(dialog.getByText("Files received by Studio: 1")).toBeVisible()
  expect(sentBytes[0]).toContain("ping")

  await dialog.getByRole("button", { name: "Send a message" }).click()
  await dialog.getByLabel("Message", { exact: true }).fill("Check the report")
  await dialog.getByRole("button", { name: "Send", exact: true }).click()
  await expect(dialog.getByText("Message stored on Studio.")).toBeVisible()
  expect(calls.find((call) => call.op === "message")?.payload).toMatchObject({
    thread_id: "task-1", text: "Check the report",
  })

  await dialog.getByRole("button", { name: "Delegate a task" }).click()
  await dialog.getByLabel("Task title").fill("Verify report")
  await dialog.getByLabel("Instructions").fill("Verify the artifact against the source")
  await dialog.getByLabel("Attach files").setInputFiles({ name: "task-input.txt", mimeType: "text/plain", buffer: Buffer.from("scope") })
  await dialog.getByRole("button", { name: "Review delegation" }).click()
  await expect(dialog.getByRole("region", { name: "Review delegation" })).toContainText("Verify the artifact against the source")
  await expect(dialog.getByRole("region", { name: "Review delegation" })).toContainText("task-input.txt")
  expect(calls.filter((call) => call.op === "delegate")).toHaveLength(0)
  expect(sentBytes).toHaveLength(1)
  await dialog.getByRole("button", { name: "Confirm and delegate" }).click()
  await expect(dialog.getByRole("alert")).toHaveText("The target is restoring")
  await dialog.getByRole("button", { name: "Check status" }).click()
  await expect(dialog.getByRole("region", { name: "Delegation status" })).toContainText("Pending")
  await dialog.getByRole("button", { name: "Confirm and delegate" }).click()
  await expect(dialog.getByRole("region", { name: "Delegation status" })).toContainText("Accepted")
  const delegation = calls.find((call) => call.op === "delegate")
  expect(delegation).toMatchObject({ confirmed: true, payload: {
    title: "Verify report", text: "Verify the artifact against the source", project_id: "proj",
    attachments: [{ id: "attachment-id", path: "shared/task-input.txt", sha256: "attachment-sha" }],
  } })
  expect(sentBytes[1]).toContain("scope")
  expect(sentBytes).toHaveLength(2)
  expect(calls.filter((call) => call.op === "delegate").at(-1)).toEqual(delegation)
  await dialog.getByRole("button", { name: "Check status" }).click()
  await expect(dialog.getByRole("region", { name: "Delegation status" })).toContainText("Artifact verified")
  expect(calls.find((call) => call.op === "delegation")?.payload.id).toBe(delegation?.payload.id)
  await dialog.getByRole("button", { name: "Received", exact: true }).click()
  await expect(dialog.getByText("A note from Studio")).toBeVisible()
  await expect(dialog.getByRole("link", { name: "Download review.txt" })).toHaveAttribute("href", "/api/peers/inbox/file?path=review.txt")

  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await page.keyboard.press("Enter")
  await dialog.getByRole("button", { name: "Studio Online" }).click()
  await expect(dialog.getByLabel("Delegation ID")).toHaveValue(delegation?.payload.id as string)
})

peerTest("keeps one history and reachable files when a task is opened from all projects", async ({ page, peerOrigin }) => {
  await page.route("**/api/peers", (route) => route.fulfill({ json: {
    enabled: true, online: true, state: "online",
    devices: [{ id: "device-b", name: "Studio", online: true, pub: "key-b" }],
  } }))
  await page.route("**/api/peers/device-b/command", (route) => {
    const { op, payload } = route.request().postDataJSON()
    switch (op) {
      case "projects": return route.fulfill({ json: { projects: [{ id: "proj", name: "Shared project" }] } })
      case "tasks": return route.fulfill({ json: { tasks: [{
        id: "task-1", project_id: "proj", title: "Research notes", archived: true, status: "done",
      }] } })
      case "history": return route.fulfill({ json: {
        events: [{ event_id: 109, seq: 9, kind: "agent_message", text: "Archived result" }],
      } })
      case "files": return route.fulfill({ json: { files: payload.scope === "task"
        ? [{ name: "report.txt", path: "results/report.txt", size: 5 }] : [] } })
      default: return route.fulfill({ status: 400, json: { error: "Unknown fixture operation" } })
    }
  })

  await page.goto(peerOrigin.url)
  await page.getByRole("button", { name: "Other devices" }).click()
  const dialog = page.getByRole("dialog", { name: "Other devices" })
  await dialog.getByRole("button", { name: "Studio Online" }).click()
  await expect(dialog.getByLabel("Projects")).toHaveValue("")
  await dialog.getByRole("button", { name: "Research notes Completed Archived" }).click()
  await expect(dialog.getByText("Archived result", { exact: true }).first()).toBeVisible()

  await dialog.getByRole("searchbox", { name: "Search tasks" }).pressSequentially("Research")
  await dialog.getByRole("button", { name: "Files", exact: true }).click()
  const history = dialog.getByRole("region", { name: "History", exact: true })
  await expect(history).toHaveCount(1, { timeout: 3000 })
  await expect(history).toContainText("Archived result")
  const file = dialog.getByRole("region", { name: "Task files" }).getByRole("link", { name: "Download report.txt" })
  const downloadEvent = page.waitForEvent("download")
  await file.click()
  const download = await downloadEvent
  expect(await readFile(await download.path(), "utf8")).toBe("hello")
  expect(peerOrigin.downloads.map((params) => Object.fromEntries(params))).toEqual([{
    scope: "task", thread_id: "task-1", path: "results/report.txt",
  }])
  await expect(history).toHaveCount(1)
})

test("shows the local agent's exact proposal before the desktop confirms it", async ({ page, request }) => {
  const reply = await request.post("/api/threads", { data: { title: "Proposals for Lab PC" } })
  expect(reply.ok()).toBe(true)
  const { thread } = await reply.json()
  let approvals = 0
  await page.route("**/api/meta", async (route) => {
    const response = await route.fetch()
    const payload = await response.json()
    return route.fulfill({ response, json: { ...payload, capabilities: { ...payload.capabilities, peer_drafts: true } } })
  })
  await page.route("**/api/peers/drafts?**", (route) => {
    const query = new URL(route.request().url()).searchParams
    expect(query.get("thread_id")).toBe(thread.id)
    const draft = {
      id: "proposal-1", thread_id: thread.id, device_id: "lab", device_name: "Lab PC", project_id: "reports",
      title: "Read the report", text: "Verify the figures before writing the summary.", created_at: "2026-11-21T10:00:00Z",
    }
    if (!query.get("after")) {
      return route.fulfill({ json: {
        peer_drafts: [{ ...draft, id: "another", title: "Another pending report" }],
        peer_drafts_next: "second-page",
      } })
    }
    expect(query.get("after")).toBe("second-page")
    return route.fulfill({ json: { peer_drafts: [draft] } })
  })
  await page.route("**/api/peers/drafts/proposal-1/approve", (route) => {
    approvals += 1
    expect(route.request().postDataJSON()).toEqual({ thread_id: thread.id, confirmed: true })
    return route.fulfill({ json: { peer_draft_id: "proposal-1", peer_receipt: { id: "proposal-1", status: "accepted" } } })
  })
  await page.goto("/")
  await page.getByTestId("dest-chats").click()
  await page.getByRole("button", { name: "Proposals for Lab PC", exact: true }).click()
  await page.getByRole("button", { name: "Desktop delegations" }).click()
  const panel = page.getByRole("region", { name: "Desktop delegations" })
  await panel.getByRole("button", { name: "Load more proposals" }).click()
  await expect(panel.getByRole("button", { name: "Another pending report Lab PC" })).toBeVisible()
  await panel.getByRole("button", { name: "Read the report Lab PC" }).click()
  await expect(panel).toContainText("Verify the figures before writing the summary.")
  await expect(panel).toContainText("Destination: Lab PC")
  expect(approvals).toBe(0)
  await panel.getByRole("button", { name: "Confirm and delegate" }).click()
  await expect(panel.getByRole("status")).toHaveText("Delegated")
  expect(approvals).toBe(1)
})
