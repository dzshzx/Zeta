import Foundation

// 聊天页对话的 MCP 服务器面板（核心桥的 chat.mcp_*，类型是 helper/coreapi 的 MCPServer、MCPStatus、MCPLogin）。
// 和配置页的 McpServer、McpStatus（config.mcp.*，读写配置文件）不是一回事：这里是这个对话的进程连着的。

struct ConvMcpServer: Decodable, Sendable, Identifiable {
    let name: String
    /// Claude Code 原值：connected、failed、needs-auth、pending、disabled；只用来画状态点、定开关开没开。
    let status: String
    /// 这一行给的操作：toggle、login、reconnect；没有操作时省掉。
    let action: String?
    /// 能退出登录（chat.mcp_logout）。
    let canLogout: Bool?
    /// Zeta 自己挂的（如手机工具），放最后一组，不给操作。
    let builtin: Bool?
    /// 那一行的小字，核心已按界面语言写好（出错时是 Claude Code 原文），照原样显示。
    let summary: String

    var id: String { name }

    enum CodingKeys: String, CodingKey {
        case name, status, action, builtin, summary
        case canLogout = "can_logout"
    }
}

struct ConvMcpStatus: Decodable, Sendable {
    let servers: [ConvMcpServer]?
}

struct ConvMcpLogin: Decodable, Sendable {
    let authURL: String
    let callbackExpected: Bool
    let servers: [ConvMcpServer]?

    enum CodingKeys: String, CodingKey {
        case servers
        case authURL = "auth_url"
        case callbackExpected = "callback_expected"
    }
}
