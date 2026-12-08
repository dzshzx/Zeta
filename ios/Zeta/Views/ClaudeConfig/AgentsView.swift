import SwiftUI

/// Subagent（同桌面版 agents.go）：工具的 Subagent 目录（描述的 files.agents）下每个 .md 是一个，前言写名称、什么时候用、模型、
/// 思考强度、工具，正文是系统提示词。模型的选项、常用工具和它们的叫法都取工具描述；能设思考强度的（caps.subagentEffort）才有那一行。
struct AgentsView: View {
    let calls: ConfigCalls
    @State private var list: [Subagent] = []
    @State private var loaded = false
    @State private var failure: ConfigFailure?

    var body: some View {
        Form {
            Section {
                if !loaded {
                    LoadingRow()
                } else if list.isEmpty {
                    TitledRow(
                        title: String(localized: "暂无自定义 Subagent"),
                        summary: String(localized: "可让 \(calls.info.names.title) 生成，或点击右上角“新建”"))
                }
                ForEach(list, id: \.file) { agent in
                    NavigationLink {
                        AgentEditView(calls: calls, original: agent, changed: reload)
                    } label: {
                        LabeledContent {
                            Text(calls.info.modelLabel(agent.model))
                        } label: {
                            TitledRow(
                                title: agent.name.isEmpty ? agent.file : agent.name,
                                summary: ConfigLabels.clip(agent.description, 90))
                        }
                    }
                }
            } header: {
                Text("自定义 Subagent · \(String(list.count))")
            } footer: {
                let info = calls.info
                Text("保存在 \(info.files.agents)，所有项目通用。\(info.names.short) 会根据“适用场景”自动委派，你也可以在对话中直接指定。")
            }
        }
        .navigationTitle("Subagent")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                NavigationLink {
                    AgentEditView(calls: calls, original: nil, changed: reload)
                } label: {
                    Label("新建 Subagent", systemImage: "plus")
                }
            }
        }
        .task { await load() }
        .refreshable { await load() }
        .configFailure($failure)
    }

    private func reload() { Task { await load() } }

    private func load() async {
        do {
            list = try await calls.get("config.agents.list", as: ListOf<Subagent>.self).items
            loaded = true
        } catch {
            failure = ConfigFailure(String(localized: "读取 Subagent 失败"), error)
        }
    }
}

/// 编辑页上的内容；tools 只在 allTools 为假时用。
struct AgentDraft: Equatable {
    /// 逐个勾选的常用工具（描述里 common 的），别的（比如 MCP 工具）写进「其他工具」
    var builtinTools: [String] = []
    var name = ""
    var description = ""
    var model = ""
    /// 空是不写 effort，沿用会话的思考强度
    var effort = ""
    var prompt = ""
    var allTools = true
    var checked: Set<String> = []
    var others = ""

    init(builtinTools: [String]) {
        self.builtinTools = builtinTools
    }

    init(_ agent: Subagent, builtinTools builtins: [String]) {
        builtinTools = builtins
        name = agent.name
        description = agent.description
        model = agent.model
        effort = agent.effort ?? ""
        prompt = agent.prompt
        allTools = agent.tools == nil
        let tools = agent.tools ?? []
        checked = Set(tools.filter(builtins.contains))
        others = tools.filter { !builtins.contains($0) }.joined(separator: ", ")
    }

    /// 要写进文件的工具：勾选的常用工具按固定顺序，再加「其他工具」里逗号分开的；nil 是全部工具。
    var selectedTools: [String]? {
        guard !allTools else { return nil }
        let extra = others.split { $0 == "," || $0 == "，" }.map { $0.trimmingCharacters(in: .whitespaces) }
        return builtinTools.filter(checked.contains) + extra.filter { !$0.isEmpty }
    }

    /// 保存前还差什么；不差时为空。
    var missing: String {
        if name.trimmingCharacters(in: .whitespaces).wholeMatch(of: /[a-z0-9][a-z0-9-]{0,63}/) == nil {
            return String(localized: "名称仅支持小写字母、数字和连字符，且须以字母或数字开头")
        }
        if description.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return String(localized: "请填写适用场景后再保存")
        }
        return ""
    }

    func same(as other: AgentDraft) -> Bool {
        name == other.name && description == other.description && model == other.model && effort == other.effort
            && prompt == other.prompt && selectedTools == other.selectedTools
    }

    var params: [String: any Sendable] {
        var out: [String: any Sendable] = [
            "name": name.trimmingCharacters(in: .whitespaces),
            "description": description.trimmingCharacters(in: .whitespacesAndNewlines),
            "model": model, "effort": effort.trimmingCharacters(in: .whitespaces), "prompt": prompt
        ]
        if let tools = selectedTools { out["tools"] = tools }
        return out
    }

    /// 思考强度的说法：空是「跟随会话」，不认得的照原值。
    static func effortLabel(_ effort: String) -> String {
        effort.isEmpty ? String(localized: "跟随对话") : ConfigLabels.effort(effort)
    }
}

/// 新建或编辑一个 Subagent；original 为 nil 是新建。
struct AgentEditView: View {
    let calls: ConfigCalls
    let original: Subagent?
    let changed: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var draft = AgentDraft(builtinTools: [])
    @State private var started = false
    @State private var saving = false
    @State private var problem = ""
    @State private var leaving = false
    @State private var deleting = false
    @State private var failure: ConfigFailure?

    private var dirty: Bool {
        guard let original else { return !draft.name.isEmpty || !draft.description.isEmpty || !draft.prompt.isEmpty }
        return !draft.same(as: AgentDraft(original, builtinTools: calls.info.commonTools))
    }

