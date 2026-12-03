import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { defaultAppearance, normalizeUISettings } from "@/lib/appearance"
import { OUTPUT_BUDGET_ERROR } from "@/lib/output-budget"
import { emptyTranscript } from "@/lib/transcript"
import type { Meta, Settings, Turn } from "@/lib/types"
import { useApp } from "@/store/app"
import { closeSettings, useSettingsSheet } from "@/store/settings-sheet"

import { SettingsDialog } from "./settings-dialog"
import { ToastStack } from "./toast-stack"
import { TranscriptError } from "./transcript-error"

vi.mock("@/lib/api", () => ({
  api: {
    settings: vi.fn(),
    tools: vi.fn(),
    saveSettings: vi.fn(),
  },
}))

const { api } = await import("@/lib/api")

const settings: Settings = {
  server: { addr: "127.0.0.1:1", open_browser: false },
  models: { default: "default", providers: [] },
  swarm: {
    max_concurrent: 1,
    agent_timeout_seconds: 1,
    max_turns: 1,
    manager_max_iterations: 1,
    progress_interval_seconds: 1,
    delta_coalesce_ms: 1,
    auto_title: true,
    max_completion_tokens: 16384,
  },
  tools: {
    disabled: [],
    enabled: [],
    proxy: { http: "", https: "", no_proxy: "" },
    web_search_max_results: 8,
  },
  memory: {
    enabled: true,
    auto_review: true,
    char_limit: 1,
    entry_max: 1,
    review_max_iterations: 1,
    skills_index_max: 1,
    notifications: "on",
  },
  log: { level: "info" },
}

function Harness({
  text,
  turnId,
}: {
  text: string
  turnId?: string
}) {
  const open = useSettingsSheet((s) => s.open)
  const section = useSettingsSheet((s) => s.section)
  const focus = useSettingsSheet((s) => s.focus)
  return (
    <>
      <ToastStack />
      <TranscriptError
        text={text}
        turnId={turnId}
        onRetry={() => undefined}
      />
      <SettingsDialog
        open={open}
        theme="system"
        locale="en"
        appearance={defaultAppearance()}
        onOpenChange={(next) => {
          if (next) useSettingsSheet.setState({ open: true })
          else closeSettings()
        }}
        onThemeChange={() => undefined}
        onLocaleChange={() => undefined}
        onAppearanceChange={() => undefined}
        onSaved={() => undefined}
        initialSection={section}
        focusKey={focus}
      />
    </>
  )
}

