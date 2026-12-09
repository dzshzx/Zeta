import Foundation

/// 对话工具在协议里的名字。只当标识用（默认值、传参、存取用的键）；叫什么、能做什么查核心下发的工具描述（HarnessInfo），
/// 不按名字分支。
enum Harness {
    static let claude = "claude"
    static let agy = "agy"
    static let codex = "codex"

    /// 状态里的工具名：没写（旧数据）是默认工具。
    static func named(_ raw: String?) -> String {
        guard let raw, !raw.isEmpty else { return claude }
        return raw
    }
}

/// 一种工具的描述（helper/sessionproto 的 HarnessInfo，docs/core.md「工具描述」）：state 里每台设备带着那台的，
/// 叫法已由中枢按界面语言说好。客户端会一直连着比自己新的核心：不认识的字段不解，认识的字段缺了按零值（能力为假、表为空）。
struct HarnessInfo: Decodable, Sendable, Hashable {
    @Zeroed var name = ""
    @Zeroed var names = Names()
    @Zeroed var files = Files()
    /// 登录时粘贴的东西的格式：loginCodeOrURL 是回调网址或授权码，其余是带 # 的授权码
    @Zeroed var login = ""
    @Zeroed var relay = Relay()
    /// 工具权限规则的写法举例
    @Zeroed var ruleExample = ""
    /// 终端中保存默认思考强度的斜杠命令（如 "/effort"）；没有对应命令时为空
    @Zeroed var effortCommand = ""
    @Zeroed var caps = Caps()
    /// 对话能用的权限模式，按菜单里的先后
    @Zeroed var permissionModes: [String] = []
    /// 结构化权限模式选项（含本地化叫法、说明与风险等级）；缺失时回退 permissionModes
    @Zeroed var permissionModeOptions: [Option] = []
    /// 没设权限模式时工具用的那个
    @Zeroed var defaultMode = ""
    /// 新对话默认值里「默认工具放行」的几档（caps.toolPermission 为真时才有）
    @Zeroed var toolPermissions: [String] = []
    /// 结构化默认工具放行选项（含本地化叫法）；缺失时回退 toolPermissions
    @Zeroed var toolPermissionOptions: [Option] = []
    /// 产物审查策略的非空选项（Antigravity 高级设置）
    @OrEmpty var artifactReviewPolicies: [Option] = []
    /// 自动压缩计数范围的非空选项（caps.autoCompactLimit 为真时才有）
    @Zeroed var autoCompactLimitScopes: [Option] = []
    /// 正交权限模型的审批策略与沙箱模式选项（Codex CLI）
    @Zeroed var approvalPolicies: [Option] = []
    @Zeroed var sandboxModes: [Option] = []
    /// Subagent 定义里模型的选项：值为空是不写（默认），inherit 是跟随主对话
    @Zeroed var subagentModels: [Option] = []
    /// 给 Subagent 的工具起叫法的表；common 为真的是编辑页上逐个勾选的常用工具
    @Zeroed var tools: [Tool] = []
    /// 钩子页支持的生命周期事件清单，按界面选择顺序；不支持钩子页时为空
    @Zeroed var hookEvents: [String] = []
    /// 工具级的思考强度菜单：还不知道是哪个模型、或模型没声明档位时列的几档（核心按工具算好下发，同 HarnessInfo.EffortMenu）
    @Zeroed var effortMenu: [String] = []

    static let loginCodeOrURL = "code_or_url"
    static let effortFixed = "fixed"
    static let effortPerModel = "per_model"
    static let hookToggleGlobal = "global"

    struct Names: Decodable, Sendable, Hashable {
        /// 界面上的名字（Claude Code、Antigravity）
        @Zeroed var title = ""
        /// 位置紧时的短名（Claude、Antigravity）
        @Zeroed var short = ""
        /// 说命令行工具本身时的名字（Claude Code、Antigravity CLI）
        @Zeroed var cli = ""
        /// 终端里的命令（claude、agy）
        @Zeroed var command = ""
        /// 账号的网站（claude.ai）：账号同步来的 Skill、账号的 MCP 连接器在那里管；没有时为空
        @Zeroed var site = ""
        /// 登录用的账号是哪家的（Google）；为空时登录页只说「要添加的账号」
        @Zeroed var provider = ""
    }

