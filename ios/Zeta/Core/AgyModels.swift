import Foundation

struct AgyOrchestrator: Codable, Sendable {
    var planner: String
    var executor: String
    var plannerModel: String?
    var plannerEffort: String?
    var executorModel: String?
    var executorEffort: String?
}

struct AgyOrchestratorPatch: Encodable, Sendable {
    var planner: String?
    var executor: String?
    var plannerModel: String?
    var plannerEffort: String?
    var executorModel: String?
    var executorEffort: String?

    static func planner(model: String, effort: String? = nil) -> Self {
        Self(plannerModel: model, plannerEffort: effort)
    }

    static func executor(model: String, effort: String? = nil) -> Self {
        Self(executorModel: model, executorEffort: effort)
    }
}

struct AgySandboxProxy: Decodable, Sendable {
    let http: String
    let https: String
    let noProxy: String
    let username: String
    let hasPassword: Bool
}

struct AgySandboxProxyPatch: Encodable, Sendable {
    var http: String?
    var https: String?
    var noProxy: String?
    var username: String?
    var password: String?
    var clearPassword = false

    enum CodingKeys: String, CodingKey {
        case http, https, noProxy, username, password, clearPassword
    }

    func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encodeIfPresent(http, forKey: .http)
        try container.encodeIfPresent(https, forKey: .https)
        try container.encodeIfPresent(noProxy, forKey: .noProxy)
        try container.encodeIfPresent(username, forKey: .username)
        if let password, !password.isEmpty {
            try container.encode(password, forKey: .password)
        }
        if clearPassword {
            try container.encode(true, forKey: .clearPassword)
        }
    }
}

struct AgyGCP: Codable, Sendable {
    var project: String
    var location: String
}

struct AgySettings: Decodable, Sendable {
    let enableTerminalSandbox: Bool
    let allowNonWorkspaceAccess: Bool
    let artifactReviewPolicy: String
    let useG1Credits: Bool
    let queuedMessages: String
    let orchestrator: AgyOrchestrator
    let sandboxProxy: AgySandboxProxy
    @OrEmpty var trustedWorkspaces: [String]
    let customModelsConfig: String
    let gcp: AgyGCP
}

struct AgySettingsPatch: Encodable, Sendable {
    var toolPermission: String?
    var enableTerminalSandbox: Bool?
    var allowNonWorkspaceAccess: Bool?
    var artifactReviewPolicy: String?
    var useG1Credits: Bool?
    var queuedMessages: String?
    var orchestrator: AgyOrchestratorPatch?
    var sandboxProxy: AgySandboxProxyPatch?
    var trustedWorkspaces: [String]?
    var customModelsConfig: String?
    var gcp: AgyGCP?
}

struct AgySettingsUpdateRequest: Encodable, Sendable {
    let backend: String
    let patch: AgySettingsPatch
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
    let hooks: [AgyHookEntry]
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
}
