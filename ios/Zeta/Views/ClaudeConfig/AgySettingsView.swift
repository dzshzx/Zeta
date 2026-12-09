import SwiftUI

private enum OrchestratorSlot {
    case planner
    case executor
}

private struct OrchestratorRole {
    let slot: OrchestratorSlot
    let modelTitle: String
    let effortTitle: String
    let model: String
    let effort: String
}

struct AgySettingsView: View {
    let store: ClaudeConfigStore
    @Environment(\.dismiss) private var dismiss
    @State private var base: AgySettings?
    @State private var draft: AgySettingsDraft?
    @State private var workspacesText = ""
    @State private var loadError = ""
    @State private var working = false
    @State private var leaving = false
    @State private var failure: ConfigFailure?

    private var dirty: Bool {
        guard let base, let draft else { return false }
        return draft.isDirty(against: base, workspacesText: workspacesText)
    }

    var body: some View {
        let isDirty = dirty
        Form {
            if let base, let current = draft {
                policySection(current)
                orchestratorSection(current)
                modelsGcpSection(current)
                proxySection(base, current)
                workspacesSection
            } else if loadError.isEmpty {
                LoadingRow()
            } else {
                RetryRow(
                    title: String(localized: "读取 \(store.info.names.title) 设置失败"),
                    summary: loadError,
                    retry: { Task { await load() } })
            }
        }
        .navigationTitle("\(store.info.names.title) 高级设置")
        .navigationBarBackButtonHidden(isDirty)
        .toolbar { toolbar(dirty: isDirty) }
        .task {
            async let loadSettings: Void = load()
            if store.models.source == "unknown" {
                await store.loadModels()
            }
            await loadSettings
        }
        .confirmationDialog("放弃未保存的更改？", isPresented: $leaving, titleVisibility: .visible) {
            Button("放弃", role: .destructive) { dismiss() }
        }
        .configFailure($failure)
    }

