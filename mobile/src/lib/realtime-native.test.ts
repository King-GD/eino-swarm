import { expect, it, vi } from "vitest"
import { createNativeCall, type NativeEvent } from "./realtime-native"
import { RealtimeCall, type CallState } from "../../../frontend/src/lib/realtime-call"

function fixture(run?: import("../../../frontend/src/lib/realtime-functions").ToolRunner) {
  let listener: (value: NativeEvent) => void = () => {}
  const remove = vi.fn(async () => {})
  const op = () => vi.fn(async () => {})
  const plugin = {
    addListener: vi.fn(async (_: string, callback: typeof listener) => { listener = callback; return { remove } }),
    prepare: op(), toolResult: op(), connect: op(), mute: op(), interrupt: op(), close: op(), image: op(), heartbeat: op(),
    startScreen: op(), frame: vi.fn(async () => ({ image: "data:image/jpeg;base64,/9j/" })), stopScreen: op(),
  }
  const states: CallState[] = []
  const native = createNativeCall(plugin, "one")
  const call = new RealtimeCall(state => states.push(state), undefined, native, undefined, run)
  const notify = (event: NativeEvent) => listener(event)
  return { call, plugin, states, notify, remove }
}

const ticket = { url: "wss://gate.test/v1/realtime?model=voice", value: "ek_" + "a".repeat(64), expires_at: 2000000000 }

it("starts native audio only for the current call and never forwards a persistent credential", async () => {
  const { call, states, plugin, notify, remove } = fixture()
  const issue = vi.fn(async () => ticket)
  await call.start("voice", issue)
  expect(plugin.prepare).toHaveBeenCalledWith({ id: "one" })
  expect(plugin.prepare.mock.invocationCallOrder[0]).toBeLessThan(issue.mock.invocationCallOrder[0])
  expect(plugin.connect).toHaveBeenCalledWith({ id: "one", url: ticket.url, ticket: ticket.value, model: "voice" })
  notify({ id: "earlier", type: "live" })
  expect(states.at(-1)?.phase).toBe("connecting")
  notify({ id: "one", type: "live" })
  notify({ id: "one", type: "state", speaking: true, caption: "正在回答" })
  expect(states.at(-1)).toMatchObject({ phase: "live", speaking: true, caption: "正在回答" })
  call.interrupt()
  call.mute()
  expect(plugin.interrupt).toHaveBeenCalledWith({ id: "one" })
  expect(plugin.mute).toHaveBeenCalledWith({ id: "one", muted: true })
  expect(plugin.startScreen).not.toHaveBeenCalled()
  await call.video.enable("screen")
  expect(call.video.sharingInBackground).toBe(true)
  notify({ id: "one", type: "screenEnded" })
  expect(call.video.sharingInBackground).toBe(false)
  call.stop()
  notify({ id: "one", type: "live" })
  expect(states.at(-1)?.phase).toBe("stopped")
  expect(plugin.close).toHaveBeenCalledTimes(1)
  expect(remove).toHaveBeenCalledTimes(1)
})

it("closes the native path on denied permission, invalid tickets, revocation or late grants", async () => {
  const failed = fixture()
  failed.plugin.prepare.mockRejectedValueOnce(new Error("permission"))
  const issue = vi.fn(async () => ticket)
  await failed.call.start("voice", issue)
  expect(issue).not.toHaveBeenCalled()
  expect(failed.states.at(-1)?.error).toBe("permission")
  const invalid = fixture()
  await invalid.call.start("voice", async () => ({ ...ticket, value: "persistent" }))
  expect(invalid.plugin.connect).not.toHaveBeenCalled()
  expect(invalid.plugin.close).toHaveBeenCalled()
  const denied = fixture()
  await denied.call.start("voice", issue)
  denied.notify({ id: "one", type: "ended", error: "access" })
  expect(denied.states.at(-1)).toMatchObject({ phase: "stopped", error: "access" })
  const closed = fixture()
  const pending = closed.call.start("voice", issue)
  closed.call.stop()
  await pending
  expect(closed.plugin.connect).not.toHaveBeenCalled()
  expect(closed.remove).toHaveBeenCalledTimes(1)
})

it("negotiates phone tools, requires approval, returns one matching result and ignores old sockets", async () => {
  const run = vi.fn(async () => "weather")
  const tools = [{ type: "function", name: "web_search", description: "Search", parameters: { properties: { query: { type: "string" } }, required: ["query"] } }]
  const issue = async () => ({ ...ticket, instructions: "短句", tools, tool_session: "private" })
  const proposal = { type: "function" as const, id: "one", name: "web_search", call_id: "abc", arguments: '{"query":"今天"}' }
  for (const enabled of [false, true]) {
    const { call, plugin, notify, states } = fixture(run)
    await call.start("voice", issue)
    expect(plugin.connect).toHaveBeenCalledWith({ id: "one", url: ticket.url, ticket: ticket.value, model: "voice", tools, instructions: "短句" })
    notify({ type: "live", id: "one", toolsEnabled: enabled })
    notify({ ...proposal, id: "previous" })
    expect(states.at(-1)?.task).toBeUndefined()
    notify(proposal)
    expect(run).not.toHaveBeenCalled()
    if (!enabled) {
      expect(states.at(-1)?.task).toBeUndefined()
      call.stop()
      continue
    }
    expect(states.at(-1)?.task).toEqual({ phase: "confirm", task: 'web_search {"query":"今天"}' })
    await call.functions?.approve()
    notify(proposal)
    expect(plugin.toolResult).toHaveBeenCalledWith({ id: "one", callId: "abc", output: "weather" })
    expect(plugin.toolResult).toHaveBeenCalledTimes(1)
    notify({ ...proposal, call_id: "deny" })
    call.functions?.dismiss()
    expect(plugin.toolResult).toHaveBeenLastCalledWith({ id: "one", callId: "deny", output: '{"error":"declined"}' })
    notify({ ...proposal, call_id: "later" })
    call.stop()
    await call.functions?.approve()
    expect(run).toHaveBeenCalledTimes(1)
  }
})
