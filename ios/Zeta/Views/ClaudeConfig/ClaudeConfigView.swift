import SwiftUI

/// 一台设备的工具配置（Claude Code 或 Antigravity）：新对话默认、运行时与 CLI 版本及更新、配置各页（记忆/规则、Skills、
/// MCP 服务器、Subagent、工具权限）的入口。读写的是那台主机上的真实配置。
struct ClaudeConfigView: View {
    @Environment(AppModel.self) private var model
    let backend: String
    let harness: String
    @State private var store: ClaudeConfigStore?

    var body: some View {
        Group {
            if let store {
                ClaudeConfigForm(store: store)
            } else {
                ProgressView()
            }
        }
        .navigationTitle("\(model.harness(harness, on: backend).names.title) 配置")
        .task(id: harness) {
            let created = ClaudeConfigStore(model: model, backend: backend, harness: harness)
            store = created
            await created.load()
        }
    }
}

private struct ClaudeConfigForm: View {
    @Bindable var store: ClaudeConfigStore

    var body: some View {
        let info = store.info
        Form {
            DefaultsSection(store: store)
            ClaudeSection(store: store)
            Section {
                NavigationLink(info.caps.ruleFiles ? "规则" : "记忆") { MemoryView(calls: store.calls, cwd: store.cwd) }
                NavigationLink("Skills") { SkillsView(calls: store.calls) }
                NavigationLink("MCP 服务器") { McpView(calls: store.calls, cwd: store.cwd) }
                NavigationLink("Subagent") { AgentsView(calls: store.calls) }
                NavigationLink("工具权限") { PermissionsView(calls: store.calls, cwd: store.cwd) }
                ForEach(info.caps.pages.compactMap(HarnessPage.init(rawValue:)), id: \.self) { page($0, info) }
            } header: {
                Text("\(info.names.title) 配置")
            } footer: {
                let names = info.names, dir = info.files.configDir
                Text("修改此设备上 \(names.title) 的原生配置（\(dir)），对终端中的 \(names.command) 同样生效。")
            }
        }
        .refreshable { await store.load() }
        .configFailure($store.failure)
    }

    /// 这种工具另有的配置页（描述的 caps.pages）的入口。
    @ViewBuilder
    private func page(_ page: HarnessPage, _ info: HarnessInfo) -> some View {
        switch page {
        case .agySettings: NavigationLink("\(info.names.title) 高级设置") { AgySettingsView(store: store) }
        case .agyPlugins: NavigationLink("插件") { PluginsView(calls: store.calls) }
        case .agyHooks: NavigationLink("钩子") { HooksView(calls: store.calls, cwd: store.cwd) }
        case .agySidecars: NavigationLink("Sidecars") { SidecarsView(calls: store.calls) }
        }
    }
}

/// 新对话默认：默认模型、默认思考强度、默认权限模式（Antigravity 是默认模式和默认工具放行两行）、上下文窗口。
private struct DefaultsSection: View {
    let store: ClaudeConfigStore

    private var info: HarnessInfo { store.info }

    var body: some View {
        Section {
            if let defaults = store.defaults {
                DefaultModelMenu(store: store, defaults: defaults)
                effortRow(defaults)
                // 另有默认工具放行一行的工具，这一行只管模式
                Picker(info.caps.toolPermission ? "默认模式" : "默认权限模式", selection: modeBinding(defaults)) {
                    ForEach(modes(defaults), id: \.self) { Text(ConfigLabels.permissionMode($0)).tag($0) }
                }
                .disabled(store.working)
                if info.caps.toolPermission {
                    Picker("默认工具放行", selection: toolPermissionBinding(defaults)) {
                        ForEach(toolPermissions(defaults), id: \.self) {
                            Text(ConfigLabels.toolPermission($0)).tag($0)
                        }
                    }
                    .disabled(store.working)
                }
                if info.caps.contextWindow {
                    Picker("上下文窗口", selection: windowBinding()) {
                        Text("沿用模型默认窗口").tag(Int64(0))
                        ForEach(windows(defaults), id: \.self) { Text(ConfigLabels.tokens($0)).tag($0) }
                    }
                    .disabled(store.working)
                }
            } else if store.defaultsProblem.isEmpty {
                LoadingRow()
            } else {
                TitledRow(
                    title: String(localized: "暂未读取到 \(info.names.title) 设置"),
                    summary: store.defaultsProblem)
            }
        } header: {
            Text("新对话默认设置")
        } footer: {
            VStack(alignment: .leading, spacing: 8) {
                if store.modelsPending { Text("正在加载此设备的模型列表。") }
                Text("用于在此设备发起新对话。使用中转时，默认模型保存在中转设置中；对话内切换的选项仅对当前对话生效。")
                // 各句只在这个工具有对应的那一行时说
                if info.caps.effort == HarnessInfo.effortFixed { Text("思考强度按模型分别保存。") }
                if info.caps.contextWindow {
                    Text("上下文窗口指单次会话的 token 上限，自动压缩以此为基准；若超过模型自身上限，则以模型上限为准。")
                }
            }
        }
    }

