import Foundation

// 设置各页从核心读的 JSON（hub/mobile 的 devices.go、accounts.go、diag.go）。

/// 方法 devices 的一项：设置里的一台设备。
struct DeviceInfo: Decodable, Sendable, Identifiable, Hashable {
    let id: String
    let name: String
    let customName: String
    let original: String
    let target: String
    let home: String
    let defaultCwd: String
    let via: String
    let hostname: String
    let fingerprint: String
    let off: Bool
    private let rawKey: String?
    /// 在用的中转名；used 是最要紧的额度窗口用了百分之几（按上游读数精度最多 2 位小数），没有时是 -1。
    let relay: String
    let used: Double
    let claudeRelay: String?
    let claudeUsed: Double?
    let agyRelay: String?
    let agyUsed: Double?
    let codexRelay: String?
    let codexUsed: Double?
    private let rawDefaultHarness: String?

    enum CodingKeys: String, CodingKey {
        case id, name, original, target, home, via, hostname, fingerprint, off, relay, used
        case customName = "custom_name"
        case defaultCwd = "default_cwd"
        case rawKey = "key"
        case rawDefaultHarness = "default_harness"
        case claudeRelay = "claude_relay"
        case claudeUsed = "claude_used"
        case agyRelay = "agy_relay"
        case agyUsed = "agy_used"
        case codexRelay = "codex_relay"
        case codexUsed = "codex_used"
    }

    /// 设备选用的直连登录密钥（"" 为自动，"zeta" 为 Zeta 密钥，或导入密钥编号）。
    var key: String { rawKey ?? "" }

    /// 这台设备新建对话默认用的工具，没写时是默认工具。
    var defaultHarness: String { Harness.named(rawDefaultHarness) }

    /// 首页那一行右边写的：断开、中转名或额度已用比例。
    var hint: String {
        if off { return String(localized: "已断开") }
        return Self.formatHint(relay: relay, used: used)
    }

    /// 指定工具的中转名或额度已用比例（devices 的结果按工具名分字段给）。
    func hint(for harness: String) -> String {
        if off { return "" }
        let fields = [
            Harness.claude: (claudeRelay, claudeUsed), Harness.agy: (agyRelay, agyUsed),
            Harness.codex: (codexRelay, codexUsed)
        ]
        let (relayName, usedShare) = fields[harness] ?? (nil, nil)
        return Self.formatHint(relay: relayName ?? "", used: usedShare ?? -1)
    }

    private static func formatHint(relay: String, used: Double) -> String {
        if !relay.isEmpty { return String(localized: "中转 \(relay)") }
        guard used >= 0 else { return "" }
        let shown = (used / 100).formatted(.percent.precision(.fractionLength(0...2)))
        return String(localized: "已用 \(shown)")
    }
}

/// 目录未核对确认弹窗的状态。
struct CwdCheck: Sendable {
    let path: String
    let unchecked: String
    let off: Bool
}

struct Prefs: Decodable, Sendable {
    let autoLoadRemoteImages: Bool
    let busySendMode: String?

    enum CodingKeys: String, CodingKey {
        case autoLoadRemoteImages = "auto_load_remote_images"
        case busySendMode = "busy_send_mode"
    }
}

/// 方法 accounts 的结果：一台设备的账号页。
struct AccountsState: Decodable, Sendable {
    let loaded: Bool
    let accounts: [AccountRow]
    let relays: [Relay]
    let unsaved: Bool
    let blocker: String
    let working: String
    let problem: String
    let login: LoginState?
    let relay: String
    let quota: QuotaView?
    let draft: RelayDraft?
}

struct AccountRow: Decodable, Sendable, Identifiable {
    let name: String
    let title: String
    let email: String
    let plan: String
    let current: Bool
    /// 登录已失效：登录已结束，或续期令牌已到期。
    let expired: Bool

    var id: String { name }
}

struct Relay: Decodable, Sendable, Identifiable {
    let name: String
    let baseUrl: String
    let model: String?
    let hasKey: Bool
    let keyEditable: Bool
    let current: Bool

    var id: String { name }
}

struct LoginState: Decodable, Sendable {
    let url: String
    let notice: String
}

struct QuotaView: Decodable, Sendable {
    let plan: String
    let unavailable: Bool
    let blocked: Bool
    let blockedUntil: String
    let windows: [QuotaWindow]
    let extra: QuotaExtra?
    let footnote: String
    let refreshing: Bool
    /// 当前账号登录已失效：额度一节只说这一句。为假时核心可能不给这个字段。
    let loginEnded: Bool?

    enum CodingKeys: String, CodingKey {
        case plan, unavailable, blocked, windows, extra, footnote, refreshing
        case loginEnded = "login_ended"
        case blockedUntil = "blocked_until"
    }
}

