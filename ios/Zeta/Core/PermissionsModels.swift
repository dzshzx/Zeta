import Foundation

// 工具权限页（config.permissions.*）的数据模型，对应 helper/coreapi/config.go 的工具权限部分。

struct PermRule: Decodable, Sendable, Hashable {
    let behavior: String
    let rule: String

    var params: [String: any Sendable] { ["behavior": behavior, "rule": rule] }
}

struct RuleView: Decodable, Sendable, Hashable {
    let behavior: String
    let rule: String
    let malformed: Bool

    var plain: PermRule { PermRule(behavior: behavior, rule: rule) }
}

struct ToolState: Decodable, Sendable, Hashable {
    let behavior: String
    let inherited: Bool
    @OrEmpty var specific: [PermRule]

    static func == (lhs: ToolState, rhs: ToolState) -> Bool {
        lhs.behavior == rhs.behavior && lhs.inherited == rhs.inherited && lhs.specific == rhs.specific
    }
    func hash(into hasher: inout Hasher) { hasher.combine(behavior) }
}

struct ToolView: Decodable, Sendable, Hashable {
    let name: String
    let label: String
    let example: String
    let rule: String
    let own: String
    let more: Bool
    let state: ToolState
}

struct BulkChange: Decodable, Sendable, Hashable {
    @OrEmpty var add: [PermRule]
    @OrEmpty var remove: [PermRule]
    @Zeroed var summary = ""

    var isEmpty: Bool { add.isEmpty && remove.isEmpty }
    static func == (lhs: BulkChange, rhs: BulkChange) -> Bool {
        lhs.add == rhs.add && lhs.remove == rhs.remove && lhs.summary == rhs.summary
    }
    func hash(into hasher: inout Hasher) { hasher.combine(add.count) }
}

struct BulkPair: Decodable, Sendable, Hashable {
    let enable: BulkChange
    let disable: BulkChange
}

struct ServerView: Decodable, Sendable, Hashable {
    let name: String
    let rule: String
    let scope: String
    let oauth: Bool
    let state: ToolState
    let bulk: BulkPair
}

/// Claude Code settings.json 顶层的 autoMode 规则集。
struct AutoModeConfig: Codable, Sendable, Hashable {
    @OrEmpty var allow: [String] = []
    @OrEmpty var environment: [String] = []
    @OrEmpty var hardDeny: [String] = []
    @OrEmpty var softDeny: [String] = []

    enum CodingKeys: String, CodingKey {
        case allow, environment
        case hardDeny = "hard_deny"
        case softDeny = "soft_deny"
    }

    init(allow: [String] = [], environment: [String] = [], hardDeny: [String] = [], softDeny: [String] = []) {
        self.allow = allow
        self.environment = environment
        self.hardDeny = hardDeny
        self.softDeny = softDeny
    }

    var isEmpty: Bool { allow.isEmpty && environment.isEmpty && hardDeny.isEmpty && softDeny.isEmpty }
    var ruleCount: Int { allow.count + environment.count + hardDeny.count + softDeny.count }
    var params: [String: any Sendable] {
        ["allow": allow, "environment": environment, "hard_deny": hardDeny, "soft_deny": softDeny]
    }
}

struct PermissionsPage: Decodable, Sendable {
    @Zeroed var version = ""
    @OrEmpty var rules: [RuleView]
    @OrEmpty var builtin: [ToolView]
    let builtinBulk: BulkPair
    @OrEmpty var servers: [ServerView]
    @OrEmpty var serverTools: [ToolView]
    let focus: ServerView?
    let autoMode: AutoModeConfig?
    @OrEmpty var additionalDirectories: [String]
    @Zeroed var disableBypassPermissionsMode = ""
}
