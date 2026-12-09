import Foundation

// 设备的「Claude Code 配置」各页用的类型：那台核心的 config.*、system.* 的结果（照 helper/coreapi/config.go 的 JSON），
// 和核心桥 claudecfg.* 的结果（hub/mobile/claudecfg.go）。Go 的空切片会编成 null，数组都经 OrEmpty 解成空的。

/// 解 null 或缺省的数组成空数组。
@propertyWrapper
struct OrEmpty<Element: Decodable & Sendable>: Decodable, Sendable {
    var wrappedValue: [Element]

    init(wrappedValue: [Element] = []) { self.wrappedValue = wrappedValue }

    init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        wrappedValue = container.decodeNil() ? [] : try container.decode([Element].self)
    }
}

extension OrEmpty: Equatable where Element: Equatable {}

extension OrEmpty: Encodable where Element: Encodable {
    func encode(to encoder: any Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(wrappedValue)
    }
}
extension OrEmpty: Hashable where Element: Hashable {}

extension KeyedDecodingContainer {
    func decode<T: Decodable & Sendable>(_ type: OrEmpty<T>.Type, forKey key: Key) throws -> OrEmpty<T> {
        try decodeIfPresent(type, forKey: key) ?? OrEmpty()
    }
}

/// 有零值的类型：Zeroed 在字段缺了或为 null 时用它。
protocol ZeroValue {
    static var zero: Self { get }
}

extension String: ZeroValue { static var zero: String { "" } }
extension Bool: ZeroValue { static var zero: Bool { false } }
extension Array: ZeroValue { static var zero: Array { [] } }
extension Int: ZeroValue { static var zero: Int { 0 } }
extension Int64: ZeroValue { static var zero: Int64 { 0 } }

/// 解缺省或 null 的字段成零值（同 OrEmpty，不只管数组）：比自己新的核心可能少给认识的字段（工具描述，Harnesses.swift）。
@propertyWrapper
struct Zeroed<Value: ZeroValue & Decodable>: Decodable {
    var wrappedValue: Value

    init(wrappedValue: Value) { self.wrappedValue = wrappedValue }

    init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        wrappedValue = container.decodeNil() ? .zero : try container.decode(Value.self)
    }
}

extension Zeroed: Sendable where Value: Sendable {}
extension Zeroed: Equatable where Value: Equatable {}
extension Zeroed: Hashable where Value: Hashable {}

extension KeyedDecodingContainer {
    func decode<T: ZeroValue & Decodable>(_ type: Zeroed<T>.Type, forKey key: Key) throws -> Zeroed<T> {
        try decodeIfPresent(type, forKey: key) ?? Zeroed(wrappedValue: .zero)
    }
}

/// 不看内容的结果（只要成没成）。
struct Ignored: Decodable, Sendable {
    init(from decoder: any Decoder) throws {}
}

// MARK: 中枢自己管的

/// claudecfg.local：客户端本地存的这台的几项，和这台的默认工作目录。
struct ClaudeLocal: Decodable, Sendable {
    let autoCompact: Bool
    let compactPercent: Int
    @OrEmpty var compactPercents: [Int]
    @OrEmpty var compactWindows: [Int64]
    @OrEmpty var autoCompactLimits: [Int64]
    @OrEmpty var idleChoices: [Int]
    let autoTitle: Bool
    let cwd: String
}

/// claudecfg.defaults / claudecfg.effort 返回的默认思考强度配置页单行（对应 hub/claudecfg.EffortRow）。
struct EffortRow: Decodable, Sendable, Hashable, Identifiable {
    let model: String
    @Zeroed var title = ""
    @Zeroed var value = ""
    @OrEmpty var levels: [String] = []

    var id: String { model }
}

/// claudecfg.defaults / claudecfg.effort 返回的默认思考强度统一投影（对应 hub/claudecfg.EffortConfig）。
/// inlineLevels 非空即表示内联思考强度下拉可见；inlineClearable 为真表示允许选空串清回工具内置默认。
struct EffortConfig: Decodable, Sendable, Hashable {
    @Zeroed var mode = ""
    @OrEmpty var rows: [EffortRow] = []
    @Zeroed var inlineValue = ""
    @OrEmpty var inlineLevels: [String] = []
    @Zeroed var inlineClearable = false
}

