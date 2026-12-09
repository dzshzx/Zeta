import SwiftUI

/// 保存整页草稿：带上打开（或上次保存）时读到的设置，核心只写改过的字段。
struct AgySettingsSaveParams: Encodable, Sendable {
    let harness: String
    let base: AgySettings
    let draft: AgySettingsDraft
}

/// 一台设备的工具配置的请求：config.*、system.* 经核心桥 core 转给那台的核心（config.* 带上 harness），
/// 慢方法超时由核心桥 routes.go 的 slowMethods 统一接管。都在后台线程上等。
@MainActor
struct ConfigCalls {
    let model: AppModel
    let backend: String
    let harness: String

    /// 这台这个工具的描述：各页按它说名字、决定显示哪些入口。
    var info: HarnessInfo { model.harness(harness, on: backend) }

    func get<T: Decodable & Sendable>(
        _ method: String, _ params: [String: any Sendable] = [:], as type: T.Type
    ) async throws -> T {
        var all = params
        if method.hasPrefix("config."), all["harness"] == nil {
            all["harness"] = harness
        }
        return try await model.device(backend, method, all, as: type)
    }

    func run(_ method: String, _ params: [String: any Sendable] = [:]) async throws {
        _ = try await get(method, params, as: Ignored.self)
    }

    func hub<T: Decodable & Sendable>(
        _ method: String, _ params: [String: any Sendable] = [:], as type: T.Type
    ) async throws -> T {
        var all = params
        all["backend"] = backend
        return try await model.request(method, all, as: type)
    }

    func agySettings() async throws -> AgySettings {
        try await get("config.agy.settings.read", as: AgySettings.self)
    }

    func saveAgySettings(base: AgySettings, draft: AgySettingsDraft) async throws -> AgySettings {
        try await model.device(
            backend,
            "config.agy.settings.update",
            params: AgySettingsSaveParams(harness: harness, base: base, draft: draft),
            as: AgySettings.self)
    }

    func cliVersion() async throws -> String {
        try await get("system.\(harness)", as: ClaudeVersion.self).version ?? ""
    }

    func updateCLI() async throws -> ClaudeUpdate {
        try await get("system.\(harness)_update", as: ClaudeUpdate.self)
    }

    func installCLI() async throws -> ClaudeUpdate {
        try await get("system.\(harness)_install", as: ClaudeUpdate.self)
    }
}

/// 弹一句没成功的原因（标题加核心说的原因）。
struct ConfigFailure: Identifiable {
    let id = UUID()
    let title: String
    let message: String

    init(_ title: String, _ error: any Error) {
        self.title = title
        message = error.localizedDescription
    }

    init(title: String, message: String) {
        self.title = title
        self.message = message
    }
}

extension View {
    /// 没成功时弹出的提示。
    func configFailure(_ failure: Binding<ConfigFailure?>) -> some View {
        let shown = Binding { failure.wrappedValue != nil } set: { if !$0 { failure.wrappedValue = nil } }
        return alert(failure.wrappedValue?.title ?? "", isPresented: shown, presenting: failure.wrappedValue) { _ in
            Button("知道了") {}
        } message: { item in
            Text(item.message)
        }
    }
}

/// 界面上的说法：思考强度、权限模式、规则所在的表、闲置超时、token 数、文件大小（同桌面版 labels.go）。
enum ConfigLabels {
    /// 认得的思考强度档位，从低到高（同核心的 KnownEffortLevels）：每个模型各有几档时按它排序、只列认得的。固定分档的几档在工具描述里（caps.effortLevels）。
    static let effortLevels = ["none", "low", "medium", "high", "xhigh", "max", "ultra"]

    /// 没声明档位时整张拿来当菜单的几档（同核心的 FallbackEffortLevels）：effortLevels 去掉 none，不思考只有模型声明了才列。
    static let fallbackEffortLevels = effortLevels.filter { $0 != "none" }

    static func effort(_ value: String) -> String {
        switch value {
        case "none": String(localized: "不思考")
        case "low": String(localized: "低")
        case "medium": String(localized: "中")
        case "high": String(localized: "高")
        case "xhigh": String(localized: "超高")
        case "max": String(localized: "最高")
        case "ultra": String(localized: "极致")
        default: value
        }
    }

    /// 为结构化选项列表补齐未知的当前配置值（保留原值展示），allowEmpty 为真时跳过空值。
    static func optionsWithCurrent(
        _ options: [HarnessInfo.Option],
        current: String,
        allowEmpty: Bool = true
    ) -> [HarnessInfo.Option] {
        if (allowEmpty && current.isEmpty) || options.contains(where: { $0.value == current }) {
            return options
        }
        return current.isEmpty ? options : options + [HarnessInfo.Option(value: current, label: current)]
    }

    /// 优先使用中枢下发的预设选项（为空时回退默认值），并在需要时将未知当前值追加至末尾。
    static func choicesWithCurrent<T: Equatable>(
        _ local: [T]?,
        fallback: [T],
        current: T,
        skipCurrent: (T) -> Bool = { _ in false }
    ) -> [T] {
        let base = (local?.isEmpty == false ? local : nil) ?? fallback
        return skipCurrent(current) || base.contains(current) ? base : base + [current]
    }

    static let behaviors = ["allow", "ask", "deny"]

