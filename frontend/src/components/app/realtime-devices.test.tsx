import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { RealtimePanel } from "./realtime-panel"

afterEach(() => vi.unstubAllGlobals())

function setup(preferredMic = "expired") {
  const models = [{ id: "1", source: "Gateway", model: "voice", configurable: false }]
  const issue = vi.fn()
  let visible = false
  const stop = vi.fn(() => { visible = false })
  const track = { stop, label: "Internal", readyState: "live" }
  const stream = { getTracks: () => [track], getAudioTracks: () => [track] } as unknown as MediaStream
  const getUserMedia = vi.fn(async () => { visible = true; return stream })
  const enumerateDevices = vi.fn(async () => visible ? [
    { kind: "audioinput", label: "Internal", deviceId: "built-in" },
    { kind: "audioinput", label: "Camera 100-Audio", deviceId: "external" },
  ] : [{ kind: "audioinput", label: "", deviceId: "" }])
  const mediaDevices = Object.assign(new EventTarget(), { getUserMedia, enumerateDevices })
  vi.stubGlobal("navigator", { mediaDevices })
  render(<RealtimePanel locale="zh" models={models} issue={issue} preferredMic={preferredMic} />)
  const button = (name: string) => screen.getByRole("button", { name })
  const open = () => fireEvent.click(button("实时通话"))
  open()
  const access = () => screen.findByRole("button", { name: "查看麦克风列表" })
  return { open, button, access, issue, stop, getUserMedia, stream, mediaDevices }
}

it("asks before inspecting masked microphones and blocks an obsolete choice until reselected", async () => {
  const { button, access, issue, stop, getUserMedia } = setup()
  const show = await access()
  expect(screen.queryByRole("switch", { name: "语音打断" })).toBeNull()
  expect(screen.queryByText("已选设备")).toBeNull()
  expect(button("开始通话")).toBeDisabled()
  expect(getUserMedia).not.toHaveBeenCalled()
  fireEvent.click(show)
  await screen.findByRole("option", { name: "Camera 100-Audio" })
  expect(getUserMedia).toHaveBeenCalledWith({ audio: true, video: false })
  expect(stop).toHaveBeenCalledOnce()
  expect(screen.getByText(/之前的麦克风不可用/)).toBeVisible()
  expect(button("开始通话")).toBeDisabled()
  fireEvent.change(screen.getByRole("combobox", { name: "麦克风" }), { target: { value: "external" } })
  expect(button("开始通话")).toBeEnabled()
  expect(screen.queryByText(/之前的麦克风不可用/)).toBeNull()
  expect(issue).not.toHaveBeenCalled()
})

it("keeps a matching microphone and offers a clear retry after access was denied", async () => {
  const { access, button, issue, getUserMedia } = setup("external")
  getUserMedia.mockRejectedValueOnce(new DOMException("blocked", "NotAllowedError"))
  fireEvent.click(await access())
  expect(await screen.findByText(/允许使用麦克风/)).toBeVisible()
  expect(button("开始通话")).toBeDisabled()
  fireEvent.click(await access())
  await waitFor(() => expect(screen.getByRole("combobox", {name:"麦克风"})).toHaveValue("external"))
  expect(button("开始通话")).toBeEnabled()
  expect(issue).not.toHaveBeenCalled()
})

it("releases a permission grant that arrives after closing and reopening the panel", async () => {
  const { open, button, access, issue, stream, stop, getUserMedia } = setup()
  let finish!: (stream: MediaStream) => void
  getUserMedia.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  fireEvent.click(await access())
  fireEvent.click(button("关闭"))
  open()
  await act(async () => finish(stream))
  expect(stop).toHaveBeenCalledOnce()
  expect(await access()).toBeEnabled()
  expect(issue).not.toHaveBeenCalled()
})

it("rechecks a disconnected microphone before dialing and allows an explicit system default", async () => {
  const { button, access, mediaDevices, issue } = setup("external")
  fireEvent.click(await access())
  await screen.findByRole("option", { name: "Camera 100-Audio" })
  // Re-masking on release must not undo a successful enumeration.
  await act(async () => { mediaDevices.dispatchEvent(new Event("devicechange")) })
  expect(button("开始通话")).toBeEnabled()
  mediaDevices.enumerateDevices.mockResolvedValue([{ kind: "audioinput", deviceId: "built-in", label: "Internal" }])
  await act(async () => { mediaDevices.dispatchEvent(new Event("devicechange")) })
  expect(button("开始通话")).toBeDisabled()
  expect(screen.queryByRole("option", { name: "Camera 100-Audio" })).toBeNull()
  const mic = screen.getByRole("combobox", { name: "麦克风" })
  fireEvent.change(mic, { target: { value: "" } })
  expect(mic).toHaveValue("")
  expect(button("开始通话")).toBeEnabled()
  expect(issue).not.toHaveBeenCalled()
})
