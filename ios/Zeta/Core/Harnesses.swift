import Foundation

/// 对话工具在协议里的名字。只当标识用（默认值、传参、存取用的键）；叫什么、能做什么查核心下发的工具描述（HarnessInfo），
/// 不按名字分支。
enum Harness {
    static let claude = "claude"
    static let agy = "agy"
    /// 这一版界面认识的工具：描述里别的名字（比自己新的核心下发的）整项忽略。
    static let known: Set<String> = [claude, agy]

    /// 状态里的工具名：没写（旧数据）是默认工具。
    static func named(_ raw: String?) -> String {
        guard let raw, !raw.isEmpty else { return claude }
        return raw
    }
}

/// 一种工具的描述（helper/sessionproto 的 HarnessInfo，docs/core.md「工具描述」）：state 里每台设备带着那台的，
/// 叫法已由中枢按界面语言说好。客户端会一直连着比自己新的核心：不认识的字段不解，认识的字段缺了按零值（能力为假、表为空）。
struct HarnessInfo: Decodable, Sendable, Hashable {
    var name = ""
    var names = Names()
    var files = Files()
    /// 登录时粘贴的东西的格式：loginCodeOrURL 是回调网址或授权码，其余是带 # 的授权码
    var login = ""
    var relay = Relay()
    /// 工具权限规则的写法举例
    var ruleExample = ""
    var caps = Caps()
    /// 对话能用的权限模式，按菜单里的先后
    var permissionModes: [String] = []
    /// 没设权限模式时工具用的那个
    var defaultMode = ""
    /// 新对话默认值里「默认工具放行」的几档（caps.toolPermission 为真时才有）
    var toolPermissions: [String] = []
    /// Subagent 定义里模型的选项：值为空是不写（默认），inherit 是跟随主对话
    var subagentModels: [Option] = []
    /// 给 Subagent 的工具起叫法的表；common 为真的是编辑页上逐个勾选的常用工具
    var tools: [Tool] = []

    static let loginCodeOrURL = "code_or_url"
    static let effortFixed = "fixed"
    static let effortPerModel = "per_model"

    struct Names: Decodable, Sendable, Hashable {
        /// 界面上的名字（Claude Code、Antigravity）
        var title = ""
        /// 位置紧时的短名（Claude、Antigravity）
        var short = ""
        /// 说命令行工具本身时的名字（Claude Code、Antigravity CLI）
        var cli = ""
        /// 终端里的命令（claude、agy）
        var command = ""
    }

    /// 给人看的文件名和路径（家目录写成 ~）。
    struct Files: Decodable, Sendable, Hashable {
        /// 项目指令文件名（CLAUDE.md、AGENTS.md）
        var instructions = ""
        /// 自动记忆的索引文件名，没有自动记忆时为空
        var memoryIndex = ""
        var configDir = ""
        var agents = ""
        var skills = ""
    }

    struct Relay: Decodable, Sendable, Hashable {
        /// 密钥输入框的占位（sk-…、AIza…）
        var keyHint = ""
        /// 中转地址可以不填（不填时用官方地址）
        var urlOptional = false
    }

    /// 能力：为假的界面不显示对应入口。
    struct Caps: Decodable, Sendable, Hashable {
        var mcpPanel = false
        var sandbox = false
        var autoCompact = false
        var contextWindow = false
        var autoMemory = false
        /// 记忆页列的是规则文件（规则目录里的 .md），不是自动记忆
        var ruleFiles = false
        var skillToggle = false
        var toolPermission = false
        var subagentEffort = false
        var autoTitle = false
        /// 思考强度怎么分档：effortFixed 是固定的几档（effortLevels），effortPerModel 是每个模型各有几档，空是不能设
        var effort = ""
        var effortLevels: [String] = []
        /// 这种工具另有的配置页（HarnessPage 的值）；不认识的不列
        var pages: [String] = []
    }

    /// 表里的一个选项：value 写进配置，label 是说好的叫法。
    struct Option: Decodable, Sendable, Hashable {
        var value = ""
        var label = ""
    }

    struct Tool: Decodable, Sendable, Hashable {
        var name = ""
        var label = ""
        var common = false
    }

    /// 只有名字的一份（核心还没起好、也没有中枢编进去的那份时）：叫法都是名字，没有能力。
    init(name: String) {
        self.name = name
        names = Names(title: name, short: name, cli: name, command: name)
    }

    /// 编辑页上逐个勾选的常用工具，按描述里的先后。
    var commonTools: [String] { tools.filter(\.common).map(\.name) }

    /// 工具调用名的叫法：表里有就用表里的；MCP 工具（mcp__服务器__工具）写成「服务器 · 工具」；都不是照名字。
    func toolLabel(_ tool: String) -> String {
        if let found = tools.first(where: { $0.name == tool }) { return found.label }
        if tool.hasPrefix("mcp__") {
            let parts = tool.dropFirst(5).split(separator: "__", maxSplits: 1)
            if parts.count == 2 { return "\(parts[0]) · \(parts[1])" }
        }
        return tool
    }