    var body: some View {
        Form {
            Section {
                TextField(text: $draft.name, prompt: Text(verbatim: "code-reviewer")) { Text("名称") }
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            } header: {
                Text("名称")
            } footer: {
                Text("仅支持小写字母、数字和连字符，例如 code-reviewer。")
            }
            Section {
                TextField("例如：在修改代码后审查变更，排查潜在缺陷与不清晰之处", text: $draft.description, axis: .vertical)
                    .lineLimit(2...6)
            } header: {
                Text("适用场景")
            } footer: {
                Text("\(calls.info.names.title) 根据此说明决定是否委派任务，请明确描述其擅长领域。")
            }
            Section {
                Picker("模型", selection: $draft.model) {
                    ForEach(modelValues, id: \.self) { Text(calls.info.modelLabel($0)).tag($0) }
                }
                if calls.info.caps.subagentEffort {
                    Picker("思考强度", selection: $draft.effort) {
                        ForEach(effortValues, id: \.self) { Text(AgentDraft.effortLabel($0)).tag($0) }
                    }
                }
            } footer: {
                Text("默认沿用主对话模型。")
            }
            toolsSection
            Section {
                TextField("你是一名代码审查员……", text: $draft.prompt, axis: .vertical)
                    .lineLimit(8...24)
            } header: {
                Text("系统提示词")
            } footer: {
                Text("描述其角色与工作方式。该 Subagent 无法读取主对话，仅能看到此提示词和委派的任务。")
            }
            notes
        }
        .disabled(saving)
        .navigationTitle(original == nil ? "新建 Subagent" : "编辑 Subagent")
        .navigationBarBackButtonHidden(dirty)
        .toolbar { toolbar }
        .onAppear {
            if !started {
                let builtins = calls.info.commonTools
                draft = original.map { AgentDraft($0, builtinTools: builtins) } ?? AgentDraft(builtinTools: builtins)
                started = true
            }
        }
        .confirmationDialog("放弃未保存的更改？", isPresented: $leaving, titleVisibility: .visible) {
            Button("放弃", role: .destructive) { dismiss() }
        }
        .confirmationDialog("删除 Subagent", isPresented: $deleting, titleVisibility: .visible) {
            Button("删除", role: .destructive) { delete() }
        } message: {
            Text("删除“\(originalName)”？删除后无法恢复。")
        }
        .configFailure($failure)
    }

    private var originalName: String { original?.name ?? "" }

    private var modelValues: [String] {
        let base = calls.info.subagentModels.map(\.value)
        return base.contains { $0.caseInsensitiveCompare(draft.model) == .orderedSame } ? base
            : base + [draft.model]
    }

    private static let fallbackEffortLevels = ["low", "medium", "high", "xhigh", "max", "ultra"]

    /// 思考强度的选项：跟随对话加工具的几档（未下发固定档位时回退标准 6 档）；文件里写的不在其中时加在最后，照原值显示。
    private var effortValues: [String] {
        let levels = calls.info.caps.effortLevels.isEmpty ? Self.fallbackEffortLevels : calls.info.caps.effortLevels
        let base = [""] + levels
        return base.contains(draft.effort) ? base : base + [draft.effort]
    }

    private var toolsSection: some View {
        Section {
            Toggle(isOn: $draft.allTools) {
                TitledRow(title: String(localized: "全部工具"), summary: String(localized: "包括 MCP 工具"))
            }
            if !draft.allTools {
                ForEach(draft.builtinTools, id: \.self) { tool in
                    Button {
                        draft.checked.formSymmetricDifference([tool])
                    } label: {
                        HStack {
                            TitledRow(title: calls.info.toolLabel(tool), summary: tool)
                            Spacer()
                            if draft.checked.contains(tool) { Image(systemName: "checkmark").foregroundStyle(.tint) }
                        }
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                }
                TextField(text: $draft.others, prompt: Text(verbatim: "mcp__github__create_issue, …")) { Text("其他工具") }
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
        } header: {
            Text("工具")
        } footer: {
            Text("关闭“全部工具”后仅可使用已勾选工具。MCP 工具格式为 mcp__服务器__工具，多项请用逗号分隔。")
        }
    }

    @ViewBuilder private var notes: some View {
        let missing = draft.missing
        if !problem.isEmpty {
            Section { Text(problem).foregroundStyle(.red) }
        } else if !missing.isEmpty, !draft.name.isEmpty || !draft.description.isEmpty {
            Section { Text(missing).foregroundStyle(.secondary) }
        }
        if let keys = original?.extraKeys, !keys.isEmpty {
            Section {
                let listed = keys.joined(separator: String(localized: "、"))
                Text("已另行配置 \(listed)，保存时将原样保留。").foregroundStyle(.secondary)
            }
        }
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        if dirty {
            ToolbarItem(placement: .cancellationAction) {
                Button("放弃") { leaving = true }
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button(saving ? String(localized: "保存中") : String(localized: "保存")) { save() }
                .disabled(saving || !draft.missing.isEmpty)
        }
        if original != nil {
            ToolbarItem(placement: .destructiveAction) {
                Button("删除", systemImage: "trash", role: .destructive) { deleting = true }
            }
        }
    }

    private func save() {
        var params: [String: any Sendable] = ["draft": draft.params]
        if let original { params["original"] = original.params }
        saving = true
        problem = ""
        Task {
            defer { saving = false }
            do {
                _ = try await calls.get("config.agents.save", params, as: SavedAgent.self)
                changed()
                dismiss()
            } catch {
                problem = error.localizedDescription
            }
        }
    }

    private func delete() {
        guard let original else { return }
        Task {
            do {
                try await calls.run("config.agents.delete", ["file": original.file])
                changed()
                dismiss()
            } catch {
                failure = ConfigFailure(String(localized: "删除失败"), error)
            }
        }
    }
}