    static func behavior(_ value: String) -> String {
        switch value {
        case "allow": String(localized: "允许")
        case "ask": String(localized: "询问")
        case "deny": String(localized: "拒绝")
        default: String(localized: "未设置")
        }
    }

    static let compactWindows: [Int64] = [200_000, 300_000, 400_000, 500_000, 600_000, 800_000, 1_000_000]
    static let autoCompactLimits: [Int64] = [100_000, 150_000, 200_000, 300_000, 400_000, 500_000]
    static let idleChoices = [5, 10, 30, 60, 120, 0]

    static func idle(_ minutes: Int) -> String {
        if minutes == 0 { return String(localized: "不自动结束") }
        if minutes % 1440 == 0 { return String(localized: "\(String(minutes / 1440)) 天") }
        if minutes % 60 == 0 { return String(localized: "\(String(minutes / 60)) 小时") }
        return String(localized: "\(String(minutes)) 分钟")
    }

    static func compactPercent(_ percent: Int) -> String {
        percent == 0 ? String(localized: "默认（接近上限时）") : String(localized: "达到 \(String(percent))% 时")
    }

    /// 1234 → 1.2K，400000 → 400K，1000000 → 1M。
    static func tokens(_ value: Int64) -> String {
        func trim(_ text: String) -> String {
            guard text.contains(".") else { return text }
            var out = text
            while out.hasSuffix("0") { out.removeLast() }
            if out.hasSuffix(".") { out.removeLast() }
            return out
        }
        let number = Double(value)
        if value >= 999_500 { return trim(String(format: "%.2f", number / 1e6)) + "M" }
        if value >= 99_950 { return String(format: "%.0f", number / 1e3) + "K" }
        if value >= 1000 { return trim(String(format: "%.1f", number / 1e3)) + "K" }
        return String(max(value, 0))
    }

    static func size(_ bytes: Int64) -> String {
        if bytes < 1024 { return "\(bytes) B" }
        if bytes < 1 << 20 { return String(format: "%.1f KiB", Double(bytes) / 1024) }
        return String(format: "%.2f MiB", Double(bytes) / Double(1 << 20))
    }

    private static let knownModelNames: [String: String] = [
        "fable": "Fable",
        "opus": "Opus",
        "sonnet": "Sonnet",
        "haiku": "Haiku",
        "flash_lite": "Flash Lite",
        "flash": "Flash",
        "pro": "Pro",
        "gpt-5.4": "GPT-5.4",
        "gpt-5.3-codex": "GPT-5.3 Codex",
        "gpt-5.2-codex": "GPT-5.2 Codex"
    ]

    /// 完整模型 ID、历史型号与内置别名写成人看的名字（claude-opus-5-5 → Opus 5.5，-thinking 加 (Thinking)，[1m] 加 (1M)），
    /// 认不出的原样返回（同 hub/chat.ReadableModel）。
    static func readableModel(_ id: String) -> String {
        let trimmed = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        if trimmed.hasSuffix("-thinking") {
            let base = String(trimmed.dropLast("-thinking".count))
            if !base.isEmpty, let name = readableClaudeModel(base) {
                return name + " (Thinking)"
            }
        }
        if let name = readableClaudeModel(trimmed) {
            return name
        }
        return knownModelNames[trimmed.lowercased()] ?? trimmed
    }

    private static func readableClaudeModel(_ id: String) -> String? {
        let series: String
        let version: String
        let has1M: Bool
        if let match = id.wholeMatch(of: /claude-([a-z]+)-(\d+(?:-\d{1,2})*)(?:-\d{8})?(\[1m\])?/) {
            series = String(match.1)
            version = String(match.2)
            has1M = match.3 != nil
        } else if let match = id.wholeMatch(of: /claude-(\d+(?:-\d{1,2})*)-([a-z]+)(?:-\d{8})?(\[1m\])?/) {
            version = String(match.1)
            series = String(match.2)
            has1M = match.3 != nil
        } else {
            return nil
        }
        var name = series.prefix(1).uppercased() + String(series.dropFirst())
            + " " + version.replacingOccurrences(of: "-", with: ".")
        if has1M { name += " (1M)" }
        return name
    }

    /// 多行压成一行、截到 limit 个字符。
    static func clip(_ text: String, _ limit: Int) -> String {
        let line = text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return line.count > limit ? String(line.prefix(limit)) + "…" : line
    }
}

/// 「正在读取…」一行。
struct LoadingRow: View {
    var text: LocalizedStringKey = "正在读取…"

    var body: some View {
        HStack {
            Text(text).foregroundStyle(.secondary)
            Spacer()
            ProgressView()
        }
    }
}

/// 左边名字、下面一行小字的一行。
struct TitledRow: View {
    let title: String
    var summary = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
            if !summary.isEmpty {
                Text(summary).font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}

/// 左边标题摘要、右边「重试」按钮的一行。
struct RetryRow: View {
    let title: String
    let summary: String
    let retry: () -> Void

    var body: some View {
        HStack {
            TitledRow(title: title, summary: summary)
            Spacer()
            Button("重试", action: retry).buttonStyle(.bordered)
        }
    }
}

extension String {
    /// 按行拆开、去掉首尾空白后不空的各行：多行输入框里一行一项的值（目录、环境变量）都这样读。
    var nonEmptyLines: [String] {
        split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }
}
