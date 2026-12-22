import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { CloudToolNotice } from "./cloud-tool-notice"
import type { Block } from "@/lib/transcript"
import { useApp } from "@/store/app"

function gatewayBlock(cloudTool: Record<string, unknown>): Block {
  return {
    id: "activity", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "",
    cloudTool: { type: "aigateway.tool", status: "completed", ...cloudTool },
  }
}

describe("CloudToolNotice", () => {
  it("keeps a quiet scheduled receipt out of the conversation", () => {
    const block: Block = { id: "cloud-quiet", kind: "notice", agentId: "manager", text: "Cloud tool", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", quiet: true, cloudTool: { type: "file_search_call", status: "completed" } }
    render(<CloudToolNotice block={block} />)
    expect(screen.queryByTestId("cloud-tool-notice")).toBeNull()
  })
  it("shows an unmapped tool's message and complete public inputs on demand", () => {
    const block: Block = { id: "activity", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", cloudTool: {
      type: "aigateway.tool", tool_name: "Company lookup", status: "completed",
      message: "Look up Sample Industries", arguments: '{"organization":"<strong>Sample Industries</strong>","limit":9007199254740993}',
    } }
    render(<CloudToolNotice block={block} />)
    expect(screen.getByRole("status").querySelector("p")).toHaveTextContent("Company lookup · Look up Sample Industries · Completed")
    expect(screen.getByText("Look up Sample Industries")).toBeVisible()
    const disclosure = screen.getByText("Tool input")
    const payload = screen.getByText(/9007199254740993/)
    expect(payload).not.toBeVisible()
    fireEvent.click(disclosure)
    expect(payload).toBeVisible()
    expect(payload).toHaveTextContent('<strong>Sample Industries</strong>')
    expect(payload.querySelector("strong")).toBeNull()
  })
  it("keeps the published title, a short public input, and fallback description for unmapped tools", () => {
    const block: Block = { id: "activity", kind: "notice", agentId: "manager", text: "", turnId: "tn-1", seq: 1, at: "2026-01-01T00:00:00Z", cloudTool: {
      type: "aigateway.tool", tool_name: "Company lookup", status: "completed",
      arguments: '{"company":"Sample Industries"}',
    } }
    const { rerender } = render(<CloudToolNotice block={block} />)
    expect(screen.getByText("company: Sample Industries")).toBeVisible()
    rerender(<CloudToolNotice block={{ ...block, cloudTool: {
      type: "aigateway.tool", tool_name: "Record review", status: "completed", description: "Checking the record",
    } }} />)
    expect(screen.getByRole("status").querySelector("p")).toHaveTextContent("Record review · Checking the record · Completed")
    expect(screen.getByRole("status").querySelector("details")).toBeNull()
    expect(screen.getByRole("status")).not.toHaveTextContent("No input provided")
    expect(screen.getByText("Checking the record")).toBeVisible()
    expect(screen.getByRole("status")).not.toHaveTextContent("Sample Industries")
  })
  it("uses the mapped title and parameter in the current language, keeping the failure on its own line", () => {
    const block = gatewayBlock({
      status: "failed", tool_name: "data_005", arguments: '{"limit":50,"value":"Sample Industries $&"}',
      message: "Gateway activity", error_message: "Tool failed at the gateway.",
    })
    const { container, rerender } = render(<CloudToolNotice block={block} />)
    const [summary, diagnostic] = screen.getByRole("status").querySelectorAll("p")
    expect(summary).toHaveTextContent(/^Check ICP filing information · Query ICP filing information for Sample Industries \$& · Failed$/)
    expect(diagnostic).toHaveTextContent(/^Tool failed at the gateway\.$/)
    expect(container).not.toHaveTextContent(/data_005|Gateway activity|limit|50/)
    expect(screen.getByRole("status")).not.toHaveClass("border")
    expect(container.querySelector("svg")).toHaveClass("lucide-triangle-alert", "text-failed")
    const previous = useApp.getState().locale
    try {
      act(() => useApp.setState({ locale: "zh" }))
      expect(summary).toHaveTextContent(/^核对备案信息 · 查询 Sample Industries \$& 的 ICP 备案 · 失败$/)
      rerender(<CloudToolNotice block={{ ...block, cloudTool: { ...block.cloudTool, arguments: '{"query":"unrelated"}' } }} />)
      expect(screen.getByText("Tool failed at the gateway.")).toBeVisible()
      expect(container).not.toHaveTextContent(/unrelated|Sample Industries|Gateway activity/)
    } finally {
      act(() => useApp.setState({ locale: previous }))
    }
  })
  it.each([
    ["started", "lucide-loader-circle", "text-running", true],
    ["running", "lucide-loader-circle", "text-running", true],
    ["completed", "lucide-cloud", "text-done", false],
    ["failed", "lucide-triangle-alert", "text-failed", false],
    ["cancelled", "lucide-ban", "text-muted-foreground", false],
  ] as const)("uses a distinct %s icon and status color for the request lifecycle", (status, iconClass, colorClass, spinning) => {
    const { container } = render(<CloudToolNotice block={gatewayBlock({ status })} />)
    const icon = container.querySelector("svg")
    expect(icon).toHaveClass(iconClass, colorClass)
    if (spinning) {
      expect(icon).toHaveClass("animate-spin", "motion-reduce:animate-none")
    } else {
      expect(icon).not.toHaveClass("animate-spin")
    }
  })
  it.each([
    ["tag_007", "查询图标数据", '{"hash":"123456"}'],
    ["behavior_009", "查看资产被搜索记录", '{"query_contains":"example.com"}'],
    ["tag_002", "汇总目标关注情况", '{"query_contains":"example.com"}'],
    ["behavior_004", "查看当前账号信息", '{"scope":"self"}'],
    ["behavior_003", "核对账号注册资料", '{"account":"acct-1"}'],
    ["tag_001", "查看账号情报标注", '{"keyword":"Sample Industries","limit":20}'],
    ["behavior_005", "查看登录记录", '{"limit":10}'],
    ["behavior_007", "查看账号操作记录", '{"limit":10}'],
    ["behavior_001", "查看账号搜索请求", '{"query_contains":"example.com"}'],
    ["behavior_002", "统计账号搜索请求分布", '{"query_contains":"example.com"}'],
    ["behavior_006", "核对订单", '{"order_id":"ord-1"}'],
    ["behavior_011", "核对账户收支流水", '{"limit":10}'],
  ])("shows only title and status without inline query details for %s", (tool_name, zhTitle, args) => {
    const previous = useApp.getState().locale
    try {
      act(() => useApp.setState({ locale: "zh" }))
      render(<CloudToolNotice block={gatewayBlock({
        tool_name,
        arguments: args,
        message: "Gateway detail",
        description: "Gateway description",
      })} />)
      expect(screen.getByRole("status").querySelector("p")).toHaveTextContent(new RegExp(`^${zhTitle} · 已完成$`))
      expect(screen.getByRole("status")).not.toHaveTextContent(/Gateway|example\.com|Sample Industries|123456|ord-1|acct-1/)
    } finally {
      act(() => useApp.setState({ locale: previous }))
    }
  })
  it.each([
    ["meta", "查询基础信息", "Look up basic information"],
    ["tag", "查看标签信息", "View tag information"],
    ["behavior", "查看使用概况", "View usage overview"],
  ])("localizes sub-agent alias %s in zh/en and omits the collapsible tool input", (tool_name, zhTitle, enTitle) => {
    const longArgs = JSON.stringify({ request: "A".repeat(140) })
    const block = gatewayBlock({ tool_name, agent: true, arguments: longArgs, message: "Gateway message" })
    const { rerender } = render(<CloudToolNotice block={block} />)
    expect(screen.getByRole("status").querySelector("p")).toHaveTextContent(new RegExp(`^${enTitle} · Completed$`))
    expect(screen.getByRole("status").querySelector("details")).toBeNull()
    expect(screen.getByRole("status")).not.toHaveTextContent(/Tool input|工具输入|AAAA|Gateway message/)
    const previous = useApp.getState().locale
    try {
      act(() => useApp.setState({ locale: "zh" }))
      rerender(<CloudToolNotice block={block} />)
      expect(screen.getByRole("status").querySelector("p")).toHaveTextContent(new RegExp(`^${zhTitle} · 已完成$`))
      expect(screen.getByRole("status").querySelector("details")).toBeNull()
      expect(screen.getByRole("status")).not.toHaveTextContent(/Tool input|工具输入|AAAA|Gateway message/)
    } finally {
      act(() => useApp.setState({ locale: previous }))
    }
  })
  it("shows status and failure diagnostics for a mapped tool with no configured parameter", () => {
    const block = gatewayBlock({
      tool_name: "meta_005", status: "failed", description: "Gateway activity", message: "Gateway query",
      arguments: '{"query":"Unexpected query"}', error_code: "mcp_tool_timeout",
    })
    render(<CloudToolNotice block={block} />)
    expect(screen.getByRole("status").querySelector("p")).toHaveTextContent(/^Check asset details · Failed$/)
    expect(screen.getByText("mcp_tool_timeout")).toBeVisible()
    expect(screen.getByRole("status")).not.toHaveTextContent(/meta_005|Gateway|Unexpected query/)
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
    expect(icon).toHaveClass("lucide-cloud", "text-done")
    expect(icon).not.toHaveClass("mt-0.5")
  })
})
