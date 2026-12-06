import SwiftUI

private enum AgyPolicyLabels {
    static let reviewPols = ["", "asks-for-review", "agent-decides", "always-proceed"]
    static let queuePols = ["", "queue", "send-immediately"]

    static func review(_ value: String) -> String {
        switch value {
        case "": String(localized: "默认")
        case "asks-for-review": String(localized: "每次请你审查")
        case "agent-decides": String(localized: "由模型自行判断")
        case "always-proceed": String(localized: "不审查，直接继续")
        default: value
        }
    }

    static func queue(_ value: String) -> String {
        switch value {
        case "": String(localized: "默认")
        case "queue": String(localized: "排队等待")
        case "send-immediately": String(localized: "立即发送")
        default: value
        }
    }
}

struct AgySettingsView: View {
    let store: ClaudeConfigStore
    @State private var settings: AgySettings?
    /// 文本框上次照着填的设置：保存文本框时作为 base 发给核心，核心只写改过的项。
    @State private var fieldsBase: AgySettings?
    @State private var working = false
    @State private var failure: ConfigFailure?
    @State private var proxyHTTP = ""
    @State private var proxyHTTPS = ""
    @State private var proxyNo = ""
    @State private var proxyUser = ""
    @State private var proxyPass = ""
    @State private var customModels = ""
    @State private var gcpProject = ""
    @State private var gcpLocation = ""
    @State private var workspaces = ""