    /// 给人看的文件名和路径（家目录写成 ~，工作区里的写相对路径）。
    struct Files: Decodable, Sendable, Hashable {
        /// 项目指令文件名（CLAUDE.md、AGENTS.md）
        @Zeroed var instructions = ""
        /// 也认的另一个项目指令文件名（GEMINI.md），没有时为空
        @Zeroed var instructionsAlt = ""
        /// 所有项目通用的用户级指令或规则文件
        @Zeroed var globalRules = ""
        /// 工作区里放规则文件（.md）的目录，没有时为空
        @Zeroed var rulesDir = ""
        /// 自动记忆的索引文件名，没有自动记忆时为空
        @Zeroed var memoryIndex = ""
        @Zeroed var configDir = ""
        @Zeroed var agents = ""
        @Zeroed var skills = ""
        /// skills 之外这种工具也加载、Zeta 只读的 Skill 目录
        @Zeroed var readonlySkills: [String] = []
        /// 钩子页的用户级、项目级钩子文件，Sidecars 页启停服务写的配置文件；没有这些页时为空
        @Zeroed var hooks = ""
        @Zeroed var projectHooks = ""
        @Zeroed var sidecars = ""
    }

    struct Relay: Decodable, Sendable, Hashable {
        /// 密钥输入框的占位（sk-…、AIza…）
        @Zeroed var keyHint = ""
        /// 中转地址可以不填（不填时用官方地址）
        @Zeroed var urlOptional = false
    }

    /// 能力：为假的界面不显示对应入口。
    struct Caps: Decodable, Sendable, Hashable {
        @Zeroed var mcpPanel = false
        @Zeroed var sandbox = false
        @Zeroed var autoCompact = false
        @Zeroed var autoCompactLimit = false
        @Zeroed var contextWindow = false
        @Zeroed var autoMemory = false
        /// 记忆页列的是规则文件（规则目录里的 .md），不是自动记忆
        @Zeroed var ruleFiles = false
        @Zeroed var skillToggle = false
        @Zeroed var dollarSkillTrigger = false
        @Zeroed var toolPermission = false
        @Zeroed var permissionRules = false
        @Zeroed var permissionExtras = false
        @Zeroed var subagentEffort = false
        @Zeroed var autoTitle = false
        /// 思考强度怎么分档：effortFixed 是固定的几档（effortLevels），effortPerModel 是每个模型各有几档，空是不能设
        @Zeroed var effort = ""
        @Zeroed var effortLevels: [String] = []
        /// 钩子页启停粒度：hookToggleGlobal（全局总开关）或按条单独启停
        @Zeroed var hookToggle = ""
        /// 这种工具另有的配置页（HarnessPage 的值）；不认识的不列
        @Zeroed var pages: [String] = []
    }

    /// 表里的一个选项：value 写进配置，label/description 是说好的叫法与说明，权限模式另带 risk 标识风险等级。
    struct Option: Decodable, Sendable, Hashable {
        @Zeroed var value = ""
        @Zeroed var label = ""
        @Zeroed var description = ""
        @Zeroed var risk = ""

        static let riskPlan = "plan"
        static let riskEdits = "edits"
        static let riskAuto = "auto"
        static let riskDanger = "danger"
    }

    struct Tool: Decodable, Sendable, Hashable {
        @Zeroed var name = ""
        @Zeroed var label = ""
        @Zeroed var common = false
    }

    /// 只有名字的一份（核心还没起好、也没有中枢编进去的那份时）：叫法都是名字，没有能力。
    init(name: String) {
        self.name = name
        names = Names(title: name, short: name, cli: name, command: name)
    }

    /// 编辑页上逐个勾选的常用工具，按描述里的先后。
    var commonTools: [String] { tools.filter(\.common).map(\.name) }

    /// 是否采用审批策略 × 沙箱模式的正交权限模型（Codex）。
    var hasOrthogonalPermissions: Bool { !approvalPolicies.isEmpty && !sandboxModes.isEmpty }