/// claudecfg.defaults：合并读取的远端默认配置、同步后的本地偏好与统一投影的默认思考强度配置。
struct DeviceDefaults: Decodable, Sendable {
    let defaults: ConfigDefaults
    let local: ClaudeLocal
    let effort: EffortConfig?
}

/// claudecfg.models 的一项。
struct ModelChoice: Decodable, Sendable, Hashable {
    let value: String
    let label: String
    let id: String
    let idName: String?
    let older: Bool
    let effortLevels: [String]?
    let orchestrator: Bool?
    let preset: String?

    init(
        value: String, label: String, id: String, idName: String? = nil,
        older: Bool, effortLevels: [String]?, orchestrator: Bool?, preset: String?
    ) {
        self.value = value
        self.label = label
        self.id = id
        self.idName = idName
        self.older = older
        self.effortLevels = effortLevels
        self.orchestrator = orchestrator
        self.preset = preset
    }

    var isOrchestrator: Bool { orchestrator == true }
    var presetLabel: String {
        if let preset, !preset.isEmpty { return preset }
        return label
    }

    /// 按模型说是哪个模型时给人看的名字：非中转且 idName 非空且不等于 id 时返回 idName，否则返回 label。
    func shownName(isRelay: Bool) -> String {
        if !isRelay, let idName, !idName.isEmpty, idName != id {
            return idName
        }
        return label
    }
}

/// claudecfg.models 返回的双模型编排可选基础模型及其规范化思考强度档位。
struct OrchestratorModel: Decodable, Sendable, Hashable {
    let value: String
    let label: String
    @Zeroed var id = ""
    @OrEmpty var effortLevels: [String] = []
    @Zeroed var defaultEffort = ""

    func matches(_ target: String) -> Bool {
        !target.isEmpty && (value == target || (!id.isEmpty && id == target))
    }

    /// 按与 hub/claudecfg.ResolveOrchestratorEffort 一致的规则解析切换到本模型后的思考强度：
    /// 保留仍受支持的当前档位，否则优先采用中枢声明的 defaultEffort，再回退 high 或首个受支持档位。
    func resolvedEffort(current: String) -> String {
        guard !effortLevels.isEmpty else { return "" }
        if !current.isEmpty, effortLevels.contains(current) { return current }
        if !defaultEffort.isEmpty, effortLevels.contains(defaultEffort) { return defaultEffort }
        if effortLevels.contains("high") { return "high" }
        return effortLevels[0]
    }

    /// 按两轮匹配可选基础模型（先精确匹配 value 或非空 id，未命中再剥离思考强度变体后缀重查，同 hub/claudecfg.MatchOrchestratorModel）。
    static func match(_ target: String, in candidates: [OrchestratorModel]) -> OrchestratorModel? {
        guard !target.isEmpty else { return nil }
        if let exact = candidates.first(where: { $0.matches(target) }) {
            return exact
        }
        for level in ConfigLabels.effortLevels {
            let suffix = "-\(level)"
            guard target.hasSuffix(suffix) else { continue }
            let base = String(target.dropLast(suffix.count))
            if !base.isEmpty, let matched = candidates.first(where: { $0.matches(base) }) {
                return matched
            }
        }
        return nil
    }
}

struct ModelChoices: Decodable, Sendable, Equatable {
    /// harness、relay、unknown
    let source: String
    @OrEmpty var models: [ModelChoice] = []
    @OrEmpty var orchestratorModels: [OrchestratorModel] = []
}

// MARK: 新对话默认、主机

struct ModelEffort: Decodable, Sendable, Hashable {
    let model: String
    let level: String
}

struct ConfigDefaults: Decodable, Sendable {
    let model: String
    let permissionMode: String
    @OrEmpty var efforts: [ModelEffort]
    let effort: String
    let compactWindow: Int64
    /// 只有 Antigravity 有：默认工具放行（request-review、proceed-in-sandbox、always-proceed、strict），Claude Code 没有这一项。
    let toolPermission: String?
    /// 只有 Codex CLI 有：~/.codex/config.toml 顶层的 approval_policy 与 sandbox_mode。
    @Zeroed var approvalPolicy = ""
    @Zeroed var sandboxMode = ""
    /// 只有 Codex CLI 有：自动压缩阈值与计数范围。
    @Zeroed var autoCompactTokenLimit: Int64 = 0
    @Zeroed var autoCompactTokenLimitScope = ""

    /// 判断与 another 在思考强度投影输入（model / effort / efforts）上是否一致。
    func sameEffortInputs(as other: ConfigDefaults) -> Bool {
        model == other.model && effort == other.effort && efforts == other.efforts
    }