    @ToolbarContentBuilder
    private func toolbar(dirty isDirty: Bool) -> some ToolbarContent {
        if isDirty {
            ToolbarItem(placement: .cancellationAction) {
                Button("放弃") { leaving = true }
                    .disabled(working)
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button(working ? String(localized: "保存中") : String(localized: "保存")) { save() }
                .disabled(!isDirty || working)
        }
    }

    @ViewBuilder
    private func policySection(_ cur: AgySettingsDraft) -> some View {
        let reviewOptions = ConfigLabels.optionsWithCurrent(
            store.calls.info.artifactReviewPolicies,
            current: cur.artifactReviewPolicy,
            allowEmpty: true)
        Section("权限与沙箱") {
            Toggle(
                "终端沙箱",
                isOn: bind(
                    cur.enableTerminalSandbox,
                    get: { $0.enableTerminalSandbox },
                    set: { $0.enableTerminalSandbox = $1 }))
            Toggle(
                "允许访问工作区外文件",
                isOn: bind(
                    cur.allowNonWorkspaceAccess,
                    get: { $0.allowNonWorkspaceAccess },
                    set: { $0.allowNonWorkspaceAccess = $1 }))
            Picker(
                "产物审查策略",
                selection: bind(
                    cur.artifactReviewPolicy,
                    get: { $0.artifactReviewPolicy },
                    set: { $0.artifactReviewPolicy = $1 })
            ) {
                Text("默认").tag("")
                ForEach(reviewOptions, id: \.value) { Text($0.label).tag($0.value) }
            }
            Toggle(
                "使用 Google One AI Credits",
                isOn: bind(
                    cur.useG1Credits,
                    get: { $0.useG1Credits },
                    set: { $0.useG1Credits = $1 }))
        }
        .disabled(working)
    }

    @ViewBuilder
    private func orchestratorSection(_ cur: AgySettingsDraft) -> some View {
        Section {
            orchestratorRolePickers(OrchestratorRole(
                slot: .planner,
                modelTitle: String(localized: "规划模型"),
                effortTitle: String(localized: "规划思考强度"),
                model: cur.orchestrator.plannerModel,
                effort: cur.orchestrator.plannerEffort))
            orchestratorRolePickers(OrchestratorRole(
                slot: .executor,
                modelTitle: String(localized: "执行模型"),
                effortTitle: String(localized: "执行思考强度"),
                model: cur.orchestrator.executorModel,
                effort: cur.orchestrator.executorEffort))
        } header: {
            Text("双模型编排（Orchestrator）")
        } footer: {
            Text("仅在终端 agy 使用 Orchestrator 模式时生效；当前 agy acp 仍按所选预设（Neon / Carbon / Argon）运行。")
        }
        .disabled(working)
    }

    @ViewBuilder
    private func orchestratorRolePickers(_ role: OrchestratorRole) -> some View {
        let candidates = store.models.orchestratorModels
        let matched = OrchestratorModel.match(role.model, in: candidates)
        let effective = matched?.value ?? role.model
        let modelBinding = Binding<String>(
            get: { effective },
            set: { next in
                guard next != effective else { return }
                let nextEffort = OrchestratorModel.match(next, in: candidates)?
                    .resolvedEffort(current: role.effort) ?? ""
                setOrchestrator(role.slot, model: next, effort: nextEffort)
            })
        Picker(role.modelTitle, selection: modelBinding) {
            Text("跟随默认").tag("")
            ForEach(candidates, id: \.value) { Text($0.label).tag($0.value) }
            if !effective.isEmpty, matched == nil {
                Text(effective).tag(effective)
            }
        }
        if let matched {
            orchestratorEffortPicker(role, matched: matched)
        }
    }

    @ViewBuilder
    private func orchestratorEffortPicker(_ role: OrchestratorRole, matched: OrchestratorModel) -> some View {
        let levels = matched.effortLevels
        if !levels.isEmpty {
            let current = role.effort
            let effortBinding = Binding<String>(
                get: { current },
                set: { next in
                    guard next != current, !next.isEmpty else { return }
                    setOrchestratorEffort(role.slot, effort: next)
                })
            Picker(role.effortTitle, selection: effortBinding) {
                if current.isEmpty {
                    Text("默认").tag("")
                }
                ForEach(levels, id: \.self) { Text(ConfigLabels.effort($0)).tag($0) }
                if !current.isEmpty, !levels.contains(current) {
                    Text(ConfigLabels.effort(current)).tag(current)
                }
            }
        }
    }

    private func setOrchestrator(_ slot: OrchestratorSlot, model: String, effort: String) {
        switch slot {
        case .planner:
            draft?.orchestrator.plannerModel = model
            draft?.orchestrator.plannerEffort = effort
        case .executor:
            draft?.orchestrator.executorModel = model
            draft?.orchestrator.executorEffort = effort
        }
    }

    private func setOrchestratorEffort(_ slot: OrchestratorSlot, effort: String) {
        switch slot {
        case .planner:
            draft?.orchestrator.plannerEffort = effort
        case .executor:
            draft?.orchestrator.executorEffort = effort
        }
    }

    private func modelsGcpSection(_ cur: AgySettingsDraft) -> some View {
        Section("自定义模型与 GCP") {
            draftField(
                "自定义模型配置路径",
                cur.customModelsConfig,
                get: { $0.customModelsConfig },
                set: { $0.customModelsConfig = $1 })
            draftField("GCP Project", cur.gcp.project, get: { $0.gcp.project }, set: { $0.gcp.project = $1 })
            draftField("GCP Location", cur.gcp.location, get: { $0.gcp.location }, set: { $0.gcp.location = $1 })
        }
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
        .disabled(working)
    }

    @ViewBuilder
    private func proxySection(_ curBase: AgySettings, _ cur: AgySettingsDraft) -> some View {
        let hasPassword = curBase.sandboxProxy.hasPassword
        let prompt = Self.passwordPlaceholder(
            hasPassword: hasPassword,
            clearing: cur.sandboxProxy.clearPassword)
        let passwordBinding = Binding<String>(
            get: { draft?.sandboxProxy.password ?? cur.sandboxProxy.password },
            set: { next in
                guard var updated = draft else { return }
                updated.sandboxProxy.password = next
                if !next.isEmpty { updated.sandboxProxy.clearPassword = false }
                draft = updated
            })
        Section("沙箱代理") {
            draftField(
                "HTTP Proxy",
                cur.sandboxProxy.http,
                get: { $0.sandboxProxy.http },
                set: { $0.sandboxProxy.http = $1 })
            draftField(
                "HTTPS Proxy",
                cur.sandboxProxy.https,
                get: { $0.sandboxProxy.https },
                set: { $0.sandboxProxy.https = $1 })
            draftField(
                "No Proxy",
                cur.sandboxProxy.noProxy,
                get: { $0.sandboxProxy.noProxy },
                set: { $0.sandboxProxy.noProxy = $1 })
            draftField(
                "Username",
                cur.sandboxProxy.username,
                get: { $0.sandboxProxy.username },
                set: { $0.sandboxProxy.username = $1 })
            SecureField(prompt, text: passwordBinding)
            if hasPassword {
                proxyClearPasswordRow(clearing: cur.sandboxProxy.clearPassword)
            }
        }
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
        .disabled(working)
    }
}

private extension AgySettingsView {
    func draftField(
        _ title: LocalizedStringKey,
        _ value: String,
        get: @escaping @Sendable (AgySettingsDraft) -> String,
        set: @escaping @Sendable (inout AgySettingsDraft, String) -> Void
    ) -> some View {
        TextField(title, text: bind(value, get: get, set: set))
    }