    /// 默认思考强度：固定几档的进一页按模型分别设，每个模型各有几档的照默认模型能选的列，不能设的不显示。
    @ViewBuilder
    private func effortRow(_ defaults: ConfigDefaults) -> some View {
        switch info.caps.effort {
        case HarnessInfo.effortFixed:
            NavigationLink {
                EffortView(store: store)
            } label: {
                LabeledContent("默认思考强度", value: Self.effortSummary(defaults, store))
            }
        case HarnessInfo.effortPerModel:
            if let levels = modelEffortLevels(defaults) {
                Picker("默认思考强度", selection: modelEffortBinding(defaults, levels: levels)) {
                    ForEach(levels, id: \.self) { Text(ConfigLabels.effort($0)).tag($0) }
                }
                .disabled(store.working)
            }
        default:
            EmptyView()
        }
    }

    private func modelEffortLevels(_ defaults: ConfigDefaults) -> [String]? {
        guard store.models.source == "harness",
              !defaults.model.isEmpty, defaults.model != "default",
              let choice = store.models.models.first(where: { $0.value == defaults.model }),
              let levels = choice.effortLevels, !levels.isEmpty
        else { return nil }
        let filtered = ConfigLabels.effortLevels.filter { levels.contains($0) }
        return filtered.isEmpty ? nil : filtered
    }

    private func modelEffortBinding(_ defaults: ConfigDefaults, levels: [String]) -> Binding<String> {
        Binding {
            levels.contains(defaults.effort) ? defaults.effort : (levels.first ?? "")
        } set: { level in
            if levels.contains(level), level != defaults.effort {
                store.setDefault("config.defaults.setEffort", ["model": "", "value": level])
            }
        }
    }

    /// 这台这个工具能选的默认模式。
    private var modeOptions: [String] { info.permissionModes }

    /// 设着的默认模式；没写时是工具自己的默认。
    private func currentMode(_ defaults: ConfigDefaults) -> String {
        defaults.permissionMode.isEmpty ? info.defaultMode : defaults.permissionMode
    }

    private func modes(_ defaults: ConfigDefaults) -> [String] {
        modeOptions.contains(currentMode(defaults)) ? modeOptions : modeOptions + [currentMode(defaults)]
    }

    private func modeBinding(_ defaults: ConfigDefaults) -> Binding<String> {
        Binding {
            currentMode(defaults)
        } set: { mode in
            if modeOptions.contains(mode) {
                store.setDefault("config.defaults.setPermissionMode", ["value": mode])
            }
        }
    }

    /// 设着的默认工具放行；没写时是逐项审核（settings.json 的 toolPermission 不写时的那档）。
    private func currentToolPermission(_ defaults: ConfigDefaults) -> String {
        let value = defaults.toolPermission ?? ""
        return value.isEmpty ? "request-review" : value
    }

    private func toolPermissions(_ defaults: ConfigDefaults) -> [String] {
        let all = info.toolPermissions, current = currentToolPermission(defaults)
        return all.contains(current) ? all : all + [current]
    }

    private func toolPermissionBinding(_ defaults: ConfigDefaults) -> Binding<String> {
        Binding {
            currentToolPermission(defaults)
        } set: { value in
            if info.toolPermissions.contains(value) {
                store.setDefault("config.defaults.setToolPermission", ["value": value])
            }
        }
    }

    private func windows(_ defaults: ConfigDefaults) -> [Int64] {
        let all = ConfigLabels.compactWindows
        let current = defaults.compactWindow
        return current == 0 || all.contains(current) ? all : all + [current]
    }

    private func windowBinding() -> Binding<Int64> {
        Binding { store.defaults?.compactWindow ?? 0 } set: {
            store.setDefault("config.defaults.setCompactWindow", ["value": $0])
        }
    }

    /// 「Opus 5.5 超高，其他模型 高」；都没设时说由工具自己定。
    static func effortSummary(_ defaults: ConfigDefaults, _ store: ClaudeConfigStore) -> String {
        var parts = defaults.efforts.map { "\(store.modelName($0.model)) \(ConfigLabels.effort($0.level))" }
        if parts.isEmpty {
            guard !defaults.effort.isEmpty else {
                return String(localized: "未设置，沿用 \(store.info.names.title) 默认值")
            }
            return ConfigLabels.effort(defaults.effort)
        }
        if !defaults.effort.isEmpty {
            parts.append(String(localized: "其他模型") + " " + ConfigLabels.effort(defaults.effort))
        }
        return parts.joined(separator: String(localized: "，"))
    }
}

/// 默认模型的菜单（同桌面版 modelChoice）：第一项是不设，接着是各系列最新的，旧版本收在「更多模型」里；设着的不在清单里时也列在上层。
private struct DefaultModelMenu: View {
    let store: ClaudeConfigStore
    let defaults: ConfigDefaults