    /// 供 claudecfg.effort 投影使用的默认配置子集。
    var effortParams: [String: any Sendable] {
        [
            "model": model,
            "effort": effort,
            "efforts": efforts.map { ["model": $0.model, "level": $0.level] }
        ]
    }
}

struct IdleReply: Decodable, Sendable {
    let minutes: Int
}

struct ClaudeVersion: Decodable, Sendable {
    let version: String?
}

struct ClaudeUpdate: Decodable, Sendable {
    let succeeded: Bool
    let before: String
    let version: String
    let output: String
    let note: String

    enum CodingKeys: String, CodingKey {
        case before, version, output, note
        case succeeded = "ok"
    }

    init(succeeded: Bool, before: String, version: String, output: String, note: String = "") {
        self.succeeded = succeeded
        self.before = before
        self.version = version
        self.output = output
        self.note = note
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        succeeded = try container.decodeIfPresent(Bool.self, forKey: .succeeded) ?? false
        before = try container.decodeIfPresent(String.self, forKey: .before) ?? ""
        version = try container.decodeIfPresent(String.self, forKey: .version) ?? ""
        output = try container.decodeIfPresent(String.self, forKey: .output) ?? ""
        note = try container.decodeIfPresent(String.self, forKey: .note) ?? ""
    }
}

// MARK: 记忆

struct ConfigFile: Decodable, Sendable, Hashable {
    let path: String
    let exists: Bool
    let size: Int64
}

struct MemoryProject: Decodable, Sendable, Hashable {
    let key: String
    let label: String
    let count: Int
    let `default`: Bool
}

struct MemoryEntry: Decodable, Sendable, Hashable {
    let path: String
    let fileName: String
    let name: String
    let description: String
    let type: String
    let size: Int64
}

struct MemoryPage: Decodable, Sendable {
    let autoMemory: Bool
    @Zeroed var autoDream = false
    let forcedOff: Bool
    let customDir: String
    let instructions: ConfigFile
    @OrEmpty var projects: [MemoryProject]
    let selected: String
    let dir: String
    let index: ConfigFile?
    @OrEmpty var files: [MemoryEntry]
}

struct ConfigDocument: Decodable, Sendable {
    let content: String
    let sha: String
    let exists: Bool
}

struct WriteReply: Decodable, Sendable {
    let sha: String?
    let conflict: Bool?
}

// MARK: Skills

struct Skill: Decodable, Sendable, Hashable {
    let name: String
    let title: String
    let description: String
    let enabled: Bool
    let valid: Bool
}

struct SyncedSkill: Decodable, Sendable, Hashable {
    let name: String
    let description: String
    let enabled: Bool
}

struct SkillsPage: Decodable, Sendable {
    @OrEmpty var user: [Skill]
    @OrEmpty var synced: [SyncedSkill]
}

struct SkillImport: Decodable, Sendable {
    let name: String
    let exists: Bool
    let existingDescription: String
    let replaced: Bool
    let enabled: Bool
}

// MARK: Subagent

struct Subagent: Decodable, Sendable, Hashable {
    let file: String
    let name: String
    let description: String
    let model: String
    /// 前言里 effort 的原值，没写为空；不认得的档位也照原样带出来。旧版核心不给这一项，解成 nil
    let effort: String?
    /// nil 是全部工具
    let tools: [String]?
    let prompt: String
    @OrEmpty var extraKeys: [String]
    let sha: String

    static func == (lhs: Subagent, rhs: Subagent) -> Bool { lhs.file == rhs.file && lhs.sha == rhs.sha }
    func hash(into hasher: inout Hasher) { hasher.combine(file) }

    /// 交回 config.agents.save 的 original。
    var params: [String: any Sendable] {
        var out: [String: any Sendable] = [
            "file": file, "name": name, "description": description, "model": model, "effort": effort ?? "",
            "prompt": prompt, "extraKeys": extraKeys, "sha": sha
        ]
        if let tools { out["tools"] = tools }
        return out
    }
}

struct SavedAgent: Decodable, Sendable {
    let file: String
}

/// 一个 [McpServer]、[McpTool] 或 [Subagent]：null 是一个都没有。
struct ListOf<Element: Decodable & Sendable>: Decodable, Sendable {
    let items: [Element]

    init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        items = container.decodeNil() ? [] : try container.decode([Element].self)
    }
}