    /// 结构化默认工具放行选项；旧版核心未下发时回退 toolPermissions。
    var resolvedToolPermissionOptions: [Option] {
        toolPermissionOptions.isEmpty
            ? toolPermissions.map { Option(value: $0, label: $0) }
            : toolPermissionOptions
    }

    /// 结构化权限模式选项；旧版核心未下发时回退 permissionModes。
    var resolvedPermissionModeOptions: [Option] {
        permissionModeOptions.isEmpty
            ? permissionModes.map { Option(value: $0, label: $0) }
            : permissionModeOptions
    }

    /// 权限模式的本地化叫法：优先查结构化模式表，找不到照原值。
    func permissionModeLabel(_ mode: String) -> String {
        resolvedPermissionModeOptions.first { $0.value == mode }?.label ?? mode
    }

    /// 权限模式的风险等级（Option.risk*）；未找到时为空。
    func permissionModeRisk(_ mode: String) -> String {
        resolvedPermissionModeOptions.first { $0.value == mode }?.risk ?? ""
    }

    /// 工具调用名的叫法：表里有就用表里的，没有照名字。
    func toolLabel(_ tool: String) -> String {
        tools.first { $0.name == tool }?.label ?? tool
    }

    /// Subagent 模型的叫法：表里有就用表里的（不分大小写），没有照原值。
    func modelLabel(_ model: String) -> String {
        subagentModels.first { $0.value.caseInsensitiveCompare(model) == .orderedSame }?.label ?? model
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

// 核心的 JSON 键是下划线写法（不用 convertFromSnakeCase，见 Models.swift）。
extension HarnessInfo {
    enum CodingKeys: String, CodingKey {
        case name, names, files, login, relay, caps, tools
        case ruleExample = "rule_example"
        case effortCommand = "effort_command"
        case permissionModes = "permission_modes"
        case permissionModeOptions = "permission_mode_options"
        case defaultMode = "default_mode"
        case toolPermissions = "tool_permissions"
        case toolPermissionOptions = "tool_permission_options"
        case artifactReviewPolicies = "artifact_review_policies"
        case autoCompactLimitScopes = "auto_compact_limit_scopes"
        case approvalPolicies = "approval_policies"
        case sandboxModes = "sandbox_modes"
        case subagentModels = "subagent_models"
        case hookEvents = "hook_events"
        case effortMenu = "effort_menu"
    }
}

extension HarnessInfo.Files: ZeroValue {
    enum CodingKeys: String, CodingKey {
        case instructions, agents, skills, hooks, sidecars
        case instructionsAlt = "instructions_alt"
        case globalRules = "global_rules"
        case rulesDir = "rules_dir"
        case memoryIndex = "memory_index"
        case configDir = "config_dir"
        case readonlySkills = "readonly_skills"
        case projectHooks = "project_hooks"
    }

    static var zero: Self { Self() }
}

extension HarnessInfo.Relay: ZeroValue {
    enum CodingKeys: String, CodingKey {
        case keyHint = "key_hint"
        case urlOptional = "url_optional"
    }

    static var zero: Self { Self() }
}

extension HarnessInfo.Caps: ZeroValue {
    enum CodingKeys: String, CodingKey {
        case sandbox, effort, pages
        case mcpPanel = "mcp_panel"
        case autoCompact = "auto_compact"
        case autoCompactLimit = "auto_compact_limit"
        case contextWindow = "context_window"
        case autoMemory = "auto_memory"
        case ruleFiles = "rule_files"
        case skillToggle = "skill_toggle"
        case dollarSkillTrigger = "dollar_skill_trigger"
        case toolPermission = "tool_permission"
        case permissionRules = "permission_rules"
        case permissionExtras = "permission_extras"
        case subagentEffort = "subagent_effort"
        case autoTitle = "auto_title"
        case effortLevels = "effort_levels"
        case hookToggle = "hook_toggle"
    }

    static var zero: Self { Self() }
}

extension HarnessInfo.Names: ZeroValue {
    static var zero: Self { Self() }
}
