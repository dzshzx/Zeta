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
            failure = ConfigFailure(rules ? String(localized: "读取规则失败") : String(localized: "读取记忆失败"), error)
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
            autoMemoryToggles(data)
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
            indexRow(index)
        }
    }

    @ViewBuilder private func autoMemoryToggles(_ data: MemoryPage) -> some View {
        Toggle(isOn: Binding { data.autoMemory && !data.forcedOff } set: { setAuto($0) }) {
            TitledRow(
                title: String(localized: "启用自动记忆"),
                summary: data.forcedOff ? String(localized: "已被环境变量禁用，无法在此修改") : "")
        }
        .disabled(data.forcedOff || working)
        Toggle(isOn: Binding { data.autoDream } set: { setAutoDream($0) }) {
            TitledRow(
                title: String(localized: "自动整理记忆"),
                summary: String(localized: "后台定期合并、去重并精简已保存的自动记忆"))
        }
        .disabled(working)
    }

    private func indexRow(_ index: ConfigFile) -> some View {
        // 列规则文件时索引是工作区根上的项目指令文件
        let file = Self.fileName(index.path, fallback: rules ? info.files.instructions : info.files.memoryIndex)
        return NavigationLink {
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
                TitledRow(title: file, summary: indexSummary(exists: index.exists))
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
        runToggle("config.memory.setAuto", on: enabled)
    }

    private func setAutoDream(_ enabled: Bool) {
        runToggle("config.memory.setAutoDream", on: enabled)
    }

    private func runToggle(_ method: String, on enabled: Bool) {
        working = true
        Task {
            defer { working = false }
            do {
                try await calls.run(method, ["on": enabled])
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
