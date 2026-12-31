import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { RealtimePanel } from "./realtime-panel"

const models = [
  { id: "1", source: "Gateway", model: "voice", configurable: true },
  { id: "2", source: "Gateway", model: "other", configurable: true },
]
it("shows no button without a grant or selector for locked roles and waits for explicit microphone consent", async () => {
  const issue = vi.fn()
  const { rerender } = render(<RealtimePanel locale="zh" models={[]} issue={issue} />)
  expect(screen.queryByRole("button", { name: "实时通话" })).toBeNull()
  rerender(<RealtimePanel locale="zh" models={[{...models[0], configurable: false}]} issue={issue} />)
  fireEvent.click(screen.getByRole("button", { name: "实时通话" }))
  expect(await screen.findByRole("region", { name: "实时通话" })).toHaveTextContent("开始通话")
  expect(screen.queryByRole("dialog")).toBeNull()
  expect(screen.getByRole("combobox", { name: "麦克风" })).toBeVisible()
  expect(screen.getByRole("combobox", { name: "摄像头" })).toBeVisible()
  expect(screen.getByRole("button", { name: "显示文字" })).toHaveAttribute("aria-pressed", "false")
  expect(screen.queryByRole("combobox", { name: "通话模型" })).toBeNull()
  expect(issue).not.toHaveBeenCalled()
  rerender(<RealtimePanel locale="zh" models={[]} issue={issue} />)
  await waitFor(() => expect(screen.queryByRole("region")).toBeNull())
})
it("allows a different authorized model and consumes native Back only while open", async () => {
  let back: (() => boolean) | undefined
  const uninstall = vi.fn()
  render(<RealtimePanel locale="en" models={models} issue={vi.fn()} installBack={f => { back = f; return uninstall }} />)
  fireEvent.click(screen.getByRole("button", { name: "Live call" }))
  const select = await screen.findByRole("combobox", { name: /Call model/ })
  fireEvent.change(select, { target: {value: "2"} })
  expect(select).toHaveValue("2")
  fireEvent.keyDown(select, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("region")).toBeNull())
  expect(back).toBeTypeOf("function")
  expect(uninstall).toHaveBeenCalled()
})

it("keeps elapsed time while minimized and stops capture immediately if the model goes away", async () => {
  const clock = vi.spyOn(Date,"now")
  const origin = Date.now()
  clock.mockReturnValue(origin)
  const close = vi.fn()
  const connect = vi.fn(async () => {})
  const issue = vi.fn(async () => ({url:"wss://gateway.test/v1/realtime?model=voice",value:"ek_"+"a".repeat(64),expires_at:Math.floor(origin/1000)+45}))
  const createNative = () => ({
    prepare:async (listen:(event:{type:"live"})=>void) => { connect.mockImplementation(async () => listen({type:"live"})) },
    connect,close,toolResult:vi.fn(),interrupt:vi.fn(),image:vi.fn(),mute:vi.fn(),screen:{start:vi.fn(),stop:vi.fn(),frame:vi.fn()},
  })
  try {
    const {rerender} = render(<RealtimePanel phone locale="en" models={models} createNative={createNative} issue={issue} />)
    const button = (name:string) => screen.getByRole("button",{name})
    fireEvent.click(button("Live call"))
    fireEvent.click(button("Start call"))
    await screen.findByText("00:00")
    // Never move End call under a finger when switching cameras.
    expect(button("Switch camera")).toBeDisabled()
    fireEvent.click(button("Minimize"))
    clock.mockReturnValue(origin + 17000)
    fireEvent.click(button("Go ahead"))
    expect(await screen.findByText("00:17")).toBeVisible()
    expect(issue).toHaveBeenCalledTimes(1)
    rerender(<RealtimePanel locale="en" models={[models[1]]} createNative={createNative} issue={issue} />)
    await waitFor(() => expect(close).toHaveBeenCalledTimes(1))
  } finally {
    clock.mockRestore()
  }
})
