import { expect, it, vi } from "vitest"
import { CallFunctions } from "./realtime-functions"

const session = { tools: [], tool_choice: "auto" }
const ticket = { tool_session: "local", tools: [{ type: "function", name: "read", description: "Read", parameters: {
  type: "object", properties: { file_path: { type: "string" } }, required: ["file_path"], additionalProperties: false,
} }] }
const item = { type: "function_call", status: "completed", call_id: "call_1", name: "read", arguments: '{"file_path":"README"}' }
function setup() {
  const run = vi.fn(async () => "Notes in README")
  const send = vi.fn(), state = vi.fn(), controller = new AbortController()
  const functions = new CallFunctions(run, send, state, controller.signal)
  return { run, send, state, functions, controller }
}

it("offers only the local schemas on a negotiated connection and resumes the same call once", async () => {
  const { run, send, functions, state, controller } = setup()
  expect(functions.offer(session, ticket)).toEqual({ tools: ticket.tools, tool_choice: "auto" })
  functions.receive([item, item])
  expect(state).toHaveBeenCalledWith({ phase: "confirm", task: 'read {"file_path":"README"}' })
  expect(run).not.toHaveBeenCalled()
  await Promise.all([functions.approve(), functions.approve()])
  expect(run).toHaveBeenCalledWith("local", { call_id: item.call_id, name: "read", arguments: item.arguments }, controller.signal)
  expect(run).toHaveBeenCalledTimes(1)
  expect(send.mock.calls).toEqual([[{ type: "conversation.item.create", item: { type: "function_call_output", call_id: "call_1", output: "Notes in README" } }], [{ type: "response.create" }]])
  functions.receive([{...item, call_id:"call_2"}])
  functions.dismiss()
  await functions.approve()
  expect(run).toHaveBeenCalledTimes(1)
  expect(send.mock.calls[2][0].item.output).toContain("declined")
})

it("does not delegate to another model or execute captions, unknown or invalid calls", async () => {
  const { functions, state, run } = setup()
  expect(functions.offer({}, ticket)).toEqual({})
  functions.receive([item])
  expect(functions.offer(session, {})).toEqual({})
  functions.receive([item])
  functions.offer(session, ticket)
  const bad = [{type:"message"}, {status:"in_progress"}, {name:"ask_agent"}, {arguments:"{}"}, {arguments:'{"file_path":2}'},
    {arguments:'{"file_path":"a","secret":1}'}, {arguments:'{"file_path":"a\\u202e"}'}]
  functions.receive(bad.map((part, i) => ({ ...item, ...part, call_id:"call"+i })))
  await functions.approve()
  expect(state).not.toHaveBeenCalled()
  expect(run).not.toHaveBeenCalled()
})

it("drops late output after hangup", async () => {
  const { functions, controller, send } = setup()
  functions.offer(session, ticket)
  functions.receive([item])
  const pending = functions.approve()
  controller.abort()
  await pending
  expect(send).not.toHaveBeenCalled()
})