describe("output budget error", () => {
  beforeEach(() => {
    useSettingsSheet.setState({
      open: false,
      section: "general",
      focus: "",
    })
    useApp.setState({
      activeId: "th1",
      turns: [],
      status: { running: false },
      transcript: emptyTranscript(),
      locale: "en",
    })
    vi.mocked(api.settings).mockResolvedValue(settings)
    vi.mocked(api.tools).mockResolvedValue({ catalog: [], enabled: [] })
  })

  it("links a desktop client to the completion cap", async () => {
    const user = userEvent.setup()
    render(<Harness text={OUTPUT_BUDGET_ERROR} />)
    expect(
      screen.getByText("You can raise the per-request output limit in Settings."),
    ).toBeVisible()
    await user.click(
      screen.getByRole("button", { name: "Max completion tokens" }),
    )
    const cap = await screen.findByLabelText("Max completion (tokens)")
    await waitFor(() => expect(cap).toHaveFocus())
    expect(cap).toHaveValue(16384)
    expect(screen.getByRole("tab", { name: "Swarm" })).toHaveAttribute(
      "aria-selected",
      "true",
    )
  })

  // The landing effect used to depend on the settings object and the search
  // query. The next keystroke saved the sheet and stole the caret back.
  it("lands once, then leaves the caret where the user moved it", async () => {
    const user = userEvent.setup()
    render(<Harness text={OUTPUT_BUDGET_ERROR} />)
    await user.click(
      screen.getByRole("button", { name: "Max completion tokens" }),
    )
    const cap = await screen.findByLabelText("Max completion (tokens)")
    await waitFor(() => expect(cap).toHaveFocus())

    const search = screen.getByRole("textbox", { name: "Search settings" })
    await user.click(search)
    await user.type(search, "out")
    expect(search).toHaveFocus()
    expect(cap).not.toHaveFocus()

    const workers = screen.getByLabelText("Sub-agents at once")
    await user.click(workers)
    fireEvent.change(workers, { target: { value: "2" } })
    expect(workers).toHaveValue(2)
    expect(workers).toHaveFocus()
    expect(cap).not.toHaveFocus()
  })

  it("offers Retry immediately and disables it while Settings is open", async () => {
    const user = userEvent.setup()
    useApp.setState({ loaded: true, transcript: { ...emptyTranscript(), turns: [{ id: "turn-1", status: "error", userText: "The task.", agentIds: [] }] } })
    render(
      <Harness
        text={OUTPUT_BUDGET_ERROR}
        turnId="turn-1"
      />,
    )
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled()
    await user.click(
      screen.getByRole("button", { name: "Max completion tokens" }),
    )
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled()
    await user.click(screen.getByRole("button", { name: "Back to app" }))
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled()
  })

  it("names a context-window rejection in the current language", () => {
    useApp.getState().setLocale("zh", { persist: false })
    render(
      <Harness text="the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry. The scheduled check is paused" />,
    )
    expect(
      screen.getByText(
        "上下文超限：输入加上请求的输出超过了模型窗口。自动压缩腾不出足够空间。请到设置 → Swarm 降低最大补全 token，或缩短请求后再试。定时检查已暂停，恢复之前不会再自动跑。",
      ),
    ).toBeVisible()
    expect(
      screen.queryByRole("button", { name: "Max completion tokens" }),
    ).not.toBeInTheDocument()
  })

  it("names a bad tool payload separately from a model-service failure", () => {
    useApp.getState().setLocale("zh", { persist: false })
    const { unmount } = render(
      <Harness text="the model returned a tool call that was not valid JSON" />,
    )
    expect(screen.getByText("模型返回的工具调用不是合法 JSON。")).toBeVisible()
    unmount()
    render(<Harness text="the model service is unavailable" />)
    expect(screen.getByText("模型服务不可用。")).toBeVisible()
    expect(screen.queryByText("模型返回的工具调用不是合法 JSON。")).not.toBeInTheDocument()
  })

  it("leaves an ordinary failure as the server text", () => {
    render(<Harness text="the endpoint refused the connection" />)
    expect(screen.getByText("the endpoint refused the connection")).toBeVisible()
    expect(
      screen.queryByRole("button", { name: "Max completion tokens" }),
    ).not.toBeInTheDocument()
    expect(useSettingsSheet.getState().open).toBe(false)
  })

  it.each([
    ["local", "local-provider"],
    ["fofa", "gateway:fixture"],
  ] as const)("opens the same host wait in %s mode and saves it independently", async (mode, providerId) => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settings,
      model_timeouts: { first_byte_timeout_seconds: 30, stream_idle_timeout_seconds: 300 },
      ui: normalizeUISettings({ locale: "en" }),
    })
    useApp.setState({
      meta: { product_mode: mode } as Meta,
      turns: [{ id: "failed-turn", provider_id: providerId } as Turn],
    })
    const user = userEvent.setup()
    render(<Harness text="the model sent no first byte within 30s" turnId="failed-turn" />)
    await user.click(screen.getByRole("button", { name: "Configure first-byte timeout" }))
    const field = await screen.findByLabelText("First-byte timeout (seconds)")
    await waitFor(() => expect(field).toHaveFocus())
    expect(field).toHaveValue(30)
    expect(screen.getByLabelText("Stream idle timeout (seconds)")).toHaveValue(300)
    expect(screen.getByLabelText("Sub-agent timeout (seconds)")).toBeVisible()
    fireEvent.change(field, { target: { value: "90" } })
    await user.click(screen.getByRole("button", { name: "Back to app" }))
    expect(api.saveSettings).toHaveBeenLastCalledWith({
      model_timeouts: { first_byte_timeout_seconds: 90 },
    })
  })

  it("localizes an older idle error and links to the local stream idle wait", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...settings,
      model_timeouts: { first_byte_timeout_seconds: 30, stream_idle_timeout_seconds: 300 },
    })
    useApp.getState().setLocale("zh", { persist: false })
    const user = userEvent.setup()
    render(<Harness text="the model sent no data for 2m0s; raise the provider request timeout in Settings, or lower thinking" />)
    expect(screen.getByText("模型连续 2m0s 未发送数据。")).toBeVisible()
    expect(screen.queryByRole("button", { name: "配置首字节等待时间" })).not.toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "配置流式空闲超时" }))
    const field = await screen.findByLabelText("流式空闲超时（秒）")
    await waitFor(() => expect(field).toHaveFocus())
  })

  it("opens the first-byte wait even when the failed turn is unavailable", async () => {
    const user = userEvent.setup()
    render(<Harness text="the model sent no first byte within 30s" turnId="missing" />)
    await user.click(screen.getByRole("button", { name: "Configure first-byte timeout" }))
    expect(useSettingsSheet.getState()).toMatchObject({ section: "swarm", focus: "model_timeouts:first_byte_timeout_seconds" })
  })
})