    static func passwordPlaceholder(hasPassword: Bool, clearing: Bool) -> String {
        if hasPassword && clearing {
            return String(localized: "保存后将清除已保存的密码")
        }
        if hasPassword {
            return String(localized: "已设置密码（留空保持不变）")
        }
        return String(localized: "可选密码")
    }

    @ViewBuilder
    func proxyClearPasswordRow(clearing: Bool) -> some View {
        if clearing {
            HStack {
                TitledRow(
                    title: String(localized: "清除已保存的代理密码"),
                    summary: String(localized: "保存后将清除已保存的密码"))
                Spacer()
                Button("取消清除") {
                    draft?.sandboxProxy.clearPassword = false
                }
                .buttonStyle(.bordered)
            }
        } else {
            Button("清除已保存的代理密码", role: .destructive) {
                guard var updated = draft else { return }
                updated.sandboxProxy.clearPassword = true
                updated.sandboxProxy.password = ""
                draft = updated
            }
        }
    }

    var workspacesSection: some View {
        Section {
            TextEditor(text: $workspacesText)
                .frame(minHeight: 80)
                .font(.footnote.monospaced())
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
        } header: {
            Text("可信工作区")
        } footer: {
            Text("每行填写一个绝对目录路径。")
        }
        .disabled(working)
    }

    func bind<T: Sendable>(
        _ fallback: T,
        get: @escaping @Sendable (AgySettingsDraft) -> T,
        set: @escaping @Sendable (inout AgySettingsDraft, T) -> Void
    ) -> Binding<T> {
        Binding {
            draft.map(get) ?? fallback
        } set: { value in
            guard var updated = draft else { return }
            set(&updated, value)
            draft = updated
        }
    }

    func load() async {
        loadError = ""
        do {
            apply(try await store.calls.agySettings())
        } catch {
            loadError = error.localizedDescription
        }
    }

    func apply(_ data: AgySettings) {
        base = data
        draft = AgySettingsDraft(data)
        workspacesText = data.trustedWorkspaces.joined(separator: "\n")
        loadError = ""
    }

    func save() {
        guard let base, let currentDraft = draft, dirty, !working else { return }
        var prepared = currentDraft
        prepared.trustedWorkspaces = workspacesText.nonEmptyLines
        let snapshot = prepared
        working = true
        Task {
            defer { working = false }
            do {
                apply(try await store.calls.saveAgySettings(base: base, draft: snapshot))
            } catch {
                failure = ConfigFailure(String(localized: "保存失败"), error)
            }
        }
    }
}