    /// Subagent 模型的叫法：表里有就用表里的（不分大小写），没有照原值。
    func modelLabel(_ model: String) -> String {
        subagentModels.first { $0.value.caseInsensitiveCompare(model) == .orderedSame }?.label ?? model
    }

    /// list 里认识的那几项（不认识的工具整项忽略），按原来的先后。
    static func known(_ list: [HarnessInfo]) -> [HarnessInfo] {
        list.filter { Harness.known.contains($0.name) }
    }

    /// list 里名字为 name 的那一项：大小写和首尾空白不算，空是默认工具（同 sessionproto.FindHarness）。
    static func find(_ list: [HarnessInfo], _ name: String) -> HarnessInfo? {
        let wanted = Harness.named(name.trimmingCharacters(in: .whitespaces).lowercased())
        return list.first { $0.name == wanted }
    }
}

/// 方法 harnesses 的结果（hub/mobile/harnesses.go）。
struct HarnessesReply: Decodable, Sendable {
    @OrEmpty var harnesses: [HarnessInfo]
}

/// HarnessInfo.Caps.pages 里另有的配置页（helper/sessionproto 的 Page* 常量）。
enum HarnessPage: String {
    case agySettings = "agy_settings"
    case agyPlugins = "agy_plugins"
    case agyHooks = "agy_hooks"
    case agySidecars = "agy_sidecars"
}

// 核心的 JSON 键是下划线写法；缺了的、为 null 的按零值。
extension HarnessInfo {
    enum CodingKeys: String, CodingKey {
        case name, names, files, login, relay, caps, tools
        case ruleExample = "rule_example"
        case permissionModes = "permission_modes"
        case defaultMode = "default_mode"
        case toolPermissions = "tool_permissions"
        case subagentModels = "subagent_models"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        name = try box.value(.name, or: "")
        names = try box.value(.names, or: Names())
        files = try box.value(.files, or: Files())
        login = try box.value(.login, or: "")
        relay = try box.value(.relay, or: Relay())
        ruleExample = try box.value(.ruleExample, or: "")
        caps = try box.value(.caps, or: Caps())
        permissionModes = try box.value(.permissionModes, or: [])
        defaultMode = try box.value(.defaultMode, or: "")
        toolPermissions = try box.value(.toolPermissions, or: [])
        subagentModels = try box.value(.subagentModels, or: [])
        tools = try box.value(.tools, or: [])
    }
}

extension HarnessInfo.Names {
    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        title = try box.value(.title, or: "")
        short = try box.value(.short, or: "")
        cli = try box.value(.cli, or: "")
        command = try box.value(.command, or: "")
    }
}

extension HarnessInfo.Files {
    enum CodingKeys: String, CodingKey {
        case instructions, agents, skills
        case memoryIndex = "memory_index"
        case configDir = "config_dir"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        instructions = try box.value(.instructions, or: "")
        memoryIndex = try box.value(.memoryIndex, or: "")
        configDir = try box.value(.configDir, or: "")
        agents = try box.value(.agents, or: "")
        skills = try box.value(.skills, or: "")
    }
}

extension HarnessInfo.Relay {
    enum CodingKeys: String, CodingKey {
        case keyHint = "key_hint"
        case urlOptional = "url_optional"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        keyHint = try box.value(.keyHint, or: "")
        urlOptional = try box.value(.urlOptional, or: false)
    }
}

extension HarnessInfo.Caps {
    enum CodingKeys: String, CodingKey {
        case sandbox, effort, pages
        case mcpPanel = "mcp_panel"
        case autoCompact = "auto_compact"
        case contextWindow = "context_window"
        case autoMemory = "auto_memory"
        case ruleFiles = "rule_files"
        case skillToggle = "skill_toggle"
        case toolPermission = "tool_permission"
        case subagentEffort = "subagent_effort"
        case autoTitle = "auto_title"
        case effortLevels = "effort_levels"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        mcpPanel = try box.value(.mcpPanel, or: false)
        sandbox = try box.value(.sandbox, or: false)
        autoCompact = try box.value(.autoCompact, or: false)
        contextWindow = try box.value(.contextWindow, or: false)
        autoMemory = try box.value(.autoMemory, or: false)
        ruleFiles = try box.value(.ruleFiles, or: false)
        skillToggle = try box.value(.skillToggle, or: false)
        toolPermission = try box.value(.toolPermission, or: false)
        subagentEffort = try box.value(.subagentEffort, or: false)
        autoTitle = try box.value(.autoTitle, or: false)
        effort = try box.value(.effort, or: "")
        effortLevels = try box.value(.effortLevels, or: [])
        pages = try box.value(.pages, or: [])
    }
}

extension HarnessInfo.Option {
    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        value = try box.value(.value, or: "")
        label = try box.value(.label, or: "")
    }
}

extension HarnessInfo.Tool {
    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        name = try box.value(.name, or: "")
        label = try box.value(.label, or: "")
        common = try box.value(.common, or: false)
    }
}

extension KeyedDecodingContainer {
    /// key 的值；缺了或为 null 时是 fallback。
    func value<T: Decodable>(_ key: Key, or fallback: T) throws -> T {
        try decodeIfPresent(T.self, forKey: key) ?? fallback
    }
}