    var body: some View {
        Form {
            if let current = settings {
                policySection(current)
                orchestratorSection(current.orchestrator)
                modelsGcpSection
                proxySection(current)
                workspacesSection
            } else {
                LoadingRow()
            }
        }
        .navigationTitle("\(store.info.names.title) 高级设置")
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("保存") { saveFields() }
                    .disabled(settings == nil || working)
            }
        }
        .task {
            async let loadSettings: Void = load()
            if store.models.source == "unknown" {
                await store.loadModels()
            }
            await loadSettings
        }
        .configFailure($failure)
    }

    @ViewBuilder
    private func policySection(_ cur: AgySettings) -> some View {
        Section("权限与沙箱") {
            Toggle(
                "终端沙箱",
                isOn: binding(cur.enableTerminalSandbox) { AgySettingsPatch(enableTerminalSandbox: $0) })
            Toggle(
                "允许访问工作区外文件",
                isOn: binding(cur.allowNonWorkspaceAccess) { AgySettingsPatch(allowNonWorkspaceAccess: $0) })
            policyPicker(
                "产物审查策略",
                AgyPolicyLabels.reviewPols,
                current: cur.artifactReviewPolicy,
                label: AgyPolicyLabels.review,
                selection: binding(cur.artifactReviewPolicy) { AgySettingsPatch(artifactReviewPolicy: $0) })
            Toggle(
                "使用 Google One AI Credits",
                isOn: binding(cur.useG1Credits) { AgySettingsPatch(useG1Credits: $0) })
            policyPicker(
                "排队消息处理",
                AgyPolicyLabels.queuePols,
                current: cur.queuedMessages,
                label: AgyPolicyLabels.queue,
                selection: binding(cur.queuedMessages) { AgySettingsPatch(queuedMessages: $0) })
        }
        .disabled(working)
    }

    private struct OrchestratorRole {
        let modelTitle: String
        let effortTitle: String
        let raw: String
        let resolvedModel: String
        let resolvedEffort: String
        let makePatch: (String, String?) -> AgyOrchestratorPatch
    }

    @ViewBuilder
    private func orchestratorSection(_ orch: AgyOrchestrator) -> some View {
        Section {
            orchestratorRolePickers(OrchestratorRole(
                modelTitle: String(localized: "规划模型"),
                effortTitle: String(localized: "规划思考强度"),
                raw: orch.planner,
                resolvedModel: orch.plannerModel ?? "",
                resolvedEffort: orch.plannerEffort ?? "",
                makePatch: { AgyOrchestratorPatch.planner(model: $0, effort: $1) }))
            orchestratorRolePickers(OrchestratorRole(
                modelTitle: String(localized: "执行模型"),
                effortTitle: String(localized: "执行思考强度"),
                raw: orch.executor,
                resolvedModel: orch.executorModel ?? "",
                resolvedEffort: orch.executorEffort ?? "",
                makePatch: { AgyOrchestratorPatch.executor(model: $0, effort: $1) }))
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
        let target = role.resolvedModel.isEmpty ? role.raw : role.resolvedModel
        let matched = candidates.first { $0.matches(target) }
        let effective = matched?.value ?? target
        let modelBinding = Binding<String>(
            get: { effective },
            set: { next in
                guard next != effective else { return }
                patch(AgySettingsPatch(orchestrator: role.makePatch(next, nil)))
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
            let current = role.resolvedEffort
            let effortBinding = Binding<String>(
                get: { current },
                set: { next in
                    guard next != current, !next.isEmpty else { return }
                    patch(AgySettingsPatch(orchestrator: role.makePatch(matched.value, next)))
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

    private var modelsGcpSection: some View {
        Section("自定义模型与 GCP") {
            TextField("自定义模型配置路径", text: $customModels)
            TextField("GCP Project", text: $gcpProject)
            TextField("GCP Location", text: $gcpLocation)
        }
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
    }

    @ViewBuilder
    private func proxySection(_ cur: AgySettings) -> some View {
        Section("沙箱代理") {
            TextField("HTTP Proxy", text: $proxyHTTP)
            TextField("HTTPS Proxy", text: $proxyHTTPS)
            TextField("No Proxy", text: $proxyNo)
            TextField("Username", text: $proxyUser)
            SecureField(cur.sandboxProxy.hasPassword ? "已设置密码（留空保持不变）" : "可选密码", text: $proxyPass)
            if cur.sandboxProxy.hasPassword {
                Button("清除已保存的代理密码", role: .destructive) {
                    patch(AgySettingsPatch(sandboxProxy: AgySandboxProxyPatch(clearPassword: true)))
                }
            }
        }
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
    }

    private var workspacesSection: some View {
        Section {
            TextEditor(text: $workspaces)
                .frame(minHeight: 80)
                .font(.footnote.monospaced())
        } header: {
            Text("可信工作区")
        } footer: {
            Text("每行填写一个绝对目录路径。")
        }
    }

    /// 取值为 options 的策略下拉；若当前值不在已知列表中则补充未知值兜底项。
    private func policyPicker(
        _ title: LocalizedStringKey,
        _ options: [String],
        current: String,
        label: @escaping (String) -> String,
        selection: Binding<String>
    ) -> some View {
        let allOptions = options.contains(current) ? options : options + [current]
        return Picker(title, selection: selection) {
            ForEach(allOptions, id: \.self) { Text(label($0)).tag($0) }
        }
    }

    private func binding<T: Sendable>(
        _ current: T, _ makePatch: @escaping (T) -> AgySettingsPatch
    ) -> Binding<T> {
        Binding(get: { current }, set: { patch(makePatch($0)) })
    }

    private func load() async {
        do {
            apply(try await store.calls.agySettings(), syncFields: true)
        } catch {
            failure = ConfigFailure(String(localized: "读取 \(store.info.names.title) 设置失败"), error)
        }
    }

    private func apply(_ data: AgySettings, syncFields: Bool) {
        settings = data
        guard syncFields else { return }
        fieldsBase = data
        proxyHTTP = data.sandboxProxy.http
        proxyHTTPS = data.sandboxProxy.https
        proxyNo = data.sandboxProxy.noProxy
        proxyUser = data.sandboxProxy.username
        proxyPass = ""
        customModels = data.customModelsConfig
        gcpProject = data.gcp.project
        gcpLocation = data.gcp.location
        workspaces = data.trustedWorkspaces.joined(separator: "\n")
    }

    /// 保存文本框：开关和下拉改了就各自立即保存，这里草稿只换上文本框的内容，连同它们上次照着填的设置一起发，
    /// 核心只写改过的项，页面打开期间别处对 settings.json 的修改（如终端里新加的信任工作区）不被盖掉。
    private func saveFields() {
        guard let base = fieldsBase else { return }
        var draft = AgySettingsDraft(base)
        draft.sandboxProxy = AgySettingsDraft.SandboxProxy(
            http: proxyHTTP,
            https: proxyHTTPS,
            noProxy: proxyNo,
            username: proxyUser,
            password: proxyPass)
        draft.trustedWorkspaces = workspaces.nonEmptyLines
        draft.customModelsConfig = customModels
        draft.gcp = AgyGCP(project: gcpProject, location: gcpLocation)
        save(syncFields: true) { try await store.calls.saveAgySettings(base: base, draft: draft) }
    }

    private func patch(_ body: AgySettingsPatch) {
        save(syncFields: false) { try await store.calls.updateAgySettings(body) }
    }

    private func save(syncFields: Bool, _ call: @escaping @MainActor () async throws -> AgySettings) {
        guard !working else { return }
        working = true
        Task {
            defer { working = false }
            do {
                apply(try await call(), syncFields: syncFields)
            } catch {
                failure = ConfigFailure(String(localized: "保存失败"), error)
            }
        }
    }
}
