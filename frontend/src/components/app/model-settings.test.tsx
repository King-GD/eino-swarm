import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { ModelsTab } from "./model-settings"
import { ModelPicker } from "./model-picker"
import { ToastStack } from "./toast-stack"
import type { Meta, ModelInfo, Settings, Thread } from "@/lib/types"
import { useApp } from "@/store/app"
import { api } from "@/lib/api"
import { resetToasts } from "@/store/toasts"

vi.mock("@/lib/api", () => ({
  api: {
    discoverModels: vi.fn(async () => ({
      models: ["alpha", "beta"],
      context_windows: { alpha: 128000 },
    })),
  },
}))

const base: Settings = {
  server: { addr: "127.0.0.1:1", open_browser: false },
  models: {
    default: "default",
    providers: [
      {
        id: "default",
        label: "Endpoint",
        base_url: "http://endpoint.invalid/v1",
        model: "",
        catalog: [],
        timeout_seconds: 300,
        has_api_key: false,
        ready: false,
      },
    ],
  },
  swarm: {
    max_concurrent: 1,
    agent_timeout_seconds: 1,
    max_turns: 1,
    manager_max_iterations: 1,
    progress_interval_seconds: 1,
    delta_coalesce_ms: 1,
    auto_title: true,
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

function openDetails(heading: string) {
  fireEvent.click(screen.getByRole("button", { name: `${heading} details` }))
}

function ownServices() {
  return within(screen.getByRole("heading", { name: "Your own model services" }).closest("section")!)
}

beforeEach(() => useApp.setState({ models: [], meta: { product_mode: "local" } as Meta }))

async function clickDiscover() {
  await act(async () => {
    fireEvent.click(ownServices().getByRole("button", { name: "Discover models" }))
    await Promise.resolve()
  })
}

afterEach(() => {
  act(() => {
    resetToasts()
  })
})

function thread(partial: Partial<Thread> = {}): Thread {
  return {
    id: "th_1",
    title: "Field journal",
    project_id: "",
    provider_id: "gateway:fixture",
    reasoning_effort: "",
    archived: false,
    created_at: new Date().toISOString(),
    last_active_at: new Date().toISOString(),
    running: false,
    ...partial,
  }
}

function listed(partial: Partial<ModelInfo> = {}): ModelInfo {
  return {
    id: `gateway:fixture\t${partial.model ?? "beta"}`,
    provider_id: "gateway:fixture",
    provider_label: "Server",
    label: partial.model ?? "beta",
    model: partial.model ?? "beta",
    ready: true,
    ...partial,
  }
}

function currentModelRow() {
  return document.querySelector<HTMLElement>("[data-settings-current-model]")
}

describe("ModelsTab", () => {
  it.each([false, true])("uses selectable account rows to unlock the last local switch (ready=%s)", (ready) => {
    useApp.setState({
      meta: { product_mode: "local", account_models: { state: "ready", models: 1 } } as Meta,
      models: [{
        id: "gateway:fixture", provider_id: "gateway:fixture", label: "Account chat",
        provider_label: "Account", model: "account-chat", ready, source: "account",
      }],
    })
    const onChange = vi.fn()
    render(<ModelsTab settings={base} onChange={onChange} />)
    const toggle = ownServices().getByRole("switch", { name: "Show Endpoint in the composer" })
    if (ready) {
      expect(toggle).toBeEnabled()
      fireEvent.click(toggle)
      expect(onChange.mock.lastCall![0].models.providers[0].enabled).toBe(false)
    } else {
      expect(toggle).toBeDisabled()
    }
  })

  it("does not display a disabled saved provider as the default", () => {
    const settings = { ...base, models: {
      ...base.models, providers: [{ ...base.models.providers[0], enabled: false }],
    } }
    render(<ModelsTab settings={settings} onChange={vi.fn()} />)
    expect(ownServices().queryByText("default", { exact: true })).toBeNull()
    expect(ownServices().queryByRole("button", { name: "Make default" })).toBeNull()
  })

  it.each(["gateway", "local"] as const)("sets a personal default through the %s conversation binding", (mode) => {
    const provider = { ...base.models.providers[0], model: "personal-chat", ready: true }
    const gateway = "gateway:fixture"
    const model_policy: Settings["model_policy"] = { mode, ready: true, configurable: true, scope: mode === "local" ? mode : gateway, capability_status: "ready",
      defaults: { conversation: { provider_id: gateway, model: "server-chat" } },
      capabilities: { authorized: true, available: true, configurable: true, capabilities: {
        conversation: { supported: true, available: true, configurable: true, endpoints: ["chat_completions"] },
      } },
    }
    const settings: Settings = { ...base, model_policy, models: { ...base.models, default_source: "provider", providers: [provider] } }
    useApp.setState({ meta: { product_mode: mode === "local" ? "local" : "fofa", default_provider: gateway, model_policy: settings.model_policy } as Meta })
    const onChange = vi.fn()
    render(<ModelsTab settings={settings} onChange={onChange} />)
    expect(screen.getByRole("combobox", { name: "Conversation Provider" })).toHaveTextContent("server-chat")
    fireEvent.click(ownServices().getByRole("button", { name: "Make default" }))
    expect(onChange.mock.lastCall![0].models.bindings).toEqual({ conversation: { provider_id: provider.id, model: provider.model } })
  })

  it("lists providers collapsed so a second endpoint is not a wall of fields", () => {
    const two: Settings = {
      ...base,
      models: {
        default: "default",
        providers: [
          base.models.providers[0],
          {
            ...base.models.providers[0],
            id: "other",
            label: "Other",
            model: "beta",
            base_url: "http://other.invalid/v1",
          },
        ],
      },
    }
    render(<ModelsTab settings={two} onChange={vi.fn()} />)
    expect(screen.getByRole("button", { name: "Endpoint details" })).toHaveAttribute(
      "aria-expanded",
      "false",
    )
    expect(screen.getByRole("button", { name: "Other details" })).toHaveAttribute(
      "aria-expanded",
      "false",
    )
    expect(screen.getByText("beta")).toBeTruthy()
    expect(screen.getByRole("button", { name: "Add a provider" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Make default" })).toBeTruthy()
    expect(screen.queryByLabelText("Provider")).toBeNull()
    expect(screen.queryByLabelText("Base URL")).toBeNull()
    expect(screen.queryByLabelText("Default model")).toBeNull()
  })

  it("takes a provider out of the composer without removing the row", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const two: Settings = {
      ...base,
      models: {
        default: "default",
        providers: [
          base.models.providers[0],
          {
            ...base.models.providers[0],
            id: "other",
            label: "Other",
            model: "beta",
          },
        ],
      },
    }
    const { rerender } = render(<ModelsTab settings={two} onChange={onChange} />)
    expect(screen.getByRole("switch", { name: "Show Endpoint in the composer" })).toBeEnabled()
    await user.click(screen.getByRole("switch", { name: "Show Other in the composer" }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers[1].enabled).toBe(false)
    expect(next.models.providers[0].id).toBe("default")
    rerender(<ModelsTab settings={next} onChange={onChange} />)
    expect(screen.getByRole("switch", { name: "Show Other in the composer" })).not.toBeChecked()
    expect(screen.getByRole("switch", { name: "Show Endpoint in the composer" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Other details" })).toBeTruthy()
  })

  it("moves the default onto an endpoint that stays in the composer", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const two: Settings = {
      ...base,
      models: {
        default: "default",
        providers: [
          base.models.providers[0],
          {
            ...base.models.providers[0],
            id: "other",
            label: "Other",
            model: "beta",
          },
        ],
      },
    }
    render(<ModelsTab settings={two} onChange={onChange} />)
    await user.click(screen.getByRole("switch", { name: "Show Endpoint in the composer" }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers[0].enabled).toBe(false)
    expect(next.models.default).toBe("other")
  })

  it("opens one row to edit URL, key, and default", () => {
    render(<ModelsTab settings={base} onChange={vi.fn()} />)
    openDetails("Endpoint")
    expect(screen.getByRole("button", { name: "Endpoint details" })).toHaveAttribute(
      "aria-expanded",
      "true",
    )
    expect(screen.getByLabelText("Provider")).toBeTruthy()
    expect(screen.getByLabelText("Base URL")).toBeTruthy()
    expect(screen.getByLabelText("Default model")).toBeTruthy()
  })

  it("adds another provider without reusing an existing provider-2 id", () => {
    const onChange = vi.fn()
    const remaining = {
      ...base,
      models: {
        ...base.models,
        default: "provider-2",
        providers: [{ ...base.models.providers[0], id: "provider-2", label: "Local endpoint" }],
      },
    }
    render(<ModelsTab settings={remaining} onChange={onChange} />)
    fireEvent.click(screen.getByRole("button", { name: "Add a provider" }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers).toHaveLength(2)
    expect(next.models.providers[0].id).toBe("provider-2")
    expect(next.models.providers[1].id).not.toBe("provider-2")
    expect(new Set(next.models.providers.map((row) => row.id)).size).toBe(2)
  })

  it("does not reuse a deleted provider id before that deletion is saved", () => {
    const onChange = vi.fn()
    const three: Settings = {
      ...base,
      models: {
        ...base.models,
        default: "default",
        providers: [
          base.models.providers[0],
          { ...base.models.providers[0], id: "provider-1", label: "Local endpoint", has_api_key: true },
          { ...base.models.providers[0], id: "provider-2", label: "Other endpoint" },
        ],
      },
    }
    const { rerender } = render(<ModelsTab settings={three} onChange={onChange} />)
    fireEvent.click(screen.getByRole("button", { name: "Remove Local endpoint" }))
    fireEvent.click(screen.getByRole("button", { name: "Remove provider" }))
    const remaining = onChange.mock.calls[0][0] as Settings
    rerender(<ModelsTab settings={remaining} onChange={onChange} />)
    fireEvent.click(screen.getByRole("button", { name: "Add a provider" }))
    const next = onChange.mock.calls[1][0] as Settings
    expect(next.models.providers.map((row) => row.id)).not.toContain("provider-1")
    expect(next.models.providers.at(-1)?.api_key).toBe("")
    expect(next.models.providers.at(-1)?.has_api_key).toBe(false)
  })

  it("opens a newly added provider so the blank row can be filled", () => {
    const onChange = vi.fn()
    const { rerender } = render(<ModelsTab settings={base} onChange={onChange} />)
    openDetails("Endpoint")
    fireEvent.click(screen.getByRole("button", { name: "Add a provider" }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers).toHaveLength(2)
    expect(next.models.providers[1].id).toBe("provider-1")
    expect(next.models.providers[1].api_mode).toBe("chat_completions")
    expect(next.models.providers[1].builtin_tools).toEqual([])
    rerender(<ModelsTab settings={next} onChange={onChange} />)
    expect(screen.getByRole("button", { name: "provider-1 details" })).toHaveAttribute(
      "aria-expanded",
      "true",
    )
    expect(screen.getByLabelText("Provider")).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Endpoint details" }),
    ).toHaveAttribute("aria-expanded", "false")
  })

  it("opens matching rows when search hits a field name", () => {
    render(<ModelsTab settings={base} onChange={vi.fn()} query="timeout" />)
    expect(screen.getByRole("button", { name: "Endpoint details" })).toHaveAttribute(
      "aria-expanded",
      "true",
    )
    expect(ownServices().getByLabelText("Request timeout (seconds)")).toBeTruthy()
    expect(screen.queryByLabelText("Base URL")).toBeNull()
  })

  it("says a live stream is not cut off", () => {
    render(<ModelsTab settings={base} onChange={vi.fn()} />)
    openDetails("Endpoint")
    expect(screen.getByText(/still streaming is not cut off/i)).toBeTruthy()
  })

  it("finds the independent first-byte wait through settings search", () => {
    const onChange = vi.fn()
    render(<ModelsTab settings={base} onChange={onChange} query="first-byte" />)
    const field = screen.getByLabelText("First-byte timeout (seconds)")
    expect(field).toHaveValue(0)
    expect(screen.queryByLabelText("Request timeout (seconds)")).not.toBeInTheDocument()
    fireEvent.change(field, { target: { value: "120" } })
    expect((onChange.mock.calls[0][0] as Settings).models.providers[0]).toMatchObject({
      first_byte_timeout_seconds: 120, timeout_seconds: 300,
    })
  })

  it("allows the user to collapse a provider after following a timeout link", () => {
    render(<ModelsTab settings={base} onChange={vi.fn()} focusKey="first_byte_timeout_seconds:default" />)
    expect(screen.getByLabelText("First-byte timeout (seconds)")).toBeVisible()
    openDetails("Endpoint")
    expect(screen.queryByLabelText("First-byte timeout (seconds)")).not.toBeInTheDocument()
  })

  it("fills the default-model dropdown from a discovered catalog", async () => {
    const onChange = vi.fn()
    render(<ModelsTab settings={base} onChange={onChange} />)
    openDetails("Endpoint")
    expect(screen.getByLabelText("Provider")).toBeTruthy()
    expect(screen.getByRole("button", { name: "Add a provider" })).toBeTruthy()
    expect(screen.getByLabelText("Default model")).toBeTruthy()
    fireEvent.click(ownServices().getByRole("button", { name: "Discover models" }))
    await waitFor(() => expect(onChange).toHaveBeenCalled())
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers[0].catalog).toEqual(["alpha", "beta"])
    expect(next.models.providers[0].model).toBe("alpha")
    expect(next.models.providers[0].model_context).toEqual({ alpha: 128000 })
  })

  it("toasts a failed listing instead of burying it under the Models heading", async () => {
    vi.mocked(api.discoverModels).mockRejectedValueOnce(
      new Error("provider: list models: connect: no route to host"),
    )
    const onChange = vi.fn()
    render(
      <>
        <ToastStack />
        <ModelsTab settings={base} onChange={onChange} />
      </>,
    )
    openDetails("Endpoint")
    await clickDiscover()
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent("Couldn't list models")
    expect(alert).toHaveTextContent("connect: no route to host")
    expect(onChange).not.toHaveBeenCalled()
    const page =
      screen.getByRole("heading", { name: "Models" }).parentElement
        ?.parentElement
    expect(page?.textContent ?? "").not.toMatch(/connect: no route to host/)
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }))
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("drops the listing toast when a later discover succeeds", async () => {
    vi.mocked(api.discoverModels)
      .mockRejectedValueOnce("provider: list models: endpoint refused")
      .mockResolvedValueOnce({ models: ["alpha"], context_windows: {} })
    const onChange = vi.fn()
    render(
      <>
        <ToastStack />
        <ModelsTab settings={base} onChange={onChange} />
      </>,
    )
    openDetails("Endpoint")
    await clickDiscover()
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "provider: list models: endpoint refused",
    )
    await clickDiscover()
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(onChange).toHaveBeenCalled()
  })

  it("lets a context window be typed when no catalog exists yet", () => {
    const onChange = vi.fn()
    render(<ModelsTab settings={base} onChange={onChange} />)
    openDetails("Endpoint")
    fireEvent.change(screen.getByLabelText("Context window (tokens)"), {
      target: { value: "256000" },
    })
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers[0].context_window).toBe(256000)
  })

  it("edits each catalog name's window instead of one number for the endpoint", () => {
    const onChange = vi.fn()
    const listed: Settings = {
      ...base,
      models: {
        ...base.models,
        providers: [
          {
            ...base.models.providers[0],
            model: "alpha",
            catalog: ["alpha", "beta"],
            model_context: { alpha: 128000 },
          },
        ],
      },
    }
    render(<ModelsTab settings={listed} onChange={onChange} />)
    openDetails("Endpoint")
    expect(screen.getByLabelText("alpha context window")).toHaveValue(128000)
    expect(screen.getByLabelText("beta context window")).toHaveValue(null)
    fireEvent.change(screen.getByLabelText("beta context window"), {
      target: { value: "32768" },
    })
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.models.providers[0].model_context).toEqual({
      alpha: 128000,
      beta: 32768,
    })
    expect(next.models.providers[0].context_window ?? 0).toBe(0)
    fireEvent.change(screen.getByLabelText("Fallback for other names"), {
      target: { value: "8000" },
    })
    expect(
      (onChange.mock.calls[1][0] as Settings).models.providers[0].context_window,
    ).toBe(8000)
  })

  it("asks before removing a provider", () => {
    const onChange = vi.fn()
    const two: Settings = {
      ...base,
      models: {
        default: "default",
        providers: [
          base.models.providers[0],
          {
            ...base.models.providers[0],
            id: "other",
            label: "Other",
            model: "beta",
            base_url: "http://other.invalid/v1",
          },
        ],
      },
    }
    render(<ModelsTab settings={two} onChange={onChange} />)
    fireEvent.click(screen.getByRole("button", { name: "Remove Other" }))
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Remove Other" }))
    fireEvent.click(screen.getByRole("button", { name: "Remove provider" }))
    expect(onChange).toHaveBeenCalled()
    expect((onChange.mock.calls[0][0] as Settings).models.providers.map((p) => p.id)).toEqual([
      "default",
    ])
  })
})

describe("current conversation model", () => {
  // Item 24: the Models page must describe the same effective model the
  // composer shows, including after the catalog drops or disables it.
  it("shows the stored model's alias and follows a conversation switch", () => {
    useApp.setState({
      meta: { product_mode: "local", default_provider: "gateway:fixture" } as Meta,
      models: [listed({ model: "alpha", label: "Alpha" }), listed({ model: "beta", label: "Beta alias" })],
      threads: [
        thread({ id: "th_1", model: "beta" }),
        thread({ id: "th_2", model: "alpha" }),
      ],
      activeId: "th_1",
    })
    render(<ModelsTab settings={base} onChange={vi.fn()} />)
    expect(within(currentModelRow()!).getByText("Beta alias")).toBeVisible()
    act(() => useApp.setState({ activeId: "th_2" }))
    expect(within(currentModelRow()!).getByText("Alpha")).toBeVisible()
  })

  it("keeps a retired model on both entries as unavailable", () => {
    useApp.setState({
      meta: { product_mode: "local", default_provider: "gateway:fixture" } as Meta,
      models: [listed({ model: "beta", label: "Beta alias" })],
      threads: [thread({ model: "retired" })],
      activeId: "th_1",
    })
    render(<>
      <ModelsTab settings={base} onChange={vi.fn()} />
      <ModelPicker models={useApp.getState().models} providerId="gateway:fixture" model="retired"
        label="Composer model" onChange={vi.fn()} />
    </>)
    const row = currentModelRow()!
    expect(within(row).getByText("retired")).toBeVisible()
    expect(row).toHaveTextContent("This model is not in the current list")
    const composer = screen.getByRole("button", { name: "Composer model" })
    expect(composer).toHaveTextContent("retired")
    expect(composer).toHaveAttribute("data-unavailable", "true")
  })

  it("follows the provider default while the conversation stores no name", () => {
    useApp.setState({
      meta: { product_mode: "local", default_provider: "gateway:fixture" } as Meta,
      models: [listed({ model: "other" }), listed({ model: "beta", label: "Beta alias", default: true })],
      threads: [thread({ model: "" })],
      activeId: "th_1",
    })
    render(<ModelsTab settings={base} onChange={vi.fn()} />)
    expect(within(currentModelRow()!).getByText("Beta alias")).toBeVisible()
  })

  it("stays out of the way without a conversation, without permission or during search", () => {
    useApp.setState({
      meta: { product_mode: "local", default_provider: "gateway:fixture" } as Meta,
      models: [listed()],
      threads: [],
      activeId: "",
    })
    const view = render(<ModelsTab settings={base} onChange={vi.fn()} />)
    expect(currentModelRow()).toBeNull()

    useApp.setState({ threads: [thread({ model: "beta" })], activeId: "th_1" })
    view.rerender(<ModelsTab settings={base} onChange={vi.fn()} query="model" />)
    expect(currentModelRow()).toBeNull()

    // A managed account cannot choose a model, so naming one here would
    // describe a decision it cannot make.
    const policy = { mode: "gateway", configurable: false } as Meta["model_policy"]
    useApp.setState({ meta: { product_mode: "fofa", model_policy: policy } as Meta })
    view.rerender(<ModelsTab settings={{ ...base, model_policy: policy }} onChange={vi.fn()} />)
    expect(currentModelRow()).toBeNull()
  })

  it.each([
    { state: "read-only", roleConfigurable: false },
    { state: "undiscovered", roleConfigurable: undefined },
    { state: "configurable", roleConfigurable: true },
  ])("agrees with the composer for a $state Gateway conversation capability", ({ roleConfigurable }) => {
    const policy: NonNullable<Meta["model_policy"]> = {
      mode: "gateway", configurable: true, ready: true, scope: "gateway:fixture",
      capabilities: roleConfigurable === undefined ? undefined : {
        authorized: true, available: true, configurable: true,
        capabilities: {
          conversation: { supported: true, available: true, configurable: roleConfigurable, endpoints: ["chat_completions"] },
        },
      },
    }
    const models = [listed({ model: "beta", label: "Catalog alias" })]
    useApp.setState({
      meta: {
        product_mode: "local", default_provider: "gateway:fixture", model_policy: policy,
        account_models: { state: "ready", models: 1, label: "Account label" },
      } as Meta,
      models,
      threads: [thread({ model: "beta" })],
      activeId: "th_1",
    })
    render(<>
      <ModelsTab settings={base} onChange={vi.fn()} />
      <ModelPicker models={models} providerId="gateway:fixture" model="beta"
        label="Composer model" onChange={vi.fn()} />
    </>)
    const composer = screen.getByRole("button", { name: "Composer model" })
    if (roleConfigurable) {
      expect(composer).toHaveTextContent("Catalog alias")
      expect(currentModelRow()).toHaveTextContent("Catalog alias")
    } else {
      expect(composer).toHaveTextContent("Account label")
      expect(currentModelRow()).toBeNull()
    }
  })
})
