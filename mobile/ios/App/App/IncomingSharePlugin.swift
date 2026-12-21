import Capacitor
import Foundation

@objc(IncomingSharePlugin)
public class IncomingSharePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "IncomingSharePlugin"
    public let jsName = "IncomingShare"
    public let pluginMethods: [CAPPluginMethod] = ["peek", "finish", "sync"].map {
        CAPPluginMethod(name: $0, returnType: CAPPluginReturnPromise)
    }
    private let io = DispatchQueue(label: "zwai.share.inbox")

    @objc func peek(_ call: CAPPluginCall) {
        io.async {
            do {
                guard let draft = try ShareInbox().peek() else { call.resolve([:]); return }
                var item: JSObject = ["id": draft.id, "text": draft.text]
                if let pick = draft.destination { item["destination"] = ["host": pick.host, "project": pick.project] }
                call.resolve(["item": item])
            } catch { call.reject("Could not read shared content") }
        }
    }

    @objc func finish(_ call: CAPPluginCall) {
        guard let id = call.getString("id") else { call.reject("Missing share id"); return }
        var pick: ShareDestination?
        if let value = call.getObject("destination"), let host = value["host"] as? String,
           let project = value["project"] as? String {
            pick = ShareDestination(host: host, project: project)
        }
        io.async { [pick] in
            do {
                try ShareInbox().finish(id: id, destination: pick)
                call.resolve()
            } catch { call.reject("Could not clear shared content") }
        }
    }

    @objc func sync(_ call: CAPPluginCall) {
        guard let rows = call.getArray("hosts"), let active = call.getString("active") else {
            call.reject("Invalid catalog")
            return
        }
        io.async {
            do {
                let hosts = try JSONDecoder().decode([ShareHost].self, from: JSONSerialization.data(withJSONObject: rows))
                try ShareInbox().update(ShareCatalog(active: active, hosts: hosts))
                call.resolve()
            } catch { call.reject("Could not update share destinations") }
        }
    }
}
