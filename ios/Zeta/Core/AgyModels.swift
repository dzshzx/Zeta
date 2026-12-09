import Foundation

struct AgyOrchestrator: Codable, Sendable, Equatable {
    var planner: String
    var executor: String
    var plannerModel: String?
    var plannerEffort: String?
    var executorModel: String?
    var executorEffort: String?
}

struct AgySandboxProxy: Codable, Sendable, Equatable {
    let http: String
    let https: String
    let noProxy: String
    let username: String
    let hasPassword: Bool
}

struct AgyGCP: Codable, Sendable, Equatable {
    var project: String
    var location: String
}

struct AgySettings: Codable, Sendable, Equatable {
    let enableTerminalSandbox: Bool
    let allowNonWorkspaceAccess: Bool
    let artifactReviewPolicy: String
    let useG1Credits: Bool
    let orchestrator: AgyOrchestrator
    let sandboxProxy: AgySandboxProxy
    @OrEmpty var trustedWorkspaces: [String]
    let customModelsConfig: String
    let gcp: AgyGCP
}

/// 设置页的整页草稿（对应 Go coreapi.AgySettingsDraft），和打开时读到的 AgySettings 一起发给 config.agy.settings.update：
/// 核心只写草稿相对读到的设置改过的字段，页面打开期间别处对 settings.json 的修改不被盖掉。
/// 代理密码留空表示不变；编排模型照读到的原值填就不会被改写。
struct AgySettingsDraft: Encodable, Sendable, Equatable {
    struct Orchestrator: Encodable, Sendable, Equatable {
        var plannerModel: String
        var plannerEffort: String
        var executorModel: String
        var executorEffort: String
    }

    struct SandboxProxy: Encodable, Sendable, Equatable {
        var http: String
        var https: String
        var noProxy: String
        var username: String
        var password = ""
        var clearPassword = false
    }

    var enableTerminalSandbox: Bool
    var allowNonWorkspaceAccess: Bool
    var artifactReviewPolicy: String
    var useG1Credits: Bool
    var orchestrator: Orchestrator
    var sandboxProxy: SandboxProxy
    var trustedWorkspaces: [String]
    var customModelsConfig: String
    var gcp: AgyGCP

    /// 照读到的设置原样填的草稿（没有改动）。
    init(_ settings: AgySettings) {
        let orch = settings.orchestrator
        enableTerminalSandbox = settings.enableTerminalSandbox
        allowNonWorkspaceAccess = settings.allowNonWorkspaceAccess
        artifactReviewPolicy = settings.artifactReviewPolicy
        useG1Credits = settings.useG1Credits
        orchestrator = Orchestrator(
            plannerModel: Self.model(orch.plannerModel, raw: orch.planner),
            plannerEffort: orch.plannerEffort ?? "",
            executorModel: Self.model(orch.executorModel, raw: orch.executor),
            executorEffort: orch.executorEffort ?? "")
        sandboxProxy = SandboxProxy(
            http: settings.sandboxProxy.http,
            https: settings.sandboxProxy.https,
            noProxy: settings.sandboxProxy.noProxy,
            username: settings.sandboxProxy.username)
        trustedWorkspaces = settings.trustedWorkspaces
        customModelsConfig = settings.customModelsConfig
        gcp = settings.gcp
    }

    /// 相对打开时读到的设置是否有未保存改动；可传未拆分的工作区文本，仅在其余字段未变时才逐行比对。
    func isDirty(against base: AgySettings, workspacesText: String? = nil) -> Bool {
        if baseFieldsChanged(against: base) || proxyChanged(against: base.sandboxProxy) {
            return true
        }
        if let workspacesText {
            return !Self.matchesLines(workspacesText, expected: base.trustedWorkspaces)
        }
        return trustedWorkspaces != base.trustedWorkspaces
    }

    private func baseFieldsChanged(against base: AgySettings) -> Bool {
        let orch = base.orchestrator
        return enableTerminalSandbox != base.enableTerminalSandbox
            || allowNonWorkspaceAccess != base.allowNonWorkspaceAccess
            || artifactReviewPolicy != base.artifactReviewPolicy
            || useG1Credits != base.useG1Credits
            || customModelsConfig != base.customModelsConfig
            || gcp != base.gcp
            || orchestrator != Orchestrator(
                plannerModel: Self.model(orch.plannerModel, raw: orch.planner),
                plannerEffort: orch.plannerEffort ?? "",
                executorModel: Self.model(orch.executorModel, raw: orch.executor),
                executorEffort: orch.executorEffort ?? "")
    }

