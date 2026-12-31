import Foundation

@main
enum TestRealtime {
    static func main() throws {
        let ticket = "ek_" + String(repeating: "1", count: 64)
        let url = "wss://gate.test/v1/realtime?model=org%2Fvoice"
        let model = "org/voice"
        let valid = RealtimeWire.request(url, ticket: ticket, model: model)
        precondition(valid?.value(forHTTPHeaderField: "Authorization") == "Bearer " + ticket)
        precondition(valid?.url?.absoluteString == url)
        for other in [url + "#fragment", url + "&token=x", url + "&model=x", url.replacingOccurrences(of: "wss:", with: "ws:"),
                      url.replacingOccurrences(of: "gate", with: "user@gate"), url.replacingOccurrences(of: "/v1/", with: "/other/")] {
            precondition(RealtimeWire.request(other, ticket: ticket, model: model) == nil)
        }
        precondition(RealtimeWire.request(url, ticket: "private", model: model) == nil)
        precondition(RealtimeWire.request(url, ticket: ticket, model: "other") == nil)
        var wire = RealtimeWire()
        precondition(!wire.accepts("one"))
        wire.created("one")
        precondition(wire.accepts("one"))
        precondition(wire.interrupt() == "one")
        precondition(!wire.accepts("one"))
        wire.created("two")
        wire.done("one")
        precondition(wire.accepts("two"))
        wire.done("two")
        precondition(!wire.accepts("two"))
        let item = ["type": "function_call", "status": "completed", "call_id": "abc", "arguments": "{}", "name": "web_search"]
        let reply: [String: Any] = ["id": "turn", "status": "completed", "output": [item, item]]
        wire.created("turn")
        precondition(wire.functions(reply).isEmpty)
        precondition(!wire.negotiate(["tools": [item], "tool_choice": "auto"]))
        precondition(wire.negotiate(["tools": [], "tool_choice": "auto"]))
        precondition(wire.functions(["id": "turn", "status": "cancelled", "output": [item]]).isEmpty)
        precondition(wire.functions(reply).count == 1)
        wire.done("turn")
        precondition(!wire.consume("other", "ok"))
        precondition(!wire.consume("abc", String(repeating: "好", count: 3000)))
        precondition(wire.consume("abc", "ok"))
        precondition(!wire.consume("abc", "ok"))
        wire.created("turn")
        precondition(wire.functions(reply).isEmpty)
        let path = "/tmp/zwcall-" + UUID().uuidString
        let ready = DispatchSemaphore(value: 0), done = DispatchSemaphore(value: 0)
        let expected = Data(repeating: 42, count: 180000)
        let receiver = RealtimePipe(path: path)
        let sender = RealtimePipe(path: path)
        try receiver.listen({ image in
            precondition(image == expected)
            ready.signal()
        }, disconnected: { done.signal() })
        try sender.connect(disconnected: {})
        precondition(sender.sendFrame(expected))
        precondition(!sender.sendFrame(Data(repeating: 1, count: 1048577)))
        precondition(ready.wait(timeout: .now() + 2) == .success)
        sender.stop()
        precondition(done.wait(timeout: .now() + 2) == .success)
        receiver.stop()
        precondition(!FileManager.default.fileExists(atPath: path))
        print("passed")
    }
}
