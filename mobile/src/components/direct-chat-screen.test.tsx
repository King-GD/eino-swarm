import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { streamCompletion } from "@/lib/openai-client"
import { DirectChatScreen } from "./direct-chat-screen"
import { maxAttachmentBytes } from "@/lib/attachments"
import { saveProviders, type DirectProvider } from "@/lib/direct-provider"
import { loadThreads, saveThreads, type DirectThread } from "@/lib/direct-threads"
import { setLocale, t } from "@/lib/i18n"
import { ModelCallError, type StreamPiece, type WireTurn } from "@/lib/openai-wire"

const provider: DirectProvider = {
  id: "p-1",
  label: "Desk",
  baseURL: "https://endpoint.invalid/v1",
  apiKey: "",
  api: "chat",
  model: "one",
  catalog: ["one", "two"],
  timeoutSeconds: 300,
}

function harness(complete: typeof streamCompletion = async (input) => {
  input.onDelta({ text: "pong", reasoning: "" })
}) {
  saveProviders([provider])
  return render(
    <DirectChatScreen
      hosts={[]}
      activeFingerprint=""
      path="relay"
      providers={[provider]}
      onSelectHost={vi.fn()}
      onAddHost={vi.fn()}
      onUnlink={vi.fn()}
      onModels={vi.fn()}
      complete={complete}
    />,
  )
}

