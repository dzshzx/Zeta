import SwiftUI
import UIKit

/// 要编辑的一个文件。
struct ConfigDocumentRef {
    let path: String
    let title: String
    let file: String
    let placeholder: String
    var deletable = false
}

/// 整页的文件编辑（同桌面版 documentPage）：有内容的打开时先预览，能切到编辑；有改动时能保存、放弃。保存时文件在编辑期间
/// 被改过（多半是 Claude 改的）先问一声。预览照聊天里回答的样子排（MarkdownView）。
struct DocumentView: View {
    let calls: ConfigCalls
    let document: ConfigDocumentRef
    let changed: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var loading = true
    @State private var saved = ""
    @State private var sha = ""
    @State private var draft = ""
    @State private var saving = false
    @State private var preview = false
    @State private var conflict = false
    @State private var leaving = false
    @State private var deleting = false
    @State private var wrapPreviewCode = false
    @State private var failure: ConfigFailure?

    private static let limit = 1 << 20

    private var dirty: Bool { !loading && draft != saved }
    private var over: Bool { draft.utf8.count > Self.limit }

    var body: some View {
        VStack(spacing: 8) {
            if loading {
                ProgressView().frame(maxHeight: .infinity)
            } else {
                Picker("预览或编辑", selection: $preview) {
                    Text("预览").tag(true)
                    Text("编辑").tag(false)
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)
                content
                footer
            }
        }
        .navigationTitle(document.title)
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(dirty)
        .toolbar { toolbar }
        .task { await load() }
        .confirmationDialog("文件已被修改", isPresented: $conflict, titleVisibility: .visible) {
            Button("仍然保存", role: .destructive) { save(force: true) }
        } message: {
            Text("编辑期间该文件已被修改，保存将用当前版本覆盖。")
        }
        .confirmationDialog("放弃未保存的更改？", isPresented: $leaving, titleVisibility: .visible) {
            Button("放弃", role: .destructive) { dismiss() }
        }
        .confirmationDialog(
            calls.info.caps.ruleFiles ? "删除这个规则文件" : "删除这条记忆",
            isPresented: $deleting, titleVisibility: .visible
        ) {
            Button("删除", role: .destructive) { delete() }
        } message: {
            Text(calls.info.caps.ruleFiles
                ? "删除 \(document.file)？删除后无法恢复。"
                : "删除 \(document.file) 并从 \(calls.info.files.memoryIndex) 中移除对应条目？删除后无法恢复。")
        }
        .configFailure($failure)
    }

    @ViewBuilder private var content: some View {
        if preview {
            let text = Self.stripFrontmatter(draft)
            if text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                ContentUnavailableView {
                    Label("暂无内容", systemImage: "doc.text")
                } description: {
                    Text(document.placeholder)
                } actions: {
                    Button("编辑") { preview = false }
                }
            } else {
                ScrollView {
                    MarkdownView(text: text)
                        .environment(\.markdownWrapCode, wrapPreviewCode)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                }
            }
        } else {
            TextEditor(text: $draft)
                .font(.body.monospaced())
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .disabled(saving)
                .padding(.horizontal)
        }
    }

    private var footer: some View {
        HStack {
            Text(verbatim: "\(document.file) · \(ConfigLabels.size(Int64(draft.utf8.count))) / 1 MiB")
                .font(.caption)
                .foregroundStyle(over ? .red : .secondary)
            Spacer()
            if over {
                Text("已超过 1 MiB 上限，请精简内容").font(.caption).foregroundStyle(.red)
            } else if dirty {
                Text("未保存的更改").font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal)
        .padding(.bottom, 8)
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        if dirty {
            ToolbarItem(placement: .cancellationAction) {
                Button("放弃") { leaving = true }
            }
        }
        ToolbarItemGroup(placement: .topBarTrailing) {
            Menu("更多", systemImage: "ellipsis.circle") {
                Button("复制全文", systemImage: "doc.on.doc") {
                    UIPasteboard.general.string = draft
                }
                .disabled(loading || draft.isEmpty)
                if preview {
                    Button {
                        wrapPreviewCode.toggle()
                    } label: {
                        Label("自动折行", systemImage: wrapPreviewCode ? "checkmark" : "arrow.turn.down.left")
                    }
                    .disabled(loading)
                }
                if !dirty && document.deletable {
                    Divider()
                    Button("删除", systemImage: "trash", role: .destructive) { deleting = true }
                        .disabled(loading || saving)
                }
            }
            if dirty {
                Button(saving ? String(localized: "保存中") : String(localized: "保存")) { save(force: false) }
                    .disabled(saving || over)
            }
        }
    }

    private func load() async {
        guard loading else { return }
        do {
            let got = try await calls.get("config.memory.readFile", ["path": document.path], as: ConfigDocument.self)
            saved = got.content
            draft = got.content
            sha = got.exists ? got.sha : ""
            preview = !got.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            loading = false
        } catch {
            failure = ConfigFailure(String(localized: "读取失败"), error)
        }
    }

    private func save(force: Bool) {
        saving = true
        let content = draft
        Task {
            defer { saving = false }
            do {
                let reply = try await calls.get(
                    "config.memory.writeFile",
                    ["path": document.path, "content": content, "sha": sha, "force": force], as: WriteReply.self)
                if reply.conflict == true {
                    conflict = true
                    return
                }
                saved = content
                sha = reply.sha ?? ""
                changed()
            } catch {
                failure = ConfigFailure(String(localized: "保存失败"), error)
            }
        }
    }

    private func delete() {
        Task {
            do {
                try await calls.run("config.memory.delete", ["path": document.path])
                changed()
                dismiss()
            } catch {
                failure = ConfigFailure(String(localized: "删除失败"), error)
            }
        }
    }

    /// 去掉开头的 --- 前言块（记忆文件的 name、description、type）；没有收尾的 --- 时原样。
    static func stripFrontmatter(_ text: String) -> String {
        let lines = text.components(separatedBy: "\n")
        guard let first = lines.first, first.trimmingCharacters(in: .whitespaces) == "---" else { return text }
        guard let end = lines.dropFirst().firstIndex(where: { $0.trimmingCharacters(in: .whitespaces) == "---" }) else {
            return text
        }
        let rest = lines[(end + 1)...].joined(separator: "\n")
        return String(rest.drop { $0 == "\n" })
    }
}
