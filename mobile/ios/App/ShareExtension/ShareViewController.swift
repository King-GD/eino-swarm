import SwiftUI
import UIKit
import UniformTypeIdentifiers

final class ShareViewController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .systemBackground
        let inbox = try? ShareInbox()
        let content = ShareForm(inbox: inbox, context: extensionContext)
        let child = UIHostingController(rootView: content)
        addChild(child)
        child.view.frame = view.bounds
        child.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(child.view)
        child.didMove(toParent: self)
    }
}

private func localized(_ english: String, _ chinese: String) -> String {
    Locale.preferredLanguages.first?.hasPrefix("zh") == true ? chinese : english
}

private struct ShareForm: View {
    let inbox: ShareInbox?
    let context: NSExtensionContext?
    let hosts: [ShareHost]
    @State private var host: String
    @State private var project: String
    @State private var text = ""
    @State private var loading = true
    @State private var error = ""
    @State private var saving = false

    init(inbox: ShareInbox?, context: NSExtensionContext?) {
        self.inbox = inbox
        self.context = context
        let catalog = inbox?.catalog ?? ShareCatalog(active: "", hosts: [])
        hosts = catalog.hosts
        let last = inbox?.last
        let pc = catalog.hosts.first { $0.id == last?.host }
            ?? catalog.hosts.first { $0.id == catalog.active } ?? catalog.hosts.first
        _host = State(initialValue: pc?.id ?? "")
        _project = State(initialValue: pc?.id == last?.host
            ? pc?.projects?.first { $0.id == last?.project }?.id ?? "" : "")
    }

    var body: some View {
        NavigationView {
            Form {
                if !hosts.isEmpty {
                    Section {
                        Picker(localized("Computer", "电脑"), selection: $host) {
                            ForEach(hosts) { Text($0.name).tag($0.id) }
                        }.onChange(of: host) { _ in project = "" }
                        Picker(localized("Project", "项目"), selection: $project) {
                            Text(localized("Default", "默认")).tag("")
                            ForEach(hosts.first { $0.id == host }?.projects ?? []) { Text($0.name).tag($0.id) }
                        }
                    }
                }
                Section(footer: Text(hosts.isEmpty
                    ? localized("Open zwai and pair a computer to continue.", "保存后打开 zwai，配对电脑后继续。")
                    : localized("Open zwai to review and send this draft.", "保存后打开 zwai，确认并发送。"))) {
                    if loading { ProgressView() }
                    else { TextEditor(text: $text).frame(minHeight: 110).accessibilityLabel(localized("Message", "消息")) }
                }
                if !error.isEmpty { Text(error).foregroundColor(.red) }
            }
            .navigationTitle("zwai")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(localized("Cancel", "取消")) {
                        context?.cancelRequest(withError: CocoaError(.userCancelled))
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(localized("Save draft", "保存草稿"), action: save)
                        .disabled(saving || inbox == nil || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }.navigationViewStyle(.stack).task {
            guard loading else { return }
            let items = context?.inputItems as? [NSExtensionItem] ?? []
            text = await sharedText(items)
            loading = false
            if text.isEmpty { error = localized("No text or link found.", "没有找到文字或链接。") }
            if inbox == nil { error = localized("Shared storage unavailable.", "共享存储不可用。") }
        }
    }

    private func save() {
        guard let inbox, !saving else { return }
        saving = true
        do {
            try inbox.save(text, destination: host.isEmpty ? nil : ShareDestination(host: host, project: project))
            context?.completeRequest(returningItems: nil)
        } catch {
            saving = false
            self.error = localized("Could not save draft. Try again.", "草稿保存失败，请重试。")
        }
    }

    private func sharedText(_ items: [NSExtensionItem]) async -> String {
        var parts: [String] = []
        var urls: [String] = []
        for item in items {
            if let body = item.attributedContentText?.string { parts.append(body) }
            for provider in item.attachments ?? [] {
                if provider.hasItemConformingToTypeIdentifier(UTType.url.identifier),
                   let url = try? await provider.loadItem(forTypeIdentifier: UTType.url.identifier) as? URL,
                   !url.isFileURL {
                    urls.append(url.absoluteString)
                } else if provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier),
                          let value = try? await provider.loadItem(forTypeIdentifier: UTType.plainText.identifier) {
                    if let string = value as? String { parts.append(string) }
                    else if let data = value as? Data, let string = String(data: data, encoding: .utf8) { parts.append(string) }
                }
            }
        }
        var result: [String] = []
        for part in parts + urls {
            let value = part.trimmingCharacters(in: .whitespacesAndNewlines)
            if !value.isEmpty && !result.contains(value) && !(urls.contains(value) && result.contains { $0.contains(value) }) {
                result.append(value)
            }
        }
        return result.joined(separator: "\n")
    }
}