describe("DirectChatScreen", () => {
  it("shows approved gateway activity and parameters before the answer arrives", async () => {
    setLocale("en")
    let finish!: () => void
    const paused = new Promise<void>((resolve) => { finish = resolve })
    harness(async (input) => {
      input.onTool?.({ id: "lookup", name: "Organization lookup", status: "running", gatewayActivity: true, args: '{"organization":"Sample Industries"}', text: "Look up Sample Industries" })
      input.onTool?.({ id: "lookup-fallback", name: "Secondary lookup", status: "running", gatewayActivity: true, args: '{"limit":20,"company":"Sample Industries","region":"Sample Region"}', text: "" })
      input.onTool?.({ id: "review", name: "Account review", status: "running", gatewayActivity: true, args: "", text: "Analyzing request" })
      await paused
      input.onTool?.({ id: "review", name: "Account review", status: "completed", gatewayActivity: true, args: "", text: "" })
      input.onDelta({ text: "Done", reasoning: "" })
    })
    try {
      fireEvent.change(screen.getByLabelText("Message"), { target: { value: "Use the tools" } })
      fireEvent.click(screen.getByRole("button", { name: "Send" }))
      expect(await screen.findByText("Organization lookup · Look up Sample Industries · organization: Sample Industries · In progress")).toBeVisible()
      expect(screen.queryByText('{"organization":"Sample Industries"}')).toBeNull()
      expect(screen.getByText("Secondary lookup · In progress")).toBeVisible()
      const details = screen.getByText("Tool input").closest("details")!
      expect(details).not.toHaveAttribute("open")
      expect(details).toHaveTextContent('{"limit":20,"company":"Sample Industries","region":"Sample Region"}')
      expect(screen.getByText("Account review · Analyzing request · In progress")).toBeVisible()
    } finally {
      await act(async () => { finish() })
    }
    expect(await screen.findByText("Done")).toBeVisible()
    expect(screen.queryByText(/Account review.*Completed/)).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Execution details" }))
    expect(screen.getByText(/Account review.*Completed/)).toBeVisible()
  })

  it("moves a new chat onto a remaining endpoint when the selected one is removed", () => {
    setLocale("en")
    const keep: DirectProvider = {
      ...provider,
      id: "p-keep",
      label: "Keep",
      model: "two",
      catalog: ["two"],
    }
    const view = render(
      <DirectChatScreen
        hosts={[]}
        activeFingerprint=""
        path="relay"
        providers={[provider, keep]}
        onSelectHost={vi.fn()}
        onAddHost={vi.fn()}
        onUnlink={vi.fn()}
        onModels={vi.fn()}
      />,
    )
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent("one")
    view.rerender(
      <DirectChatScreen
        hosts={[]}
        activeFingerprint=""
        path="relay"
        providers={[keep]}
        onSelectHost={vi.fn()}
        onAddHost={vi.fn()}
        onUnlink={vi.fn()}
        onModels={vi.fn()}
      />,
    )
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent("two")
    expect(screen.queryByText(t("account.sourceUnavailable"))).not.toBeInTheDocument()
  })

  it("keeps an open chat on a removed endpoint instead of switching it", async () => {
    setLocale("en")
    const keep: DirectProvider = {
      ...provider,
      id: "p-keep",
      label: "Keep",
      model: "two",
      catalog: ["two"],
    }
    const view = render(
      <DirectChatScreen
        hosts={[]}
        activeFingerprint=""
        path="relay"
        providers={[provider, keep]}
        onSelectHost={vi.fn()}
        onAddHost={vi.fn()}
        onUnlink={vi.fn()}
        onModels={vi.fn()}
        complete={async (input) => {
          input.onDelta({ text: "pong", reasoning: "" })
        }}
      />,
    )
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "start" } })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await screen.findByText("pong")
    view.rerender(
      <DirectChatScreen
        hosts={[]}
        activeFingerprint=""
        path="relay"
        providers={[keep]}
        onSelectHost={vi.fn()}
        onAddHost={vi.fn()}
        onUnlink={vi.fn()}
        onModels={vi.fn()}
        complete={async (input) => {
          input.onDelta({ text: "pong", reasoning: "" })
        }}
      />,
    )
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent("one")
    expect(screen.getByText(t("account.sourceUnavailable"))).toBeInTheDocument()
  })

  it("returns to a remaining endpoint after viewing history whose endpoint was removed", async () => {
    setLocale("en")
    const keep: DirectProvider = { ...provider, id: "p-keep", model: "two", catalog: ["two"] }
    const history: DirectThread = {
      id: "c-history",
      title: "Saved history",
      providerId: provider.id,
      model: provider.model,
      reasoning: "",
      updatedAt: 1,
      messages: [
        { id: "m-user", role: "user", text: "original question" },
        { id: "m-answer", role: "assistant", text: "original answer" },
      ],
    }
    saveThreads([history])
    const savedHistory = localStorage.getItem("zwai.phone.directThreads")
    const original = loadThreads()[0]
    const complete = vi.fn(async (input: Parameters<typeof streamCompletion>[0]) => {
      input.onDelta({ text: "new answer", reasoning: "" })
    })
    const remaining = [keep]
    const chat = (providers: DirectProvider[]) => (
      <DirectChatScreen
        hosts={[]}
        activeFingerprint=""
        path="relay"
        providers={providers}
        onSelectHost={vi.fn()}
        onAddHost={vi.fn()}
        onUnlink={vi.fn()}
        onModels={vi.fn()}
        complete={complete}
      />
    )
    const view = render(chat([provider, keep]))
    view.rerender(chat(remaining))
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent(keep.model)

    fireEvent.click(screen.getByRole("button", { name: t("home.open", { title: history.title }) }))
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent(provider.model)
    expect(screen.getByText(t("account.sourceUnavailable"))).toBeInTheDocument()
    expect(localStorage.getItem("zwai.phone.directThreads")).toBe(savedHistory)

    // Reading a preserved conversation must not make a new draft use its removed source.
    fireEvent.click(screen.getByRole("button", { name: t("thread.back") }))
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByLabelText(t("composer.model"))).toHaveTextContent(keep.model)
    expect(screen.queryByText(t("account.sourceUnavailable"))).not.toBeInTheDocument()
    fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "new request" } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    await screen.findByText("new answer")
    expect(complete).toHaveBeenCalledTimes(1)
    expect(complete.mock.calls[0][0]).toMatchObject({ provider: { id: keep.id }, model: keep.model })
    expect(loadThreads().find((row) => row.id === history.id)).toEqual(original)
    expect(loadThreads().find((row) => row.id !== history.id)).toMatchObject({ providerId: keep.id, model: keep.model })
  })

  it.each([
    ["gateway_login_required", "Sign in to the Gateway to use cloud Web tools, or switch Web tools off for ordinary model chat."],
    ["gateway_access_denied", "Account access could not be confirmed. Refresh or sign in again."],
    ["cloud_tools_model_unsupported", "This model does not support function tools. Switch Web tools off or choose a model that supports tools, then retry."],
  ])("explains %s with a recoverable Web setting action", async (code, message) => {
    setLocale("en")
    harness(async () => { throw new ModelCallError(code, "http") })
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "start" } })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(await screen.findByText(message)).toBeVisible()
    expect(screen.queryByText(code)).not.toBeInTheDocument()
    expect(screen.getByLabelText("Message")).toBeEnabled()
  })

  it("aborts a streaming reply from the composer and retains received text without an error", async () => {
    setLocale("en")
    let signal: AbortSignal | undefined
    harness(async (input) => {
      signal = input.signal
      input.onDelta({ text: "received text", reasoning: "" })
      await new Promise<void>((_resolve, reject) => {
        input.signal?.addEventListener("abort", () => reject(new ModelCallError("abort", "abort")), { once: true })
      })
    })
    fireEvent.change(screen.getByLabelText("Message"), { target: { value: "start" } })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await screen.findByText("received text")
    const form = within(screen.getByLabelText("Message").closest("form")!)
    const stop = form.getByRole("button", { name: "Stop" })
    expect(stop).toBeEnabled()
    fireEvent.click(stop)
    await waitFor(() => expect(screen.getByLabelText("Message")).toBeEnabled())
    expect(signal?.aborted).toBe(true)
    expect(screen.getByText("received text")).toBeVisible()
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
    expect(form.getByRole("button", { name: "Send" })).toBeDisabled()
    expect(form.queryByRole("button", { name: "Stop" })).not.toBeInTheDocument()
  })

  it("offers the saved models and thinking levels, then shows the reply", async () => {
    setLocale("en")
    const complete = vi.fn(async (input: { onDelta: (piece: StreamPiece) => void }) => {
      input.onDelta({ text: "pong", reasoning: "because" })
    })
    harness(complete)
    expect(screen.getByRole("tab", { name: t("chat.tab") })).toHaveAttribute("aria-selected", "true")
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    fireEvent.click(screen.getByRole("button", { name: t("composer.model") }))
    expect(screen.getByRole("radio", { name: "one" })).toHaveAttribute("aria-checked", "true")
    expect(screen.getByRole("radio", { name: "two" })).toBeInTheDocument()
    fireEvent.keyDown(window, { key: "Escape" })
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    fireEvent.click(screen.getByRole("button", { name: t("composer.thinking") }))
    fireEvent.click(screen.getByRole("radio", { name: t("reason.high") }))
    fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "ping" } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    await waitFor(() => expect(screen.getByText("pong")).toBeInTheDocument())
    expect(screen.queryByTestId("phone-thought")).not.toBeInTheDocument()
    expect(screen.queryByTestId("work-fold")).not.toBeInTheDocument()
    expect(screen.queryByTestId("phone-thought")).not.toBeInTheDocument()
    expect(screen.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(screen.getByTestId("phone-thought-toggle"))
    expect(screen.getByTestId("phone-thought")).toHaveTextContent("because")
    expect(complete.mock.calls[0]?.[0]).toMatchObject({ model: "one", reasoning: "high" })
  })

  it("sends an image and a text file with the turn", async () => {
    setLocale("en")
    const complete = vi.fn(async (input: { onDelta: (piece: StreamPiece) => void; turns: WireTurn[] }) => {
      input.onDelta({ text: "saw", reasoning: "" })
    })
    harness(complete)
    const image = new File([Uint8Array.from([1, 2, 3])], "shot.png", { type: "image/png" })
    const notes = new File(["alpha"], "notes.txt", { type: "text/plain" })
    fireEvent.change(screen.getByTestId("file-input"), { target: { files: [image, notes] } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    await waitFor(() => expect(complete).toHaveBeenCalled())
    const turns = complete.mock.calls[0]?.[0].turns ?? []
    const kinds = turns[0]?.parts.map((part) => part.kind)
    expect(kinds).toContain("image")
    expect(turns[0]?.parts.some((part) => part.kind === "text" && part.text.includes("alpha"))).toBe(true)
    expect(screen.getAllByText("shot.png").length).toBeGreaterThan(0)
    expect(screen.getByText("saw")).toBeInTheDocument()
  })

  it("keeps the draft and says when a file is too large", async () => {
    setLocale("en")
    const complete = vi.fn()
    harness(complete)
    const big = new File([new Uint8Array(8)], "big.bin", { type: "application/octet-stream" })
    Object.defineProperty(big, "size", { value: maxAttachmentBytes + 1 })
    fireEvent.change(screen.getByTestId("file-input"), { target: { files: [big] } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    await waitFor(() => expect(screen.getByText(t("chat.tooBig"))).toBeInTheDocument())
    expect(complete).not.toHaveBeenCalled()
    expect(screen.getByText("big.bin")).toBeInTheDocument()
  })

  it("stops a live reply when leaving, so the composer is not stuck", async () => {
    setLocale("en")
    const complete = vi.fn(
      (input: { signal?: AbortSignal; onDelta: (piece: StreamPiece) => void; turns: WireTurn[] }) =>
        new Promise<void>((_resolve, reject) => {
          if (input.signal?.aborted) {
            reject(new ModelCallError("abort", "abort"))
            return
          }
          input.signal?.addEventListener("abort", () => {
            reject(new ModelCallError("abort", "abort"))
          })
        }),
    )
    harness(complete)
    fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "ping" } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    const back = await screen.findByRole("button", { name: t("thread.back") })
    expect(within(screen.getByTestId("message-composer")).getByRole("button", { name: t("thread.stop") })).toBeEnabled()
    expect(within(screen.getByRole("banner")).queryByRole("button", { name: t("thread.stop") })).toBeNull()
    fireEvent.click(back)
    await waitFor(() => expect(screen.getByLabelText(t("thread.message"))).toBeEnabled())
    expect(screen.queryByRole("button", { name: t("thread.stop") })).not.toBeInTheDocument()
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
    fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "again" } })
    expect(screen.getByRole("button", { name: t("thread.send") })).toBeEnabled()
  })

  it("shows the thought while the reply is still arriving", async () => {
    setLocale("en")
    let release!: () => void
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    let finish!: () => void
    const endOfStream = new Promise<void>(resolve => { finish = resolve })
    const encoder = new TextEncoder()
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        const stream = new ReadableStream({
          async start(controller) {
            controller.enqueue(
              encoder.encode('data: {"choices":[{"delta":{"reasoning_content":"Earlier detail.\\nbecause"}}]}\n\n'),
            )
            await gate
            controller.enqueue(
              encoder.encode('data: {"choices":[{"delta":{"content":"pong"}}]}\n\n'),
            )
            await endOfStream
            controller.enqueue(encoder.encode('data: [DONE]\n\n'))
            controller.close()
          },
        })
        return new Response(stream)
      }),
    )
    try {
      harness(streamCompletion)
      fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "ping" } })
      fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
      await waitFor(() => expect(screen.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false"))
      expect(screen.getByTestId("marquee")).toHaveTextContent("because")
      expect(screen.getByTestId("marquee")).not.toHaveTextContent("Earlier detail.")
      expect(screen.queryByText("pong")).not.toBeInTheDocument()
      expect(screen.queryByTestId("phone-thought")).not.toBeInTheDocument()
      fireEvent.click(screen.getByTestId("phone-thought-toggle"))
      expect(screen.getByTestId("phone-thought")).toHaveTextContent("Earlier detail.")
      release()
      expect(await screen.findByText("pong")).toBeVisible()
      expect(screen.getByTestId("phone-thought")).toHaveTextContent("Earlier detail.")
      finish()
      await screen.findByRole("button", { name: t("thread.send") })
      expect(screen.getByText("pong")).toBeVisible()
      expect(screen.queryByTestId("work-fold")).not.toBeInTheDocument()
      expect(screen.queryByTestId("marquee")).not.toBeInTheDocument()
      expect(screen.queryByTestId("phone-thought")).not.toBeInTheDocument()
      expect(screen.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
      fireEvent.click(screen.getByTestId("phone-thought-toggle"))
      expect(screen.getByTestId("phone-thought").textContent).toBe("Earlier detail.\nbecause")
    } finally {
      release()
      finish()
      vi.unstubAllGlobals()
    }
  })

  it("shows the endpoint's refusal on the reply", async () => {
    setLocale("en")
    const complete = vi.fn(async () => {
      throw new ModelCallError("nope", "http")
    })
    harness(complete)
    fireEvent.change(screen.getByLabelText(t("thread.message")), { target: { value: "ping" } })
    fireEvent.click(screen.getByRole("button", { name: t("thread.send") }))
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("nope"))
  })

  it("retries the latest saved failure with its original input and only the preceding history", async () => {
    setLocale("en")
    saveThreads([{
      id: "c-failed", title: "Saved failures", providerId: provider.id, model: provider.model, reasoning: "", updatedAt: 1,
      messages: [
        { id: "user-1", role: "user", text: "Earlier question" },
        { id: "failed-1", role: "assistant", text: "", error: "Earlier failure" },
        { id: "user-2", role: "user", text: "Try again question" },
        { id: "failed-2", role: "assistant", text: "Incomplete output", error: "Latest failure" },
      ],
    }])
    const complete = vi.fn<typeof streamCompletion>(async (input) => input.onDelta({ text: "Recovered", reasoning: "" }))
    harness(complete)
    fireEvent.click(screen.getByRole("button", { name: t("home.open", { title: "Saved failures" }) }))
    fireEvent.click(screen.getByRole("button", { name: "Retry" }))
    await screen.findByText("Recovered")
    expect(complete).toHaveBeenCalledTimes(1)
    expect(complete.mock.calls[0][0].turns).toEqual([
      { role: "user", parts: [{ kind: "text", text: "Earlier question" }] },
      { role: "user", parts: [{ kind: "text", text: "Try again question" }] },
    ])
    expect(screen.getByText("Earlier failure")).toBeVisible()
    expect(screen.queryByText("Incomplete output")).not.toBeInTheDocument()
    expect(loadThreads()[0].messages.filter((item) => item.role === "user").map((item) => item.id)).toEqual(["user-1", "user-2"])
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument()
  })

  it("preserves image bytes when editing a direct message still in the session", async () => {
    setLocale("en")
    const complete = vi.fn<typeof streamCompletion>(async (input) => {
      input.onDelta({ text: "Received image", reasoning: "" })
    })
    harness(complete)
    const png = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEklEQVR4nGP4bySgcOYDAwoFAF/KCVhRsx0PAAAAAElFTkSuQmCC"
    const image = new File([Uint8Array.from(atob(png), (char) => char.charCodeAt(0))], "shot.png", { type: "image/png" })
    fireEvent.change(screen.getByTestId("file-input"), { target: { files: [image] } })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await screen.findByText("Received image")
    fireEvent.click(screen.getByRole("button", { name: "Edit message" }))
    expect(within(screen.getByRole("form", { name: "Edit message" })).getByText("shot.png")).toBeVisible()
    fireEvent.change(screen.getByRole("textbox", { name: "Edit message" }), { target: { value: "Add a caption" } })
    fireEvent.click(screen.getByRole("button", { name: "Resend" }))
    await waitFor(() => expect(complete).toHaveBeenCalledTimes(2))
    expect(complete.mock.calls[1][0].turns).toEqual([{
      role: "user", parts: [
        { kind: "text", text: "Add a caption" },
        { kind: "image", mediaType: "image/png", dataUrl: "data:image/png;base64," + png },
      ],
    }])
    expect(loadThreads()[0].messages.map((item) => item.role)).toEqual(["user", "assistant"])
  })

  it("keeps retry and resend from silently dropping a saved message's attachments", () => {
    setLocale("en")
    saveThreads([{
      id: "c-attachment", title: "Saved attachment", providerId: provider.id, model: provider.model, reasoning: "", updatedAt: 1,
      messages: [
        { id: "original", role: "user", text: "Read this", attachments: [{ name: "attachment.pdf", kind: "file" }] },
        { id: "failure", role: "assistant", text: "", error: "Network failure" },
      ],
    }])
    const complete = vi.fn()
    harness(complete)
    fireEvent.click(screen.getByRole("button", { name: t("home.open", { title: "Saved attachment" }) }))
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled()
    expect(screen.getByText(t("chat.repeatAttachmentsMissing"))).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: "Edit message" }))
    expect(screen.getByRole("button", { name: "Resend" })).toBeDisabled()
    expect(complete).not.toHaveBeenCalled()
  })

  it.each(["guard", "filtered"])("renders a %s safety refusal without offering to repeat it", async (mode) => {
    setLocale("en")
    const fetchMock = vi.fn(async () => mode === "guard"
      ? Response.json({ error: { code: "prompt_attack_blocked", message: "Private guard detail" } }, { status: 403 })
      : new Response('data: {"type":"error","code":"server_error","message":"the model response was stopped by content filtering"}\n\n', {
        headers: { "Content-Type": "text/event-stream" },
      }))
    vi.stubGlobal("fetch", fetchMock)
    try {
      harness(streamCompletion)
      fireEvent.change(screen.getByRole("textbox", { name: "Message" }), { target: { value: "Original request" } })
      fireEvent.click(screen.getByRole("button", { name: "Send" }))
      expect(await screen.findByRole("alert")).toHaveTextContent(t("generation.requestBlocked"))
      expect(fetchMock).toHaveBeenCalledTimes(1)
      expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument()
      expect(screen.getByRole("button", { name: "Edit message" })).toBeEnabled()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