    private func proxyChanged(against base: AgySandboxProxy) -> Bool {
        if sandboxProxy.http != base.http || sandboxProxy.https != base.https
            || sandboxProxy.noProxy != base.noProxy || sandboxProxy.username != base.username {
            return true
        }
        let clearing = sandboxProxy.clearPassword && base.hasPassword
        return clearing || (!sandboxProxy.clearPassword && !sandboxProxy.password.isEmpty)
    }

    private static func matchesLines(_ text: String, expected: [String]) -> Bool {
        var index = 0
        for raw in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { continue }
            guard index < expected.count, expected[index] == trimmed else { return false }
            index += 1
        }
        return index == expected.count
    }

    /// 编排角色的模型：按目录认出的基础模型，认不出时用 settings.json 里的原串（同 Go 的 cmp.Or）。
    private static func model(_ resolved: String?, raw: String) -> String {
        guard let resolved, !resolved.isEmpty else { return raw }
        return resolved
    }
}

extension AgySettingsDraft.SandboxProxy {
    enum CodingKeys: String, CodingKey {
        case http, https, noProxy, username, password, clearPassword
    }

    func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(http, forKey: .http)
        try container.encode(https, forKey: .https)
        try container.encode(noProxy, forKey: .noProxy)
        try container.encode(username, forKey: .username)
        if !clearPassword, !password.isEmpty {
            try container.encode(password, forKey: .password)
        }
        if clearPassword {
            try container.encode(true, forKey: .clearPassword)
        }
    }
}

struct AgyPlugin: Decodable, Sendable, Identifiable {
    let name: String
    let version: String?
    let description: String?
    let enabled: Bool
    let source: String?

    var id: String { name }
}

struct AgyHookEntry: Decodable, Sendable, Identifiable {
    let name: String
    let scope: String
    let plugin: String?
    let readOnly: Bool?
    let enabled: Bool
    let event: String
    let matcher: String?
    let command: String
    let timeout: Int?
    let events: [String]?
    let commandCount: Int

    var id: String { "\(scope):\(plugin ?? ""):\(name)" }
    var isReadOnly: Bool { readOnly == true }
}

struct AgyHooksView: Decodable, Sendable {
    let userPath: String
    let projectPath: String?
    @Zeroed var disabled = false
    @OrEmpty var hooks: [AgyHookEntry]
}

struct AgySidecar: Decodable, Sendable, Identifiable {
    let id: String
    let displayName: String
    let description: String?
    let command: String?
    let builtin: String?
    let restartPolicy: String?
    let plugin: String?
    let enabled: Bool
    let projectId: String?
}

struct ArtifactInfo: Decodable, Sendable, Identifiable, Hashable {
    let name: String
    /// 产物在主机上的真实文件路径。
    let path: String?
    /// 核心按文件内容认的种类：image、markdown、text、binary。
    let kind: String?
    /// 核心定的分组：image、document、other，产物页照它分块画。
    let group: String?
    let summary: String?
    let userFacing: Bool?
    let updatedAt: String?
    let size: Int64
    /// 图片产物从哪里取（会话记录里的图，经核心桥的 image 取）。
    let image: ChatImage?
    /// 文字产物正文开头的一小段，给清单里的卡片预览。
    let preview: String?

    var id: String { name }
}

struct ArtifactContent: Decodable, Sendable {
    let name: String
    /// 产物在主机上的真实文件路径。
    let path: String?
    let kind: String?
    let summary: String?
    let content: String
    let truncated: Bool?
    let size: Int64
}

struct SwarmMember: Decodable, Sendable, Identifiable {
    let name: String
    let model: String?
    /// 由中枢统一解析好的模型显示名，缺省时回退 model。
    let modelName: String?
    let role: String?
    let status: String
    let conversationId: String?
    /// 状态按界面语言写好的字（中枢给的，同看板上的说法）。
    let statusText: String?

    var id: String { name }
    /// 显示用的状态：中枢给的字，没有时是状态原值。
    var statusLabel: String { statusText.nonEmpty ?? status }
    /// 显示用的模型：中枢给的可读名，没有时回退原模型 ID。
    var modelLabel: String? { modelName.nonEmpty ?? model.nonEmpty }
}

struct SwarmState: Decodable, Sendable {
    let title: String?
    let members: [SwarmMember]
    let workingCount: Int?
    let alertCount: Int?
    /// 后端读不了这个协同工作板（远程设备不支持）：这时成员为空不是还在读取。
    let remoteUnsupported: Bool?

    var activeMembers: [SwarmMember] {
        members.filter { $0.status != "killed" && $0.status != "stopped" }
    }

    var hasBoard: Bool {
        !activeMembers.isEmpty || remoteUnsupported == true
    }
}