struct QuotaWindow: Decodable, Sendable, Identifiable {
    let label: String
    /// 已用百分数的显示文字（不带百分号），按上游读数精度最多 2 位小数，由中枢写好。
    let percent: String
    let used: Double
    let severity: String
    let reset: String

    var id: String { label }
}

struct QuotaExtra: Decodable, Sendable {
    let label: String?
    let amount: String
    let used: Double?
    let detail: String?
}

struct RelayModel: Decodable, Sendable, Identifiable, Hashable {
    let id: String
    let displayName: String?
}

struct RelayDraft: Decodable, Sendable {
    let create: Bool
    let name: String
    let baseUrl: String
    let model: String
    let hasKey: Bool
    let keyEditable: Bool
    let current: Bool
    let ready: Bool
    let canFetch: Bool
    let loading: Bool
    let fetched: Bool
    let models: [RelayModel]
    let modelsProblem: String
    let saved: Bool

    enum CodingKeys: String, CodingKey {
        case create, name, model, current, ready, loading, fetched, models, saved
        case baseUrl = "base_url"
        case hasKey = "has_key"
        case keyEditable = "key_editable"
        case canFetch = "can_fetch"
        case modelsProblem = "models_problem"
    }
}

/// 方法 diaglog 的结果。
struct LogView: Decodable, Sendable {
    let entries: [LogEntry]
    let topics: [LogChoice]
    let levels: [LogChoice]
    let available: Bool
}

struct LogEntry: Decodable, Sendable, Hashable {
    let time: Int64
    let level: Int
    let levelName: String
    let topic: String
    let message: String

    enum CodingKeys: String, CodingKey {
        case level, topic, message
        case time = "at"
        case levelName = "level_name"
    }

    var date: Date { Date(timeIntervalSince1970: TimeInterval(time) / 1000) }
}

struct LogChoice: Decodable, Sendable, Hashable {
    let id: String
    let name: String
}

/// 核心的 diag.files 一项（docs/core.md「诊断」）。
struct DiagFile: Decodable, Sendable, Hashable, Identifiable {
    let kind: String
    let harness: String?
    let path: String
    let size: Int64
    let modified: Int64
    let title: String?

    var id: String { path }
    var name: String { (path as NSString).lastPathComponent }
}

struct DiagFiles: Decodable, Sendable {
    let files: [DiagFile]
}

struct DiagTail: Decodable, Sendable {
    let text: String
    let size: Int64
    let truncated: Bool
}

/// 方法 about 的结果。
struct AboutInfo: Decodable, Sendable {
    let version: String
    let code: Int
    let ref: String
    let url: String
    let licenses: [LicenseItem]
    let problem: String
}

struct LicenseItem: Decodable, Sendable, Hashable, Identifiable {
    let `where`: String
    let module: String
    let version: String
    let file: String

    var id: String { `where` + "/" + file + "/" + module }
    /// 用在哪：ios 是 App 链接的，host 是带到设备上的程序链接的。
    var place: String { `where` }
}

/// 只有路径或文字一项的结果。
struct PathResult: Decodable, Sendable {
    let path: String
}

struct TextResult: Decodable, Sendable {
    let text: String
}

/// 已导入的 SSH 私钥元数据（不含私钥明文与口令）。
struct ImportedKey: Codable, Sendable, Identifiable, Hashable {
    static let zeta = "zeta"
    static let maxKeyBytes = 256 * 1024

    let id: String
    let name: String
    let publicKey: String
    let fingerprint: String
    let algorithm: String
    let createdAt: Int64

    enum CodingKeys: String, CodingKey {
        case id, name, fingerprint, algorithm
        case publicKey = "public"
        case createdAt = "created_at"
    }
}

/// 方法 key、key.load、key.delete 的结果。
struct KeyInfo: Decodable, Sendable {
    let `public`: String
    let fingerprint: String
    let version: String
    let imported: [ImportedKey]
}

/// 方法 key.import 的结果（带去掉密码的 OpenSSH 私钥 PEM，供存进钥匙串）。
struct ImportKeyReply: Decodable, Sendable {
    let id: String
    let name: String
    let publicKey: String
    let fingerprint: String
    let algorithm: String
    let createdAt: Int64
    let pem: String

    enum CodingKeys: String, CodingKey {
        case id, name, fingerprint, algorithm, pem
        case publicKey = "public"
        case createdAt = "created_at"
    }

    var meta: ImportedKey {
        ImportedKey(
            id: id,
            name: name,
            publicKey: publicKey,
            fingerprint: fingerprint,
            algorithm: algorithm,
            createdAt: createdAt
        )
    }
}
