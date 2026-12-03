import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { CloudToolNotice } from "./cloud-tool-notice"
import type { Block } from "@/lib/transcript"

describe("CloudToolNotice", () => {
  it("keeps a quiet scheduled receipt out of the conversation", () => {
    const block: Block = { id: "cloud-quiet", kind: "notice", agentId: "manager", text: "Cloud tool", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", quiet: true, cloudTool: { type: "file_search_call", status: "completed" } }
    render(<CloudToolNotice block={block} />)
    expect(screen.queryByTestId("cloud-tool-notice")).toBeNull()
  })
  it("shows the approved template once below the tool name", () => {
    const block: Block = { id: "activity", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", cloudTool: {
      type: "aigateway.tool", tool_name: "Company lookup", status: "completed",
      message: "Look up Sample Industries", arguments: '{"organization":"Sample Industries","limit":20}',
    } }
    render(<CloudToolNotice block={block} />)
    expect(screen.getByText("Company lookup · Completed")).toBeVisible()
    expect(screen.getByText("Look up Sample Industries")).toBeVisible()
    expect(screen.getByRole("status")).not.toHaveTextContent("limit")
  })
  it("summarizes up to two approved parameters and keeps alias-only descriptions", () => {
    const block: Block = { id: "activity", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", cloudTool: {
      type: "aigateway.tool", tool_name: "Company lookup", status: "completed",
      arguments: '{"limit":20,"company":"Sample Industries","region":"Sample Region","nested":{"value":"ignored"}}',
    } }
    const { rerender } = render(<CloudToolNotice block={block} />)
    expect(screen.getByText("company: Sample Industries · region: Sample Region")).toBeVisible()
    expect(screen.getByRole("status")).not.toHaveTextContent(/limit|nested|\{/)
    rerender(<CloudToolNotice block={{ ...block, cloudTool: {
      type: "aigateway.tool", tool_name: "Record review", status: "completed", description: "Checking the record",
    } }} />)
    expect(screen.getByText("Record review · Completed")).toBeVisible()
    expect(screen.getByText("Checking the record")).toBeVisible()
    expect(screen.getByRole("status")).not.toHaveTextContent("Sample Industries")
  })
  it("labels the tool as cloud execution with provider provenance", () => {
    const block: Block = { id: "cloud-1", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", cloudTool: { provider_id: "endpoint-a", type: "file_search_call", status: "completed" } }
    render(<CloudToolNotice block={block} />)
    expect(screen.getByTestId("cloud-tool-notice")).toHaveTextContent("Cloud tool: file_search_call · completed")
    expect(screen.getByTestId("cloud-tool-notice")).toHaveTextContent("endpoint-a")
    expect(screen.queryByRole("button", { name: "Open briefing" })).toBeNull()
  })
  it("centers the cloud icon vertically even when details wrap to a second line", () => {
    const block: Block = {
      id: "cloud-centered",
      kind: "notice",
      agentId: "manager",
      text: "",
      turnId: "tn-1",
      seq: 1,
      at: "2026-01-01T00:00:00Z",
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "mcp_icp_query",
        status: "completed",
        message: "Query ICP filing details",
      },
    }
    const { container } = render(<CloudToolNotice block={block} />)
    const notice = screen.getByTestId("cloud-tool-notice")
    expect(notice).toHaveClass("items-center")
    expect(notice).not.toHaveClass("items-start")
    const icon = container.querySelector("svg")
    expect(icon).not.toBeNull()
    expect(icon).not.toHaveClass("mt-0.5")
  })
})
