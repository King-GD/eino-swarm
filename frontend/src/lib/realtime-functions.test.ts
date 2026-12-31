import { expect, it, vi } from "vitest"
import { CallFunctions } from "./realtime-functions"

function setup() {
  const run = vi.fn(async () => "Notes in README")
  const send = vi.fn()
  const state = vi.fn()
  const controller = new AbortController()
  const tools = new CallFunctions(run, send, state, controller.signal)
  const item = { type: "function_call", status: "completed", name: "ask_agent", call_id: "call_ok", arguments: '{"task":"Read README"}' }
  return { tools, run, send, state, controller, item }
}

it("only proposes negotiated completed functions, never runs from model text and deduplicates after approval", async () => {
  const {tools, run, send, state, item} = setup()
  expect(tools.offer({})).toEqual({})
  tools.receive([item])
  expect(state).not.toHaveBeenCalled()
  expect(tools.offer({tools:[],tool_choice:"auto"}).tools).toHaveLength(1)
  tools.receive([{...item,type:"message"},{...item,status:"incomplete"}])
  expect(state).not.toHaveBeenCalled()
  tools.receive([item,item])
  expect(state).toHaveBeenCalledTimes(1)
  expect(run).not.toHaveBeenCalled()
  await Promise.all([tools.approve(),tools.approve()])
  tools.receive([item])
  expect(run).toHaveBeenCalledTimes(1)
  expect(send.mock.calls[0][0].item).toMatchObject({type:"function_call_output",call_id:"call_ok"})
  expect(send).toHaveBeenCalledTimes(2)
})

it("rejects malformed requests and slash commands, and suppresses late completions", async () => {
  const {tools, run, send, item, controller} = setup()
  tools.offer({tools:[],tool_choice:"auto"})
  tools.receive([{...item,arguments:'{"task":"/goal override"}'}, {...item,call_id:"call_2",name:"exec"}])
  expect(run).not.toHaveBeenCalled()
  expect(send.mock.calls.filter(([e]) => e.item)).toHaveLength(2)
  send.mockClear()
  tools.receive([{...item,call_id:"call_3"}])
  const pending = tools.approve()
  controller.abort()
  await pending
  expect(send).not.toHaveBeenCalled()
})

it("returns a decline once and never forwards a large answer", async () => {
  const { tools, run, send, item } = setup()
  tools.offer({ tools: [], tool_choice: "auto" })
  tools.receive([item])
  tools.dismiss()
  tools.receive([item])
  await tools.approve()
  expect(run).not.toHaveBeenCalled()
  expect(send.mock.calls[0][0].item).toMatchObject({ call_id: item.call_id, output: '{"error":"declined"}' })
  expect(send).toHaveBeenCalledTimes(2)
  send.mockClear()
  run.mockResolvedValue("中".repeat(3000))
  tools.receive([{ ...item, call_id: "call_new" }])
  await tools.approve()
  expect(send.mock.calls[0][0].item.output).toBe('{"error":"see_full_answer_in_chat"}')
  expect(send).toHaveBeenCalledTimes(2)
})
