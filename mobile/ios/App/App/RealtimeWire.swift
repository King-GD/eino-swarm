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