    var body: some View {
        let current = defaults.model == "default" ? "" : defaults.model
        let all = store.models.models
        var top = all.filter { !$0.older }
        let older = all.filter(\.older)
        if !current.isEmpty, !all.contains(where: { $0.value == current }) {
            let extra = ModelChoice(
                value: current, label: ConfigLabels.readableModel(current),
                id: "", older: false, effortLevels: nil, orchestrator: nil, preset: nil)
            top.append(extra)
        }
        let orchestrators = top.filter(\.isOrchestrator)
        let regular = top.filter { !$0.isOrchestrator }
        let defaultLabel = store.models.source == "harness"
            ? String(localized: "\(store.info.names.title) 内置默认值")
            : String(localized: "默认")
        let shown = (top + older).first { $0.value == current }?.label ?? defaultLabel
        let disabled = store.working || store.models.source == "unknown"
        return LabeledContent("默认模型") {
            Menu {
                choice(defaultLabel, value: "", current: current)
                topChoices(orchestrators, regular: regular, current: current)
                if !older.isEmpty {
                    Menu("更多模型") {
                        ForEach(older, id: \.value) { choice($0.label, value: $0.value, current: current) }
                    }
                }
            } label: {
                Text(shown)
            }
            .disabled(disabled)
        }
    }

    @ViewBuilder
    private func topChoices(_ orchestrators: [ModelChoice], regular: [ModelChoice], current: String) -> some View {
        if orchestrators.count >= 2 {
            Menu {
                ForEach(orchestrators, id: \.value) {
                    choice($0.presetLabel, value: $0.value, current: current)
                }
            } label: {
                Text("Orchestrator")
                if let active = orchestrators.first(where: { $0.value == current }) {
                    Text(active.presetLabel)
                }
            }
        } else {
            ForEach(orchestrators, id: \.value) { choice($0.label, value: $0.value, current: current) }
        }
        ForEach(regular, id: \.value) { choice($0.label, value: $0.value, current: current) }
    }

    private func choice(_ label: String, value: String, current: String) -> some View {
        Button {
            if value != current { store.setDefault("config.defaults.setModel", ["value": value]) }
        } label: {
            if value == current { Label(label, systemImage: "checkmark") } else { Text(label) }
        }
    }
}

/// 运行时与 CLI 版本：自动压缩、压缩时机、自动标题（Claude Code，存在这台手机上），闲置超时和 CLI 版本（在那台主机上）。
private struct ClaudeSection: View {
    let store: ClaudeConfigStore

    var body: some View {
        let info = store.info
        // 自动压缩、自动标题存在这台手机上，只对有这两样的工具起作用
        let hasLocal = info.caps.autoCompact || info.caps.autoTitle
        Section {
            if hasLocal {
                if let local = store.local {
                    localRows(local, info)
                } else {
                    LoadingRow()
                }
            }
            idleRow
            claudeRow
        } header: {
            Text(info.names.short)
        } footer: {
            Text(hasLocal
                ? String(localized: "仅对 Zeta 在此设备发起的对话生效。闲置超时立即生效，其余设置将在下次启动进程时生效。")
                : String(localized: """
                    闲置超时作用于此设备上托管的进程并立即生效；\
                    未安装时可安装，已安装时运行 \(info.names.command) update 更新，不影响进行中的对话。
                    """))
        }
    }

    @ViewBuilder
    private func localRows(_ local: ClaudeLocal, _ info: HarnessInfo) -> some View {
        if info.caps.autoCompact {
            Toggle("自动压缩上下文", isOn: Binding { local.autoCompact } set: { store.setLocal("autoCompact", $0) })
            let point = Binding { local.compactPercent } set: { store.setLocal("compactPercent", $0) }
            Picker("压缩时机", selection: point) {
                ForEach(points(local), id: \.self) { Text(ConfigLabels.compactPercent($0)).tag($0) }
            }
            .disabled(!local.autoCompact)
        }
        if info.caps.autoTitle {
            Toggle(isOn: Binding { local.autoTitle } set: { store.setLocal("autoTitle", $0) }) {
                TitledRow(
                    title: String(localized: "自动生成对话标题"),
                    summary: String(localized: "首轮回复后由 \(info.names.title) 自动生成简短标题，已手动重命名的对话不受影响"))
            }
        }
    }

    private func points(_ local: ClaudeLocal) -> [Int] {
        let all = [0] + local.compactPercents
        return all.contains(local.compactPercent) ? all : all + [local.compactPercent]
    }

    @ViewBuilder private var idleRow: some View {
        if let idle = store.idle {
            let all = ConfigLabels.idleChoices.contains(idle)
                ? ConfigLabels.idleChoices : ConfigLabels.idleChoices + [idle]
            Picker("闲置超时", selection: Binding { idle } set: { store.setIdle($0) }) {
                ForEach(all, id: \.self) { Text(ConfigLabels.idle($0)).tag($0) }
            }
        } else {
            LabeledContent("闲置超时", value: "…")
        }
    }

    private var claudeRow: some View {
        HStack {
            TitledRow(
                title: store.info.names.cli,
                summary: store.cliSummary)
            Spacer()
            Text(store.cliVersionLabel).foregroundStyle(.secondary)
            if store.cliBusy {
                ProgressView()
            } else {
                Button(store.cliActionLabel) { store.triggerCLIAction() }
                    .buttonStyle(.bordered)
                    .disabled(!store.claudeLoaded)
            }
        }
    }
}
