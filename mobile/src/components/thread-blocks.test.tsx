import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { setLocale } from "@/lib/i18n"
import { formatQuotedMessage } from "@/lib/quote"
import { applyEvent, phoneWorkTicker } from "@/lib/transcript"
import { readGraphTextSource } from "../../../frontend/src/lib/graph/corrections"

import { renderBlock, ThreadLog } from "./thread-blocks"

describe("thread blocks", () => {
  it("keeps old topic queries off cards and live status while allowing the current result to open", () => {
    const name = "read_project_topic"
    const pending = {
      id: "r", kind: "tool" as const, toolName: name, pending: true, writing: true,
      args: '{"query":"retired rule"}', text: 'read_project_topic({"query":"retired rule"})',
    }
    expect(phoneWorkTicker([pending], true)?.detail).toBe(name)
    const row = render(<>{renderBlock(pending)}</>)
    const button = () => screen.getByRole("button", { name })
    fireEvent.click(button())
    expect(row.container).not.toHaveTextContent("retired rule")
    fireEvent.click(button())
    const text = '{"success":true,"items":[{"text":"current rule"}],"next":"private continuation"}'
    row.rerender(<>{renderBlock({ ...pending, writing: false, pending: false, text })}</>)
    expect(row.container).not.toHaveTextContent("private continuation")
    fireEvent.click(button())
    expect(row.container).toHaveTextContent("current rule")
    expect(row.container).not.toHaveTextContent("retired rule")
  })

  it("submits one retry for the displayed failure and lets the user retry a refused request", async () => {
    setLocale("en")
    let refuse!: (error: Error) => void
    const submit = vi.fn(() => new Promise<void>((_, reject) => { refuse = reject }))
    render(<ThreadLog blocks={[
      { id: "past", turnId: "past", kind: "error", text: "Earlier failure" },
      { id: "current", turnId: "current", kind: "error", text: "Current failure" },
    ]} failureRetry={{ turnId: "current", submit }} />)
    const retry = screen.getByRole("button", { name: "Retry" })
    fireEvent.click(retry)
    fireEvent.click(retry)
    expect(submit).toHaveBeenCalledExactlyOnceWith("current")
    expect(retry).toBeDisabled()
    refuse(new Error("The PC declined the request."))
    expect(await screen.findByRole("alert")).toHaveTextContent("The PC declined the request.")
    expect(retry).toBeEnabled()
  })

  it("keeps the completed tool result visible when arguments also have a preview", () => {
    setLocale("en")
    render(<ThreadLog blocks={[
      { id: "search", kind: "tool", toolName: "web_search", text: "actual search result", args: '{"query":"original search query"}' },
      { id: "answer", kind: "answer", text: "final answer" },
    ]} />)
    fireEvent.click(screen.getByTestId("work-fold"))
    fireEvent.click(screen.getByRole("button", { name: /web_search/ }))
    expect(screen.getByText("actual search result")).toBeInTheDocument()
    expect(screen.queryByText("original search query")).not.toBeInTheDocument()
  })

  it("shows an unexecuted call correction and failure without printing markup", () => {
    setLocale("zh")
    try {
      const base = { thread_id: "thread", turn_id: "turn", created_at: "2026-01-01T00:00:00Z" }
      const retried = applyEvent([], { ...base, seq: 1, kind: "model_retry", text: '{"reason":"scheduled_tool_prose","attempt":1,"cap":1}' })
      const blocks = applyEvent(retried, { ...base, seq: 2, kind: "error", text: "", err: "the model printed a tool call as text again, so that call did not run" })
      render(<ThreadLog blocks={blocks} />)
      expect(screen.getByText("模型把工具调用写进了正文，调用未执行。正在请求纠正。")).toBeInTheDocument()
      expect(screen.getByText("模型再次把工具调用写进了正文。这次调用未执行，定时检查失败。")).toBeInTheDocument()
    } finally {
      setLocale("en")
    }
  })

  it("localizes model response decoding independently of tool arguments", () => {
    setLocale("zh")
    render(<ThreadLog blocks={[
      { id: "retry-response", kind: "notice", text: "The model service returned a response that could not be decoded. Retrying." },
      { id: "failed-response", kind: "error", text: "the model service returned a response that could not be decoded" },
    ]} />)
    expect(screen.getByText("模型服务返回的响应无法解析，正在重试。")).toBeInTheDocument()
    expect(screen.getByText("模型服务返回的响应无法解析。")).toBeInTheDocument()
    expect(screen.queryByText(/工具调用/)).not.toBeInTheDocument()
    setLocale("en")
  })

  it("separates completed runs with the host completion time, including a failed run", () => {
    render(<ThreadLog blocks={[
      { id: "a1", kind: "answer", text: "first findings" },
      { id: "d1", kind: "turn_end", text: "2026-10-08T01:01:02Z" },
      { id: "e2", kind: "error", text: "second run failed" },
      { id: "d2", kind: "turn_end", text: "2026-10-08T02:03:04Z" },
    ]} />)
    const separators = screen.getAllByTestId("turn-boundary")
    expect(separators).toHaveLength(2)
    expect(separators[0].querySelector("time")).toHaveAttribute("dateTime", "2026-10-08T01:01:02Z")
    expect(separators[1].querySelector("time")).toHaveAttribute("dateTime", "2026-10-08T02:03:04Z")
    expect(separators[0].compareDocumentPosition(screen.getByText("second run failed")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(separators[0]).toHaveClass("border-border")
  })

  it("renders markdown in a user bubble instead of the source markers", () => {
    render(
      <>
        {renderBlock({
          id: "1",
          kind: "user",
          text: "see **alpha** and [docs](https://example.invalid/docs)",
        })}
      </>,
    )
    expect(screen.getByText("alpha").closest("strong")).toBeTruthy()
    expect(screen.queryByText(/\*\*alpha\*\*/)).not.toBeInTheDocument()
    expect(screen.getByRole("link", { name: "docs" })).toHaveAttribute(
      "href",
      "https://example.invalid/docs",
    )
  })

  it("renders markdown in a steer bubble", () => {
    render(<>{renderBlock({ id: "2", kind: "steer", text: "keep **going**" })}</>)
    expect(screen.getByText("going").closest("strong")).toBeTruthy()
  })

  // A bubble stretched to the column for three words is a banner, and the
  // eye loses which side of the conversation it is reading.
  it("keeps what you said hugging its own text on your side of the column", () => {
    const { container } = render(
      <>{renderBlock({ id: "u", kind: "user", text: "hi" })}</>,
    )
    const bubble = container.firstElementChild as HTMLElement
    expect(bubble.className).toContain("ml-auto")
    expect(bubble.className).toContain("w-fit")
    expect(bubble.className).not.toContain("max-w-full")
  })

  it("splits a quoted user bubble so the tags are not the message", () => {
    render(
      <>
        {renderBlock({
          id: "q",
          kind: "user",
          text: "<selected_text>\nalpha\n</selected_text>\n\n<user_request>\ndo **this**\n</user_request>",
        })}
      </>,
    )
    expect(screen.getByTestId("quoted-message")).toHaveTextContent("Selected text:")
    expect(screen.getByTestId("quoted-message")).toHaveTextContent("alpha")
    expect(screen.getByText(/Selected text:/)).toHaveClass("line-clamp-3")
    expect(screen.getByText("this").closest("strong")).toBeTruthy()
    expect(screen.queryByText(/<selected_text>/)).not.toBeInTheDocument()
  })

  it("displays desktop comments inline without treating escaped tags as work record evidence", () => {
    setLocale("en")
    const comment = "Keep <user_request> literal"
    const text = formatQuotedMessage([{ text: "first quotation", note: comment }, "second quotation"], "overall request")
    const graphSource = { threadId: "thread", turnId: "turn", seq: 1, rawText: text }
    render(<>{renderBlock({ id: "quoted", kind: "user", text, graphSource })}</>)

    const bubble = screen.getByTestId("quoted-message")
    const commentText = screen.getByText(comment)
    expect(commentText.closest("[data-quote-text]")).toBeVisible()
    expect(commentText.closest("p")?.parentElement).toHaveTextContent("first quotation")
    expect(bubble).toHaveTextContent("second quotation")
    expect(screen.getByText("overall request")).toBeVisible()
    expect(bubble).not.toHaveTextContent("<selected_text_note>")
    const node = commentText.firstChild!
    const range = document.createRange()
    range.setStart(node, "Keep ".length)
    range.setEnd(node, "Keep <user_request>".length)
    expect(range.toString()).toBe("<user_request>")
    expect(readGraphTextSource(range, range.toString())).toBeUndefined()
    const body = screen.getByText("overall request")
    const bodyRange = document.createRange()
    bodyRange.selectNodeContents(body)
    expect(readGraphTextSource(bodyRange, bodyRange.toString())).toMatchObject({
      threadId: "thread", turnId: "turn", seq: 1, quote: "overall request", rawText: text,
    })
  })

  it("refuses graph evidence when phone markdown changes the quoted body text", () => {
    setLocale("en")
    const text = formatQuotedMessage(["quotation"], "**overall request**")
    const graphSource = { threadId: "thread", turnId: "turn", seq: 1, rawText: text }
    render(<>{renderBlock({ id: "quoted-markdown", kind: "user", text, graphSource })}</>)
    const body = screen.getByText("overall request")
    const bodyRange = document.createRange()
    bodyRange.selectNodeContents(body)
    expect(readGraphTextSource(bodyRange, bodyRange.toString())).toBeUndefined()
  })

  it("localizes an armed-wait notice instead of painting the schedule JSON", () => {
    setLocale("zh")
    render(<>{renderBlock({ id: "3", kind: "notice", text: "A wait is armed." })}</>)
    expect(screen.getByText("已设置等待。")).toBeInTheDocument()
    expect(screen.queryByText(/sch_/)).not.toBeInTheDocument()
    setLocale("en")
  })

  it("shows report findings as a notice, not the tool name", () => {
    render(
      <>
        {renderBlock({
          id: "4",
          kind: "tool",
          toolName: "report_schedule",
          text: JSON.stringify({ ok: true, quiet: false }),
          args: JSON.stringify({ findings: "one thing changed", quiet: false }),
        })}
      </>,
    )
    expect(screen.queryByText("report_schedule")).not.toBeInTheDocument()
    expect(screen.getByText("one thing changed")).toBeInTheDocument()
    expect(screen.queryByText(/"ok":true/)).not.toBeInTheDocument()
  })

  it("summarises a wait roster as counts, not the elapsed_ms dump", () => {
    setLocale("en")
    const report = JSON.stringify({
      elapsed_ms: 0,
      agents: [
        { agent_id: "w1", role: "worker", status: "done", elapsed_ms: 0 },
        { agent_id: "w2", role: "helper", status: "failed", elapsed_ms: 0 },
      ],
    })
    render(
      <>
        {renderBlock({
          id: "5",
          kind: "tool",
          toolName: "wait_agents",
          text: report,
        })}
        {renderBlock({
          id: "6",
          kind: "user",
          text: "keep going\n" + report,
        })}
        {renderBlock({
          id: "7",
          kind: "notice",
          text: report,
        })}
      </>,
    )
    expect(screen.getByText("wait_agents")).toBeInTheDocument()
    expect(screen.getByText("1 done · 1 failed")).toBeInTheDocument()
    expect(screen.getByText("keep going")).toBeInTheDocument()
    expect(screen.queryByText(/elapsed_ms/)).not.toBeInTheDocument()
    expect(screen.queryByText(/"agent_id"/)).not.toBeInTheDocument()
    expect(screen.queryByText(/w1/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: /wait_agents/ }))
    expect(screen.getByText(/worker done/)).toBeInTheDocument()
    expect(screen.getByText(/helper failed/)).toBeInTheDocument()
    expect(screen.queryByText(/elapsed_ms/)).not.toBeInTheDocument()
  })

  it("hides a wake tool chip", () => {
    const { container } = render(
      <>
        {renderBlock({
          id: "w",
          kind: "tool",
          toolName: "schedule_wake",
          text: "",
          args: `{"every_s":30,"prompt":"Continue the wait."}`,
        })}
      </>,
    )
    expect(container).toBeEmptyDOMElement()
    expect(screen.queryByText("schedule_wake")).not.toBeInTheDocument()
  })

  it("hides close_agent bookkeeping", () => {
    const { container } = render(
      <>
        {renderBlock({
          id: "8",
          kind: "tool",
          toolName: "close_agent",
          text: '{"cancelled":false,"already_finished":true}',
        })}
      </>,
    )
    expect(container).toBeEmptyDOMElement()
    expect(screen.queryByText("close_agent")).not.toBeInTheDocument()
  })

  it("keeps a long tool preview inside the row so the log is not stretched", () => {
    render(
      <>
        {renderBlock({
          id: "path",
          kind: "tool",
          toolName: "exec",
          text: "E2=" + "x".repeat(120) + "/run",
          pending: true,
        })}
      </>,
    )
    const row = screen.getByRole("button")
    expect(row).toHaveClass("min-w-0")
    expect(row).toHaveClass("max-w-full")
  })

  it("wraps a long assistant line instead of stretching the thread", () => {
    render(
      <>
        {renderBlock({
          id: "a",
          kind: "answer",
          text: "see `" + "x".repeat(80) + "`",
        })}
      </>,
    )
    expect(document.querySelector(".md-body")).toHaveClass("wrap-break-word")
  })

  it("keeps a mid-turn answer on screen and folds only adjacent work", () => {
    setLocale("en")
    render(
      <ThreadLog
        blocks={[
          { id: "r", kind: "reasoning", text: "first pass" },
          {
            id: "k",
            kind: "tool",
            toolName: "read",
            text: "read",
            args: `{"file_path":"src/lib/appearance.ts"}`,
          },
          { id: "a", kind: "answer", text: "still working the layout" },
          { id: "k2", kind: "tool", toolName: "grep", text: "grep" },
          { id: "a2", kind: "answer", text: "here is the result" },
        ]}
      />,
    )
    expect(screen.getByText("still working the layout")).toBeInTheDocument()
    expect(screen.getByText("here is the result")).toBeInTheDocument()
    expect(screen.getAllByTestId("work-fold")).toHaveLength(2)
    expect(screen.queryByText("read")).not.toBeInTheDocument()
    expect(screen.queryByText("grep")).not.toBeInTheDocument()
    expect(screen.queryByText("first pass")).not.toBeInTheDocument()
    fireEvent.click(screen.getAllByTestId("work-fold")[0])
    expect(screen.queryByTestId("phone-thought")).not.toBeInTheDocument()
    expect(screen.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(screen.getByTestId("phone-thought-toggle"))
    expect(screen.getByTestId("phone-thought")).toHaveTextContent("first pass")
    expect(screen.getByText("read")).toBeInTheDocument()
  })

  it("merges however many adjacent thoughts and tools sit together", () => {
    setLocale("en")
    render(
      <ThreadLog
        blocks={[
          { id: "r", kind: "reasoning", text: "first pass" },
          { id: "k", kind: "tool", toolName: "read", text: "read" },
          { id: "r2", kind: "reasoning", text: "next" },
          { id: "k2", kind: "tool", toolName: "grep", text: "grep" },
          { id: "a", kind: "answer", text: "done" },
        ]}
      />,
    )
    expect(screen.getAllByTestId("work-fold")).toHaveLength(1)
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Thought · 2 tools")
    expect(screen.getByText("done")).toBeInTheDocument()
  })

  it("tickers only the latest work row, and not once an answer is already on screen", () => {
    setLocale("en")
    render(
      <ThreadLog
        running
        blocks={[
          { id: "r", kind: "reasoning", text: "first pass" },
          {
            id: "k",
            kind: "tool",
            toolName: "read",
            text: "read",
            pending: false,
          },
          { id: "a", kind: "answer", text: "partial" },
          {
            id: "ex",
            kind: "tool",
            toolName: "exec",
            text: "exec",
            args: `{"command":"printf x"}`,
            pending: true,
          },
        ]}
      />,
    )
    const folds = screen.getAllByTestId("work-fold")
    expect(folds[0]).toHaveTextContent("Thought · 1 tool")
    expect(folds[0]).not.toHaveTextContent("Planning next moves")
    expect(folds[1]).toHaveTextContent("Exec printf x")
    expect(screen.getByText("partial")).toBeInTheDocument()
  })

  it("does not keep Planning on a fold once the answer is on screen", () => {
    setLocale("en")
    render(
      <ThreadLog
        running
        blocks={[
          { id: "r", kind: "reasoning", text: "first pass" },
          { id: "k", kind: "tool", toolName: "read", text: "read", pending: false },
          { id: "a", kind: "answer", text: "partial", streaming: true },
        ]}
      />,
    )
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Thought · 1 tool")
    expect(screen.getByTestId("work-fold")).not.toHaveTextContent("Planning next moves")
    expect(screen.getByText("partial")).toBeInTheDocument()
    expect(screen.queryByTestId("planning-tail")).not.toBeInTheDocument()
  })

  it("puts Planning under a closed answer instead of on the fold above it", () => {
    setLocale("en")
    render(
      <ThreadLog
        running
        blocks={[
          { id: "r", kind: "reasoning", text: "first pass" },
          { id: "k", kind: "tool", toolName: "read", text: "read", pending: false },
          { id: "a", kind: "answer", text: "landed" },
        ]}
      />,
    )
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Thought · 1 tool")
    expect(screen.getByTestId("work-fold")).not.toHaveTextContent("Planning next moves")
    const tail = screen.getByTestId("planning-tail")
    expect(tail).toHaveTextContent("Planning next moves")
    expect(screen.getByText("landed").compareDocumentPosition(tail) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it("does not animate the prior turn while a new turn has not shown work", () => {
    setLocale("en")
    render(<ThreadLog running blocks={[
      { id: "r-old", kind: "reasoning", text: "first pass" },
      { id: "a-old", kind: "answer", text: "landed" },
      { id: "d-old", kind: "turn_end", text: "2026-10-08T01:01:02Z" },
    ]} />)
    expect(screen.queryByTestId("work-fold")).not.toBeInTheDocument()
    expect(screen.getByTestId("phone-thought-toggle")).toHaveTextContent("Thought")
    expect(screen.getByTestId("phone-thought-toggle")).not.toHaveTextContent("Planning next moves")
    expect(screen.queryByTestId("planning-tail")).not.toBeInTheDocument()
  })
})

it("shows why a recurring check paused and distinguishes a failed save", () => {
  setLocale("zh")
  try {
    const prefix = "scheduled_preamble_only: The scheduled response only announced work and gave no result."
    const errors = [
      prefix,
      prefix + " Consecutive incomplete replies: 2 of 3 before automatic pause.",
      prefix + " This recurring check is paused after 3 consecutive incomplete replies. Review the task or model and resume the schedule.",
      prefix + " The failure count could not be saved. Check the schedule before it runs again.",
    ]
    const blocks = errors.reduce<Parameters<typeof applyEvent>[0]>((blocks, err, i) => applyEvent(blocks, {
      thread_id: "thread", turn_id: String(i), created_at: "2026-01-01T00:00:00Z", seq: i + 1, kind: "error", text: "", err,
    }), [])
    render(<ThreadLog blocks={blocks} />)
    expect(screen.getByText("助手只说明了要做什么，未给出检查结果。")).toBeInTheDocument()
    expect(screen.getByText(/已连续发生 2 次，达到 3 次/)).toBeInTheDocument()
    expect(screen.getByText(/已暂停这项计划/)).toBeInTheDocument()
    expect(screen.getByText(/连续次数保存失败/)).toBeInTheDocument()
  } finally {
    setLocale("en")
  }
})
