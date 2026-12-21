import Foundation

struct ShareDestination: Codable {
    let host: String
    let project: String
}

struct ShareHost: Codable, Identifiable {
    struct Project: Codable, Identifiable {
        let id: String
        let name: String
    }
    let id: String
    let name: String
    var projects: [Project]?
}

struct ShareCatalog: Codable {
    let active: String
    var hosts: [ShareHost]
}

struct ShareDraft: Codable {
    let id: String
    let text: String
    let destination: ShareDestination?
}

// One immutable file per delivery. Saving from a second extension process
// never overwrites an item still being reviewed in the main app.
struct ShareInbox {
    private let directory: URL

    init() throws {
        guard let root = FileManager.default.containerURL(
            forSecurityApplicationGroupIdentifier: "group.com.lubyruffy.zwai.share"
        ) else { throw CocoaError(.fileNoSuchFile) }
        directory = root.appendingPathComponent("Shares", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var local = directory
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try local.setResourceValues(values)
    }

    private func write<T: Encodable>(_ value: T, _ name: String) throws {
        try JSONEncoder().encode(value).write(to: directory.appendingPathComponent(name),
                                               options: [.atomic, .completeFileProtection])
    }

    private func read<T: Decodable>(_ name: String) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(contentsOf: directory.appendingPathComponent(name)))
    }

    var catalog: ShareCatalog { (try? read("catalog")) ?? ShareCatalog(active: "", hosts: []) }
    var last: ShareDestination? { try? read("last") }

    func update(_ catalog: ShareCatalog) throws {
        var next = catalog
        let previous = self.catalog
        for i in next.hosts.indices where next.hosts[i].projects == nil {
            let id = next.hosts[i].id
            next.hosts[i].projects = previous.hosts.first { $0.id == id }?.projects
        }
        try write(next, "catalog")
    }

    func save(_ text: String, destination: ShareDestination?) throws {
        let id = String(Int64(Date().timeIntervalSince1970 * 1000)) + "-" + UUID().uuidString
        try write(ShareDraft(id: id, text: text, destination: destination), id + ".draft")
        if let destination { try? write(destination, "last") }
    }

    func peek() throws -> ShareDraft? {
        let files = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        guard let first = files.filter({ $0.hasSuffix(".draft") }).sorted().first else { return nil }
        return try read(first)
    }

    func finish(id: String, destination: ShareDestination?) throws {
        let files = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        guard let file = files.first(where: { $0.hasSuffix(".draft") && $0 == id + ".draft" }) else { return }
        try FileManager.default.removeItem(at: directory.appendingPathComponent(file))
        if let destination { try? write(destination, "last") }
    }
}
