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
        let candidates = store.models.models.filter { !$0.isOrchestrator }
        let effective = role.resolvedModel.isEmpty ? role.raw : role.resolvedModel
        let matched = candidates.first { $0.value == role.resolvedModel }
        let modelBinding = Binding<String>(
            get: { effective },
            set: { next in
                guard next != effective else { return }
                patch(AgySettingsPatch(orchestrator: role.makePatch(next, nil)))
            })
        Picker(role.modelTitle, selection: modelBinding) {
            Text("跟随默认").tag("")
            ForEach(candidates, id: \.value) { Text($0.label).tag($0.value) }
            if !effective.isEmpty, !candidates.contains(where: { $0.value == effective }) {
                Text(effective).tag(effective)
            }
        }
        if let matched {
            orchestratorEffortPicker(role, matched: matched)
        }
    }

    @ViewBuilder
    private func orchestratorEffortPicker(_ role: OrchestratorRole, matched: ModelChoice) -> some View {
        let allowed = matched.effortLevels ?? []
        let levels = ConfigLabels.effortLevels.filter { allowed.contains($0) }
        if !levels.isEmpty {
            let fallback = levels.contains("high") ? "high" : levels[0]
            let selected = role.resolvedEffort.isEmpty ? fallback : role.resolvedEffort
            let effortBinding = Binding<String>(
                get: { selected },
                set: { next in
                    guard next != selected, !next.isEmpty else { return }
                    patch(AgySettingsPatch(orchestrator: role.makePatch(matched.value, next)))
                })
            Picker(role.effortTitle, selection: effortBinding) {
                ForEach(levels, id: \.self) { Text(ConfigLabels.effort($0)).tag($0) }
                if !levels.contains(selected) {
                    Text(ConfigLabels.effort(selected)).tag(selected)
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

    private func saveFields() {
        patch(
            AgySettingsPatch(
                sandboxProxy: AgySandboxProxyPatch(
                    http: proxyHTTP,
                    https: proxyHTTPS,
                    noProxy: proxyNo,
                    username: proxyUser,
                    password: proxyPass.isEmpty ? nil : proxyPass),
                trustedWorkspaces: workspaces.nonEmptyLines,
                customModelsConfig: customModels,
                gcp: AgyGCP(project: gcpProject, location: gcpLocation)),
            syncFields: true)
    }

    private func patch(_ body: AgySettingsPatch, syncFields: Bool = false) {
        guard !working else { return }
        working = true
        Task {
            defer { working = false }
            do {
                apply(try await store.calls.updateAgySettings(body), syncFields: syncFields)
            } catch {
                failure = ConfigFailure(String(localized: "保存失败"), error)
            }
        }
    }
}
