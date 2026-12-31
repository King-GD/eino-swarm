import Foundation

struct RealtimeWire {
    static func request(_ raw: String, ticket: String, model: String) -> URLRequest? {
        guard ticket.utf8.count == 67,
              ticket.range(of: "^ek_[0-9a-f]{64}$", options: .regularExpression) != nil,
              let parts = URLComponents(string: raw), parts.scheme == "wss",
              let host = parts.host, !host.isEmpty, parts.user == nil, parts.password == nil,
              parts.fragment == nil, ["/v1/realtime", "/client/models/v1/gateway/realtime"].contains(parts.percentEncodedPath),
              let items = parts.queryItems, items.count == 1, items[0].name == "model",
              !model.isEmpty, parts.percentEncodedQuery?.replacingOccurrences(of: "+", with: " ").removingPercentEncoding == "model=" + model,
              let url = parts.url else { return nil }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        request.setValue("Bearer " + ticket, forHTTPHeaderField: "Authorization")
        return request
    }

    private(set) var enabled = false
    private var seen = Set<String>()
    private var pending = Set<String>()

    mutating func negotiate(_ session: [String: Any]) -> Bool {
        enabled = (session["tools"] as? [Any])?.isEmpty == true && session["tool_choice"] as? String == "auto"
        return enabled
    }

    mutating func functions(_ response: [String: Any]) -> [[String: String]] {
        guard enabled, let id = response["id"] as? String, accepts(id),
              response["status"] as? String == "completed", let output = response["output"] as? [Any] else { return [] }
        var calls = [[String: String]]()
        for case let item as [String: Any] in output {
            guard item["type"] as? String == "function_call", item["status"] as? String == "completed",
                  let key = item["call_id"] as? String, seen.count < 256,
                  key.range(of: "^[a-zA-Z0-9_-]{1,128}\\z", options: .regularExpression) != nil,
                  seen.insert(key).inserted else { continue }
            pending.insert(key)
            let args = item["arguments"] as? String ?? ""
            let name = item["name"] as? String ?? ""
            calls.append(["call_id": key, "name": name.utf8.count <= 64 ? name : "",
                          "arguments": args.utf8.count <= 4096 ? args : ""])
        }
        return calls
    }

    mutating func consume(_ key: String, _ output: String) -> Bool {
        output.utf8.count <= 8192 && pending.remove(key) != nil
    }

    private var current: String?
    mutating func created(_ id: String) { current = id.isEmpty ? nil : id }
    func accepts(_ id: String) -> Bool { current == id }
    mutating func done(_ id: String) { if accepts(id) { current = nil } }
    mutating func interrupt() -> String? {
        let id = current
        current = nil
        return id
    }
}
