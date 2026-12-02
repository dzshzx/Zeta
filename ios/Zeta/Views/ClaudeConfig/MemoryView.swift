import SwiftUI

/// 记忆与规则（同桌面版 memory.go）：所有项目通用的指令文件（描述的 files.globalRules），加上各项目的自动记忆
/// （caps.autoMemory），或工作区根上的项目指令文件与规则目录里的规则文件（caps.ruleFiles）。说明里的文件名、路径都取描述的 files。
struct MemoryView: View {
    let calls: ConfigCalls
    let cwd: String
    @State private var data: MemoryPage?
    @State private var project = ""
    @State private var working = false
    @State private var failure: ConfigFailure?

    private var info: HarnessInfo { calls.info }
    /// 这一页列的是规则文件，不是自动记忆
    private var rules: Bool { info.caps.ruleFiles }

    var body: some View {
        Form {
            Section {
                if let data {
                    let doc = instructions(data)
                    NavigationLink {
                        DocumentView(calls: calls, document: doc, changed: reload)
                    } label: {
                        TitledRow(
                            title: doc.file,
                            summary: data.instructions.exists ? ConfigLabels.size(data.instructions.size)
                                : String(localized: "尚未创建，打开即可编辑"))
                    }
                } else {
                    LoadingRow()
                }
            } header: {
                Text(rules ? "全局规则" : "用户指令")
            } footer: {
                if !info.files.globalRules.isEmpty {
                    Text("\(info.files.globalRules) 用于存放写给 \(info.names.short) 的长期指令，所有项目通用。修改对之后新建的对话生效。")
                }
            }
            Section {
                if let data { autoMemoryRows(data) } else { LoadingRow() }
            } header: {
                Text(rules ? "工作区与规则目录" : "自动记忆")
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    if !workspaceRulesNote.isEmpty { Text(workspaceRulesNote) }
                    if info.caps.autoMemory {
                        Text("""
                            \(info.names.short) 会在对话中自动记录你的偏好、纠正内容与项目背景。\
                            此开关对所有项目生效；关闭后不再读写，已有记忆仍会保留。
                            """)
                    }
                }
            }
            if let data, data.index != nil || rules {
                filesSection(data)
            }
        }
        .navigationTitle(rules ? "规则" : "记忆")
        .task { await load() }
        .refreshable { await load() }
        .configFailure($failure)
    }

    private func reload() { Task { await load() } }

    /// 工作区里读的规则文件：根上的项目指令文件和规则目录下的 .md；没有规则目录时为空。
    private var workspaceRulesNote: String {
        let files = info.files
        guard !files.rulesDir.isEmpty else { return "" }
        let root = files.instructionsAlt.isEmpty
            ? files.instructions : String(localized: "\(files.instructions)（或 \(files.instructionsAlt)）")
        return String(localized: "工作区根目录的 \(root) 和 \(files.rulesDir) 下的 .md 规则文件。")
    }

    private func load() async {
        do {
            data = try await calls.get("config.memory.read", ["cwd": cwd, "project": project], as: MemoryPage.self)
        } catch {
            failure = ConfigFailure(String(localized: "读取记忆失败"), error)
        }
    }

    private static func fileName(_ path: String, fallback: String) -> String {
        let last = (path as NSString).lastPathComponent
        return last.isEmpty ? fallback : last
    }

    private func instructions(_ data: MemoryPage) -> ConfigDocumentRef {
        let file = Self.fileName(data.instructions.path, fallback: info.files.instructions)
        return ConfigDocumentRef(
            path: data.instructions.path,
            title: rules ? String(localized: "全局规则") : String(localized: "用户指令"), file: file,
            placeholder: String(localized: "例如：使用中文回复；主要技术栈为 Go；修改代码前先说明方案"))
    }

    @ViewBuilder private func autoMemoryRows(_ data: MemoryPage) -> some View {
        if info.caps.autoMemory {
            Toggle(isOn: Binding { data.autoMemory && !data.forcedOff } set: { setAuto($0) }) {
                TitledRow(
                    title: String(localized: "启用自动记忆"),
                    summary: data.forcedOff ? String(localized: "已被环境变量禁用，无法在此修改") : "")
            }
            .disabled(data.forcedOff || working)
        }
        if !data.customDir.isEmpty {
            LabeledContent {
                Text("所有项目共用")
            } label: {
                TitledRow(title: String(localized: "记忆目录"), summary: data.customDir)
            }
        } else if !data.projects.isEmpty {
            Picker(rules ? "范围" : "项目", selection: Binding { data.selected } set: { key in
                project = key
                reload()
            }) {
                ForEach(data.projects, id: \.key) { item in
                    Text(item.default ? String(localized: "\(item.label)（默认工作目录）") : item.label).tag(item.key)
                }
            }
        }
        if let index = data.index {
            // 列规则文件时索引是工作区根上的项目指令文件
            let file = Self.fileName(index.path, fallback: rules ? info.files.instructions : info.files.memoryIndex)
            NavigationLink {
                DocumentView(
                    calls: calls,
                    document: ConfigDocumentRef(
                        path: index.path, title: file, file: file,
                        placeholder: rules
                            ? String(localized: "此工作区的项目规则与约定")
                            : String(localized: "一行一条记忆：- [标题](文件名.md) — 一句话说明")),
                    changed: reload)
            } label: {
                LabeledContent {
                    Text(index.exists ? ConfigLabels.size(index.size) : "")
                } label: {
                    TitledRow(
                        title: file,
                        summary: indexSummary(exists: index.exists))
                }
            }
        }
    }

    private func indexSummary(exists: Bool) -> String {
        if rules {
            return exists ? String(localized: "工作区根规则") : String(localized: "工作区根规则（尚未创建）")
        }
        return exists ? String(localized: "记忆索引") : String(localized: "记忆索引（尚未创建）")
    }

    private func filesSection(_ data: MemoryPage) -> some View {
        Section(rules ? "规则文件 · \(String(data.files.count))" : "记忆 · \(String(data.files.count))") {
            if data.files.isEmpty {
                TitledRow(
                    title: rules ? String(localized: "此目录暂无规则文件") : String(localized: "此项目暂无记忆"),
                    summary: rules
                        ? String(localized: "此目录下的 .md 规则文件将显示在此处")
                        : String(localized: "让 \(info.names.short) 记住的内容会显示在此处"))
            }
            ForEach(data.files, id: \.path) { file in
                let name = file.name.isEmpty ? file.fileName : file.name
                NavigationLink {
                    DocumentView(
                        calls: calls,
                        document: ConfigDocumentRef(
                            path: file.path, title: name, file: file.fileName, placeholder: "", deletable: true),
                        changed: reload)
                } label: {
                    LabeledContent {
                        Text(Self.typeLabel(file.type))
                    } label: {
                        TitledRow(
                            title: name,
                            summary: ConfigLabels.clip(file.description.isEmpty ? file.fileName : file.description, 90))
                    }
                }
            }
        }
    }

    private func setAuto(_ enabled: Bool) {
        working = true
        Task {
            defer { working = false }
            do {
                try await calls.run("config.memory.setAuto", ["on": enabled])
            } catch {
                failure = ConfigFailure(String(localized: "修改失败"), error)
            }
            await load()
        }
    }

    static func typeLabel(_ type: String) -> String {
        switch type {
        case "user": String(localized: "用户")
        case "feedback": String(localized: "反馈")
        case "project": String(localized: "项目")
        case "reference": String(localized: "参考")
        default: type
        }
    }
}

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
            ToolbarItem(placement: .confirmationAction) {
                Button(saving ? String(localized: "保存中") : String(localized: "保存")) { save(force: false) }
                    .disabled(saving || over)
            }
        } else if document.deletable {
            ToolbarItem(placement: .destructiveAction) {
                Button("删除", systemImage: "trash", role: .destructive) { deleting = true }
                    .disabled(loading || saving)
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
